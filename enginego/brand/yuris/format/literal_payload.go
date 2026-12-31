package format

// 脚本文本常量（`0x4D` 记录）的运行时重写（对应参考 yu-format/src/literal.rs）。
//
// YSTB 的字符串常量窗口形如 `M + u16 len + 内容`；内容可以是相邻的多个引号
// 段（`"a" "b"`）。翻译表以 `(script_id, pc, window, segment)` 定位其中一段，
// 这里按字节重写并更新每条 `M` 记录的 u16 长度。
//
// 与剧本 DSL 一样，引号/反斜杠的识别必须按 codec 前导表步进，否则双字节
// 字符的尾字节会被误当语法；译文中的单字节引号/反斜杠要转义。

// LiteralSegment 是一条要替换的段（段号 = 该窗口 payload 内所有引号段的出现顺序）。
type LiteralSegment struct {
	Segment uint32
	Bytes   []byte
}

// LiteralRewriteError 是重写失败原因（调用方保留原载荷并报告）。
type LiteralRewriteError string

func (e LiteralRewriteError) Error() string { return string(e) }

// 重写失败的两类原因（与参考 Same 文本一致）。
var (
	// ErrLiteralMalformed 表示 `M`/表达式记录头越界，或引号段未闭合。
	ErrLiteralMalformed = LiteralRewriteError("字符串常量记录头/引号段不完整")
	// ErrLiteralTooLong 表示替换后 `M` 内容超过 u16 长度上限。
	ErrLiteralTooLong = LiteralRewriteError("替换后字符串常量超过 u16 长度上限")
)

// LiteralRewrite 是重写结果。
type LiteralRewrite struct {
	// Payload 为 nil 表示没有任何段命中，调用方保留原载荷。
	Payload []byte
	Applied int
	// Missing 是请求里段号超过该窗口实际段数（坐标过期）的数量。
	Missing int
}

// literalStep 按 codec 推进一个字符（语法扫描与译文转义共用）。
//
// 与参考 `yu-format/src/literal.rs::step` 同口径：ASCII 一律 1；其余按
// **前导表**整对前进（`CharLenAt`），不校验尾字节。这一点必须与导出侧
// （`literal::segments`）完全一致，否则段号会错位、译文落到别的引号段；
// 同时它也保证 CP932 隧道码的低位尾字节（0x22 引号 / 0x5C 反斜杠）不被当
// 语法拆开 —— 隧道码的前导字节本身就在 0x81..=0x9F / 0xE0..=0xFC 区间内。
//
// `tunnel` 非 nil 时先查 active 隧道对（对非 CP932 前导表的路线更稳），未
// 命中再回落到前导表。
func literalStep(codec Codec, tunnel *TunnelTable, bytes []byte, at int) int {
	if at < 0 || at >= len(bytes) {
		return 1
	}
	if bytes[at] < 0x80 {
		return 1
	}
	if tunnel != nil && at+1 < len(bytes) {
		if _, ok := tunnel.CharFor([2]byte{bytes[at], bytes[at+1]}); ok {
			return 2
		}
	}
	w := codec.CharLenAt(bytes, at)
	if w < 1 {
		w = 1
	}
	return w
}

// literalQuotedSpans 返回引号段（不含引号）的内部 span，按出现顺序。
func literalQuotedSpans(codec Codec, tunnel *TunnelTable, content []byte) ([]int, []int, error) {
	var starts, ends []int
	i := 0
	for i < len(content) {
		b := content[i]
		if b != '"' && b != '`' && b != '\'' {
			i += literalStep(codec, tunnel, content, i)
			continue
		}
		start := i + 1
		j := start
		closed := -1
		for j < len(content) {
			if content[j] == '\\' && j+1 < len(content) {
				// 收尾位（`limit - 1`）的 `\` + 界定符是官方字面量的真收尾
				// （内容 = 一个 `\`，如 `<v555-kuro>` `es_fontcg.yst@358`
				// 的 `22 5c 22`）：界定符优先闭合。段内 `\"` 是翻译重写器
				// 转义的引号，成对跳过。与 `rt::expr` 的解码规则同一口径。
				if j+1 == len(content)-1 && content[j+1] == b {
					closed = j + 1
					break
				}
				j += 2
				continue
			}
			if content[j] == b {
				closed = j
				break
			}
			j += literalStep(codec, tunnel, content, j)
		}
		if closed < 0 {
			return nil, nil, ErrLiteralMalformed
		}
		starts = append(starts, start)
		ends = append(ends, closed)
		i = closed + 1
	}
	return starts, ends, nil
}

// literalEscape 转义译文中的**单字节**引号/反斜杠；双字节字符整体保留。
func literalEscape(codec Codec, tunnel *TunnelTable, bytes []byte, quote byte) []byte {
	out := make([]byte, 0, len(bytes)+4)
	at := 0
	for at < len(bytes) {
		width := literalStep(codec, tunnel, bytes, at)
		if width > len(bytes)-at {
			width = len(bytes) - at
		}
		if width == 1 && (bytes[at] == quote || bytes[at] == '\\') {
			out = append(out, '\\')
		}
		out = append(out, bytes[at:at+width]...)
		at += width
	}
	return out
}

// LiteralSegments 枚举一个窗口 payload 里的引号段（段号跨所有 `0x4D` 记录连续）。
//
// 导出与运行时共用这一份记录解析：不把 `M` 头长度字节/非字符串记录里的
// 引号字节误当段；引号内按 codec 前导表步进。
func LiteralSegments(payload []byte, codec Codec) []LiteralSegment {
	return LiteralSegmentsWithTunnel(payload, codec, nil)
}

// LiteralSegmentsWithTunnel 是带 active 隧道表的枚举（隧道对优先于前导表）。
func LiteralSegmentsWithTunnel(payload []byte, codec Codec, tunnel *TunnelTable) []LiteralSegment {
	var out []LiteralSegment
	pos := 0
	var segment uint32
	for pos+3 <= len(payload) {
		op := payload[pos]
		declared := int(payload[pos+1]) | int(payload[pos+2])<<8
		end := pos + 3 + declared
		if end > len(payload) {
			break
		}
		if op == 0x4D {
			starts, ends, err := literalQuotedSpans(codec, tunnel, payload[pos+3:end])
			if err == nil {
				for k := range starts {
					out = append(out, LiteralSegment{
						Segment: segment,
						Bytes:   payload[pos+3+starts[k] : pos+3+ends[k]],
					})
					segment++
				}
			}
		}
		pos = end
	}
	return out
}

// RewriteLiteralPayload 按 `(segment, bytes)` 重写一个窗口 payload。
//
// 非 `0x4D` 记录按声明长度原样复制；`0x4D` 记录重写命中的引号段并更新 u16
// 长度。段号跨该 payload 内所有 `M` 记录连续计数，与导出侧一致。
func RewriteLiteralPayload(codec Codec, payload []byte, replacements []LiteralSegment) (LiteralRewrite, error) {
	return RewriteLiteralPayloadWithTunnel(codec, payload, nil, replacements)
}

// RewriteLiteralPayloadWithTunnel 与 RewriteLiteralPayload 相同，但在语法扫描
// 与译文转义时**优先识别 active 隧道对**。
//
// 必须传 tunnel 的理由：官方分配算法的尾字节落在 `0x01..=0x3F`，含界定符
// `"`(0x22) 与反斜杠 `\`(0x5C)。若不先查 `CharFor`，`0x81 0x22` 这样的合法
// 隧道对会被当成未闭合引号，译文载体字提前终止。
func RewriteLiteralPayloadWithTunnel(codec Codec, payload []byte, tunnel *TunnelTable, replacements []LiteralSegment) (LiteralRewrite, error) {
	var result LiteralRewrite
	out := make([]byte, 0, len(payload)+16)
	pos := 0
	var segment uint32
	used := make([]bool, len(replacements))
	applied := 0
	for pos < len(payload) {
		if pos+3 > len(payload) {
			return result, ErrLiteralMalformed
		}
		op := payload[pos]
		declared := int(payload[pos+1]) | int(payload[pos+2])<<8
		end := pos + 3 + declared
		if end > len(payload) {
			return result, ErrLiteralMalformed
		}
		if op != 0x4D {
			out = append(out, payload[pos:end]...)
			pos = end
			continue
		}
		content := payload[pos+3 : end]
		starts, ends, err := literalQuotedSpans(codec, tunnel, content)
		if err != nil {
			return result, err
		}
		rewritten := make([]byte, 0, len(content)+16)
		cursor := 0
		for k := range starts {
			rewritten = append(rewritten, content[cursor:starts[k]]...)
			quote := content[starts[k]-1]
			inner := content[starts[k]:ends[k]]
			matched := -1
			for idx := range replacements {
				if !used[idx] && replacements[idx].Segment == segment {
					matched = idx
					break
				}
			}
			if matched >= 0 {
				used[matched] = true
				applied++
				rewritten = append(rewritten, literalEscape(codec, tunnel, replacements[matched].Bytes, quote)...)
			} else {
				rewritten = append(rewritten, inner...)
			}
			cursor = ends[k]
			segment++
		}
		rewritten = append(rewritten, content[cursor:]...)
		if len(rewritten) > 0xFFFF {
			return result, ErrLiteralTooLong
		}
		out = append(out, 0x4D, byte(len(rewritten)), byte(len(rewritten)>>8))
		out = append(out, rewritten...)
		pos = end
	}
	for idx := range replacements {
		if !used[idx] {
			result.Missing++
		}
	}
	result.Applied = applied
	if applied > 0 {
		result.Payload = out
	}
	return result, nil
}
