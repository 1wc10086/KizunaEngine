// SPDX-License-Identifier: MPL-2.0

package session

import (
	"time"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// GLOBAL.PCMEVENT（chain[0]=52，数组形态 [52, ElmArray, idx, op...]）。
// 对应 Rust runtime/forms/pcmevent.rs：每个事件是一条"行列表调度器"，
// 按 ONESHOT/LOOP/RANDOM 依次或随机地把行文件播到全局 PCM（pcm_buf_no==-1）
// 或某个 PCMCH 通道，行间间隔 [min_time, max_time]。
//
// Frame ticks advance the schedule; script commands only read or change it.
// With time_type set, the latest sound duration is added to the next interval.

const (
	pcmEventTypeNone    int32 = -1
	pcmEventTypeOneshot int32 = 0
	pcmEventTypeLoop    int32 = 1
	pcmEventTypeRandom  int32 = 2
)

type pcmEventLine struct {
	file        string
	probability int32
	minTime     int32
	maxTime     int32
}

type pcmEventState struct {
	eventType  int32
	pcmBufNo   int32
	volumeType int32
	charaNo    int32
	timeType   bool
	realTime   bool
	lines      []pcmEventLine
	curLineNo  int32
	lastLineNo int32
	elapsedMS  int64
	intervalMS int64
}

func newPCMEventState() *pcmEventState {
	return &pcmEventState{
		eventType: pcmEventTypeNone, pcmBufNo: -1, volumeType: 2, charaNo: -1,
		curLineNo: -1, lastLineNo: -1, realTime: true,
	}
}

func (st *pcmEventState) reinit() { *st = *newPCMEventState() }

func (st *pcmEventState) active() bool { return st.eventType != pcmEventTypeNone }

type pcmEventTable struct {
	events   []*pcmEventState
	lastTick time.Time
}

func (t *pcmEventTable) at(idx int) *pcmEventState {
	for len(t.events) <= idx {
		t.events = append(t.events, newPCMEventState())
	}
	return t.events[idx]
}

func (h *hostBridge) pcmEvents() *pcmEventTable {
	return formExtra[*pcmEventTable](h, "pcmEvents", func() *pcmEventTable {
		return &pcmEventTable{}
	})
}

// 与 Rust next_random 相同的 xorshift，种子共用 hostBridge.rngState。
func (h *hostBridge) pcmEventNextRandom() uint32 {
	v := h.rngState
	if v == 0 {
		v = 0x12345678
	}
	v ^= v << 13
	v ^= v >> 17
	v ^= v << 5
	h.rngState = v
	return v
}

func (h *hostBridge) pcmEventRandomRange(minV, maxV int64) int64 {
	if maxV <= minV {
		return minV
	}
	return minV + int64(uint64(h.pcmEventNextRandom())%uint64(maxV-minV))
}

func collectPCMEventLines(args []vm.Value, random bool) []pcmEventLine {
	var out []pcmEventLine
	for _, v := range args {
		u := v.Unwrap()
		if s, ok := u.AsStr(); ok {
			if s == "" {
				continue
			}
			prob := int32(0)
			if random {
				prob = 1
			}
			out = append(out, pcmEventLine{file: s, probability: prob})
			continue
		}
		items, ok := u.AsList()
		if !ok || len(items) == 0 {
			continue
		}
		file, _ := items[0].AsStr()
		if file == "" {
			continue
		}
		line := pcmEventLine{file: file}
		intAt := func(i int) (int32, bool) {
			if i >= len(items) {
				return 0, false
			}
			n, ok := items[i].AsI64()
			return int32(n), ok
		}
		if random {
			line.probability = 1
			if n, ok := intAt(1); ok {
				line.probability = n
			}
			if n, ok := intAt(2); ok {
				line.minTime, line.maxTime = n, n
			}
			if n, ok := intAt(3); ok {
				line.maxTime = n
			}
		} else {
			if n, ok := intAt(1); ok {
				line.minTime, line.maxTime = n, n
			}
			if n, ok := intAt(2); ok {
				line.maxTime = n
			}
		}
		out = append(out, line)
	}
	return out
}

// playPCMEventLine 播一行并回该行实测时长（毫秒，time_type 调度用）。
// volume_type/chara_no 在通道路径上执行：音量按 routedVolumeRaw 折算后
// 下发，chara 记入通道。
func (h *hostBridge) playPCMEventLine(st *pcmEventState, file string) int64 {
	path, err := h.pcmAudioFile(file)
	if err != nil {
		core.Logf("siglus: PCMEVENT %s: %v", file, err)
		return 0
	}
	durationMS := int64(h.s.audioDurationMS(path))
	if st.pcmBufNo == -1 {
		h.playGlobalPCMPath(path)
		return durationMS
	}
	if st.pcmBufNo < 0 || st.pcmBufNo > pcmchMaxGuestChannel {
		core.Logf("siglus: PCMEVENT pcm_buf_no %d out of range for %s", st.pcmBufNo, file)
		return 0
	}
	ch := int(st.pcmBufNo)
	cst := h.pcmchStates().at(ch)
	cst.volumeType = st.volumeType
	cst.charaNo = st.charaNo
	if !h.playPCMCHPath(ch, path, false, false, 0) {
		return 0
	}
	// 路由音量在播放后下发（通道已进入播放态，setPCMCHVolume 会发 volume 事件）。
	h.setPCMCHVolume(ch, h.routedVolumeRaw(st.volumeType))
	return durationMS
}

func (h *hostBridge) selectPCMEventRandomLine(st *pcmEventState) int {
	n := len(st.lines)
	if n == 0 {
		return -1
	}
	st.lastLineNo = st.curLineNo
	weight := func(i int) int64 {
		p := int64(max(st.lines[i].probability, 0))
		if int32(i) == st.lastLineNo {
			return p
		}
		return p * 2
	}
	var total int64
	for i := range n {
		total += weight(i)
	}
	if total <= 0 {
		st.curLineNo = 0
		return 0
	}
	pos := h.pcmEventRandomRange(0, total)
	var cur int64
	for i := range n {
		cur += weight(i)
		if pos < cur {
			st.curLineNo = int32(i)
			return i
		}
	}
	st.curLineNo = int32(n - 1)
	return n - 1
}

func (h *hostBridge) tickPCMEvents(now time.Time) {
	tbl := h.pcmEvents()
	var realDelta int64
	if tbl.lastTick.IsZero() {
		tbl.lastTick = now
	} else if realDelta = now.Sub(tbl.lastTick).Milliseconds(); realDelta > 0 {
		tbl.lastTick = tbl.lastTick.Add(time.Duration(realDelta) * time.Millisecond)
	}
	gameDelta := realDelta
	if h.scriptSkipping() {
		gameDelta *= 32
	}
	for _, st := range tbl.events {
		if st == nil || !st.active() {
			continue
		}
		if st.realTime {
			st.elapsedMS += max(0, realDelta)
		} else {
			st.elapsedMS += max(0, gameDelta)
		}
		// As in tick_all, guard broken loops whose intervals are all zero.
		for iter := 0; iter < 1024; iter++ {
			if !st.active() || st.elapsedMS < st.intervalMS {
				break
			}
			var idx int
			switch st.eventType {
			case pcmEventTypeOneshot:
				idx = int(st.curLineNo) + 1
				if idx < 0 || idx >= len(st.lines) {
					st.reinit()
					break
				}
				st.curLineNo = int32(idx)
			case pcmEventTypeLoop:
				if len(st.lines) == 0 {
					st.reinit()
					break
				}
				n := int32(len(st.lines))
				st.curLineNo = ((st.curLineNo+1)%n + n) % n
				idx = int(st.curLineNo)
			case pcmEventTypeRandom:
				idx = h.selectPCMEventRandomLine(st)
				if idx < 0 {
					st.reinit()
					break
				}
			default:
				st.reinit()
			}
			if !st.active() {
				break
			}
			line := st.lines[idx]
			durationMS := h.playPCMEventLine(st, line.file)
			minT := int64(min(line.minTime, line.maxTime))
			maxT := int64(max(line.minTime, line.maxTime))
			nextMS := h.pcmEventRandomRange(minT, maxT)
			if st.timeType {
				// 下一行须等本行播完再加间隔（Rust prepare_next_play 同序）。
				nextMS += durationMS
			}
			if nextMS < 0 {
				nextMS = 0
			}
			st.elapsedMS, st.intervalMS = 0, nextMS
		}
	}
	if h.waitKind == waitPCMEvent {
		i := h.pcmEventWait.index
		if i >= len(tbl.events) || tbl.events[i] == nil || !tbl.events[i].active() {
			h.finishPCMEventWait(0)
		}
	}
}

type pcmEventWait struct {
	index   int
	keySkip bool
}

func (h *hostBridge) finishPCMEventWait(result int64) {
	// WAIT_KEY can release the script, but it does not stop scheduled audio.
	if h.pcmEventWait.keySkip {
		h.StackPush(vm.IntValue(result))
	}
	h.pcmEventWait = pcmEventWait{}
	h.waitKind = waitNone
	h.blockGen++
	h.scriptNeedsPump = true
}

func (h *hostBridge) pcmEventCommand(chain []int32, args []vm.Value, meta vm.CallMeta) bool {
	if len(chain) < 3 || chain[1] != vm.ElmArray {
		return false
	}
	idx := int(chain[2])
	if idx < 0 {
		idx = 0 // Rust chain[2].max(0)
	}
	if idx >= 1<<16 {
		return false
	}
	if len(chain) == 3 {
		// 数组元素引用本身（Rust 为无操作返回 true）：需要元素返回值时推引用。
		if meta.RetForm == int64(vm.FM_PCMEVENT) {
			h.StackPush(vm.ElementValue(append([]int32(nil), chain...)))
		}
		return true
	}
	if len(chain) > 4 {
		return false
	}
	op := chain[3]
	tbl := h.pcmEvents()
	st := tbl.at(idx)

	switch op {
	case vm.ELM_PCMEVENT_START_ONESHOT, vm.ELM_PCMEVENT_START_LOOP, vm.ELM_PCMEVENT_START_RANDOM:
		eventType := int32(pcmEventTypeNone)
		switch op {
		case vm.ELM_PCMEVENT_START_ONESHOT:
			eventType = pcmEventTypeOneshot
		case vm.ELM_PCMEVENT_START_LOOP:
			eventType = pcmEventTypeLoop
		case vm.ELM_PCMEVENT_START_RANDOM:
			eventType = pcmEventTypeRandom
		}
		random := eventType == pcmEventTypeRandom
		bufNo := int32(-1)
		if len(args) > 0 && args[0].Kind == vm.VInt {
			bufNo = int32(args[0].N)
		}
		volumeType := int32(2)
		if v, ok := namedSoundInt(args, 3); ok && v >= -1 && v <= 31 {
			volumeType = int32(v)
		}
		charaNo := int32(-1)
		if v, ok := namedSoundInt(args, 6); ok {
			charaNo = int32(v)
		}
		timeType := false
		if v, ok := namedSoundInt(args, 11); ok {
			timeType = v != 0
		}
		*st = *newPCMEventState()
		st.eventType = eventType
		st.pcmBufNo = bufNo
		st.volumeType = volumeType
		st.charaNo = charaNo
		st.timeType = timeType
		st.lines = collectPCMEventLines(args, random)
	case vm.ELM_PCMEVENT_STOP:
		stopPCM := optionalSoundInt(args, 0, 0) != 0
		wasActive, bufNo := st.active(), st.pcmBufNo
		if stopPCM {
			if bufNo == -1 {
				// Rust 特例：事件本身不活跃时不许停掉全局 PCM。
				if wasActive {
					h.stopGlobalPCM()
				}
			} else if bufNo >= 0 && bufNo <= pcmchMaxGuestChannel {
				h.stopPCMCHChannel(int(bufNo), 0)
			}
		}
		st.reinit()
	case vm.ELM_PCMEVENT_CHECK:
		h.StackPush(vm.IntValue(boolInt(st.active())))
	case vm.ELM_PCMEVENT_WAIT, vm.ELM_PCMEVENT_WAIT_KEY:
		// Only a one-shot has a completion edge. Poll the event itself
		// because subsequent line delays may depend on a random draw.
		if st.eventType == pcmEventTypeOneshot {
			h.pcmEventWait = pcmEventWait{index: idx, keySkip: op == vm.ELM_PCMEVENT_WAIT_KEY}
			h.keyDownSeen = false
			h.waitKind = waitPCMEvent
			h.blockGen++
			h.RequestProcBoundary(vm.ProcTimeWait)
		}
	default:
		return false
	}
	return true
}
