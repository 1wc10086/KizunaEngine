package render

// BlurWork holds the reusable line buffers of Blur32.
type BlurWork struct {
	values []int
	ring   []int
	out    []byte
}

func (w *BlurWork) prepare(n, r int) {
	if cap(w.values) < n {
		w.values = make([]int, n)
	}
	w.values = w.values[:n]
	ringLen := 2*r + 1
	if cap(w.ring) < ringLen {
		w.ring = make([]int, ringLen)
	}
	w.ring = w.ring[:ringLen]
	if cap(w.out) < n {
		w.out = make([]byte, n)
	}
	w.out = w.out[:n]
}

// Blur32 is ScnVm.Blur32: a tent filter along rows (rx) and then down
// columns (ry) on 32-bit BGRA pixels. Radii of zero copy/leave the rows.
// work may be nil for a one-shot call.
func Blur32(dst *Surface, dstRect Rect, src *Surface, rx, ry int, work *BlurWork) bool {
	if dst == nil || src == nil || dst.BPP != 4 || src.BPP != 4 || rx < 0 || ry < 0 {
		return false
	}
	w, h := dstRect.Width(), dstRect.Height()
	if w <= 0 || h <= 0 {
		return false
	}
	if work == nil {
		work = &BlurWork{}
	}
	// OpenShiina's Blur32 samples the source at the destination rectangle's
	// coordinates; there is no separate source rect.
	srcRect := dstRect
	work.prepare(w, max(rx, ry))
	scale := float32(256.0) / float32((rx+1)*(rx+1)*255+1)
	if rx == 0 {
		for y := 0; y < h; y++ {
			sy := srcRect.T + y
			dy := dstRect.T + y
			so := sy*src.Stride + srcRect.L*4
			do := dy*dst.Stride + dstRect.L*4
			if so >= 0 && do >= 0 && do+w*4 <= len(dst.Pix) && so+w*4 <= len(src.Pix) {
				copy(dst.Pix[do:do+w*4], src.Pix[so:so+w*4])
			}
		}
	} else {
		for y := 0; y < h; y++ {
			sy := srcRect.T + y
			dy := dstRect.T + y
			so := sy*src.Stride + srcRect.L*4
			do := dy*dst.Stride + dstRect.L*4
			if so < 0 || do < 0 || so+w*4 > len(src.Pix) || do+w*4 > len(dst.Pix) {
				continue
			}
			for c := 0; c < 4; c++ {
				for x := 0; x < w; x++ {
					work.values[x] = int(src.Pix[so+x*4+c])
				}
				blurScalar(work.values, w, rx, work.out, work.ring, scale)
				for x := 0; x < w; x++ {
					dst.Pix[do+x*4+c] = work.out[x]
				}
			}
		}
	}
	if ry == 0 {
		return true
	}
	work.prepare(h, ry)
	colScale := float32(256.0) / float32((ry+1)*(ry+1)*255+1)
	for x := 0; x < w; x++ {
		for c := 0; c < 4; c++ {
			for y := 0; y < h; y++ {
				off := (dstRect.T+y)*dst.Stride + (dstRect.L+x)*4 + c
				if off >= 0 && off < len(dst.Pix) {
					work.values[y] = int(dst.Pix[off])
				} else {
					work.values[y] = 0
				}
			}
			blurScalar(work.values, h, ry, work.out, work.ring, colScale)
			for y := 0; y < h; y++ {
				off := (dstRect.T+y)*dst.Stride + (dstRect.L+x)*4 + c
				if off >= 0 && off < len(dst.Pix) {
					dst.Pix[off] = work.out[y]
				}
			}
		}
	}
	return true
}

// blurScalar is the tent filter of one channel: three sliding sums with the
// edges repeated.
func blurScalar(values []int, n, r int, out []byte, ring []int, scale float32) {
	if n <= 0 || r <= 0 {
		if n > 0 {
			for i := 0; i < n; i++ {
				out[i] = byte(values[i])
			}
		}
		return
	}
	size := 2*r + 1
	s1, s2, s3 := 0, 0, 0
	first := values[0]
	for k := 1; k <= r+1; k++ {
		ring[k-1] = first
		s2 += first
		s1 += first * k
	}
	last := 0
	for j := 1; j <= r; j++ {
		if j <= n-1 {
			last = j
		}
		v := values[last]
		ring[r+j] = v
		s3 += v
		s1 += v * (r + 1 - j)
	}
	last = min(r, n-1)
	incoming := values[last]
	head := r
	for x := 0; x < n; x++ {
		leave := head - r
		if leave < 0 {
			leave += size
		}
		head++
		if last < n-1 {
			last++
			incoming = values[last]
		}
		if head >= size {
			head = 0
		}
		value := int(float32(s1) * scale)
		if value > 255 {
			value = 255
		} else if value < 0 {
			value = 0
		}
		out[x] = byte(value)
		leaving := ring[leave]
		t := ring[head]
		s1 -= s2
		s2 -= leaving
		ring[leave] = incoming
		s3 += incoming
		s1 += s3
		s2 += t
		s3 -= t
	}
}
