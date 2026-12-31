package format

// OMV 影片容器（crates/siglus_assets/src/omv.rs）。
//
// OMV 是 Siglus 的 Theora-in-Ogg 影片包装：固定元数据头 + 页表/包表（用于
// 精确 seek）+ Ogg 比特流。视频解码交给宿主（Android 的 fvp/libmdk 或
// 平台 MediaCodec 都能解 Ogg/Theora），Go 侧只做**索引与 seek 规划**：
//
//   - 读取头（宽高、帧间隔）；
//   - 读取页表/包表；
//   - 给定目标帧号，算出"从哪个文件偏移开始喂 Ogg 页、从哪个包号开始编号"。
//
// 为什么必须规划而不是直接从头解：Theora 的帧间预测要求从关键帧开始解码，
// 而 Ogg 页可以跨包延续。原引擎（tona3）的做法是"回退到能重建关键帧所在
// 包的最早页，喂入后丢弃已完成的旧包，再从关键帧页的 top_packet_no 开始
// 编号"。这套语义必须逐条复刻，否则从中间跳转会解出面噪。

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

const (
	omvHeaderMinSize   = 0x58
	omvTheoraPageSize  = 0x1C
	omvTheoraPacketSize = 0x20
	omvOGGScanChunk    = 64 * 1024

	OMVTheoraRGB  uint32 = 0
	OMVTheoraRGBA uint32 = 1
	OMVTheoraYUV  uint32 = 2
)

var (
	ErrOMVHeader    = errors.New("omv: header too small")
	ErrOMVLayout    = errors.New("omv: invalid layout")
	ErrOMVFrame     = errors.New("omv: frame index out of range")
	ErrOMVNoOgg     = errors.New("omv: OggS not found in payload")
	ErrOMVSeekIndex = errors.New("omv: inconsistent seek index")
)

type OMVHeader struct {
	HeaderSize       uint32
	Version          uint32
	TheoraType       uint32
	DisplayWidth     uint32
	DisplayHeight    uint32
	FrameTimeUS      uint32
	MaxDataSize      uint32 // 原字段名，v1.1 实际是 Theora serial
	PageCountHint    uint32
	PacketCountHint  uint32
}

type OMVPage struct {
	OwnPageNo    int32
	IsEOS        bool
	IsKeyPage    bool
	PageSize     int32
	SeekOffset   int32
	SeekPageNo   int32
	PacketCount  int32
	TopPacketNo  int32
}

type OMVPacket struct {
	OwnPacketNo       int32
	OwnPageNo         int32
	OwnPacketNoInPage int32
	IsKeyFrame        bool
	KeyFramePacketNo  int32
	KeyFramePageNo    int32
	FrameTimeStart    int32
	FrameTimeEnd      int32
}

// OMVFile 是打开后的 OMV（只持有索引，不持有内容）。
type OMVFile struct {
	Header        OMVHeader
	Pages         []OMVPage
	Packets       []OMVPacket
	// SeekTop 是页表 seek 偏移的基准（头 + 页表 + 包表之后）。
	SeekTop       int64
	// OggDataOffset 是内嵌 Ogg 流的绝对文件偏移。
	OggDataOffset int64
}

// OMVReadHeader 只读固定头（播放前的 READY 路径用它，不解 seek 表）。
func OMVReadHeader(r io.ReaderAt) (OMVHeader, error) {
	prefix := make([]byte, omvHeaderMinSize)
	if _, err := r.ReadAt(prefix, 0); err != nil {
		return OMVHeader{}, ErrOMVHeader
	}
	return omvParseHeader(prefix)
}

func omvParseHeader(buf []byte) (OMVHeader, error) {
	if len(buf) < omvHeaderMinSize {
		return OMVHeader{}, ErrOMVHeader
}

	u32 := func(off int) uint32 { return uint32(buf[off]) | uint32(buf[off+1])<<8 | uint32(buf[off+2])<<16 | uint32(buf[off+3])<<24 }
	h := OMVHeader{
		HeaderSize:      u32(0x00),
		Version:         u32(0x04),
		TheoraType:      u32(0x28),
		DisplayWidth:    u32(0x2c),
		DisplayHeight:   u32(0x30),
		FrameTimeUS:     u32(0x3c),
		MaxDataSize:     u32(0x40),
		PageCountHint:   u32(0x4c),
		PacketCountHint: u32(0x50),
	}
	if h.HeaderSize < omvHeaderMinSize {
		return OMVHeader{}, fmt.Errorf("%w: header size %#x", ErrOMVLayout, h.HeaderSize)
	}
	if h.TheoraType > OMVTheoraYUV {
		return OMVHeader{}, fmt.Errorf("%w: theora type %d", ErrOMVLayout, h.TheoraType)
	}
	if h.DisplayWidth == 0 || h.DisplayHeight == 0 {
		return OMVHeader{}, fmt.Errorf("%w: display size %dx%d", ErrOMVLayout, h.DisplayWidth, h.DisplayHeight)
	}
	return h, nil
}

// OMVOpen 读取头、页表、包表，并定位内嵌 Ogg。
//
// size 是文件的已知长度（来自 stat）；传入 0 表示未知，此时只按 ReaderAt
// 读到失败为止（调用方一般都有 size）。
func OMVOpen(r io.ReaderAt, size int64) (*OMVFile, error) {
	h, err := OMVReadHeader(r)
	if err != nil {
		return nil, err
	}
	pageCount := int64(h.PageCountHint)
	packetCount := int64(h.PacketCountHint)
	if pageCount > 1<<22 || packetCount > 1<<22 {
		return nil, ErrOMVLayout
	}
	pagesBytes := pageCount * omvTheoraPageSize
	packetsBytes := packetCount * omvTheoraPacketSize
	seekTop := int64(h.HeaderSize) + pagesBytes + packetsBytes
	if size > 0 && seekTop > size {
		return nil, fmt.Errorf("%w: table end %d > file %d", ErrOMVLayout, seekTop, size)
	}

	pageTable := make([]byte, pagesBytes)
	if pagesBytes > 0 {
		if _, err := r.ReadAt(pageTable, int64(h.HeaderSize)); err != nil {
			return nil, err
		}
	}
	packetTable := make([]byte, packetsBytes)
	if packetsBytes > 0 {
		if _, err := r.ReadAt(packetTable, int64(h.HeaderSize)+pagesBytes); err != nil {
			return nil, err
		}
	}

	pages, err := omvParsePages(pageTable, int(pageCount))
	if err != nil {
		return nil, err
	}
	packets, err := omvParsePackets(packetTable, int(packetCount))
	if err != nil {
		return nil, err
	}

	// 定位 Ogg：首选"页表[0].seek_offset"，校验 4 字节魔数；否则从 seekTop
	// 起分块扫描。
	var oggOffset int64
	if len(pages) > 0 && pages[0].SeekOffset >= 0 {
		candidate := seekTop + int64(pages[0].SeekOffset)
		if omvHasOggMagic(r, candidate) {
			oggOffset = candidate
		}
	}
	if oggOffset == 0 && (len(pages) == 0 || pages[0].SeekOffset < 0 || !omvHasOggMagic(r, seekTop+int64(pages[0].SeekOffset))) {
		off, err := omvScanOgg(r, seekTop, size)
		if err != nil {
			return nil, err
		}
		oggOffset = off
	}
	return &OMVFile{
		Header: h, Pages: pages, Packets: packets,
		SeekTop: seekTop, OggDataOffset: oggOffset,
	}, nil
}

func omvParsePages(buf []byte, count int) ([]OMVPage, error) {
	out := make([]OMVPage, 0, count)
	for i := 0; i < count; i++ {
		base := i * omvTheoraPageSize
		if base+omvTheoraPageSize > len(buf) {
			return nil, fmt.Errorf("%w: truncated page table row %d", ErrOMVLayout, i)
		}
		row := buf[base : base+omvTheoraPageSize]
		i32 := func(off int) int32 {
			return int32(uint32(row[off]) | uint32(row[off+1])<<8 | uint32(row[off+2])<<16 | uint32(row[off+3])<<24)
		}
		out = append(out, OMVPage{
			OwnPageNo:   i32(0x00),
			IsEOS:       row[0x04] != 0,
			IsKeyPage:   row[0x05] != 0,
			PageSize:    i32(0x08),
			SeekOffset:  i32(0x0c),
			SeekPageNo:  i32(0x10),
			PacketCount: i32(0x14),
			TopPacketNo: i32(0x18),
		})
	}
	return out, nil
}

func omvParsePackets(buf []byte, count int) ([]OMVPacket, error) {
	out := make([]OMVPacket, 0, count)
	for i := 0; i < count; i++ {
		base := i * omvTheoraPacketSize
		if base+omvTheoraPacketSize > len(buf) {
			return nil, fmt.Errorf("%w: truncated packet table row %d", ErrOMVLayout, i)
		}
		row := buf[base : base+omvTheoraPacketSize]
		i32 := func(off int) int32 {
			return int32(uint32(row[off]) | uint32(row[off+1])<<8 | uint32(row[off+2])<<16 | uint32(row[off+3])<<24)
		}
		out = append(out, OMVPacket{
			OwnPacketNo:       i32(0x00),
			OwnPageNo:         i32(0x04),
			OwnPacketNoInPage: i32(0x08),
			IsKeyFrame:        row[0x0c] != 0,
			KeyFramePacketNo:  i32(0x10),
			KeyFramePageNo:    i32(0x14),
			FrameTimeStart:    i32(0x18),
			FrameTimeEnd:      i32(0x1c),
		})
	}
	return out, nil
}

// OMVInfo 是 OMV 的快速探测结果（头 + 内嵌 Theora 识别头，不解码像素）：
// PicRect 是 Theora pic 矩形 [x,y,w,h]，CodedW/H 是整帧尺寸；
// HasAlphaCoded 表示 coded 高度大于 pic 高度（alpha 行藏在可见图下方）；
// TheoraType 为 RGBA 时同样判 HasAlpha。DurationMS = packet_count_hint ×
// frame_time（与 Rust prepare_omv 的 decoded_frames × 帧间隔同口径）。
// 找不到 Theora 识别头时回退到 OMV 头的 display 尺寸（Pic=Coded=Display）。
type OMVInfo struct {
	Header      OMVHeader
	PicRect     [4]int32
	CodedW      int32
	CodedH      int32
	PicW        int32
	PicH        int32
	FrameTimeMS int64
	DurationMS  int64
	HasAlpha    bool
}

// ProbeOMV 解析一份完整 OMV 字节做探测；头损坏返回 error。
func ProbeOMV(data []byte) (OMVInfo, error) {
	h, err := omvParseHeader(data)
	if err != nil {
		return OMVInfo{}, err
	}
	info := OMVInfo{
		Header:      h,
		PicW:        int32(h.DisplayWidth),
		PicH:        int32(h.DisplayHeight),
		CodedW:      int32(h.DisplayWidth),
		CodedH:      int32(h.DisplayHeight),
		PicRect:     [4]int32{0, 0, int32(h.DisplayWidth), int32(h.DisplayHeight)},
		FrameTimeMS: int64(h.FrameTimeUS) / 1000,
		HasAlpha:    h.TheoraType == OMVTheoraRGBA,
	}
	if h.FrameTimeUS > 0 {
		info.DurationMS = int64(h.PacketCountHint) * int64(h.FrameTimeUS) / 1000
	}
	if cw, ch, pw, ph, px, py, ok := omvProbeTheoraHeader(data, h); ok {
		info.CodedW, info.CodedH = cw, ch
		info.PicW, info.PicH = pw, ph
		info.PicRect = [4]int32{px, py, pw, ph}
		// alpha 行位于 pic 高度之下（RGBA 布局把 A 拆进三平面下三分之一行）：
		info.HasAlpha = ch > ph || info.HasAlpha
	}
	return info, nil
}

// omvProbeTheoraHeader 在内嵌 Ogg 里找 Theora 识别包并读 pic/coded 尺寸（毫秒级位读，不解码）。
func omvProbeTheoraHeader(data []byte, h OMVHeader) (codedW, codedH, picW, picH, picX, picY int32, ok bool) {
	// Ogg 起点按头里的页/包表长算（不真读表）：seekTop 处应是 "OggS"，
	// 对不上再从头之后扫描第一处魔数。
	start := -1
	seekTop := int64(h.HeaderSize) + int64(h.PageCountHint)*omvTheoraPageSize + int64(h.PacketCountHint)*omvTheoraPacketSize
	if seekTop >= 0 && seekTop+4 <= int64(len(data)) && string(data[seekTop:seekTop+4]) == "OggS" {
		start = int(seekTop)
	} else if int(h.HeaderSize) < len(data) {
		if idx := bytes.Index(data[int(h.HeaderSize):], []byte("OggS")); idx >= 0 {
			start = int(h.HeaderSize) + idx
		}
	}
	if start < 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	// 按页扫：每条逻辑流拼首包，直到某串首包是 0x80+"theora"。
	packets := make(map[uint32][]byte)
	theoraSerial := uint32(0)
	haveSerial := false
	for pos := start; pos+27 <= len(data); {
		if string(data[pos:pos+4]) != "OggS" || data[pos+4] != 0 {
			next := bytes.Index(data[pos+1:], []byte("OggS"))
			if next < 0 {
				return 0, 0, 0, 0, 0, 0, false
			}
			pos = pos + 1 + next
			continue
		}
		segCount := int(data[pos+26])
		bodyStart := pos + 27 + segCount
		if bodyStart > len(data) {
			break
		}
		serial := uint32(data[pos+14]) | uint32(data[pos+15])<<8 | uint32(data[pos+16])<<16 | uint32(data[pos+17])<<24
		bodyLen, firstPktLen, pktEnds := 0, 0, false
		for i := 0; i < segCount; i++ {
			s := int(data[pos+27+i])
			bodyLen += s
			if !pktEnds {
				firstPktLen += s
				if s < 255 {
					pktEnds = true
				}
			}
		}
		if bodyStart+bodyLen > len(data) {
			bodyLen = len(data) - bodyStart
			if firstPktLen > bodyLen {
				firstPktLen = bodyLen
			}
		}
		if !haveSerial {
			if _, seen := packets[serial]; seen || data[pos+5]&0x02 != 0 {
				buf := append(packets[serial], data[bodyStart:bodyStart+firstPktLen]...)
				if len(buf) > 64 {
					buf = buf[:64]
				}
				packets[serial] = buf
				if pktEnds && len(buf) >= 7 && buf[0] == 0x80 && string(buf[1:7]) == "theora" {
					theoraSerial = serial
					haveSerial = true
					packets[serial] = buf
					break
				}
				if pktEnds {
					delete(packets, serial)
				}
			}
			if data[pos+5]&0x04 != 0 {
				break
			}
		}
		_ = theoraSerial
		pos = bodyStart + bodyLen
	}
	if !haveSerial {
		return 0, 0, 0, 0, 0, 0, false
	}
	return parseTheoraIdent(packets[theoraSerial])
}

// parseTheoraIdent 读 Theora 识别包的尺寸段（theora-rs decinfo 同序，MSB 位流）。
func parseTheoraIdent(pkt []byte) (codedW, codedH, picW, picH, picX, picY int32, ok bool) {
	br := &omvBitReader{data: pkt, bitPos: 7 * 8}
	br.read(8)
	br.read(8)
	br.read(8) // version major/minor/subminor
	codedW = int32(br.read(16)) << 4
	codedH = int32(br.read(16)) << 4
	picW = int32(br.read(24))
	picH = int32(br.read(24))
	rawX := int32(br.read(8))
	rawY := int32(br.read(8))
	if br.err || codedW <= 0 || codedH <= 0 || picW <= 0 || picH <= 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	picX = rawX
	picY = codedH - picH - rawY // 与 theora-rs 一致：存的是距底边偏移，翻成左上原点
	return codedW, codedH, picW, picH, picX, picY, true
}

type omvBitReader struct {
	data   []byte
	bitPos int
	err    bool
}

func (b *omvBitReader) read(n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		byteIdx := b.bitPos / 8
		if byteIdx >= len(b.data) {
			b.err = true
			return v
		}
		bit := (b.data[byteIdx] >> uint(7-b.bitPos%8)) & 1
		v = v<<1 | uint32(bit)
		b.bitPos++
	}
	return v
}

// OMVSeekPoint 是播放器从某帧开始解码所需的全部信息。
type OMVSeekPoint struct {
	// FileOffset：必须喂入的第一张 Ogg 页的绝对偏移（回退页）。
	FileOffset int64
	// KeyPageFileOffset：关键帧页的偏移。
	KeyPageFileOffset int64
	SeekPageNo        int
	// FirstPacketNo：回退页喂完并丢弃旧包后，从哪个包号开始编号。
	FirstPacketNo int
	KeyFramePageNo int
	KeyFramePacketNo int
	TargetPacketNo int
}

// SeekPointForFrame 复刻 tona3 的 seek 规划，校验链逐条保留。
func (o *OMVFile) SeekPointForFrame(frameNo int) (*OMVSeekPoint, error) {
	if frameNo < 0 || frameNo >= len(o.Packets) {
		return nil, ErrOMVFrame
	}
	pkt := &o.Packets[frameNo]
	if int(pkt.OwnPacketNo) != frameNo {
		return nil, fmt.Errorf("%w: packet row %d identifies as %d", ErrOMVSeekIndex, frameNo, pkt.OwnPacketNo)
	}
	if pkt.KeyFramePacketNo < 0 {
		return nil, ErrOMVSeekIndex
	}
	kf := int(pkt.KeyFramePacketNo)
	if kf > frameNo || kf >= len(o.Packets) {
		return nil, fmt.Errorf("%w: key packet %d for frame %d", ErrOMVSeekIndex, kf, frameNo)
	}
	if !o.Packets[kf].IsKeyFrame {
		return nil, fmt.Errorf("%w: key packet %d not a key frame", ErrOMVSeekIndex, kf)
	}
	if pkt.KeyFramePageNo < 0 {
		return nil, ErrOMVSeekIndex
	}
	if o.Packets[kf].OwnPageNo != pkt.KeyFramePageNo {
		return nil, fmt.Errorf("%w: key packet page mismatch", ErrOMVSeekIndex)
	}
	kp := int(pkt.KeyFramePageNo)
	if kp >= len(o.Pages) || int(o.Pages[kp].OwnPageNo) != kp {
		return nil, ErrOMVSeekIndex
	}
	keyPage := &o.Pages[kp]
	if keyPage.SeekPageNo < 0 {
		return nil, ErrOMVSeekIndex
	}
	sp := int(keyPage.SeekPageNo)
	if sp > kp {
		return nil, fmt.Errorf("%w: seek page after key page", ErrOMVSeekIndex)
	}
	if sp >= len(o.Pages) || int(o.Pages[sp].OwnPageNo) != sp {
		return nil, ErrOMVSeekIndex
	}
	seekPage := &o.Pages[sp]
	// 关键：seek_page.top_packet_no == -1 是合法状态（该页只开始了一个跨页包），
	// 不能当成损坏索引——这正是原实现踩过的坑。
	if keyPage.TopPacketNo < 0 {
		return nil, fmt.Errorf("%w: negative first packet", ErrOMVSeekIndex)
	}
	first := int(keyPage.TopPacketNo)
	if first > kf {
		return nil, fmt.Errorf("%w: page starts after key packet", ErrOMVSeekIndex)
	}
	if seekPage.SeekOffset < 0 || keyPage.SeekOffset < 0 {
		return nil, ErrOMVSeekIndex
	}
	fileOffset := o.SeekTop + int64(seekPage.SeekOffset)
	keyOffset := o.SeekTop + int64(keyPage.SeekOffset)
	if keyOffset < fileOffset {
		return nil, fmt.Errorf("%w: key page precedes seek page", ErrOMVSeekIndex)
	}
	return &OMVSeekPoint{
		FileOffset:        fileOffset,
		KeyPageFileOffset: keyOffset,
		SeekPageNo:        sp,
		FirstPacketNo:     first,
		KeyFramePageNo:    kp,
		KeyFramePacketNo:  kf,
		TargetPacketNo:    frameNo,
	}, nil
}

func omvHasOggMagic(r io.ReaderAt, offset int64) bool {
	if offset < 0 {
		return false
	}
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], offset); err != nil {
		return false
	}
	return magic == [4]byte{'O', 'g', 'g', 'S'}
}

// omvScanOgg 从 start 起分块找 "OggS"。块间保留最后 3 字节，保证跨块命中。
func omvScanOgg(r io.ReaderAt, start, size int64) (int64, error) {
	absolute := start
	carry := make([]byte, 0, 3)
	chunk := make([]byte, omvOGGScanChunk)
	for {
		n, err := r.ReadAt(chunk, absolute)
		if n <= 0 {
			break
		}
		window := make([]byte, 0, len(carry)+n)
		window = append(window, carry...)
		window = append(window, chunk[:n]...)
		for i := 0; i+4 <= len(window); i++ {
			if window[i] == 'O' && window[i+1] == 'g' && window[i+2] == 'g' && window[i+3] == 'S' {
				return absolute - int64(len(carry)) + int64(i), nil
			}
		}
		carry = carry[:0]
		keep := min(3, len(window))
		carry = append(carry, window[len(window)-keep:]...)
		absolute += int64(n)
		if err != nil && err != io.EOF {
			break
		}
		if err == io.EOF {
			break
		}
		// 文件长度已知时不越过末尾继续读。
		if size > 0 && absolute >= size {
			break
		}
	}
	return 0, ErrOMVNoOgg
}
