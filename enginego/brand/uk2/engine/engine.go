// 引擎对象与宿主边界。
//
// 这个文件对应参考实现的 engine/mod.rs：Engine 持有原版数据段、VRAM、
// 资源目录、字体与平台回调；下面全是跨模块共用的基础操作（中断模拟、
// VSYNC 节拍、输入状态、随机数、呈现）。各 opcode 处理器分散在同包的
// gfx.go / text.go / object.go / ui.go / map.go / battle.go / system.go /
// interp.go 里，和参考实现的文件划分一一对应。
package engine

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/uk2/font"
	"kizuna/enginego/brand/uk2/game"
)

// VSyncHz 是 PC-98 400 线模式的 VSYNC 频率。
const VSyncHz = 56.4229

// PC-98 键盘扫描码。
const (
	ScanEsc    byte = 0x00
	ScanReturn byte = 0x1c
	ScanSpace  byte = 0x34
	ScanUp     byte = 0x3a
	ScanLeft   byte = 0x3b
	ScanRight  byte = 0x3c
	ScanDown   byte = 0x3d
	ScanPad8   byte = 0x43
	ScanPad4   byte = 0x46
	ScanPad6   byte = 0x48
	ScanPad2   byte = 0x4b
	ScanVF1    byte = 0x52
	ScanShift  byte = 0x70
	ScanCaps   byte = 0x71
	ScanGrph   byte = 0x73
	ScanCtrl   byte = 0x74
)

// HostEventKind 是宿主事件类型。
type HostEventKind int

const (
	HostEventQuit HostEventKind = iota
	HostEventMouseMove
	HostEventMouseButton
	HostEventKey
	// HostEventKeyASCII 是按 ASCII 注入的按键：引擎用游戏自己的
	// KEY_ASCII 表反查扫描码，宿主不需要知道 PC-98 键盘布局。
	HostEventKeyASCII
)

// HostEvent 是宿主送进引擎的一个事件。
type HostEvent struct {
	Kind HostEventKind
	// MouseMove/MouseButton 使用 X,Y（640x400 屏幕像素）。
	X, Y int32
	// MouseButton：Left 区分左右键，Pressed 是按下沿。
	Left    bool
	Pressed bool
	// Key：PC-98 扫描码；KeyASCII：要注入的 ASCII 字符。
	Code  byte
	Ascii byte
}

// MusicCommandKind 是音乐驱动命令。
type MusicCommandKind int

const (
	MusicLoad MusicCommandKind = iota
	MusicStart
	MusicStop
	MusicFade
)

// MusicCommand 是引擎交给宿主的音乐命令。
//
// 与参考实现不同，这里不做 FM 合成：音频播放是 Flutter 宿主的职责，
// 引擎只交出资源名、原始谱面字节与命令。
type MusicCommand struct {
	Kind MusicCommandKind
	// Name 是已规范化的资源名（诊断/缓存文件用）。
	Name string
	// Data 是原始谱面。
	Data []byte
	// Midi 为真表示 MMD（MIDI），否则是 MMM（PMD FM）。
	Midi bool
	// Speed 是 M1 淡出速度（0..127）。
	Speed byte
}

// Platform 是引擎线程需要的宿主服务。
type Platform interface {
	// Ticks 是单调递增的 VSYNC 计数。
	Ticks() uint64
	// Wait 短暂阻塞（引擎在等中断）。
	Wait()
	// PollEvents 把待处理事件追加到 events。
	PollEvents(events *[]HostEvent)
	// Present 接收 640x400 RGBA 帧（含光标）。
	Present(rgba []byte)
	// Music 接收音乐命令。默认实现忽略。
	Music(command MusicCommand)
	// MusicDrivers 是常驻音乐驱动位：bit0 = MMD（MIDI），bit1 = PMD（FM）。
	MusicDrivers() uint16
}

// ErrQuitRequested 是宿主请求停止引擎时返回的哨兵错误。
var ErrQuitRequested = errors.New("uk2: quit requested")

// Program 是一层 MES 程序的字节（调用栈里的元素）。
type Program struct {
	Bytes []byte
}

// Engine 是 UK2 运行时。
type Engine struct {
	Mem      *Mem
	Vram     *Vram
	Game     *game.Game
	Platform Platform
	Kanji    *font.KanjiRom

	textEncoding font.TextEncoding
	foreignFont  *font.ForeignFont
	programs     []Program
	lastMapName  []byte

	lastTick              uint64
	instructionsSinceTick uint32
	rng                   uint32
	hostMouse             [2]int32
	hostButtons           uint8
	events                []HostEvent
	rgba                  []byte
	quit                  bool
	lastPresentTick       uint64
	Trace                 bool
	TraceMes              bool
	StartOverride         []byte
	InstructionCount      uint64
	maxInstructions       *uint64
	pendingMusic          []MusicCommand
}

// InstructionsPerTick 是模拟 CPU 在两次 VSYNC 之间执行的指令上限。
const InstructionsPerTick = 3000

// New 从作品目录与平台回调建引擎。
func New(g *game.Game, platform Platform) (*Engine, error) {
	exe, err := g.ReadRawFile("UK2.EXE")
	if err != nil {
		return nil, err
	}
	mem, err := NewMemFromExe(exe)
	if err != nil {
		return nil, err
	}
	kanji, err := font.LoadKanjiRom(g.Root())
	if err != nil {
		return nil, err
	}
	seed := uint32(time.Now().Unix())
	if seed == 0 {
		seed = 1
	}
	engine := &Engine{
		Mem:       mem,
		Vram:      NewVram(),
		Game:      g,
		Platform:  platform,
		Kanji:     kanji,
		rng:       seed,
		hostMouse: [2]int32{0x27f, 0x18f},
	}
	engine.lastTick = platform.Ticks()
	return engine, nil
}

// W 读数据段字。
func (e *Engine) W(off uint16) uint16 { return e.Mem.W(off) }

// Sw 读数据段有符号字。
func (e *Engine) Sw(off uint16) int16 { return e.Mem.Sw(off) }

// SetW 写数据段字。
func (e *Engine) SetW(off uint16, value uint16) { e.Mem.SetW(off, value) }

// B 读数据段字节。
func (e *Engine) B(off uint16) byte { return e.Mem.B(off) }

// SetB 写数据段字节。
func (e *Engine) SetB(off uint16, value byte) { e.Mem.SetB(off, value) }

// Rand 是 Borland C 的 rand()。
func (e *Engine) Rand() uint16 {
	e.rng = e.rng*0x015A4E35 + 1
	return uint16(e.rng>>16) & 0x7fff
}

// RandN 是原版 rand()*n/0x8000 的惯用写法。
func (e *Engine) RandN(n int32) int32 {
	return (int32(int16(e.Rand())) * n) / 0x8000
}

// Fatal 是 sub_1ECC8：致命引擎错误（带当前/下一个 MES 名）。
func (e *Engine) Fatal(code uint16) error {
	name := e.Mem.Cstr(dsPtr(CUR_MES_NAME))
	next := e.Mem.Cstr(dsPtr(NEXT_MES_NAME))
	return fmt.Errorf("uk2: engine error no=%d count=%d file=%s|%s",
		code, e.W(MES_PC), trimNul(name), trimNul(next))
}

func trimNul(bytes []byte) string {
	end := len(bytes)
	for i, b := range bytes {
		if b == 0 {
			end = i
			break
		}
	}
	return string(bytes[:end])
}

// Poll 处理宿主事件与流逝的 VSYNC 中断。
func (e *Engine) Poll() error {
	if e.quit {
		return ErrQuitRequested
	}
	events := e.events[:0]
	e.Platform.PollEvents(&events)
	mouseChanged := false
	for _, event := range events {
		switch event.Kind {
		case HostEventQuit:
			e.quit = true
		case HostEventMouseMove:
			e.hostMouse = [2]int32{event.X, event.Y}
			mouseChanged = true
		case HostEventMouseButton:
			// 触屏常在同一轮事件里上报新坐标和按下沿，先更新位置，
			// 否则点击记录仍指向上一次触摸的位置。
			if mouseChanged {
				e.mouseIrq()
			}
			bit := uint8(0)
			if event.Left {
				bit = 1
			} else {
				bit = 2
			}
			if event.Pressed {
				e.hostButtons |= bit
			} else {
				e.hostButtons &^= bit
			}
			e.mouseIrq()
			mouseChanged = false
		case HostEventKey:
			e.keyboardIrq(event.Code, event.Pressed)
		case HostEventKeyASCII:
			e.asciiKeyIrq(event.Ascii, event.Pressed)
		}
	}
	e.events = events
	if mouseChanged {
		e.mouseIrq()
	}
	now := e.Platform.Ticks()
	for e.lastTick < now {
		e.lastTick++
		e.instructionsSinceTick = 0
		e.vsyncIrq()
		e.mouseIrq()
	}
	if e.Vram.Dirty && e.lastPresentTick != e.lastTick {
		e.Present()
	}
	if e.quit {
		return ErrQuitRequested
	}
	return nil
}

// Idle 是原版忙等循环里的空转。
func (e *Engine) Idle() error {
	if e.Vram.Dirty {
		e.Present()
	}
	e.Platform.Wait()
	return e.Poll()
}

// InstructionTick 每条 MES 指令调用一次，把模拟 CPU 限速到 PC-98 的量级。
func (e *Engine) InstructionTick() error {
	e.InstructionCount++
	if e.maxInstructions != nil && e.InstructionCount > *e.maxInstructions {
		return fmt.Errorf("uk2: instruction limit %d reached", *e.maxInstructions)
	}
	e.instructionsSinceTick++
	if e.instructionsSinceTick >= InstructionsPerTick {
		tick := e.lastTick
		for e.lastTick == tick {
			if err := e.Idle(); err != nil {
				return err
			}
		}
		return nil
	}
	return e.Poll()
}

// WaitVsync 是 sub_1F8AD(1)：等到下一个 VSYNC 开始。
func (e *Engine) WaitVsync() error {
	tick := e.lastTick
	for e.lastTick == tick {
		if err := e.Idle(); err != nil {
			return err
		}
	}
	return nil
}

// WaitTicks 等待若干个 VSYNC。
func (e *Engine) WaitTicks(count uint32) error {
	for i := uint32(0); i < count; i++ {
		if err := e.WaitVsync(); err != nil {
			return err
		}
	}
	return nil
}

// DelayMs 是 sub_12574：按毫秒延时。
func (e *Engine) DelayMs(ms uint32) error {
	ticks := uint32(float64(ms)*VSyncHz/1000 + 0.999)
	return e.WaitTicks(ticks)
}

// vsyncIrq 是 sub_2146C：VSYNC 中断体。
func (e *Engine) vsyncIrq() {
	ticks := e.W(TICKS) + 1
	e.SetW(TICKS, ticks)
	for _, timer := range []uint16{TIMER_A, FRAME_TIMER} {
		if value := e.W(timer); value != 0 {
			e.SetW(timer, value-1)
		}
	}
	if e.W(CURSOR_ANIM_RATE) != 0 {
		if count := e.W(CURSOR_ANIM_COUNT); count != 0 {
			e.SetW(CURSOR_ANIM_COUNT, count-1)
		} else {
			// sub_215B1：推进动画光标帧。
			frame := e.W(CURSOR_FRAME) + 1
			if e.W(CURSOR_FRAMES) < frame {
				frame = 0
			}
			e.SetW(CURSOR_FRAME, frame)
			e.SetW(CURSOR_ANIM_COUNT, e.W(CURSOR_ANIM_RATE))
			e.Vram.Dirty = true
		}
	}
	if press := e.W(PRESS_TIMER); press != 0 {
		e.SetW(PRESS_TIMER, press-1)
		if press == 1 {
			e.SetW(RIGHT_PRESSES, 0)
			e.SetW(LEFT_PRESSES, 0)
		}
	}
	if release := e.W(RELEASE_TIMER); release != 0 {
		e.SetW(RELEASE_TIMER, release-1)
		if release == 1 {
			e.SetW(RIGHT_RELEASES, 0)
			e.SetW(LEFT_RELEASES, 0)
		}
	}
}

// mouseIrq 是 sub_2184F：鼠标事件处理。
func (e *Engine) mouseIrq() {
	if e.W(CURSOR_MODE) == 2 {
		return
	}
	buttons := e.hostButtons
	if buttons&2 != 0 {
		e.SetW(RIGHT_HELD, 1)
	} else {
		e.SetW(RIGHT_HELD, 0)
	}
	if buttons&1 != 0 {
		e.SetW(LEFT_HELD, 1)
	} else {
		e.SetW(LEFT_HELD, 0)
	}
	lifetime := uint16(e.B(EVENT_LIFETIME))
	mx, my := e.W(MOUSE_X), e.W(MOUSE_Y)
	// 按下沿/松开沿：原版用 "上次状态 + 当前状态" 的和判断。
	switch e.W(MOUSE_PREV_RIGHT) + e.W(RIGHT_HELD) {
	case 1:
		e.SetW(RIGHT_PRESS_X, mx)
		e.SetW(RIGHT_PRESS_Y, my)
		if e.W(PRESS_TIMER) == 0 {
			e.SetW(PRESS_TIMER, lifetime)
		}
		e.SetW(RIGHT_PRESSES, e.W(RIGHT_PRESSES)+1)
	case 2:
		e.SetW(RIGHT_RELEASE_X, mx)
		e.SetW(RIGHT_RELEASE_Y, my)
		if e.W(RELEASE_TIMER) == 0 {
			e.SetW(RELEASE_TIMER, lifetime)
		}
		e.SetW(RIGHT_RELEASES, e.W(RIGHT_RELEASES)+1)
	}
	switch e.W(MOUSE_PREV_LEFT) + e.W(LEFT_HELD) {
	case 1:
		e.SetW(LEFT_PRESS_X, mx)
		e.SetW(LEFT_PRESS_Y, my)
		if e.W(PRESS_TIMER) == 0 {
			e.SetW(PRESS_TIMER, lifetime)
		}
		e.SetW(LEFT_PRESSES, e.W(LEFT_PRESSES)+1)
	case 2:
		e.SetW(LEFT_RELEASE_X, mx)
		e.SetW(LEFT_RELEASE_Y, my)
		if e.W(RELEASE_TIMER) == 0 {
			e.SetW(RELEASE_TIMER, lifetime)
		}
		e.SetW(LEFT_RELEASES, e.W(LEFT_RELEASES)+1)
	}
	e.SetW(MOUSE_PREV_RIGHT, e.W(RIGHT_HELD)*2)
	e.SetW(MOUSE_PREV_LEFT, e.W(LEFT_HELD)*2)
	if e.W(CURSOR_MODE) != 0 {
		return
	}
	// 宿主报告绝对坐标；差值经过原版的缩放与钳制。
	dx := e.hostMouse[0] - int32(e.Sw(MOUSE_X))
	dy := e.hostMouse[1] - int32(e.Sw(MOUSE_Y))
	if dx == 0 && dy == 0 {
		return
	}
	x := int32(e.Sw(MOUSE_X)) + dx
	y := int32(e.Sw(MOUSE_Y)) + dy
	x = min(max(x, int32(e.Sw(MOUSE_MIN_X))), int32(e.Sw(MOUSE_MAX_X)))
	y = min(max(y, int32(e.Sw(MOUSE_MIN_Y))), int32(e.Sw(MOUSE_MAX_Y)))
	if x != int32(e.Sw(MOUSE_X)) || y != int32(e.Sw(MOUSE_Y)) {
		e.SetW(MOUSE_X, uint16(x))
		e.SetW(MOUSE_Y, uint16(y))
		if e.W(CURSOR_SHOWN) != 0 {
			e.Vram.Dirty = true
		}
	}
}

// keyboardIrq 是键盘中断处理（seg055）。
func (e *Engine) keyboardIrq(code byte, pressed bool) {
	if code >= 0x80 {
		return
	}
	if pressed {
		e.SetB(KEY_TABLE+uint16(code), 1)
	} else {
		e.SetB(KEY_TABLE+uint16(code), 0)
	}
	if e.Key(ScanShift) && e.Key(ScanGrph) && e.Key(ScanCtrl) {
		e.SetW(ABORT, 1)
	}
	if e.W(KEYS_ENABLED) == 0 {
		// 原版在禁用输入时清掉这些键，防止菜单等待被旧按键状态卡住。
		for _, off := range []uint16{0x3B, 0x3C, 0x3A, 0x3D, 0x34, 0x00, 0x1C, 0x46, 0x48, 0x4B, 0x43, 0x52} {
			e.SetB(KEY_TABLE+off, 0)
		}
	}
	if e.W(CURSOR_MODE) != 2 {
		if e.Key(ScanReturn) || e.Key(ScanSpace) {
			e.SetW(LEFT_HELD, 1)
			e.SetW(LEFT_PRESSES, 1)
		}
		if e.Key(ScanEsc) || e.Key(ScanVF1) {
			e.SetW(RIGHT_HELD, 1)
			e.SetW(RIGHT_PRESSES, 1)
		}
	}
}

// Key 返回扫描码是否按住。
func (e *Engine) Key(code byte) bool { return e.B(KEY_TABLE+uint16(code)) != 0 }

// asciiKeyIrq 按 ASCII 注入按键：在 KEY_ASCII 表里找第一个对应扫描码，
// 置位/清零 KEY_TABLE。原版的输入例程只认扫描码，这样不用硬编码键盘矩阵。
func (e *Engine) asciiKeyIrq(ascii byte, pressed bool) {
	for code := uint16(0); code < 0x80; code++ {
		if e.B(KEY_ASCII+code) != ascii {
			continue
		}
		if pressed {
			e.SetB(KEY_TABLE+code, 1)
		} else {
			e.SetB(KEY_TABLE+code, 0)
		}
		return
	}
}

// ShiftState 是 sub_21339：修饰键状态位（1 SHIFT、2 CAPS、8 GRPH、0x10 CTRL）。
func (e *Engine) ShiftState() byte {
	var state byte
	if e.Key(ScanShift) {
		state |= 1
	}
	if e.Key(ScanCtrl) {
		state |= 0x10
	}
	if e.Key(ScanGrph) {
		state |= 8
	}
	if e.Key(ScanCaps) {
		state |= 2
	}
	return state
}

// DirectionKeys 是 sub_213F4：方向键位（1 上、2 下、4 左、8 右）。
func (e *Engine) DirectionKeys() uint16 {
	var bits uint16
	if e.Key(ScanPad8) || e.Key(ScanUp) {
		bits |= 1
	}
	if e.Key(ScanPad4) || e.Key(ScanLeft) {
		bits |= 4
	}
	if e.Key(ScanPad2) || e.Key(ScanDown) {
		bits |= 2
	}
	if e.Key(ScanPad6) || e.Key(ScanRight) {
		bits |= 8
	}
	return bits
}

// PressedASCII 是 sub_2144B：第一个按下的键对应的 ASCII。
func (e *Engine) PressedASCII() byte {
	for code := uint16(0); code < 0x80; code++ {
		if e.B(KEY_TABLE+code) != 0 {
			return e.B(KEY_ASCII + code)
		}
	}
	return 0
}

// Present 把显示页（含光标）交给宿主。
func (e *Engine) Present() {
	e.rgba = e.Vram.RenderRGBA(e.rgba)
	e.drawCursor(e.rgba)
	e.Platform.Present(e.rgba)
	e.Vram.Dirty = false
	e.lastPresentTick = e.lastTick
}

// drawCursor 是软件光标（sub_21696），画在呈现帧之上。
func (e *Engine) drawCursor(rgba []byte) {
	if e.W(CURSOR_SHOWN) == 0 || e.Vram.Display != 0 {
		return
	}
	shape := uint32(e.W(CURSOR_SHAPE)) + uint32(e.W(CURSOR_FRAME))
	base := uint32(CURSOR_DATA) + shape*uint32(CURSOR_SIZE)
	x0 := int32(e.Sw(MOUSE_X))
	y0 := int32(e.Sw(MOUSE_Y))
	for row := int32(0); row < 32; row++ {
		y := y0 + row
		if y < 0 || y >= 400 {
			continue
		}
		for col := int32(0); col < 32; col++ {
			x := x0 + col
			if x < 0 || x >= 640 {
				continue
			}
			pixel := int(y)*640 + int(x)
			var color byte
			var current byte
			vramColor := e.Vram.Pixel(e.Vram.Display, int(x), int(y))
			changed := false
			for plane := uint32(0); plane < 4; plane++ {
				rec := base + (uint32(row)*4+plane)*10
				byteIndex := uint32(col / 8)
				bit := 7 - uint32(col%8)
				mask := (e.Mem.DS[(rec+byteIndex)&0xffff] >> bit) & 1
				data := (e.Mem.DS[(rec+5+byteIndex)&0xffff] >> bit) & 1
				value := (vramColor >> plane) & 1
				if mask != 0 {
					value = 0
					changed = true
				}
				if data != 0 {
					value = 1
					changed = true
				}
				color |= value << plane
				current |= ((vramColor >> plane) & 1) << plane
			}
			if changed && color != current {
				rgb := PaletteRGB(e.Vram.Palette[color])
				rgba[pixel*4], rgba[pixel*4+1], rgba[pixel*4+2] = rgb[0], rgb[1], rgb[2]
			}
		}
	}
}

// SetTextEncoding 设置游戏双字节文本的编码。
func (e *Engine) SetTextEncoding(encoding font.TextEncoding) {
	e.textEncoding = encoding
	if e.foreignFont != nil && e.foreignFont.Encoding() != encoding {
		e.foreignFont = nil
	}
}

// foreignGlyph 用系统 CJK 字体渲染非 Shift-JIS 的双字节字。
func (e *Engine) foreignGlyph(lead, trail byte) [32]byte {
	if e.foreignFont == nil {
		e.foreignFont = font.LoadForeignFont(e.textEncoding)
	}
	return e.foreignFont.Glyph(lead, trail)
}

// Music 把音乐命令转交宿主。
func (e *Engine) Music(command MusicCommand) {
	e.Platform.Music(command)
}

// QuitRequested 判断一个错误是不是宿主请求退出。
func QuitRequested(err error) bool { return errors.Is(err, ErrQuitRequested) }

// heapFree 释放一个远指针堆块。
func (e *Engine) heapFree(ptr FarPtr) { e.Mem.Free(ptr) }

// SetInstructionLimit 限制总指令数（离线工具/测试用）。
func (e *Engine) SetInstructionLimit(limit uint64) { e.maxInstructions = &limit }

// DebugDump 是给诊断用的引擎状态摘要：调色板、页面、全部窗口对象
// 和显示页的颜色直方图。
func (e *Engine) DebugDump() string {
	var out strings.Builder
	fmt.Fprintf(&out, "palette:")
	for _, word := range e.Vram.Palette {
		fmt.Fprintf(&out, " %03x", word)
	}
	out.WriteString("\n")
	fmt.Fprintf(&out, "pages display=%d access=%d mouse=(%d, %d) cursor=%d\n",
		e.Vram.Display, e.Vram.Access, e.Sw(MOUSE_X), e.Sw(MOUSE_Y), e.W(CURSOR_SHOWN))
	for i := int32(0); i < e.objCount(); i++ {
		o := e.objAt(i)
		fmt.Fprintf(&out, "obj[%d] id=%d flags=%04x rect=(%d,%d)-(%d,%d) size=%dx%d style=%d text=%08x fn=%08x map=%08x\n",
			i, e.ob(o, 0x2b), e.ow(o, 0x28),
			e.osw(o, 0x0a), e.osw(o, 0x0c), e.osw(o, 0x0e), e.osw(o, 0x10),
			e.osw(o, 0x12), e.osw(o, 0x14), e.ob(o, 0x2a),
			e.od(o, 0x2e), e.od(o, 0), e.od(o, 0x4e))
		if text := e.od(o, 0x2e); text != 0 {
			fmt.Fprintf(&out, "    text: %q\n", e.Mem.Cstr(text))
		}
	}
	var colors [16]int
	for y := 0; y < 400; y++ {
		for x := 0; x < 640; x++ {
			colors[e.Vram.Pixel(0, x, y)]++
		}
	}
	fmt.Fprintf(&out, "page0 colour histogram: %v\n", colors)
	return out.String()
}
