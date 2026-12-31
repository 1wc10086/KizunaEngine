// flag.rs / history.rs / color.rs 的直译。
// Flag 位寻址：id_bit_pos∈[0,2047]，byte=id_bit_pos/8，bit=id_bit_pos&7。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// FlagSet(id_bit_pos, on) —— on 按 CanBeTrue 判定（True/非零数值等）。
func FlagSet(w *World, args []script.Value) script.Value {
	pos, ok := argInt(args, 0)
	if !ok || pos < 0 || pos > 2047 {
		return script.NilValue()
	}
	if w.Flags != nil {
		w.Flags.Set(uint8(pos/8), uint8(pos&7), argAt(args, 1).CanBeTrue())
	}
	return script.NilValue()
}

// FlagGet(id_bit_pos) —— 置位返回 True，否则 Nil（不是 Int 0/1）。
func FlagGet(w *World, args []script.Value) script.Value {
	pos, ok := argInt(args, 0)
	if !ok || pos < 0 || pos > 2047 || w.Flags == nil {
		return script.NilValue()
	}
	return trueOrNil(w.Flags.Get(uint8(pos/8), uint8(pos&7)))
}

// HistorySet(fnid, value)：fnid=Nil → Push() 提交一条；0=Name、1=Content（字符串）、
// 2=Voice（>=0 的 Int）。类型不符静默忽略（Rust 只记日志）。
func HistorySet(w *World, args []script.Value) script.Value {
	if w.History == nil {
		return script.NilValue()
	}
	if argIsNil(args, 0) {
		w.History.Push()
		return script.NilValue()
	}
	fnid, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	switch fnid {
	case 0:
		if s, ok := argAt(args, 1).AsString(); ok {
			w.History.SetName(s)
		}
	case 1:
		if s, ok := argAt(args, 1).AsString(); ok {
			w.History.SetContent(s)
		}
	case 2:
		if v, ok := argInt(args, 1); ok && v >= 0 {
			w.History.SetVoice(v)
		}
	}
	return script.NilValue()
}

// HistoryGet(kind, idx)：kind=Nil → 历史条数 Int；kind 0/1/2、idx（0=最新）→ 对应值或 Nil。
func HistoryGet(w *World, args []script.Value) script.Value {
	if w.History == nil {
		return script.NilValue()
	}
	if argIsNil(args, 0) {
		return script.IntValue(int32(w.History.Len()))
	}
	kind, ok1 := argInt(args, 0)
	idx, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || idx < 0 {
		return script.NilValue()
	}
	switch kind {
	case 0:
		if s, ok := w.History.GetName(uint32(idx)); ok {
			return script.StringValue(s)
		}
	case 1:
		if s, ok := w.History.GetContent(uint32(idx)); ok {
			return script.StringValue(s)
		}
	case 2:
		if v, ok := w.History.GetVoice(uint32(idx)); ok {
			return script.IntValue(v)
		}
	}
	return script.NilValue()
}

// ColorSet(id, r, g, b, a)：id 须 Int 且 0..255（-1 不写入槽 255，Rust 注释明示）；
// 各通道仅 Int 时写入并 `as u8` 截断。
func ColorSet(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id > 255 || w.Colors == nil {
		return script.NilValue()
	}
	e := w.Colors.Entry(uint8(id))
	if e == nil {
		return script.NilValue()
	}
	if v, ok := argInt(args, 1); ok {
		e.R = uint8(v)
	}
	if v, ok := argInt(args, 2); ok {
		e.G = uint8(v)
	}
	if v, ok := argInt(args, 3); ok {
		e.B = uint8(v)
	}
	if v, ok := argInt(args, 4); ok {
		e.A = uint8(v)
	}
	return script.NilValue()
}
