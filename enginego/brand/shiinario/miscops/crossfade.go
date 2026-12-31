package miscops

import (
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// surfaceCount is ScnVm::SurfaceCount: the numbered surfaces' table size.
const surfaceCount = 1024

// crossfadeSurfaces is ScnVm::Crossfade (Engine233.cpp): surface 0 becomes
// surface from (or the grey from&0xFF when its bit 31 is set) mixed with
// surface to by t/255, byte for byte over the common size.
func crossfadeSurfaces(m *runtime.Machine, from, to, t int32) error {
	grey := from < 0
	if uint32(to) >= surfaceCount || (!grey && uint32(from) >= surfaceCount) {
		return nil
	}
	field := func(index int32, f int) (uint32, error) { return m.SurfaceField(int(index), f) }
	dst, err := field(0, 2)
	if err != nil {
		return err
	}
	b, err := field(to, 2)
	if err != nil {
		return err
	}
	var a uint32
	if !grey {
		if a, err = field(from, 2); err != nil {
			return err
		}
	}
	if dst == 0 || b == 0 || (!grey && a == 0) {
		return nil
	}
	bits, err := field(0, 9)
	if err != nil {
		return err
	}
	bpp := int32(bits >> 3)
	widthU, err := field(0, 7)
	if err != nil {
		return err
	}
	heightU, err := field(0, 8)
	if err != nil {
		return err
	}
	toW, err := field(to, 7)
	if err != nil {
		return err
	}
	toH, err := field(to, 8)
	if err != nil {
		return err
	}
	width, height := int32(min(widthU, toW)), int32(min(heightU, toH))
	if !grey {
		fromW, err := field(from, 7)
		if err != nil {
			return err
		}
		fromH, err := field(from, 8)
		if err != nil {
			return err
		}
		width = min(width, int32(fromW))
		height = min(height, int32(fromH))
	}
	if width <= 0 || height <= 0 || bpp <= 0 {
		return nil
	}
	rowBytes := width * bpp
	if rowBytes <= 0 {
		return nil
	}
	greyValue := byte(from & 0xFF)
	for row := int32(0); row < height; row++ {
		rowPitchB, err := field(to, 10)
		if err != nil {
			return err
		}
		rowB, err := m.ReadBytes(vm.Add32(b, uint32(row)*rowPitchB), rowBytes)
		if err != nil {
			return err
		}
		var rowA []byte
		if !grey {
			rowPitchA, err := field(from, 10)
			if err != nil {
				return err
			}
			if rowA, err = m.ReadBytes(vm.Add32(a, uint32(row)*rowPitchA), rowBytes); err != nil {
				return err
			}
		}
		for i := range rowB {
			av := greyValue
			if !grey {
				av = rowA[i]
			}
			rowB[i] = byte((int(av)*(255-int(t)) + int(rowB[i])*int(t)) / 255)
		}
		rowPitch0, err := field(0, 10)
		if err != nil {
			return err
		}
		if err := m.WriteBytes(vm.Add32(dst, uint32(row)*rowPitch0), rowB); err != nil {
			return err
		}
	}
	return nil
}

// crossfadeRectSurfaces is ScnVm::CrossfadeRect (OldEngines.cpp): 050A on a
// rectangle — the screen's w×h at (x, y) goes from surface from's at (fx, fy)
// (negative: the grey from&0xFF) to surface to's at (tx, ty), the three
// clipped together to their surfaces.
func crossfadeRectSurfaces(m *runtime.Machine, from, fx, fy, to, tx, ty, x, y, w, h, t int32) error {
	grey := from < 0
	if uint32(to) >= surfaceCount || (!grey && uint32(from) >= surfaceCount) {
		return nil
	}
	field := func(index int32, f int) (uint32, error) { return m.SurfaceField(int(index), f) }
	dst, err := field(0, 2)
	if err != nil {
		return err
	}
	b, err := field(to, 2)
	if err != nil {
		return err
	}
	var a uint32
	if !grey {
		if a, err = field(from, 2); err != nil {
			return err
		}
	}
	if dst == 0 || b == 0 || (!grey && a == 0) {
		return nil
	}
	bits, err := field(0, 9)
	if err != nil {
		return err
	}
	bpp := int32(bits >> 3)
	if bpp <= 0 {
		return nil
	}
	sw0, err := field(0, 7)
	if err != nil {
		return err
	}
	sh0, err := field(0, 8)
	if err != nil {
		return err
	}
	swB, err := field(to, 7)
	if err != nil {
		return err
	}
	shB, err := field(to, 8)
	if err != nil {
		return err
	}
	left := max(max(-x, -tx), pickInt32(grey, 0, -fx))
	top := max(max(-y, -ty), pickInt32(grey, 0, -fy))
	if left < 0 {
		left = 0
	}
	if top < 0 {
		top = 0
	}
	x += left
	tx += left
	fx += left
	w -= left
	y += top
	ty += top
	fy += top
	h -= top
	w = minInt3(w, int32(sw0)-x, int32(swB)-tx)
	h = minInt3(h, int32(sh0)-y, int32(shB)-ty)
	if !grey {
		swA, err := field(from, 7)
		if err != nil {
			return err
		}
		shA, err := field(from, 8)
		if err != nil {
			return err
		}
		w = min(w, int32(swA)-fx)
		h = min(h, int32(shA)-fy)
	}
	if w <= 0 || h <= 0 {
		return nil
	}
	rowBytes := w * bpp
	if rowBytes <= 0 {
		return nil
	}
	greyValue := byte(from & 0xFF)
	pitchB, err := field(to, 10)
	if err != nil {
		return err
	}
	pitch0, err := field(0, 10)
	if err != nil {
		return err
	}
	var pitchA uint32
	if !grey {
		if pitchA, err = field(from, 10); err != nil {
			return err
		}
	}
	for row := int32(0); row < h; row++ {
		rowB, err := m.ReadBytes(vm.Add32(vm.Add32(b, uint32(ty+row)*pitchB), uint32(tx)*uint32(bpp)), rowBytes)
		if err != nil {
			return err
		}
		var rowA []byte
		if !grey {
			if rowA, err = m.ReadBytes(vm.Add32(vm.Add32(a, uint32(fy+row)*pitchA), uint32(fx)*uint32(bpp)), rowBytes); err != nil {
				return err
			}
		}
		for i := range rowB {
			av := greyValue
			if !grey {
				av = rowA[i]
			}
			rowB[i] = byte((int(av)*(255-int(t)) + int(rowB[i])*int(t)) / 255)
		}
		if err := m.WriteBytes(vm.Add32(vm.Add32(dst, uint32(y+row)*pitch0), uint32(x)*uint32(bpp)), rowB); err != nil {
			return err
		}
	}
	return nil
}

func pickInt32(cond bool, a, b int32) int32 {
	if cond {
		return a
	}
	return b
}

func maxInt3(a, b, c int32) int32 { return max(a, max(b, c)) }

func minInt3(a, b, c int32) int32 { return min(a, min(b, c)) }
