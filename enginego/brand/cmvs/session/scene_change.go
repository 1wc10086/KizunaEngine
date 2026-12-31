// 图像替换/差分淡变：对应 Rust render/scene/change.rs（0x22c4 -> 0x14003c900
// 的软件路径）。替换时保留旧对象（previous）与两者都完全不透明的重叠区
// （common），过渡期间三者按各自淡变因子交叉混合。着色器优化与第二图像管理器
// 不建模；0x22c5..0x22c7 的取消/查询/等待由 dispatch_scene.go 驱动本状态。
package session

import "kizuna/enginego/brand/cmvs/format"

// cancelChange 对应 0x14003c830：取消替换并把淡变因子恢复为 256。
func (o *sceneObject) cancelChange() {
	if o == nil {
		return
	}
	o.Change = nil
	if o.Draw != nil {
		o.Draw.Words[21] = 256
	}
}

// advanceChange 对应 0x14003cdd0：先推进保留对象（含其轨道），elapsed 无符号
// 回绕累加；到时长后结束，否则把新对象的位置/层级/世界坐标同步给保留对象并
// 重算三个淡变因子。
func (o *sceneObject) advanceChange(delta uint32) {
	if o == nil || o.Change == nil {
		return
	}
	ch := o.Change
	if ch.Prev != nil {
		advanceObject(ch.Prev, delta)
	}
	if ch.Common != nil {
		advanceObject(ch.Common, delta)
	}
	ch.Elapsed += delta
	if o.Draw == nil {
		o.Change = nil
		return
	}
	d := o.Draw
	if ch.Elapsed >= ch.Duration {
		d.Words[21] = 256
		o.Change = nil
		return
	}
	for _, retained := range []*sceneObject{ch.Prev, ch.Common} {
		if retained != nil && retained.Draw != nil {
			copy(retained.Draw.Words[8:14], d.Words[8:14])
		}
	}
	factor := (ch.Elapsed << 8) / ch.Duration
	d.Words[21] = factor
	if ch.Prev != nil && ch.Prev.Draw != nil {
		ch.Prev.Draw.Words[21] = 256 - factor
	}
}

// sceneChgFit 对应 change.rs 的 fit：新旧图尺寸不同时重置裁剪并调整水平原点。
func sceneChgFit(d *drawState, old, new *format.Image) {
	if old == nil || new == nil || d == nil {
		return
	}
	if old.W == new.W && old.H == new.H {
		return
	}
	d.Words[2], d.Words[3], d.Words[4], d.Words[5] = 0, 0, uint32(new.W), uint32(new.H)
	if d.Words[6] == 0 {
		d.Words[6] = 0
	} else {
		d.Words[6] = uint32(new.W >> 1)
	}
}

// sceneChgCommonImagePixels 对应 common_image_pixels：取两图最小尺寸、水平居中、
// 顶部对齐；只有两图 alpha 都为 255 的像素保留新图的 RGB（其余清零）。
func sceneChgCommonImagePixels(old, new *format.Image) (uint32, uint32, []byte, bool) {
	if old == nil || new == nil {
		return 0, 0, nil, true
	}
	width := old.W
	if new.W < width {
		width = new.W
	}
	height := old.H
	if new.H < height {
		height = new.H
	}
	if width <= 0 || height <= 0 {
		return 0, 0, nil, true
	}
	pixels := make([]byte, width*height*4)
	oldX, newX := 0, 0
	if old.W != new.W {
		oldX = (old.W - width) >> 1
		newX = (new.W - width) >> 1
	}
	allOpaque := true
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			oi := (y*old.W + oldX + x) * 4
			ni := (y*new.W + newX + x) * 4
			if oi+4 > len(old.RGBA) || ni+4 > len(new.RGBA) {
				allOpaque = false
				continue
			}
			di := (y*width + x) * 4
			if old.RGBA[oi+3] == 255 && new.RGBA[ni+3] == 255 {
				pixels[di] = new.RGBA[ni]
				pixels[di+1] = new.RGBA[ni+1]
				pixels[di+2] = new.RGBA[ni+2]
				pixels[di+3] = new.RGBA[ni+3]
			} else {
				allOpaque = false
			}
		}
	}
	return uint32(width), uint32(height), pixels, allOpaque
}

// sceneChgCommonImage 对应 common_image（0x140032d70）：最小尺寸、水平居中、
// 顶部对齐的共同不透明区图像。
func sceneChgCommonImage(old, new *format.Image) *format.Image {
	w, h, pixels, _ := sceneChgCommonImagePixels(old, new)
	if w == 0 || h == 0 {
		return nil
	}
	return &format.Image{W: int(w), H: int(h), RGBA: pixels}
}

// preparedChange 对应 Rust PreparedChange：替换所需的新图、新 draw、公共区对象与时长。
// 所有可能失败的加载/校验都在 prepare 里完成，commit 只做状态切换。
type preparedChange struct {
	image    *format.Image
	draw     *drawState
	common   *sceneObject
	duration uint32
}

// sceneChgPrepare 对应 SceneObject::prepare_image_change：校验对象状态，
// 生成带旧 draw 参数的新 draw，并在需要时生成共同不透明区对象。
func sceneChgPrepare(old *sceneObject, image *format.Image, duration uint32) (*preparedChange, error) {
	if old == nil {
		return nil, sceneErrString("replacement needs an existing object")
	}
	if old.Secondary != nil {
		return nil, sceneErrString("replacement of an object with a second texture is not verified")
	}
	if old.Image == nil {
		return nil, sceneErrString("replacement needs an existing image")
	}
	if old.Draw == nil {
		return nil, sceneErrString("replacement needs an existing draw state")
	}
	if image == nil {
		return nil, sceneErrString("missing replacement image leaves an unmodeled partial object")
	}
	newDraw := func() *drawState {
		d := *old.Draw
		d.scaleTrack, d.rotTrack, d.opacityTrack = nil, nil, nil
		d.frameAnim, d.posTrack, d.worldTrack = nil, nil, nil
		d.Words[21] = 256
		return &d
	}
	if old.ImageFilter != nil {
		filtered := format.ObjectImage{Pixels: *image}
		if err := filtered.ApplyFilter(*old.ImageFilter); err != nil {
			return nil, err
		}
		image = &filtered.Pixels
	}
	draw := newDraw()
	sceneChgFit(draw, old.Image, image)
	var common *sceneObject
	if duration != 0 {
		if img := sceneChgCommonImage(old.Image, image); img != nil {
			cd := newDraw()
			sceneChgFit(cd, old.Image, img)
			common = &sceneObject{
				Children:    make(map[uint16]*sceneObject),
				Shown:       true,
				Image:       img,
				Draw:        cd,
				LogicalSize: old.LogicalSize,
			}
		}
	}
	return &preparedChange{image: image, draw: draw, common: common, duration: duration}, nil
}

// sceneChgCommit 对应 SceneObject::commit_image_change：旧对象整体保留为 previous，
// 活动轨道从旧 draw 移到新 draw；有时长时挂上 change 并把当前淡变因子置 0。
func sceneChgCommit(o *sceneObject, prepared *preparedChange) {
	if o == nil || prepared == nil {
		return
	}
	previous := *o
	previous.cancelChange()
	if previous.Draw != nil {
		pd := previous.Draw
		prepared.draw.scaleTrack = pd.scaleTrack
		prepared.draw.rotTrack = pd.rotTrack
		prepared.draw.opacityTrack = pd.opacityTrack
		prepared.draw.frameAnim = pd.frameAnim
		prepared.draw.posTrack = pd.posTrack
		prepared.draw.worldTrack = pd.worldTrack
		pd.scaleTrack, pd.rotTrack, pd.opacityTrack = nil, nil, nil
		pd.frameAnim, pd.posTrack, pd.worldTrack = nil, nil, nil
	}
	replacement := &sceneObject{
		Children:    make(map[uint16]*sceneObject),
		Shown:       true,
		Image:       prepared.image,
		ImageFilter: previous.ImageFilter,
		Draw:        prepared.draw,
		LogicalSize: previous.LogicalSize,
	}
	if prepared.common != nil {
		replacement.Draw.Words[21] = 0
		replacement.Change = &imageChange{
			Prev:     &previous,
			Common:   prepared.common,
			Duration: prepared.duration,
		}
	}
	*o = *replacement
}
