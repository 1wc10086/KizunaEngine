package session

import (
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

const (
	maskTransitionTime = 320 * time.Millisecond
	maskSampleInterval = time.Second / 120
)

// LINK advances the blend factor by 4, 8, 16 or 32 per engine tick.
// Universal masks count from 255 down through -128 inclusive. Plain
// blends only traverse the 256 alpha levels. Capture the step on entry
// so changing settings during a suspended transition cannot move its end.
type effectClock struct {
	step int
}

func (s *Session) newEffectClock() effectClock {
	if s.nativeTiming() {
		return effectClock{step: 4 << s.advanced.effectSpeed}
	}
	return effectClock{}
}

func (c effectClock) duration(mask bool) time.Duration {
	if c.step == 0 {
		return maskTransitionTime
	}
	levels := 256
	if mask {
		levels += 128
	}
	return tickTime(int64(levels / c.step))
}

// Sample the original 60 Hz timeline directly. At high refresh rates
// repeating a full-screen blend between two game ticks wastes bandwidth.
func (c effectClock) sample(start, now time.Time, mask bool) (int, time.Time) {
	elapsed := max(time.Duration(0), now.Sub(start))
	if c.step == 0 {
		levels := 256
		if mask {
			levels = 287
		}
		return int(elapsed * time.Duration(levels) / maskTransitionTime), now.Add(maskSampleInterval)
	}
	frame := int64((elapsed + time.Nanosecond) * 60 / time.Second)
	return int(frame) * c.step, start.Add(tickTime(frame + 1))
}

func (c effectClock) wipe(dst, from, to *gfx.Surface, mask []byte, level int) {
	if c.step == 0 {
		dst.Wipe(from, to, mask, level)
	} else {
		dst.WipeLINK(from, to, mask, level)
	}
}

type maskTransition struct {
	clock       effectClock
	from, to    *gfx.Surface
	mask        []byte
	start, end  time.Time
	targetReady bool
}

func (t *maskTransition) active() bool { return !t.end.IsZero() }

func (t *maskTransition) finish() {
	t.end = time.Time{}
	t.targetReady = false
}

func (s *Session) beginTransition(image *format.Image, now time.Time) {
	t := &s.transition
	if t.from == nil {
		t.from = gfx.New(s.frame.W, s.frame.H)
		t.to = gfx.New(s.frame.W, s.frame.H)
		t.mask = make([]byte, s.frame.W*s.frame.H)
	}
	s.drawPatterns(t.from, now)
	// 本作从高灰度向低灰度显示：左到右的横向遮罩左边为 255，
	// 从中心展开的遮罩中心为 254。转成逐渐增大的揭示阈值。
	// 条带素材以自身尺寸重复，保留百叶窗的分段。
	for y := 0; y < s.frame.H; y++ {
		row := image.Pix[(y%image.Height)*image.Width*4:]
		dst := t.mask[y*s.frame.W : (y+1)*s.frame.W]
		for x := range dst {
			dst[x] = 255 - row[(x%image.Width)*4]
		}
	}
	t.clock = s.newEffectClock()
	t.start, t.end = now, now.Add(t.clock.duration(true))
	t.targetReady = false
	s.waitUntil = t.end
}

func (s *Session) drawScene(dst *gfx.Surface, now time.Time) {
	t := &s.transition
	if !t.active() || !now.Before(t.end) {
		t.finish()
		s.drawPatterns(dst, now)
		return
	}
	if !t.targetReady {
		s.drawPatterns(t.to, t.start)
		t.targetReady = true
	}
	// 过渡期间保留两张已合成的画面，每拍只按遮罩合成。过渡结束
	// 后回到原有的 ANM 时钟，避免动画状态被冻结在转场快照上。
	level, next := t.clock.sample(t.start, now, true)
	t.clock.wipe(dst, t.from, t.to, t.mask, level)
	s.scheduleAnimation(next)
}
