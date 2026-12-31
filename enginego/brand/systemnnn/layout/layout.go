// Package layout 识别 SystemNNN 的安装目录结构。
//
// SystemNNN 的数据根有一个稳定的排他锚点：spt/sys.spt（控制脚本）。
// 图像归档（dwq/*.gtb + *.gpk）、配置（init/*.xtx）都相对这个根定位，
// 所以库扫描、品牌 Detect 与 GameAssets 必须共用同一套判定，避免
// “库里显示了游戏，打开时却找不到 spt 目录”。
package layout

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/core"
)

// MaxProbeDepth 限制向上层目录猜测数据根的深度。
//
// 用户在设置里可能选中“游戏库/作品名/”也可能选中“游戏库/”，只需要
// 再往下找几层；更深的多半是解包工具的中间目录，继续遍历只会把
// FUSE 上的大目录读一遍。
const MaxProbeDepth = 3

// ScriptDir 返回 root 下的 spt 目录（大小写不敏感）；没有则返回空串。
func ScriptDir(root string) string {
	if root == "" || !core.DirExists(root) {
		return ""
	}
	return core.FindChildDirectory(root, "spt")
}

// EntryScript 返回控制脚本 spt/sys.spt 的实际路径；不存在返回空串。
//
// 文件名在 Windows 上大小写不敏感，CP932 环境里常见 SYS.SPT，因此
// 不能直接拼接后 Stat，必须按目录清单做大小写折叠匹配。
func EntryScript(root string) string {
	dir := ScriptDir(root)
	if dir == "" {
		return ""
	}
	names, err := core.ListFilesTop(dir)
	if err != nil {
		return ""
	}
	for _, name := range names {
		if strings.EqualFold(name, "sys.spt") && core.FileExists(filepath.Join(dir, name)) {
			return filepath.Join(dir, name)
		}
	}
	return ""
}

// IsDataRoot 报告 root 是否是一个可直接打开的 SystemNNN 数据根。
func IsDataRoot(root string) bool { return EntryScript(root) != "" }

// FindDataRoot 在 root 及其下最多 MaxProbeDepth 层目录里寻找数据根。
//
// 返回最浅的命中（同层按路径排序），保证同一份安装每次扫描得到
// 同一个结果；找到即停止，不枚举剩余子树。
func FindDataRoot(root string) (string, bool) {
	if root == "" || !core.DirExists(root) {
		return "", false
	}
	type pending struct {
		path  string
		depth int
	}
	// 库扫描会对每个目录调用本函数；没有命中锚点时，深度 3 的整棵树可能是
	// 上千个目录。预算保证最坏情况仍有界，真正的游戏根总能在预算内命中
	// （spt/sys.spt 通常在根或一级子目录）。
	const visitBudget = 128
	visited := 0
	queue := []pending{{root, 0}}
	for len(queue) > 0 && visited < visitBudget {
		current := queue[0]
		queue = queue[1:]
		visited++
		if IsDataRoot(current.path) {
			return current.path, true
		}
		if current.depth >= MaxProbeDepth {
			continue
		}
		entries, err := os.ReadDir(current.path)
		if err != nil {
			continue
		}
		var children []string
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			switch strings.ToLower(entry.Name()) {
			// 这些目录只可能放大搜索成本，不会藏着另一个数据根。
			case "sav", "save", "movie", "thumb", "manual", "spt", "dwq":
				continue
			}
			children = append(children, entry.Name())
		}
		sort.Strings(children)
		for _, name := range children {
			queue = append(queue, pending{filepath.Join(current.path, name), current.depth + 1})
		}
	}
	return "", false
}
