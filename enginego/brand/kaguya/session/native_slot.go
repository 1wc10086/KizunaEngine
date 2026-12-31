package session

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/vm"
	"kizuna/enginego/core"
)

const (
	quickSlotBase = maxSlots
	autoSlotBase = quickSlotBase + slotsPerPage
	slotLimit = autoSlotBase + slotsPerPage
	nativeSlotLimit = 5 << 20
	restartPointVar = 54
)

func nativeSlotName(index uint32) string {
	switch {
	case index < maxSlots:
		return fmt.Sprintf("save%04d_%02d.dat", index/slotsPerPage+1, index%slotsPerPage+1)
	case index < autoSlotBase:
		return fmt.Sprintf("qsave%02d.dat", index-quickSlotBase+1)
	default:
		return fmt.Sprintf("asave%02d.dat", index-autoSlotBase+1)
	}
}

func (s *Session) nativeSlotPath(index uint32) string {
	return filepath.Join(s.root, "Save", s.nativeName(index))
}

func nativeThumbnailPath(path string) string {
	return strings.TrimSuffix(path, ".dat")+".bmp"
}

func (s *Session) nativeSlotHeader(index uint32) (format.NativeSlotTitle, string, error) {
	file, err := os.Open(s.nativeSlotPath(index))
	if err != nil {
		return format.NativeSlotTitle{}, "", err
	}
	defer file.Close()
	title, err := format.NativeSlotHeader(file)
	if err != nil {
		return title, "", err
	}
	stat, err := file.Stat()
	if err != nil {
		return title, "", err
	}
	return title, stat.ModTime().Format("2006-01-02 15:04"), nil
}

func regularFile(path string) os.FileInfo {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return info
}

func readSlotBytes(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = fmt.Errorf("kaguya: %s exceeds the supported save file size", filepath.Base(path))
	}
	return data, err
}

// 早期 SLOT 也使用两个字符串和 512 个寄存器，但读过标记和全局变量
// 布局不同。只为普通槽选择编解码器，不能连带启用后期 ENV 写入器。
func (s *Session) earlyLinkSlots() bool {
	return s.params != nil && (s.params.Version == "[SCR-PARAMS]v02" || s.params.Version == "[SCR-PARAMS]v03")
}

// These early LINK editions share a five-page save layout. Match the
// installed save-screen resources instead of a single game's gallery count.
func (s *Session) shortCardSlots() bool {
	if !s.earlyLinkSlots() || s.params.Width != 800 || s.vfs == nil {
		return false
	}
	return s.vfs.HasEntry("vrm.arc", "load画面.alp") &&
		s.vfs.HasEntry("vrm.arc", "saveload選択枠.alp") &&
		s.vfs.HasEntry("vrm.arc", "ページ5ボタン1.alp")
}

func isAneDateResetPreserve(p *format.Params) bool {
	if p == nil || p.Version != "[SCR-PARAMS]v03" || len(p.SceneEntries) != 47 || len(p.BmpKey) != 1920000 {
		return false
	}
	n := 0
	for _, g := range p.CgGroups {
		n += len(g.Items)
	}
	return len(p.CgGroups) == 80 && n == 1346
}

func (s *Session) normalSlotLimit() uint32 {
	if s.shortCardSlots() {
		return 30
	}
	return maxSlots
}

func (s *Session) readSlot(index uint32) (*slotState, error) {
	data, err := readSlotBytes(s.nativeSlotPath(index), nativeSlotLimit)
	if err != nil {
		return nil, err
	}
	var native *format.NativeSlot
	switch {
	case s.ver4Save:
		native, err = format.ReadVer4Slot(bytes.NewReader(data))
	case s.shortCardSlots() || s.earlyLinkSlots():
		native, err = format.ReadEarlyVer5Slot(bytes.NewReader(data))
	default:
		native, err = format.ReadNativeSlot(bytes.NewReader(data))
	}
	if err != nil {
		return nil, err
	}
	return s.resumeNativeSlot(native)
}

func (s *Session) encodeNativeSlot(index uint32, saved *slotState) ([]byte, error) {
	if s.current == nil || !s.params.NativeSlots() && !s.earlyLinkSlots() && !s.shortCardSlots() {
		return nil, nil
	}
	title, comment := saved.Title, saved.Text
	switch {
	case index >= s.autoSlotBase():
		title, comment = fmt.Sprintf("オートセーブ%02d", index-s.autoSlotBase()+1), ""
	case index >= quickSlotBase:
		title, comment = fmt.Sprintf("クイックセーブ%02d", index-quickSlotBase+1), ""
	case saved.TitleText != "" && (title == "" || title == s.info.Title):
		title = saved.TitleText
	}
	native := format.NativeSlot{
		NativeSlotTitle: format.NativeSlotTitle{Title: title, Comment: comment},
		FileID: saved.Machine.FileID,
		SaveIndex: -1,
		Commands: saved.Commands,
	}
	copy(native.Vars[:], saved.Machine.Vars)
	restartVar := restartPointVar
	// These Start.exe tables put restart_point immediately after gague_point.
	// Slot 54 holds a route score or badge, even on the first map.
	if s.edition.compactSystemVars() {
		restartVar = 39
	}
	if s.camoUI {
		restartVar = 26 // CAMOCAMO's Start.exe variable table, entry "restart_point".
	}
	// In 5.4–5.6 [SAVE] is the only restart address. The later slot
	// numbers hold live day, affection and route values in those scripts.
	hasRestart := s.params.Version == "[SCR-PARAMS]v05.7" || s.params.Version == "[SCR-PARAMS]v05.8"
	if saved.RouteSaveIndex != nil {
		index := *saved.RouteSaveIndex
		if index >= 0 && int(index) < len(s.current.SaveOffsets) {
			native.SaveIndex = index
			if hasRestart {
				native.Vars[restartVar] = int32(s.current.SaveOffsets[index])
			}
			native.Comment = ""
			return native.MarshalBinary(uint16(rand.Uint32N(0x8000)))
		}
	}
	// The VM PC is past the suspended command, whereas the native [SAVE]
	// entry names the command to restore. Reject an unregistered wait so
	// we never export an unrelated checkpoint.
	for _, in := range s.current.Instructions() {
		if in.Offset+int(in.Len) != saved.Machine.PC {
			continue
		}
		if !((in.Op == 7 && saved.AwaitingText) || (in.Op == 8 && saved.MenuPending) || in.Op == 25) {
			break
		}
		address := uint32(s.current.CodeBase()+in.Offset)
		if s.ver4Save && s.current.Header == "[SCR-Ver4]" {
			native.SaveIndex = int32(address)
			native.Ver4Trail = s.ver4Trail
			return native.MarshalVer4(uint16(rand.Uint32N(0x8000)))
		}
		for i, offset := range s.current.SaveOffsets {
			if offset == address {
				native.SaveIndex = int32(i)
				if hasRestart {
					native.Vars[restartVar] = int32(address)
				}
				if hasRestart && in.Op == 8 && len(in.Body) >= 2 {
					extent := len(in.Body) - 2 - 4*int(in.Body[1]) + 4
					// v5.8 menus reuse the preceding TextCmd when both
					// records refer to the same line.
					menu, ok := vm.DecodeMenu(in.Body)
					if ok && in.Offset >= extent && binary.LittleEndian.Uint32(s.current.Code[in.Offset-extent:]) == uint32(extent)<<16|7 {
						previous := s.current.Code[in.Offset-extent:in.Offset]
						text, ok := vm.DecodeText(previous[4:])
						if ok && text.Command == menu.Command {
							native.Vars[restartVar] -= int32(extent)
						}
					}
				}
				return native.MarshalBinary(uint16(rand.Uint32N(0x8000)))
			}
		}
		break
	}
	return nil, nil
}

func (s *Session) resumeNativeSlot(native *format.NativeSlot) (*slotState, error) {
	script, err := s.loadScript(native.FileID)
	if err != nil {
		return nil, err
	}
	index := int(native.SaveIndex)
	address := uint32(index)
	if script.Header != "[SCR-Ver4]" || !s.ver4Save {
		if index < 0 || index >= len(script.SaveOffsets) {
			return nil, fmt.Errorf("kaguya: [SAVE] index %d does not exist in file %d", index, native.FileID)
		}
		address = script.SaveOffsets[index]
	}
	offset, ok := script.CodeOffset(address)
	if !ok {
		return nil, fmt.Errorf("kaguya: invalid [SAVE] address in file %d", native.FileID)
	}
	saved := &slotState{
		Title: native.Title, TitleText: native.Title,
		Commands: native.Commands, Ver4Trail: native.Ver4Trail, BgmTrack: -1,
		ProgResult: native.Vars[12], ProgramWords: s.programWords,
		Machine: vm.Snapshot{FileID: native.FileID, Vars: native.Vars[:]},
	}
	entries, err := format.ParseLayerEntries(script)
	if err != nil {
		return nil, err
	}
	patterns := newPatternStack()
	patterns.reset(entries)
	for _, in := range script.Instructions() {
		if in.Offset > offset {
			break
		}
		if in.Offset == offset {
			if err := s.restoreNativeCommand(saved, in, patterns); err != nil {
				return nil, err
			}
			saved.Machine.PC = offset+int(in.Len)
			if in.Op == 25 && (s.routeGame || s.camoUI || s.edition != noPicker) {
				value := native.SaveIndex
				saved.RouteSaveIndex = &value
			}
			saved.Patterns = patterns.snapshot()
			return saved, nil
		}
		// Rebuild local presentation without replaying script side effects
		// such as audio cues, media, progress updates or variable writes.
		switch in.Op {
		case 6:
			if script.CompactLayers && len(in.Body) >= 5 {
				patterns.apply(vm.LayerCmd{
					PatternEntry: int32(binary.LittleEndian.Uint32(in.Body)), AuxEntry: -1,
					Flags: in.Body[4], Payload: in.Body[5:],
				})
			} else if len(in.Body) >= 9 {
				patterns.apply(vm.LayerCmd{
					PatternEntry: int32(binary.LittleEndian.Uint32(in.Body)),
					Flags: in.Body[8], Payload: in.Body[9:],
				})
			}
		case 7:
			if command, ok := vm.DecodeText(in.Body); ok {
				patterns.selectEntry(command.PatternEntry)
			}
		case 8:
			if command, ok := vm.DecodeMenu(in.Body); ok {
				patterns.selectEntry(command.PatternEntry)
			}
		case 10:
			if len(in.Body) >= 4 {
				saved.BgmTrack = int32(binary.LittleEndian.Uint32(in.Body))
			}
		}
	}
	return nil, fmt.Errorf("kaguya: [SAVE] address %d is not an instruction boundary", offset)
}

// Follows keep the caller in vars[8:10]. The return address must be just
// after a follow instruction in that file before the VM can switch scripts.
func (s *Session) returnFromFollow() (bool, error) {
	vars := s.machine.Variables()
	fileID, address := vars.Get(8), vars.Get(9)
	if vars.Get(7) != 3 || fileID == s.fileID || address <= 0 {
		return false, nil
	}
	script, err := s.loadScript(fileID)
	if err != nil {
		return false, err
	}
	offset, ok := script.CodeOffset(uint32(address))
	if !ok {
		return false, fmt.Errorf("kaguya: invalid follow return position %d in file %d", address, fileID)
	}
	for _, in := range script.Instructions() {
		end := in.Offset+int(in.Len)
		if end > offset {
			break
		}
		if end == offset && in.Op == 26 {
			if s.machine.EnterFile(fileID, offset) == vm.Fault {
				return false, fmt.Errorf("kaguya: %s", s.machine.FaultMessage())
			}
			vars.Set(7, 0)
			return true, nil
		}
	}
	return false, fmt.Errorf("kaguya: follow return position %d in file %d has no caller", address, fileID)
}

func (s *Session) restoreNativeCommand(saved *slotState, in format.Instruction, patterns *patternStack) error {
	var command vm.TextCmd
	switch in.Op {
	case 7:
		text, ok := vm.DecodeText(in.Body)
		if !ok {
			return fmt.Errorf("kaguya: invalid native dialogue at %d", in.Offset)
		}
		command = text
		saved.AwaitingText = true
	case 8:
		menu, ok := vm.DecodeMenu(in.Body)
		if !ok {
			return fmt.Errorf("kaguya: invalid native choice at %d", in.Offset)
		}
		command = menu.TextCmd
		saved.MenuPending = true
		saved.Machine.MenuPending = true
		saved.Machine.PendingMenu = menu
	case 25:
		if len(in.Body) < 4 {
			return fmt.Errorf("kaguya: invalid native checkpoint at %d", in.Offset)
		}
		return nil
	default:
		return fmt.Errorf("kaguya: unsupported opcode %d at native checkpoint", in.Op)
	}
	// A menu may consist of choices only. The original prologue
	// checkpoint uses -1 for the absent message command.
	patterns.selectEntry(command.PatternEntry)
	if in.Op == 8 && command.Command == -1 {
		return nil
	}
	speaker, text, _, ok := s.messageLine(command.Command)
	if !ok {
		return fmt.Errorf("kaguya: invalid native message command %d", command.Command)
	}
	saved.Speaker, saved.Text = speaker, text
	if s.hasOriginalUI() || s.camoUI {
		saved.BgmTrack = command.MessageResource
		saved.LoopEffects = command.ResourceSlots[:]
	}
	return nil
}

func (s *Session) previewNativeSlot(index uint32) (core.SlotPreview, bool) {
	title, stamp, err := s.nativeSlotHeader(index)
	if err != nil {
		return core.SlotPreview{}, false
	}
	preview := core.SlotPreview{SavedAt: stamp, Summary: title.Comment, Text: title.Comment}
	path := nativeThumbnailPath(s.nativeSlotPath(index))
	if data, err := readSlotBytes(path, 256<<10); err == nil {
		if image, err := format.DecodeSlotThumbnail(data); err == nil {
			preview.Thumb = core.Frame{Width: image.Width, Height: image.Height, Pixels: image.Pix}
		}
	}
	return preview, true
}

func (s *Session) slotFileTime(index uint32) time.Time {
	path := s.nativeSlotPath(index)
	if info := regularFile(path); info != nil {
		return info.ModTime()
	}
	return time.Time{}
}

func (s *Session) nextRotatingSlot(base uint32) uint32 {
	slot := base
	var oldest time.Time
	count := uint32(s.slotsPerPanel())
	if s.shortCardSlots() {
		count = 10
	}
	for index := base; index < base+count; index++ {
		stamp := s.slotFileTime(index)
		if stamp.IsZero() {
			return index
		}
		if oldest.IsZero() || stamp.Before(oldest) {
			slot, oldest = index, stamp
		}
	}
	return slot
}

func (s *Session) latestQuickSlot() (uint32, bool) {
	var slot uint32
	var newest time.Time
	for index := uint32(quickSlotBase); index < s.autoSlotBase(); index++ {
		if stamp := s.slotFileTime(index); stamp.After(newest) {
			slot, newest = index, stamp
		}
	}
	return slot, !newest.IsZero()
}

func (s *Session) writeNativeSlot(index uint32, data []byte) error {
	path := s.nativeSlotPath(index)
	var thumb []byte
	if s.frame != nil && (!(s.camoUI || s.linkPreferences()) || s.camoSettings.Thumbnail) {
		if image := s.frame.Scale(format.SlotThumbnailWidth, format.SlotThumbnailHeight, true); image != nil {
			var err error
			thumb, err = format.EncodeSlotThumbnail(image.Pix)
			if err != nil {
				return err
			}
		}
	}
	if err := writeSaveAtomically(path, data); err != nil {
		return err
	}
	if thumb != nil {
		return writeSaveAtomically(nativeThumbnailPath(path), thumb)
	}
	// Only discard the previous preview once the replacement DAT is safe.
	if (s.camoUI || s.linkPreferences()) && !s.camoSettings.Thumbnail {
		if err := os.Remove(nativeThumbnailPath(path)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
