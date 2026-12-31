package format

// NWA 音频容器（crates/siglus_assets/src/nwa.rs）。
//
// NWA 是 RealLive/Siglus 系作品的语音压缩格式（ADPCM 的变体）。本文件只做
// **容器解析与抽样解码**：最终播放由 Flutter 的音频后端负责，Go 侧把 PCM
// 交给宿主（或导出 WAV）。这决定了这里的 API 要能"按帧区间取一小段"而不是
// 一次解完整首——一条语音只有几百毫秒，整曲 BGM 却可能几分钟，按需解码是
// 手机内存预算下的唯一合理选择。
//
// 头布局（44 字节，全部小端）：
//
//	0  u16 channels
//	2  u16 bits_per_sample
//	4  u32 samples_per_sec
//	8  i32 pack_mod        （-1 = 未压缩）
//	12 i32 zero_mod        （0/1，控制静音段编码）
//	16 u32 unit_cnt
//	20 u32 original_size
//	24 u32 pack_size
//	28 u32 sample_cnt      （交错样本总数 = 帧数 × 声道）
//	32 u32 unit_sample_cnt （每个 unit 的交错样本数）
//	36 u32 last_sample_cnt
//	40 u32 last_sample_pack_size
//
// 未压缩时数据紧跟头；压缩时头后是 unit_cnt 个 u32 的 unit 偏移表
// （相对文件/流起点）。

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	ErrNWAHeader      = errors.New("nwa: header too short")
	ErrNWAChannels    = errors.New("nwa: unsupported channels")
	ErrNWABits        = errors.New("nwa: unsupported bits per sample")
	ErrNWAUnitRange   = errors.New("nwa: unit out of range")
	ErrNWAPackMod     = errors.New("nwa: invalid pack_mod")
	ErrNWADstTooSmall = errors.New("nwa: dst buffer too small")
)

// NWAHeader 是 44 字节头。
type NWAHeader struct {
	Channels           uint16
	BitsPerSample      uint16
	SamplesPerSec      uint32
	PackMod            int32
	ZeroMod            int32
	UnitCnt            uint32
	OriginalSize       uint32
	PackSize           uint32
	SampleCnt          uint32
	UnitSampleCnt      uint32
	LastSampleCnt      uint32
	LastSamplePackSize uint32
}

// IsUncompressed 标识未压缩流（包内直接是原始 PCM）。
func (h *NWAHeader) IsUncompressed() bool { return h.PackMod == -1 }

// FrameCount 是帧数（每帧含所有声道的样本）。
func (h *NWAHeader) FrameCount() uint32 {
	if h.Channels == 0 {
		return 0
	}
	return h.SampleCnt / uint32(h.Channels)
}

// NWAReader 从任意 io.ReaderAt 读取（文件/内存切片/封包内嵌区间都行）。
//
// 为什么用 ReaderAt 而不是 io.ReadSeeker：NWA 常出现在 OVK/OWP 这类
// 容器里（内嵌在别的文件中间），ReaderAt + baseOffset 能直接表达"从某处
// 开始的子流"，不需要先把整首语音拷出来。
type NWAReader struct {
	r        io.ReaderAt
	base     int64
	header   NWAHeader
	units    []uint32
	sampleSz uint32

	pos uint32 // 交错样本位置

	// 解码缓存：同一个 unit 会被连续读取多次（一帧最多几百样本），
	// 缓存一张 unit 就够。
	cacheUnitNo   int32
	cacheUnitSmps uint32
	cache         []byte
	packedWindow   []byte
	packedOffset   int64
	packedLength   int
	largeUnit      []byte
}

// NWAOpen 读取头与 unit 偏移表。
func NWAOpen(r io.ReaderAt, base int64) (*NWAReader, error) {
	raw := make([]byte, 44)
	if _, err := r.ReadAt(raw, base); err != nil {
		return nil, fmt.Errorf("nwa: read header: %w", ErrNWAHeader)
	}
	h := NWAHeader{
		Channels:           binary.LittleEndian.Uint16(raw[0:2]),
		BitsPerSample:      binary.LittleEndian.Uint16(raw[2:4]),
		SamplesPerSec:      binary.LittleEndian.Uint32(raw[4:8]),
		PackMod:            int32(binary.LittleEndian.Uint32(raw[8:12])),
		ZeroMod:            int32(binary.LittleEndian.Uint32(raw[12:16])),
		UnitCnt:            binary.LittleEndian.Uint32(raw[16:20]),
		OriginalSize:       binary.LittleEndian.Uint32(raw[20:24]),
		PackSize:           binary.LittleEndian.Uint32(raw[24:28]),
		SampleCnt:          binary.LittleEndian.Uint32(raw[28:32]),
		UnitSampleCnt:      binary.LittleEndian.Uint32(raw[32:36]),
		LastSampleCnt:      binary.LittleEndian.Uint32(raw[36:40]),
		LastSamplePackSize: binary.LittleEndian.Uint32(raw[40:44]),
	}
	// cacheUnitNo 必须以 -1 开头：默认零值 0 会和第 0 个 unit 撞键，
	// 使首个 unit 被误判“已缓存”而返回空解码（所有压缩 NWA 在此处短读）。
	n := &NWAReader{r: r, base: base, header: h, sampleSz: uint32(h.BitsPerSample) / 8, cacheUnitNo: -1}
	if h.PackMod != -1 {
		// unit_cnt 来自文件：限制在合理范围，防止损坏头触发一次巨大分配。
		if h.UnitCnt > 1<<20 {
			return nil, ErrNWAUnitRange
		}
		table := make([]byte, int(h.UnitCnt)*4)
		if _, err := r.ReadAt(table, base+44); err != nil {
			return nil, ErrNWAHeader
		}
		n.units = make([]uint32, h.UnitCnt)
		for i := range n.units {
			n.units[i] = binary.LittleEndian.Uint32(table[i*4 : i*4+4])
		}
	}
	return n, nil
}

func (n *NWAReader) Header() NWAHeader { return n.header }

// SetPosition 按帧定位。乘法溢出时饱和到 MaxUint32（Rust saturating_mul），
// 不回绕——回绕会把"定位到结尾之后"变成"定位到开头"继续放错声音。
func (n *NWAReader) SetPosition(frame uint32) {
	ch := uint32(n.header.Channels)
	if ch != 0 && frame > (^uint32(0))/ch {
		n.pos = ^uint32(0)
		return
	}
	n.pos = frame * ch
}

// Position 返回当前帧位置。
func (n *NWAReader) Position() uint32 {
	if n.header.Channels == 0 {
		return 0
	}
	return n.pos / uint32(n.header.Channels)
}

// ReadSamplesInto 把 frameCnt 帧解码到 dst（交错 PCM 字节），返回实际写入
// 字节数。dst 由调用方复用（音频线程的固定缓冲），不为每帧分配。
//
// 返回长度不一定是 frameCnt 的整数倍：流尾可能只剩几十帧，调用方按
// 返回字节数推进即可。
func (n *NWAReader) ReadSamplesInto(frameCnt uint32, dst []byte) (int, error) {
	h := &n.header
	if h.Channels != 1 && h.Channels != 2 {
		return 0, fmt.Errorf("%w: %d", ErrNWAChannels, h.Channels)
	}
	if h.BitsPerSample != 8 && h.BitsPerSample != 16 {
		return 0, fmt.Errorf("%w: %d", ErrNWABits, h.BitsPerSample)
	}
	need := int(frameCnt) * int(h.Channels) * int(n.sampleSz)
	if need > len(dst) {
		return 0, ErrNWADstTooSmall
	}
	dp := 0
	for need > 0 {
		if n.pos >= h.SampleCnt {
			break
		}
		var copied int
		if h.PackMod == -1 {
			c, rerr := n.readRaw(need, dst[dp:])
			copied = c
			dp += copied
			need -= copied
			n.pos += uint32(copied) / n.sampleSz
			if rerr != nil {
				// 部分读到的数据已计入 dp；错误向上抛，不静默截断假装读完。
				return dp, rerr
			}
			if copied == 0 {
				break
			}
			continue
		} else {
			if h.UnitSampleCnt == 0 {
				break
			}
			unitNo := n.pos / h.UnitSampleCnt
			if err := n.readUnit(unitNo); err != nil {
				return dp, err
			}
			ofs := int(n.pos%h.UnitSampleCnt) * int(n.sampleSz)
			cb := int(n.cacheUnitSmps)*int(n.sampleSz) - ofs
			if cb > need {
				cb = need
			}
			if cb <= 0 {
				break
			}
			copy(dst[dp:dp+cb], n.cache[ofs:ofs+cb])
			copied = cb
		}
		if copied == 0 {
			break
		}
		dp += copied
		need -= copied
		n.pos += uint32(copied) / n.sampleSz
	}
	return dp, nil
}

// readRaw 处理未压缩流：数据从头之后直接线性排布。
// ReadAt 的错误原样上抛（got>0 时数据仍有效，调用方按 got 计入后看 err）：
// 源在样本中途截断时静默当"读完了"会让上层以为文件完整。
func (n *NWAReader) readRaw(need int, out []byte) (int, error) {
	dataOfs := int64(n.pos) * int64(n.sampleSz)
	fileOfs := n.base + 44 + dataOfs // sizeof(NWA_HEADER_STRUCT)
	maxLen := int64(n.header.SampleCnt) * int64(n.sampleSz)
	remain := maxLen - dataOfs
	if remain <= 0 {
		return 0, nil
	}
	toRead := int64(need)
	if toRead > remain {
		toRead = remain
	}
	if toRead > int64(len(out)) {
		toRead = int64(len(out))
	}
	got, err := n.r.ReadAt(out[:toRead], fileOfs)
	if got < 0 {
		got = 0
	}
	if int64(got) > toRead {
		got = int(toRead)
	}
	if int64(got) == toRead {
		return got, nil // 请求已满足：个别 ReaderAt 在恰好读到末尾时仍报 EOF，不算截断
	}
	return got, err
}

// readUnit 解码第 unitNo 个压缩单元到缓存。
func (n *NWAReader) readUnit(unitNo uint32) error {
	if n.cacheUnitNo == int32(unitNo) {
		return nil
	}
	h := &n.header
	if unitNo >= h.UnitCnt {
		return ErrNWAUnitRange
	}
	if h.PackMod == -1 {
		return ErrNWAPackMod
	}
	if h.BitsPerSample != 16 {
		return fmt.Errorf("%w: compressed NWA requires 16-bit", ErrNWABits)
	}
	srcOfs := n.base + int64(n.units[unitNo])
	initBytes := int(h.Channels) * 2
	// 单元长度：末单元用 last_sample_*，其余用相邻偏移差。
	var unitSmpCnt uint32
	var srcSize int
	if unitNo == h.UnitCnt-1 {
		unitSmpCnt = h.LastSampleCnt
		srcSize = int(h.LastSamplePackSize)
	} else {
		unitSmpCnt = h.UnitSampleCnt
		a := int64(n.units[unitNo])
		b := int64(n.units[unitNo+1])
		if b < a {
			b = a
		}
		srcSize = int(b - a)
	}
	if srcSize < initBytes || srcSize > 8<<20 || unitSmpCnt > 1<<20 {
		return ErrNWAUnitRange
	}
	block, err := n.packedUnit(srcOfs, srcSize)
	if err != nil {
		return fmt.Errorf("nwa: read unit %d: %w", unitNo, err)
	}
	initL := int32(int16(binary.LittleEndian.Uint16(block)))
	var initR int32
	if h.Channels == 2 {
		initR = int32(int16(binary.LittleEndian.Uint16(block[2:])))
	}
	packed := block[initBytes:]
	// 缓存按"交错 i16"计长：unitSmpCnt 个单位 × 2 字节。
	outLen := int(unitSmpCnt) * 2
	if cap(n.cache) < outLen {
		n.cache = make([]byte, outLen)
	}
	out := n.cache[:outLen]
	if err := nwaUnpackUnit(packed, h.PackMod, h.ZeroMod != 0, h.Channels, initL, initR, unitSmpCnt, out); err != nil {
		return err
	}
	n.cacheUnitNo = int32(unitNo)
	n.cacheUnitSmps = unitSmpCnt
	return nil
}

// packedUnit reads ahead across adjacent units. KMMC BGM can contain over
// 40,000 units of a few hundred bytes each. A bounded window avoids a seek or
// file read for each predictor and compressed payload.
func (n *NWAReader) packedUnit(offset int64, size int) ([]byte, error) {
	const windowSize = 64 << 10
	if size > windowSize {
		if cap(n.largeUnit) < size {
			n.largeUnit = make([]byte, size)
		}
		buf := n.largeUnit[:size]
		if _, err := n.r.ReadAt(buf, offset); err != nil {
			return nil, err
		}
		return buf, nil
	}
	rel := offset - n.packedOffset
	if rel < 0 || rel+int64(size) > int64(n.packedLength) {
		if n.packedWindow == nil {
			n.packedWindow = make([]byte, windowSize)
		}
		n.packedOffset = offset
		got, err := n.r.ReadAt(n.packedWindow, offset)
		n.packedLength = got
		if got < size {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		}
		rel = 0
	}
	return n.packedWindow[rel : rel+int64(size)], nil
}

// nwaBitReader 是小端位读取器（与 Rust 版一致：先取 16 位窗口再右移）。
//
// 位流按 **小端 16 位窗口** 读：`(u16(b0,b1) >> bitPos) & mask`。这决定了
// 相邻两次读取会重叠 8 位，不能简单改成"32 位缓存"而要保持同一取位方式，
// 否则解出来的波形完全不同。
type nwaBitReader struct {
	buf     []byte
	bytePos int
	bitPos  uint8
}

func (b *nwaBitReader) readBits(n uint8) uint32 {
	var b0, b1 byte
	if b.bytePos < len(b.buf) {
		b0 = b.buf[b.bytePos]
	}
	if b.bytePos+1 < len(b.buf) {
		b1 = b.buf[b.bytePos+1]
	}
	w := uint32(b0) | uint32(b1)<<8
	v := (w >> b.bitPos) & ((1 << n) - 1)
	b.bitPos += n
	if b.bitPos >= 8 {
		b.bytePos += int(b.bitPos / 8)
		b.bitPos &= 7
	}
	return v
}

func nwaGetZeroCount(br *nwaBitReader) uint32 {
	z := br.readBits(1)
	if z == 1 {
		z = br.readBits(2)
		if z == 3 {
			z = br.readBits(8)
		}
	}
	return z
}

// nwaDelta 是 data_n 对应的 (位宽, 符号位, 移位量)。
//
// 逐项照抄原实现：注意 mod_n=8/data=6 的移位是 7（不是 8），data=7 是 9。
// 这类"看起来像笔误"的常数正是原编码器的真实行为，改"对齐"会让整段语音
// 出现周期性爆音。
type nwaDelta struct {
	bits  uint8
	sign  uint32
	shift uint8
}

var nwaDeltaTable = [6][8]nwaDelta{
	// mod_n = 3
	{{3, 0x04, 5}, {3, 0x04, 6}, {3, 0x04, 7}, {3, 0x04, 8}, {3, 0x04, 9}, {3, 0x04, 10}, {6, 0x20, 11}, {}},
	// mod_n = 4
	{{4, 0x08, 4}, {4, 0x08, 5}, {4, 0x08, 6}, {4, 0x08, 7}, {4, 0x08, 8}, {4, 0x08, 9}, {7, 0x40, 10}, {}},
	// mod_n = 5
	{{5, 0x10, 3}, {5, 0x10, 4}, {5, 0x10, 5}, {5, 0x10, 6}, {5, 0x10, 7}, {5, 0x10, 8}, {8, 0x80, 9}, {}},
	// mod_n = 6
	{{6, 0x20, 2}, {6, 0x20, 3}, {6, 0x20, 4}, {6, 0x20, 5}, {6, 0x20, 6}, {6, 0x20, 7}, {8, 0x80, 9}, {}},
	// mod_n = 7
	{{7, 0x40, 2}, {7, 0x40, 3}, {7, 0x40, 4}, {7, 0x40, 5}, {7, 0x40, 6}, {7, 0x40, 7}, {8, 0x80, 9}, {}},
	// mod_n = 8
	{{8, 0x80, 2}, {8, 0x80, 3}, {8, 0x80, 4}, {8, 0x80, 5}, {8, 0x80, 6}, {8, 0x80, 7}, {8, 0x80, 9}, {}},
}

func nwaApplyDelta(br *nwaBitReader, modN, dataN uint8, now *int32) {
	if modN < 3 || modN > 8 || dataN < 1 || dataN > 7 {
		return
	}
	d := nwaDeltaTable[modN-3][dataN-1]
	code := br.readBits(d.bits)
	if code&d.sign != 0 {
		code &^= d.sign
		*now -= int32(code) << d.shift
	} else {
		*now += int32(code) << d.shift
	}
}

func nwaUnpackUnit(src []byte, packMod int32, zeroMod bool, channels uint16, initL, initR int32, srcSmpCnt uint32, dst []byte) error {
	if len(dst) < int(srcSmpCnt)*2 {
		return ErrNWADstTooSmall
	}
	// pack_mod 重映射：0↔2 互换、1 保持，其它原值。
	var modN uint8
	switch packMod {
	case 0:
		modN = 5
	case 1:
		modN = 4
	case 2:
		modN = 3
	case 3:
		modN = 6
	case 4:
		modN = 7
	case 5:
		modN = 8
	default:
		return fmt.Errorf("%w: %d", ErrNWAPackMod, packMod)
	}
	br := nwaBitReader{buf: src}
	nowL, nowR := initL, initR
	var zeroCnt uint32
	mono := channels <= 1
	for i := uint32(0); i < srcSmpCnt; i++ {
		now := &nowL
		if !mono && i&1 != 0 {
			now = &nowR
		}
		if zeroCnt != 0 {
			zeroCnt--
		} else {
			switch code := br.readBits(3); code {
			case 0:
				if zeroMod {
					zeroCnt = nwaGetZeroCount(&br)
				}
			case 7:
				if br.readBits(1) == 0 {
					nwaApplyDelta(&br, modN, 7, now)
				} else {
					*now = 0
				}
			default:
				nwaApplyDelta(&br, modN, uint8(code), now)
			}
		}
		o := int(i) * 2
		v := int16(*now)
		binary.LittleEndian.PutUint16(dst[o:o+2], uint16(v))
	}
	return nil
}

// NWAWAV returns a complete RIFF PCM file for tools and in-memory callers.
func (n *NWAReader) NWAWAV() ([]byte, error) {
	var wav bytes.Buffer
	if err := n.WriteWAV(&wav); err != nil {
		return nil, err
	}
	return wav.Bytes(), nil
}

// nwaWAVHeader 组装 44 字节 RIFF 头；dataBytes 是最终写入的 PCM 字节数。
func nwaWAVHeader(h NWAHeader, blockAlign uint16, dataBytes uint64) []byte {
	wav := make([]byte, 0, 44)
	wav = append(wav, 'R', 'I', 'F', 'F')
	wav = appendU32(wav, 36+uint32(dataBytes))
	wav = append(wav, 'W', 'A', 'V', 'E', 'f', 'm', 't', ' ')
	wav = appendU32(wav, 16)
	wav = appendU16(wav, 1)
	wav = appendU16(wav, h.Channels)
	wav = appendU32(wav, h.SamplesPerSec)
	wav = appendU32(wav, h.SamplesPerSec*uint32(blockAlign))
	wav = appendU16(wav, blockAlign)
	wav = appendU16(wav, h.BitsPerSample)
	wav = append(wav, 'd', 'a', 't', 'a')
	wav = appendU32(wav, uint32(dataBytes))
	return wav
}

// WriteWAV streams decoded PCM to the platform player's cache file. Reuse
// one buffer instead of materializing both a complete PCM and WAV copy.
//
// 源中途截断时仍输出合法 WAV：RIFF/data 尺寸按实际写出的样本数回填——
// dst 可 Seek 时写占位头后回填（单遍），否则先数一遍可读帧数再写头（两遍）。
func (n *NWAReader) WriteWAV(dst io.Writer) error {
	h := n.header
	blockAlign := uint16(uint32(h.Channels) * (uint32(h.BitsPerSample) / 8))
	if blockAlign == 0 {
		return fmt.Errorf("nwa: RIFF size out of bounds")
	}
	frames := h.FrameCount()
	const chunkFrames = 8192
	pcmSize := int(min(chunkFrames, frames)) * int(blockAlign)
	pcm := make([]byte, pcmSize)

	// streamPCM 从头解码并把样本写入 write，返回实际样本字节数（向下截到整帧）。
	// 源错误/EOF 只终止流，不作为本函数错误——调用方据实际字节数定尺寸。
	streamPCM := func(write func([]byte) error) uint64 {
		n.SetPosition(0)
		var total uint64
		remainFrames := frames
		buf := pcm
		for remainFrames > 0 {
			chunk := min(chunkFrames, remainFrames)
			buf = buf[:int(chunk)*int(blockAlign)]
			got, err := n.ReadSamplesInto(chunk, buf)
			// 只写整帧部分：截断读可能在样本中途停下，非整帧字节进 WAV 是噪声。
			got -= got % int(blockAlign)
			if got > 0 {
				if werr := write(buf[:got]); werr != nil {
					return total // 写失败在外层无法感知计数差异，靠后续 Seek/校验兜底
				}
				total += uint64(got)
			}
			remainFrames -= chunk
			if err != nil || got < int(chunk)*int(blockAlign) {
				break
			}
		}
		return total
	}

	if ws, ok := dst.(io.WriteSeeker); ok {
		// 单遍：占位头 → 流 → 回到写入起点覆写真实尺寸（起点未必是 0）。
		startPos, serr := ws.Seek(0, io.SeekCurrent)
		if serr != nil {
			return serr
		}
		if _, err := ws.Write(nwaWAVHeader(h, blockAlign, 0)); err != nil {
			return err
		}
		var writeErr error
		total := streamPCM(func(b []byte) error {
			_, werr := ws.Write(b)
			if werr != nil && writeErr == nil {
				writeErr = werr
			}
			return werr
		})
		if writeErr != nil {
			return writeErr
		}
		if total > uint64(^uint32(0))-36 {
			return fmt.Errorf("nwa: RIFF size out of bounds")
		}
		if _, err := ws.Seek(startPos, io.SeekStart); err != nil {
			return err
		}
		if _, err := ws.Write(nwaWAVHeader(h, blockAlign, total)); err != nil {
			return err
		}
		_, err := ws.Seek(0, io.SeekEnd)
		return err
	}

	// 两遍：第一遍只数可读样本字节，第二遍正式写（解码是确定性的，两遍结果一致）。
	actual := streamPCM(func([]byte) error { return nil })
	if actual > uint64(^uint32(0))-36 {
		return fmt.Errorf("nwa: RIFF size out of bounds")
	}
	if _, err := dst.Write(nwaWAVHeader(h, blockAlign, actual)); err != nil {
		return err
	}
	var writeErr error
	streamed := streamPCM(func(b []byte) error {
		written, werr := dst.Write(b)
		if werr == nil && written != len(b) {
			werr = io.ErrShortWrite
		}
		if werr != nil && writeErr == nil {
			writeErr = werr
		}
		return werr
	})
	_ = streamed // 与 actual 不一致只可能来自非确定性 Reader，头尺寸以 actual 为准可接受
	return writeErr
}

func appendU16(b []byte, v uint16) []byte {
	var t [2]byte
	binary.LittleEndian.PutUint16(t[:], v)
	return append(b, t[:]...)
}

func appendU32(b []byte, v uint32) []byte {
	var t [4]byte
	binary.LittleEndian.PutUint32(t[:], v)
	return append(b, t[:]...)
}
