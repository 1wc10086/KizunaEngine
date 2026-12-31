package vfs

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/format"
)

// 文本编码：身份、字节结构扫描、确定性检测（对应参考 encoding.rs）。
//
// 本文件**不含码表**：只做字节级合法序分析 + 构成统计，因此零依赖、可审计、
// 结论可复现。码表到位后（format.Codec），解码器给出更强的汉字/假名证据；
// 接口不变。
//
// 检测算法（确定性）：
//  1. 固定候选顺序 Utf8/Cp932/Gbk/Big5；
//  2. 每个候选按自己的合法序规则扫描，统计双字节数、CP932 全角/半角假名数、
//     控制字节数、非法序列数；
//  3. 整数打分（百分之一为单位，无浮点、无平台差异）；
//  4. 平局裁决固定：preferred 与最高分差 ≤100 时取 preferred；未指定 preferred
//     且最高分不是 Cp932、Cp932 与最高分差 ≤100 时取 Cp932；再否则按候选顺序；
//  5. 结论、各候选得分与 decisive 标志一并返回，供 trace/golden 记录。
//
// 权重来自开源参考实现 YU-RIS-Script-Editor/core/encoding.py 的判据
// （假名强信号、CJK 弱正分、SJIS 近分优先、BOM 直判），这里重新实现为
// 字节结构版；因缺少码表，simplified_hint/traditional_hint 两项暂记为 0，
// 结论在短样本上可能不唯一 —— 此时 decisive == false，调用方应要求显式
// codec（与"绝不中途切换"一致）。

// TextEncoding 是检测阶段考虑的文本编码。
type TextEncoding int

const (
	EncUTF8 TextEncoding = iota
	EncCp932
	EncGbk
	EncBig5
)

// Candidates 是固定候选顺序（平局裁决依赖它）。
//
// 用数组而不用 slice：调用方可以按索引稳定比较；顺序是契约的一部分，
// 不允许就地重排。
var Candidates = [4]TextEncoding{EncUTF8, EncCp932, EncGbk, EncBig5}

func (e TextEncoding) String() string {
	switch e {
	case EncUTF8:
		return "utf-8"
	case EncCp932:
		return "cp932"
	case EncGbk:
		return "gbk"
	case EncBig5:
		return "big5"
	}
	return "unknown"
}

// AsCodec 返回资源名归一可用的编解码器；UTF-8 名不进 VFS 查找键。
func (e TextEncoding) AsCodec() (format.Codec, bool) {
	switch e {
	case EncCp932:
		return format.CodecCp932, true
	case EncGbk:
		return format.CodecGbk, true
	case EncBig5:
		return format.CodecBig5, true
	}
	return format.CodecCp932, false
}

// candidateIndex 返回在固定候选顺序中的位置；未知值返回 -1。
func candidateIndex(e TextEncoding) int {
	for i := range Candidates {
		if Candidates[i] == e {
			return i
		}
	}
	return -1
}

// Score 是单个候选的扫描统计与得分。
type Score struct {
	Encoding TextEncoding
	// Points 是 0..=10000 的百分制得分。
	Points int
	// DoubleBytes 是合法双字节字符数。
	DoubleBytes int
	// FullwidthKana 是 CP932 全角假名数（lead 0x82/0x83）；其它候选恒 0。
	FullwidthKana int
	// HalfwidthKana 是 CP932 半角假名数（0xA1..0xDF 单字节）；其它候选恒 0。
	HalfwidthKana int
	// Cjk 是近似 CJK 计数（双字节且不落在假名块）。
	Cjk int
	// Invalid 是非法序列数。
	Invalid int
	// Controls 是控制字节数（允许 \r\n\t）。
	Controls int
}

// Decision 是检测结论。
type Decision struct {
	// Encoding 是判定结果。
	Encoding TextEncoding
	// OnlyCandidate 表示是否只有这一个候选能解释输入。
	OnlyCandidate bool
	// Decisive 表示与次优的差距是否足以支撑自动判定（供 trace 审计）。
	Decisive bool
	// Bom 表示是否命中 UTF-8 BOM（命中时跳过打分）。
	Bom bool
	// Scores 是按固定候选顺序排列的得分。
	Scores [4]Score
}

// Codec 返回判定结果对应的 VFS 名字编解码器（UTF-8 名不支持）。
//
// Big5 与 GBK 前导区间相同、尾字节区间不同，因此也返回 true。
func (d Decision) Codec() (format.Codec, bool) { return d.Encoding.AsCodec() }

// EvidenceLine 是单行证据文本（进 trace/golden 头）。
func (d Decision) EvidenceLine() string {
	var b strings.Builder
	fmt.Fprintf(&b, "encoding=%s bom=%t only=%t decisive=%t",
		d.Encoding, d.Bom, d.OnlyCandidate, d.Decisive)
	for _, s := range d.Scores {
		fmt.Fprintf(&b, " | %s=%d (2B=%d kana=%d+%d cjk=%d bad=%d ctl=%d)",
			s.Encoding, s.Points, s.DoubleBytes, s.FullwidthKana, s.HalfwidthKana,
			s.Cjk, s.Invalid, s.Controls)
	}
	return b.String()
}

// DetectEncoding 检测文本编码。
//
// preferred 是调用方显式配置的编码（例如 CLI --codec）；它在与最高分接近
// （差 ≤100）时优先，但不会推翻明显更优的候选。未指定时按固定候选顺序裁决。
func DetectEncoding(bytes []byte, preferred *TextEncoding) Decision {
	if hasUTF8BOM(bytes) {
		scores := [4]Score{
			{Encoding: EncUTF8, Points: 10000},
			{Encoding: EncCp932},
			{Encoding: EncGbk},
			{Encoding: EncBig5},
		}
		return Decision{Encoding: EncUTF8, Decisive: true, Bom: true, Scores: scores}
	}

	scores := [4]Score{scanUTF8(bytes), scanCp932(bytes), scanGbk(bytes), scanBig5(bytes)}

	// 先按"非法序列 == 0"筛出可行候选：一个 candidate 连字节结构都解释不了，
	// 就没有资格参与打分排名（否则非法多反而可能因别的项拿高分）。
	var viable []int
	for i := range scores {
		if scores[i].Invalid == 0 {
			viable = append(viable, i)
		}
	}
	if len(viable) == 0 {
		enc := EncCp932
		if preferred != nil {
			enc = *preferred
		}
		return Decision{Encoding: enc, Scores: scores}
	}

	// 稳定排序：分数降序，同分保持候选顺序（不可用 sort.Slice，它不稳定）。
	ranked := viable
	sort.SliceStable(ranked, func(a, b int) bool {
		return scores[ranked[a]].Points > scores[ranked[b]].Points
	})

	top := ranked[0]
	margin := int(^uint(0) >> 1)
	if len(ranked) > 1 {
		margin = scores[top].Points - scores[ranked[1]].Points
	}

	chosen := top
	if preferred != nil {
		if idx := candidateIndex(*preferred); idx >= 0 && scores[idx].Invalid == 0 &&
			scores[top].Points-scores[idx].Points <= 100 {
			chosen = idx
		}
	} else if scores[top].Encoding != EncCp932 {
		// 未指定时 Cp932 近分优先（原版 SJIS 默认口径）。注意只在最高分不是
		// Cp932 时才考虑，否则会把明显更优的其它候选压回 Cp932。
		cp := candidateIndex(EncCp932)
		if scores[cp].Invalid == 0 && scores[top].Points-scores[cp].Points <= 100 {
			chosen = cp
		}
	}

	return Decision{
		Encoding:      scores[chosen].Encoding,
		OnlyCandidate: len(ranked) == 1,
		Decisive:      margin >= 100 || len(ranked) == 1,
		Scores:        scores,
	}
}

func hasUTF8BOM(bytes []byte) bool {
	return len(bytes) >= 3 && bytes[0] == 0xEF && bytes[1] == 0xBB && bytes[2] == 0xBF
}

// basePoints 是 ASCII 与可打印性带来的基础分。
//
// printable 用 b>=0x20 && b!=0x7f 统计（与参考一致，逐字节而非逐字符），
// 这样三个多字节候选的分母口径相同；非法/控制按固定倍率扣分。
func basePoints(bytes []byte, invalid, controls int) int {
	n := len(bytes)
	if n == 0 {
		n = 1
	}
	printable := 0
	for _, b := range bytes {
		if b >= 0x20 && b != 0x7F {
			printable++
		}
	}
	return 100*printable/n - 400*invalid - 800*controls
}

// isAllowedControl 报告 b 是否为文本里允许出现的控制字节。
func isAllowedControl(b byte) bool {
	return b == '\r' || b == '\n' || b == '\t'
}

// scanUTF8 按 UTF-8 合法序扫描并统计假名/CJK。
//
// 逐字节口径刻意与参考对齐（不是"更合理"的版本）：合法前缀的假名/CJK/控制
// 计数只在整段都能解析时才计入；一旦解析失败，参考会丢弃这些前缀统计，只在
// 尾部按字节重数控制与高位字节。因为这份得分参与布局判定与 golden 对拍，
// 不能自作主张改成"逐字符也保留前缀"。
func scanUTF8(bytes []byte) Score {
	s := Score{Encoding: EncUTF8}
	controls, fullwidth, cjk, doubles := 0, 0, 0, 0
	nonASCII := false

	i := 0
	ok := true
	for i < len(bytes) {
		r, w := utf8.DecodeRune(bytes[i:])
		if r == utf8.RuneError && w == 1 {
			ok = false
			break
		}
		switch {
		case (r >= 0x3040 && r <= 0x30FF) || (r >= 0x31F0 && r <= 0x31FF) || (r >= 0xFF66 && r <= 0xFF9F):
			fullwidth++
		case (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x4E00 && r <= 0x9FFF) ||
			(r >= 0xF900 && r <= 0xFAFF) || (r >= 0xAC00 && r <= 0xD7AF):
			cjk++
		}
		if r < 0x20 && r != '\r' && r != '\n' && r != '\t' {
			controls++
		}
		if r >= 0x80 {
			nonASCII = true
			doubles++
		}
		i += w
	}

	if !ok {
		// 参考口径：解析失败只计 1 个 invalid（不是逐字节计数），并丢弃前缀
		// 的假名/CJK/控制统计；失败点之后的每个控制字节各计 1，每个高位
		// 字节再各自计 1 个 invalid。
		s.Invalid = 1
		s.DoubleBytes = doubles
		s.Controls = 0
		for _, b := range bytes[i:] {
			if b < 0x20 && !isAllowedControl(b) {
				s.Controls++
			} else if b >= 0x80 {
				s.Invalid++
			}
		}
		s.Points = basePoints(bytes, s.Invalid, s.Controls) + 100
		return s
	}

	s.Controls = controls
	s.DoubleBytes = doubles
	s.FullwidthKana = fullwidth
	s.Cjk = cjk
	bonus := 0
	if nonASCII {
		bonus = 200
	}
	s.Points = basePoints(bytes, s.Invalid, controls) + 100 +
		150*fullwidth + 12*cjk + bonus
	return s
}

// scanCp932 按 CP932 合法序扫描。
//
// 0xA1..0xDF 是单字节半角片假名（GBK 同区间是尾字节），因此只给弱权重；
// lead 0x82/0x83 是全角假名，是最强信号（额外 +400）。
func scanCp932(bytes []byte) Score {
	s := Score{Encoding: EncCp932}
	i := 0
	for i < len(bytes) {
		b := bytes[i]
		if b < 0x80 {
			if b < 0x20 && !isAllowedControl(b) {
				s.Controls++
			}
			i++
			continue
		}
		if b >= 0xA1 && b <= 0xDF {
			s.HalfwidthKana++
			i++
			continue
		}
		if format.CodecCp932.IsLead(b) && i+1 < len(bytes) && format.CodecCp932.IsTrail(bytes[i+1]) {
			s.DoubleBytes++
			if b == 0x82 || b == 0x83 {
				s.FullwidthKana++
			} else {
				s.Cjk++
			}
			i += 2
			continue
		}
		s.Invalid++
		i++
	}
	kanaBonus := 0
	if s.FullwidthKana > 0 {
		kanaBonus = 400
	}
	s.Points = basePoints(bytes, s.Invalid, s.Controls) +
		60*s.FullwidthKana + 15*s.HalfwidthKana + 20*s.Cjk + kanaBonus
	return s
}

// scanGbk 按 GBK 合法序扫描。
//
// GB2312 汉字区（lead 0xB0..0xF7，trail 0xA1..0xFE）是强信号，给大权重；
// 其余合法双字节只记 weak 分。
func scanGbk(bytes []byte) Score {
	s := Score{Encoding: EncGbk}
	i := 0
	for i < len(bytes) {
		b := bytes[i]
		if b < 0x80 {
			if b < 0x20 && !isAllowedControl(b) {
				s.Controls++
			}
			i++
			continue
		}
		if format.CodecGbk.IsLead(b) && i+1 < len(bytes) && format.CodecGbk.IsTrail(bytes[i+1]) {
			if b >= 0xB0 && b <= 0xF7 && bytes[i+1] >= 0xA1 && bytes[i+1] <= 0xFE {
				s.Cjk++
			}
			s.DoubleBytes++
			i += 2
			continue
		}
		s.Invalid++
		i++
	}
	s.Points = basePoints(bytes, s.Invalid, s.Controls) +
		35*s.DoubleBytes + 300*s.Cjk
	return s
}

// scanBig5 按 CP950 合法序扫描。
//
// Big5 前导区间与 GBK 相同，但尾字节的空洞不同（0x7F..0xA0 非法），必须用
// IsTrail 而非 GBK 区间；常用字区（lead 0xA4..0xC6）给 CJK 权重。
func scanBig5(bytes []byte) Score {
	s := Score{Encoding: EncBig5}
	i := 0
	for i < len(bytes) {
		b := bytes[i]
		if b < 0x80 {
			if b < 0x20 && !isAllowedControl(b) {
				s.Controls++
			}
			i++
			continue
		}
		if format.CodecBig5.IsLead(b) && i+1 < len(bytes) && format.CodecBig5.IsTrail(bytes[i+1]) {
			s.DoubleBytes++
			if b >= 0xA4 && b <= 0xC6 {
				s.Cjk++
			}
			i += 2
			continue
		}
		s.Invalid++
		i++
	}
	s.Points = basePoints(bytes, s.Invalid, s.Controls) +
		35*s.DoubleBytes + 280*s.Cjk
	return s
}
