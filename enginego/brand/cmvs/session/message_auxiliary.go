// 对应 Rust render/message/auxiliary.rs、auxiliary_layout.rs、auxiliary_measure.rs、
// auxiliary_motion.rs（辅助文本对象，引擎 +4328 的 AuxiliaryText）。
//
// 实现范围：辅助文本组状态与字库图集（atlas）几何、0x238b 排版、0x2390 测量、
// 0x14002f120 字节测量、font-cell 版测量（见 message_font_cells.go 的
// layoutFontCells/measureFontCells）、图集单元挂接（attach_glyphs）、位置滑动
// （0x239c/0x239f 与逐帧插值）、以及 0x2383/0x239d 的场景对象联动。
//
// 与其它 Go 文件的边界：
//   - 本文件定义 auxText2/auxGlyph2/auxGlyphAtlas2 等全部辅助文本类型；
//   - font_cells.rs 移植在 message_font_cells.go，通过本文件的 word/lineBreak 访问；
//   - 不改 message.go 既有的 auxText（旧 CMVS 辅助组），两者并存。
//
// 命名：本文件符号统一加 auxText2 / auxGlyph2 / auxMotion2 前缀。
package session

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/cmvs/format"
)

// auxText2MaxPayload 对应 Rust cmvs-core 的 MAX_PAYLOAD（64 MiB）。
const auxText2MaxPayload = 64 << 20

// auxGlyph2 对应 AuxiliaryGlyph：排版后的字形描述 + 图集单元分配。
type auxGlyph2 struct {
	face          []byte
	revisionAlpha bool
	code          uint16
	position      [2]int32
	size          uint32
	colors        [2]uint32
	gradient      uint32
	outline       [2]uint32
	cell          uint16
	layer         uint32
}

// auxGlyphAtlas2 对应 AuxiliaryGlyphAtlas：逻辑字形纹理的分配几何。
type auxGlyphAtlas2 struct {
	capacity         uint32
	cellSide         uint32
	textureSize      [2]uint32
	gridSide         uint32
	cellsPerPage     uint32
	initialClearTile []byte // RGBA
}

// auxPositionMotion2 对应 PositionMotion。
type auxPositionMotion2 struct {
	mode     uint32
	base     [2]uint32
	target   [2]uint32
	duration uint32
	start    uint32
	extra    uint32
}

// auxTextLayout2 对应 auxiliary_layout.rs 的 TextLayout。
type auxTextLayout2 struct {
	glyphs           []auxGlyph2
	pen              [2]float32
	lineBreakScratch [2]uint32
	hasScratch       bool
}

// auxText2 对应 AuxiliaryText：组状态、排版属性、字形列表与自有图集。
type auxText2 struct {
	face          []byte
	revisionAlpha bool
	// words 复刻原版按字节偏移索引的字段表（BTreeMap<u16,u32>）。
	words map[uint16]uint32
	// glyphs 按排版顺序。
	glyphs []auxGlyph2
	// attached 是图集对象列表：已挂接字形记录的下标，最旧在前。
	attached []int
	// cells 是已占用的图集单元；只有图集创建会清空。
	cells map[uint16]bool
	// atlasRegions 按单元记录区域，已清掉的记录会泄漏单元号但不再绘制。
	atlasRegions map[uint16][4]uint32
	atlas        auxGlyphAtlas2
	// object 是自有图集场景对象（不是场景槽）。
	object *sceneObject
	// secondaryImage 是随字形图集采样的第二纹理（0x2397）。
	secondaryImage *format.Image
	// associatedScene 是被一起移动的非自有场景槽；-1 表示没有。
	associatedScene int32
	// lineBreak 是可选的禁则规则（0x23b8）。
	lineBreak        *fontCellLineBreakRules
	lineBreakScratch [2]uint32
	motion           *auxPositionMotion2
}

// newAuxGlyphAtlas2 对应 AuxiliaryGlyphAtlas::new（0x14002e325..）。
func newAuxGlyphAtlas2(glyphSize, capacity uint32, screen [2]uint32) (auxGlyphAtlas2, error) {
	fail := fmt.Errorf("auxiliary glyph atlas exceeds supported allocation geometry")
	if int32(glyphSize) < 0 || screen[0] == 0 {
		return auxGlyphAtlas2{}, fail
	}
	// 照抄原版先乘后除的表达式（uint32 回绕语义与 Rust wrapping 相同）。
	cellSide := glyphSize*screen[0]/screen[0] + 6
	if capacity == 0 {
		capacity = 512
	}
	side := uint32(512)
	if capacity > 64 {
		side = 1024
	}
	gridSide := side / cellSide
	if gridSide == 0 {
		return auxGlyphAtlas2{}, fail
	}
	cellsPerPage := gridSide * gridSide
	pages := capacity / cellsPerPage
	if capacity%cellsPerPage != 0 {
		pages++
	}
	height := pages * side
	if height/side != pages {
		return auxGlyphAtlas2{}, fail
	}
	if uint64(side)*uint64(height)*4 > auxText2MaxPayload {
		return auxGlyphAtlas2{}, fail
	}
	tileBytes := int(cellSide) * int(cellSide) * 4
	return auxGlyphAtlas2{
		capacity:         capacity,
		cellSide:         cellSide,
		textureSize:      [2]uint32{side, height},
		gridSide:         gridSide,
		cellsPerPage:     cellsPerPage,
		initialClearTile: make([]byte, tileBytes),
	}, nil
}

// newAuxText2 对应 AuxiliaryText::new（0x2380 创建）。
func newAuxText2(glyphSize, capacity uint32, screen [2]uint32) (*auxText2, error) {
	atlas, err := newAuxGlyphAtlas2(glyphSize, capacity, screen)
	if err != nil {
		return nil, err
	}
	words := make(map[uint16]uint32)
	for at := uint16(8); at < 184; at += 4 {
		words[at] = 0
	}
	for at := uint16(192); at < 340; at += 4 {
		words[at] = 0
	}
	for _, kv := range [][2]uint32{
		{40, math.Float32bits(float32(screen[0]))},
		{44, math.Float32bits(float32(screen[1]))},
		{48, glyphSize},
		{124, 0},
		{128, 1},
		{132, 0xffffff},
		{136, 0xffffff},
		{140, 2},
		{148, 0},
		{168, 1},
		{172, 1},
		{192, 0},
		{196, 148},
		{200, 0},
		{204, 12},
		{208, 0},
		{340, atlas.capacity},
		{368, 0},
		{404, atlas.gridSide},
		{408, atlas.gridSide},
		{412, atlas.cellsPerPage},
		{1440, atlas.textureSize[0]},
	} {
		words[uint16(kv[0])] = kv[1]
	}
	for i := 0; i < 6; i++ {
		words[uint16(344+4*i)] = screen[i%2]
	}
	draw := newDrawState()
	draw.Words[0] = 5
	draw.Words[2], draw.Words[3], draw.Words[4], draw.Words[5] = 0, 0, 4, 4
	draw.Words[10] = 1
	obj := newSceneObject()
	obj.Draw = draw
	obj.LogicalSize = screen
	return &auxText2{
		face:            append([]byte{}, []byte("MS Gothic")...),
		words:           words,
		cells:           make(map[uint16]bool),
		atlasRegions:    make(map[uint16][4]uint32),
		atlas:           atlas,
		object:          obj,
		associatedScene: -1,
	}, nil
}

// ---------------- 字段访问 ----------------

func (a *auxText2) word(at uint16) uint32 { return a.words[at] }

// wordValue 是 font_cells 移植使用的别名（保持 Option 语义的默认 0）。
func (a *auxText2) wordValue(at uint16) uint32 { return a.words[at] }

func (a *auxText2) wordOption(at uint16) (uint32, bool) {
	v, ok := a.words[at]
	return v, ok
}

func (a *auxText2) setWord(at uint16, v uint32) { a.words[at] = v }

func (a *auxText2) lineBreakScratchValue() [2]uint32 { return a.lineBreakScratch }

func (a *auxText2) motionValue() *auxPositionMotion2 { return a.motion }

// setPosition 对应 0x14002e5d0：位置按显示/逻辑宽缩放写进图集 draw 状态。
func (a *auxText2) setPosition(x, y uint32) {
	width := fontCellFloat32FromBits(a.words[352])
	logicalWidth := fontCellFloat32FromBits(a.words[360])
	xf := float32(int32(x))
	yf := float32(int32(y))
	a.words[8] = math.Float32bits(xf)
	a.words[12] = math.Float32bits(yf)
	draw := a.object.Draw
	if draw == nil {
		return
	}
	draw.Words[11] = math.Float32bits(width * xf / logicalWidth)
	draw.Words[12] = math.Float32bits(width * yf / logicalWidth)
	draw.Words[13] = 0
}

// setLayout 对应 0x14002e6e0：四个有符号布局参数按 f32 存，并重复前两个到 +176/+180。
func (a *auxText2) setLayout(args [4]uint32) {
	offsets := []uint16{16, 20, 24, 28, 176, 180}
	values := []uint32{args[0], args[1], args[2], args[3], args[0], args[1]}
	for i, at := range offsets {
		a.words[at] = math.Float32bits(float32(int32(values[i])))
	}
}

// setTextParameters 对应 0x14002e730：字号为非正整数、浮点参数为负时保持原值。
func (a *auxText2) setTextParameters(size, first, second uint32) {
	if int32(size) > 0 {
		a.words[48] = size
	}
	for _, kv := range [][2]uint32{{52, first}, {56, second}} {
		if int32(kv[1]) >= 0 {
			a.words[uint16(kv[0])] = math.Float32bits(float32(int32(kv[1])))
		}
	}
}

// setColors 对应 0x14002e7e0：高字节非零表示保持，不是 alpha。
func (a *auxText2) setColors(first, second uint32) {
	for _, kv := range [][2]uint32{{132, first}, {136, second}} {
		if kv[1]&0xff000000 == 0 {
			a.words[uint16(kv[0])] = kv[1]
		}
	}
}

func (a *auxText2) setField148(value uint32) { a.words[148] = value }
func (a *auxText2) setField140(value uint32) { a.words[140] = value }
func (a *auxText2) setField144(value uint32) { a.words[144] = value }

// setLayer 对应 0x14002e870：同时写字段 +172 与图集 draw 层级。
func (a *auxText2) setLayer(value uint32) {
	a.words[172] = value
	if a.object.Draw != nil {
		a.object.Draw.Words[10] = value
	}
}

// clearContent 对应 0x14002e8e0：销毁挂接对象与字形记录，保留图集单元表。
func (a *auxText2) clearContent() {
	a.object.Children = make(map[uint16]*sceneObject)
	a.glyphs = nil
	a.attached = nil
	a.atlasRegions = make(map[uint16][4]uint32)
	a.words[176] = a.words[16]
	a.words[180] = a.words[20]
}

// setCursor 对应 0x14002e800。
func (a *auxText2) setCursor(x, y uint32) {
	a.words[176] = math.Float32bits(float32(int32(x)))
	a.words[180] = math.Float32bits(float32(int32(y)))
}

// stopMotion 对应 0x14002eb00：只清运动标志。
func (a *auxText2) stopMotion() {
	a.words[368] = 0
	a.motion = nil
}

// attachedGlyphs 返回已挂接的字形记录。
func (a *auxText2) attachedGlyphs() []auxGlyph2 {
	out := make([]auxGlyph2, 0, len(a.attached))
	for _, i := range a.attached {
		out = append(out, a.glyphs[i])
	}
	return out
}

// setBounds 对应 0x14002e880：四个有符号整数按 f32 存。
func (a *auxText2) setBounds(args [4]uint32) {
	for i, at := range []uint16{32, 36, 40, 44} {
		a.words[at] = math.Float32bits(float32(int32(args[i])))
	}
}

// setPositionBounds 对应 0x14002e8c0：原样存四个有符号界。
func (a *auxText2) setPositionBounds(args [4]uint32) {
	for i, at := range []uint16{152, 156, 160, 164} {
		a.words[at] = args[i]
	}
}

// position 对应 0x14002e6d0：CVTTSS2SI，含整数不定值。
func (a *auxText2) position() [2]uint32 {
	return [2]uint32{
		auxText2TruncateBits(fontCellFloat32FromBits(a.words[8])),
		auxText2TruncateBits(fontCellFloat32FromBits(a.words[12])),
	}
}

func auxText2TruncateBits(v float32) uint32 {
	if v >= -2147483648.0 && v < 2147483648.0 {
		return uint32(int32(v))
	}
	return 0x80000000
}

// clampPosition 对应 0x14002eaa0：先 max 后 min 的顺序夹取，界反了也照原样。
func (a *auxText2) clampPosition(x, y uint32) [2]uint32 {
	clamp := func(v uint32, lo, hi uint16) uint32 {
		r := int32(v)
		if l := int32(a.words[lo]); l > r {
			r = l
		}
		if h := int32(a.words[hi]); h < r {
			r = h
		}
		return uint32(r)
	}
	return [2]uint32{clamp(x, 152, 156), clamp(y, 160, 164)}
}

// startMotion 对应 0x14002e920。
func (a *auxText2) startMotion(m auxPositionMotion2) {
	for _, kv := range [][2]uint32{
		{368, 1},
		{372, m.mode},
		{376, m.base[0]},
		{380, m.base[1]},
		{384, m.target[0]},
		{388, m.target[1]},
		{392, m.extra},
		{396, m.duration},
		{400, m.start},
	} {
		a.words[uint16(kv[0])] = kv[1]
	}
	a.motion = &m
}

// commitMotionPosition 对应 0x14002e9d0 的落位部分。
func (a *auxText2) commitMotionPosition(position [2]uint32, active bool) {
	a.setPosition(position[0], position[1])
	if active {
		a.words[368] = 1
	} else {
		a.words[368] = 0
		a.motion = nil
	}
}

// ---------------- 排版（auxiliary_layout.rs 的 0x238b） ----------------

// layout 对应 0x14002f3e0（a3=-1 的唯一调用）。
func (a *auxText2) layout(enc fontCellEncoding, text []byte) (auxTextLayout2, error) {
	byteAt := func(i int) byte {
		if i < len(text) {
			return text[i]
		}
		return 0
	}
	size := a.words[48]
	sizeF := float32(int32(size))
	gradient := uint32(0)
	if v := a.words[148]; v >= 1 && v <= 3 {
		gradient = v
	}
	template := auxGlyph2{
		face:          append([]byte{}, a.face...),
		revisionAlpha: a.revisionAlpha,
		size:          size,
		colors:        [2]uint32{a.words[132], a.words[136]},
		gradient:      gradient,
		outline:       [2]uint32{a.words[140], a.words[144]},
	}
	noBreak := a.words[128] != 0
	noBreakCodes := enc.noBreakCodes()
	x := a.floatAt(176)
	y := a.floatAt(180)
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() && noBreak {
		spacing := a.floatAt(52)
		p, err := fontCellPlanTextBreaks(text, fontCellScanOptions{
			Encoding:              enc,
			UncheckedPairs:        true,
			AuxiliaryEscapeBounds: true,
			UnknownEscapeErr:      "unknown auxiliary text escape loops forever",
		}, x, a.floatAt(16), a.limit(), func(code uint16, isWide, inRuby bool) (float32, error) {
			var adv float32
			switch {
			case inRuby:
				adv = sizeF
			case !isWide:
				adv = sizeF * 0.5
			case code == enc.voicedMark():
				adv = sizeF*0.5 - sizeF/5.0
			default:
				adv = sizeF
			}
			return adv + spacing, nil
		})
		if err != nil {
			return auxTextLayout2{}, err
		}
		plan = p
	}
	line := uint32(0)
	var glyphs []auxGlyph2
	wrap := func(x, y *float32, line *uint32) error {
		*line = *line + 1
		if *line >= 32 {
			return fmt.Errorf("auxiliary text exceeds the 32 cleared ruby-line flags")
		}
		if a.words[200] != 0 {
			*y += float32(int32(a.words[204]))
		}
		*x = a.floatAt(16)
		*y += sizeF + a.floatAt(56)
		return nil
	}
	truncate := func(v float32) int32 {
		if v >= -2147483648.0 && v < 2147483648.0 {
			return int32(v)
		}
		return -2147483648
	}
	i := 0
	for byteAt(i) != 0 {
		tokenOffset := i
		first := byteAt(i)
		if first == '\\' {
			next := byteAt(i + 1)
			switch next {
			case 'c', 't':
				i += 2
			case 'n':
				x = a.floatAt(16)
				y += sizeF + a.floatAt(56)
				i += 2
			case 'w':
				i += 3
			default:
				return auxTextLayout2{}, fmt.Errorf("unknown auxiliary text escape loops forever")
			}
			if i > len(text) {
				return auxTextLayout2{}, fmt.Errorf("auxiliary text escape reads past the terminator")
			}
			continue
		}
		if first == '{' {
			i++
			for {
				charOffset := i
				b := byteAt(i)
				if b == 0 {
					return auxTextLayout2{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				code, n, wide, err := enc.wideAtUnchecked(text, i)
				if err != nil {
					return auxTextLayout2{}, err
				}
				if wide {
					i += n
					shouldWrap := false
					if plan != nil {
						shouldWrap = plan.take(charOffset)
					} else {
						shouldWrap = a.atEdge(x) && !(noBreak && noBreakCodes[code])
					}
					if shouldWrap {
						if err := wrap(&x, &y, &line); err != nil {
							return auxTextLayout2{}, err
						}
					}
					glyphs = append(glyphs, auxGlyph2{
						code:     code,
						position: [2]int32{truncate(x), truncate(y)},
						face:     template.face,
						size:     template.size,
						colors:   template.colors,
						gradient: template.gradient,
						outline:  template.outline,
					})
					x += sizeF + a.floatAt(52)
				} else {
					i++
					if b == '/' {
						break
					}
				}
			}
			for {
				b := byteAt(i)
				if b == 0 {
					return auxTextLayout2{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				_, n, wide, err := enc.wideAtUnchecked(text, i)
				if err != nil {
					return auxTextLayout2{}, err
				}
				if wide {
					i += n
				} else {
					i++
					if b == '}' {
						break
					}
				}
			}
			continue
		}
		code, n, wide, err := enc.wideAtUnchecked(text, i)
		if err != nil {
			return auxTextLayout2{}, err
		}
		if !wide {
			code = uint16(int16(int8(first)))
			n = 1
		}
		i += n
		shouldWrap := false
		if plan != nil {
			shouldWrap = plan.take(tokenOffset)
		} else {
			shouldWrap = a.atEdge(x) && !(noBreak && noBreakCodes[code])
		}
		if shouldWrap {
			if err := wrap(&x, &y, &line); err != nil {
				return auxTextLayout2{}, err
			}
		}
		position := [2]int32{truncate(x), truncate(y)}
		if !wide {
			// 旧输出例程的宽度操作数未定义；用配套测量例程的半步进。
			x += sizeF*0.5 + a.floatAt(52)
		} else if code == enc.voicedMark() {
			position[0] = int32(uint32(position[0]) - size/5)
			x += (sizeF*0.5 - sizeF/5.0) + a.floatAt(52)
		} else {
			x += sizeF + a.floatAt(52)
		}
		glyphs = append(glyphs, auxGlyph2{
			code:     code,
			position: position,
			face:     template.face,
			size:     template.size,
			colors:   template.colors,
			gradient: template.gradient,
			outline:  template.outline,
		})
	}
	return auxTextLayout2{glyphs: glyphs, pen: [2]float32{x, y}}, nil
}

func (a *auxText2) floatAt(at uint16) float32 {
	return fontCellFloat32FromBits(a.words[at])
}

func (a *auxText2) limit() float32 {
	size := float32(int32(a.words[48]))
	return (a.floatAt(16) + a.floatAt(24)) - (size + a.floatAt(52))
}

func (a *auxText2) atEdge(x float32) bool { return x >= a.limit() }

// appendGlyphs 提交一次根版排版结果（auxiliary_layout.rs 的 append）。
func (a *auxText2) appendGlyphs(layout auxTextLayout2) {
	if layout.hasScratch {
		a.lineBreakScratch = layout.lineBreakScratch
	}
	for at := uint16(212); at < 340; at += 4 {
		a.words[at] = 0
	}
	a.words[176] = math.Float32bits(layout.pen[0])
	a.words[180] = math.Float32bits(layout.pen[1])
	a.glyphs = append(a.glyphs, layout.glyphs...)
}

// appendLayout 是 font_cells.rs 的 auxiliary_text 路径使用的提交入口。
func (a *auxText2) appendLayout(layout auxTextLayout2) { a.appendGlyphs(layout) }

// measure 对应 0x14002f120：返回 [行数, 最宽行, 末行]，宽度按编码字节数。
func (a *auxText2) measure(enc fontCellEncoding, text []byte) ([3]uint32, error) {
	byteAt := func(i int) byte {
		if i < len(text) {
			return text[i]
		}
		return 0
	}
	sizeF := float32(int32(a.words[48]))
	noBreak := a.words[128] != 0
	x := a.floatAt(176)
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() && noBreak {
		spacing := a.floatAt(52)
		p, err := fontCellPlanTextBreaks(text, fontCellScanOptions{
			Encoding:              enc,
			AtomicRuby:            true,
			UncheckedPairs:        true,
			AuxiliaryEscapeBounds: true,
			UnknownEscapeErr:      "unknown auxiliary text escape",
		}, x, a.floatAt(16), a.limit(), func(_ uint16, isWide, inRuby bool) (float32, error) {
			adv := sizeF * 0.5
			if isWide || inRuby {
				adv = sizeF
			}
			return adv + spacing, nil
		})
		if err != nil {
			return [3]uint32{}, err
		}
		plan = p
	}
	var columns, lines, widest uint32
	i := 0
	for byteAt(i) != 0 {
		tokenOffset := i
		first := byteAt(i)
		if first == '\\' {
			switch byteAt(i + 1) {
			case 'c', 't':
				i += 2
			case 'n':
				x = a.floatAt(16)
				i += 2
				columns = 0
				lines++
			case 'w':
				i += 3
			default:
				i = len(text) + 1
			}
			if i > len(text) {
				return [3]uint32{}, fmt.Errorf("auxiliary text escape reads past the terminator")
			}
			continue
		}
		if first == '{' {
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = a.atEdge(x)
			}
			if shouldWrap {
				x = a.floatAt(16)
				lines++
				columns = 0
			}
			if lines >= 22 {
				return [3]uint32{}, fmt.Errorf("measured ruby line overwrites the caller's stack frame")
			}
			i++
			for {
				b := byteAt(i)
				if b == 0 {
					return [3]uint32{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				_, n, wide, err := enc.wideAtUnchecked(text, i)
				if err != nil {
					return [3]uint32{}, err
				}
				if wide {
					columns += 2
					i += n
					x += sizeF + a.floatAt(52)
					if columns > widest {
						widest = columns
					}
				} else {
					i++
					if b == '/' {
						break
					}
				}
			}
			for {
				b := byteAt(i)
				if b == 0 {
					return [3]uint32{}, fmt.Errorf("unterminated auxiliary ruby group")
				}
				_, n, wide, err := enc.wideAtUnchecked(text, i)
				if err != nil {
					return [3]uint32{}, err
				}
				if wide {
					i += n
				} else {
					i++
					if b == '}' {
						break
					}
				}
			}
			continue
		}
		code, n, wide, err := enc.wideAtUnchecked(text, i)
		if err != nil {
			return [3]uint32{}, err
		}
		if wide {
			i += n
			advance := sizeF + a.floatAt(52)
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = x >= (a.floatAt(16)+a.floatAt(24))-advance && !(noBreak && enc.noBreakCodes()[code])
			}
			if shouldWrap {
				columns = 0
				lines++
				x = a.floatAt(16)
			}
			columns += 2
			x += advance
		} else {
			i++
			shouldWrap := false
			if plan != nil {
				shouldWrap = plan.take(tokenOffset)
			} else {
				shouldWrap = x >= (a.floatAt(16)+a.floatAt(24))-(a.floatAt(52)+sizeF)
			}
			if shouldWrap {
				x = a.floatAt(16)
				lines++
				columns = 0
			}
			columns++
			x += sizeF*0.5 + a.floatAt(52)
		}
		if columns > widest {
			widest = columns
		}
	}
	return [3]uint32{lines + 1, widest, columns}, nil
}

// auxMeasureCursor2 对应 auxiliary_measure.rs 的 Cursor。
type auxMeasureCursor2 struct {
	encoding fontCellEncoding
	group    *auxText2
	x        float32
	lines    uint32
	count    float32
	widest   float32
	scratch  [2]uint32
}

func (cur *auxMeasureCursor2) wrap(code uint16, simple bool) error {
	wrapped, err := cur.group.wrapsFontCells(cur.encoding, cur.x, code, simple, &cur.scratch)
	if err != nil {
		return err
	}
	if wrapped {
		cur.lines++
		if cur.lines >= 32 {
			return fmt.Errorf("auxiliary measurement exceeds the 32 cleared ruby-line flags")
		}
		cur.x = cur.group.floatFontCells(16)
		// 无扩展规则时自动折行保留旧计数。
		if cur.group.lineBreak != nil {
			cur.count = 0
			cur.scratch = [2]uint32{}
		}
	}
	return nil
}

func (cur *auxMeasureCursor2) wrapPlanned(plan *fontCellBreakPlan, offset int, code uint16) error {
	if cur.group.applyPlannedWrapFontCells(plan, offset, cur.x, code, &cur.scratch) {
		cur.lines++
		if cur.lines >= 32 {
			return fmt.Errorf("auxiliary measurement exceeds the 32 cleared ruby-line flags")
		}
		cur.x = cur.group.floatFontCells(16)
		if cur.group.lineBreak != nil {
			cur.count = 0
			cur.scratch = [2]uint32{}
		}
	}
	return nil
}

func (cur *auxMeasureCursor2) add(advance, count float32) {
	cur.x += advance
	cur.count += count
	if cur.count > cur.widest {
		cur.widest = cur.count
	}
}

// measureFontCells 对应 auxiliary_measure.rs 的 0x23b9/0x23bb：
// pixels 为真时按像素宽计数，否则按字节/列计数。
func (a *auxText2) measureFontCells(
	enc fontCellEncoding,
	bytes []byte,
	pixels, proportional bool,
	metrics fontCellMetrics,
) ([3]uint32, [2]uint32, error) {
	size := a.wordValue(48)
	spacing := a.floatFontCells(52)
	width := func(code uint16) (float32, error) {
		display := a.wordValue(352)
		logical := a.wordValue(360)
		if display == 0 || logical == 0 || display > math.MaxInt32 {
			return 0, fmt.Errorf("invalid auxiliary measurement scale")
		}
		rasterSize := display * size / logical
		var measured uint32
		if proportional {
			if metrics == nil {
				return 0, fmt.Errorf("proportional text requires a font metrics backend")
			}
			m, err := metrics.AdvanceWidth(a.face, code, rasterSize, false)
			if err != nil {
				return 0, err
			}
			measured = m
		} else if enc.isWideCode(code) {
			measured = rasterSize
		} else {
			if metrics == nil {
				return 0, fmt.Errorf("pixel text measurement requires a font metrics backend")
			}
			m, err := metrics.InkWidth(a.face, code, rasterSize)
			if err != nil {
				return 0, err
			}
			measured = m
		}
		if measured > math.MaxInt16 {
			return 0, fmt.Errorf("auxiliary font width exceeds the native signed word")
		}
		if display == logical {
			return float32(int32(measured)), nil
		}
		product := int32(logical) * int32(measured)
		divisor := int32(display)
		q := product / divisor
		if product%divisor != 0 {
			q++
		}
		return float32(q), nil
	}
	state := &auxMeasureCursor2{encoding: enc, group: a, x: a.floatFontCells(176)}
	var plan *fontCellBreakPlan
	if enc.usesExtendedKinsoku() && a.wordValue(128) != 0 {
		p, err := fontCellPlanTextBreaks(bytes, fontCellScanOptions{
			Encoding:         enc,
			Rules:            a.lineBreak,
			AtomicRuby:       true,
			LiteralEscapes:   true,
			UnknownEscapeErr: "unknown or truncated auxiliary measurement escape",
		}, state.x, a.floatFontCells(16), a.limitFontCells(), func(code uint16, isWide, inRuby bool) (float32, error) {
			if pixels {
				w, err := width(code)
				if err != nil {
					return 0, err
				}
				return w + spacing, nil
			}
			var advance float32
			if isWide || inRuby {
				advance = float32(int32(size))
			} else {
				advance = float32(size >> 1)
			}
			return advance + spacing, nil
		})
		if err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		plan = p
	}
	add := func(code uint16, wide bool) error {
		if pixels {
			advance, err := width(code)
			if err != nil {
				return err
			}
			advance += spacing
			state.add(advance, advance)
			return nil
		}
		var advance, count float32
		if wide {
			advance = float32(int32(size))
			count = 2
		} else {
			advance = float32(size >> 1)
			count = 1
		}
		state.add(advance+spacing, count)
		return nil
	}
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		first := bytes[i]
		tokenOffset := i
		if first == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			switch next {
			case '"', '%', '@', '{', '}':
				code := next
				if next == '@' {
					code = '\\'
				}
				if plan != nil {
					if err := state.wrapPlanned(plan, tokenOffset, uint16(code)); err != nil {
						return [3]uint32{}, [2]uint32{}, err
					}
				} else if err := state.wrap(uint16(code), true); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
				if err := add(uint16(code), false); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
				i += 2
			case 'n':
				state.x = a.floatFontCells(16)
				state.lines++
				state.count = 0
				state.scratch = [2]uint32{}
				i += 2
			case 'c', 't':
				i += 2
			case 'w':
				if i+2 < len(bytes) && bytes[i+2] != 0 {
					i += 3
				} else {
					return [3]uint32{}, [2]uint32{}, fmt.Errorf("unknown or truncated auxiliary measurement escape")
				}
			default:
				return [3]uint32{}, [2]uint32{}, fmt.Errorf("unknown or truncated auxiliary measurement escape")
			}
			continue
		}
		if first == '{' {
			group, err := fontCellParseGroup(enc, bytes, i+1)
			if err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
			if plan != nil {
				if err := state.wrapPlanned(plan, tokenOffset, 0); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			} else if err := state.wrap(0, true); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
			for _, item := range group.Base {
				if item < 0 {
					continue
				}
				if err := add(uint16(item), true); err != nil {
					return [3]uint32{}, [2]uint32{}, err
				}
			}
			i = group.End
			continue
		}
		code, length, wide, err := enc.wideAt(bytes, i, "truncated double-byte auxiliary character")
		if err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		if wide {
			i += length
		} else {
			code = uint16(int16(int8(first)))
			i++
		}
		if plan != nil {
			if err := state.wrapPlanned(plan, tokenOffset, code); err != nil {
				return [3]uint32{}, [2]uint32{}, err
			}
		} else if err := state.wrap(code, !wide); err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
		if err := add(code, wide); err != nil {
			return [3]uint32{}, [2]uint32{}, err
		}
	}
	truncate := func(value float32) uint32 {
		if value >= -2147483648.0 && value < 2147483648.0 {
			return uint32(int32(value))
		}
		return 0x80000000
	}
	return [3]uint32{truncate(state.widest), state.lines + 1, truncate(state.count)}, state.scratch, nil
}

// ---------------- 图集挂接 ----------------

// attachGlyphs 对应 0x14002edb0 的字形部分。
func (a *auxText2) attachGlyphs() error {
	if len(a.glyphs) == 0 {
		return nil
	}
	left, top := a.floatAt(32), a.floatAt(36)
	width, height := a.floatAt(40), a.floatAt(44)
	right, bottom := left+width, top+height
	origin := [2]float32{a.floatAt(8), a.floatAt(12)}
	for index := 0; index < len(a.glyphs); index++ {
		glyph := &a.glyphs[index]
		x := float32(glyph.position[0]) + origin[0]
		y := float32(glyph.position[1]) + origin[1]
		size := float32(int32(glyph.size))
		outside := x-2.0 > right || left > x+size+2.0 || y-2.0 > bottom || top > y+size+2.0
		if outside {
			if glyph.cell != 0 {
				kept := a.attached[:0]
				for _, i := range a.attached {
					if i != index {
						kept = append(kept, i)
					}
				}
				a.attached = kept
				delete(a.cells, glyph.cell)
				delete(a.atlasRegions, glyph.cell)
				glyph.cell = 0
			}
		} else if glyph.cell == 0 {
			var found uint16
			for cell := uint16(1); cell < 1024; cell++ {
				if !a.cells[cell] {
					found = cell
					break
				}
			}
			if found == 0 {
				continue // 没有空单元：保持未挂接，下一帧再试。
			}
			region, err := a.checkCell(found, glyph.size)
			if err != nil {
				return err
			}
			a.cells[found] = true
			a.atlasRegions[found] = region
			glyph.cell = found
			glyph.layer = a.words[172]
			a.attached = append(a.attached, index)
		}
	}
	return nil
}

// checkCell 对应 0x14002eb10 的图集几何校验。
func (a *auxText2) checkCell(cell uint16, glyphSize uint32) ([4]uint32, error) {
	logical := a.object.LogicalSize
	if a.words[352] != logical[0] || a.words[356] != logical[1] || a.words[360] != logical[0] {
		return [4]uint32{}, fmt.Errorf("scaled auxiliary glyphs are not verified")
	}
	if a.words[360] == 0 {
		return [4]uint32{}, fmt.Errorf("auxiliary glyph cell lies outside the atlas texture")
	}
	side := a.words[352]*a.words[48]/a.words[360] + 6
	if glyphSize != a.words[48] {
		return [4]uint32{}, fmt.Errorf("auxiliary cached glyph size differs from the current raster size")
	}
	overflow := fmt.Errorf("auxiliary glyph cell lies outside the atlas texture")
	c := uint32(cell)
	x := side * (c % a.atlas.gridSide)
	y := (c / a.atlas.cellsPerPage) * a.atlas.textureSize[0]
	y += side * ((c % a.atlas.cellsPerPage) / a.atlas.gridSide)
	extent := glyphSize + 5
	if extent < glyphSize {
		return [4]uint32{}, overflow
	}
	if x+extent < x || x+extent > a.atlas.textureSize[0] || y+extent < y || y+extent > a.atlas.textureSize[1] {
		return [4]uint32{}, overflow
	}
	for _, old := range a.atlasRegions {
		oldX, oldY, w, h := old[0], old[1], old[2], old[3]
		if x < oldX+w && oldX < x+extent && y < oldY+h && oldY < y+extent {
			return [4]uint32{}, fmt.Errorf("auxiliary atlas write overlaps a live glyph")
		}
	}
	return [4]uint32{x, y, extent, extent}, nil
}

// glyphOrigin 返回图集在单位缩放下的整数屏幕原点。
func (a *auxText2) glyphOrigin() ([2]int32, error) {
	draw := a.object.Draw
	if draw == nil {
		return [2]int32{}, fmt.Errorf("auxiliary atlas has no draw state")
	}
	if draw.Words[18] != math.Float32bits(1) || draw.Words[19] != math.Float32bits(1) ||
		draw.Words[20] != 0 || draw.Words[17] != 255 {
		return [2]int32{}, fmt.Errorf("auxiliary atlas transform or opacity is not verified")
	}
	position := [2]float32{math.Float32frombits(draw.Words[11]), math.Float32frombits(draw.Words[12])}
	for _, v := range position {
		if v != float32(int32(v)) || !(v >= -2147483648.0 && v < 2147483648.0) {
			return [2]int32{}, fmt.Errorf("auxiliary atlas position is not an integral pixel")
		}
	}
	return [2]int32{int32(position[0]), int32(position[1])}, nil
}

// ---------------- 子代理 2：辅助文本分派宿主 ----------------

// auxTextHost2 持有辅助文本组表与滑动时钟，供 0x2383/0x239c/0x239d/0x239f 使用。
type auxTextHost2 struct {
	Texts [auxiliaryTexts]*auxText2
	Clock uint32
	// SceneObjectAt 取关联场景对象；nil 表示场景能力不可用。
	SceneObjectAt func(id int32) *sceneObject
}

func (h *auxTextHost2) group(slot uint32) (*auxText2, error) {
	if slot >= auxiliaryTexts || h.Texts[slot] == nil {
		return nil, fmt.Errorf("auxiliary text group does not exist or outside 0..7")
	}
	return h.Texts[slot], nil
}

// handleAuxiliaryScene 对应 auxiliary.rs 的 0x2383/0x239d。
func (h *auxTextHost2) handleAuxiliaryScene(c *callCtx) (bool, error) {
	slotV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	group, err := h.group(slotV)
	if err != nil {
		return false, err
	}
	if c.cmd == 0x39d {
		raw, err := c.argI(2)
		if err != nil {
			return false, err
		}
		target := int32(-1)
		if raw >= 0 {
			if h.SceneObjectAt == nil || h.SceneObjectAt(raw) == nil {
				return false, fmt.Errorf("associated scene object does not exist or outside 0..255")
			}
			target = raw
		}
		done, err := c.finish(2)
		if err != nil {
			return done, err
		}
		group.associatedScene = target
		return done, nil
	}
	x, err := c.arg(2)
	if err != nil {
		return false, err
	}
	y, err := c.arg(3)
	if err != nil {
		return false, err
	}
	if group.associatedScene >= 0 {
		if h.SceneObjectAt == nil {
			return c.yield() // Unavailable：宿主没有场景能力。
		}
		obj := h.SceneObjectAt(group.associatedScene)
		if obj == nil || obj.Draw == nil {
			return false, fmt.Errorf("associated scene object has no draw state")
		}
		done, err := c.finish(3)
		if err != nil {
			return done, err
		}
		group.setPosition(x, y)
		pos := [2]uint32{
			auxText2SignedToU32(x),
			auxText2SignedToU32(y),
		}
		if obj.Draw.Words[8] != pos[0] || obj.Draw.Words[9] != pos[1] {
			obj.Draw.setPositionRaw(pos)
			c.s.dirty = true
		}
		return done, nil
	}
	done, err := c.finish(3)
	if err != nil {
		return done, err
	}
	group.setPosition(x, y)
	return done, nil
}

func auxText2SignedToU32(v uint32) uint32 {
	f := float32(int32(v))
	if f >= 2147483648.0 {
		return 0x80000000
	}
	return uint32(int32(f))
}

// handleAuxiliaryMotion 对应 auxiliary_motion.rs 的 0x239c/0x239f 启动。
func (h *auxTextHost2) handleAuxiliaryMotion(c *callCtx) (bool, error) {
	count := 4
	if c.cmd != 0x39c {
		count = 6
	}
	var args [6]uint32
	for i := 0; i < count; i++ {
		v, err := c.arg(i + 1)
		if err != nil {
			return false, err
		}
		args[i] = v
	}
	group, err := h.group(args[0])
	if err != nil {
		return false, err
	}
	var mode, extra, duration uint32
	var delta [2]uint32
	if c.cmd == 0x39c {
		mode = 0
		delta = [2]uint32{args[1], args[2]}
		duration = args[3]
	} else {
		mode = args[1]
		delta = [2]uint32{args[2], args[3]}
		extra = args[4]
		duration = args[5]
	}
	if mode > 1 || duration > uint32(1<<31-1) {
		return false, fmt.Errorf("auxiliary motion mode or duration is not verified")
	}
	base := group.position()
	blocked := false
	for axis := 0; axis < 2; axis++ {
		lo, hi := uint16(152+8*axis), uint16(156+8*axis)
		d := int32(delta[axis])
		b := int32(base[axis])
		if (d > 0 && b >= int32(group.words[hi])) || (d < 0 && b <= int32(group.words[lo])) {
			blocked = true
		}
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	if blocked {
		return false, nil
	}
	target := [2]uint32{base[0] + delta[0], base[1] + delta[1]}
	group.startMotion(auxPositionMotion2{
		mode: mode, base: base, target: target,
		duration: duration, start: h.Clock, extra: extra,
	})
	return false, nil
}

// advanceAuxiliaryMotion 对应 auxiliary_motion.rs 的逐帧插值 + 挂接。
func (h *auxTextHost2) advanceAuxiliaryMotion(delta uint32) (bool, error) {
	now := h.Clock + delta
	type update struct {
		slot     int
		position [2]uint32
		active   bool
	}
	var pending [auxiliaryTexts]update
	updates := pending[:0]
	for slot, group := range h.Texts {
		if group == nil || group.motion == nil {
			continue
		}
		motion := group.motion
		if group.associatedScene >= 0 && h.SceneObjectAt != nil {
			if obj := h.SceneObjectAt(group.associatedScene); obj == nil || obj.Draw == nil {
				return false, fmt.Errorf("auxiliary motion associated scene object has no draw state")
			}
		}
		elapsed := now - motion.start
		active := elapsed < motion.duration
		var position [2]uint32
		for i := 0; i < 2; i++ {
			if !active {
				position[i] = motion.target[i]
				continue
			}
			distance := int32(motion.target[i] - motion.base[i])
			var offset int32
			if motion.mode == 0 {
				offset = int32(elapsed*uint32(distance)) / int32(motion.duration)
			} else {
				angle := int32(elapsed*9000) / int32(motion.duration)
				value := math.Sin(float64(angle)/18000.0*math.Pi) * float64(int32(distance*100))
				var integer int32
				if value >= -2147483648.0 && value < 2147483648.0 {
					integer = int32(value)
				} else {
					integer = math.MinInt32
				}
				offset = integer / 100
			}
			position[i] = motion.base[i] + uint32(offset)
		}
		clamped := group.clampPosition(position[0], position[1])
		for i := 0; i < 2; i++ {
			lo, hi := uint16(152+8*i), uint16(156+8*i)
			if int32(position[i]) < int32(group.words[lo]) || int32(position[i]) > int32(group.words[hi]) {
				active = false
			}
		}
		updates = append(updates, update{slot: slot, position: clamped, active: active})
	}
	h.Clock = now
	changed := false
	for _, u := range updates {
		group := h.Texts[u.slot]
		group.commitMotionPosition(u.position, u.active)
		if group.associatedScene >= 0 && h.SceneObjectAt != nil {
			if obj := h.SceneObjectAt(group.associatedScene); obj != nil && obj.Draw != nil {
				pos := group.position()
				if obj.Draw.Words[8] != pos[0] || obj.Draw.Words[9] != pos[1] {
					obj.Draw.setPositionRaw(pos)
					changed = true
				}
			}
		}
	}
	for _, group := range h.Texts {
		if group == nil {
			continue
		}
		if err := group.attachGlyphs(); err != nil {
			return changed, err
		}
	}
	return changed, nil
}
