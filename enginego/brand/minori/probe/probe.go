// Package probe 是 Minori PAZ 目录的轻量识别规则。
//
// 它只读文件名，不解密、不解包：扫描器与品牌 Detect 都需要在打开几百 MB
// 封包之前回答“这是不是 Minori 作品”。真正的 PAZ 头、密钥方案和索引校验
// 属于 format/session 的 Open 阶段。
package probe

import (
	"os"
	"strings"
)

// DataDir 返回 Minori PAZ 作品的数据根。
//
// 判据来自发行版结构：根目录必须有 scr.paz（剧本包），并且至少还有两个
// .paz 资源包。单个 .paz 可能是别的引擎的附带文件；scr.paz + 资源包的组合
// 只属于 Minori。
func DataDir(directory string) (string, bool) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", false
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	if !Names(names) {
		return "", false
	}
	return directory, true
}

// Names 是 DataDir 的文件名部分，光盘镜像扫描也复用它。
func Names(names []string) bool {
	hasScript := false
	others := 0
	for _, name := range names {
		lower := strings.ToLower(name)
		if lower == "scr.paz" {
			hasScript = true
			continue
		}
		if strings.HasSuffix(lower, ".paz") {
			others++
		}
	}
	return hasScript && others >= 2
}
