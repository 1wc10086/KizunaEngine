package gamesys

import (
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// AF01 的 0x15/17/79 只改变待提交的图层。0x16 才同时提交这些变化；
// 因此不能把上一张「带对话框」的宿主帧当作淡入淡出的起点。
type visualState struct {
	layers [5]actorLayer
	bases  map[uint16]picture
	overlays, accessories [12]picture
	color, backgroundTint, foregroundTint uint32
	maskName string
	backgroundX, backgroundY int
	foregroundX, foregroundY int
	masks [4]wipeMask
	nextMask int
	actors []picture
	actorBytes int
	scene, previous *gfx.Surface
	pending bool
	effect visualEffect
	cursor []tile
	cursorStart time.Time
	nextFrame time.Time
	animation eventAnimation
}

type actorLayer struct {
	x, y, priority int
	tint uint32
	keys []motionKey
}

type motionKey struct {
	at, x, y int
}

type wipeMask struct {
	name string
	pixels []byte
}

type visualEffect struct {
	kind byte
	start, end time.Time
	mask []byte
	layer uint16
	fromX, toX, fromY, toY int
}

const (
	effectFade  = 5
	effectWipe  = 6
	effectFlash = 0x21
	effectShake = 0x22
	effectWait  = 0x57
	effectMove  = 0x97
	effectPan   = 0x59

	// 0x16 的时长为零时由原版程序选取默认值。下列默认时间
	// 为近似值；显式指定的时间仍由脚本控制。
	fadeTime  = 200 * time.Millisecond
	wipeTime  = 500 * time.Millisecond
	shakeTick = 40 * time.Millisecond
	cursorTick = 100 * time.Millisecond
)

func (s *Session) resetVisual() {
	// 读档前会浅复制 Session 做校验，不能清空仍由当前会话持有的 map。
	v := visualState{bases: make(map[uint16]picture), cursor: s.visual.cursor}
	if s.actorDefaults != nil {
		v.layers = *s.actorDefaults
	} else {
		y := 720
		if earlyActorSlots(s.progress.product) {
			y = 0
		}
		for i, x := range [...]int{210, 430, 640, 850, 1070} {
			if threeActorSlots(s.progress.product) {
				x = [...]int{512, 256, 768, 0, 0}[i]
				if isLegacyBoard(s.progress.product) {
					width := s.info.Width
					if width > 0 {
						x = [...]int{width/4, 3*width/4, width/2, 0, 0}[i]
					}
				}
			} else if earlyActorSlots(s.progress.product) && s.frame != nil && s.frame.W == 1024 {
				x = [...]int{256, 512, 768, 615, 820}[i]
			}
			v.layers[i] = actorLayer{x: x, y: y, priority: [...]int{200, 220, 240, 230, 210}[i]}
		}
	}
	if v.cursor == nil && s.archives["parts"] != nil {
		v.cursor, _ = s.atlas("adv/avg_mes_go.ap3")
	}
	s.visual = v
}

func (s *Session) executeVisual(in instruction) error {
	v := &s.visual
	layer := in.flags & 0xff
	invalid := func() error {
		return fmt.Errorf("GAME_SYS visual opcode %#x has invalid operands (flags %#x)", in.op, in.flags)
	}
	switch in.op {
	case 0x14:
		// 关窗后脚本仍可在同一次提交前改变多个角色。StepWait 时
		// draw 只输出场景，重新出现对白则由 StepAwaitInput 显示窗口。
		return nil
	case 0x15:
		name := format.GameSysString(in.strings)
		switch in.flags {
		case 0, 0x400:
			var err error
			if in.flags == 0 {
				err = s.setBackground(name)
			} else {
				err = s.setForeground(name)
			}
			if err != nil {
				return err
			}
			if !s.menu.replaying {
				s.progress.unlock(s.progress.byImage[strings.ToLower(name)])
			}
		case 0x500:
			v.maskName = name
		default:
			return invalid()
		}
	case 0x16:
		if len(in.args) != 4 {
			return invalid()
		}
		return s.commitScene(in.flags, word(in.args, 0))
	case 0x17:
		v.pending = true
		switch in.flags {
		case 0:
			s.background = picture{}
			v.backgroundX, v.backgroundY = 0, 0
		case 2:
			clear(s.sprites)
			clear(v.bases)
			clear(v.overlays[:])
			clear(v.accessories[:])
		case 4:
			s.foreground = picture{}
			v.foregroundX, v.foregroundY = 0, 0
			v.animation = eventAnimation{}
		case 7, 8, 9, 10, 11:
			delete(v.bases, layer)
			v.overlays[layer], v.accessories[layer] = picture{}, picture{}
			delete(s.sprites, layer)
		default:
			return invalid()
		}
	case 0x18:
		if len(in.args) != 4 || in.flags != 0 {
			return invalid()
		}
		s.beginEffect(visualEffect{kind: effectWait}, time.Duration(word(in.args, 0))*time.Millisecond)
	case 0x5a, effectPan:
		if isLegacyBoard(s.progress.product) && len(in.args) >= 8 && (word(in.args, 0) == 0 || word(in.args, 0) == 1) {
			return s.legacyPan(in)
		}
		// Tall event images set their initial vertical offset before the
		// commit, then scroll to the target over a duration in milliseconds.
		if len(in.args) != 8 && len(in.args) != 12 || word(in.args, 0) != 4 {
			return invalid()
		}
		y := int(word(in.args, 4))
		if in.op == 0x5a && len(in.args) == 8 {
			v.foregroundY, v.pending = y, true
		} else if in.op == effectPan && len(in.args) == 12 {
			s.beginEffect(visualEffect{kind: effectPan, fromY: v.foregroundY, toY: y}, time.Duration(word(in.args, 8))*time.Millisecond)
		} else {
			return invalid()
		}
	case effectFlash:
		if s.env.enabled(0x30) {
			s.beginEffect(visualEffect{kind: effectFlash}, 100*time.Millisecond)
		}
	case effectShake:
		if s.env.enabled(0x34) {
			s.beginEffect(visualEffect{kind: effectShake}, 5*shakeTick)
		}
	case effectWait:
		if len(in.args) != 4 {
			return invalid()
		}
		s.beginEffect(visualEffect{kind: effectWait}, time.Duration(word(in.args, 0))*100*time.Millisecond)
	case 0x58, 0x7a:
		if len(in.args) != 4 {
			return invalid()
		}
		// 0x7a 清除的是颜色滤镜。与 0x17 不同，它保留立绘和表情。
		var tint uint32
		if in.op == 0x58 {
			tint = uint32(word(in.args, 0)) & 0xffffff
		}
		switch {
		case layer == 4:
			v.foregroundTint = tint
		case layer == 0:
			v.backgroundTint = tint
		case layer >= 7 && layer <= 11:
			v.layers[layer-7].tint = tint
		default:
			return invalid()
		}
		v.pending = true
	case 0x60:
		if len(in.args) != 4 {
			return invalid()
		}
		// sub.scr 用纯白图层作为圆形遮罩的目标，随后再切换到下一张 CG。
		// 此时必须撤下旧 CG，否则不透明的事件图会完全挡住白场。
		s.background, s.foreground = picture{}, picture{}
		v.animation = eventAnimation{}
		clear(v.bases)
		clear(v.overlays[:])
		clear(v.accessories[:])
		clear(s.sprites)
		v.color = uint32(byte(in.flags))<<16 | uint32(in.flags&0xff00) | uint32(in.args[0])
		v.pending = true
	case 0x72, 0x73, 0x96, effectMove:
		if layer < 7 || layer > 11 {
			return invalid()
		}
		a := &v.layers[layer-7]
		switch in.op {
		case 0x72:
			if len(in.args) != 16 && len(in.args) != 8 {
				return invalid()
			}
			a.x, a.y = int(word(in.args, 0)), int(word(in.args, 4))
		case 0x73:
			if len(in.args) != 16 && len(in.args) != 8 {
				return invalid()
			}
			a.priority = int(word(in.args, 0))
		case 0x96:
			if len(in.args) != 12 || len(a.keys) >= 1024 {
				return invalid()
			}
			at := int(word(in.args, 0))
			if at < 0 || at > 100 || len(a.keys) != 0 && at <= a.keys[len(a.keys)-1].at {
				return invalid()
			}
			a.keys = append(a.keys, motionKey{at, int(word(in.args, 4)), int(word(in.args, 8))})
		case effectMove:
			if (len(in.args) != 4 && len(in.args) != 12) || len(a.keys) == 0 {
				return invalid()
			}
			s.beginEffect(visualEffect{kind: effectMove, layer: layer}, time.Duration(word(in.args, 0))*time.Millisecond)
		}
		v.pending = true
	case 0x79, 0x8f, 0x90:
		if layer < 7 || layer > 11 || len(in.args) < 8 {
			return invalid()
		}
		n := int(word(in.args, 0))
		if n < 0 || n > len(in.strings) || int(word(in.args, 4)) != len(in.strings)-n {
			return invalid()
		}
		overlay, err := s.actorPart(v.overlays[layer], format.GameSysString(in.overlay))
		if err != nil {
			return err
		}
		if err := s.setActor(layer, format.GameSysString(in.strings[:n]), format.GameSysString(in.strings[n:])); err != nil {
			return err
		}
		accessory, err := s.actorPart(v.accessories[layer], format.GameSysString(in.accessory))
		if err != nil {
			return err
		}
		v.overlays[layer], v.accessories[layer] = overlay, accessory
		if in.op == 0x8f || in.op == 0x90 {
			a := &v.layers[layer-7]
			at := len(in.args) - 12
			a.x, a.y = int(word(in.args, at)), int(word(in.args, at+4))
			// KA-0095 的 0x90 在坐标后指定本次站位的遮挡顺序。
			// 0x8f 的同一位置为保留字，不能用它清零现有优先级。
			if in.op == 0x90 {
				a.priority = int(word(in.args, at+8))
			}
		}
	default:
		return invalid()
	}
	return nil
}

func (s *Session) commitScene(mode uint16, millis int32) error {
	v := &s.visual
	maskName := v.maskName
	if s.frame == nil {
		return fmt.Errorf("GAME_SYS scene commit without a canvas")
	}
	if !v.pending && v.scene != nil {
		return nil
	}
	// 只在提交点更换两张画布，逐帧采样不分配图像、不重新解压。
	if v.previous == nil {
		v.previous = gfx.New(s.frame.W, s.frame.H)
	}
	first := v.scene == nil
	v.scene, v.previous = v.previous, v.scene
	s.renderLayers(v.scene, 0, 0, 0)
	v.pending, s.dirty = false, true
	if s.skip || !s.env.enabled(0x2c) || (mode != effectFade && mode != effectWipe) {
		return nil
	}
	if first {
		if s.background.image == nil && s.foreground.image == nil && len(s.sprites) == 0 && v.color == 0 {
			return nil
		}
		v.previous = gfx.New(s.frame.W, s.frame.H)
		v.previous.Clear(0xff000000)
	}
	e := visualEffect{kind: effectFade}
	duration := fadeTime
	if mode == effectWipe && maskName != "" {
		mask, err := s.wipePixels(maskName)
		if err != nil {
			return err
		}
		e.kind, e.mask, duration = effectWipe, mask, wipeTime
	}
	if millis > 0 {
		duration = time.Duration(millis) * time.Millisecond
	}
	s.beginEffect(e, duration)
	return nil
}

func (s *Session) wipePixels(name string) ([]byte, error) {
	v := &s.visual
	for _, m := range v.masks {
		if m.name == name {
			return m.pixels, nil
		}
	}
	img, err := s.readPicture("alpha/"+name, "bg_")
	if err != nil {
		return nil, err
	}
	w, h := s.frame.W, s.frame.H
	mask := make([]byte, w*h)
	// GAME_SYS 中「上から下へ」的顶行是黑，底行是白。使用原图
	// 亮度从低到高揭示新帧，不能沿用 LINK 的反向遮罩。
	for y := range h {
		row := img.Pix[(y*img.Height/h)*img.Width*4:]
		dst := mask[y*w:(y+1)*w]
		for x := range dst {
			dst[x] = row[(x*img.Width/w)*4+1]
		}
	}
	v.masks[v.nextMask] = wipeMask{name, mask}
	v.nextMask = (v.nextMask+1) % len(v.masks)
	return mask, nil
}

func (s *Session) beginEffect(e visualEffect, duration time.Duration) {
	e.start = time.Now()
	e.end = e.start.Add(duration)
	s.visual.effect = e
	s.visual.nextFrame = time.Time{}
	if s.skip || duration <= 0 {
		s.finishVisual()
		return
	}
	s.step, s.dirty = core.StepWait, true
}

func (s *Session) finishVisual() {
	v := &s.visual
	if v.effect.kind == effectPan {
		if v.effect.layer == 1 {
			v.backgroundX, v.backgroundY = v.effect.toX, v.effect.toY
		} else {
			v.foregroundX, v.foregroundY = v.effect.toX, v.effect.toY
		}
		v.pending = true
	}
	if v.effect.kind == effectMove {
		a := &v.layers[v.effect.layer-7]
		a.x, a.y = sampleMotion(a.keys, 100)
		a.keys = a.keys[:0]
		v.pending = true
	}
	v.effect = visualEffect{}
	v.nextFrame = time.Time{}
	s.dirty = true
}

func (s *Session) visualWaiting() bool {
	if s.skip || !time.Now().Before(s.visual.effect.end) {
		s.finishVisual()
		return false
	}
	return true
}

func (s *Session) visualWaitMs() uint32 {
	if s.step != core.StepWait {
		return 0
	}
	d := time.Until(s.visual.effect.end)
	return uint32(max(1, (d+time.Millisecond-1)/time.Millisecond))
}

func (s *Session) visualAnimating() bool {
	if s.menu.active() {
		return len(s.menu.thumbnails) != 0
	}
	if s.step == core.StepAwaitTitle && s.choosingRoute {
		return len(s.routeMap.hearts) > 1 && s.eventMask() != 0
	}
	if s.step == core.StepAwaitInput {
		return !s.skip && s.visual.animation.clip != nil || s.showWindow && !s.skip && (!s.reveal.next.IsZero() || !s.opacityOpen && len(s.visual.cursor) > 1)
	}
	return s.step == core.StepWait && s.visual.effect.kind != effectWait && s.visual.effect.kind != 0
}

func (s *Session) visualDue() bool {
	if !s.visualAnimating() {
		return false
	}
	if s.step == core.StepAwaitInput && s.visual.animation.clip != nil && !time.Now().Before(s.visual.animation.due) {
		return true
	}
	if s.step == core.StepAwaitInput && !s.reveal.next.IsZero() {
		return !time.Now().Before(s.reveal.next)
	}
	return !time.Now().Before(s.visual.nextFrame)
}

// WFL1 用两个有符号短整数保存初始偏移。滚动参数中的同一字段
// 改为起点与行程，末字为每帧像素数，不能按新版的毫秒数解释。
func (s *Session) legacyPan(in instruction) error {
	v := &s.visual
	e := visualEffect{kind: effectPan, layer: 4, fromX: v.foregroundX, fromY: v.foregroundY}
	if word(in.args, 0) == 0 {
		e.layer, e.fromX, e.fromY = 1, v.backgroundX, v.backgroundY
	}
	if in.op == 0x5a && len(in.args) == 8 {
		pair := word(in.args, 4)
		x, y := int(int16(pair)), int(int16(pair >> 16))
		if e.layer == 1 {
			v.backgroundX, v.backgroundY = x, y
		} else {
			v.foregroundX, v.foregroundY = x, y
		}
		v.pending = true
		return nil
	}
	if in.op != effectPan || len(in.args) != 16 {
		return fmt.Errorf("invalid WFL1 scroll length")
	}
	pair, speed := word(in.args, 8), max(1, int(word(in.args, 12)))
	start, distance := int(int16(pair)), int(uint16(pair >> 16))
	e.toX, e.toY = e.fromX, e.fromY
	switch word(in.args, 4) {
	case 0:
		e.toY -= distance
	case 1:
		e.fromY, e.toY = start, start+distance
	case 2:
		e.toX -= distance
	case 3:
		e.fromX, e.toX = start, start+distance
	default:
		return fmt.Errorf("invalid WFL1 scroll direction")
	}
	s.beginEffect(e, time.Duration(distance)*time.Second/60/time.Duration(speed))
	return nil
}
