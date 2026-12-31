package session

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/draw"

	"kizuna/enginego/brand/dxlib/persist"
	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/script"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

const numberedSlots = 100

type saveState struct {
	global    *persist.NativeGlobal
	cgIndex   map[string]int
	slots     [numberedSlots + 1]bool
	thumbs    [numberedSlots + 1]*image.RGBA
	captions  [numberedSlots + 1]string
	data      string
	quickSlot int
	dirty     bool
}

func (s *Session) openSaves() error {
	s.saves = saveState{global: &persist.NativeGlobal{}, data: foldedDirectory(s.gameDir, "save"), quickSlot: 0x5b}
	if s.saves.data == "" {
		s.saves.data = filepath.Join(s.gameDir, "save")
	}
	s.setDefaultSettings()
	global, err := persist.LoadGlobal(s.globalPath())
	if isNotExist(err) {
		// The bit banks start empty, while the options must be seeded before
		// any progress can cause the first write of save00.sav.
		s.storeOptions(&s.saves.global.Options)
		return nil
	}
	if err != nil {
		return fmt.Errorf("dxlib: read native global progress: %w", err)
	}
	s.saves.global = global
	s.applyOptions(&global.Options)
	return nil
}

func foldedDirectory(root, name string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, ent := range entries {
		if ent.IsDir() && strings.EqualFold(ent.Name(), name) {
			return filepath.Join(root, ent.Name())
		}
	}
	return ""
}

func isNotExist(err error) bool { return errors.Is(err, os.ErrNotExist) }

func (s *Session) globalPath() string { return s.saveFile("save00.sav") }

func (s *Session) saveFile(name string) string {
	if path := foldedGameFile(s.saves.data, name); path != "" {
		return path
	}
	return filepath.Join(s.saves.data, name)
}

func (s *Session) flushSaves() error {
	if s.saves.global == nil || s.saves.data == "" || !s.saves.dirty {
		// Opening a game must never rewrite the original save00.sav. Only a
		// progress/settings mutation marks the record dirty.
		return nil
	}
	// The native record is fixed-size and CRC-protected. Atomic replacement
	// avoids leaving the other engine a half-written progress file.
	if err := persist.SaveGlobal(s.globalPath(), s.saves.global); err != nil {
		return err
	}
	s.saves.dirty = false
	return nil
}

// markRead sets the line's bit in the native read bank. The bank index is
// record read base + source line, the addressing the original save uses.
func (s *Session) markRead(key lineKey) bool {
	if s.pack == nil {
		return false
	}
	base, ok := s.pack.ReadBase(key.file)
	if !ok || s.saves.global == nil {
		return false
	}
	if persist.SetBit(s.saves.global.Read[:], base+int(key.line)) {
		s.saves.dirty = true
		return true
	}
	return false
}

func (s *Session) wasRead(key lineKey) bool {
	if s.pack == nil {
		return false
	}
	base, ok := s.pack.ReadBase(key.file)
	return ok && s.saves.global != nil && persist.HasBit(s.saves.global.Read[:], base+int(key.line))
}

func (s *Session) markImage(name string) {
	if id, ok := s.saves.cgIndex[strings.ToUpper(strings.TrimPrefix(name, "#"))]; ok {
		if persist.SetBit(s.saves.global.CG[:], id) {
			s.saves.dirty = true
		}
	}
}

func (s *Session) markSceneUnlock(index int) {
	if index >= 0 && index < len(s.saves.global.Scene)*8 && persist.SetBit(s.saves.global.Scene[:], index) {
		s.saves.dirty = true
	}
}

func (s *Session) SceneUnlocked(index int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sceneUnlocked(index)
}

func (s *Session) sceneUnlocked(index int) bool {
	return s.saves.global != nil && persist.HasBit(s.saves.global.Scene[:], index)
}

func (s *Session) CgUnlockedByName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cgUnlocked(name)
}

func (s *Session) assetNames() {
	s.saves.cgIndex = make(map[string]int)
	v, ok := s.views[1]
	if !ok {
		return
	}
	for _, page := range v.Pages {
		for _, item := range page.Items {
			for _, name := range item.Images {
				name = strings.ToUpper(strings.TrimPrefix(name, "#"))
				if _, seen := s.saves.cgIndex[name]; !seen {
					s.saves.cgIndex[name] = len(s.saves.cgIndex)
				}
			}
		}
	}
}

func (s *Session) slotPath(slot int) (string, error) {
	if slot < 1 || slot > numberedSlots {
		return "", fmt.Errorf("dxlib: unsupported numbered save slot %d", slot)
	}
	return s.saveFile(fmt.Sprintf("save%02d.sav", slot)), nil
}

func (s *Session) slotPreview(slot int) (*image.RGBA, bool) {
	if slot < 1 || slot > numberedSlots || s.saves.thumbs[slot] == nil {
		return nil, false
	}
	return s.saves.thumbs[slot], true
}

func (s *Session) storeSlot(slot int, title string) error {
	path, err := s.slotPath(slot)
	if err != nil {
		return err
	}
	if !s.canSave() {
		return fmt.Errorf("dxlib: no scenario at a saveable dialogue position")
	}
	// The preview is the *composed* frame: captureThumbnail rasterises the
	// visible frame (message window, strip, choices) and reads through
	// frameLocked, so nothing has to be invalidated here. The snapshot
	// carries the same line the preview shows.
	cp := s.snapshot()
	preview, err := s.captureThumbnail()
	if err != nil {
		return err
	}
	if title == "" {
		title = s.sceneTitle
	}
	native := &persist.NativeSlot{
		Caption: time.Now().Format("2006/01/02 15:04:05") + "\n" + title,
		Script:  cp.VM.FileName, Background: cp.Visual.background, Viewport: cp.Visual.viewport, Mask: cp.Visual.mask,
		Speaker: cp.Message.speaker, Voice: cp.Message.voice, LoopSound: s.mix.playing[channelLoopSE],
		Backlog: s.joinBacklog(), Preview: preview, Overlays: cp.Visual.overlay,
	}
	copy(native.Standing[:], cp.Visual.standing)
	copy(native.Names[:], s.names[:])
	native.SetRuntimeInt(persist.RuntimePermission, int32(s.panel.permission))
	native.SetRuntimeInt(persist.RuntimeGameMode, 1)
	native.SetRuntimeInt(persist.RuntimeOverlayMode, int32(s.panel.overlayMode))
	native.SetRuntimeInt(persist.RuntimeDepth, int32(len(cp.VM.Calls)))
	native.SetRuntimeInt(persist.RuntimeBlockDepth, int32(len(cp.VM.Blocks)))
	native.SetRuntimeInt(persist.RuntimePC, int32(cp.VM.PC))
	native.SetRuntimeInt(persist.RuntimeTextMode, int32(s.cfg.TextMode))
	native.SetRuntimeInt(persist.RuntimeNameVisible, boolInt(cp.Message.speaker != ""))
	native.SetRuntimeInt(persist.RuntimeStep, 1)
	native.SetRuntimeInt(persist.RuntimeMessageWait, 1)
	native.SetRuntimeInt(persist.RuntimeStanding, int32(len(cp.Visual.standing)))
	music, _ := strconv.Atoi(strings.TrimPrefix(cp.BGM, "M"))
	native.SetRuntimeInt(persist.RuntimeMusic, int32(music))
	copy(native.Calls[:], cp.VM.Calls)
	for i, pc := range cp.VM.ReturnPCs {
		native.ReturnPCs[i] = int32(pc)
		if i+1 < len(native.Calls) && i < len(cp.VM.ReturnBlocks) {
			native.SetRuntimeInt(persist.RuntimeReturnDepth+4*(i+1), int32(len(cp.VM.ReturnBlocks[i])))
		}
	}
	for i, pc := range cp.VM.Blocks {
		if i+1 < 10 && pc >= 0 {
			native.SetRuntimeInt(persist.RuntimeChoiceEnds+4*(i+1), int32(pc))
		}
	}
	encodeNativeVariables(&native.Variables, cp.VM.Variables)
	if err := persist.SaveSlot(path, native, s.cfg.Slots.Capture); err != nil {
		return err
	}
	s.rememberSlot(slot, native)
	return s.flushSaves()
}

func boolInt(v bool) int32 {
	if v {
		return 1
	}
	return 0
}

// captureThumbnail rasterises the *visible* frame, not just its scene: the
// native slot capture is the player's screen (message window, quick strip,
// choices, fade) scaled to the slot card. The old code rastered layoutScene,
// which is the layer stack alone, so the preview card was always the
// background without the dialogue.
func (s *Session) captureThumbnail() (*image.RGBA, error) {
	f, err := s.frameLocked()
	if err != nil {
		return nil, err
	}
	out, err := s.gfx.Raster(f.Scene)
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rectangle{Max: s.cfg.Slots.Capture})
	draw.NearestNeighbor.Scale(dst, dst.Rect, out, out.Bounds(), draw.Src, nil)
	return dst, nil
}

func (s *Session) forgetSlot(slot int) {
	s.saves.slots[slot], s.saves.thumbs[slot], s.saves.captions[slot] = false, nil, ""
	if s.gfx != nil {
		s.gfx.Forget(fmt.Sprintf("@slot/%d", slot))
	}
}

func (s *Session) rememberSlot(slot int, native *persist.NativeSlot) {
	s.forgetSlot(slot)
	s.saves.slots[slot], s.saves.thumbs[slot], s.saves.captions[slot] = true, native.Preview, native.Caption
}

func (s *Session) deleteSlotLocked(slot int) error {
	path, err := s.slotPath(slot)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !isNotExist(err) {
		return err
	}
	s.forgetSlot(slot)
	s.dirty()
	return nil
}

func (s *Session) loadSlotLocked(slot int) error {
	path, err := s.slotPath(slot)
	if err != nil {
		return err
	}
	native, err := persist.LoadSlot(path, s.cfg.Slots.Capture)
	if err != nil {
		return err
	}
	if err := s.restoreNativeSlot(native); err != nil {
		return err
	}
	s.rememberSlot(slot, native)
	return nil
}

func (s *Session) restoreNativeSlot(native *persist.NativeSlot) error {
	depth := int(native.RuntimeInt(persist.RuntimeDepth))
	blocks := int(native.RuntimeInt(persist.RuntimeBlockDepth))
	standing := int(native.RuntimeInt(persist.RuntimeStanding))
	if depth < 0 || depth > len(native.Calls) || blocks < 0 || blocks >= 10 || standing < 0 || standing > len(native.Standing) {
		return fmt.Errorf("dxlib: invalid native call, selection or standing depth")
	}
	vm := script.State{
		FileName: native.Script, PC: int(native.RuntimeInt(persist.RuntimePC)),
		Depth: int32(depth), BlockDepth: int32(blocks), Variables: decodeNativeVariables(&native.Variables),
		Calls: native.Calls[:depth], ReturnPCs: make([]int, depth), Blocks: make([]int, blocks),
		ReturnBlocks: make([][]int, depth),
	}
	for i := range vm.Blocks {
		pc := int(native.RuntimeInt(persist.RuntimeChoiceEnds + 4*(i+1)))
		vm.Blocks[i] = -1
		if pc > 0 {
			vm.Blocks[i] = pc
		}
	}
	for i := range vm.Calls {
		vm.ReturnPCs[i] = int(native.ReturnPCs[i])
		n := min(blocks, max(0, int(native.RuntimeInt(persist.RuntimeReturnDepth+4*(i+1)))))
		vm.ReturnBlocks[i] = vm.Blocks[:n]
	}

	visual := visualState{background: native.Background, viewport: native.Viewport, mask: native.Mask,
		standing: append([]string(nil), native.Standing[:standing]...), overlay: native.Overlays}
	// Validate the candidate state before replacing the scenario or stopping
	// its audio. A damaged slot leaves the current game in the same place.
	oldVisual := s.visual
	s.visual = visual
	_, err := s.layoutScene()
	s.visual = oldVisual
	if err != nil {
		return err
	}
	bgm := ""
	if id := native.RuntimeInt(persist.RuntimeMusic); id > 0 {
		bgm = fmt.Sprintf("M%02d", id)
		if _, err := s.mix.materialize(resource.Music, bgm); err != nil {
			return err
		}
	}
	loop := native.LoopSound
	if loop != "" && loop != "-" && !strings.EqualFold(loop, "OFF") {
		if _, err := s.mix.materialize(resource.Sound, loop); err != nil {
			return err
		}
	}
	if err := s.vm.Restore(vm); err != nil {
		return err
	}

	s.clearScenario()
	s.visual = visual
	s.panel.permission = byte(native.RuntimeInt(persist.RuntimePermission))
	s.panel.overlayMode = byte(native.RuntimeInt(persist.RuntimeOverlayMode))
	for i := range s.names {
		if native.Names[i] != "" {
			s.names[i] = native.Names[i]
		}
	}
	s.speaker = native.Speaker
	_, s.sceneTitle, _ = strings.Cut(native.Caption, "\n")
	s.showWindow = true
	for _, line := range strings.Split(native.Backlog, "\n") {
		if line != "" {
			s.history = append(s.history, historyEntry{line: line})
		}
	}
	if len(s.history) > historyLimit {
		s.history = s.history[len(s.history)-historyLimit:]
	}
	s.historyAt = len(s.history) - 1
	if s.historyAt >= 0 {
		text := s.history[s.historyAt].line
		text = strings.TrimPrefix(text, native.Speaker+"：")
		n := stage.Glyphs(text)
		s.message = message{speaker: native.Speaker, text: text, shown: n, total: n, next: s.clock.now, voice: native.Voice}
		s.step = core.StepAwaitInput
	}
	s.mix.stopAll()
	s.mix.lastVoice = native.Voice
	if err := s.mix.play(resource.Music, bgm, channelBGM, true, s.clock.now); err != nil {
		return err
	}
	if err := s.mix.play(resource.Sound, loop, channelLoopSE, true, s.clock.now); err != nil {
		return err
	}
	if s.historyAt >= 0 {
		s.history[s.historyAt].voice = native.Voice
		s.history[s.historyAt].note = s.snapshot()
	}
	return nil
}

func (s *Session) openSlots(save bool) {
	// The native save/load screens are modal: opening one while another panel
	// is up closes it first (the quick strip is covered by the new screen).
	if s.panel.kind != panelNone {
		s.closePanel()
	}
	s.setPanel(panelSlots)
	s.step = core.StepAwaitSelect
	s.panel.saveMode = save
	s.panel.page, s.panel.slot = 0, -1
	s.refreshSlots()
}

func (s *Session) refreshSlots() {
	for slot := 1; slot <= numberedSlots; slot++ {
		path, _ := s.slotPath(slot)
		native, err := persist.LoadSlot(path, s.cfg.Slots.Capture)
		if err != nil {
			s.forgetSlot(slot)
			continue
		}
		s.rememberSlot(slot, native)
	}
}

func (s *Session) clickSlots(at image.Point) error {
	layout := s.cfg.Slots
	// The two stacked buttons are 削除する (top) and 戻る/閉じる (bottom).
	// Close is checked first because a stale cursor could otherwise make the
	// delete path run on a slot that is not selected.
	if at.In(layout.Close) {
		s.closePanel()
		return nil
	}
	if at.In(layout.Delete) {
		if s.panel.slot > 0 && s.saves.slots[s.panel.slot] {
			s.confirm(confirmDelete, "セーブデータを削除しますか？")
		}
		return nil
	}
	for i := 0; i < 10; i++ {
		if at.In(layout.Page(i)) {
			s.goSlotPage(i)
			return nil
		}
		if !at.In(layout.Card(i)) {
			continue
		}
		slot := s.panel.page*10 + i + 1
		s.panel.slot = slot
		if s.panel.saveMode && s.canSave() {
			prompt := "セーブしますか？"
			if s.saves.slots[slot] {
				prompt = "上書きしますか？"
			}
			s.confirm(confirmSave, prompt)
		} else if !s.panel.saveMode && s.saves.slots[slot] {
			s.confirm(confirmLoad, "ロードしますか？")
		}
		return nil
	}
	return nil
}

func (s *Session) goSlotPage(page int) {
	s.panel.page = min(9, max(0, page))
	s.panel.slot = -1
	s.dirty()
}

func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.storeSlot(int(slot), title)
}

func (s *Session) saveSlotLocked(slot uint32, title string) error {
	if err := s.storeSlot(int(slot), title); err != nil {
		return err
	}
	if s.panel.kind == panelSlots {
		s.closePanel()
	}
	return nil
}

func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm != nil {
		s.refreshSlots()
	}
	out := make([]core.Slot, numberedSlots)
	for i := range out {
		slot := i + 1
		date, title, _ := strings.Cut(s.saves.captions[slot], "\n")
		if title == "" {
			title = slotLabel(i)
		}
		out[i] = core.Slot{Index: uint32(slot), Exists: s.saves.slots[slot], Title: title, SavedAt: date}
	}
	return out
}

func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	preview, ok := s.slotPreview(int(slot))
	if !ok {
		return core.SlotPreview{}, false
	}
	when, title, _ := strings.Cut(s.saves.captions[slot], "\n")
	frame := core.Frame{Width: preview.Bounds().Dx(), Height: preview.Bounds().Dy(), Pixels: append([]byte(nil), preview.Pix...)}
	return core.SlotPreview{Thumb: frame, SavedAt: when, Summary: title}, true
}

func (s *Session) canSave() bool {
	step := s.step
	if s.panel.kind != panelNone {
		step = s.panel.resume
	}
	return s.vm != nil && s.replay == nil && s.panel.permission == 0 && step == core.StepAwaitInput
}

func (s *Session) paintSlots(f *layers.Frame) {
	base, hover := "SYS_SV1", "SYS_SV2"
	if !s.panel.saveMode {
		base, hover = "SYS_LD1", "SYS_LD2"
	}
	f.Scene.Background(base)
	for i := 0; i < 10; i++ {
		slot := s.panel.page*10 + i + 1
		box, page := s.cfg.Slots.Card(i), s.cfg.Slots.Page(i)
		// The page tab highlight (SYS_SV2/LD2 is the same sheet with the
		// selected tab redrawn) rides over the tab rect.
		if s.cursor.In(page) || i == s.panel.page {
			f.Add(layers.Piece(hover, page, page.Min.X, page.Min.Y))
		}
		// Card art first, thumbnail second: SYS_SV3 is the empty 200x80 card
		// and SYS_SV4 the highlighted one (both fully opaque). Drawing the
		// card *under* the capture keeps a 2px lighter frame visible around the
		// screenshot, which is how the native sheet reads; the old order
		// skipped the card whenever a preview existed, so filled slots lost
		// their frame entirely.
		card := "SYS_SV3"
		if _, ok := s.slotPreview(slot); ok && (s.cursor.In(box) || slot == s.panel.slot) {
			card = "SYS_SV4"
		}
		if _, ok := s.assetDimensions(card); ok {
			f.Add(layers.Sprite(card, box.Min.X, box.Min.Y))
		}
		if _, ok := s.slotPreview(slot); ok {
			// The stored capture is 200x113 (_CONFIG 0x5e0) and the card is
			// 200x80 (0x5c0); the native blit scales them together, so the
			// layer carries the card's inner size rather than the capture's.
			l := layers.Sprite(fmt.Sprintf("@slot/%d", slot), box.Min.X+2, box.Min.Y+2)
			l.W, l.H = box.Dx()-4, box.Dy()-4
			f.Add(l)
		}
		at := box.Min.Add(s.cfg.Slots.TextInset)
		date, title, _ := strings.Cut(s.saves.captions[slot], "\n")
		// Caption over the screenshot: a 1px dark shadow keeps the white text
		// readable on a bright frame (the card art has no text strip).
		shadow := at.Add(image.Pt(1, 1))
		stage.AddText(f, date, shadow, s.cfg.FontSize, 0xff000000)
		stage.AddText(f, title, shadow.Add(image.Pt(0, s.cfg.FontSize+4)), s.cfg.FontSize, 0xff000000)
		stage.AddText(f, date, at, s.cfg.FontSize, 0xffffffff)
		stage.AddText(f, title, at.Add(image.Pt(0, s.cfg.FontSize+4)), s.cfg.FontSize, 0xffffffff)
	}
	for _, box := range []image.Rectangle{s.cfg.Slots.Close, s.cfg.Slots.Delete} {
		if s.cursor.In(box) {
			f.Add(layers.Piece(hover, box, box.Min.X, box.Min.Y))
		}
	}
}

func (s *Session) slotImage(name string) (image.Image, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(name, "@slot/"))
	if preview, ok := s.slotPreview(n); err == nil && ok {
		return preview, nil
	}
	return nil, fmt.Errorf("dxlib: invalid slot image %q", name)
}
