package gfx

import "math"

// 本文件是画布变换与滤镜：翻转、马赛克、模糊、缩放。
// 统一原则：裁剪/夹紧在所有边界上，临时缓冲每次调用只分配一次。

// FlipX 水平翻转（左右镜像）。
func (s *Surface) FlipX() {
	if s.empty() {
		return
	}
	st := s.stride()
	for y := 0; y < s.H; y++ {
		row := s.Pix[y*st : (y+1)*st]
		for i, j := 0, st-4; i < j; i, j = i+4, j-4 {
			row[i], row[j] = row[j], row[i]
			row[i+1], row[j+1] = row[j+1], row[i+1]
			row[i+2], row[j+2] = row[j+2], row[i+2]
			row[i+3], row[j+3] = row[j+3], row[i+3]
		}
	}
}

// FlipY 垂直翻转（上下镜像）。
func (s *Surface) FlipY() {
	if s.empty() {
		return
	}
	st := s.stride()
	tmp := make([]byte, st)
	for y1, y2 := 0, s.H-1; y1 < y2; y1, y2 = y1+1, y2-1 {
		a := s.Pix[y1*st : (y1+1)*st]
		b := s.Pix[y2*st : (y2+1)*st]
		copy(tmp, a)
		copy(a, b)
		copy(b, tmp)
	}
}

// Mosaic 做 block×block 的马赛克：每块取平均色（含 alpha）后回填。
func (s *Surface) Mosaic(block int) {
	if s.empty() || block <= 1 {
		return
	}
	st := s.stride()
	for by := 0; by < s.H; by += block {
		y1 := min(by+block, s.H)
		for bx := 0; bx < s.W; bx += block {
			x1 := min(bx+block, s.W)
			var sum [4]int
			for y := by; y < y1; y++ {
				row := s.Pix[y*st:]
				for x := bx; x < x1; x++ {
					sum[0] += int(row[x*4])
					sum[1] += int(row[x*4+1])
					sum[2] += int(row[x*4+2])
					sum[3] += int(row[x*4+3])
				}
			}
			n := (x1 - bx) * (y1 - by)
			var avg [4]byte
			for k := 0; k < 4; k++ {
				avg[k] = byte(sum[k] / n)
			}
			for y := by; y < y1; y++ {
				row := s.Pix[y*st:]
				for x := bx; x < x1; x++ {
					copy(row[x*4:x*4+4], avg[:])
				}
			}
		}
	}
}

// Blur 是盒式模糊（box blur），radius 为半径，窗口 2r+1。
// 先横后纵两遍一维滑动窗口，O(n) 与半径无关。
func (s *Surface) Blur(radius int) {
	if s.empty() || radius <= 0 {
		return
	}
	tmp := make([]byte, len(s.Pix))
	boxBlurH(s.Pix, tmp, s.W, s.H, radius)
	boxBlurV(tmp, s.Pix, s.W, s.H, radius)
}

func boxBlurH(src, dst []byte, w, h, r int) {
	if r > w {
		r = w
	}
	win := 2*r + 1
	st := w * 4
	for y := 0; y < h; y++ {
		row := src[y*st : (y+1)*st]
		out := dst[y*st : (y+1)*st]
		var sum [4]int
		for x := -r; x <= r; x++ {
			c := min(max(x, 0), w-1)
			for k := 0; k < 4; k++ {
				sum[k] += int(row[c*4+k])
			}
		}
		for x := 0; x < w; x++ {
			for k := 0; k < 4; k++ {
				out[x*4+k] = byte(sum[k] / win)
			}
			old := min(max(x-r, 0), w-1)
			nw := min(max(x+r+1, 0), w-1)
			for k := 0; k < 4; k++ {
				sum[k] += int(row[nw*4+k]) - int(row[old*4+k])
			}
		}
	}
}

func boxBlurV(src, dst []byte, w, h, r int) {
	if r > h {
		r = h
	}
	win := 2*r + 1
	st := w * 4
	for x := 0; x < w; x++ {
		var sum [4]int
		for y := -r; y <= r; y++ {
			c := min(max(y, 0), h-1)
			p := c*st + x*4
			for k := 0; k < 4; k++ {
				sum[k] += int(src[p+k])
			}
		}
		for y := 0; y < h; y++ {
			p := y*st + x*4
			for k := 0; k < 4; k++ {
				dst[p+k] = byte(sum[k] / win)
			}
			old := min(max(y-r, 0), h-1)
			nw := min(max(y+r+1, 0), h-1)
			po, pn := old*st+x*4, nw*st+x*4
			for k := 0; k < 4; k++ {
				sum[k] += int(src[pn+k]) - int(src[po+k])
			}
		}
	}
}

// GaussBlur 是高斯模糊，sigma 取 radius/2，核归一化到 16.16 定点。
func (s *Surface) GaussBlur(radius int) {
	if s.empty() || radius <= 0 {
		return
	}
	if radius > max(s.W, s.H) {
		radius = max(s.W, s.H)
	}
	k := gaussKernel(radius)
	tmp := make([]byte, len(s.Pix))
	gaussH(s.Pix, tmp, s.W, s.H, k)
	gaussV(tmp, s.Pix, s.W, s.H, k)
}

func gaussKernel(radius int) []int {
	sigma := float64(radius) / 2
	if sigma < 1 {
		sigma = 1
	}
	size := radius*2 + 1
	weights := make([]float64, size)
	var sum float64
	for i := 0; i < size; i++ {
		d := float64(i - radius)
		v := math.Exp(-(d * d) / (2 * sigma * sigma))
		weights[i] = v
		sum += v
	}
	k := make([]int, size)
	for i, v := range weights {
		k[i] = int(v/sum*65536 + 0.5)
	}
	return k
}

func gaussH(src, dst []byte, w, h int, k []int) {
	r := len(k) / 2
	st := w * 4
	for y := 0; y < h; y++ {
		row := src[y*st : (y+1)*st]
		out := dst[y*st : (y+1)*st]
		for x := 0; x < w; x++ {
			var sum [4]int
			for i, kv := range k {
				if kv == 0 {
					continue
				}
				c := min(max(x+i-r, 0), w-1)
				p := c * 4
				sum[0] += int(row[p]) * kv
				sum[1] += int(row[p+1]) * kv
				sum[2] += int(row[p+2]) * kv
				sum[3] += int(row[p+3]) * kv
			}
			for kk := 0; kk < 4; kk++ {
				out[x*4+kk] = byte(min(sum[kk]>>16, 255))
			}
		}
	}
}

func gaussV(src, dst []byte, w, h int, k []int) {
	r := len(k) / 2
	st := w * 4
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			var sum [4]int
			for i, kv := range k {
				if kv == 0 {
					continue
				}
				c := min(max(y+i-r, 0), h-1)
				p := c*st + x*4
				sum[0] += int(src[p]) * kv
				sum[1] += int(src[p+1]) * kv
				sum[2] += int(src[p+2]) * kv
				sum[3] += int(src[p+3]) * kv
			}
			p := y*st + x*4
			for kk := 0; kk < 4; kk++ {
				dst[p+kk] = byte(min(sum[kk]>>16, 255))
			}
		}
	}
}

// Scale 缩放。bilinear=false 用最近邻；true 用双线性，
// 16.16 定点且像素中心对齐，x 方向的坐标映射只算一次缓存起来。
func (s *Surface) Scale(dstW, dstH int, bilinear bool) *Surface {
	dst := New(dstW, dstH)
	if s.empty() || dst.empty() {
		return dst
	}
	if dstW == s.W && dstH == s.H {
		copy(dst.Pix, s.Pix)
		return dst
	}
	sst, dstStride := s.stride(), dst.stride()
	if !bilinear {
		for y := 0; y < dstH; y++ {
			srow := s.Pix[(y*s.H/dstH)*sst:]
			drow := dst.Pix[y*dstStride:]
			for x := 0; x < dstW; x++ {
				sx := x * s.W / dstW
				copy(drow[x*4:x*4+4], srow[sx*4:sx*4+4])
			}
		}
		return dst
	}
	// src = (dst+0.5)*scale - 0.5，左移 16 位定点。
	x0s := make([]int, dstW)
	x1s := make([]int, dstW)
	fxs := make([]int, dstW)
	for x := 0; x < dstW; x++ {
		fx := int((int64(2*x+1)*int64(s.W))<<15/int64(dstW)) - (1 << 15)
		if fx < 0 {
			fx = 0
		}
		x0 := fx >> 16
		if x0 >= s.W-1 {
			x0 = s.W - 1
			fx = 0
		}
		x0s[x] = x0
		x1s[x] = min(x0+1, s.W-1)
		fxs[x] = fx & 0xffff
	}
	for y := 0; y < dstH; y++ {
		fy := int((int64(2*y+1)*int64(s.H))<<15/int64(dstH)) - (1 << 15)
		if fy < 0 {
			fy = 0
		}
		y0 := fy >> 16
		if y0 >= s.H-1 {
			y0 = s.H - 1
			fy = 0
		}
		y1 := min(y0+1, s.H-1)
		fyv := fy & 0xffff
		row0 := s.Pix[y0*sst:]
		row1 := s.Pix[y1*sst:]
		drow := dst.Pix[y*dstStride:]
		for x := 0; x < dstW; x++ {
			fxv := fxs[x]
			p0, p1 := x0s[x]*4, x1s[x]*4
			for k := 0; k < 4; k++ {
				top := int(row0[p0+k])*(65536-fxv) + int(row0[p1+k])*fxv
				bot := int(row1[p0+k])*(65536-fxv) + int(row1[p1+k])*fxv
				drow[x*4+k] = byte((int64(top)*int64(65536-fyv) + int64(bot)*int64(fyv)) >> 32)
			}
		}
	}
	return dst
}
