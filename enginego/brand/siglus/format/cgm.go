package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/text/encoding/japanese"
)

// CGM 是 Siglus 的 CG 目录表（cgm.rs），决定鉴赏室的分组树与缩略图。
//
// 文件布局：
//
//	head[16]                         // 标识串，NUL 前缀，Shift-JIS 解码须为 "CGTABLE2"/"CGTABLE"
//	i32 cnt @16
//	i32 auto_flag @20（忽略）
//	i32 rev0 @24（忽略）
//	i32 rev1 @28（忽略）
//	payload[32:]                     // 先 256 字节 TPC XOR，再宽松 LZSS
//
// 解压后是 cnt 条记录：
//
//	CGTABLE2: 60 字节 = name[32] + i32 flag_no + i32 code[5] + i32 code_exist_cnt
//	CGTABLE : 36 字节 = name[32] + i32 flag_no（code 全 0）
//
// code[0..4] 是 CG 在鉴赏树里的五级分组坐标（未用的层是 -1）。
// 分组树不是按名字排序出来的，而是按 code 字典序（再按 list_no）稳定排序后
// 递归切段得到的——这正是这里的 buildGroupTree 必须逐行复刻原算法的原因。

var (
	ErrCGMShort    = errors.New("cgm: file too short")
	ErrCGMBadCount = errors.New("cgm: invalid count")
	ErrCGMIdent    = errors.New("cgm: unexpected identifier")
	ErrCGMBadSize  = errors.New("cgm: unpacked data too short for entries")
)

// cgmTPCCode 是 payload 的 256 字节 XOR 表（cgm.rs 的 TPC 表）。
var cgmTPCCode = [256]byte{
	0x8B, 0xE5, 0x5D, 0xC3, 0xA1, 0xE0, 0x30, 0x44, 0x00, 0x85, 0xC0, 0x74, 0x09, 0x5F, 0x5E, 0x33,
	0xC0, 0x5B, 0x8B, 0xE5, 0x5D, 0xC3, 0x8B, 0x45, 0x0C, 0x85, 0xC0, 0x75, 0x14, 0x8B, 0x55, 0xEC,
	0x83, 0xC2, 0x20, 0x52, 0x6A, 0x00, 0xE8, 0xF5, 0x28, 0x01, 0x00, 0x83, 0xC4, 0x08, 0x89, 0x45,
	0x0C, 0x8B, 0x45, 0xE4, 0x6A, 0x00, 0x6A, 0x00, 0x50, 0x53, 0xFF, 0x15, 0x34, 0xB1, 0x43, 0x00,
	0x8B, 0x45, 0x10, 0x85, 0xC0, 0x74, 0x05, 0x8B, 0x4D, 0xEC, 0x89, 0x08, 0x8A, 0x45, 0xF0, 0x84,
	0xC0, 0x75, 0x78, 0xA1, 0xE0, 0x30, 0x44, 0x00, 0x8B, 0x7D, 0xE8, 0x8B, 0x75, 0x0C, 0x85, 0xC0,
	0x75, 0x44, 0x8B, 0x1D, 0xD0, 0xB0, 0x43, 0x00, 0x85, 0xFF, 0x76, 0x37, 0x81, 0xFF, 0x00, 0x00,
	0x04, 0x00, 0x6A, 0x00, 0x76, 0x43, 0x8B, 0x45, 0xF8, 0x8D, 0x55, 0xFC, 0x52, 0x68, 0x00, 0x00,
	0x04, 0x00, 0x56, 0x50, 0xFF, 0x15, 0x2C, 0xB1, 0x43, 0x00, 0x6A, 0x05, 0xFF, 0xD3, 0xA1, 0xE0,
	0x30, 0x44, 0x00, 0x81, 0xEF, 0x00, 0x00, 0x04, 0x00, 0x81, 0xC6, 0x00, 0x00, 0x04, 0x00, 0x85,
	0xC0, 0x74, 0xC5, 0x8B, 0x5D, 0xF8, 0x53, 0xE8, 0xF4, 0xFB, 0xFF, 0xFF, 0x8B, 0x45, 0x0C, 0x83,
	0xC4, 0x04, 0x5F, 0x5E, 0x5B, 0x8B, 0xE5, 0x5D, 0xC3, 0x8B, 0x55, 0xF8, 0x8D, 0x4D, 0xFC, 0x51,
	0x57, 0x56, 0x52, 0xFF, 0x15, 0x2C, 0xB1, 0x43, 0x00, 0xEB, 0xD8, 0x8B, 0x45, 0xE8, 0x83, 0xC0,
	0x20, 0x50, 0x6A, 0x00, 0xE8, 0x47, 0x28, 0x01, 0x00, 0x8B, 0x7D, 0xE8, 0x89, 0x45, 0xF4, 0x8B,
	0xF0, 0xA1, 0xE0, 0x30, 0x44, 0x00, 0x83, 0xC4, 0x08, 0x85, 0xC0, 0x75, 0x56, 0x8B, 0x1D, 0xD0,
	0xB0, 0x43, 0x00, 0x85, 0xFF, 0x76, 0x49, 0x81, 0xFF, 0x00, 0x00, 0x04, 0x00, 0x6A, 0x00, 0x76,
}

const (
	cgmNameLen     = 32
	cgmCodeMax     = 5
	cgmEntrySize2  = cgmNameLen + 4 + cgmCodeMax*4 + 4 // 60
	cgmEntrySize1  = cgmNameLen + 4                    // 36
)

// CGEntry 是 CG 目录里的一条记录。
//
// Name 已按原引擎规则做 **ASCII 大写**（不是 Unicode 大写）：名字用作大小写
// 不敏感查找键，非 ASCII 字符（日文标题）不能参与折叠，否则会改变字节。
type CGEntry struct {
	ListNo     int
	Name       string
	FlagNo     int32
	Code       [cgmCodeMax]int32
	CodeExist  int32
	Group      [cgmCodeMax]int32
}

// CGGroupNode 是鉴赏分组树的一个节点。
//
// 用"值 + 子节点索引"的扁平结构而不是指针树：整棵树在打开时一次建好、
// 之后只读，扁平数组对 GC 更友好（没有逐节点的指针扫描），并且可以整体
// 按值拷贝。
type CGGroupNode struct {
	Sub      int32
	Children []int32
}

// CgTable 是解析后的 CG 目录。
type CgTable struct {
	Entries   []CGEntry
	nameFind  map[string]int
	flagFind  map[int32]int
	sortList  []int
	nodes     []CGGroupNode
	root      int32
	// LastGroup 记录每个条目最终落在五级坐标里的位置，供鉴赏归组。
}

// CgTableFromBytes 解析一份 cgm 文件内容。
func CgTableFromBytes(raw []byte) (*CgTable, error) {
	if len(raw) < 32 {
		return nil, ErrCGMShort
	}
	// 标识串取 head 的 NUL 前缀，按 Shift-JIS 解码（内容实际是 ASCII）。
	headEnd := bytes.IndexByte(raw[:16], 0)
	if headEnd < 0 {
		headEnd = 16
	}
	ident := string(raw[:headEnd])
	if ident != "CGTABLE2" && ident != "CGTABLE" {
		return nil, fmt.Errorf("%w: %q", ErrCGMIdent, ident)
	}
	cnt := int(int32(binary.LittleEndian.Uint32(raw[16:20])))
	if cnt <= 0 {
		return nil, ErrCGMBadCount
	}

	// payload：先 256 字节循环 XOR，再宽松 LZSS。
	payload := make([]byte, len(raw)-32)
	copy(payload, raw[32:])
	for i := range payload {
		payload[i] ^= cgmTPCCode[i&0xFF]
	}
	var dec Decoder
	plain, err := dec.UnpackLenient(payload)
	if err != nil {
		return nil, fmt.Errorf("cgm: lzss: %w", err)
	}

	entrySize := cgmEntrySize2
	if ident == "CGTABLE" {
		entrySize = cgmEntrySize1
	}
	if len(plain) < cnt*entrySize {
		return nil, ErrCGMBadSize
	}

	table := &CgTable{
		Entries:  make([]CGEntry, cnt),
		nameFind: make(map[string]int, cnt),
		flagFind: make(map[int32]int, cnt),
	}
	for i := 0; i < cnt; i++ {
		base := i * entrySize
		name := cgmDecodeName(plain[base : base+cgmNameLen])
		e := &table.Entries[i]
		e.ListNo = i
		e.Name = asciiUpper(name)
		e.FlagNo = int32(binary.LittleEndian.Uint32(plain[base+cgmNameLen : base+cgmNameLen+4]))
		for k := range e.Code {
			e.Code[k] = -1
			e.Group[k] = -1
		}
		if entrySize == cgmEntrySize1 {
			// Rust parse_table1: v1 条目没有 code 字段，code 恒 [0,0,0,0,0]（不是 -1，
			// -1 只出现在 group 初值）。写成 -1 会让 v1 表多出一个虚拟分组层。
			for k := range e.Code {
				e.Code[k] = 0
			}
		}
		if entrySize == cgmEntrySize2 {
			at := base + cgmNameLen + 4
			for k := 0; k < cgmCodeMax; k++ {
				e.Code[k] = int32(binary.LittleEndian.Uint32(plain[at+k*4 : at+k*4+4]))
			}
			e.CodeExist = int32(binary.LittleEndian.Uint32(plain[at+cgmCodeMax*4 : at+cgmCodeMax*4+4]))
		}
		// 重复名/重复 flag 保留**第一个**（与原实现的 or_insert 一致）。
		if _, ok := table.nameFind[e.Name]; !ok {
			table.nameFind[e.Name] = i
		}
		if _, ok := table.flagFind[e.FlagNo]; !ok {
			table.flagFind[e.FlagNo] = i
		}
	}

	table.buildSortList()
	table.buildGroupTree()
	return table, nil
}

// cgmDecodeName 读 name[32] 的 NUL 前缀并按 CP932 解码。
func cgmDecodeName(field []byte) string {
	if end := bytes.IndexByte(field, 0); end >= 0 {
		field = field[:end]
	}
	if len(field) == 0 {
		return ""
	}
	out, err := japanese.ShiftJIS.NewDecoder().Bytes(field)
	if err != nil {
		return string(field)
	}
	return string(out)
}

// asciiUpper 只折叠 a-z（Unicode ToUpper 会改变非 ASCII 名字的字节）。
func asciiUpper(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'a' && s[i] <= 'z' {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	b := []byte(s)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

// GetCgCnt 返回条目总数（Rust get_cg_cnt）。
func (t *CgTable) GetCgCnt() int {
	if t == nil {
		return 0
	}
	return len(t.Entries)
}

// GetSubFromListNo 按 list_no 取条目（Rust get_sub_from_list_no）；越界返回 false。
func (t *CgTable) GetSubFromListNo(listNo int32) (*CGEntry, bool) {
	if t == nil || listNo < 0 || int(listNo) >= len(t.Entries) {
		return nil, false
	}
	return &t.Entries[listNo], true
}

// buildSortList 按 (code[0..4], list_no) 稳定排序。
//
// 稳定性是语义的一部分：同坐标的条目在鉴赏里按源顺序排列，顺序一乱，
// 缩略图网格的排布就和原版不同。
func (t *CgTable) buildSortList() {
	t.sortList = make([]int, len(t.Entries))
	for i := range t.sortList {
		t.sortList[i] = i
	}
	slice := t.sortList
	entries := t.Entries
	order := func(a, b int) bool {
		ea, eb := &entries[a], &entries[b]
		for k := 0; k < cgmCodeMax; k++ {
			if ea.Code[k] != eb.Code[k] {
				return ea.Code[k] < eb.Code[k]
			}
		}
		return ea.ListNo < eb.ListNo
	}
	// 插入排序：鉴赏条目数量通常在几十到几百之间，稳定 + 无额外分配，
	// 比 sort.SliceStable 的反射式交换更省（这里不需要通用性）。
	for i := 1; i < len(slice); i++ {
		v := slice[i]
		j := i - 1
		for j >= 0 && order(v, slice[j]) {
			slice[j+1] = slice[j]
			j--
		}
		slice[j+1] = v
	}
}

// buildGroupTree 复刻原引擎的 createGroupTree/rec。
//
// 关键细节：code 数组在递归里共享，递归返回后**不恢复**——原实现如此。
// 同一层的后续分支会覆盖当前层的值；改成"返回后恢复"会让某些深层分组的
// 父坐标错位，鉴赏分组跟着错。注释保留这一点，避免后来者"修掉"它。
func (t *CgTable) buildGroupTree() {
	t.nodes = t.nodes[:0]
	child := int32(0)
	if len(t.sortList) > 0 {
		child = int32(t.sortList[0])
	}
	t.root = int32(t.appendNode(child))
	code := [cgmCodeMax]int32{-1, -1, -1, -1, -1}
	t.groupRec(int(t.root), 0, &code, 0)
}

func (t *CgTable) appendNode(sub int32) int {
	t.nodes = append(t.nodes, CGGroupNode{Sub: sub})
	return len(t.nodes) - 1
}

func (t *CgTable) groupRec(node int, start int, code *[cgmCodeMax]int32, ci int) {
	backup := start
	end := start
	for end < len(t.sortList) {
		sub := &t.Entries[t.sortList[end]]
		mismatch := false
		for i := 0; i < ci; i++ {
			if sub.Code[i] != code[i] {
				mismatch = true
				break
			}
		}
		if mismatch {
			break
		}
		end++
	}
	if backup >= end {
		return
	}
	// 统计本层组数：坐标变化即一组；第五层（ci==4）每个条目自成一组。
	// now 初值与 Rust create_group_tree_rec 一致为 -1（不是 0）：v1 条目 code 全 0
	// 时首条也必须计为第一组，初值 0 会把首组漏掉。
	cnt := 0
	now := int32(-1)
	for idx := backup; idx < end; idx++ {
		sc := t.Entries[t.sortList[idx]].Code[ci]
		if sc != now || ci == 4 {
			now = sc
			cnt++
		}
	}
	if cnt == 0 {
		return
	}
	t.nodes[node].Children = make([]int32, 0, cnt)
	t.nodes[node].Sub = int32(t.sortList[backup])

	now = -1
	gno := int32(0)
	ti := 0
	idx := backup
	for idx < end {
		subIdx := t.sortList[idx]
		sc := t.Entries[subIdx].Code[ci]
		if sc != now || ci == 4 {
			if now != -1 {
				gno++
			}
			now = sc
			childNode := t.appendNode(int32(subIdx))
			t.nodes[node].Children = append(t.nodes[node].Children, int32(childNode))
			if ci+1 < cgmCodeMax {
				code[ci] = now
				t.groupRec(childNode, idx, code, ci+1)
			}
			// 原实现会在这里把子节点的 sub 覆盖为当前条目（与首个子项一致，
			// 因为 appendNode 已经写入同一个值）。保留这行只是为了可读性，
			// 实际是无操作。
			_ = ti
			ti++
		}
		t.Entries[subIdx].Group[ci] = gno
		idx++
	}
}

// FindByName 按名字（ASCII 大小写不敏感）查条目。
func (t *CgTable) FindByName(name string) (*CGEntry, bool) {
	if i, ok := t.nameFind[asciiUpper(name)]; ok {
		return &t.Entries[i], true
	}
	// 回退：原引擎在少数版本里名字不规范化，逐个比较。
	up := asciiUpper(name)
	for i := range t.Entries {
		if t.Entries[i].Name == up {
			return &t.Entries[i], true
		}
	}
	return nil, false
}

// FindByFlag 按 flag_no 查条目。
func (t *CgTable) FindByFlag(flag int32) (*CGEntry, bool) {
	if i, ok := t.flagFind[flag]; ok {
		return &t.Entries[i], true
	}
	return nil, false
}

// GroupAt 按五级坐标取分组节点（-1 表示"该层不限"）。
func (t *CgTable) GroupAt(code [cgmCodeMax]int32) *CGGroupNode {
	if len(t.nodes) == 0 || len(t.nodes[t.root].Children) == 0 {
		return nil
	}
	return t.groupRecLookup(int(t.root), code, 0)
}

func (t *CgTable) groupRecLookup(node int, code [cgmCodeMax]int32, ci int) *CGGroupNode {
	// 原实现的语义：gc==-1 返回当前节点；gc<0（其它负数）返回 nil；
	// gc 越界返回 nil；最后一层直接返回子节点。
	gc := code[ci]
	if ci >= cgmCodeMax {
		return &t.nodes[node]
	}
	if gc == -1 {
		return &t.nodes[node]
	}
	if gc < 0 || int(gc) >= len(t.nodes[node].Children) {
		return nil
	}
	n := t.nodes[node].Children[gc]
	if ci+1 >= cgmCodeMax || code[ci+1] == -1 {
		return &t.nodes[n]
	}
	return t.groupRecLookup(int(n), code, ci+1)
}

// SubEntry 返回节点指向的代表条目。
func (t *CgTable) SubEntry(node *CGGroupNode) (*CGEntry, bool) {
	if node == nil || node.Sub < 0 || int(node.Sub) >= len(t.Entries) {
		return nil, false
	}
	return &t.Entries[node.Sub], true
}

// FlagList 收集节点下所有叶子的 flag_no（鉴赏格子用它定位缩略图）。
func (t *CgTable) FlagList(node *CGGroupNode) []int32 {
	if node == nil {
		return nil
	}
	var out []int32
	t.collectFlags(node, &out)
	return out
}

func (t *CgTable) collectFlags(node *CGGroupNode, out *[]int32) {
	if len(node.Children) <= 1 {
		if node.Sub >= 0 && int(node.Sub) < len(t.Entries) {
			*out = append(*out, t.Entries[node.Sub].FlagNo)
		}
		return
	}
	for _, c := range node.Children {
		t.collectFlags(&t.nodes[c], out)
	}
}

