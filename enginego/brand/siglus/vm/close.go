package vm

// 退出例程发现（Rust vm/close.rs 的自包含移植）。
//
// 只接受「有条件确认分支 + RETURN 路径 + 直调 SYSCOM.END_GAME」的无参有界
// 例程：混有存档/回标题等系统分派、跳出例程边界、或触碰 EXCALL 私有舞台
// 的候选一律拒绝，留给宿主回退 UI。会话层随后按返回项进入（Command 走
// RunUserCommandByName、Scene 走 FARCALL、Local 走当前场景偏移入栈）；
// Gameexe 配置的 CLOSE_SCENE 不在此处理，由会话优先调用。

import "sort"

// ExitRoutineKind 是 FindExitRoutine 命中入口的种类。
type ExitRoutineKind int

const (
	ExitRoutineNone ExitRoutineKind = iota
	ExitRoutineCommand
	ExitRoutineScene
	ExitRoutineLocal
)

// ExitRoutine 是唯一命中的退出入口（未命中时 Kind==ExitRoutineNone）。
type ExitRoutine struct {
	Kind      ExitRoutineKind
	SceneNo   int
	SceneName string
	ZNo       int32 // Kind==Scene 时有效
	Offset    int   // Kind==Local 时有效（当前场景字节偏移）
	Command   ResolvedUserCommand // Kind==Command 时有效
}

func closeWordAt(b []byte, off int) (int32, bool) {
	if off < 0 || off+4 > len(b) {
		return 0, false
	}
	return int32(uint32(b[off]) | uint32(b[off+1])<<8 | uint32(b[off+2])<<16 | uint32(b[off+3])<<24), true
}

func pushedIntAt(stream *SceneStream, pc int) (int32, bool) {
	if pc < 0 || pc >= len(stream.Scn) || stream.Scn[pc] != CDPush {
		return 0, false
	}
	if form, ok := closeWordAt(stream.Scn, pc+1); !ok || form != FM_INT {
		return 0, false
	}
	return closeWordAt(stream.Scn, pc+5)
}

func isCloseRoutine(stream *SceneStream, start, end int, command bool) bool {
	result, valid := inspectCloseRoutine(stream, start, end, command)
	return valid && result
}

// inspectCloseRoutine 返回 (是否退出例程, 是否可判定)；不可判定按拒绝处理。
func inspectCloseRoutine(stream *SceneStream, start, end int, command bool) (bool, bool) {
	if command {
		pc := start
		for pc < len(stream.Scn) && stream.Scn[pc] == CDNL {
			next, ok := stream.InstructionEnd(pc)
			if !ok {
				return false, false
			}
			pc = next
		}
		// 带参命令入口以 DEC_PROP 声明在前、ARG 在后；无 ARG 即非命令例程。
		if pc >= len(stream.Scn) || stream.Scn[pc] != CDArg {
			return false, true
		}
	}
	pending := []int{start}
	visited := make(map[int]bool, 64)
	exitSeen, returns, conditional := false, false, false
	for len(pending) > 0 {
		pc := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if pc < start || pc >= end {
			return false, true
		}
		if visited[pc] {
			continue
		}
		visited[pc] = true
		if pc < 0 || pc >= len(stream.Scn) {
			return false, false
		}
		opcode := stream.Scn[pc]
		next, ok := stream.InstructionEnd(pc)
		if !ok {
			return false, false
		}
		if next > end {
			return false, true
		}
		if opcode == CDElmPoint {
			if root, has := pushedIntAt(stream, next); has {
				if root == ELM_GLOBAL_SYSCOM {
					op, ok := pushedIntAt(stream, next+9)
					if !ok {
						return false, false
					}
					if op != SyscomopEndGame {
						return false, true
					}
					// 必须是调用（其后跟 CD_COMMAND），仅引用成员不算。
					callPC := next + 18
					for callPC < len(stream.Scn) && stream.Scn[callPC] == CDPush {
						n2, ok2 := stream.InstructionEnd(callPC)
						if !ok2 {
							return false, false
						}
						callPC = n2
					}
					if callPC >= len(stream.Scn) || stream.Scn[callPC] != CDCommand {
						return false, true
					}
					callEnd, ok := stream.InstructionEnd(callPC)
					if !ok {
						return false, false
					}
					if callEnd > end {
						return false, true
					}
					exitSeen = true
					continue
				} else if root == ELM_GLOBAL_RETURNMENU || root == ELM_GLOBAL_JUMP {
					return false, true
				} else if root == ELM_GLOBAL_EXCALL {
					// 无 EXCALL 菜单的发现阶段里只有状态查询可证明独立。
					op, ok := pushedIntAt(stream, next+9)
					if !ok {
						return false, false
					}
					if op != ExcallopCheckAlloc && op != ExcallopIsExcall {
						return false, true
					}
				}
			}
		}
		switch opcode {
		case CDReturn:
			returns = true
		case CDEOF, CDText:
			return false, true
		case CDGoto, CDGotoTrue, CDGotoFalse, CDGosub, CDGosubStr:
			label, ok := closeWordAt(stream.Scn, pc+1)
			if !ok || label < 0 {
				return false, false
			}
			target, ok := closeWordAt(stream.LabelList, int(label)*4)
			if !ok || target < 0 {
				return false, false
			}
			pending = append(pending, int(target))
			if opcode != CDGoto {
				pending = append(pending, next)
			}
			if opcode == CDGotoTrue || opcode == CDGotoFalse {
				conditional = true
			}
		default:
			pending = append(pending, next)
		}
	}
	return exitSeen && returns && conditional, true
}

// localSubroutines 收集本场景全部 GOSUB 目标及「所有调用点均无参」标记。
func localSubroutines(stream *SceneStream) (map[int]bool, bool) {
	entries := make(map[int]bool, 16)
	pc := 0
	for pc < len(stream.Scn) {
		if stream.Scn[pc] == CDGosub || stream.Scn[pc] == CDGosubStr {
			label, ok := closeWordAt(stream.Scn, pc+1)
			if !ok || label < 0 {
				return nil, false
			}
			off, ok := closeWordAt(stream.LabelList, int(label)*4)
			if !ok || off < 0 {
				return nil, false
			}
			cnt, ok := closeWordAt(stream.Scn, pc+5)
			if !ok {
				return nil, false
			}
			parameterless := cnt == 0
			if cur, exists := entries[int(off)]; exists {
				entries[int(off)] = cur && parameterless
			} else {
				entries[int(off)] = parameterless
			}
		}
		next, ok := stream.InstructionEnd(pc)
		if !ok {
			return nil, false
		}
		pc = next
	}
	return entries, true
}

type zLabelEntry struct {
	z      int32
	offset int32
}

func zLabelEntries(stream *SceneStream) []zLabelEntry {
	var out []zLabelEntry
	for i := 0; i+4 <= len(stream.ZLabelList); i += 4 {
		off, _ := closeWordAt(stream.ZLabelList, i)
		out = append(out, zLabelEntry{z: int32(i / 4), offset: off})
	}
	return out
}

// FindExitRoutine 在共享用户命令、取消场景 z 标签与（allowLocal 时）当前场景
// 本地子程中发现唯一退出例程；多命中返回未命中（宁缺毋滥）。
// current/currentSceneNo 标识活动场景：allowLocal 只对它有意义，
// 且会话应只在标题菜单按钮就绪期置真（Rust active_title 守卫）。
func FindExitRoutine(scenes SceneSource, cancelSceneName string, current *SceneStream, currentSceneNo int, allowLocal bool) (ExitRoutine, bool) {
	streamFor := func(no int) *SceneStream {
		if no == currentSceneNo && current != nil {
			return current
		}
		if scenes == nil {
			return nil
		}
		data := scenes.SceneData(no)
		if len(data) == 0 {
			return nil
		}
		s, err := NewSceneStream(data, scenes.StringCodec())
		if err != nil {
			return nil
		}
		return s
	}
	sceneNameOf := func(no int) string {
		if scenes != nil {
			if n := scenes.SceneNameByNo(no); n != "" {
				return n
			}
		}
		return ""
	}

	// candidates[sceneNo][offset] = 入口（先到先得，与 Rust or_insert 一致）。
	candidates := make(map[int]map[int]ExitRoutine, 4)
	insert := func(sceneNo int, e ExitRoutine) {
		m := candidates[sceneNo]
		if m == nil {
			m = make(map[int]ExitRoutine, 4)
			candidates[sceneNo] = m
		}
		off := e.Offset
		if e.Kind == ExitRoutineCommand {
			off = e.Command.TargetOffset
		}
		if _, exists := m[off]; !exists {
			e.SceneNo = sceneNo
			if e.SceneName == "" {
				e.SceneName = sceneNameOf(sceneNo)
			}
			m[off] = e
		}
	}
	if scenes != nil {
		for i := 0; i < scenes.IncCmdCount(); i++ {
			scnNo, off, ok := scenes.IncCmd(uint32(i))
			if !ok || scnNo < 0 || off < 0 {
				continue
			}
			insert(int(scnNo), ExitRoutine{
				Kind: ExitRoutineCommand,
				Command: ResolvedUserCommand{
					EncodedNo: i, Name: scenes.IncCmdName(uint32(i)),
					TargetSceneNo: int(scnNo), TargetOffset: int(off), IncludeCommand: true,
				},
			})
		}
		if cancelSceneName != "" {
			if no := scenes.FindSceneNo(cancelSceneName); no >= 0 {
				if stream := streamFor(no); stream != nil {
					for _, ze := range zLabelEntries(stream) {
						if ze.offset < 0 {
							continue
						}
						insert(no, ExitRoutine{
							Kind: ExitRoutineScene, SceneName: cancelSceneName,
							ZNo: ze.z, Offset: int(ze.offset),
						})
					}
				}
			}
		}
	}
	var locals map[int]bool
	if allowLocal && current != nil {
		if subs, ok := localSubroutines(current); ok {
			locals = subs
			for off, parameterless := range subs {
				if parameterless {
					insert(currentSceneNo, ExitRoutine{Kind: ExitRoutineLocal, Offset: off})
				}
			}
		}
	}

	var found *ExitRoutine
	for sceneNo, cands := range candidates {
		stream := streamFor(sceneNo)
		if stream == nil {
			continue
		}
		boundaries := []int{len(stream.Scn)}
		for _, ze := range zLabelEntries(stream) {
			if ze.offset >= 0 {
				boundaries = append(boundaries, int(ze.offset))
			}
		}
		for c := 0; c < int(max32(stream.Header.ScnCmdCnt, 0)); c++ {
			if off, err := stream.ScnCmdOffset(int32(c)); err == nil {
				boundaries = append(boundaries, off)
			}
		}
		if sceneNo == currentSceneNo && locals != nil {
			for off := range locals {
				boundaries = append(boundaries, off)
			}
		}
		sort.Ints(boundaries)
		for start, entry := range cands {
			end := -1
			for _, b := range boundaries {
				if b > start {
					end = b
					break
				}
			}
			if end < 0 {
				continue
			}
			if isCloseRoutine(stream, start, end, entry.Kind == ExitRoutineCommand) {
				if found != nil {
					return ExitRoutine{}, false
				}
				e := entry
				found = &e
			}
		}
	}
	if found == nil {
		return ExitRoutine{}, false
	}
	return *found, true
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
