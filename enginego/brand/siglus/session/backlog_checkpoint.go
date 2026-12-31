// SPDX-License-Identifier: MPL-2.0

package session

import (
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

type backlogSaveID = [7]uint16

func (h *hostBridge) SelectionPointCreated(point *vm.ResumePoint) {
	if h.s == nil || h.forms == nil {
		return
	}
	now := time.Now()
	id := backlogSaveID{uint16(now.Year()), uint16(now.Month()), uint16(now.Day()),
		uint16(now.Hour()), uint16(now.Minute()), uint16(now.Second()), uint16(now.Nanosecond()/1_000_000)}
	if h.backlogCheckpoints == nil {
		h.backlogCheckpoints = make(map[backlogSaveID]*vm.ResumePoint)
	}
	for h.backlogCheckpoints[id] != nil {
		id[6]++
	}
	// A history line owns a reference, not another copy of the scene.
	// Discard checkpoints that are no longer reachable from the ring.
	used := make(map[backlogSaveID]bool)
	if history := h.forms.msgbk; history != nil {
		if !history.newMsg && history.cnt != 0 {
			entry := &history.history[history.insertPos]
			entry.saveID, entry.saveAvailable = id, true
		}
		for i := 0; i < history.cnt; i++ {
			entry := history.history[(history.startPos+i)%history.cntMax]
			if entry.saveAvailable {
				used[entry.saveID] = true
			}
		}
	}
	for old := range h.backlogCheckpoints {
		if !used[old] {
			delete(h.backlogCheckpoints, old)
		}
	}
	h.latestBacklogCheckpoint = id
	h.backlogCheckpoints[id] = point
}

func (h *hostBridge) queueBacklogLoad(id backlogSaveID) {
	h.pendingBacklogCheckpoint = &id
	h.RequestProcBoundary(vm.ProcScript)
}

func (h *hostBridge) applyBacklogLoad() {
	id := *h.pendingBacklogCheckpoint
	h.pendingBacklogCheckpoint = nil
	h.clearHostMenuWait()
	h.closeBacklogWindow()
	s := h.s
	if s.vm == nil {
		return
	}
	if s.vm.RestoreSelectionPoint(h.backlogCheckpoints[id]) {
		h.latestBacklogCheckpoint = id
		return
	}
	// Some original files contain only one stock stream. Use it only when
	// its declared ID matches the requested line. Otherwise follow the Rust
	// host's fallback to the current selection stack.
	ids, _ := h.forms.extra["selSaveIDs"].([]backlogSaveID)
	stock, _ := h.forms.extra["selSaveStock"].([]byte)
	if len(ids) == 1 && ids[0] == id && len(stock) > 0 && s.loadInnerLocalStream(stock) {
		return
	}
	s.vm.RestoreLastSelPoint()
}
