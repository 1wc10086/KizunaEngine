package vm

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/audio"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// Sys is the machine's services: time, input, settings, graphics, text,
// sound. It is the Go counterpart of the reference System struct, trimmed to
// what the Kizuna host actually renders.
//
// The host (Flutter) owns the device: Sys never plays audio or opens a
// window, it records events and presentation state that the session drains
// after every frame. That is why Sound only queues Events and Graphics only
// builds a draw list.

// SysOptions are chosen by the host.
type SysOptions struct {
	// VirtualClock makes time advance only through Tick (deterministic
	// tools and tests).
	VirtualClock bool
	// Audio enables sound bookkeeping (the host still plays it).
	Audio bool
	// Persist reads and writes save files.
	Persist bool
	SaveDir string
	// Nls is the encoding of configuration files and file names.
	Nls format.Nls
}

// Sys is the shared state behind one Machine.
type Sys struct {
	Gameexe *format.Gameexe
	Root    string
	Nls     format.Nls

	Clock  sysenv.Clock
	Timers sysenv.Timers
	Frames sysenv.FrameCounters

	Input *sysenv.Input

	hik *HikRenderer

	Settings sysenv.Settings
	Defaults sysenv.Settings
	Syscom   sysenv.Syscom

	UI   *sysenv.Ui
	Text *text.TextSystem
	Gfx  *gfx.Graphics
	// Sound is the audio state machine; the host plays its events.
	Sound *audio.Sound

	Resources      *format.Resources
	CgTable        *format.CgTable
	toneCurves     *ToneCurves
	dcFonts        *dcFonts
	audioDirectory string
	temporaryAudio bool
	audioClips     map[audioResourceKey]audio.Clip
	voiceClips     map[int32]audio.Clip

	// Selection is the running choice list, for the renderer and Choose.
	Selection *Selection

	// ScreenZoom and CapturedScreen are transient screen-module state.
	shakes         shkCmdShakes
	ScreenZoom     *ScreenZoom
	CapturedScreen *gfx.Surface
	SaveThumbnail *gfx.Surface

	Options SysOptions
	// LoadLegacySlot decodes saves made by older Kizuna releases.
	LoadLegacySlot func([]byte) error

	// Rng is the splitmix64 state for random().
	Rng uint64
	// Title is the save title.
	Title string
	// CursorVisible is the mouse cursor's visibility.
	CursorVisible bool
	// MouseCursor is the current cursor pattern.
	MouseCursor int32
	// FastForward is the host's fast-forward (Ctrl held, or skip mode).
	FastForward bool
	// CtrlKeySkip is CtrlKeySkipOn/Off (#CTRL_USE).
	CtrlKeySkip bool
	// QuitRequested is end() or syscom 29.
	QuitRequested bool
	// InMenu means bytecode runs on behalf of a menu (#CANCELCALL, #WBCALL).
	InMenu bool
	// WarpCursor asks the host to move the pointer.
	WarpCursor *[2]int32
	// KeyCursor is PauseCursor(index).
	KeyCursor int32
	// MiscFlags are the undocumented Sys 430..457 flag triples.
	MiscFlags []int32
	// WipeClosesWindows is SET_WAIP_WINDOWCLOSE_* (#WAIP_WINDOWCLOSE).
	WipeClosesWindows bool
	// GrpClosesWindows is SET_GRPCOM_WINDOWCLOSE_* (#GRPCOM_WINDOWCLOSE).
	GrpClosesWindows bool
	// ReadJumpCancel is SET_READJUMPCANCEL_*: selections end skip mode.
	ReadJumpCancel bool
	// CgTableEnabled is CGTABLE_ON/OFF: whether viewed CGs are recorded.
	CgTableEnabled bool
	// SystemMenuAnimation is ENABLE_SYSTEMMENU_ANIME.
	SystemMenuAnimation bool
	// DefaultGrp/DefaultBgr are the archive names of the default background.
	DefaultGrp string
	DefaultBgr string
	// VolumesChanged tells the mixer to re-read channel settings.
	VolumesChanged bool
	// FadeOutRequested makes the session fade out before the next scene.
	FadeOutRequested bool
	// Remembered stores RealLiveMax switches with no effect here, so
	// scripts that read them back see what they wrote.
	Remembered map[uint16]int32
	// MouseArea is SET_MOUSEAREA: the pointer is kept inside.
	MouseArea *[4]int32
	// LastKoe is the last voice played: (id, character) (KOE_REPLAY).
	LastKoe [2]int32
	// ExbtnHidden is CCOM_SET_WINDOW_EXBTN_OFF.
	ExbtnHidden map[int]bool
	// PCMEvents are running PCMEVENT_* sound events by number.
	PCMEvents map[int32]*audio.PcmEvent
	// Movie is the running movie request, if any.
	Movie *Movie
	// Chosen is the choice index delivered by the host for the running
	// selection; -1 while waiting.
	Chosen int32

	// PolledButtons is the active script-polled object button group.
	PolledButtons *SelPolledButtons
	// BgmTimeMS is the host-reported playback position of the current BGM
	// (bgmTimer). Go never decodes the whole track just to time it.
	BgmTimeMS int32
	// Log receives diagnostics for the host's engine.log.
	Log func(format string, args ...any)
}

// Movie is a full-screen movie request handed to the host.
type Movie struct {
	Picture *gfx.Surface
	Gain float64
	Path   string
	Dest   *format.Rect
	Looped bool
	Serial uint32
}

// NewSys builds the services for a game directory.
func NewSys(gameexe *format.Gameexe, root string, options SysOptions) *Sys {
	settings := sysenv.SettingsFromGameexe(gameexe)
	clock := sysenv.NewClock()
	if options.VirtualClock {
		clock = sysenv.NewVirtualClock(0)
	}
	ctrlKeySkip := gameexe.IntOr("CTRL_USE", 1) != 0
	sys := &Sys{
		Gameexe:             gameexe,
		Root:                root,
		Nls:                 options.Nls,
		Clock:               clock,
		Timers:              sysenv.NewTimers(),
		Frames:              sysenv.NewFrameCounters(),
		Input:               newInput(),
		Settings:            settings,
		Defaults:            settings,
		Syscom:              sysenv.SyscomFromGameexe(gameexe),
		UI:                  newUI(),
		Text:                text.NewTextSystem(gameexe),
		Gfx:                 gfx.NewGraphics(gameexe),
		Sound:               audio.New(gameexe),
		Resources:           format.NewResources(root, gameexe, options.Nls),
		Options:             options,
		Rng:                 0x853c49e6748fea9b,
		CursorVisible:       true,
		CtrlKeySkip:         ctrlKeySkip,
		CgTableEnabled:      true,
		SystemMenuAnimation: true,
		Remembered:          make(map[uint16]int32),
		ExbtnHidden:         make(map[int]bool),
		PCMEvents:           make(map[int32]*audio.PcmEvent),
		LastKoe:             [2]int32{-1, 0},
		Chosen:              -1,
		WipeClosesWindows:   gameexe.IntOr("WAIP_WINDOWCLOSE", 0) != 0,
		GrpClosesWindows:    gameexe.IntOr("GRPCOM_WINDOWCLOSE", 0) != 0,
	}
	if name, ok := gameexe.Str("CGTABLE_FILENAME"); ok && name != "" {
		if data, ok := sys.Resources.Read(format.KindData, name); ok {
			table := &format.CgTable{}
			if err := table.Load(data); err == nil {
				sys.CgTable = table
			}
		}
	}
	return sys
}

// newInput and newUI keep the constructor readable and let tests inject
// different input sources later.
func newInput() *sysenv.Input {
	input := sysenv.NewInput()
	return &input
}

func newUI() *sysenv.Ui {
	ui := sysenv.NewUi()
	return &ui
}

// Now is the engine clock in milliseconds.
func (s *Sys) Now() uint64 { return s.Clock.Now() }

// Random returns a uniformly distributed number in min..=max (either
// order), using splitmix64 like the reference.
func (s *Sys) Random(min, max int32) int32 {
	low, high := min, max
	if low > high {
		low, high = high, low
	}
	s.Rng += 0x9e3779b97f4a7c15
	z := s.Rng
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	span := uint64(int64(high) - int64(low) + 1)
	return int32(int64(low) + int64(z%span))
}

// ShouldFastForward reports whether text and waits should be skipped right
// now: the host's fast forward, Ctrl held (#CTRL_USE), or skip mode over
// text already read.
func (s *Sys) ShouldFastForward() bool {
	return s.FastForward ||
		(s.CtrlKeySkip && s.Input.Ctrl) ||
		(s.Syscom.SkipMode && s.Syscom.SkipModeAllowed && s.Text.KidokuRead())
}

// TakeSavepoint snapshots every subsystem's saveable state.
func (s *Sys) TakeSavepoint() {
	s.Text.TakeSavepoint()
	s.Gfx.TakeSavepoint()
}

// VoicePlaying reports whether a voice is playing (auto mode waits for it).
func (s *Sys) VoicePlaying() bool { return s.Sound.KoePlaying(s.Now()) }

// PlaySE plays interface sound #SE.nnn (0 hover, 1 decide, ...).
func (s *Sys) PlaySE(index int32) {
	if s.ShouldFastForward() {
		return
	}
	// A missing sound file is not worth interrupting the game for.
	if name, ok := s.Sound.SeFile(index); ok {
		s.SyncAudioSettings()
		if clip := s.Clip(name, format.KindWav); clip.Path != "" {
			s.Sound.SePlay(s.Now(), index, clip)
		}
	}
}

// ResetPresentation clears what is on screen and playing (load, return to
// menu).
func (s *Sys) ResetPresentation() {
	s.stopHikBackground()
	s.StopMovie()
	s.finishPolledButtons()
	s.Selection = nil
	s.InMenu = false
	s.shakes = shkCmdShakes{}
	s.ScreenZoom = nil
	s.CapturedScreen = nil
	s.SaveThumbnail = nil
	if s.UI.Overlay != nil {
		s.UI.Overlay = nil
	}
	s.UI.Requests = nil
	s.Text.Reset()
	s.Gfx.Reset()
	s.Gfx.RefreshRequested = true
}

// RequestFadeOut makes the session fade the screen before the next scene.
func (s *Sys) RequestFadeOut() { s.FadeOutRequested = true }

// StopMovie cancels the running movie.
func (s *Sys) StopMovie() {
	if s.Movie != nil {
		s.Gfx.RefreshRequested = true
	}
	s.Movie = nil
	s.Sound.MovieStop()
}

// LoadImage resolves and decodes a game image, registering it with Gfx so
// object commands can address it by name. The host owns file access; this is
// the one place that ties Resources to the graphics cache.
func (s *Sys) LoadImage(name string) (format.Image, bool) {
	if strings.TrimSpace(name) == "" {
		return format.Image{}, false
	}
	key := strings.ToLower(strings.TrimSpace(name))
	if image, ok := s.Gfx.Image(key); ok {
		return image, true
	}
	data, ok := s.Resources.Read(format.KindImage, name)
	if !ok {
		return format.Image{}, false
	}
	image, err := format.DecodeImage(data)
	if err != nil {
		if s.Log != nil {
			s.Log("image %s: %v", name, err)
		}
		return format.Image{}, false
	}
	s.Gfx.SetImage(key, image)
	return image, true
}


// The reference retains decoded bitmaps in numbered preload buffers even
// when the ordinary lookup cache is recycled.
func (s *Sys) preloadImage(slot int32, name string) error {
	image, ok := s.LoadImage(name)
	if !ok {
		return fmt.Errorf("reallive: could not preload image %q", name)
	}
	s.Gfx.Preloaded[slot] = gfx.PreloadedImage{Name: name, Image: image}
	return nil
}
