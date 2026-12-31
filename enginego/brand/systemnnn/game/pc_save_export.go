package game

// 本文件移植 make_pc_save / export_pc_save / export_presented_pc_save：
// 把当前会话状态写成 PC 原生格式。
//
// 支持 dialogue / choice / place / native panel 与可保存的 SELECTCHART 菜单；
// 无法表达的状态（chart 有待确认/暂存分支等）由 modal_savable 拒绝。

import (
	"math"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/game/panel"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// ExportPCSave 从当前会话生成 PC 原生存档。
// pixels 非空时表示宿主提供的预览图（宽高必须匹配）；否则用当前合成画面。
func (s *Session) ExportPCSave(pixels []uint32, width, height int) ([]byte, error) {
	saved, err := s.makePCSave(pixels, width, height, nil, true)
	if err != nil {
		return nil, err
	}
	return save.ExportPC(saved)
}

// ExportPresentedPCSave 用最近呈现的画面生成 PC 存档。
// 与参考一样，在没有可呈现画面时退化为空白缩略图。
func (s *Session) ExportPresentedPCSave() ([]byte, error) {
	// 已呈现帧的位置仍匹配且处于"无消息窗口"模式：直接复用缓存像素。
	if s.hasPresentedPCThumbnail &&
		s.presentedPCThumbnailPosition.matches(s.expectedPlaneKey(), s.frame) &&
		s.pcThumbnailWithoutMessage() {
		return s.ExportPCSave(s.presentedPCThumbnail, s.pcThumbnailWidth, s.pcThumbnailHeight)
	}
	var source *render.Surface
	chart := s.frame.Wait == WaitModal && s.frame.HasModal && s.frame.Modal.Mode == nnnruntime.ModeSelectChart
	if s.frame.Wait == WaitNativePanel && s.nativePanel.Area != nil {
		s.paintNativePanel(&s.nativePanel)
		source = &s.nativePanel.Surface
	} else if s.frame.Wait == WaitDialogue || s.frame.Wait == WaitChoice || s.frame.Wait == WaitPlace || chart {
		if s.pcThumbnailWithoutMessage() {
			source = s.renderer.SceneSurface()
		} else {
			source = s.renderer.PresentedSurface()
		}
		if source != nil && (source.Width <= 0 || source.Height <= 0 ||
			len(source.RGB) != source.Width*source.Height*3) {
			source = nil
		}
	}
	saved, err := s.makePCSave(nil, 0, 0, source, false)
	if err != nil {
		return nil, err
	}
	return save.ExportPC(saved)
}

// makePCSave 是参考 make_pc_save 的移植。
func (s *Session) makePCSave(pixels []uint32, pictureWidth, pictureHeight int,
	presentedSource *render.Surface, renderPreview bool) (*save.PCSave, error) {
	if s.hasUIMode {
		return nil, errPCInvalid("Cannot export a PC save from a decorative UI session")
	}
	if s.replayActive() {
		return nil, errPCInvalid("Cannot export a PC save from a replay session")
	}
	place := s.frame.Wait == WaitPlace
	native := s.NativePanelCanSave()
	chart := s.modalSavable() && s.frame.HasModal && s.frame.Modal.Mode == nnnruntime.ModeSelectChart
	if s.frame.Wait != WaitDialogue && s.frame.Wait != WaitChoice && !place && !chart && !native {
		return nil, errPCInvalid("this game mode or save layout cannot be exported to the PC engine")
	}
	saved := &save.PCSave{
		Header:            save.PCHeader{Name: s.pcSaveHeader},
		Info:              save.PCInfo{Version: int(s.gameVersion)},
		ExtensionCodeBase: save.PCFirstExtensionCode,
	}
	if s.cutins.Enabled() {
		cutin := s.cutins.Words
		saved.Cutin = &cutin
	}
	saved.Omake = s.omake
	layout := s.PCSaveLayout()
	saved.LayerRecords = int(layout.LayerRecords)
	saved.MessageWidth = layout.MessageWidth
	saved.StatusBytes = s.pcStatusBytes()
	if s.saveLayout != nil && s.saveLayout.ExtensionCodeBase != nil && *s.saveLayout.ExtensionCodeBase != 0 {
		saved.ExtensionCodeBase = *s.saveLayout.ExtensionCodeBase
	}

	mode := nnnruntime.ModeSelectMessage
	if s.frame.Wait == WaitDialogue {
		mode = nnnruntime.ModePrintMessage
	}
	var status *save.PCStatus
	var err error
	switch {
	case native:
		command, ok := s.savedUserCommand()
		if !ok || command != s.nativePanel.Command {
			return nil, errPCInvalid("no exportable native panel at the current script position")
		}
		status, err = s.makePCStatus(nnnruntime.RuntimeMode(panel.SelectionMode), true, false)
	case place:
		placeMode := s.runtime.Mode()
		setup := s.placeConfig(placeMode)
		command, ok := s.savedUserCommand()
		if setup == nil || !ok || setup.Command == nil || command != *setup.Command {
			return nil, errPCInvalid("no exportable place at the current script position")
		}
		status, err = s.makePCStatus(nnnruntime.RuntimeMode(placeMode), true, false)
	case chart:
		status, err = s.makePCStatus(s.chartPCMode(), true, false)
	default:
		status, err = s.makePCStatus(mode, true, false)
	}
	if err != nil {
		return nil, err
	}
	status.Remaining = int(s.SaveSlotArt())

	active := s.vm.GetVM(s.vm.ActiveMode())
	if active == nil {
		return nil, errPCInvalid("PC save has no active script")
	}
	var rows []string
	if s.frame.Wait == WaitDialogue || place || native || chart {
		if s.frame.Wait == WaitDialogue {
			message, ok := active.SavedDialogue()
			if !ok || message.ID > math.MaxInt32 {
				return nil, errPCInvalid("no exportable dialogue at the current script position")
			}
			status.LastMessageID = int(message.ID)
		} else {
			status.LastMessageID = int(s.frame.Dialogue.MessageID & 0xffff)
		}
		status.MessageSerial = int(s.frame.Dialogue.MessageID)
		status.MessageSubMode = int(s.frame.Dialogue.LayoutCommand)
		raw := s.frame.Dialogue.RawBytes
		rawComplete := !s.cutins.Active() && s.frame.Dialogue.Command != uint32(appendCommand) &&
			s.replaceDialogue(raw) == s.frame.Dialogue.DisplayBytes
		if rawComplete {
			rows = messageRows(raw)
		} else {
			rows = messageRows(s.frame.Dialogue.DisplayBytes)
		}
		status.MessageCount = len(rows)
	} else if !place && !native {
		id, ok := active.SavedSelectionID()
		if !ok || id > math.MaxInt32 || !s.frame.HasSelection {
			return nil, errPCInvalid("no exportable choice at the current script position")
		}
		choice := s.frame.Selection
		status.LastSelectID = int(id)
		status.SelectSerial = int(choice.Serial)
		status.SelectTimeLimit = int(s.frame.ChoiceLimitMS)
		status.SelectTimeCount = int(s.frame.ChoiceRemainingMS)
		status.AutoSelect = int(choice.AutoSelect)
		status.SpecialFlag = int(choice.Special)
		rows = append(rows, choice.Messages...)
		status.SelectAddCount = len(rows)
		rows = append(rows, choice.Options...)
		status.SelectCount = len(rows)
	}
	if (!native && !place && !chart && len(rows) == 0) || len(rows) > len(saved.Messages) {
		return nil, errPCInvalid("invalid PC save message rows")
	}

	// largeComment：PC 的 256 字节备注保留两个终止符，只做槽位摘要。
	if saved.StatusBytes >= save.PCClassicStatusBytes &&
		(s.frame.Wait == WaitDialogue || s.frame.Wait == WaitChoice) {
		body := s.frame.Dialogue.DisplayBytes
		if s.frame.Wait == WaitChoice {
			body = s.replaceDialogue(joinMessageRows(rows))
		} else if !s.cutins.Active() && s.frame.Dialogue.LayoutCommand == uint32(printCommand) && s.printName {
			end := strings.IndexAny(body, "\r\n")
			name := body
			if end >= 0 {
				name = body[:end]
			}
			_, knownName := s.speakerNames[name]
			if !s.autoNameWindow || knownName {
				if end < 0 {
					body = ""
				} else {
					start := end + 1
					if body[end] == '\r' && start < len(body) && body[start] == '\n' {
						start++
					}
					body = body[start:]
				}
			}
		}
		oneByte := s.oneByteText
		status.LargeComments[0] = nnnruntime.TextSummary(body, 40, 254, &oneByte)
		// 有效的空备注必须保持为空串占位，避免回退到旧文件的 MESSAGE。
		if status.LargeComments[0] == "" {
			status.LargeComments[0] = " "
		}
	}

	if saved.StatusBytes == save.PCPreviewStatusBytes && !place && !native && !chart {
		status.LogMessages = s.loadedPCPreview
		empty := true
		for _, row := range status.LogMessages {
			if row != "" {
				empty = false
				break
			}
		}
		if empty {
			display := rows
			if s.frame.Wait == WaitDialogue {
				display = messageRows(s.frame.Dialogue.DisplayBytes)
			}
			count := min(len(display), len(status.LogMessages))
			for i := 0; i < count; i++ {
				muted := i < status.SelectAddCount
				if s.frame.Wait == WaitDialogue {
					muted = i == 0 && s.frame.Dialogue.LayoutCommand == uint32(printCommand) &&
						s.frame.Dialogue.Speaker != ""
				}
				line := display[i]
				if muted {
					line = ";" + line
				}
				if len(line) < 2 || len(line) >= 256 {
					break
				}
				status.LogMessages[i] = line
			}
		}
	}
	for i, row := range rows {
		saved.Messages[i] = row
	}
	// 所有 GAMESTATUS 字段（对白 ID、备注、日志预览）在这一刻已经定稿。
	saved.Status = *status

	// GAMEVAR：写本地段，系统段由 RuntimeContext 负责。
	extended := s.systemVariableEnd == 1200
	capacity, localEnd := 1024, 1000
	if extended {
		capacity, localEnd = 2224, 2200
	}
	saved.Vars = make([]int32, capacity)
	for i := 0; i < localEnd; i++ {
		saved.Vars[i] = int32(s.variableValue(script.Word(i)))
	}

	for i := 0; i < int(s.layerLimit); i++ {
		layer := &s.renderer.Slots[i]
		// 参考的 write_save 只序列化 layer_records 条记录；超出的图层
		// 不会进入文件，这里保持同样的静默丢弃语义。
		if i >= saved.LayerRecords {
			continue
		}
		if !layer.Enabled && s.inactivePCLayers[i].Present {
			saved.Effects[i] = s.inactivePCLayers[i].Effect
			saved.Filenames[i] = s.inactivePCLayers[i].Filename
			continue
		}
		effect := &saved.Effects[i]
		if layer.Enabled {
			effect.Flag = 1
		}
		effect.Picture = -1
		if layer.Texture != nil && layer.Effect != 54 {
			effect.Picture = i
		}
		effect.Command = layer.Effect
		effect.Count = int(layer.Count)
		effect.CountMax = int(s.renderer.Duration(uint(i)))
		effect.PreviousEffect = effect.Command
		effect.NotTransparent = layer.Opaque
		rect := func(r render.Rect) save.PCRect {
			return save.PCRect{Left: r.X, Top: r.Y, Right: r.Width, Bottom: r.Height}
		}
		effect.Src = rect(layer.Source)
		effect.SrcFrom = rect(layer.Source)
		effect.SrcTo = rect(layer.Source)
		effect.DstFrom = rect(layer.From)
		effect.DstTo = rect(layer.To)
		effect.Dst = rect(s.renderer.Destination(uint(i)))
		parameters := s.renderer.SaveParameters(uint(i))
		if len(parameters) > len(effect.Parameters) {
			return nil, errPCInvalid("layer parameters exceed the PC save layout")
		}
		for j, value := range parameters {
			if value < math.MinInt32 || value > math.MaxInt32 {
				return nil, errPCInvalid("layer parameter is outside the PC save range")
			}
			effect.Parameters[j] = int32(value)
		}
		if layer.Texture != nil {
			saved.Filenames[i] = s.assets.PCReference(layer.Texture)
			if saved.Filenames[i] == "" {
				return nil, errPCInvalid("layer texture has no equivalent PC resource path")
			}
		}
	}

	thumbnail := &saved.Thumbnail
	thumbnail.Width = s.pcThumbnailWidth
	thumbnail.Height = s.pcThumbnailHeight
	if len(pixels) != 0 {
		result, err := save.ThumbnailFromPixels(pixels, pictureWidth, pictureHeight,
			thumbnail.Width, thumbnail.Height)
		if err != nil {
			return nil, err
		}
		*thumbnail = result
	} else if presentedSource != nil || renderPreview || native {
		image := presentedSource
		if image == nil {
			if native {
				s.paintNativePanel(&s.nativePanel)
				image = &s.nativePanel.Surface
			} else {
				image = s.renderer.Surface()
			}
		}
		result, err := thumbnailFromSurface(image, thumbnail.Width, thumbnail.Height)
		if err != nil {
			return nil, err
		}
		*thumbnail = result
	} else {
		thumbnail.Pixels = make([]uint32, thumbnail.Width*thumbnail.Height)
	}

	if s.pcSaveLog {
		log := &save.PCLog{Layout: s.pcLogLayout, VoiceCount: s.pcLogVoices}
		for _, line := range s.backlog {
			lines := messageRows(line.Text)
			for i, text := range lines {
				item := save.PCLogEntry{Text: text}
				if line.Color < 0 {
					item.Color = 0xffffff
				} else {
					item.Color = uint32(line.Color)
				}
				if i == 0 {
					voice := 0
					for _, name := range line.Voices {
						if voice == log.VoiceCount {
							break
						}
						if name != "" && len(name) < 16 {
							item.Voices[voice] = name
							voice++
						}
					}
				}
				log.Entries = append(log.Entries, item)
			}
		}
		if len(log.Entries) > save.PCLogLimit {
			log.Entries = log.Entries[len(log.Entries)-save.PCLogLimit:]
		}
		saved.Log = log
	}
	if err := s.savePCExtensions(saved); err != nil {
		return nil, err
	}
	return saved, nil
}

// pcStatusBytes 返回布局决定的 GAMESTATUS 大小。
func (s *Session) pcStatusBytes() int {
	if s.saveLayout != nil {
		return s.saveLayout.StatusBytes()
	}
	return save.PCClassicStatusBytes
}

// savedUserCommand 返回当前脚本位置的 USER COMMAND 操作码。
func (s *Session) savedUserCommand() (script.Word, bool) {
	if s.vm == nil {
		return 0, false
	}
	active := s.vm.GetVM(s.vm.ActiveMode())
	if active == nil {
		return 0, false
	}
	command, ok := active.SavedUserCommand()
	return command.Command, ok
}

// makePCStatus 是参考 make_pc_status 的移植。
func (s *Session) makePCStatus(mode nnnruntime.RuntimeMode, allowRaw, forceRaw bool) (*save.PCStatus, error) {
	status := &save.PCStatus{}
	if err := s.capturePCStatus(status, mode); err != nil {
		return nil, err
	}
	status.SaveCount = 1
	adjusted := !forceRaw && s.vm.PCAdjustmentIDs()
	wait := script.PcScriptWaitCommand
	switch mode {
	case nnnruntime.ModeTitle:
		wait = script.PcScriptWaitRaw
	case nnnruntime.ModePrintMessage:
		wait = script.PcScriptWaitDialogue
	case nnnruntime.ModeSelectMessage:
		wait = script.PcScriptWaitSelection
	}
	var positions [script.ScriptModeCount]script.PcScriptSlot
	result := s.vm.CapturePCPositions(&positions, adjusted, wait)
	if !result.OK() && adjusted && allowRaw {
		adjusted = false
		result = s.vm.CapturePCPositions(&positions, false, wait)
	}
	if !result.OK() {
		return nil, errPCInvalid(result.Detail)
	}
	if adjusted {
		status.AdjustVersion = 1
	}
	if positions[0].Path != "spt/sys.spt" {
		return nil, errPCInvalid("PC save requires the game control script")
	}
	for i := 0; i <= status.RunMode; i++ {
		position := &positions[i]
		slot := &status.VM[i]
		if position.PC > script.WordIndex(math.MaxInt32) || len(position.Stack) >= 250 {
			return nil, errPCInvalid("script position exceeds the PC save format")
		}
		if i != 0 {
			id, ok := s.scriptIDs[scriptStem(position.Path)]
			if !ok {
				return nil, errPCInvalid("active script is outside the PC project table")
			}
			slot.ScriptNumber = int(id)
		}
		slot.PC = int(position.PC)
		slot.StackPointer = len(position.Stack)
		for j, value := range position.Stack {
			if value > math.MaxInt32 {
				return nil, errPCInvalid("invalid PC save SUB call frame")
			}
			slot.CallStack[j] = int32(value)
		}
		slot.CallStack[253] = -1
		if position.ScriptCall <= math.MaxInt32 {
			slot.CallStack[253] = int32(position.ScriptCall)
		}
		slot.CallStack[254] = -1
		if position.CommandCall <= math.MaxInt32 {
			slot.CallStack[254] = int32(position.CommandCall)
		}
	}
	return status, nil
}

// capturePCStatus 是参考 capture_pc_status 的移植。
func (s *Session) capturePCStatus(status *save.PCStatus, mode nnnruntime.RuntimeMode) error {
	now := time.Now()
	status.SavedAt = save.PCDateTime{
		Year: now.Year(), Month: int(now.Month()), Day: now.Day(), Weekday: int(now.Weekday()),
		Hour: now.Hour(), Minute: now.Minute(), Second: now.Second(), Millisecond: now.Nanosecond() / 1e6,
	}
	// 未绑定日期下标（-1）在 PC 里就是编码字面量 0x7fff。
	date := script.Value(0x7fff)
	if s.dateID < script.Word(VariableCount) {
		date = s.variableValue(s.dateID)
	}
	status.GameMonth = int(date / 100)
	status.GameDay = int(date % 100)
	status.GameWeekday = weekday(int64(s.scriptYear()), int(date))
	status.GameMode = int(mode)
	status.RunMode = int(s.vm.ActiveMode())
	status.FrameMS = int(s.period)
	status.Remaining = 30
	status.LastHeroine = s.lastHeroine
	status.WindowNumber = s.windowType
	status.FontType = s.fontType
	status.WindowVisible = s.frame.Dialogue.WindowVisible
	status.RenameLayer = int(int32(s.renameLayers))
	if s.filmSkipEnabled {
		status.SkipFilm = 1
	}
	status.CursorNumber = s.frame.ScriptCursor
	status.MouseNumber = s.frame.ScriptMouse
	status.ConfigMask = s.frame.ConfigMask
	status.LayerOff = s.renderer.HiddenLayers()
	status.AutoMessage = s.autoMessage
	status.CannotClick = s.cannotClick
	status.CannotSkip = s.cannotSkip
	status.Surname = s.surname
	status.GivenName = s.givenName

	audio := s.audio
	status.BGMNumber = -1
	if audio.BGMNumber > 0 {
		status.BGMNumber = int(audio.BGMNumber) - 1
	}
	status.BGMPlays = int(audio.BGMPlays)
	status.BGMVolume = int(audio.BGMVolume)
	for i := 0; i < len(audio.Sound); i++ {
		if audio.Sound[i] != 0 {
			status.LoopSound[i][0] = 1
			status.LoopSound[i][1] = audio.Sound[i]
		}
	}
	for i := 0; i < len(audio.Voice); i++ {
		status.LoopVoice[i][0] = audio.Voice[i]
		status.LoopVoiceNames[i] = audio.VoiceName[i]
		status.VoiceExistCount[i] = uint8(audio.VoiceSeen[i])
	}

	for i := 0; i < int(s.layerLimit); i++ {
		binding := s.layerVariables[i]
		limit := script.Value(32767)
		if s.layerLimit == 32 {
			limit = 127
		}
		if binding < 0 || binding > limit {
			return errPCInvalid("layer binding exceeds the PC save layout")
		}
		shift := uint(0)
		if i >= 16 {
			shift = 8
		}
		status.LayerVariables[i%16] |= uint16(uint32(binding) << shift)
	}
	return nil
}

// savePCExtensions 是参考 save_pc_extensions 的移植。
func (s *Session) savePCExtensions(saved *save.PCSave) error {
	order, err := s.pcExtensionOrder(s.pcRegistersOkikae())
	if err != nil {
		return err
	}
	var assignment panel.AssignmentBlocks
	hasAssignment := false
	if s.assignmentAvailable {
		assignment = panel.ExportAssignment(s.nativePanel.Memory)
		hasAssignment = true
	}
	gameIndex := 0
	for _, extension := range order {
		switch extension {
		case PcExtensionEmpty:
			saved.Extensions = append(saved.Extensions, nil)
		case PcExtensionOkikae:
			table := make([]string, save.PCOkikaeCount)
			for i := range table {
				table[i] = s.localReplacement(i)
			}
			payload, err := save.WriteOkikae(table)
			if err != nil {
				return err
			}
			saved.Extensions = append(saved.Extensions, payload)
		case PcExtensionFace:
			saved.Extensions = append(saved.Extensions, s.faces.PCPayload())
		case PcExtensionChart:
			if !s.configureChart() {
				return errPCInvalid("missing PC chart configuration")
			}
			run := s.currentChartRun()
			out := save.NewSnapshotWriter(len(run.CanSelect)*4 + len(run.MoveRoad))
			for _, word := range run.CanSelect {
				out.U32(uint32(word))
			}
			out.Raw(run.MoveRoad)
			if out.Err() != nil {
				return errPCInvalid(out.Err().Error())
			}
			saved.Extensions = append(saved.Extensions, out.Bytes)
		case PcExtensionGame:
			if !hasAssignment {
				return errPCInvalid("unsupported game-defined PC extension")
			}
			if gameIndex >= len(assignment) {
				return errPCInvalid("too many assignment extensions")
			}
			saved.Extensions = append(saved.Extensions, assignment[gameIndex])
			gameIndex++
		}
	}
	return nil
}

// thumbnailFromSurface 按 make_pc_save 的最近邻公式缩放 RGB 画面。
func thumbnailFromSurface(image *render.Surface, width, height int) (save.PCThumbnail, error) {
	var out save.PCThumbnail
	if image == nil || image.Width <= 0 || image.Height <= 0 ||
		len(image.RGB) != image.Width*image.Height*3 {
		return out, errPCInvalid("invalid PC save preview")
	}
	if width < 1 || height < 1 || width > 4096 || height > 4096 {
		return out, errPCInvalid("invalid PC thumbnail size")
	}
	out.Width = width
	out.Height = height
	out.Pixels = make([]uint32, 0, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := ((y*image.Height/height)*image.Width + x*image.Width/width) * 3
			out.Pixels = append(out.Pixels, uint32(image.RGB[offset])<<16|
				uint32(image.RGB[offset+1])<<8|uint32(image.RGB[offset+2]))
		}
	}
	return out, nil
}
