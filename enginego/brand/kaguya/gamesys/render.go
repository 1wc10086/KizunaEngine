package gamesys

import (
	"fmt"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

// 同一立绘的身体和表情来自两个独立的 AO 文件。表情变化通常只需
// 解压较小的一张，按字节数限制最近使用的图片比按张数限制更可靠。
const actorCacheBudget = 16 << 20

func (s *Session) actorPart(current picture, name string) (picture, error) {
	if name == "" {
		return picture{}, nil
	}
	if current.name == name && current.image != nil {
		return current, nil
	}
	v := &s.visual
	for i, p := range v.actors {
		if p.name == name {
			copy(v.actors[1:i+1], v.actors[:i])
			v.actors[0] = p
			return p, nil
		}
	}
	img, err := s.readPicture(name, "sp_")
	if err != nil {
		return picture{}, err
	}
	p := picture{name: name, image: img}
	if size := len(img.Pix); size <= actorCacheBudget {
		for v.actorBytes+size > actorCacheBudget {
			last := len(v.actors)-1
			v.actorBytes -= len(v.actors[last].image.Pix)
			v.actors[last] = picture{}
			v.actors = v.actors[:last]
		}
		v.actors = append(v.actors, picture{})
		copy(v.actors[1:], v.actors)
		v.actors[0], v.actorBytes = p, v.actorBytes+size
	}
	return p, nil
}

func (s *Session) setActor(layer uint16, body, face string) error {
	if layer < 7 || layer > 11 {
		return fmt.Errorf("GAME_SYS invalid character layer %d", layer)
	}
	v := &s.visual
	base, err := s.actorPart(v.bases[layer], body)
	if err != nil {
		return err
	}
	expression, err := s.actorPart(s.sprites[layer], face)
	if err != nil {
		return err
	}
	if v.bases == nil {
		v.bases = make(map[uint16]picture)
	}
	if s.sprites == nil {
		s.sprites = make(map[uint16]picture)
	}
	v.bases[layer], s.sprites[layer], v.pending = base, expression, true
	return nil
}

func surfaceOf(img *format.Image) gfx.Surface {
	return gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
}

func (s *Session) renderLayers(dst *gfx.Surface, moving uint16, x, y int) {
	v := &s.visual
	dst.Clear(0xff000000 | v.color)
	if img := s.background.image; img != nil {
		bg := surfaceOf(img)
		dx, dy := v.backgroundX, v.backgroundY
		if moving == 1 {
			dx, dy = x, y
		}
		dst.Blit(&bg, img.OffsetX+dx, img.OffsetY+dy)
		if c := v.backgroundTint; c != 0 {
			dst.MulColor(int(byte(c)), int(byte(c>>8)), int(byte(c>>16)))
		}
	}
	// 图层上限固定为五，栈上的稳定插入排序避免 map 顺序造成遮挡闪烁。
	order := [5]uint16{7, 8, 9, 10, 11}
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && v.layers[order[j]-7].priority < v.layers[order[j-1]-7].priority; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	for _, id := range order {
		a := &v.layers[id-7]
		ax, ay := a.x, a.y
		if moving == id {
			ax, ay = x, y
		}
		body := v.bases[id]
		center := s.centers[body.name]
		dx, dy := ax-dst.W/2+center[0], ay-dst.H+center[1]
		if earlyActorSlots(s.progress.product) {
			// 旧版 adv_sp 用身体裁剪框的底边中心定位，Y 是距屏幕底部的偏移。
			// 只抵消一次身体的 AO 原点，让表情和配件保留相对身体的偏移。
			dy = ay + center[1]
			if img := body.image; img != nil {
				dx = ax - img.Width/2 - img.OffsetX + center[0]
				dy += dst.H - img.Height - img.OffsetY
			}
		}
		drawPart(dst, body.image, dx, dy, a.tint)
		drawPart(dst, s.sprites[id].image, dx, dy, a.tint)
		// Some costumes repeat the face ID in both optional slots.
		if v.overlays[id].name != s.sprites[id].name {
			drawPart(dst, v.overlays[id].image, dx, dy, a.tint)
		}
		if name := v.accessories[id].name; name != v.overlays[id].name && name != s.sprites[id].name {
			drawPart(dst, v.accessories[id].image, dx, dy, a.tint)
		}
	}
	left, offset := v.foregroundX, v.foregroundY
	if moving == 4 {
		left, offset = x, y
	}
	drawPart(dst, s.foreground.image, left, offset, v.foregroundTint)
}

func drawPart(dst *gfx.Surface, img *format.Image, dx, dy int, tint uint32) {
	if img == nil {
		return
	}
	dx, dy = dx+img.OffsetX, dy+img.OffsetY
	if tint == 0 || tint == 0xffffff {
		src := surfaceOf(img)
		dst.Blend(&src, dx, dy, 256)
		return
	}
	// 0x58 是按角色设置的 COLORREF，不能修改多角色共享的解码缓存。
	mul := [3]int{int(byte(tint>>16)), int(byte(tint>>8)), int(byte(tint))}
	x0, x1 := max(0, dx), min(dst.W, dx+img.Width)
	if x0 >= x1 {
		return
	}
	for row := max(0, dy); row < min(dst.H, dy+img.Height); row++ {
		src := img.Pix[((row-dy)*img.Width+x0-dx)*4:]
		out := dst.Pix[(row*dst.W+x0)*4:]
		for i := 0; i < (x1-x0)*4; i += 4 {
			alpha := int(src[i+3])
			if alpha == 0 {
				continue
			}
			for c, factor := range mul {
				channel := int(src[i+c])*factor/255
				out[i+c] = byte((channel*alpha+int(out[i+c])*(255-alpha))/255)
			}
		}
	}
}

func sampleMotion(keys []motionKey, percent int) (int, int) {
	if len(keys) == 0 {
		return 0, 0
	}
	from := keys[0]
	if percent <= from.at {
		return from.x, from.y
	}
	for _, to := range keys[1:] {
		if percent < to.at {
			d, n := int64(to.at-from.at), int64(percent-from.at)
			return int((int64(from.x)*(d-n)+int64(to.x)*n)/d),
				int((int64(from.y)*(d-n)+int64(to.y)*n)/d)
		}
		from = to
	}
	return from.x, from.y
}

func (s *Session) drawScene() {
	v, dst := &s.visual, s.frame
	now := time.Now()
	s.sampleAnimation(now)
	e := v.effect
	if v.scene == nil {
		v.scene = gfx.New(dst.W, dst.H)
		v.pending = true
	}
	if v.pending && e.kind == 0 {
		s.renderLayers(v.scene, 0, 0, 0)
		v.pending = false
	}
	if e.kind == 0 || e.kind == effectWait || !now.Before(e.end) {
		copy(dst.Pix, v.scene.Pix)
		v.nextFrame = e.end
		return
	}
	elapsed, duration := max(0, now.Sub(e.start)), e.end.Sub(e.start)
	v.nextFrame = now.Add(time.Second / 120)
	switch e.kind {
	case effectWipe:
		dst.Wipe(v.previous, v.scene, e.mask, int(elapsed*287/duration))
	case effectFade:
		mixOpaque(dst.Pix, v.previous.Pix, v.scene.Pix, int(elapsed*256/duration))
	case effectFlash:
		dst.Clear(0xffffffff)
		v.nextFrame = e.end
	case effectShake:
		// GL::ShakeEffect::vfunc_1 (0x544740 / 0x544570) 只有五个阶段，
		// 上下各偏移 10px 两次，再恢复原位。露出的边缘为黑色。
		dy := [...]int{10, -10, 10, -10, 0}[min(4, elapsed/shakeTick)]
		dst.Clear(0xff000000)
		dst.Blit(v.scene, 0, dy)
		v.nextFrame = e.start.Add((elapsed/shakeTick+1)*shakeTick)
	case effectPan:
		y := e.fromY + int(int64(e.toY-e.fromY)*int64(elapsed)/int64(duration))
		x := e.fromX + int(int64(e.toX-e.fromX)*int64(elapsed)/int64(duration))
		layer := e.layer
		if layer == 0 {
			layer = 4
		}
		s.renderLayers(dst, layer, x, y)
	case effectMove:
		x, y := sampleMotion(v.layers[e.layer-7].keys, int(elapsed*100/duration))
		s.renderLayers(dst, e.layer, x, y)
	}
}

// 场景画布均不透明，交叉淡化无需再计算 alpha 或分配临时表面。
func mixOpaque(dst, from, to []byte, weight int) {
	for i := 0; i+3 < len(dst); i += 4 {
		a, b, pixel := from[i:i+4], to[i:i+4], dst[i:i+4]
		pixel[0] = byte((int(a[0])*(256-weight)+int(b[0])*weight)>>8)
		pixel[1] = byte((int(a[1])*(256-weight)+int(b[1])*weight)>>8)
		pixel[2] = byte((int(a[2])*(256-weight)+int(b[2])*weight)>>8)
		pixel[3] = 255
	}
}

func (s *Session) drawMessagePlate() {
	t := s.messagePlate
	opacity := s.env.opacity()
	if opacity == 256 {
		s.drawTile(t)
		return
	}
	if opacity == 0 || t.image == nil {
		return
	}
	// 从 atlas 按行读取，因为图块的像素步长是大图宽度。
	for y := 0; y < t.rect.Dy(); y++ {
		offset := ((t.rect.Min.Y+y)*t.image.Width+t.rect.Min.X)*4
		row := gfx.Surface{W: t.rect.Dx(), H: 1, Pix: t.image.Pix[offset:offset+t.rect.Dx()*4]}
		s.frame.Blend(&row, t.x, t.y+y, opacity)
	}
}

func (s *Session) drawMessageCursor() {
	v := &s.visual
	if len(v.cursor) == 0 || s.skip {
		return
	}
	now := time.Now()
	if s.info.Width == 1024 {
		t, due := sampleAtlas(v.cursor, &v.cursorStart, now)
		origin := cursorOrigin(s.progress.product, v.cursor[0])
		t.x += origin.X
		t.y += origin.Y
		s.drawTile(t)
		v.nextFrame = due
		return
	}
	frame := now.UnixMilli()/cursorTick.Milliseconds() % int64(len(v.cursor))
	t := v.cursor[frame]
	if t.x < 32 && t.y < 32 {
		t.x += 995 + (s.info.Width-1280)/2
		t.y += 649 + s.info.Height-720
	}
	s.drawTile(t)
	v.nextFrame = now.Add(cursorTick)
}
