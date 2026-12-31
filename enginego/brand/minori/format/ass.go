package format

// SubStation Alpha（.ass / ASS v4+）影片字幕解析与时间轴求值。
//
// 只做两件事：
//  1. 把 .ass 文本解析成 AssSubtitle / AssCue；
//  2. 按播放位置查询当前生效的字幕（AssSubtitle.ActiveCues）。
//
// 设计约束：
//   - 只依赖标准库与 x/text，不引入正则或外部解析库。
//   - 只求值渲染必需的少量覆盖标签（\an、\pos、\c/\1c、\fs、\p），
//     其余标签（\fad、\move、\k、\clip 等）在解析阶段整体剥离。
//   - 任何畸形输入都安全跳过，绝不 panic；未知行、未知列、未知标签一律忽略。
//
// 文本编码：UTF-8（自动去 BOM）、UTF-16LE/BE（必须带 BOM）、其余按 GBK 解码。

import (
	"encoding/binary"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// 缺省脚本分辨率。
const (
	defaultPlayResX float32 = 1280.0
	defaultPlayResY float32 = 720.0
)

// 没有 [V4+ Styles] 的 Format: 行时使用的兜底列名。
var defaultStyleColumns = []string{
	"name", "fontname", "fontsize", "primarycolour", "secondarycolour", "outlinecolour",
	"backcolour", "bold", "italic", "underline", "strikeout", "scalex", "scaley",
	"spacing", "angle", "borderstyle", "outline", "shadow", "alignment", "marginl",
	"marginr", "marginv", "encoding",
}

// 没有 [Events] 的 Format: 行时使用的兜底列名。
var defaultEventColumns = []string{
	"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text",
}

// AssAlignment 是 ASS 的对齐方式（Alignment / \an 的 1..=9）。
type AssAlignment int32

const (
	AssBottomLeft   AssAlignment = 1
	AssBottomCenter AssAlignment = 2
	AssBottomRight  AssAlignment = 3
	AssMiddleLeft   AssAlignment = 4
	AssMiddleCenter AssAlignment = 5
	AssMiddleRight  AssAlignment = 6
	AssTopLeft      AssAlignment = 7
	AssTopCenter    AssAlignment = 8
	AssTopRight     AssAlignment = 9
)

// AssAlignmentFromCode 把 ASS 的 1..=9 映射成对齐方式；越界或非法值退回
// BottomCenter（ASS 默认）。
func AssAlignmentFromCode(code int32) AssAlignment {
	switch code {
	case 1:
		return AssBottomLeft
	case 3:
		return AssBottomRight
	case 4:
		return AssMiddleLeft
	case 5:
		return AssMiddleCenter
	case 6:
		return AssMiddleRight
	case 7:
		return AssTopLeft
	case 8:
		return AssTopCenter
	case 9:
		return AssTopRight
	default:
		// 2、非法值、SSA v4 的 10/11（旧式对齐）都退回默认。
		return AssBottomCenter
	}
}

// Code 反向映射回 ASS 的 1..=9 数值。
func (a AssAlignment) Code() int32 { return int32(a) }

// AssCue 是一条字幕事件（Dialogue: 行求值结果）。
type AssCue struct {
	// StartMs 是起始时间（毫秒，含）。
	StartMs uint64
	// EndMs 是结束时间（毫秒，不含）。
	EndMs uint64
	// Text 是已剥离覆盖标签、展开 \N/\n/\h 后的纯文本。
	Text string
	// Alignment 是 style 的 Alignment 被 \an 覆盖后的结果。
	Alignment AssAlignment
	// Pos 是 \pos(x, y) 的绝对位置（脚本坐标系像素）。
	Pos *[2]float32
	// FontSize 是 style 的 Fontsize，可被 \fs 覆盖。
	FontSize *float32
	// Color 是主色，RGBA 归一到 [0,1]；ASS 的 alpha 已反转为 1.0 = 不透明。
	Color [4]float32
	// Layer 是 ASS Layer 列（缺省 0），用于同屏叠放顺序。
	Layer int32
}

// AssSubtitle 是解析后的整份字幕。
type AssSubtitle struct {
	PlayResX float32
	PlayResY float32
	Cues     []AssCue
}

// ParseAssBytes 从原始字节解析：UTF-8（自动去 BOM）、UTF-16LE/BE（带 BOM），
// 否则按 GBK 解码。
func ParseAssBytes(bytes []byte) *AssSubtitle {
	return ParseAss(decodeAssBytes(bytes))
}

// ParseAss 从已解码文本解析；畸形行安全跳过。
func ParseAss(text string) *AssSubtitle {
	p := newAssParser()
	for _, line := range rustLines(text) {
		p.feedLine(line)
	}
	return p.finish()
}

// ActiveCues 返回 positionMs 时刻生效的 cue（start <= position < end），
// 按 Layer 升序稳定排序（同层保持文件顺序）。
func (s *AssSubtitle) ActiveCues(positionMs uint64) []*AssCue {
	active := make([]*AssCue, 0, len(s.Cues))
	for i := range s.Cues {
		cue := &s.Cues[i]
		if cue.StartMs <= positionMs && positionMs < cue.EndMs {
			active = append(active, cue)
		}
	}
	sort.SliceStable(active, func(i, j int) bool { return active[i].Layer < active[j].Layer })
	return active
}

// decodeAssBytes 按 BOM/UTF-8/GBK 的顺序解码字幕文本。
func decodeAssBytes(bytes []byte) string {
	if len(bytes) >= 3 && bytes[0] == 0xEF && bytes[1] == 0xBB && bytes[2] == 0xBF {
		return lossyUTF8(bytes[3:])
	}
	if len(bytes) >= 2 && bytes[0] == 0xFF && bytes[1] == 0xFE {
		return decodeUTF16(bytes[2:], true)
	}
	if len(bytes) >= 2 && bytes[0] == 0xFE && bytes[1] == 0xFF {
		return decodeUTF16(bytes[2:], false)
	}
	if utf8.Valid(bytes) {
		return string(bytes)
	}
	// 不是合法 UTF-8：按 GBK（eden* 简体字幕最可能的编码）尽力解码。
	text, _ := decodeWithErrors(gbkDecoder(), bytes)
	return text
}

// decodeUTF16 解 UTF-16，孤立的代理项按 U+FFFD 处理。
func decodeUTF16(bytes []byte, littleEndian bool) string {
	units := make([]uint16, 0, len(bytes)/2)
	for i := 0; i+2 <= len(bytes); i += 2 {
		if littleEndian {
			units = append(units, binary.LittleEndian.Uint16(bytes[i:]))
		} else {
			units = append(units, binary.BigEndian.Uint16(bytes[i:]))
		}
	}
	return string(utf16.Decode(units))
}

// lossyUTF8 复刻 Rust from_utf8_lossy：每个非法字节换成 U+FFFD。
func lossyUTF8(bytes []byte) string {
	var b strings.Builder
	for len(bytes) > 0 {
		r, size := utf8.DecodeRune(bytes)
		if r == utf8.RuneError && size == 1 {
			b.WriteRune('\uFFFD')
			bytes = bytes[1:]
			continue
		}
		b.WriteRune(r)
		bytes = bytes[size:]
	}
	return b.String()
}

// assSection 是当前解析所在的段落。
type assSection uint8

const (
	assPreamble assSection = iota
	assScriptInfo
	assStyles
	assEvents
)

// assStyleDef 是样式里我们关心的三列。
type assStyleDef struct {
	fontSize  *float32
	color     [4]float32
	alignment AssAlignment
}

// assDefaultStyle 是 ASS 默认样式：白色不透明、底部居中。
func assDefaultStyle() assStyleDef {
	return assStyleDef{color: [4]float32{1, 1, 1, 1}, alignment: AssBottomCenter}
}

// assTextOverrides 是一行 Text 里求出的覆盖项。
type assTextOverrides struct {
	alignment *AssAlignment
	pos       *[2]float32
	color     *[4]float32
	fontSize  *float32
}

// assParser 是解析状态机。
type assParser struct {
	section  assSection
	playResX *float32
	playResY *float32
	styles   []struct {
		name string
		def  assStyleDef
	}
	styleColumns []string
	eventColumns []string
	cues         []AssCue
}

func newAssParser() *assParser {
	return &assParser{
		styleColumns: append([]string(nil), defaultStyleColumns...),
		eventColumns: append([]string(nil), defaultEventColumns...),
		cues:         []AssCue{},
	}
}

func (p *assParser) finish() *AssSubtitle {
	x, y := defaultPlayResX, defaultPlayResY
	if p.playResX != nil {
		x = *p.playResX
	}
	if p.playResY != nil {
		y = *p.playResY
	}
	return &AssSubtitle{PlayResX: x, PlayResY: y, Cues: p.cues}
}

func (p *assParser) feedLine(raw string) {
	// 去掉残留 BOM、行尾 '\r' 与两端空白（Rust trim_matches 在两端重复匹配）。
	line := strings.TrimFunc(raw, func(c rune) bool {
		return c == '\uFEFF' || c == '\r' || isRustSpace(c)
	})
	if line == "" || strings.HasPrefix(line, ";") {
		return
	}
	if strings.HasPrefix(line, "[") {
		if end := strings.IndexByte(line, ']'); end >= 0 {
			p.section = assSectionOf(line[1:end])
		}
		return
	}
	colon := strings.IndexByte(line, ':')
	if colon < 0 {
		return
	}
	key := strings.ToLower(strings.TrimSpace(line[:colon]))
	value := strings.TrimSpace(line[colon+1:])
	switch p.section {
	case assScriptInfo:
		switch key {
		case "playresx":
			p.playResX = parseAssDimension(value)
		case "playresy":
			p.playResY = parseAssDimension(value)
		}
	case assStyles:
		switch key {
		case "format":
			p.styleColumns = splitAssColumns(value)
		case "style":
			p.pushStyle(value)
		}
	case assEvents:
		switch key {
		case "format":
			p.eventColumns = splitAssColumns(value)
		case "dialogue":
			// Comment:/Picture:/Sound: 等其它事件类型直接忽略。
			p.pushDialogue(value)
		}
	}
}

func (p *assParser) pushStyle(value string) {
	name, def := parseAssStyleLine(p.styleColumns, value)
	for i := range p.styles {
		if p.styles[i].name == name {
			p.styles[i].def = def
			return
		}
	}
	p.styles = append(p.styles, struct {
		name string
		def  assStyleDef
	}{name, def})
}

func (p *assParser) pushDialogue(value string) {
	layer, startMs, endMs, styleName, rawText, ok := parseAssDialogueLine(p.eventColumns, value)
	if !ok {
		return
	}
	// 反向（end < start）或零长度的事件没有可显示的时间区间，视为损坏行丢弃。
	if endMs <= startMs {
		return
	}
	style := p.lookupStyle(styleName)
	text, overrides := processAssText(rawText, style.color[3])
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	cue := AssCue{
		StartMs:   startMs,
		EndMs:     endMs,
		Text:      text,
		Alignment: style.alignment,
		Pos:       overrides.pos,
		FontSize:  style.fontSize,
		Color:     style.color,
		Layer:     layer,
	}
	if overrides.alignment != nil {
		cue.Alignment = *overrides.alignment
	}
	if overrides.fontSize != nil {
		cue.FontSize = overrides.fontSize
	}
	if overrides.color != nil {
		cue.Color = *overrides.color
	}
	p.cues = append(p.cues, cue)
}

func (p *assParser) lookupStyle(name string) assStyleDef {
	key := normalizeAssName(name)
	if key == "" {
		return assDefaultStyle()
	}
	for i := range p.styles {
		if p.styles[i].name == key {
			return p.styles[i].def
		}
	}
	return assDefaultStyle()
}

// assSectionOf 识别段落标题，大小写不敏感。
func assSectionOf(name string) assSection {
	name = strings.ToLower(strings.TrimSpace(name))
	switch {
	case name == "script info":
		return assScriptInfo
	case name == "events":
		return assEvents
	case strings.Contains(name, "styles"):
		// 兼容 "[V4+ Styles]"、"[V4 Styles]"、"[Styles]"。
		return assStyles
	default:
		return assPreamble
	}
}

// splitAssColumns 按逗号切列名并统一小写。
func splitAssColumns(value string) []string {
	parts := strings.Split(value, ",")
	for i := range parts {
		parts[i] = strings.ToLower(strings.TrimSpace(parts[i]))
	}
	return parts
}

// splitAssFields 按列数切分，最后一列保留剩余逗号（Text 允许内嵌逗号）。
func splitAssFields(value string, columns int) []string {
	if columns < 1 {
		columns = 1
	}
	return strings.SplitN(value, ",", columns)
}

func normalizeAssName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// parseAssStyleLine 解析 Style: 行，返回规范化后的样式名与关心的列。
func parseAssStyleLine(columns []string, value string) (string, assStyleDef) {
	fields := splitAssFields(value, len(columns))
	name := ""
	def := assDefaultStyle()
	for i, column := range columns {
		if i >= len(fields) {
			break
		}
		field := fields[i]
		switch column {
		case "name":
			name = strings.TrimSpace(field)
		case "fontsize":
			def.fontSize = parseAssDimension(field)
		case "primarycolour", "primarycolor":
			if rgb, alpha, ok := parseAssColor(field); ok {
				a := float32(1)
				if alpha != nil {
					a = *alpha
				}
				def.color = [4]float32{rgb[0], rgb[1], rgb[2], a}
			}
		case "alignment":
			if code, err := strconv.ParseFloat(strings.TrimSpace(field), 32); err == nil {
				def.alignment = AssAlignmentFromCode(saturatingI32(float32(code)))
			}
		}
	}
	name = normalizeAssName(name)
	if name == "" {
		name = "default"
	}
	return name, def
}

// parseAssDialogueLine 抽出国需要的列：(layer, start, end, style, text)。
func parseAssDialogueLine(columns []string, value string) (int32, uint64, uint64, string, string, bool) {
	fields := splitAssFields(value, len(columns))
	var layer int32
	var startMs, endMs *uint64
	style := ""
	for i, column := range columns {
		if i >= len(fields) {
			break
		}
		field := fields[i]
		switch column {
		case "layer":
			if v, err := strconv.ParseInt(strings.TrimSpace(field), 10, 32); err == nil {
				layer = int32(v)
			}
		case "start":
			startMs = parseAssTimeMs(field)
		case "end":
			endMs = parseAssTimeMs(field)
		case "style":
			style = strings.TrimSpace(field)
		}
	}
	textIndex := -1
	for i, column := range columns {
		if column == "text" {
			textIndex = i
			break
		}
	}
	// 严格按 Format 列数切分：行内字段不足时视为损坏行。
	if textIndex < 0 || textIndex >= len(fields) || startMs == nil || endMs == nil {
		return 0, 0, 0, "", "", false
	}
	return layer, *startMs, *endMs, style, fields[textIndex], true
}

// parseAssDimension 解析正数尺寸（有限且大于 0）。
func parseAssDimension(value string) *float32 {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 32)
	if err != nil {
		return nil
	}
	f := float32(parsed)
	if math.IsInf(float64(f), 0) || math.IsNaN(float64(f)) || f <= 0 {
		return nil
	}
	return &f
}

// parseAssTimeMs 把 H:MM:SS.cc / H:MM:SS.ccc（也容忍逗号）转成毫秒。
func parseAssTimeMs(value string) *uint64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ":")
	var hours, minutes, seconds string
	switch len(parts) {
	case 3:
		hours, minutes, seconds = parts[0], parts[1], parts[2]
	case 2:
		hours, minutes, seconds = "0", parts[0], parts[1]
	default:
		return nil
	}
	h, ok := parseAssUnsigned(hours)
	if !ok {
		return nil
	}
	m, ok := parseAssUnsigned(minutes)
	if !ok {
		return nil
	}
	secPart := seconds
	fraction := ""
	if i := strings.IndexAny(seconds, ".,"); i >= 0 {
		secPart = seconds[:i]
		fraction = seconds[i+1:]
	}
	s, ok := parseAssUnsigned(secPart)
	if !ok {
		return nil
	}
	millis := parseAssFractionMs(fraction)
	total := h
	if total > (1<<64-1)/60 {
		return nil
	}
	total *= 60
	if total > 1<<64-1-m {
		return nil
	}
	total += m
	if total > (1<<64-1)/60 {
		return nil
	}
	total *= 60
	if total > 1<<64-1-s {
		return nil
	}
	total += s
	if total > (1<<64-1)/1000 {
		return nil
	}
	total *= 1000
	if total > 1<<64-1-millis {
		return nil
	}
	total += millis
	result := total
	return &result
}

// parseAssUnsigned 取开头最多 12 个 ASCII 数字。
func parseAssUnsigned(value string) (uint64, bool) {
	value = strings.TrimSpace(value)
	end := 0
	for end < len(value) && value[end] >= '0' && value[end] <= '9' {
		end++
	}
	if end == 0 || end > 12 {
		return 0, false
	}
	parsed, err := strconv.ParseUint(value[:end], 10, 64)
	return parsed, err == nil
}

// assPow10 用于小数毫秒换算，避免 10^n 溢出。
var assPow10 = [20]uint64{1, 10, 100, 1000, 10000, 100000, 1000000, 10000000, 100000000, 1000000000,
	10000000000, 100000000000, 1000000000000, 10000000000000, 100000000000000, 1000000000000000,
	10000000000000000, 100000000000000000, 1000000000000000000, 10000000000000000000}

// parseAssFractionMs 把小数部分换算成毫秒：1 位×100、2 位×10、3 位原值，
// 更长则截掉多余精度。空串或非数字返回 0。
func parseAssFractionMs(fraction string) uint64 {
	fraction = strings.TrimSpace(fraction)
	end := 0
	for end < len(fraction) && fraction[end] >= '0' && fraction[end] <= '9' {
		end++
	}
	digits := fraction[:end]
	value, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return 0
	}
	switch len(digits) {
	case 0:
		return 0
	case 1:
		return value * 100
	case 2:
		return value * 10
	case 3:
		return value
	default:
		exponent := len(digits) - 3
		if exponent >= len(assPow10) {
			return 0
		}
		return value / assPow10[exponent]
	}
}

// parseAssColor 解析 &HAABBGGRR& / &HBBGGRR& / 十进制 BGR，
// 返回 ([r,g,b], 可选不透明度, 是否成功)。ASS 的 alpha 0x00 不透明、
// 0xFF 全透明，这里反转为 1.0 = 不透明。
func parseAssColor(value string) ([3]float32, *float32, bool) {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.TrimRight(trimmed, "&")
	trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "&"))
	if trimmed == "" {
		return [3]float32{}, nil, false
	}
	isHex := trimmed[0] == 'h' || trimmed[0] == 'H'
	digits := trimmed
	if isHex {
		digits = trimmed[1:]
	}
	if digits == "" {
		return [3]float32{}, nil, false
	}
	raw, ok := parseU32(digits, isHex)
	if !ok {
		return [3]float32{}, nil, false
	}
	blue := float32((raw>>16)&0xFF) / 255.0
	green := float32((raw>>8)&0xFF) / 255.0
	red := float32(raw&0xFF) / 255.0
	var alpha *float32
	if isHex && len(digits) > 6 {
		a := 1.0 - float32((raw>>24)&0xFF)/255.0
		alpha = &a
	}
	return [3]float32{red, green, blue}, alpha, true
}

// parseU32 解析十进制或十六进制 u32；允许 Rust 同款的前导 '+'。
func parseU32(digits string, hex bool) (uint32, bool) {
	base := 10
	if hex {
		base = 16
	}
	if strings.HasPrefix(digits, "+") {
		digits = digits[1:]
	}
	if digits == "" || strings.HasPrefix(digits, "-") {
		return 0, false
	}
	value, err := strconv.ParseUint(digits, base, 32)
	if err != nil {
		return 0, false
	}
	return uint32(value), true
}

// parseAssPos 解析 \pos(x, y)。
func parseAssPos(args string) *[2]float32 {
	xText, yText, ok := strings.Cut(args, ",")
	if !ok {
		return nil
	}
	x, errX := strconv.ParseFloat(strings.TrimSpace(xText), 32)
	y, errY := strconv.ParseFloat(strings.TrimSpace(yText), 32)
	if errX != nil || errY != nil {
		return nil
	}
	fx, fy := float32(x), float32(y)
	if math.IsInf(float64(fx), 0) || math.IsNaN(float64(fx)) || math.IsInf(float64(fy), 0) || math.IsNaN(float64(fy)) {
		return nil
	}
	return &[2]float32{fx, fy}
}

// processAssText 剥离 {...} 覆盖标签，展开 \N/\n/\h，丢弃矢量绘图坐标。
func processAssText(raw string, baseAlpha float32) (string, assTextOverrides) {
	var out strings.Builder
	out.Grow(len(raw))
	overrides := assTextOverrides{}
	drawing := false
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		current := runes[i]
		switch current {
		case '{':
			var block strings.Builder
			i++
			for ; i < len(runes); i++ {
				if runes[i] == '}' {
					break
				}
				block.WriteRune(runes[i])
			}
			applyAssOverrideBlock(block.String(), baseAlpha, &overrides, &drawing)
		case '}':
			// 孤立的右花括号：丢弃。
		case '\\':
			if i+1 >= len(runes) {
				if !drawing {
					out.WriteByte('\\')
				}
				continue
			}
			i++
			switch runes[i] {
			case 'N', 'n':
				if !drawing {
					out.WriteByte('\n')
				}
			case 'h':
				if !drawing {
					out.WriteByte(' ')
				}
			default:
				// 其它转义原样保留（ASS 未定义，但比丢字符安全）。
				if !drawing {
					out.WriteByte('\\')
					out.WriteRune(runes[i])
				}
			}
		default:
			if !drawing {
				out.WriteRune(current)
			}
		}
	}
	return out.String(), overrides
}

// applyAssOverrideBlock 解析一个 {...} 块内的标签串（块内以 \ 分隔）。
func applyAssOverrideBlock(block string, baseAlpha float32, overrides *assTextOverrides, drawing *bool) {
	for _, rawTag := range strings.Split(block, "\\") {
		tag := strings.TrimSpace(rawTag)
		if tag == "" {
			continue
		}
		tag = strings.ToLower(tag)

		if rest, ok := strings.CutPrefix(tag, "an"); ok {
			if code, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 32); err == nil {
				if code >= 1 && code <= 9 {
					alignment := AssAlignmentFromCode(int32(code))
					overrides.alignment = &alignment
					continue
				}
			}
		}
		if rest, ok := strings.CutPrefix(tag, "pos("); ok {
			if args, ok := strings.CutSuffix(rest, ")"); ok {
				if pos := parseAssPos(args); pos != nil {
					overrides.pos = pos
					continue
				}
			}
		}
		// \p1..\p9 进入矢量绘图模式，\p0 退出。
		if rest, ok := strings.CutPrefix(tag, "p"); ok {
			if mode, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 32); err == nil {
				*drawing = mode > 0
				continue
			}
		}
		if rest, ok := strings.CutPrefix(tag, "fs"); ok {
			if size := parseAssDimension(rest); size != nil {
				overrides.fontSize = size
				continue
			}
		}
		// 只处理主色 \c&HBBGGRR& 或 \1c&HBBGGRR&（忽略 \2c/\3c/\4c 描边与阴影色）。
		rest, ok := strings.CutPrefix(tag, "1c")
		if !ok {
			rest, ok = strings.CutPrefix(tag, "c")
		}
		if ok {
			if rgb, alpha, colorOK := parseAssColor(rest); colorOK {
				a := baseAlpha
				if alpha != nil {
					a = *alpha
				}
				overrides.color = &[4]float32{rgb[0], rgb[1], rgb[2], a}
			}
		}
	}
}

// saturatingI32 复刻 Rust 的 f32 as i32：NaN → 0，越界饱和，其余向零截断。
func saturatingI32(value float32) int32 {
	if math.IsNaN(float64(value)) {
		return 0
	}
	if value >= math.MaxInt32 {
		return math.MaxInt32
	}
	if value <= math.MinInt32 {
		return math.MinInt32
	}
	return int32(value)
}

// isRustSpace 对应 Rust char::is_whitespace（Unicode White_Space）。
func isRustSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\v', '\f', '\r', 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}
