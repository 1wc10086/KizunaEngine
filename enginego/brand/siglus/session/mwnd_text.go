// SPDX-License-Identifier: MPL-2.0

package session

// MWND 文本状态与消息管线（对应 Rust ui.rs 的 MwndRuntime 消息路径）。
//
// 舞台层只拥有窗口几何与对象树，文本真值归会话：每扇 MWND 一份
// mwndTextState（正文/名字/注音/滑入/逐字揭示），GLOBAL.PRINT 与
// MWND.PRINT 都经 appendMessageText 路由到当前窗，保证两条脚本写法
// 语义一致。全局 s.text/s.speaker 始终是当前窗的镜像，供 Flutter 兜底
// 消息框与存档头使用；TextRuns 则按窗布局（见 textruns.go）。
//
// 逐字揭示镜像 Rust update_message_reveal：每加一块文本重置计时基点
// （reveal_base=已见字数，reveal_start=now），每帧按 message_speed_ms
// （SCRIPT 消息速度优先，否则 SYSCOM GET_MESSAGE_SPEED，单位毫秒/字）
// 推进可见字数；nowait 或速度<=0 时整句可见。

import (
	"strings"
	"time"
	"unicode/utf8"

	"kizuna/enginego/brand/siglus/vm"
)

// rubySeg 是一段已完成注音：正文 rune 区间 [start,end) 上方的小字。
type rubySeg struct {
	text       string
	start, end int // rune 下标（含 \n 与缩进空格），用于折行定位
	revealAt   int // 收尾时已揭示的非换行 rune 数（Rust reveal_index 口径）
}

// mwndTextState 是单扇消息窗的文本真值。
type mwndTextState struct {
	text string
	name string

	rubies    []rubySeg
	rubyPend  string // RUBY(text) 挂起的注音，下一段正文结束后由 RUBY() 收尾
	rubyStart int    // 挂起时正文 rune 长度（注音起点）
	hasRuby   bool

	sizeOverride  int32 // GLOBAL.SIZE（0=用窗口 mojiSize）
	colorOverride [3]int32
	hasColor      bool
	repPos        [2]int32
	styles        []mwndStyleSpan
	readStock     []pendingReadFlag

	// 名字颜色（Rust resolve_gameexe_namae 的 chara_* 继承结果）：
	// -1 = 未指定，名字行回落窗口模板/渲染默认色。
	nameMojiIdx   int32
	nameShadowIdx int32
	nameFuchiIdx  int32

	slideEnabled bool
	slideTimeMS  int64
	slideStart   time.Time

	revealBase int // 计时基点时的可见字数（不含 \n 的 rune 数）
	revealLen  int // 当前可见字数（不含 \n）
	revealAt   time.Time

	// revealWait 是独立消息揭示等待（见 reveal_wait.go）：区分"只等逐字"
	// （WAIT_MSG/CD_TEXT/PRINT）与"逐字后等实际按键"（PP/R/PAGE）。
	revealWait revealWait
	// multiMsg 对应 Rust m.multi_msg：MWND.MULTI_MSG 期间 PRINT 不进揭示等待。
	multiMsg        bool
	msgBlockStarted bool
}

func mwndTextKey(stage, idx int32) int64 { return int64(stage)<<32 | int64(uint32(idx)) }

// mwndExcallStageFlag 为 EXCALL 独立舞台的窗口状态键加命名空间（对照 Rust
// current_stage_form_id 的 normal ^ EXCALL_LOCAL_NS_XOR）：主窗用原始
// stageIdx，显式 EXCALL.MWND 窗用 stageIdx|flag，避免文本互相污染。
const mwndExcallStageFlag int32 = 1 << 24

// excallMwndTextKey 返回 EXCALL 窗在 mwndTexts 里的键。
func excallMwndTextKey(stageIdx, idx int32) int64 {
	return mwndTextKey(stageIdx|mwndExcallStageFlag, idx)
}

// mwndWindowKey 按目标形态返回窗键（excall=true 为 EXCALL 独立舞台）。
func mwndWindowKey(excall bool, stageIdx, idx int32) int64 {
	if excall {
		return excallMwndTextKey(stageIdx, idx)
	}
	return mwndTextKey(stageIdx, idx)
}

func (h *hostBridge) releaseExcallMwndText() {
	for key, state := range h.forms.mwndTexts {
		if int32(key>>32)&mwndExcallStageFlag == 0 {
			continue
		}
		if h.waitMwnd == state {
			h.releaseRevealWait()
		}
		delete(h.forms.mwndTexts, key)
	}
	h.textRev++
}

// currentMwndStageIdx 返回当前消息窗 (stage,idx)：SET_MWND 维护的 curMwnd*，
// 未设置时回落模板默认窗（front 阶段与 defaultMwndNo）。
func (h *hostBridge) currentMwndStageIdx() (int32, int32) {
	stage := int32(h.forms.curMwndStage)
	if h.forms.curMwndNo < 0 {
		return 1, h.forms.defaultMwndNo
	}
	return stage, int32(h.forms.curMwndNo)
}

// mwndTextStateForKey 按完整键取窗状态（不存在则建）。
func (h *hostBridge) mwndTextStateForKey(key int64) *mwndTextState {
	if h.forms.mwndTexts == nil {
		h.forms.mwndTexts = make(map[int64]*mwndTextState, 4)
	}
	st, ok := h.forms.mwndTexts[key]
	if !ok {
		st = &mwndTextState{nameMojiIdx: -1, nameShadowIdx: -1, nameFuchiIdx: -1}
		h.forms.mwndTexts[key] = st
	}
	return st
}

func (h *hostBridge) mwndTextStateFor(stage, idx int32) *mwndTextState {
	return h.mwndTextStateForKey(mwndTextKey(stage, idx))
}

// mwndTextStateForTarget 返回显式 MWND 目标窗状态（excall=true 为 EXCALL 独立舞台）。
func (h *hostBridge) mwndTextStateForTarget(excall bool, stageIdx, idx int32) *mwndTextState {
	return h.mwndTextStateForKey(mwndWindowKey(excall, stageIdx, idx))
}

// mwndTargetIsMainCurrent 报告该目标是否是主舞台当前窗：只有它才镜像
// s.text/s.speaker 并写自动存档摘要；显式非主窗（EXCALL）一律不镜像。
func (h *hostBridge) mwndTargetIsMainCurrent(excall bool, stageIdx, idx int32) bool {
	if excall {
		return false
	}
	curStage, curIdx := h.currentMwndStageIdx()
	return stageIdx == curStage && idx == curIdx
}

// mwndStateIsMainCurrent 按指针身份判断某窗状态是否是主舞台当前窗。
func (h *hostBridge) mwndStateIsMainCurrent(st *mwndTextState) bool {
	return st != nil && st == h.currentMwndText()
}

// mwndRevealKey 汇总所有窗的可见字数，供 TextRuns 缓存失效判定。
func (h *hostBridge) mwndRevealKey() int {
	n := 0
	for _, st := range h.forms.mwndTexts {
		if st != nil {
			n += st.revealLen
		}
	}
	return n
}

func (h *hostBridge) currentMwndText() *mwndTextState {
	stage, idx := h.currentMwndStageIdx()
	return h.mwndTextStateFor(stage, idx)
}

// textRuneCount 不含换行的 rune 数（揭示计数口径与 Rust glyph 数一致）。
func textRuneCount(s string) int {
	n := 0
	for _, r := range s {
		if r != '\n' && r != '\a' && r != '\r' {
			n++
		}
	}
	return n
}

// revealedPrefix 取前 reveal 个非换行 rune（换行随行携带）。
func revealedPrefix(s string, reveal int) string {
	if reveal < 0 {
		reveal = 0
	}
	var b strings.Builder
	b.Grow(len(s))
	seen := 0
	for _, r := range s {
		if r != '\n' && r != '\a' && r != '\r' {
			if seen >= reveal {
				break
			}
			seen++
		}
		b.WriteRune(r)
	}
	return b.String()
}

// messageSpeedMS 返回毫秒/字；0 表示整句显示（nowait 或速度<=0，Rust 的 None）。
func (h *hostBridge) messageSpeedMS() int64 {
	if h.script.msgNowait || h.cfgGetInt(vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT, 0) != 0 {
		return 0
	}
	speed := h.script.msgSpeed
	if speed < 0 {
		speed = h.cfgGetInt(vm.ELM_SYSCOM_GET_MESSAGE_SPEED, 20)
	}
	if speed <= 0 {
		return 0
	}
	return speed
}

// updateReveal 按当前时钟推进当前窗的揭示字数（TickFrame 每帧调用）。
// 揭示打满后结算独立消息等待：只等逐字的等待在此自动解除，PP/R/PAGE 升级为
// 按键等待（见 reveal_wait.go）。
//
// 显式非主窗（EXCALL 独立舞台）持有自己的揭示时钟与等待：只要该窗还在揭示
// （revealAt 非零）或仍有揭示等待就推进，避免异步文本/后台窗永远停在首字。
func (h *hostBridge) updateReveal(now time.Time) {
	cur := h.currentMwndText()
	h.updateRevealState(cur, now)
	h.settleRevealWait(cur)
	for _, st := range h.forms.mwndTexts {
		if st == nil || st == cur {
			continue
		}
		if st.revealAt.IsZero() && st.revealWait.phase != revealWaitReveal {
			continue
		}
		h.updateRevealState(st, now)
		h.settleRevealWait(st)
	}
}

func (h *hostBridge) updateRevealState(st *mwndTextState, now time.Time) {
	total := textRuneCount(st.text)
	if total == 0 {
		st.revealLen, st.revealBase = 0, 0
		// Rust update_message_reveal：空文本时 reveal_start=None（计时停止）。
		st.revealAt = time.Time{}
		return
	}
	perChar := h.messageSpeedMS()
	if perChar == 0 {
		// nowait / 速度<=0：整句立即可见，计时器关闭（Rust reveal_start=None）。
		st.revealLen = total
		st.revealBase = total
		st.revealAt = time.Time{}
		return
	}
	if st.revealAt.IsZero() {
		// Rust：reveal_start 为 None 时保持当前可见字数，不自动全显。
		// Go 的 revealAll 已把 revealLen 置为 total，这里维持现状即可。
		return
	}
	elapsed := now.Sub(st.revealAt).Milliseconds()
	visible := st.revealBase + int(elapsed/perChar)
	if visible > total {
		visible = total
	}
	if visible > st.revealLen {
		st.revealLen = visible
	}
	if st.revealLen >= total {
		// Rust：可见字数打满后 reveal_base=total、reveal_start=None，
		// 否则旧计时基点会让后续 NL 追加立刻"跳显"。
		st.revealBase = total
		st.revealAt = time.Time{}
	}
}

func (st *mwndTextState) revealAll() {
	st.revealLen = textRuneCount(st.text)
	st.revealBase = st.revealLen
	st.revealAt = time.Time{}
}

// appendMessageText 把一块文本追加到当前主窗（并镜像 s.text 与回想缓冲）。
// resetReveal=false 时不重置揭示计时（NL 用，Rust append_linebreak 同序）。
func (h *hostBridge) appendMessageText(text string) {
	stage, idx := h.currentMwndStageIdx()
	h.printMwndText(false, stage, idx, text)
}

func (h *hostBridge) appendMessageTextMode(text string, resetReveal bool) {
	h.appendMessageTextTo(h.currentMwndText(), text, resetReveal, true)
}

// CD_TEXT and PRINT implicitly open the destination window, like
// start_mwnd_auto_message in siglus_rs. Opening starts the configured
// animation without replacing the print's own reveal wait. Name, indent
// and newline commands do not open a window by themselves.
func (h *hostBridge) printMwndText(excall bool, stageIdx, idx int32, text string) *mwndTextState {
	if text == "" {
		return nil
	}
	text = h.expandNameFlags(text)
	if text == "" {
		return nil
	}
	st := h.mwndTextStateForTarget(excall, stageIdx, idx)
	h.appendMessageTextTo(st, text, true, h.mwndTargetIsMainCurrent(excall, stageIdx, idx))
	rt := h.s.stage
	if excall {
		rt = h.s.excall
	}
	if rt != nil && !rt.MwndIsOpen(stageIdx, idx) {
		rt.DispatchMwndDirect(stageIdx, idx, vm.ELM_MWND_OPEN_NOWAIT, nil)
	}
	return st
}

// appendMessageTextTo 追加到指定窗。mirror=false 用于显式非主窗（EXCALL）：
// 非当前主窗仅更新本窗；EXCALL 文本不能替换可恢复的正文存档点。
type mwndStyleSpan struct {
	start                  int // UTF-8 byte offset in the accumulated message
	size                   int32
	repPos                 [2]int32
	color, shadow, outline uint32 // zero uses the window's default
}

func (st *mwndTextState) setStyle(op int32, args []vm.Value) {
	switch op {
	case vm.ELM_MWND_SIZE:
		st.sizeOverride = 0
		if len(args) > 0 {
			if size, ok := args[0].AsI64(); ok {
				st.sizeOverride = int32(clampInt64(size, 1, 4096))
			}
		}
	case vm.ELM_MWND_COLOR:
		st.hasColor = len(args) > 0
		if len(args) >= 3 {
			st.colorOverride = [3]int32{int32(intArg(args, 0)), int32(intArg(args, 1)), int32(intArg(args, 2))}
		}
	}
}

func (h *hostBridge) appendMessageTextTo(st *mwndTextState, text string, resetReveal, mirror bool) {
	if text == "" {
		return
	}
	if resetReveal {
		if mirror {
			st.msgBlockStarted = h.startMwndMsgBlockIfNeeded(st.msgBlockStarted)
			h.s.appendCurrentSaveMessage(text)
		}
		// 先按旧基点结清已见字数，再从当前块起重新计时（Rust append_message）。
		h.updateRevealState(st, time.Now())
		st.revealBase = st.revealLen
		st.revealAt = time.Now()
	}
	style := mwndStyleSpan{start: len(st.text), size: st.sizeOverride, repPos: st.repPos}
	if h.s != nil && h.s.nativeConfig.MessageChrcolorFlag {
		// NAMAE controls the body as well as the name line. Sample the
		// colours here: a subsequent speaker must leave existing glyphs intact.
		style.color = h.colorFromTable(st.nameMojiIdx, 0)
		style.shadow = h.colorFromTable(st.nameShadowIdx, 0)
		style.outline = h.colorFromTable(st.nameFuchiIdx, 0)
	}
	if st.hasColor {
		style.color = 0xFF000000 |
			uint32(clampInt64(int64(st.colorOverride[0]), 0, 255))<<16 |
			uint32(clampInt64(int64(st.colorOverride[1]), 0, 255))<<8 |
			uint32(clampInt64(int64(st.colorOverride[2]), 0, 255))
	}
	// SIZE/COLOR are sampled when glyphs are appended. Restoring the style
	// for subsequent text must never restyle text already on this page.
	if n := len(st.styles); n > 0 {
		prev := st.styles[n-1]
		prev.start = style.start
		if prev != style {
			st.styles = append(st.styles, style)
		}
	} else if style != (mwndStyleSpan{start: style.start}) {
		st.styles = append(st.styles, style)
	}
	st.text += text
	if st.slideEnabled {
		st.slideStart = time.Now()
	}
	if mirror {
		h.s.text = st.text
		h.messageVisible = true
		h.forms.backlogPending.text += strings.ReplaceAll(text, "\a", "\n")
		if h.forms.backlogPending.speaker == "" {
			h.forms.backlogPending.speaker = st.name
		}
	}
	h.textRev++
}

// clearCurrentMwndText 清当前主窗正文与名字（GLOBAL.CLEAR / R·PAGE 推进后）。
func (h *hostBridge) clearCurrentMwndText() {
	h.clearMwndTextState(h.currentMwndText(), true)
}

// clearMwndTextState 清指定窗。mirror 只对主舞台当前窗成立：同步
// s.text/s.speaker；显式非主窗只清自己的状态。
func (h *hostBridge) clearMwndTextState(st *mwndTextState, mirror bool) {
	h.commitWindowReadFlags(st)
	st.text, st.name = "", ""
	st.styles = st.styles[:0]
	st.rubies = st.rubies[:0]
	st.hasRuby, st.rubyPend = false, ""
	// Rust clear_mwnd_message_block_now 一并清 chara_*（名字色随名字一起失效）。
	st.nameMojiIdx, st.nameShadowIdx, st.nameFuchiIdx = -1, -1, -1
	st.revealAll()
	// 清窗边界同时结束本窗揭示等待并退出多块拼接（Rust mark_mwnd_clear_ready）。
	st.revealWait.finish()
	st.multiMsg = false
	st.msgBlockStarted = false
	if mirror {
		h.resetAsyncMsgModeOnce()
		h.s.text, h.s.speaker = "", ""
	}
	h.textRev++
}

// clearMwndTextAt 清掉指定窗的正文/名字（Rust 关闭动画收尾时的 clear_message +
// clear_name）。只清正文/名字/注音与揭示计时，不动字号/颜色/滑入等页面样式，
// 与 Rust clear_message 的字段集一致。excall 选择独立命名空间；只有主窗当前
// 窗需要同步 s.text/s.speaker 镜像。
func (h *hostBridge) clearMwndTextAt(excall bool, stage, idx int32) {
	st := h.mwndTextStateForTarget(excall, stage, idx)
	h.commitWindowReadFlags(st)
	st.text, st.name = "", ""
	st.styles = st.styles[:0]
	st.rubies = st.rubies[:0]
	st.hasRuby, st.rubyPend = false, ""
	st.revealAll()
	st.msgBlockStarted = false
	st.revealWait.finish()
	if h.waitMwnd == st {
		h.releaseRevealWait()
	}
	if h.mwndTargetIsMainCurrent(excall, stage, idx) {
		h.s.text, h.s.speaker = "", ""
	}
	h.textRev++
}

// syncGlobalTextFromMwnd 外部直写 s.text/s.speaker（读档恢复等）与当前窗不一致时收养。
func (h *hostBridge) syncGlobalTextFromMwnd() {
	st := h.currentMwndText()
	if h.s.text != st.text {
		st.text = h.s.text
		st.styles = st.styles[:0]
		st.rubies = st.rubies[:0]
		st.hasRuby, st.rubyPend = false, ""
		st.revealAll()
		h.textRev++
	}
	if h.s.speaker != st.name {
		st.name = h.s.speaker
	}
}

// resolveNamaeName 复刻 Rust resolve_gameexe_namae + expand_name_flags 的顺序：
// 先按**原始名**查 Gameexe 的 NAMAE= 表（命中则改用显示名），再展开 ＊/％ 名字旗。
// 返回展开后的显示名与命中模板（未命中 ok=false，颜色字段全 -1）。
func (h *hostBridge) resolveNamaeName(raw string) (string, namaeTemplate, bool) {
	tmpl, ok := namaeTemplate{}, false
	if h != nil && h.s != nil && h.s.gameexe != nil {
		tmpl, ok = findNamaeTemplate(h.s.gameexe, raw)
	}
	src := raw
	if ok {
		src = tmpl.display
	}
	return h.expandNameFlags(src), tmpl, ok
}

// applyNamaeColors 复刻 Rust 的名字颜色继承：命中 NAMAE= 时 chara_* 未指定
// （-1）回落 mwnd_render 全局色；未命中则名字色交给窗口模板/渲染默认（保持 -1）。
func (h *hostBridge) applyNamaeColors(st *mwndTextState, tmpl namaeTemplate, ok bool) {
	if !ok {
		st.nameMojiIdx, st.nameShadowIdx, st.nameFuchiIdx = -1, -1, -1
		return
	}
	st.nameMojiIdx = tmpl.textColor
	if st.nameMojiIdx < 0 {
		st.nameMojiIdx = h.forms.mwndRenderMojiIdx
	}
	st.nameShadowIdx = tmpl.shadowColor
	if st.nameShadowIdx < 0 {
		st.nameShadowIdx = h.forms.mwndRenderShadowIdx
	}
	st.nameFuchiIdx = tmpl.outlineColor
	if st.nameFuchiIdx < 0 {
		st.nameFuchiIdx = h.forms.mwndRenderFuchiIdx
	}
}

// setMwndName 设置当前主窗名字并镜像 speaker。Rust cd_name_current_mwnd /
// MwndOpKind::SetName 只在 name_text 为空时生效（同一页只认第一个名字）。
func (h *hostBridge) setMwndName(raw string) {
	h.setMwndNameTo(h.currentMwndText(), raw, true)
}

// setMwndNameTo 设置指定窗名字。mirror=false 用于显式非主窗（EXCALL）：只写
// 本窗名字与颜色，不镜像 s.speaker。
func (h *hostBridge) setMwndNameTo(st *mwndTextState, raw string, mirror bool) {
	if st.name != "" {
		return
	}
	name, tmpl, ok := h.resolveNamaeName(raw)
	st.name = name
	if mirror {
		h.s.speaker = name
		st.msgBlockStarted = h.startMwndMsgBlockIfNeeded(st.msgBlockStarted)
		h.flushBacklogLine()
		if h.forms.backlogPending.speaker == "" {
			h.forms.backlogPending.speaker = name
		}
	}
	h.applyNamaeColors(st, tmpl, ok)
	h.textRev++
}

// --- vm.MwndTextHost（可选接口） ---------------------------------------------

func (h *hostBridge) CurrentMwndTextIndex() int32 {
	_, idx := h.currentMwndStageIdx()
	return idx
}

func (h *hostBridge) SetMessageToMwnd(idx int32, text string) {
	// Without an explicit SET_MWND, the default message window is on FRONT.
	// Use the same stage for writing and presenting its text and reveal state.
	stage, curIdx := h.currentMwndStageIdx()
	st := h.printMwndText(false, stage, idx, text)
	h.readFlagWindow = st
	if st != nil && idx == curIdx {
		h.beginRevealOnlyWaitIfNeededFor(st)
	}
}

func (h *hostBridge) SetNameToMwnd(idx int32, name string) {
	stage, curIdx := h.currentMwndStageIdx()
	h.setMwndNameTo(h.mwndTextStateFor(stage, idx), name, idx == curIdx)
}

// --- MWND 文本类调用桥 ---------------------------------------------------------

// mwndTextDispatch 处理舞台 MWND 链上的文本类调用。excall 标记该链来自
// EXCALL 独立舞台（显式 EXCALL.MWND.*）：文本落在本舞台命名空间，不镜像
// s.text/s.speaker/自动存档摘要；裸 GLOBAL 与普通 CD_TEXT 仍走主窗。
// stageIdx/idx 是舞台回调带上的窗口坐标。
func (h *hostBridge) mwndTextDispatch(excall bool, stageIdx, idx int32, op int32, args []vm.Value) {
	st := h.mwndTextStateForTarget(excall, stageIdx, idx)
	mirror := h.mwndTargetIsMainCurrent(excall, stageIdx, idx)
	switch op {
	case vm.ELM_MWND_SIZE:
		st.setStyle(op, args)
	case vm.ELM_MWND_COLOR:
		if len(args) == 1 {
			color := h.colorFromTable(int32(intArg(args, 0)), 0xFFFFFFFF)
			st.colorOverride = [3]int32{int32(color>>16) & 255, int32(color>>8) & 255, int32(color) & 255}
		}
		st.setStyle(op, args)
	case vm.ELM_MWND_REP_POS:
		st.repPos = [2]int32{int32(intArg(args, 0)), int32(intArg(args, 1))}
	case vm.ELM_MWND_MSG_BLOCK, vm.ELM_MWND_MSG_PP_BLOCK:
		if mirror {
			st.msgBlockStarted = h.startMwndMsgBlockIfNeeded(st.msgBlockStarted)
		}
	case vm.ELM_MWND_PRINT, vm.ELM_MWND____OVER_FLOW_PRINT:
		h.readFlagRequested = true
		h.readFlagWindow = st
		if printed := h.printMwndText(excall, stageIdx, idx, stringArg(args, 0)); printed != nil {
			// Rust tnm_msg_proc_print：非异步/非多块时进入"只等逐字"揭示等待。
			h.beginRevealOnlyWaitIfNeededFor(printed)
		}
	case vm.ELM_MWND_NLI:
		h.appendMessageTextTo(st, "\a", false, mirror)
	case vm.ELM_MWND_NL:
		h.appendMessageTextTo(st, "\n", false, mirror)
	case vm.ELM_MWND_RUBY:
		h.mwndRubyTo(st, args)
	case vm.ELM_MWND_INDENT:
		h.mwndIndentTo(st, args, mirror)
	case vm.ELM_MWND_CLEAR_INDENT:
		// 缩进空格已在调用点写入，清除只是关状态（见 globalIndent）。
	case vm.ELM_MWND_CLEAR, vm.ELM_MWND____NOVEL_CLEAR:
		// Rust mark_mwnd_clear_ready / apply_mwnd_novel_clear：清正文/名字/
		// 注音并封口上一句回想。舞台层曾只清 nameText 从不通知会话，旧对白
		// 会一直留在画面上。
		if mirror {
			h.flushBacklogLine()
		}
		h.clearMwndTextState(st, mirror)
	case vm.ELM_MWND_NEXT_MSG:
		// Rust mwnd_begin_next_message_page：把当前页归档并清空正文/注音与
		// 覆盖样式，保留名字与光标（光标位置 Go 未建模，按行首处理）。
		// chara_* 颜色随页面快照重置（名字文本保留，颜色回落默认）。
		if mirror {
			h.flushBacklogLine()
		}
		st.text = ""
		st.styles = st.styles[:0]
		st.rubies = st.rubies[:0]
		st.hasRuby, st.rubyPend = false, ""
		st.sizeOverride = 0
		st.repPos = [2]int32{}
		st.hasColor = false
		st.nameMojiIdx, st.nameShadowIdx, st.nameFuchiIdx = -1, -1, -1
		st.revealAll()
		st.revealWait.finish()
		st.msgBlockStarted = false
		if mirror {
			h.s.text = ""
		}
		h.textRev++
	case vm.ELM_MWND_MULTI_MSG:
		// 多块拼接：不清空正文，追加语义天然满足（见 appendMessageTextTo）。
		// multi_msg 让后续 PRINT 按参考不进入揭示等待（Rust m.multi_msg）。
		st.multiMsg = true
	case vm.ELM_MWND_SET_NAMAE, vm.ELM_MWND____OVER_FLOW_NAMAE:
		// 舞台层已把原文写进 m.nameText；这里先映射 NAMAE= 再展旗并继承颜色。
		h.setMwndNameTo(st, stringArg(args, 0), mirror)
	case vm.ELM_MWND_START_SLIDE_MSG:
		st.slideEnabled = true
		st.slideTimeMS = intArg(args, 0)
		st.slideStart = time.Now()
		h.textRev++
	case vm.ELM_MWND____SLIDE_MSG:
		st.slideEnabled = true
		if st.slideStart.IsZero() {
			st.slideStart = time.Now()
		}
		h.textRev++
	case vm.ELM_MWND_END_SLIDE_MSG:
		st.slideEnabled = false
		st.slideTimeMS = 0
		h.textRev++
	case vm.ELM_MWND_WAIT_MSG:
		// 只等逐字揭示完成，不需要按键（Rust MESSAGE_WAIT）。
		h.waitMessageAdvance(st, false, false)
	case vm.ELM_MWND_PP:
		// 揭示完成后等实际按键，不清窗（Rust MESSAGE_WAIT→MESSAGE_KEY_WAIT）。
		h.waitMessageAdvance(st, true, false)
	case vm.ELM_MWND_R, vm.ELM_MWND_PAGE:
		// 揭示完成后等实际按键，按键推进后清窗。
		h.waitMessageAdvance(st, true, true)
	case vm.ELM_MWND_SEL:
		h.startMessageSelection(vm.ELM_GLOBAL_SEL, args)
	case vm.ELM_MWND_SEL_CANCEL:
		h.startMessageSelection(vm.ELM_GLOBAL_SEL_CANCEL, args)
	case vm.ELM_MWND_SELMSG:
		h.startMessageSelection(vm.ELM_GLOBAL_SELMSG, args)
	case vm.ELM_MWND_SELMSG_CANCEL:
		h.startMessageSelection(vm.ELM_GLOBAL_SELMSG_CANCEL, args)
	case vm.ELM_MWND_KOE:
		h.voiceCommand(vm.ELM_GLOBAL_KOE, args, false)
	case vm.ELM_MWND_EXKOE:
		h.voiceCommand(vm.ELM_GLOBAL_EXKOE, args, false)
	case vm.ELM_MWND_KOE_PLAY_WAIT:
		h.voiceCommand(vm.ELM_GLOBAL_KOE_PLAY_WAIT, args, false)
	case vm.ELM_MWND_EXKOE_PLAY_WAIT:
		h.voiceCommand(vm.ELM_GLOBAL_EXKOE_PLAY_WAIT, args, false)
	case vm.ELM_MWND_KOE_PLAY_WAIT_KEY:
		h.voiceCommand(vm.ELM_GLOBAL_KOE_PLAY_WAIT_KEY, args, false)
	case vm.ELM_MWND_EXKOE_PLAY_WAIT_KEY:
		h.voiceCommand(vm.ELM_GLOBAL_EXKOE_PLAY_WAIT_KEY, args, false)
	default:
		// MSG_BLOCK/PP_BLOCK/NEXT_MSG：纯窗口同步命令，无文本副作用。
	}
}

// mwndRuby 处理当前主窗的 RUBY(text?)（GLOBAL.RUBY 走此入口）。
func (h *hostBridge) mwndRuby(args []vm.Value) {
	h.mwndRubyTo(h.currentMwndText(), args)
}

// mwndRubyTo 处理指定窗的 RUBY(text?)：有文本参挂起注音，无参收尾当前段
// （Rust 同序）。st 是目标窗（显式 EXCALL 可能是非主窗）。
func (h *hostBridge) mwndRubyTo(st *mwndTextState, args []vm.Value) {
	text, has := "", false
	for _, a := range args {
		if s, ok := a.Unwrap().AsStr(); ok {
			text, has = s, true
			break
		}
	}
	if has {
		h.finishRubySeg(st)
		st.rubyPend = h.expandNameFlags(text)
		st.rubyStart = utf8.RuneCountInString(st.text)
		st.hasRuby = true
		return
	}
	h.finishRubySeg(st)
}

func (h *hostBridge) finishRubySeg(st *mwndTextState) {
	if !st.hasRuby || st.rubyPend == "" {
		st.hasRuby, st.rubyPend = false, ""
		return
	}
	end := utf8.RuneCountInString(st.text)
	if end > st.rubyStart {
		// revealAt 用非换行 rune 数（Rust reveal_index 的口径），与 start/end
		// 的 rune 下标（含 \n）区分开，否则带换行的正文会让注音迟迟不出现。
		st.rubies = append(st.rubies, rubySeg{
			text: st.rubyPend, start: st.rubyStart, end: end,
			revealAt: textRuneCount(st.text),
		})
	}
	st.hasRuby, st.rubyPend = false, ""
	h.textRev++
}

// mwndIndent 处理当前主窗的 INDENT(n)（GLOBAL.INDENT 走此入口）。
func (h *hostBridge) mwndIndent(args []vm.Value) {
	h.mwndIndentTo(h.currentMwndText(), args, true)
}

// mwndIndentTo 处理指定窗的 INDENT(n)：在当前行首插入 n 个全角空格
// （任务口径的近似）。mirror=false 用于显式非主窗。
func (h *hostBridge) mwndIndentTo(st *mwndTextState, args []vm.Value, mirror bool) {
	n := intArg(args, 0)
	if n <= 0 {
		return
	}
	if n > 64 {
		n = 64
	}
	h.appendMessageTextTo(st, strings.Repeat("　", int(n)), true, mirror)
}

// slideOffsetX 当前滑入偏移（Rust current_slide_offset_px：(1-t)*36）。
func (st *mwndTextState) slideOffsetX(now time.Time) int32 {
	if !st.slideEnabled || st.slideStart.IsZero() {
		return 0
	}
	dur := st.slideTimeMS
	if dur <= 0 {
		return 0
	}
	elapsed := now.Sub(st.slideStart).Milliseconds()
	if elapsed >= dur {
		return 0
	}
	t := float64(elapsed) / float64(dur)
	return int32((1-t)*36 + 0.5)
}
