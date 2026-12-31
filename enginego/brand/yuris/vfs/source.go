package vfs

import (
	"kizuna/enginego/brand/yuris/diag"
)

// EntryKind 是目录项种类。
type EntryKind int

const (
	EntryFile EntryKind = iota
	EntryDir
)

func (k EntryKind) String() string {
	if k == EntryDir {
		return "dir"
	}
	return "file"
}

// Entry 是 List 的返回项。Name 是最后一级组件的归一小写字节。
//
// List 的返回顺序是**数据源枚举顺序**（封包索引序 / 文件系统序），
// 调用方可能把下标当 FILENO 落进存档；不要按下标之外的方式假设字典序。
type Entry struct {
	Name string
	Kind EntryKind
	Size int64
}

// DataSource 是只读数据源。
//
// 各实现只做**精确匹配**：输入必须是 LookupKey。归一在边界之外完成，
// 避免同一路径在不同层被重复解释。
type DataSource interface {
	// Open 按归一键读取完整字节。
	Open(path LookupKey) ([]byte, diag.Diag)
	// OpenPrefix 只读前 max 字节（图像头探测用）。默认回退到 Open 再截断。
	OpenPrefix(path LookupKey, max int) ([]byte, diag.Diag)
	// Exists 按归一键判断存在性。
	Exists(path LookupKey) bool
	// List 列出目录的直接子项（**数据源枚举顺序**，不是字典序；见 DirTree）。
	List(path LookupKey) ([]Entry, diag.Diag)
	// SourceName 是诊断用的数据源名称。
	SourceName() string
}

// OpenPrefix 的默认实现：整读后截断。
func openPrefixDefault(s DataSource, path LookupKey, max int) ([]byte, diag.Diag) {
	bytes, d := s.Open(path)
	if d.Code != "" {
		return nil, d
	}
	if len(bytes) > max {
		bytes = bytes[:max]
	}
	return bytes, diag.Diag{}
}

func missing(path LookupKey, source string) diag.Diag {
	return diag.AtData(diag.Recoverable(diag.CodeVfsMissing, diag.BoundaryData), path.Display(), 0,
		"%s: entry not found", source)
}

func notDir(path LookupKey, source string) diag.Diag {
	return diag.AtData(diag.Recoverable(diag.CodeVfsNotDir, diag.BoundaryData), path.Display(), 0,
		"%s: path is a file", source)
}

func collision(path LookupKey, source, detail string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeVfsPathCollision, diag.BoundaryData), path.Display(), 0,
		"%s: %s", source, detail)
}

// DirTree 是由文件/目录集合派生的确定性目录树。三种数据源共用，
// 保证 List 语义一致。
//
// **枚举顺序 = 插入（数据源）顺序，不是字典序**。参考 lib.rs 的
// `child_order` 注释：`Engine::list` 的调用方按官方语义把下标当 FILENO
// 落进存档（`_DROPFILE` → `es.SCENARIO.FILENO.GET` → `@1019`），所以
// 枚举顺序是存档兼容的一部分：官方用 YPF 包内条目序 / 文件系统序，
// 不是字典序。用 BTreeMap 排序会让同一个 FILENO 指向另一个剧本文件，
// 读档直接跳到别的场景。
//
// children 仍用 map 存内容（同名后写覆盖 size），order 只在名字首次
// 出现时追加，因此后挂包覆写同名文件时位置不变。
type DirTree struct {
	children map[string]map[string]Entry // key → name → entry
	order    map[string][]string         // key → 子项名（首次插入序）
	dirs     map[string]bool
	files    map[string]bool
}

// NewDirTree 建一棵只含根的树。
func NewDirTree() *DirTree {
	t := &DirTree{
		children: map[string]map[string]Entry{},
		order:    map[string][]string{},
		dirs:     map[string]bool{"": true},
		files:    map[string]bool{},
	}
	return t
}

// noteChildOrder 登记一个子项名；重复名保持首次出现的位置。
func (t *DirTree) noteChildOrder(parentKey, name string) {
	names := t.order[parentKey]
	for _, existing := range names {
		if existing == name {
			return
		}
	}
	t.order[parentKey] = append(names, name)
}

func keyOf(path LookupKey) string { return string(path.AsBytes()) }

// InsertDir 登记一个目录（递归补全缺失祖先）。
func (t *DirTree) InsertDir(path LookupKey) diag.Diag {
	k := keyOf(path)
	if path.IsRoot() || t.dirs[k] {
		return diag.Diag{}
	}
	if t.files[k] {
		return collision(path, "dir-tree", "same normalized path is both file and directory")
	}
	parent, _ := path.Parent()
	if d := t.InsertDir(parent); d.Code != "" {
		return d
	}
	name, ok := path.FileName()
	if !ok {
		return collision(path, "dir-tree", "directory has no name")
	}
	t.dirs[k] = true
	pk := keyOf(parent)
	if t.children[pk] == nil {
		t.children[pk] = map[string]Entry{}
	}
	t.children[pk][string(name)] = Entry{Name: string(name), Kind: EntryDir}
	t.noteChildOrder(pk, string(name))
	return diag.Diag{}
}

// InsertFile 登记一个文件（递归补全祖先）。
//
// 祖先由 InsertDir 自己递归补全(root→…→parent)，不在这里预先收集：
// 那会为同一条路径重复构造/克隆数万次键（12k 条包）。
func (t *DirTree) InsertFile(path LookupKey, size int64) diag.Diag {
	k := keyOf(path)
	if t.dirs[k] && !path.IsRoot() {
		return collision(path, "dir-tree", "same normalized path is both file and directory")
	}
	par, _ := path.Parent()
	if d := t.InsertDir(par); d.Code != "" {
		return d
	}
	name, ok := path.FileName()
	if !ok {
		return collision(path, "dir-tree", "file has no name")
	}
	t.files[k] = true
	pk := keyOf(par)
	if t.children[pk] == nil {
		t.children[pk] = map[string]Entry{}
	}
	t.children[pk][string(name)] = Entry{Name: string(name), Kind: EntryFile, Size: size}
	t.noteChildOrder(pk, string(name))
	return diag.Diag{}
}

// List 列出目录的直接子项，按**数据源枚举顺序**（不是字典序；
// 见 DirTree 注释里的 FILENO 契约）。
func (t *DirTree) List(path LookupKey, source string) ([]Entry, diag.Diag) {
	k := keyOf(path)
	if t.files[k] {
		return nil, notDir(path, source)
	}
	if !t.dirs[k] {
		return nil, missing(path, source)
	}
	m := t.children[k]
	if len(m) == 0 {
		return nil, diag.Diag{}
	}
	order := t.order[k]
	out := make([]Entry, 0, len(m))
	for _, name := range order {
		if e, ok := m[name]; ok {
			out = append(out, e)
		}
	}
	// 防御：order 与 children 理论上同步；若有遗漏（旧路径/手工构造），
	// 补到末尾而不是静默丢条目。
	if len(out) < len(m) {
		for name, e := range m {
			found := false
			for _, existing := range out {
				if existing.Name == name {
					found = true
					break
				}
			}
			if !found {
				out = append(out, e)
			}
		}
	}
	return out, diag.Diag{}
}
