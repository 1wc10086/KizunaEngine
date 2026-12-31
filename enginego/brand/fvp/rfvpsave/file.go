package rfvpsave

import (
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/brand/fvp/script"
)

type Header struct {
	Time                  time.Time
	Title, Scene, Content string
}

// ReadHeader reads at most the three u16-sized strings and leaves the reader
// positioned at the first thumbnail pixel.
func ReadHeader(r io.Reader, nls script.NLS) (Header, error) {
	var date [7]byte
	if _, err := io.ReadFull(r, date[:]); err != nil {
		return Header{}, err
	}
	var header Header
	year := int(binary.LittleEndian.Uint16(date[:2]))
	if year != 0 {
		header.Time = time.Date(year, time.Month(date[2]), int(date[3]), int(date[5]), int(date[6]), 0, 0, time.Local)
	}
	for _, text := range []*string{&header.Title, &header.Scene, &header.Content} {
		var length [2]byte
		if _, err := io.ReadFull(r, length[:]); err != nil {
			return Header{}, err
		}
		buf := make([]byte, binary.LittleEndian.Uint16(length[:]))
		if _, err := io.ReadFull(r, buf); err != nil {
			return Header{}, err
		}
		*text = resource.DecodeTextNLS(nls, buf)
	}
	return header, nil
}

func writeHeader(h Header, nls script.NLS) []byte {
	out := binary.LittleEndian.AppendUint16(nil, uint16(h.Time.Year()))
	out = append(out, byte(h.Time.Month()), byte(h.Time.Day()), byte(h.Time.Weekday()), byte(h.Time.Hour()), byte(h.Time.Minute()))
	for _, text := range []string{h.Title, h.Scene, h.Content} {
		// rfvp uses a lossy title codec. Work rune by rune only if the complete
		// text is unrepresentable or its byte length exceeds the u16 field.
		encoded, err := resource.EncodeTextNLS(nls, text)
		if err != nil || len(encoded) > 65535 {
			encoded = nil
			for _, r := range text {
				b, err := resource.EncodeTextNLS(nls, string(r))
				if err != nil {
					b = []byte{'?'}
				}
				if len(encoded)+len(b) > 65535 {
					break
				}
				encoded = append(encoded, b...)
			}
		}
		out = binary.LittleEndian.AppendUint16(out, uint16(len(encoded)))
		out = append(out, encoded...)
	}
	return out
}

func DecodeSlot(data []byte) (Slot, error) {
	_, payload, err := splitChunk(data, "RFVS")
	var slot Slot
	if err == nil {
		err = decode(payload, &slot)
	}
	if err == nil && slot.Version != 1 {
		err = fmt.Errorf("rfvp save: slot state version %d", slot.Version)
	}
	return slot, err
}

func EncodeSlot(h Header, nls script.NLS, thumb, extension []byte, slot Slot) ([]byte, error) {
	prefix := append(writeHeader(h, nls), thumb...)
	if len(extension) > 0 {
		prefix = append(prefix, extension...)
		prefix = binary.LittleEndian.AppendUint32(prefix, uint32(len(extension)))
		prefix = append(prefix, "KZFE"...)
	}
	return appendChunk(prefix, slot, "RFVS")
}

// SlotExtension returns optional Kizuna state in the prefix gap that rfvp
// skips. The RFVS trailer and thumbnail offsets stay exactly compatible.
func SlotExtension(file []byte) []byte {
	prefix, _, err := splitChunk(file, "RFVS")
	if err != nil {
		return nil
	}
	_, payload, _ := splitChunk(prefix, "KZFE")
	return payload
}

func DecodeGlobal(data []byte) (Global, error) {
	_, payload, err := splitChunk(data, "RFVG")
	var state Global
	if err == nil {
		err = decode(payload, &state)
	}
	if err == nil && state.Version != 1 {
		err = fmt.Errorf("rfvp save: global state version %d", state.Version)
	}
	return state, err
}

func EncodeGlobal(state Global) ([]byte, error) {
	return appendChunk(nil, state, "RFVG")
}
