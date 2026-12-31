package gamesys

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/core"
)

const (
	quickSlot uint32 = 150
	selectionSlot uint32 = 151
)

func (s *Session) slotPath(slot uint32) string {
	name := fmt.Sprintf("SAVE%04d.dat", slot+1)
	if isLegacyBoard(s.progress.product) {
		name = strings.ToUpper(name)
	}
	switch slot {
	case quickSlot:
		name = "QSAVE.DAT"
	case selectionSlot:
		name = "SELSAVE.DAT"
	}
	return filepath.Join(s.saveDir, name)
}

func (s *Session) slotIndices() []uint32 {
	entries, _ := os.ReadDir(s.saveDir)
	names := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names[entry.Name()] = true
		}
	}
	var indices []uint32
	for i := range selectionSlot+1 {
		if names[filepath.Base(s.slotPath(i))] {
			indices = append(indices, i)
		}
	}
	return indices
}

func (s *Session) readSlot(index uint32) (*nativeSave, error) {
	if index > selectionSlot {
		return nil, errors.New("kaguya: invalid GAME_SYS save number")
	}
	raw, err := readBounded(s.slotPath(index), maxSaveSize)
	if err != nil {
		return nil, err
	}
	v, err := decodeEditionSave(raw, s.progress.product)
	if err != nil {
		return nil, err
	}
	if v.product == "" || v.product != s.progress.product || !slices.Equal(v.names, s.progress.names) {
		return nil, errors.New("kaguya: save belongs to a different GAME_SYS edition")
	}
	return v, nil
}

func (v *nativeSave) stamp() string {
	d := v.date
	return fmt.Sprintf("%04d-%02d-%02d %02d:%02d", binary.LittleEndian.Uint16(d[:2]), d[2], d[3], d[4], d[5])
}

func (s *Session) preview(v *nativeSave) core.SlotPreview {
	p := core.SlotPreview{SavedAt: v.stamp(), Summary: v.comment}
	if len(v.log) >= recordSize {
		line := v.log[len(v.log)-recordSize:]
		p.Speaker, _ = s.labelString(word(line, 4))
		if s.textOffsets != nil && word(line, 0) == 1 {
			p.Text, _ = s.labelString(word(line, 8))
		} else {
			p.Text, _ = s.scriptString(word(line, 8))
		}
		if p.Summary == "" {
			p.Summary = p.Text
		}
	}
	return p
}

func (s *Session) PreviewSlot(index uint32) (core.SlotPreview, bool) {
	v, err := s.readSlot(index)
	if err != nil {
		return core.SlotPreview{}, false
	}
	return s.preview(v), true
}

func (s *Session) Slots() []core.Slot {
	var out []core.Slot
	for _, index := range s.slotIndices() {
		if v, err := s.readSlot(index); err == nil {
			p := s.preview(v)
			out = append(out, core.Slot{Index: index, Title: v.title, SavedAt: p.SavedAt, Summary: p.Summary, Exists: true})
		}
	}
	return out
}

// The native PC points to the *current* opcode relative to the code body.
// A choice starts at 09, before its variable-length list of 0A records.
func (s *Session) recordInstruction(in instruction, address int) {
	if s.menu.replaying {
		return
	}
	switch in.op {
	case 0x09:
		s.resumePC = address
	case 0x0b:
		if s.ready && s.step == core.StepAwaitChoice {
			if err := s.Save(selectionSlot, ""); err != nil {
				core.Logf("kaguya: SELSAVE: %v", err)
			}
		}
	case 0x13:
		if s.step != core.StepAwaitInput || (len(in.args) != 12 && len(in.args) != 8) {
			return
		}
		s.resumePC = address
		s.lastLinePC = address
		var line [recordSize]byte
		copy(line[4:12], in.args[:8])
		binary.LittleEndian.PutUint32(line[12:], uint32(len(s.rows)))
		copy(line[32:36], in.args[8:])
		voice, _ := japanese.ShiftJIS.NewEncoder().String(s.lastVoice)
		copy(line[16:31], voice)
		s.messageLog = append(s.messageLog, line[:]...)
		s.logDirty = true
	case 0x47:
		key := strings.ToLower(strings.TrimSuffix(s.scriptName, ".scr"))
		s.progress.unlock(s.progress.byScene[key])
	case 0x54:
		if s.choosingRoute {
			s.resumePC = address
		}
	}
}

func nativeAudio(folder, name string) string {
	if name == "" {
		return ""
	}
	return folder+"/"+strings.TrimSuffix(name, ".ogg")+".ogg"
}

func audioStem(folder, name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	return strings.TrimSuffix(strings.TrimPrefix(name, folder+"/"), ".ogg")
}

func layerRecord(kind int32, name, image string, x, y, priority int, tint uint32) saveLayer {
	l := saveLayer{name: name, image: image}
	l.header[0] = kind
	l.fields[1] = int32(tint)
	l.fields[7], l.fields[8] = int32(math.Float32bits(float32(x))), int32(math.Float32bits(float32(y)))
	l.fields[11], l.fields[13], l.fields[21] = int32(priority), 255, 1
	return l
}

func (s *Session) saveLayers() []saveLayer {
	layers := []saveLayer{layerRecord(0, "adv_back", s.background.name, 0, 0, 10, s.visual.backgroundTint)}
	for i, layer := range s.visual.layers {
		id := uint16(i+7)
		base, face := s.visual.bases[id].name, s.sprites[id].name
		l := layerRecord(2, fmt.Sprintf("adv_sp%d", i+1), base, layer.x, layer.y, layer.priority, layer.tint)
		if face != "" || s.visual.overlays[id].name != "" || s.visual.accessories[id].name != "" {
			l.children = []saveLayer{layerRecord(2, l.name, face, 0, 0, layer.priority, 0)}
		}
		if name := s.visual.overlays[id].name; name != "" || s.visual.accessories[id].name != "" {
			l.children = append(l.children, layerRecord(2, l.name, name, 0, 0, layer.priority, 0))
		}
		if name := s.visual.accessories[id].name; name != "" {
			l.children = append(l.children, layerRecord(2, l.name, name, 0, 0, layer.priority, 0))
		}
		layers = append(layers, l)
	}
	if s.foreground.name != "" {
		// The layer lookup uses type 1 for adv_event. The SCR image
		// operand 0x400 is a command selector, not the serialized type.
		layers = append(layers, layerRecord(1, "adv_event", s.foreground.name, 0, 0, 300, s.visual.foregroundTint))
	}
	return layers
}

func (s *Session) Save(index uint32, title string) error {
	if index > selectionSlot || s.menu.replaying || s.resumePC < 12 ||
		(s.step != core.StepAwaitInput && s.step != core.StepAwaitChoice && !s.choosingRoute) {
		return errors.New("kaguya: no GAME_SYS save point at this instruction")
	}
	if s.progress.product == "" {
		return errors.New("kaguya: unrecognized GAME_SYS product")
	}
	now := time.Now()
	v := nativeSave{
		product: s.progress.product, title: s.chapterTitle,
		date: [6]byte{byte(now.Year()), byte(now.Year()>>8), byte(now.Month()), byte(now.Day()), byte(now.Hour()), byte(now.Minute())},
		status: [7]int32{0,-1,1,0xffffff,0xffffff}, reset: [2]int32{-1,-1},
		script: strings.TrimSuffix(s.scriptName, ".scr"),
		layers: s.saveLayers(), mask: s.visual.maskName,
		music: nativeAudio("bgm", s.bgm), scenarios: s.scenarios,
		names: s.progress.names, stack: s.calls, log: s.messageLog,
	}
	if prev := s.slotMeta; prev != nil {
		v.status, v.reset, v.tail, v.graph, v.musicMode = prev.status, prev.reset, prev.tail, prev.graph, prev.musicMode
	}
	v.status[0] = int32(s.resumePC-12)
	if index < quickSlot {
		v.slot = int32(index+1)
		if title != "" && title != s.info.Title && title != v.title {
			if _, err := japanese.ShiftJIS.NewEncoder().String(title); err == nil {
				v.comment = title
			}
		}
	}
	for i, name := range s.loops {
		v.loops[i] = nativeAudio("wav", name)
	}
	for i, value := range s.variables {
		if i < 0 || int(i) >= len(v.locals) {
			return fmt.Errorf("kaguya: local variable %d outside native bank", i)
		}
		v.locals[i] = value
	}
	if isLegacyBoard(v.product) {
		s.setLegacyCheckpoint(&v)
	}
	data, err := v.encode(index < quickSlot)
	if err != nil {
		return err
	}
	if err := writeAtomic(s.slotPath(index), data); err != nil {
		return err
	}
	if index == quickSlot {
		s.quickAvailable, s.dirty = true, true
	}
	delete(s.slotThumbs, index)
	return s.Checkpoint()
}

func (s *Session) restoreLayers(v *nativeSave) error {
	s.resetVisual()
	s.visual.maskName = v.mask
	s.background, s.foreground = picture{}, picture{}
	s.sprites = make(map[uint16]picture)
	for _, l := range v.layers {
		switch {
		case l.name == "adv_back":
			if err := s.setBackground(l.image); err != nil {
				return err
			}
			s.visual.backgroundTint = uint32(l.fields[1])
		case l.name == "adv_event":
			s.visual.foregroundTint = uint32(l.fields[1])
			if err := s.setForeground(l.image); err != nil {
				return err
			}
		case strings.HasPrefix(l.name, "adv_sp"):
			i, err := strconv.Atoi(l.name[6:])
			if err != nil || i < 1 || i > len(s.visual.layers) {
				return errNativeData
			}
			t := &s.visual.layers[i-1]
			x, y := math.Float32frombits(uint32(l.fields[7])), math.Float32frombits(uint32(l.fields[8]))
			if !(x >= -65536 && x <= 65536 && y >= -65536 && y <= 65536) {
				return errNativeData
			}
			t.x, t.y, t.priority, t.tint = int(x), int(y), int(l.fields[11]), uint32(l.fields[1])
			face := ""
			if len(l.children) != 0 {
				face = l.children[0].image
			}
			if len(l.children) > 1 && (s.progress.product == "KA-0125" || s.progress.product == "KA-0120") {
				overlay, err := s.actorPart(picture{}, l.children[1].image)
				if err != nil {
					return err
				}
				s.visual.overlays[i+6] = overlay
				if len(l.children) > 2 && s.progress.product == "KA-0120" {
					part, err := s.actorPart(picture{}, l.children[2].image)
					if err != nil {
						return err
					}
					s.visual.accessories[i+6] = part
				}
			}
			if l.image != "" || face != "" {
				if err := s.setActor(uint16(i+6), l.image, face); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Session) restoreLog(data []byte) error {
	s.backlog, s.text, s.lastMessage = nil, core.TextState{}, -1
	s.history, s.rows = nil, nil
	s.messageLog, s.logDirty = data, true
	for len(data) >= recordSize {
		name, index := word(data, 4), word(data, 8)
		// WFL1 的选项历史使用文本池字节地址。不能用作对白表下标。
		choice := s.textOffsets != nil && word(data, 0) == 1
		var body string
		var err error
		if choice {
			body, err = s.labelString(index)
		} else {
			body, err = s.scriptString(index)
		}
		if err != nil {
			return err
		}
		speaker, err := s.labelString(name)
		if err != nil {
			return err
		}
		s.text = core.TextState{Speaker: speaker, Text: body, Awaiting: 1}
		voice, _, _ := strings.Cut(string(data[16:32]), "\x00")
		s.history = append(s.history, historyLine{speaker: speaker, voice: voice})
		if !choice {
			s.lastMessage = index
		}
		s.backlog = append(s.backlog, core.TextUnit{ID: fmt.Sprint(index), File: s.scriptName, Text: body})
		data = data[recordSize:]
	}
	return nil
}

// Only re-enter a checked suspension point. In particular, loading a file
// must never run arbitrary intervening branch, unlock or autosave commands.
func (s *Session) restorePoint(v *nativeSave) error {
	if err := s.loadScript(v.script+".scr"); err != nil {
		return err
	}
	if err := s.jump(v.status[0]); err != nil {
		return err
	}
	// An address in the middle of a string can happen to look like a
	// dialogue header. Check the actual instruction boundaries first.
	for pc := scriptHeader; pc < s.pc; {
		_, end, err := s.instructionAt(pc)
		if err != nil || end > s.pc {
			return errNativeData
		}
		pc = end
	}
	in, next, err := s.instructionAt(s.pc)
	if err != nil {
		return err
	}
	s.resumePC = s.pc
	log := v.log
	if in.op == 0x13 && len(log) >= recordSize {
		// SaveData restores count-1 history records. Replaying the last
		// dialogue from UF01 supplies the current language and voice.
		// Keep the original layout and voice metadata when this is the
		// same UF01 record. The Windows line count depends on its font.
		log = log[:len(log)-recordSize:len(log)-recordSize]
	}
	if err := s.restoreLog(log); err != nil {
		return err
	}
	s.calls, s.chapterTitle = v.stack, v.title
	if in.op == 0x09 {
		s.rows = splitMessage(s.text.Text)
	}
	s.pc, s.step = next, core.StepContinue
	switch in.op {
	case 0x13:
		s.lastLinePC = s.resumePC
		if err := s.presentLine(in); err != nil {
			return err
		}
		if s.step != core.StepAwaitInput {
			return errNativeData
		}
		if len(v.log) >= recordSize {
			last := v.log[len(v.log)-recordSize:]
			if word(last, 4) == word(in.args, 0) && word(last, 8) == word(in.args, 4) {
				s.messageLog = v.log
				return nil
			}
		}
		s.recordInstruction(in, s.resumePC)
	case 0x09:
		if err := s.execute(in); err != nil {
			return err
		}
		for range 256 {
			item, end, err := s.instructionAt(s.pc)
			if err != nil || item.op != 0x0a && item.op != 0x0b {
				return errNativeData
			}
			s.pc = end
			if err := s.execute(item); err != nil {
				return err
			}
			if item.op == 0x0b {
				return nil
			}
		}
		return errNativeData
	case 0x54:
		if v.product == "old-train" && in.flags == 0 {
			// 旧版本在序章日期上直接保存了地图，首次读取时补上缺少的跨日。
			if s.variables[18] == 3 && s.variables[19] == 23 {
				s.advanceTrainClock()
			}
			return s.enterMap()
		}
		if v.product == "old-train" && (in.flags == 1 || in.flags == 0x101) {
			// 存档里的计数已经扣除了上回合，读档只恢复操作面板。
			return s.enterTrainTurn(false, true)
		}
		if in.flags != 1 && !isLegacyBoard(v.product) {
			return errNativeData
		}
		return s.execute(in)
	default:
		return fmt.Errorf("kaguya: unsupported GAME_SYS resume opcode %#x", in.op)
	}
	return nil
}

func (s *Session) Load(index uint32) (core.Step, error) {
	v, err := s.readSlot(index)
	if err != nil {
		return s.step, err
	}
	// Validate assets, script and history against an isolated timeline.
	// In particular markScript and presentLine mutate slices in place.
	next := *s
	next.scriptCache = maps.Clone(s.scriptCache)
	next.flags = slices.Clone(s.flags)
	next.progress.scripts = slices.Clone(s.progress.scripts)
	next.scenarios = v.scenarios
	next.resetScript()
	next.finishReveal()
	next.skipTarget, next.startupDone = 0, true
	next.menu = gameMenu{}
	next.request = ""
	next.stopPlaybackMode()
	next.resetTools()
	next.variables = make(map[int32]int32)
	for i, value := range v.locals {
		next.variables[int32(i)] = value
	}
	next.choices, next.choiceOffsets, next.choosingRoute = nil, nil, false
	next.lastVoice, next.bgm, next.voice, next.loops = "", "", false, [4]string{}
	next.buttonHover, next.buttonPress, next.lastError = "", "", ""
	next.showWindow, next.skip, next.dirty = true, false, true
	next.events = []core.AudioEvent{{Kind: 9}}
	if err := next.restoreLayers(v); err != nil {
		return s.step, err
	}
	if err := next.startBGM(audioStem("bgm", v.music)); err != nil {
		return s.step, err
	}
	for i, name := range v.loops {
		if name != "" {
			next.playLoop(audioStem("wav", name), uint32(i))
		}
	}
	if err := next.restorePoint(v); err != nil {
		return s.step, err
	}
	next.slotMeta = v
	*s = next
	return s.step, nil
}

func writeAtomic(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".gamesys-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
