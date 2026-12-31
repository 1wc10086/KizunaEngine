// SPDX-License-Identifier: MPL-2.0

package session

// SAVEPOINT（自动/显式）与“从快照落盘”的会话侧实现。
//
// 参考 siglus_rs-main：
//   - vm.rs::build_local_save_snapshot / drain_runtime_save_load_requests；
//   - runtime/mod.rs::request_auto_savepoint / take_pending_auto_savepoint /
//     request_runtime_save / take_runtime_save_request；
//   - runtime/forms/stage.rs::start_mwnd_msg_block_if_needed。
//
// 核心语义：脚本在消息块起点（或显式 GLOBAL.SAVEPOINT）登记一个快照，之后
// SYSCOM.SAVE/QUICK_SAVE/END_SAVE 从快照写槽位，而不是序列化用户打开存读档
// 菜单、正在菜单里挑槽时的“活”状态。没有快照时保持旧的活状态行为（Flutter
// 公共 Save、旧存档读档路径不受影响）。
//
import (
	"unicode/utf8"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

// saveMessageMaxChars 是消息摘要的字符上限（Rust TNM_SAVE_MESSAGE_MAX_LEN=256）。
const saveMessageMaxChars = 256

// localSaveForms 是快照捕获的表单扩展状态（与 slotFile 的 V2 字段同源）。
type localSaveForms struct {
	cgFlags  []int32
	bgmFlags []bool
	intProps map[uint32]map[int32]int64
	strProps map[uint32]map[int32]string
	intLists map[uint32][]int32
	strLists map[uint32][]string
}

// localSaveSnapshot 是“存档点时刻”的可序列化状态。它决定 SYSCOM 存/读档
// 家族写入的 .kzs 内容；Rust 的 LocalSaveSnapshot 还携带原版 local 流，Go 用
// localStream/localExStream 单独带出，不参与 .kzs 编码。
type localSaveSnapshot struct {
	vm      vm.VMState
	stage   *stage.Snapshot
	speaker string
	// saveMsg/saveFullMsg 是消息块摘要（Rust current_save_message /
	// current_save_full_message 的快照副本）。buildLocalSaveSnapshot 置
	// saveMsg 为空，由 drainRuntimeSaveLoadRequests 在块边界回填。
	saveMsg     string
	saveFullMsg string

	sceneTitle string
	appendDir  string
	appendName string

	readFlags      map[readFlag]struct{}
	messageVisible bool
	counters       []counterSlot
	rngState       uint32
	forms          localSaveForms
	g00bufs        []string
	innerSaves     map[int32][]byte
	mouseCursor    *slotMouseCursor
	mwnd           *slotMwndState

	// localStream/localExStream 是快照时刻的原版 local/ex 流（best-effort，
	// 供 INNER_SAVE 与 .sav 孪生写入；构建失败时为 nil，不拖累快照本身）。
	localStream   []byte
	localExStream []byte
}

// --- 请求 / 排空 -----------------------------------------------------------

// requestAutoSavepoint 对应 Rust start_mwnd_msg_block_if_needed 尾部的
// `ctx.local_save_snapshot = None; ctx.request_auto_savepoint();`：
//   - 先丢弃旧快照（下一块由 drain 重建，避免旧快照被新块正文污染）；
//   - 清空当前消息摘要；
//   - dont_set_save_point（SCRIPT.SET_AUTO_SAVEPOINT_OFF）时挂起自动存档点。
//
// 由消息块起点（mwnd_text.go 的 startMwndMsgBlockIfNeeded 钩子）调用；显式
// GLOBAL.SAVEPOINT 走 buildLocalSaveSnapshot，不经过这里。
func (s *Session) requestAutoSavepoint() {
	if s == nil {
		return
	}
	s.localSaveSnapshot = nil
	s.curSaveMsg, s.curSaveFullMsg = "", ""
	s.pendingAutoSavepoint = s.host == nil || !s.host.script.dontSetSavePoint
}

// startMwndMsgBlockIfNeeded 是 mwnd_text.go 侧的消息块起点钩子：调用方把自己
// 维护的 msg_block_started 传进来，首次启动块时登记自动存档点并返回 true。
// 返回值应写回 mwndTextState.msg_block_started（清页时由调用方置 false）。
func (h *hostBridge) startMwndMsgBlockIfNeeded(started bool) bool {
	if started || h == nil || h.s == nil {
		return started
	}
	h.s.requestAutoSavepoint()
	return true
}

func (h *hostBridge) FinishMessageInstruction() {
	h.s.drainRuntimeSaveLoadRequests()
}

// takePendingAutoSavepoint 取出并清除挂起的自动存档点请求。
func (s *Session) takePendingAutoSavepoint() bool {
	if s == nil {
		return false
	}
	pending := s.pendingAutoSavepoint
	s.pendingAutoSavepoint = false
	return pending
}

// appendCurrentSaveMessage 对应 Rust syscom::append_current_save_message：
// 把接受的正文追加到当前消息摘要（256 字符封顶），并在已有快照时同步进快照。
// mwnd_text.go 在每次向当前窗追加正文后调用。
func (s *Session) appendCurrentSaveMessage(text string) {
	if s == nil || text == "" {
		return
	}
	s.curSaveMsg = appendSaveMessageCap(s.curSaveMsg, text)
	s.curSaveFullMsg = appendSaveMessageCap(s.curSaveFullMsg, text)
	if snap := s.localSaveSnapshot; snap != nil {
		snap.saveMsg = appendSaveMessageCap(snap.saveMsg, text)
		snap.saveFullMsg = appendSaveMessageCap(snap.saveFullMsg, text)
	}
}

// appendSaveMessageCap 追加并按字符数封顶（Rust truncate_to_chars 口径）。
func appendSaveMessageCap(dst, text string) string {
	out := dst + text
	if utf8.RuneCountInString(out) <= saveMessageMaxChars {
		return out
	}
	r := []rune(out)
	return string(r[:saveMessageMaxChars])
}

// buildLocalSaveSnapshot 对应 Rust build_local_save_snapshot：捕获当前状态。
// saveMsg 先置空（显式 SAVEPOINT 语义），随后由 drain 回填为当前块摘要。
func (s *Session) buildLocalSaveSnapshot() {
	if s == nil || s.vm == nil || s.host == nil {
		return
	}
	h := s.host
	h.ensureForms()
	snap := &localSaveSnapshot{
		vm:             s.vm.SnapshotState(),
		speaker:        s.speaker,
		saveMsg:        "",
		saveFullMsg:    s.curSaveFullMsg,
		sceneTitle:     h.sceneTitle,
		appendDir:      s.appendDir,
		appendName:     s.appendName,
		readFlags:      copyReadFlagSet(h.readFlags),
		messageVisible: h.messageVisible,
		rngState:       h.rngState,
		forms:          snapshotLocalForms(h),
		g00bufs:        append([]string(nil), h.forms.g00bufs...),
		innerSaves:     copyInnerSaveBytes(s.innerSaves),
		mouseCursor:    h.snapshotMouseCursor(),
		mwnd:           h.snapshotMwndText(),
	}
	for _, c := range h.counters {
		snap.counters = append(snap.counters, counterSlot{
			Elapsed: c.elapsed, Start: c.start, End: c.end, Duration: c.duration,
			Running: c.running, Real: c.real, Frame: c.frame, Loop: c.loop,
		})
	}
	if s.stage != nil {
		st := s.stage.Snapshot()
		snap.stage = &st
	}
	// 在 SAVEPOINT 时序列化原版 local 流，菜单修改舞台后仍能直接使用快照。
	if state := s.buildOriginalLocalState(); state != nil {
		state.LocalRealTime = snap.mouseCursor.ElapsedMS
		snap.localStream = format.BuildOriginalLocalStream(state)
	}
	sw, md := h.origLocalExtra()
	snap.localExStream = format.BuildOriginalLocalExStream(sw, md)
	s.localSaveSnapshot = snap
}

// clearLocalSaveSnapshot 丢弃快照（GLOBAL.CLEAR_SAVEPOINT / 读档完成 /
// 回菜单等）。对应 Rust 把 ctx.local_save_snapshot 置 None。
func (s *Session) clearLocalSaveSnapshot() {
	if s == nil {
		return
	}
	s.localSaveSnapshot = nil
	s.pendingAutoSavepoint = false
}

// HasLocalSaveSnapshot 报告快照是否存在（GLOBAL.CHECK_SAVEPOINT 等价）。
func (s *Session) HasLocalSaveSnapshot() bool {
	return s != nil && s.localSaveSnapshot != nil
}

// localSaveAvailable 对应 Rust local_save_available：快照存在或刚收到自动
// 存档点请求（尚未排空）时，SAVE/QUICK_SAVE/END_SAVE 才允许落盘。
func (s *Session) localSaveAvailable() bool {
	if s == nil {
		return false
	}
	return s.localSaveSnapshot != nil || s.pendingAutoSavepoint
}

// drainRuntimeSaveLoadRequests 对应 Rust drain_runtime_save_load_requests：
// 自动 SAVEPOINT 必须先于同一命令批次里的存/读档请求排空，这样“块起点后第
// 一条 SAVE”也有快照可写。排空后把当前块摘要回填进快照（Rust 的
// snapshot.save_msg = current_save_message）。
func (s *Session) drainRuntimeSaveLoadRequests() {
	if s == nil {
		return
	}
	if s.takePendingAutoSavepoint() {
		s.buildLocalSaveSnapshot()
		if snap := s.localSaveSnapshot; snap != nil {
			snap.saveMsg = s.curSaveMsg
		}
	}
}

// --- 快照构造辅助 ---------------------------------------------------------

func snapshotLocalForms(h *hostBridge) localSaveForms {
	var f localSaveForms
	if h == nil || h.forms == nil {
		return f
	}
	f.cgFlags = append([]int32(nil), h.forms.cgFlags...)
	f.bgmFlags = append([]bool(nil), h.forms.bgmFlags...)
	f.intProps = copyIntPropMap(h.forms.intProps)
	f.strProps = copyStrPropMap(h.forms.strProps)
	f.intLists = copyIntListMap(h.forms.intLists)
	f.strLists = copyStrListMap(h.forms.strLists)
	return f
}

func copyReadFlagSet(in map[readFlag]struct{}) map[readFlag]struct{} {
	if len(in) == 0 {
		return nil
	}
	out := make(map[readFlag]struct{}, len(in))
	for k := range in {
		out[k] = struct{}{}
	}
	return out
}

func copyInnerSaveBytes(in map[int32][]byte) map[int32][]byte {
	if len(in) == 0 {
		return nil
	}
	out := make(map[int32][]byte, len(in))
	for k, v := range in {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

func copyIntPropMap(in map[uint32]map[int32]int64) map[uint32]map[int32]int64 {
	if len(in) == 0 {
		return nil
	}
	out := make(map[uint32]map[int32]int64, len(in))
	for form, m := range in {
		mm := make(map[int32]int64, len(m))
		for k, v := range m {
			mm[k] = v
		}
		out[form] = mm
	}
	return out
}

func copyStrPropMap(in map[uint32]map[int32]string) map[uint32]map[int32]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[uint32]map[int32]string, len(in))
	for form, m := range in {
		mm := make(map[int32]string, len(m))
		for k, v := range m {
			mm[k] = v
		}
		out[form] = mm
	}
	return out
}

func copyIntListMap(in map[uint32][]int32) map[uint32][]int32 {
	if len(in) == 0 {
		return nil
	}
	out := make(map[uint32][]int32, len(in))
	for form, l := range in {
		out[form] = append([]int32(nil), l...)
	}
	return out
}

func copyStrListMap(in map[uint32][]string) map[uint32][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[uint32][]string, len(in))
	for form, l := range in {
		out[form] = append([]string(nil), l...)
	}
	return out
}
