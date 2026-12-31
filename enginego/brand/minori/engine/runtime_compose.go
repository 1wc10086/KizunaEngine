package engine

import (
	"bytes"
	"fmt"
	"math"
	"unsafe"

	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/save"
	"kizuna/enginego/brand/minori/vm"
	"kizuna/enginego/core"
)

// Compose 把当前界面软件合成到宿主缓冲（RGBA8888）。
//
// 返回 false 表示像素与上一帧相同；此时 text runs 仍是最新的，宿主可以只重绘
// 文字（逐字显示、悬停高亮都只改文字）。
func (r *Runtime) Compose(dst unsafe.Pointer, n int) (bool, error) {
	if r.closed {
		return false, ErrClosed
	}
	size := r.Width * r.Height * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("minori: compose buffer has %d bytes, need %d", n, size)
	}
	r.compose()
	dstBytes := unsafe.Slice((*byte)(dst), size)
	if len(r.shown) == size && bytes.Equal(r.shown, r.surface.Pix) {
		return false, nil
	}
	copy(dstBytes, r.surface.Pix)
	if len(r.shown) != size {
		r.shown = make([]byte, size)
	}
	copy(r.shown, r.surface.Pix)
	return true, nil
}

// ComposeFrame 是 core.RasterFrameComposer：只取样，不推进 VM。
func (r *Runtime) ComposeFrame(dst unsafe.Pointer, n int) (bool, error) {
	return r.Compose(dst, n)
}

// TextRuns 是最近一次合成产生的文字覆盖层。
func (r *Runtime) TextRuns() []core.TextRun {
	out := make([]core.TextRun, len(r.textRuns))
	copy(out, r.textRuns)
	return out
}

// compose 重建整个画面并更新 text runs。
func (r *Runtime) compose() {
	if r.surface == nil || r.surface.W != r.Width || r.surface.H != r.Height {
		r.surface = gfx.NewSurface(r.Width, r.Height)
		r.shown = nil
	}
	// 屏幕表面必须从 opaque black 开始：宿主按不透明帧显示，透明像素在
	// 某些设备上会变成白底；原程序的清屏色也是黑色。
	r.surface.Fill([4]uint8{0, 0, 0, 255})
	r.collector.Reset()
	source := animatedStageSource{r:r}
	switch r.Phase.Kind {
	case PhaseTitle, PhaseMemories:
		r.composeTitle()
		if r.routeActive { r.composeRoute() }
	case PhaseGame:
		if r.Scene != nil {
			for _, run := range r.Scene.Draw(r.surface, source) {
				r.collector.Add(run, 0xFFFFFFFF)
			}
		}
		if r.movieActive {
			r.composeMovie()
		} else if r.backlogOpen {
			r.drawBacklogOverlay()
		} else {
			r.composeMessage()
			r.composeChoices()
			r.rasterizeText()
			r.composeSideMenu()
			r.composeGameMenu()
		}
	case PhaseCgGallery:
		r.ComposeCgScreen()
	case PhaseMusicMenu:
		r.ComposeMusicScreen()
	case PhaseFlashbackMenu:
		r.ComposeFlashbackScreen()
	case PhaseConfig:
		r.ComposeConfigScreen()
	case PhaseSaveLoad:
		r.ComposeSaveLoadScreen()
	}
	r.rasterizeText()
	r.composeModal()
	r.rasterizeText()
	r.textRuns = append(r.textRuns[:0], r.collector.Runs()...)
}

// composeMessage 画消息窗底板，并把姓名/正文排成宿主文字 run。
func (r *Runtime) composeMessage() {
	if r.Scene == nil || r.Scene.Message == nil || r.messageHidden {
		return
	}
	msg := r.Scene.Message
	awaiting := r.VM != nil && r.VM.State().Is(vm.RunStateAwaitInput)
	panelName := r.Scene.PanelOverride
	if panelName=="" { panelName="msgPanel.png" }
	panelH:=float32(0)
	if img:=r.image(panelName);img!=nil { panelH=img.LogicalH }
	draw:=func(mode int64,alpha float32) {
		layout:=LayoutMessage(
			derefString(msg.Speaker),msg.Body,msg.Revealed,msg.VisibleTotal,msg.IsRead,awaiting,
			mode,r.uiFamily(),r.Width,r.Height,panelH,alpha,r.frameNo,r.textMetrics(),
		)
		if mode==1 { layout.Panel=panelName }
		if layout.Panel!="" { r.drawImage(layout.Panel,layout.PanelRect,layout.Alpha,gfx.BlendNormal) }
		for _,run:=range layout.Runs {
			if r.Settings!=nil && r.Settings.Shadow!=0 {
				run.ShadowX,run.ShadowY=2,2
				run.ShadowColor=uint32(float32(run.Color>>24)*0.75)<<24
			}
			r.collector.AddCore(run)
		}
		if cursor:=layout.Cursor;cursor!=nil { r.drawImageUV(cursor.Image,cursor.Rect,cursor.UV,layout.Alpha,gfx.BlendNormal) }
	}
	alpha:=r.Scene.PanelAlpha()
	if tr:=r.Scene.PanelTr;tr!=nil {
		draw(tr.From,1-alpha)
		draw(tr.To,alpha)
	} else {
		draw(r.Scene.PanelMode,1)
	}
}

// composeMovie draws the movie's decoded frame and timed ASS subtitle layers.
func (r *Runtime) composeMovie() {
	r.collector.Reset()
	r.surface.Fill([4]uint8{0,0,0,255})
	if frame:=r.movieFrame;frame!=nil {
		x,y,w,h:=r.movie.X,r.movie.Y,r.movie.Width,r.movie.Height
		if w<=0 || h<=0 { x,y,w,h=0,0,r.Width,r.Height }
		r.surface.BlitScaled(frame,gfx.Rect{},gfx.Rect{X:x,Y:y,W:w,H:h},&gfx.ScaleOptions{Mode:gfx.ScaleBilinear})
	}
	if r.movieSubtitle!=nil {
		layout:=LayoutSubtitles(r.movieSubtitle,uint64(r.moviePosition),r.Width,r.Height,r.textMetrics())
		for _,panel:=range layout.Panels {
			r.drawSolid([4]float32{float32(panel.X),float32(panel.Y),float32(panel.W),float32(panel.H)},[4]uint8{0,0,0,uint8(panel.Color>>24)})
		}
		for _,run:=range layout.Runs { r.collector.AddCore(run) }
	}
}

// composeTitle 画标题/鉴赏底图和没有底图时的文字回退。
func (r *Runtime) composeTitle() {
	base, over := r.titleAssets.Base, r.titleAssets.Over
	alpha:=float32(1)
	if r.Phase.Kind==PhaseTitle { alpha=float32(r.titleFade)/255 }
	items := r.activeTitleItems()
	if r.Phase.Kind == PhaseMemories {
		base, over = r.memoriesAssets.Base, r.memoriesAssets.Over
	}
	if base != "" {
		full := [4]float32{0, 0, r.screenW(), r.screenH()}
		r.drawImage(base, full, alpha, gfx.BlendNormal)
		if r.Phase.Kind == PhaseMemories {
			r.drawImage(r.memoriesAssets.UILayer, full, 1, gfx.BlendNormal)
		}
		if i := r.Phase.TitleHover; i >= 0 && i < len(items) && items[i].Enabled {
			item := items[i]
			hit := [4]float32{float32(item.X), float32(item.Y), float32(item.X)+float32(item.Width), float32(item.Y)+float32(item.Height)}
			if over != "" {
				r.drawSheetPart(over, hit, alpha)
			} else {
				r.drawSolid([4]float32{hit[0], hit[1], hit[2]-hit[0], hit[3]-hit[1]}, [4]uint8{255, 255, 255, 89})
			}
		}
	} else {
		// 没有原生标题图时仍给玩家可点的文字；有底图时文字已画在图里，
		// 再叠一层会重影。
		for i, item := range items {
			if !item.Enabled {
				continue
			}
			color := uint32(0xFFFFFFFF)
			if i == r.Phase.TitleSelection {
				color = 0xFFFFD24A
			}
			r.collector.AddCore(core.TextRun{
				Text: item.Label, X: item.X + 12, Y: item.Y + int32(item.Height)/2 + 8,
				Size: 24, Color: scaleAlpha(color,alpha),
			})
		}
	}
}

// drawSheetPart maps a logical screen rectangle to the matching region of a full-screen UI sheet.
func (r *Runtime) drawSheetPart(name string, hit [4]float32, alpha float32) {
	w, h := hit[2]-hit[0], hit[3]-hit[1]
	r.drawImageUV(name, [4]float32{hit[0], hit[1], w, h},
		[4]float32{hit[0]/r.screenW(), hit[1]/r.screenH(), w/r.screenW(), h/r.screenH()}, alpha, gfx.BlendNormal)
}

func (r *Runtime) drawNativeImage(name string, x, y, alpha float32) {
	if img := r.image(name); img != nil {
		r.drawImage(name, [4]float32{x, y, img.LogicalW, img.LogicalH}, alpha, gfx.BlendNormal)
	}
}

func (r *Runtime) image(name string) *gfx.Image {
	if r.Vfs == nil || name == "" {
		return nil
	}
	return r.Vfs.Image(name)
}

// drawImage 把图片缩放到引擎矩形；alpha 是 0..1 的额外透明度。
func (r *Runtime) drawImage(name string, rect [4]float32, alpha float32, blend gfx.BlendMode) {
	r.drawImageUV(name, rect, [4]float32{0, 0, 1, 1}, alpha, blend)
}

// drawImageUV 画图片的子矩形；uv 是 0..1 的源坐标。
func (r *Runtime) drawImageUV(name string, rect, uv [4]float32, alpha float32, blend gfx.BlendMode) {
	img := r.image(name)
	if img == nil || alpha <= 0 || rect[2] <= 0 || rect[3] <= 0 {
		return
	}
	src := gfx.Rect{
		X: int(math.Round(float64(uv[0] * float32(img.W)))),
		Y: int(math.Round(float64(uv[1] * float32(img.H)))),
		W: int(math.Round(float64(uv[2] * float32(img.W)))),
		H: int(math.Round(float64(uv[3] * float32(img.H)))),
	}
	dst := gfx.Rect{
		X: int(math.Round(float64(rect[0]))), Y: int(math.Round(float64(rect[1]))),
		W: int(math.Round(float64(rect[2]))), H: int(math.Round(float64(rect[3]))),
	}
	opts := &gfx.ScaleOptions{
		BlitOptions: gfx.BlitOptions{Alpha: alphaByte(alpha), Blend: blend},
		Mode:        gfx.ScaleBilinear,
	}
	r.surface.BlitScaled(img, src, dst, opts)
}

// alphaByte 把 0..1 映射成 gfx 的 0/255=不透明约定。
func alphaByte(alpha float32) uint8 {
	if alpha >= 1 {
		return 0
	}
	if alpha <= 0 {
		return 1
	}
	v := uint8(math.Round(float64(alpha) * 254))
	if v == 0 {
		v = 1
	}
	return v
}

// thumbnail 把当前画面缩成槽位卡片图；调用前 compose 已经更新 surface。
func (r *Runtime) thumbnail() *gfx.Image {
	if r.surface == nil {
		return nil
	}
	src := &gfx.Image{
		RGBA: r.surface.Pix, W: r.surface.W, H: r.surface.H,
		LogicalW: float32(r.surface.W), LogicalH: float32(r.surface.H),
	}
	dst := gfx.NewSurface(save.ThumbW, save.ThumbH)
	dst.BlitScaled(src, gfx.Rect{}, gfx.Rect{W: save.ThumbW, H: save.ThumbH}, &gfx.ScaleOptions{Mode: gfx.ScaleBilinear})
	return &gfx.Image{
		RGBA: dst.Pix, W: dst.W, H: dst.H,
		LogicalW: float32(dst.W), LogicalH: float32(dst.H),
	}
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
