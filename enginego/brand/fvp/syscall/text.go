// text.rs 全套：逐槽转发到 Texts[id]（resource 的 32 槽承载口径，见 world.go）。
// 各 setter 的资源签名以 resource/text.go 实际为准：SetColor(idx,c) 的 idx 是颜色槽
// （0/1/2 对应 c1/c2/c3），SetSpace(h,v) 为水平在前，SetFormat6 六参顺序与 Rust
// apply_text_format 一致（spaceV,spaceH,startV,startH,rubyH,rubyV）。
//
// TextPrint 阻塞语义照 Rust text_print：Print 后若该槽 BlocksScript() 为真
// （逐字显示中且非 Ctrl 跳过），入队 RequestTextWait{ID:当前线程}（只入队不直接改 TM）。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// validTextID 槽号校验 0..32。
func validTextID(args []script.Value, i int) (int32, bool) {
	id, ok := argInt(args, i)
	if !ok || id < 0 || id >= 32 {
		return 0, false
	}
	return id, true
}

// TextBuff(id, w, h)：w/h 缺省 8，非负 Int 覆盖；转发该槽 SetBuff(w,h)。
func TextBuff(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	ww, hh := int32(8), int32(8)
	if v, ok := argInt(args, 1); ok && v >= 0 {
		ww = v
	}
	if v, ok := argInt(args, 2); ok && v >= 0 {
		hh = v
	}
	if w.TextBuffs == nil {
		w.TextBuffs = make(map[int32][2]int32)
	}
	w.TextBuffs[id] = [2]int32{ww, hh}
	tm := w.textOf(id)
	tm.SetBuff(ww, hh)
	// SetBuff 照 Rust 把 suspend/skip/版式全部重置；World 镜像一并复位，
	// 否则 TextPause 查询与后续逐参 TextFormat 会读到重置前的旧值。
	if w.TextSuspended == nil {
		w.TextSuspended = make(map[int32]bool)
	}
	w.TextSuspended[id] = tm.Suspend
	delete(w.TextFormats, id)
	delete(w.TextFunctions, id)
	delete(w.TextOutSizes, id)
	return script.NilValue()
}

// TextClear(id)：清该槽文本。
func TextClear(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	w.textOf(id).ClearText()
	return script.NilValue()
}

// TextColor(id, c1, c2, c3?)：现代 ABI id∈[0,32)，各颜色参须 Int∈[0,256) 才生效；
// 3 参调用走 AngelWish 旧 ABI（Rust text_color_legacy_aw）：id 限 0..8（半开区间即 0..=7），
// 且只更新 color1/color2 两槽。
func TextColor(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || w.Colors == nil {
		return script.NilValue()
	}
	if len(args) == 3 {
		if id < 0 || id >= 8 {
			return script.NilValue()
		}
		tm := w.textOf(id)
		if cid, ok := argInt(args, 1); ok && cid >= 0 && cid < 256 {
			if entry := w.Colors.Entry(uint8(cid)); entry != nil {
				tm.SetColor1(packColor(*entry))
			}
		}
		if cid, ok := argInt(args, 2); ok && cid >= 0 && cid < 256 {
			if entry := w.Colors.Entry(uint8(cid)); entry != nil {
				tm.SetColor2(packColor(*entry))
			}
		}
		return script.NilValue()
	}
	if id < 0 || id >= 32 {
		return script.NilValue()
	}
	tm := w.textOf(id)
	for i := 1; i <= 3 && i < len(args); i++ {
		cid, ok := argInt(args, i)
		if !ok || cid < 0 || cid >= 256 {
			continue
		}
		entry := w.Colors.Entry(uint8(cid))
		if entry == nil {
			continue
		}
		tm.SetColor(int32(i-1), packColor(*entry))
	}
	return script.NilValue()
}

// TextFont(id, f1, f2?)：现代 ABI 各参须 valid font id 才转发（f1→SetFont、f2→SetFontIdx2）；
// 2 参调用走旧 ABI（Rust text_font_legacy_aw）：id 限 0..8，fid 限 -1..=1，只更新主字体。
func TextFont(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	if len(args) == 2 {
		if id < 0 || id >= 8 {
			return script.NilValue()
		}
		if fid, ok := argInt(args, 1); ok && fid >= -1 && fid <= 1 {
			w.textOf(id).SetFont(fid)
		}
		return script.NilValue()
	}
	if id < 0 || id >= 32 {
		return script.NilValue()
	}
	tm := w.textOf(id)
	if fid, ok := argInt(args, 1); ok && w.fontIDValid(fid) {
		tm.SetFont(fid)
	}
	if fid, ok := argInt(args, 2); ok && w.fontIDValid(fid) {
		tm.SetFontIdx2(fid)
	}
	return script.NilValue()
}

// TextFontCount() → Int（已加载字体数，Rust get_font_count = fonts.len()；
// -2..-5 的系统内置字体不计入）。
func TextFontCount(w *World, _ []script.Value) script.Value {
	return script.IntValue(int32(len(w.FontNames)))
}

// TextFontGet() → Int（当前系统字体 id；Rust 默认 FONTFACE_MS_GOTHIC = -2）。
func TextFontGet(w *World, _ []script.Value) script.Value {
	return script.IntValue(w.FontCurrentID)
}

// TextFontName(id) → String 名或 Nil（越界 Nil，照 Rust Option）。
func TextFontName(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	if name, ok := w.FontNameByID(id); ok {
		return script.StringValue(name)
	}
	return script.NilValue()
}

// TextFontSet(id) → Nil：合法时设当前字体并转发到当前槽 SetFont。
func TextFontSet(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	if w.fontIDValid(id) {
		w.FontCurrentID = id
		w.CurrentTextManager().SetFont(id)
	}
	return script.NilValue()
}

// TextFormat(id, spaceV, spaceH, startV, startH, rubyH, rubyV)：六参逐项范围校验照 Rust，
// 每个参数是 Option：缺失/非法保留旧值，只有合法参数才覆盖并转发（逐参更新，不整包重设）。
func TextFormat(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	ranges := [6][2]int32{{-32, 32}, {-32, 32}, {0, 64}, {0, 64}, {-16, 16}, {-16, 16}}
	var rec [6]int32
	if w.TextFormats != nil {
		rec = w.TextFormats[id]
	}
	var p [6]*int32
	for i := 0; i < 6; i++ {
		if v, ok := argInt(args, i+1); ok && v >= ranges[i][0] && v <= ranges[i][1] {
			rec[i] = v
			vv := v
			p[i] = &vv
		}
	}
	if w.TextFormats == nil {
		w.TextFormats = make(map[int32][6]int32)
	}
	w.TextFormats[id] = rec
	w.textOf(id).ApplyFormatPartial(p[0], p[1], p[2], p[3], p[4], p[5])
	return script.NilValue()
}

// TextFunction(id, specialUnit, ruby, wait)：三模式范围 0..1 / 0..2 / 0..2，
// 各自独立更新（缺失/非法保留旧值），逐个转发对应 setter（每个 setter 都重解析，照 Rust）。
func TextFunction(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	var rec [3]int32
	if w.TextFunctions != nil {
		rec = w.TextFunctions[id]
	}
	tm := w.textOf(id)
	if v, ok := argInt(args, 1); ok && v >= 0 && v <= 1 {
		rec[0] = v
		tm.SetSpecialUnitMode(uint8(v))
	}
	if v, ok := argInt(args, 2); ok && v >= 0 && v <= 2 {
		rec[1] = v
		tm.SetRubyTextMode(uint8(v))
	}
	if v, ok := argInt(args, 3); ok && v >= 0 && v <= 2 {
		rec[2] = v
		tm.SetWaitControlMode(uint8(v))
	}
	if w.TextFunctions == nil {
		w.TextFunctions = make(map[int32][3]int32)
	}
	w.TextFunctions[id] = rec
	return script.NilValue()
}

// TextOutSize(id, outline, rubyOutline?)：现代 ABI outline∈[0,12]、ruby∈[0,8]；
// 2 参调用走旧 ABI（Rust text_out_size_legacy_aw）：id 限 0..8，outline 限 0..=8，只更新主描边。
func TextOutSize(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	var rec [2]int32
	if w.TextOutSizes != nil {
		rec = w.TextOutSizes[id]
	}
	tm := w.textOf(id)
	if len(args) == 2 {
		if id < 0 || id >= 8 {
			return script.NilValue()
		}
		if v, ok := argInt(args, 1); ok && v >= 0 && v <= 8 {
			rec[0] = v
			tm.SetOutlineSize(v)
		}
	} else {
		if id < 0 || id >= 32 {
			return script.NilValue()
		}
		if v, ok := argInt(args, 1); ok && v >= 0 && v <= 12 {
			rec[0] = v
			tm.SetOutlineSize(v)
		}
		if v, ok := argInt(args, 2); ok && v >= 0 && v <= 8 {
			rec[1] = v
			tm.SetOutlineSize2(v)
		}
	}
	if w.TextOutSizes == nil {
		w.TextOutSizes = make(map[int32][2]int32)
	}
	w.TextOutSizes[id] = rec
	return script.NilValue()
}

// TextPause(id, pause)：pause 为 Int 0/1 → 设该槽挂起；Nil → 返回该槽挂起 Int 0/1；其余 Nil。
// 查询直接读 TextManager 的真实状态（World.TextSuspended 只是镜像，TextBuff 等会重置槽）。
func TextPause(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	tm := w.textOf(id)
	if v, ok := argInt(args, 1); ok {
		if v == 0 || v == 1 {
			if w.TextSuspended == nil {
				w.TextSuspended = make(map[int32]bool)
			}
			w.TextSuspended[id] = v != 0
			tm.SetSuspend(v != 0)
			return script.NilValue()
		}
		return script.NilValue()
	}
	if argIsNil(args, 1) {
		if tm.Suspend {
			return script.IntValue(1)
		}
		return script.IntValue(0)
	}
	return script.NilValue()
}

// TextPos(id, x, y)：x/y 各自独立，为 Int 才覆盖（Nil/非 Int 保持旧值），照 Rust set_text_pos_x/y。
func TextPos(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	tm := w.textOf(id)
	if x, ok := argInt(args, 1); ok {
		tm.SetPosX(x)
	}
	if y, ok := argInt(args, 2); ok {
		tm.SetPosY(y)
	}
	return script.NilValue()
}

// TextPrint(id, content)：content>=512 字节拒收（Rust 以字节长度计 len(s)>=512）。
// String → Nil；ConstString → 首读返回 True、重读 Nil（位图以 ConstAddr 计）。
// Print 后该槽 BlocksScript() 为真时入队 RequestTextWait{ID:当前线程}（见文件头）。
func TextPrint(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	content := argAt(args, 1)
	text, isStr := content.AsString()
	if !isStr {
		return script.NilValue()
	}
	if len(text) >= 512 {
		return script.NilValue()
	}
	tm := w.textOf(id)
	tm.SetGlobalSpeed(w.Globals.GetInt(0))
	tm.Print(text)
	w.CurrentTextSlot = id
	w.onLegacyTextPrint(text, id)
	// Ctrl 跳过判定：镜像状态位 bit1（Rust: get_input_state & (1<<Ctrl)）；被屏蔽时视为未按下。
	ctrlDown := (w.StateMask&(1<<uint(KeyCtrl))) != 0 && !w.ControlMasked
	if tm.BlocksScript() && !ctrlDown && !w.ControlPulse {
		tid := w.CurrentThreadID()
		w.TextWaitThreads[id] = tid + 1
		w.enqueue(script.ThreadRequest{Kind: script.RequestTextWait, ID: tid, HasID: true})
	}
	if content.Kind == script.KindConstString {
		return trueOrNil(w.markReadedText(content.ConstAddr))
	}
	return script.NilValue()
}

// TextReprint() / TextRepaint()：Rust 重传全部文本槽纹理。Go 侧文本每帧由 VisibleLines
// 重新产出 TextRun（无纹理槽可传），无需动作，返回 Nil。
func TextReprint(w *World, _ []script.Value) script.Value {
	return script.NilValue()
}

// TextShadowDist(id, dist)：钳 [0,12]（非 Int 取 0 并照样应用，Rust 原义）。
func TextShadowDist(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	d := argIntOr(args, 1, 0)
	d = clamp32(d, 0, 12)
	w.textOf(id).SetShadowDist(d)
	return script.NilValue()
}

// TextSize(id, size, rubySize?)：现代 ABI size∈[12,64]、ruby∈[8,32]；
// 2 参调用走旧 ABI（Rust text_size_legacy_aw）：id 限 0..8，size 限 8..=64，只更新主字号。
func TextSize(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	tm := w.textOf(id)
	if len(args) == 2 {
		if id < 0 || id >= 8 {
			return script.NilValue()
		}
		if v, ok := argInt(args, 1); ok && v >= 8 && v <= 64 {
			tm.SetSize(v)
		}
		return script.NilValue()
	}
	if id < 0 || id >= 32 {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok && v >= 12 && v <= 64 {
		tm.SetSize(v)
	}
	if v, ok := argInt(args, 2); ok && v >= 8 && v <= 32 {
		tm.SetSize2(v)
	}
	return script.NilValue()
}

// TextSkip(id, skip)：skip∈[0,3] 才生效，转该槽 SetSkip(skip!=0)（0=不跳）。
func TextSkip(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok && v >= 0 && v <= 3 {
		w.textOf(id).SetSkip(v != 0)
	}
	return script.NilValue()
}

// TextSpace(id, spaceV, spaceH)：各参独立，须 Int∈[-32,32] 才覆盖对应间距；
// 资源侧纵/横分开设（Rust set_text_vertical_space / set_text_horizon_space），一个缺失不重置另一个。
func TextSpace(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	tm := w.textOf(id)
	if sv, ok := argInt(args, 1); ok && sv >= -32 && sv <= 32 {
		tm.SetVerticalSpace(sv)
	}
	if sh, ok := argInt(args, 2); ok && sh >= -32 && sh <= 32 {
		tm.SetHorizontalSpace(sh)
	}
	return script.NilValue()
}

// TextSpeed(id, speed)：speed∈[-1,300000]（0=立即显示，Rust 注释）。
func TextSpeed(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok && v >= -1 && v <= 300000 {
		w.textOf(id).SetSpeed(v)
	}
	return script.NilValue()
}

// TextSuspendChr(id, chrs)：禁则字符集转发该槽 SetSuspendChr 并记镜像。
func TextSuspendChr(w *World, args []script.Value) script.Value {
	id, ok := validTextID(args, 0)
	if !ok {
		return script.NilValue()
	}
	chrs, isStr := argAt(args, 1).AsString()
	if !isStr {
		return script.NilValue()
	}
	if w.TextSuspendChrs == nil {
		w.TextSuspendChrs = make(map[int32]string)
	}
	w.TextSuspendChrs[id] = chrs
	w.textOf(id).SetSuspendChr(chrs)
	return script.NilValue()
}

// TextTest(constString) → 首读 True、重读 Nil（非 ConstString 返回 Nil）。位图语义照 text_test。
func TextTest(w *World, args []script.Value) script.Value {
	v := argAt(args, 0)
	if v.Kind != script.KindConstString {
		return script.NilValue()
	}
	return trueOrNil(w.markReadedText(v.ConstAddr))
}
