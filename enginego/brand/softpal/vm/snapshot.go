package vm

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"sort"
)

// snapshotVersion is bumped whenever the portable snapshot layout changes.
// Readers reject unknown versions instead of silently restoring garbage.
const snapshotVersion uint32 = 1

// spriteRecord is the serializable form of one sprite slot.
type spriteRecord struct {
	Slot   int32
	Sprite Sprite
}

// machineSnapshot is the serializable subset of Machine. It deliberately
// excludes transient host state (input edges, wait deadlines, frame events and
// diagnostic buffers) that is meaningless across a save/load boundary.
type machineSnapshot struct {
	Version uint32

	PC        uint32
	EntryPC   uint32
	Vars      []int32
	Stack     []int32
	ArgStack  []int32
	CallStack []uint32
	ArgBase   int32

	DrawableSerial uint32
	Status   Status
	CurrentWait Wait
	Messages [8]scriptMessage

	UserMem     []int32
	SystemMem   []int32
	TempMem     []int32
	MemDatWords []int32
	ListPoints  []uint32

	TimeMS uint32

	Registered bool
	Extended   bool

	TextLang int
	ReadIDs  []uint32
	CurrentLineRead bool

	Text    TextSystem
	Sprites []spriteRecord
	Backbuffer *Sprite
	PendingMotion map[int32]spriteMotion
	Attachments map[[2]int32]childBinding
	TargetRender []spriteBinding
	TransitionSources map[int32]Sprite
	SpriteTransitions map[int32]SpriteTransition
	Buttons buttonSnapshot
	Audio   AudioSystem
	Select  SelectSystem
	Save    SaveSystem
	System  SystemState
	Strings stringSnapshot
	History historySnapshot
	Tips    TipsSystem
	Actions ActionSystem
	Random  randomSnapshot
	Font    FontSystem
	Thread  ThreadSystem
	Effects WindowEffects
	Run RunSystem
}

type buttonSnapshot struct {
	Entries []*Button
	Groups map[int32]*buttonGroupRecord
	Shortcuts map[int32]*systemButtonEntry
	PushQueue map[int32][]int32
	ReleaseMode bool
}

type stringSnapshot struct {
	Slots  []string
	Cursor int
}

type historySnapshot struct {
	Records []HistoryRecord
	Max     int
	Active  bool
	Rect [4]int32
	Layout [7]int32
	Colors [2]uint32
	Scroll int32
	Icons historyIcons
	Checkpoint int32
}

type randomSnapshot struct {
	Ring   []uint32
	Cursor uint32
	LCG uint32
}

// Snapshot serializes the portable machine state. The result is stable across
// runs of the same build and is stored by the session inside its save slot.
func (m *Machine) Snapshot() ([]byte, error) {
	// Encode synchronously while the caller owns the VM. The encoder reads
	// the banks without retaining them, so copying their entire contents
	// before every automatic ADV checkpoint would only create GC pressure.
	snap := machineSnapshot{
		Version:     snapshotVersion,
		PC:          m.PC,
		EntryPC:     m.EntryPC,
		Vars:        m.Vars,
		Stack:       m.Stack,
		ArgStack:    m.ArgumentStack,
		CallStack:   m.CallStack,
		ArgBase:     m.ArgumentBase,
		Status:      m.Status,
		CurrentWait: m.CurrentWait,
		DrawableSerial: m.DrawableSerial,
		Messages:    m.Messages,
		UserMem:     m.UserMem,
		SystemMem:   m.SystemMem,
		TempMem:     m.TempMem,
		MemDatWords: m.MemDatWords,
		ListPoints:  m.ListPointStack,
		TimeMS:      m.TimeMS,
		Registered:  m.Registered,
		Extended:    m.Extended,
		TextLang:    m.TextLang,
		CurrentLineRead: m.CurrentLineRead,
		Text:        m.Text,
		Audio:       m.Audio,
		Select:      m.Select,
		Save:        m.Save,
		System:      m.System,
		Tips:        m.Tips,
		Actions:     m.Action,
		PendingMotion: m.Sprites.pendingMotion,
		Attachments: m.Sprites.childLanes,
		TargetRender: m.Sprites.targetRender,
		TransitionSources: m.Sprites.transitionSources,
		SpriteTransitions: m.Sprites.transitions,
		Font:        m.Font,
		Backbuffer: m.Backbuffer,
		Thread:      m.Thread,
		Effects:     m.Effects,
		Run: m.Run,
		Strings:     stringSnapshot{Slots: m.Strings.slots, Cursor: m.Strings.cursor},
		History: historySnapshot{
			Records: m.History.records, Max: m.History.max, Active: m.History.active,
			Rect: m.History.rect, Layout: m.History.layout, Colors: m.History.colors, Scroll: m.History.scroll,
			Icons: m.History.icons,
			Checkpoint: m.History.checkpoint,
		},
		Random:      randomSnapshot{Ring: m.Random.ring, Cursor: m.Random.cursor, LCG: m.Random.lcg},
	}
	snap.Buttons = buttonSnapshot{
		Entries: m.Buttons.All(), PushQueue: m.Buttons.pushQueue, ReleaseMode: m.Buttons.releaseMode,
	}
	if aux := m.Buttons.aux; aux != nil {
		snap.Buttons.Groups, snap.Buttons.Shortcuts = aux.groups, aux.system
	}
	for id := range m.ReadTextIDs {
		snap.ReadIDs = append(snap.ReadIDs, id)
	}
	sort.Slice(snap.ReadIDs, func(i, j int) bool { return snap.ReadIDs[i] < snap.ReadIDs[j] })
	for slot, sp := range m.Sprites.slots {
		if sp != nil {
			snap.Sprites = append(snap.Sprites, spriteRecord{Slot: slot, Sprite: *sp})
		}
	}
	sort.Slice(snap.Sprites, func(i, j int) bool { return snap.Sprites[i].Slot < snap.Sprites[j].Slot })

	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(&snap); err != nil {
		return nil, fmt.Errorf("softpal: encode snapshot: %w", err)
	}
	return buf.Bytes(), nil
}

// Restore replaces the portable machine state from Snapshot bytes. Host
// transient state (input, waits) is reset so the restored script starts at a
// clean frame boundary.
func (m *Machine) Restore(data []byte) error {
	var snap machineSnapshot
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&snap); err != nil {
		return fmt.Errorf("softpal: decode snapshot: %w", err)
	}
	if snap.Version != snapshotVersion {
		return fmt.Errorf("softpal: unsupported snapshot version %d", snap.Version)
	}
	m.PC = snap.PC
	m.EntryPC = snap.EntryPC
	m.Vars = snap.Vars
	m.Stack = snap.Stack
	m.ArgumentStack = snap.ArgStack
	m.CallStack = snap.CallStack
	m.ArgumentBase = snap.ArgBase
	m.Status = Status{Kind: StatusRunning, PC: snap.PC}
	m.Messages = snap.Messages
	m.CurrentWait = snap.CurrentWait
	if m.CurrentWait.Kind != WaitNone {
		m.Status.Kind = m.CurrentWait.IsClickWaitStatus()
	}
	m.UserMem = snap.UserMem
	m.SystemMem = snap.SystemMem
	m.TempMem = snap.TempMem
	m.MemDatWords = snap.MemDatWords
	m.ListPointStack = snap.ListPoints
	m.TimeMS = snap.TimeMS
	m.Registered = snap.Registered
	m.Extended = snap.Extended
	m.TextLang = snap.TextLang
	m.Text = snap.Text
	m.Audio = snap.Audio
	m.Select = snap.Select
	m.Save = snap.Save
	m.System = snap.System
	m.Tips = snap.Tips
	m.DrawableSerial = snap.DrawableSerial
	m.Action = snap.Actions
	m.Font = snap.Font
	m.Backbuffer = snap.Backbuffer
	m.Thread = snap.Thread
	m.Effects = snap.Effects
	m.Run = snap.Run
	m.Strings.slots = snap.Strings.Slots
	m.Strings.cursor = snap.Strings.Cursor
	m.History.records = snap.History.Records
	m.History.max = snap.History.Max
	m.History.active = snap.History.Active
	m.History.rect = snap.History.Rect
	m.History.layout = snap.History.Layout
	m.History.colors = snap.History.Colors
	m.History.scroll = snap.History.Scroll
	m.History.cache = nil
	m.History.iconSprites = nil
	m.History.icons = snap.History.Icons
	m.History.checkpoint = snap.History.Checkpoint
	m.History.replaying = false
	m.Random.ring = snap.Random.Ring
	m.Random.cursor = snap.Random.Cursor
	m.Random.lcg = snap.Random.LCG
	m.CurrentLineRead = snap.CurrentLineRead
	if m.ReadTextIDs == nil {
		m.ReadTextIDs = make(map[uint32]bool, len(snap.ReadIDs))
	}
	for _, id := range snap.ReadIDs {
		m.ReadTextIDs[id] = true
	}
	m.Sprites = newSpriteSystem()
	m.Sprites.targetRender = snap.TargetRender
	if snap.TransitionSources != nil {
		m.Sprites.transitionSources = snap.TransitionSources
	}
	if snap.SpriteTransitions != nil {
		m.Sprites.transitions = snap.SpriteTransitions
	}
	if snap.Attachments != nil {
		m.Sprites.childLanes = snap.Attachments
	}
	if snap.PendingMotion != nil {
		m.Sprites.pendingMotion = snap.PendingMotion
	}
	for _, rec := range snap.Sprites {
		sprite := rec.Sprite
		m.Sprites.slots[rec.Slot] = &sprite
	}
	m.Buttons = newButtonSystem()
	for _, btn := range snap.Buttons.Entries {
		if btn != nil {
			m.Buttons.Register(btn)
		}
	}
	if snap.Buttons.PushQueue != nil {
		m.Buttons.pushQueue = snap.Buttons.PushQueue
	}
	m.Buttons.releaseMode = snap.Buttons.ReleaseMode
	if snap.Buttons.Groups != nil || snap.Buttons.Shortcuts != nil {
		aux := m.buttonAuxTable()
		if snap.Buttons.Groups != nil {
			aux.groups = snap.Buttons.Groups
		}
		if snap.Buttons.Shortcuts != nil {
			aux.system = snap.Buttons.Shortcuts
		}
	}
	m.FrameEvents = nil
	m.PendingGosubPoints = nil
	m.PendingJumpPoint = nil
	m.modalReturn = nil
	m.WaitSyncRelease = nil
	m.WaitTimeStack = nil
	return nil
}
