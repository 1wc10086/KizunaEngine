package state

import (
	"log"
	"os"
	"path/filepath"
)

// 已读消息位图：消息号上限 0x10000，每位一条消息。
const (
	messageLimit       uint32 = 0x1_0000
	readHistoryByteLen        = int(messageLimit) / 8
)

// ReadHistory 是 65536 条消息的位图已读表。零值同样可用（全未读）。
// Path 非空时，Mark 会立即把位图写回该文件。
type ReadHistory struct {
	bits []byte
	path string
}

// NewReadHistory 返回全未读的空表。
func NewReadHistory() *ReadHistory { return &ReadHistory{bits: make([]byte, readHistoryByteLen)} }

// NewReadHistoryFromBytes 从持久化字节恢复；超长数据截断，超短数据保留为未读位。
func NewReadHistoryFromBytes(bytes []byte) *ReadHistory {
	h := NewReadHistory()
	copy(h.bits, bytes)
	return h
}

// ToBytes 返回位图副本，长度固定为 8192。
func (h *ReadHistory) ToBytes() []byte {
	out := make([]byte, readHistoryByteLen)
	copy(out, h.bits)
	return out
}

// LoadReadHistory 从 path 读取已读表；读取失败时得到空表，但仍记住路径，
// 之后 Mark 会创建并写入该文件。
func LoadReadHistory(path string) *ReadHistory {
	h := NewReadHistory()
	if bytes, err := os.ReadFile(path); err == nil {
		copy(h.bits, bytes)
	}
	h.path = path
	return h
}

// Contains 判断消息是否已读；超出 0x10000 的消息号始终为未读。
func (h *ReadHistory) Contains(messageNo uint32) bool {
	if messageNo >= messageLimit {
		return false
	}
	byteIndex := messageNo / 8
	if int(byteIndex) >= len(h.bits) {
		return false
	}
	bit := messageNo % 8
	return h.bits[byteIndex]&(1<<bit) != 0
}

// Mark 标记消息已读并（若设置了路径）立即持久化。
func (h *ReadHistory) Mark(messageNo uint32) {
	if messageNo >= messageLimit || h.Contains(messageNo) {
		return
	}
	if len(h.bits) < readHistoryByteLen {
		bits := make([]byte, readHistoryByteLen)
		copy(bits, h.bits)
		h.bits = bits
	}
	byteIndex := messageNo / 8
	bit := messageNo % 8
	h.bits[byteIndex] |= 1 << bit
	if h.path == "" {
		return
	}
	if dir := filepath.Dir(h.path); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	if err := os.WriteFile(h.path, h.bits, 0o644); err != nil {
		log.Printf("已读表写入失败 %s: %v", h.path, err)
	}
}
