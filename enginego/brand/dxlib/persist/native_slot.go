package persist

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"strings"

	"kizuna/enginego/core/textcodec"
)

const (
	SlotHeaderSize = 0x8000
	// SlotVariables is the exact concatenation the 2011 writer emits at
	// 0x429052..0x4290cb: E 10000xint16, U 30000xuint8, C 10000 bits,
	// A 2000xint32 split over two 0xfa0 blocks, M 2000xint16. The final 0xfa0
	// block of that sequence is SlotRuntime, which is stored separately here.
	// The B family (0xcf08..0xd2ef) is session state and is not written.
	SlotVariables = 0x4e20 + 0x7530 + 0x4e2 + 3*0xfa0
	SlotRuntime   = 0xfa0
)

// NativeSlot is the common numbered-slot layout in the 2011 executables.
// Thumbnail dimensions are supplied by _CONFIG.MED, not guessed from size.
// Raw banks remain available so fields reserved by a title survive rewriting.
type NativeSlot struct {
	Caption, Script            string
	Calls                      [10]string
	ReturnPCs                  [10]int32
	Background, Viewport, Mask string
	Standing                   [5]string
	Speaker, Voice, Backlog    string
	Names                      [10]string
	LoopSound                  string
	Overlays                   [50]string
	Graphics                   [][3]string
	Preview                    *image.RGBA
	Variables                  [SlotVariables]byte
	Runtime                    [SlotRuntime]byte
}

const (
	RuntimePermission  = 0x00
	RuntimeGameMode    = 0x04
	RuntimeOverlayMode = 0x0c
	RuntimeDepth       = 0xc80
	RuntimeBlockDepth  = 0xc84
	RuntimePC          = 0xc88
	RuntimeTextMode    = 0xc8c
	RuntimeNameVisible = 0xc90
	RuntimeStep        = 0xc94
	RuntimeMessageWait = 0xc98
	RuntimeStanding    = 0xc9c
	RuntimeMusic       = 0xca0
	RuntimeBranches    = 0xca8
	RuntimeReturnPCs   = 0xcd0
	RuntimeReturnDepth = 0xcf8
	RuntimeChoiceEnds  = 0xd20
)

func (s *NativeSlot) RuntimeInt(at int) int32 {
	return int32(binary.LittleEndian.Uint32(s.Runtime[at:]))
}

func (s *NativeSlot) SetRuntimeInt(at int, value int32) {
	binary.LittleEndian.PutUint32(s.Runtime[at:], uint32(value))
}

func slotSize(wh image.Point) (int, error) {
	if wh.X <= 0 || wh.X > 4096 || wh.Y <= 0 || wh.Y > 2160 {
		return 0, fmt.Errorf("dxlib: invalid original save thumbnail size %v", wh)
	}
	return SlotHeaderSize + wh.X*wh.Y*4 + SlotVariables + SlotRuntime, nil
}

func (s *NativeSlot) fixedStrings() []*string {
	fields := []*string{&s.Caption, &s.Script}
	for i := range s.Calls {
		fields = append(fields, &s.Calls[i])
	}
	fields = append(fields, &s.Background, &s.Viewport, &s.Mask)
	for i := range s.Standing {
		fields = append(fields, &s.Standing[i])
	}
	fields = append(fields, &s.Speaker, &s.Voice, &s.Backlog)
	for i := range s.Names {
		fields = append(fields, &s.Names[i])
	}
	fields = append(fields, &s.LoopSound)
	for i := range s.Overlays {
		fields = append(fields, &s.Overlays[i])
	}
	return fields
}

func DecodeSlot(data []byte, wh image.Point) (*NativeSlot, error) {
	expected, err := slotSize(wh)
	if err != nil {
		return nil, err
	}
	if len(data) != expected {
		return nil, fmt.Errorf("dxlib: native slot is %d bytes, want %d", len(data), expected)
	}
	count := int(binary.LittleEndian.Uint16(data))
	s := &NativeSlot{}
	fields := s.fixedStrings()
	if count > (SlotHeaderSize-2-len(fields))/3 {
		return nil, fmt.Errorf("dxlib: invalid slot graphics count %d", count)
	}
	s.Graphics = make([][3]string, count)
	for i := range s.Graphics {
		for j := range s.Graphics[i] {
			fields = append(fields, &s.Graphics[i][j])
		}
	}
	header := data[2:SlotHeaderSize]
	for _, field := range fields {
		n := bytes.IndexByte(header, 0)
		if n < 0 {
			return nil, fmt.Errorf("dxlib: unterminated original save string")
		}
		*field = textcodec.DecodeCP932(header[:n])
		header = header[n+1:]
	}
	if s.Script == "" {
		return nil, fmt.Errorf("dxlib: native slot has no active scenario")
	}
	off := SlotHeaderSize + wh.X*wh.Y*4
	s.Preview = image.NewRGBA(image.Rectangle{Max: wh})
	thumb := data[SlotHeaderSize:off]
	for i := 0; i < len(thumb); i += 4 {
		// The capture is an X8R8G8B8 DxLib surface. The fourth byte is
		// unused by the Windows blit and not a licensed alpha channel.
		s.Preview.Pix[i], s.Preview.Pix[i+1], s.Preview.Pix[i+2], s.Preview.Pix[i+3] = thumb[i+2], thumb[i+1], thumb[i], 255
	}
	copy(s.Variables[:], data[off:off+SlotVariables])
	copy(s.Runtime[:], data[off+SlotVariables:])
	for i := range s.ReturnPCs {
		s.ReturnPCs[i] = s.RuntimeInt(RuntimeReturnPCs + 4*i)
	}
	return s, nil
}

func (s *NativeSlot) Encode(wh image.Point) ([]byte, error) {
	length, err := slotSize(wh)
	if err != nil {
		return nil, err
	}
	if s.Script == "" || s.Preview == nil || s.Preview.Bounds().Size() != wh {
		return nil, fmt.Errorf("dxlib: native slot requires a scenario and %v thumbnail", wh)
	}
	fields := s.fixedStrings()
	if len(s.Graphics) > (SlotHeaderSize-2-len(fields))/3 {
		return nil, fmt.Errorf("dxlib: too many slot graphics definitions")
	}
	b := make([]byte, length)
	binary.LittleEndian.PutUint16(b, uint16(len(s.Graphics)))
	for i := range s.Graphics {
		for j := range s.Graphics[i] {
			fields = append(fields, &s.Graphics[i][j])
		}
	}
	off := 2
	for _, field := range fields {
		if strings.ContainsRune(*field, 0) {
			return nil, fmt.Errorf("dxlib: NUL in original save field")
		}
		encoded, err := textcodec.EncodeCP932(*field)
		if err != nil {
			return nil, err
		}
		if len(encoded)+1 > SlotHeaderSize-off {
			return nil, fmt.Errorf("dxlib: original save string block is full")
		}
		copy(b[off:], encoded)
		off += len(encoded) + 1
	}
	off = SlotHeaderSize
	bounds := s.Preview.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			v := s.Preview.RGBAAt(x, y)
			b[off], b[off+1], b[off+2], b[off+3] = v.B, v.G, v.R, 255
			off += 4
		}
	}
	copy(b[off:], s.Variables[:])
	copy(b[off+SlotVariables:], s.Runtime[:])
	for i, pc := range s.ReturnPCs {
		binary.LittleEndian.PutUint32(b[off+SlotVariables+RuntimeReturnPCs+4*i:], uint32(pc))
	}
	return b, nil
}

func LoadSlot(path string, thumb image.Point) (*NativeSlot, error) {
	size, err := slotSize(thumb)
	if err != nil {
		return nil, err
	}
	data, err := readExact(path, size)
	if err != nil {
		return nil, err
	}
	return DecodeSlot(data, thumb)
}

func SaveSlot(path string, slot *NativeSlot, thumb image.Point) error {
	b, err := slot.Encode(thumb)
	if err != nil {
		return err
	}
	return atomicReplace(path, b)
}
