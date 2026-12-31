// scene_cvns.go：CVNS 场景状态机，对应 Rust render/scene/cvns.rs（cvns-20090203 模型）。
//
// 实现范围：128 个图像缓冲（每缓冲 16 层 + 遮罩）、1536 槽精灵表（图像/视频/纯色矩形）、
// 精灵动画帧与 6 条播放列表、移动补间（直线/极坐标/曲线）、帘幕、屏幕淡变、遮罩过渡、
// 地震，以及 handle_image / handle / wait 三组系统命令的完整参数布局与状态字语义。
//
// 与其它 Go 文件的边界：
//   - 不实现 render/scene_render/cvns.rs 的 GPU Layer 模型，也不产出 DrawList；
//     0x45a / 0x589 需要的抓屏由本文件内的软件光栅化直接写 RGBA 位图（见文件末），
//     其余命令只维护中间状态。
//   - 所有包级符号加 cvnsScene 前缀，避免与 scene.go / dispatch_scene.go 中已有的
//     cvnsSprite、cvnsSceneArgCount 等概念重名；类型方法名只在本类型内生效。
//   - CVNS 状态按会话挂在包级 side table（cvnsSceneStates）上：本文件不允许改
//     session.go 的 Session 结构，只能这样附着；访问点集中在 (*Session).cvnsScene()，
//     将来 Session 加上字段时只需改这一处。
package session

import (
	"fmt"
	"math"
	"sort"

	"kizuna/enginego/brand/cmvs/format"
)

// ---------------- 常量 ----------------

// 与 Rust cvns.rs 顶部的表容量常量一一对应。
const (
	cvnsSceneImages           = 128   // CVNS_IMAGES
	cvnsSceneLayers           = 16    // CVNS_LAYERS
	cvnsSceneSprites          = 1536  // CVNS_SPRITES
	cvnsSceneAnimFrames       = 64    // CVNS_ANIM_FRAMES
	cvnsScenePlaylists        = 6     // CVNS_PLAYLISTS
	cvnsSceneZBuckets         = 128   // CVNS_Z_BUCKETS
	cvnsSceneCurtainTileLimit = 65536 // CVNS_CURTAIN_TILE_LIMIT
	// Rust crate 的 MAX_PAYLOAD：CVNS 图像缓冲/屏幕面超过 64MiB 即拒绝。
	cvnsSceneMaxPayload = 64 << 20
)

// ---------------- 整数/浮点辅助 ----------------
//
// Rust 的 as 转换对浮点→整数是饱和的，Go 的转换是平台相关的；这里统一走
// cvnsSceneFloatToInt32 保持同样的饱和语义（NaN → 0）。

func cvnsSceneFloatToInt32(f float64) int32 {
	if math.IsNaN(f) {
		return 0
	}
	if f >= math.MaxInt32 {
		return math.MaxInt32
	}
	if f <= math.MinInt32 {
		return math.MinInt32
	}
	return int32(f)
}

func cvnsSceneClampInt32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cvnsSceneClampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cvnsSceneSatAdd32(a, b int32) int32 {
	return int32(cvnsSceneClampInt64(int64(a)+int64(b), math.MinInt32, math.MaxInt32))
}

func cvnsSceneSatSub32(a, b int32) int32 {
	return int32(cvnsSceneClampInt64(int64(a)-int64(b), math.MinInt32, math.MaxInt32))
}

func cvnsSceneSatMul32(a, b int32) int32 {
	return int32(cvnsSceneClampInt64(int64(a)*int64(b), math.MinInt32, math.MaxInt32))
}

func cvnsSceneSatAddU32(a, b uint32) uint32 {
	v := uint64(a) + uint64(b)
	if v > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(v)
}

func cvnsSceneSatSubU32(a, b uint32) uint32 {
	if b > a {
		return 0
	}
	return a - b
}

func cvnsSceneSatMulU32(a, b uint32) uint32 {
	v := uint64(a) * uint64(b)
	if v > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(v)
}

func cvnsSceneMaxU32(a, b uint32) uint32 {
	if a > b {
		return a
	}
	return b
}

func cvnsSceneMinU32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

func cvnsSceneMax32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func cvnsSceneMin32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func cvnsSceneMax64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func cvnsSceneMin64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// cvnsSceneWrappingAbs32 对应 i32::wrapping_abs：MinInt32 取反仍是 MinInt32。
func cvnsSceneWrappingAbs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// cvnsSceneAbs64 是 i64 的无回绕绝对值（MinInt32 扩到 i64 后也能正确取正）。
func cvnsSceneAbs64(v int64) uint64 {
	if v < 0 {
		return uint64(-v)
	}
	return uint64(v)
}

// cvnsSceneRemEuclid 对应 i32::rem_euclid（调用方保证 b > 0）。
func cvnsSceneRemEuclid(a, b int32) int32 {
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

// cvnsSceneDivCeil 对应 u32::div_ceil。
func cvnsSceneDivCeil(a, b uint32) uint32 {
	if b == 0 {
		return 0
	}
	return (a + b - 1) / b
}

// ---------------- 颜色 ----------------

// 对应 Rust unpack_rgb / pack_rgb：u32 0x00RRGGBB 与 [r,g,b] 互换。
func cvnsSceneUnpackRGB(color uint32) [3]byte {
	return [3]byte{byte((color >> 16) & 0xff), byte((color >> 8) & 0xff), byte(color & 0xff)}
}

func cvnsScenePackRGB(r, g, b byte) uint32 {
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// ---------------- 图像缓冲 ----------------
//
// Rust 用 RgbaImage（不可变共享）。Go 侧直接用 format.Image；所有像素变换都
// 分配新缓冲再整体替换，绝不在共享缓冲上原地改，这样浅拷贝（0x45d 克隆缓冲）
// 与 Rust 的 Clone 语义在可观察行为上一致。

// cvnsSceneNewImage 对应 RgbaImage::new 的校验：非零尺寸、长度精确、64MiB 上限。
func cvnsSceneNewImage(width, height uint32, pixels []byte) (*format.Image, error) {
	if width == 0 || height == 0 {
		return nil, fmt.Errorf("cmvs: CVNS 图像尺寸为零 %dx%d", width, height)
	}
	size := uint64(width) * uint64(height) * 4
	if size > cvnsSceneMaxPayload || uint64(len(pixels)) != size {
		return nil, fmt.Errorf("cmvs: CVNS 图像缓冲尺寸非法 %dx%d (%d 字节)", width, height, len(pixels))
	}
	return &format.Image{W: int(width), H: int(height), RGBA: pixels}, nil
}

// cvnsSceneEmptyRGBA 对应 cvns.rs 的 empty_rgba：整幅填充不透明纯色。
func cvnsSceneEmptyRGBA(width, height uint32, color uint32) (*format.Image, error) {
	count := uint64(width) * uint64(height) * 4
	if count == 0 || count > cvnsSceneMaxPayload {
		return nil, fmt.Errorf("cmvs: CVNS image buffer exceeds size limit")
	}
	rgb := cvnsSceneUnpackRGB(color)
	pixels := make([]byte, count)
	for i := 0; i < len(pixels); i += 4 {
		pixels[i] = rgb[0]
		pixels[i+1] = rgb[1]
		pixels[i+2] = rgb[2]
		pixels[i+3] = 255
	}
	return cvnsSceneNewImage(width, height, pixels)
}

// cvnsSceneExtractMaskChannel 对应 extract_mask_channel：抽单通道作为 8 位遮罩强度。
func cvnsSceneExtractMaskChannel(image *format.Image, channel int) []byte {
	out := make([]byte, image.W*image.H)
	for i := range out {
		out[i] = image.RGBA[i*4+channel]
	}
	return out
}

// cvnsSceneImageLayer 对应 Rust CvnsImageLayer：图像缓冲的一层。
type cvnsSceneImageLayer struct {
	Name       []byte
	Part       []byte
	Frame      uint32
	HasFrame   bool
	FillColor  uint32
	HasFill    bool
	Captured   bool
	Pixels     *format.Image
	Filtered   *format.Image
	UseAlpha   bool
	DX, DY     int32
	FilterMode uint32
	FilterArg  int32
	Monochrome uint32 // 中性值 0x00ffffff
	HSLFrom    int32  // -1 表示未设置
	HSLTo      int32
	RGBMul     int32
}

// cvnsSceneNewImageLayer 对应 CvnsImageLayer::from_image 的默认字段。
func cvnsSceneNewImageLayer(name, part []byte, pixels *format.Image, dx, dy int32, useAlpha bool) *cvnsSceneImageLayer {
	return &cvnsSceneImageLayer{
		Name:       name,
		Part:       part,
		Pixels:     pixels,
		DX:         dx,
		DY:         dy,
		UseAlpha:   useAlpha,
		Monochrome: 0x00ffffff,
		HSLFrom:    -1,
		HSLTo:      -1,
		RGBMul:     -1,
	}
}

// activePixels：有滤镜结果时用滤镜结果，否则用原始像素。
func (l *cvnsSceneImageLayer) activePixels() *format.Image {
	if l.Filtered != nil {
		return l.Filtered
	}
	return l.Pixels
}

func (l *cvnsSceneImageLayer) width() uint32 {
	if l.Pixels == nil {
		return 0
	}
	return uint32(l.Pixels.W)
}

func (l *cvnsSceneImageLayer) height() uint32 {
	if l.Pixels == nil {
		return 0
	}
	return uint32(l.Pixels.H)
}

// cvnsSceneMaskLayer 对应 CvnsMaskLayer：单字节遮罩强度。
type cvnsSceneMaskLayer struct {
	Name   []byte
	Width  uint32
	Height uint32
	Data   []byte
}

// cvnsSceneMakeMask 对应 CvnsImageLayer::make_mask（sub_438ba0）：取蓝/索引通道。
func cvnsSceneMakeMask(name []byte, img *format.Image) *cvnsSceneMaskLayer {
	return &cvnsSceneMaskLayer{
		Name:   name,
		Width:  uint32(img.W),
		Height: uint32(img.H),
		Data:   cvnsSceneExtractMaskChannel(img, 2),
	}
}

// cvnsSceneImageBuffer 对应 CvnsImageBuffer：一个图像槽（最多 16 层）。
type cvnsSceneImageBuffer struct {
	Layers     [cvnsSceneLayers]*cvnsSceneImageLayer
	Composited *format.Image
	Mask       *cvnsSceneMaskLayer
}

// cvnsSceneBufferWithBase 对应 CvnsImageBuffer::with_base。
func cvnsSceneBufferWithBase(layer0 *cvnsSceneImageLayer) *cvnsSceneImageBuffer {
	b := &cvnsSceneImageBuffer{}
	b.Layers[0] = layer0
	return b
}

// displayPixels 对应 display_pixels：合成结果优先，否则第 0 层。
func (b *cvnsSceneImageBuffer) displayPixels() *format.Image {
	if b.Composited != nil {
		return b.Composited
	}
	if b.Layers[0] != nil {
		return b.Layers[0].activePixels()
	}
	return nil
}

func (b *cvnsSceneImageBuffer) base() *cvnsSceneImageLayer {
	return b.Layers[0]
}

// cvnsSceneCloneImageBuffer 对应 CvnsImageBuffer 的 Clone（0x45d）：
// 层结构逐个复制（后续 dx/dy/滤镜等字段修改互不影响），像素缓冲不可变所以共享。
func cvnsSceneCloneImageBuffer(b *cvnsSceneImageBuffer) *cvnsSceneImageBuffer {
	if b == nil {
		return nil
	}
	cp := &cvnsSceneImageBuffer{Composited: b.Composited, Mask: b.Mask}
	for i, l := range b.Layers {
		if l == nil {
			continue
		}
		ll := *l
		cp.Layers[i] = &ll
	}
	return cp
}

// rebuildComposite 对应 CvnsImageBuffer::rebuild_composite（原合成器 sub_439a90）：
// 把 1..15 层按 alpha 叠到第 0 层上；没有覆盖层时清除合成结果。
func (b *cvnsSceneImageBuffer) rebuildComposite() (bool, error) {
	hasOverlay := false
	for i := 1; i < cvnsSceneLayers; i++ {
		if b.Layers[i] != nil {
			hasOverlay = true
			break
		}
	}
	if !hasOverlay {
		b.Composited = nil
		return false, nil
	}
	if b.Layers[0] == nil {
		return false, nil
	}
	baseImg := b.Layers[0].activePixels()
	if baseImg == nil {
		return false, nil
	}
	w, h := baseImg.W, baseImg.H
	out := append([]byte{}, baseImg.RGBA...)
	for i := 3; i < len(out); i += 4 {
		out[i] = 255
	}
	for li := 1; li < cvnsSceneLayers; li++ {
		overlay := b.Layers[li]
		if overlay == nil {
			continue
		}
		src := overlay.activePixels()
		if src == nil {
			continue
		}
		sw, sh := int32(src.W), int32(src.H)
		var srcX0, srcY0 int32
		if overlay.DX < 0 {
			srcX0 = cvnsSceneMin32(-overlay.DX, sw)
		}
		if overlay.DY < 0 {
			srcY0 = cvnsSceneMin32(-overlay.DY, sh)
		}
		dstX0 := cvnsSceneMax32(overlay.DX, 0)
		dstY0 := cvnsSceneMax32(overlay.DY, 0)
		cw := cvnsSceneMin32(sw-srcX0, int32(w)-dstX0)
		ch := cvnsSceneMin32(sh-srcY0, int32(h)-dstY0)
		if cw <= 0 || ch <= 0 {
			continue
		}
		for row := int32(0); row < ch; row++ {
			sy := int(srcY0+row) * src.W
			dy := int(dstY0+row) * w
			for col := int32(0); col < cw; col++ {
				si := (sy + int(srcX0+col)) * 4
				di := (dy + int(dstX0+col)) * 4
				a := uint16(src.RGBA[si+3])
				if a == 0 {
					continue
				}
				if a == 255 {
					copy(out[di:di+4], src.RGBA[si:si+4])
					continue
				}
				inv := 256 - a
				for cc := 0; cc < 3; cc++ {
					out[di+cc] = byte((inv*uint16(out[di+cc]) + a*uint16(src.RGBA[si+cc])) >> 8)
				}
			}
		}
	}
	img, err := cvnsSceneNewImage(uint32(w), uint32(h), out)
	if err != nil {
		return false, err
	}
	b.Composited = img
	return true, nil
}

// ---------------- 精灵 ----------------

// cvnsSceneSpriteKind 对应 CvnsSpriteKind；纯色矩形的颜色另存在 SolidColor。
type cvnsSceneSpriteKind int

const (
	cvnsSceneSpriteKindImage cvnsSceneSpriteKind = iota
	cvnsSceneSpriteKindVideo
	cvnsSceneSpriteKindSolidRect
)

// cvnsSceneAnimFrame 对应 CvnsAnimFrame：一帧动画的字参数。
type cvnsSceneAnimFrame struct {
	ImageSlot  int16
	SX, SY     int16
	SW, SH     int16
	OX, OY     int16
	DurationMS int16
	NextFrame  int16
}

// cvnsSceneSpriteAnim 对应 CvnsSpriteAnim：当前播放的轨道与帧。
type cvnsSceneSpriteAnim struct {
	Track        int16
	CurrentFrame int16
	RemainingMS  uint32
}

// cvnsSceneMoveTween 对应 CvnsMoveTween：0x498/0x49c 的移动补间。
type cvnsSceneMoveTween struct {
	Active     bool
	StartX     int32
	StartY     int32
	StartAlpha int32
	DstX       int32
	DstY       int32
	CtrlX      int32
	CtrlY      int32
	DstAlpha   int32
	Flags      uint32
	DurationMS uint32
	ElapsedMS  uint32
	DelayMS    uint32
}

// cvnsSceneCurtainTile 对应 CvnsCurtainTile：帘幕的一块贴图。
type cvnsSceneCurtainTile struct {
	SX, SY, EX, EY int32
	DX, DY         int32
	Alpha          uint16
}

// cvnsSceneCurtain 对应 CvnsCurtain：0x58d 启动的条带/波浪擦除。
type cvnsSceneCurtain struct {
	Mode           uint32
	DeleteOnFinish bool
	Cols           uint32
	Rows           uint32
	IntervalMS     uint32
	Steps          uint32
	BandSize       int32
	DelayStep      uint32
	Speed          int32
	ElapsedMS      uint32
	WavePhase      uint32
	Tiles          []cvnsSceneCurtainTile
}

// cvnsSceneSprite 对应 CvnsSprite：1536 槽精灵表的表项。
type cvnsSceneSprite struct {
	Kind           cvnsSceneSpriteKind
	SolidColor     uint32 // 仅 SolidRect 使用
	Visible        bool
	FinishedDelete bool
	Dirty          bool
	ImageSlot      int16
	SrcRect        [4]int32
	X, Y, W, H     int32
	OriginX        int32
	OriginY        int32
	ScaleX         int32
	ScaleY         int32
	Rotation       int32
	Z              int32
	BlendMode      int16
	ColorStrength  int16
	Color          uint32
	Alpha          uint16
	Flags          uint32
	MaskMode       int16
	Anim           *cvnsSceneSpriteAnim
	Playlists      [cvnsScenePlaylists]int16
	Frames         [cvnsSceneAnimFrames]cvnsSceneAnimFrame
	MoveTween      *cvnsSceneMoveTween
	Curtain        *cvnsSceneCurtain
}

// cvnsSceneNewSprite 对应 CvnsSprite::default。
func cvnsSceneNewSprite(kind cvnsSceneSpriteKind) *cvnsSceneSprite {
	sp := &cvnsSceneSprite{
		Kind:          kind,
		Visible:       true,
		ImageSlot:     -1,
		ScaleX:        1000,
		ScaleY:        1000,
		Z:             1,
		ColorStrength: 256,
		Alpha:         256,
		MaskMode:      -1,
	}
	for i := range sp.Playlists {
		sp.Playlists[i] = -1
	}
	return sp
}

// setSrcRect 对应 CvnsSprite::set_src_rect：负值按整幅尺寸钳制。
func (sp *cvnsSceneSprite) setSrcRect(imageSlot int16, sx, sy, sw, sh int32, dims [2]int32, clampNeg, markDirty bool) {
	rx, ry, rw, rh := sx, sy, sw, sh
	if clampNeg && sx < 0 {
		rx = 0
	}
	if clampNeg && sy < 0 {
		ry = 0
	}
	if clampNeg && sw < 0 {
		rw = dims[0]
	}
	if clampNeg && sh < 0 {
		rh = dims[1]
	}
	sp.ImageSlot = imageSlot
	sp.SrcRect = [4]int32{rx, ry, cvnsSceneSatAdd32(rx, rw), cvnsSceneSatAdd32(ry, rh)}
	sp.W = rw
	sp.H = rh
	if markDirty {
		sp.Dirty = true
	}
}

// setAnimFrame 对应 CvnsSprite::set_anim_frame：写关键帧并可登记播放列表起点。
func (sp *cvnsSceneSprite) setAnimFrame(frame int, nextFrame, durationMS, imageSlot, sx, sy, sw, sh, ox, oy int16, playlist int32) {
	if playlist >= 0 && playlist < cvnsScenePlaylists {
		sp.Playlists[playlist] = int16(frame)
	}
	sp.Frames[frame] = cvnsSceneAnimFrame{
		ImageSlot:  imageSlot,
		SX:         sx,
		SY:         sy,
		SW:         sw,
		SH:         sh,
		OX:         ox,
		OY:         oy,
		DurationMS: durationMS,
		NextFrame:  nextFrame,
	}
}

// applyAnimFrame 对应 CvnsSprite::apply_anim_frame。
func (sp *cvnsSceneSprite) applyAnimFrame(frameIndex int16) {
	if frameIndex < 0 || int(frameIndex) >= cvnsSceneAnimFrames {
		return
	}
	f := sp.Frames[frameIndex]
	sp.ImageSlot = f.ImageSlot
	sp.SrcRect = [4]int32{
		int32(f.SX),
		int32(f.SY),
		int32(f.SX) + int32(f.SW),
		int32(f.SY) + int32(f.SH),
	}
	sp.OriginX = int32(f.OX)
	sp.OriginY = int32(f.OY)
	sp.W = int32(f.SW)
	sp.H = int32(f.SH)
	sp.Dirty = true
}

// startAnim 对应 CvnsSprite::start_anim：按播放列表起点开始。
func (sp *cvnsSceneSprite) startAnim(track int16) {
	if track < 0 || int(track) >= cvnsScenePlaylists {
		return
	}
	frameIdx := sp.Playlists[track]
	duration := uint32(0)
	if frameIdx >= 0 && int(frameIdx) < cvnsSceneAnimFrames {
		if d := int32(sp.Frames[frameIdx].DurationMS); d > 0 {
			duration = uint32(d)
		}
	}
	sp.Anim = &cvnsSceneSpriteAnim{Track: track, CurrentFrame: frameIdx, RemainingMS: duration}
	sp.applyAnimFrame(frameIdx)
}

// stopAnim 对应 CvnsSprite::stop_anim：回到播放列表 0 的默认帧。
func (sp *cvnsSceneSprite) stopAnim() {
	if sp.Anim == nil {
		return
	}
	sp.Anim = nil
	if def := sp.Playlists[0]; def >= 0 {
		sp.applyAnimFrame(def)
	}
	sp.Dirty = true
}

// finishMove 对应 CvnsSprite::finish_move（sub_435bf0）：立即到位；
// 返回 true 表示 flags 的 0x1000_0000 要求删除精灵。
func (sp *cvnsSceneSprite) finishMove() bool {
	tw := sp.MoveTween
	sp.MoveTween = nil
	if tw == nil || !tw.Active {
		return false
	}
	sp.X = tw.DstX
	sp.Y = tw.DstY
	sp.Alpha = uint16(cvnsSceneClampInt32(tw.DstAlpha, 0, 256))
	sp.Dirty = true
	return tw.Flags&0x1000_0000 != 0
}

// finishCurtain 对应 CvnsSprite::finish_curtain（sub_437af0）。
func (sp *cvnsSceneSprite) finishCurtain() {
	cu := sp.Curtain
	sp.Curtain = nil
	if cu == nil {
		return
	}
	cu.finish(sp)
}

// advance 对应 CvnsSprite::advance：推进帘幕、动画与移动补间。
func (sp *cvnsSceneSprite) advance(deltaMS uint32) {
	if sp.FinishedDelete || (sp.ImageSlot < 0 && sp.Kind == cvnsSceneSpriteKindImage) {
		return
	}
	if cu := sp.Curtain; cu != nil {
		sp.Curtain = nil
		if cu.advance(sp, deltaMS) {
			cu.finish(sp)
			if sp.FinishedDelete {
				return
			}
		} else {
			sp.Curtain = cu
		}
	}
	if an := sp.Anim; an != nil {
		sp.Anim = nil
		if deltaMS < an.RemainingMS {
			an.RemainingMS -= deltaMS
			sp.Anim = an
		} else {
			next := int16(-1)
			if an.CurrentFrame >= 0 && int(an.CurrentFrame) < cvnsSceneAnimFrames {
				next = sp.Frames[an.CurrentFrame].NextFrame
			}
			if next < 0 {
				sp.stopAnim()
				switch {
				case next == -1:
					sp.FinishedDelete = true
					return
				case next == -3:
					sp.Visible = false
					return
				case next >= -13 && next <= -11:
					sp.startAnim(-next - 10)
				}
			} else {
				an.CurrentFrame = next
				an.RemainingMS = 0
				if int(next) < cvnsSceneAnimFrames {
					if d := int32(sp.Frames[next].DurationMS); d > 0 {
						an.RemainingMS = uint32(d)
					}
				}
				sp.Anim = an
				sp.applyAnimFrame(next)
			}
		}
	}
	if tw := sp.MoveTween; tw != nil {
		sp.MoveTween = nil
		if tw.Active {
			if tw.advance(sp, deltaMS) {
				sp.X = tw.DstX
				sp.Y = tw.DstY
				sp.Alpha = uint16(cvnsSceneClampInt32(tw.DstAlpha, 0, 256))
				sp.Dirty = true
				if tw.Flags&0x1000_0000 != 0 {
					sp.FinishedDelete = true
				}
			} else {
				sp.MoveTween = tw
			}
		}
	}
}

// ---------------- 极坐标/三角换算 ----------------

// cvnsScenePolarOffset 对应 sub_473610 / sub_4734f0：返回 (万分之一度角度, 距离)。
// 角度为 18000 = 180 度的十分之一度单位。
func cvnsScenePolarOffset(sx, sy, dx, dy int32) (int32, int32) {
	rx := dx - sx
	ry := dy - sy
	rad := math.Atan2(float64(ry), float64(rx))
	angle := cvnsSceneFloatToInt32(-(rad / math.Pi * 180.0 * 100.0))
	if angle < 0 {
		angle += 36000
	}
	deg := int32(36000) - angle
	if deg == 36000 {
		deg = 0
	}
	var dist int32
	if rx != 0 {
		dist = cvnsSceneFloatToInt32(float64(rx) / math.Cos(rad))
	} else {
		dist = cvnsSceneWrappingAbs32(ry)
	}
	return deg, dist
}

// cvnsSceneSinCosScale 对应 sin_cos_scale：把极坐标换算回直角偏移。
func cvnsSceneSinCosScale(angleTenthDeg, dist int32) (int32, int32) {
	rad := 0.0
	if angleTenthDeg != 0 {
		rad = float64(angleTenthDeg) / 18000.0 * math.Pi
	}
	return cvnsSceneFloatToInt32(math.Cos(rad) * float64(dist)),
		cvnsSceneFloatToInt32(math.Sin(rad) * float64(dist))
}

// advance 对应 CvnsMoveTween::advance：按 flags 低字节选轨迹、高字节选 alpha 曲线。
func (t *cvnsSceneMoveTween) advance(sprite *cvnsSceneSprite, deltaMS uint32) bool {
	dt := deltaMS
	if t.DelayMS != 0 {
		if t.DelayMS < dt {
			dt -= t.DelayMS
			t.DelayMS = 0
		} else {
			t.DelayMS -= dt
			return false
		}
	}
	t.ElapsedMS = cvnsSceneSatAddU32(t.ElapsedMS, dt)
	if t.DurationMS == 0 || t.ElapsedMS >= t.DurationMS {
		return true
	}
	elapsed := t.ElapsedMS
	dur := t.DurationMS
	angle := int32(uint64(9000) * uint64(elapsed) / uint64(dur))
	if t.Flags&0x0100_0000 == 0 {
		if t.DstX != t.StartX || t.DstY != t.StartY {
			mode := uint8(t.Flags & 0xff)
			var dx, dy int32
			switch {
			case mode == 1:
				ang, dist := cvnsScenePolarOffset(t.StartX, t.StartY, t.DstX, t.DstY)
				_, r := cvnsSceneSinCosScale(angle, dist)
				dx, dy = cvnsSceneSinCosScale(ang, r)
			case mode == 2:
				ang, dist := cvnsScenePolarOffset(t.StartX, t.StartY, t.DstX, t.DstY)
				_, r := cvnsSceneSinCosScale(9000-angle, dist)
				dx, dy = cvnsSceneSinCosScale(ang, dist-r)
			case mode >= 3 && mode <= 5:
				a1, _ := cvnsScenePolarOffset(t.StartX, t.StartY, t.CtrlX, t.CtrlY)
				a2, dist := cvnsScenePolarOffset(t.StartX, t.StartY, t.DstX, t.DstY)
				a := a1 + int32(int64(elapsed)*int64(a2-a1)/int64(dur))
				var r int32
				switch mode {
				case 3:
					r = int32(int64(elapsed) * int64(dist) / int64(dur))
				case 4:
					_, r = cvnsSceneSinCosScale(angle, dist)
				default:
					_, sc := cvnsSceneSinCosScale(9000-angle, dist)
					r = dist - sc
				}
				dx, dy = cvnsSceneSinCosScale(a, r)
			default:
				vx := t.DstX - t.StartX
				vy := t.DstY - t.StartY
				dx = int32(int64(elapsed) * int64(vx) / int64(dur))
				dy = int32(int64(elapsed) * int64(vy) / int64(dur))
			}
			sprite.X = t.StartX + dx
			sprite.Y = t.StartY + dy
		}
	} else {
		a1, d1 := cvnsScenePolarOffset(t.StartX, t.StartY, t.CtrlX, t.CtrlY)
		a2, d2 := cvnsScenePolarOffset(t.CtrlX, t.CtrlY, t.DstX, t.DstY)
		total := d1 + d2
		rawDist := int32(int64(elapsed) * int64(total) / int64(dur))
		mode := uint8(t.Flags & 0xff)
		var posAlong int32
		switch mode {
		case 1:
			_, posAlong = cvnsSceneSinCosScale(angle, rawDist)
		case 2:
			_, sc := cvnsSceneSinCosScale(9000-angle, rawDist)
			posAlong = rawDist - sc
		default:
			posAlong = rawDist
		}
		var ox, oy, dx, dy int32
		if mode == 2 {
			if rawDist >= d1 {
				_, sc := cvnsSceneSinCosScale(9000-angle, rawDist)
				rem := d2 - (rawDist - d1) + sc - rawDist
				dx, dy = cvnsSceneSinCosScale(a2, rem)
				ox, oy = t.CtrlX, t.CtrlY
			} else {
				_, sc := cvnsSceneSinCosScale(9000-angle, rawDist)
				dx, dy = cvnsSceneSinCosScale(a1, d1-sc)
				ox, oy = t.StartX, t.StartY
			}
		} else if posAlong < d1 {
			dx, dy = cvnsSceneSinCosScale(a1, posAlong)
			ox, oy = t.StartX, t.StartY
		} else {
			dx, dy = cvnsSceneSinCosScale(a2, posAlong-d1)
			ox, oy = t.CtrlX, t.CtrlY
		}
		sprite.X = ox + dx
		sprite.Y = oy + dy
	}
	if t.DstAlpha != t.StartAlpha {
		da := t.DstAlpha - t.StartAlpha
		alphaMode := uint8((t.Flags >> 8) & 0xff)
		var step int32
		switch alphaMode {
		case 1:
			_, sc := cvnsSceneSinCosScale(angle, cvnsSceneWrappingAbs32(da))
			if da < 0 {
				step = -sc
			} else {
				step = sc
			}
		case 2:
			_, sc := cvnsSceneSinCosScale(9000-angle, cvnsSceneWrappingAbs32(da))
			sc = cvnsSceneWrappingAbs32(da) - sc
			if da < 0 {
				step = -sc
			} else {
				step = sc
			}
		default:
			step = int32(int64(elapsed) * int64(da) / int64(dur))
		}
		sprite.Alpha = uint16(cvnsSceneClampInt32(t.StartAlpha+step, 0, 256))
	}
	sprite.Dirty = true
	return false
}

// ---------------- 帘幕 ----------------

// deletesSprite 对应 CvnsCurtain::deletes_sprite：哪些模式在结束时删掉精灵。
func cvnsSceneCurtainDeletesSprite(mode uint32) bool {
	if mode < 0x100 {
		return false
	}
	if mode == 764 || mode == 765 {
		return false
	}
	low := mode & 0xff
	return low != 2 && low != 4
}

// finish 对应 CvnsCurtain::finish：连续波浪模式（764/765）只有显式停止才结束。
func (c *cvnsSceneCurtain) finish(sprite *cvnsSceneSprite) {
	if c.Mode != 764 && c.Mode != 765 {
		sprite.Visible = c.Mode < 0x100
		sprite.FinishedDelete = c.DeleteOnFinish && cvnsSceneCurtainDeletesSprite(c.Mode)
	}
	sprite.Dirty = true
}

// cvnsSceneNewCurtain 对应 CvnsCurtain::new：按模式确定列/行/步数并生成首块贴图。
func cvnsSceneNewCurtain(sprite *cvnsSceneSprite, mode, intervalMS uint32, bandSize int32, delayStep uint32, speed int32) *cvnsSceneCurtain {
	sw := uint32(cvnsSceneMax32(sprite.W, 1))
	sh := uint32(cvnsSceneMax32(sprite.H, 1))
	deleteOnFinish := cvnsSceneCurtainDeletesSprite(mode)
	var cols, rows, steps uint32
	switch mode {
	case 764:
		cols, rows, steps = 1, sh, 0
	case 765:
		cols, rows, steps = sw, 1, 0
	case 1, 0x101:
		cols, rows, steps = 1, 1, 0
	case 0x118, 0x119:
		cols, rows = 1, sh
		steps = cvnsSceneSatMulU32(delayStep, cvnsSceneMaxU32(sw/2, 1))
	case 0x132:
		n := uint32(cvnsSceneMax32(bandSize, 1))
		cols, rows = n, n
		steps = cvnsSceneSatMulU32(n, n)
	default:
		b := uint32(cvnsSceneMax32(bandSize, 1))
		low := mode & 0xff
		vertical := low == 3 || low == 5 || low == 7 || low == 9
		grid := low >= 10 && low <= 19
		if grid {
			cols = cvnsSceneDivCeil(sw, b)
			rows = cvnsSceneDivCeil(sh, b)
			steps = cols + rows
		} else if vertical {
			cols = cvnsSceneDivCeil(sw, b)
			d := cvnsSceneMaxU32(delayStep, 1)
			sp := uint32(cvnsSceneMax32(speed, 1))
			steps = (cols-1)/d + b/sp
		} else {
			rows = cvnsSceneDivCeil(sh, b)
			d := cvnsSceneMaxU32(delayStep, 1)
			sp := uint32(cvnsSceneMax32(speed, 1))
			steps = (rows-1)/d + b/sp
		}
	}
	// update_tiles 每行/列最多一块贴图。
	if cvnsSceneMaxU32(cols, rows) > cvnsSceneCurtainTileLimit {
		return nil
	}
	c := &cvnsSceneCurtain{
		Mode:           mode,
		DeleteOnFinish: deleteOnFinish,
		Cols:           cols,
		Rows:           rows,
		IntervalMS:     cvnsSceneMaxU32(intervalMS, 1),
		Steps:          cvnsSceneMaxU32(steps, 1),
		BandSize:       cvnsSceneMax32(bandSize, 1),
		DelayStep:      cvnsSceneMaxU32(delayStep, 1),
		Speed:          cvnsSceneMax32(speed, 1),
	}
	c.updateTiles(sprite)
	return c
}

// updateTiles 对应 CvnsCurtain::update_tiles：按当前进度重算可见贴图块。
func (c *cvnsSceneCurtain) updateTiles(sprite *cvnsSceneSprite) {
	c.Tiles = c.Tiles[:0]
	sx0 := sprite.SrcRect[0]
	sy0 := sprite.SrcRect[1]
	sw := cvnsSceneMax32(sprite.W, 0)
	sh := cvnsSceneMax32(sprite.H, 0)
	dx0 := cvnsSceneSatSub32(sprite.X, sprite.OriginX)
	dy0 := cvnsSceneSatSub32(sprite.Y, sprite.OriginY)
	if c.Mode == 764 || c.Mode == 765 {
		amp := c.Speed
		freq := cvnsSceneMax32(c.BandSize, 1)
		count := sh
		if c.Mode == 765 {
			count = sw
		}
		if count > int32(cvnsSceneCurtainTileLimit) {
			count = int32(cvnsSceneCurtainTileLimit)
		}
		phaseStep := int32(360) / cvnsSceneMax32(freq, 1)
		for i := int32(0); i < count; i++ {
			angle := cvnsSceneRemEuclid(int32(c.WavePhase)+i*phaseStep, 360)
			rad := float64(angle) * math.Pi / 180.0
			off := cvnsSceneFloatToInt32(math.Sin(rad) * float64(amp))
			var tile cvnsSceneCurtainTile
			if c.Mode == 764 {
				tile = cvnsSceneCurtainTile{
					SX:    sx0,
					SY:    cvnsSceneSatAdd32(sy0, i),
					EX:    cvnsSceneSatAdd32(sx0, sw),
					EY:    cvnsSceneSatAdd32(sy0, i+1),
					DX:    cvnsSceneSatAdd32(dx0, off),
					DY:    cvnsSceneSatAdd32(dy0, i),
					Alpha: sprite.Alpha,
				}
			} else {
				tile = cvnsSceneCurtainTile{
					SX:    cvnsSceneSatAdd32(sx0, i),
					SY:    sy0,
					EX:    cvnsSceneSatAdd32(sx0, i+1),
					EY:    cvnsSceneSatAdd32(sy0, sh),
					DX:    cvnsSceneSatAdd32(dx0, i),
					DY:    cvnsSceneSatAdd32(dy0, off),
					Alpha: sprite.Alpha,
				}
			}
			c.Tiles = append(c.Tiles, tile)
		}
		return
	}
	dur := cvnsSceneMaxU32(c.IntervalMS, 1)
	t := cvnsSceneMinU32(c.ElapsedMS, dur)
	hide := c.Mode >= 0x100
	prog := t
	if hide {
		prog = dur - t
	}
	if c.Mode == 1 || c.Mode == 0x101 {
		alpha := uint16(uint64(sprite.Alpha) * uint64(prog) / uint64(dur))
		c.Tiles = append(c.Tiles, cvnsSceneCurtainTile{
			SX:    sx0,
			SY:    sy0,
			EX:    cvnsSceneSatAdd32(sx0, sw),
			EY:    cvnsSceneSatAdd32(sy0, sh),
			DX:    dx0,
			DY:    dy0,
			Alpha: alpha,
		})
		return
	}
	b := cvnsSceneMax32(c.BandSize, 1)
	stepNum := int64(uint64(c.Steps) * uint64(t) / uint64(dur))
	bandExtent := func(idx int32) int32 {
		delayed := stepNum - int64(idx)/int64(c.DelayStep)
		extent := cvnsSceneClampInt64(delayed*int64(c.Speed), 0, int64(b))
		if hide {
			return b - int32(extent)
		}
		return int32(extent)
	}
	low := c.Mode & 0xff
	if c.Rows == 1 {
		for col := int32(0); col < int32(c.Cols); col++ {
			idx := int32(c.Cols) - 1 - col
			if low == 3 || low == 7 {
				idx = col
			}
			x := cvnsSceneMin32(cvnsSceneSatMul32(col, b), sw)
			ex := cvnsSceneMin32(cvnsSceneSatAdd32(x, bandExtent(idx)), sw)
			if ex > x {
				c.Tiles = append(c.Tiles, cvnsSceneCurtainTile{
					SX:    cvnsSceneSatAdd32(sx0, x),
					SY:    sy0,
					EX:    cvnsSceneSatAdd32(sx0, ex),
					EY:    cvnsSceneSatAdd32(sy0, sh),
					DX:    cvnsSceneSatAdd32(dx0, x),
					DY:    dy0,
					Alpha: sprite.Alpha,
				})
			}
		}
	} else {
		for row := int32(0); row < int32(c.Rows); row++ {
			idx := int32(c.Rows) - 1 - row
			if low == 2 || low == 6 {
				idx = row
			}
			y := cvnsSceneMin32(cvnsSceneSatMul32(row, b), sh)
			ey := cvnsSceneMin32(cvnsSceneSatAdd32(y, bandExtent(idx)), sh)
			if ey > y {
				c.Tiles = append(c.Tiles, cvnsSceneCurtainTile{
					SX:    sx0,
					SY:    cvnsSceneSatAdd32(sy0, y),
					EX:    cvnsSceneSatAdd32(sx0, sw),
					EY:    cvnsSceneSatAdd32(sy0, ey),
					DX:    dx0,
					DY:    cvnsSceneSatAdd32(dy0, y),
					Alpha: sprite.Alpha,
				})
			}
		}
	}
}

// advance 对应 CvnsCurtain::advance：到达时长返回 true（由调用方 finish）。
func (c *cvnsSceneCurtain) advance(sprite *cvnsSceneSprite, deltaMS uint32) bool {
	c.ElapsedMS = cvnsSceneSatAddU32(c.ElapsedMS, deltaMS)
	if c.Mode == 764 || c.Mode == 765 {
		if c.ElapsedMS >= c.IntervalMS {
			c.WavePhase = (c.WavePhase + c.DelayStep%720) % 720
			c.ElapsedMS = 0
		}
		c.updateTiles(sprite)
		return false
	}
	if c.ElapsedMS >= c.IntervalMS {
		return true
	}
	c.updateTiles(sprite)
	return false
}

// ---------------- 屏幕淡变 ----------------

// cvnsSceneFade 对应 CvnsFade：to_normal 表示淡回正常（alpha 0→256），否则淡到颜色（256→0）。
type cvnsSceneFade struct {
	ToNormal   bool
	Color      uint32
	DurationMS uint32
	ElapsedMS  uint32
}

// advance 返回 (当前 alpha 0..256, 是否结束)。
func (f *cvnsSceneFade) advance(deltaMS uint32) (uint16, bool) {
	f.ElapsedMS = cvnsSceneSatAddU32(f.ElapsedMS, deltaMS)
	if f.DurationMS == 0 || f.ElapsedMS >= f.DurationMS {
		if f.ToNormal {
			return 256, true
		}
		return 0, true
	}
	// Rust 在 u32 上做 elapsed << 8（溢出静默丢高位），这里必须同样用 uint32。
	frac := uint16((f.ElapsedMS << 8) / f.DurationMS)
	if f.ToNormal {
		return frac, false
	}
	return 256 - frac, false
}

func (f *cvnsSceneFade) finishAlpha() uint16 {
	if f.ToNormal {
		return 256
	}
	return 0
}

func (f *cvnsSceneFade) remaining() uint32 {
	return cvnsSceneSatSubU32(f.DurationMS, f.ElapsedMS)
}

// ---------------- 遮罩过渡 ----------------

// cvnsSceneMaskTransition 对应 CvnsMaskTransition：按遮罩强度阈值逐像素揭开/覆盖。
type cvnsSceneMaskTransition struct {
	SpriteSlot uint16
	Reveal     bool
	DurationMS uint32
	RampMS     uint32
	ElapsedMS  uint32
	Width      uint32
	Height     uint32
	Mask       []byte
	Thresholds [256]uint32
}

// cvnsSceneNewMaskTransition 对应 CvnsMaskTransition::new：duration 先减去 ramp。
func cvnsSceneNewMaskTransition(spriteSlot uint16, reveal bool, durationMS, rampMS uint32, image *format.Image) *cvnsSceneMaskTransition {
	dur := cvnsSceneSatSubU32(durationMS, rampMS)
	return &cvnsSceneMaskTransition{
		SpriteSlot: spriteSlot,
		Reveal:     reveal,
		DurationMS: dur,
		RampMS:     rampMS,
		Width:      uint32(image.W),
		Height:     uint32(image.H),
		Mask:       cvnsSceneExtractMaskChannel(image, 1), // sub_445030：绿色/索引通道
		Thresholds: cvnsSceneComputeThresholds(dur),
	}
}

// cvnsSceneComputeThresholds：thresholds[i] = i * duration / 255（u64 中间量）。
func cvnsSceneComputeThresholds(durationMS uint32) [256]uint32 {
	var th [256]uint32
	for i := 0; i < 256; i++ {
		th[i] = uint32(uint64(i) * uint64(durationMS) / 255)
	}
	return th
}

func (m *cvnsSceneMaskTransition) totalMS() uint32 {
	return cvnsSceneSatAddU32(m.DurationMS, m.RampMS)
}

// alphaAt 对应 CvnsMaskTransition::alpha_at：按遮罩值与已过时间算该像素的过渡 alpha。
func (m *cvnsSceneMaskTransition) alphaAt(mask byte) uint16 {
	if m.ElapsedMS < m.Thresholds[mask] {
		if m.Reveal {
			return 0
		}
		return 256
	}
	elapsed := m.ElapsedMS - m.Thresholds[mask]
	if elapsed >= m.RampMS {
		if m.Reveal {
			return 256
		}
		return 0
	}
	if m.Reveal {
		return uint16(uint64(256) * uint64(elapsed) / uint64(m.RampMS))
	}
	return 255 - uint16(uint64(255)*uint64(elapsed)/uint64(m.RampMS))
}

func (m *cvnsSceneMaskTransition) remaining() uint32 {
	return cvnsSceneSatSubU32(m.totalMS(), m.ElapsedMS)
}

func (m *cvnsSceneMaskTransition) advance(deltaMS uint32) bool {
	m.ElapsedMS = cvnsSceneSatAddU32(m.ElapsedMS, deltaMS)
	return m.ElapsedMS >= m.totalMS()
}

// ---------------- 地震 ----------------

// cvnsSceneQuake 对应 CvnsQuake：与 CMVS 的 quakeState 是不同实现，
// 这里完整保留原版的 LCG 随机与相位/交替偏移逻辑。
type cvnsSceneQuake struct {
	Kind       uint32
	Amplitude  int32
	IntervalMS uint32
	Count      int32
	Phase      uint32
	Paused     bool
	ElapsedMS  uint32
	StepCount  int32
	OffsetX    int32
	OffsetY    int32
	rng        uint32
}

func cvnsSceneNewQuake(kind uint32, amplitude int32, intervalMS uint32, count int32) *cvnsSceneQuake {
	return &cvnsSceneQuake{
		Kind:       kind,
		Amplitude:  amplitude,
		IntervalMS: intervalMS,
		Count:      count,
		rng:        1,
	}
}

// cvnsSceneQuakeFromSaved 对应 CvnsQuake::from_saved：存档恢复时连 RNG 状态一起还原。
func cvnsSceneQuakeFromSaved(kind uint32, amplitude int32, intervalMS uint32, count int32, phase uint32, paused bool, elapsedMS uint32, stepCount int32, offsetX, offsetY int32, rng uint32) *cvnsSceneQuake {
	return &cvnsSceneQuake{
		Kind:       kind,
		Amplitude:  amplitude,
		IntervalMS: intervalMS,
		Count:      count,
		Phase:      phase,
		Paused:     paused,
		ElapsedMS:  elapsedMS,
		StepCount:  stepCount,
		OffsetX:    offsetX,
		OffsetY:    offsetY,
		rng:        rng,
	}
}

// rngState 对应 CvnsQuake::rng：存档时要保存的随机数状态。
func (q *cvnsSceneQuake) rngState() uint32 {
	return q.rng
}

// nextRand 对应 CvnsQuake::next_rand 的 LCG。
func (q *cvnsSceneQuake) nextRand() uint32 {
	q.rng = q.rng*214013 + 2531011
	return (q.rng >> 16) & 0x7fff
}

// advanceRNG 把 LCG 快进 n 步（结果与逐步调用 nextRand 完全相同）：
// T(x) = a*x + c；用仿射变换的二进制幂算 T^n，避免 steps 巨大时空转。
func (q *cvnsSceneQuake) advanceRNG(n uint64) {
	const a, c = uint64(214013), uint64(2531011)
	mul := func(x, y uint64) uint64 { return (x * y) & 0xffffffff }
	accA, accC := uint64(1), uint64(0)
	baseA, baseC := a, c
	for n > 0 {
		if n&1 != 0 {
			accC = (mul(accA, baseC) + accC) & 0xffffffff
			accA = mul(accA, baseA)
		}
		baseC = (mul(baseA, baseC) + baseC) & 0xffffffff
		baseA = mul(baseA, baseA)
		n >>= 1
	}
	q.rng = uint32((mul(accA, uint64(q.rng)) + accC) & 0xffffffff)
}

// cvnsSceneAlternate 是原版逐步循环 `offset = offset != 0 ? -offset : amp`
// 的精确闭式结果（避免 steps 巨大时空转）。
func cvnsSceneAlternate(v, amp int32, steps int64) int32 {
	if steps == 0 {
		return v
	}
	if v != 0 {
		if steps&1 == 1 {
			return -v
		}
		return v
	}
	if amp == 0 {
		return 0
	}
	if steps&1 == 1 {
		return amp
	}
	return -amp
}

// offsetFor 对应 CvnsQuake::offset_for：窗口层或场景精灵是否被这类地震影响。
// sub_445ab0: target_kind 1 = window, 2 = background sprite。
func (q *cvnsSceneQuake) offsetFor(isWindow bool) [2]int32 {
	if q.Paused {
		return [2]int32{}
	}
	target := q.Kind & 0xf
	if (isWindow && target == 1) || (!isWindow && target == 2) {
		return [2]int32{}
	}
	return [2]int32{q.OffsetX, q.OffsetY}
}

// advance 对应 CvnsQuake::advance：返回 true 表示地震结束。
func (q *cvnsSceneQuake) advance(deltaMS uint32) bool {
	if q.Paused {
		return false
	}
	interval := cvnsSceneMaxU32(q.IntervalMS, 1)
	elapsed := uint64(q.ElapsedMS) + uint64(deltaMS)
	steps := int64(elapsed / uint64(interval))
	q.ElapsedMS = uint32(elapsed % uint64(interval))
	nextStep := int64(q.StepCount) + steps
	if steps != 0 && q.Count != -1 && nextStep > int64(cvnsSceneSatAdd32(q.Count, 1)) {
		return true
	}
	if nextStep > math.MaxInt32 {
		nextStep = math.MaxInt32
	}
	q.StepCount = int32(nextStep)
	amp := q.Amplitude
	if q.Kind&0xf00 != 0 {
		q.Phase ^= uint32(steps & 1)
		// Rust 用 i128 乘除再截断成 i64；这里用无符号幅值 + 符号还原同样的截断除法。
		// 注意 amp 可能是 MinInt32，取绝对值要用 64 位避免回绕。
		mag := uint64(q.ElapsedMS) * 2 * cvnsSceneAbs64(int64(amp)) / uint64(interval)
		var pos int64
		if amp < 0 {
			pos = int64(-mag)
		} else {
			pos = int64(mag)
		}
		amp64 := int64(amp)
		var v int64
		if q.Phase != 0 {
			if pos >= amp64 {
				v = amp64 - (pos - amp64)
			} else {
				v = pos
			}
		} else if pos >= amp64 {
			v = pos - amp64 - amp64
		} else {
			v = -pos
		}
		if q.Kind&0xf0 == 0 {
			q.OffsetX = int32(v)
			q.OffsetY = 0
		} else if q.Kind&0xf0 == 0x10 {
			q.OffsetY = int32(v)
			q.OffsetX = 0
		}
	} else {
		switch q.Kind & 0xf0 {
		case 0:
			q.OffsetX = cvnsSceneAlternate(q.OffsetX, amp, steps)
		case 0x10:
			q.OffsetY = cvnsSceneAlternate(q.OffsetY, amp, steps)
		case 0x20:
			if amp > 0 && steps > 0 {
				span := uint32(amp)
				// 每步消耗两个随机数，只有最后一步的结果可见：快进到倒数第二步再取数。
				q.advanceRNG(uint64(steps-1) * 2)
				r1 := int32(q.nextRand() % span)
				r2 := int32(q.nextRand() % span)
				q.OffsetX = 2*r1 - amp
				q.OffsetY = 2*r2 - amp
			}
		}
	}
	return false
}

// ---------------- CVNS 场景总状态 ----------------

// cvnsSceneState 对应 CvnsScene：图像表、精灵表、淡变、遮罩过渡、地震与 CG 记录。
type cvnsSceneState struct {
	Images         [cvnsSceneImages]*cvnsSceneImageBuffer
	Sprites        [cvnsSceneSprites]*cvnsSceneSprite
	Fade           *cvnsSceneFade
	MaskTransition *cvnsSceneMaskTransition
	Quake          *cvnsSceneQuake
	CGSeen         map[string]struct{}

	// 以下对应 Rust scene.clear.color / cvns_backdrop_disabled / cvns_layer_fade_alpha：
	// fade_color 就是清屏色，fade_level 是 256 表示无覆盖的层淡变量。
	ClearColor      uint32
	LayerFadeAlpha  uint16
	BackdropEnabled bool
}

// cvnsSceneNewState 对应 CvnsScene 的 Default。
func cvnsSceneNewState() *cvnsSceneState {
	return &cvnsSceneState{
		CGSeen:          make(map[string]struct{}),
		LayerFadeAlpha:  256,
		BackdropEnabled: true,
	}
}

// checkImageSlot 对应 CvnsScene::check_image_slot。
func (cv *cvnsSceneState) checkImageSlot(slot uint32) (int, error) {
	if slot >= cvnsSceneImages {
		return 0, fmt.Errorf("cmvs: CVNS image slot outside 0..127")
	}
	return int(slot), nil
}

// checkSpriteSlot 对应 CvnsScene::check_sprite_slot。
func (cv *cvnsSceneState) checkSpriteSlot(slot uint32) (int, error) {
	if slot >= cvnsSceneSprites {
		return 0, fmt.Errorf("cmvs: CVNS sprite slot outside 0..1535")
	}
	return int(slot), nil
}

// requireSpriteMut 对应 CvnsScene::require_sprite_mut。
func (cv *cvnsSceneState) requireSpriteMut(slot uint32) (*cvnsSceneSprite, error) {
	idx, err := cv.checkSpriteSlot(slot)
	if err != nil {
		return nil, err
	}
	if cv.Sprites[idx] == nil {
		return nil, fmt.Errorf("cmvs: CVNS sprite slot is empty")
	}
	return cv.Sprites[idx], nil
}

// recordCG 对应 CvnsScene::record_cg：名字长度 < 64 才记录。
func (cv *cvnsSceneState) recordCG(name []byte) {
	if len(name) < 64 {
		cv.CGSeen[string(name)] = struct{}{}
	}
}

// installCapturedImage 对应 CvnsScene::install_captured_image（0x205a）：
// 抓屏像素 alpha 强制 255 后装入图像槽。
func (cv *cvnsSceneState) installCapturedImage(slot uint32, screen *format.Image) error {
	idx := int(slot)
	if idx >= cvnsSceneImages {
		return fmt.Errorf("cmvs: CVNS capture image slot outside 0..127")
	}
	pixels := append([]byte{}, screen.RGBA...)
	for i := 3; i < len(pixels); i += 4 {
		pixels[i] = 255
	}
	opaque, err := cvnsSceneNewImage(uint32(screen.W), uint32(screen.H), pixels)
	if err != nil {
		return err
	}
	layer := cvnsSceneNewImageLayer([]byte(" "), []byte(" "), opaque, 0, 0, false)
	layer.Captured = true
	cv.Images[idx] = cvnsSceneBufferWithBase(layer)
	return nil
}

// installMaskCapture 对应 CvnsScene::install_mask_capture（0x2189）：
// 抓当前屏幕到图像 0，建一个全屏遮罩精灵，并启动遮罩过渡。
func (cv *cvnsSceneState) installMaskCapture(screen *format.Image, maskImg *format.Image, durationMS, rampMS uint32) (bool, error) {
	cv.MaskTransition = nil
	cv.Images[0] = nil
	cv.Sprites[0] = nil
	if maskImg == nil {
		return false, nil
	}
	w, h := int32(screen.W), int32(screen.H)
	if err := cv.installCapturedImage(0, screen); err != nil {
		return false, err
	}
	sp := cvnsSceneNewSprite(cvnsSceneSpriteKindImage)
	sp.ImageSlot = 0
	sp.SrcRect = [4]int32{0, 0, w, h}
	sp.W, sp.H = w, h
	sp.Z = 0
	sp.MaskMode = -200
	sp.Dirty = true
	cv.Sprites[0] = sp
	cv.MaskTransition = cvnsSceneNewMaskTransition(0, false, durationMS, rampMS, maskImg)
	return true, nil
}

// advanceFrame 对应 CvnsScene::advance_frame：推进地震/遮罩/淡变与全部精灵。
func (cv *cvnsSceneState) advanceFrame(deltaMS uint32, fadeColor *uint32, fadeLevel *uint16) {
	if q := cv.Quake; q != nil {
		cv.Quake = nil
		if !q.advance(deltaMS) {
			cv.Quake = q
		}
	}
	if mask := cv.MaskTransition; mask != nil {
		cv.MaskTransition = nil
		if mask.advance(deltaMS) {
			s := int(mask.SpriteSlot)
			if s >= 0 && s < cvnsSceneSprites && cv.Sprites[s] != nil {
				sprite := cv.Sprites[s]
				if mask.Reveal {
					sprite.MaskMode = -1
					sprite.Dirty = true
				} else {
					img := sprite.ImageSlot
					if img >= 0 && int(img) < cvnsSceneImages {
						cv.Images[img] = nil
					}
					cv.Sprites[s] = nil
				}
			}
		} else {
			cv.MaskTransition = mask
		}
	}
	if fade := cv.Fade; fade != nil {
		cv.Fade = nil
		alpha, done := fade.advance(deltaMS)
		*fadeColor = fade.Color
		*fadeLevel = alpha
		if !done {
			cv.Fade = fade
		}
	}
	for i := range cv.Sprites {
		if cv.Sprites[i] == nil {
			continue
		}
		cv.Sprites[i].advance(deltaMS)
		if cv.Sprites[i].FinishedDelete {
			cv.Sprites[i] = nil
		}
	}
}

// stopMaskTransition 对应 CvnsScene::stop_mask_transition。
func (cv *cvnsSceneState) stopMaskTransition() {
	mask := cv.MaskTransition
	if mask == nil {
		return
	}
	cv.MaskTransition = nil
	s := int(mask.SpriteSlot)
	if s < 0 || s >= cvnsSceneSprites || cv.Sprites[s] == nil {
		return
	}
	sprite := cv.Sprites[s]
	if mask.Reveal {
		sprite.MaskMode = -1
		sprite.Dirty = true
	} else {
		img := sprite.ImageSlot
		if img >= 0 && int(img) < cvnsSceneImages {
			cv.Images[img] = nil
		}
		cv.Sprites[s] = nil
	}
}

// applyLayerOp 对应 CvnsScene::apply_layer_op：
// layer >= 16 时按原版 sub_439ED0/sub_43A060/sub_43A300 的顺序作用到每个非空层，遇到空层停止。
func (cv *cvnsSceneState) applyLayerOp(slot, layer uint32, f func(*cvnsSceneImageLayer)) error {
	idx, err := cv.checkImageSlot(slot)
	if err != nil {
		return err
	}
	buf := cv.Images[idx]
	if buf == nil {
		return fmt.Errorf("cmvs: CVNS image slot is empty")
	}
	if layer >= cvnsSceneLayers {
		for i := 0; i < cvnsSceneLayers; i++ {
			l := buf.Layers[i]
			if l == nil {
				break
			}
			f(l)
		}
	} else if l := buf.Layers[layer]; l != nil {
		f(l)
	}
	return nil
}

// ---------------- 每帧推进（会话层） ----------------

// cvnsSceneAdvance 推进 CVNS 状态，并同步到 sceneState 中可渲染的淡变覆盖。
func (s *Session) cvnsSceneAdvance(delta uint32) {
	cv := s.cvnsScene()
	color := cv.ClearColor
	level := cv.LayerFadeAlpha
	cv.advanceFrame(delta, &color, &level)
	cv.ClearColor = color
	cv.LayerFadeAlpha = level
}

// ---------------- 会话状态表 ----------------

// cvnsScene 取（或首次创建）本会话的 CVNS 状态。状态是 Session 的字段，
// 由会话锁串行化，不再需要包级 side table。
func (s *Session) cvnsScene() *cvnsSceneState {
	if s.cvns == nil {
		s.cvns = cvnsSceneNewState()
		if s.scene != nil {
			s.cvns.ClearColor = s.scene.ClearColor
		}
	}
	return s.cvns
}

// ---------------- 图层像素效果 ----------------
//
// 全部对应 cvns.rs 底部的 apply_monochrome / apply_rgb_mul / apply_hsl_tint /
// apply_filter 家族。每个效果都分配新像素缓冲再替换，保持共享缓冲不可变。

// cvnsSceneApplyMonochrome 对应 apply_monochrome：按平均亮度乘目标色。
func cvnsSceneApplyMonochrome(layer *cvnsSceneImageLayer, color uint32) {
	if layer.Pixels == nil {
		return
	}
	rgb := cvnsSceneUnpackRGB(color)
	pixels := append([]byte{}, layer.Pixels.RGBA...)
	for i := 0; i < len(pixels); i += 4 {
		avg := (uint32(pixels[i]) + uint32(pixels[i+1]) + uint32(pixels[i+2])) / 3
		pixels[i] = byte(avg * uint32(rgb[0]) / 255)
		pixels[i+1] = byte(avg * uint32(rgb[1]) / 255)
		pixels[i+2] = byte(avg * uint32(rgb[2]) / 255)
	}
	if img, err := cvnsSceneNewImage(uint32(layer.Pixels.W), uint32(layer.Pixels.H), pixels); err == nil {
		layer.Pixels = img
	}
	layer.Monochrome = color
}

// cvnsSceneApplyRGBMul 对应 apply_rgb_mul：乘色（>>7 后饱和）。
func cvnsSceneApplyRGBMul(layer *cvnsSceneImageLayer, mul uint32) {
	if layer.Pixels == nil {
		return
	}
	rgb := cvnsSceneUnpackRGB(mul)
	pixels := append([]byte{}, layer.Pixels.RGBA...)
	for i := 0; i < len(pixels); i += 4 {
		for ch := 0; ch < 3; ch++ {
			v := (uint32(rgb[ch]) * uint32(pixels[i+ch])) >> 7
			if v > 255 {
				v = 255
			}
			pixels[i+ch] = byte(v)
		}
	}
	if img, err := cvnsSceneNewImage(uint32(layer.Pixels.W), uint32(layer.Pixels.H), pixels); err == nil {
		layer.Pixels = img
	}
	layer.RGBMul = int32(mul)
}

// cvnsSceneRGBToHLSBGR 对应 rgb_to_hls_bgr：HLS，色相 240 制，返回 (h,l,s)。
func cvnsSceneRGBToHLSBGR(r, g, b byte) (int16, int16, int16) {
	mx := int32(r)
	if int32(g) > mx {
		mx = int32(g)
	}
	if int32(b) > mx {
		mx = int32(b)
	}
	mn := int32(r)
	if int32(g) < mn {
		mn = int32(g)
	}
	if int32(b) < mn {
		mn = int32(b)
	}
	l := int16((240*(mn+mx) + 255) / 510)
	if mx == mn {
		return 160, l, 0
	}
	span := mx - mn
	var s int16
	if int32(l) > 120 {
		s = int16(((510-mx-mn)/2 + 240*span) / (510 - mx - mn))
	} else {
		s = int16(((mn+mx)/2 + 240*span) / (mn + mx))
	}
	db := int16((span/2 + 40*(mx-int32(b))) / span)
	dg := int16((span/2 + 40*(mx-int32(g))) / span)
	dr := int16((span/2 + 40*(mx-int32(r))) / span)
	var h int16
	if int32(b) == mx {
		h = dr - dg
	} else if int32(g) == mx {
		h = db + 80 - dr
	} else {
		h = dg + 160 - db
	}
	if h < 0 {
		h += 240
	}
	if h > 240 {
		h -= 240
	}
	return h, l, s
}

// cvnsSceneHueToRGB 对应 hue_to_rgb：HLS 色相分量转 RGB 分量。
func cvnsSceneHueToRGB(n1, n2, hue int32) int32 {
	if hue < 0 {
		hue += 240
	} else if hue > 240 {
		hue -= 240
	}
	if hue < 40 {
		return (hue*(n2-n1)+20)/40 + n1
	}
	if hue < 120 {
		return n2
	}
	if hue >= 160 {
		return n1
	}
	return ((160-hue)*(n2-n1)+20)/40 + n1
}

// cvnsSceneHLSBGRToRGB 对应 hls_bgr_to_rgb。
func cvnsSceneHLSBGRToRGB(h, l, s int16) [3]byte {
	if s == 0 {
		v := byte(cvnsSceneClampInt32(255*int32(l)/240, 0, 255))
		return [3]byte{v, v, v}
	}
	l32, s32 := int32(l), int32(s)
	var m2 int32
	if l32 > 120 {
		m2 = s32 + l32 - (s32*l32+120)/240
	} else {
		m2 = ((s32+240)*l32 + 120) / 240
	}
	m1 := 2*l32 - m2
	h32 := int32(h)
	b := byte(cvnsSceneClampInt32((255*cvnsSceneHueToRGB(m1, m2, h32+80)+120)/240, 0, 255))
	g := byte(cvnsSceneClampInt32((255*cvnsSceneHueToRGB(m1, m2, h32)+120)/240, 0, 255))
	r := byte(cvnsSceneClampInt32((255*cvnsSceneHueToRGB(m1, m2, h32-80)+120)/240, 0, 255))
	return [3]byte{r, g, b}
}

// cvnsSceneApplyHSLTint 对应 apply_hsl_tint：把 src 色相整体旋到 dst 色相，
// 亮度/饱和度按源层缩放。
func cvnsSceneApplyHSLTint(layer *cvnsSceneImageLayer, srcC, dstC uint32) {
	if layer.Pixels == nil {
		return
	}
	srcRGB := cvnsSceneUnpackRGB(srcC)
	dstRGB := cvnsSceneUnpackRGB(dstC)
	sr, sg, sb := srcRGB[0], srcRGB[1], srcRGB[2]
	dr, dg, db := dstRGB[0], dstRGB[1], dstRGB[2]
	sh, sl, ss := cvnsSceneRGBToHLSBGR(sr, sg, sb)
	dh, _, _ := cvnsSceneRGBToHLSBGR(dr, dg, db)
	hueDelta := dh - sh
	pixels := append([]byte{}, layer.Pixels.RGBA...)
	for i := 0; i < len(pixels); i += 4 {
		ph, pl, ps := cvnsSceneRGBToHLSBGR(pixels[i], pixels[i+1], pixels[i+2])
		nh := (ph - hueDelta + 240) % 240
		// Rust: (((sl - 128) as f64 * 0.2f32 as f64) as i32 + sl * pl / 240).clamp(0, 240)
		term := cvnsSceneFloatToInt32(float64(int32(sl)-128) * float64(float32(0.2)))
		nl := int16(cvnsSceneClampInt32(term+int32(sl)*int32(pl)/240, 0, 240))
		ns := int16(cvnsSceneClampInt32(int32(ss)*int32(ps)/240, 0, 240))
		out := cvnsSceneHLSBGRToRGB(nh, nl, ns)
		pixels[i], pixels[i+1], pixels[i+2] = out[0], out[1], out[2]
	}
	if img, err := cvnsSceneNewImage(uint32(layer.Pixels.W), uint32(layer.Pixels.H), pixels); err == nil {
		layer.Pixels = img
	}
	layer.HSLFrom = int32(srcC)
	layer.HSLTo = int32(dstC)
}

// cvnsSceneApplyFilter 对应 apply_filter：0 清滤镜，1 反色，3 马赛克，4 模糊，
// 9 单色，10 横向模糊，11..14 径向模糊，15/16 旋转模糊。
func cvnsSceneApplyFilter(layer *cvnsSceneImageLayer, mode uint32, arg int32) error {
	layer.FilterMode = mode
	layer.FilterArg = arg
	if mode == 0 {
		layer.Filtered = nil
		return nil
	}
	if layer.Pixels == nil {
		return nil
	}
	w, h := layer.Pixels.W, layer.Pixels.H
	src := layer.Pixels.RGBA
	dst := make([]byte, len(src))
	switch {
	case mode == 1:
		for i := 0; i < len(src); i += 4 {
			dst[i] = ^src[i]
			dst[i+1] = ^src[i+1]
			dst[i+2] = ^src[i+2]
			dst[i+3] = src[i+3]
		}
	case mode == 3:
		block := int(cvnsSceneMax32(arg, 1))
		for by := 0; by < h; by += block {
			bh := h - by
			if bh > block {
				bh = block
			}
			for bx := 0; bx < w; bx += block {
				bw := w - bx
				if bw > block {
					bw = block
				}
				pick := ((by+bh-1)*w + (bx + bw - 1)) * 4
				for y := by; y < by+bh; y++ {
					for x := bx; x < bx+bw; x++ {
						d := (y*w + x) * 4
						copy(dst[d:d+4], src[pick:pick+4])
					}
				}
			}
		}
	case mode == 4:
		span := int(cvnsSceneMax32(arg, 0))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				var sum [4]uint32
				neighbors := uint32(0)
				for _, nx := range [2]int{x - span, x + span} {
					if nx >= 0 && nx < w {
						si := (y*w + nx) * 4
						for ch := 0; ch < 4; ch++ {
							sum[ch] += uint32(src[si+ch])
						}
						neighbors++
					}
				}
				if neighbors >= 2 {
					for ch := range sum {
						sum[ch] >>= 1
					}
				}
				center := (y*w + x) * 4
				for ch := 0; ch < 4; ch++ {
					dst[center+ch] = byte((sum[ch] + uint32(src[center+ch])) >> 1)
				}
			}
		}
	case mode == 9:
		rgb := cvnsSceneUnpackRGB(uint32(arg))
		for i := 0; i < len(src); i += 4 {
			avg := (uint32(src[i]) + uint32(src[i+1]) + uint32(src[i+2])) / 3
			dst[i] = byte(avg * uint32(rgb[0]) / 255)
			dst[i+1] = byte(avg * uint32(rgb[1]) / 255)
			dst[i+2] = byte(avg * uint32(rgb[2]) / 255)
			dst[i+3] = src[i+3]
		}
	case mode == 10:
		rad := cvnsSceneMax32(arg&^1, 0)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				var sum [3]uint32
				count := uint32(0)
				for k := -rad; k <= rad; k += 2 {
					nx := int32(x) + k
					if nx >= 0 && int(nx) < w {
						si := (y*w + int(nx)) * 4
						for ch := 0; ch < 3; ch++ {
							sum[ch] += uint32(src[si+ch])
						}
						count++
					}
				}
				d := (y*w + x) * 4
				if count == 0 {
					count = 1
				}
				for ch := 0; ch < 3; ch++ {
					dst[d+ch] = byte(sum[ch] / count)
				}
				dst[d+3] = 255
			}
		}
	case mode >= 11 && mode <= 14:
		radius := cvnsSceneMax32(arg&^1, 0)
		dir := int32(1)
		if mode == 11 || mode == 12 {
			dir = -1
		}
		scaled := mode == 12 || mode == 14
		layer.FilterArg = radius
		cvnsSceneFilterRadial(src, dst, w, h, radius, dir, scaled)
	case mode == 15 || mode == 16:
		radius := cvnsSceneMax32(arg&^1, 0)
		layer.FilterArg = radius
		cvnsSceneFilterSpin(src, dst, w, h, radius, mode == 16)
	default:
		return nil
	}
	img, err := cvnsSceneNewImage(uint32(w), uint32(h), dst)
	if err != nil {
		return err
	}
	layer.Filtered = img
	return nil
}

// cvnsSceneFilterRadial 对应 filter_radial：沿径向采样求平均。
func cvnsSceneFilterRadial(src, dst []byte, w, h int, radius, sign int32, scaled bool) {
	cx := int32(w >> 1)
	cy := int32(h >> 1)
	for y := int32(0); y < int32(h); y++ {
		for x := int32(0); x < int32(w); x++ {
			dIdx := (int(y)*w + int(x)) * 4
			dist := cvnsSceneFloatToInt32(math.Hypot(float64(x-cx), float64(y-cy)))
			if dist <= 0 || cx == 0 {
				copy(dst[dIdx:dIdx+3], src[dIdx:dIdx+3])
				dst[dIdx+3] = 255
				continue
			}
			steps := radius
			if scaled {
				steps = radius*dist/cvnsSceneMax32(cx, 1) + 1
			}
			stepX := sign * ((cx - x) << 10) / dist
			stepY := sign * ((cy - y) << 10) / dist
			px, py := x<<10, y<<10
			var sum [3]uint32
			count := uint32(0)
			for k := int32(0); k <= steps; k++ {
				sx := px >> 10
				sy := py >> 10
				if sx >= 0 && int(sx) < w && sy >= 0 && int(sy) < h {
					si := (int(sy)*w + int(sx)) * 4
					for ch := 0; ch < 3; ch++ {
						sum[ch] += uint32(src[si+ch])
					}
					count++
				}
				px += stepX
				py += stepY
			}
			if count == 0 {
				count = 1
			}
			for ch := 0; ch < 3; ch++ {
				dst[dIdx+ch] = byte(sum[ch] / count)
			}
			dst[dIdx+3] = 255
		}
	}
}

// cvnsSceneFilterSpin 对应 filter_spin：沿极坐标角度采样求平均。
func cvnsSceneFilterSpin(src, dst []byte, w, h int, radius int32, scaled bool) {
	cx := int32(w >> 1)
	cy := int32(h >> 1)
	for y := int32(0); y < int32(h); y++ {
		for x := int32(0); x < int32(w); x++ {
			dIdx := (int(y)*w + int(x)) * 4
			deg, dist := cvnsScenePolarOffset(cx, cy, x, y)
			deg = deg / 100
			if dist <= 0 || cx == 0 {
				copy(dst[dIdx:dIdx+3], src[dIdx:dIdx+3])
				dst[dIdx+3] = 255
				continue
			}
			steps := radius
			if scaled {
				steps = radius*dist/cvnsSceneMax32(cx, 1) + 1
			}
			base := deg + 180 - steps/2
			var sum [3]uint32
			count := uint32(0)
			for k := int32(0); k <= steps; k++ {
				a := cvnsSceneRemEuclid(k+base, 360)
				dx, dy := cvnsSceneSinCosScale(a*100, dist)
				sx := cx - dx
				sy := cy - dy
				if sx >= 0 && int(sx) < w && sy >= 0 && int(sy) < h {
					si := (int(sy)*w + int(sx)) * 4
					for ch := 0; ch < 3; ch++ {
						sum[ch] += uint32(src[si+ch])
					}
					count++
				}
			}
			for ch := 0; ch < 3; ch++ {
				if count != 0 {
					dst[dIdx+ch] = byte(sum[ch] / count)
				}
			}
			dst[dIdx+3] = 255
		}
	}
}

// applySavedEffects 对应 CvnsImageLayer::apply_saved_effects：按保存的字段重放效果。
func (l *cvnsSceneImageLayer) applySavedEffects() error {
	if l.Monochrome != 0x00ffffff {
		cvnsSceneApplyMonochrome(l, l.Monochrome)
	}
	if l.HSLFrom >= 0 && l.HSLTo >= 0 {
		cvnsSceneApplyHSLTint(l, uint32(l.HSLFrom), uint32(l.HSLTo))
	}
	if l.RGBMul >= 0 {
		cvnsSceneApplyRGBMul(l, uint32(l.RGBMul))
	}
	if l.FilterMode != 0 {
		return cvnsSceneApplyFilter(l, l.FilterMode, l.FilterArg)
	}
	return nil
}

// ---------------- 系统命令：CVNS 图像缓冲 ----------------
//
// 对应 cvns.rs handle_image：0x450..0x467、0x618、0x61e/0x61f、0x588/0x589。
// 参数索引：Rust argument(4*n) = Go c.arg(n)。

func (s *Session) cvnsSceneHandleImage(c *callCtx) (bool, error) {
	cv := s.cvnsScene()
	switch c.cmd {
	case 0x450: // create image buffer
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		w, err := c.arg(2)
		if err != nil {
			return false, err
		}
		h, err := c.arg(3)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		img, err := cvnsSceneEmptyRGBA(w, h, 0)
		if err != nil {
			return false, err
		}
		layer := cvnsSceneNewImageLayer([]byte(" "), []byte(" "), img, 0, 0, false)
		layer.HasFill = true
		layer.FillColor = 0
		cv.Images[idx] = cvnsSceneBufferWithBase(layer)
	case 0x451, 0x452, 0x465: // load image / frame / part
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		nameRef, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		name, err := c.m.ResolveString(nameRef)
		if err != nil {
			return false, err
		}
		var (
			part     []byte
			frame    uint32
			hasFrame bool
			useAlpha bool
			img      *format.Image
			pops     int
		)
		switch c.cmd {
		case 0x451:
			a, err := c.arg(3)
			if err != nil {
				return false, err
			}
			useAlpha = a != 0
			img, err = s.cvnsSceneLoad(name)
			if err != nil {
				return false, err
			}
			pops = 3
		case 0x452:
			f, err := c.arg(3)
			if err != nil {
				return false, err
			}
			a, err := c.arg(4)
			if err != nil {
				return false, err
			}
			frame, hasFrame, useAlpha = f, true, a != 0
			img, err = s.cvnsSceneLoadFrame(name, int(f))
			if err != nil {
				return false, err
			}
			pops = 4
		case 0x465:
			p, err := c.arg(3)
			if err != nil {
				return false, err
			}
			a, err := c.arg(4)
			if err != nil {
				return false, err
			}
			part, err = c.m.ResolveString(p)
			if err != nil {
				return false, err
			}
			useAlpha = a != 0
			img, err = s.cvnsSceneLoadPart(name, part)
			if err != nil {
				return false, err
			}
			pops = 4
		}
		if _, err := c.finish(pops); err != nil {
			return false, err
		}
		cv.recordCG(name)
		layer := cvnsSceneNewImageLayer(name, part, img, 0, 0, useAlpha)
		if hasFrame {
			layer.Frame = frame
			layer.HasFrame = true
		}
		cv.Images[idx] = cvnsSceneBufferWithBase(layer)
	case 0x453, 0x464: // load layer image / part
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		layerNo, err := c.arg(2)
		if err != nil {
			return false, err
		}
		dxRaw, err := c.arg(3)
		if err != nil {
			return false, err
		}
		dyRaw, err := c.arg(4)
		if err != nil {
			return false, err
		}
		nameRef, err := c.arg(5)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		if layerNo >= cvnsSceneLayers {
			return false, fmt.Errorf("cmvs: CVNS image layer outside 0..15")
		}
		name, err := c.m.ResolveString(nameRef)
		if err != nil {
			return false, err
		}
		var (
			part     []byte
			useAlpha bool
			img      *format.Image
			pops     int
		)
		if c.cmd == 0x453 {
			a, err := c.arg(6)
			if err != nil {
				return false, err
			}
			useAlpha = a != 0
			img, err = s.cvnsSceneLoad(name)
			if err != nil {
				return false, err
			}
			pops = 6
		} else {
			p, err := c.arg(6)
			if err != nil {
				return false, err
			}
			a, err := c.arg(7)
			if err != nil {
				return false, err
			}
			part, err = c.m.ResolveString(p)
			if err != nil {
				return false, err
			}
			useAlpha = a != 0
			img, err = s.cvnsSceneLoadPart(name, part)
			if err != nil {
				return false, err
			}
			pops = 7
		}
		if cv.Images[idx] == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		if _, err := c.finish(pops); err != nil {
			return false, err
		}
		cv.recordCG(name)
		cv.Images[idx].Layers[layerNo] = cvnsSceneNewImageLayer(name, part, img, int32(dxRaw), int32(dyRaw), useAlpha)
	case 0x455: // release image buffer
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		cv.Images[idx] = nil
	case 0x456: // release all image buffers
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		for i := range cv.Images {
			cv.Images[i] = nil
		}
	case 0x457: // release image layer
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		layerNo, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		if layerNo == 0 || layerNo >= cvnsSceneLayers {
			return false, fmt.Errorf("cmvs: CVNS clear layer outside 1..15")
		}
		buf := cv.Images[idx]
		if buf == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		buf.Layers[layerNo] = nil
		hasOverlay := false
		for i := 1; i < cvnsSceneLayers; i++ {
			if buf.Layers[i] != nil {
				hasOverlay = true
				break
			}
		}
		if !hasOverlay {
			buf.Composited = nil
		}
	case 0x458: // composite image layers
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		buf := cv.Images[idx]
		if buf == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		if _, err := buf.rebuildComposite(); err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
	case 0x45a: // capture screen to image
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := cv.checkImageSlot(slot); err != nil {
			return false, err
		}
		screen, err := s.cvnsSceneCapture(cv)
		if err != nil {
			return false, err
		}
		if err := cv.installCapturedImage(slot, screen); err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(1)
	case 0x45c: // move image slot
		dstRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		srcRaw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		dst, err := cv.checkImageSlot(dstRaw)
		if err != nil {
			return false, err
		}
		src, err := cv.checkImageSlot(srcRaw)
		if err != nil {
			return false, err
		}
		if cv.Images[src] == nil {
			return false, fmt.Errorf("cmvs: CVNS source image slot is empty")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		cv.Images[dst] = cv.Images[src]
		cv.Images[src] = nil
	case 0x45d: // copy image slot
		dstRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		srcRaw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		dst, err := cv.checkImageSlot(dstRaw)
		if err != nil {
			return false, err
		}
		src, err := cv.checkImageSlot(srcRaw)
		if err != nil {
			return false, err
		}
		cloned := cvnsSceneCloneImageBuffer(cv.Images[src])
		if cloned == nil {
			return false, fmt.Errorf("cmvs: CVNS source image slot is empty")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		cv.Images[dst] = cloned
	case 0x45e: // tint image monochrome
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		if err := cv.applyLayerOp(a[0], a[1], func(l *cvnsSceneImageLayer) {
			cvnsSceneApplyMonochrome(l, a[2])
		}); err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
	case 0x45f: // filter image layer
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		if a[1] >= cvnsSceneLayers {
			return false, fmt.Errorf("cmvs: CVNS filter layer outside 0..15")
		}
		idx, err := cv.checkImageSlot(a[0])
		if err != nil {
			return false, err
		}
		buf := cv.Images[idx]
		if buf == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		if l := buf.Layers[a[1]]; l != nil {
			if err := cvnsSceneApplyFilter(l, a[2], int32(a[3])); err != nil {
				return false, err
			}
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
	case 0x461: // tint image HSL
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		if err := cv.applyLayerOp(a[0], a[1], func(l *cvnsSceneImageLayer) {
			cvnsSceneApplyHSLTint(l, a[2], a[3])
		}); err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
	case 0x463: // set layer offset
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		if a[1] >= cvnsSceneLayers {
			return false, fmt.Errorf("cmvs: CVNS layer outside 0..15")
		}
		if err := cv.applyLayerOp(a[0], a[1], func(l *cvnsSceneImageLayer) {
			l.DX = int32(a[2])
			l.DY = int32(a[3])
		}); err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
	case 0x466: // fill image buffer
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		color, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		buf := cv.Images[idx]
		if buf == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		l0 := buf.Layers[0]
		if l0 == nil {
			return false, fmt.Errorf("cmvs: CVNS base layer is empty")
		}
		img, err := cvnsSceneEmptyRGBA(l0.width(), l0.height(), color)
		if err != nil {
			return false, err
		}
		l0.Pixels = img
		l0.HasFill = true
		l0.FillColor = color
		l0.Captured = false
		l0.Filtered = nil
		l0.FilterMode = 0
		l0.Monochrome = 0x00ffffff
		l0.HSLFrom = -1
		l0.HSLTo = -1
		l0.RGBMul = -1
		if _, err := c.finish(2); err != nil {
			return false, err
		}
	case 0x467: // copy image layer
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		dst, err := cv.checkImageSlot(a[0])
		if err != nil {
			return false, err
		}
		src, err := cv.checkImageSlot(a[2])
		if err != nil {
			return false, err
		}
		if a[1] >= cvnsSceneLayers || a[3] >= cvnsSceneLayers {
			return false, fmt.Errorf("cmvs: CVNS copy layer outside 0..15")
		}
		srcBuf := cv.Images[src]
		if srcBuf == nil {
			return false, fmt.Errorf("cmvs: CVNS source image slot is empty")
		}
		var cloned *cvnsSceneImageLayer
		if l := srcBuf.Layers[a[3]]; l != nil {
			ll := *l
			cloned = &ll
		}
		dstBuf := cv.Images[dst]
		if dstBuf == nil {
			return false, fmt.Errorf("cmvs: CVNS destination image slot is empty")
		}
		if cloned != nil {
			cloned.DX = int32(a[4])
			cloned.DY = int32(a[5])
			dstBuf.Layers[a[1]] = cloned
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
	case 0x618: // multiply layer RGB
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		if err := cv.applyLayerOp(a[0], a[1], func(l *cvnsSceneImageLayer) {
			cvnsSceneApplyRGBMul(l, a[2])
		}); err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
	case 0x61e: // load image mask
		slotRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		nameRef, err := c.arg(2)
		if err != nil {
			return false, err
		}
		slot, err := cv.checkImageSlot(slotRaw)
		if err != nil {
			return false, err
		}
		if cv.Images[slot] == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		name, err := c.m.ResolveString(nameRef)
		if err != nil {
			return false, err
		}
		dec, err := s.cvnsSceneLoad(name)
		if err != nil {
			return false, err
		}
		cv.Images[slot].Mask = cvnsSceneMakeMask(name, dec)
		if _, err := c.finish(2); err != nil {
			return false, err
		}
	case 0x61f: // release image mask
		slotRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		slot, err := cv.checkImageSlot(slotRaw)
		if err != nil {
			return false, err
		}
		buf := cv.Images[slot]
		if buf == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		buf.Mask = nil
		if _, err := c.finish(1); err != nil {
			return false, err
		}
	case 0x588: // mask transition sprite
		maskRef, err := c.arg(1)
		if err != nil {
			return false, err
		}
		spriteSlot, err := c.arg(2)
		if err != nil {
			return false, err
		}
		durationMS, err := c.arg(3)
		if err != nil {
			return false, err
		}
		rampMS, err := c.arg(4)
		if err != nil {
			return false, err
		}
		revealRaw, err := c.arg(5)
		if err != nil {
			return false, err
		}
		maskName, err := c.m.ResolveString(maskRef)
		if err != nil {
			return false, err
		}
		loaded, err := s.cvnsSceneLoadOptional(maskName)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		cv.stopMaskTransition()
		ok := false
		if loaded != nil {
			cv.MaskTransition = cvnsSceneNewMaskTransition(uint16(spriteSlot), revealRaw != 0, durationMS, rampMS, loaded)
			ok = true
		}
		if int(spriteSlot) < cvnsSceneSprites && cv.Sprites[spriteSlot] != nil {
			cv.Sprites[spriteSlot].MaskMode = -200
		}
		c.set0b(ok)
	case 0x589: // mask transition capture
		maskRef, err := c.arg(1)
		if err != nil {
			return false, err
		}
		durationMS, err := c.arg(2)
		if err != nil {
			return false, err
		}
		rampMS, err := c.arg(3)
		if err != nil {
			return false, err
		}
		maskName, err := c.m.ResolveString(maskRef)
		if err != nil {
			return false, err
		}
		loaded, err := s.cvnsSceneLoadOptional(maskName)
		if err != nil {
			return false, err
		}
		screen, err := s.cvnsSceneCapture(cv)
		if err != nil {
			return false, err
		}
		ok, err := cv.installMaskCapture(screen, loaded, durationMS, rampMS)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		c.set0b(ok)
	default:
		return false, fmt.Errorf("cmvs: unregistered CVNS image command 0x%x", c.cmd)
	}
	return false, nil
}

// ---------------- 系统命令：CVNS 场景/精灵 ----------------
//
// 对应 cvns.rs handle：0x459/0x45b/0x462/0x61c、精灵 0x470..0x49d、
// 遮罩/淡变/地震控制 0x58a/0x58b/0x58d/0x58f..0x591/0x593/0x595/0x596。

func (s *Session) cvnsSceneHandle(c *callCtx) (bool, error) {
	cv := s.cvnsScene()
	switch c.cmd {
	case 0x459: // query image size
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		var w, h uint32
		ok := false
		if int(slot) < cvnsSceneImages && cv.Images[slot] != nil && cv.Images[slot].base() != nil {
			w = cv.Images[slot].base().width()
			h = cv.Images[slot].base().height()
			ok = true
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if ok {
			c.set0(1)
			c.setResult(1, w)
			c.setResult(2, h)
		} else {
			c.set0(0)
		}
	case 0x45b: // image exists
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		present := cv.Images[idx] != nil
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0b(present)
	case 0x462: // query layer size
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		layerNo, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(slot)
		if err != nil {
			return false, err
		}
		if layerNo >= cvnsSceneLayers {
			return false, fmt.Errorf("cmvs: CVNS image layer outside 0..15")
		}
		buf := cv.Images[idx]
		if buf == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		var w, h uint32
		ok := false
		if l := buf.Layers[layerNo]; l != nil {
			w, h, ok = l.width(), l.height(), true
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if ok {
			c.set0(1)
			c.setResult(1, w)
			c.setResult(2, h)
		} else {
			c.set0(0)
		}
	case 0x61c: // read image pixel
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkImageSlot(a[0])
		if err != nil {
			return false, err
		}
		var l0 *cvnsSceneImageLayer
		if cv.Images[idx] != nil {
			l0 = cv.Images[idx].base()
		}
		if l0 == nil || l0.Pixels == nil {
			return false, fmt.Errorf("cmvs: CVNS image slot is empty")
		}
		x, y := int32(a[1]), int32(a[2])
		var rgb uint32
		if x >= 0 && y >= 0 && uint32(x) < l0.width() && uint32(y) < l0.height() {
			i := (int(y)*int(l0.width()) + int(x)) * 4
			px := l0.Pixels.RGBA
			rgb = cvnsScenePackRGB(px[i], px[i+1], px[i+2])
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		c.set0(rgb)
	case 0x470, 0x471: // create sprite / video sprite
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		kind := cvnsSceneSpriteKindImage
		if c.cmd == 0x471 {
			kind = cvnsSceneSpriteKindVideo
		}
		cv.Sprites[idx] = cvnsSceneNewSprite(kind)
	case 0x472: // create solid rect sprite
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		sp := cvnsSceneNewSprite(cvnsSceneSpriteKindSolidRect)
		sp.SolidColor = a[5]
		sp.SrcRect = [4]int32{0, 0, int32(a[3]), int32(a[4])}
		sp.X, sp.Y = int32(a[1]), int32(a[2])
		sp.W, sp.H = int32(a[3]), int32(a[4])
		sp.Dirty = true
		cv.Sprites[idx] = sp
	case 0x474: // delete sprite
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		cv.Sprites[idx] = nil
	case 0x475: // delete all sprites
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		for i := range cv.Sprites {
			cv.Sprites[i] = nil
		}
	case 0x476, 0x477: // bind sprite source / set sprite rect
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(a[0])
		if err != nil {
			return false, err
		}
		isVideo := cv.Sprites[idx] != nil && cv.Sprites[idx].Kind == cvnsSceneSpriteKindVideo
		if c.cmd == 0x476 && isVideo {
			return false, fmt.Errorf("cmvs: CVNS video sprites are not implemented")
		}
		img := a[1]
		if int(img) >= cvnsSceneImages || cv.Images[img] == nil || cv.Images[img].base() == nil {
			return false, fmt.Errorf("cmvs: CVNS source image slot is empty")
		}
		dims := [2]int32{int32(cv.Images[img].base().width()), int32(cv.Images[img].base().height())}
		sp := cv.Sprites[idx]
		if sp == nil {
			return false, fmt.Errorf("cmvs: CVNS sprite slot is empty")
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		sp.setSrcRect(int16(img), int32(a[2]), int32(a[3]), int32(a[4]), int32(a[5]), dims, c.cmd == 0x476, c.cmd == 0x477)
	case 0x478: // set sprite image slot
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(a[0])
		if err != nil {
			return false, err
		}
		img, err := cv.checkImageSlot(a[1])
		if err != nil {
			return false, err
		}
		if cv.Images[img] == nil {
			return false, fmt.Errorf("cmvs: CVNS source image slot is empty")
		}
		sp := cv.Sprites[idx]
		if sp == nil {
			return false, fmt.Errorf("cmvs: CVNS sprite slot is empty")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.ImageSlot = int16(img)
		sp.Dirty = true
	case 0x479, 0x47a: // set sprite rect position / position
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		x, err := c.arg(2)
		if err != nil {
			return false, err
		}
		y, err := c.arg(3)
		if err != nil {
			return false, err
		}
		pops := 3
		if c.cmd == 0x479 {
			if _, err := c.arg(4); err != nil {
				return false, err
			}
			if _, err := c.arg(5); err != nil {
				return false, err
			}
			pops = 5
		}
		sp, err := cv.requireSpriteMut(slot)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(pops); err != nil {
			return false, err
		}
		sp.X, sp.Y = int32(x), int32(y)
		if c.cmd == 0x479 {
			sp.W = cvnsSceneSatSub32(sp.SrcRect[2], sp.SrcRect[0])
			sp.H = cvnsSceneSatSub32(sp.SrcRect[3], sp.SrcRect[1])
		}
		sp.Dirty = true
	case 0x47b: // set sprite Z priority
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		z := int32(a[1])
		if z >= 0 && z < cvnsSceneZBuckets {
			sp.Z = z
		}
		sp.Dirty = true
	case 0x47c: // set sprite alpha
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.Alpha = uint16(cvnsSceneMinU32(a[1], 256))
		sp.Dirty = true
	case 0x47d: // set sprite blend mode
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.BlendMode = int16(a[1])
		sp.Dirty = true
	case 0x47e: // set sprite color tint
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		sp.Color = a[1] & 0x00ffffff
		sp.ColorStrength = int16(a[2])
		sp.Dirty = true
	case 0x47f: // set sprite origin
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		sp.OriginX, sp.OriginY = int32(a[1]), int32(a[2])
		sp.Dirty = true
	case 0x480: // set sprite rotation
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.Rotation = cvnsSceneWrappingAbs32(int32(a[1])) % 360
		sp.Dirty = true
	case 0x481: // set sprite scale
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		sp.ScaleX, sp.ScaleY = int32(a[1]), int32(a[2])
		sp.Dirty = true
	case 0x482: // set sprite visible
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.Visible = a[1] != 0
		sp.Dirty = true
	case 0x483: // sprite exists
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		present := cv.Sprites[idx] != nil
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0b(present)
	case 0x484, 0x485, 0x486: // query position / size / Z
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		sp := cv.Sprites[idx]
		if sp == nil {
			return false, fmt.Errorf("cmvs: CVNS sprite slot is empty")
		}
		av, bv, cvv := uint32(sp.X), uint32(sp.Y), uint32(sp.Z)
		wv, hv := uint32(sp.W), uint32(sp.H)
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		switch c.cmd {
		case 0x484:
			c.setResult(1, av)
			c.setResult(2, bv)
		case 0x485:
			c.setResult(1, wv)
			c.setResult(2, hv)
		default:
			c.set0(cvv)
		}
	case 0x488: // move sprite slot
		dstRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		srcRaw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		dst, err := cv.checkSpriteSlot(dstRaw)
		if err != nil {
			return false, err
		}
		src, err := cv.checkSpriteSlot(srcRaw)
		if err != nil {
			return false, err
		}
		if cv.Sprites[src] == nil {
			return false, fmt.Errorf("cmvs: CVNS source sprite slot is empty")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		cv.Sprites[dst] = cv.Sprites[src]
		cv.Sprites[src] = nil
	case 0x48b: // set sprite flags
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.Flags = a[1]
		sp.Dirty = true
	case 0x490, 0x491: // set sprite anim frame (with track)
		a := make([]uint32, 11)
		for i := range a {
			v, err := c.arg(i + 1)
			if err != nil {
				return false, err
			}
			a[i] = v
		}
		playlist := int32(-1)
		pops := 11
		if c.cmd == 0x490 {
			v, err := c.arg(12)
			if err != nil {
				return false, err
			}
			playlist = int32(v)
			pops = 12
		}
		if a[1] >= cvnsSceneAnimFrames {
			return false, fmt.Errorf("cmvs: CVNS animation frame outside 0..63")
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(pops); err != nil {
			return false, err
		}
		sp.setAnimFrame(int(a[1]), int16(a[2]), int16(a[3]), int16(a[4]), int16(a[5]), int16(a[6]), int16(a[7]), int16(a[8]), int16(a[9]), int16(a[10]), playlist)
	case 0x492: // start sprite anim
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		track := int16(a[1])
		if track < 0 || int(track) >= cvnsScenePlaylists {
			return false, fmt.Errorf("cmvs: CVNS animation track outside 0..5")
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		sp.startAnim(track)
	case 0x493: // stop sprite anim
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(slot)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		sp.stopAnim()
	case 0x494: // query sprite anim track
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		sp := cv.Sprites[idx]
		if sp == nil {
			return false, fmt.Errorf("cmvs: CVNS sprite slot is empty")
		}
		track := int32(-1)
		if sp.Anim != nil {
			track = int32(sp.Anim.Track)
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(uint32(track))
	case 0x498, 0x49c: // move sprite / curved
		a := make([]uint32, 3)
		for i := range a {
			v, err := c.arg(i + 1)
			if err != nil {
				return false, err
			}
			a[i] = v
		}
		extra := 0
		var ctrlX, ctrlY int32
		if c.cmd == 0x49c {
			x, err := c.arg(4)
			if err != nil {
				return false, err
			}
			y, err := c.arg(5)
			if err != nil {
				return false, err
			}
			ctrlX, ctrlY = int32(x), int32(y)
			extra = 2
		}
		dstAlpha, err := c.arg(4 + extra)
		if err != nil {
			return false, err
		}
		flags, err := c.arg(5 + extra)
		if err != nil {
			return false, err
		}
		showRaw, err := c.arg(6 + extra)
		if err != nil {
			return false, err
		}
		durationMS, err := c.arg(7 + extra)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(7 + extra); err != nil {
			return false, err
		}
		sp.MoveTween = &cvnsSceneMoveTween{
			Active:     true,
			StartX:     sp.X,
			StartY:     sp.Y,
			StartAlpha: int32(sp.Alpha),
			DstX:       int32(a[1]),
			DstY:       int32(a[2]),
			CtrlX:      ctrlX,
			CtrlY:      ctrlY,
			DstAlpha:   int32(dstAlpha),
			Flags:      flags,
			DurationMS: durationMS,
		}
		if showRaw != 0 {
			sp.Visible = true
			sp.Dirty = true
		}
	case 0x499: // finish sprite move
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		remove := cv.Sprites[idx] != nil && cv.Sprites[idx].finishMove()
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if remove {
			cv.Sprites[idx] = nil
		}
	case 0x49b: // query sprite move remaining
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := cv.checkSpriteSlot(slot)
		if err != nil {
			return false, err
		}
		rem := int32(-1)
		if sp := cv.Sprites[idx]; sp != nil && sp.MoveTween != nil {
			rem = int32(cvnsSceneSatSubU32(sp.MoveTween.DurationMS, sp.MoveTween.ElapsedMS))
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(uint32(rem))
	case 0x49d: // sprite reserved stub
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(2); err != nil {
			return false, err
		}
		if _, err := cv.checkSpriteSlot(slot); err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
	case 0x58a: // mask transition remaining
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		rem := uint32(math.MaxUint32)
		if cv.MaskTransition != nil {
			rem = cv.MaskTransition.remaining()
		}
		c.set0(rem)
	case 0x58b: // stop mask transition
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		cv.stopMaskTransition()
	case 0x58d: // start sprite curtain
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		sp, err := cv.requireSpriteMut(a[0])
		if err != nil {
			return false, err
		}
		curtain := cvnsSceneNewCurtain(sp, a[1], a[2], int32(a[3]), a[4], int32(a[5]))
		if curtain == nil {
			return false, fmt.Errorf("cmvs: CVNS curtain exceeds tile limit")
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		if a[1] < 0x100 {
			sp.Visible = true
		}
		sp.Curtain = curtain
	case 0x58f: // start screen fade
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		cv.Fade = &cvnsSceneFade{ToNormal: a[0] != 0, Color: a[1], DurationMS: a[2]}
		c.set0(1)
	case 0x590: // fade remaining
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		rem := uint32(math.MaxUint32)
		if cv.Fade != nil {
			rem = cv.Fade.remaining()
		}
		c.set0(rem)
	case 0x591: // stop fade
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		if f := cv.Fade; f != nil {
			cv.Fade = nil
			cv.ClearColor = f.Color
			cv.LayerFadeAlpha = f.finishAlpha()
		}
	case 0x593: // start quake
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		cv.Quake = cvnsSceneNewQuake(a[0], int32(a[1]), a[2], int32(a[3]))
	case 0x595: // pause quake
		paused, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if cv.Quake != nil {
			cv.Quake.Paused = paused != 0
		}
	case 0x596: // quake remaining
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		rem := int32(-1)
		if q := cv.Quake; q != nil && q.Count != -1 {
			rem = cvnsSceneSatSub32(q.Count, q.StepCount)
		}
		c.set0(uint32(rem))
	default:
		return false, fmt.Errorf("cmvs: unregistered CVNS scene command 0x%x", c.cmd)
	}
	return false, nil
}

// ---------------- 系统命令：CVNS 等待 ----------------
//
// 对应 cvns.rs wait：0x58c/0x58e/0x592/0x594。等待期间命令保持 pending，
// 每帧重新进来判断；完成时按 Rust 的 complete 字节数弹栈。

func (s *Session) cvnsSceneWait(c *callCtx) (bool, error) {
	cv := s.cvnsScene()
	switch c.cmd {
	case 0x58c: // wait mask transition
		allow, err := c.arg(1)
		if err != nil {
			return false, err
		}
		c.set0(0)
		if cv.MaskTransition == nil {
			return c.finish(1)
		}
		if s.cvnsSceneInterrupted(allow, true) {
			cv.stopMaskTransition()
			c.set0(1)
			return c.done(0xc004)
		}
		return c.yield()
	case 0x58e: // wait sprite curtain
		slotRaw, err := c.arg(1)
		if err != nil {
			return false, err
		}
		slot, err := cv.checkSpriteSlot(slotRaw)
		if err != nil {
			return false, err
		}
		allow, err := c.arg(2)
		if err != nil {
			return false, err
		}
		consumeRaw, err := c.arg(3)
		if err != nil {
			return false, err
		}
		c.set0(0)
		active := cv.Sprites[slot] != nil && cv.Sprites[slot].Curtain != nil
		if !active {
			return c.finish(3)
		}
		if s.cvnsSceneInterrupted(allow, consumeRaw != 0) {
			if cv.Sprites[slot] != nil {
				cv.Sprites[slot].finishCurtain()
			}
			c.set0(1)
			return c.done(0xc00c)
		}
		return c.yield()
	case 0x592: // wait fade
		allow, err := c.arg(1)
		if err != nil {
			return false, err
		}
		c.set0(0)
		if cv.Fade == nil {
			return c.finish(1)
		}
		if s.cvnsSceneInterrupted(allow, true) {
			if f := cv.Fade; f != nil {
				cv.Fade = nil
				cv.ClearColor = f.Color
				cv.LayerFadeAlpha = f.finishAlpha()
			}
			c.set0(1)
			return c.done(0xc004)
		}
		return c.yield()
	case 0x594: // wait or stop quake
		waitFlag, err := c.arg(1)
		if err != nil {
			return false, err
		}
		c.set0(0)
		if cv.Quake == nil {
			c.set0(1)
			return c.finish(1)
		}
		if waitFlag != 0 {
			return c.yield()
		}
		cv.Quake = nil
		c.set0(1)
		return c.done(0xc004)
	}
	return false, fmt.Errorf("cmvs: unregistered CVNS wait command 0x%x", c.cmd)
}

// cvnsSceneCommand 按 Rust 的场景分组路由，图像、精灵和等待共用同一状态。
func (s *Session) cvnsSceneCommand(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x408, 0x409, 0x40b, 0x40c, 0x40d:
		return s.cvnsSceneBackdrop(c)
	case 0x450, 0x451, 0x452, 0x453, 0x455, 0x456, 0x457, 0x458, 0x45a, 0x45c, 0x45d, 0x45e,
		0x45f, 0x461, 0x463, 0x464, 0x465, 0x466, 0x467, 0x588, 0x589, 0x618, 0x61e, 0x61f:
		return s.cvnsSceneHandleImage(c)
	case 0x58c, 0x58e, 0x592, 0x594:
		return s.cvnsSceneWait(c)
	default:
		return s.cvnsSceneHandle(c)
	}
}

// cvnsSceneBackdrop 对应 SceneHost::handle_cvns_backdrop。脏区命令仍消耗参数，
// 软件合成每次重绘完整帧，因此无需登记设备侧脏区。
func (s *Session) cvnsSceneBackdrop(c *callCtx) (bool, error) {
	cv := s.cvnsScene()
	switch c.cmd {
	case 0x408, 0x40b:
		value, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if c.cmd == 0x408 {
			cv.BackdropEnabled = value != 0
		} else {
			cv.ClearColor = value
		}
	case 0x409:
		args, err := c.args(2)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		cv.LayerFadeAlpha = uint16(min(args[0], 256))
		cv.ClearColor = args[1]
		cv.Fade = nil
	case 0x40c:
		if _, err := c.args(4); err != nil {
			return false, err
		}
		return c.finish(4)
	case 0x40d:
		return c.finish(0)
	}
	s.beatDirty()
	return false, nil
}

// ---------------- 输入中断 ----------------
//
// Rust 的 cvns_interrupted 依赖 ActionInput 的 cvns_holds/cvns_edges 表与
// SkipGate。本会话只保存了动作按住/按下沿（heldAct/pressedAct/releasedAct）、
// cvnsWheel 与 cvnsEdges，因此按语义逐位映射；Ctrl 在 PressKey 里被近似为
// Shift 位，所以位 2/3 共用 actionShift。

// cvnsSceneSkipHeld 对应 ActionInput::cvns_skip_held（sub_41cf90）。
func (s *Session) cvnsSceneSkipHeld() bool {
	return s.heldAct[actionSkipKey] || s.heldAct[actionShift]
}

// cvnsSceneWaitInterrupt 移植 ActionInput::cvns_wait_interrupt（sub_46f6e0）：
// mask 位 0/1 是滚轮方向，位 2..7 是按住键，位 8..23 是按键沿，位 26/27 是鼠标左右键沿。
func (s *Session) cvnsSceneWaitInterrupt(mask uint32, consume bool) bool {
	hit := false
	if mask&1 != 0 && s.cvnsWheel < 0 {
		if consume {
			s.cvnsWheel = 0
		}
		hit = true
	}
	if mask&2 != 0 && s.cvnsWheel > 0 {
		if consume {
			s.cvnsWheel = 0
		}
		hit = true
	}
	enterEdge := s.pressedAct[actionEnter] || s.releasedAct[actionEnter]
	holds := [6]struct {
		bit  uint32
		held bool
	}{
		{1 << 2, s.heldAct[actionShift]},   // Ctrl（近似）
		{1 << 3, s.heldAct[actionShift]},   // Shift
		{1 << 4, s.heldAct[actionSkipKey]}, // Esc
		{1 << 5, enterEdge},                // Enter
		{1 << 6, enterEdge},                // Space
		{1 << 7, s.cvnsEdges&(1<<4) != 0},  // PgUp
	}
	for i, slot := range holds {
		if mask&slot.bit == 0 || !slot.held {
			continue
		}
		if consume {
			switch i {
			case 3, 4:
				s.pressedAct[actionEnter] = false
				s.releasedAct[actionEnter] = false
			case 5:
				s.cvnsEdges &^= 1 << 4
			}
		}
		hit = true
	}
	edgeBits := mask & 0x00ffff00
	if s.cvnsEdges&edgeBits != 0 {
		if consume {
			s.cvnsEdges &^= edgeBits
		}
		hit = true
	}
	if mask&(1<<26) != 0 && (s.pressedAct[actionLeft] || s.releasedAct[actionLeft]) {
		if consume {
			s.pressedAct[actionLeft] = false
			s.releasedAct[actionLeft] = false
		}
		hit = true
	}
	if mask&(1<<27) != 0 && (s.pressedAct[actionRight] || s.releasedAct[actionRight]) {
		if consume {
			s.pressedAct[actionRight] = false
			s.releasedAct[actionRight] = false
		}
		hit = true
	}
	return hit
}

// cvnsSceneInterrupted 对应 cvns_interrupted：效果关闭或跳过按住时直接命中，
// 否则查输入掩码。
func (s *Session) cvnsSceneInterrupted(allowMask uint32, consume bool) bool {
	if allowMask != 0 && !s.effectsOn {
		return true
	}
	if allowMask != 0 && (s.flags.skip || s.cvnsSceneSkipHeld()) {
		return true
	}
	return s.cvnsSceneWaitInterrupt(allowMask, consume)
}

// ---------------- 图像装载 ----------------

// cvnsSceneLoad 对应 image::load（整图）。找不到或解码为空都算命令错误。
func (s *Session) cvnsSceneLoad(name []byte) (*format.Image, error) {
	img, found, err := s.loadImage(name)
	if err != nil {
		return nil, err
	}
	if !found || img == nil {
		return nil, fmt.Errorf("cmvs: failed to load CVNS image")
	}
	return img, nil
}

// cvnsSceneLoadOptional 对应 0x588 的 Option 版本：找不到返回 nil，不报错。
func (s *Session) cvnsSceneLoadOptional(name []byte) (*format.Image, error) {
	img, _, err := s.loadImage(name)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// cvnsSceneLoadFrame 对应 image::load_frame：PB2 多帧资源按帧解码，其它格式退回整图。
func (s *Session) cvnsSceneLoadFrame(name []byte, frame int) (*format.Image, error) {
	data, ok, err := s.readImageBytes(name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("cmvs: failed to load CVNS image frame")
	}
	var img *format.Image
	if len(data) >= 4 && string(data[:4]) == "PB2A" {
		img, err = format.DecodePB2Frame(data, frame)
	} else {
		img, err = format.DecodeImage(data)
	}
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("cmvs: failed to load CVNS image frame")
	}
	return img, nil
}

// cvnsSceneLoadPart 对应 image::load_part：PB2 多部件资源按部件名解码，其它格式退回整图。
func (s *Session) cvnsSceneLoadPart(name, part []byte) (*format.Image, error) {
	data, ok, err := s.readImageBytes(name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("cmvs: failed to load CVNS image part")
	}
	var img *format.Image
	if len(data) >= 4 && string(data[:4]) == "PB2A" {
		img, err = format.DecodePB2Part(data, part)
	} else {
		img, err = format.DecodeImage(data)
	}
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("cmvs: failed to load CVNS image part")
	}
	return img, nil
}

// cvnsSceneCapture 渲染当前 CVNS 场景（0x45a/0x589 的 cvns::render 调用）。
func (s *Session) cvnsSceneCapture(cv *cvnsSceneState) (*format.Image, error) {
	return cvnsSceneRender(cv, cv.BackdropEnabled, cv.ClearColor, cv.LayerFadeAlpha, s.screenW, s.screenH)
}

// ---------------- 软件光栅化（抓屏用） ----------------
//
// 对应 render/scene_render/cvns.rs 的 CPU 路径：去掉 Layer/queue 中间层，直接写 RGBA
// 位图。只覆盖 CVNS 精灵本身的合成（抓屏 0x45a/0x589 所需），不含附加窗口对象。

func cvnsSceneMinU16(a, b uint16) uint16 {
	if a < b {
		return a
	}
	return b
}

func cvnsSceneFloatToInt64(f float64) int64 {
	if math.IsNaN(f) {
		return 0
	}
	if f >= math.MaxInt64 {
		return math.MaxInt64
	}
	if f <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(f)
}

// cvnsSceneShade 对应 ShadeParams：alpha、着色、权重与加性混合标志。
type cvnsSceneShade struct {
	Alpha    uint16
	Tint     [3]byte
	Weight   uint16
	Additive bool
}

// cvnsSceneResolveShadeParams 对应 resolve_shade_params：淡变与精灵自身着色的合成。
func cvnsSceneResolveShadeParams(alpha uint16, color uint32, colorStrength int16, blendMode int16, exemptFade bool, fadeColor uint32, fadeLevel uint16) cvnsSceneShade {
	spStrength := uint16(cvnsSceneClampInt32(int32(colorStrength), 0, 256))
	spRGB := cvnsSceneUnpackRGB(color)
	fdRGB := cvnsSceneUnpackRGB(fadeColor)
	var tint [3]byte
	var weight uint16
	switch {
	case exemptFade || fadeLevel >= 256:
		tint, weight = spRGB, spStrength
	case fadeLevel == 0:
		tint, weight = fdRGB, 0
	case spStrength == 256:
		tint, weight = fdRGB, fadeLevel
	default:
		inv := int32(256 - fadeLevel)
		for i := 0; i < 3; i++ {
			sv, fv := int32(spRGB[i]), int32(fdRGB[i])
			tint[i] = byte(cvnsSceneClampInt32(sv+((inv*(fv-sv))>>8), 0, 255))
		}
		// Rust: sp_strength.saturating_sub((inv * sp_strength) >> 8)
		sub := uint16((uint32(inv) * uint32(spStrength)) >> 8)
		if sub > spStrength {
			weight = 0
		} else {
			weight = spStrength - sub
		}
	}
	return cvnsSceneShade{
		Alpha:    cvnsSceneMinU16(alpha, 256),
		Tint:     tint,
		Weight:   weight,
		Additive: blendMode == 1,
	}
}

// cvnsSceneResolveShade 对应 resolve_shade。
func cvnsSceneResolveShade(sp *cvnsSceneSprite, fadeColor uint32, fadeLevel uint16) cvnsSceneShade {
	return cvnsSceneResolveShadeParams(sp.Alpha, sp.Color, sp.ColorStrength, sp.BlendMode, sp.Flags&1 != 0, fadeColor, fadeLevel)
}

// cvnsSceneApplyTint 对应 apply_tint。
func cvnsSceneApplyTint(rgb [3]byte, shade cvnsSceneShade) [3]byte {
	if shade.Weight >= 256 {
		return rgb
	}
	if shade.Weight == 0 {
		return shade.Tint
	}
	w := shade.Weight
	inv := 256 - w
	var out [3]byte
	for i := 0; i < 3; i++ {
		out[i] = byte((uint16(w)*uint16(rgb[i]) + uint16(inv)*uint16(shade.Tint[i])) >> 8)
	}
	return out
}

// cvnsSceneBlendPixel 对应 blend_pixel：普通 alpha 混合或加性混合。
func cvnsSceneBlendPixel(dst []byte, srcRGB [3]byte, srcAlpha uint16, shade cvnsSceneShade) {
	if srcAlpha == 0 || shade.Alpha == 0 {
		return
	}
	effA := shade.Alpha
	if srcAlpha != 255 {
		effA = uint16((uint32(shade.Alpha) * uint32(srcAlpha)) >> 8)
	}
	if effA == 0 {
		return
	}
	col := cvnsSceneApplyTint(srcRGB, shade)
	if shade.Additive {
		for ch := 0; ch < 3; ch++ {
			add := uint16(col[ch])
			if effA < 256 {
				add = uint16((uint32(effA) * uint32(col[ch])) >> 8)
			}
			v := uint16(dst[ch]) + add
			if v > 255 {
				v = 255
			}
			dst[ch] = byte(v)
		}
		return
	}
	if effA >= 256 {
		dst[0], dst[1], dst[2] = col[0], col[1], col[2]
		dst[3] = 255
		return
	}
	inv := 256 - effA
	for ch := 0; ch < 3; ch++ {
		dst[ch] = byte((uint32(inv)*uint32(dst[ch]) + uint32(effA)*uint32(col[ch])) >> 8)
	}
	dst[3] = 255
}

// cvnsSceneRender 对应 render：清幕布后按 z 逆序（稳定）合成所有可见精灵。
func cvnsSceneRender(cv *cvnsSceneState, backdropEnabled bool, fadeColor uint32, fadeLevel uint16, width, height int) (*format.Image, error) {
	size := uint64(width) * uint64(height) * 4
	if width <= 0 || height <= 0 || size > cvnsSceneMaxPayload {
		return nil, fmt.Errorf("cmvs: CVNS scene surface exceeds byte limit")
	}
	dst := make([]byte, size)
	cvnsSceneRenderInto(dst, cv, backdropEnabled, fadeColor, fadeLevel, width, height)
	return &format.Image{W: width, H: height, RGBA: dst}, nil
}

func cvnsSceneRenderInto(dst []byte, cv *cvnsSceneState, backdropEnabled bool, fadeColor uint32, fadeLevel uint16, width, height int) {
	var r, g, b byte
	if backdropEnabled {
		rgb := cvnsSceneUnpackRGB(fadeColor)
		r, g, b = rgb[0], rgb[1], rgb[2]
	}
	for i := 0; i < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = r, g, b, 255
	}
	// 与 prepare() 一致：倒序收集后按 z 降序稳定排序（同 z 时槽号大的先画、在下面）。
	type cvnsSceneEntry struct {
		z    int32
		slot int
	}
	order := make([]cvnsSceneEntry, 0, 16)
	for slot := cvnsSceneSprites - 1; slot >= 0; slot-- {
		sp := cv.Sprites[slot]
		if sp == nil || !sp.Visible || sp.FinishedDelete || sp.Z < 0 || sp.Z >= cvnsSceneZBuckets {
			continue
		}
		order = append(order, cvnsSceneEntry{z: sp.Z, slot: slot})
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].z > order[j].z })
	for _, e := range order {
		cvnsSceneDrawSprite(dst, width, height, cv, cv.Sprites[e.slot], fadeColor, fadeLevel)
	}
}

// cvnsSceneDrawSprite 对应 draw_sprite。
func cvnsSceneDrawSprite(dst []byte, fbW, fbH int, cv *cvnsSceneState, sp *cvnsSceneSprite, fadeColor uint32, fadeLevel uint16) {
	if sp.Alpha == 0 && sp.MaskMode < 0 {
		return
	}
	shade := cvnsSceneResolveShade(sp, fadeColor, fadeLevel)
	var qoff [2]int32
	if sp.Flags&8 == 0 && cv.Quake != nil {
		qoff = cv.Quake.offsetFor(false)
	}
	if sp.Kind == cvnsSceneSpriteKindSolidRect {
		if sp.Alpha == 0 {
			return
		}
		cvnsSceneDrawSolidRect(dst, fbW, fbH, sp, sp.SolidColor, qoff, shade)
		return
	}
	if sp.Kind == cvnsSceneSpriteKindVideo {
		return
	}
	imgIdx := sp.ImageSlot
	if imgIdx < 0 || int(imgIdx) >= cvnsSceneImages {
		return
	}
	buf := cv.Images[imgIdx]
	if buf == nil {
		return
	}
	if sp.Curtain != nil {
		for i := range sp.Curtain.Tiles {
			tile := sp.Curtain.Tiles[i]
			tileShade := shade
			tileShade.Alpha = cvnsSceneMinU16(tile.Alpha, 256)
			cvnsSceneDrawImageTile(dst, fbW, fbH, buf, &tile, qoff, tileShade, nil, nil)
		}
		return
	}
	var transMask *cvnsSceneMaskTransition
	if sp.MaskMode == -200 {
		transMask = cv.MaskTransition
	}
	var slotMask *cvnsSceneImageBuffer
	if sp.MaskMode >= 0 && int(sp.MaskMode) < cvnsSceneImages {
		slotMask = cv.Images[sp.MaskMode]
	}
	if sp.ScaleX == 1000 && sp.ScaleY == 1000 && sp.Rotation == 0 {
		tile := cvnsSceneCurtainTile{
			SX:    sp.SrcRect[0],
			SY:    sp.SrcRect[1],
			EX:    sp.SrcRect[2],
			EY:    sp.SrcRect[3],
			DX:    cvnsSceneSatSub32(sp.X, sp.OriginX),
			DY:    cvnsSceneSatSub32(sp.Y, sp.OriginY),
			Alpha: sp.Alpha,
		}
		cvnsSceneDrawImageTile(dst, fbW, fbH, buf, &tile, qoff, shade, transMask, slotMask)
	} else if sp.ScaleX != 0 && sp.ScaleY != 0 {
		cvnsSceneDrawImageTransformed(dst, fbW, fbH, buf, sp, qoff, shade)
	}
}

// cvnsSceneDrawSolidRect 对应 draw_solid_rect：纯色矩形按缩放/原点展开。
func cvnsSceneDrawSolidRect(dst []byte, fbW, fbH int, sp *cvnsSceneSprite, color uint32, qoff [2]int32, shade cvnsSceneShade) {
	rgb := cvnsSceneUnpackRGB(color)
	sx, sy := int64(sp.SrcRect[0]), int64(sp.SrcRect[1])
	ex, ey := int64(sp.SrcRect[2]), int64(sp.SrcRect[3])
	sw, sh := ex-sx, ey-sy
	if sw <= 0 || sh <= 0 || sp.ScaleX == 0 || sp.ScaleY == 0 {
		return
	}
	dx0 := int64(qoff[0]) + int64(sp.X) - int64(sp.OriginX)*int64(sp.ScaleX)/1000
	dy0 := int64(qoff[1]) + int64(sp.Y) - int64(sp.OriginY)*int64(sp.ScaleY)/1000
	dw := sw * int64(sp.ScaleX) / 1000
	dh := sh * int64(sp.ScaleY) / 1000
	x0 := cvnsSceneMax64(dx0, 0)
	y0 := cvnsSceneMax64(dy0, 0)
	x1 := cvnsSceneMin64(dx0+dw, int64(fbW))
	y1 := cvnsSceneMin64(dy0+dh, int64(fbH))
	if x1 <= x0 || y1 <= y0 {
		return
	}
	for y := y0; y < y1; y++ {
		row := int(y) * fbW
		for x := x0; x < x1; x++ {
			di := (row + int(x)) * 4
			if shade.Alpha == 256 && !shade.Additive {
				col := cvnsSceneApplyTint(rgb, shade)
				dst[di], dst[di+1], dst[di+2], dst[di+3] = col[0], col[1], col[2], 255
			} else {
				cvnsSceneBlendPixel(dst[di:di+4], rgb, 255, shade)
			}
		}
	}
}

// cvnsSceneClipTile 对应 draw_rgba_tile 内部的 clip 闭包：
// 返回 (源起点, 目标起点, 目标终点, 是否非空)。
func cvnsSceneClipTile(start, end int32, dest int64, image, screen int32) (int32, int32, int32, bool) {
	st := int64(start)
	first := int64(0)
	if -st > first {
		first = -st
	}
	if -dest > first {
		first = -dest
	}
	last := int64(end)
	if int64(image) < last {
		last = int64(image)
	}
	last -= st
	if int64(screen)-dest < last {
		last = int64(screen) - dest
	}
	if first < last {
		return int32(st + first), int32(dest + first), int32(dest + last), true
	}
	return 0, 0, 0, false
}

// cvnsSceneDrawImageTile 对应 draw_image_tile：取显示像素与遮罩后画一块贴图。
func cvnsSceneDrawImageTile(dst []byte, fbW, fbH int, buf *cvnsSceneImageBuffer, tile *cvnsSceneCurtainTile, qoff [2]int32, shade cvnsSceneShade, transMask *cvnsSceneMaskTransition, slotMask *cvnsSceneImageBuffer) {
	img := buf.displayPixels()
	if img == nil {
		return
	}
	useAlpha := buf.base() != nil && buf.base().UseAlpha
	var slotImg *format.Image
	if slotMask != nil {
		slotImg = slotMask.displayPixels()
	}
	cvnsSceneDrawRGBATile(dst, fbW, fbH, img, useAlpha, tile, qoff, shade, buf.Mask, transMask, slotImg)
}

// cvnsSceneDrawRGBATile 对应 draw_rgba_tile + render_tile。
func cvnsSceneDrawRGBATile(dst []byte, fbW, fbH int, img *format.Image, useAlpha bool, tile *cvnsSceneCurtainTile, qoff [2]int32, shade cvnsSceneShade, imgMask *cvnsSceneMaskLayer, transMask *cvnsSceneMaskTransition, slotMask *format.Image) {
	sx0, dx0, dx1, ok := cvnsSceneClipTile(tile.SX, tile.EX, int64(tile.DX)+int64(qoff[0]), int32(img.W), int32(fbW))
	if !ok {
		return
	}
	sy0, dy0, dy1, ok := cvnsSceneClipTile(tile.SY, tile.EY, int64(tile.DY)+int64(qoff[1]), int32(img.H), int32(fbH))
	if !ok {
		return
	}
	if shade.Alpha == 0 && transMask == nil {
		return
	}
	iw := img.W
	// 快速路径：无 alpha、无着色、无遮罩时直接整行拷贝。
	if !useAlpha && shade.Alpha == 256 && shade.Weight == 256 && !shade.Additive && imgMask == nil && transMask == nil && slotMask == nil {
		bytesPerRow := int(dx1-dx0) * 4
		for row := dy0; row < dy1; row++ {
			sy := sy0 + row - dy0
			si := (int(sy)*iw + int(sx0)) * 4
			di := (int(row)*fbW + int(dx0)) * 4
			copy(dst[di:di+bytesPerRow], img.RGBA[si:si+bytesPerRow])
			for p := di + 3; p < di+bytesPerRow; p += 4 {
				dst[p] = 255
			}
		}
		return
	}
	for row := dy0; row < dy1; row++ {
		sy := sy0 + row - dy0
		for col := dx0; col < dx1; col++ {
			sx := sx0 + col - dx0
			si := (int(sy)*iw + int(sx)) * 4
			di := (int(row)*fbW + int(col)) * 4
			if transMask != nil {
				mx := sx
				if mw := int32(transMask.Width) - 1; mx > mw {
					mx = mw
				}
				my := sy
				if mh := int32(transMask.Height) - 1; my > mh {
					my = mh
				}
				mVal := transMask.Mask[int(my)*int(transMask.Width)+int(mx)]
				maskAlpha := transMask.alphaAt(mVal)
				if maskAlpha != 0 {
					mShade := shade
					mShade.Alpha = maskAlpha
					cvnsSceneBlendPixel(dst[di:di+4], [3]byte{img.RGBA[si], img.RGBA[si+1], img.RGBA[si+2]}, 255, mShade)
				}
				continue
			}
			srcA := uint16(255)
			if useAlpha {
				srcA = uint16(img.RGBA[si+3])
			}
			if imgMask != nil && row < int32(imgMask.Height) && col < int32(imgMask.Width) {
				ma := uint16(imgMask.Data[int(row)*int(imgMask.Width)+int(col)])
				srcA = (srcA * ma) >> 8
			}
			if slotMask != nil && uint32(sx) < uint32(slotMask.W) && uint32(sy) < uint32(slotMask.H) {
				mIdx := (int(sy)*slotMask.W + int(sx)) * 4
				ma := uint16(slotMask.RGBA[mIdx])
				srcA = (srcA * ma) >> 8
			}
			cvnsSceneBlendPixel(dst[di:di+4], [3]byte{img.RGBA[si], img.RGBA[si+1], img.RGBA[si+2]}, srcA, shade)
		}
	}
}

// cvnsSceneDrawImageTransformed 对应 draw_image_transformed。
func cvnsSceneDrawImageTransformed(dst []byte, fbW, fbH int, buf *cvnsSceneImageBuffer, sp *cvnsSceneSprite, qoff [2]int32, shade cvnsSceneShade) {
	img := buf.displayPixels()
	if img == nil {
		return
	}
	useAlpha := buf.base() != nil && buf.base().UseAlpha
	cvnsSceneDrawRGBATransformed(dst, fbW, fbH, img, useAlpha, sp.SrcRect, sp.X, sp.Y, sp.OriginX, sp.OriginY, sp.ScaleX, sp.ScaleY, sp.Rotation, qoff, shade)
}

// cvnsSceneDrawRGBATransformed 对应 draw_rgba_transformed：
// 用 10 位定点数建立目标像素到源 UV 的仿射映射（逆映射），支持缩放与旋转。
func cvnsSceneDrawRGBATransformed(dst []byte, fbW, fbH int, img *format.Image, useAlpha bool, srcRect [4]int32, pivX, pivY, originX, originY, scaleX, scaleY, rotation int32, qoff [2]int32, shade cvnsSceneShade) {
	sx0, sy0 := srcRect[0], srcRect[1]
	sx1, sy1 := srcRect[2], srcRect[3]
	sw, sh := sx1-sx0, sy1-sy0
	if sw <= 0 || sh <= 0 {
		return
	}
	avgScale := cvnsSceneMax32((scaleX+scaleY)/2, 1)
	var dstLeft, dstTop, dstW, dstH int32
	var stepXX, stepXY, stepYX, stepYY int64
	var baseU, baseV int64
	if rotation == 0 {
		dstLeft = cvnsSceneSatAdd32(qoff[0], pivX-scaleX*originX/1000)
		dstTop = cvnsSceneSatAdd32(qoff[1], pivY-scaleY*originY/1000)
		dstW = sw * scaleX / 1000
		dstH = sh * scaleY / 1000
		stepXX = int64(1_024_000 / cvnsSceneMax32(scaleX, 1))
		stepYY = int64(1_024_000 / cvnsSceneMax32(scaleY, 1))
	} else {
		rev := float64(360-rotation) / 180.0 * math.Pi
		fwd := float64(rotation) / 180.0 * math.Pi
		sinR := cvnsSceneFloatToInt64(math.Sin(rev) * 1024.0)
		cosR := cvnsSceneFloatToInt64(math.Cos(rev) * 1024.0)
		sinF := cvnsSceneFloatToInt32(math.Sin(fwd) * 1024.0)
		cosF := cvnsSceneFloatToInt32(math.Cos(fwd) * 1024.0)
		avg := int64(avgScale)
		stepXX = 1000 * cosR / avg
		stepXY = 1000 * sinR / avg
		stepYX = 1000 * cvnsSceneFloatToInt64(math.Cos(math.Pi/2+rev)*1024.0) / avg
		stepYY = 1000 * cvnsSceneFloatToInt64(math.Sin(math.Pi/2+rev)*1024.0) / avg
		side := cvnsSceneMax32(sw, sh)
		boxX := pivX - originX
		if sw <= sh {
			boxX = (pivX - originX) - (sh-sw)/2
		}
		boxY := pivY - originY
		if sw > sh {
			boxY = (pivY - originY) - (sw-sh)/2
		}
		minX, minY := int32(9999), int32(9999)
		maxX, maxY := int32(0), int32(0)
		corners := [4][2]int32{
			{boxX, boxY},
			{boxX + side, boxY},
			{boxX, boxY + side},
			{boxX + side, boxY + side},
		}
		for _, corner := range corners {
			cx, cy := corner[0], corner[1]
			rx := pivX + ((cosF*(cx-pivX) - sinF*(cy-pivY) + 512) >> 10)
			ry := pivY + ((sinF*(cx-pivX) + cosF*(cy-pivY) + 512) >> 10)
			if rx < minX {
				minX = rx
			}
			if ry < minY {
				minY = ry
			}
			if rx > maxX {
				maxX = rx
			}
			if ry > maxY {
				maxY = ry
			}
		}
		bw := maxX - minX
		bh := maxY - minY
		baseU = (int64(sw/2) << 10) + cosR*int64(-(bw/2)) - sinR*int64(-(bh/2))
		baseV = (int64(sh/2) << 10) + cosR*int64(-(bh/2)) + sinR*int64(-(bw/2))
		dstLeft = cvnsSceneSatAdd32(qoff[0], pivX-avgScale*(pivX-minX)/1000)
		dstTop = cvnsSceneSatAdd32(qoff[1], pivY-avgScale*(pivY-minY)/1000)
		dstW = avgScale*bw/1000 + 1
		dstH = avgScale*bh/1000 + 1
	}
	x0 := dstLeft
	y0 := dstTop
	x1 := cvnsSceneMin32(cvnsSceneSatAdd32(dstLeft, dstW), int32(fbW))
	y1 := cvnsSceneMin32(cvnsSceneSatAdd32(dstTop, dstH), int32(fbH))
	var clipX, clipY int64
	if x0 < 0 {
		clipX = -int64(x0)
		x0 = 0
	}
	if y0 < 0 {
		clipY = -int64(y0)
		y0 = 0
	}
	if x1 <= x0 || y1 <= y0 {
		return
	}
	baseU += stepXX*clipX + stepYX*clipY
	baseV += stepXY*clipX + stepYY*clipY
	if shade.Alpha == 0 {
		return
	}
	cvnsSceneRenderTransformed(dst, fbW, x0, y0, x1, y1, img, srcRect, baseU, baseV, stepXX, stepXY, stepYX, stepYY, useAlpha, shade)
}

// cvnsSceneRenderTransformed 对应 render_transformed。
func cvnsSceneRenderTransformed(dst []byte, fbW int, x0, y0, x1, y1 int32, img *format.Image, srcRect [4]int32, baseU, baseV, stepXX, stepXY, stepYX, stepYY int64, useAlpha bool, shade cvnsSceneShade) {
	sx0, sy0 := srcRect[0], srcRect[1]
	sx1, sy1 := srcRect[2], srcRect[3]
	iw, ih := int32(img.W), int32(img.H)
	cols := x1 - x0
	rows := y1 - y0
	for r := int32(0); r < rows; r++ {
		u, v := baseU, baseV
		dy := y0 + r
		for col := int32(0); col < cols; col++ {
			sx := sx0 + int32(u>>10)
			sy := sy0 + int32(v>>10)
			if sx >= sx0 && sx < sx1 && sy >= sy0 && sy < sy1 && sx >= 0 && sx < iw && sy >= 0 && sy < ih {
				si := (int(sy)*int(iw) + int(sx)) * 4
				di := (int(dy)*fbW + int(x0+col)) * 4
				srcA := uint16(255)
				if useAlpha {
					srcA = uint16(img.RGBA[si+3])
				}
				cvnsSceneBlendPixel(dst[di:di+4], [3]byte{img.RGBA[si], img.RGBA[si+1], img.RGBA[si+2]}, srcA, shade)
			}
			u += stepXX
			v += stepXY
		}
		baseU += stepYX
		baseV += stepYY
	}
}
