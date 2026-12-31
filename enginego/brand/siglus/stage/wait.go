// SPDX-License-Identifier: MPL-2.0

package stage

// 舞台自有效果（STAGE.EFFECT *_EVE.WAIT/WAIT_KEY）与舞台震屏
// （STAGE.QUAKE WAIT/WAIT_KEY、START_*_WAIT）的等待登记与轮询。
//
// 口径来自 siglus_rs-main：
//   - forms/stage.rs dispatch_stage_effect_op 的 IntEventDispatchAction::Wait
//     → runtime/wait.rs wait_stage_effect：等到对应 IntEvent 的 check_event()
//     为假；WAIT_KEY 额外吃 DECIDE down-up（finish_wait_skipped_event：
//     end_event + frame），自然结束/跳过回填 0/1。
//   - forms/stage.rs dispatch_stage_quake_item_op 的 wait_quake：等到
//     ScreenQuakeState::is_active() 为假；WAIT_KEY 跳过时 stop_waited_quake
//     （reinit），quake 没有返回值标记，命令本身按 push_ok 立即推 0。
//
// 舞台不能阻塞 VM，因此这里只负责"登记 + 判定"：命令经 emitStageWait 把
// 请求交给会话（session.configureStage 注册的回调），会话进入等待并每帧
// 用本文件的 Active/Finish 轮询同一个 Runtime。
//
// 等待绑定发起它的 Runtime，避免同一槽号在主舞台与 EXCALL 间串用。

// StageWaitKind 区分舞台效果等待与舞台震屏等待。
type StageWaitKind int

const (
	// StageWaitEffect 是 STAGE[s].EFFECT[i].<EVE>.WAIT/WAIT_KEY。
	StageWaitEffect StageWaitKind = iota
	// StageWaitQuake 是 STAGE[s].QUAKE[i].WAIT/WAIT_KEY 与 START*_WAIT。
	StageWaitQuake
)

// StageWaitRequest 是一次舞台等待的登记（Rust EventWait::StageEffect /
// QuakeWait::Stage 的 Go 对应物）。
type StageWaitRequest struct {
	// Runtime 是发起等待的具体舞台形态，会话必须用它轮询/结束等待。
	Runtime *Runtime
	Kind    StageWaitKind
	Stage   int32
	Index   int32
	// Op 是效果的规范 op（ELM_EFFECT_* 标量码）；震屏为 0。
	Op int32
	// KeySkip：WAIT_KEY，DECIDE down-up 可提前结束。
	KeySkip bool
	// Returns：WAIT_KEY，唤醒/跳过时回填 1（震屏恒 false）。
	Returns bool
	// PushZero：震屏命令在等待前返回 0；效果等待的结果在结束时补。
	PushZero bool
}

// Active 报告绑定 Runtime 上的等待是否仍需继续。
// 目标已被清掉（效果列表截断、震屏 reinit、Runtime Reset）时为假。
func (req StageWaitRequest) Active() bool {
	if req.Runtime == nil {
		return false
	}
	return req.Runtime.StageWaitActive(req)
}

// Finish 强制结束等待目标（WAIT_KEY 按键、全局跳过口径）：
// 效果 end_event + frame（Rust finish_wait_skipped_event）；震屏 reinit
// （Rust stop_waited_quake）。
func (req StageWaitRequest) Finish() {
	if req.Runtime != nil {
		req.Runtime.FinishStageWait(req)
	}
}

// StageWaitHook 由会话按 Runtime 注册（session.configureStage）。
type StageWaitHook func(StageWaitRequest)

// SetStageWaitHook 注册/注销一个舞台形态的等待通知。hook 为 nil 时注销。
func (r *Runtime) SetStageWaitHook(hook StageWaitHook) {
	if r != nil {
		r.stageWaitHook = hook
	}
}

// emitStageWait 把等待登记交给会话（未注册时静默：独立舞台测试保持旧行为）。
func (r *Runtime) emitStageWait(req StageWaitRequest) {
	if r == nil || r.stageWaitHook == nil {
		return
	}
	req.Runtime = r
	r.stageWaitHook(req)
}

// StageWaitActive 是轮询谓词：效果看 IntEvent.check_event，震屏看
// ScreenQuakeState 同款的 is_active（qtype>=0 且 total_time>0）。
func (r *Runtime) StageWaitActive(req StageWaitRequest) bool {
	if r == nil {
		return false
	}
	switch req.Kind {
	case StageWaitEffect:
		e := r.stageEffectAt(req.Stage, req.Index)
		if e == nil {
			return false
		}
		ev := e.eventReadonly(req.Op)
		if ev == nil {
			return false
		}
		return ev.checkEvent()
	case StageWaitQuake:
		return quakeActive(r.quakeAt(req.Stage, req.Index))
	}
	return false
}

// FinishStageWait 强制结束等待目标。
func (r *Runtime) FinishStageWait(req StageWaitRequest) {
	if r == nil {
		return
	}
	switch req.Kind {
	case StageWaitEffect:
		e := r.stageEffectAt(req.Stage, req.Index)
		if e == nil {
			return
		}
		ev := e.eventReadonly(req.Op)
		if ev == nil {
			return
		}
		ev.endEvent()
		ev.tick(0, 0)
		// 效果值跳到终值，逐帧参数缓存（stageFxCache）需失效。
		r.fxRev++
	case StageWaitQuake:
		if q := r.quakeAt(req.Stage, req.Index); q != nil {
			q.reinit()
			r.fxRev++
		}
	}
}

func (r *Runtime) stageEffectAt(stage, idx int32) *stageEffectState {
	if r == nil || stage < 0 || stage >= stageCount || idx < 0 || idx >= maxObjects {
		return nil
	}
	list := r.stageEffects[stage]
	if int(idx) >= len(list) {
		return nil
	}
	return list[idx]
}

func (r *Runtime) quakeAt(stage, idx int32) *quakeState {
	if r == nil || stage < 0 || stage >= stageCount || idx < 0 || idx >= maxQuakes {
		return nil
	}
	list := r.quakes[stage]
	if int(idx) >= len(list) {
		return nil
	}
	return list[idx]
}

// quakeActive 与 quakeStateToParam 的 Active 判据一致（Rust is_active）。
func quakeActive(q *quakeState) bool {
	return q != nil && q.active && q.qtype >= 0 && q.timeMS > 0
}
