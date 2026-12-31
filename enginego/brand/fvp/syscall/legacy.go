// legacy.rs 的旧物逐项归类（原版同为 Rust 实现，非空桩——已全部读原文定性）：
//
//	真实状态型（本包 World 镜像实现）：
//	  ChrAdd/ChrGetRGB/ChrGetVol      —— 角色表（上限 32），RGB 抄 ColorManager 条目
//	  ConfigDisplay/ConfigEtc/ConfigSound/ConfigSet —— 配置暂存表（9+3+5）+ 一次性应用到音量
//	  SaveName                        —— 存档标题二元组（同时写 SaveTitle/SceneTitle）
//	  SoundPan                       —— SE 声像（-100..100 → 0..1）
//	  TextDataSet/TextDataGet/TextHistory/TextHyphenation —— 旧文本历史表（启用后 TextPrint 喂数，上限 100）
//	  PrimSetClip                    —— 重置 UV/WH 为全屏（无独立 clip 矩形时等价实现）
//	  QuickState                     —— 快速槽存在判定（0..3，经 SlotMeta）
//	请求型（只登记，session 帧边界执行）：
//	  LoadFile/SaveFile  —— HostAction + SaveLoadMenuVisible + break（原版开原生存读菜单，Go 侧宿主 UI）
//	  LoadQuick/SaveQuick —— 即 Load/SaveWrite（slot 0..3，Nil→0）
//	  QuickCopy          —— PendingCopy（0..3）
//	空实现型（原版就是 Nil 返回，照抄 + 注释原因）：
//	  LoadTitle/SaveTitle —— 原版标题状态缓存 Go 侧不存在，禁止误开存读 UI，Nil
//	  SaveLoadMenu       —— 只切旧原生菜单外壳，Nil
//	  MoviePlay          —— 不是空桩，是 movie_play 别名（见 movie.go）
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// --- Chr*（角色语音颜色/音量表） ---

// ChrAdd(name, colorSlot∈[0,255], volume∈[0,100], voicePrefix)：字符串/整型校验照 Rust；
// 表满 32 不再追加。颜色在加入时快照（ChrGetRGB 读的正是快照，而非实时条目）。
func ChrAdd(w *World, args []script.Value) script.Value {
	name, ok1 := argAt(args, 0).AsString()
	slot, ok2 := argInt(args, 1)
	vol, ok3 := argInt(args, 2)
	prefix, ok4 := argAt(args, 3).AsString()
	if !ok1 || !ok2 || !ok3 || !ok4 || slot < 0 || slot > 255 || vol < 0 || vol > 100 {
		return script.NilValue()
	}
	entry := chrEntry{Name: name, ColorSlot: uint8(slot), Volume: vol, VoicePrefix: normalizePrefix(prefix)}
	if w.Colors != nil {
		c := w.Colors.Entry(uint8(slot))
		if c != nil {
			entry.RGBA = [4]uint8{c.R, c.G, c.B, c.A}
		}
	}
	if len(w.ChrTable) < 32 {
		w.ChrTable = append(w.ChrTable, entry)
	}
	return script.NilValue()
}

func normalizePrefix(p string) string {
	if p == "" {
		return ""
	}
	out := ""
	for _, r := range p {
		if r == '\\' {
			out += "/"
		} else {
			out += string(r)
		}
	}
	if len(out) == 0 || out[len(out)-1] != '/' {
		out += "/"
	}
	return out
}

// ChrGetRGB(index, dstSlot)：把快照 RGBA 写入 ColorManager 的 dstSlot 条目。
func ChrGetRGB(w *World, args []script.Value) script.Value {
	index, ok1 := argInt(args, 0)
	dst, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || index < 0 || dst < 0 || dst > 255 || w.Colors == nil {
		return script.NilValue()
	}
	if int(index) >= len(w.ChrTable) {
		return script.NilValue()
	}
	e := w.ChrTable[index]
	c := w.Colors.Entry(uint8(dst))
	if c == nil {
		return script.NilValue()
	}
	c.R, c.G, c.B, c.A = e.RGBA[0], e.RGBA[1], e.RGBA[2], e.RGBA[3]
	return script.NilValue()
}

// ChrGetVol(index) → Int 音量；越界 Nil。
func ChrGetVol(w *World, args []script.Value) script.Value {
	index, ok := argInt(args, 0)
	if !ok || index < 0 || int(index) >= len(w.ChrTable) {
		return script.NilValue()
	}
	return script.IntValue(w.ChrTable[index].Volume)
}

// --- Config*（AngelWish 配置桥） ---

func sanitizeRange(v int32, ok bool, lo, hi int32) int32 {
	if ok && v >= lo && v <= hi {
		return v
	}
	return 0
}

// ConfigDisplay(v0..v8)：槽 0,1∈[0,10]、2,4∈[0,1]、3∈[0,3]、5..8∈[0,255]，其余归 0。
func ConfigDisplay(w *World, args []script.Value) script.Value {
	ranges := [9][2]int32{{0, 10}, {0, 10}, {0, 1}, {0, 3}, {0, 1}, {0, 255}, {0, 255}, {0, 255}, {0, 255}}
	for i := 0; i < 9; i++ {
		v, ok := argInt(args, i)
		w.ConfigDisplayVals[i] = sanitizeRange(v, ok, ranges[i][0], ranges[i][1])
	}
	return script.NilValue()
}

// ConfigEtc(v0..v2)：三槽皆布尔 0/1。
func ConfigEtc(w *World, args []script.Value) script.Value {
	for i := 0; i < 3; i++ {
		v, ok := argInt(args, i)
		w.ConfigEtcVals[i] = sanitizeRange(v, ok, 0, 1)
	}
	return script.NilValue()
}

// ConfigSound(v0..v4)：五类音量 0..100。
func ConfigSound(w *World, args []script.Value) script.Value {
	for i := 0; i < 5; i++ {
		v, ok := argInt(args, i)
		w.ConfigSoundVals[i] = sanitizeRange(v, ok, 0, 100)
	}
	return script.NilValue()
}

// ConfigSet()：一次性（configured 后直接 Nil）；把 ConfigSound 9..13 号类型音量双路
// 下发——记 TypeVolumes 并排类型音量命令（session 转发）。第二路 BGM/SE 之分在 Go 侧
// 同一命令承载（core 事件无双写语义，见 session platform 注释）。
func ConfigSet(w *World, args []script.Value) script.Value {
	if w.ConfigApplied {
		return script.NilValue()
	}
	w.ConfigApplied = true
	if w.TypeVolumes == nil {
		w.TypeVolumes = make(map[int32]int32)
	}
	for kind := int32(0); kind < 5; kind++ {
		vol := clamp32(w.ConfigSoundVals[kind], 0, 100)
		w.TypeVolumes[kind] = vol
		w.Audio = append(w.Audio, AudioCmd{
			Kind: "volume", Channel: typeVolKey, Type: kind,
			Volume: float64(vol) / 100.0, Serial: w.nextAudioSerial(),
		})
	}
	return script.NilValue()
}

// --- 存读菜单/标题（请求型与空实现型，归类见文件头） ---

// LoadFile()：登记 LoadFile 宿主请求并 break 一帧（真实槽位由宿主存读 UI 选定后调 session.Load）。
func LoadFile(w *World, _ []script.Value) script.Value {
	w.SaveLoadMenuVisible = true
	w.SetHostAction("loadFile")
	w.breakAll()
	return script.NilValue()
}

// SaveFile()：先准备快照（SavePrepared）再登记 SaveFile 宿主请求并 break（槽位由宿主 Save 选定）。
func SaveFile(w *World, _ []script.Value) script.Value {
	w.SavePrepared = true
	w.SaveLoadMenuVisible = true
	w.SetHostAction("saveFile")
	w.breakAll()
	return script.NilValue()
}

// LoadTitle()/SaveTitle()：原版标题快照缓存，Go 侧不存在，空操作 Nil（禁止误开存读菜单，照 Rust 注释）。
func LoadTitle(w *World, _ []script.Value) script.Value { return script.NilValue() }
func SaveTitle(w *World, _ []script.Value) script.Value { return script.NilValue() }

// SaveLoadMenu(flag)：原版只切外壳可见性，Go 侧无外壳，Nil（参数忽略）。
func SaveLoadMenu(w *World, _ []script.Value) script.Value { return script.NilValue() }

// SaveName(left, right)：左→存档标题、右→场景标题（非字符串分量跳过）；同时进 SaveData 镜像。
func SaveName(w *World, args []script.Value) script.Value {
	if s, ok := argAt(args, 0).AsString(); ok {
		w.LegacySaveNameLeft = s
		w.SaveTitle = s
		w.SaveData[0] = argAt(args, 0)
	}
	if s, ok := argAt(args, 1).AsString(); ok {
		w.LegacySaveNameRight = s
		w.SaveSceneTitle = s
		w.SaveData[1] = argAt(args, 1)
	}
	return script.NilValue()
}

// --- 快速槽（0..3，Nil→0） ---

func quickSlot(args []script.Value, i int) (int32, bool) {
	if argIsNil(args, i) {
		return 0, true
	}
	v, ok := argInt(args, i)
	if !ok || v < 0 || v >= 4 {
		return 0, false
	}
	return v, true
}

// LoadQuick(slot?) → 同 Load(slot)。
func LoadQuick(w *World, args []script.Value) script.Value {
	slot, ok := quickSlot(args, 0)
	if !ok {
		return script.NilValue()
	}
	return Load(w, []script.Value{script.IntValue(slot)})
}

// SaveQuick(slot?) → 同 SaveWrite(slot)。
func SaveQuick(w *World, args []script.Value) script.Value {
	slot, ok := quickSlot(args, 0)
	if !ok {
		return script.NilValue()
	}
	return SaveWrite(w, []script.Value{script.IntValue(slot)})
}

// QuickState(slot?) → 槽存在 True 否则 Nil。
func QuickState(w *World, args []script.Value) script.Value {
	slot, ok := quickSlot(args, 0)
	if !ok {
		return script.NilValue()
	}
	return trueOrNil(w.slotMetaOf(slot).Exists)
}

// QuickCopy(src, dst)：两槽∈[0,4) 且不等才登记拷贝。
func QuickCopy(w *World, args []script.Value) script.Value {
	src, ok1 := argInt(args, 0)
	dst, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || src < 0 || src >= 4 || dst < 0 || dst >= 4 || src == dst {
		return script.NilValue()
	}
	w.PendingCopy = append(w.PendingCopy, [2]uint32{uint32(src), uint32(dst)})
	return script.NilValue()
}

// --- SoundPan / PrimSetClip ---

// SoundPan(channel∈[0,32), pan∈[-100,100])：Rust 立即 se_player.set_panning（归一 0..1）。
// 声像可在文件加载前设置。播放时重用该值，在播时独立更新左右声道。
func SoundPan(w *World, args []script.Value) script.Value {
	ch, ok1 := argInt(args, 0)
	pan, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || ch < 0 || ch >= 32 || pan < -100 || pan > 100 {
		return script.NilValue()
	}
	t := w.trackOf(ch, false)
	t.Pan = (float64(pan) + 100.0) / 200.0
	t.HasPan = true
	if t.Playing {
		w.Audio = append(w.Audio, AudioCmd{
			Kind: "pan", Channel: ch, Serial: t.Serial, Pan: t.Pan,
		})
	}
	return script.NilValue()
}

// PrimSetClip(primID∈[1,1023])：把 prim 的 UV/WH 重置为全屏（原版重置 clip 矩形，
// Go prim 无独立 clip 字段时以 UV0+全屏 WH 等价，置脏 0x40）。
func PrimSetClip(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 1 || id > 1023 { // Rust (1..=1023)，1023 本身合法
		return script.NilValue()
	}
	p := w.primOf(id)
	if p == nil {
		return script.NilValue()
	}
	p.U, p.V = 0, 0
	p.W = int16(w.ScreenW)
	p.H = int16(w.ScreenH)
	p.Attr |= 0x40
	return script.NilValue()
}

// --- TextData*/TextHistory/TextHyphenation（旧文本历史表） ---

func (w *World) legacyTextState(id int32) *legacyTextState {
	if w.LegacyText == nil {
		w.LegacyText = make(map[int32]*legacyTextState)
	}
	st, ok := w.LegacyText[id]
	if !ok {
		st = &legacyTextState{
			Pending0: script.NilValue(),
			Pending1: script.NilValue(),
		}
		w.LegacyText[id] = st
	}
	return st
}

// onLegacyTextPrint TextPrint 时喂旧历史表（槽启用时，pending 槽优先否则用正文），上限 100 条。
func (w *World) onLegacyTextPrint(content string, textID int32) {
	st, ok := w.LegacyText[textID]
	if !ok || !st.Enabled {
		return
	}
	slot0 := st.Pending0
	if slot0.IsNil() {
		slot0 = script.StringValue(content)
	}
	entry := legacyTextEntry{Slot0: slot0, Slot1: st.Pending1}
	st.History = append([]legacyTextEntry{entry}, st.History...)
	if len(st.History) > 100 {
		st.History = st.History[:100]
	}
	st.Pending0 = script.NilValue()
	st.Pending1 = script.NilValue()
}

// TextDataSet(textID∈[0,8), key, value)：key0/1 写 pending 槽（下一次 Print 时入历史）。
func TextDataSet(w *World, args []script.Value) script.Value {
	id, ok1 := argInt(args, 0)
	key, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || id < 0 || id >= 8 {
		return script.NilValue()
	}
	st := w.legacyTextState(id)
	switch key {
	case 0:
		st.Pending0 = argAt(args, 2)
	case 1:
		st.Pending1 = argAt(args, 2)
	}
	return script.NilValue()
}

// TextDataGet(textID, index, key)：取历史条目（index 0=最新）的 slot0/slot1；越界 Nil。
func TextDataGet(w *World, args []script.Value) script.Value {
	id, ok1 := argInt(args, 0)
	idx, ok2 := argInt(args, 1)
	key, ok3 := argInt(args, 2)
	if !ok1 || !ok2 || !ok3 || id < 0 || id >= 8 || idx < 0 {
		return script.NilValue()
	}
	st := w.LegacyText[id]
	if st == nil || int(idx) >= len(st.History) {
		return script.NilValue()
	}
	switch key {
	case 0:
		return st.History[idx].Slot0
	case 1:
		return st.History[idx].Slot1
	}
	return script.NilValue()
}

// TextHistory(textID, mode, primA, primB)：
//
//	mode Int==-1 → 历史条数 Int；mode Int==0 → 禁用；mode Int>0 → 第 mode 条的 slot0（或 Nil）；
//	其余：mode 非 Nil 且 CanBeTrue → 启用并记 primA/primB。
func TextHistory(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id >= 8 {
		return script.NilValue()
	}
	st := w.legacyTextState(id)
	mode := argAt(args, 1)
	if v, isInt := mode.AsInt(); isInt {
		switch {
		case v == -1:
			return script.IntValue(int32(len(st.History)))
		case v == 0:
			st.Enabled = false
			return script.NilValue()
		case v > 0:
			if int(v) < len(st.History) {
				return st.History[v].Slot0
			}
			return script.NilValue()
		}
	}
	if mode.CanBeTrue() && !mode.IsNil() {
		st.Enabled = true
		if v, ok := argInt(args, 2); ok {
			st.PrimA = v
			st.HasPrimA = true
		}
		if v, ok := argInt(args, 3); ok {
			st.PrimB = v
			st.HasPrimB = true
		}
	}
	return script.NilValue()
}

// TextHyphenation(textID, limit, chrs) → 转调 TextSuspendChr(textID, chrs)（legacy.rs 原义，limit 忽略）。
func TextHyphenation(w *World, args []script.Value) script.Value {
	return TextSuspendChr(w, []script.Value{argAt(args, 0), argAt(args, 2)})
}
