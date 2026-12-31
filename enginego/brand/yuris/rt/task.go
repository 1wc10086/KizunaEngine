package rt

import (
	"sort"

	"kizuna/enginego/brand/yuris/diag"
)

// 任务调度器：单一扁平任务链 + 逻辑帧泵 + TASK 续帧标志。
//
// # 语义三层出处
//
// ①手册：`basic/task.html`（任务 RETURN 即消灭；GOSUB 嵌套除外）、
// `control/task.html`（未指定任务 ID ⇒ 自身；`Z` = 执行优先度，省略 = 1）、
// `control/wait.html`（TIME=毫秒 / FRAME=帧）。
//
// ②真实脚本：ERIS 137 个 YSTB 中 TASK 10 次、TASKEND 2 次、WAIT 95 次；
// GOSUB 10,215 次 —— 帧调度主要由主循环 + WAIT[FRAME=1] 驱动。
//
// ③引擎取证（REA 0.495）：逐任务取 pc，**取指后先自增**再分派；处理体返回
// 0 = 继续、非 0 = 本任务本帧让出；任务链表为**按优先级降序的有序链表**
// （等键插在既有节点之后）；RETURNCODE 置 task+9，直到推进输入出现才恢复。

// TaskID 是任务名（引擎任务 ID 是 CP932 字节串；这里用文本）。
type TaskID string

// MainTaskID 是主线（系统）任务的脚本可见 ID（手册 basic/task.html）。
const MainTaskID TaskID = "SYSTEM"

// TaskView 是引擎任务记录的可观测投影（TASKINFO 的数据源）。
type TaskView struct {
	ID       TaskID
	ScriptID uint32
	PC       uint32
	Enabled  bool
	Active   bool
	Priority int64
	Finished bool
	Main     bool
}

// StepOutcome 是一条命令的执行结果（引擎处理体返回值语义）。
type StepOutcome int

const (
	// StepContinue 返回 0：继续泵下一条。
	StepContinue StepOutcome = iota
	// StepYield 返回非零：本任务本帧让出。
	StepYield
	// StepTextYield 文本行尾让出（RETURNCODE）：置 task+9，直到推进输入出现。
	StepTextYield
	// StepFinish 任务体走到基帧 RETURN：任务结束。
	StepFinish
	// StepExitProgram END：全程序退出（不是"结束当前任务"）。
	StepExitProgram
)

// ProgramExit 是一次全程序退出请求（官方 END 的内核投影）。
type ProgramExit struct {
	Restart bool
}

// Effect 是处理器产生的调度副作用。
type Effect struct {
	Kind   EffectKind
	Seed   TaskSeed
	ID     TaskID
	Enable bool
}

// EffectKind 是副作用种类。
type EffectKind int

const (
	EffectRequestExtraFrame EffectKind = iota
	EffectSpawnTask
	EffectSetEnabled
	EffectSetActive
	EffectFinishTask
)

// TaskSeed 是新任务种子。
type TaskSeed struct {
	ID       TaskID
	ScriptID uint32
	PC       uint32
	Enabled  bool
	Active   bool
	Priority int64
	Main     bool
}

// MainTaskSeed 建主线（系统）任务种子（手册：默认优先级 100）。
func MainTaskSeed(scriptID, pc uint32) TaskSeed {
	return TaskSeed{ID: MainTaskID, ScriptID: scriptID, PC: pc, Enabled: true, Active: true, Priority: 100, Main: true}
}

// TaskNode 是任务节点（引擎任务记录字段）。
type TaskNode struct {
	ID         TaskID
	Main       bool
	ScriptID   uint32
	PC         uint32
	WaitFrames uint32
	DeadlineMS *uint32
	Enabled    bool
	Active     bool
	Priority   int64
	Finished   bool
	TextRest   bool
	LastFrame  uint64
	Seq        uint64
	Steps      uint64
}

// reconfigure 是重配置（同 ID TASK）：换入口、清等待、恢复运行；steps/seq 保留。
func (n *TaskNode) reconfigure(seed TaskSeed) {
	n.ScriptID = seed.ScriptID
	n.PC = seed.PC
	n.WaitFrames = 0
	n.DeadlineMS = nil
	n.Enabled = seed.Enabled
	n.Active = seed.Active
	n.Priority = seed.Priority
	n.Finished = false
	n.TextRest = false
}

// TaskFailure describes a command error that removed its task from the chain.
type TaskFailure struct {
	ID       TaskID
	ScriptID uint32
	PC       uint32
	Main     bool
	Diag     diag.Diag
}

// ChainReport 是一次 vsync 链的量化报告。
type ChainReport struct {
	LogicalFrames  uint32
	TasksStepped   uint64
	CommandsPumped uint64
	Failures       []TaskFailure
	MainFinished   bool // 本次 vsync 中发生，不代表整个会话已结束。
	LiveTasks      int  // 续帧和新节点合并后仍启用、活跃且未结束的任务（含等待）。
	ProgramExit    *ProgramExit
}

// TaskExecutor 是命令执行器抽象（由 VM 实现）。
type TaskExecutor interface {
	BeginLogicalFrame(frame uint64)
	EndLogicalFrame(frame uint64)
	StepCommand(task *TaskNode) (StepOutcome, diagErr)
	SyncTaskView(view []TaskView)
	DrainEffects() []Effect
	TaskRemoved(id TaskID)
	TextAutoMode() bool
	ConsumeTextClearRequest()
	// TextRevealComplete 是官方 `FUN_004046fc` 收尾判据 `0x404818`
	// （标志游标 >= 总数）；5xx 商业族另把“无目标层”视为完成。
	// 参考 `Vm::text_reveal_complete` 只读游标，**不**掺点击状态。
	TextRevealComplete() bool
	DialogPending(task TaskID) bool
}

// diagErr 是执行器错误类型别名（避免在接口里重复 import diag 的名字）。
type diagErr = diag.Diag

// Scheduler 是逻辑帧驱动器。
type Scheduler struct {
	nodes   []TaskNode
	frame   uint64
	nextSeq uint64
	extra   bool
	pumpCap *int
}

// NewScheduler 建空调度器。
func NewScheduler() *Scheduler { return &Scheduler{} }

// SetPumpCap 运行期调整泵上限（nil = 与引擎同构的无限泵）。
func (s *Scheduler) SetPumpCap(cap *int) { s.pumpCap = cap }

// Spawn 建任务并插入有序链，返回插入位置。
func (s *Scheduler) Spawn(seed TaskSeed) int {
	seq := s.nextSeq
	s.nextSeq++
	node := TaskNode{
		ID: seed.ID, Main: seed.Main, ScriptID: seed.ScriptID, PC: seed.PC,
		Enabled: seed.Enabled, Active: seed.Active, Priority: seed.Priority,
		Seq: seq,
	}
	return insertSorted(&s.nodes, node)
}

// Upsert 是同 ID 重配置；不存在则新建。
func (s *Scheduler) Upsert(seed TaskSeed) int {
	for i := range s.nodes {
		if s.nodes[i].ID == seed.ID {
			node := s.nodes[i]
			s.nodes = append(s.nodes[:i], s.nodes[i+1:]...)
			node.reconfigure(seed)
			return insertSorted(&s.nodes, node)
		}
	}
	return s.Spawn(seed)
}

// FinishByID 立即摘链（引擎 0x452364）：EXIST 立即为 0。
func (s *Scheduler) FinishByID(id TaskID) bool {
	for i := range s.nodes {
		if s.nodes[i].ID == id {
			s.nodes = append(s.nodes[:i], s.nodes[i+1:]...)
			return true
		}
	}
	return false
}

// SetEnabled 只改启用位。
func (s *Scheduler) SetEnabled(id TaskID, enabled bool) bool {
	for i := range s.nodes {
		if s.nodes[i].ID == id {
			s.nodes[i].Enabled = enabled
			return true
		}
	}
	return false
}

// SetActive 只改 A 字节。
func (s *Scheduler) SetActive(id TaskID, active bool) bool {
	for i := range s.nodes {
		if s.nodes[i].ID == id {
			s.nodes[i].Active = active
			return true
		}
	}
	return false
}

// Nodes 是链视图（诊断）。
func (s *Scheduler) Nodes() []TaskNode { return s.nodes }

// FindByID 按 ID 查任务（已结束视为不存在）。
func (s *Scheduler) FindByID(id TaskID) *TaskNode {
	for i := range s.nodes {
		if s.nodes[i].ID == id && !s.nodes[i].Finished {
			return &s.nodes[i]
		}
	}
	return nil
}

// MainNode 返回主线任务节点。
func (s *Scheduler) MainNode() *TaskNode {
	for i := range s.nodes {
		if s.nodes[i].Main && !s.nodes[i].Finished {
			return &s.nodes[i]
		}
	}
	return nil
}

// Frame 是当前逻辑帧号。
func (s *Scheduler) Frame() uint64 { return s.frame }

// TextWaiting 报告是否有任务停在文本让出（task+9）。
func (s *Scheduler) TextWaiting() bool {
	for i := range s.nodes {
		if s.nodes[i].TextRest {
			return true
		}
	}
	return false
}

// TickFrame 跑一个 vsync 链（含 TASK 续帧），返回量化报告。
func (s *Scheduler) TickFrame(exec TaskExecutor, nowMS uint32) ChainReport {
	var report ChainReport
	for {
		s.extra = false
		s.frame++
		exec.BeginLogicalFrame(s.frame)
		s.stepFrame(exec, nowMS, &report)
		exec.EndLogicalFrame(s.frame)
		report.LogicalFrames++
		// A frame can contain another logical frame (TASK[RESTART]). Remember
		// a main task that finished even if a later effect reuses its ID.
		for i := range s.nodes {
			if s.nodes[i].Main && s.nodes[i].Finished {
				report.MainFinished = true
				break
			}
		}
		if report.ProgramExit != nil {
			break
		}
		if !s.extra {
			break
		}
	}
	if report.ProgramExit != nil {
		report.MainFinished = true
		for i := range s.nodes {
			s.nodes[i].Finished = true
		}
	}
	// Count waiting tasks too: a yielded title/scenario task keeps the session
	// alive even when SYSTEM_START reached its final instruction this frame.
	kept := s.nodes[:0]
	for i := range s.nodes {
		n := &s.nodes[i]
		if n.Finished {
			continue
		}
		if n.Active && n.Enabled {
			report.LiveTasks++
		}
		kept = append(kept, *n)
	}
	clear(s.nodes[len(kept):])
	s.nodes = kept
	return report
}

func (s *Scheduler) stepFrame(exec TaskExecutor, nowMS uint32, report *ChainReport) {
	stamp := s.frame
	nodes := s.nodes
	// 链长在入口快照：步进中新建的节点留给下一逻辑帧。
	end := len(nodes)
	ctx := &pumpCtx{cap: s.pumpCap, nextSeq: s.nextSeq, viewDirty: true}
	for visited, next := 0, 0; visited < end && next < len(nodes); {
		i := next
		next++
		if nodes[i].LastFrame == stamp {
			continue
		}
		nodes[i].LastFrame = stamp
		visited++
		if !nodes[i].Enabled || !nodes[i].Active || nodes[i].Finished {
			continue
		}
		// 文本等待（task+9）：自动模式下按官方收尾判据恢复；手动模式无条件恢复。
		if nodes[i].TextRest {
			if exec.TextAutoMode() && !exec.TextRevealComplete() {
				continue
			}
			nodes[i].TextRest = false
			exec.ConsumeTextClearRequest()
		}
		if exec.DialogPending(nodes[i].ID) {
			continue
		}
		if nodes[i].WaitFrames > 0 {
			nodes[i].WaitFrames--
		}
		timeResting := false
		if dl := nodes[i].DeadlineMS; dl != nil {
			if nowMS < *dl {
				timeResting = true
			} else {
				nodes[i].DeadlineMS = nil
			}
		}
		if nodes[i].WaitFrames > 0 || timeResting {
			continue
		}
		seq := nodes[i].Seq
		before := len(nodes)
		pumpNode(exec, &nodes, seq, ctx, report)
		// 新任务在帧末并入，只有 TASKEND 会改变当前索引。摘链后才回头
		// 扫描；通常一个逻辑帧只需线性遍历，且不会遗漏移位后的任务。
		if len(nodes) != before {
			next = 0
		}
		report.TasksStepped++
		if ctx.programExit != nil {
			break
		}
	}
	s.nextSeq = ctx.nextSeq
	extra := ctx.extra
	pending := ctx.pending
	if ctx.programExit != nil {
		for i := range pending {
			pending[i].Finished = true
		}
		pending = nil
	}
	nodes = append(nodes, pending...)
	sortNodes(nodes)
	s.nodes = nodes
	s.extra = s.extra || extra
	report.ProgramExit = ctx.programExit
}

func insertSorted(nodes *[]TaskNode, node TaskNode) int {
	pos := len(*nodes)
	for i, n := range *nodes {
		if n.Priority < node.Priority {
			pos = i
			break
		}
	}
	*nodes = append(*nodes, TaskNode{})
	copy((*nodes)[pos+1:], (*nodes)[pos:])
	(*nodes)[pos] = node
	return pos
}

func sortNodes(nodes []TaskNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Priority != nodes[j].Priority {
			return nodes[i].Priority > nodes[j].Priority
		}
		return nodes[i].Seq < nodes[j].Seq
	})
}

func viewOf(nodes []TaskNode, pending []TaskNode) []TaskView {
	out := make([]TaskView, 0, len(nodes)+len(pending))
	for i := range nodes {
		out = append(out, TaskView{
			ID: nodes[i].ID, ScriptID: nodes[i].ScriptID, PC: nodes[i].PC,
			Enabled: nodes[i].Enabled, Active: nodes[i].Active, Priority: nodes[i].Priority,
			Finished: nodes[i].Finished, Main: nodes[i].Main,
		})
	}
	for i := range pending {
		out = append(out, TaskView{
			ID: pending[i].ID, ScriptID: pending[i].ScriptID, PC: pending[i].PC,
			Enabled: pending[i].Enabled, Active: pending[i].Active, Priority: pending[i].Priority,
			Finished: pending[i].Finished, Main: pending[i].Main,
		})
	}
	return out
}

type pumpCtx struct {
	cap         *int
	extra       bool
	pending     []TaskNode
	nextSeq     uint64
	programExit *ProgramExit
	viewDirty   bool
}

func pumpNode(exec TaskExecutor, nodes *[]TaskNode, seq uint64, ctx *pumpCtx, report *ChainReport) {
	cap := ctx.cap
	pumped := 0
	finished := false
	curIndex := -1
	if ctx.viewDirty {
		exec.SyncTaskView(viewOf(*nodes, ctx.pending))
		ctx.viewDirty = false
	}
	for {
		if cap != nil && pumped >= *cap {
			break
		}
		cur := curIndex
		if cur < 0 || cur >= len(*nodes) || (*nodes)[cur].Seq != seq {
			cur = -1
			for i := range *nodes {
				if (*nodes)[i].Seq == seq {
					cur = i
					break
				}
			}
			if cur < 0 {
				break
			}
			curIndex = cur
		}
		scriptID, pc := (*nodes)[cur].ScriptID, (*nodes)[cur].PC
		out, derr := exec.StepCommand(&(*nodes)[cur])
		stepErr := derr.Code != ""
		chainChanged := false
		for _, effect := range exec.DrainEffects() {
			switch effect.Kind {
			case EffectRequestExtraFrame:
				ctx.extra = true
			case EffectSpawnTask:
				merged := false
				for i := range *nodes {
					if (*nodes)[i].ID == effect.Seed.ID {
						(*nodes)[i].reconfigure(effect.Seed)
						merged = true
						break
					}
				}
				if !merged {
					for i := range ctx.pending {
						if ctx.pending[i].ID == effect.Seed.ID {
							ctx.pending[i].reconfigure(effect.Seed)
							merged = true
							break
						}
					}
				}
				if !merged {
					s := ctx.nextSeq
					ctx.nextSeq++
					ctx.pending = append(ctx.pending, TaskNode{
						ID: effect.Seed.ID, Main: effect.Seed.Main, ScriptID: effect.Seed.ScriptID,
						PC: effect.Seed.PC, Enabled: effect.Seed.Enabled, Active: effect.Seed.Active,
						Priority: effect.Seed.Priority, Seq: s,
					})
				}
				chainChanged = true
			case EffectSetEnabled:
				merged := false
				for i := range *nodes {
					if (*nodes)[i].ID == effect.ID {
						(*nodes)[i].Enabled = effect.Enable
						merged = true
						break
					}
				}
				if !merged {
					for i := range ctx.pending {
						if ctx.pending[i].ID == effect.ID {
							ctx.pending[i].Enabled = effect.Enable
							break
						}
					}
				}
				chainChanged = true
			case EffectSetActive:
				merged := false
				for i := range *nodes {
					if (*nodes)[i].ID == effect.ID {
						(*nodes)[i].Active = effect.Enable
						merged = true
						break
					}
				}
				if !merged {
					for i := range ctx.pending {
						if ctx.pending[i].ID == effect.ID {
							ctx.pending[i].Active = effect.Enable
							break
						}
					}
				}
				chainChanged = true
			case EffectFinishTask:
				removed := false
				for i := range *nodes {
					if (*nodes)[i].ID == effect.ID && !(*nodes)[i].Finished {
						removed = true
						if (*nodes)[i].Seq == seq {
							finished = true
						}
						report.MainFinished = report.MainFinished || (*nodes)[i].Main
						*nodes = append((*nodes)[:i], (*nodes)[i+1:]...)
						exec.TaskRemoved(effect.ID)
						break
					}
				}
				if !removed {
					for i := range ctx.pending {
						if ctx.pending[i].ID == effect.ID {
							ctx.pending = append(ctx.pending[:i], ctx.pending[i+1:]...)
							exec.TaskRemoved(effect.ID)
							break
						}
					}
				}
				chainChanged = true
			}
		}
		if chainChanged {
			curIndex = -1
			exec.SyncTaskView(viewOf(*nodes, ctx.pending))
			ctx.viewDirty = false
		}
		if finished {
			break
		}
		switch {
		case stepErr:
			// 和 Yield 一样按创建序号重查：本命令的 TASKEND 可能已移动当前节点。
			if chainChanged {
				cur = -1
				for i := range *nodes {
					if (*nodes)[i].Seq == seq {
						cur = i
						break
					}
				}
				if cur < 0 {
					break
				}
			}
			n := &(*nodes)[cur]
			report.Failures = append(report.Failures, TaskFailure{
				ID: n.ID, ScriptID: scriptID, PC: pc, Main: n.Main, Diag: derr,
			})
			n.Finished = true
			n.Steps++
			exec.TaskRemoved(n.ID)
			ctx.viewDirty = true
		case out == StepContinue:
			if chainChanged {
				found := false
				for i := range *nodes {
					if (*nodes)[i].Seq == seq {
						found = true
						break
					}
				}
				if !found {
					break
				}
			}
			pumped++
		case out == StepYield || out == StepTextYield:
			if chainChanged {
				found := -1
				for i := range *nodes {
					if (*nodes)[i].Seq == seq {
						found = i
						break
					}
				}
				if found < 0 {
					break
				}
				cur = found
			}
			pumped++
			(*nodes)[cur].Steps++
			if out == StepTextYield {
				(*nodes)[cur].TextRest = true
			}
		case out == StepFinish:
			if chainChanged {
				found := -1
				for i := range *nodes {
					if (*nodes)[i].Seq == seq {
						found = i
						break
					}
				}
				if found < 0 {
					break
				}
				cur = found
			}
			pumped++
			(*nodes)[cur].Finished = true
			(*nodes)[cur].Steps++
			exec.TaskRemoved((*nodes)[cur].ID)
			ctx.viewDirty = true
		case out == StepExitProgram:
			if chainChanged {
				found := -1
				for i := range *nodes {
					if (*nodes)[i].Seq == seq {
						found = i
						break
					}
				}
				if found < 0 {
					break
				}
				cur = found
			}
			pumped++
			(*nodes)[cur].Finished = true
			(*nodes)[cur].Steps++
			// restart 位来自 END 命令（StepExitProgram 的载荷）。
			restart := false
			if rr, ok := exec.(interface{ ProgramRestart() bool }); ok {
				restart = rr.ProgramRestart()
			}
			ctx.programExit = &ProgramExit{Restart: restart}
			exec.TaskRemoved((*nodes)[cur].ID)
			ctx.viewDirty = true
		}
		if stepErr || out != StepContinue {
			break
		}
	}
	report.CommandsPumped += uint64(pumped)
}
