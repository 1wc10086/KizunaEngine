package classic

import (
	"kizuna/enginego/brand/kaguya/gfx"
	"time"
)

// SCR 的 06 指令在场景、音乐和音效编号之后存放 CEffect。FFFF 是直接提交，
// 8000 是两张画面交叉渐变，不能把高位当成通用的“禁用特效”标志。
func (s *Session) linkEffect(d []byte) {
	if len(d) < 8 || s.skip || s.stopEffects || s.panel.page != "" || !s.stageChanged {
		return
	}
	id := word(d[6:])
	if id == 0xffff {
		return
	}
	e := stageEffect{last: -1, mode: 4, linkStep: 4 << min(3, max(0, s.effectRate))}
	e.frames = 256 / e.linkStep
	switch id {
	case 0x8000:
	case 12, 0x800c:
		if len(d) >= 12 {
			name := at(s.names, word(d[10:]))
			if name != "" {
				raw, err := s.resource(name, "bgd")
				if err == nil {
					e.mask = linkMask(raw, s.info.Width, s.info.Height)
				}
			}
		}
		if e.mask != nil {
			e.frames = 384 / e.linkStep
		}
	case 0, 1, 2, 3, 4, 5:
		e.solid = []uint32{0xff000000, 0xffffffff, 0xffff0000}[id/2]
		e.out = id%2 == 0
	case 9, 10, 11:
		e.flashes = id - 8
		e.frames *= e.flashes * 2
	default:
		// 其它效果中有移动和摇晃指令，不能将其误判成渐变或额外暂停。
		return
	}
	s.startTransition(e)
}

// 灰度蒙版是自底向上的单通道 AP-0。直接复制每行，不先展开成 BGRA
// 再丢弃三个通道。坏资源退回同一场景的普通交叉渐变。
func linkMask(raw []byte, w, h int) []byte {
	if w <= 0 || h <= 0 || len(raw) < 12 || string(raw[:4]) != "AP-0" || num(raw[4:]) != w || num(raw[8:]) != h || w > (len(raw)-12)/h {
		return nil
	}
	mask := make([]byte, w*h)
	for y := range h {
		off := 12 + (h-y-1)*w
		copy(mask[y*w:(y+1)*w], raw[off:off+w])
	}
	return mask
}

func (e *stageEffect) drawLINK(dst, to *gfx.Surface, tick int) {
	step := tick * e.linkStep
	switch {
	case e.flashes != 0:
		level := step % 512
		if level > 256 {
			level = 512 - level
		}
		dst.AddColor(level, level, level)
	case e.mask != nil:
		dst.WipeLINK(e.from, to, e.mask, step)
	case e.solid != 0:
		if e.out {
			copy(dst.Pix, e.from.Pix)
		} else {
			step = 256 - step
		}
		if e.solid == 0xffffffff {
			dst.AddColor(step, step, step)
			return
		}
		dst.MulColor(255-step, 255-step, 255-step)
		if e.solid == 0xffff0000 {
			dst.AddColor(step, 0, 0)
		}
	default:
		dst.Blend(e.from, 0, 0, 256-step)
	}
}

func (s *Session) commitSolid(color uint32) {
	if s.stage == nil {
		s.stage = s.transition.from
		s.transition.from = nil
	}
	s.stage.Clear(color)
	s.stageChanged = false
	s.next = time.Time{}
}
