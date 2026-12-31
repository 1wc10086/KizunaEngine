package format

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// Gameexe.dat 是 Siglus 的全局配置（crates/siglus_assets/src/gameexe.rs）。
//
// 文本格式与 INI 类似：`KEY.SUBKEY = value`，分号注释，`#` 前缀只是排版
// 习惯（同一份文件里两种写法都有）。键的处理规则是：
//   - 去掉 BOM 与前导 '#'
//   - 删除所有 ASCII 空白（"MSGBK . WINDOW_SIZE" 与 "MSGBK.WINDOW_SIZE" 等价）
//   - 转大写
//
// 值是逗号分隔的元组，`"..."` 内可含逗号；查询时 scalar 取第一项并去引号，
// 需要整串时用 Value。
//
// 解码流程（decode_gameexe_dat_bytes 的语义）：
//  1. 先尝试"8 字节头 + 可选两层异或 + LZSS"的现代格式；
//  2. 再试纯文本（UTF-16LE / Shift-JIS / UTF-8）；
//  3. 再试 LZSS 包裹；
//  4. 最后才应用 key.toml 提供的密钥链。
//
// 这个顺序是刻意照抄的：早期作品的 Gameexe.dat 就是裸 UTF-16LE，现代作品
// 才加头与混淆；按"最容易失败也最便宜"的顺序尝试能在打开阶段少做无谓的
// 解密。

var (
	ErrGameexeShort   = errors.New("gameexe: header too short")
	ErrGameexeDecode  = errors.New("gameexe: failed to decode")
	ErrGameexeHex     = errors.New("gameexe: invalid hex key")
	ErrGameexeKeySize = errors.New("gameexe: key must be 16 bytes")
)

// GameexeTextEncoding 记录最终命中哪种文本编码，只用于日志。
type GameexeTextEncoding uint8

const (
	GameexeUTF16LE GameexeTextEncoding = iota
	GameexeShiftJIS
	GameexeUTF8
)

// GameexeOptions 是解码所需的密钥材料。
//
// 没有任何字段时等于"只用内置 GameexeCode"。ExeKey16 只有在文件头
// exe_angou_mode != 0 时才会被应用（这是原引擎的开关语义，不能自己判断）。
type GameexeOptions struct {
	ExeKey16     [16]byte
	HasExeKey16  bool
	BaseAngouCode []byte
	GameAngouCode []byte
	HasGameCode   bool
	// ChainOrder 是"无头"路径下依次应用的层；默认 ExeKey16→BaseCode→GameCode。
	ChainOrder []AngouStepKind
	// TryLZSS 控制是否尝试 LZSS 包裹，默认 true。
	TryLZSS bool
}

// DefaultGameexeOptions 给出原引擎的默认行为：内置 game code + 尝试 LZSS。
func DefaultGameexeOptions() GameexeOptions {
	return GameexeOptions{
		GameAngouCode: GameexeCode[:],
		HasGameCode:   true,
		ChainOrder:    []AngouStepKind{AngouExeKey16, AngouBaseCode, AngouGameCode},
		TryLZSS:       true,
	}
}

// GameexeEntry 是一行原始记录。保留 keyParts 是因为索引键（BGM.000）必须
// 按"解析后的整数"匹配而不是字符串补零（"000" vs "0"）。
type GameexeEntry struct {
	LineNo    int
	RawKey    string
	Key       string
	KeyParts  []string
	Value     string
	ValueItems []string
}

// GameexeConfig 是解析后的配置，查询语义与原引擎一致：同一键多次定义时
// "最后一次定义生效"（get_entry 反向扫描）。
type GameexeConfig struct {
	Entries []GameexeEntry
	Map     map[string]string
}

// NormalizeGameexeKey 对外暴露键规范化，供其它模块做一致性比较。
func NormalizeGameexeKey(k string) string { return gameexeNormalizeKey(k) }

func gameexeNormalizeKey(k string) string {
	src := strings.TrimSpace(k)
	src = strings.TrimPrefix(src, "\ufeff")
	src = strings.TrimSpace(src)
	src = strings.TrimPrefix(src, "#")
	src = strings.TrimSpace(src)
	if src == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); i++ {
		// ASCII 视为空白；日文全角空格（U+3000）在原引擎里也算空白，
		// 但 UTF-8 下是多字节，这里按字节跳过会破坏编码，所以留给
		// strings.TrimSpace 在上一步处理。
		switch src[i] {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			continue
		}
		c := src[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

func gameexeSplitKeyParts(k string) []string {
	raw := strings.Split(k, ".")
	out := raw[:0]
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// gameexeSplitCSV 按逗号切分元组，尊重双引号与反斜杠转义。
func gameexeSplitCSV(s string) []string {
	var out []string
	var cur strings.Builder
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '"' && !escaped:
			inStr = !inStr
			cur.WriteByte(ch)
		case ch == ',' && !inStr:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(ch)
		}
		if ch == '\\' {
			escaped = !escaped
		} else {
			escaped = false
		}
	}
	if cur.Len() > 0 || strings.Contains(s, ",") {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	// 去掉空项（尾逗号、连续逗号）。
	kept := out[:0]
	for _, v := range out {
		if v != "" {
			kept = append(kept, v)
		}
	}
	return kept
}

func gameexeUnquote(s string) string {
	t := strings.TrimSpace(s)
	if len(t) >= 2 && t[0] == '"' && t[len(t)-1] == '"' {
		return t[1 : len(t)-1]
	}
	return t
}

// gameexeStripInlineComment 删除引号外的 `;` 之后内容。
func gameexeStripInlineComment(s string) string {
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '"' && !escaped:
			inStr = !inStr
		case ch == ';' && !inStr:
			return s[:i]
		}
		if ch == '\\' {
			escaped = !escaped
		} else {
			escaped = false
		}
	}
	return s
}

// GameexeFromText 解析纯文本内容。
//
// 逐行状态机而不是正则：Gameexe.dat 动辄几千行，正则每行一次分配；
// 这里只在确有 `=` 的行上生成 entry。
func GameexeFromText(text string) *GameexeConfig {
	cfg := &GameexeConfig{Map: make(map[string]string, 256)}
	entries := make([]GameexeEntry, 0, 512)
	for i, rawLine := range splitLines(text) {
		line := strings.TrimSpace(rawLine)
		if line == "" || line[0] == ';' {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		line = strings.TrimSpace(strings.TrimPrefix(line, "#"))
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		k := gameexeNormalizeKey(line[:eq])
		if k == "" {
			continue
		}
		v := strings.TrimSpace(gameexeStripInlineComment(strings.TrimSpace(line[eq+1:])))
		entries = append(entries, GameexeEntry{
			LineNo:     i + 1,
			RawKey:     strings.TrimSpace(line[:eq]),
			Key:        k,
			KeyParts:   gameexeSplitKeyParts(k),
			Value:      v,
			ValueItems: gameexeSplitCSV(v),
		})
		cfg.Map[k] = v
	}
	cfg.Entries = entries
	return cfg
}

// splitLines 按 \n 切行并去掉 \r，避免 bufio.Scanner 的 64KB 行上限
// （个别作品的单行元组很长）与额外分配。
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		if n := len(lines[i]); n > 0 && lines[i][n-1] == '\r' {
			lines[i] = lines[i][:n-1]
		}
	}
	return lines
}

// --- 查询 ---------------------------------------------------------------

func (c *GameexeConfig) get(key string) (string, bool) {
	v, ok := c.Map[gameexeNormalizeKey(key)]
	return v, ok
}

// Get 返回整串值。
func (c *GameexeConfig) Get(key string) (string, bool) { return c.get(key) }

// GetEntry 返回最后一次定义的 entry。
func (c *GameexeConfig) GetEntry(key string) (*GameexeEntry, bool) {
	nk := gameexeNormalizeKey(key)
	for i := len(c.Entries) - 1; i >= 0; i-- {
		if c.Entries[i].Key == nk {
			return &c.Entries[i], true
		}
	}
	return nil, false
}

// GetUnquoted 返回第一项的引号内内容（scalar 查询的主入口）。
func (c *GameexeConfig) GetUnquoted(key string) (string, bool) {
	e, ok := c.GetEntry(key)
	if !ok {
		return "", false
	}
	return gameexeEntryScalarUnquoted(e), true
}

func gameexeEntryScalarUnquoted(e *GameexeEntry) string {
	if len(e.ValueItems) == 0 {
		return gameexeUnquote(e.Value)
	}
	return gameexeUnquote(e.ValueItems[0])
}

// GetItem 返回元组第 item 项（原文，含引号）。
func (c *GameexeConfig) GetItem(key string, item int) (string, bool) {
	e, ok := c.GetEntry(key)
	if !ok || item < 0 || item >= len(e.ValueItems) {
		return "", false
	}
	return e.ValueItems[item], true
}

// GetItemUnquoted 返回元组第 item 项的引号内内容。
func (c *GameexeConfig) GetItemUnquoted(key string, item int) (string, bool) {
	s, ok := c.GetItem(key, item)
	if !ok {
		return "", false
	}
	return gameexeUnquote(s), true
}

// GetI64 解析数值（支持 0x 十六进制）。
func (c *GameexeConfig) GetI64(key string) (int64, bool) {
	s, ok := c.GetUnquoted(key)
	if !ok {
		return 0, false
	}
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, false
	}
	if len(t) > 2 && (t[:2] == "0x" || t[:2] == "0X") {
		v, err := strconv.ParseInt(strings.TrimSpace(t[2:]), 16, 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	v, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func (c *GameexeConfig) GetInt(key string, def int) int {
	if v, ok := c.GetI64(key); ok {
		return int(v)
	}
	return def
}

// indexedKeyMatches 判断 entry 的键是否是 `prefix.index...`。
// 用整数比较而不是字符串拼接：源文件常写成 `BGM.000`，而调用方传 0。
func indexedKeyMatches(parts []string, prefix []string, index int) bool {
	if len(parts) <= len(prefix) {
		return false
	}
	for i := range prefix {
		if parts[i] != prefix[i] {
			return false
	}
	}
	got, err := strconv.Atoi(parts[len(prefix)])
	return err == nil && got == index
}

// GetIndexedEntry 返回 `prefix.index` 对应的 entry（最后定义优先）。
func (c *GameexeConfig) GetIndexedEntry(prefix string, index int) (*GameexeEntry, bool) {
	parts := gameexeSplitKeyParts(gameexeNormalizeKey(prefix))
	for i := len(c.Entries) - 1; i >= 0; i-- {
		if indexedKeyMatches(c.Entries[i].KeyParts, parts, index) {
			return &c.Entries[i], true
		}
	}
	return nil, false
}

// GetIndexed 返回 `prefix.index` 的整串值。
//
// 注意与原引擎一致：这条走**字符串拼接键**（`PREFIX.<十进制>`），因此
// 源文件写成 `BGM.000` 时查不到；需要零填充容忍时用 GetIndexedEntry /
// GetIndexedUnquoted。两者的差异是历史行为，不要"顺手统一"，否则某些
// 只对拼接键生效的旧配置会开始命中，改变原有语义。
func (c *GameexeConfig) GetIndexed(prefix string, index int) (string, bool) {
	v, ok := c.Map[gameexeNormalizeKey(prefix)+"."+strconv.Itoa(index)]
	return v, ok
}

// GetIndexedUnquoted 返回 `prefix.index` 的第一项引号内内容。
func (c *GameexeConfig) GetIndexedUnquoted(prefix string, index int) (string, bool) {
	e, ok := c.GetIndexedEntry(prefix, index)
	if !ok {
		return "", false
	}
	return gameexeEntryScalarUnquoted(e), true
}

// GetIndexedField 返回 `prefix.index.field` 的整串值。
func (c *GameexeConfig) GetIndexedField(prefix string, index int, field string) (string, bool) {
	parts := gameexeSplitKeyParts(gameexeNormalizeKey(prefix))
	nf := gameexeNormalizeKey(field)
	for i := len(c.Entries) - 1; i >= 0; i-- {
		e := &c.Entries[i]
		if indexedKeyMatches(e.KeyParts, parts, index) &&
			len(e.KeyParts) > len(parts)+1 && e.KeyParts[len(parts)+1] == nf {
			return e.Value, true
		}
	}
	return "", false
}

// GetIndexedFieldUnquoted 返回 `prefix.index.field` 的第一项引号内内容。
func (c *GameexeConfig) GetIndexedFieldUnquoted(prefix string, index int, field string) (string, bool) {
	s, ok := c.GetIndexedField(prefix, index, field)
	if !ok {
		return "", false
	}
	return gameexeUnquote(gameexeSplitCSVScalar(s)), true
}

func gameexeSplitCSVScalar(s string) string {
	items := gameexeSplitCSV(s)
	if len(items) == 0 {
		return s
	}
	return items[0]
}

// IndexedCount 返回 `prefix.*` 的条目数。
//
// 优先读 `<prefix>.CNT`（原引擎用它跳过扫描）；否则取最大下标 + 1。
// 这是"表项数量"的唯一权威来源：立绘层数、BGM 条目都靠它。
func (c *GameexeConfig) IndexedCount(prefix string) int {
	nk := gameexeNormalizeKey(prefix)
	if v, ok := c.GetI64(nk + ".CNT"); ok && v >= 0 {
		return int(v)
	}
	parts := gameexeSplitKeyParts(nk)
	maxIdx := -1
	for i := range c.Entries {
		e := &c.Entries[i]
		if len(e.KeyParts) < len(parts)+1 {
			continue
		}
		match := true
		for j := range parts {
			if e.KeyParts[j] != parts[j] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		idx, err := strconv.Atoi(e.KeyParts[len(parts)])
		if err != nil {
			continue
		}
		if idx > maxIdx {
			maxIdx = idx
		}
	}
	if maxIdx < 0 {
		return 0
	}
	return maxIdx + 1
}

// GetPrefix 遍历所有以 prefix 开头的 entry（用于枚举表）。
func (c *GameexeConfig) GetPrefix(prefix string, fn func(e *GameexeEntry) bool) {
	parts := gameexeSplitKeyParts(gameexeNormalizeKey(prefix))
	for i := range c.Entries {
		e := &c.Entries[i]
		if len(e.KeyParts) < len(parts) {
			continue
		}
		match := true
		for j := range parts {
			if e.KeyParts[j] != parts[j] {
				match = false
				break
			}
		}
		if match && !fn(e) {
			return
		}
	}
}

// --- 解码 ---------------------------------------------------------------

// GameexeDecodeReport 记录命中的路径，便于 engine.log 排查。
type GameexeDecodeReport struct {
	Encoding  GameexeTextEncoding
	AppliedXOR []AngouStepKind
	UsedLZSS  bool
}

// DecodeGameexeDat 按原引擎的尝试顺序解码 Gameexe.dat 字节。
func DecodeGameexeDat(raw []byte, opt *GameexeOptions) (string, GameexeDecodeReport, error) {
	var rep GameexeDecodeReport
	if opt == nil {
		def := DefaultGameexeOptions()
		opt = &def
	}
	// 1. 带 8 字节头的现代格式。
	if text, r, err := gameexeDecodeWithHeader(raw, opt); err == nil {
		return text, r, nil
	}
	// 2. 纯文本。
	if text, enc, err := gameexeDecodeTextGuess(raw); err == nil {
		return text, GameexeDecodeReport{Encoding: enc}, nil
	}
	// 3. LZSS 包裹。
	if opt.TryLZSS {
		var dec Decoder
		if unpacked, err := dec.UnpackLenient(raw); err == nil {
			if text, enc, err := gameexeDecodeTextGuess(unpacked); err == nil {
				return text, GameexeDecodeReport{Encoding: enc, UsedLZSS: true}, nil
			}
		}
	}
	// 4. key.toml 的异或链（可叠加 LZSS）。
	chain := gameexeBuildChain(opt)
	if len(chain.Steps) == 0 {
		return "", rep, ErrGameexeDecode
	}
	buf := make([]byte, len(raw))
	copy(buf, raw)
	chain.ApplyInPlace(buf)
	rep.AppliedXOR = chain.Describe()
	if text, enc, err := gameexeDecodeTextGuess(buf); err == nil {
		rep.Encoding = enc
		return text, rep, nil
	}
	if opt.TryLZSS {
		var dec Decoder
		if unpacked, err := dec.UnpackLenient(buf); err == nil {
			if text, enc, err := gameexeDecodeTextGuess(unpacked); err == nil {
				rep.Encoding = enc
				rep.UsedLZSS = true
				return text, rep, nil
			}
		}
	}
	return "", rep, ErrGameexeDecode
}

func gameexeBuildChain(opt *GameexeOptions) *AngouChain {
	chain := &AngouChain{}
	order := opt.ChainOrder
	if len(order) == 0 {
		order = []AngouStepKind{AngouExeKey16, AngouBaseCode, AngouGameCode}
	}
	for _, kind := range order {
		switch kind {
		case AngouExeKey16:
			if opt.HasExeKey16 {
				key := make([]byte, 16)
				copy(key, opt.ExeKey16[:])
				// 构造路径统一走 NewAngouStep：空 key 在这里被守卫挡住，
				// 若将来守卫放宽，ErrAngouEmptyKey 会在这里被显式处理而不是静默空转。
				if step, err := NewAngouStep(kind, key); err == nil {
					chain.Steps = append(chain.Steps, step)
				}
			}
		case AngouBaseCode:
			if len(opt.BaseAngouCode) > 0 {
				if step, err := NewAngouStep(kind, opt.BaseAngouCode); err == nil {
					chain.Steps = append(chain.Steps, step)
				}
			}
		case AngouGameCode:
			if opt.HasGameCode && len(opt.GameAngouCode) > 0 {
				if step, err := NewAngouStep(kind, opt.GameAngouCode); err == nil {
					chain.Steps = append(chain.Steps, step)
				}
			}
		}
	}
	return chain
}

// gameexeDecodeWithHeader 处理 `[i32 version][i32 exe_angou_mode][body]`。
//
// 注意 base code 在这一步不参与：头格式只应用 exe 密钥与 game code，
// base code 是无头旧格式的兜底层。照抄原引擎，不要"顺带补上"。
func gameexeDecodeWithHeader(raw []byte, opt *GameexeOptions) (string, GameexeDecodeReport, error) {
	var rep GameexeDecodeReport
	if len(raw) < 8 {
		return "", rep, ErrGameexeShort
	}
	_ = int32(uint32(raw[0]) | uint32(raw[1])<<8 | uint32(raw[2])<<16 | uint32(raw[3])<<24)
	mode := int32(uint32(raw[4]) | uint32(raw[5])<<8 | uint32(raw[6])<<16 | uint32(raw[7])<<24)
	body := raw[8:]

	if mode != 0 && opt.HasExeKey16 {
		buf := make([]byte, len(body))
		copy(buf, body)
		XORCycleInPlace(buf, opt.ExeKey16[:])
		rep.AppliedXOR = append(rep.AppliedXOR, AngouExeKey16)
		if opt.HasGameCode && len(opt.GameAngouCode) > 0 {
			XORCycleInPlace(buf, opt.GameAngouCode)
			rep.AppliedXOR = append(rep.AppliedXOR, AngouGameCode)
		}
		if opt.TryLZSS {
			var dec Decoder
			if unpacked, err := dec.UnpackLenient(buf); err == nil {
				if text, enc, err := gameexeDecodeTextGuess(unpacked); err == nil {
					rep.Encoding, rep.UsedLZSS = enc, true
					return text, rep, nil
				}
			}
		}
		if text, enc, err := gameexeDecodeTextGuess(buf); err == nil {
			rep.Encoding = enc
			return text, rep, nil
		}
		return "", rep, ErrGameexeDecode
	}
	if opt.HasGameCode && len(opt.GameAngouCode) > 0 {
		buf := make([]byte, len(body))
		copy(buf, body)
		XORCycleInPlace(buf, opt.GameAngouCode)
		rep.AppliedXOR = append(rep.AppliedXOR, AngouGameCode)
		if opt.TryLZSS {
			var dec Decoder
			if unpacked, err := dec.UnpackLenient(buf); err == nil {
				if text, enc, err := gameexeDecodeTextGuess(unpacked); err == nil {
					rep.Encoding, rep.UsedLZSS = enc, true
					return text, rep, nil
				}
			}
		}
		if text, enc, err := gameexeDecodeTextGuess(buf); err == nil {
			rep.Encoding = enc
			return text, rep, nil
		}
		return "", rep, ErrGameexeDecode
	}
	if opt.TryLZSS {
		var dec Decoder
		if unpacked, err := dec.UnpackLenient(body); err == nil {
			if text, enc, err := gameexeDecodeTextGuess(unpacked); err == nil {
				rep.Encoding, rep.UsedLZSS = enc, true
				return text, rep, nil
			}
		}
	}
	if text, enc, err := gameexeDecodeTextGuess(body); err == nil {
		rep.Encoding = enc
		return text, rep, nil
	}
	return "", rep, ErrGameexeDecode
}

// gameexeDecodeTextGuess 依次尝试 UTF-16LE、Shift-JIS、UTF-8，并用
// "前 200 行里至少 3 行以 # 开头"作为"这确实是 Gameexe.dat"的判据。
//
// 为什么必须有这个判据：三种编码都可能"技术上解码成功"，随便一段二进制
// 也可能被当成 UTF-8；没有内容校验时错误路径会被当成成功，后面的配置
// 查询就全部落空（表现为游戏能开但所有布局都是默认值）。
func gameexeDecodeTextGuess(raw []byte) (string, GameexeTextEncoding, error) {
	if s, ok := gameexeDecodeUTF16LE(raw); ok && gameexeLooksLike(s) {
		return s, GameexeUTF16LE, nil
	}
	if s, ok := gameexeDecodeShiftJIS(raw); ok && gameexeLooksLike(s) {
		return s, GameexeShiftJIS, nil
	}
	if utf8Valid(raw) && gameexeLooksLike(string(raw)) {
		return string(raw), GameexeUTF8, nil
	}
	return "", 0, ErrGameexeDecode
}

func utf8Valid(b []byte) bool {
	return utf8.Valid(b)
}

func gameexeDecodeUTF16LE(raw []byte) (string, bool) {
	if len(raw) < 2 {
		return "", false
	}
	start := 0
	hasBOM := false
	if raw[0] == 0xFF && raw[1] == 0xFE {
		start, hasBOM = 2, true
	}
	if !hasBOM {
		// 无 BOM 时用"奇数位字节为 0 的比例 >= 30%"判定：UTF-16LE 的
		// 日文/ASCII 混排文本在高字节上几乎全是 0，二进制数据不会。
		zeroOdd, totalOdd := 0, 0
		for i := 1; i < len(raw); i += 2 {
			totalOdd++
			if raw[i] == 0 {
				zeroOdd++
			}
		}
		if totalOdd > 0 && float64(zeroOdd)/float64(totalOdd) < 0.30 {
			return "", false
		}
	}
	units := make([]uint16, 0, (len(raw)-start)/2)
	for i := start; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	return string(utf16.Decode(units)), true
}

func gameexeDecodeShiftJIS(raw []byte) (string, bool) {
	out, err := japanese.ShiftJIS.NewDecoder().Bytes(raw)
	if err != nil {
		return "", false
	}
	return string(out), true
}

func gameexeLooksLike(s string) bool {
	cnt := 0
	lines := 0
	for len(s) > 0 && lines < 200 {
		nl := strings.IndexByte(s, '\n')
		var line string
		if nl < 0 {
			line, s = s, ""
		} else {
			line, s = s[:nl], s[nl+1:]
		}
		lines++
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			cnt++
			if cnt >= 3 {
				return true
			}
		}
	}
	return false
}

