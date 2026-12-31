package format

// RealLive 音频解码：RIFF WAVE、NWA 与 KOEPAC。
//
// 移植自 siglus_rs 的 crates/reallive/src/sound.rs（decode_wav、decode_nwa、
// decode_koepac、Pcm::trim）与 crates/siglus_assets/src/nwa.rs（NWA 容器）。
// 所有解码结果都是 16 位有符号小端交错样本（Pcm.Samples），与 types.go 的
// 约定一致；播放/封装 WAV 由宿主负责（Pcm.WAV）。

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	errAudioTruncated = errors.New("reallive: truncated audio data")
	errNWAHeader      = errors.New("nwa: header too short")
	errNWAUnit        = errors.New("nwa: unit out of range")
	errNWAPackMod     = errors.New("nwa: invalid pack_mod")
	errNWADstTooSmall = errors.New("nwa: dst buffer too small")
)

// Trim keeps frames from..to (Rust Pcm::trim). Frame indices are clamped to
// the current length, and from is clamped to to.
func (p *Pcm) Trim(from, to int) {
	ch := int(p.Channels)
	if ch < 1 {
		ch = 1
	}
	if frames := p.Frames(); to > frames {
		to = frames
	}
	if from > to {
		from = to
	}
	if from < 0 {
		from = 0
	}
	p.Samples = p.Samples[from*ch*2 : to*ch*2]
}

// ---- little-endian helpers -------------------------------------------------

func audioU16(b []byte, at int) (uint16, error) {
	if at < 0 || at+2 > len(b) {
		return 0, errAudioTruncated
	}
	return binary.LittleEndian.Uint16(b[at:]), nil
}

func audioU32(b []byte, at int) (uint32, error) {
	if at < 0 || at+4 > len(b) {
		return 0, errAudioTruncated
	}
	return binary.LittleEndian.Uint32(b[at:]), nil
}

func audioAppendS16(out []byte, v int16) []byte {
	return append(out, byte(v), byte(uint16(v)>>8))
}

// DecodeWAV parses a RIFF WAVE file with 8- or 16-bit PCM data.
func DecodeWAV(data []byte) (Pcm, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return Pcm{}, errors.New("reallive: not a RIFF WAVE file")
	}
	at := 12
	var channels uint16
	var rate uint32
	var bits uint16
	haveFmt := false
	for at+8 <= len(data) {
		id := data[at : at+4]
		size := int(binary.LittleEndian.Uint32(data[at+4:]))
		body := at + 8
		end := body + size
		if end > len(data) || end < body {
			end = len(data)
		}
		switch string(id) {
		case "fmt ":
			var err error
			if channels, err = audioU16(data, body+2); err != nil {
				return Pcm{}, err
			}
			if rate, err = audioU32(data, body+4); err != nil {
				return Pcm{}, err
			}
			if bits, err = audioU16(data, body+14); err != nil {
				return Pcm{}, err
			}
			haveFmt = true
		case "data":
			if !haveFmt {
				return Pcm{}, errors.New("reallive: WAVE data before fmt")
			}
			chunk := data[body:end]
			var samples []byte
			switch bits {
			case 8:
				// Unsigned 8-bit -> signed 16-bit, exactly like the Rust decoder.
				samples = make([]byte, 0, len(chunk)*2)
				for _, b := range chunk {
					samples = audioAppendS16(samples, int16(b-128)<<8)
				}
			case 16:
				// chunks_exact(2): drop an odd trailing byte.
				samples = make([]byte, len(chunk)&^1)
				copy(samples, chunk)
			default:
				return Pcm{}, fmt.Errorf("reallive: %d-bit WAVE files are not supported", bits)
			}
			return Pcm{Rate: rate, Channels: channels, Samples: samples}, nil
		}
		// Chunks are word aligned.
		at = body + size + (size & 1)
	}
	return Pcm{}, errors.New("reallive: WAVE file has no data chunk")
}

// ---- NWA -------------------------------------------------------------------

// NWAHeader is the 44-byte NWA header (all little-endian):
//
//	0  u16 channels          2  u16 bits_per_sample
//	4  u32 samples_per_sec   8  i32 pack_mod        (-1 = uncompressed)
//	12 i32 zero_mod          16 u32 unit_cnt
//	20 u32 original_size     24 u32 pack_size
//	28 u32 sample_cnt        32 u32 unit_sample_cnt
//	36 u32 last_sample_cnt   40 u32 last_sample_pack_size
type nwaHeader struct {
	channels           uint16
	bitsPerSample      uint16
	samplesPerSec      uint32
	packMod            int32
	zeroMod            int32
	unitCnt            uint32
	originalSize       uint32
	packSize           uint32
	sampleCnt          uint32
	unitSampleCnt      uint32
	lastSampleCnt      uint32
	lastSamplePackSize uint32
}

// frameCount is the number of frames (each frame holds every channel).
func (h *nwaHeader) frameCount() uint32 {
	if h.channels == 0 {
		return 0
	}
	return h.sampleCnt / uint32(h.channels)
}

// nwaReader decodes an NWA stream held in memory. One "sample" here is one
// interleaved value; a frame is one sample per channel.
type nwaReader struct {
	data        []byte
	header      nwaHeader
	unitOffsets []uint32
	sampleSize  uint32
	pos         uint32 // interleaved sample position

	// One unit cache is enough: consecutive reads hit the same unit.
	cacheUnitNo      int32
	cacheUnitSamples uint32
	cache            []byte
}

func newNWAReader(data []byte) (*nwaReader, error) {
	if len(data) < 44 {
		return nil, errNWAHeader
	}
	h := nwaHeader{
		channels:           binary.LittleEndian.Uint16(data[0:]),
		bitsPerSample:      binary.LittleEndian.Uint16(data[2:]),
		samplesPerSec:      binary.LittleEndian.Uint32(data[4:]),
		packMod:            int32(binary.LittleEndian.Uint32(data[8:])),
		zeroMod:            int32(binary.LittleEndian.Uint32(data[12:])),
		unitCnt:            binary.LittleEndian.Uint32(data[16:]),
		originalSize:       binary.LittleEndian.Uint32(data[20:]),
		packSize:           binary.LittleEndian.Uint32(data[24:]),
		sampleCnt:          binary.LittleEndian.Uint32(data[28:]),
		unitSampleCnt:      binary.LittleEndian.Uint32(data[32:]),
		lastSampleCnt:      binary.LittleEndian.Uint32(data[36:]),
		lastSamplePackSize: binary.LittleEndian.Uint32(data[40:]),
	}
	r := &nwaReader{
		data:        data,
		header:      h,
		sampleSize:  uint32(h.bitsPerSample) / 8,
		cacheUnitNo: -1, // 0 would collide with unit 0 and return an empty cache
	}
	if h.packMod != -1 {
		// unit_cnt comes from the file: bound it by the actual data length
		// before allocating the offset table.
		if uint64(h.unitCnt)*4 > uint64(len(data)-44) {
			return nil, errNWAHeader
		}
		r.unitOffsets = make([]uint32, h.unitCnt)
		for i := range r.unitOffsets {
			r.unitOffsets[i] = binary.LittleEndian.Uint32(data[44+i*4:])
		}
	}
	return r, nil
}

// readSamples decodes frameCnt frames into interleaved PCM bytes.
func (r *nwaReader) readSamples(frameCnt uint32) ([]byte, error) {
	h := &r.header
	if h.channels != 1 && h.channels != 2 {
		return nil, fmt.Errorf("nwa: unsupported channels: %d", h.channels)
	}
	if h.bitsPerSample != 8 && h.bitsPerSample != 16 {
		return nil, fmt.Errorf("nwa: unsupported bits_per_sample: %d", h.bitsPerSample)
	}
	needBytes := uint64(frameCnt) * uint64(h.channels) * uint64(r.sampleSize)
	out := make([]byte, int(needBytes))
	dp := 0
	need := int64(needBytes)
	for need > 0 {
		if r.pos >= h.sampleCnt {
			break
		}
		var copied int
		if h.packMod == -1 {
			// Uncompressed: samples start right after the header.
			n, err := r.readRaw(need, out[dp:])
			if err != nil {
				return nil, err
			}
			copied = n
		} else {
			if h.unitSampleCnt == 0 {
				// The Rust decoder divides here; a corrupt header must not panic.
				break
			}
			unitNo := r.pos / h.unitSampleCnt
			if err := r.readUnit(unitNo); err != nil {
				return nil, err
			}
			ofs := int(r.pos%h.unitSampleCnt) * int(r.sampleSize)
			cb := int(r.cacheUnitSamples)*int(r.sampleSize) - ofs
			if cb < 0 {
				cb = 0
			}
			if int64(cb) > need {
				cb = int(need)
			}
			if cb == 0 {
				break
			}
			copy(out[dp:dp+cb], r.cache[ofs:ofs+cb])
			copied = cb
		}
		if copied == 0 {
			break
		}
		dp += copied
		need -= int64(copied)
		r.pos += uint32(copied) / r.sampleSize
	}
	return out[:dp], nil
}

// readRaw copies uncompressed samples, clamped at the end of the stream.
func (r *nwaReader) readRaw(need int64, out []byte) (int, error) {
	h := &r.header
	dataOfs := int64(r.pos) * int64(r.sampleSize)
	fileOfs := 44 + dataOfs // sizeof(NWA_HEADER_STRUCT)
	maxLen := int64(h.sampleCnt) * int64(r.sampleSize)
	remain := maxLen - dataOfs
	if remain <= 0 {
		return 0, nil
	}
	toRead := need
	if toRead > remain {
		toRead = remain
	}
	if toRead > int64(len(out)) {
		toRead = int64(len(out))
	}
	if fileOfs+toRead > int64(len(r.data)) {
		return 0, errAudioTruncated
	}
	copy(out[:toRead], r.data[fileOfs:fileOfs+toRead])
	return int(toRead), nil
}

// readUnit decodes compressed unit unitNo into the cache.
func (r *nwaReader) readUnit(unitNo uint32) error {
	if r.cacheUnitNo == int32(unitNo) {
		return nil
	}
	h := &r.header
	if unitNo >= h.unitCnt {
		return errNWAUnit
	}
	if h.packMod == -1 {
		return errNWAPackMod
	}
	if h.bitsPerSample != 16 {
		return fmt.Errorf("nwa: compressed NWA requires 16-bit PCM (got %d)", h.bitsPerSample)
	}
	srcOfs := int64(r.unitOffsets[unitNo])
	initBytes := int(h.channels) * int(r.sampleSize)
	if initBytes < 1 {
		initBytes = 1
	}
	if srcOfs+int64(initBytes) > int64(len(r.data)) {
		return errAudioTruncated
	}
	init := r.data[srcOfs : srcOfs+int64(initBytes)]
	var initL, initR int32
	if r.sampleSize == 2 {
		initL = int32(int16(binary.LittleEndian.Uint16(init)))
		if h.channels == 2 {
			initR = int32(int16(binary.LittleEndian.Uint16(init[2:])))
		}
	} else {
		initL = int32(init[0])
		if h.channels == 2 {
			initR = int32(init[1])
		}
	}

	// Last unit: last_sample_*; others: difference of adjacent offsets.
	var unitSmpCnt uint32
	var srcSize int
	if unitNo == h.unitCnt-1 {
		unitSmpCnt = h.lastSampleCnt
		srcSize = int(h.lastSamplePackSize)
	} else {
		a := r.unitOffsets[unitNo]
		b := r.unitOffsets[unitNo+1]
		if b < a {
			b = a
		}
		unitSmpCnt = h.unitSampleCnt
		srcSize = int(b - a)
	}
	srcLen := srcSize - initBytes
	if srcLen < 0 {
		srcLen = 0
	}
	srcOfs += int64(initBytes)
	if srcOfs+int64(srcLen) > int64(len(r.data)) {
		return errAudioTruncated
	}
	src := r.data[srcOfs : srcOfs+int64(srcLen)]

	outLen := int(unitSmpCnt) * 2
	if cap(r.cache) < outLen {
		r.cache = make([]byte, outLen)
	}
	r.cache = r.cache[:outLen]
	if err := nwaUnpackUnit(src, h.packMod, h.zeroMod != 0, h.channels, initL, initR, unitSmpCnt, r.cache); err != nil {
		return err
	}
	r.cacheUnitNo = int32(unitNo)
	r.cacheUnitSamples = unitSmpCnt
	return nil
}

// nwaBitReader reads a little-endian 16-bit window shifted by bitPos. Two
// consecutive reads overlap by 8 bits; a plain 32-bit cache would decode
// different samples.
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
	v := (w >> b.bitPos) & ((uint32(1) << n) - 1)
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

type nwaDelta struct {
	bits  uint8
	sign  uint32
	shift uint8
}

// nwaDeltas[mod_n-3][data_n-1] = (bits, sign mask, shift).
// Note mod_n=8,data_n=6 shifts by 7 (not 8) and data_n=7 by 9: these
// "typo-looking" constants are the encoder's real behaviour.
var nwaDeltas = [6][7]nwaDelta{
	// mod_n = 3
	{{3, 0x04, 5}, {3, 0x04, 6}, {3, 0x04, 7}, {3, 0x04, 8}, {3, 0x04, 9}, {3, 0x04, 10}, {6, 0x20, 11}},
	// mod_n = 4
	{{4, 0x08, 4}, {4, 0x08, 5}, {4, 0x08, 6}, {4, 0x08, 7}, {4, 0x08, 8}, {4, 0x08, 9}, {7, 0x40, 10}},
	// mod_n = 5
	{{5, 0x10, 3}, {5, 0x10, 4}, {5, 0x10, 5}, {5, 0x10, 6}, {5, 0x10, 7}, {5, 0x10, 8}, {8, 0x80, 9}},
	// mod_n = 6
	{{6, 0x20, 2}, {6, 0x20, 3}, {6, 0x20, 4}, {6, 0x20, 5}, {6, 0x20, 6}, {6, 0x20, 7}, {8, 0x80, 9}},
	// mod_n = 7
	{{7, 0x40, 2}, {7, 0x40, 3}, {7, 0x40, 4}, {7, 0x40, 5}, {7, 0x40, 6}, {7, 0x40, 7}, {8, 0x80, 9}},
	// mod_n = 8
	{{8, 0x80, 2}, {8, 0x80, 3}, {8, 0x80, 4}, {8, 0x80, 5}, {8, 0x80, 6}, {8, 0x80, 7}, {8, 0x80, 9}},
}

func nwaApplyDelta(br *nwaBitReader, modN, dataN uint8, now *int32) {
	if modN < 3 || modN > 8 || dataN < 1 || dataN > 7 {
		return
	}
	d := nwaDeltas[modN-3][dataN-1]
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
		return errNWADstTooSmall
	}
	br := &nwaBitReader{buf: src}
	nowL, nowR := initL, initR
	var zeroCnt uint32
	mono := channels <= 1

	// pack_mod remapping: 0<->2 swapped, 1 kept, others unchanged.
	modMap := packMod
	switch modMap {
	case 0:
		modMap = 2
	case 1:
		modMap = 1
	case 2:
		modMap = 0
	}
	var modN uint8
	switch modMap {
	case 0:
		modN = 3
	case 1:
		modN = 4
	case 2:
		modN = 5
	case 3:
		modN = 6
	case 4:
		modN = 7
	case 5:
		modN = 8
	default:
		return fmt.Errorf("%w: %d", errNWAPackMod, packMod)
	}
	// Mono streams use a single predictor; alternating accumulators is only
	// valid for interleaved stereo data.
	for i := uint32(0); i < srcSmpCnt; i++ {
		now := &nowL
		if !mono && i&1 != 0 {
			now = &nowR
		}
		if zeroCnt != 0 {
			zeroCnt--
		} else {
			switch code := uint8(br.readBits(3)); code {
			case 0:
				if zeroMod {
					zeroCnt = nwaGetZeroCount(br)
				}
			case 7:
				if br.readBits(1) == 0 {
					nwaApplyDelta(br, modN, 7, now)
				} else {
					*now = 0
				}
			default:
				nwaApplyDelta(br, modN, code, now)
			}
		}
		o := int(i) * 2
		v := uint16(int16(*now))
		dst[o] = byte(v)
		dst[o+1] = byte(v >> 8)
	}
	return nil
}

// DecodeNWA decodes a whole NWA file to 16-bit interleaved PCM.
func DecodeNWA(data []byte) (Pcm, error) {
	r, err := newNWAReader(data)
	if err != nil {
		return Pcm{}, err
	}
	raw, err := r.readSamples(r.header.frameCount())
	if err != nil {
		return Pcm{}, err
	}
	var samples []byte
	if r.header.bitsPerSample == 8 {
		samples = make([]byte, 0, len(raw)*2)
		for _, b := range raw {
			samples = audioAppendS16(samples, int16(b-128)<<8)
		}
	} else {
		// chunks_exact(2): drop an odd trailing byte.
		samples = make([]byte, len(raw)&^1)
		copy(samples, raw)
	}
	return Pcm{
		Rate:     r.header.samplesPerSec,
		Channels: r.header.channels,
		Samples:  samples,
	}, nil
}

// ---- KOEPAC ----------------------------------------------------------------

// koeSample expands an 8-bit KOEPAC sample: a signed square law, saturated
// at both ends.
func koeSample(b byte) int16 {
	switch b {
	case 0:
		return -32768 // i16::MIN
	case 128:
		return 0
	case 255:
		return 32767 // i16::MAX
	default:
		v := int32(b) - 128
		sign := int32(1)
		if v < 0 {
			sign = -1
		}
		return int16(sign * (2*v*v - 1))
	}
}

// koeDelta is the DPCM step for a code (0, -1, +1, -2, +2, ...).
func koeDelta(code byte) byte {
	if code&1 == 0 {
		return code >> 1
	}
	return 0xff - (code >> 1)
}

// DecodeKoepac decodes one KOEPAC entry: a u16 table of block sizes at
// offset, then the blocks.
func DecodeKoepac(data []byte, offset, blocks int, rate uint32) (Pcm, error) {
	if blocks < 0 {
		blocks = 0
	}
	sizes := make([]int, blocks)
	for i := 0; i < blocks; i++ {
		v, err := audioU16(data, offset+i*2)
		if err != nil {
			return Pcm{}, err
		}
		sizes[i] = int(v)
	}
	at := offset + blocks*2
	out := make([]byte, 0, blocks*0x400*2)
	for _, size := range sizes {
		if size < 0 || at < 0 || at+size > len(data) {
			return Pcm{}, errors.New("reallive: truncated KOE block")
		}
		block := data[at : at+size]
		switch size {
		case 0:
			out = append(out, make([]byte, 0x400*2)...)
		case 0x400:
			for _, b := range block {
				out = audioAppendS16(out, koeSample(b))
			}
		default:
			var d byte
			produced := 0
			j := 0
			for j < size && produced < 0x400 {
				s := block[j]
				if (s+1)&0x0f != 0 {
					d -= koeDelta(s & 0x0f)
				} else {
					low := (s >> 4) & 0x0f
					j++
					s = 0
					if j < size {
						s = block[j]
					}
					d -= koeDelta(low | ((s << 4) & 0xf0))
				}
				out = audioAppendS16(out, koeSample(d))
				s >>= 4
				if (s+1)&0x0f != 0 {
					d -= koeDelta(s & 0x0f)
				} else {
					j++
					if j < size {
						d -= koeDelta(block[j])
					}
				}
				out = audioAppendS16(out, koeSample(d))
				produced += 2
				j++
			}
			if pad := 0x400 - produced; pad > 0 {
				out = append(out, make([]byte, pad*2)...)
			}
		}
		at += size
	}
	return Pcm{Rate: rate, Channels: 1, Samples: out}, nil
}

// ProbeWAV returns sample rate and frame count without loading the samples.
func ProbeWAV(file io.ReaderAt, size int64) (rate, frames uint32) {
	var head [12]byte
	if _, err := file.ReadAt(head[:], 0); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return 0, 0
	}
	var alignment, length uint32
	for at := int64(12); at+8 <= size; {
		var chunk [8]byte
		if _, err := file.ReadAt(chunk[:], at); err != nil {
			break
		}
		n := binary.LittleEndian.Uint32(chunk[4:])
		body := at + 8
		if int64(n) > size-body {
			break
		}
		switch string(chunk[:4]) {
		case "fmt ":
			if n >= 16 {
				var format [16]byte
				if _, err := file.ReadAt(format[:], body); err == nil {
					rate = binary.LittleEndian.Uint32(format[4:])
					alignment = uint32(binary.LittleEndian.Uint16(format[12:]))
				}
			}
		case "data":
			length = n
		}
		if alignment > 0 && length > 0 {
			return rate, length / alignment
		}
		at = body + int64(n) + int64(n&1)
	}
	return 0, 0
}
