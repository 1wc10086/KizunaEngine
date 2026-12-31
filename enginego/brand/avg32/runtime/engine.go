// 引擎编排:Scenario 驱动 System,由宿主每帧推进一步
// (对应 Rust crates/avg32/src/engine.rs)。

package runtime

import (
	"fmt"
	"strings"

	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/sound"
)

// EngineOptions 是打开选项。
type EngineOptions struct {
	// Audio 为真时发出音频事件(无头工具可关掉)。
	Audio bool
	// VirtualClock 用 AdvanceClock 驱动时间而不是墙钟(测试/工具)。
	VirtualClock bool
	// Persist 读写 SAVE.INI。
	Persist bool
	// Nls 是剧本与配置的文本编码;它对整个进程生效(与原版一致)。
	Nls nls.Nls
	// AutoEncoding 由汉化配置推断编码，也允许 AVG32_NLS 覆盖。
	AutoEncoding bool
}

// Engine 把解释器和系统服务放在一起,提供每帧一步的接口。
type Engine struct {
	Sys         *System
	Scn         *Scenario
	menuLoading bool
}

// Open 按目录打开一部 AVG32 作品。
func Open(root string, options EngineOptions) (*Engine, error) {
	game, err := openGame(root, options.Nls, options.AutoEncoding)
	if err != nil {
		return nil, err
	}
	var clock Clock
	if options.VirtualClock {
		clock = NewVirtualClock(0)
	} else {
		clock = NewClock()
	}
	sys := NewSystem(game, clock, options.Persist)
	if !options.Audio {
		// 无音频时仍保留状态机,只是不发事件。
		sys.Sound = sound.Silent(sys.Game.Root)
	}
	scn := NewScenario(sys, sys.Ini().StartSeen)
	if !sys.Running {
		sys.font.Close()
		return nil, fmt.Errorf("avg32: %s", strings.Join(sys.Warnings, "; "))
	}
	return &Engine{Sys: sys, Scn: scn}, nil
}

// Restart 从 #SEEN_START 重新开始。
func (e *Engine) Restart() {
	e.Sys.Reset()
	e.Scn.Reset(e.Sys, e.Sys.Ini().StartSeen, 0)
	e.menuLoading = false
}

// JumpToScene 从指定场景开始(调试/场景选择)。
func (e *Engine) JumpToScene(seen int32) {
	e.Sys.Reset()
	e.Scn.Reset(e.Sys, seen, 0)
	e.menuLoading = false
}

// LoadSlot 读档并安排画面重建。
func (e *Engine) LoadSlot(slot int32) bool {
	seen, pos, ok := e.Sys.Load(slot)
	if !ok {
		return false
	}
	e.Sys.Reset()
	e.Scn.Reset(e.Sys, seen, pos)
	e.menuLoading = true
	return true
}

// Tick 执行一帧。
func (e *Engine) Tick() {
	sys, scn := e.Sys, e.Scn
	if !sys.Running {
		return
	}
	sys.Sound.SetNow(sys.Now())
	sys.Sound.Update(sys.Now())
	if action := sys.PendingAction; action != nil {
		sys.PendingAction = nil
		switch *action {
		case SystemActionSave:
			sys.Save(sys.PendingSlot, scn.LastSaveSeen, scn.LastSavePos)
		case SystemActionLoad:
			if seen, pos, ok := sys.Load(sys.PendingSlot); ok {
				sys.Reset()
				scn.Reset(sys, seen, pos)
				e.menuLoading = true
			}
		case SystemActionReturnToMenu:
			sys.Reset()
			sys.Sound.BgmStop(0)
			scn.Reset(sys, sys.Ini().MenuSeen, 0)
		}
	}
	sys.menuHover()
	modalNameInput := sys.NameInput != nil && sys.NameInput.InlineBox == nil
	picker := sys.Menu != nil && sys.Menu.Kind == menuKindLoadPicker
	if sys.Menu != nil && !picker {
		return
	}
	if modalNameInput || sys.HideWindow || sys.BacklogView != nil {
		return
	}
	if e.menuLoading {
		if sys.LoadingProc() {
			e.menuLoading = false
		}
		return
	}
	scn.TickBackground(sys)
	scn.Run(sys)
}

// FrameRGBA 返回当前要呈现的帧。
func (e *Engine) FrameRGBA() []byte { return e.Sys.FrameRGBA() }

// Running 报告脚本是否还在跑。
func (e *Engine) Running() bool { return e.Sys.Running }

// Scenario 返回解释器(存档点等)。
func (e *Engine) Scenario() *Scenario { return e.Scn }

// MovieWaiting 报告脚本是否在等影片播完(0x52..0x55)。
func (e *Engine) MovieWaiting() bool {
	if _, _, _, _, ok := e.CurrentMovie(); !ok {
		return false
	}
	return e.Scn.soundWait >= 0x52 && e.Scn.soundWait <= 0x55
}

// SelectionActive 报告是否在选择肢/场景菜单上等玩家。
func (e *Engine) SelectionActive() bool { return e.Scn.selectFlag != 0 }

// Choose 注入选择肢结果;等价于玩家点击第 index 行。
func (e *Engine) Choose(index int32) {
	e.Sys.ChooseByIndex(index)
}

// CurrentMovie 返回待播影片(绝对路径、矩形、是否循环、序号)。
func (e *Engine) CurrentMovie() (string, pdtmgrRect, bool, int32, bool) {
	path, rect, looped, serial, ok := e.Scn.CurrentMovie()
	return path, pdtmgrRect{X1: rect.X1, Y1: rect.Y1, X2: rect.X2, Y2: rect.Y2}, looped, serial, ok
}

// FinishMovie 由宿主在影片播完后调用。
func (e *Engine) FinishMovie() {
	e.Scn.FinishMovie()
	e.Sys.Sound.MovieStop()
}

// HostRequest 返回待处理的宿主动作(取走后清空)。
func (e *Engine) HostRequest() HostRequest {
	if len(e.Sys.Requests) == 0 {
		return HostRequest{}
	}
	request := e.Sys.Requests[0]
	e.Sys.Requests = e.Sys.Requests[1:]
	return request
}

// HasHostRequest 判断是否有待处理请求(不取走)。
func (e *Engine) HasHostRequest() bool { return len(e.Sys.Requests) > 0 }

// Shutdown 收尾:保存全局标志并停止声音。
func (e *Engine) Shutdown() {
	if e.Sys == nil {
		return
	}
	e.Sys.SaveGlobalFlags()
	e.Sys.Sound.StopAll()
	e.Sys.font.Close()
	e.Sys.Running = false
}

// AdvanceClock 推进虚拟时钟(测试/无头工具)。
func (e *Engine) AdvanceClock(milliseconds uint64) { e.Sys.Clock.Advance(milliseconds) }

// VisibleMessageText 返回消息缓冲里已显示的文字(去掉 0xfe/0xff/0x0d 标记)。
func (e *Engine) VisibleMessageText() string {
	buf := e.Sys.Mes.Buf
	end := min(e.Sys.Mes.Ptr, len(buf))
	cleaned := make([]byte, 0, end)
	for _, b := range buf[:end] {
		switch b {
		case 0xfe, 0xff, 0x0d, 0x00:
			if b == 0x0d {
				cleaned = append(cleaned, '\n')
			}
		default:
			cleaned = append(cleaned, b)
		}
	}
	return nls.Decode(cleaned)
}

// ChoiceItems 返回当前选择肢条目。
func (e *Engine) ChoiceItems() []ChoiceItem { return e.Sys.SelectionItems() }

// pdtmgrRect 是 session 层用的矩形镜像(避免 session 依赖 pdtmgr 的内部类型)。
type pdtmgrRect struct {
	X1, Y1, X2, Y2 int32
}
