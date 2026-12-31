// 快照导出（session 存档用）：把 Machine 的调用帧与 ParameterStack 的原始字节
// 以可序列化形式交出。Rust 对应的是 Machine::capture_vm / ParameterStack::from_saved，
// 这里补齐 Go 侧缺的导出面，不改变 VM 语义。
package vm

// ExportFrames 返回当前调用帧基址拷贝。
func (m *Machine) ExportFrames() []int {
	out := make([]int, len(m.frames))
	copy(out, m.frames)
	return out
}

// ImportFrames 恢复调用帧基址（须来自 ExportFrames）。
func (m *Machine) ImportFrames(frames []int) {
	m.frames = append([]int{}, frames...)
}

// SnapshotWords 按字节序复制整个参数栈（含未知字节标记）。
func (s *ParameterStack) SnapshotWords() []StackByte {
	out := make([]StackByte, len(s.bytes))
	copy(out, s.bytes)
	return out
}

// RestoreParameterStack 从 SnapshotWords 的快照重建参数栈。
func RestoreParameterStack(words []StackByte, limit int) *ParameterStack {
	s := NewParameterStack(limit)
	s.bytes = append([]StackByte{}, words...)
	return s
}
