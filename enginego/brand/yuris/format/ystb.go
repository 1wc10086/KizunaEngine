package format

import (
	"kizuna/enginego/brand/yuris/diag"
)

// yst%05d.ybn（魔数 YSTB）脚本体解码。
//
// 两套布局，由**版本带**判别：
//   - V5（version >= 300）：四区段视图；
//   - V2（200 < version < 300）：code/expr 两段，指令头 6 字节内联；解码后
//     **合成**一份与 V5 同形的四区段视图供运行核直接消费，同时保留原始两段
//     供逐字节回写。
//
// V5 布局（ERIS 语料 136 文件全量实证）：
//
//	+0x00 char[4] "YSTB"
//	+0x04 u32     版本
//	+0x08 u32     指令条数 —— **唯一迭代依据**（引擎以它为循环上界）
//	+0x0C u32     s1 指令索引字节数（实测 = 条数 × 4）
//	+0x10 u32     s2 参数索引字节数（实测为 12 的倍数）
//	+0x14 u32     s3 参数数据字节数
//	+0x18 u32     s4 行号区字节数（实测 = 条数 × 4）
//	+0x1C u32     观测为 0
//	+0x20 四段依次排列，每段独立从密钥下标 0 开始异或
//	四段之后若还有字节 = 尾部（原样保留，回封时逐字节写回）
//
// 指令索引[count]：{ u8 opcode, u8 参数个数, u8 anc0, u8 anc1 }
// 参数索引[总参数数]：12 字节窗口 { u16 id, u16 type, u32 载荷长, u32 载荷偏移 }
// 参数数据：窗口载荷宿主。
// 行号区[count × 4]：每指令对应 .yst 源行号。
//
// 指令序号 = ysc 命令表记录下标。

const (
	v2MinVersion = 200
	v2MaxVersion = 300
)

// LayoutKind 是段布局判别。
type LayoutKind int

const (
	LayoutV5 LayoutKind = iota
	LayoutV2
)

// V2Raw 是 V2 原始段（回写用）。
type V2Raw struct {
	Code    []byte
	Expr    []byte
	Padding [3]uint32
}

// Segments 是解密后的四区段（低层视图）。
//
// V2 下四个区段是**合成视图**：inst 每指令 4 字节 [op, argc, 0, 0]，
// args_index 为指令窗口（控制流目标已换算成组下标），args_data = 原始 expr，
// line_numbers = 每条指令内联行号。
type Segments struct {
	Version     uint32
	Layout      LayoutKind
	V2          *V2Raw
	Count       uint32
	Inst        []byte
	ArgsIndex   []byte
	ArgsData    []byte
	LineNumbers []byte
	TailWord    uint32
	Trailing    []byte
	CodeOffsets []uint32
}

// Window 是 12 字节参数记录（字节语义归运行核）。
type Window struct {
	Bytes [12]byte
}

// Group 是一条指令 = 命令名 + 参数窗口切片。
type Group struct {
	Command string
	Windows []Window
}

// LabelRef 是一条标签引用。
type LabelRef struct {
	Name  string
	Group uint32
}

// LabelTable 是本脚本的标签引用表（静态可辨部分，按出现顺序）。
type LabelTable struct {
	Entries []LabelRef
}

// DecodedScript 是一个解码后的脚本（与运行核的接口契约）。
type DecodedScript struct {
	ScriptID uint32
	Groups   []Group
	Labels   LabelTable
}

// IsV2 报告版本是否落在 V2 版本带。
func IsV2(version uint32) bool { return v2MinVersion < version && version < v2MaxVersion }

// IsV2Layout 报告该段视图是否来自 V2（对应 Rust `Layout::is_v2`）。
//
// 运行核据此决定标签 `field_b` 的偏移语义：V5 的 field_b 已是指令下标，
// V2 的 field_b 是 code 段字节偏移，要用 CodeOffsets 换算。
func (s *Segments) IsV2Layout() bool { return s.Layout == LayoutV2 }

// DecryptSegments 解密（或加密——异或是对合）yst%05d.ybn 的 V5 四区段。
func DecryptSegments(data []byte, key *[4]byte, origin string) (Segments, diag.Diag) {
	version, d := ystbVersion(data, origin)
	if d.Code != "" {
		return Segments{}, d
	}
	if IsV2(version) {
		// V2 需要命令表（RETURNCODE 的 opcode 随 ysc 表变化，禁止硬编码）。
		return Segments{}, diag.AtData(diag.Unimplemented(diag.CodeYbnUnsupported, diag.BoundaryFormat), origin, 4,
			"YSTB V2(版本 %d)布局与 V5 不同;按 ysc 命令名识别 RETURNCODE 需要命令表,请用 DecryptSegmentsWithTable(见 divergences/DIV-007)", version)
	}
	return decryptV5(data, key, origin)
}

// DecryptSegmentsWithTable 解密 V5 或 V2（table 供 V2 按名识别 RETURNCODE）。
func DecryptSegmentsWithTable(data []byte, key *[4]byte, table *CommandTable, origin string) (Segments, diag.Diag) {
	version, d := ystbVersion(data, origin)
	if d.Code != "" {
		return Segments{}, d
	}
	if IsV2(version) {
		return decryptV2(data, key, table, origin)
	}
	return decryptV5(data, key, origin)
}

func decryptV5(data []byte, key *[4]byte, origin string) (Segments, diag.Diag) {
	var out Segments
	version, d := ystbVersion(data, origin)
	if d.Code != "" {
		return out, d
	}
	count := U32At(data, 8)
	// 四个区段长度都是 u32。**先按无符号判界再转 int**：u32→int 在 32 位
	// 目标（本仓库编 armeabi-v7a）上是负数，`CheckedAt` 的回绕检查看不出来
	// （负 base 让 end<base 恒假），随后 data[0x20:a1] 切片 panic。参考实现
	// 用 `u32 as usize` + checked_add，语义是"越界 ⇒ fmt.truncated"。
	s1, s2, s3, s4 := U32At(data, 0x0C), U32At(data, 0x10), U32At(data, 0x14), U32At(data, 0x18)
	a1, d := spanEndU32(0x20, s1, len(data), origin, "YSTB 四区段")
	if d.Code != "" {
		return out, d
	}
	a2, d := spanEndU32(a1, s2, len(data), origin, "YSTB 四区段")
	if d.Code != "" {
		return out, d
	}
	a3, d := spanEndU32(a2, s3, len(data), origin, "YSTB 四区段")
	if d.Code != "" {
		return out, d
	}
	end, d := spanEndU32(a3, s4, len(data), origin, "YSTB 四区段")
	if d.Code != "" {
		return out, d
	}
	out.Version = version
	out.Layout = LayoutV5
	out.Count = count
	out.Inst = append([]byte(nil), data[0x20:a1]...)
	out.ArgsIndex = append([]byte(nil), data[a1:a2]...)
	out.ArgsData = append([]byte(nil), data[a2:a3]...)
	out.LineNumbers = append([]byte(nil), data[a3:end]...)
	XorSegment(out.Inst, key)
	XorSegment(out.ArgsIndex, key)
	XorSegment(out.ArgsData, key)
	XorSegment(out.LineNumbers, key)
	out.TailWord = U32At(data, 0x1C)
	out.Trailing = append([]byte(nil), data[end:]...)
	if d := out.selfCheck(origin); d.Code != "" {
		return Segments{}, d
	}
	return out, diag.Diag{}
}

// selfCheck 是与密钥无关的结构自检；失败按错误密钥上报 fmt.ybn.key。
//
// 依据：0.495 FUN_004518e9 以头 count 读取每条指令的 argc，并以 argc × 12
// 推进参数窗口；四段长度必须与 count/argc 自洽。
func (s *Segments) selfCheck(origin string) diag.Diag {
	// 全程按 uint64 做算术，再与 len(...) 比较：这正是参考实现
	// `checked_mul().and_then(checked_add)` 在 64 位目标上的语义。
	//
	// 为什么不能先转 int：32 位目标（本仓库编 armeabi-v7a）上 int 只有 31 位
	// 正值，u32 计数或 argc 累计会回绕成负数，使 `count × 4 > len(inst)`、
	// "窗口总数"等检查恒假 —— 结构自检形同虚设，错误密钥解出的垃圾会滑进
	// decode。Rust 那边 usize 是 32 位无符号，直到真正超过 2^32 才失败；
	// uint64 中间量与"最后与 len 比较"给出的结论一致，且两个目标位宽相同。
	countU := uint64(s.Count)
	instBytes := countU * 4
	if instBytes > uint64(len(s.Inst)) {
		return Count(origin, 8, fmtCountNeeds(countU, instBytes, len(s.Inst)))
	}
	// instBytes ≤ len(inst)，所以 count 转 int 一定非负。
	count := int(countU)
	var windows uint64
	for index := 0; index < count; index++ {
		windows += uint64(s.Inst[index*4+1])
	}
	expected := windows * 12
	if expected != uint64(len(s.ArgsIndex)) {
		return keySuspect(origin, "Σ argc × 12 = "+u64toa(expected)+
			" 与参数索引区 "+itoa(len(s.ArgsIndex))+" 字节不符")
	}
	// expected == len(argsIndex)，故 windows×12 与索引区同量级、不会溢出 int，
	// `slot*12` 不会溢出 int：直接按下标走。
	for slot := 0; slot < int(windows); slot++ {
		at := slot * 12
		ty := uint16(s.ArgsIndex[at+2]) | uint16(s.ArgsIndex[at+3])<<8
		size := U32At(s.ArgsIndex, at+4)
		offset := U32At(s.ArgsIndex, at+8)
		if ty != 0 && size > 0 {
			// offset+size 是 u32：必须无符号判界。u32→int 的负数会让越界检查
			// 恒假，错误密钥解出的垃圾窗口就此通过自检。
			if _, ok := u32Within(int(offset), size, len(s.ArgsData)); !ok {
				return keySuspect(origin, "窗口 "+itoa(slot)+" 的 offset "+u32toa(offset)+
					" + size "+u32toa(size)+" 超出参数数据区 "+itoa(len(s.ArgsData))+" 字节")
			}
		}
	}
	return diag.Diag{}
}

// u32toa / u64toa 是无符号十进制格式化。
//
// 为什么不用 strconv：诊断文案要与既有 itoa 输出（同为十进制、无前导零）
// 逐字一致，且这里打印的是 u32/u64 值 —— 复用 int 版 itoa 在 32 位目标上
// 会把 0xFFFF_FFFF 打成负数，把排查引向完全错误的方向。
func u32toa(v uint32) string { return u64toa(uint64(v)) }

func u64toa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// fmtCountNeeds 是"头 count 与实际指令区字节数不符"的诊断细节。
//
// count/instBytes 用 uint64：u32 头字段在 32 位目标上转 int 会成负数，
// 细节里打出 "-1 字节指令区" 会把排查引向反方向（Rust 用 usize 打印）。
func fmtCountNeeds(count, instBytes uint64, have int) string {
	return "头 count=" + u64toa(count) + " 需要 " + u64toa(instBytes) + " 字节指令区,实际 " + itoa(have) + " 字节"
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// keySuspect 把结构自检失败解释为"疑似错误密钥"（fmt.ybn.key）。
//
// 位置固定 at_data(origin, 0)：错误密钥是"整份数据都不对"，不是一个字节的
// 问题；报某个具体窗口/段偏移会把排查引向错误的方向（那个偏移在正确密钥下
// 可能完全合法）。细节必须带上中文后缀，与 Rust `key_suspect` 的
// 「(结构自检失败,疑似密钥不符)」逐字一致 —— golden 对这个文案对拍。
func keySuspect(origin, detail string) diag.Diag {
	return diag.AtData(diag.Fatal(diag.CodeYbnKey, diag.BoundaryFormat), origin, 0,
		"%s(结构自检失败,疑似密钥不符)", detail)
}

// Encrypt 重新封装为磁盘形态（异或对合：decrypt 后原样 encrypt = 原文件）。
func (s *Segments) Encrypt(version uint32, key *[4]byte) []byte {
	if s.Layout == LayoutV2 && s.V2 != nil {
		return encryptV2(s, key)
	}
	out := make([]byte, 0, 0x20+len(s.Inst)+len(s.ArgsIndex)+len(s.ArgsData)+len(s.LineNumbers)+len(s.Trailing))
	out = append(out, 'Y', 'S', 'T', 'B')
	out = appendLE32(out, version)
	out = appendLE32(out, s.Count)
	out = appendLE32(out, uint32(len(s.Inst)))
	out = appendLE32(out, uint32(len(s.ArgsIndex)))
	out = appendLE32(out, uint32(len(s.ArgsData)))
	out = appendLE32(out, uint32(len(s.LineNumbers)))
	out = appendLE32(out, s.TailWord)
	for _, seg := range [][]byte{s.Inst, s.ArgsIndex, s.ArgsData, s.LineNumbers} {
		cpy := append([]byte(nil), seg...)
		XorSegment(cpy, key)
		out = append(out, cpy...)
	}
	out = append(out, s.Trailing...)
	return out
}

func encryptV2(s *Segments, key *[4]byte) []byte {
	raw := s.V2
	out := make([]byte, 0, 0x20+len(raw.Code)+len(raw.Expr)+len(s.Trailing))
	out = append(out, 'Y', 'S', 'T', 'B')
	out = appendLE32(out, s.Version)
	out = appendLE32(out, uint32(len(raw.Code)))
	out = appendLE32(out, uint32(len(raw.Expr)))
	out = appendLE32(out, uint32(0x20+len(raw.Code)))
	for _, w := range raw.Padding {
		out = appendLE32(out, w)
	}
	for _, seg := range [][]byte{raw.Code, raw.Expr} {
		cpy := append([]byte(nil), seg...)
		XorSegment(cpy, key)
		out = append(out, cpy...)
	}
	out = append(out, s.Trailing...)
	return out
}

func appendLE32(dst []byte, v uint32) []byte {
	return append(dst, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

// ystbVersion 读 YSTB 头版本（魔数不符 = fmt.magic）。
//
// 细节里必须带上**实际**前 4 字节：损坏/错文件的排查全靠这一步 ——
// 只说"期望 YSTB"的话，运维还得自己去 hexdump 前 4 字节才能判断是
// 空文件、截断文件还是别的容器（如把 ysc.ybn 当脚本读）。
func ystbVersion(data []byte, origin string) (uint32, diag.Diag) {
	if len(data) < 0x20 || string(data[0:4]) != "YSTB" {
		actual := ""
		if len(data) >= 4 {
			actual = string(data[0:4])
		}
		return 0, diag.AtData(diag.Fatal(diag.CodeMagic, diag.BoundaryFormat), origin, 0,
			"魔数不符:期望 YSTB,实际 %q", actual)
	}
	return U32At(data, 4), diag.Diag{}
}

// --- V2 ---

type v2Inst struct {
	head    uint32
	op      byte
	argc    byte
	line    uint32
	argsAt  int
	argsLen int
}

func decryptV2(data []byte, key *[4]byte, table *CommandTable, origin string) (Segments, diag.Diag) {
	var out Segments
	version, d := ystbVersion(data, origin)
	if d.Code != "" {
		return out, d
	}
	// V2 头三个长度都是 u32：无符号判界（u32→int 的负数会让下面的
	// `exprEnd > len(data)` 恒假，随后切片 panic）。参考实现是 usize 口径。
	codeSizeRaw := U32At(data, 8)
	exprSizeRaw := U32At(data, 0x0C)
	exprOffsetRaw := U32At(data, 0x10)
	// expr_offset 必须等于 0x20 + code_size（官方 0.292 装载器不校验此式，
	// 但语料全量闭合；不等 = 布局判断错了）。先按 uint64 求和再比。
	expectedU64 := uint64(0x20) + uint64(codeSizeRaw)
	if expectedU64 != uint64(exprOffsetRaw) {
		return out, diag.AtData(diag.Fatal(diag.CodeYbnLayout, diag.BoundaryFormat), origin, 0x10,
			"V2 头不闭合:expr_offset %#x != 0x20 + code_size %#x", exprOffsetRaw, expectedU64)
	}
	codeEnd, d := spanEndU32(0x20, codeSizeRaw, len(data), origin, "YSTB V2 code 段")
	if d.Code != "" {
		return out, d
	}
	// 基址用原始 u32：直接 spanEndU64，避免 32 位目标上 int(expr_offset) 变负。
	exprEnd, d := spanEndU64(uint64(exprOffsetRaw), exprSizeRaw, len(data), origin, "YSTB V2 expr 段")
	if d.Code != "" {
		return out, d
	}
	// exprEnd ≤ len(data)，故 exprOffsetRaw ≤ len(data) ≤ int 正值范围。
	exprOffset := int(exprOffsetRaw)
	exprSize := int(exprSizeRaw)
	code := append([]byte(nil), data[0x20:codeEnd]...)
	expr := append([]byte(nil), data[exprOffset:exprEnd]...)
	XorSegment(code, key)
	XorSegment(expr, key)
	walk, d := walkV2(code, version, table, exprSize, origin)
	if d.Code != "" {
		return out, d
	}
	inst := make([]byte, 0, len(walk)*4)
	argsIndex := make([]byte, 0, len(walk)*12)
	lineNumbers := make([]byte, 0, len(walk)*4)
	control := controlOps(table)
	rcOp, d := returncodeOp(table, origin)
	if d.Code != "" {
		return out, d
	}
	for pc, item := range walk {
		inst = append(inst, item.op, item.argc, 0, 0)
		lineNumbers = appendLE32(lineNumbers, item.line)
		if int(item.op) == rcOp {
			for slot := 0; slot < int(item.argc); slot++ {
				var w [12]byte
				if slot == 0 {
					// 4 字节行计数 → kind/flag + slot（version 290 再带 4 字节）。
					copy(w[0:4], code[item.argsAt:item.argsAt+4])
					if item.argsLen >= 8 {
						copy(w[4:8], code[item.argsAt+4:item.argsAt+8])
					}
				}
				argsIndex = append(argsIndex, w[:]...)
			}
			continue
		}
		for slot := 0; slot < int(item.argc); slot++ {
			at := item.argsAt + slot*12
			var w [12]byte
			copy(w[:], code[at:at+12])
			if containsOp(control, item.op) && slot > 0 {
				target := U32At(code, at+4)
				if target != 0 {
					targetPC := binarySearchV2(walk, target)
					if targetPC < 0 {
						return out, diag.AtData(diag.Fatal(diag.CodeYbnLayout, diag.BoundaryFormat), origin, at,
							"V2 控制流目标 %#x 不是指令起始地址（指令 %d 的窗口 %d）", target, pc, slot)
					}
					// length = 目标组下标；type/aop 置 0（VM 不消费目标窗口载荷）。
					w[2] = 0
					w[3] = 0
					putLE32(w[4:8], uint32(targetPC))
				}
			}
			argsIndex = append(argsIndex, w[:]...)
		}
	}
	out.Version = version
	out.Layout = LayoutV2
	out.V2 = &V2Raw{Code: code, Expr: append([]byte(nil), expr...), Padding: [3]uint32{
		U32At(data, 0x14), U32At(data, 0x18), U32At(data, 0x1C)}}
	out.Count = uint32(len(walk))
	out.Inst = inst
	out.ArgsIndex = argsIndex
	out.ArgsData = expr
	out.LineNumbers = lineNumbers
	out.Trailing = append([]byte(nil), data[exprEnd:]...)
	for _, item := range walk {
		out.CodeOffsets = append(out.CodeOffsets, item.head)
	}
	if d := out.selfCheck(origin); d.Code != "" {
		return Segments{}, d
	}
	return out, diag.Diag{}
}

func binarySearchV2(walk []v2Inst, target uint32) int {
	lo, hi := 0, len(walk)
	for lo < hi {
		mid := (lo + hi) / 2
		if walk[mid].head < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(walk) && walk[lo].head == target {
		return lo
	}
	return -1
}

func putLE32(dst []byte, v uint32) {
	dst[0] = byte(v)
	dst[1] = byte(v >> 8)
	dst[2] = byte(v >> 16)
	dst[3] = byte(v >> 24)
}

func containsOp(list []int, op byte) bool {
	for _, v := range list {
		if v == int(op) {
			return true
		}
	}
	return false
}

// walkV2 走查 V2 code 段：每条指令头 6 字节；RETURNCODE 定长，其它 argc × 12。
func walkV2(code []byte, version uint32, table *CommandTable, exprSize int, origin string) ([]v2Inst, diag.Diag) {
	rc, d := returncodeOp(table, origin)
	if d.Code != "" {
		return nil, d
	}
	var out []v2Inst
	at := 0
	for at < len(code) {
		head := uint32(at)
		if len(code)-at < 6 {
			return nil, diag.AtData(diag.Fatal(diag.CodeTruncated, diag.BoundaryFormat), origin, at,
				"V2 指令头截断:偏移 %d,剩 %d 字节", at, len(code)-at)
		}
		op := code[at]
		argc := code[at+1]
		line := U32At(code, at+2)
		if int(op) >= len(table.Commands) {
			return nil, diag.AtData(diag.Fatal(diag.CodeYbnOpcode, diag.BoundaryFormat), origin, int(head),
				"V2 指令的序号 %d 超出 ysc 表(共 %d 条)", op, len(table.Commands))
		}
		at += 6
		if int(op) == rc {
			width := 4
			if version == 290 {
				width = 8
			}
			// 用 uint64 求终点再与 len 比较：与 Rust 的 checked_add 等价，
			// 且不会因为 int 加法在极端长度处回绕而误判。
			if uint64(at)+uint64(width) > uint64(len(code)) {
				return nil, diag.AtData(diag.Fatal(diag.CodeTruncated, diag.BoundaryFormat), origin, at,
					"V2 RETURNCODE 载荷截断:偏移 %d 需要 %d 字节,剩 %d 字节", at, width, len(code)-at)
			}
			out = append(out, v2Inst{head: head, op: op, argc: argc, line: line, argsAt: at, argsLen: width})
			at += width
			continue
		}
		need := uint64(argc) * 12
		if uint64(at)+need > uint64(len(code)) {
			return nil, diag.AtData(diag.Fatal(diag.CodeTruncated, diag.BoundaryFormat), origin, at,
				"V2 参数窗口截断:指令偏移 %d,argc %d,剩 %d 字节", head, argc, len(code)-at)
		}
		for slot := 0; slot < int(argc); slot++ {
			w := at + slot*12
			typ := code[w+2]
			size := U32At(code, w+4)
			offset := U32At(code, w+8)
			if typ != 0 && size > 0 {
				// offset+size 是 u32：无符号判界。u32→int 的负数会让"超出 expr
				// 段"恒假，错误密钥解出的垃圾窗口会滑进合成视图。
				if _, ok := u32Within(int(offset), size, exprSize); !ok {
					return nil, keySuspect(origin, "V2 窗口(指令偏移 "+itoa(int(head))+",槽 "+itoa(slot)+
						")offset "+u32toa(offset)+" + size "+u32toa(size)+" 超出 expr 段 "+itoa(exprSize)+" 字节")
				}
			}
		}
		out = append(out, v2Inst{head: head, op: op, argc: argc, line: line, argsAt: at})
		at += int(need)
	}
	return out, diag.Diag{}
}

// controlOps 返回 V2 控制流命令的 opcode 列表（按 ysc 名；第 2/3 参数的
// expr_size 是 code 段字节偏移）。
func controlOps(table *CommandTable) []int {
	var out []int
	for _, name := range []string{"IF", "ELSE", "LOOP"} {
		if idx := table.IndexOf(name); idx >= 0 {
			out = append(out, idx)
		}
	}
	return out
}

// returncodeOp 返回 RETURNCODE 的 opcode（按 ysc 名；缺失 = 工程表不完整）。
func returncodeOp(table *CommandTable, origin string) (int, diag.Diag) {
	idx := table.IndexOf("RETURNCODE")
	if idx < 0 {
		return 0, diag.AtData(diag.Fatal(diag.CodeYbnOpcode, diag.BoundaryFormat), origin, 0,
			"V2 解码需要 ysc 表含 `RETURNCODE`(按名识别,禁止硬编码)")
	}
	return idx, diag.Diag{}
}

// V2CodeOffsets 只走指令头建立 code 偏移 → 指令下标映射（标签表转换用）。
func V2CodeOffsets(data []byte, key *[4]byte, table *CommandTable, origin string) ([]uint32, diag.Diag) {
	version, d := ystbVersion(data, origin)
	if d.Code != "" {
		return nil, d
	}
	if !IsV2(version) {
		return nil, diag.AtData(diag.Fatal(diag.CodeYbnLayout, diag.BoundaryFormat), origin, 4,
			"v2_code_offsets 收到非 V2 版本 %d(V5 的标签已是指令下标)", version)
	}
	codeSizeRaw := U32At(data, 8)
	exprSizeRaw := U32At(data, 0x0C)
	exprOffsetRaw := U32At(data, 0x10)
	// v2_header 的闭合式必须在这里也校验一次：参考实现的 v2_code_offsets
	// 走的就是 v2_header（含 `expr_offset == 0x20 + code_size` 断言）。少了
	// 这一道，"头里 code_size 与 expr_offset 不自洽"的文件会解出一份偏移表，
	// 而同一文件走 decrypt_with_table 却报 fmt.ybn.layout —— 两个入口对同一
	// 份字节给出不同结论，调用方（V2 标签换算）就会静默接受错位脚本。
	if uint64(0x20)+uint64(codeSizeRaw) != uint64(exprOffsetRaw) {
		return nil, diag.AtData(diag.Fatal(diag.CodeYbnLayout, diag.BoundaryFormat), origin, 0x10,
			"V2 头不闭合:expr_offset %#x != 0x20 + code_size %#x", exprOffsetRaw, uint64(0x20)+uint64(codeSizeRaw))
	}
	// 与 decryptV2 同口径：先无符号判界再转 int（见 decryptV5 的说明）。
	codeEnd, d := spanEndU32(0x20, codeSizeRaw, len(data), origin, "YSTB V2 code 段")
	if d.Code != "" {
		return nil, d
	}
	if _, d := spanEndU64(uint64(exprOffsetRaw), exprSizeRaw, len(data), origin, "YSTB V2 expr 段"); d.Code != "" {
		return nil, d
	}
	exprSize := int(exprSizeRaw)
	code := append([]byte(nil), data[0x20:codeEnd]...)
	XorSegment(code, key)
	walk, d := walkV2(code, version, table, exprSize, origin)
	if d.Code != "" {
		return nil, d
	}
	out := make([]uint32, 0, len(walk))
	for _, item := range walk {
		out = append(out, item.head)
	}
	return out, diag.Diag{}
}
