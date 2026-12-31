package trace

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"sort"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/rt"
)

// 输入时间线摘要与时钟摘要(对应参考 yu-trace/src/event.rs 的
// `input_summary_range` 与 record.rs 的 `ClockSummary`)。
//
//
// 为什么是摘要而不是把整条时间线写进 header:时间线的帧数可以任意稀疏、
// 单帧按下集合可任意多;把原始内容写进每份录制会让文件随操作量线性膨胀,
// 而对拍的判据只是"两次运行消费了同一份输入"。摘要足够**拒绝**不一致的
// 回放(不能反推出时间线),这正是上游的取舍。
//
// 规范字节序(全部小端,与上游一致):
//   frame:u64, x:i64, y:i64, count:u64, (len:u64, name bytes)*
//
// 与上游的唯一差别在 `pressed` 的来源:参考的 `effective` 会把上一帧的
// pulses 一并沿下来,Go 的 `AdvanceFrame` 只在该帧显式设定时才并入 pulses。
// 摘要按**运行核实际消费**的口径计算(显式帧并入 pulses,沿用帧不并入),
// 否则摘要会把从未被消费的按键算进去,回放校验就会拒绝一个正确的重跑。

// InputSummary 是输入时间线的内容身份。
type InputSummary struct {
	// Events 是时间线里**显式设定**的帧数(区分"空时间线"与"设定过的空帧")。
	Events uint64 `json:"events"`
	// SHA256 是覆盖 [first, first+frames) 的规范字节摘要。
	SHA256 string `json:"sha256"`
}

// InputSummaryRange 计算覆盖 [first, first+frames) 的输入摘要。
//
// frames == 0 时摘要为空字节的 SHA-256,`Events` 仍是时间线长度 —— 与上游
// 同口径:长度说明"时间线本身有没有内容",摘要说明"消费了哪些帧"。
//
// 字节流是**流式**喂给哈希的:一条长跑时间线的按下集合可能很大,先在内存
// 里拼出一整段规范字节再哈希会随帧数线性涨内存,而对拍只在收尾读一次摘要。
//
// 按下集合按**真实并集**计算:同一按钮既在 pressed 又在 pulses 时只算一次。
// 运行核消费的是名字集合(Go 的 map),重复项没有意义;而 `union with
// duplicates` 会让"同一状态用两种写法表达"得出不同摘要,回放校验因此
// 拒绝一次正确的重跑。
func InputSummaryRange(timeline *rt.InputTimeline, first, frames uint64) InputSummary {
	hash := sha256.New()
	var pressed []string
	// nil 时间线 = 没有设定任何输入;摘要因此是空字节流(不是崩溃点)。
	if timeline != nil {
		for frame := first; frame < first+frames; frame++ {
			state, exact := timeline.At(frame)
			if !exact {
				state, _ = timeline.Effective(frame)
			}
			var x, y int64
			pressed = pressed[:0]
			if state != nil {
				x, y = state.Cursor[0], state.Cursor[1]
				for name, down := range state.Pressed {
					if down {
						pressed = append(pressed, name)
					}
				}
				// 脉冲只在该帧生效;沿用帧不得继承(见文件头)。
				if exact {
					for name, pulse := range state.Pulses {
						if pulse {
							pressed = append(pressed, name)
						}
					}
				}
			}
			sort.Strings(pressed)
			// 并集:排序后相邻同名只保留一个。排序在去重之前,顺序才稳定。
			unique := pressed[:0]
			for i, name := range pressed {
				if i == 0 || name != pressed[i-1] {
					unique = append(unique, name)
				}
			}
			hash.Write(appendU64(nil, frame))
			hash.Write(appendI64(nil, x))
			hash.Write(appendI64(nil, y))
			hash.Write(appendU64(nil, uint64(len(unique))))
			for _, name := range unique {
				hash.Write(appendU64(nil, uint64(len(name))))
				hash.Write([]byte(name))
			}
		}
	}
	var events uint64
	if timeline != nil {
		events = uint64(timeline.Len())
	}
	return InputSummary{Events: events, SHA256: hex.EncodeToString(hash.Sum(nil))}
}

// VerifyInput 校验重跑提供的时间线与录制头部声明的一致。
//
// 不一致一律 `trace.replay` Fatal:摘要不可能反推出时间线,宿主必须提供
// 与录制时**完全相同**的那条。不做"少几帧也算"的容差 —— 少一帧就可能
// 改变整个分支走向。
func VerifyInput(head InputHeader, timeline *rt.InputTimeline, first, frames uint64) diag.Diag {
	actual := InputSummaryRange(timeline, first, frames)
	if actual.Events != head.InputEvents || actual.SHA256 != head.InputSHA256 {
		return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryDomain),
			"replay input mismatch: recorded %d events sha256 %s, supplied %d events sha256 %s over frames [%d, %d)",
			head.InputEvents, head.InputSHA256, actual.Events, actual.SHA256, first, first+frames)
	}
	return diag.Diag{}
}

// InputHeader 是头部里的输入/时钟声明(与 `HeaderPayload` 的对应字段同形)。
//
// 独立出来是为了让 `VerifyInput` 不必依赖整个头部:调用方只关心输入时
// 不该被迫构造 Kernel/GameID 之类的元数据。
type InputHeader struct {
	InputEvents uint64
	InputSHA256 string
	Clock       ClockSummary
}

// ClockSummary 是逐 tick 时钟序列摘要(对应上游 `ClockSummary`)。
//
// Mode 取值: none(没推进过) / tick(全部由运行核自推) / tick_at(全部显式)
// / mixed(混合)。本移植的 headless 路径只会产生 tick_at(它总是显式给时间),
// 但保留完整四态:游玩路径的录制将来要能表达"混合"。
type ClockSummary struct {
	Mode   string    `json:"mode"`
	NowMS  []*uint32 `json:"now_ms,omitempty"`
}

// ClockModes 是 `ClockSummary.Mode` 的合法取值。
const (
	ClockNone   = "none"
	ClockTick   = "tick"
	ClockTickAt = "tick_at"
	ClockMixed  = "mixed"
)

// ClockSummaryFromTicks 从逐 tick 的显式时间推导摘要(nil = 该 tick 用运行核自推)。
func ClockSummaryFromTicks(ticks []*uint32) ClockSummary {
	if len(ticks) == 0 {
		return ClockSummary{Mode: ClockNone}
	}
	explicit := 0
	for _, tick := range ticks {
		if tick != nil {
			explicit++
		}
	}
	switch {
	case explicit == 0:
		return ClockSummary{Mode: ClockTick}
	case explicit == len(ticks):
		return ClockSummary{Mode: ClockTickAt, NowMS: ticks}
	default:
		return ClockSummary{Mode: ClockMixed, NowMS: ticks}
	}
}

// ClockSummaryFromExplicit 把 headless 的纯显式序列包成摘要。
func ClockSummaryFromExplicit(times []uint32) ClockSummary {
	if len(times) == 0 {
		return ClockSummary{Mode: ClockNone}
	}
	ticks := make([]*uint32, len(times))
	for i := range times {
		t := times[i]
		ticks[i] = &t
	}
	return ClockSummary{Mode: ClockTickAt, NowMS: ticks}
}

// VerifyClock 校验重跑的时钟序列与录制声明一致。
//
// `times` 是**调用方将要使用的**显式序列。长度或任一项不同即拒绝:
// `FPS[SET]` 会改写逻辑步长,自造固定间隔的回放与录制不可比。
func VerifyClock(recorded ClockSummary, times []uint32) diag.Diag {
	actual := ClockSummaryFromExplicit(times)
	if recorded.Mode != actual.Mode || len(recorded.NowMS) != len(actual.NowMS) {
		return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryDomain),
			"replay clock mismatch: recorded mode %s with %d ticks, supplied mode %s with %d ticks",
			recorded.Mode, len(recorded.NowMS), actual.Mode, len(actual.NowMS))
	}
	for i := range actual.NowMS {
		left, right := recorded.NowMS[i], actual.NowMS[i]
		if left == nil || right == nil {
			if left != nil || right != nil {
				return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryDomain),
					"replay clock mismatch at tick %d: recorded %v, supplied %v", i, left, right)
			}
			continue
		}
		if *left != *right {
			return diag.WithDetail(diag.Fatal(diag.CodeTraceReplay, diag.BoundaryDomain),
				"replay clock mismatch at tick %d: recorded now_ms=%d, supplied now_ms=%d",
				i, *left, *right)
		}
	}
	return diag.Diag{}
}

func appendU64(dst []byte, v uint64) []byte {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], v)
	return append(dst, buf[:]...)
}

func appendI64(dst []byte, v int64) []byte {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(v))
	return append(dst, buf[:]...)
}
