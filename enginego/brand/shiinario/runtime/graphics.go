package runtime

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/vm"
)

// Surface descriptors live at 0x08000000 + index*0x2C and keep the executable's
// layout so scripts can read them. Pixels live in the script heap at [2]. The
// render package owns CPU BGR/BGRA composition; this file is the bridge: it
// materialises a descriptor into render.Surface, runs the render helper, and
// writes the pixels back so script memory stays authoritative.

// SurfaceAddress returns the descriptor address of a numbered surface.
func SurfaceAddress(index int) uint32 {
	return vm.Add32(surfaceRegion, uint32(index)*surfaceSize)
}

// SurfaceField returns one dword of a surface descriptor (field 2 is the pixel
// address, 7 width, 8 height, 9 bits per pixel, 10 pitch).
func (m *Machine) SurfaceField(index, field int) (uint32, error) {
	if index < 0 || index >= surfaceCount || field < 0 || field >= 11 {
		return 0, fmt.Errorf("runtime: surface %d field %d", index, field)
	}
	return m.ReadU32(vm.Add32(SurfaceAddress(index), uint32(field)*4))
}

// CreateSurface ports ScnVm::CreateSurface: it drops the old pixels, allocates
// a fresh zeroed heap block, and writes the full descriptor.
func (m *Machine) CreateSurface(index, width, height, bpp, flags int) error {
	if index < 0 || index >= surfaceCount || width <= 0 || height <= 0 || width > 1<<20 || height > 1<<20 || (bpp != 24 && bpp != 32) {
		return fmt.Errorf("runtime: invalid surface %d (%dx%d, %d bpp)", index, width, height, bpp)
	}
	bytesPerPixel := bpp >> 3
	pitch64 := int64(width) * int64(bytesPerPixel)
	size64 := pitch64 * int64(height)
	if pitch64 > 1<<20 || size64 <= 0 || size64 > 1<<30 || size64 > 1<<31-1 {
		return fmt.Errorf("runtime: surface %d allocation is too large (%dx%d, %d bpp)", index, width, height, bpp)
	}
	descriptor := SurfaceAddress(index)
	if old, err := m.ReadU32(vm.Add32(descriptor, 8)); err == nil && old != 0 {
		m.Free(old)
	}
	pitch := int(pitch64)
	pixels, err := m.Allocate(int32(size64))
	if err != nil {
		return err
	}
	for field := 0; field < 11; field++ {
		if err := m.WriteU32(vm.Add32(descriptor, uint32(field)*4), 0); err != nil {
			return err
		}
	}
	write := func(field int, value uint32) error {
		return m.WriteU32(vm.Add32(descriptor, uint32(field)*4), value)
	}
	if err := write(0, uint32(0x00020000+index)); err != nil {
		return err
	}
	if err := write(1, uint32(0x00030000+index)); err != nil {
		return err
	}
	if err := write(2, pixels); err != nil {
		return err
	}
	if err := write(5, uint32(flags)|2); err != nil {
		return err
	}
	if err := write(7, uint32(width)); err != nil {
		return err
	}
	if err := write(8, uint32(height)); err != nil {
		return err
	}
	if err := write(9, uint32(bpp)); err != nil {
		return err
	}
	if err := write(10, uint32(pitch)); err != nil {
		return err
	}
	delete(m.surfaceText, index)
	return nil
}

// FreeSurface releases a surface's pixels and clears its handles, mirroring
// ScnVm::FreeSurface's descriptor writes.
func (m *Machine) FreeSurface(index int) {
	if index < 0 || index >= surfaceCount {
		return
	}
	descriptor := SurfaceAddress(index)
	if pixels, err := m.ReadU32(vm.Add32(descriptor, 8)); err == nil && pixels != 0 {
		m.Free(pixels)
	}
	for _, field := range []int{20, 4, 0, 8, 12} {
		_ = m.WriteU32(vm.Add32(descriptor, uint32(field)), 0)
	}
	delete(m.surfaceText, index)
}

// loadSurface materialises a descriptor into a render.Surface. It reads pixels
// from script memory every call because scripts may write them directly with
// memory opcodes. Read directly into the render buffer to avoid a second pixel copy.
func (m *Machine) loadSurface(index int) (*render.Surface, error) {
	if index < 0 || index >= surfaceCount {
		return nil, fmt.Errorf("runtime: surface %d", index)
	}
	descriptor := SurfaceAddress(index)
	pixels, err := m.ReadU32(vm.Add32(descriptor, 8))
	if err != nil {
		return nil, err
	}
	if pixels == 0 {
		return nil, nil
	}
	width, err := m.ReadU32(vm.Add32(descriptor, 28))
	if err != nil {
		return nil, err
	}
	height, err := m.ReadU32(vm.Add32(descriptor, 32))
	if err != nil {
		return nil, err
	}
	bits, err := m.ReadU32(vm.Add32(descriptor, 36))
	if err != nil {
		return nil, err
	}
	pitch, err := m.ReadU32(vm.Add32(descriptor, 40))
	if err != nil {
		return nil, err
	}
	if width == 0 || height == 0 || width > 1<<20 || height > 1<<20 || pitch > 1<<20 || (bits != 24 && bits != 32) {
		return nil, nil
	}
	bpp := int(bits) >> 3
	rowBytes := int(width) * bpp
	if int(pitch) < rowBytes || int64(height) > (int64(1<<30)/int64(pitch)) {
		return nil, fmt.Errorf("runtime: surface %d has a bad pitch", index)
	}
	surface := render.NewSurfaceStride(int(width), int(height), bpp, int(pitch))
	m.space.ReadInto(pixels, surface.Pix)
	return surface, nil
}

// storeSurface copies a render.Surface's pixels back to its heap block.
func (m *Machine) storeSurface(index int, surface *render.Surface) error {
	if surface == nil {
		return nil
	}
	pixels, err := m.ReadU32(vm.Add32(SurfaceAddress(index), 8))
	if err != nil {
		return err
	}
	if pixels == 0 {
		return nil
	}
	return m.WriteBytes(pixels, surface.Pix)
}

// invalidateSurfaceCache drops host-side graphics state after a snapshot restore.
func (m *Machine) invalidateSurfaceCache() {
	m.pictures = make(map[int]*render.Picture)
	m.pictureOwned = make(map[int]bool)
	clear(m.spriteScratch)
	m.spriteScratch = m.spriteScratch[:0]
	m.pagesMade = false
	clear(m.surfaceText)
	m.windowText = nil
	m.windowTextChanged = true
	m.InvalidateWindow()
}

// makePages ports ScnVm::MakePages: before the first frame the first Vram
// surfaces exist at the window size (surface 0 shown, 1 composed; negative
// Vram creates none, exactly as the native loop).
func (m *Machine) makePages() {
	if m.pagesMade {
		return
	}
	m.pagesMade = true
	pages := m.cfg.VramPages
	if pages < 0 {
		pages = 0
	}
	if pages > 1024 {
		pages = 1024
	}
	for index := 0; index < pages; index++ {
		pixels, err := m.SurfaceField(index, 2)
		if err == nil && pixels == 0 {
			if err := m.CreateSurface(index, m.cfg.ScreenWidth, m.cfg.ScreenHeight, m.cfg.Bpp, 0); err != nil {
				// A page that does not fit is reported the next time an
				// opcode touches it; NewMachine cannot fail RunFrame for it.
				if m.ScriptErrorPassed != nil {
					m.ScriptErrorPassed(err.Error())
				}
			}
		}
	}
}

func (m *Machine) registerGraphics() {
	// 0546 n: surface n the size of the window; bits 30-31 of a negative n are
	// flags.
	m.handlers.registerBase(0x0546, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		raw, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		flags := 0
		index := int(raw)
		if raw < 0 {
			flags = int(uint32(raw) & 0xC0000000)
			index = int(uint32(raw) & 0x3FFFFFFF)
		}
		if index < 0 || index >= surfaceCount {
			return StatusScriptError, fmt.Errorf("runtime: 0546 surface %d", index)
		}
		return statusFromError(m.CreateSurface(index, m.cfg.ScreenWidth, m.cfg.ScreenHeight, m.cfg.Bpp, flags))
	})
	// 0548 n, w, h, bpp, flags: a surface of that size.
	m.handlers.registerBase(0x0548, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 5 {
			return StatusScriptError, fmt.Errorf("runtime: 0548 lacks arguments")
		}
		values := make([]int, 5)
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = int(value)
		}
		return statusFromError(m.CreateSurface(values[0], values[1], values[2], values[3], values[4]))
	})
	// 0547 n: free surface n when it was made.
	m.handlers.registerBase(0x0547, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if index >= 0 && index < surfaceCount {
			flags, err := m.SurfaceField(int(index), 5)
			if err == nil && flags&2 != 0 {
				m.FreeSurface(int(index))
			}
		}
		return StatusOK, nil
	})
	// 0528 n, v: v = surface n's pixel address.
	m.handlers.registerBase(0x0528, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		var pixels uint32
		if index >= 0 && index < surfaceCount {
			pixels, _ = m.SurfaceField(int(index), 2)
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(pixels)))
	})
	// 0529 n, v: v = surface n's device context (-1 is the window's).
	m.handlers.registerBase(0x0529, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		var dc uint32
		if index == -1 {
			dc = 0x00040001
		} else if index >= 0 && index < surfaceCount {
			dc, _ = m.SurfaceField(int(index), 1)
		}
		return statusFromError(m.argStore(task, instruction, 1, int32(dc)))
	})
	// 04CE n: surface n black; n == 0 presents the screen again.
	m.handlers.registerBase(0x04CE, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		if index < 0 || index >= surfaceCount {
			return StatusOK, nil
		}
		pixels, _ := m.SurfaceField(int(index), 2)
		width, _ := m.SurfaceField(int(index), 7)
		height, _ := m.SurfaceField(int(index), 8)
		bits, _ := m.SurfaceField(int(index), 9)
		if pixels == 0 {
			return StatusOK, nil
		}
		size := int32(width) * int32(height) * int32(bits>>3)
		if err := m.FillMemory(pixels, size, 0); err != nil {
			return StatusScriptError, err
		}
		delete(m.surfaceText, int(index))
		if index == 0 {
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	// 0500 level: surface 0 = surface 1 at brightness 0-255.
	m.handlers.registerBase(0x0500, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		level, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		m.engineGlobals[0x4880D8] = level
		if level == 0x100 || level == m.screenLevel {
			return StatusOK, nil
		}
		m.screenLevel = level
		dst, err := m.loadSurface(0)
		if err != nil {
			return StatusScriptError, err
		}
		src, err := m.loadSurface(1)
		if err != nil {
			return StatusScriptError, err
		}
		if dst != nil && src != nil {
			if !render.ShowAtLevel(dst, src, int(level)) {
				return StatusOK, nil
			}
			if err := m.storeSurface(0, dst); err != nil {
				return StatusScriptError, err
			}
		}
		return StatusOK, nil
	})
	// 04C6 n, show: surface 0 = surface n at the last brightness; show
	// invalidates the window and presents.
	m.handlers.registerBase(0x04C6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		index, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		present, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		if index != 0 {
			level := m.EngineGlobalOr(0x4880D8, 0x100)
			m.screenLevel = -1
			if level != 0x100 && level != -1 {
				m.screenLevel = level
				dst, err := m.loadSurface(0)
				if err != nil {
					return StatusScriptError, err
				}
				src, err := m.loadSurface(int(index))
				if err != nil {
					return StatusScriptError, err
				}
				if dst != nil && src != nil && render.ShowAtLevel(dst, src, int(level)) {
					if err := m.storeSurface(0, dst); err != nil {
						return StatusScriptError, err
					}
				}
			}
		}
		if present != 0 {
			m.InvalidateWindow()
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	// 04F6 dst, x, y, A, ax, ay, B, bx, by, w, h, a, b: weighted blend of two
	// surfaces; B with bit 31 is a grey level.
	m.handlers.registerBase(0x04F6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 13 {
			return StatusScriptError, fmt.Errorf("runtime: 04F6 lacks arguments")
		}
		v := make([]int32, 13)
		for i := range v {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			v[i] = value
		}
		dstIndex := int(v[0])
		dst, err := m.loadSurface(dstIndex)
		if err != nil {
			return StatusScriptError, err
		}
		if dst == nil {
			return StatusOK, nil
		}
		l, t := int(v[1]), int(v[2])
		aIndex := int(v[3])
		ax, ay := int(v[4]), int(v[5])
		bIndex := int(v[6])
		bx, by := int(v[7]), int(v[8])
		width, height := int(v[9]), int(v[10])
		right, bottom := l+width, t+height
		if l >= dst.Width || t >= dst.Height {
			return StatusOK, nil
		}
		if l < 0 {
			if right < 1 {
				return StatusOK, nil
			}
			ax -= l
			bx -= l
			l = 0
		}
		if t < 0 {
			if bottom < 1 {
				return StatusOK, nil
			}
			ay -= t
			by -= t
			t = 0
		}
		if right > dst.Width {
			right = dst.Width
		}
		if bottom > dst.Height {
			bottom = dst.Height
		}
		width = right - l
		height = bottom - t
		if width <= 0 || height <= 0 {
			return StatusOK, nil
		}
		aSurface, err := m.loadSurface(aIndex)
		if err != nil {
			return StatusScriptError, err
		}
		if aSurface == nil {
			return StatusOK, nil
		}
		dstRect := render.RectOf(l, t, width, height)
		aRect := render.RectOf(ax, ay, width, height)
		if v[6] < 0 {
			level := int(uint32(v[6]) & 0xFF)
			render.BlendRowsLevel(dst, dstRect, aSurface, aRect, level, int(v[11]), int(v[12]))
		} else {
			bSurface, err := m.loadSurface(bIndex)
			if err != nil {
				return StatusScriptError, err
			}
			if bSurface != nil {
				bRect := render.RectOf(bx, by, width, height)
				render.BlendRows(dst, dstRect, aSurface, aRect, bSurface, bRect, int(v[11]), int(v[12]))
			}
		}
		if err := m.storeSurface(dstIndex, dst); err != nil {
			return StatusScriptError, err
		}
		if dstIndex == int(m.displaySurface()) {
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	// 0568 dst, A, B, rule, t: a rule transition between surfaces.
	m.handlers.registerBase(0x0568, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		if len(instruction.Args) < 5 {
			return StatusScriptError, fmt.Errorf("runtime: 0568 lacks arguments")
		}
		values := make([]int32, 5)
		for i := range values {
			value, err := m.argValue(task, instruction, i)
			if err != nil {
				return StatusScriptError, err
			}
			values[i] = value
		}
		dstIndex := int(values[0])
		dst, err := m.loadSurface(dstIndex)
		if err != nil {
			return StatusScriptError, err
		}
		aSurface, err := m.loadSurface(int(values[1]))
		if err != nil {
			return StatusScriptError, err
		}
		rule, err := m.loadSurface(int(values[3]))
		if err != nil {
			return StatusScriptError, err
		}
		var bSurface *render.Surface
		if values[2] != -1 {
			bSurface, err = m.loadSurface(int(values[2]))
			if err != nil {
				return StatusScriptError, err
			}
		}
		t := uint32(values[4])
		if t&0x3FFFFFFF > 0x200 {
			t = (t & 0x3FFFF000) + 0x200
		}
		if dst != nil && aSurface != nil && rule != nil {
			render.RuleBlend(dst, rule, aSurface, bSurface, int(t))
			if err := m.storeSurface(dstIndex, dst); err != nil {
				return StatusScriptError, err
			}
		}
		if dstIndex == int(m.displaySurface()) {
			m.InvalidateWindow()
			m.ShowFrame()
		}
		return StatusOK, nil
	})
	// 04B5 n, count: allocate a table of count (default 1024) 32-byte entries.
	m.handlers.registerBase(0x04B5, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		name, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		count, err := m.argValue(task, instruction, 1)
		if err != nil {
			return StatusScriptError, err
		}
		if count == 0 {
			count = 0x400
		}
		address, err := m.Allocate(int32(uint32(count) << 5))
		if err != nil {
			return StatusScriptError, err
		}
		m.tables[int(name)] = address
		return StatusOK, nil
	})
	// 04B6 n: drop the table reference.
	m.handlers.registerBase(0x04B6, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		name, err := m.argValue(task, instruction, 0)
		if err != nil {
			return StatusScriptError, err
		}
		delete(m.tables, int(name))
		return StatusOK, nil
	})
	// 00DD / 00DF: mount / unmount an archive. The host owns archives; this
	// forwards when it implements ArchiveMounter.
	m.handlers.registerBase(0x00DD, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.mountArchiveOp(task, instruction, true))
	})
	m.handlers.registerBase(0x00DF, func(m *Machine, task *vm.Task, instruction *vm.Instruction) (Status, error) {
		return statusFromError(m.mountArchiveOp(task, instruction, false))
	})
	// 0A8D: detach IME — the native handler is a bare return 0 (no IME on the
	// host side); register it so scripts using it don't fault.
	m.handlers.registerBase(0x0A8D, func(*Machine, *vm.Task, *vm.Instruction) (Status, error) {
		return StatusOK, nil
	})
}

// mountArchiveOp forwards 00DD/00DF to an optional ArchiveMounter host.
func (m *Machine) mountArchiveOp(task *vm.Task, instruction *vm.Instruction, mount bool) error {
	nameAddress, err := m.argValue(task, instruction, 0)
	if err != nil {
		return err
	}
	name, err := m.ReadString(uint32(nameAddress))
	if err != nil {
		return err
	}
	if mounter, ok := m.host.(ArchiveMounter); ok {
		mounter.MountArchive(name, mount)
	}
	return nil
}

// Surface returns a fresh view of a numbered surface, reading its descriptor
// and pixels from script memory. Graphics family packages use it to draw with
// render helpers and then call StoreSurface.
func (m *Machine) Surface(index int) (*render.Surface, error) { return m.loadSurface(index) }

// StoreSurface writes a rendered surface's pixels back to its heap block so
// memory-reading script opcodes observe the same bytes.
func (m *Machine) StoreSurface(index int, surface *render.Surface) error {
	return m.storeSurface(index, surface)
}

// DisplaySurface returns the engine global naming the surface presented to
// the window.
func (m *Machine) DisplaySurface() int32 { return m.displaySurface() }
