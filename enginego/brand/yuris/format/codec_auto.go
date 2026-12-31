package format

// 编码自动识别(确定性、可复现,平局缺省 CP932)。
//
// 为什么必须确定性:识别结果决定整包文本怎么解,同一份数据在不同机器/不同次
// 运行里得到不同编码,存档与 golden 就无从对拍。因此这里固定采样顺序、固定
// 重同步策略、固定浮点算式,不引入任何环境依赖或随机性。
//
// **Big5 不参与自动识别(有意)**:cp950 与 cp936 的前导区间重叠(都含
// 0x81..=0xFE),字节流层面的构成统计无法可靠区分两者,强行加进评分只会让
// 简中/繁中互相误判。检测只在 CP932 与 GBK 之间裁决;要 Big5 由用户显式指定。
//
// **UTF-8 走整池严格合法性**:参考 `yu-format/src/codec/auto.rs::detect`
// 对每个采样做 `std::str::from_utf8`;整池全部合法且含非 ASCII 多字节时直接
// 判 UTF-8,否则才在 CP932/GBK 之间加权裁决。缺这一支时,本地化工程在无
// codecs.json 的 auto 路线下会被判成 CP932,整包文本按错误编码解读。

import "unicode/utf8"

// TieThreshold 是平局阈值:GBK 领先不足该值时取 CP932(日文为原生形态)。
const TieThreshold = 1.0

// Score 是单个编解码器在采样池上的得分与构成统计。
type Score struct {
	// IllegalBytes 严格解码失败的字节总数。
	IllegalBytes int
	TotalBytes   int
	Kana         int // 假名 U+3041..=U+30FF
	HalfKana     int // 半角假名 U+FF61..=U+FF9F
	Han          int // 汉字 U+2E80..=U+9FFF
	JpPunct      int // 日文标点
	Controls     int // 控制字符(除 \t \r \n)
	Points       float64
}

// ValidRatio 是合法字节占比。
func (s Score) ValidRatio() float64 {
	if s.TotalBytes == 0 {
		return 0
	}
	return 1 - float64(s.IllegalBytes)/float64(s.TotalBytes)
}

func (s Score) ratio(n int) float64 {
	if s.TotalBytes == 0 {
		return 0
	}
	return float64(n) / float64(s.TotalBytes)
}

// Detection 是识别结论(含各候选的证据分,供 trace / golden 头部使用)。
type Detection struct {
	Codec Codec
	Cp932 Score
	Gbk   Score
	// Utf8 是 UTF-8 候选的构成分。参考 `auto::Detection` 同样保留它供
	// trace/golden 记录;裁决本身按整池严格合法性,不按分数。
	Utf8 Score
}

// Detect 是 DetectCodec 的别名（对应 Rust `auto::detect`）。
func Detect(samples [][]byte) Detection { return DetectCodec(samples) }

// DetectCodec 按固定流程对采样池做编码识别。
//
// samples 顺序 = 证据优先级(ybn 字符串常量 → 资源名 → 配置文本),
// 计分按顺序累加,次序固定。
func DetectCodec(samples [][]byte) Detection {
	var cp932, gbk, utf8Score Score
	utf8Valid := true
	utf8Multibyte := false
	for _, sample := range samples {
		scoreOne(CodecCp932, sample, &cp932)
		scoreOne(CodecGbk, sample, &gbk)
		scoreOne(CodecUTF8, sample, &utf8Score)
		if utf8Valid && !utf8.Valid(sample) {
			utf8Valid = false
		}
		if !utf8Multibyte {
			for _, b := range sample {
				if b >= 0x80 {
					utf8Multibyte = true
					break
				}
			}
		}
	}
	cp932.Points = codecPoints(CodecCp932, cp932)
	gbk.Points = codecPoints(CodecGbk, gbk)
	utf8Score.Points = codecPoints(CodecUTF8, utf8Score)
	// 参考顺序:整池合法 UTF-8 + 非 ASCII → UTF-8;其次 GBK 领先 ≥ 阈值;
	// 其余(含空池/平局)缺省 CP932。
	codec := CodecCp932
	switch {
	case utf8Valid && utf8Multibyte:
		codec = CodecUTF8
	case gbk.Points-cp932.Points >= TieThreshold:
		codec = CodecGbk
	}
	return Detection{Codec: codec, Cp932: cp932, Gbk: gbk, Utf8: utf8Score}
}

func codecPoints(codec Codec, s Score) float64 {
	// 半角假名是 CP932 信号,但 GBK 字节流被 CP932 误读时也会冒出大量
	// "半角假名";因此无假名佐证(kana==0)时降权为 0.5。
	hwWeight := 2.0
	if s.Kana == 0 {
		hwWeight = 0.5
	}
	p := 4.0*s.ValidRatio() -
		8.0*s.ratio(s.Controls) +
		6.0*s.ratio(s.Kana) +
		hwWeight*s.ratio(s.HalfKana) +
		1.25*s.ratio(s.JpPunct) +
		0.3*s.ratio(s.Han)
	if codec == CodecGbk {
		// 汉字加权;假名在 GBK 下只会以非法/乱码形态出现,倒扣。
		p += 4.0*s.ratio(s.Han) - 2.0*s.ratio(s.Kana+s.HalfKana)
	}
	return p
}

// scoreOne 严格解码并逐字节推进;非法序列计 1 字节并前进 1 字节
// (固定的重同步策略,保证同一输入永远同一得分)。
func scoreOne(codec Codec, raw []byte, out *Score) {
	out.TotalBytes += len(raw)
	i := 0
	for i < len(raw) {
		if raw[i] < 0x80 {
			classify(rune(raw[i]), out)
			i++
			continue
		}
		r, width := codec.NextChar(raw, i)
		if width == 0 {
			out.IllegalBytes++
			i++
			continue
		}
		classify(r, out)
		i += width
	}
}

func classify(ch rune, out *Score) {
	switch {
	case ch >= 0x3041 && ch <= 0x30FF:
		out.Kana++
	case ch >= 0xFF61 && ch <= 0xFF9F:
		out.HalfKana++
	case ch >= 0x3400 && ch <= 0x9FFF:
		out.Han++
	case ch >= 0x20 && ch <= 0x7E:
		// 可打印 ASCII:不计入任何特征
	case ch == '\t' || ch == '\n' || ch == '\r':
	case ch <= 0x1F:
		out.Controls++
	}
	// 日文标点单独统计:它出现在汉字区之外,是区分日文与中文的关键弱信号。
	switch ch {
	case '、', '「', '」', '。', '『', '』', '【', '】', '・', 'ー', '〜', '…', '！', '？', '　':
		out.JpPunct++
	}
}
