package gamesys

import "kizuna/enginego/brand/kaguya/format"

// These builds address three standing portraits (center, left, right)
// separately from the clear-all command and the event picture.
func threeActorSlots(product string) bool {
	if isLegacyBoard(product) {
		return true
	}
	switch product {
	case "KA-065", "KA-0071", "KA-0073", "KA-0075":
		return true
	}
	return false
}

func earlyActorSlots(product string) bool {
	return isLegacyBoard(product) || product == "KA-065" || product != "" && product <= "KA-0111"
}

func (s *Session) registerActorCenter(in instruction) {
	if s.centers == nil {
		s.centers = make(map[string][2]int)
	}
	s.centers[format.GameSysString(in.strings)] = [2]int{int(word(in.args, 0)), int(word(in.args, 4))}
}

// 从标题直接读档、查看缩略图或进入回想时，可能从未运行过 logo 和 init。
// 只读取脚本开头的布局声明，遇到控制流即停，不能执行剧情或改动当前 PC。
func (s *Session) loadActorLayout() {
	if !earlyActorSlots(s.progress.product) {
		return
	}
	layout := Session{archives: s.archives}
	if layout.loadScript("init.scr") == nil {
		var pos, priority uint16
		for pc := scriptHeader; pc < len(layout.code); {
			in, next, err := decodeInstruction(layout.code, pc, s.progress.product)
			if err != nil {
				break
			}
			pc = next
			if in.op == 0x17 || in.op == 0x86 || in.op == 0x87 {
				continue
			}
			if (in.op != 0x72 && in.op != 0x73) || layout.executeVisual(in) != nil {
				break
			}
			slot := (in.flags & 0xff) - 7
			if in.op == 0x72 {
				pos |= 1 << slot
			} else {
				priority |= 1 << slot
			}
			if pos == 0x1f && priority == 0x1f {
				defaults := layout.visual.layers
				s.actorDefaults = &defaults
				break
			}
		}
	}
	if layout.loadScript("center.scr") == nil {
		for pc := scriptHeader; pc < len(layout.code); {
			in, next, err := decodeInstruction(layout.code, pc, s.progress.product)
			if err != nil || in.op != 0x91 || len(in.args) != 8 {
				break
			}
			s.registerActorCenter(in)
			pc = next
		}
	}
}
