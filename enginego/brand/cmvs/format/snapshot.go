// 对应 Rust: crates/cmvs-core/src/format/snapshot.rs
//
// 实现范围：SnapshotLayout 及元数据查询（text_version / old_tables / child_slots）、
// 记录分帧表 framing、SnapshotRecord 与 parse_records、MAX_SNAPSHOT、CapturedSave、
// SaveImage、SaveTitle、SaveInfo。
//
// 边界：CVNS CSP1 记录（0xa00..=0xa09）由 snapshot_cvns.go 负责；本文件只保留
// SnapshotCvnsCsp1 布局变体，不实现 CVNS 解码。
//
// 注意：Rust 的 Call/Machine/State 属于 vm 模块，而 Go 的 vm 反向依赖 format，
// 因此这里用最小接口（SnapshotCall / SnapshotMachine / SnapshotState）表达
// 快照命令实际用到的面，适配器放在 vm/session 侧。
package format

import "fmt"

// SnapshotLayout：快照线格式版本组合，选择各记录的版本与对象表上限。
// 对应 Rust SnapshotLayout；常量名按 Rust 变体名 CamelCase（见 PORTING.md 映射约定）。
type SnapshotLayout int

const (
	// 旧 CMVS 布局：text v1、window v1、无版本 scene（image v1、draw v1）、
	// 单 BGM（0x300）、窄表（256 子槽）。考察自 cmvs-20070119。
	SnapshotTextV1SceneLegacy SnapshotLayout = iota
	// 早期 CMVS：text v1、window v1、scene v1（image v2、draw v3、movie v2）、
	// 单 BGM（0x300）、窄表。考察自 cmvs-20071117。
	SnapshotTextV1SceneV1
	// text v1、window v1、scene v2（image v3、draw v4、movie v4）、
	// 双 BGM（0x304）、窄表。考察自 cmvs-20080719。
	SnapshotTextV1SceneV2
	// text v1、window v1、带 0x749 碰撞块的 scene v2、双 BGM、窄表（MEMORIA）。
	SnapshotTextV1SceneV2Collision
	// text v2、window v2（逻辑尺寸、16 按钮）、带 0x749 的 scene v3、
	// 按钮 v2、窄表（NATSUUTA）。
	SnapshotTextV2WindowV2
	// 标准 v2：text v2、window v3（32 按钮）、带 0x749 的 scene v3、
	// 按钮 v2、宽表（768 子槽）。
	SnapshotTextV2
	// 标准 v3：text v3（含 208 字节换行块）、window v3、scene v3、按钮 v2、宽表。
	SnapshotTextV3
	// 晚期 v3：text v3、window v3、scene v4（紧凑 5 词头）、按钮 v2、宽表（1024）。
	SnapshotTextV3SceneV4
	// CVNS CSP1：text v3（允许 4096 字形容量）、动态局部变量界、
	// CVNS 2D scene/message/audio 记录（0xa00..=0xa09），由 snapshot_cvns.go 解码。
	SnapshotCvnsCsp1
)

// TextVersion 对应 Rust text_version：该布局的 text 记录版本（1/2/3）。
func (l SnapshotLayout) TextVersion() uint16 {
	switch l {
	case SnapshotTextV1SceneLegacy, SnapshotTextV1SceneV1, SnapshotTextV1SceneV2, SnapshotTextV1SceneV2Collision:
		return 1
	case SnapshotTextV2WindowV2, SnapshotTextV2:
		return 2
	default: // SnapshotTextV3, SnapshotTextV3SceneV4, SnapshotCvnsCsp1
		return 3
	}
}

// OldTables 对应 Rust old_tables：八文本、四窗口、无 0x6e0/0x8c8、v1 动画与
// 旧正弦模式。即所有 text v1 布局加 NATSUUTA（TextV2WindowV2）。
func (l SnapshotLayout) OldTables() bool {
	return l.TextVersion() == 1 || l == SnapshotTextV2WindowV2
}

// ChildSlots 对应 Rust child_slots：场景子对象槽上限。
func (l SnapshotLayout) ChildSlots() uint16 {
	if l.OldTables() || l == SnapshotCvnsCsp1 {
		return 256
	}
	if l == SnapshotTextV3SceneV4 {
		return 1024
	}
	return 768
}

// uniqueBody 对应 Rust unique_body：取 tag 唯一的记录体；缺失或重复都报错。
func uniqueBody(bytes []byte, records []SnapshotRecord, tag uint16) ([]byte, error) {
	var found []SnapshotRecord
	for _, r := range records {
		if r.Tag == tag {
			found = append(found, r)
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("missing required snapshot record")
	}
	if len(found) > 1 {
		return nil, fmt.Errorf("duplicate snapshot record")
	}
	return bytes[found[0].Body.Start:found[0].Body.End], nil
}

// MaxSnapshot：解码后快照流上限 3 MiB，对应引擎固定的快照缓冲（引擎 +11176）。
// 更大的流在装载时会溢出原缓冲。
const MaxSnapshot = 0x30_0000

// Framing 对应 Rust Framing：单条记录的线格式。
type Framing int

const (
	// FramingShort：u16 长度 + 载荷。
	FramingShort Framing = iota
	// FramingLong：u32 长度 + 载荷。
	FramingLong
	// FramingIndexed：u16 对象下标 + u32 长度 + 载荷。
	FramingIndexed
	// FramingStringPair：两个 u16 长度的字符串；只用于 tag 0x304。
	FramingStringPair
)

// FramingFor 对应 Rust framing：返回 tag 的分帧方式；未知 tag 返回 ok=false。
// 装载器 0x140069fd0 读取的布局与写入器一致。
func FramingFor(tag uint16) (Framing, bool) {
	switch {
	case tag >= 0x100 && tag <= 0x10b,
		tag >= 0x112 && tag <= 0x115,
		tag >= 0x200 && tag <= 0x203,
		tag == 0x240, tag == 0x241, tag == 0x248, tag == 0x300:
		return FramingShort, true
	case tag == 0x242, tag == 0x243,
		tag >= 0x280 && tag <= 0x283,
		tag == 0x310, tag == 0x318, tag == 0x540,
		tag == 0x600, tag == 0x610, tag == 0x620, tag == 0x630,
		tag == 0x6e0,
		tag >= 0x880 && tag <= 0x883,
		tag == 0x900,
		tag == 0xa00, tag == 0xa01, tag == 0xa04, tag == 0xa08, tag == 0xa09:
		return FramingLong, true
	case tag == 0x380, tag == 0x400, tag == 0x6a0, tag == 0x700, tag == 0x800,
		tag == 0x8c0, tag == 0x8c8, tag == 0x8e8,
		tag == 0xa02, tag == 0xa03, tag == 0xa05, tag == 0xa06, tag == 0xa07:
		return FramingIndexed, true
	case tag == 0x304:
		return FramingStringPair, true
	}
	return 0, false
}

// ByteRange 是 Rust std::ops::Range<usize> 的 Go 对应（[Start, End)）。
type ByteRange struct {
	Start int
	End   int
}

// SnapshotRecord 对应 Rust SnapshotRecord：一条已分帧记录。
type SnapshotRecord struct {
	Offset int
	Tag    uint16
	Index  uint16
	// HasIndex 区分 Option<u16>：仅 Indexed 分帧为 true。
	HasIndex bool
	// Body 是长度字段之后的载荷；StringPair 时为两个长度前缀字符串的整体。
	Body ByteRange
}

// snapshotTake 对应 Rust take：越界（含加法溢出）报错。
func snapshotTake(bytes []byte, at *int, n int) (ByteRange, error) {
	if n < 0 || *at < 0 || *at > len(bytes) || n > len(bytes)-*at {
		return ByteRange{}, fmt.Errorf("snapshot record exceeds stream")
	}
	r := ByteRange{Start: *at, End: *at + n}
	*at = r.End
	return r, nil
}

func snapshotWord(bytes []byte, at *int) (uint16, error) {
	r, err := snapshotTake(bytes, at, 2)
	if err != nil {
		return 0, err
	}
	return uint16(bytes[r.Start]) | uint16(bytes[r.Start+1])<<8, nil
}

func snapshotDword(bytes []byte, at *int) (uint32, error) {
	r, err := snapshotTake(bytes, at, 4)
	if err != nil {
		return 0, err
	}
	return wordLE(bytes[r.Start:]), nil
}

// ParseSnapshotRecords 对应 Rust parse_records：遍历已解码的 CSV2 section 0，
// 不解释载荷。未知 tag 直接报错（原装载器遇到会静默停止恢复）。
func ParseSnapshotRecords(bytes []byte) ([]SnapshotRecord, error) {
	if len(bytes) > MaxSnapshot {
		return nil, fmt.Errorf("snapshot exceeds original 3 MiB buffer")
	}
	var records []SnapshotRecord
	at := 0
	for at < len(bytes) {
		offset := at
		tag, err := snapshotWord(bytes, &at)
		if err != nil {
			return nil, err
		}
		var index uint16
		var hasIndex bool
		var body ByteRange
		framing, ok := FramingFor(tag)
		if !ok {
			return nil, fmt.Errorf("unknown snapshot record tag")
		}
		switch framing {
		case FramingShort:
			n, err := snapshotWord(bytes, &at)
			if err != nil {
				return nil, err
			}
			body, err = snapshotTake(bytes, &at, int(n))
			if err != nil {
				return nil, err
			}
		case FramingLong:
			n, err := snapshotDword(bytes, &at)
			if err != nil {
				return nil, err
			}
			body, err = snapshotTake(bytes, &at, int(n))
			if err != nil {
				return nil, err
			}
		case FramingIndexed:
			index, err = snapshotWord(bytes, &at)
			if err != nil {
				return nil, err
			}
			hasIndex = true
			n, err := snapshotDword(bytes, &at)
			if err != nil {
				return nil, err
			}
			body, err = snapshotTake(bytes, &at, int(n))
			if err != nil {
				return nil, err
			}
		case FramingStringPair:
			start := at
			for i := 0; i < 2; i++ {
				n, err := snapshotWord(bytes, &at)
				if err != nil {
					return nil, err
				}
				if _, err := snapshotTake(bytes, &at, int(n)); err != nil {
					return nil, err
				}
			}
			body = ByteRange{Start: start, End: at}
		}
		records = append(records, SnapshotRecord{Offset: offset, Tag: tag, Index: index, HasIndex: hasIndex, Body: body})
	}
	return records, nil
}

// CapturedSave 对应 Rust CapturedSave：已准备好的 600 字节存档头、编码后的
// 快照记录流（section 0）与主脚本内存镜像（section 2）。
type CapturedSave struct {
	Header      [saveHeaderSize]byte
	Snapshot    []byte
	ScriptImage []byte
}

// SaveImageKind 对应 Rust SaveImage 的三个变体。
type SaveImageKind int

const (
	// SaveImageAbsent：尚未捕获快照；写存档槽直接返回不写。原版缓冲指针为空。
	SaveImageAbsent SaveImageKind = iota
	// SaveImageUnavailable：捕获点因策略禁用快照构建。写档显式失败，不伪造快照。
	SaveImageUnavailable
	// SaveImageCaptured：执行中捕获或从存档槽读入的完整快照。
	SaveImageCaptured
)

// SaveImage 对应 Rust SaveImage 枚举（Go 用 Kind + 变体字段表达）。
type SaveImage struct {
	Kind     SaveImageKind
	Script   []byte // Unavailable：当前脚本名
	PC       uint32 // Unavailable：当前 PC（Rust usize；Go Machine.PC 为 uint32）
	Captured *CapturedSave
}

// HandleUnavailable 对应 Rust SaveImage::handle_unavailable：
// 先校验并应用唯一的实时状态变更（清 bit 0），再完成无参系统命令（推进 PC、清 repeat），
// 最后把捕获槽标为不可用。
func (s *SaveImage) HandleUnavailable(call SnapshotCall) error {
	pc := call.PC()
	m := call.Machine()
	if err := m.SnapshotState().SetBit(0, false); err != nil {
		return fmt.Errorf("snapshot pc 0x%x command 0x22b2: %w", pc, err)
	}
	if err := call.Complete(0x4000); err != nil {
		return err
	}
	*s = SaveImage{
		Kind:   SaveImageUnavailable,
		Script: append([]byte(nil), m.SnapshotCurrentName()...),
		PC:     m.SnapshotPC(),
	}
	return nil
}

// CaptureUnavailable 对应 Rust SaveImage::capture_unavailable：
// 应用 0x140069270 唯一对 VM 可见的副作用——捕获副本里置 bit 0，实时状态清 bit 0。
// Rust 返回 Result<(), &'static str>；Go 用 error。
func (s *SaveImage) CaptureUnavailable(vm SnapshotMachine) error {
	if err := vm.SnapshotState().SetBit(0, false); err != nil {
		return err
	}
	*s = SaveImage{
		Kind:   SaveImageUnavailable,
		Script: append([]byte(nil), vm.SnapshotCurrentName()...),
		PC:     vm.SnapshotPC(),
	}
	return nil
}

// SaveTitle 对应 Rust SaveTitle：脚本定义的存档标题，追加到存档 label 并写入
// 快照记录 0x100。引擎 +11840；构造 0x140016e20 置空，0x2162 替换。
type SaveTitle struct {
	bytes []byte
}

// Bytes 返回标题原始字节（SJIS，不解码）。
func (t *SaveTitle) Bytes() []byte { return t.bytes }

// Restore 对应 Rust restore：记录 0x100 恢复标题。
func (t *SaveTitle) Restore(title []byte) {
	t.bytes = append([]byte(nil), title...)
}

// Handle 对应 Rust SaveTitle::handle：解析命令 0x2162 的字符串参数。
// Go 版本把命令号留在调用方（Rust 从 call.command 取，这里只需要 0x2162 的语义）。
func (t *SaveTitle) Handle(call SnapshotCall) error {
	pc := call.PC()
	raw, err := call.Argument(4, "title")
	if err != nil {
		return err
	}
	title, err := call.ResolveString(raw)
	if err != nil {
		return err
	}
	if len(title) >= 128 {
		// 原版跳过拷贝并置 +12056 bit 8，该位未建模。
		return fmt.Errorf("snapshot pc 0x%x command 0x2162: save title of 128+ bytes sets an unmodeled flag", pc)
	}
	if err := call.Complete(0x4004); err != nil {
		return err
	}
	t.bytes = append([]byte(nil), title...)
	return nil
}

// SaveInfo 对应 Rust SaveInfo([Option<u32>; 3])：存档头偏移 528/532/536 的三个
// 可选元数据字。CMVS 读档时把偏移 532 的字清 0；CVNS 三个都恢复。
type SaveInfo struct {
	values  [3]uint32
	present [3]bool
}

// Values 返回三个字及其是否已设置（对应 [Option<u32>; 3]）。
func (i SaveInfo) Values() ([3]uint32, [3]bool) { return i.values, i.present }

// Handle 对应 Rust SaveInfo::handle：命令 0x2b9 写第一个字（完成 0x4004），
// 0x2ba 写后两个字（完成 0x4008）。
func (i *SaveInfo) Handle(call SnapshotCall, command uint16) error {
	first, err := call.Argument(4, "first word")
	if err != nil {
		return err
	}
	if command == 0x2b9 {
		if err := call.Complete(0x4004); err != nil {
			return err
		}
		i.values[0], i.present[0] = first, true
	} else {
		second, err := call.Argument(8, "second word")
		if err != nil {
			return err
		}
		if err := call.Complete(0x4008); err != nil {
			return err
		}
		i.values[1], i.present[1] = first, true
		i.values[2], i.present[2] = second, true
	}
	return nil
}

// Restore 对应 Rust restore：读档 0x140081960 从头 528/532/536 取三个字。
func (i *SaveInfo) Restore(words [3]uint32) {
	i.values = words
	i.present = [3]bool{true, true, true}
}

// SnapshotState 是 Rust vm::evaluate::State 在快照捕获/恢复路径用到的最小面。
// *vm.State 的方法签名与之一一对应；format 不能导入 vm（vm 依赖 format）。
type SnapshotState interface {
	Integer(index uint32) (int32, bool)
	FloatBits(index uint32) (uint32, bool)
	Bit(index uint32) (bool, bool)
	String(index uint32) ([]byte, bool)
	SetInteger(index uint32, value int32) error
	FillFloats(start uint32, count uint32, bits uint32) error
	SetBit(index uint32, value bool) error
	SetString(index uint32, bytes []byte) error
}

// SnapshotMachine 是 Rust Machine 在快照命令里用到的最小面。
// 适配器（vm 侧）负责把 Machine.State/PC/当前脚本名投影到这里。
type SnapshotMachine interface {
	SnapshotState() SnapshotState
	SnapshotPC() uint32
	SnapshotCurrentName() []byte
}

// SnapshotCall 是 Rust vm::dispatch::Call 在快照命令里用到的最小面：
// 读 PC、取 VM、完成命令、读参数、解析字符串。
type SnapshotCall interface {
	PC() uint32
	Machine() SnapshotMachine
	Complete(result uint16) error
	Argument(distance int, name string) (uint32, error)
	ResolveString(raw uint32) ([]byte, error)
}
