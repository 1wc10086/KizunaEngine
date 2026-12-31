package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"kizuna/enginego/brand/dxlib/persist"
	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

type galleryState struct {
	view, page int
	item       int
	variant    int
	music      string
}

func (s *Session) openGallery(view int) error {
	v, ok := s.views[view]
	if !ok || len(v.Pages) == 0 {
		return fmt.Errorf("gallery VIEW_%d has no pages", view)
	}
	// The native gallery is a modal screen that stops the scenario; it must
	// not open on top of another panel (the strip and menu stay behind it).
	if s.panel.kind != panelNone {
		s.closePanel()
	}
	s.setPanel(panelGallery)
	s.step = core.StepAwaitSelect
	s.panel.gallery = galleryState{view: view, item: -1, music: s.mix.playing[channelBGM]}
	if v.Music > 0 {
		return s.mix.play(resource.Music, fmt.Sprintf("M%02d", v.Music), channelBGM, true, s.clock.now)
	}
	return nil
}

func (s *Session) galleryPage() (stage.GalleryView, stage.GalleryPage) {
	g := s.panel.gallery
	v := s.views[g.view]
	if len(v.Pages) == 0 || g.page < 0 || g.page >= len(v.Pages) {
		return v, stage.GalleryPage{}
	}
	return v, v.Pages[g.page]
}

func (s *Session) cgUnlocked(name string) bool {
	id, ok := s.saves.cgIndex[strings.ToUpper(strings.TrimPrefix(name, "#"))]
	return ok && s.saves.global != nil && persist.HasBit(s.saves.global.CG[:], id)
}

func (s *Session) galleryVariants(item stage.GalleryItem) []string {
	var out []string
	for _, ref := range item.Images {
		if s.cgUnlocked(ref) {
			out = append(out, ref)
		}
	}
	return out
}

func (s *Session) galleryUnlocked(item stage.GalleryItem, v stage.GalleryView) bool {
	switch v.Kind {
	case stage.GalleryMusic:
		_, ok := s.pack.Stat(resource.Music, fmt.Sprintf("M%02d", item.Position))
		return ok
	case stage.GalleryImage:
		return len(s.galleryVariants(item)) != 0
	default:
		return s.sceneUnlocked(item.Flag)
	}
}

func (s *Session) galleryRect(v stage.GalleryView, item stage.GalleryItem) image.Rectangle {
	p := v.Points[item.Position]
	return image.Rectangle{Min: p, Max: p.Add(v.Thumb)}
}

func (s *Session) moveGallery(delta int) error {
	g := &s.panel.gallery
	v := s.views[g.view]
	if len(v.Pages) == 0 {
		return nil
	}
	if g.page >= len(v.Pages) || g.page < 0 {
		g.page = 0
	}
	page := v.Pages[g.page]
	if g.item >= 0 && g.item < len(page.Items) {
		a := s.galleryVariants(page.Items[g.item])
		if len(a) != 0 {
			g.variant = (g.variant + delta%len(a) + len(a)) % len(a)
		}
	} else {
		g.page = (g.page + delta%len(v.Pages) + len(v.Pages)) % len(v.Pages)
	}
	s.dirty()
	return nil
}

func (s *Session) clickGallery(at image.Point) error {
	v, page := s.galleryPage()
	g := &s.panel.gallery
	if g.item >= 0 {
		if g.item >= len(page.Items) {
			g.item, g.variant = -1, 0
			s.dirty()
			return nil
		}
		// A full-size view is a carousel of the unlocked variants: clicking
		// steps to the next one and closes the view on the last.
		a := s.galleryVariants(page.Items[g.item])
		if g.variant+1 >= len(a) {
			g.item, g.variant = -1, 0
			s.dirty()
			return nil
		}
		return s.moveGallery(1)
	}
	switch {
	case at.In(v.Exit):
		return s.closeGallery()
	case at.In(v.Next):
		return s.moveGallery(1)
	case at.In(v.Prev):
		return s.moveGallery(-1)
	}
	for i, item := range page.Items {
		if !at.In(s.galleryRect(v, item)) || !s.galleryUnlocked(item, v) {
			continue
		}
		switch v.Kind {
		case stage.GalleryImage:
			g.item, g.variant = i, 0
			s.dirty()
		case stage.GalleryScene:
			file, _, _ := strings.Cut(item.Scenario, ":")
			if _, ok := s.pack.Stat(resource.Scripts, file); ok {
				return s.beginReplay(item.Scenario)
			}
			// A scene row may name a stand-alone CG instead of a script; the
			// original shows it as a picture in place of the thumbnail.
			if _, ok := s.pack.Stat(resource.Graphics, item.Scenario); ok {
				g.item, g.variant = i, 0
				s.dirty()
			}
		case stage.GalleryMusic:
			s.dirty()
			return s.mix.play(resource.Music, fmt.Sprintf("M%02d", item.Position), channelBGM, true, s.clock.now)
		}
		break
	}
	return nil
}

func (s *Session) closeGallery() error {
	g := &s.panel.gallery
	if g.item >= 0 {
		g.item, g.variant = -1, 0
		s.dirty()
		return nil
	}
	// Leaving the gallery restores the BGM it interrupted (the gallery owns
	// its own MUSIC track). A recollection ran its own audio; endReplay
	// restores the scenario's BGM, so the gallery's track is only resumed
	// when the gallery was the top screen.
	music := g.music
	s.closePanel()
	if s.replay != nil {
		return nil
	}
	return s.mix.play(resource.Music, music, channelBGM, true, s.clock.now)
}

func (s *Session) paintGallery(f *layers.Frame) {
	v, page := s.galleryPage()
	g := s.panel.gallery
	f.Text = f.Text[:0]
	if g.item >= 0 && g.item < len(page.Items) {
		if v.Kind == stage.GalleryScene {
			// A scene row normally names a script (replay) and never reaches
			// this branch; a graphics name is shown full-screen.
			f.Scene.Background(page.Items[g.item].Scenario)
			return
		}
		refs := s.galleryVariants(page.Items[g.item])
		if g.variant < len(refs) {
			parts, _ := s.bgTable.Place(refs[g.variant], image.Point{})
			f.Scene.Layers = append(f.Scene.Layers[:0], parts...)
			return
		}
	}
	f.Scene.Background(page.Art)
	// The hover sheet is the same art with the navigation buttons lit; the
	// native blits only the hovered button's rectangle out of it.
	for _, r := range []image.Rectangle{v.Next, v.Prev, v.Exit} {
		if s.cursor.In(r) {
			f.Add(layers.Piece(page.HoverArt, r, r.Min.X, r.Min.Y))
		}
	}
	for _, item := range page.Items {
		r := s.galleryRect(v, item)
		unlocked := s.galleryUnlocked(item, v)
		if !unlocked {
			// PLATE2 is the "no data" tile drawn over every not-yet-unlocked
			// cell; PLATE is the first variant used by the image pages.
			plate := v.SecondPlate
			if plate == "" {
				plate = v.Plate
			}
			if plate != "" {
				l := layers.Sprite(plate, r.Min.X, r.Min.Y)
				l.W, l.H = r.Dx(), r.Dy()
				f.Add(l)
			}
			continue
		}
		if v.Kind == stage.GalleryImage {
			names := s.galleryVariants(item)
			if len(names) == 0 {
				continue
			}
			parts, _ := s.bgTable.Place(names[0], image.Point{})
			for _, l := range parts {
				size, ok := s.assetDimensions(l.Asset)
				if !ok {
					continue
				}
				l.X = r.Min.X + l.X*r.Dx()/s.cfg.Size.X
				l.Y = r.Min.Y + l.Y*r.Dy()/s.cfg.Size.Y
				l.W = max(1, size.X*r.Dx()/s.cfg.Size.X)
				l.H = max(1, size.Y*r.Dy()/s.cfg.Size.Y)
				l.Clip = r
				f.Add(l)
			}
		}
		if s.cursor.In(r) || v.Kind == stage.GalleryMusic && s.mix.playing[channelBGM] == fmt.Sprintf("M%02d", item.Position) {
			if v.Kind != stage.GalleryImage {
				f.Add(layers.Piece(page.HoverArt, r, r.Min.X, r.Min.Y))
			}
			stage.AddText(f, item.Caption, v.Caption.Min, s.cfg.FontSize, 0xffffffff)
		}
	}
	if v.PercentAsset != "" && len(s.saves.cgIndex) > 0 {
		unlocked := 0
		for name := range s.saves.cgIndex {
			if s.cgUnlocked(name) {
				unlocked++
			}
		}
		progress := strconv.Itoa(unlocked*100/len(s.saves.cgIndex)) + "%"
		stage.AddText(f, progress, v.PercentAt, s.cfg.FontSize, 0xffffffff)
	}
}

func (s *Session) sceneCatalog() []core.Scene {
	var out []core.Scene
	for index := 0; index <= len(s.views); index++ {
		v, ok := s.views[index]
		if !ok || v.Kind != stage.GalleryScene {
			continue
		}
		for _, page := range v.Pages {
			for _, row := range page.Items {
				file, _, _ := strings.Cut(row.Scenario, ":")
				if _, ok := s.pack.Stat(resource.Scripts, file); ok {
					out = append(out, core.Scene{ID: uint32(row.Flag), Name: row.Scenario, Title: row.Caption, Group: uint32(index), Index: uint32(row.Position)})
				}
			}
		}
	}
	return out
}

func (s *Session) Scenes() []core.Scene {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]core.Scene(nil), s.scenes...)
	for i := range out {
		out[i].Unlocked = s.sceneUnlocked(int(out[i].ID))
	}
	return out
}

func (s *Session) beginReplay(name string) error {
	if s.replay != nil {
		return fmt.Errorf("a recollection is already running")
	}
	back := s.snapshot()
	if err := s.vm.Start(name); err != nil {
		return err
	}
	// Keep the panel state (the gallery) so the recollection returns to it,
	// then drop the visible panel: the replay runs as a plain scene, and its
	// final RETURN re-enters the gallery.
	s.replay = &back
	s.replayPanel = s.panel
	s.panel = panelState{}
	s.step = core.StepContinue
	s.choice = choiceState{}
	s.speaker, s.lineVoice = "", ""
	s.message = message{}
	s.showWindow, s.hidden = false, false
	s.replayHistory, s.replayHistoryAt = s.history, s.historyAt
	s.history, s.historyAt = nil, -1
	s.mix.stop(channelVoice)
	s.mix.stop(channelLoopSE)
	s.step = core.StepContinue
	return nil
}

func (s *Session) endReplay() error {
	if s.replay == nil {
		return nil
	}
	back := s.replay
	s.replay = nil
	// restore() puts the scenario back at the recollection's entry point
	// (the line before the gallery was opened), so the panel is re-attached
	// afterwards and the gallery takes over again.
	if err := s.restore(*back); err != nil {
		return err
	}
	s.panel, s.step = s.replayPanel, core.StepAwaitSelect
	s.panel.start = s.clock.now
	s.history, s.historyAt = s.replayHistory, s.replayHistoryAt
	s.replayHistory = nil
	s.replayPanel = panelState{}
	s.dirty()
	return nil
}
