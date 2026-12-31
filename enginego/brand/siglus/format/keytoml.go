package format

// key.toml 解析与无损改写（crates/siglus_assets/src/key_toml.rs）。
//
// key.toml 是**玩家/发行方**放在游戏目录根部的可选配置文件，用于给加了密的
// 作品补密钥。它不在游戏发行包里，格式是宽松手写的 TOML 子集：
//
//	key = [0x01, ..., 0x16]        # 16 字节 exe 密钥（数组）
//	key_hex = "0011...EEFF"        # 同上，十六进制串写法
//	base_angou_code = [0x.., ...]  # 引擎基础异或表
//	game_angou_code = [0x.., ...]  # 作品异或表
//	chain_order = ["exe", "base", "game"]
//	override_string_encryption = xor | none | mdl
//	emote_key = 0x89ABCDEF         # E-mote PSB 密钥
//
// 两个要点：
//   - 解析器刻意宽松（未知的 override_string_encryption 值落到 Mdl 自动检测，
//     而不是让整个 key.toml 变致命），因为玩家手改格式出错时应当"尽量能玩"。
//   - 写回器（UpdateKey16/UpdateEmoteKey）必须**保留所有无关行与注释**：这是
//     玩家自己写的文件，覆盖它等于丢掉用户数据。这类"文本改写"逻辑在有
//     TOML 表头时要把新键插到根位置，否则会被静默归入最后一个表。

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	ErrKeyTomlKeySize  = errors.New("key.toml: key must contain exactly 16 bytes")
	ErrKeyTomlHex      = errors.New("key.toml: invalid hex")
	ErrKeyTomlByte     = errors.New("key.toml: byte out of range")
	ErrKeyTomlEmptyArr = errors.New("key.toml: array is empty")
	ErrKeyTomlChain    = errors.New("key.toml: unknown chain_order item")
	ErrKeyTomlDWORD    = errors.New("key.toml: invalid DWORD")
)

// KeyTomlConfig 是解析结果。OverrideStrings 缺省为 Xor（历史行为）。
type KeyTomlConfig struct {
	ExeKey16        [16]byte
	HasExeKey16     bool
	BaseAngouCode   []byte
	GameAngouCode   []byte
	HasGameCode     bool
	ChainOrder      []AngouStepKind
	OverrideStrings StringEncryptionOverride
	EmoteKey        uint32
	HasEmoteKey     bool
}

// FindCaseInsensitiveChild 在 parent 下按大小写不敏感查找文件；多个命中视为冲突。
//
// Android 的公共存储是大小写敏感的，而游戏发行包按 Windows 习惯可能把
// key.toml 写成 KEY.TOML；精确匹配优先，之后才做一次目录扫描（目录条目少，
// 一次 ReadDir 足够）。
func FindCaseInsensitiveChild(parent, name string) (string, bool, error) {
	exact := filepath.Join(parent, name)
	if info, err := os.Stat(exact); err == nil && info.Mode().IsRegular() {
		return exact, true, nil
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	var matches []string
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) && e.Type().IsRegular() {
			matches = append(matches, filepath.Join(parent, e.Name()))
		}
	}
	switch len(matches) {
	case 0:
		return "", false, nil
	case 1:
		return matches[0], true, nil
	default:
		return "", false, fmt.Errorf("case-insensitive path conflict for %s under %s", name, parent)
	}
}

// LoadKeyTomlFromDir 读取 <dir>/key.toml（大小写不敏感）；文件不存在返回 nil。
func LoadKeyTomlFromDir(dir string) (*KeyTomlConfig, error) {
	path, ok, err := FindCaseInsensitiveChild(dir, "key.toml")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseKeyToml(string(text))
}

// ParseKeyToml 解析完整配置。
func ParseKeyToml(text string) (*KeyTomlConfig, error) {
	cfg := &KeyTomlConfig{OverrideStrings: StringsOverrideXor}
	if bytes, ok, err := parseNamedBytes(text, "key", "key_hex"); err != nil {
		return nil, err
	} else if ok {
		if len(bytes) != 16 {
			return nil, fmt.Errorf("%w: got %d", ErrKeyTomlKeySize, len(bytes))
		}
		copy(cfg.ExeKey16[:], bytes)
		cfg.HasExeKey16 = true
	}
	var err error
	if cfg.BaseAngouCode, _, err = parseNamedBytes(text, "base_angou_code", "base_angou_hex"); err != nil {
		return nil, err
	}
	if cfg.GameAngouCode, cfg.HasGameCode, err = parseNamedBytes(text, "game_angou_code", "game_angou_hex"); err != nil {
		return nil, err
	}
	if cfg.ChainOrder, err = parseChainOrder(text); err != nil {
		return nil, err
	}
	cfg.OverrideStrings = parseStringEncryptionOverride(text)
	if cfg.EmoteKey, cfg.HasEmoteKey, err = parseEmoteKey(text); err != nil {
		return nil, err
	}
	return cfg, nil
}

// parseNamedBytes 先找数组键，再找十六进制键。
func parseNamedBytes(text, key, altHexKey string) ([]byte, bool, error) {
	if raw, ok := collectRHSForKey(text, key); ok {
		b, err := parseBytesValue(raw, key)
		return b, b != nil && err == nil, err
	}
	if raw, ok := collectRHSForKey(text, altHexKey); ok {
		b, err := parseHexValue(raw, altHexKey)
		return b, b != nil && err == nil, err
	}
	return nil, false, nil
}

// collectRHSForKey 收集某个键的右值，数组可以跨行（标量不得吞下一行）。
//
// 注意这里的注释剥离是**不识别引号**的 `split('#')`——与原实现一致。
// 写回路径用另一个 quote-aware 的 commentStart，两者不能混用：解析只能
// 接受更宽松的写法，写回则必须精确保留引号内的 `#`。
func collectRHSForKey(text, key string) (string, bool) {
	var out strings.Builder
	collecting := false
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.SplitN(rawLine, "#", 2)[0])
		if line == "" {
			continue
		}
		if !collecting {
			lhs, rhs, ok := strings.Cut(line, "=")
			if !ok || strings.TrimSpace(lhs) != key {
				continue
			}
			collecting = true
			out.WriteString(strings.TrimSpace(rhs))
			// 只有数组跨行；标量键不能把后续赋值吞进自己的十六进制串。
			if !strings.HasPrefix(strings.TrimLeft(rhs, " \t"), "[") || strings.Contains(rhs, "]") {
				break
			}
		} else {
			out.WriteByte(' ')
			out.WriteString(line)
			if strings.Contains(line, "]") {
				break
			}
		}
	}
	s := out.String()
	return s, s != ""
}

func extractBracketed(raw string) (inner string, ok bool) {
	start := strings.IndexByte(raw, '[')
	if start < 0 {
		return "", false
	}
	rel := strings.IndexByte(raw[start+1:], ']')
	if rel < 0 {
		return "", false
	}
	return raw[start+1 : start+1+rel], true
}

func parseBytesValue(raw, key string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if strings.Contains(raw, "[") {
		inner, ok := extractBracketed(raw)
		if !ok {
			return nil, fmt.Errorf("key.toml: %s array missing closing ]", key)
		}
		return parseByteArray(inner, key)
	}
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		b, err := ParseHexBytes(raw[1 : len(raw)-1])
		if err != nil {
			return nil, fmt.Errorf("key.toml: invalid hex for %s: %w", key, err)
		}
		return b, nil
	}
	return nil, nil
}

func parseHexValue(raw, key string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	inner := strings.Trim(raw, "\"")
	b, err := ParseHexBytes(inner)
	if err != nil {
		return nil, fmt.Errorf("key.toml: invalid hex for %s: %w", key, err)
	}
	return b, nil
}

// ParseHexBytes 过滤出 ASCII 十六进制字符后按两位一组解析。
//
// 原实现的过滤是"静默忽略非 hex 字符"（空格、下划线、引号、0x 前缀都丢掉），
// 奇数长度才报错。这让玩家可以用任何分隔符写密钥；不要收紧成严格格式，
// 否则原本能开的作品会开始报 key.toml 无效。
func ParseHexBytes(s string) ([]byte, error) {
	digits := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '0' && i+1 < len(s) && (s[i+1] == 'x' || s[i+1] == 'X'):
			i++
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
			digits = append(digits, c)
		}
	}
	if len(digits)%2 != 0 {
		return nil, fmt.Errorf("%w: odd digit count", ErrKeyTomlHex)
	}
	out := make([]byte, len(digits)/2)
	for i := 0; i < len(out); i++ {
		hi, ok1 := hexDigit(digits[i*2])
		lo, ok2 := hexDigit(digits[i*2+1])
		if !ok1 || !ok2 {
			return nil, ErrKeyTomlHex
		}
		out[i] = hi<<4 | lo
	}
	return out, nil
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func parseByteArray(inner, key string) ([]byte, error) {
	parts := strings.Split(inner, ",")
	out := make([]byte, 0, len(parts))
	for _, part := range parts {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, "0x") || strings.HasPrefix(tok, "0X") {
			v, err := strconv.ParseUint(tok[2:], 16, 8)
			if err != nil {
				return nil, fmt.Errorf("key.toml: invalid hex byte %s", tok)
			}
			out = append(out, byte(v))
			continue
		}
		v, err := strconv.ParseUint(tok, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("key.toml: invalid byte %s", tok)
		}
		if v > 0xFF {
			return nil, fmt.Errorf("%w: %s", ErrKeyTomlByte, tok)
		}
		out = append(out, byte(v))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrKeyTomlEmptyArr, key)
	}
	return out, nil
}

// parseChainOrder 解析链路顺序；空项跳过，全部为空视作未配置。
func parseChainOrder(text string) ([]AngouStepKind, error) {
	raw, ok := collectRHSForKey(text, "chain_order")
	if !ok {
		return nil, nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	inner := raw
	if strings.Contains(raw, "[") {
		var bracketed bool
		inner, bracketed = extractBracketed(raw)
		if !bracketed {
			return nil, errors.New("key.toml: chain_order missing closing ]")
		}
	}
	var out []AngouStepKind
	for _, part := range strings.Split(inner, ",") {
		tok := strings.Trim(strings.TrimSpace(part), "\"'")
		if tok == "" {
			continue
		}
		switch strings.ToLower(tok) {
		case "exe", "exe_key16":
			out = append(out, AngouExeKey16)
		case "base", "base_code":
			out = append(out, AngouBaseCode)
		case "game", "game_code":
			out = append(out, AngouGameCode)
		default:
			return nil, fmt.Errorf("%w: %s", ErrKeyTomlChain, tok)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// parseStringEncryptionOverride：未知值刻意落到 Mdl（自动检测），不报错。
func parseStringEncryptionOverride(text string) StringEncryptionOverride {
	raw, ok := collectScalarRHSForKey(text, "override_string_encryption")
	if !ok {
		return StringsOverrideXor
	}
	raw = strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "\"'"))
	switch strings.ToLower(raw) {
	case "xor":
		return StringsOverrideXor
	case "none":
		return StringsOverrideNone
	default:
		return StringsOverrideMdl
	}
}

func parseEmoteKey(text string) (uint32, bool, error) {
	raw, ok := collectScalarRHSForKey(text, "emote_key")
	if !ok {
		return 0, false, nil
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false, nil
	}
	raw = strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "\"'"))
	raw = strings.ReplaceAll(raw, "_", "")
	var v uint64
	var err error
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		v, err = strconv.ParseUint(raw[2:], 16, 32)
	} else {
		v, err = strconv.ParseUint(raw, 10, 32)
	}
	if err != nil {
		return 0, false, fmt.Errorf("%w: %s", ErrKeyTomlDWORD, raw)
	}
	return uint32(v), true, nil
}

// commentStart 返回引号外 `#` 的下标；引号内 `#` 不算注释（写回路径用）。
func commentStart(line string) int {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && quote == '"' {
			escaped = true
			continue
		}
		switch ch {
		case '"', '\'':
			if quote == ch {
				quote = 0
			} else if quote == 0 {
				quote = ch
			}
		case '#':
			if quote == 0 {
				return i
			}
		}
	}
	return -1
}

func collectScalarRHSForKey(text, key string) (string, bool) {
	for _, rawLine := range strings.Split(text, "\n") {
		cs := commentStart(rawLine)
		code := rawLine
		if cs >= 0 {
			code = rawLine[:cs]
		}
		lhs, rhs, ok := strings.Cut(code, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(lhs) == key {
			return strings.TrimSpace(rhs), true
		}
	}
	return "", false
}

func assignmentEqForKey(line, key string) (int, bool) {
	cs := commentStart(line)
	code := line
	if cs >= 0 {
		code = line[:cs]
	}
	eq := strings.IndexByte(code, '=')
	if eq < 0 {
		return 0, false
	}
	return eq, strings.TrimSpace(code[:eq]) == key
}

// --- 无损写回 ---------------------------------------------------------------

// UpdateKey16TomlText 在保留无关行与注释的前提下替换/插入 16 字节密钥。
//
// 原实现会优先更新已存在的 `key` 赋值，其次 `key_hex`；都没有时插入
// `key = [...]`。有 TOML 表头时插入到根部（表头之前），否则追加到文件尾。
func UpdateKey16TomlText(text string, key [16]byte) string {
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	keyArray := formatKey16Array(key)
	var hexStr strings.Builder
	for _, b := range key {
		fmt.Fprintf(&hexStr, "%02X", b)
	}

	lines := splitInclusiveLines(text)
	hasKey := false
	for _, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		if _, ok := assignmentEqForKey(body, "key"); ok {
			hasKey = true
			break
		}
	}
	targetName := "key_hex"
	if hasKey {
		targetName = "key"
	}
	targetIdx := -1
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		if _, ok := assignmentEqForKey(body, targetName); ok {
			targetIdx = i
			break
		}
	}

	if targetIdx >= 0 {
		line := lines[targetIdx]
		bodyWithCR := strings.TrimSuffix(line, "\n")
		body := strings.TrimSuffix(bodyWithCR, "\r")
		eq, _ := assignmentEqForKey(body, targetName)
		comment := commentStart(body)
		if comment < 0 {
			comment = len(body)
		}
		rhs := body[eq+1 : comment]
		leadingWS := rhs[:len(rhs)-len(strings.TrimLeft(rhs, " \t"))]
		trailingWS := rhs[len(strings.TrimRight(rhs, " \t")):]

		replacement := keyArray
		if targetName == "key_hex" {
			replacement = "\"" + hexStr.String() + "\""
		}

		endIdx := targetIdx
		if targetName == "key" && strings.Contains(rhs, "[") && !strings.Contains(rhs, "]") {
			for idx := targetIdx + 1; idx < len(lines); idx++ {
				candidate := strings.TrimRight(lines[idx], "\r\n")
				code := candidate
				if cs := commentStart(candidate); cs >= 0 {
					code = candidate[:cs]
				}
				trimmed := strings.TrimSpace(code)
				if strings.Contains(trimmed, "]") {
					endIdx = idx
					break
				}
				if strings.HasPrefix(trimmed, "[") || strings.Contains(trimmed, "=") {
					break
				}
			}
		}

		var out strings.Builder
		for _, item := range lines[:targetIdx] {
			out.WriteString(item)
		}
		out.WriteString(body[:eq+1])
		out.WriteString(leadingWS)
		out.WriteString(replacement)
		out.WriteString(trailingWS)
		out.WriteString(body[comment:])
		switch {
		case strings.HasSuffix(line, "\r\n"):
			out.WriteString("\r\n")
		case strings.HasSuffix(line, "\n"):
			out.WriteString("\n")
		}
		for _, item := range lines[endIdx+1:] {
			out.WriteString(item)
		}
		return out.String()
	}

	assignment := "key = " + keyArray + newline
	return insertRootSetting(text, assignment, newline)
}

func formatKey16Array(key [16]byte) string {
	var sb strings.Builder
	sb.WriteByte('[')
	for i, b := range key {
		if i > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(&sb, "0x%02X", b)
	}
	sb.WriteByte(']')
	return sb.String()
}

// splitInclusiveLines 保留行尾（与 Rust 的 split_inclusive('\n') 等价）。
func splitInclusiveLines(text string) []string {
	if text == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			out = append(out, text[start:i+1])
			start = i + 1
		}
	}
	if start < len(text) {
		out = append(out, text[start:])
	}
	return out
}

func containsTomlTableHeader(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		code := line
		if cs := commentStart(line); cs >= 0 {
			code = line[:cs]
		}
		code = strings.TrimSpace(code)
		if strings.HasPrefix(code, "[") && strings.HasSuffix(code, "]") && !strings.Contains(code, "=") {
			return true
		}
	}
	return false
}

func rootSettingInsertionOffset(text string) int {
	offset := 0
	for _, line := range splitInclusiveLines(text) {
		body := strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimSpace(body)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			offset += len(line)
			continue
		}
		break
	}
	return offset
}

// insertRootSetting 在正确的 TOML 根位置插入一条设置。
//
// 有表头时必须插到第一个表头之前：追加到文件尾会把它归进最后一个表，
// 解析器读不到（表现为"明明写了 key 却一直解不开")。
func insertRootSetting(text, assignment, newline string) string {
	if containsTomlTableHeader(text) {
		at := rootSettingInsertionOffset(text)
		var sb strings.Builder
		sb.Grow(len(text) + len(assignment) + len(newline))
		sb.WriteString(text[:at])
		if at != 0 && !strings.HasSuffix(sb.String(), "\n") {
			sb.WriteString(newline)
		}
		sb.WriteString(assignment)
		sb.WriteString(text[at:])
		return sb.String()
	}
	out := text
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += newline
	}
	return out + assignment
}

// UpdateEmoteKeyTomlText 写回 emote_key（保留原有进制风格）。
func UpdateEmoteKeyTomlText(text string, key uint32) string {
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	var out strings.Builder
	out.Grow(len(text) + 32)
	replaced := false
	for _, lineWithNL := range splitInclusiveLines(text) {
		bodyWithCR := strings.TrimSuffix(lineWithNL, "\n")
		lineNL := "\n"
		if bodyWithCR == lineWithNL {
			lineNL = ""
		}
		body := strings.TrimSuffix(bodyWithCR, "\r")
		cr := ""
		if body != bodyWithCR {
			cr = "\r"
		}
		if !replaced {
			if eq, ok := assignmentEqForKey(body, "emote_key"); ok {
				comment := commentStart(body)
				if comment < 0 || eq < comment {
					if comment < 0 {
						comment = len(body)
					}
					rhs := body[eq+1 : comment]
					leadingWS := rhs[:len(rhs)-len(strings.TrimLeft(rhs, " \t"))]
					trailingWS := rhs[len(strings.TrimRight(rhs, " \t")):]
					value := formatU32Like(strings.TrimSpace(rhs), key)
					out.WriteString(body[:eq+1])
					out.WriteString(leadingWS)
					out.WriteString(value)
					out.WriteString(trailingWS)
					out.WriteString(body[comment:])
					out.WriteString(cr)
					out.WriteString(lineNL)
					replaced = true
					continue
				}
			}
		}
		out.WriteString(body)
		out.WriteString(cr)
		out.WriteString(lineNL)
	}
	if !replaced {
		assignment := fmt.Sprintf("emote_key = 0x%08X%s", key, newline)
		return insertRootSetting(out.String(), assignment, newline)
	}
	return out.String()
}

// formatU32Like 按旧值的进制风格格式化新值。
func formatU32Like(oldValue string, key uint32) string {
	old := strings.TrimSpace(strings.Trim(strings.TrimSpace(oldValue), "\"'"))
	if strings.HasPrefix(old, "0x") || strings.HasPrefix(old, "0X") {
		lower := false
		for i := 0; i < len(old); i++ {
			c := old[i]
			if c >= 'a' && c <= 'f' {
				lower = true
				break
			}
		}
		if lower {
			return fmt.Sprintf("0x%08x", key)
		}
		return fmt.Sprintf("0x%08X", key)
	}
	if old == "" {
		return fmt.Sprintf("0x%08X", key)
	}
	return strconv.FormatUint(uint64(key), 10)
}

// WriteKey16ToDir 把恢复出的密钥写回游戏目录的 key.toml（原子写：同目录
// 临时文件 + rename，避免写一半断电留下损坏的配置文件）。
//
// 已存在的 key.toml（大小写不敏感查找）保留无关行与注释，只替换密钥赋值
// （UpdateKey16TomlText）；不存在则新建。目录不可写时返回错误——调用方
// 应只记日志、用内存中的密钥继续本次打开，下次启动再恢复一次即可。
func WriteKey16ToDir(dir string, key [16]byte) (string, error) {
	target := filepath.Join(dir, "key.toml")
	if existing, ok, ferr := FindCaseInsensitiveChild(dir, "key.toml"); ferr == nil && ok {
		target = existing
	}
	text := ""
	if raw, err := os.ReadFile(target); err == nil {
		text = string(raw)
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("read existing key.toml: %w", err)
	}
	updated := UpdateKey16TomlText(text, key)
	if err := atomicWriteFile(target, []byte(updated)); err != nil {
		return "", err
	}
	return target, nil
}

// WriteEmoteKeyToDir 把 emote_key 写入 <dir>/key.toml（大小写不敏感定位，
// 不存在则新建），保留无关行与注释（Rust write_emote_key_to_project_dir）。
// 返回实际写入的路径。
func WriteEmoteKeyToDir(dir string, key uint32) (string, error) {
	target := filepath.Join(dir, "key.toml")
	if existing, ok, ferr := FindCaseInsensitiveChild(dir, "key.toml"); ferr == nil && ok {
		target = existing
	}
	if err := WriteEmoteKeyToFile(target, key); err != nil {
		return "", err
	}
	return target, nil
}

// WriteEmoteKeyToFile 把 emote_key 原子写入指定 key.toml（同目录临时文件 +
// fsync + rename；fsync 失败忽略，断电一致性尽力而为，Rust 同为 best-effort）。
func WriteEmoteKeyToFile(path string, key uint32) error {
	text := ""
	raw, err := os.ReadFile(path)
	if err == nil {
		text = string(raw)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read existing key.toml: %w", err)
	}
	return atomicWriteFile(path, []byte(UpdateEmoteKeyTomlText(text, key)))
}

func atomicWriteFile(path string, data []byte) error {
	parent := filepath.Dir(path)
	var perm os.FileMode
	if info, err := os.Stat(path); err == nil {
		if info.Mode()&0o222 == 0 {
			return fmt.Errorf("%s is read-only", path)
		}
		perm = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(parent, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后该路径不存在，Remove 是无操作
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if perm != 0 {
		_ = tmp.Chmod(perm) // 保留原文件权限位（Rust set_permissions 同路段）
	}
	_ = tmp.Sync() // best-effort fsync：rename 前落盘，失败不阻断替换
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	// 尽力 sync 父目录，让 rename 本身也落盘（目录不支持 sync 时忽略）。
	if d, err := os.Open(parent); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
