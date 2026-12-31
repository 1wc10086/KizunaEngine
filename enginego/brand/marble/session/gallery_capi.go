package session

import (
	"image"

	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

var (
	_ core.GalleryComposer = (*Session)(nil)
	_ core.GalleryUnlocker = (*Session)(nil)
)

func (s *Session) cgGroupsLocked() []core.CgGroup {
	var out []core.CgGroup
	for _, key := range s.galleryKeys() {
		view := s.galleries[key]
		if view.Type != 0 {
			continue
		}
		for _, page := range view.Sets {
			for _, item := range page.Items {
				// Use the executable's own token list, not item.Images. The
				// native gallery stops a row at an empty comma field, while
				// Images keeps later non-empty fields; the ordinal-based
				// viewed bank and CAPI unlock state must agree on the same
				// tokens, so both consumers share cgTokenNames.
				tokens := cgTokenNames(item.Payload)
				if len(tokens) == 0 {
					continue
				}
				group := core.CgGroup{Name: tokens[0]}
				for _, image := range tokens {
					group.Variants = append(group.Variants, []string{image})
				}
				out = append(out, group)
			}
		}
	}
	return out
}

func (s *Session) CgGroups() []core.CgGroup {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cgGroupsLocked()
}

func (s *Session) CgUnlockedByName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unlocked(name)
}

func (s *Session) SceneUnlocked(which int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || which < 0 {
		return false
	}
	all := s.scenesLocked()
	return which < len(all) && all[which].Unlocked
}

func (s *Session) SelectFrame(name string) (core.Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.render == nil || !s.isImage(name) {
		return core.Frame{}, false
	}
	img, err := s.render.Image(name)
	if err != nil {
		return core.Frame{}, false
	}
	sz := img.Bounds().Size()
	pixels := make([]byte, sz.X*sz.Y*4)
	stage.EncodeBGRA(pixels, img)
	return core.Frame{Width: sz.X, Height: sz.Y, Pixels: pixels}, true
}

func (s *Session) ComposeImages(names []string) (core.Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.render == nil || len(names) == 0 || len(names) > 32 {
		return core.Frame{}, false
	}
	view := stage.Scene{Clear: 0xff000000}
	for _, name := range names {
		if !s.unlocked(name) || !s.isImage(name) {
			return core.Frame{}, false
		}
		view.Add(stage.Sprite(name, 0, 0))
	}
	img, err := s.render.Raster(view)
	if err != nil {
		return core.Frame{}, false
	}
	pixels := make([]byte, stage.Width*stage.Height*4)
	stage.EncodeBGRA(pixels, img)
	return core.Frame{Width: stage.Width, Height: stage.Height, Pixels: pixels}, true
}

func (s *Session) SetPreview(f core.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.render == nil {
		return
	}
	const key = "#marble-capi-preview"
	delete(s.generated, key)
	s.render.Forget(key)
	if f.Width > 0 && f.Height > 0 && f.Width <= stage.Width && f.Height <= stage.Height && len(f.Pixels) == f.Width*f.Height*4 {
		p := image.NewRGBA(image.Rect(0, 0, f.Width, f.Height))
		for i := 0; i < len(p.Pix); i += 4 {
			p.Pix[i], p.Pix[i+1], p.Pix[i+2], p.Pix[i+3] = f.Pixels[i+2], f.Pixels[i+1], f.Pixels[i], f.Pixels[i+3]
		}
		s.generated[key] = p
	}
	s.dirty()
}
