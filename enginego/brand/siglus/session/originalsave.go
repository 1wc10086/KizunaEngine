// SPDX-License-Identifier: MPL-2.0

package session

// 原版 Siglus 槽位（savedata/%04d.sav）的会话层映射。
//
// 与 Rust/C++ 的映射取舍（代码内各处有注释，此处汇总）：
//   - 对象级 FRAME_ACTION 在 Rust 写在每个对象记录里，但 Go 的
//     stage.Snapshot 没有完整字段（只有按钮的 FrameActScn/Cmd 名）：
//     写入侧只填场景/命令名、参数与计数器留空，读回侧也只还原到按钮
//     的这两个名字，全局与通道列表帧动作照常经 forms.frameActions/
//     Lists 保存（与 Rust "只写第一个表单的值" 的 values().next()
//     行为一致，Go 侧取最小键以求确定性）；
//   - 原版槽位不单独保存 MWND 模板按钮；加载时用 WAKU 模板重建。
//     目前写入的消息记录只含活动页。
//   - SELBTN 与舞台 BTNSELITEM 在 Rust 是同一个 btn_select，Go 是
//     selbtnState + stage btnsels 两套：双向都做尽力合并（见映射注释）；
//   - OBJECT 的 X_REP/Y_REP/Z_REP/TR_REP 标量在 Rust 是 rep 事件列表，
//     Go 是标量属性：双向各取/写单个列表元素近似；
//   - H/I/J 标志表与本地时钟、MsgBackSaveCntr、MultiMsgMode、
//     CurReadFlag* 在 Go 无对应状态字段：读入时保存在 forms.extra 的
//     origPODPreserve 里，写回时原样带出（往返不丢），Go 侧有近似来源
//     时才覆盖（MsgBackSaveCntr 无保值时取 backlog 条目数）；
//   - INNER_SAVE 快照走 s.innerSaves：写孪生时 gob 快照导出为写入时刻
//     的原版 local 流（见 innersave.go），读回时原版 InnerStreams 原样
//     装回 s.innerSaves；SelSaveStock/SelSaveIDs 无 Go 状态，同样经
//     forms.extra 保值往返；
//   - 头部 Flags[256] 写本地 F 表前 256 项（Rust 路径实际留零，按 C++
//     头语义填充），读回时灌入 syscom 的 saveFlagStore。

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// --- 小工具 ------------------------------------------------------------------

func origClampI32(v int64) int32 {
	if v > 2147483647 {
		return 2147483647
	}
	if v < -2147483648 {
		return -2147483648
	}
	return int32(v)
}

func origPadInts(in []int32, n int) []int32 {
	out := make([]int32, n)
	copy(out, in)
	return out
}

func origPadStrs(in []string, n int) []string {
	out := make([]string, n)
	copy(out, in)
	return out
}

func origRawFromState(ev *intEventState) format.RawIntEvent {
	if ev == nil {
		return format.DefaultRawEvent(0)
	}
	return format.RawIntEvent{
		DefValue: ev.defValue, Value: ev.value, CurTime: ev.curTime, EndTime: ev.endTime,
		DelayTime: ev.delayTime, StartValue: ev.startValue, CurValue: ev.curValue,
		EndValue: ev.endValue, LoopType: ev.loopType, SpeedType: ev.speedType, RealFlag: ev.realFlag,
	}
}

func origStateFromRaw(raw format.RawIntEvent) *intEventState {
	return &intEventState{
		defValue: raw.DefValue, value: raw.Value, curTime: raw.CurTime, endTime: raw.EndTime,
		delayTime: raw.DelayTime, startValue: raw.StartValue, curValue: raw.CurValue,
		endValue: raw.EndValue, loopType: raw.LoopType, speedType: raw.SpeedType, realFlag: raw.RealFlag,
	}
}

func origRawFromStage(s stage.IntEventSnapshot) format.RawIntEvent {
	return format.RawIntEvent{
		DefValue: s.DefValue, Value: s.Value, CurTime: s.CurTime, EndTime: s.EndTime,
		DelayTime: s.DelayTime, StartValue: s.StartValue, CurValue: s.CurValue,
		EndValue: s.EndValue, LoopType: s.LoopType, SpeedType: s.SpeedType, RealFlag: s.RealFlag,
	}
}

func origStageFromRaw(raw format.RawIntEvent) stage.IntEventSnapshot {
	return stage.IntEventSnapshot{
		DefValue: raw.DefValue, Value: raw.Value, CurTime: raw.CurTime, EndTime: raw.EndTime,
		DelayTime: raw.DelayTime, StartValue: raw.StartValue, CurValue: raw.CurValue,
		EndValue: raw.EndValue, LoopType: raw.LoopType, SpeedType: raw.SpeedType, RealFlag: raw.RealFlag,
	}
}

// origSaveEventFromState 把会话事件注册表中的事件转成保存事件。loop=-1 时
// Rust 只存值本身；Go 侧标量与事件值双源，此时以舞台标量为准（脚本直写
// 标量属性的可见值），动画中（loop!=-1）则原样保留事件状态。
func origSaveEventFromState(ev *intEventState, scalar int32) format.OriginalSaveEvent {
	if ev == nil || ev.loopType == -1 {
		return format.ZeroSaveEvent(scalar)
	}
	return format.OriginalSaveEvent{LoopType: ev.loopType, Raw: origRawFromState(ev), HasRaw: true}
}

func origEventScalar(se format.OriginalSaveEvent) int32 {
	if se.HasRaw {
		return se.Raw.CurValue
	}
	return se.Value
}

func origCounterFromSession(c counter) format.OriginalCounter {
	return format.OriginalCounter{
		Running: c.running, Real: c.real, Frame: c.frame, Loop: c.loop,
		Start: origClampI32(c.start), End: origClampI32(c.end),
		FrameTime: origClampI32(c.duration), CurTime: origClampI32(c.elapsed),
	}
}

func origSessionCounter(c format.OriginalCounter) counter {
	return counter{
		elapsed: int64(c.CurTime), start: int64(c.Start), end: int64(c.End), duration: int64(c.FrameTime),
		running: c.Running, real: c.Real, frame: c.Frame, loop: c.Loop,
	}
}

func origValuePropFromValue(v vm.Value) format.OriginalValueProp {
	u := v.Unwrap()
	if s, ok := u.AsStr(); ok {
		return format.OriginalValueProp{Form: vm.FM_STR, StrValue: s}
	}
	var n int64
	if u.Kind == vm.VInt {
		n = u.N
	} else {
		n, _ = u.AsI64()
	}
	return format.OriginalValueProp{Form: vm.FM_INT, IntValue: origClampI32(n)}
}

func origValueFromValueProp(p format.OriginalValueProp) vm.Value {
	if p.Form == vm.FM_STR {
		return vm.StrValue(p.StrValue)
	}
	return vm.IntValue(int64(p.IntValue))
}

func origFrameActionToFormat(reg *frameActionReg) format.OriginalFrameAction {
	if reg == nil {
		return format.OriginalFrameAction{}
	}
	out := format.OriginalFrameAction{
		EndTime: origClampI32(reg.endTime), ScnName: reg.scnName, CmdName: reg.cmdName,
		Counter: origCounterFromSession(reg.counter),
	}
	for _, a := range reg.args {
		out.Args = append(out.Args, origValuePropFromValue(a))
	}
	return out
}

func origFrameActionFromFormat(fa format.OriginalFrameAction, formChain []int32) *frameActionReg {
	reg := &frameActionReg{
		scnName: fa.ScnName, cmdName: fa.CmdName,
		counter: origSessionCounter(fa.Counter), endTime: int64(fa.EndTime),
		formChain: append([]int32(nil), formChain...),
	}
	for _, a := range fa.Args {
		reg.args = append(reg.args, origValueFromValueProp(a))
	}
	return reg
}

func origPropCellToFormat(c vm.UserPropCell) format.OriginalProp {
	out := format.OriginalProp{
		Form: c.Form, IntValue: c.IntValue, StrValue: c.StrValue,
		Element: append([]int32(nil), c.Element...),
		IntList: append([]int32(nil), c.IntList...),
		StrList: append([]string(nil), c.StrList...),
	}
	for _, it := range c.ListItems {
		out.ListItems = append(out.ListItems, origPropCellToFormat(it))
	}
	out.ExpCnt = int32(len(out.ListItems))
	return out
}

func origPropCellFromFormat(p format.OriginalProp) vm.UserPropCell {
	out := vm.UserPropCell{
		Form: p.Form, IntValue: p.IntValue, StrValue: p.StrValue,
		Element: append([]int32(nil), p.Element...),
		IntList: append([]int32(nil), p.IntList...),
		StrList: append([]string(nil), p.StrList...),
	}
	for _, it := range p.ListItems {
		out.ListItems = append(out.ListItems, origPropCellFromFormat(it))
	}
	return out
}

// origDefaultUserPropCell 按声明 (form,size) 造默认格（镜像 vm.newUserPropCell）。
func origDefaultUserPropCell(propID int, form int32, size int) vm.UserPropCell {
	if size < 0 {
		size = 0
	}
	elm := []int32{vm.ElementCreate(vm.OwnerUserProp, 0, int32(propID))}
	switch form {
	case vm.FM_INT:
		return vm.UserPropCell{Form: vm.FM_INT, Element: elm}
	case vm.FM_STR:
		return vm.UserPropCell{Form: vm.FM_STR, Element: elm}
	case vm.FM_INTLIST:
		return vm.UserPropCell{Form: vm.FM_INTLIST, Element: elm, IntList: make([]int32, size)}
	case vm.FM_STRLIST:
		return vm.UserPropCell{Form: vm.FM_STRLIST, Element: elm, StrList: make([]string, size)}
	case vm.FM_LIST:
		items := make([]vm.UserPropCell, size)
		for i := range items {
			items[i] = vm.UserPropCell{
				Form:    vm.FM_LIST,
				Element: []int32{vm.ElementCreate(vm.OwnerUserProp, 0, int32(propID)), vm.ElmArray, int32(i)},
			}
		}
		return vm.UserPropCell{Form: vm.FM_LIST, Element: elm, ListItems: items}
	}
	return vm.UserPropCell{Form: form, Element: elm}
}

func origCallFrameToFormat(f vm.CallFrame) format.OriginalCallFrame {
	out := format.OriginalCallFrame{
		IntArgs: append([]int32(nil), f.IntArgs...), StrArgs: append([]string(nil), f.StrArgs...),
		CallType: f.CallType, RetForm: f.RetForm,
		ReturnSceneName: f.ReturnSceneName, ReturnLineNo: f.ReturnLineNo, ReturnPC: origClampI32(int64(f.ReturnPC)),
	}
	for _, p := range f.UserProps {
		cell := vm.UserPropCell{Form: p.Form, Element: p.Element, IntValue: p.VInt, StrValue: p.VStr, IntList: p.VInts, StrList: p.VStrs}
		if p.Kind == vm.CPVElement && len(p.VElm) > 0 {
			cell.Element = p.VElm
		}
		prop := origPropCellToFormat(cell)
		prop.PropID = p.PropID
		out.UserProps = append(out.UserProps, format.OriginalCallProp{ScnNo: p.ScnNo, PropID: p.PropID, Prop: prop})
	}
	return out
}

func origCallFrameFromFormat(f format.OriginalCallFrame) vm.CallFrame {
	out := vm.CallFrame{
		CallType: f.CallType, ReturnPC: int(f.ReturnPC), ReturnSceneNo: -1,
		ReturnSceneName: f.ReturnSceneName, ReturnLineNo: f.ReturnLineNo,
		RetForm: f.RetForm, ReturnOverridePC: -1, DelayedRetForm: -1,
		IntArgs: append([]int32(nil), f.IntArgs...), StrArgs: append([]string(nil), f.StrArgs...),
	}
	for _, p := range f.UserProps {
		cell := origPropCellFromFormat(p.Prop)
		cp := vm.CallProp{
			ScnNo: p.ScnNo, PropID: p.PropID, Form: cell.Form,
			Element:  cell.Element,
			DeclSize: max(len(cell.IntList), max(len(cell.StrList), len(cell.ListItems))),
		}
		switch cell.Form {
		case vm.FM_INT:
			cp.Kind = vm.CPVInt
			cp.VInt = cell.IntValue
		case vm.FM_STR:
			cp.Kind = vm.CPVStr
			cp.VStr = cell.StrValue
		case vm.FM_INTLIST:
			cp.Kind = vm.CPVIntList
			cp.VInts = cell.IntList
		case vm.FM_STRLIST:
			cp.Kind = vm.CPVStrList
			cp.VStrs = cell.StrList
		default:
			cp.Kind = vm.CPVElement
			cp.VElm = cell.Element
		}
		out.UserProps = append(out.UserProps, cp)
	}
	return out
}

func origSynthGlyphs(text string, size int32, mojiColor int32) []format.OriginalGlyph {
	if size <= 0 {
		size = 12
	}
	var out []format.OriginalGlyph
	x := int32(0)
	for _, r := range text {
		out = append(out, format.OriginalGlyph{
			MojiType: 0, Code: r, Size: size,
			MojiColorNo: mojiColor, ShadowColorNo: -1, FuchiColorNo: -1,
			X: x, Y: 0, Appeared: true,
		})
		x += size
	}
	return out
}

// --- 对象映射 ----------------------------------------------------------------

// origPictureToObject 把 stage.PictureSnapshot 转成格式层对象。
// rootIdx>=0 时从会话对象事件注册表取动画事件（根对象与 CHILD 路径）；
// 内嵌对象（mwnd/button/btnsel 列表）传 rootIdx=-1，只写标量值。
func (s *Session) origPictureToObject(snap stage.PictureSnapshot, rootStage int32, rootIdx int32, childPath string) format.OriginalObject {
	props := make(map[int32]int32, len(snap.Properties))
	for _, p := range snap.Properties {
		props[p.Op] = p.Value
	}
	get := func(op int32, def int32) int32 {
		if v, ok := props[op]; ok {
			return v
		}
		return def
	}
	evAt := func(prop, slot int32) *intEventState {
		if rootIdx < 0 || s.host == nil || s.host.forms == nil {
			return nil
		}
		key := objectEventKey{stage: rootStage, obj: rootIdx, child: childPath, op: prop, slot: slot}
		return s.host.objectEventRegistry()[key]
	}
	ev := func(prop int32) *intEventState { return evAt(prop, 0) }
	saveEv := func(prop int32, def int32) format.OriginalSaveEvent {
		return origSaveEventFromState(ev(prop), get(prop, def))
	}

	o := format.OriginalObject{
		Type:     snap.Kind,
		WipeCopy: get(vm.ELM_OBJECT_WIPE_COPY, 0), WipeErase: get(vm.ELM_OBJECT_WIPE_ERASE, 0),
		ClickDisable: get(vm.ELM_OBJECT_CLICK_DISABLE, 0),
		RectLeft:     snap.Rect[0], RectTop: snap.Rect[1], RectRight: snap.Rect[2], RectBottom: snap.Rect[3],
		RectColor:   snap.RectColor,
		NumberValue: origClampI32(snap.NumberValue),
		ThumbSaveNo: snap.ThumbNo,
		Disp:        get(vm.ELM_OBJECT_DISP, 0),
		Order:       get(vm.ELM_OBJECT_ORDER, 0), Layer: get(vm.ELM_OBJECT_LAYER, 0),
		World: get(vm.ELM_OBJECT_WORLD, -1), ChildSortType: snap.ChildSort,
		ClipUse: get(vm.ELM_OBJECT_CLIP_USE, 0), SrcClipUse: get(vm.ELM_OBJECT_SRC_CLIP_USE, 0),
		MaskNo: get(vm.ELM_OBJECT_MASK_NO, -1), TonecurveNo: get(vm.ELM_OBJECT_TONECURVE_NO, -1),
		LightNo: get(vm.ELM_OBJECT_LIGHT_NO, -1), FogUse: get(vm.ELM_OBJECT_FOG_USE, 0),
		Culling: get(vm.ELM_OBJECT_CULLING, 0), AlphaTest: get(vm.ELM_OBJECT_ALPHA_TEST, 1),
		AlphaBlend: get(vm.ELM_OBJECT_ALPHA_BLEND, 1), Blend: get(vm.ELM_OBJECT_BLEND, 0),
		FileName: snap.File, StringValue: snap.Text, GanFile: snap.GanFile,
	}
	if snap.Weather != nil {
		o.Weather, o.WeatherReal = *snap.Weather, snap.WeatherReal
	}
	{
		var sp [8]int32
		copy(sp[:], snap.StrParam)
		o.StrMojiSize, o.StrSpaceX, o.StrSpaceY, o.StrCnt = sp[0], sp[1], sp[2], sp[3]
		o.StrColor, o.StrShadowColor, o.StrFuchiColor, o.StrShadowMode = sp[4], sp[5], sp[6], sp[7]
	}
	for i := 0; i < 6 && i < len(snap.NumParam); i++ {
		switch i {
		case 0:
			o.KetaMax = snap.NumParam[i]
		case 1:
			o.DispZero = snap.NumParam[i]
		case 2:
			o.DispSign = snap.NumParam[i]
		case 3:
			o.TumeruSign = snap.NumParam[i]
		case 4:
			o.SpaceMod = snap.NumParam[i]
		case 5:
			o.Space = snap.NumParam[i]
		}
	}
	if snap.Movie != nil {
		o.MovieLoop = snap.Movie.Loop
		o.MovieAutoFree = snap.Movie.AutoFree
		o.MovieReal = snap.Movie.RealTime
		o.MoviePause = snap.Movie.Paused
	}
	if snap.Emote != nil {
		em := snap.Emote
		o.EmoteWidth = em.Width
		o.EmoteHeight = em.Height
		o.EmoteOptions = em.Options
		o.EmoteKoeCharaNo = em.VoiceNo
		o.EmoteKoeMouthVolume = em.Mouth
		o.EmoteRepX = em.RepeatX
		o.EmoteRepY = em.RepeatY
		o.EmoteTimelines = em.Timelines
	}
	if b := snap.Button; b != nil {
		o.DecidedScnName = b.DecidedScn
		o.DecidedCmdName = b.DecidedCmd
		// 对象级 FRAME_ACTION：快照只有按钮上的场景/命令名，参数与计数器留空。
		if b.FrameActScn != "" || b.FrameActCmd != "" {
			o.FrameAction = format.OriginalFrameAction{ScnName: b.FrameActScn, CmdName: b.FrameActCmd}
		}
		if b.Enabled {
			pushKeep := int32(0)
			if b.PushKeep {
				pushKeep = 1
			}
			alpha := int32(0)
			if b.AlphaTest != 0 {
				alpha = 1
			}
			o.Button = &format.OriginalObjectButton{
				SysType: b.SysType, SysTypeOpt: b.SysTypeOpt, ActionNo: b.ActionNo,
				SeNo: b.SeNo, ButtonNo: b.No, PushKeep: pushKeep, State: b.State,
				Mode: b.Mode, CutNo: b.Cut, UnknownA: -1, UnknownB: -1,
				DecidedActionZNo: b.DecidedZ, AlphaTest: alpha,
			}
		}
	}
	pat := get(vm.ELM_OBJECT_PATNO, 0)
	if patEv := ev(vm.ELM_OBJECT_PATNO); patEv != nil && patEv.loopType != -1 {
		o.PatNo = origRawFromState(patEv)
	} else {
		o.PatNo = format.DefaultRawEvent(pat)
	}
	o.X = saveEv(vm.ELM_OBJECT_X, 0)
	o.Y = saveEv(vm.ELM_OBJECT_Y, 0)
	o.Z = saveEv(vm.ELM_OBJECT_Z, 0)
	o.CenterX = saveEv(vm.ELM_OBJECT_CENTER_X, 0)
	o.CenterY = saveEv(vm.ELM_OBJECT_CENTER_Y, 0)
	o.CenterZ = saveEv(vm.ELM_OBJECT_CENTER_Z, 0)
	o.CenterRepX = saveEv(vm.ELM_OBJECT_CENTER_REP_X, 0)
	o.CenterRepY = saveEv(vm.ELM_OBJECT_CENTER_REP_Y, 0)
	o.CenterRepZ = saveEv(vm.ELM_OBJECT_CENTER_REP_Z, 0)
	o.ScaleX = saveEv(vm.ELM_OBJECT_SCALE_X, 1000)
	o.ScaleY = saveEv(vm.ELM_OBJECT_SCALE_Y, 1000)
	o.ScaleZ = saveEv(vm.ELM_OBJECT_SCALE_Z, 1000)
	o.RotateX = saveEv(vm.ELM_OBJECT_ROTATE_X, 0)
	o.RotateY = saveEv(vm.ELM_OBJECT_ROTATE_Y, 0)
	o.RotateZ = saveEv(vm.ELM_OBJECT_ROTATE_Z, 0)
	o.ClipLeft = saveEv(vm.ELM_OBJECT_CLIP_LEFT, 0)
	o.ClipTop = saveEv(vm.ELM_OBJECT_CLIP_TOP, 0)
	o.ClipRight = saveEv(vm.ELM_OBJECT_CLIP_RIGHT, 0)
	o.ClipBottom = saveEv(vm.ELM_OBJECT_CLIP_BOTTOM, 0)
	o.SrcClipLeft = saveEv(vm.ELM_OBJECT_SRC_CLIP_LEFT, 0)
	o.SrcClipTop = saveEv(vm.ELM_OBJECT_SRC_CLIP_TOP, 0)
	o.SrcClipRight = saveEv(vm.ELM_OBJECT_SRC_CLIP_RIGHT, 0)
	o.SrcClipBottom = saveEv(vm.ELM_OBJECT_SRC_CLIP_BOTTOM, 0)
	o.Tr = saveEv(vm.ELM_OBJECT_TR, 255)
	o.Mono = saveEv(vm.ELM_OBJECT_MONO, 0)
	o.Reverse = saveEv(vm.ELM_OBJECT_REVERSE, 0)
	o.Bright = saveEv(vm.ELM_OBJECT_BRIGHT, 0)
	o.Dark = saveEv(vm.ELM_OBJECT_DARK, 0)
	o.ColorR = saveEv(vm.ELM_OBJECT_COLOR_R, 0)
	o.ColorG = saveEv(vm.ELM_OBJECT_COLOR_G, 0)
	o.ColorB = saveEv(vm.ELM_OBJECT_COLOR_B, 0)
	o.ColorRate = saveEv(vm.ELM_OBJECT_COLOR_RATE, 0)
	o.ColorAddR = saveEv(vm.ELM_OBJECT_COLOR_ADD_R, 0)
	o.ColorAddG = saveEv(vm.ELM_OBJECT_COLOR_ADD_G, 0)
	o.ColorAddB = saveEv(vm.ELM_OBJECT_COLOR_ADD_B, 0)
	repOps := [...]int32{vm.ELM_OBJECT_X_REP, vm.ELM_OBJECT_Y_REP, vm.ELM_OBJECT_Z_REP, vm.ELM_OBJECT_TR_REP}
	for axis, list := range [...]*[]format.RawIntEvent{&o.XRep, &o.YRep, &o.ZRep, &o.TrRep} {
		prop := repOps[axis]
		extras := snap.ExtraRepeats[axis]
		slotZero, exists := props[prop]
		if !exists && axis == 3 {
			slotZero = 255
		}
		if exists || len(extras) > 0 || evAt(prop, 0) != nil {
			*list = append(*list, savedRepeatEvent(evAt(prop, 0), slotZero))
		}
		for i, value := range extras {
			*list = append(*list, savedRepeatEvent(evAt(prop, int32(i+1)), value))
		}
	}
	if v, ok := props[vm.ELM_OBJECT_F]; ok {
		o.F = []int32{v}
	}
	// CHILD 子树（保留尾部空槽）。
	childN := snap.ChildCount
	byIndex := make(map[int]stage.PictureSnapshot, len(snap.Children))
	for _, ch := range snap.Children {
		byIndex[ch.Index] = ch
		if ch.Index+1 > childN {
			childN = ch.Index + 1
		}
	}
	for i := 0; i < childN; i++ {
		childPath2 := childPath
		if childPath2 != "" {
			childPath2 += "/"
		}
		childPath2 += strconv.Itoa(i)
		if ch, ok := byIndex[i]; ok {
			o.Children = append(o.Children, s.origPictureToObject(ch, rootStage, rootIdx, childPath2))
		} else {
			o.Children = append(o.Children, s.origPictureToObject(stage.PictureSnapshot{Index: i}, rootStage, rootIdx, childPath2))
		}
	}
	return o
}

func savedRepeatEvent(ev *intEventState, v int32) format.RawIntEvent {
	if saved := origSaveEventFromState(ev, v); saved.HasRaw {
		return saved.Raw
	}
	return format.DefaultRawEvent(v)
}

func origObjectUsed(o format.OriginalObject) bool {
	return o.Type != 0 || o.FileName != "" || o.StringValue != "" || len(o.Children) > 0
}

// origObjectToPicture 把格式层对象转回 PictureSnapshot。
// sink receives active events so the session resumes the same slot after load.
func origObjectToPicture(o format.OriginalObject, idx int, sink func(childPath string, prop, slot int32, raw format.RawIntEvent)) stage.PictureSnapshot {
	p := stage.PictureSnapshot{
		Index: idx, Kind: o.Type, File: o.FileName,
		Text: o.StringValue, NumberValue: int64(o.NumberValue),
		Rect: [4]int32{o.RectLeft, o.RectTop, o.RectRight, o.RectBottom}, RectColor: o.RectColor,
		ThumbNo: o.ThumbSaveNo, GanFile: o.GanFile, ChildSort: o.ChildSortType,
		ChildCount: len(o.Children),
	}
	// Older native layouts include the running GAN state. Loading only its
	// resource would reset the expression to set zero and stop playback.
	if work := o.GanWork; work != nil {
		p.GAN = &stage.GANSnapshot{
			Set: work.AnmSetNo, ElapsedMS: int64(work.NowTime),
			Started: work.AnmStart, Paused: work.AnmPause, Loop: work.AnmLoop, Real: work.AnmReal,
			NextSet: work.NextAnmSetNo, HasNext: work.NextAnmFlag,
			NextLoop: work.NextAnmLoop, NextReal: work.NextAnmReal,
		}
	}
	for axis, event := range [...]format.OriginalSaveEvent{o.X, o.Y, o.Z} {
		if event.HasRaw {
			p.StoredPosition[axis] = event.Raw.Value
			p.StoredAxes |= 1 << axis
		}
	}
	if o.Type == 3 {
		p.StrParam = []int32{o.StrMojiSize, o.StrSpaceX, o.StrSpaceY, o.StrCnt, o.StrColor, o.StrShadowColor, o.StrFuchiColor, o.StrShadowMode}
	}
	if o.Type == 5 {
		p.NumParam = []int32{o.KetaMax, o.DispZero, o.DispSign, o.TumeruSign, o.SpaceMod, o.Space}
	}
	if o.Type == 4 {
		p.Weather, p.WeatherReal = &o.Weather, o.WeatherReal
	}
	if o.Type == 9 {
		p.Movie = &stage.MovieObjectSnapshot{
			Path: o.FileName, Loop: o.MovieLoop, AutoFree: o.MovieAutoFree,
			RealTime: o.MovieReal, Paused: o.MoviePause, Playing: !o.MoviePause,
		}
	}
	if o.Type == 12 {
		p.Emote = &stage.EmoteSnapshot{
			Width: o.EmoteWidth, Height: o.EmoteHeight, RepeatX: o.EmoteRepX, RepeatY: o.EmoteRepY,
			VoiceNo: o.EmoteKoeCharaNo, Mouth: o.EmoteKoeMouthVolume,
			Timelines: o.EmoteTimelines, Options: o.EmoteOptions,
		}
	}
	if o.Button != nil {
		b := o.Button
		p.Button = &stage.ButtonSnapshot{
			Enabled: b.Enabled, No: b.ButtonNo, GroupNo: -1, ActionNo: b.ActionNo, SeNo: b.SeNo,
			Cut: b.CutNo, State: b.State, DecidedZ: b.DecidedActionZNo, AlphaTest: b.AlphaTest,
			PushKeep: b.PushKeep != 0, DecidedScn: o.DecidedScnName, DecidedCmd: o.DecidedCmdName,
			SysType: b.SysType, SysTypeOpt: b.SysTypeOpt, Mode: b.Mode,
			// 对象级帧动作只有场景/命令名能落回快照（见文件头说明）。
			FrameActScn: o.FrameAction.ScnName, FrameActCmd: o.FrameAction.CmdName,
		}
	}
	add := func(op int32, v int32) { p.Properties = append(p.Properties, stage.PictureProperty{Op: op, Value: v}) }
	addEv := func(op int32, se format.OriginalSaveEvent, childPath string) {
		add(op, origEventScalar(se))
		if se.HasRaw && sink != nil {
			sink(childPath, op, 0, se.Raw)
		}
	}
	add(vm.ELM_OBJECT_DISP, o.Disp)
	pat := o.PatNo.Value
	if o.PatNo.LoopType != -1 {
		pat = o.PatNo.CurValue
		if sink != nil {
			sink("", vm.ELM_OBJECT_PATNO, 0, o.PatNo)
		}
	}
	add(vm.ELM_OBJECT_PATNO, pat)
	add(vm.ELM_OBJECT_ORDER, o.Order)
	add(vm.ELM_OBJECT_LAYER, o.Layer)
	add(vm.ELM_OBJECT_WORLD, o.World)
	addEv(vm.ELM_OBJECT_X, o.X, "")
	addEv(vm.ELM_OBJECT_Y, o.Y, "")
	addEv(vm.ELM_OBJECT_Z, o.Z, "")
	addEv(vm.ELM_OBJECT_CENTER_X, o.CenterX, "")
	addEv(vm.ELM_OBJECT_CENTER_Y, o.CenterY, "")
	addEv(vm.ELM_OBJECT_CENTER_Z, o.CenterZ, "")
	addEv(vm.ELM_OBJECT_CENTER_REP_X, o.CenterRepX, "")
	addEv(vm.ELM_OBJECT_CENTER_REP_Y, o.CenterRepY, "")
	addEv(vm.ELM_OBJECT_CENTER_REP_Z, o.CenterRepZ, "")
	addEv(vm.ELM_OBJECT_SCALE_X, o.ScaleX, "")
	addEv(vm.ELM_OBJECT_SCALE_Y, o.ScaleY, "")
	addEv(vm.ELM_OBJECT_SCALE_Z, o.ScaleZ, "")
	addEv(vm.ELM_OBJECT_ROTATE_X, o.RotateX, "")
	addEv(vm.ELM_OBJECT_ROTATE_Y, o.RotateY, "")
	addEv(vm.ELM_OBJECT_ROTATE_Z, o.RotateZ, "")
	add(vm.ELM_OBJECT_CLIP_USE, o.ClipUse)
	addEv(vm.ELM_OBJECT_CLIP_LEFT, o.ClipLeft, "")
	addEv(vm.ELM_OBJECT_CLIP_TOP, o.ClipTop, "")
	addEv(vm.ELM_OBJECT_CLIP_RIGHT, o.ClipRight, "")
	addEv(vm.ELM_OBJECT_CLIP_BOTTOM, o.ClipBottom, "")
	add(vm.ELM_OBJECT_SRC_CLIP_USE, o.SrcClipUse)
	addEv(vm.ELM_OBJECT_SRC_CLIP_LEFT, o.SrcClipLeft, "")
	addEv(vm.ELM_OBJECT_SRC_CLIP_TOP, o.SrcClipTop, "")
	addEv(vm.ELM_OBJECT_SRC_CLIP_RIGHT, o.SrcClipRight, "")
	addEv(vm.ELM_OBJECT_SRC_CLIP_BOTTOM, o.SrcClipBottom, "")
	addEv(vm.ELM_OBJECT_TR, o.Tr, "")
	addEv(vm.ELM_OBJECT_MONO, o.Mono, "")
	addEv(vm.ELM_OBJECT_REVERSE, o.Reverse, "")
	addEv(vm.ELM_OBJECT_BRIGHT, o.Bright, "")
	addEv(vm.ELM_OBJECT_DARK, o.Dark, "")
	addEv(vm.ELM_OBJECT_COLOR_R, o.ColorR, "")
	addEv(vm.ELM_OBJECT_COLOR_G, o.ColorG, "")
	addEv(vm.ELM_OBJECT_COLOR_B, o.ColorB, "")
	addEv(vm.ELM_OBJECT_COLOR_RATE, o.ColorRate, "")
	addEv(vm.ELM_OBJECT_COLOR_ADD_R, o.ColorAddR, "")
	addEv(vm.ELM_OBJECT_COLOR_ADD_G, o.ColorAddG, "")
	addEv(vm.ELM_OBJECT_COLOR_ADD_B, o.ColorAddB, "")
	add(vm.ELM_OBJECT_BLEND, o.Blend)
	add(vm.ELM_OBJECT_WIPE_COPY, o.WipeCopy)
	add(vm.ELM_OBJECT_WIPE_ERASE, o.WipeErase)
	add(vm.ELM_OBJECT_CLICK_DISABLE, o.ClickDisable)
	add(vm.ELM_OBJECT_TONECURVE_NO, o.TonecurveNo)
	add(vm.ELM_OBJECT_MASK_NO, o.MaskNo)
	add(vm.ELM_OBJECT_FOG_USE, o.FogUse)
	add(vm.ELM_OBJECT_CULLING, o.Culling)
	add(vm.ELM_OBJECT_ALPHA_TEST, o.AlphaTest)
	add(vm.ELM_OBJECT_ALPHA_BLEND, o.AlphaBlend)
	add(vm.ELM_OBJECT_LIGHT_NO, o.LightNo)
	repOps := [...]int32{vm.ELM_OBJECT_X_REP, vm.ELM_OBJECT_Y_REP, vm.ELM_OBJECT_Z_REP, vm.ELM_OBJECT_TR_REP}
	for axis, list := range [...][]format.RawIntEvent{o.XRep, o.YRep, o.ZRep, o.TrRep} {
		for slot, event := range list[:min(len(list), stage.ObjectRepeatSlotLimit)] {
			value := event.Value
			if event.LoopType != -1 {
				value = event.CurValue
				if sink != nil {
					sink("", repOps[axis], int32(slot), event)
				}
			}
			if slot == 0 {
				add(repOps[axis], value)
			} else {
				p.ExtraRepeats[axis] = append(p.ExtraRepeats[axis], value)
			}
		}
	}
	if len(o.F) > 0 {
		add(vm.ELM_OBJECT_F, o.F[0])
	}
	for i, ch := range o.Children {
		var childSink func(string, int32, int32, format.RawIntEvent)
		if sink != nil {
			childSink = func(cp string, prop, slot int32, raw format.RawIntEvent) {
				prefix := strconv.Itoa(i)
				if cp != "" {
					prefix += "/" + cp
				}
				sink(prefix, prop, slot, raw)
			}
		}
		cp := origObjectToPicture(ch, i, childSink)
		if origObjectUsed(ch) {
			p.Children = append(p.Children, cp)
		}
	}
	return p
}

// --- MWND 映射 ---------------------------------------------------------------

func (s *Session) origMwndToFormat(mw stage.MwndSnapshot) format.OriginalMwnd {
	var m format.OriginalMwnd
	if mw.Object != nil {
		props := make(map[int32]int32, len(mw.Object.Properties))
		for _, p := range mw.Object.Properties {
			props[p.Op] = p.Value
		}
		m.Order = props[vm.ELM_OBJECT_ORDER]
		m.Layer = props[vm.ELM_OBJECT_LAYER]
		m.World = props[vm.ELM_OBJECT_WORLD]
		if _, ok := props[vm.ELM_OBJECT_WORLD]; !ok {
			m.World = -1
		}
	}
	m.WindowX, m.WindowY, m.WindowW, m.WindowH = mw.WindowPos[0], mw.WindowPos[1], mw.WindowSize[0], mw.WindowSize[1]
	m.MsgX, m.MsgY = m.WindowX, m.WindowY
	m.CntX, m.CntY = mw.MojiCnt[0], mw.MojiCnt[1]
	m.OpenAnimeType, m.OpenAnimeTime = mw.OpenAnimeType, mw.OpenAnimeTime
	m.CloseAnimeType, m.CloseAnimeTime = mw.CloseAnimeType, mw.CloseAnimeTime
	m.WindowAppear = mw.Open
	m.NameAppear = mw.NameText != ""
	m.TargetMsgNo = 0
	m.KoeNo = -1
	m.OpenAnimeType2, m.OpenAnimeTime2 = mw.OpenAnimeType, mw.OpenAnimeTime
	m.CloseAnimeType2, m.CloseAnimeTime2 = mw.CloseAnimeType, mw.CloseAnimeTime

	page := format.OriginalMwndMessage{
		CntX: m.CntX, CntY: m.CntY, PosX: m.MsgX, PosY: m.MsgY,
		RepX: mw.RepPos[0], RepY: mw.RepPos[1], MojiSize: mw.MojiSize,
		SpaceX: -1, SpaceY: 10,
		MojiColor: mw.MojiColor[0], ShadowColor: -1, FuchiColor: -1,
		NameMojiSize:   mw.MojiSize,
		CharaMojiColor: -1, CharaShadowColor: -1, CharaFuchiColor: -1,
		MsgText: "", DispMojiCnt: 0,
		ButtonFlag: mw.HasMsgBtn,
	}
	if mw.HasMsgBtn {
		page.BtnNo, page.GroupNo, page.ActionNo, page.SeNo = mw.MsgBtn[0], mw.MsgBtn[1], mw.MsgBtn[2], mw.MsgBtn[3]
	}
	m.Messages = []format.OriginalMwndMessage{page}

	m.Waku = format.OriginalMwndWaku{
		TemplateNo: mw.WakuNo, WakuFile: mw.WakuFile, FilterFile: mw.FilterFile,
		KeyTemplateNo: mw.WakuNo,
	}
	for i, f := range mw.Faces {
		m.Waku.Faces = append(m.Waku.Faces, s.origPictureToObject(f, 0, -1, ""))
		_ = i
	}
	for _, ob := range mw.Objects {
		m.Waku.Objects = append(m.Waku.Objects, s.origPictureToObject(ob, 0, -1, ""))
	}
	m.Name = format.OriginalMwndName{
		PosX: m.WindowX, PosY: m.WindowY, Size: mw.MojiSize, SpaceX: -1, SpaceY: 10,
		Cnt: int32(len([]rune(mw.NameText))), Color: -1, ShadowColor: -1, FuchiColor: -1,
		Text:   mw.NameText,
		Glyphs: origSynthGlyphs(mw.NameText, mw.MojiSize, mw.MojiColor[0]),
	}
	m.NameWaku = format.OriginalMwndWaku{TemplateNo: mw.NameWakuNo, KeyTemplateNo: mw.NameWakuNo}
	m.Selection = format.OriginalMwndSelection{Fields: [10]int32{0, 0, 0, 0, mw.MojiSize, -1, 10, 0, 0, 0}}
	return m
}

func (s *Session) origMwndFromFormat(m format.OriginalMwnd, idx int) stage.MwndSnapshot {
	active := origActiveMwndMessage(m)
	obj := &stage.PictureSnapshot{Index: idx}
	if m.Waku.WakuFile != "" {
		obj.Kind = 2
		obj.File = m.Waku.WakuFile
		obj.Properties = append(obj.Properties,
			stage.PictureProperty{Op: vm.ELM_OBJECT_DISP, Value: 1},
			stage.PictureProperty{Op: vm.ELM_OBJECT_X, Value: m.WindowX},
			stage.PictureProperty{Op: vm.ELM_OBJECT_Y, Value: m.WindowY},
		)
	}
	obj.Properties = append(obj.Properties,
		stage.PictureProperty{Op: vm.ELM_OBJECT_ORDER, Value: m.Order},
		stage.PictureProperty{Op: vm.ELM_OBJECT_LAYER, Value: m.Layer},
		stage.PictureProperty{Op: vm.ELM_OBJECT_WORLD, Value: m.World},
	)
	snap := stage.MwndSnapshot{
		Index: idx, Open: m.WindowAppear, Object: obj,
		WindowSorterValid: true,
		RebuildWakuButtons: true,
		WakuNo:            m.Waku.TemplateNo, WakuFile: m.Waku.WakuFile, FilterFile: m.Waku.FilterFile,
		NameText:  m.Name.Text,
		WindowPos: [2]int32{m.WindowX, m.WindowY}, HasWindowPos: true,
		WindowSize: [2]int32{m.WindowW, m.WindowH}, HasWindowSize: true,
		MojiCnt: [2]int32{m.CntX, m.CntY}, HasMojiCnt: true,
		MojiSize: active.MojiSize,
		RepPos:           [2]int32{active.RepX, active.RepY},
		DefOpenAnimeType: m.OpenAnimeType, DefOpenAnimeTime: m.OpenAnimeTime,
		DefCloseAnimeType: m.CloseAnimeType, DefCloseAnimeTime: m.CloseAnimeTime,
		OpenAnimeType: m.OpenAnimeType2, OpenAnimeTime: m.OpenAnimeTime2,
		CloseAnimeType: m.CloseAnimeType2, CloseAnimeTime: m.CloseAnimeTime2,
	}
	if m.NameWaku.TemplateNo < 0 {
		snap.NameWakuNo = -1
	} else {
		snap.NameWakuNo = m.NameWaku.TemplateNo
	}
	for i, f := range m.Waku.Faces {
		snap.Faces = append(snap.Faces, origObjectToPicture(f, i, nil))
	}
	if len(m.Waku.Faces) > 0 {
		snap.FaceFile = m.Waku.Faces[0].FileName
	}
	for i, ob := range m.Waku.Objects {
		snap.Objects = append(snap.Objects, origObjectToPicture(ob, i, nil))
	}
	if active.ButtonFlag {
		snap.MsgBtn = [4]int32{active.BtnNo, active.GroupNo, active.ActionNo, active.SeNo}
		snap.HasMsgBtn = true
	}
	return snap
}

func origActiveMwndMessage(m format.OriginalMwnd) format.OriginalMwndMessage {
	if len(m.Messages) == 0 {
		return format.OriginalMwndMessage{}
	}
	i := int(m.TargetMsgNo)
	if i < 0 || i >= len(m.Messages) {
		i = len(m.Messages) - 1
	}
	return m.Messages[i]
}

func (h *hostBridge) restoreOriginalMwndText(st *mwndTextState, m format.OriginalMwnd) {
	page := origActiveMwndMessage(m)
	st.name, st.text = m.Name.Text, page.MsgText
	st.revealAll()
	// Only pair ordinary glyphs with matching Unicode text. Ruby and image
	// glyphs use a different stream order and must not shift later styles.
	glyphs := make([]format.OriginalGlyph, 0, len(page.Glyphs))
	for _, glyph := range page.Glyphs {
		if glyph.MojiType == 0 && !glyph.Ruby && glyph.Code != '\n' && glyph.Code != '\r' && glyph.Code != '\a' {
			glyphs = append(glyphs, glyph)
		}
	}
	for offset, ch := range st.text {
		if ch == '\n' || ch == '\r' || ch == '\a' {
			continue
		}
		if len(glyphs) == 0 || glyphs[0].Code != ch {
			st.styles = nil
			return
		}
		glyph := glyphs[0]
		glyphs = glyphs[1:]
		style := mwndStyleSpan{
			start:   offset,
			color:   h.colorFromTable(glyph.MojiColorNo, 0),
			shadow:  h.colorFromTable(glyph.ShadowColorNo, 0),
			outline: h.colorFromTable(glyph.FuchiColorNo, 0),
		}
		if glyph.Size > 0 {
			style.size = min(glyph.Size, 4096)
		}
		if n := len(st.styles); n != 0 {
			prev := st.styles[n-1]
			prev.start = style.start
			if prev == style {
				continue
			}
		}
		st.styles = append(st.styles, style)
	}
}

// --- 效果（舞台/屏幕共用） -----------------------------------------------------

var origEffectOps = []int32{
	vm.ELM_EFFECT_X, vm.ELM_EFFECT_Y, vm.ELM_EFFECT_Z, vm.ELM_EFFECT_MONO,
	vm.ELM_EFFECT_REVERSE, vm.ELM_EFFECT_BRIGHT, vm.ELM_EFFECT_DARK,
	vm.ELM_EFFECT_COLOR_R, vm.ELM_EFFECT_COLOR_G, vm.ELM_EFFECT_COLOR_B,
	vm.ELM_EFFECT_COLOR_RATE, vm.ELM_EFFECT_COLOR_ADD_R, vm.ELM_EFFECT_COLOR_ADD_G, vm.ELM_EFFECT_COLOR_ADD_B,
}

func origEffectPtrs(e *format.OriginalEffect) []*format.RawIntEvent {
	return []*format.RawIntEvent{
		&e.X, &e.Y, &e.Z, &e.Mono, &e.Reverse, &e.Bright, &e.Dark,
		&e.ColorR, &e.ColorG, &e.ColorB, &e.ColorRate, &e.ColorAddR, &e.ColorAddG, &e.ColorAddB,
	}
}

func origEffectFromStageSnapshot(es stage.StageEffectSnapshot) format.OriginalEffect {
	var e format.OriginalEffect
	ptrs := origEffectPtrs(&e)
	for i, op := range origEffectOps {
		if ev, ok := es.Events[op]; ok {
			*ptrs[i] = origRawFromStage(ev)
		} else {
			*ptrs[i] = format.DefaultRawEvent(0)
		}
	}
	e.BeginOrder, e.EndOrder = es.BeginOrder, es.EndOrder
	e.BeginLayer, e.EndLayer = es.BeginLayer, es.EndLayer
	e.WipeCopy, e.WipeErase = es.WipeCopy, es.WipeErase
	return e
}

func origStageEffectFromFormat(e format.OriginalEffect, idx int) stage.StageEffectSnapshot {
	out := stage.StageEffectSnapshot{
		Index: idx, BeginOrder: e.BeginOrder, BeginLayer: e.BeginLayer,
		EndOrder: e.EndOrder, EndLayer: e.EndLayer, WipeCopy: e.WipeCopy, WipeErase: e.WipeErase,
		Events: make(map[int32]stage.IntEventSnapshot, len(origEffectOps)),
	}
	ptrs := origEffectPtrs(&e)
	for i, op := range origEffectOps {
		out.Events[op] = origStageFromRaw(*ptrs[i])
	}
	return out
}

func origQuakeFromStage(q stage.QuakeSnapshot) format.OriginalQuake {
	return format.OriginalQuake{
		Type: q.Type, Vec: q.Vec, Power: q.Power, CurTime: q.CurTime, TotalTime: q.TimeMS,
		Ending: q.Ending, EndCurTime: q.EndCur, EndTotalTime: q.EndTotal,
		Cnt: q.Cnt, EndCnt: q.EndCnt, CenterX: q.CenterX, CenterY: q.CenterY,
		BeginOrder: q.BeginOrder, EndOrder: q.EndOrder,
	}
}

func origStageQuakeFromFormat(q format.OriginalQuake, idx int) stage.QuakeSnapshot {
	return stage.QuakeSnapshot{
		Index: idx, Active: q.Type >= 0 && q.TotalTime > 0, Type: q.Type, TimeMS: q.TotalTime,
		CurTime: q.CurTime, Ending: q.Ending, EndCur: q.EndCurTime, EndTotal: q.EndTotalTime,
		Cnt: q.Cnt, EndCnt: q.EndCnt, Power: q.Power, Vec: q.Vec,
		CenterX: q.CenterX, CenterY: q.CenterY, BeginOrder: q.BeginOrder, EndOrder: q.EndOrder,
	}
}

// --- stage 双向 ----------------------------------------------------------------

func (s *Session) origStageToFormat(snap stage.Snapshot, stageIdx int) format.OriginalStageState {
	var st format.OriginalStageState
	// 对象（保留空槽）。
	{
		list := snap.Lists[stageIdx]
		n := list.Count
		byIndex := make(map[int]stage.PictureSnapshot, len(list.Objects))
		for _, o := range list.Objects {
			byIndex[o.Index] = o
			if o.Index+1 > n {
				n = o.Index + 1
			}
		}
		for i := 0; i < n; i++ {
			if o, ok := byIndex[i]; ok {
				st.Objects = append(st.Objects, s.origPictureToObject(o, int32(stageIdx), int32(i), ""))
			} else {
				st.Objects = append(st.Objects, s.origPictureToObject(stage.PictureSnapshot{Index: i}, int32(stageIdx), int32(i), ""))
			}
		}
	}
	// 组。
	{
		maxIdx := -1
		byIndex := make(map[int]stage.GroupSnapshot)
		for _, g := range snap.Groups[stageIdx].Items {
			byIndex[g.Index] = g
			if g.Index > maxIdx {
				maxIdx = g.Index
			}
		}
		for i := 0; i <= maxIdx; i++ {
			if g, ok := byIndex[i]; ok {
				st.Groups = append(st.Groups, format.OriginalGroup{
					Order: g.Order, Layer: g.Layer, CancelPriority: g.CancelPriority,
					CancelSeNo: g.CancelSeNo, DecidedButtonNo: g.DecidedNo,
					Result: g.Result, ResultButtonNo: g.ResultButtonNo,
					Started: g.Started, WaitFlag: g.WaitFlag, CancelFlag: g.CancelFlag,
				})
			} else {
				st.Groups = append(st.Groups, format.OriginalGroup{})
			}
		}
	}
	// 窗口。
	{
		list := snap.Mwnds[stageIdx]
		n := list.Count
		byIndex := make(map[int]stage.MwndSnapshot, len(list.Items))
		for _, mw := range list.Items {
			byIndex[mw.Index] = mw
			if mw.Index+1 > n {
				n = mw.Index + 1
			}
		}
		for i := 0; i < n; i++ {
			if mw, ok := byIndex[i]; ok {
				st.Mwnds = append(st.Mwnds, s.origMwndToFormat(mw))
			} else {
				st.Mwnds = append(st.Mwnds, format.OriginalMwnd{KoeNo: -1})
			}
		}
	}
	// 世界。
	{
		maxIdx := -1
		byIndex := make(map[int]stage.WorldSnapshot)
		for _, w := range snap.Worlds[stageIdx].Items {
			byIndex[w.Index] = w
			if w.Index > maxIdx {
				maxIdx = w.Index
			}
		}
		for i := 0; i <= maxIdx; i++ {
			if w, ok := byIndex[i]; ok {
				st.Worlds = append(st.Worlds, format.OriginalWorld{
					Mode: w.Mode,
					EyeX: origRawFromStage(w.Eye[0]), EyeY: origRawFromStage(w.Eye[1]), EyeZ: origRawFromStage(w.Eye[2]),
					PintX: origRawFromStage(w.Pint[0]), PintY: origRawFromStage(w.Pint[1]), PintZ: origRawFromStage(w.Pint[2]),
					UpX: origRawFromStage(w.Up[0]), UpY: origRawFromStage(w.Up[1]), UpZ: origRawFromStage(w.Up[2]),
					ViewAngle: w.ViewAngle, Mono: w.Mono, Order: w.Order, Layer: w.Layer,
					WipeCopy: w.WipeCopy, WipeErase: w.WipeErase,
				})
			} else {
				st.Worlds = append(st.Worlds, origDefaultWorld())
			}
		}
	}
	// 舞台效果。
	{
		maxIdx := -1
		byIndex := make(map[int]stage.StageEffectSnapshot)
		for _, e := range snap.StageEffects[stageIdx].Items {
			byIndex[e.Index] = e
			if e.Index > maxIdx {
				maxIdx = e.Index
			}
		}
		for i := 0; i <= maxIdx; i++ {
			if e, ok := byIndex[i]; ok {
				st.Effects = append(st.Effects, origEffectFromStageSnapshot(e))
			} else {
				st.Effects = append(st.Effects, origDefaultEffect())
			}
		}
	}
	// 舞台震屏。
	{
		maxIdx := -1
		byIndex := make(map[int]stage.QuakeSnapshot)
		for _, q := range snap.Quakes[stageIdx].Items {
			byIndex[q.Index] = q
			if q.Index > maxIdx {
				maxIdx = q.Index
			}
		}
		for i := 0; i <= maxIdx; i++ {
			if q, ok := byIndex[i]; ok {
				st.Quakes = append(st.Quakes, origQuakeFromStage(q))
			} else {
				st.Quakes = append(st.Quakes, format.OriginalQuake{Type: -1})
			}
		}
	}
	st.BtnSelect = s.origBtnSelectToFormat(snap, stageIdx)
	return st
}

func origDefaultWorld() format.OriginalWorld {
	z := format.DefaultRawEvent(0)
	return format.OriginalWorld{
		Mode: 1,
		EyeX: z, EyeY: z, EyeZ: format.DefaultRawEvent(-1000),
		PintX: z, PintY: z, PintZ: z,
		UpX: z, UpY: format.DefaultRawEvent(1), UpZ: z,
		ViewAngle: 450,
	}
}

func origDefaultEffect() format.OriginalEffect {
	var e format.OriginalEffect
	for _, p := range origEffectPtrs(&e) {
		*p = format.DefaultRawEvent(0)
	}
	return e
}

// origBtnSelectToFormat：stage1 取会话 selbtn（Rust globals.selbtn 同位），
// stage0 取舞台 btnsel 列表。二者互补合并，见文件头说明。
func (s *Session) origBtnSelectToFormat(snap stage.Snapshot, stageIdx int) format.OriginalBtnSelect {
	b := format.OriginalBtnSelect{TemplateNo: -1}
	b.Param[20] = -1
	items := snap.Btnsels[stageIdx].Items
	if stageIdx == 1 && s.host != nil {
		st := s.host.selbtnState()
		b.TemplateNo = int32(st.templateNo)
		if st.templateNo == 0 && len(st.items) == 0 {
			b.TemplateNo = -1
		}
		b.Param[27] = int32(st.syncType)
		b.AppearFlag = st.started
		b.ProcessingFlag0 = st.started
		b.CancelEnable = st.cancelEnable
		b.CaptureFlag = st.captureFlag
		b.SelStartCallScn = st.selStartCallScn
		b.SelStartCallZNo = int32(st.selStartCallZ)
		byIndex := make(map[int]stage.BtnselSnapshot, len(items))
		for _, it := range items {
			byIndex[it.Index] = it
		}
		for i, it := range st.items {
			c := format.OriginalBtnSelectChoice{
				ItemTemplateNo: b.TemplateNo, Text: it.text, ItemType: int32(it.itemType),
				Color: int32(it.color), Glyphs: origSynthGlyphs(it.text, 12, int32(it.color)),
			}
			if bi, ok := byIndex[i]; ok && len(bi.Objects) > 0 {
				c.BaseFile = bi.Objects[0].File
			}
			b.Choices = append(b.Choices, c)
		}
		return b
	}
	for _, it := range items {
		base := ""
		if len(it.Objects) > 0 {
			base = it.Objects[0].File
		}
		b.Choices = append(b.Choices, format.OriginalBtnSelectChoice{
			ItemTemplateNo: -1, BaseFile: base, Text: it.Text, ItemType: 1,
			Color: -1, Glyphs: origSynthGlyphs(it.Text, 12, -1),
		})
	}
	return b
}

func (s *Session) origStageFromFormat(stages [2]format.OriginalStageState) (stage.Snapshot, []origCollectedEvent) {
	var snap stage.Snapshot
	var collected []origCollectedEvent
	for si := 0; si < 2; si++ {
		st := stages[si]
		// 对象。
		{
			list := stage.PictureListSnapshot{Count: len(st.Objects)}
			for i, o := range st.Objects {
				if !origObjectUsed(o) {
					continue
				}
				idx := int32(i)
				sink := func(child string, prop, slot int32, raw format.RawIntEvent) {
					collected = append(collected, origCollectedEvent{stage: int32(si), obj: idx, child: child, prop: prop, slot: slot, raw: raw})
				}
				list.Objects = append(list.Objects, origObjectToPicture(o, i, sink))
			}
			snap.Lists[si] = list
		}
		// 组。
		{
			gl := stage.GroupListSnapshot{}
			for i, g := range st.Groups {
				gl.Items = append(gl.Items, stage.GroupSnapshot{
					Index: i, Started: g.Started, WaitFlag: g.WaitFlag, CancelFlag: g.CancelFlag,
					CancelSeNo: g.CancelSeNo, DecidedNo: g.DecidedButtonNo,
					Result: g.Result, ResultButtonNo: g.ResultButtonNo,
					Order: g.Order, Layer: g.Layer, CancelPriority: g.CancelPriority,
					HitNo: -1, PushedNo: -1,
				})
			}
			snap.Groups[si] = gl
		}
		// 窗口。
		{
			ml := stage.MwndListSnapshot{Count: len(st.Mwnds)}
			for i, mw := range st.Mwnds {
				ml.Items = append(ml.Items, s.origMwndFromFormat(mw, i))
			}
			snap.Mwnds[si] = ml
		}
		// btnsel。
		{
			bl := stage.BtnselListSnapshot{}
			for i, c := range st.BtnSelect.Choices {
				item := stage.BtnselSnapshot{Index: i, Text: c.Text}
				if c.BaseFile != "" {
					item.Objects = []stage.PictureSnapshot{{Index: 0, Kind: 2, File: c.BaseFile}}
				}
				bl.Items = append(bl.Items, item)
			}
			snap.Btnsels[si] = bl
		}
		// 世界。
		{
			wl := stage.WorldListSnapshot{}
			for i, w := range st.Worlds {
				wl.Items = append(wl.Items, stage.WorldSnapshot{
					Index: i, No: int32(i), Mode: w.Mode, ViewAngle: w.ViewAngle, Mono: w.Mono,
					Order: w.Order, Layer: w.Layer, WipeCopy: w.WipeCopy, WipeErase: w.WipeErase,
					XZLoop: -1, // The original save does not restore an active camera orbit.
					Eye:    [3]stage.IntEventSnapshot{origStageFromRaw(w.EyeX), origStageFromRaw(w.EyeY), origStageFromRaw(w.EyeZ)},
					Pint:   [3]stage.IntEventSnapshot{origStageFromRaw(w.PintX), origStageFromRaw(w.PintY), origStageFromRaw(w.PintZ)},
					Up:     [3]stage.IntEventSnapshot{origStageFromRaw(w.UpX), origStageFromRaw(w.UpY), origStageFromRaw(w.UpZ)},
				})
			}
			snap.Worlds[si] = wl
		}
		// 舞台效果。
		{
			el := stage.StageEffectListSnapshot{}
			for i, e := range st.Effects {
				el.Items = append(el.Items, origStageEffectFromFormat(e, i))
			}
			snap.StageEffects[si] = el
		}
		// 舞台震屏。
		{
			ql := stage.QuakeListSnapshot{}
			for i, q := range st.Quakes {
				ql.Items = append(ql.Items, origStageQuakeFromFormat(q, i))
			}
			snap.Quakes[si] = ql
		}
	}
	return snap, collected
}

type origCollectedEvent struct {
	stage int32
	obj   int32
	child string
	prop  int32
	slot  int32
	raw   format.RawIntEvent
}

// --- Syscom 菜单 / 本地额外配置 ------------------------------------------------

var origMenuFeatureKeys = [15][2]int32{
	{vm.ELM_SYSCOM_GET_READ_SKIP_EXIST_FLAG, vm.ELM_SYSCOM_GET_READ_SKIP_ENABLE_FLAG},
	{0, 0}, // UnreadSkip：Go 无对应配置键
	{vm.ELM_SYSCOM_GET_AUTO_SKIP_EXIST_FLAG, vm.ELM_SYSCOM_GET_AUTO_SKIP_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_AUTO_MODE_EXIST_FLAG, vm.ELM_SYSCOM_GET_AUTO_MODE_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_HIDE_MWND_EXIST_FLAG, vm.ELM_SYSCOM_GET_HIDE_MWND_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_MSG_BACK_EXIST_FLAG, vm.ELM_SYSCOM_GET_MSG_BACK_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_SAVE_EXIST_FLAG, vm.ELM_SYSCOM_GET_SAVE_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_LOAD_EXIST_FLAG, vm.ELM_SYSCOM_GET_LOAD_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_RETURN_TO_SEL_EXIST_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_SEL_ENABLE_FLAG},
	{0, 0}, // Config
	{0, 0}, // Manual
	{0, 0}, // Version
	{vm.ELM_SYSCOM_GET_RETURN_TO_MENU_EXIST_FLAG, vm.ELM_SYSCOM_GET_RETURN_TO_MENU_ENABLE_FLAG},
	{vm.ELM_SYSCOM_GET_END_GAME_EXIST_FLAG, vm.ELM_SYSCOM_GET_END_GAME_ENABLE_FLAG},
	{0, 0}, // Cancel
}

func (h *hostBridge) origSyscomMenuToFormat() format.OriginalSyscomMenu {
	var m format.OriginalSyscomMenu
	for i, keys := range origMenuFeatureKeys {
		feature := format.OriginalToggleFeature{Exist: true, Enable: true}
		if keys[0] != 0 {
			feature.Exist = h.cfgGetInt(keys[0], 1) != 0
			feature.Enable = h.cfgGetInt(keys[1], 1) != 0
		}
		m.Features[i] = feature
	}
	sw, md := h.origLocalExtra()
	m.ExtraSwitches = sw
	m.ExtraModes = md
	return m
}

func (h *hostBridge) origApplySyscomMenu(m format.OriginalSyscomMenu) {
	for i, keys := range origMenuFeatureKeys {
		if keys[0] == 0 {
			continue
		}
		h.cfgSetInt(keys[0], boolInt64(m.Features[i].Exist))
		h.cfgSetInt(keys[1], boolInt64(m.Features[i].Enable))
	}
	h.origApplyLocalExtra(m.ExtraSwitches, m.ExtraModes)
}

func (h *hostBridge) origLocalExtra() ([4]format.OriginalExtraSwitch, [4]format.OriginalExtraMode) {
	var sw [4]format.OriginalExtraSwitch
	var md [4]format.OriginalExtraMode
	for i := int64(0); i < 4; i++ {
		sw[i] = format.OriginalExtraSwitch{
			Onoff:  h.cfgGetInt(localExtraKey(i, 0), 0) != 0,
			Enable: h.cfgGetInt(localExtraKey(i, 1), 0) != 0,
			Exist:  h.cfgGetInt(localExtraKey(i, 2), 0) != 0,
		}
		md[i] = format.OriginalExtraMode{
			Value:  origClampI32(h.cfgGetInt(localExtraKey(i, 3), 0)),
			Enable: h.cfgGetInt(localExtraKey(i, 4), 0) != 0,
			Exist:  h.cfgGetInt(localExtraKey(i, 5), 0) != 0,
		}
	}
	return sw, md
}

func (h *hostBridge) origApplyLocalExtra(sw [4]format.OriginalExtraSwitch, md [4]format.OriginalExtraMode) {
	for i := int64(0); i < 4; i++ {
		h.cfgSetInt(localExtraKey(i, 0), boolInt64(sw[i].Onoff))
		h.cfgSetInt(localExtraKey(i, 1), boolInt64(sw[i].Enable))
		h.cfgSetInt(localExtraKey(i, 2), boolInt64(sw[i].Exist))
		h.cfgSetInt(localExtraKey(i, 3), int64(md[i].Value))
		h.cfgSetInt(localExtraKey(i, 4), boolInt64(md[i].Enable))
		h.cfgSetInt(localExtraKey(i, 5), boolInt64(md[i].Exist))
	}
}

// --- 本地 POD ------------------------------------------------------------------

// origPODPreserve 保存 Go 无对应状态字段的 POD/本地流片段，读入时存、
// 写出时带出，保证原版 .sav 在 Go 往返不丢这些字段（见文件头说明）。
type origPODPreserve struct {
	MsgBackSaveCntr   int32
	MultiMsgMode      bool
	CurReadFlagScnNo  int32
	CurReadFlagFlagNo int32
	HasCurReadFlag    bool
	LocalGameTime     int32
	LocalWipeTime     int32
	FlagH             []int32
	FlagI             []int32
	FlagJ             []int32
}

func origPODPreserved(h *hostBridge) *origPODPreserve {
	if h == nil || h.forms == nil || h.forms.extra == nil {
		return nil
	}
	if v, ok := h.forms.extra["origPODPreserve"]; ok {
		if p, ok := v.(*origPODPreserve); ok {
			return p
		}
	}
	return nil
}

func origPODPreserveEnsure(h *hostBridge) *origPODPreserve {
	if p := origPODPreserved(h); p != nil {
		return p
	}
	h.ensureForms()
	p := &origPODPreserve{CurReadFlagScnNo: -1, CurReadFlagFlagNo: -1}
	h.forms.extra["origPODPreserve"] = p
	return p
}

func (s *Session) origPODToFormat() format.OriginalLocalPOD {
	h := s.host
	sc := &h.script
	var p format.OriginalLocalPOD
	p.CurKoeNo = origClampI32(h.sound.lastVoice)
	p.CurChrNo = origClampI32(h.sound.lastChara)
	p.CurReadFlagScnNo = -1
	p.CurReadFlagFlagNo = -1
	p.CursorNo = origClampI32(sc.cursorNo)
	p.SyscomMenuDisable = h.cfgGetInt(vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE, 0) != 0
	p.HideMwndDisable = sc.hideMwndDisable
	p.MsgBackDisable = sc.msgBackDisable
	p.ShortcutDisable = sc.shortcutDisable
	p.SkipDisable = h.skipDisabled
	p.CtrlDisable = sc.ctrlDisable
	p.NotStopSkipByClick = sc.notStopSkipByClick
	p.NotSkipMsgByClick = sc.notSkipMsgByClick
	p.SkipUnreadMessage = h.skipUnread
	p.AutoModeFlag = h.auto.forced
	p.AutoModeMojiWait = origClampI32(h.auto.perCharMS)
	p.AutoModeMinWait = origClampI32(h.auto.minWaitMS)
	p.AutoModeMojiCnt = origClampI32(h.auto.characters)
	p.MouseCursorHideOnoff = origClampI32(sc.mouseCursorHideOnoff)
	p.MouseCursorHideTime = origClampI32(sc.mouseCursorHideTime)
	p.MsgSpeed = origClampI32(sc.msgSpeed)
	p.MsgNowait = sc.msgNowait
	p.AsyncMsgMode = sc.asyncMsgMode
	p.AsyncMsgModeOnce = sc.asyncMsgModeOnce
	p.KoeDontStopOnFlag = sc.koeDontStopOnFlag
	p.KoeDontStopOffFlag = sc.koeDontStopOffFlag
	p.MwndBtnDisableAll = h.forms.mwndBtnDisableAll
	p.MwndBtnTouchDisable = h.forms.mwndBtnTouchDisable
	p.MwndAnimeOnFlag = sc.mwndAnimeOnFlag
	p.MwndAnimeOffFlag = sc.mwndAnimeOffFlag
	p.MwndDispOffFlag = h.hideMessages
	p.MsgBackOff = sc.msgBackOff
	p.MsgBackDispOff = sc.msgBackDispOff
	p.FontBold = origClampI32(sc.fontBold)
	p.FontShadow = origClampI32(sc.fontShadow)
	p.CursorDispOff = sc.cursorDispOff
	p.CursorMoveByKeyDisable = sc.cursorMoveByKeyDisable
	p.KeyDisable = sc.keyDisable
	p.QuakeStopFlag = sc.quakeStopFlag
	p.EmoteMouthStopFlag = sc.emoteMouthStopFlag
	p.CgTableOff = h.forms.cgTableOff
	p.BgmfadeFlag = sc.bgmfadeFlag
	p.DontSetSavePoint = sc.dontSetSavePoint
	p.IgnoreRFlag = sc.ignoreRFlag
	p.WaitDisplayVsyncOffFlag = sc.vsyncWaitOffFlag
	p.TimeStopFlag = h.timeStop
	p.CounterTimeStopFlag = h.counterTimeStop
	p.FrameActionTimeStopFlag = sc.frameActionTimeStop
	p.StageTimeStopFlag = sc.stageTimeStop
	// 无 Go 状态的字段：优先保值，最后才用近似值（MsgBackSaveCntr 取
	// backlog 条目数——Rust 里该计数器也只在 POD 里往返、不自增）。
	if pres := origPODPreserved(h); pres != nil {
		p.MsgBackSaveCntr = pres.MsgBackSaveCntr
		p.MultiMsgMode = pres.MultiMsgMode
		if pres.HasCurReadFlag {
			p.CurReadFlagScnNo = pres.CurReadFlagScnNo
			p.CurReadFlagFlagNo = pres.CurReadFlagFlagNo
		}
	} else if h.forms != nil && h.forms.msgbk != nil {
		p.MsgBackSaveCntr = int32(h.forms.msgbk.cnt)
	}
	return p
}

func (s *Session) origApplyPOD(p format.OriginalLocalPOD) {
	h := s.host
	sc := &h.script
	if p.CurKoeNo >= 0 {
		h.sound.lastVoice = int64(p.CurKoeNo)
		h.sound.lastChara = int64(p.CurChrNo)
	}
	sc.cursorNo = int64(p.CursorNo)
	h.cfgSetInt(vm.ELM_SYSCOM_SET_SYSCOM_MENU_DISABLE, boolInt64(p.SyscomMenuDisable))
	sc.hideMwndDisable = p.HideMwndDisable
	sc.msgBackDisable = p.MsgBackDisable
	sc.shortcutDisable = p.ShortcutDisable
	h.skipDisabled = p.SkipDisable
	sc.ctrlDisable = p.CtrlDisable
	sc.notStopSkipByClick = p.NotStopSkipByClick
	sc.notSkipMsgByClick = p.NotSkipMsgByClick
	h.skipUnread = p.SkipUnreadMessage
	h.auto.forced = p.AutoModeFlag
	h.auto.perCharMS = int64(p.AutoModeMojiWait)
	h.auto.minWaitMS = int64(p.AutoModeMinWait)
	h.auto.characters = int64(p.AutoModeMojiCnt)
	sc.mouseCursorHideOnoff = int64(p.MouseCursorHideOnoff)
	sc.mouseCursorHideTime = int64(p.MouseCursorHideTime)
	// MsgBackSaveCntr / MultiMsgMode / CurReadFlag*：Go 无对应字段，保值待写回。
	{
		pres := origPODPreserveEnsure(h)
		pres.MsgBackSaveCntr = p.MsgBackSaveCntr
		pres.MultiMsgMode = p.MultiMsgMode
		pres.CurReadFlagScnNo = p.CurReadFlagScnNo
		pres.CurReadFlagFlagNo = p.CurReadFlagFlagNo
		pres.HasCurReadFlag = true
	}
	sc.msgSpeed = int64(p.MsgSpeed)
	sc.msgNowait = p.MsgNowait
	sc.asyncMsgMode = p.AsyncMsgMode
	sc.asyncMsgModeOnce = p.AsyncMsgModeOnce
	sc.koeDontStopOnFlag = p.KoeDontStopOnFlag
	sc.koeDontStopOffFlag = p.KoeDontStopOffFlag
	h.forms.mwndBtnDisableAll = p.MwndBtnDisableAll
	h.forms.mwndBtnTouchDisable = p.MwndBtnTouchDisable
	if s.stage != nil {
		s.stage.SetMwndBtnDisableAll(p.MwndBtnDisableAll)
	}
	sc.mwndAnimeOnFlag = p.MwndAnimeOnFlag
	sc.mwndAnimeOffFlag = p.MwndAnimeOffFlag
	h.hideMessages = p.MwndDispOffFlag
	h.cfgSetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0)
	h.syncMwndVisibility()
	sc.msgBackOff = p.MsgBackOff
	sc.msgBackDispOff = p.MsgBackDispOff
	sc.fontBold = int64(p.FontBold)
	sc.fontShadow = int64(p.FontShadow)
	sc.cursorDispOff = p.CursorDispOff
	sc.cursorMoveByKeyDisable = p.CursorMoveByKeyDisable
	sc.keyDisable = p.KeyDisable
	sc.quakeStopFlag = p.QuakeStopFlag
	sc.emoteMouthStopFlag = p.EmoteMouthStopFlag
	h.forms.cgTableOff = p.CgTableOff
	sc.bgmfadeFlag = p.BgmfadeFlag
	sc.dontSetSavePoint = p.DontSetSavePoint
	sc.ignoreRFlag = p.IgnoreRFlag
	sc.vsyncWaitOffFlag = p.WaitDisplayVsyncOffFlag
	h.timeStop = p.TimeStopFlag
	h.counterTimeStop = p.CounterTimeStopFlag
	sc.frameActionTimeStop = p.FrameActionTimeStopFlag
	sc.stageTimeStop = p.StageTimeStopFlag
}

// --- 构建本地状态 --------------------------------------------------------------

func (s *Session) mwndBtnCount() int {
	if s.gameexe != nil {
		for _, k := range []string{"#WAKU.BTN.CNT", "WAKU.BTN.CNT"} {
			if n, ok := s.gameexe.GetI64(k); ok {
				return int(min(max(n, 0), 256))
			}
		}
	}
	return 8
}

func (s *Session) buildOriginalLocalState() *format.OriginalLocalState {
	h := s.host
	st := &format.OriginalLocalState{Layout: format.LayoutCurrent}
	if s.vm == nil || h == nil {
		return st
	}
	h.ensureForms()
	vmState := s.vm.SnapshotState()
	st.SceneName = vmState.SceneName
	st.LineNo = vmState.LineNo
	st.PC = origClampI32(int64(vmState.PC))
	st.ProcFirst = format.OriginalProcRecord{ProcType: 1}
	st.CurMwnd = append([]int32(nil), h.forms.curMwndElm...)
	if h.forms.curSelMwndNo >= 0 {
		st.CurSelMwnd = frontMwndElement(h.forms.curSelMwndNo)
	}
	if h.forms.lastMwndNo >= 0 {
		st.LastMwnd = frontMwndElement(h.forms.lastMwndNo)
	}
	st.SaveTitle = h.sceneTitle
	st.SaveFullMessage = s.text
	btnCount := s.mwndBtnCount()
	st.MwndBtnDisabled = make([]bool, btnCount)
	for i := range st.MwndBtnDisabled {
		st.MwndBtnDisabled[i] = h.forms.mwndBtnDisabled[int32(i)]
	}
	st.FontName = h.script.fontName
	st.POD = s.origPODToFormat()
	st.IntStack = append([]int32(nil), vmState.IntStack...)
	st.StrStack = append([]string(nil), vmState.StrStack...)
	for _, p := range vmState.ElementPoints {
		st.ElementPoints = append(st.ElementPoints, origClampI32(int64(p)))
	}
	st.LocalRealTime = origClampI32(h.mouseCursorElapsed(time.Now()))
	// 暂未绑定到运行时的本地时钟和 H/I/J 保留读入的原值。
	if pres := origPODPreserved(h); pres != nil {
		st.LocalGameTime = pres.LocalGameTime
		st.LocalWipeTime = pres.LocalWipeTime
		st.FlagH = append([]int32(nil), pres.FlagH...)
		st.FlagI = append([]int32(nil), pres.FlagI...)
		st.FlagJ = append([]int32(nil), pres.FlagJ...)
	}
	st.SyscomMenu = h.origSyscomMenuToFormat()
	{
		fogX := format.DefaultRawEvent(0)
		if h.forms.fogXEv != nil {
			fogX = origRawFromState(h.forms.fogXEv)
		}
		fs := h.fogScalars()
		// Rust 存档写 `near as i32` / `far as i32`（f32 → 饱和截断）。
		st.Fog = format.OriginalFog{Name: h.forms.fogName, XEvent: fogX,
			Near: origClampI32(int64(fs.near)), Far: origClampI32(int64(fs.far))}
	}
	flagCnt, _ := h.flagCountInfo(false)
	intList := func(form int32) []int32 {
		return origPadInts(h.forms.intLists[uint32(form)], flagCnt)
	}
	st.FlagA = intList(vm.ELM_GLOBAL_A)
	st.FlagB = intList(vm.ELM_GLOBAL_B)
	st.FlagC = intList(vm.ELM_GLOBAL_C)
	st.FlagD = intList(vm.ELM_GLOBAL_D)
	st.FlagE = intList(vm.ELM_GLOBAL_E)
	st.FlagF = intList(vm.ELM_GLOBAL_F)
	st.FlagX = intList(vm.ELM_GLOBAL_X)
	st.StrS = origPadStrs(h.forms.strLists[uint32(vm.ELM_GLOBAL_S)], flagCnt)
	st.NamaeLocal = origPadStrs(h.forms.strLists[uint32(vm.ELM_GLOBAL_NAMAE_LOCAL)], 26+26*26)

	// 用户属性：共享（INC）部分逐条写 idx 0..shared-1，缺省用声明默认值；
	// 场景部分先写其它场景（按场景号升序），当前场景放最后（Rust 同序）。
	shared := 0
	if s.sceneSrc != nil {
		shared = s.sceneSrc.IncPropCount()
	}
	for idx := 0; idx < shared; idx++ {
		var cell vm.UserPropCell
		if c, ok := vmState.UserProps[uint16(idx)]; ok {
			cell = c
		} else {
			form, size := int32(vm.FM_LIST), 0
			if s.sceneSrc != nil {
				if f, sz, ok := s.sceneSrc.IncProp(idx); ok {
					form, size = f, int(sz)
				}
			}
			cell = origDefaultUserPropCell(idx, form, size)
		}
		prop := origPropCellToFormat(cell)
		prop.PropID = int32(idx)
		st.IncProps = append(st.IncProps, prop)
	}
	sceneListFor := func(cells map[uint16]vm.UserPropCell, name string) format.OriginalScenePropList {
		maxIdx := -1
		for id := range cells {
			if int(id) >= shared && int(id)-shared > maxIdx {
				maxIdx = int(id) - shared
			}
		}
		out := format.OriginalScenePropList{SceneName: name}
		for idx := 0; idx <= maxIdx; idx++ {
			absID := shared + idx
			var cell vm.UserPropCell
			if c, ok := cells[uint16(absID)]; ok {
				cell = c
			} else {
				cell = origDefaultUserPropCell(absID, vm.FM_LIST, 0)
			}
			prop := origPropCellToFormat(cell)
			prop.PropID = int32(idx)
			out.Props = append(out.Props, prop)
		}
		return out
	}
	{
		nos := make([]int, 0, len(vmState.SceneUserProps))
		for no := range vmState.SceneUserProps {
			nos = append(nos, no)
		}
		sort.Ints(nos)
		for _, no := range nos {
			name := ""
			if s.pck != nil {
				name = s.pck.SceneNameByNo(no)
			}
			if name == "" {
				continue
			}
			lst := sceneListFor(vmState.SceneUserProps[no], name)
			if len(lst.Props) > 0 {
				st.SceneProps = append(st.SceneProps, lst)
			}
		}
		cur := sceneListFor(vmState.UserProps, vmState.SceneName)
		if len(cur.Props) > 0 {
			st.SceneProps = append(st.SceneProps, cur)
		}
	}

	for _, c := range h.counters {
		st.Counters = append(st.Counters, origCounterFromSession(c))
	}
	// 帧动作：只写第一个表单（Rust values().next()），Go 取最小键确定性化。
	{
		var ids []uint32
		for id := range h.forms.frameActions {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		if len(ids) > 0 {
			st.FrameAction = origFrameActionToFormat(h.forms.frameActions[ids[0]])
		}
		var lids []uint32
		for id := range h.forms.frameActionLists {
			lids = append(lids, id)
		}
		sort.Slice(lids, func(i, j int) bool { return lids[i] < lids[j] })
		if len(lids) > 0 {
			for _, reg := range h.forms.frameActionLists[lids[0]] {
				st.FrameActionCh = append(st.FrameActionCh, origFrameActionToFormat(reg))
			}
		}
	}
	st.G00BufNames = append([]string(nil), h.forms.g00bufs...)
	for _, m := range h.forms.masks {
		if m == nil {
			st.Masks = append(st.Masks, format.OriginalMask{XEvent: format.DefaultRawEvent(0), YEvent: format.DefaultRawEvent(0)})
			continue
		}
		name := ""
		if m.hasName {
			name = m.name
		}
		st.Masks = append(st.Masks, format.OriginalMask{
			XEvent: origRawFromState(m.xEv), YEvent: origRawFromState(m.yEv), Name: name,
		})
	}

	// 舞台（BACK/FRONT）。
	var snap stage.Snapshot
	if s.stage != nil {
		snap = s.stage.Snapshot()
	}
	st.Stages[0] = s.origStageToFormat(snap, 0)
	st.Stages[1] = s.origStageToFormat(snap, 1)
	s.origWriteMwndText(st)

	// 屏幕效果/震屏/抖动。
	{
		for _, e := range h.forms.effects {
			if e == nil {
				st.Screen.Effects = append(st.Screen.Effects, origDefaultEffect())
				continue
			}
			fe := format.OriginalEffect{
				BeginOrder: e.beginOrder, EndOrder: e.endOrder,
				BeginLayer: e.beginLayer, EndLayer: e.endLayer,
				WipeCopy: e.wipeCopy, WipeErase: e.wipeErase,
			}
			ptrs := origEffectPtrs(&fe)
			for i, op := range origEffectOps {
				if ev, ok := e.events[op]; ok && ev != nil {
					*ptrs[i] = origRawFromState(ev)
				} else {
					*ptrs[i] = format.DefaultRawEvent(0)
				}
			}
			st.Screen.Effects = append(st.Screen.Effects, fe)
		}
		st.Screen.ShakeNo = int32(h.forms.shakeNo)
		st.Screen.ShakeCurTime = h.forms.shakeCurTime
		st.Screen.ShakeCurX = h.forms.shakeCurX
		st.Screen.ShakeCurY = h.forms.shakeCurY
		for _, q := range h.forms.quakes {
			if q == nil {
				st.Screen.Quakes = append(st.Screen.Quakes, format.OriginalQuake{Type: -1})
				continue
			}
			st.Screen.Quakes = append(st.Screen.Quakes, format.OriginalQuake{
				Type: q.quakeType, Vec: q.vec, Power: q.power, CurTime: q.curTime,
				TotalTime: q.totalTime, Ending: q.ending, EndCurTime: q.endCur,
				EndTotalTime: q.endTotal, Cnt: q.cnt, EndCnt: q.endCnt,
				CenterX: q.centerX, CenterY: q.centerY, BeginOrder: q.beginOrder, EndOrder: q.endOrder,
			})
		}
	}

	st.Sound = s.origSoundToFormat()
	// PCM 事件。
	if tbl := h.pcmEvents(); tbl != nil {
		for _, ev := range tbl.events {
			if ev == nil {
				st.PcmEvents = append(st.PcmEvents, format.OriginalPcmEvent{Type: pcmEventTypeNone})
				continue
			}
			pe := format.OriginalPcmEvent{Type: ev.eventType, PcmBufNo: ev.pcmBufNo, VolumeType: ev.volumeType, CharaNo: ev.charaNo, TimeType: ev.timeType, RealFlag: ev.realTime}
			for _, ln := range ev.lines {
				pe.Lines = append(pe.Lines, format.OriginalPcmEventLine{FileName: ln.file, MinTime: ln.minTime, MaxTime: ln.maxTime, Probability: ln.probability})
			}
			st.PcmEvents = append(st.PcmEvents, pe)
		}
	}
	for _, eb := range h.forms.editboxes {
		if eb == nil {
			st.Editboxes = append(st.Editboxes, format.OriginalEditBox{})
			continue
		}
		st.Editboxes = append(st.Editboxes, format.OriginalEditBox{
			Created: eb.created, RectX: eb.x, RectY: eb.y, RectW: eb.w, RectH: eb.h, MojiSize: eb.mojiSize,
		})
	}
	for _, f := range vmState.Frames {
		st.CallStack = append(st.CallStack, origCallFrameToFormat(f))
	}
	st.MsgBack = s.origMsgBackToFormat()
	// inner 快照与 selpoint 保值：InnerStreams 由 s.innerSaves 导出
	// （见 innersave.go），SelSave* 无 Go 状态、按读入保值带出。
	st.InnerStreams = s.innerStreamsForOriginal()
	if h.forms != nil {
		if v, ok := h.forms.extra["selSaveStock"]; ok {
			if b, ok := v.([]byte); ok {
				st.SelSaveStock = append([]byte(nil), b...)
			}
		}
		if v, ok := h.forms.extra["selSaveIDs"]; ok {
			if ids, ok := v.([][7]uint16); ok {
				st.SelSaveIDs = append([][7]uint16(nil), ids...)
			}
		}
	}
	return st
}

func (s *Session) origWriteMwndText(st *format.OriginalLocalState) {
	h := s.host
	mainStage, mainWindow := h.currentMwndStageIdx()
	for si := range st.Stages {
		for mi := range st.Stages[si].Mwnds {
			m := &st.Stages[si].Mwnds[mi]
			if len(m.Messages) == 0 {
				continue
			}
			msg := h.forms.mwndTexts[mwndTextKey(int32(si), int32(mi))]
			if msg == nil && (mainStage != int32(si) || mainWindow != int32(mi)) {
				continue
			}
			page := &m.Messages[0]
			page.MojiSize = max(1, s.stage.MwndTemplate(mi).MojiSize)
			page.MojiColor = h.forms.mwndRenderMojiIdx
			if msg == nil {
				page.MsgText = s.text
				page.Glyphs = origSynthGlyphs(s.text, page.MojiSize, page.MojiColor)
			} else {
				page.MsgText = msg.text
				page.Glyphs = h.origMessageGlyphs(page, msg)
			}
			page.DispMojiCnt = int32(len(page.Glyphs))
		}
	}
}

// The native wire stores a size and a palette index per glyph. A style
// change after an earlier glyph cannot be reconstructed from the page header.
func (h *hostBridge) origMessageGlyphs(page *format.OriginalMwndMessage, msg *mwndTextState) []format.OriginalGlyph {
	paletteIndex := func(argb uint32, fallback int32) int32 {
		if argb != 0 {
			for i, color := range h.forms.colorTable {
				if color == argb {
					return int32(i)
				}
			}
		}
		return fallback
	}
	var glyphs []format.OriginalGlyph
	var x, y int32
	style := mwndStyleSpan{}
	nextStyle := 0
	for offset, ch := range msg.text {
		for nextStyle < len(msg.styles) && msg.styles[nextStyle].start <= offset {
			style = msg.styles[nextStyle]
			nextStyle++
		}
		size := style.size
		if size == 0 {
			size = page.MojiSize
		}
		switch ch {
		case '\r':
			continue
		case '\n', '\a':
			x, y = 0, y+max(1, size+page.SpaceY)
			continue
		}
		glyphs = append(glyphs, format.OriginalGlyph{
			Code: ch, Size: size, MojiColorNo: paletteIndex(style.color, page.MojiColor),
			ShadowColorNo: paletteIndex(style.shadow, page.ShadowColor),
			FuchiColorNo:  paletteIndex(style.outline, page.FuchiColor),
			X: x, Y: y, Appeared: true,
		})
		x += max(1, size*int32(mwndRuneCols(ch))/2+page.SpaceX)
	}
	return glyphs
}

func (s *Session) origSoundToFormat() format.OriginalSound {
	h := s.host
	var snd format.OriginalSound
	snd.KoeVolume = origClampI32(h.sound.voiceVolume)
	snd.SeVolume = origClampI32(h.sound.seVolume)
	snd.PcmVolume = origClampI32(h.globalPCM().volume)
	snd.BgmVolume = origClampI32(h.sound.bgmVolume)
	snd.MovFileName = h.movie.path
	if h.sound.bgmState == bgmPlaying || h.sound.bgmState == bgmPaused || h.sound.bgmState == bgmFading {
		snd.BgmName = h.sound.bgmName
		snd.BgmLoop = h.sound.bgm.loop
		snd.BgmPause = h.sound.bgmState == bgmPaused
		// delay_time 在 Rust 中只是"是否恢复"的谓词量（恢复时从 0 播），
		// 这里写已播毫秒（至少 1）保证一次播放曲目也能被 Rust 恢复触发。
		ms := int64(0)
		if h.sound.bgm.sampleRate > 0 {
			ms = h.sound.elapsedSamples() * 1000 / h.sound.bgm.sampleRate
		}
		if ms < 1 {
			ms = 1
		}
		snd.BgmDelayTime = origClampI32(ms)
	}
	cnt := h.pcmchCount()
	tbl := h.pcmchStates()
	for ch := 0; ch < cnt; ch++ {
		rec := format.OriginalPcmch{Volume: 255}
		if cst := tbl.peek(ch); cst != nil {
			if cst.path != "" {
				rec.PcmName = filepath.Base(cst.path)
			}
			rec.Volume = origClampI32(cst.volume)
			rec.Loop = cst.loop
			rec.Ready = cst.paused
		}
		snd.Pcmch = append(snd.Pcmch, rec)
	}
	return snd
}

func (s *Session) origMsgBackToFormat() format.OriginalMsgBack {
	h := s.host
	mb := format.OriginalMsgBack{NewMsg: true}
	st := h.forms.msgbk
	if st == nil || st.cntMax <= 0 {
		return mb
	}
	for i := 0; i < st.cnt; i++ {
		e := st.history[(st.startPos+i)%st.cntMax]
		oe := format.OriginalMsgBackEntry{ScnNo: e.scnNo, LineNo: e.lineNo}
		oe.DispName, oe.OriginalName = e.name, e.originalName
		if oe.OriginalName == "" {
			oe.OriginalName = e.name
		}
		oe.SaveID, oe.SaveIDCheckFlag, oe.DebugMsg = e.saveID, e.saveAvailable, e.debugMessage
		oe.KoePlayNo = int32(e.nextVoice)
		for _, voice := range e.voices {
			oe.KoeNoList = append(oe.KoeNoList, origClampI32(voice.no))
			oe.ChrNoList = append(oe.ChrNoList, origClampI32(voice.chara))
		}
		switch e.kind {
		case 1:
			oe.PctFlag = true
			oe.MsgStr = e.file
			oe.PctPosX, oe.PctPosY = e.x, e.y
		default:
			oe.MsgStr = e.msg
		}
		mb.Entries = append(mb.Entries, oe)
	}
	if len(mb.Entries) > 0 {
		mb.LastPos = int32(len(mb.Entries) - 1)
	}
	mb.InsertPos = int32(len(mb.Entries))
	mb.NewMsg = st.newMsg
	return mb
}

// --- 应用原版本地状态 ------------------------------------------------------------

func (s *Session) applyOriginalLocalState(state *format.OriginalLocalState, switches [4]format.OriginalExtraSwitch, modes [4]format.OriginalExtraMode, header format.OriginalSlotHeader, env format.OriginalLocalSave, slot uint32, source *sceneSource, scenePath string) error {
	h := s.host
	if h == nil || s.vm == nil {
		return errNotOpen
	}
	if source == nil {
		return errNotOpen
	}
	sceneNo, err := source.validateSavedScene(env.AppendDir, state.SceneName, int(state.SceneNo), int(state.PC))
	if err != nil {
		return fmt.Errorf("siglus: original save slot %d: %w", slot, err)
	}
	// Build the stage using the saved append's assets before replacing the
	// VM and form state. Invalid stage indices leave the running game intact.
	snap, collected := s.origStageFromFormat(state.Stages)
	if s.stage != nil {
		if err := s.stage.RestoreWithAssetRoots(snap, time.Now(), s.assetRootsForAppend(env.AppendDir)); err != nil {
			return fmt.Errorf("siglus: restore stage from original slot %d: %w", slot, err)
		}
	}
	s.installAppendSceneLocked(source, scenePath, env.AppendDir, env.AppendName)
	h.ensureForms()
	shared := source.IncPropCount()
	userProps := make(map[uint16]vm.UserPropCell, len(state.IncProps))
	for idx, p := range state.IncProps {
		userProps[uint16(idx)] = origPropCellFromFormat(p)
	}
	sceneUserProps := make(map[int]map[uint16]vm.UserPropCell)
	for _, list := range state.SceneProps {
		no := s.pck.FindSceneNo(list.SceneName)
		if no < 0 {
			continue
		}
		for idx, p := range list.Props {
			absID := shared + idx
			if absID > 65535 {
				continue
			}
			cell := origPropCellFromFormat(p)
			if no == sceneNo {
				userProps[uint16(absID)] = cell
			} else {
				m := sceneUserProps[no]
				if m == nil {
					m = make(map[uint16]vm.UserPropCell)
					sceneUserProps[no] = m
				}
				m[uint16(absID)] = cell
			}
		}
	}
	frames := make([]vm.CallFrame, 0, len(state.CallStack))
	for _, f := range state.CallStack {
		frames = append(frames, origCallFrameFromFormat(f))
	}
	elems := make([]int, 0, len(state.ElementPoints))
	for _, p := range state.ElementPoints {
		elems = append(elems, int(p))
	}
	s.resetTransientAfterSlotLoad()
	s.vm.RestoreState(vm.VMState{
		SceneNo: sceneNo, SceneName: source.SceneNameByNo(sceneNo), PC: int(state.PC), LineNo: state.LineNo,
		IntStack: append([]int32(nil), state.IntStack...), StrStack: append([]string(nil), state.StrStack...),
		ElementPoints: elems, UserProps: userProps,
		Frames: frames, SceneUserProps: sceneUserProps, HasSceneUserProps: true,
		// HasGosubReturns=false：RestoreState 在 Frames 非空时按 Rust 清空 gosub 栈。
	})
	h.StackClear()
	h.clearMessageOnAdvance = false
	h.buttonWaits = nil
	h.waitKind = waitMessage
	h.counterWait = counterThreshold{}
	h.counterClock = time.Now()
	h.counters = make([]counter, 0, len(state.Counters))
	for _, c := range state.Counters {
		h.counters = append(h.counters, origSessionCounter(c))
	}

	// 声音（先恢复媒体面，再装回 PCMCH/影片名/音量）。
	{
		var bgmSaved *bgmSlot
		if state.Sound.BgmName != "" {
			bgmSaved = &bgmSlot{Name: state.Sound.BgmName, Volume: int64(state.Sound.BgmVolume), Loop: state.Sound.BgmLoop, Paused: state.Sound.BgmPause}
		}
		h.restoreSlotMedia(bgmSaved)
		h.sound.seVolume = int64(clampI64(int64(state.Sound.SeVolume), 0, 255))
		h.sound.voiceVolume = int64(clampI64(int64(state.Sound.KoeVolume), 0, 255))
		h.globalPCM().volume = int64(clampI64(int64(state.Sound.PcmVolume), 0, 255))
		for i, rec := range state.Sound.Pcmch {
			if rec.PcmName != "" {
				base := filepath.Base(strings.ReplaceAll(rec.PcmName, "\\", "/"))
				h.playPCMCHFile(i, base, rec.Loop, rec.Ready)
			}
			h.pcmchStates().at(i).volume = int64(clampI64(int64(rec.Volume), 0, 255))
		}
		h.movie.path = state.Sound.MovFileName
	}
	// PCM 事件表整体替换（LOOP/RANDOM 重启调度，ONESHOT 按 Rust 只留类型）。
	{
		tbl := &pcmEventTable{}
		for _, pe := range state.PcmEvents {
			ev := newPCMEventState()
			ev.eventType = pe.Type
			if pe.Type == pcmEventTypeLoop || pe.Type == pcmEventTypeRandom {
				ev.pcmBufNo = pe.PcmBufNo
				ev.volumeType = pe.VolumeType
				ev.charaNo = pe.CharaNo
				ev.timeType = pe.TimeType
				ev.realTime = pe.RealFlag
				for _, ln := range pe.Lines {
					ev.lines = append(ev.lines, pcmEventLine{file: ln.FileName, probability: ln.Probability, minTime: ln.MinTime, maxTime: ln.MaxTime})
				}
			}
			tbl.events = append(tbl.events, ev)
		}
		h.forms.extra["pcmEvents"] = tbl
	}
	h.applyOriginalLocalRuntime(state, collected)
	h.origApplyLocalExtra(switches, modes)
	// Inner 流装回 s.innerSaves 并同步存在性表（字节原样保留：INNER_LOAD
	// 时按原版 local 流解析恢复，写孪生时原样带出，见 innersave.go）。
	s.innerSaves = make(map[int32][]byte, len(state.InnerStreams))
	for i, stream := range state.InnerStreams {
		if len(stream) > 0 {
			s.innerSaves[int32(i)] = append([]byte(nil), stream...)
		}
	}
	s.syncInnerSaveMap()
	// SelSaveStock/SelSaveIDs 无 Go 状态：保值进 extra 待写回。
	if len(state.SelSaveStock) > 0 {
		h.forms.extra["selSaveStock"] = append([]byte(nil), state.SelSaveStock...)
	}
	if len(state.SelSaveIDs) > 0 {
		h.forms.extra["selSaveIDs"] = append([][7]uint16(nil), state.SelSaveIDs...)
	}
	// 头部 Flags 灌入 saveFlagStore（GET_SAVE_VALUE 用）。
	{
		cnt := s.configuredSlotCount("SAVE.CNT", 10)
		flags := append([]int32(nil), header.Flags[:]...)
		if int64(slot) >= cnt && int64(slot) < s.endSaveBase() {
			h.setSaveFlagStore(true, int64(slot)-cnt, flags)
		} else {
			h.setSaveFlagStore(false, int64(slot), flags)
		}
	}

	h.applyOriginalLocalText(state, header.Message, header.Title)
	//（含舞台资源查找顺序），此处不再单设。
	return nil
}

// Both slot loads and original inner streams restore these scene-local
// registries. The outer slot owns the save header and media restoration.
func (h *hostBridge) applyOriginalLocalRuntime(state *format.OriginalLocalState, collected []origCollectedEvent) {
	s := h.s
	h.clearOriginalSceneEvents()
	// 对象事件注册表整体替换（Rust 加载后动画事件以存档事件为准）。
	{
		reg := make(map[objectEventKey]*intEventState, len(collected))
		for _, ce := range collected {
			ev := origStateFromRaw(ce.raw)
			reg[objectEventKey{stage: ce.stage, obj: ce.obj, child: ce.child, op: ce.prop, slot: ce.slot}] = ev
			h.trackEvent(ev)
		}
		h.forms.extra["objectEvents"] = reg
	}
	// 屏幕。
	{
		h.forms.effects = h.forms.effects[:0]
		for _, fe := range state.Screen.Effects {
			e := newEffectState()
			e.beginOrder, e.endOrder = fe.BeginOrder, fe.EndOrder
			e.beginLayer, e.endLayer = fe.BeginLayer, fe.EndLayer
			e.wipeCopy, e.wipeErase = fe.WipeCopy, fe.WipeErase
			ptrs := origEffectPtrs((*format.OriginalEffect)(&fe))
			for i, op := range origEffectOps {
				ev := origStateFromRaw(*ptrs[i])
				e.events[op] = ev
				h.trackEvent(ev)
			}
			h.forms.effects = append(h.forms.effects, e)
		}
		h.forms.quakes = make([]*quakeState, 0, len(state.Screen.Quakes))
		for _, q := range state.Screen.Quakes {
			h.forms.quakes = append(h.forms.quakes, &quakeState{
				quakeType: q.Type, vec: q.Vec, power: q.Power, curTime: q.CurTime,
				totalTime: q.TotalTime, ending: q.Ending, endCur: q.EndCurTime, endTotal: q.EndTotalTime,
				cnt: q.Cnt, endCnt: q.EndCnt, centerX: q.CenterX, centerY: q.CenterY,
				beginOrder: q.BeginOrder, endOrder: q.EndOrder,
			})
		}
		h.forms.shakeNo = int64(state.Screen.ShakeNo)
		h.forms.shakeCurTime = state.Screen.ShakeCurTime
		h.forms.shakeCurX = state.Screen.ShakeCurX
		h.forms.shakeCurY = state.Screen.ShakeCurY
		if state.Screen.ShakeNo >= 0 {
			h.forms.shakeStart = time.Now()
			now := time.Now()
			h.forms.extra["shakeLast"] = &now
		}
	}
	// 帧动作（全局 + 通道；对象级按文件头说明丢弃并清残留）。
	{
		h.forms.frameActions = map[uint32]*frameActionReg{
			uint32(vm.ELM_GLOBAL_FRAME_ACTION): origFrameActionFromFormat(state.FrameAction, []int32{vm.ELM_GLOBAL_FRAME_ACTION}),
		}
		h.forms.frameActionLists = make(map[uint32][]*frameActionReg, 1)
		if len(state.FrameActionCh) > 0 {
			regs := make([]*frameActionReg, 0, len(state.FrameActionCh))
			for i, fa := range state.FrameActionCh {
				regs = append(regs, origFrameActionFromFormat(fa, []int32{vm.ELM_GLOBAL_FRAME_ACTION_CH, vm.ElmArray, int32(i)}))
			}
			h.forms.frameActionLists[uint32(vm.ELM_GLOBAL_FRAME_ACTION_CH)] = regs
		}
		h.forms.objectFrameActions = make(map[objectFrameActionKey]*frameActionReg)
		delete(h.forms.extra, "faPendingFinishes")
	}
	// 标志表。
	flagCnt, _ := h.flagCountInfo(false)
	setInts := func(form int32, vals []int32) { h.forms.intLists[uint32(form)] = origPadInts(vals, flagCnt) }
	setInts(vm.ELM_GLOBAL_A, state.FlagA)
	setInts(vm.ELM_GLOBAL_B, state.FlagB)
	setInts(vm.ELM_GLOBAL_C, state.FlagC)
	setInts(vm.ELM_GLOBAL_D, state.FlagD)
	setInts(vm.ELM_GLOBAL_E, state.FlagE)
	setInts(vm.ELM_GLOBAL_F, state.FlagF)
	setInts(vm.ELM_GLOBAL_X, state.FlagX)
	h.forms.strLists[uint32(vm.ELM_GLOBAL_S)] = origPadStrs(state.StrS, flagCnt)
	h.forms.strLists[uint32(vm.ELM_GLOBAL_NAMAE_LOCAL)] = origPadStrs(state.NamaeLocal, 26+26*26)
	h.restoreMouseCursorTime(state.LocalRealTime)
	// Preserve the original values of H/I/J and the remaining local clocks.
	{
		pres := origPODPreserveEnsure(h)
		pres.FlagH = append([]int32(nil), state.FlagH...)
		pres.FlagI = append([]int32(nil), state.FlagI...)
		pres.FlagJ = append([]int32(nil), state.FlagJ...)
		pres.LocalGameTime = state.LocalGameTime
		pres.LocalWipeTime = state.LocalWipeTime
	}
	// 遮罩。
	{
		h.forms.masks = make([]*maskState, 0, len(state.Masks))
		for _, mi := range state.Masks {
			m := newMaskState()
			*m.xEv = *origStateFromRaw(mi.XEvent)
			*m.yEv = *origStateFromRaw(mi.YEvent)
			h.trackEvent(m.xEv)
			h.trackEvent(m.yEv)
			m.name = mi.Name
			m.hasName = mi.Name != ""
			h.forms.masks = append(h.forms.masks, m)
		}
	}
	// 编辑框（正文按 Rust 语义清空）。
	{
		h.forms.editboxes = make([]*editBoxState, 0, len(state.Editboxes))
		for _, eb := range state.Editboxes {
			nb := &editBoxState{
				created: eb.Created, visible: eb.Created,
				mojiSize: eb.MojiSize, x: eb.RectX, y: eb.RectY, w: eb.RectW, h: eb.RectH,
				actionFlag: editboxActionNotDecided,
			}
			h.forms.editboxes = append(h.forms.editboxes, nb)
		}
	}
	// G00BUF：按名字清单恢复（缺失文件保留名字，见 g00buf.go）。
	h.restoreG00Buffers(state.G00BufNames)
	// Fog。
	{
		h.forms.fogName = state.Fog.Name
		if h.forms.fogXEv == nil {
			h.forms.fogXEv = newIntEvent(0)
		}
		*h.forms.fogXEv = *origStateFromRaw(state.Fog.XEvent)
		h.trackEvent(h.forms.fogXEv)
		fs := h.fogScalars()
		fs.near = float32(state.Fog.Near)
		fs.far = float32(state.Fog.Far)
		// Rust 读档后按名字重载雾纹理（enabled=名字非空，纹理可缺失）。
		h.syncFogToStage()
	}
	// MWND 当前元素与按钮禁用。
	{
		h.forms.curMwndElm = append([]int32(nil), state.CurMwnd...)
		if stg, no, ok := mwndRefFromElement(state.CurMwnd); ok {
			h.forms.curMwndStage, h.forms.curMwndNo = int(stg), no
		}
		if stg, no, ok := mwndRefFromElement(state.CurSelMwnd); ok {
			h.forms.curSelMwndStage, h.forms.curSelMwndNo = int(stg), no
		}
		if _, no, ok := mwndRefFromElement(state.LastMwnd); ok {
			h.forms.lastMwndNo = no
		}
		h.forms.mwndBtnDisabled = make(map[int32]bool)
		for i, dis := range state.MwndBtnDisabled {
			if dis {
				h.forms.mwndBtnDisabled[int32(i)] = true
			}
			if s.stage != nil {
				s.stage.SetMwndBtnDisabled(int32(i), dis)
			}
		}
	}
	h.script.fontName = state.FontName
	s.origApplyPOD(state.POD)
	menu := state.SyscomMenu
	// Older Kizuna Current saves wrote an entirely empty menu table when
	// defaults were still implicit. An explicit feature disable leaves the
	// other feature records intact.
	if state.Layout == format.LayoutCurrent && state.ProcFirst.ProcType == 1 &&
		menu.Features == ([15]format.OriginalToggleFeature{}) {
		for i := range menu.Features {
			menu.Features[i] = format.OriginalToggleFeature{Exist: true, Enable: true}
		}
	}
	h.origApplySyscomMenu(menu)
	// selbtn（FRONT 的 btn_select）。
	{
		bs := state.Stages[1].BtnSelect
		st := h.selbtnState()
		st.templateNo = int64(bs.TemplateNo)
		st.items = st.items[:0]
		for _, c := range bs.Choices {
			st.items = append(st.items, selbtnItem{text: c.Text, itemType: int64(c.ItemType), color: int64(c.Color)})
		}
		st.cancelEnable = bs.CancelEnable
		st.captureFlag = bs.CaptureFlag
		st.selStartCallScn = bs.SelStartCallScn
		st.selStartCallZ = int64(bs.SelStartCallZNo)
		st.syncType = 0
		st.started = bs.ProcessingFlag0
		st.result = 0
	}
	// MsgBack。
	{
		mb := state.MsgBack
		capacity := max(256, len(mb.Entries))
		nst := &msgbkState{
			history: make([]msgbkEntry, capacity), cntMax: capacity,
			cnt: len(mb.Entries), newMsg: mb.NewMsg,
		}
		for i := range nst.history {
			nst.history[i].scnNo, nst.history[i].lineNo = -1, -1
		}
		for i, e := range mb.Entries {
			ent := msgbkEntry{
				scnNo: e.ScnNo, lineNo: e.LineNo, name: e.DispName, nextVoice: max(0, int(e.KoePlayNo)),
				originalName: e.OriginalName, debugMessage: e.DebugMsg, saveID: e.SaveID, saveAvailable: e.SaveIDCheckFlag,
			}
			for j, no := range e.KoeNoList {
				chara := int64(-1)
				if j < len(e.ChrNoList) {
					chara = int64(e.ChrNoList[j])
				}
				ent.voices = append(ent.voices, msgbkVoice{int64(no), chara})
			}
			switch {
			case e.PctFlag:
				ent.kind = 1
				ent.file = e.MsgStr
				ent.x, ent.y = e.PctPosX, e.PctPosY
				ent.scnNo, ent.lineNo = -1, -1
			default:
				ent.kind = 2
				ent.msg = e.MsgStr
			}
			nst.history[i] = ent
		}
		if capacity > 0 {
			nst.startPos = int(modI64(int64(mb.StartPos), int64(capacity)))
			nst.insertPos = int(modI64(int64(mb.InsertPos), int64(capacity)))
			nst.lastPos = int(modI64(int64(mb.LastPos), int64(capacity)))
		}
		h.forms.msgbk = nst
	}
}

func (h *hostBridge) clearOriginalSceneEvents() {
	f := h.forms
	old := make(map[*intEventState]bool)
	if events, ok := f.extra["objectEvents"].(map[objectEventKey]*intEventState); ok {
		for _, ev := range events {
			old[ev] = true
		}
	}
	for _, effect := range f.effects {
		if effect != nil {
			for _, ev := range effect.events {
				old[ev] = true
			}
		}
	}
	for _, mask := range f.masks {
		if mask != nil {
			old[mask.xEv], old[mask.yEv] = true, true
			for _, ev := range mask.scriptEvents {
				old[ev] = true
			}
		}
	}
	f.events = slices.DeleteFunc(f.events, func(ev *intEventState) bool {
		return old[ev]
	})
	f.lastEventTick = time.Now()
	for _, key := range [...]string{"faLastTime", "quakeLast", "shakeLast"} {
		delete(f.extra, key)
	}
}

func (h *hostBridge) applyOriginalLocalText(state *format.OriginalLocalState, fallbackMessage, fallbackTitle string) {
	s := h.s
	clear(h.forms.mwndTexts)

	for si, sceneStage := range state.Stages {
		for mi, mw := range sceneStage.Mwnds {
			h.restoreOriginalMwndText(h.mwndTextStateFor(int32(si), int32(mi)), mw)
		}
	}
	stg, no := h.currentMwndStageIdx()
	message := h.currentMwndText()
	if message.text == "" {
		message.text = fallbackMessage
		message.revealAll()
	}
	h.messageVisible = message.text != ""
	if stg >= 0 && int(stg) < len(state.Stages) && no >= 0 && int(no) < len(state.Stages[stg].Mwnds) {
		h.messageVisible = state.Stages[stg].Mwnds[no].WindowAppear
	}
	h.waitMwnd = message
	h.auto.waitStarted = time.Now()
	h.auto.characters = int64(textRuneCount(message.text))
	s.text, s.speaker = message.text, message.name
	h.sceneTitle = state.SaveTitle
	if h.sceneTitle == "" {
		h.sceneTitle = fallbackTitle
	}
	h.syncMwndVisibility()
	h.textRev++
}

func modI64(v, m int64) int64 {
	if m <= 0 {
		return 0
	}
	r := v % m
	if r < 0 {
		r += m
	}
	return r
}

// --- 原版槽位加载 ---------------------------------------------------------------

func (s *Session) loadOriginalSlot(slot uint32) error {
	path := s.twinPath(int32(slot), "sav")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return errSlotNotFound
		}
		return err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	header, env, err := format.ReadOriginalLocalSave(f, stat.Size())
	if err != nil {
		return fmt.Errorf("siglus: original save slot %d is corrupt: %w", slot, err)
	}
	source, scenePath, err := s.sceneSourceForAppendLocked(env.AppendDir)
	if err != nil {
		return fmt.Errorf("siglus: original save slot %d: %w", slot, err)
	}
	btnCount := s.mwndBtnCount()
	if _, err := format.DetectLocalLayout(header.HeaderSize(), env.Local, btnCount); err != nil {
		return fmt.Errorf("siglus: original save slot %d: %w", slot, err)
	}
	opts := format.OriginalLocalOptions{
		BtnCount: btnCount, HeaderSize: header.HeaderSize(),
		ObjectSlotSaved: s.nativeObjectSlotSavedFunc(),
		// Indexed/Short 世代只存场景号；用存档所属的包把场景号转回名字，供
		// SceneProps/CallFrame 的按名查找使用（与原版 indexed_scene_name 同源）。
		SceneNameByNo: func(no int32) (string, bool) {
			name := source.SceneNameByNo(int(no))
			return name, name != ""
		},
	}
	state, err := format.ReadOriginalLocalStream(env.Local, opts)
	if err != nil {
		return fmt.Errorf("siglus: original save slot %d: %w", slot, err)
	}
	switches, modes, err := format.ReadOriginalLocalExStream(env.Extra)
	if err != nil {
		return fmt.Errorf("siglus: original save slot %d extra stream: %w", slot, err)
	}
	return s.applyOriginalLocalState(state, switches, modes, header, env, slot, source, scenePath)
}

// nativeObjectSlotSavedFunc 按 Gameexe 的 OBJECT.n.USE/SAVE 生成 Legacy
// 对象槽位落流谓词（Rust native_object_slot_saved 同义）。
func (s *Session) nativeObjectSlotSavedFunc() func(slot int) bool {
	if s.gameexe == nil {
		return nil
	}
	use := make(map[int]bool)
	save := make(map[int]bool)
	for i := range s.gameexe.Entries {
		e := &s.gameexe.Entries[i]
		if len(e.KeyParts) != 3 || e.KeyParts[0] != "OBJECT" {
			continue
		}
		field := e.KeyParts[2]
		if field != "USE" && field != "SAVE" {
			continue
		}
		startS, endS := e.KeyParts[1], e.KeyParts[1]
		if a, b, ok := strings.Cut(e.KeyParts[1], "-"); ok {
			startS, endS = a, b
		}
		start, err1 := strconv.Atoi(strings.TrimSpace(startS))
		end, err2 := strconv.Atoi(strings.TrimSpace(endS))
		if err1 != nil || err2 != nil || end < start || end-start > 100000 {
			continue
		}
		if len(e.ValueItems) == 0 {
			continue
		}
		v, err := strconv.Atoi(strings.TrimSpace(trimQuotes(e.ValueItems[0])))
		if err != nil {
			continue
		}
		for slot := start; slot <= end; slot++ {
			if field == "USE" {
				use[slot] = v != 0
			} else {
				save[slot] = v != 0
			}
		}
	}
	if len(use) == 0 && len(save) == 0 {
		return nil
	}
	return func(slot int) bool {
		u, uok := use[slot]
		sv, sok := save[slot]
		return (!uok || u) && (!sok || sv)
	}
}

// writeOriginalSlot uses the captured local streams for a story savepoint.
func (s *Session) writeOriginalSlot(slot uint32, title string, snap *localSaveSnapshot) error {
	h := s.host
	h.ensureForms()
	now := time.Now()
	header := format.OriginalSlotHeader{
		Year: int32(now.Year()), Month: int32(now.Month()), Day: int32(now.Day()),
		Weekday: int32(now.Weekday()), Hour: int32(now.Hour()), Minute: int32(now.Minute()),
		Second: int32(now.Second()), MS: int32(now.Nanosecond() / 1e6),
		Title: title, Message: s.text, FullMessage: s.text,
		AppendDir: s.appendDir, AppendName: s.appendName,
		Comment: h.saveCommentMap()[slot],
	}
	var local, extra []byte
	flags := h.forms.intLists[uint32(vm.ELM_GLOBAL_F)]
	if snap != nil {
		local, extra = snap.localStream, snap.localExStream
		header.Message, header.FullMessage = snap.saveMsg, snap.saveFullMsg
		header.AppendDir, header.AppendName = snap.appendDir, snap.appendName
		flags = snap.forms.intLists[uint32(vm.ELM_GLOBAL_F)]
	}
	if header.FullMessage == "" {
		header.FullMessage = header.Message
	}
	copy(header.Flags[:], flags)
	if len(local) == 0 {
		local = format.BuildOriginalLocalStream(s.buildOriginalLocalState())
	}
	if len(extra) == 0 {
		switches, modes := h.origLocalExtra()
		extra = format.BuildOriginalLocalExStream(switches, modes)
	}
	if err := core.AtomicWrite(s.twinPath(int32(slot), "sav"), format.WriteOriginalSlotFile(header, local, extra)); err != nil {
		return fmt.Errorf("siglus: save slot %d: %w", slot, err)
	}
	s.captureSaveThumb(int32(slot))
	return nil
}
