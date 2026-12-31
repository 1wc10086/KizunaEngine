package session

import (
	"crypto/sha256"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

const (
	channelAnimation = uint32(256)
	clipStillPrefix = "#marble-anim-last:"
)

type clipPlayback struct {
	stream    *resource.AnimationStream
	name      string
	canvas    *image.RGBA
	asset     string
	started   time.Duration
	index     int
	at        image.Point
	sound     bool
	canCancel bool
}

func (s *Session) startClip(args string) error {
	f := fields(args)
	if len(f) != 4 || f[0] == "" {
		return fmt.Errorf("marble: invalid ANIM arguments %q", args)
	}
	var v [3]int
	for i := range v {
		n, err := integer(f[i+1])
		if err != nil || n < -4096 || n > 4096 {
			return fmt.Errorf("marble: invalid ANIM argument %q", f[i+1])
		}
		v[i] = n
	}
	r, err := s.packs.Section(resource.Animation, f[0])
	if err != nil {
		return err
	}
	a, err := resource.OpenAnimation(r)
	if err != nil {
		return err
	}
	clip := clipPlayback{stream: a, name: f[0], canvas: image.NewRGBA(image.Rect(0, 0, a.Width, a.Height)), at: image.Pt(v[0], v[1]),
		index: -1, started: s.clock.now, canCancel: v[2] != 0}
	if s.settings().SoundEnabled[audioEffect] {
		path, err := s.clipSound(a)
		if err != nil {
			return err
		}
		if path != "" {
			s.emit(core.AudioEvent{Kind: audioEffect, Path: path, Volume: s.gain(audioEffect)}, channelAnimation)
			clip.sound = true
		}
	}
	s.clip = clip
	// This is an in-scene animation, not a platform video layer. ANIM patches
	// its rect on the same stage and leaves the final image in the framebuffer.
	// A single clock determines both the VM yield and which patch to draw.
	s.wait(time.Duration(a.FrameCount())*a.Interval, clip.canCancel)
	if _, err = s.renderClip(0); err != nil {
		s.clearClip()
		return err
	}
	return nil
}

func (s *Session) clipSound(a *resource.AnimationStream) (string, error) {
	raw, err := a.Soundtrack()
	if len(raw) == 0 || err != nil {
		return "", err
	}
	// Use content, not a script token, as a cache key so an updated patch
	// cannot pick up the old soundtrack and a name cannot escape the cache.
	key := sha256.Sum256(raw)
	path := filepath.Join(s.cache, fmt.Sprintf("anim-%x.wav", key[:12]))
	if !core.FileExists(path) {
		wav, err := resource.DecodeWADY(raw)
		if err != nil {
			return "", err
		}
		if err := core.AtomicWrite(path, wav); err != nil {
			return "", err
		}
	}
	return path, nil
}

func (s *Session) renderClip(tick int) (bool, error) {
	c := &s.clip
	changed, err := c.stream.RenderTick(c.canvas, c.index, tick)
	if err != nil {
		return false, err
	}
	c.index = tick
	if changed || c.asset == "" {
		if c.asset != "" {
			delete(s.generated, c.asset)
			s.render.Forget(c.asset)
		}
		// Keep the texture backing a published list immutable. DrawList/Bake
		// may occur between ticks; reusing the previous key would stale-cache it.
		img := image.NewRGBA(c.canvas.Bounds())
		draw.Draw(img, img.Bounds(), c.canvas, image.Point{}, draw.Src)
		c.asset = s.effectImage(img)
		s.dirty()
	}
	return changed, nil
}

func (s *Session) advanceClip() bool {
	c := &s.clip
	if c.stream == nil {
		return false
	}
	frame := int(max(0, s.clock.now-c.started) / c.stream.Interval)
	if frame >= c.stream.FrameCount() {
		if err := s.finishClip(true); err != nil {
			_, _ = s.fail(err)
		}
		return true
	}
	changed, err := s.renderClip(frame)
	if err != nil {
		s.clearClip()
		_, _ = s.fail(err)
	}
	return changed || err != nil
}

func (s *Session) finishClip(showLast bool) error {
	c := &s.clip
	if c.stream == nil {
		return nil
	}
	if showLast {
		if _, err := s.renderClip(c.stream.FrameCount() - 1); err != nil {
			s.clearClip()
			return err
		}
		if s.visual.LastClip != "" {
			delete(s.generated, clipStillPrefix+s.visual.LastClip)
			s.render.Forget(clipStillPrefix + s.visual.LastClip)
		}
		// Use the archive name for the terminal image. Snapshots may refer to
		// it after an app restart, when the transient texture IDs are gone.
		s.visual.LastClip, s.visual.LastClipAt = c.name, c.at
		s.generated[clipStillPrefix+c.name] = c.canvas
	}
	s.clearClip()
	return nil
}

func (s *Session) clearClip() {
	if s.clip.sound {
		s.emit(core.AudioEvent{Kind: audioStopEffect}, channelAnimation)
	}
	if s.clip.asset != "" {
		delete(s.generated, s.clip.asset)
		s.render.Forget(s.clip.asset)
	}
	s.clip = clipPlayback{}
}

func (s *Session) clearClipStill() {
	if s.visual.LastClip != "" {
		key := clipStillPrefix + s.visual.LastClip
		delete(s.generated, key)
		s.render.Forget(key)
		s.visual.LastClip = ""
	}
}

func (s *Session) clipStill(name string) (image.Image, error) {
	r, err := s.packs.Section(resource.Animation, name)
	if err != nil {
		return nil, err
	}
	a, err := resource.OpenAnimation(r)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, a.Width, a.Height))
	if _, err := a.RenderTick(img, -1, a.FrameCount()-1); err != nil {
		return nil, err
	}
	return img, nil
}

func (s *Session) appendClip(scene *stage.Scene) {
	if s.visual.LastClip != "" {
		pt := s.visual.LastClipAt
		scene.Add(stage.Sprite(clipStillPrefix+s.visual.LastClip, pt.X, pt.Y))
	}
	if s.clip.asset != "" {
		scene.Add(stage.Sprite(s.clip.asset, s.clip.at.X, s.clip.at.Y))
	}
}

// Movie uses the existing device presentation only for external video files.
// Marble's proprietary *anim is scheduled and decoded by the Go stage above.
func (s *Session) startMovie(value string) error {
	name := strings.TrimSpace(fields(value)[0])
	if name == "" || strings.ContainsAny(name, "/\\:\x00") || strings.Contains(name, "..") {
		return fmt.Errorf("marble: invalid movie name %q", name)
	}
	for _, folder := range []string{s.root, filepath.Join(s.root, "movie"), filepath.Join(s.root, "Movie")} {
		all, err := os.ReadDir(folder)
		if err != nil {
			continue
		}
		for _, entry := range all {
			if !entry.Type().IsRegular() {
				continue
			}
			ext := filepath.Ext(entry.Name())
			switch strings.ToLower(ext) {
			case ".mpg", ".mpeg", ".mp4", ".avi", ".wmv", ".ogm":
			default:
				continue
			}
			if strings.EqualFold(name, entry.Name()) || strings.EqualFold(name, strings.TrimSuffix(entry.Name(), ext)) {
				s.moviePath = filepath.Join(folder, entry.Name())
				s.movieSerial++
				s.step = core.StepAwaitMovie
				return nil
			}
		}
	}
	return fmt.Errorf("marble: missing movie %q", name)
}

func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.moviePath
}

func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.movieSerial
}

func (s *Session) MovieAudioGain() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gain(audioEffect)
}

func (s *Session) FinishMovie() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.step != core.StepAwaitMovie || s.moviePath == "" {
		return s.step, nil
	}
	s.clock.sample(timeNow(), 0)
	s.moviePath = ""
	s.step = core.StepContinue
	s.dirty()
	return s.pump(defaultBudget)
}
