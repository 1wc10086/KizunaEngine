package format

import (
	"strings"
	"sync"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/core/textcodec"
)

// 文本编解码器：Windows CP932、GBK、Big5、CP949、CP1252 的静态码表，另支持 UTF-8。
//
// Windows 的 NEC/IBM 别名、PUA 与首选回编码不同于 WHATWG 的映射，
// 而脚本比较和文件查找依赖字节级相等。沿用参考内核的 Windows 忠实数据：
// 公用 CP932/GBK/Big5 在 core/textcodec，其余表由参考表直接转写。
//
// 解码严格：非法/不完整序列返回 `fmt.codec.invalid`（带字节偏移），
// 不做替换、不做猜测。编码取系统首选形态：CP932 的 398 条别名码在编码时
// 回落到系统首选码，`encode∘decode` 对别名码不保字节，但
// `decode∘encode` 恒等（全表往返测试守卫）。GBK 零别名，双向全等。

// Codec 是文本编码。前三个与参考实现的 Codec 枚举一一对应。
type Codec int

const (
	CodecCp932 Codec = iota
	CodecGbk
	CodecBig5
	// Keep UTF-8's existing identifier; append optional legacy code pages.
	CodecUTF8
	CodecCp949
	CodecCp1252
)

// AllCodecs enumerates the Windows tables, independent of the candidates
// used by automatic detection. CP1252 accepts every byte and is opt-in.
var AllCodecs = []Codec{CodecCp932, CodecGbk, CodecBig5, CodecCp949, CodecCp1252}

// String 是该 codec 的稳定名（进 trace / golden 头部、配置回写）。
func (c Codec) String() string {
	switch c {
	case CodecGbk:
		return "gbk"
	case CodecBig5:
		return "big5"
	case CodecUTF8:
		return "utf8"
	case CodecCp949:
		return "cp949"
	case CodecCp1252:
		return "cp1252"
	default:
		return "cp932"
	}
}

// CodecFromName 按名取编解码器（未知名 = fmt.codec.name）。
//
// 别名集合与 Rust `Codec::from_name` 逐项一致，且**不做大小写折叠**：
// 配置里的名字是数据，写成 `CP932` 要显式报错而不是悄悄接受
// （宽松解析只留给 BlockCodec.Parse 那类宿主旗标）。
func CodecFromName(name string) (Codec, diag.Diag) {
	switch name {
	case "cp932", "sjis", "shift_jis":
		return CodecCp932, diag.Diag{}
	case "gbk", "cp936", "gb2312":
		return CodecGbk, diag.Diag{}
	case "big5", "cp950", "big-5":
		return CodecBig5, diag.Diag{}
	case "cp949", "uhc", "euc-kr", "euckr", "windows-949":
		return CodecCp949, diag.Diag{}
	case "cp1252", "windows-1252", "windows1252":
		return CodecCp1252, diag.Diag{}
	case "utf8", "utf-8":
		return CodecUTF8, diag.Diag{}
	}
	names := make([]string, 0, len(AllCodecs)+1)
	for _, c := range AllCodecs {
		names = append(names, c.String())
	}
	names = append(names, CodecUTF8.String())
	return CodecCp932, diag.WithDetail(diag.Fatal(diag.CodeCodecName, diag.BoundaryFormat),
		"未知编解码器 `%s`;可用:%s", name, strings.Join(names, ", "))
}

// codecTable 是三张生成码表的统一访问面。
//
// 它们形状相同（单字节表 + 前导/后随区间 + 行表 + 别名覆盖），所以用一个
// 结构收住"解码一步"和"建编码反查表"的共享逻辑 —— 三个 codec 若各写一遍，
// 任何一处的边界判断（尤其 trail 空洞）都可能写错。
type codecTable struct {
	singleHigh *[0x80]uint16
	rows       [][]uint16
	leadLo     byte
	leadHi     byte
	trailLo    byte
	trailHi    byte
	entries    int
	aliases    int
	overrides  [][2]uint16

	once        sync.Once
	encodeCache map[rune]uint16
}

// 三张表都来自 core/textcodec/tables（Windows 码页 932/936/950 的生成物）。
//
// 为什么不在本包留一份：码表是数据，不是 yuris 的业务逻辑。内核严格解码
// （带字节偏移诊断）仍在本文件，但"表从哪来"只有一处真源；否则 yuris 与
// 其它 brand 的 CP932/GBK 会各用一份，改一处忘另一处就出现"同一份文本在
// 不同引擎里解出不同字符"。
func winTableRef(enc textcodec.Encoding) *codecTable {
	w := textcodec.WinTableFor(enc)
	return &codecTable{
		singleHigh: &w.Single,
		rows:       w.Rows,
		leadLo:     w.LeadLo, leadHi: w.LeadHi,
		trailLo: w.TrailLo, trailHi: w.TrailHi,
		entries: w.Entries, aliases: w.Aliases,
		overrides: w.Overrides,
	}
}

var (
	cp932TableRef  = winTableRef(textcodec.Cp932)
	gbkTableRef    = winTableRef(textcodec.Gbk)
	big5TableRef   = winTableRef(textcodec.Big5)
	cp949TableRef  = newCP949Table()
	cp1252TableRef = &codecTable{singleHigh: &cp1252SingleHigh}
)

func newCP949Table() *codecTable {
	rows := make([][]uint16, len(cp949Rows))
	for i := range rows {
		rows[i] = cp949Rows[i][:]
	}
	return &codecTable{singleHigh: &cp949SingleHigh, rows: rows,
		leadLo: 0x81, leadHi: 0xfe, trailLo: 0x41, trailHi: 0xfe, entries: 17236}
}

// table 返回该 codec 的码表；UTF-8 与未知值没有码表。
func (c Codec) table() *codecTable {
	switch c {
	case CodecGbk:
		return gbkTableRef
	case CodecBig5:
		return big5TableRef
	case CodecCp932:
		return cp932TableRef
	case CodecCp949:
		return cp949TableRef
	case CodecCp1252:
		return cp1252TableRef
	default:
		return nil
	}
}

// step 从 bytes[at]（高位字节）起解码一步；ok=false = 非法。
//
// 调用方约定 bytes[at] >= 0x80（ASCII 由主循环直通）。单字节表优先：
// CP932 的 0xA1..0xDF 半角假名与 GBK 的 0x80 欧元符都在这里命中，
// 若先按前导字节区间判双字节就会把它们误读成半个双字节字符。
func (t *codecTable) step(bytes []byte, at int) (uint16, int, bool) {
	lead := bytes[at]
	if single := t.singleHigh[lead-0x80]; single != 0 {
		return single, 1, true
	}
	if at+1 < len(bytes) && lead >= t.leadLo && lead <= t.leadHi {
		trail := bytes[at+1]
		if trail >= t.trailLo && trail <= t.trailHi {
			unit := t.rows[int(lead-t.leadLo)][int(trail-t.trailLo)]
			if unit != 0 {
				return unit, 2, true
			}
		}
	}
	return 0, 0, false
}

// buildEncodeMap 建"字符 → 码位"反查表。
//
// 先到先得，再用别名覆盖表校正：多码一符时 Windows 的首选形态由覆盖表
// 给出，最终编码与 WideCharToMultiByte 逐字一致。
func (t *codecTable) buildEncodeMap() {
	capacity := t.entries + len(t.singleHigh)
	t.encodeCache = make(map[rune]uint16, capacity)
	for i, unit := range t.singleHigh {
		if unit == 0 {
			continue
		}
		if ch, ok := unitToRune(unit); ok {
			t.encodeCache[ch] = uint16(0x80 + i)
		}
	}
	for r, row := range t.rows {
		lead := uint16(t.leadLo) + uint16(r)
		for c, unit := range row {
			if unit == 0 {
				continue
			}
			ch, ok := unitToRune(unit)
			if !ok {
				continue
			}
			if _, exists := t.encodeCache[ch]; !exists {
				trail := uint16(t.trailLo) + uint16(c)
				t.encodeCache[ch] = lead | (trail << 8)
			}
		}
	}
	for _, pair := range t.overrides {
		if ch, ok := unitToRune(pair[0]); ok {
			t.encodeCache[ch] = pair[1]
		}
	}
}

// unitToRune 把码表单元转成 rune。生成表只含合法 BMP 标量；这里仍排除
// 代理区与零值，避免把非法单元静默写成半个字符。
func unitToRune(unit uint16) (rune, bool) {
	if unit == 0 || (unit >= 0xD800 && unit <= 0xDFFF) {
		return 0, false
	}
	return rune(unit), true
}

func (c Codec) encodeMap() map[rune]uint16 {
	t := c.table()
	if t == nil {
		return nil
	}
	t.once.Do(t.buildEncodeMap)
	return t.encodeCache
}

// IsLead 报告 b 是否该 codec 的双字节引导字节（路径归一跳步用）。
//
// 三个 codec 的前导区间**并不相同**，必须逐个判定：
//   - CP932 是 0x81..0x9F | 0xE0..0xFC（半角片假名 0xA1..0xDF 是单字节，
//     0xFD..0xFF 是空洞）；若按 0x81..0xFE 一刀切，会把紧跟的 '\' 吞进
//     "双字节"而误改路径语义；
//   - GBK 是 0x81..0xFE；
//   - Big5（CP950）前导区间与 GBK 相同，区别只在尾字节（见 IsTrail）。
func (c Codec) IsLead(b byte) bool {
	switch c {
	case CodecCp932:
		return (b >= 0x81 && b <= 0x9F) || (b >= 0xE0 && b <= 0xFC)
	case CodecGbk, CodecBig5, CodecCp949:
		return b >= 0x81 && b <= 0xFE
	case CodecCp1252:
		return false
	case CodecUTF8:
		return b >= 0xc2 && b <= 0xf4
	default:
		return false
	}
}

// IsTrail 报告 b 是否可作为该 codec 的尾字节（扫描/诊断用）。
//
// 三者的尾字节空洞不同：CP932 的 0xFD..0xFF、GBK 的 0x7F、Big5 的
// 0x7F..0xA0 都非法。编码检测必须按各自区间判断，否则会把某 codec 的
// 空洞当成合法双字节而误判。
func (c Codec) IsTrail(b byte) bool {
	switch c {
	case CodecCp932:
		return (b >= 0x40 && b <= 0x7E) || (b >= 0x80 && b <= 0xFC)
	case CodecGbk:
		return b >= 0x40 && b <= 0xFE && b != 0x7F
	case CodecBig5:
		// CP950 尾字节 = 0x40..0x7E | 0xA1..0xFE（0x7F..0xA0 是空洞）。
		return (b >= 0x40 && b <= 0x7E) || (b >= 0xA1 && b <= 0xFE)
	case CodecCp949:
		return (b >= 0x41 && b <= 0x5a) || (b >= 0x61 && b <= 0x7a) || (b >= 0x81 && b <= 0xfe)
	case CodecUTF8:
		return b >= 0x80 && b <= 0xbf
	default:
		return false
	}
}

// CharLenAt 报告该 codec 在 bytes[i] 处的字符宽度。
//
// 与参考 `Codec::char_len_at` 的**推进契约**一致：UTF-8 用实际可解码宽度
// （截断/非法首字节按 1 重同步），其余编码为"是前导且后面还有字节 ⇒ 2"。
// 参考另有 `unit_len_at`（只做同样的事，但对 UTF-8 先实际解码）。两者在
// 合法输入上相同；这里保留单一入口，调用方需要显式"按实际解码裁决"时用
// [Codec.UnitLenAt]（语义与参考 `unit_len_at` 逐项一致）。
func (c Codec) CharLenAt(bytes []byte, i int) int {
	if c == CodecUTF8 && i >= 0 && i < len(bytes) {
		_, n := utf8.DecodeRune(bytes[i:])
		return n
	}
	if i >= 0 && i < len(bytes) && c.IsLead(bytes[i]) && i+1 < len(bytes) {
		return 2
	}
	return 1
}

// UnitLenAt 是从 bytes[i] 起**一个字符实际占用**的字节数（单一契约）。
//
// 与参考 `Codec::unit_len_at` 同口径：UTF-8 先实际解码（截断/非法取 1 字节
// 重同步，不会返回超过剩余长度的声明宽度）；其余编码是
// `is_lead && 后继存在 ? 2 : 1`。越界返回 0。
//
// 所有"按字符前进"的扫描（UTF-8 词法、路径规范化、文本折叠、逐字单元）
// 都应走这里；旧编码下的前导对不校验尾字节（DIV-RT-072：引擎只读前导表）。
func (c Codec) UnitLenAt(bytes []byte, i int) int {
	if i < 0 || i >= len(bytes) {
		return 0
	}
	if c == CodecUTF8 {
		_, width := utf8.DecodeRune(bytes[i:])
		if width < 1 {
			width = 1
		}
		if width > len(bytes)-i {
			width = len(bytes) - i
		}
		return width
	}
	if c.IsLead(bytes[i]) && i+1 < len(bytes) {
		return 2
	}
	return 1
}

// FormsTwoByte 报告 (lead, next) 是否构成该 codec 下完整的双字节前缀。
//
// 与参考 `Codec::forms_two_byte` 同义：字面量/表达式扫描用这个而不是只看
// `IsLead`，否则 lead 后紧跟的 ASCII 界定符会被吞进"双字节"（v555 exe
// 静态表 = Big5 时，SJIS 半角假名 0xA1..0xDF 在 Big5 下是 lead）。
// UTF-8 下这是"多字节前缀"（第 2 字节同样落在 0x80..0xBF）。
func (c Codec) FormsTwoByte(lead, next byte) bool {
	return c.IsLead(lead) && c.IsTrail(next)
}

// NextChar 在 bytes[at] 处严格解一个字符，返回 (码点, 宽度)。
//
// 与 Decode 的区别：Decode 是"整段宽容解码"，这里是**单步推进**，调用方
// 据此知道下一个字符从哪开始 —— 排版度量、逐字显示、字符串截断都依赖它。
//
// 非法/不完整序列返回 (0, 0)，与 Rust `next_char → None` 一致。
// 旧实现对"非法双字节对"返回 (U+FFFD, 2)，会让调用方把两个坏字节记成
// 一次非法并跳过后续可能合法的首字节；现在统一由调用方按 CharLenAt 推进
// 并计一次非法，与 Rust `decode_lossy` 的重同步策略相同。
func (c Codec) NextChar(bytes []byte, at int) (rune, int) {
	if at < 0 || at >= len(bytes) {
		return 0, 0
	}
	if c == CodecUTF8 {
		r, width := utf8.DecodeRune(bytes[at:])
		if r == utf8.RuneError && width <= 1 {
			return 0, 0
		}
		return r, width
	}
	b := bytes[at]
	if b < 0x80 {
		return rune(b), 1
	}
	t := c.table()
	if t == nil {
		return 0, 0
	}
	unit, width, ok := t.step(bytes, at)
	if !ok {
		return 0, 0
	}
	ch, valid := unitToRune(unit)
	if !valid {
		return 0, 0
	}
	return ch, width
}

// DecodeLossy 宽容解码：非法/截断记一个 U+FFFD 并计数。
//
// 重同步策略固定为 Rust `Codec::decode_lossy`：非法序列按 CharLenAt 前进
// （通常 1，截断前导字节为 1），不吞掉后续可能合法的首字节。
func (c Codec) DecodeLossy(bytes []byte) ([]rune, int) {
	if c == CodecUTF8 {
		return decodeUTF8Lossy(bytes)
	}
	t := c.table()
	if t == nil {
		return nil, 0
	}
	chars := make([]rune, 0, len(bytes))
	invalid := 0
	i := 0
	for i < len(bytes) {
		if ch, width := c.NextChar(bytes, i); width > 0 {
			chars = append(chars, ch)
			i += width
			continue
		}
		chars = append(chars, '\uFFFD')
		invalid++
		step := c.CharLenAt(bytes, i)
		if step > len(bytes)-i {
			step = len(bytes) - i
		}
		i += step
	}
	return chars, invalid
}

func decodeUTF8Lossy(bytes []byte) ([]rune, int) {
	chars := make([]rune, 0, len(bytes))
	invalid := 0
	for i := 0; i < len(bytes); {
		r, width := utf8.DecodeRune(bytes[i:])
		if r == utf8.RuneError && width <= 1 {
			chars = append(chars, '\uFFFD')
			invalid++
			i++
			continue
		}
		chars = append(chars, r)
		i += width
	}
	return chars, invalid
}

// Decode 按该 codec 宽容解码字节（非法序列以 U+FFFD 计）。
//
// 保留为既有调用点的兼容形态：参考实现的同语义入口是 `decode_lossy`，
// 严格入口是 DecodeStrict。字节级逻辑一律走本文件的码表，不再经过
// x/text —— 否则同一份字节在"宽容"与"严格"两条路径上会解出不同的字符
// （尤其 CP932 的 NEC/IBM 段）。
func (c Codec) Decode(raw []byte) string {
	chars, _ := c.DecodeLossy(raw)
	return string(chars)
}

// DecodeStrict 严格解码：字节 → Unicode。origin 用于诊断定位。
//
// 失败点是**第一个**非法/不完整序列的字节偏移（与 Rust `Codec::decode`
// 的 `at_data(origin, i)` 一致）。上层遇到它应当拒绝整份数据，而不是保留
// 半截字符串继续跑 —— 那会把"编码选错/文件损坏"伪装成正常文本。
func (c Codec) DecodeStrict(bytes []byte, origin string) (string, diag.Diag) {
	if c == CodecUTF8 {
		for i := 0; i < len(bytes); {
			r, width := utf8.DecodeRune(bytes[i:])
			if r == utf8.RuneError && width <= 1 {
				return "", diag.AtData(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
					origin, i, "非法/不完整 UTF-8 序列,起点 0x%02X", bytes[i])
			}
			i += width
		}
		return string(bytes), diag.Diag{}
	}
	t := c.table()
	if t == nil {
		return "", diag.AtData(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
			origin, 0, "编码器 %s 没有码表", c.String())
	}
	var b strings.Builder
	b.Grow(len(bytes))
	i := 0
	for i < len(bytes) {
		by := bytes[i]
		if by < 0x80 {
			b.WriteByte(by)
			i++
			continue
		}
		unit, width, ok := t.step(bytes, i)
		if !ok {
			return "", diag.AtData(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				origin, i, "非法/不完整字节序列,起点 0x%02X", by)
		}
		ch, valid := unitToRune(unit)
		if !valid {
			return "", diag.AtData(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				origin, i, "码位 U+%04X 非法", unit)
		}
		b.WriteRune(ch)
		i += width
	}
	return b.String(), diag.Diag{}
}

// CanEncode 报告该字符能否用本 codec 表示（ASCII 恒真）。
func (c Codec) CanEncode(ch rune) bool {
	if ch < 0x80 {
		return true
	}
	if c == CodecUTF8 {
		return true
	}
	_, ok := c.encodeMap()[ch]
	return ok
}

// Encode 把 UTF-8 文本编码成该 codec 的字节（严格）。
//
// 不可映射字符 = fmt.codec.invalid，位置是**字符在输入串中的字节偏移**
// （与 Rust `char_indices()` 的 index 同口径）—— 这样报出的偏移可以直接
// 用来切片定位原始文本，不用再换算。编码失败时不返回半截结果，避免调用方
// 把残缺字节写回存档/脚本。
func (c Codec) Encode(s string) ([]byte, diag.Diag) { return c.EncodeStrict(s, "") }

// EncodeStrict 与 Encode 相同，但允许指定 origin 用于诊断定位。
//
// Rust `Codec::encode(text, origin)` 的 Go 对应形态；Encode 是它的
// 无位置包装（origin 空串）。
func (c Codec) EncodeStrict(text, origin string) ([]byte, diag.Diag) {
	if c == CodecUTF8 {
		return []byte(text), diag.Diag{}
	}
	table := c.encodeMap()
	if table == nil {
		return nil, diag.AtData(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
			origin, 0, "编码器 %s 没有码表", c.String())
	}
	out := make([]byte, 0, len(text))
	for index, ch := range text {
		if ch < 0x80 {
			out = append(out, byte(ch))
			continue
		}
		codePoint, ok := table[ch]
		if !ok {
			return nil, diag.AtData(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				origin, index, "字符 U+%04X(%q) 在 %s 中不可映射", ch, ch, c.String())
		}
		if codePoint < 0x100 {
			out = append(out, byte(codePoint))
		} else {
			// 码值低字节 = 前导、高字节 = 后随（见 buildEncodeMap 的 lead|trail<<8）。
			out = append(out, byte(codePoint&0xFF), byte(codePoint>>8))
		}
	}
	return out, diag.Diag{}
}

// TableAudit 返回生成器审计常量（双字节条目数, 编码别名数），测试与文档核对用。
func (c Codec) TableAudit() (entries int, aliases int) {
	t := c.table()
	if t == nil {
		return 0, 0
	}
	return t.entries, t.aliases
}

// DecodeText 是默认 CP932 的宽容解码（标签/文本通用）。
func DecodeText(raw []byte) string { return CodecCp932.Decode(raw) }

// EncodeText 按 codec 把文本编码（供写档/回封用）。
func EncodeText(s string, c Codec) ([]byte, diag.Diag) { return c.Encode(s) }
