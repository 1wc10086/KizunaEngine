// 相机与视口：对应 Rust render/camera.rs、render/camera/view.rs、render/viewport.rs。
//
// 实现范围：屏幕相机投影（类型 1/2/3）、相机补间推进、设备视图的 LookAtLH 基与
// 透视投影、世界空间 billboard 投影，以及逻辑画面到设备画面的视口映射。
// VM 命令分派与快照序列化由 session 的 dispatch/save 文件负责，这里只做纯计算。
//
// 所有新符号以 cam 前缀，避免与同包其它移植文件重名。cameraState 的 words/floats
// 分工见 scene.go：dispatch 把常用几何量写进 floats，其余槽位仍在 words。
package session

import (
	"fmt"
	"math"
)

// camPi 与 Rust std::f32::consts::PI 同值（f32 精度的圆周率）。
const camPi float32 = math.Pi

// camMaxPayload 与 format 包的 CMVS 负载上限一致（512MiB）。
const camMaxPayload = 512 << 20

// ---------------- 视口（viewport.rs） ----------------

// camUnscaledOrigin 是宿主专用的“不缩放全屏画布放在 (0,0)”模式。
// cmvs-20070119 0x409b50；脚本可见的 aspect mode 仍限制在 0..3。
const camUnscaledOrigin uint32 = 4

// camPresentationMode：软件桌面的呈现模式选择（全屏开关 × 缩放开关）。
func camPresentationMode(fullscreen, scaling bool, aspectMode uint32) uint32 {
	if !fullscreen {
		return 1
	}
	if scaling {
		return aspectMode
	}
	return 0
}

// camPresentationModeWithFullMove：legacy WINDOW_FULL_MOVE_USE 打开时使用不缩放原点模式。
func camPresentationModeWithFullMove(fullscreen, scaling bool, aspectMode uint32, fullMove bool) uint32 {
	if fullscreen && !scaling && fullMove {
		return camUnscaledOrigin
	}
	return camPresentationMode(fullscreen, scaling, aspectMode)
}

// camViewport 对应 Rust Viewport：source 到 target 的呈现矩形。
type camViewport struct {
	Left   int64
	Top    int64
	Width  uint32
	Height uint32
	Source [2]uint32
	Target [2]uint32
}

// camNewViewport 用 13 位定点缩放计算呈现矩形：
// contain 模式居中（无符号），cover 模式可越界（有符号）。mode 0 在画面放得下时保持原尺寸。
func camNewViewport(source, target [2]uint32, mode uint32) (camViewport, error) {
	if source[0] == 0 || source[1] == 0 ||
		target[0] == 0 || target[1] == 0 ||
		mode > camUnscaledOrigin ||
		uint64(source[0])*uint64(source[1]) > uint64(camMaxPayload)/4 ||
		uint64(target[0])*uint64(target[1]) > uint64(camMaxPayload)/4 {
		return camViewport{}, fmt.Errorf("invalid display viewport")
	}
	sw, sh := uint64(source[0]), uint64(source[1])
	tw, th := uint64(target[0]), uint64(target[1])
	origin := mode == camUnscaledOrigin
	if origin {
		mode = 0
	}
	if mode == 0 && (tw < sw || th < sh) {
		mode = 1
	}
	var w, h uint64
	switch mode {
	case 0:
		w, h = sw, sh
	case 3:
		w, h = tw, th
	default:
		rx := (tw << 13) / sw
		ry := (th << 13) / sh
		if rx == ry {
			w, h = tw, th
		} else if (mode == 1 && rx < ry) || (mode == 2 && rx > ry) {
			w, h = tw, (rx*sh)>>13
		} else {
			w, h = (ry*sw)>>13, th
		}
	}
	if w == 0 || h == 0 || w > math.MaxInt32 || h > math.MaxInt32 {
		return camViewport{}, fmt.Errorf("display viewport exceeds supported dimensions")
	}
	left := (int64(tw) - int64(w)) / 2
	top := (int64(th) - int64(h)) / 2
	if origin && mode == 0 {
		left, top = 0, 0
	}
	return camViewport{
		Left: left, Top: top,
		Width: uint32(w), Height: uint32(h),
		Source: source, Target: target,
	}, nil
}

// camVisibleRanges 返回视口与目标面相交的列/行区间 [start,end)。
func camVisibleRanges(v camViewport) [2][2]int64 {
	left := v.Left
	if left < 0 {
		left = 0
	}
	right := v.Left + int64(v.Width)
	if right > int64(v.Target[0]) {
		right = int64(v.Target[0])
	}
	top := v.Top
	if top < 0 {
		top = 0
	}
	bottom := v.Top + int64(v.Height)
	if bottom > int64(v.Target[1]) {
		bottom = int64(v.Target[1])
	}
	return [2][2]int64{{left, right}, {top, bottom}}
}

// camToSource 把设备坐标转成源图像坐标；落在目标或视口外返回 false。
func camToSource(v camViewport, x, y float64) ([2]int32, bool) {
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) ||
		x < 0 || y < 0 || x >= float64(v.Target[0]) || y >= float64(v.Target[1]) {
		return [2]int32{}, false
	}
	x -= float64(v.Left)
	y -= float64(v.Top)
	if x < 0 || y < 0 || x >= float64(v.Width) || y >= float64(v.Height) {
		return [2]int32{}, false
	}
	return [2]int32{
		int32(math.Floor(x * float64(v.Source[0]) / float64(v.Width))),
		int32(math.Floor(y * float64(v.Source[1]) / float64(v.Height))),
	}, true
}

// camToTarget 把源像素坐标映射到设备坐标（像素中心 +0.5）。
func camToTarget(v camViewport, x, y int32) [2]float64 {
	return [2]float64{
		float64(v.Left) + (float64(x)+0.5)*float64(v.Width)/float64(v.Source[0]),
		float64(v.Top) + (float64(y)+0.5)*float64(v.Height)/float64(v.Source[1]),
	}
}

// ---------------- 设备视图（camera/view.rs） ----------------

// camDeviceView 对应 Rust DeviceView：独立于屏幕相机的 3D 视图位姿。
// words 为位置 [x,y,z]、三个欧拉角词与垂直 FOV（角度）的原始 f32 位。
type camDeviceView struct {
	Words        [7]uint32
	SnapshotMode uint32
	Motion       *camViewMotion
}

// camViewMotion 对应 Rust ViewMotion：对位置或俯仰/偏航做补间。
type camViewMotion struct {
	Mode     uint32 // 0 线性 1 正弦缓出 2 余弦缓入，其它值保持到结束
	Duration uint32
	Elapsed  uint32
	Position bool
	Angles   bool
	Start    [5]uint32
	Target   [5]uint32
}

// camQuarter 对应 Rust quarter：degrees × length 的余弦/正弦，各截断到百分位。
func camQuarter(degrees, length float32) (float32, float32) {
	var radians float64
	if degrees != 0 {
		radians = float64(degrees) / 180.0 * float64(camPi)
	}
	hundredths := func(value float64) float32 {
		v := float32(value)
		return float32(camSatI32(float64(v)*100.0)) / 100.0
	}
	return hundredths(math.Cos(radians) * float64(length)),
		hundredths(math.Sin(radians) * float64(length))
}

// camFinish 把运动直接落到目标值。
func (m *camViewMotion) camFinish(words *[7]uint32) {
	if m.Position {
		copy(words[0:3], m.Target[0:3])
	}
	if m.Angles {
		copy(words[3:5], m.Target[3:5])
	}
}

// camAdvance 推进一帧；返回 false 表示运动结束。
func (m *camViewMotion) camAdvance(delta uint32, words *[7]uint32) bool {
	m.Elapsed += delta
	if m.Elapsed >= m.Duration {
		m.camFinish(words)
		return false
	}
	t := float32(m.Elapsed)
	d := float32(m.Duration)
	type group struct {
		moving bool
		lo, hi int
	}
	for _, g := range [2]group{{m.Position, 0, 3}, {m.Angles, 3, 5}} {
		if !g.moving {
			continue
		}
		for i := g.lo; i < g.hi; i++ {
			start := math.Float32frombits(m.Start[i])
			difference := math.Float32frombits(m.Target[i]) - start
			var offset float32
			switch m.Mode {
			case 0:
				scaled := float64(difference) * float64(t) / float64(d)
				offset = float32(float64(camSatI32(scaled*100.0)) / 100.0)
			case 1:
				_, offset = camQuarter(float32(float64(t)*90.0/float64(d)), difference)
			case 2:
				degrees := float64(camSatI32((90.0*float64(t)/float64(d))*100.0)) / 100.0
				cosine, _ := camQuarter(float32(degrees), difference)
				offset = difference - cosine
			default:
				continue
			}
			words[i] = math.Float32bits(offset + start)
		}
	}
	return true
}

// camViewProjection 对应 Rust ViewProjection：一帧的左手视图与透视投影。
type camViewProjection struct {
	eye      [3]float32
	axes     [3][3]float32
	scale    [2]float32
	viewport [2]float32
}

const (
	camNear = 0.1
	camFar  = 100.0
)

// camOutsideSides 只在四边形全部落在同一侧平面外时剔除。
// 在透视除法之前测试，跨越近平面的格子是安全的。
func (p *camViewProjection) camOutsideSides(points *[4][3]float32) bool {
	for axis := 0; axis < 2; axis++ {
		for _, sign := range [2]float32{-1, 1} {
			all := true
			for _, q := range points {
				if !(sign*q[axis]*p.scale[axis] > q[2]) {
					all = false
					break
				}
			}
			if all {
				return true
			}
		}
	}
	return false
}

// camView 返回世界点在视图空间的 X/Y/Z（Z 为沿视线方向的深度）。
func (p *camViewProjection) camView(point [3]float32) [3]float32 {
	var out [3]float32
	for i := 0; i < 3; i++ {
		axis := p.axes[i]
		out[i] = (point[0]*axis[0] + point[1]*axis[1] + point[2]*axis[2]) -
			(p.eye[0]*axis[0] + p.eye[1]*axis[1] + p.eye[2]*axis[2])
	}
	return out
}

// camScreen 返回近平面前方视图点的设备坐标（像素中心为整数）。
func (p *camViewProjection) camScreen(v [3]float32) [2]float32 {
	x, y, z := v[0], v[1], v[2]
	return [2]float32{
		(x*p.scale[0]/z + 1.0) * p.viewport[0] * 0.5,
		(1.0 - y*p.scale[1]/z) * p.viewport[1] * 0.5,
	}
}

// camCross / camNormalize 是视图基构造的小工具（保持 f32 精度）。
func camCross(a, b [3]float32) [3]float32 {
	return [3]float32{
		a[1]*b[2] - a[2]*b[1],
		a[2]*b[0] - a[0]*b[2],
		a[0]*b[1] - a[1]*b[0],
	}
}

func camNormalize(v [3]float32) [3]float32 {
	length := float32(math.Sqrt(float64(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])))
	return [3]float32{v[0] / length, v[1] / length, v[2] / length}
}

// camViewBasis 由位置/欧拉角/FOV 构造 LookAtLH 的 eye、right/up/forward 轴与投影缩放。
// 角度用 f32 计算、三角函数用 f64，方向分量截断到千分之一后再归一化（与 0x1400546c0 一致）。
func camViewBasis(v *camDeviceView, viewport [2]uint32) (eye [3]float32, axes [3][3]float32, scale [2]float32, err error) {
	values := [7]float32{}
	for i := range v.Words {
		values[i] = math.Float32frombits(v.Words[i])
	}
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return eye, axes, scale, fmt.Errorf("invalid device view parameters")
		}
	}
	if !(values[6] >= 0 && values[6] < 180) || values[6] == 0 || viewport[0] == 0 || viewport[1] == 0 {
		return eye, axes, scale, fmt.Errorf("invalid device view parameters")
	}
	pitch := camRadians(values[3])
	yaw := camRadians(values[4])
	roll := camRadians(values[5])
	direction := [3]float32{
		camQuantize(math.Sin(yaw) * math.Cos(pitch)),
		camQuantize(-math.Sin(pitch)),
		camQuantize(math.Cos(yaw) * math.Cos(pitch)),
	}
	up := [3]float32{camQuantize(-math.Sin(roll)), camQuantize(math.Cos(roll)), 0}
	eye = [3]float32{values[0], values[1], values[2]}
	var forward [3]float32
	for i := 0; i < 3; i++ {
		forward[i] = (eye[i] + direction[i]) - eye[i]
	}
	forward = camNormalize(forward)
	right := camNormalize(camCross(up, forward))
	up = camCross(forward, right)
	for _, vec := range [3][3]float32{forward, right, up} {
		for _, val := range vec {
			if math.IsNaN(float64(val)) || math.IsInf(float64(val), 0) {
				return eye, axes, scale, fmt.Errorf("degenerate device view basis")
			}
		}
	}
	width := float32(viewport[0])
	height := float32(viewport[1])
	scaleY := 1.0 / float32(math.Tan(float64(values[6]*(camPi/180.0)*0.5)))
	axes = [3][3]float32{right, up, forward}
	scale = [2]float32{scaleY / (width / height), scaleY}
	return eye, axes, scale, nil
}

// camRadians 与 Rust `f64::from(degrees / 180.0 * PI)` 相同：先在 f32 里算再转 f64。
func camRadians(degrees float32) float64 {
	return float64(degrees / 180.0 * camPi)
}

// camQuantize 截断到千分之一。
func camQuantize(value float64) float32 {
	return float32(camSatI32(value*1000.0)) / 1000.0
}

// camProjection 对应 DeviceView::projection。
func (v *camDeviceView) camProjection(viewport [2]uint32) (camViewProjection, error) {
	eye, axes, scale, err := camViewBasis(v, viewport)
	if err != nil {
		return camViewProjection{}, err
	}
	return camViewProjection{
		eye:      eye,
		axes:     axes,
		scale:    scale,
		viewport: [2]float32{float32(viewport[0]), float32(viewport[1])},
	}, nil
}

// camBillboard 把面向相机的 billboard 投影到视口坐标 [left,top,right,bottom]。
// 视图深度不在 [0.1,100) 时返回 ok=false；参数非法返回 error。
func (v *camDeviceView) camBillboard(position [3]float32, size [2]float32, viewport [2]uint32) (quad [4]float32, ok bool, err error) {
	values := [7]float32{}
	for i := range v.Words {
		values[i] = math.Float32frombits(v.Words[i])
	}
	finite := true
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			finite = false
		}
	}
	for _, value := range position {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			finite = false
		}
	}
	for _, value := range size {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			finite = false
		}
	}
	if !finite || !(values[6] >= 0 && values[6] < 180) || values[6] == 0 ||
		viewport[0] == 0 || viewport[1] == 0 || size[0] <= 0 || size[1] <= 0 {
		return quad, false, fmt.Errorf("invalid world billboard or device view parameters")
	}
	eye, axes, scale, err := camViewBasis(v, viewport)
	if err != nil {
		return quad, false, err
	}
	right, up, forward := axes[0], axes[1], axes[2]
	dot := func(axis [3]float32) float32 {
		return (position[0]*axis[0] + position[1]*axis[1] + position[2]*axis[2]) -
			(eye[0]*axis[0] + eye[1]*axis[1] + eye[2]*axis[2])
	}
	x, y, z := dot(right), dot(up), dot(forward)
	for _, value := range [3]float32{x, y, z} {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return quad, false, fmt.Errorf("degenerate device view basis")
		}
	}
	// 透视投影 near=0.1 far=100；深度越界直接丢弃。
	if z < camNear || z >= camFar {
		return quad, false, nil
	}
	width := float32(viewport[0])
	height := float32(viewport[1])
	scaleX, scaleY := scale[0], scale[1]
	horizontal := func(offset float32) float32 {
		return ((x+offset)*scaleX/z + 1.0) * width * 0.5
	}
	vertical := func(offset float32) float32 {
		return (1.0 - (y+offset)*scaleY/z) * height * 0.5
	}
	quad = [4]float32{
		horizontal(-size[0] * 0.5),
		vertical(size[1] * 0.5),
		horizontal(size[0] * 0.5),
		vertical(-size[1] * 0.5),
	}
	for _, value := range quad {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return quad, false, fmt.Errorf("non-finite world billboard extent")
		}
	}
	return quad, true, nil
}

// camNewDeviceView 对应 DeviceView::new：索引 0 的 snapshot_mode 为 1，其余 0。
func camNewDeviceView(index int) camDeviceView {
	v := camDeviceView{}
	if index == 0 {
		v.SnapshotMode = 1
	}
	v.camReset()
	return v
}

// camReset 复位位姿与瞬时运动，保留 snapshot_mode。
func (v *camDeviceView) camReset() {
	v.Words = [7]uint32{0, math.Float32bits(1), 0, 0, 0, 0, math.Float32bits(45)}
	v.Motion = nil
}

// ---------------- 屏幕相机（camera.rs） ----------------

// 相机词表索引：+84 是补间运行标志。
const camWordMoving = 21

// camMoveRoll 是 0x207d 打包进 words[22] 的 roll 位。
const camMoveRoll uint32 = 1 << 29

// camFloat 读 Rust Camera::float(index)。Go 的 cameraState 把投影常用几何量
// 放在 floats（dispatch_scene 的 0x58..0x67 写入），其余槽位仍按 words 的 f32 位解释。
func camFloat(c *cameraState, index int) float32 {
	if index >= 0 && index < len(c.floats) {
		switch index {
		case 1, 2, 3, 6, 7, 8, 9, 10, 11, 14, 15, 16, 17, 18:
			return c.floats[index]
		}
	}
	return math.Float32frombits(c.words[index])
}

// camSetFloat 同时写 words 与 floats，保持两种表示一致。
func camSetFloat(c *cameraState, index int, value float32) {
	c.words[index] = math.Float32bits(value)
	if index >= 0 && index < len(c.floats) {
		c.floats[index] = value
	}
}

// camDefaultCamera 对应 Camera::default（0x14004fab0 的构造函数初值）。
func camDefaultCamera() cameraState {
	var c cameraState
	for _, kv := range [...]struct {
		index int
		value float32
	}{
		{2, 3.0}, {6, 10.0}, {7, 10.0}, {8, 6.0}, {9, 1024.0},
		{10, 612.0}, {11, 24.0}, {15, 512.0}, {16, 306.0},
		{17, 1.0}, {18, 1.0},
	} {
		camSetFloat(&c, kv.index, kv.value)
	}
	c.words[0] = 1
	return c
}

// camResetCamera 对应 0x14004e760：参数与运动复位，保留 +19/+20/+37/+38/+39。
func camResetCamera(c *cameraState) {
	retained := [5]uint32{c.words[19], c.words[20], c.words[37], c.words[38], c.words[39]}
	*c = camDefaultCamera()
	for i, value := range retained {
		c.words[[5]int{19, 20, 37, 38, 39}[i]] = value
	}
}

// camStopMove 对应 0x14004f550：取消补间；finish 时把目标值写回基准。
func camStopMove(c *cameraState, finish bool) {
	if c.words[camWordMoving] == 0 {
		return
	}
	c.words[camWordMoving] = 0
	if !finish {
		return
	}
	copy(c.words[1:4], c.words[23:26])
	for _, move := range [...][3]uint32{
		{0x80000000, 26, 12},
		{0x40000000, 27, 13},
		{camMoveRoll, 28, 14},
	} {
		if c.words[22]&move[0] != 0 {
			c.words[move[2]] = c.words[move[1]]
		}
	}
	for _, i := range [...]int{1, 2, 3, 14} {
		c.floats[i] = math.Float32frombits(c.words[i])
	}
}

// camAdvanceMove 对应 0x14004fb60：无上限的帧增量、无符号 elapsed/time，
// f32 线性算术或 f32 差值配 f64 二次缓出。
func camAdvanceMove(c *cameraState, delta uint32, interpolateRoll bool) {
	if c.words[camWordMoving] == 0 {
		return
	}
	c.words[36] += delta
	elapsed := c.words[36]
	duration := c.words[29]
	if elapsed >= duration {
		camStopMove(c, true)
		return
	}
	time := float32(elapsed)
	total := float32(duration)
	// KUNADO 0x140061f82：roll 用 Z 模式的低字节，而不是标志字节。
	roll := interpolateRoll && c.words[22]&camMoveRoll != 0
	type axisMove struct {
		field, target, base, shift int
	}
	moves := [...]axisMove{
		{1, 23, 30, 16},
		{2, 24, 31, 8},
		{3, 25, 32, 0},
	}
	apply := func(m axisMove) {
		base := camFloat(c, m.base)
		target := camFloat(c, m.target)
		if target == base {
			return
		}
		var value float32
		switch (c.words[22] >> uint(m.shift)) & 0xff {
		case 0:
			value = camHundredths(((target-base)*time)/total) + base
		case 1:
			remaining := 1.0 - float64(time)/float64(total)
			v := ((remaining * remaining) * float64(target-base)) * 100.0
			integer := int32(math.MinInt32)
			if !math.IsNaN(v) && v >= -2147483648.0 && v < 2147483648.0 {
				integer = int32(v)
			}
			value = target - (float32(integer) / 100.0)
		case 2:
			// 0x140061060 分别截断角度与余弦投影。
			degrees := camHundredths((time * 90.0) / total)
			radians := float64(degrees / 180.0 * camPi)
			distance := target - base
			remaining := camHundredths(float32(math.Cos(radians) * float64(distance)))
			value = (distance - remaining) + base
		default:
			return
		}
		camSetFloat(c, m.field, value)
	}
	for _, m := range moves {
		apply(m)
	}
	if roll {
		apply(axisMove{14, 28, 35, 0})
	}
}

// camAdvanceCameras 推进两台屏幕相机（主循环帧更新的最后一步）。
func camAdvanceCameras(cameras *[2]cameraState, delta uint32, interpolateRoll bool) {
	for i := range cameras {
		camAdvanceMove(&cameras[i], delta, interpolateRoll)
	}
}

// camProject 对应 0x14004ee00：mode 3 投影点，其它模式原样返回。
// 保留标量 SSE 的运算顺序；+52 是水平投影偏移而非 +56 的角度。
// 查询模式 1 在补间期间选择另一组位置词。
func camProject(c *cameraState, mode uint32, point [3]float32, offset, reference float32) [3]float32 {
	if c.words[0] != 3 {
		return point
	}
	base := 1
	if mode == 1 && c.words[camWordMoving] != 0 {
		base = 23
	}
	x, y, z := point[0], point[1], point[2]
	depth := z - camFloat(c, base+2)
	ratio := reference / depth
	var shift float32
	if camFloat(c, 13) != 0 {
		shift = ((camFloat(c, 7) * 0.5) * (camFloat(c, 13) / 45.0)) * (depth / camFloat(c, 6))
	}
	relative := depth / camFloat(c, 6)
	vertical := ((camFloat(c, base+1) - y) * ratio) + offset
	horizontal := (x - (shift + camFloat(c, base))) * ratio
	scaleY := (camFloat(c, 10) / (relative * camFloat(c, 8))) / camFloat(c, 18)
	scaleX := (camFloat(c, 9) / (relative * camFloat(c, 7))) / camFloat(c, 17)
	return [3]float32{
		(scaleX * horizontal) + camFloat(c, 15),
		((scaleY * vertical) + camFloat(c, 16)) + ((reference - depth) * camFloat(c, 11)),
		0,
	}
}

// camObjectProjection 对应 Rust ObjectProjection。
type camObjectProjection struct {
	Position [2]float32
	Depth    float32
	Scale    float32
	Fade     int32
}

// camProjectObject 对应 Camera::project_object：仅验证类型 3。
func camProjectObject(c *cameraState, world [3]float32, offset, reference float32) (camObjectProjection, bool, error) {
	if c.words[0] != 3 {
		return camObjectProjection{}, false, fmt.Errorf("camera projection types other than 3 are not verified")
	}
	depth := world[2] - camFloat(c, 3)
	if math.IsNaN(float64(depth)) || depth <= 9.0 {
		return camObjectProjection{}, false, nil
	}
	projected := camProject(c, 0, world, offset, reference)
	ratio := reference / depth
	fade := int32(255)
	if depth < 10.0 {
		fade = camTruncate((depth - 9.0) * 256.0)
	}
	return camObjectProjection{
		Position: [2]float32{projected[0], projected[1]},
		Depth:    depth,
		Scale:    ratio * ratio,
		Fade:     fade,
	}, true, nil
}

// camProjectTypes12 对应 cmvs-20071117 x86 0x410c10 -> 0x42df60（投影类型 1 和 2）。
func camProjectTypes12(c *cameraState, world [3]float32, offset, reference float32) (camObjectProjection, bool, error) {
	if c.words[0] == 2 {
		p, ok := camProjectTypeTwo(c, world, offset, reference)
		return p, ok, nil
	}
	if c.words[0] != 1 {
		return camObjectProjection{}, false, fmt.Errorf("camera projection types other than 1 and 2 are not verified for this profile")
	}
	return camProjectTypeOne(c, world, offset, reference)
}

// camProjectTypeOne 是 project_types_1_2 的类型 1 分支：保留 x87 表达式顺序与显式
// 单精度溢出点，中间量用 f64 模拟。
func camProjectTypeOne(c *cameraState, world [3]float32, offset, reference float32) (camObjectProjection, bool, error) {
	x, y, z := world[0], world[1], world[2]
	depth := z - camFloat(c, 3)
	if math.IsNaN(float64(depth)) || depth <= 0.0 {
		return camObjectProjection{}, false, nil
	}
	delta := float32((float64(reference) - float64(depth)) * 0.5)
	var scale float32
	if reference == depth {
		scale = 1.0
	} else if delta < 0.0 {
		denominator := float32(math.Abs(float64(delta))) + 1.0
		scale = float32(1.0 / float64(denominator))
	} else {
		scale = delta + 1.0
	}
	fade := int32(255)
	if depth < 0.5 {
		fade = camTruncate(depth * 512.0)
	}
	f := func(i int) float64 { return float64(camFloat(c, i)) }
	half := float32(f(6) * 0.5)
	gap := float32((f(6) - float64(depth)) * 0.5)
	perspective := 1.0 / ((float64(half) - float64(gap)) / float64(half))
	horizontal := float32((float64(x) - f(1)) * perspective)
	horizontalScale := float32(f(9) / f(7))
	screenX := float32(float64(horizontal)*float64(horizontalScale) + f(9)*0.5)
	vertical := float32((f(2) - float64(y)) * perspective)
	verticalScale := float32(f(10) / f(8))
	screenY := float32((float64(vertical)+float64(offset))*float64(verticalScale) + f(10)*0.5)
	screenY = float32(float64(screenY) + (float64(reference)-float64(depth))*f(11))
	return camObjectProjection{
		Position: [2]float32{screenX, screenY},
		Depth:    depth,
		Scale:    scale,
		Fade:     fade,
	}, true, nil
}

// camProjectTypeTwo 对应 project_type_two：包含 +52 水平位移。
func camProjectTypeTwo(c *cameraState, world [3]float32, offset, reference float32) (camObjectProjection, bool) {
	x, y, z := world[0], world[1], world[2]
	depth := z - camFloat(c, 3)
	if math.IsNaN(float64(depth)) || depth <= 9.0 {
		return camObjectProjection{}, false
	}
	f := func(i int) float64 { return float64(camFloat(c, i)) }
	var shift float32
	if camFloat(c, 13) != 0.0 {
		half := float32(f(7) * 0.5)
		shift = float32(float64(half) * (f(13) / 45.0) * (float64(depth) / f(6)))
	}
	ratio := float32(float64(reference) / float64(depth))
	scale := float32(float64(ratio) * float64(ratio))
	relative := float32(float64(depth) / f(6))
	horizontalScale := float32(f(9) / (float64(relative) * f(7)))
	horizontal := float32((float64(x) - (f(1) + float64(shift))) * float64(ratio))
	screenX := float32(float64(horizontalScale)*float64(horizontal) + f(15))
	vertical := float32(float64(ratio) * (f(2) - float64(y)))
	verticalScale := float32(f(10) / f(8))
	screenY := float32((float64(vertical)+float64(offset))*float64(verticalScale) + f(16))
	screenY = float32(float64(screenY) + (float64(reference)-float64(depth)+float64(float32(0.3)))*f(11))
	fade := int32(255)
	if depth < 10.0 {
		fade = camTruncate((depth - 9.0) * 256.0)
	}
	return camObjectProjection{
		Position: [2]float32{screenX, screenY},
		Depth:    depth,
		Scale:    scale,
		Fade:     fade,
	}, true
}

// camQueueKey 对应 Camera::queue_key：绘制队列深度键 (bias + z) - camera.z。
func camQueueKey(c *cameraState, z, bias float32) float32 {
	return (bias + z) - camFloat(c, 3)
}

// camEnabled 对应 Camera::enabled：相机 1 的 mode-3 队列只在置位时绘制。
func camEnabled(c *cameraState) bool { return c.words[37] != 0 }

// camEffect 对应 Camera::effect：非零时相机队列先渲染到效果目标。
func camEffect(c *cameraState) uint32 { return c.words[38] }

// camHundredths 对应 `(float)(int)(v * 100) / 100`（cvttss2si 语义）。
func camHundredths(value float32) float32 {
	return float32(camTruncate(value*100.0)) / 100.0
}

// camTruncate 对应 cvttss2si：NaN 与越界给整数不定值（i32::MIN）。
func camTruncate(v float32) int32 {
	if math.IsNaN(float64(v)) || v < -2147483648.0 || v >= 2147483648.0 {
		return math.MinInt32
	}
	return int32(v)
}

// camSatI32 对应 Rust 的 `as i32`：饱和转换，NaN 为 0。
func camSatI32(v float64) int32 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= float64(math.MaxInt32):
		return math.MaxInt32
	case v <= float64(math.MinInt32):
		return math.MinInt32
	}
	return int32(v)
}

// camCommitMove 保存目标与补间起点，原版用相机词表直接记录运动状态。
func camCommitMove(c *cameraState, target [3]uint32, mode, duration uint32) {
	c.words[22] = mode * 0x00010101
	copy(c.words[23:26], target[:])
	copy(c.words[26:29], c.words[12:15])
	c.words[29] = duration
	copy(c.words[30:33], c.words[1:4])
	copy(c.words[33:36], c.words[12:15])
	c.words[36] = 0
	c.words[camWordMoving] = 1
}

func (s *Session) deviceCameraCommand(c *callCtx) (bool, error) {
	view := &s.effectView
	count := 1
	switch c.cmd {
	case 0x260:
		count = 3
	case 0x272:
		count = 0
	case 0x273:
		count = 5
	case 0x274:
		count = 4
	}
	a, err := c.args(count)
	if err != nil {
		return false, err
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x260:
		copy(view.Words[:3], a)
	case 0x261, 0x262, 0x263, 0x264:
		view.Words[3+c.cmd-0x261] = a[0]
	case 0x270:
		if view.Motion != nil {
			if a[0] != 0 {
				view.Motion.camFinish(&view.Words)
			}
			view.Motion = nil
		}
	case 0x272:
		c.set0b(view.Motion != nil)
	case 0x273, 0x274:
		m := &camViewMotion{Mode: a[0], Duration: a[count-1]}
		copy(m.Start[:], view.Words[:5])
		m.Target = m.Start
		if view.Motion != nil {
			m.Target = view.Motion.Target
		}
		if c.cmd == 0x273 {
			m.Position = true
			copy(m.Target[:3], a[1:4])
		} else {
			m.Angles = true
			copy(m.Target[3:], a[1:3])
		}
		view.Motion = m
	}
	return false, nil
}
