package vfs

import (
	"sync"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// MemSource 是纯内存文件树（测试夹具；也用于把封包条目折成同一接口）。
//
// 路径在插入时归一一次。重复插入同一归一键覆盖旧内容（叠加栈语义）；
// List 结果按**插入顺序**派生（DirTree 保持数据源枚举序，供 FILENO 兼容）。
type MemSource struct {
	codec format.Codec
	files map[string][]byte
	tree  *DirTree
}

// NewMemSource 建一个空内存源。
//
// 必须带 codec：插入接受**原始路径字节**，归一化依赖编解码器的多字节步进表
// （CP932 的 trail 可能是 '\'，GBK 同区间却是前导）。没有 codec 就无法在
// 插入边界完成唯一一次归一。
func NewMemSource(codec format.Codec) *MemSource {
	return &MemSource{codec: codec, files: map[string][]byte{}, tree: NewDirTree()}
}

// Codec 返回该源的编解码器。
func (m *MemSource) Codec() format.Codec { return m.codec }

// Insert 放入一个文件（原始路径，父目录自动派生）。
//
// 根路径不可插入文件：归一的根是一个"目录位置"，把它当文件会让 List(root)
// 直接报 not_dir，整个挂载根失效；这类调用是调用方 bug，按 collision Fatal
// 显式拒绝（与参考 mem.rs 一致）。
func (m *MemSource) Insert(rawPath []byte, data []byte) diag.Diag {
	key, d := NewLookupKey(rawPath, m.codec)
	if d.Code != "" {
		return d
	}
	if key.IsRoot() {
		return collision(key, "mem", "cannot insert a file at the mount root")
	}
	if d := m.tree.InsertFile(key, int64(len(data))); d.Code != "" {
		return d
	}
	m.files[keyOf(key)] = data
	return diag.Diag{}
}

// InsertDir 显式登记一个空目录。`.ypf` 包无法表达空目录，故等价性测试
// 不覆盖此形态；它的价值在于夹具可以造出"合法空目录"。
func (m *MemSource) InsertDir(rawPath []byte) diag.Diag {
	key, d := NewLookupKey(rawPath, m.codec)
	if d.Code != "" {
		return d
	}
	return m.tree.InsertDir(key)
}

// Len 是已插入的文件数。
func (m *MemSource) Len() int { return len(m.files) }

// IsEmpty 报告是否没有任何文件。
func (m *MemSource) IsEmpty() bool { return len(m.files) == 0 }

func (m *MemSource) Open(path LookupKey) ([]byte, diag.Diag) {
	data, ok := m.files[keyOf(path)]
	if !ok {
		return nil, missing(path, m.SourceName())
	}
	return data, diag.Diag{}
}

func (m *MemSource) OpenPrefix(path LookupKey, max int) ([]byte, diag.Diag) {
	return openPrefixDefault(m, path, max)
}

func (m *MemSource) Exists(path LookupKey) bool { _, ok := m.files[keyOf(path)]; return ok }

func (m *MemSource) List(path LookupKey) ([]Entry, diag.Diag) {
	return m.tree.List(path, m.SourceName())
}

func (m *MemSource) SourceName() string { return "mem" }

// sharedMemInner 是 Arc<Mutex<MemSource>> 的 Go 形态。
//
// 指针只分配一次，SharedMem 按值拷贝即"克隆引用"（等价 Arc::clone）；
// Mutex 保证运行时合成资产（如 LOAD[ID] 写回的缩略图）在多消费者之间可见。
type sharedMemInner struct {
	mu  sync.Mutex
	src *MemSource
}

// SharedMem 是可共享写入的内存叠层（运行时合成资产）。
//
// 用途：`LOAD[ID]` 把存档缩略图装回图层时，内核把它编码成图像写进这个叠层；
// 挂载栈里每个 TextureStore 与 VM 的资产解析都看到同一份内容。键是内容哈希，
// 重复写入字节一致、天然幂等；exists/list 走内存树。
type SharedMem struct {
	inner *sharedMemInner
}

// NewSharedMem 建一个空的共享叠层。
func NewSharedMem(codec format.Codec) SharedMem {
	return SharedMem{inner: &sharedMemInner{src: NewMemSource(codec)}}
}

// Insert 写入一个文件（路径归一；重复键覆盖）。
func (s SharedMem) Insert(rawPath []byte, bytes []byte) diag.Diag {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.src.Insert(rawPath, bytes)
}

// Len 是已写入的条目数（诊断 / 用例断言）。
func (s SharedMem) Len() int {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.src.Len()
}

// IsEmpty 报告叠层是否为空。
func (s SharedMem) IsEmpty() bool { return s.Len() == 0 }

func (s SharedMem) Open(path LookupKey) ([]byte, diag.Diag) {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.src.Open(path)
}

func (s SharedMem) OpenPrefix(path LookupKey, max int) ([]byte, diag.Diag) {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.src.OpenPrefix(path, max)
}

func (s SharedMem) Exists(path LookupKey) bool {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.src.Exists(path)
}

func (s SharedMem) List(path LookupKey) ([]Entry, diag.Diag) {
	s.inner.mu.Lock()
	defer s.inner.mu.Unlock()
	return s.inner.src.List(path)
}

func (s SharedMem) SourceName() string { return "mem-overlay" }
