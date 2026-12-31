// Package session 是 UK2 品牌对 core.Engine 的适配层。
//
// 分层：
//   - engine/：UK2.EXE 的逐函数移植（解释器、对象、地图、战斗……）；
//   - 本包：打开流程、引擎线程、输入注入、状态快照、与 Flutter 的协议搬运；
//   - Flutter：呈现、平台字体/音频/影片。
//
// 为什么引擎跑在独立 goroutine：UK2 解释器是深层递归的阻塞循环（等待输入、
// 等待 VSYNC），没有可保存的挂起状态；宿主又必须能随时查询帧与状态。
// 让引擎线程跑完整循环，宿主线程只通过事件通道和快照交互，是唯一不用
// 改写解释器控制流就能同时满足两边的做法。
package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/uk2/engine"
	"kizuna/enginego/brand/uk2/font"
	"kizuna/enginego/brand/uk2/game"
	"kizuna/enginego/brand/uk2/nls"
	"kizuna/enginego/core"
)

var errNotOpen = errors.New("uk2: no game is open")

// 指针操作编号与 core 的指针协议一致。
const (
	pointerMove uint32 = iota
	pointerPress
	pointerRelease
	pointerTap
	pointerRight
	pointerCancel
	pointerDrag
)

// noAudioTarget 是"没有具体通道"的哨兵值。
const noAudioTarget uint32 = 0xFFFFFFFF

// 与 Flutter 的 KzAudioKind 对齐的事件类型（见 avg32/sound）。
const (
	eventBGM     = 0
	eventStopBGM = 3
)

// Session 实现 core.Engine 及其可选能力。
type Session struct {
	mu       sync.Mutex
	engine   *engine.Engine
	platform *platform
	info     core.Info
	step     core.Step
	err      error
	opened   bool
	gameDir  string
	done     chan struct{}
	started  bool
	// Music commands and PCM pulls share mu. A new generation gives each
	// playback instance its own URL so delayed pulls cannot read a new song.
	musicScore []byte
	musicPCM   *pcmPlayer
	musicPath  string
}

// New 建会话。
func New() *Session { return &Session{step: core.StepContinue} }

var (
	_ core.Engine        = (*Session)(nil)
	_ core.OpenerExtras  = (*Session)(nil)
	_ core.Closer        = (*Session)(nil)
	_ core.StepReporter  = (*Session)(nil)
	_ core.KeyReceiver   = (*Session)(nil)
	_ core.WheelReceiver = (*Session)(nil)
)

// Open 实现 core.Engine。
func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

// OpenExtras 打开作品目录。extraDirs 暂不参与 UK2 的资源查找：UK2 的资源
// 索引以 UK2.CFG 所在的目录为根，DLB 也在同一层。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = extraDirs
	if dir == "" {
		return core.Info{}, errNotOpen
	}
	resolved, ok := FindGameDir(dir)
	if !ok {
		return core.Info{}, fmt.Errorf("uk2: %s has no UK2.CFG", dir)
	}
	s.closeLocked()
	encoding := detectEncoding()
	g, err := game.Open(resolved, encoding)
	if err != nil {
		return core.Info{}, err
	}
	p := newPlatform(s)
	e, err := engine.New(g, p)
	if err != nil {
		return core.Info{}, err
	}
	e.SetTextEncoding(font.TextEncoding(encoding))
	p.engine = e

	s.engine = e
	s.platform = p
	s.gameDir = resolved
	s.done = make(chan struct{})
	s.opened = true
	s.started = false
	s.err = nil
	s.step = core.StepContinue
	s.info = core.Info{
		Width:      engine.ScreenW,
		Height:     engine.ScreenH,
		Title:      filepath.Base(dir),
		Version:    "UK2",
		SceneCount: 1,
		EntryCount: 1,
	}
	core.Logf("uk2: opened %s (%s)", resolved, encoding.Name())
	return s.info, nil
}

// FindGameDir 定位含 UK2.CFG 的作品目录，支持发行包的外层目录。
func FindGameDir(dir string) (string, bool) {
	return game.FindGameDir(dir)
}

// detectEncoding 允许用 UK2_NLS 覆盖编码（汉化/英化补丁），默认 Shift-JIS。
func detectEncoding() nls.Encoding {
	if value := strings.TrimSpace(os.Getenv("UK2_NLS")); value != "" {
		if encoding, ok := nls.Parse(value); ok {
			return encoding
		}
	}
	return nls.ShiftJIS
}

// Close 实现 core.Closer：请求引擎线程退出，并释放会话的 PCM 状态。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	if s.platform != nil {
		s.platform.requestQuit()
	}
	if s.done != nil && s.started {
		select {
		case <-s.done:
		case <-time.After(2 * time.Second):
			core.Logf("uk2: engine thread did not stop in time")
		}
	}

	s.engine = nil
	s.platform = nil
	s.gameDir = ""
	s.opened = false
	s.started = false
	s.musicScore = nil
	s.musicPCM = nil
	s.musicPath = ""
	s.done = nil
	return nil
}

// Info 返回作品信息。
func (s *Session) Info() core.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// Start 启动剧本。UK2 的入口由 UK2.CFG 的 START 决定；entry 是宿主给的
// 场景序号，但 UK2 没有统一的场景目录，非 0 值没有可映射的入口，因此忽略。
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	_ = entry
	if !s.started {
		s.started = true
		engineRef := s.engine
		done := s.done
		platform := s.platform
		go func() {
			err := engineRef.Run()
			if err != nil && !engine.QuitRequested(err) {
				platform.runErr = err
				core.Logf("uk2: engine stopped: %v", err)
			}
			// 关闭 done 之前写入结果，防止宿主先看到完成再丢失错误。
			close(done)
		}()
		s.mu.Unlock()
		platform.waitFirstFrame(1500 * time.Millisecond)
		s.mu.Lock()
		if s.platform != platform {
			return core.StepFaulted, errNotOpen
		}
	}
	s.step = s.probeStep()
	return s.step, s.err
}

// Run 执行一帧引擎循环。
//
// 引擎线程是常驻的：这里只取当前步，不再驱动解释器。budget 保留给协议，
// UK2 的节拍由引擎自己的 VSYNC 计数控制。
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	_ = budget
	s.step = s.probeStep()
	return s.step, s.err
}

// probeStep 在引擎线程上读一次状态字，判断脚本是在等输入还是在继续。
func (s *Session) probeStep() core.Step {
	select {
	case <-s.done:
		s.err = s.platform.runErr
		if s.err != nil {
			return core.StepFaulted
		}
		return core.StepFinished
	default:
	}
	step := core.StepContinue
	s.onEngine(func(e *engine.Engine) {
		// WAIT_OBJECT 非 0 表示脚本停在某个窗口/菜单上等玩家操作。
		if e.B(engine.WAIT_OBJECT) != 0 {
			step = core.StepAwaitInput
		}
	})
	return step
}

// engineRequest 是要在引擎线程上执行的一次读/写。
type engineRequest struct {
	fn   func(e *engine.Engine)
	done chan struct{}
}

// onEngine 最多等 50ms 交付请求；交付后必须等待函数完成，避免返回后
// 引擎仍在修改调用方的局部变量。
// 为什么不在宿主线程直接读 DS：解释器线程一直在写数据段，并发读写
// 是数据竞争；通过引擎自己的 idle 循环串行化才是安全的。
func (s *Session) onEngine(fn func(e *engine.Engine)) bool {
	if s.platform == nil || s.engine == nil {
		return false
	}
	req := engineRequest{fn: fn, done: make(chan struct{})}
	select {
	case s.platform.requests <- req:
	case <-s.done:
		return false
	case <-time.After(50 * time.Millisecond):
		return false
	}
	select {
	case <-req.done:
		return true
	case <-s.done:
		return false
	}
}

// Advance 是"点击/回车推进"。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	s.platform.pulseKey(engine.ScanReturn)
	s.step = s.probeStep()
	return s.step, s.err
}

// Choose 选择第 index 个选择肢。UK2 的菜单由引擎自己绘制，
// 宿主用 Pointer 点击；这里仅保留协议语义。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.step, nil
}

// Pointer 处理指针操作。
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	p := s.platform
	switch op {
	case pointerMove, pointerDrag:
		p.send(engine.HostEvent{Kind: engine.HostEventMouseMove, X: x, Y: y})
	case pointerPress:
		p.send(engine.HostEvent{Kind: engine.HostEventMouseMove, X: x, Y: y})
		p.send(engine.HostEvent{Kind: engine.HostEventMouseButton, Left: true, Pressed: true})
	case pointerTap:
		p.send(engine.HostEvent{Kind: engine.HostEventMouseMove, X: x, Y: y})
		p.send(engine.HostEvent{Kind: engine.HostEventMouseButton, Left: true, Pressed: true})
		p.send(engine.HostEvent{Kind: engine.HostEventMouseButton, Left: true, Pressed: false})
	case pointerRelease:
		p.send(engine.HostEvent{Kind: engine.HostEventMouseMove, X: x, Y: y})
		p.send(engine.HostEvent{Kind: engine.HostEventMouseButton, Left: true, Pressed: false})
	case pointerRight:
		p.send(engine.HostEvent{Kind: engine.HostEventMouseMove, X: x, Y: y})
		p.send(engine.HostEvent{Kind: engine.HostEventMouseButton, Left: false, Pressed: true})
		p.send(engine.HostEvent{Kind: engine.HostEventMouseButton, Left: false, Pressed: false})
	case pointerCancel:
		p.pulseKey(engine.ScanEsc)
	}
	s.step = s.probeStep()
	return s.step, s.err
}

// Compose 把最新呈现帧写进宿主缓冲（RGBA8）。
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return false, errNotOpen
	}
	frame, seq := s.platform.frame()
	if seq == 0 || dst == nil || n < len(frame) {
		return false, nil
	}
	copy(unsafe.Slice((*byte)(dst), n)[:len(frame)], frame)
	return true, nil
}

// Audio 取走自上次调用以来的音频事件。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.platform == nil {
		return nil
	}
	commands := s.platform.takeMusic()
	out := make([]core.AudioEvent, 0, len(commands))
	for _, command := range commands {
		switch command.Kind {
		case engine.MusicLoad:
			s.musicPCM = nil
			s.musicPath = ""
			s.musicScore = nil
			// 参考实现只报告 FM 驱动并播放 PMD 谱面。
			if !command.Midi {
				s.musicScore = command.Data
			}
			out = append(out, core.AudioEvent{Kind: eventStopBGM, Channel: 0})
		case engine.MusicStart:
			if len(s.musicScore) == 0 {
				continue
			}
			s.musicPCM = newPCMPlayer(s.musicScore)
			s.musicPath = nextPCMPath()
			out = append(out, core.AudioEvent{
				Kind: eventBGM, Path: s.musicPath, Loop: true, Channel: 0, Volume: 1,
			})
		case engine.MusicStop:
			s.musicPCM = nil
			s.musicPath = ""
			out = append(out, core.AudioEvent{Kind: eventStopBGM, Channel: 0})
		case engine.MusicFade:
			if s.musicPCM != nil {
				s.musicPCM.driver.FadeOut(command.Speed)
			}
		}
	}
	return out
}

// Text 返回当前窗口文本（引擎自绘窗口时用于日志/回想）。
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.TextState{}
	}
	var text string
	s.onEngine(func(e *engine.Engine) {
		count := int(int16(e.W(engine.OBJ_COUNT)))
		if count <= 0 {
			return
		}
		table := e.Mem.D(engine.OBJ_TABLE)
		obj := e.Mem.Rd(addPtr(table, int32((count-1)*4)))
		ptr := e.Mem.Rd(addPtr(obj, 0x2e))
		if ptr == 0 {
			return
		}
		text = detectDecode(e.Mem.Cstr(ptr))
	})
	return core.TextState{Text: text}
}

// Choices 返回选择肢。
//
// UK2 的菜单是引擎画进帧里的窗口（W8），宿主通过 Pointer 点击原位置，
// 不需要再叠一层 Flutter 选项列表，所以这里返回空表。
func (s *Session) Choices() []core.Choice { return nil }

// State 汇总宿主关心的状态。
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.State{}
	}
	state := core.State{
		// UK2 的窗口、菜单、文字全部由引擎画进帧。
		MessageWindowVisible: true,
		EngineMessageWindow:  true,
	}
	var pc uint32
	s.onEngine(func(e *engine.Engine) { pc = uint32(e.W(engine.MES_PC)) })
	state.PC = pc
	if s.platform != nil {
		state.Bgm = s.platform.currentBGM()
	}
	select {
	case <-s.done:
		state.HostRequest = "exit"
	default:
	}
	return state
}

// Slots 返回原版存档槽位摘要。
//
// UK2 的存档是脚本自己的 U6/U7 菜单写的 flagNN.dat1；宿主槽位只读不写，
// 所以这里解析文件名、注释和修改时间。
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gameDir == "" {
		return nil
	}
	// Game.WriteFile 将虚拟后缀 .dat1 映射成 DOS 实际文件 .DAT。
	// 用一次目录快照识别大小写变体，避免读引擎线程正在更新的资源索引。
	files := map[string]string{}
	if entries, err := os.ReadDir(s.gameDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				files[strings.ToUpper(entry.Name())] = filepath.Join(s.gameDir, entry.Name())
			}
		}
	}
	slots := make([]core.Slot, 0, 10)
	for index := 0; index < 10; index++ {
		name := fmt.Sprintf("FLAG%02d.DAT", index)
		path := files[name]
		info, err := os.Stat(path)
		slot := core.Slot{Index: uint32(index)}
		if err == nil && !info.IsDir() {
			slot.Exists = true
			slot.SavedAt = info.ModTime().Format("01/02 15:04")
			if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
				comment := data[:min(len(data), 0x28)]
				if end := indexByte(comment, 0); end >= 0 {
					comment = comment[:end]
				}
				slot.Title = detectDecode(comment)
			}
		}
		slots = append(slots, slot)
	}
	return slots
}

// Save 写槽位。
//
// UK2 的存档包含窗口对象、调用栈等运行时状态，只能由游戏内菜单在解释器
// 上下文里写；宿主没有一个可安全注入的等价入口。返回明确错误而不是假装成功。
func (s *Session) Save(slot uint32, title string) error {
	return fmt.Errorf("uk2: host save is not supported; use the in-game save menu")
}

// Load 读槽位，同样交给游戏内菜单。
func (s *Session) Load(slot uint32) (core.Step, error) {
	return core.StepFaulted, fmt.Errorf("uk2: host load is not supported; use the in-game load menu")
}

// Scenes 返回鉴赏场景。UK2 没有统一的鉴赏目录。
func (s *Session) Scenes() []core.Scene { return nil }

// TextList 返回附带文本单元。
func (s *Session) TextList() []core.TextUnit { return nil }

// AssetSize reports the maximum available PCM chunk for the active stream.
func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.musicPCM == nil || path != s.musicPath {
		return 0
	}
	return pcmSampleRate / 4 * pcmFrameBytes
}

// ReadAsset pulls PCM frames through the existing bridge buffer protocol.
// All sequencing, emulation and resampling stay in Go.
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.musicPCM == nil || path != s.musicPath || dst == nil || n < pcmFrameBytes {
		return 0
	}
	return s.musicPCM.read(unsafe.Slice((*byte)(dst), n))
}

// LastError 返回最近一次错误。
func (s *Session) LastError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err.Error()
	}
	return ""
}

// CurrentStep 实现 core.StepReporter。
func (s *Session) CurrentStep() core.Step {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.step
}

// PressKey 把宿主键码映射成 PC-98 扫描码并注入。
//
// 宿主键码沿用 PC 扫描码语义（与 avg32 一致）：0x0d 回车、0x1b ESC、
// 0x20 空格、0x25..0x28 方向键。可打印 ASCII 通过引擎自己的 KEY_ASCII
// 表反查扫描码，这样不同 UK2 版本的键盘表都自动适配。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	const keyUpFlag = 1 << 16
	pressed := code&keyUpFlag == 0
	raw := code & 0xffff
	if scan, ok := mapKey(raw); ok {
		s.platform.send(engine.HostEvent{Kind: engine.HostEventKey, Code: scan, Pressed: pressed})
	} else if raw >= 0x20 && raw < 0x7f {
		s.platform.send(engine.HostEvent{Kind: engine.HostEventKeyASCII, Ascii: byte(raw), Pressed: pressed})
	}
	s.step = s.probeStep()
	return s.step, s.err
}

// mapKey 把宿主键码映射成 UK2 的 PC-98 扫描码。
func mapKey(code uint32) (byte, bool) {
	switch code & 0xffff {
	case 0x08:
		return 0x0e, true
	case 0x09:
		return 0x0f, true
	case 0x10:
		return engine.ScanShift, true
	case 0x11:
		return engine.ScanCtrl, true
	case 0x21:
		return 0x36, true
	case 0x22:
		return 0x37, true
	case 0x24:
		return 0x3e, true
	case 0x0d:
		return engine.ScanReturn, true
	case 0x1b:
		return engine.ScanEsc, true
	case 0x20:
		return engine.ScanSpace, true
	case 0x25:
		return engine.ScanLeft, true
	case 0x26:
		return engine.ScanUp, true
	case 0x27:
		return engine.ScanRight, true
	case 0x28:
		return engine.ScanDown, true
	}
	// Windows VK 字母键和数字键映射到 PC-98 的物理键盘行。
	for _, row := range []struct {
		keys string
		base byte
	}{
		{"1234567890", 0x01},
		{"QWERTYUIOP", 0x10},
		{"ASDFGHJKL", 0x1d},
		{"ZXCVBNM", 0x29},
	} {
		if code <= 0x7f {
			if index := strings.IndexByte(row.keys, byte(code)); index >= 0 {
				return row.base + byte(index), true
			}
		}
	}
	if code >= 0x70 && code <= 0x79 {
		return byte(0x62 + code - 0x70), true
	}
	return 0, false
}

// Wheel 把滚轮映射成方向键（上滚=上，下滚=下），保持与其它品牌同向。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.StepFaulted, errNotOpen
	}
	scan := engine.ScanDown
	if delta < 0 {
		scan = engine.ScanUp
	}
	s.platform.pulseKey(scan)
	s.step = s.probeStep()
	return s.step, s.err
}

// addPtr 是远指针的偏移加法（段不变）。
func addPtr(ptr engine.FarPtr, delta int32) engine.FarPtr {
	return engine.FarPtr((uint32(ptr) & 0xffff0000) | uint32(uint16(int32(uint16(ptr))+delta)))
}

func indexByte(bytes []byte, value byte) int {
	for i, b := range bytes {
		if b == value {
			return i
		}
	}
	return -1
}

// detectDecode 用检测到的编码解码存档注释。
func detectDecode(bytes []byte) string {
	return detectEncoding().Decode(bytes)
}

// sortSlots 保证槽位顺序稳定（目前按索引生成，保留给将来的目录枚举）。
func sortSlots(slots []core.Slot) {
	sort.Slice(slots, func(i, j int) bool { return slots[i].Index < slots[j].Index })
}
