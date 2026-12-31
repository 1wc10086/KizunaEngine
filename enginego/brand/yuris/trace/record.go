// Package trace 是旁挂的对拍基建(记录 / 回放 / diff / 故障转储)。
//
// **旁挂**:内核可以依赖它,它不得反向成为内核的必经路径 —— 没有它游戏照跑,
// 只是失去与官方引擎逐帧对拍的能力。这是参考实现的架构约定,本移植沿用。
//
// 确定性要求：序列化不读取墙钟，不依赖 goroutine 或 map 迭代顺序。
// seq 只来自录制顺序，frame 只来自逻辑帧，内容身份用 SHA-256。
// 含游戏文本的录制由宿主显式开启，不属于正常游玩的日志。
package trace

import (
	"encoding/json"
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
)

// SchemaVersion 是 Go 录制流版本，不等同于参考 yu-trace 的回放协议版本。
const SchemaVersion = 1

// Sub 是记录的子域(与 Kind 的对应关系由 Kind.Sub 固定,解析时强制校验)。
type Sub int

const (
	SubMeta Sub = iota
	SubVfs
	SubVm
	// SubFrame 是帧描述(与 gfx 字段解耦:调用方传规范化 display JSON 或摘要)。
	SubFrame
	// SubPlatform 是平台命令占位(未实装,显式拒绝)。
	SubPlatform
)

func (s Sub) String() string {
	switch s {
	case SubVfs:
		return "vfs"
	case SubVm:
		return "vm"
	case SubFrame:
		return "frame"
	case SubPlatform:
		return "platform"
	default:
		return "meta"
	}
}

func parseSub(text string) (Sub, bool) {
	switch text {
	case "meta":
		return SubMeta, true
	case "vfs":
		return SubVfs, true
	case "vm":
		return SubVm, true
	case "frame":
		return SubFrame, true
	case "platform":
		return SubPlatform, true
	}
	return 0, false
}

// Kind 是记录种类。
type Kind int

const (
	KindHeader Kind = iota
	KindVfsOpen
	KindVfsExists
	KindVfsList
	KindVmFrameStart
	KindVmFrameEnd
	KindVmCommand
	KindVmJump
	KindVmTaskSpawn
	KindVmTaskFinish
	KindVmWait
	KindVmText
	KindVmReturnCode
	KindVmFps
	KindVmSystemCall
	KindVmDomainCall
	KindVmEnd
	KindVmDiag
	KindFrameDescription
	KindPlatformCall
)

func (k Kind) String() string {
	switch k {
	case KindHeader:
		return "header"
	case KindVfsOpen:
		return "open"
	case KindVfsExists:
		return "exists"
	case KindVfsList:
		return "list"
	case KindVmFrameStart:
		return "frame_start"
	case KindVmFrameEnd:
		return "frame_end"
	case KindVmCommand:
		return "command"
	case KindVmJump:
		return "jump"
	case KindVmTaskSpawn:
		return "task_spawn"
	case KindVmTaskFinish:
		return "task_finish"
	case KindVmWait:
		return "wait"
	case KindVmText:
		return "text"
	case KindVmReturnCode:
		return "return_code"
	case KindVmFps:
		return "fps"
	case KindVmSystemCall:
		return "system_call"
	case KindVmDomainCall:
		return "domain_call"
	case KindVmEnd:
		return "end"
	case KindVmDiag:
		return "diag"
	case KindFrameDescription:
		return "frame_description"
	default:
		return "platform_call"
	}
}

func parseKind(text string) (Kind, bool) {
	for k := KindHeader; k <= KindPlatformCall; k++ {
		if k.String() == text {
			return k, true
		}
	}
	return 0, false
}

// SubOf 返回该 Kind 的固定子域。
//
// 为什么必须固定:解析时必须校验 Kind 与其 Sub 一致 —— 否则一条
// `sub:"vfs"` 的记录带着 `kind:"command"`,消费方按 vfs 口径解读会得到
// 完全错误的事实(而错误比对的结果比没有更糟)。
func (k Kind) SubOf() Sub {
	switch {
	case k == KindHeader:
		return SubMeta
	case k == KindVfsOpen || k == KindVfsExists || k == KindVfsList:
		return SubVfs
	case k == KindFrameDescription:
		return SubFrame
	case k == KindPlatformCall:
		return SubPlatform
	default:
		return SubVm
	}
}

// ValidateSubKind 校验一条记录的 sub/kind 配对是否合法。
func ValidateSubKind(sub Sub, kind Kind) diag.Diag {
	if sub != kind.SubOf() {
		return diag.WithDetail(diag.Fatal(diag.CodeTraceSchema, diag.BoundaryFormat),
			"记录 sub=%s 与 kind=%s 不匹配", sub, kind)
	}
	return diag.Diag{}
}

// Record 是一条录制记录。字段按协议固定,序列化顺序即结构顺序。
type Record struct {
	Seq     uint64
	Frame   uint64
	Sub     Sub
	Kind    Kind
	Payload Payload
}

type jsonRecord struct {
	Schema  uint32  `json:"schema"`
	Seq     uint64  `json:"seq"`
	Frame   *uint64 `json:"frame"`
	Sub     string  `json:"sub"`
	Kind    string  `json:"kind"`
	Payload Payload `json:"payload"`
}

func (r Record) hasFrame() bool { return r.Sub == SubVm || r.Sub == SubFrame || r.Frame != 0 }
func (r Record) MarshalJSON() ([]byte, error) {
	if other, ok := parseSub(r.Sub.String()); !ok || other != r.Sub || r.Kind < KindHeader || r.Kind >= KindPlatformCall || r.Sub != r.Kind.SubOf() {
		return nil, fmt.Errorf("trace: invalid record kind %d in subsystem %d", r.Kind, r.Sub)
	}
	// 帧描述的封套 frame 与载荷 frame 必须相等(上游同一条强制规则)。
	// 两者不一致时消费方按哪个字段读都能得到不同事实,比没有更糟。
	if r.Kind == KindFrameDescription {
		if !r.hasFrame() || r.Payload.Frame != r.Frame {
			return nil, fmt.Errorf("trace: frame_description envelope frame %v != payload frame %d", r.hasFrame(), r.Payload.Frame)
		}
	}
	var frame *uint64
	if r.hasFrame() {
		frame = &r.Frame
	}
	return json.Marshal(jsonRecord{SchemaVersion, r.Seq, frame, r.Sub.String(), r.Kind.String(), r.Payload})
}

func (r *Record) UnmarshalJSON(data []byte) error {
	var in jsonRecord
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if in.Schema != SchemaVersion {
		return fmt.Errorf("trace: unsupported schema %d", in.Schema)
	}
	sub, knownSub := parseSub(in.Sub)
	kind, knownKind := parseKind(in.Kind)
	if !knownSub || !knownKind || kind == KindPlatformCall || sub != kind.SubOf() {
		return fmt.Errorf("trace: invalid record kind %q in subsystem %q", in.Kind, in.Sub)
	}
	if (sub == SubVm || sub == SubFrame) && in.Frame == nil || sub == SubMeta && in.Frame != nil {
		return fmt.Errorf("trace: invalid frame for subsystem %q", in.Sub)
	}
	if kind == KindFrameDescription && in.Frame != nil && in.Payload.Frame != *in.Frame {
		return fmt.Errorf("trace: frame_description envelope frame %d != payload frame %d", *in.Frame, in.Payload.Frame)
	}
	*r = Record{Seq: in.Seq, Sub: sub, Kind: kind, Payload: in.Payload}
	if in.Frame != nil {
		r.Frame = *in.Frame
	}
	return nil
}

// ScriptBytes is an original script/VFS byte string, not UTF-8 text. A
// one-to-one U+00xx mapping prevents JSON from replacing invalid UTF-8 bytes.
type ScriptBytes string

func (s ScriptBytes) MarshalJSON() ([]byte, error) {
	const hex = "0123456789abcdef"
	out := make([]byte, 0, len(s)+2)
	out = append(out, '"')
	for i := 0; i < len(s); i++ {
		b := s[i]
		switch {
		case b == '"' || b == '\\':
			out = append(out, '\\', b)
		case b < 0x20 || b >= 0x7f:
			out = append(out, '\\', 'u', '0', '0', hex[b>>4], hex[b&15])
		default:
			out = append(out, b)
		}
	}
	return append(out, '"'), nil
}

func (s *ScriptBytes) UnmarshalJSON(data []byte) error {
	var text string
	if len(data) == 0 || data[0] != '"' {
		return fmt.Errorf("trace: expected a script byte string")
	}
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	raw := make([]byte, 0, len(text))
	for _, ch := range text {
		if ch > 0xff {
			return fmt.Errorf("trace: non-byte code point U+%04X", ch)
		}
		raw = append(raw, byte(ch))
	}
	*s = ScriptBytes(raw)
	return nil
}

// Argument records the evaluated argument, not its mutable variable reference.
// Numeric values use round-trip strings so NaN and large integers also survive.
type Argument struct {
	Slot  int         `json:"slot"`
	Type  string      `json:"type"`
	Value ScriptBytes `json:"value"`
}

// Payload 是有类型的载荷。用单一结构 + Kind 分派而不是 interface{},
// 是为了让序列化顺序确定(接口的动态类型会让键序依赖实现)。
type Payload struct {
	// Header
	Kernel   string `json:"kernel,omitempty"`
	Version  string `json:"version,omitempty"`
	GameID   string `json:"game_id,omitempty"`
	Producer string `json:"producer,omitempty"`
	Clock    string `json:"clock,omitempty"`

	// Vfs
	Path    string   `json:"path,omitempty"`
	Size    int64    `json:"size,omitempty"`
	Hash    string   `json:"hash,omitempty"`
	Entries []string `json:"entries,omitempty"`
	Opened  bool     `json:"opened,omitempty"`

	// Vm 通用
	ScriptID uint32      `json:"script_id,omitempty"`
	PC       uint32      `json:"pc,omitempty"`
	Name     string      `json:"name,omitempty"`
	Args     []Argument  `json:"args,omitempty"`
	ToPC     uint32      `json:"to_pc,omitempty"`
	ToScript uint32      `json:"to_script,omitempty"`
	Jump     string      `json:"jump,omitempty"`
	TaskID   string      `json:"task_id,omitempty"`
	Enabled  bool        `json:"enabled,omitempty"`
	Main     bool        `json:"main,omitempty"`
	Frames   *uint32     `json:"frames,omitempty"`
	TimeMS   *uint32     `json:"time_ms,omitempty"`
	FPS      uint32      `json:"fps,omitempty"`
	Skip     bool        `json:"skip,omitempty"`
	Domain   string      `json:"domain,omitempty"`
	Text     ScriptBytes `json:"text,omitempty"`
	Line     uint32      `json:"line,omitempty"`
	LayerID  ScriptBytes `json:"layer_id,omitempty"`
	Restart  bool        `json:"restart,omitempty"`

	// Diag
	Code     string `json:"code,omitempty"`
	Severity string `json:"severity,omitempty"`
	Boundary string `json:"boundary,omitempty"`
	Loc      string `json:"loc,omitempty"`
	Detail   string `json:"detail,omitempty"`

	// Frame 描述:调用方给的规范化 display JSON(字符串)或摘要哈希。
	DisplayJSON string `json:"display_json,omitempty"`
	DisplayHash string `json:"display_hash,omitempty"`
	// Frame 描述:等级与渲染统计(语义形态取自上游 frame_description)。
	// 屏幕级在引擎外部不可观测的计数写 0,不谎称是实测 0。
	Frame         uint64 `json:"frame,omitempty"`
	Level         string `json:"level,omitempty"`
	PassCount     uint32 `json:"pass_count,omitempty"`
	OpCount       uint64 `json:"op_count,omitempty"`
	ExecutableOps uint64 `json:"executable_ops,omitempty"`
	SkippedOps    uint64 `json:"skipped_ops,omitempty"`
}

// ClockMode 是时钟模式(录制头部声明,回放时校验)。
type ClockMode int

const (
	ClockLogical ClockMode = iota
	ClockLive
)

func (m ClockMode) String() string {
	if m == ClockLive {
		return "live"
	}
	return "logical"
}
