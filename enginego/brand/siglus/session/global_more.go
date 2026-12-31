// SPDX-License-Identifier: MPL-2.0

package session

// GLOBAL 根操作补齐（对应 Rust runtime/forms/global.rs 的 dispatch_global_form
// 中尚未移植的根级分支：OWARI/RETURNMENU/NAMAE、SAVEPOINT/SELPOINT 快照、
// CAPTURE、FOG、SELBTN、SET/GET_MWND、MESSAGE_BOX、CLEAR/INSERT_MSGBK 与
// 一组 push-ok 的消息命令）。入口由 globalCommand 的 default 分支在
// voiceCommand 之前接入，未识别的 op 返回 false 交回原有回退链。
//
// 两处与 Rust 的刻意差异（不要"修好"）：
//   - JUMP/FARCALL 在 Rust 里是 vm.rs 的 exec_builtin_scene_form（VM 级拦截，
//     form 分发根本到不了），global.rs 没有表单级分支。Go VM 没有对应的
//     拦截与公共 Jump/FarCall API，宿主层用 pendingScene 硬做语义不对，故
//     这里返回 false（见文件尾说明），留待 VM 批补拦截。
//   - SELPOINT 不是 RestoreLastSelPoint：Rust vm.rs 是"清空选择点栈并把当前
//     位置压为唯一选择点"（恢复靠后续 CHECK/显式恢复路径）。早期 brief 写
//     RestoreLastSelPoint 是笔误，以 Rust 为准：ClearSelPoints+StackSelPoint。

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// --- 参数小工具（Rust global.rs 的 named_i64/global_message_arg_str 等价） ---

// lastStringArg 取最后一个字符串参数（Rust global_message_arg_str：逆序找首个
// 字符串，NamedArg 先 unwrap）。MESSAGE_BOX/NAMAE 的文本都走这条路径。
func lastStringArg(args []vm.Value) (string, bool) {
	for i := len(args) - 1; i >= 0; i-- {
		if s, ok := args[i].AsStr(); ok {
			return s, true
		}
	}
	return "", false
}

// namedIntArg 按具名参数 id 取整数（Rust named_i64）。
func namedIntArg(args []vm.Value, id int32) (int64, bool) {
	for _, a := range args {
		if a.Kind == vm.VNamed && a.Name == id {
			if n, ok := a.AsI64(); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func namedIntOr0(args []vm.Value, id int32) int64 {
	n, _ := namedIntArg(args, id)
	return n
}

// namedStrArg 按具名参数 id 取字符串，缺省空串。
func namedStrArg(args []vm.Value, id int32) string {
	for _, a := range args {
		if a.Kind == vm.VNamed && a.Name == id {
			if s, ok := a.AsStr(); ok {
				return s
			}
		}
	}
	return ""
}

// positionalArgs 只留位置参数（剔除具名参数），供 INSERT_MSGBK_IMG 等
// "按位置取参"的命令用（Rust 的 args.iter().filter(非 NamedArg)）。
func positionalArgs(args []vm.Value) []vm.Value {
	out := make([]vm.Value, 0, len(args))
	for _, a := range args {
		if a.Kind != vm.VNamed {
			out = append(out, a)
		}
	}
	return out
}

func (h *hostBridge) gmVM() *vm.VM {
	if h.s == nil {
		return nil
	}
	return h.s.vm
}

// --- 主入口 -------------------------------------------------------------------

// globalMoreCommand 处理 GLOBAL 根 ops 中 globalCommand 尚未覆盖的部分。
// op 是链首元素码（DispatchForm 已剥离 FM_GLOBAL 前缀）；meta.Element 可能是
// 完整链（如 [ELM_GLOBAL___FOG_X_EVE, ELM_INTEVENT_SET]），子操作在 Element[1]。
// 返回 true 表示已处理（已按 Rust 语义压栈/等待/记录状态）。
func (h *hostBridge) globalMoreCommand(op int32, args []vm.Value, meta vm.CallMeta) bool {
	if h == nil {
		return false
	}
	if h.forms == nil {
		h.forms = newFormState()
	}
	if len(meta.Element) == 0 && h.s != nil && h.s.vm != nil {
		// 接线进 globalCommand（其签名只有 op/args/retForm）时，完整 meta 只能
		// 从 VM 当前调用里回收；拿不到则保留调用方给的 AlID/RetForm。
		if m := h.s.vm.CurrentCall(); len(m.Element) > 0 {
			meta = m
		}
	}

	switch op {
	case vm.ELM_GLOBAL_OWARI:
		// Rust: pending EndGame（无警告/无音效/无淡出）+ Script proc 边界，
		// 不压栈；宿主在下一个 pump 消费 syscomPending 后退出游戏。
		h.forms.syscomPending = syscomEndGame
		h.forms.syscomMenuOpen = false
		h.RequestProcBoundary(vm.ProcScript)
		return true

	case vm.ELM_GLOBAL_RETURNMENU:
		// Rust 三重载刻意不同：无参→ReturnToMenu(淡出)；
		// (scene)/(scene,z)→RestartScene(警告/存档路径)。不能混为一谈。
		hasScene := false
		var scene string
		var z int32
		if len(args) > 0 {
			if s, ok := args[0].AsStr(); ok {
				hasScene = true
				scene = s
				z = int32(intArg(args, 1))
			}
		}
		if hasScene {
			// Rust global.rs：带场景的 RETURNMENU 走 SCENESTART 警告 + 全局
			// 存档路径（setSyscomPending 才能把 warning 写入 pendingInfo）。
			h.setSyscomRestart(scene, z, true)
		} else {
			h.setSyscomPending(syscomReturnToMenu, false)
		}
		h.forms.syscomMenuOpen = false
		h.RequestProcBoundary(vm.ProcScript)
		return true

	case vm.ELM_GLOBAL_NAMAE:
		// Rust: 把名字旗引用解析成 str-list 元素链压回脚本（读写同一槽位）。
		name, _ := lastStringArg(args)
		if listForm, idx, ok := namaeFlagTarget(name); ok {
			h.StackPush(vm.ElementValue([]int32{listForm, vm.ElmArray, idx}))
		} else {
			// Rust 记错误并压空元素、不中断；Go 同理（空元素由 VM 按缺省处理）。
			core.Logf("siglus: GLOBAL.NAMAE invalid name flag %q", name)
			h.StackPush(vm.ElementValue(nil))
		}
		return true

	// --- SAVEPOINT / SELPOINT（Rust vm.rs 的 VM 级处理在 Go 走 vm_api 快照） ---

	case vm.ELM_GLOBAL_SAVEPOINT:
		// The live instruction returns 0. Both saved representations
		// must resume with 1 still on the VM operand stack.
		if v := h.gmVM(); v != nil {
			v.MakeSavePoint(h.s.buildLocalSaveSnapshot)
		}
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_GLOBAL_CLEAR_SAVEPOINT:
		// Rust 同时清 save_point 与 local_save_snapshot。
		if v := h.gmVM(); v != nil {
			v.ClearSavePoint()
		}
		if h.s != nil {
			h.s.clearLocalSaveSnapshot()
		}
		return true
	case vm.ELM_GLOBAL_CHECK_SAVEPOINT:
		// Rust 查 local save 快照是否存在（非空流）。Go 以会话快照是否存在为准。
		n := int64(0)
		if h.s != nil && h.s.HasLocalSaveSnapshot() {
			n = 1
		}
		h.StackPush(vm.IntValue(n))
		return true
	case vm.ELM_GLOBAL_SELPOINT:
		// 清栈后把当前位置压为唯一选择点（Rust vm.rs SELPOINT 分支），
		// 不是恢复最后一个选择点。
		if v := h.gmVM(); v != nil {
			v.ClearSelPoints()
			v.StackSelPoint()
		}
		return true
	case vm.ELM_GLOBAL_CLEAR_SELPOINT:
		if v := h.gmVM(); v != nil {
			v.ClearSelPoints()
		}
		return true
	case vm.ELM_GLOBAL_STACK_SELPOINT:
		if v := h.gmVM(); v != nil {
			v.StackSelPoint()
		}
		return true
	case vm.ELM_GLOBAL_DROP_SELPOINT:
		if v := h.gmVM(); v != nil {
			v.DropSelPoint()
		}
		return true
	case vm.ELM_GLOBAL_CHECK_SELPOINT:
		// Rust 压 1/0（栈非空），不是深度；用 SelPointDepth() 判空即可。
		n := int64(0)
		if v := h.gmVM(); v != nil && v.SelPointDepth() > 0 {
			n = 1
		}
		h.StackPush(vm.IntValue(n))
		return true

	// --- CAPTURE ---------------------------------------------------------------

	case vm.ELM_GLOBAL_CAPTURE:
		h.prepareThumbCapture(capturePriorCapture)
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FREE:
		h.freeThumbCapture(capturePriorCapture)
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FOR_OBJECT_FREE:
		if h.s != nil && h.s.stage != nil {
			h.s.stage.ClearCaptureForObject()
		}
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FREE_FOR_TWEET:
		h.forms.captureForTweet = false
		h.forms.tweetImage = nil
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FROM_FILE:
		// Rust 解析失败直接 panic；Go 只记日志，避免损坏/缺失资源让整场
		// 脚本假死在 fault 上（与既有取舍一致）。
		file := stringArg(args, 0)
		if !h.captureThumbFromImageFile(file) {
			core.Logf("siglus: GLOBAL.CAPTURE_FROM_FILE cannot resolve %q under %q", file, h.captureRoot())
		}
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FOR_OBJECT:
		hasRange, endOrder, endLayer := captureNamedRange(args)
		if h.s == nil || h.s.stage == nil || !h.s.stage.CaptureForObject(hasRange, endOrder, endLayer) {
			core.Logf("siglus: GLOBAL.CAPTURE_FOR_OBJECT capture failed")
		}
		h.forms.capturePending = true
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FOR_TWEET:
		// Capture the presented scene before the next script instruction can change it.
		h.forms.captureForTweet = true
		h.RequestProcBoundary(vm.ProcDisp)
		h.StackPush(vm.IntValue(0))
		return true
	case vm.ELM_GLOBAL_CAPTURE_FOR_LOCAL_SAVE:
		captureTime := h.captureForLocalSave(args)
		h.StackPush(vm.IntValue(captureTime))
		return true

	// --- FOG -------------------------------------------------------------------

	case vm.ELM_GLOBAL___FOG_NAME:
		h.globalFogName(meta, args)
		return true
	case vm.ELM_GLOBAL___FOG_X:
		// Rust 用 ret_form != 0 区分读/写（不是 AlID）：非零返回形态读
		// x_event.value，否则写入并立即 frame() 更新 scroll_x。
		ev := h.fogXEvent()
		if meta.RetForm != 0 {
			h.StackPush(vm.IntValue(int64(ev.value)))
		} else {
			ev.setValue(int32(intArg(args, 0)))
			ev.frame()
			h.syncFogToStage()
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_GLOBAL___FOG_NEAR:
		st := h.fogScalars()
		if meta.RetForm != 0 {
			h.StackPush(vm.IntValue(int64(st.near)))
		} else {
			st.near = float32(intArg(args, 0))
			h.syncFogToStage()
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_GLOBAL___FOG_FAR:
		st := h.fogScalars()
		if meta.RetForm != 0 {
			h.StackPush(vm.IntValue(int64(st.far)))
		} else {
			st.far = float32(intArg(args, 0))
			h.syncFogToStage()
			h.pushDefault(meta.RetForm)
		}
		return true
	case vm.ELM_GLOBAL___FOG_X_EVE:
		h.globalFogXEve(meta, args)
		return true

	// --- SELBTN ------------------------------------------------------------------

	case vm.ELM_GLOBAL_SELBTN_READY, vm.ELM_GLOBAL_SELBTN_CANCEL_READY,
		vm.ELM_GLOBAL_SELBTN, vm.ELM_GLOBAL_SELBTN_CANCEL, vm.ELM_GLOBAL_SELBTN_START:
		h.globalSelbtnCommand(op, args)
		return true
	case vm.ELM_GLOBAL_SEL_IMAGE:
		// Rust 没有分派分支（constants 里只有码值），直接返回 false 交 VM 报错；
		// 这里只记录后返回 true，避免脚本因一个未实现的图片选中命令整场 fault。
		h.selbtnState().selImage = true
		return true

	// --- MWND --------------------------------------------------------------------

	case vm.ELM_GLOBAL_SET_MWND:
		h.globalSetMwnd(false, meta, args)
		return true
	case vm.ELM_GLOBAL_SET_SEL_MWND:
		h.globalSetMwnd(true, meta, args)
		return true
	case vm.ELM_GLOBAL_GET_MWND:
		// curMwndNo 初值 -1 与 Rust None→-1 一致；无条件压栈（VOID 形态由 VM 清栈）。
		h.StackPush(vm.IntValue(h.forms.curMwndNo))
		return true
	case vm.ELM_GLOBAL_GET_SEL_MWND:
		h.StackPush(vm.IntValue(h.forms.curSelMwndNo))
		return true

	// --- 消息系统 ------------------------------------------------------------------

	case vm.ELM_GLOBAL_MESSAGE_BOX:
		// Rust request_system_messagebox_no_return(17,false,text,[OK=0]) 是模态
		// 等待、不当场压栈。结果由 syscom 批的 SubmitYesNo 按 prompt.returns
		// 在解除等待时压栈（契约见 formstate.go 的 promptState 注释）。
		text, _ := lastStringArg(args)
		h.forms.prompt = promptState{
			kind:    promptOK,
			text:    text,
			buttons: []promptButton{{Label: "OK", Value: 0}},
			returns: meta.RetForm != int64(vm.FM_VOID),
		}
		h.waitKind = waitModal
		h.blockGen++
		return true

	case vm.ELM_GLOBAL_CLEAR_MSGBK:
		if h.forms.msgbk != nil {
			h.forms.msgbk.clear()
		}
		h.pushDefault(meta.RetForm)
		return true

	case vm.ELM_GLOBAL_INSERT_MSGBK_IMG:
		// Rust 转发 tnm_msg_back_add_pct(file,x,0)：两个重载 (str)/(str,int)，
		// y 恒 0；空文件名不建条目（add_pct 返回 false）但仍压 ok。
		pos := positionalArgs(args)
		file := ""
		if len(pos) > 0 {
			file, _ = pos[0].AsStr()
		}
		var x int64
		if len(pos) > 1 {
			x, _ = pos[1].AsI64()
		}
		if file != "" {
			h.msgbkAppend(msgbkEntry{kind: 1, file: file, x: int32(x)})
		}
		h.pushDefault(meta.RetForm)
		return true

	// --- 消息窗状态命令（SIZE/COLOR/RUBY/INDENT/SLIDE 落到当前 MWND 文本状态） ---
	case vm.ELM_GLOBAL_SIZE:
		h.currentMwndText().sizeOverride = int32(intArg(args, 0))
		h.textRev++
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_GLOBAL_COLOR:
		st := h.currentMwndText()
		if len(args) >= 3 {
			st.colorOverride = [3]int32{int32(intArg(args, 0)), int32(intArg(args, 1)), int32(intArg(args, 2))}
			st.hasColor = true
			h.textRev++
		}
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_GLOBAL_RUBY:
		h.mwndRuby(args)
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_GLOBAL_INDENT:
		h.mwndIndent(args)
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_GLOBAL_START_SLIDE_MSG:
		st := h.currentMwndText()
		st.slideEnabled = true
		st.slideTimeMS = intArg(args, 0)
		st.slideStart = time.Now()
		h.textRev++
		h.pushDefault(meta.RetForm)
		return true
	case vm.ELM_GLOBAL_END_SLIDE_MSG:
		st := h.currentMwndText()
		st.slideEnabled = false
		st.slideTimeMS = 0
		h.textRev++
		h.pushDefault(meta.RetForm)
		return true

	// --- push-ok 消息命令（Rust dispatch_global_message_command 末尾一组） ------
	// 无脚本可见副作用（窗口同步/渲染批由舞台接管），但必须返回 true 并
	// 压 ok，否则 VM 会把整条命令判为未处理错误。MULTI_MSG 不清正文，
	// 与 append 语义一致。
	case vm.ELM_GLOBAL_CLEAR_FACE,
		vm.ELM_GLOBAL_SET_FACE,
		vm.ELM_GLOBAL_MSGBTN,
		vm.ELM_GLOBAL_MULTI_MSG,
		vm.ELM_GLOBAL_NEXT_MSG,
		vm.ELM_GLOBAL_CLEAR_INDENT,
		vm.ELM_GLOBAL_REP_POS,
		vm.ELM_GLOBAL_SET_WAKU:
		h.pushDefault(meta.RetForm)
		return true
	}

	// 故意不处理（返回 false）：
	//   - ELM_GLOBAL_JUMP / ELM_GLOBAL_FARCALL：Rust 在 vm.rs
	//     exec_builtin_scene_form 做 VM 级拦截，global.rs 无表单分支；
	//     Go VM 既无拦截也无公共跳转 API，宿主层硬用 pendingScene 替换
	//     场景语义不对（FARCALL 还要回调用栈），等 VM 批补。
	return false
}

// --- CAPTURE_FROM_FILE -----------------------------------------------------------

func (h *hostBridge) captureRoot() string {
	if h.s == nil {
		return ""
	}
	return h.s.root
}

// captureFromFileOK 判断 file 是否在游戏根目录下真实存在（大小写敏感 Stat）。
// 脚本给的路径可能是 Windows 反斜杠写法，先统一成系统分隔符再做越界检查。
func (h *hostBridge) captureFromFileOK(file string) bool {
	root := strings.TrimSpace(h.captureRoot())
	if root == "" || file == "" {
		return false
	}
	root = filepath.Clean(root)
	rel := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(file, "\\", "/")))
	if filepath.IsAbs(rel) {
		return false
	}
	target := filepath.Join(root, rel)
	relToRoot, err := filepath.Rel(root, target)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return false
	}
	info, err := os.Stat(target)
	return err == nil && info.Mode().IsRegular()
}

// --- FOG ---------------------------------------------------------------------------

// fogScalarState 存 __FOG_NEAR/__FOG_FAR（formstate 没有这两个字段，走 extra）。
// Rust 的 FogGlobalState 用 f32：读回 `near as i64`、存档写 `near as i32`，
// 这里同样存 float32，避免超过 2^24 的整数读回时与参考实现不一致。
type fogScalarState struct {
	near, far float32
}

func (h *hostBridge) fogScalars() *fogScalarState {
	return formExtra[*fogScalarState](h, "fogScalars", func() *fogScalarState {
		return &fogScalarState{}
	})
}

func (h *hostBridge) fogXEvent() *intEventState {
	if h.forms.fogXEv == nil {
		h.forms.fogXEv = newIntEvent(0)
	}
	h.trackEvent(h.forms.fogXEv)
	return h.forms.fogXEv
}

// fogStageRuntime 返回持有共享图片仓库的舞台形态：主舞台优先，其次
// EXCALL 独立舞台（两者共用 pictureStore，纹理只需解一次）。
func (h *hostBridge) fogStageRuntime() *stage.Runtime {
	if h == nil || h.s == nil {
		return nil
	}
	if h.s.stage != nil {
		return h.s.stage
	}
	return h.s.excall
}

// loadFogTexture 让舞台按 G00 名字解析雾纹理（Rust images.load_g00）。
// 没有舞台或图片不存在时返回 false。
func (h *hostBridge) loadFogTexture(name string) bool {
	rt := h.fogStageRuntime()
	return rt != nil && rt.SetFogTexture(name)
}

// syncFogToStage 把会话侧 FogGlobalState 镜到舞台渲染器：名字/纹理、
// near/far、X 事件总和（scroll_x）与默认灰雾色。每帧调用一次即与 Rust
// globals.tick_frame 的 fog_global.frame() 同频。
func (h *hostBridge) syncFogToStage() {
	if h == nil || h.s == nil {
		return
	}
	st := h.fogScalars()
	ev := h.fogXEvent()
	var scroll float32
	if ev != nil {
		scroll = float32(ev.totalValue())
	}
	rt := h.fogStageRuntime()
	if rt == nil {
		return
	}
	rt.SetFogTexture(h.forms.fogName)
	rt.SetFogParams(st.near, st.far, scroll, stage.DefaultFogColor)
	if h.s.excall != nil && h.s.excall != rt {
		h.s.excall.SetFogTexture(h.forms.fogName)
		h.s.excall.SetFogParams(st.near, st.far, scroll, stage.DefaultFogColor)
	}
}

// globalFogName 对应 Rust dispatch_global_fog_command 的 __FOG_NAME 分支：
// ret_form 为 STR 时读名字；否则赋值（取第一个字符串参数）并重置整个 fog
// 状态。Rust 先 fog_global = Default::default()，再尝试加载纹理，只有加载
// 成功才写回 name/enabled/texture_image_id（失败时连名字一起留在空值）。
func (h *hostBridge) globalFogName(meta vm.CallMeta, args []vm.Value) {
	if meta.RetForm == int64(vm.FM_STR) {
		h.StackPush(vm.StrValue(h.forms.fogName))
		return
	}
	h.forms.fogName = ""
	h.fogXEvent().reinit()
	st := h.fogScalars()
	st.near, st.far = 0, 0
	if name := stringArg(args, 0); name != "" {
		if h.loadFogTexture(name) {
			h.forms.fogName = name
		} else {
			core.Logf("siglus: GLOBAL.__FOG_NAME failed to load fog texture %q", name)
		}
	}
	h.syncFogToStage()
	h.pushDefault(meta.RetForm)
}

// globalFogXEve 对应 Rust 的 __FOG_X_EVE 分支：子操作在元素链 [1]（SET/
// SET_REAL/LOOP(_REAL)/TURN(_REAL)/END/WAIT/WAIT_KEY/CHECK），参数就是脚本
// 实参。没有子操作码或未知子操作时与 Rust 一样静默返回。
func (h *hostBridge) globalFogXEve(meta vm.CallMeta, args []vm.Value) {
	ev := h.fogXEvent()
	if len(meta.Element) < 2 {
		return
	}
	waitKey, isWait, ok := runIntEventOp(ev, meta.Element[1], args)
	if !ok {
		return
	}
	if isWait {
		// Rust WAIT→wait_fog_x_event(false,false)，WAIT_KEY→(true,true)：
		// 只有 WAIT_KEY 在等待结束时压返回值（Go 的 returns 参数）。
		h.startEventWait(ev, waitKey, waitKey)
		return
	}
	if meta.Element[1] == vm.ELM_INTEVENT_CHECK {
		n := int64(0)
		if ev.checkEvent() {
			n = 1
		}
		h.StackPush(vm.IntValue(n))
	}
	// SET/LOOP/TURN/END 与 Rust 一样不压栈。
}

// --- MWND --------------------------------------------------------------------------

func isMwndArrayCode(code int32) bool {
	// Rust is_element_array: ELM_ARRAY 或 -1；Go 的 ElmArray 规范值就是 -1。
	return code == vm.ElmArray
}

func globalStageAliasIndex(code int32) (int64, bool) {
	switch code {
	case vm.ELM_GLOBAL_BACK:
		return 0, true
	case vm.ELM_GLOBAL_FRONT:
		return 1, true
	case vm.ELM_GLOBAL_NEXT:
		return 2, true
	}
	return 0, false
}

// mwndRefFromElement 解析 MWND 元素引用（Rust mwnd_ref_from_element 等价）：
// 别名形态 [BACK|FRONT|NEXT, ELM_STAGE_MWND, ARRAY, no] 与规范形态
// [ELM_GLOBAL_STAGE, ARRAY, stage, ELM_STAGE_MWND, ARRAY, no]。
// stage 与 no 是两个独立下标维度，不能扫第一个 ARRAY 猜。
func mwndRefFromElement(chain []int32) (int64, int64, bool) {
	if len(chain) >= 4 {
		if stage, ok := globalStageAliasIndex(chain[0]); ok &&
			chain[1] == vm.ELM_STAGE_MWND && isMwndArrayCode(chain[2]) && chain[3] >= 0 {
			return stage, int64(chain[3]), true
		}
	}
	if len(chain) >= 6 &&
		chain[0] == vm.ELM_GLOBAL_STAGE && isMwndArrayCode(chain[1]) && chain[2] >= 0 &&
		chain[3] == vm.ELM_STAGE_MWND && isMwndArrayCode(chain[4]) && chain[5] >= 0 {
		return int64(chain[2]), int64(chain[5]), true
	}
	return 0, 0, false
}

// frontMwndElement 构造 AlID==1 重载的 FRONT.MWND[no] 元素（Rust front_mwnd_element）。
func frontMwndElement(no int64) []int32 {
	return []int32{vm.ELM_GLOBAL_FRONT, vm.ELM_STAGE_MWND, vm.ElmArray, int32(no)}
}

// globalSetMwnd 对应 Rust dispatch_global_form 的 SET_MWND/SET_SEL_MWND：
// AlID=0 时元素参数原样存入（只存能解析出 (stage,no) 的，解析失败保持原状），
// AlID=1 时由整数构造 FRONT.MWND[int]。Rust 测试断言 SET 不触碰 last_mwnd_*，
// 因此这里不写 lastMwndNo（由 stage 批在窗口切换时维护）。
func (h *hostBridge) globalSetMwnd(sel bool, meta vm.CallMeta, args []vm.Value) {
	if len(args) == 0 {
		return
	}
	arg := args[0].Unwrap()
	var elm []int32
	switch meta.AlID {
	case 0:
		if arg.Kind == vm.VElement && len(arg.Elm) > 0 {
			elm = append([]int32(nil), arg.Elm...)
		}
	case 1:
		if n, ok := arg.AsI64(); ok && n >= 0 {
			elm = frontMwndElement(n)
		}
	}
	if len(elm) == 0 {
		return
	}
	stage, no, ok := mwndRefFromElement(elm)
	if !ok {
		return
	}
	if sel {
		h.forms.curSelMwndStage = int(stage)
		h.forms.curSelMwndNo = no
		return
	}
	h.forms.curMwndElm = elm
	h.forms.curMwndStage = int(stage)
	h.forms.curMwndNo = no
	// The global message fields mirror the selected window. If they keep
	// the previous window's content, the next presentation imports it
	// into the newly selected window and overwrites its own text.
	if h.s != nil {
		current := h.currentMwndText()
		h.s.text, h.s.speaker = current.text, current.name
		h.textRev++
	}
}

// --- NAMAE 名字旗 --------------------------------------------------------------------

// zenkakuAlphaIndex 把全角字母 Ａ..Ｚ（U+FF21..U+FF3A）映射为 0..25。
func zenkakuAlphaIndex(ch rune) (int32, bool) {
	if ch >= 'Ａ' && ch <= 'Ｚ' {
		return ch - 'Ａ', true
	}
	return 0, false
}

// namaeFlagTarget 解析 GLOBAL.NAMAE 的字符串引用（Rust namae_flag_target 等价）：
// 首字符 ＊=全局表（106 局部/107 全局）选表，随后 1 或 2 个全角字母；
// 索引 = 首字母（Ａ=0..Ｚ=25），双字母再加 26+first*26+second。
func namaeFlagTarget(name string) (int32, int32, bool) {
	runes := []rune(name)
	if len(runes) == 0 {
		return 0, 0, false
	}
	var listForm int32
	switch runes[0] {
	case '＊':
		listForm = vm.ELM_GLOBAL_NAMAE_GLOBAL
	case '％':
		listForm = vm.ELM_GLOBAL_NAMAE_LOCAL
	default:
		return 0, 0, false
	}
	if len(runes) < 2 {
		return 0, 0, false
	}
	first, ok := zenkakuAlphaIndex(runes[1])
	if !ok {
		return 0, 0, false
	}
	switch len(runes) {
	case 2:
		return listForm, first, true
	case 3:
		second, ok := zenkakuAlphaIndex(runes[2])
		if !ok {
			return 0, 0, false
		}
		return listForm, first*26 + 26 + second, true
	}
	return 0, 0, false
}

// utf16UnitString 取字符串第 idx 个 UTF-16 代码单元（Rust 的 char_index 后缀
// 语义）。越界返回空串；代理对的半边按 Rust from_utf16_lossy 输出替换字符。
func utf16UnitString(s string, idx int) string {
	units := utf16.Encode([]rune(s))
	if idx < 0 || idx >= len(units) {
		return ""
	}
	u := units[idx]
	if u >= 0xD800 && u <= 0xDFFF {
		return "\uFFFD"
	}
	return string(rune(u))
}

// expandNameFlags 展开消息文本里的名字旗（Rust expand_name_flags 等价）：
// ＊/％ + 1~2 个全角字母后接名字表槽位，后跟全角数字则取第 N 个 UTF-16
// 代码单元。展开只在呈现时做、插入的名字不再递归展开（Rust 注释约束）。
func (h *hostBridge) expandNameFlags(s string) string {
	if h == nil || h.forms == nil || s == "" {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(runes) {
		ch := runes[i]
		var listForm int32
		switch ch {
		case '＊':
			listForm = vm.ELM_GLOBAL_NAMAE_GLOBAL
		case '％':
			listForm = vm.ELM_GLOBAL_NAMAE_LOCAL
		default:
			b.WriteRune(ch)
			i++
			continue
		}
		// ＊/％ 后没有全角字母时只输出标记本身且不消费后一个字符（Rust peek 语义）。
		if i+1 >= len(runes) {
			b.WriteRune(ch)
			i++
			continue
		}
		first, ok := zenkakuAlphaIndex(runes[i+1])
		if !ok {
			b.WriteRune(ch)
			i++
			continue
		}
		i += 2
		index := int(first)
		if i < len(runes) {
			if second, ok2 := zenkakuAlphaIndex(runes[i]); ok2 {
				index = 26 + int(first)*26 + int(second)
				i++
			}
		}
		name := ""
		if list := h.forms.strLists[uint32(listForm)]; index >= 0 && index < len(list) {
			name = list[index]
		}
		// 可选的数字后缀：全角 ０-９ 连读成一个十进制下标（饱和钳位）。
		charIndex := -1
		for i < len(runes) && runes[i] >= '０' && runes[i] <= '９' {
			if charIndex < 0 {
				charIndex = 0
			}
			charIndex = charIndex*10 + int(runes[i]-'０')
			if charIndex > 1<<30 {
				charIndex = 1 << 30
			}
			i++
		}
		if charIndex >= 0 {
			b.WriteString(utf16UnitString(name, charIndex))
		} else {
			b.WriteString(name)
		}
	}
	return b.String()
}

// --- MSGBK 环形 backlog（Rust MsgBackState::ready_msg/next/add_* 等价） -----------------

// msgbkEnsureCapacity 对齐 Rust ensure_capacity：容量缺省 256、按需扩容/截断，
// 三个游标统一取模。
func msgbkEnsureCapacity(st *msgbkState) {
	if st.cntMax <= 0 {
		st.cntMax = 256
	}
	if len(st.history) < st.cntMax {
		for len(st.history) < st.cntMax {
			st.history = append(st.history, msgbkEntry{scnNo: -1, lineNo: -1})
		}
	} else if len(st.history) > st.cntMax {
		st.history = st.history[:st.cntMax]
	}
	st.insertPos %= st.cntMax
	st.startPos %= st.cntMax
	st.lastPos %= st.cntMax
}

// msgbkSealCurrent 对应 Rust MsgBackState::next：封口当前条目、下一条开新槽。
// 当前槽既非图条目又没有消息文本时不封口（Rust 的条件），避免空条目占位。
func msgbkSealCurrent(st *msgbkState) {
	if st == nil {
		return
	}
	msgbkEnsureCapacity(st)
	if st.newMsg {
		return
	}
	cur := st.history[st.insertPos]
	if cur.kind != 1 && cur.msg == "" {
		return
	}
	st.insertPos = (st.insertPos + 1) % st.cntMax
	st.newMsg = true
}

// msgbkAppend 按 MsgBackState 的分组语义追加一条 backlog 条目：
// newMsg 时开新槽（未满 cnt++、满则推进 startPos 并覆盖最旧条目），同一组
// 连续的消息片段合并进同一槽（add_msg 语义）；图条目在写入前后各封口一次
// （Rust add_pct 先 next() 再 ready_msg、写完再 next()）。
// msgbk 表单批（msgbk_form.go）统一走这里，不要再另写环形逻辑。
func (h *hostBridge) msgbkAppend(e msgbkEntry) {
	if h == nil || h.forms == nil {
		return
	}
	st := h.forms.msgbk
	if st == nil {
		return
	}
	msgbkEnsureCapacity(st)
	if e.kind == 1 {
		msgbkSealCurrent(st)
	}
	if st.newMsg {
		if st.cnt < st.cntMax {
			st.cnt++
		} else {
			st.startPos = (st.startPos + 1) % st.cntMax
		}
		id := h.latestBacklogCheckpoint
		st.history[st.insertPos] = msgbkEntry{scnNo: -1, lineNo: -1, saveID: id, saveAvailable: id != (backlogSaveID{})}
		st.newMsg = false
	}
	pos := st.insertPos
	ent := &st.history[pos]
	switch e.kind {
	case 1: // 图：文件名/x/y 落槽（msg 留空），scn/line 保持 -1（Rust add_pct 不写）
		ent.kind = 1
		ent.file = e.file
		ent.x = e.x
		ent.y = e.y
		ent.msg = ""
		ent.scnNo = -1
		ent.lineNo = -1
	case 3: // A line owns its complete voice list, even when ADD_MSG follows ADD_KOE.
		if ent.kind == 0 {
			ent.kind = 2
		}
		ent.voices = append(ent.voices, msgbkVoice{e.koeNo, e.charaNo})
		ent.scnNo = e.scnNo
		ent.lineNo = e.lineNo
	case 4:
		if ent.kind == 0 {
			ent.kind = 2
		}
		ent.name = e.msg
		ent.scnNo = e.scnNo
		ent.lineNo = e.lineNo
	default: // 2 消息片段：追加进当前槽
		ent.kind = 2
		ent.msg += e.msg
		ent.scnNo = e.scnNo
		ent.lineNo = e.lineNo
	}
	st.lastPos = pos
	if e.kind == 1 {
		msgbkSealCurrent(st)
	}
}

// --- SELBTN ---------------------------------------------------------------------------

// SELBTN 条目类型（Rust TNM_SEL_ITEM_TYPE_*）：0 不可选、1 可选、2 已读。
type selbtnItem struct {
	text                 string
	itemType             int64
	color                int64
	baseFile, filterFile string
	pos, size            [2]int32
}

// selbtnState 存 SELBTN 预置/启动的表单私有状态（Rust globals.selbtn 子集）。
type selbtnState struct {
	templateNo      int64
	items           []selbtnItem
	cancelEnable    bool
	captureFlag     bool
	selStartCallScn string
	selStartCallZ   int64
	syncType        int64
	started         bool
	appearFlag      bool
	result          int64
	selImage        bool

	// 选择/动画状态（见 session/selbtn.go）。
	cursor          int
	pressedIndex    int
	pressedInside   bool
	openType        int64
	openTime        int64
	openStart       time.Time
	closeType       int64
	closeTime       int64
	closeStart      time.Time
	decideType      int64
	decideTime      int64
	decideStart     time.Time
	decideSelNo     int64
	resultDelivered bool
}

func (h *hostBridge) selbtnState() *selbtnState {
	return formExtra[*selbtnState](h, "selbtn", func() *selbtnState {
		return &selbtnState{}
	})
}

// parseSelbtnChoices 对应 Rust parse_selbtn_choices：第一个非具名整数参数是
// 模板号，其余位置参数里字符串开新条目、随后的整数按位置改 item_type/color。
func parseSelbtnChoices(args []vm.Value) (int64, []selbtnItem) {
	var templateNo int64
	start := 0
	if len(args) > 0 && args[0].Kind != vm.VNamed {
		if n, ok := args[0].AsI64(); ok {
			templateNo = n
			start = 1
		}
	}
	out := make([]selbtnItem, 0, len(args))
	last := -1
	argNo := int64(0)
	for _, v := range args[start:] {
		if v.Kind == vm.VNamed {
			continue
		}
		u := v.Unwrap()
		if s, ok := u.AsStr(); ok {
			out = append(out, selbtnItem{text: s, itemType: 1, color: -1})
			last = len(out) - 1
			argNo = 0
		} else if n, ok := u.AsI64(); ok && last >= 0 {
			switch argNo {
			case 1:
				out[last].itemType = n
			case 2:
				out[last].color = n
			}
		}
		argNo++
	}
	return templateNo, out
}

func clampInt64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// globalSelbtnCommand 对应 Rust dispatch_selbtn_command：
//   - *_READY：解析并预置条目（不等待、不发布；模板物化但不可见）。
//   - SELBTN/SELBTN_CANCEL：解析 + 立即启动（具名 1=capture、2/3=START_CALL、
//     4=sync_type 钳到 0..2）。
//   - SELBTN_START：复用 READY 预置的条目启动，sync_type 固定 0。
//
// 启动时物化 FRONT 的 BTNSELITEM 舞台对象（模板底图/文字/版式），发布
// choicesList 并进 ProcSelection 等待。结果编号按 Rust 为 0 起始，取消 -1。
func (h *hostBridge) globalSelbtnCommand(op int32, args []vm.Value) {
	ready := op == vm.ELM_GLOBAL_SELBTN_READY || op == vm.ELM_GLOBAL_SELBTN_CANCEL_READY
	startNow := op == vm.ELM_GLOBAL_SELBTN || op == vm.ELM_GLOBAL_SELBTN_CANCEL ||
		op == vm.ELM_GLOBAL_SELBTN_START

	st := h.selbtnState()
	if op != vm.ELM_GLOBAL_SELBTN_START {
		templateNo, items := parseSelbtnChoices(args)
		for i := range items {
			items[i].text = h.expandNameFlags(items[i].text)
		}
		st.templateNo = templateNo
		st.items = items
		st.cancelEnable = op == vm.ELM_GLOBAL_SELBTN_CANCEL ||
			op == vm.ELM_GLOBAL_SELBTN_CANCEL_READY
		if ready {
			st.captureFlag = false
			st.selStartCallScn = ""
			st.selStartCallZ = 0
		} else {
			st.captureFlag = namedIntOr0(args, 1) != 0
			st.selStartCallScn = namedStrArg(args, 2)
			st.selStartCallZ = namedIntOr0(args, 3)
		}
		st.result = 0
		st.started = false
		st.appearFlag = false
		st.openType, st.openTime = 0, 0
		st.decideType, st.decideTime, st.decideSelNo = 0, 0, -1
		st.closeType, st.closeTime = 0, 0
		st.pressedIndex = -1
		st.pressedInside = false
		// Rust first_selectable_selbtn_choice：初始光标落在首个可选（ON）项。
		st.cursor = 0
		for i := range st.items {
			if st.items[i].itemType == 1 {
				st.cursor = i
				break
			}
		}
		if ready {
			// READY 只预置（Rust prepare 仍在此时完成排版/对象创建），不显示。
			h.selbtnMaterialize()
		}
	}
	if !startNow {
		return
	}

	syncType := int64(0)
	if op != vm.ELM_GLOBAL_SELBTN_START {
		// C_elm_btn_select::is_processing() 只认 sync_type 0..=2。
		syncType = clampInt64(namedIntOr0(args, 4), 0, 2)
	}
	tmpl := h.selbtnTemplate()
	now := time.Now()
	st.started = true
	st.appearFlag = true
	st.syncType = syncType
	st.pressedIndex = -1
	st.pressedInside = false
	st.decideSelNo = -1
	st.resultDelivered = false
	st.result = 0
	st.openType = int64(tmpl.openAnime[0])
	st.openTime = int64(tmpl.openAnime[1])
	st.openStart = now
	if st.openType <= 0 || st.openTime <= 0 {
		st.openType, st.openTime = 0, 0
	}
	st.closeType, st.closeTime = 0, 0
	st.decideType, st.decideTime = 0, 0
	h.selbtnMaterialize()

	h.choicesList = make([]core.Choice, len(st.items))
	for i, it := range st.items {
		// SELBTN 结果按 Rust 是 0 起始下标；只有 itemType==1 可选，
		// itemType=0（不可选）与 2（已读）都不可决定（显示态不同）。
		h.choicesList[i] = core.Choice{
			Name: it.text, Value: int32(i), Disabled: it.itemType != 1,
		}
	}
	h.focusIndex = st.cursor
	h.readFlagRequested = true
	h.choiceCanCancel = st.cancelEnable
	h.choiceClosesMessage = false
	h.RequestProcBoundary(vm.ProcSelection)
	h.selbtnSyncVisuals()
}
