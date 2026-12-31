package classic

import (
	"fmt"
	"math/rand/v2"
	"time"

	"kizuna/enginego/brand/kaguya/gfx"
)

// 33 号扩展调用的参数来自 R17，结果写入 R0；随后的条件跳转
// 决定走哪个脚本。十个场景共用四组表盘坐标。
// clinicCooldown 来自 PE VA 0x51d768，按设置 difficulty 0..2/3 索引：
// sub_449c20/sub_44c240 在槽增长分支把 cooldown 设为该值，随后每帧减 1。
// 原有 period=cooldown+1 与盘面动画/旧测试兼容，保留 period 字段。
var clinicCooldown = [4]int{60, 15, 8, 0}

type clinicGame struct {
	period                                   int
	cooldown                                 [3]int
	board, selected, anchorX, anchorY, hover int
	frames                                   [3][]*gfx.Surface
	frame                                    [3]int
	faces                                    [15]*gfx.Surface
	face                                     int
	marker                                   [2]*gfx.Surface
	table                                    *clinicTable
	path                                     []motionStep
	delay                                    int
	auto, pressed                            bool
	pending                                  int
	voice, effect                            string
	track, cursor                            [2]*gfx.Surface
	symbols                                  [3][2]*gfx.Surface
	bar                                      *gfx.Surface
	active                                   bool
	finished                                 bool
	result                                   int
	origin                                   time.Time
	tick, held, x, y                         int
	levels                                   [3]int

	// 布局缓存（启动时由 clinicTables 从 PE 表预载，热路径不查原盘）。
	tier              int
	xs                [6]int
	barY              [3]int
	trackAt, markAt   [4]int
	// 音效队列固定容量，避免每次悬停/按下分配切片；由 clinicAudio 消费。
	sfx       [8]string
	sfxCount  int
}

var clinicBoards = [...]struct {
	background string
	corner     int
}{
	{"ev2_020w", 2}, {"ev2_070w", 0}, {"ev3_010w", 0}, {"ev3_040w", 1}, {"ev4_010w", 2},
	{"ev4_060w", 0}, {"ev5_010w", 2}, {"ev5_070w", 3}, {"ev6_020w", 0}, {"ev6_100w", 2},
}

func (s *Session) startClinic() {
	id := s.vars[17]
	if id < 0 || id >= int32(len(clinicBoards)) {
		s.vars[0] = 0
		return
	}
	b := clinicBoards[id]
	g := clinicGame{active: true, selected: -1, hover: -1, board: int(id), x: 78, y: 23, levels: [3]int{90, 90, 90}}
	if b.corner&2 != 0 {
		g.x = 416
	}
	if b.corner&1 != 0 {
		g.y = 392
	}
	diff := s.difficulty
	if diff < 0 || diff >= len(clinicCooldown) {
		diff = 0
	}
	g.period = clinicCooldown[diff] + 1
	if s.clinicTables != nil {
		g.table = &s.clinicTables[id]
	}
	// 预载布局表；表缺失时仍保留与 clinicBoards 一致的象限回退值。
	if g.table != nil {
		g.tier = g.table.tier
		g.xs, g.barY = g.table.xs, g.table.barY
		g.trackAt, g.markAt = g.table.trackAt, g.table.markAt
		if g.xs[0] != 0 {
			g.x = g.xs[0]
		}
		if g.barY[0] != 0 {
			g.y = g.barY[0]
		}
	}
	g.loadArt(s, int(id))
	g.origin = time.Now()
	s.clinic = g
	var layers [16]layer
	layers[0] = layer{group: "bgd", name: b.background}
	s.replaceLayers(layers)
	s.startTimedGame(g.origin)
}

// 每个游标有独立的回复计数器，换帧仅重置当前游标。快于 60Hz 的触摸
// 采样只合并同一逻辑帧的位移，不能靠重复发送相同位置增加分数。
const clinicGoal = 400000

func (g *clinicGame) update(now time.Time) int {
	if g.finished {
		return g.result
	}
	target := int(now.Sub(g.origin) * 60 / time.Second)
	period := g.period
	if period < 1 {
		period = 16
	}
	for g.tick < target {
		g.tick++
		if g.delay > 0 {
			g.delay--
		} else if len(g.path) > 0 {
			step := g.path[0]
			g.path = g.path[1:]
			g.frame[step.slot] = step.frame
			g.delay = step.delay
			if g.auto {
				g.pending = step.slot + 1
			}
		} else if g.selected >= 0 && !g.pressed {
			g.rest()
		}
		for j, v := range g.levels {
			if g.pending == j+1 {
				// sub_44c240 pending 分支：level 减 pending 并 clamp 到 0；
				// 只有 old!=new 且落到刻度线上才触发立绘/语音。先把冷却重置为
				// 表值（与 sub_449c20 先设 cooldown 再调 sub_44c240 的行为一致）。
				g.cooldown[j] = period - 1
				if v > 0 {
					old := v
					v--
					g.levels[j] = v
					if old != v {
						if idx := g.faceIndex(v); idx >= 0 {
							g.face = j*5 + idx
							voiceIdx := idx
							if idx == 4 {
								// sub_449840：匹配到最末刻度时随机取 4..6 三条语音。
								voiceIdx += rand.IntN(3)
							}
							if g.table != nil && j*7+voiceIdx < len(g.table.voice) {
								g.voice = g.table.voice[j*7+voiceIdx]
							}
						}
					}
				}
			} else if g.cooldown[j] > 0 {
				g.cooldown[j]--
			} else {
				if v >= 180 {
					g.finished = true
					return 0
				}
				g.levels[j]++
				g.cooldown[j] = period - 1
			}
		}
		g.pending = 0
		if g.levels[0] == 0 || g.levels[1] == 0 || g.levels[2] == 0 {
			g.held += clinicGoal / 960
			if g.held >= clinicGoal {
				g.held = clinicGoal
				g.result = 1
				g.finished = true
				if g.table != nil {
					g.voice = g.table.voice[21]
				}
				return 1
			}
		}
	}
	return -1
}

// faceIndex 将槽 level 映射到 0x51d6d8 的 5 个刻度（base+36k），
// 对应 sub_44c240/sub_449840 的 faceIdx = slot*5 - k + 4。表未加载时返回 -1。
func (g *clinicGame) faceIndex(level int) int {
	if g.table == nil {
		return -1
	}
	xs := g.xs
	if xs[0] == 0 {
		xs = g.table.xs
	}
	if xs[0] == 0 {
		return -1
	}
	x := xs[0] + level
	for k := 0; k < 5; k++ {
		if x == xs[k] {
			return 4 - k
		}
	}
	return -1
}

func (g *clinicGame) pushSFX(name string) {
	if name == "" {
		return
	}
	if g.sfxCount >= len(g.sfx) {
		copy(g.sfx[:], g.sfx[1:])
		g.sfxCount--
	}
	g.sfx[g.sfxCount] = name
	g.sfxCount++
}

// clinicClick 按 0x51d8e8 表为槽触发悬停(kind=0)/按下(kind=1)音效。
// F-NAME 表已由 assets.readNames 预载，可直接按编号取资源名。
func (s *Session) clinicClick(slot, kind int) {
	g := &s.clinic
	if g.table == nil || slot < 0 || slot >= 3 || kind < 0 || kind > 1 {
		return
	}
	id := g.table.clicks[slot][kind]
	if id < 0 {
		return
	}
	g.pushSFX(at(s.names, id))
}

func (g *clinicGame) rest() {
	if g.selected >= 0 {
		g.frame[g.selected] = 0
	}
	g.selected = -1
	g.path = nil
	g.auto = false
	g.pressed = false
	g.delay = 0
}
func (g *clinicGame) hit(x, y int) int {
	for j, frames := range g.frames {
		if len(frames) == 0 || frames[0] == nil {
			continue
		}
		im := frames[0]
		pt := clinicOrigins[g.board][j]
		u, v := x-pt[0], y-pt[1]
		if u >= 0 && v >= 0 && u < im.W && v < im.H && im.Pix[(v*im.W+u)*4+3] != 0 {
			return j
		}
	}
	return -1
}
func (g *clinicGame) sequence(n int, auto bool) {
	g.auto = auto
	g.pressed = false
	if g.table != nil {
		g.path = g.table.paths[n]
	}
	if len(g.path) == 0 {
		g.rest()
	}
}
func (g *clinicGame) begin(x, y int) {
	if g.selected >= 0 {
		return
	}
	j := g.hit(x, y)
	g.hover = j
	if j < 0 {
		return
	}
	g.selected = j
	g.anchorX = x
	g.anchorY = y
	g.pressed = true
	mode := clinicModes[g.board][j]
	switch mode {
	case 3:
		g.effect = [10]string{0: "c2_s1se3", 4: "c4_s1se3", 6: "c5_s1se2", 8: "c6_s1se1"}[g.board]
		g.sequence(0, true)
		return
	case 10:
		if g.board == 5 {
			g.effect = "c4_s1se3"
		} else {
			g.effect = "c5_s2se1"
		}
		g.sequence(5, true)
		return
	case 12:
		g.effect = "c4_s2se3"
		g.sequence(6, true)
		return
	case 14:
		g.effect = "c5_s1se3"
		g.sequence(4, true)
		return
	case 20:
		g.effect = "c2_s2se1"
	case 24:
		g.effect = "c3_s2se2"
	case 16:
		g.effect = "c5_s2se3"
	case 18:
		g.effect = "c6_s2se2"
	}
	g.drag(x, y)
}
func (g *clinicGame) drag(x, y int) {
	if !g.pressed {
		return
	}
	j := g.selected
	mode := clinicModes[g.board][j]
	k := clinicFrame(mode, x-g.anchorX, y-g.anchorY)
	if k == g.frame[j] {
		return
	}
	g.frame[j] = k
	g.pending = j + 1
	switch mode {
	case 11:
		g.effect = "c4_s2se2"
	case 19:
		g.effect = "c6_s2se3"
	case 22:
		g.effect = "c2_s2se3"
	case 23:
		g.effect = "c3_s2se1"
	case 25:
		g.effect = "c3_s2se3"
	}
}
func (s *Session) clinicPointer(op uint32, x, y int) {
	g := &s.clinic
	g.update(time.Now())
	if g.finished {
		if op == 3 {
			s.playClinic()
		}
		return
	}
	switch op {
	case 1:
		old := g.selected
		g.begin(x, y)
		if g.selected >= 0 && g.selected != old {
			s.clinicClick(g.selected, 1)
		}
	case 0, 6:
		if g.pressed {
			g.drag(x, y)
		} else if g.selected < 0 {
			h := g.hit(x, y)
			if h != g.hover {
				g.hover = h
				if h >= 0 {
					s.clinicClick(h, 0)
				}
			}
		}
	case 2, 3:
		if op == 3 && g.selected < 0 {
			old := g.selected
			g.begin(x, y)
			if g.selected >= 0 && g.selected != old {
				s.clinicClick(g.selected, 1)
			}
		}
		if g.pressed {
			j := g.selected
			g.sequence(clinicReturn(clinicModes[g.board][j], g.frame[j]), false)
		}
		g.hover = -1
	case 7:
		if g.pressed {
			g.rest()
			g.pending = 0
		}
		g.hover = -1
	}
	s.dirty = true
}
func (s *Session) playClinic() {
	g := &s.clinic
	g.update(time.Now())
	s.clinicAudio()
	s.vars[0] = int32(g.result)
	s.clinic = clinicGame{}
	s.leaveTimedGame()
}

var clinicLabels = [10][3][2]int{
	{{384, 325}, {347, 254}, {246, 399}}, {{315, 309}, {195, 378}, {337, 413}},
	{{115, 307}, {61, 230}, {305, 384}}, {{369, 375}, {309, 217}, {289, 291}},
	{{235, 429}, {148, 342}, {395, 305}}, {{330, 44}, {398, 214}, {446, 129}},
	{{458, 189}, {224, 359}, {494, 387}}, {{472, 102}, {394, 232}, {116, 330}},
	{{84, 170}, {221, 419}, {65, 293}}, {{429, 165}, {510, 261}, {398, 349}},
}

func (s *Session) clinicAudio() {
	g := &s.clinic
	for i := 0; i < g.sfxCount; i++ {
		if name := g.sfx[i]; name != "" {
			s.queue(1, name)
		}
		g.sfx[i] = ""
	}
	g.sfxCount = 0
	if g.effect != "" {
		s.queue(1, g.effect+".sed")
		g.effect = ""
	}
	if g.voice != "" {
		s.speak("", g.voice)
		g.voice = ""
	}
}
func (s *Session) drawClinic(now time.Time) {
	g := &s.clinic
	g.update(now)
	s.clinicAudio()
	if im := g.faces[g.face]; g.face > 0 && im != nil && g.table != nil {
		s.frame.Blend(im, g.table.fx, g.table.fy, 256)
	}
	for j, k := range g.frame {
		// 第零帧只提供命中掩码，叠到背景上会遮住原画。
		if k > 0 && k < len(g.frames[j]) {
			if im := g.frames[j][k]; im != nil {
				pt := clinicOrigins[g.board][j]
				s.frame.Blend(im, pt[0], pt[1], 256)
			}
		}
	}
	for i, v := range g.levels {
		y := g.y + i*32
		if g.barY[i] != 0 {
			y = g.barY[i]
		}
		trackX, trackY := g.x+3, y+1
		if g.trackAt[0] != 0 {
			trackX, trackY = g.trackAt[0], g.trackAt[1+i]
		}
		markX, markY := g.x-25, y-10
		if g.markAt[0] != 0 {
			markX, markY = g.markAt[0], g.markAt[1+i]
		}
		warning := 0
		if v >= 144 && g.tick%6 < 3 {
			warning = 1
		}
		if bg := g.track[warning]; bg != nil {
			s.frame.Blend(bg, trackX, trackY, 256)
		} else {
			s.frame.FillRect(g.x, y, 204, 15, 0xff172438)
		}
		highlight := 0
		if g.selected == i || g.hover == i {
			highlight = 1
		}
		if label := g.symbols[i][highlight]; label != nil {
			pt := clinicLabels[g.board][i]
			s.frame.Blend(label, pt[0], pt[1], 256)
		}
		if v == 0 {
			if im := g.marker[(g.tick/5)%2]; im != nil {
				s.frame.Blend(im, markX, markY, 256)
			}
		}
		x := g.x + min(180, v)
		if cursor := g.cursor[warning]; cursor != nil {
			s.frame.Blend(cursor, x, y, 256)
		} else {
			s.frame.FillRect(x, y, 10, 17, 0xff72deb8)
		}
	}
	if g.bar != nil {
		// 原表是竖向倒计时。裁掉已消耗的部分，不缩放剩余像素。
		h := min(g.bar.H, (clinicGoal-g.held)/1000)
		s.frame.BlitRect(g.bar, 0, 0, g.bar.W, h, 18, 33)
	} else {
		s.frame.FillRect(18, 33, 12, (clinicGoal-g.held)/1000, 0xff72deb8)
	}
	if !g.finished {
		s.next = now.Add(time.Second / 60)
	} else {
		s.next = time.Time{}
	}
}

var clinicSymbols = [...][3]int{
	{2, 13, 3}, {14, 7, 15}, {2, 16, 3}, {6, 14, 8}, {2, 17, 3},
	{3, 9, 18}, {2, 3, 3}, {3, 10, 11}, {19, 2, 3}, {7, 12, 4},
}

func (g *clinicGame) loadArt(s *Session, board int) {
	// 一局内的常规与高亮图各解码一次，倒计时每帧只更新裁剪矩形。
	load := s.miniSurface
	g.marker = [2]*gfx.Surface{load("g_h1"), load("g_h2")}
	if g.table != nil {
		for j, names := range g.table.names {
			for _, name := range names {
				g.frames[j] = append(g.frames[j], load(name))
			}
		}
		for j, name := range g.table.face {
			if name != "" {
				g.faces[j] = load(name)
			}
		}
	}
	g.bar = load("g_bar")
	g.track = [2]*gfx.Surface{load("g_w"), load("g_w_f")}
	g.cursor = [2]*gfx.Surface{load("g_p"), load("g_p_f")}
	for j, id := range clinicSymbols[board] {
		name := fmt.Sprintf("g_s%d", id)
		g.symbols[j] = [2]*gfx.Surface{load(name), load(name + "on")}
	}
}
