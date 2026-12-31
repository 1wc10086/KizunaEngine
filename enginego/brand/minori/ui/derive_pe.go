package ui

// 本文件移植 crates/engine/src/ui_derive.rs 的数据推导部分：
// PE 脚本表、路线选择表、回想表、矩形表，以及角色配音前缀表。
//
// 兼容性说明：只静态读取 exe 的 PE 头与数据段，不执行游戏程序；
// Rust 的 Option 用第二个返回值或 nil 表示，越界读取一律先检查。

import (
	"encoding/binary"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/minori/state"
)

// asciiLower 只折叠 ASCII 大写字母，对应 Rust 的 to_ascii_lowercase。
func asciiLower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// eqIgnoreASCII 对应 Rust 的 eq_ignore_ascii_case。
func eqIgnoreASCII(a, b string) bool {
	return asciiLower(a) == asciiLower(b)
}

// peSection 是一个 PE 节：(虚拟地址, 虚拟大小, 文件偏移, 文件内大小)。
type peSection struct {
	virtual     uint64
	virtualSize uint64
	raw         int
	rawSize     int
}

// peMap 是 PE 文件里虚拟地址到文件偏移的换算。
type peMap struct {
	imageBase uint64
	pointer   int
	sections  []peSection
}

// parsePE 解析 PE32/PE32+ 头；不是有效 PE 时返回 nil。
func parsePE(exe []byte) *peMap {
	u16At := func(o int) (uint16, bool) {
		if o < 0 || o+2 > len(exe) {
			return 0, false
		}
		return binary.LittleEndian.Uint16(exe[o : o+2]), true
	}
	u32At := func(o int) (uint32, bool) {
		if o < 0 || o+4 > len(exe) {
			return 0, false
		}
		return binary.LittleEndian.Uint32(exe[o : o+4]), true
	}
	if len(exe) < 2 || string(exe[:2]) != "MZ" {
		return nil
	}
	pe32, ok := u32At(0x3c)
	if !ok {
		return nil
	}
	pe := int(pe32)
	if pe+4 > len(exe) || string(exe[pe:pe+4]) != "PE\x00\x00" {
		return nil
	}
	count, ok := u16At(pe + 6)
	if !ok {
		return nil
	}
	opt := pe + 24
	optSize, ok := u16At(pe + 20)
	if !ok {
		return nil
	}
	magic, ok := u16At(opt)
	if !ok {
		return nil
	}
	var imageBase uint64
	pointer := 0
	switch magic {
	case 0x10b:
		v, ok := u32At(opt + 28)
		if !ok {
			return nil
		}
		imageBase, pointer = uint64(v), 4
	case 0x20b:
		lo, ok := u32At(opt + 24)
		if !ok {
			return nil
		}
		hi, ok := u32At(opt + 28)
		if !ok {
			return nil
		}
		imageBase, pointer = uint64(lo)|uint64(hi)<<32, 8
	default:
		return nil
	}
	sections := make([]peSection, 0, count)
	for k := 0; k < int(count); k++ {
		h := opt + int(optSize) + k*40
		va, ok1 := u32At(h + 12)
		vsize, ok2 := u32At(h + 8)
		raw, ok3 := u32At(h + 20)
		rsize, ok4 := u32At(h + 16)
		if !ok1 || !ok2 || !ok3 || !ok4 {
			continue
		}
		sections = append(sections, peSection{
			virtual:     uint64(va),
			virtualSize: uint64(vsize),
			raw:         int(raw),
			rawSize:     int(rsize),
		})
	}
	return &peMap{imageBase: imageBase, pointer: pointer, sections: sections}
}

// offset 把虚拟地址换算成文件偏移；不在任何节内时 ok=false。
func (p *peMap) offset(va uint64) (int, bool) {
	if va < p.imageBase {
		return 0, false
	}
	rva := va - p.imageBase
	for _, s := range p.sections {
		if rva < s.virtual {
			continue
		}
		d := rva - s.virtual
		limit := s.virtualSize
		if uint64(s.rawSize) > limit {
			limit = uint64(s.rawSize)
		}
		if d < limit && d < uint64(s.rawSize) {
			return s.raw + int(d), true
		}
	}
	return 0, false
}

// TableEntry 是 exe 脚本表里的一项（只认游戏里确实存在的脚本）。
// Bang 是原程序加在名字前的 `!` 标记。
type TableEntry struct {
	Bang   bool
	Script string
}

// ScriptTables 返回 exe 里的脚本表：连续的指针，每个都指向一个游戏里存在的
// `.sc` 文件名（可带 `!`）。只保留 2 项以上的表。
func ScriptTables(exe []byte, scripts []string) [][]TableEntry {
	pe := parsePE(exe)
	if pe == nil {
		return nil
	}
	find := func(name string) (string, bool) {
		for _, s := range scripts {
			if eqIgnoreASCII(s, name) {
				return s, true
			}
		}
		return "", false
	}
	entryAt := func(o int) (TableEntry, bool) {
		if o < 0 || o+pe.pointer > len(exe) {
			return TableEntry{}, false
		}
		bytes := exe[o : o+pe.pointer]
		var va uint64
		for i := len(bytes) - 1; i >= 0; i-- {
			va = va<<8 | uint64(bytes[i])
		}
		start, ok := pe.offset(va)
		if !ok || start < 0 || start >= len(exe) {
			return TableEntry{}, false
		}
		limit := len(exe) - start
		if limit > 64 {
			limit = 64
		}
		length := -1
		for i := 0; i < limit; i++ {
			if exe[start+i] == 0 {
				length = i
				break
			}
		}
		if length < 0 {
			return TableEntry{}, false
		}
		text := exe[start : start+length]
		if !utf8.Valid(text) || !strings.HasSuffix(asciiLower(string(text)), ".sc") {
			return TableEntry{}, false
		}
		name := strings.TrimLeft(string(text), "!")
		script, ok := find(name)
		if !ok {
			return TableEntry{}, false
		}
		return TableEntry{Bang: strings.HasPrefix(string(text), "!"), Script: script}, true
	}
	var tables [][]TableEntry
	for _, s := range pe.sections {
		var current []TableEntry
		end := s.raw + s.rawSize
		if end > len(exe) {
			end = len(exe)
		}
		for o := s.raw; o+pe.pointer <= end; o += pe.pointer {
			if e, ok := entryAt(o); ok {
				current = append(current, e)
			} else {
				if len(current) >= 2 {
					tables = append(tables, current)
				}
				current = nil
			}
		}
		if len(current) >= 2 {
			tables = append(tables, current)
		}
	}
	return tables
}

// FindRectTable 在 exe 里找一张由 n 个矩形（int32 左、上、右、下）组成的表，
// 每个矩形与推导出的某一块（各不相同）互相包含对方中心。
// 返回第 k 项对应 targets 的下标。
func FindRectTable(exe []byte, targets []Rect, n int) ([]int, bool) {
	if n < 2 || n > len(targets) || len(exe) < n*16 {
		return nil, false
	}
	read := func(o int) float32 {
		return float32(int32(binary.LittleEndian.Uint32(exe[o : o+4])))
	}
	quad := func(o int) (Rect, bool) {
		r := Rect{read(o), read(o + 4), read(o + 8), read(o + 12)}
		if r[0] >= 0 && r[1] >= 0 && r[0] < r[2] && r[1] < r[3] &&
			r[2] <= 8192 && r[3] <= 8192 {
			return r, true
		}
		return Rect{}, false
	}
	matches := func(q, t Rect) bool { return centerIn(q, t) && centerIn(t, q) }
	for offset := 0; offset+n*16 <= len(exe); offset += 4 {
		order := make([]int, 0, n)
		for k := 0; k < n; k++ {
			q, ok := quad(offset + k*16)
			if !ok {
				break
			}
			hit := -1
			for j := range targets {
				if containsInt(order, j) {
					continue
				}
				if matches(q, targets[j]) {
					hit = j
					break
				}
			}
			if hit < 0 {
				break
			}
			order = append(order, hit)
		}
		if len(order) == n {
			return order, true
		}
	}
	return nil, false
}

// Route 是一条路线的推导结果，按原程序的路线顺序。
type Route struct {
	Hit Rect
	// Script 是从头开始的脚本。
	Script string
	// SkipScript 是有体验版内容可跳过时、跳过后的脚本；"" 表示没有。
	SkipScript string
}

// RouteScripts 是路线脚本推导结果：Starts 从头开始，
// Skips 与 Starts 等长，"" 表示没有可跳过的体验版内容（对应 Rust 的 None）。
type RouteScripts struct {
	Starts []string
	Skips  []string
}

// stemLetters 去掉扩展名和末尾数字：`FDA00.sc` -> `FDA`。
func stemLetters(name string) string {
	stem := name
	if i := strings.LastIndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	return strings.TrimRight(stem, "0123456789")
}

// RouteTables 从 exe 的脚本表推导路线：
// 同样长度的两张表，一张全部带 `!`（从头开始），另一张不带（跳过体验版内容之后），
// 逐项去掉末尾编号后同名。
func RouteTables(tables [][]TableEntry, isRecall func(string) bool) (*RouteScripts, bool) {
	var fresh []TableEntry
	found := false
	for _, t := range tables {
		allBang := true
		for _, e := range t {
			if !e.Bang || isRecall(e.Script) {
				allBang = false
				break
			}
		}
		if allBang {
			fresh, found = t, true
			break
		}
	}
	if !found {
		return nil, false
	}
	starts := make([]string, len(fresh))
	for i, e := range fresh {
		starts[i] = e.Script
	}
	var skipTable []TableEntry
	skipFound := false
	for _, t := range tables {
		if len(t) != len(fresh) {
			continue
		}
		allNoBang := true
		for _, e := range t {
			if e.Bang {
				allNoBang = false
				break
			}
		}
		if !allNoBang {
			continue
		}
		same := true
		for i := range t {
			if !eqIgnoreASCII(stemLetters(t[i].Script), stemLetters(fresh[i].Script)) {
				same = false
				break
			}
		}
		if same {
			skipTable, skipFound = t, true
			break
		}
	}
	skips := make([]string, len(starts))
	if skipFound {
		for i, e := range skipTable {
			if !eqIgnoreASCII(e.Script, starts[i]) {
				skips[i] = e.Script
			}
		}
	}
	return &RouteScripts{Starts: starts, Skips: skips}, true
}

// RoutesByName 在没有 exe 时按命名推路线：`<前缀><路线字母><编号>.sc`，
// 同一前缀下有 count 个字母的那组。每条路线取编号最小的脚本开始；
// 最小编号是 00（体验版收录部分）时，跳过后从下一个编号开始。
func RoutesByName(scripts []string, count int) (*RouteScripts, bool) {
	type item struct {
		num    uint32
		script string
	}
	groups := map[string]map[byte][]item{}
	for _, s := range scripts {
		lower := asciiLower(s)
		stem, ok := strings.CutSuffix(lower, ".sc")
		if !ok {
			continue
		}
		digits := 0
		for digits < len(stem) {
			c := stem[len(stem)-1-digits]
			if c < '0' || c > '9' {
				break
			}
			digits++
		}
		if digits == 0 || digits == len(stem) {
			continue
		}
		head := stem[:len(stem)-digits]
		numText := stem[len(stem)-digits:]
		letter := head[len(head)-1]
		if !isASCIIAlpha(letter) {
			continue
		}
		prefix := head[:len(head)-1]
		if prefix == "" || !allASCIIAlpha(prefix) {
			continue
		}
		num, err := strconv.ParseUint(numText, 10, 32)
		n := uint32(num)
		if err != nil {
			n = ^uint32(0)
		}
		if groups[prefix] == nil {
			groups[prefix] = map[byte][]item{}
		}
		groups[prefix][letter] = append(groups[prefix][letter], item{n, s})
	}
	prefixes := make([]string, 0, len(groups))
	for p := range groups {
		prefixes = append(prefixes, p)
	}
	sort.Strings(prefixes)
	var chosen map[byte][]item
	found := false
	for _, p := range prefixes {
		if len(groups[p]) == count {
			chosen, found = groups[p], true
			break
		}
	}
	if !found {
		return nil, false
	}
	letters := make([]byte, 0, len(chosen))
	for l := range chosen {
		letters = append(letters, l)
	}
	sort.Slice(letters, func(i, j int) bool { return letters[i] < letters[j] })
	var out RouteScripts
	for _, l := range letters {
		list := chosen[l]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].num != list[j].num {
				return list[i].num < list[j].num
			}
			return list[i].script < list[j].script
		})
		out.Starts = append(out.Starts, list[0].script)
		skip := ""
		if list[0].num == 0 && len(list) > 1 {
			skip = list[1].script
		}
		out.Skips = append(out.Skips, skip)
	}
	return &out, true
}

// RecallSlot 是回想版面上一块区域与要运行的脚本。
type RecallSlot struct {
	Rect   Rect
	Script string
}

// RecallBoard 是推导出的回想版面：各块与对应脚本，以及 EXIT。
type RecallBoard struct {
	Slots []RecallSlot
	Exit  Rect
}

// RecallTable 返回 exe 里的回想脚本表：恰好包含游戏全部回想脚本、
// 各一次的那一张（只列出一部分的表是别的用途）。
func RecallTable(tables [][]TableEntry, scripts []string, isRecall func(string) bool) []string {
	all := 0
	for _, s := range scripts {
		if isRecall(s) {
			all++
		}
	}
	for _, t := range tables {
		if len(t) != all {
			continue
		}
		ok := true
		for _, e := range t {
			if !isRecall(e.Script) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		dup := false
		for i, e := range t {
			for j := 0; j < i; j++ {
				if eqIgnoreASCII(t[j].Script, e.Script) {
					dup = true
					break
				}
			}
			if dup {
				break
			}
		}
		if dup {
			continue
		}
		out := make([]string, len(t))
		for i, e := range t {
			out[i] = e.Script
		}
		return out
	}
	return nil
}

// AssignRecall 把推导出的 scripts.len()+1 块分给各脚本和 EXIT。
// order 是 exe 矩形表给出的对应关系；没有时按列排（左上到右下），
// 面积最小的一块当作 EXIT。
//
// 与 Rust 版的差异只在异常输入：order 越界或重复时 Rust 会 panic，
// 这里退回按列排序，保证宿主不崩。
func AssignRecall(regions []Rect, scripts []string, order []int) (*RecallBoard, bool) {
	if len(regions) != len(scripts)+1 {
		return nil, false
	}
	if order != nil && len(order) == len(scripts) {
		used := make([]bool, len(regions))
		valid := true
		for _, idx := range order {
			if idx < 0 || idx >= len(regions) || used[idx] {
				valid = false
				break
			}
			used[idx] = true
		}
		if valid {
			exitIndex := -1
			for i := range regions {
				if !used[i] {
					exitIndex = i
					break
				}
			}
			if exitIndex >= 0 {
				slots := make([]RecallSlot, len(scripts))
				for i, idx := range order {
					slots[i] = RecallSlot{Rect: regions[idx], Script: scripts[i]}
				}
				return &RecallBoard{Slots: slots, Exit: regions[exitIndex]}, true
			}
		}
	}
	exitIndex := 0
	for i := 1; i < len(regions); i++ {
		if rectArea(regions[i]) < rectArea(regions[exitIndex]) {
			exitIndex = i
		}
	}
	exit := regions[exitIndex]
	rest := make([]Rect, 0, len(regions)-1)
	rest = append(rest, regions[:exitIndex]...)
	rest = append(rest, regions[exitIndex+1:]...)
	ColumnOrder(rest)
	n := len(scripts)
	if len(rest) < n {
		n = len(rest)
	}
	slots := make([]RecallSlot, n)
	for i := 0; i < n; i++ {
		slots[i] = RecallSlot{Rect: rest[i], Script: scripts[i]}
	}
	return &RecallBoard{Slots: slots, Exit: exit}, true
}

// nonVoiceWords 是不是角色配音前缀的短词（指令名、文件扩展名等）。
var nonVoiceWords = map[string]struct{}{
	"ok": {}, "up": {}, "no": {}, "on": {}, "off": {}, "yes": {}, "auto": {}, "skip": {},
	"back": {}, "next": {}, "prev": {}, "left": {}, "right": {}, "down": {}, "save": {},
	"load": {}, "font": {}, "none": {}, "null": {}, "true": {}, "false": {}, "test": {},
	"mode": {}, "bgm": {}, "se": {}, "hse": {}, "cls": {}, "vol": {}, "pan": {}, "mov": {},
	"sys": {}, "scr": {}, "bg": {}, "st": {}, "log": {}, "end": {}, "set": {}, "get": {},
	"add": {}, "del": {}, "new": {}, "exit": {}, "menu": {}, "help": {}, "info": {},
	"warn": {}, "err": {}, "play": {}, "stop": {}, "mute": {}, "wait": {}, "fade": {},
	"show": {}, "hide": {}, "draw": {}, "text": {}, "char": {}, "page": {}, "line": {},
	"file": {}, "path": {}, "dir": {}, "png": {}, "wav": {}, "ogg": {}, "avi": {},
	"paz": {}, "sav": {}, "txt": {}, "exe": {}, "dll": {}, "dat": {}, "bin": {},
}

// VoicePrefixTable 从原程序 PE 数据段扫描角色配音前缀指针表：
// 连续指向 2..=6 字节小写 ASCII 串的指针，包含 "etc"。
// voicePrefixes 非空时（来自 voice.paz 条目名），要求表中非 "etc" 项
// 至少有两项且过半命中。
func VoicePrefixTable(exe []byte, voicePrefixes map[string]struct{}) []string {
	pe := parsePE(exe)
	if pe == nil {
		return nil
	}
	readShort := func(o int) (string, bool) {
		if o < 0 || o+pe.pointer > len(exe) {
			return "", false
		}
		bytes := exe[o : o+pe.pointer]
		var va uint64
		for i := len(bytes) - 1; i >= 0; i-- {
			va = va<<8 | uint64(bytes[i])
		}
		start, ok := pe.offset(va)
		if !ok || start < 0 || start >= len(exe) {
			return "", false
		}
		limit := len(exe) - start
		if limit > 16 {
			limit = 16
		}
		length := -1
		for i := 0; i < limit; i++ {
			if exe[start+i] == 0 {
				length = i
				break
			}
		}
		if length < 2 || length > 6 {
			return "", false
		}
		text := exe[start : start+length]
		if !utf8.Valid(text) {
			return "", false
		}
		for _, b := range text {
			if b < 'a' || b > 'z' {
				return "", false
			}
		}
		s := string(text)
		if s != "etc" {
			if _, bad := nonVoiceWords[s]; bad {
				return "", false
			}
		}
		return s, true
	}

	var best []string
	bestHits, bestLen := 0, 0
	hasBest := false
	// consider 检查一段连续的前缀；无论是否采纳都清空这段（对齐 Rust 的 take/clear）。
	consider := func(run []string) {
		if len(run) < 4 || len(run) > 32 || !containsString(run, "etc") {
			return
		}
		// 表中不应有重复键。
		seen := map[string]struct{}{}
		for _, s := range run {
			if _, dup := seen[s]; dup {
				return
			}
			seen[s] = struct{}{}
		}
		named := len(run) - 1
		hits := named
		if len(voicePrefixes) > 0 {
			hits = 0
			for _, s := range run {
				if s == "etc" {
					continue
				}
				if _, ok := voicePrefixes[s]; ok {
					hits++
				}
			}
		}
		minHits := 3
		if len(voicePrefixes) > 0 {
			minHits = maxInt(2, (named+1)/2)
		}
		if hits < minHits {
			return
		}
		better := !hasBest || hits > bestHits || (hits == bestHits && len(run) > bestLen)
		if better {
			best = append([]string(nil), run...)
			bestHits, bestLen, hasBest = hits, len(run), true
		}
	}

	for _, s := range pe.sections {
		var run []string
		end := s.raw + s.rawSize
		if end > len(exe) {
			end = len(exe)
		}
		for o := s.raw; o+pe.pointer <= end; o += pe.pointer {
			name, ok := readShort(o)
			if !ok {
				consider(run)
				run = nil
				continue
			}
			if containsString(run, name) {
				consider(run)
				run = nil
			}
			run = append(run, name)
		}
		consider(run)
	}
	if !hasBest {
		return nil
	}
	return best
}

// DeriveVoiceKeys 推导当前作品的角色配音开关前缀列表：
//  1. 优先从游戏目录可执行文件 PE 表读取原程序定义（顺序与设置页底图一致）；
//  2. 无可执行文件或 PE 加壳无法扫出时，从 voice.paz 条目名统计非 "etc" 高频前缀并附 "etc"；
//  3. 均不可用时返回空（由调用方按位置兜底）。
func DeriveVoiceKeys(executables [][]byte, voiceEntries []string) []string {
	counts := map[string]int{}
	for _, entry := range voiceEntries {
		if prefix, ok := state.VoiceFilePrefix(entry); ok {
			counts[prefix]++
		}
	}
	prefixes := make(map[string]struct{}, len(counts))
	for k := range counts {
		prefixes[k] = struct{}{}
	}
	for _, exe := range executables {
		if table := VoicePrefixTable(exe, prefixes); table != nil {
			return table
		}
	}
	if len(counts) == 0 {
		return []string{}
	}
	_, hasEtc := counts["etc"]
	delete(counts, "etc")
	type ranked struct {
		key string
		n   int
	}
	list := make([]ranked, 0, len(counts))
	for k, n := range counts {
		list = append(list, ranked{k, n})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].key < list[j].key
	})
	out := make([]string, 0, len(list)+1)
	for i, r := range list {
		if i >= 31 {
			break
		}
		out = append(out, r.key)
	}
	if hasEtc || len(out) > 0 {
		out = append(out, "etc")
	}
	return out
}

// isASCIIAlpha 是 ASCII 字母判定。
func isASCIIAlpha(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// allASCIIAlpha 报告字符串是否全由 ASCII 字母组成（空串为 true，与 Rust 一致）。
func allASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isASCIIAlpha(s[i]) {
			return false
		}
	}
	return true
}

// containsString 是切片成员判定。
func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// containsInt 是整数切片成员判定。
func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
