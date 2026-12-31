package runtime

import "github.com/yuin/gopher-lua"

// LuaHandler 对应 LUAHandler.h：把 ONScripter 的变量与命令暴露给 Lua 脚本。
//
// 原版内嵌 Lua 5.1 并注册 onscripter.* 函数；本移植用 gopher-lua（Lua 5.1
// 语义），注册同样的函数名。真正的绑定在 lua_bind.go 里，这里只保存状态。
type LuaHandler struct {
	L         *lua.LState
	ErrorStr  string
	Engine    *Engine
	OwnsState bool
	bindings  *luaBindState
}

// CallFunction dispatches Yuri's script commands as NSCOM_<name> and
// callbacks as NSCALL_<name>. The text callback takes the remaining token
// and load takes the slot number.
func (h *LuaHandler) CallFunction(callback bool, name string, slots ...int) bool {
	if h.L == nil {
		h.ErrorStr = "lua: no interpreter"
		return false
	}
	prefix := "NSCOM_"
	if callback {
		prefix = "NSCALL_"
	}
	fn := h.L.GetGlobal(prefix + name)
	if fn.Type() != lua.LTFunction {
		h.ErrorStr = "lua: function not found: " + prefix + name
		return false
	}
	var args []lua.LValue
	if callback && name == "text" && h.Engine != nil {
		buf := h.Engine.Script.GetStringBuffer()
		offset := min(h.Engine.StringBufferOffset, len(buf))
		args = append(args, lua.LString(buf[offset:]))
	}
	if callback && name == "load" && len(slots) > 0 {
		args = append(args, lua.LNumber(slots[0]))
	}
	results := 0
	if callback && name == "animation" {
		results = 1
	}
	if err := h.L.CallByParam(lua.P{Fn: fn, NRet: results, Protect: true}, args...); err != nil {
		h.ErrorStr = "lua: " + err.Error()
		return false
	}
	if results == 1 {
		update := h.L.Get(-1) == lua.LTrue
		h.L.Pop(1)
		if update {
			if err := h.L.CallByParam(lua.P{Fn: h.L.GetGlobal("NSUpdate"), NRet: 0, Protect: true}); err != nil {
				h.ErrorStr = "lua: " + err.Error()
				return false
			}
		}
	}
	return true
}

func (e *Engine) proceedLuaAnimation(now int) {
	if e.Lua == nil || e.Script.IsExternalScript() {
		return
	}
	state := luaBindStateFor(e.Lua)
	if !state.isAnimatable || state.nextTime > now {
		return
	}
	if e.Lua.IsCallbackEnabled(LuaAnimation) {
		cursor := e.Script.GetCurrent(false)
		offset, eventMode, nextTime := e.StringBufferOffset, e.EventMode, e.NextTime
		if !e.Lua.CallFunction(true, "animation") {
			e.ErrorAndExit(e.Lua.ErrorStr)
		}
		// Lua animation commands can execute script in the middle of a wait.
		// Restore the interrupted token and wait, as the reference does.
		e.Script.SetCurrent(cursor)
		e.ReadToken()
		e.StringBufferOffset, e.EventMode, e.NextTime = offset, eventMode, nextTime
	}
	interval := max(1, state.durationTime)
	if state.nextTime <= now {
		state.nextTime += ((now-state.nextTime)/interval + 1) * interval
	}
}



func (e *Engine) runLuaLoadCallback(slot int) {
	if e.Lua != nil && e.Lua.IsCallbackEnabled(LuaLoad) &&
		!e.Lua.CallFunction(true, "load", slot) {
		e.ErrorAndExit(e.Lua.ErrorStr)
	}
}
