// saveload.rs 五件套：SaveCreate/SaveData/SaveThumbSize/SaveWrite/Load。
// 落盘一律只记请求（SaveRequest/LoadRequest/PendingDelete/PendingCopy），由 session
// 在帧边界执行——理由：syscall 在 VM 指令中间被调用，此刻写文件会与快照采集时序冲突
// （Rust 同样是 request + 主循环消费两段式，见 save_manager 的 request_load/prepare 旗）。
// 槽头信息经 World.SlotMeta 镜像（session 从 KZFV 文件头刷新至此）。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// SaveCreate(fnid, value)：
//
//	fnid 0/1/2 → 设当前存档标题/场景标题/脚本内容（字符串才收）
//	fnid 3     → 准备本地快照（SavePrepared=true）；value 为 Int 槽(0..999) 时同时锁定槽位并置 SaveRequest 待提交；break 本帧
func SaveCreate(w *World, args []script.Value) script.Value {
	fnid, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	switch fnid {
	case 0:
		if s, ok := argAt(args, 1).AsString(); ok {
			w.SaveTitle = s
			w.SaveData[0] = argAt(args, 1)
		}
	case 1:
		if s, ok := argAt(args, 1).AsString(); ok {
			w.SaveSceneTitle = s
			w.SaveData[1] = argAt(args, 1)
		}
	case 2:
		if s, ok := argAt(args, 1).AsString(); ok {
			w.SaveContent = s
			w.SaveData[2] = argAt(args, 1)
		}
	case 3:
		w.SavePrepared = true
		if slot, ok := argInt(args, 1); ok && slot >= 0 && slot < 1000 {
			w.SaveSlotPending = uint32(slot)
			w.SavePendingSet = true
		}
		w.breakAll()
	}
	return script.NilValue()
}

// SaveWrite(slot∈[0,999])：未准备先备（置 SavePrepared 并 break 一帧），登记 SaveRequest 待 session 落盘。
func SaveWrite(w *World, args []script.Value) script.Value {
	slot, ok := argInt(args, 0)
	if !ok || slot < 0 || slot > 999 {
		return script.NilValue()
	}
	if !w.SavePrepared {
		w.SavePrepared = true
		w.breakAll()
	}
	w.SaveRequest = &saveRequest{
		Slot:       uint32(slot),
		Title:      w.SaveTitle,
		SceneTitle: w.SaveSceneTitle,
		Content:    w.SaveContent,
	}
	return script.NilValue()
}

// SaveThumbSize(width∈[20,200], height∈[15,150])：记缩略图尺寸（默认值 96x72 照 SaveManager::new）。
func SaveThumbSize(w *World, args []script.Value) script.Value {
	wd, okW := argInt(args, 0)
	ht, okH := argInt(args, 1)
	if okW && okH && wd >= 20 && wd <= 200 && ht >= 15 && ht <= 150 {
		w.ThumbW, w.ThumbH = wd, ht
	}
	return script.NilValue()
}

// slotMetaOf 取槽头镜像（未加载槽返回零值，Exists=false）。
func (w *World) slotMetaOf(slot int32) SlotMeta {
	if w.SlotMeta != nil {
		if m, ok := w.SlotMeta[uint32(slot)]; ok {
			return m
		}
	}
	return SlotMeta{}
}

// SaveData(fnid, value, value2)：fnid 映射照 Rust SaveDataFunction 枚举（0..13）：
//
//	0 RefreshAll        → 置 SlotsDirty（session 刷新 SlotMeta）
//	1 TestSaveData      → 槽存在 True 否则 Nil
//	2 DeleteSaveData    → 排队 PendingDelete（session 删文件）
//	3 CopySaveData      → 排队 PendingCopy（session 拷文件）
//	4/5/6 GetTitle/Scene/Content → String（槽无效返回 Nil）
//	7..12 GetYear/Month/Day/Weekday/Hour/Minute → Int
//	13 LoadSaveThumbToTexture → 从存档读取缩略图并上传到指定图槽
//
// fnid 非 Int 或 Nil → Nil。
func SaveData(w *World, args []script.Value) script.Value {
	if argIsNil(args, 0) {
		return script.NilValue()
	}
	fnid, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	slotOK := func() (int32, bool) {
		s, ok := argInt(args, 1)
		return s, ok && s >= 0 && s <= 999
	}
	switch fnid {
	case 0:
		w.SlotsDirty = true
	case 1:
		if s, ok := slotOK(); ok {
			return trueOrNil(w.slotMetaOf(s).Exists)
		}
	case 2:
		if s, ok := slotOK(); ok {
			w.PendingDelete = append(w.PendingDelete, uint32(s))
			// 入队后槽头元数据必然变化：置脏让 session 在帧边界刷新 SlotMeta，
			// 否则 TestSaveData/QuickState 在删除生效前仍读到旧的存在位。
			w.SlotsDirty = true
		}
	case 3:
		dst, ok2 := argInt(args, 2)
		if s, ok := slotOK(); ok && ok2 && dst >= 0 && dst <= 999 {
			w.PendingCopy = append(w.PendingCopy, [2]uint32{uint32(s), uint32(dst)})
			w.SlotsDirty = true
		}
	case 4:
		if s, ok := slotOK(); ok {
			return script.StringValue(w.slotMetaOf(s).Title)
		}
	case 5:
		if s, ok := slotOK(); ok {
			return script.StringValue(w.slotMetaOf(s).SceneTitle)
		}
	case 6:
		if s, ok := slotOK(); ok {
			return script.StringValue(w.slotMetaOf(s).Content)
		}
	case 7, 8, 9, 10, 11, 12:
		if s, ok := slotOK(); ok {
			m := w.slotMetaOf(s)
			fields := []int32{m.Year, m.Month, m.Day, m.Weekday, m.Hour, m.Minute}
			return script.IntValue(fields[fnid-7])
		}
	case 13:
		slot, ok := slotOK()
		graph, valid := argInt(args, 2)
		if ok && valid && graph >= 0 && graph < 4096 && w.LoadSlotThumb != nil {
			if thumb := w.LoadSlotThumb(uint32(slot)); thumb != nil {
				w.Graphs.Get(int(graph)).LoadFromImage(thumb)
			}
		}
	}
	return script.NilValue()
}

// Load(slot∈[0,999]) → True：登记 LoadRequest、起 600ms 黑场溶解2（色号 1，照 saveload.rs 常量）、
// 真实读档由 session 在后续帧边界执行。
func Load(w *World, args []script.Value) script.Value {
	slot, ok := argInt(args, 0)
	if !ok || slot < 0 || slot > 999 {
		return script.NilValue()
	}
	s := uint32(slot)
	w.LoadRequest = &s
	if w.Motion != nil {
		w.Motion.StartDissolve2InOut(1, 600)
	}
	w.enqueue(script.ThreadRequest{Kind: script.RequestDissolveWait})
	w.breakAll()
	return script.TrueValue()
}
