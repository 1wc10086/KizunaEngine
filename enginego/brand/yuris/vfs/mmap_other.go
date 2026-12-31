//go:build !unix && !linux && !darwin && !freebsd && !netbsd && !openbsd && !solaris

package vfs

import (
	"errors"
	"os"
)

// memMap 的降级实现:不支持 mmap 的平台退回整读。
//
// 注意:这条路径**不适合大封包**。发行版封包常有数 GB(图像包 3GB 很常见),
// 整读会直接耗尽内存。支持 mmap 的平台(Unix 系,含 Android)不受影响。
type memMap struct {
	data []byte
	off  int64
}

func openMemMap(path string) (*memMap, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return &memMap{data: raw}, nil
}

func (m *memMap) slice(offset, length int64) ([]byte, error) {
	if offset < 0 || length < 0 || offset+length > int64(len(m.data)) {
		return nil, errors.New("mmap range outside file")
	}
	return m.data[offset : offset+length], nil
}

func (m *memMap) len() int64 { return int64(len(m.data)) }

func (m *memMap) close() error { m.data = nil; return nil }
