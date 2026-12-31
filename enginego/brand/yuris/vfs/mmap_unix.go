//go:build unix || linux || darwin || freebsd || netbsd || openbsd || solaris

package vfs

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// ErrPackTooLargeForPlatform 表示封包长度超出该平台单次 mmap 的 int 表示
// 范围（32 位构建 = 2 GiB 以内单段）。发行版包可达 3.7 GB（update1.ypf
// 3,756,679,611 字节），arm32 无法一次映射 —— 必须显式报错，不能靠
// `int(size)` 溢出后得到负长度（那会让 unix.Mmap 返回一个含糊的 EINVAL）。
var ErrPackTooLargeForPlatform = errors.New("vfs: pack exceeds the platform mmap length limit")

// 封包的文件映射(替代整包读入内存)。
//
// 为什么必须这样做:发行版封包体积以 GB 计(实测图像包 3.02GB、音频包 657MB)。
// 旧实现 `os.ReadFile` 把整个包读进 Go 堆,在 Android 上直接 OOM —— 表现为
// "游戏无法识别"(检测阶段遍历 pac/ 里的包时崩)。
//
// mmap 的语义正好匹配访问模式:
//   - 页由内核按访问按需换入,未触及的页不占物理内存;
//   - 顺序扫描索引表(检测阶段)只触碰文件头部那几页;
//   - 读取单个资产时只把该条目所在页换入;
//   - 进程退出/关闭时由内核回收,不产生 Go 侧的峰值内存。
//
// 代价:mmap 的切片生命周期与文件映射绑定,所以 YpfSource 必须显式 Close
// (会话在 Close 时调用),不能依赖 GC 最终清理。

type memMap struct {
	data []byte
	off  int64
	file *os.File
}

// maxIntValue 是该构建下 int 的最大值（arm32 = 2^31-1, arm64 = 2^63-1）。
// 用来判定 mmap 长度参数是否会在 int 转换处溢出。
const maxIntValue = int(^uint(0) >> 1)

func openMemMap(path string) (*memMap, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	size := info.Size()
	if size == 0 {
		f.Close()
		return &memMap{file: f}, nil
	}
	// arm32 上 int 只有 32 位：os.File.Fd() 的 mmap 长度参数是 int。
	// 3.7 GB 的包转成 int 会变成负值或截断，必须在这里显式判定。
	if uint64(size) > uint64(maxIntValue) {
		f.Close()
		return nil, fmt.Errorf("%w: %d bytes > %d", ErrPackTooLargeForPlatform, size, int64(maxIntValue))
	}
	// PROT_READ + MAP_PRIVATE:只读私有映射,写回不会污染原文件(数据盘只读契约)。
	data, err := unix.Mmap(int(f.Fd()), 0, int(size), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &memMap{data: data, file: f}, nil
}

// slice 返回 [offset, offset+length) 的视图。
//
// 刻意返回底层切片的子切片而不是拷贝:资产的字节要交给上层解码(图像/音频),
// 拷贝一份会让大资产的内存翻倍。调用方不得在 Close 之后使用返回的切片。
func (m *memMap) slice(offset, length int64) ([]byte, error) {
	if offset < 0 || length < 0 || offset+length > int64(len(m.data)) {
		return nil, errors.New("mmap range outside file")
	}
	return m.data[offset : offset+length], nil
}

func (m *memMap) len() int64 { return int64(len(m.data)) }

func (m *memMap) close() error {
	var firstErr error
	if m.data != nil {
		if err := unix.Munmap(m.data); err != nil && firstErr == nil {
			firstErr = err
		}
		m.data = nil
	}
	if m.file != nil {
		if err := m.file.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		m.file = nil
	}
	return firstErr
}
