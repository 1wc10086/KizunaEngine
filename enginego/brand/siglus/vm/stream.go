package vm

// SceneStream：单个场景 chunk 的字节流解释器（crates/siglus_scene_vm/src/
// scene_stream.rs 的 Go 移植）。
//
// 一个 SCN chunk 由 S_tnm_scn_header（33 个 i32）开头，后面跟着指令流、字符串
// 表、标签表、属性/命令名表。VM 只把 PC（指令流里的字节偏移）当状态，所有
// 跳转都是"标签表 → 偏移"。
//
// 这里的实现刻意把所有切片共享同一个 Chunk：Scene.pck 重建后整个包是一块
// 连续内存，逐场景拷贝会把常驻内存翻倍。

import (
	"container/heap"
	"errors"
	"fmt"
	"unicode/utf16"
)

var (
	ErrStreamShort   = errors.New("scn: chunk too short for header")
	ErrStreamBounds  = errors.New("scn: stream out of bounds")
	ErrStreamPC      = errors.New("scn: prg_cntr out of bounds")
	ErrStreamStrID   = errors.New("scn: str_id out of range")
	ErrStreamStrData = errors.New("scn: str data out of bounds")
	ErrStreamLabel   = errors.New("scn: label out of range")
	ErrStreamCmd     = errors.New("scn: scn_cmd out of range")
	ErrStreamArgForm = errors.New("scn: negative arg_cnt")
)

// ScnHeader 是 33 个 i32 的结构化视图。字段顺序即文件布局（见 spec 03 §2.1）。
type ScnHeader struct {
	HeaderSize               int32
	ScnOfs                   int32
	ScnSize                  int32
	StrIndexListOfs          int32
	StrIndexCnt              int32
	StrListOfs               int32
	StrCnt                   int32
	LabelListOfs             int32
	LabelCnt                 int32
	ZLabelListOfs            int32
	ZLabelCnt                int32
	CmdLabelListOfs          int32
	CmdLabelCnt              int32
	ScnPropListOfs           int32
	ScnPropCnt               int32
	ScnPropNameIndexListOfs  int32
	ScnPropNameIndexCnt      int32
	ScnPropNameListOfs       int32
	ScnPropNameCnt           int32
	ScnCmdListOfs            int32
	ScnCmdCnt                int32
	ScnCmdNameIndexListOfs   int32
	ScnCmdNameIndexCnt       int32
	ScnCmdNameListOfs        int32
	ScnCmdNameCnt            int32
	CallPropNameIndexListOfs int32
	CallPropNameIndexCnt     int32
	CallPropNameListOfs      int32
	CallPropNameCnt          int32
	NamaeListOfs             int32
	NamaeCnt                 int32
	ReadFlagListOfs          int32
	ReadFlagCnt              int32
}

const scnHeaderFields = 33

func readScnHeader(chunk []byte) (ScnHeader, error) {
	if len(chunk) < scnHeaderFields*4 {
		return ScnHeader{}, ErrStreamShort
	}
	var w [scnHeaderFields]int32
	for i := range w {
		w[i] = int32(uint32(chunk[i*4]) | uint32(chunk[i*4+1])<<8 | uint32(chunk[i*4+2])<<16 | uint32(chunk[i*4+3])<<24)
	}
	return ScnHeader{
		HeaderSize: w[0], ScnOfs: w[1], ScnSize: w[2],
		StrIndexListOfs: w[3], StrIndexCnt: w[4], StrListOfs: w[5], StrCnt: w[6],
		LabelListOfs: w[7], LabelCnt: w[8],
		ZLabelListOfs: w[9], ZLabelCnt: w[10],
		CmdLabelListOfs: w[11], CmdLabelCnt: w[12],
		ScnPropListOfs: w[13], ScnPropCnt: w[14],
		ScnPropNameIndexListOfs: w[15], ScnPropNameIndexCnt: w[16],
		ScnPropNameListOfs: w[17], ScnPropNameCnt: w[18],
		ScnCmdListOfs: w[19], ScnCmdCnt: w[20],
		ScnCmdNameIndexListOfs: w[21], ScnCmdNameIndexCnt: w[22],
		ScnCmdNameListOfs: w[23], ScnCmdNameCnt: w[24],
		CallPropNameIndexListOfs: w[25], CallPropNameIndexCnt: w[26],
		CallPropNameListOfs: w[27], CallPropNameCnt: w[28],
		NamaeListOfs: w[29], NamaeCnt: w[30],
		ReadFlagListOfs: w[31], ReadFlagCnt: w[32],
	}, nil
}

// SceneStream 是单个场景的执行视图。
type SceneStream struct {
	Chunk        []byte
	Header       ScnHeader
	Scn          []byte
	StrIndexList []byte
	StrList      []byte
	LabelList    []byte
	ZLabelList   []byte

	ScnPropNameMap  map[uint32]string
	ScnCmdNameMap   map[uint32]string
	CallPropNameMap map[uint32]string

	// CommandReadFlags 仅当旧/新编译器 ABI 能被唯一判定时非 nil（见 readflag.go）。
	CommandReadFlags map[int]int32
	Resolved         bool

	StringCodec formatSceneCodec
	PC          int

	// strCache 是最近解码过的字符串（脚本常重复引用同一 str_id，例如姓名
	// 占位与固定台词）。按"字符串编号 → 文本"缓存，上限 256 条。
	strCache map[uint32]string
}

// NewSceneStream 解析 chunk 并建立所有子视图。
func NewSceneStream(chunk []byte, codec formatSceneCodec) (*SceneStream, error) {
	h, err := readScnHeader(chunk)
	if err != nil {
		return nil, err
	}
	clamp := func(v int32) int {
		if v < 0 {
			return 0
		}
		return int(v)
	}
	scnOfs, scnSize := clamp(h.ScnOfs), clamp(h.ScnSize)
	if scnOfs+scnSize > len(chunk) {
		return nil, ErrStreamBounds
	}
	s := &SceneStream{
		Chunk: chunk, Header: h, Scn: chunk[scnOfs : scnOfs+scnSize],
		StringCodec: codec, PC: 0,
	}
	siOfs, siCnt := clamp(h.StrIndexListOfs), clamp(h.StrIndexCnt)
	if siOfs+siCnt*8 > len(chunk) {
		return nil, ErrStreamBounds
	}
	s.StrIndexList = chunk[siOfs : siOfs+siCnt*8]
	if ofs := clamp(h.StrListOfs); ofs <= len(chunk) {
		s.StrList = chunk[ofs:]
	}
	lOfs, lCnt := clamp(h.LabelListOfs), clamp(h.LabelCnt)
	if lOfs+lCnt*4 > len(chunk) {
		return nil, ErrStreamBounds
	}
	s.LabelList = chunk[lOfs : lOfs+lCnt*4]
	zOfs, zCnt := clamp(h.ZLabelListOfs), clamp(h.ZLabelCnt)
	if zOfs+zCnt*4 > len(chunk) {
		return nil, ErrStreamBounds
	}
	s.ZLabelList = chunk[zOfs : zOfs+zCnt*4]

	s.ScnPropNameMap = readIndexedUTF16NameMap(chunk, clamp(h.ScnPropNameIndexListOfs), clamp(h.ScnPropNameCnt), clamp(h.ScnPropNameListOfs))
	s.ScnCmdNameMap = readIndexedUTF16NameMap(chunk, clamp(h.ScnCmdNameIndexListOfs), clamp(h.ScnCmdNameCnt), clamp(h.ScnCmdNameListOfs))
	s.CallPropNameMap = readIndexedUTF16NameMap(chunk, clamp(h.CallPropNameIndexListOfs), clamp(h.CallPropNameCnt), clamp(h.CallPropNameListOfs))
	s.CommandReadFlags, s.Resolved = resolveCommandReadFlags(s.Scn, chunk, &h)
	s.strCache = make(map[uint32]string, 64)
	return s, nil
}

// readIndexedUTF16NameMap 读 [offset,size] 索引 + UTF-16 名字表。
func readIndexedUTF16NameMap(chunk []byte, indexOfs, count, listOfs int) map[uint32]string {
	out := make(map[uint32]string, count)
	if count <= 0 || indexOfs+count*8 > len(chunk) || listOfs > len(chunk) {
		return out
	}
	for i := 0; i < count; i++ {
		off := int(int32(uint32(chunk[indexOfs+i*8]) | uint32(chunk[indexOfs+i*8+1])<<8 |
			uint32(chunk[indexOfs+i*8+2])<<16 | uint32(chunk[indexOfs+i*8+3])<<24))
		size := int(int32(uint32(chunk[indexOfs+i*8+4]) | uint32(chunk[indexOfs+i*8+5])<<8 |
			uint32(chunk[indexOfs+i*8+6])<<16 | uint32(chunk[indexOfs+i*8+7])<<24))
		if off < 0 || size < 0 {
			continue
		}
		byteOff := listOfs + off*2
		byteEnd := byteOff + size*2
		if byteEnd > len(chunk) {
			continue
		}
		words := make([]uint16, 0, size)
		for j := 0; j < size; j++ {
			w := uint16(chunk[byteOff+j*2]) | uint16(chunk[byteOff+j*2+1])<<8
			if w == 0 {
				break
			}
			words = append(words, w)
		}
		name := string(utf16.Decode(words))
		if name != "" {
			out[uint32(i)] = name
		}
	}
	return out
}

// --- 字节读取 ---------------------------------------------------------------

func (s *SceneStream) popU8() (uint8, error) {
	if s.PC < 0 || s.PC >= len(s.Scn) {
		return 0, ErrStreamPC
	}
	v := s.Scn[s.PC]
	s.PC++
	return v, nil
}

func (s *SceneStream) popI32() (int32, error) {
	if s.PC < 0 || s.PC+4 > len(s.Scn) {
		return 0, ErrStreamPC
	}
	v := int32(uint32(s.Scn[s.PC]) | uint32(s.Scn[s.PC+1])<<8 | uint32(s.Scn[s.PC+2])<<16 | uint32(s.Scn[s.PC+3])<<24)
	s.PC += 4
	return v, nil
}

// SetPC 设置指令指针（越界拒绝：PC 越过指令流末尾说明跳转表损坏）。
func (s *SceneStream) SetPC(p int) error {
	if p < 0 || p > len(s.Scn) {
		return ErrStreamPC
	}
	s.PC = p
	return nil
}

// JumpToLabel 跳到标签偏移。标签表条目是相对指令流起点的 i32。
func (s *SceneStream) JumpToLabel(n int32) error {
	cnt := int(s.Header.LabelCnt)
	if n < 0 || int(n) >= cnt || len(s.LabelList) < (int(n)+1)*4 {
		return ErrStreamLabel
	}
	off := int(int32(uint32(s.LabelList[n*4]) | uint32(s.LabelList[n*4+1])<<8 |
		uint32(s.LabelList[n*4+2])<<16 | uint32(s.LabelList[n*4+3])<<24))
	if off < 0 {
		off = 0
	}
	return s.SetPC(off)
}

// JumpToZLabel 跳到 z 标签（剧情分支用的第二张表）。
func (s *SceneStream) JumpToZLabel(n int32) error {
	cnt := int(s.Header.ZLabelCnt)
	if n < 0 || int(n) >= cnt || len(s.ZLabelList) < (int(n)+1)*4 {
		return ErrStreamLabel
	}
	off := int(int32(uint32(s.ZLabelList[n*4]) | uint32(s.ZLabelList[n*4+1])<<8 |
		uint32(s.ZLabelList[n*4+2])<<16 | uint32(s.ZLabelList[n*4+3])<<24))
	if off < 0 {
		off = 0
	}
	return s.SetPC(off)
}

// ScnCmdOffset 返回第 cmdNo 个场景用户命令的指令偏移。
func (s *SceneStream) ScnCmdOffset(cmdNo int32) (int, error) {
	cnt := int(s.Header.ScnCmdCnt)
	if cmdNo < 0 || int(cmdNo) >= cnt {
		return 0, ErrStreamCmd
	}
	ofs := int(s.Header.ScnCmdListOfs) + int(cmdNo)*4
	if ofs+4 > len(s.Chunk) {
		return 0, ErrStreamCmd
	}
	off := int(int32(uint32(s.Chunk[ofs]) | uint32(s.Chunk[ofs+1])<<8 |
		uint32(s.Chunk[ofs+2])<<16 | uint32(s.Chunk[ofs+3])<<24))
	if off < 0 {
		off = 0
	}
	if off > len(s.Scn) {
		return 0, ErrStreamCmd
	}
	return off, nil
}

// NextScnCmdOffsetAfter 返回大于 start 的最小场景命令偏移（Rust
// next_scn_cmd_offset_after）；无则 found=false。任一表项越界即报错，与 Rust 一致。
func (s *SceneStream) NextScnCmdOffsetAfter(start int) (int, bool, error) {
	cnt := int(s.Header.ScnCmdCnt)
	next := 0
	found := false
	for i := 0; i < cnt; i++ {
		off, err := s.ScnCmdOffset(int32(i))
		if err != nil {
			return 0, false, err
		}
		if off > start && (!found || off < next) {
			next, found = off, true
		}
	}
	return next, found, nil
}

// GetString 解码第 strID 条剧本字符串。
//
// 异或键按**整个字符串编号**算一次（28807*strID 的低 16 位），不是逐字符
// 变化；这条规则来自原引擎的字符串加密实现，错一位解出来就是乱码。
func (s *SceneStream) GetString(strID uint32) (string, error) {
	if v, ok := s.strCache[strID]; ok {
		return v, nil
	}
	cnt := int(s.Header.StrCnt)
	if int(strID) >= cnt {
		return "", ErrStreamStrID
	}
	at := int(strID) * 8
	if at+8 > len(s.StrIndexList) {
		return "", ErrStreamStrID
	}
	off := int(int32(uint32(s.StrIndexList[at]) | uint32(s.StrIndexList[at+1])<<8 |
		uint32(s.StrIndexList[at+2])<<16 | uint32(s.StrIndexList[at+3])<<24))
	size := int(int32(uint32(s.StrIndexList[at+4]) | uint32(s.StrIndexList[at+5])<<8 |
		uint32(s.StrIndexList[at+6])<<16 | uint32(s.StrIndexList[at+7])<<24))
	if off < 0 {
		off = 0
	}
	if size < 0 {
		size = 0
	}
	byteOff := off * 2
	byteEnd := byteOff + size*2
	if byteEnd > len(s.StrList) {
		return "", ErrStreamStrData
	}
	// 异或键按**整个字符串编号**算一次（28807*strID 的低 16 位）。
	key := sceneStringXorKey(strID)
	words := make([]uint16, 0, size)
	for j := 0; j < size; j++ {
		w := uint16(s.StrList[byteOff+j*2]) | uint16(s.StrList[byteOff+j*2+1])<<8
		if s.StringCodec == sceneCodecXor {
			w ^= key
		}
		if w == 0 {
			break
		}
		words = append(words, w)
	}
	out := string(utf16.Decode(words))
	if len(s.strCache) < 256 {
		s.strCache[strID] = out
	}
	return out, nil
}

// PopStr 弹出一个 i32 字符串编号并解码。
func (s *SceneStream) PopStr() (string, error) {
	id, err := s.popI32()
	if err != nil {
		return "", err
	}
	if id < 0 {
		return "", nil
	}
	return s.GetString(uint32(id))
}

// --- 静态扫描 ---------------------------------------------------------------

// InsnKind 是 scanInstruction 的结果类别。
type InsnKind uint8

const (
	InsnOther InsnKind = iota
	InsnText           // 带 read-flag 编号
	InsnCommand
)

// scanArgList 跳过"参数 form 列表"：i32 count + count 个 form，FM_LIST 递归。
//
// 递归深度上限 64：损坏的字节流可以构造无限嵌套的 FM_LIST，必须拒绝而不是
// 让栈溢出。
func scanArgList(scn []byte, pc int, depth int) (int, error) {
	if depth > 64 {
		return 0, ErrStreamArgForm
	}
	if pc+4 > len(scn) {
		return 0, ErrStreamBounds
	}
	cnt := int(int32(uint32(scn[pc]) | uint32(scn[pc+1])<<8 | uint32(scn[pc+2])<<16 | uint32(scn[pc+3])<<24))
	pc += 4
	if cnt < 0 {
		return 0, ErrStreamArgForm
	}
	for i := 0; i < cnt; i++ {
		if pc+4 > len(scn) {
			return 0, ErrStreamBounds
		}
		form := int32(uint32(scn[pc]) | uint32(scn[pc+1])<<8 | uint32(scn[pc+2])<<16 | uint32(scn[pc+3])<<24)
		pc += 4
		if form == FM_LIST {
			var err error
			pc, err = scanArgList(scn, pc, depth+1)
			if err != nil {
				return 0, err
			}
		}
	}
	return pc, nil
}

// ScanInstruction 计算 pc 处指令的下一条 PC、下一条指令所处的行号与类别。
//
// lineNo 传入"当前行"；NL 会把行号改成它自带的操作数，其余指令保持不变。
// read-flag 布局求解必须拿到这个行号，否则"同一行内的 flag 序列"无法判定。
func ScanInstruction(scn []byte, pc int, lineNo int32) (next int, nextLine int32, kind InsnKind, flagNo int32, err error) {
	if pc < 0 || pc >= len(scn) {
		return 0, lineNo, InsnOther, 0, ErrStreamPC
	}
	op := scn[pc]
	pc++
	rdI32 := func() (int32, error) {
		if pc+4 > len(scn) {
			return 0, ErrStreamBounds
		}
		v := int32(uint32(scn[pc]) | uint32(scn[pc+1])<<8 | uint32(scn[pc+2])<<16 | uint32(scn[pc+3])<<24)
		pc += 4
		return v, nil
	}
	switch op {
	case CDNL:
		line, err := rdI32()
		return pc, line, InsnOther, 0, err
	case CDPush:
		if _, err := rdI32(); err != nil { // form
			return 0, lineNo, InsnOther, 0, err
		}
		// 编码恒为 form+value 两槽（Rust scan_instruction 同样无条件跳过两槽）。
		if _, err := rdI32(); err != nil { // value
			return 0, lineNo, InsnOther, 0, err
		}
		return pc, lineNo, InsnOther, 0, nil
	case CDPop, CDCopy:
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		return pc, lineNo, InsnOther, 0, nil
	case CDProperty, CDCopyElm, CDElmPoint, CDArg, CDEOF, CDName, CDSelBlockStart, CDSelBlockEnd:
		return pc, lineNo, InsnOther, 0, nil
	case CDDecProp:
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		return pc, lineNo, InsnOther, 0, nil
	case CDGoto, CDGotoTrue, CDGotoFalse:
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		return pc, lineNo, InsnOther, 0, nil
	case CDGosub, CDGosubStr:
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		pc, err = scanArgList(scn, pc, 0)
		return pc, lineNo, InsnOther, 0, err
	case CDReturn:
		pc, err = scanArgList(scn, pc, 0)
		return pc, lineNo, InsnOther, 0, err
	case CDAssign:
		for i := 0; i < 3; i++ {
			if _, err := rdI32(); err != nil {
				return 0, lineNo, InsnOther, 0, err
			}
		}
		return pc, lineNo, InsnOther, 0, nil
	case CDOperate1:
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		if pc >= len(scn) {
			return 0, lineNo, InsnOther, 0, ErrStreamBounds
		}
		return pc + 1, lineNo, InsnOther, 0, nil
	case CDOperate2:
		for i := 0; i < 2; i++ {
			if _, err := rdI32(); err != nil {
				return 0, lineNo, InsnOther, 0, err
			}
		}
		if pc >= len(scn) {
			return 0, lineNo, InsnOther, 0, ErrStreamBounds
		}
		return pc + 1, lineNo, InsnOther, 0, nil
	case CDCommand:
		if _, err := rdI32(); err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		pc, err = scanArgList(scn, pc, 0)
		if err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		namedCnt, err := rdI32()
		if err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		if namedCnt < 0 {
			return 0, lineNo, InsnOther, 0, ErrStreamArgForm
		}
		for i := int32(0); i < namedCnt; i++ {
			if _, err := rdI32(); err != nil {
				return 0, lineNo, InsnOther, 0, err
			}
		}
		if _, err := rdI32(); err != nil { // ret_form
			return 0, lineNo, InsnOther, 0, err
		}
		// read_flag 编号紧跟其后：调用方（read-flag 求解器）负责区分旧/新 ABI。
		return pc, lineNo, InsnCommand, 0, nil
	case CDText:
		rf, err := rdI32()
		if err != nil {
			return 0, lineNo, InsnOther, 0, err
		}
		return pc, lineNo, InsnText, rf, nil
	}
	return 0, lineNo, InsnOther, 0, fmt.Errorf("scn: unknown opcode %#x", op)
}

// InstructionEnd 返回 pc 处指令结束偏移（诊断与宿主用）。
func (s *SceneStream) InstructionEnd(pc int) (int, bool) {
	next, _, kind, _, err := ScanInstruction(s.Scn, pc, 0)
	if err != nil {
		return 0, false
	}
	if kind == InsnCommand && s.CommandReadFlags != nil {
		if _, ok := s.CommandReadFlags[next]; ok {
			next += 4
		}
	}
	if next > len(s.Scn) {
		return 0, false
	}
	return next, true
}

// CommandReadFlagNoAtCurrentPC 返回当前 PC 处命令应有的 read_flag 编号。
func (s *SceneStream) CommandReadFlagNoAtCurrentPC() (int32, bool) {
	if s.CommandReadFlags == nil {
		return 0, false
	}
	v, ok := s.CommandReadFlags[s.PC]
	return v, ok
}

// --- read-flag 布局求解 ------------------------------------------------------

// readFlagStateKey 是 read-flag 求解的状态三元组 (pc, line, next)。
type readFlagStateKey struct {
	pc   int
	line int32
	next int
}

// readFlagStateHeap 按 (pc,line,next) 升序最小堆（Rust BinaryHeap<Reverse> 同序）。
type readFlagStateHeap []readFlagStateKey

func (h readFlagStateHeap) Len() int { return len(h) }
func (h readFlagStateHeap) Less(i, j int) bool {
	a, b := h[i], h[j]
	if a.pc != b.pc {
		return a.pc < b.pc
	}
	if a.line != b.line {
		return a.line < b.line
	}
	return a.next < b.next
}
func (h readFlagStateHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *readFlagStateHeap) Push(x interface{}) { *h = append(*h, x.(readFlagStateKey)) }
func (h *readFlagStateHeap) Pop() interface{} {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

// resolveCommandReadFlags 判定本场景的 CD_COMMAND 是否带 trailing read_flag。
//
// 背景：新旧编译器混用同一份 Scene.pck。旧 ABI 的命令后面没有 read_flag i32，
// 新 ABI 有。不能只看局部字节（`CD_POP FM_VOID` 的字节 03 00 00 00 00 与
// read_flag=3 完全同形），所以原实现把指令序列当 DAG 做"最短路式"扫描：
// 只有当从起点到终点存在**唯一**一条路径、且每个带 flag 的指令都与
// read_flag_list 的行号/编号严格吻合时，才认为布局可判定。
//
// 按 PC 扩展状态，使同一节点的所有前驱先完成路径计数。
func resolveCommandReadFlags(scn, chunk []byte, h *ScnHeader) (map[int]int32, bool) {
	rfCnt := int(h.ReadFlagCnt)
	if rfCnt < 0 {
		return nil, false
	}
	rfOfs := int(h.ReadFlagListOfs)
	if rfOfs < 0 || rfOfs+rfCnt*4 > len(chunk) {
		return nil, false
	}
	// With no flags, every command is known to use the legacy layout.
	// Avoid allocating a graph of every instruction in these scenes.
	if rfCnt == 0 {
		for pc := 0; pc < len(scn); {
			next, _, kind, _, err := ScanInstruction(scn, pc, 0)
			if err != nil || kind == InsnText {
				return nil, false
			}
			pc = next
		}
		return nil, true
	}
	lines := make([]int32, rfCnt)
	for i := range lines {
		at := rfOfs + i*4
		lines[i] = int32(uint32(chunk[at]) | uint32(chunk[at+1])<<8 | uint32(chunk[at+2])<<16 | uint32(chunk[at+3])<<24)
	}

	type stateInfo struct {
		paths    int8 // 1 or 2（饱和为 2）
		pred     readFlagStateKey
		predFlag int32
		hasFlag  bool
	}
	states := make(map[readFlagStateKey]stateInfo, 256)
	start := readFlagStateKey{0, 0, 0}
	states[start] = stateInfo{paths: 1}
	pending := readFlagStateHeap{start}
	heap.Init(&pending)
	complete := int8(0)
	var terminal *readFlagStateKey

	// addState 合并到达同一状态的多条路径。incoming 是**来源状态的路径数**：
	// 合并后路径数饱和到 2，且只有唯一路径（=1）时才保留 pred 供回溯。
	// 传 1 而不是来源路径数是错的：一条已经"不确定"的路径不会因为再走一步
	// 就变确定，接受条件（completePaths==1）会因此误判。
	addState := func(k readFlagStateKey, pred readFlagStateKey, incoming int8, flag int32, hasFlag bool) {
		if info, ok := states[k]; ok {
			merged := info.paths + incoming
			if merged > 2 {
				merged = 2
			}
			if merged != info.paths {
				info.paths = merged
				if merged != 1 {
					// 与 Rust pred=None 一致：多路径状态不再保留回溯前驱。
					info.hasFlag = false
					info.pred = readFlagStateKey{}
					info.predFlag = 0
				}
				states[k] = info
			}
			return
		}
		states[k] = stateInfo{paths: incoming, pred: pred, predFlag: flag, hasFlag: hasFlag}
		heap.Push(&pending, k)
	}
	for len(pending) > 0 {
		// 每条边都推进 PC。按 (pc,line,next) 堆顶取出（与 Rust
		// BinaryHeap<Reverse<State>> 同序），保证其所有入边已合并。
		cur := heap.Pop(&pending).(readFlagStateKey)
		info := states[cur]
		if cur.pc == len(scn) {
			if cur.next == rfCnt {
				complete += info.paths
				if complete > 2 {
					complete = 2
				}
				if info.paths == 1 && complete == 1 {
					term := cur
					terminal = &term
				} else {
					terminal = nil
				}
			}
			continue
		}
		nextPC, nextLine, kind, flag, err := ScanInstruction(scn, cur.pc, cur.line)
		if err != nil {
			continue
		}
		switch kind {
		case InsnText:
			if flag < 0 || int(flag) != cur.next || cur.next >= rfCnt || lines[cur.next] != cur.line {
				continue
			}
			addState(readFlagStateKey{nextPC, nextLine, cur.next + 1}, cur, info.paths, 0, false)
		case InsnCommand:
			addState(readFlagStateKey{nextPC, nextLine, cur.next}, cur, info.paths, 0, false)
			if cur.next < rfCnt && lines[cur.next] == cur.line && nextPC+4 <= len(scn) {
				v := int32(uint32(scn[nextPC]) | uint32(scn[nextPC+1])<<8 | uint32(scn[nextPC+2])<<16 | uint32(scn[nextPC+3])<<24)
				if int(v) == cur.next {
					addState(readFlagStateKey{nextPC + 4, nextLine, cur.next + 1}, cur, info.paths, int32(cur.next), true)
				}
			}
		default:
			addState(readFlagStateKey{nextPC, nextLine, cur.next}, cur, info.paths, 0, false)
		}
	}
	if complete != 1 || terminal == nil {
		return nil, false
	}
	out := make(map[int]int32, 16)
	for k := *terminal; k != start; {
		info := states[k]
		if info.hasFlag {
			// k.pc already includes the trailing i32, while lookup happens
			// just after the command operands and before consuming that i32.
			out[k.pc-4] = info.predFlag
		}
		k = info.pred
	}
	return out, true
}

// --- 调试 -------------------------------------------------------------------

func (s *SceneStream) Describe() string {
	return fmt.Sprintf("scn=%d bytes, str=%d, labels=%d, cmd=%d, pc=%d",
		len(s.Scn), s.Header.StrCnt, s.Header.LabelCnt, s.Header.ScnCmdCnt, s.PC)
}

// sceneStringXorKey 计算剧本字符串的异或键：28807 * strID 的低 16 位。
//
// 28807 是原引擎硬编码的乘数；它让每个字符串有一条独立的密钥流，防止
// 简单替换改写剧本。用 uint32 相乘后取低 16 位（Go 的无符号乘法天然回绕）。
func sceneStringXorKey(strID uint32) uint16 {
	return uint16(28807 * strID)
}

// Clone 返回独立 PC 的副本（底层 chunk 与各表切片共享）。
//
// 共享是安全的：chunk 与名字表在加载后只读；strCache 共享一个小 map（同
// 一场景的字符串缓存天然一致），PC 与缓冲各自独立。
func (s *SceneStream) Clone() *SceneStream {
	c := *s
	return &c
}
