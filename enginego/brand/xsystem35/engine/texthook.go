// 文本捕获：texthook.c 的宿主适配。
//
// 上游 texthook 把消息打印到 stdout 或剪贴板，供外挂翻译器抓取。Kizuna 的
// 翻译/回放由 Flutter 侧的翻译管线与 backlog 负责，所以这里保留“按行聚合
// 文本”的核心语义，并把结果存进引擎的文本日志：TextList 与翻译器都从
// 同一份日志读取，不依赖进程 stdout。
package engine

import (
	"strconv"

	"kizuna/enginego/core"
)

// textHookMode 对应 texthook.h 的 enum texthook_mode。
type textHookMode int

const (
	textHookNone textHookMode = iota
	textHookPrint
	textHookCopy
)

// textLog 是捕获到的文本历史。
type textLog struct {
	mode    textHookMode
	seq     uint32
	entries []core.TextUnit
	// line 累积当前行（消息片段 + 换行）。
	line []byte
	// 当前行起始的剧本位置，用于 TextUnit.ID。
	page, index int
}

// texthookMaxEntries 限制日志长度，避免长时间游玩无限增长。
const texthookMaxEntries = 2000

// texthookSetMode 对应 texthook_set_mode。
func (e *Engine) texthookSetMode(mode textHookMode) { e.textLog.mode = mode }

// texthookMessage 对应 texthook_message：追加一段消息。
//
// 即使 mode 是 none 也记录：回放/翻译不依赖用户是否打开了外挂钩子，
// 与上游“只有打开钩子才输出”的差别在宿主能力，不改变游戏行为。
func (e *Engine) texthookMessage(m string) {
	t := &e.textLog
	if len(t.line) == 0 {
		t.page, t.index = e.Page, e.Index
	}
	t.line = append(t.line, m...)
}

// texthookNewline 对应 texthook_newline：把当前行收进日志。
func (e *Engine) texthookNewline() {
	t := &e.textLog
	if len(t.line) == 0 {
		return
	}
	t.seq++
	entry := core.TextUnit{
		ID:   "text:" + strconv.Itoa(int(t.seq)),
		File: strconv.Itoa(t.page),
		Text: e.toUTF8(string(t.line)),
	}
	t.entries = append(t.entries, entry)
	if len(t.entries) > texthookMaxEntries {
		t.entries = t.entries[len(t.entries)-texthookMaxEntries:]
	}
	t.line = t.line[:0]
}

// texthookNextpage 对应 texthook_nextpage。
func (e *Engine) texthookNextpage() { e.texthookNewline() }

// texthookKeywait 对应 texthook_keywait。
func (e *Engine) texthookKeywait() { e.texthookNewline() }

// TextLogEntries 返回捕获的文本历史（供 TextList/翻译使用）。
func (e *Engine) TextLogEntries() []core.TextUnit {
	out := make([]core.TextUnit, len(e.textLog.entries))
	copy(out, e.textLog.entries)
	return out
}
