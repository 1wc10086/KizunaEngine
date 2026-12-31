// SPDX-License-Identifier: MPL-2.0

package session

// SYSCOM 表单（chain[0]=ELM_GLOBAL_SYSCOM=63，chain[1]=ELM_SYSCOM_* 操作码）
// 与模态 prompt 的共享契约（对应 Rust runtime/forms/syscom.rs 的 dispatch
// 与宿主侧 SyscomWarning 流程）。
//
// Prompt 契约（system.go、editbox 等其它表单批共用，不要绕过）：
//   - 发起模态一律走 beginPrompt：保存 promptState、把 promptWaiter 存入
//     forms.extra["promptWaiter"]、置 waitKind=waitModal 并请求 proc 边界。
//     发起时不压栈：VM 会把本次命令的 DelayedRetForm 挂起，等 waiter
//     在结束时压入的返回值被 materializeDelayedReturn 取走。
//   - 回答由 SubmitYesNo / SubmitPromptButton / SubmitName 只写
//     prompt.result+hasResult；真正的收尾在下一泵的 processSyscomPending
//     里调用 finishPrompt 完成（capi 的 OpSubmitYesNo 本身不泵，宿主随后的
//     Run/Frame 才推进到这里）。
//   - finishPrompt 调用 waiter.onDone(result)（若有）；onDone 是否压栈由
//     waiter 自己决定（SYSTEM 消息框在 onDone 里压、SYSCOM 内部确认只记录
//     答案不压）。无 waiter 且 prompt.returns 时由 finishPrompt 兜底压栈
//     （GLOBAL.MESSAGE_BOX 这类直接写 promptState 的路径依赖这一点）。
//
// 回答值编码：
//   - SYSTEM 消息框与 SYSCOM 警告确认的显式按钮按 Rust 编码：YES/OK=0、
//     NO=1、CANCEL=2（见 Rust messagebox_buttons 与宿主警告按钮）。
//   - 没有显式按钮的裸 prompt（defaultPromptButtons）用 boolInt 编码
//     （是=1、否=0），兼容 SubmitYesNo 的旧路径。
//   - SubmitYesNo 按 prompt 上实际的按钮表翻译 bool：找到 YES/OK 或
//     NO/CANCEL 按钮后用其 Value，否则回退 boolInt64(yes)。

import (
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

var (
	_ core.PromptDialogExposer  = (*Session)(nil)
	_ core.YesNoPrompter        = (*Session)(nil)
	_ core.PromptButtonReceiver = (*Session)(nil)
)

// promptWaiter 是挂起模态的等待者记录（存 forms.extra["promptWaiter"]）。
// kind 取 promptState.kind 的值；returns 表示脚本命令是否需要返回值；
// onDone 非空时由它负责压栈/写回等收尾动作。
type promptWaiter struct {
	kind    int
	returns bool
	onDone  func(int64)
}

// syscomReqKind 是 syscomReq.kind 的取值（内部待执行存/读档请求的种类）。
const (
	syscomReqKindSave = 1
	syscomReqKindLoad = 2
)

// syscomReq 是 SYSCOM.SAVE/LOAD 家族的待执行请求：命令时刻只登记、真正
// 落盘在 processSyscomPending 里执行（对应 Rust 的 SyscomPendingProc::Save/Load）。
// awaiting 为 true 表示正在等覆盖确认 prompt，confirmed 由 waiter 写回。
// snap 是命令时刻捕获的 SAVEPOINT 快照：执行时优先用它落盘，避免菜单场景
// 在等待确认期间重建快照、把菜单状态写进槽位（见 savepoint.go）。
type syscomReq struct {
	kind      int
	slot      uint32
	title     string
	confirmed bool
	awaiting  bool
	snap      *localSaveSnapshot
}

// syscomPendingInfo 是 syscomPending 的附属信息（警告标志与确认答案）。
// formState 只有 pending 种类与 pendingScene 两个字段，warning 无处安放，
// 故存在 extra 里；其它批次直接写 forms.syscomPending 时本结构保持零值
// （warning=false），与 OWARI/RETURNMENU 无参重载的语义一致。
type syscomPendingInfo struct {
	warning     bool
	answer      bool
	answered    bool
	returnToSel bool
}

// syscomReturnSceneOnce 是 SET_RETURN_SCENE_ONCE 登记的一次性返回场景。
type syscomReturnSceneOnce struct {
	name string
	z    int32
	has  bool
}

// cfg 复合键基址：索引型配置（按声音类型/角色编号/0..3 下标）用大键值存进
// 63 号表单的 intProps，避免与真实 ELM_SYSCOM_* 操作码（<400）冲突。
const (
	cfgKeySoundVolIndexed     int32 = 4096
	cfgKeySoundOnOffIndexed   int32 = 4200
	cfgKeyCharakoeOnOffBase   int32 = 21000
	cfgKeyCharakoeVolBase     int32 = 22000
	cfgKeyObjectDispBase      int32 = 23000
	cfgKeyGlobalExtraSwBase   int32 = 23100
	cfgKeyGlobalExtraModeBase int32 = 23200
	cfgKeyLocalExtraBase      int32 = 24000
)

// --- prompt 序列号与等待者 ---------------------------------------------------

func (h *hostBridge) nextPromptSerial() uint32 {
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
	var p *uint32
	if v, ok := h.forms.extra["promptSerial"]; ok {
		if pp, ok := v.(*uint32); ok && pp != nil {
			p = pp
		}
	}
	if p == nil {
		n := uint32(0)
		p = &n
		h.forms.extra["promptSerial"] = p
	}
	*p++
	if *p == 0 {
		*p = 1
	}
	return *p
}

// beginPrompt 登记一个模态 prompt 并进入 waitModal（共享契约，见文件头）。
// 已有未回答的 prompt 时拒绝覆盖（脚本串行执行中不应发生，仅防御）。
func (h *hostBridge) beginPrompt(p promptState, w promptWaiter) {
	if h == nil || h.forms == nil || p.kind == promptNone {
		return
	}
	if cur := h.forms.prompt; cur.kind != promptNone && !cur.hasResult {
		core.Logf("siglus: beginPrompt ignored, prompt %d already active", cur.kind)
		return
	}
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
	// promptName（文本输入）保留调用方的 serial：宿主走 SubmitName 路径，
	// 自动分配的 serial 会让它改走按钮回执而丢文本。其余种类自动编号，
	// 使 PromptDialog 永远带 Serial，宿主可走 SubmitPromptButton。
	if p.serial == 0 && p.kind != promptName {
		p.serial = h.nextPromptSerial()
	}
	if len(p.buttons) == 0 && p.kind != promptName {
		p.buttons = defaultPromptButtons(p.kind)
	}
	p.returns = p.returns || w.returns
	p.result, p.hasResult = 0, false
	h.forms.prompt = p
	h.forms.extra["promptWaiter"] = w
	h.waitKind = waitModal
	h.blockGen++
	h.RequestProcBoundary(vm.ProcScript)
}

// finishPrompt 收尾当前 prompt：清 prompt 与 waiter、退出 waitModal、
// 唤醒脚本；waiter.onDone 非空时由它压栈/写回，否则按 returns 兜底压栈。
func (h *hostBridge) finishPrompt(result int64) {
	if h == nil || h.forms == nil {
		return
	}
	if h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
	returns := h.forms.prompt.returns
	var w promptWaiter
	hasW := false
	if v, ok := h.forms.extra["promptWaiter"]; ok {
		switch ww := v.(type) {
		case promptWaiter:
			w, hasW = ww, true
		case *promptWaiter:
			if ww != nil {
				w, hasW = *ww, true
			}
		}
	}
	// 先清状态再回调：onDone 可能压栈或再发起校验，看到的必须是已收尾的宿主。
	h.forms.prompt = promptState{}
	delete(h.forms.extra, "promptWaiter")
	if h.waitKind == waitModal {
		h.waitKind = waitNone
	}
	h.blockGen++
	h.scriptNeedsPump = true
	if hasW && w.onDone != nil {
		w.onDone(result)
		return
	}
	if returns || (hasW && w.returns) {
		h.StackPush(vm.IntValue(result))
	}
}

// defaultPromptButtons 是没有显式按钮时的兜底按钮表（boolInt 编码，见文件头）。
func defaultPromptButtons(kind int) []promptButton {
	switch kind {
	case promptOK:
		return []promptButton{{Label: "OK", Value: 1}}
	case promptOKCancel:
		return []promptButton{{Label: "OK", Value: 1}, {Label: "CANCEL", Value: 0}}
	case promptYesNo:
		return []promptButton{{Label: "YES", Value: 1}, {Label: "NO", Value: 0}}
	case promptYesNoCancel:
		return []promptButton{{Label: "YES", Value: 1}, {Label: "NO", Value: 0}, {Label: "CANCEL", Value: 2}}
	}
	return nil
}

func promptLabelIs(label string, names ...string) bool {
	label = strings.TrimSpace(label)
	for _, n := range names {
		if strings.EqualFold(label, n) {
			return true
		}
	}
	return false
}

// yesNoResultFor 把 SubmitYesNo 的 bool 翻译成当前 prompt 编码下的结果值。
func yesNoResultFor(p promptState, yes bool) int64 {
	btns := p.buttons
	if len(btns) == 0 {
		btns = defaultPromptButtons(p.kind)
	}
	if len(btns) == 0 {
		return boolInt64(yes)
	}
	if yes {
		for _, b := range btns {
			if promptLabelIs(b.Label, "YES", "OK", "はい") {
				return b.Value
			}
		}
		return btns[0].Value
	}
	for _, b := range btns {
		if promptLabelIs(b.Label, "NO", "いいえ") {
			return b.Value
		}
	}
	for _, b := range btns {
		if promptLabelIs(b.Label, "CANCEL", "キャンセル") {
			return b.Value
		}
	}
	if len(btns) > 1 {
		return btns[1].Value
	}
	return boolInt64(false)
}

// yesValueForPrompt 在没有 waiter 记录答案时兜底解释 result（YES 按钮的 Value）。
func yesValueForPrompt(p promptState) int64 {
	return yesNoResultFor(p, true)
}

// beginYesNoConfirm 发起一个内部 YES/NO 确认（SYSCOM 警告/覆盖确认）。
// 按钮用 Rust 编码 YES=0/NO=1；内部确认不向脚本返回结果（returns=false），
// 答案只通过 onAnswer 回报。
func (h *hostBridge) beginYesNoConfirm(title, text string, onAnswer func(bool)) {
	p := promptState{
		kind:    promptYesNo,
		title:   title,
		text:    text,
		buttons: []promptButton{{Label: "YES", Value: 0}, {Label: "NO", Value: 1}},
	}
	w := promptWaiter{
		kind:    promptYesNo,
		returns: false,
		onDone: func(result int64) {
			if onAnswer != nil {
				onAnswer(result == 0)
			}
		},
	}
	h.beginPrompt(p, w)
}

func (h *hostBridge) syscomTitle() string {
	if h.s != nil {
		if t, ok := h.s.titleFromGameexe(); ok && t != "" {
			return t
		}
	}
	return h.sceneTitle
}

// syscomWarningText 按 Rust 宿主的键序读 Gameexe 的 WARNINGINFO 文案，缺省用日文原串。
func (h *hostBridge) syscomWarningText(keys []string, def string) string {
	if h.s != nil && h.s.gameexe != nil {
		for _, k := range keys {
			if v, ok := h.s.gameexe.GetUnquoted(k); ok && v != "" {
				return v
			}
		}
	}
	return def
}

// --- PromptDialog / 回答入口（core 能力） -------------------------------------

func promptButtonIDFor(label string, kind, idx int) string {
	switch {
	case promptLabelIs(label, "YES"):
		return core.PromptButtonYes
	case promptLabelIs(label, "NO"):
		return core.PromptButtonNo
	case promptLabelIs(label, "OK", "CONFIRM"):
		return core.PromptButtonConfirm
	case promptLabelIs(label, "CANCEL"):
		return core.PromptButtonCancel
	}
	switch kind {
	case promptOK:
		return core.PromptButtonConfirm
	case promptOKCancel:
		if idx == 0 {
			return core.PromptButtonConfirm
		}
		return core.PromptButtonCancel
	case promptYesNo:
		if idx == 0 {
			return core.PromptButtonYes
		}
		return core.PromptButtonNo
	case promptYesNoCancel:
		switch idx {
		case 0:
			return core.PromptButtonYes
		case 1:
			return core.PromptButtonNo
		}
		return core.PromptButtonCancel
	case promptName:
		if idx == 0 {
			return core.PromptButtonConfirm
		}
		return core.PromptButtonCancel
	}
	return core.PromptButtonConfirm
}

func coreButtonsForPrompt(p promptState) []core.PromptButton {
	src := p.buttons
	if len(src) == 0 && p.kind != promptName {
		src = defaultPromptButtons(p.kind)
	}
	if len(src) == 0 {
		return nil
	}
	out := make([]core.PromptButton, 0, len(src))
	for i, b := range src {
		code := uint32(0)
		if b.Value > 0 {
			code = uint32(b.Value)
		}
		button := core.PromptButton{ID: promptButtonIDFor(b.Label, p.kind, i), Code: code}
		if p.kind == promptMenu {
			button.Label = b.Label
			if b.Value == configBack {
				button.ID = core.PromptButtonCancel
			}
		}
		out = append(out, button)
	}
	return out
}

// PromptDialog 实现 core.PromptDialogExposer：把当前挂起的 prompt 投影给宿主。
func (s *Session) PromptDialog() core.PromptDialog {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.host.forms == nil {
		return core.PromptDialog{}
	}
	p := s.host.forms.prompt
	if p.kind == promptNone || p.hasResult {
		return core.PromptDialog{}
	}
	out := core.PromptDialog{
		Active:        true,
		Serial:        p.serial,
		YesNo:         p.kind == promptYesNo || p.kind == promptYesNoCancel,
		Title:         p.title,
		Prompt:        p.text,
		Edit:          p.edit,
		Buttons:       coreButtonsForPrompt(p),
		DefaultButton: 1,
	}
	if p.kind == promptName && p.editTarget != nil {
		out.MaxLength = int(p.editTarget.maxLen)
	}
	if len(out.Buttons) == 0 {
		out.DefaultButton = 0
	}
	return out
}

// SubmitYesNo 实现 core.YesNoPrompter：只记录答案，收尾在下一泵的
// processSyscomPending 中由 finishPrompt 完成（见文件头契约）。
func (s *Session) SubmitYesNo(yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.host.forms == nil {
		return false
	}
	p := &s.host.forms.prompt
	if p.kind == promptNone || p.hasResult || p.kind == promptName {
		return false
	}
	p.result = yesNoResultFor(*p, yes)
	p.hasResult = true
	return true
}

// SubmitPromptButton 实现 core.PromptButtonReceiver：按 serial+按钮码回答。
func (s *Session) SubmitPromptButton(serial, code uint32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.host.forms == nil {
		return false
	}
	p := &s.host.forms.prompt
	if p.kind == promptNone || p.hasResult || serial != p.serial {
		return false
	}
	for _, b := range p.buttons {
		if b.Value >= 0 && uint32(b.Value) == code {
			p.result = int64(code)
			p.hasResult = true
			return true
		}
	}
	return false
}

// --- syscomPending / syscomReq 状态 ------------------------------------------

func (h *hostBridge) peekSyscomPendingInfo() *syscomPendingInfo {
	if h == nil || h.forms == nil || h.forms.extra == nil {
		return nil
	}
	if v, ok := h.forms.extra["syscomPendingInfo"]; ok {
		if info, ok := v.(*syscomPendingInfo); ok {
			return info
		}
	}
	return nil
}

// ensureExtra 保证 forms.extra 非空（formExtra 往里写时会判空直接赋值）。
func (h *hostBridge) ensureExtra() {
	if h != nil && h.forms != nil && h.forms.extra == nil {
		h.forms.extra = make(map[string]any, 4)
	}
}

func (h *hostBridge) pendingInfo() *syscomPendingInfo {
	h.ensureExtra()
	return formExtra[*syscomPendingInfo](h, "syscomPendingInfo", func() *syscomPendingInfo {
		return &syscomPendingInfo{}
	})
}

func (h *hostBridge) setSyscomPending(kind int, warning bool) {
	h.forms.syscomPending = kind
	h.forms.syscomMenuOpen = false
	info := h.pendingInfo()
	info.warning, info.answer, info.answered, info.returnToSel = warning, false, false, false
}

func (h *hostBridge) setSyscomRestart(scene string, z int32, warning bool) {
	h.setSyscomPending(syscomRestartScene, warning)
	h.forms.pendingScene = scene
	h.forms.pendingSceneZ = z
}

func (h *hostBridge) clearSyscomPending() {
	h.forms.syscomPending = syscomNone
	h.forms.pendingScene = ""
	h.forms.pendingSceneZ = 0
	if info := h.peekSyscomPendingInfo(); info != nil {
		info.warning, info.answer, info.answered, info.returnToSel = false, false, false, false
	}
}

func (h *hostBridge) peekSyscomReq() *syscomReq {
	if h == nil || h.forms == nil || h.forms.extra == nil {
		return nil
	}
	if v, ok := h.forms.extra["syscomReq"]; ok {
		if r, ok := v.(*syscomReq); ok && r != nil && r.kind != 0 {
			return r
		}
	}
	return nil
}

// storeSyscomReq 把请求写入 extra 并返回持久指针（waiter 闭包捕获它写 confirmed）。
func (h *hostBridge) storeSyscomReq(req *syscomReq) *syscomReq {
	h.ensureExtra()
	r := formExtra[*syscomReq](h, "syscomReq", func() *syscomReq { return &syscomReq{} })
	*r = *req
	return r
}

func (h *hostBridge) clearSyscomReq() {
	if h.forms != nil && h.forms.extra != nil {
		delete(h.forms.extra, "syscomReq")
	}
}

func (h *hostBridge) saveloadAlertOn() bool {
	return h.cfgGetInt(vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF, 1) != 0
}

// --- processSyscomPending -----------------------------------------------------

// startSceneLogged 在指定场景重启脚本；vm 为空或场景为空时只记日志不恐慌。
// 每次重启都先清本地运行时状态（resetLocalRuntime）——这是原版
// restart_scene_name 的固定前置：VM 内部只清栈与属性表，会话/表单/舞台
// 的残留对象不清就会泄漏进新场景（幽灵按钮、残留计数器等）。
func (s *Session) startSceneLogged(scene string, z int32) {
	if s.vm == nil {
		core.Logf("siglus: syscom start scene %q z%d skipped (vm is nil)", scene, z)
		return
	}
	if scene == "" {
		core.Logf("siglus: syscom start scene skipped (empty scene name)")
		return
	}
	s.resetLocalRuntime()
	if err := s.vm.StartScene(scene, z); err != nil {
		core.Logf("siglus: syscom start scene %q z%d: %v", scene, z, err)
	}
}

func (s *Session) restartToMenuScene() {
	// Rust queue_return_to_menu_proc / perform_restart_from_scene 在切场景前
	// 持久化全局存档（G/Z/M、已读、CG/BGM 解锁、游玩时长）。只在退出时写
	// 会让"回标题后进程被杀"丢掉这一轮的全局进度。
	if s.opened {
		s.writeNativeGlobalState()
	}
	// 回标题走 MENU_SCENE（不是 START_SCENE）：原版的 ReturnToMenu 明确
	// 重启菜单场景并置 booted_menu。START_SCENE(_start) 多数只是跳板，
	// 回到它上面会多一跳、且在它直接 EOF 的布局下会死循环。
	s.returnToMenuScene()
	if s.host != nil {
		s.host.scriptNeedsPump = true
	}
}

// executeSyscomReq 真正执行一条存/读档请求（错误只记日志，脚本照常恢复）。
func (s *Session) executeSyscomReq(req *syscomReq) {
	if s == nil || req == nil {
		return
	}
	switch req.kind {
	case syscomReqKindSave:
		s.captureSaveThumb(int32(req.slot))
		// 优先用命令时刻捕获的 SAVEPOINT 快照；没有则退回会话当前快照，
		// 再没有才用活状态（saveSlotWithSnapshot 的 snap=nil 路径）。
		snap := req.snap
		if snap == nil && s.localSaveSnapshot != nil {
			snap = s.localSaveSnapshot
		}
		if err := s.saveSlotWithSnapshot(req.slot, req.title, nil, nil, snap); err != nil {
			core.Logf("siglus: SYSCOM save slot %d: %v", req.slot, err)
		}
	case syscomReqKindLoad:
		if s.root == "" {
			core.Logf("siglus: SYSCOM load slot %d skipped (no game root)", req.slot)
			return
		}
		if err := s.loadSlot(req.slot); err != nil {
			core.Logf("siglus: SYSCOM load slot %d: %v", req.slot, err)
		}
	}
}

// processSyscomPending 在每泵 TickFrame 后消费模态/待处理流程。
// 返回 true 表示本 tick 停泵（脚本被模态挡住或已被 Halt）。
func (s *Session) processSyscomPending() bool {
	if s == nil || s.host == nil || s.host.forms == nil {
		return false
	}
	h := s.host
	f := h.forms
	if h.pendingBacklogCheckpoint != nil {
		h.applyBacklogLoad()
		return true
	}

	// 1) prompt 已回答：先收尾（waiter 在此写回答案），再解释 syscom 侧后果。
	if f.prompt.kind != promptNone && f.prompt.hasResult {
		promptBefore := f.prompt
		result := promptBefore.result
		_, hasWaiter := promptWaiterOf(h)
		req := h.peekSyscomReq()
		pendingKind := f.syscomPending
		info := h.peekSyscomPendingInfo()
		h.finishPrompt(result)

		if req != nil && req.awaiting {
			confirmed := req.confirmed
			if !hasWaiter {
				// 无 waiter 记录时按按钮编码兜底解释（YES 按钮的 Value 即确认值）。
				confirmed = result == yesValueForPrompt(promptBefore)
			}
			h.clearSyscomReq()
			if confirmed {
				s.executeSyscomReq(req)
			}
			return false
		}
		if pendingKind != syscomNone && info != nil && info.warning {
			confirmed := info.answer
			if !info.answered {
				confirmed = result == yesValueForPrompt(promptBefore)
			}
			switch pendingKind {
			case syscomEndGame:
				h.clearSyscomPending()
				if confirmed {
					// 真结束标记：泵的停机回标题判定据此放行 Finished，
					// 不把已结束的游戏又重启回标题（见 session.go）。
					h.gameEnded = true
					if s.vm != nil {
						s.vm.Halt()
					}
					return true
				}
				return false
			case syscomReturnToMenu:
				h.clearSyscomPending()
				if confirmed {
					s.restartToMenuScene()
				}
				return false
			case syscomRestartScene:
				returnToSel := info.returnToSel
				scene, z := f.pendingScene, f.pendingSceneZ
				h.clearSyscomPending()
				if confirmed {
					if returnToSel {
						if s.vm != nil && s.vm.RestoreLastSelPoint() {
							// VM 恢复点不含舞台（Rust 含）：选择点在
							// 系统场景之前时把调用方舞台一并装回。
							s.restoreStageForReturnToSel()
						}
					} else {
						if s.opened {
							s.writeNativeGlobalState()
						}
						s.startSceneLogged(scene, z)
						h.scriptNeedsPump = true
					}
				}
				return false
			}
			return false
		}
		// SYSTEM 消息框 / EDITBOX 等由各自 waiter 收尾，恢复脚本。
		return false
	}

	// 2) 模态挂起未答：停泵等宿主回答。
	if h.waitKind == waitModal || f.prompt.kind != promptNone {
		return true
	}

	// 3) pending 带警告：本 tick 发起确认 prompt（答案走分支 1）。
	if f.syscomPending != syscomNone {
		if info := h.peekSyscomPendingInfo(); info != nil && info.warning {
			h.beginPendingWarningPrompt()
			return true
		}
	}

	// 4) pending 无警告：直接执行。
	switch f.syscomPending {
	case syscomEndGame:
		h.clearSyscomPending()
		h.gameEnded = true // 同确认分支：真结束，不自动回标题
		if s.vm != nil {
			s.vm.Halt()
		}
		return true
	case syscomReturnToMenu:
		h.clearSyscomPending()
		s.restartToMenuScene()
		return false
	case syscomRestartScene:
		info := h.peekSyscomPendingInfo()
		returnToSel := info != nil && info.returnToSel
		scene, z := f.pendingScene, f.pendingSceneZ
		h.clearSyscomPending()
		if returnToSel {
			if s.vm != nil && s.vm.RestoreLastSelPoint() {
				// 同警告分支：恢复点不含舞台，补装调用方舞台快照。
				s.restoreStageForReturnToSel()
			}
		} else {
			if s.opened {
				s.writeNativeGlobalState()
			}
			s.startSceneLogged(scene, z)
			h.scriptNeedsPump = true
		}
		return false
	}

	// 5) 待执行的存/读档请求（无确认或已确认）。
	if req := h.peekSyscomReq(); req != nil {
		h.clearSyscomReq()
		s.executeSyscomReq(req)
		return false
	}
	return false
}

// promptWaiterOf 取 extra 里的 waiter（值或指针两种存法都接受），返回其副本。
func promptWaiterOf(h *hostBridge) (promptWaiter, bool) {
	if h == nil || h.forms == nil || h.forms.extra == nil {
		return promptWaiter{}, false
	}
	switch w := h.forms.extra["promptWaiter"].(type) {
	case promptWaiter:
		return w, true
	case *promptWaiter:
		if w != nil {
			return *w, true
		}
	}
	return promptWaiter{}, false
}

func (h *hostBridge) beginPendingWarningPrompt() {
	info := h.pendingInfo()
	var keys []string
	def := "タイトルに戻ってもよろしいですか？"
	switch h.forms.syscomPending {
	case syscomEndGame:
		keys = []string{"#WARNINGINFO.GAMEEND_WARNING_STR", "WARNINGINFO.GAMEEND_WARNING_STR"}
		def = "終了してもよろしいですか？"
	case syscomRestartScene:
		if info.returnToSel {
			keys = []string{"#WARNINGINFO.RETURNSEL_WARNING_STR", "WARNINGINFO.RETURNSEL_WARNING_STR",
				"#WARNINGINFO.RETURNMENU_WARNING_STR", "WARNINGINFO.RETURNMENU_WARNING_STR"}
			def = "前の選択肢に戻ってもよろしいですか？"
		} else {
			keys = []string{"#WARNINGINFO.SCENESTART_WARNING_STR", "WARNINGINFO.SCENESTART_WARNING_STR"}
			def = "途中から始めてもよろしいですか？"
		}
	default:
		keys = []string{"#WARNINGINFO.RETURNMENU_WARNING_STR", "WARNINGINFO.RETURNMENU_WARNING_STR"}
	}
	text := h.syscomWarningText(keys, def)
	h.beginYesNoConfirm(h.syscomTitle(), text, func(yes bool) {
		info.answer = yes
		info.answered = true
	})
}

// --- 配置存储助手（63 号表单的 intProps/strProps） ----------------------------

func syscomFormID() uint32 { return uint32(vm.ELM_GLOBAL_SYSCOM) }

func (h *hostBridge) cfgHasInt(key int32) (int64, bool) {
	if h.forms == nil {
		return 0, false
	}
	if m := h.forms.intProps[syscomFormID()]; m != nil {
		v, ok := m[key]
		return v, ok
	}
	return 0, false
}

func (h *hostBridge) cfgGetInt(key int32, def int64) int64 {
	if v, ok := h.cfgHasInt(key); ok {
		return v
	}
	return def
}

func (h *hostBridge) cfgSetInt(key int32, v int64) {
	if h.forms == nil {
		return
	}
	if h.forms.intProps == nil {
		h.forms.intProps = make(map[uint32]map[int32]int64, 4)
	}
	m := h.forms.intProps[syscomFormID()]
	if m == nil {
		m = make(map[int32]int64, 8)
		h.forms.intProps[syscomFormID()] = m
	}
	if old, ok := m[key]; !ok || old != v {
		m[key] = v
		h.configRevision++
		h.invalidateSystemButtons()
		switch key {
		case vm.ELM_SYSCOM_GET_FILTER_COLOR_R, vm.ELM_SYSCOM_GET_FILTER_COLOR_G,
			vm.ELM_SYSCOM_GET_FILTER_COLOR_B, vm.ELM_SYSCOM_GET_FILTER_COLOR_A:
			h.syncMwndFilterConfig()
		}
	}
}

func (h *hostBridge) checkSyscomFeature(check int32) bool {
	// CHECK immediately follows EXIST; ENABLE is two entries before EXIST.
	return h.syscomFeatureEnabled(check-3, check-1)
}

func (h *hostBridge) cfgSetStr(key int32, v string) {
	if h.forms == nil {
		return
	}
	if h.forms.strProps == nil {
		h.forms.strProps = make(map[uint32]map[int32]string, 4)
	}
	m := h.forms.strProps[syscomFormID()]
	if m == nil {
		m = make(map[int32]string, 4)
		h.forms.strProps[syscomFormID()] = m
	}
	if m[key] != v {
		m[key] = v
		h.configRevision++
	}
}

func (h *hostBridge) gameexeInt64(key string, def int64) int64 {
	if h.s != nil && h.s.gameexe != nil {
		if v, ok := h.s.gameexe.GetI64(key); ok {
			return v
		}
	}
	return def
}

func (h *hostBridge) gameexeBool(key string, def bool) bool {
	d := int64(0)
	if def {
		d = 1
	}
	return h.gameexeInt64(key, d) != 0
}

// setVolumeByType 设置声音类型音量。类型：0=BGM 1=KOE 2=PCM 3=SE 4=MOV，
// 其余为 PCMCH 通道（仅存配置）。有宿主字段的同步字段并向音频层发音量事件。
func (h *hostBridge) setVolumeByType(typ, v int64) {
	v = clampInt64(v, 0, 255)
	switch typ {
	case 0:
		h.sound.bgmVolume = v
		h.cfgSetInt(vm.ELM_SYSCOM_GET_BGM_VOLUME, v)
		h.soundEvent(soundVolume, h.sound.bgmCh(), core.AudioEvent{Volume: h.foldedVolume(0, float64(v)/255)})
	case 1:
		h.sound.voiceVolume = v
		h.cfgSetInt(vm.ELM_SYSCOM_GET_KOE_VOLUME, v)
		h.soundEvent(soundVolume, voiceChannel, core.AudioEvent{Volume: h.foldedVolume(1, float64(v)/255)})
	case 3:
		h.sound.seVolume = v
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SE_VOLUME, v)
		for i, se := range h.sound.se {
			if se.path != "" {
				h.soundEvent(soundVolume, seBaseChannel+uint32(i), core.AudioEvent{Volume: h.foldedVolume(3, float64(v)/255)})
			}
		}
	default:
		if typ >= 0 && typ < 1000 {
			h.cfgSetInt(cfgKeySoundVolIndexed+int32(typ), v)
		}
	}
}

func (h *hostBridge) getVolumeByType(typ int64) int64 {
	switch typ {
	case 0:
		return h.sound.bgmVolume
	case 1:
		return h.sound.voiceVolume
	case 3:
		return h.sound.seVolume
	}
	if typ >= 0 && typ < 1000 {
		return clampInt64(h.cfgGetInt(cfgKeySoundVolIndexed+int32(typ), 255), 0, 255)
	}
	return 255
}

func (h *hostBridge) soundOnOffKey(typ int64) int32 {
	switch typ {
	case 0:
		return vm.ELM_SYSCOM_GET_BGM_ONOFF
	case 1:
		return vm.ELM_SYSCOM_GET_KOE_ONOFF
	case 2:
		return vm.ELM_SYSCOM_GET_PCM_ONOFF
	case 3:
		return vm.ELM_SYSCOM_GET_SE_ONOFF
	case 4:
		return vm.ELM_SYSCOM_GET_MOV_ONOFF
	}
	if typ >= 0 && typ < 1000 {
		return cfgKeySoundOnOffIndexed + int32(typ)
	}
	return -1
}

func (h *hostBridge) setOnOffByType(typ int64, on bool) {
	if k := h.soundOnOffKey(typ); k >= 0 {
		h.cfgSetInt(k, boolInt64(on))
	}
}

func (h *hostBridge) getOnOffByType(typ int64) int64 {
	if k := h.soundOnOffKey(typ); k >= 0 {
		return boolInt64(h.cfgGetInt(k, 1) != 0)
	}
	return 1
}

// allVolumeRaw 是 ALL 总音量（0..255）：ALL_ONOFF 关时为 0（Rust all_total 同口径）。
func (h *hostBridge) allVolumeRaw() int64 {
	if h.cfgGetInt(vm.ELM_SYSCOM_GET_ALL_ONOFF, 1) == 0 {
		return 0
	}
	return clampInt64(h.cfgGetInt(vm.ELM_SYSCOM_GET_ALL_VOLUME, 255), 0, 255)
}

// foldedVolume 把播放器音量（0..1）按 kira_hub 口径折进 ALL 与类型开关。
// BGM/KOE/SE 的播放器音量字段与 SYSCOM 类型音量同源（既有合并存储），
// 故只折 ALL×onoff 不再平方；PCM/PCMCH/MOV 的类型音量独立存储，一并折入。
func (h *hostBridge) foldedVolume(typ int64, playerVol float64) float64 {
	v := playerVol * float64(h.allVolumeRaw()) / 255
	if h.getOnOffByType(typ) == 0 {
		return 0
	}
	switch typ {
	case 2, 4:
		v *= float64(h.getVolumeByType(typ)) / 255
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// routedVolumeRaw 计算 PCMEVENT 的 category 总量（Rust pcmch_routed_volume 的核心项）：
// -1→ALL；0..4→ALL×type×onoff；16..31→ALL×index 型音量；其余满量。
func (h *hostBridge) routedVolumeRaw(volumeType int32) int64 {
	all := h.allVolumeRaw()
	switch {
	case volumeType == -1:
		return all
	case volumeType >= 0 && volumeType <= 4:
		if h.getOnOffByType(int64(volumeType)) == 0 {
			return 0
		}
		return all * h.getVolumeByType(int64(volumeType)) / 255
	case volumeType >= 16 && volumeType <= 31:
		return all * h.getVolumeByType(int64(volumeType)) / 255
	}
	return 255
}

// --- 槽位文件助手（Go 自有 .kzs 槽位，见 save.go） ----------------------------

func (h *hostBridge) slotHeader(slot int64) (slotFile, bool) {
	if h == nil || h.s == nil || h.s.root == "" || slot < 0 || slot >= h.s.endSaveBase()+h.s.endSaveCount() {
		return slotFile{}, false
	}
	return h.s.slotMetadata(uint32(slot))
}

func (h *hostBridge) slotFileExists(slot int64) bool {
	_, ok := h.slotHeader(slot)
	return ok
}

func (h *hostBridge) configuredSaveCount(quick bool) int64 {
	if quick {
		return h.s.configuredSlotCount("QUICK_SAVE.CNT", 3)
	}
	return h.s.configuredSlotCount("SAVE.CNT", 10)
}

func (h *hostBridge) saveNewNo(quick bool, args []vm.Value) int64 {
	cnt := h.configuredSaveCount(quick)
	if cnt <= 0 {
		return -1
	}
	lo, span := int64(0), cnt
	switch len(args) {
	case 0:
		// 全范围
	case 2:
		lo, span = intArg(args, 0), intArg(args, 1)
	default:
		return -1
	}
	if span <= 0 {
		return -1
	}
	// Rust newest_slot_in_range：先与配置范围求交，越界脚本参数不会放大扫描。
	end := lo + span
	if lo < 0 {
		lo = 0
	}
	if lo > cnt {
		lo = cnt
	}
	if end < 0 {
		end = 0
	}
	if end > cnt {
		end = cnt
	}
	if end <= lo {
		return -1
	}
	best := int64(-1)
	var bestKey int64
	for slot := lo; slot < end; slot++ {
		abs := h.absSlotNo(quick, slot)
		f, ok := h.slotHeader(abs)
		if !ok {
			continue
		}
		key := f.SavedAtMS
		if key == 0 {
			// 旧 .kzs 没存毫秒时间：退回 SavedAt 字符串解析（Go 的 Parse
			// 允许布局不带小数时读入小数秒，".999" 形式可直接解析）。
			if t, err := time.Parse("2006-01-02 15:04:05", f.SavedAt); err == nil {
				key = t.UnixMilli()
			}
		}
		// 时间相同取更晚的槽位（Rust save_header_is_older 的 title<= 兜底）。
		if best < 0 || key >= bestKey {
			bestKey, best = key, slot
		}
	}
	return best
}

// SAVE/LOAD use the absolute file number across all three families.
// QUICK_SAVE/QUICK_LOAD use a relative index in the quick-save range.
func (h *hostBridge) absSlotNo(quick bool, raw int64) int64 {
	if raw < 0 {
		return -1
	}
	if quick {
		if raw >= h.configuredSaveCount(true) {
			return -1
		}
		return h.configuredSaveCount(false) + raw
	}
	if raw >= h.s.endSaveBase()+h.s.endSaveCount() {
		return -1
	}
	return raw
}

func isQuickSaveOp(op int32) bool {
	switch op {
	case vm.ELM_SYSCOM_GET_QUICK_SAVE_EXIST, vm.ELM_SYSCOM_GET_QUICK_SAVE_YEAR,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_MONTH, vm.ELM_SYSCOM_GET_QUICK_SAVE_DAY,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_WEEKDAY, vm.ELM_SYSCOM_GET_QUICK_SAVE_HOUR,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_MINUTE, vm.ELM_SYSCOM_GET_QUICK_SAVE_SECOND,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_MILLISECOND,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_TITLE, vm.ELM_SYSCOM_GET_QUICK_SAVE_MESSAGE,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_FULL_MESSAGE, vm.ELM_SYSCOM_GET_QUICK_SAVE_COMMENT,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_APPEND_DIR, vm.ELM_SYSCOM_GET_QUICK_SAVE_APPEND_NAME:
		return true
	}
	return false
}

func (h *hostBridge) slotIntField(slot int64, op int32) int64 {
	slot = h.absSlotNo(isQuickSaveOp(op), slot)
	f, ok := h.slotHeader(slot)
	if !ok {
		return 0
	}
	switch op {
	case vm.ELM_SYSCOM_GET_SAVE_EXIST, vm.ELM_SYSCOM_GET_QUICK_SAVE_EXIST,
		vm.ELM_SYSCOM_GET_END_SAVE_EXIST:
		return 1
	}
	t, err := time.Parse("2006-01-02 15:04:05", f.SavedAt)
	if err != nil {
		return 0
	}
	switch op {
	case vm.ELM_SYSCOM_GET_SAVE_YEAR, vm.ELM_SYSCOM_GET_QUICK_SAVE_YEAR:
		return int64(t.Year())
	case vm.ELM_SYSCOM_GET_SAVE_MONTH, vm.ELM_SYSCOM_GET_QUICK_SAVE_MONTH:
		return int64(t.Month())
	case vm.ELM_SYSCOM_GET_SAVE_DAY, vm.ELM_SYSCOM_GET_QUICK_SAVE_DAY:
		return int64(t.Day())
	case vm.ELM_SYSCOM_GET_SAVE_WEEKDAY, vm.ELM_SYSCOM_GET_QUICK_SAVE_WEEKDAY:
		return int64(t.Weekday()) // Sunday=0，与 Rust 的 weekday_sunday0 一致
	case vm.ELM_SYSCOM_GET_SAVE_HOUR, vm.ELM_SYSCOM_GET_QUICK_SAVE_HOUR:
		return int64(t.Hour())
	case vm.ELM_SYSCOM_GET_SAVE_MINUTE, vm.ELM_SYSCOM_GET_QUICK_SAVE_MINUTE:
		return int64(t.Minute())
	case vm.ELM_SYSCOM_GET_SAVE_SECOND, vm.ELM_SYSCOM_GET_QUICK_SAVE_SECOND:
		return int64(t.Second())
	case vm.ELM_SYSCOM_GET_SAVE_MILLISECOND, vm.ELM_SYSCOM_GET_QUICK_SAVE_MILLISECOND:
		return int64(t.Nanosecond() / 1e6)
	}
	return 0
}

func (h *hostBridge) saveCommentMap() map[uint32]string {
	h.ensureExtra()
	return formExtra[map[uint32]string](h, "syscomSaveComments", func() map[uint32]string {
		return make(map[uint32]string, 4)
	})
}

func (h *hostBridge) slotStrField(slot int64, op int32) string {
	slot = h.absSlotNo(isQuickSaveOp(op), slot)
	f, ok := h.slotHeader(slot)
	if !ok && op != vm.ELM_SYSCOM_GET_SAVE_COMMENT && op != vm.ELM_SYSCOM_GET_QUICK_SAVE_COMMENT {
		return ""
	}
	switch op {
	case vm.ELM_SYSCOM_GET_SAVE_TITLE, vm.ELM_SYSCOM_GET_QUICK_SAVE_TITLE:
		return f.Title
	case vm.ELM_SYSCOM_GET_SAVE_MESSAGE, vm.ELM_SYSCOM_GET_QUICK_SAVE_MESSAGE:
		// Rust slot_str：短摘要为空时回退保留的整页文本（旧存档兼容），
		// 两者皆空才返回空串——不按游戏硬编码。
		if f.Text == "" {
			return f.FullText
		}
		return f.Text
	case vm.ELM_SYSCOM_GET_SAVE_FULL_MESSAGE, vm.ELM_SYSCOM_GET_QUICK_SAVE_FULL_MESSAGE:
		// FULL_MESSAGE 直取整页文本，空即空，不回退短摘要（与 Rust 一致）。
		return f.FullText
	case vm.ELM_SYSCOM_GET_SAVE_COMMENT, vm.ELM_SYSCOM_GET_QUICK_SAVE_COMMENT:
		if slot >= 0 {
			if c, ok := h.saveCommentMap()[uint32(slot)]; ok {
				return c
			}
			// 无会话内注释时回落槽头原版注释（slotMetadata 已合并原生头）。
			return f.Comment
		}
		return ""
	case vm.ELM_SYSCOM_GET_SAVE_APPEND_DIR, vm.ELM_SYSCOM_GET_QUICK_SAVE_APPEND_DIR:
		return f.AppendDir
	case vm.ELM_SYSCOM_GET_SAVE_APPEND_NAME, vm.ELM_SYSCOM_GET_QUICK_SAVE_APPEND_NAME:
		return f.AppendName
	}
	return ""
}

func (h *hostBridge) innerSaveMap() map[int32]bool {
	h.ensureExtra()
	return formExtra[map[int32]bool](h, "syscomInnerSaves", func() map[int32]bool {
		return make(map[int32]bool, 4)
	})
}

func (h *hostBridge) saveFlagStore(quick bool, slot int64) []int32 {
	h.ensureExtra()
	key := uint32(slot)
	if quick {
		key += 100000
	}
	m := formExtra[map[uint32][]int32](h, "syscomSaveFlags", func() map[uint32][]int32 {
		return make(map[uint32][]int32, 4)
	})
	return m[key]
}

func (h *hostBridge) setSaveFlagStore(quick bool, slot int64, vals []int32) {
	h.ensureExtra()
	key := uint32(slot)
	if quick {
		key += 100000
	}
	m := formExtra[map[uint32][]int32](h, "syscomSaveFlags", func() map[uint32][]int32 {
		return make(map[uint32][]int32, 4)
	})
	m[key] = vals
}

func (h *hostBridge) fontDefaultName() string {
	switch h.gameexeInt64("CONFIG.FONT.TYPE", 0) {
	case 1:
		return "ＭＳ 明朝"
	case 2:
		return "メイリオ"
	case 3:
		if h.s != nil && h.s.gameexe != nil {
			if n, ok := h.s.gameexe.GetUnquoted("CONFIG.FONT.NAME"); ok && n != "" {
				return n
			}
		}
	}
	return "ＭＳ ゴシック"
}

func (h *hostBridge) returnSceneOnce() *syscomReturnSceneOnce {
	h.ensureExtra()
	return formExtra[*syscomReturnSceneOnce](h, "syscomReturnSceneOnce", func() *syscomReturnSceneOnce {
		return &syscomReturnSceneOnce{}
	})
}

func localExtraIndex(args []vm.Value) int64 {
	return clampInt64(intArg(args, 0), 0, 3)
}

func localExtraKey(idx int64, field int32) int32 {
	return cfgKeyLocalExtraBase + int32(idx)*10 + field
}

// --- SYSCOM 分派 ----------------------------------------------------------------

func (h *hostBridge) syscomCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if h == nil || h.forms == nil || len(chain) < 2 {
		return false
	}
	op := chain[1]
	push0 := func() bool {
		h.StackPush(vm.IntValue(0))
		return true
	}

	switch op {
	// CALL_EX 是 VM 级远调用（Rust 在表单层返回未处理由 VM 接管）；Go VM 已在
	// props.go 拦截本命令，正常路径到不了这里。仅直达表单时尝试 vm 远调用。
	case vm.ELM_SYSCOM_CALL_EX:
		if h.s != nil && h.s.vm != nil {
			if name := stringArg(args, 0); name != "" {
				if err := h.s.vm.CallConfiguredScene(name, int32(intArg(args, 1))); err == nil {
					h.s.snapshotExcallStage()
					if meta.RetForm == int64(vm.FM_VOID) {
						h.StackClear()
					}
					h.scriptNeedsPump = true
					return true
				} else {
					core.Logf("siglus: SYSCOM.CALL_EX %q: %v", name, err)
				}
			}
		}
		return push0()

	// --- 菜单调用：优先进入 Gameexe 配置的菜单场景（SAVE_SCENE 等，
	// farcall+excall 帧，场景返回后调用方续行——与 Rust pending proc 同序）；
	// 无配置场景时走宿主回退菜单（见 fallback_menu.go）：SAVE/LOAD 进槽位
	// 界面并停等、CALL_SYSCOM_MENU 开标题菜单、CONFIG 家族开设置页一帧。
	case vm.ELM_SYSCOM_CALL_SYSCOM_MENU, vm.ELM_SYSCOM_CALL_SAVE_MENU, vm.ELM_SYSCOM_CALL_LOAD_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_MENU, vm.ELM_SYSCOM_CALL_CONFIG_WINDOW_MODE_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_VOLUME_MENU, vm.ELM_SYSCOM_CALL_CONFIG_BGMFADE_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_KOEMODE_MENU, vm.ELM_SYSCOM_CALL_CONFIG_CHARAKOE_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_JITAN_MENU, vm.ELM_SYSCOM_CALL_CONFIG_MESSAGE_SPEED_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_AUTO_MODE_MENU, vm.ELM_SYSCOM_CALL_CONFIG_FONT_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_FILTER_COLOR_MENU, vm.ELM_SYSCOM_CALL_CONFIG_SYSTEM_MENU,
		vm.ELM_SYSCOM_CALL_CONFIG_MOVIE_MENU:
		h.forms.syscomMenuOpen = true
		if h.forms.extra == nil {
			h.forms.extra = make(map[string]any, 4)
		}
		h.forms.extra["syscomLastMenuCall"] = op
		sceneKey := ""
		switch op {
		case vm.ELM_SYSCOM_CALL_SYSCOM_MENU:
			h.stopReadSkip()
			sceneKey = "CANCEL_SCENE"
		case vm.ELM_SYSCOM_CALL_SAVE_MENU:
			sceneKey = "SAVE_SCENE"
		case vm.ELM_SYSCOM_CALL_LOAD_MENU:
			sceneKey = "LOAD_SCENE"
		case vm.ELM_SYSCOM_CALL_CONFIG_MENU:
			sceneKey = "CONFIG_SCENE"
		}
		if op == vm.ELM_SYSCOM_CALL_SAVE_MENU {
			h.prepareThumbCapture(capturePriorSave)
		}
		if sceneKey != "" && h.s != nil && h.s.vm != nil && h.s.gameexe != nil {
			if name, z, ok := gameexeSceneEntry(h.s.gameexe, sceneKey); ok {
				if err := h.s.vm.CallConfiguredScene(name, z); err != nil {
					core.Logf("siglus: syscom menu scene %s (%s,%d): %v", sceneKey, name, z, err)
				} else {
					// 子场景尚未执行任何指令：此刻拍下调用方舞台，
					// 系统场景返回时恢复（见 session.go 同步逻辑）。
					h.s.snapshotExcallStage()
					h.forms.syscomMenuOpen = false
					h.scriptNeedsPump = true
					// 菜单场景已入栈：本命令无返回值（Rust pending proc 语义），
					// 不压栈——场景返回后由调用方帧继续。
					if meta.RetForm == int64(vm.FM_VOID) {
						h.StackClear()
					}
					return true
				}
			}
		}
		// 无配置场景回退：SAVE/LOAD 停等宿主槽位界面（完成由 afterHostSlotAction
		// 或点按取消），SYSCOM 菜单开标题菜单，CONFIG 家族开设置页呈现一帧后恢复。
		h.forms.syscomMenuOpen = false
		returns := meta.RetForm != int64(vm.FM_VOID)
		switch op {
		case vm.ELM_SYSCOM_CALL_SYSCOM_MENU:
			h.beginHostMenuWait("title", returns)
		case vm.ELM_SYSCOM_CALL_SAVE_MENU:
			h.beginHostMenuWait("save", returns)
		case vm.ELM_SYSCOM_CALL_LOAD_MENU:
			h.beginHostMenuWait("load", returns)
		default:
			h.beginFallbackConfig(op, returns)
		}
		return true
	case vm.ELM_SYSCOM_SET_SYSCOM_MENU_ENABLE, vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE:
		h.cfgSetInt(vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE, boolInt64(op == vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE))
		return push0()
	case vm.ELM_SYSCOM_SET_MWND_BTN_ENABLE, vm.ELM_SYSCOM_SET_MWND_BTN_DISABLE,
		vm.ELM_SYSCOM_SET_MWND_BTN_TOUCH_ENABLE, vm.ELM_SYSCOM_SET_MWND_BTN_TOUCH_DISABLE:
		// 按按钮下标启停（无参=全量切换），与 Rust mwnd_btn_disable 表一致；
		// 旧实现按参数个数拼键导致不同下标互相覆盖、且没有任何消费者。
		disabled := op == vm.ELM_SYSCOM_SET_MWND_BTN_DISABLE || op == vm.ELM_SYSCOM_SET_MWND_BTN_TOUCH_DISABLE
		switch op {
		case vm.ELM_SYSCOM_SET_MWND_BTN_TOUCH_ENABLE, vm.ELM_SYSCOM_SET_MWND_BTN_TOUCH_DISABLE:
			h.forms.mwndBtnTouchDisable = disabled
			h.invalidateSystemButtons()
		default:
			if len(args) == 0 {
				h.forms.mwndBtnDisableAll = disabled
				if h.s != nil && h.s.stage != nil {
					h.s.stage.SetMwndBtnDisableAll(disabled)
				}
			} else {
				idx := int32(intArg(args, 0))
				if h.forms.mwndBtnDisabled == nil {
					h.forms.mwndBtnDisabled = make(map[int32]bool)
				}
				h.forms.mwndBtnDisabled[idx] = disabled
				if h.s != nil && h.s.stage != nil {
					h.s.stage.SetMwndBtnDisabled(idx, disabled)
				}
			}
		}
		return push0()

	case vm.ELM_SYSCOM_INIT_SYSCOM_FLAG:
		// 与 Rust 一致：全部功能 onoff=false、enable=true、exist=true。
		initToggle := func(onoffKey, enableKey, existKey int32) {
			if onoffKey != 0 {
				h.cfgSetInt(onoffKey, 0)
			}
			if enableKey != 0 {
				h.cfgSetInt(enableKey, 1)
			}
			if existKey != 0 {
				h.cfgSetInt(existKey, 1)
			}
		}
		initToggle(vm.ELM_SYSCOM_GET_READ_SKIP_ONOFF_FLAG, vm.ELM_SYSCOM_GET_READ_SKIP_ENABLE_FLAG, vm.ELM_SYSCOM_GET_READ_SKIP_EXIST_FLAG)
		initToggle(vm.ELM_SYSCOM_GET_AUTO_SKIP_ONOFF_FLAG, vm.ELM_SYSCOM_GET_AUTO_SKIP_ENABLE_FLAG, vm.ELM_SYSCOM_GET_AUTO_SKIP_EXIST_FLAG)
		initToggle(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, vm.ELM_SYSCOM_GET_AUTO_MODE_ENABLE_FLAG, vm.ELM_SYSCOM_GET_AUTO_MODE_EXIST_FLAG)
		initToggle(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, vm.ELM_SYSCOM_GET_HIDE_MWND_ENABLE_FLAG, vm.ELM_SYSCOM_GET_HIDE_MWND_EXIST_FLAG)
		initToggle(0, vm.ELM_SYSCOM_GET_MSG_BACK_ENABLE_FLAG, vm.ELM_SYSCOM_GET_MSG_BACK_EXIST_FLAG)
		initToggle(0, vm.ELM_SYSCOM_GET_RETURN_TO_SEL_ENABLE_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_SEL_EXIST_FLAG)
		initToggle(0, vm.ELM_SYSCOM_GET_RETURN_TO_MENU_ENABLE_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_MENU_EXIST_FLAG)
		initToggle(0, vm.ELM_SYSCOM_GET_END_GAME_ENABLE_FLAG, vm.ELM_SYSCOM_GET_END_GAME_EXIST_FLAG)
		initToggle(0, vm.ELM_SYSCOM_GET_SAVE_ENABLE_FLAG, vm.ELM_SYSCOM_GET_SAVE_EXIST_FLAG)
		initToggle(0, vm.ELM_SYSCOM_GET_LOAD_ENABLE_FLAG, vm.ELM_SYSCOM_GET_LOAD_EXIST_FLAG)
		h.closeBacklogWindow()
		for idx := int64(0); idx < 4; idx++ {
			h.cfgSetInt(localExtraKey(idx, 0), 0)
			h.cfgSetInt(localExtraKey(idx, 1), 1)
			h.cfgSetInt(localExtraKey(idx, 2), 1)
			h.cfgSetInt(localExtraKey(idx, 3), 0)
			h.cfgSetInt(localExtraKey(idx, 4), 1)
			h.cfgSetInt(localExtraKey(idx, 5), 1)
		}
		h.syncMwndVisibility()
		return push0()

	// --- 功能开关三元组（SET 的键恒为对应 GET 键-1，见 codes_gen 的编号） ---
	case vm.ELM_SYSCOM_GET_READ_SKIP_ONOFF_FLAG, vm.ELM_SYSCOM_GET_AUTO_SKIP_ONOFF_FLAG,
		vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, vm.ELM_SYSCOM_GET_READ_SKIP_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_AUTO_SKIP_ENABLE_FLAG, vm.ELM_SYSCOM_GET_AUTO_MODE_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_HIDE_MWND_ENABLE_FLAG, vm.ELM_SYSCOM_GET_HIDE_MWND_EXIST_FLAG,
		vm.ELM_SYSCOM_GET_READ_SKIP_EXIST_FLAG, vm.ELM_SYSCOM_GET_AUTO_SKIP_EXIST_FLAG,
		vm.ELM_SYSCOM_GET_AUTO_MODE_EXIST_FLAG, vm.ELM_SYSCOM_GET_MSG_BACK_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_MSG_BACK_EXIST_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_SEL_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_RETURN_TO_SEL_EXIST_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_MENU_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_RETURN_TO_MENU_EXIST_FLAG, vm.ELM_SYSCOM_GET_END_GAME_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_END_GAME_EXIST_FLAG, vm.ELM_SYSCOM_GET_SAVE_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_SAVE_EXIST_FLAG, vm.ELM_SYSCOM_GET_LOAD_ENABLE_FLAG,
		vm.ELM_SYSCOM_GET_LOAD_EXIST_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true
	case vm.ELM_SYSCOM_SET_READ_SKIP_ONOFF_FLAG:
		h.setReadSkip(intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_AUTO_MODE_ONOFF_FLAG:
		h.setAutoMode(intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_AUTO_SKIP_ONOFF_FLAG, vm.ELM_SYSCOM_SET_READ_SKIP_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_AUTO_SKIP_ENABLE_FLAG, vm.ELM_SYSCOM_SET_AUTO_MODE_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_HIDE_MWND_ENABLE_FLAG, vm.ELM_SYSCOM_SET_HIDE_MWND_EXIST_FLAG,
		vm.ELM_SYSCOM_SET_READ_SKIP_EXIST_FLAG, vm.ELM_SYSCOM_SET_AUTO_SKIP_EXIST_FLAG,
		vm.ELM_SYSCOM_SET_AUTO_MODE_EXIST_FLAG, vm.ELM_SYSCOM_SET_MSG_BACK_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_MSG_BACK_EXIST_FLAG, vm.ELM_SYSCOM_SET_RETURN_TO_SEL_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_RETURN_TO_SEL_EXIST_FLAG, vm.ELM_SYSCOM_SET_RETURN_TO_MENU_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_RETURN_TO_MENU_EXIST_FLAG, vm.ELM_SYSCOM_SET_END_GAME_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_END_GAME_EXIST_FLAG, vm.ELM_SYSCOM_SET_SAVE_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_SAVE_EXIST_FLAG, vm.ELM_SYSCOM_SET_LOAD_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_LOAD_EXIST_FLAG:
		h.cfgSetInt(op+1, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_HIDE_MWND_ONOFF_FLAG:
		// SCRIPT.SET_HIDE_MWND_DISABLE 置位时忽略隐藏请求（Rust
		// hide_mwnd_disable 门控在 SET_HIDE_MWND_ONOFF 的应用点）。
		if intArg(args, 0) == 0 || (!h.script.hideMwndDisable && h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_HIDE_MWND_ENABLE)) {
			h.cfgSetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, boolInt64(intArg(args, 0) != 0))
			h.syncMwndVisibility()
		}
		return push0()
	case vm.ELM_SYSCOM_CHECK_READ_SKIP_ENABLE:
		// Rust 还要求当前消息已读（或允许跳过未读）。
		enabled := h.checkSyscomFeature(op)
		h.StackPush(vm.IntValue(boolInt64(enabled && (h.allowsUnreadSkip() || !h.unreadFlag))))
		return true
	case vm.ELM_SYSCOM_CHECK_AUTO_SKIP_ENABLE, vm.ELM_SYSCOM_CHECK_AUTO_MODE_ENABLE,
		vm.ELM_SYSCOM_CHECK_HIDE_MWND_ENABLE, vm.ELM_SYSCOM_CHECK_MSG_BACK_ENABLE,
		vm.ELM_SYSCOM_CHECK_RETURN_TO_SEL_ENABLE, vm.ELM_SYSCOM_CHECK_RETURN_TO_MENU_ENABLE,
		vm.ELM_SYSCOM_CHECK_END_GAME_ENABLE, vm.ELM_SYSCOM_CHECK_SAVE_ENABLE,
		vm.ELM_SYSCOM_CHECK_LOAD_ENABLE:
		h.StackPush(vm.IntValue(boolInt64(h.checkSyscomFeature(op))))
		return true

	// --- LOCAL_EXTRA（按 0..3 下标的开关/模式组） ---
	case vm.ELM_SYSCOM_GET_LOCAL_EXTRA_SWITCH_ONOFF_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(localExtraIndex(args), 0), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_GET_LOCAL_EXTRA_SWITCH_ENABLE_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(localExtraIndex(args), 1), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_GET_LOCAL_EXTRA_SWITCH_EXIST_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(localExtraIndex(args), 2), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_CHECK_LOCAL_EXTRA_SWITCH_ENABLE:
		idx := localExtraIndex(args)
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(idx, 1), 0) != 0 && h.cfgGetInt(localExtraKey(idx, 2), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_GET_LOCAL_EXTRA_MODE_VALUE:
		h.StackPush(vm.IntValue(h.cfgGetInt(localExtraKey(localExtraIndex(args), 3), 0)))
		return true
	case vm.ELM_SYSCOM_GET_LOCAL_EXTRA_MODE_ENABLE_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(localExtraIndex(args), 4), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_GET_LOCAL_EXTRA_MODE_EXIST_FLAG:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(localExtraIndex(args), 5), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_CHECK_LOCAL_EXTRA_MODE_ENABLE:
		idx := localExtraIndex(args)
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(localExtraKey(idx, 4), 0) != 0 && h.cfgGetInt(localExtraKey(idx, 5), 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_LOCAL_EXTRA_SWITCH_ONOFF_FLAG, vm.ELM_SYSCOM_SET_LOCAL_EXTRA_SWITCH_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_LOCAL_EXTRA_SWITCH_EXIST_FLAG, vm.ELM_SYSCOM_SET_LOCAL_EXTRA_MODE_ENABLE_FLAG,
		vm.ELM_SYSCOM_SET_LOCAL_EXTRA_MODE_EXIST_FLAG:
		field := int32(0)
		switch op {
		case vm.ELM_SYSCOM_SET_LOCAL_EXTRA_SWITCH_ENABLE_FLAG:
			field = 1
		case vm.ELM_SYSCOM_SET_LOCAL_EXTRA_SWITCH_EXIST_FLAG:
			field = 2
		case vm.ELM_SYSCOM_SET_LOCAL_EXTRA_MODE_ENABLE_FLAG:
			field = 4
		case vm.ELM_SYSCOM_SET_LOCAL_EXTRA_MODE_EXIST_FLAG:
			field = 5
		}
		vi := 0
		if len(args) >= 2 {
			vi = 1
		}
		h.cfgSetInt(localExtraKey(localExtraIndex(args), field), boolInt64(intArg(args, vi) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_LOCAL_EXTRA_MODE_VALUE:
		vi := 0
		if len(args) >= 2 {
			vi = 1
		}
		h.cfgSetInt(localExtraKey(localExtraIndex(args), 3), intArg(args, vi))
		return push0()

	// --- MSG_BACK 开闭（回想窗：State.BackLogActive + 停等，见 fallback_menu.go） ---
	case vm.ELM_SYSCOM_OPEN_MSG_BACK:
		if h.script.msgBackDisable || !h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_MSG_BACK_ENABLE) {
			return push0()
		}
		h.openBacklogWindow()
		h.ensureExtra()
		h.forms.extra["syscomLastMenuCall"] = op
		h.beginHostMenuWait("backlog", meta.RetForm != int64(vm.FM_VOID))
		return true
	case vm.ELM_SYSCOM_CLOSE_MSG_BACK:
		h.closeBacklogWindow()
		if h.hostMenuWait != nil && h.hostMenuWait.kind == "backlog" {
			h.clearHostMenuWait()
			return true
		}
		return push0()
	case vm.ELM_SYSCOM_CHECK_MSG_BACK_OPEN:
		h.StackPush(vm.IntValue(boolInt64(h.forms.backlogActive)))
		return true
	case vm.ELM_SYSCOM_MSG_BACK_LOAD:
		if entry := h.backlogTargetEntry(); entry != nil && entry.saveAvailable {
			h.queueBacklogLoad(entry.saveID)
		} else {
			h.queueBacklogLoad(backlogSaveID{})
		}
		return push0()

	// --- 结束 / 回菜单 / 回选择肢 ---
	case vm.ELM_SYSCOM_END_GAME:
		h.setSyscomPending(syscomEndGame, intArg(args, 0) != 0)
		h.RequestProcBoundary(vm.ProcScript)
		return push0()
	case vm.ELM_SYSCOM_RETURN_TO_MENU:
		h.setSyscomPending(syscomReturnToMenu, intArg(args, 0) != 0)
		h.RequestProcBoundary(vm.ProcScript)
		return push0()
	case vm.ELM_SYSCOM_RETURN_TO_SEL:
		// Rust 宿主对 ReturnToSel 不弹警告、直接恢复 SELPOINT 快照（原样保留该行为）。
		h.setSyscomPending(syscomRestartScene, false)
		h.pendingInfo().returnToSel = true
		h.RequestProcBoundary(vm.ProcScript)
		return push0()

	// --- SAVE / LOAD 家族 ---
	case vm.ELM_SYSCOM_SAVE, vm.ELM_SYSCOM_QUICK_SAVE:
		// SAVEPOINT 排空必须先于本命令：块起点后第一帧发出的 SAVE 也要有
		// 快照可写（Rust drain_runtime_save_load_requests 同序）。
		if h.s != nil {
			h.s.drainRuntimeSaveLoadRequests()
		}
		raw := intArg(args, 0)
		warning := intArg(args, 1) != 0
		title := stringArg(args, 2)
		if title == "" {
			title = h.sceneTitle
		}
		// 快捷存档参数是快捷内序号：转绝对号（SAVE.CNT+序号）再落槽——
		// 旧实现 QUICK_SAVE(0) 与普通 SAVE(0) 写同一个槽互相覆盖。
		absRaw := h.absSlotNo(op == vm.ELM_SYSCOM_QUICK_SAVE, raw)
		if absRaw < 0 {
			h.StackPush(vm.IntValue(0))
			return true
		}
		// 命令时刻捕获快照：警告确认期间菜单场景若重建快照也不影响本次落盘。
		req := &syscomReq{kind: syscomReqKindSave, slot: uint32(absRaw), title: title}
		if h.s != nil {
			req.snap = h.s.localSaveSnapshot
			if req.snap == nil {
				core.Logf("siglus: SYSCOM save slot %d without SAVEPOINT snapshot; writing live state", absRaw)
			}
		}
		if warning && h.saveloadAlertOn() && h.slotFileExists(absRaw) {
			req.awaiting = true
			persisted := h.storeSyscomReq(req)
			text := h.syscomWarningText(
				[]string{"#WARNINGINFO.SAVE_WARNING_STR", "WARNINGINFO.SAVE_WARNING_STR"},
				"セーブデータを上書きしてもよろしいですか？")
			h.beginYesNoConfirm(h.syscomTitle(), text, func(yes bool) {
				persisted.confirmed = yes
			})
		} else {
			req.confirmed = true
			h.storeSyscomReq(req)
			h.RequestProcBoundary(vm.ProcScript)
		}
		// Rust SAVE 在登记 pending 后立即压 ok（警告确认不改变该返回值）。
		h.StackPush(vm.IntValue(1))
		return true
	case vm.ELM_SYSCOM_LOAD, vm.ELM_SYSCOM_QUICK_LOAD:
		raw := intArg(args, 0)
		warning := intArg(args, 1) != 0
		absRaw := h.absSlotNo(op == vm.ELM_SYSCOM_QUICK_LOAD, raw)
		if !h.slotFileExists(absRaw) {
			h.StackPush(vm.IntValue(0))
			return true
		}
		req := &syscomReq{kind: syscomReqKindLoad, slot: uint32(absRaw)}
		if warning && h.saveloadAlertOn() {
			req.awaiting = true
			persisted := h.storeSyscomReq(req)
			text := h.syscomWarningText(
				[]string{"#WARNINGINFO.LOAD_WARNING_STR", "WARNINGINFO.LOAD_WARNING_STR"},
				"セーブデータをロードしてもよろしいですか？")
			h.beginYesNoConfirm(h.syscomTitle(), text, func(yes bool) {
				persisted.confirmed = yes
			})
		} else {
			req.confirmed = true
			h.storeSyscomReq(req)
			h.RequestProcBoundary(vm.ProcScript)
		}
		return push0() // Rust LOAD 本分支无显式压栈，走末尾的 0
	case vm.ELM_SYSCOM_END_SAVE:
		if h.s.endSaveCount() == 0 {
			return push0()
		}
		// END_SAVE 走 SAVEPOINT 快照：先排空块起点的自动存档点，再捕获快照，
		// 避免把退出/存读档 UI 的活状态写进 end save（Rust request_end_save +
		// drain_runtime_save_load_requests 同序）。
		if h.s != nil {
			h.s.drainRuntimeSaveLoadRequests()
		}
		req := &syscomReq{kind: syscomReqKindSave, slot: uint32(h.s.endSaveBase()), title: h.sceneTitle, confirmed: true}
		if h.s != nil {
			req.snap = h.s.localSaveSnapshot
			if req.snap == nil {
				core.Logf("siglus: SYSCOM END_SAVE without SAVEPOINT snapshot; writing live state")
			}
		}
		h.storeSyscomReq(req)
		h.RequestProcBoundary(vm.ProcScript)
		h.StackPush(vm.IntValue(1))
		return true
	case vm.ELM_SYSCOM_END_LOAD:
		slot := h.s.endSaveBase()
		if h.s.endSaveCount() > 0 && h.slotFileExists(slot) {
			req := &syscomReq{kind: syscomReqKindLoad, slot: uint32(slot), confirmed: true}
			h.storeSyscomReq(req)
			h.RequestProcBoundary(vm.ProcScript)
		}
		return push0()
	case vm.ELM_SYSCOM_INNER_SAVE:
		// 真内存快照在 save 代理的 innersave.go（s.innerSave）；旧 map 只作兼容镜像。
		// Rust 的 inner save 复制 m_local_save 快照：先排空自动存档点，
		// innersave.go 再优先用快照的 VM/舞台/摘要状态。
		if h.s != nil {
			h.s.drainRuntimeSaveLoadRequests()
		}
		idx := int32(intArg(args, 0))
		ok := h.s != nil && h.s.innerSave(idx)
		h.innerSaveMap()[idx] = ok
		h.StackPush(vm.IntValue(boolInt64(ok)))
		return true
	case vm.ELM_SYSCOM_INNER_LOAD:
		idx := int32(intArg(args, 0))
		ok := h.s != nil && h.s.innerLoad(idx)
		if ok {
			h.innerSaveMap()[idx] = true
		}
		// 失败如实压 0：旧实现恒压 1 会让脚本误判恢复成功（任务明示禁假成功）。
		h.StackPush(vm.IntValue(boolInt64(ok)))
		return true
	case vm.ELM_SYSCOM_CLEAR_INNER_SAVE:
		idx := int32(intArg(args, 0))
		var inBytes bool
		if h.s != nil {
			_, inBytes = h.s.innerSaves[idx]
		}
		existed := h.innerSaveMap()[idx] || inBytes
		delete(h.innerSaveMap(), idx)
		if h.s != nil && h.s.innerSaves != nil {
			delete(h.s.innerSaves, idx)
		}
		h.StackPush(vm.IntValue(boolInt64(existed)))
		return true
	case vm.ELM_SYSCOM_COPY_INNER_SAVE:
		from, to := int32(intArg(args, 0)), int32(intArg(args, 1))
		var srcBytes []byte
		var inBytes bool
		if h.s != nil {
			srcBytes, inBytes = h.s.innerSaves[from]
		}
		existed := h.innerSaveMap()[from] || inBytes
		if existed {
			h.innerSaveMap()[to] = true
			if inBytes && h.s != nil {
				if h.s.innerSaves == nil {
					h.s.innerSaves = make(map[int32][]byte, 4)
				}
				h.s.innerSaves[to] = append([]byte(nil), srcBytes...)
			}
		}
		h.StackPush(vm.IntValue(boolInt64(existed)))
		return true
	case vm.ELM_SYSCOM_CHECK_INNER_SAVE:
		idx := int32(intArg(args, 0))
		var inBytes bool
		if h.s != nil {
			_, inBytes = h.s.innerSaves[idx]
		}
		h.StackPush(vm.IntValue(boolInt64(h.innerSaveMap()[idx] || inBytes)))
		return true

	// --- 槽位查询 ---
	case vm.ELM_SYSCOM_GET_SAVE_CNT:
		h.StackPush(vm.IntValue(h.configuredSaveCount(false)))
		return true
	case vm.ELM_SYSCOM_GET_QUICK_SAVE_CNT:
		h.StackPush(vm.IntValue(h.configuredSaveCount(true)))
		return true
	case vm.ELM_SYSCOM_GET_SAVE_NEW_NO:
		h.StackPush(vm.IntValue(h.saveNewNo(false, args)))
		return true
	case vm.ELM_SYSCOM_GET_QUICK_SAVE_NEW_NO:
		h.StackPush(vm.IntValue(h.saveNewNo(true, args)))
		return true
	case vm.ELM_SYSCOM_GET_SAVE_EXIST, vm.ELM_SYSCOM_GET_SAVE_YEAR, vm.ELM_SYSCOM_GET_SAVE_MONTH,
		vm.ELM_SYSCOM_GET_SAVE_DAY, vm.ELM_SYSCOM_GET_SAVE_WEEKDAY, vm.ELM_SYSCOM_GET_SAVE_HOUR,
		vm.ELM_SYSCOM_GET_SAVE_MINUTE, vm.ELM_SYSCOM_GET_SAVE_SECOND, vm.ELM_SYSCOM_GET_SAVE_MILLISECOND,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_EXIST, vm.ELM_SYSCOM_GET_QUICK_SAVE_YEAR, vm.ELM_SYSCOM_GET_QUICK_SAVE_MONTH,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_DAY, vm.ELM_SYSCOM_GET_QUICK_SAVE_WEEKDAY, vm.ELM_SYSCOM_GET_QUICK_SAVE_HOUR,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_MINUTE, vm.ELM_SYSCOM_GET_QUICK_SAVE_SECOND, vm.ELM_SYSCOM_GET_QUICK_SAVE_MILLISECOND:
		h.StackPush(vm.IntValue(h.slotIntField(intArg(args, 0), op)))
		return true
	case vm.ELM_SYSCOM_GET_SAVE_TITLE, vm.ELM_SYSCOM_GET_SAVE_MESSAGE, vm.ELM_SYSCOM_GET_SAVE_FULL_MESSAGE,
		vm.ELM_SYSCOM_GET_SAVE_COMMENT, vm.ELM_SYSCOM_GET_SAVE_APPEND_DIR, vm.ELM_SYSCOM_GET_SAVE_APPEND_NAME,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_TITLE, vm.ELM_SYSCOM_GET_QUICK_SAVE_MESSAGE, vm.ELM_SYSCOM_GET_QUICK_SAVE_FULL_MESSAGE,
		vm.ELM_SYSCOM_GET_QUICK_SAVE_COMMENT, vm.ELM_SYSCOM_GET_QUICK_SAVE_APPEND_DIR, vm.ELM_SYSCOM_GET_QUICK_SAVE_APPEND_NAME:
		h.StackPush(vm.StrValue(h.slotStrField(intArg(args, 0), op)))
		return true
	case vm.ELM_SYSCOM_SET_SAVE_COMMENT, vm.ELM_SYSCOM_SET_QUICK_SAVE_COMMENT:
		// 快捷槽先转绝对号再落原生头（旧实现快捷用原始号，同号普通槽被串改）。
		quick := op == vm.ELM_SYSCOM_SET_QUICK_SAVE_COMMENT
		abs := h.absSlotNo(quick, intArg(args, 0))
		if h.slotFileExists(abs) {
			comment := stringArg(args, 1)
			h.saveCommentMap()[uint32(abs)] = comment
			if h.s != nil {
				if err := h.s.persistNativeSlotComment(int32(abs), comment); err != nil {
					core.Logf("siglus: SYSCOM.SET_SAVE_COMMENT slot %d: %v", abs, err)
				}
			}
		}
		return push0()
	case vm.ELM_SYSCOM_GET_SAVE_VALUE, vm.ELM_SYSCOM_GET_QUICK_SAVE_VALUE:
		// Rust 口径：槽 flags 从 0 起的 count 个（钳 256）拷进目标列表的 [start, start+count)。
		// 目标链经 VM 属性/列表分派（WriteIntListRef），因此 INTLISTREF 指向
		// USER_PROP/CALL_PROP 时也能正确写入；只写宿主 intLists 袋会丢值。
		if elm, ok := elementArg(args, 1); ok && len(elm) > 0 && h.s != nil && h.s.vm != nil {
			start := int(max(0, intArg(args, 2)))
			count := int(clampInt64(intArg(args, 3), 0, 256))
			quick := op == vm.ELM_SYSCOM_GET_QUICK_SAVE_VALUE
			abs := h.absSlotNo(quick, intArg(args, 0))
			if h.slotFileExists(abs) {
				vals := h.s.nativeSlotFlags(int32(abs))
				// 与旧实现一致：目标区间不足 count 的部分补 0（读侧零填充）。
				padded := make([]int32, count)
				copy(padded, vals)
				h.s.vm.WriteIntListRef(elm, start, padded)
			}
		}
		return push0()
	case vm.ELM_SYSCOM_SET_SAVE_VALUE, vm.ELM_SYSCOM_SET_QUICK_SAVE_VALUE:
		// flags[0..count) 取目标列表 [start, start+count) 合并回槽（其余位不动）。
		// 读侧同样走 VM 属性/列表分派，避免 VM 自有属性被当成宿主全局列表。
		if elm, ok := elementArg(args, 1); ok && len(elm) > 0 && h.s != nil && h.s.vm != nil {
			start := int(max(0, intArg(args, 2)))
			count := int(clampInt64(intArg(args, 3), 0, 256))
			quick := op == vm.ELM_SYSCOM_SET_QUICK_SAVE_VALUE
			abs := h.absSlotNo(quick, intArg(args, 0))
			if h.slotFileExists(abs) {
				vals := h.s.nativeSlotFlags(int32(abs))
				for len(vals) < count {
					vals = append(vals, 0)
				}
				list := h.s.vm.ReadIntListRef(elm, start, count)
				for i := 0; i < count && i < len(vals); i++ {
					vals[i] = list[i]
				}
				if err := h.s.storeNativeSlotFlags(int32(abs), vals); err != nil {
					core.Logf("siglus: SYSCOM.SET_SAVE_VALUE slot %d: %v", abs, err)
				}
			}
		}
		return push0()
	case vm.ELM_SYSCOM_GET_END_SAVE_EXIST:
		idx := intArg(args, 0)
		exists := idx >= 0 && idx < h.s.endSaveCount() && h.slotFileExists(h.s.endSaveBase()+idx)
		h.StackPush(vm.IntValue(boolInt64(exists)))
		return true
	case vm.ELM_SYSCOM_COPY_SAVE, vm.ELM_SYSCOM_COPY_QUICK_SAVE:
		quick := op == vm.ELM_SYSCOM_COPY_QUICK_SAVE
		src := h.absSlotNo(quick, intArg(args, 0))
		dst := h.absSlotNo(quick, intArg(args, 1))
		ok := dst >= 0 && h.slotFileExists(src)
		if ok && src != dst {
			h.s.slotTwinCopy(int32(src), int32(dst))
			if c, has := h.saveCommentMap()[uint32(src)]; has {
				h.saveCommentMap()[uint32(dst)] = c
			}
		}
		h.StackPush(vm.IntValue(boolInt64(ok)))
		return true
	case vm.ELM_SYSCOM_CHANGE_SAVE, vm.ELM_SYSCOM_CHANGE_QUICK_SAVE:
		// CHANGE = 双向交换（任务口径；与 COPY 的单向复制区分）。
		quick := op == vm.ELM_SYSCOM_CHANGE_QUICK_SAVE
		src := h.absSlotNo(quick, intArg(args, 0))
		dst := h.absSlotNo(quick, intArg(args, 1))
		ok := dst >= 0 && h.slotFileExists(src)
		if src == dst {
			h.StackPush(vm.IntValue(boolInt64(ok)))
			return true
		}
		if ok && h.s != nil {
			h.s.slotTwinSwap(int32(src), int32(dst))
			cm := h.saveCommentMap()
			cm[uint32(src)], cm[uint32(dst)] = cm[uint32(dst)], cm[uint32(src)]
		}
		h.StackPush(vm.IntValue(boolInt64(ok)))
		return true
	case vm.ELM_SYSCOM_DELETE_SAVE, vm.ELM_SYSCOM_DELETE_QUICK_SAVE:
		quick := op == vm.ELM_SYSCOM_DELETE_QUICK_SAVE
		abs := h.absSlotNo(quick, intArg(args, 0))
		ok := h.slotFileExists(abs)
		if ok && h.s != nil {
			h.s.slotTwinDelete(int32(abs))
			delete(h.saveCommentMap(), uint32(abs))
		}
		h.StackPush(vm.IntValue(boolInt64(ok)))
		return true

	// --- 当前存档概要 / 系统扩展值 / 总时长 ---
	case vm.ELM_SYSCOM_GET_CURRENT_SAVE_SCENE_TITLE:
		h.StackPush(vm.StrValue(h.sceneTitle))
		return true
	case vm.ELM_SYSCOM_GET_CURRENT_SAVE_MESSAGE:
		text := ""
		if h.s != nil {
			text = h.s.text
		}
		h.StackPush(vm.StrValue(text))
		return true
	case vm.ELM_SYSCOM_GET_SYSTEM_EXTRA_INT_VALUE:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true
	case vm.ELM_SYSCOM_GET_SYSTEM_EXTRA_STR_VALUE:
		h.StackPush(vm.StrValue(h.forms.systemExtraStr))
		return true
	case vm.ELM_SYSCOM_GET_TOTAL_PLAY_TIME:
		// 与 global.sav 的 PlayTime 同源（含本会话增量），不再是会话内 cfg 影子。
		if h.s != nil {
			h.StackPush(vm.IntValue(h.s.effectivePlayTime()))
		} else {
			h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		}
		return true
	case vm.ELM_SYSCOM_SET_TOTAL_PLAY_TIME:
		if h.s != nil {
			h.s.setPlayTime(intArg(args, 0))
		} else {
			h.cfgSetInt(vm.ELM_SYSCOM_GET_TOTAL_PLAY_TIME, intArg(args, 0))
		}
		return push0()
	case vm.ELM_SYSCOM_SET_RETURN_SCENE_ONCE:
		once := h.returnSceneOnce()
		once.name, once.z, once.has = stringArg(args, 0), int32(intArg(args, 1)), true
		return push0()
	case vm.ELM_SYSCOM_JOYPAD_MODE_ACTIVE:
		h.StackPush(vm.IntValue(boolInt64(h.forms.joypadModeActive)))
		return true
	case vm.ELM_SYSCOM_OPEN_JOYPAD_CONFIG:
		// 原生手柄配置窗移动端无对应实现：交宿主设置页，呈现一帧后恢复脚本。
		h.requestHost("settings")
		h.resumeAfterRedraw = true
		h.RequestProcBoundary(vm.ProcDisp)
		return push0()

	// --- REPLAY_KOE（重播最近语音：文件/角色由 voice 层跟踪，JITAN 走回播开关） ---
	case vm.ELM_SYSCOM_REPLAY_KOE:
		if h.sound.lastVoicePath != "" || h.sound.lastVoice != 0 || h.sound.lastChara != 0 {
			h.voiceReplay()
		}
		return push0()
	case vm.ELM_SYSCOM_CHECK_REPLAY_KOE:
		h.StackPush(vm.IntValue(boolInt64(h.sound.lastVoice != 0 || h.sound.lastChara != 0)))
		return true
	case vm.ELM_SYSCOM_GET_REPLAY_KOE_KOE_NO:
		h.StackPush(vm.IntValue(h.sound.lastVoice))
		return true
	case vm.ELM_SYSCOM_GET_REPLAY_KOE_CHARA_NO:
		h.StackPush(vm.IntValue(h.sound.lastChara))
		return true
	case vm.ELM_SYSCOM_CLEAR_REPLAY_KOE:
		h.sound.lastVoice, h.sound.lastChara = 0, 0
		return push0()

	// --- 窗口模式 ---
	case vm.ELM_SYSCOM_SET_WINDOW_MODE:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE, clampInt64(intArg(args, 0), 0, 1))
		return push0()
	case vm.ELM_SYSCOM_SET_WINDOW_MODE_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE, clampInt64(h.gameexeInt64("CONFIG.WINDOW_MODE", 0), 0, 1))
		return push0()
	case vm.ELM_SYSCOM_GET_WINDOW_MODE:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true
	case vm.ELM_SYSCOM_SET_WINDOW_MODE_SIZE:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE_SIZE, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_WINDOW_MODE_SIZE_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE_SIZE, 100)
		return push0()
	case vm.ELM_SYSCOM_GET_WINDOW_MODE_SIZE:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 100)))
		return true
	case vm.ELM_SYSCOM_CHECK_WINDOW_MODE_SIZE_ENABLE:
		h.StackPush(vm.IntValue(1))
		return true

	// --- 音量（有宿主字段的同步字段并通知音频层，其余只存配置） ---
	case vm.ELM_SYSCOM_SET_ALL_VOLUME:
		// ALL 与各类型独立存储：只写 ALL 总量，不覆写 per-type（Rust kira_hub 口径）。
		v := clampInt64(intArg(args, 0), 0, 255)
		h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_VOLUME, v)
		return push0()
	case vm.ELM_SYSCOM_SET_ALL_VOLUME_DEFAULT:
		v := clampInt64(h.gameexeInt64("CONFIG.VOLUME.ALL", 255), 0, 255)
		h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_VOLUME, v)
		return push0()
	case vm.ELM_SYSCOM_SET_BGM_VOLUME:
		h.setVolumeByType(0, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_KOE_VOLUME:
		h.setVolumeByType(1, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_SE_VOLUME:
		h.setVolumeByType(3, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_PCM_VOLUME:
		h.setVolumeByType(2, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_MOV_VOLUME:
		h.setVolumeByType(4, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_SOUND_VOLUME:
		h.setVolumeByType(intArg(args, 0), intArg(args, 1))
		return push0()
	case vm.ELM_SYSCOM_SET_BGM_VOLUME_DEFAULT:
		h.setVolumeByType(0, h.gameexeInt64("CONFIG.VOLUME.BGM", 255))
		return push0()
	case vm.ELM_SYSCOM_SET_KOE_VOLUME_DEFAULT:
		h.setVolumeByType(1, h.gameexeInt64("CONFIG.VOLUME.KOE", 255))
		return push0()
	case vm.ELM_SYSCOM_SET_SE_VOLUME_DEFAULT:
		h.setVolumeByType(3, h.gameexeInt64("CONFIG.VOLUME.SE", 255))
		return push0()
	case vm.ELM_SYSCOM_SET_PCM_VOLUME_DEFAULT:
		h.setVolumeByType(2, h.gameexeInt64("CONFIG.VOLUME.PCM", 255))
		return push0()
	case vm.ELM_SYSCOM_SET_MOV_VOLUME_DEFAULT:
		h.setVolumeByType(4, h.gameexeInt64("CONFIG.VOLUME.MOV", 255))
		return push0()
	case vm.ELM_SYSCOM_SET_SOUND_VOLUME_DEFAULT:
		h.setVolumeByType(intArg(args, 0), 255)
		return push0()
	case vm.ELM_SYSCOM_GET_ALL_VOLUME:
		h.StackPush(vm.IntValue(clampInt64(h.cfgGetInt(op, 255), 0, 255)))
		return true
	case vm.ELM_SYSCOM_GET_BGM_VOLUME:
		h.StackPush(vm.IntValue(h.sound.bgmVolume))
		return true
	case vm.ELM_SYSCOM_GET_KOE_VOLUME:
		h.StackPush(vm.IntValue(h.sound.voiceVolume))
		return true
	case vm.ELM_SYSCOM_GET_SE_VOLUME:
		h.StackPush(vm.IntValue(h.sound.seVolume))
		return true
	case vm.ELM_SYSCOM_GET_PCM_VOLUME:
		h.StackPush(vm.IntValue(h.getVolumeByType(2)))
		return true
	case vm.ELM_SYSCOM_GET_MOV_VOLUME:
		h.StackPush(vm.IntValue(h.getVolumeByType(4)))
		return true
	case vm.ELM_SYSCOM_GET_SOUND_VOLUME:
		h.StackPush(vm.IntValue(h.getVolumeByType(intArg(args, 0))))
		return true

	// --- 声音开关（原引擎的默认一律为开；这里只存配置，不改变音频路由） ---
	case vm.ELM_SYSCOM_SET_ALL_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_ALL_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_ONOFF, 1)
		return push0()
	case vm.ELM_SYSCOM_SET_BGM_ONOFF:
		h.setOnOffByType(0, intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_KOE_ONOFF:
		h.setOnOffByType(1, intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_PCM_ONOFF:
		h.setOnOffByType(2, intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_SE_ONOFF:
		h.setOnOffByType(3, intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_MOV_ONOFF:
		h.setOnOffByType(4, intArg(args, 0) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_SOUND_ONOFF:
		h.setOnOffByType(intArg(args, 0), intArg(args, 1) != 0)
		return push0()
	case vm.ELM_SYSCOM_SET_BGM_ONOFF_DEFAULT:
		h.setOnOffByType(0, true)
		return push0()
	case vm.ELM_SYSCOM_SET_KOE_ONOFF_DEFAULT:
		h.setOnOffByType(1, true)
		return push0()
	case vm.ELM_SYSCOM_SET_PCM_ONOFF_DEFAULT:
		h.setOnOffByType(2, true)
		return push0()
	case vm.ELM_SYSCOM_SET_SE_ONOFF_DEFAULT:
		h.setOnOffByType(3, true)
		return push0()
	case vm.ELM_SYSCOM_SET_MOV_ONOFF_DEFAULT:
		h.setOnOffByType(4, true)
		return push0()
	case vm.ELM_SYSCOM_SET_SOUND_ONOFF_DEFAULT:
		h.setOnOffByType(intArg(args, 0), true)
		return push0()
	case vm.ELM_SYSCOM_GET_ALL_ONOFF, vm.ELM_SYSCOM_GET_BGM_ONOFF, vm.ELM_SYSCOM_GET_KOE_ONOFF,
		vm.ELM_SYSCOM_GET_PCM_ONOFF, vm.ELM_SYSCOM_GET_SE_ONOFF, vm.ELM_SYSCOM_GET_MOV_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 1) != 0)))
		return true
	case vm.ELM_SYSCOM_GET_SOUND_ONOFF:
		h.StackPush(vm.IntValue(h.getOnOffByType(intArg(args, 0))))
		return true

	// --- BGMFADE / KOEMODE ---
	case vm.ELM_SYSCOM_SET_BGMFADE_VOLUME:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_BGMFADE_VOLUME, clampInt64(intArg(args, 0), 0, 255))
		return push0()
	case vm.ELM_SYSCOM_SET_BGMFADE_VOLUME_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_BGMFADE_VOLUME, clampInt64(h.gameexeInt64("CONFIG.BGMFADE_VOLUME", 192), 0, 255))
		return push0()
	case vm.ELM_SYSCOM_GET_BGMFADE_VOLUME:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 192)))
		return true
	case vm.ELM_SYSCOM_SET_BGMFADE_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_BGMFADE_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_BGMFADE_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_BGMFADE_ONOFF, boolInt64(h.gameexeBool("CONFIG.BGMFADE_ONOFF", true)))
		return push0()
	case vm.ELM_SYSCOM_GET_BGMFADE_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 1) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_KOEMODE:
		v := intArg(args, 0)
		if v < 0 || v > 2 {
			v = 0
		}
		h.cfgSetInt(vm.ELM_SYSCOM_GET_KOEMODE, v)
		return push0()
	case vm.ELM_SYSCOM_SET_KOEMODE_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_KOEMODE, 0)
		return push0()
	case vm.ELM_SYSCOM_GET_KOEMODE:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true

	// --- CHARAKOE（按角色编号的开关/音量，只存配置） ---
	case vm.ELM_SYSCOM_SET_CHARAKOE_ONOFF:
		if idx := intArg(args, 0); idx >= 0 && idx < 100000 {
			h.cfgSetInt(cfgKeyCharakoeOnOffBase+int32(idx), boolInt64(intArg(args, 1) != 0))
		}
		return push0()
	case vm.ELM_SYSCOM_SET_CHARAKOE_ONOFF_DEFAULT:
		if idx := intArg(args, 0); idx >= 0 && idx < 100000 {
			h.cfgSetInt(cfgKeyCharakoeOnOffBase+int32(idx), 1)
		}
		return push0()
	case vm.ELM_SYSCOM_GET_CHARAKOE_ONOFF:
		v := int64(0)
		if idx := intArg(args, 0); idx >= 0 && idx < 100000 {
			v = boolInt64(h.cfgGetInt(cfgKeyCharakoeOnOffBase+int32(idx), 0) != 0)
		}
		h.StackPush(vm.IntValue(v))
		return true
	case vm.ELM_SYSCOM_SET_CHARAKOE_VOLUME:
		if idx := intArg(args, 0); idx >= 0 && idx < 100000 {
			h.cfgSetInt(cfgKeyCharakoeVolBase+int32(idx), clampInt64(intArg(args, 1), 0, 255))
		}
		return push0()
	case vm.ELM_SYSCOM_SET_CHARAKOE_VOLUME_DEFAULT:
		if idx := intArg(args, 0); idx >= 0 && idx < 100000 {
			h.cfgSetInt(cfgKeyCharakoeVolBase+int32(idx), 255)
		}
		return push0()
	case vm.ELM_SYSCOM_GET_CHARAKOE_VOLUME:
		v := int64(0)
		if idx := intArg(args, 0); idx >= 0 && idx < 100000 {
			v = clampInt64(h.cfgGetInt(cfgKeyCharakoeVolBase+int32(idx), 0), 0, 255)
		}
		h.StackPush(vm.IntValue(v))
		return true

	// --- JITAN / 消息速度 / 自动模式等待（宿主暂无对应字段，只存配置） ---
	case vm.ELM_SYSCOM_SET_JITAN_NORMAL_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_JITAN_NORMAL_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF, 0)
		return push0()
	case vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_JITAN_AUTO_MODE_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_JITAN_AUTO_MODE_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF, 0)
		return push0()
	case vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_JITAN_KOE_REPLAY_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_JITAN_KOE_REPLAY_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF, 0)
		return push0()
	case vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_JITAN_SPEED:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_SPEED, clampInt64(intArg(args, 0), 100, 400))
		return push0()
	case vm.ELM_SYSCOM_SET_JITAN_SPEED_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_SPEED, 100)
		return push0()
	case vm.ELM_SYSCOM_GET_JITAN_SPEED:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 100)))
		return true
	case vm.ELM_SYSCOM_SET_MESSAGE_SPEED:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_SPEED, clampInt64(intArg(args, 0), 0, 100))
		return push0()
	case vm.ELM_SYSCOM_SET_MESSAGE_SPEED_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_SPEED, h.gameexeInt64("CONFIG.MESSAGE_SPEED", 20))
		return push0()
	case vm.ELM_SYSCOM_GET_MESSAGE_SPEED:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 20)))
		return true
	case vm.ELM_SYSCOM_SET_MESSAGE_NOWAIT:
		h.script.msgNowait = intArg(args, 0) != 0
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT, boolInt64(h.script.msgNowait))
		return push0()
	case vm.ELM_SYSCOM_SET_MESSAGE_NOWAIT_DEFAULT:
		h.script.msgNowait = h.gameexeBool("CONFIG.MESSAGE_SPEED_NOWAIT.ONOFF", false)
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT, boolInt64(h.script.msgNowait))
		return push0()
	case vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT:
		h.StackPush(vm.IntValue(boolInt64(h.script.msgNowait)))
		return true
	case vm.ELM_SYSCOM_SET_AUTO_MODE_MOJI_WAIT:
		h.auto.perCharMS = clampInt64(intArg(args, 0), 0, 500)
		h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT, h.auto.perCharMS)
		return push0()
	case vm.ELM_SYSCOM_SET_AUTO_MODE_MOJI_WAIT_DEFAULT:
		h.auto.perCharMS = 70
		h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT, 70)
		return push0()
	case vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 70)))
		return true
	case vm.ELM_SYSCOM_SET_AUTO_MODE_MIN_WAIT:
		h.auto.minWaitMS = clampInt64(intArg(args, 0), 0, 5000)
		h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT, h.auto.minWaitMS)
		return push0()
	case vm.ELM_SYSCOM_SET_AUTO_MODE_MIN_WAIT_DEFAULT:
		h.auto.minWaitMS = 300
		h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT, 300)
		return push0()
	case vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 300)))
		return true

	// --- 鼠标光标隐藏 / 滤镜色 / 对象显示 / 全局扩展 ---
	case vm.ELM_SYSCOM_SET_MOUSE_CURSOR_HIDE_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_MOUSE_CURSOR_HIDE_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF, h.s.mouseCursorHideOnDefault())
		return push0()
	case vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, h.s.mouseCursorHideOnDefault())))
		return true
	case vm.ELM_SYSCOM_SET_MOUSE_CURSOR_HIDE_TIME:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_TIME, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_MOUSE_CURSOR_HIDE_TIME_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_TIME, h.s.mouseCursorHideTimeDefault())
		return push0()
	case vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_TIME:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, h.s.mouseCursorHideTimeDefault())))
		return true
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_R:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_R, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_G:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_G, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_B:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_B, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_A:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_A, intArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_R_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_R, 0)
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_G_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_G, 0)
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_B_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_B, 0)
		return push0()
	case vm.ELM_SYSCOM_SET_FILTER_COLOR_A_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_A, 128)
		return push0()
	case vm.ELM_SYSCOM_GET_FILTER_COLOR_R:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true
	case vm.ELM_SYSCOM_GET_FILTER_COLOR_G:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true
	case vm.ELM_SYSCOM_GET_FILTER_COLOR_B:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 0)))
		return true
	case vm.ELM_SYSCOM_GET_FILTER_COLOR_A:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 128)))
		return true
	case vm.ELM_SYSCOM_SET_OBJECT_DISP_ONOFF:
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			h.cfgSetInt(cfgKeyObjectDispBase+int32(idx), boolInt64(intArg(args, 1) != 0))
		}
		return push0()
	case vm.ELM_SYSCOM_SET_OBJECT_DISP_ONOFF_DEFAULT:
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			h.cfgSetInt(cfgKeyObjectDispBase+int32(idx), 1)
		}
		return push0()
	case vm.ELM_SYSCOM_GET_OBJECT_DISP_ONOFF:
		v := int64(0)
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			v = boolInt64(h.cfgGetInt(cfgKeyObjectDispBase+int32(idx), 1) != 0)
		}
		h.StackPush(vm.IntValue(v))
		return true
	case vm.ELM_SYSCOM_SET_GLOBAL_EXTRA_SWITCH_ONOFF:
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			h.cfgSetInt(cfgKeyGlobalExtraSwBase+int32(idx), boolInt64(intArg(args, 1) != 0))
		}
		return push0()
	case vm.ELM_SYSCOM_SET_GLOBAL_EXTRA_SWITCH_ONOFF_DEFAULT:
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			h.cfgSetInt(cfgKeyGlobalExtraSwBase+int32(idx), 1)
		}
		return push0()
	case vm.ELM_SYSCOM_GET_GLOBAL_EXTRA_SWITCH_ONOFF:
		v := int64(0)
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			v = boolInt64(h.cfgGetInt(cfgKeyGlobalExtraSwBase+int32(idx), 1) != 0)
		}
		h.StackPush(vm.IntValue(v))
		return true
	case vm.ELM_SYSCOM_SET_GLOBAL_EXTRA_MODE_VALUE:
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			h.cfgSetInt(cfgKeyGlobalExtraModeBase+int32(idx), intArg(args, 1))
		}
		return push0()
	case vm.ELM_SYSCOM_SET_GLOBAL_EXTRA_MODE_VALUE_DEFAULT:
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			h.cfgSetInt(cfgKeyGlobalExtraModeBase+int32(idx), 0)
		}
		return push0()
	case vm.ELM_SYSCOM_GET_GLOBAL_EXTRA_MODE_VALUE:
		v := int64(0)
		if idx := intArg(args, 0); idx >= 0 && idx <= 3 {
			v = h.cfgGetInt(cfgKeyGlobalExtraModeBase+int32(idx), 0)
		}
		h.StackPush(vm.IntValue(v))
		return true

	// --- 其它开关类配置（存读档警告/睡眠/wipe 动画等，仅存配置） ---
	case vm.ELM_SYSCOM_SET_SAVELOAD_ALERT_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_SAVELOAD_ALERT_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF, 1)
		return push0()
	case vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 1) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_SLEEP_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SLEEP_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_SLEEP_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SLEEP_ONOFF, boolInt64(h.gameexeBool("CONFIG.SLEEP.ONOFF", false)))
		return push0()
	case vm.ELM_SYSCOM_GET_SLEEP_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_NO_WIPE_ANIME_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_NO_WIPE_ANIME_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_NO_WIPE_ANIME_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_NO_WIPE_ANIME_ONOFF, boolInt64(h.gameexeBool("CONFIG.NO_WIPE_ANIME.ONOFF", false)))
		return push0()
	case vm.ELM_SYSCOM_GET_NO_WIPE_ANIME_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_SKIP_WIPE_ANIME_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SKIP_WIPE_ANIME_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_SKIP_WIPE_ANIME_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SKIP_WIPE_ANIME_ONOFF, boolInt64(h.gameexeBool("CONFIG.SKIP_WIPE_ANIME.ONOFF", true)))
		return push0()
	case vm.ELM_SYSCOM_GET_SKIP_WIPE_ANIME_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 1) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_NO_MWND_ANIME_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_NO_MWND_ANIME_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_NO_MWND_ANIME_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_NO_MWND_ANIME_ONOFF, boolInt64(h.gameexeBool("CONFIG.NO_MWND_ANIME.ONOFF", false)))
		return push0()
	case vm.ELM_SYSCOM_GET_NO_MWND_ANIME_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_WHEEL_NEXT_MESSAGE_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_WHEEL_NEXT_MESSAGE_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_WHEEL_NEXT_MESSAGE_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_WHEEL_NEXT_MESSAGE_ONOFF, boolInt64(h.gameexeBool("CONFIG.WHEEL_NEXT_MESSAGE.ONOFF", true)))
		return push0()
	case vm.ELM_SYSCOM_GET_WHEEL_NEXT_MESSAGE_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 1) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_KOE_DONT_STOP_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_KOE_DONT_STOP_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_KOE_DONT_STOP_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_KOE_DONT_STOP_ONOFF, boolInt64(h.gameexeBool("CONFIG.KOE_DONT_STOP.ONOFF", false)))
		return push0()
	case vm.ELM_SYSCOM_GET_KOE_DONT_STOP_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_SKIP_UNREAD_MESSAGE_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_SKIP_UNREAD_MESSAGE_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF, boolInt64(h.gameexeBool("CONFIG.SKIP_UNREAD_MESSAGE.ONOFF", false)))
		return push0()
	case vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_PLAY_SILENT_SOUND_ONOFF:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_PLAY_SILENT_SOUND_ONOFF, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_PLAY_SILENT_SOUND_ONOFF_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_PLAY_SILENT_SOUND_ONOFF, 0)
		return push0()
	case vm.ELM_SYSCOM_GET_PLAY_SILENT_SOUND_ONOFF:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true

	// --- 字体 ---
	case vm.ELM_SYSCOM_SET_FONT_NAME:
		h.cfgSetStr(vm.ELM_SYSCOM_GET_FONT_NAME, stringArg(args, 0))
		return push0()
	case vm.ELM_SYSCOM_SET_FONT_NAME_DEFAULT:
		h.cfgSetStr(vm.ELM_SYSCOM_GET_FONT_NAME, h.fontDefaultName())
		return push0()
	case vm.ELM_SYSCOM_GET_FONT_NAME:
		name := ""
		if m := h.forms.strProps[syscomFormID()]; m != nil {
			name = m[vm.ELM_SYSCOM_GET_FONT_NAME]
		}
		if name == "" {
			name = h.fontDefaultName()
		}
		h.StackPush(vm.StrValue(name))
		return true
	case vm.ELM_SYSCOM_IS_FONT_EXIST:
		h.StackPush(vm.IntValue(boolInt64(h.fontExists(stringArg(args, 0)))))
		return true
	case vm.ELM_SYSCOM_SET_FONT_BOLD:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FONT_BOLD, boolInt64(intArg(args, 0) != 0))
		return push0()
	case vm.ELM_SYSCOM_SET_FONT_BOLD_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FONT_BOLD, boolInt64(h.gameexeBool("CONFIG.FONT.FUTOKU", false)))
		return push0()
	case vm.ELM_SYSCOM_GET_FONT_BOLD:
		h.StackPush(vm.IntValue(boolInt64(h.cfgGetInt(op, 0) != 0)))
		return true
	case vm.ELM_SYSCOM_SET_FONT_DECORATION:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FONT_DECORATION, clampInt64(intArg(args, 0), 0, 3))
		return push0()
	case vm.ELM_SYSCOM_SET_FONT_DECORATION_DEFAULT:
		h.cfgSetInt(vm.ELM_SYSCOM_GET_FONT_DECORATION, clampInt64(h.gameexeInt64("CONFIG.FONT.SHADOW", 2), 0, 3))
		return push0()
	case vm.ELM_SYSCOM_GET_FONT_DECORATION:
		h.StackPush(vm.IntValue(h.cfgGetInt(op, 2)))
		return true

	// --- 截图缓冲（capture buffer + PNG 落盘 + flags sidecar，见 capture.go） ---
	case vm.ELM_SYSCOM_CREATE_CAPTURE_BUFFER:
		h.forms.captureSizeW = int32(max(1, intArg(args, 0)))
		h.forms.captureSizeH = int32(max(1, intArg(args, 1)))
		h.forms.captureBuffer = nil
		return push0()
	case vm.ELM_SYSCOM_DESTROY_CAPTURE_BUFFER:
		h.forms.captureBuffer = nil
		h.forms.captureSizeW, h.forms.captureSizeH = 0, 0
		return push0()
	case vm.ELM_SYSCOM_CAPTURE_TO_CAPTURE_BUFFER:
		h.captureBufferImage()
		return push0()
	case vm.ELM_SYSCOM_SAVE_CAPTURE_BUFFER_TO_FILE:
		fileName := stringArg(args, 0)
		ext := stringArg(args, 1)
		path := captureFilePath(h.s.root, fileName, ext)
		img := h.captureBufferImage()
		if img == nil {
			h.StackPush(vm.IntValue(0))
			return true
		}
		if err := writePNG(path, img); err != nil {
			core.Logf("siglus: SAVE_CAPTURE_BUFFER_TO_FILE %q: %v", path, err)
		}
		h.saveCaptureFlagsSidecar(path, args)
		h.StackPush(vm.IntValue(1))
		return true
	case vm.ELM_SYSCOM_LOAD_FLAG_FROM_CAPTURE_FILE:
		fileName := stringArg(args, 0)
		ext := stringArg(args, 1)
		path := captureFilePath(h.s.root, fileName, ext)
		h.StackPush(vm.IntValue(boolInt64(h.loadCaptureFlagsSidecar(path, args))))
		return true
	case vm.ELM_SYSCOM_CAPTURE_AND_SAVE_BUFFER_TO_PNG:
		fileName := stringArg(args, 2)
		path := captureFilePath(h.s.root, fileName, "")
		img := h.captureFrameRGBA(false, 0, 0)
		if img != nil {
			if h.forms.captureSizeW > 0 && h.forms.captureSizeH > 0 {
				img = resizeRGBA(img, int(h.forms.captureSizeW), int(h.forms.captureSizeH))
			}
			if err := writePNG(path, img); err != nil {
				core.Logf("siglus: CAPTURE_AND_SAVE_BUFFER_TO_PNG %q: %v", path, err)
			}
			h.forms.capturePending = true
		}
		return push0()
	case vm.ELM_SYSCOM_OPEN_TWEET_DIALOG:
		h.openTweetShare()
		return push0()
	}

	// 未知/未实现的 SYSCOM 操作：走通用属性存储兜底并返回已处理，绝不判错。
	h.storeOrPushProp(syscomFormID(), op, meta, args)
	return true
}

// elementArg 取第 i 个参数的元素链（GET/SET_SAVE_VALUE 用）。
func elementArg(args []vm.Value, i int) ([]int32, bool) {
	if i >= len(args) {
		return nil, false
	}
	return args[i].AsElement()
}
