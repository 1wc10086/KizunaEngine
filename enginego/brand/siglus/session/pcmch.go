// SPDX-License-Identifier: MPL-2.0

package session

import (
	"time"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// GLOBAL.PCMCH（chain[0]=44，数组形态 [44, ElmArray, ch, op...]）。
// 对应 Rust runtime/forms/pcmch.rs 的 dispatch_inner。
//
// 通道数口径（Rust vm.rs original_pcmch_count）：Gameexe 的 #PCMCH.CNT 或
// PCMCH.CNT，缺省 16、上限 256。本实现按脚本实际用到的下标动态扩表，
// CNT 只用于预分配与上限钳制（ch>255 直接拒绝）。
const pcmchMaxGuestChannel = 255

type pcmchState struct {
	path      string
	serial    uint32
	playing   bool
	paused    bool
	loop      bool
	fading    bool
	fadeUntil time.Time
	volume    int64
	fadeInMS  int64
	waitEv    *intEventState // WAIT_FADE 的截止时间事件（复用，避免反复登记）
	// PCMEVENT 行播放记入的路由（volume_type/chara_no，见 pcmevent.go）。
	volumeType int32
	charaNo    int32
	// RESUME 的具名 delay：到期前保持暂停（tickPCMCHResume 每帧检查）。
	resumeAt     time.Time
	resumeFadeMS int64
}

type pcmchTable struct {
	chs []*pcmchState
	// waitMirrorSerial 记录经 voice 槽镜像等待时写入 sound.voice 的 serial，
	// 供 clearPCMChannel 只清除属于本表镜像的 voice 实例（见 waitPCMCH）。
	waitMirrorSerial uint32
}

func newPCMCHState() *pcmchState { return &pcmchState{volume: 255} }

func (t *pcmchTable) at(ch int) *pcmchState {
	for len(t.chs) <= ch {
		t.chs = append(t.chs, newPCMCHState())
	}
	return t.chs[ch]
}

func (t *pcmchTable) peek(ch int) *pcmchState {
	if ch < 0 || ch >= len(t.chs) {
		return nil
	}
	return t.chs[ch]
}

func (h *hostBridge) pcmchStates() *pcmchTable {
	return formExtra[*pcmchTable](h, "pcmch", func() *pcmchTable {
		tbl := &pcmchTable{}
		for range h.pcmchCount() {
			tbl.chs = append(tbl.chs, newPCMCHState())
		}
		return tbl
	})
}

func (h *hostBridge) pcmchCount() int {
	if h.s != nil && h.s.gameexe != nil {
		for _, key := range []string{"#PCMCH.CNT", "PCMCH.CNT"} {
			if n, ok := h.s.gameexe.GetI64(key); ok {
				return int(min(max(n, 0), 256))
			}
		}
	}
	return 16
}

func pcmchChannel(ch int) uint32 { return pcmchBaseChannel + uint32(ch) }

// playPCMCHPath 在已解析路径上发播放事件。volume 为通道级持久值（缺省 255）。
func (h *hostBridge) playPCMCHPath(ch int, path string, loop, ready bool, fadeInMS int64) bool {
	st := h.pcmchStates().at(ch)
	h.sound.nextSerial++
	st.path, st.serial = path, h.sound.nextSerial
	st.playing, st.paused, st.loop, st.fading = true, ready, loop, false
	st.fadeUntil = time.Time{}
	st.resumeAt = time.Time{}
	st.resumeFadeMS = 0
	st.fadeInMS = fadeInMS
	fadeInArg := uint32(0)
	if fadeInMS > 0 {
		fadeInArg = uint32(min(fadeInMS, int64(^uint32(0))))
	}
	h.soundEvent(soundSE, pcmchChannel(ch), core.AudioEvent{
		Path: path, Serial: st.serial, Volume: float64(st.volume) / 255,
		Loop: loop, Paused: ready, FadeInMS: fadeInArg,
	})
	return true
}

func (h *hostBridge) playPCMCHFile(ch int, name string, loop, ready bool) bool {
	path, err := h.pcmAudioFile(name)
	if err != nil {
		core.Logf("siglus: PCMCH[%d] %s: %v", ch, name, err)
		return false
	}
	return h.playPCMCHPath(ch, path, loop, ready, 0)
}

func (h *hostBridge) stopPCMCHChannel(ch int, fadeMS int64) {
	st := h.pcmchStates().at(ch)
	st.resumeAt = time.Time{}
	st.resumeFadeMS = 0
	st.loop = false // Rust C_elm_pcmch::stop 只清 loop 标志，随后才停播放
	if st.path == "" && !st.playing {
		return
	}
	if fadeMS > 0 {
		ms := min(fadeMS, 60000)
		st.fading = true
		st.fadeUntil = time.Now().Add(time.Duration(ms) * time.Millisecond)
		h.soundEvent(soundFade, pcmchChannel(ch),
			core.AudioEvent{Frames: uint32((ms*60 + 999) / 1000)})
		return
	}
	h.soundEvent(soundStopSE, pcmchChannel(ch), core.AudioEvent{})
	st.playing, st.paused, st.fading = false, false, false
	st.path, st.serial = "", 0
	st.fadeUntil = time.Time{}
}

// waitPCMCH 实现 PCMCH 的 slot 等待（Rust AudioWait::PcmSlot(ch)）。
//
// 旧实现把通道镜像到 voice 槽（因为 blocked() 只认 voice.path），一旦
// 同时有 KOE 在播就无法建立镜像、或错误地随 KOE 结束释放。现在用
// soundState.pcmchWaitActive 谓词直接读通道状态：playing 且未暂停/淡出
// 才算仍在播；宿主完成通知清掉通道或淡出开始后，TickFrame 结束等待。
func (h *hostBridge) waitPCMCH(ch int, key, returns bool) {
	tbl := h.pcmchStates()
	st := tbl.peek(ch)
	if st == nil || !st.playing || st.paused || st.fading || st.path == "" {
		if returns {
			h.StackPush(vm.IntValue(0))
		}
		return
	}
	chCopy := ch
	h.sound.pcmchWaitActive = func() bool {
		cur := tbl.peek(chCopy)
		return cur != nil && cur.playing && !cur.paused && !cur.fading
	}
	h.waitForSound(false, false, false, false, key, returns)
}

// clearPCMChannel 处理 PCM/PCMCH 通道的播完通知（sound.go 转入）。
// idx==0 是全局 PCM，其余是 PCMCH[idx-1]；与 soundInstance 同口径：
// serial==0 表示不带序列号的旧式通知，只按路径匹配。
func (h *hostBridge) clearPCMChannel(idx uint32, file string, serial uint32) {
	if h.forms == nil {
		return
	}
	matches := func(path string, instSerial uint32) bool {
		return path == file && (serial == 0 || serial == instSerial)
	}
	if idx == 0 {
		if st, ok := h.forms.extra["pcmState"].(*pcmState); ok && st != nil && matches(st.path, st.serial) {
			st.playing, st.path, st.serial = false, "", 0
		}
	} else if tbl, ok := h.forms.extra["pcmch"].(*pcmchTable); ok && tbl != nil {
		if st := tbl.peek(int(idx) - 1); st != nil && matches(st.path, st.serial) {
			st.playing, st.paused, st.fading = false, false, false
			st.path, st.serial = "", 0
			st.fadeUntil = time.Time{}
		}
	}
	// 清除 waitPCMCH 写入 voice 槽的镜像（仅当确为那一次镜像时）。
	if tbl, ok := h.forms.extra["pcmch"].(*pcmchTable); ok && tbl != nil && tbl.waitMirrorSerial != 0 {
		if serial == 0 || serial == tbl.waitMirrorSerial {
			if h.sound.voice.serial == tbl.waitMirrorSerial {
				h.sound.voice = soundInstance{}
			}
			tbl.waitMirrorSerial = 0
		}
	}
}

func pcmchPositionalString(args []vm.Value, index int) string {
	for _, arg := range args {
		if arg.Kind == vm.VNamed {
			continue
		}
		if s, ok := arg.AsStr(); ok {
			if index == 0 {
				return s
			}
			index--
		}
	}
	return ""
}

func pcmchHasPositionalInt(args []vm.Value, index int) bool {
	for _, arg := range args {
		if arg.Kind == vm.VNamed {
			continue
		}
		if _, ok := arg.AsI64(); ok {
			if index == 0 {
				return true
			}
			index--
		}
	}
	return false
}

func (h *hostBridge) storeOrPushPCMCHProp(ch int, op int32, meta vm.CallMeta, args []vm.Value) {
	// prop 编码与 Rust store_or_push_pcmch_prop 相同：通道占高 16 位、操作占低 16 位。
	key := int32(ch&0x7fff)<<16 ^ (op & 0xffff)
	h.storeOrPushProp(uint32(vm.ELM_GLOBAL_PCMCH), key, meta, args)
}

func (h *hostBridge) pcmchCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 3 || chain[1] != vm.ElmArray {
		return false
	}
	ch := int(chain[2])
	if ch < 0 || ch > pcmchMaxGuestChannel {
		return false
	}
	if len(chain) == 3 {
		// 数组元素引用本身：与 counterCommand 的 len==3 形态对齐。
		h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		return true
	}
	if len(chain) > 4 {
		return false
	}
	op := chain[3]
	returns := meta.RetForm != int64(vm.FM_VOID)
	tbl := h.pcmchStates()

	switch op {
	case vm.ELM_PCMCH_PLAY, vm.ELM_PCMCH_PLAY_LOOP, vm.ELM_PCMCH_PLAY_WAIT,
		vm.ELM_PCMCH_READY, vm.ELM_PCMCH_READY_LOOP:
		readyOnly := op == vm.ELM_PCMCH_READY || op == vm.ELM_PCMCH_READY_LOOP
		defaultLoop := op == vm.ELM_PCMCH_PLAY_LOOP || op == vm.ELM_PCMCH_READY_LOOP
		loopFlag := defaultLoop
		if v, ok := namedSoundInt(args, 0); ok {
			loopFlag = v != 0
		}
		waitFlag := op == vm.ELM_PCMCH_PLAY_WAIT
		if readyOnly {
			waitFlag = false
		} else if v, ok := namedSoundInt(args, 1); ok {
			waitFlag = v != 0
		}
		fadeIn := int64(0)
		if op != vm.ELM_PCMCH_READY {
			if v, ok := namedSoundInt(args, 2); ok {
				fadeIn = v
			} else {
				fadeIn = positionalSoundInt(args, 1, 0)
			}
		}
		// 来源优先级与 Rust play_named_source 相同：pcm 名 > bgm 名 > koe 号 > se 号。
		pcmName := ""
		if v, ok := namedSoundArg(args, 7); ok {
			pcmName, _ = v.AsStr()
		}
		if pcmName == "" {
			pcmName = pcmchPositionalString(args, 0)
		}
		bgmName := ""
		if v, ok := namedSoundArg(args, 10); ok {
			bgmName, _ = v.AsStr()
		}
		koeNo, hasKoe := namedSoundInt(args, 8)
		if hasKoe && koeNo < 0 {
			hasKoe = false
		}
		seNo, hasSe := namedSoundInt(args, 9)
		if hasSe && seNo < 0 {
			hasSe = false
		}

		selected := true
		switch {
		case pcmName != "":
			path, err := h.pcmAudioFile(pcmName)
			if err == nil {
				h.playPCMCHPath(ch, path, loopFlag, readyOnly, fadeIn)
			} else {
				core.Logf("siglus: PCMCH[%d] PLAY %s: %v", ch, pcmName, err)
				h.resetPCMCHChannel(ch)
			}
		case bgmName != "":
			file, _ := h.s.bgmResource(bgmName)
			if path, err := h.s.audioFile("bgm", file); err == nil {
				h.playPCMCHPath(ch, path, loopFlag, readyOnly, fadeIn)
			} else {
				core.Logf("siglus: PCMCH[%d] PLAY bgm %s: %v", ch, bgmName, err)
				h.resetPCMCHChannel(ch)
			}
		case hasKoe:
			if path, err := h.s.voiceFile(koeNo); err == nil {
				h.playPCMCHPath(ch, path, loopFlag, readyOnly, fadeIn)
			} else {
				core.Logf("siglus: PCMCH[%d] PLAY koe %d: %v", ch, koeNo, err)
				h.resetPCMCHChannel(ch)
			}
		case hasSe:
			selected = h.playPCMCHBySE(ch, seNo, loopFlag, readyOnly, fadeIn)
		default:
			selected = false
		}
		if !selected {
			h.storeOrPushPCMCHProp(ch, op, meta, args)
			return true
		}
		if waitFlag {
			h.waitPCMCH(ch, false, returns)
		}
	case vm.ELM_PCMCH_STOP:
		h.stopPCMCHChannel(ch, positionalSoundInt(args, 0, 0))
	case vm.ELM_PCMCH_PAUSE:
		if st := tbl.peek(ch); st != nil && st.playing && !st.paused {
			st.paused = true
			h.soundEvent(soundPause, pcmchChannel(ch), core.AudioEvent{})
		}
	case vm.ELM_PCMCH_RESUME, vm.ELM_PCMCH_RESUME_WAIT:
		// Rust：fade_time=位置参 0；只有 RESUME 接受具名 delay（RESUME_WAIT
		// 立即恢复，与 cmd_sound.cpp 一致）。delay 到期前保持暂停，由
		// tickPCMCHResume（TickFrame 每帧调用）恢复。
		fadeMS := positionalSoundInt(args, 0, 0)
		var delayMS int64
		if op == vm.ELM_PCMCH_RESUME {
			delayMS, _ = namedSoundInt(args, 0)
		}
		if st := tbl.peek(ch); st != nil && st.playing && st.paused {
			if delayMS > 0 {
				st.resumeAt = time.Now().Add(time.Duration(delayMS) * time.Millisecond)
				st.resumeFadeMS = fadeMS
			} else {
				h.resumePCMCHChannel(ch, st, fadeMS)
			}
		}
		if op == vm.ELM_PCMCH_RESUME_WAIT {
			h.waitPCMCH(ch, false, returns)
		}
	case vm.ELM_PCMCH_WAIT:
		h.waitPCMCH(ch, false, returns)
	case vm.ELM_PCMCH_WAIT_KEY:
		h.waitPCMCH(ch, true, returns)
	case vm.ELM_PCMCH_WAIT_FADE, vm.ELM_PCMCH_WAIT_FADE_KEY:
		h.waitPCMCHFade(ch, op == vm.ELM_PCMCH_WAIT_FADE_KEY, returns)
	case vm.ELM_PCMCH_CHECK:
		st := tbl.peek(ch)
		h.StackPush(vm.IntValue(boolInt(st != nil && st.playing && !st.paused)))
	case vm.ELM_PCMCH_SET_VOLUME:
		if !pcmchHasPositionalInt(args, 0) {
			h.storeOrPushPCMCHProp(ch, op, meta, args)
			return true
		}
		vol := min(255, max(0, positionalSoundInt(args, 0, 0)))
		h.setPCMCHVolume(ch, vol)
	case vm.ELM_PCMCH_SET_VOLUME_MAX:
		h.setPCMCHVolume(ch, 255)
	case vm.ELM_PCMCH_SET_VOLUME_MIN:
		h.setPCMCHVolume(ch, 0)
	case vm.ELM_PCMCH_GET_VOLUME:
		h.StackPush(vm.IntValue(tbl.at(ch).volume))
	default:
		h.storeOrPushPCMCHProp(ch, op, meta, args)
	}
	return true
}

func (h *hostBridge) resetPCMCHChannel(ch int) {
	st := h.pcmchStates().at(ch)
	st.playing, st.paused, st.loop, st.fading = false, false, false, false
	st.path, st.serial = "", 0
	st.fadeUntil = time.Time{}
	st.resumeAt = time.Time{}
	st.resumeFadeMS = 0
}

// resumePCMCHChannel 立即恢复一个暂停通道并发恢复事件（带淡入时长时先发 fade）。
func (h *hostBridge) resumePCMCHChannel(ch int, st *pcmchState, fadeMS int64) {
	st.paused = false
	st.resumeAt = time.Time{}
	st.resumeFadeMS = 0
	h.soundEvent(soundResume, pcmchChannel(ch), core.AudioEvent{})
	if fadeMS > 0 {
		ms := min(fadeMS, 120000)
		h.soundEvent(soundFade, pcmchChannel(ch), core.AudioEvent{Frames: uint32((ms*60 + 999) / 1000)})
	}
}

// tickPCMCHResume 到期恢复带 delay 的通道（host.go TickFrame 每帧调用）。
func (h *hostBridge) tickPCMCHResume(now time.Time) {
	tbl, ok := h.forms.extra["pcmch"].(*pcmchTable)
	if !ok || tbl == nil {
		return
	}
	for ch, st := range tbl.chs {
		if st == nil || !st.paused || st.resumeAt.IsZero() || now.Before(st.resumeAt) {
			continue
		}
		h.resumePCMCHChannel(ch, st, st.resumeFadeMS)
	}
}

// waitPCMCHFade 等待淡出结束。淡出截止时间在本地已知（stop 时设定），
// 故不用 voice 镜像而用跟踪事件按截止时间等待，宿主不回通知也不会悬挂；
// 这正是 voice 镜像路线做不到的一点（TickFrame 没有 PCMCH 截止检查）。
func (h *hostBridge) waitPCMCHFade(ch int, key, returns bool) {
	st := h.pcmchStates().peek(ch)
	if st == nil || !st.fading || !st.playing {
		if returns {
			h.StackPush(vm.IntValue(0))
		}
		return
	}
	totalMS := time.Until(st.fadeUntil).Milliseconds()
	if totalMS <= 0 {
		if returns {
			h.StackPush(vm.IntValue(0))
		}
		return
	}
	if st.waitEv == nil {
		st.waitEv = h.newTrackedEvent(0)
	}
	// PCMCH 淡入淡出等待在 Rust 侧位于 time_stop 门之外（pcm.tick）：
	// 标记 externClock，TIME_STOP 时仍按真实时间推进，不挂起 host 等待。
	st.waitEv.externClock = true
	st.waitEv.setEvent(0, int32(min(totalMS, 1<<31-1)), 0, 0, 1)
	h.startEventWait(st.waitEv, key, returns)
}

func (h *hostBridge) setPCMCHVolume(ch int, vol int64) {
	st := h.pcmchStates().at(ch)
	st.volume = vol
	if st.path != "" {
		h.soundEvent(soundVolume, pcmchChannel(ch), core.AudioEvent{Volume: float64(vol) / 255})
	}
}

func (h *hostBridge) playPCMCHBySE(ch int, seNo int64, loop, ready bool, fadeInMS int64) bool {
	// 来源已选中（Rust se_no 分支恒返回 Ok(true)），失败只记日志。
	if h.s.gameexe == nil {
		core.Logf("siglus: PCMCH[%d] PLAY se_no %d: no Gameexe SE table", ch, seNo)
		h.resetPCMCHChannel(ch)
		return true
	}
	name, ok := h.s.gameexe.GetIndexedUnquoted("SE", int(seNo))
	if !ok || name == "" {
		core.Logf("siglus: PCMCH[%d] PLAY se_no %d: SE table entry missing", ch, seNo)
		h.resetPCMCHChannel(ch)
		return true
	}
	// Rust 经 PcmEngine 播放（"wav" 子目录）；Go 的 SE 播放走 "se" 子目录，两边都试。
	path, err := h.tryAudioFile(name, "wav", "se", "pcm", "")
	if err != nil {
		core.Logf("siglus: PCMCH[%d] PLAY se_no %d (%s): %v", ch, seNo, name, err)
		h.resetPCMCHChannel(ch)
		return true
	}
	h.playPCMCHPath(ch, path, loop, ready, fadeInMS)
	return true
}
