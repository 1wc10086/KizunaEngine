// 本文件是 PCM 数据的解析与物化，对应上游 pcm.sdlmixer.c 的解码部分
// （mixer_decode / mixer_sound_load / mixer_sound_duration_ms）以及
// audio_meta.c 的 WAI 解析。
//
// 实现范围：
//   - WAV（RIFF/WAVE，PCM 8/16/24/32bit、IEEE float 32/64bit、WAVE_FORMAT_EXTENSIBLE）
//     与 AIFF/AIFC（大端/小端 PCM，80-bit extended 采样率）；
//   - 采样率、声道数、位深、循环点（WAV 的 smpl chunk、AIFF 的 MARK+INST）；
//   - 输出标准 16bit PCM WAV 字节（带 smpl 循环信息）；
//   - 左右文件合成（上游 pcm_mixlr）与 WAI 通道表。
//
// 与其它文件的边界：manager.go 只使用本文件解析出的 PCMData 和 WAVBytes，
// 不直接碰 RIFF/AIFF 结构；真实混音/重采样/播放由宿主完成。
//
// 上游用 SDL_mixer 解码 WAV/OGG/MP3。标准库只能解 WAV/AIFF：OGG/MP3 保留
// 原始字节（Raw），由宿主播放器解码；需要解码样本的操作（左右合成、循环点
// 计算）对它们返回未知（0）。Vorbis 的时长可从 Ogg 页读取。
package sound

import (
	"encoding/binary"
	"math"
)

// PCMData 是一份解码后的 PCM 数据（或宿主可解码的压缩容器）。
type PCMData struct {
	SampleRate    int
	Channels      int
	BitsPerSample int
	// Frames 是每声道的采样帧数。
	Frames int
	// Samples 是交错排列的 16bit 样本，长度 Frames*Channels。
	Samples []int16
	// HasLoop 表示有有效循环区间；LoopStart/LoopEnd 以帧为单位，区间
	// 是 [LoopStart, LoopEnd)。
	HasLoop   bool
	LoopStart int
	LoopEnd   int
	// Container 是原始格式："wav" "aiff" "ogg" "mp3"。
	Container string
	// Raw 非空表示未解码的压缩数据（OGG/MP3），此时 Samples 为空。
	Raw []byte
}

// AIFF 常量。上游 AIFF 的采样率是 80-bit extended，我们对它做浮点转换。
const aiffRateBytes = 10

// le16/le32/be16/be32/be64 都是越界返回 0 的小端/大端读取器。
//
// 上游 C 代码直接指针访问，坏文件会读越界；Go 里不能保留未定义行为，
// 所以统一返回 0 并由调用方的长度检查决定是否拒绝文件。
func le16(b []byte, off int) int {
	if off < 0 || off+2 > len(b) {
		return 0
	}
	return int(binary.LittleEndian.Uint16(b[off:]))
}

func le32(b []byte, off int) int {
	if off < 0 || off+4 > len(b) {
		return 0
	}
	return int(binary.LittleEndian.Uint32(b[off:]))
}

func be16(b []byte, off int) int {
	if off < 0 || off+2 > len(b) {
		return 0
	}
	return int(binary.BigEndian.Uint16(b[off:]))
}

func be32(b []byte, off int) int {
	if off < 0 || off+4 > len(b) {
		return 0
	}
	return int(binary.BigEndian.Uint32(b[off:]))
}

func be64(b []byte, off int) uint64 {
	if off < 0 || off+8 > len(b) {
		return 0
	}
	return binary.BigEndian.Uint64(b[off:])
}

// ParsePCM 解析一份音频数据。
//
// 识别顺序与上游 SDL_mixer 的解码入口一致：WAV、AIFF，其次 OGG/MP3
// （只保留原始字节）。无法识别返回 nil。
func ParsePCM(data []byte) *PCMData {
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return parseWAV(data)
	}
	if len(data) >= 12 && string(data[0:4]) == "FORM" &&
		(string(data[8:12]) == "AIFF" || string(data[8:12]) == "AIFC") {
		return parseAIFF(data)
	}
	if len(data) >= 4 && string(data[0:4]) == "OggS" {
		rate, frames := vorbisTiming(data)
		return &PCMData{Container: "ogg", Raw: data, SampleRate: rate, Frames: frames}
	}
	// MP3：ID3 标签或帧同步（0xFFEx）。
	if len(data) >= 3 && string(data[0:3]) == "ID3" ||
		len(data) >= 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0 {
		return &PCMData{Container: "mp3", Raw: data, SampleRate: 44100, Channels: 2}
	}
	return nil
}

// parseWAV 解析 RIFF/WAVE。
//
// 布局：RIFF <size> WAVE，之后是 (fourcc, size, body, pad) 的 chunk 序列。
// 我们只关心 fmt 、data 和 smpl；其它 chunk 按 size 跳过（含偶数字节对齐）。
func parseWAV(data []byte) *PCMData {
	var fmtChunk, dataChunk, smplChunk []byte
	pos := 12
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		size := le32(data, pos+4)
		if size < 0 {
			size = 0
		}
		body := pos + 8
		if size > len(data)-body {
			size = len(data) - body // 截断文件：按实际长度处理
		}
		switch id {
		case "fmt ":
			fmtChunk = data[body : body+size]
		case "data":
			dataChunk = data[body : body+size]
		case "smpl":
			smplChunk = data[body : body+size]
		}
		pos = body + size
		if size&1 != 0 {
			pos++ // chunk 按偶数字节对齐
		}
	}
	if len(fmtChunk) < 16 || dataChunk == nil {
		return nil
	}

	format := le16(fmtChunk, 0)
	channels := le16(fmtChunk, 2)
	rate := le32(fmtChunk, 4)
	bits := le16(fmtChunk, 14)

	// WAVE_FORMAT_EXTENSIBLE：真正的格式在 SubFormat GUID 的前两个字节
	// （偏移 24），有效位深在偏移 18。上游 SDL_mixer 支持它，这里同样支持。
	validBits := bits
	if format == 0xfffe && len(fmtChunk) >= 26 {
		format = le16(fmtChunk, 24)
		if v := le16(fmtChunk, 18); v > 0 && v <= bits {
			validBits = v
		}
	}
	if channels <= 0 || rate <= 0 || bits <= 0 {
		return nil
	}

	samples := decodeWAVSamples(dataChunk, bits, channels, format)
	if samples == nil {
		return nil
	}
	frames := len(samples) / channels
	p := &PCMData{
		SampleRate:    rate,
		Channels:      channels,
		BitsPerSample: validBits,
		Frames:        frames,
		Samples:       samples,
		Container:     "wav",
	}
	// smpl chunk：
	//   0  manufacturer      4  product          8  samplePeriod
	//   12 midiUnityNote     16 pitchFraction    20 SMPTE format
	//   24 SMPTE offset      28 numSampleLoops   32 samplerData
	//   36 loop[0] { cuePointID, type, start, end, fraction, playCount }
	// start/end 的单位是采样帧。
	if len(smplChunk) >= 36+24 && le32(smplChunk, 28) > 0 {
		start := le32(smplChunk, 36+8)
		end := le32(smplChunk, 36+12)
		if start < 0 {
			start = 0
		}
		if end > frames {
			end = frames
		}
		if end > start {
			p.HasLoop = true
			p.LoopStart = start
			p.LoopEnd = end
		}
	}
	return p
}

// decodeWAVSamples 把 WAV 的 data chunk 转成 16bit 交错样本。
//
// format 1 = 整数 PCM，3 = IEEE float。8bit PCM 是无符号，其余是小端有符号。
func decodeWAVSamples(raw []byte, bits, channels, format int) []int16 {
	bytesPer := (bits + 7) / 8
	if bytesPer <= 0 || channels <= 0 {
		return nil
	}
	frames := len(raw) / (bytesPer * channels)
	if frames <= 0 {
		return nil
	}
	out := make([]int16, frames*channels)
	for i := 0; i < frames*channels; i++ {
		b := raw[i*bytesPer:]
		switch {
		case format == 3 && bits == 32:
			out[i] = floatToInt16(float64(math.Float32frombits(binary.LittleEndian.Uint32(b))))
		case format == 3 && bits == 64:
			out[i] = floatToInt16(math.Float64frombits(binary.LittleEndian.Uint64(b)))
		case format == 3:
			return nil // 其它浮点位深不支持
		case bits == 8:
			out[i] = int16(int(b[0])-128) << 8
		case bits == 16:
			out[i] = int16(binary.LittleEndian.Uint16(b))
		case bits == 24:
			v := int32(b[0]) | int32(b[1])<<8 | int32(b[2])<<16
			v = v << 8 >> 8 // 符号扩展
			out[i] = int16(v >> 8)
		case bits == 32:
			out[i] = int16(int32(binary.LittleEndian.Uint32(b)) >> 16)
		default:
			return nil
		}
	}
	return out
}

// floatToInt16 把 -1.0–1.0 的浮点样本转成 16bit 整数（饱和）。
func floatToInt16(v float64) int16 {
	if v > 1 {
		v = 1
	} else if v < -1 {
		v = -1
	}
	return int16(v * 32767)
}

// extended80 把 AIFF 的 80-bit IEEE 754 extended 采样率转成 float64。
//
// 布局：1 位符号 + 15 位指数（偏置 16383）+ 64 位尾数（最高位是整数位）。
func extended80(b []byte) float64 {
	if len(b) < aiffRateBytes {
		return 0
	}
	sign := b[0] & 0x80
	exp := int(b[0]&0x7f)<<8 | int(b[1])
	mant := be64(b, 2)
	if exp == 0 && mant == 0 {
		return 0
	}
	v := float64(mant) * math.Pow(2, float64(exp-16383-63))
	if sign != 0 {
		v = -v
	}
	return v
}

// parseAIFF 解析 AIFF/AIFC。
//
// chunk 结构与大端 WAV 类似：FORM <size> AIFF，之后 (id, size, body, pad)。
// COMM 给声道/帧数/位深/采样率，SSND 给样本，MARK+INST 给循环点。
func parseAIFF(data []byte) *PCMData {
	aifc := string(data[8:12]) == "AIFC"
	var comm, ssnd, mark, inst []byte
	pos := 12
	for pos+8 <= len(data) {
		id := string(data[pos : pos+4])
		size := be32(data, pos+4)
		if size < 0 {
			size = 0
		}
		body := pos + 8
		if size > len(data)-body {
			size = len(data) - body
		}
		switch id {
		case "COMM":
			comm = data[body : body+size]
		case "SSND":
			ssnd = data[body : body+size]
		case "MARK":
			mark = data[body : body+size]
		case "INST":
			inst = data[body : body+size]
		}
		pos = body + size
		if size&1 != 0 {
			pos++
		}
	}
	if len(comm) < 18 || len(ssnd) < 8 {
		return nil
	}
	channels := be16(comm, 0)
	frames := be32(comm, 2)
	bits := be16(comm, 6)
	rate := int(math.Round(extended80(comm[8:18])))
	if channels <= 0 || bits <= 0 || rate <= 0 {
		return nil
	}

	littleEndian := false
	if aifc && len(comm) >= 22 {
		switch string(comm[18:22]) {
		case "NONE", "twos":
			// 大端有符号 PCM
		case "sowt":
			littleEndian = true
		default:
			return nil // 有压缩（ULAW 等），本移植不展开
		}
	}

	offset := be32(ssnd, 0)
	start := 8 + offset
	if start < 8 || start > len(ssnd) {
		return nil
	}
	samples := decodeAIFFSamples(ssnd[start:], bits, channels, littleEndian)
	if samples == nil {
		return nil
	}
	n := len(samples) / channels
	if frames > 0 && frames < n {
		n = frames // COMM 的帧数是权威长度
		samples = samples[:n*channels]
	}
	p := &PCMData{
		SampleRate:    rate,
		Channels:      channels,
		BitsPerSample: bits,
		Frames:        n,
		Samples:       samples,
		Container:     "aiff",
	}

	// MARK：id(u16) position(u32) pstring(name)。
	// INST：sustainLoop 在偏移 8：playMode(u16) beginMarker(u16) endMarker(u16)。
	// 只有 playMode != 0 才是循环。marker 的 position 单位是帧。
	if len(mark) >= 2 && len(inst) >= 14 {
		count := be16(mark, 0)
		positions := make(map[int]int, count)
		mp := 2
		for i := 0; i < count && mp+7 <= len(mark); i++ {
			id := be16(mark, mp)
			position := be32(mark, mp+2)
			nameLen := int(mark[mp+6])
			mp += 7 + nameLen
			if (nameLen & 1) == 0 {
				mp++ // pstring 补齐到偶数长度
			}
			positions[id] = position
		}
		playMode := be16(inst, 8)
		begin, end := be16(inst, 10), be16(inst, 12)
		if playMode != 0 {
			lo, okLo := positions[begin]
			hi, okHi := positions[end]
			if okLo && okHi {
				if lo < 0 {
					lo = 0
				}
				if hi > n {
					hi = n
				}
				if hi > lo {
					p.HasLoop = true
					p.LoopStart = lo
					p.LoopEnd = hi
				}
			}
		}
	}
	return p
}

// decodeAIFFSamples 把 AIFF 样本转成 16bit 交错样本。
func decodeAIFFSamples(raw []byte, bits, channels int, littleEndian bool) []int16 {
	bytesPer := (bits + 7) / 8
	if bytesPer <= 0 || channels <= 0 {
		return nil
	}
	frames := len(raw) / (bytesPer * channels)
	if frames <= 0 {
		return nil
	}
	u16 := func(b []byte) int {
		if littleEndian {
			return int(binary.LittleEndian.Uint16(b))
		}
		return int(binary.BigEndian.Uint16(b))
	}
	out := make([]int16, frames*channels)
	for i := 0; i < frames*channels; i++ {
		b := raw[i*bytesPer:]
		switch bits {
		case 8:
			out[i] = int16(int8(b[0])) << 8
		case 16:
			out[i] = int16(u16(b))
		case 24:
			var v int32
			if littleEndian {
				v = int32(b[0]) | int32(b[1])<<8 | int32(b[2])<<16
			} else {
				v = int32(b[0])<<16 | int32(b[1])<<8 | int32(b[2])
			}
			v = v << 8 >> 8
			out[i] = int16(v >> 8)
		case 32:
			var v int32
			if littleEndian {
				v = int32(binary.LittleEndian.Uint32(b))
			} else {
				v = int32(binary.BigEndian.Uint32(b))
			}
			out[i] = int16(v >> 16)
		default:
			return nil
		}
	}
	return out
}

// DurationMS 返回整段音频的时长（毫秒）。缺少时长信息时返回 0。
func (p *PCMData) DurationMS() int {
	if p == nil || p.SampleRate <= 0 || p.Frames <= 0 {
		return 0
	}
	return int(int64(p.Frames) * 1000 / int64(p.SampleRate))
}

// Extension 返回物化文件应使用的扩展名。
func (p *PCMData) Extension() string {
	if p == nil {
		return ""
	}
	switch p.Container {
	case "ogg":
		return "ogg"
	case "mp3":
		return "mp3"
	default:
		// AIFF 也转成 WAV 输出：宿主只需要一种可播放格式。
		return "wav"
	}
}

// WAVBytes 把解码数据编码成可播放的 16bit PCM WAV（小端）。
//
// 有循环点时附带 smpl chunk，宿主/播放器可以据此循环。压缩容器返回 nil。
func (p *PCMData) WAVBytes() []byte {
	if p == nil || p.Raw != nil || len(p.Samples) == 0 {
		return nil
	}
	channels := p.Channels
	if channels <= 0 {
		channels = 1
	}
	rate := p.SampleRate
	if rate <= 0 {
		rate = 44100
	}
	dataLen := len(p.Samples) * 2
	smplLen := 0
	if p.HasLoop && p.LoopEnd > p.LoopStart {
		smplLen = 8 + 60
	}
	// "WAVE" 之后的内容：fmt chunk + 可选 smpl chunk + data chunk。
	total := 4 + (8 + 16) + smplLen + (8 + dataLen)
	buf := make([]byte, 8+total)
	copy(buf[0:], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(total))
	copy(buf[8:], "WAVE")

	pos := 12
	copy(buf[pos:], "fmt ")
	binary.LittleEndian.PutUint32(buf[pos+4:], 16)
	binary.LittleEndian.PutUint16(buf[pos+8:], 1) // PCM
	binary.LittleEndian.PutUint16(buf[pos+10:], uint16(channels))
	binary.LittleEndian.PutUint32(buf[pos+12:], uint32(rate))
	binary.LittleEndian.PutUint32(buf[pos+16:], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(buf[pos+20:], uint16(channels*2))
	binary.LittleEndian.PutUint16(buf[pos+22:], 16)
	pos += 8 + 16

	if smplLen != 0 {
		copy(buf[pos:], "smpl")
		binary.LittleEndian.PutUint32(buf[pos+4:], 60)
		body := pos + 8
		binary.LittleEndian.PutUint32(buf[body+8:], uint32(1e9/rate)) // samplePeriod
		buf[body+12] = 60                                             // MIDI unity note
		binary.LittleEndian.PutUint32(buf[body+28:], 1)               // numSampleLoops
		loop := body + 36
		binary.LittleEndian.PutUint32(buf[loop+8:], uint32(p.LoopStart))
		binary.LittleEndian.PutUint32(buf[loop+12:], uint32(p.LoopEnd))
		pos += 8 + 60
	}

	copy(buf[pos:], "data")
	binary.LittleEndian.PutUint32(buf[pos+4:], uint32(dataLen))
	pos += 8
	for _, s := range p.Samples {
		binary.LittleEndian.PutUint16(buf[pos:], uint16(s))
		pos += 2
	}
	return buf
}

// toStereoSamples 把任意声道数的样本转成交错立体声。
//
// 单声道复制到左右；多于两声道时取前两个（System35 的 WAV 实际只有
// 单声道/立体声，这里的选择只是防御）。
func (p *PCMData) toStereoSamples() []int16 {
	if p == nil || len(p.Samples) == 0 || p.Channels <= 0 {
		return nil
	}
	if p.Channels == 2 {
		out := make([]int16, len(p.Samples))
		copy(out, p.Samples)
		return out
	}
	out := make([]int16, p.Frames*2)
	for i := 0; i < p.Frames; i++ {
		if p.Channels == 1 {
			v := p.Samples[i]
			out[i*2], out[i*2+1] = v, v
		} else {
			out[i*2] = p.Samples[i*p.Channels]
			out[i*2+1] = p.Samples[i*p.Channels+1]
		}
	}
	return out
}

// resample 用线性插值把样本重采样到 rate。raw 数据原样返回。
func (p *PCMData) resample(rate int) *PCMData {
	if p == nil || p.Raw != nil || p.SampleRate == rate || p.SampleRate <= 0 || rate <= 0 || p.Frames == 0 {
		return p
	}
	ratio := float64(p.SampleRate) / float64(rate)
	frames := int(float64(p.Frames) / ratio)
	if frames <= 0 {
		return nil
	}
	out := make([]int16, frames*p.Channels)
	for i := 0; i < frames; i++ {
		src := float64(i) * ratio
		i0 := int(src)
		frac := src - float64(i0)
		i1 := i0 + 1
		if i0 >= p.Frames {
			i0 = p.Frames - 1
		}
		if i1 >= p.Frames {
			i1 = p.Frames - 1
		}
		for c := 0; c < p.Channels; c++ {
			a := float64(p.Samples[i0*p.Channels+c])
			b := float64(p.Samples[i1*p.Channels+c])
			out[i*p.Channels+c] = int16(a + (b-a)*frac)
		}
	}
	q := *p
	q.SampleRate = rate
	q.Frames = frames
	q.Samples = out
	return &q
}

// MixLR 对应上游 pcm_mixlr：noL 的右声道换成 noR 的右声道（或反之），
// 长度取较长者。
//
// 上游 mixer_decode 返回的样本已经统一成输出采样率；本移植保留原始采样率，
// 因此两边采样率不同时先线性重采样到较高的一方再合成。
func MixLR(left, right *PCMData) *PCMData {
	if left == nil || right == nil || left.Raw != nil || right.Raw != nil {
		return nil
	}
	rate := left.SampleRate
	if right.SampleRate > rate {
		rate = right.SampleRate
	}
	l := left.resample(rate)
	r := right.resample(rate)
	if l == nil || r == nil {
		return nil
	}
	ls := l.toStereoSamples()
	rs := r.toStereoSamples()
	if ls == nil || rs == nil {
		return nil
	}
	lf, rf := len(ls)/2, len(rs)/2
	var out []int16
	if lf >= rf {
		out = ls
		i := 0
		for ; i < rf; i++ {
			out[i*2+1] = rs[i*2+1]
		}
		for ; i < lf; i++ {
			out[i*2+1] = 0
		}
	} else {
		out = rs
		i := 0
		for ; i < lf; i++ {
			out[i*2] = ls[i*2]
		}
		for ; i < rf; i++ {
			out[i*2] = 0
		}
	}
	frames := len(out) / 2
	return &PCMData{
		SampleRate:    rate,
		Channels:      2,
		BitsPerSample: 16,
		Frames:        frames,
		Samples:       out,
		Container:     "wav",
	}
}

// WAITable 是 .wai 文件里的"波形编号 -> volume valancer 通道"映射。
//
// 对应上游 audio_meta.c 的 wai_channels。WAI 是游戏目录里的独立文件，
// 不是 ALD 资源；Init 只拿到 ALD 读取回调，因此由 session 在拿到文件后
// 调用 Manager.LoadWAI 注入。没有 WAI 时上游把 PCM 通道归到 SE_VOLVAL_CH。
type WAITable struct {
	channels []int
}

// ParseWAI 解析 .wai 数据。
//
// 头部 24 字节："XI2\0"、记录数（偏移 8）、版本（偏移 12，必须是 3）。
// 之后每条记录 12 字节，通道号在记录内偏移 8。
func ParseWAI(data []byte) *WAITable {
	if len(data) < 24 || data[0] != 'X' || data[1] != 'I' || data[2] != '2' || data[3] != 0 {
		return nil
	}
	count := le32(data, 8)
	if count <= 0 || le32(data, 12) != 3 {
		return nil
	}
	if count > (len(data)-24)/12 {
		count = (len(data) - 24) / 12
	}
	channels := make([]int, count)
	for i := 0; i < count; i++ {
		channels[i] = le32(data, 24+i*12+8)
	}
	return &WAITable{channels: channels}
}

// MixChannel 对应 wai_mixch：越界返回 -1。
func (w *WAITable) MixChannel(no int) int {
	if w == nil || no < 0 || no >= len(w.channels) {
		return -1
	}
	return w.channels[no]
}
