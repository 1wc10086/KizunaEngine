package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// Machine is one running ShiinaRio SCN interpreter instance. It owns the
// address space shared with vm.TaskSet, the decoder, the operand/named/heap
// state, the scheduler and the host boundary.
//
// Scheduler invariants (these are the rules the rest of the package relies on):
//
//  1. There are exactly 1000 slots (vm.SlotCount) and each slot is both a
//     module and a task. Slot indices never move; slot 0 is the boot script.
//  2. A frame consists of rounds. In one round every slot from 0 through
//     ActiveCount-1 is visited in ascending order. ActiveCount is the highest
//     running slot plus one, not the number of running tasks, so a high slot
//     keeps lower slots in the scan even when they are stopped.
//  3. A task runs instructions until it yields: 0034, the per-round instruction
//     budget, an explicit StatusYieldRound, a wait (StatusWait), quitting, a
//     text step, or a script error that is passed over. A yield from 0034 or
//     the budget does not end the frame; the task continues in the next round.
//  4. A wait rewinds PC to Current, so the waiting instruction runs again. It
//     also marks the frame presented. In old engines (version < 236) any wait
//     ends the frame after the round; in later engines presentation or a
//     repeated mouse read ends it instead. If text advanced this round, the
//     frame does not end yet.
//  5. A frame runs at most MaxRounds rounds. The default is 20000, matching
//     ScnVm::RunFrame.
//  6. All script addresses and integers are 32-bit and wrap. Stack slots hold
//     1000 dwords; SP starts at 1000 and a push decrements it.
//  7. Handlers never mutate a task's PC after returning StatusWait; the
//     scheduler owns that rewind. Branch handlers do set PC directly, exactly
//     as the C++ handlers do.
type Machine struct {
	cfg         Config
	host        Host
	version     int
	versionText string
	ops         *vm.Opcodes
	space       *vm.AddressSpace
	tasks       *vm.TaskSet
	decoder     *vm.Decoder
	decodingTask *vm.Task
	decoded     [2048]decodedInstruction
	handlers    handlerRegistry
	gaiji       gaiji.Table

	budget    int
	maxRounds int

	quit              bool
	closeRequested    bool
	frameNumber       uint64
	rounds            int64
	frameRounds       int
	frameShown        bool
	taskWaited        bool
	mousePolledAgain  bool
	textWentOn        bool
	yieldEvery        bool
	sleepRequested    int32
	scriptErrorReports int32
	fileWritesEnabled bool
	switchD382        int32
	global13B5198     int32
	global13B519C     int32
	background        bool

	// Script heap.
	blocks     map[uint32]uint32
	freeRanges map[uint32]uint32
	fileSizes  map[uint32]uint32
	heapTop    uint32
	highTop    uint32
	heapInUse  int64

	// Named variables.
	scopes     [vm.SlotCount][]*namedScope
	freeScopes []*namedScope
	globals    map[string]namedVar
	namedFree  map[int32][]uint32
	namedTop   uint32

	// Engine state.
	randSeed       uint32
	seedGiven      int32
	caseValue      int32
	calcRegisters  map[byte][]float64
	engineGlobals  map[int32]int32
	modules        []moduleImage
	scriptFileReader func(string) ([]byte, bool)
	registryKey    string
	installMode    int32
	installModeSet bool

	// Time, timers and waits.
	clockReads   map[int]clockRead
	taskPaints   map[int]int32
	timeReads    map[int]timeRead
	mouseReads   map[mouseReadKey]int64
	mouseReadsFrame uint64
	inputWaits   map[int]uint32
	buttonWaits  map[int]int32
	sleepStarts  map[int]uint32
	stopwatch    uint32
	engineTimers map[int]engineTimer
	repeatState  map[int]repeatState
	repeatDelay  int32
	repeatSpeed  int32

	// Polled and queued input.
	keys           map[int]bool
	mouseX, mouseY int32
	mouseButtons   int32
	active         bool
	localMouse     bool
	wheelDelta     int32

	// Last executed instruction, for StepReporter/State.
	lastTaskSlot  int
	lastInstruction uint32
	lastOpcode    uint16
	waitKind      WaitKind
	stepSlot      int

	// Text records and the semantic-run sink.
	textRecords  int
	textPending  map[int]pendingText
	textPos      map[int]textPosition
	textStyle    core.TextRun
	lastTextRuns []core.TextRun
	taskTextStep func(task *vm.Task, synchronous bool) (advanced bool)

	// Non-blocking dialogs.
	dialogSeq      int
	pendingDialogs map[dialogKey]int
	dialogAnswers  map[int]int
	dialogSent     map[int]bool

	// Media advances before the frame; script timers run after each round.
	frameHooks []func(*Machine)
	roundHooks []func(*Machine)
	syncDepth  int
	callbackFault error
	// messageSlots mirrors ScnVm::m_messageSlots (op_0849 registrations).
	messageSlots []messageSlot
	// paints counts Paint() completions; 07D1 bumps taskPaints when a paint
	// actually happened, which is what op_03BD observes.
	paints int64
	// lastLine is the Lines tracker (NoteScenario/NoteShownText): the module
	// and offset of the most recently shown scenario text.
	lastLineModule string
	lastLineOffset uint32
	lastLineText   string

	// Presented picture.
	frameBuffer  []byte
	frameStride  int
	frameFormat  string
	frameGen     uint64
	invalidPaint []render.Rect
	painting     bool
	windowDirty  render.Rect
	paintRow     []byte
	glyphRow     []byte

	surfaceText       map[int][]surfaceGlyph
	windowText        []surfaceGlyph
	windowTextChanged bool
	textScratch       []core.TextRun

	// Graphics surfaces (descriptors in script memory, pixels in the heap).
	tables      map[int]uint32
	screenLevel int32
	pagesMade   bool
	pictures     map[int]*render.Picture
	pictureOwned map[int]bool
	spriteCounts  [256]int32
	spriteScratch []render.Sprite
	spriteOrder   []int
	spriteList   int
	spriteListSet int

	// Media state reported back by the host.
	mediaMu        sync.Mutex
	audioCompleted map[int]bool
	audioPlaying   map[int]bool
	audioRoles     map[int]AudioRole
	audioNames     map[int]string
	audioLoop      map[int]bool
	bgm            string
	movieStates    map[int]MovieState
	movieNames     map[int]string
	activeMovie    int

	// ScriptErrorPassed mirrors ScnVm::ScriptErrorPassed: when report mode is
	// off, a script error yields the task and calls this callback.
	ScriptErrorPassed func(string)
}

type moduleImage struct {
	Base uint32
	Size uint32
	File string
}

type decodedInstruction struct {
	base uint32
	code []byte
	instruction *vm.Instruction
}

type clockRead struct {
	Frame  uint64
	Paints int32
	PC     uint32
}

type timeRead struct {
	Frame uint64
	PC    uint32
}

type engineTimer struct {
	Period int32
	Value  int32
	Count  int32
	Start  uint32
}

type repeatState struct {
	Phase int32
	Last  int32
	Start uint32
	Delay int32
}

type pendingText struct {
	Text      []byte
	Record    int
	Surface   int
	X, Y      int
	Left      int
	Immediate bool
}

// textPosition is the record's layout origin set by 0078.
type textPosition struct {
	X, Y, Left int
}

type dialogKey struct {
	Slot    int
	Address uint32
}

// messageSlot is one op_0849 registration: slot runs on message.
type messageSlot struct {
	Message int32
	Slot    int
}

// WaitKind distinguishes why a frame ended waiting, so the session can map the
// engine state onto KzStep instead of treating every wait as the same thing.
type WaitKind uint8

const (
	WaitNone WaitKind = iota
	WaitInput
	WaitTime
	WaitDialog
	WaitMovie
	WaitText
	WaitGeneric
)

// FrameResult is the outcome of one RunFrame call.
type FrameResult struct {
	Quit        bool
	Presented   bool
	SleepMS     int32
	Rounds      int
	FrameNumber uint64
	Frame       Frame
	// Status is the current KzStep-equivalent engine state after this frame:
	// StepContinue, StepAwaitInput, StepWait, StepAwaitMovie or StepFinished.
	Status core.Step
	// Wait explains Status when it is a wait.
	Wait WaitKind
	// CurrentStep is repeated for callers that use the StepReporter vocabulary.
	CurrentStep core.Step
}

// StepResult is the outcome of one debug Step/StepTask call.
type StepResult struct {
	Status        Status
	Slot          int
	Instruction   vm.Instruction
	HasInstr      bool
	ScriptAddress uint32
	Opcode        uint16
}

// NewMachine loads the opcode table for cfg's engine version, creates the
// shared address space and task set, decodes operands with the correct old
// engine rules, and registers the built-in core, system, input and text
// handlers. A nil host becomes NilHost.
func NewMachine(cfg Config, host Host) (*Machine, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if host == nil {
		host = NilHost{}
	}
	version := cfg.EngineVersion
	versionText := cfg.versionText()
	opcodes, err := vm.LoadOpcodes(versionText, cfg.Game)
	if err != nil {
		return nil, fmt.Errorf("runtime: load opcodes for %s: %w", versionText, err)
	}
	space := vm.NewAddressSpace()
	tasks := vm.NewTaskSetWithSpace(space)
	tasks.LargeAddressAware = cfg.LargeAddressAware

	m := &Machine{
		cfg:             cfg,
		host:            host,
		version:         version,
		versionText:     versionText,
		ops:             opcodes,
		space:           space,
		tasks:           tasks,
		budget:          cfg.Budget,
		maxRounds:       cfg.MaxRounds,
		background:      cfg.Background,
		active:          true,
		textRecords:     cfg.TextRecords,
		blocks:          make(map[uint32]uint32),
		freeRanges:      make(map[uint32]uint32),
		fileSizes:       make(map[uint32]uint32),
		heapTop:         heapRegion,
		highTop:         highHeapRegion,
		namedTop:        namedRegion,
		globals:         make(map[string]namedVar),
		namedFree:       make(map[int32][]uint32),
		calcRegisters:   make(map[byte][]float64),
		engineGlobals:   make(map[int32]int32),
		clockReads:      make(map[int]clockRead),
		taskPaints:      make(map[int]int32),
		timeReads:       make(map[int]timeRead),
		mouseReads:      make(map[mouseReadKey]int64),
		inputWaits:      make(map[int]uint32),
		buttonWaits:     make(map[int]int32),
		sleepStarts:     make(map[int]uint32),
		engineTimers:    make(map[int]engineTimer),
		repeatState:     make(map[int]repeatState),
		keys:            make(map[int]bool),
		textPending:     make(map[int]pendingText),
		textPos:         make(map[int]textPosition),
		pendingDialogs:  make(map[dialogKey]int),
		dialogAnswers:   make(map[int]int),
		dialogSent:      make(map[int]bool),
		audioCompleted:  make(map[int]bool),
		audioPlaying:    make(map[int]bool),
		audioRoles:      make(map[int]AudioRole),
		audioNames:      make(map[int]string),
		audioLoop:       make(map[int]bool),
		movieStates:     make(map[int]MovieState),
		movieNames:      make(map[int]string),
		tables:          make(map[int]uint32),
		pictures:        make(map[int]*render.Picture),
		pictureOwned:    make(map[int]bool),
		screenLevel:     -1, // ScnVm.h: m_screenLevel = -1 until the first 0500
		activeMovie:     -1,
		lastTaskSlot:    -1,
		randSeed:        1,
		textStyle:       core.TextRun{Size: 24, Color: 0xFFFFFFFF},
	}
	// Dynamic layouts (SPRITE234 / GLYPH250) need the value of a non-constant
	// operand while decoding. The decoder's Resolve callback reads the task
	// that is currently being decoded, so the closure must be installed after
	// the Machine exists.
	m.decoder = vm.NewDecoder(space, opcodes, vm.DecoderOptions{
		OldEngine: version < 236,
		Resolve: func(operand vm.Operand) (int32, error) {
			task := m.decodingTask
			if task == nil {
				return 0, fmt.Errorf("%w: no current task while decoding a dynamic operand", vm.ErrDynamicOperand)
			}
			return m.Value(task, operand)
		},
	})
	// op_AA82 did not exist before v2.44, so those engines always allow file
	// writes. This mirrors ScnVm's constructor.
	m.fileWritesEnabled = !opcodes.HasLayout(0xAA82)
	if cfg.FileWritesEnabled {
		m.fileWritesEnabled = true
	}
	m.handlers = newHandlerRegistry()
	m.registerCore()
	m.registerSystem()
	m.registerInput()
	m.registerText()
	m.registerGraphics()
	m.registerPicturesSprites()
	return m, nil
}

// Config returns the validated configuration.
func (m *Machine) Config() Config { return m.cfg }

// Host returns the host boundary.
func (m *Machine) Host() Host { return m.host }

// SetScriptFileReader installs the script file lookup, which also resolves
// the currently mounted virtual disc. Module loading uses the host directly.
func (m *Machine) SetScriptFileReader(read func(string) ([]byte, bool)) {
	m.scriptFileReader = read
}

// ReadScriptFile opens a resource through the script's current file system.
func (m *Machine) ReadScriptFile(name string) ([]byte, bool) {
	if m.scriptFileReader != nil {
		return m.scriptFileReader(name)
	}
	return m.host.ReadFile(name)
}

// Version returns the numeric engine version.
func (m *Machine) Version() int { return m.version }

// VersionText returns the RIO.INI-style version string.
func (m *Machine) VersionText() string { return m.versionText }

// Opcodes returns the selected immutable opcode table.
func (m *Machine) Opcodes() *vm.Opcodes { return m.ops }

// Space returns the shared flat address space. Family packages need it for
// their own memory access; scripts and this package see the same bytes.
func (m *Machine) Space() *vm.AddressSpace { return m.space }

// Tasks returns the fixed task set.
func (m *Machine) Tasks() *vm.TaskSet { return m.tasks }

// Task returns slot i, or nil when out of range.
func (m *Machine) Task(i int) *vm.Task { return m.tasks.Slot(i) }

// OldEngine reports the v2.34/v2.33-era scheduling rules (version < 236).
func (m *Machine) OldEngine() bool { return m.version < 236 }

// FrameNumber returns the number of RunFrame calls so far.
func (m *Machine) FrameNumber() uint64 { return m.frameNumber }

// Rounds returns the total rounds run.
func (m *Machine) Rounds() int64 { return m.rounds }

// FrameRounds returns the rounds run in the current/last frame.
func (m *Machine) FrameRounds() int { return m.frameRounds }

// Quit reports whether an end-with-value or close request ended the game.
func (m *Machine) Quit() bool { return m.quit }

// FileWritesEnabled reports whether the selected engine allows script saves.
// Newer scripts turn this on themselves with opcode AA82.
func (m *Machine) FileWritesEnabled() bool { return m.fileWritesEnabled }

// Register adds or replaces a handler for op for all versions.
func (m *Machine) Register(op uint16, handler Handler) {
	m.handlers.registerBase(op, handler)
}

// RegisterForVersionRange adds a handler that takes precedence for versions
// minVersion..maxVersion (inclusive). The latest matching registration wins.
func (m *Machine) RegisterForVersionRange(minVersion, maxVersion int, op uint16, handler Handler) {
	m.handlers.registerRange(minVersion, maxVersion, op, handler)
}

// HandlerFor returns the handler that would run opcode op on this machine's
// engine version, or nil when none is registered (ScnVm::HandlerFor). Family
// packages use it to wrap a base handler without replacing it blindly: the
// old-engine PolledOld wrappers in miscops capture the later handler this
// way, exactly as ScnVm.Engine234 saves m_handlers[op] into m_polledLater.
func (m *Machine) HandlerFor(op uint16) Handler { return m.handlers.lookup(m.version, op) }

// HasHandler reports whether an opcode has a handler for this version.
func (m *Machine) HasHandler(op uint16) bool { return m.handlers.has(m.version, op) }

// LoadBootModule loads file into slot 0 and starts it as the boot task.
func (m *Machine) LoadBootModule(file string) error {
	if err := m.LoadModule(0, file, true); err != nil {
		return err
	}
	m.LeaveScopes(0, -1)
	return nil
}

// LoadModule reads the named game file through Host and loads it into slot.
// start marks the task running. Code is written into the shared address space
// at the next free code-region address; module images are recorded for fault
// diagnostics. This ports ScnVm::LoadModule's state changes, with file lookup
// delegated to Host.
func (m *Machine) LoadModule(slot int, file string, start bool) error {
	if slot < 0 || slot >= vm.SlotCount {
		return fmt.Errorf("runtime: loadmod slot %d is outside [0,%d)", slot, vm.SlotCount)
	}
	code, ok := m.host.ReadFile(file)
	if !ok {
		return fmt.Errorf("runtime: cannot read module %q", file)
	}
	task, err := m.tasks.LoadModule(slot, code, start)
	if err != nil {
		return err
	}
	m.modules = append(m.modules, moduleImage{Base: task.CodeBase, Size: uint32(len(code)), File: file})
	return nil
}

// RunFrame runs one engine frame with the configured maximum round count.
func (m *Machine) RunFrame() (FrameResult, error) {
	return m.RunFrameWithRounds(m.maxRounds)
}

// RunFrameWithRounds runs one frame with an explicit round cap. The frame
// advances the engine clock only at frame boundaries: sleeps and timers use
// Host.Milliseconds, and tasks that poll it are made to wait across frames so a
// busy-wait loop cannot starve the host.
func (m *Machine) RunFrameWithRounds(maxRounds int) (FrameResult, error) {
	result := FrameResult{FrameNumber: m.frameNumber + 1}
	if m.callbackFault != nil {
		return result, m.callbackFault
	}
	if m.quit {
		result.Quit = true
		return result, nil
	}
	if maxRounds <= 0 {
		maxRounds = m.maxRounds
	}
	m.frameNumber++
	m.roundsAtFrameStart()
	m.frameRounds = 0
	m.frameShown = false
	m.taskWaited = false
	m.mousePolledAgain = false
	m.textWentOn = false
	m.sleepRequested = 0
	m.waitKind = WaitNone
	m.ensureFrameBuffer()
	m.makePages()
	if m.frameGen == 0 {
		m.InvalidateWindow()
	}
	for _, hook := range m.frameHooks {
		hook(m)
	}
	m.PaintWindow()
	m.frameShown = false

	for round := 0; round < maxRounds && !m.quit; round++ {
		if m.closeRequested {
			m.closeRequested = false
			m.quit = true
			break
		}
		m.frameRounds = round + 1
		m.textWentOn = false
		if err := m.runRound(); err != nil {
			// Present what exists before propagating: a faulting first frame
			// must still seed the host with the current display surface, or
			// the player shows black forever (the boot script faults, the
			// session keeps an empty frame, Compose stays silent).
			result.Frame = m.presentFrame()
			result.Presented = true
			result.Rounds = m.frameRounds
			result.FrameNumber = m.frameNumber
			return result, err
		}
		if m.waitKind == WaitDialog {
			break
		}
		m.fireTimers()
		for _, hook := range m.roundHooks {
			hook(m)
		}
		m.PaintWindow()
		if m.callbackFault != nil {
			return result, m.callbackFault
		}
		if m.quit {
			break
		}
		// Rule 4: old engines end a frame at any wait; newer engines end at a
		// presented picture or a repeated mouse read. Text progress suppresses
		// the break so a text step gets another round.
		if (m.OldEngine() && m.taskWaited) || (!m.OldEngine() && (m.frameShown || m.mousePolledAgain)) {
			if !m.textWentOn {
				break
			}
		}
	}
	result.Rounds = m.frameRounds
	result.SleepMS = m.sleepRequested
	result.Quit = m.quit
	result.FrameNumber = m.frameNumber
	result.Status = m.CurrentStatus()
	result.CurrentStep = result.Status
	result.Wait = m.waitKind
	m.publishWindowText()
	if !m.windowDirty.IsEmpty() || m.frameGen == 0 {
		result.Presented = true
		result.Frame = m.presentFrame()
	}
	return result, m.callbackFault
}

// AddFrameHook registers work that runs once before the message pump.
func (m *Machine) AddFrameHook(fn func(*Machine)) {
	m.frameHooks = append(m.frameHooks, fn)
}

// AddRoundHook runs after one SCN round and before WM_PAINT, the location
// where OpenShiina dispatches due script timers.
func (m *Machine) AddRoundHook(fn func(*Machine)) {
	m.roundHooks = append(m.roundHooks, fn)
}

// ClockMs returns the host clock (op_03B6/03BD timebase) for family packages
// such as the event timers.
func (m *Machine) ClockMs() uint32 { return m.clock() }

// NotePaint records that task slot completed a paint via 07D1 (UpdateWindow);
// op_03BD waits when this changed since its last read in the same frame.
func (m *Machine) NotePaint(slot int) { m.taskPaints[slot]++ }

// PaintCount returns a task's 07D1 paint count.
func (m *Machine) PaintCount(slot int) int32 { return m.taskPaints[slot] }

// NoteShownText feeds the Lines tracker: module+offset of the instruction
// that showed text, and the text itself (CP932 bytes as a string).
func (m *Machine) NoteShownText(slot int, address uint32, text []byte) {
	if task := m.tasks.Slot(slot); task != nil {
		m.lastLineModule, _, _ = m.moduleFor(address)
		m.lastLineOffset = address - task.Base
	}
	m.lastLineText = string(text)
}

// LastLine returns the Lines tracker state for os_report("line") equivalents.
func (m *Machine) LastLine() (module string, offset uint32, text string) {
	return m.lastLineModule, m.lastLineOffset, m.lastLineText
}

// StackAddress returns the script address of stack dword index in slot.
func (m *Machine) StackAddress(slot int, index int32) uint32 {
	return stackAddress(slot, index)
}

// RunSlotSync runs a slot to its end synchronously (ScnVm::RunSlotSync):
// used for sort callbacks (0294/0295), timer/message slots and paint slots.
// Text-waiting slots step their 0083 text immediately instead of waiting for
// a key. Returns the slot's exit code; 1 when the slot has no module.
func (m *Machine) RunSlotSync(slot int) int32 {
	if slot < 0 || slot >= vm.SlotCount || m.syncDepth >= 64 {
		return 1
	}
	task := &m.tasks.Slots[slot]
	// 000C registers a label in another module. Such a slot shares its
	// parent's code, so Loaded is false even though the callback is runnable.
	if task.CodeBase == 0 {
		return 1
	}
	m.syncDepth++
	defer func() { m.syncDepth-- }()
	savedFlags := task.Flags
	task.FrameTop = 0
	task.PC = task.Entry
	task.Base = task.CodeBase
	task.Flags = vm.FlagRunning
	for guard := 0; task.Running() && !m.quit && m.callbackFault == nil && guard < 1000000; guard++ {
		for step := 0; (task.Flags&vm.FlagTextWait) != 0 && !m.quit; step++ {
			if step >= 100000 {
				task.Flags &^= vm.FlagTextWait
				break
			}
			m.stepTaskText(task)
		}
		status, err := m.runTask(task)
		if err != nil {
			// Preserve the fault from the callback's own slot so the session can
			// report it with the original opcode and module address.
			m.callbackFault = err
			break
		}
		if status == StatusWait || status == StatusQuit {
			break
		}
	}
	exit := task.ExitCode
	if savedFlags&vm.FlagRunning == 0 {
		task.Flags = 0
	}
	m.tasks.TasksChanged()
	return exit
}

// RunSlotSyncPreservingQuit is RunSlotSync for slots whose end value is an
// answer rather than a game quit: the sort comparators of op_0294/0295
// (ScnVm.Menus.cpp SortElements saves and restores QuitRequested around
// RunSlotSync, because a comparator's "end" of -1/0/1 is its result). The
// slot still runs to its end exactly as RunSlotSync runs it; only the
// machine quit flag is put back afterwards.
func (m *Machine) RunSlotSyncPreservingQuit(slot int) int32 {
	wasQuit := m.quit
	result := m.RunSlotSync(slot)
	m.quit = wasQuit
	return result
}

// RegisterMessageSlot adds an op_0849 registration (deduplicated, as native).
func (m *Machine) RegisterMessageSlot(message int32, slot int) {
	entry := messageSlot{Message: message, Slot: slot}
	for _, have := range m.messageSlots {
		if have == entry {
			return
		}
	}
	m.messageSlots = append(m.messageSlots, entry)
}

// ClearMessageSlots implements op_0848 (slot unused) / op_084A (slot -1 = all).
func (m *Machine) ClearMessageSlots(message int32, slot int) {
	kept := m.messageSlots[:0]
	for _, entry := range m.messageSlots {
		if entry.Message == message && (entry.Slot == slot || slot == -1) {
			continue
		}
		kept = append(kept, entry)
	}
	clear(m.messageSlots[len(kept):])
	m.messageSlots = kept
}

// MessageSlot runs one message-hook slot with the Win32 stack layout:
// l[0]=virtual window handle, l[1]=message,
// l[2]=wParam, l[3]=lParam. Reports whether the slot took the message
// (non-zero end). Mirrors ScnVm::MessageSlot; the slot's SP is restored.
func (m *Machine) MessageSlot(slot int, message, wParam, lParam int32) bool {
	if slot < 0 || slot >= vm.SlotCount {
		return false
	}
	task := &m.tasks.Slots[slot]
	if task.SP < 4 {
		return false
	}
	task.SP -= 4
	_ = m.WriteU32(stackAddress(slot, task.SP), 0x00010001) // The same virtual HWND as 07B3.
	_ = m.WriteU32(stackAddress(slot, task.SP+1), uint32(message))
	_ = m.WriteU32(stackAddress(slot, task.SP+2), uint32(wParam))
	_ = m.WriteU32(stackAddress(slot, task.SP+3), uint32(lParam))
	result := m.RunSlotSync(slot)
	task.SP += 4
	return result != 0
}

// MessageHook tries the op_07E4 global slot, then op_0849 registrations,
// in registration order (ScnVm::MessageHook).
func (m *Machine) MessageHook(message, wParam, lParam int32) bool {
	if slot := m.EngineGlobalOr(0x4880A8, -1); slot >= 0 && int(slot) < vm.SlotCount {
		if m.MessageSlot(int(slot), message, wParam, lParam) {
			return true
		}
	}
	// Callbacks can alter registrations while dispatch is in progress.
	for index := 0; index < len(m.messageSlots); index++ {
		entry := m.messageSlots[index]
		if entry.Message == message && m.MessageSlot(entry.Slot, message, wParam, lParam) {
			return true
		}
	}
	return false
}

// WindowMessage dispatches one queued window message (ScnVm::WindowMessage):
// message hooks first, then wheel accumulation and the old-engine click slot.
func (m *Machine) WindowMessage(message, wParam, lParam int32) bool {
	if m.MessageHook(message, wParam, lParam) {
		return true
	}
	switch message {
	case 0x020A: // WM_MOUSEWHEEL: wParam high word is the delta
		m.wheelDelta += int32(int16(wParam >> 16))
	case 0x0201, 0x0204: // L/R button down: click-start slot (ops 0474/0475 globals)
		global := int32(0x437840) // LeftClickSlotGlobal (EDEN4.EXE 0x437840)
		if message == 0x0204 {
			global = 0x43783C // RightClickSlotGlobal
		}
		if slot := m.EngineGlobalOr(global, -1); slot >= 0 && int(slot) < vm.SlotCount {
			if task := &m.tasks.Slots[slot]; task.Flags != vm.FlagRunning && task.CodeBase != 0 {
				task.PC = task.Entry
				task.Base = task.CodeBase
				task.Flags = vm.FlagRunning
				m.tasks.TasksChanged()
				// The old-engine click entry runs until its first yield before
				// joining the regular round scheduler.
				if _, err := m.runTask(task); err != nil {
					m.callbackFault = err
				}
			}
		}
	}
	return false
}

// roundsAtFrameStart resets the read-tracking that is scoped to one frame.
func (m *Machine) roundsAtFrameStart() {
	// The C++ engine clears these at frame start too; map entries keep only
	// the current frame because their frame numbers no longer match.
	m.mousePolledAgain = false
}

// runRound visits slots 0..ActiveCount-1 in ascending order (rule 2), skipping
// paused slots and giving text-waiting slots one text step.
func (m *Machine) runRound() error {
	if m.callbackFault != nil {
		return m.callbackFault
	}
	m.rounds++
	active := m.tasks.ActiveCount()
	for i := 0; i < active && !m.quit; i++ {
		// Address the slot in place: the scheduler mutates PC, stack and flags,
		// and RunFrame must observe those writes on the next round.
		task := &m.tasks.Slots[i]
		if task.Flags&vm.FlagPaused != 0 {
			continue
		}
		if task.Flags&vm.FlagTextWait != 0 {
			m.stepTaskText(task)
			continue
		}
		if !task.Running() {
			continue
		}
		status, err := m.runTask(task)
		if err != nil {
			return err
		}
		if status == StatusWait {
			m.taskWaited = true
			if m.waitKind == WaitDialog {
				return nil
			}
		}
	}
	return nil
}

// runTask runs one task until it yields. Rule 3 is enforced here: every
// decoded instruction is counted against the per-round budget, and a wait
// rewinds PC before returning.
func (m *Machine) runTask(task *vm.Task) (Status, error) {
	for count := 1; ; count++ {
		at := task.PC
		instruction, err := m.decodingDecodeAt(at, task)
		if err != nil {
			return StatusScriptError, m.decodeFault(task, at, err)
		}
		task.Current = at
		task.PC = vm.Add32(at, instruction.Length)
		m.lastTaskSlot = task.Slot
		m.lastInstruction = at
		m.lastOpcode = instruction.Op
		status, runErr := m.execute(task, instruction)
		if m.callbackFault != nil {
			return StatusScriptError, m.callbackFault
		}
		if runErr != nil {
			fault := m.wrapFault(task, instruction, runErr)
			// A missing handler (and any ErrFatal native throw) is always
			// fatal: the C++ Execute throws ScnException before the
			// report-mode check is reached.
			if errors.Is(runErr, ErrNoHandler) || errors.Is(runErr, ErrFatal) {
				return StatusScriptError, fault
			}
			if m.scriptErrorReports != 0 {
				return StatusScriptError, fault
			}
			if m.ScriptErrorPassed != nil {
				m.ScriptErrorPassed(fault.Error())
			}
			// The C++ engine passes the error over: the task yields and goes on
			// at the next instruction next frame/round.
			return StatusYieldRound, nil
		}
		switch status {
		case StatusQuit:
			m.quit = true
			return status, nil
		case StatusScriptError:
			fault := m.faultAt(task, instruction.Address, instruction.Op, true,
				fmt.Errorf("%w: script error in opcode %04X", ErrFaulted, instruction.Op))
			if m.scriptErrorReports != 0 {
				return StatusScriptError, fault
			}
			if m.ScriptErrorPassed != nil {
				m.ScriptErrorPassed(fault.Error())
			}
			return StatusYieldRound, nil
		case StatusWait:
			task.PC = at
			m.frameShown = true
			if m.waitKind == WaitNone {
				m.waitKind = WaitGeneric
			}
			return status, nil
		case StatusYieldRound:
			return status, nil
		}
		if !task.Running() {
			return StatusOK, nil
		}
		if task.Flags&vm.FlagTextWait != 0 {
			// A task that started text must get a character step before a
			// presentation already requested this round ends the frame.
			m.textWentOn = true
			return StatusYieldRound, nil
		}
		if instruction.Op == 0x0034 || m.yieldEvery || count >= m.budget {
			return StatusYieldRound, nil
		}
	}
}

// decodingDecodeAt sets the task whose operand evaluator the dynamic-layout
// Resolve callback should use, decodes, and clears it. Decoding is synchronous
// and re-entrant only through this helper.
func (m *Machine) decodingDecodeAt(address uint32, task *vm.Task) (*vm.Instruction, error) {
	base := task.Base
	entry := &m.decoded[(address^(address>>11))&uint32(len(m.decoded)-1)]
	if cached := entry.instruction; cached != nil && cached.Address == address && entry.base == base {
		// Instructions are normally immutable, but SCN can write into its
		// own address space. A byte comparison keeps cached operands valid
		// even after a write through a borrowed memory block.
		if code, err := m.space.Block(address, len(entry.code)); err == nil && bytes.Equal(code, entry.code) {
			return cached, nil
		}
	}
	instruction, err := m.decodeInstruction(address, task)
	// Keep the hot working set bounded. Large tables and layouts that read
	// current script state are always decoded on demand.
	if err == nil && !instruction.DynamicLayout && instruction.Length <= 128 {
		if code, blockErr := m.space.Block(address, int(instruction.Length)); blockErr == nil {
			entry.base = base
			entry.code = append(entry.code[:0], code...)
			entry.instruction = instruction
		}
	}
	return instruction, err
}

func (m *Machine) decodeInstruction(address uint32, task *vm.Task) (*vm.Instruction, error) {
	previous := m.decodingTask
	m.decodingTask = task
	instruction, err := m.decoder.DecodeAt(address, task.Base)
	m.decodingTask = previous
	return instruction, err
}

// execute looks up the handler for this version and calls it. A missing
// handler is a fault naming the instruction; it is never a silent no-op.
func (m *Machine) execute(task *vm.Task, instruction *vm.Instruction) (Status, error) {
	handler := m.handlers.lookup(m.version, instruction.Op)
	if handler == nil {
		return StatusScriptError, fmt.Errorf("%w: opcode %04X at %08X is not supported yet",
			ErrNoHandler, instruction.Op, instruction.Address)
	}
	return handler(m, task, instruction)
}

// Step executes one instruction from the next runnable slot, round-robin.
// It is a debug/testing entry point and does not advance frames or enforce the
// budget; use RunFrame for real scheduling.
func (m *Machine) Step() (StepResult, error) {
	active := m.tasks.ActiveCount()
	if active == 0 {
		return StepResult{}, nil
	}
	for tries := 0; tries < active; tries++ {
		slot := m.stepSlot % active
		m.stepSlot = (slot + 1) % active
		task := m.tasks.Slots[slot]
		if !task.Running() || task.Flags&vm.FlagPaused != 0 {
			continue
		}
		return m.StepTask(slot)
	}
	return StepResult{}, nil
}

// StepTask runs exactly one instruction in slot. Branch and call handlers may
// change PC; status is still reported so callers can observe yields.
func (m *Machine) StepTask(slot int) (StepResult, error) {
	task := m.tasks.Slot(slot)
	if task == nil {
		return StepResult{}, fmt.Errorf("runtime: slot %d is outside [0,%d)", slot, vm.SlotCount)
	}
	at := task.PC
	// StepResult exposes the decoded slices to the caller. Keep those slices
	// separate from entries the frame scheduler reuses.
	instruction, err := m.decodeInstruction(at, task)
	if err != nil {
		return StepResult{Slot: slot, ScriptAddress: at}, m.decodeFault(task, at, err)
	}
	task.Current = at
	task.PC = vm.Add32(at, instruction.Length)
	status, runErr := m.execute(task, instruction)
	if runErr != nil {
		fault := m.wrapFault(task, instruction, runErr)
		if errors.Is(runErr, ErrNoHandler) || errors.Is(runErr, ErrFatal) || m.scriptErrorReports != 0 {
			return StepResult{Status: StatusScriptError, Slot: slot, Instruction: *instruction, HasInstr: true,
				ScriptAddress: at, Opcode: instruction.Op}, fault
		}
		if m.ScriptErrorPassed != nil {
			m.ScriptErrorPassed(fault.Error())
		}
		status = StatusScriptError
	}
	switch status {
	case StatusQuit:
		m.quit = true
	case StatusWait:
		task.PC = at
		m.frameShown = true
		m.taskWaited = true
	}
	return StepResult{
		Status:        status,
		Slot:          slot,
		Instruction:   *instruction,
		HasInstr:      true,
		ScriptAddress: at,
		Opcode:        instruction.Op,
	}, nil
}

// ShowFrame marks a picture presented. Graphics family packages call this after
// composing into Framebuffer.
func (m *Machine) ShowFrame() { m.frameShown = true }

// SetWaitReason records why a handler is returning StatusWait. Handlers for
// input, dialog, movie and timing opcodes call it before the scheduler rewinds
// PC. The scheduler substitutes WaitGeneric when no reason was set.
func (m *Machine) SetWaitReason(kind WaitKind) { m.waitKind = kind }

// CurrentWait returns the current wait kind.
func (m *Machine) CurrentWait() WaitKind { return m.waitKind }

// CurrentStep returns the current KzStep-equivalent state. It is the
// StepReporter method the session can expose directly.
func (m *Machine) CurrentStep() core.Step { return m.CurrentStatus() }

// CurrentStatus maps the machine to the shared KzStep vocabulary. It is the
// authoritative answer for core.StepReporter: finished, awaiting a movie,
// awaiting input, timed wait, or continue.
func (m *Machine) CurrentStatus() core.Step {
	if m == nil || m.quit {
		return core.StepFinished
	}
	m.mediaMu.Lock()
	movie := m.activeMovie
	m.mediaMu.Unlock()
	if movie >= 0 {
		return core.StepAwaitMovie
	}
	switch m.waitKind {
	case WaitInput:
		return core.StepAwaitInput
	case WaitDialog:
		return core.StepWait
	case WaitTime, WaitText:
		return core.StepWait
	case WaitMovie:
		return core.StepAwaitMovie
	}
	if m.sleepRequested > 0 {
		return core.StepWait
	}
	if len(m.pendingDialogs) > 0 {
		return core.StepWait
	}
	return core.StepContinue
}

// CurrentTask returns the slot that last executed an instruction, or slot 0
// before anything ran.
func (m *Machine) CurrentTask() *vm.Task {
	if m.lastTaskSlot >= 0 {
		return m.tasks.Slot(m.lastTaskSlot)
	}
	return m.tasks.Slot(0)
}

// LastInstruction returns the slot, script address and opcode of the most
// recently decoded instruction.
func (m *Machine) LastInstruction() (slot int, address uint32, opcode uint16) {
	return m.lastTaskSlot, m.lastInstruction, m.lastOpcode
}

// DebugState is a point-in-time diagnostic snapshot for engine.log triage:
// where execution sits, whether anything was ever presented, and whether
// the two page surfaces contain any pixels at all.
type DebugState struct {
	FrameNumber   uint64
	FrameGen      uint64
	Paints        int64
	Rounds        int64
	LastSlot      int
	LastAddress   uint32
	LastOpcode    uint16
	Module        string
	ActiveMovie   int
	SleepMS       int32
	Wait          WaitKind
	RunningTasks  int
	TextPending   int
	Surface0Bytes int64 // non-zero bytes in surface 0, -1 if unavailable
	Surface1Bytes int64
}

// DebugState captures the diagnostic snapshot. Surface pixel counts scan the
// full page, so callers should throttle (the session logs every 60th frame).
func (m *Machine) DebugState() DebugState {
	state := DebugState{
		FrameNumber:   m.frameNumber,
		FrameGen:      m.frameGen,
		Paints:        m.paints,
		Rounds:        m.rounds,
		LastSlot:      m.lastTaskSlot,
		LastAddress:   m.lastInstruction,
		LastOpcode:    m.lastOpcode,
		Module:        m.DescribeAddress(m.lastInstruction),
		SleepMS:       m.sleepRequested,
		Wait:          m.waitKind,
		TextPending:   len(m.textPending),
		Surface0Bytes: -1,
		Surface1Bytes: -1,
	}
	m.mediaMu.Lock()
	state.ActiveMovie = m.activeMovie
	m.mediaMu.Unlock()
	for i := range m.tasks.Slots {
		if m.tasks.Slots[i].Running() {
			state.RunningTasks++
		}
	}
	if surface, err := m.loadSurface(0); err == nil && surface != nil {
		var count int64
		for _, b := range surface.Pix {
			if b != 0 {
				count++
			}
		}
		state.Surface0Bytes = count
	}
	if surface, err := m.loadSurface(1); err == nil && surface != nil {
		var count int64
		for _, b := range surface.Pix {
			if b != 0 {
				count++
			}
		}
		state.Surface1Bytes = count
	}
	return state
}

// State builds the shared core.State snapshot used by the session's
// StateReporter: current PC/scene, wait duration, text window visibility,
// animation, BGM and instruction start.
func (m *Machine) State() core.State {
	state := core.State{PC: m.lastInstruction, InstructionStart: m.lastInstruction}
	if task := m.tasks.Slot(0); task != nil {
		state.Scene = task.Entry
	}
	if m.sleepRequested > 0 {
		state.WaitMs = uint32(m.sleepRequested)
	}
	if len(m.textPending) > 0 {
		state.MessageWindowVisible = true
		state.Animating = true
	}
	for i := 0; i < vm.SlotCount; i++ {
		if m.tasks.Slots[i].Flags&vm.FlagTextWait != 0 {
			state.MessageWindowVisible = true
			state.Animating = true
			break
		}
	}
	m.mediaMu.Lock()
	if m.activeMovie >= 0 {
		state.Animating = true
	}
	state.Bgm = m.bgm
	m.mediaMu.Unlock()
	state.AwaitingName = false
	state.EnginePrompt = false
	return state
}

// ActiveBGM returns the asset name of the audio handle currently marked as
// BGM, or empty.
func (m *Machine) ActiveBGM() string {
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.bgm
}

// PostWheel offers the delta to script window hooks before recording it for
// the wheel polling opcode.
func (m *Machine) PostWheel(delta int) {
	x, y := m.mousePosition()
	// WM_MOUSEWHEEL packs its signed delta into the high word. Keep larger
	// synthetic deltas intact when the host sends one outside that range.
	if delta < -32768 || delta > 32767 {
		m.wheelDelta += int32(delta)
		return
	}
	wParam := m.mouseMessageFlags() | int32(uint32(uint16(delta))<<16)
	m.WindowMessage(0x020A, wParam, messagePoint(x, y))
}

// WheelDelta returns the accumulated, not-yet-consumed wheel delta.
func (m *Machine) WheelDelta() int32 { return m.wheelDelta }

// ConsumeWheel returns and clears the accumulated wheel delta.
func (m *Machine) ConsumeWheel() int32 {
	delta := m.wheelDelta
	m.wheelDelta = 0
	return delta
}

// Framebuffer returns the machine's presentation buffer, creating it if
// needed. It is zeroed black on creation; a graphics package may draw into it
// in the format Frame.Format describes.
func (m *Machine) Framebuffer() []byte {
	m.ensureFrameBuffer()
	return m.frameBuffer
}

// FrameStride returns the framebuffer row stride.
func (m *Machine) FrameStride() int {
	m.ensureFrameBuffer()
	return m.frameStride
}

// FrameFormat returns "bgr24", "bgra32", "rgb16" or "gray8".
func (m *Machine) FrameFormat() string {
	m.ensureFrameBuffer()
	return m.frameFormat
}

func (m *Machine) ensureFrameBuffer() {
	if m.frameBuffer != nil {
		return
	}
	m.frameStride = m.cfg.ScreenWidth * 3
	m.frameBuffer = make([]byte, m.frameStride*m.cfg.ScreenHeight)
	m.frameFormat = "bgr24"
}

func (m *Machine) presentFrame() Frame {
	m.ensureFrameBuffer()
	m.frameGen++
	dirty := m.windowDirty
	m.windowDirty = render.Rect{}
	frame := Frame{
		Width: m.cfg.ScreenWidth, Height: m.cfg.ScreenHeight,
		Stride: m.frameStride, Format: m.frameFormat, Pixels: m.frameBuffer,
		Gen: m.frameGen, Dirty: Rect{L: dirty.L, T: dirty.T, R: dirty.R, B: dirty.B},
	}
	if sink, ok := m.host.(FrameSink); ok {
		sink.Present(frame)
	}
	return frame
}

// fireTimers is the engine timer pump. Timer periods and values are tracked by
// op_0320/0321; firing them requires the event family's slot dispatch, so this
// base machine only ages their counters. An event family package can override
// the timing behaviour without changing the scheduler.
func (m *Machine) fireTimers() {
	for id, timer := range m.engineTimers {
		if timer.Period <= 0 {
			continue
		}
		now := m.clock()
		if now-timer.Start < uint32(timer.Period) {
			continue
		}
		timer.Count++
		timer.Start = now
		timer.Value += timer.Count & 1
		m.engineTimers[id] = timer
	}
}

// clock returns Host.Milliseconds. It is deliberately called only at frame and
// instruction boundaries, never inside a tight script loop without a wait.
func (m *Machine) clock() uint32 {
	if m.host == nil {
		return 0
	}
	return m.host.Milliseconds()
}

// PostInput updates polled state before dispatching the corresponding window
// message. Movement only updates coordinates, as with the native host API.
func (m *Machine) PostInput(event InputEvent) {
	switch event.Kind {
	case InputKeyDown:
		repeated := m.keys[event.Key]
		m.keys[event.Key] = true
		lParam := int32(1)
		if repeated {
			lParam |= 1 << 30
		}
		m.WindowMessage(0x0100, int32(event.Key), lParam)
	case InputKeyUp:
		delete(m.keys, event.Key)
		m.WindowMessage(0x0101, int32(event.Key), -0x3FFFFFFF)
	case InputMouseMove:
		m.mouseX, m.mouseY = int32(event.X), int32(event.Y)
		m.localMouse = true
	case InputMouseDown, InputMouseUp:
		m.mouseX, m.mouseY = int32(event.X), int32(event.Y)
		m.localMouse = true
		for _, button := range [...]struct{ bit, down int32 }{{1, 0x0201}, {2, 0x0204}, {4, 0x0207}} {
			if int32(event.Button)&button.bit == 0 {
				continue
			}
			message := button.down
			if event.Kind == InputMouseDown {
				m.mouseButtons |= button.bit
			} else {
				m.mouseButtons &^= button.bit
				message++
			}
			m.WindowMessage(message, m.mouseMessageFlags(), messagePoint(m.mouseX, m.mouseY))
		}
	case InputMouseWheel:
		m.PostWheel(event.Delta)
	case InputFocus:
		m.notifyFocus(event.Active)
	case InputClose:
		m.requestClose()
	case InputTimer:
		if !m.MessageHook(0x0113, int32(event.ID), 0) {
			m.runEventSlot(0x4880AC)
		}
	}
}

func messagePoint(x, y int32) int32 {
	return int32(uint32(uint16(y))<<16 | uint32(uint16(x)))
}

func (m *Machine) mouseMessageFlags() int32 {
	flags := m.mouseButtons&3 | (m.mouseButtons&4)<<2
	if m.keyDown(0x10) {
		flags |= 0x0004 // MK_SHIFT
	}
	if m.keyDown(0x11) {
		flags |= 0x0008 // MK_CONTROL
	}
	return flags
}

func (m *Machine) runEventSlot(global int32) {
	if slot := m.EngineGlobalOr(global, -1); slot >= 0 && slot < vm.SlotCount {
		m.RunSlotSync(int(slot))
	}
}

func (m *Machine) notifyFocus(active bool) {
	m.active = active
	global, front := int32(0x488094), int32(0)
	if active {
		global, front = 0x488090, 1
	}
	if !m.MessageHook(0x001C, front, 0) {
		m.runEventSlot(global)
	}
}

func (m *Machine) requestClose() {
	if m.MessageHook(0x0010, 0, 0) {
		return
	}
	slot := m.EngineGlobalOr(0x488098, -1)
	m.closeRequested = slot < 0 || slot >= vm.SlotCount || m.RunSlotSync(int(slot)) != 0
}

// Notify handles a window-level event.
func (m *Machine) Notify(event Event) error {
	switch event.Kind {
	case EventActivate:
		m.notifyFocus(true)
	case EventDeactivate:
		m.notifyFocus(false)
	case EventClose:
		m.requestClose()
	case EventToggleFullScreen:
		if !m.MessageHook(0x0104, 0x0D, 1|0x1C<<16|1<<29) {
			m.runEventSlot(0x48808C)
		}
	default:
		return fmt.Errorf("runtime: unknown event %d", event.Kind)
	}
	return m.callbackFault
}

// EmitAudio sends an audio command to the host sink and records enough state
// for status/query opcodes and for NotifyAudioCompleted. Decoding and mixing
// stay on the Flutter side; only a virtual asset name (and optionally bytes)
// crosses the boundary.
func (m *Machine) EmitAudio(command AudioCommand) {
	m.mediaMu.Lock()
	if command.Role != AudioRoleUnknown {
		m.audioRoles[command.Handle] = command.Role
	}
	if command.Name != "" {
		m.audioNames[command.Handle] = command.Name
	}
	if command.Kind == AudioOpen || command.Kind == AudioPlay {
		m.audioLoop[command.Handle] = command.Loop
	}
	switch command.Kind {
	case AudioOpen:
		m.audioPlaying[command.Handle] = false
		delete(m.audioCompleted, command.Handle)
	case AudioPlay:
		m.audioPlaying[command.Handle] = true
		delete(m.audioCompleted, command.Handle)
		if m.audioRoles[command.Handle] == AudioRoleBGM {
			m.bgm = m.audioNames[command.Handle]
		}
	case AudioStop, AudioRelease:
		m.audioPlaying[command.Handle] = false
		if m.audioRoles[command.Handle] == AudioRoleBGM {
			if m.bgm == m.audioNames[command.Handle] {
				m.bgm = ""
			}
		}
	}
	if command.Kind == AudioRelease {
		delete(m.audioPlaying, command.Handle)
		delete(m.audioCompleted, command.Handle)
		delete(m.audioRoles, command.Handle)
		delete(m.audioNames, command.Handle)
		delete(m.audioLoop, command.Handle)
	}
	m.mediaMu.Unlock()
	if sink, ok := m.host.(AudioSink); ok {
		sink.Audio(command)
	}
}

// AudioPlaying reports whether the host last reported handle playing.
func (m *Machine) AudioPlaying(handle int) bool {
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.audioPlaying[handle]
}

// AudioRoleOf returns the recorded role for handle.
func (m *Machine) AudioRoleOf(handle int) AudioRole {
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	return m.audioRoles[handle]
}

// EmitVideo sends a movie command and records active/state information that
// MovieExposer/MovieFinisher can query. A family package returns StatusWait
// after a movie request; NotifyMovieDone is the completion edge.
func (m *Machine) EmitVideo(command VideoCommand) {
	m.mediaMu.Lock()
	m.movieNames[command.Handle] = command.Name
	switch command.Kind {
	case VideoOpen:
		m.movieStates[command.Handle] = MovieStopped
	case VideoPlay:
		m.movieStates[command.Handle] = MovieRunning
		if !command.SurfaceFrames {
			m.activeMovie = command.Handle
		}
	case VideoStop, VideoClose:
		m.movieStates[command.Handle] = MovieStopped
		if m.activeMovie == command.Handle {
			m.activeMovie = -1
		}
		if command.Kind == VideoClose {
			delete(m.movieNames, command.Handle)
		}
	case VideoPause:
		m.movieStates[command.Handle] = MoviePaused
	case VideoResume:
		m.movieStates[command.Handle] = MovieRunning
		if !command.SurfaceFrames {
			m.activeMovie = command.Handle
		}
	}
	m.mediaMu.Unlock()
	if sink, ok := m.host.(VideoSink); ok {
		sink.Video(command)
	}
}

// EmitText publishes the window-visible semantic runs through C API.
func (m *Machine) EmitText(runs []core.TextRun) {
	if len(runs) < len(m.lastTextRuns) {
		clear(m.lastTextRuns[len(runs):])
	}
	m.lastTextRuns = append(m.lastTextRuns[:0], runs...)
	if sink, ok := m.host.(TextSink); ok {
		sink.Text(runs)
	}
}

// TextRuns returns the current overlay, which remains visible across frames
// until an opcode replaces or clears it. The caller may retain the copy.
func (m *Machine) TextRuns() []core.TextRun {
	return append([]core.TextRun(nil), m.lastTextRuns...)
}

// Wheel implements core.WheelReceiver: it queues the delta and reports the
// current step. The next script wheel read consumes the delta.
func (m *Machine) Wheel(delta int32) (core.Step, error) {
	m.PostWheel(int(delta))
	return m.CurrentStatus(), nil
}

// SetTextStyle sets the base style copied into every emitted run. A text
// family package can keep per-record styles and call this around EmitText; the
// default is 24 px white.
func (m *Machine) SetTextStyle(run core.TextRun) {
	run.Text = ""
	run.X = 0
	run.Y = 0
	m.textStyle = run
}

// textRun builds a semantic run from a pending record. The script's text is
// Shift-JIS; textcodec decodes it to UTF-8. Style defaults are intentionally
// minimal until the text family installs record metadata.
func (m *Machine) textRun(pending pendingText) core.TextRun {
	run := m.textStyle
	run.Text = textcodec.DecodeCP932(pending.Text)
	run.X = int32(pending.X)
	run.Y = int32(pending.Y)
	return run
}

// SetTaskTextStep installs the text interpreter for slots parked by 0083.
// The interpreter clears FlagTextWait when the text record finishes.
func (m *Machine) SetTaskTextStep(step func(task *vm.Task, synchronous bool) (advanced bool)) {
	m.taskTextStep = step
}

// stepTaskText runs a parked slot's text once, before the next script opcode.
func (m *Machine) stepTaskText(task *vm.Task) {
	if m.taskTextStep != nil {
		advanced := m.taskTextStep(task, m.syncDepth != 0)
		m.textWentOn = m.textWentOn || advanced
		return
	}
	if pending, ok := m.textPending[task.Slot]; ok {
		m.EmitText([]core.TextRun{m.textRun(pending)})
		delete(m.textPending, task.Slot)
	}
	task.Flags &^= vm.FlagTextWait
	m.textWentOn = true
}

// clockRead tracking for 03BD.
// mouseReadKey identifies a task and the instruction that polled the mouse.
type mouseReadKey struct {
	Slot    int
	Address uint32
}

// mouseRead records where a task read the mouse in this frame. From 2.36 on,
// reading it again at the same place in a later round means the script is in a
// UI wait loop, so the frame ends after that round.
func (m *Machine) mouseRead(task *vm.Task) {
	if m.OldEngine() {
		return
	}
	if m.mouseReadsFrame != m.frameNumber {
		clear(m.mouseReads)
		m.mouseReadsFrame = m.frameNumber
	}
	key := mouseReadKey{Slot: task.Slot, Address: task.Current}
	if previous, ok := m.mouseReads[key]; ok && previous != m.rounds {
		m.mousePolledAgain = true
	}
	m.mouseReads[key] = m.rounds
}

// AnswerDialog resolves a dialog request with a Windows button id. It is safe
// to call from the host's UI goroutine; the script task is waiting on
// StatusWait and re-runs 0780 at the next frame.
func (m *Machine) AnswerDialog(id, button int) {
	m.dialogAnswers[id] = button
}

// pendingDialog returns an already answered button if present.
func (m *Machine) pendingDialog(task *vm.Task) (int, bool) {
	key := dialogKey{Slot: task.Slot, Address: task.Current}
	id, ok := m.pendingDialogs[key]
	if !ok {
		return 0, false
	}
	if answer, answered := m.dialogAnswers[id]; answered {
		delete(m.dialogAnswers, id)
		delete(m.pendingDialogs, key)
		delete(m.dialogSent, id)
		return answer, true
	}
	return 0, false
}

// ClientWidth returns the window client width. The base package does not
// implement 0A00, so it equals the screen width; the formulas below still keep
// the mapping exact for a family package that sets ClientWidthSet.
func (m *Machine) ClientWidth() int32 {
	if value := m.engineGlobals[0x13B43E4+0x100]; value > 0 { // reserved stand-in
		return value
	}
	return int32(m.cfg.ScreenWidth)
}

// ClientHeight returns the window client height.
func (m *Machine) ClientHeight() int32 { return int32(m.cfg.ScreenHeight) }

// ScreenToClient maps a screen point to window-client coordinates with the
// engine's rounding. With equal sizes this is the identity.
func (m *Machine) ScreenToClient(x, y int32) (int32, int32) {
	cw, ch := m.ClientWidth(), m.ClientHeight()
	sx, sy := int32(m.cfg.ScreenWidth), int32(m.cfg.ScreenHeight)
	return int32((int64(x)*int64(cw) + int64(sx)/2) / int64(sx)),
		int32((int64(y)*int64(ch) + int64(sy)/2) / int64(sy))
}

// ClientToScreen maps window-client coordinates back to the screen.
func (m *Machine) ClientToScreen(x, y int32) (int32, int32) {
	cw, ch := m.ClientWidth(), m.ClientHeight()
	sx, sy := int32(m.cfg.ScreenWidth), int32(m.cfg.ScreenHeight)
	return int32((int64(x)*int64(sx) + int64(cw)/2) / int64(cw)),
		int32((int64(y)*int64(sy) + int64(ch)/2) / int64(ch))
}

// DataPath returns the save folder with a trailing backslash, as the engine's
// DataPath string. The host's folder is returned verbatim; the session owns
// CP932 conversion if a script compares the bytes.
func (m *Machine) DataPath() string {
	folder := m.cfg.SaveFolder
	if m.host != nil {
		if hostFolder := m.host.SaveFolder(); hostFolder != "" {
			folder = hostFolder
		}
	}
	for len(folder) > 0 && (folder[len(folder)-1] == '\\' || folder[len(folder)-1] == '/') {
		folder = folder[:len(folder)-1]
	}
	return folder + "\\"
}

// EngineGlobal returns an engine global or zero.
func (m *Machine) EngineGlobal(address int32) int32 { return m.engineGlobals[address] }

// EngineGlobalOr returns an engine global or the fallback.
func (m *Machine) EngineGlobalOr(address int32, otherwise int32) int32 {
	if value, ok := m.engineGlobals[address]; ok {
		return value
	}
	return otherwise
}

// SetEngineGlobal stores an engine global.
func (m *Machine) SetEngineGlobal(address int32, value int32) { m.engineGlobals[address] = value }

// SetBackground is ScnVm::SetRunsInBackground (ops 07E5/07E6): the flag
// op_07E8 later reads back. Native also re-evaluates the pause state; the
// host owns pause here, so only the flag moves.
func (m *Machine) SetBackground(value bool) { m.background = value }

// Background reports the RunsInBackground flag (RIO.INI Background at
// construction, then as 07E5/07E6 set it).
func (m *Machine) Background() bool { return m.background }

// DescribeAddress names an address as "FILE+offset" when it is inside a loaded
// module, otherwise as eight hex digits. It mirrors ScnVm::DescribeAddress.
func (m *Machine) DescribeAddress(address uint32) string {
	for i := len(m.modules) - 1; i >= 0; i-- {
		image := m.modules[i]
		if address >= image.Base && uint64(address) < uint64(image.Base)+uint64(image.Size) {
			return fmt.Sprintf("%s+%05X", image.File, address-image.Base)
		}
	}
	return fmt.Sprintf("%08X", address)
}

// moduleFor returns the module containing address and its offset.
func (m *Machine) moduleFor(address uint32) (string, uint32, bool) {
	for i := len(m.modules) - 1; i >= 0; i-- {
		image := m.modules[i]
		if address >= image.Base && uint64(address) < uint64(image.Base)+uint64(image.Size) {
			return image.File, address - image.Base, true
		}
	}
	return "", 0, false
}

// decodeFault wraps a decoder error with the slot/address/opcode. The opcode is
// read best-effort so even an unknown-opcode fault identifies the script word.
func (m *Machine) decodeFault(task *vm.Task, address uint32, err error) error {
	var opcode uint16
	hasOpcode := false
	if op, readErr := m.space.ReadU16(address); readErr == nil {
		opcode = op
		hasOpcode = true
	}
	base := task.Base
	fault := m.faultAt(task, address, opcode, hasOpcode, err)
	fault.Base = base
	return fault
}

// wrapFault wraps a handler error, preserving an existing Fault.
func (m *Machine) wrapFault(task *vm.Task, instruction *vm.Instruction, err error) error {
	if fault, ok := AsFault(err); ok {
		return fault
	}
	fault := m.faultAt(task, instruction.Address, instruction.Op, true, err)
	fault.Base = task.Base
	return fault
}

// faultAt builds a Fault with module and offset information.
func (m *Machine) faultAt(task *vm.Task, address uint32, opcode uint16, hasOpcode bool, err error) *Fault {
	fault := &Fault{
		Message:   "script error",
		Address:   address,
		Opcode:    opcode,
		HasOpcode: hasOpcode,
		Cause:     err,
		Status:    StatusScriptError,
	}
	if task != nil {
		fault.Slot = task.Slot
		fault.Base = task.Base
	}
	if err != nil {
		fault.Message = err.Error()
	}
	if module, offset, ok := m.moduleFor(address); ok {
		fault.Module = module
		fault.Offset = offset
	} else if task != nil {
		fault.Offset = address - task.Base
	}
	return fault
}

// Close finishes the machine: it asks the host to stop any audio/video the
// scripts opened and marks the game quit. It is idempotent.
func (m *Machine) Close() error {
	m.quit = true
	m.mediaMu.Lock()
	for handle := range m.audioPlaying {
		delete(m.audioPlaying, handle)
	}
	active := m.activeMovie
	m.activeMovie = -1
	m.mediaMu.Unlock()
	if active >= 0 {
		m.NotifyMovieDone(active)
	}
	return nil
}

// Gaiji is the VM-local table shared by translated file readers and text handlers.
func (m *Machine) Gaiji() *gaiji.Table { return &m.gaiji }
