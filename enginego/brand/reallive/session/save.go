package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm"
	"kizuna/enginego/brand/reallive/vm/text"
	"kizuna/enginego/core"
)

// Native saves are shared by script commands, the original menus and the
// host. KZRL1 is retained as a read path for older app releases.
const saveMagic = "KZRL1"

func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return errNotOpen
	}
	return s.machine.SaveNamedSlot(int32(slot), vm.SaveNativeCapture(s.machine), sanitizeTitle(title))
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	if err := s.machine.UIDialogLoadSlot(int32(slot)); err != nil {
		s.lastErr = err.Error()
		return s.step, err
	}
	s.lastErr = ""
	s.machine.JustLoaded = true
	s.step = core.StepContinue
	s.lastTick = time.Now()
	return s.pumpLocked(1)
}

func (s *Session) decodeSave(data []byte) error {
	r := format.NewReader(data)
	magic, err := r.Str()
	if err != nil || magic != saveMagic {
		return fmt.Errorf("reallive: not a Kizuna RealLive save")
	}
	if _, err := r.Str(); err != nil { // title
		return err
	}
	if _, err := r.Str(); err != nil { // saved at
		return err
	}
	sections, err := r.Sections()
	if err != nil {
		return err
	}
	s.sys.ResetPresentation()
	s.sys.Selection = nil
	for _, section := range sections {
		reader := format.NewReader(section.Body)
		switch section.Name {
		case "machine":
			if err := s.loadMachine(reader); err != nil {
				return err
			}
		case "memory":
			if err := s.loadMemory(reader); err != nil {
				return err
			}
		case "text":
			if err := s.loadText(reader); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Session) loadMachine(r *format.Reader) error {
	scene, err := r.I32()
	if err != nil {
		return err
	}
	ip, err := r.I32()
	if err != nil {
		return err
	}
	store, err := r.I32()
	if err != nil {
		return err
	}
	line, err := r.I32()
	if err != nil {
		return err
	}
	count, err := r.Len()
	if err != nil {
		return err
	}
	type frameData struct {
		scene, ip int32
		kind      byte
	}
	frames := make([]frameData, 0, count)
	for i := 0; i < count; i++ {
		frameScene, err := r.I32()
		if err != nil {
			return err
		}
		frameIP, err := r.I32()
		if err != nil {
			return err
		}
		kind, err := r.U8()
		if err != nil {
			return err
		}
		frames = append(frames, frameData{scene: frameScene, ip: frameIP, kind: kind})
	}
	scenario, err := s.archive.Scenario(scene)
	if err != nil {
		return err
	}
	stack := make([]*vm.Frame, 0, len(frames))
	for _, frame := range frames {
		frameScenario, err := s.archive.Scenario(frame.scene)
		if err != nil {
			return err
		}
		stack = append(stack, vm.NewFrame(frameScenario, int(frame.ip), vm.FrameKind(frame.kind)))
	}
	if len(stack) == 0 {
		stack = append(stack, vm.NewFrame(scenario, int(ip), vm.FrameRoot))
	}
	s.machine.Stack = stack
	s.machine.Store = store
	s.machine.Line = line
	s.machine.Halted = false
	s.machine.ClearLongOps()
	return nil
}

func (s *Session) loadMemory(r *format.Reader) error {
	memory := s.machine.Memory
	for i := range memory.Local.Ints {
		values, err := r.I32s()
		if err != nil {
			return err
		}
		copy(memory.Local.Ints[i], values)
	}
	strS, err := r.Strs()
	if err != nil {
		return err
	}
	copy(memory.Local.StrS, strS)
	names, err := r.Strs()
	if err != nil {
		return err
	}
	copy(memory.Local.LocalNames, names)
	intG, err := r.I32s()
	if err != nil {
		return err
	}
	copy(memory.Global.IntG, intG)
	intZ, err := r.I32s()
	if err != nil {
		return err
	}
	copy(memory.Global.IntZ, intZ)
	strM, err := r.Strs()
	if err != nil {
		return err
	}
	copy(memory.Global.StrM, strM)
	globalNames, err := r.Strs()
	if err != nil {
		return err
	}
	copy(memory.Global.GlobalNames, globalNames)
	allRead, err := r.Bool()
	if err != nil {
		return err
	}
	memory.Global.AllRead = allRead
	count, err := r.Len()
	if err != nil {
		return err
	}
	memory.Global.Kidoku = make(map[int32][]uint64, count)
	for i := 0; i < count; i++ {
		number, err := r.I32()
		if err != nil {
			return err
		}
		words, err := r.Len()
		if err != nil {
			return err
		}
		bits := make([]uint64, 0, words)
		for j := 0; j < words; j++ {
			word, err := r.U64()
			if err != nil {
				return err
			}
			bits = append(bits, word)
		}
		memory.Global.Kidoku[number] = bits
	}
	return nil
}

func (s *Session) loadText(r *format.Reader) error {
	active, err := r.I32()
	if err != nil {
		return err
	}
	lines, err := r.Strs()
	if err != nil {
		return err
	}
	voices, err := r.I32s()
	if err != nil {
		return err
	}
	name, err := r.Str()
	if err != nil {
		return err
	}
	log, err := r.Strs()
	if err != nil {
		return err
	}
	s.sys.Text.Active = int(active)
	s.sys.Text.CurrentPage = textPage(lines, voices, name)
	s.sys.Text.Log = log
	count, err := r.Len()
	if err != nil {
		return err
	}
	for i := 0; i < count && i < len(s.sys.Text.States); i++ {
		visible, err := r.Bool()
		if err != nil {
			return err
		}
		stateName, err := r.Str()
		if err != nil {
			return err
		}
		x, err := r.I32()
		if err != nil {
			return err
		}
		y, err := r.I32()
		if err != nil {
			return err
		}
		state := &s.sys.Text.States[i]
		state.Visible = visible
		state.Name = stateName
		state.X, state.Y = x, y
	}
	return nil
}

func textPage(lines []string, voices []int32, name string) text.BacklogPage {
	return text.BacklogPage{Lines: lines, Voices: voices, Name: name}
}

// Slots lists the saved slots of the game: the Kizuna files and the native
// containers a script or an earlier run wrote.
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	byIndex := s.saveSessionNativeSlots()
	if byIndex == nil {
		byIndex = make(map[uint32]core.Slot)
	}
	if s.saveDir != "" {
		entries, _ := os.ReadDir(s.saveDir)
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasPrefix(name, "slot") || !strings.HasSuffix(name, ".sav") {
				continue
			}
			index, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, "slot"), ".sav"), 10, 31)
			if err != nil {
				continue
			}
			if _, exists := byIndex[uint32(index)]; !exists {
				title, savedAt := readSlotMeta(filepath.Join(s.saveDir, name))
				byIndex[uint32(index)] = core.Slot{Index: uint32(index), Title: title, SavedAt: savedAt, Exists: true}
			}
		}
	}
	slots := make([]core.Slot, 0, len(byIndex))
	for _, slot := range byIndex {
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].Index < slots[j].Index })
	return slots
}

// saveSessionNativeSlots lists the native containers under the save
// directory, keyed by slot number. Metadata comes from
// the header section (title, date, scene and line), like save.rs's
// slot_header.
func (s *Session) saveSessionNativeSlots() map[uint32]core.Slot {
	dir := vm.SaveNativeSaveDir(s.machine)
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	slots := make(map[uint32]core.Slot)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		index, ok := saveSessionSlotIndex(entry.Name())
		if !ok {
			continue
		}
		data, err := vm.ReadSaveMetadata(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		header, err := vm.SaveNativeReadHeader(data)
		if err != nil {
			continue
		}
		if _, exists := slots[index]; exists && !strings.HasPrefix(entry.Name(), "save") {
			continue
		}
		slots[index] = core.Slot{
			Index:   index,
			Title:   header.Title,
			SavedAt: saveSessionDate(header.Date),
			Exists:  true,
		}
	}
	return slots
}

// saveSessionSlotIndex parses a native slot file name: the port's 0001.sav
// or the reference's save001.sav (the global save is not a slot).
func saveSessionSlotIndex(name string) (uint32, bool) {
	name, ok := strings.CutSuffix(name, ".sav")
	if !ok || name == "" || name == "global" {
		return 0, false
	}
	name = strings.TrimPrefix(name, "save")
	index, err := strconv.Atoi(name)
	if err != nil || index < 0 {
		return 0, false
	}
	return uint32(index), true
}

// saveSessionDate formats a save header date for the host's slot list.
func saveSessionDate(date [8]int32) string {
	if date[0] == 0 && date[1] == 0 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d", date[0], date[1], date[2], date[4], date[5])
}

// readSlotMeta reads only the header of a save (title and time), not the body.
func readSlotMeta(path string) (title, savedAt string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	r := format.NewReader(data)
	if magic, err := r.Str(); err != nil || magic != saveMagic {
		return "", ""
	}
	title, _ = r.Str()
	savedAt, _ = r.Str()
	return title, savedAt
}

// Scenes lists the scenarios of the archive for the gallery.
func (s *Session) Scenes() []core.Scene {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.archive == nil {
		return nil
	}
	numbers := s.archive.Numbers()
	out := make([]core.Scene, 0, len(numbers))
	for _, number := range numbers {
		out = append(out, core.Scene{
			ID:    uint32(number),
			Name:  fmt.Sprintf("SEEN%04d", number),
			Title: fmt.Sprintf("SEEN%04d", number),
			Index: uint32(number),
		})
	}
	return out
}
