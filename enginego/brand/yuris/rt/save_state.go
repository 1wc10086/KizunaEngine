package rt

import (
	"encoding/binary"
	"math"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// 存档域的数据形状与块编码（对应参考 yu-save/src/state.rs 的块层 +
// yu-format/src/yssd.rs 的值载荷）。
//
// 引擎的存档是**块预约制**：SAVE 命令把变量/组/图层快照预约到 DNO，
// SAVE[FILE=…] 再统一刷盘成 .sd 文件（YSSD 容器）。LOAD 反向：按块类型
// 恢复（类型 0 → LET 目标整组；类型 2 → 按块内 var_id 直接恢复）。
//
// 本文件只负责"一块长什么样"；文件与会话状态机见 save.go。

// VarSnapshot 是一次变量快照（整组槽位）。
type VarSnapshot struct {
	// Ty 是元素类型（与声明一致；写容器 `ty u32` 1/2/3）。
	Ty ElemType
	// Dims 是各维边界（标量为空）。
	Dims []int
	// Data 是行主序元素，长度 = 维数积（标量 = 1）。
	Data []Value
}

// GroupVarSnapshot 是组块里的一个变量（按 id 恢复）。
type GroupVarSnapshot struct {
	Var  VarRef
	Snap VarSnapshot
}

// 存档块类型（官方 YSSD 的 btype 语义）。
const (
	// SaveBlockTypeVar 是单变量块（含数组）。
	SaveBlockTypeVar byte = 0
	// SaveBlockTypeLayer 是图像块（缩略图）。
	SaveBlockTypeLayer byte = 1
	// SaveBlockTypeGroup 是多变量组块（一个块内 N 条子记录）。
	SaveBlockTypeGroup byte = 2
	// SaveBlockTypeScriptPos 是**内核投影**的任务执行位块。
	//
	// 官方没有 btype 3：任务块的线上形态是 btype 0 的 STR 标量值，载荷 =
	// yssd 值头（ty=3, dims=0, dlen）+ SCRIPTPOS 串。内核把它投影成独立的
	// 块类型只为读写分离（写盘时映射回 btype 0，见 blockBodyFor）。
	SaveBlockTypeScriptPos byte = 3
)

// SaveBlock 是一个已预约的存档块（内核投影，不一定等于线上 btype）。
type SaveBlock struct {
	// Dno 是块号（1..=1024）。0 = 未指定，写容器时退化为 VarID。
	Dno uint32
	// BType 是内核块类型（0/1/2/3；3 写盘时映射为 btype 0 STR 值）。
	BType byte
	// VarID 是块头目标变量 id（组块 = 0，子块各带）。
	VarID uint16
	// Snap 是块类型 0 的整组快照。
	Snap VarSnapshot
	// Subs 是块类型 2 的子变量（顺序 = 工程变量表序）。
	Subs []GroupVarSnapshot
	// Image 是图层块的 RGBA 像素（宿主回放 COPY 命令后取得）。
	Image []byte
	// ImageWidth / ImageHeight 是图像块尺寸（官方载荷必须带 w/h）。
	ImageWidth  uint32
	ImageHeight uint32
	// ScriptPos 是任务块的执行位串（官方序列化形态）。
	//
	// 为什么存原始字节而不是解析后的结构：官方装载器按**固定偏移**读它
	// （u16/u8 GOSUB 计数、尾部 u8），任何一字节错位都会让脚本名整体偏移。
	ScriptPos []byte
	// ScriptPosWire 记录该块写入时的线格式（读档时识别出来，避免猜）。
	ScriptPosWire ScriptPosWire
}

// SaveHost 是存档域宿主（由 session 实现；内核不碰 fs）。
//
// 前五个方法是既有契约（VM 处理器在命令时刻直接调用）；后五个与参考实现
// yu_rt::event::SaveHost 对齐 —— 旧方法保留为适配器，避免改动调用点。
type SaveHost interface {
	// Reserve 预约一个变量块（块类型 0，**快照当前值**）。
	Reserve(dno uint32, varr VarRef, snap VarSnapshot) diag.Diag
	// ReserveGroup 预约一个组块（块类型 2，一个块内 N 条子记录）。
	ReserveGroup(dno uint32, ty ElemType, group byte, vars []GroupVarSnapshot) diag.Diag
	// ReserveImage 预约一个图层快照块（旧形态：只有像素，无尺寸）。
	//
	// 为什么保留：SAVE[ID] 的处理器只拿得到像素字节，改动其签名会破坏
	// handlers；尺寸由宿主在 SAVE 前用 SetImageShape 注入。
	ReserveImage(dno uint32, image []byte) diag.Diag
	// Flush 把已预约块刷成存档文件（成功后释放预约；DIV-RT-085）。
	Flush(name string) diag.Diag
	// LoadFile 读回一个存档文件的全部块。
	LoadFile(name string) ([]SaveBlock, diag.Diag)

	// ApplyEvent 同步应用一条域事件（FILEACT/SAVEINFO/FILEINFO 的事实）。
	ApplyEvent(ev *VmEvent, yscm *YscmTable)
	// ReserveImageBlock 预约一个带尺寸的图层块（新契约）。
	ReserveImageBlock(dno uint32, img CapturedImage) diag.Diag
	// SaveEnd 丢弃全部未刷盘预约（SAVEEND 的语义）。
	SaveEnd()
	// LoadBlock 读一块恢复数据（LOAD[FILE DNO=n]）。
	LoadBlock(file string, dno uint32) (LoadedBlock, diag.Diag)
	// LoadImage 读回一块图层图像（LOAD[FILE DNO=n ID=]）。
	LoadImage(file string, dno uint32) (CapturedImage, diag.Diag)
}

// SaveMemoryHost 是 `MEM` 能力（SAVE/LOAD 内存槽 + 99999 打包）的**可选**
// 扩展接口。
//
// 为什么单列而不是塞进 [SaveHost]：只有带 MEM 参数的命令表（0.481/0.494/
// 0.500/0.555）才需要它；0.495/0.479 的宿主与既有 fake host 加空方法既无
// 意义又会掩盖"这一代确实没有该能力"。VM 用类型断言探测能力（见
// [AsSaveMemoryHost]），命令表是否带 MEM 由语义层决定。
//
// 语义（参考 `file_io.rs` + `yu-save::state`）：
//   - `SAVE[MEM=99999]` 在**预约之前**独立返回：打 0..499 号内存槽包，不
//     处理 DNO/SET/ID/G_*，也不刷文件；
//   - `SAVE[MEM=n]` 把当前块缓冲按 SAVE[FILE] 同型容器序列化到内存槽 n，
//     成功后释放块缓冲（MEM 优先于 FILE：同时给时 FILE 被忽略）；
//   - `LOAD[MEM=n DNO=k]` 从内存槽 n 读块 k（DNO 0 基）；
//   - `LOAD[MEM=99999]` 官方 LOAD **没有** 99999 分支：VM 显式拒绝，不调用
//     本接口；
//   - `LOAD[FILE DNO=1024]`（仅带 MEM 的构建）走 [SaveMemoryHost.LoadMemPack]，
//     读 500 槽包，不写 LET。
type SaveMemoryHost interface {
	// PackMem 是 `SAVE[MEM=99999]`：把 0..499 号内存槽打成 DNO=1024 块体，
	// 留给下一次 SAVE[FILE]/SAVE[MEM] 写出。
	PackMem() diag.Diag
	// SaveMem 是 `SAVE[MEM=n]`：当前块缓冲序列化到内存槽 n。
	SaveMem(mem uint32) diag.Diag
	// LoadMemPack 是 `LOAD[FILE DNO=1024]`（带 MEM 的构建）：读 500 槽包。
	LoadMemPack(file string) diag.Diag
	// LoadBlockMem 是 `LOAD[MEM=n DNO=k]`：从内存槽读一块（DNO 0 基）。
	LoadBlockMem(mem, dno uint32) (LoadedBlock, diag.Diag)
	// LoadImageMem 是 `LOAD[MEM=n DNO=k ID=...]`：从内存槽读图像块。
	LoadImageMem(mem, dno uint32) (CapturedImage, diag.Diag)
	// DnoLimit 是当前布局允许的 SAVE/LOAD DNO 上限（旧式记录容器放宽；
	// 现代块表 = 1024）。
	DnoLimit() uint32
}

// AsSaveMemoryHost 以可选接口探测宿主的 MEM 能力（nil 安全）。
func AsSaveMemoryHost(host SaveHost) (SaveMemoryHost, bool) {
	if host == nil {
		return nil, false
	}
	m, ok := host.(SaveMemoryHost)
	return m, ok
}

// CommandTableHasMEM 报告工程命令表里某命令（"SAVE"/"LOAD"）是否声明了
// `MEM` 参数。
//
// 这是 **MEM 能力门控的唯一来源**（DIV-RT-078：门控是命令表能力，不是引擎
// 版本号）：
//   - 0.481/0.494/0.500/0.555 商业表的 SAVE/LOAD 带 MEM ⇒ 启用
//     `SAVE[MEM]` / `LOAD[MEM]` / `LOAD[FILE DNO=1024]` 内存包分支与重复
//     DNO 检查；
//   - 0.495 SDK / 0.479 表没有 MEM ⇒ 1024 是普通块，LOAD 落通用单块读取。
//
// 表缺失（nil/未知命令）一律返回 false（保持旧版单块语义）。
func CommandTableHasMEM(t *YscmTable, command string) bool {
	if t == nil {
		return false
	}
	idx := t.IndexOf(command)
	c := t.Command(idx)
	if c == nil {
		return false
	}
	for i := range c.Params {
		if c.Params[i].Name == "MEM" {
			return true
		}
	}
	return false
}

// EncodeSnapshot 把块编码成**自描述信封**（btype u8 + var_id u16 + 载荷）。
//
// 为什么保留这个信封而不是直接产出官方块体：SaveBlocksToYSSD 与既有调用点
// 需要把"块是什么"和"块里的值"一起带走（SaveBlock.Dno 可能与 var_id 不同）；
// 官方块体的 btype/strict/clen/ulen 由容器层（blockBodyFor）负责，两者不混用。
func EncodeSnapshot(b SaveBlock) []byte {
	out := make([]byte, 0, 64)
	out = append(out, b.BType)
	out = appendLE16(out, b.VarID)
	switch b.BType {
	case SaveBlockTypeScriptPos:
		// 任务块只写原始位串（官方按固定偏移读，任何"顺手结构化"的重排
		// 都会让脚本名整体错位）。
		return append(out, b.ScriptPos...)
	case SaveBlockTypeGroup:
		// 组块信封 = 子记录序列（每条 var_id u16 + 子载荷）。
		for _, sub := range b.Subs {
			out = appendLE16(out, sub.Var.ID)
			payload := encodeValuePayload(sub.Snap)
			out = append(out, payload...)
		}
		return out
	case SaveBlockTypeLayer:
		// 图像块的信封不带官方布局：布局随容器版本，由 blockBodyFor 组装。
		out = appendLE32(out, b.ImageWidth)
		out = appendLE32(out, b.ImageHeight)
		return append(out, b.Image...)
	default:
		return append(out, encodeValuePayload(b.Snap)...)
	}
}

// DecodeSnapshot 解析 EncodeSnapshot 的输出（自描述信封）。
func DecodeSnapshot(body []byte) (SaveBlock, diag.Diag) {
	if len(body) < 3 {
		return SaveBlock{}, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
			"存档块体过短: %d 字节", len(body))
	}
	b := SaveBlock{BType: body[0], VarID: binary.LittleEndian.Uint16(body[1:3])}
	rest := body[3:]
	switch b.BType {
	case SaveBlockTypeScriptPos:
		b.ScriptPos = append([]byte(nil), rest...)
		if LooksLikeScriptPosBlob(b.ScriptPos) {
			if _, wire, err := DecodeScriptPos(b.ScriptPos, WireGosubU8); err == nil {
				b.ScriptPosWire = wire
			}
		}
		return b, diag.Diag{}
	case SaveBlockTypeLayer:
		if len(rest) >= 8 {
			// 信封自带 w/h（不是官方 A 段描述符，仅供内核投影使用）。
			b.ImageWidth = format.U32At(rest, 0)
			b.ImageHeight = format.U32At(rest, 4)
			b.Image = append([]byte(nil), rest[8:]...)
			return b, diag.Diag{}
		}
		// 旧内核产物是裸像素：尺寸未知，调用方只能按字节长度处理。
		b.Image = append([]byte(nil), rest...)
		return b, diag.Diag{}
	case SaveBlockTypeGroup:
		p := 0
		for p+2 <= len(rest) {
			id := binary.LittleEndian.Uint16(rest[p : p+2])
			p += 2
			snap, used, d := decodeValuePayload(rest[p:])
			if d.Code != "" {
				return b, d
			}
			b.Subs = append(b.Subs, GroupVarSnapshot{Var: VarRef{Space: spaceForElem(snap.Ty), ID: id}, Snap: snap})
			p += used
		}
		return b, diag.Diag{}
	default:
		// 块类型 0：载荷是官方 YssdValue；信封精确消耗（多字节即损坏）。
		snap, used, d := decodeValuePayload(rest)
		if d.Code != "" {
			return b, d
		}
		if used != len(rest) {
			return b, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
				"块 %d 载荷未精确消耗:读 %d / 总 %d", b.VarID, used, len(rest))
		}
		b.Snap = snap
		return b, diag.Diag{}
	}
}

// appendLE16 追加一个 u16 小端（块内记录头用）。
func appendLE16(dst []byte, v uint16) []byte { return append(dst, byte(v), byte(v>>8)) }

// encodeValuePayload 把快照编码成官方 YssdValue（块类型 0/2 的唯一合法载荷）。
//
// 布局：ty u32(1=INT 2=FLT 3=STR) + 维数 u32 + 边界 u32[维数] + 数据长 u32 + 数据。
// INT/FLT 每元素 8 字节；STR 每元素 `{u32 长度 + 字节}`（长度 = 字节数，无终止符）。
func encodeValuePayload(snap VarSnapshot) []byte {
	v := format.YssdValue{Ty: yssdTypeOf(snap.Ty)}
	v.Dims = make([]uint32, len(snap.Dims))
	for i, d := range snap.Dims {
		v.Dims[i] = uint32(d)
	}
	// 数据长由 Bytes 回填；这里按类型逐元素铺。
	switch snap.Ty {
	case ElemInt:
		var buf []byte
		for _, val := range snap.Data {
			n := int64(0)
			if val.Kind == ValueInt {
				n = val.Int
			}
			buf = binary.LittleEndian.AppendUint64(buf, uint64(n))
		}
		v.Data = buf
	case ElemFloat:
		var buf []byte
		for _, val := range snap.Data {
			f := float64(0)
			if val.Kind == ValueFloat {
				f = val.Float
			}
			buf = binary.LittleEndian.AppendUint64(buf, math.Float64bits(f))
		}
		v.Data = buf
	default:
		var buf []byte
		for _, val := range snap.Data {
			var s []byte
			if val.Kind == ValueStr {
				s = val.Str
			}
			buf = binary.LittleEndian.AppendUint32(buf, uint32(len(s)))
			buf = append(buf, s...)
		}
		v.Data = buf
	}
	return v.Bytes()
}

// decodeValuePayload 解析官方 YssdValue 为一个快照，返回消耗字节数。
func decodeValuePayload(raw []byte) (VarSnapshot, int, diag.Diag) {
	if len(raw) < 8 {
		return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
			"值载荷头过短: %d 字节", len(raw))
	}
	tyRaw := format.U32At(raw, 0)
	if tyRaw < 1 || tyRaw > 3 {
		return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
			"值类型 %d 不在 1(INT)/2(FLT)/3(STR)", tyRaw)
	}
	dimRaw := format.U32At(raw, 4)
	if dimRaw > 8 {
		return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
			"维数 %d > 8(引擎上限)", dimRaw)
	}
	dimsAt := 8
	dlenAt := dimsAt + int(dimRaw)*4
	if dlenAt+4 > len(raw) {
		return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
			"值载荷边界越界")
	}
	dims := make([]int, int(dimRaw))
	for i := range dims {
		dims[i] = int(format.U32At(raw, dimsAt+i*4))
	}
	dlen := int(format.U32At(raw, dlenAt))
	dataAt := dlenAt + 4
	if dlen < 0 || dlen > len(raw)-dataAt {
		return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
			"值载荷数据长越界")
	}
	data := raw[dataAt : dataAt+dlen]
	count := elementCountOf(dims)
	snap := VarSnapshot{Ty: yssdElemOf(tyRaw), Dims: dims}
	switch snap.Ty {
	case ElemInt, ElemFloat:
		// count*8 可能溢出 u64（8 维 u32 上限相乘），溢出成小值会与畸形 dlen
		// 偶然相等而放行；先判 count 上界再乘。
		if count > uint64(dlen)/8 || uint64(dlen) != count*8 {
			return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
				"数据长 %d 与类型/维数闭合不符(应 %d)", dlen, count*8)
		}
		snap.Data = make([]Value, int(count))
		for i := 0; i < int(count); i++ {
			u := binary.LittleEndian.Uint64(data[i*8:])
			if snap.Ty == ElemInt {
				snap.Data[i] = IntValue(int64(u))
			} else {
				snap.Data[i] = FloatValue(math.Float64frombits(u))
			}
		}
	default:
		// STR 逐元素 {u32 长 + 字节}，结构必须恰好装满。
		// 先按"每元素至少 4 字节长度头"卡住 count：畸形维数（如 6 个 u32 上限
		// 相乘远超 u64）若直接拿去 make 容量会 OOM —— 官方按 dlen 闭合校验
		// 拒绝这类载荷，这里先拒绝更早。
		if count > uint64(dlen)/4 {
			return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
				"STR 元素数 %d 超出数据长可容纳", count)
		}
		snap.Data = make([]Value, 0, int(count))
		cursor := 0
		for i := uint64(0); i < count; i++ {
			if cursor+4 > len(data) {
				return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
					"STR 元素长度头越界")
			}
			n := int(format.U32At(data, cursor))
			cursor += 4
			if n < 0 || n > len(data)-cursor {
				return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
					"STR 元素内容越界")
			}
			snap.Data = append(snap.Data, StrValue(append([]byte(nil), data[cursor:cursor+n]...)))
			cursor += n
		}
		if cursor != dlen {
			return VarSnapshot{}, 0, diag.WithDetail(diag.Fatal(diag.CodeSaveCorrupt, diag.BoundaryFormat),
				"STR 数据长 %d 未精确消耗(读 %d)", dlen, cursor)
		}
	}
	used := dataAt + dlen
	// 多变量子块流无长度前缀，靠调用方逐条推进；这里返回消耗量。
	return snap, used, diag.Diag{}
}

func yssdTypeOf(t ElemType) format.YssdValueType {
	switch t {
	case ElemFloat:
		return format.YssdValueFlt
	case ElemStr:
		return format.YssdValueStr
	default:
		return format.YssdValueInt
	}
}

func yssdElemOf(code uint32) ElemType {
	switch code {
	case 2:
		return ElemFloat
	case 3:
		return ElemStr
	default:
		return ElemInt
	}
}

func spaceForElem(t ElemType) VarSpace {
	if t == ElemStr {
		return SpaceDollar
	}
	return SpaceAt
}

// elementCountOf 是维数积；标量 = 1（与官方 element_count 同口径）。
//
// 与 variables.go 的 ElementCount 分开：那个是**变量域热路径**（带 maxElems
// 上限防 OOM）；这里必须还原官方载荷里的真实元素数（超上限要报闭合不符，
// 而不是悄悄截断成一个"看起来能过"的数）。
//
// 乘法**饱和**而不是回绕：8 维 u32 上限的乘积远超 u64，回绕成小值会与畸形
// dlen 偶然相等而放行载荷；饱和值必然大于任何 dlen（≤4GB），稳定落到闭合
// 校验失败分支（与参考实现的饱和口径一致）。
func elementCountOf(dims []int) uint64 {
	if len(dims) == 0 {
		return 1
	}
	n := uint64(1)
	for _, d := range dims {
		if d <= 0 {
			return 0
		}
		if n > ^uint64(0)/uint64(d) {
			return ^uint64(0)
		}
		n *= uint64(d)
	}
	return n
}

// blockBodyFor 组装一个块的**官方块体**（btype/strict/var_id/clen/ulen/压缩载荷）。
//
// 版本相关策略（btype0 var_id、图像布局、SCRIPTPOS 线格式）只来自 ProfileFor；
// 本函数不猜任何布局。
func blockBodyFor(b SaveBlock, version uint32, codec format.BlockCodec) (body []byte, skipped bool, d diag.Diag) {
	profile := ProfileFor(version)
	switch b.BType {
	case SaveBlockTypeVar, SaveBlockTypeScriptPos:
		payload := encodeValuePayload(b.Snap)
		varID := b.VarID
		if b.BType == SaveBlockTypeScriptPos {
			// 任务块线上 = btype0 的 STR 标量：ty=3、dims=[]、dlen=len(blob)。
			wire := ScriptPosWireForContainerVersion(version)
			blob, err := reencodeScriptPos(b.ScriptPos, wire)
			if err != nil {
				// 写不出可读的任务块时**跳过该块**（skipped=true），而不是写一个
				// 空载荷 —— 空块会让整份容器在官方读档时读坏。
				return nil, true, diag.WithDetail(diag.Recoverable(diag.CodeSaveCorrupt, diag.BoundaryFormat),
					"任务块 SCRIPTPOS 重编码失败: %v", err)
			}
			payload = encodeValuePayload(VarSnapshot{Ty: ElemStr, Data: []Value{StrValue(blob)}})
		}
		if profile != nil && profile.Btype0 == Btype0Zero {
			// 0.479 官方产物：btype0 所有块的 var_id 均写 0（LOAD 不消费该字段）。
			varID = 0
		}
		return format.EncodeBlockBodyWith(codec, SaveBlockTypeVar, 1, varID, payload), false, diag.Diag{}
	case SaveBlockTypeGroup:
		subs := make([]format.YssdSubBlockRaw, 0, len(b.Subs))
		for _, sub := range b.Subs {
			subs = append(subs, format.YssdSubBlockRaw{
				VarID: sub.Var.ID,
				Raw:   encodeValuePayload(sub.Snap),
			})
		}
		// 组块外层**不整体压缩**：clen = 内层实际字节长，ulen = Σ(子块 ulen+12)。
		return format.EncodeMultiBodyWith(codec, subs), false, diag.Diag{}
	case SaveBlockTypeLayer:
		if profile == nil || profile.ImageLayout == nil {
			// 该容器版本没有取证过的图像布局：显式跳过并挂号，绝不猜一个
			// 布局写出去（官方会读不了这个块）。
			return nil, true, diag.WithDetail(diag.Recoverable(diag.CodeSaveCorrupt, diag.BoundaryFormat),
				"容器版本 %#x 无图像块布局证据,缩略图块跳过", version)
		}
		if uint64(b.ImageWidth)*uint64(b.ImageHeight)*4 != uint64(len(b.Image)) ||
			b.ImageWidth == 0 || b.ImageHeight == 0 {
			return nil, true, diag.WithDetail(diag.Recoverable(diag.CodeSaveCorrupt, diag.BoundaryFormat),
				"图像块形状非法: %dx%d 需要 %d 字节,实有 %d",
				b.ImageWidth, b.ImageHeight, b.ImageWidth*b.ImageHeight*4, len(b.Image))
		}
		raw := imageBlockEncode(int(b.ImageWidth), int(b.ImageHeight), b.Image, *profile.ImageLayout)
		// strict 是"严格维数标志"，现代官方产物恒 1（含图像块）。
		if profile.ImageLayout.IsV555() {
			return format.EncodeBlockBodyZlib9(SaveBlockTypeLayer, 1, 0, raw), false, diag.Diag{}
		}
		return format.EncodeBlockBodyWith(codec, SaveBlockTypeLayer, 1, 0, raw), false, diag.Diag{}
	}
	return nil, true, diag.WithDetail(diag.Recoverable(diag.CodeInternal, diag.BoundaryDomain),
		"未知块类型 %d", b.BType)
}

// reencodeScriptPos 把任意一代的执行位串重编码成目标代。
//
// 为什么必须重编码：读官方 0.479 档（u16 + 尾部 u8）后再写到 0.495 目标时，
// 直接沿用原字节会让官方读出的脚本名整体偏移 4 字符。
func reencodeScriptPos(blob []byte, wire ScriptPosWire) ([]byte, error) {
	sp, _, err := DecodeScriptPos(blob, wire)
	if err != nil {
		return nil, err
	}
	sp.TailByte = 0
	return EncodeScriptPos(sp, wire)
}

// CouldBeScriptPosValue 报告一个值快照是否可能是官方任务块（STR 标量 +
// SCRIPTPOS 魔数）。官方任务块没有独立 btype，只能靠形状识别。
func CouldBeScriptPosValue(snap VarSnapshot) bool {
	if snap.Ty != ElemStr || len(snap.Dims) != 0 || len(snap.Data) != 1 {
		return false
	}
	if snap.Data[0].Kind != ValueStr {
		return false
	}
	return LooksLikeScriptPosBlob(snap.Data[0].Str)
}

// BuildSnapshotFromSlot 把一个变量槽位转成快照。
func BuildSnapshotFromSlot(slot *VarSlot, indices []int64, single Value, hasSingle bool) (VarSnapshot, bool) {
	if slot == nil {
		return VarSnapshot{}, false
	}
	if hasSingle && len(indices) > 0 {
		return VarSnapshot{Ty: slot.Ty, Dims: append([]int(nil), slot.Dims...), Data: []Value{single}}, true
	}
	out := VarSnapshot{Ty: slot.Ty, Dims: append([]int(nil), slot.Dims...)}
	out.Data = make([]Value, len(slot.Data))
	for i := range slot.Data {
		out.Data[i] = slot.Data[i].Clone()
	}
	return out, true
}

// GlobalsOfGroup 收集某组（1 基）的全局变量快照（kind=1 且组号匹配）。
// 组号 ≥ 5 的记录没有否决项，照常收集。
func (v *Vm) GlobalsOfGroup(ty ElemType, group byte) []GroupVarSnapshot {
	var out []GroupVarSnapshot
	for i := range v.tables.Boot.Vars.Records {
		rec := &v.tables.Boot.Vars.Records[i]
		if rec.Kind != 1 || rec.Group != group {
			continue
		}
		ref := VarRef{Space: elemSpaceFor(ty, *rec), ID: rec.VarID}
		slot := v.store.Slot(ref)
		if slot == nil {
			continue
		}
		snap, ok := BuildSnapshotFromSlot(slot, nil, Value{}, false)
		if !ok {
			continue
		}
		out = append(out, GroupVarSnapshot{Var: ref, Snap: snap})
	}
	// 顺序 = **工程变量表序**（ysv 记录天然按表序，官方 REA 0x44ca8a 也是
	// 枚举 [0x801724] 记录逐个成子块）。**不按 id 排序**：官方子块顺序与
	// 变量表声明序一致，按 id 重排会让 0.479 官方块与我们的块顺序不同。
	return out
}

// RestoreSnapshot 按快照恢复一个变量（整槽重建，写描述符 + 类型数组）。
//
// 目标未声明时**按快照形状声明**再恢复：协议层整域读档（ReadSlot）面对的是
// 刚启动的空变量域，那里的目标本来就不存在；按快照重建是官方行为
// （LOAD 处理体按块内 var_id 直接写回，不要求 LET 目标）。
func (v *Vm) RestoreSnapshot(varr VarRef, snap VarSnapshot) diag.Diag {
	if !v.store.IsDeclared(varr) {
		v.store.Declare(varr, snap.Ty, snap.Dims, snap.Ty.DefaultValue())
	}
	return v.store.RestoreElements(varr, snap.Data)
}

// RestoreSnapshotStrict 是脚本 LOAD 路径的恢复（与参考 restore_snapshot 同口径）。
//
// 与 RestoreSnapshot 的差别只有一条：目标**必须已声明**。脚本侧读档的正确
// 语义是"读档前脚本先声明同型变量"（手册 load.html），未声明就按块形状凭空
// 建一个新变量会把 0.479 的标量块错写成整组（官方 QLOAD 报维数不符）。
func (v *Vm) RestoreSnapshotStrict(varr VarRef, snap VarSnapshot) diag.Diag {
	if !v.store.IsDeclared(varr) {
		return diag.WithDetail(diag.Recoverable(diag.CodeVarUndeclared, diag.BoundaryScript),
			"LOAD 目标未声明 %s(手册:读档前脚本须先声明同型变量)", varr.Display())
	}
	return v.store.RestoreElements(varr, snap.Data)
}

// EnsureSdExt 给存档名补 .sd 扩展名（手册 file/save.html）。
func EnsureSdExt(name string) string {
	if len(name) >= 3 && name[len(name)-3:] == ".sd" {
		return name
	}
	return name + ".sd"
}

// SaveBlocksToYSSD 把块列表编码成 YSSD 容器（官方逐字节写路径的投影）。
//
// 版本相关策略（btype0 var_id、图像布局、SCRIPTPOS 线格式）按 version 的档案；
// 未取证版本不猜图像布局（该块跳过，其余照常写）。
func SaveBlocksToYSSD(blocks []SaveBlock, version uint32, codec format.BlockCodec) []byte {
	if version == 0 {
		version = codec.DefaultContainerVersion()
	}
	w := format.NewYssdWriter(version)
	for _, b := range blocks {
		body, skipped, _ := blockBodyFor(b, version, codec)
		if skipped {
			continue
		}
		dno := b.Dno
		if dno == 0 {
			dno = uint32(b.VarID)
		}
		w.SetBlock(dno, body)
	}
	return w.Build()
}

// YSSDToSaveBlocks 解析 YSSD 容器为块列表。
//
// 官方任务块的线上形态是 btype0 的 STR 标量，因此**块类型保持 0**（游戏自己
// 的 LOAD 会把它当字符串恢复到 LET 目标）；识别出的 SCRIPTPOS 串与线格式
// 作为附加字段挂在块上，供任务恢复路径按需消费。
func YSSDToSaveBlocks(data []byte, version ...uint32) ([]SaveBlock, diag.Diag) {
	wantVersion := uint32(0)
	if len(version) > 0 {
		wantVersion = version[0]
	}
	save, d := format.ParseYssd(data, "save")
	if d.Code != "" {
		return nil, d
	}
	// 线格式按目标版本档案；未指定时用容器自身版本（跨代读档必须识别源档
	// 是 u16 还是 u8 代，不能拿目标版本硬猜）。
	wire := ScriptPosWireForContainerVersion(save.Version)
	if wantVersion != 0 {
		wire = ScriptPosWireForContainerVersion(wantVersion)
	}
	var out []SaveBlock
	for i := range save.Entries {
		entry := &save.Entries[i]
		// DNO=1024 在带 MEM 能力的构建里可能是 `SAVE[MEM=99999]` 的 500 槽
		// 内存包（DIV-RT-075 已把旧"嵌套容器"定性更正为固定槽表）。本投影
		// 只处理值/组/图像块，跳过它；包由 LoadMemPack 单独消费（调用方按
		// 命令表 MEM 能力门控，0.495/0.479 的 1024 是普通块）。普通 1024 块
		// 仍按 btype 正常投影 —— 这里只在载荷形态不是值块时跳过。
		if entry.Dno == format.MemPackDNO && entry.Btype == 0 {
			// 内存包的块头是 0/1/0 且载荷不是 YssdValue；先按值解析，失败即
			// 视作包槽跳过（解析成功则是普通 1024 变量块，照常投影）。
			if raw, dd := entry.Decompress("save"); dd.Code == "" {
				if _, _, vd := decodeValuePayload(raw); vd.Code == "" {
					// fallthrough 到下方 switch 的一般路径
				} else {
					continue
				}
			} else {
				continue
			}
		}
		switch entry.Btype {
		case 0:
			raw, d := entry.Decompress("save")
			if d.Code != "" {
				continue
			}
			snap, _, vd := decodeValuePayload(raw)
			if vd.Code != "" {
				continue
			}
			block := SaveBlock{Dno: entry.Dno, BType: SaveBlockTypeVar, VarID: entry.VarID, Snap: snap}
			// 官方任务块的**线上形态就是 btype0 的 STR 标量**。这里**不改 BType**：
			// 游戏自己的 LOAD 脚本会把它当普通字符串恢复（LET 目标），改成内核
			// 的 btype3 投影会让 opLoad 直接跳过它（丢任务位）。只额外挂一个
			// 识别提示（ScriptPos/Wire），供任务恢复路径按需消费。
			if CouldBeScriptPosValue(snap) {
				if _, recognized, err := DecodeScriptPos(snap.Data[0].Str, wire); err == nil {
					block.ScriptPos = append([]byte(nil), snap.Data[0].Str...)
					block.ScriptPosWire = recognized
				}
			}
			out = append(out, block)
		case 2:
			// 外层裸流（不整体压缩）：`entry.Compressed` 就是内层字节，不能
			// 走 entry.Decompress（那会把内层当压缩流解，两代都失败）。
			subs, d := format.ParseMultiPayload(entry.Compressed, "save", entry.Dno)
			if d.Code != "" {
				continue
			}
			block := SaveBlock{Dno: entry.Dno, BType: SaveBlockTypeGroup}
			for j := range subs {
				sraw, d := subs[j].Decompress("save", entry.Dno)
				if d.Code != "" {
					continue
				}
				snap, _, vd := decodeValuePayload(sraw)
				if vd.Code != "" {
					continue
				}
				block.Subs = append(block.Subs, GroupVarSnapshot{
					Var: VarRef{Space: spaceForElem(snap.Ty), ID: subs[j].VarID}, Snap: snap,
				})
			}
			out = append(out, block)
		case 1:
			raw, d := entry.Decompress("save")
			if d.Code != "" {
				continue
			}
			if img, ok := DecodeImageBlock(raw); ok {
				out = append(out, SaveBlock{
					Dno: entry.Dno, BType: SaveBlockTypeLayer, VarID: entry.VarID,
					Image: img.RGBA, ImageWidth: img.Width, ImageHeight: img.Height,
				})
			}
		}
	}
	return out, diag.Diag{}
}
