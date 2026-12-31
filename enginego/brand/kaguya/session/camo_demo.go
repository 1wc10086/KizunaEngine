package session

import (
	"image"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/brand/kaguya/vm"
)

type camoDemo struct {
	commands        []format.DemoCommand
	next            int
	current, image  string
	previous        string
	offset, previousAt, pending image.Point
	scrollFrom, scrollTo image.Point
	scrolling bool
	start, end      time.Time
}

// Program 0 invokes the "エンディング" Demo3.0 table on this title's nine
// ending paths. The table registers BGM18, original stills and tick delays.
func (s *Session) startCamoEnding() vm.Suspend {
	if s.replaying || s.vrmSkip {
		return vm.Continue
	}
	for _, demo := range s.params.Demos {
		if demo.Name != "エンディング" {
			continue
		}
		s.awaitingText = false
		s.camoDemo = camoDemo{commands: demo.Commands}
		return s.advanceCamoDemo(time.Now())
	}
	return vm.Continue
}

func (s *Session) advanceCamoDemo(now time.Time) vm.Suspend {
	d := &s.camoDemo
	for d.next < len(d.commands) {
		command := d.commands[d.next]
		d.next++
		switch command.Code {
		case 0:
			*d = camoDemo{}
			s.stopMusic()
			return vm.Continue
		case 2:
			s.waitUntil = now.Add(tickTime(int64(max(0, command.Ints[0]))))
			return vm.Yield
		case 3:
			key := audioResourceKey(command.Strs[0])
			for _, track := range s.musicTracks {
				if audioResourceKey(s.audio.files[track.fileID]) == key {
					s.playVRMMusic(track.fileID)
					break
				}
			}
		case 4:
			d.image = command.Strs[0]
			d.pending = image.Point{}
			if !strings.Contains(d.image, ":") {
				d.image = "bgd:" + strings.TrimSuffix(d.image, ".bgd") + ".bmp"
			}
		case 9:
			d.pending = image.Pt(int(command.Ints[0]), int(command.Ints[1]))
		case 7:
			d.current, d.offset = d.image, d.pending
			d.previous, d.scrolling = "", false
			d.start, d.end = now, now
			s.invalidate()
		case 8:
			// Keep the decoded surface in the resource cache. Only its
			// placement changes during the scroll, including negative Y.
			v := command.Ints
			d.scrollFrom = image.Pt(int(v[1]), int(v[2]))
			d.scrollTo = image.Pt(int(v[3]), int(v[4]))
			d.offset, d.scrolling = d.scrollTo, true
			d.start, d.end = now, now.Add(tickTime(int64(max(1, v[0]))))
			s.waitUntil = d.end
			s.invalidate()
			return vm.Yield
		case 5:
			d.previousAt, d.offset, d.scrolling = d.offset, d.pending, false
			d.previous, d.current = d.current, d.image
			d.start, d.end = now, now.Add(tickTime(int64(max(1, command.Ints[0]))))
			s.waitUntil = d.end
			s.invalidate()
			return vm.Yield
		}
	}
	*d = camoDemo{}
	s.stopMusic()
	return vm.Continue
}

func (s *Session) drawCamoDemo(now time.Time) {
	d := s.camoDemo
	s.frame.Clear(0xff000000)
	alpha, at := 256, d.offset
	if d.scrolling && now.Before(d.end) && d.start.Before(d.end) {
		at = d.position(now)
		s.scheduleAnimation(now.Add(time.Second/60))
	} else if now.Before(d.end) && d.start.Before(d.end) {
		alpha = int(max(0, now.Sub(d.start))*256 / d.end.Sub(d.start))
		if previous := s.res.load(d.previous); previous != nil && previous.image != nil {
			img := previous.image
			s.frame.Blit(&gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}, d.previousAt.X, d.previousAt.Y)
		}
		s.scheduleAnimation(now.Add(time.Second / 60))
	}
	if current := s.res.load(d.current); current != nil && current.image != nil {
		img := current.image
		s.frame.Blend(&gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}, at.X, at.Y, alpha)
	}
}

func (d camoDemo) position(now time.Time) image.Point {
	if !now.Before(d.end) || !d.start.Before(d.end) {
		return d.offset
	}
	t := float64(max(0, now.Sub(d.start))) / float64(d.end.Sub(d.start))
	dist := d.scrollTo.Sub(d.scrollFrom)
	return d.scrollFrom.Add(image.Pt(int(t*float64(dist.X)), int(t*float64(dist.Y))))
}
