// thread.rs 的六个 syscall：全部只向 Runner 入队 ThreadRequest。
// 参数序与校验照 Rust 原文（id 0..32、time 非负、addr 原样转 u32）；
// 返回值一律 Nil。Request 构造字段口径：
//
//	ThreadStart(id,addr)        → RequestStart{ID:id, Addr:addr}
//	ThreadWait(ms)              → RequestWait{Time:ms}
//	ThreadSleep(ms)             → RequestSleep{Time:ms}
//	ThreadRaise(t)              → RequestRaise{Time:t}（Rust thread_raise 的参数名即 time）
//	ThreadNext()                → RequestNext
//	ThreadExit(id?)             → RequestExit{ID:id, HasID:id 合法时 true}（无参/非法 → HasID=false 表示退出当前线程）
package syscall

import (
	"kizuna/enginego/brand/fvp/script"
)

// ThreadStart(id, addr) —— Rust: id/addr 须 Int 且 id∈[0,32)。
func ThreadStart(w *World, args []script.Value) script.Value {
	id, ok1 := argInt(args, 0)
	addr, ok2 := argInt(args, 1)
	if !ok1 || !ok2 || id < 0 || id >= 32 {
		return script.NilValue()
	}
	w.enqueue(script.ThreadRequest{Kind: script.RequestStart, ID: uint32(id), Addr: uint32(addr)})
	return script.NilValue()
}

// ThreadWait(ms) —— Rust: ms 须 Int 且 >=0。
func ThreadWait(w *World, args []script.Value) script.Value {
	ms, ok := argInt(args, 0)
	if !ok || ms < 0 {
		return script.NilValue()
	}
	w.enqueue(script.ThreadRequest{Kind: script.RequestWait, Time: uint32(ms)})
	return script.NilValue()
}

// ThreadSleep(ms) —— Rust: ms 须 Int（转 u32，负数绕回大整数，与 Rust `as u32` 同义）。
func ThreadSleep(w *World, args []script.Value) script.Value {
	ms, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	w.enqueue(script.ThreadRequest{Kind: script.RequestSleep, Time: uint32(ms)})
	return script.NilValue()
}

// ThreadRaise(t) —— Rust: t 须 Int。
func ThreadRaise(w *World, args []script.Value) script.Value {
	t, ok := argInt(args, 0)
	if !ok {
		return script.NilValue()
	}
	w.enqueue(script.ThreadRequest{Kind: script.RequestRaise, Time: uint32(t)})
	return script.NilValue()
}

// ThreadNext() —— 让出到下一线程。
func ThreadNext(w *World, _ []script.Value) script.Value {
	w.enqueue(script.ThreadRequest{Kind: script.RequestNext})
	return script.NilValue()
}

// ThreadExit(id?) —— id 合法（Int 且 0<=id<32）才带 HasID；无参数退出当前线程
// （Rust thread_exit(None)）；Int 但越界是参数错误，Rust 记日志后什么都不做。
func ThreadExit(w *World, args []script.Value) script.Value {
	req := script.ThreadRequest{Kind: script.RequestExit}
	if id, ok := argInt(args, 0); ok {
		if id < 0 || id >= 32 {
			return script.NilValue()
		}
		req.ID = uint32(id)
		req.HasID = true
	}
	w.enqueue(req)
	return script.NilValue()
}
