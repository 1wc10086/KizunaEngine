package vm

import "fmt"

// Snapshot 是 VM 的可存档状态。
//
// 为什么不用 core.Slot 的通用字段：原版存档要能在任意对白/选项处恢复，
// 必须保存 PC、跨文件调用栈、本文件返回栈、512 个变量和菜单挂起状态。
// 这个结构只做数据搬运，序列化由 session 层决定（JSON，便于跨版本兼容）。
type Snapshot struct {
	FileID int32
	PC     int
	// Vars 是 512 个 i32 的整块拷贝。
	Vars []int32
	// Strings 是字符串变量（message 的人名/选项 id → 文本）。
	Strings []StringVar
	CStack  []CStackFrame
	RetVec  []int

	ProgResult   int32
	FollowTarget uint32

	MenuPending bool
	PendingMenu MenuCmd
	ChoiceValue int32
}

// StringVar 是字符串变量的一条记录（map 不能直接 JSON 序列化）。
type StringVar struct {
	ID    int32
	Value string
}

// Snapshot 导出当前状态（深拷贝切片，之后 VM 继续跑也不会改到快照）。
func (m *VM) Snapshot() Snapshot {
	s := Snapshot{
		FileID:       m.fileID,
		PC:           m.pc,
		Vars:         append([]int32(nil), m.vars.ints[:]...),
		CStack:       append([]CStackFrame(nil), m.cstack...),
		RetVec:       append([]int(nil), m.retvec...),
		ProgResult:   m.progResult,
		FollowTarget: m.followTarget,
		MenuPending:  m.menuPending,
		PendingMenu:  m.pendingMenu,
		ChoiceValue:  m.choiceValue,
	}
	for id, value := range m.vars.strings {
		s.Strings = append(s.Strings, StringVar{ID: id, Value: value})
	}
	return s
}

// Restore 把 VM 恢复到快照状态。
//
// 快照里的 FileID 可能不是当前脚本：必须经 Loader 重新取脚本，否则 PC 会
// 落到另一个文件的字节码里。Loader 为 nil 时只允许同文件恢复。
func (m *VM) Restore(s Snapshot) error {
	if s.FileID != m.fileID {
		if m.Loader == nil {
			return fmt.Errorf("vm: 恢复文件 %d 需要 Loader（当前 %d）", s.FileID, m.fileID)
		}
		script, err := m.Loader(s.FileID)
		if err != nil {
			return err
		}
		if script == nil {
			return fmt.Errorf("vm: 恢复文件 %d 返回空脚本", s.FileID)
		}
		m.script = script
		m.code = script.Code
		m.base = script.CodeBase()
		m.fileID = s.FileID
	}
	if s.PC < 0 || s.PC > len(m.code) {
		return fmt.Errorf("vm: 快照 PC %d 超出 code %d", s.PC, len(m.code))
	}
	m.pc = s.PC
	if len(s.Vars) == VariableCount {
		copy(m.vars.ints[:], s.Vars)
	} else {
		m.vars.ints = [VariableCount]int32{}
	}
	m.vars.strings = nil
	for _, sv := range s.Strings {
		m.vars.SetString(sv.ID, sv.Value)
	}
	m.cstack = append([]CStackFrame(nil), s.CStack...)
	m.retvec = append([]int(nil), s.RetVec...)
	m.progResult = s.ProgResult
	m.followTarget = s.FollowTarget
	m.menuPending = s.MenuPending
	m.pendingMenu = s.PendingMenu
	m.choiceValue = s.ChoiceValue
	m.suspend = Continue
	m.fault = ""
	return nil
}

// EnterFile 是给 session 用的外部入口：加载 fileID 并从 entry 开始执行。
// entry 是 Code 内偏移，负值表示从 0 开始。
func (m *VM) EnterFile(fileID int32, entry int) Suspend {
	return m.enterFile(fileID, entry, false)
}
