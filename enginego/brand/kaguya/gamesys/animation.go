package gamesys

import (
	"os"
	"time"

	"kizuna/enginego/brand/kaguya/format"
)

type eventAnimation struct {
	clip *format.GameSysAnimation
	start, due time.Time
	index, speed int
	frames map[int]*format.Image
	bytes int
}

func (s *Session) setAnimation(name string) error {
	for _, key := range []string{"anm01", "anm02", "anm03"} {
		archive := s.archives[key]
		if archive == nil {
			continue
		}
		data, err := archive.Read(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		clip, err := format.ParseGameSysAnimation(data)
		if err != nil {
			return err
		}
		img, err := clip.Picture(0)
		if err != nil {
			return err
		}
		s.foreground = picture{name: name, image: img}
		s.visual.animation = eventAnimation{clip: clip, start: time.Now(), speed: 1,
			frames: map[int]*format.Image{0: img}, bytes: len(img.Pix)}
		return nil
	}
	return os.ErrNotExist
}

// Only cache decoded frames of the active clip. Advancing or seeking
// through a scene never causes skipped frames to be decompressed.
func (s *Session) sampleAnimation(now time.Time) {
	a := &s.visual.animation
	if a.clip == nil || s.skip || now.Before(a.due) {
		return
	}
	index, delay := a.clip.Cue(now.Sub(a.start)*time.Duration(a.speed))
	a.due = now.Add(delay/time.Duration(a.speed))
	if index != a.index {
		img := a.frames[index]
		if img == nil {
			var err error
			img, err = a.clip.Picture(index)
			if err != nil {
				s.visual.animation = eventAnimation{}
				return
			}
			if a.bytes+len(img.Pix) <= 48<<20 {
				a.frames[index] = img
				a.bytes += len(img.Pix)
			}
		}
		s.foreground.image, a.index, s.visual.pending = img, index, true
	}
	if delay == 0 {
		s.visual.animation = eventAnimation{}
	}
}
