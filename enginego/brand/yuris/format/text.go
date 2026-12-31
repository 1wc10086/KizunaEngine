package format

import (
	"sort"

	"kizuna/enginego/brand/yuris/diag"
)

// 统一文本边界:按 codec 推进字符、宽容解码、SJIS 隧道映射。
//
// 为什么必须有这一个包级入口:内核里"字节 ↔ 字符"的转换点很多(VM 字符串
// 操作、排版度量、字形栅格、资源文件名)。各自写 CP932 区间判断会立刻产生
// 分歧 —— 尤其是半角片假名(CP932 单字节、GBK 双字节引导),一处按 1 字节
// 推进就会让后续所有下标错位。参考实现把这里定为"全仓唯一边界",本移植沿用。

// StringDomain 是字符串语义域。三域可以有不同的 codec:
// 脚本变量/比较走 script,显示文本走 text,资源路径走 name。
type StringDomain int

const (
	StringDomainScript StringDomain = iota
	StringDomainText
	StringDomainPath
)

func (d StringDomain) String() string {
	switch d {
	case StringDomainText:
		return "text"
	case StringDomainPath:
		return "path"
	default:
		return "script"
	}
}

// CodecConfig 是三域 codec。缺省全 CP932(原版),补丁由配置覆盖。
type CodecConfig struct {
	Script Codec
	Text   Codec
	Name   Codec
}

// DefaultCodecConfig 是全 CP932 缺省(原版行为)。
func DefaultCodecConfig() CodecConfig {
	return CodecConfig{Script: CodecCp932, Text: CodecCp932, Name: CodecCp932}
}

func (c CodecConfig) All(codec Codec) CodecConfig {
	return CodecConfig{Script: codec, Text: codec, Name: codec}
}

func (c CodecConfig) ForDomain(d StringDomain) Codec {
	switch d {
	case StringDomainText:
		return c.Text
	case StringDomainPath:
		return c.Name
	default:
		return c.Script
	}
}

func (c CodecConfig) Summary() string {
	return "script=" + c.Script.String() + " text=" + c.Text.String() + " name=" + c.Name.String()
}

// DisplayConfig 是显示层配置:全局 codec + 可选隧道表。
//
// 与官方 CHS 同构:汉化补丁把整包文本换成另一种编码,引擎用同一张首字节表
// 解读全部文本,**不逐文件区分**。隧道(`sjis_ext.bin`)是另一条路线:
// 保持 CP932 再查表追加码点。
type DisplayConfig struct {
	Default Codec
	Tunnel  *TunnelTable
}

func DefaultDisplayConfig() DisplayConfig { return DisplayConfig{Default: CodecCp932} }

func (c DisplayConfig) Codec() Codec { return c.Default }

// TunnelTable 是 SJIS 隧道表(sjis_ext.bin,UTF-16LE 字符序列)。
//
// 隧道码点是**按索引**分配的两字节对,不是固定值 —— 所以必须先把整张表读进来
// 建索引→字符的映射,不能只靠算法推。
type TunnelTable struct {
	chars []rune
	// pairs 按 lead 分组，同 lead 内按 trail 排序，便于二分查找。
	pairs  map[byte][]tunnelPair
	digest uint64
	// reverse 是字符 → 码对（`TunnelTableFromPairs` 构造时填充；由字节表
	// 解析的实例按需惰性建立）。nil 表示尚未建立。
	reverse map[rune][2]byte
}

type tunnelPair struct {
	trail byte
	ch    rune
}

// ParseTunnelTable 解析 UTF-16LE 表;奇数长度/孤立代理显式报错。
func ParseTunnelTable(raw []byte) (*TunnelTable, diag.Diag) {
	if len(raw)%2 != 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
			"sjis_ext.bin 长度 %d 不是 2 的倍数(UTF-16LE)", len(raw))
	}
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	chars := make([]rune, 0, len(units))
	for i := 0; i < len(units); {
		u := units[i]
		switch {
		case u >= 0xD800 && u <= 0xDBFF:
			if i+1 >= len(units) {
				return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
					"sjis_ext.bin 在索引 %d 处有孤立高代理", i)
			}
			low := units[i+1]
			if low < 0xDC00 || low > 0xDFFF {
				return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
					"sjis_ext.bin 在索引 %d 处高代理后不是低代理:0x%04X", i, low)
			}
			scalar := 0x10000 + (int(u)-0xD800)<<10 + (int(low) - 0xDC00)
			if scalar > 0x10FFFF {
				return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
					"sjis_ext.bin 代理对生成非法码位 U+%04X", scalar)
			}
			chars = append(chars, rune(scalar))
			i += 2
		case u >= 0xDC00 && u <= 0xDFFF:
			return nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"sjis_ext.bin 在索引 %d 处有孤立低代理", i)
		default:
			chars = append(chars, rune(u))
			i++
		}
	}
	t := &TunnelTable{chars: chars, pairs: make(map[byte][]tunnelPair, 0xE0)}
	for idx, ch := range chars {
		lead, trail := IdxToCodePoint(idx)
		t.pairs[lead] = append(t.pairs[lead], tunnelPair{trail: trail, ch: ch})
	}
	for lead := range t.pairs {
		sort.Slice(t.pairs[lead], func(a, b int) bool { return t.pairs[lead][a].trail < t.pairs[lead][b].trail })
	}
	t.digest = fnv1a64(raw)
	return t, diag.Diag{}
}

func (t *TunnelTable) IsEmpty() bool { return t == nil || len(t.chars) == 0 }
func (t *TunnelTable) Len() int {
	if t == nil {
		return 0
	}
	return len(t.chars)
}
func (t *TunnelTable) Chars() []rune {
	if t == nil {
		return nil
	}
	return t.chars
}
func (t *TunnelTable) Digest() uint64 {
	if t == nil {
		return 0
	}
	return t.digest
}

// CharFor 查 2 字节隧道码点 → 字符。
func (t *TunnelTable) CharFor(pair [2]byte) (rune, bool) {
	if t == nil {
		return 0, false
	}
	list := t.pairs[pair[0]]
	i := sort.Search(len(list), func(i int) bool { return list[i].trail >= pair[1] })
	if i < len(list) && list[i].trail == pair[1] {
		return list[i].ch, true
	}
	return 0, false
}

// TextCodec 是文本边界:codec + 可选隧道表。
type TextCodec struct {
	codec  Codec
	tunnel *TunnelTable
}

func NewTextCodec(codec Codec) TextCodec { return TextCodec{codec: codec} }

func NewTextCodecWithTunnel(codec Codec, tunnel *TunnelTable) TextCodec {
	return TextCodec{codec: codec, tunnel: tunnel}
}

func (t TextCodec) Codec() Codec         { return t.codec }
func (t TextCodec) Tunnel() *TunnelTable { return t.tunnel }

// CharLenAt 报告字符宽度(隧道对优先按 2 字节)。
func (t TextCodec) CharLenAt(bytes []byte, i int) int {
	if i < len(bytes) && t.tunnel != nil && i+1 < len(bytes) {
		if _, ok := t.tunnel.CharFor([2]byte{bytes[i], bytes[i+1]}); ok {
			return 2
		}
	}
	return t.codec.CharLenAt(bytes, i)
}

// DecodeChar 解一个字符。bytes 必须是恰好 1 或 2 字节长度的窗口。
//
// 与 Rust `TextCodec::decode_char` 的三分支逐项一致：
//   - 0 字节 → 无字符；
//   - 2 字节 → 隧道对优先；否则要求 codec 解出的宽度恰好是 2；
//   - 1 字节 → ASCII 与 CP932 半角片假名都是合法单字节，宽度必须恰好 1。
//
// 长度 ≥ 3 的窗口**一律返回 false**（Rust 的 `_ => None`）：本函数签名的
// 契约就是"1 或 2 字节窗口"，3 字节窗口意味着调用方切分逻辑已经出错，此时
// 悄悄解前两个字节会把错误位置藏起来。
func (t TextCodec) DecodeChar(bytes []byte) (rune, bool) {
	switch len(bytes) {
	case 0:
		return 0, false
	case 1:
		// 单字节窗口：ASCII 与 CP932 半角片假名都是合法单字节，不能只放行 ASCII。
		r, w := t.codec.NextChar(bytes, 0)
		return r, w == 1
	case 2:
		if t.tunnel != nil {
			if ch, ok := t.tunnel.CharFor([2]byte{bytes[0], bytes[1]}); ok {
				return ch, true
			}
		}
		r, w := t.codec.NextChar(bytes, 0)
		return r, w == 2
	default:
		return 0, false
	}
}

// DecodeLossy 宽容解码:隧道对优先,再按 codec;非法序列计一次并退 U+FFFD。
// 返回字符切片与非法序列计数(计数用于自检:非 0 说明数据或 codec 选错了)。
func (t TextCodec) DecodeLossy(raw []byte) ([]rune, int) {
	out := make([]rune, 0, len(raw))
	invalid := 0
	i := 0
	for i < len(raw) {
		if t.tunnel != nil && i+1 < len(raw) {
			if ch, ok := t.tunnel.CharFor([2]byte{raw[i], raw[i+1]}); ok {
				out = append(out, ch)
				i += 2
				continue
			}
		}
		if r, w := t.codec.NextChar(raw, i); w > 0 {
			out = append(out, r)
			i += w
			continue
		}
		out = append(out, '�')
		invalid++
		step := t.codec.CharLenAt(raw, i)
		if step > len(raw)-i {
			step = len(raw) - i
		}
		i += step
	}
	return out, invalid
}

// DecodeLossyString 是 DecodeLossy 的字符串便捷形态。
func (t TextCodec) DecodeLossyString(raw []byte) string {
	chars, _ := t.DecodeLossy(raw)
	return string(chars)
}

// IdxToCodePoint 是隧道码点分配算法(复刻 YU-RIS-TOOLS 的 tunnel.go):
//
//	每块 0x40-(避开数)-1 个码点;hi < 0x1F 时 lead = 0x81+hi,否则 0xE0+(hi-0x1F);
//	trail 从 1 起递增,跳过制表/换行/回车/空格/逗号这些会破坏脚本词法的字节。
//
// 避开的五个字节是关键:它们出现在脚本参数分隔、路径分隔或文本结尾时会被
// 引擎切分,若被用作隧道码点会让字符串静默截断。
func IdxToCodePoint(idx int) (byte, byte) {
	const avoidCount = 5
	avoid := [avoidCount]byte{0x09, 0x0A, 0x0D, 0x20, 0x2C}
	const perBlock = 0x40 - avoidCount - 1
	hi := idx / perBlock
	lo := idx % perBlock
	var lead byte
	if hi < 0x1F {
		lead = byte(0x81 + hi)
	} else {
		lead = byte(0xE0 + (hi - 0x1F))
	}
	trail := byte(1 + lo)
	for _, a := range avoid {
		if trail >= a {
			trail++
		}
	}
	return lead, trail
}

func fnv1a64(raw []byte) uint64 {
	h := uint64(0xcbf29ce484222325)
	for _, b := range raw {
		h ^= uint64(b)
		h *= 0x100000001b3
	}
	return h
}
