package gamesys

import (
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

var scriptSignature = [8]byte{1, 12, 13, 10, 12, ';', 3, 5}

type instruction struct {
	op byte
	flags uint16
	args, strings []byte
	overlay, accessory []byte
}

func (s *Session) loadScript(name string) error {
	name = strings.ToLower(name)
	code := s.scriptCache[name]
	if code == nil {
		var err error
		code, err = s.archives["scr"].Read(name)
		if err != nil {
			return fmt.Errorf("kaguya: GAME_SYS script %q: %w", name, err)
		}
		if len(code) < 16 || [8]byte(code[:8]) != scriptSignature || uint64(binary.LittleEndian.Uint32(code[8:])) != uint64(len(code)-scriptHeader) {
			return fmt.Errorf("kaguya: malformed GAME_SYS script %q", name)
		}
		// The target archives fit within this bound in their entirety.
		// Avoid retaining arbitrary large, expanded archives indefinitely.
		if s.scriptCache == nil || s.cacheBytes+len(code) > 4<<20 {
			s.scriptCache, s.cacheBytes = make(map[string][]byte), 0
		}
		if len(code) <= 4<<20 {
			s.scriptCache[name] = code
			s.cacheBytes += len(code)
		}
	}
	s.code, s.scriptName, s.pc = code, name, scriptHeader
	s.lastLinePC = 0
	s.markScript(name)
	return nil
}

// Record length excludes string operands. Each opcode defines which fixed
// field carries its padded string length, so a string cannot be read as code.
// KA-0125 stores a third AO image after the body and face strings.
// The same field is not a string length in later editions. Both execution
// and native save seeking must advance over exactly the same bytes.
func (s *Session) instructionAt(pc int) (instruction, int, error) {
	in, next, err := decodeInstruction(s.code, pc, s.progress.product)
	if err != nil || (in.op != 0x79 && in.op != 0x8f) {
		return in, next, err
	}
	parts := 0
	switch s.progress.product {
	case "KA-0120":
		parts = 2
	case "KA-0125":
		parts = 1
	}
	for i := 0; i < parts; i++ {
		n := int(word(in.args, 8+i*4))
		if n < 0 || n > len(s.code)-next {
			return instruction{}, pc, fmt.Errorf("truncated actor overlay")
		}
		if i == 0 {
			in.overlay = s.code[next:next+n]
		} else {
			in.accessory = s.code[next:next+n]
		}
		next += n
	}
	return in, next, err
}

func nextInstruction(code []byte, pc int) (instruction, int, error) {
	return decodeInstruction(code, pc, "")
}

func decodeInstruction(code []byte, pc int, product string) (instruction, int, error) {
	if pc < 12 || pc > len(code)-4 {
		return instruction{}, pc, fmt.Errorf("invalid instruction address")
	}
	header := code[pc:]
	extent := int(header[1])
	if extent < 4 || extent > len(header) {
		return instruction{}, pc, fmt.Errorf("invalid instruction length %d", extent)
	}
	in := instruction{op: header[0], flags: binary.LittleEndian.Uint16(header[2:]), args: header[4:extent]}
	// Early builds use actor slots 6..10. Normalize only layer operands,
	// leaving branch IDs and script offsets in the original coordinate space.
	if earlyActorSlots(product) {
		switch in.op {
		case 0x17, 0x58, 0x72, 0x73, 0x79, 0x7a, 0x8f, 0x90, 0x96, 0x97:
			if threeActorSlots(product) {
				switch byte(in.flags) {
				case 2, 3, 4:
					in.flags += 5
				case 5:
					in.flags -= 3
				case 7:
					in.flags -= 3
				}
			} else if layer := byte(in.flags); layer >= 6 && layer <= 10 {
				in.flags++
			}
		case 0x15:
			if product == "old-quartet" && in.flags == 0x100 {
				in.flags = 0
			} else if threeActorSlots(product) && (in.flags == 0x700 || in.flags == 0x800) {
				in.flags -= 0x300
			}
		case 0x13:
			in.flags = in.flags>>8 | in.flags<<8
		case 0x86, 0x87, 0x88:
			if product != "KA-0111" {
				in.op++
			}
		}
	}
	var extra uint64
	if isLegacyBoard(product) {
		// The old subtitle record has TWO padded strings. Later engines
		// put only the first length in this opcode. Never reinterpret
		// the trailing subtitle as an instruction or a jump target.
		switch in.op {
		case 0x89:
			extra = uint64(byte(in.flags)) + uint64(in.flags>>8)
		case 0x12, 0x6d, 0x8c:
			extra = uint64(in.flags >> 8)
		case 0x52:
			if len(in.args) == 0 {
				extra = uint64(in.flags >> 8)
				in.flags &= 255
			}
		case 0x62, 0x85:
			if len(in.args) != 4 {
				return instruction{}, pc, fmt.Errorf("invalid APS3 reference")
			}
			extra = uint64(in.flags >> 8)
			for _, n := range in.args {
				extra += uint64(n)
			}
		}
	}
	switch in.op {
	case 0x0c, 0x50, 0x91, 0x92, 0x93:
		extra = uint64(in.flags >> 8)
	case 0x13:
		if n := byte(in.flags); n != 255 {
			extra = uint64(n)
		}
	case 0x5e, 0x70, 0x89:
		if in.op != 0x89 || !isLegacyBoard(product) {
			extra = uint64(byte(in.flags))
		}
	case 0x15:
		if len(in.args) != 4 {
			return instruction{}, pc, fmt.Errorf("invalid image operand")
		}
		extra = uint64(word(in.args, 0))
	case 0x52:
		if len(in.args) == 0 && isLegacyBoard(product) {
			break
		}
		if len(in.args) != 1 {
			return instruction{}, pc, fmt.Errorf("invalid audio operand")
		}
		extra = uint64(in.args[0])
	case 0x79, 0x8f, 0x90:
		if in.op == 0x79 && len(in.args) != 16 && len(in.args) != 8 ||
			in.op == 0x8f && len(in.args) != 28 && len(in.args) != 20 ||
			in.op == 0x90 && (!earlyActorSlots(product) || len(in.args) != 20) {
			return instruction{}, pc, fmt.Errorf("invalid sprite operand")
		}
		body, face := word(in.args, 0), word(in.args, 4)
		if body < 0 || face < 0 {
			return instruction{}, pc, fmt.Errorf("negative sprite operand length")
		}
		extra = uint64(body) + uint64(face)
	}
	if extra > uint64(len(header)-extent) {
		return instruction{}, pc, fmt.Errorf("truncated string operands")
	}
	in.strings = header[extent : extent+int(extra)]
	return in, pc+extent+int(extra), nil
}

func word(data []byte, offset int) int32 {
	return int32(binary.LittleEndian.Uint32(data[offset:]))
}

// WFL1 stores speaker and choice operands as byte offsets. Dialogue IDs
// remain one-based ARI indices, including in the native read-flag table.
func (s *Session) labelString(ref int32) (string, error) {
	if s.textOffsets == nil || ref == -1 {
		return s.scriptString(ref)
	}
	label, ok := s.textOffsets[ref]
	if !ok {
		return "", fmt.Errorf("invalid WFL1 label offset %d", ref)
	}
	return label, nil
}

func (s *Session) scriptString(index int32) (string, error) {
	if index == -1 {
		return "", nil
	}
	if index < 0 || int(index) >= len(s.strings) {
		return "", fmt.Errorf("invalid UF01 string index %d", index)
	}
	return s.strings[index].Text, nil
}

func (s *Session) jump(offset int32) error {
	pc := int64(offset) + scriptHeader
	if pc < 12 || pc > int64(len(s.code)-4) {
		return fmt.Errorf("invalid jump target %d", offset)
	}
	s.pc = int(pc)
	return nil
}

func (s *Session) execute(in instruction) error {
	name := func() string { return format.GameSysString(in.strings) }
	switch in.op {
	case 0x00, 0x01:
		return s.assign(in)
	case 0x02:
		if len(in.args) != 4 {
			return fmt.Errorf("invalid jump operand")
		}
		return s.jump(word(in.args, 0))
	case 0x03, 0x04, 0x05, 0x06, 0x07, 0x08:
		return s.branch(in)
	case 0x09:
		// KA-065 uses an empty begin marker. The destination is still
		// supplied by the matching 0x0b instruction.
		if len(in.args) != 4 && !((s.progress.product == "KA-065" || isLegacyBoard(s.progress.product)) && len(in.args) == 0) {
			return fmt.Errorf("invalid choice destination")
		}
		s.choices = s.choices[:0]
		s.choiceOffsets = s.choiceOffsets[:0]
		s.choicePreference = 0
		if in.flags == 1 && len(in.args) == 4 {
			if field, ok := s.progress.choiceFields[word(in.args, 0)]; ok {
				s.choicePreference = int32(s.env.value(field))
			}
		}
	case 0x0a:
		if len(in.args) != 4 || in.flags == 0 {
			return fmt.Errorf("invalid choice entry")
		}
		label, err := s.labelString(word(in.args, 0))
		if err != nil {
			return err
		}
		s.choices = append(s.choices, core.Choice{Name: label, Value: int32(in.flags)})
		s.choiceOffsets = append(s.choiceOffsets, word(in.args, 0))
	case 0x0b:
		if len(s.choices) == 0 || int(in.flags) >= len(s.progress.global) {
			return fmt.Errorf("invalid GAME_SYS choice submission")
		}
		// Flutter passes a zero-based index. SCR compares the selected
		// entry's explicit value (1, 2, ...) with the result variable.
		s.choiceVariable = int32(in.flags)
		// Only an explicit value present in this list can bypass the
		// prompt. Zero, ordinary story branches and stale values wait.
		if s.choicePreference > 0 {
			for _, choice := range s.choices {
				if choice.Value == s.choicePreference {
					s.variables[s.choiceVariable] = choice.Value
					s.choices = nil
					return nil
				}
			}
		}
		s.step = core.StepAwaitChoice
	case 0x0c:
		target := name()
		if target == "" {
			return fmt.Errorf("missing GAME_SYS script name")
		}
		return s.loadScript(target + ".scr")
	case 0x13:
		return s.presentLine(in)
	case 0x12:
		return s.startMovie(name())
	case 0x27:
		return s.finishChapter()
	case 0x3f:
		if s.menu.replaying {
			return s.finishReplay()
		}
		// WFL1 将回想的出口插在剧情中间。正常流程还要执行后面的
		// 完成标记和跳转，否则会在序章中途被送回标题。
		if isLegacyBoard(s.progress.product) {
			return nil
		}
		return s.finishChapter()
	case 0x47:
		// The enclosing Run loop records scenario completion. This point
		// follows the replay-only return in every numbered scenario.
	case 0x50:
		return s.startBGM(name())
	case 0x52:
		// The native effect list stores loop group 0 in slot 1. A
		// transient sound must not replace one of these persistent buses.
		group := uint32(in.flags >> 8)
		if byte(in.flags) == 1 {
			s.playLoop(name(), group+1)
		} else {
			s.playSound("wav", name(), 1, 0x1100+group)
		}
	case 0x53, 0x8d:
		group := uint32(in.flags >> 8)
		if byte(in.flags) == 1 {
			s.stopLoop(group+1)
		} else {
			s.events = append(s.events, core.AudioEvent{Kind: 5, Channel: 0x1100+group})
		}
	case 0x54:
		if s.progress.product == "old-train" {
			switch in.flags {
			case 0:
				return s.enterTrainMap()
			case 3:
				return s.enterTrainEnding()
			case 1, 0x101:
				return s.enterTrainTurn(in.flags == 1, false)
			case 2, 0x102, 0x402, 0x502:
				s.trainHUD = in.flags == 2 || in.flags == 0x402
				return nil
			case 0x202:
				s.variables[200] = 0
				return nil
			case 0x302:
				// GAUGE_UPDATE 的循环只负责表现。一次只应用一次差值，
				// 再置完成位，让原脚本离开 fallen_add_loop。
				if e, _, ok := s.trainCaller(); ok && s.variables[200] == 0 {
					lo, hi := e.limits()
					s.variables[e.gauge] = max(lo, min(hi, s.variables[e.gauge]+s.variables[40]))
				}
				s.variables[200] = 1
				return nil
			}
		}
		if s.legacyMapScene(in.flags) {
			return s.enterMap()
		}
		if in.flags == 0x200 && s.progress.product == "old-maid" {
			in.flags = 0x100
		}
		switch in.flags {
		case 1:
			return s.enterMap()
		case 0:
			_, err := s.Start(0)
			return err
		case 0x100:
			// prog:CALL_SAVE is a subroutine. Its caller owns the last
			// dialogue PC, so leave prog before presenting the slot view.
			if len(s.calls) == 0 {
				return fmt.Errorf("GAME_SYS save screen has no caller")
			}
			if err := s.returnScript(); err != nil {
				return err
			}
			if s.resumePC >= scriptHeader && s.resumePC < len(s.code) && s.code[s.resumePC] == 0x13 {
				s.step = core.StepAwaitInput
				_, err := s.openMenu("save")
				return err
			}
		default:
			return fmt.Errorf("unknown GAME_SYS scene %d", in.flags)
		}
	case 0xaa:
		if in.flags != 4 || len(in.args) != 4 || word(in.args, 0) < 1 || word(in.args, 0) > 2 {
			return fmt.Errorf("invalid animation speed")
		}
		if a := &s.visual.animation; a.clip != nil {
			now := time.Now()
			speed := int(word(in.args, 0))
			a.start = now.Add(-now.Sub(a.start)*time.Duration(a.speed)/time.Duration(speed))
			a.speed, a.due = speed, time.Time{}
		}
	case 0x55, 0x5d:
		s.finishVoice()
	case 0x5e, 0x70:
		return s.transfer(in, name())
	case 0x71:
		return s.returnScript()
	case 0x75:
		// init.scr resets the current input mode before the prologue.
		s.showWindow = true
	case 0x3d:
		// Debug control in logo.scr has no visible output.
	case 0x91:
		if len(in.args) != 8 {
			return fmt.Errorf("invalid actor center")
		}
		s.registerActorCenter(in)
	case 0x92:
		s.voiceGroup = strings.ToLower(name())
	case 0x93:
		if s.voiceGroups == nil {
			s.voiceGroups = make(map[string]string)
		}
		s.voiceGroups[strings.ToLower(name())] = s.voiceGroup
	case 0x94:
		s.voiceGroup = ""
	case 0x77:
		if len(in.args) != 4 {
			return fmt.Errorf("invalid GAME_SYS skip target")
		}
		s.skipTarget = word(in.args, 0)
		if s.skip {
			return s.jump(s.skipTarget)
		}
	case 0x78:
		s.skipTarget = 0
	case 0x87:
		s.stopBGM()
	case 0x88:
		for channel := range s.loops {
			s.stopLoop(uint32(channel))
		}
	case 0x89:
		s.chapterTitle = name()
	case 0x14, 0x15, 0x16, 0x17, 0x18, 0x59, 0x5a, 0x21, 0x22, 0x57, 0x58, 0x60,
		0x72, 0x73, 0x79, 0x8f, 0x90, 0x7a, 0x96, 0x97:
		return s.executeVisual(in)
	default:
		if isLegacyBoard(s.progress.product) {
			return s.executeLegacy(in)
		}
		return fmt.Errorf("unsupported GAME_SYS opcode %#02x", in.op)
	}
	return nil
}

func (s *Session) presentLine(in instruction) error {
	if len(in.args) != 12 && len(in.args) != 8 {
		return fmt.Errorf("invalid dialogue record")
	}
	index := word(in.args, 4)
	body, err := s.scriptString(index)
	if err != nil {
		return err
	}
	speaker, err := s.labelString(word(in.args, 0))
	if err != nil {
		return err
	}
	if index < 0 {
		return nil
	}
	if s.env.enabled(0x350) || s.skip || s.repeating {
		s.finishVoice()
	}
	s.lastVoice = format.GameSysString(in.strings)
	if !s.skip {
		s.playVoice(s.lastVoice)
	}
	s.lineRead = s.flags[index] != 0
	if !s.lineRead {
		s.flags[index], s.flagsDirty = 1, true
	}
	s.text = core.TextState{Speaker: speaker, Text: body, Awaiting: 1}
	s.rows = splitMessage(body)
	s.history = append(s.history, historyLine{speaker: speaker, voice: s.lastVoice})
	s.buttonHover, s.buttonPress, s.dragged = "", "", false
	s.startReveal()
	s.lastMessage = index
	s.backlog = append(s.backlog, core.TextUnit{ID: fmt.Sprint(index), File: s.scriptName, Text: body})
	s.step = core.StepAwaitInput
	return nil
}
