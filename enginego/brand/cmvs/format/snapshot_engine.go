// 对应 Rust: crates/cmvs-core/src/format/snapshot/engine.rs
//
// 实现范围：完整快照记录流的 EngineSnapshot（写入器 0x140069270 的发出顺序），
// 含 decode_with_layout / encode_with_layout 与 SnapshotWriter。
//
// 约定：带类型模型的记录用类型；未建模的子系统的记录保留原始载荷字节
// （RawObjects / Effects / Cameras）。decode 只接受规范顺序，encode 复现之，
// 因而解码再编码原版快照得到相同字节。
//
// 边界：TextObject 见 snapshot_visual_text.go，SavedWindow/SavedScene 见
// snapshot_visual.go，LocalVariables 见 snapshot_variables.go。
package format

import (
	"bytes"
	"fmt"
)

// 仅在对象存在时写出的对象记录，按顺序给出 (tag, 表大小)。
var snapshotObjectTables = [9]struct {
	tag  uint16
	size uint16
}{
	{0x6a0, 2},
	{0x380, 12},
	{0x400, 8},
	{0x700, 256},
	{0x800, 4},
	{0x8c0, 6},
	{0x8c8, 8},
	{0x540, 1},
	{0x8e8, 3},
}

// 对象表之后的单可选效果记录：+4624、+4616、+4632、+4640。
var snapshotEffectTags = [4]uint16{0x600, 0x610, 0x620, 0x630}

// RawObjectKey 是 raw_objects 的 (tag, index) 键（Rust BTreeMap<(u16,u16), Vec<u8>>）。
type RawObjectKey struct {
	Tag   uint16
	Index uint16
}

// EngineSnapshot 对应 Rust EngineSnapshot：引擎快照的全部记录。
type EngineSnapshot struct {
	// 记录 0x100：存档标题（+11840，0x2162）。
	SaveTitle []byte
	// 记录 0x101：场景标题（+14336，0x2161）。
	SceneTitle []byte
	// 记录 0x102..=0x105：主/公共脚本名。
	ScriptNames [4][]byte
	// 记录 0x112..=0x115：内存镜像大小（装载器只保留槽 0）。
	ScriptSizes [4]uint32
	// 记录 0x106：活动脚本槽。
	ActiveSlot uint32
	// 记录 0x107：脚本程序计数器。
	PC uint32
	// 记录 0x108：命令重复计数。
	RepeatCount uint32
	// 记录 0x109：十个 VM 计时器字（+14748）。
	Timers [10]uint32
	// 记录 0x10a：存档菜单第二组启用标志（0/1；恢复时随后强制启用第二组）。
	Word16584 uint32
	// 记录 0x10b：序列化回调表（1796 字节，+14788）。
	Callbacks []byte
	// 记录 0x200：清屏颜色。
	ClearColor uint32
	// 记录 0x201：引擎状态字（捕获为 1；运行期恢复拒绝非 1）。
	Word11144 uint32
	// 记录 0x202：存档菜单弹窗启用标志。
	Word12092 uint32
	// 记录 0x203：深度清除标志。
	DepthClear uint32
	// 记录 0x240：参数栈指针。
	StackPointer uint32
	// 记录 0x241：活动调用帧深度。
	FrameDepth uint32
	// 记录 0x242：调用帧基址。
	Frames [64]uint32
	// 记录 0x243：序列化参数栈（0x10000 字节）。
	Stack []byte
	// 记录 0x248：系统结果寄存器（0..=6 整数，7..=10 原始 f32 位）。
	SystemResults [11]uint32
	// 记录 0x280..=0x283：局部变量库。
	Variables LocalVariables
	Texts     [12]*TextObject
	Windows   [8]*SavedWindow
	Objects   map[uint8]*SavedScene
	// 其它对象记录（0x6a0、0x800、0x8c0、0x8c8、0x540、0x8e8），按 (tag, index) 存原始载荷。
	RawObjects map[RawObjectKey][]byte
	// 记录 0x600/0x610/0x620/0x630：存在时的效果槽原始载荷。
	Effects [4][]byte
	// 记录 0x6e0：动作序列状态（窄布局省略，此时编码要求为空，+4736）。
	Record6e0 []byte
	// 记录 0x880..=0x883：屏幕相机 (0,1) 与设备视图 (0,1)。
	// TextV1SceneLegacy 省略 0x881/0x883（槽 1/3 必须为空）。
	Cameras [4][]byte
	// 记录 0x900：主脚本保存的可变数据段。
	ScriptData []byte
	// 记录 0x304（旧布局为 0x300）：主/次 BGM 曲名；单 BGM 布局要求 bgm[1] 为空。
	BGM [2][]byte
	// 记录 0x310：音效通道表（312 字节，+1656）。
	SoundChannels []byte
	// 记录 0x318：音频设备状态（+4456）。
	SoundDevice []byte
}

// snapshotCString 对应 Rust engine.rs 的 c_string：载荷必须是恰好一个 C 字符串。
func snapshotCString(body []byte) ([]byte, error) {
	if len(body) == 0 || body[len(body)-1] != 0 || bytes.IndexByte(body[:len(body)-1], 0) >= 0 {
		return nil, fmt.Errorf("snapshot string record is not one C string")
	}
	return append([]byte(nil), body[:len(body)-1]...), nil
}

func snapshotWord32(body []byte) (uint32, error) {
	words, err := snapshotWords(body, 1)
	if err != nil {
		return 0, err
	}
	return words[0], nil
}

// snapshotWords 对应 Rust engine.rs 的 words::<N>：长度必须恰为 N*4。
func snapshotWords(body []byte, n int) ([]uint32, error) {
	if len(body) != n*4 {
		return nil, fmt.Errorf("snapshot word record has unexpected length")
	}
	out := make([]uint32, n)
	for i := range out {
		out[i] = wordLE(body[i*4:])
	}
	return out, nil
}

// 对象表之前的固定顺序全局记录。
var snapshotHeadTags = [29]uint16{
	0x100, 0x101, 0x102, 0x103, 0x104, 0x105, 0x112, 0x113, 0x114, 0x115, 0x106, 0x107, 0x108,
	0x109, 0x10a, 0x10b, 0x200, 0x201, 0x202, 0x203, 0x240, 0x241, 0x242, 0x243, 0x248, 0x280,
	0x281, 0x282, 0x283,
}

var snapshotTailTags = [8]uint16{0x6e0, 0x880, 0x881, 0x882, 0x883, 0x900, 0x304, 0x310}

// DecodeEngineSnapshot 对应 Rust EngineSnapshot::decode（默认 TextV3 布局）。
func DecodeEngineSnapshot(data []byte) (*EngineSnapshot, error) {
	return DecodeEngineSnapshotWithLayout(data, SnapshotTextV3)
}

// DecodeEngineSnapshotWithLayout 对应 Rust EngineSnapshot::decode_with_layout。
func DecodeEngineSnapshotWithLayout(data []byte, layout SnapshotLayout) (*EngineSnapshot, error) {
	textV1 := layout.OldTables()
	legacy := layout == SnapshotTextV1SceneLegacy
	textV1SceneV1 := legacy || layout == SnapshotTextV1SceneV1
	records, err := ParseSnapshotRecords(data)
	if err != nil {
		return nil, err
	}
	at := 0
	next := func(tag uint16) ([]byte, error) {
		if at >= len(records) || records[at].Tag != tag {
			return nil, fmt.Errorf("snapshot records are not in writer order")
		}
		record := records[at]
		at++
		return data[record.Body.Start:record.Body.End], nil
	}
	head := make([][]byte, 0, len(snapshotHeadTags))
	for _, tag := range snapshotHeadTags {
		body, err := next(tag)
		if err != nil {
			return nil, err
		}
		head = append(head, body)
	}
	strings := make([][]byte, 6)
	for i := 0; i < 6; i++ {
		s, err := snapshotCString(head[i])
		if err != nil {
			return nil, err
		}
		strings[i] = s
	}
	stack := head[23]
	if len(head[15]) != 1796 || len(stack) != 0x10000 {
		return nil, fmt.Errorf("snapshot fixed-size record has unexpected length")
	}
	var variableRecords []byte
	for i, tag := range []uint16{0x280, 0x281, 0x282, 0x283} {
		body := head[25+i]
		variableRecords = append(variableRecords, byte(tag), byte(tag>>8))
		n := uint32(len(body))
		variableRecords = append(variableRecords, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
		variableRecords = append(variableRecords, body...)
	}
	variables, err := DecodeLocalVariables(variableRecords)
	if err != nil {
		return nil, err
	}
	out := &EngineSnapshot{
		SaveTitle:     strings[0],
		SceneTitle:    strings[1],
		ScriptNames:   [4][]byte{strings[2], strings[3], strings[4], strings[5]},
		Callbacks:     append([]byte(nil), head[15]...),
		Stack:         append([]byte(nil), stack...),
		Variables:     *variables,
		Objects:       make(map[uint8]*SavedScene),
		RawObjects:    make(map[RawObjectKey][]byte),
		Cameras:       [4][]byte{},
		BGM:           [2][]byte{},
		SoundChannels: nil,
		SoundDevice:   nil,
	}
	for i := 0; i < 4; i++ {
		if out.ScriptSizes[i], err = snapshotWord32(head[6+i]); err != nil {
			return nil, err
		}
	}
	if out.ActiveSlot, err = snapshotWord32(head[10]); err != nil {
		return nil, err
	}
	if out.PC, err = snapshotWord32(head[11]); err != nil {
		return nil, err
	}
	if out.RepeatCount, err = snapshotWord32(head[12]); err != nil {
		return nil, err
	}
	timers, err := snapshotWords(head[13], 10)
	if err != nil {
		return nil, err
	}
	copy(out.Timers[:], timers)
	if out.Word16584, err = snapshotWord32(head[14]); err != nil {
		return nil, err
	}
	if out.ClearColor, err = snapshotWord32(head[16]); err != nil {
		return nil, err
	}
	if out.Word11144, err = snapshotWord32(head[17]); err != nil {
		return nil, err
	}
	if out.Word12092, err = snapshotWord32(head[18]); err != nil {
		return nil, err
	}
	if out.DepthClear, err = snapshotWord32(head[19]); err != nil {
		return nil, err
	}
	if out.StackPointer, err = snapshotWord32(head[20]); err != nil {
		return nil, err
	}
	if out.FrameDepth, err = snapshotWord32(head[21]); err != nil {
		return nil, err
	}
	frames, err := snapshotWords(head[22], 64)
	if err != nil {
		return nil, err
	}
	copy(out.Frames[:], frames)
	results, err := snapshotWords(head[24], 11)
	if err != nil {
		return nil, err
	}
	copy(out.SystemResults[:], results)

	// 对象表按写入顺序；同一表内下标升序且唯一。
	lastPosition := -1
	lastIndex := uint16(0)
	hasLast := false
	// 窗口与场景共享同一个节点预算计数器（Rust 的 &mut nodes）。
	nodes := 0
	for at < len(records) {
		record := records[at]
		position := -1
		for i := range snapshotObjectTables {
			if snapshotObjectTables[i].tag == record.Tag {
				position = i
				break
			}
		}
		if position < 0 {
			for i, tag := range snapshotEffectTags {
				if tag == record.Tag {
					position = len(snapshotObjectTables) + i
					break
				}
			}
		}
		if position < 0 {
			break
		}
		index := uint16(0)
		if record.HasIndex {
			index = record.Index
		}
		if hasLast && (position < lastPosition || position == lastPosition && index <= lastIndex) {
			return nil, fmt.Errorf("snapshot object records are not in writer order")
		}
		lastPosition, lastIndex, hasLast = position, index, true
		body := data[record.Body.Start:record.Body.End]
		textLimit := uint16(12)
		windowLimit := uint16(8)
		if textV1 {
			textLimit = 8
			windowLimit = 4
		}
		switch {
		case record.Tag == 0x380 && index < textLimit:
			text, err := DecodeTextWithLayout(body, layout)
			if err != nil {
				return nil, err
			}
			out.Texts[index] = text
		case record.Tag == 0x400 && index < windowLimit:
			window, err := DecodeWindowWithLayout(body, &nodes, layout)
			if err != nil {
				return nil, err
			}
			out.Windows[index] = window
		case record.Tag == 0x700 && index < 256:
			scene, err := DecodeSavedSceneWithLayout(body, 0, &nodes, layout)
			if err != nil {
				return nil, err
			}
			out.Objects[uint8(index)] = scene
		case record.Tag == 0x600 || record.Tag == 0x610 || record.Tag == 0x620 || record.Tag == 0x630:
			out.Effects[(record.Tag-0x600)/0x10] = append([]byte(nil), body...)
		default:
			if textV1 && (record.Tag == 0x380 || record.Tag == 0x400 || record.Tag == 0x8c8) {
				return nil, fmt.Errorf("record exceeds text v1 snapshot object tables")
			}
			limit := snapshotObjectTables[position].size
			if index >= limit {
				return nil, fmt.Errorf("snapshot object index exceeds its table")
			}
			out.RawObjects[RawObjectKey{Tag: record.Tag, Index: index}] = append([]byte(nil), body...)
		}
		at++
	}
	for _, window := range out.Windows {
		if window == nil {
			continue
		}
		if out.Texts[window.State.Text] == nil {
			return nil, fmt.Errorf("snapshot window references absent text")
		}
	}

	// Rust 在这里遮蔽了上一个 next 闭包；Go 直接复用同名变量。
	next = func(tag uint16) ([]byte, error) {
		if at >= len(records) || records[at].Tag != tag {
			return nil, fmt.Errorf("snapshot records are not in writer order")
		}
		record := records[at]
		at++
		return data[record.Body.Start:record.Body.End], nil
	}
	tail := make([][]byte, 0, len(snapshotTailTags))
	for _, tag := range snapshotTailTags {
		if textV1 && tag == 0x6e0 || legacy && (tag == 0x881 || tag == 0x883) {
			tail = append(tail, []byte{})
			continue
		}
		readTag := tag
		if textV1SceneV1 && tag == 0x304 {
			readTag = 0x300
		}
		body, err := next(readTag)
		if err != nil {
			return nil, err
		}
		tail = append(tail, body)
	}
	if out.SoundDevice, err = next(0x318); err != nil {
		return nil, err
	}
	out.SoundDevice = append([]byte(nil), out.SoundDevice...)
	if at != len(records) {
		return nil, fmt.Errorf("unexpected snapshot records after 0x318")
	}
	out.Record6e0 = append([]byte(nil), tail[0]...)
	for i := 0; i < 4; i++ {
		out.Cameras[i] = append([]byte(nil), tail[1+i]...)
	}
	out.ScriptData = append([]byte(nil), tail[5]...)
	pair := tail[6]
	if textV1SceneV1 {
		first, err := snapshotCString(pair)
		if err != nil {
			return nil, err
		}
		out.BGM = [2][]byte{first, nil}
	} else {
		if len(pair) < 2 {
			return nil, fmt.Errorf("snapshot BGM pair is truncated")
		}
		first := int(uint16(pair[0]) | uint16(pair[1])<<8)
		// Rust 直接切片；Go 显式检查以免越界 panic。
		if 2+first > len(pair) || 4+first > len(pair) {
			return nil, fmt.Errorf("snapshot BGM pair is truncated")
		}
		name0, err := snapshotCString(pair[2 : 2+first])
		if err != nil {
			return nil, err
		}
		name1, err := snapshotCString(pair[4+first:])
		if err != nil {
			return nil, err
		}
		out.BGM = [2][]byte{name0, name1}
	}
	out.SoundChannels = append([]byte(nil), tail[7]...)
	if len(out.SoundChannels) != 312 {
		return nil, fmt.Errorf("snapshot sound channel record has unexpected length")
	}
	return out, nil
}

// Encode 对应 Rust EngineSnapshot::encode（默认 TextV3 布局）。
func (s *EngineSnapshot) Encode() ([]byte, error) {
	return s.EncodeWithLayout(SnapshotTextV3)
}

// EncodeWithLayout 对应 Rust EngineSnapshot::encode_with_layout。
func (s *EngineSnapshot) EncodeWithLayout(layout SnapshotLayout) ([]byte, error) {
	textV1 := layout.OldTables()
	legacy := layout == SnapshotTextV1SceneLegacy
	textV1SceneV1 := legacy || layout == SnapshotTextV1SceneV1
	if textV1 {
		bad := false
		for i := 8; i < 12; i++ {
			bad = bad || s.Texts[i] != nil
		}
		for i := 4; i < 8; i++ {
			bad = bad || s.Windows[i] != nil
		}
		for key := range s.RawObjects {
			bad = bad || key.Tag == 0x8c8
		}
		bad = bad || len(s.Record6e0) != 0
		bad = bad || textV1SceneV1 && len(s.BGM[1]) != 0
		if bad {
			return nil, fmt.Errorf("state has no text v1 snapshot representation")
		}
	}
	w := &SnapshotWriter{Bytes: make([]byte, 0, 64<<10)}
	if err := w.String(0x100, s.SaveTitle); err != nil {
		return nil, err
	}
	if err := w.String(0x101, s.SceneTitle); err != nil {
		return nil, err
	}
	for i, name := range s.ScriptNames {
		if err := w.String(0x102+uint16(i), name); err != nil {
			return nil, err
		}
	}
	for i, size := range s.ScriptSizes {
		if err := w.Words(0x112+uint16(i), []uint32{size}); err != nil {
			return nil, err
		}
	}
	if err := w.Words(0x106, []uint32{s.ActiveSlot}); err != nil {
		return nil, err
	}
	if err := w.Words(0x107, []uint32{s.PC}); err != nil {
		return nil, err
	}
	if err := w.Words(0x108, []uint32{s.RepeatCount}); err != nil {
		return nil, err
	}
	if err := w.Words(0x109, s.Timers[:]); err != nil {
		return nil, err
	}
	if err := w.Words(0x10a, []uint32{s.Word16584}); err != nil {
		return nil, err
	}
	if err := w.Record(0x10b, nil, s.Callbacks); err != nil {
		return nil, err
	}
	if err := w.Words(0x200, []uint32{s.ClearColor}); err != nil {
		return nil, err
	}
	if err := w.Words(0x201, []uint32{s.Word11144}); err != nil {
		return nil, err
	}
	if err := w.Words(0x202, []uint32{s.Word12092}); err != nil {
		return nil, err
	}
	if err := w.Words(0x203, []uint32{s.DepthClear}); err != nil {
		return nil, err
	}
	if err := w.Words(0x240, []uint32{s.StackPointer}); err != nil {
		return nil, err
	}
	if err := w.Words(0x241, []uint32{s.FrameDepth}); err != nil {
		return nil, err
	}
	if err := w.Words(0x242, s.Frames[:]); err != nil {
		return nil, err
	}
	if err := w.Record(0x243, nil, s.Stack); err != nil {
		return nil, err
	}
	if err := w.Words(0x248, s.SystemResults[:]); err != nil {
		return nil, err
	}
	w.Bytes = append(w.Bytes, s.Variables.EncodeRecords()...)
	for _, table := range snapshotObjectTables {
		for index := uint16(0); index < table.size; index++ {
			var body []byte
			present := false
			var err error
			switch table.tag {
			case 0x380:
				if text := s.Texts[index]; text != nil {
					body, err = EncodeTextWithLayout(text, layout)
					present = true
				}
			case 0x400:
				if window := s.Windows[index]; window != nil {
					body, err = EncodeWindowWithLayout(window, layout)
					present = true
				}
			case 0x700:
				if scene := s.Objects[uint8(index)]; scene != nil {
					body, err = scene.EncodeWithLayout(layout)
					present = true
				}
			default:
				if raw, ok := s.RawObjects[RawObjectKey{Tag: table.tag, Index: index}]; ok {
					body = raw
					present = true
				}
			}
			if err != nil {
				return nil, err
			}
			if present {
				idx := index
				if err := w.Record(table.tag, &idx, body); err != nil {
					return nil, err
				}
			}
		}
	}
	for i, body := range s.Effects {
		if body != nil {
			if err := w.Record(snapshotEffectTags[i], nil, body); err != nil {
				return nil, err
			}
		}
	}
	if !textV1 {
		if err := w.Record(0x6e0, nil, s.Record6e0); err != nil {
			return nil, err
		}
	}
	for i, camera := range s.Cameras {
		if legacy && (i == 1 || i == 3) {
			if len(camera) != 0 {
				return nil, fmt.Errorf("legacy snapshot has only camera zero and view zero")
			}
			continue
		}
		if err := w.Record(0x880+uint16(i), nil, camera); err != nil {
			return nil, err
		}
	}
	if err := w.Record(0x900, nil, s.ScriptData); err != nil {
		return nil, err
	}
	if textV1SceneV1 {
		if err := w.String(0x300, s.BGM[0]); err != nil {
			return nil, err
		}
	} else {
		w.Bytes = append(w.Bytes, 0x04, 0x03) // 0x304 小端
		for _, name := range s.BGM {
			if err := w.Short(len(name) + 1); err != nil {
				return nil, err
			}
			w.Bytes = append(w.Bytes, name...)
			w.Bytes = append(w.Bytes, 0)
		}
	}
	if err := w.Record(0x310, nil, s.SoundChannels); err != nil {
		return nil, err
	}
	if err := w.Record(0x318, nil, s.SoundDevice); err != nil {
		return nil, err
	}
	return w.Bytes, nil
}

// SnapshotWriter 对应 Rust engine.rs 的 Writer：按分帧表写记录。
type SnapshotWriter struct {
	Bytes []byte
}

// Short 写 u16 长度；超过 0xffff 报错（Rust u16::try_from）。
func (w *SnapshotWriter) Short(n int) error {
	if n < 0 || n > 0xffff {
		return fmt.Errorf("snapshot record too long")
	}
	w.Bytes = append(w.Bytes, byte(n), byte(n>>8))
	return nil
}

// Record 写 tag、分帧头与载荷。Indexed 必须给 index；StringPair 由调用方单独写。
func (w *SnapshotWriter) Record(tag uint16, index *uint16, body []byte) error {
	w.Bytes = append(w.Bytes, byte(tag), byte(tag>>8))
	framing, ok := FramingFor(tag)
	if !ok {
		// Rust expect("writer emits known tags") 会 panic；Go 返回错误。
		return fmt.Errorf("unknown snapshot record tag")
	}
	switch framing {
	case FramingShort:
		if err := w.Short(len(body)); err != nil {
			return err
		}
	case FramingLong, FramingIndexed:
		if framing == FramingIndexed {
			if index == nil {
				return fmt.Errorf("indexed snapshot record lacks index")
			}
			w.Bytes = append(w.Bytes, byte(*index), byte(*index>>8))
		}
		if uint64(len(body)) > 0xffff_ffff {
			return fmt.Errorf("snapshot record too long")
		}
		n := uint32(len(body))
		w.Bytes = append(w.Bytes, byte(n), byte(n>>8), byte(n>>16), byte(n>>24))
	case FramingStringPair:
		return fmt.Errorf("string-pair snapshot record is written separately")
	}
	w.Bytes = append(w.Bytes, body...)
	return nil
}

// String 写 NUL 结尾字符串记录；正文含 NUL 报错。
func (w *SnapshotWriter) String(tag uint16, text []byte) error {
	if bytes.IndexByte(text, 0) >= 0 {
		return fmt.Errorf("snapshot string contains NUL")
	}
	body := append(append([]byte(nil), text...), 0)
	return w.Record(tag, nil, body)
}

// Words 写 u32 小端数组记录。
func (w *SnapshotWriter) Words(tag uint16, words []uint32) error {
	body := make([]byte, 0, len(words)*4)
	for _, v := range words {
		body = append(body, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	}
	return w.Record(tag, nil, body)
}
