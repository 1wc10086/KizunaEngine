// 图形特效的驱动：把 gfx.Wait 跑完。
//
// 上游 effect 循环直接在 ags_runEffect 里阻塞：
//
//	for (t = 0; t < duration; t = now - start) {
//	    step(t / duration);
//	    key = sys_keywait(start + t + 16 - now, cancelable ? CANCELABLE : 0);
//	    if (cancelable && key) { waitcancel_key = key; break; }
//	}
//	step(1.0);
//
// Go 版把动画拆成 gfx.Wait，由本函数在 VM 协程里用同样的 16ms 节奏驱动：
// keyWait 会与宿主握手并处理输入，sleep 语义与上游的 vsync 等待一致。
package engine

import "kizuna/enginego/brand/xsystem35/gfx"

// runGfxWait 跑完一个特效等待；返回后 waitcancelKey 保存取消键（0 表示没取消）。
func (e *Engine) runGfxWait(w gfx.Wait) {
	// 上游 fade() 在开始前清零 waitcancel_key；不清会让上一次的取消键
	// 被本次命令误报给脚本。
	waitcancelKey = 0
	if w == nil {
		return
	}
	// 第一次 Step 只记录动画起点（gfx.effectWait 的约定）。
	w.Step(int(e.nowMS))
	for !w.Done() {
		key := e.keyWait(16, keywaitCancelable)
		if key != 0 {
			w.Cancel(key)
		}
		if w.Done() {
			break
		}
		w.Step(int(e.nowMS))
	}
	if key := w.CancelKey(); key != 0 {
		waitcancelKey = key
	}
}
