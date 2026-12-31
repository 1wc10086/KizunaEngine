package runtime

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
	"kizuna/enginego/core"
)

// Picture slots hold an engine picture in script memory (the exact header/row
// pointer layout ScnVm::CreatePicture writes) and a decoded render.Picture for
// sprite composition. Both views are kept: script opcodes read the raw layout,
// while the render package draws the runs without re-decoding every frame.

// PictureAddress returns the slot pointer word for picture slot.
func PictureAddress(slot int) uint32 {
	return vm.Add32(pictureRegion, uint32(slot)*4)
}

// maxPictureSlot is the highest slot the engine version exposes (2.49 raised it
// from 0x100 to 0x400).
func (m *Machine) maxPictureSlot() int {
	if m.version >= 249 {
		return 0x400
	}
	return 0x100
}

// Picture returns a slot's picture address, or zero.
func (m *Machine) Picture(slot int) (uint32, error) {
	if slot < 0 || slot >= pictureSlots {
		return 0, nil
	}
	return m.ReadU32(PictureAddress(slot))
}

func (m *Machine) releasePicture(slot int) {
	if !m.pictureOwned[slot] {
		return
	}
	delete(m.pictureOwned, slot)
	if picture, _ := m.Picture(slot); picture != 0 {
		delete(m.fileSizes, picture)
		m.Free(picture)
	}
	_ = m.WriteU32(PictureAddress(slot), 0)
	delete(m.pictures, slot)
}

// relocatePicture adjusts the relative frame and row pointers of a raw S25
// image copied into the heap, exactly as ScnVm::RelocatePicture.
func (m *Machine) relocatePicture(picture uint32) error {
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil {
		return err
	}
	if frames > 0x1000 {
		return fmt.Errorf("runtime: picture has %d frames", frames)
	}
	for i := uint32(0); i < frames; i++ {
		at := vm.Add32(picture, 8+4*i)
		frame, err := m.ReadU32(at)
		if err != nil {
			return err
		}
		if frame == 0 {
			continue
		}
		frame = vm.Add32(frame, picture)
		if err := m.WriteU32(at, frame); err != nil {
			return err
		}
		height, err := m.ReadU32(vm.Add32(frame, 4))
		if err != nil {
			return err
		}
		if height > 1<<20 {
			return fmt.Errorf("runtime: picture frame height %d", height)
		}
		for y := uint32(0); y < height; y++ {
			rowAt := vm.Add32(frame, 0x14+4*y)
			row, err := m.ReadU32(rowAt)
			if err != nil {
				return err
			}
			if row == 0 {
				continue
			}
			if err := m.WriteU32(rowAt, vm.Add32(row, picture)); err != nil {
				return err
			}
		}
	}
	return nil
}

// createPictureLayout writes ScnVm::CreatePicture's raw layout and returns the
// picture address.
func (m *Machine) createPictureLayout(width, height, bytesPerPixel, frames int) (uint32, error) {
	if width <= 0 || height <= 0 || (bytesPerPixel != 3 && bytesPerPixel != 4) || frames <= 0 ||
		width > 1<<16 || height > 1<<16 || frames > 1<<10 {
		return 0, fmt.Errorf("runtime: invalid picture %dx%dx%d (%d frames)", width, height, bytesPerPixel, frames)
	}
	line := width * bytesPerPixel
	frameBytes := int64(line+0xC) * int64(height)
	// Each frame contributes a four-byte pointer before the frame data.
	total := (frameBytes+0x18)*int64(frames) + 8
	if total > 1<<31-1 {
		return 0, fmt.Errorf("runtime: picture allocation exceeds SCN address limit")
	}
	picture, err := m.Allocate(int32(total))
	if err != nil {
		return 0, err
	}
	if err := m.WriteU32(vm.Add32(picture, 4), uint32(frames)); err != nil {
		return 0, err
	}
	code := uint32(height)
	if bytesPerPixel == 3 {
		code = 0x40000000
	} else if bytesPerPixel == 4 {
		code = 0x80000000
	}
	code |= uint32(line + 6)
	frame := vm.Add32(picture, uint32(frames*4+8))
	for i := 0; i < frames; i++ {
		if err := m.WriteU32(vm.Add32(picture, uint32(8+4*i)), frame); err != nil {
			return 0, err
		}
		if err := m.WriteU32(frame, uint32(width)); err != nil {
			return 0, err
		}
		if err := m.WriteU32(vm.Add32(frame, 4), uint32(height)); err != nil {
			return 0, err
		}
		row := vm.Add32(frame, uint32(0x14+height*4))
		for y := 0; y < height; y++ {
			if err := m.WriteU32(vm.Add32(frame, uint32(0x14+4*y)), row); err != nil {
				return 0, err
			}
			if err := m.WriteU32(row, code); err != nil {
				return 0, err
			}
			if err := m.WriteU32(vm.Add32(row, 4), uint32(width)); err != nil {
				return 0, err
			}
			row = vm.Add32(row, uint32(line+8))
		}
		frame = vm.Add32(frame, uint32(frameBytes+0x14))
	}
	return picture, nil
}

// frameBytes returns the bytes per pixel of a picture frame (ScnVm::FrameBytes).
func (m *Machine) frameBytes(picture uint32, frame int32) int32 {
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil || uint32(frame) >= frames {
		return 3
	}
	ptr, err := m.ReadU32(vm.Add32(picture, uint32(8+4*frame)))
	if err != nil || ptr == 0 {
		return 3
	}
	row, err := m.ReadU32(vm.Add32(ptr, 0x14))
	if err != nil || row == 0 {
		return 3
	}
	code, err := m.ReadI32(row)
	if err != nil {
		return 3
	}
	if code < 0 {
		return 4
	}
	return 3
}

// picturePixel is FUN_00410520.
func (m *Machine) picturePixel(picture uint32, frame, x, y int32, bpp int32) uint32 {
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil || uint32(frame) >= frames {
		return 0
	}
	ptr, err := m.ReadU32(vm.Add32(picture, uint32(8+4*frame)))
	if err != nil || ptr == 0 {
		return 0
	}
	if y < 0 || y > 1<<20 {
		return 0
	}
	row, err := m.ReadU32(vm.Add32(ptr, uint32(0x14+4*y)))
	if err != nil || row == 0 {
		return 0
	}
	return vm.Add32(vm.Add32(row, 8), uint32(x)*uint32(bpp))
}

// fillPicture is ScnVm::FillPicture: a rectangle of one frame gets a colour.
func (m *Machine) fillPicture(picture uint32, frame, x, y, w, h int32, color uint32) error {
	if picture == 0 {
		return nil
	}
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil || uint32(frame) >= frames {
		return nil
	}
	ptr, err := m.ReadU32(vm.Add32(picture, uint32(8+4*frame)))
	if err != nil || ptr == 0 {
		return nil
	}
	bytesPerPixel := m.frameBytes(picture, frame)
	stride, err := m.ReadU32(vm.Add32(ptr, 8))
	if err != nil {
		return err
	}
	height, err := m.ReadU32(vm.Add32(ptr, 4))
	if err != nil {
		return err
	}
	_ = height
	width, err := m.ReadU32(ptr)
	if err != nil {
		return err
	}
	for rowIndex := int32(0); rowIndex < h; rowIndex++ {
		if y+rowIndex < 0 {
			continue
		}
		row, err := m.ReadU32(vm.Add32(ptr, uint32(0x14+4*(y+rowIndex))))
		if err != nil || row == 0 {
			return err
		}
		start := vm.Add32(vm.Add32(row, 8), uint32(x)*uint32(bytesPerPixel))
		for column := int32(0); column < w; column++ {
			at := vm.Add32(start, uint32(column)*uint32(bytesPerPixel))
			if x+column < 0 || x+column >= int32(width) {
				continue
			}
			if bytesPerPixel == 4 {
				if err := m.WriteU32(at, color); err != nil {
					return err
				}
			} else {
				if err := m.WriteByte(at, byte(color>>16)); err != nil {
					return err
				}
				if err := m.WriteByte(vm.Add32(at, 1), byte(color>>24)); err != nil {
					return err
				}
				if err := m.WriteByte(vm.Add32(at, 2), byte(color>>8)); err != nil {
					return err
				}
			}
		}
		_ = stride
	}
	return nil
}

func (m *Machine) registerPicturesSprites() {
	// 04B0 slot, file: load an S25 file into a picture slot.
	m.handlers.registerBase(0x04B0, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		fileAddress, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		file, err := m.ReadString(uint32(fileAddress))
		if err != nil {
			return StatusScriptError, err
		}
		slot := int(slotValue)
		if slot < 0 || slot > m.maxPictureSlot() {
			return StatusScriptError, fmt.Errorf("runtime: picture slot %d", slot)
		}
		if m.pictureOwned[slot] {
			m.releasePicture(slot)
		}
		delete(m.pictures, slot)
		if err := m.WriteU32(PictureAddress(slot), 0); err != nil {
			return StatusScriptError, err
		}
		data, ok := m.ReadScriptFile(file)
		if !ok {
			return StatusScriptError, fmt.Errorf("runtime: cannot read picture %q", file)
		}
		decoded, prepared, err := render.PrepareS25(data)
		if err != nil {
			core.Logf("shiinario: 04B0 picture %q decode failed slot=%d: %v", file, slot, err)
			return StatusScriptError, err
		}
		picture, err := m.AllocateCopy(prepared)
		if err != nil {
			return StatusScriptError, err
		}
		if err := m.relocatePicture(picture); err != nil {
			m.Free(picture)
			return StatusScriptError, err
		}
		if err := m.WriteU32(picture, 0); err != nil {
			m.Free(picture)
			return StatusScriptError, err
		}
		if err := m.WriteU32(PictureAddress(slot), picture); err != nil {
			m.Free(picture)
			return StatusScriptError, err
		}
		m.engineGlobals[0x4C4514] = int32(len(prepared))
		m.fileSizes[picture] = uint32(len(prepared))
		m.pictureOwned[slot] = true
		m.pictures[slot] = decoded
		return StatusOK, nil
	})
	// 04B1 slot: free the slot's picture.
	m.handlers.registerBase(0x04B1, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		slot := int(slotValue)
		if slot < 0 || slot > m.maxPictureSlot() {
			return StatusScriptError, fmt.Errorf("runtime: picture slot %d", slot)
		}
		if m.pictureOwned[slot] {
			m.releasePicture(slot)
		}
		delete(m.pictures, slot)
		_ = m.WriteU32(PictureAddress(slot), 0)
		return StatusOK, nil
	})
	// 00C8 file, address: copy the file into memory the scripts allocated.
	m.handlers.registerBase(0x00C8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		fileAddress, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		file, err := m.ReadString(uint32(fileAddress))
		if err != nil {
			return StatusScriptError, err
		}
		data, ok := m.ReadScriptFile(file)
		if !ok {
			return StatusScriptError, fmt.Errorf("runtime: cannot read file %q", file)
		}
		m.engineGlobals[0x4C4514] = int32(len(data))
		address, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		if err := m.WriteBytes(uint32(address), data); err != nil {
			return StatusScriptError, err
		}
		return StatusOK, nil
	})
	// 00C9 file, v: v = the file loaded into memory. The native >=50ms
	// RoutineTimes sample has no Go counterpart and is not recorded.
	m.handlers.registerBase(0x00C9, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		fileAddress, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		file, err := m.ReadString(uint32(fileAddress))
		if err != nil {
			return StatusScriptError, err
		}
		data, ok := m.ReadScriptFile(file)
		if !ok {
			return StatusScriptError, fmt.Errorf("runtime: cannot read file %q", file)
		}
		m.engineGlobals[0x4C4514] = int32(len(data))
		address, err := m.AllocateCopy(data)
		if err != nil {
			return StatusScriptError, err
		}
		m.fileSizes[address] = uint32(len(data))
		return statusFromError(m.argStore(task, instruction, 1, int32(address)))
	})
	// 04B2 installs an existing picture, relocating its pointers only.
	// The script controls its pixels, so 04B0 predecoding does not apply.
	m.handlers.registerBase(0x04B2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		slot := int(slotValue)
		if slot < 0 || slot > m.maxPictureSlot() {
			return StatusScriptError, fmt.Errorf("runtime: picture slot %d", slot)
		}
		if m.pictureOwned[slot] {
			m.releasePicture(slot)
		}
		pictureValue, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		delete(m.pictures, slot)
		picture := uint32(pictureValue)
		if err := m.WriteU32(PictureAddress(slot), picture); err != nil {
			return StatusScriptError, err
		}
		if picture == 0 {
			m.pictureOwned[slot] = false
			return StatusOK, nil
		}
		if err := m.relocatePicture(picture); err != nil {
			_ = m.WriteU32(PictureAddress(slot), 0)
			return StatusScriptError, err
		}
		length := m.fileSizes[picture]
		if length == 0 {
			length = m.blocks[picture]
		}
		if length > 0 && length <= 1<<31-1 {
			if data, readErr := m.ReadBytes(picture, int32(length)); readErr == nil {
				if decoded, decodeErr := render.DecodeS25Relocated(data, picture); decodeErr == nil {
					m.pictures[slot] = decoded
				}
			}
		}
		_, isBlock := m.blocks[picture]
		m.pictureOwned[slot] = isBlock
		return StatusOK, nil
	})
	// 055A slot, width, height, bytes per pixel, frames: a blank picture.
	m.handlers.registerBase(0x055A, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 5 {
			return StatusScriptError, fmt.Errorf("runtime: 055A lacks arguments")
		}
		values := make([]int32, 5)
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		slot := int(values[0])
		if slot < 0 || slot > m.maxPictureSlot() {
			return StatusScriptError, fmt.Errorf("runtime: picture slot %d", slot)
		}
		if m.pictureOwned[slot] {
			m.releasePicture(slot)
		}
		picture, err := m.createPictureLayout(int(values[1]), int(values[2]), int(values[3]), int(values[4]))
		if err != nil {
			return StatusScriptError, err
		}
		if err := m.WriteU32(PictureAddress(slot), picture); err != nil {
			return StatusScriptError, err
		}
		m.pictureOwned[slot] = true
		m.pictures[slot] = render.CreatePicture(int(values[1]), int(values[2]), int(values[3]), int(values[4]))
		return StatusOK, nil
	})
	// 055B slot, frame, x, y, w, h, colour: fill a rectangle of a raw picture.
	m.handlers.registerBase(0x055B, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 7 {
			return StatusScriptError, fmt.Errorf("runtime: 055B lacks arguments")
		}
		values := make([]int32, 7)
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		picture, _ := m.Picture(int(values[0]))
		if picture == 0 {
			return StatusOK, nil
		}
		if err := m.fillPicture(picture, values[1], values[2], values[3], values[4], values[5], uint32(values[6])); err != nil {
			return StatusScriptError, err
		}
		if decoded, ok := m.pictures[int(values[0])]; ok {
			render.FillPicture(decoded, int(values[1]), int(values[2]), int(values[3]), int(values[4]), int(values[5]), uint32(values[6]))
		}
		return StatusOK, nil
	})
	// 055C slot, surface: a one-frame picture copied from a surface. The copy
	// runs row by row from the surface's pixel block at its pitch, exactly as
	// FUN_00410B70; reading the rows raw keeps the copy correct even when the
	// surface view cannot be materialised for the decoded picture.
	m.handlers.registerBase(0x055C, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		surfaceValue, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		slot := int(slotValue)
		if slot < 0 || slot > m.maxPictureSlot() {
			return StatusScriptError, fmt.Errorf("runtime: picture slot %d", slot)
		}
		surface := int(surfaceValue)
		if surface < 0 || surface >= surfaceCount {
			return StatusScriptError, fmt.Errorf("runtime: 055C surface %d", surface)
		}
		if m.pictureOwned[slot] {
			m.releasePicture(slot)
		}
		field := func(index int) (uint32, error) { return m.SurfaceField(surface, index) }
		width, err := field(7)
		if err != nil {
			return StatusScriptError, err
		}
		height, err := field(8)
		if err != nil {
			return StatusScriptError, err
		}
		pitch, err := field(10)
		if err != nil {
			return StatusScriptError, err
		}
		bits, err := field(9)
		if err != nil {
			return StatusScriptError, err
		}
		pixels, err := field(2)
		if err != nil {
			return StatusScriptError, err
		}
		bytesPerPixel := int(bits >> 3)
		picture, err := m.createPictureLayout(int(width), int(height), bytesPerPixel, 1)
		if err != nil {
			return StatusScriptError, err
		}
		frame, err := m.ReadU32(vm.Add32(picture, 8))
		if err != nil {
			return StatusScriptError, err
		}
		row, err := m.ReadU32(vm.Add32(frame, 0x14))
		if err != nil {
			return StatusScriptError, err
		}
		dst := vm.Add32(row, 8)
		src := pixels
		rowBytes := int32(width) * int32(bytesPerPixel)
		for y := 0; y < int(height); y++ {
			if err := m.MoveMemory(dst, src, rowBytes); err != nil {
				return StatusScriptError, err
			}
			dst = vm.Add32(dst, uint32(rowBytes+8))
			src = vm.Add32(src, pitch)
		}
		if err := m.WriteU32(PictureAddress(slot), picture); err != nil {
			return StatusScriptError, err
		}
		m.pictureOwned[slot] = true
		delete(m.pictures, slot)
		// Decoded view for sprite composition: reuse the surface materialiser's
		// tight-pixel conversion, bounded like a created picture.
		var decoded *render.Picture
		if int64(width)*int64(height) <= 1<<24 {
			decoded = render.CreatePicture(int(width), int(height), bytesPerPixel, 1)
		}
		if decoded != nil {
			if view, viewErr := m.loadSurface(surface); viewErr == nil && view != nil &&
				view.Width == int(width) && view.Height == int(height) && view.BPP == bytesPerPixel {
				tight := make([]byte, int(width)*int(height)*bytesPerPixel)
				for y := 0; y < int(height); y++ {
					copy(tight[y*int(width)*bytesPerPixel:], view.Pix[y*view.Stride:y*view.Stride+int(width)*bytesPerPixel])
				}
				if frame := decoded.Frame(0); frame != nil && frame.SetPixels(tight) == nil {
					m.pictures[slot] = decoded
				}
			}
		}
		return StatusOK, nil
	})
	// 0FD5 slot, frame, x, y, v: v = the address of pixel (x, y).
	m.handlers.registerBase(0x0FD5, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 5 {
			return StatusScriptError, fmt.Errorf("runtime: 0FD5 lacks arguments")
		}
		values := make([]int32, 4)
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		picture, _ := m.Picture(int(values[0]))
		address := uint32(0)
		if picture != 0 {
			address = m.picturePixel(picture, values[1], values[2], values[3], m.frameBytes(picture, values[1]))
		}
		return statusFromError(m.argStore(task, instruction, 4, int32(address)))
	})
	// 0FD4 slot, frame, v: one row's byte count including its 8-byte header.
	m.handlers.registerBase(0x0FD4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		frame, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		picture, _ := m.Picture(int(slotValue))
		count := int32(8)
		if picture != 0 {
			frames, _ := m.ReadU32(vm.Add32(picture, 4))
			if uint32(frame) <= frames {
				if ptr, _ := m.ReadU32(vm.Add32(picture, uint32(8+4*frame))); ptr != 0 {
					width, _ := m.ReadU32(ptr)
					count = int32(width)*m.frameBytes(picture, frame) + 8
				}
			}
		}
		return statusFromError(m.argStore(task, instruction, 2, count))
	})
	// 0560 slot, frame, x, y: set the frame offset; 0561 reads it.
	m.handlers.registerBase(0x0560, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.pictureOffsetOp(task, instruction, true))
	})
	m.handlers.registerBase(0x0561, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.pictureOffsetOp(task, instruction, false))
	})
	// 04C9 slot, frame, v: v = 1 when the picture has that frame.
	m.handlers.registerBase(0x04C9, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		slotValue, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		frame, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		picture, _ := m.Picture(int(slotValue))
		has := int32(0)
		if picture != 0 {
			frames, _ := m.ReadU32(vm.Add32(picture, 4))
			if uint32(frame) < frames {
				if ptr, _ := m.ReadU32(vm.Add32(picture, uint32(8+4*frame))); ptr != 0 {
					has = 1
				}
			}
		}
		if decoded, ok := m.pictures[int(slotValue)]; ok && decoded.Frame(int(frame)) != nil {
			has = 1
		}
		return statusFromError(m.argStore(task, instruction, 2, has))
	})
	// Both handlers use the frame's origin. The old engine returns an
	// inverted rectangle when no frame exists, preserving empty unions.
	m.handlers.registerBase(0x04C8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		rect, err := m.pictureFrameRect(task, instruction)
		if err != nil {
			return StatusScriptError, err
		}
		for i, value := range rect {
			if err := m.argStore(task, instruction, 2+i, value); err != nil {
				return StatusScriptError, err
			}
		}
		return StatusOK, nil
	})
	m.handlers.registerBase(0x04CB, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		rect, err := m.pictureFrameRect(task, instruction)
		if err != nil {
			return StatusScriptError, err
		}
		if err := m.argStore(task, instruction, 2, rect[2]-rect[0]); err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 3, rect[3]-rect[1]))
	})

	// ---- Sprite lists ----

	// 04B8 n: the list the sprite opcodes use.
	m.handlers.registerBase(0x04B8, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.spriteListSet = int(value)
		m.spriteList = m.spriteListSet & (len(m.spriteCounts) - 1)
		return StatusOK, nil
	})
	// 04B7 v: the list number as given.
	m.handlers.registerBase(0x04B7, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, int32(m.spriteListSet)))
	})
	// 04B9 n, v: v = list n's table address.
	m.handlers.registerBase(0x04B9, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		name, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(m.tables[int(name)])))
	})
	// 04BA: empty the list; 04BB n: set its count; 04BC v: get its count.
	m.handlers.registerBase(0x04BA, func(m *Machine, _ *vm.Task, _ *vm.Instruction) (Status, error) {
		m.spriteCounts[m.spriteList] = 0
		return StatusOK, nil
	})
	m.handlers.registerBase(0x04BB, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		value, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.spriteCounts[m.spriteList] = value
		return StatusOK, nil
	})
	m.handlers.registerBase(0x04BC, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.argStore(task, instruction, 0, m.spriteCounts[m.spriteList]))
	})
	// 04BD slot, frame, flags, priority, x, y, a, b: add a sprite entry.
	// The v236a build reads it the v2.34 way (SPRITE234 layout, Raw holds the
	// two flag bytes): native falls back on Raw.size()==2 (Sprites.cpp:1591).
	m.handlers.registerBase(0x04BD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Raw) == 2 {
			return m.addSprite234(task, instruction)
		}
		if len(instruction.Args) < 8 {
			return StatusScriptError, fmt.Errorf("runtime: 04BD lacks arguments")
		}
		var values [8]int32
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		return statusFromError(m.appendSprite(values))
	})
	// 04BD (v<236, SPRITE234): picture, frame, flags, priority, x, y, word 6
	// [, alpha] [, r, g, b]. The decoder has already resolved the operand
	// count from the flags (Raw[0]/Raw[1]); the alpha is ORed into the flags
	// and the tint is r | g<<8 | b<<16 (ScnVm.Engine234.cpp AddSprite234).
	m.RegisterForVersionRange(0, 235, 0x04BD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return m.addSprite234(task, instruction)
	})

	// 04C4 n: draw the current list into surface n.
	m.handlers.registerBase(0x04C4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		return statusFromError(m.composeSpriteList(int(index), nil))
	})
	// 04C5 n, l, t, r, b: draw the list clipped to a rectangle.
	m.handlers.registerBase(0x04C5, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 5 {
			return StatusScriptError, fmt.Errorf("runtime: 04C5 lacks arguments")
		}
		values := make([]int32, 5)
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		clip := render.RectOf(int(values[1]), int(values[2]), int(values[3]-values[1]), int(values[4]-values[2]))
		return statusFromError(m.composeSpriteList(int(values[0]), &clip))
	})
	// 04C7 x, y, v: v = word 6 of the list entry with a visible pixel at
	// (x, y), -1 for none (shown or not; a missing picture ends the search).
	m.handlers.registerBase(0x04C7, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		x, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		y, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		sprites, err := m.currentSpriteList()
		if err != nil {
			return StatusScriptError, err
		}
		hit := render.HitAt(sprites, int(x), int(y))
		return statusFromError(m.argStore(task, instruction, 2, int32(hit)))
	})
	// 04D3 v / 04D4 v: engine settings 0x4880B0 / 0x4880B4 (the paint slots).
	m.handlers.registerBase(0x04D3, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.setEngineGlobalOp(task, instruction, 0x4880B0))
	})
	m.handlers.registerBase(0x04D4, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.setEngineGlobalOp(task, instruction, 0x4880B4))
	})
	// 051E dst, x, y, w, h, src, sx, sy, sw, sh, rop: StretchBlt; rop<0 is the
	// engine's own nearest-pixel stretch, 0xCC0020 (SRCCOPY) a copy. Any
	// other rop is a script error, before any presentation.
	m.handlers.registerBase(0x051E, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		var v [11]int32
		for i := range v {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			v[i] = value
		}
		if v[10] >= 0 && v[10] != 0xCC0020 {
			return StatusScriptError, fmt.Errorf("runtime: 051E rop %08X", uint32(v[10]))
		}
		dst, err := m.loadSurface(int(v[0]))
		if err != nil {
			return StatusScriptError, err
		}
		src, err := m.loadSurface(int(v[5]))
		if err != nil {
			return StatusScriptError, err
		}
		if dst != nil && src != nil {
			dstRect := render.RectOf(int(v[1]), int(v[2]), int(v[3]), int(v[4]))
			srcRect := render.RectOf(int(v[6]), int(v[7]), int(v[8]), int(v[9]))
			commitText := m.TrackSurfaceTextCopy(int(v[0]), int(v[5]), dstRect, srcRect)
			if v[10] < 0 {
				render.SoftStretch(dst, dstRect, src, srcRect)
			} else {
				render.StretchCopy(dst, dstRect, src, srcRect)
			}
			if err := m.storeSurface(int(v[0]), dst); err != nil {
				return StatusScriptError, err
			}
			if commitText != nil {
				commitText()
			}
		}
		if v[0] == m.displaySurface() {
			if m.OldEngine() || m.Version() >= 249 {
				m.InvalidateRect(windowBltRect(v[1], v[2], v[3], v[4]))
			}
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	// 04E2 dst, x, y, w, h, src, sx, sy: copy a rectangle between surfaces,
	// clipped to the destination only (FUN_00417900). Done on the raw pixel
	// blocks because the native copy reads past the source rectangle's end
	// and moves the source's bytes-per-pixel count, neither of which the
	// surface Blit (source-clipped, converting) reproduces.
	m.handlers.registerBase(0x04E2, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		var v [8]int32
		for i := range v {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			v[i] = value
		}
		dstSurface, srcSurface := int(v[0]), int(v[5])
		l, t := v[1], v[2]
		r, b := l+v[3], t+v[4]
		sx, sy := v[6], v[7]
		dwU, err := m.SurfaceField(dstSurface, 7)
		if err != nil {
			return StatusScriptError, err
		}
		dhU, err := m.SurfaceField(dstSurface, 8)
		if err != nil {
			return StatusScriptError, err
		}
		dw, dh := int32(dwU), int32(dhU)
		if dw < l || dh < t {
			return StatusOK, nil
		}
		if l < 0 {
			if r < 1 {
				return StatusOK, nil
			}
			sx -= l
			l = 0
		}
		if t < 0 {
			if b < 1 {
				return StatusOK, nil
			}
			sy -= t
			t = 0
		}
		if r > dw {
			r = dw
		}
		if b > dh {
			b = dh
		}
		width, rows := r-l, b-t
		if width == 0 || rows == 0 {
			return StatusOK, nil
		}
		srcBits, err := m.SurfaceField(srcSurface, 9)
		if err != nil {
			return StatusScriptError, err
		}
		srcPitch, err := m.SurfaceField(srcSurface, 10)
		if err != nil {
			return StatusScriptError, err
		}
		dstPitch, err := m.SurfaceField(dstSurface, 10)
		if err != nil {
			return StatusScriptError, err
		}
		dstBits, err := m.SurfaceField(dstSurface, 9)
		if err != nil {
			return StatusScriptError, err
		}
		srcPixels, err := m.SurfaceField(srcSurface, 2)
		if err != nil {
			return StatusScriptError, err
		}
		dstPixels, err := m.SurfaceField(dstSurface, 2)
		if err != nil {
			return StatusScriptError, err
		}
		srcBytes := srcBits >> 3
		srcAt := vm.Add32(srcPixels, vm.Add32(uint32(sy)*srcPitch, uint32(sx)*srcBytes))
		dstAt := vm.Add32(dstPixels, vm.Add32(uint32(t)*dstPitch, uint32(l)*(dstBits>>3)))
		dstRect := render.Rect{L: int(l), T: int(t), R: int(r), B: int(b)}
		srcRect := render.RectOf(int(sx), int(sy), int(width), int(rows))
		commitText := m.TrackSurfaceTextCopy(dstSurface, srcSurface, dstRect, srcRect)
		count := int32(srcBytes * uint32(width))
		for rows > 0 {
			if err := m.MoveMemory(dstAt, srcAt, count); err != nil {
				return StatusScriptError, err
			}
			srcAt = vm.Add32(srcAt, srcPitch)
			dstAt = vm.Add32(dstAt, dstPitch)
			rows--
		}
		if commitText != nil {
			commitText()
		}
		if v[0] == m.displaySurface() {
			m.InvalidateRect(dstRect)
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	m.registerLayers()
}

// addSprite234 is the <236 (and v236a-fallback) 04BD body; see the
// registration comment above for the argument layout.
func (m *Machine) addSprite234(task *vm.Task, instruction *vm.Instruction) (Status, error) {
	{
		if len(instruction.Args) < 7 || len(instruction.Raw) < 2 {
			return StatusScriptError, fmt.Errorf("runtime: 04BD (pre-236) lacks sprite234 arguments")
		}
		var values [8]int32
		for i := range values[:7] {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		next := 7
		var tint int32
		if instruction.Raw[0] != 0 {
			alpha, err := m.argValue(task, instruction, next)
			if err != nil {
				return StatusScriptError, err
			}
			values[2] |= alpha
			next++
		}
		if instruction.Raw[1] != 0 {
			r, err := m.argValue(task, instruction, next)
			if err != nil {
				return StatusScriptError, err
			}
			g, err := m.argValue(task, instruction, next+1)
			if err != nil {
				return StatusScriptError, err
			}
			b, err := m.argValue(task, instruction, next+2)
			if err != nil {
				return StatusScriptError, err
			}
			tint = (r & 0xFF) | (g&0xFF)<<8 | (b&0xFF)<<16
		}
		values[7] = tint
		return statusFromError(m.appendSprite(values))
	}
}

// pictureOffsetOp reads or writes a frame's offset.
func (m *Machine) pictureOffsetOp(task *vm.Task, instruction *vm.Instruction, set bool) error {
	slotValue, err := m.argValue(task, instruction, 0)
	if err != nil {
		return err
	}
	frame, err := m.argValue(task, instruction, 1)
	if err != nil {
		return err
	}
	picture, _ := m.Picture(int(slotValue))
	x, y := int32(0), int32(0)
	if picture != 0 {
		frames, _ := m.ReadU32(vm.Add32(picture, 4))
		if uint32(frame) <= frames {
			if ptr, _ := m.ReadU32(vm.Add32(picture, uint32(8+4*frame))); ptr != 0 {
				if set {
					x, err = m.argValue(task, instruction, 2)
					if err != nil {
						return err
					}
					y, err = m.argValue(task, instruction, 3)
					if err != nil {
						return err
					}
					if err := m.WriteU32(vm.Add32(ptr, 8), uint32(x)); err != nil {
						return err
					}
					return m.WriteU32(vm.Add32(ptr, 0xC), uint32(y))
				}
				x, _ = m.ReadI32(vm.Add32(ptr, 8))
				y, _ = m.ReadI32(vm.Add32(ptr, 0xC))
			}
		}
	}
	if err := m.argStore(task, instruction, 2, x); err != nil {
		return err
	}
	return m.argStore(task, instruction, 3, y)
}

func (m *Machine) pictureFrameRect(task *vm.Task, instruction *vm.Instruction) ([4]int32, error) {
	var rect [4]int32
	slot, err := m.argValue(task, instruction, 0)
	if err != nil {
		return rect, err
	}
	frame, err := m.argValue(task, instruction, 1)
	if err != nil {
		return rect, err
	}
	picture, err := m.Picture(int(slot))
	if err != nil {
		return rect, err
	}
	if picture != 0 {
		frames, _ := m.ReadU32(vm.Add32(picture, 4))
		if uint32(frame) < frames {
			ptr, _ := m.ReadU32(vm.Add32(picture, 8+4*uint32(frame)))
			if ptr != 0 {
				x, _ := m.ReadI32(vm.Add32(ptr, 8))
				y, _ := m.ReadI32(vm.Add32(ptr, 12))
				w, _ := m.ReadI32(ptr)
				h, _ := m.ReadI32(vm.Add32(ptr, 4))
				return [4]int32{x, y, x + w, y + h}, nil
			}
		}
	}
	if m.version <= 245 {
		return [4]int32{0x10000000, 0x10000000, -0x10000000, -0x10000000}, nil
	}
	return rect, fmt.Errorf("runtime: picture %d has no frame %d", slot, frame)
}

const spriteEntrySize = 32

func (m *Machine) appendSprite(values [8]int32) error {
	list := m.spriteList
	var entry [spriteEntrySize]byte
	for i, v := range values {
		binary.LittleEndian.PutUint32(entry[i*4:], uint32(v))
	}
	address := vm.Add32(m.tables[list], uint32(m.spriteCounts[list])*spriteEntrySize)
	if err := m.WriteBytes(address, entry[:]); err != nil {
		return err
	}
	m.spriteCounts[list]++
	return nil
}

// 04B9 gives scripts direct access to these records. Decode them at use
// time so edits through the returned address affect drawing and hit tests.
func (m *Machine) currentSpriteList() ([]render.Sprite, error) {
	count := int(m.spriteCounts[m.spriteList])
	if count <= 0 {
		clear(m.spriteScratch)
		m.spriteScratch = m.spriteScratch[:0]
		return m.spriteScratch, nil
	}
	if count > 0x10000 {
		return nil, fmt.Errorf("runtime: invalid sprite count %d", count)
	}
	address := m.tables[m.spriteList]
	length := count * spriteEntrySize
	data, err := m.space.Block(address, length)
	if err != nil {
		data, err = m.ReadBytes(address, int32(length))
		if err != nil {
			return nil, err
		}
	}
	if count > cap(m.spriteScratch) {
		m.spriteScratch = make([]render.Sprite, count)
	} else {
		if count < len(m.spriteScratch) {
			clear(m.spriteScratch[count:])
		}
		m.spriteScratch = m.spriteScratch[:count]
	}
	for i := range m.spriteScratch {
		entry := data[i*spriteEntrySize:]
		slot := int(int32(binary.LittleEndian.Uint32(entry)))
		m.spriteScratch[i] = render.Sprite{
			Picture:  m.pictures[slot],
			Frame:    int(int32(binary.LittleEndian.Uint32(entry[4:]))),
			Flags:    binary.LittleEndian.Uint32(entry[8:]),
			Priority: binary.LittleEndian.Uint32(entry[12:]),
			X:        int(int32(binary.LittleEndian.Uint32(entry[16:]))),
			Y:        int(int32(binary.LittleEndian.Uint32(entry[20:]))),
			Value:    int(int32(binary.LittleEndian.Uint32(entry[24:]))),
			Tint:     binary.LittleEndian.Uint32(entry[28:]),
		}
	}
	return m.spriteScratch, nil
}

// composeSpriteList updates the target surface. The scripts control when
// the window reads those pixels via the presentation opcodes.
func (m *Machine) composeSpriteList(index int, clip *render.Rect) error {
	surface, err := m.loadSurface(index)
	if err != nil {
		return err
	}
	if surface == nil {
		return nil
	}
	sprites, err := m.currentSpriteList()
	if err != nil {
		return err
	}
	if len(sprites) > cap(m.spriteOrder) {
		m.spriteOrder = make([]int, len(sprites))
	}
	if err := render.Compose(surface, sprites, clip, m.spriteOrder); err != nil {
		return err
	}
	return m.storeSurface(index, surface)
}
