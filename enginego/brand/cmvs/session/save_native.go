// 原生 CSV2 读档对应 Rust runtime/save.rs 的候选状态恢复流程。
package session

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/brand/cmvs/vm"
)

type nativeSaveImages struct{ session *Session }

func (source nativeSaveImages) Read(name []byte) (*format.DecodedImage, error) {
	image, found, err := source.session.loadImage(name)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("cmvs: saved image %q is missing", decodeText(name))
	}
	alpha, known := image.SourceAlpha()
	return &format.DecodedImage{Pixels: *image, Alpha: alpha || !known}, nil
}

func (s *Session) nativeSaveLayout() (format.SnapshotLayout, error) {
	if !s.nativeLayoutCached {
		s.nativeLayout, s.nativeLayoutErr = s.detectNativeSaveLayout()
		s.nativeLayoutCached = true
	}
	return s.nativeLayout, s.nativeLayoutErr
}

func (s *Session) detectNativeSaveLayout() (format.SnapshotLayout, error) {
	if s.family != format.SaveFamilyCMVS {
		return 0, fmt.Errorf("cmvs: native CSP restore is unsupported")
	}
	selected := s.profile
	if selected == nil {
		return 0, fmt.Errorf("cmvs: native save requires a recognized engine build")
	}
	build, ok := selected.InspectedBuild()
	if !ok {
		return 0, fmt.Errorf("cmvs: native saves are not verified for profile %s", selected.ID)
	}
	switch build {
	case InspectedCmvs20070119:
		return format.SnapshotTextV1SceneLegacy, nil
	case InspectedCmvs20071117:
		return format.SnapshotTextV1SceneV1, nil
	case InspectedCmvs20080719, InspectedCmvs20080903:
		return format.SnapshotTextV1SceneV2, nil
	case InspectedCmvs20090815:
		return format.SnapshotTextV1SceneV2Collision, nil
	case InspectedCmvs20100314:
		return format.SnapshotTextV2WindowV2, nil
	case InspectedCmvs20101211, InspectedCmvs20110525, InspectedCmvs20120309, InspectedCmvs20130131, InspectedCmvs20140217, InspectedCmvs20150405:
		return format.SnapshotTextV2, nil
	case InspectedCmvs20160201, InspectedCmvs20171114, InspectedCmvs20171129:
		return format.SnapshotTextV3, nil
	case InspectedCmvs20190305, InspectedCmvs20190405, InspectedCmvs20211006, InspectedCmvs20221105:
		return format.SnapshotTextV3SceneV4, nil
	}
	return 0, fmt.Errorf("cmvs: native save layout is unavailable for %s", selected.ID)
}

func selectNativeProfile(root string) (*EngineProfile, error) {
	evidence, err := EvidenceExecutablesIn(root)
	if err != nil {
		return nil, err
	}
	registry := BuiltinRegistry()
	var selected *EngineProfile
	for _, file := range evidence {
		profile, _ := registry.Binary(file.SHA256)
		if profile == nil {
			continue
		}
		if selected != nil && selected.ID != profile.ID {
			selected = nil
			break
		}
		selected = profile
	}
	if selected != nil {
		return selected, nil
	}
	// Data-only installs may omit Windows executables. The reference registry
	// can verify their build from the original startup script and script archive.
	game, selectionErr := registry.IdentifyGame(root, nil)
	if selectionErr != nil {
		return nil, selectionErr
	}
	return game.Selection.Profile, nil
}

func (s *Session) loadNativeSave(fileNumber int) error {
	const maxBytes = 64 << 20
	if s.slotEdit != nil {
		return fmt.Errorf("cmvs: finish the pending slot edit before loading")
	}
	if fileNumber < 0 || fileNumber > 999 {
		return fmt.Errorf("cmvs: native save slot outside 0..999")
	}
	raw, err := s.readNativeSlotHeader(fileNumber, maxBytes+1)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return fmt.Errorf("cmvs: slot %d is empty", s.localIndex(fileNumber))
	}
	if len(raw) > maxBytes {
		return fmt.Errorf("cmvs: native save exceeds 64 MiB")
	}
	if s.family == format.SaveFamilyCVNS {
		return s.loadNativeCVNS(fileNumber, raw)
	}
	layout, err := s.nativeSaveLayout()
	if err != nil {
		return err
	}
	file, err := format.DecodeCsv2Save(raw, format.SaveFamilyCMVS)
	if err != nil {
		return err
	}
	saved, err := format.DecodeEngineSnapshotWithLayout(file.Snapshot, layout)
	if err != nil {
		return err
	}
	if saved.Word11144 != 1 {
		return fmt.Errorf("cmvs: unsupported native engine state %d", saved.Word11144)
	}
	callbacks, callbackAuto, err := s.nativeSaveCallbacks(saved.Callbacks)
	if err != nil {
		return err
	}
	for key := range saved.RawObjects {
		if key.Tag != 0x540 && key.Tag != 0x6a0 && key.Tag != 0x8c0 && key.Tag != 0x8c8 && key.Tag != 0x800 && key.Tag != 0x8e8 {
			return fmt.Errorf("cmvs: unsupported native save object record %#x", key.Tag)
		}
	}
	vmSave, err := format.DecodeVmSnapshot(file, nativeScriptPCs)
	if err != nil {
		return err
	}
	state := s.state.Clone()
	if err := vmSave.Variables.ApplyToState(state); err != nil {
		return err
	}
	for i, value := range vmSave.SystemResults {
		if i < 7 {
			if err := state.SetSystemInteger(uint32(i), value); err != nil {
				return err
			}
		} else if err := state.SetSystemFloatBits(uint32(i), value); err != nil {
			return err
		}
	}
	machines, err := s.nativeSaveMachines(vmSave, state)
	if err != nil {
		return err
	}
	active, callers, err := prepareNativeLoadCallback(&machines, int(vmSave.ActiveSlot), callbacks[29])
	if err != nil {
		return err
	}
	buttons, err := s.nativeSaveButtons(saved, layout)
	if err != nil {
		return err
	}
	scene, message, err := s.nativeSaveVisuals(saved)
	if err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if len(saved.Cameras[i]) != 0 {
			scene.Cameras[i], err = restoreNativeCamera(saved.Cameras[i])
			if err != nil {
				return err
			}
		}
	}
	view := camNewDeviceView(0)
	if len(saved.Cameras[2]) != 0 {
		view, err = restoreNativeView(saved.Cameras[2])
		if err != nil {
			return err
		}
	}
	if err := s.nativeSaveEffects(scene, saved.Effects); err != nil {
		return err
	}
	var records []effEffectRecord
	for key, data := range saved.RawObjects {
		if key.Tag == 0x800 {
			if layout == format.SnapshotTextV1SceneLegacy && len(data) == 4 && data[0] == 1 && data[1] == 0 && data[2] >= 0x50 && data[2] <= 0x57 && data[3] == 0 {
				continue
			}
			records = append(records, effEffectRecord{Slot: key.Index, Bytes: data})
		}
	}
	random := effNewRandom(s.randState)
	budget := format.RestorePixels
	effects, err := effLoadEffectPools(records, s.effectImage, random, &budget, false)
	if err != nil {
		return err
	}
	history, err := readNativeHistory(saved.RawObjects[format.RawObjectKey{Tag: 0x540}])
	if err != nil {
		return err
	}
	var thumbnail *format.Image
	if len(file.Auxiliary) != 0 {
		thumbnail, err = decodeSaveThumbnailBMP(file.Auxiliary)
		if err != nil {
			return err
		}
	}
	channels, err := decodeNativeCMVSAudio(saved.SoundChannels)
	if err != nil {
		return err
	}
	audio, err := s.prepareNativeAudio(saved.BGM, channels)
	if err != nil {
		return err
	}
	movies, err := s.restoreNativeSceneMovies(saved, scene, layout)
	if err != nil {
		return err
	}
	sequence, err := restoreNativeSequence(saved.Record6e0)
	if err != nil {
		return err
	}
	if err := s.backupCheckpointBeforeLoad(fileNumber); err != nil {
		return err
	}
	// 原生布局、资源和脚本全部检查完成后再替换活跃 VM 与宿主状态。
	s.stopHostMovie()
	s.stopNativeMovie()
	s.nativeScenes = movies
	s.installNativeAudio(saved.BGM, channels, audio)
	s.state, s.machines = state, machines
	s.machineName = vmSave.ScriptNames
	s.curSlot, s.crossCalls = active, callers
	s.scene, s.message, s.history = scene, message, history
	s.effects, s.randState = effects, random.State
	s.effectView = view
	s.effectSounds = nil
	s.auxiliary = auxTextHost2{}
	s.timers = saved.Timers
	s.flags = messageFlags{}
	s.callbacks, s.cbAutoOn, s.armed = callbacks, callbackAuto, [64]bool{}
	s.buttons, s.seqState = buttons, sequence
	s.dialogPending, s.namePending = nil, nil
	s.popupEnabled, s.secondSaveGroup = saved.Word12092 != 0, true
	s.saveTitleText = string(saved.SaveTitle)
	s.sceneTitle = append([]byte(nil), saved.SceneTitle...)
	s.saveHeaderWords = [3]uint32{binary.LittleEndian.Uint32(raw[528:]), 0, binary.LittleEndian.Uint32(raw[536:])}
	s.saveThumbnail, s.scriptCheckpoint = thumbnail, loadedCheckpoint(raw, file)
	s.captureRequested, s.screenCapture = false, nil
	s.finished, s.quit, s.lastErr = false, false, ""
	s.beatDirty()
	return nil
}

func loadedCheckpoint(raw []byte, save *format.Csv2Save) *scriptCheckpoint {
	header := new([nativeSlotHeaderSize]byte)
	copy(header[:], raw)
	return &scriptCheckpoint{native: &nativeCheckpoint{snapshot: save.Snapshot, script: save.ScriptImage, header: header}}
}

func (s *Session) backupCheckpointBeforeLoad(fileNumber int) error {
	if fileNumber >= 950 || s.scriptCheckpoint == nil || s.scriptCheckpoint.native == nil {
		return nil
	}
	return s.writeNativeCheckpoint(s.localIndex(998), s.scriptCheckpoint.native, s.saveThumbnail)
}

func nativeScriptPCs(code []byte, entry uint32, labels []uint32) ([]uint32, error) {
	instructions, err := vm.DecodeLayout(code, entry, labels)
	if err != nil {
		return nil, err
	}
	pcs := make([]uint32, len(instructions))
	for i, instruction := range instructions {
		pcs[i] = uint32(instruction.Pc)
	}
	return pcs, nil
}

func (s *Session) nativeSaveMachines(saved *format.VmSnapshot, state *vm.State) ([4]*vm.Machine, error) {
	var machines [4]*vm.Machine
	for i, name := range saved.ScriptNames {
		if len(name) == 0 {
			continue
		}
		script := saved.MainScript
		var common *vm.Machine
		if i != 0 {
			common = s.machines[i]
			if common != nil && bytes.Equal(name, s.machineName[i]) {
				script = common.Script()
			} else {
				common = nil
				var err error
				script, err = s.readScriptByName(name)
				if err != nil {
					return machines, err
				}
			}
			if script.Header.DecodedSize+48 != saved.ScriptSizes[i] {
				return machines, fmt.Errorf("cmvs: saved script %q size differs from the installed game", decodeText(name))
			}
		}
		machine := s.newMachineForScript(script)
		machine.State = state
		if common != nil {
			// The save contains only the main image. A loaded common script
			// retains its current mutable data across a native restore.
			machine.Data = append([]byte(nil), common.Data...)
		}
		machines[i] = machine
	}
	active := machines[saved.ActiveSlot]
	if active == nil {
		return machines, fmt.Errorf("cmvs: active native save script is absent")
	}
	if err := active.JumpTo(saved.PC); err != nil {
		return machines, err
	}
	active.RepeatCount = saved.RepeatCount
	stack := make([]vm.StackByte, saved.StackPointer)
	for i := range stack {
		stack[i] = vm.StackByte{V: saved.Stack[i], Known: true}
	}
	active.Stack = vm.RestoreParameterStack(stack, len(saved.Stack))
	frames := make([]int, saved.FrameDepth)
	for i := range frames {
		frames[i] = int(saved.Frames[i+1])
	}
	active.ImportFrames(frames)
	return machines, nil
}

// Callback 29 is entered before the restored PC resumes. Keep its return
// context on the candidate stack so any invalid target leaves the old session intact.
func prepareNativeLoadCallback(machines *[4]*vm.Machine, active int, callback *callbackRec) (int, []int, error) {
	if callback == nil || !callback.enabled {
		return active, nil, nil
	}
	slot := callback.scriptSlot
	if slot < 0 || slot >= len(machines) || machines[slot] == nil || !machines[slot].IsBoundary(callback.target) {
		return active, nil, fmt.Errorf("cmvs: native load callback target is invalid")
	}
	src, dst := machines[active], machines[slot]
	for _, word := range [...]uint32{src.RepeatCount, src.PC, uint32(active)} {
		if err := src.Stack.PushU32(word); err != nil {
			return active, nil, err
		}
	}
	if src != dst {
		dst.Stack = src.Stack
		dst.ImportFrames(src.ExportFrames())
	}
	if err := dst.JumpTo(callback.target); err != nil {
		return active, nil, err
	}
	dst.RepeatCount = 0
	return slot, []int{active}, nil
}

const historyCapacity = 128

func readNativeHistory(data []byte) ([]historyEntry, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if len(data) < 12 || binary.LittleEndian.Uint32(data) != 0xffff0000 || binary.LittleEndian.Uint32(data[4:]) != historyCapacity {
		return nil, fmt.Errorf("cmvs: unsupported native history record")
	}
	count := binary.LittleEndian.Uint32(data[8:])
	if count > historyCapacity {
		return nil, fmt.Errorf("cmvs: native history exceeds 128 entries")
	}
	data = data[12:]
	entries := make([]historyEntry, count)
	for i := range entries {
		for j := range entries[i].strings {
			end := bytes.IndexByte(data, 0)
			if end < 0 || end > 64<<10 || (j != 2 && end >= 32) {
				return nil, fmt.Errorf("cmvs: invalid native history string")
			}
			entries[i].strings[j], data = data[:end], data[end+1:]
		}
		if len(data) < 24 {
			return nil, fmt.Errorf("cmvs: truncated native history values")
		}
		for j := range entries[i].words {
			entries[i].words[j] = binary.LittleEndian.Uint32(data[4*j:])
		}
		data = data[24:]
	}
	if len(data) != 0 {
		return nil, fmt.Errorf("cmvs: extra bytes after native history entries")
	}
	return entries, nil
}
