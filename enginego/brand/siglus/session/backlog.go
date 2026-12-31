// SPDX-License-Identifier: MPL-2.0

package session

import (
	"image"
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type backlogRow struct {
	text        string
	slot        int
	startsEntry bool
	picture     stage.SystemOverlayItem
	pictureLine int
	pictureAtLeft bool
}

type backlogViewState struct {
	bounds, close, body   image.Rectangle
	x, size, pitch, first int
	rows                  []backlogRow
	holding, dragged      bool
	graphicClose          bool
	controls              backlogControls
	downY, downFirst       int
	hoverSlot int
	targetSlot int
}

func backlogTuple(cfg *format.GameexeConfig, key string, dst []int) {
	if cfg == nil {
		return
	}
	for i := range dst {
		if value, ok := cfg.GetItem(key, i); ok {
			if parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32); err == nil {
				dst[i] = int(clampInt64(parsed, -16384, 16384))
			}
		}
	}
}

func (h *hostBridge) initBacklogView() {
	s := h.s
	screen := image.Rect(0, 0, s.info.Width, s.info.Height)
	pos, size, margins := [2]int{10, 10}, [2]int{780, 580}, [4]int{20, 20, 20, 20}
	space, count, filter := [2]int{-1, 10}, [2]int{20, 15}, [4]int{0, 0, 0, 200}
	backlogTuple(s.gameexe, "MSGBK.WINDOW_POS", pos[:])
	backlogTuple(s.gameexe, "MSGBK.WINDOW_SIZE", size[:])
	backlogTuple(s.gameexe, "MSGBK.DISP_MARGIN", margins[:])
	backlogTuple(s.gameexe, "MSGBK.MOJI_SPACE", space[:])
	backlogTuple(s.gameexe, "MSGBK.MOJI_CNT", count[:])
	backlogTuple(s.gameexe, "MSGBK.FILTER_COLOR", filter[:])
	bounds := image.Rect(pos[0], pos[1], pos[0]+max(1, size[0]), pos[1]+max(1, size[1])).Intersect(screen)
	if bounds.Empty() {
		bounds = screen
	}
	px := int(clampInt64(cfgInt(s.gameexe, "MSGBK.MOJI_SIZE", 24), 1, 256))
	x := bounds.Min.X + int(clampInt64(cfgInt(s.gameexe, "MSGBK.MESSAGE_POS", 30), 0, int64(max(0, bounds.Dx()-px))))
	body := image.Rect(bounds.Min.X+max(0, margins[0]), bounds.Min.Y+max(0, margins[1]),
		bounds.Max.X-max(0, margins[2]), bounds.Max.Y-max(0, margins[3])).Intersect(bounds)
	if body.Dy() < px || body.Max.X < x+px {
		body = bounds
	}
	view := backlogViewState{
		bounds: bounds, body: body, x: max(body.Min.X, x),
		size: px, pitch: max(px, px+space[1]), hoverSlot: -1, targetSlot: -1,
		close: image.Rect(bounds.Max.X-2*px, bounds.Min.Y, bounds.Max.X, bounds.Min.Y+2*px).Intersect(bounds),
	}
	perLine := max(1, min(count[0], (body.Max.X-view.x)/max(1, px+space[0])))
	appendText := func(text string, slot int) {
		for _, line := range strings.Split(text, "\n") {
			lines := wrapRunes(line, perLine)
			if len(lines) == 0 {
				view.rows = append(view.rows, backlogRow{slot: slot})
			}
			for _, wrapped := range lines {
				view.rows = append(view.rows, backlogRow{text: wrapped, slot: slot})
			}
		}
	}
	addPicture := func(file string, at image.Point, atLeft bool) {
		if file == "" || s.stage == nil {
			return
		}
		item := stage.SystemOverlayItem{
			Image: s.stage.LoadSystemOverlayImage(file, 0), Position: at,
		}
		if extent := item.Bounds(); !extent.Empty() {
			lines := max(1, (extent.Dy()+view.pitch-1)/view.pitch)
			for line := range lines {
				view.rows = append(view.rows, backlogRow{
					slot: -1, picture: item, pictureLine: line, pictureAtLeft: atLeft,
				})
			}
		}
	}
	if state := h.forms.msgbk; state != nil && state.cntMax > 0 && state.cnt > 0 {
		addPicture(h.backlogAsset("MSGBK.SEPARATOR_TOP_FILE"), image.Point{}, true)
		for i := 0; i < state.cnt; i++ {
			slot := (state.startPos+i)%state.cntMax
			entry := state.history[slot]
			first := len(view.rows)
			if entry.kind == 1 {
				addPicture(entry.file, image.Pt(int(entry.x), int(entry.y)), false)
			} else {
				if entry.name != "" {
					appendText(entry.name, slot)
				}
				if entry.kind == 2 && entry.msg != "" {
					appendText(entry.msg, slot)
				}
			}
			if first < len(view.rows) {
				view.rows[first].startsEntry = true
				view.targetSlot = slot
			}
			if i+1 < state.cnt {
				addPicture(h.backlogAsset("MSGBK.SEPARATOR_FILE"), image.Point{}, true)
			}
		}
		addPicture(h.backlogAsset("MSGBK.SEPARATOR_BOTTOM_FILE"), image.Point{}, true)
	}
	if len(view.rows) == 0 {
		for _, entry := range h.forms.backlog {
			if entry.speaker != "" {
				appendText(entry.speaker, -1)
			}
			appendText(entry.text, -1)
		}
	}
	view.first = view.maxFirst()
	h.backlogView = view
	if s.stage != nil {
		margin := [4]int{}
		backlogTuple(s.gameexe, "MSGBK.FILTER_MARGIN", margin[:])
		filterBounds := image.Rect(bounds.Min.X+margin[0], bounds.Min.Y+margin[1],
			bounds.Max.X-margin[2], bounds.Max.Y-margin[3]).Intersect(screen)
		var argb, config uint32
		for _, i := range [...]int{3, 0, 1, 2} {
			argb = argb<<8 | uint32(min(255, max(0, filter[i])))
		}
		for _, item := range [...]struct{ key int32; fallback int64 }{
			{vm.ELM_SYSCOM_GET_FILTER_COLOR_A, 255}, {vm.ELM_SYSCOM_GET_FILTER_COLOR_R, 0},
			{vm.ELM_SYSCOM_GET_FILTER_COLOR_G, 0}, {vm.ELM_SYSCOM_GET_FILTER_COLOR_B, 0},
		} {
			config = config<<8 | uint32(clampInt64(h.cfgGetInt(item.key, item.fallback), 0, 255))
		}
		s.stage.SetHistoryOverlay(bounds, filterBounds, argb, config,
			h.backlogAsset("MSGBK.FILTER_FILE"), h.backlogAsset("MSGBK.BACK_FILE"))
		h.loadBacklogControls(screen)
		h.syncBacklogControls()
	}
}

func (v *backlogViewState) pageSize() int { return max(1, v.body.Dy()/max(1, v.pitch)) }
func (v *backlogViewState) maxFirst() int { return max(0, len(v.rows)-v.pageSize()) }

func (v *backlogViewState) visibleRows() []backlogRow {
	return v.rows[v.first:min(len(v.rows), v.first+v.pageSize())]
}

func (h *hostBridge) scrollBacklog(lines int) {
	v := &h.backlogView
	first := min(v.maxFirst(), max(0, v.first+lines))
	if first != v.first {
		v.first = first
		h.textRev++
		h.syncBacklogControls()
	}
}

func (h *hostBridge) backlogTextRuns() []core.TextRun {
	v := &h.backlogView
	color := h.colorFromTable(int32(cfgInt(h.s.gameexe, "MSGBK.MOJI_COLOR", int64(h.forms.mwndRenderMojiIdx))), 0xffffffff)
	outline := h.colorFromTable(int32(cfgInt(h.s.gameexe, "MSGBK.MOJI_FUCHI_COLOR", int64(h.forms.mwndRenderFuchiIdx))), 0xff000000)
	newRun := func(text string, x, y int, foreground uint32) core.TextRun {
		return core.TextRun{
			Text: text, X: int32(x), Y: int32(y), Size: int32(v.size), Color: foreground,
			Outline: outline, Width: int32(v.bounds.Max.X-x),
			Bold: h.fontBold(), Order: math.MaxInt32-1, Layer: stage.SystemOverlayTextLayer,
			Seq: stage.SystemOverlaySeq, WipePartition: stage.WipePartitionOver,
		}
	}
	runs := make([]core.TextRun, 0, v.pageSize()+1)
	active := h.colorFromTable(int32(cfgInt(h.s.gameexe, "MSGBK.ACTIVE_MOJI_COLOR", 7)), color)
	debug := h.colorFromTable(int32(cfgInt(h.s.gameexe, "MSGBK.DEBUG_MOJI_COLOR", 5)), color)
	for i, row := range v.visibleRows() {
		if row.text != "" {
			foreground := color
			if row.slot >= 0 && row.slot == v.hoverSlot {
				foreground = active
			} else if row.slot >= 0 && row.slot == v.targetSlot && h.forms.systemDebug {
				foreground = debug
			}
			runs = append(runs, newRun(row.text, v.x, v.body.Min.Y+i*v.pitch, foreground))
		}
	}
	if !v.graphicClose {
		runs = append(runs, newRun("×", v.close.Min.X+v.size/2, v.close.Min.Y+v.size/3, 0xffffffff))
	}
	return runs
}

func (h *hostBridge) pointerBacklog(op uint32) {
	v := &h.backlogView
	p := image.Pt(int(h.forms.mouseX), int(h.forms.mouseY))
	switch op {
	case 1:
		v.holding, v.dragged = true, false
		v.downY, v.downFirst = p.Y, v.first
		v.controls.sliderHeld = p.In(v.sliderItem().Bounds())
		if v.controls.sliderHeld {
			h.playBacklogClick(v.controls.slider.sound)
		}
	case 0, 6:
		h.hoverBacklog(p)
		if v.controls.sliderHeld && p.Y >= 0 {
			h.dragBacklogSlider(p.Y)
			return
		}
		if v.holding && p.In(v.body) {
			if abs := max(p.Y-v.downY, v.downY-p.Y); abs >= max(4, v.pitch/3) {
				v.dragged = true
			}
			if v.dragged && v.pitch > 0 {
				h.scrollBacklog(v.downFirst+(v.downY-p.Y)/v.pitch-v.first)
			}
		}
	case 2:
		held := v.holding && !v.controls.sliderHeld
		v.holding, v.controls.sliderHeld = false, false
		if held && !v.dragged {
			h.tapBacklog(p)
		}
	case 3:
		h.tapBacklog(p)
	case 4:
		h.clearHostMenuWait()
	}
}

func (h *hostBridge) tapBacklog(p image.Point) {
	v := &h.backlogView
	switch {
	case p.In(v.close):
		if v.graphicClose {
			h.playBacklogClick(v.controls.close.sound)
		}
		h.clearHostMenuWait()
		return
	case p.In(v.controls.up.art.Bounds()):
		h.playBacklogClick(v.controls.up.sound)
		h.scrollBacklog(-1)
		return
	case p.In(v.controls.down.art.Bounds()):
		h.playBacklogClick(v.controls.down.sound)
		h.scrollBacklog(1)
		return
	}
	if h.forms.msgbk == nil {
		return
	}
	// Icons are clipped with the history viewport and scroll with each entry.
	for i, row := range v.visibleRows() {
		if row.startsEntry && row.slot >= 0 {
			entry := &h.forms.msgbk.history[row.slot]
			if item := v.entryItem(v.controls.load, i); entry.saveAvailable && p.In(item.Bounds().Intersect(item.Clip)) {
				h.playBacklogClick(v.controls.load.sound)
				h.queueBacklogLoad(entry.saveID)
				return
			}
		}
		if row.startsEntry && row.slot >= 0 && p.In(v.entryItem(v.controls.voice, i).Bounds().Intersect(v.body)) {
			entry := &h.forms.msgbk.history[row.slot]
			if len(entry.voices) > 0 {
				h.playBacklogClick(v.controls.voice.sound)
				h.replayBacklogVoice(entry)
				return
			}
		}
	}
	if p.In(v.body) && v.pitch > 0 {
		row := v.first + (p.Y-v.body.Min.Y)/v.pitch
		if row < len(v.rows) && v.rows[row].slot >= 0 {
			entry := &h.forms.msgbk.history[v.rows[row].slot]
			v.targetSlot = v.rows[row].slot
			if cfgInt(h.s.gameexe, "MSGBK.MSG_CLICK_ACTION", 0) == 2 && entry.saveAvailable {
				h.queueBacklogLoad(entry.saveID)
			} else {
				h.replayBacklogVoice(entry)
			}
		}
	}
}

func (h *hostBridge) replayBacklogVoice(entry *msgbkEntry) {
	if len(entry.voices) == 0 {
		return
	}
	voice := entry.voices[entry.nextVoice%len(entry.voices)]
	entry.nextVoice = (entry.nextVoice+1)%len(entry.voices)
	h.voiceCommand(vm.ELM_GLOBAL_EXKOE, []vm.Value{vm.IntValue(voice.no), vm.IntValue(voice.chara)}, false)
}


func (h *hostBridge) backlogAsset(key string) string {
	if h.s.gameexe != nil {
		value, _ := h.s.gameexe.GetUnquoted(key)
		return value
	}
	return ""
}

func (h *hostBridge) hoverBacklog(p image.Point) {
	v := &h.backlogView
	slot := -1
	if p.In(v.body) && v.pitch > 0 {
		row := v.first+(p.Y-v.body.Min.Y)/v.pitch
		if row < len(v.rows) {
			slot = v.rows[row].slot
		}
	}
	if slot != v.hoverSlot {
		v.hoverSlot = slot
		h.textRev++
	}
}

func (h *hostBridge) backlogTargetEntry() *msgbkEntry {
	v, state := &h.backlogView, h.forms.msgbk
	if state == nil || v.targetSlot < 0 || v.targetSlot >= len(state.history) {
		return nil
	}
	return &state.history[v.targetSlot]
}
