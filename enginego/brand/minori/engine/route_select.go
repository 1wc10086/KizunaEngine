package engine

import (
	"path/filepath"
	"kizuna/enginego/brand/minori/gfx"
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// routeLabel 是路线选择按钮的文字。
//
// 原版按钮图通常已经画了路线名；宿主选择肢只有文字，所以用脚本名去掉扩展名
// 作为稳定标签，比“路线 1/2”更能帮助玩家判断。
func routeLabel(route ui.Route, index int) string {
	script := route.Script
	if script == "" {
		script = route.SkipScript
	}
	if script == "" {
		return "Route " + strconv.Itoa(index+1)
	}
	base := filepath.Base(strings.ReplaceAll(script, "\\", "/"))
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" {
		return "Route " + strconv.Itoa(index+1)
	}
	return base
}

// chooseRoute 提交路线选择并开始对应脚本。
func (r *Runtime) chooseRoute(index int) {
	if !r.routeActive || index < 0 || index >= len(r.routes) {
		return
	}
	if !r.openAsk(ui.SubdirAskKind{Tag:ui.SubdirAskRoute,Index:index}) {
		r.beginRoute(index)
	}
}

// moveRouteSelection 在路线之间循环。
func (r *Runtime) moveRouteSelection(direction int) {
	if !r.routeActive || len(r.routes) == 0 {
		return
	}
	r.routeHover = (r.routeHover + direction + len(r.routes)) % len(r.routes)
}

// cancelRoute 收起路线选择，回到标题菜单。
func (r *Runtime) cancelRoute() {
	r.routeActive = false
	r.routeUI=nil
	r.ask=nil
	r.routes = nil
	r.routeHover = 0
	r.step = core.StepAwaitTitle
}


// composeRoute draws the original route sheet, with highlight cropped to the
// selected route. Route hits come from the same asset derivation.
func (r *Runtime) composeRoute() {
	w,h:=r.screenW(),r.screenH()
	progress:=float32(1)
	if r.routeUI!=nil { progress=r.routeUI.Progress() }
	left:=ui.SubdirRoutePanelX
	r.drawSheetPart("topmenu/SelectRoute.png",[4]float32{0,0,left,h},progress)
	dx:=(1-progress)*(w-left)
	r.drawImageUV("topmenu/SelectRoute.png",[4]float32{left+dx,0,w-left,h},[4]float32{left/w,0,(w-left)/w,1},1,gfx.BlendNormal)
	if progress<1 { return }
	if i:=r.routeHover; i>=0 && i<len(r.routes) {
		r.drawSheetPart("topmenu/SelectRouteOver.png",[4]float32(r.routes[i].Hit),1)
	}
}

func (r *Runtime) routePointer(op uint32,x,y float32) {
	if r.routeUI!=nil && !r.routeUI.Settled() && op!=4 && op!=5 { return }
	index := -1
	for i,route := range r.routes {
		if InRect(x,y,Rect(route.Hit)) { index=i; break }
	}
	r.routeHover=index
	switch op {
	case 1: r.routePressed=index
	case 2:
		if index>=0 && index==r.routePressed { r.chooseRoute(index) } else if x<ui.SubdirRoutePanelX { r.cancelRoute() }
		r.routePressed=-1
	case 3:
		if index>=0 { r.chooseRoute(index) } else if x<ui.SubdirRoutePanelX { r.cancelRoute() }
	case 4,5: r.cancelRoute()
	case 7: r.routePressed=-1
	}
}
