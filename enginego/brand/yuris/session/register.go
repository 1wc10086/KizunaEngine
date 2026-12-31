// 品牌注册：capability 层按 Brand 接口发现本引擎，drivers.go 的 blank
// import 是唯一接线点。
//
// Detect 和 Open 共用包发现规则；Detect 只检查命令表，不递归索引散盘资产。
package session

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
	"kizuna/enginego/core"
)

type brand struct{}

func init() {
	core.Register(brand{})
}

func (brand) ID() string { return "yuris" }

func (brand) Name() string { return "YU-RIS" }

func (brand) Detect(dir string) bool { return detect(dir) }

func (brand) New() core.Engine { return New() }

func detect(root string) bool {
	if root == "" {
		return false
	}
	seen := make(map[string]bool)
	for _, directory := range descend(root, 3) {
		if ysbin := core.FindChildDirectory(directory, "ysbin"); ysbin != "" {
			if core.FileExists(filepath.Join(ysbin, "ysc.ybn")) {
				return true
			}
			if names, err := core.ListFilesTop(ysbin); err == nil {
				for _, name := range names {
					if strings.EqualFold(name, "ysc.ybn") && core.FileExists(filepath.Join(ysbin, name)) {
						return true
					}
				}
			}
		}
		for _, path := range planDataRoot(directory).packs {
			if seen[path] {
				continue
			}
			seen[path] = true
			src, d := vfs.OpenYpfSource(path, format.CodecCp932)
			if d.Code != "" {
				continue
			}
			found := hasYsc(src)
			_ = src.Close() // Detection must not retain the pack's mmap.
			if found {
				return true
			}
		}
	}
	return false
}

// hasYsc 报告数据源是否含 ysbin/ysc.ybn。
func hasYsc(src vfs.DataSource) bool {
	key, d := vfs.NewLookupKey([]byte("ysbin/ysc.ybn"), format.CodecCp932)
	if d.Code != "" {
		return false
	}
	return src.Exists(key)
}

func descend(root string, maxDepth int) []string {
	var out []string
	type entry struct {
		path  string
		depth int
	}
	queue := []entry{{path: root, depth: 0}}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		info, err := os.Stat(current.path)
		if err != nil || !info.IsDir() {
			continue
		}
		out = append(out, current.path)
		if current.depth >= maxDepth {
			continue
		}
		children, err := os.ReadDir(current.path)
		if err != nil {
			continue
		}
		var names []string
		for _, child := range children {
			if child.IsDir() {
				names = append(names, child.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			queue = append(queue, entry{path: filepath.Join(current.path, name), depth: current.depth + 1})
		}
	}
	return out
}
