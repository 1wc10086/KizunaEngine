// AVG32 和 RealLive 都使用 Gameexe.ini / SEEN.TXT。库扫描只检查剧本的文件头，
// 确认格式后再由运行时打开封包。
package resource

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/avg32/ini"
	"kizuna/enginego/brand/avg32/nls"
)

type Layout struct {
	Root       string
	ConfigPath string
	ScriptPath string
	ScriptSize int64
	Packed     bool
	Encoding   nls.Nls
	Localized  bool
}

// ProbeLayout 只检查给定目录。files 可以来自库扫描已有的顶层清单。
func ProbeLayout(root string, files []string) (Layout, bool) {
	var candidates []string
	for _, name := range files {
		switch lower := strings.ToLower(name); {
		case lower == "gameexe.ini":
			candidates = append([]string{name}, candidates...)
		case strings.HasSuffix(lower, "_cn.ini"):
			candidates = append(candidates, name)
		}
	}
	for _, name := range candidates {
		layout := Layout{
			Root: root, ConfigPath: filepath.Join(root, name),
			Localized: strings.HasSuffix(strings.ToLower(name), "_cn.ini"),
		}
		data, err := os.ReadFile(layout.ConfigPath)
		if err != nil {
			continue
		}
		if layout.Localized {
			layout.Encoding = nls.DetectTranslation(data)
		}
		configText := strings.TrimPrefix(layout.Encoding.DecodeFileText(data), "\uFEFF")
		config := ini.Parse(configText, nil)
		if layout.Localized && !strings.Contains(strings.ToUpper(configText), "#SEEN_START") {
			continue
		}
		script := config.Directories["TXT"]
		type location struct{ dir, file string }
		var locations []location
		if script.Directory != "" {
			file := script.Archive
			if file == "" {
				file = "SEEN.TXT"
			}
			locations = append(locations, location{resolveDir(root, script.Directory), file})
			if !strings.EqualFold(file, "SEEN.TXT") {
				locations = append(locations, location{root, file})
			}
		}
		// 识别器也接受参考工程中的旧式 #FOLDNAME.TXT 路径声明。
		for _, line := range strings.Split(configText, "\n") {
			line = strings.TrimSpace(line)
			key, _, _ := strings.Cut(line, "=")
			if !strings.EqualFold(strings.TrimSpace(key), "#FOLDNAME.TXT") {
				continue
			}
			fields := strings.Split(line, "\"")
			if len(fields) >= 3 {
				file := "SEEN.TXT"
				if len(fields) >= 5 && fields[3] != "" {
					file = fields[3]
				}
				custom := []location{{resolveDir(root, fields[1]), file}, {root, file}}
				locations = append(custom, locations...)
			}
			break
		}
		// 某些安装器把配置和剧本解到同一层，即使原配置把剧本指向 DAT。
		locations = append(locations, location{resolveDir(root, "DAT"), "SEEN.TXT"}, location{root, "SEEN.TXT"})
		checked := make(map[location]bool, len(locations))
		for _, loc := range locations {
			if checked[loc] {
				continue
			}
			checked[loc] = true
			if path, size, packed := probeScenarios(loc.dir, loc.file); path != "" {
				layout.ScriptPath, layout.ScriptSize, layout.Packed = path, size, packed
				return layout, true
			}
		}
	}
	return Layout{}, false
}

func probeScenarios(dir, archiveName string) (path string, size int64, packed bool) {
	if archive, ok := FindCaseInsensitive(dir, archiveName); ok {
		if size, ok := hasMagic(archive, "PACL"); ok {
			return archive, size, true
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0, false
	}
	for _, entry := range entries {
		name := strings.ToUpper(entry.Name())
		if entry.IsDir() || !IsSceneName(name) {
			continue
		}
		candidate := filepath.Join(dir, entry.Name())
		if size, ok := hasMagic(candidate, "TPC32"); ok {
			return candidate, size, false
		}
	}
	return "", 0, false
}

// IsSceneName recognizes SEEN followed by the AVG32 three-digit scene number.
func IsSceneName(name string) bool {
	if len(name) != 11 || !strings.EqualFold(name[:4], "SEEN") || !strings.EqualFold(name[7:], ".TXT") {
		return false
	}
	for _, digit := range name[4:7] {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func hasMagic(path, magic string) (int64, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < int64(len(magic)) {
		return 0, false
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer file.Close()
	var header [5]byte
	_, err = io.ReadFull(file, header[:len(magic)])
	return info.Size(), err == nil && string(header[:len(magic)]) == magic
}
