package session

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kizuna/enginego/brand/kaguya/vm"
	"kizuna/enginego/core"
)

// maxSlots 与宿主存档页的数量上限一致（原版一页 8 格 + 分页）。
const maxSlots = 50 * slotsPerPage

// slotState is only the runtime projection of a native DAT. Nothing
// outside the original slot and its optional BMP is needed to resume.
type slotState struct {
	Title string
	Machine vm.Snapshot
	Commands []int32
	Ver4Trail []byte
	Patterns []patternSave

	Speaker      string
	Text         string
	AwaitingText bool
	MenuPending  bool

	BgmTrack int32
	LoopEffects []int32
	Scene    int32

	ProgramWords [32]int32
	ProgramBools [64]int32
	ProgResult   int32

	TitleText string
	WaitTicks int
	RouteScreen menuScreen
	RouteSaveIndex *int32
}

// slotIndices 仅列举文件名。标题的继续按钮无需解码所有槽位的 VM
// 快照和缩略图，详细内容推迟到打开存读档界面。
func (s *Session) slotIndices() []uint32 {
	present := make([]bool, s.slotLimit())
	if entries, err := os.ReadDir(filepath.Join(s.root, "Save")); err == nil {
		names := make(map[string]struct{}, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() {
				names[entry.Name()] = struct{}{}
			}
		}
		for index := range present {
			if _, ok := names[s.nativeName(uint32(index))]; ok {
				present[index] = true
			}
		}
	}
	var indices []uint32
	for i, exists := range present {
		if exists {
			indices = append(indices, uint32(i))
		}
	}
	return indices
}

func (s *Session) Slots() []core.Slot {
	indices := s.slotIndices()
	out := make([]core.Slot, 0, len(indices))
	for _, index := range indices {
		title, stamp, err := s.nativeSlotHeader(index)
		if err == nil {
			out = append(out, core.Slot{Index: index, Title: title.Title, SavedAt: stamp, Summary: title.Comment, Exists: true})
		}
	}
	return out
}

// Save 把当前运行状态写到 slot。
func (s *Session) Save(slot uint32, title string) error {
	if !s.opened || s.machine == nil || s.replaying {
		return errNotOpen
	}
	if slot >= s.slotLimit() || (!s.isQuickSlot(slot) && slot < quickSlotBase && slot >= s.normalSlotLimit()) {
		return fmt.Errorf("kaguya: 存档槽 %d 超出上限 %d", slot, s.slotLimit())
	}
	// 同步写入原生存档和缩略图期间没有可提交的画面。暂停可见
	// 轨道、Pattern 起点与唤醒/渐显计时，避免慢速存储导致保存后跳帧。
	defer func(start time.Time) {
		pause := s.clockNow().Sub(start)
		if pause <= 0 {
			return
		}
		for i := range s.sceneCache.dynamic {
			g := &s.sceneCache.dynamic[i]
			if g.still == nil && !g.layer.started.IsZero() {
				g.layer.started = g.layer.started.Add(pause)
			}
		}
		if s.patterns != nil {
			for i := range s.patterns.layers {
				if !s.patterns.layers[i].started.IsZero() {
					s.patterns.layers[i].started = s.patterns.layers[i].started.Add(pause)
				}
			}
			for _, slot := range s.patterns.slots {
				if slot != nil && !slot.started.IsZero() {
					slot.started = slot.started.Add(pause)
				}
			}
		}
		if !s.animationDue.IsZero() {
			s.animationDue = s.animationDue.Add(pause)
		}
		if !s.waitUntil.IsZero() {
			s.waitUntil = s.waitUntil.Add(pause)
		}
		if !s.messageStarted.IsZero() {
			s.messageStarted = s.messageStarted.Add(pause)
		}
	}(s.clockNow())
	saved := slotState{
		Title:        title,
		Machine:      s.machine.Snapshot(),
		Commands:     s.commandHistory,
		Patterns:     s.patterns.snapshot(),
		Speaker:      s.speaker,
		Text:         s.text,
		AwaitingText: s.awaitingText,
		MenuPending:  s.menuPending,
		BgmTrack:     s.bgmTrack,
		Scene:        s.scene,
		ProgramWords: s.programWords,
		ProgramBools: s.programBools,
		ProgResult:   s.progResult,
		TitleText:    s.titleText,
		WaitTicks:    s.remainingWaitTicks(),
	}
	if s.routePicker.active() {
		saved.WaitTicks = 0
		saved.RouteScreen = s.routePicker.screen
		if s.savePointFile == s.fileID && s.savePoint >= 0 {
			index := s.savePoint
			saved.RouteSaveIndex = &index
		}
	}
	if s.hasOriginalUI() || s.camoUI {
		saved.LoopEffects = s.loopEffects[:]
	}
	if s.camoUI {
		if s.screen == menuCamoMap || s.screen == menuCamoCharacter {
			saved.RouteScreen = s.screen
		} else if s.camoSuspended == menuCamoMap {
			saved.RouteScreen = s.camoSuspended
		}
		// These native scripts register opcode 25 immediately before
		// computing the picker. The suspended program itself has no
		// [SAVE] entry, so exporting its PC would create an invalid DAT.
		if saved.RouteScreen != menuNone && s.savePointFile == s.fileID && s.savePoint >= 0 {
			index := s.savePoint
			saved.RouteSaveIndex = &index
			saved.WaitTicks = 0
		}
	}
	if (s.camoUI || s.linkPreferences()) && !s.camoSettings.History {
		saved.Commands = nil
	}
	native, err := s.encodeNativeSlot(slot, &saved)
	if err != nil {
		return err
	}
	if native == nil {
		return fmt.Errorf("kaguya: 当前指令没有原版存档点")
	}
	now := s.clockNow()
	s.frame.Clear(0xff000000)
	s.textRuns = s.textRuns[:0]
	if s.routePicker.active() {
		// The slot menu overlays the chooser. Capture the gameplay screen
		// with the pending action reset, just as loading the slot will.
		screen, picker, confirm := s.screen, s.routePicker, s.vrmConfirm
		s.screen, s.routePicker, s.vrmConfirm = picker.screen, routePicker{screen: picker.screen, character: -1, program: picker.program}, ""
		s.drawVRMMenu(now)
		s.screen, s.routePicker, s.vrmConfirm = screen, picker, confirm
	} else if s.camoUI && saved.RouteScreen == menuCamoMap {
		s.drawCamoMap(now)
	} else if s.camoUI && saved.RouteScreen == menuCamoCharacter {
		s.drawCamoScreen(now)
	} else {
		// 缩略图不是一次屏幕呈现。快进中保存一个从未提交的画面时，
		// 不可提前启动轨道，否则保存路径会比重新加载路径多走一段。
		due := s.animationDue
		s.sceneCache.capturing = true
		s.renderStory(now, true)
		s.sceneCache.capturing = false
		s.animationDue = due
	}
	s.invalidate()
	if err := s.writeNativeSlot(slot, native); err != nil {
		return err
	}
	s.hasSlots = true
	if s.isQuickSlot(slot) {
		s.hasQuickSlots = true
	}
	return s.Checkpoint()
}

func writeSaveAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".kaguya-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

// Load 读档并恢复 VM/Pattern/对白状态。
func (s *Session) Load(slot uint32) (core.Step, error) {
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if slot >= s.slotLimit() || (!s.isQuickSlot(slot) && slot < quickSlotBase && slot >= s.normalSlotLimit()) {
		return core.StepFaulted, fmt.Errorf("kaguya: 存档槽 %d 超出上限 %d", slot, s.slotLimit())
	}
	if err := s.awaitMessages(); err != nil {
		return core.StepFaulted, err
	}
	saved, err := s.readSlot(slot)
	if err != nil {
		return core.StepFaulted, err
	}
	script, err := s.loadScript(saved.Machine.FileID)
	if err != nil {
		return core.StepFaulted, err
	}
	machine := vm.New(script, host{s})
	machine.SetFileID(saved.Machine.FileID)
	if err := machine.Restore(saved.Machine); err != nil {
		return core.StepFaulted, err
	}
	// Commit the replacement only after the script and snapshot validate.
	s.resetRun()
	// 存档可能在会话打开后由宿主导入，读档成功后应刷新工具栏状态。
	s.hasSlots = true
	if s.isQuickSlot(slot) { s.hasQuickSlots = true }
	s.current, s.fileID = script, saved.Machine.FileID
	machine.Loader = s.loadScriptForVM
	s.machine = machine
	s.patterns.reset(s.layerEntries(script))
	s.patterns.restore(saved.Patterns)
	if command, ok := s.savedTextCommand(saved); ok {
		s.patterns.selectEntry(command.PatternEntry)
		if (s.hasOriginalUI() || s.camoUI) && len(saved.LoopEffects) == 0 {
			saved.LoopEffects = command.ResourceSlots[:]
		}
		if s.camoUI && saved.BgmTrack < 0 {
			saved.BgmTrack = command.MessageResource
		}
	}
	s.commandHistory = saved.Commands
	s.ver4Trail = saved.Ver4Trail
	s.restoreBacklog()
	if len(s.commandHistory) != 0 {
		command := s.commandHistory[len(s.commandHistory)-1]
		_, _, s.lastVoices, _ = s.messageLine(command)
		s.vrmReadLine = s.commandWasRead(command)
	}
	s.speaker = saved.Speaker
	s.text = saved.Text
	s.awaitingText = saved.AwaitingText
	s.menuPending = saved.MenuPending
	s.pendingMenu = saved.Machine.PendingMenu
	s.bgmTrack = saved.BgmTrack
	// 读档后宿主媒体可能还停在上一条时间线：BGM 重新发一次（同一首会被
	// 播放器去重/续播），语音一律停掉，脚本从恢复点继续。
	s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioStopVoice, Channel: voiceChannel})
	if s.bgmTrack >= 0 {
		s.audioEvents = append(s.audioEvents, s.audio.bgmEvent(s.bgmTrack))
	} else {
		s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioStopBGM, Channel: 0})
	}
	if len(saved.LoopEffects) == len(s.loopEffects) && s.audio != nil {
		for group, id := range saved.LoopEffects {
			s.changeLoopEffect(int32(group), id)
		}
	}
	s.scene = saved.Scene
	if !s.globalAvailable {
		s.programWords = saved.ProgramWords
	}
	s.programBools = saved.ProgramBools
	if saved.RouteSaveIndex != nil {
		s.savePoint, s.savePointFile = *saved.RouteSaveIndex, s.fileID
	}
	s.progResult = saved.ProgResult
	s.titleText = saved.TitleText
	s.waitTicks = max(0, min(saved.WaitTicks, 60*60*24))
	if s.waitTicks > 0 {
		s.waitUntil = s.clockNow().Add(tickTime(int64(s.waitTicks)))
	}
	s.started = true
	s.invalidate()
	s.messageStarted = s.clockNow()
	switch {
	case (s.camoUI || s.edition != noPicker) && saved.RouteSaveIndex != nil:
		// Re-evaluate the room assignments from the script's registered
		// checkpoint, just as the game does. ProgramWait restores the
		// pending interaction and its BGM before the host sees the frame.
		s.step = core.StepContinue
		return s.run(4096)
	case s.routeGame && (saved.RouteScreen == menuDiet || saved.RouteScreen == menuSpring):
		s.routePicker = routePicker{screen: saved.RouteScreen}
		s.setMenu(saved.RouteScreen)
	case s.menuPending:
		s.buildChoices()
		s.step = core.StepAwaitChoice
	case s.awaitingText:
		s.step = core.StepAwaitInput
		s.armAuto(s.messageStarted)
	case s.waitTicks > 0:
		s.step = core.StepWait
	default:
		s.step = core.StepContinue
	}
	return s.step, nil
}

// The pending command identifies the authored scene to restore.
func (s *Session) savedTextCommand(saved *slotState) (vm.TextCmd, bool) {
	if saved.MenuPending {
		return saved.Machine.PendingMenu.TextCmd, true
	}
	if saved.AwaitingText {
		for _, in := range s.current.Instructions() {
			if in.Offset+int(in.Len) == saved.Machine.PC && in.Op == 7 {
				return vm.DecodeText(in.Body)
			}
		}
	}
	return vm.TextCmd{}, false
}

func (s *Session) remainingWaitTicks() int {
	if s.waitUntil.IsZero() {
		return 0
	}
	return int(max(0, (time.Until(s.waitUntil)*60+time.Second-1)/time.Second))
}

// PreviewSlot returns the summary and the saved BGRA thumbnail.
func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	if slot >= s.slotLimit() {
		return core.SlotPreview{}, false
	}
	return s.previewNativeSlot(slot)
}
