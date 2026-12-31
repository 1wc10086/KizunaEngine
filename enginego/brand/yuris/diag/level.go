package diag

import "strings"

// LogLevel 是用户可见的日志级别（`--log-level` / `YU_LOG` / 宿主配置）。
//
// 为什么只能有一份解析入口：同一组取值在 CLI 旗标、内核诊断门槛、依赖门面桥
// 三处消费。各写一份的直接后果是取值集合不一致 —— 参考实现曾出现过
// Android 宿主拒绝 `debug`/`trace` 而 CLI 接受、以及 `verbose` 在门面侧没有
// 对应项导致"越调越少"的倒挂。因此解析归一在这里,另两处只做映射。
type LogLevel int

const (
	// LogLevelQuiet 只留需要动作的条目（quiet/error/warn 都映射到 Quiet 门槛）。
	LogLevelQuiet LogLevel = iota
	LogLevelError
	LogLevelWarn
	LogLevelInfo
	LogLevelDebug
	LogLevelTrace
	// LogLevelVerbose 是内核独有的最低档：额外显示 SeverityVerbose。
	LogLevelVerbose
)

// AllLogLevels 按由紧到松排列,错误文案与 help 共用。
var AllLogLevels = []LogLevel{
	LogLevelQuiet, LogLevelError, LogLevelWarn, LogLevelInfo,
	LogLevelDebug, LogLevelTrace, LogLevelVerbose,
}

// ParseLogLevel 解析用户取值（大小写不敏感、允许首尾空白）。空串按缺省处理。
func ParseLogLevel(value string) (LogLevel, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return LogLevelInfo, true
	case "quiet":
		return LogLevelQuiet, true
	case "error":
		return LogLevelError, true
	case "warn":
		return LogLevelWarn, true
	case "info":
		return LogLevelInfo, true
	case "debug":
		return LogLevelDebug, true
	case "trace":
		return LogLevelTrace, true
	case "verbose":
		return LogLevelVerbose, true
	}
	return 0, false
}

// LogLevelNames 返回全部合法取值（错误文案用,保证只列一次）。
func LogLevelNames() string {
	out := make([]string, 0, len(AllLogLevels))
	for _, l := range AllLogLevels {
		out = append(out, l.String())
	}
	return strings.Join(out, "|")
}

// ParseLogLevelOrDefault 给环境变量这类"读不到就用缺省"的入口用;
// 非法值同样落到缺省（不因拼写错误静默变严）。
func ParseLogLevelOrDefault(value string) LogLevel {
	lv, ok := ParseLogLevel(value)
	if !ok {
		return LogLevelInfo
	}
	return lv
}

func (l LogLevel) String() string {
	switch l {
	case LogLevelQuiet:
		return "quiet"
	case LogLevelError:
		return "error"
	case LogLevelWarn:
		return "warn"
	case LogLevelInfo:
		return "info"
	case LogLevelDebug:
		return "debug"
	case LogLevelTrace:
		return "trace"
	default:
		return "verbose"
	}
}

// MinLevel 是内核 Diag 的可见性门槛。quiet/error/warn 压 Info 与 Verbose;
// info/debug/trace 显示到 Info 但仍压 Verbose;只有 verbose 才显示 Verbose。
func (l LogLevel) MinLevel() MinLevel {
	switch l {
	case LogLevelQuiet, LogLevelError, LogLevelWarn:
		return MinLevelQuiet
	case LogLevelVerbose:
		return MinLevelVerbose
	default:
		return MinLevelNormal
	}
}

// FacadeLevel 是依赖日志门面的档位。与 MinLevel **有意不同步**：门面是
// log 生态五级,内核 Diag 只有三档,粒度不同不能强行一一对应。
func (l LogLevel) FacadeLevel() FacadeLevel {
	switch l {
	case LogLevelQuiet, LogLevelWarn:
		return FacadeLevelWarn
	case LogLevelError:
		return FacadeLevelError
	case LogLevelInfo:
		return FacadeLevelInfo
	case LogLevelDebug:
		return FacadeLevelDebug
	case LogLevelTrace, LogLevelVerbose:
		// verbose 必须取最低档:否则"开 verbose"反而比缺省 info 更紧。
		return FacadeLevelTrace
	default:
		return FacadeLevelInfo
	}
}

// FacadeLevel 是依赖经 log 门面发行的级别（log 生态五级）。
type FacadeLevel int

const (
	FacadeLevelError FacadeLevel = iota
	FacadeLevelWarn
	FacadeLevelInfo
	FacadeLevelDebug
	FacadeLevelTrace
)

func (l FacadeLevel) String() string {
	switch l {
	case FacadeLevelError:
		return "ERROR"
	case FacadeLevelWarn:
		return "WARN"
	case FacadeLevelInfo:
		return "INFO"
	case FacadeLevelDebug:
		return "DEBUG"
	default:
		return "TRACE"
	}
}
