package format

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrEntryMissing means an opened archive has no such entry, even after
// refreshing its index. A damaged or unreadable archive is a separate error.
var ErrEntryMissing = errors.New("kaguya: archive entry missing")

// VFS 保持安装表顺序。每个封包的索引只在首次访问时打开并验证，
// 标题画面因此只依赖自己的 vrm.arc。
type VFS struct {
	mu        sync.RWMutex
	mounts    []*archiveMount
	byArchive map[string]*archiveMount
	key       []byte
	closed    bool
}

type archiveMount struct {
	path  string
	native nativeIndexBlock
	mu    sync.Mutex
	arc   *linkArchive
	names map[string]*linkEntry
	err   error
}

func (m *archiveMount) install(entries []*linkEntry) {
	m.names = make(map[string]*linkEntry, len(entries))
	for _, entry := range entries {
		entry.arc = m.arc
		key := normalizeEntryName(entry.Name)
		if m.names[key] == nil {
			m.names[key] = entry
		}
	}
	m.arc.entries = entries
}

func (m *archiveMount) open() {
	if m.arc != nil || m.err != nil {
		return
	}
	file, err := os.Open(m.path)
	if err != nil {
		m.err = err
		return
	}
	m.arc = &linkArchive{path: m.path, f: file}
	if entries := m.native.entries(m.arc); entries != nil {
		m.install(entries)
		return
	}
	m.rebuild()
}

func (m *archiveMount) rebuild() {
	m.native = nativeIndexBlock{}
	entries, err := m.arc.readIndex()
	if err != nil {
		m.err = fmt.Errorf("kaguya: %s: %w", m.path, err)
		return
	}
	m.install(entries)
}

func (m *archiveMount) entry(name string, rebuildOnMiss bool) (*linkEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.open()
	entry := m.names[name]
	stale := m.native.count != 0 &&
		((entry == nil && rebuildOnMiss) || (entry != nil && !matchesNativeEntry(entry)))
	if m.err == nil && stale {
		// 替换补丁后可能出现同体积的封包。校验失败时按真实封包重建，
		// 不继续使用原 Windows 缓存里的位置。
		m.rebuild()
		entry = m.names[name]
	}
	return entry, m.err
}

func newVFS(root string, mounts []Mount, key []byte, native map[string]nativeIndexBlock) *VFS {
	v := &VFS{
		byArchive: make(map[string]*archiveMount),
		key: append([]byte(nil), key...),
	}
	for _, install := range mounts {
		if install.Name == "" {
			continue
		}
		path := strings.ReplaceAll(install.Name, "\\", "/")
		if !filepath.IsAbs(path) && root != "" {
			path = filepath.Join(root, path)
		}
		name := strings.ToLower(filepath.Base(path))
		// Hakoniwa ships replacement LINK6 archives. Keep the script's
		// logical archive name and never reuse offsets from the original.
		index := native[name]
		if name == "vrm.arc" || name == "bgd.arc" {
			patch := strings.TrimSuffix(path, filepath.Ext(path)) + ".chs"
			if f, err := os.Open(patch); err == nil {
				var sig [5]byte
				_, err = f.ReadAt(sig[:], 0)
				f.Close()
				if err == nil && string(sig[:]) == "LINK6" {
					path, index = patch, nativeIndexBlock{}
				}
			}
		}
		mount := &archiveMount{path: path, native: index}
		v.mounts = append(v.mounts, mount)
		if v.byArchive[name] == nil {
			v.byArchive[name] = mount
		}
	}
	return v
}

// OpenGameVFS 为交互式启动按需挂载。现有原版索引可用时直接复用，
// 索引与游戏目录都保持只读。
func OpenGameVFS(root string, mounts []Mount, key []byte) *VFS {
	return newVFS(root, mounts, key, readNativeIndex(root))
}

// OpenVFS 在返回前检查全套封包，供工具和格式测试使用。
func OpenVFS(root string, mounts []Mount, key []byte) (*VFS, error) {
	v := newVFS(root, mounts, key, nil)
	for _, mount := range v.mounts {
		mount.open()
		if mount.err != nil && !errors.Is(mount.err, os.ErrNotExist) {
			v.Close()
			return nil, mount.err
		}
	}
	return v, nil
}

// WarmAll 在标题首帧之后预热封包。读取实际资源时可以并行打开其余封包，
// 退出时关闭操作只等待当前这一次扫描，不等待整个队列。
func (v *VFS) WarmAll() {
	for _, mount := range v.mounts {
		v.mu.RLock()
		if v.closed {
			v.mu.RUnlock()
			return
		}
		mount.mu.Lock()
		mount.open()
		mount.mu.Unlock()
		v.mu.RUnlock()
	}
}

func (v *VFS) Read(name string) ([]byte, error) {
	if v == nil {
		return nil, errors.New("kaguya: nil VFS")
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.closed {
		return nil, errors.New("kaguya: VFS is closed")
	}
	key := normalizeEntryName(name)
	var firstErr error
	for _, mount := range v.mounts {
		entry, err := mount.entry(key, false)
		if err == nil && entry != nil {
			return v.readEntry(entry)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, fmt.Errorf("kaguya: %q not found", name)
}

func (v *VFS) ReadFrom(archive, name string) ([]byte, error) {
	if v == nil {
		return nil, errors.New("kaguya: nil VFS")
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.closed {
		return nil, errors.New("kaguya: VFS is closed")
	}
	mount := v.byArchive[strings.ToLower(filepath.Base(strings.ReplaceAll(archive, "\\", "/")))]
	if mount != nil {
		entry, err := mount.entry(normalizeEntryName(name), true)
		if err != nil {
			return nil, err
		}
		if entry != nil {
			return v.readEntry(entry)
		}
		return nil, fmt.Errorf("%w: %q in %q", ErrEntryMissing, name, archive)
	}
	return nil, fmt.Errorf("kaguya: %q 不在 %q", name, archive)
}

// readEntry 读取并解码一个条目；调用方必须持有锁。
func (v *VFS) readEntry(e *linkEntry) ([]byte, error) {
	data := make([]byte, e.Size)
	if len(data) > 0 {
		if _, err := e.arc.f.ReadAt(data, e.Offset); err != nil {
			return nil, fmt.Errorf("kaguya: read %q: %w", e.Name, err)
		}
	}
	if e.nativeIndex {
		if e.PackType == 1 {
			if len(data) < 4 {
				return nil, fmt.Errorf("kaguya: LZSS header truncated: %q", e.Name)
			}
			payload := data[4:]
			if e.Encrypted {
				return decryptEntry(payload, v.key), nil
			}
			return unpackLZSSLink(payload, int(binary.LittleEndian.Uint32(data)))
		}
		if !e.Encrypted && e.PackType == 2 && len(data) >= 4 && string(data[:3]) == "BMR" {
			return unpackBMR(data)
		}
	}
	if e.Encrypted {
		key := v.key
		// 图片包版本与脚本、params.dat 的版本独立。School Project
		// 和幼馴染都使用 LINK4 CG 包，但前者是 v01，后者是 v02。
		if e.arc.version == 3 || e.arc.version == 4 {
			// AN00 帧已经可用，尽管同组静态图和动画具有相同的标志。
			if !e.Packed && len(data) >= 4 && string(data[:4]) == "AN00" {
				return data, nil
			}
			// 旧读取器按 32 字节块计数，索引单位为 DWORD。
			// 只截取本次读取的视图，混合版本的挂载仍共享完整屏幕块。
			if len(key) == 800*600*4 {
				key = key[:len(key)/8]
			}
		}
		return decryptEntry(data, key), nil
	}
	if e.Packed {
		switch e.PackType {
		case 1:
			return unpackLZSSLink(data, int(e.UnpackedSize))
		case 2:
			return unpackBMR(data)
		}
	}
	// 原版对「未压缩未加密」的条目还有隐藏分支：前 4 字节是解压后大小，
	// offset+5 处是 "BM"（u16 0x4D42）时，从 offset+4 起是另一套 LZSS
	// （ArcLIN2 的 UnpackLzss，窗口 256、LSB 控制位）。见 ArcLINK.cs OpenEntry。
	if len(data) > 8 {
		unpacked := int(binary.LittleEndian.Uint32(data))
		if binary.LittleEndian.Uint16(data[5:]) == 0x4D42 {
			return unpackLZSSLin2(data[4:], unpacked), nil
		}
	}
	return data, nil
}

// Names 返回安装表顺序的条目名，供格式工具枚举。
func (v *VFS) Names() []string {
	if v == nil {
		return nil
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.closed {
		return nil
	}
	var names []string
	for _, mount := range v.mounts {
		mount.mu.Lock()
		mount.open()
		if mount.err == nil {
			for _, entry := range mount.arc.entries {
				names = append(names, entry.Name)
			}
		}
		mount.mu.Unlock()
	}
	return names
}

func (v *VFS) Close() error {
	if v == nil {
		return nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil
	}
	v.closed = true
	var first error
	for _, mount := range v.mounts {
		if mount.arc != nil {
			if err := mount.arc.f.Close(); err != nil && first == nil {
				first = fmt.Errorf("kaguya: close %s: %w", mount.path, err)
			}
		}
	}
	return first
}

func normalizeEntryName(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
}

func (v *VFS) HasEntry(archive, name string) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	mount := v.byArchive[strings.ToLower(archive)]
	if v.closed || mount == nil {
		return false
	}
	entry, err := mount.entry(normalizeEntryName(name), false)
	return err == nil && entry != nil
}
