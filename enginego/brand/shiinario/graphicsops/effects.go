package graphicsops

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

func registerEffects(m *runtime.Machine, s *state) {
	// 04D8 n, x, y, w, h, r, g, b: fill a surface rectangle.
	registerIfMissing(m, 0x04D8, handler(0x04D8, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		v, err := values(m, task, instruction, 8)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		index := v[0]
		width32, err := m.SurfaceField(int(index), 7)
		if index < 0 || err != nil {
			return runtime.StatusOK, nil
		}
		height32, err := m.SurfaceField(int(index), 8)
		if err != nil {
			return runtime.StatusOK, nil
		}
		r := render.Rect{L: int(v[1]), T: int(v[2]), R: int(v[1] + v[3]), B: int(v[2] + v[4])}
		if !clipRect(&r, int(width32), int(height32)) || r.IsEmpty() {
			return runtime.StatusOK, nil
		}
		dst, err := m.Surface(int(index))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if dst == nil {
			return runtime.StatusOK, nil
		}
		color := uint32(v[5]&0xFF) | uint32(v[6]&0xFF)<<8 | uint32(v[7]&0xFF)<<16
		render.FillSurface(dst, r, color)
		if err := finishSurface(m, index, dst, r); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	}))

	// 04FB / 04FC dst, x, y, w, h, src, sx, sy, a: add or subtract a source
	// rectangle scaled by a / 256.
	registerIfMissing(m, 0x04FB, handler(0x04FB, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return addSubtractOp(m, task, instruction, true)
	}))
	registerIfMissing(m, 0x04FC, handler(0x04FC, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		return addSubtractOp(m, task, instruction, false)
	}))

	// 055F slot, frame, x, y, w, h, source slot, frame, sx, sy: a rectangle
	// from one picture frame to another.
	registerIfMissing(m, 0x055F, handler(0x055F, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		v, err := values(m, task, instruction, 10)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return statusFromErr(pictureToPicture(m, v))
	}))

	// 0564 dst, x, y, w, h, src, sx, sy, size: mosaic.
	registerIfMissing(m, 0x0564, handler(0x0564, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		v, err := values(m, task, instruction, 9)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		dst, _, _, err := checkSurface(m, v[0])
		if err != nil || dst == nil {
			return statusFromErr(err)
		}
		src, _, _, err := checkSurface(m, v[5])
		if err != nil || src == nil {
			return statusFromErr(err)
		}
		dstRect := render.RectOf(int(v[1]), int(v[2]), int(v[3]), int(v[4]))
		srcRect := render.RectOf(int(v[6]), int(v[7]), int(v[3]), int(v[4]))
		render.Mosaic(dst, dstRect, src, srcRect, int(v[8]))
		if err := finishSurface(m, v[0], dst, dstRect); err != nil {
			return runtime.StatusScriptError, err
		}
		if v[0] == m.DisplaySurface() {
			m.InvalidateRect(dstRect)
		}
		return runtime.StatusOK, nil
	}))

	// 0566 dst, x, y, w, h, src, sx, sy, phase, step, height, flags: wave.
	registerIfMissing(m, 0x0566, handler(0x0566, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		v, err := values(m, task, instruction, 12)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		dst, _, _, err := checkSurface(m, v[0])
		if err != nil || dst == nil {
			return statusFromErr(err)
		}
		src, _, _, err := checkSurface(m, v[5])
		if err != nil || src == nil {
			return statusFromErr(err)
		}
		dstRect := render.RectOf(int(v[1]), int(v[2]), int(v[3]), int(v[4]))
		srcRect := render.RectOf(int(v[6]), int(v[7]), int(v[3]), int(v[4]))
		render.Wave(dst, dstRect, src, srcRect, int(v[8]), int(v[9]), int(v[10]), int(v[11]))
		if err := finishSurface(m, v[0], dst, dstRect); err != nil {
			return runtime.StatusScriptError, err
		}
		if v[0] == m.DisplaySurface() {
			m.InvalidateRect(dstRect)
		}
		return runtime.StatusOK, nil
	}))

	// 056C dst, src, phase, frequency, height: circular ripples.
	registerIfMissing(m, 0x056C, handler(0x056C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		v, err := values(m, task, instruction, 5)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		dst, _, _, err := checkSurface(m, v[0])
		if err != nil || dst == nil {
			return statusFromErr(err)
		}
		src, _, _, err := checkSurface(m, v[1])
		if err != nil || src == nil {
			return statusFromErr(err)
		}
		render.Ripple(dst, src, int(v[2]), int(v[3]), int(v[4]), &s.rippleWork)
		if err := finishSurface(m, v[0], dst, render.RectOf(0, 0, dst.Width, dst.Height)); err != nil {
			return runtime.StatusScriptError, err
		}
		if v[0] == m.DisplaySurface() {
			m.InvalidateRect(render.RectOf(0, 0, dst.Width, dst.Height))
		}
		return runtime.StatusOK, nil
	}))

	// 0574: a 32-bit picture frame rotated and zoomed into another.
	registerIfMissing(m, 0x0574, handler(0x0574, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		v, err := values(m, task, instruction, 19)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		return statusFromErr(rotateZoom(m, v))
	}))

	// 04E8 mode, a, b, c, v: renderer selection. Only GDI (mode 0) is
	// available; the result tells the script whether it got it.
	registerIfMissing(m, 0x04E8, handler(0x04E8, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 5 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 04E8 has %d operands", len(instruction.Args))
		}
		v, err := values(m, task, instruction, 4)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if v[0] == 0 {
			m.SetEngineGlobal(0x482940, v[1])
			m.SetEngineGlobal(0x482944, v[2])
			m.SetEngineGlobal(0x487F30, 0)
		}
		result := int32(0)
		if v[0] == 0 {
			result = 1
		}
		if err := store(m, task, instruction.Args[4], result); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	}))

	// 04E7: the renderer 04E8 last set and its filters. A missing selection
	// is -1, GDI with the engine's default filters.
	registerIfMissing(m, 0x04E7, handler(0x04E7, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 4 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 04E7 has %d operands", len(instruction.Args))
		}
		mode := m.EngineGlobalOr(0x487F30, -1)
		if err := store(m, task, instruction.Args[0], mode); err != nil {
			return runtime.StatusScriptError, err
		}
		var a, b, c int32
		switch mode {
		case 0:
			a = m.EngineGlobalOr(0x482940, 3)
			b = m.EngineGlobalOr(0x482944, 3)
		case 1:
			a, b = 0, 0
		case 2:
			a, b = 2, 2
		case 3:
			a, b = 9729, 9729 // GL_LINEAR
		default:
			return runtime.StatusOK, nil
		}
		if err := store(m, task, instruction.Args[1], a); err != nil {
			return runtime.StatusScriptError, err
		}
		if err := store(m, task, instruction.Args[2], b); err != nil {
			return runtime.StatusScriptError, err
		}
		return statusFromErr(store(m, task, instruction.Args[3], c))
	}))

	// 04EE: the picture's window rectangle. The host shows the picture at
	// (0, 0) at its own size, so scripts see the full client rectangle.
	registerIfMissing(m, 0x04EE, handler(0x04EE, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 4 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 04EE has %d operands", len(instruction.Args))
		}
		cfg := m.Config()
		width, height := int32(cfg.ScreenWidth), int32(cfg.ScreenHeight)
		if err := store(m, task, instruction.Args[0], 0); err != nil {
			return runtime.StatusScriptError, err
		}
		if err := store(m, task, instruction.Args[1], 0); err != nil {
			return runtime.StatusScriptError, err
		}
		if err := store(m, task, instruction.Args[2], width); err != nil {
			return runtime.StatusScriptError, err
		}
		return statusFromErr(store(m, task, instruction.Args[3], height))
	}))

	// 04F0: the window scale, 1.0f each.
	registerIfMissing(m, 0x04F0, handler(0x04F0, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		if len(instruction.Args) < 2 {
			return runtime.StatusScriptError, fmt.Errorf("graphicsops: 04F0 has %d operands", len(instruction.Args))
		}
		one := int32(0x3F800000)
		if err := store(m, task, instruction.Args[0], one); err != nil {
			return runtime.StatusScriptError, err
		}
		return statusFromErr(store(m, task, instruction.Args[1], one))
	}))

	// 04EF / 04F1: place and scale setters. The host owns presentation, so
	// the values are evaluated and discarded as ScnVm does.
	registerIfMissing(m, 0x04EF, handler(0x04EF, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		_, err := values(m, task, instruction, len(instruction.Args))
		return statusFromErr(err)
	}))
	registerIfMissing(m, 0x04F1, handler(0x04F1, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		_, err := values(m, task, instruction, len(instruction.Args))
		return statusFromErr(err)
	}))
}

func addSubtractOp(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, add bool) (runtime.Status, error) {
	v, err := values(m, task, instruction, 9)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	dst, dstW, dstH, err := checkSurface(m, v[0])
	if err != nil || dst == nil {
		return statusFromErr(err)
	}
	src, _, _, err := checkSurface(m, v[5])
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if src == nil {
		return runtime.StatusOK, nil
	}
	dstRect := render.RectOf(int(v[1]), int(v[2]), int(v[3]), int(v[4]))
	srcRect := render.RectOf(int(v[6]), int(v[7]), int(v[3]), int(v[4]))
	if !clipRectFollow(&dstRect, &srcRect, dstW, dstH) {
		return runtime.StatusOK, nil
	}
	width, rows := dstRect.Width(), dstRect.Height()
	if width <= 0 || rows <= 0 {
		return runtime.StatusOK, nil
	}
	dstPixels, err := m.SurfaceField(int(v[0]), 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	dstPitch, err := m.SurfaceField(int(v[0]), 10)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	dstBits, err := m.SurfaceField(int(v[0]), 9)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	srcPixels, err := m.SurfaceField(int(v[5]), 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	srcPitch, err := m.SurfaceField(int(v[5]), 10)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	srcBits, err := m.SurfaceField(int(v[5]), 9)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	// ScnVm::AddSubtract moves width*3 bytes a row with the destination's
	// pitch for both buffers, even on a 32-bit surface; keep that quirk.
	bytes := width * 3
	head := bytes & 7
	d := add32(dstPixels, int64(dstRect.T)*int64(dstPitch)+int64(dstRect.L)*int64(dstBits>>3))
	p := add32(srcPixels, int64(srcRect.T)*int64(srcPitch)+int64(srcRect.L)*int64(srcBits>>3))
	for row := 0; row < rows; row++ {
		line, err := m.ReadBytes(d, int32(bytes))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		from, err := m.ReadBytes(p, int32(bytes))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		for k := 0; k < bytes; k++ {
			part := (int(from[k])*int(v[8])>>8) & 0xFF
			cur := int(line[k])
			switch {
			case add:
				line[k] = byte(min(255, cur+part))
			case k >= head:
				line[k] = byte(max(0, cur-part))
			default:
				// FUN_004385F0's first bytes subtract the other way round.
				line[k] = byte(max(0, part-cur))
			}
		}
		if err := m.WriteBytes(d, line); err != nil {
			return runtime.StatusScriptError, err
		}
		d = add32(d, int64(dstPitch))
		p = add32(p, int64(dstPitch))
	}
	dst.MarkDirty(dstRect)
	if v[0] == m.DisplaySurface() {
		m.InvalidateRect(dstRect)
		m.ShowFrame()
	}
	return runtime.StatusOK, nil
}

// statusFromErr keeps handlers compact and preserves script-error reporting.
func statusFromErr(err error) (runtime.Status, error) {
	if err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// pictureToPicture is FUN_00410DC0 for 055F. Rows are copied forward a
// dword at a time; the 3/4-byte conversions use the executable's in-place
// order when the source and destination overlap.
func pictureToPicture(m *runtime.Machine, v []int32) error {
	dstHeader, dstW, dstH, ok, err := pictureFrame(m, v[0], v[1])
	if err != nil || !ok {
		return err
	}
	srcHeader, _, _, ok, err := pictureFrame(m, v[6], v[7])
	if err != nil || !ok {
		return err
	}
	srcRect := render.RectOf(int(v[2]), int(v[3]), int(v[4]), int(v[5]))
	dstRect := render.RectOf(int(v[2]), int(v[3]), dstW, dstH)
	if !clipRectFollow(&srcRect, &dstRect, dstW, dstH) {
		return nil
	}
	width, rows := srcRect.Width(), srcRect.Height()
	if width <= 0 || rows <= 0 {
		return nil
	}
	srcBytes, dstBytes := frameBytes(m, srcHeader), frameBytes(m, dstHeader)
	line := srcBytes * width
	dstRowBase := int(dstRect.T)
	for row := 0; row < rows; row++ {
		srcY := int(srcRect.T) + row
		dstY := dstRowBase + row
		srcRow, err := frameRow(m, srcHeader, srcY)
		if err != nil {
			return err
		}
		dstRow, err := frameRow(m, dstHeader, dstY)
		if err != nil {
			return err
		}
		if srcRow == 0 || dstRow == 0 {
			continue
		}
		from := vm.Add32(vm.Add32(srcRow, 8), uint32(int(srcRect.L)*srcBytes))
		to := vm.Add32(vm.Add32(dstRow, 8), uint32(int(dstRect.L)*dstBytes))
		if srcBytes == dstBytes {
			if err := copyForward(m, to, from, line); err != nil {
				return err
			}
			continue
		}
		// The overlap test only looks at the first row's addresses, as the
		// executable does.
		if int64(to) < int64(from)+int64(line)+4 && int64(from) < int64(to)+int64(line/srcBytes*dstBytes)+4 {
			if err := convertInPlace(m, to, from, line, srcBytes); err != nil {
				return err
			}
			continue
		}
		if srcBytes == 3 {
			count := (line + 3) / 4
			data, err := m.ReadBytes(from, int32(count*3))
			if err != nil {
				return err
			}
			wide := make([]byte, count*4)
			for k, q := 0, 0; k < len(wide); k, q = k+4, q+3 {
				wide[k] = 0xFF
				wide[k+1] = data[q]
				wide[k+2] = data[q+1]
				wide[k+3] = data[q+2]
			}
			if err := m.WriteBytes(to, wide); err != nil {
				return err
			}
			continue
		}
		data, err := m.ReadBytes(from, int32(line))
		if err != nil {
			return err
		}
		narrow := make([]byte, line/4*3)
		for k, q := 0, 0; q < len(narrow); k, q = k+4, q+3 {
			narrow[q] = data[k+1]
			narrow[q+1] = data[k+2]
			narrow[q+2] = data[k+3]
		}
		if err := m.WriteBytes(to, narrow); err != nil {
			return err
		}
	}
	return nil
}

// copyForward is rep movsd / rep movsb: forwards, a dword at a time, so an
// overlapping copy repeats bytes it has just written.
func copyForward(m *runtime.Machine, dst, src uint32, count int) error {
	if count <= 0 {
		return nil
	}
	if dst <= src || uint64(dst) >= uint64(src)+uint64(count) {
		data, err := m.ReadBytes(src, int32(count))
		if err != nil {
			return err
		}
		return m.WriteBytes(dst, data)
	}
	length := count + int(dst-src)
	span, err := m.ReadBytes(src, int32(length))
	if err != nil {
		return err
	}
	s, d := 0, int(dst-src)
	for n := count >> 2; n > 0; n-- {
		if d+4 > len(span) || s+4 > len(span) {
			break
		}
		copy(span[d:d+4], span[s:s+4])
		s += 4
		d += 4
	}
	for n := count & 3; n > 0; n-- {
		if d >= len(span) || s >= len(span) {
			break
		}
		span[d] = span[s]
		s++
		d++
	}
	return m.WriteBytes(src, span)
}

// convertInPlace is ConvertInPlace: byte by byte in the executable's order.
func convertInPlace(m *runtime.Machine, to, from uint32, line, srcBytes int) error {
	if srcBytes == 3 {
		for k := 0; k < line; k += 4 {
			if err := m.WriteByte(to, 0xFF); err != nil {
				return err
			}
			for i := uint32(1); i <= 3; i++ {
				b, err := m.ReadByte(vm.Add32(from, i-1))
				if err != nil {
					return err
				}
				if err := m.WriteByte(vm.Add32(to, i), b); err != nil {
					return err
				}
			}
			to = vm.Add32(to, 4)
			from = vm.Add32(from, 3)
		}
		return nil
	}
	for k := 0; k < line; k += 4 {
		for i := uint32(0); i < 3; i++ {
			b, err := m.ReadByte(vm.Add32(from, i+1))
			if err != nil {
				return err
			}
			if err := m.WriteByte(vm.Add32(to, i), b); err != nil {
				return err
			}
		}
		to = vm.Add32(to, 3)
		from = vm.Add32(from, 4)
	}
	return nil
}

// rotateZoom is 0574: a 32-bit frame rotated and zoomed into another frame.
// The row-by-row path is used unconditionally, which also gives the
// executable's read-as-it-draws behaviour for an in-place turn.
func rotateZoom(m *runtime.Machine, v []int32) error {
	dstHeader, dstW, dstH, ok, err := pictureFrame(m, v[0], v[1])
	if err != nil || !ok {
		return err
	}
	srcHeader, _, _, ok, err := pictureFrame(m, v[6], v[7])
	if err != nil || !ok {
		return err
	}
	dstRow0, err := m.ReadU32(vm.Add32(dstHeader, 0x14))
	if err != nil || dstRow0 == 0 {
		return nil
	}
	srcRow0, err := m.ReadU32(vm.Add32(srcHeader, 0x14))
	if err != nil || srcRow0 == 0 {
		return nil
	}
	dstBase := vm.Add32(dstRow0, 8)
	srcBase := vm.Add32(srcRow0, 8)
	dstStride := dstW*4 + 8
	srcStride := srcW4(m, srcHeader)*4 + 8

	x, y, w, h := int(v[2]), int(v[3]), int(v[4]), int(v[5])
	cx := -((w + x + x) / 2)
	cy := -((h + y + y) / 2)
	sx, sy, sxEnd, syEnd := int(v[8]), int(v[9]), int(v[8])+int(v[10]), int(v[9])+int(v[11])
	tx, ty := int(v[12]), int(v[13])
	angle := floatBits(v[14])
	zoomX, zoomY := floatBits(v[15]), floatBits(v[16])
	keep := v[17]&1 != 0
	color := uint32(v[18])

	l, t, r, b := x, y, x+w, y+h
	if l > dstW || t > dstH {
		return nil
	}
	if l < 0 {
		if r <= 0 {
			return nil
		}
		l = 0
	}
	if t < 0 {
		if b <= 0 {
			return nil
		}
		t = 0
	}
	if r > dstW {
		r = dstW
	}
	if b > dstH {
		b = dstH
	}
	if r <= l || b <= t {
		return nil
	}
	if zoomX == 0 || zoomY == 0 {
		return nil
	}

	radians := angle * (math.Pi / 180)
	sinV := truncateToLong64(math.Sin(radians) * 4294967296.0)
	cosV := truncateToLong64(math.Cos(radians) * 4294967296.0)
	mul := func(a, b int64) uint64 { return uint64(a) * uint64(b) }
	u0 := divideTruncated64(int64(mul(int64(cx), cosV)-mul(int64(cy), sinV)+(uint64(int64(tx))<<32)), zoomX)
	v0 := divideTruncated64(int64(mul(int64(cy), cosV)+mul(int64(cx), sinV)+(uint64(int64(ty))<<32)), zoomY)
	dux := divideTruncated64(cosV, zoomX)
	dvx := divideTruncated64(sinV, zoomY)
	turned := radians + math.Pi/2
	duy := truncateToLong64(math.Cos(turned) * 4294967296.0 / zoomX)
	dvy := truncateToLong64(math.Sin(turned) * 4294967296.0 / zoomY)

	rowBytes := (r - l) * 4
	row := make([]byte, rowBytes)
	for yy := t; yy < b; yy++ {
		u := mul(int64(yy), duy) + uint64(u0)
		vv := mul(int64(yy), dvy) + uint64(v0)
		at := add32(dstBase, int64(yy)*int64(dstStride)+int64(l)*4)
		live, err := m.ReadBytes(at, int32(rowBytes))
		if err != nil {
			return err
		}
		copy(row, live)
		for k := 0; k < len(row); k += 4 {
			fx := int(int64(u) >> 32)
			fy := int(int64(vv) >> 32)
			if fx >= sx && fx < sxEnd && fy >= sy && fy < syEnd {
				value, err := m.ReadI32(add32(srcBase, int64(fy)*int64(srcStride)+int64(fx)*4))
				if err != nil {
					return err
				}
				pixel := uint32(value)
				row[k] = byte(pixel)
				row[k+1] = byte(pixel >> 8)
				row[k+2] = byte(pixel >> 16)
				row[k+3] = byte(pixel >> 24)
			} else if !keep {
				pixel := color
				row[k] = byte(pixel)
				row[k+1] = byte(pixel >> 8)
				row[k+2] = byte(pixel >> 16)
				row[k+3] = byte(pixel >> 24)
			}
			u += uint64(dux)
			vv += uint64(dvx)
		}
		if err := m.WriteBytes(at, row); err != nil {
			return err
		}
	}
	return nil
}

// srcW4 returns a frame width for the 4-byte stride 0574 assumes.
func srcW4(m *runtime.Machine, frame uint32) int {
	w, err := m.ReadU32(frame)
	if err != nil {
		return 0
	}
	return int(w)
}

func truncateToLong64(v float64) int64 {
	if math.IsNaN(v) || v >= 9.2233720368547758e18 || v < -9.2233720368547758e18 {
		return -1 << 63
	}
	return int64(v)
}

func divideTruncated64(value int64, divisor float64) int64 {
	if divisor == 0 || math.IsNaN(divisor) || math.IsInf(divisor, 0) {
		return -1 << 63
	}
	q := float64(value) / divisor
	return truncateToLong64(q)
}
