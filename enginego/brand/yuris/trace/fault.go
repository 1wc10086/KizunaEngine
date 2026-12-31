package trace

import (
	"sync"

	"kizuna/enginego/brand/yuris/diag"
)

// RingBuffer 保留最近 N tick 的现场(命令摘要 / Diag / 输入 / 帧描述),
// 供故障时一次性落盘。
//
// 为什么用环形缓冲而不是全量:全量记录在长跑里会吃掉所有内存,而排障真正
// 需要的是"故障前那几帧发生了什么"。环形缓冲把内存上界钉死在配置值上,
// 同时保证一定有最近的现场。
type RingBuffer struct {
	mu     sync.Mutex
	cap    int
	ticks  []TickSummary
	pos    int
	filled bool
}

// RingConfig 是环形缓冲配置。Cap<=0 表示不留(静音模式)。
type RingConfig struct {
	Cap int
}

// DefaultRingConfig 是缺省容量:1024 tick 足够覆盖一次读盘/一次跳转的现场。
func DefaultRingConfig() RingConfig { return RingConfig{Cap: 1024} }

func NewRingBuffer(cfg RingConfig) *RingBuffer {
	capN := cfg.Cap
	if capN < 0 {
		capN = 0
	}
	return &RingBuffer{cap: capN}
}

// PushTick 追加一个 tick 摘要。容量为 0 时是安全的空操作。
func (r *RingBuffer) PushTick(t TickSummary) {
	if r.cap <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.ticks) < r.cap {
		r.ticks = append(r.ticks, t)
	} else {
		r.ticks[r.pos] = t
		r.pos = (r.pos + 1) % r.cap
		r.filled = true
	}
}

// Snapshot 返回按时间顺序排列的 tick(最旧在前),不改变缓冲内容。
func (r *RingBuffer) Snapshot() []TickSummary {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.filled {
		out := make([]TickSummary, len(r.ticks))
		copy(out, r.ticks)
		return out
	}
	out := make([]TickSummary, 0, len(r.ticks))
	out = append(out, r.ticks[r.pos:]...)
	out = append(out, r.ticks[:r.pos]...)
	return out
}

// Clear 清空环形缓冲(面板"清除"按钮用)。
func (r *RingBuffer) Clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ticks = nil
	r.pos = 0
	r.filled = false
}

// TickSummary 是一个 tick 的现场摘要。
type TickSummary struct {
	Frame    uint64      `json:"frame"`
	NowMS    uint32      `json:"now_ms,omitempty"`
	Commands []string    `json:"commands,omitempty"`
	Diags    []DiagEntry `json:"diags,omitempty"`
	Input    *InputEntry `json:"input,omitempty"`
}

// DiagEntry 是一条诊断的排障投影(因果链不复制:故障现场看首因即可)。
type DiagEntry struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Loc      string `json:"loc,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// InputEntry 是一帧的输入摘要。
type InputEntry struct {
	Pressed []string `json:"pressed,omitempty"`
	CursorX int64    `json:"cursor_x"`
	CursorY int64    `json:"cursor_y"`
}

// FaultKind 是故障分类(决定宿主给用户显示什么)。
type FaultKind int

const (
	FaultScriptError FaultKind = iota
	FaultMissingAsset
	FaultFormat
	FaultPlatform
	FaultOther
)

func (k FaultKind) String() string {
	switch k {
	case FaultScriptError:
		return "script_error"
	case FaultMissingAsset:
		return "missing_asset"
	case FaultFormat:
		return "format"
	case FaultPlatform:
		return "platform"
	default:
		return "other"
	}
}

// FaultInfo 描述一次故障。
type FaultInfo struct {
	Kind   FaultKind
	Detail string
	LastPC uint32
	Script uint32
}

// ClassifyDiag 把一条诊断归类成故障种类。
// 分类的意义:同类故障的排查路径不同(缺资产查封包、格式错查版本带),
// 让用户直接看到类别比看原始码更快。
func ClassifyDiag(d diag.Diag) FaultKind {
	switch {
	case d.Code == "vfs.missing" || d.Code == "gfx.asset":
		return FaultMissingAsset
	case len(d.Code) >= 4 && d.Code[:4] == "fmt.":
		return FaultFormat
	case d.Boundary == diag.BoundaryPlatform:
		return FaultPlatform
	case d.Boundary == diag.BoundaryScript:
		return FaultScriptError
	default:
		return FaultOther
	}
}

// FaultDump 是故障时的完整落盘(环形缓冲 + 头部 + 伴生时间线)。
type FaultDump struct {
	Manifest FaultManifest `json:"manifest"`
	Ticks    []TickSummary `json:"ticks"`
}

// FaultManifest 是故障转储头部(含复现所需的全部标识)。
type FaultManifest struct {
	Schema   int    `json:"schema"`
	GameID   string `json:"game_id,omitempty"`
	Version  string `json:"version,omitempty"`
	Kernel   string `json:"kernel,omitempty"`
	Producer string `json:"producer,omitempty"`
	Clock    string `json:"clock,omitempty"`
	Kind     string `json:"kind"`
	Detail   string `json:"detail,omitempty"`
	Script   uint32 `json:"script,omitempty"`
	PC       uint32 `json:"pc,omitempty"`
}

// BuildFaultDump 从环形缓冲组装故障转储。
func BuildFaultDump(cfg RingConfig, head HeaderPayload, info FaultInfo) *FaultDump {
	ring := NewRingBuffer(cfg)
	return &FaultDump{
		Manifest: FaultManifest{
			Schema: SchemaVersion, GameID: head.GameID, Version: head.Version,
			Kernel: head.Kernel, Producer: head.Producer, Clock: head.Clock,
			Kind: info.Kind.String(), Detail: info.Detail,
			Script: info.Script, PC: info.LastPC,
		},
		Ticks: ring.Snapshot(),
	}
}
