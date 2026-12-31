package diag

import (
	"bufio"
	"os"
	"sync"
)

// JsonlFileSink 是共享 JSONL 写者(一个文件句柄,进程内唯一写者)。
//
// 两种行共存:`{"sub":"diag",…}`(内核 Diag;from_json_line 忽略未知键,
// 往返契约不受影响)与 `{"sub":"log",…}`(门面/生命周期行)。
//
// **为什么异步**:帧线程只做一次非阻塞投递,磁盘 I/O 与格式化落盘全在后台
// goroutine。旧实现是每条两次 write_all 加锁,尖峰帧一次灌几千条诊断时
// 帧线程被同步文件 I/O 拖住 —— 那正是"开日志更卡"的来源。
// 队列满时丢行并计数(退出前把丢弃数落成一行,不静默)。
type JsonlFileSink struct {
	mu       sync.Mutex
	file     *os.File
	writer   *bufio.Writer
	queue    chan string
	dropped  int
	done     chan struct{}
	closeOne sync.Once
}

// NewJsonlFileSink 创建/截断日志文件并启动后台写者。
func NewJsonlFileSink(path string) (*JsonlFileSink, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	s := &JsonlFileSink{
		file:   f,
		writer: bufio.NewWriterSize(f, 64*1024),
		queue:  make(chan string, 4096),
		done:   make(chan struct{}),
	}
	go s.loop()
	return s, nil
}

func (s *JsonlFileSink) loop() {
	for line := range s.queue {
		_, _ = s.writer.WriteString(line)
		_, _ = s.writer.WriteString("\n")
	}
	_ = s.writer.Flush()
	_ = s.file.Close()
	close(s.done)
}

// WriteDiag 投递一条内核诊断(sub:"diag")。
func (s *JsonlFileSink) WriteDiag(d Diag) { s.enqueue(d.ToJSONLineWithSub("diag")) }

// WriteLogLine 投递一条门面/宿主行(sub:"log";字段序 level/target/message)。
func (s *JsonlFileSink) WriteLogLine(level, target, message string) {
	var b []byte
	b = append(b, `{"sub":"log","level":"`...)
	b = append(b, level...)
	b = append(b, `","target":"`...)
	b = append(b, target...)
	b = append(b, `","message":"`...)
	b = append(b, message...)
	b = append(b, `"}`...)
	s.enqueue(string(b))
}

// EmitRaw 原样投递一行(Console 的即印行也进文件,保证两者同源)。
func (s *JsonlFileSink) EmitRaw(line string) { s.enqueue(line) }

func (s *JsonlFileSink) enqueue(line string) {
	select {
	case s.queue <- line:
	default:
		// 队列满 = 磁盘跟不上产生速度。丢行并计数,退出前显式落一行,
		// 不静默吞掉(否则日志缺口会被误读成"没发生")。
		s.mu.Lock()
		s.dropped++
		s.mu.Unlock()
	}
}

// Flush 等待队列排空并刷盘。
func (s *JsonlFileSink) Flush() error {
	s.closeOne.Do(func() { close(s.queue) })
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dropped > 0 {
		// 丢弃计数必须可见:否则回放时无法区分"没有诊断"与"丢了诊断"。
		note := Fatal(CodeLogIO, BoundaryPlatform)
		note = WithDetail(note, "JSONL 队列溢出,丢弃 %d 行", s.dropped)
		_, _ = s.writer.WriteString(note.ToJSONLineWithSub("diag"))
		_, _ = s.writer.WriteString("\n")
		_ = s.writer.Flush()
		s.dropped = 0
	}
	return nil
}

// Dropped 返回已丢弃行数(测试与状态行)。
func (s *JsonlFileSink) Dropped() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}
