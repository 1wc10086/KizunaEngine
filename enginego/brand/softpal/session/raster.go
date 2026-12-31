package session

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unsafe"

	"kizuna/enginego/brand/softpal/gfx"
	"kizuna/enginego/brand/softpal/vm"
)

type spriteDraw struct {
	sprite vm.Sprite
	depth int32
	outgoing *vm.Sprite
}

// Compose draws VM scene objects in PAL priority order. The cache key includes
// the sort result and the atlas, paint and blend state so script changes to
// an existing sprite can invalidate a frame without replacing the asset name.
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rm == nil {
		return false, errNotOpen
	}
	width, height := s.info.Width, s.info.Height
	size := width * height * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("softpal: compose buffer has %d bytes, need %d", n, size)
	}
	draws := s.drawListLocked()
	sceneSig := s.frameSignature(draws)
	sig := s.textFrameSignature(sceneSig)
	elapsed := uint32(0)
	effect := s.transition
	if effect != nil {
		elapsed = s.totalMS - effect.started
		if elapsed >= effect.duration {
			s.transition, effect = nil, nil
		}
		// Effect time changes pixels even when all input sprites are static.
		sig = (sig ^ uint64(s.effectSerial)) * 1099511628211
		sig = (sig ^ uint64(elapsed)) * 1099511628211
	}
	var window vm.WindowEffects
	if s.machine != nil {
		window = s.machine.Effects
	}
	shakeX, shakeY := window.ShakeOffset(s.totalMS)
	flashColor, flashAlpha := window.FlashColor(s.totalMS)
	sig = effectSignature(sig, shakeX, shakeY, flashColor, flashAlpha, window.Raster, window.RasterDepth)
	if !s.listDisplayed && sig == s.lastSig && len(s.framePixels) == size {
		return false, nil
	}
	if len(s.framePixels) != size {
		s.framePixels = make([]byte, size)
	}
	pixels := s.framePixels
	overlays := s.bitmapDrawsLocked()
	// A complete base can be reused when text is above the last PAL sprite.
	// When a foreground sprite intersects that depth, keep the ordered pass.
	raster := window.Raster.X != 0 || window.Raster.Y != 0
	cacheable := !raster && (len(overlays) == 0 || len(draws) == 0 || overlays[0].depth >= draws[len(draws)-1].depth)
	if cacheable {
		if s.sceneSig != sceneSig || len(s.scenePixels) != size {
			if len(s.scenePixels) != size {
				s.scenePixels = make([]byte, size)
			}
			s.drawSceneLocked(s.scenePixels, width, height, draws, vm.WindowEffects{})
			s.sceneSig, s.sceneOpaque = sceneSig, s.opaqueBlend
		}
		copy(pixels, s.scenePixels)
		s.opaqueBlend = s.sceneOpaque
		for i := range overlays {
			s.drawSpriteLocked(pixels, width, height, &overlays[i].sprite, false)
		}
	} else {
		draws = append(draws, overlays...)
		sort.SliceStable(draws, func(i, j int) bool { return draws[i].depth < draws[j].depth })
		s.drawSceneLocked(pixels, width, height, draws, window)
	}
	if effect != nil {
		effect.draw(pixels, width, height, elapsed)
	}
	if shakeX != 0 || shakeY != 0 {
		s.shiftFrameLocked(pixels, width, height, shakeX, shakeY)
	}
	if flashAlpha != 0 {
		flashFrame(pixels, flashColor, flashAlpha)
	}
	s.lastSig, s.listDisplayed = sig, false
	out := unsafe.Slice((*byte)(dst), size)
	for i := 0; i < size; i += 4 {
		src, dst := pixels[i:i+4], out[i:i+4]
		dst[0], dst[1], dst[2], dst[3] = src[2], src[1], src[0], src[3]
	}
	return true, nil
}

func (s *Session) drawSceneLocked(pixels []byte, width, height int, draws []spriteDraw, window vm.WindowEffects) {
	clear(pixels)
	for i := 3; i < len(pixels); i += 4 {
		pixels[i] = 255
	}
	// The sticky PAL lane lives within a traversal. Repeated composition or
	// text-only updates must start the base pass from the same blend state.
	s.opaqueBlend = false
	rasterPending := window.Raster.X != 0 || window.Raster.Y != 0
	for i := range draws {
		draw := &draws[i]
		if rasterPending && draw.depth > window.RasterDepth {
			s.drawRasterStageLocked(pixels, width, height, window.Raster)
			rasterPending = false
		}
		if draw.outgoing == nil {
			s.drawSpriteLocked(pixels, width, height, &draw.sprite, false)
		} else {
			s.drawSpriteCrossfadeLocked(pixels, width, height, draw.outgoing, &draw.sprite)
		}
	}
	if rasterPending {
		s.drawRasterStageLocked(pixels, width, height, window.Raster)
	}
}

func (s *Session) drawListLocked() []spriteDraw {
	m := s.machine
	if m == nil {
		return nil
	}
	slots := m.SceneSprites()
	slotIDs := make([]int32, 0, len(slots))
	for slot := range slots {
		slotIDs = append(slotIDs, slot)
	}
	slices.Sort(slotIDs)
	buttons := m.Buttons.All()
	draws := make([]spriteDraw, 0, len(slots)+len(buttons)+1)
	if sp := m.Backbuffer; sp != nil {
		draws = append(draws, spriteDraw{sprite: *sp, depth: sp.Priority - sp.Z})
	}
	for _, slot := range slotIDs {
		sp := slots[slot]
		if sp.Visible && (sp.Asset != "" || sp.Solid || sp.Surface != nil) {
			draw := spriteDraw{sprite: sp, depth: sp.Priority - sp.Z}
			if old, incoming, outgoing, active := m.SpriteFade(slot, sp); active {
				if old != nil && !old.Visible {
					continue
				}
				draw.outgoing = old
				draw.sprite.Alpha = incoming
				if old != nil {
					old.Alpha = outgoing
				}
			}
			draws = append(draws, draw)
		}
		if preview := sp.Thumbnail; sp.Visible && preview != nil {
			image := preview.Image
			draws = append(draws, spriteDraw{sprite: vm.Sprite{
				Surface:image.RGBA, Width:image.Width, Height:image.Height,
				X:preview.X, Y:preview.Y, Generation:preview.Revision, ScaleX:100, ScaleY:100, Alpha:sp.Alpha,
			}, depth:sp.Priority-sp.Z+1})
		}
	}
	if panel, ok := m.ADVWindowSprite(&s.assets); ok {
		draws = append(draws, spriteDraw{sprite: panel, depth: m.ADVDepth()})
	}
	choices, _ := m.SelectVisuals()
	for _, sp := range choices {
		draws = append(draws, spriteDraw{sprite: sp, depth: sp.Priority})
	}
	for _, icon := range m.HistoryIconSprites() {
		draws = append(draws, spriteDraw{sprite: icon, depth: icon.Priority})
	}
	hover := m.HitButton(s.mouseX, s.mouseY)
	for _, btn := range buttons {
		visible,alpha:=m.ADVButtonPresentation(btn)
		if !visible || btn.Width <= 0 || btn.Height <= 0 {
			continue
		}
		sp := vm.Sprite{
			Asset: btn.Asset, X: btn.X, Y: btn.Y,
			Width: btn.Width, Height: btn.Height, ScaleX: 100, ScaleY: 100,
			Alpha: int32(alpha), Color: btn.Color, Solid: btn.Solid,
			TintSet: btn.TintSet,
			UseCell: true, CellY: m.Buttons.CellRow(btn, hover), Raster: btn.Raster,
		}
		if btn.TintSet {
			sp.Color = btn.Tint
		}
		if len(btn.Surface) != 0 {
			sp.Surface, sp.Generation = btn.Surface, btn.Generation
			sp.Width, sp.Height = btn.TextureWidth, btn.TextureHeight
			sp.CellWidth, sp.CellHeight = btn.Width, btn.Height
		}
		m.ApplyButtonVisual(btn, &sp)
		draws = append(draws, spriteDraw{sprite: sp, depth: btn.Priority - sp.Z})
	}
	sort.SliceStable(draws, func(i, j int) bool { return draws[i].depth < draws[j].depth })
	return draws
}

func (s *Session) drawSpriteLocked(dst []byte, width, height int, sp *vm.Sprite, target bool, linearAlpha ...bool) {
	var tex *decodedTexture
	if sp.Surface != nil {
		tex = &decodedTexture{width: int(sp.Width), height: int(sp.Height), rgba: sp.Surface, cellW: int(sp.CellWidth), cellH: int(sp.CellHeight)}
	} else if sp.Movie != nil {
		surface := s.surfaceMovies[sp.Movie]
		if surface == nil || surface.texture == nil {
			return
		}
		tex = surface.texture
	} else if sp.Solid {
		tex = &decodedTexture{width: int(sp.Width), height: int(sp.Height)}
		if strings.EqualFold(sp.Asset, "BK_BLACK") || strings.EqualFold(sp.Asset, "BK_WHITE") {
			sp.X, sp.Y, sp.ScaleX, sp.ScaleY = 0, 0, 100, 100
		}
	} else {
		tex = s.loadTexture(sp.Asset)
		if tex == nil {
			return
		}
	}
	left, top, right, bottom := spriteSourceRect(sp, tex)
	srcW, srcH := right-left, bottom-top
	if srcW <= 0 || srcH <= 0 || sp.ScaleX <= 0 || sp.ScaleY <= 0 {
		return
	}
	mode := sp.RenderMode
	if s.assets.Registered && mode == 11 {
		s.opaqueBlend = true
	} else if !s.assets.Registered && mode > 4 {
		mode = 1
	}
	tint := uint32(0xFFFFFF)
	if sp.TintSet && !s.opaqueBlend && !sp.Solid {
		tint = sp.Color
	}
	rgba := s.paintedTextureLocked(tex, sp)
	if !s.opaqueBlend && mode <= 1 && tint == 0xffffff &&
		sp.ScaleX == 100 && sp.ScaleY == 100 && sp.RotZ%512 == 0 && sp.Raster.X == 0 && sp.Raster.Y == 0 {
		x, y := int(sp.X)-int(sp.CenterX), int(sp.Y)-int(sp.CenterY)
		opacity := int(min(255, max(0, sp.Alpha)))
		if !target {
			blitPALNormal(dst, width, height, rgba, tex.width, x, y, left, top, srcW, srcH, opacity, sp.Color)
			return
		}
		if rgba != nil && len(linearAlpha) != 0 && linearAlpha[0] {
			blitPALFadeLayer(dst, width, height, rgba, tex.width, x, y, left, top, srcW, srcH, opacity)
			return
		}
	}
	scaleX, scaleY := float64(sp.ScaleX)/100, float64(sp.ScaleY)/100
	drawW, drawH := float64(srcW)*scaleX, float64(srcH)*scaleY
	centerX := float64(int64(sp.X)-int64(sp.CenterX)) + float64(srcW)/2
	centerY := float64(int64(sp.Y)-int64(sp.CenterY)) + float64(srcH)/2
	if sp.ScaleAtOrigin {
		centerX += (drawW-float64(srcW))/2
		centerY += (drawH-float64(srcH))/2
	}
	// PAL's rotation lane is a 512-step turn. Inverse sampling preserves
	// the rotation center and avoids holes in the temporary sprite image.
	sin, cos := math.Sincos(float64(sp.RotZ%512) * (2 * math.Pi / 512))
	boundX := (math.Abs(cos)*drawW + math.Abs(sin)*drawH) / 2
	boundY := (math.Abs(sin)*drawW + math.Abs(cos)*drawH) / 2
	x0, x1 := pixelBounds(centerX, boundX, width)
	y0, y1 := pixelBounds(centerY, boundY, height)
	alpha := float64(min(255, max(0, sp.Alpha))) / 255
	raster := sp.Raster.X != 0 || sp.Raster.Y != 0
	for y := y0; y < y1; y++ {
		dy := float64(y) + 0.5 - centerY
		for x := x0; x < x1; x++ {
			dx := float64(x) + 0.5 - centerX
			sx := (dx*cos+dy*sin)/scaleX + float64(srcW)/2
			sy := (dy*cos-dx*sin)/scaleY + float64(srcH)/2
			if sx < 0 || sy < 0 || sx >= float64(srcW) || sy >= float64(srcH) {
				continue
			}
			pixel := sp.Color
			if rgba != nil {
				column, row := left+int(sx), top+int(sy)
				if raster {
					u := float32((float64(left)+sx)/float64(tex.width))
					v := float32((float64(top)+sy)/float64(tex.height))
					column, row = rasterCoordinates(sp.Raster, u, v, tex.width, tex.height)
				}
				offset := (row*tex.width + column) * 4
				pixel = uint32(rgba[offset+3])<<24 | uint32(rgba[offset])<<16 |
					uint32(rgba[offset+1])<<8 | uint32(rgba[offset+2])
			}
			di := (y*width + x) * 4
			op := mode
			if s.opaqueBlend {
				op = 11
			}
			blendPAL(dst[di:di+3], pixel, tint, alpha, op)
			if target {
				sourceAlpha := float64(pixel>>24) * alpha
				if len(linearAlpha) != 0 && linearAlpha[0] {
					dst[di+3] = byte(sourceAlpha+0.5)
				} else {
					dst[di+3] = blendComponent(float64(dst[di+3]), sourceAlpha, sourceAlpha/255, op)
				}
			}
		}
	}
}

func pixelBounds(center, half float64, limit int) (int, int) {
	return int(max(0, min(float64(limit), math.Floor(center-half)))),
		int(max(0, min(float64(limit), math.Ceil(center+half))))
}

func spriteSourceRect(sp *vm.Sprite, tex *decodedTexture) (left, top, right, bottom int) {
	if sp.UseCell && !sp.Solid {
		cw := min(tex.width, max(1, tex.cellW))
		ch := min(tex.height, max(1, tex.cellH))
		left = int(min(int64(tex.width-cw), max(0, int64(sp.CellX)*int64(cw))))
		top = int(min(int64(tex.height-ch), max(0, int64(sp.CellY)*int64(ch))))
		return left, top, left + cw, top + ch
	}
	if r := sp.Rect; r != [4]int32{} {
		return max(0, int(r[0])), max(0, int(r[1])), min(tex.width, int(r[2])), min(tex.height, int(r[3]))
	}
	return 0, 0, tex.width, tex.height
}

func blendPAL(dst []byte, pixel, tint uint32, alpha float64, mode int32) {
	a := float64(pixel>>24) * alpha / 255
	for i := range dst {
		shift := uint(16 - i*8)
		s := float64((pixel>>shift)&255) * float64((tint>>shift)&255) / 255
		d := float64(dst[i])
		dst[i] = blendComponent(d, s, a, mode)
	}
}

func blendComponent(d, s, a float64, mode int32) byte {
	var result float64
	switch mode {
	case 2:
		result = s*a + d
	case 3, 5:
		result = d * s / 255
	case 4:
		result = d * d / 255
	case 6:
		result = s*(1-d/255) + d
	case 7:
		result = min(s, d)
	case 8:
		result = max(s, d)
	case 9:
		result = s + d
	case 10:
		result = d - s
	case 11:
		result = s
	default:
		result = s*a + d*(1-a)
	}
	return byte(min(255, max(0, result+0.5)))
}

// PAL draws the temporary list in registration order, clears blend state
// between callbacks, and copies the capture into the center of a large
// enough destination. The resulting pixels belong to the destination only.
func (s *Session) renderTargetLocked(dst *vm.Sprite, sources []vm.Sprite) bool {
	w, h := s.info.Width, s.info.Height
	dw, dh := int(dst.Width), int(dst.Height)
	s.opaqueBlend = false
	if w <= 0 || h <= 0 || dw < w || dh < h || int64(dw)*int64(dh) > 4096*4096 {
		return true
	}
	pixels := make([]byte, w*h*4)
	for i := range sources {
		s.opaqueBlend = false
		s.drawSpriteLocked(pixels, w, h, &sources[i], true)
	}
	s.opaqueBlend = false
	surface := make([]byte, dw*dh*4)
	x, y := (dw-w)/2, (dh-h)/2
	for row := 0; row < h; row++ {
		from, to := row*w*4, ((row+y)*dw+x)*4
		copy(surface[to:to+w*4], pixels[from:from+w*4])
	}
	dst.Surface, dst.Solid = surface, false
	dst.Paint, dst.Paints = vm.PaintRequest{}, nil
	s.lastSig, s.sceneSig = 0, 0
	return true
}


// A PAL paint changes one sprite's surface. The cached RGBA asset remains
// shared and immutable because other sprites can display the same file.
func (s *Session) replayPaintsLocked(tex *decodedTexture, sp *vm.Sprite) []byte {
	if len(sp.Paints) == 0 && sp.Paint.Asset == "" {
		return tex.rgba
	}
	// Replaying into a private buffer preserves shared textures. An
	// option reset restores the first backup, discarding intervening edits.
	rgba := slices.Clone(tex.rgba)
	if sp.Solid {
		if tex.width <= 0 || tex.height <= 0 || int64(tex.width)*int64(tex.height) > 4096*4096 {
			return nil
		}
		rgba = make([]byte, tex.width*tex.height*4)
		fillSurface(rgba, tex.width, tex.height, [4]int32{}, sp.Color)
	}
	if sp.Paint.Asset != "" {
		s.paintLocked(rgba, tex, sp.Paint)
	}
	backup := slices.Clone(sp.FilterBackup)
	for _, paint := range sp.Paints {
		switch paint.Kind {
		case vm.PaintFill:
			fillSurface(rgba, tex.width, tex.height, paint.Rect, paint.Color)
		case vm.PaintFilter:
			if paint.Mode == 0 {
				if backup != nil {
					rgba, backup = backup, nil
				}
			} else {
				if backup == nil {
					backup = slices.Clone(rgba)
				}
				gfx.Filter(rgba, tex.width, tex.height, paint.Mode)
			}
		default:
			s.paintLocked(rgba, tex, paint)
		}
	}
	return rgba
}

func fillSurface(rgba []byte, width, height int, rect [4]int32, color uint32) {
	l, t, r, b := 0, 0, width, height
	if rect != [4]int32{} {
		l, t, r, b = max(0, int(rect[0])), max(0, int(rect[1])), min(width, int(rect[2])), min(height, int(rect[3]))
	}
	pixel := [4]byte{byte(color >> 16), byte(color >> 8), byte(color), byte(color >> 24)}
	for y := t; y < b; y++ {
		for x := l; x < r; x++ {
			i := (y*width + x)*4
			copy(rgba[i:i+4], pixel[:])
		}
	}
}

func (s *Session) paintLocked(dst []byte, tex *decodedTexture, paint vm.PaintRequest) {
	src := s.loadTexture(paint.Asset)
	if src == nil {
		return
	}
	dx, dy, sx, sy := int64(paint.DstX), int64(paint.DstY), int64(paint.SrcX), int64(paint.SrcY)
	x0, y0 := max(0, -dx, -sx), max(0, -dy, -sy)
	x1 := min(int64(paint.Width), int64(tex.width)-dx, int64(src.width)-sx)
	y1 := min(int64(paint.Height), int64(tex.height)-dy, int64(src.height)-sy)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := ((dy+y)*int64(tex.width) + dx + x) * 4
			j := ((sy+y)*int64(src.width) + sx + x) * 4
			sa, da := int(src.rgba[j+3]), int(dst[i+3])
			alpha := sa + da*(255-sa)/255
			if alpha == 0 {
				continue
			}
			for c := int64(0); c < 3; c++ {
				dst[i+c] = byte((int(src.rgba[j+c])*sa + int(dst[i+c])*da*(255-sa)/255) / alpha)
			}
			dst[i+3] = byte(alpha)
		}
	}
}

func (s *Session) frameSignature(draws []spriteDraw) uint64 {
	hash := uint64(14695981039346656037)
	mix := func(value int32) { hash = (hash ^ uint64(uint32(value))) * 1099511628211 }
	mixName := func(name string) {
		mix(int32(len(name)))
		for i := range len(name) {
			mix(int32(name[i]))
		}
	}
	mixPaint := func(p vm.PaintRequest) {
		mixName(p.Asset)
		mix(int32(p.Kind))
		mix(int32(p.Color))
		for _, v := range p.Rect {
			mix(v)
		}
		for _, v := range [...]int32{p.DstX, p.DstY, p.SrcX, p.SrcY, p.Width, p.Height, p.Mode} {
			mix(v)
		}
	}
	mixSprite := func(sp *vm.Sprite) {
		mixName(sp.Asset)
		mix(int32(len(sp.Surface)))
		if len(sp.Surface) != 0 {
			// Render-target recapture replaces the pixel allocation without
			// changing the sprite identity used by action bindings.
			address := uint64(uintptr(unsafe.Pointer(unsafe.SliceData(sp.Surface))))
			mix(int32(address))
			mix(int32(address >> 32))
		}
		mix(int32(sp.Generation))
		mix(int32(math.Float32bits(sp.Raster.Phase)))
		mix(int32(math.Float32bits(sp.Raster.X)))
		mix(int32(math.Float32bits(sp.Raster.Y)))
		if sp.Movie != nil {
			mix(int32(s.surfaceRevision))
		}
		for _, v := range [...]int32{sp.X, sp.Y, sp.Width, sp.Height, sp.ScaleX,
			sp.ScaleY, sp.Alpha, int32(sp.Color), sp.CenterX, sp.CenterY, sp.RotZ, sp.CellWidth, sp.CellHeight,
			sp.RenderMode, sp.CellX, sp.CellY, sp.Rect[0], sp.Rect[1], sp.Rect[2], sp.Rect[3]} {
			mix(v)
		}
		for _, flag := range [...]bool{sp.UseCell, sp.TintSet, sp.Solid, sp.ScaleAtOrigin} {
			if flag {
				mix(1)
			} else {
				mix(0)
			}
		}
		mixPaint(sp.Paint)
		mix(int32(len(sp.Paints)))
		for _, paint := range sp.Paints {
			mixPaint(paint)
		}
	}
	for _, draw := range draws {
		mix(draw.depth)
		if draw.outgoing != nil {
			mix(1)
			mixSprite(draw.outgoing)
		} else {
			mix(0)
		}
		mixSprite(&draw.sprite)
	}
	return hash
}


func (s *Session) textFrameSignature(hash uint64) uint64 {
	if s.machine == nil {
		return hash
	}
	mix := func(value uint64) { hash = (hash ^ value) * 1099511628211 }
	mix(uint64(s.machine.Font.Effect))
	mix(uint64(s.machine.Font.Type))
	mix(uint64(uint32(s.machine.ADVDepth())))
	mix(uint64(uint32(s.machine.HistoryDepth())))
	mix(uint64(s.machine.Font.BitmapRevision))
	if s.showWaitMarkLocked() {
		mix(uint64(s.totalMS/180) + 1)
		line := s.machine.ADVVisual(s.machine.Text.Lines[len(s.machine.Text.Lines)-1])
		for _, value := range [...]int32{line.X, line.Y, line.Size, int32(line.Color), int32(line.Opacity)} {
			mix(uint64(uint32(value)))
		}
		for i := range len(line.Text) {
			mix(uint64(line.Text[i]))
		}
	} else {
		mix(0)
	}
	for _, line := range s.bitmapRuns {
		for _, value := range [...]int32{line.X,line.Y,line.Size,int32(line.Color),int32(line.Outline),line.ClipWidth,line.Depth,int32(line.Opacity)} {
			mix(uint64(uint32(value)))
		}
		if line.HasDepth {
			mix(1)
		} else {
			mix(0)
		}
		if line.HasOpacity {
			mix(1)
		} else {
			mix(0)
		}
		for _, band := range line.RevealBands {
			mix(uint64(uint32(band.Left)))
			mix(uint64(uint32(band.Right)))
			mix(uint64(band.Opacity))
		}
		mix(uint64(len(line.Text)))
		for i := range len(line.Text) {
			mix(uint64(line.Text[i]))
		}
	}
	return hash
}

func (s *Session) copySpritePixelsLocked(sp vm.Sprite) (vm.Thumbnail, bool) {
	var tex *decodedTexture
	switch {
	case len(sp.Surface) != 0:
		tex = &decodedTexture{width: int(sp.Width), height: int(sp.Height), rgba: sp.Surface}
	case sp.Movie != nil:
		if movie := s.surfaceMovies[sp.Movie]; movie != nil {
			tex = movie.texture
		}
	case sp.Solid:
		tex = &decodedTexture{width: int(sp.Width), height: int(sp.Height)}
	default:
		tex = s.loadTexture(sp.Asset)
	}
	if tex == nil || tex.width <= 0 || tex.height <= 0 || int64(tex.width)*int64(tex.height) > 4096*4096 {
		return vm.Thumbnail{}, false
	}
	rgba := s.paintedTextureLocked(tex, &sp)
	if sp.Solid && rgba == nil {
		rgba = make([]byte, tex.width*tex.height*4)
		fillSurface(rgba, tex.width, tex.height, [4]int32{}, sp.Color)
	} else {
		rgba = slices.Clone(rgba)
	}
	if len(rgba) != tex.width*tex.height*4 {
		return vm.Thumbnail{}, false
	}
	return vm.Thumbnail{Width: int32(tex.width), Height: int32(tex.height), RGBA: rgba}, true
}
