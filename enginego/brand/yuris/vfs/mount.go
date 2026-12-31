package vfs

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// Mount 是叠加挂载栈。后挂者覆盖先挂者。
//
// 引擎实测的挂载顺序：基础包 + update1..9 依次覆盖。覆盖按**归一路径**
// 精确匹配；上层存在文件时，下层同路径的目录整体被遮蔽。
type Mount struct {
	codec  format.Codec
	layers []DataSource
}

// NewMount 建一个空挂载栈。
//
// 带 codec 是为了原始路径入口（OpenPath/ExistsPath/ListPath）：归一必须和
// 各层使用同一张多字节步进表，否则 `cg\ev\a.png` 这类 CP932 trail 为 '\'
// 的路径会被劈开。
func NewMount(codec format.Codec) *Mount { return &Mount{codec: codec} }

// Push 在栈顶加一层（最后 Push 的最先命中）。
func (m *Mount) Push(source DataSource) { m.layers = append(m.layers, source) }

// Codec 返回挂载栈的编解码器。
func (m *Mount) Codec() format.Codec { return m.codec }

// Sources 返回各层（索引 0 = 最底层）。
func (m *Mount) Sources() []DataSource { return m.layers }

// Layers 返回层数（等价 IsEmpty 的反面，保留旧调用方）。
func (m *Mount) Layers() int { return len(m.layers) }

// IsEmpty 报告栈内没有任何数据源。
func (m *Mount) IsEmpty() bool { return len(m.layers) == 0 }

// OpenPath 是原始路径入口：归一一次后交给挂载栈。
func (m *Mount) OpenPath(raw []byte) ([]byte, diag.Diag) {
	key, d := NewLookupKey(raw, m.codec)
	if d.Code != "" {
		return nil, d
	}
	return m.Open(key)
}

// ExistsPath 是原始路径的 Exists；路径非法时按"不存在"处理（查询语义不该报错）。
func (m *Mount) ExistsPath(raw []byte) bool {
	key, d := NewLookupKey(raw, m.codec)
	if d.Code != "" {
		return false
	}
	return m.Exists(key)
}

// ListPath 是原始路径的 List。
func (m *Mount) ListPath(raw []byte) ([]Entry, diag.Diag) {
	key, d := NewLookupKey(raw, m.codec)
	if d.Code != "" {
		return nil, d
	}
	return m.List(key)
}

func (m *Mount) Open(path LookupKey) ([]byte, diag.Diag) {
	for i := len(m.layers) - 1; i >= 0; i-- {
		data, d := m.layers[i].Open(path)
		if d.Code == "" {
			return data, diag.Diag{}
		}
		if !d.IsMissing() {
			return nil, d
		}
	}
	return nil, missing(path, m.SourceName())
}

// OpenPrefix 允许散盘入口限量读，但封包仍经 Open 校验完整负载。不能普遍
// 转发子源的 OpenPrefix：YPF 的直接前缀路径对未压缩条目不检查 payload hash。
func (m *Mount) OpenPrefix(path LookupKey, limit int) ([]byte, diag.Diag) {
	limit = max(0, limit)
	for i := len(m.layers) - 1; i >= 0; i-- {
		var data []byte
		var d diag.Diag
		if dir, ok := m.layers[i].(*DirSource); ok {
			data, d = dir.OpenPrefix(path, limit)
		} else {
			data, d = openPrefixDefault(m.layers[i], path, limit)
		}
		if d.Code == "" || !d.IsMissing() {
			return data, d
		}
	}
	return nil, missing(path, m.SourceName())
}

func (m *Mount) Exists(path LookupKey) bool {
	for i := len(m.layers) - 1; i >= 0; i-- {
		if m.layers[i].Exists(path) {
			return true
		}
	}
	return false
}

// List 合并各层的同目录条目：**上层优先**（同名条目取先命中的上层）。
//
// 三条语义细节都必须对齐参考实现，不能图省事：
//   - 从高到低遍历，`or_insert` 语义（同名只在未出现时追加），
//     因此上层遮蔽下层；
//   - 上层在同路径是**文件**（NOT_DIR）而下层是同名目录时，忽略 NOT_DIR
//     继续向下合并（上层文件遮蔽下层目录）；只有最上层(尚未见过目录)就
//     报 NOT_DIR 时，才说明这条路径整体是文件；
//   - `sawDir` 为真时即便合并结果为空也返回空列表 —— 空目录是合法结果，
//     报 missing 会让调用方以为路径不存在。
//
// **顺序 = 上层优先、层内保持数据源枚举顺序，绝不按名字排序**：调用方
// 把下标当 FILENO 写进存档（`_DROPFILE` → `es.SCENARIO.FILENO.GET` →
// `@1019`），排序会让同一个 FILENO 指向另一个剧本文件，读档直接跳错场景
// （参考 mount.rs `save00004` 的 `1019=136`）。
func (m *Mount) List(path LookupKey) ([]Entry, diag.Diag) {
	var merged []Entry
	seen := map[string]bool{}
	sawDir := false
	for i := len(m.layers) - 1; i >= 0; i-- {
		entries, d := m.layers[i].List(path)
		if d.Code != "" {
			if d.Code == diag.CodeVfsNotDir {
				if !sawDir {
					// 最高层在这个路径上是文件，下层目录被整体遮蔽。
					return nil, notDir(path, m.SourceName())
				}
				// 上层目录遮蔽下层同路径文件：忽略。
				continue
			}
			if !d.IsMissing() {
				return nil, d
			}
			continue
		}
		sawDir = true
		for _, e := range entries {
			if !seen[e.Name] {
				seen[e.Name] = true
				merged = append(merged, e)
			}
		}
	}
	if !sawDir {
		return nil, missing(path, m.SourceName())
	}
	if merged == nil {
		merged = []Entry{}
	}
	return merged, diag.Diag{}
}

func (m *Mount) SourceName() string { return "mount" }

// Close 关闭挂载栈里所有可关闭的源(释放 mmap)。
//
// mmap 不随 GC 结束:Android 上未 munmap 的大映射会一直占用地址空间,
// 而发行版封包是 GB 级的。会话必须在 Close 时调用。
func (m *Mount) Close() error {
	var firstErr error
	for _, s := range m.layers {
		if c, ok := s.(interface{ Close() error }); ok {
			if err := c.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	m.layers = nil
	return firstErr
}
