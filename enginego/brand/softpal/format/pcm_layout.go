package format

import (
	"bufio"
	"encoding/binary"
	"io"
	"math"
)

// PCMLayout describes the decoded byte positions accepted by PAL. Vorbis
// offsets use a four-byte seek stride even when the source is mono.
type PCMLayout struct {
	Rate, Stride, DecodedBytes uint32
}

func ProbePCMLayout(source io.Reader, needLength bool) PCMLayout {
	r := bufio.NewReader(source)
	magic, err := r.Peek(12)
	if err != nil {
		return PCMLayout{}
	}
	switch {
	case string(magic[:4]) == "RIFF" && string(magic[8:12]) == "WAVE":
		_, _ = r.Discard(12)
		return probeWaveLayout(r)
	case string(magic[:4]) == "OggS":
		return probeVorbisLayout(r, needLength)
	}
	return PCMLayout{}
}

func probeWaveLayout(r io.Reader) PCMLayout {
	var layout PCMLayout
	var header [8]byte
	var format [16]byte
	for _, err := io.ReadFull(r, header[:]); err == nil; _, err = io.ReadFull(r, header[:]) {
		n := uint64(binary.LittleEndian.Uint32(header[4:]))
		switch string(header[:4]) {
		case "fmt ":
			if n < uint64(len(format)) {
				return PCMLayout{}
			}
			if _, err := io.ReadFull(r, format[:]); err != nil {
				return PCMLayout{}
			}
			tag := binary.LittleEndian.Uint16(format[:])
			if tag == 1 || tag == 3 {
				layout.Rate = binary.LittleEndian.Uint32(format[4:])
				layout.Stride = uint32(binary.LittleEndian.Uint16(format[12:]))
			}
			n -= uint64(len(format))
		case "data":
			layout.DecodedBytes = uint32(n)
			if layout.Rate != 0 {
				return layout
			}
		}
		if _, err := io.CopyN(io.Discard, r, int64(n+n%2)); err != nil {
			break
		}
	}
	return layout
}

func probeVorbisLayout(r io.Reader, needLength bool) PCMLayout {
	var layout PCMLayout
	var header [27]byte
	var laces [255]byte
	var identification [30]byte
	var serial uint32
	var channels uint64
	for _, err := io.ReadFull(r, header[:]); err == nil; _, err = io.ReadFull(r, header[:]) {
		if string(header[:4]) != "OggS" || header[4] != 0 {
			break
		}
		lacing := laces[:header[26]]
		if _, err := io.ReadFull(r, lacing); err != nil {
			break
		}
		size := int64(0)
		for _, n := range lacing {
			size += int64(n)
		}
		stream := binary.LittleEndian.Uint32(header[14:])
		if layout.Rate == 0 {
			if len(lacing) == 0 || lacing[0] < byte(len(identification)) || header[5]&2 == 0 {
				return PCMLayout{}
			}
			if _, err := io.ReadFull(r, identification[:]); err != nil || string(identification[:7]) != "\x01vorbis" {
				return PCMLayout{}
			}
			channels = uint64(identification[11])
			layout.Rate = binary.LittleEndian.Uint32(identification[12:])
			layout.Stride = 4
			serial = stream
			size -= int64(len(identification))
			if !needLength {
				return layout
			}
		}
		if stream == serial && header[5]&4 != 0 {
			frames := binary.LittleEndian.Uint64(header[6:])
			if channels != 0 && frames <= math.MaxUint32/(channels*2) {
				layout.DecodedBytes = uint32(frames*channels*2)
			}
			return layout
		}
		if _, err := io.CopyN(io.Discard, r, size); err != nil {
			break
		}
	}
	return layout
}

func (p PCMLayout) Milliseconds(offset uint32) uint32 {
	if p.Rate == 0 || p.Stride == 0 {
		return 0
	}
	frames := uint64(offset/p.Stride)
	return uint32(min(uint64(math.MaxUint32), frames*1000/uint64(p.Rate)))
}
