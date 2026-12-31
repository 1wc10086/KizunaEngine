package runtime

import (
	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
)

// Layer opcodes draw into 32-bit pictures (text and button pictures made by
// 055A, alpha first). In the native engine both draw straight into the raw
// frame rows, which for a created picture are one native run per row; here
// the decoded picture is drawn first and its rows are then written back to
// those native raw rows, so pixel-address reads and sprite composition see
// the same bytes.

func (m *Machine) registerLayers() {
	// 0562 picture, frame, x, y, source slot, source frame: draw a frame over
	// a 32-bit picture as a shown entry with priority 0 (FUN_0041F380).
	m.handlers.registerBase(0x0562, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		var v [6]int32
		for i := range v {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			v[i] = value
		}
		dst, src := m.pictures[int(v[0])], m.pictures[int(v[4])]
		if dst == nil || src == nil {
			return StatusOK, nil
		}
		entry := &render.Sprite{
			Picture: src,
			Frame:   int(v[5]),
			Flags:   0x80000000,
			X:       int(v[2]),
			Y:       int(v[3]),
		}
		if !render.DrawOnPicture(dst, int(v[1]), entry) {
			return StatusOK, nil
		}
		return statusFromError(m.syncPictureFrameToRaw(int(v[0]), int(v[1])))
	})
	// 0563 dst, frame, x, y, A, frame, ax, ay, B, frame, bx, by, w, h, a, b:
	// each byte (alpha too) A*a/256 + B*b/256, at most 255, into dst's frame
	// (FUN_0041F410 -> FUN_004111A0).
	m.handlers.registerBase(0x0563, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		var v [16]int32
		for i := range v {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			v[i] = value
		}
		dst := m.pictures[int(v[0])]
		a := m.pictures[int(v[4])]
		b := m.pictures[int(v[8])]
		if dst == nil || a == nil || b == nil {
			return StatusOK, nil
		}
		rect := render.RectOf(int(v[2]), int(v[3]), int(v[12]), int(v[13]))
		if !render.BlendPictures(dst, int(v[1]), rect, a, int(v[5]), int(v[6]), int(v[7]),
			b, int(v[9]), int(v[10]), int(v[11]), int(v[14]), int(v[15])) {
			return StatusOK, nil
		}
		return statusFromError(m.syncPictureFrameToRaw(int(v[0]), int(v[1])))
	})
}

// syncPictureFrameToRaw writes a decoded frame's native rows back into the
// slot's raw picture. Only rows stored as a single native run with their
// pixels at row+8 (the shape CreatePicture writes) are rewritten; any other
// row keeps its raw bytes, since its run payload has no room for the decoded
// pixels. A frame whose raw header disagrees with the decoded one is left
// alone entirely.
func (m *Machine) syncPictureFrameToRaw(slot, frame int) error {
	decoded, ok := m.pictures[slot]
	if !ok {
		return nil
	}
	df := decoded.Frame(frame)
	if df == nil || df.Width <= 0 || df.Height <= 0 || df.Width > 1<<20 || df.Height > 1<<20 ||
		(df.BPP != 3 && df.BPP != 4) || int64(df.Width)*int64(df.BPP) > 1<<26 {
		return nil
	}
	picture, err := m.Picture(slot)
	if err != nil {
		return err
	}
	if picture == 0 {
		return nil
	}
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil {
		return err
	}
	if frame < 0 || uint32(frame) >= frames {
		return nil
	}
	header, err := m.ReadU32(vm.Add32(picture, uint32(8+4*frame)))
	if err != nil {
		return err
	}
	if header == 0 {
		return nil
	}
	rawWidth, err := m.ReadU32(header)
	if err != nil {
		return err
	}
	rawHeight, err := m.ReadU32(vm.Add32(header, 4))
	if err != nil {
		return err
	}
	if int32(rawWidth) != int32(df.Width) || int32(rawHeight) != int32(df.Height) {
		return nil
	}
	if int(m.frameBytes(picture, int32(frame))) != df.BPP {
		return nil
	}
	scratch := make([]byte, df.Width*df.BPP)
	for y := 0; y < df.Height && y < len(df.Rows); y++ {
		row := &df.Rows[y]
		if row.BPP != df.BPP || row.Pixels != df.Width {
			continue
		}
		at, err := m.ReadU32(vm.Add32(header, uint32(0x14+4*y)))
		if err != nil {
			return err
		}
		if at == 0 || !m.nativePictureRow(at, df.Width, df.BPP) {
			continue
		}
		row.NativePixelsInto(scratch)
		if err := m.WriteBytes(vm.Add32(at, 8), scratch); err != nil {
			return err
		}
	}
	return nil
}

// nativePictureRow reports whether the raw row at row is one native run
// (method 2 for three-byte pixels, 4 for four) covering width pixels with
// its data at row+8 -- the only shape whose payload is exactly the decoded
// native bytes. The header sits at row+2 aligned to an even address, as
// ReadRunAt reads it.
func (m *Machine) nativePictureRow(row uint32, width, bpp int) bool {
	header := vm.Add32(row, 2)
	if header&1 != 0 {
		header = vm.Add32(header, 1)
	}
	code, err := m.ReadU16(header)
	if err != nil {
		return false
	}
	method := int(code >> 13)
	count := int(code & 0x7FF)
	data := vm.Add32(header, uint32(2+((code>>11)&3)))
	if count == 0 {
		extended, err := m.ReadU32(data)
		if err != nil || extended != uint32(width) {
			return false
		}
		data = vm.Add32(data, 4)
	} else if count != width {
		return false
	}
	want := 2
	if bpp == 4 {
		want = 4
	}
	return method == want && data == vm.Add32(row, 8)
}
