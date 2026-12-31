package stage

import (
	"encoding/json"
	"math"
	"strings"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/imagefx"
)

// 画布尺寸：不同作品是 800x600 或 1024x640，由宿主启动时设置。
var (
	canvasW int32 = 1024
	canvasH int32 = 640
)

// SetCanvas 设置游戏画布尺寸（最小 1）。
func SetCanvas(w, h int32) {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	canvasW, canvasH = w, h
}

// Canvas 返回当前画布尺寸。
func Canvas() (int32, int32) { return canvasW, canvasH }

// MsClock 用 VM 调度器频率累计毫秒，与渲染帧率无关。
type MsClock struct {
	Ticks uint64
}

// Advance 前进一个 tick，返回这一 tick 经过的毫秒数。
func (c *MsClock) Advance() int64 {
	before := int64(c.Ticks * 1000 / DefaultTPS)
	c.Ticks++
	return int64(c.Ticks*1000/DefaultTPS) - before
}

// ---------------------------------------------------------------- 取景框

const (
	// FinderFrame 是取景框的帧图名。
	FinderFrame = "finder.png"
	// FinderDigits 是数字图名（竖排 11 格）。
	FinderDigits = "finderNumber.png"
)

// FinderDigitCell 是数字图的格子尺寸（宽、高）。
var FinderDigitCell = [2]float32{30, 46}

// FinderDigitPos 是时、分十位、分个位、秒十位、秒个位的位置（ef first 0x5798a8）。
var FinderDigitPos = [5][2]float32{
	{597, 13}, {641, 13}, {672, 13}, {716, 13}, {747, 13},
}

// FinderBatteryRect 是电量图标的位置与尺寸（59x35，画在 (28,12)）。
var FinderBatteryRect = [4]float32{28, 12, 59, 35}

// FinderTimer 是 `.frame finder.png` 的计时 HUD。
//
// 原程序计时器以 10ms 为单位，`.set finderCounter = N` 把它设成 N*100，
// 之后随真实时间增长；显示秒数变化时写回局部变量 finderCounter
// （ef first 0x4b5860..0x4b6c4c）。存档键 frameParam 保存计时值。
type FinderTimer struct {
	// Centis 是计时值，单位 10ms。
	Centis int64
	clock  MsClock
	msRest int64
}

// SetSeconds 把计时设为 seconds 秒。
func (t *FinderTimer) SetSeconds(seconds int64) {
	t.Centis = satMulI64(seconds, 100)
	t.msRest = 0
}

func satMulI64(a, b int64) int64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a == minI64 && b == -1 || b == minI64 && a == -1 {
		return maxI64
	}
	p := a * b
	if p/b == a {
		return p
	}
	if (a > 0) == (b > 0) {
		return maxI64
	}
	return minI64
}

// Seconds 返回显示用的秒数（0..35999）。
func (t *FinderTimer) Seconds() int64 {
	s := t.Centis / 100
	if s < 0 {
		return 0
	}
	if s > 35_999 {
		return 35_999
	}
	return s
}

// Tick 前进一个 tick，返回显示的秒数是否变化。
func (t *FinderTimer) Tick() bool {
	before := t.Seconds()
	t.msRest += t.clock.Advance()
	t.Centis = satAddI64(t.Centis, t.msRest/10)
	t.msRest %= 10
	return t.Seconds() != before
}

// Digits 返回五位数字：时、分十位、分个位、秒十位、秒个位。
func (t *FinderTimer) Digits() [5]uint8 {
	s := t.Seconds()
	h, m, sec := s/3600, s%3600/60, s%60
	return [5]uint8{uint8(h), uint8(m / 10), uint8(m % 10), uint8(sec / 10), uint8(sec % 10)}
}

// Battery 返回电量图标名：超过 9 小时空、7 小时低、5 小时中，否则满。
func (t *FinderTimer) Battery() string {
	switch s := t.Seconds(); {
	case s > 32_400:
		return "batZero.png"
	case s > 25_200:
		return "batLow.png"
	case s > 18_000:
		return "batMid.png"
	default:
		return "batFull.png"
	}
}

// ---------------------------------------------------------------- .cutin

// CutinLayer 是 `.cutin` 插图层（ef - the latter tale，管理器在场景 +0x1668）。
//
// 图层 z=80100，比选项按钮（80000）和消息窗都高；不进存档。
//   - load：载入并缓存；载入失败不缓存（0x458403）。
//   - present：没缓存先载入，再显示（0x4585ba）；名字为空才隐藏。`*` 不会被
//     当成空名，它会被当作图名去载入，载入失败、查不到缓存，于是什么也不做，
//     上一张继续显示。
//   - release：正在显示的是这张就隐藏，然后从缓存删掉（0x4584f7）。
//   - releaseall：隐藏并清空缓存（0x458564）。
type CutinLayer struct {
	Cached []string
	Shown  string
}

// Load 尝试载入并缓存；exists 判断图片能否载入。
func (c *CutinLayer) Load(name string, exists func(string) bool) bool {
	if !exists(name) {
		return false
	}
	if c.Shown == name {
		c.Shown = ""
	}
	for _, n := range c.Cached {
		if n == name {
			return true
		}
	}
	c.Cached = append(c.Cached, name)
	return true
}

// Present 显示一张图（必要时先载入）。
func (c *CutinLayer) Present(name string, exists func(string) bool) {
	if name == "" {
		c.Shown = ""
		return
	}
	cached := false
	for _, n := range c.Cached {
		if n == name {
			cached = true
			break
		}
	}
	if !cached {
		c.Load(name, exists)
	}
	for _, n := range c.Cached {
		if n == name {
			c.Shown = name
			return
		}
	}
}

// Release 隐藏并移出缓存。
func (c *CutinLayer) Release(name string) {
	if c.Shown == name {
		c.Shown = ""
	}
	kept := c.Cached[:0]
	for _, n := range c.Cached {
		if n != name {
			kept = append(kept, n)
		}
	}
	c.Cached = kept
}

// ReleaseAll 隐藏并清空缓存。
func (c *CutinLayer) ReleaseAll() {
	c.Shown = ""
	c.Cached = nil
}

// ---------------------------------------------------------------- .effect Cutin

// EffectCutin 是 `.effect Cutin <图> <停留> <速度>`（ef first 0x50ea30 构造、
// 0x50e470 更新）。
//
// 图片垂直居中（max(0,(H-h)/2)），速度为正从左滑入、向右滑出，为负从右滑入、
// 向左滑出。初速 ±2 像素/次，每次乘以 |速度|/100（不大于 1 时取 1.5）。
// 滑到位后播放同名 `.wav`，停留时间（毫秒）小于 0 时等到 Fadeout 才滑出，
// 也可被下一个特效直接替换。
type EffectCutin struct {
	Image string
	W     int32
	H     int32
	Y     int32
	X     int32
	// Sound 是滑到位时该播放的音效（图名去掉扩展名加 `.wav`）。
	Sound *string

	fromLeft bool
	accel    float64
	vel      float64
	hold     int64
	state    uint8
	clock    MsClock
	pending  int64
}

// NewEffectCutin 创建横向滑入的插图层。
func NewEffectCutin(image string, w, h int32, hold, speed int64) *EffectCutin {
	cw, ch := Canvas()
	fromLeft := speed >= 0
	ratio := float64(unsignedAbs64(speed)) / 100
	accel := ratio
	if ratio <= 1 {
		accel = 1.5
	}
	stem := image
	if i := strings.LastIndexByte(image, '.'); i >= 0 {
		stem = image[:i]
	}
	sound := stem + ".wav"
	x := cw
	vel := -2.0
	if fromLeft {
		x = -w
		vel = 2.0
	}
	return &EffectCutin{
		Image:    image,
		W:        w,
		H:        h,
		Y:        maxInt32((ch-h)/2, 0),
		X:        x,
		fromLeft: fromLeft,
		accel:    accel,
		vel:      vel,
		hold:     hold,
		Sound:    &sound,
	}
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

// Finished 报告动画是否结束。
func (c *EffectCutin) Finished() bool { return c.state >= 3 }

// Fadeout 只在停留阶段生效：清掉停留时间即可，滑入和到位音效照常完成
// （0x50e6e0）。
func (c *EffectCutin) Fadeout() { c.hold = 0 }

func (c *EffectCutin) step() {
	c.X = satAddI32(c.X, f64ToI32(c.vel))
	c.vel *= c.accel
}

// Tick 前进一个 tick；返回这一刻需要播放的音效。
func (c *EffectCutin) Tick() (string, bool) {
	elapsed := c.clock.Advance()
	c.pending += elapsed
	// 原程序两次更新至少间隔 4ms。
	if c.pending < 4 {
		return "", false
	}
	elapsed = c.pending
	c.pending = 0
	var sound string
	haveSound := false
	switch c.state {
	case 0:
		c.step()
		arrived := c.X <= 0
		if c.fromLeft {
			arrived = c.X >= 0
		}
		if arrived {
			c.X = 0
			c.state = 1
			if c.Sound != nil {
				sound = *c.Sound
				haveSound = true
				c.Sound = nil
			}
		}
	case 1:
		if c.hold < 0 {
			return "", false
		}
		if c.hold > 0 {
			c.hold -= elapsed
			if c.hold > 0 {
				return "", false
			}
			c.hold = 0
		}
		c.X = 0
		if c.fromLeft {
			c.vel = 2
		} else {
			c.vel = -2
		}
		c.state = 2
		c.tickOut()
	case 2:
		c.tickOut()
	}
	return sound, haveSound
}

func (c *EffectCutin) tickOut() {
	c.step()
	gone := c.X <= -c.W
	if c.fromLeft {
		gone = c.X >= c.W
	}
	if gone {
		if c.fromLeft {
			c.X = c.W
		} else {
			c.X = -c.W
		}
		c.state = 3
	}
}

// ---------------------------------------------------------------- .effect Snow2*

// Snow2Tiers 是 Snow2 粒子贴图的后缀。
var Snow2Tiers = [3]string{"S.png", "M.png", "L.png"}

// Snow2Stamp 是拖尾模式下留在画布上的旧印记。
type Snow2Stamp struct {
	Tier  uint8
	X     int32
	Y     int32
	Alpha int32
}

// Snow2Particle 是一片 Snow2 雪花。
type Snow2Particle struct {
	Alive bool
	fx    int64
	fy    int64
	vx    int64
	vy    int64
	dir   bool
	Tier  uint8
	X     int32
	Y     int32
	Alpha int32
}

// Snow2Effect 是 `.effect Snow2|Snow2H|Snow2HR <前缀> <数量> <速度>`
// （ef first 0x50b540 / 0x5428e0 / 0x5424f0，更新 0x50b040）。
//
// 粒子图为 前缀S.png/前缀M.png/前缀L.png：
//   - Snow2 竖直下落，Snow2H 向右横飞，Snow2HR 是 Snow2H 上下左右镜像。
//   - 数量是目标粒子数：每帧最多新增一个（新粒子随机出现在画面内并从透明
//     渐显），减少时等粒子飞出画面再减。
//   - 速度的绝对值决定主方向速度 (|v|*256 + rand)/65536 像素/毫秒，负数
//     每帧清空画布，非负时画布不清空、每帧 alpha 减 0x30，留下拖尾。
//   - 同名、同前缀、同速度再次执行时只改数量。
type Snow2Effect struct {
	Prefix     string
	Horizontal bool
	Mirrored   bool
	Speed      int32
	Trails     bool
	Target     int32
	Particles  []Snow2Particle
	// Alpha 是全局淡入淡出 0..=256。
	Alpha  int32
	Fading bool
	Stamps []Snow2Stamp

	acc     int64
	clock   MsClock
	pending int64
}

// NewSnow2 创建 Snow2 效果；name 为 Snow2 / Snow2H / Snow2HR，其它返回 nil。
func NewSnow2(name, prefix string, count, speed int64) *Snow2Effect {
	var horizontal, mirrored bool
	switch name {
	case "Snow2":
	case "Snow2H":
		horizontal = true
	case "Snow2HR":
		horizontal = true
		mirrored = true
	default:
		return nil
	}
	s := unsignedAbs64(speed)
	if s > 1<<20 {
		s = 1 << 20
	}
	target := count
	if target < 0 {
		target = 0
	}
	if target > 2000 {
		target = 2000
	}
	return &Snow2Effect{
		Prefix:     prefix,
		Horizontal: horizontal,
		Mirrored:   mirrored,
		Speed:      int32(s),
		Trails:     speed >= 0,
		Target:     int32(target),
	}
}

// SameKind 报告两次效果是否属于同一类（只改数量）。
func (s *Snow2Effect) SameKind(other *Snow2Effect) bool {
	return s.Prefix == other.Prefix && s.Horizontal == other.Horizontal &&
		s.Mirrored == other.Mirrored && s.Speed == other.Speed && s.Trails == other.Trails
}

// Image 返回某一档的贴图名。
func (s *Snow2Effect) Image(tier uint8) string {
	if tier > 2 {
		tier = 2
	}
	return s.Prefix + Snow2Tiers[tier]
}

// Fadeout 开始淡出。
func (s *Snow2Effect) Fadeout() {
	if !s.Fading {
		s.Fading = true
		s.acc = 0
	}
}

func (s *Snow2Effect) spawn(edge bool) Snow2Particle {
	w, h := Canvas()
	sp := int64(s.Speed) << 8
	var x0, y0, vx, vy, main int64
	if s.Horizontal {
		x := int64(stageRand.next())
		if edge {
			x0 = -(x % 30)
		} else {
			x0 = x % int64(w+100)
		}
		y0 = int64(stageRand.next()) % int64(h+60)
		if sp > 0 {
			vy = int64(stageRand.next()) % sp
		}
		vx = sp + int64(stageRand.next())
		main = vx
	} else {
		x0 = int64(stageRand.next()) % int64(w+100)
		if edge {
			y0 = -(int64(stageRand.next()) % 30)
		} else {
			y0 = int64(stageRand.next()) % int64(h+60)
		}
		if sp > 0 {
			vx = int64(stageRand.next()) % sp
		}
		vy = sp + int64(stageRand.next())
		main = vy
	}
	dir := stageRand.next() > 0x3fff
	var tier uint8
	if main < sp+0x4000 {
		tier = 0
	} else if main >= sp+0x5555 {
		tier = 2
	} else {
		tier = 1
	}
	return Snow2Particle{
		Alive: true,
		fx:    x0 << 16,
		fy:    y0 << 16,
		vx:    vx,
		vy:    vy,
		dir:   dir,
		Tier:  tier,
		X:     int32(x0 - 50),
		Y:     int32(y0 - 50),
		Alpha: 255,
	}
}

func displayPos(v int64, offset int32) int32 {
	if v < 0 {
		return -offset - int32((-v)>>16)
	}
	return int32(v>>16) - offset
}

func (s *Snow2Effect) moveParticle(p *Snow2Particle, dt int64) {
	w, h := Canvas()
	if s.Horizontal {
		if p.dir {
			p.fy += p.vy * dt
		} else {
			p.fy -= p.vy * dt
		}
		p.fx += p.vx * dt
	} else {
		if p.dir {
			p.fx += p.vx * dt
		} else {
			p.fx -= p.vx * dt
		}
		p.fy += p.vy * dt
	}
	p.X = displayPos(p.fx, 50)
	p.Y = displayPos(p.fy, 30)
	out := p.Y >= h
	if s.Horizontal {
		out = p.X >= w
	}
	if out {
		p.Alive = false
	}
}

// Tick 前进一个 tick；返回 false 表示淡出结束、可以移除。
func (s *Snow2Effect) Tick() bool {
	s.pending += s.clock.Advance()
	// 原程序：与上次相隔不足一帧不更新，超过 20ms 按一帧算。
	if s.pending < 16 {
		return true
	}
	dt := s.pending
	s.pending = 0
	if dt > 20 {
		dt = 20
	}
	if s.Trails {
		for i := range s.Stamps {
			s.Stamps[i].Alpha -= 0x30
		}
		kept := s.Stamps[:0]
		for _, st := range s.Stamps {
			if st.Alpha > 0 {
				kept = append(kept, st)
			}
		}
		s.Stamps = kept
	}
	s.acc += dt
	step := int32(s.acc >> 4)
	if s.Fading {
		s.Alpha -= step
	} else {
		if s.Alpha+step > 256 {
			s.Alpha = 256
		} else {
			s.Alpha += step
		}
	}
	i := 0
	for i < len(s.Particles) {
		if !s.Particles[i].Alive {
			fresh := s.spawn(true)
			fresh.Alpha = 255
			s.Particles[i] = fresh
			i++
			continue
		}
		p := s.Particles[i]
		s.moveParticle(&p, dt)
		s.Particles[i] = p
		if int32(len(s.Particles)) > s.Target && !s.Particles[i].Alive {
			s.Particles = append(s.Particles[:i], s.Particles[i+1:]...)
			continue
		}
		if s.Particles[i].Alive && s.Particles[i].Alpha < 255 {
			grow := int32(s.acc >> 8)
			if grow < 1 {
				grow = 1
			}
			if s.Particles[i].Alpha+grow > 255 {
				s.Particles[i].Alpha = 255
			} else {
				s.Particles[i].Alpha += grow
			}
		}
		i++
	}
	if int32(len(s.Particles)) < s.Target {
		fresh := s.spawn(false)
		fresh.Alpha = 0
		s.Particles = append(s.Particles, fresh)
	}
	if s.Trails {
		for _, p := range s.Particles {
			if !p.Alive {
				continue
			}
			global := s.Alpha
			if global < 0 {
				global = 0
			}
			a := p.Alpha * global / 255
			if a > 0 {
				s.Stamps = append(s.Stamps, Snow2Stamp{Tier: p.Tier, X: p.X, Y: p.Y, Alpha: a})
			}
		}
	}
	return !(s.Fading && s.Alpha < 1)
}

// ---------------------------------------------------------------- 卷轴

// WalkScroll 是 `.effect WScroll2` / `.effect WScrollST` 的卷轴状态。
//
// 0x460ff0..0x461196（WScroll2）与 genesis 0x435d60..0x436660（WScrollST）：
// WScroll2 近景每 10ms 移动 speed/10 像素，远景速度为近景的 1/ratio（默认 5，
// 可由 wscroll2Ratio 覆盖）。WScroll2 摆动前景；WScrollST 可附带混合叠层
// （_sc/_ov/_ml/_ad）及匹配角色前缀的立绘上下摆动。
type WalkScroll struct {
	Near int64 `json:"near"`
	Far  int64 `json:"far"`

	Speed      int64   `json:"speed"`
	Period     int64   `json:"period"`
	Ratio      int64   `json:"ratio"`
	STMode     bool    `json:"st_mode"`
	BgFar      *string `json:"bg_far"`
	BgNear     *string `json:"bg_near"`
	Overlay    *string `json:"overlay"`
	CharPrefix *string `json:"char_prefix"`
	SwayTable  []int32 `json:"sway_table"`
	Moves      uint64  `json:"moves"`
	Elapsed    int64   `json:"elapsed"`
	Clock      MsClock `json:"-"`
}

// WalkScrollSaveKey 是宿主存档键，与原程序一致。
const WalkScrollSaveKey = "host_WalkScroll"

// NewWalkScroll 创建 WScroll2 状态（speed 夹到 i16）。
func NewWalkScroll(period, speed int64) *WalkScroll {
	return &WalkScroll{
		Speed:  clampI64(speed, -32768, 32767),
		Period: maxInt64(absI64(period), 1),
		Ratio:  5,
	}
}

func absI64(v int64) int64 {
	if v < 0 {
		if v == minI64 {
			return maxI64
		}
		return -v
	}
	return v
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func clampI64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// NewWalkScrollST 创建 WScrollST 状态。
//
// `.effect WScrollST <prefix>[,<char_prefix>[,<table_file>]] <period> <speed>`
// （genesis 0x436c10：speed 取负后每 10ms 移动 speed 像素，far = near / ratio）。
func NewWalkScrollST(prefix string, charPrefix, overlay *string, swayTable []int32, period, speed, ratio int64) *WalkScroll {
	trimmed := strings.TrimSpace(prefix)
	w := &WalkScroll{
		Speed:     clampI64(-speed, -32768, 32767),
		Period:    maxInt64(absI64(period), 1),
		Ratio:     maxInt64(ratio, 1),
		STMode:    true,
		Overlay:   overlay,
		SwayTable: swayTable,
	}
	if trimmed != "" && trimmed != "*" {
		far := trimmed + "_f.png"
		near := trimmed + "_n.png"
		w.BgFar = &far
		w.BgNear = &near
	}
	if charPrefix != nil && *charPrefix != "" && *charPrefix != "*" {
		v := *charPrefix
		w.CharPrefix = &v
	}
	return w
}

// ParseSwayTable 解析一行一个整数的摆动表（非法行忽略）。
func ParseSwayTable(data []byte) []int32 {
	lines := strings.Split(string(data), "\n")
	out := make([]int32, 0, len(lines))
	for _, line := range lines {
		v, ok := parseI32(strings.TrimSpace(line))
		if ok {
			out = append(out, v)
		}
	}
	return out
}

// Tick 前进一个 VM tick。
func (w *WalkScroll) Tick() {
	w.Elapsed += w.Clock.Advance()
	// WScroll2 (0x432231) 与 WScrollST (0x435d74) 都是“每 10ms 十分之一像素”。
	ticks := w.Elapsed / 10
	x := ticks * w.Speed / 10
	if w.STMode {
		w.Near = x
		w.Far = x / maxInt64(w.Ratio, 1)
		return
	}
	if absI64(x-w.Near) < 2 {
		return
	}
	w.Moves++
	w.Near = x
	if absI64(x-w.Far*w.Ratio) > w.Ratio {
		w.Far = x / w.Ratio
	}
}

// UVOffset 返回取样偏移：GENESIS 0x435dc1/0x435e21 移动目标，UV 反向。
func (w *WalkScroll) UVOffset(displacement int64) int64 {
	if w.STMode {
		return -displacement
	}
	return displacement
}

// SameMotion 报告两次卷轴的运动参数是否相同（用于转场后恢复）。
func (w *WalkScroll) SameMotion(other *WalkScroll) bool {
	if w.STMode != other.STMode || w.Speed != other.Speed || w.Period != other.Period || w.Ratio != other.Ratio {
		return false
	}
	if len(w.SwayTable) != len(other.SwayTable) {
		return false
	}
	for i := range w.SwayTable {
		if w.SwayTable[i] != other.SwayTable[i] {
			return false
		}
	}
	return true
}

// SetSync 更新速比与摆动表。
func (w *WalkScroll) SetSync(ratio int64, table []int32) {
	w.Ratio = maxInt64(ratio, 1)
	w.SwayTable = table
}

// ForegroundY 返回前景的纵向取样偏移。
//
// 0x432349 按显示帧索引；0x43256d 从底部裁剪。
func (w *WalkScroll) ForegroundY(excess float32, frame *int) float32 {
	if !w.STMode && len(w.SwayTable) > 0 && frame != nil {
		y := unsignedAbs32(w.SwayTable[*frame%len(w.SwayTable)])
		return maxF32(excess-float32(y), 0)
	}
	offset := truncF32(w.Sway() * excess)
	if w.STMode {
		return offset
	}
	return excess - offset
}

func maxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// Sway 返回 0..1 的摆动系数。
func (w *WalkScroll) Sway() float32 {
	var phase int64
	if w.STMode {
		phase = w.Near % w.Period
	} else {
		phase = int64(w.Moves % uint64(w.Period))
	}
	return float32(math.Abs(math.Sin(2 * math.Pi * float64(phase) / float64(w.Period))))
}

// SwayFrame 是摆动表插值用的“当前帧位置与总帧数”。
type SwayFrame struct {
	Pos   float64
	Count int
}

// CharSwayY 返回 WScrollST 角色立绘的垂直偏移（像素，向下为正）。
//
// GENESIS 0x436493..0x43659b：下一帧在索引表前按片段长度回绕；
// 缺少片段时每个周期用半个正弦波。
func (w *WalkScroll) CharSwayY(frame *SwayFrame, excess int32) float32 {
	if !w.STMode || excess <= 0 {
		return 0
	}
	n := len(w.SwayTable)
	if frame != nil && n > 0 && frame.Count > 0 {
		f := math.Floor(frame.Pos)
		i := 0
		if f > 0 {
			i = int(f) % frame.Count
		}
		a := float64(w.SwayTable[i%n])
		b := float64(w.SwayTable[((i+1)%frame.Count)%n])
		frac := frame.Pos - math.Trunc(frame.Pos)
		return float32(math.Trunc(a + (b-a)*frac))
	}
	phase := float64((w.Elapsed/10)%w.Period) / float64(w.Period)
	return float32(math.Trunc(math.Sin(math.Pi*phase) * float64(excess/2)))
}

// MatchesChar 报告图名是否匹配卷轴的角色前缀（忽略 ASCII 大小写）。
func (w *WalkScroll) MatchesChar(resource string) bool {
	if w.CharPrefix == nil {
		return false
	}
	prefix := *w.CharPrefix
	base := imagefx.BaseName(resource)
	tail := base
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		tail = base[i+1:]
	}
	if len(tail) < len(prefix) || !isCharBoundary(tail, len(prefix)) {
		return false
	}
	return equalFoldASCII(tail[:len(prefix)], prefix)
}

// isCharBoundary 对应 Rust str::is_char_boundary。
func isCharBoundary(s string, i int) bool {
	return i == 0 || i == len(s) || (i > 0 && i < len(s) && (s[i]&0xC0) != 0x80)
}

// RestoreWalkScroll 从宿主存档值恢复卷轴状态；数值不自洽时返回 false。
func RestoreWalkScroll(value string) (*WalkScroll, bool) {
	var w WalkScroll
	if err := json.Unmarshal([]byte(value), &w); err != nil {
		return nil, false
	}
	if w.Period <= 0 || w.Ratio <= 0 || w.Speed < -32768 || w.Speed > 32768 {
		return nil, false
	}
	if w.Elapsed < 0 || w.Elapsed > maxI64/65536 {
		return nil, false
	}
	elapsed := uint64(w.Elapsed)
	if unsignedAbs64(w.Near) > elapsed*32768 {
		return nil, false
	}
	if unsignedAbs64(w.Far) > elapsed*32768/uint64(w.Ratio) {
		return nil, false
	}
	w.Clock = MsClock{}
	return &w, true
}

// EncodeWalkScroll 把卷轴状态编码成宿主存档值（JSON）。
func EncodeWalkScroll(w *WalkScroll) (string, error) {
	b, err := json.Marshal(w)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ---------------------------------------------------------------- 前景旋转

// FgRotation 是 `.rotateFG` 的前景旋转状态。
//
// 两组坐标是源轴心与画面目标点。0x474a2d/0x42e4d4 将时钟拨到终点，
// 0x42ae51 在最后一帧固定到指定终角。
type FgRotation struct {
	Source  [2]float32
	Target  [2]float32
	Angle   float32
	Waiting bool

	start    float32
	end      float32
	sign     float32
	duration int64
	elapsed  int64
	clock    MsClock
}

// RotateCommand 处理 `.rotateFG start|set|wait|end`。
func RotateCommand(slot **FgRotation, r *format.Rotate) {
	if r == nil {
		return
	}
	args := r.Args
	switch {
	case r.Sub == "end" && len(args) == 0:
		if *slot != nil {
			(*slot).finish()
		}
	case r.Sub == "wait" && len(args) == 0:
		if *slot != nil {
			(*slot).Waiting = (*slot).elapsed < (*slot).duration
		}
	case (r.Sub == "start" && len(args) == 8) || (r.Sub == "set" && len(args) == 5):
		v := func(i int) float32 { return float32(args[i].ScriptInt(0)) }
		start := v(4) * float32(math.Pi) / 180
		timed := len(args) == 8
		var duration int64
		if timed {
			duration = args[7].ScriptInt(0)
			if duration < 0 {
				duration = 0
			}
		}
		end := start
		if timed {
			end = v(5) * float32(math.Pi) / 180
		}
		sign := float32(1)
		if timed && v(6) == 0 {
			sign = -1
		}
		angle := start
		if duration == 0 {
			angle = end
		}
		*slot = &FgRotation{
			Source:   [2]float32{v(0), v(1)},
			Target:   [2]float32{v(2), v(3)},
			Angle:    angle,
			start:    start,
			end:      end,
			sign:     sign,
			duration: duration,
			clock:    MsClock{},
		}
	}
}

func (r *FgRotation) finish() {
	r.elapsed = r.duration
	r.Angle = r.end
	r.Waiting = false
}

// Tick 前进一个 tick；skip 时直接到终点。
func (r *FgRotation) Tick(skip bool) {
	if r.elapsed >= r.duration {
		return
	}
	r.elapsed = satAddI64(r.elapsed, r.clock.Advance())
	if skip || r.elapsed >= r.duration {
		r.finish()
		return
	}
	diff := r.end - r.start
	if diff < 0 {
		diff = -diff
	}
	r.Angle = r.start + r.sign*diff*(float32(r.elapsed)/float32(r.duration))
}
