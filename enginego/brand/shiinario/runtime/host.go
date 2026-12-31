package runtime

import "kizuna/enginego/core"

// Host is the game around the script machine. It is intentionally small and
// free of Flutter, WARC or codec types: the session layer implements it over
// its archive/VFS and bridges the optional media sinks below to the player.
//
// File names cross this boundary as the scripts wrote them: Shift-JIS bytes in
// a Go string, Windows separators and arbitrary case. The Host owns path
// validation, archive mounting and translation. ReadFile looks in mounted
// archives first and then in the game folder, as IScnHost::ReadFile does.
type Host interface {
	// ReadFile reads a game file by the engine's rules (archives, then folder).
	ReadFile(name string) ([]byte, bool)
	// ReadLooseFile reads a file from the game folder itself (RIO.INI,
	// SETUP.INI, movie files).
	ReadLooseFile(name string) ([]byte, bool)
	// LooseFileSize is ReadLooseFile's length without reading the file.
	LooseFileSize(name string) (int64, bool)
	// SaveFolder is the absolute folder where this game's save data goes.
	SaveFolder() string
	ReadSaveFile(name string) ([]byte, bool)
	WriteSaveFile(name string, data []byte) error
	DeleteSaveFile(name string) error
	// MoveSaveFile renames a save when it exists and the target does not.
	MoveSaveFile(from, to string) bool
	// MessageBox returns a Windows-style button id (1 OK, 2 cancel, 6 yes,
	// 7 no). It MUST NOT block: the Go call is serialized behind the C API, so
	// waiting for a Flutter/UI answer here would deadlock. Return a sensible
	// default immediately; implement DialogSink to deliver the real dialog and
	// Machine.AnswerDialog to answer it asynchronously.
	MessageBox(text, caption string, kind int) int
	// Milliseconds is a monotonic clock used by sleeps and engine timers.
	Milliseconds() uint32
	// Active reports whether the game window is in front.
	Active() bool
	// MouseButtons has bit 0 left, bit 1 right, bit 2 middle.
	MouseButtons() int
	MousePosition() (x, y int)
	SetMousePosition(x, y int)
	ShowPointer(show bool)
	// KeyDown reports a held virtual key (GetAsyncKeyState).
	KeyDown(vk int) bool
	// Joystick returns joystick 0: X and Y in [0, 65535], buttons bit 0 = 1.
	Joystick() (Joystick, bool)
	SetTitle(title string)
	SetFullScreen(fullScreen bool)
}

// Joystick is the engine's ScnJoystick: axes centred at 32767.
type Joystick struct {
	X, Y, Buttons int
}

// FrameSink optionally receives presented screen frames. Present is called at
// most once per Machine.RunFrame that actually presented a picture; Pixels is
// borrowed and valid until the next RunFrame. Format is "bgr24", "bgra32",
// "rgb16" or "gray8" according to Config.Bpp. Dirty is the changed rectangle,
// in the same orientation as Pixels (y down). A graphics family package fills
// Machine.Framebuffer; the base package presents a black buffer.
type FrameSink interface {
	Present(Frame)
}

// AudioSink optionally receives audio commands. Data may be nil when Name
// identifies a virtual game asset: the session should extract/materialise the
// name through its archive layer and let Flutter decode/mix it. Machine never
// sends decoded PCM.
type AudioSink interface {
	Audio(AudioCommand)
}

// VideoSink optionally receives movie commands. As with AudioSink, Name is the
// preferred locator and Data is only an optional in-memory copy.
type VideoSink interface {
	Video(VideoCommand)
}

// TextRun is core.TextRun, the shared semantic text unit the Flutter overlay
// and core.TextRunReporter already speak. Runtime does not rasterise glyphs:
// it selects a record, decodes the script's Shift-JIS text to UTF-8 and emits
// semantic runs with layout/style hints (size, colour, outline, shadow,
// alignment, width, family). A font-metrics callback, when a family package
// needs it, stays separate from this visual run stream.
type TextRun = core.TextRun

// TextSink optionally receives semantic text runs for the frame just produced.
// Runs is borrowed for the duration of the call; append a copy when retaining
// it. This maps directly onto core.TextRunReporter: the session records the
// runs produced while composing one frame and returns them in OpFrame.
type TextSink interface {
	Text(runs []TextRun)
}

// DialogRequest is a non-blocking message box request. ID is assigned by the
// machine; AnswerDialog(ID, button) resolves it. UTF8Text/UTF8Caption are the
// decoded forms, Text/Caption keep the script bytes for translation-aware
// hosts.
type DialogRequest struct {
	ID          int
	Slot        int
	Text        string
	Caption     string
	UTF8Text    string
	UTF8Caption string
	Kind        int
}

// DialogSink optionally receives message boxes asynchronously. A host that
// implements it MUST NOT block the goroutine that calls SubmitDialog; the
// machine yields the script task until Machine.AnswerDialog supplies a button.
type DialogSink interface {
	SubmitDialog(DialogRequest)
}

// ArchiveMounter optionally implements 00DD/00DF archive mounting. False means
// the archive was not found; the machine does not treat that as a fault.
type ArchiveMounter interface {
	MountArchive(name string, mount bool) bool
}

// AudioRole is the channel class a script sound belongs to. It mirrors the
// player's KzAudioKind distinctions so Flutter can route BGM, SE and voice to
// the correct mixer channel without guessing from the asset name.
type AudioRole uint8

const (
	AudioRoleUnknown AudioRole = iota
	AudioRoleBGM
	AudioRoleSE
	AudioRoleVoice
	AudioRoleMovie
)

// AudioKind is the operation an AudioCommand asks for.
type AudioKind uint8

const (
	AudioOpen AudioKind = iota
	AudioRelease
	AudioPlay
	AudioStop
	AudioPause
	AudioResume
	AudioSetVolume
	AudioStatus
)

// AudioCommand is one engine audio request. Channel is the script's logical
// channel/index; Handle is the engine's opaque buffer/stream number. Volume is
// in hundredths of a decibel where the script opcode uses that scale (-10000
// silent to 0), otherwise the script's 0..100 volume. StartOffsetMs is the
// playback start requested by the script when it has one.
type AudioCommand struct {
	Kind          AudioKind
	Role          AudioRole
	Group         string
	Name          string
	Data          []byte
	Channel       int
	Handle        int
	Volume        int
	Decibels      bool // Explicit scale override for 06E0, including 0 dB.
	Loop          bool
	StartOffsetMs int
}

// NotifyAudioCompleted reports that the host finished a non-looping sound
// started by an AudioOpen/AudioPlay command. The machine records the
// completion so a script opcode that polls a buffer's status (or a wait handler
// in an audio family package) can observe it. Calling it for a loop or an
// unknown handle is harmless.
func (m *Machine) NotifyAudioCompleted(handle int) {
	if m == nil {
		return
	}
	m.mediaMu.Lock()
	m.audioCompleted[handle] = true
	m.audioPlaying[handle] = false
	m.mediaMu.Unlock()
}

// AudioCompleted reports whether the host has reported handle finished since
// the last script status read. Family packages should call TakeAudioCompleted
// when they need a one-shot acknowledgement.
func (m *Machine) AudioCompleted(handle int) bool {
	if m == nil {
		return false
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.audioCompleted[handle]
}

// TakeAudioCompleted consumes a completion report.
func (m *Machine) TakeAudioCompleted(handle int) bool {
	if m == nil {
		return false
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	completed := m.audioCompleted[handle]
	delete(m.audioCompleted, handle)
	return completed
}

// MovieState is the engine's movie state word (ScnVm.Movie: 0 none, 1
// stopped, 2 paused, 3 running).
type MovieState int

const (
	MovieNone MovieState = iota
	MovieStopped
	MoviePaused
	MovieRunning
)

// NotifyMovieDone reports that Flutter finished (or closed) a movie handle.
// Session can then answer MovieFinisher and a waiting script can resume; the
// machine marks the handle stopped and clears the active-movie slot.
func (m *Machine) NotifyMovieDone(handle int) {
	if m == nil {
		return
	}
	m.mediaMu.Lock()
	m.movieStates[handle] = MovieStopped
	if m.activeMovie == handle {
		m.activeMovie = -1
	}
	m.mediaMu.Unlock()
}

// ActiveMovie returns the handle of the movie currently playing, or -1.
func (m *Machine) ActiveMovie() int {
	if m == nil {
		return -1
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.activeMovie
}

// MovieActive reports whether handle is playing.
func (m *Machine) MovieActive(handle int) bool {
	if m == nil {
		return false
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.movieStates[handle] == MovieRunning
}

// MovieStatus returns the engine state for handle.
func (m *Machine) MovieStatus(handle int) MovieState {
	if m == nil {
		return MovieNone
	}
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.movieStates[handle]
}

// VideoKind is the operation a VideoCommand asks for.
type VideoKind uint8

const (
	VideoOpen VideoKind = iota
	VideoClose
	VideoPlay
	VideoStop
	VideoPause
	VideoResume
	VideoState
	VideoSeek
)

// VideoCommand is one engine movie request. Name is the script's asset name;
// Data, when present, is an optional copy of the file bytes. Channel and Handle
// identify the script's movie slot; StartOffsetMs is the requested seek.
type VideoCommand struct {
	SurfaceFrames bool
	Kind          VideoKind
	Name          string
	Data          []byte
	Channel       int
	Handle        int
	Loop          bool
	StartOffsetMs int
}

// Rect is a half-open screen rectangle. Empty when R <= L or B <= T.
type Rect struct {
	L, T, R, B int
}

// Empty reports whether the rectangle has no pixels.
func (r Rect) Empty() bool { return r.R <= r.L || r.B <= r.T }

// Width returns R-L, which is zero or negative for an empty rectangle.
func (r Rect) Width() int { return r.R - r.L }

// Height returns B-T, which is zero or negative for an empty rectangle.
func (r Rect) Height() int { return r.B - r.T }

// Frame is one presented screen image. Pixels are in Format's byte order and
// Stride bytes per row; the machine reuses the backing buffer between frames.
type Frame struct {
	Width  int
	Height int
	Stride int
	Format string
	Pixels []byte
	Gen    uint64
	Dirty  Rect
}

// InputKind is the type of a queued input event.
type InputKind uint8

const (
	InputKeyDown InputKind = iota
	InputKeyUp
	InputMouseMove
	InputMouseDown
	InputMouseUp
	InputMouseWheel
	InputFocus
	InputClose
	InputTimer
)

// InputEvent updates the machine's input state. PostInput applies it
// immediately; the scheduler observes it at the next round/frame boundary,
// matching how the engine polls DirectInput between instructions.
type InputEvent struct {
	Kind   InputKind
	Key    int
	X, Y   int
	Button int // 1 left, 2 right, 4 middle
	Delta  int // wheel delta (WHEEL_DELTA units; positive = away from user)
	Active bool
	ID     int // InputTimer's timer id
}

// EventKind is a host-to-script notification not modelled as an InputEvent.
type EventKind uint8

const (
	EventActivate EventKind = iota
	EventDeactivate
	EventClose
	EventToggleFullScreen
)

// Event is a window notification.
type Event struct {
	Kind EventKind
}

// NilHost is a Headless Host: no files, no saves, a monotonic clock, no input,
// and no media sinks. It is useful for decoding tests and for callers that only
// inspect the machine before wiring a real Host.
type NilHost struct{}

func (NilHost) ReadFile(string) ([]byte, bool)           { return nil, false }
func (NilHost) ReadLooseFile(string) ([]byte, bool)      { return nil, false }
func (NilHost) LooseFileSize(string) (int64, bool)       { return 0, false }
func (NilHost) SaveFolder() string                       { return "" }
func (NilHost) ReadSaveFile(string) ([]byte, bool)       { return nil, false }
func (NilHost) WriteSaveFile(string, []byte) error       { return nil }
func (NilHost) DeleteSaveFile(string) error              { return nil }
func (NilHost) MoveSaveFile(string, string) bool         { return false }
func (NilHost) MessageBox(string, string, int) int       { return 1 }
func (NilHost) Milliseconds() uint32                     { return 0 }
func (NilHost) Active() bool                             { return true }
func (NilHost) MouseButtons() int                        { return 0 }
func (NilHost) MousePosition() (int, int)                { return 0, 0 }
func (NilHost) SetMousePosition(int, int)                {}
func (NilHost) ShowPointer(bool)                         {}
func (NilHost) KeyDown(int) bool                         { return false }
func (NilHost) Joystick() (Joystick, bool)               { return Joystick{}, false }
func (NilHost) SetTitle(string)                          {}
func (NilHost) SetFullScreen(bool)                       {}
