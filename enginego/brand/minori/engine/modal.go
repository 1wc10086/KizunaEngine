package engine

import (
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/ui"
)

// Ask screens are full-size game artwork. The hover regions are derived from
// the original and highlighted sheets, so localized artwork remains clickable.
func (r *Runtime) openAsk(kind ui.SubdirAskKind) bool {
	prefix:="ask/"+kind.Name()
	base:=prefix+".png"
	if r.image(base)==nil { base=prefix+"Base.png" }
	over:=prefix+"Over.png"
	rects:=ui.AskButtons(r.image(over),r.image(base),r.image(prefix+"Blur.png"))
	if len(rects)<2 { return false }
	hits:=make([][4]float32,len(rects))
	for i,rect:=range rects { hits[i]=[4]float32(rect) }
	r.ask=&ui.SubdirAsk{Kind:kind,Buttons:*ui.NewSubdirButtons(hits),Base:base,Over:over}
	return true
}

func (r *Runtime) askChosen(index int) {
	kind:=r.ask.Kind
	r.ask=nil
	switch kind.Tag {
	case ui.SubdirAskRecall:
		if index==0 { r.OpenFlashbackScreen() }
	case ui.SubdirAskRoute:
		if index==0 { r.beginRoute(kind.Index) }
	case ui.SubdirAskContinue:
		if kind.Index<0 || kind.Index>=len(r.routes) { return }
		route:=r.routes[kind.Index]
		script:=route.Script
		if index!=0 && route.SkipScript!="" { script=route.SkipScript }
		r.startNewGameAt(script)
	}
}

func (r *Runtime) beginRoute(index int) {
	if index<0 || index>=len(r.routes) { return }
	route:=r.routes[index]
	if route.SkipScript!="" && r.openAsk(ui.SubdirAskKind{Tag:ui.SubdirAskContinue,Index:index}) { return }
	r.startNewGameAt(route.Script)
}

func (r *Runtime) openConfirm(action ui.SubdirConfirmAction) {
	r.closeGameMenu()
	r.sideMenu.HideNow()
	r.confirm=ui.NewSubdirConfirm(action)
}

func (r *Runtime) completeConfirm(yes bool) {
	action:=r.confirm.Action
	r.confirm=nil
	if yes {
		if action==ui.SubdirConfirmExit { r.requestHost("exit") } else { r.toTitle() }
	}
}

// modalPointer consumes a full tap or a matching press/release before the
// underlying title, route or game receives it.
func (r *Runtime) modalPointer(op uint32,x,y float32) bool {
	if ask:=r.ask;ask!=nil {
		switch op {
		case 0,6: ask.Buttons.PointerMoved(x,y)
		case 1,3:
			ask.Buttons.Pressed(x,y)
			if op==3 { if index,ok:=ask.Buttons.Released(x,y);ok { r.askChosen(index) } }
		case 2: if index,ok:=ask.Buttons.Released(x,y);ok { r.askChosen(index) }
		case 4,5,7: r.ask=nil
		}
		return true
	}
	if confirm:=r.confirm;confirm!=nil {
		// The geometry in SubdirConfirm is the 1280x720 reference canvas;
		// adapt it to the centered dialog on classic canvases.
		x+=(1280-r.screenW())/2
		y+=(720-r.screenH())/2
		switch op {
		case 0,6: confirm.PointerMoved(x,y)
		case 1,3:
			confirm.Pressed(x,y)
			if op==3 { if yes,ok:=confirm.Released(x,y);ok { r.completeConfirm(yes) } }
		case 2: if yes,ok:=confirm.Released(x,y);ok { r.completeConfirm(yes) }
		case 4,5,7: r.confirm=nil
		}
		return true
	}
	return false
}

func (r *Runtime) composeModal() {
	if ask:=r.ask;ask!=nil {
		r.collector.Reset()
		r.drawImage(ask.Base,[4]float32{0,0,r.screenW(),r.screenH()},1,gfx.BlendNormal)
		if index:=ask.Buttons.Hover;index!=nil {
			r.drawSheetPart(ask.Over,ask.Buttons.Rects[*index],1)
		}
	}
	if confirm:=r.confirm;confirm!=nil {
		menu:=&ui.SaveLoadMenu{Confirm:&ui.SaveConfirm{Kind:confirm.Kind}}
		r.saveLoadScreenDrawConfirm(menu,1)
	}
}
