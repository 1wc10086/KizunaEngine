package classic

import (
	"math/rand/v2"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

// 402 号调用分三段，R37 和 R38 是连续进度，后两段不能从零开始。
// R39 选择计时表的列，胜负由原 SCR 比较两只寄存器决定。
type cameraGame struct {
	active, down                                         bool
	start                                                time.Time
	stage, limit, step, delay, growth, tick, bar, camera int
	frame, strip, icon                                   *gfx.Surface
	prompt                                               *format.ANM
}

var cameraRates = [3][6][2]int{
	{{0, 0}, {2, 2}, {1, 0}, {1, 1}, {1, 1}, {1, 0}},
	{{0, 0}, {2, 2}, {1, 0}, {2, 2}, {1, 1}, {1, 1}},
	{{0, 0}, {2, 2}, {1, 0}, {1, 0}, {1, 1}, {1, 0}},
}

func (s *Session) startCamera() bool {
	if !strings.HasPrefix(s.file, "盗撮２－") || !s.vfs.HasEntry("vrm.arc", "renda.anm") {
		return false
	}
	stage, kind := int(s.vars[15]), int(s.vars[39])
	if stage < 0 || stage > 2 || kind < 0 || kind >= 6 {
		return false
	}
	rate := cameraRates[stage][kind]
	if stage == 2 && rand.IntN(100) >= 91 {
		rate = [2]int{2, 0}
	}
	g := cameraGame{active: true, stage: stage, limit: 150 * (stage + 1), step: [3]int{12, 8, 4}[s.difficulty], growth: rate[0], delay: rate[1]}
	if stage != 0 {
		g.camera = max(0, min(450, int(s.vars[38])))
		g.bar = max(0, min(450, int(s.vars[37])))
	}
	g.frame = s.miniSurface("camwak")
	g.strip = s.miniSurface("barcam")
	g.icon = s.miniSurface("cam")
	if b, err := s.resource("renda", "vrm"); err == nil {
		g.prompt, _ = format.DecodeANM(b)
	}
	// 原程序传入逻辑名，资源系统从实际音频库解析 MIDI、WAV 或 Ogg。
	s.queue(0, "tousatu.bgm")
	g.start = time.Now()
	s.camera = g
	s.startTimedGame(g.start)
	return true
}
func (s *Session) miniSurface(name string) *gfx.Surface {
	b, err := s.resource(name, "vrm")
	if err != nil {
		return nil
	}
	im, err := format.DecodeGameSysPicture(b)
	if err != nil {
		return nil
	}
	return &gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
}
func (g *cameraGame) done() bool { return g.camera >= g.limit || g.bar >= g.limit }
func (g *cameraGame) update(now time.Time) {
	if g.done() {
		return
	}
	tick := int(now.Sub(g.start) * 60 / time.Second)
	if tick <= g.tick {
		return
	}
	// 用整除的差保留跳帧之前未耗尽的延迟，后台恢复无需逐帧追赶。
	n := tick/(g.delay+1) - g.tick/(g.delay+1)
	g.bar = min(g.limit, g.bar+n*g.growth)
	g.tick = tick
}
func (s *Session) cameraPointer(op uint32) {
	g := &s.camera
	g.update(time.Now())
	// Flutter 的一次轻触通常同时产生 press 和 tap，鼠标拖动则以 release 收尾。
	if op == 1 || op == 3 && !g.down {
		if !g.down && !g.done() {
			g.camera = min(450, g.camera+g.step)
			s.dirty = true
		}
		g.down = true
	}
	if op == 2 || op == 3 || op == 7 {
		g.down = false
	}
	if g.done() && !g.down {
		s.finishCamera()
	}
}
func (s *Session) finishCamera() {
	g := &s.camera
	if !g.done() {
		g.bar = g.limit
	}
	if g.stage == 2 && g.camera >= g.limit {
		s.queue(1, "se01.sed")
	}
	s.vars[37], s.vars[38] = int32(g.bar), int32(g.camera)
	s.camera = cameraGame{}
	s.leaveTimedGame()
}
func (s *Session) drawCamera(now time.Time) {
	g := &s.camera
	g.update(now)
	if g.strip != nil && g.bar > 0 {
		s.frame.BlitRect(g.strip, 0, 0, min(g.strip.W, g.bar), g.strip.H, 134, 15)
	}
	if g.frame != nil {
		s.frame.Blend(g.frame, 75, 11, 256)
	}
	if g.icon != nil {
		s.frame.Blend(g.icon, 113+g.camera, 39, 256)
	}
	if g.prompt != nil && !g.done() {
		g.prompt.VisitFrames(int64(g.tick), func(im *format.Image) {
			s.frame.Blend(&gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}, im.OffsetX, im.OffsetY, 256)
		})
	}
	if g.done() {
		s.next = time.Time{}
	} else {
		s.next = now.Add(time.Second / 60)
	}
}
