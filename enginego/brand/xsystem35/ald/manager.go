// manager.go 对应上游 src/ald_manager.c / src/ald_manager.h 以及 src/dri.h 的
// dridata 部分：数据类型常量、Data 句柄、Manager（每种类型一个 drifiles）
// 和跨类型共享的 LRU 缓存。
//
// 引用计数语义与上游一致：
//   - 非 mmap：Get 命中缓存或把新数据插入缓存后 refcnt++；Release 只 refcnt--，
//     只有“未被缓存且 refcnt 归零”的句柄才真正释放。
//   - mmap：不经过缓存，每次 Get 都新建句柄；Release 只丢弃句柄，映射内存归
//     Manager 所有，由 Close 统一解映射。
//
// Manager 与上游的全局 dri[]/dri_cache 一样不是并发安全的：VM 在单一线程里跑。
package ald

import "fmt"

// 数据类型，对应 DRIFILETYPE（ald_manager.h）。顺序必须与上游一致。
const (
	DRIFileSCO  = iota // 剧本
	DRIFileCG          // 图像
	DRIFileWAVE        // PCM 音效
	DRIFileMIDI        // MIDI
	DRIFileDATA        // 杂项数据
	DRIFileRSC         // 资源
	DRIFileBGM         // 流式音乐
	DRIFileTypeMax
)

// DRIFileMAX 是单一数据类型能引用的最大卷数（dri.h）。
const DRIFileMAX = 255

// aldCacheSize 对应 ALD_CACHE_SIZE：非 mmap 模式下所有类型共享的缓存上限。
const aldCacheSize = 10 << 20

// Data 对应 struct _dridata。
//
// Bytes 是真实数据（上游的 data 字段）：mmap 模式下指向映射内存，否则指向
// raw 里的副本。raw、refcnt、cached、a 是内部簿记，调用方只使用 Size/Bytes
// 并调用 Release。
type Data struct {
	Size  int
	Bytes []byte

	raw    []byte    // 数据项原始缓冲（含 8 字节头）；mmap 模式为 nil
	refcnt int       // 引用计数
	cached bool      // 是否由缓存持有
	a      *drifiles // 所属归档
}

// Release 对应 ald_freedata。
func (d *Data) Release() {
	if d == nil {
		return
	}
	if d.a != nil && d.a.mmapped {
		// 上游只 free(dridata) 结构体，映射内存归 mmap_t。Go 里句柄由 GC 回收，
		// 映射内存归 Manager，这里无事可做。
		return
	}
	d.refcnt--
	if !d.cached && d.refcnt == 0 {
		// 对应 free(data_raw) + free(dfile)：丢弃对底层缓冲的引用即可。
		d.raw = nil
		d.Bytes = nil
	}
}

// Manager 对应上游的全局 dri[DRIFILETYPEMAX] + dri_cache。
type Manager struct {
	dri   [DRIFileTypeMax]*drifiles
	cache *cache[int, *Data]
}

// NewManager 创建空的资源管理器。
func NewManager() *Manager {
	return &Manager{}
}

// Init 对应 ald_init：装载某一类型的所有 ALD 卷。
//
// 与上游一样，files 为空时什么也不做；首次装载非 mmap 归档时创建共享缓存。
func (m *Manager) Init(kind int, files []string, useMMap bool) error {
	if kind < 0 || kind >= DRIFileTypeMax {
		return fmt.Errorf("ald: invalid file type %d", kind)
	}
	if len(files) == 0 {
		return nil
	}
	d, err := driInit(files, useMMap)
	if err != nil {
		return err
	}
	m.dri[kind] = d
	if !d.mmapped && m.cache == nil {
		m.cache = cacheNew[int, *Data](aldCacheSize, cacheOps[int, *Data]{
			hash:     func(k int) uint32 { return uint32(k) },
			equal:    func(a, b int) bool { return a == b },
			destroy:  aldFree,
			isPinned: func(d *Data) bool { return d.refcnt != 0 },
		})
	}
	return nil
}

// aldFree 对应 ald_free：缓存淘汰时释放数据项。
func aldFree(d *Data) {
	if d == nil {
		return
	}
	// 对应 free(data_raw) + free(dfile)。
	d.raw = nil
	d.Bytes = nil
}

// IsLinked 对应 ald_is_linked。
func (m *Manager) IsLinked(kind, no int) bool {
	if kind < 0 || kind >= DRIFileTypeMax {
		return false
	}
	d := m.dri[kind]
	if d == nil {
		return false
	}
	return driIsLinked(d, no)
}

// Exists 对应 ald_exists。
func (m *Manager) Exists(kind, no int) bool {
	if kind < 0 || kind >= DRIFileTypeMax {
		return false
	}
	d := m.dri[kind]
	if d == nil {
		return false
	}
	return driExists(d, no)
}

// Get 对应 ald_getdata：取资源。
//
// 非 mmap 模式用 key = (type << 16) + no 在共享缓存里查找；同一编号重复取会
// 返回同一个 Data 并增加引用计数。mmap 模式每次新建句柄，但数据零拷贝。
func (m *Manager) Get(kind, no int) (*Data, error) {
	if no < 0 {
		return nil, fmt.Errorf("ald: invalid resource number %d", no)
	}
	if kind < 0 || kind >= DRIFileTypeMax {
		return nil, fmt.Errorf("ald: invalid file type %d", kind)
	}
	d := m.dri[kind]
	if d == nil {
		return nil, fmt.Errorf("ald: file type %d not initialized", kind)
	}

	if d.mmapped {
		data := driGetdata(d, no)
		if data == nil {
			return nil, fmt.Errorf("ald: cannot read resource #%d (type %d)", no, kind)
		}
		return data, nil
	}

	key := (kind << 16) + no
	if data, ok := m.cache.get(key); ok {
		data.refcnt++
		return data, nil
	}
	data := driGetdata(d, no)
	if data == nil {
		return nil, fmt.Errorf("ald: cannot read resource #%d (type %d)", no, kind)
	}
	data.refcnt = 0
	data.cached = m.cache.insert(key, data, data.Size) == cacheInsertOK
	data.refcnt++
	return data, nil
}

// MaxNo 对应 ald_get_maxno。
func (m *Manager) MaxNo(kind int) int {
	if kind < 0 || kind >= DRIFileTypeMax || m.dri[kind] == nil {
		return 0
	}
	return m.dri[kind].maxno
}

// Close 释放缓存并解映射所有归档。
//
// 上游没有对应函数（进程退出时由内核回收）。Go 里 syscall.Mmap 的内存不受
// GC 管理，所以提供显式关闭。调用前必须保证没有 Data 仍在使用：Data.Bytes
// 指向映射内存，解映射后再访问会崩溃。
func (m *Manager) Close() {
	if m.cache != nil {
		m.cache.destroy()
		m.cache = nil
	}
	for i, d := range m.dri {
		if d == nil {
			continue
		}
		d.unmapAll()
		m.dri[i] = nil
	}
}
