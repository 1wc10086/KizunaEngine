package format

import (
	"fmt"
	"io"
)

// MovieInfo 为 CMV/CMV9/MGV 容器头信息（只解析头与索引，不解码像素帧，帧解码由 Flutter 侧负责）。
// 对应 Rust format/cmv.rs（CmvHeader/CmvEntry/CmvIndex）、cmv9.rs（Cmv9Index 的头部字段）、
// mgv.rs（MgvIndex/FrameEntry）。字段名尽量与原结构一一对应，并保留可直接调用的元信息。
type MovieInfo struct {
	Kind           string // CMV3/CMV4/CMV6/CMV8/CMV9/MGV1
	Width          int
	Height         int
	FPS            float64
	DurationMS     uint32
	Frames         uint32 // CMV/CMV9: max_sequence；MGV: 帧表项数
	Rate           uint32
	RateTime       uint32
	MaxSequence    uint32
	ResourceOffset uint32
	BitCount       uint32
	AudioFlag      uint32 // CMV9 为 0（静音）；MGV 无此字段为 0
	Alpha          bool   // CMV8（32 位 JBPE）
	JBP1           bool   // CMV3/CMV4（JBP1 帧）
	Unused         uint32 // CMV word(2)，Rust CmvHeader::unused
	// CMV/CMV9 索引项（顺序与原文件一致；MGV 为空）。
	Entries []MovieEntry
	// MGV 帧表（CMV/CMV9 为空）。
	FrameEntries []MovieFrame
	// MGV 专用（其余容器为 0）
	AudioOffset uint64
	AudioSize   uint32
	VideoOffset uint64
	VideoSize   uint32
	PacketCount uint32 // MGV 帧表最后一个 packet+1
	// CMV9 专用
	BaseOffset uint32 // 静态底图块偏移（44+count*20）
	BaseSize   uint32
}

// MovieEntry 对应 Rust format::cmv::CmvEntry，CMV 与 CMV9 的 20 字节索引项同构。
type MovieEntry struct {
	Sequence    uint32
	StoredSize  uint32
	DecodedSize uint32
	Kind        uint32
	Offset      uint32
}

// 索引项资源类型（Rust cmv.rs KIND_OGG/KIND_JBPX）。
const (
	MovieKindOgg  uint32 = 0
	MovieKindJBPX uint32 = 2
)

// FileOffset 对应 Rust CmvEntry::file_offset：资源段起点 + 项内相对偏移。
func (e MovieEntry) FileOffset(header *MovieInfo) uint64 {
	return uint64(header.ResourceOffset) + uint64(e.Offset)
}

// MovieFrame 对应 Rust format::mgv::FrameEntry：Theora packet 号与关键帧标记。
type MovieFrame struct {
	Packet   uint16
	KeyFrame bool
}

// AudioEntry 对应 Rust CmvIndex::audio：首个 kind==KIND_OGG 的索引项（Ogg 音轨）。
func (m *MovieInfo) AudioEntry() (MovieEntry, bool) {
	for _, e := range m.Entries {
		if e.Kind == MovieKindOgg {
			return e, true
		}
	}
	return MovieEntry{}, false
}

// VideoFrames 对应 Rust CmvIndex::frames：所有 kind==KIND_JBPX 的索引项。
func (m *MovieInfo) VideoFrames() []MovieEntry {
	var out []MovieEntry
	for _, e := range m.Entries {
		if e.Kind == MovieKindJBPX {
			out = append(out, e)
		}
	}
	return out
}

// VideoEntry 复刻 Rust CmvIndex/Cmv9Index 的帧定位过滤：
// entries[frame] 存在、frame < max_sequence、sequence == frame、kind == KIND_JBPX。
func (m *MovieInfo) VideoEntry(frame uint32) (MovieEntry, bool) {
	if uint64(frame) >= uint64(len(m.Entries)) || frame >= m.MaxSequence {
		return MovieEntry{}, false
	}
	e := m.Entries[frame]
	if e.Sequence != frame || e.Kind != MovieKindJBPX {
		return MovieEntry{}, false
	}
	return e, true
}

// CheckCMVFrame 复刻 Rust CmvIndex::decode_frame 在真正解码前的元数据校验（不含像素解码）：
// 通道数由 alpha 决定，bit_count 必须等于 通道数*8，decoded_size 必须等于 w*h*通道数
// （场景 CMV6/CMV8 的索引还把 54 字节 BMP 头计入该字段），压缩帧不得超过 MAX_PAYLOAD。
func (m *MovieInfo) CheckCMVFrame(frame uint32) (MovieEntry, error) {
	entry, ok := m.VideoEntry(frame)
	if !ok {
		return MovieEntry{}, fmt.Errorf("CMV frame index is not a video entry")
	}
	channels := uint64(3)
	if m.Alpha {
		channels = 4
	}
	decodedSize := uint64(m.Width) * uint64(m.Height) * channels
	if uint64(m.BitCount) != channels*8 ||
		(uint64(entry.DecodedSize) != decodedSize && uint64(entry.DecodedSize) != decodedSize+54) {
		return MovieEntry{}, fmt.Errorf("CMV decoded frame size or bit depth unsupported")
	}
	if uint64(entry.StoredSize) > movieMaxPayload {
		return MovieEntry{}, fmt.Errorf("CMV encoded frame exceeds research limit")
	}
	return entry, nil
}

// movieMaxPayload 对应 Rust cmvs_core::MAX_PAYLOAD（lib.rs: 64 MiB）。
const movieMaxPayload = 64 * 1024 * 1024

func movieLe32(b []byte, at int) uint32 {
	return uint32(b[at]) | uint32(b[at+1])<<8 | uint32(b[at+2])<<16 | uint32(b[at+3])<<24
}
func movieLe16(b []byte, at int) uint16 { return uint16(b[at]) | uint16(b[at+1])<<8 }

func movieFPS(rate, rateTime uint32) float64 {
	if rateTime == 0 {
		return 0
	}
	return float64(rate) / float64(rateTime)
}
func movieDuration(frames uint32, fps float64) uint32 {
	if fps <= 0 {
		return 0
	}
	return uint32(float64(frames)*1000.0/fps + 0.5)
}

// ProbeMovie 按魔数分派 CMV3/4/6/8、CMV9、MGV1，仅解析头部/索引边界，不解码帧。
// 校验按 Rust 对应 parse：长度字段须与 data 实际长度一致、索引计数与资源偏移须吻合、
// 索引项不得越界；data 只给头部前缀会因长度不一致报错。
//
// 与 Rust 的差异：CmvIndex::read 默认只接受 CMV3/CMV4/CMV6，CMV8 仅在 read_scene 下接受；
// 这里的通用探测接受 CMV8 并由 MovieInfo.Alpha 标记，调用方按场景语义自行决定是否接受。
func ProbeMovie(data []byte) (*MovieInfo, error) {
	return probeMovieIndex(data, uint64(len(data)))
}

func probeMovieIndex(data []byte, fileBytes uint64) (*MovieInfo, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("movie header truncated")
	}
	switch string(data[:4]) {
	case "CMV3", "CMV4", "CMV6", "CMV8":
		return probeCMV(data, fileBytes)
	case "CMV9":
		return probeCMV9(data, fileBytes)
	case "MGV1":
		return probeMGV(data, fileBytes)
	}
	return nil, fmt.Errorf("unsupported movie signature %q", string(data[:4]))
}

// ReadMovieIndex 只读取媒体头和索引，像素帧与音轨可独立按偏移读取。
func ReadMovieIndex(src io.ReaderAt, fileBytes uint64) (*MovieInfo, error) {
	if fileBytes < 32 {
		return nil, fmt.Errorf("movie header truncated")
	}
	header, err := cpzReadRange(src, 0, min(44, fileBytes))
	if err != nil {
		return nil, err
	}
	var indexEnd uint64
	switch string(header[:4]) {
	case "CMV3", "CMV4", "CMV6", "CMV8", "CMV9":
		if len(header) < 44 {
			return nil, fmt.Errorf("CMV header truncated")
		}
		indexEnd = uint64(movieLe32(header, 4))
	case "MGV1":
		indexEnd = 32 + 4*uint64(movieLe32(header, 16))
	default:
		return nil, fmt.Errorf("unsupported movie signature %q", string(header[:4]))
	}
	if indexEnd < 32 || indexEnd > fileBytes || indexEnd > movieMaxPayload {
		return nil, fmt.Errorf("movie index exceeds file or allocation bounds")
	}
	data, err := cpzReadRange(src, 0, indexEnd)
	if err != nil {
		return nil, err
	}
	return probeMovieIndex(data, fileBytes)
}

const movieCmvEntrySize = 20
const movieEntryLimit = 1 << 20

// probeCMV 对应 Rust CmvIndex::read_signature_io 的 CMV 分支（含索引表逐项越界检查）。
func probeCMV(data []byte, fileBytes uint64) (*MovieInfo, error) {
	if len(data) < 44 {
		return nil, fmt.Errorf("CMV header truncated")
	}
	kind := string(data[:4])
	switch kind {
	case "CMV3", "CMV4", "CMV6", "CMV8":
	default:
		return nil, fmt.Errorf("only the verified CMV3/CMV4/CMV6 signatures are supported")
	}
	alpha := kind == "CMV8"
	jbp1 := kind == "CMV3" || kind == "CMV4"
	w := func(i int) uint32 { return movieLe32(data, 4+4*i) }
	resourceOffset, fileSize, unused := w(0), w(1), w(2)
	maxSeq, rate, rateTime := w(3), w(4), w(5)
	width, height, bitCount, audioFlag := w(6), w(7), w(8), w(9)
	if uint64(fileSize) != fileBytes {
		return nil, fmt.Errorf("CMV size field differs from the file length")
	}
	if rate == 0 || rateTime == 0 {
		return nil, fmt.Errorf("CMV frame rate is zero")
	}
	// Rust 用 checked_add(1).filter(<= ENTRY_LIMIT)：u64 计算天然避免 maxSeq==0xffffffff 回绕。
	count := uint64(maxSeq) + 1
	if count > movieEntryLimit {
		return nil, fmt.Errorf("CMV entry count outside research limit")
	}
	if uint64(resourceOffset) != 44+count*movieCmvEntrySize {
		return nil, fmt.Errorf("CMV resources do not follow the index")
	}
	// Rust 通过 read_exact 读整张索引表；索引越过文件尾即 "CMV index truncated"。
	if 44+count*movieCmvEntrySize > uint64(len(data)) {
		return nil, fmt.Errorf("CMV index truncated")
	}
	entries := make([]MovieEntry, count)
	for i := uint64(0); i < count; i++ {
		at := 44 + int(i)*movieCmvEntrySize
		e := MovieEntry{
			Sequence:    movieLe32(data, at),
			StoredSize:  movieLe32(data, at+4),
			DecodedSize: movieLe32(data, at+8),
			Kind:        movieLe32(data, at+12),
			Offset:      movieLe32(data, at+16),
		}
		if uint64(resourceOffset)+uint64(e.Offset)+uint64(e.StoredSize) > fileBytes {
			return nil, fmt.Errorf("CMV entry outside the file")
		}
		entries[i] = e
	}
	fps := movieFPS(rate, rateTime)
	return &MovieInfo{
		Kind: kind, Width: int(width), Height: int(height), FPS: fps,
		DurationMS: movieDuration(maxSeq, fps), Frames: maxSeq,
		Rate: rate, RateTime: rateTime, MaxSequence: maxSeq,
		ResourceOffset: resourceOffset, BitCount: bitCount, AudioFlag: audioFlag,
		Alpha: alpha, JBP1: jbp1, Unused: unused, Entries: entries,
	}, nil
}

// probeCMV9 对应 Rust Cmv9Index::parse 的头部/索引部分（patch layout 属解码优化，不在本层）。
// Rust 的 word() 越界错误是 "JBP header truncated"，此处保持同一顺序与语义。
func probeCMV9(data []byte, fileBytes uint64) (*MovieInfo, error) {
	if fileBytes > movieMaxPayload || len(data) < 4 || string(data[:4]) != "CMV9" {
		return nil, fmt.Errorf("expected bounded CMV9 scene movie")
	}
	word := func(at int) (uint32, error) {
		if at < 0 || at+4 > len(data) {
			return 0, fmt.Errorf("JBP header truncated")
		}
		return movieLe32(data, at), nil
	}
	fileSize, err := word(8)
	if err != nil {
		return nil, err
	}
	bitCount, err := word(36)
	if err != nil {
		return nil, err
	}
	audio, err := word(40)
	if err != nil {
		return nil, err
	}
	// Rust 只支持不透明、静音分支：大小须等于文件长、bitCount=24、audio=0。
	if uint64(fileSize) != fileBytes || bitCount != 24 || audio != 0 {
		return nil, fmt.Errorf("unsupported CMV9 size, bit depth or audio")
	}
	maxSeq, err := word(16)
	if err != nil {
		return nil, err
	}
	count := uint64(maxSeq) + 1
	if count > movieEntryLimit {
		return nil, fmt.Errorf("CMV9 index count outside research limit")
	}
	baseOffset := 44 + int(count)*movieCmvEntrySize
	resourceOffset, err := word(4)
	if err != nil {
		return nil, err
	}
	baseSize, err := word(baseOffset)
	if err != nil {
		return nil, err
	}
	if baseSize < 8 || uint64(baseOffset)+uint64(baseSize) != uint64(resourceOffset) ||
		uint64(resourceOffset) > uint64(len(data)) {
		return nil, fmt.Errorf("CMV9 static block outside header")
	}
	width, err := word(28)
	if err != nil {
		return nil, err
	}
	height, err := word(32)
	if err != nil {
		return nil, err
	}
	rate, err := word(20)
	if err != nil {
		return nil, err
	}
	rateTime, err := word(24)
	if err != nil {
		return nil, err
	}
	if width == 0 || height == 0 || uint64(width)*uint64(height) > movieMaxPayload/4 ||
		rate == 0 || rateTime == 0 {
		return nil, fmt.Errorf("invalid CMV9 dimensions or rate")
	}
	entries := make([]MovieEntry, count)
	for i := uint64(0); i < count; i++ {
		at := 44 + int(i)*movieCmvEntrySize
		seq, err := word(at)
		if err != nil {
			return nil, err
		}
		stored, err := word(at + 4)
		if err != nil {
			return nil, err
		}
		decoded, err := word(at + 8)
		if err != nil {
			return nil, err
		}
		kind, err := word(at + 12)
		if err != nil {
			return nil, err
		}
		offset, err := word(at + 16)
		if err != nil {
			return nil, err
		}
		entries[i] = MovieEntry{Sequence: seq, StoredSize: stored, DecodedSize: decoded, Kind: kind, Offset: offset}
		if uint64(resourceOffset)+uint64(offset)+uint64(stored) > fileBytes {
			return nil, fmt.Errorf("CMV9 entry outside file")
		}
	}
	fps := movieFPS(rate, rateTime)
	return &MovieInfo{
		Kind: "CMV9", Width: int(width), Height: int(height), FPS: fps,
		DurationMS: movieDuration(maxSeq, fps), Frames: maxSeq,
		Rate: rate, RateTime: rateTime, MaxSequence: maxSeq,
		ResourceOffset: resourceOffset, BitCount: 24, Entries: entries,
		BaseOffset: uint32(baseOffset), BaseSize: baseSize,
	}, nil
}

// probeMGV 对应 Rust MgvIndex::read_io：32 字节头 + count*4 帧表，
// 帧表校验 flags<=1、首项必须 (packet=0,key)、packet 单调且最多 +1、同 packet 必须同 flags。
func probeMGV(data []byte, fileBytes uint64) (*MovieInfo, error) {
	if len(data) < 32 {
		return nil, fmt.Errorf("MGV header truncated")
	}
	w := func(at int) uint32 { return movieLe32(data, at) }
	if string(data[:4]) != "MGV1" || w(4) != 32 {
		return nil, fmt.Errorf("expected MGV1 header version 32")
	}
	width := int(movieLe16(data, 20))
	height := int(movieLe16(data, 22))
	if width == 0 || height == 0 || uint64(width)*uint64(height)*4 > movieMaxPayload {
		return nil, fmt.Errorf("MGV dimensions outside research limit")
	}
	count := w(16)
	rateTime, rate := w(24), w(28)
	if count == 0 || count > movieEntryLimit || rateTime == 0 || rate == 0 {
		return nil, fmt.Errorf("MGV frame count or rate outside supported range")
	}
	audioOffset := uint64(32) + uint64(count)*4
	videoOffset := audioOffset + uint64(w(12))
	if uint64(w(12)) > movieMaxPayload || w(8) == 0 ||
		videoOffset+uint64(w(8)) != fileBytes {
		return nil, fmt.Errorf("MGV stream ranges disagree with file length")
	}
	// 头部范围检查已保证帧表落在文件内；显式边界仍防止直接调用 probeMGV 时越界。
	if audioOffset > uint64(len(data)) {
		return nil, fmt.Errorf("MGV frame table truncated")
	}
	frames := make([]MovieFrame, 0, count)
	for i := uint32(0); i < count; i++ {
		at := 32 + int(i)*4
		flags := movieLe16(data, at)
		packet := movieLe16(data, at+2)
		if flags > 1 {
			return nil, fmt.Errorf("MGV frame map has invalid flags or packet order")
		}
		if len(frames) == 0 {
			if packet != 0 || flags != 1 {
				return nil, fmt.Errorf("MGV frame map has invalid flags or packet order")
			}
		} else {
			last := frames[len(frames)-1]
			lastKey := uint16(0)
			if last.KeyFrame {
				lastKey = 1
			}
			if packet < last.Packet || uint32(packet) > uint32(last.Packet)+1 ||
				(packet == last.Packet && flags != lastKey) {
				return nil, fmt.Errorf("MGV frame map has invalid flags or packet order")
			}
		}
		frames = append(frames, MovieFrame{Packet: packet, KeyFrame: flags != 0})
	}
	// Rust packet_count：最后一个 packet+1（帧表非空）。
	packets := uint32(frames[len(frames)-1].Packet) + 1
	fps := movieFPS(rate, rateTime)
	return &MovieInfo{
		Kind: "MGV1", Width: width, Height: height, FPS: fps,
		DurationMS: movieDuration(count, fps), Frames: count,
		Rate: rate, RateTime: rateTime, MaxSequence: count, FrameEntries: frames,
		AudioOffset: audioOffset, AudioSize: w(12),
		VideoOffset: videoOffset, VideoSize: w(8), PacketCount: packets,
	}, nil
}
