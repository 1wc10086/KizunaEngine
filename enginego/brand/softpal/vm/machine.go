package vm

import (
	"fmt"

	"kizuna/enginego/brand/softpal/config"
	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/gfx"
	"kizuna/enginego/brand/softpal/script"
)

// Native VM geometry, recovered from Game.exe. The banks are flat i32 arrays
// addressed by script operands; keeping the same sizes means a script that
// indexes near the end behaves like the original instead of panicking.
const (
	defaultVarCount   = 0x10000
	defaultStackLimit = 0x10000
	defaultMemSize    = 0x10000
	maxFrameEvents    = 64
)

// Assets is everything the VM needs from the game image for one run. Byte
// slices are read-only; the VM keeps its own writable shadows.
type Assets struct {
	Script  script.ScriptImage
	Points  script.PointTable
	FileDat []byte
	TextDat []byte
	MemDat  []byte
	// GraphicDat is optional; older releases ship no graphic index.
	GraphicDat []byte
	GraphicIndex format.GraphicIndex
	// Registered is true for the newer SoftPAL DLL profile with a registered
	// command table; it changes extcall numbering and several contracts.
	Registered bool
	// Extended marks the later extension set (millisecond clock at 18:121,
	// different SE argument layout).
	Extended bool
	// TextDatMultilingual marks the FHD UTF-16 text pool with one field per
	// language joined by U+203B.
	TextDatMultilingual bool
	// NLS is the archive text encoding selected for the game.
	NLS format.Nls
	// FileLayout is the probed File.dat slot layout.
	FileLayout FileDatLayout
	SystemINI  config.IniFile
	OutlineFont *gfx.OutlineFont
	Width, Height int32
	ImageLayout func(string) (ImageLayout, bool)
	RenderTarget func(*Sprite, []Sprite) bool
	CopySpritePixels func(Sprite) (Thumbnail, bool)
	SaveCheckpoint func(*Machine, bool)
	NextHistoryCheckpoint func() int32
	WriteHistoryCheckpoint func(int32, []byte) error
	ReadHistoryCheckpoint func(int32) ([]byte, error)
	HistoryCheckpointExists func(int32) bool
	ReadVoicePlaylist func(string) ([]string, bool)
	VoiceUnit func(string) (int32, bool)
	AudioSampleRate func(string) int32
	HostStatus func(index uint16, selector int32) uint64
	WriteSystemData func(*Machine) error
	DeleteSaveSlot func(int32) bool
	CopySaveSlot func(int32, int32) bool
	CaptureThumbnail func(string)
	Thumbnail func(int32) Thumbnail

	// Read-only access to installation resources stays behind VM inputs.
	// The session owns archive handles and invalidates its caches on a switch.
	OpenResource         func(string) ([]byte, error)
	ResourceExists       func(string) bool
	SelectArchiveProfile func(int) error
}

// Machine is one running Sv20 script context.
//
// The original VM is a single global object with fixed banks; every field here
// corresponds to a recovered offset family from the reference. Subsystems are
// embedded by value because exactly one instance exists per machine and their
// methods naturally mutate it.
type Machine struct {
	PC      uint32
	EntryPC uint32

	// Vars are the 0x10000 general slots addressed by kind-0x4 operands.
	Vars []int32
	// Stack is the value stack used by push/pop and extcall arguments.
	Stack []int32
	// ArgumentStack holds packed call arguments (pack_args/drop_args).
	ArgumentStack []int32
	// CallStack stores return PCs for gosub.
	CallStack []uint32
	// ArgumentBase is the frame base added to kind-0x5 bank addresses.
	ArgumentBase int32

	DrawableSerial uint32
	Status   Status
	CurrentWait Wait
	Messages [8]scriptMessage

	// The three script-visible memory banks.
	UserMem   []int32
	SystemMem []int32
	TempMem   []int32
	// MemDatWords is the writable shadow of Mem.dat (the original file is
	// also used as mutable work storage by scripts).
	MemDatWords []int32
	// MemoryStateStack models the native memory_stack_push/pop pair, which
	// snapshots only the temp work bank, never user/system memory.
	MemoryStateStack [][]int32
	// ListPointStack backs list_stack_push_point/pop_count.
	ListPointStack []uint32

	// TimeMS is the PAL clock injected by the host once per frame.
	TimeMS uint32
	// FrameEvents collects per-frame diagnostics (capped).
	FrameEvents []FrameEvent
	// Input is this frame's input edges.
	Input Input

	// ExtcallDstRaw is the destination variable slot of the running extcall.
	ExtcallDstRaw uint32
	// ExtcallInstrSize is 12 for a generic extcall and 4 for an aliased
	// primary opcode; scripts can observe it through a few extcalls.
	ExtcallInstrSize uint32

	// PendingJumpPoint is a menu continuation target injected before the next
	// slice; PendingGosubPoints are button callbacks queued by extcalls.
	PendingJumpPoint   *uint32
	PendingGosubPoints []uint32
	modalReturn *modalReturn
	ShortcutGateSet bool
	ShortcutGateMS uint32

	// Wait bookkeeping for the wait/wait_sync family (category 23).
	WaitSyncBeginMS uint32
	WaitSyncRelease *waitSyncRelease
	WaitTimeStack   []uint32

	// Profile flags copied from Assets for handlers that branch on them.
	Registered bool
	Extended   bool

	// Host facts handlers can query.
	HostActive      bool
	HostTouch       bool
	HostGPURenderer bool
	// SkipState caches this frame's GetSkipState value.
	SkipState int32
	SkipEnabled bool
	AutoMode bool
	// ReadTextIDs is the read-text bitmap persisted across sessions.
	ReadTextIDs map[uint32]bool
	// CurrentLineRead mirrors native text+0x858.
	CurrentLineRead bool
	// TextLang selects the field of a multilingual text record (0 jp, 1 cn, 2 tc).
	TextLang int

	// Subsystems. Each owns its state and is extended by the matching
	// *_ext.go file; the machine only wires them together.
	Text    TextSystem
	Sprites SpriteSystem
	Backbuffer *Sprite
	Audio   AudioSystem
	Select  SelectSystem
	Save    SaveSystem
	Buttons ButtonSystem
	System  SystemState
	Files   FileSystem
	Strings StringSystem
	History HistorySystem
	HistoryRestored bool
	Tips    TipsSystem
	Action  ActionSystem
	Thread  ThreadSystem
	inThread bool
	advWait bool
	Random  RandomState
	Font    FontSystem
	Movie   MovieSystem
	Run     RunSystem
	Effects WindowEffects

	// Fault is the message of the last fatal error, mirrored into Status.
	Fault string
}

// Boot creates a machine positioned at entryPC, mirroring the native context
// initialisation: zeroed banks, empty stacks and default subsystem state.
func Boot(entryPC uint32) *Machine {
	m := &Machine{
		PC:          entryPC,
		EntryPC:     entryPC,
		Vars:        make([]int32, defaultVarCount),
		UserMem:     make([]int32, defaultMemSize),
		SystemMem:   make([]int32, defaultMemSize),
		TempMem:     make([]int32, defaultMemSize),
		ReadTextIDs: make(map[uint32]bool),
		HostActive:  true,
		Status:      Status{Kind: StatusRunning, PC: entryPC},
		Text:        newTextSystem(),
		Sprites:     newSpriteSystem(),
		Audio:       newAudioSystem(),
		Select:      newSelectSystem(),
		Save:        newSaveSystem(),
		Buttons:     newButtonSystem(),
		System:      newSystemState(),
		Files:       newFileSystem(),
		Strings:     newStringSystem(),
		History:     newHistorySystem(),

		Action:      newActionSystem(),
		Random:      newRandomState(2048, 0x6D2B79F5),
		Font:        newFontSystem(),
	}
	m.Audio.Voice.Percent = m.Text.VoiceVolume
	return m
}

// LoadMemDat installs the Mem.dat image as the writable word shadow.
func (m *Machine) LoadMemDat(bytes []byte) {
	words := (len(bytes) + 3) / 4
	m.MemDatWords = make([]int32, words)
	for i := 0; i < words; i++ {
		var v uint32
		for j := 0; j < 4; j++ {
			if off := i*4 + j; off < len(bytes) {
				v |= uint32(bytes[off]) << (8 * j)
			}
		}
		m.MemDatWords[i] = int32(v)
	}
}

// SetInput replaces this frame's input edges.
func (m *Machine) SetInput(in Input) {
	in.suppress(m.System.InputCancelKeys, m.System.InputCancelExtended)
	m.Input = in
}

// SetTime injects the host clock.
func (m *Machine) SetTime(ms uint32) {
	m.TimeMS = ms
	if !m.buttonInputBlocked() {
		m.System.ButtonBlockDuration = 0
	}
	m.expireButtonLocks()
	m.commitFinishedMotions()
	m.expireSpriteTransitions()
	m.tickRasterEffects()
	m.tickBGVStops()
}

// Resume clears a wait so the next RunFrame continues the script. The host
// calls it once it decided the wait is satisfied (input pushed, timer done,
// voice idle, ...).
func (m *Machine) Resume() {
	if m.Status.Kind == StatusWaitClick || m.Status.Kind == StatusWaitFrame {
		m.Status = Status{Kind: StatusRunning, PC: m.PC}
	}
	m.CurrentWait = Wait{}
}

// WaitingOn reports the wait that currently parks the machine, if any.
func (m *Machine) WaitingOn() (Wait, bool) {
	return m.CurrentWait, m.CurrentWait.Kind != WaitNone
}

// RunFrame executes up to budget instructions. It is the Go equivalent of
// ScriptRuntime::run_frame: pending continuations are injected first, then the
// interpreter runs until the budget, a wait, or a blocking status.
func (m *Machine) RunFrame(a *Assets, budget int) Tick {
	if m.Status.Kind == StatusHalted || m.Status.Kind == StatusUnsupportedCommand ||
		m.Status.Kind == StatusUnsupportedExtCall || m.Status.Kind == StatusFaulted ||
		m.Status.Kind == StatusWaitFrame || m.Status.Kind == StatusWaitClick {
		return Tick{Status: m.Status}
	}
	if budget <= 0 {
		budget = 16384
	}
	// A running movie gates the script: the original frame callback returns
	// while the PAL movie graph owns the frame, so script instructions must
	// not execute behind the video. The host finishes playback via
	// FinishMovie, which clears the flag.
	if m.Movie.Playing {
		return Tick{Status: m.Status}
	}
	m.FrameEvents = m.FrameEvents[:0]

	if m.PendingJumpPoint != nil {
		if pc, ok, err := a.Points.ResolveTargetPC(*m.PendingJumpPoint); err == nil && ok {
			m.PC = pc
		}
		m.PendingJumpPoint = nil
	}
	m.injectButtonCallbacks(a)

	executed := 0
	for executed < budget {
		m.advWait = false
		result, wait := m.step(a)
		switch result {
		case StepContinue:
			executed++
			if ret := m.modalReturn; ret != nil && m.PC == ret.pc && len(m.CallStack) == ret.depth {
				m.modalReturn = nil
				return Tick{
					Executed: executed,
					Status: Status{Kind: StatusRunning, PC: m.PC},
					ModalReturned: true,
					Events: append([]FrameEvent(nil), m.FrameEvents...),
				}
			}
		case StepBlocked:
			return Tick{
				Executed: executed,
				Status:   m.Status,
				Events:   append([]FrameEvent(nil), m.FrameEvents...),
			}
		case StepBlockedWithWait:
			m.CurrentWait = wait
			m.Status = Status{
				Kind: wait.IsClickWaitStatus(),
				PC:   m.PC,
			}
			return Tick{
				Executed: executed,
				Status:   m.Status,
				Wait:     wait,
				HasWait:  true,
				AdvWait:  m.advWait,
				Events:   append([]FrameEvent(nil), m.FrameEvents...),
			}
		}
	}
	m.Status = Status{Kind: StatusRunning, PC: m.PC}
	return Tick{
		Executed: executed,
		Status:   m.Status,
		Events:   append([]FrameEvent(nil), m.FrameEvents...),
	}
}

// IsClickWaitStatus maps a wait onto the parked status kind.
func (w Wait) IsClickWaitStatus() StatusKind {
	if w.IsClickWait() {
		return StatusWaitClick
	}
	return StatusWaitFrame
}

type modalReturn struct {
	pc    uint32
	depth int
}

// InterruptWait starts a queued button gosub without advancing the text
// underneath it. RunFrame detects the matching return before resuming ADV.
func (m *Machine) InterruptWait(a *Assets) bool {
	if m.modalReturn != nil {
		return false
	}
	for len(m.PendingGosubPoints) > 0 {
		point := m.PendingGosubPoints[0]
		m.PendingGosubPoints = m.PendingGosubPoints[1:]
		pc, ok, err := a.Points.ResolveTargetPC(point)
		if err != nil || !ok || pc == m.PC || uint64(pc)+4 > uint64(a.Script.Len()) {
			continue
		}
		m.modalReturn = &modalReturn{pc: m.PC, depth: len(m.CallStack)}
		m.CallStack = append(m.CallStack, m.PC)
		m.PC = pc
		m.Resume()
		return true
	}
	return false
}

// injectButtonCallbacks pushes queued button gosub targets onto the call stack
// and jumps to them, matching the native per-frame callback injection.
func (m *Machine) injectButtonCallbacks(a *Assets) {
	for len(m.PendingGosubPoints) > 0 {
		point := m.PendingGosubPoints[0]
		m.PendingGosubPoints = m.PendingGosubPoints[1:]
		pc, ok, err := a.Points.ResolveTargetPC(point)
		if err != nil || !ok {
			continue
		}
		m.CallStack = append(m.CallStack, m.PC)
		m.PC = pc
		break
	}
}

// Faultf records a fatal VM error.
func (m *Machine) Faultf(format string, args ...any) {
	m.Fault = fmt.Sprintf(format, args...)
	m.Status = Status{Kind: StatusFaulted, PC: m.PC, Message: m.Fault}
}

// pushEvent appends a diagnostic event while the cap allows it.
func (m *Machine) pushEvent(ev FrameEvent) {
	if len(m.FrameEvents) < maxFrameEvents {
		m.FrameEvents = append(m.FrameEvents, ev)
	}
}
