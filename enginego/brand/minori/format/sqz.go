package format

// 只读 SQZ1 容器：Musica 引擎的多帧动画图片。
//
// 格式与解码参考 GARbro 的 ArcFormats/Musica/ArcSQZ.cs（Copyright (C) 2016
// morkt，MIT）。Minori 的变体（yorino 0x418c99、0x418ac3）：+4 是帧数，
// +16 是有符号播放速率。每个索引条目指向一段 zlib 压缩的 BGRA。
// 解析时不 inflate 任何帧，帧按需解码，因此大动画不会以原始像素常驻内存。

import (
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"math/big"
	"math/bits"
)

const (
	// sqzHeaderLen 是帧索引之前的头：magic、BPP、宽、高、对数计数。
	sqzHeaderLen = 0x14
	// sqzEntryLen 是一个帧索引条目：偏移与压缩大小。
	sqzEntryLen      = 8
	sqzBytesPerPixel = 4
	sqzMaxFrames     = 4096
	sqzMaxFrameBytes = 64 * 1024 * 1024
)

// Sqz 是已解析的 SQZ1 动画。
type Sqz struct {
	// Width 是帧宽，总是正数。
	Width uint32
	// Height 是帧高，总是正数。
	Height uint32
	rate   int32
	data   []byte
	frames []sqzFrameRange
	pixels int
}

type sqzFrameRange struct {
	offset uint32
	size   uint32
}

// SqzErrorKind 区分 SQZ 错误类别。
type SqzErrorKind uint8

const (
	SqzMagic SqzErrorKind = iota
	SqzHeader
	SqzFrameCount
	SqzDimensions
	SqzFrameTooLarge
	SqzIndex
	SqzFrameIndexOutOfRange
	SqzFrameData
)

// SqzError 是 SQZ 解析/解码错误。
type SqzError struct {
	Kind   SqzErrorKind
	Index  int
	Count  int
	Reason string
}

func (e *SqzError) Error() string {
	switch e.Kind {
	case SqzMagic:
		return "not a SQZ1 container"
	case SqzHeader:
		return "SQZ1 header is truncated"
	case SqzFrameCount:
		return fmt.Sprintf("SQZ1 frame count is zero or above %d", sqzMaxFrames)
	case SqzDimensions:
		return "SQZ1 frame dimensions are empty or overflow"
	case SqzFrameTooLarge:
		return fmt.Sprintf("SQZ1 frame exceeds %d bytes", sqzMaxFrameBytes)
	case SqzIndex:
		return "SQZ1 frame index is truncated or a frame range is outside the file"
	case SqzFrameIndexOutOfRange:
		return fmt.Sprintf("SQZ1 frame %d is outside 0..%d", e.Index, e.Count)
	default:
		return fmt.Sprintf("SQZ1 frame %d: %s", e.Index, e.Reason)
	}
}

// ParseSqz 解析头部和整个帧索引，在任何一帧被 inflate 之前拒绝不一致的数据。
func ParseSqz(data []byte) (*Sqz, error) {
	if len(data) < sqzHeaderLen {
		return nil, &SqzError{Kind: SqzHeader}
	}
	if string(data[:4]) != "SQZ1" {
		return nil, &SqzError{Kind: SqzMagic}
	}
	width := uint32LE(data[8:])
	height := uint32LE(data[12:])
	count := int(uint32LE(data[4:]))
	rate := int32(uint32LE(data[16:]))
	if count == 0 || count > sqzMaxFrames {
		return nil, &SqzError{Kind: SqzFrameCount}
	}
	if width == 0 || height == 0 {
		return nil, &SqzError{Kind: SqzDimensions}
	}
	area := uint64(width) * uint64(height)
	if area/uint64(width) != uint64(height) || area > math.MaxUint64/sqzBytesPerPixel {
		return nil, &SqzError{Kind: SqzDimensions}
	}
	pixels64 := area * sqzBytesPerPixel
	if pixels64 > math.MaxInt {
		return nil, &SqzError{Kind: SqzDimensions}
	}
	pixels := int(pixels64)
	if pixels > sqzMaxFrameBytes {
		return nil, &SqzError{Kind: SqzFrameTooLarge}
	}
	indexLen := count * sqzEntryLen
	indexEnd := sqzHeaderLen + indexLen
	if indexEnd > len(data) {
		return nil, &SqzError{Kind: SqzIndex}
	}
	frames := make([]sqzFrameRange, 0, count)
	for position := 0; position < count; position++ {
		at := sqzHeaderLen + position*sqzEntryLen
		offset := uint32LE(data[at:])
		size := uint32LE(data[at+4:])
		if uint64(offset)+uint64(size) > uint64(len(data)) {
			return nil, &SqzError{Kind: SqzIndex}
		}
		// 帧必须有压缩体，且从索引之后开始，不能与头或别的索引条目重叠。
		if size == 0 || int(offset) < indexEnd {
			return nil, &SqzError{Kind: SqzIndex}
		}
		frames = append(frames, sqzFrameRange{offset: offset, size: size})
	}
	return &Sqz{Width: width, Height: height, rate: rate, data: data, frames: frames, pixels: pixels}, nil
}

// FrameCount 返回帧数。
func (s *Sqz) FrameCount() int { return len(s.frames) }

// Rate 返回有符号播放速率；负数需要外部帧选择器（0x418ca6）。
func (s *Sqz) Rate() int32 { return s.rate }

// FrameAt 按经过的 VM tick 选择帧，不对每帧时长取整。
//
// 负速率或 ticksPerSecond 为 0 时返回第 0 帧。
func (s *Sqz) FrameAt(ticks, ticksPerSecond uint64) int {
	if s.rate <= 0 || ticksPerSecond == 0 || len(s.frames) == 0 {
		return 0
	}
	rate := uint64(uint32(s.rate))
	hi, lo := bits.Mul64(ticks, rate)
	if hi == 0 {
		return int((lo / ticksPerSecond) % uint64(len(s.frames)))
	}
	// 128 位除以 64 位的商可能超出 64 位，直接对商取模需要完整大整数；
	// 这条路径只在 ticks*rate 溢出 64 位时出现，用 math/big 保持精确。
	value := new(big.Int).SetUint64(hi)
	value.Lsh(value, 64)
	value.Or(value, new(big.Int).SetUint64(lo))
	value.Quo(value, new(big.Int).SetUint64(ticksPerSecond))
	value.Mod(value, new(big.Int).SetUint64(uint64(len(s.frames))))
	return int(value.Uint64())
}

// PositionAt 返回帧内的连续位置（帧号 + 帧内比例）。
func (s *Sqz) PositionAt(ticks, ticksPerSecond uint64) float64 {
	if ticksPerSecond == 0 || s.rate <= 0 {
		return 0
	}
	rate := uint64(uint32(s.rate))
	hi, lo := bits.Mul64(ticks, rate)
	rem := mod128(hi, lo, ticksPerSecond)
	return float64(s.FrameAt(ticks, ticksPerSecond)) + float64(rem)/float64(ticksPerSecond)
}

// mod128 返回 (hi<<64|lo) % d，d 非零。
func mod128(hi, lo, d uint64) uint64 {
	if d == 0 {
		panic("format: 除以零")
	}
	reduced := hi % d
	_, rem := bits.Div64(reduced, lo, d)
	return rem
}

// DecodeFrame 解压一帧并把 BGRA 换成 RGBA。
func (s *Sqz) DecodeFrame(index int) ([]byte, error) {
	if index < 0 || index >= len(s.frames) {
		return nil, &SqzError{Kind: SqzFrameIndexOutOfRange, Index: index, Count: len(s.frames)}
	}
	frame := s.frames[index]
	start := uint64(frame.offset)
	end := start + uint64(frame.size)
	if end > uint64(len(s.data)) {
		return nil, &SqzError{Kind: SqzIndex}
	}
	compressed := s.data[start:end]
	zr, err := zlib.NewReader(newByteReader(compressed))
	if err != nil {
		return nil, &SqzError{Kind: SqzFrameData, Index: index, Reason: fmt.Sprintf("zlib inflate failed: %v", err)}
	}
	// 多读一个字节就足以证明流比声明的大。
	limited := io.LimitReader(zr, int64(s.pixels)+1)
	pixels, err := io.ReadAll(limited)
	if err != nil {
		return nil, &SqzError{Kind: SqzFrameData, Index: index, Reason: fmt.Sprintf("zlib inflate failed: %v", err)}
	}
	if len(pixels) != s.pixels {
		return nil, &SqzError{Kind: SqzFrameData, Index: index,
			Reason: fmt.Sprintf("inflated %d bytes, expected %d", len(pixels), s.pixels)}
	}
	for px := 0; px+sqzBytesPerPixel <= len(pixels); px += sqzBytesPerPixel {
		pixels[px], pixels[px+2] = pixels[px+2], pixels[px]
	}
	return pixels, nil
}

// byteReader 是 io.ByteReader 包装，让 zlib 不额外缓冲输入。
type byteReader struct {
	data []byte
	at   int
}

func newByteReader(data []byte) *byteReader { return &byteReader{data: data} }

func (r *byteReader) Read(p []byte) (int, error) {
	if r.at >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.at:])
	r.at += n
	return n, nil
}

func (r *byteReader) ReadByte() (byte, error) {
	if r.at >= len(r.data) {
		return 0, io.EOF
	}
	b := r.data[r.at]
	r.at++
	return b, nil
}
