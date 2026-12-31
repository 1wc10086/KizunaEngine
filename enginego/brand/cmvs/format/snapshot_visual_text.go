// 对应 Rust: crates/cmvs-core/src/format/snapshot/visual/text.rs
//   - crates/cmvs-core/src/format/snapshot/visual/window.rs
//
// 实现范围：
//   - text.rs：文本对象记录 0x380（写入器 0x14005c790、读取器 0x14005c8f0）。
//     布局：u16 版本 3、u32 +324 容量、NUL 字体名（+44）、+552/+556 逻辑尺寸、
//     +8..+164 / +176..+324 / +328..+536 三块、u16 字形数（随后 44 字节/字形）。
//     CHRONOCLOCK v2（0x140059970 / 0x140059ab0）把逻辑尺寸放在 +344/+348 并省去
//     最后 208 字节块，调用方必须显式选择该布局。
//   - window.rs：窗口记录（v1 无逻辑尺寸；NATSUUTA 0x43d0f0 写 v2：逻辑尺寸 +
//     v1 的 1280 字节体；后续写入器用 v3、32 按钮）。
//
// 边界：TextObject/MessageWindow/WindowButton/LineBreakRules/RecordedGlyph 是
// render::message 在快照层用到的字段投影，定义在本文件；SavedWindow/SavedScene
// 见 snapshot_visual.go，draw 见 snapshot_visual_draw.go。
package format

import (
	"bytes"
	"fmt"
)

const (
	// TextObjects 对应 Rust render::message::TEXT_OBJECTS。
	TextObjects = 12
	// WindowButtons 对应 Rust WINDOW_BUTTONS。
	WindowButtons = 32
	// ButtonStates 对应 Rust BUTTON_STATES：每按钮 5 组、每组 6 个 u16。
	ButtonStates = 5
)

// DefaultFontFace 对应 Rust host::settings::DEFAULT_FONT_FACE：
// SJIS "ＭＳ ゴシック"。
var DefaultFontFace = []byte{0x82, 'l', 0x82, 'r', ' ', 0x83, 'S', 0x83, 'V', 0x83, 'b', 0x83, 'N'}

// LineBreakRules 对应 Rust render::message::LineBreakRules：+328 启用后的
// 换行规则（+332、+336、+400）。
type LineBreakRules struct {
	MaxOverflow int32
	// Hanging 是可悬挂到行尾之外、最多 64 字节的编码字符集。
	Hanging []byte
	// Inseparable 是重复前一字符时保持在当前行的编码字符集（最多 128 字节）。
	Inseparable []byte
}

// RecordedGlyph 对应 Rust render::message::RecordedGlyph：记录的排版与外观；
// 字形像素属于字体后端。
type RecordedGlyph struct {
	// SnapshotIndices 只为无损重编码保留；渲染只用逻辑字形字段。
	SnapshotIndices *[2]uint32
	Face            []byte
	Bold            bool
	RevisionAlpha   bool
	Code            uint16
	Position        [2]int32
	Size            uint32
	Colors          [2]uint32
	Gradient        uint32
	Outline         [2]uint32
	DelayMS         uint32
	ElapsedMS       uint32
	DurationMS      uint32
	Active          bool
	Shown           bool
	Opacity         uint32
	RevealMode      uint32
	RevealWidth     uint32
}

// WindowButton 对应 Rust render::message::WindowButton。
type WindowButton struct {
	Enabled bool
	// States 是每状态六个 u16 的原始源矩形/排版字（快照原样保留）。
	States [ButtonStates][6]uint16
	// Hit 是相对窗口位置的命中矩形 [x, y, width, height]。
	Hit [4]uint16
	// StateWord 是最近应用的视觉状态原始字。
	StateWord uint32
}

// MessageWindow 对应 Rust render::message::MessageWindow。
type MessageWindow struct {
	// Text 是关联文本对象下标。
	Text int
	// Visible 是显示启用标志。
	Visible bool
	// Hidden 临时抑制文本与窗口对象但保留 Visible。
	Hidden   bool
	Position [2]int32
	// SwitchPositions 是两个位置切换目标；下标 0 为 +2480，下标 1 为 +2472。
	SwitchPositions [2][2]int32
	Size            [2]int32
	CursorMode      uint16
	CursorOffset    [2]int16
	PositionSwitch  bool
	// Object 是窗口图像与子对象，独立于普通场景槽。
	Object SceneObject
	// Buttons 是窗口局部按钮；按钮 i 用场景子槽 i+16。
	Buttons       [WindowButtons]WindowButton
	PressedButton int32
	SwitchState   uint32
}

// TextObject 对应 Rust render::message::TextObject：文本外观、排版状态与字形。
type TextObject struct {
	FontFace        []byte
	Face            []byte
	Bold            bool
	RevisionAlpha   bool
	ScaleBits       uint32
	LogicalSize     [2]int32
	Position        [2]int32
	Area            [4]int32
	Cursor          [2]int32
	RubyLines       [32]uint32
	LayoutScratch   [2]uint32
	Glyphs          []RecordedGlyph
	GlyphSize       int32
	Spacing         [2]int32
	Color           uint32
	DecorationColor uint32
	OutlineMode     uint32
	GlyphParameter  uint32
	Decoration      int32
	Reveal          [2]int32
	CharDelay       int32
	Layer           int32
	Visible         bool
	Ruby            bool
	RubyEveryLine   bool
	RubySize        int32
	RubySpacing     int32
	LineBreak       *LineBreakRules
	GlyphCapacity   uint32
}

// validGlyphCapacity 对应 Rust text.rs：CVNS 允许 4096 字形容量，CMVS 只允许 0/196。
func validGlyphCapacity(layout SnapshotLayout, glyphCapacity uint32) bool {
	if layout == SnapshotCvnsCsp1 {
		return glyphCapacity == 0 || glyphCapacity == 196 || glyphCapacity == 4096
	}
	return glyphCapacity == 0 || glyphCapacity == 196
}

// DecodeText 对应 Rust text::decode（默认 TextV3）。保存的字段按写入原样解码；
// 装载器的笔位重置由调用方做。
func DecodeText(data []byte) (*TextObject, error) {
	return DecodeTextWithLayout(data, SnapshotTextV3)
}

// DecodeTextWithLayout 对应 Rust text::decode_with_layout。
func DecodeTextWithLayout(data []byte, layout SnapshotLayout) (*TextObject, error) {
	r := NewReader(data)
	version, err := r.U16()
	if err != nil {
		return nil, err
	}
	if version != layout.TextVersion() {
		return nil, fmt.Errorf("unsupported snapshot text version")
	}
	glyphCapacity, err := r.U32()
	if err != nil {
		return nil, err
	}
	if !validGlyphCapacity(layout, glyphCapacity) {
		return nil, fmt.Errorf("unsupported snapshot text atlas capacity")
	}
	fontFace, err := r.String(64)
	if err != nil {
		return nil, err
	}
	fontFace = append([]byte(nil), fontFace...)
	if len(fontFace) > 31 {
		return nil, fmt.Errorf("snapshot font face exceeds native capacity")
	}
	var logicalSize [2]int32
	if layout.TextVersion() != 1 {
		// V1 按当前设备尺寸重建，记录里不存尺寸。
		words, err := r.Words(2)
		if err != nil {
			return nil, err
		}
		logicalSize = [2]int32{int32(words[0]), int32(words[1])}
		if logicalSize[0] <= 0 || logicalSize[1] <= 0 {
			return nil, fmt.Errorf("snapshot text logical size must be positive")
		}
	}
	a, err := r.Take(156)
	if err != nil {
		return nil, err
	}
	b, err := r.Take(148)
	if err != nil {
		return nil, err
	}
	var c []byte
	switch layout {
	case SnapshotTextV1SceneLegacy, SnapshotTextV1SceneV1, SnapshotTextV1SceneV2Collision,
		SnapshotTextV1SceneV2, SnapshotTextV2WindowV2, SnapshotTextV2:
		c = make([]byte, 208)
	default: // SnapshotTextV3, SnapshotTextV3SceneV4, SnapshotCvnsCsp1
		c, err = r.Take(208)
		if err != nil {
			return nil, err
		}
	}
	word := func(block []byte, at int) uint32 { return wordLE(block[at:]) }
	// A 从原生 +8 开始，B 从 +176，C 从 +328。
	aw := func(offset int) uint32 { return word(a, offset-8) }
	bw := func(offset int) uint32 { return word(b, offset-176) }
	cw := func(offset int) uint32 { return word(c, offset-328) }
	var faceField [64]byte
	copy(faceField[:], fontFace)
	if !bytes.Equal(a[36:100], faceField[:]) || aw(108) > 1 || aw(112) != 1 || bw(180) != 148 {
		return nil, fmt.Errorf("unsupported snapshot text font or layout mode")
	}
	if cw(328) > 1 {
		return nil, fmt.Errorf("unsupported snapshot line-break flag")
	}
	var lineBreak *LineBreakRules
	if cw(328) == 0 {
		for _, v := range c[4:200] {
			if v != 0 {
				return nil, fmt.Errorf("disabled snapshot line-break rules keep residual bytes")
			}
		}
	} else {
		field := func(start, end int, limit int) ([]byte, error) {
			block := c[start:end]
			text, err := NewReader(block).String(limit)
			if err != nil {
				return nil, err
			}
			for _, v := range block[len(text):] {
				if v != 0 {
					return nil, fmt.Errorf("snapshot line-break field keeps residual bytes")
				}
			}
			return append([]byte(nil), text...), nil
		}
		hanging, err := field(8, 72, 64)
		if err != nil {
			return nil, err
		}
		inseparable, err := field(72, 200, 128)
		if err != nil {
			return nil, err
		}
		lineBreak = &LineBreakRules{
			MaxOverflow: int32(cw(332)),
			Hanging:     hanging,
			Inseparable: inseparable,
		}
	}
	countWord, err := r.U16()
	if err != nil {
		return nil, err
	}
	count := int(countWord)
	if count > 4096 {
		return nil, fmt.Errorf("snapshot glyph count exceeds research limit")
	}
	glyphs := make([]RecordedGlyph, 0, count)
	for n := 0; n < count; n++ {
		w, err := r.Words(11)
		if err != nil {
			return nil, err
		}
		if w[1]&0xffff != 40 || w[6] < 1 || w[6] > 128 {
			return nil, fmt.Errorf("unsupported snapshot glyph descriptor or size")
		}
		face := fontFace
		if len(fontFace) == 0 {
			face = DefaultFontFace
		}
		indices := [2]uint32{w[0], w[2]}
		glyphs = append(glyphs, RecordedGlyph{
			SnapshotIndices: &indices,
			Face:            append([]byte(nil), face...),
			Bold:            aw(108) != 0,
			RevisionAlpha:   false,
			Code:            uint16(w[1] >> 16),
			Position:        [2]int32{int32(w[4]), int32(w[5])},
			Size:            w[6],
			Colors:          [2]uint32{w[7], w[8]},
			Gradient:        w[3],
			Outline:         [2]uint32{w[9], w[10]},
			DurationMS:      350,
			Shown:           true,
			Opacity:         255,
			RevealWidth:     w[6] + 4,
		})
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	// 记录只命名 +44；MessageHost::restore 解析字体对象的面。
	face := fontFace
	if len(fontFace) == 0 {
		face = DefaultFontFace
	}
	var rubyLines [32]uint32
	for i := range rubyLines {
		rubyLines[i] = bw(196 + i*4)
	}
	return &TextObject{
		FontFace:        fontFace,
		Face:            append([]byte(nil), face...),
		Bold:            aw(108) != 0,
		RevisionAlpha:   false,
		ScaleBits:       0x3f800000, // 1.0f32
		LogicalSize:     logicalSize,
		Position:        [2]int32{int32(aw(8)), int32(aw(12))},
		Area:            [4]int32{int32(aw(16)), int32(aw(20)), int32(aw(24)), int32(aw(28))},
		Cursor:          [2]int32{int32(aw(156)), int32(aw(160))},
		RubyLines:       rubyLines,
		LayoutScratch:   [2]uint32{cw(528), cw(532)},
		Glyphs:          glyphs,
		GlyphSize:       int32(aw(32)),
		Spacing:         [2]int32{int32(aw(36)), int32(aw(40))},
		Color:           aw(116),
		DecorationColor: aw(120),
		OutlineMode:     aw(124),
		GlyphParameter:  aw(128),
		Decoration:      int32(aw(132)),
		Reveal:          [2]int32{int32(aw(136)), int32(aw(140))},
		CharDelay:       int32(aw(144)),
		Layer:           int32(aw(152)),
		Visible:         aw(148) != 0,
		Ruby:            bw(176) != 0,
		RubyEveryLine:   bw(184) != 0,
		RubySize:        int32(bw(188)),
		RubySpacing:     int32(bw(192)),
		LineBreak:       lineBreak,
		GlyphCapacity:   glyphCapacity,
	}, nil
}

// EncodeText 对应 Rust text::encode（默认 TextV3；Rust 里仅 #[cfg(test)]）。
func EncodeText(text *TextObject) ([]byte, error) {
	return EncodeTextWithLayout(text, SnapshotTextV3)
}

// EncodeTextWithLayout 对应 Rust text::encode_with_layout
// （写入器 0x14005c790：逻辑字形描述，不含像素或 reveal 时钟）。
func EncodeTextWithLayout(text *TextObject, layout SnapshotLayout) ([]byte, error) {
	if layout.TextVersion() < 3 && text.LineBreak != nil {
		return nil, fmt.Errorf("snapshot text v1/v2 cannot store line-break rules")
	}
	if !validGlyphCapacity(layout, text.GlyphCapacity) {
		return nil, fmt.Errorf("unsupported snapshot text atlas capacity")
	}
	if len(text.FontFace) > 31 || bytes.IndexByte(text.FontFace, 0) >= 0 {
		return nil, fmt.Errorf("snapshot font face exceeds native capacity")
	}
	if len(text.Glyphs) > 4096 {
		return nil, fmt.Errorf("snapshot glyph count exceeds research limit")
	}
	var a [156]byte
	copy(a[36:], text.FontFace)
	var b [148]byte
	var c [208]byte
	put := func(block []byte, base, offset int, value uint32) {
		at := offset - base
		block[at] = byte(value)
		block[at+1] = byte(value >> 8)
		block[at+2] = byte(value >> 16)
		block[at+3] = byte(value >> 24)
	}
	for _, entry := range [][2]uint32{
		{8, uint32(text.Position[0])},
		{12, uint32(text.Position[1])},
		{16, uint32(text.Area[0])},
		{20, uint32(text.Area[1])},
		{24, uint32(text.Area[2])},
		{28, uint32(text.Area[3])},
		{32, uint32(text.GlyphSize)},
		{36, uint32(text.Spacing[0])},
		{40, uint32(text.Spacing[1])},
		{108, boolWord(text.Bold)},
		{112, 1},
		{116, text.Color},
		{120, text.DecorationColor},
		{124, text.OutlineMode},
		{128, text.GlyphParameter},
		{132, uint32(text.Decoration)},
		{136, uint32(text.Reveal[0])},
		{140, uint32(text.Reveal[1])},
		{144, uint32(text.CharDelay)},
		{148, boolWord(text.Visible)},
		{152, uint32(text.Layer)},
		{156, uint32(text.Cursor[0])},
		{160, uint32(text.Cursor[1])},
	} {
		put(a[:], 8, int(entry[0]), entry[1])
	}
	put(b[:], 176, 176, boolWord(text.Ruby))
	put(b[:], 176, 180, 148)
	put(b[:], 176, 184, boolWord(text.RubyEveryLine))
	put(b[:], 176, 188, uint32(text.RubySize))
	put(b[:], 176, 192, uint32(text.RubySpacing))
	for i, line := range text.RubyLines {
		put(b[:], 176, 196+i*4, line)
	}
	if rules := text.LineBreak; rules != nil {
		if len(rules.Hanging) >= 64 || len(rules.Inseparable) >= 128 {
			return nil, fmt.Errorf("line-break rules exceed their snapshot fields")
		}
		put(c[:], 328, 328, 1)
		put(c[:], 328, 332, uint32(rules.MaxOverflow))
		copy(c[8:], rules.Hanging)
		copy(c[72:], rules.Inseparable)
	}
	put(c[:], 328, 528, text.LayoutScratch[0])
	put(c[:], 328, 532, text.LayoutScratch[1])
	version := layout.TextVersion()
	out := []byte{byte(version), byte(version >> 8)}
	out = append(out, byte(text.GlyphCapacity), byte(text.GlyphCapacity>>8),
		byte(text.GlyphCapacity>>16), byte(text.GlyphCapacity>>24))
	out = append(out, text.FontFace...)
	out = append(out, 0)
	if version != 1 {
		for _, size := range text.LogicalSize {
			v := uint32(size)
			out = append(out, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
		}
	}
	out = append(out, a[:]...)
	out = append(out, b[:]...)
	if version == 3 {
		out = append(out, c[:]...)
	}
	count := uint16(len(text.Glyphs))
	out = append(out, byte(count), byte(count>>8))
	for i, glyph := range text.Glyphs {
		if glyph.Size < 1 || glyph.Size > 128 {
			return nil, fmt.Errorf("unsupported snapshot glyph descriptor or size")
		}
		child, atlas := uint32(i), uint32(i)+1
		if glyph.SnapshotIndices != nil {
			child, atlas = glyph.SnapshotIndices[0], glyph.SnapshotIndices[1]
		}
		for _, word := range []uint32{
			child,
			40 | uint32(glyph.Code)<<16,
			atlas,
			glyph.Gradient,
			uint32(glyph.Position[0]),
			uint32(glyph.Position[1]),
			glyph.Size,
			glyph.Colors[0],
			glyph.Colors[1],
			glyph.Outline[0],
			glyph.Outline[1],
		} {
			out = append(out, byte(word), byte(word>>8), byte(word>>16), byte(word>>24))
		}
	}
	return out, nil
}

func boolWord(v bool) uint32 {
	if v {
		return 1
	}
	return 0
}

// CloneTextObject 深拷贝文本对象，对应 Rust TextObject: Clone。
// 预览时装载器会重置笔位，不能改到保存的记录本身。
func CloneTextObject(t *TextObject) *TextObject {
	if t == nil {
		return nil
	}
	out := *t
	out.FontFace = append([]byte(nil), t.FontFace...)
	out.Face = append([]byte(nil), t.Face...)
	out.Glyphs = make([]RecordedGlyph, len(t.Glyphs))
	for i, glyph := range t.Glyphs {
		g := glyph
		g.Face = append([]byte(nil), glyph.Face...)
		if glyph.SnapshotIndices != nil {
			indices := *glyph.SnapshotIndices
			g.SnapshotIndices = &indices
		}
		out.Glyphs[i] = g
	}
	if t.LineBreak != nil {
		rules := *t.LineBreak
		rules.Hanging = append([]byte(nil), t.LineBreak.Hanging...)
		rules.Inseparable = append([]byte(nil), t.LineBreak.Inseparable...)
		out.LineBreak = &rules
	}
	return &out
}

// ---------- window.rs ----------

// windowVersion 对应 Rust window.rs 的 version：v1 无逻辑尺寸；
// NATSUUTA 0x43d0f0 写 v2；后续写入器用 v3（32 按钮）。
func windowVersion(layout SnapshotLayout) uint16 {
	if layout.TextVersion() == 1 {
		return 1
	}
	if layout == SnapshotTextV2WindowV2 {
		return 2
	}
	return 3
}

// DecodeWindow 对应 Rust window::decode（默认 TextV3）。
func DecodeWindow(data []byte, nodes *int) (*SavedWindow, error) {
	return DecodeWindowWithLayout(data, nodes, SnapshotTextV3)
}

// DecodeWindowWithLayout 对应 Rust window::decode_with_layout。
func DecodeWindowWithLayout(data []byte, nodes *int, layout SnapshotLayout) (*SavedWindow, error) {
	r := NewReader(data)
	textV1SceneV1 := layout.TextVersion() == 1
	narrow := layout.OldTables()
	textWord, err := r.U16()
	if err != nil {
		return nil, err
	}
	text := int(textWord)
	version, err := r.U16()
	if err != nil {
		return nil, err
	}
	textLimit := 12
	if narrow {
		textLimit = 8
	}
	if text >= textLimit || version != windowVersion(layout) {
		return nil, fmt.Errorf("unsupported snapshot window version or text slot")
	}
	var logicalSize [2]uint32
	if !textV1SceneV1 {
		words, err := r.Words(2)
		if err != nil {
			return nil, err
		}
		logicalSize = [2]uint32{words[0], words[1]}
	}
	rawLen, switchAt, count := 2496, 2472, 32
	if narrow {
		rawLen, switchAt, count = 1280, 1256, 16
	}
	raw, err := r.Take(rawLen)
	if err != nil {
		return nil, err
	}
	word := func(at int) uint32 { return wordLE(raw[at:]) }
	half := func(at int) uint16 { return uint16(raw[at]) | uint16(raw[at+1])<<8 }
	if word(0) != uint32(text) || !bytes.Equal(raw[34:40], []byte{0, 0, 0, 0, 0, 0}) {
		return nil, fmt.Errorf("snapshot window text or padding disagrees")
	}
	var buttons [WindowButtons]WindowButton
	var buttonWords [WindowButtons]uint32
	for i := 0; i < count; i++ {
		at := 40 + 76*i
		var button WindowButton
		button.Enabled = word(at) != 0
		for state := 0; state < ButtonStates; state++ {
			for n := 0; n < 6; n++ {
				button.States[state][n] = half(at + 4 + 12*state + 2*n)
			}
		}
		for n := 0; n < 4; n++ {
			button.Hit[n] = half(at + 64 + 2*n)
		}
		button.StateWord = word(at + 72)
		buttons[i] = button
		buttonWords[i] = word(at + 72)
	}
	sceneBody, err := r.Chunk()
	if err != nil {
		return nil, err
	}
	scene, err := DecodeSavedSceneWithLayout(sceneBody, 0, nodes, layout)
	if err != nil {
		return nil, err
	}
	if err := r.Finish(); err != nil {
		return nil, err
	}
	state := MessageWindow{
		Text:    text,
		Visible: word(4) != 0,
		Hidden:  word(8) != 0,
		Position: [2]int32{
			int32(word(12)), int32(word(16)),
		},
		Size: [2]int32{int32(word(20)), int32(word(24))},
		SwitchPositions: [2][2]int32{
			{int32(word(switchAt + 8)), int32(word(switchAt + 12))},
			{int32(word(switchAt)), int32(word(switchAt + 4))},
		},
		CursorMode:     half(28),
		CursorOffset:   [2]int16{int16(half(30)), int16(half(32))},
		PositionSwitch: word(switchAt+16) != 0,
		Object:         *NewSceneObject(),
		Buttons:        buttons,
		PressedButton:  -1,
		SwitchState:    word(switchAt + 20),
	}
	if textV1SceneV1 {
		logicalSize = scene.LogicalSize
	}
	return &SavedWindow{
		State:       state,
		LogicalSize: logicalSize,
		ButtonWords: buttonWords,
		SwitchState: word(switchAt + 20),
		Scene:       *scene,
	}, nil
}

// EncodeWindowWithLayout 对应 Rust window::encode_with_layout
// （窗口写入器 0x14005d050：由窗口与其场景写出上面解码的记录）。
func EncodeWindowWithLayout(window *SavedWindow, layout SnapshotLayout) ([]byte, error) {
	state := &window.State
	textV1SceneV1 := layout.TextVersion() == 1
	narrow := layout.OldTables()
	if narrow {
		bad := state.Text >= 8
		for i := 16; i < WindowButtons; i++ {
			bad = bad || state.Buttons[i] != (WindowButton{})
		}
		for i := 16; i < WindowButtons; i++ {
			bad = bad || window.ButtonWords[i] != 0
		}
		if bad {
			return nil, fmt.Errorf("window v1/v2 supports only eight texts and sixteen buttons")
		}
	}
	switchAt, count := 2472, 32
	rawLen := 2496
	if narrow {
		switchAt, count = 1256, 16
		rawLen = 1280
	}
	raw := make([]byte, rawLen)
	word := func(at int, value uint32) {
		raw[at] = byte(value)
		raw[at+1] = byte(value >> 8)
		raw[at+2] = byte(value >> 16)
		raw[at+3] = byte(value >> 24)
	}
	word(0, uint32(state.Text))
	word(4, boolWord(state.Visible))
	word(8, boolWord(state.Hidden))
	word(12, uint32(state.Position[0]))
	word(16, uint32(state.Position[1]))
	word(20, uint32(state.Size[0]))
	word(24, uint32(state.Size[1]))
	word(switchAt, uint32(state.SwitchPositions[1][0]))
	word(switchAt+4, uint32(state.SwitchPositions[1][1]))
	word(switchAt+8, uint32(state.SwitchPositions[0][0]))
	word(switchAt+12, uint32(state.SwitchPositions[0][1]))
	word(switchAt+16, boolWord(state.PositionSwitch))
	word(switchAt+20, window.SwitchState)
	for i := 0; i < count; i++ {
		at := 40 + 76*i
		word(at, boolWord(state.Buttons[i].Enabled))
		word(at+72, window.ButtonWords[i])
	}
	half := func(at int, value uint16) {
		raw[at] = byte(value)
		raw[at+1] = byte(value >> 8)
	}
	half(28, state.CursorMode)
	half(30, uint16(state.CursorOffset[0]))
	half(32, uint16(state.CursorOffset[1]))
	for i := 0; i < count; i++ {
		at := 40 + 76*i
		button := &state.Buttons[i]
		for s := 0; s < ButtonStates; s++ {
			for n := 0; n < 6; n++ {
				half(at+4+12*s+2*n, button.States[s][n])
			}
		}
		for n := 0; n < 4; n++ {
			half(at+64+2*n, button.Hit[n])
		}
	}
	out := []byte{byte(state.Text), byte(state.Text >> 8)}
	version := windowVersion(layout)
	out = append(out, byte(version), byte(version>>8))
	if !textV1SceneV1 {
		for _, size := range window.LogicalSize {
			out = append(out, byte(size), byte(size>>8), byte(size>>16), byte(size>>24))
		}
	}
	out = append(out, raw...)
	scene, err := window.Scene.EncodeWithLayout(layout)
	if err != nil {
		return nil, err
	}
	n := uint32(len(scene))
	out = append(out, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
	out = append(out, scene...)
	return out, nil
}
