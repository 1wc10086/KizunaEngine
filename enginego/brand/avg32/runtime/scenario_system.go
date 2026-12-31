// 剧本解释器的系统指令:存读档、标题、菜单与改名
// (对应 Rust crates/avg32/src/scenario.rs 的 system_command/name_control)。

package runtime

import (
	"fmt"

	"kizuna/enginego/brand/avg32/flags"
	"kizuna/enginego/brand/avg32/nls"
)

// systemCommand 是 0x60:存档、读档、标题、退出。
func (s *Scenario) systemCommand(sys *System) bool {
	if s.Loading {
		if sys.LoadingProc() {
			s.cmd = 0
			s.Loading = false
		}
		return true
	}
	switch subcommand := s.byte(); subcommand {
	case 0x02:
		slot := s.value(sys)
		if seen, position, ok := sys.Load(slot - 1); ok {
			sys.Reset()
			s.Reset(sys, seen, position)
			s.cmd = 0x60
			s.Loading = true
			return true
		}
	case 0x03:
		slot := s.value(sys)
		// 脚本主动存档后要从这条指令后面继续,所以保存的是当前调用栈,
		// 而不是上一个存档点的快照。
		saved := append([]flags.StackPair(nil), sys.Flags.SavedStack()...)
		sys.Flags.SaveStack()
		sys.Save(slot-1, s.Seen, s.Pos)
		sys.Flags.RestoreSavedStack(saved)
	case 0x04:
		title, _, _ := s.formattedText(sys)
		sys.SetWindowTitle(title)
	case 0x05:
		sys.OpenContextMenu()
	case 0x20:
		sys.Running = false
	case 0x30, 0x35:
		slot := s.value(sys)
		index := s.value(sys)
		var title []byte
		if slot-1 >= 0 && int(slot-1) < len(sys.Slots) {
			summary := sys.Slots[slot-1]
			if summary.Valid {
				if subcommand == 0x30 {
					title = []byte(fmt.Sprintf("%02d/%02d(%02d:%02d) ",
						summary.Month, summary.Day, summary.Hour, summary.Minute))
					title = append(title, summary.Title...)
				} else {
					title = summary.Title
				}
			} else {
				title = nls.Encode(sys.Ini().SaveNoTitle)
			}
		}
		sys.Flags.SetString(index, title)
	case 0x31, 0x36, 0x37:
		slot := s.value(sys)
		index := s.value(sys)
		var value int32
		if slot-1 >= 0 && int(slot-1) < len(sys.Slots) {
			summary := sys.Slots[slot-1]
			switch subcommand {
			case 0x31:
				value = boolInt(summary.Valid)
			case 0x36:
				value = summary.Month*100 + summary.Day
			default:
				value = summary.Hour*100 + summary.Minute
			}
		}
		sys.Flags.SetValue(index, value)
	default:
		sys.Warn(fmt.Sprintf("0x60 subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}

// nameControl 是 0x61 角色名与改名输入。
func (s *Scenario) nameControl(sys *System) bool {
	if s.nameWait {
		if sys.NameInput == nil || sys.NameInput.InlineBox != nil {
			s.nameWait = false
			s.cmd = 0
		}
		return true
	}
	switch subcommand := s.byte(); subcommand {
	case 0x01:
		rect := s.rect(sys)
		foreground := s.colour(sys)
		background := s.colour(sys)
		sys.NameInput = &NameInput{
			InlineBox: &InlineBox{
				Rect:       [4]int32{rect.X1, rect.Y1, rect.X2, rect.Y2},
				Foreground: foreground,
				Background: background,
			},
		}
	case 0x02:
		index := s.value(sys)
		var text []byte
		if sys.NameInput != nil {
			text = nls.Encode(sys.NameInput.Values[0])
		}
		sys.Flags.SetString(index, text)
	case 0x03:
		index := s.value(sys)
		initial := nls.Decode(sys.Flags.String(index))
		if sys.NameInput != nil {
			sys.NameInput.Values[0] = initial
			if sys.NameInput.InlineBox != nil {
				target := index
				sys.NameInput.InlineBox.Target = &target
			}
		}
	case 0x04:
		sys.NameInput = nil
	case 0x10, 0x12:
		name := s.value(sys)
		index := s.value(sys)
		value := append([]byte(nil), sys.Name(name)...)
		sys.Flags.SetString(index, value)
	case 0x11:
		name := s.value(sys)
		index := s.value(sys)
		value := append([]byte(nil), sys.Flags.String(index)...)
		sys.SetName(name, value)
	case 0x20:
		index := s.value(sys) + 1
		sys.OpenNameInput([2][]byte{nls.Encode("名前"), nil}, [2]int32{index, 0})
		s.nameWait = true
		return true
	case 0x21:
		s.value(sys)
		s.text(sys)
		for i := 0; i < 9; i++ {
			s.value(sys)
		}
	case 0x24:
		count := s.byte()
		var titles [2][]byte
		var indices [2]int32
		for item := 0; item < int(count); item++ {
			index := s.value(sys)
			title, _, _ := s.formattedText(sys)
			if item < 2 {
				titles[item] = title
				indices[item] = index
			}
		}
		sys.OpenNameInput(titles, indices)
		s.nameWait = true
		return true
	case 0x30, 0x31:
	default:
		sys.Warn(fmt.Sprintf("0x61 subcommand %#04x", subcommand))
	}
	s.cmd = 0
	return true
}
