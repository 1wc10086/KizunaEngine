// MGV 的 Ogg/Theora 解码流。依照上游名义帧到包编号的映射，回跳时重放参考帧。
package format

import (
	"encoding/binary"
	"fmt"
	"io"
)

type theoraOgg struct {
	offset              uint64
	serial, sequence    uint32
	started             bool
	lacing, body        []byte
	segment, bodyOffset int
}

var theoraOggCRC = func() [256]uint32 {
	var table [256]uint32
	for i := range table {
		v := uint32(i) << 24
		for j := 0; j < 8; j++ {
			if v&0x80000000 != 0 {
				v = v<<1 ^ 0x04c11db7
			} else {
				v <<= 1
			}
		}
		table[i] = v
	}
	return table
}()

func (o *theoraOgg) page(src io.ReaderAt, info *MovieInfo, continued bool) error {
	if o.offset >= uint64(info.VideoSize) {
		return io.EOF
	}
	if uint64(info.VideoSize)-o.offset < 27 {
		return io.ErrUnexpectedEOF
	}
	header, err := cpzReadRange(src, info.VideoOffset+o.offset, 27)
	if err != nil {
		return err
	}
	if string(header[:4]) != "OggS" || header[4] != 0 {
		return fmt.Errorf("invalid Ogg page header")
	}
	if (header[5]&1 != 0) != continued {
		return fmt.Errorf("invalid Ogg continuation flag")
	}
	serial, sequence := binary.LittleEndian.Uint32(header[14:]), binary.LittleEndian.Uint32(header[18:])
	if o.started && (serial != o.serial || sequence != o.sequence+1) {
		return fmt.Errorf("MGV video changes Ogg serial or sequence")
	}
	count := int(header[26])
	if uint64(27+count) > uint64(info.VideoSize)-o.offset {
		return io.ErrUnexpectedEOF
	}
	lace, err := cpzReadRange(src, info.VideoOffset+o.offset+27, uint64(count))
	if err != nil {
		return err
	}
	size := 0
	for _, v := range lace {
		size += int(v)
	}
	length := uint64(27 + count + size)
	if length > uint64(info.VideoSize)-o.offset {
		return io.ErrUnexpectedEOF
	}
	body, err := cpzReadRange(src, info.VideoOffset+o.offset+27+uint64(count), uint64(size))
	if err != nil {
		return err
	}
	expected := binary.LittleEndian.Uint32(header[22:])
	clear(header[22:26])
	crc := uint32(0)
	for _, part := range [][]byte{header, lace, body} {
		for _, b := range part {
			crc = crc<<8 ^ theoraOggCRC[byte(crc>>24)^b]
		}
	}
	if crc != expected {
		return fmt.Errorf("Ogg page checksum mismatch")
	}
	o.offset += length
	o.serial, o.sequence, o.started = serial, sequence, true
	o.lacing, o.body = lace, body
	o.segment, o.bodyOffset = 0, 0
	return nil
}
func (o *theoraOgg) packet(src io.ReaderAt, info *MovieInfo) ([]byte, error) {
	var packet []byte
	continued := false
	for {
		if o.segment >= len(o.lacing) {
			if err := o.page(src, info, continued); err != nil {
				if err == io.EOF && continued {
					return nil, io.ErrUnexpectedEOF
				}
				return nil, err
			}
			if len(o.lacing) == 0 {
				continue
			}
		}
		n := int(o.lacing[o.segment])
		if len(packet)+n > movieMaxPayload {
			return nil, fmt.Errorf("Theora packet exceeds research limit")
		}
		packet = append(packet, o.body[o.bodyOffset:o.bodyOffset+n]...)
		o.segment++
		o.bodyOffset += n
		if n < 255 {
			return packet, nil
		}
		continued = true
	}
}

type mgvFrameReader struct {
	ogg          theoraOgg
	ident        theoraIdent
	decoder      *theoraDecoder
	next         uint32
	recentPacket uint32
	recent       *Image
	failed       bool
}

func (m *mgvFrameReader) reset(src io.ReaderAt, info *MovieInfo) error {
	m.failed = true
	m.ogg = theoraOgg{}
	packet, err := m.ogg.packet(src, info)
	if err != nil {
		return err
	}
	id, err := parseTheoraIdent(packet)
	if err != nil {
		return err
	}
	if (info.Width != id.picw || info.Height != id.pich) && (info.Width != id.width || info.Height != id.height) || uint64(id.frn)*uint64(info.RateTime) != uint64(info.Rate)*uint64(id.frd) {
		return fmt.Errorf("MGV/Theora geometry or rate mismatch")
	}
	packet, err = m.ogg.packet(src, info)
	if err != nil {
		return err
	}
	if err := parseTheoraComments(packet); err != nil {
		return err
	}
	packet, err = m.ogg.packet(src, info)
	if err != nil {
		return err
	}
	setup, err := parseTheoraSetup(packet)
	if err != nil {
		return err
	}
	m.ident = id
	m.decoder = newTheoraDecoder(id, setup)
	m.next = 0
	m.recent = nil
	m.failed = false
	return nil
}
func (m *mgvFrameReader) decode(src io.ReaderAt, info *MovieInfo, frame uint32) (*Image, error) {
	if uint64(frame) >= uint64(len(info.FrameEntries)) {
		return nil, fmt.Errorf("MGV nominal frame out of range")
	}
	target := uint32(info.FrameEntries[frame].Packet)
	if !m.failed && m.recent != nil && m.recentPacket == target {
		return m.recent, nil
	}
	if m.decoder == nil || m.failed || target < m.next {
		if err := m.reset(src, info); err != nil {
			return nil, err
		}
	}
	for m.next <= target {
		m.failed = true
		packet, err := m.ogg.packet(src, info)
		if err != nil {
			return nil, err
		}
		if err := m.decoder.decode(packet); err != nil {
			return nil, err
		}
		m.next++
		m.failed = false
	}
	m.recent = m.decoder.rgba(m.ident, info.Width, info.Height)
	m.recentPacket = target
	return m.recent, nil
}
