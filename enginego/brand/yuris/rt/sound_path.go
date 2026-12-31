package rt

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/yuris/format"
)

// 声音层 ID 的路径规范化与树形键(对应参考 yu-sound/src/path.rs)。
//
// 官方 0.495 的声音层是一棵**名字树**,不是扁平表:`SOUND[ID=]` 的 ID 先经
// `FUN_004141e4` 规范化,再按 `/` 逐段下行查找。这决定了同一 ID 前缀的节点
// 能否被"停止子树"一起停掉(SOUNDEND 靠末尾 `/` 区分单节点与递归)。
//
// 字符分类表 `0x689b80` 运行时只有三项非零:'.'、'/'、':'。不含这三者走快速
// 路径;含任一者走规范化。这些字符都在 0x40 以下,不可能是 CP932 双字节字符的
// 尾字节,因此按字节扫描与官方按字符宽度跳步等价。

// SoundRoot 是声音层树的根层名(官方 `[0x801718]` 前缀)。
var SoundRoot = []byte("S0")

// NormalizedSoundID 是规范化结果。
type NormalizedSoundID struct {
	// Key 是层表键(树路径,`/` 分隔,无末尾 `/`)。
	Key []byte
	// TrailingSlash 是原 ID 是否以 `/` 结尾(SOUNDEND 用它区分停止单声音/
	// 递归停止子树)。
	TrailingSlash bool
}

// NormalizeSoundID 规范化一个 SOUND/SOUNDINFO/SOUNDEND 的层 ID。
//
// 返回 ok=false 表示官方慢路径的空格检查失败(整条命令不应用)。
func NormalizeSoundID(id []byte) (NormalizedSoundID, bool) {
	trailing := len(id) > 0 && id[len(id)-1] == '/'
	special := false
	for _, b := range id {
		if b == '.' || b == '/' || b == ':' {
			special = true
			break
		}
	}
	if !special {
		// 快速路径:前缀 + "/" + ID(空 ID 得到 "S0/")。
		//
		// 空格不触发慢路径(分类表只有 . / :),所以官方对 "a b" 这类 ID
		// **不做**空格拒绝 —— 这是参考 `FUN_004141e4` 的既有行为,
		// 不要"修"成拒绝。
		key := make([]byte, 0, len(SoundRoot)+1+len(id))
		key = append(key, SoundRoot...)
		key = append(key, '/')
		key = append(key, id...)
		return NormalizedSoundID{Key: key, TrailingSlash: trailing}, true
	}

	var tmp []byte
	if id[0] == ':' {
		// 绝对 ID:去掉 ":" 或 ":/",不加前缀。
		if len(id) >= 2 && id[1] == '/' {
			tmp = append(tmp, id[2:]...)
		} else {
			tmp = append(tmp, id[1:]...)
		}
	} else {
		tmp = append(tmp, SoundRoot...)
		if id[0] != '/' {
			tmp = append(tmp, '/')
		}
		tmp = append(tmp, id...)
	}
	// 段内出现空格 ⇒ 官方返回 -1(整条命令不应用)。
	for _, b := range tmp {
		if b == ' ' {
			return NormalizedSoundID{}, false
		}
	}
	// 逐段规范化:空段(连续 `/`)丢弃;非末段的 `.` 丢弃;
	// 非末段的 `..` 回退一级;其余原样保留。末尾 `/` 被空段规则吃掉。
	type seg struct {
		from, to int
	}
	var segs []seg
	start := 0
	for i := 0; i <= len(tmp); i++ {
		if i == len(tmp) || tmp[i] == '/' {
			segs = append(segs, seg{start, i})
			start = i + 1
		}
	}
	out := make([]seg, 0, len(segs))
	last := len(segs) - 1
	for k, s := range segs {
		piece := tmp[s.from:s.to]
		switch {
		case len(piece) == 0:
			continue
		case string(piece) == "." && k != last:
			continue
		case string(piece) == ".." && k != last:
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, s)
	}
	key := make([]byte, 0, len(tmp))
	for i, s := range out {
		if i > 0 {
			key = append(key, '/')
		}
		key = append(key, tmp[s.from:s.to]...)
	}
	return NormalizedSoundID{Key: key, TrailingSlash: trailing}, true
}

// ProbeSoundNames 给出一个声音资产的可能文件名候选。
//
// 为什么需要:引擎按扩展名探测顺序(yscfg 的 8 字节)找文件,顺序错会取到
// 另一个同名不同格式的资源。候选按传入顺序排列。
func ProbeSoundNames(base []byte, order []string) [][]byte {
	out := make([][]byte, 0, len(order))
	for _, ext := range order {
		name := make([]byte, 0, len(base)+len(ext)+1)
		name = append(name, base...)
		if len(ext) > 0 && ext[0] != '.' {
			name = append(name, '.')
		}
		name = append(name, ext...)
		out = append(out, name)
	}
	return out
}

// NormalizeSoundName 是引擎的文件名归一化(REA 0x45f348):ASCII 大写→小写、`\`→`/`。
//
// **必须按 CP932 字符推进**:双字节字符的尾字节可以落在 ASCII 大写区间
// (`コ`=`83 52` 的尾字节是 'R'、`イ`=`83 43` 的尾字节是 'C')。逐字节折小写
// 会把字符改写成另一个字符(`83 52 83 67` → `83 72 83 67`),包里存在的资产
// 因此永远查不到 —— 这是 yu-rt 的 VARACT 已经踩过的同类事故(厂商 LOGO 被改写
// 导致片头黑屏)。官方处理体同型:按字符宽度跳步,双字节原样复制。
func NormalizeSoundName(file []byte) []byte {
	out := make([]byte, 0, len(file))
	for i := 0; i < len(file); {
		step := format.CodecCp932.CharLenAt(file, i)
		if step == 2 {
			out = append(out, file[i:i+step]...)
			i += step
			continue
		}
		b := file[i]
		switch {
		case b == '\\':
			out = append(out, '/')
		case b >= 'A' && b <= 'Z':
			out = append(out, b+0x20)
		default:
			out = append(out, b)
		}
		i++
	}
	return out
}

// SoundFileProbeNames 给出引擎扩展名探测序的候选名(REA 0x40c9b4 + 手册):
// 已带 `.ogg`/`.wav`/`.opus` 则原样;否则 `(无扩展名) → .ogg → .wav`。
//
// 为什么顺序不能倒:同一个 base 同时存在 `.ogg` 与 `.wav` 时,顺序决定装载
// 哪一份字节(进而决定 CODEC/FILETYPE/TOTALTIME)。二进制里的追加串是小写
// (0x8079dc/0x8079e4);尾部比较只应看末尾 4 字节 —— `.`(0x2E) 既不是
// CP932 前导字节也不在尾字节区间,所以后缀不可能切进双字节字符。
//
// `.opus` 只做“已显式写明则不再追加”的尾部判定(参考 probe_names 同义);
// 追加 `.opus` 本身是 0.500/0.555 商业族能力,见 SoundFileProbeNamesOpus。
func SoundFileProbeNames(file []byte) [][]byte {
	out := make([][]byte, 0, 3)
	out = append(out, append([]byte(nil), file...))
	if soundNameHasKnownExt(file) {
		return out
	}
	out = append(out, append(append([]byte(nil), file...), ".ogg"...))
	out = append(out, append(append([]byte(nil), file...), ".wav"...))
	return out
}

// SoundFileProbeNamesOpus 是 0.500/0.555 商业族的候选序:
// `(无扩展名) → .wav → .ogg → .opus`。
//
// 证据(参考 DIV-SND-006 §1,0.500 `<v500-relirium>` exe 两张 12 项表):
// 0x1d95e0 = `.bmp .png … | .wav .ogg .opus`,0x1d9660 = `… | .ogg .wav .opus`;
// 0.500 用前者(新表),旧版只有 `.ogg/.wav`。顺序与旧表**不同**,所以不能
// 复用 SoundFileProbeNames 再补一次尾项 —— 同一 base 三种格式并存时,旧序
// 会先装 `.ogg`,新序会先装 `.wav`,可观察的 CODEC/TOTALTIME 不同。
func SoundFileProbeNamesOpus(file []byte) [][]byte {
	out := make([][]byte, 0, 4)
	out = append(out, append([]byte(nil), file...))
	if soundNameHasKnownExt(file) {
		return out
	}
	out = append(out, append(append([]byte(nil), file...), ".wav"...))
	out = append(out, append(append([]byte(nil), file...), ".ogg"...))
	out = append(out, append(append([]byte(nil), file...), ".opus"...))
	return out
}

// soundNameHasKnownExt 是候选追加前的“已带扩展名”判定。
//
// 只看末尾 4/5 字节的 ASCII 后缀:`ogg`/`wav`(4 字节)与 `opus`(5 字节)。
// `.`(0x2E) 不在 CP932 尾字节区间,后缀不可能切进双字节字符(参考
// ends_with_ascii_ci 的论证),因此逐字节比较安全。
func soundNameHasKnownExt(file []byte) bool {
	return endsWithASCIICI(file, []byte(".ogg")) ||
		endsWithASCIICI(file, []byte(".wav")) ||
		endsWithASCIICI(file, []byte(".opus"))
}

// SoundLoadCandidates 是 load_file 的候选名序列:先按引擎规则归一,再按探测序展开。
//
// 命中名字解析缓存时不调用本函数;未找到诊断要重算同一序列,保证"已尝试: …"
// 文案与真正查找过的名字逐字节一致。
func SoundLoadCandidates(file []byte) [][]byte {
	return SoundFileProbeNames(NormalizeSoundName(file))
}

// SoundLoadCandidatesFor is the version-gated form of SoundLoadCandidates.
//
// probeOpus=true selects the 0.500/0.555 commercial extension table
// (`.wav → .ogg → .opus`); false keeps the legacy `.ogg → .wav` order. The
// caller owns the version gate (`isCommercial5xx`), matching the reference,
// where the engine calls `set_probe_opus(is_v555_family())` once at boot and
// the sound crate itself never looks at a version number.
func SoundLoadCandidatesFor(file []byte, probeOpus bool) [][]byte {
	name := NormalizeSoundName(file)
	if probeOpus {
		return SoundFileProbeNamesOpus(name)
	}
	return SoundFileProbeNames(name)
}

// DisplaySoundBytes 把原始字节渲染成诊断可读文本(不可打印字节写 \xNN)。
//
// 为什么诊断里必须用归一化后的候选名:脚本原始参数与实际查找键可能不同
// (小写归一/扩展名探测),只打原始参数会让"名字被改写"与"文件确实不存在"
// 在日志里完全同形。
func DisplaySoundBytes(bytes []byte) string {
	var b strings.Builder
	for _, c := range bytes {
		if c >= 0x20 && c < 0x7f {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "\\x%02x", c)
		}
	}
	return b.String()
}

// endsWithASCIICI 是大小写不敏感的后缀匹配(资源名归一用)。
func endsWithASCIICI(name []byte, suffix []byte) bool {
	if len(suffix) > len(name) {
		return false
	}
	tail := name[len(name)-len(suffix):]
	for i := range tail {
		a, b := tail[i], suffix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}
