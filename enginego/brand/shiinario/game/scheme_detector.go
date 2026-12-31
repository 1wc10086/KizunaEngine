package game

import (
	"bytes"
	"os"
	"sort"
)

// SchemeDetector 的采样上限（与 native/src/game/SchemeDetector.cpp 相同）：
// 每个归档最多试 3 个已知文件头的条目，一次探测最多试 6 个文件。
const (
	detectFilesPerArchive = 3
	detectFilesInAll      = 6
)

// SchemeCandidate 是一个“把样本全部解对”的候选方案。
// Right/Tried 是解对的样本数与试过的样本数；DetectSchemes 返回时 Right==Tried。
type SchemeCandidate struct {
	Name  string
	Right int
	Tried int
}

// DetectSchemes 对 folder 里的 .WAR 逐个尝试 schemes 中的解密方案。
//
// 背景（SchemeDetector.h）：归档索引本身不依赖整把游戏密钥（ShiinaImage 才是），
// 所以“能打开归档”几乎不能证明方案正确；必须看解出来的文件头是否仍是指纹。
// 本函数只在扩展名对应已知文件头时采样：
//   - .s25 -> "S25\0"
//   - .ogg -> "OggS"
//   - .wav -> "RIFF"
//
// 选择顺序：
//  1. 按文件大小升序排列 .WAR（小归档的索引解码更快，稳定排序保留原顺序）；
//  2. 每个方案按归档顺序试，每个归档最多 3 个已知头文件，全局最多 6 个；
//  3. 一旦某个样本解错（读失败或头不匹配）立即淘汰该方案；
//  4. 试过至少 1 个且全部正确才算候选；
//  5. 结果按 Tried 降序、方案名折叠升序稳定排序。
//
// schemes 的顺序由调用方给出（通常是 FormatManager.KnownSchemes()），本包不持有
// 方案注册表；这样 WARC 适配器可以自由决定“方案名”的类型和来源。
func DetectSchemes(folder string, schemes []string, opener ArchiveOpener) []SchemeCandidate {
	if opener == nil || !isDirectory(folder) {
		return nil
	}
	paths := warPathsBySize(folder)
	if len(paths) == 0 {
		return nil
	}
	results := make([]SchemeCandidate, 0, len(schemes))
	for _, scheme := range schemes {
		if candidate, ok := tryScheme(scheme, paths, opener); ok {
			results = append(results, candidate)
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Tried != results[j].Tried {
			return results[i].Tried > results[j].Tried
		}
		return LessFold(results[i].Name, results[j].Name)
	})
	return results
}

// warPathsBySize 返回 folder 里全部 .WAR 的完整路径，按文件大小升序
//（同-size 保留折叠名序）。小归档的索引解码更快，所以探测与“找任意可用归档”
// 都先试它们；.Stat 失败或目录项被跳过。
func warPathsBySize(folder string) []string {
	if !isDirectory(folder) {
		return nil
	}
	names := warFileNames(folder)
	stableSortFold(names)
	var sized []struct {
		size int64
		path string
	}
	for _, name := range names {
		path := combinePath(folder, name)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		sized = append(sized, struct {
			size int64
			path string
		}{info.Size(), path})
	}
	sort.SliceStable(sized, func(i, j int) bool { return sized[i].size < sized[j].size })
	paths := make([]string, 0, len(sized))
	for _, item := range sized {
		paths = append(paths, item.path)
	}
	return paths
}

// SchemeValidatesSmallestArchive 廉价验证一个可信方案（exe/GameMap 映射）：
// 用它打开 folder 里最小的 .WAR，解第一个带已知文件头（.s25/.ogg/.wav）的
// 条目并核对魔数。只读一个条目——错方案解出的是随机字节，四字节魔数偶合
// 概率可忽略，而全量探测要对每个方案重复采样。
//
// 返回值 (valid, conclusive)：
//   - (true, true)：首个样本魔数正确，可信方案成立；
//   - (false, true)：打不开最小归档，或首个样本解错——可信方案被推翻，
//     调用方应回落到 DetectSchemes 的全量顺序（它还能试其它归档）；
//   - (false, false)：最小归档里没有可采样条目，无从证伪，调用方应保留
//     可信方案（保持原生的 exe 映射优先），而不是为此去全量探测。
func SchemeValidatesSmallestArchive(folder, scheme string, opener ArchiveOpener) (valid, conclusive bool) {
	if opener == nil {
		return false, false
	}
	paths := warPathsBySize(folder)
	if len(paths) == 0 {
		return false, false
	}
	archive, err := opener.OpenArchive(paths[0], scheme)
	if err != nil || archive == nil {
		return false, true
	}
	if closer, ok := archive.(ArchiveCloser); ok {
		defer closer.Close()
	}
	for _, entry := range archive.Entries() {
		start, ok := knownStart(entry.Name())
		if !ok {
			continue
		}
		data, err := archive.ReadEntry(entry)
		if err == nil && bytes.HasPrefix(data, start) {
			return true, true
		}
		return false, true
	}
	return false, false
}

func tryScheme(scheme string, paths []string, opener ArchiveOpener) (SchemeCandidate, bool) {
	right, tried := 0, 0
	for _, path := range paths {
		if tried >= detectFilesInAll {
			break
		}
		archive, err := opener.OpenArchive(path, scheme)
		if err != nil || archive == nil {
			continue
		}
		here := 0
		for _, entry := range archive.Entries() {
			start, ok := knownStart(entry.Name())
			if !ok {
				continue
			}
			tried++
			if data, err := archive.ReadEntry(entry); err == nil && len(data) >= len(start) && bytes.HasPrefix(data, start) {
				right++
			}
			here++
			if here >= detectFilesPerArchive {
				break
			}
		}
		// 探测归档只采样、用完即关：全量探测要对逾百个方案重复打开同一批
		// WAR，不关会把文件句柄打到 EMFILE（原生靠对象析构关闭）。
		if closer, ok := archive.(ArchiveCloser); ok {
			_ = closer.Close()
		}
		// 这个归档里已经出现了错的样本：该方案不可能“全对”，立即淘汰。
		if right < tried {
			return SchemeCandidate{}, false
		}
	}
	if tried > 0 && right == tried {
		return SchemeCandidate{Name: scheme, Right: right, Tried: tried}, true
	}
	return SchemeCandidate{}, false
}

// knownStart 返回该文件名“解码后应有的开头字节”。
// 没有这种稳定指纹的扩展名不参与采样（例如图片/脚本可能是加密或纯文本）。
func knownStart(name string) ([]byte, bool) {
	switch {
	case EqualFold(dataExtension(name), ".s25"):
		return []byte("S25\x00"), true
	case EqualFold(dataExtension(name), ".ogg"):
		return []byte("OggS"), true
	case EqualFold(dataExtension(name), ".wav"):
		return []byte("RIFF"), true
	default:
		return nil, false
	}
}
