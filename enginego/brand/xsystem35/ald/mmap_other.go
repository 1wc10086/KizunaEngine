//go:build !unix && !windows

// mmap_other.go 是 mmap 在既不支持 Unix mmap 也不是 Windows 的平台上
// （js/wasm、plan9 等）的回退实现：整块读入内存，接口与映射版一致。
//
// 为什么需要它：ALD 的零拷贝只是性能优化，数据来源是 []byte 就够了。
// 没有这个文件时 `syscall.Mmap` 不存在的平台会直接编译失败。
package ald

import "os"

// mappedFile 对应 mmap_t。
type mappedFile struct {
	data []byte
}

// mapFile 对应 map_file：读入整个文件。
func mapFile(path string) (*mappedFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return &mappedFile{data: data}, nil
}

// bytes 返回文件内容。
func (m *mappedFile) bytes() []byte {
	if m == nil {
		return nil
	}
	return m.data
}

// mapFileReadWrite 对应 map_file_readwrite：读入并按 size 调整长度。
func mapFileReadWrite(path string, size int) (*mappedFile, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if len(data) < size {
		data = append(data, make([]byte, size-len(data))...)
	} else {
		data = data[:size]
	}
	return &mappedFile{data: data}, nil
}

// unmapFile 对应 unmap_file。
func unmapFile(m *mappedFile) error {
	if m != nil {
		m.data = nil
	}
	return nil
}
