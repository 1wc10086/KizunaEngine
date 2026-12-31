package rt

import "encoding/binary"

// 容器头部时长/格式探测(不整段解码)。对应参考 yu-sound/src/meta.rs。
//
// 为什么不用 Flutter 给时长:引擎 SOUNDINFO[TOTALTIME] 的语义 = `ov_time_total`
// (最后 page granule / rate ×1000,四舍五入),且 TIME/END/LOOP 都以它为总长。
// 宿主播放器给的时长来自另一套解码路径,OGG 上会与官方 granule 差几十毫秒
// (语料实测 ≤36ms)——这点偏差足以让 LOOPCOUNT/END 判定与官方不一致。所以
// 内核自己从容器头读出与官方同源的值,不依赖解码器。
//
// 官方装载(`0x422ab0`)只做 `ov_open` + `ov_time_total`,随后 `0x422c65` 只建
// 0.5 秒 DirectSound 环 —— **不整段解码**。解码本身在 Flutter 侧。

// AudioMeta 是头部可得的音频元数据。
//
// 字段语义与 Rust `AudioMeta` 逐项对齐:
//   - OGG: Codec=Ogg,bits=16(Vorbis 解出 i16),总帧数精确;
//   - PCM WAVE: Codec=Wav,total = data 长度 / block_align;
//   - ACM(非 PCM WAVE): Codec=Acm,**channels/bits/rate 全 0**、total 未知
//     —— 转换后的输出格式只有 ACM 实际运行才知道,猜它会让 CHANNEL/BIT/
//     SAMPLING/TOTALTIME 给出与官方不同的值。
type AudioMeta struct {
	Codec       AudioCodec
	Channels    uint16
	Bits        uint16
	SampleRate  uint32
	TotalFrames *uint64
}

// AudioCodec 是容器/编码种类(对外 CODEC 枚举:0 Wav / 1 Ogg / 2 Acm)。
//
// 为什么数值必须锁死:手册给 SOUNDINFO[CODEC] 的三个取值 0=WAVE、1=OGG、
// 2=ACM WAVE,脚本会按数值分支(例如"ACM 需要预转换"走另一条装载路径)。
// 早期实现按 iota 排成 Ogg=1/Wav=2/Acm=3,把 Wav 报成 2、Acm 报成 3,
// 与官方完全错位;这里改为显式数值并与 FILETYPE 分开:
// FILETYPE 是内部字段 0=None/1=Ogg/2=Wav(ACM 也报 2,因为它仍是 WAVE 容器)。
type AudioCodec int

const (
	AudioCodecWav AudioCodec = 0
	AudioCodecOgg AudioCodec = 1
	AudioCodecAcm AudioCodec = 2 // WAVE 容器 + 非 PCM tag(官方走 ACM 转换)
)

// Value 返回对外 CODEC 数值(SOUNDINFO[CODEC])。
func (c AudioCodec) Value() int64 { return int64(c) }

func (c AudioCodec) String() string {
	switch c {
	case AudioCodecOgg:
		return "ogg"
	case AudioCodecWav:
		return "wav"
	case AudioCodecAcm:
		return "acm"
	default:
		return "unknown"
	}
}

// TotalMS 返回 TOTALTIME(毫秒);与官方换算逐位同式:
// (frames*1000 + rate/2) / rate(四舍五入)。未知总长时返回 0(时长不可知 ⇒
// END/LOOP 判定退化,与 Rust `unwrap` 口径相同)。
func (m AudioMeta) TotalMS() int64 {
	if m.TotalFrames == nil || m.SampleRate == 0 {
		return 0
	}
	frames := *m.TotalFrames
	ms := (frames*1000 + uint64(m.SampleRate)/2) / uint64(m.SampleRate)
	return int64(ms)
}

// Exact 报告是否具备「不整段解码即可给出精确 TOTALTIME」的条件
// (Rust `is_exact`:有总帧数且采样率非零)。ACM/畸形容器为 false。
func (m AudioMeta) Exact() bool { return m.TotalFrames != nil && m.SampleRate != 0 }

// ProbeAudioMeta 从文件名与字节探测元数据。识别不出返回 ok=false
// (调用方按"未知容器/解码失败"处理,不猜格式)。
func ProbeAudioMeta(name, data []byte) (AudioMeta, bool) {
	_ = name
	switch {
	case len(data) >= 4 && string(data[:4]) == "OggS":
		if oggIsOpus(data) {
			return probeOpusMeta(data)
		}
		return probeOggMeta(data)
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE":
		return probeWavMeta(data)
	}
	return AudioMeta{}, false
}

// --- OGG ---

// oggIsOpus 判定 Ogg 容器里装的是 Opus：首个 page 载荷含 `OpusHead`。
//
// 证据(RFC 7845 §5.1,参考 ogg_is_opus):Opus 的 ident header 必须单独占第一页
// 且以 `OpusHead` 开头。只扫头部 1 KiB,避免把音频数据里偶然的字节串误判。
func oggIsOpus(bytes []byte) bool {
	if len(bytes) < 4 || string(bytes[:4]) != "OggS" {
		return false
	}
	end := len(bytes)
	if end > 1024 {
		end = 1024
	}
	return indexOpusHead(bytes[:end]) >= 0
}

// indexOpusHead 返回 `OpusHead` 在 head 内的首字节偏移(-1 = 不含)。
func indexOpusHead(head []byte) int {
	const marker = "OpusHead"
	for i := 0; i+len(marker) <= len(head); i++ {
		if string(head[i:i+len(marker)]) == marker {
			return i
		}
	}
	return -1
}

// probeOpusMeta 解析 Opus 头部:OpusHead 给声道/pre-skip,尾页 granule 给总帧数。
//
// 证据(RFC 7845 §4;参考 probe_opus):
//   - ident packet = "OpusHead"[version u8][channels u8][pre_skip u16 LE]
//     [input_rate u32 LE][gain i16][mapping u8] ⇒ 至少 19 字节;
//   - granule 以 48 kHz 计,可播放帧数 = 末页 granule - pre_skip(末页 granule
//     已含 end-trim);
//   - Opus 解码恒为 48 kHz,头部 input_rate 只是信息性字段。
func probeOpusMeta(data []byte) (AudioMeta, bool) {
	scan, ok := scanOgg(data)
	if !ok || len(scan.firstPayload) < 19 {
		return AudioMeta{Codec: AudioCodecOgg}, false
	}
	p := scan.firstPayload
	if string(p[:8]) != "OpusHead" {
		return AudioMeta{Codec: AudioCodecOgg}, false
	}
	channels := uint16(p[9])
	preSkip := uint64(binary.LittleEndian.Uint16(p[10:12]))
	if channels == 0 {
		return AudioMeta{Codec: AudioCodecOgg}, false
	}
	var total *uint64
	if scan.total != nil {
		frames := *scan.total
		if frames > preSkip {
			frames -= preSkip
		} else {
			frames = 0
		}
		total = &frames
	}
	return AudioMeta{
		// 容器仍是 Ogg:对外 CODEC 报 1,编码器细节不改变 FILE TYPE 映射。
		Codec:       AudioCodecOgg,
		Channels:    channels,
		Bits:        16,
		SampleRate:  48000,
		TotalFrames: total,
	}, true
}

// oggScan 是一次 page 链扫描的结果。
type oggScan struct {
	firstPayload []byte
	// serial 是首个逻辑流的序列号(只跟随它)。
	serial uint32
	// total 是首个逻辑流最后一条 granule>=0 的 page 的 granule;
	// 分链(chained)时置 nil(总时长是各流之和,单流解码器读不到)。
	total *uint64
}

// probeOggMeta 解析 Vorbis ident header 与首个逻辑流的总帧数。
//
// 首个页载荷 = ident packet:`[0x01]["vorbis"][version u32][channels u8]
// [rate u32]…`。偏移必须按包结构算(payload[11] / payload[12..16])——
// 之前"整段搜 \x01vorbis 再算偏移"的实现差一位,会把 rate 的低/高字节错位。
func probeOggMeta(data []byte) (AudioMeta, bool) {
	scan, ok := scanOgg(data)
	if !ok || len(scan.firstPayload) < 16 {
		return AudioMeta{Codec: AudioCodecOgg}, false
	}
	p := scan.firstPayload
	if p[0] != 0x01 || string(p[1:7]) != "vorbis" {
		// 首个包不是 Vorbis ident header(Opus/Theora 等):不给元数据,
		// 让调用方按未知容器处理。
		return AudioMeta{Codec: AudioCodecOgg}, false
	}
	channels := uint16(p[11])
	sampleRate := binary.LittleEndian.Uint32(p[12:16])
	if channels == 0 || sampleRate == 0 {
		return AudioMeta{Codec: AudioCodecOgg}, false
	}
	return AudioMeta{
		Codec:       AudioCodecOgg,
		Channels:    channels,
		Bits:        16, // Vorbis 解出的就是 i16 PCM
		SampleRate:  sampleRate,
		TotalFrames: scan.total,
	}, true
}

// scanOgg 顺序扫描 page 链:首个 page 载荷 + 首个逻辑流的总帧数。
func scanOgg(data []byte) (oggScan, bool) {
	// 起始搜索限定在文件头 64KB:避免把音频数据里偶然的 "OggS" 当页头。
	searchEnd := len(data)
	if searchEnd > 64*1024 {
		searchEnd = 64 * 1024
	}
	off := 0
	for off+4 <= searchEnd && string(data[off:off+4]) != "OggS" {
		off++
	}
	var out oggScan
	haveSerial := false
	chained := false
	var last uint64
	haveLast := false
	for off+27 <= len(data) {
		page, ok := parseOggPage(data, off)
		if !ok {
			return oggScan{}, false
		}
		if !haveSerial {
			out.serial = page.StreamSN
			out.firstPayload = page.Payload(data)
			haveSerial = true
		} else if page.StreamSN != out.serial && page.Granule > 0 {
			// 第二个逻辑流带音频 ⇒ 总时长不可直读(不猜)。
			chained = true
		}
		if !chained && page.StreamSN == out.serial && page.Granule >= 0 {
			last = uint64(page.Granule)
			haveLast = true
		}
		if page.Next <= off {
			return oggScan{}, false
		}
		off = page.Next
	}
	if haveLast && !chained {
		g := last
		out.total = &g
	}
	return out, haveSerial
}

type oggPage struct {
	HeaderType byte
	Granule    int64
	StreamSN   uint32
	PayloadAt  int
	PayloadEnd int
	Next       int
}

// Payload 返回该 page 的段体(ident header 等)。
func (p oggPage) Payload(data []byte) []byte {
	if p.PayloadAt > p.PayloadEnd || p.PayloadEnd > len(data) {
		return nil
	}
	return data[p.PayloadAt:p.PayloadEnd]
}

// parseOggPage 解析 page 头与段表,给出 payload 区间与下一 page 偏移。
func parseOggPage(data []byte, off int) (oggPage, bool) {
	const headerLen = 27
	if off+headerLen > len(data) || string(data[off:off+4]) != "OggS" {
		return oggPage{}, false
	}
	granule := int64(binary.LittleEndian.Uint64(data[off+6 : off+14]))
	sn := binary.LittleEndian.Uint32(data[off+14 : off+18])
	headerType := data[off+5]
	segCount := int(data[off+26])
	if off+headerLen+segCount > len(data) {
		return oggPage{}, false
	}
	body := 0
	for i := 0; i < segCount; i++ {
		body += int(data[off+headerLen+i])
	}
	payloadAt := off + headerLen + segCount
	next := payloadAt + body
	if next > len(data) {
		// 末页被截断:没有下一有效页,扫描在此结束。
		next = len(data)
	}
	return oggPage{HeaderType: headerType, Granule: granule, StreamSN: sn,
		PayloadAt: payloadAt, PayloadEnd: next, Next: next}, true
}

// --- WAVE ---

// probeWavMeta 解析 `fmt ` 与 `data`;非 PCM(tag!=1)按官方走 ACM。
func probeWavMeta(data []byte) (AudioMeta, bool) {
	fmtOff, fmtLen, ok := wavChunk(data, "fmt ")
	if !ok || fmtLen < 16 {
		return AudioMeta{Codec: AudioCodecWav}, false
	}
	tag := binary.LittleEndian.Uint16(data[fmtOff : fmtOff+2])
	channels := binary.LittleEndian.Uint16(data[fmtOff+2 : fmtOff+4])
	sampleRate := binary.LittleEndian.Uint32(data[fmtOff+4 : fmtOff+8])
	blockAlign := binary.LittleEndian.Uint16(data[fmtOff+12 : fmtOff+14])
	bits := binary.LittleEndian.Uint16(data[fmtOff+14 : fmtOff+16])
	if channels == 0 || sampleRate == 0 {
		return AudioMeta{Codec: AudioCodecWav}, false
	}
	if tag != 1 {
		// 非 PCM(MS-ADPCM 等):官方 0x422e04 的全部非 PCM 分支都走 ACM。
		// 转换后的格式/长度只有实际转换才知道 ⇒ 元数据留零、时长未知。
		return AudioMeta{Codec: AudioCodecAcm}, true
	}
	out := AudioMeta{
		Codec:      AudioCodecWav,
		Channels:   channels,
		Bits:       bits,
		SampleRate: sampleRate,
	}
	if _, dataLen, ok := wavChunk(data, "data"); ok && blockAlign != 0 {
		frames := uint64(dataLen / int(blockAlign))
		out.TotalFrames = &frames
	}
	return out, true
}

// wavChunk 走 RIFF chunk 链找指定 chunk,返回数据区(偏移, 长度)。
//
// 不假设目标 chunk 是第一个:真实资产常在 `fmt ` 前带 JUNK/LIST。
func wavChunk(data []byte, want string) (int, int, bool) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return 0, 0, false
	}
	for off := 12; off+8 <= len(data); {
		id := string(data[off : off+4])
		size := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		body := off + 8
		if size < 0 {
			return 0, 0, false
		}
		if id == want && body+size <= len(data) {
			return body, size, true
		}
		if size == 0 {
			// 零长度非目标 chunk 只推进 8 字节,否则 off 不动会死循环。
			off += 8
			continue
		}
		off = body + size + (size & 1) // chunk 按偶数字节对齐
	}
	return 0, 0, false
}
