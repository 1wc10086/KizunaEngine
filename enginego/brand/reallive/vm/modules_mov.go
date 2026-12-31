package vm

// Movie playback (module 1:26), ported from mov.rs.
//
// The host owns video decoding. The VM keeps the script's playback
// request and waits for the host to report completion.

import (
	"fmt"
	"sync/atomic"

	"kizuna/enginego/brand/reallive/format"
)

// Movie opcodes (1:26).
const (
	movCmdPlay     = 0    // movPlay
	movCmdPlayEx   = 1    // movPlayEx
	movCmdLoop     = 2    // movLoop
	movCmdWait     = 3    // movWait
	movCmdCheck    = 4    // movPlaying (store)
	movCmdStop     = 5    // movStop
	movCmdPlayExC  = 20   // movPlayExC
	movCmdWaitKey  = 21   // MOVWAITKEY
	movCmdVolume   = 1000 // SET_WMP_VOL
	movCmdStopMode = 1001 // SET_WMP_STOP_MOD
)

// movCmdRememberedBase is the Sys.Remembered key of the movie module's
// settings: module 26 * 1000, as in the reference's remembered table.
const movCmdRememberedBase = 26000

// movCmdSerial numbers movie requests so the host can tell a fresh request
// from a poll of the same one.
var movCmdSerial atomic.Uint32

type movCmdWaitOp struct {
	cancellable bool
}

func (o *movCmdWaitOp) Name() string { return "movie" }

func (o *movCmdWaitOp) Step(m *Machine) (bool, error) {
	if m.Sys.Movie == nil {
		return true, nil
	}
	if o.cancellable {
		if _, ok := m.Sys.Input.TakeClick(); ok {
			m.Sys.StopMovie()
			return true, nil
		}
	}
	return false, nil
}

func (m *Machine) MovieKeySkip() bool {
	wait, ok := m.CurrentLongOp().(*movCmdWaitOp)
	return ok && wait.cancellable
}

// movCmdStart publishes a movie request on Sys.Movie and returns its serial.
func movCmdStart(m *Machine, name string, values []int32, looped bool) error {
	path, ok := m.Sys.Resources.Find(format.KindMovie, name)
	if !ok {
		return fmt.Errorf("reallive: movie %q not found", name)
	}
	var dest *format.Rect
	if len(values) >= 4 &&
		(values[0] != 0 || values[1] != 0 || values[2] != 0 || values[3] != 0) {
		rect := format.RectFromCorners(values[0], values[1], values[2], values[3])
		dest = &rect
	}
	m.Sys.StopMovie()
	m.Sys.SyncAudioSettings()
	movie := &Movie{
		Gain:   m.Sys.Sound.MovieGain(m.Sys.Now()),
		Path:   path,
		Dest:   dest,
		Looped: looped,
		Serial: movCmdSerial.Add(1),
	}
	m.Sys.Movie = movie
	return nil
}

// dispatchMovie executes module 1:26.
func dispatchMovie(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	// movPlay, movPlayEx, movLoop, movPlayExC.
	case movCmdPlay, movCmdPlayEx, movCmdLoop, movCmdPlayExC:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		values, err := m.IntParamsFrom(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if err := movCmdStart(m, name, values, command.Op.Opcode == movCmdLoop); err != nil {
			return NextAdvance, err
		}
		if command.Op.Opcode == movCmdPlayEx || command.Op.Opcode == movCmdPlayExC {
			m.PushLongOp(&movCmdWaitOp{
				cancellable: command.Op.Opcode == movCmdPlayExC,
			})
		}
	case movCmdWait:
		m.PushLongOp(&movCmdWaitOp{})
	// MOVWAITKEY: wait for the movie; a click ends it.
	case movCmdWaitKey:
		m.PushLongOp(&movCmdWaitOp{cancellable: true})
	// SET_WMP_VOL / SET_WMP_STOP_MOD: settings of the Windows Media
	// player the original used for some formats; remembered only.
	case movCmdVolume, movCmdStopMode:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Remembered[uint16(movCmdRememberedBase+command.Op.Opcode)] = value
	case movCmdCheck:
		if m.Sys.Movie != nil {
			m.Store = 1
		} else {
			m.Store = 0
		}
	case movCmdStop:
		m.Sys.StopMovie()
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
