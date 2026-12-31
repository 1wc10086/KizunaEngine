package format

// Ogg/Vorbis 与 WAV 时长探测（不解码）：页结构 + 识别头 + 末页 granule。
//
// 给 session 音轨计时用：老实现只偷看文件头 256 字节找采样率、没有时长。
// 这里完整扫页：Vorbis identification 头取声道/采样率，最大 granule
// position（每声道样本数）除以采样率即时长，O(n) 页扫描、只读页头与
// 首包——不解码任何音频帧。
//
// OWP 等单字节 XOR 混淆的流也支持：开头 4 字节不是 "OggS" 时按
// 首字节推 XOR key 并核对后四字节，吻合才逐字节还原（siglus_assets
// ogg_xor 的单字节约定）。

import (
	"encoding/binary"
	"io"
)

// OggVorbisInfo 是一条 Ogg/Vorbis 流的探测结果。
type OggVorbisInfo struct {
	DurationMS int64
	SampleRate int
	Channels   int
}

// OggVorbisDurationMS 是 OggVorbisInfo 的简写（只要时长时用）。
func OggVorbisDurationMS(r io.ReaderAt, size int64) (int64, bool) {
	info, ok := ProbeOggVorbis(r, size)
	if !ok {
		return 0, false
	}
	return info.DurationMS, true
}

// ProbeOggVorbis 扫 Ogg 页探 Vorbis 流的时长/采样率/声道；找不到 Vorbis
// 识别头或没有任何 granule 时返回 ok=false。多逻辑流时选首个 Vorbis 流。
func ProbeOggVorbis(r io.ReaderAt, size int64) (OggVorbisInfo, bool) {
	if r == nil || size <= 0 {
		return OggVorbisInfo{}, false
	}
	p := &oggProbe{r: r, size: size, packets: make(map[uint32][]byte)}
	p.detectXOR()
	var info OggVorbisInfo
	pos := int64(0)
	for pos < size {
		hdr, bodyOff, bodyLen, ok := p.page(pos)
		if !ok {
			next := p.findMagic(pos + 1)
			if next < 0 {
				break
			}
			pos = next
			continue
		}
		isBOS := hdr.typ&0x02 != 0
		isEOS := hdr.typ&0x04 != 0
		if !p.found {
			p.absorbPacket(&hdr, bodyOff, bodyLen, isBOS)
			if p.found {
				info.SampleRate = p.rate
				info.Channels = p.channels
			}
		}
		if p.found && hdr.serial == p.serial && hdr.granule >= 0 && hdr.granule > p.lastGranule {
			p.lastGranule = hdr.granule
		}
		pos = bodyOff + int64(bodyLen)
		if isEOS && p.found && hdr.serial == p.serial {
			break
		}
	}
	if !p.found || p.rate <= 0 || p.lastGranule < 0 {
		return OggVorbisInfo{}, false
	}
	// 先除后乘防溢出：granule 是每声道样本数。
	rate := int64(p.rate)
	info.DurationMS = (p.lastGranule/rate)*1000 + (p.lastGranule%rate)*1000/rate
	return info, true
}

type oggProbe struct {
	r    io.ReaderAt
	size int64
	xor  byte

	packets map[uint32][]byte // serial -> 首包拼装缓冲（识别到 Vorbis 为止）
	found   bool
	serial  uint32
	rate    int
	channels int

	lastGranule int64
}

func (p *oggProbe) readAt(buf []byte, off int64) (int, error) {
	if off < 0 || off >= p.size {
		return 0, io.EOF
	}
	if off+int64(len(buf)) > p.size {
		buf = buf[:p.size-off]
	}
	n, err := p.r.ReadAt(buf, off)
	if p.xor != 0 {
		for i := 0; i < n; i++ {
			buf[i] ^= p.xor
		}
	}
	return n, err
}

func (p *oggProbe) detectXOR() {
	var magic [4]byte
	n, _ := p.readAt(magic[:], 0)
	if n < 4 || string(magic[:]) == "OggS" {
		return
	}
	key := magic[0] ^ 'O'
	if magic[1]^key == 'g' && magic[2]^key == 'g' && magic[3]^key == 'S' {
		p.xor = key
	}
}

func (p *oggProbe) findMagic(from int64) int64 {
	var chunk [8192]byte
	off := from
	for off < p.size {
		n, _ := p.readAt(chunk[:], off)
		if n <= 0 {
			return -1
		}
		for i := 0; i+4 <= n; i++ {
			if chunk[i] == 'O' && chunk[i+1] == 'g' && chunk[i+2] == 'g' && chunk[i+3] == 'S' {
				return off + int64(i)
			}
		}
		if n < 4 {
			return -1
		}
		off += int64(n - 3) // 留 3 字节重叠，魔数跨块不丢
	}
	return -1
}

type oggPageHead struct {
	typ       byte
	granule   int64
	serial    uint32
	seq       uint32
	segCount  int
	segTable  []byte
	bodyLen   int
	firstPkt  int // 本页第一个包在本页 body 中的字节数（拼装未完时为全长）
	pktEnds   bool // 本页内有包终结（某段 <255）
}

// page 读 pos 处页头，失败返回 ok=false（调用方找下一个魔数）。
func (p *oggProbe) page(pos int64) (oggPageHead, int64, int, bool) {
	var h oggPageHead
	var raw [27]byte
	n, _ := p.readAt(raw[:], pos)
	if n < 27 || string(raw[0:4]) != "OggS" || raw[4] != 0 {
		return h, 0, 0, false
	}
	h.typ = raw[5]
	h.granule = int64(binary.LittleEndian.Uint64(raw[6:14]))
	h.serial = binary.LittleEndian.Uint32(raw[14:18])
	h.seq = binary.LittleEndian.Uint32(raw[18:22])
	h.segCount = int(raw[26])
	if pos+27+int64(h.segCount) > p.size {
		return h, 0, 0, false
	}
	h.segTable = make([]byte, h.segCount)
	if n, _ := p.readAt(h.segTable, pos+27); n < h.segCount {
		return h, 0, 0, false
	}
	for _, s := range h.segTable {
		h.bodyLen += int(s)
		if !h.pktEnds {
			h.firstPkt += int(s)
			if s < 255 {
				h.pktEnds = true
			}
		}
	}
	return h, pos + 27 + int64(h.segCount), h.bodyLen, true
}

// absorbPacket 把本页 body 拼到该串首包上；拼出 \x01vorbis 时锁定识别头参数。
func (p *oggProbe) absorbPacket(h *oggPageHead, bodyOff int64, bodyLen int, isBOS bool) {
	buf := p.packets[h.serial]
	if !isBOS && buf == nil && h.seq != 0 {
		return // 没见过 BOS 就从中间页开始的串：首包不是识别头，跳过
	}
	// 已并入的字节 + 本页首包部分：只取到 16 字节足够认头，多余不读。
	want := h.firstPkt
	if !h.pktEnds {
		want = bodyLen
	}
	if got := 16 - len(buf); got < want {
		want = got
	}
	if want > 0 && want <= bodyLen {
		part := make([]byte, want)
		if n, _ := p.readAt(part, bodyOff); n > 0 {
			buf = append(buf, part[:n]...)
		}
	}
	if h.pktEnds {
		if len(buf) >= 16 && buf[0] == 0x01 && string(buf[1:7]) == "vorbis" {
			rate := int(binary.LittleEndian.Uint32(buf[12:16]))
			if rate > 0 {
				p.channels = int(buf[11])
				p.rate = rate
				p.serial = h.serial
				p.lastGranule = -1
				p.found = true
			}
		}
		delete(p.packets, h.serial)
		return
	}
	p.packets[h.serial] = buf
}

// WavInfo 是一份 WAV 的探测结果。
type WavInfo struct {
	DurationMS    int64
	SampleRate    int
	Channels      int
	BitsPerSample int
	DataBytes     int64
}

// WavDurationMS 是 WavInfo 的简写（只要时长时用）；解析失败返 (0,false)。
func WavDurationMS(data []byte) (int64, bool) {
	info, ok := ProbeWav(data)
	if !ok {
		return 0, false
	}
	return info.DurationMS, true
}

// ProbeWav 解析 RIFF/WAVE 的 fmt 与 data chunk 算时长（纯头扫描，不碰样本）。
func ProbeWav(data []byte) (WavInfo, bool) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return WavInfo{}, false
	}
	var info WavInfo
	var byteRate uint32
	haveFmt, haveData := false, false
	for off := 12; off+8 <= len(data); {
		id := string(data[off : off+4])
		size := binary.LittleEndian.Uint32(data[off+4 : off+8])
		body := off + 8
		switch id {
		case "fmt ":
			if int(size) >= 16 && body+16 <= len(data) {
				info.Channels = int(binary.LittleEndian.Uint16(data[body+2 : body+4]))
				info.SampleRate = int(binary.LittleEndian.Uint32(data[body+4 : body+8]))
				byteRate = binary.LittleEndian.Uint32(data[body+8 : body+12])
				info.BitsPerSample = int(binary.LittleEndian.Uint16(data[body+14 : body+16]))
				haveFmt = true
			}
		case "data":
			avail := int64(len(data) - body)
			declared := int64(size)
			// 流式 WAV 的 data 尺寸常填 0xFFFFFFFF：以实际可读字节为准。
			if declared > avail || size == 0xFFFFFFFF {
				declared = avail
			}
			info.DataBytes = declared
			haveData = true
		}
		if haveFmt && haveData {
			break
		}
		// chunk 按偶数字节对齐；size 溢出文件时停下，已扫到的字段仍可用。
		next := int64(body) + int64(size)
		if next%2 == 1 {
			next++
		}
		if next <= int64(off) || next > int64(len(data)) {
			break
		}
		off = int(next)
	}
	if !haveFmt || !haveData || info.SampleRate <= 0 {
		return WavInfo{}, false
	}
	if byteRate == 0 {
		// fmt 缺 byteRate 时按声道数 × 位深推算（8/16 位 PCM 的常见形态）。
		blockAlign := info.Channels * (info.BitsPerSample / 8)
		if blockAlign <= 0 {
			return WavInfo{}, false
		}
		byteRate = uint32(info.SampleRate * blockAlign)
	}
	info.DurationMS = info.DataBytes * 1000 / int64(byteRate)
	return info, true
}
