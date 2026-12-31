package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

const (
	slotSignature = "\x83\x66\x81\x5b\x83\x5e\x82\xf0\x89\xfc\x91\xa2\x82\xb7\x82\xe9\x82\xc6\x8c\xeb\x93\xae\x8d\xec\x82\xb5\x82\xdc\x82\xb7\x81\x42"
	SlotVariableCount = 512
	slotParamSize = 8 + 4*SlotVariableCount
	maxSlotTitle = 64 << 10
	maxSlotHistory = 1 << 20
	SlotThumbnailWidth = 294
	SlotThumbnailHeight = 166
)

type NativeSlotTitle struct {
	Title   string
	Comment string
}

type NativeSlot struct {
	NativeSlotTitle
	FileID    int32
	SaveIndex int32
	Vars      [SlotVariableCount]int32
	Commands  []int32
	Ver4Trail []byte
}

func readSlotBlock(r io.Reader, limit uint32) ([]byte, error) {
	var count [4]byte
	if _, err := io.ReadFull(r, count[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(count[:])
	if size > limit {
		return nil, fmt.Errorf("kaguya: native slot block length %d exceeds %d", size, limit)
	}
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	return data, err
}

// NativeSlotHeader consumes only the title block so listing a page does not
// allocate space for the script history or read the thumbnail.
func NativeSlotHeader(r io.Reader) (NativeSlotTitle, error) {
	title, _, err := readSlotTitle(r)
	return title, err
}

func readSlotTitle(r io.Reader) (NativeSlotTitle, byte, error) {
	var title NativeSlotTitle
	var header [len(slotSignature) + 4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return title, 0, err
	}
	if string(header[:len(slotSignature)]) != slotSignature {
		return title, 0, errors.New("kaguya: unknown native slot signature")
	}
	mask := header[len(slotSignature)]
	data, err := readSlotBlock(r, maxSlotTitle)
	if err != nil {
		return title, 0, err
	}
	slotMask(data, mask)
	name, rest, ok := bytes.Cut(data, []byte{0})
	comment, tail, terminated := bytes.Cut(rest, []byte{0})
	if !ok || !terminated || len(tail) != 0 {
		return title, 0, errors.New("kaguya: invalid native slot title")
	}
	title.Title = decodeCP932Plain(name)
	title.Comment = decodeCP932Plain(comment)
	return title, mask, nil
}

func ReadNativeSlot(r io.Reader) (*NativeSlot, error) {
	return readNativeSlot(r, false, false)
}

func readNativeSlot(r io.Reader, ver4, allowEmpty bool) (*NativeSlot, error) {
	title, mask, err := readSlotTitle(r)
	if err != nil {
		return nil, err
	}
	params, err := readSlotBlock(r, slotParamSize)
	if err != nil {
		return nil, err
	}
	if len(params) != slotParamSize {
		return nil, errors.New("kaguya: invalid native slot parameters")
	}
	slotMask(params, mask)
	slot := &NativeSlot{
		NativeSlotTitle: title,
		FileID: int32(binary.LittleEndian.Uint32(params)),
		SaveIndex: int32(binary.LittleEndian.Uint32(params[4:])),
	}
	for i := range slot.Vars {
		slot.Vars[i] = int32(binary.LittleEndian.Uint32(params[8+4*i:]))
	}
	if ver4 {
		slot.Ver4Trail, err = io.ReadAll(io.LimitReader(r, maxLegacyTrail+1))
		if err != nil || len(slot.Ver4Trail) > maxLegacyTrail {
			return nil, errors.New("kaguya: invalid Ver4 history")
		}
		slot.Commands, err = ver4Commands(slot.Ver4Trail)
		if err != nil {
			return nil, err
		}
		return slot, nil
	}
	history, err := readSlotBlock(r, 4+4*maxSlotHistory)
	if err != nil {
		return nil, err
	}
	var extra [1]byte
	if n, err := io.ReadFull(r, extra[:]); n != 0 || err != io.EOF {
		return nil, errors.New("kaguya: invalid native slot trailer")
	}
	if allowEmpty && len(history) == 0 {
		return slot, nil
	}
	slotMask(history, mask)
	if len(history) < 4 || len(history)%4 != 0 ||
		binary.LittleEndian.Uint32(history) != uint32(len(history)/4-1) {
		return nil, errors.New("kaguya: invalid native slot command history")
	}
	slot.Commands = make([]int32, len(history)/4-1)
	for i := range slot.Commands {
		slot.Commands[i] = int32(binary.LittleEndian.Uint32(history[4+4*i:]))
	}
	return slot, nil
}

func (slot *NativeSlot) MarshalBinary(keyField uint16) ([]byte, error) {
	return slot.marshalSlot(keyField, false)
}

func (slot *NativeSlot) MarshalVer4(keyField uint16) ([]byte, error) {
	return slot.marshalSlot(keyField, true)
}

func (slot *NativeSlot) marshalSlot(keyField uint16, ver4 bool) ([]byte, error) {
	if len(slot.Title) > maxSlotTitle || len(slot.Comment) > maxSlotTitle || len(slot.Commands) > maxSlotHistory {
		return nil, errors.New("kaguya: native slot exceeds supported size")
	}
	// The translated message can contain code points outside CP932. Preserve
	// the original script address and replace only unsupported caption glyphs.
	title := append(encodeSaveText(slot.Title), 0)
	title = append(title, encodeSaveText(slot.Comment)...)
	title = append(title, 0)
	if len(title) > maxSlotTitle {
		return nil, errors.New("kaguya: native slot title too long")
	}
	historySize := 4+4*len(slot.Commands)
	if ver4 {
		historySize = len(slot.Ver4Trail)
		if historySize > maxLegacyTrail {
			return nil, errors.New("kaguya: Ver4 history exceeds limit")
		}
	}
	out := make([]byte, 0, len(slotSignature)+16+len(title)+slotParamSize+historySize)
	out = append(out, slotSignature...)
	out = binary.LittleEndian.AppendUint32(out, uint32(keyField & 0x7fff))
	out = binary.LittleEndian.AppendUint32(out, uint32(len(title)))
	start := len(out)
	out = append(out, title...)
	slotMask(out[start:], byte(keyField))

	out = binary.LittleEndian.AppendUint32(out, slotParamSize)
	start = len(out)
	out = binary.LittleEndian.AppendUint32(out, uint32(slot.FileID))
	out = binary.LittleEndian.AppendUint32(out, uint32(slot.SaveIndex))
	for _, value := range slot.Vars {
		out = binary.LittleEndian.AppendUint32(out, uint32(value))
	}
	slotMask(out[start:], byte(keyField))

	if ver4 {
		return append(out, slot.Ver4Trail...), nil
	}
	out = binary.LittleEndian.AppendUint32(out, uint32(historySize))
	start = len(out)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(slot.Commands)))
	for _, command := range slot.Commands {
		out = binary.LittleEndian.AppendUint32(out, uint32(command))
	}
	slotMask(out[start:], byte(keyField))
	return out, nil
}

func encodeSaveText(text string) []byte {
	text = strings.ReplaceAll(text, "\x00", " ")
	encoder := japanese.ShiftJIS.NewEncoder()
	out, n, err := transform.String(encoder, text)
	if err == nil {
		return []byte(out)
	}
	_, size := utf8.DecodeRuneInString(text[n:])
	result := append([]byte(out), '?')
	for _, ch := range text[n+size:] {
		part, _, err := transform.String(encoder, string(ch))
		if err != nil {
			part = "?"
		}
		result = append(result, part...)
	}
	return result
}

func slotMask(data []byte, key byte) {
	for i := range data {
		data[i] ^= key
	}
}

func DecodeSlotThumbnail(data []byte) (*Image, error) {
	if len(data) < 54 || string(data[:2]) != "BM" || imgU32(data, 14) < 40 ||
		imgI32(data, 18) != SlotThumbnailWidth || imgI32(data, 22) != SlotThumbnailHeight {
		return nil, errors.New("kaguya: invalid native slot thumbnail")
	}
	return decodeBMP(data)
}

// EncodeSlotThumbnail writes bottom-up 24-bit BGR rows with Windows DIB padding.
func EncodeSlotThumbnail(bgra []byte) ([]byte, error) {
	const w, h = SlotThumbnailWidth, SlotThumbnailHeight
	const stride = (w*3 + 3) &^ 3
	if len(bgra) != w*h*4 {
		return nil, errors.New("kaguya: invalid slot thumbnail size")
	}
	data := make([]byte, 54+stride*h)
	copy(data, "BM")
	binary.LittleEndian.PutUint32(data[2:], uint32(len(data)))
	binary.LittleEndian.PutUint32(data[10:], 54)
	binary.LittleEndian.PutUint32(data[14:], 40)
	binary.LittleEndian.PutUint32(data[18:], w)
	binary.LittleEndian.PutUint32(data[22:], h)
	binary.LittleEndian.PutUint16(data[26:], 1)
	binary.LittleEndian.PutUint16(data[28:], 24)
	binary.LittleEndian.PutUint32(data[34:], stride*h)
	for y := range h {
		src := bgra[y*w*4:]
		dst := data[54+(h-1-y)*stride:]
		for x := range w {
			copy(dst[3*x:3*x+3], src[4*x:4*x+3])
		}
	}
	return data, nil
}
