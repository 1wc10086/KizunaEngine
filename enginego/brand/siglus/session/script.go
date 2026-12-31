// SPDX-License-Identifier: MPL-2.0

package session

import (
	"time"
	"unicode/utf8"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

var _ core.OptionSetter = (*Session)(nil)

const (
	optionSkipOverlay  uint32 = 1
	optionAutoMode     uint32 = 2
	optionCloseBacklog uint32 = 3
)

type autoMode struct {
	forced      bool
	perCharMS   int64
	minWaitMS   int64
	characters  int64
	waitStarted time.Time
}

func newAutoMode() autoMode {
	return autoMode{perCharMS: -1, minWaitMS: -1}
}

func (h *hostBridge) autoAdvanceDue() bool {
	a := &h.auto
	if h.script.msgNowait {
		return true
	}
	if a.waitStarted.IsZero() || (!a.forced && !h.autoModeActive()) {
		return false
	}
	perChar := a.perCharMS
	if perChar < 0 {
		perChar = h.cfgGetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT, 80)
	}
	minWait := a.minWaitMS
	if minWait < 0 {
		minWait = h.cfgGetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT, 0)
	}
	characters := a.characters
	if characters <= 0 {
		characters = int64(utf8.RuneCountInString(h.s.text))
	}
	elapsed := time.Since(a.waitStarted).Milliseconds()
	// Compare the product using division so a script-provided count and
	// delay cannot overflow when converted to a Go duration.
	return elapsed >= minWait && max(0, perChar) <= elapsed/max(1, characters)
}

// scriptState 是 SCRIPT 表单的共享状态（Rust globals.script 的移植）。
//
// 旧实现只有 22 个 op，其余 77 个落 forms.go 的 storeOrPushProp 兜底——
// 而兜底按 op 码本身存键，SET_FONT_NAME(87)/GET_FONT_NAME(88) 码不同永不
// 相遇，GET 恒返回默认，配置/标题系统场景读这些标志全读到错值。现在每个
// 字段都有唯一存储，SET/GET(EXIT) 配对。带 -1 默认哨兵的字段（msgSpeed、
// autoModeMojiWait 等）GET 原样返回 -1（脚本以此判"用系统默认"）。
// 只有确有消费者的字段接了行为（见各门控点注释），其余仅存储——
// 消息速度/字体等呈现层真值在 Flutter，Go 存值不越界生效。
type scriptState struct {
	dontSetSavePoint       bool
	ctrlDisable            bool
	notStopSkipByClick     bool
	notSkipMsgByClick      bool
	mouseCursorHideOnoff   int64
	mouseCursorHideTime    int64
	msgSpeed               int64
	msgNowait              bool
	asyncMsgMode           bool
	asyncMsgModeOnce       bool
	hideMwndDisable        bool
	msgBackDisable         bool
	msgBackOff             bool
	msgBackDispOff         bool
	cursorDispOff          bool
	cursorMoveByKeyDisable bool
	keyDisable             [256]bool
	mwndAnimeOffFlag       bool
	mwndAnimeOnFlag        bool
	koeDontStopOnFlag      bool
	koeDontStopOffFlag     bool
	shortcutDisable        bool
	quakeStopFlag          bool
	emoteMouthStopFlag     bool
	bgmfadeFlag            bool
	vsyncWaitOffFlag       bool
	skipTrigger            bool
	ignoreRFlag            bool
	cursorNo               int64
	frameActionTimeStop    bool
	stageTimeStop          bool
	fontName               string
	fontBold               int64
	fontShadow             int64
	joypadModeOverride     int64
}

func newScriptState() scriptState {
	return scriptState{
		mouseCursorHideOnoff: -1, mouseCursorHideTime: -1,
		msgSpeed: -1, fontBold: -1, fontShadow: -1, joypadModeOverride: -1, cursorNo: -1,
	}
}

// excallFontState 是 EXCALL.SCRIPT 的独立字体状态（Rust excall_state）：
// 只有字体三项 + 手柄覆盖，与全局 scriptState 互不干扰。
type excallFontState struct {
	fontName       string
	fontBold       int64
	fontShadow     int64
	joypadOverride int64
}

func newExcallFontState() excallFontState {
	return excallFontState{fontBold: -1, fontShadow: -1, joypadOverride: -1}
}

func (h *hostBridge) scriptCommand(op int32, args []vm.Value) bool {
	st := &h.script
	b := func() bool { return intArg(args, 0) != 0 }
	switch op {
	case vm.ELM_SCRIPT_SET_AUTO_SAVEPOINT_OFF:
		st.dontSetSavePoint = true
	case vm.ELM_SCRIPT_SET_AUTO_SAVEPOINT_ON:
		st.dontSetSavePoint = false
	case vm.ELM_SCRIPT_START_AUTO_MODE, vm.ELM_SCRIPT_END_AUTO_MODE:
		h.auto.forced = op == vm.ELM_SCRIPT_START_AUTO_MODE
	case vm.ELM_SCRIPT_SET_AUTO_MODE_MOJI_WAIT:
		h.auto.perCharMS = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_AUTO_MODE_MOJI_WAIT_DEFAULT:
		h.auto.perCharMS = -1
	case vm.ELM_SCRIPT_GET_AUTO_MODE_MOJI_WAIT:
		h.StackPush(vm.IntValue(h.auto.perCharMS))
	case vm.ELM_SCRIPT_SET_AUTO_MODE_MIN_WAIT:
		h.auto.minWaitMS = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_AUTO_MODE_MIN_WAIT_DEFAULT:
		h.auto.minWaitMS = -1
	case vm.ELM_SCRIPT_GET_AUTO_MODE_MIN_WAIT:
		h.StackPush(vm.IntValue(h.auto.minWaitMS))
	case vm.ELM_SCRIPT_SET_AUTO_MODE_MOJI_CNT:
		h.auto.characters = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_SKIP_DISABLE, vm.ELM_SCRIPT_SET_SKIP_ENABLE, vm.ELM_SCRIPT_SET_SKIP_DISABLE_FLAG:
		h.skipDisabled = op == vm.ELM_SCRIPT_SET_SKIP_DISABLE ||
			(op == vm.ELM_SCRIPT_SET_SKIP_DISABLE_FLAG && b())
	case vm.ELM_SCRIPT_GET_SKIP_DISABLE_FLAG:
		h.StackPush(vm.IntValue(boolInt(h.skipDisabled)))
	case vm.ELM_SCRIPT_SET_CTRL_SKIP_DISABLE:
		st.ctrlDisable = true
	case vm.ELM_SCRIPT_SET_CTRL_SKIP_ENABLE:
		st.ctrlDisable = false
	case vm.ELM_SCRIPT_SET_CTRL_SKIP_DISABLE_FLAG:
		st.ctrlDisable = b()
	case vm.ELM_SCRIPT_GET_CTRL_SKIP_DISABLE_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.ctrlDisable)))
	case vm.ELM_SCRIPT_CHECK_SKIP:
		h.StackPush(vm.IntValue(boolInt(h.scriptSkipping())))
	case vm.ELM_SCRIPT_SET_STOP_SKIP_BY_KEY_DISABLE:
		st.notStopSkipByClick = true
	case vm.ELM_SCRIPT_SET_STOP_SKIP_BY_KEY_ENABLE:
		st.notStopSkipByClick = false
	case vm.ELM_SCRIPT_SET_END_MSG_BY_KEY_DISABLE:
		st.notSkipMsgByClick = true
	case vm.ELM_SCRIPT_SET_END_MSG_BY_KEY_ENABLE:
		st.notSkipMsgByClick = false
	case vm.ELM_SCRIPT_SET_SKIP_UNREAD_MESSAGE_FLAG:
		h.skipUnread = b()
	case vm.ELM_SCRIPT_GET_SKIP_UNREAD_MESSAGE_FLAG:
		h.StackPush(vm.IntValue(boolInt(h.skipUnread)))
	case vm.ELM_SCRIPT_SET_MOUSE_CURSOR_HIDE_ONOFF:
		st.mouseCursorHideOnoff = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_MOUSE_CURSOR_HIDE_ONOFF_DEFAULT:
		st.mouseCursorHideOnoff = -1
	case vm.ELM_SCRIPT_GET_MOUSE_CURSOR_HIDE_ONOFF:
		h.StackPush(vm.IntValue(st.mouseCursorHideOnoff))
	case vm.ELM_SCRIPT_SET_MOUSE_CURSOR_HIDE_TIME:
		st.mouseCursorHideTime = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_MOUSE_CURSOR_HIDE_TIME_DEFAULT:
		st.mouseCursorHideTime = -1
	case vm.ELM_SCRIPT_GET_MOUSE_CURSOR_HIDE_TIME:
		h.StackPush(vm.IntValue(st.mouseCursorHideTime))
	case vm.ELM_SCRIPT_SET_MESSAGE_SPEED:
		st.msgSpeed = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_MESSAGE_SPEED_DEFAULT:
		st.msgSpeed = -1
	case vm.ELM_SCRIPT_GET_MESSAGE_SPEED:
		h.StackPush(vm.IntValue(st.msgSpeed))
	case vm.ELM_SCRIPT_SET_MESSAGE_NOWAIT_FLAG:
		st.msgNowait = b()
	case vm.ELM_SCRIPT_GET_MESSAGE_NOWAIT_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.msgNowait)))
	case vm.ELM_SCRIPT_SET_MSG_ASYNC_MODE_ON:
		st.asyncMsgMode, st.asyncMsgModeOnce = true, false
	case vm.ELM_SCRIPT_SET_MSG_ASYNC_MODE_ON_ONCE:
		st.asyncMsgMode, st.asyncMsgModeOnce = true, true
	case vm.ELM_SCRIPT_SET_MSG_ASYNC_MODE_OFF:
		st.asyncMsgMode, st.asyncMsgModeOnce = false, false
	case vm.ELM_SCRIPT_SET_HIDE_MWND_DISABLE:
		st.hideMwndDisable = true
	case vm.ELM_SCRIPT_SET_HIDE_MWND_ENABLE:
		st.hideMwndDisable = false
	case vm.ELM_SCRIPT_SET_MSG_BACK_DISABLE:
		st.msgBackDisable = true
	case vm.ELM_SCRIPT_SET_MSG_BACK_ENABLE:
		st.msgBackDisable = false
	case vm.ELM_SCRIPT_SET_MSG_BACK_OFF:
		st.msgBackOff = true
	case vm.ELM_SCRIPT_SET_MSG_BACK_ON:
		st.msgBackOff = false
	case vm.ELM_SCRIPT_SET_MSG_BACK_DISP_OFF:
		st.msgBackDispOff = true
	case vm.ELM_SCRIPT_SET_MSG_BACK_DISP_ON:
		st.msgBackDispOff = false
	case vm.ELM_SCRIPT_SET_MOUSE_DISP_OFF:
		st.cursorDispOff = true
	case vm.ELM_SCRIPT_SET_MOUSE_DISP_ON:
		st.cursorDispOff = false
	case vm.ELM_SCRIPT_SET_MOUSE_MOVE_BY_KEY_DISABLE:
		st.cursorMoveByKeyDisable = true
	case vm.ELM_SCRIPT_SET_MOUSE_MOVE_BY_KEY_ENABLE:
		st.cursorMoveByKeyDisable = false
	case vm.ELM_SCRIPT_SET_KEY_DISABLE:
		if vk := intArg(args, 0); vk >= 0 && vk <= 255 {
			st.keyDisable[vk] = true
		}
	case vm.ELM_SCRIPT_SET_KEY_ENABLE:
		if vk := intArg(args, 0); vk >= 0 && vk <= 255 {
			st.keyDisable[vk] = false
		}
	case vm.ELM_SCRIPT_SET_MWND_ANIME_OFF_FLAG:
		st.mwndAnimeOffFlag = b()
	case vm.ELM_SCRIPT_GET_MWND_ANIME_OFF_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.mwndAnimeOffFlag)))
	case vm.ELM_SCRIPT_SET_MWND_ANIME_ON_FLAG:
		st.mwndAnimeOnFlag = b()
	case vm.ELM_SCRIPT_GET_MWND_ANIME_ON_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.mwndAnimeOnFlag)))
	case vm.ELM_SCRIPT_SET_MWND_DISP_OFF_FLAG:
		h.hideMessages = b()
		h.syncMwndVisibility()
	case vm.ELM_SCRIPT_GET_MWND_DISP_OFF_FLAG:
		h.StackPush(vm.IntValue(boolInt(h.hideMessages)))
	case vm.ELM_SCRIPT_SET_KOE_DONT_STOP_ON_FLAG:
		st.koeDontStopOnFlag = b()
	case vm.ELM_SCRIPT_GET_KOE_DONT_STOP_ON_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.koeDontStopOnFlag)))
	case vm.ELM_SCRIPT_SET_KOE_DONT_STOP_OFF_FLAG:
		st.koeDontStopOffFlag = b()
	case vm.ELM_SCRIPT_GET_KOE_DONT_STOP_OFF_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.koeDontStopOffFlag)))
	case vm.ELM_SCRIPT_SET_SHORTCUT_ENABLE:
		st.shortcutDisable = false
	case vm.ELM_SCRIPT_SET_SHORTCUT_DISABLE:
		st.shortcutDisable = true
	case vm.ELM_SCRIPT_SET_QUAKE_STOP_FLAG:
		st.quakeStopFlag = b()
	case vm.ELM_SCRIPT_GET_QUAKE_STOP_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.quakeStopFlag)))
	case vm.ELM_SCRIPT_SET_EMOTE_MOUTH_STOP_FLAG:
		st.emoteMouthStopFlag = b()
	case vm.ELM_SCRIPT_GET_EMOTE_MOUTH_STOP_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.emoteMouthStopFlag)))
	case vm.ELM_SCRIPT_START_BGMFADE:
		st.bgmfadeFlag = true
	case vm.ELM_SCRIPT_END_BGMFADE:
		st.bgmfadeFlag = false
	case vm.ELM_SCRIPT_SET_VSYNC_WAIT_OFF_FLAG:
		st.vsyncWaitOffFlag = b()
	case vm.ELM_SCRIPT_GET_VSYNC_WAIT_OFF_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.vsyncWaitOffFlag)))
	case vm.ELM_SCRIPT_SET_SKIP_TRIGGER:
		st.skipTrigger = true
	case vm.ELM_SCRIPT_IGNORE_R_ON:
		st.ignoreRFlag = true
	case vm.ELM_SCRIPT_IGNORE_R_OFF:
		st.ignoreRFlag = false
	case vm.ELM_SCRIPT_SET_CURSOR_NO:
		st.cursorNo = intArg(args, 0)
	case vm.ELM_SCRIPT_GET_CURSOR_NO:
		h.StackPush(vm.IntValue(st.cursorNo))
	case vm.ELM_SCRIPT_SET_TIME_STOP_FLAG:
		h.timeStop = b()
	case vm.ELM_SCRIPT_GET_TIME_STOP_FLAG:
		h.StackPush(vm.IntValue(boolInt(h.timeStop)))
	case vm.ELM_SCRIPT_SET_COUNTER_TIME_STOP_FLAG:
		h.counterTimeStop = b()
	case vm.ELM_SCRIPT_GET_COUNTER_TIME_STOP_FLAG:
		h.StackPush(vm.IntValue(boolInt(h.counterTimeStop)))
	case vm.ELM_SCRIPT_SET_FRAME_ACTION_TIME_STOP_FLAG:
		st.frameActionTimeStop = b()
	case vm.ELM_SCRIPT_GET_FRAME_ACTION_TIME_STOP_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.frameActionTimeStop)))
	case vm.ELM_SCRIPT_SET_STAGE_TIME_STOP_FLAG:
		st.stageTimeStop = b()
	case vm.ELM_SCRIPT_GET_STAGE_TIME_STOP_FLAG:
		h.StackPush(vm.IntValue(boolInt(st.stageTimeStop)))
	case vm.ELM_SCRIPT_SET_FONT_NAME:
		st.fontName = stringArg(args, 0)
	case vm.ELM_SCRIPT_SET_FONT_NAME_DEFAULT:
		st.fontName = ""
	case vm.ELM_SCRIPT_GET_FONT_NAME:
		h.StackPush(vm.StrValue(st.fontName))
	case vm.ELM_SCRIPT_SET_FONT_BOLD:
		st.fontBold = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_FONT_BOLD_DEFAULT:
		st.fontBold = -1
	case vm.ELM_SCRIPT_GET_FONT_BOLD:
		h.StackPush(vm.IntValue(st.fontBold))
	case vm.ELM_SCRIPT_SET_FONT_SHADOW:
		st.fontShadow = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_FONT_SHADOW_DEFAULT:
		st.fontShadow = -1
	case vm.ELM_SCRIPT_GET_FONT_SHADOW:
		h.StackPush(vm.IntValue(st.fontShadow))
	case vm.ELM_SCRIPT_SET_JOYPAD_MODE_OVERRIDE:
		st.joypadModeOverride = intArg(args, 0)
	case vm.ELM_SCRIPT_RESET_JOYPAD_MODE_OVERRIDE:
		st.joypadModeOverride = -1
	case vm.ELM_SCRIPT_GET_JOYPAD_MODE_OVERRIDE:
		h.StackPush(vm.IntValue(st.joypadModeOverride))
	default:
		return false
	}
	return true
}

// excallScriptCommand 是 EXCALL.SCRIPT 的独立分派（只有字体三项 + 手柄
// 覆盖，状态与全局 SCRIPT 分开存，Rust dispatch_excall 同构）。
func (h *hostBridge) excallScriptCommand(op int32, args []vm.Value) bool {
	st := &h.excallFont
	switch op {
	case vm.ELM_SCRIPT_SET_FONT_NAME:
		st.fontName = stringArg(args, 0)
	case vm.ELM_SCRIPT_SET_FONT_NAME_DEFAULT:
		st.fontName = ""
	case vm.ELM_SCRIPT_GET_FONT_NAME:
		h.StackPush(vm.StrValue(st.fontName))
	case vm.ELM_SCRIPT_SET_FONT_BOLD:
		st.fontBold = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_FONT_BOLD_DEFAULT:
		st.fontBold = -1
	case vm.ELM_SCRIPT_GET_FONT_BOLD:
		h.StackPush(vm.IntValue(st.fontBold))
	case vm.ELM_SCRIPT_SET_FONT_SHADOW:
		st.fontShadow = intArg(args, 0)
	case vm.ELM_SCRIPT_SET_FONT_SHADOW_DEFAULT:
		st.fontShadow = -1
	case vm.ELM_SCRIPT_GET_FONT_SHADOW:
		h.StackPush(vm.IntValue(st.fontShadow))
	case vm.ELM_SCRIPT_SET_JOYPAD_MODE_OVERRIDE:
		st.joypadOverride = intArg(args, 0)
	case vm.ELM_SCRIPT_RESET_JOYPAD_MODE_OVERRIDE:
		st.joypadOverride = -1
	case vm.ELM_SCRIPT_GET_JOYPAD_MODE_OVERRIDE:
		h.StackPush(vm.IntValue(st.joypadOverride))
	default:
		return false
	}
	return true
}

// scriptSkipping 对应 Rust runtime_is_skipping（eng_etc.cpp::tnm_is_skipping）
// 的严格次序：
//
//	msg_back_open → false；ctrl_disable → false；Ctrl 跳过 → true；
//	skip_disable → false；最后 skip_trigger / read_skip。
//
// Go 用宿主覆盖层 skipPressed 表达 Ctrl 跳过；聚焦编辑框时抑制（Rust
// runtime_ctrl_skip_flags 的 focused_editbox 分支）。skipByTrigger 是
// SET_SKIP_TRIGGER 的激活态（armed 标志是 script.skipTrigger）。read_skip
// 取 SYSCOM READ_SKIP 三元组的有效态，与 CHECK_READ_SKIP_ENABLE 同口径。
func (h *hostBridge) scriptSkipping() bool {
	if h.forms != nil && h.forms.backlogActive {
		return false
	}
	if h.script.ctrlDisable {
		return false
	}
	if h.ctrlSkipActive() {
		return true
	}
	if h.skipDisabled {
		return false
	}
	return h.skipByTrigger || h.readSkipActive()
}

// ctrlSkipActive 是 Ctrl 跳过覆盖层；编辑框聚焦时无效（Rust 的
// focused_editbox 抑制），无覆盖层时直接返回 false。
func (h *hostBridge) ctrlSkipActive() bool {
	if !h.skipPressed {
		return false
	}
	if h.forms == nil {
		return true
	}
	for _, eb := range h.forms.editboxes {
		if eb != nil && eb.focused {
			return false
		}
	}
	return true
}

// readSkipActive 对应 Rust syscom.read_skip.onoff 的有效态：
// enable && exist && (skip_unread || 当前句已读)。
// Runtime skip permission combines the script override and the player's
// config. A config menu can change its flag while a message is on screen.
func (h *hostBridge) allowsUnreadSkip() bool {
	return h.skipUnread || h.cfgGetInt(vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF, 0) != 0
}

func (h *hostBridge) readSkipActive() bool {
	return h.checkSyscomFeature(vm.ELM_SYSCOM_CHECK_READ_SKIP_ENABLE) &&
		h.cfgGetInt(vm.ELM_SYSCOM_GET_READ_SKIP_ONOFF_FLAG, 0) != 0 &&
		(h.allowsUnreadSkip() || !h.unreadFlag)
}

func (s *Session) SetOption(key uint32, value bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.host
	if h == nil {
		return
	}
	switch key {
	case optionSkipOverlay:
		h.setReadSkip(value)
	case optionAutoMode:
		h.setAutoMode(value)
	case optionCloseBacklog:
		if value && h.hostMenuWait != nil && h.hostMenuWait.kind == "backlog" {
			h.clearHostMenuWait()
		}
	}
}
