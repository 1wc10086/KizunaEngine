package session

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

const (
	ink      = 0xff181818
	face     = 0xffd4d0c8
	light    = 0xfff7f5f0
	shadow   = 0xff736e64
	selected = 0xff0a246a
	paper    = 0xffffffff
)

func (s *Session) frameLocked() stage.Frame {
	if s.frameKey == s.curRevision {
		return s.frame
	}
	f := stage.Frame{Scene: s.sceneAt()}
	s.paintMessage(&f)
	s.paintSelection(&f)
	s.paintPanel(&f, s.ui)
	if img := s.generated["#marble-capi-preview"]; img != nil {
		// OpSetPreview is an overlay on the current scene, not a replacement
		// for the scenario state. Clearing it returns to the same VM position.
		sz := img.Bounds().Size()
		f.Add(stage.Sprite("#marble-capi-preview", (stage.Width-sz.X)/2, (stage.Height-sz.Y)/2))
	}
	if s.settings().FontFamily != 0 {
		family := s.settings().renderFont()
		for i := range f.Text {
			f.Text[i].FontFamily = family
		}
	}
	s.frame, s.frameKey = f, s.curRevision
	return f
}

func (s *Session) DrawList() core.DrawList { return s.DrawListWithCapabilities(0) }

func (s *Session) DrawListWithCapabilities(caps core.DrawListCapabilities) core.DrawList {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.render == nil {
		return core.DrawList{}
	}
	f := s.frameLocked()
	s.textRuns = f.Text
	list, err := s.render.DrawList(f.Scene, caps, s.curRevision)
	if err != nil {
		_, _ = s.fail(err)
		return core.DrawList{Version: 1, Width: stage.Width, Height: stage.Height, Unsupported: err.Error()}
	}
	s.frameOnly = true
	return list
}

func (s *Session) BakeTextureInto(id uint32, dst []byte) (core.BakedTexInfo, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.render == nil {
		return core.BakedTexInfo{}, 0
	}
	return s.render.BakeTextureInto(id, dst)
}

func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]core.TextRun(nil), s.textRuns...)
}

func (s *Session) ComposeWritesBGRA() bool { return true }

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.render == nil {
		return false, errNotOpen
	}
	const size = stage.Width * stage.Height * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("marble: compose buffer has %d bytes, need %d", n, size)
	}
	f := s.frameLocked()
	s.textRuns = f.Text
	if !s.frameOnly && s.lastPixels == s.curRevision {
		return false, nil
	}
	img, err := s.render.Raster(f.Scene)
	if err != nil {
		return false, err
	}
	stage.EncodeBGRA(unsafe.Slice((*byte)(dst), size), img)
	s.lastPixels, s.frameOnly = s.curRevision, false
	return true, nil
}

func (s *Session) asset(path string) ([]byte, error) {
	if s.packs == nil {
		return nil, errNotOpen
	}
	// Most clients only use the texture baking path. The legacy ReadAsset
	// fallback must return a format the host can decode, not a raw YB stream.
	if s.isImage(path) || s.generated[path] != nil {
		img, err := s.render.Image(path)
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		err = png.Encode(&b, img)
		return b.Bytes(), err
	}
	return s.packs.Read(resource.Any, path)
}

func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.asset(path)
	if err != nil {
		return 0
	}
	return len(b)
}

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dst == nil || n <= 0 {
		return 0
	}
	b, err := s.asset(path)
	if err != nil || len(b) > n {
		return 0
	}
	return copy(unsafe.Slice((*byte)(dst), len(b)), b)
}

func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.State{}
	}
	ms := max(0, s.waitUntil-s.clock.now) / time.Millisecond
	return core.State{
		Bgm: s.bgm, PC: uint32(max(0, s.vm.Offset())), Scene: uint32(max(0, s.vm.CurrentMark())),
		Animating:    s.visual.Transition.Duration != 0 || s.visual.Shake.Duration != 0 || len(s.visual.Animation.Order) > 0 || s.mapClockActive() || s.clip.stream != nil || s.visual.FlashUntil != 0 || s.visual.ProgramEffect.Length != 0,
		AwaitingName: s.ui.kind == panelNames, EnginePrompt: s.ui.kind == panelNames,
		PromptMaxLength: s.promptLimit(), NamePrompt: s.promptFieldID(),
		WaitMs: uint32(ms), MessageWindowVisible: s.messageOpen && !s.hidden,
		EngineMessageWindow: true, ReplayActive: s.replay != nil,
		InstructionStart: uint32(max(0, s.vm.Offset())),
		HostRequest:      s.openRequest, HostRequestSerial: s.requestID,
		MessageUnread: s.unread, CeaseSkip: s.settings().CeaseSkip, SkipUnread: s.settings().SkipUnread,
		AutoWait: s.settings().AutoSpeed,
	}
}

func addText(f *stage.Frame, text string, x, baseline, size int, color uint32) {
	if text != "" {
		f.Text = append(f.Text, core.TextRun{Text: text, X: int32(x), Y: int32(baseline), Size: int32(size), Color: color})
	}
}

// Marble counts half-width CP932 bytes before wrapping each line. Use a fixed
// cell width so using a device font doesn't change the script's line breaks.
func cellWidth(r rune, size int) int {
	if r < 128 || r >= '\uff61' && r <= '\uff9f' || unicode.Is(unicode.Mn, r) {
		return (size + 1) / 2
	}
	return size
}

func widthOf(text string, size int) int {
	w := 0
	for _, r := range text {
		w += cellWidth(r, size)
	}
	return w
}

func fit(text string, size, width int) string {
	for at, r := range text {
		width -= cellWidth(r, size)
		if width < 0 {
			return text[:at]
		}
	}
	return text
}

func centered(f *stage.Frame, text string, box image.Rectangle, size int, color uint32) {
	text = fit(text, size, box.Dx()-4)
	addText(f, text, box.Min.X+(box.Dx()-widthOf(text, size))/2, box.Min.Y+(box.Dy()+size)/2-2, size, color)
}

func (s *Session) piece(f *stage.Frame, name string, source image.Rectangle, point image.Point) {
	if s.isImage(name) {
		if img, err := s.render.Image(name); err == nil {
			crop := source.Intersect(image.Rectangle{Max: img.Bounds().Size()})
			if !crop.Empty() {
				point = point.Add(crop.Min.Sub(source.Min))
				f.Add(stage.Piece(name, crop, point.X, point.Y))
			}
		}
	}
}

func (s *Session) paintMessage(f *stage.Frame) {
	if !s.messageOpen || s.hidden || s.selection.Title || s.ui.kind == panelGallery || s.ui.kind == panelBacklog || s.ui.kind == panelPanic {
		return
	}
	settings := s.settings()
	msg := s.message
	full := s.fullText()
	layout := s.edition.Text[0]
	windowOffset := s.messageWindowOffset()
	fill := settings.TextBackground
	if full {
		layout = s.edition.Text[1]
		windowOffset = image.Point{}
		fill = (fill & 0xffffff) | uint32(s.edition.FullAlpha)<<24
	}
	layout.Window = layout.Window.Add(windowOffset)
	layout.Origin = layout.Origin.Add(windowOffset)
	box, size := layout.Window, settings.FontSize
	textX, baseline, pitch := layout.Origin.X, layout.Origin.Y+size, layout.Pitch.Y
	if full || !s.paintWindowArt(f, box, fill) {
		f.Add(stage.Rect(box, fill))
	}
	if msg.Speaker != "" {
		plate := s.edition.NamePlate.Add(windowOffset)
		if s.edition.NameRelative {
			plate = plate.Add(s.edition.Text[0].Window.Min)
		}
		if !full && !plate.Empty() {
			const key = "#marble-name-plate"
			if s.generated[key] == nil && s.isImage("SYS_NP") {
				if sheet, err := s.render.Image("SYS_NP"); err == nil {
					b := sheet.Bounds().Size()
					if img, err := verticalCoverage(sheet, image.Rect(0, 0, b.X, b.Y/2)); err == nil {
						s.generated[key] = img
					}
				}
			}
			if s.generated[key] != nil {
				layer := stage.Sprite(key, plate.Min.X, plate.Min.Y)
				layer.W, layer.H = plate.Dx(), plate.Dy()
				f.Add(layer)
			}
			addText(f, fit(msg.Speaker, size, plate.Dx()), plate.Min.X, plate.Min.Y+size, size, 0xff65df93)
			baseline = max(baseline, plate.Min.Y+size+pitch)
		} else {
			addText(f, msg.Speaker, textX, baseline, size, 0xff65df93)
			baseline += pitch
		}
	}
	// Keep the cell grid from _CONFIG even when the platform substitutes a
	// font. Font metrics affect the glyph, not the script's line breaks.
	left := s.reveal
	x, y := textX, baseline
	limit := min(layout.Pitch.X*layout.Cells.X, box.Max.X-textX)
	lines := 1
	ruby := ""
	for text := msg.Text; text != "" && left > 0; {
		if strings.HasPrefix(text, "[wait ") || strings.HasPrefix(text, "[gra ") {
			if end := strings.IndexByte(text, ']'); end >= 5 {
				text = text[end+1:]
				continue
			}
		}
		if text[0] == '<' {
			if end := strings.IndexByte(text, '>'); end > 1 {
				ruby, text = text[1:end], text[end+1:]
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(text)
		text = text[n:]
		cw := layout.Pitch.X
		if cellWidth(r, 2) > 1 {
			cw *= 2
		}
		if r == '\n' || x-textX+cw > limit && !strings.ContainsRune("、。！？）」』…", r) {
			x, y = textX, y+pitch
			lines++
			if r == '\n' {
				continue
			}
		}
		if y > box.Max.Y-3 || lines > layout.Cells.Y {
			break
		}
		if ruby != "" {
			font := max(8, size/2)
			addText(f, ruby, x+(cw-widthOf(ruby, font))/2, y-size, font, paper)
			ruby = ""
		}
		if !unicode.IsSpace(r) {
			f.Text = append(f.Text, core.TextRun{Text: string(r), X: int32(x), Y: int32(y), Size: int32(size),
				Color: paper, Bold: settings.FontBold, ShadowX: 1, ShadowY: 1, ShadowColor: 0xff101010})
		}
		x += cw
		left--
	}
	if s.step == core.StepAwaitInput && s.reveal >= s.glyphs && !s.lastSkip && !s.edition.Wait.Empty() {
		if key := s.waitTexture(); key != "" {
			w, h := s.edition.Wait.Dx(), s.edition.Wait.Dy()
			x := max(0, s.cursorFrame) * w
			at := s.edition.Wait.Min.Add(windowOffset)
			if s.edition.WaitRelative {
				at = at.Add(s.edition.Text[0].Window.Min)
			}
			s.pieceGenerated(f, key, image.Rect(x, 0, x+w, h), at)
		}
	}
	pt := image.Pt(s.x, s.y)
	s.paintQuickButtons(f, pt)
	if !full {
		s.paintGauge(f)
	}
	if s.lastAuto {
		s.paintAutoSpeed(f)
	}
}

func (s *Session) paintWindowArt(f *stage.Frame, box image.Rectangle, tint uint32) bool {
	asset := "SYS_TW"
	if !s.isImage(asset) {
		return false
	}
	img, err := s.render.Image(asset)
	if err != nil {
		return false
	}
	size := img.Bounds().Size()
	if size.X < 256 || size.Y < 100 || size.Y%2 != 0 {
		return false
	}
	// SYS_TW1 is the color treatment of the plate. SYS_TW carries the two
	// coverage halves. Opacity remains a draw command, so it does not re-upload
	// the texture as the user adjusts the background control.
	key := "#marble-window-plane"
	if s.generated[key] == nil {
		h := size.Y / 2
		origin := img.Bounds().Min
		colors := image.NewNRGBA(image.Rect(0, 0, size.X, h))
		cover := image.NewNRGBA(colors.Bounds())
		draw.Draw(cover, cover.Bounds(), img, origin.Add(image.Pt(0, h)), draw.Src)
		if front, err := s.render.Image("SYS_TW1"); err == nil && front.Bounds().Size() == colors.Bounds().Size() {
			draw.Draw(colors, colors.Bounds(), front, front.Bounds().Min, draw.Src)
		} else {
			draw.Draw(colors, colors.Bounds(), img, origin, draw.Src)
		}
		plane, err := stage.ActorCoverage(colors, cover)
		if err != nil {
			return false
		}
		s.generated[key] = plane
	}
	f.Add(stage.Rect(box, tint))
	layer := stage.Sprite(key, box.Min.X, box.Min.Y)
	layer.W, layer.H, layer.Opacity = box.Dx(), box.Dy(), uint8(tint>>24)
	f.Add(layer)
	return true
}

func (s *Session) pieceGenerated(f *stage.Frame, key string, source image.Rectangle, at image.Point) {
	if s.generated[key] != nil {
		f.Add(stage.Piece(key, source, at.X, at.Y))
	}
}

func (s *Session) waitCursorInterval() time.Duration {
	return time.Duration(max(1, s.edition.WaitTicks)) * 30 * time.Millisecond
}

func (s *Session) waitTexture() string {
	const key = "#wait-cursor"
	if s.generated[key] != nil {
		return key
	}
	if s.edition.WaitFrames < 1 || !s.isImage("SYS_CLICKW") {
		return ""
	}
	img, err := s.render.Image("SYS_CLICKW")
	if err != nil {
		return ""
	}
	w, h := s.edition.Wait.Dx()*s.edition.WaitFrames, s.edition.Wait.Dy()
	if img.Bounds().Dx() < w || img.Bounds().Dy() < h*2 {
		return ""
	}
	// The next-click sheet has a row of frames and a second row of matching
	// coverage masks. Upload the combined sheet once, then only change its crop.
	base := image.Rect(0, 0, w, h)
	color, mask := image.NewNRGBA(base), image.NewNRGBA(base)
	origin := img.Bounds().Min
	draw.Draw(color, base, img, origin, draw.Src)
	draw.Draw(mask, base, img, origin.Add(image.Pt(0, h)), draw.Src)
	merged, err := stage.ActorCoverage(color, mask)
	if err != nil {
		return ""
	}
	s.generated[key] = merged
	return key
}

func (s *Session) paintSelection(f *stage.Frame) {
	if s.ui.kind != panelNone || len(s.selection.Rows) == 0 {
		return
	}
	pt := image.Pt(s.x, s.y)
	for i, row := range s.selection.Rows {
		j := i
		if s.selection.Mode == "clickmap" {
			j = row.Index
		}
		if j < 0 || j >= len(s.selection.Hot) {
			continue
		}
		hot := s.selection.Hot[j]
		hover := s.keyboardItem == i || pt.In(hot)
		if s.selection.Mode == "clickmap" {
			if hover && s.visual.Parts != "" {
				hots := s.maps[s.selection.Map]
				if j < len(hots) {
					area := hots[j]
					asset := s.visual.Parts
					// Some games append # highlight art to the base rather than
					// the hover sheet. Use the sheet containing the full crop.
					if area.Extended && !s.imageContains(asset, area.Source) && s.imageContains(s.visual.Base, area.Source) {
						asset = s.visual.Base
					}
					if area.Sprite {
						s.paintMapSprite(f, asset, area)
					} else {
						s.piece(f, asset, area.Source, area.Destination)
					}
				}
			}
			continue
		}
		face, text := uint32(0x84000000), uint32(paper)
		if hover {
			face, text = 0x904b1912, 0xfff9da69
		}
		if s.isImage("SYS_SW") {
			n, w := s.choiceSurface(hover)
			if n != "" {
				x := hot.Min.X + (hot.Dx()-w)/2
				f.Add(stage.Sprite(n, x, hot.Min.Y))
			} else {
				f.Add(stage.Rect(hot, face))
			}
		} else {
			f.Add(stage.Rect(hot, face))
		}
		if dy := s.edition.ChoiceTextY; dy != 0 {
			hot = hot.Add(image.Pt(0, dy))
		}
		centered(f, choiceText(row), hot, s.settings().FontSize, text)
	}
	if s.selection.Mode == "clickmap" && !s.fullText() && !s.messageOpen {
		s.paintGauge(f)
	}
}

func (s *Session) paintMapSprite(f *stage.Frame, asset string, area hotspot) {
	key := fmt.Sprintf("#marble-map-sprite:%s:%v", asset, area.Source)
	if s.generated[key] == nil {
		sheet, err := s.render.Image(asset)
		if err != nil {
			return
		}
		box := area.Source
		// EXECUTIVE includes the last coordinate in its hit rectangles, but
		// the sprite copy uses the difference of its two Y coordinates.
		// The following 150 rows are coverage for the 150 visible rows.
		box.Max.Y--
		if img, err := verticalCoverage(sheet, box); err == nil {
			s.generated[key] = img
		} else {
			s.piece(f, asset, area.Source, area.Destination)
			return
		}
	}
	f.Add(stage.Sprite(key, area.Destination.X, area.Destination.Y))
}

func (s *Session) choiceSurface(hover bool) (string, int) {
	asset, key := "SYS_SW", "#choice-surface"
	if s.fullText() && s.isImage("SYS_SWW") {
		asset, key = "SYS_SWW", "#choice-full-surface"
	}
	if hover && s.isImage(asset+"2") {
		asset += "2"
		key += "-hover"
	}
	if cached := s.generated[key]; cached != nil {
		return key, cached.Bounds().Dx()
	}
	sheet, err := s.render.Image(asset)
	if err != nil {
		return "", 0
	}
	b := sheet.Bounds()
	var texture image.Image
	if s.edition.NativeConfig != nil && b.Dy() >= 60 && b.Dy()%2 == 0 || b.Dy() >= 64 && b.Dy() <= 100 {
		// The later choice sheets put color above coverage. Earlier editions
		// also ship a horizontal pair in a single 40-pixel row.
		texture, err = verticalCoverage(sheet, image.Rect(0, 0, b.Dx(), b.Dy()/2))
	} else if b.Dy() <= 48 {
		texture, err = sheetCoverage(sheet, b.Dx()/2, b.Dy(), 0)
	} else if asset == "SYS_SW" && s.isImage("SYS_SW2") {
		// The narrow gallery/menu sheet is not the ordinary choice plate.
		return s.choiceSurface(true)
	}
	if err != nil || texture == nil {
		return "", 0
	}
	s.generated[key] = texture
	return key, texture.Bounds().Dx()
}

func sheetCoverage(sheet image.Image, w, h, y int) (image.Image, error) {
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	mask := image.NewNRGBA(src.Bounds())
	draw.Draw(src, src.Bounds(), sheet, image.Pt(0, y), draw.Src)
	draw.Draw(mask, mask.Bounds(), sheet, image.Pt(w, y), draw.Src)
	return stage.ActorCoverage(src, mask)
}

func (s *Session) gaugeValue() int {
	typeID := s.reg("V800")
	if typeID < 1 || typeID > 5 {
		return 0
	}
	return min(10, max(0, s.reg(fmt.Sprintf("V%03d", 800+typeID))))
}

func (s *Session) paintGauge(f *stage.Frame) {
	typeID := s.reg("V800")
	if !s.isImage("SYS_METER") || typeID < 1 || typeID > 5 || s.reg("S028") == 0 {
		return
	}
	level := s.gaugeValue()
	s.gaugeLast = level
	if s.gaugeAt != 0 && s.clock.now-s.gaugeAt < time.Second && (s.clock.now-s.gaugeAt)/(100*time.Millisecond)%2 == 0 {
		level = s.gaugePrevious
	}
	// Each of the eleven 120×95 cells has its coverage in the right half
	// of the sheet; unlike a horizontal meter it sits at the upper right.
	key := fmt.Sprintf("#meter-%d", level)
	if s.generated[key] == nil {
		if sheet, err := s.render.Image("SYS_METER"); err == nil {
			img, err := sheetCoverage(sheet, 120, 95, level*95)
			if err == nil {
				s.generated[key] = img
			}
		}
	}
	if s.generated[key] != nil {
		f.Add(stage.Sprite(key, 670, 10))
	}
}

func bezel(f *stage.Frame, r image.Rectangle, fill uint32, sunk bool) {
	f.Add(stage.Rect(r, fill))
	lo, hi := uint32(light), uint32(shadow)
	if sunk {
		lo, hi = hi, lo
	}
	f.Add(stage.Rect(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1), lo))
	f.Add(stage.Rect(image.Rect(r.Min.X, r.Min.Y, r.Min.X+1, r.Max.Y), lo))
	f.Add(stage.Rect(image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y), hi))
	f.Add(stage.Rect(image.Rect(r.Max.X-1, r.Min.Y, r.Max.X, r.Max.Y), hi))
}

func panelButton(f *stage.Frame, box image.Rectangle, text string, on bool) {
	bezel(f, box, face, on)
	centered(f, text, box, 16, ink)
}

func (s *Session) paintPanel(f *stage.Frame, ui panelState) {
	if ui.kind == panelNone {
		return
	}
	pt := image.Pt(s.x, s.y)
	switch ui.kind {
	case panelMenu:
		box := s.menuBounds()
		bezel(f, box, face, false)
		y := box.Min.Y + 3
		for _, row := range s.menuItems() {
			h := rowHeight(row)
			x0, x1 := box.Min.X+3, box.Max.X-3
			if row.action == 0 {
				f.Add(stage.Rect(image.Rect(x0, y+3, x1, y+4), shadow))
			} else {
				c := uint32(ink)
				if !s.actionEnabled(row.action) {
					c = shadow
				} else if pt.In(image.Rect(x0, y, x1, y+h)) {
					f.Add(stage.Rect(image.Rect(x0, y, x1, y+h), selected))
					c = paper
				}
				addText(f, row.label, x0+19, y+18, 16, c)
			}
			y += h
		}
	case panelRecollection:
		s.paintRecollections(f, pt)
	case panelRoute:
		s.paintTree(f, pt)
	case panelWorldMap:
		s.paintWorldMap(f, pt)
	case panelTournamentTraining:
		s.paintTournamentTraining(f, pt)
	case panelNames:
		s.paintNames(f, pt)
	case panelSlots:
		s.paintSlots(f, ui)
	case panelConfig:
		s.paintConfig(f, ui)
	case panelBacklog:
		s.paintBacklog(f, ui)
	case panelGallery:
		s.paintGallery(f, ui)
	case panelGameStatus:
		s.paintGameStatus(f)
	case panelPanic:
		f.Scene.Background("")
		l := stage.Sprite("#panic", 0, 0)
		l.W, l.H = stage.Width, stage.Height
		f.Add(l)
		f.Text = nil
	case panelConfirm:
		if ui.confirmOf != nil {
			s.paintPanel(f, *ui.confirmOf)
		}
		box, yes, no, art := s.confirmLayout()
		if art {
			s.piece(f, "SYS_PANEL", image.Rect(0, 0, 400, 140), box.Min)
			for _, button := range []struct {
				area  image.Rectangle
				asset string
			}{{yes, "SYS_PANEL_Y"}, {no, "SYS_PANEL_N"}} {
				state := "1"
				if pt.In(button.area) && s.isImage(button.asset+"2") {
					state = "2"
				}
				s.piece(f, button.asset+state, image.Rect(0, 0, button.area.Dx(), button.area.Dy()), button.area.Min)
			}
			centered(f, ui.prompt, image.Rect(box.Min.X, box.Min.Y+15, box.Max.X, box.Min.Y+65), 17, paper)
		} else {
			bezel(f, box, face, false)
			f.Add(stage.Rect(image.Rect(box.Min.X+2, box.Min.Y+2, box.Max.X-2, box.Min.Y+25), selected))
			addText(f, "確認", box.Min.X+8, box.Min.Y+19, 15, paper)
			addText(f, ui.prompt, box.Min.X+22, box.Min.Y+58, 17, ink)
			panelButton(f, yes, "はい", pt.In(yes))
			panelButton(f, no, "いいえ", pt.In(no))
		}
	}
}

func (s *Session) paintSlots(f *stage.Frame, ui panelState) {
	box := image.Rect(12, 12, 788, 588)
	f.Text = nil
	bezel(f, box, face, false)
	title := "ロード"
	if ui.save {
		title = "セーブ"
	}
	f.Add(stage.Rect(image.Rect(15, 15, 785, 40), selected))
	addText(f, title, 25, 33, 17, paper)
	for i := 0; i < manualSlots/slotsPerPage; i++ {
		panelButton(f, slotTab(i), fmt.Sprintf("%02d–%02d", 1+i*20, 20+i*20), i == ui.page)
	}
	area := image.Rect(34, 109, 663, 425)
	bezel(f, area, light, true)
	for i := 0; i < slotsPerPage; i++ {
		id := uint32(1 + ui.page*slotsPerPage + i)
		r := slotRect(i)
		var title string
		c := uint32(ink)
		if row := s.panelSlot(id, false); row.ok {
			title = row.title
		} else {
			c = shadow
		}
		if int(id) == ui.index {
			f.Add(stage.Rect(r, selected))
			c = paper
		}
		addText(f, fit(slotLabel(int(id), title), 15, r.Dx()-12), r.Min.X+6, r.Min.Y+18, 15, c)
	}
	if ui.index > 0 {
		if row := s.panelSlot(uint32(ui.index), true); row.ok {
			addText(f, row.at.Format("2006/01/02 15:04:05"), 42, 460, 16, ink)
			addText(f, fit(strings.ReplaceAll(row.text, "\n", " "), 15, 580), 42, 486, 15, ink)
			key := fmt.Sprintf("#slot-%d-%d", ui.index, row.at.UnixNano())
			if s.generated[key] == nil && row.thumb != nil {
				s.generated[key] = row.thumb
			}
			if s.generated[key] != nil {
				l := stage.Sprite(key, 665, 427)
				l.W, l.H = 108, 81
				f.Add(l)
			}
		}
	}
	panelButton(f, slotDelete, "削除", false)
	panelButton(f, slotClose, "閉じる", false)
	panelButton(f, slotApply, title, false)
}

func (s *Session) paintConfig(f *stage.Frame, ui panelState) {
	f.Text = nil
	box := configBox.Add(configOrigin())
	bezel(f, box, face, false)
	bar := image.Rect(box.Min.X+2, box.Min.Y+2, box.Max.X-2, box.Min.Y+34)
	f.Add(stage.Rect(bar, selected))
	addText(f, "設定", bar.Min.X+9, bar.Min.Y+24, 19, paper)
	for _, c := range configLayout(ui.page, s.settings(), &s.choicePreset) {
		r := c.box
		switch c.kind {
		case settingGroup:
			fill := uint32(face)
			if c.id == "swatch" {
				fill = s.settings().TextBackground | 0xff000000
			}
			bezel(f, r, fill, false)
			addText(f, c.label, r.Min.X+9, r.Min.Y+16, 14, ink)
		case settingButton:
			panelButton(f, r, c.label, c.max != 0)
		case settingNote:
			addText(f, c.label, r.Min.X, r.Min.Y+16, 15, ink)
		case settingCheck, settingRadio:
			y := (r.Min.Y + r.Max.Y) / 2
			m := image.Rect(r.Min.X, y-7, r.Min.X+14, y+7)
			bezel(f, m, light, true)
			if c.kind == settingCheck && c.val != 0 || c.kind == settingRadio && c.max != 0 {
				f.Add(stage.Rect(m.Inset(4), selected))
			}
			addText(f, fit(c.label, 15, r.Dx()-20), r.Min.X+20, y+5, 15, ink)
		case settingSlider:
			y := (r.Min.Y + r.Max.Y) / 2
			f.Add(stage.Rect(image.Rect(r.Min.X, y-2, r.Max.X, y+2), shadow))
			x := r.Min.X + 7 + (r.Dx()-14)*c.val/c.max
			bezel(f, image.Rect(x-5, y-12, x+5, y+12), light, false)
		case settingVertical:
			x := (r.Min.X + r.Max.X) / 2
			f.Add(stage.Rect(image.Rect(x-2, r.Min.Y, x+2, r.Max.Y), shadow))
			y := r.Max.Y - 7 - (r.Dy()-14)*c.val/c.max
			bezel(f, image.Rect(x-12, y-5, x+12, y+5), light, false)
		}
	}
}

func (s *Session) paintBacklog(f *stage.Frame, ui panelState) {
	f.Text = nil
	f.Add(stage.Rect(image.Rect(0, 0, 800, 600), 0xce000000))
	s.piece(f, "SYS_BL_BAR", image.Rect(0, 0, 128, 572), image.Pt(672, 14))
	cursorY := 24 + 526*max(0, ui.index)/max(1, len(s.history)-1)
	s.piece(f, "SYS_BL_CUR", image.Rect(0, 0, 22, 21), image.Pt(716, cursorY))
	addText(f, "×", 759, 23, 19, paper)
	first := max(0, ui.index-backlogRows+1)
	for i := first; i <= ui.index && i < len(s.history); i++ {
		m := s.history[i]
		y := 27 + (i-first)*54
		title := m.Speaker
		if m.Voice != "" {
			s.piece(f, "SYS_BLVR", image.Rect(0, 0, 80, 36), image.Pt(14, y))
		}
		addText(f, title, 103, y+15, 17, 0xff93edb0)
		addText(f, fit(strings.ReplaceAll(displayText(m.Text), "\n", " "), 17, 559), 103, y+38, 17, paper)
	}
}
