//go:build unix

// mmap_unix.go 对应上游 src/mmap.c 的非 Windows 分支与 src/mmap.h 的 mmap_t。
//
// Android/Linux 上用 syscall.Mmap 做只读共享映射，ALD 数据项直接切片映射内存，
// 实现零拷贝。与上游的差异：上游把 fd 留在 mmap_t 里直到 unmap（Emscripten
// 需要）；Android 上映射建立后即可关闭 fd，这里关闭以避免句柄泄漏。
package ald

import (
	"os"
	"syscall"
)

// mappedFile 对应 mmap_t。data 是映射区间（或读入的整块文件）。
type mappedFile struct {
	data []byte
}

// mapFile 对应 map_file：只读映射整个文件。
func mapFile(path string) (*mappedFile, error) {
	fp, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fp.Close()

	st, err := fp.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	if size <= 0 {
		// 上游对空文件 mmap 也会失败（length 0 → EINVAL），保持失败语义，
		// 让 driInit 回退到文件 I/O。
		return nil, syscall.EINVAL
	}

	data, err := syscall.Mmap(int(fp.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return &mappedFile{data: data}, nil
}

// bytes 返回映射内容。
func (m *mappedFile) bytes() []byte {
	if m == nil {
		return nil
	}
	return m.data
}

// mapFileReadWrite 对应 map_file_readwrite：把文件截断到 size 后建立读写映射。
// ALD 只用只读映射；保留这个函数以与上游 mmap.c 一一对应（msgskip 等模块会用到
// 同类映射）。
func mapFileReadWrite(path string, size int) (*mappedFile, error) {
	fp, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return nil, err
	}
	defer fp.Close()

	if err := fp.Truncate(int64(size)); err != nil {
		return nil, err
	}
	data, err := syscall.Mmap(int(fp.Fd()), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return &mappedFile{data: data}, nil
}

// unmapFile 对应 unmap_file。
func unmapFile(m *mappedFile) error {
	if m == nil || m.data == nil {
		return nil
	}
	err := syscall.Munmap(m.data)
	m.data = nil
	return err
}
