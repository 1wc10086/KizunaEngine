package vm

import (
	"fmt"
	"unicode/utf8"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/text"
)

type messageFrame struct {
	main, back format.Image
	nineSlice  bool
	area       [4]int32
}

func loadMessageFrame(sys *Sys, set, pattern int32) messageFrame {
	prefix := fmt.Sprintf("WAKU.%03d.%03d.", set, pattern)
	kind := sys.Gameexe.IntOr(prefix+"TYPE", sys.Gameexe.IntOr(fmt.Sprintf("WAKU.%03d.TYPE", set), 0))
	out := messageFrame{nineSlice: kind == 3 || kind == 4}
	copy(out.area[:], sys.Gameexe.Ints(prefix+"AREA"))
	out.main, _ = sys.LoadImage(sys.Gameexe.StrOr(prefix+"NAME", ""))
	out.back, _ = sys.LoadImage(sys.Gameexe.StrOr(prefix+"BACK", ""))
	return out
}

func messageGeometry(sys *Sys, index int, frame messageFrame, selection *SelSelection) text.Geometry {
	config := &sys.Text.Windows[index]
	content := text.ContentSize(&sys.Text.States[index], config)
	if selection != nil && selection.Layout.Kind == SelLayoutWindow && selection.Layout.Window == index {
		for _, item := range selection.Items {
			content.W = max(content.W, item.Rect.Right())
			content.H = max(content.H, item.Rect.Bottom())
		}
	}
	env := text.GeometryEnv{
		ScreenWidth: sys.Gfx.Width, ScreenHeight: sys.Gfx.Height,
		WakuAll: sys.Settings.WakuAll, Gameexe: sys.Gameexe,
		ContentWidth: content.W, ContentHeight: content.H,
	}
	if frame.main.Width > 0 {
		env.FrameMain = &text.Size{W: int32(frame.main.Width), H: int32(frame.main.Height)}
	}
	if frame.back.Width > 0 {
		env.FrameBack = &text.Size{W: int32(frame.back.Width), H: int32(frame.back.Height)}
	}
	return text.WindowGeometry(config, env)
}

func messageSurface(image format.Image) gfx.Surface {
	return gfx.Surface{Width: int32(image.Width), Height: int32(image.Height), RGBA: image.Pixels}
}

// PaintWindowBacking preserves the original mask's alpha and the underlying
// screen alpha. A transparent mask pixel leaves the scene untouched.
func PaintWindowBacking(dst *gfx.Surface, rect format.Rect, mask format.Image, attr text.WindowAttr, opacity uint8) {
	origin := rect
	rect = rect.Intersect(dst.Rect())
	strength := uint32(SelClamp8(attr.Alpha)) * uint32(opacity) / 255
	if strength == 0 || rect.Empty() {
		return
	}
	colour := [3]uint32{uint32(SelClamp8(attr.R)), uint32(SelClamp8(attr.G)), uint32(SelClamp8(attr.B))}
	for y := rect.Y; y < rect.Bottom(); y++ {
		for x := rect.X; x < rect.Right(); x++ {
			alpha := strength
			if mask.Width > 0 {
				mx, my := int(x-origin.X), int(y-origin.Y)
				if mx >= mask.Width || my >= mask.Height {
					continue
				}
				alpha = alpha * uint32(mask.Pixels[(my*mask.Width+mx)*4+3]) / 255
			}
			if alpha == 0 {
				continue
			}
			at := (int(y)*int(dst.Width) + int(x)) * 4
			for c := range colour {
				value := uint32(dst.RGBA[at+c])
				if attr.Filter == 0 {
					dst.RGBA[at+c] = uint8(min(value-min(value, alpha)+colour[c]*alpha/255, 255))
				} else {
					dst.RGBA[at+c] = uint8((value*(255-alpha) + colour[c]*alpha) / 255)
				}
			}
		}
	}
}

func drawMessageImage(dst *gfx.Surface, image format.Image, x, y int32, alpha uint8) {
	src := messageSurface(image)
	dst.Blit(&src, gfx.RegionOf(image, 0).Rect, x, y, alpha, gfx.BlendMask, nil)
}

func (f messageFrame) paint(dst *gfx.Surface, window format.Rect, attr text.WindowAttr, alpha uint8) {
	if f.nineSlice && f.main.Width > 0 {
		f.paintSlices(dst, window, attr, alpha)
		return
	}
	if f.back.Width > 0 {
		mask := format.NewRect(window.X, window.Y, int32(f.back.Width), int32(f.back.Height))
		PaintWindowBacking(dst, mask, f.back, attr, alpha)
	} else if f.main.Width == 0 {
		PaintWindowBacking(dst, window, format.Image{}, attr, alpha)
	}
	if f.main.Width > 0 {
		drawMessageImage(dst, f.main, window.X, window.Y, alpha)
	}
}

func (f messageFrame) paintSlices(dst *gfx.Surface, w format.Rect, attr text.WindowAttr, alpha uint8) {
	image := messageSurface(f.main)
	piece := func(i int32) format.Rect {
		if len(f.main.Regions) >= 12 {
			return gfx.RegionOf(f.main, i).Rect
		}
		corner := max(1, min(image.Width, image.Height)/3)
		x := [4]int32{0, corner, image.Width - corner, image.Width}
		y := [4]int32{0, corner, image.Height - corner, image.Height}
		column, row := i%3, min(i/3, 2)
		return format.NewRect(x[column], y[row], x[column+1]-x[column], y[row+1]-y[row])
	}
	tl, tc, tr := piece(0), piece(1), piece(2)
	ls, rs := piece(3), piece(6)
	if len(f.main.Regions) < 12 {
		rs = piece(5)
	}
	bl, bc, br := piece(9), piece(10), piece(11)
	PaintWindowBacking(dst, format.NewRect(w.X+ls.W-f.area[2], w.Y+tc.H-f.area[0],
		w.W-ls.W-rs.W+f.area[2]+f.area[3], w.H-tc.H-bc.H+f.area[0]+f.area[1]), format.Image{}, attr, alpha)
	draw := func(src format.Rect, x, y, width, height int32) {
		dst.StretchBlit(&image, src, format.NewRect(x, y, width, height), alpha, gfx.BlendMask)
	}
	draw(tl, w.X, w.Y, tl.W, tl.H)
	draw(tr, w.Right()-tr.W, w.Y, tr.W, tr.H)
	draw(bl, w.X, w.Bottom()-bl.H, bl.W, bl.H)
	draw(br, w.Right()-br.W, w.Bottom()-br.H, br.W, br.H)
	draw(tc, w.X+tl.W, w.Y, w.W-tl.W-tr.W, tc.H)
	draw(bc, w.X+bl.W, w.Bottom()-bc.H, w.W-bl.W-br.W, bc.H)
	draw(ls, w.X, w.Y+tl.H, ls.W, w.H-tl.H-bl.H)
	draw(rs, w.Right()-rs.W, w.Y+tr.H, rs.W, w.H-tr.H-br.H)
}

// WindowSelection is the VM layout shared by raster composition and hits.
func (m *Machine) WindowSelection() *SelSelection {
	if op, ok := m.CurrentLongOp().(*SelSelectOp); ok && op.Selection.Layout.Kind == SelLayoutWindow {
		return op.Selection
	}
	return nil
}

// DrawMessageWindows composites game assets and emits precisely positioned
// glyphs for the platform. The same bitmap path also serves screen captures.
func DrawMessageWindows(sys *Sys, dst *gfx.Surface, selection *SelSelection, windowShift, textShift [2]int32, emit func(SelPaintOp)) {
	if sys.Text == nil || sys.Text.HiddenTemporarily || sys.Gfx.InterfaceHidden {
		return
	}
	for i := range sys.Text.States {
		state := &sys.Text.States[i]
		if !state.Visible || sys.Text.DisplayOff[i] {
			continue
		}
		cfg := &sys.Text.Windows[i]
		frame := loadMessageFrame(sys, cfg.WakuSetno, cfg.WakuPattern(sys.Settings.WakuAll))
		geometry := messageGeometry(sys, i, frame, selection)
		alpha, dx, dy, scale := messageAnimation(sys, i, geometry.Window)
		if alpha == 0 {
			continue
		}
		window := geometry.Window
		window.X += windowShift[0] + dx
		window.Y += windowShift[1] + dy
		origin := [2]int32{geometry.Text.X + textShift[0] + dx, geometry.Text.Y + textShift[1] + dy}
		layer := dst
		if scale < 1 {
			layer = dst.Clone()
		}
		glyph := func(op SelPaintOp) {
			if emit == nil {
				return
			}
			if scale < 1 {
				op.X = window.X + int32(float64(window.W)*(1-scale)/2+float64(op.X-window.X)*scale)
				op.Y = window.Y + int32(float64(window.H)*(1-scale)/2+float64(op.Y-window.Y)*scale)
				op.Size = max(1, int32(float64(op.Size)*scale))
			}
			emit(op)
		}
		drawMessageWindow(sys, layer, i, frame, geometry, window, origin, selection, alpha, glyph)
		if scale < 1 {
			target := format.NewRect(window.X+int32(float64(window.W)*(1-scale)/2),
				window.Y+int32(float64(window.H)*(1-scale)/2), max(1, int32(float64(window.W)*scale)),
				max(1, int32(float64(window.H)*scale)))
			dst.StretchBlit(layer, window, target, alpha, gfx.BlendCopy)
		}
	}
}

func drawMessageWindow(sys *Sys, frame *gfx.Surface, i int, skin messageFrame, g text.Geometry, w format.Rect, origin [2]int32, selection *SelSelection, alpha uint8, emit func(SelPaintOp)) {
	cfg, state := &sys.Text.Windows[i], &sys.Text.States[i]
	attr := cfg.EffectiveAttr(text.WindowAttr(sys.Settings.WindowAttr))
	faces := func(behind bool) {
		for n, name := range state.Faces {
			if name == nil || n >= len(cfg.Faces) {
				continue
			}
			face := cfg.Faces[n]
			if (face.Behind != 0) != behind {
				continue
			}
			if image, ok := sys.LoadImage(*name); ok {
				image = sys.toneImage(image, sysExtraFaceToneKey)
				drawMessageImage(frame, image, g.Text.X+face.X, g.Text.Y+face.Y, alpha)
			}
		}
	}
	faces(true)
	skin.paint(frame, w, attr, alpha)
	for _, button := range WindowButtonLayout(sys, i, g, [2]int32{w.X - g.Window.X, w.Y - g.Window.Y}, alpha) {
		if image, ok := sys.LoadImage(button.Image); ok {
			src := messageSurface(image)
			frame.Blit(&src, button.Src, button.Dest.X, button.Dest.Y, alpha, gfx.BlendMask, nil)
		}
	}
	faces(false)
	put := func(c rune, x, y, size int32, colour [3]uint8, shadow *[3]uint8) {
		emit(SelPaintOp{Kind: SelPaintGlyph, Char: c, X: x, Y: y, Size: size,
			Colour: [4]uint8{colour[0], colour[1], colour[2], 255}, Shadow: shadow, Alpha: alpha})
	}
	for _, ch := range state.Chars {
		put(ch.C, origin[0]+ch.X, origin[1]+ch.Y, ch.Size, ch.Colour, ch.Shadow)
	}
	for _, op := range SelDrawWindowItems(sys, selection, i, origin, alpha) {
		if op.Kind == SelPaintRect {
			PaintWindowBacking(frame, op.Rect, format.Image{}, text.WindowAttr{
				R: int32(op.Colour[0]), G: int32(op.Colour[1]), B: int32(op.Colour[2]), Alpha: int32(op.Colour[3]), Filter: op.Filter,
			}, op.Alpha)
		} else {
			emit(op)
		}
	}
	colour, shadow := SelColourIndex(sys, 0), [3]uint8{}
	for _, ruby := range state.Rubies {
		size := max(1, cfg.LubySize)
		count := int32(utf8.RuneCountInString(ruby.Text))
		if count == 0 {
			continue
		}
		width := messageTextWidth(ruby.Text, size)
		span, gap := ruby.X2-ruby.X1, int32(0)
		if count > 1 {
			gap = max(0, span-width) / count
		}
		x := origin[0] + ruby.X1 + max(0, span-width-gap*(count-1))/2
		for _, c := range ruby.Text {
			put(c, x, origin[1]+ruby.Y-size, size, colour, &shadow)
			x += int32(format.CellWidth(c))*size/2 + gap
		}
	}
	if cfg.NameMod == 1 && state.Namebox != nil {
		name := *state.Namebox
		skin := loadMessageFrame(sys, cfg.NameWakuSetno, 0)
		size := max(1, cfg.NameMojiSize)
		pitch := size + cfg.NameMojiRep
		width := messageTextWidth(name, pitch)
		bw, bh := max(width, cfg.NameMojiMin*pitch)+cfg.NameMojiPos.X*2, size+cfg.NameMojiPos.Y*2
		if skin.main.Width > 0 {
			bw, bh = int32(skin.main.Width), int32(skin.main.Height)
		} else if skin.back.Width > 0 {
			bw, bh = int32(skin.back.Width), int32(skin.back.Height)
		}
		x := cfg.NamePos.X
		if cfg.NameWakuDir == 0 {
			x += w.X
		}
		y := w.Y + cfg.NamePos.Y - bh
		skin.paint(frame, format.NewRect(x, y, bw, bh), attr, alpha)
		tx := x + cfg.NameMojiPos.X
		if cfg.NameCentering {
			tx = x + (bw-width)/2
		}
		for _, c := range name {
			put(c, tx, y+(bh-size)/2, size, colour, &shadow)
			tx += int32(format.CellWidth(c)) * pitch / 2
		}
	}
	if i == sys.Text.Active && sys.Text.WaitingSince != nil {
		drawMessageCursor(sys, frame, cfg, state, g, origin)
	}
}

func messageTextWidth(value string, size int32) (width int32) {
	for _, c := range value {
		width += int32(format.CellWidth(c)) * size / 2
	}
	return width
}

func drawMessageCursor(sys *Sys, frame *gfx.Surface, cfg *text.WindowConfig, state *text.WindowState, g text.Geometry, origin [2]int32) {
	key := fmt.Sprintf("CURSOR.%03d.", sys.KeyCursor)
	image, ok := sys.LoadImage(sys.Gameexe.StrOr(key+"NAME", ""))
	if !ok {
		return
	}
	src := messageSurface(image)
	w, h := src.Height, src.Height
	if size, ok := sys.Gameexe.IntAt(key+"SIZE", 0); ok {
		w = size
	}
	if size, ok := sys.Gameexe.IntAt(key+"SIZE", 1); ok {
		h = size
	}
	frames := max(1, sys.Gameexe.IntOr(key+"CONT", 1))
	speed := max(1, sys.Gameexe.IntOr(key+"SPEED", 1000))
	elapsed := sys.Now() - min(sys.Now(), *sys.Text.WaitingSince)
	current := int32(elapsed / uint64(max(1, speed/frames)) % uint64(frames))
	x, y := g.Text.Right()-w, g.Text.Bottom()-h
	switch cfg.Keycur.Mode {
	case 1:
		x, y = origin[0]+state.X, origin[1]+state.Y
	case 2:
		x, y = origin[0]+cfg.Keycur.X, origin[1]+cfg.Keycur.Y
	}
	frame.Blit(&src, format.NewRect(current*w, 0, w, h), x, y, 255, gfx.BlendMask, nil)
}

func messageAnimation(sys *Sys, index int, w format.Rect) (uint8, int32, int32, float64) {
	state, cfg := &sys.Text.States[index], &sys.Text.Windows[index]
	a := state.Animation
	if a == nil {
		return 255, 0, 0, 1
	}
	mode, duration := cfg.CloseAnmMod, cfg.CloseAnmTime
	if a.Opening {
		mode, duration = cfg.OpenAnmMod, cfg.OpenAnmTime
	}
	now := sys.Now()
	shown := float64(now-min(now, a.Start)) / float64(max(1, duration))
	if shown >= 1 {
		state.Animation = nil
		state.Visible = a.Opening
		if !a.Opening {
			return 0, 0, 0, 1
		}
		return 255, 0, 0, 1
	}
	if !a.Opening {
		shown = 1 - shown
	}
	up, down := -w.Bottom(), sys.Gfx.Height-w.Y
	left, right := -w.Right(), sys.Gfx.Width-w.X
	dx, dy := int32(0), int32(0)
	vertical, horizontal := down, right
	if -up < down {
		vertical = up
	}
	if -left < right {
		horizontal = left
	}
	switch mode {
	case 1:
		return uint8(shown * 255), 0, 0, 1
	case 2:
		dy = up
	case 3:
		dy = down
	case 4:
		dx = left
	case 5:
		dx = right
	case 6:
		dy = vertical
	case 7:
		dx = horizontal
	case 8:
		if max(vertical, -vertical) < max(horizontal, -horizontal) {
			dy = vertical
		} else {
			dx = horizontal
		}
	case 9, 10, 11, 12, 13, 14, 15, 16:
		return 255, 0, 0, max(0.01, shown)
	}
	return 255, int32(float64(dx) * (1 - shown)), int32(float64(dy) * (1 - shown)), 1
}
