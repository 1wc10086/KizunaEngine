// 系统命令分派：替代 Rust 的 dispatch::run + handlers 分发层。
//
// 约定与 Rust Call 一致：参数按 argument(distance) 读，distance=4 是第一个
// 参数（栈顶最近压入），第 n 个参数用 arg(n)。完成时 flags 低字节是弹栈字节数，
// 必须与实际读过的参数数一致，否则下一条指令读到的栈就错位了——这是整个 VM
// 最容易写错的地方，写每条命令时先数参数个数再写 complete 的字节数。
package session

import (
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/brand/cmvs/vm"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// callCtx 是一次系统命令调用的上下文。
type callCtx struct {
	s   *Session
	m   *vm.Machine
	cmd uint16
}

func (c *callCtx) arg(n int) (uint32, error) {
	v, err := c.m.Argument(4 * n)
	if err != nil {
		return 0, fmt.Errorf("cmvs: cmd 0x%x arg%d: %w", c.cmd, n, err)
	}
	return v, nil
}

func (c *callCtx) argI(n int) (int32, error) {
	v, err := c.arg(n)
	return int32(v), err
}

func (c *callCtx) argS(n int) ([]byte, error) {
	raw, err := c.arg(n)
	if err != nil {
		return nil, err
	}
	b, err := c.m.ResolveString(raw)
	if err != nil {
		return nil, fmt.Errorf("cmvs: cmd 0x%x str%d: %w", c.cmd, n, err)
	}
	return b, nil
}

func (c *callCtx) args(n int) ([]uint32, error) {
	out := make([]uint32, n)
	for i := 0; i < n; i++ {
		v, err := c.arg(i + 1)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// done 以给定返回词完成命令；若返回词带 yield 位则停本帧（stop=true）。
func (c *callCtx) done(flags uint16) (bool, error) {
	kind, err := c.m.CompleteSystemStep(flags)
	if err != nil {
		return false, err
	}
	return kind == vm.StepYield, nil
}

// finish 是常规完成（带 advances 位、弹出 nArgs*4 字节）。
func (c *callCtx) finish(nArgs int) (bool, error) {
	return c.done(0x4000 | uint16(4*nArgs))
}

// yield 挂起等待：命令保持 pending，下一帧重新分派同一条（Rust 的 call.wait）。
func (c *callCtx) yield() (bool, error) {
	if _, err := c.m.YieldPendingSystem(); err != nil {
		return false, err
	}
	return true, nil
}

// wait 这次先等待（yield），等 doneCond 为真时改用 complete 放行。
// 这是 Rust 等待类命令的统一模式：每帧 pump 都会重新进来判断一次。
func (c *callCtx) setResult(slot int, v uint32) {
	_ = c.m.State.SetSystemInteger(uint32(slot), v)
}

func (c *callCtx) set0(v uint32) { c.setResult(0, v) }
func (c *callCtx) set0b(b bool) {
	if b {
		c.set0(1)
	} else {
		c.set0(0)
	}
}

// dispatch 分派一条已翻译的系统命令号。返回 (stop, err)：
// stop=true 表示本帧停在等待点（pump 返回当前步）；err 非空表示命令失败。
func (s *Session) dispatch(cmd uint16) (core.Step, bool, error) {
	c := &callCtx{s: s, m: s.cur(), cmd: cmd}
	stop, err := s.dispatchCmd(c)
	if err == nil && (cmd >= 0x2d0 && cmd <= 0x2e9 || cmd == 0x2f8 ||
		cmd >= 0x238 && cmd <= 0x23e || cmd == 0x5ed || cmd == 0x13d) {
		s.preferencesDirty = true
	}
	if err == nil && s.mayChangeFrame(cmd) {
		s.dirty = true
	}
	return s.currentStepLocked(), stop, err
}

// Polling commands can run once per tick while a menu or message is idle.
func (s *Session) mayChangeFrame(cmd uint16) bool {
	switch cmd {
	case 0x27, 0x33, 0x34, 0x3f, 0x44, 0x45,
		0x4f, 0x51, 0x112, 0x119, 0x11f, 0x14b, 0x14c, 0x14d, 0x159, 0x15e,
		0x15f, 0x17b, 0x18d, 0x194, 0x195, 0x196, 0x197, 0x1e4, 0x1e9, 0x1ee, 0x1f3, 0x1f8, 0x1fd, 0x223, 0x2c6,
		0x383, 0x390, 0x398, 0x39b, 0x39d, 0x39e, 0x39f, 0x3a0:
		return false
	}
	return s.isSceneCmd(cmd) || s.isTextCmd(cmd) ||
		cmd == 0x170 || cmd == 0x3c || cmd == 0x3d || cmd == 0x3e ||
		cmd == 0x20c || cmd >= 0x225 && cmd <= 0x229 || cmd >= 0x22f && cmd <= 0x232 ||
		cmd >= 0x280 && cmd <= 0x297 || cmd >= 0x2a0 && cmd <= 0x2ae ||
		cmd >= 0x304 && cmd <= 0x306 || cmd == 0x2d1 || cmd == 0x1 || cmd == 0x3
}

func (s *Session) dispatchCmd(c *callCtx) (bool, error) {
	cmd := c.cmd
	if s.family == format.SaveFamilyCVNS && cvnsMessageCommand(cmd) {
		return s.cmvsCvnsMessage(c)
	}
	// 先处理有专用转移语义的命令（CompleteSystem 对它们报错，必须单独走）。
	switch cmd {
	case 0x80:
		return s.cmdSwitchMain(c)
	case 0x81, 0x412:
		return s.cmdEnterCommon(c)
	case 0x8a:
		return s.cmdCallCallback(c)
	}

	// 按能力分组（与 Rust registry 的 Capability 一一对应）。
	switch {
	case cmd == 0x1 || cmd == 0x3 || cmd == 0x28c || cmd == 0x28e ||
		cmd == 0x2b5 || cmd == 0x2b6 || cmd == 0x2b7 || cmd == 0x2b8 ||
		cmd == 0x2bc || cmd == 0x2bd || cmd == 0x2be || cmd == 0x5ab || cmd == 0x5ac:
		return s.cmdRuntime(c)
	case cmd == 0x2b2:
		return s.cmdSnapshotPolicy(c)
	case cmd == 0x153 || cmd == 0x158 || cmd == 0x512 || cmd == 0x520 || cmd == 0x610 || cmd == 0x611:
		return s.cmdMessageWait(c)
	case cmd == 0x88 || cmd == 0x89 || cmd == 0x8b || cmd == 0x8c || cmd == 0x83 || cmd == 0x42a:
		return s.cmdScriptControlMisc(c)
	case cmd == 0x128 || cmd == 0x5c0:
		return s.cmdSystemRead(c)
	case cmd == 0x129 || cmd == 0x5c1:
		return s.cmdSystemWrite(c)
	case cmd == 0x2b3 || cmd == 0x2b4 || cmd == 0x2bb || cmd == 0x5a1:
		return s.cmdSaveMenu(c)
	case (cmd >= 0x10 && cmd <= 0x1f) || cmd == 0x90 || cmd == 0x91 || cmd == 0x92 || cmd == 0x93 || cmd == 0x94 || cmd == 0x98 ||
		cmd == 0x402 || cmd == 0x425 || cmd == 0x426 || cmd == 0x42d || cmd == 0x42f ||
		(cmd >= 0x50b && cmd <= 0x50d) || (cmd >= 0x268 && cmd <= 0x26e):
		return s.cmdBootstrap(c)
	case cmd == 0x34d:
		return s.cmdFunctionKeysPolicy(c)
	case isPlatformCmd(cmd):
		return s.cmdPlatform(c)
	case cmd == 0x13d:
		return s.cmdFontDialog(c)
	case cmd == 0x3c || cmd == 0x304 || cmd == 0x305 || cmd == 0x306 || cmd == 0x3d || cmd == 0x3e:
		return s.cmdCapture(c)
	case cmd >= 0x2a0 && cmd <= 0x2a8 || cmd == 0x2ae:
		return s.particleCommand(c)
	case cmd >= 0x330 && cmd <= 0x332:
		return s.collisionMeshCommand(c)
	case cmd >= 0x290 && cmd <= 0x297 || cmd == 0x2af:
		return s.legacyEffectCommand(c)
	case cmd >= 0x280 && cmd <= 0x28b:
		return s.cmdSequenceEffects(c)
	case cmd == 0xc0 || cmd == 0xc1 || cmd == 0xc2 || cmd >= 0xc4 && cmd <= 0xc6 || cmd == 0x308 || cmd == 0x309 || cmd == 0x30a || cmd == 0x30b || cmd == 0x30c || cmd == 0x30e || cmd == 0x31a || cmd == 0x31e || cmd == 0x4c0:
		return s.cmdMovie(c)
	case cmd == 0x20c || cmd >= 0x225 && cmd <= 0x227 || cmd == 0x229 || cmd >= 0x22f && cmd <= 0x232:
		return s.cmdQuakeStrip(c)
	}
	// 文本对象/窗口/直写（Text/TextState/Windows 家族与 CVNS 窗口命令）。
	if cmd >= 0x380 && cmd <= 0x3a0 {
		return s.auxiliaryCommand(c)
	}
	if cmd == 0x194 || cmd == 0x15f {
		return s.cmdWindowPointerButtons(c)
	}
	if s.isTextCmd(cmd) {
		return s.cmdText(c)
	}
	// 窗口图像。
	if cmd == 0x170 {
		return s.cmdWindowImages(c)
	}
	// 输入、按钮、列表。
	if isInputCmd(cmd) {
		return s.cmdInput(c)
	}
	if isButtonCmd(cmd) {
		return s.cmdButtons(c)
	}
	// 场景对象/画面/相机/淡入/遮罩/轨道。
	if s.isSceneCmd(cmd) {
		return s.cmdScene(c)
	}
	// 音频家族（CMVS 0xa0.. 与 CVNS 0x4a0..）。
	if isAudioCmd(cmd) {
		return s.cmdAudio(c)
	}
	// 等待类（淡入/遮罩/地震/条纹/图像替换/相机等待）。
	if isWaitCmd(cmd) {
		return s.cmdWaitEffects(c)
	}
	// 手势 0x350..。
	if cmd >= 0x350 && cmd <= 0x369 {
		return s.cmdGesture(c)
	}
	// 服务类：数学/字符串/随机/计时/历史/设置/标志/popup/存档标题信息/效果开关。
	if stop, handled, err := s.cmdServices(c); handled {
		return stop, err
	}
	if cmd == 0x2d1 {
		return s.cmdEffectsSetting(c)
	}
	// CVNS 配置读写与计时特殊命令由 services 处理（含 0x403..0x41f 与 0x417/0x42e）。
	// 走到这里的都是 Rust 注册表里有、但本移植还没细化的命令：
	// 按"读满参数并完成"的方式放行，避免整场游戏卡死在一条 unhandled 上。
	// 参数个数按 clone 的保守规则取：宁可多读不可少读？多读会提前读到错误栈位。
	// 因此这里只能按命令号查表（见 unknownArgCount），查不到才报错——
	// 沉默地完成错的概率比报错更难排查，报错信息由 CI/日志能直接定位。
	if n, ok := unknownArgCount(cmd); ok {
		if _, err := c.args(n); err != nil {
			return false, err
		}
		c.set0(0)
		return c.finish(n)
	}
	return false, fmt.Errorf("cmvs: unhandled system command 0x%x (0x%x)", cmd, cmd+0x2000)
}

func isPlatformCmd(cmd uint16) bool {
	switch cmd {
	case 0x8f, 0x99, 0x160, 0x161, 0x163, 0x164, 0x16b, 0x16c, 0x16d, 0x16e, 0x16f,
		0x2b0, 0x2c8, 0x2c9, 0x2ca, 0x2fc, 0x2fd, 0x2ff,
		0x629, 0x62b, 0x62c, 0x62d, 0x62e:
		return true
	}
	return false
}

// ---------------- 运行时（存档槽/退出/重置） ----------------

func (s *Session) cmdRuntime(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x1: // quit
		if _, err := c.args(0); err != nil {
			return false, err
		}
		if err := s.savePreferences(); err != nil {
			return false, err
		}
		if s.systemSaveReady {
			if err := s.writeSystemSave(); err != nil {
				return false, err
			}
		}
		s.quit = true
		return c.finish(0)
	case 0x3: // reset
		if _, err := c.args(0); err != nil {
			return false, err
		}
		stop, err := c.finish(0)
		if err != nil {
			return false, err
		}
		return stop, s.resetSessionLocked()
	case 0x2b5: // load replaces the active VM and its stack
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if slot > 999 || (s.family == format.SaveFamilyCVNS && slot == 0) {
			return c.finish(1)
		}
		if err := s.loadNativeSave(int(slot)); err != nil {
			return false, err
		}
		if machine := s.cur(); machine.RepeatCount != 0 {
			machine.RepeatCount++
		}
		return false, nil
	case 0x2b6:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if slot <= 999 && (s.family != format.SaveFamilyCVNS || slot != 0) {
			if err := s.saveScriptSlot(s.localIndex(int(slot))); err != nil {
				return false, err
			}
		}
		return c.finish(1)
	case 0x28c, 0x28e:
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		if err := s.editSlots(a[0], a[1], c.cmd == 0x28c); err != nil {
			return false, err
		}
		return c.finish(2)
	case 0x2bc, 0x5ab:
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		comment, err := c.m.ResolveString(a[1])
		if err != nil {
			return false, err
		}
		changed, err := s.setSlotComment(a[0], comment)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0b(changed)
		return false, nil
	case 0x2b8:
		return s.cmdBuildThumbnail(c)
	case 0x2be:
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		changed, err := s.setSlotMeta(a[0], a[1], a[2])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		c.set0b(changed)
		return false, nil
	case 0x2b7: // 返回标签日期最新的槽位；同一日期保留第一个。
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		start, count := int32(a[0]), int32(a[1])
		latest, err := s.latestSlot(start, count)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0(uint32(latest))
		return false, nil
	case 0x2bd, 0x5ac:
		return s.cmdSlotInfo(c)
	}
	return false, fmt.Errorf("cmvs: unhandled runtime command 0x%x", c.cmd)
}

// bankSlotOf 把 StringBank 引用解成槽号（越界按 Rust 的钳制语义取 0）。
func bankSlotOf(m *vm.Machine, raw uint32) int {
	ref := vm.DecodeStringRef(raw)
	if ref.Kind != vm.StringRefStringBank {
		return -1
	}
	if ref.Offset >= m.State.StringSlots() {
		return 0
	}
	return int(ref.Offset)
}

// encodeText 把字符串编码回游戏编码（CP932）。字符串槽内部存游戏编码字节，
// VM 的字符串表达式比较按字节进行，存 UTF-8 会让 == 比较永远失败。
func encodeText(s string) string {
	if b, err := textcodec.EncodeCP932(s); err == nil {
		return string(b)
	}
	return s
}

func (s *Session) resetSessionLocked() error {
	// Rust RESET：清瞬态宿主/场景/消息，重启主脚本入口，保留设置与 VM 变量表。
	name := s.mainScriptName
	var script *format.Script
	var err error
	if s.layout.StartScript != "" {
		var data []byte
		data, err = readLooseFile(s.layout.StartScript)
		if err == nil {
			script, err = decodeScriptResource(data, name, s.layout.StartScript)
		}
	} else {
		script, err = s.readScriptByName(name)
	}
	if err != nil {
		return err
	}
	s.switchMainScript(name, script)
	s.scene = newSceneState()
	s.cvns = nil
	s.message = newMessageState()
	s.auxiliary = auxTextHost2{}
	s.cvnsMessages = cvnsMsgHost{}
	s.cvnsTexts = [textObjects]*fontCellText{}
	s.effects = nil
	s.effectSounds = nil
	s.nativeSE = [48]nativeSE{}
	s.bgmNames = [2][]byte{}
	s.sceneTitle = nil
	s.effectView = camNewDeviceView(0)
	s.buttons = newButtonState()
	s.seqState = newSequenceState()
	s.history = nil
	s.stopHostMovie()
	s.stopNativeMovie()
	s.nativeScenes = [3]*nativeMovie{}
	s.namePending = nil
	s.dialogPending = nil
	s.finished = false
	s.popupEnabled = true
	s.cvnsMenuTriggered = false
	s.saveThumbnail = nil
	s.scriptCheckpoint = nil
	s.captureRequested, s.screenCapture = false, nil
	s.gesture.reset()
	return nil
}

func (s *Session) cmdSnapshotPolicy(c *callCtx) (bool, error) {
	checkpoint := s.captureScriptCheckpoint(c.m.PC+2, 0)
	if _, err := c.finish(0); err != nil {
		return false, err
	}
	if err := c.m.State.SetBit(0, false); err != nil {
		return false, err
	}
	s.scriptCheckpoint = checkpoint
	return false, nil
}

// ---------------- 脚本控制 ----------------

func (s *Session) cmdSwitchMain(c *callCtx) (bool, error) {
	name, err := c.argS(1)
	if err != nil {
		return false, err
	}
	script, err := s.readScriptByName(name)
	if err != nil {
		return false, err
	}
	// 先校验栈上参数字节确实存在再转移（Rust switch_main_core 的 peek 语义）。
	if _, err := c.arg(1); err != nil {
		return false, err
	}
	s.switchMainScript(name, script)
	c.m = s.cur()
	checkpoint := s.captureScriptCheckpoint(c.m.PC, c.m.RepeatCount)
	if err := c.m.State.SetBit(0, false); err != nil {
		return false, err
	}
	s.scriptCheckpoint = checkpoint
	// 新主机器的 pending 已空、PC 在入口；旧机器被丢弃，不用再完成原命令。
	return false, nil
}

func (s *Session) cmdEnterCommon(c *callCtx) (bool, error) {
	var slot uint32
	var name []byte
	var argBytes int
	if c.cmd == 0x412 {
		n, err := c.argS(1)
		if err != nil {
			return false, err
		}
		name = n
		slot = 0
		argBytes = 4
	} else {
		sl, err := c.arg(1)
		if err != nil {
			return false, err
		}
		n, err := c.argS(2)
		if err != nil {
			return false, err
		}
		slot = sl
		name = n
		argBytes = 8
	}
	script, err := s.readScriptByName(name)
	if err != nil {
		return false, err
	}
	if err := s.enterCommonScript(int(slot), name, script, argBytes); err != nil {
		return false, err
	}
	c.m = s.cur()
	return false, nil
}

func (s *Session) cmdCallCallback(c *callCtx) (bool, error) {
	slotRaw, err := c.arg(1)
	if err != nil {
		return false, err
	}
	slot := int(slotRaw & 63)
	cb := s.callbacks[slot]
	if cb == nil || !cb.enabled {
		return false, fmt.Errorf("cmvs: callback %d is absent or disabled", slot)
	}
	if err := s.callOtherScript(cb.scriptSlot, cb.target); err != nil {
		return false, err
	}
	c.m = s.cur()
	return false, nil
}

func (s *Session) cmdScriptControlMisc(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x89, 0x8c: // automatic callbacks / suspend callbacks
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if c.cmd == 0x89 {
			s.cbAutoOn = v != 0
		} else {
			s.cbSuspend = v != 0
		}
		s.bootSettings[0x2000+c.cmd] = boolU32(v != 0)
		return c.finish(1)
	case 0x83: // script control words
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		s.bootSettings[0x2000+c.cmd] = a[1] | (a[0] << 16)
		return c.finish(2)
	case 0x88: // register callback
		a, err := c.args(5)
		if err != nil {
			return false, err
		}
		slot := a[0]
		if slot > 63 {
			return false, fmt.Errorf("cmvs: callback slot outside 0..63")
		}
		target := a[1]
		if target != ^uint32(0) && !c.m.IsBoundary(target) {
			return false, fmt.Errorf("cmvs: callback target is not an instruction boundary")
		}
		s.callbacks[slot] = &callbackRec{
			scriptSlot: s.curSlot,
			target:     target,
			params:     [3]uint32{a[4], a[3], a[2]},
			enabled:    target != ^uint32(0),
			tick:       uint64(s.clockMS),
		}
		return c.finish(5)
	case 0x8b: // disable callback
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if slot > 63 {
			return false, fmt.Errorf("cmvs: callback slot outside 0..63")
		}
		if cb := s.callbacks[slot]; cb != nil {
			cb.enabled = false
			cb.target = ^uint32(0)
		}
		s.armed[slot] = false
		return c.finish(1)
	case 0x42a: // CVNS arm callback slot
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if s.bootSettings[0x2089] != 0 && slot >= 1 && slot < 64 {
			if cb := s.callbacks[slot]; cb != nil && cb.enabled {
				s.armed[slot] = true
			}
		}
		return c.finish(1)
	}
	return false, fmt.Errorf("cmvs: unhandled script-control command 0x%x", c.cmd)
}

func boolU32(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// ---------------- bootstrap（资源路径登记与初始变量） ----------------

func (s *Session) cmdBootstrap(c *callCtx) (bool, error) {
	cmd := c.cmd
	// 带键登记（0x2268..0x226e）：目标表 + CPZ7 参数一起登记。
	if target, _, keyed := keyedTarget(cmd); keyed {
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		slot := a[0]
		limit := uint32(regCapOthers)
		if target == strImage {
			limit = imageSlots
		} else if target == 0x2019 {
			limit = extraRegCap
		} else if target == strScript {
			limit = scriptSlots
		}
		name, err := c.m.ResolveString(a[1])
		if err != nil {
			return false, err
		}
		if uint32(len(name)) >= 2048 {
			return false, fmt.Errorf("cmvs: resource path too long")
		}
		if slot < limit {
			key := slotKey{uint16(target), slot}
			s.bootPaths[key] = append([]byte{}, name...)
			s.bootParams[key] = format.Cpz7Params{DirectoryKey: a[2], FileKey: a[3], IndexSeed: a[4], ResourceKey: a[5]}
			s.archives = nil
			if target == strImage || target == 0x2017 {
				s.imageCache = nil
			}
		}
		return c.finish(6)
	}
	switch {
	case cmd >= 0x10 && cmd <= 0x14 || cmd == resStand || cmd == 0x19 || cmd == 0x1a:
		slot, err := c.arg(1)
		if err != nil {
			return false, err
		}
		name, err := c.argS(2)
		if err != nil {
			return false, err
		}
		limit := regLimit(cmd)
		if slot >= limit {
			return false, fmt.Errorf("cmvs: resource path slot outside supported range")
		}
		if len(name) >= 2048 {
			return false, fmt.Errorf("cmvs: resource path too long")
		}
		key := slotKey{0x2000 + cmd, slot}
		// 与 Rust 一样：普通登记清掉该格的 CPZ7 参数（无键档案）。
		s.bootPaths[key] = append([]byte{}, name...)
		delete(s.bootParams, key)
		if cmd == resImage || cmd == resStand {
			// A new archive can shadow a resource loaded with the same name.
			s.imageCache = nil
		}
		return c.finish(2)
	case cmd == 0x15 || cmd == 0x16:
		name, err := c.argS(1)
		if err != nil {
			return false, err
		}
		s.bootPaths[slotKey{0x2000 + cmd, 0}] = append([]byte{}, name...)
		return c.finish(1)
	case cmd == 0x98: // register cursor
		name, err := c.argS(1)
		if err != nil {
			return false, err
		}
		id := uint32(len(s.cursorNames())) + 1
		s.cursorNamesVec = append(s.cursorNamesVec, append([]byte{}, name...))
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(id)
		return false, nil
	case cmd >= 0x91 && cmd <= 0x94: // initialize bits/integers/floats/strings
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		start, count := int32(a[0]), int32(a[1])
		if start < 0 || count < 0 {
			return false, fmt.Errorf("cmvs: negative initialization range")
		}
		var ierr error
		switch cmd {
		case 0x91:
			ierr = c.m.State.FillBits(uint32(start), uint32(count), a[2] != 0)
		case 0x92:
			ierr = c.m.State.FillIntegers(uint32(start), uint32(count), int32(a[2]))
		case 0x93:
			ierr = c.m.State.FillFloats(uint32(start), uint32(count), a[2])
		case 0x94:
			b, rerr := c.m.ResolveString(a[2])
			if rerr != nil {
				return false, rerr
			}
			ierr = c.m.State.FillStrings(uint32(start), uint32(count), b)
		}
		if ierr != nil {
			return false, ierr
		}
		return c.finish(3)
	case cmd == 0x1d || cmd == 0x1e || cmd == 0x1f || cmd == 0x402 || cmd == 0x42d || cmd == 0x42f ||
		(cmd >= 0x50b && cmd <= 0x50d):
		v, err := c.arg(1)
		if err != nil {
			return false, err
		}
		s.bootSettings[0x2000+cmd] = v
		if cmd == 0x402 {
			s.frameIntervalMS = v
		}
		if cmd == 0x1d {
			s.gameID = v
		}
		return c.finish(1)
	case cmd == 0x90: // startup setting with no argument
		s.bootSettings[0x2000+cmd] = 1
		return c.finish(0)
	}
	return false, fmt.Errorf("cmvs: unhandled bootstrap command 0x%x", cmd)
}

// cursorNames 返回已登记的光标名（0x98 的返回值就是其序号）。
func (s *Session) cursorNames() [][]byte { return s.cursorNamesVec }

// ---------------- 平台命令 ----------------

func (s *Session) cmdPlatform(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x160: // window title
		b, err := c.argS(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.info.Title = decodeText(b)
		return false, nil
	case 0x161: // scene title
		name, err := c.argS(1)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		s.sceneTitle = append([]byte(nil), name...)
		return false, nil
	case 0x163: // fullscreen query
		if _, err := c.args(0); err != nil {
			return false, err
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(1) // Android 宿主恒全屏，与其它品牌一致
		return false, nil
	case 0x164: // A window mode change is a frame boundary in the VM.
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		return c.done(0xc004)
	case 0x16b: // shader capability query
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(3) // 软件合成宿主的基础着色能力位。
		return false, nil
	case 0x16c: // render mode query
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(1) // 软件合成模式（与研究宿主一致）
		return false, nil
	case 0x16d, 0x2c9, 0x2fd, 0x629:
		// 独立读取设置参数。显示策略由宿主应用；这些命令不覆盖系统结果槽。
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		return c.finish(1)
	case 0x16f, 0x2c8, 0x2ca, 0x2fc, 0x2ff, 0x62e:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	case 0x16e: // reset window size
		if _, err := c.args(0); err != nil {
			return false, err
		}
		return c.finish(0)
	case 0x2b0:
		return s.cmdThumbnailConfig(c)
	case 0x8f: // icon
		if _, err := c.argS(1); err != nil {
			return false, err
		}
		return c.finish(1)
	case 0x99: // cursor (set cursor image id)
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		return c.finish(1)
	case 0x62b, 0x62d:
		if _, err := c.arg(1); err != nil {
			return false, err
		}
		return c.finish(1)
	case 0x62c: // aspect mode query
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled platform command 0x%x", c.cmd)
}

func (s *Session) cmdFontDialog(c *callCtx) (bool, error) {
	// 字体选择对话框：Android 宿主无原生对话框，直接报取消（与 Rust 的无字体后端路径一致）。
	// 参数布局按 Rust FontDialog：读满参数后完成并写结果 0。
	if _, err := c.arg(1); err != nil {
		return false, err
	}
	_ = c.argS
	if _, err := c.finish(1); err != nil {
		return false, err
	}
	c.set0(0)
	return false, nil
}

func (s *Session) cmdCapture(c *callCtx) (bool, error) {
	switch c.cmd {
	case 0x304, 0x305, 0x306:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		switch c.cmd {
		case 0x304:
			s.captureRequested = true
		case 0x305:
			s.captureRequested, s.screenCapture = false, nil
		case 0x306:
			c.set0b(s.screenCapture != nil)
		}
		return false, nil
	case 0x3c, 0x3d, 0x3e:
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		target := s.scene.Object(a[0])
		if target == nil || int32(a[1]) >= 0 {
			return false, fmt.Errorf("cmvs: screen capture needs an existing root object")
		}
		image := s.screenCapture
		if c.cmd != 0x3c {
			image = s.opaqueScreenCapture()
		} else if image == nil {
			return false, fmt.Errorf("cmvs: no deferred screen capture is available")
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		// The captured frame replaces only the object's image. Menus create
		// child button objects before attaching the captured background.
		target.Image, target.ImageName, target.ImageFilter = image, nil, nil
		if c.cmd == 0x3c {
			s.captureRequested, s.screenCapture = false, nil
		}
		c.set0(1)
		s.beatDirty()
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled capture command 0x%x", c.cmd)
}

func (s *Session) opaqueScreenCapture() *format.Image {
	image := s.captureFrameImage()
	for i := 3; i < len(image.RGBA); i += 4 {
		image.RGBA[i] = 255
	}
	image.SetSourceAlpha(false)
	return image
}

func (s *Session) finishScreenCapture() {
	s.screenCapture = s.opaqueScreenCapture()
	s.captureRequested = false
}

// ---------------- 系统存档读写 ----------------

func (s *Session) saveDirPath() string {
	if p, ok := s.bootPaths[slotKey{strSaveDir, 0}]; ok && len(p) > 0 {
		if resolved, ok := s.resolveUnder(p); ok {
			return resolved
		}
	}
	return s.root
}

// ---------------- 功能键策略 ----------------

func (s *Session) cmdFunctionKeysPolicy(c *callCtx) (bool, error) {
	// Rust 的 Input 分支：0x234d 无参数、完成时不弹栈（0x4000）。不要在这里读 arg(1)，
	// 脚本没压参数时读会直接报错把游戏卡死。
	s.funcKeysOn = true
	return c.finish(0)
}

// ---------------- 输入查�� ----------------

func isInputCmd(cmd uint16) bool {
	if cmd >= 0x19a && cmd <= 0x1bd {
		return true
	}
	switch cmd {
	case 0xc8, 0xc9, 0xca, 0x2ef, 0x344, 0x345, 0x346, 0x347, 0x34a, 0x34b, 0x34e, 0x34f, 0x35c, 0x35d,
		0x433, 0x438, 0x439, 0x43a, 0x43b, 0x43c, 0x43d, 0x440, 0x442, 0x447, 0x46c, 0x46e:
		return true
	}
	return false
}

var actionCommands = map[uint16]int{
	0x19c: 15, 0x19e: 16, 0x1a0: 0, 0x1a2: 1, 0x1a4: 7, 0x1a6: 8,
	0x1a8: 6, 0x1aa: 9, 0x1ac: 10, 0x1ae: 11, 0x1b0: 12, 0x1b2: 13,
	0x1b4: 14, 0x1b6: 2, 0x1b8: 3, 0x1ba: 4, 0x1bc: 5,
	0x344: 22, 0x346: 23, 0x34a: 20,
}

func (s *Session) cmdInput(c *callCtx) (bool, error) {
	cmd := c.cmd
	// CVNS 输入（0x2433..）。
	switch cmd {
	case 0x433: // warp pointer
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		s.pointerX, s.pointerY = int32(a[0]), int32(a[1])
		s.pointerMoved = true
		return c.finish(2)
	case 0x438:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(uint32(s.cvnsWheel))
		return false, nil
	case 0x439:
		s.cvnsWheel = 0
		return c.finish(0)
	case 0x43a:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	case 0x43b:
		return c.finish(0)
	case 0x43c:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(1)
		return false, nil
	case 0x43d:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		if s.heldAct[actionLeft] {
			c.set0(1)
		} else {
			c.set0(0)
		}
		return false, nil
	case 0x440: // poll input bitmask
		peek, err := c.arg(1)
		if err != nil {
			return false, err
		}
		mask := s.cvnsEdges
		if s.heldAct[actionLeft] {
			mask |= 1
		}
		if s.heldAct[actionRight] {
			mask |= 2
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		c.set0(mask)
		if peek == 0 {
			s.cvnsEdges = 0
		}
		return false, nil
	case 0x442: // query input code
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		codes := []uint32{0, 0, 0, 0}
		if s.heldAct[actionLeft] {
			codes[0] = 1
		}
		if s.heldAct[actionRight] {
			codes[1] = 3
		}
		c.setResult(0, codes[0])
		c.setResult(1, codes[1])
		c.setResult(2, codes[2])
		c.setResult(3, codes[3])
		return false, nil
	case 0x447:
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0b(s.flags.skip || s.heldAct[actionSkipKey])
		return false, nil
	case 0x46c, 0x46e: // 左键脉冲置位/清除
		return c.finish(0)
	}
	if cmd == 0xc8 {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.setResult(1, uint32(s.pointerX))
		c.setResult(2, uint32(s.pointerY))
		return false, nil
	}
	if cmd == 0xc9 {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0b(s.pointerMoved)
		return false, nil
	}
	if cmd == 0xca {
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		left, top, w, h := int32(a[0]), int32(a[1]), int32(a[2]), int32(a[3])
		if w > 0 && h > 0 && len(s.hitRects) < 256 {
			s.hitRects = append(s.hitRects, [4]int32{left, top, w, h})
		}
		hit := s.pointerX >= left && s.pointerX <= left+w && s.pointerY >= top && s.pointerY <= top+h
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		c.set0b(hit)
		return false, nil
	}
	if cmd == 0x35c || cmd == 0x35d {
		a := actionLeft
		if cmd == 0x35d {
			a = actionRight
		}
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0b(s.pressedAct[a])
		return false, nil
	}
	if cmd == 0x19a {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		s.pressedAct = [actionCount]bool{}
		s.releasedAct = [actionCount]bool{}
		return false, nil
	}
	if cmd == 0x34e {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(s.funcKey)
		return false, nil
	}
	if cmd == 0x34f {
		s.funcKey = 0
		return c.finish(0)
	}
	if cmd == 0x2ef {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0b(s.flags.skip || s.heldAct[actionSkipKey] || s.heldAct[actionShift])
		return false, nil
	}
	if action, ok := actionCommands[cmd&^1]; ok {
		// 偶数命令查询：结果0=松开沿，结果4=按下保持；奇数命令消耗该动作。
		if cmd&1 == 0 {
			if _, err := c.finish(0); err != nil {
				return false, err
			}
			if action < actionCount {
				c.set0b(s.releasedAct[action])
				c.setResult(4, boolU32(s.heldAct[action]))
			}
			return false, nil
		}
		if action < actionCount {
			s.pressedAct[action] = false
			s.releasedAct[action] = false
		}
		return c.finish(0)
	}
	// 0x19c..0x1bd 里没在表中的奇数命令（如动作7/8 没有消耗命令）按 Rust 是未注册，
	// 但为不卡关按完成处理并写 0。
	if cmd >= 0x19a && cmd <= 0x1bd {
		if _, err := c.finish(0); err != nil {
			return false, err
		}
		c.set0(0)
		return false, nil
	}
	return false, fmt.Errorf("cmvs: unhandled input command 0x%x", cmd)
}

// ---------------- 未细化命令的参数表 ----------------

// unknownArgCount 给少数还没逐项核对参数的命令一个弹栈字节数（参数个数）。
// 规则来源：Rust handler 里 argument(...) 的最高 distance。新增命令时优先在这里登记，
// 不要直接在 dispatch 里猜。返回值 ok=false 时 dispatch 会报错（宁错显形）。
func unknownArgCount(cmd uint16) (int, bool) {
	switch cmd {
	// 序列（0x2280..）与效果对象（0x22a0..）的细化在 dispatch_scene 的 cmdSequenceEffects，
	// 这里只兜底未被路由到的零散命令。
	case 0x2a0:
		return 1, true
	case 0x2a2, 0x2a8:
		return 0, false
	}
	return 0, false
}

// nowMS 供计时相关代码取当前会话时钟（已由 pump 推进）。
func (s *Session) nowMS() uint32 { return s.clockMS }

var _ = time.Now
var _ = strings.TrimSpace
