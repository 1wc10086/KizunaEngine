package game

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FoldCase 复刻 OpenShiina Text::FoldCase，而不是 strings.ToLower/unicode 全量折叠。
//
// 原因见 native/src/text/Text.cpp：游戏脚本和归档里的名字实际只用 ASCII 与全角拉丁
// 字母（U+FF41–U+FF5A）。原生实现只把这两类转成大写：
//   - ASCII 'a'..'z' -> 'A'..'Z'
//   - UTF-8 EF BD 81..9A（全角 a..z）-> EF BC A1..BA（全角 A..Z）
//
// 不折叠希腊/西里尔字母是刻意的：用 Unicode 全量折叠会让某些日语环境下的文件名
// 命中规则与原版不同，从而改变“同名不同 case”的候选选择。
func FoldCase(text string) string {
	out := []byte(text)
	for i := 0; i < len(out); i++ {
		c := out[i]
		switch {
		case c >= 'a' && c <= 'z':
			out[i] = c - ('a' - 'A')
		case c == 0xEF && i+2 < len(out) && out[i+1] == 0xBD:
			t := out[i+2]
			if t >= 0x81 && t <= 0x9A {
				// EF BD 81 = U+FF41；EF BC A1 = U+FF21。
				out[i+1] = 0xBC
				out[i+2] = t + 0x20
			}
			i += 2
		}
	}
	return string(out)
}

// EqualFold 对应 Text::EqualsIgnoreCase：先比较长度，再比较折叠后的字节。
// 长度检查能避免对明显不同的串做分配。
func EqualFold(a, b string) bool {
	return len(a) == len(b) && FoldCase(a) == FoldCase(b)
}

// LessFold 对应 Text::LessIgnoreCase：按折叠后的字节序比较。
func LessFold(a, b string) bool {
	return FoldCase(a) < FoldCase(b)
}

// trimWhitespace 对应 GameData.cpp 的 Trim（包含 \v、\f）。
func trimWhitespace(text string) string {
	return strings.Trim(text, " \t\r\n\v\f")
}

// dataFileName 对应 Path.GetFileName：最后一个 '\' 或 '/' 之后的段。
func dataFileName(path string) string {
	if at := strings.LastIndexAny(path, "\\/"); at >= 0 {
		return path[at+1:]
	}
	return path
}

// dataExtension 对应 Path.GetExtension：文件名最后一个 '.' 起（没有或 '.' 在末尾则为空）。
func dataExtension(path string) string {
	name := dataFileName(path)
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 || dot == len(name)-1 {
		return ""
	}
	return name[dot:]
}

// dataStem 对应 Path.GetFileNameWithoutExtension：先 Trim，再取文件名，再去掉最后一个 '.' 之后。
//
// 注意与 dataExtension 的差别：这里 "foo." 的词干是 "foo"，不因 '.' 在末尾而返回整个名字。
func dataStem(path string) string {
	name := dataFileName(trimWhitespace(path))
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return name
	}
	return name[:dot]
}

// pathParts 对应 GameData.cpp 的 Parts：按 '\' 或 '/' 切分，忽略空段。
//
// 空段会被忽略，所以 "/a//b" 与 "a/b" 等价；"."、".." 和带 ':' 的段在解析时被拒绝。
func pathParts(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == '\\' || r == '/' })
}

// stableSortFold 对应 Sorted：按不受大小写影响的顺序稳定排序。
func stableSortFold(names []string) []string {
	sort.SliceStable(names, func(i, j int) bool { return LessFold(names[i], names[j]) })
	return names
}

// combinePath 用 filepath.Join 拼路径。这里刻意不手写 "folder + 分隔符 + name"：
// Android/Linux 下统一用 '/'，且 Join 会清理多余分隔符；调用前 path 已经被拆成单段，
// 因此不会发生 Windows 路径语义丢失。
func combinePath(folder, name string) string {
	return filepath.Join(folder, name)
}

// isFile / isDirectory 是 os.Stat 的薄封装：权限错误与不存在都视为 false，与原生
// Files::IsFile / IsDirectory 的“探测式”语义一致。
func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// ResolvePath 按 Windows 的方式解析 folder 下的相对路径 path。
//
// 规则（与 GameData::ResolvePath 一致）：
//   - 遇到 "."、".." 或任意含 ':' 的段立即判为越界/不可解析（拒绝盘符、ADS、上级目录）；
//   - 每一段先按原样精确探测：最后一段要求是文件，中间段要求是目录；
//   - 精确探测失败后，再扫描当前目录的直接子项，用 FoldCase 做大小写不敏感匹配；
//   - 全部段都必须存在，且 path 至少有一段，否则返回 false。
//
// 这样既能在大小写不敏感的 Windows 目录上工作，也能在大小写敏感的 Android 上
// 匹配脚本里大小写随意的写法。
func ResolvePath(folder, path string) (string, bool) {
	current := folder
	parts := pathParts(path)
	for i, part := range parts {
		if part == "." || part == ".." || strings.IndexByte(part, ':') >= 0 {
			return "", false
		}
		exact := combinePath(current, part)
		last := i == len(parts)-1
		if last && isFile(exact) {
			current = exact
			continue
		}
		if !last && isDirectory(exact) {
			current = exact
			continue
		}
		if !isDirectory(current) {
			return "", false
		}
		match := ""
		if last {
			match = findChildFold(current, part, false)
		} else {
			match = findChildFold(current, part, true)
		}
		if match == "" {
			return "", false
		}
		current = match
	}
	if len(parts) == 0 {
		return "", false
	}
	return current, true
}

// findChildFold 在当前目录的直接子项里找名字折叠后等于 part 的项。
// wantDirectory=true 只接受目录，false 只接受普通文件。
func findChildFold(folder, part string, wantDirectory bool) string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return ""
	}
	key := FoldCase(part)
	for _, entry := range entries {
		if entry.IsDir() != wantDirectory {
			continue
		}
		if FoldCase(entry.Name()) == key {
			return combinePath(folder, entry.Name())
		}
	}
	return ""
}
