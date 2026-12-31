package classic

import (
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// 401 与 402 使用相同的场景入口，但寄存器协议不同。401 先从 R15 取
// 角色序号，快门结束后再把判定写回同一寄存器，后续的条件跳转由 SCR 执行。
type focusGame struct {
	active, down                      bool
	start                             time.Time
	step, lockedAt                    int
	image, blur, inset, frame, target *gfx.Surface
}

var focusArt = [5][4]string{
	{"cg087t", "cg087u", "cg089", ""},
	{"cg095t", "cg095u", "cg096", "cg098"},
	{"cg092t", "cg092u", "cg094", ""},
	{"cg090t", "cg090u", "cg091_1", ""},
	{"cg097t", "cg097u", "cg099_1", ""},
}

func (s *Session) startFocus() bool {
	if !strings.HasSuffix(s.file, "盗撮１.scr") || s.vfs == nil {
		return false
	}
	who := int(s.vars[15]) - 1
	if who < 0 || who >= len(focusArt) {
		return false
	}
	var col int
	switch s.vars[20] {
	case 9:
		col = 1
	case 10:
		if who == 1 && (s.vars[5] >= 15 || s.vars[4] == 5 && s.vars[5] == 12) {
			col = 3
		}
	case 11:
		col = 2
	default:
		return false
	}
	key := focusArt[who][col]
	if key == "" {
		return false
	}
	load := func(group, name string) *gfx.Surface {
		b, err := s.resource(name, group)
		if err != nil {
			return nil
		}
		im := keyedPicture(b, false)
		if im == nil {
			return nil
		}
		return &gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
	}
	g := focusGame{active: true, step: 1 << min(2, max(0, s.difficulty)), image: load("cgd", key), blur: load("bgd", key+"bb"),
		inset: s.miniSurface(key + "s1"), frame: s.miniSurface("chance"), target: s.miniSurface("maru")}
	if g.image == nil || g.blur == nil || g.inset == nil || g.frame == nil || g.target == nil {
		return false
	}
	s.queue(0, "tousatu.bgm")
	g.start = time.Now()
	s.focusRound = g
	s.options = []core.Choice{{Name: "撮影"}}
	s.step = core.StepAwaitChoice
	s.dirty = true
	return true
}

// 原循环在负端到达 -16 后还要等到下一次越界才反向，正端则立即反向。
// 用周期直接求位置，低刷新率或后台恢复时不重复计算丢掉的帧。
func (g *focusGame) position(now time.Time) int {
	half := 32 / g.step
	tick := int(max(time.Duration(0), now.Sub(g.start))*60/time.Second) % (2*half + 1)
	if tick <= half {
		return -16 + tick*g.step
	}
	return max(-16, 16-(tick-half)*g.step)
}
func (s *Session) focusPointer(op uint32) {
	g := &s.focusRound
	switch op {
	case 1:
		if !g.down {
			g.lockedAt = g.position(time.Now())
			g.down = true
			s.dirty = true
		}
	case 7:
		g.down = false
		s.dirty = true
	case 2, 3:
		if op == 2 && !g.down {
			return
		}
		if !g.down {
			g.lockedAt = g.position(time.Now())
		}
		s.vars[15] = 0
		if g.lockedAt >= -7 && g.lockedAt <= 7 {
			s.vars[15] = 1
		}
		s.queue(1, "se01.sed")
		s.options = nil
		s.focusRound = focusGame{}
		s.step = core.StepContinue
		s.next = time.Time{}
		s.dirty = true
	}
}
func (s *Session) drawFocus(now time.Time) {
	g := &s.focusRound
	pos := g.position(now)
	if g.down {
		pos = g.lockedAt
	}
	s.frame.Blit(g.blur, 0, 0)
	// 原程序的两条 120 行清晰区域反向移动，裁剪在取景窗内。
	for j := 0; j < 2; j++ {
		y := 120 + j*120
		dx := pos * 8 * (1 - 2*j)
		s.frame.BlitRect(g.image, 177-dx, y, 286, 120, 177, y)
	}
	s.frame.Blend(g.inset, 177, 116, 256)
	s.frame.Blend(g.frame, 177, 116, 256)
	s.frame.Blend(g.target, 293+7*pos, 213, 256)
	s.next = now.Add(time.Second / 60)
}
