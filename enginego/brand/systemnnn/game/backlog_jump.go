package game

// 本文件移植回想的"跳回脚本"检查点：capture_jump / jump_info / restore_jump /
// trim_backlog / clear_jumps 以及 inherit_backlog 所需的 JumpPoint 列表。
//
// 每个 JumpPoint 保存一条完整原生快照。快照里不写回想本身
// （save_snapshot(out,false)），因为可见的日志会在恢复后原地换回。
// JumpID 只属于活动会话，普通存档从不序列化它。

import (
	"kizuna/enginego/brand/systemnnn/save"
)

// jumpPoint 是一条回想跳转检查点，对应参考 Impl::JumpPoint。
type jumpPoint struct {
	line        BacklogEntry
	cursor      uint32
	backlogSize int
	randomState uint32
	mouseX      int
	mouseY      int
	state       []byte
}

// findJump 返回 id 对应的检查点下标；不存在时为 -1。
func (s *Session) findJump(id uint64) int {
	if id == 0 {
		return -1
	}
	for i := range s.jumps {
		if s.jumps[i].line.JumpID == id {
			return i
		}
	}
	return -1
}

// forgetJump 丢弃一条检查点并归还它的字节预算。
func (s *Session) forgetJump(id uint64) {
	if id == 0 {
		return
	}
	index := s.findJump(id)
	if index < 0 {
		return
	}
	s.jumpBytes -= len(s.jumps[index].state)
	if s.jumpBytes < 0 {
		s.jumpBytes = 0
	}
	s.jumps = append(s.jumps[:index], s.jumps[index+1:]...)
}

// captureJump 为最新一条回想行建立检查点。
//
// jumpPending 由消息打印路径设置；只有停在 WaitDialogue 时才能存放。
// 超过预算的检查点直接放弃，并按先进先出淘汰旧检查点。
func (s *Session) captureJump(cursor uint32) {
	if !s.jumpPending || s.frame.Wait != WaitDialogue || len(s.backlog) == 0 {
		return
	}
	s.jumpPending = false
	line := &s.backlog[len(s.backlog)-1]
	id := line.JumpID
	if id == 0 {
		id = s.nextJumpID
		s.nextJumpID++
	}
	s.forgetJump(line.JumpID)
	line.JumpID = 0
	if cursor == 0 {
		return
	}
	writer := save.NewSnapshotWriter(64 * 1024)
	if err := s.writeSnapshot(writer, false); err != nil {
		return
	}
	if len(writer.Bytes) > BacklogJumpBudget {
		return
	}
	saved := *line
	saved.JumpID = id
	s.jumps = append(s.jumps, jumpPoint{
		line:        saved,
		cursor:      cursor,
		backlogSize: len(s.backlog),
		randomState: s.randomState,
		mouseX:      s.lastInput.MouseX,
		mouseY:      s.lastInput.MouseY,
		state:       writer.Bytes,
	})
	line.JumpID = id
	s.jumpBytes += len(writer.Bytes)
	for s.jumpBytes > BacklogJumpBudget && len(s.jumps) != 0 {
		evicted := s.jumps[0].line.JumpID
		for i := range s.backlog {
			if s.backlog[i].JumpID == evicted {
				s.backlog[i].JumpID = 0
			}
		}
		s.forgetJump(evicted)
	}
}

// jumpInfo 汇总一条检查点的游标、需要保留的回想行数与随机/鼠标状态。
func (s *Session) jumpInfo(id uint64) (BacklogJump, bool) {
	if id == 0 || s.hasUIMode || s.replayActive() {
		return BacklogJump{}, false
	}
	index := s.findJump(id)
	if index < 0 {
		return BacklogJump{}, false
	}
	lineIndex := -1
	for i := range s.backlog {
		if s.backlog[i].JumpID == id {
			lineIndex = i
			break
		}
	}
	if lineIndex < 0 {
		return BacklogJump{}, false
	}
	keep := uint32(lineIndex + 1)
	if int(keep) >= s.jumps[index].backlogSize {
		// 活动日志已经淘汰过更早的行，回放不需要再裁剪。
		keep = 0
	}
	point := &s.jumps[index]
	return BacklogJump{
		JournalCursor: point.cursor,
		KeepBacklog:   keep,
		RandomState:   point.randomState,
		MouseX:        point.mouseX,
		MouseY:        point.mouseY,
	}, true
}

// restoreJump 按游标恢复一条检查点。
//
// 快照走与普通读档相同的解析/校验路径，失败时不会改动会话；
// 成功后换回可见前缀，并丢弃比目标更新的检查点。
func (s *Session) restoreJump(id uint64, cursor uint32) bool {
	info, ok := s.jumpInfo(id)
	if !ok || cursor == 0 || info.JournalCursor != cursor {
		return false
	}
	index := s.findJump(id)
	if index < 0 {
		return false
	}
	point := s.jumps[index]
	lineIndex := -1
	for i := range s.backlog {
		if s.backlog[i].JumpID == id {
			lineIndex = i
			break
		}
	}
	if lineIndex < 0 {
		return false
	}
	prefix := make([]BacklogEntry, 0, lineIndex+1)
	prefix = append(prefix, s.backlog[:lineIndex]...)
	prefix = append(prefix, point.line)

	reader := save.NewSnapshotReader(point.state)
	if err := s.readSnapshot(reader); err != nil {
		return false
	}
	s.backlog = prefix
	for len(s.jumps) != 0 && s.jumps[len(s.jumps)-1].line.JumpID != id {
		last := len(s.jumps) - 1
		s.jumpBytes -= len(s.jumps[last].state)
		s.jumps = s.jumps[:last]
	}
	if s.jumpBytes < 0 {
		s.jumpBytes = 0
	}
	s.jumpPending = false
	return true
}

// clearJumps 丢弃全部检查点（读档/恢复快照时）。
func (s *Session) clearJumps() {
	s.jumps = nil
	s.jumpBytes = 0
	s.jumpPending = false
}

// CaptureBacklogJump 为最新回想行建立跳转检查点（游标 0 只清旧 ID）。
// 对应参考 GameSession::capture_backlog_jump。
func (s *Session) CaptureBacklogJump(cursor uint32) { s.captureJump(cursor) }

// BacklogJump 返回一条跳转的摘要；ID 无效或当前不可回放时 ok 为 false。
// 对应参考 GameSession::backlog_jump。
func (s *Session) BacklogJump(id uint64) (BacklogJump, bool) { return s.jumpInfo(id) }

// RestoreBacklogJump 按游标恢复一条跳转；失败时返回 false 且不改状态。
// 对应参考 GameSession::restore_backlog_jump。
func (s *Session) RestoreBacklogJump(id uint64, cursor uint32) bool {
	return s.restoreJump(id, cursor)
}

// TrimReplayedBacklog 裁剪回放后的回想；非法上限保持原状。
// 对应参考 GameSession::trim_replayed_backlog。
func (s *Session) TrimReplayedBacklog(keep uint32) { s.trimBacklog(keep) }
