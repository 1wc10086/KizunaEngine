// AVG32 剧本解释器(对应 Rust crates/avg32/src/scenario.rs)。
//
// 和原版一样是每帧协作式循环:需要等待的指令(点击、计时、过渡、选择肢…)
// 把自己保留为当前指令,下一帧重新进入;其它指令一次执行完。所有图形、
// 文字、声音和输入都经过 System。

package runtime

import (
	"fmt"
	"strconv"

	"kizuna/enginego/brand/avg32/ard"
	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/effect"
	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/pdtmgr"
	"kizuna/enginego/brand/avg32/scene"
)

// ending 是 0x6a 的多 PDT 滚动/幻灯片状态。
type ending struct {
	active  bool
	cmd     byte
	align   byte
	x       int32
	wait    int32
	pixel   int32
	line    int32
	total   int32
	time    uint64
	cancel  int32
	files   [][]byte
	sizes   [][2]int32
	offsets []int32
	images  []*buffer.PdtBuffer
}

// menuState 是 TPC32 场景菜单的游标状态。
type menuState struct {
	cur, curSub         int32
	bit, bitCount       byte
	subBit, subBitCount byte
	subCount            [8][8]byte
	start, loopback     int32
}

// Scenario 是一份正在执行的剧本。
type Scenario struct {
	Seen int32

	data       []byte
	codeOffset int
	Pos        int32
	cmd        byte
	header     *scene.Header
	menu       menuState
	jumpBase   int32

	LastSaveSeen int32
	LastSavePos  int32

	waitCmd    byte
	waitBase   uint64
	waitTime   uint64
	waitCancel int32

	fadeCmd    byte
	fadeCount  int32
	fadeStep   uint64
	fadePrev   uint64
	fadeColour [3]int32

	flashBase   uint64
	flashTime   uint64
	flashColour [3]int32
	flashCount  int32

	mesFlag       int32
	mesWaitBase   uint64
	area          *ard.AreaMap
	areaEnabled   [256]bool
	selectFlag    byte
	selectIndex   int32
	shakeFlag     bool
	anmFlag       bool
	multiAnm      int32
	Loading       bool
	soundWait     byte
	ending        ending
	Effect        effect.Effect
	autoModeCount int32
	Movie         *moviePlayer
	movieSerial   int32
	nameWait      bool
	menuWait      bool
}

// hanToZen 把 ASCII 转成全角字符(按当前 NLS 编码)。
//
// 表是按 Shift-JIS 的 0x8140 区排的,最后再整体转成当前编码;这样汉化版
// (GBK/Big5)里数字和字母也保持"全角"外观。
func hanToZen(text []byte) []byte {
	table := [0x60]byte{
		0x40, 0x49, 0x68, 0x94, 0x90, 0x93, 0x95, 0x66, 0x69, 0x6a, 0x96, 0x7b, 0x43, 0x7c, 0x44,
		0x5e, 0x4f, 0x50, 0x51, 0x52, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x46, 0x47, 0x83, 0x81,
		0x84, 0x48, 0x97, 0x60, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6a, 0x6b,
		0x6c, 0x6d, 0x6e, 0x6f, 0x70, 0x71, 0x72, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78, 0x79, 0x6d,
		0x8f, 0x6e, 0x4f, 0x51, 0x65, 0x81, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89, 0x8a,
		0x8b, 0x8c, 0x8d, 0x8e, 0x8f, 0x90, 0x91, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99,
		0x9a, 0x6f, 0x62, 0x70, 0x60, 0x45,
	}
	out := make([]byte, 0, len(text)*2)
	for _, c := range text {
		if c == 0 {
			break
		}
		if c >= ' ' && c < 0x80 {
			if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
				out = append(out, 0x82)
			} else {
				out = append(out, 0x81)
			}
			out = append(out, table[c-0x20])
			if len(out) > 61 {
				break
			}
		}
	}
	return nls.FromSjis(out)
}

// strcmpBytes 是按 Shift-JIS 字节比较的 C strcmp。
func strcmpBytes(left, right []byte) int32 {
	limit := max(len(left), len(right)) + 1
	for i := 0; i < limit; i++ {
		var a, b byte
		if i < len(left) {
			a = left[i]
		}
		if i < len(right) {
			b = right[i]
		}
		if a != b || a == 0 {
			return int32(a) - int32(b)
		}
	}
	return 0
}

// NewScenario 从场景 seen 开始建立解释器。
func NewScenario(sys *System, seen int32) *Scenario {
	scenario := &Scenario{
		Seen:          -1,
		LastSaveSeen:  seen,
		autoModeCount: -1,
	}
	for i := range scenario.areaEnabled {
		scenario.areaEnabled[i] = true
	}
	if !scenario.ChangeSeen(sys, seen) {
		sys.Warn(fmt.Sprintf("scene SEEN%03d.TXT could not be opened", seen))
		sys.Running = false
	}
	scenario.Pos = 0
	return scenario
}

// Reset 从 (seen, pos) 续跑(读档/回标题)。
func (s *Scenario) Reset(sys *System, seen, pos int32) {
	if !s.ChangeSeen(sys, seen) {
		sys.Running = false
	}
	s.Pos = pos
	s.cmd = 0
	s.LastSaveSeen = s.Seen
	s.LastSavePos = s.Pos
	s.waitCmd = 0
	s.Effect = effect.Effect{}
	s.fadeCmd = 0
	s.mesFlag = 0
	s.selectFlag = 0
	s.shakeFlag = false
	s.anmFlag = false
	s.multiAnm = 0
	s.Loading = false
	s.ending = ending{}
	s.area = nil
	for i := range s.areaEnabled {
		s.areaEnabled[i] = true
	}
	s.autoModeCount = -1
	s.soundWait = 0
	s.flashCount = 0
	s.Movie = nil
	s.nameWait = false
	s.menuWait = false
}

// CurrentCommand 返回当前指令操作码。
func (s *Scenario) CurrentCommand() byte { return s.cmd }

func (s *Scenario) code() []byte {
	if s.codeOffset > len(s.data) {
		return nil
	}
	return s.data[s.codeOffset:]
}

func (s *Scenario) peek() byte {
	if s.Pos < 0 || int(s.Pos) >= len(s.code()) {
		return 0
	}
	return s.code()[s.Pos]
}

func (s *Scenario) byte() byte {
	b := s.peek()
	s.Pos++
	return b
}

// int 读一个小端 32 位整数。
func (s *Scenario) int() int32 {
	value := s.intAt(s.Pos)
	s.Pos += 4
	return value
}

func (s *Scenario) intAt(at int32) int32 {
	if at < 0 || int(at)+4 > len(s.code()) {
		return 0
	}
	bytes := s.code()[at : at+4]
	return int32(uint32(bytes[0]) | uint32(bytes[1])<<8 | uint32(bytes[2])<<16 | uint32(bytes[3])<<24)
}

// value 读一个紧凑数字,是变量引用时解引用。
func (s *Scenario) value(sys *System) int32 {
	at := max(s.Pos, 0)
	value, length, err := scene.ParseValue(s.code()[min(int(at), len(s.code())):])
	if err != nil {
		s.Pos++
		return 0
	}
	s.Pos += int32(length)
	if value.Kind == scene.Constant {
		return int32(value.Value)
	}
	return sys.Flags.Value(int32(value.Value))
}

func (s *Scenario) rect(sys *System) pdtmgr.Rect {
	return pdtmgr.NewRect(s.value(sys), s.value(sys), s.value(sys), s.value(sys))
}

func (s *Scenario) colour(sys *System) [3]int32 {
	return [3]int32{s.value(sys), s.value(sys), s.value(sys)}
}

// text 读一个 C 字符串,`@n` 表示字符串变量 n。
func (s *Scenario) text(sys *System) []byte {
	if s.peek() == '@' {
		s.Pos++
		index := s.value(sys)
		return sys.Flags.String(index)
	}
	start := max(s.Pos, 0)
	code := s.code()
	end := len(code)
	for i := int(start); i < len(code); i++ {
		if code[i] == 0 {
			end = i
			break
		}
	}
	var text []byte
	if int(start) <= end && int(start) <= len(code) {
		text = append([]byte(nil), code[start:end]...)
	}
	s.Pos = int32(end) + 1
	return text
}

func (s *Scenario) name(sys *System) string { return nls.Decode(s.text(sys)) }

// formattedText 解析消息文本里的控制码,返回 (文本, 是否可见, 属性)。
func (s *Scenario) formattedText(sys *System) ([]byte, bool, int32) {
	out := make([]byte, 0, 32)
	visible := true
	var attribute int32
	for {
		c := s.byte()
		switch c {
		case 0:
			return out, visible, attribute
		case 0xfe, 0xff:
			start := max(s.Pos, 0)
			code := s.code()
			end := len(code)
			for i := int(start); i < len(code); i++ {
				if code[i] == 0 {
					end = i
					break
				}
			}
			if int(start) <= end && int(start) <= len(code) {
				out = append(out, code[start:end]...)
			}
			s.Pos = int32(end) + 1
		case 0xfd:
			index := s.value(sys)
			out = append(out, sys.Flags.String(index)...)
		case 0x28:
			s.Pos--
			result := s.conditions(sys)
			if result != 0 && result != 1 {
				attribute = result
				visible = true
			} else {
				visible = result != 0
			}
		case 0x10:
			switch s.byte() {
			case 0x01:
				value := s.value(sys)
				out = append(out, hanToZen([]byte(strconv.Itoa(int(value))))...)
			case 0x02:
				value := s.value(sys)
				width := clamp32(s.value(sys), 0, 32)
				out = append(out, hanToZen([]byte(fmt.Sprintf("%0*d", width, value)))...)
			case 0x03:
				index := s.value(sys)
				out = append(out, sys.Flags.String(index)...)
			case 0x11:
				s.value(sys)
			}
		}
	}
}

// conditions 求值一个条件表达式:0/1,或真分支携带的选择肢属性。
func (s *Scenario) conditions(sys *System) int32 {
	const (
		open  = byte('(')
		close = byte(')')
		and   = byte(0x26)
		or    = byte(0x27)
		attr  = byte(0x58)
	)
	var tokens []byte
	var attributes []int32
	depth := 0
	for {
		c := s.byte()
		switch {
		case c == open:
			tokens = append(tokens, c)
			depth++
		case c == close:
			tokens = append(tokens, c)
			depth--
			if depth <= 0 {
				goto reduce
			}
		case c == and || c == or:
			tokens = append(tokens, c)
		case c == attr:
			kind := int32(s.byte())
			attribute := kind
			if kind == 0x20 || kind == 0x22 {
				attribute = kind + (s.value(sys) << 8)
			}
			attributes = append(attributes, attribute)
			tokens = append(tokens, attr)
		case c >= 0x36 && c <= 0x55:
			left := s.value(sys)
			right := s.value(sys)
			f := sys.Flags
			var result bool
			switch c {
			case 0x36:
				result = f.Bit(left) != (right != 0)
			case 0x37:
				result = f.Bit(left) == (right != 0)
			case 0x38:
				result = f.Bit(left) != f.Bit(right)
			case 0x39:
				result = f.Bit(left) == f.Bit(right)
			case 0x3a:
				result = f.Value(left) != right
			case 0x3b:
				result = f.Value(left) == right
			case 0x41, 0x42:
				result = f.Value(left)&right != 0
			case 0x43:
				result = f.Value(left)^right != 0
			case 0x44:
				result = f.Value(left) > right
			case 0x45:
				result = f.Value(left) < right
			case 0x46:
				result = f.Value(left) >= right
			case 0x47:
				result = f.Value(left) <= right
			case 0x48:
				result = f.Value(left) != f.Value(right)
			case 0x49:
				result = f.Value(left) == f.Value(right)
			case 0x4f, 0x50:
				result = f.Value(left)&f.Value(right) != 0
			case 0x51:
				result = f.Value(left)^f.Value(right) != 0
			case 0x52:
				result = f.Value(left) > f.Value(right)
			case 0x53:
				result = f.Value(left) < f.Value(right)
			case 0x54:
				result = f.Value(left) >= f.Value(right)
			case 0x55:
				result = f.Value(left) <= f.Value(right)
			}
			if result {
				tokens = append(tokens, 1)
			} else {
				tokens = append(tokens, 0)
			}
		default:
			if int(s.Pos) >= len(s.code()) {
				goto reduce
			}
		}
	}
reduce:
	// 从左到右归约 `(x)`、`x & y`、`x | y`;真组后面的属性标记选中该属性。
	attribute := int32(0)
	attributeIndex := 0
	guard := 0
	for len(tokens) > 1 && guard < 10_000 {
		guard++
		changed := false
		at := 0
		for at < len(tokens) {
			if tokens[at] == open && at+2 < len(tokens) && tokens[at+2] == close &&
				tokens[at+1] < 2 {
				value := tokens[at+1]
				tokens = append(tokens[:at], append([]byte{value}, tokens[at+3:]...)...)
				changed = true
				if at+1 < len(tokens) && tokens[at+1] == attr {
					if value == 1 && attributeIndex < len(attributes) {
						attribute = attributes[attributeIndex]
					}
					attributeIndex++
					if at+2 < len(tokens) && (tokens[at+2] == 0 || tokens[at+2] == 1 || tokens[at+2] == open) {
						tokens[at+1] = or
					} else {
						tokens = append(tokens[:at+1], tokens[at+2:]...)
					}
				}
				continue
			}
			if (tokens[at] == and || tokens[at] == or) && at > 0 && tokens[at-1] < 2 &&
				at+1 < len(tokens) && tokens[at+1] < 2 {
				left, right := tokens[at-1], tokens[at+1]
				var result byte
				if tokens[at] == and {
					result = left & right
				} else {
					result = left | right
				}
				tokens = append(tokens[:at-1], append([]byte{result}, tokens[at+2:]...)...)
				changed = true
				continue
			}
			at++
		}
		if !changed {
			break
		}
	}
	truth := len(tokens) > 0 && tokens[0] == 1
	if truth {
		if attribute != 0 {
			return attribute
		}
		return 1
	}
	return 0
}

// savePoint 记录存档点。
func (s *Scenario) savePoint(sys *System) {
	if sys.CheckNovelSave() {
		s.LastSaveSeen = s.Seen
		s.LastSavePos = s.Pos
		sys.Flags.SaveStack()
	}
}

func (s *Scenario) jump(target int32) { s.Pos = target + s.jumpBase }

// ChangeSeen 切换到另一个场景;同一场景且有场景菜单时进入下一个菜单块。
func (s *Scenario) ChangeSeen(sys *System, seen int32) bool {
	if s.Seen == seen && len(s.data) != 0 {
		if s.header != nil && len(s.header.Menus) > 0 {
			s.Pos = s.menu.loopback
			s.menu.loopback = s.menu.loopback + s.intAt(s.menu.loopback-4) + 4
			s.menu.start = s.Pos + s.intAt(s.Pos-4) - 1
			s.jumpBase = s.Pos
		} else {
			s.Pos = 0
		}
		sys.Mouse.DisablePopup()
		return true
	}
	bytes, err := sys.Game.ReadSeen(seen)
	if err != nil {
		sys.Warn(fmt.Sprintf("SEEN%03d.TXT: %v", seen, err))
		return false
	}
	header, err := scene.ParseHeader(bytes)
	if err != nil {
		sys.Warn(fmt.Sprintf("SEEN%03d.TXT: %v", seen, err))
		return false
	}
	s.codeOffset = header.CodeOffset
	s.menu = menuState{
		cur:      -1,
		bit:      1,
		subBit:   1,
		start:    header.MenuStart,
		loopback: header.Loopback,
	}
	s.header = &header
	s.data = bytes
	s.Seen = seen
	s.jumpBase = 0
	s.Pos = 0
	sys.Mouse.DisablePopup()
	return true
}

// Run 执行一帧的剧本。
func (s *Scenario) Run(sys *System) {
	for iteration := 0; iteration < 100_000; iteration++ {
		if !sys.Running {
			return
		}
		var end bool
		if sys.WindowInEffect() {
			end = true
		} else if s.Effect.Active() {
			e := s.Effect
			sys.RunEffect(&e)
			s.Effect = e
			end = !sys.CheckSkip()
		} else if s.mesFlag != 0 {
			s.printMessage(sys)
			end = !sys.CheckSkip()
		} else {
			if s.multiAnm != 0 && s.cmd != 0x13 && (s.multiAnm == 1 || sys.Sound.KoePlaying()) {
				sys.MultiAnimationExec()
			}
			if s.cmd == 0 {
				if s.Pos < 0 || int(s.Pos) >= len(s.code()) {
					sys.Warn(fmt.Sprintf("SEEN%03d: ran past the end of the scene", s.Seen))
					sys.Running = false
					return
				}
				s.cmd = s.byte()
			}
			end = s.Decode(sys)
		}
		if end {
			return
		}
	}
	sys.Warn(fmt.Sprintf("SEEN%03d: %#x: command loop did not yield", s.Seen, s.Pos))
}

// printMessage 打印挂起的消息。
func (s *Scenario) printMessage(sys *System) {
	now := sys.Now()
	if s.mesFlag == -1 {
		if !sys.CheckSkip() {
			sys.MesDrawIcon(1)
			if !sys.Mouse.Button(now) {
				return
			}
			s.mesWaitBase = now
		}
		s.mesFlag = 1
		sys.MesClearWindow()
	} else if sys.CheckSkip() || sys.Mouse.Button(now) {
		s.mesFlag = sys.MesPrintAll()
	} else {
		if now-s.mesWaitBase < uint64(max32(sys.Ini().MesWait, 0)) {
			return
		}
		s.mesWaitBase = now
		s.mesFlag = sys.MesPrint()
	}
}
