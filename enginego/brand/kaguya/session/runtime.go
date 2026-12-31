package session

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/vm"
	"kizuna/enginego/core"
)

// loadScript 按全局 file id 读脚本。file id 就是 params 文件表下标：
// 实测 4 → スタート.scr、3 → 初期設定.scr、122 → BGM19.ogg，所以同一个 id
// 空间里既有脚本也有资源；只有 .scr 后缀的条目能进入 VM。
func (s *Session) loadScript(fileID int32) (*format.Script, error) {
	if fileID < 0 || int(fileID) >= len(s.params.PatternFiles) {
		return nil, fmt.Errorf("kaguya: file id %d 超出文件表 %d", fileID, len(s.params.PatternFiles))
	}
	if cached, ok := s.scripts[fileID]; ok {
		return cached, nil
	}
	name := s.params.PatternFiles[fileID]
	if !strings.HasSuffix(strings.ToLower(name), ".scr") {
		return nil, fmt.Errorf("kaguya: file id %d (%q) 不是脚本", fileID, name)
	}
	data, err := s.vfs.ReadFrom("scr.arc", name)
	if err != nil {
		var ok bool
		data, ok = s.res.readAsset(name)
		if !ok {
			if errors.Is(err, format.ErrEntryMissing) && s.missingTimeoutFollow(name) {
				// An empty follow returns through the normal validated caller
				// address. The original route script then sets game_end = 1.
				core.Logf("kaguya: missing optional timeout scene %q, returning to route script", name)
				return &format.Script{}, nil
			}
			return nil, fmt.Errorf("kaguya: script %q: %w", name, err)
		}
	}
	script, err := format.ParseScript(data)
	if err != nil {
		return nil, fmt.Errorf("kaguya: %s: %w", name, err)
	}
	script.CompactLayers = s.params.Version == "[SCR-PARAMS]v02"
	s.scripts[fileID] = script
	return script, nil
}

// アネトモ lists B2000 in params but omits it from scr.arc. Message
// IDs go directly from B1100 to C0000. Only the day-45 follow can omit
// this scene. Never substitute a missing story script, slot or replay.
func (s *Session) missingTimeoutFollow(name string) bool {
	if s.edition != friendPicker || name != "B2000　時間切れＥＮＤ.scr" || s.replaying || s.machine == nil {
		return false
	}
	v := s.machine.Variables()
	return v.Get(7) == 3 && v.Get(8) == s.fileID && s.fileID == s.mainLoopFile() &&
		v.Get(31) == 45 && v.Get(30) == 0
}

// loadScriptForVM 是 vm.Loader：VM 跨文件跳转时回调。
//
// 除了返回脚本，还要同步本会话的当前脚本/[LAYER] 表：Pattern 是脚本局部
// 数据，不切换的话新脚本的 pattern_entry 会错误地指向旧脚本的图层。
func (s *Session) loadScriptForVM(fileID int32) (*format.Script, error) {
	script, err := s.loadScript(fileID)
	if err != nil {
		return nil, err
	}
	s.current = script
	s.fileID = fileID
	s.patterns.reset(s.layerEntries(script))
	return script, nil
}

// layerEntries 解析脚本的 [LAYER] 表；坏数据不该让整部游戏打不开。
func (s *Session) layerEntries(script *format.Script) []format.LayerPattern {
	entries, err := format.ParseLayerEntries(script)
	if err != nil {
		s.lastErr = err.Error()
		return nil
	}
	return entries
}

// Run 推进 VM。budget 是一次 RPC 最多执行的指令数，防止死循环卡住宿主。
func (s *Session) Run(budget uint32) (core.Step, error) {
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if s.screen == menuDiet && !s.routePicker.result.start.IsZero() && !time.Now().Before(s.waitUntil) {
		return s.finishTraining()
	}
	if s.screen != menuNone || s.step == core.StepAwaitInput || s.step == core.StepAwaitChoice {
		return s.step, nil
	}
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	return s.run(int(budget))
}

func (s *Session) run(budget int) (core.Step, error) {
	if budget <= 0 {
		budget = 4096
	}
	for {
		if !s.waitUntil.IsZero() && time.Now().Before(s.waitUntil) {
			s.step = core.StepWait
			return s.step, nil
		}
		s.waitTicks, s.waitSound = 0, false
		s.waitUntil = time.Time{}
		if s.camoDemo.commands != nil && s.advanceCamoDemo(time.Now()) == vm.Yield {
			s.step = core.StepWait
			return s.step, nil
		}
		if !s.routeStat.end.IsZero() {
			s.routeStat = routeStatEffect{}
			s.invalidate()
		}
		sus := s.machine.Run(budget)
		switch sus {
		case vm.Continue:
			// Input polling must wait for a real decide edge, rather than
			// scheduling repeated VM runs that cannot satisfy the poll.
			if s.polling {
				s.step = core.StepAwaitInput
				return s.step, nil
			}
			s.step = core.StepContinue
			return s.step, nil
		case vm.Yield:
			if s.screen == menuNone {
				s.step = core.StepWait
			}
			return s.step, nil
		case vm.WaitInput:
			s.step = core.StepAwaitInput
			return s.step, nil
		case vm.WaitMenu:
			// VM.Run has committed the menu here. Resolve the native preset
			// through Choose so the script sees the same result as a tap.
			if n, ok := s.presetChoice(s.pendingMenu); ok {
				if s.machine.Choose(n) == vm.Fault {
					return core.StepFaulted, errors.New(s.machine.FaultMessage())
				}
				if !s.replaying {
					s.markRead(1, s.pendingMenu.Choice[n])
				}
				s.menuPending = false
				s.choices, s.choiceTexts = nil, nil
				continue
			}
			s.step = core.StepAwaitChoice
			if (s.hasOriginalUI() && !s.linkPreferences() || (s.camoUI || s.linkPreferences()) && s.camoSettings.AutoSave) && !s.replaying && s.params.NativeSlots() {
				// VM.Run has committed the pending choice by this point.
				// Saving inside the host callback would miss its choice state.
				if err := s.Save(s.nextRotatingSlot(s.autoSlotBase()), ""); err != nil {
					core.Logf("kaguya: autosave: %v", err)
				}
			}
			return s.step, nil
		case vm.End:
			if s.replaying {
				s.finishReplay()
				return s.step, nil
			}
			if s.shortTitle && s.edition == noPicker && !s.camoUI {
				s.showTitle()
				return s.step, nil
			}
			// Opcode 4 only resumes a follow when game_end is 3. Both
			// ordinary endings (1) and route endings (2) terminate. A
			// completed personal route must not restart the diet loop.
			if result := s.machine.Variables().Get(7); result == 1 || result == 2 {
				s.step = core.StepFinished
				return s.step, nil
			}
			if resumed, err := s.returnFromFollow(); err != nil {
				s.lastErr, s.step = err.Error(), core.StepFaulted
				return s.step, err
			} else if resumed {
				continue
			}
			// 事件脚本跑完就回主循环（ルート処理）重新开始，等价于原版
			// 「事件结束回标题/路线选择」。主循环自己结束时才算整局结束。
			if mainID := s.mainLoopFile(); mainID >= 0 && s.fileID != mainID {
				if sus := s.machine.EnterFile(mainID, 0); sus == vm.Continue {
					continue
				}
			}
			s.step = core.StepFinished
			return s.step, nil
		case vm.Fault:
			s.lastErr = s.machine.FaultMessage()
			s.step = core.StepFaulted
			return s.step, errors.New(s.lastErr)
		default:
			s.step = core.StepFaulted
			s.lastErr = "kaguya: 未知的 VM 挂起原因"
			return s.step, errors.New(s.lastErr)
		}
	}
}

// Advance 处理"玩家点击继续"。
func (s *Session) Advance() (core.Step, error) {
	s.finishExpiredVRMWipe(time.Now())
	if s.screen == menuDiet && !s.routePicker.result.start.IsZero() && !time.Now().Before(s.waitUntil) {
		return s.finishTraining()
	}
	if s.screen != menuNone {
		return s.step, nil
	}
	if !s.opened || s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.menuPending || s.vrmWipe.active {
		return s.step, nil
	}
	if s.awaitingText && s.autoDelay(time.Now()) > 0 {
		return s.step, nil
	}
	if s.awaitingText && !s.vrmSkip && s.vrmReveal.active(time.Now()) {
		s.vrmReveal.finish()
		s.invalidate()
		return s.step, nil
	}
	if s.polling {
		s.decideLatch = true
	}
	if s.lineVoice.loop || s.advanced.cutVoice {
		s.stopLineVoice()
	}
	s.awaitingText = false
	s.invalidate()
	return s.run(4096)
}

// Choose 选择一个选项。index 是选项在菜单中的位置，不是全局选项 id。
func (s *Session) Choose(index uint32) (core.Step, error) {
	if !s.opened || s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	if !s.menuPending {
		return s.step, nil
	}
	if int(index) >= len(s.pendingMenu.Choice) {
		return s.step, fmt.Errorf("kaguya: 选项 %d 越界（共 %d）", index, len(s.pendingMenu.Choice))
	}
	if sus := s.machine.Choose(int(index)); sus == vm.Fault {
		s.lastErr = s.machine.FaultMessage()
		return core.StepFaulted, errors.New(s.lastErr)
	}
	if !s.replaying {
		s.markRead(1, s.pendingMenu.Choice[index])
	}
	s.menuPending = false
	s.choices, s.choiceTexts = nil, nil
	s.invalidate()
	return s.run(4096)
}

// Pointer 把宿主指针事件落到引擎的命中测试或推进逻辑上。
func (s *Session) Pointer(op uint32, x int32, y int32) (core.Step, error) {
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if s.hasOriginalUI() || s.camoUI {
		if step, handled, err := s.pointerVRM(op, x, y); handled {
			return step, err
		}
	}
	switch op {
	case pointerMove:
		s.hoverMenu(x, y)
		return s.step, nil
	case pointerRight:
		return s.openSystemMenu()
	case pointerRelease, pointerTap:
		if s.screen != menuNone {
			for _, item := range s.TitleMenu() {
				if item.Enabled && x >= item.X && y >= item.Y &&
					x < item.X+int32(item.Width) && y < item.Y+int32(item.Height) {
					return s.SelectTitleItem(item.Key)
				}
			}
			return s.step, nil
		}
		if s.dialogueHidden {
			s.dialogueHidden = false
			s.invalidate()
			return s.step, nil
		}
		// 只在抬起/原子点击时决定：press 也触发的话，一次点击会推进两句。
		if !s.hasOriginalUI() && !s.camoUI && s.hitSystemButton(x, y) {
			return s.openSystemMenu()
		}
		if s.polling {
			// 标题轮询中的一次点击：喂给下一次 program 17。
			s.decideLatch = true
			return s.run(4096)
		}
		if s.step == core.StepWait {
			// A real click skips a delay. The host's timed Advance samples
			// the clock and leaves a delay active until its deadline.
			s.waitUntil = time.Time{}
			s.transition.finish()
			return s.Advance()
		}
		if s.awaitingText {
			return s.manualAdvance()
		}
	}
	return s.step, nil
}

// Only an explicit story action cancels AUTO. Toolbar input has already
// been consumed, and timer-driven Advance must keep its deadline intact.
func (s *Session) manualAdvance() (core.Step, error) {
	if s.vrmAuto && s.screen == menuNone && s.awaitingText && !s.menuPending {
		s.vrmAuto = false
		s.autoReadyAt = time.Time{}
		s.raiseHostRequest("auto:off")
	}
	return s.Advance()
}

// ---- vm.Host ----

// Text 是 opcode 7：显示 message.dat 的一条正文。
func (h host) Text(cmd vm.TextCmd) vm.Suspend {
	s := h.Session
	speaker, text, voices, ok := s.messageLine(cmd.Command)
	if !ok {
		return vm.Continue
	}
	s.updateTextPattern(cmd)
	s.applyTextAudio(cmd)
	s.vrmReadLine = s.commandWasRead(cmd.Command)
	s.recordCommand(cmd.Command)
	if s.current != nil && s.current.Header == "[SCR-Ver4]" && !s.replaying {
		// Ver4 正文指令为 4 字节头加 16 字节参数，VM 已指向下一条。
		s.ver4Trail = format.AppendVer4Line(s.ver4Trail, s.fileID, int32(s.pc()-20), cmd.Command)
	}
	s.speaker, s.text = speaker, text
	s.dialogueHidden, s.prestarPanel = false, false
	s.appendBacklog(speaker, text, voices, fmt.Sprintf("%d:%d", s.fileID, s.pc()))
	s.lastVoices = voices
	s.awaitingText = true
	s.messageStarted = time.Now()
	if s.hasOriginalUI() || s.camoUI {
		if s.vrmSkip {
			s.vrmReveal.finish()
		} else {
			revealAt := s.messageStarted
			if s.vrmWindowUntil.After(revealAt) {
				revealAt = s.vrmWindowUntil
			}
			s.startMessageReveal(revealAt, s.vrmTextInterval)
		}
	}
	s.recordVisibleCGs()
	s.invalidate()
	s.step = core.StepAwaitInput
	// The native player keeps only one active line of speech.
	if len(voices) > 0 && !((s.camoUI || s.linkPreferences()) && s.vrmSkip && s.camoSettings.SkipVoice) {
		s.playLineVoice(voices, s.advanced.loop && !s.vrmSkip && !s.vrmAuto)
	} else if !s.nativeTiming() || s.lineVoice.loop || s.advanced.cutVoice || s.vrmSkip && s.camoSettings.SkipVoice {
		s.stopLineVoice()
	}
	s.armAuto(s.messageStarted)
	return vm.WaitInput
}

func (s *Session) messageLine(command int32) (speaker, text string, voices []string, ok bool) {
	if s.message == nil || command < 0 || int(command) >= len(s.message.Commands) {
		return "", "", nil, false
	}
	mc := s.message.Commands[command]
	if len(mc.Params) == 0 {
		return "", "", nil, false
	}
	index := int(mc.Params[0])
	if index < 0 || index >= len(s.message.Texts) {
		return "", "", nil, false
	}
	if mc.ID >= 0 && int(mc.ID) < len(s.message.Names) {
		speaker = s.expandNames(s.message.Names[mc.ID])
	}
	if index < len(s.message.Voices) {
		voices = s.message.Voices[index]
	}
	return speaker, s.expandNames(s.message.Texts[index]), voices, true
}

func (s *Session) appendBacklog(speaker, text string, voices []string, id string) {
	if speaker != "" {
		text = speaker+"\n"+text
	}
	if len(s.backlog) == 512 {
		// Trim in batches so long routes do not shift the full log per line.
		copy(s.backlog, s.backlog[128:])
		clear(s.backlog[384:])
		s.backlog = s.backlog[:384]
		if s.hasOriginalUI() || s.camoUI {
			copy(s.vrmBacklogVoices, s.vrmBacklogVoices[128:])
			clear(s.vrmBacklogVoices[384:])
			s.vrmBacklogVoices = s.vrmBacklogVoices[:384]
		}
	}
	s.backlog = append(s.backlog, core.TextUnit{ID: id, Text: text})
	if s.hasOriginalUI() || s.camoUI {
		s.vrmBacklogVoices = append(s.vrmBacklogVoices, voices)
	}
}

func (s *Session) restoreBacklog() {
	start := max(0, len(s.commandHistory)-512)
	for i, command := range s.commandHistory[start:] {
		if speaker, text, voices, ok := s.messageLine(command); ok {
			s.appendBacklog(speaker, text, voices, fmt.Sprintf("history:%d", start+i))
		}
	}
}

// expandNames 还原原版的姓名占位符（CP932 用户外字 F0 40/F0 41）。
func (s *Session) expandNames(text string) string {
	if !strings.ContainsRune(text, '\ue000') && !strings.ContainsRune(text, '\ue001') {
		return text
	}
	if s.hasOriginalUI() || s.camoUI {
		text = strings.ReplaceAll(text, "\ue000", s.vrmFirstName)
		return strings.ReplaceAll(text, "\ue001", s.vrmLastName)
	}
	text = strings.ReplaceAll(text, "\ue000", s.params.FirstName)
	return strings.ReplaceAll(text, "\ue001", s.params.LastName)
}

// Menu 是 opcode 8：选项菜单。
func (h host) Menu(cmd vm.MenuCmd) vm.Suspend {
	s := h.Session
	if s.message == nil {
		return vm.Continue
	}
	s.updateTextPattern(cmd.TextCmd)
	s.applyTextAudio(cmd.TextCmd)
	s.pendingMenu = cmd
	s.menuPending = true
	// A hidden message window can be skipped, but the script must still
	// present the next choice so the player can resume.
	s.dialogueHidden = false
	s.invalidate()
	s.buildChoices()
	if speaker, text, _, ok := s.messageLine(cmd.Command); ok {
		// v5.8 menus can reuse the preceding text command. Keep that
		// already-recorded line once, as in the native command history.
		if len(s.commandHistory) == 0 || s.commandHistory[len(s.commandHistory)-1] != cmd.Command {
			s.vrmReadLine = s.commandWasRead(cmd.Command)
			s.recordCommand(cmd.Command)
		}
		s.speaker, s.text = speaker, text
	}
	s.vrmReveal.finish()
	s.step = core.StepAwaitChoice
	return vm.WaitMenu
}

// buildChoices 把挂起的菜单展开成宿主可显示的选项。
// 读档时也要重建，所以不塞在 Menu 里。
func (s *Session) buildChoices() {
	s.choices = s.choices[:0]
	s.choiceTexts = s.choiceTexts[:0]
	for i, id := range s.pendingMenu.Choice {
		text := ""
		if s.message != nil && id >= 0 && int(id) < len(s.message.Choices) {
			text = s.expandNames(s.message.Choices[id])
		}
		if text == "" {
			text = fmt.Sprintf("選択肢 %d", i+1)
		}
		s.choices = append(s.choices, core.Choice{Name: text, Value: id})
		s.choiceTexts = append(s.choiceTexts, text)
	}
}

func (s *Session) updateTextPattern(command vm.TextCmd) {
	if s.patterns.selectEntry(command.PatternEntry) && (s.hasOriginalUI() || s.camoUI) {
		s.vrmWindowUntil = time.Now().Add(vrmSceneWindowPause)
	}
}

// Layer 是 opcode 6。
func (h host) Layer(cmd vm.LayerCmd) vm.Suspend {
	s := h.Session
	if (s.hasOriginalUI() || s.camoUI) && cmd.PatternEntry >= 0 && int(cmd.PatternEntry) < len(s.patterns.entries) &&
		(cmd.PatternEntry != s.patterns.active || cmd.Flags == 8) {
		s.vrmWindowUntil = time.Now().Add(vrmSceneWindowPause)
	}
	if cmd.Flags == 4 && len(cmd.Payload) == 4 && (!(s.camoUI || s.linkPreferences()) || !s.camoSettings.DisableEffects) {
		id := int32(binary.LittleEndian.Uint32(cmd.Payload))
		if name := s.res.fileName(id); name != "" {
			if mask := s.res.load(name); mask != nil && mask.animation == nil {
				s.beginTransition(mask.image, time.Now())
				s.patterns.apply(cmd)
				if s.camoUI || isAneDateResetPreserve(s.params) {
					s.recordVisibleCGs()
				}
				s.invalidate()
				return vm.Yield
			}
		}
	}
	s.patterns.apply(cmd)
	if s.camoUI || isAneDateResetPreserve(s.params) {
		s.recordVisibleCGs()
	}
	s.invalidate()
	return vm.Continue
}

// Sound 是 opcode 9：SE（type 是通道组）。
func (h host) Sound(id int32, extra int32) {
	s := h.Session
	if (s.camoUI || s.linkPreferences()) && s.vrmSkip && s.camoSettings.SkipEffects {
		return
	}
	if (s.hasOriginalUI() || s.camoUI) && extra >= 0 && int(extra) < len(s.loopEffects) {
		s.changeLoopEffect(extra, id)
		return
	}
	s.audioEvents = append(s.audioEvents, s.audio.seEvent(id, extra))
}

// Bgm 是 opcode 10：track 是文件 id，-1 停止。
func (h host) Bgm(track int32) {
	s := h.Session
	s.bgmTrack = track
	s.audioEvents = append(s.audioEvents, s.audio.bgmEvent(track))
}

// Program 是 opcode 20。返回原版的执行状态码；会写 prog_result 的分支
// 同时更新变量 0x59（脚本随后用 compare/if 检查它）。
//
// 子命令语义来自 ChihanaReloading 对 v5.8 handler 的记录。没有覆盖到的
// 子命令返回 0（成功），保证剧情不会因为引擎侧缺功能而卡死。
func (h host) Program(sub int32) int32 {
	s := h.Session
	// prog_paramNN 是系统变量：名字表里 prog_param00 是第 13 项，
	// 而前 86 个变量槽就是系统变量的固定映射（实测脚本里 var13 紧挨着
	// program 指令被赋值）。所以 prog_paramNN = var[13+N]。
	param := func(i int) int32 {
		if s.machine == nil {
			return 0
		}
		return s.machine.Variables().Get(int32(13 + i))
	}
	// The script can assign prog_result directly (opcode 1) immediately
	// before a random draw or global write. The host mirror is then stale.
	result := func() int32 {
		if s.machine != nil {
			return s.machine.Variables().Get(12)
		}
		return s.progResult
	}
	switch sub {
	case 0: // 播放游戏参数指定的媒体
		return 8
	case 1: // 写子系统 word
		index := 0
		if s.camoUI {
			index = camoPrologueWord
		}
		s.writeProgramWord(index, 1)
		return 0
	case 2: // replay/skip 标志
		return 9
	case 3:
		return 10
	case 7: // prog_result = rand()%max(prog_result,1)
		mod := result()
		if mod <= 0 {
			mod = 1
		}
		// 固定种子的 LCG：存档不保存随机数状态，但同一次运行可复现，
		// 调试分支时不会每次都不一样。
		s.randState = s.randState*1103515245 + 12345
		s.setProgResult(int32((s.randState >> 16) % uint32(mod)))
		return 0
	case 8: // 等待子系统就绪
		return 0
	case 10:
		s.setProgResult(boolToInt(s.programBools[0] != 0))
		return 0
	case 11:
		return 12
	case 12: // 读 word 数组
		if idx := int(param(0)); idx >= 0 && idx < len(s.programWords) {
			s.setProgResult(s.programWords[idx])
		}
		return 0
	case 13: // 写 word 数组
		if idx := int(param(0)); idx >= 0 && idx < len(s.programWords) {
			s.writeProgramWord(idx, result())
		}
		return 0
	case 14:
		return 13
	case 16: // 写 bool 数组
		if idx := int(param(0)); idx >= 0 && idx < len(s.programBools) {
			s.programBools[idx] = boolToInt(param(1) != 0)
			if s.routeGame && idx == kayokoFlagIndex {
				s.saveRouteAvailability(param(1) != 0)
			}
		}
		return 0
	case 17: // 读 bool 数组（子系统 1）
		idx := int(param(0))
		if idx < 0 || idx >= len(s.programBools) {
			return 0
		}
		value := s.programBools[idx]
		if s.routeGame && idx == kayokoFlagIndex {
			value = boolToInt(s.progress.KayokoAvailable)
		}
		// 标题画面/菜单在脚本里是忙轮询：程序 17 反复读输入状态。
		// 玩家的点击先存成 latch，下一次轮询返回 1 并清掉，脚本才会往下走。
		if s.edition == estatePicker || s.edition == bakuPicker {
			// These editions read a cast unlock here. Treating it as a click
			// poll consumes a story tap and leaves the VM in polling mode.
			s.setProgResult(value)
			return 0
		}
		if !s.routeGame && s.decideLatch {
			value = 1
			s.decideLatch = false
			s.polling = false
			s.invalidate()
		}
		s.setProgResult(value)
		if s.routeGame {
			return 0
		}
		if value == 0 {
			// 没有输入时让本次 Run 在轮询处停下，否则 4096 条预算会一直空转。
			s.polling = true
		}
		return 0
	case 18, 21: // 读 gauge 显示标志
		s.setProgResult(1)
		return 0
	case 19: // restart/follow 点重建
		return 14
	case 20:
		return 15
	case 22:
		return 0
	case 23:
		return 16
	}
	return 0
}

func boolToInt(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// setProgResult 同步 VM 的 prog_result 变量。
//
// 变量 0x59 是脚本的通用结果寄存器（菜单结果也写这里，实测所有 opcode 8
// 之后都跟 compare(lhs=0x59)），所以引擎侧结果必须写到同一个位置。
func (s *Session) setProgResult(v int32) {
	s.progResult = v
	if s.machine != nil {
		// prog_result 在系统变量表里是第 12 项，而前 86 个槽位就是
		// 系统变量的固定映射（实测 prog_param00=13 对应脚本里的 var13）。
		s.machine.Variables().Set(12, v)
	}
}

// Save 是 opcode 25：存档点标记。
//
// 实测它出现在标题轮询循环和每段剧情入口，属于"这里可以存档/更新快速存档"
// 的标记，而不是弹出存档界面（全作只有 3 条，且没有配套的界面资源调用）。
// 真正打开存档界面是宿主的 UI；这里只记录最近一次存档点，随后继续执行，
// 否则标题轮询会永远停在 save 上。
func (h host) Save(slot int32) vm.Suspend {
	s := h.Session
	s.savePoint, s.savePointFile = slot, s.fileID
	return vm.Continue
}

// Scene 是 opcode 22。
func (h host) Scene(index int32) vm.Suspend {
	s := h.Session
	if s.replaying {
		return vm.End
	}
	s.scene = index
	if s.progress.unlockScene(int(index)) {
		s.flushProgress()
	}
	return vm.Continue
}

// NotifyAudioCompleted 由 capi 的 OpAudioDone 调用（旧版没有 serial）。
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	if !voice || channel != voiceChannel || file != "" && s.lineVoice.path != "" && file != s.lineVoice.path {
		return
	}
	s.lineVoice = dialogueVoice{}
	if s.waitSound {
		s.waitUntil = time.Time{}
		s.waitSound = false
		s.waitTicks = 0
	}
}

// NotifyAudioInstanceCompleted 是带 serial 的新版回调。
func (s *Session) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	// A replay can have the same path and channel as the previous line.
	if serial != 0 && serial != s.lineVoice.serial {
		return
	}
	s.NotifyAudioCompleted(file, voice, channel)
}

// Opcode 24 (Start.exe 0x4d1bf0) resets date_win and place to -1.
// Calendar values belong to the script and survive scene changes.
func (h host) DateReset() {
	s := h.Session
	if s.machine == nil {
		return
	}
	vars := s.machine.Variables()
	if s.camoUI {
		vars.Set(1, -1)
		if s.mapStyle == &familyMap || s.mapStyle == &siblingsMap || s.mapStyle == &innMap ||
			s.mapStyle == &trainingMap || s.mapStyle == &rentalMap || s.mapStyle == &clinicMap || s.mapStyle == &nieceMap {
			// 初期設定 assigns month..place to 24..29. Entries 30 onward
			// include route flags even when the map is not on screen.
			vars.Set(29, -1)
		} else if s.summer || s.mapStyle != nil {
			// The executable name table may include a reserved entry before
			// mess_win. Use the script indices from 初期設定. In 夏汁, v34
			// counts visits to 夏華 and must survive the shared map event.
			vars.Set(33, -1)
		} else {
			vars.Set(34, -1)
		}
		return
	}
	if isAneDateResetPreserve(s.params) {
		// 19（姉です。）的 v42..47 是跨场景保留的进度标记，不能被 DateReset 清零。
		vars.Set(1, -1)
		return
	}
	if s.edition.compactSystemVars() {
		vars.Set(1, -1)
		switch s.edition {
		case sistersCardPicker, clockworkPicker, petCardPicker, spiritPicker:
			vars.Set(31, -1)
		default:
			vars.Set(32, -1)
		}
		return
	}
	if s.params.NativeSlots() {
		vars.Set(1, -1)
		vars.Set(47, -1)
		return
	}
	for i := int32(42); i <= 47; i++ {
		vars.Set(i, 0)
	}
}

// Title 是 opcode 21 的内嵌标题文本。
func (h host) Title(text string) {
	h.titleText = text
	h.invalidate()
}

// Wait 是 opcode 5。
//
// flags 的路由（v5.8 handler）：
//   - 0x80：等声音播完（本作只出现这一种挂起）；
//   - 其余按倒计时，0x02 表示 value 是变量引用。
//
// 声音等待没有可靠的完成回执时用 5 秒超时兜底，否则一旦宿主不上报
// 播放完成，脚本会永远停在 wait。
func (h host) Wait(cmd vm.WaitCmd) vm.Suspend {
	s := h.Session
	value := int(cmd.Value)
	if cmd.Flags&0x02 != 0 && s.machine != nil {
		value = int(s.machine.Variables().Get(int32(cmd.Value)))
	}
	if cmd.Flags&0x80 != 0 {
		// 等声音播完：宿主播完会回调 audioDone 清掉等待；5 秒超时兜底，
		// 防止无效音频或宿主没回执时脚本永远停住。
		s.waitSound = true
		s.waitTicks = 300
		s.waitUntil = time.Now().Add(5 * time.Second)
		return vm.Yield
	}
	s.waitTicks = min(value, 60*60*24)
	if s.waitTicks <= 0 {
		return vm.Continue
	}
	s.waitUntil = time.Now().Add(tickTime(int64(s.waitTicks)))
	return vm.Yield
}
