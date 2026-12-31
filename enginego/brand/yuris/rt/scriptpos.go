package rt

import (
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
)

// SCRIPTPOS 执行位串的编解码（对应参考 yu-rt/src/scriptpos.rs）。
//
// # 为什么必须逐字节对齐
//
// 存档任务块里存的是**引擎序列化的执行位串**，不是 Go 的结构体。写错的后果
// 非常具体：官方读档时脚本名整体错位（0.479 工程报「2\script\...」，
// `kuro` 前 4 字节被吃掉），而本内核自己读回来却"看起来正常"，只有与官方
// 交叉读档才暴露。旧内核漏写尾部 u8 即是「417」的根因。
//
// # 线格式（两代）
//
// 骨架跨版本一致（帧宽用装载器推进量取证）：
//
//	[magic 8B 01..08]
//	[IF 计数 2ch][IF 帧 ×18ch：loop 深度 u8、entry pc u32、end pc u32]
//	[GOSUB 计数][GOSUB 帧 ×20ch：IF 深度 u8、loop 深度 u8、返回 pc u32、
//	             返回脚本号 u32（装载器只取低 16 位）]
//	[LOOP 计数 2ch][LOOP 帧 ×34ch：IF 深度 u8、body pc u32、end pc u32、
//	                counter 低 32 位、limit 低 32 位（装载器符号扩展）]
//	[0.47x 代专属：尾部 u8 2ch][text_line u32][pc u32][name_len u32][名字原始字节]
//
// 两代差异 **只有 GOSUB 计数宽度 + 尾部 u8**：
//
//	| 代 | GOSUB 计数 | 尾部 u8 | 容器版本 |
//	| WireGosubU16 | u16（4 字符，高字节在前） | 有 | 0x0C0 / 0x138 |
//	| WireGosubU8  | u8（2 字符）              | 无 | 0x1E0 系（0x1E0/0x1E1/0x1E6/0x1DA/0x1EF） |
//
// # 字符编码
//
// 除 8 字节魔数与末尾脚本名外，所有数值都按**字节**编码成 2 个字符：
// 高半字节 `'a'+nibble`、低半字节 `'a'+nibble`；多字节整数**高字节在前**
// （big-endian）。十六进制字符从 `'a'` 起，不是 `'0'`/`'A'`。
// 这才是线格式；不是 little-endian 原始字节，也不是 "SCRPOS\0\0" 这类自家魔数。
//
// 字符串按长度存储（脚本名可含任意字节），因此本模块返回原始 []byte，
// 不假设 UTF-8/CP932。

// ScriptPosMagic 是引擎执行位串的魔数（0x01..0x08，非 ASCII）。
//
// 以它开头才能把"引擎串"与旧内核的 8 字节 [script_id u32][pc u32] 区分开：
// 后者必须显式报错而不是按魔数失败糊过去（否则用户不知道要重建存档）。
var ScriptPosMagic = [8]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}

// scriptPosMagic 是旧名（本包既有调用点/测试用它，保持不动）。
var scriptPosMagic = ScriptPosMagic

// MaxScriptName 是装载器对脚本名的上限（0x451749: `cmp edi,0x106`）。
//
// 官方装载器直接把超长长度**截到 0x106** 而不报错；解码侧必须同口径 clamp，
// 否则同一份官方档在"名字声明超长但实际刚好 0x106 字节"时会被判为截断。
const MaxScriptName = 0x106

// maxScriptName 保留旧名（本包内既有调用点不动）。
const maxScriptName = MaxScriptName

// ScriptPosWire 是 SCRIPTPOS 的线格式代数。
type ScriptPosWire int

const (
	// WireUnset 表示尚未注入：VM 字段零值用它表达"还没人给"，从而与
	// "显式选了 u8 代"区分开。未注入时 ScriptPosWire() 取档案默认（u8）。
	//
	// 为什么必须分段：零值若直接等于 WireGosubU8，宿主漏注入一次就会静默按
	// u8 写 0.479 档（官方读档脚本名错位 4 字符），日志里也看不出"其实是没注入"。
	WireUnset ScriptPosWire = iota
	// WireGosubU8：GOSUB 计数 u8（2 字符）、text_line 前**无**尾部 u8。
	// 覆盖 0.480–0.495 / v494（容器 0x1E0 系），0.495 官方档逐字节实证。
	WireGosubU8
	// WireGosubU16：GOSUB 计数 u16（4 字符，高字节在前）、text_line 前**有**
	// 尾部 u8。覆盖 0.450–0.479(0.13)（容器 0x0C0/0x138），0.479 官方档实证。
	WireGosubU16
)

// GosubU16 报告 GOSUB 计数是否按 u16 写。
func (w ScriptPosWire) GosubU16() bool { return w == WireGosubU16 }

// TailByte 报告 text_line 之前是否有尾部 u8（两代成套：u16 代有、u8 代无）。
//
// 为什么把两个开关绑成一个值而不是两个字段：参考实现的 ScriptPosWire 是
// 结构体，但常量把二者成套固定；拆开会让调用方造出"u8 计数 + 尾部 u8"这种
// 官方从未存在的组合，严格消耗校验再把整份档读坏。
func (w ScriptPosWire) TailByte() bool { return w == WireGosubU16 }

// String 是诊断可读名。
func (w ScriptPosWire) String() string {
	if w == WireGosubU16 {
		return "gosub-u16+tail"
	}
	return "gosub-u8"
}

// IfEntry 是一个 IF 帧的执行位（引擎 18 字符/帧）。
type IfEntry struct {
	// LoopDepth 是进入 IF 时的 LOOP 深度（+0）。
	LoopDepth byte
	// EntryPC 是 IF 命令自身 pc（+4）。
	EntryPC uint32
	// EndPC 是块出口（IFEND/ELSE）pc（+8）。
	EndPC uint32
}

// GosubEntry 是一个 GOSUB 调用帧（线上 20 字符/项）。
type GosubEntry struct {
	// IfDepth 是调用点的 IF 深度（+0）。
	IfDepth byte
	// LoopDepth 是调用点的 LOOP 深度（+1）。
	LoopDepth byte
	// ReturnPC 是返回 pc（+4）。
	ReturnPC uint32
	// ReturnScript 是返回脚本号（+8）。线上按 4 字节写出（高 16 位恒 0），
	// 装载器只取低 16 位 —— 所以运行期字段是 u16，不是 u32。
	ReturnScript uint16
}

// LoopEntry 是一个 LOOP 帧的执行位（引擎 34 字符/项）。
type LoopEntry struct {
	// IfDepth 是进入 LOOP 时的 IF 深度（+0）。
	IfDepth byte
	// BodyPC 是循环体首 pc（+4）。
	BodyPC uint32
	// EndPC 是 LOOPEND pc（+8）。
	EndPC uint32
	// Counter 是已执行轮数（+0x10）。线上只写低 32 位，解码按**有符号**
	// 扩展（与引擎装载器一致）；因此这里是 int64 而不是无符号。
	Counter int64
	// Limit 是目标轮数（+0x18，-1 = 无限）。同上。
	Limit int64
}

// ScriptPos 是一个任务的完整执行位快照。
type ScriptPos struct {
	IfEntries    []IfEntry
	GosubEntries []GosubEntry
	LoopEntries  []LoopEntry
	// TextLine 是引擎 task+0xc（RETURNCODE 写入的打包文本行）。
	TextLine uint32
	// PC 是下一条 pc（引擎 task+0x20）。
	PC uint32
	// ScriptName 是脚本路径原始字节（CP932）。
	ScriptName []byte
	// TailByte 是线上 text_line 之前的尾部 u8；语义未取证，官方样本恒 0，
	// 但两代装载器都读它（0.495 `0x451380` / 0.479 `0x44a369`），必须写对位置。
	TailByte byte
}

// EncodeScriptPos 按给定线格式编码执行位串。
func EncodeScriptPos(sp *ScriptPos, wire ScriptPosWire) ([]byte, error) {
	if sp == nil {
		return nil, fmt.Errorf("SCRIPTPOS: nil 快照")
	}
	// 三个栈计数线上都是单字节（u16 的 GOSUB 计数也只写低 8 位帧数）。
	if len(sp.IfEntries) > 255 || len(sp.GosubEntries) > 255 || len(sp.LoopEntries) > 255 {
		return nil, fmt.Errorf("SCRIPTPOS: 栈深度超过引擎字节上限(255)")
	}
	if len(sp.ScriptName) > MaxScriptName {
		return nil, fmt.Errorf("SCRIPTPOS: 脚本名 %d 字节超过引擎上限 %d",
			len(sp.ScriptName), MaxScriptName)
	}
	out := make([]byte, 0, 8+
		len(sp.IfEntries)*18+
		len(sp.GosubEntries)*20+
		len(sp.LoopEntries)*34+
		8+8+8+2+len(sp.ScriptName))
	out = append(out, ScriptPosMagic[:]...)
	spPushByte(&out, byte(len(sp.IfEntries)))
	for _, e := range sp.IfEntries {
		spPushByte(&out, e.LoopDepth)
		spPushU32(&out, e.EntryPC)
		spPushU32(&out, e.EndPC)
	}
	if wire.GosubU16() {
		// u16 计数：4 字符，高字节在前（0.479 序列化器 task+0x24c/+0x24d）。
		n := uint16(len(sp.GosubEntries))
		spPushByte(&out, byte(n>>8))
		spPushByte(&out, byte(n))
	} else {
		spPushByte(&out, byte(len(sp.GosubEntries)))
	}
	for _, e := range sp.GosubEntries {
		spPushByte(&out, e.IfDepth)
		spPushByte(&out, e.LoopDepth)
		spPushU32(&out, e.ReturnPC)
		// 引擎写 word [frame+8] 后按 32 位零扩展输出（movzx word → 8 字符），
		// 因此线上是 u32、语义值仍是 u16。
		spPushU32(&out, uint32(e.ReturnScript))
	}
	spPushByte(&out, byte(len(sp.LoopEntries)))
	for _, e := range sp.LoopEntries {
		spPushByte(&out, e.IfDepth)
		spPushU32(&out, e.BodyPC)
		spPushU32(&out, e.EndPC)
		// 引擎只写 [frame+0x10]/[frame+0x18] 两个低 32 位。
		spPushU32(&out, uint32(e.Counter))
		spPushU32(&out, uint32(e.Limit))
	}
	if wire.TailByte() {
		// 0.495 装载器 0x451380 / 0.479 装载器 0x44a369 都会先读这 2 字符；
		// 漏写会让官方读出的脚本名整体前移 4 字符（「417」）。
		spPushByte(&out, sp.TailByte)
	}
	spPushU32(&out, sp.TextLine)
	spPushU32(&out, sp.PC)
	spPushU32(&out, uint32(len(sp.ScriptName)))
	out = append(out, sp.ScriptName...)
	return out, nil
}

// DecodeScriptPos 解析执行位串：优先按给定线格式，失败再试另一代，
// 最后回退旧内核布局（缺尾部 u8）。返回识别出的线格式 —— 调用方据此校准
// 写盘档案（跨代读档时必须知道源档是哪一代）。
func DecodeScriptPos(blob []byte, preferred ScriptPosWire) (*ScriptPos, ScriptPosWire, error) {
	// 旧内核 8 字节 blob 不是引擎串：给可操作提示而非"魔数错误"。
	if len(blob) == 8 && !spHasMagic(blob) {
		return nil, preferred, fmt.Errorf("SCRIPTPOS: 旧内核 8 字节 blob 不兼容;需用引擎串或重新生成存档")
	}
	order := [2]ScriptPosWire{WireGosubU8, WireGosubU16}
	if preferred == WireGosubU16 {
		order = [2]ScriptPosWire{WireGosubU16, WireGosubU8}
	}
	var firstErr error
	for _, wire := range order {
		sp, err := spDecodeWire(blob, wire)
		if err == nil {
			return sp, wire, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	// 旧内核布局（缺尾部 u8）：自家旧档兼容读，无严格外的额外宽容。
	if sp, err := spDecodeLegacy(blob); err == nil {
		return sp, WireGosubU8, nil
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("SCRIPTPOS: 无法识别线格式")
	}
	return nil, preferred, firstErr
}

// spHasMagic 报告 blob 是否以引擎魔数开头。
func spHasMagic(blob []byte) bool {
	if len(blob) < len(ScriptPosMagic) {
		return false
	}
	for i := range ScriptPosMagic {
		if blob[i] != ScriptPosMagic[i] {
			return false
		}
	}
	return true
}

// spDecodeWire 按指定代解析，要求**精确消耗完整个 blob**（官方串无填充）。
func spDecodeWire(blob []byte, wire ScriptPosWire) (*ScriptPos, error) {
	if !spHasMagic(blob) {
		return nil, fmt.Errorf("SCRIPTPOS: 魔数不符(不是引擎执行位快照)")
	}
	p := len(ScriptPosMagic)
	sp := &ScriptPos{}
	readByte := func() (byte, error) {
		if p+2 > len(blob) {
			return 0, fmt.Errorf("SCRIPTPOS: 截断(需要 2 字节)")
		}
		hi, lo := blob[p], blob[p+1]
		p += 2
		if hi < 'a' || hi > 'p' || lo < 'a' || lo > 'p' {
			return 0, fmt.Errorf("SCRIPTPOS: 非法十六进制字符 %q/%q(应为 'a'..='p')", hi, lo)
		}
		return (hi-'a')<<4 | (lo - 'a'), nil
	}
	readU32 := func() (uint32, error) {
		var out uint32
		for i := 0; i < 4; i++ {
			b, err := readByte()
			if err != nil {
				return 0, err
			}
			// 多字节整数高字节在前。
			out = out<<8 | uint32(b)
		}
		return out, nil
	}
	nIf, err := readByte()
	if err != nil {
		return nil, err
	}
	for i := 0; i < int(nIf); i++ {
		depth, err := readByte()
		if err != nil {
			return nil, err
		}
		entryPC, err := readU32()
		if err != nil {
			return nil, err
		}
		endPC, err := readU32()
		if err != nil {
			return nil, err
		}
		sp.IfEntries = append(sp.IfEntries, IfEntry{LoopDepth: depth, EntryPC: entryPC, EndPC: endPC})
	}
	var nGosub int
	if wire.GosubU16() {
		// 高字节在装载器里只落 task+0x24c（无对应帧），与引擎一致丢弃，
		// 只取低字节作帧数。
		if _, err := readByte(); err != nil {
			return nil, err
		}
		lo, err := readByte()
		if err != nil {
			return nil, err
		}
		nGosub = int(lo)
	} else {
		b, err := readByte()
		if err != nil {
			return nil, err
		}
		nGosub = int(b)
	}
	for i := 0; i < nGosub; i++ {
		ifDepth, err := readByte()
		if err != nil {
			return nil, err
		}
		loopDepth, err := readByte()
		if err != nil {
			return nil, err
		}
		retPC, err := readU32()
		if err != nil {
			return nil, err
		}
		retScript, err := readU32()
		if err != nil {
			return nil, err
		}
		sp.GosubEntries = append(sp.GosubEntries, GosubEntry{
			IfDepth: ifDepth, LoopDepth: loopDepth,
			ReturnPC: retPC, ReturnScript: uint16(retScript),
		})
	}
	nLoop, err := readByte()
	if err != nil {
		return nil, err
	}
	for i := 0; i < int(nLoop); i++ {
		ifDepth, err := readByte()
		if err != nil {
			return nil, err
		}
		bodyPC, err := readU32()
		if err != nil {
			return nil, err
		}
		endPC, err := readU32()
		if err != nil {
			return nil, err
		}
		counter, err := readU32()
		if err != nil {
			return nil, err
		}
		limit, err := readU32()
		if err != nil {
			return nil, err
		}
		sp.LoopEntries = append(sp.LoopEntries, LoopEntry{
			IfDepth: ifDepth, BodyPC: bodyPC, EndPC: endPC,
			// 低 32 位**符号扩展**：-1 的无限循环在线上是 0xFFFFFFFF。
			Counter: int64(int32(counter)),
			Limit:   int64(int32(limit)),
		})
	}
	if wire.TailByte() {
		tail, err := readByte()
		if err != nil {
			return nil, err
		}
		sp.TailByte = tail
	}
	if sp.TextLine, err = readU32(); err != nil {
		return nil, err
	}
	if sp.PC, err = readU32(); err != nil {
		return nil, err
	}
	nameLen, err := readU32()
	if err != nil {
		return nil, err
	}
	// 引擎装载器 0x451749 把超长长度直接截到 0x106，不报错。
	if int(nameLen) > MaxScriptName {
		nameLen = MaxScriptName
	}
	if int(nameLen) > len(blob)-p {
		return nil, fmt.Errorf("SCRIPTPOS: 脚本名长度越界")
	}
	sp.ScriptName = append([]byte(nil), blob[p:p+int(nameLen)]...)
	p += int(nameLen)
	// 严格消耗：官方串无填充，剩余字节说明线格式判断错了。
	if p != len(blob) {
		return nil, fmt.Errorf("SCRIPTPOS: 线格式(%s)未精确消耗:读 %d / 总 %d", wire, p, len(blob))
	}
	return sp, nil
}

// spDecodeLegacy 解析旧内核布局（缺尾部 u8，2026-11 前写出的自家档）。
//
// 无严格外的额外宽容，仅在两个规范代都失败时兜底；同样要求精确消耗。
func spDecodeLegacy(blob []byte) (*ScriptPos, error) {
	if !spHasMagic(blob) {
		return nil, fmt.Errorf("SCRIPTPOS: 魔数不符")
	}
	p := len(ScriptPosMagic)
	sp := &ScriptPos{}
	readByte := func() (byte, error) {
		if p+2 > len(blob) {
			return 0, fmt.Errorf("SCRIPTPOS: 截断")
		}
		hi, lo := blob[p], blob[p+1]
		p += 2
		if hi < 'a' || hi > 'p' || lo < 'a' || lo > 'p' {
			return 0, fmt.Errorf("SCRIPTPOS: 非法十六进制字符")
		}
		return (hi-'a')<<4 | (lo - 'a'), nil
	}
	readU32 := func() (uint32, error) {
		var out uint32
		for i := 0; i < 4; i++ {
			b, err := readByte()
			if err != nil {
				return 0, err
			}
			out = out<<8 | uint32(b)
		}
		return out, nil
	}
	nIf, err := readByte()
	if err != nil {
		return nil, err
	}
	for i := 0; i < int(nIf); i++ {
		depth, err := readByte()
		if err != nil {
			return nil, err
		}
		entryPC, err := readU32()
		if err != nil {
			return nil, err
		}
		endPC, err := readU32()
		if err != nil {
			return nil, err
		}
		sp.IfEntries = append(sp.IfEntries, IfEntry{LoopDepth: depth, EntryPC: entryPC, EndPC: endPC})
	}
	nGosub, err := readByte()
	if err != nil {
		return nil, err
	}
	for i := 0; i < int(nGosub); i++ {
		ifDepth, err := readByte()
		if err != nil {
			return nil, err
		}
		loopDepth, err := readByte()
		if err != nil {
			return nil, err
		}
		retPC, err := readU32()
		if err != nil {
			return nil, err
		}
		retScript, err := readU32()
		if err != nil {
			return nil, err
		}
		sp.GosubEntries = append(sp.GosubEntries, GosubEntry{
			IfDepth: ifDepth, LoopDepth: loopDepth,
			ReturnPC: retPC, ReturnScript: uint16(retScript),
		})
	}
	nLoop, err := readByte()
	if err != nil {
		return nil, err
	}
	for i := 0; i < int(nLoop); i++ {
		ifDepth, err := readByte()
		if err != nil {
			return nil, err
		}
		bodyPC, err := readU32()
		if err != nil {
			return nil, err
		}
		endPC, err := readU32()
		if err != nil {
			return nil, err
		}
		counter, err := readU32()
		if err != nil {
			return nil, err
		}
		limit, err := readU32()
		if err != nil {
			return nil, err
		}
		sp.LoopEntries = append(sp.LoopEntries, LoopEntry{
			IfDepth: ifDepth, BodyPC: bodyPC, EndPC: endPC,
			Counter: int64(int32(counter)), Limit: int64(int32(limit)),
		})
	}
	if sp.TextLine, err = readU32(); err != nil {
		return nil, err
	}
	if sp.PC, err = readU32(); err != nil {
		return nil, err
	}
	nameLen, err := readU32()
	if err != nil {
		return nil, err
	}
	if int(nameLen) > MaxScriptName {
		nameLen = MaxScriptName
	}
	if int(nameLen) > len(blob)-p {
		return nil, fmt.Errorf("SCRIPTPOS: 脚本名长度越界")
	}
	sp.ScriptName = append([]byte(nil), blob[p:p+int(nameLen)]...)
	p += int(nameLen)
	if p != len(blob) {
		return nil, fmt.Errorf("SCRIPTPOS: 旧内核布局未精确消耗:读 %d / 总 %d", p, len(blob))
	}
	return sp, nil
}

// spPushByte 写 2 字符（高半字节在前），字符基址是 'a'。
func spPushByte(out *[]byte, v byte) {
	*out = append(*out, 'a'+(v>>4), 'a'+(v&0x0f))
}

// spPushU32 写 u32（高字节在前，每字节 2 字符）。
func spPushU32(out *[]byte, v uint32) {
	spPushByte(out, byte(v>>24))
	spPushByte(out, byte(v>>16))
	spPushByte(out, byte(v>>8))
	spPushByte(out, byte(v))
}

// LooksLikeScriptPosBlob 报告一段字节是否可能是官方 SCRIPTPOS 串。
//
// 为什么单独导出：容器层（btype 0 的值载荷）没有独立块类型标记，官方任务块
// 就是一个 STR 标量值；解码侧靠"STR + 标量 + 魔数"识别它并转成任务块语义。
func LooksLikeScriptPosBlob(b []byte) bool { return spHasMagic(b) }

// DecodeLegacyScriptPosBlob 解析旧内核 8 字节 blob（[script_id u32 LE][pc u32 LE]）。
//
// 仅用于读 2026-11 之前的自家档；新档与官方档都走 DecodeScriptPos。
func DecodeLegacyScriptPosBlob(blob []byte) (scriptID uint32, pc uint32, ok bool) {
	if len(blob) != 8 || spHasMagic(blob) {
		return 0, 0, false
	}
	return leU32(blob[0:4]), leU32(blob[4:8]), true
}

// ---------------------------------------------------------------- 任务栈投影

// codeOffsetFor 是组下标 → 线上 pc 的单点换算（DIV-RT-084 写侧）。
//
// 官方执行位的 pc 与 IF/GOSUB/LOOP 帧位都是 **code 段字节偏移**。内核执行期
// 只消费组下标，所以线格式边界必须换算；脚本没有 code 偏移表（V5，pc 单位
// 未取证）或 pc 越界时**原样透传**（与参考 `unwrap_or(pc)` 同口径）。
func (v *Vm) codeOffsetFor(scriptID, pc uint32) uint32 {
	if sf := v.tables.Script(scriptID); sf != nil {
		if offset, ok := sf.CodeOffsetAt(pc); ok {
			return offset
		}
	}
	return pc
}

// groupPCFor 是线上 pc → 组下标的单点换算（DIV-RT-084 读侧）。
//
// 偏移不在指令起点时取覆盖它的组；没有 code 偏移表（V5）或偏移早于首指令时
// 原样保留（参考 `unwrap_or(offset)`）。
func (v *Vm) groupPCFor(scriptID, offset uint32) uint32 {
	if sf := v.tables.Script(scriptID); sf != nil {
		if pc, ok := sf.PCForCodeOffsetCovering(offset); ok {
			return pc
		}
	}
	return offset
}

// ScriptPosWireToGroups 把线格式（code 段字节偏移）的执行位换算回组下标。
//
// 只对带 code 偏移表的脚本生效（V2）；V5 保持原值。GOSUB 帧按**该帧自己的
// return_script** 取脚本映射（跨脚本调用点的偏移属于调用方脚本）。
func (v *Vm) ScriptPosWireToGroups(sp *ScriptPos, sid uint32) {
	if sp == nil {
		return
	}
	sp.PC = v.groupPCFor(sid, sp.PC)
	for i := range sp.IfEntries {
		sp.IfEntries[i].EntryPC = v.groupPCFor(sid, sp.IfEntries[i].EntryPC)
		sp.IfEntries[i].EndPC = v.groupPCFor(sid, sp.IfEntries[i].EndPC)
	}
	for i := range sp.GosubEntries {
		sp.GosubEntries[i].ReturnPC = v.groupPCFor(uint32(sp.GosubEntries[i].ReturnScript),
			sp.GosubEntries[i].ReturnPC)
	}
	for i := range sp.LoopEntries {
		sp.LoopEntries[i].BodyPC = v.groupPCFor(sid, sp.LoopEntries[i].BodyPC)
		sp.LoopEntries[i].EndPC = v.groupPCFor(sid, sp.LoopEntries[i].EndPC)
	}
}

// ScriptPosOf 把一个执行位投影成 SCRIPTPOS 快照（不含尾部 u8，官方样本恒 0）。
//
// 脚本名从 yst_list 的路径表取（引擎 task+0x3c 的脚本路径原始字节），
// 找不到名字说明脚本号越界/表不完整 —— 必须报错，不能写一个空名字出去
// （官方读档会按空路径失败）。
//
// 帧位与 pc 在**这里**换算成 code 段字节偏移（DIV-RT-084）：官方存档的 pc
// 是下一组的 code 偏移，写组下标会让官方从指令中段起跳（0.289 官方 exe
// 实测 EIP=0 崩溃）。判据是脚本有没有 code 偏移表，不按版本号分支。
func (v *Vm) ScriptPosOf(exec *ExecState) (*ScriptPos, diag.Diag) {
	if exec == nil {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript),
			"SCRIPTPOS: 执行位为空")
	}
	sid := exec.ScriptID
	if sid > 0xFFFF {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript),
			"SCRIPTPOS: 脚本号 %d 超出 u16", sid)
	}
	name := v.tables.Boot.Scripts.PathOf(uint16(sid))
	if len(name) == 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript),
			"SCRIPTPOS: 脚本号 %d 不在 yst_list 名字表", sid)
	}
	sp := &ScriptPos{
		TextLine:   uint32(int32(exec.TextLine)),
		PC:         v.codeOffsetFor(sid, exec.PC),
		ScriptName: append([]byte(nil), name...),
	}
	for _, f := range exec.IfStack {
		sp.IfEntries = append(sp.IfEntries, IfEntry{
			LoopDepth: byte(f.LoopDepth),
			EntryPC:   v.codeOffsetFor(sid, f.EntryPC),
			EndPC:     v.codeOffsetFor(sid, f.EndPC),
		})
	}
	// 基帧（脚本自身入口）不序列化：引擎 GOSUB 栈从第二层起才是调用帧。
	for i := 1; i < len(exec.Frames); i++ {
		f := exec.Frames[i]
		sp.GosubEntries = append(sp.GosubEntries, GosubEntry{
			IfDepth: byte(f.IfDepth), LoopDepth: byte(f.LoopDepth),
			ReturnPC:     v.codeOffsetFor(f.ReturnScript, f.ReturnPC),
			ReturnScript: uint16(f.ReturnScript),
		})
	}
	for _, f := range exec.Loops {
		sp.LoopEntries = append(sp.LoopEntries, LoopEntry{
			IfDepth: byte(f.IfDepth),
			BodyPC:  v.codeOffsetFor(sid, f.BodyPC),
			EndPC:   v.codeOffsetFor(sid, f.EndPC),
			Counter: f.Counter, Limit: f.Limit,
		})
	}
	return sp, diag.Diag{}
}

// EncodeScriptPosFor 按 VM 当前线格式编码执行位（TASKINFO[SCRIPTPOS] 的数据源）。
func (v *Vm) EncodeScriptPosFor(exec *ExecState) ([]byte, diag.Diag) {
	sp, d := v.ScriptPosOf(exec)
	if d.Code != "" {
		return nil, d
	}
	blob, err := EncodeScriptPos(sp, v.ScriptPosWire())
	if err != nil {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript), "%v", err)
	}
	return blob, diag.Diag{}
}

// EncodeScriptPosForTask 是 TASKINFO[SCRIPTPOS] 的数据源：目标任务**没有
// 执行位**时按任务记录投影（脚本号 + 组下标）建一个空执行位再编码。
//
// 参考 `scriptpos_value(exec, facts.sid, facts.pc)` 在 `exec = None` 时构造
// `ExecState::new(sid, pc)`；直接给 nil 会 Fatal「执行位为空」，而官方对
// TASK[ID=别的任务] 仍返回一份合法 SCRIPTPOS（只有 pc/脚本名，无三栈）。
func (v *Vm) EncodeScriptPosForTask(exec *ExecState, sid, pc uint32) ([]byte, diag.Diag) {
	if exec == nil {
		exec = NewExecState(sid, pc)
	}
	return v.EncodeScriptPosFor(exec)
}

// ScriptIDByPath 按脚本名字节反查脚本号（LOAD 的 SCRIPTPOS 恢复用）。
func (v *Vm) ScriptIDByPath(name []byte) (uint32, diag.Diag) {
	for i := range v.tables.Boot.Scripts.Entries {
		e := &v.tables.Boot.Scripts.Entries[i]
		if string(e.Path) == string(name) {
			return e.Index, diag.Diag{}
		}
	}
	return 0, diag.WithDetail(diag.Fatal(diag.CodeScriptPos, diag.BoundaryScript),
		"SCRIPTPOS: 脚本名不在 yst_list 清单:%q", name)
}

// ApplyScriptPos 把引擎 SCRIPTPOS 解出的执行位写回执行状态。
//
// 不触碰 NextVoice（引擎装载器不写 task+0x10）与 TaskInts/TaskFloats/TaskStrs
// （TASK 参数落位，SCRIPTPOS 不序列化）。
//
// 基址口径（对应参考 apply_scriptpos）：
//   - exec.BaseA = IF 栈深度（引擎 task+0x3e 的基址）；
//   - IF 帧不序列化 base A ⇒ 基址 = 该帧压入前的 IF 深度（0 基）；
//   - LOOP 帧的 if_depth 同时作为 base A。
func ApplyScriptPos(exec *ExecState, sp *ScriptPos, scriptID uint32) {
	if exec == nil || sp == nil {
		return
	}
	baseA := byte(len(sp.IfEntries))
	exec.ScriptID = scriptID
	exec.PC = sp.PC
	exec.BaseA = baseA
	exec.TextLine = int64(int32(sp.TextLine))
	exec.IfStack = exec.IfStack[:0]
	for i, e := range sp.IfEntries {
		exec.IfStack = append(exec.IfStack, IfFrame{
			EntryPC: e.EntryPC, EndPC: e.EndPC,
			BaseA: byte(i), LoopDepth: int(e.LoopDepth),
		})
	}
	exec.Loops = exec.Loops[:0]
	for _, e := range sp.LoopEntries {
		exec.Loops = append(exec.Loops, LoopFrame{
			BodyPC: e.BodyPC, EndPC: e.EndPC, Limit: e.Limit, Counter: e.Counter,
			IfDepth: int(e.IfDepth), BaseA: e.IfDepth,
		})
	}
	exec.Frames = exec.Frames[:0]
	exec.Frames = append(exec.Frames, NewGosubFrame(scriptID, sp.PC, baseA))
	for _, e := range sp.GosubEntries {
		f := NewGosubFrame(uint32(e.ReturnScript), e.ReturnPC, e.IfDepth)
		f.IfDepth = int(e.IfDepth)
		f.LoopDepth = int(e.LoopDepth)
		exec.Frames = append(exec.Frames, f)
	}
}

// SetScriptPosWire 注入 TASKINFO[SCRIPTPOS] / 存档任务块的线格式。
//
// 宿主必须按**存档容器版本**注入（版本→格式唯一表在 save_profile.go 的
// ProfileFor）。传 WireUnset 等价于"撤销注入"：ScriptPosWire() 回退到默认 u8。
func (v *Vm) SetScriptPosWire(w ScriptPosWire) {
	if w == WireUnset {
		v.scriptposWire = 0
		return
	}
	v.scriptposWire = int(w)
}

// ScriptPosWire 返回当前线格式。
//
// 优先级：显式注入 → 宿主档案（SaveHostFS 按容器版本给出）→ 参考默认
// WireGosubU8（0.480+ / 0.495 语料形态）。宿主档案优先的意义：会话开机只
// 把容器版本交给存档宿主，不需要再单独调 SetScriptPosWire —— 版本→线格式
// 的唯一表在 ProfileFor，VM 从这里取同一份结论，不会与写盘档案脱节。
//
// 默认 u8 是唯一"能读 0.495 官方档"的安全默认；0.47x 工程必须由容器版本
// 把 WireGosubU16 传进来（宿主档案里 0x0C0/0x138 就是 U16）。
func (v *Vm) ScriptPosWire() ScriptPosWire {
	if w := ScriptPosWire(v.scriptposWire); w != WireUnset {
		return w
	}
	if p, ok := v.saveHost.(interface{ ScriptPosWire() ScriptPosWire }); ok && p != nil {
		if w := p.ScriptPosWire(); w != WireUnset {
			return w
		}
	}
	return WireGosubU8
}
