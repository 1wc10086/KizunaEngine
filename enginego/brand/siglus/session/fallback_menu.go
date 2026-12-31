// SPDX-License-Identifier: MPL-2.0

package session

// 无配置场景时的回退菜单与会话回想（对应 Rust SyscomPendingProc 的
// OpenSyscomMenu/Save/Load/MsgBack 与宿主侧菜单流程）。
//
// Gameexe 配了 SAVE_SCENE/LOAD_SCENE/CONFIG_SCENE/CANCEL_SCENE 的作品
// 走脚本场景（见 syscom.go 菜单调用的优先分支）；没配的作品由这里接管：
//   - SAVE/LOAD：HostRequest="save"/"load" 交宿主槽位界面，脚本停在
//     waitModal，直到宿主完成存/读档后 save 代理调 afterHostSlotAction，
//     或玩家点按/右键/Esc 取消。
//   - CALL_SYSCOM_MENU：TitleMenuExposer（Dart title_layer 渲染），
//     SelectTitleItem 分派到 save/load/config/backlog/隐藏/回选/退出。
//   - CONFIG 家族使用引擎模态菜单，继续保留外层调用的等待状态。
//   - OPEN_MSG_BACK：Go 绘制历史并持有输入，关闭后恢复调用方。

import (
	"image"
	"strings"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

var _ core.TitleMenuExposer = (*Session)(nil)

// hostMenuWaitState 是回退菜单等待的一次登记。
type hostMenuWaitState struct {
	kind               string // save/load/backlog/title/config
	returns            bool   // 清除时是否向脚本压 0
	configReturnToMenu bool
}

// requestHost 发布一个宿主请求并递增 serial（同请求反复读到靠 serial 区分新旧）。
func (h *hostBridge) requestHost(req string) {
	if h.hostRequest == req && req != "" {
		// 同请求连发也递增：save→load 切换、重复打开设置都要让宿主重看一次。
	}
	h.hostRequest = req
	h.hostRequestSerial++
}

// beginHostMenuWait 进入回退菜单等待（save/load/backlog/title 共用）。
func (h *hostBridge) beginHostMenuWait(kind string, returns bool) {
	if kind == "save" || kind == "load" {
		h.requestHost(kind)
	}
	h.hostMenuWait = &hostMenuWaitState{kind: kind, returns: returns}
	h.forms.syscomMenuOpen = true
	h.waitKind = waitModal
	h.blockGen++
	h.RequestProcBoundary(vm.ProcScript)
}

// clearHostMenuWait 结束回退菜单等待并按登记压回结果（0）。
func (h *hostBridge) clearHostMenuWait() {
	w := h.hostMenuWait
	if w == nil {
		return
	}
	h.hostMenuWait = nil
	h.forms.syscomMenuOpen = false
	if w.kind == "backlog" {
		h.closeBacklogWindow()
	}
	if h.waitKind == waitModal {
		h.waitKind = waitNone
		h.blockGen++
	}
	if w.returns {
		h.StackPush(vm.IntValue(0))
	}
	h.scriptNeedsPump = true
}

// afterHostSlotAction 是与 save 代理的契约：桥接 Save/Load 完成后清回退菜单等待。
// 由 Session.Save/Load（save.go）在落盘/恢复后调用，本方法在会话锁内运行、不再加锁。
func (s *Session) afterHostSlotAction() {
	if s != nil && s.host != nil {
		s.host.clearHostMenuWait()
	}
}

func (h *hostBridge) endWaitKey(result int64) {
	_ = result
	if h.waitKind == waitKey {
		h.waitKind = waitNone
		h.blockGen++
	}
	h.waitKeyForce = false
	h.scriptNeedsPump = true
}

// --- 回想（会话级条目） ---------------------------------------------------------

type backlogUnit struct {
	speaker string
	text    string
}

const backlogCap = 500

// flushBacklogLine 封口当前回复缓冲为一条回想（空文本不建条目）。
func (h *hostBridge) flushBacklogLine() {
	if h == nil || h.forms == nil {
		return
	}
	text := strings.TrimRight(h.forms.backlogPending.text, "\n")
	speaker := h.forms.backlogPending.speaker
	h.forms.backlogPending = backlogUnit{}
	if strings.TrimSpace(text) == "" {
		return
	}
	h.forms.backlog = append(h.forms.backlog, backlogUnit{speaker: speaker, text: text})
	if len(h.forms.backlog) > backlogCap {
		// 丢最旧（交互回想只看近期对白，整表搬移在触发时才发生）。
		h.forms.backlog = append([]backlogUnit(nil), h.forms.backlog[len(h.forms.backlog)-backlogCap:]...)
	}
}

// openBacklogWindow 打开回想窗状态（OPEN_MSG_BACK 与 title BACKLOG 共用）。
func (h *hostBridge) openBacklogWindow() {
	h.stopReadSkip()
	h.flushBacklogLine()
	if len(h.forms.backlog) == 0 && h.s != nil && h.s.text != "" {
		h.forms.backlog = append(h.forms.backlog, backlogUnit{speaker: h.s.speaker, text: h.s.text})
	}
	h.forms.backlogActive = true
	h.initBacklogView()
	h.textRev++
	h.cfgSetInt(vm.ELM_SYSCOM_CHECK_MSG_BACK_OPEN, 1)
	h.syncMwndVisibility()
}

func (h *hostBridge) closeBacklogWindow() {
	if h.forms == nil {
		return
	}
	if h.forms.backlogActive {
		h.backlogView = backlogViewState{}
		if h.s.stage != nil {
			h.s.stage.SetSystemOverlay(image.Rectangle{}, 0, "")
		}
		h.textRev++
	}
	h.forms.backlogActive = false
	h.cfgSetInt(vm.ELM_SYSCOM_CHECK_MSG_BACK_OPEN, 0)
	h.syncMwndVisibility()
}

// backlogUnitsLocked 把回想条目导出为宿主文本列表（speaker 作 ID 标题）。
func (h *hostBridge) backlogUnits() []core.TextUnit {
	if h == nil || h.forms == nil || len(h.forms.backlog) == 0 {
		return nil
	}
	out := make([]core.TextUnit, len(h.forms.backlog))
	for i, u := range h.forms.backlog {
		out[i] = core.TextUnit{ID: u.speaker, Text: u.text}
	}
	return out
}

// --- TitleMenu（core.TitleMenuExposer） ------------------------------------------

func (h *hostBridge) titleMenuActive() bool {
	return h.hostMenuWait != nil && h.hostMenuWait.kind == "title"
}

// syscomFeatureEnabled 三元组门控：enable && exist；都没登记过时视为开（INIT 前的标题也画得出菜单）。
func (h *hostBridge) syscomFeatureEnabled(enableKey, existKey int32) bool {
	_, hasEnable := h.cfgHasInt(enableKey)
	_, hasExist := h.cfgHasInt(existKey)
	if !hasEnable && !hasExist {
		return true
	}
	enable := h.cfgGetInt(enableKey, 1) != 0
	exist := h.cfgGetInt(existKey, 1) != 0
	return enable && exist
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.titleMenuLocked()
}

// TitleMenuItemsLocked 在已持会话锁时取菜单项（键盘导航用）。
func (s *Session) TitleMenuItemsLocked() []core.TitleMenuItem {
	return s.titleMenuLocked()
}

func (s *Session) titleMenuLocked() []core.TitleMenuItem {
	if s.host == nil || !s.host.titleMenuActive() {
		return nil
	}
	h := s.host
	w, ht := int32(s.info.Width), int32(s.info.Height)
	if w <= 0 {
		w, ht = 1280, 720
	}
	type def struct {
		key, label          string
		enableKey, existKey int32
	}
	hideLabel := "メッセージを消す"
	if h.hideMessages || h.cfgGetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0) != 0 {
		hideLabel = "メッセージを表示"
	}
	defs := []def{
		{"save", "セーブ", vm.ELM_SYSCOM_GET_SAVE_ENABLE_FLAG, vm.ELM_SYSCOM_GET_SAVE_EXIST_FLAG},
		{"load", "ロード", vm.ELM_SYSCOM_GET_LOAD_ENABLE_FLAG, vm.ELM_SYSCOM_GET_LOAD_EXIST_FLAG},
		{"config", "設定", 0, 0},
		{"backlog", "バックログ", vm.ELM_SYSCOM_GET_MSG_BACK_ENABLE_FLAG, vm.ELM_SYSCOM_GET_MSG_BACK_EXIST_FLAG},
		{"hide_msg", hideLabel, vm.ELM_SYSCOM_GET_HIDE_MWND_ENABLE_FLAG, vm.ELM_SYSCOM_GET_HIDE_MWND_EXIST_FLAG},
		{"return_to_title", "タイトルに戻る", vm.ELM_SYSCOM_GET_RETURN_TO_MENU_ENABLE_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_MENU_EXIST_FLAG},
		{"quit", "終了", vm.ELM_SYSCOM_GET_END_GAME_ENABLE_FLAG, vm.ELM_SYSCOM_GET_END_GAME_EXIST_FLAG},
		// Rust fallback 菜单末尾固定有"关闭菜单"项（FALLBACK_CLOSE）。
		{"close", "閉じる", 0, 0},
	}
	itemW, itemH := int32(220), int32(36)
	x := (w - itemW) / 2
	y0 := ht/2 - int32(len(defs))*itemH/2
	out := make([]core.TitleMenuItem, 0, len(defs))
	for i, d := range defs {
		enabled := true
		if d.enableKey != 0 {
			enabled = h.syscomFeatureEnabled(d.enableKey, d.existKey)
		}
		out = append(out, core.TitleMenuItem{
			Key: d.key, Label: d.label, Enabled: enabled,
			X: x, Y: y0 + int32(i)*(itemH+8), Width: uint32(itemW), Height: uint32(itemH),
		})
	}
	return out
}

// SelectTitleItem 处理标题菜单点击（key 不分大小写；save/load 转宿主槽位界面并继续停等）。
func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.host.selectTitleItemLocked(key), nil
}

// selectTitleItemLocked 在已持会话锁时分派标题点击（键盘导航与 SelectTitleItem 共用）。
func (h *hostBridge) selectTitleItemLocked(key string) core.Step {
	s := h.s
	if s == nil {
		return core.StepContinue
	}
	if !h.titleMenuActive() {
		return s.step
	}
	want := strings.ToLower(strings.TrimSpace(key))
	// 宿主若不检查 Enabled 直接回传 disabled 项，引擎侧也必须拒绝——
	// 否则"没有存档时点继续/读档"仍会触发对应动作。
	for _, item := range s.titleMenuLocked() {
		if item.Key == want && !item.Enabled {
			return s.step
		}
	}
	switch want {
	case "save", "load":
		// 菜单项转交宿主对话框：等待保持（kind 切换），宿主完成槽位动作后
		// afterHostSlotAction 一次清等待并恢复脚本。
		h.hostMenuWait.kind = want
		h.requestHost(want)
		return s.pump()
	case "config":
		h.beginFallbackConfig(vm.ELM_SYSCOM_CALL_CONFIG_MENU, false)
		return s.pump()
	case "backlog":
		h.hostMenuWait.kind = "backlog"
		h.openBacklogWindow()
		return s.pump()
	case "hide_msg":
		// 与 Rust open_system_menu_fallback 一致：按当前状态切换显隐，隐藏后
		// 菜单仍可把消息窗显示回来。
		hidden := h.cfgGetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0) != 0
		h.cfgSetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, boolInt64(!hidden))
		h.syncMwndVisibility()
		h.clearHostMenuWait()
		return s.pump()
	case "return_to_title":
		// Rust fallback SystemMenu 的返回标题对应 ReturnToMenu（warning=false,
		// fade_out=true），不是 RETURN_TO_SEL：后者恢复最近选择点，会把玩家
		// 送回分支前而不是标题。
		h.clearHostMenuWait()
		h.setSyscomPending(syscomReturnToMenu, false)
		h.scriptNeedsPump = true
		return s.pump()
	case "close":
		h.clearHostMenuWait()
		return s.pump()
	case "quit":
		h.requestHost("exit")
		h.clearHostMenuWait()
		return s.pump()
	}
	return s.step
}
