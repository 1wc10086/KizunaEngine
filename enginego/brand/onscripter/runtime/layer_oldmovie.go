package runtime

// 本文件对应 builtin_dll/layer_oldmovie.cpp：oldmovie.dll 的老电影滤镜
//（模糊、噪点、辉光、划痕、灰尘）。

import (
	"math"
	"math/rand"
	"strconv"
	"strings"
)

const (
	oldmvMaxNoise        = 8
	oldmvMaxGlow         = 25
	oldmvMaxDustCount    = 10
	oldmvMaxScratchCount = 6
)

// oldmvPt 对应 OldMovieLayer 里的 Pt。
type oldmvPt struct {
	x, y int
	typ  int
	cell int
}

// oldmvScratch 对应旧电影效果的划痕线。
type oldmvScratch struct {
	offs          int // 亮度偏移：64 偏亮，-64 偏暗，0 不画
	x1, x2        int // 线顶端、底端的横坐标
	dx            int // 每帧横移量
	time          int // 还要等几帧重新初始化
	width, height int
}

// 原版的静态全局状态（噪声屏、辉光屏、划痕）。
var (
	oldmvScratchCount int // 当前可见划痕数（原版只维护，不读取）
	oldmvScratches    [oldmvMaxScratchCount]oldmvScratch

	oldmvLayerCount          int // 对应 om_count
	oldmvNoiseSurface        [oldmvMaxNoise]*Surface
	oldmvGlowSurface         *Surface
	oldmvInitializedSurfaces bool
)

// setWindow 对应 Scratch::setwindow。
func (s *oldmvScratch) setWindow(w, h int) {
	s.width, s.height = w, h
	if s.time == 0 {
		// C++ 静态数组由构造函数初始化 time=1。
		s.time = 1
	}
}

// init 新建一条划痕。
func (s *oldmvScratch) init(level int) {
	// 上一条还可见就先减计数。
	if s.offs != 0 {
		oldmvScratchCount--
	}
	s.offs = 0

	// 每条划痕 3~9 帧后重新初始化。
	s.time = rand.Intn(7) + 3

	if rand.Intn(600) < level {
		oldmvScratchCount++
		if rand.Intn(2) != 0 {
			s.offs = 64
		} else {
			s.offs = -64
		}
		if s.width > 20 {
			s.x1 = rand.Intn(s.width-20) + 10
		} else {
			s.x1 = 10
		}
		s.dx = rand.Intn(12) - 6
		// 线的角度由移动速度决定。
		s.x2 = s.x1 - s.dx
	}
}

// update 每帧推进一次。
func (s *oldmvScratch) update(level int) {
	s.time--
	if s.time == 0 {
		s.init(level)
	} else if s.offs != 0 {
		s.x1 += s.dx
		s.x2 += s.dx
	}
}

// draw 每次刷新时画一条不带抗锯齿的线。
func (s *oldmvScratch) draw(surface *Surface, clip Rect) {
	// 不可见，或这条线不可能穿过更新区域时不画。
	if surface == nil || s.offs == 0 || s.x1 < clip.X || s.x2 < clip.X ||
		s.x1 >= clip.X+clip.W || s.x2 >= clip.X+clip.W {
		return
	}
	if s.width == 0 {
		return
	}

	dx := float64(s.x2-s.x1) / float64(s.width)
	realx := float64(s.x1)
	y := 0
	for y < clip.Y {
		// 跳过裁剪矩形上方的扫描线。
		y++
		realx += dx
	}
	for y < clip.Y+clip.H {
		lx := int(math.Floor(realx + 0.5))
		if lx >= clip.X && lx < clip.X+clip.W && y >= 0 && y < surface.H && lx >= 0 && lx < surface.W {
			idx := y*surface.W + lx
			c := surface.Pix[idx]
			// 原版只写回 B、G、R 三个字节，alpha 字节归零。
			c1 := int(c&0xff) + s.offs
			c2 := int((c>>8)&0xff) + s.offs
			c3 := int((c>>16)&0xff) + s.offs
			if c1 < 0 {
				c1 = 0
			} else if c1 > 255 {
				c1 = 255
			}
			if c2 < 0 {
				c2 = 0
			} else if c2 > 255 {
				c2 = 255
			}
			if c3 < 0 {
				c3 = 0
			} else if c3 > 255 {
				c3 = 255
			}
			surface.Pix[idx] = uint32(c1) | uint32(c2)<<8 | uint32(c3)<<16
		}
		y++
		realx += dx
	}
}

// OldMovieLayer 对应 OldMovieLayer。
type OldMovieLayer struct {
	// layermessage 参数
	blurLevel    int
	noiseLevel   int
	glowLevel    int
	scratchLevel int
	dustLevel    int
	dustSprite   *Animation
	dust         *Animation
	dustPts      []oldmvPt

	rx, ry int // 模糊用的第二份拷贝的偏移
	ns     int // 当前噪声屏

	gv  int // 当前辉光强度
	go_ int // 辉光增减方向（C++ 的 go 与关键字冲突，改名 go_）

	initialized bool

	engine     *Engine
	spriteInfo []Animation
	sprite     *Animation

	width, height int
}

// NewOldMovieLayer 对应 OldMovieLayer::OldMovieLayer。
func NewOldMovieLayer(e *Engine, w, h int) Layer {
	return &OldMovieLayer{engine: e, width: w, height: h}
}

// SetSpriteInfo 对应 Layer::setSpriteInfo。
func (l *OldMovieLayer) SetSpriteInfo(spriteInfo []Animation, sprite *Animation) {
	l.spriteInfo = spriteInfo
	l.sprite = sprite
}

// Close 对应析构函数：最后一个图层关闭时释放共享表面。
func (l *OldMovieLayer) Close() {
	if !l.initialized {
		return
	}
	oldmvLayerCount--
	if oldmvLayerCount == 0 {
		for i := range oldmvNoiseSurface {
			oldmvNoiseSurface[i] = nil
		}
		oldmvGlowSurface = nil
		oldmvInitializedSurfaces = false
	}
	l.initialized = false
	l.dust = nil
	l.dustPts = nil
}

// omInit 对应 OldMovieLayer::om_init。
func (l *OldMovieLayer) omInit() {
	if l.initialized {
		return
	}

	oldmvLayerCount++

	l.gv = 0
	l.go_ = 1
	l.rx, l.ry = 0, 0
	l.ns = 0

	if l.dustSprite != nil {
		// 把 dust_sprite 拷贝成 dust。
		dust := *l.dustSprite
		dust.Visible = true
		l.dust = &dust
	}
	l.dustPts = make([]oldmvPt, oldmvMaxDustCount)

	l.initialized = true

	// 已有的噪声/辉光表面和划痕不重新初始化。
	if oldmvInitializedSurfaces {
		return
	}

	for i := 0; i < oldmvMaxScratchCount; i++ {
		oldmvScratches[i].setWindow(l.width, l.height)
	}

	var allocAnim Animation

	// 生成随机噪声屏。
	for i := 0; i < oldmvMaxNoise; i++ {
		s := allocAnim.Alloc32BitSurface(l.width, l.height)
		for p := range s.Pix {
			rm := rand.Intn(l.noiseLevel+1) * 2
			s.Pix[p] = uint32(rm<<16 | rm<<8 | rm)
		}
		oldmvNoiseSurface[i] = s
	}

	// 生成用于辉光效果的实心灰阶扫描线。
	glow := allocAnim.Alloc32BitSurface(l.width, oldmvMaxGlow)
	for y := 0; y < oldmvMaxGlow; y++ {
		g := y*30/oldmvMaxGlow + 4
		glow.FillRect(Rect{X: 0, Y: y, W: l.width, H: 1}, ARGB(uint8(g), uint8(g), uint8(g), 0xff))
	}
	oldmvGlowSurface = glow

	oldmvInitializedSurfaces = true
}

// Update 对应 OldMovieLayer::update：每帧更新一次参数。
func (l *OldMovieLayer) Update() {
	if !l.initialized {
		return
	}

	lastX, lastY, lastN := l.rx, l.ry, l.ns
	// 随机生成模糊偏移和噪声屏；保证连续两帧不重复。
	if l.blurLevel > 0 {
		for {
			l.rx = rand.Intn(l.blurLevel+1) - 1
			l.ry = rand.Intn(l.blurLevel + 1)
			if l.rx != lastX || l.ry != lastY {
				break
			}
		}
	}
	for {
		l.ns = rand.Intn(oldmvMaxNoise)
		if l.ns != lastN {
			break
		}
	}

	// 推进辉光，到达上下限时反向。
	l.gv += l.go_
	if l.gv >= 5 {
		l.gv = 3
		l.go_ = -1
	}
	if l.gv < 0 {
		l.gv = 1
		l.go_ = 1
	}

	// 更新划痕。
	for i := 0; i < oldmvMaxScratchCount; i++ {
		oldmvScratches[i].update(l.scratchLevel)
	}

	// 更新灰尘。
	if l.dust != nil && l.dust.NumOfCells > 0 {
		for i := 0; i < oldmvMaxDustCount && i < len(l.dustPts); i++ {
			l.dustPts[i].cell = rand.Intn(l.dust.NumOfCells)
			l.dustPts[i].x = rand.Intn(l.width+10) - 5
			l.dustPts[i].y = rand.Intn(l.height+10) - 5
		}
	}
}

// oldmvScanS 仿照 sscanf(message, "s|%d,%d,%d,%d,%d,%d")。
// vals 是按顺序成功读到的整数；matched 表示 C++ 的返回值非零
// （至少读到一个数，或第一个 %d 就遇到输入结束）。
func oldmvScanS(message string) (vals []int, matched bool) {
	if !strings.HasPrefix(message, "s|") {
		return nil, false
	}
	s := message[2:]
	for {
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\v' || s[i] == '\f') {
			i++
		}
		start := i
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		d := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == d {
			return vals, len(vals) > 0 || start >= len(s)
		}
		v, err := strconv.Atoi(s[start:i])
		if err != nil {
			return vals, len(vals) > 0
		}
		vals = append(vals, v)
		s = s[i:]
		if len(s) == 0 {
			return vals, true
		}
		if s[0] != ',' {
			return vals, true
		}
		s = s[1:]
	}
}

// Message 对应 OldMovieLayer::message：解析 layermessage 的参数。
func (l *OldMovieLayer) Message(message string, retInt *int) string {
	spriteNo := 0
	if retInt != nil {
		*retInt = 0
	}
	if l.spriteInfo == nil {
		return ""
	}

	vals, matched := oldmvScanS(message)
	fields := []*int{&l.blurLevel, &l.noiseLevel, &l.glowLevel, &l.scratchLevel, &l.dustLevel, &spriteNo}
	for i := 0; i < len(vals) && i < len(fields); i++ {
		*fields[i] = vals[i]
	}
	if matched {
		if l.blurLevel < 0 {
			l.blurLevel = 0
		} else if l.blurLevel > 3 {
			l.blurLevel = 3
		}
		if l.noiseLevel < 0 {
			l.noiseLevel = 0
		} else if l.noiseLevel > 24 {
			l.noiseLevel = 24
		}
		if l.glowLevel < 0 {
			l.glowLevel = 0
		} else if l.glowLevel > 24 {
			l.glowLevel = 24
		}
		if l.scratchLevel < 0 {
			l.scratchLevel = 0
		} else if l.scratchLevel > 400 {
			l.scratchLevel = 400
		}
		if l.dustLevel < 0 {
			l.dustLevel = 0
		} else if l.dustLevel > 400 {
			l.dustLevel = 400
		}
		if spriteNo >= 0 && spriteNo < MaxSpriteNum && spriteNo < len(l.spriteInfo) {
			l.dustSprite = &l.spriteInfo[spriteNo]
		}
		l.omInit()
	}
	return ""
}

// oldmvMean 对应 imageFilterMean：逐字节取平均（含 alpha）。
func oldmvMean(a, b uint32) uint32 {
	var out uint32
	for shift := uint(0); shift < 32; shift += 8 {
		v := (int(a>>shift&0xff) + int(b>>shift&0xff)) / 2
		out |= uint32(v) << shift
	}
	return out
}

// oldmvSubFrom 对应 imageFilterSubFrom：逐字节相减，下限 0。
func oldmvSubFrom(dst, src uint32) uint32 {
	var out uint32
	for shift := uint(0); shift < 32; shift += 8 {
		v := int(dst>>shift&0xff) - int(src>>shift&0xff)
		if v < 0 {
			v = 0
		}
		out |= uint32(v) << shift
	}
	return out
}

// oldmvAddTo 对应 imageFilterAddTo：逐字节相加，上限 255。
func oldmvAddTo(dst, src uint32) uint32 {
	var out uint32
	for shift := uint(0); shift < 32; shift += 8 {
		v := int(dst>>shift&0xff) + int(src>>shift&0xff)
		if v > 255 {
			v = 255
		}
		out |= uint32(v) << shift
	}
	return out
}

// oldmvBlurOnSurface 对应 BlurOnSurface：把偏移过的两份源图平均后写入 dst。
func oldmvBlurOnSurface(src, dst *Surface, clip Rect, rx, ry, width int) {
	if src == nil || dst == nil {
		return
	}

	// 计算裁剪边界，避免读到源图之外。
	srcx := clip.X - rx
	srcy := clip.Y - ry
	length := clip.W
	if srcx+clip.W > width {
		length = width - srcx
	}
	rows := clip.H
	skip := 0
	if srcy < 0 {
		skip = -srcy
	}
	rows -= skip
	if rows < 0 {
		rows = 0
	}

	// 垂直偏移为正时，第一份拷贝从 (x,-1) 开始，跳过第一行避免越界。
	for i := 0; i < rows; i++ {
		r1 := srcy + skip + i
		r2 := clip.Y + skip + i
		for j := 0; j < length; j++ {
			// 原版按连续内存寻址；这里用扁平下标，越界时夹到两端。
			i1 := r1*src.W + srcx + j
			i2 := r2*src.W + clip.X + j
			id := r2*dst.W + clip.X + j
			if i1 < 0 {
				i1 = 0
			} else if i1 >= len(src.Pix) {
				i1 = len(src.Pix) - 1
			}
			if i2 < 0 || i2 >= len(src.Pix) || id < 0 || id >= len(dst.Pix) {
				continue
			}
			dst.Pix[id] = oldmvMean(src.Pix[i1], src.Pix[i2])
		}
	}

	// 水平偏移为 -1 时最右一列没写，直接从源图拷贝。
	if rx != 0 && clip.X+clip.W >= width {
		for k := 0; k < clip.H; k++ {
			y := clip.Y + k
			if y < 0 || y >= src.H || y >= dst.H || width-1 < 0 || width-1 >= src.W || width-1 >= dst.W {
				continue
			}
			dst.Pix[y*dst.W+width-1] = src.Pix[y*src.W+width-1]
		}
	}

	// 跳过的第一行同样从源图直接拷贝。
	if skip > 0 {
		dst.CopyFrom(src, Rect{X: clip.X, Y: clip.Y, W: clip.W, H: skip}, clip.X, clip.Y)
	}
}

// Refresh 对应 OldMovieLayer::refresh：按上次 Update 的参数把特效画到画布上。
func (l *OldMovieLayer) Refresh(surface *Surface, clip Rect) {
	if !l.initialized || surface == nil {
		return
	}

	// 模糊背景：没有偏移时直接拷贝；有偏移时与偏移过的版本取平均。
	if l.rx != 0 || l.ry != 0 {
		if l.sprite != nil && l.sprite.ImageSurface != nil {
			l.sprite.ImageSurface.CopyFrom(surface, clip, clip.X, clip.Y)
			oldmvBlurOnSurface(l.sprite.ImageSurface, surface, clip, l.rx, l.ry, l.width)
		}
	}

	gRow := l.gv * l.glowLevel / 4
	var noise *Surface
	if l.ns >= 0 && l.ns < len(oldmvNoiseSurface) {
		noise = oldmvNoiseSurface[l.ns]
	}
	glow := oldmvGlowSurface

	full := clip.X == 0 && clip.Y == 0 && clip.W == l.width && clip.H == l.height
	if full {
		// 整个裁剪区就是屏幕时，噪点一次处理完。
		if l.noiseLevel > 0 && noise != nil {
			n := len(surface.Pix)
			if len(noise.Pix) < n {
				n = len(noise.Pix)
			}
			for i := 0; i < n; i++ {
				surface.Pix[i] = oldmvSubFrom(surface.Pix[i], noise.Pix[i])
			}
		}
		// 辉光每个等级只有一条扫描线，所以只能逐行叠加。
		if l.glowLevel > 0 && glow != nil {
			for y := 0; y < l.height && y < surface.H; y++ {
				srow := y * surface.W
				grow := gRow * glow.W
				for x := 0; x < l.width && x < surface.W && srow+x < len(surface.Pix) && grow+x < len(glow.Pix); x++ {
					surface.Pix[srow+x] = oldmvAddTo(surface.Pix[srow+x], glow.Pix[grow+x])
				}
			}
		}
	} else {
		// 否则逐行处理。
		if l.noiseLevel > 0 && noise != nil {
			for i := 0; i < clip.H; i++ {
				y := clip.Y + i
				if y < 0 || y >= surface.H || y >= noise.H {
					continue
				}
				for j := 0; j < clip.W; j++ {
					x := clip.X + j
					if x < 0 || x >= surface.W || x >= noise.W {
						continue
					}
					idx := y*surface.W + x
					surface.Pix[idx] = oldmvSubFrom(surface.Pix[idx], noise.Pix[y*noise.W+x])
				}
			}
		}
		if l.glowLevel > 0 && glow != nil {
			for i := 0; i < clip.H; i++ {
				y := clip.Y + i
				if y < 0 || y >= surface.H {
					continue
				}
				for j := 0; j < clip.W; j++ {
					x := clip.X + j
					if x < 0 || x >= surface.W {
						continue
					}
					// 原版辉光指针从行首开始，不随 clip.x 偏移。
					gi := gRow*glow.W + j
					if gi < 0 || gi >= len(glow.Pix) {
						continue
					}
					idx := y*surface.W + x
					surface.Pix[idx] = oldmvAddTo(surface.Pix[idx], glow.Pix[gi])
				}
			}
		}
	}

	// 加划痕。
	if l.scratchLevel > 0 {
		for i := 0; i < oldmvMaxScratchCount; i++ {
			oldmvScratches[i].draw(surface, clip)
		}
	}

	// 加灰尘。
	if l.dust != nil && l.dustLevel > 0 && l.engine != nil {
		for i := 0; i < oldmvMaxDustCount && i < len(l.dustPts); i++ {
			if rand.Intn(1024) < l.dustLevel {
				l.dust.CurrentCell = l.dustPts[i].cell
				l.dust.Pos.X = l.dustPts[i].x
				l.dust.Pos.Y = l.dustPts[i].y
				l.engine.DrawTaggedSurface(surface, l.dust, clip)
			}
		}
	}
}
