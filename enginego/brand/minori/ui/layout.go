// Package ui 移植 Minori 引擎的设置页界面逻辑：画布探测、布局族、舞台缩放、
// 800x600 经典界面坐标、控件热区与滑杆换算、设置页状态机。
//
// 本包只依赖标准库与 brand/minori 的 state（设置）和 text（文本框）包，
// 不含字形栅格化、音频播放和窗口平台代码；资源与设置文件路径一律由调用方传入。
package ui

import "kizuna/enginego/brand/minori/text"

// CanvasProbes 是依次读取的整屏界面图，第一张存在的图决定画布尺寸。
// 新增候选只能接在末尾：已支持作品靠靠前的几张识别，顺序不能变。
var CanvasProbes = []string{
	"topMenu0.png",
	"topMenu1.png",
	"topmenu/TopMenuA.png",
	"topmenu/topMenuMemories.png",
	"topmenu/topmenu.png",
	"topmenu.png",
	"configBase.png",
}

// DetectCanvas 用 sizeOf 查询候选图的尺寸，返回第一张存在且在合理范围内的
// 画布大小。sizeOf 返回 ok=false 表示图不存在。
//
// 与 Rust 版一致：只看第一张存在的图；它的尺寸超出 640..=3840 x 480..=2160
// 时直接判定失败，不会继续尝试后面的候选，避免后接候选改写已支持作品的尺寸。
func DetectCanvas(sizeOf func(name string) (width, height uint32, ok bool)) ([2]uint32, bool) {
	for _, name := range CanvasProbes {
		w, h, ok := sizeOf(name)
		if !ok {
			continue
		}
		if w >= 640 && w <= 3840 && h >= 480 && h <= 2160 {
			return [2]uint32{w, h}, true
		}
		return [2]uint32{}, false
	}
	return [2]uint32{}, false
}

// UiFamily 是设置页的布局族。
type UiFamily int

const (
	// UiFamilyStandard 是 eden 的 1024x640 界面；其它未识别尺寸也沿用。
	UiFamilyStandard UiFamily = iota
	// UiFamilyHd 是 1280x720。
	UiFamilyHd
	// UiFamilyClassic 是 800x600 的早期界面（素材同设计，位置不同）。
	UiFamilyClassic
)

// UiFamilyOf 按画布尺寸判定布局族。edenUI 表示已确认是 eden 的界面，
// 此时固定标准布局；否则宽 >=1200 视为 HD，正好 800x600 视为 Classic。
func UiFamilyOf(edenUI bool, logicalW, logicalH float32) UiFamily {
	if edenUI {
		return UiFamilyStandard
	}
	if logicalW >= 1200 {
		return UiFamilyHd
	}
	if absF32(logicalW-800) < 1 && absF32(logicalH-600) < 1 {
		return UiFamilyClassic
	}
	return UiFamilyStandard
}

// 宿主自绘的回退界面按 1024x640 排版。
const (
	StageW float32 = 1024
	StageH float32 = 640
)

// Stage 是宿主回退界面的等比缩放与居中偏移：画布更小时整体缩小居中。
type Stage struct {
	Scale float32
	DX    float32
	DY    float32
}

// StageForCanvas 返回画布对应的缩放；画布不小于排版区（缩放 >=0.999）时
// 第二个返回值为 false，表示按原尺寸摆放。
func StageForCanvas(logicalW, logicalH float32) (Stage, bool) {
	scale := minF32(logicalW/StageW, logicalH/StageH)
	if scale < 0.999 {
		return Stage{
			Scale: scale,
			DX:    (logicalW - StageW*scale) * 0.5,
			DY:    (logicalH - StageH*scale) * 0.5,
		}, true
	}
	return Stage{}, false
}

// ToStage 把画布坐标换算成排版坐标（指针输入用）。
func (s Stage) ToStage(x, y float32) (float32, float32) {
	return (x - s.DX) / s.Scale, (y - s.DY) / s.Scale
}

// Place 把排版矩形 [x, y, w, h] 换算成画布矩形。
func (s Stage) Place(rect [4]float32) [4]float32 {
	return [4]float32{
		s.DX + rect[0]*s.Scale,
		s.DY + rect[1]*s.Scale,
		rect[2] * s.Scale,
		rect[3] * s.Scale,
	}
}

// TitleHitClassic 是 800x600 标题底图 topmenu*.png 自带的菜单文字热区：
// NewGame、LoadGame、System、Memories、(空)、Exit。
var TitleHitClassic = [6][4]float32{
	{680, 42, 800, 71},
	{680, 71, 800, 100},
	{680, 100, 800, 128},
	{680, 128, 800, 157},
	{0, 0, 0, 0},
	{680, 157, 800, 186},
}

// ClassicMessageBoxes 返回 800x600 的消息文字框 (正文框, 姓名框)。
// 姓名框可能为 nil（无姓名栏的模式）。
//
// 消息窗贴底，不同作品高度不同（183 或 247），文字按窗顶定位。
func ClassicMessageBoxes(mode int64, panelH float32) (text.TextBox, *text.TextBox) {
	at := func(oy float32, rect [4]float32) text.TextBox {
		return text.TextBox{OX: 0, OY: oy, Rect: rect}
	}
	switch mode {
	case 1:
		// 加高的消息窗上沿是一段透明渐变，文字相应下移。
		top := float32(39)
		if panelH >= 220 {
			top = 70
		}
		boxed := at(600-panelH, [4]float32{52, top, 748, panelH})
		name := boxed
		return boxed, &name
	case 2:
		name := at(0, [4]float32{24, 32, 104, 590})
		return at(0, [4]float32{104, 32, 776, 590}), &name
	case 4:
		return at(0, [4]float32{40, 32, 760, 590}), nil
	default:
		name := at(525, [4]float32{14, 5, 92, 75})
		return at(525, [4]float32{92, 5, 790, 75}), &name
	}
}

// ClassicFontArrows 是 800x600 设置页 FONT 区上下箭头（实心三角）内部
// 各取一块 8x8 的探测点。
var ClassicFontArrows = [2][2]uint32{{246, 437}, {246, 460}}

// HasFontArrows 判断 800x600 设置页底图上有没有字体切换箭头。
// 有的汉化底图把 FONT 区换成了别的内容（如 STAFF 名单），这时宿主不画
// 字体预览，也不响应箭头点击。
func HasFontArrows(rgba []byte, width, height uint32) bool {
	for _, p := range ClassicFontArrows {
		if !isSolidBlock(rgba, width, height, p[0], p[1], 8) {
			return false
		}
	}
	return true
}

// isSolidBlock 判断 (x, y) 起的 side x side 方块是否几乎全是亮色
// （文字笔画填不满）。
func isSolidBlock(rgba []byte, width, height, x, y, side uint32) bool {
	if uint64(x)+uint64(side) > uint64(width) || uint64(y)+uint64(side) > uint64(height) {
		return false
	}
	var bright uint32
	for py := y; py < y+side; py++ {
		for px := x; px < x+side; px++ {
			if pixelBright(rgba, width, px, py) {
				bright++
			}
		}
	}
	return uint64(bright)*10 >= uint64(side)*uint64(side)*9
}

// HasCheckbox 判断设置页底图 (x, y) 处（14x14 方框左上角）有没有勾选框。
//
// 勾选框是深底上的亮色细框，用亮像素分布区分「方框」和「实心块」：
// 外圈一圈亮像素足够多，中心区域几乎为空。各作品的角色语音个数不同，
// 调用方用它判断某一格是否真的存在开关。
func HasCheckbox(rgba []byte, width, height, x, y uint32) bool {
	const box uint32 = 14
	if x == 0 || y == 0 {
		return false
	}
	if uint64(x)+uint64(box) >= uint64(width) || uint64(y)+uint64(box) >= uint64(height) {
		return false
	}
	count := func(x0, y0, side uint32) uint32 {
		var n uint32
		for py := y0; py < y0+side; py++ {
			for px := x0; px < x0+side; px++ {
				if pixelBright(rgba, width, px, py) {
					n++
				}
			}
		}
		return n
	}
	return count(x-1, y-1, box+2) >= 24 && count(x+4, y+4, box-8) <= 4
}

// pixelBright 判断像素三通道之和是否超过中灰阈值；越界或数据不足时视为暗。
func pixelBright(rgba []byte, width, px, py uint32) bool {
	i := (uint64(py)*uint64(width) + uint64(px)) * 4
	if i+3 > uint64(len(rgba)) {
		return false
	}
	return uint32(rgba[i])+uint32(rgba[i+1])+uint32(rgba[i+2]) > 3*128
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func minF32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
