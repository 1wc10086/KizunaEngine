package runtime

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
)

// NamedVarSnapshot is a named variable block and its dwords.
type NamedVarSnapshot struct {
	Address uint32
	Count   int32
	Values  []int32
}

// ScopeSnapshot is one local declaration scope. Names are the raw Shift-JIS
// bytes the scripts use, so a restored scope resolves identically.
type ScopeSnapshot struct {
	Vars map[string]NamedVarSnapshot
}

// TaskSnapshot is the serializable state of one slot. Stack holds the used
// dwords from SP up to StackSize, so an empty stack costs nothing.
type TaskSnapshot struct {
	Slot        int
	Base        uint32
	CodeBase    uint32
	CodeSize    uint32
	Entry       uint32
	PC          uint32
	Current     uint32
	Flags       vm.TaskFlags
	Loaded      bool
	Parent      int32
	SP          int32
	Frames      []uint32
	FrameTop    int32
	DataPointer uint32
	ExitCode    int32
	TextSurface uint32
	TextRecord  uint32
	Stack       []int32
	Scopes      []ScopeSnapshot
}

// MemoryRangeSnapshot is one committed address-space range (code, heap or a
// variable region) copied verbatim, so a cold restore into a fresh machine
// finds module bytes and heap blocks at their original addresses.
type MemoryRangeSnapshot struct {
	Base uint32
	Data []byte
}

// ModuleSnapshot records one loaded module image for fault diagnostics.
type ModuleSnapshot struct {
	Base uint32
	Size uint32
	File string
}

// Snapshot is a full script-machine state. Memory ranges and heap allocator
// bookkeeping are included so cold restores work (256 MiB cap: beyond it the
// snapshot degrades to the historical same-machine-only form). Graphics
// surfaces need no separate state: their descriptors and pixels live in the
// dumped memory. Open media handles and per-frame read-tracking are excluded.
// CalcRegisterSnapshot is one calc letter register (A–Z): scripts keep
// state in these across saves, so they belong in the snapshot.
type CalcRegisterSnapshot struct {
	Letter byte
	Values []float64
}

type Snapshot struct {
	Version          int
	VersionText      string
	Gaiji            []string
	FrameNumber      uint64
	Rounds           int64
	RandSeed         uint32
	SeedGiven        int32
	CaseValue        int32
	Background       bool
	CalcRegisters    []CalcRegisterSnapshot
	ScriptErrorReports int32
	FileWritesEnabled  bool
	SwitchD382       int32
	Global13B5198    int32
	Global13B519C    int32
	WaitKind         WaitKind
	SleepMS          int32
	Tasks            []TaskSnapshot
	Named            map[string][]int32
	EngineGlobals    map[int32]int32
	Memory           []MemoryRangeSnapshot
	CodeTop          uint32
	HeapTop          uint32
	HighTop          uint32
	NamedTop         uint32
	Blocks           map[uint32]uint32
	FreeRanges       map[uint32]uint32
	FileSizes        map[uint32]uint32
	PicturesPredecoded bool
	OwnedPictures      []int
	SpriteList         int
	SpriteCounts       []int32
	SpriteTables       map[int]uint32
	Modules          []ModuleSnapshot
}

// snapshotNamedVar copies a variable block's dwords.
func (m *Machine) snapshotNamedVar(variable namedVar) NamedVarSnapshot {
	values := make([]int32, 0, variable.Count)
	for index := int32(0); index < variable.Count; index++ {
		value, err := m.ReadI32(vm.Add32(variable.Address, uint32(index)*4))
		if err != nil {
			break
		}
		values = append(values, value)
	}
	return NamedVarSnapshot{Address: variable.Address, Count: variable.Count, Values: values}
}

// Snapshot captures scheduler, task, stack, named-global and engine-global
// state. The returned slices do not alias the address space.
func (m *Machine) Snapshot() Snapshot {
	snapshot := Snapshot{
		Version:            m.version,
		VersionText:        m.versionText,
		Gaiji:              m.gaiji.Snapshot(),
		FrameNumber:        m.frameNumber,
		Rounds:             m.rounds,
		RandSeed:           m.randSeed,
		SeedGiven:          m.seedGiven,
		CaseValue:          m.caseValue,
		Background:         m.background,
		ScriptErrorReports: m.scriptErrorReports,
		FileWritesEnabled:  m.fileWritesEnabled,
		SwitchD382:         m.switchD382,
		Global13B5198:      m.global13B5198,
		Global13B519C:      m.global13B519C,
		WaitKind:           m.waitKind,
		SleepMS:            m.sleepRequested,
		Tasks:              make([]TaskSnapshot, 0, vm.SlotCount),
		Named:              make(map[string][]int32, len(m.globals)),
		EngineGlobals:      make(map[int32]int32, len(m.engineGlobals)),
	}
	for i := range m.tasks.Slots {
		task := &m.tasks.Slots[i]
		used := int32(0)
		if task.SP >= 0 && task.SP < vm.StackSize {
			used = vm.StackSize - task.SP
		}
		stack := make([]int32, 0, used)
		for index := task.SP; index >= 0 && index < vm.StackSize; index++ {
			value, err := m.ReadI32(stackAddress(i, index))
			if err != nil {
				break
			}
			stack = append(stack, value)
		}
		frames := make([]uint32, 0, task.FrameTop)
		for index := int32(0); index >= 0 && index < task.FrameTop && index < int32(len(task.Frames)); index++ {
			frames = append(frames, task.Frames[index])
		}
		scopes := make([]ScopeSnapshot, 0, len(m.scopes[i]))
		for _, scope := range m.scopes[i] {
			entry := ScopeSnapshot{Vars: make(map[string]NamedVarSnapshot, len(scope.vars))}
			for name, variable := range scope.vars {
				entry.Vars[name] = m.snapshotNamedVar(variable)
			}
			scopes = append(scopes, entry)
		}
		snapshot.Tasks = append(snapshot.Tasks, TaskSnapshot{
			Slot:        i,
			Base:        task.Base,
			CodeBase:    task.CodeBase,
			CodeSize:    task.CodeSize,
			Entry:       task.Entry,
			PC:          task.PC,
			Current:     task.Current,
			Flags:       task.Flags,
			Loaded:      task.Loaded,
			Parent:      task.Parent,
			SP:          task.SP,
			Frames:      frames,
			FrameTop:    task.FrameTop,
			DataPointer: task.DataPointer,
			ExitCode:    task.ExitCode,
			TextSurface: task.TextSurface,
			TextRecord:  task.TextRecord,
			Stack:       stack,
			Scopes:      scopes,
		})
	}
	for name, variable := range m.globals {
		snapshot.Named[name] = m.snapshotNamedVar(variable).Values
	}
	for letter, values := range m.calcRegisters {
		snapshot.CalcRegisters = append(snapshot.CalcRegisters, CalcRegisterSnapshot{
			Letter: letter,
			Values: append([]float64(nil), values...),
		})
	}
	for address, value := range m.engineGlobals {
		snapshot.EngineGlobals[address] = value
	}
	if m.space.CommittedBytes() <= 256<<20 {
		for _, committed := range m.space.CommittedRanges() {
			snapshot.Memory = append(snapshot.Memory, MemoryRangeSnapshot{Base: committed.Base, Data: committed.Data})
		}
		snapshot.CodeTop = m.tasks.CodeTop
		snapshot.HeapTop = m.heapTop
		snapshot.HighTop = m.highTop
		snapshot.NamedTop = m.namedTop
		snapshot.Blocks = make(map[uint32]uint32, len(m.blocks))
		for address, size := range m.blocks {
			snapshot.Blocks[address] = size
		}
		snapshot.FreeRanges = make(map[uint32]uint32, len(m.freeRanges))
		for address, size := range m.freeRanges {
			snapshot.FreeRanges[address] = size
		}
		snapshot.FileSizes = make(map[uint32]uint32, len(m.fileSizes))
		for address, size := range m.fileSizes {
			snapshot.FileSizes[address] = size
		}
		snapshot.PicturesPredecoded = true
		snapshot.SpriteList = m.spriteListSet
		snapshot.SpriteCounts = append([]int32(nil), m.spriteCounts[:]...)
		snapshot.SpriteTables = make(map[int]uint32, len(m.tables))
		for index, address := range m.tables {
			snapshot.SpriteTables[index] = address
		}
		for slot := 0; slot <= m.maxPictureSlot(); slot++ {
			if m.pictureOwned[slot] {
				snapshot.OwnedPictures = append(snapshot.OwnedPictures, slot)
			}
		}
		for _, module := range m.modules {
			snapshot.Modules = append(snapshot.Modules, ModuleSnapshot{Base: module.Base, Size: module.Size, File: module.File})
		}
	}
	return snapshot
}

// Restore installs a snapshot produced by Snapshot. The engine version must
// match; task, stack and global state replace the current machine. Snapshots
// with Memory restore code/heap/region bytes and allocator bookkeeping
// first, so cold restores into a fresh machine work; older snapshots without
// Memory require the modules to already be loaded (same-machine restore).
func (m *Machine) Restore(snapshot Snapshot) error {
	if snapshot.Version != m.version {
		return fmt.Errorf("runtime: snapshot version %d does not match machine %d", snapshot.Version, m.version)
	}
	if len(snapshot.Tasks) != vm.SlotCount {
		return fmt.Errorf("runtime: snapshot has %d slots, want %d", len(snapshot.Tasks), vm.SlotCount)
	}
	if len(snapshot.Memory) > 0 {
		codeTop := uint64(vm.CodeRegion)
		// Older snapshots stored the module images but omitted the allocator's
		// cursor. Reconstruct it before loading another SCN into restored memory.
		for _, module := range snapshot.Modules {
			end := uint64(module.Base) + vm.AlignUp(uint64(module.Size)+16, 4096)
			codeTop = max(codeTop, end)
		}
		codeTop = max(codeTop, uint64(snapshot.CodeTop))
		if codeTop >= vm.Size || codeTop%4096 != 0 || m.tasks.LargeAddressAware && codeTop > uint64(vm.HighHeapRegion) {
			return fmt.Errorf("runtime: invalid saved module cursor %08X", codeTop)
		}
		for _, committed := range snapshot.Memory {
			if err := m.WriteBytes(committed.Base, committed.Data); err != nil {
				return err
			}
		}
		m.tasks.CodeTop = uint32(codeTop)
		if snapshot.HeapTop != 0 {
			m.heapTop = snapshot.HeapTop
		}
		if snapshot.HighTop != 0 {
			m.highTop = snapshot.HighTop
		}
		if snapshot.NamedTop != 0 {
			m.namedTop = snapshot.NamedTop
		}
		if snapshot.Blocks != nil {
			m.blocks = make(map[uint32]uint32, len(snapshot.Blocks))
			for address, size := range snapshot.Blocks {
				m.blocks[address] = size
			}
		}
		if snapshot.FreeRanges != nil {
			m.freeRanges = make(map[uint32]uint32, len(snapshot.FreeRanges))
			for address, size := range snapshot.FreeRanges {
				m.freeRanges[address] = size
			}
		}
		if snapshot.FileSizes != nil {
			m.fileSizes = make(map[uint32]uint32, len(snapshot.FileSizes))
			for address, size := range snapshot.FileSizes {
				m.fileSizes[address] = size
			}
		}
		if len(snapshot.Modules) > 0 {
			m.modules = m.modules[:0]
			for _, module := range snapshot.Modules {
				m.modules = append(m.modules, moduleImage{Base: module.Base, Size: module.Size, File: module.File})
			}
		}
	}
	for i := range m.tasks.Slots {
		entry := snapshot.Tasks[i]
		task := &m.tasks.Slots[i]
		task.Base = entry.Base
		task.CodeBase = entry.CodeBase
		task.CodeSize = entry.CodeSize
		task.Entry = entry.Entry
		task.PC = entry.PC
		task.Current = entry.Current
		task.Flags = entry.Flags
		task.Loaded = entry.Loaded
		task.Parent = entry.Parent
		task.SP = entry.SP
		task.FrameTop = entry.FrameTop
		task.DataPointer = entry.DataPointer
		task.ExitCode = entry.ExitCode
		task.TextSurface = entry.TextSurface
		task.TextRecord = entry.TextRecord
		clear(task.Frames[:])
		for index := 0; index < len(entry.Frames) && index < len(task.Frames); index++ {
			task.Frames[index] = entry.Frames[index]
		}
		if entry.SP >= 0 && entry.SP < vm.StackSize {
			for offset, value := range entry.Stack {
				index := entry.SP + int32(offset)
				if index >= vm.StackSize {
					break
				}
				if err := m.WriteU32(stackAddress(i, index), uint32(value)); err != nil {
					return err
				}
			}
		}
		// Rebuild local scopes from the snapshot. Old scope blocks are left
		// allocated (never released to the free list) so a later allocation
		// cannot reuse an address the restored scopes still point at.
		scopes := make([]*namedScope, 0, len(entry.Scopes))
		for _, scopeEntry := range entry.Scopes {
			scope := newNamedScope()
			for name, saved := range scopeEntry.Vars {
				scope.vars[name] = namedVar{Address: saved.Address, Count: saved.Count}
				for index, value := range saved.Values {
					if index >= int(saved.Count) {
						break
					}
					if err := m.WriteU32(vm.Add32(saved.Address, uint32(index)*4), uint32(value)); err != nil {
						return err
					}
				}
			}
			scopes = append(scopes, scope)
		}
		m.scopes[i] = scopes
	}
	for name, values := range snapshot.Named {
		address, err := m.NamedAddress(m.tasks.Slot(0), []byte(name))
		if err != nil {
			return err
		}
		// Never write past the block the machine actually allocated; a count
		// mismatch means the snapshot came from a different build.
		if variable, ok := m.globals[name]; ok && len(values) > int(variable.Count) {
			values = values[:variable.Count]
		}
		for index, value := range values {
			if err := m.WriteU32(vm.Add32(address, uint32(index)*4), uint32(value)); err != nil {
				return err
			}
		}
	}
	m.engineGlobals = make(map[int32]int32, len(snapshot.EngineGlobals))
	for address, value := range snapshot.EngineGlobals {
		m.engineGlobals[address] = value
	}
	m.frameNumber = snapshot.FrameNumber
	m.rounds = snapshot.Rounds
	m.randSeed = snapshot.RandSeed
	m.seedGiven = snapshot.SeedGiven
	m.caseValue = snapshot.CaseValue
	m.background = snapshot.Background
	m.gaiji.Restore(snapshot.Gaiji)
	m.calcRegisters = make(map[byte][]float64, len(snapshot.CalcRegisters))
	for _, reg := range snapshot.CalcRegisters {
		m.calcRegisters[reg.Letter] = append([]float64(nil), reg.Values...)
	}
	m.scriptErrorReports = snapshot.ScriptErrorReports
	m.fileWritesEnabled = snapshot.FileWritesEnabled
	m.switchD382 = snapshot.SwitchD382
	m.global13B5198 = snapshot.Global13B5198
	m.global13B519C = snapshot.Global13B519C
	m.waitKind = snapshot.WaitKind
	m.sleepRequested = snapshot.SleepMS
	m.quit = false
	m.closeRequested = false
	m.callbackFault = nil
	m.taskWaited = false
	m.mousePolledAgain = false
	m.textWentOn = false
	m.frameShown = false
	// Per-frame polling caches must not carry over into the restored frame
	// numbers; stale entries would make a fresh read look repeated.
	m.clockReads = make(map[int]clockRead)
	m.timeReads = make(map[int]timeRead)
	m.mouseReads = make(map[mouseReadKey]int64)
	m.inputWaits = make(map[int]uint32)
	m.buttonWaits = make(map[int]int32)
	m.sleepStarts = make(map[int]uint32)
	m.textPending = make(map[int]pendingText)
	m.textPos = make(map[int]textPosition)
	m.pendingDialogs = make(map[dialogKey]int)
	m.dialogAnswers = make(map[int]int)
	m.dialogSent = make(map[int]bool)
	m.lastTextRuns = nil
	pictures, owned := m.pictures, m.pictureOwned
	m.invalidateSurfaceCache()
	if len(snapshot.Memory) == 0 {
		// Without restored heap bytes the live picture views still apply.
		m.pictures, m.pictureOwned = pictures, owned
		return nil
	}
	clear(m.spriteCounts[:])
	copy(m.spriteCounts[:], snapshot.SpriteCounts)
	m.spriteListSet = snapshot.SpriteList
	m.spriteList = m.spriteListSet & (len(m.spriteCounts) - 1)
	m.tables = make(map[int]uint32, len(snapshot.SpriteTables))
	for index, address := range snapshot.SpriteTables {
		m.tables[index] = address
	}
	for _, slot := range snapshot.OwnedPictures {
		if slot >= 0 && slot <= m.maxPictureSlot() {
			m.pictureOwned[slot] = true
		}
	}
	return m.rebuildDecodedPictures(!snapshot.PicturesPredecoded)
}

// rebuildDecodedPictures reconstructs the sprite views from script memory.
func (m *Machine) rebuildDecodedPictures(upgrade bool) error {
	decodedPictures := make(map[uint32]*render.Picture)
	for slot := 0; slot <= m.maxPictureSlot(); slot++ {
		picture, err := m.ReadU32(PictureAddress(slot))
		if err != nil || picture == 0 {
			continue
		}
		if decoded, ok := decodedPictures[picture]; ok {
			m.pictures[slot] = decoded
			continue
		}
		length := m.fileSizes[picture]
		fileBacked := length != 0
		if length == 0 {
			length = m.blocks[picture]
		}
		if length == 0 || length > 1<<31-1 {
			continue
		}
		data, err := m.ReadBytes(picture, int32(length))
		if err != nil || len(data) < 8 {
			continue
		}
		var decoded *render.Picture
		magic, _ := m.ReadU32(picture)
		if upgrade && fileBacked && magic == 0 {
			// Older 04B0 cleared the magic but left incremental rows in
			// their archived form. 04B2 retains the magic and raw bytes.
			var prepared []byte
			decoded, prepared, err = render.UpgradeRelocatedS25(data, picture)
			if err == nil {
				if err := m.WriteBytes(picture, prepared); err != nil {
					return err
				}
			}
		} else {
			decoded, err = render.DecodeS25Relocated(data, picture)
		}
		if err == nil {
			decodedPictures[picture] = decoded
			m.pictures[slot] = decoded
		}
	}
	return nil
}
