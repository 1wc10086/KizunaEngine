// Package mediaops registers the ShiinaRio script opcodes that drive sound
// buffers, music streams, the regular movie player and the graph movie player.
//
// Nothing in this package decodes, mixes or presents media. A handler turns a
// script instruction into a runtime.AudioCommand or runtime.VideoCommand that
// carries the virtual asset name (or, for assets already in script memory, the
// bytes together with a synthetic virtual name), the mixer role, the script's
// channel/table slot, a group, the loop flag, volume and a start offset. The
// session materialises the asset and Flutter decodes, mixes and presents it.
//
// Status opcodes keep the OpenShiina rules:
//
//   - ScnSound.Status: 0 stopped, 1 playing, 4 looping, and -1 for no buffer. A
//     non-looping one-shot completion reported by Machine.NotifyAudioCompleted
//     is consumed once with Machine.TakeAudioCompleted.
//   - ScnMusic: 1 playing, 4 paused; a stale host "playing" report ends the
//     stream state exactly as ScnVm.Music.cpp's 06E8 does.
//   - ScnVm.Movie: 0x20D stopped, 0x211 paused, 0x20E running.
//
// Surface movie updates yield when the decoder has no newer frame. Repeated
// status polls also yield so a script busy loop cannot block decoder feedback.
//
// Register calls Machine.HasHandler first and never replaces a handler another
// family package already installed.
package mediaops

import (
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

const (
	soundSlots   = 0x101
	musicSlots   = 256
	movieSlots   = 16
	graphMovie   = 0x100
	windowMovie  = 0x200
	firstSound  = 0x10000
	firstMusic  = 0x20000
	maxMemory   = 64 << 20
	noAudioChan = 1 << 30
	// musicChannelBase keeps music stream channel keys disjoint from the sound
	// table's 0..0x100 slots in the host mixer's global channel map.
	musicChannelBase = 0x4000
)

// Groups mirror runtime.AudioRole's numbering so a host can route without
// guessing from the asset name. They are emitted as decimal strings because
// Session.parseAudioGroup reads them as a uint32.
const (
	groupBGM   = "1"
	groupSE    = "2"
	groupMovie = "4"
)

// State holds the script-visible state that the runtime does not expose:
// sound slot tables and volumes, music stream metadata, and movie positions.
type State struct {
	m *runtime.Machine

	nextSound int
	nextMusic int

	sounds      [soundSlots]int
	soundName   map[int]string
	soundVolume map[int]int
	soundLoop   map[int]bool

	musicTable [musicSlots]int
	music      map[int]*musicStream

	movies         map[int]*movieState
	moviePollFrame uint64
	moviePolls     map[moviePollKey]struct{}
}

// Register installs the sound, music, movie and graph-movie handlers that the
// machine does not already have. It is safe to call more than once and safe
// when a graphics or other family package owns one of the opcodes.
func Register(m *runtime.Machine) *State {
	if m == nil {
		return nil
	}
	o := &State{
		m:           m,
		nextSound:   firstSound,
		nextMusic:   firstMusic,
		soundName:   make(map[int]string),
		soundVolume: make(map[int]int),
		soundLoop:   make(map[int]bool),
		music:       make(map[int]*musicStream),
		movies:      make(map[int]*movieState),
	}
	o.registerSound()
	o.registerMusic()
	o.registerMovie()
	// Music fades (06EC/06DD/06DE) step once per frame from this hook.
	// Stepping is clock-based, so a duplicate registration would be a no-op.
	m.AddFrameHook(o.stepMusicFades)
	return o
}

// add installs a base handler only when the machine has none for this version.
func (o *State) add(op uint16, handler runtime.Handler) {
	if o.m.HasHandler(op) {
		return
	}
	o.m.Register(op, handler)
}

// addRange installs a version-ranged handler when the machine has none for its
// own version. It is used for the pre-2.40 movie-window opcodes.
func (o *State) addRange(minVersion, maxVersion int, op uint16, handler runtime.Handler) {
	if o.m.HasHandler(op) {
		return
	}
	o.m.RegisterForVersionRange(minVersion, maxVersion, op, handler)
}

func arg(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, index int) (int32, error) {
	if index < 0 || index >= len(instruction.Args) {
		return 0, errOperand(instruction.Op, index)
	}
	return m.Value(task, instruction.Args[index])
}

func storeArg(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, index int, value int32) error {
	if index < 0 || index >= len(instruction.Args) {
		return errOperand(instruction.Op, index)
	}
	return m.Store(task, instruction.Args[index], value)
}

func (o *State) now() uint32 { return o.m.Host().Milliseconds() }

func (o *State) movie(handle int) *movieState {
	state := o.movies[handle]
	if state == nil {
		state = &movieState{surface: -1, directSurface: -1, volume: 100}
		o.movies[handle] = state
	}
	return state
}

func movieHandle(n int32) (int, bool) {
	if n < 0 || n >= movieSlots {
		return 0, false
	}
	return int(n), true
}

func graphMovieHandle(n int32) (int, bool) {
	if n < 0 || n >= movieSlots {
		return 0, false
	}
	return graphMovie + int(n), true
}
