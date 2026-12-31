package vfs

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// DirSkip 是构造期被跳过的条目（不可编码名 / 符号链接）。
type DirSkip struct {
	Path   string
	Reason string
}

// DirSource 是散盘目录数据源。
//
// 只在构造时走一遍目录，把归一键映射到真实路径；此后 Open 直接按映射读文件。
// List 由共用的 DirTree 派生，因此与 YpfSource 的结果可比。
//
// 非 ASCII 文件名：归一键是 CP932/GBK 字节，而 os 只给 Unicode。非 ASCII
// 组件经码表 encode 回配置编解码器的字节键。编码表对全表满足 decode∘encode
// 恒等，Windows 引擎按 Unicode 名访问散盘文件，折回即恢复其字节路径语义。
// 名字里有该编码不可映射字符的组件无法折回，被跳过并计数留痕。
type DirSource struct {
	root    string
	codec   format.Codec
	files   map[string]string // 归一键 → 真实路径
	tree    *DirTree
	skipped []DirSkip
}

// OpenDirSource 打开一个目录作为挂载根。目录必须存在。
func OpenDirSource(root string, codec format.Codec) (*DirSource, diag.Diag) {
	meta, err := os.Lstat(root)
	if err != nil {
		return nil, ioDiag(root, err)
	}
	if !meta.IsDir() {
		return nil, diag.AtData(diag.Fatal(diag.CodeVfsIO, diag.BoundaryData), root, 0,
			"DirSource root is not a directory")
	}
	s := &DirSource{root: root, codec: codec, files: map[string]string{}, tree: NewDirTree()}
	if d := s.walk(root); d.Code != "" {
		return nil, d
	}
	return s, diag.Diag{}
}

// Codec 返回该源的编解码器。
func (s *DirSource) Codec() format.Codec { return s.codec }

// Root 返回根路径。
func (s *DirSource) Root() string { return s.root }

// Skipped 返回构造期跳过的条目。
func (s *DirSource) Skipped() []DirSkip { return s.skipped }

// SkippedCount 是跳过条目数。
func (s *DirSource) SkippedCount() int { return len(s.skipped) }

// FileCount 是已建立索引的普通文件数。
func (s *DirSource) FileCount() int { return len(s.files) }

func (s *DirSource) walk(dir string) diag.Diag {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ioDiag(dir, err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		meta, err := os.Lstat(path)
		if err != nil {
			return ioDiag(path, err)
		}
		rel, err := filepath.Rel(s.root, path)
		if err != nil {
			return diag.AtData(diag.Fatal(diag.CodeVfsIO, diag.BoundaryData), path, 0,
				"walked path escaped the DirSource root")
		}
		rawKey, skip := s.relativeKey(rel)
		if skip != nil {
			s.skipped = append(s.skipped, *skip)
			continue
		}
		if meta.Mode()&os.ModeSymlink != 0 {
			s.skipped = append(s.skipped, DirSkip{Path: rel, Reason: "symlink"})
			continue
		}
		if meta.IsDir() {
			key, d := NewLookupKey(rawKey, s.codec)
			if d.Code != "" {
				return d
			}
			if d := s.tree.InsertDir(key); d.Code != "" {
				return d
			}
			if d := s.walk(path); d.Code != "" {
				return d
			}
			continue
		}
		if meta.Mode().IsRegular() {
			key, d := NewLookupKey(rawKey, s.codec)
			if d.Code != "" {
				return d
			}
			if d := s.tree.InsertFile(key, meta.Size()); d.Code != "" {
				return d
			}
			s.files[keyOf(key)] = path
			continue
		}
		s.skipped = append(s.skipped, DirSkip{Path: rel, Reason: "not_a_regular_file"})
	}
	return diag.Diag{}
}

// relativeKey 把相对路径转成原始字节键；不可编码名返回跳过原因。
//
// 非 UTF-8 名与参考 `non_utf8_name` 同一口径：`std::fs` 只给 Unicode，名字
// 本身不是合法 Unicode 时无从 encode，先按该原因跳过；随后才尝试码表折回
// （不可映射字符 = `unencodable_name`）。两种原因分开保留，调用方按计数审计
// 时能区分"文件系统给的就不是 Unicode"与"码表没有这个字符"。
func (s *DirSource) relativeKey(rel string) ([]byte, *DirSkip) {
	var bytes []byte
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		var encoded []byte
		if isASCII(part) {
			encoded = []byte(part)
		} else {
			if !utf8.ValidString(part) {
				return nil, &DirSkip{Path: rel, Reason: "non_utf8_name"}
			}
			out, d := s.codec.Encode(part)
			if d.Code != "" {
				return nil, &DirSkip{Path: rel, Reason: "unencodable_name"}
			}
			encoded = out
		}
		if len(bytes) > 0 {
			bytes = append(bytes, '/')
		}
		bytes = append(bytes, encoded...)
	}
	if len(bytes) == 0 {
		return nil, &DirSkip{Path: rel, Reason: "non_normal_component"}
	}
	return bytes, nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func (s *DirSource) Open(path LookupKey) ([]byte, diag.Diag) {
	real, ok := s.files[keyOf(path)]
	if !ok {
		return nil, missing(path, s.SourceName())
	}
	data, err := os.ReadFile(real)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, missing(path, s.SourceName())
		}
		return nil, ioDiag(real, err)
	}
	return data, diag.Diag{}
}

func (s *DirSource) OpenPrefix(path LookupKey, max int) ([]byte, diag.Diag) {
	real, ok := s.files[keyOf(path)]
	if !ok {
		return nil, missing(path, s.SourceName())
	}
	f, err := os.Open(real)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, missing(path, s.SourceName())
		}
		return nil, ioDiag(real, err)
	}
	defer f.Close()
	// 头部探测只需要几十字节到几 KB；散盘的 CG 或视频不必整份读进来。
	data, err := io.ReadAll(io.LimitReader(f, int64(max)))
	if err != nil {
		return nil, ioDiag(real, err)
	}
	return data, diag.Diag{}
}

func (s *DirSource) Exists(path LookupKey) bool {
	_, ok := s.files[keyOf(path)]
	return ok
}

func (s *DirSource) List(path LookupKey) ([]Entry, diag.Diag) {
	return s.tree.List(path, s.SourceName())
}

func (s *DirSource) SourceName() string { return "dir" }

func ioDiag(path string, err error) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeVfsIO, diag.BoundaryData), path, 0, "%v", err)
}
