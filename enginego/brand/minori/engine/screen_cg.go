package engine

import (
	"fmt"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// OpenCgScreen 打开 CG 鉴赏，并把当前界面记到 Phase.Prev。
//
// 条目来源与 CgGroups() 相同：sys 里的缩略图配 bg 里的原图，这样鉴赏
// 和宿主图库看到的是同一份目录。
func (r *Runtime) OpenCgScreen() {
	if r.Phase.Kind == PhaseCgGallery {
		return
	}
	var entries []gallery.DynamicCg
	if r.Vfs != nil {
		entries = gallery.DiscoverDynamicCgs(r.Vfs.EntryNames("sys"), r.Vfs.EntryNames("bg"))
	}
	unlockAll := r.Global != nil && r.titleHasClear
	g := gallery.OpenDynamicCgGallery(entries, unlockAll, r.uiFamily() == ui.UiFamilyHd)
	if r.Vfs!=nil && r.Profile.EdenUI { g=gallery.OpenCgGallery(r.cgSeen(),nil) }
	if r.image("memories/cg/base.png") != nil && r.image("memories/cg/thumbBase.png") != nil {
		// 子目录界面族是 7x3 格，命中与缩略图坐标都封装在 gallery 里。
		g.UseSubdir()
	}
	r.screenStopAllAudio()
	prev := r.Phase
	r.Phase = Phase{Kind: PhaseCgGallery, CG: g, Prev: &prev}
	r.step = core.StepAwaitTitle
}

// ComposeCgScreen 把 CG 鉴赏画进 surface，并把文字交给 collector。
//
// 底图、格子、页码和按钮提示全部按原版 1024x640/1280x720 逻辑坐标绘制；
// 没有素材时保留深色底板，至少还能看到页码与可点区域。
func (r *Runtime) ComposeCgScreen() {
	g := r.Phase.CG
	if g == nil || !r.beginScreenFrame() {
		return
	}
	if g.Viewer != nil {
		r.composeCgViewer(g)
		r.finishScreenFrame()
		return
	}
	if g.Subdir { r.composeNativeCg(g); r.finishScreenFrame(); return }
	// 原版底图按 mode 取 cgmode{mode}.png（0 起），不是页码。
	base := fmt.Sprintf("cgmode%d.png", g.Mode)
	if g.Subdir {
		base = "memories/cg/base.png"
	}
	hasBase:=r.screenDrawBase(base)
	if !hasBase {
		r.screenAddText("CG GALLERY", 24, 44, 28, screenTextColor)
	}
	if hasBase { r.composeNativeCgSheet(g); r.finishScreenFrame();return }
	seen := r.cgSeen()
	for cell := 0; cell < g.PerPage(); cell++ {
		cellRect := cgCellRect(g, cell)
		if cellRect == (gallery.Rect{}) {
			continue
		}
		thumb, hasThumb := g.CellThumb(cell)
		unlocked := seen != nil && g.CellUnlocked(cell, seen)
		if unlocked && hasThumb && r.screenDrawThumb(thumb, cgThumbRect(g, cell)) {
			continue
		}
		if unlocked {
			r.screenShadeRect(cellRect, [4]uint8{0, 0, 0, 90})
			r.screenAddCenteredText("NO IMAGE", cellRect, 16, screenDimColor)
		} else {
			r.screenShadeRect(cellRect, [4]uint8{0, 0, 0, 140})
		}
	}
	r.composeCgControls(g)
	r.finishScreenFrame()
}

func (r *Runtime) composeNativeCgSheet(g *gallery.CgGallery) {
	a:=g.Alpha()
	for i:=0;i<g.PerPage();i++ {
		if _,ok:=g.CellEntry(i);!ok { break }
		rect:=cgCellRect(g,i)
		if !g.HD { r.drawSheetPart(fmt.Sprintf("cgmode%dbox.png",g.Mode),[4]float32(rect),a) }
		thumb:=cgThumbRect(g,i)
		if seen:=r.cgSeen();seen!=nil && g.CellUnlocked(i,seen) {
			if name,ok:=g.CellThumb(i);ok && r.screenDrawThumb(name,thumb) { continue }
			r.screenShadeRect(thumb,[4]uint8{0,255,0,100})
		} else {
			r.screenShadeRect(thumb,[4]uint8{32,32,32,255})
		}
	}
	name:=fmt.Sprintf("cgpage%d%02d.png",g.Mode,g.Page+1)
	x,y:=float32(491),float32(575)
	if g.HD { x,y=64,660 }
	r.drawNativeImage(name,x,y,a)
	menu:=fmt.Sprintf("cgmode%dmenu.png",g.Mode)
	if img:=r.image(menu);img!=nil { r.drawNativeImage(menu,r.screenW()-img.LogicalW,r.screenH()-img.LogicalH,a) }
}

func (r *Runtime) composeNativeCg(g *gallery.CgGallery) {
	a:=g.Alpha()
	full:=[4]float32{0,0,r.screenW(),r.screenH()}
	for _,name:=range []string{"memories/cg/BG.png","memories/cg/base.png"} { r.drawImage(name,full,a,gfx.BlendNormal) }
	r.drawImage("memories/cg/thumbBase.png",[4]float32{0,0,r.screenW(),360},a,gfx.BlendNormal)
	for i:=0;i<g.PerPage();i++ {
		if _,ok:=g.CellEntry(i); !ok { break }
		if seen:=r.cgSeen(); seen!=nil && g.CellUnlocked(i,seen) {
			if thumb,ok:=g.CellThumb(i);ok { r.drawImage(thumb,screenRectF(gallery.CgSubdirThumbRect(i)),a,gfx.BlendNormal) }
		}
	}
	x,y:=float32(r.cursorX),float32(r.cursorY)
	for p:=0;p<g.Pages;p++ {
		rect:=gallery.CgSubdirDotRect(p,g.Pages,r.screenW())
		name:="memories/cg/select.png"
		if p==g.Page || gallery.InRect(x,y,rect) { name="memories/cg/selectOver.png" }
		r.drawImage(name,screenRectF(rect),a,gfx.BlendNormal)
	}
	for _,rect:=range []gallery.Rect{gallery.CgSubdirBtnPrev,gallery.CgSubdirBtnExit,gallery.CgSubdirBtnNext} {
		if gallery.InRect(x,y,rect) { r.drawSheetPart("memories/cg/baseOver.png",[4]float32(rect),a) }
	}
}

// cgCellRect 是格子的命中/占位矩形；子目录版面用 gallery 的专用坐标。
func cgCellRect(g *gallery.CgGallery, cell int) gallery.Rect {
	if g.Subdir {
		return gallery.CgSubdirCellRect(cell)
	}
	x, y, ok := g.CellXY(cell)
	if !ok {
		return gallery.Rect{}
	}
	return gallery.Rect{x, y, x + gallery.CellW, y + gallery.CellH}
}

// cgThumbRect 是缩略图的绘制矩形，与原版左上对齐的 128x80 一致。
func cgThumbRect(g *gallery.CgGallery, cell int) gallery.Rect {
	if g.Subdir {
		return gallery.CgSubdirThumbRect(cell)
	}
	x, y, ok := g.CellXY(cell)
	if !ok {
		return gallery.Rect{}
	}
	return gallery.Rect{x, y, x + gallery.ThumbW, y + gallery.ThumbH}
}

// composeCgControls 画页码和底栏按钮提示。
func (r *Runtime) composeCgControls(g *gallery.CgGallery) {
	pages := max(g.Pages, 1)
	page := min(g.Page+1, pages)
	if g.Subdir {
		for p := 0; p < pages && p < 12; p++ {
			dot := gallery.CgSubdirDotRect(p, pages, r.screenW())
			color := [4]uint8{70, 70, 80, 200}
			if p == g.Page {
				color = [4]uint8{255, 210, 74, 230}
			}
			r.screenFillRect(insetRect(dot, 12), color)
		}
		r.screenAddText(fmt.Sprintf("%d / %d", page, pages), 24, r.screenH()-18, 20, screenDimColor)
		r.screenAddCenteredText("PREV", gallery.CgSubdirBtnPrev, 18, screenTextColor)
		r.screenAddCenteredText("EXIT", gallery.CgSubdirBtnExit, 18, screenTextColor)
		r.screenAddCenteredText("NEXT", gallery.CgSubdirBtnNext, 18, screenTextColor)
		return
	}
	r.screenAddText(fmt.Sprintf("%d / %d", page, pages), r.screenW()*0.5-20, r.screenH()-14, 20, screenDimColor)
	prev, next, ret := gallery.BtnBack, gallery.BtnNext, gallery.BtnReturn
	if g.HD {
		prev, next, ret = gallery.BtnBackHD, gallery.BtnNextHD, gallery.BtnReturnHD
	}
	r.screenAddCenteredText("PREV", prev, 18, screenTextColor)
	if pages >= 2 {
		r.screenAddCenteredText("NEXT", next, 18, screenTextColor)
	}
	r.screenAddCenteredText("EXIT", ret, 18, screenTextColor)
}

// composeCgViewer 画全屏看图；WinX/WinY 是滚动偏移，负向平移原图。
func (r *Runtime) composeCgViewer(g *gallery.CgGallery) {
	v := g.Viewer
	name, ok := v.Current()
	r.surface.Fill([4]uint8{0, 0, 0, 255})
	if !ok {
		g.Viewer = nil
		return
	}
	alpha := float32(1)
	if v.Closing {
		alpha = v.Alpha()
	}
	if img:=r.image(name);img!=nil {
		tw,th:=img.LogicalW,img.LogicalH
		x,y:=min(max(float32(v.WinX),0),max(tw-r.screenW(),0)),min(max(float32(v.WinY),0),max(th-r.screenH(),0))
		r.drawImageUV(name,[4]float32{0,0,r.screenW(),r.screenH()},[4]float32{x/tw,y/th,min(r.screenW(),tw)/tw,min(r.screenH(),th)/th},alpha,gfx.BlendNormal)
	}
}

// cgSeen 返回 CG 解锁集；测试里可能没有全局状态。
func (r *Runtime) cgSeen() *gallery.CgSeen {
	if r.Global == nil {
		return nil
	}
	return r.Global.Cg
}

// cgMissingImage 只在确实挂载了封包时报告缺图，避免空 VFS 把看图窗口
// 一路跳到底。
func (r *Runtime) cgMissingImage(name string) bool {
	if r.Vfs == nil {
		return false
	}
	return r.image(name) == nil
}

// CgScreenPointer 处理 CG 鉴赏的指针输入，返回 true 表示已消费。
//
// op 沿用 core.PlaybackInput 的指针语义：1 按下、2 松开、3 tap、4 右键、
// 5/7 取消。左键/轻触交给 gallery 的状态机；右键在列表里上一页、
// 在看图里关闭。
func (r *Runtime) CgScreenPointer(op uint32, x, y int32) bool {
	g := r.Phase.CG
	if g == nil {
		return false
	}
	px, py := float32(x), float32(y)
	switch op {
	case 1, 3:
		g.Click(r.screenW(), px, py, r.cgSeen(), r.cgMissingImage)
		return true
	case 2:
		// tap 在按下时已经提交，松开不能再算一次点击。
		return true
	case 4:
		if g.Viewer != nil {
			g.Viewer.Closing = true
		} else {
			g.Command(2)
		}
		return true
	case 5, 7:
		if g.Viewer != nil {
			g.Viewer.Closing = true
		} else {
			g.Close()
		}
		return true
	}
	return false
}

// CgScreenTick 推进淡入淡出；看图窗口关闭完再回到图库，图库淡出完回 Prev。
func (r *Runtime) CgScreenTick() {
	g := r.Phase.CG
	if g == nil {
		return
	}
	if g.Viewer != nil {
		if g.Viewer.Tick() {
			g.Viewer = nil
		}
		return
	}
	g.Tick()
	if g.Dead {
		r.screenRestorePrev()
	}
}
