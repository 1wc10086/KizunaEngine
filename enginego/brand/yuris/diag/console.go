package diag

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// 控制台格式化契约（参考实现 yu-log/src/console.rs）。
//
// 这里的"控制台"不是 UI,而是**宿主侧 stderr/日志面板的文本契约**:频道由码前缀
// 推导、级别词固定宽度、时间戳恒定暗灰、多行 body 逐行包色并复位。这些规则是
// golden 与人读排查共同依赖的,不能各处临时拼接。

// Channels 是码前缀 → 频道。新增诊断域必须进本表,否则会落回兜底频道。
var Channels = []struct{ Prefix, Channel string }{
	{"vfs.", "vfs"},
	{"fmt.", "fmt"},
	{"table.", "table"},
	{"rt.", "vm"},
	{"gfx.", "gfx"},
	{"snd.", "sound"},
	{"sv.", "save"},
	{"inp.", "inp"},
	{"platform.", "platform"},
	{"log.", "log"},
	{"host.", "host"},
}

// ChannelFallback 未登记前缀的兜底频道(码不撒谎,只是频道未知)。
const ChannelFallback = "core"

// ChannelForCode 由诊断码前缀推导频道。顺序匹配:先命中者胜,
// 所以更具体的前缀必须排在兜底之前。
func ChannelForCode(code string) string {
	for _, entry := range Channels {
		if strings.HasPrefix(code, entry.Prefix) {
			return entry.Channel
		}
	}
	return ChannelFallback
}

// SeverityWord 内核诊断的级别词(宽度 5,对齐用)。
func SeverityWord(s Severity) string {
	switch s {
	case SeverityFatal:
		return "FATAL"
	case SeverityRecoverable:
		return "WARN"
	case SeverityUnimplemented:
		return "UNIMP"
	case SeverityInfo:
		return "INFO"
	default:
		return "VERB"
	}
}

// SeverityColor ANSI 色码。Verbose 用最暗的灰:它是可选噪声,不该抢注意力。
func SeverityColor(s Severity) string {
	switch s {
	case SeverityFatal:
		return "1;37;41"
	case SeverityRecoverable, SeverityUnimplemented:
		return "33"
	case SeverityInfo:
		return "32"
	default:
		return "90"
	}
}

// HostLevel 是宿主生命周期行的级别(非内核诊断,不进 Severity)。
type HostLevel int

const (
	HostLevelInfo HostLevel = iota
	HostLevelWarn
	HostLevelError
	// HostLevelVerbose 与 SeverityVerbose 同义:默认任何档位都不显示。
	HostLevelVerbose
)

func (l HostLevel) Word() string {
	switch l {
	case HostLevelError:
		return "ERROR"
	case HostLevelWarn:
		return "WARN"
	case HostLevelVerbose:
		return "VERB"
	default:
		return "INFO"
	}
}

func (l HostLevel) Color() string {
	switch l {
	case HostLevelError:
		return "1;31"
	case HostLevelWarn:
		return "33"
	case HostLevelVerbose:
		return "90"
	default:
		return "32"
	}
}

// JSONName 是 `sub:"log"` 行的小写级别词(JSONL 字段沿用门面小写口径)。
func (l HostLevel) JSONName() string {
	switch l {
	case HostLevelError:
		return "error"
	case HostLevelWarn:
		return "warn"
	case HostLevelVerbose:
		return "verbose"
	default:
		return "info"
	}
}

// Passes 报告宿主行是否过门槛。宿主行没有诊断码,但门槛语义必须与内核诊断一致,
// 否则 verbose 档行为分裂(周期采样只在某些行出现)。
func (l HostLevel) Passes(min MinLevel) bool {
	if l == HostLevelVerbose {
		return min == MinLevelVerbose
	}
	return true
}

// TimeColor 时间域恒定暗灰(与级别色分离,降低视觉权重)。
const TimeColor = "90"

// ChannelColor 按域独立色调,与级别色无关:扫一眼即可分辨域。
func ChannelColor(channel string) string {
	switch channel {
	case "vm":
		return "36"
	case "gfx":
		return "35"
	case "sound":
		return "34"
	case "save":
		return "96"
	case "vfs":
		return "94"
	case "fmt":
		return "95"
	case "table":
		return "93"
	case "inp":
		return "92"
	case "platform":
		return "37"
	case "log":
		return "90"
	case "host":
		return "93"
	default:
		return "97"
	}
}

// MinLevel 是控制台最低可见级(--log-level 的内核诊断门槛)。
type MinLevel int

const (
	// MinLevelQuiet 压掉 Info 与 Verbose;挂号/可恢复/致命仍显示。
	MinLevelQuiet MinLevel = iota
	// MinLevelNormal 显示到 Info,仍压掉 Verbose。
	MinLevelNormal
	// MinLevelVerbose 显式开启的最低档。
	MinLevelVerbose
)

// Passes 报告该严重级在此门槛下是否可见。
func (m MinLevel) Passes(s Severity) bool {
	switch m {
	case MinLevelQuiet:
		return s != SeverityInfo && s != SeverityVerbose
	case MinLevelNormal:
		return s != SeverityVerbose
	default:
		return true
	}
}

// MinLevelFromLevelValue 把 `YU_LOG`/`--log-level` 取值转成门槛。
// 解析只有 LogLevel 一份入口,未知值落到 info 档。
func MinLevelFromLevelValue(value string) MinLevel {
	return ParseLogLevelOrDefault(value).MinLevel()
}

// MaxAt 是单条 FrameDiag 的位置上限;超出折叠成 `+N`,不静默丢弃。
const MaxAt = 8

// LocDisplay 是 Loc 的一行短显示(LocNone 返回空,行内省略 `@ …` 段)。
func LocDisplay(l Loc) string {
	switch l.Kind {
	case LocScript:
		return fmt.Sprintf("%s pc%d", l.ScriptFile, l.ScriptPC)
	case LocData:
		return fmt.Sprintf("%s+0x%x", l.DataPath, l.DataOffset)
	case LocTable:
		return "table " + l.TableName
	default:
		return ""
	}
}

// AtListDisplay 显示位置列表:前 MaxAt 个,超出折成 `+N`。
func AtListDisplay(at []string, more int) string {
	shown := at
	if len(shown) > MaxAt {
		shown = shown[:MaxAt]
	}
	parts := append([]string(nil), shown...)
	hidden := len(at) - len(shown) + more
	if hidden > 0 {
		parts = append(parts, fmt.Sprintf("+%d", hidden))
	}
	return strings.Join(parts, ",")
}

// DiagBody 是一条内核诊断的行体(级别词之后的部分)。
func DiagBody(d Diag, count int) string {
	var b strings.Builder
	b.WriteString(d.Code)
	if loc := LocDisplay(d.LocOf()); loc != "" {
		b.WriteString(" @ ")
		b.WriteString(loc)
	}
	if count > 1 {
		fmt.Fprintf(&b, " x%d", count)
	}
	if d.Detail != "" {
		b.WriteString(": ")
		b.WriteString(d.Detail)
	}
	return b.String()
}

// FormatLine 输出一行统一格式。body 已含级别之后的一切。
// 时间戳恒定暗灰;级别词加粗;频道按域着色;多行 body 逐行包色、空行不包、每行复位。
func FormatLine(secs float64, word, colorCode, channel, body string, color bool) string {
	var out strings.Builder
	out.Grow(len(body) + 72)
	if color {
		fmt.Fprintf(&out, "\x1b[%sm[%9.3fs]\x1b[0m ", TimeColor, secs)
		fmt.Fprintf(&out, "\x1b[1;%sm%-5s\x1b[0m ", colorCode, word)
		fmt.Fprintf(&out, "\x1b[%sm[%s]\x1b[0m ", ChannelColor(channel), channel)
	} else {
		fmt.Fprintf(&out, "[%9.3fs] %-5s [%s] ", secs, word, channel)
	}
	if !color {
		out.WriteString(body)
		return out.String()
	}
	first := true
	for _, line := range strings.Split(body, "\n") {
		if !first {
			out.WriteByte('\n')
		}
		first = false
		if line == "" {
			continue
		}
		fmt.Fprintf(&out, "\x1b[%sm%s\x1b[0m", colorCode, line)
	}
	return out.String()
}

// StripANSI 剥离 `ESC[ … m` 颜色序列(面板 recent 缓冲用;本包是唯一 ANSI 产生点)。
func StripANSI(text string) string {
	if !strings.ContainsRune(text, '\x1b') {
		return text
	}
	var out strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\x1b' && i+1 < len(runes) && runes[i+1] == '[' {
			i += 2
			for i < len(runes) {
				if (runes[i] >= 'a' && runes[i] <= 'z') || (runes[i] >= 'A' && runes[i] <= 'Z') {
					break
				}
				i++
			}
			continue
		}
		out.WriteRune(runes[i])
	}
	return out.String()
}

// --- 颜色开关 ---

var (
	colorOnce    sync.Once
	colorState   bool
	colorReason  string
	colorForced  bool
	colorOverrid bool
)

// SetColorOverride 记录 `--color on|off` 的显式覆盖(auto 不进这里)。
func SetColorOverride(on bool) {
	colorForced = true
	colorOverrid = on
}

// ResolveColor 解析颜色:显式覆盖 > CLICOLOR_FORCE=1 > NO_COLOR > stderr 是否终端。
func ResolveColor() bool { resolveColor(); return colorState }

// ColorAutoOffReason 返回 auto 关闭的原因(供 `--color on` 提示语)。
func ColorAutoOffReason() string { resolveColor(); return colorReason }

func resolveColor() {
	colorOnce.Do(func() {
		if colorForced {
			colorState, colorReason = colorOverrid, ""
			return
		}
		if os.Getenv("CLICOLOR_FORCE") == "1" {
			colorState, colorReason = true, ""
			return
		}
		if v := os.Getenv("NO_COLOR"); v != "" {
			colorState, colorReason = false, "NO_COLOR"
			return
		}
		// 不是终端时不上色:日志会被重定向到文件,ANSI 只会污染内容。
		colorState, colorReason = isTerminal(os.Stderr), "stderr 不是终端(--color on 可强制)"
	})
}

// --- 启动时刻戳 ---

var (
	startOnce sync.Once
	started   time.Time
)

// InitProcessStart 记录进程起点(main 入口调一次;测试不调则时间恒 0)。
func InitProcessStart() { startOnce.Do(func() { started = time.Now() }) }

// ElapsedSecs 返回距进程起点的秒数。
func ElapsedSecs() float64 {
	startOnce.Do(func() {})
	return time.Since(started).Seconds()
}
