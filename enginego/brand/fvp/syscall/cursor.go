// cursor.rs 三件套：CursorShow(show)/CursorMove(x,y,force)/CursorChange(id)。
// 数值判定细节照 Rust 原文逐条（show 按"非 Nil 即显示"、Move 的双条件放行）。
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// CursorShow(show) —— show = 参数类型非 Nil（Int(0) 也算显示，Rust `!is_nil()` 原义）。
func CursorShow(w *World, args []script.Value) script.Value {
	show := argNonNil(args, 0)
	if w.Window != nil {
		w.Window.SetCursorVisible(show)
	}
	return script.NilValue()
}

// CursorMove(x, y, force) —— x/y 须均为 Int；放行条件二选一：全局量
// （non_volatile 基址 + 15）为 1，或 force 非 Nil。放行后写鼠标镜像 + Window 光标位。
func CursorMove(w *World, args []script.Value) script.Value {
	x, ok1 := argInt(args, 0)
	y, ok2 := argInt(args, 1)
	if !ok1 || !ok2 {
		return script.NilValue()
	}
	force := argNonNil(args, 2)
	allow := w.Globals.GetInt(15) == 1
	if allow || force {
		w.MouseX, w.MouseY = x, y
		w.CursorIn = true
		if w.Input != nil {
			w.Input.SetMouse(x, y)
		}
		if w.Window != nil {
			w.Window.SetCursorPos(x, y)
		}
	}
	return script.NilValue()
}

// CursorChange selects the host cursor kind and the matching ANI slot.
func CursorChange(w *World, args []script.Value) script.Value {
	id, ok := argInt(args, 0)
	if !ok || id < 0 || id >= 4 {
		return script.NilValue()
	}
	w.CursorIndex = id
	if w.Window != nil {
		w.Window.SetCursorKind(id)
	}
	return script.NilValue()
}
