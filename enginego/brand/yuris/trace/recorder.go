package trace

import (
	"sync"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/rt"
)

// Recorder 把内核事件流映射成稳定记录。
//
// 为什么拉取(take)而不是订阅:内核已有 `TakeEvents()` 语义(取走即清空)。
// 录制方只在一帧结束时拉一次,天然不会漏也不会重;若做成订阅回调,就要处理
// 并发写入与缓冲上限,反而更脆。
type Recorder struct {
	mu   sync.Mutex
	seq  uint64
	sink RecordSink
	head HeaderPayload
}

// RecordSink 是记录出口(文件 / 内存 / fanout)。
type RecordSink interface {
	Write(rec Record)
}

// HeaderPayload 是录制头部(第一帧写出一次)。
type HeaderPayload struct {
	Kernel   string
	Version  string
	GameID   string
	Producer string
	Clock    string
}

func NewRecorder(sink RecordSink, head HeaderPayload) *Recorder {
	return &Recorder{sink: sink, head: head}
}

// WriteHeader can be called on open even when no frames end up running.
func (r *Recorder) WriteHeader() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeHeaderLocked()
}

func (r *Recorder) writeHeaderLocked() {
	if r.seq != 0 {
		return
	}
	r.writeLocked(Record{
		Sub:  SubMeta,
		Kind: KindHeader,
		Payload: Payload{
			Kernel: r.head.Kernel, Version: r.head.Version,
			GameID: r.head.GameID, Producer: r.head.Producer, Clock: r.head.Clock,
		},
	})
}

func (r *Recorder) writeLocked(rec Record) {
	rec.Seq = r.seq
	r.seq++
	r.sink.Write(rec)
}

func (r *Recorder) emit(rec Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeHeaderLocked()
	r.writeLocked(rec)
}

func (r *Recorder) RecordDiag(frame uint64, d diag.Diag) {
	r.emit(Record{
		Frame: frame,
		Sub:   SubVm,
		Kind:  KindVmDiag,
		Payload: Payload{
			Code: d.Code, Severity: d.Severity.String(),
			Boundary: d.Boundary.String(), Loc: diag.LocDisplay(d.LocOf()), Detail: d.Detail,
		},
	})
}

// RecordEvents 把一帧的事件按 VM 产生顺序写入，不重复合成边界记录。
func (r *Recorder) RecordEvents(events []rt.VmEvent, nowMS uint32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.writeHeaderLocked()
	for i := range events {
		if rec, ok := vmRecord(&events[i], nowMS); ok {
			r.writeLocked(rec)
		}
	}
}

func vmRecord(ev *rt.VmEvent, nowMS uint32) (Record, bool) {
	rec := Record{Frame: ev.Frame, Sub: SubVm}
	p := &rec.Payload
	switch ev.Kind {
	case rt.EventFrameStart:
		rec.Kind = KindVmFrameStart
		p.TimeMS = &nowMS
	case rt.EventFrameEnd:
		rec.Kind = KindVmFrameEnd
	case rt.EventCommand:
		rec.Kind = KindVmCommand
		p.ScriptID, p.PC, p.Name = ev.ScriptID, ev.PC, ev.Name
		p.Args = recordArgs(ev.Args)
	case rt.EventJump:
		rec.Kind = KindVmJump
		p.ScriptID, p.PC, p.ToScript, p.ToPC = ev.ScriptID, ev.PC, ev.ToScript, ev.ToPC
		p.Jump = rt.JumpKindName(ev.Jump)
	case rt.EventTaskSpawn:
		rec.Kind = KindVmTaskSpawn
		p.TaskID, p.ScriptID, p.PC = ev.TaskID, ev.ScriptID, ev.PC
		p.Enabled, p.Main = ev.Enabled, ev.Main
	case rt.EventTaskFinish:
		rec.Kind = KindVmTaskFinish
		p.TaskID = ev.TaskID
	case rt.EventWait:
		rec.Kind = KindVmWait
		p.TaskID, p.Frames, p.TimeMS = ev.TaskID, ev.Frames, ev.TimeMS
	case rt.EventText:
		rec.Kind = KindVmText
		p.LayerID, p.Text = ScriptBytes(ev.LayerID), ScriptBytes(ev.Bytes)
	case rt.EventReturnCode:
		rec.Kind = KindVmReturnCode
		p.Line = ev.Line
	case rt.EventFps:
		rec.Kind = KindVmFps
		p.FPS, p.Skip = ev.FPS, ev.Skip
	case rt.EventSystemCall:
		// 引擎已执行完的系统动作事实（参考 yu-trace 的 system_call）：载荷只有
		// name + args，不带域/位置。
		rec.Kind = KindVmSystemCall
		p.Name = ev.Name
		p.Args = recordArgs(ev.Args)
	case rt.EventEnd:
		rec.Kind = KindVmEnd
		p.Restart = ev.Restart
	case rt.EventDomainCall:
		rec.Kind = KindVmDomainCall
		p.Domain, p.Name = rt.DomainName(ev.Domain), ev.Name
		p.Args = recordArgs(ev.Args)
	case rt.EventDiag:
		rec.Kind = KindVmDiag
		p.Code, p.Severity = ev.Diag.Code, ev.Diag.Severity.String()
		p.Boundary, p.Loc = ev.Diag.Boundary.String(), diag.LocDisplay(ev.Diag.LocOf())
		p.Detail = ev.Diag.Detail
	default:
		return Record{}, false
	}
	return rec, true
}

func recordArgs(args []rt.ArgValue) []Argument {
	if len(args) == 0 {
		return nil
	}
	out := make([]Argument, len(args))
	for i, arg := range args {
		out[i] = Argument{Slot: arg.Slot, Type: arg.Value.TypeName(), Value: ScriptBytes(arg.Value.EventRepr())}
	}
	return out
}
