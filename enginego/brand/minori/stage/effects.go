package stage

import (
	"math"
	"strconv"
)

// FireflyParticle 是一只萤火虫粒子：七个控制点定义一条贝塞尔曲线。
type FireflyParticle struct {
	Points  [7][2]float64
	Texture int
	Age     int64
	Life    int64
	X       int32
	Y       int32
	Alpha   uint16
}

func newFireflyParticle(baseLife int64) FireflyParticle {
	p := FireflyParticle{Life: 1}
	p.reset(baseLife)
	return p
}

func (p *FireflyParticle) reset(baseLife int64) {
	if baseLife < 1 {
		baseLife = 1
	}
	for i := range p.Points {
		p.Points[i][0] = float64(sceneRand.next()%2048) - 512
		p.Points[i][1] = float64(sceneRand.next()%1280) - 320
	}
	p.Texture = int(sceneRand.next() % 3)
	p.Age = 0
	p.Alpha = 0
	p.Life = baseLife + int64(sceneRand.next()%uint32(baseLife)) - baseLife/2
	p.X = int32(p.Points[0][0])
	p.Y = int32(p.Points[0][1])
}

func (p *FireflyParticle) tick(elapsed int64) {
	p.Age += elapsed
	if p.Age < p.Life {
		p.setCurve(float64(p.Age) / float64(p.Life))
	} else {
		p.setCurve(1.0)
		previous := p.Life
		p.reset(previous)
	}
}

// 七阶伯恩斯坦系数（1,6,15,20,15,6,1）。
var fireflyBinomial = [7]float64{1, 6, 15, 20, 15, 6, 1}

func (p *FireflyParticle) setCurve(t float64) {
	var x, y float64
	for i, point := range p.Points {
		weight := fireflyBinomial[i] * powiF64(t, i) * powiF64(1-t, 6-i)
		x += weight * point[0]
		y += weight * point[1]
	}
	p.X = int32(math.Trunc(x))
	p.Y = int32(math.Trunc(y))
	switch {
	case t < 0.255:
		p.Alpha = uint16(clampF64(math.Trunc(t*1000), 0, 255))
	case t <= 0.755:
		p.Alpha = 255
	default:
		p.Alpha = uint16(clampF64(math.Trunc((1-t)*1000), 0, 255))
	}
}

// powiF64 对应 Rust f64::powi：重复乘法，避免 math.Pow 在边界上的舍入差异。
func powiF64(v float64, n int) float64 {
	result := 1.0
	for i := 0; i < n; i++ {
		result *= v
	}
	return result
}

func clampF64(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Firefly 是一组萤火虫粒子。
type Firefly struct {
	Prefix          string
	Particles       []FireflyParticle
	MaxCount        int
	BaseLife        int64
	Alpha           uint16
	FadingOut       bool
	fadeAccumulator uint32
	clock           uint32
	lastUpdate      uint32
	hasLastUpdate   bool
}

// NewFirefly 创建默认前缀 "Firefly" 的粒子组。
func NewFirefly(count, life int64) *Firefly {
	return NewFireflyWithPrefix("Firefly", count, life)
}

// NewFireflyWithPrefix 创建指定图片前缀的粒子组；数量夹到 0..256。
func NewFireflyWithPrefix(prefix string, count, life int64) *Firefly {
	if count < 0 {
		count = 0
	}
	if count > 256 {
		count = 256
	}
	baseLife := unsignedAbs64(life)
	if baseLife < 1 {
		baseLife = 1
	}
	// 与 Rust `unsigned_abs().max(1) as i64` 一致：i64::MIN 会回绕成负数。
	base := int64(baseLife)
	f := &Firefly{
		Prefix:    prefix,
		MaxCount:  int(count),
		BaseLife:  base,
		Particles: make([]FireflyParticle, 0, count),
	}
	for i := int64(0); i < count; i++ {
		f.Particles = append(f.Particles, newFireflyParticle(base))
	}
	return f
}

// ImageName 返回贴图对应的图片名（S/M/L 循环）。
func (f *Firefly) ImageName(texture int) string {
	suffix := "S.png"
	switch texture % 3 {
	case 1:
		suffix = "M.png"
	case 2:
		suffix = "L.png"
	}
	return f.Prefix + suffix
}

// Tick 前进一个 tick；返回 false 表示淡出结束、可以移除。
func (f *Firefly) Tick() bool {
	const drawInterval uint32 = 10
	f.clock++
	var elapsed uint32
	if !f.hasLastUpdate {
		elapsed = 1
	} else {
		last := f.lastUpdate
		if f.clock > last {
			elapsed = f.clock - last
		} else {
			elapsed = last - f.clock
		}
		if elapsed < drawInterval {
			return true
		}
		if elapsed > 20 {
			elapsed = drawInterval
		}
	}
	f.lastUpdate = f.clock
	f.hasLastUpdate = true
	if f.FadingOut {
		if f.Alpha >= 16 {
			f.Alpha -= 16
		} else {
			f.Alpha = 0
		}
		if f.Alpha == 0 {
			return false
		}
	} else {
		f.fadeAccumulator = satAddU32(f.fadeAccumulator, elapsed)
		step := uint16(f.fadeAccumulator >> 4)
		sum := satAddU16(f.Alpha, step)
		if sum > 256 {
			sum = 256
		}
		f.Alpha = sum
	}
	for i := range f.Particles {
		f.Particles[i].tick(int64(elapsed))
	}
	return true
}

// FireflyImages 是默认前缀的三张贴图名。
var FireflyImages = [3]string{"FireflyS.png", "FireflyM.png", "FireflyL.png"}

// SnowImages 是雪的三张贴图名。
var SnowImages = [3]string{"snowS.png", "snowM.png", "snowL.png"}

// SnowParticle 是一片雪花。
type SnowParticle struct {
	X       float32
	Y       float32
	VX      float32
	VY      float32
	Texture int
}

// SnowEffect 是一组雪花。
type SnowEffect struct {
	Particles []SnowParticle
	Alpha     uint16
	FadingOut bool
}

// NewSnowEffect 创建 count 片随机雪花。
func NewSnowEffect(count int) *SnowEffect {
	if count < 0 {
		count = 0
	}
	particles := make([]SnowParticle, 0, count)
	for i := 0; i < count; i++ {
		tex := int(sceneRand.next() % 3)
		particles = append(particles, SnowParticle{
			X:       float32(sceneRand.next()%1400) - 60,
			Y:       float32(sceneRand.next()%800) - 40,
			VX:      -0.35 - float32(sceneRand.next()%40)*0.015,
			VY:      0.7 + float32(tex)*0.45 + float32(sceneRand.next()%20)*0.02,
			Texture: tex,
		})
	}
	return &SnowEffect{Particles: particles}
}

// Tick 前进一帧；返回 false 表示淡出结束、可以移除。
func (s *SnowEffect) Tick() bool {
	if s.FadingOut {
		if s.Alpha >= 4 {
			s.Alpha -= 4
		} else {
			s.Alpha = 0
		}
		if s.Alpha == 0 {
			return false
		}
	} else {
		if s.Alpha > 255-4 {
			s.Alpha = 255
		} else {
			s.Alpha += 4
		}
	}
	for i := range s.Particles {
		p := &s.Particles[i]
		p.X += p.VX
		p.Y += p.VY
		if p.Y > 760 {
			p.Y = -24
			p.X = float32(sceneRand.next() % 1400)
		}
		if p.X < -40 {
			p.X = 1320
		}
	}
	return true
}

// BackgroundCrossFade 是背景循环交叉淡化：一串图片循环，每 interval 毫秒
// 提高 step 的 alpha，满 255 后切到下一张。缺图（`*` 或空）表示与舞台本身
// 交叉淡化。
type BackgroundCrossFade struct {
	files      []*string
	current    int
	alpha      uint16
	step       uint16
	intervalMS uint32
	elapsedMS  uint32
}

// CrossFadeLayer 是一次淡化中的一层：Name 为空表示该层是舞台本身。
type CrossFadeLayer struct {
	Name  string
	Alpha float32
	// Present 为 false 表示这一层没有图片，画的是舞台。
	Present bool
}

// ParseBackgroundCrossFade 解析 `.effect` 的图名列表、透明度步长与间隔；
// 参数非法返回 nil。
func ParseBackgroundCrossFade(list string, step, interval int64) *BackgroundCrossFade {
	parts := splitN(list, ':', 65)
	files := make([]*string, 0, len(parts))
	for _, name := range parts {
		if name == "*" {
			files = append(files, nil)
		} else {
			v := name
			files = append(files, &v)
		}
	}
	if len(files) < 2 || len(files) > 64 {
		return nil
	}
	any := false
	for _, f := range files {
		if f != nil {
			if *f == "" {
				return nil
			}
			any = true
		}
	}
	if !any || step <= 0 || interval <= 0 {
		return nil
	}
	if uint64(interval) > uint64(^uint32(0)) {
		return nil
	}
	step16 := step
	if step16 > 255 {
		step16 = 255
	}
	return &BackgroundCrossFade{
		files:      files,
		step:       uint16(step16),
		intervalMS: uint32(interval),
	}
}

// splitN 对应 Rust `str::split(c).take(n)`：最多返回 n 段，但末尾空段保留。
func splitN(s string, sep byte, n int) []string {
	out := make([]string, 0, n)
	start := 0
	for len(out) < n-1 {
		i := indexByteFrom(s, sep, start)
		if i < 0 {
			break
		}
		out = append(out, s[start:i])
		start = i + 1
	}
	out = append(out, s[start:])
	return out
}

func indexByteFrom(s string, b byte, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func (b *BackgroundCrossFade) tick() {
	b.elapsedMS = satAddU32(b.elapsedMS, 10)
	if b.elapsedMS < b.intervalMS {
		return
	}
	b.elapsedMS = 0
	b.alpha += b.step
	if b.alpha >= 255 {
		b.alpha = 0
		b.current = (b.current + 1) % len(b.files)
	}
}

// Layers 返回两层绘制（第一层是当前图，第二层是下一张图与淡化 alpha）。
func (b *BackgroundCrossFade) Layers() [2]CrossFadeLayer {
	next := b.files[(b.current+1)%len(b.files)]
	alpha := float32(b.alpha) / 255
	firstAlpha := float32(1)
	if next == nil {
		firstAlpha = 1 - alpha
	}
	var out [2]CrossFadeLayer
	if cur := b.files[b.current]; cur != nil {
		out[0] = CrossFadeLayer{Name: *cur, Alpha: firstAlpha, Present: true}
	} else {
		out[0] = CrossFadeLayer{Alpha: firstAlpha}
	}
	if next != nil {
		out[1] = CrossFadeLayer{Name: *next, Alpha: alpha, Present: true}
	}
	return out
}

// parseI32 是 Rust `str::parse::<i32>` 的 Go 等价物。
func parseI32(s string) (int32, bool) {
	v, err := strconv.ParseInt(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return int32(v), true
}
