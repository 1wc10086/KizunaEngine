// Package pdtmgr 是 AVG32 的编号 PDT 缓冲库与绘图原语
// （对应 Rust crates/avg32/src/pdtmgr.rs）。
//
// 缓冲 0 是绘制缓冲。真正显示的 *screen* 是另一份拷贝，只有绘图原语
// "呈现"过的区域才会刷新：剧本用目的缓冲 -1 往缓冲 0 里画正是为了只更新内容
// 而不上屏，之后再（用源 0 的 0x67:00）把完成的部分揭示出来。保留这个区别
// 才能让这些双缓冲序列看起来和原版一致。
package pdtmgr

import (
	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/pdt"
)

const (
	MaxPDT = 32
	// 保留缓冲的编号与 Rust 版一致：脚本之外的系统层用它固定占用高端编号。
	WakuPDT   = MaxPDT - 1
	MesWinPDT = MaxPDT - 2
	BackupPDT = MaxPDT - 3
	AnmPDT    = MaxPDT - 4
	HidePDT   = MaxPDT - 5
	ExFontPDT = MaxPDT - 6
)

// Rect 是闭区间矩形（包含 x2, y2）。
type Rect struct {
	X1, Y1, X2, Y2 int32
}

// NewRect 建矩形。
func NewRect(x1, y1, x2, y2 int32) Rect { return Rect{x1, y1, x2, y2} }

// Full 是整屏矩形。
func Full() Rect { return NewRect(0, 0, buffer.ScreenW-1, buffer.ScreenH-1) }

// Ordered 归一化坐标（允许 x1>x2 的写法）。
func (r Rect) Ordered() Rect {
	return Rect{
		X1: min(r.X1, r.X2),
		Y1: min(r.Y1, r.Y2),
		X2: max(r.X1, r.X2),
		Y2: max(r.Y1, r.Y2),
	}
}

// clamped 把原地拷贝的区域裁到 640x480 内，空区域返回 false。
func (r Rect) clamped() (Rect, bool) {
	rect := r.Ordered()
	rect = Rect{
		X1: max(rect.X1, 0),
		Y1: max(rect.Y1, 0),
		X2: min(rect.X2, buffer.ScreenW-1),
		Y2: min(rect.Y2, buffer.ScreenH-1),
	}
	return rect, rect.X1 <= rect.X2 && rect.Y1 <= rect.Y2
}

// Blit 是裁剪后的源矩形加目标原点。
type Blit struct {
	Source Rect
	Dx, Dy int32
}

// Clip 按 AVG32 的拷贝裁剪规则（sx1<0、dx<0、右/下越界全部修掉）求实际 blit。
func Clip(source Rect, dx, dy int32, sourceWidth, sourceHeight int) (Blit, bool) {
	rect := source.Ordered()
	if rect.X1 < 0 {
		dx -= rect.X1
		rect.X1 = 0
	}
	if rect.Y1 < 0 {
		dy -= rect.Y1
		rect.Y1 = 0
	}
	if rect.X2 > int32(sourceWidth)-1 {
		rect.X2 = int32(sourceWidth) - 1
	}
	if rect.X2 > buffer.ScreenW-1 {
		rect.X2 = buffer.ScreenW - 1
	}
	if rect.Y2 > int32(sourceHeight)-1 {
		rect.Y2 = int32(sourceHeight) - 1
	}
	if rect.Y2 > buffer.ScreenH-1 {
		rect.Y2 = buffer.ScreenH - 1
	}
	if dx < 0 {
		rect.X1 -= dx
		dx = 0
	}
	if dy < 0 {
		rect.Y1 -= dy
		dy = 0
	}
	if dx+(rect.X2-rect.X1) > buffer.ScreenW-1 {
		rect.X2 -= dx + (rect.X2 - rect.X1) - (buffer.ScreenW - 1)
	}
	if dy+(rect.Y2-rect.Y1) > buffer.ScreenH-1 {
		rect.Y2 -= dy + (rect.Y2 - rect.Y1) - (buffer.ScreenH - 1)
	}
	if rect.X1 > rect.X2 || rect.Y1 > rect.Y2 {
		return Blit{}, false
	}
	return Blit{Source: rect, Dx: dx, Dy: dy}, true
}

// Destination 是 blit 落到目标上的矩形。
func (b Blit) Destination() Rect {
	return NewRect(b.Dx, b.Dy, b.Dx+b.Source.X2-b.Source.X1, b.Dy+b.Source.Y2-b.Source.Y1)
}

// Resolve 解析脚本缓冲号：负数寻址缓冲 0 且**不**上屏。
func Resolve(index int32) (slot int, present bool, ok bool) {
	if index < 0 {
		return 0, false, true
	}
	if index < MaxPDT {
		return int(index), true, true
	}
	return 0, false, false
}

// PdtManager 是 32 个槽位的缓冲库加呈现屏幕。
type PdtManager struct {
	slots  [MaxPDT]*buffer.PdtBuffer
	screen []byte
	getput *buffer.PdtBuffer
	// PresentEnabled 在读档重建画面、黑场淡入期间被关掉，避免中间态可见。
	PresentEnabled bool
}

// New 建一个只有缓冲 0 的管理器。
func New() *PdtManager {
	manager := &PdtManager{
		screen:         make([]byte, buffer.Avg32Width*buffer.Avg32Height*3),
		PresentEnabled: true,
	}
	manager.slots[0] = buffer.Screen()
	return manager
}

// Get 取槽位（只读）。
func (m *PdtManager) Get(index int) *buffer.PdtBuffer {
	if index < 0 || index >= MaxPDT {
		return nil
	}
	return m.slots[index]
}

// Set 放回槽位。
func (m *PdtManager) Set(index int, b *buffer.PdtBuffer) {
	if index >= 0 && index < MaxPDT {
		m.slots[index] = b
	}
}

// Take 临时取走槽位（调用方必须 Set 回来）。
func (m *PdtManager) Take(index int) *buffer.PdtBuffer {
	if index < 0 || index >= MaxPDT {
		return nil
	}
	taken := m.slots[index]
	m.slots[index] = nil
	return taken
}

// Ensure 返回槽位，不存在时按 640x480 新建。
func (m *PdtManager) Ensure(index int) *buffer.PdtBuffer {
	if m.slots[index] == nil {
		m.slots[index] = buffer.Screen()
	}
	return m.slots[index]
}

// Display 是缓冲 0（永远存在）。
func (m *PdtManager) Display() *buffer.PdtBuffer { return m.slots[0] }

// Screen 返回已呈现的 RGB 屏幕。
func (m *PdtManager) Screen() []byte { return m.screen }

// Present 把缓冲 0 的一块闭区间区域拷到可见屏幕。
func (m *PdtManager) Present(rect Rect) {
	if !m.PresentEnabled {
		return
	}
	rect, ok := rect.clamped()
	if !ok {
		return
	}
	display := m.slots[0]
	row := int(rect.X2-rect.X1+1) * 3
	for y := rect.Y1; y <= rect.Y2; y++ {
		at := (int(y)*buffer.Avg32Width + int(rect.X1)) * 3
		copy(m.screen[at:at+row], display.RGB[at:at+row])
	}
}

// PresentAll 呈现整屏。
func (m *PdtManager) PresentAll() { m.Present(Full()) }

func (m *PdtManager) afterDraw(index int, update bool, rect Rect) {
	if index == 0 && update {
		m.Present(rect)
	}
}

// blitWith 把裁剪后的 blit 交给 draw；源与目标是同一槽位时先快照源。
func (m *PdtManager) blitWith(source int32, rect Rect, dx, dy int32, destination int32,
	draw func(src *buffer.PdtBuffer, dst *buffer.PdtBuffer, blit Blit)) {
	sourceIndex, _, ok := Resolve(source)
	if !ok {
		return
	}
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	if m.Get(sourceIndex) == nil {
		return
	}
	blit, ok := Clip(rect, dx, dy, m.Get(sourceIndex).Width, m.Get(sourceIndex).Height)
	if !ok {
		return
	}
	if sourceIndex == destinationIndex {
		snapshot := m.Get(sourceIndex).Clone()
		draw(snapshot, m.Ensure(destinationIndex), blit)
	} else {
		sourceBuffer := m.slots[sourceIndex]
		m.slots[sourceIndex] = nil
		draw(sourceBuffer, m.Ensure(destinationIndex), blit)
		m.slots[sourceIndex] = sourceBuffer
	}
	m.afterDraw(destinationIndex, update, blit.Destination())
}

// Copy 是普通拷贝；fade 非 0 时按 (fade+1)/256 与目标交叉淡化，掩码平面照抄。
func (m *PdtManager) Copy(rect Rect, source, dx, dy, destination, fade int32) {
	fade = clamp(fade, 0, 255)
	m.blitWith(source, rect, dx, dy, destination, func(src, dst *buffer.PdtBuffer, blit Blit) {
		forEach(blit, func(sx, sy, tx, ty int32) {
			s := src.At(sx, sy)
			d := dst.At(tx, ty)
			if fade != 0 {
				under := dst.Pixel(d)
				buffer.FadePixel(src.Pixel(s), under, dst.RGB[d*3:d*3+3], 256, uint32(fade+1))
			} else {
				dst.SetPixel(d, src.Pixel(s))
			}
			dst.Mask[d] = src.Mask[s]
		})
	})
}

// MaskCopy 按源掩码合成。
func (m *PdtManager) MaskCopy(rect Rect, source, dx, dy, destination, fade int32) {
	fade = clamp(fade, 0, 255)
	m.blitWith(source, rect, dx, dy, destination, func(src, dst *buffer.PdtBuffer, blit Blit) {
		maskBlit(src, dst, blit, uint32(fade))
	})
}

// MaskCopyFrom 从一个独立缓冲做 MaskCopy（片尾滚动条用）。
func (m *PdtManager) MaskCopyFrom(src *buffer.PdtBuffer, rect Rect, dx, dy, destination, fade int32) {
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	blit, ok := Clip(rect, dx, dy, src.Width, src.Height)
	if !ok {
		return
	}
	fade = clamp(fade, 0, 255)
	fadeValue := uint32(0)
	if fade != 0 {
		fadeValue = uint32(fade + 1)
	}
	maskBlit(src, m.Ensure(destinationIndex), blit, fadeValue)
	m.afterDraw(destinationIndex, update, blit.Destination())
}

// CopyWithMask 把源画到目标**下面**，然后把目标掩码换成源掩码。
func (m *PdtManager) CopyWithMask(rect Rect, source, dx, dy, destination, fade int32) {
	fade = clamp(fade, 0, 255)
	m.blitWith(source, rect, dx, dy, destination, func(src, dst *buffer.PdtBuffer, blit Blit) {
		forEach(blit, func(sx, sy, tx, ty int32) {
			s := src.At(sx, sy)
			d := dst.At(tx, ty)
			underMask := dst.Mask[d]
			dst.Mask[d] = src.Mask[s]
			if fade != 0 {
				buffer.FadeUnder(src.Pixel(s), dst.RGB[d*3:d*3+3], underMask, uint32(fade))
			} else {
				buffer.BlendUnder(src.Pixel(s), dst.RGB[d*3:d*3+3], underMask)
			}
		})
	})
}

// ColorKeyCopy 是色键拷贝：除键色外的像素都搬过去（掩码平面不动）。
func (m *PdtManager) ColorKeyCopy(rect Rect, source, dx, dy, destination int32, key [3]int32) {
	keyColour := [3]byte{byte(clamp(key[0], 0, 255)), byte(clamp(key[1], 0, 255)), byte(clamp(key[2], 0, 255))}
	m.blitWith(source, rect, dx, dy, destination, func(src, dst *buffer.PdtBuffer, blit Blit) {
		forEach(blit, func(sx, sy, tx, ty int32) {
			pixel := src.Pixel(src.At(sx, sy))
			if pixel != keyColour {
				dst.SetPixel(dst.At(tx, ty), pixel)
			}
		})
	})
}

// Swap 交换两块区域的 RGB（不含掩码）。
func (m *PdtManager) Swap(rect Rect, source, dx, dy, destination int32) {
	sourceIndex, _, ok := Resolve(source)
	if !ok {
		return
	}
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	if m.Get(sourceIndex) == nil {
		return
	}
	m.Ensure(destinationIndex)
	blit, ok := Clip(rect, dx, dy, buffer.Avg32Width, buffer.Avg32Height)
	if !ok {
		return
	}
	if sourceIndex == destinationIndex {
		buf := m.Get(sourceIndex)
		forEach(blit, func(sx, sy, tx, ty int32) {
			a := buf.At(sx, sy)
			b := buf.At(tx, ty)
			pa, pb := buf.Pixel(a), buf.Pixel(b)
			buf.SetPixel(a, pb)
			buf.SetPixel(b, pa)
		})
		m.afterDraw(sourceIndex, update, blit.Source)
		m.afterDraw(sourceIndex, update, blit.Destination())
		return
	}
	src := m.slots[sourceIndex]
	m.slots[sourceIndex] = nil
	dst := m.slots[destinationIndex]
	forEach(blit, func(sx, sy, tx, ty int32) {
		a := src.At(sx, sy)
		b := dst.At(tx, ty)
		pa, pb := src.Pixel(a), dst.Pixel(b)
		src.SetPixel(a, pb)
		dst.SetPixel(b, pa)
	})
	m.slots[sourceIndex] = src
	if sourceIndex == 0 {
		m.afterDraw(0, true, blit.Source)
	}
	m.afterDraw(destinationIndex, update, blit.Destination())
}

// AllCopy 是整缓冲拷贝，目标掩码置为全不透明。
func (m *PdtManager) AllCopy(source, destination, fade int32) {
	sourceIndex, _, ok := Resolve(source)
	if !ok {
		return
	}
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	src := m.Get(sourceIndex).Clone()
	if src == nil {
		return
	}
	fade = clamp(fade, 0, 255)
	dst := m.Ensure(destinationIndex)
	width := min(src.Width, dst.Width)
	height := min(src.Height, dst.Height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			s := y*src.Width + x
			d := y*dst.Width + x
			if fade != 0 {
				under := dst.Pixel(d)
				buffer.FadePixel(src.Pixel(s), under, dst.RGB[d*3:d*3+3], 256, uint32(fade+1))
			} else {
				dst.SetPixel(d, src.Pixel(s))
			}
		}
	}
	for i := range dst.Mask {
		dst.Mask[i] = 255
	}
	m.afterDraw(destinationIndex, update, Full())
}

// CopyBackBuffer 把 source 的 RGB 拷到缓冲 0 的同一位置；source 为 0 时
// 等价于只呈现 rect。
func (m *PdtManager) CopyBackBuffer(rect Rect, source int32, update bool) {
	sourceIndex, _, ok := Resolve(source)
	if !ok {
		return
	}
	rect, ok = rect.clamped()
	if !ok {
		return
	}
	if sourceIndex != 0 {
		src := m.Get(sourceIndex)
		if src == nil {
			return
		}
		dst := m.Display()
		for y := rect.Y1; y <= min(rect.Y2, int32(src.Height)-1); y++ {
			for x := rect.X1; x <= min(rect.X2, int32(src.Width)-1); x++ {
				dst.SetPixel(dst.At(x, y), src.Pixel(src.At(x, y)))
			}
		}
	}
	if update {
		m.Present(rect)
	}
}

// FillRect 填色并把掩码置为不透明。
func (m *PdtManager) FillRect(rect Rect, buf int32, colour [3]int32) {
	c := [3]byte{byte(clamp(colour[0], 0, 255)), byte(clamp(colour[1], 0, 255)), byte(clamp(colour[2], 0, 255))}
	m.paint(rect, buf, true, func(dst *buffer.PdtBuffer, index int) {
		dst.SetPixel(index, c)
		dst.Mask[index] = 255
	})
}

// ClearRect 只填颜色，不动掩码。
func (m *PdtManager) ClearRect(rect Rect, buf int32, colour [3]int32) {
	c := [3]byte{byte(clamp(colour[0], 0, 255)), byte(clamp(colour[1], 0, 255)), byte(clamp(colour[2], 0, 255))}
	m.paint(rect, buf, true, func(dst *buffer.PdtBuffer, index int) {
		dst.SetPixel(index, c)
	})
}

// DrawRectLine 画矩形边框。
func (m *PdtManager) DrawRectLine(rect Rect, buf int32, colour [3]int32) {
	index, update, ok := Resolve(buf)
	if !ok {
		return
	}
	rect, ok = rect.clamped()
	if !ok {
		return
	}
	c := [3]byte{byte(clamp(colour[0], 0, 255)), byte(clamp(colour[1], 0, 255)), byte(clamp(colour[2], 0, 255))}
	dst := m.Ensure(index)
	for y := rect.Y1; y <= rect.Y2; y++ {
		for x := rect.X1; x <= rect.X2; x++ {
			if y == rect.Y1 || y == rect.Y2 || x == rect.X1 || x == rect.X2 {
				dst.SetPixel(dst.At(x, y), c)
			}
		}
	}
	m.afterDraw(index, update, rect)
}

// FadeColor 把每个像素往 colour 移动 (count+1)/256。
func (m *PdtManager) FadeColor(rect Rect, buf int32, colour [3]int32, count int32) {
	count = clamp(count, 0, 255) + 1
	m.paint(rect, buf, false, func(dst *buffer.PdtBuffer, index int) {
		pixel := dst.Pixel(index)
		var faded [3]byte
		for channel := 0; channel < 3; channel++ {
			value := int32(pixel[channel])
			faded[channel] = byte(value + (((colour[channel] - value) * count) >> 8))
		}
		dst.SetPixel(index, faded)
	})
}

// ColorMask 把每个通道乘 (c+1)/256。
func (m *PdtManager) ColorMask(rect Rect, buf int32, colour [3]int32) {
	factor := [3]uint32{
		uint32(clamp(colour[0], 0, 255) + 1),
		uint32(clamp(colour[1], 0, 255) + 1),
		uint32(clamp(colour[2], 0, 255) + 1),
	}
	m.paint(rect, buf, false, func(dst *buffer.PdtBuffer, index int) {
		pixel := dst.Pixel(index)
		var tinted [3]byte
		for channel := 0; channel < 3; channel++ {
			tinted[channel] = byte((uint32(pixel[channel]) * factor[channel]) >> 8)
		}
		dst.SetPixel(index, tinted)
	})
}

// Monochrome 转灰度。
func (m *PdtManager) Monochrome(rect Rect, buf int32) {
	m.paint(rect, buf, false, func(dst *buffer.PdtBuffer, index int) {
		pixel := dst.Pixel(index)
		grey := byte((uint32(pixel[0])*299 + uint32(pixel[1])*587 + uint32(pixel[2])*114) / 1000)
		dst.SetPixel(index, [3]byte{grey, grey, grey})
	})
}

// Invert 反色。
func (m *PdtManager) Invert(rect Rect, buf int32) {
	m.paint(rect, buf, false, func(dst *buffer.PdtBuffer, index int) {
		pixel := dst.Pixel(index)
		dst.SetPixel(index, [3]byte{^pixel[0], ^pixel[1], ^pixel[2]})
	})
}

// paint 是对已存在（create 时可为新建）缓冲的逐像素原地编辑。
func (m *PdtManager) paint(rect Rect, buf int32, create bool, edit func(dst *buffer.PdtBuffer, index int)) {
	index, update, ok := Resolve(buf)
	if !ok {
		return
	}
	rect, ok = rect.clamped()
	if !ok {
		return
	}
	var dst *buffer.PdtBuffer
	if create {
		dst = m.Ensure(index)
	} else {
		dst = m.Get(index)
		if dst == nil {
			return
		}
	}
	x2 := min(rect.X2, int32(dst.Width)-1)
	y2 := min(rect.Y2, int32(dst.Height)-1)
	for y := rect.Y1; y <= y2; y++ {
		for x := rect.X1; x <= x2; x++ {
			edit(dst, dst.At(x, y))
		}
	}
	m.afterDraw(index, update, rect)
}

// StretchCopy 是最近邻缩放拷贝。
func (m *PdtManager) StretchCopy(sourceRect Rect, source int32, destinationRect Rect, destination int32) {
	sourceIndex, _, ok := Resolve(source)
	if !ok {
		return
	}
	src := m.Get(sourceIndex)
	if src == nil {
		return
	}
	m.StretchFrom(src, sourceRect, destinationRect, destination)
}

// StretchFrom 从给定缓冲缩放拷贝。
func (m *PdtManager) StretchFrom(src *buffer.PdtBuffer, sourceRect, destinationRect Rect, destination int32) {
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	s := sourceRect.Ordered()
	d := destinationRect.Ordered()
	sw, sh := s.X2-s.X1+1, s.Y2-s.Y1+1
	dw, dh := d.X2-d.X1+1, d.Y2-d.Y1+1
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return
	}
	clip, ok := d.clamped()
	if !ok {
		return
	}
	dst := m.Ensure(destinationIndex)
	for y := clip.Y1; y <= min(clip.Y2, int32(dst.Height)-1); y++ {
		sy := (y-d.Y1)*sh/dh + s.Y1
		if sy < 0 || sy >= int32(src.Height) {
			continue
		}
		for x := clip.X1; x <= min(clip.X2, int32(dst.Width)-1); x++ {
			sx := (x-d.X1)*sw/dw + s.X1
			if sx < 0 || sx >= int32(src.Width) {
				continue
			}
			dst.SetPixel(dst.At(x, y), src.Pixel(src.At(sx, sy)))
		}
	}
	m.afterDraw(destinationIndex, update, clip)
}

// GetRegion 把一块区域存进私有 get/put 缓冲。
func (m *PdtManager) GetRegion(rect Rect, source int32) {
	sourceIndex, _, ok := Resolve(source)
	if !ok {
		return
	}
	src := m.Get(sourceIndex)
	if src == nil {
		return
	}
	rect, ok = rect.clamped()
	if !ok {
		return
	}
	width := int(rect.X2 - rect.X1 + 1)
	height := int(rect.Y2 - rect.Y1 + 1)
	captured := buffer.New(width, height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			s := src.At(rect.X1+int32(x), rect.Y1+int32(y))
			captured.SetPixel(y*width+x, src.Pixel(s))
		}
	}
	m.getput = captured
}

// PutRegion 把捕获的区域写回 (dx, dy)。
func (m *PdtManager) PutRegion(dx, dy int32, destination int32) {
	captured := m.getput
	if captured == nil {
		return
	}
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	blit, ok := Clip(NewRect(0, 0, int32(captured.Width)-1, int32(captured.Height)-1), dx, dy, captured.Width, captured.Height)
	if !ok {
		return
	}
	dst := m.Ensure(destinationIndex)
	forEach(blit, func(sx, sy, tx, ty int32) {
		dst.SetPixel(dst.At(tx, ty), captured.Pixel(captured.At(sx, sy)))
	})
	m.afterDraw(destinationIndex, update, blit.Destination())
}

// LoadFile 装载一张图：image 为 nil（`*`/`?` 工作图名）时把缓冲 1 连同
// 掩码拷到目标；否则把图片贴到目标左上角。
func (m *PdtManager) LoadFile(image *pdt.Image, destination int32) {
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	if image == nil {
		if destinationIndex != 1 {
			working := m.Ensure(1).Clone()
			*m.Ensure(destinationIndex) = *working
		}
	} else {
		m.Ensure(destinationIndex).CopyImage(image)
	}
	m.afterDraw(destinationIndex, update, Full())
}

// LoadBaseFile 同 LoadFile，但结果掩码全不透明。
func (m *PdtManager) LoadBaseFile(image *pdt.Image, destination int32) {
	m.LoadFile(image, destination)
	if destinationIndex, _, ok := Resolve(destination); ok {
		if image != nil || destinationIndex != 1 {
			target := m.Ensure(destinationIndex)
			for i := range target.Mask {
				target.Mask[i] = 255
			}
		}
	}
}

// LoadCopy 把解码后的 PDT 经自身掩码合成到缓冲上。
func (m *PdtManager) LoadCopy(image *pdt.Image, rect Rect, dx, dy, destination int32) {
	destinationIndex, update, ok := Resolve(destination)
	if !ok {
		return
	}
	source := buffer.FromImage(image)
	blit, ok := Clip(rect, dx, dy, source.Width, source.Height)
	if !ok {
		return
	}
	dst := m.Ensure(destinationIndex)
	forEach(blit, func(sx, sy, tx, ty int32) {
		s := source.At(sx, sy)
		d := dst.At(tx, ty)
		if image.HasMask {
			buffer.BlendPixel(source.Pixel(s), dst.RGB[d*3:d*3+3], source.Mask[s])
		} else {
			dst.SetPixel(d, source.Pixel(s))
		}
	})
	m.afterDraw(destinationIndex, update, blit.Destination())
}

// DrawCoverage 将字形覆盖度混合进目标缓冲的 RGB。保持原版的掩码和
// 呈现行为，后续绘图指令继续使用该缓冲的颜色与原有掩码。
func (m *PdtManager) DrawCoverage(buf int, x, y int32, width, height int, coverage []byte, colour [3]byte) {
	dst := m.Get(buf)
	if dst == nil {
		return
	}
	for row := 0; row < height; row++ {
		for column := 0; column < width; column++ {
			alpha := uint32(coverage[row*width+column])
			if alpha == 0 {
				continue
			}
			px, py := x+int32(column), y+int32(row)
			if !dst.Contains(px, py) {
				continue
			}
			at := dst.At(px, py)
			pixel := dst.Pixel(at)
			var blended [3]byte
			for channel := 0; channel < 3; channel++ {
				blended[channel] = byte((uint32(colour[channel])*alpha + uint32(pixel[channel])*(255-alpha)) / 255)
			}
			dst.SetPixel(at, blended)
		}
	}
}

func maskBlit(src, dst *buffer.PdtBuffer, blit Blit, fade uint32) {
	forEach(blit, func(sx, sy, tx, ty int32) {
		s := src.At(sx, sy)
		d := dst.At(tx, ty)
		if fade != 0 {
			under := dst.Pixel(d)
			buffer.FadePixel(src.Pixel(s), under, dst.RGB[d*3:d*3+3], uint32(src.Mask[s]), fade)
		} else {
			buffer.BlendPixel(src.Pixel(s), dst.RGB[d*3:d*3+3], src.Mask[s])
		}
	})
}

// ForEach 按行优先访问裁剪后 blit 的每个 (源 x, 源 y, 目标 x, 目标 y)。
func ForEach(blit Blit, visit func(sx, sy, tx, ty int32)) {
	forEach(blit, visit)
}

func forEach(blit Blit, visit func(sx, sy, tx, ty int32)) {
	for y := blit.Source.Y1; y <= blit.Source.Y2; y++ {
		for x := blit.Source.X1; x <= blit.Source.X2; x++ {
			visit(x, y, blit.Dx+x-blit.Source.X1, blit.Dy+y-blit.Source.Y1)
		}
	}
}

func clamp(value, low, high int32) int32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
