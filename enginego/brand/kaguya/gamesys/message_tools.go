package gamesys

import (
	"fmt"
	"image"
	"os"

	"kizuna/enginego/core"
)

type messageTools struct {
	readMark, namePlate, opacityBar, opacityKnob tile
	comments []tile
	opacityOpen, opacityDrag bool
	dragged, auto, repeating bool
	quickAvailable bool
	voiceSerial uint32
	voiceFile string
	history []historyLine
}

func (s *Session) loadMessageArt() error {
	// Several releases ship an unused name atlas. Only these AdvViews
	// actually create the separate name frame actor.
	switch s.progress.product {
	case "KA-0073", "KA-0081", "KA-0085", "old-kiriya", "old-train", "old-ward", "old-mini":
		art, err := s.atlas("adv/avg_namebg.ap3")
		if err != nil {
			return err
		}
		s.namePlate = art[0]
	}
	for _, item := range []struct {
		name string
		target *tile
	}{
		{"avg_read", &s.readMark},
		{"avg_opacity_bar", &s.opacityBar},
		{"avg_opacity_slider", &s.opacityKnob},
	} {
		frames, err := s.atlas("adv/"+item.name+".ap3")
		if item.target != &s.readMark && os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		*item.target = frames[0]
	}
	var err error
	s.comments, err = s.atlas("adv/avg_comment.ap3")
	if err != nil {
		return err
	}
	for _, b := range s.storyButtons {
		if b.key == "opacity" {
			if len(b.states) < 4 {
				return fmt.Errorf("kaguya: incomplete opacity toolbar")
			}
			// The slider manager uses the normal button's position plus
			// the signed offsets at 0x74b8b8, not the expanded frame.
			s.opacityBar.x, s.opacityBar.y = b.states[0].x-35, b.states[0].y-21
		}
	}
	return nil
}

func (s *Session) resetTools() {
	s.opacityOpen, s.opacityDrag, s.dragged = false, false, false
	s.auto, s.repeating, s.voiceFile = false, false, ""
	info, err := os.Stat(s.slotPath(quickSlot))
	s.quickAvailable = err == nil && info.Mode().IsRegular() && info.Size() >= 51 && info.Size() <= maxSaveSize
}

func (s *Session) toolEnabled(key string) bool {
	switch key {
	case "save", "qsave":
		return s.menuCanSave()
	case "qload":
		return s.quickAvailable && !s.menu.replaying
	case "voice":
		return s.lastVoice != ""
	case "back":
		return len(s.backlog) != 0
	case "skip":
		return s.skip || s.lineRead || s.env.enabled(0x3c)
	}
	return true
}

func (s *Session) toolTiles(b menuButton) []tile {
	if b.key == "voice" && s.env.enabled(0x88) && len(b.states) >= 6 {
		return b.states[3:]
	}
	return b.states
}

// The visible labels are only 15–21 px high. Include their padding but
// leave the text board clickable. Even a disabled tool consumes its tap.
func (s *Session) toolBounds(b menuButton) image.Rectangle {
	t := s.toolTiles(b)[0]
	// 600 高的版本也有独立的按钮图集。先按真实位置扩展再裁剪，
	// 避免 image.Rect 将反向边界交换成屏幕外的有效矩形。
	r := image.Rect(t.x-9, t.y-8, t.x+t.rect.Dx()+9, t.y+t.rect.Dy()+8)
	return r.Intersect(image.Rect(0, 0, s.info.Width, s.info.Height))
}

func (s *Session) toolbarItems() []core.TitleMenuItem {
	if s.opacityOpen {
		r := s.opacityHit()
		return []core.TitleMenuItem{{Key:"opacity-level", Enabled:true, X:int32(r.Min.X), Y:int32(r.Min.Y), Width:uint32(r.Dx()), Height:uint32(r.Dy())}}
	}
	out := make([]core.TitleMenuItem, 0, len(s.storyButtons))
	for _, b := range s.storyButtons {
		r := s.toolBounds(b)
		out = append(out, core.TitleMenuItem{Key:b.key, Enabled:s.toolEnabled(b.key), X:int32(r.Min.X), Y:int32(r.Min.Y), Width:uint32(r.Dx()), Height:uint32(r.Dy())})
	}
	return out
}

func (s *Session) drawToolbar() {
	for _, b := range s.storyButtons {
		frames := s.toolTiles(b)
		index := 0
		switch {
		case b.key == "opacity" && s.opacityOpen:
			index = 3
		case !s.toolEnabled(b.key):
			index = 2
		case s.buttonHover == b.key || s.buttonPress == b.key ||
			b.key == "auto" && s.auto || b.key == "skip" && s.skip ||
			b.key == "voice" && s.repeating:
			index = 1
		}
		s.drawTile(frames[min(index, len(frames)-1)])
	}
	if s.opacityOpen {
		bar, knob := s.opacityBar, s.opacityKnob
		knob.x = bar.x+(255-min(255,max(0,s.env.value(0x24))))*bar.rect.Dx()/255-knob.rect.Dx()/2
		knob.y = bar.y+(bar.rect.Dy()-knob.rect.Dy())/2
		s.drawTile(bar)
		s.drawTile(knob)
		return
	}
	// avg_comment is indexed by action, in a different order from the
	// button atlases. VOICE and REPEAT have separate captions.
	if s.buttonHover != "" {
		for i, key := range [...]string{"skip","back","auto","voice","repeat","qsave","qload","close","save","load","opacity"} {
			if key == "repeat" && s.env.enabled(0x88) {
				key = "voice"
			} else if key == "voice" && s.env.enabled(0x88) {
				continue
			}
			if s.buttonHover == key && i < len(s.comments) {
				s.drawTile(s.comments[i])
				break
			}
		}
	}
}

func (s *Session) opacityHit() image.Rectangle {
	t := s.opacityBar
	return image.Rect(t.x-8, t.y-11, t.x+t.rect.Dx()+8, t.y+t.rect.Dy()+11)
}

func (s *Session) closeOpacity() (core.Step, error) {
	s.opacityOpen, s.opacityDrag, s.dirty = false, false, true
	return s.step, s.saveEnvironment()
}

func (s *Session) opacityPointer(op uint32, pt image.Point) (core.Step, error) {
	if op == 7 {
		s.opacityDrag = false
		return s.step, nil
	}
	inside := pt.In(s.opacityHit())
	if op == 1 {
		s.opacityDrag = inside
	}
	if s.opacityDrag || op == 3 && inside {
		// A drag owns the slider beyond both ends. Write env.ini once
		// on release, not on every pointer sample.
		w := max(1, s.opacityBar.rect.Dx())
		x := min(w,max(0,pt.X-s.opacityBar.x))
		s.env.set(0x24, 255-(255*x+w/2)/w)
		s.dirty = true
		if op == 2 || op == 3 {
			s.opacityDrag = false
			return s.step, s.saveEnvironment()
		}
	} else if op == 2 || op == 3 {
		return s.closeOpacity()
	}
	return s.step, nil
}

func (s *Session) stopPlaybackMode() bool {
	switch {
	case s.skip:
		s.skip = false
		s.raiseRequest("skip:off")
	case s.auto:
		s.auto = false
		s.raiseRequest("auto:off")
	default:
		return false
	}
	return true
}

// Adjacent labels can be closer than twice the touch padding. Give the
// visible sprite priority, then the nearest edge in the gap between labels.
func (s *Session) toolbarHit(pt image.Point) string {
	key, best := "", 1<<30
	for _, b := range s.storyButtons {
		if !pt.In(s.toolBounds(b)) {
			continue
		}
		t := s.toolTiles(b)[0]
		dx := max(0, t.x-pt.X, pt.X-t.x-t.rect.Dx()+1)
		dy := max(0, t.y-pt.Y, pt.Y-t.y-t.rect.Dy()+1)
		if dist := dx*dx + dy*dy; dist < best {
			key, best = b.key, dist
			if best == 0 {
				break
			}
		}
	}
	return key
}

func (s *Session) storyPointer(op uint32, x, y int) (core.Step, error) {
	pt := image.Pt(x, y)
	if s.opacityOpen {
		return s.opacityPointer(op, pt)
	}
	key := ""
	if s.showWindow {
		key = s.toolbarHit(pt)
	}
	if op == 7 {
		s.buttonPress, s.buttonHover, s.dragged, s.dirty = "", "", false, true
		return s.step, nil
	}
	if key != s.buttonHover {
		s.buttonHover, s.dirty = key, true
	}
	switch op {
	case 1:
		s.buttonPress, s.dragged, s.dirty = key, false, true
	case 6:
		s.dragged = true
	case 2, 3:
		pressed, dragged := s.buttonPress, s.dragged
		s.buttonPress, s.dragged, s.dirty = "", false, true
		// A confirmed tap is atomic and can arrive without a press.
		// Release belongs to a drag or mouse gesture, never a second tap.
		if op == 3 {
			s.buttonHover = ""
		}
		if dragged || (op == 2 || pressed != "") && pressed != key {
			return s.step, nil
		}
		if !s.showWindow {
			s.showWindow = true
			return s.step, nil
		}
		if key != "" {
			return s.activateTool(key)
		}
		if s.stopPlaybackMode() {
			return s.step, nil
		}
		return s.Advance()
	}
	return s.step, nil
}

func (s *Session) activateTool(key string) (core.Step, error) {
	if s.opacityOpen {
		return s.closeOpacity()
	}
	if !s.toolEnabled(key) {
		s.playSound("wav", "常駐/ｎｇ音", 1, 0x11fe)
		return s.step, nil
	}
	if key != "qload" && s.stopPlaybackMode() && (key == "auto" || key == "skip") {
		return s.step, nil
	}
	switch key {
	case "save", "load", "system":
		return s.openMenu(key)
	case "back":
		return s.openMenu("history")
	case "opacity":
		s.opacityOpen, s.dirty = true, true
	case "qsave":
		if err := s.Save(quickSlot, ""); err != nil {
			return s.step, err
		}
		s.playSound("wav", "常駐/qsave", 1, 0x11fe)
	case "qload":
		if _, err := s.Load(quickSlot); err != nil {
			s.playSound("wav", "常駐/ｎｇ音", 1, 0x11fe)
			return s.step, err
		}
		s.playSound("wav", "常駐/qload", 1, 0x11fe)
	case "auto", "skip":
		if s.repeating {
			s.finishVoice()
		}
		s.raiseRequest(key+":on")
	case "voice":
		loop := s.env.enabled(0x88)
		stop := loop && s.repeating
		s.finishVoice()
		if !stop {
			s.replayVoice(s.lastVoice, loop)
		}
	case "close":
		s.showWindow, s.buttonHover, s.dirty = false, "", true
	}
	return s.step, nil
}
