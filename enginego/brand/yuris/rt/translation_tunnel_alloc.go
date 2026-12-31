package rt

// 隧道码分配与源字节对扫描（对应 yu-engine/src/translation.rs 的
// `collect_source_pairs` / `allocate_tunnel`）。

import (
	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// validCP932Pair 判定标准 CP932 双字节对。
func validCP932Pair(lead, trail byte) bool {
	leadOK := lead >= 0x81 && lead <= 0x9F || lead >= 0xE0 && lead <= 0xFC
	trailOK := trail >= 0x40 && trail <= 0x7E || trail >= 0x80 && trail <= 0xFC
	return leadOK && trailOK
}

// collectPairs 把字节里所有实际出现的 CP932 双字节对收进 used。
//
// 按相邻字节滑动（比按 codec 步进更保守），目的是让隧道码永不覆盖源码中
// 已经存在的字节对。
func collectPairs(bytes []byte, used map[[2]byte]bool) {
	for i := 0; i+1 < len(bytes); i++ {
		if validCP932Pair(bytes[i], bytes[i+1]) {
			used[[2]byte{bytes[i], bytes[i+1]}] = true
		}
	}
}

// collectSourcePairs 从源数据收集所有实际出现的 CP932 双字节对。
//
// 覆盖：全部脚本体窗口载荷、`ysv` 字符串初值、外置剧本文件。
func collectSourcePairs(source, aux vfs.DataSource, key [4]byte) (map[[2]byte]bool, diag.Diag) {
	used := map[[2]byte]bool{}
	if source == nil {
		return used, diag.Diag{}
	}
	tables, d := LoadTablesWithAux(source, aux, key)
	if d.Code != "" {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeTableIncomplete, diag.BoundaryTable),
			"翻译隧道扫描:装载表失败 %s", d.Error())
	}
	ids := make([]uint32, 0, len(tables.Boot.Scripts.Entries))
	for _, entry := range tables.Boot.Scripts.Entries {
		if entry.VarCount != 0xFFFFFFFF && entry.LabelCount != 0xFFFFFFFF {
			ids = append(ids, entry.Index)
		}
	}
	for _, scriptID := range ids {
		script, sd := tables.LoadScript(source, scriptID)
		if sd.Code != "" {
			return nil, diag.WithDetail(diag.Fatal(diag.CodeTableIncomplete, diag.BoundaryTable),
				"翻译隧道扫描:装载脚本 %d 失败 %s", scriptID, sd.Error())
		}
		for i := range script.Windows {
			if payload := script.WindowPayload(&script.Windows[i]); payload != nil {
				collectPairs(payload, used)
			}
		}
		// 扫描完成后立刻释放：隧道分配只在启动期读一遍，没有运行态消费者。
		// 70k 行作品的全部 ScriptFile 常驻会白占数十到数百 MB。
		delete(tables.Scripts, scriptID)
	}
	for i := range tables.Boot.Vars.Records {
		if bytes := tables.Boot.Vars.Records[i].StrInitBytes(); bytes != nil {
			collectPairs(bytes, used)
		}
	}
	if d := collectScenarioPairs(source, used); d.Code != "" {
		return nil, d
	}
	return used, diag.Diag{}
}

// collectScenarioPairs 扫描外置剧本目录（`scenario` / `*_scenario`，深度 ≤ 3）。
//
// 「目录不存在」是良性的（多数作品没有 5xx 剧本）；但已经枚举到的文件若
// 读取失败或超过 `scenarioScanMaxBytes`，按参考的读错语义显式拒绝整份译文，
// 而不是按任意大小分配内存。
func collectScenarioPairs(source vfs.DataSource, used map[[2]byte]bool) diag.Diag {
	for _, dir := range findScenarioDirs(source, nil, 0) {
		for _, file := range walkScenarioFiles(source, dir, 0) {
			key, d := vfs.NewLookupKey(file.path, format.CodecCp932)
			if d.Code != "" {
				continue
			}
			// 先按数据源报告的 **真实** 大小拒绝，再决定是否整读：
			// Entry.Size 对封包是解压后大小、对散盘是文件大小。
			if file.size > scenarioScanMaxBytes {
				return diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryData),
					"翻译隧道扫描:剧本 %s 大小 %d 超过上限 %d 字节",
					string(file.path), file.size, scenarioScanMaxBytes)
			}
			data, d := source.Open(key)
			if d.Code != "" {
				return diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
					"翻译隧道扫描:读剧本 %s 失败 %s", string(file.path), d.Error())
			}
			if len(data) > scenarioScanMaxBytes {
				return diag.WithDetail(diag.Fatal(diag.CodeLimit, diag.BoundaryData),
					"翻译隧道扫描:剧本 %s 实际大小超过上限 %d 字节",
					string(file.path), scenarioScanMaxBytes)
			}
			collectPairs(data, used)
		}
	}
	return diag.Diag{}
}

// scenarioScanMaxBytes 是单份外置剧本的扫描上限。
//
// 隧道分配需要「源码里实际出现过的字节对」全集，但剧本正文是纯文本 DSL，
// 单个文件远超此值只可能是损坏/误放；此时拒绝整份翻译而不是按任意大小分配
// （译文装载的其余部分都已有显式上限）。
const scenarioScanMaxBytes = 64 << 20

// findScenarioDirs 递归找 `scenario` / `*_scenario` 目录（深度 ≤ 3）。
func findScenarioDirs(source vfs.DataSource, dirBytes []byte, depth int) [][]byte {
	if depth > 3 || source == nil {
		return nil
	}
	var key vfs.LookupKey
	if len(dirBytes) == 0 {
		key = vfs.Root()
	} else {
		k, d := vfs.NewLookupKey(dirBytes, format.CodecCp932)
		if d.Code != "" {
			return nil
		}
		key = k
	}
	entries, d := source.List(key)
	if d.Code != "" {
		return nil
	}
	var out [][]byte
	for _, entry := range entries {
		if entry.Kind != vfs.EntryDir {
			continue
		}
		name := entry.Name
		child := append([]byte(nil), dirBytes...)
		if len(child) != 0 {
			child = append(child, '/')
		}
		child = append(child, name...)
		// 上次导出的目录（含 manifest.json）不是源数据。
		if marker, d := vfs.NewLookupKey(append(append([]byte(nil), child...), []byte("/manifest.json")...), format.CodecCp932); d.Code == "" {
			if source.Exists(marker) {
				continue
			}
		}
		if isScenarioDirName(name) {
			out = append(out, child)
		} else {
			out = append(out, findScenarioDirs(source, child, depth+1)...)
		}
	}
	return out
}

func isScenarioDirName(name string) bool {
	lower := lowerASCII(name)
	if lower == "scenario" {
		return true
	}
	const suffix = "_scenario"
	return len(lower) >= len(suffix) && lower[len(lower)-len(suffix):] == suffix
}

// scenarioFile 是扫描目标的路径与数据源报告的大小。
type scenarioFile struct {
	path []byte
	size int64
}

// walkScenarioFiles 递归收集目录下的 `.txt` 文件（相对路径 + 大小，深度 ≤ 3）。
func walkScenarioFiles(source vfs.DataSource, dirBytes []byte, depth int) []scenarioFile {
	if depth > 3 || source == nil {
		return nil
	}
	key, d := vfs.NewLookupKey(dirBytes, format.CodecCp932)
	if d.Code != "" {
		return nil
	}
	entries, d := source.List(key)
	if d.Code != "" {
		return nil
	}
	var out []scenarioFile
	for _, entry := range entries {
		child := append(append([]byte(nil), dirBytes...), '/')
		child = append(child, entry.Name...)
		switch entry.Kind {
		case vfs.EntryDir:
			out = append(out, walkScenarioFiles(source, child, depth+1)...)
		case vfs.EntryFile:
			if len(child) >= 4 && lowerASCII(string(child[len(child)-4:])) == ".txt" {
				out = append(out, scenarioFile{path: child, size: entry.Size})
			}
		}
	}
	return out
}

func lowerASCII(s string) string {
	raw := []byte(s)
	for i, b := range raw {
		if b >= 'A' && b <= 'Z' {
			raw[i] = b - 'A' + 'a'
		}
	}
	return string(raw)
}

// allocateTunnel 为 chars 分配隧道码；返回新分配对与字符→码对映射。
func allocateTunnel(
	chars []rune,
	base *format.TunnelTable,
	sourcePairs map[[2]byte]bool,
) ([][2]byte, map[rune][2]byte, diag.Diag) {
	used := make(map[[2]byte]bool, len(sourcePairs)+256)
	for pair := range sourcePairs {
		used[pair] = true
	}
	if base != nil {
		for _, pair := range base.Pairs() {
			used[[2]byte{pair.Lead, pair.Trail}] = true
		}
	}
	mapping := make(map[rune][2]byte, len(chars))
	var allocated [][2]byte
	next := 0
	for _, ch := range chars {
		if base != nil {
			if pair, ok := base.EncodeChar(ch); ok {
				mapping[ch] = pair
				continue
			}
		}
		var chosen [2]byte
		haveChosen := false
		for next <= 200000 {
			lead, trail := format.IdxToCodePoint(next)
			next++
			if !validTunnelPair(lead, trail) || used[[2]byte{lead, trail}] {
				continue
			}
			chosen = [2]byte{lead, trail}
			haveChosen = true
			break
		}
		if !haveChosen {
			return nil, nil, diag.WithDetail(diag.Fatal(diag.CodeCodecInvalid, diag.BoundaryFormat),
				"隧道码空间不足:字符 U+%04X (%q) 无可用 CP932 双字节对", ch, ch)
		}
		used[chosen] = true
		mapping[ch] = chosen
		allocated = append(allocated, chosen)
	}
	return allocated, mapping, diag.Diag{}
}

// validTunnelPair 判定隧道码空间：CP932 前导 + 低位尾字节（官方
// `idx_to_code_point` 的取值域），也接受标准 CP932 双字节对。
func validTunnelPair(lead, trail byte) bool {
	leadOK := lead >= 0x81 && lead <= 0x9F || lead >= 0xE0 && lead <= 0xFC
	if !leadOK {
		return false
	}
	standard := trail >= 0x40 && trail <= 0x7E || trail >= 0x80 && trail <= 0xFC
	low := trail >= 0x01 && trail <= 0x3F
	switch trail {
	case 0x09, 0x0A, 0x0D, 0x20, 0x2C:
		low = false
	}
	return standard || low
}
