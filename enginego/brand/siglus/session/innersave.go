// SPDX-License-Identifier: MPL-2.0

package session

// INNER_SAVE / INNER_LOAD / MSG_BACK_LOAD 的会话内存快照（Rust
// inner_save_streams 的等价物）。
//
// 存储形态二分：
//   - 本引擎在 INNER_SAVE 时写入的快照带 innerSaveMagic 前缀 + gob
//     payload（vm.VMState + stage 快照 + speaker/text + host 扩展状态），
//     INNER_LOAD 走精确恢复；payload 里同时保存一份在写入时刻用
//     buildOriginalLocalState 构建的原版 local 流，写原版 .sav 的
//     InnerStreams 时直接用它（见 originalsave.go 的转换），保证内存
//     恢复精确、落盘形态兼容原版两条路互不牵连；
//   - 从原版 .sav 读档时载入的 InnerStreams 本身就是原版 local 流字节，
//     无前缀，INNER_LOAD 时按原版 local 流解析恢复（best-effort）。
//
// 媒体播放状态（BGM/影片位置）不在 gob payload 内：原版 local 流里有
// 声音段，落盘互通无损；内存恢复只还原 VM/舞台/文本/标志/表单状态，
// 不停掉当前正在播放的声音（与槽位读档的媒体恢复语义不同，见 save.go）。

import (
	"bytes"
	"encoding/gob"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const innerSaveMagic = "KZINNER1\n"

type innerSavePayload struct {
	VM      vm.VMState
	Stage   *stage.Snapshot
	Speaker string
	Text    string

	SceneTitle        string
	MessageVisible    bool
	HasMessageVisible bool
	RNGState          uint32
	Counters          []counterSlot
	ReadFlags         []readFlagEntry
	HasExtended       bool
	CgFlags           []int32
	BgmFlags          []bool
	IntProps          map[uint32]map[int32]int64
	StrProps          map[uint32]map[int32]string
	IntLists          map[uint32][]int32
	StrLists          map[uint32][]string
	Mwnd              *slotMwndState

	// LocalStream 是写入时刻的原版 local 流（buildOriginalLocalState
	// 构建，结果在存入本快照之前生成，与 Rust 先建快照再登记的顺序一致）。
	LocalStream []byte
}

func (s *Session) ensureInnerSaves() {
	if s.innerSaves == nil {
		s.innerSaves = make(map[int32][]byte)
	}
}

// readFlagEntriesFromSet 把已读标记集合转成 payload 的条目切片。
func readFlagEntriesFromSet(in map[readFlag]struct{}) []readFlagEntry {
	if len(in) == 0 {
		return nil
	}
	out := make([]readFlagEntry, 0, len(in))
	for flag := range in {
		out = append(out, readFlagEntry{Scene: flag.scene, Number: flag.number})
	}
	return out
}

// syncInnerSaveMap 把 host 侧存在性表（CHECK_INNER_SAVE 读它）与
// s.innerSaves 对齐：表只是 s.innerSaves 的镜像视图，不单独维护真值。
func (s *Session) syncInnerSaveMap() {
	if s.host == nil || s.host.forms == nil {
		return
	}
	m := s.host.innerSaveMap()
	for idx := range m {
		if len(s.innerSaves[idx]) == 0 {
			delete(m, idx)
		}
	}
	for idx, b := range s.innerSaves {
		if len(b) > 0 {
			m[idx] = true
		}
	}
}

// buildInnerLocalStream 用当前会话构建原版 local 流（best-effort：
// 构建失败只记日志返回 nil，不拖累内存快照本身）。
func (s *Session) buildInnerLocalStream() (out []byte) {
	defer func() {
		if r := recover(); r != nil {
			core.Logf("siglus: inner save local stream build panicked: %v", r)
			out = nil
		}
	}()
	state := s.buildOriginalLocalState()
	if state == nil {
		return nil
	}
	return format.BuildOriginalLocalStream(state)
}

// innerSave 抓取当前 VM + 舞台 + host 扩展状态的内存快照（SYSCOM.INNER_SAVE）。
// idx<0 按 Rust 的 max(0) 钳制，与 CHECK/CLEAR 的下标口径一致。
//
// 有 SAVEPOINT 快照时（Rust perform_runtime_save_request 的 Inner 分支复制
// m_local_save），优先抓快照的 VM/舞台/摘要/扩展状态，LocalStream 也直接用
// 快照时刻的 local 流；没有快照才抓活状态（兼容旧路径）。
func (s *Session) innerSave(idx int32) bool {
	if s == nil || s.vm == nil {
		return false
	}
	if idx < 0 {
		idx = 0
	}
	var p innerSavePayload
	if snap := s.localSaveSnapshot; snap != nil {
		p = innerSavePayload{
			VM:                snap.vm,
			Stage:             snap.stage,
			Speaker:           snap.speaker,
			Text:              snap.saveMsg,
			SceneTitle:        snap.sceneTitle,
			MessageVisible:    snap.messageVisible,
			HasMessageVisible: true,
			RNGState:          snap.rngState,
			Counters:          append([]counterSlot(nil), snap.counters...),
			ReadFlags:         readFlagEntriesFromSet(snap.readFlags),
			HasExtended:       true,
			CgFlags:           snap.forms.cgFlags,
			BgmFlags:          snap.forms.bgmFlags,
			IntProps:          snap.forms.intProps,
			StrProps:          snap.forms.strProps,
			IntLists:          snap.forms.intLists,
			StrLists:          snap.forms.strLists,
			Mwnd:              snap.mwnd,
			// 快照流已包含写入时刻的 inner 列表，直接带走，不再现场构建。
			LocalStream: append([]byte(nil), snap.localStream...),
		}
	} else {
		p = innerSavePayload{
			VM:      s.vm.SnapshotState(),
			Speaker: s.speaker, Text: s.text,
			// 必须在登记本快照之前构建：流内嵌的 InnerStreams 应是写入时刻
			// 的旧快照列表，而不是包含自身（见文件头）。
			LocalStream: s.buildInnerLocalStream(),
		}
		if s.stage != nil {
			st := s.stage.Snapshot()
			p.Stage = &st
		}
		if s.host != nil {
			p.Mwnd = s.host.snapshotMwndText()
			p.SceneTitle = s.host.sceneTitle
			p.RNGState = s.host.rngState
			p.MessageVisible, p.HasMessageVisible = s.host.messageVisible, true
			for _, c := range s.host.counters {
				p.Counters = append(p.Counters, counterSlot{
					Elapsed: c.elapsed, Start: c.start, End: c.end, Duration: c.duration,
					Running: c.running, Real: c.real, Frame: c.frame, Loop: c.loop,
				})
			}
			p.HasExtended = true
			for flag := range s.host.readFlags {
				p.ReadFlags = append(p.ReadFlags, readFlagEntry{Scene: flag.scene, Number: flag.number})
			}
			if forms := s.host.forms; forms != nil {
				p.CgFlags = forms.cgFlags
				p.BgmFlags = forms.bgmFlags
				p.IntProps = forms.intProps
				p.StrProps = forms.strProps
				p.IntLists = forms.intLists
				p.StrLists = forms.strLists
			}
		}
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(&p); err != nil {
		core.Logf("siglus: INNER_SAVE %d encode: %v", idx, err)
		return false
	}
	s.ensureInnerSaves()
	s.innerSaves[idx] = append([]byte(innerSaveMagic), buf.Bytes()...)
	s.syncInnerSaveMap()
	return true
}

// innerLoad 恢复 idx 号内存快照（SYSCOM.INNER_LOAD）。无前缀字节按
// 原版 local 流解析（从原版 .sav 载入的内嵌流），其余按 gob 精确恢复。
func (s *Session) innerLoad(idx int32) bool {
	if s == nil || s.vm == nil {
		return false
	}
	if idx < 0 {
		idx = 0
	}
	data := s.innerSaves[idx]
	if len(data) == 0 {
		// 存在性表可能由旧路径登记过（只有标记没有字节）：没有字节
		// 就没有可恢复的状态，如实失败而不是假装成功。
		if s.host != nil && s.host.forms != nil && s.host.innerSaveMap()[idx] {
			core.Logf("siglus: INNER_LOAD %d: marker without snapshot bytes", idx)
		}
		return false
	}
	if bytes.HasPrefix(data, []byte(innerSaveMagic)) {
		var p innerSavePayload
		if err := gob.NewDecoder(bytes.NewReader(data[len(innerSaveMagic):])).Decode(&p); err != nil {
			core.Logf("siglus: INNER_LOAD %d decode: %v", idx, err)
			return false
		}
		return s.restoreInnerPayload(&p)
	}
	return s.loadInnerLocalStream(data)
}

// restoreInnerPayload 把 gob payload 装回会话（顺序与 loadSlot 一致：
// 先舞台、再 VM、最后 host 扩展状态）。
func (s *Session) restoreInnerPayload(p *innerSavePayload) bool {
	if p == nil {
		return false
	}
	if s.stage != nil && p.Stage != nil {
		if err := s.stage.Restore(*p.Stage, time.Now()); err != nil {
			core.Logf("siglus: INNER_LOAD stage restore: %v", err)
			return false
		}
	}
	if s.host != nil {
		s.host.prepareInnerRestore()
	}
	s.speaker, s.text = p.Speaker, p.Text
	s.vm.RestoreState(p.VM)
	h := s.host
	if h == nil {
		return true
	}
	if len(p.LocalStream) != 0 {
		state, err := format.ReadOriginalLocalStream(p.LocalStream, format.OriginalLocalOptions{
			BtnCount: s.mwndBtnCount(), ObjectSlotSaved: s.nativeObjectSlotSavedFunc(),
		})
		if err == nil {
			_, collected := s.origStageFromFormat(state.Stages)
			h.applyOriginalLocalRuntime(state, collected)
		}
	}
	defer h.restoreSlotMwndText(p.Mwnd)
	h.syncFrameEffects()
	h.StackClear()
	h.rngState = p.RNGState
	h.clearMessageOnAdvance = false
	h.waitKind = waitMessage
	h.counterWait = counterThreshold{}
	h.counterClock = time.Now()
	h.counters = h.counters[:0]
	for _, c := range p.Counters {
		h.counters = append(h.counters, counter{
			elapsed: c.Elapsed, start: c.Start, end: c.End, duration: c.Duration,
			running: c.Running, real: c.Real, frame: c.Frame, loop: c.Loop,
		})
	}
	if p.HasMessageVisible {
		h.messageVisible = p.MessageVisible
	}
	h.sceneTitle = p.SceneTitle
	if !p.HasExtended {
		return true
	}
	// HasExtended 区分"存了空表"与"旧 payload 未存"：存了就整体覆盖，
	// 不学槽位 V1 的"非空才覆盖"——内存快照的空表是真实状态。
	readFlags := make(map[readFlag]struct{}, len(p.ReadFlags))
	for _, e := range p.ReadFlags {
		readFlags[readFlag{scene: e.Scene, number: e.Number}] = struct{}{}
	}
	h.readFlags = readFlags
	if forms := h.forms; forms != nil {
		if p.CgFlags != nil {
			forms.cgFlags = p.CgFlags
		}
		if p.BgmFlags != nil {
			forms.bgmFlags = p.BgmFlags
		}
		if p.IntProps != nil {
			forms.intProps = p.IntProps
		}
		if p.StrProps != nil {
			forms.strProps = p.StrProps
		}
		if p.IntLists != nil {
			forms.intLists = p.IntLists
		}
		if p.StrLists != nil {
			forms.strLists = p.StrLists
		}
	}
	return true
}

// loadInnerLocalStream restores the scene state carried by an original inner stream.
func (s *Session) loadInnerLocalStream(data []byte) bool {
	h := s.host
	if h == nil || s.vm == nil {
		return false
	}
	opts := format.OriginalLocalOptions{
		BtnCount:        s.mwndBtnCount(),
		ObjectSlotSaved: s.nativeObjectSlotSavedFunc(),
	}
	state, err := format.ReadOriginalLocalStream(data, opts)
	if err != nil {
		core.Logf("siglus: INNER_LOAD original stream: %v", err)
		return false
	}
	if state.SceneName == "" {
		core.Logf("siglus: INNER_LOAD original stream: empty scene name")
		return false
	}
	h.ensureForms()
	sceneNo := s.vm.SceneNo()
	if s.sceneSrc != nil {
		sceneNo, err = s.sceneSrc.validateSavedScene(s.appendDir, state.SceneName, int(state.SceneNo), int(state.PC))
		if err != nil {
			core.Logf("siglus: INNER_LOAD original stream: %v", err)
			return false
		}
	}
	shared := 0
	if s.sceneSrc != nil {
		shared = s.sceneSrc.IncPropCount()
	}
	userProps := make(map[uint16]vm.UserPropCell, len(state.IncProps))
	for idx, prop := range state.IncProps {
		userProps[uint16(idx)] = origPropCellFromFormat(prop)
	}
	sceneUserProps := make(map[int]map[uint16]vm.UserPropCell)
	for _, list := range state.SceneProps {
		no := -1
		if s.pck != nil {
			no = s.pck.FindSceneNo(list.SceneName)
		}
		if no < 0 {
			continue
		}
		for idx, prop := range list.Props {
			absID := shared + idx
			if absID > 65535 {
				continue
			}
			cell := origPropCellFromFormat(prop)
			if no == sceneNo {
				userProps[uint16(absID)] = cell
			} else {
				m := sceneUserProps[no]
				if m == nil {
					m = make(map[uint16]vm.UserPropCell)
					sceneUserProps[no] = m
				}
				m[uint16(absID)] = cell
			}
		}
	}
	frames := make([]vm.CallFrame, 0, len(state.CallStack))
	for _, f := range state.CallStack {
		frames = append(frames, origCallFrameFromFormat(f))
	}
	elems := make([]int, 0, len(state.ElementPoints))
	for _, pt := range state.ElementPoints {
		elems = append(elems, int(pt))
	}
	snap, collected := s.origStageFromFormat(state.Stages)
	if s.stage != nil {
		if err := s.stage.Restore(snap, time.Now()); err != nil {
			core.Logf("siglus: INNER_LOAD stage restore: %v", err)
			return false
		}
	}
	h.prepareInnerRestore()
	s.vm.RestoreState(vm.VMState{
		SceneNo: sceneNo, SceneName: state.SceneName, PC: int(state.PC), LineNo: state.LineNo,
		IntStack: append([]int32(nil), state.IntStack...), StrStack: append([]string(nil), state.StrStack...),
		ElementPoints: elems, UserProps: userProps,
		Frames: frames, SceneUserProps: sceneUserProps, HasSceneUserProps: true,
	})
	h.StackClear()
	h.clearMessageOnAdvance = false
	h.waitKind = waitMessage
	h.counterWait = counterThreshold{}
	h.counterClock = time.Now()
	h.counters = make([]counter, 0, len(state.Counters))
	for _, c := range state.Counters {
		h.counters = append(h.counters, origSessionCounter(c))
	}
	h.applyOriginalLocalRuntime(state, collected)
	// 流内嵌的 InnerStreams 即装载时刻的 inner 列表：整体替换当前表，
	// 与 Rust 加载 local 快照后 inner_save_streams 随快照走一致。
	if state.InnerStreams != nil {
		s.innerSaves = make(map[int32][]byte, len(state.InnerStreams))
		for i, stream := range state.InnerStreams {
			if len(stream) > 0 {
				s.innerSaves[int32(i)] = append([]byte(nil), stream...)
			}
		}
		s.syncInnerSaveMap()
	}
	h.applyOriginalLocalText(state, state.SaveFullMessage, "")
	h.syncFrameEffects()
	return true
}

func (h *hostBridge) prepareInnerRestore() {
	h.clearHostMenuWait()
	h.closeBacklogWindow()
	h.releaseExcallStage()
	h.globals.ExcallState = vm.ExcallState{}
	h.waitMwnd, h.wipeWaitStage = nil, nil
	h.buttonWaits, h.pendingButtons = nil, nil
	h.forms.eventWait, h.forms.groupWait = nil, nil
	h.forms.prompt = promptState{}
	delete(h.forms.extra, "promptWaiter")
	h.clearSyscomPending()
	h.cancelPointerPress()
	h.useCurrentInput()
}

// innerStreamsForOriginal 把会话内快照转成原版 .sav 的 InnerStreams
// （下标即 inner 号，缺号为空流）。gob 快照用写入时刻构建的
// LocalStream——那是真正的原版形态；构建失败的快照该槽留空并记日志，
// 绝不把 gob 字节冒充原版流写进 .sav。无前缀字节本就是原版流，原样带走。
func (s *Session) innerStreamsForOriginal() [][]byte {
	if len(s.innerSaves) == 0 {
		return nil
	}
	maxIdx := int32(-1)
	for idx := range s.innerSaves {
		if idx > maxIdx {
			maxIdx = idx
		}
	}
	if maxIdx < 0 {
		return nil
	}
	out := make([][]byte, int(maxIdx)+1)
	for idx, b := range s.innerSaves {
		if idx < 0 || len(b) == 0 {
			continue
		}
		if bytes.HasPrefix(b, []byte(innerSaveMagic)) {
			var p innerSavePayload
			if err := gob.NewDecoder(bytes.NewReader(b[len(innerSaveMagic):])).Decode(&p); err != nil {
				core.Logf("siglus: inner save %d export decode: %v", idx, err)
				continue
			}
			if len(p.LocalStream) == 0 {
				core.Logf("siglus: inner save %d export: no original local stream captured", idx)
				continue
			}
			out[idx] = append([]byte(nil), p.LocalStream...)
			continue
		}
		out[idx] = append([]byte(nil), b...)
	}
	return out
}
