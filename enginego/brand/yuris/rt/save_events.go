package rt

import "kizuna/enginego/brand/yuris/diag"

// 存档域事件接线（对应参考 yu-engine 把 SaveHost::apply_event 挂在 Vm::emit
// 的命令时刻调用）。
//
// 为什么单独成文件：vm.go 的 emit 不在本次改动范围（内核热路径文件），而
// 存档域只需要**一条**转发调用。这里给出两种等价接线，宿主任选其一：
//
//	① 命令时刻（推荐，与参考一致）：Vm.emit 里调 v.FeedSaveHost(ev)；
//	② 帧末：session 的 pump 拿 TakeEvents() 后调 host.ApplyEvents(events, yscm)。
//
// ②的时序缺陷是真实的：存档脚本「FILEACT[DELETE] 旧槽 → SAVE[FILE] 新槽」
// 在帧末处理时会把刚写出的新档删掉（参考实现专门注明必须在命令时刻）。
// 因此本文件把 ② 也做成"只转存档/文件域"，让漏接的代价仅限于时序而非重复。

// FeedSaveHost 把一条事件转给存档宿主（只转 DomainSave / DomainFile 的
// DomainCall；其余事件与宿主无关，直接返回）。
//
// 幂等性：ApplyEvent 内部对 SAVE/LOAD 不做任何事（它们的语义已走
// Reserve/Flush/LoadBlock 同步契约），所以同一事件被喂两次也不会重复预约。
func (v *Vm) FeedSaveHost(ev *VmEvent) {
	if v == nil || v.saveHost == nil || ev == nil {
		return
	}
	if ev.Kind != EventDomainCall {
		return
	}
	if ev.Domain != DomainSave && ev.Domain != DomainFile {
		return
	}
	v.saveHost.ApplyEvent(ev, &v.tables.Boot.Yscm)
}

// FeedSaveHostEvents 是批量形态（宿主在帧末 drain 时用；见文件头时序注记）。
func (v *Vm) FeedSaveHostEvents(events []VmEvent) {
	for i := range events {
		v.FeedSaveHost(&events[i])
	}
}

// ApplyLoadedBlock 把 LOAD[FILE DNO=n] 读回的一块写回运行核。
//
// 语义与参考 op_load 一致：
//   - 块内 Var 非 nil（组块子记录 / 任务块之外）→ 按**块内 var_id** 恢复整组；
//   - 块内 Var 为 nil（btype 0 单项）→ 写调用方 LET 目标（target 为 nil 时
//     按官方"无处可写即读后丢弃"处理）。
//
// 为什么放在这里而不是 handlers：LoadBlock 是宿主能力，写回却要变量域，
// 只有内核两者都有 —— 把这段"读回 → 恢复"的装配放在内核侧，handler 只需
// 调一次，不必自己拼两块逻辑。
func (v *Vm) ApplyLoadedBlock(block LoadedBlock, target *VarRef) diag.Diag {
	if v == nil {
		return diag.Diag{}
	}
	if block.ScriptPos != nil {
		// 任务块：由 TASKINFO/任务恢复路径显式消费，这里不猜执行位归属。
		return diag.Diag{}
	}
	for _, item := range block.Vars {
		if !item.Found {
			continue
		}
		varr := VarRef{}
		switch {
		case item.Var != nil:
			varr = v.canonicalVar(*item.Var)
		case target != nil:
			varr = v.canonicalVar(*target)
		default:
			// 官方：无 LET 目标即读后丢弃，不报错（0x44760c 路径）。
			continue
		}
		// 脚本 LOAD 路径用严格变体：未声明目标必须报错，不能按块形状凭空建组。
		if d := v.RestoreSnapshotStrict(varr, item.Snapshot); d.Code != "" {
			return d
		}
	}
	return diag.Diag{}
}

// SaveHostImageShape 报告宿主是否支持带尺寸的图像块（会话实现了
// ReserveImageBlock 时为 true）。
//
// SAVE[ID] 的处理器只有像素字节，尺寸得由宿主注入（SetImageShape）。这里
// 提供探测，便于宿主/诊断确认"缩略图能不能写"。
func SaveHostImageShape(host SaveHost) bool {
	if host == nil {
		return false
	}
	_, ok := host.(interface {
		SetImageShape(width, height uint32)
	})
	return ok
}
