package state

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// StorageBackend 是存档/配置等键值数据的存储接口。
// Read 用第二个返回值区分“键不存在”和“空内容”，对应 Rust 的 Option<Vec<u8>>。
type StorageBackend interface {
	Read(key string) (bytes []byte, found bool, err error)
	Write(key string, bytes []byte) error
	Remove(key string) error
}

// MemoryStorage 是带显式锁的内存存储；Rust 的 Rc<RefCell<...>> 由调用方共享指针即可。
type MemoryStorage struct {
	mu     sync.RWMutex
	values map[string][]byte
}

// NewMemoryStorage 创建空的内存存储。
func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{values: map[string][]byte{}}
}

// Read 返回内容副本。
func (m *MemoryStorage) Read(key string) ([]byte, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	value, ok := m.values[key]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), value...), true, nil
}

// Write 保存内容副本。
func (m *MemoryStorage) Write(key string, bytes []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values == nil {
		m.values = map[string][]byte{}
	}
	m.values[key] = append([]byte(nil), bytes...)
	return nil
}

// Remove 删除键；键不存在也视为成功。
func (m *MemoryStorage) Remove(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, key)
	return nil
}

// FileStorage 把每个键映射为 root 下的相对文件路径。
type FileStorage struct {
	root string
}

// NewFileStorage 创建以 root 为根的存储。
func NewFileStorage(root string) *FileStorage {
	return &FileStorage{root: root}
}

// path 校验键并拼出实际路径。空键、绝对路径以及含 `..`/开头 `.` 的键都被拒绝，
// 防止存档键逃出 root。
func (f *FileStorage) path(key string) (string, error) {
	if key == "" || filepath.IsAbs(key) {
		return "", fmt.Errorf("invalid storage key %q", key)
	}
	parts := strings.Split(key, "/")
	for i, part := range parts {
		if part == ".." {
			return "", fmt.Errorf("invalid storage key %q", key)
		}
		// Rust Path 只在路径开头保留 "."，内部 "./" 会被规范化掉。
		if part == "." && i == 0 {
			return "", fmt.Errorf("invalid storage key %q", key)
		}
	}
	return filepath.Join(f.root, key), nil
}

// Read 读取键对应文件；文件不存在返回 found=false。
func (f *FileStorage) Read(key string) ([]byte, bool, error) {
	path, err := f.path(key)
	if err != nil {
		return nil, false, err
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read %s: %v", path, err)
	}
	return bytes, true, nil
}

// Write 写入键对应文件，并创建父目录。
func (f *FileStorage) Write(key string, bytes []byte) error {
	path, err := f.path(key)
	if err != nil {
		return err
	}
	if parent := filepath.Dir(path); parent != "" {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return fmt.Errorf("create %s: %v", parent, err)
		}
	}
	if err := os.WriteFile(path, bytes, 0o644); err != nil {
		return fmt.Errorf("write %s: %v", path, err)
	}
	return nil
}

// Remove 删除键对应文件；文件不存在也视为成功。
func (f *FileStorage) Remove(key string) error {
	path, err := f.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("remove %s: %v", path, err)
	}
	return nil
}
