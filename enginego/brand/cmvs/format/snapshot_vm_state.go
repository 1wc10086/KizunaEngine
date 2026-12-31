// 对应 Rust: crates/cmvs-core/src/format/snapshot/vm_state.rs
//
// 实现范围：只读的 VM 域检查 VmSnapshot：脚本名/大小、活动槽、PC、repeat、
// 栈指针/帧深度/帧表/64 KiB 栈、系统结果、局部变量，以及主脚本内存镜像
// （section 2）与记录 0x900 数据段覆盖。宿主记录保持显式未解释。
//
// 边界：记录流里未解释的记录原样返回（Uninterpreted）。字节码边界校验由
// vm 包负责，Go 侧通过 DecodeLayoutFunc 回调注入（format 不能导入 vm）。
package format

import "fmt"

// Csv2Save（快照记录流 + 已解码主脚本镜像）由 save.go 定义；本文件只使用
// 其中的 Snapshot / ScriptImage 字段。

// DecodeLayoutFunc 对应 Rust vm::bytecode::decode_layout 的返回值投影：
// 给定 code 段、入口 PC 与 label 表，返回全部指令的 PC。
type DecodeLayoutFunc func(code []byte, entryPC uint32, labels []uint32) ([]uint32, error)

// VmSnapshot 对应 Rust VmSnapshot。解码字段不是已恢复的 Machine 或引擎：
// 回调、计时器、对象、消息、相机与音频记录仍需各自的装载器。
type VmSnapshot struct {
	ScriptNames  [4][]byte
	ScriptSizes  [4]uint32
	ActiveSlot   uint8
	PC           uint32
	RepeatCount  uint32
	StackPointer int
	FrameDepth   int
	Frames       [64]uint32
	// Stack 是全部 64 KiB，包含 SP 之后字节；不声称它们是活动栈数据。
	Stack []byte
	// SystemResults 保留全部十一个字；当前执行器只暴露 0..6。
	SystemResults [11]uint32
	Variables     *LocalVariables
	// MainScript 是不二次应用 PS2A 解密的 section 2，并按原装载器把记录
	// 0x900 覆盖到可变数据段后的脚本。
	MainScript *Script
	// ActivePCVerified 仅当活动脚本是主镜像且已检查 PC 时为 true。
	ActivePCVerified bool
	Uninterpreted    []SnapshotRecord
}

// DecodeVmSnapshot 对应 Rust VmSnapshot::decode(save)。
// decodeLayout 由 vm 包提供（例如对 vm.DecodeLayout 的包装）。
func DecodeVmSnapshot(save *Csv2Save, decodeLayout DecodeLayoutFunc) (*VmSnapshot, error) {
	bytes := save.Snapshot
	records, err := ParseSnapshotRecords(bytes)
	if err != nil {
		return nil, err
	}
	field := func(tag uint16) ([]byte, error) { return uniqueBody(bytes, records, tag) }
	wordField := func(tag uint16) (uint32, error) {
		body, err := field(tag)
		if err != nil {
			return 0, err
		}
		words, err := snapshotWords(body, 1)
		if err != nil {
			return 0, err
		}
		return words[0], nil
	}
	names := [4][]byte{}
	sizes := [4]uint32{}
	for i := 0; i < 4; i++ {
		name, err := field(0x102 + uint16(i))
		if err != nil {
			return nil, err
		}
		if len(name) == 0 || len(name) > 32 || name[len(name)-1] != 0 || containsByte(name[:len(name)-1], 0) {
			return nil, fmt.Errorf("snapshot script name is not a bounded C string")
		}
		names[i] = name[:len(name)-1]
		if sizes[i], err = wordField(0x112 + uint16(i)); err != nil {
			return nil, err
		}
		if (len(names[i]) == 0) != (sizes[i] == 0) {
			return nil, fmt.Errorf("snapshot script name and image size disagree")
		}
	}
	slot, err := wordField(0x106)
	if err != nil {
		return nil, err
	}
	if slot > 3 || len(names[slot]) == 0 {
		return nil, fmt.Errorf("snapshot active script slot is absent or out of range")
	}
	pc, err := wordField(0x107)
	if err != nil {
		return nil, err
	}
	if pc >= sizes[slot] {
		return nil, fmt.Errorf("snapshot PC exceeds its script memory image")
	}
	repeatCount, err := wordField(0x108)
	if err != nil {
		return nil, err
	}
	sp, err := wordField(0x240)
	if err != nil {
		return nil, err
	}
	depth, err := wordField(0x241)
	if err != nil {
		return nil, err
	}
	frameBody, err := field(0x242)
	if err != nil {
		return nil, err
	}
	frameWords, err := snapshotWords(frameBody, 64)
	if err != nil {
		return nil, err
	}
	stack, err := field(0x243)
	if err != nil {
		return nil, err
	}
	stackPointer := int(sp)
	frameDepth := int(depth)
	if len(stack) != 65536 || stackPointer > len(stack) || frameDepth > 63 {
		return nil, fmt.Errorf("snapshot stack pointer or frame depth exceeds bounds")
	}
	badFrame := frameWords[0] != 0
	for i := 0; i <= frameDepth && i < len(frameWords); i++ {
		badFrame = badFrame || frameWords[i] > uint32(stackPointer)
	}
	if badFrame {
		return nil, fmt.Errorf("snapshot active call frame lies outside live stack")
	}
	resultBody, err := field(0x248)
	if err != nil {
		return nil, err
	}
	resultWords, err := snapshotWords(resultBody, 11)
	if err != nil {
		return nil, err
	}
	variables, err := localVariablesFromRecords(bytes, records)
	if err != nil {
		return nil, err
	}
	if uint64(len(save.ScriptImage)) != uint64(sizes[0]) {
		return nil, fmt.Errorf("snapshot main script size differs from CSV2 section 2")
	}
	mainScript, err := ScriptFromMemoryImage(save.ScriptImage)
	if err != nil {
		return nil, err
	}
	data, err := field(0x900)
	if err != nil {
		return nil, err
	}
	if err := mainScript.ApplySnapshotData(data); err != nil {
		return nil, err
	}
	activePCVerified := slot == 0
	if activePCVerified {
		if decodeLayout == nil {
			return nil, fmt.Errorf("snapshot main script bytecode layout is invalid")
		}
		instructions, err := decodeLayout(mainScript.Code, mainScript.Header.EntryPC, mainScript.Labels)
		if err != nil {
			return nil, fmt.Errorf("snapshot main script bytecode layout is invalid")
		}
		found := false
		for _, instructionPC := range instructions {
			if instructionPC == pc {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("snapshot PC is not a main script instruction boundary")
		}
	}
	var uninterpreted []SnapshotRecord
	for _, record := range records {
		interpreted := false
		switch {
		case record.Tag >= 0x102 && record.Tag <= 0x108,
			record.Tag >= 0x112 && record.Tag <= 0x115,
			record.Tag >= 0x240 && record.Tag <= 0x243,
			record.Tag == 0x248,
			record.Tag >= 0x280 && record.Tag <= 0x283,
			record.Tag == 0x900:
			interpreted = true
		}
		if !interpreted {
			uninterpreted = append(uninterpreted, record)
		}
	}
	var frames [64]uint32
	copy(frames[:], frameWords)
	var systemResults [11]uint32
	copy(systemResults[:], resultWords)
	return &VmSnapshot{
		ScriptNames:      names,
		ScriptSizes:      sizes,
		ActiveSlot:       uint8(slot),
		PC:               pc,
		RepeatCount:      repeatCount,
		StackPointer:     stackPointer,
		FrameDepth:       frameDepth,
		Frames:           frames,
		Stack:            stack,
		SystemResults:    systemResults,
		Variables:        variables,
		MainScript:       mainScript,
		ActivePCVerified: activePCVerified,
		Uninterpreted:    uninterpreted,
	}, nil
}

func containsByte(data []byte, b byte) bool {
	for _, v := range data {
		if v == b {
			return true
		}
	}
	return false
}
