// SPDX-License-Identifier: MPL-2.0

package session

import (
	"maps"
	"slices"
	"time"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type selectionRuntime struct {
	stage, excall *stage.Snapshot
	forms localSaveForms
	globals vm.Globals
	script scriptState
	auto autoMode
	excallFont excallFontState
	counters []counter
	windows map[int64]*mwndTextState
	windowElement []int32
	windowNumbers [6]int64
	dynamics selectionDynamics
	excallCounters []counter
	history *msgbkState
	backlog []backlogUnit
	pending backlogUnit
	speaker, text, title string
	readFlags map[readFlag]struct{}
	buttonDisabled map[int32]bool
	buttonDisableAll, buttonTouchDisable bool
	excallReady, visible, hidden, unread bool
	timeStop, counterTimeStop, skipDisabled, skipUnread bool
	rng uint32
	g00bufs []string
}

func cloneMsgbk(st *msgbkState) *msgbkState {
	if st == nil {
		return nil
	}
	out := *st
	out.history = slices.Clone(st.history)
	for i := range out.history {
		out.history[i].voices = slices.Clone(out.history[i].voices)
	}
	return &out
}

func cloneSelectionGlobals(g *vm.Globals) vm.Globals {
	out := *g
	out.CurrentObjectChain = slices.Clone(g.CurrentObjectChain)
	out.IntProps = copyIntPropMap(g.IntProps)
	out.StrProps = copyStrPropMap(g.StrProps)
	out.FrameActions = make(map[uint32]*vm.FrameActionState, len(g.FrameActions))
	for key, entry := range g.FrameActions {
		if entry != nil {
			value := *entry
			value.ObjectChain = slices.Clone(entry.ObjectChain)
			value.FrameActionChain = slices.Clone(entry.FrameActionChain)
			out.FrameActions[key] = &value
		}
	}
	return out
}

func (h *hostBridge) SnapshotSelectionRuntime() any {
	f := h.forms
	st := &selectionRuntime{
		forms: snapshotLocalForms(h), globals: cloneSelectionGlobals(h.globals),
		script: h.script, auto: h.auto, excallFont: h.excallFont,
		counters: slices.Clone(h.counters), windows: cloneSelectionWindows(f.mwndTexts),
		windowElement: slices.Clone(f.curMwndElm),
		windowNumbers: [6]int64{int64(f.curMwndStage), f.curMwndNo, int64(f.curSelMwndStage), f.curSelMwndNo, f.lastMwndNo, f.lastSelMwndNo},
		dynamics: snapshotSelectionDynamics(f),
		history: cloneMsgbk(f.msgbk), backlog: slices.Clone(f.backlog), pending: f.backlogPending,
		speaker: h.s.speaker, text: h.s.text, title: h.sceneTitle, readFlags: copyReadFlagSet(h.readFlags),
		buttonDisabled: maps.Clone(f.mwndBtnDisabled), buttonDisableAll: f.mwndBtnDisableAll,
		buttonTouchDisable: f.mwndBtnTouchDisable, excallReady: f.excallReady,
		visible: h.messageVisible, hidden: h.hideMessages, unread: h.unreadFlag,
		timeStop: h.timeStop, counterTimeStop: h.counterTimeStop,
		skipDisabled: h.skipDisabled, skipUnread: h.skipUnread,
		rng: h.rngState, g00bufs: slices.Clone(f.g00bufs),
	}
	if counters, ok := f.extra["excallCounters1"].(*[]counter); ok && counters != nil {
		st.excallCounters = slices.Clone(*counters)
	}
	if h.s.stage != nil {
		snap := h.s.stage.Snapshot()
		st.stage = &snap
	}
	if h.s.excall != nil {
		snap := h.s.excall.Snapshot()
		st.excall = &snap
	}
	return st
}

func (h *hostBridge) RestoreSelectionRuntime(value any) bool {
	st, ok := value.(*selectionRuntime)
	if !ok {
		return value == nil
	}
	s := h.s
	now := time.Now()
	var excall *stage.Runtime
	if st.excall != nil && s.stage != nil {
		excall = s.stage.NewExcallStage()
		s.configureStage(excall)
		if err := excall.Restore(*st.excall, now); err != nil {
			core.Logf("siglus: restore selection EXCALL: %v", err)
			return false
		}
	}
	if st.stage != nil && s.stage != nil {
		if err := s.stage.Restore(*st.stage, now); err != nil {
			core.Logf("siglus: restore selection stage: %v", err)
			return false
		}
	}
	h.clearHostMenuWait()
	h.releaseExcallStage()
	s.excall = excall
	f := h.forms
	f.excallReady = st.excallReady
	f.intProps, f.strProps = copyIntPropMap(st.forms.intProps), copyStrPropMap(st.forms.strProps)
	f.intLists, f.strLists = copyIntListMap(st.forms.intLists), copyStrListMap(st.forms.strLists)
	f.cgFlags, f.bgmFlags = slices.Clone(st.forms.cgFlags), slices.Clone(st.forms.bgmFlags)
	f.msgbk, f.backlog, f.backlogPending = cloneMsgbk(st.history), slices.Clone(st.backlog), st.pending
	h.restoreG00Buffers(st.g00bufs)
	f.mwndBtnDisabled = maps.Clone(st.buttonDisabled)
	f.mwndBtnDisableAll, f.mwndBtnTouchDisable = st.buttonDisableAll, st.buttonTouchDisable
	for _, runtime := range []*stage.Runtime{s.stage, s.excall} {
		if runtime == nil {
			continue
		}
		runtime.SetMwndBtnDisableAll(st.buttonDisableAll)
		for i := range s.mwndBtnCount() {
			runtime.SetMwndBtnDisabled(int32(i), st.buttonDisabled[int32(i)])
		}
	}
	*h.globals = cloneSelectionGlobals(&st.globals)
	h.script, h.auto, h.excallFont = st.script, st.auto, st.excallFont
	h.counters, h.counterClock = slices.Clone(st.counters), now
	h.counterWait = counterThreshold{}
	h.timeStop, h.counterTimeStop = st.timeStop, st.counterTimeStop
	h.skipDisabled, h.skipUnread = st.skipDisabled, st.skipUnread
	h.rngState, h.readFlags = st.rng, copyReadFlagSet(st.readFlags)
	h.messageVisible, h.hideMessages, h.unreadFlag = st.visible, st.hidden, st.unread
	s.speaker, s.text, h.sceneTitle = st.speaker, st.text, st.title
	f.mwndTexts = cloneSelectionWindows(st.windows)
	f.curMwndElm = slices.Clone(st.windowElement)
	windows := st.windowNumbers
	f.curMwndStage, f.curMwndNo = int(windows[0]), windows[1]
	f.curSelMwndStage, f.curSelMwndNo = int(windows[2]), windows[3]
	f.lastMwndNo, f.lastSelMwndNo = windows[4], windows[5]
	for _, message := range f.mwndTexts {
		message.revealWait.finish()
		message.revealBase, message.revealAt = message.revealLen, now
	}
	st.dynamics.restore(f, now)
	if st.excallCounters != nil {
		counters := slices.Clone(st.excallCounters)
		f.extra["excallCounters1"] = &counters
	} else {
		delete(f.extra, "excallCounters1")
	}
	h.waitKind, h.waitMwnd = waitNone, nil
	h.clearMessageOnAdvance, h.waitKeyForce = false, false
	h.choicesList, h.choiceReadFlag = nil, nil
	h.resumeAfterRedraw = false
	h.hasChoice, h.revealPending = false, false
	h.buttonWaits, h.pendingButtons = nil, nil
	h.clearSyscomPending()
	f.groupWait, f.eventWait = nil, nil
	f.prompt = promptState{}
	h.cancelPointerPress()
	h.useCurrentInput()
	h.configSampleValid = false
	h.syncMwndVisibility()
	h.textRev++
	h.blockGen++
	h.scriptNeedsPump = true
	return true
}


func cloneSelectionWindows(src map[int64]*mwndTextState) map[int64]*mwndTextState {
	out := make(map[int64]*mwndTextState, len(src))
	for key, window := range src {
		if window != nil {
			copy := *window
			copy.rubies = slices.Clone(window.rubies)
			copy.styles = slices.Clone(window.styles)
			copy.readStock = slices.Clone(window.readStock)
			out[key] = &copy
		}
	}
	return out
}
