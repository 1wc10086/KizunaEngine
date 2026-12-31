package rt

import (
	"fmt"
	"sort"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
)

// 工程表装载（运行核适配层）。
//
// 解码唯一来源 = format 包；本文件做四件事：
//  1. 运行核投影（把格式类型适配成运行核形状）；
//  2. 运行时专用索引（命令名↔序号、标签字节键、脚本共享池）；
//  3. 错误码适配（fmt.* → table.bad_magic / table.incomplete，原始诊断挂 causes）；
//  4. YSCD 编译器配置（可选，商业发行版不带）。
//
// 缺任一张表 ⇒ table.missing，**拒绝启动**。运行核内不存在内置命令表或默认表。

// ParamKind 是 YSCM 参数的种类码。
type ParamKind int

const (
	// ParamNumeric 是数字表达式（0）。
	ParamNumeric ParamKind = iota
	// ParamString 是字符串（1）。
	ParamString
	// ParamNumericOffset 是数字 + 脚本内偏移（2）。
	ParamNumericOffset
	// ParamVariableRef 是变量引用（3/8/5/4/6，输出目标；LET 型参数）。
	ParamVariableRef
	// ParamOther 保留原值。
	ParamOther
)

// FromCode 由码解析。
func (k ParamKind) FromCode(b byte) ParamKind {
	switch b {
	case 0:
		return ParamNumeric
	case 1:
		return ParamString
	case 2:
		return ParamNumericOffset
	case 3, 4, 5, 6, 8:
		return ParamVariableRef
	default:
		return ParamOther
	}
}

func (k ParamKind) IsString() bool { return k == ParamString }
func (k ParamKind) IsVarRef() bool { return k == ParamVariableRef }

// ParamDecl 是 YSCM 的一个参数声明。
type ParamDecl struct {
	Name    string
	Kind    ParamKind
	Checker byte
}

// CommandDecl 是 YSCM 的一条命令。
type CommandDecl struct {
	Name   string
	Params []ParamDecl
	// paramNames 由同一 opcode 的命令视图共享，不随一次取指重新分配。
	paramNames []string
}

// YscmTable 是 ysc.ybn 命令表。**顺序即 opcode**。
type YscmTable struct {
	Version  uint32
	Commands []CommandDecl
	ByName   map[string]int
	Format   format.CommandTable
}

// FromCommandTable 从 format 的命令表投影。
//
// 命名交叉注意：format.Arg 的 Flag 字节 = 运行核的种类码（ParamKind），
// Kind 字节 = 运行核的检查器号。两个包的字段名恰好错位，以字节序为准。
func FromCommandTable(fmt format.CommandTable) (YscmTable, diag.Diag) {
	out := YscmTable{Version: fmt.Version, Commands: make([]CommandDecl, 0, len(fmt.Commands)), ByName: map[string]int{}}
	for i := range fmt.Commands {
		c := fmt.Commands[i]
		if _, dup := out.ByName[c.Name]; dup {
			return out, diag.AtTable(diag.Fatal(diag.CodeTableIncomplete, diag.BoundaryTable), "ysc.ybn")
		}
		out.ByName[c.Name] = i
		params := make([]ParamDecl, 0, len(c.Args))
		names := make([]string, 0, len(c.Args))
		for _, a := range c.Args {
			params = append(params, ParamDecl{Name: a.Name, Kind: ParamKindFromByte(a.Flag), Checker: a.Kind})
			names = append(names, a.Name)
		}
		out.Commands = append(out.Commands, CommandDecl{Name: c.Name, Params: params, paramNames: names})
	}
	out.Format = fmt
	return out, diag.Diag{}
}

// ParamKindFromByte 是 ParamKind.FromCode 的包级形式。
func ParamKindFromByte(b byte) ParamKind { return ParamNumeric.FromCode(b) }

// Command 按序号取命令声明；越界返回 nil。
func (t *YscmTable) Command(index int) *CommandDecl {
	if index < 0 || index >= len(t.Commands) {
		return nil
	}
	return &t.Commands[index]
}

// IndexOf 按名取序号；未知返回 -1。
func (t *YscmTable) IndexOf(name string) int {
	if i, ok := t.ByName[name]; ok {
		return i
	}
	return -1
}

// Param 按参数序号取声明。
func (t *YscmTable) Param(index, slot int) *ParamDecl {
	c := t.Command(index)
	if c == nil || slot < 0 || slot >= len(c.Params) {
		return nil
	}
	return &c.Params[slot]
}

// Label 是标签记录（引擎 0x10 字节结构；文件尾部 13 字节）。
type Label struct {
	NameBytes []byte
	Name      string
	Hash      uint32
	PC        uint32
	ScriptID  uint16
	BaseA     byte
	BaseB     byte
}

// LabelTable 是 ysl.ybn 标签表（投影 + 字节键索引）。
type LabelTable struct {
	Version uint32
	Labels  []Label
	byName  map[string]int
}

// FromYslLabels 从 format 的标签表投影。
func FromYslLabels(fmt format.YslLabels) (LabelTable, diag.Diag) {
	out := LabelTable{Version: fmt.Version, Labels: make([]Label, 0, len(fmt.Entries)), byName: map[string]int{}}
	for i, e := range fmt.Entries {
		key := string(e.Name)
		if _, dup := out.byName[key]; dup {
			return out, diag.AtTable(diag.Fatal(diag.CodeTableIncomplete, diag.BoundaryTable), "ysl.ybn")
		}
		out.byName[key] = i
		out.Labels = append(out.Labels, Label{
			NameBytes: e.Name, Name: format.DecodeText(e.Name), Hash: e.FieldA,
			PC: e.FieldB, ScriptID: e.ScriptNo, BaseA: e.FieldD, BaseB: e.FieldE,
		})
	}
	return out, diag.Diag{}
}

// GetBytes 按原始字节查（引擎语义：字节级、大小写敏感）。
func (t *LabelTable) GetBytes(name []byte) *Label {
	if i, ok := t.byName[string(name)]; ok {
		return &t.Labels[i]
	}
	return nil
}

// Get 按文本查（仅 ASCII 名等值于字节查；用于测试/诊断）。
func (t *LabelTable) Get(name string) *Label { return t.GetBytes([]byte(name)) }

// Len 是标签数。
func (t *LabelTable) Len() int { return len(t.Labels) }

// VarInit 是 YSVR 初值。
type VarInit struct {
	Kind  byte // 0=无初值 1=i64 2=f64 3=字节串
	Int   int64
	Float float64
	Str   []byte
}

// VarRecord 是 YSVR 一条变量定义记录。
type VarRecord struct {
	Kind      byte
	Group     byte
	ScriptID  uint16
	VarID     uint16
	ValueType byte
	Dims      []uint32
	Init      VarInit
}

// VarImage 是 ysv.ybn 变量镜像。
type VarImage struct {
	Version uint32
	Records []VarRecord
}

// FromVarDecls 从 format 的变量声明投影。
func FromVarDecls(fmt format.VarDecls) VarImage {
	records := make([]VarRecord, 0, len(fmt.Decls))
	for _, d := range fmt.Decls {
		init := VarInit{}
		switch d.Init.Kind {
		case 1:
			init.Kind = 1
			init.Int = d.Init.Int
		case 2:
			init.Kind = 2
			init.Float = d.Init.Float
		case 3:
			init.Kind = 3
			init.Str = d.Init.Str
		}
		records = append(records, VarRecord{
			Kind: d.Kind, Group: d.Flag, ScriptID: d.FileID, VarID: d.Slot,
			ValueType: d.Ty, Dims: d.Dims, Init: init,
		})
	}
	return VarImage{Version: fmt.Version, Records: records}
}

// ElemType 返回记录的值类型（0 = 无初值 → 返回 false）。
func (r *VarRecord) ElemType() (ElemType, bool) { return ElemType(0).FromCode(r.ValueType) }

// InitValue 返回记录的初值（无初值 → false）。
func (r *VarRecord) InitValue() (Value, bool) {
	switch r.Init.Kind {
	case 1:
		return IntValue(r.Init.Int), true
	case 2:
		return FloatValue(r.Init.Float), true
	case 3:
		return StrValue(DecodeStrInit(r.Init.Str)), true
	}
	return Value{}, false
}

// StrInitNeedsEval 报告串初值是否**需要运行核求值**才能得到值。
//
// 官方把串初值当 YSTB 参数数据交给窗口求值器，所以「字面量」只是求值的特例；
// 非字面量形态必须由运行核求值。空串 / 单条 0x4d 字面量 / 解不成合法表达式的
// 字节都不求值（保持既有「原样字节」口径）。
func (r *VarRecord) StrInitNeedsEval() bool {
	if r.Init.Kind != 3 || len(r.Init.Str) == 0 {
		return false
	}
	instrs, err := Decode(r.Init.Str)
	if err.Code != "" {
		return false
	}
	return !(len(instrs) == 1 && instrs[0].Op == 0x4d)
}

// StrInitBytes 返回串初值原始字节。
func (r *VarRecord) StrInitBytes() []byte {
	if r.Init.Kind != 3 {
		return nil
	}
	return r.Init.Str
}

// DecodeStrInit 把 YSVR 字符串初值 → 运行值。
//
// 格式层保留原始字节；其形态是**一条 YSTB 表达式指令**：
// `0x4d('M') + u16 长度 + "文本"`。这里复用表达式层的字面量解码。
func DecodeStrInit(raw []byte) []byte {
	instrs, err := Decode(raw)
	if err.Code != "" || len(instrs) != 1 || instrs[0].Op != 0x4d {
		return raw
	}
	out, derr := DecodeStringLiteral(instrs[0].Payload)
	if derr.Code != "" {
		return raw
	}
	return out
}

// ScriptEntry 是 yst_list.ybn 的一条脚本清单项。
type ScriptEntry struct {
	Index      uint32
	Path       []byte
	FileTime   uint64
	VarCount   uint32
	LabelCount uint32
	TextCount  uint32
}

// RtScriptList 是脚本清单（投影）。
type RtScriptList struct {
	Version uint32
	Entries []ScriptEntry
}

// FromScriptList 从 format 的脚本清单投影。
func FromScriptList(fmt format.ScriptList) RtScriptList {
	entries := make([]ScriptEntry, 0, len(fmt.Entries))
	for _, e := range fmt.Entries {
		entries = append(entries, ScriptEntry{
			Index: e.Index, Path: e.Name, FileTime: e.FileTime,
			VarCount: e.VarCount, LabelCount: e.LabelCount, TextCount: e.TextCount,
		})
	}
	return RtScriptList{Version: fmt.Version, Entries: entries}
}

// TextCount 是脚本号 → 文本条数（SYSTEMINFO[TEXTNUM] 的数据源）。
func (l *RtScriptList) TextCount(scriptID uint16) (uint32, bool) {
	if int(scriptID) >= len(l.Entries) {
		return 0, false
	}
	return l.Entries[scriptID].TextCount, true
}

// PathOf 是脚本号 → 源码路径。
func (l *RtScriptList) PathOf(scriptID uint16) []byte {
	if int(scriptID) >= len(l.Entries) {
		return nil
	}
	return l.Entries[scriptID].Path
}

// --- YSTB 投影 ---

// GroupRec 是一条命令实例（解密后指令索引区的类型化视图）。
type GroupRec struct {
	Opcode      byte
	WindowCount byte
	Param       uint16
}

// WindowRec 是 12 字节窗口记录。
type WindowRec struct {
	Kind   byte
	Flag   byte
	Slot   uint16
	Length uint32
	Offset uint32
}

// FromWindowBytes 由 12 字节构造窗口记录。
func FromWindowBytes(b []byte) WindowRec {
	return WindowRec{
		Kind:   b[0],
		Flag:   b[1],
		Slot:   format.U16At(b, 2),
		Length: format.U32At(b, 4),
		Offset: format.U32At(b, 8),
	}
}

// ScriptFile 是已解码脚本体（区段的类型化视图 + 运行核索引）。
type ScriptFile struct {
	ScriptID uint32
	Version  uint32
	Groups   []GroupRec
	Windows  []WindowRec
	// Commands names each group for bounded startup probes and diagnostics.
	// The loader reads them from the table; the opcode remains the VM key.
	Commands []string
	// Labels is only populated by the tooling entry point ParseScriptFile.
	Labels        []LabelRef
	firstWin      []int
	pool          []byte
	part4         []byte
	codeOffs      []uint32
	windowOffsets []uint32
	// A codec probe can cache a decoded script before the VM enters it.
	runtimePrepared bool
}

// LabelRef 是一条静态标签引用（名字 + 所在组下标）。
type LabelRef struct {
	Name  string
	Group uint32
}

// ParseScriptFile 解析单个 yst%05d.ybn（V5 或 V2；table 供 V2 按名识别 RETURNCODE）。
//
// 解密后走 format.DecodeWithCodec 的**严格、codec 感知**解码：标签名是脚本
// codec 的字节，用错 codec 会让静态标签引用失配（症状是"标签不存在"）。
// 解码同时收集静态标签引用；组/窗口记录从同一份解密区段投影。
func ParseScriptFile(scriptID uint32, data []byte, key *[4]byte, table *format.CommandTable) (ScriptFile, diag.Diag) {
	return parseScriptFileWithCodec(scriptID, data, key, table, format.CodecCp932)
}

// parseScriptFileWithCodec 是 ParseScriptFile 的 codec 感知版本。
func parseScriptFileWithCodec(scriptID uint32, data []byte, key *[4]byte, table *format.CommandTable, codec format.Codec) (ScriptFile, diag.Diag) {
	origin := fmt.Sprintf("ysbin/yst%05d.ybn", scriptID)
	segs, d := format.DecryptSegmentsWithTable(data, key, table, origin)
	if d.Code != "" {
		return ScriptFile{}, wrapTable(origin, d)
	}
	out, sd := scriptFromFile(scriptID, segs)
	if sd.Code != "" {
		return out, sd
	}
	// 严格 codec 解码：收集命令名与静态标签引用；任何标签解码失败都向上传播。
	decoded, dd := format.DecodeWithCodec(&segs, scriptID, table, codec, origin)
	if dd.Code != "" {
		return out, wrapTable(origin, dd)
	}
	out.Commands = make([]string, len(decoded.Groups))
	for i := range decoded.Groups {
		out.Commands[i] = decoded.Groups[i].Command
	}
	for _, ref := range decoded.Labels.Entries {
		out.Labels = append(out.Labels, LabelRef{Name: ref.Name, Group: ref.Group})
	}
	return out, diag.Diag{}
}

func scriptFromFile(scriptID uint32, segs format.Segments) (ScriptFile, diag.Diag) {
	count := int(segs.Count)
	out := ScriptFile{
		ScriptID: scriptID,
		Version:  segs.Version,
		Groups:   make([]GroupRec, 0, count),
		firstWin: make([]int, 0, count),
	}
	acc := 0
	for i := 0; i < count; i++ {
		base := i * 4
		if base+4 > len(segs.Inst) {
			return out, diag.AtData(diag.Fatal(diag.CodeCount, diag.BoundaryFormat), "", 8, "指令区长度不足")
		}
		g := GroupRec{Opcode: segs.Inst[base], WindowCount: segs.Inst[base+1], Param: format.U16At(segs.Inst, base+2)}
		out.firstWin = append(out.firstWin, acc)
		acc += int(g.WindowCount)
		out.Groups = append(out.Groups, g)
	}
	for i := 0; i+12 <= len(segs.ArgsIndex); i += 12 {
		out.Windows = append(out.Windows, FromWindowBytes(segs.ArgsIndex[i:i+12]))
	}
	if isCommercial5xx(segs.Version) {
		for _, w := range out.Windows {
			if uint64(w.Offset) < uint64(len(segs.ArgsData)) {
				out.windowOffsets = append(out.windowOffsets, w.Offset)
			}
		}
		sort.Slice(out.windowOffsets, func(i, j int) bool { return out.windowOffsets[i] < out.windowOffsets[j] })
	}
	out.codeOffs = segs.CodeOffsets
	dataEnd := len(segs.ArgsData)
	out.pool = append(segs.ArgsData, segs.LineNumbers...)
	out.part4 = out.pool[dataEnd:]
	return out, diag.Diag{}
}

// GroupCount 是组数。
func (s *ScriptFile) GroupCount() int { return len(s.Groups) }

// Group 按 pc 取组记录。
func (s *ScriptFile) Group(pc int) *GroupRec {
	if pc < 0 || pc >= len(s.Groups) {
		return nil
	}
	return &s.Groups[pc]
}

// GroupWindows 是某组的窗口记录切片。
func (s *ScriptFile) GroupWindows(pc int) []WindowRec {
	if pc < 0 || pc >= len(s.firstWin) {
		return nil
	}
	start := s.firstWin[pc]
	n := int(s.Groups[pc].WindowCount)
	if start+n > len(s.Windows) {
		return nil
	}
	return s.Windows[start : start+n]
}

// WindowPayload 是窗口载荷（共享池切片；越界返回 nil）。
func (s *ScriptFile) WindowPayload(w *WindowRec) []byte {
	start, end := uint64(w.Offset), uint64(w.Offset)+uint64(w.Length)
	if end > uint64(len(s.pool)) {
		return nil
	}
	return s.pool[start:end]
}

// windowWithTail exposes the bytes this 5xx window can borrow to complete a
// string. The next window (including a zero-length one) and the source-line
// table are hard limits; do not treat their bytes as part of a string.
func (s *ScriptFile) windowWithTail(rec WindowRec, strict []byte) []byte {
	start := int(rec.Offset) // WindowPayload already bounds-checked it.
	limit := len(s.pool) - len(s.part4)
	if i := sort.Search(len(s.windowOffsets), func(i int) bool { return s.windowOffsets[i] > rec.Offset }); i < len(s.windowOffsets) {
		limit = min(limit, int(s.windowOffsets[i]))
	}
	return s.pool[start:max(limit, start+len(strict))]
}

// Part4 是数据区 B 的原始字节。
func (s *ScriptFile) Part4() []byte { return s.part4 }

// Pool 是共享池原始字节。
func (s *ScriptFile) Pool() []byte { return s.pool }

// SourcePosition 是脚本内源码位置（task+0x38 起按 pc 取 dword）。
func (s *ScriptFile) SourcePosition(pc int) (uint32, bool) {
	off := pc * 4
	if off+4 > len(s.part4) {
		return 0, false
	}
	return format.U32At(s.part4, off), true
}

// IsV2 报告是否为 V2 布局。
func (s *ScriptFile) IsV2() bool { return format.IsV2(s.Version) }

// PCForCodeOffset 是 V2 的 code 段字节偏移 → 组下标（只认指令起点）。
func (s *ScriptFile) PCForCodeOffset(offset uint32) (uint32, bool) {
	i := sort.Search(len(s.codeOffs), func(i int) bool { return s.codeOffs[i] >= offset })
	if i < len(s.codeOffs) && s.codeOffs[i] == offset {
		return uint32(i), true
	}
	return 0, false
}

// CodeOffsetAt 是 V2 的组下标 → code 段字节偏移（DIV-RT-084 的**写侧**换算）。
//
// 返回 false 表示该脚本没有 code 偏移表（V5：官方线格式的 pc 单位没有同等
// 证据，调用方必须原样透传组下标）或 pc 越界。与参考 `code_offset_at` 同口径。
func (s *ScriptFile) CodeOffsetAt(pc uint32) (uint32, bool) {
	if int(pc) >= len(s.codeOffs) {
		return 0, false
	}
	return s.codeOffs[pc], true
}

// PCForCodeOffsetCovering 是 V2 的 code 段字节偏移 → 组下标；偏移不在指令
// 起点时取**覆盖它的组**（DIV-RT-084 的**读侧**换算）。
//
// 官方执行位（SCRIPTPOS 的 pc 与 IF/GOSUB/LOOP 帧位）存的是 code 字节偏移；
// 内核执行期只消费组下标。官方档落到组中段时按覆盖组恢复，不丢位置也不崩。
// 返回 false = 偏移早于首指令（没有任何组覆盖它）。
func (s *ScriptFile) PCForCodeOffsetCovering(offset uint32) (uint32, bool) {
	i := sort.Search(len(s.codeOffs), func(i int) bool { return s.codeOffs[i] >= offset })
	switch {
	case i < len(s.codeOffs) && s.codeOffs[i] == offset:
		return uint32(i), true
	case i == 0:
		return 0, false
	default:
		return uint32(i - 1), true
	}
}

// --- 装配 ---

// BootTables 是启动所需全部表。
type BootTables struct {
	Yscm    YscmTable
	Labels  LabelTable
	Vars    VarImage
	Scripts RtScriptList
	Config  format.Yscf
	// Ycd 是工程自带 `system/YSCom/YSCom.ycd`（可选：商业发行版不带编译器）。
	Ycd *YcdTable
	// SysVars 是系统变量 ABI 表（顺序即 id）。来源二选一：
	// 工程 ycd（一手）→ 内嵌 ABI 族（按 ysv 指纹选）。两条来源都用工程
	// 自己的 ysv.ybn 逐项校验（DIV-RT-016）。
	SysVars SysVarTable
}

// TableSet 是表集合 + 已解码脚本。缺表即拒绝启动（A5）。
type TableSet struct {
	Boot        BootTables
	Scripts     map[uint32]*ScriptFile
	ScriptPaths map[uint32][]byte
	Key         [4]byte
}

// LoadTables 从数据源装载全部表（单根）。
//
// ysbin/ 固定为编译产物目录（引擎 sprintf("ysbin\\yst%05d.ybn")）——这是
// **协议路径**，不是游戏常量。缺任一张表 → table.missing，装载失败。
func LoadTables(src vfs.DataSource, key [4]byte) (TableSet, diag.Diag) {
	commands, d := LoadCommandTable(src)
	if d.Code != "" {
		return TableSet{}, d
	}
	return loadTablesWithCommands(src, nil, key, commands)
}

// LoadTablesWithAux 是双根装载：编译产物在 `src`，编译器表
// （`system/YSCom/YSCom.ycd`）先试 `src`、再试 `aux`（工程根 / SDK 目录）。
//
// 现实布局：`<project>/data/ysbin/*.ybn` + `<project>/system/YSCom/YSCom.ycd`，
// 或官方 SDK `<sdk>/システム/data/...` + `<sdk>/システム/system/YSCom/`。
// 与参考 `yu-rt/src/tables.rs:762-836` 的 `load_from` 同序。
func LoadTablesWithAux(src, aux vfs.DataSource, key [4]byte) (TableSet, diag.Diag) {
	commands, d := LoadCommandTable(src)
	if d.Code != "" {
		return TableSet{}, d
	}
	return loadTablesWithCommands(src, aux, key, commands)
}

// LoadCommandTable 先读命令表。宿主可用命令数校验剧本密钥，再把同一张表交给 Boot。
func LoadCommandTable(src vfs.DataSource) (format.CommandTable, diag.Diag) {
	const path = "ysbin/ysc.ybn"
	raw, d := readRaw(src, path)
	if d.Code != "" {
		return format.CommandTable{}, d
	}
	commands, d := format.ParseCommandTable(raw, path)
	if d.Code != "" {
		return format.CommandTable{}, wrapTable("ysc.ybn", d)
	}
	return commands, diag.Diag{}
}

func loadTablesWithCommands(src, aux vfs.DataSource, key [4]byte, yscmFmt format.CommandTable) (TableSet, diag.Diag) {
	var out TableSet
	load := func(path string) ([]byte, diag.Diag) { return readRaw(src, path) }

	yscm, d := FromCommandTable(yscmFmt)
	if d.Code != "" {
		return out, d
	}

	rawYsl, d := load("ysbin/ysl.ybn")
	if d.Code != "" {
		return out, d
	}
	labelsFmt, d := format.ParseYslLabels(rawYsl, "ysbin/ysl.ybn")
	if d.Code != "" {
		return out, wrapTable("ysl.ybn", d)
	}
	labels, d := FromYslLabels(labelsFmt)
	if d.Code != "" {
		return out, d
	}
	// V2 的 ysl.FieldB 是 code 段字节偏移，不是指令下标；装载期建立偏移集合后换算。
	if format.IsV2(labels.Version) {
		if d := convertV2Labels(src, &labels, &yscmFmt, key); d.Code != "" {
			return out, d
		}
	}

	rawYsv, d := load("ysbin/ysv.ybn")
	if d.Code != "" {
		return out, d
	}
	varsFmt, d := format.ParseVarDecls(rawYsv, "ysbin/ysv.ybn")
	if d.Code != "" {
		return out, wrapTable("ysv.ybn", d)
	}
	vars := FromVarDecls(varsFmt)

	rawYstl, d := load("ysbin/yst_list.ybn")
	if d.Code != "" {
		return out, d
	}
	scriptsFmt, d := format.ParseScriptList(rawYstl, "ysbin/yst_list.ybn")
	if d.Code != "" {
		return out, wrapTable("yst_list.ybn", d)
	}

	rawYscf, d := load("ysbin/yscfg.ybn")
	if d.Code != "" {
		return out, d
	}
	configFmt, d := format.ParseYscf(rawYscf, "ysbin/yscfg.ybn")
	if d.Code != "" {
		return out, wrapTable("yscfg.ybn", d)
	}

	// 编译器定义（可选）：商业发行版不带它。顺序 = src 先、aux 后
	// （参考 yu-rt/src/tables.rs:807-820）。
	ycd, sysvars, d := loadYcdSysVars(src, aux, vars)
	if d.Code != "" {
		return out, d
	}

	out.Boot = BootTables{
		Yscm:    yscm,
		Labels:  labels,
		Vars:    vars,
		Scripts: FromScriptList(scriptsFmt),
		Config:  configFmt,
		Ycd:     ycd,
		SysVars: sysvars,
	}
	out.Scripts = map[uint32]*ScriptFile{}
	out.ScriptPaths = map[uint32][]byte{}
	for _, e := range out.Boot.Scripts.Entries {
		out.ScriptPaths[e.Index] = e.Path
	}
	out.Key = key
	return out, diag.Diag{}
}

// loadYcdSysVars 定位并装载 `system/YSCom/YSCom.ycd`，产出系统变量 ABI 表。
//
// 顺序与参考 `yu-rt/src/tables.rs:807-836` 一致：
//  1. 先读 src（单根工程 / SDK 同根布局）；
//  2. src 缺失再读 aux（工程根 / SDK 目录）；
//  3. 两处都没有 ⇒ 商业发行版常态，返回 (nil, 内嵌 ABI 族按 ysv 指纹选表)；
//  4. ycd 命中 ⇒ 用工程 ysv 逐项校验（DIV-RT-016）；不符 = Fatal。
//
// 注意「src 先、aux 后」是**查找顺序**，不是挂载优先级：主数据源（src）本身
// 已包含散盘工程根（会话把游戏目录作为散盘层挂上），所以开发工程的
// `system/YSCom/YSCom.ycd` 在 src 就能命中；aux 只服务「编译产物在 data/、
// 编译器表在工程根」的双根形态。
//
// 单根路径下 aux == nil，等价于「只试 src」。
func loadYcdSysVars(src, aux vfs.DataSource, vars VarImage) (*YcdTable, SysVarTable, diag.Diag) {
	const ycdPath = "system/YSCom/YSCom.ycd"
	readAux := func(ds vfs.DataSource, origin string) ([]byte, string, bool) {
		if ds == nil {
			return nil, "", false
		}
		raw, d := readRaw(ds, ycdPath)
		if d.Code != "" {
			return nil, "", false
		}
		return raw, origin, true
	}
	raw, origin, ok := readAux(src, ycdPath)
	if !ok {
		// 与参考一致：aux 缺失不是错误（商业发行版/单根无 aux 都走这里）。
		raw, origin, ok = readAux(aux, ycdPath+" (aux)")
	}
	if !ok {
		// 无编译器定义：按 ysv 指纹从内嵌 ABI 族选表（缺表拒启只在
		// ysv 本身缺失时由 load() 报，这里 vars 必然非空）。
		table, d := LoadSysVarABI(&vars)
		return nil, table, d
	}
	ycd, d := ParseYcd(raw, origin)
	if d.Code != "" {
		return nil, SysVarTable{}, d
	}
	table, d := LoadSysVarABIFromYcd(ycd, origin, raw, &vars)
	if d.Code != "" {
		return nil, SysVarTable{}, d
	}
	return ycd, *table, diag.Diag{}
}

// LoadScript 按需装载脚本（ysbin/yst%05d.ybn）。
func (t *TableSet) LoadScript(src vfs.DataSource, scriptID uint32) (*ScriptFile, diag.Diag) {
	if sf, ok := t.Scripts[scriptID]; ok {
		return sf, diag.Diag{}
	}
	path := fmt.Sprintf("ysbin/yst%05d.ybn", scriptID)
	raw, d := readRaw(src, path)
	if d.Code != "" {
		return nil, d
	}
	segs, d := format.DecryptSegmentsWithTable(raw, &t.Key, &t.Boot.Yscm.Format, path)
	if d.Code != "" {
		return nil, wrapTable(path, d)
	}
	sf, d := scriptFromFile(scriptID, segs)
	if d.Code != "" {
		return nil, d
	}
	// Runtime jumps use the project's raw YSLB keys. Strictly decoding
	// static labels is a tooling concern, not a boot prerequisite; otherwise
	// probing before the final codec is chosen can reject a valid script.
	sf.Commands = make([]string, len(sf.Groups))
	for i, group := range sf.Groups {
		c := t.Boot.Yscm.Command(int(group.Opcode))
		if c == nil {
			return nil, wrapTable(path, diag.AtData(diag.Fatal(diag.CodeYbnOpcode, diag.BoundaryFormat), path, i,
				"指令 %d 的序号 %d 超出工程命令表", i, group.Opcode))
		}
		sf.Commands[i] = c.Name
	}
	t.Scripts[scriptID] = &sf
	return &sf, diag.Diag{}
}

// Script 返回已装载的脚本。
func (t *TableSet) Script(scriptID uint32) *ScriptFile { return t.Scripts[scriptID] }

// ScriptPath 是脚本的源码路径（诊断用）。
func (t *TableSet) ScriptPath(scriptID uint32) string {
	if p, ok := t.ScriptPaths[scriptID]; ok {
		return format.DecodeText(p)
	}
	return fmt.Sprintf("yst%05d.ybn", scriptID)
}

// convertV2Labels 是 V2 的 ysl.FieldB（code 段字节偏移）→ 组下标。
func convertV2Labels(src vfs.DataSource, labels *LabelTable, table *format.CommandTable, key [4]byte) diag.Diag {
	offsetsByScript := map[uint16][]uint32{}
	for i := range labels.Labels {
		label := &labels.Labels[i]
		offsets, ok := offsetsByScript[label.ScriptID]
		if !ok {
			path := fmt.Sprintf("ysbin/yst%05d.ybn", label.ScriptID)
			raw, d := readRaw(src, path)
			if d.Code != "" {
				return d
			}
			var err diag.Diag
			offsets, err = format.V2CodeOffsets(raw, &key, table, path)
			if err.Code != "" {
				return wrapTable(path, err)
			}
			offsetsByScript[label.ScriptID] = offsets
		}
		pc := sort.Search(len(offsets), func(i int) bool { return offsets[i] >= label.PC })
		if pc >= len(offsets) || offsets[pc] != label.PC {
			return diag.AtTable(diag.Fatal(diag.CodeTableIncomplete, diag.BoundaryTable), "ysl.ybn")
		}
		label.PC = uint32(pc)
	}
	return diag.Diag{}
}

func readRaw(src vfs.DataSource, path string) ([]byte, diag.Diag) {
	key, d := vfs.NewLookupKey([]byte(path), format.CodecCp932)
	if d.Code != "" {
		return nil, diag.CausedBy(diag.Fatal(diag.CodeTableMissing, diag.BoundaryTable), d)
	}
	raw, d := src.Open(key)
	if d.Code != "" {
		return nil, diag.CausedBy(diag.Fatal(diag.CodeTableMissing, diag.BoundaryTable), d)
	}
	return raw, diag.Diag{}
}

// wrapTable 把 format 诊断包装成对外表码（魔数不符 = table.bad_magic，
// 其余结构缺陷 = table.incomplete），原始诊断整体进 causes。
func wrapTable(what string, cause diag.Diag) diag.Diag {
	code := diag.CodeTableIncomplete
	if cause.Code == diag.CodeMagic {
		code = diag.CodeTableBadMagic
	}
	return diag.CausedBy(diag.AtTable(diag.Fatal(code, diag.BoundaryTable), what), cause)
}
