package diag

import (
	"bufio"
	"io"
	"os"
)

// LogSink 是诊断输出目标。显式注入而不用全局单例：内核要求确定性（A3），
// 隐藏的全局状态会让同一输入产生不同日志，golden 对拍直接失效。
type LogSink interface {
	// Emit 输出一条诊断。失败交调用方决定是否升级为致命错误 —— 日志写不进去
	// 不该让游戏崩，但也不能静默吞掉。
	Emit(d Diag) error
	// Flush 刷出缓冲。默认无操作。
	Flush() error
}

// JsonlSink 把诊断写成一行一条的确定性 JSON（JSONL）。
//
// 为什么用 JSONL 而不是文本：日志要能被回放/replay 与 diff 消费，
// 自由文本无法解析出稳定码与因果链。行分隔还允许增量 tail。
type JsonlSink struct {
	writer io.Writer
}

func NewJsonlSink(w io.Writer) *JsonlSink { return &JsonlSink{writer: w} }

// CreateJsonlSinkFile 创建/截断日志文件,带缓冲(逐行写盘会很慢)。
func CreateJsonlSinkFile(path string) (*JsonlSink, *bufio.Writer, *os.File, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, nil, err
	}
	bw := bufio.NewWriter(f)
	return &JsonlSink{writer: bw}, bw, f, nil
}

func (s *JsonlSink) Emit(d Diag) error {
	if _, err := io.WriteString(s.writer, d.ToJSONLine()); err != nil {
		return err
	}
	_, err := io.WriteString(s.writer, "\n")
	return err
}

// Flush 透传到缓冲写者；调用方需自己持有 bufio.Writer 或文件。
func (s *JsonlSink) Flush() error {
	if f, ok := s.writer.(interface{ Flush() error }); ok {
		return f.Flush()
	}
	return nil
}

// MemorySink 收集诊断,供测试与短生命周期装配(如单帧内的诊断汇总)。
type MemorySink struct {
	records []Diag
}

func NewMemorySink() *MemorySink { return &MemorySink{} }

func (s *MemorySink) Records() []Diag { return s.records }

// Take 取出全部记录并清空(所有权转移,避免复制整条因果链)。
func (s *MemorySink) Take() []Diag {
	out := s.records
	s.records = nil
	return out
}

// Clear 丢弃记录但保留底层数组容量：无人消费时这是最低成本的排空。
func (s *MemorySink) Clear() { s.records = s.records[:0] }

func (s *MemorySink) Len() int      { return len(s.records) }
func (s *MemorySink) IsEmpty() bool { return len(s.records) == 0 }

func (s *MemorySink) Emit(d Diag) error {
	s.records = append(s.records, d)
	return nil
}

func (s *MemorySink) Flush() error { return nil }

// NullSink 丢弃所有输出(静音模式/性能敏感路径)。
type NullSink struct{}

func (NullSink) Emit(Diag) error { return nil }
func (NullSink) Flush() error    { return nil }

// FanoutSink 把一条诊断广播到多个汇(如同时落盘 + 汇总)。
// 任一汇失败即返回该错误:静默丢掉某个汇的输出会让排查缺一半证据。
type FanoutSink struct {
	sinks []LogSink
}

func NewFanoutSink(sinks ...LogSink) *FanoutSink { return &FanoutSink{sinks: sinks} }

func (s *FanoutSink) Emit(d Diag) error {
	for _, sink := range s.sinks {
		if err := sink.Emit(d); err != nil {
			return err
		}
	}
	return nil
}

func (s *FanoutSink) Flush() error {
	for _, sink := range s.sinks {
		if err := sink.Flush(); err != nil {
			return err
		}
	}
	return nil
}
