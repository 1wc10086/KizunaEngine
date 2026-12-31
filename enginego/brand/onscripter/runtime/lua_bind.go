package runtime

// LUAHandler.cpp 的移植：把 ONScripter 的变量与命令暴露给 Lua。
//
// 原版用 lua_lut 注册一批 NS* 全局函数；这里用 gopher-lua 的闭包做同样的
// 事，并额外提供 onscripter.* 别名。C++ LUAHandler 里的 callback_state、
// duration_time 等字段不在这份 Go 结构体中，统一放在 luaBindState 里。

import (
	"fmt"
	"strings"

	"github.com/yuin/gopher-lua"

	"kizuna/enginego/core"
)

// 回调类型，对应 LUAHandler.h 的 enum。
const (
	LuaTag = iota
	LuaText0
	LuaText
	LuaAnimation
	LuaClose
	LuaEnd
	LuaSavepoint
	LuaSave
	LuaLoad
	LuaReset
	MaxCallback
)

const luaBindInitScript = "system.lua"

// luaBindState 保存 C++ LUAHandler 中不在 Go LuaHandler 结构体里的字段。
type luaBindState struct {
	script       *Script
	callbacks    [MaxCallback]bool
	isAnimatable bool
	durationTime int
	nextTime     int
	screenRatio1 int
	screenRatio2 int
}

// Each Lua state belongs to its session's VM. Keeping the callback state
// here lets the entire interpreter be reclaimed when that session closes.
func luaBindStateFor(h *LuaHandler) *luaBindState {
	if h.bindings == nil {
		h.bindings = &luaBindState{durationTime: 15, screenRatio1: 1, screenRatio2: 1}
	}
	return h.bindings
}

// luaBindScriptOf 返回绑定的 script_h：优先 Init 传入的，其次 h.Engine.Script。
func luaBindScriptOf(h *LuaHandler, st *luaBindState) *Script {
	if st != nil && st.script != nil {
		return st.script
	}
	if h != nil && h.Engine != nil {
		return &h.Engine.Script
	}
	return nil
}

// luaBindExec 把命令串临时接到剧本末尾，作为外部脚本执行一行后还原。
// 原版对应 enterExternalScript(cmd) + runScript() + leaveExternalScript()。
func luaBindExec(h *LuaHandler, cmd string) {
	if h == nil || h.Engine == nil || cmd == "" {
		return
	}
	e := h.Engine
	s := &e.Script
	old := s.ScriptBuffer
	pos := len(old)
	s.ScriptBuffer = append(s.ScriptBuffer, cmd...)
	s.ScriptBufferLength = len(s.ScriptBuffer)
	s.EnterExternalScript(pos)
	defer func() {
		s.LeaveExternalScript()
		// 只有缓冲区没被 load 之类替换掉时才截断。
		if pos > 0 && len(s.ScriptBuffer) >= pos && &s.ScriptBuffer[0] == &old[0] {
			s.ScriptBuffer = s.ScriptBuffer[:pos]
			s.ScriptBufferLength = pos
		}
	}()
	e.RunScript()
}

// luaBindDoString 执行一段 Lua 源码，失败时记录错误。
func luaBindDoString(L *lua.LState, src, name string) {
	fn, err := L.LoadString(src)
	if err == nil {
		L.Push(fn)
		err = L.PCall(0, 0, nil)
	}
	if err != nil {
		core.Logf("cannot parse %s %s", name, err)
	}
}

// luaBindEscapeSource 复制 Lua 源并转义多字节字符内部的 '\'（原版做法）。
func luaBindEscapeSource(s *Script, src []byte) []byte {
	out := make([]byte, 0, len(src)*3/2)
	for i := 0; i < len(src) && src[i] != 0; {
		n := 1
		if s != nil && s.ForceUTF8 {
			n = s.CharLen(src, i)
		} else if src[i] > 0x80 && src[i] != 0xff {
			n = 2
		}
		for j := 0; j < n && i < len(src); j++ {
			out = append(out, src[i])
			i++
			if j < n-1 && i < len(src) && src[i] == '\\' {
				out = append(out, '\\')
			}
		}
	}
	return out
}

// Init 对应 LUAHandler::init：创建 Lua 状态并注册全部绑定。
// 可选的 *Script 用于没有 Engine 的场景（原版显式传 script_h）。
func (h *LuaHandler) Init(script ...*Script) error {
	if h.L == nil {
		h.L = lua.NewState()
		h.OwnsState = true
	}
	h.ErrorStr = ""
	st := luaBindStateFor(h)
	if len(script) > 0 && script[0] != nil {
		st.script = script[0]
	} else if h.Engine != nil {
		st.script = &h.Engine.Script
	}
	if h.Engine != nil {
		st.screenRatio1 = h.Engine.ScreenRatio1
		st.screenRatio2 = h.Engine.ScreenRatio2
	}
	h.Register()
	return nil
}

// Register 把 C++ lua_lut 里的函数（以及 onscripter.* 别名）注册到全局表。
// 可选的 *lua.LState 用于注册到已有的解释器。
func (h *LuaHandler) Register(state ...*lua.LState) {
	if len(state) > 0 && state[0] != nil {
		h.L = state[0]
	} else if h.L == nil {
		h.L = lua.NewState()
		h.OwnsState = true
	}
	L := h.L
	st := luaBindStateFor(h)

	ons := L.NewTable()
	add := func(nsName, onsName string, fn lua.LGFunction) {
		f := L.NewFunction(fn)
		L.SetGlobal(nsName, f)
		if onsName != "" {
			ons.RawSetString(onsName, f)
		}
	}
	needEngine := func(l *lua.LState) *Engine {
		if h.Engine == nil {
			l.RaiseError("onscripter: no engine")
		}
		return h.Engine
	}
	needScript := func(l *lua.LState) *Script {
		s := luaBindScriptOf(h, st)
		if s == nil {
			l.RaiseError("onscripter: no script")
		}
		return s
	}
	spriteAt := func(list []Animation, no int) *Animation {
		if no < 0 || no >= len(list) {
			return nil
		}
		return &list[no]
	}
	boolInt := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}

	// ---- 文件与 token ----

	add("NL_dofile", "dofile", func(L *lua.LState) int {
		name := L.CheckString(1)
		s := needScript(L)
		if s.Reader == nil || s.Reader.FileLength(name) == 0 {
			core.Logf("cannot open %s", name)
			return 0
		}
		data := s.Reader.ReadFile(name)
		luaBindDoString(L, string(luaBindEscapeSource(s, data)), name)
		return 0
	})

	add("NSCheckComma", "checkComma", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		L.Push(lua.LBool(val&EndComma != 0 && val&EndCommaRead == 0))
		return 1
	})

	// ---- NSD 系列 ----

	add("NSDCall", "dcall", func(L *lua.LState) int {
		e := needEngine(L)
		e.NSDCallCommand(L.CheckInt(1), L.CheckString(2), L.CheckInt(3), L.CheckString(4))
		return 0
	})

	add("NSDDLL", "ddll", func(L *lua.LState) int {
		str1 := L.CheckString(1)
		str2 := L.CheckString(2)
		table := []struct{ name1, name2 string }{
			{"deffontd.dll", "Font"},
		}
		idx := 0
		for i, d := range table {
			if strings.HasSuffix(str1, d.name1) && str2 == d.name2 {
				idx = i + 1
				break
			}
		}
		L.Push(lua.LNumber(idx))
		return 1
	})

	add("NSDDelete", "ddelete", func(L *lua.LState) int {
		needEngine(L).NSDDeleteCommand(L.CheckInt(1))
		return 0
	})

	add("NSDLoad", "dload", func(L *lua.LState) int {
		e := needEngine(L)
		e.NSDLoadCommand(L.CheckInt(1), L.CheckString(2))
		return 0
	})

	add("NSDPresentRect", "dpresentRect", func(L *lua.LState) int {
		e := needEngine(L)
		e.NSDPresentRectCommand(L.CheckInt(1), L.CheckInt(2), L.CheckInt(3), L.CheckInt(4))
		return 0
	})

	add("NSDSp2", "dsp2", func(L *lua.LState) int {
		e := needEngine(L)
		num := L.CheckInt(1)
		dcx := L.CheckInt(2)
		dcy := L.CheckInt(3)
		sx := L.CheckInt(4)
		sy := L.CheckInt(5)
		w := L.CheckInt(6)
		hh := L.CheckInt(7)
		xs := float64(L.CheckNumber(8))
		ys := float64(L.CheckNumber(9))
		rot := float64(L.CheckNumber(10))
		alpha := L.CheckInt(11)
		e.NSDSp2Command(num, dcx, dcy, sx, sy, w, hh, int(xs*100.0), int(ys*100.0), int(rot), alpha)
		return 0
	})

	add("NSDSetSprite", "dsetSprite", func(L *lua.LState) int {
		e := needEngine(L)
		e.NSDSetSpriteCommand(L.CheckInt(1), L.CheckInt(2), L.OptString(3, ""))
		return 0
	})

	// ---- 剧本流程 ----

	add("NSDoEvents", "doEvents", func(L *lua.LState) int {
		luaBindExec(h, "_wait 0")
		L.Push(lua.LBool(false))
		return 1
	})

	add("NSEnd", "end", func(L *lua.LState) int {
		luaBindExec(h, "_end")
		return 0
	})

	add("NSExec", "exec", func(L *lua.LState) int {
		luaBindExec(h, L.CheckString(1))
		return 0
	})

	add("NSExecAnimation", "execAnimation", func(L *lua.LState) int {
		needEngine(L).WaitEventSub(0)
		return 0
	})

	add("NSGosub", "gosub", func(L *lua.LState) int {
		e := needEngine(L)
		label := L.CheckString(1)
		if len(label) > 0 {
			label = label[1:]
		}
		e.GosubReal(label, e.Script.GetNext(), false)
		return 0
	})

	add("NSGoto", "goto", func(L *lua.LState) int {
		e := needEngine(L)
		label := L.CheckString(1)
		if len(label) > 0 {
			label = label[1:]
		}
		e.SetCurrentLabel(label)
		return 0
	})

	add("NSReturn", "return", func(L *lua.LState) int {
		needEngine(L).ReturnCommand()
		return 0
	})

	// ---- 输入 ----

	add("NSGetClick", "getClick", func(L *lua.LState) int {
		e := needEngine(L)
		bs := &e.CurrentButtonState
		L.Push(lua.LBool(bs.EventType == evMouseUp && bs.EventButton == 1))
		L.Push(lua.LBool(bs.EventType == evMouseUp && bs.EventButton == 3))
		// 滚轮与右键共用 event_button=3，用 y=±1 区分。
		if bs.EventButton == 3 && (bs.Y == 1 || bs.Y == -1) {
			L.Push(lua.LNumber(bs.Y))
		} else {
			L.Push(lua.LNumber(0))
		}
		L.Push(lua.LBool(bs.EventType == evMouseDown && bs.EventButton == 1))
		L.Push(lua.LBool(bs.EventType == evMouseDown && bs.EventButton == 3))
		bs.EventType = 0
		bs.EventButton = 0
		return 5
	})

	add("NSGetKey", "getKey", func(L *lua.LState) int {
		e := needEngine(L)
		want := L.CheckString(1)
		cur := string(e.CurrentButtonState.Str[:])
		if i := strings.IndexByte(cur, 0); i >= 0 {
			cur = cur[:i]
		}
		L.Push(lua.LBool(want == cur || (want == "ESC" && cur == "RCLICK")))
		return 1
	})

	add("NSGetMouse", "getMouse", func(L *lua.LState) int {
		e := needEngine(L)
		bs := e.CurrentButtonState
		r1 := st.screenRatio1
		if r1 == 0 {
			r1 = 1
		}
		r2 := st.screenRatio2
		if bs.X == e.ScreenWidth && bs.Y == e.ScreenHeight {
			L.Push(lua.LNumber(-1))
			L.Push(lua.LNumber(-1))
		} else {
			L.Push(lua.LNumber(bs.X * r2 / r1))
			L.Push(lua.LNumber(bs.Y * r2 / r1))
		}
		return 2
	})

	add("NSGetSkip", "getSkip", func(L *lua.LState) int {
		e := needEngine(L)
		v := 0
		if e.AutomodeFlag {
			v = 2
		} else if e.SkipMode&SkipNormal != 0 {
			v = 1
		}
		L.Push(lua.LNumber(v))
		return 1
	})

	add("NSGetWindowSize", "getWindowSize", func(L *lua.LState) int {
		e := needEngine(L)
		L.Push(lua.LNumber(e.ScreenWidth))
		L.Push(lua.LNumber(e.ScreenHeight))
		return 2
	})

	// ---- 变量 ----

	add("NSGetIntValue", "getVariable", func(L *lua.LState) int {
		s := needScript(L)
		L.Push(lua.LNumber(s.GetVariableData(L.CheckInt(1)).Num))
		return 1
	})

	add("NSGetStrValue", "getStrVariable", func(L *lua.LState) int {
		s := needScript(L)
		L.Push(lua.LString(s.GetVariableData(L.CheckInt(1)).Str))
		return 1
	})

	add("NSSetIntValue", "setVariable", func(L *lua.LState) int {
		s := needScript(L)
		s.SetNumVariable(L.CheckInt(1), L.CheckInt(2))
		return 0
	})

	add("NSSetStrValue", "setStrVariable", func(L *lua.LState) int {
		s := needScript(L)
		s.GetVariableData(L.CheckInt(1)).Str = L.OptString(2, "")
		return 0
	})

	// ---- 参数出栈 ----

	add("NSPopInt", "popInt", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma != 0 && val&EndCommaRead == 0 {
			L.RaiseError("LUAHandler::NSPopInt() no integer.")
		}
		L.Push(lua.LNumber(s.ReadInt()))
		return 1
	})

	add("NSPopIntRef", "popIntRef", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma != 0 && val&EndCommaRead == 0 {
			L.RaiseError("LUAHandler::NSPopIntRef() no integer variable.")
		}
		s.ReadVariable(false)
		if s.CurrentVariable.Type != VarInt {
			L.RaiseError("LUAHandler::NSPopIntRef() no integer variable.")
		}
		L.Push(lua.LNumber(s.CurrentVariable.VarNo))
		return 1
	})

	add("NSPopStr", "popStr", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma != 0 && val&EndCommaRead == 0 {
			L.RaiseError("LUAHandler::NSPopStr() no string.")
		}
		L.Push(lua.LString(string(s.ReadStr())))
		return 1
	})

	add("NSPopStrRef", "popStrRef", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma != 0 && val&EndCommaRead == 0 {
			L.RaiseError("LUAHandler::NSPopStrRef() no string variable.")
		}
		s.ReadVariable(false)
		if s.CurrentVariable.Type != VarStr {
			L.RaiseError("LUAHandler::NSPopStrRef() no string variable.")
		}
		L.Push(lua.LNumber(s.CurrentVariable.VarNo))
		return 1
	})

	add("NSPopLabel", "popLabel", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma != 0 && val&EndCommaRead == 0 {
			L.RaiseError("LUAHandler::NSPopLabel() no label.")
		}
		str := s.ReadLabel()
		if len(str) == 0 || str[0] != '*' {
			L.RaiseError("LUAHandler::NSPopLabel() no label.")
			return 0
		}
		L.Push(lua.LString(string(str[1:])))
		return 1
	})

	add("NSPopID", "popID", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma != 0 && val&EndCommaRead == 0 {
			L.RaiseError("LUAHandler::NSPopID() no ID.")
		}
		L.Push(lua.LString(string(s.ReadLabel())))
		return 1
	})

	add("NSPopComma", "popComma", func(L *lua.LState) int {
		s := needScript(L)
		val := s.GetEndStatus()
		if val&EndComma == 0 || val&EndCommaRead != 0 {
			L.RaiseError("LUAHandler::NSPopComma() no comma.")
			return 0
		}
		s.SetEndStatus(EndCommaRead)
		return 0
	})

	// ---- 等待 ----

	add("NSSleep", "wait", func(L *lua.LState) int {
		luaBindExec(h, fmt.Sprintf("_wait %d", L.CheckInt(1)))
		return 0
	})

	// ---- 动画与计时 ----

	add("NSLuaAnimationInterval", "animationInterval", func(L *lua.LState) int {
		st.durationTime = L.CheckInt(1)
		return 0
	})

	add("NSLuaAnimationMode", "animationMode", func(L *lua.LState) int {
		st.isAnimatable = L.ToBool(1)
		if st.isAnimatable {
			if h.Engine != nil {
				st.nextTime = h.Engine.Now() + st.durationTime
			} else {
				st.nextTime = RealNow() + st.durationTime
			}
		}
		return 0
	})

	add("NSTimer", "timer", func(L *lua.LState) int {
		if h.Engine != nil {
			L.Push(lua.LNumber(h.Engine.Now()))
		} else {
			L.Push(lua.LNumber(RealNow()))
		}
		return 1
	})

	add("NSUpdate", "update", func(L *lua.LState) int {
		luaBindExec(h, "_print 1")
		return 0
	})

	// ---- 声音 ----

	add("NSOggClose", "oggClose", func(L *lua.LState) int {
		luaBindExec(h, fmt.Sprintf("_dwavestop %d", L.CheckInt(1)))
		return 0
	})

	add("NSOggFade", "oggFade", func(L *lua.LState) int {
		no := L.CheckInt(1)
		L.CheckInt(2) // startvol：原版未使用
		endvol := L.CheckInt(3)
		L.CheckInt(4) // dur：原版未使用
		if L.ToBool(5) {
			luaBindExec(h, fmt.Sprintf("_dwavestop %d", no))
		} else {
			luaBindExec(h, fmt.Sprintf("_chvol %d %d", no, (endvol+10000)/100))
		}
		return 0
	})

	add("NSOggLoad", "oggLoad", func(L *lua.LState) int {
		luaBindExec(h, fmt.Sprintf("_dwaveload %d \"%s\"", L.CheckInt(1), L.CheckString(2)))
		return 0
	})

	add("NSOggPlay", "oggPlay", func(L *lua.LState) int {
		no := L.CheckInt(1)
		if L.ToBool(2) {
			luaBindExec(h, fmt.Sprintf("_dwaveplayloop %d", no))
		} else {
			luaBindExec(h, fmt.Sprintf("_dwaveplay %d", no))
		}
		return 0
	})

	add("NSOggVolume", "oggVolume", func(L *lua.LState) int {
		no := L.CheckInt(1)
		val := L.CheckInt(2)
		luaBindExec(h, fmt.Sprintf("_chvol %d %d", no, (val+10000)/100))
		return 0
	})

	// ---- 精灵 ----

	add("NSSp2Clear", "sp2Clear", func(L *lua.LState) int {
		luaBindExec(h, fmt.Sprintf("_csp2 %d", L.CheckInt(1)))
		return 0
	})

	add("NSSp2GetInfo", "sp2GetInfo", func(L *lua.LState) int {
		e := needEngine(L)
		ai := spriteAt(e.Sprite2Info, L.CheckInt(1))
		if ai == nil {
			L.Push(lua.LNumber(0))
			L.Push(lua.LNumber(0))
			L.Push(lua.LNumber(0))
			return 3
		}
		w := 0
		if ai.NumOfCells > 0 {
			w = ai.OrigPos.W / ai.NumOfCells
		}
		L.Push(lua.LNumber(w))
		L.Push(lua.LNumber(ai.OrigPos.H))
		L.Push(lua.LNumber(ai.NumOfCells))
		return 3
	})

	add("NSSp2GetPos", "sp2GetPos", func(L *lua.LState) int {
		e := needEngine(L)
		ai := spriteAt(e.Sprite2Info, L.CheckInt(1))
		if ai == nil {
			for i := 0; i < 7; i++ {
				L.Push(lua.LNumber(0))
			}
			return 7
		}
		L.Push(lua.LNumber(ai.OrigPos.X))
		L.Push(lua.LNumber(ai.OrigPos.Y))
		L.Push(lua.LNumber(ai.ScaleX))
		L.Push(lua.LNumber(ai.ScaleY))
		L.Push(lua.LNumber(ai.Rot))
		L.Push(lua.LNumber(ai.Trans))
		L.Push(lua.LNumber(ai.BlendingMode))
		return 7
	})

	add("NSSp2Load", "sp2Load", func(L *lua.LState) int {
		e := needEngine(L)
		no := L.CheckInt(1)
		str := L.CheckString(2)
		luaBindExec(h, fmt.Sprintf("_lsp2 %d, \"%s\", %d, 0, 100, 100, 0", no, str, e.ScreenWidth*2))
		return 0
	})

	add("NSSp2Move", "sp2Move", func(L *lua.LState) int {
		e := needEngine(L)
		no := L.CheckInt(1)
		x := L.CheckInt(2)
		y := L.CheckInt(3)
		sx := L.CheckInt(4)
		sy := L.CheckInt(5)
		r := L.CheckInt(6)
		alpha := L.CheckInt(7)
		opt := L.CheckInt(8)
		if ai := spriteAt(e.Sprite2Info, no); ai != nil {
			ai.BlendingMode = opt
		}
		luaBindExec(h, fmt.Sprintf("_amsp2 %d, %d, %d, %d, %d, %d, %d", no, x, y, sx, sy, r, alpha))
		return 0
	})

	add("NSSp2Visible", "sp2Visible", func(L *lua.LState) int {
		no := L.CheckInt(1)
		v := boolInt(L.ToBool(2))
		luaBindExec(h, fmt.Sprintf("vsp2 %d, %d", no, v))
		return 0
	})

	add("NSSpCell", "spCell", func(L *lua.LState) int {
		luaBindExec(h, fmt.Sprintf("_cell %d, %d", L.CheckInt(1), L.CheckInt(2)))
		return 0
	})

	add("NSSpClear", "spClear", func(L *lua.LState) int {
		luaBindExec(h, fmt.Sprintf("_csp %d", L.CheckInt(1)))
		return 0
	})

	add("NSSpGetInfo", "spGetInfo", func(L *lua.LState) int {
		e := needEngine(L)
		ai := spriteAt(e.SpriteInfo, L.CheckInt(1))
		if ai == nil {
			L.Push(lua.LNumber(0))
			L.Push(lua.LNumber(0))
			L.Push(lua.LNumber(0))
			return 3
		}
		w := 0
		if ai.NumOfCells > 0 {
			w = ai.OrigPos.W / ai.NumOfCells
		}
		L.Push(lua.LNumber(w))
		L.Push(lua.LNumber(ai.OrigPos.H))
		L.Push(lua.LNumber(ai.NumOfCells))
		return 3
	})

	add("NSSpGetPos", "spGetPos", func(L *lua.LState) int {
		e := needEngine(L)
		ai := spriteAt(e.SpriteInfo, L.CheckInt(1))
		if ai == nil {
			L.Push(lua.LNumber(0))
			L.Push(lua.LNumber(0))
			L.Push(lua.LNumber(0))
			return 3
		}
		L.Push(lua.LNumber(ai.OrigPos.X))
		L.Push(lua.LNumber(ai.OrigPos.Y))
		L.Push(lua.LNumber(ai.Trans))
		return 3
	})

	add("NSSpLoad", "spLoad", func(L *lua.LState) int {
		e := needEngine(L)
		no := L.CheckInt(1)
		str := L.CheckString(2)
		luaBindExec(h, fmt.Sprintf("_lsp %d, \"%s\", %d, 0", no, str, e.ScreenWidth+1))
		return 0
	})

	add("NSSpMove", "spMove", func(L *lua.LState) int {
		no := L.CheckInt(1)
		x := L.CheckInt(2)
		y := L.CheckInt(3)
		alpha := L.CheckInt(4)
		luaBindExec(h, fmt.Sprintf("_amsp %d, %d, %d, %d", no, x, y, alpha))
		return 0
	})

	add("NSSpVisible", "spVisible", func(L *lua.LState) int {
		no := L.CheckInt(1)
		v := boolInt(L.ToBool(2))
		luaBindExec(h, fmt.Sprintf("_vsp %d, %d", no, v))
		return 0
	})

	// ---- 原版留空的接口 ----

	dummy := func(L *lua.LState) int { return 0 }
	add("NSOkBox", "", dummy)

	// ---- 额外便捷函数 ----

	add("NSGetStringBuffer", "getStringBuffer", func(L *lua.LState) int {
		s := needScript(L)
		L.Push(lua.LString(string(s.GetStringBuffer())))
		return 1
	})

	L.SetGlobal("onscripter", ons)

	// ---- nsutf / dpshadow 模块 ----

	nsutf := L.NewTable()
	fromAnsi := L.NewFunction(func(L *lua.LState) int {
		str := L.CheckString(1)
		if s := luaBindScriptOf(h, st); s != nil {
			L.Push(lua.LString(s.DecodeTextString(str)))
		} else {
			L.Push(lua.LString(str))
		}
		return 1
	})
	toAnsi := L.NewFunction(func(L *lua.LState) int {
		str := L.CheckString(1)
		if s := luaBindScriptOf(h, st); s != nil {
			L.Push(lua.LString(string(s.EncodeText(str))))
		} else {
			L.Push(lua.LString(str))
		}
		return 1
	})
	L.SetGlobal("nsutf_from_ansi", fromAnsi)
	L.SetGlobal("nsutf_to_ansi", toAnsi)
	nsutf.RawSetString("from_ansi", fromAnsi)
	nsutf.RawSetString("to_ansi", toAnsi)
	L.SetGlobal("nsutf", nsutf)

	dpshadow := L.NewTable()
	L.SetGlobal("dpshadow_make", L.NewFunction(dummy))
	L.SetGlobal("dpshadow_merge", L.NewFunction(dummy))
	dpshadow.RawSetString("make", L.GetGlobal("dpshadow_make"))
	dpshadow.RawSetString("merge", L.GetGlobal("dpshadow_merge"))
	L.SetGlobal("dpshadow", dpshadow)
}

// LoadInitScript 对应 LUAHandler::loadInitScript：执行 system.lua。
func (h *LuaHandler) LoadInitScript() {
	st := luaBindStateFor(h)
	s := luaBindScriptOf(h, st)
	if h.L == nil || s == nil || s.Reader == nil {
		return
	}
	data := s.Reader.ReadFile(luaBindInitScript)
	if len(data) == 0 {
		core.Logf("cannot open %s", luaBindInitScript)
		return
	}
	luaBindDoString(h.L, string(luaBindEscapeSource(s, data)), luaBindInitScript)
}

// ParseScript 执行一段 Lua 源码；原版没有独立入口，供宿主注入脚本用。
func (h *LuaHandler) ParseScript(src string) {
	if h.L == nil {
		return
	}
	luaBindDoString(h.L, src, "=parseScript")
}

// AddCallback 对应 LUAHandler::addCallback：luacall 命令启用某个回调。
func (h *LuaHandler) AddCallback(label string) {
	st := luaBindStateFor(h)
	switch label {
	case "tag":
		st.callbacks[LuaTag] = true
	case "text0":
		st.callbacks[LuaText0] = true
	case "text":
		st.callbacks[LuaText] = true
	case "animation":
		st.callbacks[LuaAnimation] = true
	case "close":
		st.callbacks[LuaClose] = true
	case "end":
		st.callbacks[LuaEnd] = true
	case "savepoint":
		st.callbacks[LuaSavepoint] = true
	case "save":
		st.callbacks[LuaSave] = true
	case "load":
		st.callbacks[LuaLoad] = true
	case "reset":
		st.callbacks[LuaReset] = true
	}
}

// IsCallbackEnabled 对应 LUAHandler::isCallbackEnabled。
func (h *LuaHandler) IsCallbackEnabled(val int) bool {
	if val < 0 || val >= MaxCallback {
		return false
	}
	return luaBindStateFor(h).callbacks[val]
}
