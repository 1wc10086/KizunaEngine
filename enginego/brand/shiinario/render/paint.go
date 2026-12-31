package render

import "bytes"

// BGRXToBGR converts a four-byte pixel row to three bytes, as PixelRows'
// BgrxToBgr does when the display surface is 32-bit.
func BGRXToBGR(src, dst []byte, pixels int) {
	for x := 0; x < pixels; x++ {
		s := x * 4
		d := x * 3
		dst[d] = src[s]
		dst[d+1] = src[s+1]
		dst[d+2] = src[s+2]
	}
}

// RowsDiffer returns the byte span [first,last) where two rows differ. It uses
// 64-byte probes like PixelRows.Differs. When the rows are equal, differs is
// false and first/last are zero.
func RowsDiffer(a, b []byte) (first, last int, differs bool) {
	length := min(len(a), len(b))
	first = 0
	for first+64 <= length && bytes.Equal(a[first:first+64], b[first:first+64]) {
		first += 64
	}
	for first < length && a[first] == b[first] {
		first++
	}
	if first >= length {
		return 0, 0, false
	}
	last = length
	for last-first > 64 && bytes.Equal(a[last-64:last], b[last-64:last]) {
		last -= 64
	}
	for last > first+1 && a[last-1] == b[last-1] {
		last--
	}
	return first, last, true
}

// PaintWindow copies the invalid rectangles of a surface into a BGR window
// and records only the spans that actually changed, mirroring ScnVm::Paint.
//
// windowStride is the byte pitch of the window. scratch is optional reusable
// storage; it must hold at least 4*surface.Width bytes (a row is read into it
// and a 32-bit row is converted to BGR inside that space).
func PaintWindow(window []byte, windowStride int, surface *Surface, invalid []Rect, changed *DirtyRegion, scratch []byte) bool {
	if surface == nil || window == nil {
		return false
	}
	need := surface.Width * 7
	if scratch == nil || cap(scratch) < need {
		scratch = make([]byte, need)
	}
	scratch = scratch[:need]
	rowSpace := scratch[:surface.Width*4]
	paintBGR := scratch[surface.Width*4 : surface.Width*7]
	for _, r0 := range invalid {
		r := r0.Clip(surface.Width, surface.Height)
		if r.IsEmpty() {
			continue
		}
		for y := r.T; y < r.B; y++ {
			rowBytes := r.Width() * surface.BPP
			row := rowSpace[:rowBytes]
			off := y*surface.Stride + r.L*surface.BPP
			if off < 0 || off+rowBytes > len(surface.Pix) {
				continue
			}
			copy(row, surface.Pix[off:off+rowBytes])
			line := row
			if surface.BPP == 4 {
				BGRXToBGR(row, paintBGR, r.Width())
				line = paintBGR[:r.Width()*3]
			}
			dst := window[y*windowStride+r.L*3:]
			first, last, differs := RowsDiffer(line, dst)
			if !differs {
				continue
			}
			copy(dst[first:last], line[first:last])
			if changed != nil {
				changed.Mark(Rect{L: r.L + first/3, T: y, R: r.L + (last+2)/3, B: y + 1})
			}
		}
	}
	return true
}

// BlitToWindow is ScnVm::BltToWindow: a nearest-neighbour copy from a surface
// into the BGR window, separately in x and y, updating changed rectangles.
func BlitToWindow(window []byte, windowStride int, dstRect Rect, src *Surface, srcRect Rect, changed *DirtyRegion) bool {
	if src == nil || src.BPP < 3 || windowStride < 3 || window == nil || dstRect.Width() <= 0 || dstRect.Height() <= 0 || srcRect.Width() <= 0 || srcRect.Height() <= 0 {
		return false
	}
	clip := dstRect.Clip(windowStride/3, len(window)/windowStride)
	for y := clip.T; y < clip.B; y++ {
		fy := srcRect.T + int(int64(y-dstRect.T)*int64(srcRect.Height())/int64(dstRect.Height()))
		if fy < 0 || fy >= src.Height {
			continue
		}
		for x := clip.L; x < clip.R; x++ {
			fx := srcRect.L + int(int64(x-dstRect.L)*int64(srcRect.Width())/int64(dstRect.Width()))
			if fx < 0 || fx >= src.Width {
				continue
			}
			at := fy*src.Stride + fx*src.BPP
			out := y*windowStride + x*3
			copy(window[out:out+3], src.Pix[at:at+3])
		}
	}
	if changed != nil {
		changed.Mark(clip)
	}
	return true
}
