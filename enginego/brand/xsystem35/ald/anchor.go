// 剧本识别与资源加载使用上游的 ALD 卷名约定。
package ald

import (
	"os"
	"strings"
)

// IsScenarioVolume 按文件名末尾的类型和卷号识别剧本卷。
func IsScenarioVolume(name string) bool {
	if strings.EqualFold(name, "adisk.ald") {
		return true
	}
	n := len(name)
	if n < 6 || !strings.EqualFold(name[n-4:], ".ald") {
		return false
	}
	volume := asciiUpper(name[n-5])
	return asciiUpper(name[n-6]) == 'S' && volume >= 'A' && volume <= 'Z'
}

// ScriptAnchor 返回书库显示用的剧本卷或资源清单名称。
func ScriptAnchor(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	scenario, manifest := "", ""
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.EqualFold(name, "xsystem35.gr") {
			manifest = name
		}
		if scenario == "" && IsScenarioVolume(name) {
			scenario = name
		}
	}
	if manifest != "" {
		return manifest
	}
	return scenario
}
