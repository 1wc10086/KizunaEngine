package script

import "fmt"

// ScriptMode is one of the four foreground script slots. Control is the root
// launched by the game; SCRIPT pushes Main, then Sub, then SubSub. NEXT pops.
type ScriptMode uint8

const (
	ScriptModeControl ScriptMode = iota
	ScriptModeMain
	ScriptModeSub
	ScriptModeSubSub
)

// ScriptModeCount is the number of scheduler slots.
const ScriptModeCount = 4

// MaxSchedulerTransitions bounds one Exec transition budget.
const MaxSchedulerTransitions = 1024

// SchedulerResult is one scheduler step/exec result. PC is the last executed
// VM's position, which can differ from ActiveMode after NEXT.
type SchedulerResult struct {
	Status       Status
	ReturnCode   Word
	ExecutedMode ScriptMode
	ActiveMode   ScriptMode
	PC           WordIndex
	WorkUsed     uint64
	Transitions  int
}

// PcScriptSlot is the portable PC-save layout: script path, position, SUB
// stack and the script/command adjustment ids.
type PcScriptSlot struct {
	Path        string
	PC          WordIndex
	Stack       []Word
	ScriptCall  Word
	CommandCall Word
}

// PcScriptWait is the host-visible reason the VM is parked.
type PcScriptWait uint8

const (
	PcScriptWaitDialogue PcScriptWait = iota
	PcScriptWaitSelection
	PcScriptWaitCommand
	PcScriptWaitRaw
)

// SnapshotWriter is the minimal save-side adapter used by the scheduler
// snapshot methods. The save package implements the actual container
// encoding.
type SnapshotWriter interface {
	WriteBool(value bool)
	WriteUint8(value uint8)
	WriteWord(value Word)
	WriteUint64(value uint64)
	WriteString(value string)
	// WriteSize writes a bounded count; max is the allowed maximum.
	WriteSize(value int, max int)
}

// SnapshotReader is the load-side counterpart of SnapshotWriter. A malformed
// stream may return zero values; the scheduler validates every field that can
// be invalid.
type SnapshotReader interface {
	ReadBool() bool
	ReadUint8() uint8
	ReadWord() Word
	ReadUint64() uint64
	ReadString() string
	// ReadSize reads a bounded count and rejects values above max.
	ReadSize(max int) int
}

// SnapshotPosition is the cheap pre-inspection result: which script the active
// slot was in and whether a selection was pending.
type SnapshotPosition struct {
	Path     string
	PC       WordIndex
	Selected bool
}

type savedScriptCall struct {
	returnPC Word
	id       Word
}

type savedScriptSlot struct {
	path            string
	fingerprint     uint64
	pc              Word
	conditional     Word
	scriptCallSlot  Word
	commandCallSlot Word
	loaded          bool
	scriptCallValid bool
	selected        bool
	calls           []savedScriptCall
}

type savedScheduler struct {
	active     uint8
	parameters DecodeParameters
	slots      [ScriptModeCount]savedScriptSlot
}

// ScriptScheduler owns the four foreground VMs and their shared callback.
// It is single-threaded and non-reentrant. All slots use the exact same host
// callback, not proxies.
type ScriptScheduler struct {
	callback     CallBack
	reader       Reader
	registry     FunctionRegistry
	hasRegistry  bool
	slots        [ScriptModeCount]*CExecScript
	pendingChild *CExecScript
	mode         ScriptMode
	parameters   DecodeParameters
	lastStatus   Status
	busy         bool
}

// NewScriptScheduler creates a scheduler. reader may be nil only for
// LoadBytes; SCRIPT child transfers require an explicit reader. registry may
// be nil.
func NewScriptScheduler(callback CallBack, reader Reader, registry *FunctionRegistry) *ScriptScheduler {
	s := &ScriptScheduler{
		callback:   callback,
		reader:     reader,
		mode:       ScriptModeControl,
		parameters: DefaultDecodeParameters(),
		lastStatus: OKStatus(),
	}
	if registry != nil {
		s.registry = *registry
		s.hasRegistry = true
	}
	for i := 0; i < ScriptModeCount; i++ {
		s.slots[i] = s.makeVM(ScriptMode(i))
	}
	return s
}

func (s *ScriptScheduler) makeVM(mode ScriptMode) *CExecScript {
	vm := NewCExecScript(s.callback)
	vm.prepareScript = func(code Word, target string) Status {
		return s.prepareChild(mode, code, target)
	}
	return vm
}

// IsLoaded reports whether the root (Control) slot has a script.
func (s *ScriptScheduler) IsLoaded() bool { return s.slots[0] != nil && s.slots[0].IsLoaded() }

// ActiveMode is the slot that will execute next.
func (s *ScriptScheduler) ActiveMode() ScriptMode { return s.mode }

// GetVM returns one slot, or nil for an invalid mode.
func (s *ScriptScheduler) GetVM(mode ScriptMode) *CExecScript {
	if int(mode) >= ScriptModeCount {
		return nil
	}
	return s.slots[mode]
}

// LastStatus is the most recent scheduler status.
func (s *ScriptScheduler) LastStatus() Status { return s.lastStatus }

// validComponent approximates the resource path component rule: a plain
// basename with no separators or NUL. The exact asset-layer profile lives in
// the asset package.
func validComponent(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		switch b {
		case '/', '\\', ':':
			return false
		}
		// The reference rejects C0 controls and DEL but preserves high-bit
		// bytes (raw game encoding).
		if b < 0x20 || b == 0x7f {
			return false
		}
	}
	return true
}

func validTarget(target string) bool {
	return len(target) <= MaxFunctionTokenBytes && validComponent(target)
}

func validPCPath(path string) bool {
	return len(path) >= 9 && path[:4] == "spt/" && path[len(path)-4:] == ".spt" &&
		validTarget(path[4:len(path)-4])
}

func instructionBoundary(p *program, pc WordIndex) bool {
	return uint64(pc) == uint64(len(p.words)) ||
		(uint64(pc) < uint64(len(p.recordIndex)) && p.recordIndex[pc] != NoWord)
}

func adjustment(p *program, table int, index Word) *Record {
	if index >= Word(len(p.adjustments[table])) {
		return nil
	}
	return instruction(p, p.adjustments[table][index])
}

func commandAdjustment(p *program, index Word) *Record {
	record := adjustment(p, 2, index)
	if record != nil && record.CommandCallSlot == index {
		return record
	}
	return nil
}

func scriptCall(p *program, saved *PcScriptSlot, adjustmentIDs bool) *Record {
	var record *Record
	if adjustmentIDs {
		record = adjustment(p, 3, saved.ScriptCall)
	} else {
		record = beforeInstruction(p, saved.PC)
	}
	if record != nil && record.Identify == identifyControl &&
		(record.Code == controlScript || record.Code == controlSubScript) {
		return record
	}
	return nil
}

func subCall(p *program, value Word, adjustmentIDs bool) *Record {
	var record *Record
	if adjustmentIDs {
		record = adjustment(p, 0, value)
	} else {
		record = beforeInstruction(p, value)
	}
	if record != nil && record.Identify == identifyControl && record.Code == controlSub {
		return record
	}
	return nil
}

// SaveSnapshot writes the four slots at a script boundary.
func (s *ScriptScheduler) SaveSnapshot(out SnapshotWriter, includeCommandSlots bool, savePendingSelection bool) Status {
	if s.busy || !s.IsLoaded() {
		return failure(ErrorInvalidFormat, NoWord, "Scheduler snapshot requires a script boundary")
	}
	out.WriteUint8(uint8(s.mode))
	out.WriteWord(s.parameters.XorKey)
	out.WriteWord(s.parameters.KeyStep)
	out.WriteWord(s.parameters.IncrementStep)
	for _, vm := range s.slots {
		loaded := vm.IsLoaded()
		out.WriteBool(loaded)
		if !loaded {
			continue
		}
		selected := vm.selection != nil && (savePendingSelection || vm != s.slots[s.mode])
		out.WriteString(vm.identity)
		out.WriteUint64(vm.program.fingerprint)
		out.WriteWord(vm.pc)
		out.WriteWord(vm.conditionalEntry)
		out.WriteWord(vm.scriptCallSlot)
		out.WriteBool(vm.scriptCallSlotValid)
		out.WriteBool(selected)
		if includeCommandSlots {
			out.WriteWord(vm.commandCallSlot)
		}
		out.WriteSize(vm.callDepth, MaxCallDepth)
		for i := 0; i < vm.callDepth; i++ {
			out.WriteWord(vm.callFrames[i].ReturnPC)
			out.WriteWord(vm.callFrames[i].ID)
		}
	}
	return OKStatus()
}

func readSchedulerSnapshot(in SnapshotReader, hasCommandSlots bool) (savedScheduler, Status) {
	var saved savedScheduler
	invalid := func(detail string) (savedScheduler, Status) {
		return savedScheduler{}, failure(ErrorInvalidFormat, NoWord, detail)
	}
	saved.active = in.ReadUint8()
	saved.parameters.XorKey = in.ReadWord()
	saved.parameters.KeyStep = in.ReadWord()
	saved.parameters.IncrementStep = in.ReadWord()
	if saved.active >= ScriptModeCount {
		return invalid("Invalid active script slot")
	}
	for i := 0; i < ScriptModeCount; i++ {
		slot := &saved.slots[i]
		slot.commandCallSlot = NoWord
		slot.loaded = in.ReadBool()
		if i <= int(saved.active) && !slot.loaded {
			return invalid("Missing active script slot")
		}
		if !slot.loaded {
			continue
		}
		slot.path = in.ReadString()
		slot.fingerprint = in.ReadUint64()
		if !validPCPath(slot.path) {
			return invalid("Invalid script snapshot path")
		}
		slot.pc = in.ReadWord()
		slot.conditional = in.ReadWord()
		slot.scriptCallSlot = in.ReadWord()
		slot.scriptCallValid = in.ReadBool()
		slot.selected = in.ReadBool()
		if slot.pc == NoWord {
			return invalid("Invalid script snapshot position")
		}
		if slot.selected && i != int(saved.active) {
			return invalid("Invalid snapshot selection")
		}
		if hasCommandSlots {
			slot.commandCallSlot = in.ReadWord()
		}
		count := in.ReadSize(MaxCallDepth)
		if count > MaxCallDepth {
			return invalid("Invalid snapshot call depth")
		}
		slot.calls = make([]savedScriptCall, 0, count)
		for j := 0; j < count; j++ {
			call := savedScriptCall{returnPC: in.ReadWord(), id: in.ReadWord()}
			if call.returnPC == NoWord {
				return invalid("Invalid snapshot return position")
			}
			slot.calls = append(slot.calls, call)
		}
	}
	return saved, OKStatus()
}

// InspectSnapshot reads only the position fields needed before a full restore.
func InspectSnapshot(in SnapshotReader, hasCommandSlots bool) (SnapshotPosition, Status) {
	saved, status := readSchedulerSnapshot(in, hasCommandSlots)
	if !status.OK() {
		return SnapshotPosition{}, status
	}
	active := &saved.slots[saved.active]
	return SnapshotPosition{Path: active.path, PC: active.pc, Selected: active.selected}, OKStatus()
}

// LoadSnapshot replaces all slots from a saved stream. cached may share
// already loaded programs when its decode parameters and registry match.
func (s *ScriptScheduler) LoadSnapshot(in SnapshotReader, cached *ScriptScheduler, hasCommandSlots bool) Status {
	if s.busy || s.reader == nil {
		return failure(ErrorInvalidFormat, NoWord, "Scheduler cannot load a snapshot now")
	}
	saved, status := readSchedulerSnapshot(in, hasCommandSlots)
	if !status.OK() {
		return status
	}
	parameters := saved.parameters
	reuse := cached != nil && cached.parameters == parameters &&
		cached.hasRegistry == s.hasRegistry &&
		cached.registry.Size() == s.registry.Size() &&
		cached.registry.StopF5ID() == s.registry.StopF5ID()
	var fresh [ScriptModeCount]*CExecScript
	var registry *FunctionRegistry
	if s.hasRegistry {
		registry = &s.registry
	}
	for i := 0; i < ScriptModeCount; i++ {
		vm := s.makeVM(ScriptMode(i))
		slot := &saved.slots[i]
		if slot.loaded {
			path := slot.path
			fingerprint := slot.fingerprint
			if reuse {
				for _, previous := range cached.slots {
					if previous.program != nil && previous.identity == path && previous.program.fingerprint == fingerprint {
						vm.program = previous.program
						vm.identity = path
						break
					}
				}
			}
			if !vm.IsLoaded() {
				status := vm.LoadFile(path, parameters, s.reader, registry, ScriptControlForeground)
				if !status.OK() || vm.program.fingerprint != fingerprint {
					return failure(ErrorInvalidFormat, NoWord, "Snapshot script has changed")
				}
			}
			p := vm.program
			vm.pc = slot.pc
			vm.conditionalEntry = slot.conditional
			vm.scriptCallSlot = slot.scriptCallSlot
			vm.scriptCallSlotValid = slot.scriptCallValid
			vm.commandCallSlot = slot.commandCallSlot
			if vm.commandCallSlot != NoWord && commandAdjustment(p, vm.commandCallSlot) == nil {
				return failure(ErrorInvalidFormat, NoWord, "Invalid snapshot user command adjustment")
			}
			if !instructionBoundary(p, vm.pc) ||
				(vm.conditionalEntry != NoWord && !instructionBoundary(p, vm.conditionalEntry)) {
				return failure(ErrorInvalidFormat, NoWord, "Invalid script snapshot position")
			}
			vm.callDepth = len(slot.calls)
			for j, call := range slot.calls {
				if !instructionBoundary(p, call.returnPC) {
					return failure(ErrorInvalidFormat, NoWord, "Invalid snapshot return position")
				}
				vm.callFrames[j] = CallFrame{ReturnPC: call.returnPC, ID: call.id}
			}
			if slot.selected && !vm.rebuildSelection() {
				return failure(ErrorInvalidFormat, NoWord, "Invalid snapshot selection")
			}
		}
		fresh[i] = vm
	}
	s.slots = fresh
	s.pendingChild = nil
	s.mode = ScriptMode(saved.active)
	s.parameters = parameters
	s.lastStatus = OKStatus()
	return OKStatus()
}

// PCAdjustmentIDs reports whether the root script uses the 32-word adjustment
// header (adjustment-id PC saves) rather than raw positions.
func (s *ScriptScheduler) PCAdjustmentIDs() bool {
	var headerSize Word
	return s.slots[0] != nil && s.slots[0].GetData(0, &headerSize) && headerSize == adjustmentHeaderWords
}

// CapturePCPositions snapshots the live mode0..active slots for a PC save.
func (s *ScriptScheduler) CapturePCPositions(positions *[ScriptModeCount]PcScriptSlot, adjustmentIDs bool, wait PcScriptWait) Status {
	if !s.IsLoaded() {
		return failure(ErrorNotLoaded, NoWord, "Cannot capture an unloaded PC script")
	}
	count := int(s.mode) + 1
	var captured [ScriptModeCount]PcScriptSlot
	for i := 0; i < count; i++ {
		vm := s.slots[i]
		if vm.program == nil || !validPCPath(vm.identity) || !instructionBoundary(vm.program, vm.pc) {
			return failure(ErrorInvalidFormat, vm.pc, "Invalid live PC save script position")
		}
		p := vm.program
		position := &captured[i]
		position.ScriptCall = NoWord
		position.CommandCall = NoWord
		position.Path = vm.identity
		position.PC = vm.pc
		position.CommandCall = vm.commandCallSlot
		vm.GetScriptCallSlot(&position.ScriptCall)
		if i+1 < count {
			call := scriptCall(p, position, adjustmentIDs)
			if call == nil || call.PC+call.Length != vm.pc {
				return failure(ErrorInvalidFormat, vm.pc, "Missing live PC save SCRIPT call slot")
			}
		} else if wait == PcScriptWaitCommand && adjustmentIDs && commandAdjustment(p, position.CommandCall) == nil {
			return failure(ErrorInvalidFormat, vm.pc, "Missing live PC save command adjustment")
		}
		position.Stack = make([]Word, 0, vm.callDepth)
		for j := 0; j < vm.callDepth; j++ {
			frame := vm.callFrames[j]
			value := frame.ReturnPC
			if adjustmentIDs {
				value = frame.ID
			}
			call := subCall(p, value, adjustmentIDs)
			if call == nil || call.PC+call.Length != frame.ReturnPC {
				return failure(ErrorInvalidFormat, vm.pc, "Missing live PC save SUB call frame")
			}
			position.Stack = append(position.Stack, value)
		}
	}
	*positions = captured
	return OKStatus()
}

// RestorePCPositions rebuilds the VM stack from a PC save. adjustmentIDs
// resolves table ids; relocate re-finds a dialogue/selection by its saved id.
func (s *ScriptScheduler) RestorePCPositions(active ScriptMode, positions *[ScriptModeCount]PcScriptSlot, adjustmentIDs bool, wait PcScriptWait, waitID Word, relocate bool) Status {
	invalid := func(pc WordIndex, why string) Status {
		return failure(ErrorInvalidFormat, pc, why)
	}
	if s.busy || s.reader == nil {
		return failure(ErrorBusy, NoWord, "Scheduler cannot import a PC slot now")
	}
	count := int(active) + 1
	if count > ScriptModeCount {
		return invalid(NoWord, "Invalid saved active script slot")
	}
	var fresh [ScriptModeCount]*CExecScript
	var registry *FunctionRegistry
	if s.hasRegistry {
		registry = &s.registry
	}
	for i := 0; i < ScriptModeCount; i++ {
		vm := s.makeVM(ScriptMode(i))
		fresh[i] = vm
		if i >= count {
			continue
		}
		saved := &positions[i]
		path := saved.Path
		if !validPCPath(path) {
			return invalid(saved.PC, "Invalid PC save script path")
		}
		loaded := vm.LoadFile(path, s.parameters, s.reader, registry, ScriptControlForeground)
		if !loaded.OK() {
			return loaded
		}
		p := vm.program
		legacy := p.words[0] == legacyHeaderWords
		if legacy && (adjustmentIDs || relocate) {
			return invalid(saved.PC, "Legacy PC save requires the matching script version and raw positions")
		}
		command := commandAdjustment(p, saved.CommandCall)
		if command != nil {
			vm.commandCallSlot = saved.CommandCall
		}
		vm.pc = saved.PC
		if i+1 < count {
			transfer := scriptCall(p, saved, adjustmentIDs)
			if transfer == nil {
				return invalid(saved.PC, "Invalid PC save SCRIPT call slot")
			}
			vm.pc = transfer.PC + transfer.Length
			vm.scriptCallSlotValid = transfer.Length == 5
			if vm.scriptCallSlotValid {
				vm.scriptCallSlot = p.words[transfer.PC+4]
			}
		} else {
			if wait == PcScriptWaitCommand && adjustmentIDs {
				if command == nil {
					return invalid(saved.PC, "Invalid PC save command adjustment")
				}
				vm.pc = command.PC + command.Length
			} else if relocate && wait == PcScriptWaitDialogue {
				found := (*Record)(nil)
				for j := range p.records {
					r := &p.records[j]
					if isDialogue(r) && p.words[r.PC+4] == waitID {
						found = r
						break
					}
				}
				if found == nil {
					return invalid(saved.PC, "PC save message ID no longer exists")
				}
				vm.pc = found.PC + found.Length
			} else if relocate && wait == PcScriptWaitSelection {
				selection := adjustment(p, 1, waitID)
				if selection == nil || selection.Code != commandSelect {
					return invalid(saved.PC, "PC save selection ID no longer exists")
				}
				vm.pc = selection.PC + selection.Length
			}
			if wait == PcScriptWaitDialogue {
				dialogue, ok := vm.SavedDialogue()
				if !ok || dialogue.ID != waitID {
					return invalid(vm.pc, "PC save does not match the script's message")
				}
			} else if wait == PcScriptWaitSelection {
				if !legacy {
					selection := adjustment(p, 1, waitID)
					if selection == nil || selection.PC+selection.Length != vm.pc {
						return invalid(vm.pc, "PC save does not match the script's selection ID")
					}
				}
				if !vm.rebuildSelection() {
					return invalid(vm.pc, "PC save does not match the script's selection")
				}
			}
		}
		if !instructionBoundary(p, vm.pc) {
			return invalid(vm.pc, "Invalid PC save script position")
		}
		if len(saved.Stack) > MaxCallDepth {
			return invalid(vm.pc, "PC save SUB stack exceeds capacity")
		}
		for _, value := range saved.Stack {
			call := subCall(p, value, adjustmentIDs)
			if call == nil {
				return invalid(vm.pc, "Invalid PC save SUB call frame")
			}
			vm.callFrames[vm.callDepth] = CallFrame{ReturnPC: call.PC + call.Length, ID: p.words[call.PC+4]}
			vm.callDepth++
		}
	}
	s.slots = fresh
	s.pendingChild = nil
	s.mode = active
	s.lastStatus = OKStatus()
	return OKStatus()
}

// SeekFilm moves the root VM to a validated film label (zero based).
func (s *ScriptScheduler) SeekFilm(zeroBasedFilm Word) Status {
	if s.busy {
		return failure(ErrorBusy, NoWord, "Scheduler operation already active")
	}
	root := s.slots[0]
	if root == nil || !root.IsLoaded() {
		return failure(ErrorNotLoaded, NoWord, "Scene replay script is not loaded")
	}
	if s.mode != ScriptModeControl || root.callDepth != 0 || root.selection != nil {
		return failure(ErrorHostRejected, root.pc, "Film seek requires a root script boundary")
	}
	p := root.program
	if uint64(zeroBasedFilm) >= uint64(len(p.filmKomaOffsets)) {
		return failure(ErrorInvalidFormat, root.pc, "Film is outside the script label table")
	}
	root.pc = p.labels[p.words[10]+zeroBasedFilm]
	root.conditionalEntry = NoWord
	return OKStatus()
}

// LoadFile installs a new control launch from a file and resets all slots.
func (s *ScriptScheduler) LoadFile(filename string, parameters DecodeParameters) Status {
	return s.load(nil, filename, parameters)
}

// LoadBytes installs a new control launch from memory and resets all slots.
func (s *ScriptScheduler) LoadBytes(bytes []byte, identity string, parameters DecodeParameters) Status {
	return s.load(&bytes, identity, parameters)
}

func (s *ScriptScheduler) load(bytes *[]byte, identity string, parameters DecodeParameters) (status Status) {
	if s.busy {
		return s.failScheduler(failure(ErrorBusy, NoWord, "Scheduler operation already active"))
	}
	s.busy = true
	defer func() { s.busy = false }()
	defer func() {
		if recovered := recover(); recovered != nil {
			status = s.failScheduler(failure(ErrorReadFailed, NoWord, fmt.Sprint(recovered)))
		}
	}()
	var fresh [ScriptModeCount]*CExecScript
	for i := 0; i < ScriptModeCount; i++ {
		fresh[i] = s.makeVM(ScriptMode(i))
	}
	var registry *FunctionRegistry
	if s.hasRegistry {
		registry = &s.registry
	}
	var loadStatus Status
	if bytes != nil {
		loadStatus = fresh[0].LoadBytes(*bytes, identity, parameters, registry, ScriptControlForeground)
	} else {
		loadStatus = fresh[0].LoadFile(identity, parameters, s.reader, registry, ScriptControlForeground)
	}
	if !loadStatus.OK() {
		return s.failScheduler(loadStatus)
	}
	s.slots = fresh
	s.pendingChild = nil
	s.parameters = parameters
	s.mode = ScriptModeControl
	s.lastStatus = OKStatus()
	return s.lastStatus
}

func (s *ScriptScheduler) failScheduler(status Status) Status {
	s.lastStatus = status
	return status
}

// RestartRoot restarts the already validated root program without reopening
// it and drops every child slot.
func (s *ScriptScheduler) RestartRoot(identity string) bool {
	root := s.slots[0]
	if s.busy || root == nil || !root.IsLoaded() || root.Identity() != identity {
		return false
	}
	for i := 1; i < ScriptModeCount; i++ {
		s.slots[i].program = nil
		s.slots[i].identity = ""
		s.slots[i].resetExecution()
	}
	root.resetExecution()
	s.pendingChild = nil
	s.mode = ScriptModeControl
	s.lastStatus = OKStatus()
	return true
}

// prepareChild validates and loads the SCRIPT target into the child slot
// before the VM commits the transfer.
func (s *ScriptScheduler) prepareChild(caller ScriptMode, code Word, target string) Status {
	index := int(caller)
	pc := s.slots[index].GetPC()
	if !s.busy || caller != s.mode ||
		(code != controlScript && code != controlSubScript && code != controlScriptJump) {
		return failure(ErrorHostRejected, pc, "Script transfer has no active foreground owner")
	}
	targetMode := index + 1
	if code == controlScriptJump {
		targetMode = index
	}
	if targetMode >= ScriptModeCount {
		return failure(ErrorHostRejected, pc, "Script call exceeds foreground mode3")
	}
	if s.reader == nil {
		return failure(ErrorHostRejected, pc, "Script call requires an explicit child Reader")
	}
	if !validTarget(target) {
		return failure(ErrorHostRejected, pc, "Script target is outside the supported basename profile")
	}
	candidate := s.makeVM(ScriptMode(targetMode))
	var registry *FunctionRegistry
	if s.hasRegistry {
		registry = &s.registry
	}
	status := candidate.LoadFile("spt/"+target+".spt", s.parameters, s.reader, registry, ScriptControlForeground)
	if !status.OK() {
		return status
	}
	s.pendingChild = candidate
	return OKStatus()
}

func (s *ScriptScheduler) reject(code ErrorCode, detail string) SchedulerResult {
	vm := s.GetVM(s.mode)
	var pc WordIndex
	if vm != nil {
		pc = vm.GetPC()
	}
	return SchedulerResult{
		Status:       failure(code, pc, detail),
		ExecutedMode: s.mode,
		ActiveMode:   s.mode,
		PC:           pc,
	}
}

// step runs one VM yield and at most one owner push/pop.
func (s *ScriptScheduler) step(workBudget uint64, yieldOnEndif bool) SchedulerResult {
	s.pendingChild = nil
	executed := s.mode
	index := int(executed)
	result := s.slots[index].Exec(workBudget, yieldOnEndif)
	output := SchedulerResult{
		Status:       result.Status,
		ReturnCode:   result.ReturnCode,
		ExecutedMode: executed,
		ActiveMode:   s.mode,
		PC:           result.PC,
		WorkUsed:     result.WorkUsed,
	}
	if !output.Status.OK() {
		s.pendingChild = nil
		return output
	}
	if output.ReturnCode == controlScript || output.ReturnCode == controlSubScript || output.ReturnCode == controlScriptJump {
		targetMode := index + 1
		if output.ReturnCode == controlScriptJump {
			targetMode = index
		}
		if s.pendingChild == nil || targetMode >= ScriptModeCount {
			s.pendingChild = nil
			output.Status = failure(ErrorHostRejected, output.PC, "Script transfer was not prepared by its owner")
			return output
		}
		s.slots[targetMode], s.pendingChild = s.pendingChild, s.slots[targetMode]
		s.pendingChild = nil
		s.mode = ScriptMode(targetMode)
		output.Transitions = 1
	} else if output.ReturnCode == controlNext {
		if index == 0 {
			// A caller running a single chapter receives its terminal NEXT.
			return output
		}
		if !s.slots[index-1].IsLoaded() {
			output.Status = failure(ErrorHostRejected, output.PC, "NEXT parent is not loaded")
		} else {
			s.mode = ScriptMode(index - 1)
			output.Transitions = 1
		}
	}
	output.ActiveMode = s.mode
	return output
}

// Step runs one scheduler step under the busy guard.
func (s *ScriptScheduler) Step(workBudget uint64, yieldOnEndif bool) (result SchedulerResult) {
	if s.busy {
		result = s.reject(ErrorBusy, "Scheduler operation already active")
		s.lastStatus = result.Status
		return result
	}
	s.busy = true
	defer func() { s.busy = false }()
	defer func() {
		if recovered := recover(); recovered != nil {
			s.pendingChild = nil
			result = s.reject(ErrorCallbackFailed, fmt.Sprint(recovered))
			s.lastStatus = result.Status
		}
	}()
	result = s.step(workBudget, yieldOnEndif)
	s.lastStatus = result.Status
	return result
}

// Exec continues SCRIPT/SUBSCRIPT/NEXT until an ordinary external yield or an
// error, sharing one work budget and a bounded transition count.
func (s *ScriptScheduler) Exec(workBudget uint64, transitionBudget int) (result SchedulerResult) {
	if s.busy {
		result = s.reject(ErrorBusy, "Scheduler operation already active")
		s.lastStatus = result.Status
		return result
	}
	if transitionBudget == 0 || transitionBudget > MaxSchedulerTransitions {
		code := ErrorInvalidFormat
		if transitionBudget == 0 {
			code = ErrorBudgetExhausted
		}
		result = s.reject(code, "Scheduler transition budget must be in 1..1024")
		s.lastStatus = result.Status
		return result
	}
	s.busy = true
	defer func() { s.busy = false }()
	var used uint64
	transitions := 0
	var lastStep SchedulerResult
	haveStep := false
	defer func() {
		if recovered := recover(); recovered != nil {
			s.pendingChild = nil
			result = s.reject(ErrorCallbackFailed, fmt.Sprint(recovered))
			result.WorkUsed = used
			result.Transitions = transitions
			s.lastStatus = result.Status
		}
	}()
	for {
		if used >= workBudget || uint64(transitions) >= uint64(transitionBudget) {
			var r SchedulerResult
			if haveStep {
				r = lastStep
			} else {
				r = s.reject(ErrorBudgetExhausted, "Scheduler work or transition budget exhausted")
			}
			r.Status = failure(ErrorBudgetExhausted, r.PC, "Scheduler work or transition budget exhausted")
			r.WorkUsed = used
			r.Transitions = transitions
			s.lastStatus = r.Status
			return r
		}
		r := s.step(workBudget-used, false)
		transferred := r.Transitions != 0
		used += r.WorkUsed
		transitions += r.Transitions
		r.WorkUsed = used
		r.Transitions = transitions
		if !r.Status.OK() || !transferred {
			s.lastStatus = r.Status
			return r
		}
		lastStep = r
		haveStep = true
	}
}

// Choose resumes the active slot's pending SELECT.
func (s *ScriptScheduler) Choose(oneBasedOption Word, timeout bool) Status {
	if s.busy {
		return failure(ErrorBusy, NoWord, "Scheduler operation already active")
	}
	s.lastStatus = s.slots[s.mode].Choose(oneBasedOption, timeout)
	return s.lastStatus
}

// DiscardPendingSelection resumes at the post-SELECT PC without a CASE.
func (s *ScriptScheduler) DiscardPendingSelection() bool {
	return !s.busy && s.slots[s.mode].discardSelection()
}
