package game

// 本文件移植 CScriptCallBack 的命令面：
//   - ReceiveSystemEvent：PRINT/LPRINT/APPEND、音频、LOAD/PRELOAD 与
//     333300xx 系统命令；
//   - ReceiveUserCommand0 / ReceiveUserFunction0：USER COMMAND/FUNCTION；
//   - UnhandledInstruction 与命令常量表。
//
// 渲染细节只做到"更新引擎图层状态"：贴图、特效参数、overlap 等待都进
// render.Layers；像素呈现由宿主完成。

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// 脚本系统命令/返回码常量（数值与参考一致）。
const (
	printCommand   script.Word = 0x22220001
	lprintCommand  script.Word = 0x22220002
	appendCommand  script.Word = 0x22220003
	drawCommand    script.Word = 0x22220004
	overlapCommand script.Word = 0x22220005
	selectCommand  script.Word = 0x22220006

	prepareCommand  script.Word = 0x33330011
	clearAllCommand script.Word = 0x33330012
	effectCommand   script.Word = 0x33330013
	clearCommand    script.Word = 0x33330014
	loadCommand     script.Word = 0x33330015
	rectCommand     script.Word = 0x33330016
	preloadCommand  script.Word = 0x3333001f

	endCommand  script.Word = 0x55560005
	nextCommand script.Word = 0x55560006
	exitScript  script.Word = 0x5556000b
	endKoma     script.Word = 0x5556000e
	endIf       script.Word = 0x55560013
	userCommand script.Word = 0x11110001
	endFilm     script.Word = 0x5556000c

	setCGCommand      script.Word = 0x33330018
	setFilmCommand    script.Word = 0x3333001a
	setCGByVarCommand script.Word = 0x33330061
	setDemoFlag       script.Word = 0x3333001e
	frameControl      script.Word = 0x33330028
	defaultFrame      script.Word = 0x33330029
	startMessage      script.Word = 0x3333001b
	startKoma         script.Word = 0x3333001c
	filmNameCommand   script.Word = 0x33330050
	storyNameCommand  script.Word = 0x33330051
	filmTypeTime      script.Word = 0x33330052
	configMaskCommand script.Word = 0x33330053
	varControlLayer   script.Word = 0x33330063
	cutinModeCommand  script.Word = 0x3333005b
	cutinClickCommand script.Word = 0x3333005c
	faceTypeCommand   script.Word = 0x33330064
	mustFaceCommand   script.Word = 0x33330065
	setTermCommand    script.Word = 0x3333006d
)

// ReceiveScriptCommand 是默认系统命令回调；引擎用 ReceiveSystemEvent。
func (s *Session) ReceiveScriptCommand(script.Word, script.Value, string, script.Value) {}

// PreReceiveScriptData 是可选 SCRIPT 数据回调；本移植不使用。
func (s *Session) PreReceiveScriptData(script.Word, script.Value, string) {}

// UnhandledInstruction 记录 VM 跳过的指令。
func (s *Session) UnhandledInstruction(pc script.WordIndex, identify script.Word, opcode script.Word) {
	s.warn("Unhandled command 0x" + strconv.FormatUint(uint64(opcode), 16))
}

// skipBlocked 报告脚本是否禁止跳过。
func (s *Session) skipBlocked() bool { return s.autoMessage > 0 || s.cannotSkip > 0 }

// clickBlocked 报告脚本是否禁止点击。
func (s *Session) clickBlocked() bool { return s.autoMessage > 0 || s.cannotClick > 0 }

// ctrlCanSkipMessage 判断 Ctrl 跳过是否适用于当前消息。
func (s *Session) ctrlCanSkipMessage(message script.Word) bool {
	return s.ctrlSkip && (s.runtime.GetSystemParameter(nnnruntime.ParamSkipMode) == nnnruntime.SkipModeAll ||
		s.runtime.IsRead(message))
}

// syncSkip 在命令回调后规范 F4/F5 跳过位。
func (s *Session) syncSkip() {
	flags := s.GetSkipFlags()
	if !flags.SkipToFilmEnd {
		flags.SkipNextCommand = false
		flags.SkipEffectCommand = false
	}
	s.SetSkipFlags(flags)
	s.effectGate = false
}

// setPeriod 修改帧周期并同步 pacing。
func (s *Session) setPeriod(value uint32) {
	if value == 0 {
		return
	}
	s.period = value
	s.remainder %= s.period
	s.pacing.SetFrame(int(s.period))
}

// setMode 设置运行时模式。
func (s *Session) setMode(mode nnnruntime.RuntimeMode) { s.runtime.SetMode(mode) }

// applyNextWindow 应用 STARTKOMA/STARTMESSAGE 暂存的窗口可见性。
func (s *Session) applyNextWindow() {
	if s.nextWindow == 0 || s.nextWindow == 1 {
		s.frame.Dialogue.WindowVisible = s.nextWindow == 1
	}
	s.nextWindow = -1
}

// slot 校验图层号。
func (s *Session) slot(index int) bool {
	if index >= 0 && uint32(index) < s.renderLayerCount {
		return true
	}
	s.warn("Layer outside 0.." + itoa(int(s.renderLayerCount)-1) + ": " + itoa(index))
	return false
}

// texture 加载一张图像；失败只 warn。
func (s *Session) texture(name string) *render.Texture {
	if name == "" {
		s.warn("Empty graphic name")
		return nil
	}
	image, err := s.assets.Image(name, false)
	if err != nil {
		s.warn("Graphic " + name + ": " + err.Error())
		return nil
	}
	return image
}

// messageArt 给没有目录的窗口素材补 sys/ 前缀。
func (s *Session) messageArt(name string) *render.Texture {
	if !containsRune(name, '/') {
		name = "sys/" + name
	}
	return s.texture(name)
}

// cg 记录 CG 鉴赏解锁。
func (s *Session) cg(values []script.Value) {
	if len(values) < 2 || values[0] <= 0 || values[1] <= 0 {
		return
	}
	if s.hasUIMode && !s.backgroundUnlocks {
		return
	}
	flags := s.GetSkipFlags()
	if flags.SkipNextCommand && !s.skipCG {
		return
	}
	if s.ignoreHiddenCG && len(values) > 2 && values[2] >= 0 && values[2] < 32 &&
		s.renderer.HiddenLayers()&(uint32(1)<<uint(values[2])) != 0 {
		return
	}
	if s.runtime.UnlockGallery(nnnruntime.GalleryCg, script.Word(values[0]-1), script.Word(values[1]-1)) {
		s.counters.CGUnlocks++
	}
}

// film 记录影片鉴赏解锁，组号来自当前脚本在 project.xtx 中的位置。
func (s *Session) film(values []script.Value) {
	if len(values) == 0 || values[0] <= 0 || (s.hasUIMode && !s.backgroundUnlocks) {
		return
	}
	flags := s.GetSkipFlags()
	if flags.SkipNextCommand && !s.skipFilm {
		return
	}
	s.location()
	if id, ok := s.scriptIDs[scriptStem(s.frame.Script)]; ok {
		s.runtime.UnlockGallery(nnnruntime.GalleryFilm, id, script.Word(values[0]-1))
	}
}

// ReceiveSystemEvent 处理 VM 的系统命令/函数事件。
func (s *Session) ReceiveSystemEvent(event *script.SystemEvent) bool {
	if event.Payload == script.SystemPayloadDebug {
		return true
	}
	a := event.Parameters
	flags := s.GetSkipFlags()
	suppressEffects := flags.SkipNextCommand && flags.SkipEffectCommand
	if event.Opcode == setTermCommand || event.Opcode == audioSetVoiceFlag {
		if len(a) != 0 {
			changed := false
			if event.Opcode == setTermCommand {
				changed = s.runtime.SetTermUnlocked(a[0], true)
			} else {
				changed = s.runtime.SetVoicePlayed(a[0], true)
			}
			if changed && !s.replayActive() {
				s.systemSaveRequested = true
			}
		}
		if event.Opcode == setTermCommand {
			return true
		}
	}
	if event.Payload == script.SystemPayloadDialogue {
		s.location()
		d := &s.frame.Dialogue
		d.RawBytes = event.Text
		text := s.replaceDialogue(d.RawBytes)
		appending := d.LayoutCommand != 0 && (event.Opcode == appendCommand ||
			(s.cutins.Active() && event.Opcode == printCommand && s.dialogueConnect(text, event.Opcode) != 0))
		d.Command = event.Opcode
		d.Script = s.frame.Script
		d.Sequence++
		d.EffectType = max(0, s.nextMessageEffect)
		s.nextMessageEffect = 0
		if !appending {
			if event.Opcode == lprintCommand || event.Opcode == appendCommand {
				d.LayoutCommand = lprintCommand
			} else {
				d.LayoutCommand = printCommand
			}
		}
		if len(a) != 0 {
			d.TableIndex = uint32(a[0])
		} else {
			d.TableIndex = 0
		}
		d.MessageID = s.identity(event.Primary)
		s.pendingVoice = false
		if !s.hasUIMode {
			s.runtime.CheckDialogueSkip(d.MessageID)
			s.syncSkip()
		}
		if appending && d.LayoutCommand == printCommand {
			s.appendPrefixBytes = len(d.DisplayBytes)
		} else {
			s.appendPrefixBytes = 0
		}
		s.cutins.BeginMessage(appending)
		var longAdded LongDialogueAdded
		longMode := !s.cutins.Active() && d.LayoutCommand == lprintCommand
		switch {
		case s.cutins.Active():
			s.updateCutinDialogue(d, text, int(event.Trailing), appending)
		case longMode:
			longAdded = s.updateLongDialogue(d, text, appending)
		case event.Opcode == appendCommand:
			d.DisplayBytes += text
		default:
			d.DisplayBytes = text
		}
		if s.cutins.Active() {
			d.Speaker = ""
		} else {
			d.Speaker = s.speaker(d.DisplayBytes)
		}
		d.WindowType = s.windowType
		d.FontType = s.fontType
		d.WindowVisible = d.LayoutCommand == printCommand
		s.applyNextWindow()
		s.selectDialogueFace()
		s.jumpPending = false

		if len(d.DisplayBytes) != 0 && len(d.DisplayBytes) <= 16384 && !s.hasUIMode {
			joined := (event.Opcode == appendCommand || appending) && len(s.backlog) != 0 &&
				s.backlog[len(s.backlog)-1].Color < 0
			if joined {
				last := &s.backlog[len(s.backlog)-1]
				if longMode {
					full := last.Text
					if longAdded.ConnectFirst {
						for len(full) != 0 && (full[len(full)-1] == '\r' || full[len(full)-1] == '\n') {
							full = full[:len(full)-1]
						}
						if len(full)+len(longAdded.Text) <= 16384 {
							full += longAdded.Text
						}
					} else if longAdded.Text != "" {
						needsBreak := len(full) != 0 && full[len(full)-1] != '\r' && full[len(full)-1] != '\n'
						extra := len(longAdded.Text)
						if needsBreak {
							extra += 2
						}
						if len(full)+extra <= 16384 {
							if needsBreak {
								full += "\r\n"
							}
							full += longAdded.Text
						}
					}
					last.Text = full
					last.Speaker = s.speaker(full)
				} else {
					last.Speaker = d.Speaker
					last.Text = d.DisplayBytes
				}
				for i := range s.backlogVoices {
					if s.backlogVoices[i] != "" {
						last.Voices[i] = s.backlogVoices[i]
					}
				}
			} else {
				logText := d.DisplayBytes
				if longMode && longAdded.Text != "" && len(longAdded.Text) <= 16384 {
					logText = longAdded.Text
				}
				speaker := s.speaker(logText)
				if s.cutins.Active() {
					speaker = ""
				}
				s.remember(BacklogEntry{Speaker: speaker, Text: logText, Voices: s.backlogVoices, Color: -1})
			}
			s.jumpPending = s.jumpEnabled && !s.replayActive() &&
				(event.Opcode != appendCommand || s.appendJump)
		}
		s.backlogVoices = [4]string{}
		retainVisible := appending && (d.LayoutCommand == printCommand || s.appendPrefixBytes != 0)
		s.beginLine(s.messageHasVoice, s.messageVoiceMS, s.nextMessageSpeed, retainVisible)
		s.nextMessageSpeed = 0
		return true
	}
	if isAudioCommand(event.Opcode) {
		if s.decorativePreview {
			// 菜单背景不播放脚本音频：参考在装饰会话里直接吞掉音频命令。
			return true
		}
		s.location()
		if event.Opcode == audioVoice && len(a) >= 2 && a[0] >= 0 && a[1] >= 0 && a[1] < 4 &&
			(len(a) < 4 || a[3] == 0) && event.HasText && len(event.Text) <= 255 {
			s.backlogVoices[a[1]] = event.Text
		}
		if event.Opcode == audioMusic && len(a) != 0 && a[0] > 0 &&
			(s.skipMusic || !flags.SkipNextCommand || !flags.SkipEffectCommand) {
			s.runtime.UnlockGallery(nnnruntime.GalleryMusic, 0, script.Word(a[0]-1))
		}
		messageSkip := !s.hasUIMode && s.runtime.SkipActive() && !s.skipBlocked()
		ctrlAudioSkip := !s.hasUIMode && s.ctrlSkip && s.autoMessage == 0 &&
			(event.Opcode != audioVoice || s.ctrlCanSkipMessage(s.currentVoiceMessage()))
		commandSkip := flags.SkipNextCommand
		s.observeAudio(event)
		if event.Opcode == audioVoice && len(a) >= 2 && a[0] >= 0 && a[1] >= 0 && a[1] < 2 &&
			!commandSkip && !messageSkip && !ctrlAudioSkip {
			s.messageHasVoice = true
			// 不解码 PCM，无法得到语音时长；0 表示没有额外等待。
			s.messageVoiceMS = 0
		}
		s.queueAudio(*event)
		s.counters.AudioEvents++
		return true
	}
	if event.Opcode == loadCommand || event.Opcode == preloadCommand {
		if suppressEffects {
			return true
		}
		if s.slot(int(event.Primary)) {
			layer := uint(event.Primary)
			name := event.Text
			var image *render.Texture
			if event.Opcode == loadCommand {
				variant := script.Value(0)
				if s.layerVariables[layer] > 0 {
					variant = s.GetVarData(script.Word(s.layerVariables[layer]))
				}
				tagged := script.Value(0)
				if s.renameLayers&(uint32(1)<<layer) != 0 && s.renameVariable < script.Word(VariableCount) {
					tagged = s.GetVarData(s.renameVariable)
				}
				suffix := ""
				if tagged > 0 {
					n := int(tagged)
					if n < len(s.renameTags) {
						suffix = s.renameTags[n-1]
						if suffix == "" {
							suffix = itoa(int(tagged))
						}
					} else {
						suffix = "__" + itoa(int(tagged))
					}
				} else if variant > 1 {
					suffix = "__" + itoa(int(variant))
				}
				if suffix != "" {
					alternate := name + suffix
					image = s.texture(alternate)
					if image == nil && s.requireVariantGraphic {
						s.warn("Missing layer variant " + alternate)
						return true
					}
				}
			}
			if image == nil {
				image = s.texture(name)
			}
			if image != nil {
				s.renderer.Bind(layer, image, event.Opcode == preloadCommand || layer >= uint(s.layerLimit))
			}
		}
		return true
	}
	switch event.Opcode {
	case setDemoFlag:
		if len(a) != 0 {
			mode := a[0]
			if mode == 2 {
				mode = 0
			}
			s.frame.DemoMode = int(mode)
			s.runtime.SetSystemParameter(nnnruntime.ParamAutoMode, mode)
		}
		return true
	case frameControl:
		if len(a) != 0 && a[0] >= 0 {
			if a[0] != 0 {
				s.setPeriod(uint32(min(1000, a[0])))
			} else {
				s.setPeriod(s.defaultPeriod)
			}
		}
		return true
	case defaultFrame:
		s.setPeriod(s.defaultPeriod)
		return true
	case filmNameCommand:
		s.frame.FilmName = truncateBytes(event.Text, 62)
		return true
	case storyNameCommand:
		s.frame.StoryName = truncateBytes(event.Text, 62)
		return true
	case 0x3333005d: // FILMENDENABLE
		if !s.hasUIMode && len(a) != 0 && a[0] == 1 {
			s.filmSkipEnabled = true
		}
		return true
	case 0x33330060: // RENAMELAYER
		if len(a) != 0 {
			s.renameLayers = uint32(a[0])
		}
		return true
	case filmTypeTime:
		return true
	case configMaskCommand:
		if len(a) != 0 && a[0] != 0 {
			s.frame.ConfigMask = max(0, int(a[0]))
		}
		return true
	case varControlLayer:
		if len(a) >= 2 && s.slot(int(a[0])) && a[1] >= 0 && int(a[1]) < len(s.vars) {
			s.layerVariables[a[0]] = a[1]
		}
		return true
	case 0x33330054:
		if len(a) != 0 {
			s.windowType = int(a[0])
		}
		return true
	case 0x33330055:
		if len(a) != 0 {
			s.frame.ScriptMouse = int(a[0])
		}
		return true
	case 0x33330056:
		if len(a) != 0 {
			s.frame.ScriptCursor = int(a[0])
		}
		return true
	case 0x3333005f:
		if len(a) != 0 {
			s.fontType = int(a[0])
		}
		return true
	case 0x3333005a:
		if len(a) != 0 {
			if a[0] == -1 {
				s.optionOff = 0
			} else {
				s.optionOff = int(a[0])
			}
		}
		return true
	case 0x33330057, 0x33330058, 0x33330059:
		value := 0
		if len(a) != 0 && a[0] != -1 {
			value = int(a[0])
		}
		switch event.Opcode {
		case 0x33330057:
			s.autoMessage = value
		case 0x33330058:
			s.cannotClick = value
		default:
			s.cannotSkip = value
		}
		if (s.autoMessage > 0 && s.autoMessageKillShift && event.Opcode == 0x33330057) ||
			(s.cannotSkip > 0 && s.cannotSkipKillShift && event.Opcode == 0x33330059) {
			if !s.hasUIMode {
				s.ctrlSkip = false
				s.runtime.SetSkipActive(false)
			}
		}
		s.syncSkip()
		return true
	case startMessage:
		if len(a) == 1 {
			s.nextWindow = -1
		}
		if len(a) > 1 && a[1] >= 0 && a[1] <= 2 {
			s.nextWindow = int(a[1]) - 1
		}
		s.messageHasVoice = false
		s.messageVoiceMS = 0
		s.backlogVoices = [4]string{}
		if !s.hasUIMode && len(a) != 0 && a[0] != -1 {
			message := s.identity(a[0])
			if a[0] >= 0 {
				s.pendingVoice = true
				s.pendingVoiceMessage = message
			}
			s.runtime.CheckDialogueSkip(message)
			s.syncSkip()
		}
		return true
	case startKoma:
		if len(a) != 0 {
			if len(a) > 1 {
				s.nextMessageType = int(a[1])
			} else {
				s.nextMessageType = DefaultNextMessageType
			}
			if len(a) > 2 {
				s.nextWindow = int(a[2])
			} else {
				s.nextWindow = -1
			}
			s.frame.Dialogue.WindowVisible = s.nextWindow == 2 ||
				(s.nextWindow != 1 && s.nextMessageType == 0)
		}
		return true
	case 0x3333006e: // MESSAGEEFFECT
		if len(a) == 0 {
			s.nextMessageEffect = 0
		} else {
			s.nextMessageEffect = max(0, int(a[0]))
		}
		return true
	case 0x3333006f:
		if len(a) == 0 {
			s.nextMessageSpeed = 0
		} else {
			s.nextMessageSpeed = clampInt(int(a[0]), 0, 5)
		}
		return true
	case 0x33330017:
		s.frame.Dialogue.WindowVisible = true
		return true
	case rectCommand:
		if len(a) >= 9 && s.slot(int(a[0])) {
			bounds := func(n int) render.Rect {
				return render.Rect{X: clampInt(int(a[n]), -1000000, 1000000), Y: clampInt(int(a[n+1]), -1000000, 1000000),
					Width: clampInt(int(a[n+2]), 0, 1000000), Height: clampInt(int(a[n+3]), 0, 1000000)}
			}
			s.renderer.Rectangle(uint(a[0]), bounds(1), bounds(5))
		}
		return true
	case effectCommand:
		if suppressEffects {
			return true
		}
		if len(a) >= 2 && s.slot(int(a[0])) {
			layer := uint(a[0])
			if a[1] != -1 && layer >= uint(s.layerLimit) {
				return true
			}
			parameters := make([]int, 0, len(a)-2)
			for _, value := range a[2:] {
				parameters = append(parameters, int(value))
			}
			// HAHEN 网格（effect 81）由宿主/后续子代理补齐；先用默认网格。
			if err := s.renderer.Effect(layer, int(a[1]), parameters, nil); err != nil {
				s.warn("Effect " + itoa(int(a[1])) + " uses basic alpha drawing")
			}
		}
		return true
	case clearAllCommand:
		s.renderer.ClearAll()
		for i := range s.layerVariables {
			s.layerVariables[i] = 0
		}
		s.cutins.WaitClick = false
		return true
	case faceTypeCommand:
		if s.faces.Enabled() && len(a) >= 2 {
			s.faces.Expression(int(a[0]), int(a[1]))
		}
		return true
	case mustFaceCommand:
		if s.faces.Enabled() && len(a) != 0 {
			s.faces.Force(a[0])
		}
		return true
	case cutinModeCommand:
		if len(a) != 0 {
			s.cutins.Mode(a[0])
		}
		return true
	case cutinClickCommand:
		if s.cutins.Enabled() && len(a) != 0 && a[0] == 1 {
			s.cutins.WaitClick = true
		}
		return true
	case clearCommand:
		if len(a) != 0 && s.slot(int(a[0])) {
			s.renderer.Clear(uint(a[0]))
		}
		return true
	case prepareCommand:
		if !suppressEffects {
			s.renderer.PrepareOverlap(nil)
		}
		return true
	case overlapCommand:
		if suppressEffects {
			return true
		}
		if s.frame.Dialogue.LayoutCommand != 0 {
			s.frame.Dialogue.LayoutCommand = printCommand
		}
		s.location()
		kind := 0
		if len(a) != 0 {
			kind = int(a[0])
		}
		duration := uint32(0)
		if len(a) > 1 && a[1] > 0 {
			duration = uint32(a[1])
		}
		if !s.renderer.StartOverlap(duration, kind, nil, nil) {
			s.warn("Unsupported wipe " + itoa(kind) + " uses crossfade")
		}
		s.counters.Overlaps++
		return true
	case drawCommand:
		if s.frame.Dialogue.LayoutCommand != 0 {
			s.frame.Dialogue.LayoutCommand = printCommand
		}
		s.applyNextWindow()
		if s.drawWindowWithMessage && (s.nextMessageType == 0 || s.nextMessageType == 3) {
			s.selectDialogueFace()
		}
		s.location()
		if len(a) == 0 || a[0] < 0 {
			s.drawRemaining = 0
		} else {
			s.drawRemaining = uint32(a[0])
		}
		s.counters.Draws++
		return true
	case selectCommand:
		if !s.hasUIMode {
			s.filmSkipEnabled = false
			s.ClearSkipFlags()
		}
		s.frame.Dialogue.WindowVisible = false
		s.location()
		return true
	case setCGCommand:
		s.cg(a)
		return true
	case setFilmCommand:
		s.film(a)
		return true
	case setCGByVarCommand:
		if len(a) == 5 && a[3] >= 0 && int(a[3]) < len(s.vars) {
			value := s.GetVarData(script.Word(a[3]))
			ok := false
			if a[4] == 0 || a[4] == 1 {
				ok = value == 0 || value == 1
			} else {
				ok = value == a[4]
			}
			if ok {
				s.cg(a)
			}
		}
		return true
	case 0x33330062: // SETVAR
		if len(a) >= 2 && a[0] >= 0 && int(a[0]) < len(s.vars) {
			s.SetVarData(script.Word(a[0]), a[1])
		}
		return true
	case 0x33330019, 0x3333001d, 0x3333005e, 0x3333006b:
		// PC 没有 SETSCENE/STARTFILM/FILMEXPSTATUS/SETACHIEVEMENT 的处理。
		return true
	}
	return false
}

// currentVoiceMessage 返回 Ctrl 跳过判定用的消息号。
func (s *Session) currentVoiceMessage() script.Word {
	if s.pendingVoice {
		return s.pendingVoiceMessage
	}
	return s.frame.Dialogue.MessageID
}

// truncateBytes 按字节截断。
func truncateBytes(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}

// ReceiveUserCommand0 处理 USER COMMAND。
func (s *Session) ReceiveUserCommand0(command script.Word, args []script.Value) {
	if s.hasUIMode {
		// 装饰脚本里的 USER COMMAND 只是让出一帧（Step 已按返回码返回），
		// 不能在这里再打开主剧情的模态或影片。
		return
	}
	if panelMode, ok := s.nativePanelCommands[command]; ok {
		s.enterNativePanel(panelMode, command, uint32(len(args)))
		return
	}
	if s.selectPlace.Command != nil && *s.selectPlace.Command == command {
		s.beginPlace(nnnruntime.ModeSelectPlace, &s.selectPlace)
		return
	}
	if s.selectPlace2.Command != nil && *s.selectPlace2.Command == command {
		s.beginPlace(nnnruntime.ModeSelectPlace2, &s.selectPlace2)
		return
	}
	if mode, ok := s.modalCommands[command]; ok {
		s.beginModal(mode, args, nil, false)
		return
	}
	if !s.hasMovieCommand || s.movieCommand != command {
		s.warn("Unsupported user command " + itoa(int(command)))
		return
	}
	number := 1
	if len(args) != 0 {
		number = int(args[0])
	}
	if number < 1 || number > s.movieCount {
		s.warn("Invalid PRINTMOVIE index " + itoa(number))
		return
	}
	s.location()
	s.runtime.UnlockGallery(nnnruntime.GalleryMovie, 0, script.Word(number-1))
	s.runtime.SetSkipActive(false)
	s.ClearSkipFlags()
	s.frame.Movie = uint(number)
}

// ReceiveUserFunction0 处理 USER FUNCTION。
func (s *Session) ReceiveUserFunction0(id script.Word, args []script.Value) {
	name := ""
	if s.hasRegistry {
		if found, ok := s.registry.GetName(int(id)); ok {
			name = found
		}
	}
	name = resource.FoldCP932(name)
	switch name {
	case "stopf5":
		if !s.hasUIMode {
			s.runtime.SetSkipActive(false)
		}
		s.ClearSkipFlags()
	case "savesystemfile":
		if !s.hasUIMode && !s.replayActive() {
			s.systemSaveRequested = true
		}
	case "layer":
		if len(args) != 0 && s.slot(int(args[0])) {
			hidden := len(args) > 1 && args[1] == 0
			s.hideLayers(uint32(1)<<uint(args[0]), hidden)
		}
	case "notice":
		if !s.hasUIMode && s.scriptNotices && len(args) != 0 && args[0] > 0 {
			s.pendingNotice = uint32(args[0])
		}
	default:
		if s.hasZukanFunction && id == s.zukanFunction {
			if len(args) != 0 && s.zukan != nil {
				s.zukan.Unlock(s.referenceRead(), s.referenceWrite(), int(args[0]))
			}
			return
		}
		if s.builtinUserFunction(name, args) {
			return
		}
		if !s.hasUIMode && !s.lastInput.LegacyCalculations && !s.lastInput.RecordedClock && s.chartFunction(id, name, args) {
			return
		}
		if name == "" {
			s.warn("Unsupported user function " + itoa(int(id)))
		} else {
			s.warn("Unsupported user function " + name)
		}
	}
}

// builtinUserFunction 处理引擎内置的用户函数。
func (s *Session) builtinUserFunction(name string, args []script.Value) bool {
	switch name {
	case "adjustdate":
		if s.dateID != script.Word(VariableCount) {
			date := s.GetVarData(s.dateID)
			month := int(date / 100)
			day := int(date % 100)
			if month < 0 || month >= len(DaysOfMonth) {
				s.warn("adjustdate: invalid month")
			} else if day > DaysOfMonth[month] {
				s.SetVarData(s.dateID, script.Value((month+1)*100+day-DaysOfMonth[month]))
			}
		}
	case "check", "checksys":
		from := script.Value(0)
		to := script.Value(0)
		if len(args) > 1 {
			from = args[0]
			to = args[1]
		} else if len(args) == 1 {
			to = args[0]
		}
		same := false
		if from >= 0 && from < 100 && to > 0 && int(to) <= len(s.answerStrings) {
			index := int(from)
			expected := s.localReplacement(index)
			if name == "checksys" {
				expected = s.runtime.SystemReplacement(index)
			}
			same = expected == s.answerStrings[to-1]
		}
		result := script.Value(0)
		if same {
			result = 1
		}
		s.SetVarData(s.compareResultVar, result)
	case "setresult":
		if !s.resultEnabled {
			return false
		}
		if len(args) != 0 {
			value := script.Value(1)
			if len(args) > 1 {
				value = args[1]
			}
			if s.runtime.SetResultIfClear(args[0], value) {
				if !s.replayActive() {
					s.systemSaveRequested = true
				}
				if s.scriptNotices && !s.hasUIMode && s.autoResultNotice > 0 {
					notice := int64(args[0]) + int64(s.autoResultNotice) - 1
					if notice > 0 && notice <= int64(^uint32(0)>>1) {
						s.pendingNotice = uint32(notice)
					}
				}
			}
		}
	case "getresult":
		if !s.resultEnabled || s.getResultVar == script.Word(VariableCount) {
			return false
		}
		if len(args) != 0 {
			threshold := script.Value(1)
			if len(args) > 1 {
				threshold = args[1]
			}
			value := script.Value(0)
			if s.runtime.ResultValue(args[0]) >= threshold {
				value = 1
			}
			s.SetVarData(s.getResultVar, value)
		}
	case "setachievement":
		index := script.Value(0)
		value := script.Value(100)
		if len(args) > 0 {
			index = args[0]
		}
		if len(args) > 1 {
			value = args[1]
		}
		s.runtime.SetAchievement(index, value)
		if !s.replayActive() {
			s.systemSaveRequested = true
		}
	default:
		return false
	}
	return true
}

// CompleteMinigame 记录小游戏完成并解锁奖励 CG。
func (s *Session) CompleteMinigame(number uint32) bool {
	setup := s.readConfig("init", "minigame.xtx")
	suffix := itoa(int(number) + 1)
	count := configInt(setup, "addMiniGame", 0)
	kind := configInt(setup, "miniGame"+suffix, 0)
	if count <= 0 || int(number) >= count || kind < 1 || kind > 10 {
		return false
	}
	id := s.variableID(configText(setup, "setVarName"+suffix, ""))
	if id < script.Word(VariableCount) {
		value := uint32(s.GetVarData(id))
		switch configInt(setup, "setVarType"+suffix, 1) {
		case 1:
			s.SetVarData(id, 1)
		case 2:
			s.SetVarData(id, script.Value(value+1))
		case 3:
			s.SetVarData(id, script.Value(value|(uint32(1)<<(number%32))))
		}
	}
	rewards := clampInt(configInt(setup, "setCGNumber"+suffix, 0), 0, 127)
	for i := 0; i < rewards; i++ {
		item := suffix + "_" + itoa(i+1)
		player := 0
		if i == 0 {
			player = configInt(setup, "setCGPlayer"+suffix, 0)
		}
		player = configInt(setup, "setCGPlayer"+item, player)
		cgNumber := 0
		if i == 0 {
			cgNumber = configInt(setup, "setCGParam"+suffix, 0)
		}
		cgNumber = configInt(setup, "setCGParam"+item, cgNumber)
		if player > 0 && cgNumber > 0 {
			s.runtime.UnlockGallery(nnnruntime.GalleryCg, script.Word(player-1), script.Word(cgNumber-1))
		}
	}
	s.systemSaveRequested = true
	return true
}
