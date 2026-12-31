// 本文件移植 cmvs-core 的 render/scene/effects/legacy.rs、curtain.rs、magic.rs、
// sprites.rs、vortex.rs：cmvs-20070119 的 3D 幕布效果（type 0x50..0x57）。
//
// 实现范围：网格对象、世界四边形、每种效果的几何/时钟/状态机、请求与查询语义，
// 以及绘制条目（世界四边形、billboard、普通对象）的收集。
// 图像解码、VM 参数读取与设备投影不在这里：构造器接收一个 effImageLoader，
// 调用方负责把资源名解析成像素。
package session

import (
	"fmt"
	"math"
)

// ---------------- 混合模式与世界四边形 ----------------

type effBlend uint8

const (
	effBlendReplace effBlend = iota
	effBlendAlpha
	effBlendAdditive
)

// effWorldQuad 对应 legacy.rs 的 WorldQuad：世界空间四边形 + 纹理坐标 + 排序信息。
type effWorldQuad struct {
	Image    *effImage
	UV       [4]float32
	Corners  [4][3]float32
	Position [3]float32
	Alpha    uint32
	Blend    effBlend
	Late     bool
}

// effBillboard 对应 scene_render 里的投影 billboard（下落粒子、魔法火花）。
type effBillboard struct {
	Image    *effImage
	Position [3]float32
	HalfSize [2]float32
	Alpha    uint32
	Blend    effBlend
	// Rect 是源矩形；全零表示使用整张图（下落粒子）。
	Rect [4]int32
}

// ---------------- 网格对象 ----------------

// effLegacyMesh 对应 LegacyMesh：局部四边形经统一缩放、Y/X/Z 旋转（度）再平移。
type effLegacyMesh struct {
	Image    int
	UV       [4]float32
	Corners  [4][3]float32
	Position [3]float32
	Rotation [3]float32
	Scale    float32
	Alpha    uint32
	Blended  bool
	Late     bool
	Additive bool
}

func effNewLegacyMesh(image int, corners [4][3]float32, position [3]float32) *effLegacyMesh {
	return &effLegacyMesh{
		Image:    image,
		UV:       [4]float32{0, 0, 1, 1},
		Corners:  corners,
		Position: position,
		Scale:    1,
		Alpha:    255,
	}
}

func (m *effLegacyMesh) blend(late bool) *effLegacyMesh {
	m.Blended = true
	m.Late = late
	return m
}

// world 对应 LegacyMesh::world：D3DX 行向量旋转（左手系），跳过零角度轴。
func (m *effLegacyMesh) world() [4][3]float32 {
	rotate := func(p [3]float32) [3]float32 {
		p = [3]float32{p[0] * m.Scale, p[1] * m.Scale, p[2] * m.Scale}
		for _, axis := range [3]struct {
			index   int
			degrees float32
		}{{1, m.Rotation[1]}, {0, m.Rotation[0]}, {2, m.Rotation[2]}} {
			if axis.degrees == 0 {
				continue
			}
			r := float64(axis.degrees) * 0.01745329238474369
			s, c := float32(math.Sin(r)), float32(math.Cos(r))
			x, y, z := p[0], p[1], p[2]
			switch axis.index {
			case 0:
				p = [3]float32{x, y*c - z*s, y*s + z*c}
			case 1:
				p = [3]float32{x*c + z*s, y, -x*s + z*c}
			default:
				p = [3]float32{x*c - y*s, x*s + y*c, z}
			}
		}
		return [3]float32{p[0] + m.Position[0], p[1] + m.Position[1], p[2] + m.Position[2]}
	}
	var out [4][3]float32
	for i, corner := range m.Corners {
		out[i] = rotate(corner)
	}
	return out
}

// effMeshScene 对应 MeshScene：网格与它们对象加载的图像。
type effMeshScene struct {
	Images []effImage
	Meshes []*effLegacyMesh
}

// quads 对应 MeshScene::quads：alpha>0 的网格转成世界四边形，混合模式按
// (blended || alpha<255, additive) 选择。
func (s *effMeshScene) quads() []effWorldQuad {
	var out []effWorldQuad
	for _, mesh := range s.Meshes {
		if mesh.Alpha == 0 {
			continue
		}
		var image *effImage
		if mesh.Image >= 0 && mesh.Image < len(s.Images) {
			image = &s.Images[mesh.Image]
		}
		blend := effBlendReplace
		if mesh.Blended || mesh.Alpha < 255 {
			if mesh.Additive {
				blend = effBlendAdditive
			} else {
				blend = effBlendAlpha
			}
		}
		alpha := mesh.Alpha
		if alpha > 255 {
			alpha = 255
		}
		out = append(out, effWorldQuad{
			Image:    image,
			UV:       mesh.UV,
			Corners:  mesh.world(),
			Position: mesh.Position,
			Alpha:    alpha,
			Blend:    blend,
			Late:     mesh.Late,
		})
	}
	return out
}

// flat / upright 是脚本场景常用的两种四边形（strip 顺序）。
func effFlat(half, y float32) [4][3]float32 {
	return [4][3]float32{
		{-half, y, half},
		{half, y, half},
		{-half, y, -half},
		{half, y, -half},
	}
}

func effUpright(half, height float32) [4][3]float32 {
	return [4][3]float32{
		{-half, height, 0},
		{half, height, 0},
		{-half, 0, 0},
		{half, 0, 0},
	}
}

// effUprightBox 是 vortex.rs 里的局部 upright(left, top, right, bottom)。
func effUprightBox(left, top, right, bottom float32) [4][3]float32 {
	return [4][3]float32{
		{left, top, 0},
		{right, top, 0},
		{left, bottom, 0},
		{right, bottom, 0},
	}
}

// effQuarter 对应 0x422170：角度转弧度，余弦/正弦乘长度，各自截断到百分位。
// 先存成 f32 再参与百分位截断，与 x87 写手的存储点一致。
func effQuarter(degrees, length float32) (float32, float32) {
	radians := 0.0
	if degrees != 0 {
		radians = float64(degrees) / 180.0 * math.Pi
	}
	hundredths := func(value float64) float64 {
		scaled := float64(float32(value)) * 100.0
		var integer int32
		if scaled >= -2147483648.0 && scaled < 2147483648.0 {
			integer = int32(scaled)
		} else {
			integer = math.MinInt32
		}
		return float64(integer) / 100.0
	}
	return float32(hundredths(math.Cos(radians) * float64(length))),
		float32(hundredths(math.Sin(radians) * float64(length)))
}

func effFloats3(words [3]uint32) [3]float32 {
	return [3]float32{math.Float32frombits(words[0]), math.Float32frombits(words[1]), math.Float32frombits(words[2])}
}

func effFloats2(words [2]uint32) [2]float32 {
	return [2]float32{math.Float32frombits(words[0]), math.Float32frombits(words[1])}
}

// ---------------- 旧式效果接口 ----------------

// effLegacyEffect 是 cmvs-20070119 四种共享槽位的 3D 效果。
type effLegacyEffect interface {
	effAdvance(delta uint32, ctx *effContext) error
	effQuads() []effWorldQuad
	effKind() uint16
	effAppendDraw(sink *effDrawSink)
}

// effLoadCurtainImage 是 curtain.rs 的 load：资源必须解码成功。
func effLoadCurtainImage(load effImageLoader, name []byte) (*effImage, error) {
	if load == nil {
		return nil, fmt.Errorf("curtain image did not decode")
	}
	img, err := load(name)
	if err != nil {
		return nil, err
	}
	if img == nil || img.Pixels == nil {
		return nil, fmt.Errorf("curtain image did not decode")
	}
	return img, nil
}

// ---------------- type 0x50 雪原 ----------------

type effSnowField struct {
	Scene   effMeshScene
	Next    uint32
	Covered uint32
}

func effNewSnowField(floor, cover effImage) *effSnowField {
	var meshes []*effLegacyMesh
	for _, z := range []float32{0, 10, 20} {
		meshes = append(meshes, effNewLegacyMesh(0, effFlat(5.0, -0.1), [3]float32{0, 0, z}))
	}
	coverMesh := effNewLegacyMesh(1, effFlat(15.0, 0.0), [3]float32{})
	coverMesh.Blended = true
	meshes = append(meshes, coverMesh)
	return &effSnowField{
		Scene: effMeshScene{Images: []effImage{floor, cover}, Meshes: meshes},
	}
}

func (f *effSnowField) advance(view [3]float32) {
	f.Scene.Meshes[3].Position = [3]float32{view[0], 0, view[2]}
	covered := math.Float32frombits(f.Covered)
	if view[2] > covered+10.0 {
		f.Scene.Meshes[f.Next].Position = [3]float32{0, 0, covered + 30.0}
		f.Next = (f.Next + 1) % 3
		f.Covered = math.Float32bits(covered + 10.0)
	}
}

func (f *effSnowField) effAdvance(_ uint32, ctx *effContext) error {
	f.advance(ctx.View)
	return nil
}

func (f *effSnowField) effQuads() []effWorldQuad { return f.Scene.quads() }
func (f *effSnowField) effKind() uint16          { return 0x50 }
func (f *effSnowField) effAppendDraw(sink *effDrawSink) {
	sink.Quads = append(sink.Quads, f.effQuads()...)
}

// ---------------- type 0x56 浮空平面 ----------------

type effFloatingPlanes struct {
	Scene effMeshScene
	Clock uint32
}

func effNewFloatingPlanes(images []effImage) *effFloatingPlanes {
	meshes := []*effLegacyMesh{effNewLegacyMesh(0, effUpright(7.5, 9.0), [3]float32{0, -3, 8.7})}
	table := []struct {
		position [3]float32
		x, z     float32
	}{
		{[3]float32{-0.86, 0.6, 3.0}, 5.0, -10.0},
		{[3]float32{0.8, 1.4, 4.0}, -15.0, 10.0},
		{[3]float32{-0.6, 2.2, 5.0}, -15.0, -10.0},
		{[3]float32{0.6, 3.0, 6.0}, -18.0, 10.0},
		{[3]float32{-0.4, 3.8, 7.0}, -18.0, -10.0},
		{[3]float32{0.4, 4.6, 8.0}, -18.0, 10.0},
		{[3]float32{-0.2, 5.4, 9.0}, -18.0, -10.0},
	}
	for _, entry := range table {
		mesh := effNewLegacyMesh(1, effFlat(1.0, 0.0), entry.position).blend(true)
		mesh.Rotation = [3]float32{entry.x, 0, entry.z}
		meshes = append(meshes, mesh)
	}
	return &effFloatingPlanes{Scene: effMeshScene{Images: images, Meshes: meshes}}
}

func (f *effFloatingPlanes) advance(delta uint32) {
	if delta > 200 {
		delta = 200
	}
	f.Clock += delta
	angle := f.Clock * 3600 / 120000 % 3600
	phase := f.Clock % 2000
	var alpha uint32
	if phase < 1000 {
		alpha = 255 - 63*phase/1000
	} else {
		alpha = 192 + 63*(phase-1000)/1000
	}
	offsets := []uint32{720, 0, 1720, 480, 1500, 640, 1280}
	for i, mesh := range f.Scene.Meshes[1:] {
		mesh.Rotation[1] = float32((angle+offsets[i])%3600) / 10.0
		mesh.Alpha = alpha
	}
}

func (f *effFloatingPlanes) effAdvance(delta uint32, _ *effContext) error {
	f.advance(delta)
	return nil
}
func (f *effFloatingPlanes) effQuads() []effWorldQuad { return f.Scene.quads() }
func (f *effFloatingPlanes) effKind() uint16          { return 0x56 }
func (f *effFloatingPlanes) effAppendDraw(sink *effDrawSink) {
	sink.Quads = append(sink.Quads, f.effQuads()...)
}

// ---------------- type 0x52 魔法阵 ----------------

type effCircle struct {
	Scene     effMeshScene
	State     uint32
	Clock     uint32
	Elapsed   uint32
	Played    bool
	Requested int32
}

var effCircleImages = [9][]byte{
	[]byte("try002a1.pb3"),
	[]byte("try002a2.pb3"),
	[]byte("try002c1.pb3"),
	[]byte("try002c2.pb3"),
	[]byte("try002c3.pb3"),
	[]byte("try002c4.pb3"),
	[]byte("try002c5.pb3"),
	[]byte("try002c6.pb3"),
	[]byte("try002d.pb3"),
}

const (
	effCircleRings  = 8
	effCirclePillar = 26
)

// 0x41bc20 对上层圆环分组：首环与数量。
var effCircleGroups = [12][2]int{
	{0, 1}, {1, 2}, {3, 2}, {5, 1}, {6, 1}, {7, 2},
	{9, 2}, {11, 1}, {12, 1}, {13, 2}, {15, 2}, {17, 1},
}

func effNewCircle(images []effImage) *effCircle {
	meshes := []*effLegacyMesh{
		effNewLegacyMesh(0, effUpright(30.0, 36.0), [3]float32{0, -12, 39}),
		effNewLegacyMesh(1, effUpright(5.0, 6.0), [3]float32{0, 2, 7.15}).blend(true),
	}
	// 0x41b740 / 0x41b8e0：每层高度递增，第 2、4 环除外。
	height := float32(1.25)
	for i := 0; i < 6; i++ {
		meshes = append(meshes, effNewLegacyMesh(2+i, effFlat(3.0, 0.0), [3]float32{2, height, 13}).blend(true))
		if i != 1 && i != 3 {
			height += 0.25
		}
	}
	height = 2.5
	for tier := 0; tier < 3; tier++ {
		for i := 0; i < 6; i++ {
			meshes = append(meshes, effNewLegacyMesh(2+i, effFlat(3.0, 0.0), [3]float32{2, height, 13}).blend(true))
			if i != 1 && i != 3 {
				height += 0.75
			}
		}
	}
	meshes = append(meshes, effNewLegacyMesh(8, effUpright(6.0, 20.0), [3]float32{2, -20, 12}).blend(true))
	return &effCircle{Scene: effMeshScene{Images: images, Meshes: meshes}, Requested: -1}
}

func (c *effCircle) groupAlpha(group int, alpha uint32) {
	if group < 0 || group >= len(effCircleGroups) {
		return
	}
	first, count := effCircleGroups[group][0], effCircleGroups[group][1]
	for ring := first; ring < first+count; ring++ {
		v := alpha
		if v > 255 {
			v = 255
		}
		c.Scene.Meshes[effCircleRings+ring].Alpha = v
	}
}

func (c *effCircle) advance(delta uint32, audio effAudioSink, volume uint32) error {
	c.Clock += delta
	angle := float32(c.Clock * 360 / 5000 % 360)
	reverse := 360.0 - angle
	directions := [6]float32{angle, angle, reverse, reverse, angle, reverse}
	for i, mesh := range c.Scene.Meshes[2:effCirclePillar] {
		mesh.Rotation[1] = directions[i%6]
	}
	switch c.State {
	case 0:
		if c.Requested != -1 {
			c.State = uint32(c.Requested)
			c.Requested = -1
			c.Elapsed = 0
			c.Played = false
		}
	case 1:
		if !c.Played {
			if audio != nil {
				if err := audio.PlayPreloaded(16, volume); err != nil {
					return err
				}
			}
			c.Played = true
		}
		c.Elapsed += minU32(delta, 200)
		if c.Elapsed >= 6500 {
			for group := 0; group < 12; group++ {
				c.groupAlpha(group, 255)
			}
			c.finish()
		} else {
			for group := 0; group < 12; group++ {
				start := 300 * uint32(group)
				if c.Elapsed >= start {
					t := c.Elapsed - start
					if t >= 3000 {
						c.groupAlpha(group, 255)
					} else {
						c.groupAlpha(group, 255*t/3000)
					}
				}
			}
		}
	case 2:
		if !c.Played {
			if audio != nil {
				if err := audio.PlayPreloaded(17, volume); err != nil {
					return err
				}
			}
			c.Played = true
		}
		c.Elapsed += minU32(delta, 200)
		if c.Elapsed >= 7000 {
			for group := 0; group < 12; group++ {
				c.groupAlpha(group, 0)
			}
			c.Scene.Meshes[effCirclePillar].Position = [3]float32{2, -20, 12}
			if audio != nil {
				if err := audio.StopPreloaded(17); err != nil {
					return err
				}
			}
			c.finish()
		} else {
			var rise float32
			if c.Elapsed >= 1000 {
				rise = 32.0
			} else {
				rise = float32(float64(c.Elapsed) * 32.0 / 1000.0)
			}
			c.Scene.Meshes[effCirclePillar].Position = [3]float32{2, rise - 20.0, 12}
			for group := 0; group < 12; group++ {
				start := 1500 + 300*uint32(group)
				if c.Elapsed >= start {
					t := c.Elapsed - start
					if t >= 2000 {
						c.groupAlpha(group, 0)
					} else {
						c.groupAlpha(group, 255-255*t/2000)
					}
				}
			}
		}
	}
	return nil
}

func (c *effCircle) finish() {
	c.State = 0
	c.Elapsed = 0
	c.Played = false
}

func (c *effCircle) effAdvance(delta uint32, ctx *effContext) error {
	return c.advance(delta, ctx.Audio, ctx.Volume)
}
func (c *effCircle) effQuads() []effWorldQuad { return c.Scene.quads() }
func (c *effCircle) effKind() uint16          { return 0x52 }
func (c *effCircle) effAppendDraw(sink *effDrawSink) {
	sink.Quads = append(sink.Quads, c.effQuads()...)
}

// ---------------- type 0x51 相机行走 ----------------

type effWalk struct {
	State     uint32
	Base      [3]uint32
	Elapsed   uint32
	Played    bool
	Requested int32
}

// effWalkOutput 是行走帧的输入：要驱动的视图、音频后端与预载音量。
type effWalkOutput struct {
	Camera *effCamera
	Audio  effAudioSink
	Volume uint32
}

func (w *effWalk) begin(state uint32) {
	w.State = state
	w.Requested = -1
	w.Elapsed = 0
	w.Played = false
}

// finishStep 是一步的共同结尾：基础 Z 前进，视图停在那里。
func (w *effWalk) finishStep(out *effWalkOutput, dz, y float32, then uint32) {
	base := effFloats3(w.Base)
	base[2] += dz
	base[1] = y
	w.Base = [3]uint32{math.Float32bits(base[0]), math.Float32bits(base[1]), math.Float32bits(base[2])}
	if out.Camera != nil {
		out.Camera.setViewPosition(base)
	}
	w.Elapsed = 0
	w.Played = false
	w.State = then
	if w.Requested != -1 {
		w.State = uint32(w.Requested)
		w.Requested = -1
	}
}

func (w *effWalk) play(out *effWalkOutput, slot uint8) error {
	if out.Audio != nil {
		if err := out.Audio.PlayPreloaded(slot, out.Volume); err != nil {
			return err
		}
	}
	w.Played = true
	return nil
}

// step 对应 0x420da0（慢）/0x420fb0（快）：前进 total 毫秒，
// walk 之前的半正弦头部起伏为 bob/10，然后下陷再恢复。
func (w *effWalk) step(delta uint32, out *effWalkOutput, timing [4]uint32, stride, bob float32, sound uint8, then uint32) error {
	total, walk, settle, tail := timing[0], timing[1], timing[2], timing[3]
	w.Elapsed += minU32(delta, 200)
	base := effFloats3(w.Base)
	if w.Elapsed >= total {
		w.finishStep(out, stride, base[1], then)
		return nil
	}
	t := float32(w.Elapsed)
	var forward float32
	if w.Elapsed >= walk {
		forward = stride
	} else {
		forward = float32(float64(t) * float64(stride) / float64(walk))
	}
	var rise float32
	if w.Elapsed < walk {
		degrees := float32(float64(t) * 180.0 / float64(walk))
		_, second := effQuarter(degrees, bob)
		rise = float32(float64(second) / 10.0)
	} else if w.Elapsed < settle {
		dip := t - float32(walk)
		rise = float32(0.0 - float64(dip)*0.019999999552965164/float64(settle-walk))
	} else {
		degrees := (t - float32(settle)) * 90.0 / float32(tail)
		_, second := effQuarter(degrees, 0.2)
		rise = float32(float64(second)/10.0 - 0.019999999552965164)
	}
	if out.Camera != nil {
		out.Camera.setViewPosition([3]float32{base[0] + 0, base[1] + rise, base[2] + forward})
	}
	if w.Elapsed >= walk && !w.Played {
		return w.play(out, sound)
	}
	return nil
}

// finalStep 对应 0x420b50：2 秒的最后一步，视点从 35 度抬到 60 度，
// 1.8 秒播放声音 20，结束于 80 度并停止通道 1。
func (w *effWalk) finalStep(delta uint32, out *effWalkOutput) error {
	w.Elapsed += minU32(delta, 200)
	base := effFloats3(w.Base)
	if w.Elapsed >= 2000 {
		z := base[2] + 1.0
		w.Base = [3]uint32{math.Float32bits(base[0]), math.Float32bits(-0.5), math.Float32bits(z)}
		if out.Camera != nil {
			out.Camera.setViewPosition([3]float32{base[0], -0.5, z})
			out.Camera.setViewAngle(0, 80.0)
		}
		w.State = 0
		w.Elapsed = 0
		w.Played = false
		if out.Audio != nil {
			return out.Audio.Stop(1)
		}
		return nil
	}
	t := float64(w.Elapsed)
	var forward, rise float32
	if w.Elapsed >= 1000 {
		later := t - 1000.0
		degrees := float32(90.0 - later*90.0/1000.0)
		_, second := effQuarter(degrees, 2.0)
		rise = second - 2.0
		if out.Camera != nil {
			out.Camera.setViewAngle(0, float32(later*25.0/1000.0)+35.0)
		}
		forward = float32(later*0.5/1000.0 + 0.5)
	} else {
		degrees := float32(t * 180.0 / 1000.0)
		_, second := effQuarter(degrees, 1.0)
		forward = float32(0.5 * t / 1000.0)
		rise = float32(float64(second) / 10.0)
	}
	if out.Camera != nil {
		out.Camera.setViewPosition([3]float32{base[0] + 0, base[1] + rise, base[2] + forward})
	}
	if w.Elapsed >= 1800 && !w.Played {
		if err := w.play(out, 20); err != nil {
			return err
		}
		if out.Audio != nil {
			return out.Audio.Stop(1)
		}
	}
	return nil
}

func (w *effWalk) advance(delta uint32, out *effWalkOutput) error {
	switch w.State {
	case 0:
		if w.Requested != -1 {
			w.begin(uint32(w.Requested))
		}
	case 90:
		w.Elapsed += delta
		if w.Requested != -1 {
			w.begin(uint32(w.Requested))
		} else if w.Elapsed > 600 {
			w.begin(1)
		}
	case 1:
		return w.step(delta, out, [4]uint32{1500, 1000, 1250, 250}, 0.2, 1.0, 16, 90)
	case 2:
		return w.step(delta, out, [4]uint32{900, 800, 850, 50}, 0.4, 0.8, 17, 2)
	case 3:
		return w.finalStep(delta, out)
	}
	return nil
}

func (w *effWalk) effAdvance(delta uint32, ctx *effContext) error {
	return w.advance(delta, &effWalkOutput{Camera: ctx.Camera, Audio: ctx.Audio, Volume: ctx.Volume})
}
func (w *effWalk) effQuads() []effWorldQuad     { return nil }
func (w *effWalk) effKind() uint16              { return 0x51 }
func (w *effWalk) effAppendDraw(_ *effDrawSink) {}

func minU32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

// ---------------- type 0x53 幕布 ----------------

type effCurtain struct {
	Scene       effMeshScene
	Background  *sceneObject
	State       uint32
	Requested   int32
	Visible     bool
	Clock       uint32
	Phase       uint32
	ActionClock uint32
	Angle       uint32
	Reveal      uint32
	HasReveal   bool
	Masks       [2][]byte
	Alpha       [2][]byte
}

// effNewCurtain 对应 Curtain::new：固定资源名，512 宽的图不存在时回退到另一组，
// 遮罩决定每像素的显现延迟。
func effNewCurtain(load effImageLoader) (*effCurtain, error) {
	c := &effCurtain{Requested: -1}
	primary := [2][]byte{[]byte("try007c3.pb3"), []byte("try007c4.pb3")}
	fallbackNames := [2][]byte{[]byte("try007c1.pb3"), []byte("try007c2.pb3")}
	maskNames := [2][2][]byte{
		{[]byte("try007d1.pb3"), []byte("try007d2.pb3")},
		{[]byte("try007d3.pb3"), []byte("try007d4.pb3")},
	}
	for i := 0; i < 2; i++ {
		img, err := effLoadCurtainImage(load, primary[i])
		if err != nil {
			return nil, err
		}
		fallback := img.width() != 512
		if fallback {
			img, err = effLoadCurtainImage(load, fallbackNames[i])
			if err != nil {
				return nil, err
			}
		}
		group := 1
		if fallback {
			group = 0
		}
		mask, err := effLoadCurtainImage(load, maskNames[group][i])
		if err != nil {
			return nil, err
		}
		if img.width() != mask.width() || img.height() != mask.height() {
			return nil, fmt.Errorf("curtain mask dimensions differ")
		}
		count := img.width() * img.height()
		c.Masks[i] = make([]byte, count)
		c.Alpha[i] = make([]byte, count)
		for p := 0; p < count; p++ {
			c.Masks[i][p] = mask.Pixels.RGBA[p*4+1]
			c.Alpha[i][p] = img.Pixels.RGBA[p*4+3]
		}
		img.Alpha = true
		c.Scene.Images = append(c.Scene.Images, *img)
	}
	draw := newDrawState()
	draw.Words[0] = 1
	draw.Words[4] = 1024
	draw.Words[5] = 614
	draw.Words[10] = 64
	background := newSceneObject()
	backgroundImage, err := effLoadCurtainImage(load, []byte("__try007a.pb3"))
	if err != nil {
		return nil, err
	}
	effBindImage(background, backgroundImage)
	background.Draw = draw
	c.Background = background
	c.Scene.Meshes = []*effLegacyMesh{
		effNewLegacyMesh(0, [4][3]float32{
			{-20.0, 12.5, 0.0},
			{0.0, 12.5, 0.0},
			{-20.0, -7.5, 0.0},
			{0.0, -7.5, 0.0},
		}, [3]float32{-0.3, 0.0, 28.0}).blend(true),
		effNewLegacyMesh(1, [4][3]float32{
			{0.0, 12.5, 0.0},
			{20.0, 12.5, 0.0},
			{0.0, -7.5, 0.0},
			{20.0, -7.5, 0.0},
		}, [3]float32{0.1, 0.0, 28.0}).blend(true),
	}
	return c, nil
}

func (c *effCurtain) advance(delta uint32) error {
	if c.State == 0 && c.Requested > 0 {
		c.State = uint32(c.Requested)
		c.Requested = -1
	}
	switch c.State {
	case 1:
		c.Reveal = 0
		c.HasReveal = true
		c.Visible = true
		c.State = 10
	case 2:
		c.Visible = false
		c.State = 0
	case 3:
		c.Visible = true
		c.State = 0
	case 4, 5:
		c.ActionClock = 0
		if c.State == 4 {
			c.State = 11
		} else {
			c.State = 12
		}
	case 10:
		if !c.HasReveal {
			c.State = 0
		}
	case 11:
		c.ActionClock += delta
		if c.ActionClock >= 800 {
			c.State = 0
			c.Angle = math.Float32bits(5.0)
		} else {
			_, second := effQuarter(float32(float64(c.ActionClock)*90.0/800.0), 5.0)
			c.Angle = math.Float32bits(second)
		}
	case 12:
		c.ActionClock += delta
		if c.ActionClock >= 500 {
			c.Visible = false
			c.State = 0
		} else {
			for _, mesh := range c.Scene.Meshes {
				alpha := uint32(256) - (c.ActionClock<<8)/500
				if alpha > 255 {
					alpha = 255
				}
				mesh.Alpha = alpha
			}
		}
	}
	c.Clock += delta
	var offset float32
	switch c.Phase {
	case 0, 2:
		t := float32(math.Min(float64(c.Clock)/2000.0, 1.0))
		if c.Phase == 0 {
			offset = t
		} else {
			offset = 1.0 - t
		}
		if c.Clock >= 2000 {
			c.Clock = 0
			c.Phase++
		}
	case 1:
		if c.Clock > 200 {
			c.Clock = 0
			c.Phase = 2
		}
		offset = 1.0
	default:
		if c.Clock > 200 {
			c.Clock = 0
			c.Phase = 0
		}
		offset = 0.0
	}
	angle := math.Float32frombits(c.Angle)
	c.Scene.Meshes[0].Rotation[1] = angle + offset
	c.Scene.Meshes[1].Rotation[1] = angle - offset
	// 0x41c710 在状态机之后更新像素遮罩。
	if c.HasReveal {
		elapsed := c.Reveal + delta
		if elapsed > 5000 {
			elapsed = 5000
		}
		for i := 0; i < 2; i++ {
			image := &c.Scene.Images[i]
			pixels := make([]byte, len(image.Pixels.RGBA))
			copy(pixels, image.Pixels.RGBA)
			count := len(pixels) / 4
			if len(c.Masks[i]) < count {
				count = len(c.Masks[i])
			}
			if len(c.Alpha[i]) < count {
				count = len(c.Alpha[i])
			}
			for p := 0; p < count; p++ {
				start := uint32(c.Masks[i][p]) * 4000 / 255
				var sat uint32
				if elapsed > start {
					sat = elapsed - start
					if sat > 1000 {
						sat = 1000
					}
				}
				pixels[p*4+3] = byte(uint32(c.Alpha[i][p]) * sat / 1000)
			}
			image.Pixels.RGBA = pixels
		}
		if elapsed == 5000 {
			c.HasReveal = false
		} else {
			c.Reveal = elapsed
		}
	}
	return nil
}

func (c *effCurtain) effAdvance(delta uint32, _ *effContext) error { return c.advance(delta) }
func (c *effCurtain) effQuads() []effWorldQuad {
	if !c.Visible {
		return nil
	}
	return c.Scene.quads()
}
func (c *effCurtain) effKind() uint16 { return 0x53 }
func (c *effCurtain) effAppendDraw(sink *effDrawSink) {
	sink.addObject(c.Background)
	sink.Quads = append(sink.Quads, c.effQuads()...)
}

// ---------------- type 0x54 魔法 ----------------

type effSpark struct {
	XYZ   [3]uint32
	Speed uint32
	Delay uint32
	Clock uint32
	Alpha uint32
}

type effMagic struct {
	Scene      effMeshScene
	Sparks     []*effSpark
	SparkImage *effImage
	Alternate  *effImage
	State      uint32
	Requested  int32
	Clock      uint32
	Reveal     uint32
	Fade       uint32
	Played     bool
}

func effNewMagic(load effImageLoader, random *effRandom) (*effMagic, error) {
	m := &effMagic{Requested: -1}
	for _, name := range [][]byte{
		[]byte("try008a.pb3"), []byte("try008b.pb3"), []byte("try008c.pb3"),
		[]byte("try008d.pb3"), []byte("try008e.pb3"),
	} {
		img, err := effLoadCurtainImage(load, name)
		if err != nil {
			return nil, err
		}
		m.Scene.Images = append(m.Scene.Images, *img)
	}
	var err error
	m.SparkImage, err = effLoadCurtainImage(load, []byte("try008z.pb3"))
	if err != nil {
		return nil, err
	}
	m.Alternate, err = effLoadCurtainImage(load, []byte("try008z2.pb3"))
	if err != nil {
		return nil, err
	}
	for i, y := range []float32{0.0, 0.1, 0.3, 0.4, 0.5} {
		mesh := effNewLegacyMesh(i, [4][3]float32{
			{-1.0, y, 1.0},
			{1.0, y, 1.0},
			{-1.0, y, -1.0},
			{1.0, y, -1.0},
		}, [3]float32{-0.16, 0.97, 2.0}).blend(true)
		mesh.Rotation[0] = -90.0
		mesh.Alpha = 0
		m.Scene.Meshes = append(m.Scene.Meshes, mesh)
	}
	for i := 0; i < 512; i++ {
		x := float32(effUnitX87(random)*4.0 - 2.0)
		r := effUnitX87(random)
		z := float32(r + r + 1.0)
		y := float32(effUnitX87(random)*10.0 - 5.0)
		speed := float32(effUnitX87(random)*2000.0-1000.0) + 8000.0
		m.Sparks = append(m.Sparks, &effSpark{
			XYZ:   [3]uint32{math.Float32bits(x), math.Float32bits(y), math.Float32bits(z)},
			Speed: math.Float32bits(speed),
			Delay: random.nextValue() % 1000,
		})
	}
	return m, nil
}

func (m *effMagic) request(value uint32) {
	switch value {
	case 10, 11, 20, 22:
		m.Requested = int32(value)
	case 50:
		m.SparkImage = m.Alternate
	}
}

func (m *effMagic) advance(delta uint32, audio effAudioSink, volume uint32) error {
	if delta > 200 {
		delta = 200
	}
	m.Clock += delta
	angle := float32(m.Clock*3600/6000%3600) / 10.0
	for i, mesh := range m.Scene.Meshes {
		if i == 0 || i == 2 {
			mesh.Rotation[1] = angle
		} else {
			mesh.Rotation[1] = 360.0 - angle
		}
	}
	if m.Requested != -1 && uint32(m.Requested) != m.State {
		m.State = uint32(m.Requested)
		m.Requested = -1
	}
	if m.State < 10 || m.State == 11 {
		m.Reveal += delta
		var time uint32
		hasTime := false
		if m.State == 11 {
			time = m.Reveal
			hasTime = true
		} else if m.Reveal > 1500 {
			time = m.Reveal - 1500
			hasTime = true
		}
		if hasTime {
			complete := 0
			for i, mesh := range m.Scene.Meshes {
				delay := 200 * uint32(4-i)
				if time > delay {
					if !m.Played {
						if audio != nil {
							if err := audio.PlayPreloaded(16, volume); err != nil {
								return err
							}
						}
						m.Played = true
					}
					t := time - delay
					duration := 500 + 50*uint32(i)
					if t >= duration {
						mesh.Scale = 1.0
						mesh.Alpha = 256
						complete++
					} else {
						mesh.Scale = float32(t) / float32(duration)
						mesh.Alpha = t << 8 / duration
					}
				}
			}
			if m.State == 11 && complete == 5 {
				m.State = 12
			}
		}
	}
	if m.State == 20 || m.State == 22 {
		m.Fade += delta
	}
	for _, mesh := range m.Scene.Meshes {
		if m.State == 20 {
			if m.Fade >= 1000 {
				m.State = 21
				mesh.Alpha = 0
			} else {
				mesh.Alpha = 256 - (m.Fade<<8)/1000
			}
		} else if m.State == 21 {
			mesh.Alpha = 0
		}
	}
	for _, spark := range m.Sparks {
		y := math.Float32frombits(spark.XYZ[1]) +
			float32(float64(delta)*10.0/float64(math.Float32frombits(spark.Speed)))
		if y >= 5.0 {
			spark.XYZ[1] = math.Float32bits(y - 10.0)
		} else {
			spark.XYZ[1] = math.Float32bits(y)
		}
		if spark.Delay != 0 {
			if spark.Delay > delta {
				spark.Delay -= delta
			} else {
				spark.Delay = 0
			}
		} else {
			spark.Clock += delta
		}
		if spark.Clock == 0 {
			continue
		}
		t := spark.Clock
		var alpha uint32
		if t < 500 {
			alpha = t << 7 / 500
		} else {
			p := (t - 500) % 1000
			if p < 500 {
				alpha = p<<7/500 + 128
			} else {
				alpha = 256 - ((p-500)<<7)/500
			}
		}
		if m.State == 20 || m.State == 22 {
			if m.Fade >= 1000 {
				m.State++
				alpha = 0
			} else {
				alpha -= alpha * m.Fade / 1000
			}
		} else if m.State == 21 || m.State == 23 {
			alpha = 0
		}
		if alpha > 255 {
			alpha = 255
		}
		spark.Alpha = alpha
	}
	for _, mesh := range m.Scene.Meshes {
		if mesh.Alpha > 255 {
			mesh.Alpha = 255
		}
	}
	return nil
}

func (m *effMagic) effAdvance(delta uint32, ctx *effContext) error {
	return m.advance(delta, ctx.Audio, ctx.Volume)
}
func (m *effMagic) effQuads() []effWorldQuad { return m.Scene.quads() }
func (m *effMagic) effKind() uint16          { return 0x54 }
func (m *effMagic) effAppendDraw(sink *effDrawSink) {
	sink.Quads = append(sink.Quads, m.effQuads()...)
	for _, spark := range m.Sparks {
		if spark.Alpha == 0 || m.SparkImage == nil {
			continue
		}
		rect := [4]int32{0, 0, int32(m.SparkImage.width()), int32(m.SparkImage.height())}
		sink.Billboards = append(sink.Billboards, effBillboard{
			Image:    m.SparkImage,
			Position: [3]float32{math.Float32frombits(spark.XYZ[0]), math.Float32frombits(spark.XYZ[1]), math.Float32frombits(spark.XYZ[2])},
			HalfSize: [2]float32{0.1, 0.1},
			Alpha:    spark.Alpha,
			Blend:    effBlendAdditive,
			Rect:     rect,
		})
	}
}

// ---------------- type 0x57 漩涡 ----------------

type effVortex struct {
	Scene         effMeshScene
	RingClock     uint32
	ParticleClock uint32
	Heights       [6]uint32
}

func effNewVortex(load effImageLoader, random *effRandom) (*effVortex, error) {
	var images []effImage
	for _, name := range [][]byte{
		[]byte("__ev-xx004a.pb3"),
		[]byte("__ev-xx004g.pb3"),
		[]byte("__ev-xx004f.pb3"),
		[]byte("__ev-xx004b1.pb3"),
		[]byte("it011d1.pb3"),
		[]byte("it011d2.pb3"),
		[]byte("it011d3.pb3"),
		[]byte("it011d4.pb3"),
		[]byte("it011c.pb3"),
		[]byte("__ev-xx004e.pb3"),
		[]byte("__ev-xx004b2.pb3"),
	} {
		img, err := effLoadCurtainImage(load, name)
		if err != nil {
			return nil, err
		}
		images = append(images, *img)
	}
	return effNewVortexWithImages(images, random), nil
}

func effNewVortexWithImages(images []effImage, random *effRandom) *effVortex {
	v := &effVortex{Scene: effMeshScene{Images: images}}
	v.Scene.Meshes = []*effLegacyMesh{
		effNewLegacyMesh(0, effUprightBox(-15.0, 9.0, 15.0, -9.0), [3]float32{0, 0, 32}),
		effNewLegacyMesh(1, effUprightBox(-15.0, 9.0, 15.0, -9.0), [3]float32{0, 0, 31.9}),
		effNewLegacyMesh(2, effUprightBox(-0.5, 0.5, 0.5, -0.5), [3]float32{-0.17, 0.17, 1.2}).blend(true),
		effNewLegacyMesh(3, effUprightBox(-2.3, 3.8, 1.7, -0.2), [3]float32{2.6, -2.5, 10.0}).blend(true),
	}
	v.Scene.Meshes[1].Alpha = 0
	for image := 4; image < 8; image++ {
		mesh := effNewLegacyMesh(image, [4][3]float32{
			{-12.0, 0.0, 12.0},
			{12.0, 0.0, 12.0},
			{-12.0, 0.0, -12.0},
			{12.0, 0.0, -12.0},
		}, [3]float32{2.6, -2.5, 10.1}).blend(true)
		mesh.Alpha = 0
		v.Scene.Meshes = append(v.Scene.Meshes, mesh)
	}
	height := float32(-0.6)
	for h := 0; h < 6; h++ {
		v.Heights[h] = math.Float32bits(height)
		// 创建时按整 11 度步进，与运行时每帧 11.25 度不同。
		for angle := uint32(0); angle < 352; angle += 11 {
			tile := random.nextValue() % 8
			u := float32(tile&3) * 0.25
			vv := float32(tile>>2) * 0.25
			x, z := effQuarter(float32(angle), 1.5)
			mesh := effNewLegacyMesh(8, effUprightBox(-0.1, 0.1, 0.1, -0.1), [3]float32{x - 0.17, height, z + 1.2}).blend(true)
			mesh.Rotation[1] = float32((450 - angle) % 360)
			mesh.UV = [4]float32{u, vv, u + 0.25, vv + 0.25}
			v.Scene.Meshes = append(v.Scene.Meshes, mesh)
		}
		height = float32(float64(height) + float64(float32(0.3)))
	}
	return v
}

func (v *effVortex) request(value uint32) {
	if value == 10 {
		v.Scene.Meshes[2].Image = 9
		v.Scene.Meshes[3].Image = 10
		for _, index := range []int{1, 4, 5, 6, 7} {
			v.Scene.Meshes[index].Alpha = 255
		}
	}
}

func (v *effVortex) advance(delta uint32) {
	if delta > 200 {
		delta = 200
	}
	v.RingClock += delta
	angle := float32(v.RingClock*3600/30000%3600) / 10.0
	for i, mesh := range v.Scene.Meshes[4:8] {
		if i&1 == 0 {
			mesh.Rotation[1] = angle
		} else {
			mesh.Rotation[1] = 360.0 - angle
		}
	}
	v.ParticleClock += delta
	phase := v.ParticleClock * 36000 / 4000 % 36000
	step := float32(2000*delta/3000) / 1000.0
	for ring := 0; ring < 6; ring++ {
		height := math.Float32frombits(v.Heights[ring]) - step
		if height <= -0.9 {
			height = float32(float64(height) + float64(float32(1.8)))
		}
		v.Heights[ring] = math.Float32bits(height)
		for particle := 0; particle < 32; particle++ {
			a := (uint32(particle)*1125 + phase) % 36000
			if ring&1 == 0 {
				a = (36000 - a) % 36000
			}
			x, z := effQuarter(float32(a)/100.0, 1.5)
			mesh := v.Scene.Meshes[8+ring*32+particle]
			mesh.Position = [3]float32{x - 0.17, height, z + 1.2}
			mesh.Rotation[1] = float32((45000 - a) % 36000 / 100)
		}
	}
}

func (v *effVortex) effAdvance(delta uint32, _ *effContext) error {
	v.advance(delta)
	return nil
}
func (v *effVortex) effQuads() []effWorldQuad { return v.Scene.quads() }
func (v *effVortex) effKind() uint16          { return 0x57 }
func (v *effVortex) effAppendDraw(sink *effDrawSink) {
	sink.Quads = append(sink.Quads, v.effQuads()...)
}

// ---------------- type 0x55 精灵 ----------------

type effSpriteRotationSpec struct {
	Next     int32
	Mode     uint32
	Duration uint32
	Degrees  int32
}

type effSprites struct {
	Objects        [3]*sceneObject
	State          uint32
	Requested      int32
	Positions      [3][3]uint32
	Base           [3]uint32
	Phase          uint32
	Clock          uint32
	SoundPhase     bool
	SecondClock    uint32
	ExitClock      uint32
	Segment        uint32
	ExitSegment    uint32
	HasExitSegment bool
	SecondStarted  bool
	ExitSound      bool
	Rotation       [3]*effRotationTrack
	Motion         [3]*effWorldMotion
}

func effNewSprites(images []effImage) *effSprites {
	s := &effSprites{}
	for i := 0; i < 3; i++ {
		object := newSceneObject()
		object.Shown = false
		if i < len(images) {
			effBindImage(object, &images[i])
		}
		s.Objects[i] = object
	}
	return s
}

func (s *effSprites) initialize(index int) {
	object := s.Objects[index]
	draw := newDrawState()
	draw.Words[0] = 2
	draw.Words[15] = math.Float32bits(5.0)
	animation := &frameAnim{}
	count := [3]int{24, 12, 8}[index]
	for frame := 0; frame < count; frame++ {
		animation.frames[frame] = frameAnimKey{
			Next:     int32(frame/4*4 + (frame+1)%4),
			Duration: 100,
			Words:    [6]int16{int16(frame / 4 * 256), int16(frame % 4 * 192), 256, 192, 128, 96},
		}
	}
	effStartAnimation(animation, draw, 0)
	draw.frameAnim = animation
	if index == 1 {
		track := &effRotationTrack{Playing: true}
		track.Keys[0] = effRotationKey{Next: 1, Mode: 1, Duration: 500, Value: 500}
		track.Keys[1] = effRotationKey{Next: 2, Mode: 0x8001, Duration: 1000, Value: -500}
		track.Keys[2] = effRotationKey{Next: 1, Mode: 1, Duration: 1000, Value: 500}
		s.Rotation[1] = track
	}
	object.Draw = draw
	object.Shown = true
	table := [3][3]float32{{-4.0, 1.5, 7.0}, {3.3, 4.0, 5.0}, {3.0, 3.5, 3.0}}
	s.position(index, table[index])
}

func (s *effSprites) position(index int, xyz [3]float32) {
	s.Positions[index] = [3]uint32{math.Float32bits(xyz[0]), math.Float32bits(xyz[1]), math.Float32bits(xyz[2])}
	if draw := s.Objects[index].Draw; draw != nil {
		copy(draw.Words[11:14], s.Positions[index][:])
	}
}

func (s *effSprites) moveTo(index int, xyz [3]float32, mode, duration uint32) {
	s.Positions[index] = [3]uint32{math.Float32bits(xyz[0]), math.Float32bits(xyz[1]), math.Float32bits(xyz[2])}
	if draw := s.Objects[index].Draw; draw != nil {
		motion := &effWorldMotion{Legacy20070119: true}
		motion.Keys[0] = effMotionKey{
			Next:     -1,
			XYZ:      s.Positions[index],
			Mode:     mode,
			Duration: duration,
		}
		motion.start([3]uint32{draw.Words[11], draw.Words[12], draw.Words[13]}, 0)
		s.Motion[index] = motion
	}
}

func (s *effSprites) group(index, group int) {
	if draw := s.Objects[index].Draw; draw != nil && draw.frameAnim != nil {
		effStartAnimation(draw.frameAnim, draw, group*4)
	}
}

func (s *effSprites) rotations(index int, keys []effSpriteRotationSpec) {
	if draw := s.Objects[index].Draw; draw != nil {
		track := &effRotationTrack{Playing: true, Base: int32(draw.Words[20])}
		for i, key := range keys {
			if i >= len(track.Keys) {
				break
			}
			track.Keys[i] = effRotationKey{
				Next:     key.Next,
				Mode:     key.Mode,
				Duration: key.Duration,
				Value:    key.Degrees * 100,
			}
		}
		s.Rotation[index] = track
	}
}

func (s *effSprites) moving(index int) bool { return s.Motion[index] != nil }

func (s *effSprites) stopRotation(index int) {
	s.Rotation[index] = nil
	if draw := s.Objects[index].Draw; draw != nil {
		draw.Words[20] = 0
	}
}

func (s *effSprites) angle(index int, degrees int32) {
	if draw := s.Objects[index].Draw; draw != nil {
		draw.Words[20] = uint32(degrees * 100)
	}
}

// advanceObject 对应 0x418d20 对单个对象的轨道推进：帧动画、旋转轨道、世界运动。
func (s *effSprites) advanceObject(index int, delta uint32) {
	object := s.Objects[index]
	if object == nil || object.Draw == nil {
		return
	}
	effAdvanceDrawEffects(object.Draw, delta)
	if track := s.Rotation[index]; track != nil {
		if end, done := track.advance(delta, &object.Draw.Words); done {
			s.Rotation[index] = nil
			if end == -2 {
				object.Dispose = true
			}
		}
	}
	if motion := s.Motion[index]; motion != nil {
		if end, done := motion.advance(delta, &object.Draw.Words); done {
			s.Motion[index] = nil
			if end == -2 {
				object.Dispose = true
			}
		}
	}
}

// stepping 对应 0x41a6e0：接近，然后每 700ms 两个小步；请求 10 退出循环。
func (s *effSprites) stepping(delta uint32, audio effAudioSink, volume uint32) {
	if s.Phase == 0 {
		s.position(0, [3]float32{6.0, 3.3, 5.0})
		s.moveTo(0, [3]float32{0.5, 3.3, 5.0}, 0, 800)
		s.Phase = 1
		s.SoundPhase = false
	}
	if s.Phase == 1 && !s.moving(0) {
		s.Phase = 2
		s.rotations(0, []effSpriteRotationSpec{
			{1, 0, 100, 5},
			{2, 0x8000, 100, 0},
			{3, 0, 100, 5},
			{4, 0x8000, 100, 0},
			{0, 255, 300, 0},
		})
		s.Base = s.Positions[0]
	}
	if s.Phase == 2 {
		s.Clock += delta
		t := s.Clock % 700
		if (t < 100 && !s.SoundPhase) || (t >= 200 && t < 300 && s.SoundPhase) {
			if audio != nil {
				audio.PlayPreloaded(16, volume)
			}
			s.SoundPhase = !s.SoundPhase
		}
		if math.Float32frombits(s.Positions[0][0]) > -1.0 {
			first := float64(s.Clock/700) * float64(float32(0.2))
			if t < 100 {
				first += float64(t) * float64(float32(0.1)) / 100.0
			} else {
				first += float64(float32(0.1))
			}
			var second float64
			if t >= 200 && t < 300 {
				second = float64(t-200) * float64(float32(0.1)) / 100.0
			} else {
				second = float64(float32(0.1))
			}
			base := effFloats3(s.Base)
			s.position(0, [3]float32{
				float32(float64(base[0]) - (float64(float32(first)) + second)),
				base[1],
				base[2],
			})
		}
		if s.Requested == 10 {
			s.State = 10
			s.Requested = -1
			s.stopRotation(0)
			base := effFloats3(s.Positions[0])
			s.moveTo(0, [3]float32{base[0] - 3.0, base[1] + 3.0, base[2]}, 0, 300)
			s.Phase = 0
			s.Clock = 0
			s.group(0, 4)
		}
	}
	if s.State != 10 {
		base := effFloats3(s.Positions[0])
		s.position(1, [3]float32{base[0] - 1.0, base[1] - 0.1, 5.0})
	}
}

// swooping 对应 0x41a2d0：围绕精灵 1 交替俯冲，请求 11 离场。
func (s *effSprites) swooping(audio effAudioSink, volume uint32) {
	if s.moving(0) {
		return
	}
	base := effFloats3(s.Positions[1])
	x, y, z := base[0], base[1], base[2]
	if s.Phase%2 == 0 {
		if s.Requested == 11 {
			s.Requested = -1
			s.position(0, [3]float32{6.0, 0.5, -1.0})
			s.moveTo(0, [3]float32{-6.0, 3.5, 11.0}, 0, 300)
			s.rotations(1, []effSpriteRotationSpec{
				{1, 0, 400, 0},
				{2, 0, 400, 0},
				{3, 1, 500, 5},
				{4, 0x8001, 1000, -5},
				{3, 1, 1000, 5},
			})
			s.moveTo(1, [3]float32{-0.5, 2.8, 5.0}, 1, 1000)
			s.State = 95
			if audio != nil {
				audio.PlayPreloaded(17, volume)
			}
		} else {
			dx := float32(-4.0)
			if s.Phase != 0 {
				dx = 4.0
			}
			s.position(0, [3]float32{x + dx, y + 5.0, z})
			s.moveTo(0, [3]float32{x, y + 0.8, z}, 0, 300)
			s.Phase++
		}
	} else {
		dx := float32(-4.0)
		if s.Phase == 1 {
			dx = 4.0
		}
		s.moveTo(0, [3]float32{x + dx, y + 5.0, z}, 0, 300)
		s.Phase = (s.Phase + 1) % 4
		if audio != nil {
			audio.PlayPreloaded(16, volume)
		}
		if y > 2.0 {
			s.position(1, [3]float32{x, y - 0.1, z})
		}
	}
}

// crossing 对应 0x419ba0：交叉飞行与弹跳旋转；请求 17 在段边界退出。
func (s *effSprites) crossing(delta uint32, audio effAudioSink, volume uint32) {
	s.Clock += delta
	if s.State == 17 {
		if !s.ExitSound {
			if audio != nil {
				audio.PlayPreloaded(17, volume)
			}
			s.ExitSound = true
		}
		s.ExitClock += delta
		t := s.ExitClock
		if t >= 300 {
			s.position(0, [3]float32{0.0, 3.1, 0.5})
		} else {
			s.position(0, [3]float32{0.0, 3.05, float32(11.0 - float64(t)*10.5/300.0)})
		}
	} else {
		segment := s.Clock % 2000 / 500
		if segment != s.Segment {
			if audio != nil {
				audio.PlayPreloaded(17, volume)
			}
		}
		t := float64(s.Clock%500) / 500.0
		x := 9.0 * t
		if segment%2 == 0 {
			x -= 6.0
		} else {
			x -= 3.0
		}
		var y float64
		if segment < 2 {
			y = 6.5 - 6.0*t
		} else {
			y = 0.5 + 6.0*t
		}
		var z float64
		if segment%2 == 0 {
			z = 11.0 - 12.0*t
		} else {
			z = 12.0*t - 1.0
		}
		s.position(0, [3]float32{float32(x), float32(y), float32(z)})
		s.Segment = segment
	}
	s.SecondClock += delta
	if s.State == 17 {
		base := effFloats3(s.Base)
		t := float64(minU32(s.ExitClock, 500)) / 500.0
		if s.ExitClock < 500 {
			if !s.SoundPhase {
				if audio != nil {
					audio.PlayPreloaded(16, volume)
				}
				s.SoundPhase = true
			}
			s.angle(1, int32(720*s.ExitClock/500%360))
		}
		s.position(1, [3]float32{
			float32(float64(base[0]) + 4.0*t),
			float32(float64(base[1]) + t),
			float32(float64(base[2]) - 6.0*t),
		})
	} else {
		if !s.SecondStarted && s.SecondClock >= 300 {
			s.SecondClock -= 300
			s.SecondStarted = true
			s.stopRotation(1)
		}
		if s.SecondStarted {
			t := s.SecondClock % 1000
			second := t >= 500
			if second == s.SoundPhase {
				if audio != nil {
					audio.PlayPreloaded(16, volume)
				}
				s.SoundPhase = !s.SoundPhase
			}
			phase := t % 500
			_, sin := effQuarter(float32(phase)*180.0/500.0, 0.8)
			y := 3.8 + sin
			var x float32
			if second {
				x = 1.5 - float32(phase)*3.0/500.0
			} else {
				x = float32(phase)*3.0/500.0 - 1.5
			}
			s.position(1, [3]float32{x, y, 5.0})
			angle := 720 * phase / 500 % 360
			if second {
				s.angle(1, int32(360-angle))
			} else {
				s.angle(1, int32(angle))
			}
		}
	}
	if s.Requested == 17 {
		if !s.HasExitSegment {
			s.ExitSegment = s.Segment
			s.HasExitSegment = true
		}
		if s.ExitSegment != s.Segment {
			s.ExitSegment = s.Segment
			s.State = 17
			s.ExitClock = s.Clock % 500
			s.SoundPhase = false
		}
	}
}

func (s *effSprites) request(value uint32) error {
	switch {
	case (value >= 1 && value <= 4) || (value >= 6 && value <= 8) || (value >= 10 && value <= 14) || value == 17:
		s.Requested = int32(value)
	case value == 5 || value == 15 || value == 16:
		index, group := 0, 5
		if value == 5 {
			index, group = 1, 1
		} else if value == 15 {
			index, group = 1, 2
		}
		s.group(index, group)
	}
	return nil
}

func (s *effSprites) advance(delta uint32, audio effAudioSink, volume uint32) error {
	if s.State == 0 && s.Requested > 0 {
		s.State = uint32(s.Requested)
		s.Requested = -1
	}
	switch {
	case s.State >= 1 && s.State <= 3:
		index := int(s.State - 1)
		s.initialize(index)
		positions := [3][3]float32{{-0.7, 3.2, 5.0}, {1.0, 4.0, 5.0}, {-1.6, 2.5, 5.0}}
		modes := [3]uint32{1, 0, 1}
		durations := [3]uint32{500, 3000, 1000}
		s.moveTo(index, positions[index], modes[index], durations[index])
		s.State = 90 + uint32(index)
	case s.State == 4:
		s.moveTo(0, [3]float32{1.0, 2.8, -1.0}, 0, 500)
		s.moveTo(2, [3]float32{-2.5, 3.0, -2.0}, 0, 500)
		s.moveTo(1, [3]float32{-1.0, 2.7, 5.0}, 0, 5000)
		s.State = 90
	case s.State == 6:
		s.group(0, 2)
		s.position(0, [3]float32{6.0, 4.0, -1.0})
		s.moveTo(0, [3]float32{-6.0, 4.7, 11.0}, 0, 1000)
		s.rotations(0, []effSpriteRotationSpec{{-1, 0, 1000, 0}})
		if audio != nil {
			audio.PlayPreloaded(17, volume)
		}
		s.State = 95
	case s.State == 7 || s.State == 12 || s.State == 13:
		state := s.State
		if state == 7 {
			s.group(0, 1)
		}
		if state == 7 {
			s.position(0, [3]float32{-6.0, 4.0, 11.0})
		} else {
			s.position(0, [3]float32{6.0, 4.5, 11.0})
		}
		var target [3]float32
		switch state {
		case 7:
			target = [3]float32{1.0, 2.5, -1.0}
		case 12:
			target = [3]float32{-1.0, 2.5, -1.0}
		default:
			target = [3]float32{-6.0, 2.5, -1.0}
		}
		s.moveTo(0, target, 0, 300)
		if state == 7 {
			if draw := s.Objects[1].Draw; draw != nil {
				draw.Words[20] = 0
			}
		}
		mode := uint32(0)
		if state != 7 {
			mode = 0x8000
		}
		s.rotations(1, []effSpriteRotationSpec{
			{1, mode, 400, 0},
			{2, mode, 400, 0},
			{3, 1, 500, 5},
			{4, 0x8001, 1000, -5},
			{3, 1, 1000, 5},
		})
		var target1 [3]float32
		switch state {
		case 7:
			target1 = [3]float32{-0.5, 3.2, 5.0}
		case 12:
			target1 = [3]float32{-1.0, 3.2, 5.0}
		default:
			target1 = [3]float32{-1.5, 3.8, 5.0}
		}
		s.moveTo(1, target1, 1, 1000)
		if state == 12 && audio != nil {
			audio.PlayPreloaded(16, volume)
		}
		if audio != nil {
			audio.PlayPreloaded(17, volume)
		}
		s.State = 95
	case s.State == 8:
		s.Phase = 0
		s.Clock = 0
		s.State = 9
		s.stepping(delta, audio, volume)
	case s.State == 9:
		s.stepping(delta, audio, volume)
	case s.State == 10:
		s.swooping(audio, volume)
	case s.State == 14:
		s.State = 20
		s.Clock = 0
		s.SecondClock = 0
		s.Segment = 0
		s.HasExitSegment = false
		s.ExitSound = false
		s.SoundPhase = false
		s.SecondStarted = false
		s.crossing(delta, audio, volume)
	case s.State == 17 || s.State == 20:
		s.crossing(delta, audio, volume)
	case s.State == 95:
		allStopped := true
		for i := 0; i < 3; i++ {
			if s.Motion[i] != nil {
				allStopped = false
			}
		}
		if allStopped {
			s.State = 0
		}
	case s.State >= 90 && s.State <= 92:
		if s.Motion[s.State-90] == nil {
			s.State = 0
		}
	}
	for i := 0; i < 3; i++ {
		s.advanceObject(i, delta)
	}
	return nil
}

func (s *effSprites) effAdvance(delta uint32, ctx *effContext) error {
	return s.advance(delta, ctx.Audio, ctx.Volume)
}
func (s *effSprites) effQuads() []effWorldQuad { return nil }
func (s *effSprites) effKind() uint16          { return 0x55 }
func (s *effSprites) effAppendDraw(sink *effDrawSink) {
	for _, object := range s.Objects {
		sink.addObject(object)
	}
}

// ---------------- 效果池的旧式效果操作（legacy.rs 的 SceneHost 方法） ----------------

// installLegacy 对应 create_* 的公共尾部：超过 3 的槽位被忽略（返回 false），
// 否则先替换旧槽再安装新对象。
func (p *effPool) installLegacy(slot uint32, effect effLegacyEffect, audio effAudioSink) (bool, error) {
	if slot > 3 {
		return false, nil
	}
	if err := p.replaceSlot(uint8(slot), audio); err != nil {
		return false, err
	}
	p.Legacy[uint8(slot)] = effect
	return true, nil
}

// queryLegacyEffect 对应 0x22ae -> 0x417c90：返回效果状态或 -1。
func (p *effPool) queryLegacyEffect(slot uint8) (uint32, bool) {
	effect := p.Legacy[slot]
	if effect == nil {
		return 0, false
	}
	switch e := effect.(type) {
	case *effMagic:
		if e.Requested == -1 {
			return e.State, true
		}
	case *effCurtain:
		if e.Requested == -1 {
			return e.State, true
		}
	case *effSprites:
		if e.Requested == -1 {
			return e.State, true
		}
	case *effWalk:
		if e.State != 0 {
			return e.State, true
		}
	case *effCircle:
		if e.Requested == -1 {
			return e.State, true
		}
	case *effVortex:
		_ = e
		return 0, true
	}
	return ^uint32(0), true
}

// setLegacyEffect 对应 0x22af -> 0x417d20：参数分发给各效果，未知槽位报错。
func (p *effPool) setLegacyEffect(rawSlot, value, _, _ uint32) error {
	if rawSlot > 3 && !p.hasSlot(uint8(rawSlot)) {
		return fmt.Errorf("effect parameter needs an existing effect")
	}
	slot := uint8(rawSlot)
	if rawSlot <= 3 {
		switch e := p.Legacy[slot].(type) {
		case *effSprites:
			if err := e.request(value); err != nil {
				return err
			}
		case *effCurtain:
			if value >= 1 && value <= 5 {
				e.Requested = int32(value)
			}
		case *effMagic:
			e.request(value)
		}
	}
	switch e := p.Legacy[slot].(type) {
	case *effVortex:
		if rawSlot <= 3 {
			e.request(value)
		}
	case *effWalk:
		if rawSlot <= 3 && value >= 1 && value <= 3 {
			e.Requested = int32(value)
		}
	case *effCircle:
		// 0x41b700 接受状态 1 与 2。
		if rawSlot <= 3 && (value == 1 || value == 2) {
			e.Requested = int32(value)
		}
	}
	return nil
}

// appendDraw 按四个原始槽位收集所有效果类型的绘制条目。
// 先粒子池、再旧式效果，与 scene_render 里 all_objects 的链式顺序一致。
func (p *effPool) appendDraw(sink *effDrawSink) {
	for slot := uint8(0); slot < 4; slot++ {
		if e := p.LegacyFlakes[slot]; e != nil {
			e.appendDraw(sink)
		}
		if e := p.Rain[slot]; e != nil {
			e.appendDraw(sink)
		}
		if e := p.Particles[slot]; e != nil {
			e.appendDraw(sink)
		}
		if e := p.Falling[slot]; e != nil {
			e.appendDraw(sink)
		}
		if e := p.Collision[slot]; e != nil {
			e.appendDraw(sink)
		}
		if e := p.Fragments[slot]; e != nil {
			e.appendDraw(sink)
		}
	}
	for slot := uint8(0); slot < 4; slot++ {
		if e := p.Legacy[slot]; e != nil {
			e.effAppendDraw(sink)
		}
	}
}
