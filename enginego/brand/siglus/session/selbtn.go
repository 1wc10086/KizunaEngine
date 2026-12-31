// SPDX-License-Identifier: MPL-2.0

package session

// SELBTN 选择画面的会话侧实现（对应 Rust runtime/forms/global.rs
// dispatch_selbtn_command 与 runtime/mod.rs 的 selbtn 状态机/输入/动画）。
//
// 分工：舞台（stage/selbtn.go）负责模板排版与对象材质化/绘制；这里负责
// 选项状态、按键/指针命中、选中高亮、动作模板（BUTTON.ACTION）与
// 开/决定/关三段动画，并通过 stage.ApplySelBtnVisuals 把每帧视觉参数下发。
// 结果编号按 Rust 为 0 起始（取消 -1），与 GLOBAL.SEL 的 1 起始不同。

import (
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

func defaultSelbtnTemplate() selbtnTemplate {
	return selbtnTemplate{
		lineWidth:    100,
		mojiSize:     25,
		mojiHitColor: 5,
		openAnime:    [2]int32{1, 500},
		closeAnime:   [2]int32{1, 500},
		decideAnime:  [2]int32{1, 500},
	}
}

// selbtnTemplate 取当前选择使用的模板；越界/未加载按 Rust Default 回落。
func (h *hostBridge) selbtnTemplate() selbtnTemplate {
	if h == nil || h.forms == nil || len(h.forms.selbtnTemplates) == 0 {
		return defaultSelbtnTemplate()
	}
	no := int(h.selbtnState().templateNo)
	if no < 0 || no >= len(h.forms.selbtnTemplates) {
		return defaultSelbtnTemplate()
	}
	return h.forms.selbtnTemplates[no]
}

func selbtnStageTemplate(t selbtnTemplate) stage.SelBtnTemplate {
	return stage.SelBtnTemplate{
		BaseFile: t.baseFile, FilterFile: t.filterFile,
		BasePos: t.basePos, RepPos: t.repPos,
		XAlign: t.xAlign, YAlign: t.yAlign,
		MaxYCnt: t.maxYCnt, LineWidth: t.lineWidth,
		MojiSize: t.mojiSize, MojiSpace: t.mojiSpace, MojiCnt: t.mojiCnt,
		MojiPos: t.mojiPos, MojiXAlign: t.mojiXAlign, MojiYAlign: t.mojiYAlign,
		MojiColor: t.mojiColor, MojiHitColor: t.mojiHitColor,
		BtnActionNo: t.btnActionNo,
	}
}

// selbtnMaterialize 把当前选项交给舞台生成 BTNSELITEM 列表（并回填布局坐标）。
func (h *hostBridge) selbtnMaterialize() {
	if h == nil || h.s == nil || h.s.stage == nil {
		return
	}
	st := h.selbtnState()
	tmpl := h.selbtnTemplate()
	choices := make([]stage.SelBtnChoice, len(st.items))
	for i := range st.items {
		it := &st.items[i]
		choices[i] = stage.SelBtnChoice{
			Text: it.text, ItemType: int32(it.itemType), Color: int32(it.color),
			BaseFile: it.baseFile, FilterFile: it.filterFile,
		}
	}
	layout := h.s.stage.PrepareSelBtn(selbtnStageTemplate(tmpl), choices)
	for i := range st.items {
		if i < len(layout) {
			st.items[i].pos = layout[i].Pos
			st.items[i].size = layout[i].Size
		}
	}
	h.selbtnSyncVisuals()
}

func (h *hostBridge) selbtnActive() bool {
	if h == nil || h.forms == nil {
		return false
	}
	st := h.selbtnState()
	if st == nil {
		return false
	}
	return h.waitKind == waitSelection && (st.started || st.appearFlag || st.closeType > 0 || st.decideType > 0)
}

func (h *hostBridge) selbtnAcceptsInput() bool {
	st := h.selbtnState()
	return st.started && st.appearFlag && st.openType == 0 &&
		st.decideType == 0 && st.closeType == 0
}

// selbtnHitIndex 命中测试：仅 itemType==1（可选）参与，后绘制者优先。
func (h *hostBridge) selbtnHitIndex(x, y int32) int {
	st := h.selbtnState()
	for i := len(st.items) - 1; i >= 0; i-- {
		it := &st.items[i]
		if it.itemType != 1 {
			continue
		}
		w, hgt := it.size[0], it.size[1]
		if w <= 0 {
			w = 1
		}
		if hgt <= 0 {
			hgt = 1
		}
		if x >= it.pos[0] && x < it.pos[0]+w && y >= it.pos[1] && y < it.pos[1]+hgt {
			return i
		}
	}
	return -1
}

// limit 函数与 Rust selbtn_linear_limit/speed_up/speed_down 逐式一致。
func selbtnLinearLimit(now, start, startValue, end, endValue int64) int64 {
	if now >= end {
		return endValue
	}
	if now <= start || start == end {
		return startValue
	}
	return (endValue-startValue)*(now-start)/(end-start) + startValue
}

func selbtnSpeedUpLimit(now, start, startValue, end, endValue int64) int64 {
	if start == end {
		return endValue
	}
	cur := now
	if start < end {
		if cur < start {
			cur = start
		} else if cur > end {
			cur = end
		}
	} else {
		if cur < end {
			cur = end
		} else if cur > start {
			cur = start
		}
	}
	t := float64(cur - start)
	d := float64(end - start)
	return int64(t*t*float64(endValue-startValue)/(d*d) + float64(startValue))
}

func selbtnSpeedDownLimit(now, start, startValue, end, endValue int64) int64 {
	if start == end {
		return endValue
	}
	cur := now
	if start < end {
		if cur < start {
			cur = start
		} else if cur > end {
			cur = end
		}
	} else {
		if cur < end {
			cur = end
		} else if cur > start {
			cur = start
		}
	}
	t := float64(cur - end)
	d := float64(end - start)
	return int64(-t*t*float64(endValue-startValue)/(d*d) + float64(endValue))
}

func clampI64Range(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// selbtnComputeVisuals 按当前状态与时钟算出每项视觉参数（Rust
// update_selbtn_animation + sync_selbtn_item_selection + apply_selbtn_item_visuals）。
func (h *hostBridge) selbtnComputeVisuals(now time.Time) []stage.SelBtnVisual {
	st := h.selbtnState()
	tmpl := h.selbtnTemplate()
	items := st.items
	if len(items) == 0 {
		return nil
	}
	sw, sh := int64(1280), int64(720)
	if h.s != nil && h.s.info.Width > 0 && h.s.info.Height > 0 {
		sw, sh = int64(h.s.info.Width), int64(h.s.info.Height)
	}
	staggerCount := len(items)
	if tmpl.maxYCnt > 0 && int(tmpl.maxYCnt) < staggerCount {
		staggerCount = int(tmpl.maxYCnt)
	}
	yCount := int64(staggerCount)
	if yCount < 1 {
		yCount = 1
	}
	openElapsed := int64(0)
	if st.appearFlag && st.openType > 0 && !st.openStart.IsZero() {
		openElapsed = now.Sub(st.openStart).Milliseconds()
	}
	decideElapsed := int64(0)
	if st.decideType > 0 && !st.decideStart.IsZero() {
		decideElapsed = now.Sub(st.decideStart).Milliseconds()
	}
	closeElapsed := int64(0)
	if st.closeType > 0 && !st.closeStart.IsZero() {
		closeElapsed = now.Sub(st.closeStart).Milliseconds()
	}

	var decidedPos [2]int32
	if st.decideSelNo >= 0 && int(st.decideSelNo) < len(items) {
		decidedPos = items[st.decideSelNo].pos
	}

	// 动作模板：
	var actionNo int32 = tmpl.btnActionNo
	var actionTmpl buttonActionTemplate
	hasAction := false
	if h.forms != nil && actionNo >= 0 && int(actionNo) < len(h.forms.buttonActionTempl) {
		actionTmpl = h.forms.buttonActionTempl[actionNo]
		hasAction = true
	}

	vs := make([]stage.SelBtnVisual, len(items))
	for i := range items {
		it := &items[i]
		row := int64(i) % yCount
		var tr int64 = 255
		var xRep, yRep int64

		// 1) 打开动画
		switch st.openType {
		case 1:
			tr = selbtnLinearLimit(openElapsed, 0, 0, st.openTime, 255)
		case 2:
			timeVal := openElapsed - 50*(yCount-row)
			tr = selbtnLinearLimit(timeVal, 0, 0, st.openTime, 255)
			yRep = selbtnSpeedDownLimit(timeVal, 0, -sh, st.openTime, 0)
		case 3:
			timeVal := openElapsed - 50*row
			tr = selbtnLinearLimit(timeVal, 0, 0, st.openTime, 255)
			yRep = selbtnSpeedDownLimit(timeVal, 0, sh, st.openTime, 0)
		case 4:
			timeVal := openElapsed - 50*row
			tr = selbtnLinearLimit(timeVal, 0, 0, st.openTime, 255)
			xRep = selbtnSpeedDownLimit(timeVal, 0, -sw, st.openTime, 0)
		case 5:
			timeVal := openElapsed - 50*row
			tr = selbtnLinearLimit(timeVal, 0, 0, st.openTime, 255)
			xRep = selbtnSpeedDownLimit(timeVal, 0, sw, st.openTime, 0)
		case 6:
			timeVal := openElapsed - 50*row
			tr = selbtnLinearLimit(timeVal, 0, 0, st.openTime, 255)
			start := sw
			if row%2 == 1 {
				start = -sw
			}
			xRep = selbtnSpeedDownLimit(timeVal, 0, start, st.openTime, 0)
		}

		// 2) 决定动画（未选中项淡出/吸向选中项）
		if st.decideSelNo >= 0 && int64(i) != st.decideSelNo {
			switch st.decideType {
			case 1:
				tr = selbtnLinearLimit(decideElapsed, 0, 255, st.decideTime, 0)
			case 2:
				tr = selbtnLinearLimit(decideElapsed, 0, 255, st.decideTime, 0)
				xRep = selbtnSpeedDownLimit(decideElapsed, 0, 0, st.decideTime, int64(decidedPos[0])-int64(it.pos[0]))
				yRep = selbtnSpeedDownLimit(decideElapsed, 0, 0, st.decideTime, int64(decidedPos[1])-int64(it.pos[1]))
			}
		}

		// 3) 关闭动画（决定动画之后只留选中项可见）
		if st.closeType >= 1 && tmpl.decideAnime[0] >= 1 && st.decideSelNo >= 0 && int64(i) != st.decideSelNo {
			tr = 0
		} else {
			switch st.closeType {
			case 1:
				tr = selbtnLinearLimit(closeElapsed, 0, 255, st.closeTime, 0)
			case 2:
				timeVal := closeElapsed - 50*row
				tr = selbtnLinearLimit(timeVal, 0, 255, st.closeTime, 0)
				yRep = selbtnSpeedUpLimit(timeVal, 0, 0, st.closeTime, -sh)
			case 3:
				timeVal := closeElapsed - 50*(yCount-row)
				tr = selbtnLinearLimit(timeVal, 0, 255, st.closeTime, 0)
				yRep = selbtnSpeedUpLimit(timeVal, 0, 0, st.closeTime, sh)
			case 4:
				timeVal := closeElapsed - 50*row
				tr = selbtnLinearLimit(timeVal, 0, 255, st.closeTime, 0)
				xRep = selbtnSpeedUpLimit(timeVal, 0, 0, st.closeTime, -sw)
			case 5:
				timeVal := closeElapsed - 50*row
				tr = selbtnLinearLimit(timeVal, 0, 255, st.closeTime, 0)
				xRep = selbtnSpeedUpLimit(timeVal, 0, 0, st.closeTime, sw)
			case 6:
				timeVal := closeElapsed - 50*row
				tr = selbtnLinearLimit(timeVal, 0, 255, st.closeTime, 0)
				end := sw
				if row%2 == 1 {
					end = -sw
				}
				xRep = selbtnSpeedUpLimit(timeVal, 0, 0, st.closeTime, end)
			}
		}
		if tr < 0 {
			tr = 0
		}
		if tr > 255 {
			tr = 255
		}

		selectable := it.itemType == 1
		state := int32(0)
		if it.itemType == 2 {
			state = 4
		} else if st.pressedIndex == i && st.pressedInside && selectable {
			state = 2
		} else if st.cursor == i && selectable {
			state = 1
		}

		pat := [6]int32{0, 0, 0, 255, 0, 0}
		if hasAction {
			pat = actionTmpl.states[state]
		}
		colorNo := int32(it.color)
		if colorNo < 0 {
			colorNo = tmpl.mojiColor
		}
		textColor := colorNo
		if state != 0 && state != 4 && tmpl.mojiHitColor >= 0 {
			textColor = tmpl.mojiHitColor
		}
		visible := (it.itemType == 1 || it.itemType == 2) &&
			(st.appearFlag || st.started || st.closeType > 0 || st.decideType > 0)
		vs[i] = stage.SelBtnVisual{
			Visible: visible, Selected: st.cursor == i, ButtonState: state,
			AnimOffset: [2]int32{int32(xRep), int32(yRep)},
			AnimTR:     int32(tr),
			PatNo:      pat[0], RepX: pat[1], RepY: pat[2], TR: pat[3],
			Bright: pat[4], Dark: pat[5],
			TextColor: textColor,
		}
	}
	return vs
}

// selbtnSyncVisuals 计算并下发一帧视觉参数。
func (h *hostBridge) selbtnSyncVisuals() {
	if h == nil || h.s == nil || h.s.stage == nil {
		return
	}
	vs := h.selbtnComputeVisuals(time.Now())
	if len(vs) > 0 {
		h.s.stage.ApplySelBtnVisuals(vs)
	}
}

// selbtnBeginClose 开始关闭动画；类型为 0 时立即清掉舞台项。
func (h *hostBridge) selbtnBeginClose(now time.Time, tmpl selbtnTemplate) {
	st := h.selbtnState()
	st.appearFlag = false
	st.started = false
	st.closeType = int64(tmpl.closeAnime[0])
	st.closeTime = int64(tmpl.closeAnime[1])
	st.closeStart = now
	if st.decideSelNo >= 0 && tmpl.decideAnime[0] >= 1 && st.closeType >= 1 {
		st.closeType = 1
	}
	if st.closeType <= 0 || st.closeTime <= 0 {
		st.closeType = 0
		st.closeTime = 0
		h.selbtnEndClose()
	}
}

func (h *hostBridge) selbtnEndClose() {
	st := h.selbtnState()
	st.closeType = 0
	st.started = false
	st.appearFlag = false
	st.pressedIndex = -1
	st.pressedInside = false
	st.cursor = 0
	if h.s != nil && h.s.stage != nil {
		h.s.stage.ClearSelBtn()
	}
}

// selbtnOnChoose 在 h.choose 清空 choicesList 前记录选择并启动决定/关闭动画。
// value 为选项下标（0 起始）或 -1（取消）。
func (h *hostBridge) selbtnOnChoose(value int32) {
	st := h.selbtnState()
	if st == nil || !st.started {
		if st != nil && (st.decideType > 0 || st.closeType > 0) {
			// 关闭动画期间的重复点击/取消：吃掉，不再触发。
		}
		return
	}
	result := int64(-1)
	if value >= 0 {
		result = int64(value)
	}
	st.result = result
	st.decideSelNo = result
	st.started = false
	st.pressedIndex = -1
	st.pressedInside = false
	if result >= 0 && int(result) < len(st.items) {
		h.lastChoiceText = st.items[result].text
	} else {
		h.lastChoiceText = "（キャンセル）"
	}
	tmpl := h.selbtnTemplate()
	now := time.Now()
	if result >= 0 && tmpl.decideAnime[0] >= 1 {
		st.decideType = int64(tmpl.decideAnime[0])
		st.decideTime = int64(tmpl.decideAnime[1])
		st.decideStart = now
		if st.decideTime <= 0 {
			st.decideType = 0
			h.selbtnBeginClose(now, tmpl)
		}
	} else {
		h.selbtnBeginClose(now, tmpl)
	}
	h.selbtnSyncVisuals()
}

// tickSelbtn 由 host.TickFrame 每帧调用：推进三段动画并同步高亮/位置。
func (h *hostBridge) tickSelbtn(now time.Time) {
	if h == nil || h.forms == nil {
		return
	}
	st := h.selbtnState()
	if st == nil {
		return
	}
	active := st.appearFlag || st.closeType > 0 || st.decideType > 0
	if !active {
		return
	}
	tmpl := h.selbtnTemplate()
	staggerCount := len(st.items)
	if tmpl.maxYCnt > 0 && int(tmpl.maxYCnt) < staggerCount {
		staggerCount = int(tmpl.maxYCnt)
	}
	stagger := int64(staggerCount) * 50
	if st.appearFlag && st.openType > 0 {
		openEnd := st.openTime
		if st.openType >= 2 && st.openType <= 6 {
			openEnd += stagger
		}
		if now.Sub(st.openStart).Milliseconds() >= openEnd {
			st.openType = 0
		}
	}
	if st.decideType > 0 {
		if now.Sub(st.decideStart).Milliseconds() >= st.decideTime {
			st.decideType = 0
			h.selbtnBeginClose(now, tmpl)
		}
	}
	if st.closeType > 0 {
		closeEnd := st.closeTime
		if st.closeType >= 2 && st.closeType <= 6 {
			closeEnd += stagger
		}
		if now.Sub(st.closeStart).Milliseconds() >= closeEnd {
			h.selbtnEndClose()
			return
		}
	}
	h.selbtnSyncVisuals()
}

// --- 输入 -----------------------------------------------------------------

func (h *hostBridge) selbtnHover(x, y int32) {
	if !h.selbtnAcceptsInput() {
		return
	}
	st := h.selbtnState()
	changed := false
	if idx := h.selbtnHitIndex(x, y); idx >= 0 {
		if st.pressedIndex >= 0 {
			inside := st.pressedIndex == idx
			if st.pressedInside != inside {
				st.pressedInside = inside
				changed = true
			}
		}
		if st.cursor != idx {
			st.cursor = idx
			changed = true
		}
	} else if st.pressedIndex >= 0 && st.pressedInside {
		st.pressedInside = false
		changed = true
	}
	if changed {
		h.selbtnSyncVisuals()
	}
}

func (h *hostBridge) selbtnPress(x, y int32) {
	if !h.selbtnAcceptsInput() {
		return
	}
	st := h.selbtnState()
	if idx := h.selbtnHitIndex(x, y); idx >= 0 {
		st.cursor = idx
		st.pressedIndex = idx
		st.pressedInside = true
		h.selbtnSyncVisuals()
	}
}

func (h *hostBridge) selbtnRelease(x, y int32) {
	st := h.selbtnState()
	if !st.started && st.pressedIndex < 0 {
		return
	}
	pressed := st.pressedIndex
	inside := st.pressedInside
	st.pressedIndex = -1
	st.pressedInside = false
	if !h.selbtnAcceptsInput() {
		h.selbtnSyncVisuals()
		return
	}
	released := h.selbtnHitIndex(x, y)
	if pressed >= 0 && inside && released == pressed {
		// 按钮决定 SE（Rust button_proc 对 SELBTN 项播 DECIDE 音）。
		h.selbtnPlayButtonSE(pressed, 2)
		h.selbtnFinish(pressed)
		return
	}
	h.selbtnSyncVisuals()
}

func (h *hostBridge) selbtnTap(x, y int32) bool {
	if !h.selbtnActive() {
		return false
	}
	if !h.selbtnAcceptsInput() {
		return true
	}
	if idx := h.selbtnHitIndex(x, y); idx >= 0 {
		st := h.selbtnState()
		st.cursor = idx
		h.selbtnPlayButtonSE(idx, 2)
		h.selbtnFinish(idx)
	}
	return true
}

// selbtnCancel 处理右键取消（对应 Rust finish_selbtn(-1)）。
func (h *hostBridge) selbtnCancel() bool {
	if !h.selbtnAcceptsInput() || !h.selbtnState().cancelEnable {
		return false
	}
	h.selbtnFinish(-1)
	return true
}

func (h *hostBridge) selbtnFinish(idx int) {
	st := h.selbtnState()
	if !h.selbtnAcceptsInput() {
		return
	}
	value := int32(-1)
	if idx >= 0 {
		value = int32(idx)
	}
	// h.choose 会清 choicesList / 等待并记录 selectedChoice；selbtnOnChoose
	// 在其前缀里启动关闭动画。value 直接作为 VM 结果（SELBTN 0 起始）。
	h.choose(value)
	st = h.selbtnState()
	st.started = false
	h.selbtnSyncVisuals()
}

func (h *hostBridge) selbtnPlayButtonSE(idx int, kind int) {
	st := h.selbtnState()
	if idx < 0 || idx >= len(st.items) || h.forms == nil {
		return
	}
	tmpl := h.selbtnTemplate()
	if tmpl.btnActionNo < 0 || int(tmpl.btnActionNo) >= len(h.forms.buttonSeTemplates) {
		return
	}
	se := h.forms.buttonSeTemplates[tmpl.btnActionNo]
	no := se.hitNo
	if kind == 1 {
		no = se.pushNo
	} else if kind == 2 {
		no = se.decideNo
	}
	if no < 0 {
		return
	}
	depth := h.StackLen()
	h.seCommand(vm.ELM_SE_PLAY_BY_SE_NO, []vm.Value{vm.IntValue(int64(no))}, false)
	h.stack = h.stack[:depth]
}

// selbtnKey 处理选择期间的键盘导航（上/下/Enter/Esc），返回是否消费。
func (h *hostBridge) selbtnKey(vk uint8) bool {
	if !h.selbtnActive() || !h.selbtnState().started {
		return false
	}
	st := h.selbtnState()
	if !h.selbtnAcceptsInput() {
		return true
	}
	switch vk {
	case 0x26, 0x28: // Up / Down
		dir := 1
		if vk == 0x26 {
			dir = -1
		}
		n := len(st.items)
		if n == 0 {
			return true
		}
		idx := st.cursor
		if idx < 0 || idx >= n {
			idx = 0
		}
		for step := 0; step < n; step++ {
			idx = ((idx+dir)%n + n) % n
			if st.items[idx].itemType == 1 {
				break
			}
		}
		if st.cursor != idx {
			st.cursor = idx
			h.focusIndex = idx
			h.selbtnSyncVisuals()
		}
		return true
	case 0x0D, 0x58, 0x20: // Enter / X / Space
		idx := st.cursor
		if idx >= 0 && idx < len(st.items) && st.items[idx].itemType == 1 {
			h.selbtnPlayButtonSE(idx, 2)
			h.selbtnFinish(idx)
		}
		return true
	case 0x1B, 0x5A: // Esc / Z
		if st.cancelEnable {
			h.selbtnFinish(-1)
		}
		return true
	}
	return true
}

// selbtnSyncFromFocus 在通用 moveChoiceFocus 改变 focusIndex 后同步状态。
func (h *hostBridge) selbtnSyncFromFocus() {
	if h == nil || h.forms == nil {
		return
	}
	st := h.selbtnState()
	if st.cursor == h.focusIndex {
		return
	}
	st.cursor = h.focusIndex
	h.selbtnSyncVisuals()
}
