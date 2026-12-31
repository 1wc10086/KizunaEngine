package gamesys

import (
	"fmt"
	"image"
	"strings"
)

// On the 1024x600 panels the labels and sometimes even the tracks are
// baked into the page. All positions are native pixels, before viewport
// scaling. The same controls own drawing, pointer input and CAPI bounds.
func (s *Session) compactSettings(page string) {
	switch page {
	case "snd":
		s.compactSound()
	case "mes":
		s.compactMessage()
	case "scr":
		s.compactScreen()
	}
}

func (s *Session) compactGauge(group string, x, y, width, field, limit int) {
	if width == 0 {
		s.addGauge(group, x, y, field, limit, field == 0x24)
		return
	}
	// The background supplies the track. A geometry-only tile avoids
	// copying its pixels and keeps the drag endpoints identical.
	track := tile{x: x, y: y-8, rect: image.Rect(0, 0, width, 16)}
	name := s.firstArt("setting/con_slider_"+group, "setting/con_slider")
	c := s.menu.add(fmt.Sprintf("volume:%d", field), []tile{track})
	c.offset = field
	c.gauge = &menuGauge{knob: s.menuArt(name), max: limit, reverse: field == 0x24}
	c.bounds = c.bounds.Inset(-7)
}

func (s *Session) compactSound() {
	product := s.progress.product
	main, cast := "chara", "charavolume"
	x, y, dy, width, mx, my := 74, 179, 69, 0, 35, -21
	cx, cy, gap := 72, 472, 30
	switch product {
	case "KA-0087":
		cx, cy = 64, 481
		x, y, mx = 56, 182, 26
	case "KA-0085":
		main, cast = "snd", "chara"
		x, y, dy, mx, my = 243, 174, 58, 204, 0
		cx, cy, gap = 67, 473, 48
	case "KA-0081":
		main, cast = "snd", "chara"
		x, y, dy, mx, my = 256, 188, 55, 176, 0
		cx, cy, gap = 92, 478, 47
	case "KA-0075":
		x, y, dy, width, mx, my = 120, 232, 71, 180, 38, -29
		cx, cy = 65, 472
	case "KA-0071", "KA-065":
		x, y, dy, width, mx, my = 87, 200, 80, 180, 13, -28
		cx, cy, gap = 49, 470, 28
		if product == "KA-065" {
			cy, y = 467, 196
		}
	case "KA-0073":
		main, cast = "sound", "chara"
		x, y, dy, width, mx, my = 261, 183, 53, 126, 223, 0
		cx, cy, gap = 140, 427, 57
	}
	s.earlyMark(cx, cy, 225, 0x10, -1)
	s.earlyMark(cx, cy+gap, 264, 0x350, -1)
	first := 0
	if compactLayout(product) != fourChannelEnv {
		first = 1
	}
	for i, mute := range []int{8, 12, 20, 24} {
		if i >= first {
			yy := y+(i-first)*dy
			s.compactGauge(main, x, yy, width, 0x74+4*i, 100)
			s.addMute("snd", mx, yy+my, mute)
		}
	}
	for i := range earlyVoices[product] {
		col, row := i%2, i/2
		gx, gy, w := 492+col*324, 146+row*108, 0
		bx, by := gx, gy-17
		switch product {
		case "KA-0083":
			gx, gy = 510+col*324, 165+row*144
			bx, by = gx, gy-27
		case "KA-0087":
			gx, gy = 495+col*324, 155+row*108
			bx, by = gx-7, gy-25
		case "KA-0085":
			gx, gy = 588+col*269, 279+row*170
			bx, by = gx, gy-35
		case "KA-0081":
			gx, gy = 710, 184+48*i
			bx, by = 631, gy
		case "KA-0075":
			gx, gy, w = 516+322*col, 216+row*136, 121
			bx, by = gx-27, gy-57
		case "KA-0071", "KA-065":
			gx, gy, w = 482+col*330, 208+row*140, 180
			bx, by = gx-1, gy-65
			if product == "KA-065" {
				gy -= 4
				if i >= 5 {
					gx, gy = 812, 435+(i-5)*60
					bx, by = 745, gy-6
				}
			}
		case "KA-0073":
			gx, gy, w = 733, 176+48*i, 162
			bx, by = 693, gy
		}
		s.compactGauge(cast, gx, gy, w, 0x22c+4*i, 100)
		s.addMute("chara", bx, by, 0x9c+4*i)
	}
}

func (s *Session) compactMessage() {
	product := s.progress.product
	group := "message"
	x, y, gap, width := 25, 206, 92, 0
	sx, sy, step, vx, vy := 412, 176, 36, 732, 172
	rx, ry, rx2, ry2, pitch := 484, 429, 804, 429, 36
	fields := []int{0x40, 0x44, 0x3c, 0x48}
	switch product {
	case "KA-0087":
		x, y = 32, 196
	case "KA-0085", "KA-0081", "KA-0073":
		fields = []int{0x3c, 0x40, 0x44, 0x48}
		x, y, gap, group = 64, 228, 89, "text"
		sx, sy, step, vx, vy = 380, 198, 46, 380, 478
		rx, ry, rx2, ry2, pitch = 810, 228, 810, 421, 46
		if product == "KA-0081" {
			x, y, group = 80, 228, "chara"
		} else if product == "KA-0073" {
			x, y, gap, width = 50, 222, 92, 296
			sx, sy, vx, vy = 436, 188, 436, 426
			rx, ry, rx2, ry2, pitch = 792, 238, 792, 419, 38
		}
	case "KA-0075", "KA-0071", "KA-065":
		x, y, width = 22, 208, 356
		sx, sy, vx, vy = 408, 174, 736, 172
		if product == "KA-065" {
			x, y, width = 64, 204, 512
			sx, vy, vx = 660, 398, 660
		}
	}
	for i, field := range fields {
		s.earlyMark(sx, sy+i*step, min(310, 1024-sx), field, -1)
	}
	s.earlyMark(vx, vy, min(315, 1024-vx), 0x28, -1)
	s.earlyMark(vx, vy+step, 210, 0x88, -1)
	for i, limit := range []int{100, 5000, 255} {
		if product != "KA-065" {
			s.earlyMark(rx, ry+i*pitch, 155, 0x4c, i)
			s.earlyMark(rx2, ry2+i*pitch, 155, 0x50, i)
		}
		if i == 2 && group == "message" {
			group = "window"
		}
		s.compactGauge(group, x, y+i*gap, width, 0x1c+i*4, limit)
	}
}

func (s *Session) compactScreen() {
	ax, ay := 390, 214
	x, y, dy, column := 650, 220, 36, 0
	switch s.progress.product {
	case "KA-065":
		ax, ay, x, y = 372, 166, 81, 401
	case "KA-0071":
		ax, ay, x, y = 413, 176, 135, 401
	case "KA-0075":
		ax, ay, x, y = 390, 185, 650, 191
	case "KA-0073":
		ax, ay, x, y, dy, column = 507, 203, 228, 467, 46, 352
	case "KA-0081", "KA-0085":
		ax, ay, x, y, dy, column = 555, 215, 240, 480, 45, 398
	}
	s.earlyMark(ax, ay, 170, 0x36c, -1)
	for i, offset := range []int{0x38, 0x2c, 0x30, 0x34} {
		col, row := 0, i
		if column != 0 {
			col, row = i/2, i%2
		}
		s.earlyMark(x+col*column, y+row*dy, 345, offset, -1)
	}
}

// The last unnamed slots on these panels are group controls. Only match
// known archive stems so a mixed clip never inherits the first actor's gain.
func compactSpeaker(product string, prefixes []string, stem string) int {
	for i, prefix := range prefixes {
		if prefix != "" && strings.HasPrefix(stem, prefix) {
			return i
		}
	}
	key := strings.TrimRight(strings.TrimSuffix(stem, ".ogg"), "0123456789")
	switch product {
	case "KA-0081":
		switch key {
		case "mie", "mir", "w":
			return 6
		case "aku", "ara", "kou", "m", "sam":
			return 7
		}
	case "KA-0073":
		switch key {
		case "f", "yuk":
			return 6
		case "his", "kun", "m", "mid", "kou":
			return 7
		}
	case "KA-065":
		switch key {
		case "bui", "cap", "dad", "mon":
			return 6
		}
	case "KA-0075", "KA-0079", "KA-0083", "KA-0087":
		if key == "m" {
			return len(prefixes)-1
		}
	}
	return -1
}
