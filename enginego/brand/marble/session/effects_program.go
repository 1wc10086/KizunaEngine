package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

type effectFrame struct {
	Color  uint32
	Delay  time.Duration
	Alpha  uint8
	Invert bool
}

type effectSequence struct {
	Frames []effectFrame
	At     time.Duration
	Length time.Duration
}

// EFFECT is an optional script table addressed by label. F switches the
// displayed surface for one interval. F followed by a color fills the stage,
// and a fourth hex digit blends that fill into the last committed scene.
// I alternates an inverted frame and the committed frame on consecutive ticks.
func (s *Session) runNamedEffect(name string) error {
	if _, exists := s.packs.Stat(resource.Script, "EFFECT"); !exists {
		return nil
	}
	data, err := s.scriptBytes("EFFECT")
	if err != nil {
		return err
	}
	if s.lastSkip && s.settings().SuppressEffects {
		return nil
	}
	var seq effectSequence
	active := false
	label := ":" + strings.TrimPrefix(strings.TrimSpace(name), ":")
	for _, rec := range script.Records(data) {
		line := strings.TrimSpace(rec.Text)
		if strings.HasPrefix(line, ":") {
			if active {
				break
			}
			active = strings.EqualFold(line, label)
			continue
		}
		if !active || line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		f := fields(strings.ToUpper(line))
		if f[0] == "END" || f[0] == "}" || strings.EqualFold(f[0], "*end") {
			break
		}
		if f[0] == "{" {
			continue
		}
		if f[0] == "I" {
			for i, arg := range f[1:] {
				delay, err := effectDelay(arg)
				if err != nil {
					return err
				}
				seq.add(effectFrame{Delay: delay, Invert: i%2 == 0})
			}
		} else {
			for i := 0; i+1 < len(f); i += 2 {
				if !strings.HasPrefix(f[i], "F") {
					continue
				}
				delay, err := effectDelay(f[i+1])
				if err != nil {
					return err
				}
				frame := effectFrame{Delay: delay}
				if len(f[i]) >= 4 && isSolidName("S"+f[i][1:]) {
					frame.Color, frame.Alpha = solidColor("S"+f[i][1:]), 255
					if len(f[i]) == 5 {
						n, err := strconv.ParseUint(f[i][4:], 16, 4)
						if err != nil {
							return err
						}
						frame.Alpha = uint8(n * 16)
					}
				}
				seq.add(frame)
			}
		}
		if len(seq.Frames) > 200 || seq.Length > 10*time.Minute {
			return fmt.Errorf("marble: EFFECT %q exceeds playback limit", name)
		}
	}
	if seq.Length > 0 {
		seq.At = s.clock.now
		s.visual.ProgramEffect = seq
		s.wait(seq.Length, true)
		s.dirty()
	}
	return nil
}

func effectDelay(value string) (time.Duration, error) {
	ms, err := integer(value)
	if err != nil || ms < 0 || ms > 600000 {
		return 0, fmt.Errorf("marble: invalid EFFECT delay %q", value)
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func (seq *effectSequence) add(frame effectFrame) {
	if frame.Delay > 0 {
		seq.Frames = append(seq.Frames, frame)
		seq.Length += frame.Delay
	}
}

func (s *Session) applyProgramEffect(scene stage.Scene) stage.Scene {
	seq := s.visual.ProgramEffect
	elapsed := max(0, s.clock.now-seq.At)
	if elapsed >= seq.Length {
		return scene
	}
	for _, frame := range seq.Frames {
		if elapsed >= frame.Delay {
			elapsed -= frame.Delay
			continue
		}
		if frame.Invert {
			return s.invertEffectFrame(scene)
		}
		if frame.Alpha > 0 {
			box := image.Rect(0, 0, stage.Width, stage.Height)
			scene.Add(stage.Rect(box, frame.Color&0xffffff|uint32(frame.Alpha)<<24))
		}
		break
	}
	return scene
}

func (s *Session) invertEffectFrame(scene stage.Scene) stage.Scene {
	e := &s.effectPixels
	if e.mosaic != "" {
		return textureScene(e.mosaic, scene.Clear)
	}
	img, err := s.render.Raster(scene)
	if err != nil {
		return scene
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255 - img.Pix[i]
		img.Pix[i+1] = 255 - img.Pix[i+1]
		img.Pix[i+2] = 255 - img.Pix[i+2]
	}
	e.mosaic = s.effectImage(img)
	return textureScene(e.mosaic, scene.Clear)
}
