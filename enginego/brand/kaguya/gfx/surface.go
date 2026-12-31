package gfx

// Surface 是 BGRA8888 的软件画布，原点左上，行优先。
//
// 为什么是 BGRA：Kaguya 原版 Graphics.dll 的输出就是 32bpp DIB（BGRA），
// 上游解码器也统一产出这个格式，画布再转一次 RGBA 纯属浪费带宽。
//
// Pix 的步长恒为 W*4，没有额外 padding；所有方法都自行裁剪，
// 越界坐标是正常输入（图层合成时大量出现），不能 panic。
type Surface struct {
	W, H int
	Pix  []byte
}

// New 创建 w×h 的画布。负数或 0 视为空画布，保证后续方法不用特判。
func New(w, h int) *Surface {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &Surface{W: w, H: h, Pix: make([]byte, w*h*4)}
}

func (s *Surface) empty() bool { return s == nil || s.W <= 0 || s.H <= 0 }

func (s *Surface) stride() int { return s.W * 4 }

// colorBytes 把 0xAARRGGBB 拆成内存里的 B,G,R,A 顺序。
func colorBytes(c uint32) [4]byte {
	return [4]byte{byte(c), byte(c >> 8), byte(c >> 16), byte(c >> 24)}
}

// clipRect 把矩形裁到 [0,W)×[0,H)，返回 (x0,y0,x1,y1)；空矩形返回 x0==x1。
// 用饱和思路先夹紧端点再比较，即使 x+w 溢出成负数也只会得到空矩形，不会越界。
func clipRect(x, y, w, h, W, H int) (int, int, int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0, 0, 0
	}
	x0, y0 := x, y
	x1, y1 := x+w, y+h
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > W {
		x1 = W
	}
	if y1 > H {
		y1 = H
	}
	if x0 >= x1 || y0 >= y1 {
		return 0, 0, 0, 0
	}
	return x0, y0, x1, y1
}

// Clear 用颜色 c 填满整张画布。
func (s *Surface) Clear(c uint32) {
	if s.empty() {
		return
	}
	p := colorBytes(c)
	st := s.stride()
	row := s.Pix[:st]
	for i := 0; i < st; i += 4 {
		copy(row[i:i+4], p[:])
	}
	// 先铺好一行再整行复制，比逐像素写快一个数量级。
	for y := 1; y < s.H; y++ {
		copy(s.Pix[y*st:(y+1)*st], row)
	}
}

// FillRect 填充矩形，自动裁剪。
func (s *Surface) FillRect(x, y, w, h int, c uint32) {
	if s.empty() {
		return
	}
	x0, y0, x1, y1 := clipRect(x, y, w, h, s.W, s.H)
	if x0 == x1 {
		return
	}
	p := colorBytes(c)
	st := s.stride()
	for yy := y0; yy < y1; yy++ {
		row := s.Pix[yy*st:]
		for xx := x0 * 4; xx < x1*4; xx += 4 {
			copy(row[xx:xx+4], p[:])
		}
	}
}

// Clone 深拷贝；空画布返回空画布而不是 nil，调用方可以无条件使用。
func (s *Surface) Clone() *Surface {
	if s == nil {
		return New(0, 0)
	}
	d := &Surface{W: s.W, H: s.H, Pix: make([]byte, len(s.Pix))}
	copy(d.Pix, s.Pix)
	return d
}
