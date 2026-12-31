// 平台回调：把 UK2 引擎的宿主边界接到 Kizuna 会话上。
//
// 引擎线程调用这里的 Ticks/Wait/PollEvents/Present/Music；宿主线程调用
// send/requestQuit/takeMusic/frame。共享状态只有事件通道、帧缓冲和音乐
// 队列，全部有锁或原子保护；数据段本身只在引擎线程上被读写。
package session

import (
	"sync"
	"time"

	"kizuna/enginego/brand/uk2/engine"
)

// platform 实现 engine.Platform。
type platform struct {
	engine *engine.Engine
	// runErr 在 engine goroutine 结束并关闭 done 后才由会话读取。
	runErr error
	start  time.Time
	events chan engine.HostEvent
	// requests 由 onEngine 投递、由 Wait 在引擎线程上串行执行。
	requests chan engineRequest
	// serving 只在引擎线程上访问：正在执行请求时禁止重入。
	serving bool

	frameMu  sync.Mutex
	frameBuf []byte
	frameSeq uint64

	musicMu sync.Mutex
	music   []engine.MusicCommand
	bgmName string
}

func newPlatform(session *Session) *platform {
	return &platform{
		start:    time.Now(),
		events:   make(chan engine.HostEvent, 64),
		requests: make(chan engineRequest),
	}
}

var _ engine.Platform = (*platform)(nil)

// Ticks 用墙钟换算 VSYNC 计数：原版的节拍来自硬件中断，
// 这里没有中断控制器，只能用经过的时间模拟。
func (p *platform) Ticks() uint64 {
	elapsed := time.Since(p.start).Seconds()
	return uint64(elapsed * engine.VSyncHz)
}

// Wait 对应原版忙等循环里的短暂阻塞。
//
// 它同时是"宿主请求执行点"：解释器在等输入/等 VSYNC 时会反复调用 Wait，
// 在这里执行宿主投递的只读/受控操作，能保证与解释器同线程、不产生数据竞争。
func (p *platform) Wait() {
	if p.serving {
		time.Sleep(time.Millisecond)
		return
	}
	select {
	case req := <-p.requests:
		p.serving = true
		req.fn(p.engine)
		p.serving = false
		close(req.done)
	case <-time.After(time.Millisecond):
	}
}

// PollEvents 把宿主事件排空进引擎。
func (p *platform) PollEvents(events *[]engine.HostEvent) {
	for {
		select {
		case event := <-p.events:
			*events = append(*events, event)
		default:
			return
		}
	}
}

// Present 保存最新帧。引擎线程与宿主线程通过双重复制隔离：
// 引擎的 RGBA 缓冲在下一帧会被覆写，所以这里必须复制。
func (p *platform) Present(rgba []byte) {
	p.frameMu.Lock()
	if cap(p.frameBuf) < len(rgba) {
		p.frameBuf = make([]byte, len(rgba))
	}
	p.frameBuf = p.frameBuf[:len(rgba)]
	copy(p.frameBuf, rgba)
	p.frameSeq++
	p.frameMu.Unlock()
}

// Music 记录音乐命令，由会话在 Audio() 里翻译成宿主事件。
func (p *platform) Music(command engine.MusicCommand) {
	p.musicMu.Lock()
	p.music = append(p.music, command)
	if command.Kind == engine.MusicLoad {
		p.bgmName = command.Name
	} else if command.Kind == engine.MusicStop {
		p.bgmName = ""
	}
	p.musicMu.Unlock()
}

// MusicDrivers 报告常驻音乐驱动。
//
// 与参考实现一致，仅报告由 Go 合成的 FM（PMD）驱动。
func (p *platform) MusicDrivers() uint16 { return 2 }

// send 注入一个宿主事件；通道满时最多等 200ms，避免宿主线程卡死。
func (p *platform) send(event engine.HostEvent) {
	select {
	case p.events <- event:
	case <-time.After(200 * time.Millisecond):
	}
}

// pulseKey 模拟一次短按。原版轮询按下状态，需要跨过至少一个
// VSYNC；同轮 Poll 里的按下和松开会被方向键等待循环漏掉。
func (p *platform) pulseKey(code byte) {
	p.send(engine.HostEvent{Kind: engine.HostEventKey, Code: code, Pressed: true})
	time.AfterFunc(40*time.Millisecond, func() {
		p.send(engine.HostEvent{Kind: engine.HostEventKey, Code: code, Pressed: false})
	})
}

// requestQuit 请求引擎线程退出。
func (p *platform) requestQuit() {
	p.send(engine.HostEvent{Kind: engine.HostEventQuit})
}

// frame 返回最新帧的副本与序号。
func (p *platform) frame() ([]byte, uint64) {
	p.frameMu.Lock()
	defer p.frameMu.Unlock()
	return append([]byte(nil), p.frameBuf...), p.frameSeq
}

// waitFirstFrame 等第一帧出现（初始化期间可能很久）。
func (p *platform) waitFirstFrame(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		p.frameMu.Lock()
		seq := p.frameSeq
		p.frameMu.Unlock()
		if seq > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// takeMusic 取走音乐命令队列。
func (p *platform) takeMusic() []engine.MusicCommand {
	p.musicMu.Lock()
	defer p.musicMu.Unlock()
	out := p.music
	p.music = nil
	return out
}

// currentBGM 返回当前逻辑曲名。
func (p *platform) currentBGM() string {
	p.musicMu.Lock()
	defer p.musicMu.Unlock()
	return p.bgmName
}
