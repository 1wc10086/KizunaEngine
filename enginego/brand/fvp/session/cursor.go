package session

import (
	"fmt"

	res "kizuna/enginego/brand/fvp/resource"
	"kizuna/enginego/core"
)

type cursorPaint struct {
	image  *res.Image
	x, y   int
}

func (s *Session) openCursors() {
	s.cursors = [4]*res.ANICursor{}
	s.lastCursor = cursorPaint{}
	s.cursorActive = false
	for i := 1; i < len(s.cursors); i++ {
		path := fmt.Sprintf("cursor%d.ani", i)
		reader, size, err := s.world.VFS.OpenStream(path)
		if err != nil {
			continue
		}
		_ = reader.Close()
		if size > 4<<20 {
			continue
		}
		data, err := s.world.VFS.ReadFile(path)
		if err != nil {
			continue
		}
		cursor, err := res.DecodeANICursor(data)
		if err != nil {
			core.Logf("fvp: %s: %v", path, err)
			continue
		}
		s.cursors[i] = cursor
	}
	if s.world.CursorIndex == 0 && s.cursors[1] != nil {
		s.world.CursorIndex = 1
	}
}

func (s *Session) cursorLocked() cursorPaint {
	w := s.world
	if w == nil || !s.cursorActive || !w.CursorIn || !w.Window.CursorVisible ||
		w.CursorIndex <= 0 || int(w.CursorIndex) >= len(s.cursors) {
		return cursorPaint{}
	}
	cursor := s.cursors[w.CursorIndex]
	if cursor == nil {
		return cursorPaint{}
	}
	index := w.NowMS*60/(uint64(cursor.Ticks)*1000) % uint64(len(cursor.Frames))
	frame := cursor.Frames[index]
	return cursorPaint{image: frame.Image, x: int(w.MouseX)-frame.HotX, y: int(w.MouseY)-frame.HotY}
}

func (s *Session) PlaybackNativeCursorHidden() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world != nil && (!s.world.Window.CursorVisible || s.cursorLocked().image != nil)
}

func (p cursorPaint) draw(dst []byte, w, h int) {
	if p.image == nil {
		return
	}
	for y := max(0, p.y); y < min(h, p.y+p.image.Height); y++ {
		for x := max(0, p.x); x < min(w, p.x+p.image.Width); x++ {
			from := ((y-p.y)*p.image.Width+x-p.x)*4
			blitPixel(dst, (y*w+x)*4, p.image.RGBA, from, 255, false)
		}
	}
}
