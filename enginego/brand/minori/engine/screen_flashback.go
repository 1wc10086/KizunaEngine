package engine

import (
	"fmt"
	"strings"
	"kizuna/enginego/brand/minori/gfx"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// OpenFlashbackScreen 打开场景回想，并把当前界面记到 Phase.Prev。
func (r *Runtime) OpenFlashbackScreen() {
	if r.Phase.Kind == PhaseFlashbackMenu {
		return
	}
	var entries []gallery.FlashbackEntry
	if r.Vfs != nil {
		entries = gallery.DiscoverFlashbacks(r.Vfs.ScriptNames(), r.Vfs.EntryNames("sys"))
	}
	m := gallery.OpenFlashbackMenu(entries, r.uiFamily() == ui.UiFamilyHd)
	if board := r.deriveRecallBoard(); board != nil {
		slots := make([]gallery.FlashbackSlot,0,len(board.Slots))
		for _,slot := range board.Slots { slots=append(slots,gallery.FlashbackSlot{Rect:gallery.Rect(slot.Rect),Script:slot.Script}) }
		m=gallery.OpenFlashbackBoard(slots,gallery.Rect(board.Exit),r.uiFamily()==ui.UiFamilyHd)
	}
	prev := r.Phase
	r.Phase = Phase{Kind: PhaseFlashbackMenu, Flashback: m, Prev: &prev}
	r.step = core.StepAwaitTitle
}

// deriveRecallBoard matches the executable script table to regions of the original
// recall sheet. The profile order is used only when every listed script exists.
func (r *Runtime) deriveRecallBoard() *ui.RecallBoard {
	if r.Vfs == nil { return nil }
	base,over:=r.image("memories/recall/recall.png"),r.image("memories/recall/recallOver.png")
	if base==nil || over==nil { return nil }
	scripts,exes:=r.Vfs.ScriptNames(),r.Vfs.GameExecutables()
	var list []string
	for _,exe:=range exes {
		list=ui.RecallTable(ui.ScriptTables(exe,scripts),scripts,gallery.IsFlashbackScript)
		if len(list)>0 { break }
	}
	fromExe:=len(list)>0
	if !fromExe && r.Profile.FallbackUI!=nil {
		for _,name:=range r.Profile.FallbackUI.RecallColumnOrder {
			found:=""
			for _,script:=range scripts { if strings.EqualFold(script,name) { found=script; break } }
			if found=="" { return nil }
			list=append(list,found)
		}
	}
	if len(list)==0 { return nil }
	regions,ok:=ui.RegionsWithCount(over,base,len(list)+1)
	if !ok { return nil }
	var order []int
	if fromExe { for _,exe:=range exes { if value,ok:=ui.FindRectTable(exe,regions,len(list)); ok { order=value; break } } }
	board,_:=ui.AssignRecall(regions,list,order)
	return board
}

// ComposeFlashbackScreen 画回想格子、缩略图和翻页/返回提示。
func (r *Runtime) ComposeFlashbackScreen() {
	m := r.Phase.Flashback
	if m == nil || !r.beginScreenFrame() {
		return
	}
	if len(m.Board)>0 {
		r.drawImage("memories/recall/recall.png",[4]float32{0,0,r.screenW(),r.screenH()},m.Alpha(),gfx.BlendNormal)
		if index,ok:=m.BoardAt(float32(r.cursorX),float32(r.cursorY)); ok {
			rect:=m.BoardExit
			if index<len(m.Board) { rect=m.Board[index].Rect }
			r.drawSheetPart("memories/recall/recallOver.png",[4]float32(rect),m.Alpha())
		}
		r.finishScreenFrame()
		return
	}
	r.screenDrawBase("")
	for _,name:=range []string{"flash0.png","memories/recall/recall.png","memories.png"} {
		if r.image(name)!=nil { r.screenDrawBase(name); break }
	}
	r.screenAddText("SCENE RECALL", 24, 44, 28, screenTextColor)
	cells := gallery.FlashbackCellRects(r.screenW(), r.screenH())
	for i := range cells {
		entry, ok := m.PageEntry(i)
		if !ok {
			continue
		}
		cell := cells[i]
		r.screenFillRect(cell, [4]uint8{32, 32, 40, 220})
		thumbRect := insetRect(cell, 8)
		if entry.Thumb == nil || !r.screenDrawThumb(*entry.Thumb, thumbRect) {
			r.screenAddCenteredText(entry.Label, cell, 18, screenDimColor)
		}
		r.screenAddText(entry.Label, cell[0]+8, cell[3]-10, 16, screenTextColor)
	}
	r.screenAddText(fmt.Sprintf("%d / %d", m.Page+1, max(m.Pages, 1)), r.screenW()-120, 44, 20, screenDimColor)
	controls := gallery.FlashbackControlRects(r.screenW(), r.screenH())
	r.screenAddCenteredText("PREV", controls[0], 18, screenTextColor)
	r.screenAddCenteredText("NEXT", controls[1], 18, screenTextColor)
	r.screenAddCenteredText("EXIT", controls[2], 18, screenTextColor)
	r.finishScreenFrame()
}

// FlashbackScreenPointer 处理回想菜单的指针输入，返回 true 表示已消费。
func (r *Runtime) FlashbackScreenPointer(op uint32, x, y int32) bool {
	m := r.Phase.Flashback
	if m == nil {
		return false
	}
	switch op {
	case 1, 3:
	case 2:
		return true
	case 4, 5, 7:
		m.Close()
		return true
	default:
		return false
	}
	// 作品自带版面（recall.png）优先；EXIT 块等于块数。
	if len(m.Board) > 0 {
		if index, ok := m.BoardAt(float32(x), float32(y)); ok {
			if index == len(m.Board) {
				m.Close()
			} else {
				r.startFlashback(m.Board[index].Script)
			}
		}
		return true
	}
	hit := gallery.FlashbackHitTest(r.screenW(), r.screenH(), float32(x), float32(y))
	switch hit.Kind {
	case gallery.FlashbackHitCell:
		if entry, ok := m.PageEntry(hit.Index); ok {
			r.startFlashback(entry.Script)
		}
	case gallery.FlashbackHitPrev:
		m.PrevPage()
	case gallery.FlashbackHitNext:
		m.NextPage()
	case gallery.FlashbackHitReturn:
		m.Close()
	}
	return true
}

// startFlashback 运行回想脚本并回到游戏阶段。
//
// 先重载 VM：脚本缺失时保持菜单原样，不会把玩家丢进空场景。成功后清空
// 舞台与音频，与原版从 Memories 进入回想的路径一致。
func (r *Runtime) startFlashback(script string) bool {
	if script == "" {
		return false
	}
	if err := r.restartVM(script); err != nil {
		r.lastErr = err.Error()
		return false
	}
	r.screenStopAllAudio()
	r.Scene = stage.NewScene()
	if r.Host != nil {
		r.Host.Scene = r.Scene
	}
	r.movieActive = false
	r.movie = MovieCue{}
	r.backlogOpen = false
	r.choices = nil
	r.returnToMemories=true
	r.Phase = Phase{Kind: PhaseGame}
	r.step = core.StepContinue
	return true
}

// FlashbackScreenTick 推进淡入淡出；关闭完成后回 Prev。
func (r *Runtime) FlashbackScreenTick() {
	m := r.Phase.Flashback
	if m == nil {
		return
	}
	m.Tick()
	if m.Dead {
		r.screenRestorePrev()
	}
}
