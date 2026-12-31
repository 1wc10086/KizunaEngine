// Package effect 是 AVG32 的屏幕过渡效果
// （对应 Rust crates/avg32/src/effect.rs）。
//
// 一条 Effect 是过渡记录：srcpdt 上的源矩形、dstpdt 上的目标原点、
// 过渡编号 cmd、每步延迟和若干图案参数。EffectRunner.Step 在步进延迟
// 到期（或跳过时立即）推进一步，过渡结束后把 cmd 清零，剧本循环据此
// 轮询。
package effect

import (
	"math"

	"kizuna/enginego/brand/avg32/buffer"
	"kizuna/enginego/brand/avg32/pdtmgr"
)

// Effect 是一条过渡记录（对应 Rust Effect）。
type Effect struct {
	Sx1, Sy1, Sx2, Sy2                 int32
	Dx, Dy                             int32
	Cmd                                int32
	StepTime                           uint32 // 毫秒
	PrevTime                           uint64
	SrcPdt, DstPdt                     int32
	Mask                               int32
	Step                               int32
	CurCount                           int32
	Arg1, Arg2, Arg3, Arg4, Arg5, Arg6 int32
}

// FromSel 解析 #SEL 表的一行：
// sx1, sy1, sx2, sy2, dx, dy, time, cmd, mask, arg2, arg3, arg4, step, arg5, arg6。
// 缺项按 0 处理；源固定为缓冲 1、目标固定为缓冲 0。
func FromSel(values []int32) Effect {
	value := func(index int) int32 {
		if index < len(values) {
			return values[index]
		}
		return 0
	}
	return Effect{
		Sx1:      value(0),
		Sy1:      value(1),
		Sx2:      value(2),
		Sy2:      value(3),
		Dx:       value(4),
		Dy:       value(5),
		StepTime: uint32(max(value(6), 0)),
		Cmd:      value(7),
		Mask:     value(8),
		Arg2:     value(9),
		Arg3:     value(10),
		Arg4:     value(11),
		Step:     value(12),
		Arg5:     value(13),
		Arg6:     value(14),
		SrcPdt:   1,
		DstPdt:   0,
	}
}

// Active 表示过渡还没结束。
func (e *Effect) Active() bool { return e.Cmd != 0 }

func (e *Effect) width() int32  { return e.Sx2 - e.Sx1 }
func (e *Effect) height() int32 { return e.Sy2 - e.Sy1 }

func (e *Effect) wholeDestination() pdtmgr.Rect {
	return pdtmgr.NewRect(e.Dx, e.Dy, e.Dx+e.Sx2-e.Sx1, e.Dy+e.Sy2-e.Sy1)
}

// EffectRunner 保存过渡之间的可变暂存状态：随机线表、扇形角度表和
// 过渡前屏幕的快照。
type EffectRunner struct {
	lines    []int32
	angles   []byte
	snapshot *buffer.PdtBuffer
	// 1000 号过渡最后要重排工作缓冲，而这只可能在源/目标两块缓冲都
	// 放回缓冲库之后进行，所以先记录、由 Step 延后执行。
	panFinish *panFinishState
}

// panFinishState 是 1000 号过渡结束后要做的重排。
type panFinishState struct {
	down  bool
	lines int32
	rect  pdtmgr.Rect
}

var (
	eff4X  = [16]int32{0, 2, 0, 2, 1, 3, 1, 3, 0, 2, 0, 2, 1, 3, 1, 3}
	eff4Y  = [16]int32{0, 2, 2, 0, 1, 3, 3, 1, 1, 3, 3, 1, 0, 2, 2, 0}
	eff61X = [16]int32{0, 1, 2, 3, 3, 3, 3, 2, 1, 0, 0, 0, 1, 2, 2, 1}
	eff61Y = [16]int32{0, 0, 0, 0, 1, 2, 3, 3, 3, 3, 2, 1, 1, 1, 2, 2}
	eff62X = [16]int32{0, 1, 2, 3, 0, 1, 2, 3, 0, 1, 2, 3, 0, 1, 2, 3}
	eff62Y = [16]int32{0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3}
)

// Pair 是一步过渡的源/目标缓冲。源与目标为同一槽位时，源是一份快照，
// 否则原地读写会互相覆盖。
type Pair struct {
	src      *buffer.PdtBuffer
	dst      *buffer.PdtBuffer
	srcIndex int
	dstIndex int
	same     bool
}

func (p *Pair) blend(sx, sy, dx, dy int32) {
	p.blendMasked(sx, sy, dx, dy, sx, sy)
}

// blendMasked 用 src(mx, my) 的掩码合成 src(sx, sy) 到 dst(dx, dy)。
func (p *Pair) blendMasked(sx, sy, dx, dy, mx, my int32) {
	if !p.src.Contains(sx, sy) || !p.dst.Contains(dx, dy) || !p.src.Contains(mx, my) {
		return
	}
	s := p.src.At(sx, sy)
	m := p.src.Mask[p.src.At(mx, my)]
	d := p.dst.At(dx, dy)
	buffer.BlendPixel(p.src.Pixel(s), p.dst.RGB[d*3:d*3+3], m)
}

func (p *Pair) copy(sx, sy, dx, dy int32) {
	if !p.src.Contains(sx, sy) || !p.dst.Contains(dx, dy) {
		return
	}
	s := p.src.At(sx, sy)
	d := p.dst.At(dx, dy)
	p.dst.SetPixel(d, p.src.Pixel(s))
}

// shift 在目标缓冲内部把一个像素搬到另一个像素。
func (p *Pair) shift(fx, fy, tx, ty int32) {
	if !p.dst.Contains(fx, fy) || !p.dst.Contains(tx, ty) {
		return
	}
	from := p.dst.At(fx, fy)
	to := p.dst.At(tx, ty)
	pixel := p.dst.Pixel(from)
	p.dst.SetPixel(to, pixel)
}

func (p *Pair) black(x, y int32) {
	if p.dst.Contains(x, y) {
		at := p.dst.At(x, y)
		p.dst.SetPixel(at, [3]byte{0, 0, 0})
	}
}

// Step 最多推进一步：步进延迟未到（且未跳过）时什么也不做。过渡结束后
// 会把 Cmd 清零。
func (r *EffectRunner) Step(e *Effect, manager *pdtmgr.PdtManager, now uint64, skip bool, random func(n int32) int32) {
	if e.Cmd == 0 {
		return
	}
	elapsed := uint64(0)
	if now >= e.PrevTime {
		elapsed = now - e.PrevTime
	}
	if !skip && elapsed < uint64(e.StepTime) {
		return
	}
	e.PrevTime = now
	srcIndex, _, ok := pdtmgr.Resolve(e.SrcPdt)
	if !ok {
		e.Cmd = 0
		return
	}
	dstIndex, update, ok := pdtmgr.Resolve(e.DstPdt)
	if !ok {
		e.Cmd = 0
		return
	}
	if manager.Get(srcIndex) == nil {
		e.Cmd = 0
		return
	}
	manager.Ensure(dstIndex)
	if e.CurCount == 0 && e.Cmd != 9999 {
		blit, ok := pdtmgr.Clip(
			pdtmgr.NewRect(e.Sx1, e.Sy1, e.Sx2, e.Sy2),
			e.Dx, e.Dy,
			buffer.Avg32Width, buffer.Avg32Height,
		)
		if !ok {
			e.Cmd = 0
			return
		}
		e.Sx1, e.Sy1 = blit.Source.X1, blit.Source.Y1
		e.Sx2, e.Sy2 = blit.Source.X2, blit.Source.Y2
		e.Dx, e.Dy = blit.Dx, blit.Dy
	}
	// 160/163/9999 不是逐像素图案，而是通过缩放原语表达。
	switch e.Cmd {
	case 160, 163, 9999:
		r.stretchFamily(e, manager, dstIndex)
		return
	}
	same := srcIndex == dstIndex
	dst := manager.Take(dstIndex)
	var src *buffer.PdtBuffer
	if same {
		// 同一槽位时 Rust 是 Vec 的深拷贝；Go 必须 Clone，切片头复制会写坏快照。
		src = dst.Clone()
	} else {
		src = manager.Take(srcIndex)
	}
	pair := &Pair{src: src, dst: dst, srcIndex: srcIndex, dstIndex: dstIndex, same: same}
	backup := false
	region := r.run(e, pair, manager, random, &backup)
	if !same {
		manager.Set(srcIndex, pair.src)
	}
	manager.Set(dstIndex, pair.dst)
	if r.panFinish != nil {
		finish := r.panFinish
		r.panFinish = nil
		rect := finish.rect
		if finish.down {
			manager.Copy(pdtmgr.NewRect(rect.X1, rect.Y1, rect.X2, rect.Y2-finish.lines), 1, rect.X1, rect.Y1+finish.lines, 1, 0)
			manager.Copy(pdtmgr.NewRect(rect.X1, rect.Y2-finish.lines+1, rect.X2, rect.Y2), 3, rect.X1, rect.Y1, 1, 0)
		} else {
			manager.Copy(pdtmgr.NewRect(rect.X1, rect.Y1+finish.lines, rect.X2, rect.Y2), 1, rect.X1, rect.Y1, 1, 0)
			manager.Copy(pdtmgr.NewRect(rect.X1, rect.Y1, rect.X2, rect.Y1+finish.lines-1), 3, rect.X1, rect.Y2-finish.lines+1, 1, 0)
		}
	}
	if dstIndex == 0 && update {
		manager.Present(region)
	}
	if backup {
		manager.AllCopy(0, 3, 0)
	}
}

// run 执行一步图案绘制，返回本步触及的目标区域。
func (r *EffectRunner) run(e *Effect, p *Pair, manager *pdtmgr.PdtManager, random func(n int32) int32, backup *bool) pdtmgr.Rect {
	w := e.width()
	h := e.height()
	whole := e.wholeDestination()
	switch e.Cmd {
	case 0:
		e.Cmd = 0
		return whole
	case 4, 5:
		phase := phaseIndex(e.CurCount, 15)
		for y := e.Sy1 + eff4Y[phase]; y <= e.Sy2; y += 4 {
			for x := e.Sx1 + eff4X[phase]; x <= e.Sx2; x += 4 {
				p.blend(x, y, e.Dx+x-e.Sx1, e.Dy+y-e.Sy1)
			}
		}
		e.CurCount++
		if e.CurCount >= 16 {
			e.Cmd = 0
			*backup = true
		}
		return whole
	case 10, 11:
		if e.Step == 0 {
			e.Step = 1
		}
		for y := e.CurCount * e.Step; y < (e.CurCount+1)*e.Step; y++ {
			if y <= h {
				var sy, ty int32
				if e.Cmd == 10 {
					sy, ty = e.Sy1+y, e.Dy+y
				} else {
					sy, ty = e.Sy2-y, e.Dy+h-y
				}
				for x := e.Sx1; x <= e.Sx2; x++ {
					p.blend(x, sy, e.Dx+x-e.Sx1, ty)
				}
			} else {
				e.Cmd = 0
			}
		}
		e.CurCount++
		return whole
	case 12, 13:
		if e.Step == 0 {
			e.Step = 1
		}
		for x := e.CurCount * e.Step; x < (e.CurCount+1)*e.Step; x++ {
			if x <= w {
				var sx, tx int32
				if e.Cmd == 12 {
					sx, tx = e.Sx1+x, e.Dx+x
				} else {
					sx, tx = e.Sx2-x, e.Dx+w-x
				}
				for y := e.Sy1; y <= e.Sy2; y++ {
					p.blend(sx, y, tx, e.Dy+y-e.Sy1)
				}
			} else {
				e.Cmd = 0
			}
		}
		e.CurCount++
		return whole
	case 15, 16, 17, 18:
		if e.Step == 0 {
			e.Step = 1
		}
		span := w
		if e.Cmd <= 16 {
			span = h
		}
		e.CurCount += e.Step
		if e.CurCount > span {
			e.Step -= e.CurCount - (span + 1)
			e.CurCount = span
		}
		c := e.CurCount
		step := e.Step
		switch e.Cmd {
		case 15:
			for y := e.Dy + h; y >= e.Dy; y-- {
				if y-step < e.Dy {
					sy := e.Sy2 - (e.Dy - (y - c))
					for x := int32(0); x <= w; x++ {
						p.copy(e.Sx1+x, sy, e.Dx+x, y)
					}
				} else {
					for x := int32(0); x <= w; x++ {
						p.shift(e.Dx+x, y-step, e.Dx+x, y)
					}
				}
			}
		case 16:
			for y := e.Dy; y <= e.Dy+h; y++ {
				if y+step > e.Dy+h {
					sy := e.Sy1 + y + c - (e.Dy + h)
					for x := int32(0); x <= w; x++ {
						p.copy(e.Sx1+x, sy, e.Dx+x, y)
					}
				} else {
					for x := int32(0); x <= w; x++ {
						p.shift(e.Dx+x, y+step, e.Dx+x, y)
					}
				}
			}
		case 17:
			for x := e.Dx + w; x >= e.Dx; x-- {
				if x-step < e.Dx {
					sx := e.Sx2 - (e.Dx - (x - c))
					for y := int32(0); y <= h; y++ {
						p.copy(sx, e.Sy1+y, x, e.Dy+y)
					}
				} else {
					for y := int32(0); y <= h; y++ {
						p.shift(x-step, e.Dy+y, x, e.Dy+y)
					}
				}
			}
		default: // 18
			for x := e.Dx; x <= e.Dx+w; x++ {
				if x+step > e.Dx+w {
					sx := e.Sx1 + x + c - (e.Dx + w)
					for y := int32(0); y <= h; y++ {
						p.copy(sx, e.Sy1+y, x, e.Dy+y)
					}
				} else {
					for y := int32(0); y <= h; y++ {
						p.shift(x+step, e.Dy+y, x, e.Dy+y)
					}
				}
			}
		}
		if e.CurCount >= span {
			e.Cmd = 0
		}
		return whole
	case 20, 21, 22, 23:
		if e.Step == 0 {
			e.Step = 1
		}
		span := w
		if e.Cmd <= 21 {
			span = h
		}
		e.CurCount += e.Step
		if e.CurCount > span {
			e.Step -= e.CurCount - (span + 1)
			e.CurCount = span
		}
		c := e.CurCount
		switch e.Cmd {
		case 20:
			for y := e.Dy + h; y >= e.Dy; y-- {
				if y-c < e.Dy {
					sy := e.Sy2 - (e.Dy - (y - c))
					for x := int32(0); x <= w; x++ {
						p.copy(e.Sx1+x, sy, e.Dx+x, y)
					}
				}
			}
		case 21:
			for y := e.Dy; y <= e.Dy+h; y++ {
				if y+c > e.Dy+h {
					sy := e.Sy1 + y + c - (e.Dy + h)
					for x := int32(0); x <= w; x++ {
						p.copy(e.Sx1+x, sy, e.Dx+x, y)
					}
				}
			}
		case 22:
			for x := e.Dx + w; x >= e.Dx; x-- {
				if x-c < e.Dx {
					sx := e.Sx2 - (e.Dx - (x - c))
					for y := int32(0); y <= h; y++ {
						p.copy(sx, e.Sy1+y, x, e.Dy+y)
					}
				}
			}
		default: // 23
			for x := e.Dx; x <= e.Dx+w; x++ {
				if x+c > e.Dx+w {
					sx := e.Sx1 + x + c - (e.Dx + w)
					for y := int32(0); y <= h; y++ {
						p.copy(sx, e.Sy1+y, x, e.Dy+y)
					}
				}
			}
		}
		if e.CurCount >= span {
			e.Cmd = 0
		}
		return whole
	case 25, 26, 45:
		c := e.CurCount
		n := c
		if e.Cmd == 26 {
			n = max(w, h)/2 - c
		}
		xx, yy := w/2-n, h/2-n
		xx2, yy2 := w/2+n+1, h/2+n+1
		left, top, right, bottom := true, true, true, true
		if xx < 0 {
			xx = 0
			left = false
		}
		if yy < 0 {
			yy = 0
			top = false
		}
		if xx2 > w {
			xx2 = w
			right = false
		}
		if yy2 > h {
			yy2 = h
			bottom = false
		}
		hline := func(y, from, to int32) {
			for x := from; x <= to; x++ {
				p.blend(e.Sx1+x, e.Sy1+y, e.Dx+x, e.Dy+y)
			}
		}
		switch e.Cmd {
		case 25:
			hline(yy, xx, xx2)
			hline(yy2, xx, xx2)
			for y := yy; y <= yy2; y++ {
				p.blend(e.Sx1+xx, e.Sy1+y, e.Dx+xx, e.Dy+y)
				p.blend(e.Sx1+xx2, e.Sy1+y, e.Dx+xx2, e.Dy+y)
			}
		case 26:
			if top {
				hline(yy, xx, xx2)
			}
			if bottom {
				hline(yy2, xx, xx2)
			}
			for y := yy; y <= yy2; y++ {
				if left {
					p.blend(e.Sx1+xx, e.Sy1+y, e.Dx+xx, e.Dy+y)
				}
				if right {
					p.blend(e.Sx1+xx2, e.Sy1+y, e.Dx+xx2, e.Dy+y)
				}
			}
		default: // 45
			if top {
				hline(yy, 0, w/2)
			}
			if bottom {
				hline(yy2, w/2, w)
			}
			if right {
				for y := int32(0); y <= h/2; y++ {
					p.blend(e.Sx1+xx2, e.Sy1+y, e.Dx+xx2, e.Dy+y)
				}
			}
			if left {
				for y := h / 2; y <= h; y++ {
					p.blend(e.Sx1+xx, e.Sy1+y, e.Dx+xx, e.Dy+y)
				}
			}
		}
		e.CurCount++
		finished := e.CurCount > w/2 && e.CurCount > h/2
		if e.Cmd == 26 {
			finished = n <= 0
		}
		if finished {
			e.Cmd = 0
		}
		return whole
	case 30:
		x := (e.Sx1 + e.CurCount) &^ 1
		if x >= e.Sx1 && x <= e.Sx2 {
			for y := e.Sy1; y <= e.Sy2; y++ {
				p.blend(x, y, x-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
			}
		}
		x = ((e.Sx2 - e.CurCount) &^ 1) + 1
		if x >= e.Sx1 && x <= e.Sx2 {
			for y := e.Sy1; y <= e.Sy2; y++ {
				p.blend(x, y, x-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
			}
		}
		if e.CurCount > w {
			e.Cmd = 0
		}
		e.CurCount += 2
		return whole
	case 31:
		y := (e.Sy1 + e.CurCount) &^ 1
		if y >= e.Sy1 && y <= e.Sy2 {
			for x := e.Sx1; x <= e.Sx2; x++ {
				p.blend(x, y, x-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
			}
		}
		y = ((e.Sy2 - e.CurCount) &^ 1) + 1
		if y >= e.Sy1 && y <= e.Sy2 {
			for x := e.Sx1; x <= e.Sx2; x++ {
				p.blend(x, y, x-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
			}
		}
		if e.CurCount > h {
			e.Cmd = 0
		}
		e.CurCount += 2
		return whole
	case 35, 36:
		if e.Step == 0 {
			e.Step = 32
		}
		if e.Arg5 == 0 {
			e.Arg5 = 1
		}
		if e.CurCount == 0 {
			r.snapshot = p.dst.Clone()
		}
		// Rust 每步 clone；这里只读 old，复用指针即可。
		old := r.snapshot
		if old == nil {
			e.Cmd = 0
			return whole
		}
		span := h
		if e.Cmd == 35 {
			span = w
		}
		e.CurCount = min(e.CurCount+e.Step, span)
		c := e.CurCount
		// overOld 先垫上过渡前的旧像素，再按掩码合成源像素。
		overOld := func(sx, sy, tx, ty int32) {
			if !p.src.Contains(sx, sy) || !p.dst.Contains(tx, ty) || !old.Contains(tx, ty) {
				return
			}
			s := p.src.At(sx, sy)
			under := old.Pixel(old.At(tx, ty))
			d := p.dst.At(tx, ty)
			p.dst.SetPixel(d, under)
			buffer.BlendPixel(p.src.Pixel(s), p.dst.RGB[d*3:d*3+3], p.src.Mask[s])
		}
		if e.Cmd == 35 {
			for y := int32(0); y <= h; y++ {
				for i := int32(0); i <= c; i++ {
					if (y/e.Arg5)&1 != 0 {
						overOld(e.Sx1+i, e.Sy1+y, e.Dx+w-c+i, e.Dy+y)
					} else {
						overOld(e.Sx2-c+i, e.Sy1+y, e.Dx+i, e.Dy+y)
					}
				}
			}
		} else {
			for x := int32(0); x <= w; x++ {
				for i := int32(0); i <= c; i++ {
					if (x/e.Arg5)&1 != 0 {
						overOld(e.Sx1+x, e.Sy1+i, e.Dx+x, e.Dy+h-c+i)
					} else {
						overOld(e.Sx1+x, e.Sy2-c+i, e.Dx+x, e.Dy+i)
					}
				}
			}
		}
		if c >= span {
			e.Cmd = 0
			r.snapshot = nil
		}
		return whole
	case 40:
		// 40 从中心向四周扩张：先画上下两条横线和左右两条竖线，随步数增长，
		// 收尾时再补齐中心条带以外的全部区域。
		maxx := max(w/2, 1)
		xx := w/2 + e.Sx1
		yy := h/2 + e.Sy1
		yy2 := ((e.CurCount + 1) * 19) / maxx
		c := e.CurCount
		mapPoint := func(x, y int32) (int32, int32) {
			return x - e.Sx1 + e.Dx, y - e.Sy1 + e.Dy
		}
		for _, row := range [2]int32{yy - yy2, yy + yy2 + 1} {
			if row >= e.Sy1 && row <= e.Sy2 {
				for x := xx - c; x <= xx+c+1; x++ {
					tx, ty := mapPoint(x, row)
					p.blend(x, row, tx, ty)
				}
			}
		}
		for _, column := range [2]int32{xx - c, xx + c + 1} {
			for y := yy - yy2; y <= yy+yy2+1; y++ {
				tx, ty := mapPoint(column, y)
				p.blend(column, y, tx, ty)
			}
		}
		e.CurCount++
		if e.CurCount >= maxx {
			for y := e.Sy1; y <= e.Sy2; y++ {
				if y < yy-19 || y > yy+20 {
					for x := e.Sx1; x <= e.Sx2; x++ {
						tx, ty := mapPoint(x, y)
						p.blend(x, y, tx, ty)
					}
				}
			}
			e.Cmd = 0
		}
		return whole
	case 41:
		// 41 从四周向中心收拢，和 40 互补：第一步先把中心条带以外一次画完，
		// 之后条带逐渐变窄、左右竖线向内移，才不会留下永远画不到的区域。
		maxx := max(w/2, 1)
		yy := h/2 + e.Sy1
		yy2 := 19 - ((e.CurCount+1)*19)/maxx
		mapPoint := func(x, y int32) (int32, int32) {
			return x - e.Sx1 + e.Dx, y - e.Sy1 + e.Dy
		}
		if e.CurCount == 0 {
			for y := e.Sy1; y <= e.Sy2; y++ {
				if y < yy-19 || y > yy+20 {
					for x := e.Sx1; x <= e.Sx2; x++ {
						tx, ty := mapPoint(x, y)
						p.blend(x, y, tx, ty)
					}
				}
			}
		}
		for _, row := range [2]int32{yy - yy2, yy + yy2 + 1} {
			if row >= e.Sy1 && row <= e.Sy2 {
				for x := e.Sx1; x <= e.Sx2; x++ {
					tx, ty := mapPoint(x, row)
					p.blend(x, row, tx, ty)
				}
			}
		}
		for _, column := range [2]int32{e.Sx1 + e.CurCount, e.Sx2 - e.CurCount} {
			for y := e.Sy1; y <= e.Sy2; y++ {
				tx, ty := mapPoint(column, y)
				p.blend(column, y, tx, ty)
			}
		}
		e.CurCount++
		if e.CurCount >= maxx {
			e.Cmd = 0
		}
		return whole
	case 50:
		if e.Step == 0 {
			e.Step = 16
		}
		if e.CurCount == 0 {
			r.snapshot = p.dst.Clone()
		}
		// Rust 每步 clone；这里只读 old，复用指针即可。
		old := r.snapshot
		if old == nil {
			e.Cmd = 0
			return whole
		}
		e.CurCount++
		fade := uint32(clamp((e.CurCount<<8)/e.Step, 0, 256))
		for y := e.Sy1; y <= e.Sy2; y++ {
			for x := e.Sx1; x <= e.Sx2; x++ {
				tx, ty := x-e.Sx1+e.Dx, y-e.Sy1+e.Dy
				if !p.src.Contains(x, y) || !p.dst.Contains(tx, ty) {
					continue
				}
				s := p.src.At(x, y)
				d := p.dst.At(tx, ty)
				under := old.Pixel(d)
				buffer.FadePixel(p.src.Pixel(s), under, p.dst.RGB[d*3:d*3+3], uint32(p.src.Mask[s]), fade)
			}
		}
		if e.CurCount >= e.Step {
			e.Cmd = 0
			r.snapshot = nil
			*backup = true
		}
		return whole
	case 54:
		if e.Step == 0 {
			e.Step = 16
		}
		high := (0x100 * (e.CurCount + 1)) / e.Step
		low := (0x100 * e.CurCount) / e.Step
		for y := e.Sy1; y <= e.Sy2; y++ {
			for x := e.Sx1; x <= e.Sx2; x++ {
				tx, ty := x-e.Sx1+e.Dx, y-e.Sy1+e.Dy
				if !p.src.Contains(x, y) || !p.dst.Contains(tx, ty) {
					continue
				}
				s := p.src.At(x, y)
				d := p.dst.At(tx, ty)
				pixel := p.src.Pixel(s)
				if e.Arg5 != 0 {
					pixel = p.dst.Pixel(d)
				}
				luminance := (int32(pixel[0])*299 + int32(pixel[1])*587 + int32(pixel[2])*114) / 1000
				if luminance >= low && luminance < high {
					p.dst.SetPixel(d, p.src.Pixel(s))
				}
			}
		}
		e.CurCount++
		if e.CurCount >= e.Step {
			e.Cmd = 0
			*backup = true
		}
		return whole
	case 60, 61, 62, 63:
		c := phaseIndex(e.CurCount, 15)
		var ox, oy int32
		switch e.Cmd {
		case 60:
			ox, oy = eff4X[c], eff4Y[c]
		case 61:
			ox, oy = eff61X[c], eff61Y[c]
		case 62:
			ox, oy = eff62X[c], eff62Y[c]
		default: // 63 是 61 的逆序
			ox, oy = eff61X[15-c], eff61Y[15-c]
		}
		for yy := e.Sy1 + oy*4; yy <= e.Sy2; yy += 16 {
			for y := yy; y < min(yy+4, e.Sy2+1); y++ {
				for xx := e.Sx1 + ox*4; xx <= e.Sx2; xx += 16 {
					for x := xx; x < min(xx+4, e.Sx2+1); x++ {
						p.blend(x, y, x-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
					}
				}
			}
		}
		e.CurCount++
		if e.CurCount >= 16 {
			*backup = e.Cmd == 60
			e.Cmd = 0
		}
		return whole
	case 70, 71, 72, 73, 80, 81, 82, 83:
		if e.Step == 0 {
			e.Step = 32
		}
		if e.Arg5 == 0 {
			e.Arg5 = 64
		}
		horizontal := e.Cmd == 70 || e.Cmd == 71 || e.Cmd == 80 || e.Cmd == 81
		count := int(w + 1)
		span := h
		if horizontal {
			count = int(h + 1)
			span = w
		}
		// 每条线有独立的随机起点，position 到 10000 表示该线已完成。
		if e.CurCount == 0 || len(r.lines) != count {
			r.lines = make([]int32, count)
			for i := range r.lines {
				r.lines[i] = -(e.Step * random(e.Arg5))
			}
		}
		finished := 0
		for line := 0; line < count; line++ {
			position := r.lines[line]
			if position != 10000 {
				position += e.Step
				r.lines[line] = position
				if position > 0 {
					from := max(position-e.Step, 0)
					to := min(position, span)
					i := int32(line)
					switch e.Cmd {
					case 70:
						for x := from; x <= to; x++ {
							p.blend(e.Sx1+x, e.Sy1+i, e.Dx+x, e.Dy+i)
						}
					case 71:
						for k := int32(0); k <= to-from; k++ {
							p.blend(e.Sx2-to+k, e.Sy1+i, e.Dx+w-to+k, e.Dy+i)
						}
					case 72:
						for y := from; y <= to; y++ {
							p.blend(e.Sx1+i, e.Sy1+y, e.Dx+i, e.Dy+y)
						}
					case 73:
						for k := int32(0); k <= to-from; k++ {
							p.blend(e.Sx1+i, e.Sy2-to+k, e.Dx+i, e.Dy+h-to+k)
						}
					case 80:
						for k := int32(0); k <= to; k++ {
							p.blendMasked(e.Sx2-to+k, e.Sy1+i, e.Dx+k, e.Dy+i, e.Sx1+k, e.Sy1+i)
						}
					case 81:
						for k := int32(0); k <= to; k++ {
							p.blendMasked(e.Sx1+k, e.Sy1+i, e.Dx+w-to+k, e.Dy+i, e.Sx2-to+k, e.Sy1+i)
						}
					case 82:
						for k := int32(0); k <= to; k++ {
							p.blendMasked(e.Sx1+i, e.Sy2-to+k, e.Dx+i, e.Dy+k, e.Sx1+i, e.Sy1+k)
						}
					default: // 83
						for k := int32(0); k <= to; k++ {
							p.blendMasked(e.Sx1+i, e.Sy1+k, e.Dx+i, e.Dy+h-to+k, e.Sx1+i, e.Sy2-to+k)
						}
					}
					if to == span {
						r.lines[line] = 10000
					}
				}
			}
			if r.lines[line] == 10000 {
				finished++
			}
		}
		e.CurCount++
		if finished == count {
			e.Cmd = 0
			r.lines = nil
		}
		return whole
	case 100, 101, 102, 103:
		if e.Step <= 0 {
			e.Step = 16
		}
		offset := e.Step - e.CurCount - 1
		if e.Cmd == 100 || e.Cmd == 102 {
			offset = e.CurCount
		}
		if e.Cmd <= 101 {
			for x := e.Sx1; x <= e.Sx2; x += e.Step {
				sx := x + offset
				if sx <= e.Sx2 {
					for y := e.Sy1; y <= e.Sy2; y++ {
						p.blend(sx, y, sx-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
					}
				}
			}
		} else {
			for y := e.Sy1; y <= e.Sy2; y += e.Step {
				sy := y + offset
				if sy <= e.Sy2 {
					for x := e.Sx1; x <= e.Sx2; x++ {
						p.blend(x, sy, x-e.Sx1+e.Dx, sy-e.Sy1+e.Dy)
					}
				}
			}
		}
		e.CurCount++
		if e.CurCount >= e.Step {
			e.Cmd = 0
		}
		return whole
	case 110, 111:
		if e.Step == 0 {
			e.Step = 1
		}
		columns := e.Cmd == 110
		lo, hi, half := e.Sy1, e.Sy2, h/2
		if columns {
			lo, hi, half = e.Sx1, e.Sx2, w/2
		}
		for n := int32(0); n < e.Step; n++ {
			dif := e.CurCount + n
			var first, second int32
			if e.Arg5 != 0 {
				first = dif + lo
				second = hi - dif
			} else {
				first = half + lo - dif
				second = half + lo + dif
			}
			for _, line := range [2]int32{first, second} {
				if line < lo || line > hi {
					continue
				}
				if columns {
					for y := e.Sy1; y <= e.Sy2; y++ {
						p.blend(line, y, line-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
					}
				} else {
					for x := e.Sx1; x <= e.Sx2; x++ {
						p.blend(x, line, x-e.Sx1+e.Dx, line-e.Sy1+e.Dy)
					}
				}
			}
		}
		e.CurCount += e.Step
		// 停在正中会让奇数尺寸的区域剩下一行，必须等两半都到达边缘。
		if e.CurCount > (hi-lo)-half {
			e.Cmd = 0
		}
		return whole
	case 112, 113:
		if e.Step == 0 {
			e.Step = 1
		}
		columns := e.Cmd == 112
		half := h / 2
		if columns {
			half = w / 2
		}
		e.CurCount = min(e.CurCount+e.Step, half)
		c := e.CurCount
		lineCopy := func(from, to int32) {
			if columns {
				for y := int32(0); y <= h; y++ {
					p.copy(e.Sx1+from, e.Sy1+y, e.Dx+to, e.Dy+y)
				}
			} else {
				for x := int32(0); x <= w; x++ {
					p.copy(e.Sx1+x, e.Sy1+from, e.Dx+x, e.Dy+to)
				}
			}
		}
		if e.Arg5 != 0 {
			for i := half - c; i <= half; i++ {
				lineCopy(i, i-(half-c))
			}
			for i := half; i <= half+c; i++ {
				lineCopy(i, i+half-c)
			}
		} else {
			span := h
			if columns {
				span = w
			}
			for i := half - c; i <= half; i++ {
				lineCopy(i-(half-c), i)
			}
			for i := half; i <= min(half+c+(span-2*half), span); i++ {
				lineCopy(i+half-c, i)
			}
		}
		if e.CurCount >= half {
			e.Cmd = 0
		}
		return whole
	case 114, 115:
		if e.Step == 0 {
			e.Step = 1
		}
		columns := e.Cmd == 114
		span := h
		if columns {
			span = w
		}
		half := span / 2
		if e.CurCount+e.Step >= half {
			e.Step = half - e.CurCount
		}
		c := e.CurCount
		step := e.Step
		fromSource := func(source, to int32) {
			if columns {
				for y := int32(0); y <= h; y++ {
					p.copy(e.Sx1+source, e.Sy1+y, e.Dx+to, e.Dy+y)
				}
			} else {
				for x := int32(0); x <= w; x++ {
					p.copy(e.Sx1+x, e.Sy1+source, e.Dx+x, e.Dy+to)
				}
			}
		}
		fromSelf := func(from, to int32) {
			if columns {
				for y := int32(0); y <= h; y++ {
					p.shift(e.Dx+from, e.Dy+y, e.Dx+to, e.Dy+y)
				}
			} else {
				for x := int32(0); x <= w; x++ {
					p.shift(e.Dx+x, e.Dy+from, e.Dx+x, e.Dy+to)
				}
			}
		}
		if e.Arg5 != 0 {
			for i := half; i >= 0; i-- {
				if i <= step {
					fromSource(half-(c+step-i), i)
				} else {
					fromSelf(i-step, i)
				}
			}
			for i := half + 1; i <= span; i++ {
				if i >= span-step {
					fromSource(half+c+(i-(span-step)), i)
				} else {
					fromSelf(i+step, i)
				}
			}
		} else {
			for i := int32(0); i <= half; i++ {
				if i >= half-step {
					fromSource(c+(i-(half-step)), i)
				} else {
					fromSelf(i+step, i)
				}
			}
			for i := span; i >= half+1; i-- {
				if i <= half+step {
					fromSource(span-(c+(half+step-i)), i)
				} else {
					fromSelf(i-step, i)
				}
			}
		}
		e.CurCount += step
		if e.CurCount >= half {
			e.Cmd = 0
		}
		return whole
	case 120, 121, 122, 123:
		if e.Step <= 0 {
			e.Step = 16
		}
		columns := e.Cmd <= 121
		forward := e.Cmd == 120 || e.Cmd == 122
		lo, hi := e.Sy1, e.Sy2
		if columns {
			lo, hi = e.Sx1, e.Sx2
		}
		n := int32(0)
		line := hi
		if forward {
			line = lo
		}
		for (forward && line <= hi) || (!forward && line >= lo) {
			dif := e.CurCount - n
			target := line - dif
			if forward {
				target = line + dif
			}
			if dif >= 0 && dif < e.Step && target >= lo && target <= hi {
				if columns {
					for y := e.Sy1; y <= e.Sy2; y++ {
						p.blend(target, y, target-e.Sx1+e.Dx, y-e.Sy1+e.Dy)
					}
				} else {
					for x := e.Sx1; x <= e.Sx2; x++ {
						p.blend(x, target, x-e.Sx1+e.Dx, target-e.Sy1+e.Dy)
					}
				}
			}
			if forward {
				line += e.Step
			} else {
				line -= e.Step
			}
			n++
		}
		e.CurCount++
		span := h
		if columns {
			span = w
		}
		if e.CurCount >= span/e.Step+e.Step {
			e.Cmd = 0
		}
		return whole
	case 150:
		if e.Step <= 0 {
			e.Step = 1
		}
		maxx := int(max(w+1, 1))
		maxy := int(max(h+1, 1))
		if e.CurCount == 0 || len(r.angles) != maxx*maxy {
			r.angles = fanTable(maxx, maxy, e.Step)
		}
		for y := 0; y < maxy; y++ {
			for x := 0; x < maxx; x++ {
				if int32(r.angles[y*maxx+x]) == e.CurCount {
					p.blend(e.Sx1+int32(x), e.Sy1+int32(y), e.Dx+int32(x), e.Dy+int32(y))
				}
			}
		}
		e.CurCount++
		if e.CurCount*e.Step >= 90 {
			e.Cmd = 0
			*backup = true
			r.angles = nil
		}
		return whole
	case 170:
		// 3 号槽位是波浪缓冲：先把当前目标存进去，中段把源画面按波纹
		// 逐行写回，末段再按正弦位移整行搬出来。
		if e.CurCount == 0 {
			e.Arg5 = 0
			manager.Set(3, p.dst.Clone())
		}
		wave := manager.Get(3).Clone()
		if wave == nil {
			wave = p.dst.Clone()
		}
		if e.CurCount <= 63 {
			e.Arg5 += 10
		} else if e.CurCount >= 104 {
			e.Arg5 -= 10
		} else {
			n := (e.CurCount - 64) << 2
			for y := e.Sy1 + n; y <= e.Sy2; y += 160 {
				for row := y; row < min(y+4, e.Sy2+1); row++ {
					for x := e.Sx1; x <= e.Sx2; x++ {
						if p.src.Contains(x, row) && wave.Contains(x, row) {
							pixel := p.src.Pixel(p.src.At(x, row))
							wave.SetPixel(wave.At(x, row), pixel)
						}
					}
				}
			}
			manager.Set(3, wave.Clone())
		}
		angle := (e.CurCount % 90) << 2
		for k := int32(0); k <= h; k += 4 {
			shift := int32(float64(e.Arg5) * math.Sin(float64(angle)*math.Pi/180))
			for row := k; row < min(k+4, h+1); row++ {
				sy := e.Sy1 + row
				for x := int32(0); x <= w; x++ {
					source := x - shift
					tx, ty := e.Dx+x, e.Dy+row
					if source >= 0 && source <= w && wave.Contains(e.Sx1+source, sy) {
						pixel := wave.Pixel(wave.At(e.Sx1+source, sy))
						if p.dst.Contains(tx, ty) {
							p.dst.SetPixel(p.dst.At(tx, ty), pixel)
						}
					} else {
						p.black(tx, ty)
					}
				}
			}
			angle = (angle + 4) % 360
		}
		e.CurCount++
		if e.CurCount >= 168 {
			e.Cmd = 0
		}
		return whole
	case 180:
		maxx := int(max((w+16)>>4, 1))
		maxy := int(max((h+16)>>4, 1))
		if e.CurCount == 0 || len(r.lines) != maxx*maxy {
			r.lines = make([]int32, maxx*maxy)
			for i := range r.lines {
				r.lines[i] = random(32)
			}
		}
		for by := 0; by < maxy; by++ {
			for bx := 0; bx < maxx; bx++ {
				if r.lines[by*maxx+bx] != e.CurCount {
					continue
				}
				for y := int32(0); y < 16; y++ {
					for x := int32(0); x < 16; x++ {
						ox, oy := int32(bx)*16+x, int32(by)*16+y
						if ox <= w && oy <= h {
							p.blend(e.Sx1+ox, e.Sy1+oy, e.Dx+ox, e.Dy+oy)
						}
					}
				}
			}
		}
		e.CurCount++
		if e.CurCount >= 32 {
			e.Cmd = 0
			*backup = true
			r.lines = nil
		}
		return whole
	case 1000:
		if e.Step == 0 {
			e.Step = 16
		}
		if e.CurCount == 0 {
			manager.Set(3, p.dst.Clone())
		}
		e.CurCount += e.Step
		if e.CurCount > e.Arg6 {
			e.Step -= e.CurCount - e.Arg6
			e.CurCount = e.Arg6
		}
		c, step := e.CurCount, e.Step
		height := e.Sy2 - e.Sy1
		if e.Arg4 != 0 {
			for y := e.Sy2; y >= e.Sy1; y-- {
				for x := e.Sx1; x <= e.Sx2; x++ {
					if y-step < e.Sy1 {
						p.copy(x, e.Sy2-c+(y-e.Sy1), x, y)
					} else {
						p.shift(x, y-step, x, y)
					}
				}
			}
		} else {
			for y := e.Sy1; y <= e.Sy2; y++ {
				for x := e.Sx1; x <= e.Sx2; x++ {
					if y+step > e.Sy2 {
						p.copy(x, y+c-height, x, y)
					} else {
						p.shift(x, y+step, x, y)
					}
				}
			}
		}
		if e.CurCount >= e.Arg6 {
			e.Cmd = 0
			// 重排要等源/目标两块缓冲都放回缓冲库之后才能做，
			// 否则会改到还被 Pair 占用的内容，所以交给 Step 延后执行。
			r.panFinish = &panFinishState{
				down:  e.Arg4 != 0,
				lines: e.Arg6,
				rect:  pdtmgr.NewRect(e.Sx1, e.Sy1, e.Sx2, e.Sy2),
			}
		}
		return pdtmgr.NewRect(e.Sx1, e.Sy1, e.Sx2, e.Sy2)
	default:
		// 未知过渡也必须显示新画面：立刻整块画出来。
		for y := e.Sy1; y <= e.Sy2; y++ {
			for x := e.Sx1; x <= e.Sx2; x++ {
				p.blend(x, y, e.Dx+x-e.Sx1, e.Dy+y-e.Sy1)
			}
		}
		e.Cmd = 0
		return whole
	}
}

// stretchFamily 处理用缩放原语表达的过渡：160（中心放大）、
// 163（16 级缩放）和 9999（源矩形拉伸到目标矩形）。
func (r *EffectRunner) stretchFamily(e *Effect, manager *pdtmgr.PdtManager, dstIndex int) {
	w := e.width()
	h := e.height()
	switch e.Cmd {
	case 160:
		if e.Step == 0 {
			e.Step = 32
		}
		e.CurCount++
		xx, yy := w/2, h/2
		var xx2, yy2 int32
		if xx > yy {
			grown := e.CurCount * e.Step
			if grown >= xx {
				e.Cmd = 0
				grown = xx
			}
			xx2 = grown
			if xx == 0 {
				yy2 = 0
			} else {
				yy2 = yy * grown / xx
			}
		} else {
			grown := e.CurCount * e.Step
			if grown >= yy {
				e.Cmd = 0
				grown = yy
			}
			yy2 = grown
			if yy == 0 {
				xx2 = 0
			} else {
				xx2 = xx * grown / yy
			}
		}
		manager.StretchCopy(
			pdtmgr.NewRect(e.Sx1, e.Sy1, e.Sx2, e.Sy2),
			e.SrcPdt,
			pdtmgr.NewRect(e.Dx+xx-xx2, e.Dy+yy-yy2, e.Dx+xx+xx2+1, e.Dy+yy+yy2+1),
			e.DstPdt,
		)
		if e.CurCount == e.Step {
			e.Cmd = 0
		}
	case 163:
		if e.CurCount == 0 {
			// 163 按 16 个缩放级数推进，原实现把 SEL 的毫秒延迟放大 32 倍
			// 当作每步延迟，不要改成固定值。
			e.StepTime <<= 5
			snapshot := manager.Get(dstIndex).Clone()
			manager.Set(3, snapshot)
		}
		xx, yy := w/2, h/2
		var n int32
		source := e.SrcPdt
		if e.CurCount < 8 {
			n = e.CurCount
			source = 3
		} else {
			n = 15 - e.CurCount
		}
		xx2, yy2 := xx>>uint(n), yy>>uint(n)
		manager.StretchCopy(
			pdtmgr.NewRect(e.Sx1+xx-xx2, e.Sy1+yy-yy2, e.Sx1+xx+xx2+1, e.Sy1+yy+yy2+1),
			source,
			pdtmgr.NewRect(e.Dx, e.Dy, e.Dx+w, e.Dy+h),
			e.DstPdt,
		)
		e.CurCount++
		if e.CurCount >= 16 {
			e.Cmd = 0
		}
	default: // 9999
		if e.Step <= 0 {
			e.Step = 16
		}
		if e.CurCount == 0 {
			srcIndex, _, ok := pdtmgr.Resolve(e.SrcPdt)
			if !ok {
				e.Cmd = 0
				return
			}
			r.snapshot = manager.Get(srcIndex).Clone()
			// 参数允许反向书写，先归一化再插值。
			if e.Sx1 > e.Sx2 {
				e.Sx1, e.Sx2 = e.Sx2, e.Sx1
			}
			if e.Sy1 > e.Sy2 {
				e.Sy1, e.Sy2 = e.Sy2, e.Sy1
			}
			if e.Dx > e.Arg1 {
				e.Dx, e.Arg1 = e.Arg1, e.Dx
			}
			if e.Dy > e.Arg2 {
				e.Dy, e.Arg2 = e.Arg2, e.Dy
			}
			if e.Arg3 > e.Arg5 {
				e.Arg3, e.Arg5 = e.Arg5, e.Arg3
			}
			if e.Arg4 > e.Arg6 {
				e.Arg4, e.Arg6 = e.Arg6, e.Arg4
			}
		}
		if r.snapshot == nil {
			e.Cmd = 0
			return
		}
		e.CurCount++
		c := e.CurCount
		lerp := func(from, to int32) int32 {
			return ((to-from)*c)/e.Step + from
		}
		manager.StretchFrom(
			r.snapshot,
			pdtmgr.NewRect(
				lerp(e.Sx1, e.Arg3),
				lerp(e.Sy1, e.Arg4),
				lerp(e.Sx2, e.Arg5),
				lerp(e.Sy2, e.Arg6),
			),
			pdtmgr.NewRect(e.Dx, e.Dy, e.Arg1, e.Arg2),
			e.DstPdt,
		)
		if e.CurCount >= e.Step {
			e.Cmd = 0
			r.snapshot = nil
		}
	}
}

// fanTable 是 150 号过渡每像素的扫过角度（按 step 度分桶），
// 以中心为原点分成四个 90° 扇面。
func fanTable(maxx, maxy int, step int32) []byte {
	xx := ((int32(maxx) - 1) >> 1) + 1
	yy := ((int32(maxy) - 1) >> 1) + 1
	degrees := func(a, b int32) int32 {
		return int32(math.Atan2(float64(a), float64(b)) * (180.0 / math.Pi))
	}
	table := make([]byte, maxx*maxy)
	for y := int32(0); y < int32(maxy); y++ {
		for x := int32(0); x < int32(maxx); x++ {
			var n int32
			if y < yy {
				if x < xx {
					if xx-x-1 == 0 {
						n = 90
					} else {
						n = degrees(yy-y-1, xx-x-1)
					}
				} else if yy-y-1 == 0 {
					n = 90
				} else {
					n = degrees(x-xx, yy-y-1)
				}
			} else if x < xx {
				if y-yy == 0 {
					n = 90
				} else {
					n = degrees(xx-x-1, y-yy)
				}
			} else if x-xx == 0 {
				n = 90
			} else {
				n = degrees(y-yy, x-xx)
			}
			table[int(y)*maxx+int(x)] = byte(clamp(n, 0, 89) / step)
		}
	}
	return table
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

// phaseIndex 对应 Rust 的 `(c as usize).min(limit)`：负数转 usize 后必然取 limit。
func phaseIndex(c int32, limit int) int {
	if c < 0 || int(c) > limit {
		return limit
	}
	return int(c)
}
