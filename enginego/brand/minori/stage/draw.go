package stage

import (
	"math"

	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/imagefx"
	"kizuna/enginego/brand/minori/text"
)

// ImageSource 是舞台绘制需要的资源查询接口：按图名取已解码的位图。
//
// 图名可能带 imagefx 派生后缀（见 imagefx.Decorate），宿主可以先用
// imagefx.Split 拆出原图与滤镜再处理，与 Rust 参考的 FxResourceStore 一致。
type ImageSource interface {
	Image(name string) (*gfx.Image, bool)
}

// ImageSourceFunc 让普通函数满足 ImageSource。
type ImageSourceFunc func(name string) (*gfx.Image, bool)

// Image 实现 ImageSource。
func (f ImageSourceFunc) Image(name string) (*gfx.Image, bool) { return f(name) }

// AnimatedImageSource is the runtime resource adapter. Geometry is calculated
// from the original image, then the SQZ frame or movie is sampled at that layer.
type AnimatedImageSource interface {
	ImageSource
	AnimationFrame(name string) string
	AnimationPosition(name string) (*SwayFrame,bool)
	FacePatches(name string) []FacePatch
	MovieFrame(file string) (string,*gfx.Image)
}

type FacePatch struct {
	Image string
	Rect [4]float32
}

// sprite 对应 Rust 的 SpriteDraw：目标矩形（逻辑坐标）、归一化 UV 与颜色。
type sprite struct {
	Image string
	Rect  [4]float32
	UV    [4]float32
	Color [4]float32
}

func fullUV() [4]float32 { return [4]float32{0, 0, 1, 1} }

func white() [4]float32 { return [4]float32{1, 1, 1, 1} }

func alphaColor(a float32) [4]float32 { return [4]float32{a, a, a, a} }

// drawCtx 是一次 Draw 的状态：目标画布、资源源、逻辑尺寸与震屏变换。
type drawCtx struct {
	scene *Scene
	dst   *gfx.Surface
	src   ImageSource
	lw    int
	lh    int

	zoom  bool
	inset float32
	sx    float32
	sy    float32
	shx   float32
	shy   float32

	// 遮罩转场推迟到帧图之后、粒子之前画，对应 GPU 里 mask 四边形的位置。
	maskImage string
	maskName  string
	maskProg  float32
	hasMask   bool
	drawFaces bool
	rotateForeground bool
}

// Draw 把舞台层按原 compose_scene_layer 的顺序画到 dst：
// 背景/旧舞台过渡、立绘与命名层、前景、交叉淡化、粒子、Cutin。
//
// 消息窗正文与姓名在运行时层独立排版和绘制。
// 返回值因此保留给舞台层自带的文字（目前原版舞台层没有），宿主可以统一
// 与自己的 text.Run 合并。
//
// 震屏的缩放/平移在这里对图层矩形和粒子坐标生效（对应 scale_frame_draw /
// translate_frame_draw）；旋转震屏与前景旋转由软件合成器完成。
func (s *Scene) Draw(dst *gfx.Surface, src ImageSource) []text.Run {
	if s == nil || dst == nil || !dst.Valid() || src == nil || dst.W <= 0 || dst.H <= 0 {
		return nil
	}
	d := &drawCtx{scene: s, dst: dst, src: src, lw: dst.W, lh: dst.H}
	if s.Shake != nil {
		dx, dy, zoomed, amt := s.ShakeVisual()
		if zoomed {
			inset := amt
			maxInset := float32(d.lh)*0.5 - 1
			if inset > maxInset {
				inset = maxInset
			}
			if inset < 0 {
				inset = 0
			}
			d.zoom = true
			d.inset = inset
			d.sx = maxF32(float32(d.lw)-2*inset, 1) / float32(d.lw)
			d.sy = maxF32(float32(d.lh)-2*inset, 1) / float32(d.lh)
		}
		d.shx = dx
		d.shy = dy
	}
	d.compose()
	if angle:=s.ShakeRotation();angle!=0 {
		// Shake rotates the entire rendered stage around the screen centre.
		img:=gfx.NewImageFromRGBA(dst.W,dst.H,append([]byte(nil),dst.Pix...))
		dst.Fill([4]uint8{0,0,0,255})
		center:=[2]float32{float32(dst.W)/2,float32(dst.H)/2}
		dst.BlitRotated(img,img.Rect(),dst.Rect(),center,center,angle,gfx.BlitOptions{})
	}
	return nil
}

// viewRect 先做缩放震屏的内缩缩放，再做平移震屏（Rust scale_frame_draw /
// translate_frame_draw 的顺序）。
func (d *drawCtx) viewRect(r [4]float32) [4]float32 {
	if d.zoom {
		r[0] = d.inset + r[0]*d.sx
		r[1] = d.inset + r[1]*d.sy
		r[2] *= d.sx
		r[3] *= d.sy
	}
	r[0] += d.shx
	r[1] += d.shy
	return r
}

// viewPoint 是粒子坐标的震屏变换：先缩放并四舍五入，再平移（0x6848）。
func (d *drawCtx) viewPoint(x, y int32) (int32, int32) {
	if d.zoom {
		x = int32(math.Round(float64(d.inset + float32(x)*d.sx)))
		y = int32(math.Round(float64(d.inset + float32(y)*d.sy)))
	}
	x += int32(math.Round(float64(d.shx)))
	y += int32(math.Round(float64(d.shy)))
	return x, y
}

// push 画一个 sprite（颜色 alpha 已包含图层透明度）。
func (d *drawCtx) push(sp sprite) {
	source,ok:=d.src.(AnimatedImageSource)
	if !ok {
		d.drawSprite(sp)
		return
	}
	name:=sp.Image
	sp.Image=source.AnimationFrame(name)
	d.drawSprite(sp)
	if !d.drawFaces { return }
	img,ok:=d.src.Image(name)
	if !ok || img==nil || img.LogicalW<=0 || img.LogicalH<=0 || sp.UV[2]<=0 || sp.UV[3]<=0 { return }
	sx:=sp.Rect[2]/(sp.UV[2]*img.LogicalW)
	sy:=sp.Rect[3]/(sp.UV[3]*img.LogicalH)
	for _,patch:=range source.FacePatches(name) {
		p:=patch.Rect
		d.drawSprite(sprite{Image:patch.Image,Rect:[4]float32{
			sp.Rect[0]+(p[0]-sp.UV[0]*img.LogicalW)*sx,
			sp.Rect[1]+(p[1]-sp.UV[1]*img.LogicalH)*sy,
			p[2]*sx,p[3]*sy},UV:fullUV(),Color:sp.Color})
	}
}

// drawSprite 把 sprite 的光标矩形/UV 映射到 gfx 的 Blit/BlitScaled。
//
// gfx 只有整块位图操作：1:1 时用 Blit，逻辑尺寸与像素尺寸不同（PNG 密度）
// 或 UV 子矩形与目标尺寸不同时用 BlitScaled；不在这里逐像素分配。
func (d *drawCtx) drawSprite(sp sprite) {
	d.blitSprite(sp, d.viewRect(sp.Rect))
}

// blitSprite 按已经算好的目标矩形绘制。
func (d *drawCtx) blitSprite(sp sprite, r [4]float32) {
	if sp.Image == "" {
		return
	}
	for _, v := range r {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return
		}
	}
	for _, v := range sp.UV {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return
		}
	}
	img, ok := d.src.Image(sp.Image)
	if !ok || img == nil || !img.Valid() {
		return
	}
	a := sp.Color[3]
	if math.IsNaN(float64(a)) || a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	dx := int(math.Round(float64(r[0])))
	dy := int(math.Round(float64(r[1])))
	dw := int(math.Round(float64(r[2])))
	dh := int(math.Round(float64(r[3])))
	if dw <= 0 || dh <= 0 {
		return
	}
	srcRect := gfx.Rect{
		X: int(math.Round(float64(sp.UV[0]) * float64(img.W))),
		Y: int(math.Round(float64(sp.UV[1]) * float64(img.H))),
		W: int(math.Round(float64(sp.UV[2]) * float64(img.W))),
		H: int(math.Round(float64(sp.UV[3]) * float64(img.H))),
	}
	srcRect = srcRect.Intersect(img.Rect())
	if srcRect.Empty() {
		return
	}
	opt := gfx.BlitOptions{Blend: gfx.BlendForName(imagefx.BaseName(sp.Image))}
	if a < 1 {
		// gfx 约定 Alpha 0/255 都表示不透明，半透明必须落在 1..254。
		v := int(math.Round(float64(a * 255)))
		if v < 1 {
			v = 1
		}
		if v > 254 {
			v = 254
		}
		opt.Alpha = uint8(v)
	}
	if d.rotateForeground && d.scene.Rotation!=nil {
		rot:=d.scene.Rotation
		srcPivot:=d.viewRect([4]float32{rot.Source[0],rot.Source[1],0,0})
		dstPivot:=d.viewRect([4]float32{rot.Target[0],rot.Target[1],0,0})
		d.dst.BlitRotated(img,srcRect,gfx.Rect{X:dx,Y:dy,W:dw,H:dh},[2]float32{srcPivot[0],srcPivot[1]},[2]float32{dstPivot[0],dstPivot[1]},rot.Angle,opt)
		return
	}
	if srcRect.W == dw && srcRect.H == dh {
		d.dst.Blit(img, srcRect, dx, dy, &opt)
		return
	}
	d.dst.BlitScaled(img, srcRect, gfx.Rect{X: dx, Y: dy, W: dw, H: dh},
		&gfx.ScaleOptions{BlitOptions: opt})
}

// drawNatural 按图片逻辑尺寸画在 (x, y)。
func (d *drawCtx) drawNatural(name string, x, y float32) {
	img, ok := d.src.Image(name)
	if !ok || img == nil || !img.Valid() {
		return
	}
	d.push(sprite{
		Image: name,
		Rect:  [4]float32{x, y, img.LogicalW, img.LogicalH},
		UV:    fullUV(),
		Color: white(),
	})
}

// drawNaturalAlpha 是带透明度的自然尺寸绘制（粒子）。
//
// 震屏只变换粒子的位置、不缩放粒子尺寸：原实现把粒子先画进整屏效果纹理，
// 再对整个纹理做震屏（scale_frame_draw 只改 effect.x/y）。
func (d *drawCtx) drawNaturalAlpha(name string, x, y int32, alpha int32) {
	if alpha <= 0 {
		return
	}
	img, ok := d.src.Image(name)
	if !ok || img == nil || !img.Valid() {
		return
	}
	a := float32(alpha) / 255
	if a > 1 {
		a = 1
	}
	px, py := d.viewPoint(x, y)
	d.blitSprite(sprite{
		Image: name,
		Rect:  [4]float32{float32(px), float32(py), img.LogicalW, img.LogicalH},
		UV:    fullUV(),
		Color: alphaColor(a),
	}, [4]float32{float32(px), float32(py), img.LogicalW, img.LogicalH})
}

// compose 对应 compose_scene_layer 的舞台部分。
func (d *drawCtx) compose() {
	scene := d.scene
	alpha := scene.TransitionAlpha()
	cur := scene.StageSnapshot()
	if scene.PrevStage != nil {
		prev := scene.PrevStage
		// 两个画面对同一背景且卷轴仍在时，旧画面也套同一卷轴。
		sameWalk := scene.Walk != nil && EqualBg(prev.Bg, cur.Bg)
		var walk *WalkScroll
		if sameWalk {
			walk = scene.Walk
		}
		d.pushStageLayers(prev, 1, false, walk)
		if tr := scene.ActiveTr; tr != nil {
			if tr.Spec.Kind == 1 && tr.Spec.Mask != "" && len(cur.Stands) == 0 &&
				len(cur.FgLayers) == 0 && cur.FgPrefix == "" && cur.Bg != nil {
				d.maskImage, d.maskName, d.maskProg, d.hasMask = cur.Bg.Name, tr.Spec.Mask, alpha, true
			} else {
				hasStands := len(cur.Stands) > 0 || len(prev.Stands) > 0 ||
					len(cur.FgLayers) > 0 || cur.FgPrefix != ""
				if hasStands {
					// 逐层淡入会让新背景透过立绘；先合成整段再整体淡入。
					d.stageFade(alpha, func() { d.pushStageLayers(&cur, 1, false, scene.Walk) })
				} else {
					d.pushStageLayers(&cur, alpha, false, scene.Walk)
				}
			}
		}
	} else if scene.PrevBg != nil {
		d.drawBg(scene.PrevBg, 1, nil)
		if scene.Bg != nil && scene.ActiveTr != nil {
			if tr := scene.ActiveTr; tr.Spec.Kind == 1 && tr.Spec.Mask != "" {
				d.maskImage, d.maskName, d.maskProg, d.hasMask = scene.Bg.Name, tr.Spec.Mask, alpha, true
			} else {
				d.drawBg(scene.Bg, alpha, nil)
			}
		}
	} else {
		d.pushStageLayers(&cur, 1, scene.ActiveTr == nil, scene.Walk)
	}
	if scene.crossFade != nil {
		for _, layer := range scene.crossFade.Layers() {
			if !layer.Present || layer.Alpha <= 0 {
				continue
			}
			d.drawBg(&BgSlot{Name: layer.Name}, layer.Alpha, nil)
		}
	}
	d.pushFrameLayers()
	if d.hasMask {
		d.maskTransition(d.maskImage, d.maskName, d.maskProg)
	}
	d.pushParticles()
	// `.cutin` 图层 z=80100，比选项和消息窗都高。
	if scene.Cutin.Shown != "" {
		d.drawNatural(scene.Cutin.Shown, 0, 0)
	}
}

// pushStageLayers 对应 push_stage_layers：背景、立绘、卷轴叠层、前景。
//
// 动画帧与表情补丁由 AnimatedImageSource 按舞台时钟提供。
func (d *drawCtx) pushStageLayers(stage *StageLayers, alpha float32, drawCgAnim bool, walk *WalkScroll) {
	d.drawFaces=drawCgAnim
	defer func(){d.drawFaces=false}()
	var syncFrame *int
	var standFrame *SwayFrame
	animated,_:=d.src.(AnimatedImageSource)
	if animated!=nil {
		for _,name:=range stage.FgLayers {
			if frame,ok:=animated.AnimationPosition(name);ok { i:=int(frame.Pos);syncFrame=&i;break }
		}
		if walk!=nil {
			for _,stand:=range stage.Stands {
				if walk.MatchesChar(stand.Resource) { if frame,ok:=animated.AnimationPosition(stand.Resource);ok { standFrame=frame;break } }
			}
		}
	}
	lw, lh := d.lw, d.lh
	rotating := d.scene.Rotation != nil
	if stage.Bg != nil {
		d.drawBg(stage.Bg, alpha, walk)
	} else if walk != nil && walk.BgFar != nil {
		d.drawBg(&BgSlot{Name: *walk.BgFar}, alpha, walk)
	}
	var bgX, bgY int64
	if stage.Bg != nil {
		bgX, bgY = stage.Bg.WinX, stage.Bg.WinY
	}
	for i := range stage.Stands {
		stand := stage.Stands[i]
		if !stand.Visible || stand.Alpha == 0 {
			continue
		}
		sa := alpha * (float32(stand.Alpha) / 255)
		if animated!=nil && stand.Movie!=nil {
			if key,frame:=animated.MovieFrame(*stand.Movie);frame!=nil && frame.Valid() {
				w,h:=float32(frame.W),float32(frame.H)
				var offsets [4]int32
				if img,ok:=d.src.Image(stand.Resource);ok && img!=nil { w,h,offsets=img.LogicalW,img.LogicalH,img.Offsets }
				x:=float32(stand.X)-(float32(offsets[0]+offsets[1])+w)*0.5+float32(offsets[0])
				y:=float32(lh)+float32(stand.YOff)-float32(offsets[3])-h
				if offsets[0]==0 && offsets[1]==0 && offsets[3]==0 && stand.X==0 && stand.YOff==0 && w>=float32(lw) {
					x,y,w,h=0,0,float32(lw),float32(lh)
				}
				d.drawSprite(sprite{Image:key,Rect:[4]float32{x,y,w,h},UV:fullUV(),Color:alphaColor(sa)})
				continue
			}
		}
		// 内嵌影片没有解码帧时，Rust 参考会继续按静态 resource 画。
		if stand.Resource == "" {
			continue
		}
		img, ok := d.src.Image(stand.Resource)
		if !ok || img == nil || !img.Valid() {
			continue
		}
		tw, th := img.LogicalW, img.LogicalH
		ol, or, ob := img.Offsets[0], img.Offsets[1], img.Offsets[3]
		if ol == 0 && or == 0 && ob == 0 && stand.X == 0 && stand.YOff == 0 && tw >= float32(lw) {
			sx := clampF32(float32(bgX), 0, maxF32(tw-float32(lw), 0))
			sy := clampF32(float32(bgY), 0, maxF32(th-float32(lh), 0))
			sp := sprite{
				Image: stand.Resource,
				Rect:  [4]float32{0, 0, float32(lw), float32(lh)},
				UV: [4]float32{
					sx / tw, sy / th,
					minF32(float32(lw), tw) / tw, minF32(float32(lh), th) / th,
				},
				Color: alphaColor(sa),
			}
			wrap := walk != nil
			if wrap && walk.BgNear != nil && !equalFoldASCII(imagefx.BaseName(stand.Resource), *walk.BgNear) {
				wrap = false
			}
			if wrap {
				d.pushWrapped(sp, walk.UVOffset(walk.Near))
			} else {
				d.push(sp)
			}
		} else {
			fullW := float32(ol) + tw + float32(or)
			drawX := float32(stand.X) - fullW*0.5 + float32(ol)
			var swayY float32
			if walk != nil && walk.MatchesChar(stand.Resource) {
				swayY = walk.CharSwayY(standFrame, int32(th-float32(lh)))
			}
			drawY := float32(lh) + float32(stand.YOff) - float32(ob) - th + swayY
			d.push(sprite{
				Image: stand.Resource,
				Rect:  [4]float32{drawX, drawY, tw, th},
				UV:    fullUV(),
				Color: alphaColor(sa),
			})
		}
	}
	if walk != nil && walk.Overlay != nil {
		if img, ok := d.src.Image(*walk.Overlay); ok && img != nil && img.Valid() {
			tw, th := img.LogicalW, img.LogicalH
			d.push(sprite{
				Image: *walk.Overlay,
				Rect:  [4]float32{0, 0, float32(lw), float32(lh)},
				UV: [4]float32{
					0, 0,
					minF32(float32(lw), tw) / tw, minF32(float32(lh), th) / th,
				},
				Color: alphaColor(alpha),
			})
		}
	}
	d.rotateForeground=rotating
	defer func(){d.rotateForeground=false}()
	for _, name := range stage.FgLayers {
		img, ok := d.src.Image(name)
		if !ok || img == nil || !img.Valid() {
			continue
		}
		tw, th := img.LogicalW, img.LogicalH
		if rotating {
			// 旋转围绕脚本轴心，取整张前景作为源纹理。
			d.push(sprite{
				Image: name,
				Rect:  [4]float32{0, 0, tw, th},
				UV:    fullUV(),
				Color: alphaColor(alpha),
			})
			continue
		}
		if tw >= float32(lw) && th >= float32(lh) {
			var sx, sy float32
			if walk != nil {
				sx = truncF32(walk.Sway() * (tw - float32(lw)))
				sy = walk.ForegroundY(th-float32(lh), syncFrame)
			} else {
				sx = clampF32(float32(stage.FgX), 0, tw-float32(lw))
				sy = clampF32(float32(stage.FgY), 0, th-float32(lh))
			}
			d.push(sprite{
				Image: name,
				Rect:  [4]float32{0, 0, float32(lw), float32(lh)},
				UV: [4]float32{
					sx / tw, sy / th,
					minF32(float32(lw), tw) / tw, minF32(float32(lh), th) / th,
				},
				Color: alphaColor(alpha),
			})
		} else {
			ol, or, ob := img.Offsets[0], img.Offsets[1], img.Offsets[3]
			drawX := (float32(lw) - tw) * 0.5
			if ol != 0 || or != 0 {
				drawX = float32(lw)*0.5 - (float32(ol)+tw+float32(or))*0.5 + float32(ol)
			}
			drawY := float32(lh) - th
			if ob != 0 {
				drawY = float32(lh) - float32(ob) - th
			}
			d.push(sprite{
				Image: name,
				Rect:  [4]float32{drawX, drawY, tw, th},
				UV:    fullUV(),
				Color: alphaColor(alpha),
			})
		}
	}
	if stage.FgPrefix != "" {
		if img, ok := d.src.Image(stage.FgPrefix); ok && img != nil && img.Valid() {
			tw, th := img.LogicalW, img.LogicalH
			sx := clampF32(float32(stage.FgX), 0, maxF32(tw-float32(lw), 0))
			sy := clampF32(float32(stage.FgY), 0, maxF32(th-float32(lh), 0))
			d.push(sprite{
				Image: stage.FgPrefix,
				Rect:  [4]float32{0, 0, float32(lw), float32(lh)},
				UV: [4]float32{
					sx / tw, sy / th,
					minF32(float32(lw), tw) / tw, minF32(float32(lh), th) / th,
				},
				Color: alphaColor(alpha),
			})
		}
	}
}

// drawBg 对应 bg_sprite_alpha：按窗口原点取样，可套水平循环卷轴。
func (d *drawCtx) drawBg(bg *BgSlot, alpha float32, walk *WalkScroll) {
	if bg == nil {
		return
	}
	lw, lh := d.lw, d.lh
	tw, th := float32(lw), float32(lh)
	if img, ok := d.src.Image(bg.Name); ok && img != nil && img.Valid() {
		if img.LogicalW > 0 && img.LogicalH > 0 {
			tw, th = img.LogicalW, img.LogicalH
		}
	}
	x := clampF32(float32(bg.WinX), 0, maxF32(tw-float32(lw), 0))
	y := clampF32(float32(bg.WinY), 0, maxF32(th-float32(lh), 0))
	sp := sprite{
		Image: bg.Name,
		Rect:  [4]float32{0, 0, float32(lw), float32(lh)},
		UV: [4]float32{
			x / tw, y / th,
			minF32(float32(lw), tw) / tw, minF32(float32(lh), th) / th,
		},
		Color: alphaColor(alpha),
	}
	if walk != nil {
		d.pushWrapped(sp, walk.UVOffset(walk.Far))
		return
	}
	d.push(sp)
}

// pushWrapped 是水平循环取样：在纹理右边缘拆成两个四边形
// （Rust push_wrapped）。
func (d *drawCtx) pushWrapped(sp sprite, offset int64) {
	span := sp.UV[2]
	width := sp.Rect[2]
	if span <= 0 || width <= 0 {
		d.push(sp)
		return
	}
	frac := float64(offset) * float64(span) / float64(width)
	off := float32(math.Mod(math.Mod(frac, 1)+1, 1))
	u := fract32(sp.UV[0] + off)
	sp.UV[0] = u
	if u+span > 1 {
		left := sp
		left.UV[2] = 1 - u
		left.Rect[2] = width * left.UV[2] / span
		sp.Rect[0] += left.Rect[2]
		sp.Rect[2] -= left.Rect[2]
		sp.UV[0] = 0
		sp.UV[2] -= left.UV[2]
		d.push(left)
	}
	d.push(sp)
}

// pushFrameLayers 画 `.effect Cutin` 滑入图、`.frame` 帧图与取景框 HUD。
func (d *drawCtx) pushFrameLayers() {
	scene := d.scene
	if cutin := scene.EffectCutin; cutin != nil {
		d.push(sprite{
			Image: cutin.Image,
			Rect:  [4]float32{float32(cutin.X), float32(cutin.Y), float32(cutin.W), float32(cutin.H)},
			UV:    fullUV(),
			Color: white(),
		})
	}
	if scene.Frame == "" {
		return
	}
	d.drawNatural(scene.Frame, 0, 0)
	if scene.Frame != FinderFrame {
		return
	}
	cellW, cellH := FinderDigitCell[0], FinderDigitCell[1]
	rows := float32(11)
	if img, ok := d.src.Image(FinderDigits); ok && img != nil && img.LogicalH > 0 {
		rows = maxF32(img.LogicalH/cellH, 1)
	}
	for i, digit := range scene.Finder.Digits() {
		pos := FinderDigitPos[i]
		v0 := float32(digit) / rows
		d.push(sprite{
			Image: FinderDigits,
			Rect:  [4]float32{pos[0], pos[1], cellW, cellH},
			UV:    [4]float32{0, v0, 1, 1 / rows},
			Color: white(),
		})
	}
	d.push(sprite{
		Image: scene.Finder.Battery(),
		Rect:  FinderBatteryRect,
		UV:    fullUV(),
		Color: white(),
	})
}

// pushParticles 画萤火虫、雪与 Snow2。
func (d *drawCtx) pushParticles() {
	scene := d.scene
	if f := scene.Firefly; f != nil {
		for _, p := range f.Particles {
			a := uint32(p.Alpha) * uint32(f.Alpha) / 255
			if a == 0 {
				continue
			}
			if a > 255 {
				a = 255
			}
			d.drawNaturalAlpha(f.ImageName(p.Texture), p.X, p.Y, int32(a))
		}
	}
	for _, snow := range []*SnowEffect{scene.Snow, scene.EffectSnow} {
		if snow == nil {
			continue
		}
		for _, p := range snow.Particles {
			if snow.Alpha == 0 {
				continue
			}
			d.drawNaturalAlpha(SnowImages[p.Texture%3],
				int32(math.Round(float64(p.X))), int32(math.Round(float64(p.Y))), int32(snow.Alpha))
		}
	}
	if s2 := scene.Snow2; s2 != nil {
		d.pushSnow2(s2)
	}
}

// pushSnow2 对应 push_snow2：拖尾模式画旧印记，否则画活动粒子。
func (d *drawCtx) pushSnow2(s2 *Snow2Effect) {
	var sizes [3][2]int32
	for tier := 0; tier < 3; tier++ {
		if img, ok := d.src.Image(s2.Image(uint8(tier))); ok && img != nil && img.Valid() {
			sizes[tier] = [2]int32{
				int32(math.Round(float64(img.LogicalW))),
				int32(math.Round(float64(img.LogicalH))),
			}
		}
	}
	push := func(tier uint8, x, y int32, alpha int32) {
		if alpha <= 0 {
			return
		}
		if tier > 2 {
			tier = 2
		}
		tw, th := sizes[tier][0], sizes[tier][1]
		if s2.Mirrored {
			x = int32(d.lw) - tw - x
			y = int32(d.lh) - th - y
		}
		if alpha > 255 {
			alpha = 255
		}
		d.drawNaturalAlpha(s2.Image(tier), x, y, alpha)
	}
	if s2.Trails {
		for _, st := range s2.Stamps {
			push(st.Tier, st.X, st.Y, st.Alpha)
		}
		return
	}
	global := s2.Alpha
	if global < 0 {
		global = 0
	}
	if global > 256 {
		global = 256
	}
	for _, p := range s2.Particles {
		if !p.Alive {
			continue
		}
		push(p.Tier, p.X, p.Y, p.Alpha*global/256)
	}
}

// stageFade 把新舞台先画到复用缓冲，再整体淡入（对应 StageFade）。
func (d *drawCtx) stageFade(alpha float32, push func()) {
	if alpha >= 1 {
		push()
		return
	}
	scratch := d.scene.ensureScratch(&d.scene.fadeScratch, d.lw, d.lh)
	if scratch == nil {
		push()
		return
	}
	scratch.Clear()
	saved := d.dst
	d.dst = scratch
	push()
	d.dst = saved
	a := alphaTo255(alpha)
	if a == 0 {
		return
	}
	saved.Composite(scratch, a)
}

// maskTransition 复刻 MASK 转场：当前背景按遮罩红通道阈值显示。
//
// GPU 的 MASK_WGSL 用 `m <= progress` 硬阈值；gfx.BlitMask 没有 progress 参数，
// 所以这里先把背景缩放到复用缓冲，再按阈值清 alpha，最后整体合成。
// 这样每帧只有一次整屏循环，没有逐像素分配。
func (d *drawCtx) maskTransition(imageName, maskName string, progress float32) {
	mask, ok := d.src.Image(maskName)
	if !ok || mask == nil || !mask.Valid() || mask.W == 0 || mask.H == 0 {
		return
	}
	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}
	threshold := progress * 255
	// 一比一且没有震屏变换时直接走 gfx.BlitMask：先把遮罩红通道变成
	// 0/255 的硬阈值（GPU MASK_WGSL 的 `m <= progress`）。
	if img, ok := d.src.Image(imageName); ok && img != nil && img.Valid() &&
		img.W == d.lw && img.H == d.lh && !d.zoom && d.shx == 0 && d.shy == 0 {
		if scratch := d.scene.ensureMaskImage(d.lw, d.lh); scratch != nil {
			for y := 0; y < d.lh; y++ {
				my := y * mask.H / d.lh
				for x := 0; x < d.lw; x++ {
					mx := x * mask.W / d.lw
					o := (y*d.lw + x) * 4
					v := uint8(0)
					if float32(mask.RGBA[(my*mask.W+mx)*4]) <= threshold {
						v = 255
					}
					scratch.RGBA[o], scratch.RGBA[o+1], scratch.RGBA[o+2], scratch.RGBA[o+3] = v, v, v, 255
				}
			}
			d.dst.BlitMask(img, scratch, img.Rect(), 0, 0, nil)
			return
		}
	}
	// 缩放或震屏：先画到复用缓冲，再按屏幕坐标裁剪 alpha，最后整体合成。
	scratch := d.scene.ensureScratch(&d.scene.maskScratch, d.lw, d.lh)
	if scratch == nil {
		return
	}
	scratch.Clear()
	saved := d.dst
	d.dst = scratch
	d.push(sprite{
		Image: imageName,
		Rect:  [4]float32{0, 0, float32(d.lw), float32(d.lh)},
		UV:    fullUV(),
		Color: white(),
	})
	d.dst = saved
	for y := 0; y < scratch.H; y++ {
		my := y * mask.H / scratch.H
		for x := 0; x < scratch.W; x++ {
			o := (y*scratch.W + x) * 4
			if scratch.Pix[o+3] == 0 {
				continue
			}
			mx := x * mask.W / scratch.W
			if float32(mask.RGBA[(my*mask.W+mx)*4]) > threshold {
				scratch.Pix[o+3] = 0
			}
		}
	}
	saved.Composite(scratch, 255)
}

// ensureMaskImage 按需复用一张阈值遮罩位图。
func (s *Scene) ensureMaskImage(w, h int) *gfx.Image {
	if w <= 0 || h <= 0 {
		return nil
	}
	if s.maskImage == nil || s.maskImage.W != w || s.maskImage.H != h {
		s.maskImage = gfx.NewImage(w, h)
	}
	return s.maskImage
}

// ensureScratch 按需复用一块整屏缓冲。
func (s *Scene) ensureScratch(slot **gfx.Surface, w, h int) *gfx.Surface {
	if w <= 0 || h <= 0 {
		return nil
	}
	if *slot == nil || (*slot).W != w || (*slot).H != h {
		*slot = gfx.NewSurface(w, h)
	}
	return *slot
}

// alphaTo255 把 0..1 的透明度转成 gfx 的 0..255。
func alphaTo255(a float32) uint8 {
	if a <= 0 {
		return 0
	}
	if a >= 1 {
		return 255
	}
	v := int(math.Round(float64(a * 255)))
	if v < 1 {
		v = 1
	}
	return uint8(v)
}

func minF32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}
