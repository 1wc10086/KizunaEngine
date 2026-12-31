package classic

import (
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
	"time"
)

// 15 写入离屏层，16 才把当前层组提交给显示器。转场保存上一张已提交
// 的场景，不包含信息窗、鼠标或菜单。在等待期间脚本不能提前执行下一次
// 选项、语音和场景指令，快进时则直接提交目标帧。
type stageEffect struct {
	linkStep, flashes  int
	solid              uint32
	out                bool
	from               *gfx.Surface
	mask               []byte
	start              time.Time
	frames, last, mode int
	delay              time.Duration
}

func (e *stageEffect) duration() time.Duration {
	if e.delay != 0 {
		return e.delay
	}
	return time.Duration(e.frames) * time.Second / 60
}
func (e *stageEffect) tick(now time.Time) int {
	return min(e.frames, max(0, int(now.Sub(e.start)*60/time.Second)))
}

// 画面模式是原生槽位的一部分。sub_44d5b0 和 DVD 版对应函数
// 在淡出时同时清除场景名。即使关闭特效或快进，也必须执行这次状态变更，
// 否则淡出后的对白存档会在重载时重新出现上一张 CG。
func (s *Session) clearADVScene(color uint32) {
	clear(s.layers[:])
	s.stageColor = color
	s.stageChanged = true
	s.next = time.Time{}
	s.dirty = true
}
func (s *Session) beginEffect(mode int) {
	switch mode {
	case 0x1a, 0x1c, 0x1e:
		s.clearADVScene(0xff000000)
	case 0x20:
		s.clearADVScene(0xffffffff)
	case 0x19, 0x1b, 0x1d, 0x1f:
		s.stageColor = 0
		s.stageChanged = true
	}
	if s.skip || s.panel.page != "" || s.stopEffects {
		return
	}
	if mode == 2 || mode == 3 || mode == 0x1b || mode == 0x1c {
		if !s.wipe {
			return
		}
	} else if !s.fade {
		return
	}
	w, h := s.info.Width, s.info.Height
	e := stageEffect{mode: mode, last: -1, frames: 16}
	switch mode {
	case 1, 2:
		e.frames = 8
	case 3:
		e.frames = 56
	case 4, 5:
		if !s.stageChanged {
			return
		}
	case 0x19, 0x1a, 0x1b, 0x1c, 0x1f, 0x20:
	default:
		return
	}
	if mode == 5 && s.wipeName != "" {
		if im := s.art(s.wipeName); im != nil && im.Width == w && im.Height == h && len(im.Pix) == w*h*4 {
			e.mask = make([]byte, w*h)
			for j := range e.mask {
				e.mask[j] = im.Pix[j*4]
			}
		}
	}
	s.startTransition(e)
}
func (s *Session) startTransition(e stageEffect) {
	if s.stage != nil {
		e.from = s.stage
	} else {
		e.from = gfx.New(s.info.Width, s.info.Height)
		// ADV02 的 buss.scr 在加载首张背景之前先执行 1A。此时显示的是
		// 标题而非空舞台。复制可复用的表面，绝不能把只读标题借给后续绘制。
		if s.parent == nil && s.title != nil && (e.mode == 0x1a || e.mode == 0x1c || e.mode == 0x20 || e.out) {
			src := s.title
			if s.frame != nil {
				src = s.frame
			}
			e.from.Blit(src, 0, 0)
		} else {
			e.from.Clear(0xff000000)
		}
	}
	// 交换两块表面，避免逐帧分配或将上次的中间结果再次参与混合。
	s.stage, s.spare = s.spare, nil
	s.stageChanged = true
	e.start = time.Now()
	s.transition = e
	s.step = core.StepWait
	s.dirty = true
}
func (s *Session) finishEffect() {
	switch {
	case s.transition.out:
		s.commitSolid(s.transition.solid)
	case s.transition.mode == 0x1a || s.transition.mode == 0x1c:
		s.commitSolid(0xff000000)
	case s.transition.mode == 0x20:
		s.commitSolid(0xffffffff)
	}
	if s.transition.from != nil {
		if s.stage == nil {
			s.stage = s.transition.from
			s.stageChanged = true
		} else {
			s.spare = s.transition.from
		}
	}
	s.transition = stageEffect{}
	s.step = core.StepContinue
	s.dirty = true
}

func (e *stageEffect) draw(dst, to *gfx.Surface, now time.Time) {
	if e.from == nil {
		return
	}
	tick := e.tick(now)
	e.last = tick
	if e.linkStep > 0 {
		e.drawLINK(dst, to, tick)
		return
	}
	step := tick * 256 / e.frames
	switch e.mode {
	case 0x19, 0x1b, 0x1f:
		if e.mode == 0x1f {
			dst.AddColor(256-step, 256-step, 256-step)
		} else {
			dst.MulColor(min(255, step), min(255, step), min(255, step))
		}
		return
	case 0x1a, 0x1c, 0x20:
		copy(dst.Pix, e.from.Pix)
		if e.mode == 0x20 {
			dst.AddColor(step, step, step)
		} else {
			dst.MulColor(max(0, 255-step), max(0, 255-step), max(0, 255-step))
		}
		return
	}
	if tick >= e.frames {
		return
	}
	switch {
	case e.mode == 1:
		// sub_421810 每拍为 4×4 单元增加两个像素，行列位序与内存行序独立。
		bits := [...]uint16{0x2080, 0xa0a0, 0xa1a4, 0xa5a5, 0xada7, 0xafaf, 0xefbf, 0xffff}
		for y := 0; y < dst.H; y++ {
			for x := 0; x < dst.W; x++ {
				if bits[tick]&(0x8000>>((x&3)*4+(y&3))) == 0 {
					n := (y*dst.W + x) * 4
					copy(dst.Pix[n:n+4], e.from.Pix[n:n+4])
				}
			}
		}
	case e.mode == 3:
		// sub_422660 每拍开启一组 16 列的第一列，已开始的组同时再展开一列。
		// 直接由拍号恢复完整中间帧，掉帧时无需补画先前各拍。
		for x := 0; x < dst.W; x += 16 {
			shown := min(16, max(0, tick-x/16+1))
			if shown < 16 {
				dst.BlitRect(e.from, x+shown, 0, 16-shown, dst.H, x+shown, 0)
			}
		}
	case e.mode == 2:
		// 将条带起点限制在画面内，避免最后不足一个周期的部分越界。
		for y := 0; y < dst.H; y += e.frames {
			h := min(dst.H-y-tick-1, e.frames-tick-1)
			if h > 0 {
				dst.BlitRect(e.from, 0, y+tick+1, dst.W, h, 0, y+tick+1)
			}
		}
	case len(e.mask) > 0:
		// sub_421bf0 的灰度取蓝色通道，每拍推进 32，混合分母为 255。
		var weights [256]int
		for j := range weights {
			weights[j] = max(0, min(255, tick*32-1-j))
		}
		for i, m := range e.mask {
			n := i * 4
			a := weights[m]
			for k := n; k < n+3; k++ {
				dst.Pix[k] = byte((int(to.Pix[k])*a + int(e.from.Pix[k])*(255-a)) / 255)
			}
		}
	default:
		dst.Blend(e.from, 0, 0, 256-step)
	}
}
