//go:build windows

// mmap_windows.go 对应上游 src/mmap.c 的 Windows 分支。
//
// Windows 只是桌面的编译目标，真正运行的宿主是 Android，所以这里不做
// CreateFileMapping/MapViewOfFile：用 os.ReadFile 把文件读进内存，保持与映射
// 版本相同的 []byte 接口（但非零拷贝）。读写映射同样退化为内存缓冲，
// 内容不会写回文件；ALD 只用只读映射，不受影响。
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
