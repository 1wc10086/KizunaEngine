package engine

import (
	"kizuna/enginego/brand/minori/backlog"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/gfx"
	"strconv"
	"kizuna/enginego/brand/minori/text"
	"kizuna/enginego/brand/minori/ui"
)

// OpenBacklogScreen 打开 Go 绘制的回看列表。
//
// 宿主也有自己的 BacklogLayer；这里保留引擎内实现，是因为 Minori 的
// 回看条、滚动条位置和语音重播都属于原版行为。只有存在历史时才打开。
func (r *Runtime) OpenBacklogScreen() {
	if r.VM == nil || r.Phase.Kind != PhaseGame {
		return
	}
	view, ok := backlog.New(r.VM.Backlog())
	if !ok {
		return
	}
	r.backlogView = view
	r.backlogLayout = r.deriveBacklogLayout()
	r.backlogRows = nil
	r.backlogOpen = true
	r.backlogDrag = false
	if r.Host != nil && r.Host.Audio != nil {
		r.Host.Audio.StopVoice()
	}
}

// CloseBacklogScreen 收起回看并停止试听语音。
func (r *Runtime) CloseBacklogScreen() {
	r.backlogOpen = false
	r.backlogView = nil
	r.backlogLayout = nil
	r.backlogRows = nil
	r.backlogDrag = false
	if r.Host != nil && r.Host.Audio != nil {
		r.Host.Audio.StopVoice()
	}
}

type backlogRow struct {
	rect [4]float32
	index int
}

// The text panel and navigation controls are derived from this game's art so
// translated or revised layouts keep the same hit regions as the drawn items.
func (r *Runtime) deriveBacklogLayout() *ui.SubdirBacklogLayout {
	base:=r.image("backlog/base.png")
	if base==nil { return nil }
	panel,ok:=ui.CenterPanel(base,16)
	if !ok { return nil }
	layout:=&ui.SubdirBacklogLayout{Text:[4]float32(panel)}
	for _,button:=range ui.SubdirBacklogAll {
		if template:=r.image("backlog/"+button.Name()+"1.png");template!=nil {
			if rect,ok:=ui.LocateTemplate(template,base,&panel);ok {
				layout.Buttons=append(layout.Buttons,ui.SubdirBacklogEntry{Button:button,Rect:[4]float32(rect)})
			}
		}
	}
	return layout
}

// drawBacklogOverlay 把回看叠在当前游戏画面上。
//
// 原版是从最新一条往上排，最新一条在最下面；放不下的整条不画，避免半行
// 压在底边上。滚动条只在没有原生底图时自绘。
func (r *Runtime) drawBacklogOverlay() {
	if r.backlogView == nil || !r.ensureScreenSurface() {
		return
	}
	if r.backlogLayout==nil && r.image("backlogGauge.png")!=nil {
		r.drawBacklogScene()
		return
	}
	hasBase := r.screenDrawBase("backlog/base.png")
	if !hasBase {
		hasBase = r.screenDrawBase("sys_backlog_base.png")
	}
	area := [4]float32{80, 60, r.screenW() - 80, r.screenH() - 120}
	r.backlogRows=r.backlogRows[:0]
	if layout:=r.backlogLayout;layout!=nil {
		area=layout.Text
		for _,button:=range layout.Buttons {
			suffix:="0.png"
			if InRect(float32(r.cursorX),float32(r.cursorY),Rect(button.Rect)) { suffix="1.png" }
			if suffix=="1.png" { r.drawNativeImage("backlog/"+button.Button.Name()+suffix,button.Rect[0],button.Rect[1],1) }
		}
	}
	if !hasBase {
		panel := [4]float32{40, 40, r.screenW() - 80, r.screenH() - 80}
		r.drawSolid(panel, [4]uint8{8, 10, 16, 220})
	}
	size := float32(22)
	lineH := size * 1.35
	if r.screenH() >= 720 {
		size, lineH = 24, 24*1.35
	}
	metrics := r.textMetrics()
	bottom := area[3]
	for index := r.backlogView.Index(); index >= 0; index-- {
		entry, ok := r.backlogView.Entry(index)
		if !ok {
			break
		}
		speaker := text.PlainText(entry.Speaker)
		body := text.PlainText(entry.Body)
		speakerLines := backlogWrap(speaker, area[2]-area[0], size, metrics)
		bodyLines := backlogWrap(body, area[2]-area[0], size, metrics)
		height := float32(len(speakerLines)+len(bodyLines))*lineH + 8
		top := bottom - height
		if top < area[1] && index != r.backlogView.Index() {
			break
		}
		r.backlogRows=append(r.backlogRows,backlogRow{rect:[4]float32{area[0],top,area[2],bottom},index:index})
		y := top + size
		for _, line := range speakerLines {
			r.screenAddText(line, area[0], y, size, 0xFFFFD48A)
			y += lineH
		}
		for _, line := range bodyLines {
			r.screenAddText(line, area[0], y, size, 0xFFF0F0F0)
			y += lineH
		}
		bottom = top - size*0.75
	}
	if !hasBase {
		track := [4]float32{r.screenW() - 24, backlog.GaugeTrackTopFor(r.screenH()), 10, backlog.GaugeTrackH}
		r.drawSolid(track, [4]uint8{90, 90, 96, 160})
		ball := [4]float32{r.screenW() - 26, r.backlogView.BallYFor(r.screenH()), backlog.GaugeBallSize, backlog.GaugeBallSize}
		r.drawSolid(ball, [4]uint8{230, 230, 235, 220})
	}
}

// Classic games rebuild the background and message from the saved history
// record. A separate scene keeps rollback rendering from mutating the live VM.
func (r *Runtime) drawBacklogScene() {
	entry:=r.backlogView.Current()
	scene:=stage.NewScene()
	x,_:=strconv.ParseInt(entry.View.BgX,10,64)
	y,_:=strconv.ParseInt(entry.View.BgY,10,64)
	if entry.View.Bg!="" { scene.Stage(entry.View.Bg,x,y);scene.FinishTransition() }
	scene.PanelMode,_=strconv.ParseInt(entry.View.PanelMode,10,64)
	var speaker,voice *string
	if entry.Speaker!="" { speaker=&entry.Speaker }
	if entry.Voice!="" { voice=&entry.Voice }
	scene.Message=stage.NewMessage(entry.No,speaker,entry.Body,voice,true,0)
	scene.Message.RevealAll()
	r.surface.Fill([4]uint8{0,0,0,255})
	scene.Draw(r.surface,animatedStageSource{r:r})
	current,hidden:=r.Scene,r.messageHidden
	r.Scene,r.messageHidden=scene,false
	r.composeMessage()
	r.Scene,r.messageHidden=current,hidden
	gauge:=backlog.GaugeRectFor(r.screenW(),r.screenH())
	r.drawImage("backlogGauge.png",[4]float32{gauge[0],gauge[1],gauge[2]-gauge[0],gauge[3]-gauge[1]},1,gfx.BlendNormal)
	r.drawImage("ball.png",[4]float32{r.screenW()-16,r.backlogView.BallYFor(r.screenH()),14,14},1,gfx.BlendNormal)
}

// backlogWrap 按可用宽度断行；保留显式换行，超长单词退化为逐字。
func backlogWrap(value string, width, size float32, metrics text.Metrics) []string {
	if value == "" {
		return nil
	}
	var out []string
	for _, paragraph := range splitLines(value) {
		breaker := text.NewLineBreaker(0, width, size, true, true)
		for _, ch := range paragraph {
			breaker.PushChar(ch, metrics.Advance(ch, size))
		}
		for _, line := range breaker.Finish() {
			out = append(out, line.Text)
		}
	}
	return out
}

func splitLines(value string) []string {
	var out []string
	start := 0
	for i, ch := range value {
		if ch == '\n' {
			out = append(out, value[start:i])
			start = i + 1
		}
	}
	out = append(out, value[start:])
	return out
}

// BacklogScreenPointer 处理回看页的指针。
func (r *Runtime) BacklogScreenPointer(op uint32, x, y int32) bool {
	if r.backlogView == nil {
		return false
	}
	if layout:=r.backlogLayout;layout!=nil {
		switch op {
		case 1,3:
			if i:=layout.ButtonAt(float32(x),float32(y));i!=nil {
				page:=max(len(r.backlogRows),1)
				switch layout.Buttons[*i].Button {
				case ui.SubdirBacklogBack: r.CloseBacklogScreen()
				case ui.SubdirBacklogUpLine: r.backlogView.Older(1)
				case ui.SubdirBacklogUpPage: r.backlogView.Older(page)
				case ui.SubdirBacklogDownLine: r.backlogView.Newer(1)
				case ui.SubdirBacklogDownPage: if !r.backlogView.Newer(page) { r.backlogView.Newest() }
				}
			} else {
				for _,row:=range r.backlogRows {
					if InRect(float32(x),float32(y),Rect(row.rect)) {
						if entry,ok:=r.backlogView.Entry(row.index);ok { r.playBacklogEntryVoice(entry.Voice) };break
					}
				}
			}
		case 4,5,7: r.CloseBacklogScreen()
		}
		return true
	}
	gauge := backlog.GaugeRectFor(r.screenW(), r.screenH())
	inGauge := float32(x) >= gauge[0] && float32(x) < gauge[2] && float32(y) >= gauge[1] && float32(y) < gauge[3]
	switch op {
	case 0:
		if r.backlogDrag {
			r.backlogView.SetFromGaugeY(float32(y), r.screenH())
		}
	case 1, 3:
		if inGauge {
			r.backlogDrag = true
			r.backlogView.SetFromGaugeY(float32(y), r.screenH())
		} else {
			r.playBacklogVoice()
		}
	case 2:
		r.backlogDrag = false
	case 4, 5, 7:
		r.CloseBacklogScreen()
	case 6:
		if r.backlogDrag {
			r.backlogView.SetFromGaugeY(float32(y), r.screenH())
		}
	}
	return true
}

// BacklogScreenWheel 滚轮回看；向下到底时关闭，与原版一致。
func (r *Runtime) BacklogScreenWheel(delta int32) bool {
	if r.backlogView == nil {
		return false
	}
	switch {
	case delta > 0:
		r.backlogView.Older(int(delta))
	case delta < 0:
		if !r.backlogView.Newer(int(-delta)) {
			r.CloseBacklogScreen()
		}
	}
	return true
}

// playBacklogVoice 重播当前条目的语音；设置里关闭回看语音时不播。
func (r *Runtime) playBacklogVoice() {
	if r.backlogView == nil || r.Host == nil || r.Host.Audio == nil {
		return
	}
	if r.Settings.BacklogVoicePlayback == 0 {
		return
	}
	r.playBacklogEntryVoice(r.backlogView.Current().Voice)
}

func (r *Runtime) playBacklogEntryVoice(voice string) {
	if r.Host==nil || r.Host.Audio==nil || r.Settings==nil || r.Settings.BacklogVoicePlayback==0 || voice == "" {
		return
	}
	r.Host.Audio.StopVoice()
	r.Host.Audio.PlayVoice(voice)
	r.flushPendingAudio()
}

// BacklogScreenKey 处理键盘；返回 true 表示已消费。
func (r *Runtime) BacklogScreenKey(kind ActionKind) bool {
	if r.backlogView == nil {
		return false
	}
	switch kind {
	case ActionUp, ActionPageUp:
		r.backlogView.Older(1)
	case ActionDown, ActionPageDown:
		if !r.backlogView.Newer(1) {
			r.CloseBacklogScreen()
		}
	case ActionHome:
		r.backlogView.Oldest()
	case ActionEnd:
		r.backlogView.Newest()
	case ActionAdvance:
		r.playBacklogVoice()
	case ActionCancel, ActionRightClick:
		r.CloseBacklogScreen()
	default:
		return false
	}
	return true
}

// backlogTick 保留给淡入淡出；当前列表是立即显示，所以只做一致性检查。
func (r *Runtime) backlogTick() {
	if r.backlogOpen && r.backlogView == nil {
		r.backlogOpen = false
	}
}
