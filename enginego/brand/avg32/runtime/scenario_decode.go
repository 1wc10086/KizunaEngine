// 剧本解释器的指令分派与文本/变量/系统类指令
// (对应 Rust crates/avg32/src/scenario.rs 的 decode 及辅助函数)。

package runtime

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/avg32/effect"
	"kizuna/enginego/brand/avg32/nls"
)

// Decode 执行当前指令;返回 true 表示本帧结束。
func (s *Scenario) Decode(sys *System) bool {
	switch s.cmd {
	case 0x01:
		return s.clickWait(sys, true)
	case 0x02:
		if v := s.byte(); v >= 1 && v <= 3 {
			sys.MesSet([]byte{0x0d})
		}
		s.cmd = 0
		return false
	case 0x03:
		return s.clickWait(sys, false)
	case 0x04:
		return s.textWindow(sys)
	case 0x05:
		switch value := s.value(sys); value {
		case 1:
			sys.Mes.DoubleText = false
		case 2:
			sys.Mes.DoubleText = true
		default:
			sys.Warn("font size " + strconv.Itoa(int(value)))
		}
		s.cmd = 0
		return false
	case 0x06, 0x1a, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x65:
		s.cmd = 0
		return true
	case 0x08:
		if v := s.byte(); v == 0x10 || v == 0x11 {
			s.value(sys)
		}
		s.cmd = 0
		return true
	case 0x0b:
		return s.graphicsLoad(sys)
	case 0x0c:
		return s.animationCommand(sys)
	case 0x0e:
		return s.soundCommand(sys)
	case 0x10:
		return s.valueText(sys)
	case 0x13:
		return s.fade(sys)
	case 0x15:
		condition := s.conditions(sys)
		target := s.int()
		if condition == 0 {
			s.jump(target)
		}
		s.cmd = 0
		return false
	case 0x16:
		subcommand := s.byte()
		target := s.value(sys)
		if subcommand != 1 {
			sys.Flags.PushStack(s.Seen, s.Pos)
		}
		if !s.ChangeSeen(sys, target) {
			sys.Running = false
		}
		s.savePoint(sys)
		s.cmd = 0
		return false
	case 0x17:
		return s.shakeCommand(sys)
	case 0x18:
		if s.byte() == 1 {
			sys.ChangeFontColor(s.value(sys))
		}
		s.cmd = 0
		return false
	case 0x19:
		return s.wait(sys)
	case 0x1b:
		target := s.int()
		sys.Flags.PushStack(s.Seen, s.Pos)
		s.jump(target)
		s.cmd = 0
		return false
	case 0x1c:
		target := s.int()
		s.jump(target)
		s.cmd = 0
		return false
	case 0x1d, 0x1e:
		count := int32(s.byte())
		index := s.value(sys)
		selector := sys.Flags.Value(index)
		target := int32(0)
		found := false
		for item := int32(1); item <= count; item++ {
			offset := s.int()
			if item == selector {
				target = offset
				found = true
			}
		}
		if found {
			if s.cmd == 0x1d {
				sys.Flags.PushStack(s.Seen, s.Pos)
			}
			s.jump(target)
		}
		s.cmd = 0
		return false
	case 0x20:
		s.returnCommand(sys)
		return false
	case 0x2c, 0x2d, 0x2e, 0x2f, 0x30, 0x31:
		s.legacy(sys)
		s.cmd = 0
		return true
	case 0x37, 0x39, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f, 0x40, 0x41, 0x42, 0x43,
		0x49, 0x4a, 0x4b, 0x4c, 0x4d, 0x4e, 0x4f, 0x50, 0x51, 0x56, 0x57:
		s.variable(sys)
		s.cmd = 0
		return false
	case 0x58:
		return s.choice(sys)
	case 0x59:
		s.strings(sys)
		s.cmd = 0
		return false
	case 0x5b:
		subcommand := s.byte()
		index := s.value(sys)
		for s.peek() != 0 {
			value := s.value(sys)
			if subcommand == 1 {
				sys.Flags.SetValue(index, value)
			} else if subcommand == 2 {
				sys.Flags.SetBit(index, value != 0)
			}
			index++
		}
		s.Pos++
		s.cmd = 0
		return false
	case 0x5c:
		subcommand := s.byte()
		from := s.value(sys)
		to := min(s.value(sys), 1999)
		value := s.value(sys)
		for index := from; index <= to; index++ {
			if subcommand == 1 {
				sys.Flags.SetValue(index, value)
			} else if subcommand == 2 {
				sys.Flags.SetBit(index, value != 0)
			}
		}
		s.cmd = 0
		return false
	case 0x5d:
		subcommand := s.byte()
		source := s.value(sys)
		destination := s.value(sys)
		count := s.value(sys)
		for offset := int32(0); offset < max32(count, 0); offset++ {
			if subcommand == 1 {
				sys.Flags.SetValue(destination+offset, sys.Flags.Value(source+offset))
			} else if subcommand == 2 {
				sys.Flags.SetBit(destination+offset, sys.Flags.Bit(source+offset))
			}
		}
		s.cmd = 0
		return false
	case 0x5e:
		subcommand := s.byte()
		index := s.value(sys)
		var value int32
		switch {
		case subcommand >= 1 && subcommand <= 4:
			value = sys.DateTime(int32(subcommand))
		case subcommand == 0x10:
			value = s.Seen
		}
		sys.Flags.SetValue(index, value)
		s.cmd = 0
		return false
	case 0x5f:
		s.multiAdd(sys)
		s.cmd = 0
		return false
	case 0x60:
		return s.systemCommand(sys)
	case 0x61:
		return s.nameControl(sys)
	case 0x63:
		switch sub := s.byte(); sub {
		case 0x01:
			rect := s.rect(sys)
			buf := s.value(sys)
			sys.Gfx.GetRegion(rect, buf)
		case 0x02:
			x, y := s.value(sys), s.value(sys)
			buf := s.value(sys)
			sys.Gfx.PutRegion(x, y, buf)
		case 0x20:
			s.byte()
			s.value(sys)
		default:
			sys.Warn(fmt.Sprintf("0x63 subcommand %#04x", sub))
		}
		s.cmd = 0
		return false
	case 0x64, 0x67, 0x68, 0x69, 0x6a:
		return s.graphics(sys)
	case 0x66:
		s.byte()
		x, y := s.value(sys), s.value(sys)
		buf := s.value(sys)
		colour := s.colour(sys)
		text, _, _ := s.formattedText(sys)
		sys.DrawBufferString(x, y, buf, colour, text)
		s.cmd = 0
		return true
	case 0x6c:
		return s.areaControl(sys)
	case 0x6d:
		return s.mouseControl(sys)
	case 0x6e:
		return s.cgMode(sys)
	case 0x6f:
		for i := 0; i < 4; i++ {
			s.value(sys)
		}
		s.cmd = 0
		return true
	case 0x70:
		return s.windowConfig(sys)
	case 0x72:
		return s.windowPosition(sys)
	case 0x73:
		return s.systemValues(sys)
	case 0x74:
		switch sub := s.byte(); sub {
		case 0x01:
			index := s.value(sys)
			sys.Flags.SetValue(index, sys.Mouse.PopupFlag())
		case 0x02:
			if s.value(sys) != 0 {
				sys.Mouse.DisablePopup()
			}
		case 0x03:
			item := s.value(sys)
			index := s.value(sys)
			sys.Flags.SetValue(index, boolInt(sys.MenuEnabled(item)))
		case 0x04:
			item := s.value(sys)
			enabled := s.value(sys)
			sys.MenuEnable(item, enabled != 0)
		default:
			sys.Warn(fmt.Sprintf("0x74 subcommand %#04x", sub))
		}
		s.cmd = 0
		return true
	case 0x75:
		subcommand := s.byte()
		data := s.value(sys)
		channel := int(min(max32(int32(subcommand&0x0f), 1)-1, 3))
		switch subcommand >> 4 {
		case 0:
			sys.Flags.SetValue(data, sys.Sound.Volumes[channel])
		case 1:
			sys.Sound.SetVolume(channel, data)
		case 2:
			sys.Sound.SetMute(channel, data != 0)
		default:
			sys.Warn(fmt.Sprintf("0x75 subcommand %#04x", subcommand))
		}
		s.cmd = 0
		return true
	case 0x76:
		switch s.byte() {
		case 0x01:
			sys.SetNovelMode(s.value(sys))
		case 0x02:
			s.value(sys)
		case 0x04, 0x05:
		default:
			sys.Warn(fmt.Sprintf("0x76 subcommand %#04x", s.byte()))
		}
		s.cmd = 0
		return true
	case 0x7f:
		s.value(sys)
		s.cmd = 0
		return true
	case 0xfe, 0xff:
		return s.textPacket(sys)
	default:
		return s.unknown(sys)
	}
}

// returnCommand 是 0x20 的返回族。
func (s *Scenario) returnCommand(sys *System) {
	switch sub := s.byte(); sub {
	case 0x01:
		if item, ok := sys.Flags.PopStack(); ok {
			if item.Seen != s.Seen && !s.ChangeSeen(sys, item.Seen) {
				sys.Running = false
			}
			s.Pos = item.Position
		}
	case 0x02:
		if item, ok := sys.Flags.PopStack(); ok {
			if !s.ChangeSeen(sys, item.Seen) {
				sys.Running = false
			}
			s.Pos = item.Position
			s.savePoint(sys)
		}
	case 0x03:
		sys.Flags.PopStack()
	case 0x06:
		sys.Flags.ClearStack()
	default:
		sys.Warn(fmt.Sprintf("return subcommand %#04x", sub))
	}
	s.cmd = 0
}

func boolInt(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// shakeCommand 是 0x17 画面震动。
func (s *Scenario) shakeCommand(sys *System) bool {
	if s.shakeFlag {
		if sys.ShakeStep() {
			s.cmd = 0
			s.shakeFlag = false
		}
	} else if s.byte() == 1 {
		pattern := s.value(sys)
		sys.ShakeSetup(pattern)
		s.shakeFlag = true
	} else {
		s.cmd = 0
	}
	return true
}

// clickWait 等待点击(0x01 同时结束消息行)。
func (s *Scenario) clickWait(sys *System, lineFeed bool) bool {
	now := sys.Now()
	proceed := false
	if sys.CheckSkip() {
		proceed = true
	} else {
		sys.MesDrawIcon(0)
		sys.Mouse.TextIconStart()
		proceed = sys.Mouse.Button(now)
	}
	if proceed {
		s.cmd = 0
		sys.MesHideIcon()
		sys.Mouse.TextIconEnd()
		if lineFeed {
			s.mesFlag = sys.MesLineFeed()
		}
		s.savePoint(sys)
		if lineFeed {
			sys.PlaySE(3)
		}
	}
	return true
}

// textWindow 是 0x04 文本窗指令。
func (s *Scenario) textWindow(sys *System) bool {
	subcommand := s.peek()
	switch subcommand {
	case 0x01, 0x02:
		sys.MesClear()
		sys.MesHide()
		s.Pos++
		s.cmd = 0
	case 0x03, 0x05:
		sys.MesClear()
		s.Pos++
		s.cmd = 0
	case 0x04:
		now := sys.Now()
		proceed := false
		if sys.CheckSkip() {
			proceed = true
		} else {
			sys.Mouse.TextIconStart()
			sys.MesDrawIcon(1)
			proceed = sys.Mouse.Button(now)
		}
		if proceed {
			s.cmd = 0
			s.Pos++
			sys.Mouse.TextIconEnd()
			sys.MesClear()
			s.savePoint(sys)
			sys.PlaySE(3)
		}
	default:
		sys.Warn(fmt.Sprintf("text window subcommand %#04x", subcommand))
		s.Pos++
		s.cmd = 0
	}
	return true
}

// startEffect 启动一个过渡。
func (s *Scenario) startEffect(sys *System, e effect.Effect) {
	s.Effect = e
	s.Effect.CurCount = 0
	s.Effect.PrevTime = sys.Now()
	if !s.Effect.Active() {
		// 命令号为 0 的 #SEL 预设只是装载,没有可演的东西。
		s.Effect.Cmd = 0
	}
}

// valueText 是 0x10 数字/字符串插入消息。
func (s *Scenario) valueText(sys *System) bool {
	var text []byte
	switch s.byte() {
	case 0x01:
		index := s.value(sys)
		text = hanToZen([]byte(strconv.Itoa(int(sys.Flags.Value(index)))))
	case 0x02:
		index := s.value(sys)
		width := clamp32(s.value(sys), 0, 32)
		text = hanToZen([]byte(fmt.Sprintf("%0*d", width, sys.Flags.Value(index))))
	case 0x03:
		index := s.value(sys)
		text = append([]byte(nil), sys.Flags.String(index)...)
	default:
		sys.Warn(fmt.Sprintf("0x10 subcommand %#04x", s.byte()))
	}
	packet := append([]byte{0xff}, text...)
	sys.MesSet(packet)
	s.mesWaitBase = sys.Now()
	s.mesFlag = 1
	s.cmd = 0
	return true
}

// legacy 是 0x2c-0x31 家族(只有 0x2e 有已知含义:重定向场景菜单可用位)。
func (s *Scenario) legacy(sys *System) {
	subcommand := s.byte()
	switch {
	case (s.cmd == 0x2c && subcommand == 1) || (s.cmd == 0x2d && (subcommand == 1 || subcommand == 2)) || (s.cmd == 0x31 && subcommand == 1):
		s.value(sys)
	case s.cmd == 0x2d && (subcommand == 3 || subcommand == 4):
		s.value(sys)
		s.value(sys)
	case s.cmd == 0x2e && subcommand == 1:
		value := s.value(sys)
		s.menu.bitCount = byte(clamp32(value-1, 0, 7))
		s.menu.bit = 1 << s.menu.bitCount
	case s.cmd == 0x2e && subcommand == 2:
		s.value(sys)
		value := s.value(sys)
		s.menu.subBitCount = byte(clamp32(value-1, 0, 7))
		s.menu.subBit = 1 << s.menu.subBitCount
	case s.cmd == 0x2f && subcommand == 1:
		for i := 0; i < 3; i++ {
			s.value(sys)
		}
	case (s.cmd == 0x30 && subcommand == 1) || (s.cmd == 0x31 && subcommand == 2):
	default:
		sys.Warn(fmt.Sprintf("%#04x subcommand %#04x", s.cmd, subcommand))
	}
}

// variable 是变量/位运算。
func (s *Scenario) variable(sys *System) {
	index := s.value(sys)
	if s.cmd == 0x56 {
		bit := sys.Random(0, 1) != 0
		sys.Flags.SetBit(index, bit)
		return
	}
	data := s.value(sys)
	f := sys.Flags
	current := f.Value(index)
	other := f.Value(data)
	var result int32
	switch s.cmd {
	case 0x37:
		f.SetBit(index, data != 0)
		return
	case 0x39:
		f.SetBit(index, f.Bit(data))
		return
	case 0x3b:
		result = data
	case 0x3c:
		result = current + data
	case 0x3d:
		result = current - data
	case 0x3e:
		result = current * data
	case 0x3f:
		if data != 0 {
			result = current / data
		} else {
			result = current
		}
	case 0x40:
		if data != 0 {
			result = current % data
		} else {
			result = current
		}
	case 0x41:
		result = current & data
	case 0x42:
		result = current | data
	case 0x43:
		result = current ^ data
	case 0x49:
		result = other
	case 0x4a:
		result = current + other
	case 0x4b:
		result = current - other
	case 0x4c:
		result = current * other
	case 0x4d:
		if other != 0 {
			result = current / other
		} else {
			result = current
		}
	case 0x4e:
		if other != 0 {
			result = current % other
		} else {
			result = current
		}
	case 0x4f:
		result = current & other
	case 0x50:
		result = current | other
	case 0x51:
		result = current ^ other
	case 0x57:
		high := s.value(sys)
		f.SetValue(index, sys.Random(data, high))
		return
	default:
		return
	}
	f.SetValue(index, result)
}

// choice 是 0x58 选择肢(也是读档菜单)。
func (s *Scenario) choice(sys *System) bool {
	if s.selectFlag != 0 {
		switch s.selectFlag {
		case 0x01, 0x02:
			chosen := sys.Select()
			if chosen != -1 {
				sys.Flags.SetValue(s.selectIndex, chosen)
				s.cmd = 0
				sys.MesClear()
				if s.selectFlag == 0x01 {
					sys.SelectSubWindowClose()
				}
				s.selectFlag = 0
				sys.Mouse.TextIconEnd()
			}
		case 0x04:
			if sys.Menu == nil {
				slot := int32(0)
				if sys.MenuResult != nil {
					slot = *sys.MenuResult
				}
				sys.Flags.SetValue(s.selectIndex, slot)
				s.selectFlag = 0
				s.cmd = 0
			}
		default:
			s.selectFlag = 0
			s.cmd = 0
		}
		return true
	}
	s.selectFlag = s.byte()
	switch s.selectFlag {
	case 0x01, 0x02:
		s.Pos -= 2
		s.savePoint(sys)
		s.Pos += 2
		s.selectIndex = s.value(sys)
		sys.SelectClear()
		if s.byte() == 0x22 {
			if s.peek() == 0 {
				s.Pos++
			}
			for {
				text, visible, attribute := s.formattedText(sys)
				if visible {
					switch attribute & 0xff {
					case 0x20:
						sys.SelectAddItem(text, 1, attribute>>8)
					case 0x21:
						sys.SelectAddItem(text, -1, 0)
					case 0x22:
						sys.SelectAddItem(text, 0, attribute>>8)
					default:
						sys.SelectAddItem(text, 1, 0)
					}
				} else {
					sys.SelectAddItem(text, -1, 0)
				}
				if s.peek() == 0x23 || int(s.Pos) >= len(s.code()) {
					break
				}
			}
			s.Pos++
		}
		sys.MesClear()
		if s.selectFlag == 0x01 {
			sys.SelectSubWindowSetup()
		}
		sys.Mouse.TextIconStart()
	case 0x04:
		s.selectIndex = s.value(sys)
		sys.OpenLoadPicker()
	default:
		sys.Warn(fmt.Sprintf("0x58 subcommand %#04x", s.selectFlag))
		s.selectFlag = 0
		s.cmd = 0
	}
	return true
}

// strings 是 0x59 字符串变量。
func (s *Scenario) strings(sys *System) {
	subcommand := s.byte()
	index := s.value(sys)
	switch subcommand {
	case 0x01:
		text := s.text(sys)
		sys.Flags.SetString(index, text)
	case 0x02:
		source := s.value(sys)
		sys.Flags.SetValue(index, int32(len(sys.Flags.String(source))))
	case 0x03:
		left := s.value(sys)
		right := s.value(sys)
		sys.Flags.SetValue(index, strcmpBytes(sys.Flags.String(left), sys.Flags.String(right)))
	case 0x04:
		source := s.value(sys)
		joined := append([]byte(nil), sys.Flags.String(index)...)
		joined = append(joined, sys.Flags.String(source)...)
		sys.Flags.SetString(index, joined)
	case 0x05:
		source := s.value(sys)
		text := append([]byte(nil), sys.Flags.String(source)...)
		sys.Flags.SetString(index, text)
	case 0x06:
		destination := s.value(sys)
		radix := s.value(sys)
		value := sys.Flags.Value(index)
		var text string
		if radix == 10 {
			text = strconv.Itoa(int(value))
		} else if radix == 16 {
			// Rust 的 format!("{value:X}") 对负数按 u32 补码输出(FFFFFFFF),
			// Go 的 FormatInt 会带负号,必须转成 uint32 再格式化。
			text = strings.ToUpper(strconv.FormatUint(uint64(uint32(value)), 16))
		}
		if text != "" {
			sys.Flags.SetString(destination, []byte(text))
		}
	case 0x07:
		text := hanToZen(sys.Flags.String(index))
		sys.Flags.SetString(index, text)
	case 0x08:
		destination := s.value(sys)
		text := nls.Decode(sys.Flags.String(index))
		digits := make([]byte, 0, 12)
		for position, c := range []rune(strings.TrimLeft(text, " \t\r\n")) {
			if c >= '0' && c <= '9' || (position == 0 && (c == '-' || c == '+')) {
				digits = append(digits, string(c)...)
			} else {
				break
			}
		}
		parsed, err := strconv.Atoi(string(digits))
		if err != nil {
			parsed = 0
		}
		sys.Flags.SetValue(destination, int32(parsed))
	default:
		sys.Warn(fmt.Sprintf("0x59 subcommand %#04x", subcommand))
	}
}

// multiAdd 是 0x5f 求和/百分比/索引拷贝。
func (s *Scenario) multiAdd(sys *System) {
	switch s.byte() {
	case 0x01:
		destination := s.value(sys)
		var total int32
		for {
			code := s.byte()
			switch code {
			case 0x01:
				total += sys.Flags.Value(s.value(sys))
			case 0x02:
				from := s.value(sys)
				to := s.value(sys)
				for index := from; index <= to; index++ {
					total += sys.Flags.Value(index)
				}
			case 0x11:
				if sys.Flags.Bit(s.value(sys)) {
					total++
				}
			case 0x12:
				from := s.value(sys)
				to := s.value(sys)
				for index := from; index <= to; index++ {
					if sys.Flags.Bit(index) {
						total++
					}
				}
			}
			if code == 0 || s.peek() == 0 {
				if code != 0 {
					s.Pos++
				}
				break
			}
		}
		sys.Flags.SetValue(destination, total)
	case 0x10:
		destination := s.value(sys)
		numerator := s.value(sys)
		denominator := s.value(sys)
		var percentage int32
		if denominator != 0 {
			percentage = saturatingMul(numerator, 100) / denominator
		}
		sys.Flags.SetValue(destination, clamp32(percentage, 0, 100))
	case 0x20:
		count := int32(s.byte())
		destination := s.value(sys)
		source := s.value(sys)
		for i := int32(0); i < count; i++ {
			offset := s.value(sys)
			sys.Flags.SetValue(destination, sys.Flags.Value(source+offset))
			destination++
		}
	default:
		sys.Warn(fmt.Sprintf("0x5f subcommand %#04x", s.byte()))
	}
}

// saturatingMul 对应 Rust 的 saturating_mul(int32)。
func saturatingMul(a, b int32) int32 {
	product := int64(a) * int64(b)
	if product > 1<<31-1 {
		return 1<<31 - 1
	}
	if product < -1<<31 {
		return -1 << 31
	}
	return int32(product)
}

// textPacket 是 0xfe/0xff 消息文本(连续包合并成一条消息)。
func (s *Scenario) textPacket(sys *System) bool {
	s.Pos--
	s.savePoint(sys)
	s.Pos++
	extended := sys.Version >= 1714
	for {
		fileOffset := uint32(s.codeOffset + int(max(s.Pos, 0)))
		if sys.VoicePatch != nil {
			if voice, ok := sys.VoicePatch.VoiceAt(s.Seen, fileOffset); ok {
				sys.KoePlay(voice)
			}
		}
		if extended {
			s.int()
		}
		packet := []byte{s.cmd}
		packet = append(packet, s.text(sys)...)
		sys.MesSet(packet)
		next := s.peek()
		if next != 0xfe && next != 0xff {
			break
		}
		s.cmd = next
		s.Pos++
	}
	s.mesFlag = 1
	s.mesWaitBase = sys.Now()
	s.cmd = 0
	return true
}

// unknown 处理 0x00(场景菜单显示或游戏结束)与未知操作码。
func (s *Scenario) unknown(sys *System) bool {
	if s.cmd == 0 {
		hasMenu := s.header != nil && len(s.header.Menus) > 0
		if hasMenu && s.Pos-1 == s.menu.start {
			s.Pos--
			s.scenarioMenu(sys)
			return true
		}
		if int(s.Pos) >= len(s.code())-1 {
			sys.Running = false
		} else {
			sys.Warn(fmt.Sprintf("SEEN%03d: %#x: stray 0x00", s.Seen, s.Pos-1))
		}
	} else {
		sys.Warn(fmt.Sprintf("SEEN%03d: %#x: unknown opcode %#04x", s.Seen, s.Pos-1, s.cmd))
	}
	s.cmd = 0
	return true
}

// scenarioMenu 是带场景菜单的作品的两级菜单。
func (s *Scenario) scenarioMenu(sys *System) {
	header := s.header
	if header == nil {
		return
	}
	if s.selectFlag != 0 {
		chosen := int32(0)
		if s.menu.cur != -1 && int(s.menu.cur) < len(header.Menus) &&
			len(header.Menus[s.menu.cur].Submenus) == 1 {
			chosen = 1
		} else {
			chosen = sys.Select()
		}
		if chosen == -1 {
			return
		}
		sys.MesClear()
		s.selectFlag = 0
		if s.menu.cur == -1 {
			s.menu.cur = chosen - 1
			return
		}
		menu := int(s.menu.cur)
		sub := int(max32(chosen-1, 0))
		s.menu.curSub = int32(sub)
		if menu >= len(header.Menus) || sub >= len(header.Menus[menu].Submenus) {
			s.menu.cur = -1
			return
		}
		submenu := header.Menus[menu].Submenus[sub]
		repeat := int(s.menu.subCount[min(menu, 7)][min(sub, 7)])
		if repeat+1 < len(submenu.Starts) {
			s.menu.subCount[min(menu, 7)][min(sub, 7)]++
		}
		if repeat >= len(submenu.Starts) {
			repeat = max(len(submenu.Starts)-1, 0)
		}
		if repeat < len(submenu.Starts) {
			s.Pos = submenu.Starts[repeat]
		} else {
			s.Pos = 0
		}
		s.menu.start = s.Pos + s.intAt(s.Pos-4) - 1
		flag := byte(0)
		if repeat < len(submenu.Flags) {
			flag = submenu.Flags[repeat]
		}
		if flag != 0 {
			if flag&0x80 != 0 {
				s.menu.bitCount = byte(min(int(s.menu.bitCount)+1, 7))
				s.menu.bit = 1 << s.menu.bitCount
			} else {
				s.menu.subBitCount = byte(min(int(flag), 7))
				s.menu.subBit = 1 << s.menu.subBitCount
			}
		}
		s.menu.cur = -1
		s.jumpBase = s.Pos
		return
	}
	sys.MesClear()
	sys.SelectClear()
	s.selectFlag = 2
	if s.menu.cur == -1 {
		if len(header.Menus) == 1 {
			s.menu.cur = 0
			s.selectFlag = 0
		} else {
			for _, menu := range header.Menus {
				text := []byte(nil)
				if menu.String < len(header.MenuStrings) {
					text = header.MenuStrings[menu.String]
				}
				enable := int32(-1)
				if menu.ID&s.menu.bit != 0 {
					enable = 1
				}
				sys.SelectAddItem(text, enable, 0)
			}
		}
	} else if int(s.menu.cur) < len(header.Menus) {
		menu := header.Menus[s.menu.cur]
		if len(menu.Submenus) >= 2 {
			for _, submenu := range menu.Submenus {
				text := []byte(nil)
				if submenu.String < len(header.MenuStrings) {
					text = header.MenuStrings[submenu.String]
				}
				enable := int32(-1)
				if submenu.ID&s.menu.subBit != 0 {
					enable = 1
				}
				sys.SelectAddItem(text, enable, 0)
			}
		}
	}
}
