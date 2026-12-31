// Package savedata 读写 AVG32 的 SAVE.INI（对应 Rust crates/avg32/src/savedata.rs）。
//
// 文件由全局头（#SAVETITLE 横幅、1000-1999 持久变量、窗口样式、角色名）和
// 定长槽位组成。槽位里各字段的偏移随引擎修订版变化，所以一切都按版本查
// Layout；保持原版布局意味着 Windows 引擎写的存档在这里能读，这里写的存档
// Windows 引擎也能读。
package savedata

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/avg32/flags"
)

// Layout 是一个版本下 SAVE.INI 的槽位布局（字节偏移）。
type Layout struct {
	Header int // 全局头大小，也是第一个槽位的起点
	Size   int // 每个槽位的固定大小
	CD     int // BGM 文件名（64 字节）
	Stack  int // gosub 栈：计数 + 每项 20 字节
	Macros int // 画面恢复记录：计数 + 每项 MacroBytes
	Pad    int // 槽位内其余偏移的前缀修正
}

// LayoutForVersion 按引擎修订版返回槽位布局。
//
// 不同修订版改过槽位大小和字段位置；未知版本按最新的默认布局处理，
// 与 Rust 版的 match 默认分支一致。
func LayoutForVersion(version int32) Layout {
	switch version {
	case 1604:
		return Layout{Header: 0x01454, Size: 0x1f400, CD: 0x14426, Stack: 0x1447a, Macros: 0x1585e}
	case 1613:
		return Layout{Header: 0x01468, Size: 0x20000, CD: 0x14426, Stack: 0x1447a, Macros: 0x1587e}
	case 1704:
		return Layout{Header: 0x01468, Size: 0x20000, CD: 0x14426, Stack: 0x1448a, Macros: 0x1587e}
	case 1714:
		return Layout{Header: 0x048c0, Size: 0x253f8, CD: 0x1444e, Stack: 0x164be, Macros: 0x178c2, Pad: 4}
	default:
		return Layout{Header: 0x01468, Size: 0x21fa0, CD: 0x1444e, Stack: 0x164be, Macros: 0x178c2, Pad: 4}
	}
}

// GlobalHeader 返回全局头大小：只有 17M 之后的修订版才变大。
func GlobalHeader(version int32) int {
	if version > 1713 {
		return 0x048c0
	}
	return 0x01468
}

// MacroItem 是一条画面恢复记录。
type MacroItem struct {
	Cmd   int32
	Files [][]byte
	Args  [90]int32
}

// NewMacroItem 建一条只有命令号的空记录。
func NewMacroItem(cmd int32) MacroItem {
	return MacroItem{Cmd: cmd}
}

const (
	// MacroBytes 是每条画面恢复记录的固定大小。
	MacroBytes = 0x470
	// MaxMacros 是每个槽位最多保存的记录数。
	MaxMacros = 32
)

// SlotSummary 是存档界面显示的槽位摘要。
type SlotSummary struct {
	Valid  bool
	Month  int32
	Day    int32
	Hour   int32
	Minute int32
	Title  []byte
}

// StackPair 是 gosub 栈里的一项。
type StackPair struct {
	Seen     int32
	Position int32
}

// SlotData 是一个槽位里除变量空间之外的全部内容。
type SlotData struct {
	Summary          SlotSummary
	Year             int32
	Values           []int32
	Bits             []bool
	Strings          [][]byte
	Seen             int32
	Position         int32
	Bgm              []byte
	Stack            []StackPair
	Macros           []MacroItem
	WindowStyleForce int32
}

// GlobalData 是全局头的内容。
type GlobalData struct {
	Values      []int32
	Bits        []bool
	WindowStyle int32
	Names       *[26][]byte
}

// getI32 越界读 0，和原版对损坏存档的宽容处理一致。
func getI32(bytes []byte, at int) int32 {
	if at < 0 || at+4 > len(bytes) {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(bytes[at : at+4]))
}

// putI32 越界写被忽略。
func putI32(bytes []byte, at int, value int32) {
	if at < 0 || at+4 > len(bytes) {
		return
	}
	binary.LittleEndian.PutUint32(bytes[at:at+4], uint32(value))
}

// getStr 对应原版的 LoadStr：定长字段的最后一个字节永远当作结尾，
// 返回第一个 NUL 之前的内容。
func getStr(bytes []byte, at, length int) []byte {
	if length <= 0 || at < 0 || at+length > len(bytes) {
		return nil
	}
	field := bytes[at : at+length-1]
	end := len(field)
	for index, b := range field {
		if b == 0 {
			end = index
			break
		}
	}
	return append([]byte(nil), field[:end]...)
}

// putStr 对应原版的 SaveStr：整段清零后最多写 length-1 字节，
// 保证字段末尾始终是 NUL。
func putStr(bytes []byte, at int, value []byte, length int) {
	if length <= 0 || at < 0 || at+length > len(bytes) {
		return
	}
	field := bytes[at : at+length]
	clear(field)
	count := len(value)
	if count > length-1 {
		count = length - 1
	}
	copy(field, value[:count])
}

// getBits 读按高位在前的位图。
func getBits(bytes []byte, at, count int) []bool {
	bits := make([]bool, count)
	for index := 0; index < count; index++ {
		position := at + index/8
		if position >= 0 && position < len(bytes) {
			bits[index] = bytes[position]&(0x80>>(index%8)) != 0
		}
	}
	return bits
}

// putBits 写按高位在前的位图。
func putBits(bytes []byte, at int, bits []bool) {
	for index, bit := range bits {
		position := at + index/8
		if position < 0 || position >= len(bytes) {
			continue
		}
		mask := byte(0x80 >> (index % 8))
		if bit {
			bytes[position] |= mask
		} else {
			bytes[position] &^= mask
		}
	}
}

// readFile 把读失败当作空文件：首次存档时 SAVE.INI 还不存在。
func readFile(path string) []byte {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return bytes
}

// writeFile 确保父目录存在后整体写回。
func writeFile(path string, bytes []byte) error {
	if parent := filepath.Dir(path); parent != "" {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, bytes, 0o644)
}

// startsWith 对应 Rust 的 slice::starts_with。
func startsWith(data, prefix []byte) bool {
	if len(prefix) > len(data) {
		return false
	}
	for index := range prefix {
		if data[index] != prefix[index] {
			return false
		}
	}
	return true
}

// LoadGlobal 读全局头（持久变量、窗口样式、角色名）。
// 文件太短或横幅不匹配时返回 nil。
func LoadGlobal(path string, version int32, banner []byte) *GlobalData {
	bytes := readFile(path)
	header := GlobalHeader(version)
	if len(bytes) < header || !startsWith(bytes, banner) {
		return nil
	}
	values := make([]int32, 1000)
	for index := range values {
		values[index] = getI32(bytes, 0x80+index*4)
	}
	bits := getBits(bytes, 0x1020, 1000)
	// 文件里存的是 0 基样式，对外用 1 基。
	windowStyle := getI32(bytes, 0x11d0) + 1
	namesPresent := false
	for index := 0; index < 26; index++ {
		at := 0x11e4 + index*16
		if at < len(bytes) && bytes[at] != 0 {
			namesPresent = true
			break
		}
	}
	var names *[26][]byte
	if namesPresent {
		array := [26][]byte{}
		for index := range array {
			array[index] = getStr(bytes, 0x11e4+index*16, 16)
		}
		names = &array
	}
	return &GlobalData{Values: values, Bits: bits, WindowStyle: windowStyle, Names: names}
}

// SaveGlobal 只重写全局头，槽位数据原样保留。
//
// names 为 nil 时不动角色名区域（对应"没有名字可写"）；非 nil 时按原版
// 语义整段覆盖，名字可以占满 16 字节。
func SaveGlobal(path string, version int32, banner []byte, f *flags.Flags, windowStyle int32, names *[26][]byte) error {
	header := GlobalHeader(version)
	bytes := readFile(path)
	if len(bytes) < header {
		bytes = append(bytes, make([]byte, header-len(bytes))...)
	}
	putStr(bytes, 0, banner, 128)
	for index := 0; index < 1000; index++ {
		putI32(bytes, 0x80+index*4, f.Value(1000+int32(index)))
	}
	bits := make([]bool, 1000)
	for index := range bits {
		bits[index] = f.Bit(1000 + int32(index))
	}
	putBits(bytes, 0x1020, bits)
	putI32(bytes, 0x11d0, windowStyle-1)
	if names != nil {
		for index, name := range names {
			at := 0x11e4 + index*16
			if at+16 > len(bytes) {
				continue
			}
			field := bytes[at : at+16]
			clear(field)
			count := len(name)
			if count > 16 {
				count = 16
			}
			copy(field, name[:count])
		}
	}
	return writeFile(path, bytes)
}

// slotBytes 取第 slot 个槽位的字节范围；文件里还没有这个槽位时返回 nil。
func slotBytes(bytes []byte, layout Layout, slot int) []byte {
	if slot < 0 {
		return nil
	}
	start := layout.Header + layout.Size*slot
	end := start + layout.Size
	if start < 0 || end > len(bytes) || end < start {
		return nil
	}
	return bytes[start:end]
}

// summarize 读槽位开头的日期/标题并判断是否有效。
func summarize(slot []byte, layout Layout) SlotSummary {
	pad := layout.Pad
	month := getI32(slot, pad+4)
	day := getI32(slot, pad+8)
	hour := getI32(slot, pad+12)
	minute := getI32(slot, pad+16)
	title := getStr(slot, pad+0x14, 64)
	valid := getI32(slot, 0) == 1 &&
		month >= 1 && month <= 12 &&
		day >= 1 && day <= 31 &&
		hour >= 0 && hour <= 23 &&
		minute >= 0 && minute <= 59 &&
		len(title) > 0
	return SlotSummary{
		Valid:  valid,
		Month:  month,
		Day:    day,
		Hour:   hour,
		Minute: minute,
		Title:  title,
	}
}

// ListSlots 返回前 count 个槽位的摘要，缺失的槽位是零值。
func ListSlots(path string, version int32, count int) []SlotSummary {
	bytes := readFile(path)
	layout := LayoutForVersion(version)
	if count < 0 {
		count = 0
	}
	summaries := make([]SlotSummary, 0, count)
	for slot := 0; slot < count; slot++ {
		if data := slotBytes(bytes, layout, slot); data != nil {
			summaries = append(summaries, summarize(data, layout))
		} else {
			summaries = append(summaries, SlotSummary{})
		}
	}
	return summaries
}

// clamp 把读文件得到的值收进合法范围，防止损坏存档造成超大分配。
func clamp(value int32, low, high int32) int {
	if value < low {
		return int(low)
	}
	if value > high {
		return int(high)
	}
	return int(value)
}

// splitNul 按 NUL 切分文件名表，语义与 Rust 的 slice::split 一致：
// 空切片也产生一个空段，结尾 NUL 之后还有空段。
func splitNul(names []byte) [][]byte {
	files := make([][]byte, 0, 4)
	start := 0
	for index, b := range names {
		if b == 0 {
			files = append(files, append([]byte(nil), names[start:index]...))
			start = index + 1
		}
	}
	return append(files, append([]byte(nil), names[start:]...))
}

// LoadSlot 读一个存档槽位；槽位不存在或摘要无效时返回 nil。
func LoadSlot(path string, version int32, slot int) *SlotData {
	bytes := readFile(path)
	layout := LayoutForVersion(version)
	data := slotBytes(bytes, layout, slot)
	if data == nil {
		return nil
	}
	summary := summarize(data, layout)
	if !summary.Valid {
		return nil
	}
	pad := layout.Pad
	values := make([]int32, 1000)
	for index := range values {
		values[index] = getI32(data, pad+0x10a38+index*4)
	}
	bits := getBits(data, pad+0x12978, 1000)
	strings := make([][]byte, flags.StringCount)
	for index := range strings {
		strings[index] = getStr(data, pad+0x12a72+index*flags.StringBytes, flags.StringBytes)
	}
	stackCount := clamp(getI32(data, layout.Stack), 0, 256)
	stack := make([]StackPair, stackCount)
	for index := range stack {
		stack[index] = StackPair{
			Seen:     getI32(data, layout.Stack+4+index*20),
			Position: getI32(data, layout.Stack+20+index*20),
		}
	}
	macroCount := clamp(getI32(data, layout.Macros), 0, MaxMacros)
	macros := make([]MacroItem, 0, macroCount)
	for index := 0; index < macroCount; index++ {
		at := layout.Macros + 4 + index*MacroBytes
		item := NewMacroItem(getI32(data, at))
		fileCount := clamp(getI32(data, at+4), 0, 16)
		var names []byte
		if at+8+512 <= len(data) {
			names = data[at+8 : at+8+512]
		}
		// 原版 take(file_count.max(1))：至少保留一个（可能为空的）文件名。
		if fileCount < 1 {
			fileCount = 1
		}
		files := splitNul(names)
		if len(files) > fileCount {
			files = files[:fileCount]
		}
		item.Files = files
		for argument := range item.Args {
			item.Args[argument] = getI32(data, at+520+argument*4)
		}
		macros = append(macros, item)
	}
	return &SlotData{
		Summary:          summary,
		Year:             getI32(data, 4),
		Values:           values,
		Bits:             bits,
		Strings:          strings,
		Seen:             getI32(data, pad+0x14372),
		Position:         getI32(data, pad+0x14382),
		Bgm:              getStr(data, layout.CD, 64),
		Stack:            stack,
		Macros:           macros,
		WindowStyleForce: getI32(data, 0x143aa),
	}
}

// SaveSlot 写一个存档槽位，其余槽位和全局头保持不变。
func SaveSlot(path string, version int32, banner []byte, slot int, f *flags.Flags, data *SlotData) error {
	if slot < 0 {
		return errors.New("avg32: save slot index is negative")
	}
	layout := LayoutForVersion(version)
	bytes := readFile(path)
	end := layout.Header + layout.Size*(slot+1)
	if len(bytes) < layout.Header {
		bytes = append(bytes, make([]byte, layout.Header-len(bytes))...)
		putStr(bytes, 0, banner, 128)
	}
	if len(bytes) < end {
		bytes = append(bytes, make([]byte, end-len(bytes))...)
	}
	start := layout.Header + layout.Size*slot
	buffer := bytes[start:end]
	clear(buffer)
	pad := layout.Pad
	putI32(buffer, 0, 1)
	putI32(buffer, 4, data.Year)
	putI32(buffer, pad+4, data.Summary.Month)
	putI32(buffer, pad+8, data.Summary.Day)
	putI32(buffer, pad+12, data.Summary.Hour)
	putI32(buffer, pad+16, data.Summary.Minute)
	title := data.Summary.Title
	if len(title) == 0 {
		title = []byte("No Title")
	}
	putStr(buffer, pad+0x14, title, 32)
	for index := 0; index < 2000; index++ {
		putI32(buffer, pad+0x10a38+index*4, f.Value(int32(index)))
	}
	bits := make([]bool, 2000)
	for index := range bits {
		bits[index] = f.Bit(int32(index))
	}
	putBits(buffer, pad+0x12978, bits)
	for index := 0; index < flags.StringCount; index++ {
		putStr(buffer, pad+0x12a72+index*flags.StringBytes, f.String(int32(index)), flags.StringBytes)
	}
	putI32(buffer, pad+0x14372, data.Seen)
	putI32(buffer, pad+0x14382, data.Position)
	putStr(buffer, layout.CD, data.Bgm, 64)
	putI32(buffer, layout.Stack, int32(len(data.Stack)))
	for index, pair := range data.Stack {
		putI32(buffer, layout.Stack+4+index*20, pair.Seen)
		putI32(buffer, layout.Stack+20+index*20, pair.Position)
	}
	macroCount := len(data.Macros)
	if macroCount > MaxMacros {
		macroCount = MaxMacros
	}
	putI32(buffer, layout.Macros, int32(macroCount))
	for index := 0; index < macroCount; index++ {
		item := data.Macros[index]
		at := layout.Macros + 4 + index*MacroBytes
		putI32(buffer, at, item.Cmd)
		putI32(buffer, at+4, int32(len(item.Files)))
		var names []byte
		for _, file := range item.Files {
			names = append(names, file...)
			names = append(names, 0)
		}
		// 文件名区只有 512 字节，原版截到 511 字节以保留结尾 NUL。
		if len(names) > 511 {
			names = names[:511]
		}
		if at+8+len(names) <= len(buffer) {
			copy(buffer[at+8:at+8+len(names)], names)
		}
		for argument, value := range item.Args {
			putI32(buffer, at+520+argument*4, value)
		}
	}
	putI32(buffer, 0x143aa, data.WindowStyleForce)
	return writeFile(path, bytes)
}
