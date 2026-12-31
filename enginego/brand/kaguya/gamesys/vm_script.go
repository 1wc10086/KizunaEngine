package gamesys

import (
	"fmt"
	"strings"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/core"
)

// SCR PCs in label.tbl, jumps and GosubFMT all exclude the 12-byte header.
// Only the running interpreter indexes a full file, including the header.
const scriptHeader = 12

type scriptCall struct {
	script string
	offset int32
}

type scriptRuntime struct {
	labels       []scriptCall
	calls        []scriptCall
	chapterTitle string
	routeMap     routeMap

	// A single scene can enter sub.scr many times. Keep just the caller
	// and the common routines hot, so a return never decodes the scene again.
	scriptCache map[string][]byte
	cacheBytes  int
}

func (s *Session) resetScript() {
	s.calls = nil
	s.chapterTitle = ""
	s.scriptName, s.code = "", nil
	s.routeMap.confirming = false
	s.routeMap.train = nil
	s.routeMap.ending = nil
	s.trainHUD = false
}

func (s *Session) startScenario() (core.Step, error) {
	s.resetScript()
	clear(s.variables)
	// init.scr assigns the per-game variable IDs, actor positions and
	// priorities before jumping to the first prologue. Starting at 01_op
	// bypasses this setup, including the initial calendar and play mode.
	if err := s.loadScript("init.scr"); err != nil {
		return s.fail(err)
	}
	s.stopBGM()
	s.choosingRoute, s.showWindow = false, true
	s.step, s.dirty = core.StepContinue, true
	return s.Run(4096)
}

// The operands of GOSUB and file jumps identify a row of label.tbl, not a
// byte address. Generated #endif rows count too, so the same subroutine has
// different IDs across games. Table strings are plain CP932, unlike SCR.
func parseScriptLabels(data []byte) ([]scriptCall, error) {
	var labels []scriptCall
	decoder := japanese.ShiftJIS.NewDecoder()
	field := func() ([]byte, bool) {
		if len(data) < 4 {
			return nil, false
		}
		n := int(word(data, 0))
		data = data[4:]
		if n < 0 || n > len(data) || n > 4096 {
			return nil, false
		}
		v := data[:n]
		data = data[n:]
		return v, true
	}
	for len(data) > 0 {
		file, ok := field()
		if !ok || len(file) == 0 || len(labels) >= 1<<18 {
			return nil, fmt.Errorf("invalid GAME_SYS label file at row %d", len(labels))
		}
		if _, ok := field(); !ok || len(data) < 4 || word(data, 0) < 0 {
			return nil, fmt.Errorf("invalid GAME_SYS label at row %d", len(labels))
		}
		name, err := decoder.String(string(file))
		if err != nil {
			return nil, fmt.Errorf("invalid GAME_SYS label filename: %w", err)
		}
		name = strings.ToLower(name)
		name = strings.TrimSuffix(name, ".sct") + ".scr"
		labels = append(labels, scriptCall{script: name, offset: word(data, 0)})
		data = data[4:]
	}
	return labels, nil
}

func (s *Session) transfer(in instruction, name string) error {
	if len(in.args) != 4 {
		return fmt.Errorf("invalid GAME_SYS label reference")
	}
	idx := word(in.args, 0)
	if idx < 0 || int(idx) >= len(s.labels) {
		return fmt.Errorf("invalid GAME_SYS label index %d", idx)
	}
	target := s.labels[idx]
	if name != "" && !strings.EqualFold(name+".scr", target.script) {
		return fmt.Errorf("GAME_SYS label %d refers to %q, expected %q", idx, target.script, name)
	}
	// 一部分角色事件只跳回 CALL_MAP，夜间仍需经过 sel 的公共结算。
	// 序章和 ev31 已调起的凛登场事件均不属于当晚的地图选择。
	if s.progress.product == "old-train" && !s.menu.replaying && in.op == 0x5e &&
		target.script == "prog.scr" && target.offset == 0 && s.variables[19] == 23 &&
		strings.HasPrefix(s.scriptName, "ev0") && s.scriptName != "ev00_01_op.scr" &&
		s.scriptName != "ev09_rin_02.scr" {
		return s.loadScript("sel.scr")
	}
	// 列车事件有些用 JUMP，有些用 CALL 进入同一原生场景。
	// 失败续点就在该指令之后，两种入口都必须保留事件的 PC。
	_, trainEventCaller := trainEvents[s.scriptName]
	saveCaller := in.op == 0x70 || s.progress.product == "old-train" && trainEventCaller &&
		target.script == "prog.scr" && target.offset == 0x30
	if saveCaller && len(s.calls) >= 256 {
		return fmt.Errorf("GAME_SYS call stack overflow")
	}
	caller := scriptCall{s.scriptName, int32(s.pc - scriptHeader)}
	if err := s.loadScript(target.script); err != nil {
		return err
	}
	if err := s.jump(target.offset); err != nil {
		return err
	}
	if saveCaller {
		s.calls = append(s.calls, caller)
	}
	return nil
}

func (s *Session) returnScript() error {
	if len(s.calls) == 0 {
		// 列车地图启动的短事件以 RETURN 结束，调用者是原生地图，
		// 与剧本显式调用的子程序共享同一条返回指令。
		if s.progress.product == "old-train" && !s.menu.replaying && strings.HasPrefix(s.scriptName, "ev0") {
			return s.loadScript(s.trainMapAfterEvent())
		}
		return s.finishChapter()
	}
	last := len(s.calls) - 1
	caller := s.calls[last]
	if err := s.loadScript(caller.script); err != nil {
		return err
	}
	s.calls = s.calls[:last]
	return s.jump(caller.offset)
}

func (s *Session) scriptValue(bank uint16, index int32) (int32, error) {
	if index < 0 || int(index) >= len(s.progress.global) {
		return 0, fmt.Errorf("invalid GAME_SYS variable index %d", index)
	}
	switch bank {
	case 1:
		return s.variables[index], nil
	case 4:
		return s.progress.global[index], nil
	default:
		return 0, fmt.Errorf("invalid GAME_SYS variable bank %d", bank)
	}
}

func (s *Session) assign(in instruction) error {
	if len(in.args) != 8 {
		return fmt.Errorf("invalid GAME_SYS assignment")
	}
	// Assignment packs the destination into the high WORD. Comparisons
	// instead carry an unpacked index; conflating these loses *_seq writes.
	index := int32(uint32(word(in.args, 0)) >> 16)
	current, err := s.scriptValue(in.flags, index)
	if err != nil {
		return err
	}
	value := word(in.args, 4)
	if in.op == 1 {
		value += current
	}
	if in.flags == 1 {
		s.variables[index] = value
	} else if current != value && !s.menu.replaying {
		s.progress.global[index], s.progress.globalDirty = value, true
	}
	return nil
}

func (s *Session) branch(in instruction) error {
	if len(in.args) != 12 {
		return fmt.Errorf("invalid GAME_SYS condition")
	}
	bank := in.flags
	if bank == 3 && isLegacyBoard(s.progress.product) {
		bank = 1
	}
	left, err := s.scriptValue(bank, word(in.args, 0))
	if err != nil {
		return err
	}
	right := word(in.args, 4)
	if in.flags == 3 {
		right, err = s.scriptValue(1, right)
		if err != nil {
			return err
		}
	}
	// 03 enters a replay on equality. 04 skips the body of an if when
	// unequal, notably the opening-skip prompt and the replay return.
	if in.op == 3 && left == right || in.op == 4 && left != right || in.op == 5 && left >= right || in.op == 6 && left < right ||
		in.op == 7 && left > right || in.op == 8 && left <= right {
		return s.jump(word(in.args, 8))
	}
	return nil
}
