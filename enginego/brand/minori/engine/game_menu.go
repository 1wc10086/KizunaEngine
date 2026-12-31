package engine

import (
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/brand/minori/vm"
)

// defaultGameMenu 是右键菜单的固定顺序。
//
// 这些动作都落在宿主已有的通用能力上：存读档走槽位面板、设置走原生设置页、
// 回看走宿主列表、隐藏消息窗是纯舞台状态。没有对应实现的项不要放进来，
// 避免点了没反应。
func defaultGameMenu() []GameMenuItem {
	return []GameMenuItem{
		{Key: "save", Label: "SAVE"},
		{Key: "load", Label: "LOAD"},
		{Key: "config", Label: "CONFIG"},
		{Key: "backlog", Label: "BACKLOG"},
		{Key: "hide", Label: "HIDE WINDOW"},
		{Key: "title", Label: "TITLE"},
		{Key: "close", Label: "RESUME"},
	}
}

// openGameMenu 打开右键菜单；选项等待或影片播放时不允许抢占输入。
func (r *Runtime) openGameMenu() {
	if r.movieActive {
		return
	}
	if r.image("rclick/base.png")!=nil && r.image("rclick/baseItems.png")!=nil &&
		r.image("rclick/baseOver.png")!=nil && r.image("rclick/baseBlur.png")!=nil {
		cursor := [2]float32{float32(r.cursorX),float32(r.cursorY)}
		r.nativeGameMenu=ui.NewSubdirRClickMenu(&cursor,r.screenW(),r.screenH())
		r.sideMenu.HideNow()
		r.gameMenuActive=true
		return
	}
	r.gameMenuItems = defaultGameMenu()
	r.gameMenuActive = true
	r.gameMenuHover = 0
}

// closeGameMenu 收起菜单。
func (r *Runtime) closeGameMenu() {
	r.nativeGameMenu = nil
	r.gameMenuActive = false
	r.gameMenuItems = nil
	r.gameMenuHover = 0
}

// moveGameMenu 在菜单项之间循环。
func (r *Runtime) moveGameMenu(direction int) {
	n := len(r.gameMenuItems)
	if n == 0 {
		return
	}
	r.gameMenuHover = (r.gameMenuHover + direction + n) % n
}

// gameMenuIndexAt 命中菜单项；-1 表示空白。
func (r *Runtime) gameMenuIndexAt(x, y float32) int {
	n := len(r.gameMenuItems)
	if n == 0 {
		return -1
	}
	for i := 0; i < n; i++ {
		rect := SelectChoiceRect(float32(r.Width), float32(r.Height), n, i)
		if InRect(x, y, rect) {
			return i
		}
	}
	return -1
}

// executeGameMenu 执行一项。
func (r *Runtime) executeGameMenu(index int) {
	if index < 0 || index >= len(r.gameMenuItems) {
		return
	}
	key := r.gameMenuItems[index].Key
	r.closeGameMenu()
	switch key {
	case "save":
		r.OpenSaveLoadScreen(0, true)
	case "load":
		r.OpenSaveLoadScreen(1, true)
	case "config":
		r.OpenConfigScreen()
	case "backlog":
		r.OpenBacklogScreen()
	case "hide":
		r.messageHidden = !r.messageHidden
	case "title":
		r.toTitle()
	case "close":
	}
}

// composeGameMenu 把菜单画在消息窗与选项之上。
func (r *Runtime) composeGameMenu() {
	if r.nativeGameMenu != nil { r.composeNativeGameMenu(); return }
	if !r.gameMenuActive || len(r.gameMenuItems) == 0 {
		return
	}
	metrics := r.textMetrics()
	for i, item := range r.gameMenuItems {
		rect := SelectChoiceRect(float32(r.Width), float32(r.Height), len(r.gameMenuItems), i)
		alpha := uint8(180)
		if i == r.gameMenuHover {
			alpha = 225
		}
		r.drawSolid([4]float32{rect[0],rect[1],rect[2]-rect[0],rect[3]-rect[1]}, [4]uint8{8, 12, 20, alpha})
		size := float32(22)
		width := float32(0)
		for _, ch := range item.Label {
			width += metrics.Advance(ch, size)
		}
		x := rect[0] + (rect[2]-rect[0]-width)*0.5
		baseline := rect[1] + (rect[3]-rect[1])*0.5 + size*0.35
		color := uint32(0xFFE8E8E8)
		if i == r.gameMenuHover {
			color = 0xFFFFD24A
		}
		r.collector.AddCore(coreTextRun(item.Label, x, baseline, size, color))
	}
}

// handleGameMenuAction 处理菜单输入；返回 true 表示已消费。
func (r *Runtime) handleGameMenuAction(a Action) bool {
	if !r.gameMenuActive {
		return false
	}
	if r.nativeGameMenu != nil {
		if a.Kind==ActionCancel || a.Kind==ActionRightClick { r.closeGameMenu() }
		return true
	}
	switch a.Kind {
	case ActionMouseMove:
		r.gameMenuHover = r.gameMenuIndexAt(a.X, a.Y)
		if r.gameMenuHover < 0 {
			r.gameMenuHover = 0
		}
	case ActionClick:
		r.executeGameMenu(r.gameMenuIndexAt(a.X, a.Y))
	case ActionUp, ActionLeft:
		r.moveGameMenu(-1)
	case ActionDown, ActionRight:
		r.moveGameMenu(1)
	case ActionAdvance:
		r.executeGameMenu(r.gameMenuHover)
	case ActionCancel, ActionRightClick:
		r.closeGameMenu()
	case ActionMouseWheel:
		if a.DY < 0 {
			r.moveGameMenu(1)
		} else if a.DY > 0 {
			r.moveGameMenu(-1)
		}
	default:
		return false
	}
	return true
}


// nativeMenuEnabled matches the Android-compatible rows of the reference menu.
func (r *Runtime) nativeMenuEnabled() [17]bool {
	saveOK := !r.vmFlag("prohibitSaveLoad")
	history := r.VM!=nil && len(r.VM.Backlog())>0
	return [17]bool{true,history,true,true,saveOK,saveOK,saveOK,true,false,false,false,false,false,false,false,true,true}
}

func (r *Runtime) drawLocalSheet(name string, origin,size [2]float32, rect [4]float32,a float32) {
	w,h:=rect[2]-rect[0],rect[3]-rect[1]
	r.drawImageUV(name,[4]float32{origin[0]+rect[0],origin[1]+rect[1],w,h},
		[4]float32{rect[0]/size[0],rect[1]/size[1],w/size[0],h/size[1]},a,gfx.BlendNormal)
}

func (r *Runtime) composeNativeGameMenu() {
	menu:=r.nativeGameMenu
	origin,size:=menu.Origin,ui.SubdirRcSize
	r.drawLocalSheet("rclick/base.png",origin,size,[4]float32{0,0,size[0],size[1]},1)
	enabled:=r.nativeMenuEnabled()
	for i:=range ui.SubdirRcItems {
		name:="rclick/baseItems.png"
		if !enabled[i] { name="rclick/baseBlur.png" } else if menu.Hover!=nil && *menu.Hover==i { name="rclick/baseOver.png" }
		r.drawLocalSheet(name,origin,size,ui.SubdirRClickRowLocal(i),1)
	}
	check:=func(x float32,row int) { r.drawImage("rclick/checkmark.png",[4]float32{origin[0]+x,origin[1]+ui.SubdirRcRowY[row],32,32},1,gfx.BlendNormal) }
	x:=ui.SubdirRcCheckOnX
	if r.messageHidden { x=ui.SubdirRcCheckOffX }
	check(x,0)
	if r.auto { check(ui.SubdirRcCheckX,int(ui.SubdirRcAuto)) }
	if r.skip { check(ui.SubdirRcCheckX,int(ui.SubdirRcSkip)) }
}

func (r *Runtime) sideMenuAllowed() bool {
	return r.nativeSideMenu && r.Phase.Kind==PhaseGame && !r.gameMenuActive && !r.backlogOpen && r.confirm==nil && r.ask==nil &&
		!r.movieActive && r.VM!=nil && !r.vmFlag("prohibitSideMenu") && r.gameMenuAllowed()
}

func (r *Runtime) composeSideMenu() {
	if r.nativeCornerMenu { r.composeCornerMenu(); return }
	if !r.sideMenu.Visible() { return }
	origin,size:=r.sideMenu.Origin(),ui.SubdirSideSize
	a:=r.sideMenu.Progress()
	name:="sidemenu/baseSkip.png"
	if r.Settings!=nil && r.Settings.PlayMode!=0 { name="sidemenu/baseAuto.png" }
	r.drawLocalSheet(name,origin,size,[4]float32{0,0,size[0],size[1]},a)
	if i:=r.sideMenu.Hover;i!=nil {
		rect:=ui.SubdirSideItems[*i]
		rect[0]-=ui.SubdirSidePos[0];rect[2]-=ui.SubdirSidePos[0]
		rect[1]-=ui.SubdirSidePos[1];rect[3]-=ui.SubdirSidePos[1]
		r.drawLocalSheet("sidemenu/over.png",origin,size,rect,a)
	}
}

// Native menus consume press and release before the script receives input.
func (r *Runtime) nativeMenuPointer(op uint32,x,y float32) bool {
	if menu:=r.nativeGameMenu; menu!=nil {
		enabled:=r.nativeMenuEnabled()
		switch op {
		case 0,6: menu.PointerMoved(x,y,&enabled)
		case 1,3:
			if !menu.Pressed(x,y,&enabled) { r.closeGameMenu(); return true }
			if op==3 { if item,ok:=menu.Released(x,y,&enabled);ok { r.nativeMenuCommand(item) } }
		case 2: if item,ok:=menu.Released(x,y,&enabled);ok { r.nativeMenuCommand(item) }
		case 4,5,7: r.closeGameMenu()
		}
		return true
	}
	allowed:=r.sideMenuAllowed()
	if !allowed {
		if r.nativeCornerMenu && r.Phase.Kind==PhaseGame && !r.backlogOpen && !r.movieActive {
			cmd,consumed:=r.cornerMenu.Pointer(op,x-(r.screenW()-1024),y-(r.screenH()-640),r.gameMenuAllowed(),r.vmFlag("prohibitSaveLoad"))
			if r.cornerMenu.StopAdvance { r.auto,r.skip=false,false;r.cornerMenu.StopAdvance=false }
			if cmd>=0 { r.cornerCommand(cmd) }
			return consumed
		}
		return false
	}
	switch op {
	case 0,6: r.sideMenu.PointerMoved(x,y,allowed)
	case 1,3:
		if !r.sideMenu.Pressed(x,y,allowed) { return false }
		if op==3 { if cmd,ok:=r.sideMenu.Released(x,y);ok { r.sideCommand(cmd) } }
		return true
	case 2:
		if cmd,ok:=r.sideMenu.Released(x,y);ok { r.sideCommand(cmd);return true }
		return r.sideMenu.Visible()
	}
	return false
}

func (r *Runtime) nativeMenuCommand(item ui.SubdirRcItem) {
	r.closeGameMenu()
	switch item {
	case ui.SubdirRcPanel: r.messageHidden=!r.messageHidden
	case ui.SubdirRcBacklog: r.OpenBacklogScreen()
	case ui.SubdirRcAuto: r.SetOption(2,!r.auto); if r.auto { r.SetOption(1,false) }
	case ui.SubdirRcSkip: r.SetOption(1,!r.skip); if r.skip { r.SetOption(2,false) }
	case ui.SubdirRcQuickSave: if err:=r.quickSaveMenu();err!=nil { r.lastErr=err.Error() }
	case ui.SubdirRcSave: r.OpenSaveLoadScreen(0,true)
	case ui.SubdirRcLoad: r.OpenSaveLoadScreen(1,true)
	case ui.SubdirRcConfig: r.OpenConfigScreen()
	case ui.SubdirRcTitle: r.openConfirm(ui.SubdirConfirmTitle)
	case ui.SubdirRcExit: r.openConfirm(ui.SubdirConfirmExit)
	}
}

func (r *Runtime) sideCommand(cmd ui.SubdirSideCmd) {
	if cmd.NeedsSave() && !r.nativeMenuEnabled()[int(ui.SubdirRcSave)] { return }
	items:=[7]ui.SubdirRcItem{ui.SubdirRcSkip,ui.SubdirRcQuickSave,ui.SubdirRcPanel,ui.SubdirRcSave,ui.SubdirRcLoad,ui.SubdirRcConfig,ui.SubdirRcTitle}
	item:=items[int(cmd)]
	if cmd==ui.SubdirSideAutoSkip && r.Settings!=nil && r.Settings.PlayMode!=0 { item=ui.SubdirRcAuto }
	r.nativeMenuCommand(item)
}


func (r *Runtime) vmFlag(name string) bool {
	if r.VM==nil { return false }
	value,ok:=r.VM.Locals()[name]
	if !ok { value=r.VM.Globals()[name] }
	return value!="" && value!="0"
}

func (r *Runtime) gameMenuAllowed() bool {
	if r.Scene==nil || r.movieActive || r.Scene.Shake!=nil || r.Scene.ActiveTr!=nil { return false }
	if r.VM==nil { return true }
	if r.VM.PragmaEnabled("disable_control") { return false }
	switch r.VM.State().Tag {
	case vm.RunStateRunning,vm.RunStateAwaitSelect:return true
	case vm.RunStateAwaitInput:return r.Scene.Message==nil || r.Scene.Message.Done()
	}
	return false
}

func (r *Runtime) composeCornerMenu() {
	dx,dy:=r.screenW()-1024,r.screenH()-640
	auto:=r.Settings!=nil && r.Settings.PlayMode!=0
	if rect,a,ok:=r.cornerMenu.Background(dx,dy);ok {
		name:="gameMenuBack.png"
		if auto { name="gameMenuBackAuto.png" }
		r.drawImage(name,rect,a,gfx.BlendNormal)
	}
	for i,name:=range ui.CornerImages {
		if i==0 && auto { name="gameMenuAuto.png" }
		if rect,a,ok:=r.cornerMenu.Button(i,dx,dy);ok { r.drawImage(name,rect,a,gfx.BlendNormal) }
	}
}

func (r *Runtime) cornerCommand(index int) {
	items:=[5]ui.SubdirRcItem{ui.SubdirRcSkip,ui.SubdirRcQuickSave,ui.SubdirRcConfig,ui.SubdirRcLoad,ui.SubdirRcSave}
	item:=items[index]
	if index==0 && r.Settings.PlayMode!=0 { item=ui.SubdirRcAuto }
	r.nativeMenuCommand(item)
}
