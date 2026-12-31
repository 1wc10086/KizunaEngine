package diag

import (
	"fmt"
	"os"
	"sync"
	"unicode/utf8"
)

// 依赖日志门面桥:把第三方库经各自日志接口发的诊断接进本包结构。
//
// 为什么需要它:内核自身用 Diag(带稳定码),而依赖库(图形/音频后端)用各自的
// 日志接口。不建桥的话这些 error/warning 全部被静默吞掉,排查时正好缺最关键
// 的那一段。桥只做级别映射 + 转发,不改变内核 schema。
//
// 全局性:处理器注册是进程级单例,只应由 main 入口显式调用一次。
// 纯数据路径(容器解码等)不感知它。

// ConsoleFunc 是控制台一行回调(宿主注入;格式化统一在 Console 完成)。
// 桌面模式传闭包,经 ConsoleHandle 共享同一个 Console(聚合/文件/面板)。
type ConsoleFunc func(level FacadeLevel, target, message string)

var (
	facadeOnce     sync.Once
	facadeHandler  func(level FacadeLevel, target, file string, line int, message string)
	facadeMinLevel = FacadeLevelWarn
)

// FacadeJSONLine 是一条 `sub:"log"` 记录的确定性 JSON(字段序固定)。
func FacadeJSONLine(level, target, file string, line int, message string) string {
	var b []byte
	b = append(b, `{"sub":"log","level":"`...)
	b = append(b, level...)
	b = append(b, `","target":"`...)
	b = append(b, target...)
	if file != "" {
		b = append(b, `","file":"`...)
		b = append(b, file...)
	}
	if line > 0 {
		fmt.Fprintf(newByteWriter(&b), `,"line":%d`, line)
	}
	b = append(b, `,"message":"`...)
	// 复用 JSONL 的确定性转义,避免两处各写一套产生分歧。
	b = appendEscaped(b, message)
	b = append(b, `"}`...)
	return string(b)
}

type byteWriter struct{ buf *[]byte }

func newByteWriter(buf *[]byte) *byteWriter { return &byteWriter{buf: buf} }

func (w *byteWriter) Write(p []byte) (int, error) {
	*w.buf = append(*w.buf, p...)
	return len(p), nil
}

// InitFacade 注册全局门面处理器并设定最低级别。只应调用一次。
func InitFacade(minLevel FacadeLevel, handler func(level FacadeLevel, target, file string, line int, message string)) {
	facadeOnce.Do(func() {
		facadeMinLevel = minLevel
		facadeHandler = handler
	})
}

// InitFacadeWithConsole 用 Console 作为输出的便捷入口。
func InitFacadeWithConsole(minLevel FacadeLevel, handle *ConsoleHandle) {
	InitFacade(minLevel, func(level FacadeLevel, target, _ string, _ int, message string) {
		handle.EmitFacade(level, target, message)
	})
}

// FacadeLevelFromEnv 从环境变量解析门面级别。
//
// 缺省/非法值保持 warn(**不放宽**依赖日志);quiet/warn 同 warn;
// verbose 落最低档 Trace —— 若没有这一项会倒挂回 warn,把依赖日志压得比缺省还少。
func FacadeLevelFromEnv(value string) FacadeLevel {
	lv, ok := ParseLogLevel(value)
	if !ok || value == "" {
		return FacadeLevelWarn
	}
	return lv.FacadeLevel()
}

// FacadeLevelFromOSEnv 读 YU_LOG。不解析 RUST_LOG 之类的隐式全局过滤:
// 那会让同一份二进制在不同环境下产出不同日志,破坏确定性。
func FacadeLevelFromOSEnv() FacadeLevel { return FacadeLevelFromEnv(os.Getenv("YU_LOG")) }

// LogFacade 转发一条依赖日志。未初始化处理器时是安全的空操作。
func LogFacade(level FacadeLevel, target, file string, line int, message string) {
	if level < facadeMinLevel {
		return
	}
	handler := facadeHandler
	if handler == nil {
		return
	}
	handler(level, target, file, line, message)
}

// AppendEscaped 把 s 按 JSONL 规则转义后追加到 b(供门面行复用,保证同源)。
func appendEscaped(b []byte, s string) []byte {
	var tmp []byte
	writeJsonString((*byteSliceWriter)(&tmp), s)
	return append(b, tmp...)
}

// byteSliceWriter 让 *[]byte 满足 jsonAppender。
type byteSliceWriter []byte

func (w *byteSliceWriter) WriteByte(b byte) error {
	*w = append(*w, b)
	return nil
}
func (w *byteSliceWriter) WriteRune(r rune) (int, error) {
	var buf [4]byte
	n := utf8.EncodeRune(buf[:], r)
	*w = append(*w, buf[:n]...)
	return n, nil
}
func (w *byteSliceWriter) WriteString(s string) (int, error) {
	*w = append(*w, s...)
	return len(s), nil
}
