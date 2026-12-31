package runtime

// 本文件对应 builtin_dll/layer_snow.cpp：内建 snow.dll（雪）与 hana.dll（花瓣）
// 图层特效。粒子点是 512 项的环形缓冲，每帧按风向漂移、按正弦表左右摆动。

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"

	"kizuna/enginego/brand/onscripter/archive"
)

// 对应 builtin_layer.h 的 FURU_* 常量，后两个应是 2 的幂。
const (
	furuNumElements    = 3
	furuElementBufSize = 512
	furuAmpTableSize   = 256
)

// furuRateCoef 对应 FURU_RATE_COEF。
const furuRateCoef float32 = 0.2

// furuFallMult 对应 fall_mult：三种粒子的下落速度系数。
var furuFallMult = [furuNumElements]float32{0.9, 0.7, 0.6}

// furuBaseDispTable 对应原版静态的 base_disp_table：
// a = sin(rad) * (furuRateCoef * cos(rad) + 1)。
// 原版在首个 furu_init 时构建、最后一个图层析构时释放；表内容只读，
// Go 里在包初始化时建一次即可。
var furuBaseDispTable = func() [furuAmpTableSize]float32 {
	var table [furuAmpTableSize]float32
	for i := 0; i < furuAmpTableSize; i++ {
		// 先舍入到 float（对应 C++ 的 float rad），三角函数仍按 double 计算。
		rad := float64(float32(float64(i) * math.Pi * 2 / furuAmpTableSize))
		table[i] = float32(math.Sin(rad) * (float64(furuRateCoef)*math.Cos(rad) + 1))
	}
	return table
}()

// FuruOscPt 对应 FuruLayer::OscPt：一个粒子点加基础振荡相位。
type FuruOscPt struct {
	BaseAngle int
	Pt        struct{ X, Y, Type, Cell int }
}

// FuruElement 对应 FuruLayer::Element：一种粒子的精灵、振幅表与环形缓冲。
type FuruElement struct {
	Sprite    *Animation
	AmpTable  []int
	Points    []FuruOscPt // 环形缓冲，长度为 furuElementBufSize
	PStart    int
	PEnd      int
	FrameCnt  int
	FallSpeed int
}

// Init 对应 Element::init：只重置缓冲与计数，不动精灵。
func (el *FuruElement) Init() {
	if el.Points == nil {
		el.Points = make([]FuruOscPt, furuElementBufSize)
	}
	el.PStart, el.PEnd, el.FrameCnt = 0, 0, 0
}

// Clear 对应 Element::clear：连同精灵、振幅表和缓冲一起释放。
func (el *FuruElement) Clear() {
	el.Sprite = nil
	el.AmpTable = nil
	el.Points = nil
	el.PStart, el.PEnd, el.FrameCnt = 0, 0, 0
}

// SetSprite 对应 Element::setSprite。
func (el *FuruElement) SetSprite(anim *Animation) { el.Sprite = anim }

// FuruLayer 对应 builtin_layer.h 的 FuruLayer（snow.dll / hana.dll）。
type FuruLayer struct {
	Tumbling bool // true = hana（花瓣翻滚），false = snow（雪）

	// message 参数
	Interval     int // 1~10000：两颗新粒子之间的帧数
	FallVelocity int // 1~画面高：像素/帧
	Wind         int // -宽/2~宽/2：像素/帧
	Amplitude    int // 0~宽/2：摆动幅度
	Freq         int // 0~359 度/帧；validate 后换算成表下标
	Angle        int
	Paused       bool
	Halted       bool

	Elements [furuNumElements]FuruElement
	MaxSpW   int

	Initialized bool

	// 原版 message() 里的 ons 全局与 Layer 基类的成员。
	Engine     *Engine
	SpriteInfo []Animation
	Sprite     *Animation
	Width      int
	Height     int
	// Reader 只为对齐 Layer::reader 保留：读图统一走 Engine.LoadImage，
	// 它本身就从 Engine 的归档读者取文件。
	Reader archive.Reader
}

// NewFuruLayer 对应 FuruLayer::FuruLayer。
func NewFuruLayer(e *Engine, w, h int, animated bool, reader archive.Reader) Layer {
	f := &FuruLayer{
		Tumbling: animated,
		Engine:   e,
		Width:    w,
		Height:   h,
		Reader:   reader,
	}
	f.Interval, f.FallVelocity, f.Wind, f.Amplitude, f.Freq, f.Angle = 0, 0, 0, 0, 0, 0
	f.Paused, f.Halted = false, false
	f.MaxSpW = 0
	f.Initialized = false
	return f
}

// SetSpriteInfo 对应 Layer::setSpriteInfo。
func (f *FuruLayer) SetSpriteInfo(spriteInfo []Animation, sprite *Animation) {
	f.SpriteInfo = spriteInfo
	f.Sprite = sprite
}

// furuInit 对应 FuruLayer::furu_init。
func (f *FuruLayer) furuInit() {
	for i := 0; i < furuNumElements; i++ {
		f.Elements[i].Init()
	}
	f.Angle = 0
	f.Halted = false
	f.Paused = false
	// 原版在这里引用计数并构建 base_disp_table；Go 的表只读常驻。
	f.Initialized = true
}

// buildAmpTables 对应 FuruLayer::buildAmpTables：每种粒子的振幅依次乘 0.8。
func (f *FuruLayer) buildAmpTables() {
	var amp [furuNumElements]float32
	amp[0] = float32(f.Amplitude)
	for i := 1; i < furuNumElements; i++ {
		amp[i] = amp[i-1] * 0.8
	}
	for i := 0; i < furuNumElements; i++ {
		cur := &f.Elements[i]
		if cur.AmpTable == nil {
			cur.AmpTable = make([]int, furuAmpTableSize)
		}
		for j := 0; j < furuAmpTableSize; j++ {
			cur.AmpTable[j] = int(amp[i] * furuBaseDispTable[j])
		}
	}
}

// validateParams 对应 FuruLayer::validate_params。
func (f *FuruLayer) validateParams() {
	halfWx := f.Width / 2

	if f.Interval < 1 {
		f.Interval = 1
	} else if f.Interval > 10000 {
		f.Interval = 10000
	}
	if f.FallVelocity < 1 {
		f.FallVelocity = 1
	} else if f.FallVelocity > f.Height {
		f.FallVelocity = f.Height
	}
	for i := 0; i < furuNumElements; i++ {
		f.Elements[i].FallSpeed = int(furuFallMult[i] * float32(f.FallVelocity+1))
	}
	if f.Wind < -halfWx {
		f.Wind = -halfWx
	} else if f.Wind > halfWx {
		f.Wind = halfWx
	}
	if f.Amplitude < 0 {
		f.Amplitude = 0
	} else if f.Amplitude > halfWx {
		f.Amplitude = halfWx
	}
	if f.Amplitude != 0 {
		f.buildAmpTables()
	}
	if f.Freq < 0 {
		f.Freq = 0
	} else if f.Freq > 359 {
		f.Freq = 359
	}
	// 角度换算成表下标。
	f.Freq = f.Freq * furuAmpTableSize / 360
}

// furuParseInts 模拟 sscanf 的 "%d,%d,..."：按逗号切分并转换前 n 个整数。
// 原版按 sscanf 返回值判真假，畸形串会部分赋值；这里要求整段合法，
// 畸形输入整体忽略，避免半初始化状态。
func furuParseInts(s string, n int) ([]int, bool) {
	parts := strings.Split(s, ",")
	if len(parts) < n {
		return nil, false
	}
	out := make([]int, n)
	for i := 0; i < n; i++ {
		v, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

// furuParseNames 模拟 "%[^,],%[^,],%[^,]"：取前 n 个非空、不含逗号的字段。
func furuParseNames(s string, n int) ([]string, bool) {
	parts := strings.Split(s, ",")
	if len(parts) < n {
		return nil, false
	}
	out := make([]string, n)
	for i := 0; i < n; i++ {
		if parts[i] == "" { // %[^,] 至少要匹配一个字符
			return nil, false
		}
		out[i] = parts[i]
	}
	return out, true
}

// furuParseHanaFiles 模拟 "i|%[^,],%d,%[^,],%d,%[^,],%d"。
func furuParseHanaFiles(s string) (names []string, cells []int, ok bool) {
	parts := strings.Split(s, ",")
	if len(parts) < 2*furuNumElements {
		return nil, nil, false
	}
	names = make([]string, furuNumElements)
	cells = make([]int, furuNumElements)
	for i := 0; i < furuNumElements; i++ {
		names[i] = parts[i*2]
		if names[i] == "" {
			return nil, nil, false
		}
		v, err := strconv.Atoi(strings.TrimSpace(parts[i*2+1]))
		if err != nil {
			return nil, nil, false
		}
		cells[i] = v
	}
	return names, cells, true
}

// furuLoadImage 对应原版静态 loadImage：从工程归档读图并解码。
// ref_surface 在原版只提供像素格式；Go 端口固定 ARGB8888，直接忽略。
func furuLoadImage(e *Engine, fileName string, hasAlpha *bool) *Surface {
	if fileName == "" || e == nil {
		return nil
	}
	return e.LoadImage(fileName, hasAlpha, nil, nil)
}

// Message 对应 FuruLayer::message：处理 layermessage 的参数串。
func (f *FuruLayer) Message(message string, retInt *int) string {
	if retInt != nil {
		*retInt = 0
	}
	if f.Sprite == nil {
		return ""
	}

	switch {
	case strings.HasPrefix(message, "i|"):
		// 读入粒子图片
		f.MaxSpW = 0
		body := message[2:]
		if f.Tumbling {
			f.loadHana(body)
		} else {
			f.loadSnow(body)
		}
	case strings.HasPrefix(message, "s|"):
		// 设置参数
		if v, ok := furuParseInts(message[2:], 5); ok {
			f.Interval, f.FallVelocity = v[0], v[1]
			f.Wind, f.Amplitude, f.Freq = v[2], v[3], v[4]
			f.furuInit()
			f.validateParams()
		}
	case strings.HasPrefix(message, "t|"):
		// 调整参数
		if v, ok := furuParseInts(message[2:], 5); ok {
			f.Interval += v[0]
			f.FallVelocity += v[1]
			f.Wind += v[2]
			f.Amplitude += v[3]
			f.Freq += v[4]
			f.validateParams()
		}
	case message == "f":
		// 用粒子铺满屏幕
		f.fill()
	case message == "g":
		// 取参数（角度换算回 0~359 度）
		if retInt != nil {
			if f.Paused {
				*retInt = 1
			} else {
				*retInt = 0
			}
		}
		return fmt.Sprintf("s|%d,%d,%d,%d,%d", f.Interval, f.FallVelocity,
			f.Wind, f.Amplitude, f.Freq*360/furuAmpTableSize)
	case message == "h":
		// 停止产生新粒子
		f.Halted = true
	case message == "n":
		// 当前显示的粒子数
		total := 0
		for i := 0; i < furuNumElements; i++ {
			total += (f.Elements[i].PEnd - f.Elements[i].PStart + furuElementBufSize) % furuElementBufSize
		}
		if retInt != nil {
			*retInt = total
		}
	case message == "p":
		f.Paused = true
	case message == "r":
		f.Paused = false
	case message == "x":
		// 结束特效
		for i := 0; i < furuNumElements; i++ {
			f.Elements[i].Clear()
		}
		f.Initialized = false
	}
	return ""
}

// loadHana 对应 message() 里 tumbling 为真的 "i|" 分支（hana.dll）。
func (f *FuruLayer) loadHana(body string) {
	// "i|%d,%d,%d,%d,%d,%d"：引用已加载的 sprite_info。
	if v, ok := furuParseInts(body, 6); ok {
		for i := 0; i < furuNumElements; i++ {
			idx, cells := v[i*2], v[i*2+1]
			if idx < 0 || idx >= len(f.SpriteInfo) {
				continue // 原版越界读取；Go 里跳过
			}
			// 对应 new AnimationInfo(sprite_info[n])：Animation 是值结构体，
			// 复制后 Surface 等指针与原图共享；这里只读，不改共享位图。
			copied := f.SpriteInfo[idx]
			f.Elements[i].SetSprite(&copied)
			f.Elements[i].Sprite.NumOfCells = cells
			if f.Elements[i].Sprite.Pos.W > f.MaxSpW {
				f.MaxSpW = f.Elements[i].Sprite.Pos.W
			}
		}
		return
	}

	// "i|%120[^,],%d,..."：按文件名读图。
	names, cells, ok := furuParseHanaFiles(body)
	if !ok {
		return
	}
	for i := 0; i < furuNumElements; i++ {
		var hasAlpha bool
		img := furuLoadImage(f.Engine, names[i], &hasAlpha)
		anim := NewAnimation()
		n := cells[i]
		if n < 0 {
			n = 0 // 原版 new int[负数] 会抛异常
		}
		anim.NumOfCells = n
		anim.DurationList = make([]int, n)
		for j := n - 1; j >= 0; j-- {
			anim.DurationList[j] = 0
		}
		anim.LoopMode = 3 // 不参与逐帧动画
		anim.TransMode = TransTopLeft
		anim.FileName = names[i]
		anim.SetImage(anim.SetupImageAlpha(img, nil, hasAlpha))
		f.Elements[i].SetSprite(anim)
		if anim.Pos.W > f.MaxSpW {
			f.MaxSpW = anim.Pos.W
		}
	}
}

// loadSnow 对应 message() 里 tumbling 为假的 "i|" 分支（snow.dll）。
func (f *FuruLayer) loadSnow(body string) {
	// "i|%d,%d,%d"：引用已加载的 sprite_info。
	if v, ok := furuParseInts(body, 3); ok {
		for i := 0; i < furuNumElements; i++ {
			if v[i] < 0 || v[i] >= len(f.SpriteInfo) {
				continue // 原版越界读取；Go 里跳过
			}
			// 浅拷贝：共享的位图只读。
			copied := f.SpriteInfo[v[i]]
			f.Elements[i].SetSprite(&copied)
			if f.Elements[i].Sprite.Pos.W > f.MaxSpW {
				f.MaxSpW = f.Elements[i].Sprite.Pos.W
			}
		}
		return
	}

	// "i|%[^,],%[^,],%[^,]"：按文件名读图。
	names, ok := furuParseNames(body, furuNumElements)
	if !ok {
		return
	}
	for i := 0; i < furuNumElements; i++ {
		var hasAlpha bool
		img := furuLoadImage(f.Engine, names[i], &hasAlpha)
		anim := NewAnimation()
		anim.NumOfCells = 1
		if img != nil && len(img.Pix) > 0 {
			// 左上角像素去掉 alpha 后非黑：普通透明色；纯黑：加法混合。
			if img.Pix[0]&0x00ffffff > 0 {
				anim.TransMode = TransTopLeft
			} else {
				anim.TransMode = TransCopy
				anim.BlendingMode = BlendAdd
			}
		}
		anim.FileName = names[i]
		anim.SetImage(anim.SetupImageAlpha(img, nil, hasAlpha))
		f.Elements[i].SetSprite(anim)
		if anim.Pos.W > f.MaxSpW {
			f.MaxSpW = anim.Pos.W
		}
	}
}

// fill 对应 message() 的 "f"：从屏幕顶端向下铺满初始粒子。
func (f *FuruLayer) fill() {
	if !f.Initialized {
		return
	}
	virtW := f.Width + f.MaxSpW
	for j := 0; j < furuNumElements; j++ {
		cur := &f.Elements[j]
		if cur.Sprite == nil || cur.Points == nil {
			continue // 原版会解引用空指针
		}
		step := f.Interval * cur.FallSpeed
		if step <= 0 {
			continue // 原版会死循环
		}
		y := 0
		for y < f.Height {
			tmp := (cur.PEnd + 1) % furuElementBufSize
			if tmp != cur.PStart {
				// 每个粒子加一个点
				item := &cur.Points[cur.PEnd]
				if virtW > 0 {
					item.Pt.X = rand.Intn(virtW)
				} else {
					item.Pt.X = 0
				}
				item.Pt.Y = y
				item.Pt.Type = j
				if cur.Sprite.NumOfCells > 0 {
					item.Pt.Cell = rand.Intn(cur.Sprite.NumOfCells)
				} else {
					item.Pt.Cell = 0
				}
				item.BaseAngle = rand.Intn(furuAmpTableSize)
				cur.PEnd = tmp
			}
			y += step
		}
	}
}

// Update 对应 FuruLayer::update。
func (f *FuruLayer) Update() {
	if !f.Initialized || f.Paused {
		return
	}
	if f.Amplitude != 0 {
		f.Angle = (f.Angle - f.Freq + furuAmpTableSize) % furuAmpTableSize
	}
	virtW := f.Width + f.MaxSpW
	for j := 0; j < furuNumElements; j++ {
		cur := &f.Elements[j]
		if cur.Points == nil {
			continue
		}
		i := cur.PStart
		for i != cur.PEnd {
			pt := &cur.Points[i]
			if virtW > 0 {
				pt.Pt.X = (pt.Pt.X + f.Wind + virtW) % virtW
			}
			pt.Pt.Y += cur.FallSpeed
			if cur.Sprite != nil && cur.Sprite.NumOfCells > 0 {
				pt.Pt.Cell = (pt.Pt.Cell + 1) % cur.Sprite.NumOfCells
			}
			i = (i + 1) % furuElementBufSize
		}
		if !f.Halted {
			cur.FrameCnt--
			if cur.FrameCnt <= 0 {
				tmp := (cur.PEnd + 1) % furuElementBufSize
				cur.FrameCnt += f.Interval
				if tmp != cur.PStart && cur.Sprite != nil {
					// 新粒子从屏幕上方进入
					item := &cur.Points[cur.PEnd]
					if virtW > 0 {
						item.Pt.X = rand.Intn(virtW)
					} else {
						item.Pt.X = 0
					}
					item.Pt.Y = -cur.Sprite.Pos.H
					item.Pt.Type = j
					item.Pt.Cell = 0
					item.BaseAngle = rand.Intn(furuAmpTableSize)
					cur.PEnd = tmp
				}
			}
		}
		for cur.PStart != cur.PEnd && cur.Points[cur.PStart].Pt.Y >= f.Height {
			cur.PStart = (cur.PStart + 1) % furuElementBufSize
		}
	}
}

// Refresh 对应 FuruLayer::refresh：把环形缓冲里的粒子画到 surface 上。
func (f *FuruLayer) Refresh(surface *Surface, clip Rect) {
	if !f.Initialized || f.Engine == nil {
		return
	}
	virtW := f.Width + f.MaxSpW
	for j := 0; j < furuNumElements; j++ {
		cur := &f.Elements[j]
		if cur.Sprite == nil || cur.Points == nil {
			continue
		}
		cur.Sprite.Visible = true
		n := (cur.PEnd - cur.PStart + furuElementBufSize) % furuElementBufSize
		p := cur.PStart
		if f.Amplitude == 0 {
			// 没有振幅就不必算角度。
			for i := n; i > 0; i-- {
				curpt := &cur.Points[p]
				p = (p + 1) % furuElementBufSize
				cur.Sprite.CurrentCell = curpt.Pt.Cell
				if virtW > 0 {
					cur.Sprite.Pos.X = ((curpt.Pt.X + virtW) % virtW) - f.MaxSpW
				}
				cur.Sprite.Pos.Y = curpt.Pt.Y
				f.Engine.DrawTaggedSurface(surface, cur.Sprite, clip)
			}
		} else {
			for i := n; i > 0; i-- {
				curpt := &cur.Points[p]
				p = (p + 1) % furuElementBufSize
				dispAngle := (f.Angle + curpt.BaseAngle + furuAmpTableSize) % furuAmpTableSize
				amp := 0
				if cur.AmpTable != nil {
					amp = cur.AmpTable[dispAngle]
				}
				cur.Sprite.CurrentCell = curpt.Pt.Cell
				if virtW > 0 {
					cur.Sprite.Pos.X = ((curpt.Pt.X + amp + virtW) % virtW) - f.MaxSpW
				}
				cur.Sprite.Pos.Y = curpt.Pt.Y
				f.Engine.DrawTaggedSurface(surface, cur.Sprite, clip)
			}
		}
	}
}
