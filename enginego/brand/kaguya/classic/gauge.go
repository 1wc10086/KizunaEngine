package classic

import (
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"strings"
	"time"
)

// 98 号扩展每答对一道题执行一次。原程序先把寄存器切到动画项，
// 播完再切到静态项。脚本恢复执行时必须已经能读到最终值，否则全对
// 分支永远不可达。快进时也更新寄存器，图像延迟到真正绘制才解码。
type roundGauge struct {
	active bool
	start  time.Time
	planes [4]gaugePlane
}
type gaugePlane struct {
	name, transition string
	image            *format.Image
	animation        *format.ANM
	duration         int64
	ready            bool
}

var bars = [...]string{"汁バーa1", "汁バーa1から2", "汁バーa2", "汁バーa2から3", "汁バーa3", "汁バーa3から4", "汁バーa4", "汁バーa0"}
var attempts = [...]string{"汁選択a1回目", "汁選択a残2", "汁選択a2回目", "汁選択a残1", "汁選択a3回目", "汁選択a残0"}
var perfect = [...]string{"汁maxa0to1", "汁maxa1", "汁maxa1to2", "汁maxa2", "汁maxa2to3", "汁maxa3完"}
var statusNames = [...]string{"汁状況a1", "汁状況a2", "汁状況a3", "汁状況a4"}

func (s *Session) startGauge() bool {
	if !strings.HasPrefix(s.file, "ゲージ演出処理（") {
		return false
	}
	v := s.vars
	v[18] = min(7, v[18]+2)
	v[19] = min(5, v[19]+1)
	complete := v[18] == 6
	if complete {
		v[20] = min(5, v[20]+2)
	}
	s.gauge = roundGauge{active: true, start: time.Now()}
	s.gauge.configure(v, true, complete)
	s.dirty = true
	return true
}
func (g *roundGauge) configure(v map[int]int32, animate, complete bool) {
	bind := func(i int, names []string, index int32, transition bool) {
		if index < 0 || int(index) >= len(names) {
			return
		}
		p := &g.planes[i]
		p.name = names[index]
		if transition && index > 0 {
			p.transition = names[index-1]
		}
	}
	bind(0, bars[:], v[18], animate && v[18] <= 6)
	bind(1, attempts[:], v[19], animate)
	bind(2, perfect[:], v[20], complete)
}
func (s *Session) drawGauge(now time.Time) {
	g := &s.gauge
	if v := s.vars[21]; v >= 0 && v < 4 && g.planes[3].name != statusNames[v] {
		g.planes[3] = gaugePlane{name: statusNames[v]}
	}
	tick := int64(now.Sub(g.start) * 60 / time.Second)
	pos := [...][2]int{{0, 0}, {740, 0}, {0, 183}, {740, 220}}
	xy := pos[uint32(s.vars[17])&3]
	paint := func(im *format.Image) {
		if im == nil {
			return
		}
		s.frame.Blend(&gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}, xy[0]+im.OffsetX, xy[1]+im.OffsetY, 256)
	}
	for i := range g.planes {
		p := &g.planes[i]
		if p.name == "" {
			continue
		}
		if !p.ready {
			p.ready = true
			b, _ := s.resource(p.name, "vrm")
			if format.IsANM(b) {
				p.animation, _ = format.DecodeANM(b)
			} else {
				p.image, _ = format.DecodeGameSysPicture(b)
			}
			if p.transition != "" && p.image != nil {
				if b, err := s.resource(p.transition, "vrm"); err == nil {
					p.animation, _ = format.DecodeANM(b)
				}
			}
			if p.animation != nil {
				for _, step := range p.animation.Timeline {
					p.duration += int64(step.Ticks)
				}
			}
		}
		if p.animation != nil && (p.image == nil || tick < p.duration) {
			next := p.animation.VisitFrames(tick, paint)
			if p.image != nil && (next == 0 || next > p.duration) {
				next = p.duration
			}
			if next > tick {
				due := g.start.Add(time.Duration(next)*time.Second/60 + 1)
				if s.next.IsZero() || due.Before(s.next) {
					s.next = due
				}
			}
		} else {
			paint(p.image)
		}
	}
}

// 普通对白断点不保存解码对象。只有此作品的专用事件脚本同时满足
// 三个状态寄存器的范围时才重建表盘，避免在序章和通用菜单上误画。
func (s *Session) restoreGauge() {
	if s.book == nil || s.book.cg != 0x4d7b50 || !strings.Contains(s.file, "ｈイベント") {
		return
	}
	v := s.vars
	if v[18] < 2 || v[18] > 6 || v[19] < 0 || v[19] > 5 || v[21] < 0 || v[21] > 3 {
		return
	}
	s.gauge = roundGauge{active: true, start: time.Now()}
	s.gauge.configure(v, false, false)
}
