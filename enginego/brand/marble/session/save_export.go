package session

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/marble/persist"
	"kizuna/enginego/brand/marble/script"
)

func (s *Session) nativeExportEnabled() bool {
	switch s.packs.ScriptEdition() {
	case "val_g", "executive", "elf_twin_p", "bikyaku":
		return true
	}
	return false
}

func (s *Session) nativeExportDirectory(subdir string) (string, error) {
	root, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return "", err
	}
	out := filepath.Join(root, ".kizuna", "marble", "native", subdir)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(out)
	if err != nil {
		return "", err
	}
	if resolved != out {
		return "", fmt.Errorf("marble: native export directory %s resolves outside its storage location", out)
	}
	return out, nil
}

// Each export replaces one complete file. A second session saving the same
// game cannot truncate the temporary file belonging to a different writer.
func publishNativeSave(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".marble-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func nativeSetBit(bank []byte, bit int, on bool) {
	if bit < 0 || bit/8 >= len(bank) {
		return
	}
	mask := byte(1 << uint(bit%8))
	if on {
		bank[bit/8] |= mask
	} else {
		bank[bit/8] &^= mask
	}
}

func (s *Session) nativeProgressSnapshot() persist.NativeProgress {
	progress := s.native
	for key, flag := range s.global.Flags {
		if index, ok := nativeRegister(key, 'E'); ok {
			nativeSetBit(progress.Flags[:], index, flag.Int != 0)
		}
	}
	for _, entry := range galleryViewedEntries(s.galleries) {
		if s.unlocked(entry.Name) {
			nativeSetBit(progress.Viewed[:], entry.Bit, true)
		}
	}
	for mark, read := range s.global.Read {
		if id, err := strconv.Atoi(mark); err == nil && read {
			nativeSetBit(progress.Read[:], id, true)
		}
	}
	return progress
}

func (s *Session) saveNativeProgress() error {
	if !s.nativeExportEnabled() {
		return nil
	}
	dir, err := s.nativeExportDirectory("")
	if err != nil {
		return err
	}
	if err := publishNativeSave(filepath.Join(dir, "save0.dat"), persist.EncodeNativeProgress(s.nativeProgressSnapshot())); err != nil {
		return err
	}
	if s.nativeKaiso != (persist.NativeKaiso{}) {
		return publishNativeSave(filepath.Join(dir, "kaiso.dat"), persist.EncodeKaiso(s.nativeKaiso))
	}
	return nil
}

func nativeRegister(key string, bank byte) (int, bool) {
	if len(key) < 2 || key[0] != bank {
		return 0, false
	}
	index, err := strconv.Atoi(key[1:])
	return index, err == nil && index >= 0
}

func (s *Session) nativeExportCursor(c script.Cursor) (persist.NativeCursor, error) {
	active, err := s.scriptBytes(c.File)
	if err != nil {
		return persist.NativeCursor{}, err
	}
	base, err := s.packs.ReadBaseScript(c.File)
	if errors.Is(err, os.ErrNotExist) {
		if script.TranslatedRecords(active) && c.Offset != 0 {
			return persist.NativeCursor{}, fmt.Errorf("marble: no original script for %s:%d", c.File, c.Offset)
		}
		return persist.NativeCursor{File: c.File, Offset: c.Offset}, nil
	}
	if err != nil {
		return persist.NativeCursor{}, err
	}
	// Reverse the existing import mapping. The active patch supplies the input
	// offset and the machine loads the original stream as the destination.
	native := script.New(func(string) ([]byte, error) { return base, nil })
	mapped, err := native.NativeCursorFrom(c.File, c.Offset, active)
	if err != nil {
		return persist.NativeCursor{}, err
	}
	return persist.NativeCursor{File: mapped.File, Offset: mapped.Offset}, nil
}

func (s *Session) nativeActorSpec() string {
	a := s.visual.Actor
	if a[1] == "" && a[2] == "" {
		return a[0]
	}
	if a[0] == "" {
		return strings.Join([]string{a[1], a[2]}, ",")
	}
	return strings.Join([]string{a[1], a[0], a[2]}, ",")
}

func nativeSolid(argb uint32) string {
	name := []byte("S000")
	for i := 1; i < len(name); i++ {
		v := byte(argb >> uint((3-i)*8))
		if v == 255 {
			name[i] = 'G'
		} else {
			name[i] = "0123456789ABCDEF"[v>>4]
		}
	}
	return string(name)
}

func (s *Session) nativeSlotSnapshot(title string, vm script.State) (persist.NativeSlot, error) {
	cursor, err := s.nativeExportCursor(vm.Cursor)
	if err != nil {
		return persist.NativeSlot{}, err
	}
	if len(vm.Stack) > 9 {
		return persist.NativeSlot{}, fmt.Errorf("marble: native save has room for nine return addresses")
	}
	out := persist.NativeSlot{Cursor: cursor, Title: title, Summary: displayText(s.message.Text),
		Background: s.visual.Base, ActorSpec: s.nativeActorSpec(), Voice: s.lastVoice, Names: vm.Strings,
		TextMode: s.textMode, Read: s.nativeProgressSnapshot().Read}
	if out.Background == "" {
		out.Background = nativeSolid(s.visual.Scene.Clear)
	}
	for _, item := range vm.Stack {
		cursor, err := s.nativeExportCursor(item)
		if err != nil {
			return out, err
		}
		out.Stack = append(out.Stack, cursor)
	}
	for key, val := range vm.Vars {
		switch {
		case len(key) < 2:
			continue
		case key[0] == 'F':
			if i, ok := nativeRegister(key, 'F'); ok {
				nativeSetBit(out.Flags[:], i, val.Int != 0)
			}
		case key[0] == 'T':
			if i, ok := nativeRegister(key, 'T'); ok {
				nativeSetBit(out.Tree[:], i, val.Int != 0)
			}
		case key[0] == 'V':
			if i, ok := nativeRegister(key, 'V'); ok && i < len(out.Values) {
				out.Values[i] = int32(val.Int)
			}
		case key[0] == 'S':
			if i, ok := nativeRegister(key, 'S'); ok && i < len(out.System) {
				out.System[i] = int32(val.Int)
			}
		}
	}
	if i, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(s.bgm), "M")); err == nil {
		out.System[5] = int32(i)
	}
	return out, nil
}

func (s *Session) saveNativeSlot(slot uint32, title string, thumb *image.RGBA) error {
	if !s.nativeExportEnabled() {
		return nil
	}
	state, err := s.nativeSlotSnapshot(title, s.vm.Snapshot())
	if err != nil {
		return err
	}
	name := fmt.Sprintf("save%02d.dat", slot)
	// Keep original uninterpreted buffers when an original slot of the same
	// layout is available. Otherwise encode the verified fields on their own.
	template, _, err := persist.ReadNativeSlotTemplate(s.root, slot)
	var data []byte
	switch {
	case err == nil:
		data, err = persist.PatchNativeSlot(template, state, thumb)
	case errors.Is(err, os.ErrNotExist), errors.Is(err, persist.ErrNativeSlot):
		data, err = persist.EncodeNativeSlot(state, thumb)
	}
	if err != nil {
		return err
	}
	dir, err := s.nativeExportDirectory("save")
	if err != nil {
		return err
	}
	return publishNativeSave(filepath.Join(dir, name), data)
}
