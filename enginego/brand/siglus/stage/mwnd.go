// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

// MWND 窗口列表、BTNSELITEM 列表与 QUAKE 列表。
//
// 链形（Rust stage.rs parse_target/dispatch_mwnd_item_op 等）：
//   STAGE[s].MWND[n].<ELM_MWND_*>          标量窗口操作
//   STAGE[s].MWND[n].BUTTON|FACE|OBJECT[m].<op>  内嵌对象列表（dispatchEmbedded）
//   STAGE[s].MWND.CLOSE|CLOSE_WAIT|CLOSE_NOWAIT  列表级关闭（ELM_MWNDLIST_*）
//   STAGE.CREATE_MWND(n)                   列表尺寸（ELM_STAGE_CREATE_MWND）
//   STAGE[s].BTNSELITEM[n].OBJECT[m].<op>   选择项内嵌对象
//   STAGE[s].BTNSELITEM.GET_SIZE|RESIZE / ALLOC|FREE
//   STAGE[s].QUAKE[n].START|END|CHECK|WAIT
//
// 文本正文仍走 session 的消息管线；这里只管窗口图/waku 与几何状态。

type mwnd struct {
	// 内嵌窗口图片对象：file/album/picture 与位图几何（disp/patno/x/y/scale）
	// 全部存在这里，SET_WAKU_FILE 时绑定，窗口位置经 SET_WINDOW_POS 同步。
	object object

	open bool

	wakuNo     int32
	nameWakuNo int32
	wakuFile   string
	filterFile string
	// filterPic/filterPicFile cache the resolved filter picture (collect
	// must not re-resolve the file per revision); nil = miss for that file.
	filterPic     *picture
	filterPicFile string
	faceFile      string
	faceNo        int32
	nameText      string

	windowPos     [2]int32
	hasWindowPos  bool
	windowSize    [2]int32
	hasWindowSize bool
	mojiCnt       [2]int32
	hasMojiCnt    bool
	mojiSize      int32
	mojiColor     [3]int32
	repPos        [2]int32
	msgBtn        [4]int32
	hasMsgBtn     bool

	defOpenAnimeType  int32
	defOpenAnimeTime  int32
	defCloseAnimeType int32
	defCloseAnimeTime int32
	openAnimeType     int32
	openAnimeTime     int32
	closeAnimeType    int32
	closeAnimeTime    int32

	buttonList   []*object
	buttonStrict bool
	faceList     []*object
	faceStrict   bool
	objectList   []*object
	objectStrict bool

	// btnLayout/tmplFacePos 来自 SET_WAKU 时应用的 WAKU 模板（见 waku.go）：
	// btnLayout[i] = (posBase, x, y)，内嵌对象的窗口内偏移在收集时合成。
	btnLayout   [][3]int32
	tmplFacePos [][2]int32

	// 名字框模板字段（Rust name_waku_*）：主框绘制已由 object 承载；
	// 名字框的文件/滤镜与主框分开，供未来名字框图层与快照使用。
	nameDecorationVisible bool
	nameDecorationPic SystemOverlayImage
	nameDecorationFile string
	nameWakuFile   string
	nameFilterFile string

	// 窗口开/关动画状态（见 mwnd_anim.go）。open 是逻辑可见性，动画活跃
	// 期间窗口仍保持在画面上直到进度结束。
	animActive bool
	animStart  time.Time
	animDurMS  int32
	animType   int32
	animFrom   float32
	animTo     float32
}

func newMwnd() *mwnd {
	m := &mwnd{wakuNo: -1, nameWakuNo: -1}
	m.object = initialObject()
	return m
}

type mwndList struct {
	items  []*mwnd
	strict bool
}

func (r *Runtime) ensureMwnd(stage, idx int) *mwnd {
	list := &r.mwnds[stage]
	for len(list.items) <= idx {
		list.items = append(list.items, nil)
	}
	if list.items[idx] == nil {
		m := newMwnd()
		// Rust ensure_mwnd seeds the window sorter order from the MWND render
		// template (m.order = tables.mwnd_render.order). Go has no script
		// element for the MWND order, so without this the whole window would
		// sort at order 0 while its embedded lists use the default.
		m.object.order = clampToI32(r.mwndRender.order)
		list.items[idx] = m
		if r.config != nil && idx < len(r.mwndTemplates) {
			t := r.mwndTemplates[idx]
			m.windowPos, m.hasWindowPos = t.windowPos, true
			m.windowSize, m.hasWindowSize = t.windowSize, t.windowSize[0] > 0 && t.windowSize[1] > 0
			m.mojiCnt, m.hasMojiCnt = t.mojiCnt, t.mojiCnt[0] > 0 && t.mojiCnt[1] > 0
			m.defOpenAnimeType, m.defOpenAnimeTime = t.openAnimeType, t.openAnimeTime
			m.defCloseAnimeType, m.defCloseAnimeTime = t.closeAnimeType, t.closeAnimeTime
			m.openAnimeType, m.openAnimeTime = m.defOpenAnimeType, m.defOpenAnimeTime
			m.closeAnimeType, m.closeAnimeTime = m.defCloseAnimeType, m.defCloseAnimeTime
			r.applyWaku(m, idx, t.wakuNo)
			r.applyNameWaku(m, t.nameWakuNo)
		}
	}
	return list.items[idx]
}

// resizeMwnds 对应 ELM_STAGE_CREATE_MWND：置 strict 并调整到 n（截断丢弃其余）。
func (r *Runtime) resizeMwnds(stage int, count int32) {
	list := &r.mwnds[stage]
	list.strict = true
	n := int(min(maxObjects, max(0, count)))
	for len(list.items) < n {
		list.items = append(list.items, nil)
	}
	clear(list.items[n:])
	list.items = list.items[:n]
	r.revision++
}

func (r *Runtime) dispatchMwndList(stage int, op int32) (vm.Value, bool) {
	switch op {
	case vm.ELM_MWNDLIST_CLOSE, vm.ELM_MWNDLIST_CLOSE_WAIT, vm.ELM_MWNDLIST_CLOSE_NOWAIT:
		// Rust dispatch_mwnd_list_op：先取各窗口关闭动画时长的最大值，
		// CLOSE/CLOSE_WAIT 用该值等待，NOWAIT 一律 0（立即结束）；只有
		// CLOSE/CLOSE_WAIT 且时长>0 才阻塞。
		maxTime := int32(0)
		for _, m := range r.mwnds[stage].items {
			if m != nil && m.closeAnimeTime > maxTime {
				maxTime = m.closeAnimeTime
			}
		}
		animTime := maxTime
		if op == vm.ELM_MWNDLIST_CLOSE_NOWAIT {
			animTime = 0
		}
		wait := (op == vm.ELM_MWNDLIST_CLOSE || op == vm.ELM_MWNDLIST_CLOSE_WAIT) && animTime > 0
		now := time.Now()
		changed := false
		for index, m := range r.mwnds[stage].items {
			if m == nil {
				continue
			}
			wasOpen := m.open
			from := m.animProgress(now)
			if m.open {
				m.open = false
				changed = true
			}
			if animTime > 0 {
				m.animActive = true
				m.animStart = now
				m.animType = 0
				m.animDurMS = animTime
				m.animFrom, m.animTo = from, 0
				changed = true
			} else if m.animActive {
				r.endMwndAnim(m, stage, index)
				m.animFrom, m.animTo = 0, 0
				changed = true
			} else if wasOpen {
				// 无动画时长的列表关闭：Rust 立即收尾清正文。
				r.emitMwndEvent(MwndEvent{
					Op: op, List: true, Stage: int32(stage), Index: int32(index),
					CloseDone: true,
				})
			}
		}
		if wait {
			r.emitMwndEvent(MwndEvent{
				Op: op, List: true, Stage: int32(stage), Index: -1,
				AnimeType: 0, AnimeTimeMS: animTime, Wait: true,
			})
		}
		if changed {
			r.revision++
		}
		return vm.IntValue(0), true
	}
	return vm.Value{}, false
}

// bindWakuFile 把 waku 文件绑到内嵌窗口对象（disp=1；可见性由 open 控制）。
func (r *Runtime) bindWakuFile(m *mwnd, file string) {
	// The frame is a resource of the window. Swapping it should not
	// reinitialize window positioning, compositing or embedded controls.
	m.object.file, m.object.album, m.object.picture = "", nil, nil
	m.object.kind, m.object.disp = 2, 0
	if file == "" {
		return
	}
	if m.hasWindowPos {
		m.object.x, m.object.y = m.windowPos[0], m.windowPos[1]
	}
	r.bindPicture(&m.object, file)
	if m.object.picture != nil {
		m.object.disp = 1
	}
}

func (r *Runtime) dispatchMwndItem(stageIdx, idx, op int32, tail, chain []int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	stage := int(stageIdx)
	list := &r.mwnds[stage]
	if idx < 0 || idx >= maxObjects || (list.strict && int(idx) >= len(list.items)) {
		return objectDefault(retForm), true
	}
	m := r.ensureMwnd(stage, int(idx))

	switch op {
	case vm.ELM_MWND_BUTTON:
		return r.dispatchEmbedded(&m.buttonList, &m.buttonStrict, stageIdx, tail, chain, overload, retForm, args)
	case vm.ELM_MWND_FACE:
		return r.dispatchEmbedded(&m.faceList, &m.faceStrict, stageIdx, tail, chain, overload, retForm, args)
	case vm.ELM_MWND_OBJECT:
		return r.dispatchEmbedded(&m.objectList, &m.objectStrict, stageIdx, tail, chain, overload, retForm, args)
	}

	switch op {
	case vm.ELM_MWND_OPEN, vm.ELM_MWND_OPEN_WAIT, vm.ELM_MWND_OPEN_NOWAIT:
		m.open = true
		// Rust: OPEN 与 OPEN_WAIT 都按 open_anime_time 阻塞，NOWAIT 只启动不等待。
		wait := (op == vm.ELM_MWND_OPEN || op == vm.ELM_MWND_OPEN_WAIT) && m.openAnimeTime > 0
		r.beginMwndAnim(m, true, m.openAnimeType, m.openAnimeTime)
		r.emitMwndEvent(MwndEvent{
			Op: op, Stage: stageIdx, Index: idx,
			AnimeType: m.openAnimeType, AnimeTimeMS: m.openAnimeTime, Wait: wait,
		})
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_CLOSE, vm.ELM_MWND_CLOSE_WAIT, vm.ELM_MWND_CLOSE_NOWAIT:
		// Rust: 窗口已关时 CLOSE 是严格 no-op（不推进消息块/不清除挂起状态）。
		if !m.open {
			return vm.IntValue(0), true
		}
		m.open = false
		wait := (op == vm.ELM_MWND_CLOSE || op == vm.ELM_MWND_CLOSE_WAIT) && m.closeAnimeTime > 0
		r.beginMwndAnim(m, false, m.closeAnimeType, m.closeAnimeTime)
		r.emitMwndEvent(MwndEvent{
			Op: op, Stage: stageIdx, Index: idx,
			AnimeType: m.closeAnimeType, AnimeTimeMS: m.closeAnimeTime, Wait: wait,
			// 时长<=0 时 Rust begin_message_window_anim 立即收尾清正文。
			CloseDone: m.closeAnimeTime <= 0,
		})
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_END_CLOSE:
		// C++ end_close 只终止关闭动画，不改变 open（与旧实现相反）。
		r.endMwndAnim(m, stage, int(idx))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_CHECK_OPEN:
		return vm.IntValue(boolToInt(m.open)), true
	case vm.ELM_MWND_SET_NAMAE, vm.ELM_MWND____OVER_FLOW_NAMAE:
		if s, ok := stringArg(args, 0); ok && s != m.nameText {
			m.nameText = s
			r.revision++
		}
		// 名字旗标展开、颜色修正与回想记录归会话文本管线。
		if r.mwndTextHook != nil {
			r.mwndTextHook(stageIdx, idx, op, args)
		}
		return vm.IntValue(0), true
	case vm.ELM_MWND_NAMAE:
		return vm.StrValue(m.nameText), true
	case vm.ELM_MWND_SET_WAKU:
		// 请求号缺省（无参）回落模板默认 waku_no；显式 -1 对主窗框同样回落、
		// 对名字框表示清空（Rust apply_mwnd_* 的两种回落语义）。
		req := int32(-1)
		hasReq := false
		if len(args) >= 1 {
			req = intArg(args, 0)
			hasReq = true
		}
		if !hasReq {
			req = r.mwndTemplateAt(int(idx)).wakuNo
		}
		r.applyWaku(m, int(idx), req)
		// 名字框：无第二参数回落模板 name_waku_no；显式负值清空模板字段。
		nameReq := int32(-1)
		hasNameReq := false
		if len(args) >= 2 {
			nameReq = intArg(args, 1)
			hasNameReq = true
		}
		if !hasNameReq {
			nameReq = r.mwndTemplateAt(int(idx)).nameWakuNo
		}
		r.applyNameWaku(m, nameReq)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_WAKU_FILE:
		if file, ok := stringArg(args, 0); ok {
			m.wakuFile = file
			r.bindWakuFile(m, file)
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_WAKU_FILE:
		// 先按当前 waku_no（缺省该 MWND 模板默认）刷新文件名，再绑定图（Rust
		// init_mwnd_waku_file_from_current_template）。
		no := m.wakuNo
		if no < 0 {
			no = r.mwndTemplateAt(int(idx)).wakuNo
		}
		if t, ok := r.wakuTemplateAt(no); ok {
			m.wakuFile = t.file
		}
		if m.wakuFile != "" {
			r.bindWakuFile(m, m.wakuFile)
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_GET_WAKU_FILE:
		return vm.StrValue(m.wakuFile), true
	case vm.ELM_MWND_SET_FILTER_FILE:
		if file, ok := stringArg(args, 0); ok {
			m.filterFile = file
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_FILTER_FILE:
		// Refresh the stored filter file from the current waku template
		// (the picture itself is drawn stretched to the window rect in
		// collect; see mwndFilterSprite).
		if t, ok := r.wakuTemplateAt(m.wakuNo); ok {
			m.filterFile = t.filterFile
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_GET_FILTER_FILE:
		return vm.StrValue(m.filterFile), true
	case vm.ELM_MWND_SET_FACE:
		setMwndFace(r, m, args)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_CLEAR_FACE:
		m.faceFile = ""
		m.faceNo = 0
		clear(m.faceList)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_LAYER:
		return scalarField(&m.object.layer, r, overload, retForm, args), true
	case vm.ELM_MWND_WORLD:
		return scalarField(&m.object.world, r, overload, retForm, args), true
	case vm.ELM_MWND_SIZE:
		if r.mwndTextHook != nil {
			r.mwndTextHook(stageIdx, idx, op, args)
		}
		size := int32(0)
		if len(args) != 0 {
			size = max(1, intArg(args, 0))
		}
		if m.mojiSize != size {
			m.mojiSize = size
			r.revision++
		}
		return vm.IntValue(0), true
	case vm.ELM_MWND_COLOR:
		if r.mwndTextHook != nil {
			r.mwndTextHook(stageIdx, idx, op, args)
		}
		var rgb [3]int32
		if len(args) >= 3 {
			rgb = [3]int32{intArg(args, 0), intArg(args, 1), intArg(args, 2)}
		}
		if m.mojiColor != rgb {
			m.mojiColor = rgb
			r.revision++
		}
		return vm.IntValue(0), true
	case vm.ELM_MWND_REP_POS:
		m.repPos = [2]int32{intArg(args, 0), intArg(args, 1)}
		if r.mwndTextHook != nil {
			r.mwndTextHook(stageIdx, idx, op, args)
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_MSGBTN:
		if len(args) == 0 {
			m.hasMsgBtn = false
		} else {
			m.msgBtn = [4]int32{intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3)}
			m.hasMsgBtn = true
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_WINDOW_POS:
		m.windowPos = [2]int32{intArg(args, 0), intArg(args, 1)}
		m.hasWindowPos = true
		m.object.x, m.object.y = m.windowPos[0], m.windowPos[1]
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_WINDOW_SIZE:
		m.windowSize = [2]int32{intArg(args, 0), intArg(args, 1)}
		m.hasWindowSize = true
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_WINDOW_MOJI_CNT:
		m.mojiCnt = [2]int32{intArg(args, 0), intArg(args, 1)}
		m.hasMojiCnt = true
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_GET_WINDOW_POS_X:
		if m.hasWindowPos {
			return vm.IntValue(int64(m.windowPos[0])), true
		}
		return vm.IntValue(int64(m.object.x)), true
	case vm.ELM_MWND_GET_WINDOW_POS_Y:
		if m.hasWindowPos {
			return vm.IntValue(int64(m.windowPos[1])), true
		}
		return vm.IntValue(int64(m.object.y)), true
	case vm.ELM_MWND_GET_WINDOW_SIZE_X:
		if m.hasWindowSize {
			return vm.IntValue(int64(m.windowSize[0])), true
		}
		w, _ := m.object.pictureSize(m.object.pattern)
		return vm.IntValue(int64(w)), true
	case vm.ELM_MWND_GET_WINDOW_SIZE_Y:
		if m.hasWindowSize {
			return vm.IntValue(int64(m.windowSize[1])), true
		}
		_, h := m.object.pictureSize(m.object.pattern)
		return vm.IntValue(int64(h)), true
	case vm.ELM_MWND_GET_WINDOW_MOJI_CNT_X:
		return vm.IntValue(int64(m.mojiCnt[0])), true
	case vm.ELM_MWND_GET_WINDOW_MOJI_CNT_Y:
		return vm.IntValue(int64(m.mojiCnt[1])), true
	case vm.ELM_MWND_INIT_WINDOW_POS:
		t := r.mwndTemplateAt(int(idx))
		m.windowPos = t.windowPos
		m.hasWindowPos = true
		m.object.x, m.object.y = t.windowPos[0], t.windowPos[1]
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_WINDOW_SIZE:
		t := r.mwndTemplateAt(int(idx))
		m.windowSize = t.windowSize
		m.hasWindowSize = true
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_WINDOW_MOJI_CNT:
		t := r.mwndTemplateAt(int(idx))
		m.mojiCnt = t.mojiCnt
		m.hasMojiCnt = true
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_OPEN_ANIME_TYPE:
		m.openAnimeType = r.mwndTemplateAt(int(idx)).openAnimeType
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_OPEN_ANIME_TIME:
		m.openAnimeTime = r.mwndTemplateAt(int(idx)).openAnimeTime
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_CLOSE_ANIME_TYPE:
		m.closeAnimeType = r.mwndTemplateAt(int(idx)).closeAnimeType
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_INIT_CLOSE_ANIME_TIME:
		m.closeAnimeTime = r.mwndTemplateAt(int(idx)).closeAnimeTime
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_OPEN_ANIME_TYPE:
		m.openAnimeType = intArg(args, 0)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_OPEN_ANIME_TIME:
		m.openAnimeTime = intArg(args, 0)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_CLOSE_ANIME_TYPE:
		m.closeAnimeType = intArg(args, 0)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_SET_CLOSE_ANIME_TIME:
		m.closeAnimeTime = intArg(args, 0)
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_MWND_GET_OPEN_ANIME_TYPE:
		return vm.IntValue(int64(m.openAnimeType)), true
	case vm.ELM_MWND_GET_OPEN_ANIME_TIME:
		return vm.IntValue(int64(m.openAnimeTime)), true
	case vm.ELM_MWND_GET_CLOSE_ANIME_TYPE:
		return vm.IntValue(int64(m.closeAnimeType)), true
	case vm.ELM_MWND_GET_CLOSE_ANIME_TIME:
		return vm.IntValue(int64(m.closeAnimeTime)), true
	case vm.ELM_MWND_GET_DEFAULT_OPEN_ANIME_TYPE:
		return vm.IntValue(int64(r.mwndTemplateAt(int(idx)).openAnimeType)), true
	case vm.ELM_MWND_GET_DEFAULT_OPEN_ANIME_TIME:
		return vm.IntValue(int64(r.mwndTemplateAt(int(idx)).openAnimeTime)), true
	case vm.ELM_MWND_GET_DEFAULT_CLOSE_ANIME_TYPE:
		return vm.IntValue(int64(r.mwndTemplateAt(int(idx)).closeAnimeType)), true
	case vm.ELM_MWND_GET_DEFAULT_CLOSE_ANIME_TIME:
		return vm.IntValue(int64(r.mwndTemplateAt(int(idx)).closeAnimeTime)), true
	case vm.ELM_MWND_NEXT_MSG:
		m.mojiSize, m.mojiColor, m.repPos = 0, [3]int32{}, [2]int32{}
		// Rust mwnd_begin_next_message_page：翻页时 msgbtn 随当前页快照一起
		// 清空（msgbtn 属于"本页"状态）。残留会让下一段正文继续套用上一页
		// 的消息按钮颜色/命中区。
		if m.hasMsgBtn {
			m.msgBtn = [4]int32{}
			m.hasMsgBtn = false
			r.revision++
		}
		if r.mwndTextHook != nil {
			r.mwndTextHook(stageIdx, idx, op, args)
		}
		return vm.IntValue(0), true
	case vm.ELM_MWND_MSG_BLOCK, vm.ELM_MWND_MSG_PP_BLOCK,
		vm.ELM_MWND_CLEAR, vm.ELM_MWND____NOVEL_CLEAR,
		vm.ELM_MWND_PRINT, vm.ELM_MWND____OVER_FLOW_PRINT,
		vm.ELM_MWND_NL, vm.ELM_MWND_NLI, vm.ELM_MWND_INDENT, vm.ELM_MWND_CLEAR_INDENT,
		vm.ELM_MWND_WAIT_MSG, vm.ELM_MWND_PP, vm.ELM_MWND_R, vm.ELM_MWND_PAGE,
		vm.ELM_MWND_MULTI_MSG, vm.ELM_MWND_RUBY,
		vm.ELM_MWND_START_SLIDE_MSG, vm.ELM_MWND____SLIDE_MSG, vm.ELM_MWND_END_SLIDE_MSG,
		vm.ELM_MWND_SEL, vm.ELM_MWND_SEL_CANCEL, vm.ELM_MWND_SELMSG, vm.ELM_MWND_SELMSG_CANCEL,
		vm.ELM_MWND_KOE, vm.ELM_MWND_EXKOE,
		vm.ELM_MWND_KOE_PLAY_WAIT, vm.ELM_MWND_EXKOE_PLAY_WAIT,
		vm.ELM_MWND_KOE_PLAY_WAIT_KEY, vm.ELM_MWND_EXKOE_PLAY_WAIT_KEY:
		// 文本/语音/选择正文走 session 消息管线：有钩子时把整条调用
		// 转交会话（PRINT/NL/RUBY/SEL/KOE/WAIT_MSG 的真实语义在那）
		// 令牌，绝不能在这里静默吞掉——吞掉就是丢对白、丢选择肢、
		// 丢语音触发（曾实际发生的缺口）。无钩子（独立单测）时退化为
		// 只压 ok，保证舞台测试不被宿主依赖污染。
		if r.mwndTextHook != nil {
			r.mwndTextHook(stageIdx, idx, op, args)
		}
		return vm.IntValue(0), true
	}

	// 少数与 MWND 码不冲突的对象 op 委托到内嵌窗口对象（SET_SCALE 等）。
	if mwndDelegatesObjectOp(op) {
		v, handled, clear := r.dispatchObjectValue(&m.object, stageIdx, idx, op, tail, chain, overload, retForm, args)
		if clear {
			m.object = initialObject()
		}
		return v, handled
	}
	return vm.Value{}, false
}

// mwndDelegatesObjectOp 只放行数值上不与任何 ELM_MWND_* 冲突的对象 op，
// 避免把文本/语音类 MWND 调用误解释为对象标量（例如 PRINT=4==OBJECT_Y）。
func mwndDelegatesObjectOp(op int32) bool {
	switch op {
	case vm.ELM_OBJECT_SET_SCALE, vm.ELM_OBJECT_SET_ROTATE,
		vm.ELM_OBJECT_GET_TYPE, vm.ELM_OBJECT_GET_PAT_CNT,
		vm.ELM_OBJECT_SET_STRING, vm.ELM_OBJECT_GET_STRING,
		vm.ELM_OBJECT_SET_NUMBER, vm.ELM_OBJECT_GET_NUMBER,
		vm.ELM_OBJECT_CREATE_NUMBER,
		vm.ELM_OBJECT_SET_BUTTON, vm.ELM_OBJECT_CLEAR_BUTTON,
		vm.ELM_OBJECT_SET_BUTTON_GROUP,
		vm.ELM_OBJECT_SET_BUTTON_STATE_NORMAL, vm.ELM_OBJECT_SET_BUTTON_STATE_SELECT,
		vm.ELM_OBJECT_SET_BUTTON_STATE_DISABLE, vm.ELM_OBJECT_GET_BUTTON_STATE,
		vm.ELM_OBJECT_GET_BUTTON_NO, vm.ELM_OBJECT_GET_BUTTON_HIT_STATE,
		vm.ELM_OBJECT_GET_BUTTON_REAL_STATE,
		vm.ELM_OBJECT_SET_BUTTON_PUSHKEEP, vm.ELM_OBJECT_GET_BUTTON_PUSHKEEP,
		vm.ELM_OBJECT_SET_BUTTON_ALPHA_TEST, vm.ELM_OBJECT_GET_BUTTON_ALPHA_TEST,
		vm.ELM_OBJECT_CLEAR_BUTTON_CALL:
		return true
	}
	return false
}

// setMwndFace 对应 Rust SET_FACE：文件名取第一个字符串参，face 号取第一个整数参。
func setMwndFace(r *Runtime, m *mwnd, args []vm.Value) {
	file := ""
	var no int32
	foundInt := false
	for _, a := range args {
		if file == "" {
			if s, ok := a.AsStr(); ok {
				file = s
			}
		}
		if !foundInt {
			if n, ok := a.AsI64(); ok {
				no = int32(n)
				foundInt = true
			}
		}
	}
	m.faceFile = file
	m.faceNo = no
	if no < 0 {
		return
	}
	growEmbedded(&m.faceList, int(no)+1)
	if m.faceList[no] == nil {
		face := initialObject()
		m.faceList[no] = &face
	}
	// Rust 人脸对象以 disp=1,x=y=0 创建（waku 模板位移未建模，见报告）。
	r.createPicture(m.faceList[no], file, 1, []vm.Value{vm.StrValue(file), vm.IntValue(1)})
}

// --- BTNSELITEM ---

type btnselItem struct {
	objects   []*object // 脚本通过 OBJECT[m] 操作的内嵌列表
	generated []*object // SELBTN 生成的对象（base/filter/text，按 Rust 固定槽位序）
	strict    bool
	text      string

	// SELBTN 项渲染状态（Rust BtnSelItemState 的渲染子集）：
	// 父级位移 = pos + animOffset + repX/repY；透明度 = animTR * patTR；
	// 文字对象用绝对坐标（核心 TextRun 路径不经过舞台父级仿射）。
	itemType    int32
	color       int32
	pos         [2]int32
	size        [2]int32
	visible     bool
	selected    bool
	actionNo    int32
	buttonState int32
	animOffset  [2]int32
	animTR      int32
	patTR       int32
	repX, repY  int32
	textLocal   [2]int32
}

func (r *Runtime) ensureBtnsel(stage, idx int) *btnselItem {
	list := r.btnsels[stage]
	for len(list) <= idx {
		list = append(list, nil)
	}
	if list[idx] == nil {
		list[idx] = &btnselItem{}
	}
	r.btnsels[stage] = list
	return list[idx]
}

func (r *Runtime) resizeBtnsels(stage int, count int32) {
	n := int(min(maxObjects, max(0, count)))
	list := r.btnsels[stage]
	for len(list) < n {
		list = append(list, nil)
	}
	clear(list[n:])
	r.btnsels[stage] = list[:n]
}

func (r *Runtime) dispatchBtnselList(stage int, op int32, args []vm.Value) (vm.Value, bool) {
	switch op {
	case vm.ELM_OBJECTLIST_GET_SIZE:
		return vm.IntValue(int64(len(r.btnsels[stage]))), true
	case vm.ELM_OBJECTLIST_RESIZE, vm.ELM_BTNSELITEMLIST_ALLOC:
		r.resizeBtnsels(stage, intArg(args, 0))
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_BTNSELITEMLIST_FREE:
		r.btnsels[stage] = nil
		r.revision++
		return vm.IntValue(0), true
	}
	return vm.Value{}, false
}

// dispatchBtnselItem：Rust 忽略选择码本身、直接按内嵌对象尾形分派
// （典型链为 BTNSELITEM[n].OBJECT[m].<op>）。无文本 op 码存在于
// ELM_BTNSELITEM_* 中（仅 OBJECT=0），文本由 SELBTN 生成路径维护。
func (r *Runtime) dispatchBtnselItem(stageIdx, idx, op int32, tail, chain []int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	_ = op
	if idx < 0 || idx >= maxObjects {
		return objectDefault(retForm), true
	}
	item := r.ensureBtnsel(int(stageIdx), int(idx))
	return r.dispatchEmbedded(&item.objects, &item.strict, stageIdx, tail, chain, overload, retForm, args)
}

// --- QUAKE ---

const maxQuakes = 256

type quakeState struct {
	active     bool
	qtype      int32
	timeMS     int32
	cnt        int32
	endCnt     int32
	power      int32
	vec        int32
	centerX    int32
	centerY    int32
	beginOrder int32
	endOrder   int32
	beginLayer int32
	endLayer   int32
	// curTime/ending/endCur/endTotal 与 session 侧 SCREEN 震屏同口径
	// （Rust ScreenQuakeState 同一状态机，START 清零、END 进渐出）。
	curTime  int32
	ending   bool
	endCur   int32
	endTotal int32
}

func (q *quakeState) reinit() {
	*q = quakeState{qtype: -1}
}

func (q *quakeState) checkValue() int32 {
	if q.qtype < 0 {
		return 0
	}
	if q.ending {
		return 2
	}
	return 1
}

func (r *Runtime) ensureQuake(stage, idx int) *quakeState {
	if idx < 0 || idx >= maxQuakes {
		return nil
	}
	list := r.quakes[stage]
	for len(list) <= idx {
		list = append(list, nil)
	}
	if list[idx] == nil {
		list[idx] = &quakeState{qtype: -1}
	}
	r.quakes[stage] = list
	return list[idx]
}

// quakeStartOp 返回 (allRange, wait, keySkip, isStart)，与 Rust
// quake_start_kind 同口径（START_WAIT_KEY/START_ALL_WAIT_KEY 带 key_skip）。
func quakeStartOp(op int32) (allRange, wait, keySkip, isStart bool) {
	switch op {
	case vm.ELM_QUAKE_START:
		return false, false, false, true
	case vm.ELM_QUAKE_START_WAIT:
		return false, true, false, true
	case vm.ELM_QUAKE_START_WAIT_KEY:
		return false, true, true, true
	case vm.ELM_QUAKE_START_NOWAIT:
		return false, false, false, true
	case vm.ELM_QUAKE_START_ALL:
		return true, false, false, true
	case vm.ELM_QUAKE_START_ALL_WAIT:
		return true, true, false, true
	case vm.ELM_QUAKE_START_ALL_WAIT_KEY:
		return true, true, true, true
	case vm.ELM_QUAKE_START_ALL_NOWAIT:
		return true, false, false, true
	}
	return false, false, false, false
}

// dispatchQuakeItem 维护震屏状态并按 Rust wait_quake 口径登记舞台等待：
// START*_WAIT[_KEY] 与 WAIT/WAIT_KEY 经 emitStageWait 交给会话阻塞，
// END 清 active，CHECK 返回 check_value。
func (r *Runtime) dispatchQuakeItem(stageIdx, idx, op int32, retForm int64, args []vm.Value) (vm.Value, bool) {
	q := r.ensureQuake(int(stageIdx), int(idx))
	if q == nil {
		return objectDefault(retForm), true
	}
	if allRange, wait, keySkip, isStart := quakeStartOp(op); isStart {
		q.qtype = intArg(args, 0)
		q.timeMS = 1000
		if len(args) >= 2 {
			q.timeMS = intArg(args, 1)
		}
		q.cnt = intArg(args, 2)
		q.endCnt = intArg(args, 3)
		if allRange {
			q.beginOrder = minInt32
			q.endOrder = maxInt32
		} else {
			q.beginOrder = 0
			q.endOrder = 0
		}
		if len(args) >= 6 {
			q.beginOrder = intArg(args, 4)
			q.endOrder = intArg(args, 5)
		}
		// 最后一个列表参为 (power, vec|centerX, centerY?)（Rust last_script_list_arg）。
		for i := len(args) - 1; i >= 0; i-- {
			if list, ok := args[i].AsList(); ok {
				if len(list) > 0 {
					if n, ok := list[0].AsI64(); ok {
						q.power = int32(n)
					}
				}
				if q.qtype == 2 {
					q.vec = 0
					if len(list) > 1 {
						if n, ok := list[1].AsI64(); ok {
							q.centerX = int32(n)
						}
					}
					if len(list) > 2 {
						if n, ok := list[2].AsI64(); ok {
							q.centerY = int32(n)
						}
					}
				} else {
					q.centerX = 0
					q.centerY = 0
					if len(list) > 1 {
						if n, ok := list[1].AsI64(); ok {
							q.vec = int32(n)
						}
					}
				}
				break
			}
		}
		// start_kind：清零计时；非法类型/时间直接 reinit（Rust 同序）。
		q.curTime, q.endCur, q.endTotal, q.ending = 0, 0, 0, false
		if q.timeMS <= 0 || q.qtype < 0 || q.qtype > 3 {
			q.reinit()
		} else {
			q.active = true
		}
		if wait {
			r.emitStageWait(StageWaitRequest{
				Kind: StageWaitQuake, Stage: stageIdx, Index: idx,
				KeySkip: keySkip, PushZero: true,
			})
		}
		r.revision++
		return vm.IntValue(0), true
	}
	switch op {
	case vm.ELM_QUAKE_END:
		// end_ms：0 立即重置；否则进渐出（ending 淡出后由 tick 收尾）。
		ms := intArg(args, 0)
		if ms == 0 {
			q.reinit()
		} else if q.qtype >= 0 {
			q.ending = true
			q.endCur = 0
			q.endTotal = ms
		}
		r.revision++
		return vm.IntValue(0), true
	case vm.ELM_QUAKE_WAIT:
		r.emitStageWait(StageWaitRequest{
			Kind: StageWaitQuake, Stage: stageIdx, Index: idx, PushZero: true,
		})
		return vm.IntValue(0), true
	case vm.ELM_QUAKE_WAIT_KEY:
		r.emitStageWait(StageWaitRequest{
			Kind: StageWaitQuake, Stage: stageIdx, Index: idx,
			KeySkip: true, PushZero: true,
		})
		return vm.IntValue(0), true
	case vm.ELM_QUAKE_CHECK:
		return vm.IntValue(int64(q.checkValue())), true
	}
	return vm.Value{}, false
}

const (
	minInt32 = -1 << 31
	maxInt32 = 1<<31 - 1
)
