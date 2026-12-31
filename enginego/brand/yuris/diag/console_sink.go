package diag

import (
	"io"
	"os"
	"sort"
	"sync"
)

// osStderr 把 stderr 包成 io.Writer,让 NewConsole 的签名不直接依赖 *os.File
// (测试注入与跨平台一致)。
type osStderr struct{}

func (osStderr) Write(p []byte) (int, error) { return os.Stderr.Write(p) }

// ConsoleOptions 是控制台汇配置(构造注入,无全局状态)。
type ConsoleOptions struct {
	// Color 是否上色。桌面走 resolveColor 的结果;测试可显式关掉。
	Color bool
	// Min 内核诊断的级别门槛(过滤在格式化之前)。
	Min MinLevel
	// Live true = 行到即印(桌面);false = 只聚合,末尾 PrintSummary(headless)。
	Live bool
	// RecentCap 最近行环形缓冲容量(0 = 不留;面板「日志」页签用,明文无色)。
	RecentCap int
	// File JSONL 单写者(内核 Diag 落 sub:"diag";宿主行落 sub:"log")。
	File *JsonlFileSink
}

// DefaultConsoleOptions 是缺省配置:彩色、Normal 门槛、即印、不留最近行。
func DefaultConsoleOptions() ConsoleOptions {
	return ConsoleOptions{Color: true, Min: MinLevelNormal, Live: true}
}

// aggEntry 是一条聚合去重后的诊断。同 key 只累加计数,不重复格式化 ——
// 一秒几千条相同诊断时这是性能与可读性的唯一出路。
type aggEntry struct {
	severity  Severity
	count     int
	firstSecs float64
	code      string
	loc       string
	detail    string
	cached    string
}

// Console 是统一控制台汇。内核诊断聚合去重,门面/宿主行直写。
//
// 为什么输出用块缓冲:旧实现逐行 flush,而 stderr 在某些宿主里每条 write 都
// 触发重绘 —— 诊断洪水会把帧线程拖住("开日志更卡")。现在 64KB 块缓冲,
// 只有 WARN+ 立即刷。
type Console struct {
	opts  ConsoleOptions
	out   io.Writer
	flush func()
	mu    sync.Mutex
	seen  map[string]*aggEntry
	// order 记录首次出现顺序,汇总排序是稳定的前提。
	order []string
	// recent 环形缓冲(明文无色)。
	recent []string
}

// NewConsole 建控制台汇,默认写 stderr。
func NewConsole(opts ConsoleOptions) *Console {
	c := &Console{
		opts:  opts,
		out:   osStderr{},
		seen:  make(map[string]*aggEntry),
		order: nil,
	}
	if opts.RecentCap > 0 {
		c.recent = make([]string, 0, minInt(opts.RecentCap, 1024))
	}
	return c
}

// NewConsoleWithWriter 建控制台汇并替换输出目标(测试/捕获用)。
func NewConsoleWithWriter(opts ConsoleOptions, out io.Writer, flushFn func()) *Console {
	c := NewConsole(opts)
	c.out = out
	c.flush = flushFn
	return c
}

// StderrLive 是桌面缺省:resolve 颜色 + 即印 + 环形缓冲。
func StderrLive(min MinLevel, recentCap int, file *JsonlFileSink) *Console {
	return NewConsole(ConsoleOptions{
		Color: ResolveColor(), Min: min, Live: true, RecentCap: recentCap, File: file,
	})
}

// StderrAggregate 是 headless 缺省:聚合不即印(末尾 PrintSummary)。
func StderrAggregate(min MinLevel, file *JsonlFileSink) *Console {
	return NewConsole(ConsoleOptions{Color: ResolveColor(), Min: min, Live: false, File: file})
}

// WriteLine 写一行到输出。flushNow = 立即落盘(告警/致命;普通行走缓冲)。
func (c *Console) writeLine(line string, flushNow bool) {
	if c.opts.File != nil {
		c.opts.File.EmitRaw(line)
	}
	_, _ = io.WriteString(c.out, line)
	_, _ = io.WriteString(c.out, "\n")
	if flushNow && c.flush != nil {
		c.flush()
	}
	if cap(c.recent) > 0 {
		// 面板存明文:彩色行进等宽字体控件会露出 ANSI 转义字形。
		plain := line
		if c.opts.Color {
			plain = StripANSI(line)
		}
		if len(c.recent) == cap(c.recent) {
			copy(c.recent, c.recent[1:])
			c.recent[len(c.recent)-1] = plain
			return
		}
		c.recent = append(c.recent, plain)
	}
}

// Flush 同步落盘(退出/panic 前调用):输出缓冲 + JSONL。
func (c *Console) Flush() {
	if c.flush != nil {
		c.flush()
	}
	if c.opts.File != nil {
		_ = c.opts.File.Flush()
	}
}

// EmitDiag 写一条内核诊断(count > 1 表示已被上游聚合)。
// 门槛过滤在格式化之前;**JSONL 无论门槛全落盘**(门槛只影响人看的部分)。
func (c *Console) EmitDiag(d Diag, count int) {
	c.mu.Lock()
	defer c.mu.Unlock()

	loc := LocDisplay(d.LocOf())
	key := d.Code + "\x1f" + loc + "\x1f" + d.Detail
	if entry, ok := c.seen[key]; ok {
		entry.count += count
		entry.cached = ""
	} else {
		c.seen[key] = &aggEntry{
			severity: d.Severity, count: count, firstSecs: ElapsedSecs(),
			code: d.Code, loc: loc, detail: d.Detail,
		}
		c.order = append(c.order, key)
	}
	if !c.opts.Live || !c.opts.Min.Passes(d.Severity) {
		return
	}
	line := FormatLine(ElapsedSecs(), SeverityWord(d.Severity), SeverityColor(d.Severity),
		ChannelForCode(d.Code), DiagBody(d, count), c.opts.Color)
	c.writeLine(line, c.opts.Min.Passes(d.Severity) &&
		(d.Severity == SeverityFatal || d.Severity == SeverityRecoverable || d.Severity == SeverityUnimplemented))
}

// EmitFacade 写门面桥一行(级别已由门面过滤)。
func (c *Console) EmitFacade(level FacadeLevel, target, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	body := target + ": " + message
	line := FormatLine(ElapsedSecs(), level.String(), facadeColor(level), "log-facade", body, c.opts.Color)
	c.writeLine(line, level == FacadeLevelError || level == FacadeLevelWarn)
}

// EmitHost 写宿主生命周期行([host]/[serve]/[run]/[dev] 频道)。
func (c *Console) EmitHost(level HostLevel, channel, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !level.Passes(c.opts.Min) {
		return
	}
	line := FormatLine(ElapsedSecs(), level.Word(), level.Color(), channel, message, c.opts.Color)
	c.writeLine(line, level == HostLevelWarn || level == HostLevelError)
}

// SummaryLines 返回末尾诊断汇总(频次降序,同频次按码/位置/细节字典序;
// 行复用首次出现的时刻戳)。汇总同样受门槛约束 —— 否则 quiet 档只是"不即印",
// 而不是"压掉"。
func (c *Console) SummaryLines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	entries := make([]*aggEntry, 0, len(c.order))
	for _, key := range c.order {
		if entry := c.seen[key]; entry != nil && c.opts.Min.Passes(entry.severity) {
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.count != b.count {
			return a.count > b.count
		}
		if a.code != b.code {
			return a.code < b.code
		}
		if a.loc != b.loc {
			return a.loc < b.loc
		}
		return a.detail < b.detail
	})
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.cached == "" {
			var body string
			switch {
			case e.count > 1:
				body = e.code + " @ " + e.loc + " x" + itoa(e.count) + ": " + e.detail
			case e.loc == "":
				body = e.code + ": " + e.detail
			default:
				body = e.code + " @ " + e.loc + ": " + e.detail
			}
			e.cached = FormatLine(e.firstSecs, SeverityWord(e.severity), SeverityColor(e.severity),
				ChannelForCode(e.code), body, c.opts.Color)
		}
		out = append(out, e.cached)
	}
	return out
}

// AggLen 是聚合条目数。
func (c *Console) AggLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.seen)
}

// PrintSummary 把汇总直接打到本 Console 的输出。
func (c *Console) PrintSummary() {
	for _, line := range c.SummaryLines() {
		_, _ = io.WriteString(c.out, line)
		_, _ = io.WriteString(c.out, "\n")
	}
	c.Flush()
}

// RecentSnapshot 是面板「日志」页签的最近行快照(明文无色)。
func (c *Console) RecentSnapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.recent))
	copy(out, c.recent)
	return out
}

// ClearRecent 只清控制台环形缓冲,不动 JSONL 文件。
func (c *Console) ClearRecent() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.recent = c.recent[:0]
}

func facadeColor(level FacadeLevel) string {
	switch level {
	case FacadeLevelError:
		return "1;31"
	case FacadeLevelWarn:
		return "33"
	case FacadeLevelInfo:
		return "32"
	case FacadeLevelDebug:
		return "36"
	default:
		return "90"
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
