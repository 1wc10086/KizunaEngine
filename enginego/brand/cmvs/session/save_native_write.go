// 对应 runtime/save.rs：捕获 CMVS 原生快照，构造 CSV2 容器并原子替换槽位。
package session

import (
	"encoding/binary"
	"fmt"
	"kizuna/enginego/brand/cmvs/format"
	"os"
	"path/filepath"
	"time"
)

type nativeCheckpoint struct {
	snapshot, script []byte
	header           *[nativeSlotHeaderSize]byte
	thumbnailEnabled bool
	title            []byte
	words            [3]uint32
}

func (s *Session) captureNativeCheckpoint(pc, repeat uint32) (*nativeCheckpoint, error) {
	var layout format.SnapshotLayout
	if s.family == format.SaveFamilyCMVS {
		var err error
		layout, err = s.nativeSaveLayout()
		if err != nil {
			return nil, err
		}
	}
	if s.machines[0] == nil || s.cur() == nil {
		return nil, fmt.Errorf("cmvs: native snapshot needs a main script")
	}
	m := s.cur()
	out := &format.EngineSnapshot{SaveTitle: []byte(s.saveTitleText), SceneTitle: s.sceneTitle, ActiveSlot: uint32(s.curSlot), PC: pc, RepeatCount: repeat, Timers: s.timers, Word16584: nativeBool(s.secondSaveGroup), Word11144: 1, Word12092: nativeBool(s.popupEnabled), ClearColor: s.scene.ClearColor, DepthClear: nativeBool(s.scene.ClearDepth), Stack: make([]byte, 65536), Objects: make(map[uint8]*format.SavedScene), RawObjects: make(map[format.RawObjectKey][]byte), SoundChannels: s.nativeCMVSAudioRecord(), SoundDevice: []byte{1, 0, 0, 0, 0, 0}}
	variables := format.CaptureLocalVariables(s.state)
	variables.SetBit0()
	out.Variables = *variables
	var script []byte
	for i, vm := range s.machines {
		if vm == nil {
			continue
		}
		size, err := vm.Script().MemoryImageLen(vm.Data)
		if err != nil {
			return nil, err
		}
		out.ScriptNames[i] = s.machineName[i]
		out.ScriptSizes[i] = uint32(size)
		if i == 0 {
			script, err = vm.Script().MemoryImage(vm.Data)
			if err != nil {
				return nil, err
			}
			out.ScriptData = vm.Data
		}
	}
	stack := m.Stack.SnapshotWords()
	frames := m.ExportFrames()
	if len(stack) > len(out.Stack) || len(frames) > 63 {
		return nil, fmt.Errorf("cmvs: native snapshot stack exceeds limit")
	}
	out.StackPointer = uint32(len(stack))
	out.FrameDepth = uint32(len(frames))
	for i, b := range stack {
		out.Stack[i] = b.V
	}
	for i, f := range frames {
		out.Frames[i+1] = uint32(f)
	}
	for i := 0; i < 7; i++ {
		out.SystemResults[i], _ = s.state.GetSystemInteger(uint32(i))
	}
	for i := 0; i < 4; i++ {
		out.SystemResults[i+7], _ = s.state.GetSystemFloatBits(uint32(i + 7))
	}
	out.Callbacks = make([]byte, 1796)
	binary.LittleEndian.PutUint32(out.Callbacks, nativeBool(s.cbAutoOn))
	for i, cb := range s.callbacks {
		raw := out.Callbacks[4+i*28:]
		binary.LittleEndian.PutUint32(raw[8:], ^uint32(0))
		if cb != nil && cb.enabled {
			copy(raw, nativeWords(0, uint32(cb.scriptSlot), cb.target, cb.params[2], cb.params[1], cb.params[0], uint32(cb.tick)))
		}
	}
	savedHistory := s.history[:min(len(s.history), 32)]
	history := nativeWords(0xffff0000, historyCapacity, uint32(len(savedHistory)))
	for _, entry := range savedHistory {
		for _, str := range entry.strings {
			history = append(history, str...)
			history = append(history, 0)
		}
		history = append(history, nativeWords(entry.words[:]...)...)
	}
	if s.family == format.SaveFamilyCVNS {
		snapshot, err := s.encodeCVNSCheckpoint(out, history)
		if err != nil {
			return nil, err
		}
		return &nativeCheckpoint{snapshot: snapshot, script: script, title: append([]byte(nil), out.SaveTitle...), words: s.saveHeaderWords, thumbnailEnabled: s.hasThumbnailConfig()}, nil
	}
	for i, o := range s.scene.Objects {
		out.Objects[i] = savedNativeScene(o)
	}
	for i, t := range s.message.Texts {
		out.Texts[i] = savedNativeText(t)
	}
	for i, w := range s.message.Windows {
		if w == nil {
			continue
		}
		var size [2]uint32
		if w.TextIndex >= 0 && w.TextIndex < len(s.message.Texts) {
			if t := s.message.Texts[w.TextIndex]; t != nil {
				size = [2]uint32{uint32(t.LogicalSize[0]), uint32(t.LogicalSize[1])}
			}
		}
		out.Windows[i] = savedNativeWindow(w, size)
	}
	out.RawObjects[format.RawObjectKey{Tag: 0x540}] = history
	legacy := layout == format.SnapshotTextV1SceneLegacy
	if s.effects != nil {
		records, err := s.effects.savedEffectPools(legacy)
		if err != nil {
			return nil, err
		}
		for _, r := range records {
			out.RawObjects[format.RawObjectKey{Tag: 0x800, Index: r.Slot}] = r.Bytes
		}
	}
	if !layout.OldTables() {
		out.Record6e0 = s.seqState.nativeRecord()
	} else if s.seqState != nil && len(s.seqState.entries) != 0 {
		return nil, fmt.Errorf("cmvs: sequence has no v1 save representation")
	}
	version := uint16(3)
	if legacy {
		version = 1
	} else if layout == format.SnapshotTextV1SceneV1 {
		version = 2
	}
	out.Cameras[0] = nativeCameraRecord(s.scene.Cameras[0], version)
	out.Cameras[2] = nativeViewRecord(s.effectView, legacy)
	if !legacy {
		out.Cameras[1] = nativeCameraRecord(s.scene.Cameras[1], version)
		out.Cameras[3] = nativeViewRecord(camNewDeviceView(1), false)
	}
	for i, m := range s.nativeScenes {
		if m == nil {
			continue
		}
		raw, err := m.saveRecord(i, layout)
		if err != nil {
			return nil, err
		}
		out.RawObjects[format.RawObjectKey{Tag: 0x8e8, Index: uint16(i)}] = raw
	}
	out.BGM = s.bgmNames
	if len(out.BGM[0]) == 0 {
		out.BGM[0] = []byte(encodeText(s.bgmName))
	}
	out.Effects = savedNativeSceneEffects(s.scene)
	for key, body := range s.savedNativeButtons(layout) {
		out.RawObjects[key] = body
	}
	snapshot, err := out.EncodeWithLayout(layout)
	if err != nil {
		return nil, err
	}
	return &nativeCheckpoint{snapshot: snapshot, script: script, title: append([]byte(nil), out.SaveTitle...), words: s.saveHeaderWords, thumbnailEnabled: s.hasThumbnailConfig()}, nil
}

func savedNativeSceneEffects(sc *sceneState) [4][]byte {
	var out [4][]byte
	if q := sc.Quake; q != nil {
		phase := uint32(0)
		if q.Mode&0xf00 == 0x100 {
			phase = q.Steps & 1
		}
		base := nativeWords(q.Mode, uint32(q.Amplitude), q.Period, q.Count)
		out[0] = append(append([]byte(nil), base...), base...)
		out[0] = append(out[0], nativeWords(phase, nativeBool(q.Paused), q.Elapsed, q.Steps, uint32(q.Offset[0]), uint32(q.Offset[1]))...)
	}
	if f := sc.Fade; f != nil {
		out[1] = nativeWords(f.Direction, f.Color, f.Duration, uint32(f.Order), nativeBool(f.Finished), f.Direction, f.Color, uint32(f.Order), f.Duration, f.Elapsed)
	}
	if m := sc.Mask; m != nil && len(m.Name) != 0 {
		head := nativeWords(uint32(m.Slot), m.Ramp+m.Width, m.Width, nativeBool(m.Put))
		head = append(head, m.Name...)
		head = append(head, 0)
		object := make([]byte, 0x428)
		copy(object, nativeWords(nativeBool(m.Put), uint32(m.Slot), m.Ramp, m.Width))
		binary.LittleEndian.PutUint32(object[1056:], m.Elapsed)
		out[2] = append(head, object...)
	}
	if t := sc.Strip; t != nil {
		out[3] = nativeWords(t.Mode, t.Color, t.Size, t.Duration, t.Layer, nativeBool(t.Finished), t.Mode, t.Color, t.Size, t.Layer, t.Screen[0], t.Screen[1], t.Duration, t.Elapsed)
	}
	return out
}

func (s *Session) savedNativeButtons(layout format.SnapshotLayout) map[format.RawObjectKey][]byte {
	out := make(map[format.RawObjectKey][]byte)
	if s.buttons == nil {
		return out
	}
	encode := func(body []byte, buttons []buttonRec, list bool) []byte {
		body = append(body, nativeWords(uint32(len(buttons)))...)
		for _, b := range buttons {
			body = append(body, nativeWords(nativeBool(b.Enabled))...)
			if list {
				body = append(body, nativeWords(0)...)
			}
			body = append(body, nativeWords(b.ID)...)
			for _, v := range b.Rect {
				body = append(body, nativeWords(uint32(v))...)
			}
			for _, v := range b.Links {
				body = append(body, nativeWords(uint32(v))...)
			}
			for _, img := range b.Images {
				body = append(body, nativeWords(uint32(img.Child))...)
				for _, v := range img.Crop {
					body = binary.LittleEndian.AppendUint16(body, uint16(v))
				}
				for _, v := range img.Origin {
					body = binary.LittleEndian.AppendUint16(body, uint16(v))
				}
			}
		}
		return body
	}
	for i, g := range s.buttons.Groups {
		if g == nil {
			continue
		}
		header := nativeWords(0x20000, uint32(s.screenW), uint32(s.screenH), 1)
		if layout.OldTables() {
			header = nativeWords(0x10000, 1)
		}
		out[format.RawObjectKey{Tag: 0x8c0, Index: uint16(i)}] = encode(header, g.Buttons, false)
	}
	for i, g := range s.buttons.Lists {
		if g == nil {
			continue
		}
		header := nativeWords(0x20000, uint32(s.screenW), uint32(s.screenH), nativeBool(g.Active), nativeBool(g.DisableNav), nativeBool(g.KeepInput))
		for _, v := range g.HitArea {
			header = append(header, nativeWords(uint32(v))...)
		}
		out[format.RawObjectKey{Tag: 0x8c8, Index: uint16(i)}] = encode(header, g.Buttons, true)
	}
	return out
}

func nativeThumbnailBMP(img *format.Image) []byte {
	if img == nil || img.W <= 0 || img.H <= 0 {
		return nil
	}
	stride := (3*img.W + 3) &^ 3
	out := make([]byte, 54+stride*img.H)
	copy(out, []byte("BM"))
	binary.LittleEndian.PutUint32(out[2:], uint32(len(out)))
	binary.LittleEndian.PutUint32(out[10:], 54)
	binary.LittleEndian.PutUint32(out[14:], 40)
	binary.LittleEndian.PutUint32(out[18:], uint32(img.W))
	binary.LittleEndian.PutUint32(out[22:], uint32(img.H))
	binary.LittleEndian.PutUint16(out[26:], 1)
	binary.LittleEndian.PutUint16(out[28:], 24)
	binary.LittleEndian.PutUint32(out[34:], uint32(stride*img.H))
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			src := 4 * (y*img.W + x)
			dst := 54 + (img.H-y-1)*stride + 3*x
			out[dst], out[dst+1], out[dst+2] = img.RGBA[src+2], img.RGBA[src+1], img.RGBA[src]
		}
	}
	return out
}

func replaceNativeSave(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".cmvs-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s *Session) writeNativeCheckpoint(slot int, cp *nativeCheckpoint, thumbnail *format.Image) error {
	if s.slotEdit != nil {
		return fmt.Errorf("cmvs: finish the pending slot edit before saving")
	}
	var header [nativeSlotHeaderSize]byte
	now := formatLabelTime(time.Now())
	if cp.header != nil {
		header = *cp.header
		// Loading preserves the captured label and header words for future
		// in-game saves. Native writes refresh only the date digits.
		for _, i := range [...]int{0, 1, 2, 3, 5, 6, 8, 9, 11, 12, 14, 15, 17, 18} {
			header[16+i] = now[i]
		}
	} else {
		copy(header[:], "CSV2")
		binary.LittleEndian.PutUint32(header[4:], nativeSlotHeaderSize)
		binary.LittleEndian.PutUint32(header[8:], 0x10000)
		version := uint16(4)
		if s.family == format.SaveFamilyCVNS {
			copy(header[:], "CSP1")
			binary.LittleEndian.PutUint32(header[8:], 0)
			version = 3
		}
		label := append([]byte(now), cp.title...)
		if len(label) >= 256 {
			return fmt.Errorf("cmvs: native save label exceeds 255 bytes")
		}
		copy(header[16:], label)
		copy(header[528:], nativeWords(cp.words[:]...))
		binary.LittleEndian.PutUint16(header[544:], version)
		if cp.thumbnailEnabled {
			binary.LittleEndian.PutUint16(header[548:], 1)
		}
	}
	var aux []byte
	if binary.LittleEndian.Uint16(header[548:]) != 0 {
		aux = nativeThumbnailBMP(thumbnail)
	}
	file, err := format.EncodeCsv2Save(s.family, header[:], cp.snapshot, aux, cp.script)
	if err != nil {
		return err
	}
	slot = int(format.SaveSlotFileNumber(s.family, uint16(slot)))
	dir := s.saveDirPath()
	path := filepath.Join(dir, fmt.Sprintf("save%03d.dat", slot))
	if slot < 950 {
		old, err := s.readNativeSlotHeader(slot, (64<<20)+1)
		if err != nil {
			return err
		}
		if len(old) > 64<<20 {
			return fmt.Errorf("cmvs: previous slot exceeds native save size limit")
		}
		if len(old) > 0 {
			if err := replaceNativeSave(filepath.Join(dir, "save999.dat"), old); err != nil {
				return err
			}
		}
	}
	if err := s.writeSystemSave(); err != nil {
		return err
	}
	return replaceNativeSave(path, file)
}
