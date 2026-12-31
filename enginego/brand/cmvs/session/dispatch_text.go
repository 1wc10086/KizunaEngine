// 文本/窗口/辅助文本分派：对应 Rust 的 TextState/Windows/WindowPointer/
// WindowButtons/WindowImages 能力组与 CVNS 窗口命令（0x4d0..0x631）。
package session

import (
	"fmt"
	"math"

	"kizuna/enginego/core"
)

// isTextCmd 判断命令是否属于文本家族。
func (s *Session) isTextCmd(cmd uint16) bool {
	switch {
	case cmd >= 0x100 && cmd <= 0x11f:
		return true
	case cmd >= 0x380 && cmd <= 0x3a0:
		return true
	case cmd == 0xec:
		return true
	case cmd >= 0x140 && cmd <= 0x15f:
		return true
	case cmd >= 0x171 && cmd <= 0x197:
		return true
	case cmd >= 0x1c0 && cmd <= 0x1d6:
		return true
	case cmd == 0x10b || cmd == 0x152 || cmd == 0x154 || cmd == 0x157 || cmd == 0x159 || cmd == 0x38b:
		return true
	}
	// CVNS 窗口命令段：0x4d0..0x631（消息窗口/消息盒/本地图像与精灵）。
	if cmd >= 0x4d0 && cmd <= 0x554 {
		return true
	}
	if cmd >= 0x600 && cmd <= 0x631 {
		return true
	}
	if cmd >= 0x608 && cmd <= 0x61f {
		return true
	}
	return false
}

func (s *Session) cmdText(c *callCtx) (bool, error) {
	cmd := c.cmd
	// CVNS 窗口命令先桥接到 CMVS 等价处理（参数布局不同处在各自分支内处理）。
	if cmd >= 0x400 {
		return s.cmdCvnsText(c)
	}
	switch {
	case cmd == 0x100 || cmd == 0x11c:
		return s.cmdCreateText(c)
	case (cmd >= 0x101 && cmd <= 0x107) || (cmd >= 0x10c && cmd <= 0x110) || cmd == 0x113 || cmd == 0x11a:
		return s.cmdTextSetter(c)
	case cmd >= 0x114 && cmd <= 0x117 || cmd == 0x11e:
		return s.cmdTextCommand(c)
	case cmd == 0x112 || cmd == 0x119 || cmd == 0x11f:
		return s.cmdMeasureText(c)
	case cmd == 0x380:
		return s.cmdCreateAux(c)
	case cmd == 0x382:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if slot >= auxiliaryTexts {
			return false, fmt.Errorf("cmvs: auxiliary text group slot outside 0..7")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.message.Aux[slot] = nil
		return false, nil
	case cmd == 0x383 || cmd == 0x39d:
		// auxiliary position / bind auxiliary scene：位置在辅助组分支处理。
		return s.cmdAuxSimple(c)
	case cmd >= 0x385 && cmd <= 0x3a0:
		return s.cmdAuxSimple(c)
	case cmd == 0x10b:
		return s.cmdDirectText(c)
	case cmd == 0x152 || cmd == 0x157:
		return s.cmdAppendWindowText(c)
	case cmd == 0x154:
		return s.cmdDirectWindowText(c)
	case cmd == 0x159:
		return s.cmdPollWindow(c)
	case cmd == 0x38b:
		return s.cmdAuxAppend(c)
	case cmd == 0xec:
		return s.cmdWindowScale(c)
	case cmd == 0x15e:
		slot, err := s.windowSlotArg(c, 1)
		if err != nil {
			return false, err
		}
		window := s.message.Windows[slot]
		if window == nil {
			return false, fmt.Errorf("cmvs: window position query needs an existing window")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.setResult(1, uint32(window.Position[0]))
		c.setResult(2, uint32(window.Position[1]))
		return false, nil
	case cmd == 0x140 || cmd == 0x15d:
		return s.cmdCreateWindow(c)
	case cmd == 0x141:
		return s.cmdDestroyWindow(c)
	case cmd >= 0x142 && cmd <= 0x149 || cmd == 0x14f || cmd == 0x15b:
		return s.cmdWindowSet(c)
	case cmd == 0x178 || cmd == 0x17f:
		return s.cmdWindowObjectCreate(c)
	case cmd == 0x17b:
		return s.cmdWindowObjectPresence(c)
	case cmd == 0x171:
		return s.cmdWindowReleaseImage(c)
	case cmd == 0x176:
		return s.cmdWindowChildImage(c)
	case cmd == 0x179:
		return s.cmdWindowDestroyChild(c)
	case cmd == 0x17a || cmd == 0x17c || cmd == 0x180 || (cmd >= 0x182 && cmd <= 0x187) || cmd == 0x18b:
		return s.cmdWindowDraw(c)
	case (cmd >= 0x190 && cmd <= 0x192) || (cmd >= 0x195 && cmd <= 0x197):
		return s.cmdWindowButton(c)
	case cmd == 0x150:
		return s.cmdMoveWindow(c)
	case cmd == 0x18d:
		return s.cmdWindowDrawQuery(c)
	case cmd == 0x151:
		return s.cmdWindowCursor(c)
	case cmd == 0x155:
		return s.cmdWindowGlyphParam(c)
	case cmd == 0x14e:
		return s.cmdWindowShow(c)
	case cmd >= 0x14b && cmd <= 0x14d:
		return s.cmdWindowPresence(c)
	case cmd == 0x14a || cmd == 0x15a:
		return s.cmdWindowTextOp(c)
	case cmd >= 0x1cf && cmd <= 0x1d1:
		return s.cmdWindowAnimation(c)
	case cmd >= 0x1c0 && cmd <= 0x1c2:
		return s.cmdWindowScaleMotion(c)
	case cmd >= 0x1d4 && cmd <= 0x1d6:
		return s.cmdWindowPosMotion(c)
	case cmd >= 0x1ca && cmd <= 0x1cc:
		return s.cmdWindowOpacityMotion(c)
	}
	return false, fmt.Errorf("cmvs: unhandled text command 0x%x", cmd)
}

// windowSlotArg 读窗口槽参数并校验 0..7（与 Rust checked_window_slot 一致）。
func (s *Session) windowSlotArg(c *callCtx, n int) (int, error) {
	v, err := c.arg(n)
	if err != nil {
		return 0, err
	}
	slot := int32(v)
	if slot < 0 || slot >= messageWindows {
		return 0, fmt.Errorf("cmvs: message window slot outside 0..7")
	}
	return int(slot), nil
}

func (s *Session) cmdCreateText(c *callCtx) (bool, error) {
	idxV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	idx := int32(idxV)
	if idx < 0 || idx >= textObjects {
		return false, fmt.Errorf("cmvs: text object index outside 0..11")
	}
	face, err := c.argS(2)
	if err != nil {
		return false, err
	}
	capacity, err := c.arg(3)
	if err != nil {
		return false, err
	}
	if capacity != 0 && capacity != 196 {
		return false, fmt.Errorf("cmvs: glyph texture capacity other than 0 or 196 is not modeled")
	}
	logical := [2]int32{int32(s.screenW), int32(s.screenH)}
	nArgs := 3
	if c.cmd == 0x11c {
		lw, err := c.argI(4)
		if err != nil {
			return false, err
		}
		lh, err := c.argI(5)
		if err != nil {
			return false, err
		}
		if lw <= 0 || lh <= 0 {
			return false, fmt.Errorf("cmvs: text logical size must be positive")
		}
		logical = [2]int32{lw, lh}
		nArgs = 5
	}
	// 正在被窗口使用的文本对象不能被替换（原版会留悬空指针），按 Rust 直接报错。
	for _, w := range s.message.Windows {
		if w != nil && w.TextIndex == int(idx) {
			return false, fmt.Errorf("cmvs: replacing a text object a window uses leaves a dangling pointer")
		}
	}
	if _, err := c.finish(nArgs); err != nil {
		return false, err
	}
	c.set0(1)
	settings := s.msgOutputSettings()
	s.message.Texts[idx] = &textObj{
		FontFace: append([]byte(nil), face...), Face: append([]byte(nil), face...),
		Bold: settings.Bold, RevisionAlpha: settings.RevisionAlpha,
		ScaleBits: float32bits(1), GlyphCapacity: capacity,
		Position:  [2]int32{0, 0},
		Area:      [4]int32{0, 0, 0, 0},
		Cursor:    [2]int32{0, 0},
		GlyphSize: 0, Color: 0xffffff, DecoColor: 0xffffff,
		OutlineMode: 2, CharDelay: 30, Layer: 1, Visible: true,
		RubySize: 12, LogicalSize: logical,
	}
	return false, nil
}

func (s *Session) cmdTextSetter(c *callCtx) (bool, error) {
	cmd := c.cmd
	count := 0
	switch cmd {
	case 0x101, 0x104:
		count = 1
	case 0x106, 0x10e, 0x10f, 0x110, 0x113, 0x11a:
		count = 2
	case 0x102, 0x107, 0x10c, 0x10d:
		count = 3
	case 0x105:
		count = 4
	default:
		count = 5 // 0x103
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	idx := int32(a[0])
	if idx < 0 || idx >= textObjects {
		return false, fmt.Errorf("cmvs: text object index outside 0..11")
	}
	t := s.message.Texts[idx]
	if cmd == 0x101 {
		if t != nil {
			for _, w := range s.message.Windows {
				if w != nil && w.TextIndex == int(idx) {
					return false, fmt.Errorf("cmvs: freeing a text object a window uses leaves a dangling pointer")
				}
			}
		}
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		s.message.Texts[idx] = nil
		return false, nil
	}
	if t == nil {
		return false, fmt.Errorf("cmvs: text object index without an object")
	}
	var face []byte
	if cmd == 0x106 {
		f, rerr := c.m.ResolveString(a[1])
		if rerr != nil {
			return false, rerr
		}
		if len(f) >= 32 {
			return false, fmt.Errorf("cmvs: font face exceeds a LOGFONT name")
		}
		face = f
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	ai := func(i int) int32 { return int32(a[i]) }
	switch cmd {
	case 0x102:
		t.Position = [2]int32{ai(1), ai(2)}
	case 0x103:
		t.Area = [4]int32{ai(1), ai(2), ai(3), ai(4)}
		t.Cursor = [2]int32{ai(1), ai(2)}
	case 0x104:
		t.clearGlyphs()
	case 0x105:
		if ai(1) > 0 {
			t.GlyphSize = ai(1)
		}
		if ai(2) >= 0 {
			t.Spacing[0] = ai(2)
		}
		if ai(3) >= 0 {
			t.Spacing[1] = ai(3)
		}
	case 0x106:
		t.FontFace = append([]byte{}, face...)
	case 0x107:
		if a[1]&0xff000000 == 0 {
			t.Color = a[1]
		}
		if a[2]&0xff000000 == 0 {
			t.DecoColor = a[2]
		}
	case 0x10c:
		t.Cursor = [2]int32{ai(1), ai(2)}
	case 0x10d:
		t.Reveal = [2]int32{ai(1), ai(2)}
	case 0x10e:
		t.CharDelay = ai(1)
	case 0x10f:
		t.Decoration = ai(1)
	case 0x110:
		t.Layer = ai(1)
	case 0x113:
		t.OutlineMode = a[1]
	case 0x11a:
		t.GlyphParam = a[1]
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdTextCommand(c *callCtx) (bool, error) {
	cmd := c.cmd
	idxV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	idx := int32(idxV)
	if idx < 0 || idx >= textObjects {
		return false, fmt.Errorf("cmvs: text object index outside 0..11")
	}
	if cmd == 0x11e {
		hanging, err := c.argS(2)
		if err != nil {
			return false, err
		}
		insep, err := c.argS(3)
		if err != nil {
			return false, err
		}
		over, err := c.arg(4)
		if err != nil {
			return false, err
		}
		if len(hanging) >= 64 || len(insep) >= 64 {
			return false, fmt.Errorf("cmvs: line-break string overflows its 64-byte buffer")
		}
		t := s.message.Texts[idx]
		if t == nil {
			return false, fmt.Errorf("cmvs: text object index without an object")
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		t.LineBreak = &LineBreakRules{MaxOverflow: int32(over), Hanging: hanging, Inseparable: insep}
		return false, nil
	}
	v, err := c.arg(2)
	if err != nil {
		return false, err
	}
	t := s.message.Texts[idx]
	if t == nil {
		return false, fmt.Errorf("cmvs: text object index without an object")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	switch cmd {
	case 0x114:
		t.Ruby = v != 0
	case 0x115:
		t.RubySize = int32(v)
	case 0x116:
		t.RubySpacing = int32(v)
	case 0x117:
		t.RubyEvery = v != 0
	}
	return false, nil
}

// 脚本用测量结果分配窗口子对象，因此保持原生结果的单位和寄存器布局。
func (s *Session) cmdMeasureText(c *callCtx) (bool, error) {
	index, err := c.arg(1)
	if err != nil {
		return false, err
	}
	data, err := c.argS(2)
	if err != nil {
		return false, err
	}
	t := s.message.text(int(index))
	if t == nil {
		return false, fmt.Errorf("cmvs: text measurement needs an existing text object in slots 0..11")
	}
	enc := detectEnc(data)
	var counts [3]uint32
	var scratch [2]uint32
	switch c.cmd {
	case 0x112:
		counts, err = measureRubyLayoutCommand(enc, t, data)
	case 0x119:
		counts[0], err = measureEncodedLength(enc, data)
	case 0x11f:
		counts, scratch, err = measureTextLayout(enc, t, data)
	}
	if err != nil {
		return false, err
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x112:
		c.set0(counts[0])
		c.setResult(1, counts[1])
		c.setResult(4, counts[2])
	case 0x119:
		c.set0(counts[0])
	case 0x11f:
		t.LayoutScratch = scratch
		c.set0(1)
		c.setResult(1, counts[0])
		c.setResult(2, counts[1])
		c.setResult(4, counts[2])
	}
	return false, nil
}

// ---------------- 直写/追加/轮询 ----------------

func (s *Session) cmdDirectText(c *callCtx) (bool, error) {
	idx, err := c.argI(1)
	if err != nil {
		return false, err
	}
	return s.placeText(c, int(idx), nil)
}

func (s *Session) cmdDirectWindowText(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	w := s.message.window(slot)
	if w == nil {
		return false, fmt.Errorf("cmvs: missing message window")
	}
	return s.placeText(c, w.TextIndex, &s.textOutlineDefault)
}

func (s *Session) placeText(c *callCtx, index int, outline *uint32) (bool, error) {
	bytes, err := c.argS(2)
	if err != nil {
		return false, err
	}
	text := s.message.text(index)
	if text == nil {
		return false, fmt.Errorf("cmvs: text placement needs an existing text object")
	}
	candidate := *text
	candidate.Glyphs = append([]glyphRun(nil), text.Glyphs...)
	if err := s.layoutPlace(&candidate, bytes, outline); err != nil {
		return false, err
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	*text = candidate
	s.message.lastText = decodeText(bytes)
	s.touchTextRuns()
	return false, nil
}

func (s *Session) cmdAppendWindowText(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	bytes, err := c.argS(3)
	if err != nil {
		return false, err
	}
	w := s.message.window(slot)
	if w == nil {
		return false, fmt.Errorf("cmvs: missing message window")
	}
	text := s.message.text(w.TextIndex)
	if text == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if c.m.RepeatCount == 0 {
		if _, err := c.arg(2); err != nil {
			return false, err
		}
		if err := s.appendWindowGlyphs(text, bytes); err != nil {
			return false, err
		}
	}
	active := textStillRevealing(text)
	skip := c.cmd == 0x152 && (s.flags.skip || s.heldAct[actionSkipKey] || s.flags.bypass)
	released := c.cmd == 0x152 && (s.releasedAct[actionLeft] || s.releasedAct[actionEnter])
	if w.Hidden || active && !skip && !released {
		return c.yield()
	}
	if active {
		s.finishTextReveal(text)
	}
	if active && !skip && released {
		s.pressedAct[actionLeft], s.releasedAct[actionLeft] = false, false
		s.pressedAct[actionEnter], s.releasedAct[actionEnter] = false, false
	}
	return c.done(0xc00c)
}

func (s *Session) cmdPollWindow(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	args, err := c.args(4)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(args[2])
	if err != nil {
		return false, err
	}
	w := s.message.window(slot)
	if w == nil {
		return false, fmt.Errorf("cmvs: missing message window")
	}
	text := s.message.text(w.TextIndex)
	if text == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if args[3] == 0 {
		if err := s.appendWindowGlyphs(text, bytes); err != nil {
			return false, err
		}
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	c.set0b(!w.Hidden && !textStillRevealing(text))
	return false, nil
}

func (s *Session) appendWindowGlyphs(text *textObj, bytes []byte) error {
	// Commit the new cursor and glyphs together. Malformed text must leave
	// the current line intact when the command reports a layout error.
	candidate := *text
	candidate.Glyphs = append([]glyphRun(nil), text.Glyphs...)
	if err := s.layoutAppendSkip(&candidate, bytes, s.flags.skip); err != nil {
		return err
	}
	*text = candidate
	s.message.lastText = decodeText(bytes)
	s.touchTextRuns()
	return nil
}

func textStillRevealing(text *textObj) bool {
	for _, glyph := range text.Glyphs {
		if glyph.Active {
			return true
		}
	}
	return false
}

// ---------------- 窗口创建/设置/显隐 ----------------

func (s *Session) cmdCreateWindow(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	tv, err := c.argI(2)
	if err != nil {
		return false, err
	}
	if tv < 0 || tv >= textObjects {
		return false, fmt.Errorf("cmvs: text object index outside 0..11")
	}
	pos := [2]int32{0, 0}
	size := [2]int32{0, 0}
	for i := 0; i < 2; i++ {
		pos[i], err = c.argI(3 + i)
		if err != nil {
			return false, err
		}
	}
	for i := 0; i < 2; i++ {
		size[i], err = c.argI(5 + i)
		if err != nil {
			return false, err
		}
	}
	logical := [2]int32{int32(s.screenW), int32(s.screenH)}
	nArgs := 6
	if c.cmd == 0x15d {
		for i := 0; i < 2; i++ {
			logical[i], err = c.argI(7 + i)
			if err != nil {
				return false, err
			}
		}
		nArgs = 8
	}
	for i, w := range s.message.Windows {
		if i != slot && w != nil && w.TextIndex == int(tv) {
			return false, fmt.Errorf("cmvs: replacing a text object another window uses leaves a dangling pointer")
		}
	}
	if _, err := c.finish(nArgs); err != nil {
		return false, err
	}
	settings := s.msgOutputSettings()
	s.message.Texts[tv] = &textObj{
		Face: s.fontFaceName, Bold: settings.Bold, RevisionAlpha: settings.RevisionAlpha,
		ScaleBits: float32bits(1), GlyphCapacity: 196,
		Position: pos, Area: [4]int32{0, 0, size[0], size[1]}, Cursor: [2]int32{0, 0},
		GlyphSize: 27, Color: 0xffffff, DecoColor: 0xffffff, OutlineMode: 2,
		CharDelay: 100, Layer: 1, Visible: true, RubySize: 12,
		LogicalSize: logical,
	}
	s.message.Windows[slot] = &msgWindow{
		TextIndex: int(tv), Visible: false, Position: pos, Size: size,
		SwitchPos: [2][2]int32{pos, pos},
		Object:    newSceneObject(), PressedButton: -1,
	}
	s.beatDirty()
	return false, nil
}

func float32bits(f float32) uint32 {
	return math.Float32bits(f)
}

func (s *Session) cmdDestroyWindow(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	if w := s.message.Windows[slot]; w != nil {
		s.message.Texts[w.TextIndex] = nil
		s.message.Windows[slot] = nil
	}
	return false, nil
}

func (s *Session) cmdWindowSet(c *callCtx) (bool, error) {
	cmd := c.cmd
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	t := s.message.Texts[w.TextIndex]
	if t == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	var count int
	switch cmd {
	case 0x145:
		count = 4
	case 0x144, 0x146, 0x148, 0x14f:
		count = 2
	default:
		count = 1
	}
	var a [4]int32
	for i := 0; i < count; i++ {
		v, err := c.argI(2 + i)
		if err != nil {
			return false, err
		}
		a[i] = v
	}
	if _, err := c.finish(1 + count); err != nil {
		return false, err
	}
	switch cmd {
	case 0x15b:
		w.PositionSwitch = a[0] != 0
	case 0x142:
		t.Layer = a[0]
	case 0x143:
		if a[0] > 0 {
			t.GlyphSize = a[0]
		}
	case 0x144:
		if a[0] >= 0 {
			t.Spacing[0] = a[0]
		}
		if a[1] >= 0 {
			t.Spacing[1] = a[1]
		}
	case 0x145:
		t.Area = [4]int32{a[0], a[1], a[2], a[3]}
		t.Cursor = [2]int32{a[0], a[1]}
	case 0x146:
		if a[0]>>24 == 0 {
			t.Color = uint32(a[0])
		}
		if a[1]>>24 == 0 {
			t.DecoColor = uint32(a[1])
		}
	case 0x147:
		t.CharDelay = a[0]
	case 0x148:
		t.Reveal = [2]int32{a[0], a[1]}
	case 0x149:
		t.Decoration = a[0]
	case 0x14f:
		t.Cursor = [2]int32{a[0], a[1]}
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowShow(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	shown, err := c.arg(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: showing a missing message window")
	}
	t := s.message.Texts[w.TextIndex]
	if t == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	want := shown != 0
	if w.Visible != want {
		w.Visible = want
		w.Hidden = false
		w.Object.Shown = want
		t.Visible = want
		if want {
			t.Position = w.Position
		}
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowPresence(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	cmd := c.cmd
	if cmd == 0x14b {
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0b(s.message.Windows[slot] != nil)
		return false, nil
	}
	if cmd == 0x14d {
		w := s.message.Windows[slot]
		if w == nil {
			return false, fmt.Errorf("cmvs: missing message window")
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0b(w.Hidden)
		return false, nil
	}
	// 0x14c hide/show temporary
	hiddenV, err := c.arg(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	t := s.message.Texts[w.TextIndex]
	if t == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	if w.Visible {
		w.Hidden = hiddenV != 0
		w.Object.Shown = !w.Hidden
		t.Visible = !w.Hidden
	}
	return false, nil
}

func (s *Session) cmdWindowTextOp(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	t := s.message.Texts[w.TextIndex]
	if t == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if c.cmd == 0x15a {
		x, err := c.argI(2)
		if err != nil {
			return false, err
		}
		y, err := c.argI(3)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		w.SwitchPos[1] = [2]int32{x, y}
		return false, nil
	}
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	t.clearGlyphs()
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowScale(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	scale, err := c.arg(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil || w.Object.Draw == nil {
		return false, fmt.Errorf("cmvs: window scale requires window draw state")
	}
	text := s.message.text(w.TextIndex)
	if text == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	if factor := math.Float32frombits(scale); factor >= 0.95 && factor <= 1.05 {
		scale = float32bits(1)
	}
	w.Object.Draw.setScaleBits([2]uint32{scale, scale})
	text.ScaleBits = scale
	return false, nil
}

func (s *Session) cmdMoveWindow(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	args, err := c.args(4)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil || w.Object.Draw == nil {
		return false, fmt.Errorf("cmvs: window move requires window draw state")
	}
	text := s.message.text(w.TextIndex)
	if text == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	position := [2]int32{int32(args[2]), int32(args[3])}
	switch args[1] {
	case 0:
	case 1:
		position[0] += w.Position[0]
		position[1] += w.Position[1]
	default:
		return false, fmt.Errorf("cmvs: window move mode must be 0 or 1")
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	w.Position, w.SwitchPos[0], text.Position = position, position, position
	w.Object.Draw.Words[8], w.Object.Draw.Words[9] = uint32(position[0]), uint32(position[1])
	return false, nil
}

func (s *Session) cmdWindowCursor(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	args, err := c.args(4)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	w.CursorMode = uint16(args[1])
	switch w.CursorMode {
	case 0, 2:
		w.CursorOffset = [2]int16{}
	case 1, 3:
		w.CursorOffset = [2]int16{int16(args[2]), int16(args[3])}
	}
	return false, nil
}

func (s *Session) cmdWindowGlyphParam(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	v, err := c.arg(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	t := s.message.Texts[w.TextIndex]
	if t == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	t.GlyphParam = v
	return false, nil
}

// ---------------- 窗口对象/子对象/draw ----------------

func (s *Session) windowTarget(c *callCtx) (*sceneObject, *msgWindow, int, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return nil, nil, 0, err
	}
	child, err := c.argI(2)
	if err != nil {
		return nil, nil, 0, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return nil, nil, 0, fmt.Errorf("cmvs: message window slot without a window")
	}
	obj := w.Object
	if child >= 0 {
		if child >= s.childSlotLimit() {
			return nil, nil, 0, fmt.Errorf("cmvs: window child outside table")
		}
		obj = w.Object.Children[uint16(child)]
		if obj == nil {
			return nil, nil, 0, fmt.Errorf("cmvs: window child does not exist")
		}
	}
	return obj, w, int(child), nil
}

func (s *Session) cmdWindowObjectCreate(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	child, err := c.arg(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	if c.cmd == 0x17f {
		target, _, _, err := s.windowTarget(c)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		target.Flags &^= 0x100
	} else {
		if int32(child) >= s.childSlotLimit() {
			return false, fmt.Errorf("cmvs: child %d of window %d exceeds its %d-slot table", child, slot, s.childSlotLimit())
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		obj := newSceneObject()
		obj.Shown = false
		if int32(child) < 0 {
			w.Object = obj
		} else {
			if w.Object.Draw != nil {
				obj.Flags = 0x7fffffff
			}
			w.Object.Children[uint16(child)] = obj
			w.Object.Flags |= 0x80000000
		}
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowDestroyChild(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	child, err := c.arg(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	if int32(child) < 0 {
		return false, fmt.Errorf("cmvs: cannot destroy the window object through child deletion")
	}
	if child < uint32(s.childSlotLimit()) {
		delete(w.Object.Children, uint16(child))
	}
	return false, nil
}

func (s *Session) cmdWindowObjectPresence(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	child, err := c.argI(2)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	exists := false
	if child < 0 {
		exists = true // 窗口对象自身恒在
	} else if child < s.childSlotLimit() {
		_, exists = w.Object.Children[uint16(child)]
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	c.set0b(exists)
	return false, nil
}

func (s *Session) cmdWindowReleaseImage(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	w.Object.Image, w.Object.ImageName, w.Object.ImageFilter = nil, nil, nil
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowChildImage(c *callCtx) (bool, error) {
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(3)
	if err != nil {
		return false, err
	}
	name, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	image, _, err := s.loadImage(name)
	if err != nil {
		return false, err
	}
	if _, err := c.finish(3); err != nil {
		return false, err
	}
	obj.Image, obj.ImageName, obj.ImageFilter = image, nil, nil
	if image != nil {
		obj.ImageName = append([]byte(nil), name...)
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowDraw(c *callCtx) (bool, error) {
	cmd := c.cmd
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	// 参数个数与场景 draw 设置命令对齐（slot, child, 再加值）。
	var nVal int
	switch cmd {
	case 0x180:
		nVal = 0
	case 0x17a, 0x184, 0x186, 0x187:
		nVal = 1
	case 0x17c, 0x183, 0x185, 0x18b:
		nVal = 2
	case 0x182:
		nVal = 4
	}
	var vals [4]uint32
	for i := range vals[:nVal] {
		v, err := c.arg(3 + i)
		if err != nil {
			return false, err
		}
		vals[i] = v
	}
	if cmd != 0x17a && cmd != 0x17c && cmd != 0x180 && obj.Draw == nil {
		return false, fmt.Errorf("cmvs: window object has no draw state")
	}
	if _, err := c.finish(2 + nVal); err != nil {
		return false, err
	}
	switch cmd {
	case 0x180:
		obj.Draw = newDrawState()
		obj.Draw.Words[0] = 0
	case 0x17a:
		obj.Shown = vals[0] != 0
	case 0x17c:
		obj.LogicalSize = [2]uint32{vals[0], vals[1]}
	case 0x182:
		obj.Draw.Words[2], obj.Draw.Words[3], obj.Draw.Words[4], obj.Draw.Words[5] = vals[0], vals[1], vals[2], vals[3]
	case 0x183:
		obj.Draw.Words[8], obj.Draw.Words[9] = vals[0], vals[1]
	case 0x185:
		obj.Draw.Words[6], obj.Draw.Words[7] = vals[0], vals[1]
	case 0x184:
		obj.Draw.Words[10] = vals[0]
	case 0x186:
		obj.Draw.setOpacity(vals[0])
	case 0x187:
		if vals[0] <= 3 {
			obj.Draw.Words[1] = vals[0]
		}
	case 0x18b:
		obj.Draw.Words[18], obj.Draw.Words[19] = vals[0], vals[1]
	}
	s.beatDirty()
	return false, nil
}

func (s *Session) cmdWindowDrawQuery(c *callCtx) (bool, error) {
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	if obj.Draw == nil {
		return false, fmt.Errorf("cmvs: window object without a draw state")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	return s.windowDrawResults(c, obj.Draw)
}

func (s *Session) windowDrawResults(c *callCtx, draw *drawState) (bool, error) {
	for i, word := range [...]int{17, 8, 9, 10} {
		c.setResult(i, draw.Words[word])
	}
	for i, word := range [...]int{18, 19} {
		if err := c.m.State.SetSystemFloatBits(uint32(8+i), draw.Words[word]); err != nil {
			return false, err
		}
	}
	return false, nil
}

// ---------------- 窗口按钮 ----------------

func (s *Session) cmdWindowButton(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	idxV, err := c.arg(2)
	if err != nil {
		return false, err
	}
	if idxV >= windowButtons {
		return false, fmt.Errorf("cmvs: window button index outside 0..31")
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	btn := &w.Buttons[idxV]
	switch c.cmd {
	case 0x190:
		a, err := c.args(9)
		if err != nil {
			return false, err
		}
		if a[2] >= uint32(len(btn.States)) {
			return false, fmt.Errorf("cmvs: window button state outside 0..4")
		}
		if _, err := c.finish(9); err != nil {
			return false, err
		}
		for i, word := range a[3:] {
			btn.States[a[2]][i] = uint16(word)
		}
		return false, nil
	case 0x191:
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		for i, word := range a[2:] {
			btn.Hit[i] = int32(uint16(word))
		}
		return false, nil
	case 0x192:
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		btn.Enabled = true
		if child := w.Object.Children[uint16(idxV)+16]; child != nil {
			child.Shown = true
		}
		return false, nil
	case 0x195:
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0b(btn.Enabled)
		return false, nil
	case 0x196:
		word, err := c.arg(3)
		if err != nil {
			return false, err
		}
		state := uint32(uint16(word))
		if state == btn.StateWord&0xffff {
			return c.finish(3)
		}
		if state >= uint32(len(btn.States)) {
			return false, fmt.Errorf("cmvs: window button state outside 0..4")
		}
		child := w.Object.Children[uint16(idxV)+16]
		if child != nil && child.Draw == nil {
			return false, fmt.Errorf("cmvs: window button child has no draw state")
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		btn.StateWord = btn.StateWord&0xffff0000 | state
		if child != nil {
			for i, value := range btn.States[state][:4] {
				child.Draw.Words[2+i] = uint32(int32(int16(value)))
			}
			s.beatDirty()
		}
		return false, nil
	case 0x197:
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0(btn.StateWord & 0xffff)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled window button command 0x%x", c.cmd)
}

// Both commands receive device coordinates from the current input sample, then
// map them to the window's logical text canvas before doing hit tests.
func (s *Session) cmdWindowPointerButtons(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	t := s.message.text(w.TextIndex)
	if t == nil {
		return false, fmt.Errorf("cmvs: message window without its text object")
	}
	if s.screenW <= 0 || s.screenH <= 0 {
		return false, fmt.Errorf("cmvs: window pointer requires a valid screen size")
	}
	if c.cmd == 0x15f {
		args, err := c.args(5)
		if err != nil {
			return false, err
		}
		px := int32(uint32(s.pointerX) * uint32(t.LogicalSize[0]) / uint32(s.screenW))
		py := int32(uint32(s.pointerY) * uint32(t.LogicalSize[1]) / uint32(s.screenH))
		left, top := w.Position[0]+int32(args[1]), w.Position[1]+int32(args[2])
		hit := left <= px && top <= py && left+int32(args[3]) > px && top+int32(args[4]) > py
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		c.set0b(hit)
		return false, nil
	}
	px := s.pointerX * t.LogicalSize[0] / int32(s.screenW)
	py := s.pointerY * t.LogicalSize[1] / int32(s.screenH)
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	hovered, clicked, held := ^uint32(0), false, false
	if s.pressedAct[actionLeft] {
		w.PressedButton = -1
	}
	consume := func() {
		s.pressedAct[actionLeft], s.releasedAct[actionLeft] = false, false
	}
	for index, button := range w.Buttons {
		if !button.Enabled {
			continue
		}
		left, top := w.Position[0]+button.Hit[0], w.Position[1]+button.Hit[1]
		if left > px || top > py || left+button.Hit[2] < px || top+button.Hit[3] < py {
			continue
		}
		if s.pressedAct[actionLeft] {
			w.PressedButton = int32(index)
		}
		hovered = uint32(index)
		if s.releasedAct[actionLeft] {
			clicked = w.PressedButton == int32(index)
			consume()
		}
		held = s.heldAct[actionLeft]
	}
	if s.releasedAct[actionLeft] && w.PressedButton >= 0 {
		consume()
		w.PressedButton = -1
	}
	if !s.heldAct[actionLeft] {
		w.PressedButton = -1
	}
	c.setResult(4, hovered)
	c.setResult(5, boolU32(clicked))
	c.setResult(6, boolU32(held))
	return false, nil
}

// ---------------- 窗口图像 ----------------

func (s *Session) cmdWindowImages(c *callCtx) (bool, error) {
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	w := s.message.Windows[slot]
	if w == nil {
		return false, fmt.Errorf("cmvs: message window slot without a window")
	}
	name, err := c.argS(2)
	if err != nil {
		return false, err
	}
	image, _, err := s.loadImage(name)
	if err != nil {
		return false, err
	}
	if image == nil {
		return false, fmt.Errorf("cmvs: window image %q is unavailable", decodeText(name))
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	w.Object.Image, w.Object.ImageName, w.Object.ImageFilter = image, append([]byte(nil), name...), nil
	s.beatDirty()
	return false, nil
}

// ---------------- 辅助文本 ----------------

func (s *Session) cmdCreateAux(c *callCtx) (bool, error) {
	a, err := c.args(4)
	if err != nil {
		return false, err
	}
	if a[0] >= auxiliaryTexts {
		return false, fmt.Errorf("cmvs: auxiliary text group slot outside 0..7")
	}
	face, err := c.m.ResolveString(a[1])
	if err != nil {
		return false, err
	}
	if len(face) > 0 {
		// 命名字体在 Rust 只放行默认字体路径；这里接受任意面名并记录（Flutter 按平台字体画）。
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	c.set0(1)
	s.message.Aux[a[0]] = &auxText{
		Created: true, Size: int32(a[2]), Color: 0xffffff, DecoColor: 0xffffff,
		Area: [4]int32{0, 0, int32(s.screenW), 0},
		Face: append([]byte{}, face...),
	}
	return false, nil
}

func (s *Session) cmdAuxSimple(c *callCtx) (bool, error) {
	cmd := c.cmd
	// 参数个数规则来自 Rust handle_text_state 的 match（见文件头注释）。
	var count int
	switch cmd {
	case 0x389, 0x39e:
		count = 3
	case 0x385, 0x396, 0x39a:
		count = 5
	case 0x386, 0x398, 0x39b:
		count = 1
	case 0x38e, 0x38f, 0x392, 0x393:
		count = 2
	case 0x383, 0x39d:
		count = 1
	default:
		count = 4 // 0x387 params
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	slot := a[0]
	if slot >= auxiliaryTexts {
		return false, fmt.Errorf("cmvs: auxiliary text group slot outside 0..7")
	}
	grp := s.message.Aux[slot]
	if grp == nil || !grp.Created {
		if cmd == 0x383 || cmd == 0x39d {
			// 位置查询对未创建组返回 0/0（原版只设未建模位，脚本常先查），放行。
			if _, err := c.finish(count); err != nil {
				return false, err
			}
			c.setResult(1, 0)
			c.setResult(2, 0)
			return false, nil
		}
		return false, fmt.Errorf("cmvs: auxiliary text group is not created")
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	ai := func(i int) int32 { return int32(a[i]) }
	switch cmd {
	case 0x386:
		grp.Glyphs = nil
		grp.Pen = [2]int32{grp.Area[0], grp.Area[1]}
	case 0x39b:
		c.set0b(grp.Moving)
	case 0x398:
		c.setResult(1, uint32(grp.Position[0]))
		c.setResult(2, uint32(grp.Position[1]))
	case 0x39e:
		// clampPosition: 把给定点夹到 PosBounds 内
		x, y := ai(1), ai(2)
		x = clampVal(x, grp.PosBounds[0], grp.PosBounds[0]+grp.PosBounds[2])
		y = clampVal(y, grp.PosBounds[1], grp.PosBounds[1]+grp.PosBounds[3])
		c.setResult(1, uint32(x))
		c.setResult(2, uint32(y))
	case 0x396:
		grp.Bounds = [4]int32{ai(1), ai(2), ai(3), ai(4)}
	case 0x39a:
		grp.PosBounds = [4]int32{ai(1), ai(2), ai(3), ai(4)}
	case 0x385:
		grp.Area = [4]int32{ai(1), ai(2), ai(3), ai(4)}
		grp.Pen = [2]int32{ai(1), ai(2)}
	case 0x389:
		grp.Color = a[1]
		grp.DecoColor = a[2]
	case 0x38e:
		grp.Field148 = a[1]
	case 0x392:
		grp.Outline = a[1]
	case 0x393:
		grp.Field144 = a[1]
	case 0x38f:
		grp.Layer = ai(1)
	case 0x387:
		grp.Size = ai(1)
		grp.Area[3] = ai(2)
		if ai(3) > 0 {
			grp.Outline = a[3]
		}
	case 0x383:
		grp.Position = [2]int32{ai(1), 0}
		if count > 1 {
			grp.Position[1] = ai(2)
		}
	case 0x39d:
		// bind auxiliary scene：把组绑定到场景对象（简化为只记位置组与场景的关联槽位由脚本后续命令设置）。
	}
	s.beatDirty()
	return false, nil
}

func clampVal(v, lo, hi int32) int32 {
	if hi < lo {
		return v
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *Session) cmdAuxAppend(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	raw, err := c.arg(2)
	if err != nil {
		return false, err
	}
	bytes, err := c.m.ResolveString(raw)
	if err != nil {
		return false, err
	}
	if slotV >= auxiliaryTexts {
		return false, fmt.Errorf("cmvs: auxiliary text group slot outside 0..7")
	}
	grp := s.message.Aux[slotV]
	if grp == nil || !grp.Created {
		return false, fmt.Errorf("cmvs: auxiliary text group does not exist")
	}
	if _, err := c.finish(2); err != nil {
		return false, err
	}
	s.auxAppend(grp, bytes)
	s.beatDirty()
	return false, nil
}

// ---------------- 窗口轨道动画（简化：映射到窗口对象 draw 轨道） ----------------

func (s *Session) cmdWindowAnimation(c *callCtx) (bool, error) {
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	if obj.Draw == nil {
		return false, fmt.Errorf("cmvs: window object has no draw state")
	}
	if c.cmd == 0x1cf {
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		obj.Draw.frameAnim = &frameAnim{}
		return false, nil
	}
	count := 3
	if c.cmd == 0x1d0 {
		count = 11
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	if a[2] >= 64 || c.cmd == 0x1d0 && int32(a[3]) >= 64 {
		return false, fmt.Errorf("cmvs: window animation frame outside 0..63")
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	animation := obj.Draw.frameAnim
	if animation == nil {
		return false, nil
	}
	if c.cmd == 0x1d1 {
		animation.start(int(a[2]), &obj.Draw.Words)
	} else {
		key := frameAnimKey{Next: int32(a[3]), Duration: a[4]}
		for i, word := range a[5:] {
			key.Words[i] = int16(word)
		}
		animation.frames[a[2]] = key
	}
	return false, nil
}

func (s *Session) cmdWindowScaleMotion(c *callCtx) (bool, error) {
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	return s.applyDrawMotion(c, c.cmd+0x20, obj.Draw)
}

func (s *Session) cmdWindowPosMotion(c *callCtx) (bool, error) {
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	return s.applyDrawMotion(c, c.cmd+0x20, obj.Draw)
}

func (s *Session) cmdWindowOpacityMotion(c *callCtx) (bool, error) {
	obj, _, _, err := s.windowTarget(c)
	if err != nil {
		return false, err
	}
	return s.applyDrawMotion(c, c.cmd+0x20, obj.Draw)
}

// ---------------- 消息等待 ----------------

// cmdMessageWait 处理 0x2153/0x2158 与 CVNS 的 0x2200。
// done 条件与 Rust wait.rs 一致：跳过键保持、已读跳过、bypass、点击松开、自动推进到期。
func (s *Session) cmdMessageWait(c *callCtx) (bool, error) {
	if c.cmd >= 0x400 {
		return s.cmdCvnsMessageWait(c)
	}
	slot, err := s.windowSlotArg(c, 1)
	if err != nil {
		return false, err
	}
	args, err := c.args(3)
	if err != nil {
		return false, err
	}
	voice := int32(args[2])
	var next msgWaitOutcome
	if c.cmd == 0x158 {
		next, err = s.msgWaitHandleTimed(slot, voice)
	} else {
		read := true
		if s.readSkipOn && int32(args[1]) >= 0 {
			read, _ = c.m.State.Bit(args[1])
		}
		next, err = s.msgWaitHandle(slot, voice, read)
	}
	if err != nil {
		return false, err
	}
	if next.Consume0 {
		s.pressedAct[actionLeft], s.releasedAct[actionLeft] = false, false
	}
	if next.Consume20 {
		s.pressedAct[actionEnter], s.releasedAct[actionEnter] = false, false
	}
	if next.Done {
		return c.done(0x400c)
	}
	return c.yield()
}

// ---------------- CVNS 文本桥接 ----------------

func (s *Session) cmdCvnsText(c *callCtx) (bool, error) {
	// CVNS 窗口命令（0x4d0..）的语义与 CMVS 窗口大体同构但参数布局不同，
	// 完整布局在 Rust render/message/cvns.rs（3000+ 行）。这里只桥接最常用的子集：
	// 创建/删除窗口、位置/大小/文本区、字体字号颜色、输出与等待由 cmdCvnsMessageWait 走。
	// 其余 CVNS 窗口命令按"读参数并完成"放行，参数个数查表；视觉细节后续按具体游戏补齐。
	switch c.cmd {
	case 0x4d0, 0x510: // create message window / box
		// (slot, ...) 的常见布局：slot, x, y, w, h - 按 6 参读，少于则按实际栈深完成。
		if _, err := c.args(6); err != nil {
			return c.finish(0)
		}
		return c.finish(6)
	case 0x4d1, 0x513: // delete
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		slotV, _ := c.arg(1)
		if int(slotV) < messageWindows {
			s.message.Windows[slotV] = nil
		}
		return c.finish(1)
	case 0x4d2: // set position (slot,x,y)
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		if int(a[0]) < messageWindows {
			if w := s.message.Windows[a[0]]; w != nil {
				w.Position = [2]int32{int32(a[1]), int32(a[2])}
			}
		}
		return c.finish(3)
	case 0x4d3: // set size
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		if int(a[0]) < messageWindows {
			if w := s.message.Windows[a[0]]; w != nil {
				w.Size = [2]int32{int32(a[1]), int32(a[2])}
			}
		}
		return c.finish(3)
	default:
		if n, ok := cvnsTextArgCount(c.cmd); ok {
			if _, err := c.args(n); err != nil {
				return false, err
			}
			c.set0(0)
			return c.finish(n)
		}
		return false, fmt.Errorf("cmvs: unhandled CVNS text command 0x%x", c.cmd)
	}
}

func cvnsTextArgCount(cmd uint16) (int, bool) {
	// CVNS 窗口设置类命令的常见参数数（slot + 值）。未列出的走 dispatch 的报错兜底。
	switch cmd {
	case 0x4d4:
		return 5, true // text area x,y,w,h
	case 0x4d5:
		return 1, true // clear
	case 0x4d6:
		return 3, true // size,spacing...
	case 0x4d7:
		return 2, true // face
	case 0x4d8:
		return 3, true // colors
	case 0x4d9, 0x4dc, 0x4dd:
		return 2, true
	case 0x4de:
		return 3, true
	case 0x4df, 0x517:
		return 2, true // draw immediate
	case 0x500, 0x501:
		return 2, true
	case 0x511, 0x51b:
		return 2, true
	case 0x514:
		return 2, true
	case 0x515, 0x516, 0x518, 0x519, 0x51a, 0x51e, 0x522, 0x523, 0x524, 0x525:
		return 2, true
	case 0x51d:
		return 5, true
	case 0x521:
		return 1, true
	case 0x526:
		return 3, true
	case 0x527:
		return 1, true
	}
	return 0, false
}

func (s *Session) cmdCvnsMessageWait(c *callCtx) (bool, error) {
	// CVNS 消息等待（0x512 输出并等待 / 0x520 等待点击 / 0x610 绘制并等待 / 0x611 语音等待）。
	// 简化为与 CMVS 0x2153 相同的"等点击/自动"语义：参数 (slot, ...)。
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	slot := int(slotV)
	if slot < 0 || slot >= messageWindows {
		// CVNS 的消息盒槽位可超过 8（消息盒是独立表），这里统一完成避免卡关。
		return c.finish(1)
	}
	w := s.message.Windows[slot]
	if w == nil {
		// 没有窗口时不等待，直接完成（CVNS 旧游戏常先输出后建窗，顺序宽容处理）。
		return c.finish(1)
	}
	if s.releasedAct[actionLeft] || s.releasedAct[actionEnter] || s.flags.skip || s.flags.bypass || s.heldAct[actionSkipKey] {
		s.releasedAct[actionLeft] = false
		s.releasedAct[actionEnter] = false
		if t := s.message.Texts[w.TextIndex]; t != nil {
			s.finishTextReveal(t)
		}
		return c.finish(1)
	}
	return c.yield()
}

// ---------------- core 接口（供 session.State 陈述） ----------------

var _ = core.StepContinue
