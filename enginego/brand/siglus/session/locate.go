package session

import (
	"os"
	"path/filepath"

	"kizuna/enginego/brand/siglus/resource"
)

func FindScenePck(root string) (string, bool) {
	scene, _ := resource.GameFiles(root)
	return scene, scene != ""
}

func FindGameexe(root string) (string, bool) {
	_, config := resource.GameFiles(root)
	return config, config != ""
}

// FindSiglusGameDir 把任意传入目录解析到真正的游戏数据目录（exe 目录）。
//
// 背景：库扫描存的是外层目录（发行包根），播放时传进来的也是外层目录，
// 而真正的 Scene.pck/Gameexe.dat 可能在深层子目录里（如安装包的
// setupdata/gamedata 下，Any other brand 经其各自 resolver 处理同类布局）。
// 规则：
//   - root 本身合格（含 Select.ini append 布局）→ 原样返回，语义不变；
//   - 否则 BFS 向下（≤4 层、≤2048 个目录）找第一个同时含
//     Scene.pck + Gameexe 的最浅目录（目录序确定，结果可复现）。
//
// 只认“两文件齐全”是因为补丁包残片（只有 Scene.pck）可能出现在任意子层，
// 浅层取第一个能避免误命中。深度 4 覆盖 setupdata/gamedata 这类两级嵌套
// 并留余量；上限防止在共享存储大目录（如整个 Download）上无界扫描。
func FindSiglusGameDir(root string) (string, bool) {
	if root == "" {
		return "", false
	}
	if IsSiglusDirectory(root) {
		return root, true
	}
	type queueItem struct {
		dir   string
		depth int
	}
	queue := []queueItem{{root, 0}}
	visited := 0
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		if item.depth >= 4 {
			continue
		}
		entries, err := os.ReadDir(item.dir)
		if err != nil {
			continue
		}
		var subdirs []string
		for _, e := range entries {
			if e.IsDir() {
				subdirs = append(subdirs, filepath.Join(item.dir, e.Name()))
			}
		}
		for _, sub := range subdirs {
			visited++
			if visited > 2048 {
				return "", false
			}
			if IsSiglusDirectory(sub) {
				return sub, true
			}
			queue = append(queue, queueItem{sub, item.depth + 1})
		}
	}
	return "", false
}

func IsSiglusDirectory(root string) bool {
	scene, config := resource.GameFiles(root)
	return scene != "" && config != ""
}
