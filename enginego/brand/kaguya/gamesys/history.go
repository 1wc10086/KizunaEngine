package gamesys

import (
	"image"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// TextUnit remains the host-facing list. Store the additional native fields
// separately so history also works during replays, which never touch msg.log.
type historyLine struct {
	speaker, voice string
}

type historyView struct {
	firstEnd, end, lastY int
	dragging bool
	track image.Rectangle
}

func (s *Session) openHistory() {
	m := &s.menu
	s.finishVoice()
	s.drawScene()
	m.underlay = s.frame.Clone()
	m.underlay.MulColor(85, 85, 85)
	// Clamp at the first complete page, so scrolling up cannot push
	// the oldest line off the top and leave a mostly empty screen.
	space := s.info.Height - 60
	for _, line := range s.backlog {
		space -= len(splitMessage(line.Text))*28 + 16
		if space < 0 {
			break
		}
		m.log.firstEnd++
	}
	m.log.firstEnd = max(1, m.log.firstEnd)
	m.log.end = len(s.backlog)
	s.buildHistory()
}

func (s *Session) buildHistory() {
	m := &s.menu
	m.controls, m.runs = m.controls[:0], m.runs[:0]
	s.buttonHover, s.dirty = "", true
	s.menuButton("", "adv/avg_scroll_bar")
	up := s.menuButton("older", "adv/avg_scroll_up")
	up.disabled = m.log.end <= m.log.firstEnd
	top := up.bounds.Max.Y
	down := s.menuButton("newer", "adv/avg_scroll_down")
	down.disabled = m.log.end >= len(s.backlog)
	bottom := down.bounds.Min.Y
	center := down.bounds.Min.X+down.bounds.Dx()/2
	knob := s.menuArt("adv/avg_scroll_cursor")
	height := knob[0].rect.Dy()
	m.log.track = image.Rect(center-22, top, center+22, bottom)
	offset := (m.log.end-m.log.firstEnd)*max(0, bottom-top-height)/max(1, len(s.backlog)-m.log.firstEnd)
	m.add("scroll", positioned(knob, center-knob[0].rect.Dx()/2, top+offset)).bounds = m.log.track

	// Touch screens have no secondary button. Reuse the title's own
	// CLOSE label below the last row, clear of the scroll track.
	for _, b := range s.storyButtons {
		if b.key == "close" {
			m.add("close", b.states).bounds = s.toolBounds(b)
			break
		}
	}

	// LogTextBtn uses a 24px font and 28px pitch. Work back from the
	// newest visible record and never lay out the entire script history.
	// Leave the bottom strip for CLOSE. The compact board uses the
	// same 26-character text width but starts 128 pixels further left.
	bodyX := 337
	if s.info.Width == 1024 {
		bodyX = 209
	}
	y := s.info.Height - 40
	for i := m.log.end-1; i >= 0; i-- {
		body := s.backlog[i].Text
		rows := splitMessage(body)
		h := len(rows)*28+16
		if y-h < 20 {
			break
		}
		y -= h
		meta := s.history[i]
		c := m.add("line:"+strconv.Itoa(i), []tile{{}})
		c.bounds = image.Rect(45, y, s.info.Width-90, y+h)
		c.disabled = meta.voice == ""
		if meta.speaker != "" {
			run := messageRun(meta.speaker, 65, y+6, 22)
			if !c.disabled {
				run.Color = 0xffffdfef
			}
			m.runs = append(m.runs, run)
		}
		for j, row := range rows {
			m.runs = append(m.runs, messageRun(body[row.start:row.end], bodyX, y+6+28*j, 24))
		}
	}
}

func (s *Session) scrollHistory(delta int) (core.Step, error) {
	log := &s.menu.log
	next := max(log.firstEnd, min(len(s.backlog), log.end+delta))
	if next != log.end {
		log.end = next
		s.buildHistory()
	}
	return s.step, s.menu.err
}

func (s *Session) historyAction(key string) (core.Step, error) {
	switch key {
	case "close":
		return s.menuBack()
	case "older":
		return s.scrollHistory(-1)
	case "newer":
		return s.scrollHistory(1)
	case "scroll":
		return s.step, nil
	}
	if suffix, ok := strings.CutPrefix(key,"line:"); ok {
		i, err := strconv.Atoi(suffix)
		if err == nil && i >= 0 && i < len(s.history) && s.history[i].voice != "" {
			s.finishVoice()
			s.playVoice(s.history[i].voice)
		}
	}
	return s.step, nil
}

func (s *Session) historyPointer(op uint32, pt image.Point) (core.Step, error) {
	m := &s.menu
	log := &m.log
	key := ""
	for _, c := range m.controls {
		if c.key != "" && pt.In(c.bounds) {
			key = c.key
			break
		}
	}
	if s.buttonHover != key {
		s.buttonHover, s.dirty = key, true
	}
	switch op {
	case 7:
		s.buttonPress, s.buttonHover, log.dragging, s.dirty = "", "", false, true
		return s.step, nil
	case 1:
		log.lastY, log.dragging, s.buttonPress = pt.Y, false, key
	case 6:
		log.dragging = true
		if s.buttonPress != "scroll" {
			delta := (log.lastY-pt.Y)/42
			log.lastY -= delta*42
			return s.scrollHistory(delta)
		}
	case 2, 3:
		pressed := s.buttonPress
		s.buttonPress = ""
		if log.dragging || (op == 2 || pressed != "") && pressed != key {
			log.dragging = false
			return s.step, nil
		}
		if key == "" {
			return s.menuBack()
		}
		if key != "scroll" {
			return s.historyAction(key)
		}
	default:
		return s.step, nil
	}
	if s.buttonPress == "scroll" || (op == 2 || op == 3) && key == "scroll" {
		height := s.menuArt("adv/avg_scroll_cursor")[0].rect.Dy()
		span := max(1,log.track.Dy()-height)
		y := min(span,max(0,pt.Y-log.track.Min.Y-height/2))
		next := log.firstEnd+(y*(len(s.backlog)-log.firstEnd)+span/2)/span
		return s.scrollHistory(next-log.end)
	}
	return s.step, nil
}
