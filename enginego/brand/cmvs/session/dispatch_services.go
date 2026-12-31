// 服务类命令：数学/字符串/随机/计时/历史/设置/标志/popup/存档标题信息/CVNS 配置与对话框。
// （对应 Rust 的 Math/Strings/Random/Timers/History/Settings/Flags/Popup/SaveTitle/SaveInfo 能力组。）
package session

import (
	"fmt"
	"math"
	"time"

	"kizuna/enginego/brand/cmvs/vm"
	"kizuna/enginego/core/textcodec"
)

// cmdServices 分派服务组；返回 handled=false 表示不是服务组命令。
func (s *Session) cmdServices(c *callCtx) (bool, bool, error) {
	cmd := c.cmd
	switch {
	// 数学
	case cmd >= 0xd0 && cmd <= 0xd3:
		stop, err := s.cmdMath(c)
		return stop, true, err
	case cmd == 0x4e7 || cmd == 0x4e8 || cmd == 0x4ec || cmd == 0x4ed:
		stop, err := s.cmdPolar(c)
		return stop, true, err
	case cmd == 0x417 || cmd == 0x42e || cmd == 0x2c0 || cmd == 0x2c1:
		stop, err := s.cmdActivation(c)
		return stop, true, err
	// 字符串
	case cmd == 0xf1 || cmd == 0xf3 || cmd == 0xf8 || cmd == 0xfc || cmd == 0x4fb:
		stop, err := s.cmdStrings(c)
		return stop, true, err
	// 随机
	case cmd == 0xd4:
		stop, err := s.cmdRandom(c)
		return stop, true, err
	// 计时
	case (cmd >= 0x7 && cmd <= 0xf) || cmd == 0x403 || cmd == 0x404 || cmd == 0x407 || cmd == 0x41c || cmd == 0x41f:
		stop, err := s.cmdTimers(c)
		return stop, true, err
	// 历史
	case cmd >= 0x12f && cmd <= 0x136 || cmd == 0x52c || cmd == 0x52d || cmd == 0x536 || cmd == 0x537:
		stop, err := s.cmdHistory(c)
		return stop, true, err
	// 设置
	case cmd == 0x2d5 || (cmd >= 0x2de && cmd <= 0x2e9 && cmd != 0x2e5) || cmd == 0x2f8:
		stop, err := s.cmdSettings(c)
		return stop, true, err
	// 标志
	case cmd == 0x2d0 || cmd == 0x2e5 || cmd == 0x2eb || cmd == 0x340:
		stop, err := s.cmdFlags(c)
		return stop, true, err
	// popup / 确认设置
	case cmd == 0x2cd || cmd == 0x2ce || cmd == 0x2ee || cmd == 0x2d3 || cmd == 0x2d4 || cmd == 0x46b:
		stop, err := s.cmdPopup(c)
		return stop, true, err
	// 存档标题与信息
	case cmd == 0x162 || cmd == 0x2b9 || cmd == 0x2ba:
		stop, err := s.cmdSaveTitleInfo(c)
		return stop, true, err
	// CVNS 配置
	case cmd == 0x5ec || cmd == 0x5ed:
		stop, err := s.cmdCvnsConfig(c)
		return stop, true, err
	// 对话框（文本输入/消息确认/颜色选择）
	case cmd == 0x5b0 || cmd == 0x5b1 || cmd == 0x5b2 || cmd == 0x5b7:
		stop, err := s.cmdDialog(c)
		return stop, true, err
	}
	return false, false, nil
}

// ---------------- 数学（照抄 vm/math.rs） ----------------

func (s *Session) cmdMath(c *callCtx) (bool, error) {
	cmd := c.cmd
	count := 2
	if cmd == 0xd0 {
		count = 1
	} else if cmd == 0xd1 {
		count = 3
	}
	args := make([]int32, count)
	for i := range args {
		v, err := c.argI(i + 1)
		if err != nil {
			return false, err
		}
		args[i] = v
	}
	var value int32
	switch cmd {
	case 0xd0:
		if args[0] == math.MinInt32 {
			// wrapping_abs 的结果在 i32 上是 MIN 本身，脚本按原版的回绕语义比较。
			value = args[0]
		} else if args[0] < 0 {
			value = -args[0]
		} else {
			value = args[0]
		}
	case 0xd1:
		value = args[0]
		if value < args[1] {
			value = args[1]
		}
		if value > args[2] {
			value = args[2]
		}
	case 0xd2:
		if args[0] > args[1] {
			value = args[0]
		} else {
			value = args[1]
		}
	default:
		if args[0] < args[1] {
			value = args[0]
		} else {
			value = args[1]
		}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	c.setResult(0, uint32(value))
	return false, nil
}

func truncF64I32(v float64) int32 {
	if v < float64(math.MinInt32) || v > float64(math.MaxInt32) {
		return math.MinInt32
	}
	return int32(v)
}

// cmdPolar 处理极坐标/直角互转（0x4e7 度、0x4ec 百分度、0x4e8 度角、0x4ed 百分度角）。
func (s *Session) cmdPolar(c *callCtx) (bool, error) {
	if c.cmd == 0x4e7 || c.cmd == 0x4ec {
		degrees := c.cmd == 0x4e7
		raw, err := c.argI(1)
		if err != nil {
			return false, err
		}
		radiusRaw, err := c.argI(2)
		if err != nil {
			return false, err
		}
		pi := math.Pi
		if c.cmd != 0x4e7 && c.cmd != 0x4ec {
			pi = float64(float32(math.Pi))
		}
		angle := int32(raw)
		if degrees {
			angle = angle * 100
		}
		radius := float64(radiusRaw)
		rad := float64(angle) / 18000.0 * pi
		x := truncF64I32(math.Cos(rad) * radius)
		y := truncF64I32(math.Sin(rad) * radius)
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.setResult(1, uint32(x))
		c.setResult(2, uint32(y))
		return false, nil
	}
	// cartesian to polar
	x1, err := c.argI(1)
	if err != nil {
		return false, err
	}
	y1, err := c.argI(2)
	if err != nil {
		return false, err
	}
	x2, err := c.argI(3)
	if err != nil {
		return false, err
	}
	y2, err := c.argI(4)
	if err != nil {
		return false, err
	}
	scale, full := 1, int32(360)
	if c.cmd == 0x4ed {
		scale, full = 100, 36000
	}
	dx := float64(x2 - x1)
	dy := float64(y2 - y1)
	theta := math.Atan2(dy, dx)
	angle := truncF64I32((180.0 / math.Pi) * theta * float64(-scale))
	if angle < 0 {
		angle += full
	}
	angle = full - angle
	if angle == full {
		angle = 0
	}
	var dist int32
	if x2 == x1 {
		d := y2 - y1
		if d < 0 {
			d = -d
		}
		dist = d
	} else {
		dist = truncF64I32(dx / math.Cos(theta))
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	c.setResult(4, uint32(angle))
	c.setResult(5, uint32(dist))
	return false, nil
}

func (s *Session) cmdActivation(c *callCtx) (bool, error) {
	mode, err := c.arg(1)
	if err != nil {
		return false, err
	}
	passed := false
	switch c.cmd {
	case 0x417:
		passed = mode == 2 || mode == 3 || mode == 5 || mode == 6
	case 0x42e:
		passed = mode == 1 || mode == 2 || mode == 3 || mode == 5 || mode == 6
	default:
		passed = mode == 1
	}
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	c.set0b(passed)
	return false, nil
}

// ---------------- 字符串 ----------------

func (s *Session) cmdStrings(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0xf1:
		a, err := c.argS(1)
		if err != nil {
			return false, err
		}
		b, err := c.argS(2)
		if err != nil {
			return false, err
		}
		eq := equalFoldEnc(a, b)
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0b(eq)
		return false, nil
	case 0xf3:
		dstRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		srcRaw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		start, err := c.argI(3)
		if err != nil {
			return false, err
		}
		count, err := c.argI(4)
		if err != nil {
			return false, err
		}
		dstSlot := bankSlotOf(c.m, dstRaw)
		if dstSlot < 0 {
			return false, fmt.Errorf("cmvs: substring destination outside the string bank is not modeled")
		}
		src, err := c.m.ResolveString(srcRaw)
		if err != nil {
			return false, err
		}
		enc := detectEnc(src)
		end := start + count
		var out []byte
		copied := int32(0)
		pos := start
		for pos < end {
			if pos < 0 || int(pos) > len(src) {
				return false, fmt.Errorf("cmvs: substring offset beyond source terminator")
			}
			if int(pos) == len(src) {
				break
			}
			n, _ := nextCharAt(src, int(pos), enc)
			if n <= 0 {
				break
			}
			if int(pos)+n > len(src) {
				return false, fmt.Errorf("cmvs: substring ends with an incomplete double-byte pair")
			}
			out = append(out, src[pos:pos+int32(n)]...)
			if len(out) >= 1024 {
				return false, fmt.Errorf("cmvs: substring exceeds destination slot")
			}
			pos += int32(n)
			copied++
		}
		if copied != 0 && bankSlotOf(c.m, srcRaw) == dstSlot {
			return false, fmt.Errorf("cmvs: overlapping substring source and destination is not modeled")
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		if copied != 0 {
			_ = c.m.State.SetString(uint32(dstSlot), out)
		}
		c.set0(uint32(copied))
		return false, nil
	case 0xf8:
		raw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		b, err := c.m.ResolveString(raw)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(uint32(len(b)))
		return false, nil
	case 0xfc, 0x4fb:
		return false, vm.HandleTextCommand(c.m, int(c.m.PC), c.cmd)
	}
	return false, fmt.Errorf("cmvs: unhandled string command 0x%x", c.cmd)
}

// equalFoldEnc 按 Rust equal_ignoring_ascii_case：双字节序列精确比较，其余字节大小写折叠。
func equalFoldEnc(a, b []byte) bool {
	enc := detectEnc(a)
	if len(encKindBytes(enc)) == 0 {
		return false
	}
	i, j := 0, 0
	for i < len(a) {
		if j >= len(b) {
			return false
		}
		na, _ := nextCharAt(a, i, enc)
		nb, _ := nextCharAt(b, j, enc)
		if na > 1 || nb > 1 {
			if na != nb {
				return false
			}
			for k := 0; k < na; k++ {
				if a[i+k] != b[j+k] {
					return false
				}
			}
		} else {
			ca, cb := a[i], b[j]
			if ca >= 'a' && ca <= 'z' {
				ca -= 32
			}
			if cb >= 'a' && cb <= 'z' {
				cb -= 32
			}
			if ca != cb {
				return false
			}
		}
		i += na
		j += nb
	}
	return j == len(b)
}

func encKindBytes(e encKind) []byte { return []byte{byte(e)} }

// ---------------- 随机（MSVCRT rand，与 Rust CrtRandom 同） ----------------

func (s *Session) cmdRandom(c *callCtx) (bool, error) {
	divisor, err := c.argI(1)
	if err != nil {
		return false, err
	}
	if divisor == 0 {
		return false, fmt.Errorf("cmvs: rand() %% 0 faults in the original")
	}
	// MSVCRT: seed = seed*214013 + 2531011; value = (seed>>16) & 0x7fff
	s.randState = s.randState*214013 + 2531011
	next := int32((s.randState >> 16) & 0x7fff)
	value := next % divisor
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	c.set0(uint32(value))
	return false, nil
}

// ---------------- 计时器 ----------------

func (s *Session) cmdTimers(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x7:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(s.clockMS / 1000)
		return false, nil
	case 0x8:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(s.clockMS)
		return false, nil
	case 0x9:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(s.deltaMS)
		return false, nil
	case 0xe:
		s.markedAt = s.clockMS
		return c.finish(0)
	case 0xf:
		v := s.clockMS - s.markedAt
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(v)
		return false, nil
	case 0x403: // CVNS query frame interval
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(s.frameIntervalMS)
		return false, nil
	case 0x404: // CVNS clock wait mode
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.fixedTiming = v != 0
		return false, nil
	case 0x407: // CVNS query frame rate
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		fps := uint32(60)
		if s.deltaMS > 0 {
			fps = 1000 / s.deltaMS
			if fps < 1 {
				fps = 1
			}
		}
		c.set0(fps)
		return false, nil
	case 0x41c: // CVNS local calendar time
		now := time.Now()
		year, month, day := now.Date()
		hour, min, sec := now.Clock()
		date := uint32(year)*10000 + uint32(month)*100 + uint32(day)
		tm := uint32(hour)*10000 + uint32(min)*100 + uint32(sec)
		y := year - boolToInt(month <= 2)
		mm := (int(month) + 9) % 12
		weekday := (y + y/4 - y/100 + y/400 + (153*mm+2)/5 + day + 2) % 7
		if weekday < 0 {
			weekday += 7
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.setResult(4, date)
		c.setResult(5, tm)
		c.setResult(6, uint32(weekday))
		return false, nil
	case 0x41f: // CVNS frame sync
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.syncRedraw = v != 0
		return false, nil
	}
	// 0xb reset timer / 0xc query timer
	slot, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if slot >= 10 {
		return false, fmt.Errorf("cmvs: timer slot outside 0..9")
	}
	value := s.timers[slot]
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	if c.cmd == 0xb {
		s.timers[slot] = 0
	} else {
		c.set0(value)
	}
	return false, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---------------- 历史 ----------------

func (s *Session) cmdHistory(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x12f:
		s.history = nil
		return c.finish(0)
	case 0x130:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(uint32(len(s.history)))
		return false, nil
	case 0x131, 0x132, 0x133, 0x134, 0x135, 0x52d, 0x536:
		return s.cmdHistoryQuery(c)
	case 0x136, 0x537, 0x52c:
		return s.cmdHistoryAppend(c)
	}
	return false, fmt.Errorf("cmvs: unhandled history command 0x%x", c.cmd)
}

func (s *Session) cmdHistoryQuery(c *callCtx) (bool, error) {
	idxV, err := c.argI(1)
	if err != nil {
		return false, err
	}
	var entry *historyEntry
	index := int(max(idxV, 0))
	if index < len(s.history) {
		entry = &s.history[index]
	}
	isWord := c.cmd == 0x135 || c.cmd == 0x52d || c.cmd == 0x536
	arg2, err := c.arg(2)
	if err != nil {
		return false, err
	}
	if isWord {
		modulus := uint32(6)
		if c.cmd == 0x52d {
			modulus = 2
		} else if c.cmd == 0x536 {
			modulus = 4
		}
		var v uint32 = ^uint32(0)
		if entry != nil {
			v = entry.words[arg2%modulus]
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0(v)
		return false, nil
	}
	slot := bankSlotOf(c.m, arg2)
	if slot < 0 {
		return false, fmt.Errorf("cmvs: history string destination outside the string bank is not modeled")
	}
	field := map[uint16]int{0x131: 1, 0x132: 2, 0x133: 0, 0x134: 3}[c.cmd]
	var text []byte
	if entry != nil {
		text = entry.strings[field]
	}
	if len(text) >= 1024 {
		return false, fmt.Errorf("cmvs: history string overflows its destination")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	_ = c.m.State.SetString(uint32(slot), append([]byte{}, text...))
	return false, nil
}

func (s *Session) cmdHistoryAppend(c *callCtx) (bool, error) {
	isCvns := c.cmd == 0x537 || c.cmd == 0x52c
	strCount := 4
	wordCount := 6
	if isCvns {
		strCount = 3
		if c.cmd == 0x52c {
			wordCount = 2
		} else {
			wordCount = 4
		}
	}
	var e historyEntry
	for i := 0; i < strCount; i++ {
		raw, err := c.arg(i + 1)
		if err != nil {
			return false, err
		}
		b, err := c.m.ResolveString(raw)
		if err != nil {
			return false, err
		}
		dest := i
		if isCvns {
			dest = []int{0, 2, 1}[i]
		}
		if dest != 2 && len(b) >= 32 {
			return false, fmt.Errorf("cmvs: history string overflows its 32-byte field")
		}
		if dest == 2 && len(b) > 64<<10 {
			return false, fmt.Errorf("cmvs: history text exceeds research allocation limit")
		}
		e.strings[dest] = append([]byte{}, b...)
	}
	for i := 0; i < wordCount; i++ {
		v, err := c.arg(strCount + 1 + i)
		if err != nil {
			return false, err
		}
		e.words[i] = v
	}
	n := strCount + wordCount
	if _, err := c.finish(n); err != nil {
		return false, err
	}
	if len(s.history) < historyCapacity {
		s.history = append(s.history, historyEntry{})
	}
	copy(s.history[1:], s.history)
	s.history[0] = e
	return false, nil
}

// ---------------- 设置/标志 ----------------

func (s *Session) cmdSettings(c *callCtx) (bool, error) {
	cmd := c.cmd
	mode, err := c.arg(1)
	if err != nil {
		return false, err
	}
	// 0x2de font face 是特例：mode==0 时把字体名写进字符串槽（value 是字符串引用）。
	if cmd == 0x2de {
		arg2, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if mode != 0 {
			face, rerr := c.m.ResolveString(arg2)
			if rerr != nil {
				return false, rerr
			}
			_ = face
			// 宿主用平台字体，字体名只记录不执行。
			s.fontFaceName = append([]byte{}, face...)
			return c.finish(2)
		}
		slot := bankSlotOf(c.m, arg2)
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if slot >= 0 {
			face := s.fontFaceName
			if len(face) == 0 {
				face = []byte("MS PGothic")
			}
			_ = c.m.State.SetString(uint32(slot), append([]byte{}, face...))
		}
		c.set0(1)
		return false, nil
	}
	var haveValue bool
	var raw uint32
	haveValue = mode != 0
	if _, err := c.arg(2); err != nil && haveValue {
		return false, err
	}
	// mode!=0 才真正读值；mode==0 时原版 ignore 该词（只验栈深）。这里 peek 不弹的不算数：
	// Rust 的 ignore_argument 要求该词存在；读它不会改变语义，缺了就按 Rust 报错。
	if mode == 0 {
		if _, err := c.arg(2); err != nil {
			return false, err
		}
	} else {
		rawV, err := c.arg(2)
		if err != nil {
			return false, err
		}
		raw = rawV
	}
	setBool := func(dst *bool) {
		if haveValue {
			*dst = raw != 0
		} else {
			c.set0b(*dst)
		}
	}
	setU32 := func(dst *uint32, clamp func(uint32) uint32) {
		if haveValue {
			*dst = clamp(raw)
		} else {
			c.set0(*dst)
		}
	}
	switch cmd {
	case 0x2d5:
		setBool(&s.settingsActiveDraw)
	case 0x2e0:
		// text bold 是绘制参数，宿主 TextRun 的 Bold 位由文本对象自带；这里只记存档兼容位。
		setBool(&s.textBoldDefault)
	case 0x2e4:
		setBool(&s.readSkipOn)
	case 0x2df:
		setU32(&s.textOutlineDefault, func(v uint32) uint32 { return uint32(absI32(int32(v)) % 3) })
	case 0x2e1:
		setU32(&s.textSpeed, func(v uint32) uint32 {
			iv := int32(v)
			if iv < 0 {
				iv = 0
			}
			if iv > 10 {
				iv = 10
			}
			return uint32(iv)
		})
	case 0x2e2:
		setU32(&s.revealMode, func(v uint32) uint32 {
			iv := clampI32(int32(v), 0, 2)
			return uint32(iv)
		})
	case 0x2e3:
		setU32(&s.revealDur, func(v uint32) uint32 { return uint32(clampI32(int32(v), 0, 4)) })
	case 0x2e7:
		setU32(&s.autoBaseU, func(v uint32) uint32 { return v })
	case 0x2e8:
		setU32(&s.autoPerGlyphU, func(v uint32) uint32 { return v })
	case 0x2f8:
		setU32(&s.autoVoiceWaitU, func(v uint32) uint32 { return v })
	case 0x2e6:
		setBool(&s.autoSyncVoice)
	case 0x2e9:
		// cursor auto clear: 0..4 超限当 0
		if haveValue {
			if raw > 4 {
				raw = 0
			}
			s.cursorAutoClear = raw
		} else {
			c.set0(s.cursorAutoClear)
		}
	}
	if cmd == 0x2e7 {
		s.autoBase = int32(s.autoBaseU)
	}
	if cmd == 0x2e8 {
		s.autoPerGlyph = int32(s.autoPerGlyphU)
	}
	return c.finish(2)
}

func absI32(v int32) int32 {
	if v == -2147483648 {
		return v
	}
	if v < 0 {
		return -v
	}
	return v
}

func clampI32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Session) cmdFlags(c *callCtx) (bool, error) {
	if c.cmd == 0x340 {
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.flags.bypass = v != 0
		return false, nil
	}
	mode, err := c.arg(1)
	if err != nil {
		return false, err
	}
	var raw *uint32
	var have bool
	if mode != 0 {
		v, err := c.arg(2)
		if err != nil {
			return false, err
		}
		have = true
		raw = &v
	} else {
		if _, err := c.arg(2); err != nil {
			return false, err
		}
	}
	if c.cmd == 0x2d0 {
		// voice cut mode: 设值取 abs%3，查询返回当前值。
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if have {
			s.flags.mode1548 = uint32(absI32(int32(*raw)) % 3)
		} else {
			c.set0(s.flags.mode1548)
		}
		return false, nil
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	var dst *bool
	if c.cmd == 0x2eb {
		dst = &s.flags.skip
	} else {
		dst = &s.flags.auto
	}
	if have {
		*dst = *raw != 0
	} else {
		c.set0b(*dst)
	}
	return false, nil
}

// ---------------- popup / 存档标题信息 / 效果开关 ----------------

func (s *Session) cmdPopup(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x2cd:
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		s.popupEnabled = v != 0
		return c.finish(1)
	case 0x2ce, 0x2ee:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		if c.cmd == 0x2ee {
			c.set0b(s.secondSaveGroup)
		} else {
			c.set0b(s.popupEnabled)
		}
		return false, nil
	case 0x46b:
		s.cvnsMenuTriggered = true
		return c.finish(0)
	case 0x2d3, 0x2d4:
		idx := 0
		if c.cmd == 0x2d4 {
			idx = 1
		}
		mode, err := c.arg(1)
		if err != nil {
			return false, err
		}
		var v *uint32
		if mode != 0 {
			vv, err := c.arg(2)
			if err != nil {
				return false, err
			}
			v = &vv
		} else {
			if _, err := c.arg(2); err != nil {
				return false, err
			}
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if v != nil {
			s.popupConfirm[idx] = *v != 0
		} else {
			c.set0b(s.popupConfirm[idx])
		}
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled popup command 0x%x", c.cmd)
}

func (s *Session) cmdSaveTitleInfo(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x162:
		title, err := c.argS(1)
		if err != nil {
			return false, err
		}
		if len(title) >= 128 {
			return false, fmt.Errorf("cmvs: save title exceeds 127 bytes")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.saveTitleText = string(title)
		return false, nil
	case 0x2b9, 0x2ba:
		// 这两条命令设置下一份存档头的字；读取已有存档头由 0x2bd 负责。
		count, offset := 1, 0
		if c.cmd == 0x2ba {
			count, offset = 2, 1
		}
		words, err := c.args(count)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		copy(s.saveHeaderWords[offset:], words)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled save title/info command 0x%x", c.cmd)
}

func (s *Session) cmdEffectsSetting(c *callCtx) (bool, error) {
	mode, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if mode != 0 {
		v, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		s.effectsOn = v != 0
		return false, nil
	}
	if _, err := c.arg(2); err != nil {
		return false, err
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	c.set0b(s.effectsOn)
	return false, nil
}

// ---------------- CVNS 配置 ----------------

func (s *Session) cmdCvnsConfig(c *callCtx) (bool, error) {
	// 0x5ec get / 0x5ed set：选项表与 Rust cvns_config 对齐（id 1..31 + 999 + 15 字体名）。
	id, err := c.arg(1)
	if err != nil {
		return false, err
	}
	if c.cmd == 0x5ec {
		if id == 15 {
			raw, err := c.arg(2)
			if err != nil {
				return false, err
			}
			slot := bankSlotOf(c.m, raw)
			if slot < 0 {
				return false, fmt.Errorf("cmvs: font destination outside the string bank is not modeled")
			}
			face := s.fontFaceName
			if len(face) == 0 {
				face = []byte("MS PGothic")
			}
			if _, err := c.finish(2); err != nil {
				return false, err
			}
			_ = c.m.State.SetString(uint32(slot), append([]byte{}, face...))
			c.set0(1)
			return false, nil
		}
		if _, err := c.arg(2); err != nil {
			return false, err
		}
		var v uint32
		var known = true
		switch id {
		case 1:
			v = boolU32(s.effectsOn)
		case 5:
			v = boolU32(s.settingsActiveDraw)
		case 7:
			v = boolU32(s.settings.bgmOn)
		case 8:
			v = boolU32(s.settings.seOn)
		case 9:
			v = boolU32(s.settings.voiceOn)
		case 10, 11, 12, 13, 14:
			v = s.settings.cvnsVol[id-10]
		case 17:
			v = s.textSpeed
		case 18:
			v = s.revealMode
		case 19:
			v = s.revealDur
		case 20:
			v = s.flags.mode1548
		case 21:
			v = boolU32(s.readSkipOn)
		case 23:
			v = boolU32(s.flags.auto)
		case 24:
			v = boolU32(s.autoSyncVoice)
		case 25:
			v = uint32(s.autoBase)
		case 26:
			v = uint32(s.autoPerGlyph)
		case 999:
			v = boolU32(s.flags.cvnsReading)
		default:
			known = false
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if known {
			c.set0(v)
		}
		return false, nil
	}
	// set
	if id == 15 {
		raw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(3); err != nil {
			return false, err
		}
		if _, err := c.arg(4); err != nil {
			return false, err
		}
		face, err := c.m.ResolveString(raw)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		s.fontFaceName = append([]byte{}, face...)
		return false, nil
	}
	if _, err := c.arg(2); err != nil {
		return false, err
	}
	rawV, err := c.argI(3)
	if err != nil {
		return false, err
	}
	if _, err := c.arg(4); err != nil {
		return false, err
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	uv := uint32(rawV)
	switch id {
	case 1:
		s.effectsOn = uv != 0
	case 3:
		s.popupConfirm[0] = uv != 0
	case 4:
		s.popupConfirm[1] = uv != 0
	case 5:
		s.settingsActiveDraw = uv != 0
	case 7, 8, 9:
		enabled := uv != 0
		switch id {
		case 7:
			s.settings.bgmOn = enabled
		case 8:
			s.settings.seOn = enabled
		case 9:
			s.settings.voiceOn = enabled
		}
	case 10, 11, 12, 13, 14:
		v := uv
		if v > 100 {
			v = 100
		}
		s.settings.cvnsVol[id-10] = v
	case 17:
		s.textSpeed = uint32(clampI32(rawV, 0, 4))
	case 18:
		s.revealMode = uint32(clampI32(rawV, 0, 2))
	case 19:
		s.revealDur = uint32(clampI32(rawV, 0, 4))
	case 20:
		s.flags.mode1548 = uint32(clampI32(rawV, 0, 2))
	case 21:
		s.readSkipOn = uv != 0
	case 23:
		s.flags.auto = uv != 0
	case 24:
		s.autoSyncVoice = uv != 0
	case 25:
		s.autoBase = rawV
		s.autoBaseU = uv
	case 26:
		s.autoPerGlyph = rawV
		s.autoPerGlyphU = uv
	case 999:
		s.flags.cvnsReading = uv != 0
	}
	return false, nil
}

// ---------------- 对话框 ----------------

func (s *Session) cmdDialog(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x5b0: // exit confirm dialog
		if s.dialogPending != nil && s.dialogPending.done {
			accepted := s.dialogPending.accepted
			s.dialogPending = nil
			c.set0b(accepted)
			return c.finish(0)
		}
		if s.dialogPending == nil {
			s.dialogPending = &dialogRequest{}
		}
		return c.yield()
	case 0x5b1: // message dialog (mode, caption, text)
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		_ = a
		if s.dialogPending != nil && s.dialogPending.done {
			accepted := s.dialogPending.accepted
			s.dialogPending = nil
			if _, err := c.finish(3); err != nil {
				return false, err
			}
			c.set0b(accepted)
			return false, nil
		}
		if s.dialogPending == nil {
			s.dialogPending = &dialogRequest{}
			if b, err := c.m.ResolveString(a[1]); err == nil {
				s.dialogPending.title = decodeText(b)
			}
			if b, err := c.m.ResolveString(a[2]); err == nil {
				s.dialogPending.prompt = decodeText(b)
			}
			s.info.Title = s.dialogPending.title
			s.hostRequest = "message:" + s.dialogPending.prompt
			s.hostRequestSerial++
		}
		return c.yield()
	case 0x5b2: // text input dialog
		return s.cmdTextDialog(c)
	case 0x5b7: // color picker
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		_ = a
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		// 颜色选择器在 Android 无原生入口，返回白色（与 Rust 无后端时的近似）。
		c.set0(0xffffff)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled dialog command 0x%x", c.cmd)
}

func (s *Session) cmdTextDialog(c *callCtx) (bool, error) {
	// 文本输入对话框（Rust variant_text_dialog）：6 参，输出到字符串槽或文本对象。
	// Kizuna 宿主用 NameDialog（SubmitName），这里把请求转成 namePending。
	a, err := c.args(6)
	if err != nil {
		return false, err
	}
	outSlot := bankSlotOf(c.m, a[4])
	if outSlot < 0 {
		return false, fmt.Errorf("cmvs: text dialog output requires a writable string slot")
	}
	if s.namePending != nil && s.namePending.done {
		text := s.namePending.answer
		if text == "" {
			if b, rerr := c.m.ResolveString(a[2]); rerr == nil {
				text = decodeText(b)
			}
		}
		// 原版会剥掉半角字符（legacy_full_width_only），Android 输入法以全角为主，这里只做空回退与长度检。
		if len(text) >= 512 {
			text = text[:512]
		}
		accepted := s.namePending.answer != ""
		s.namePending = nil
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		_ = c.m.State.SetString(uint32(outSlot), []byte(encodeText(text)))
		c.set0b(accepted)
		return false, nil
	}
	if s.namePending == nil {
		maxLen := a[3]
		s.namePending = &namePromptState{maxLen: maxLen, slot: uint32(outSlot)}
	}
	return c.yield()
}

// ---------------- 字符串辅助 ----------------

func decodeStringBytes(b []byte) string { return textcodec.DecodeCP932(b) }
