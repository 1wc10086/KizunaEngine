// CMVS 和 CVNS 共用原生槽位接口，脚本参数按文件号寻址。
package session

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/core"
)

const maxListedSlots = 100

func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return nil
	}
	out := make([]core.Slot, maxListedSlots)
	for i := range out {
		out[i].Index = uint32(i)
	}
	for _, in := range format.ListSaveSlots(s.saveDirPath(), s.family) {
		if in.Exists && int(in.Index) < len(out) {
			out[in.Index] = core.Slot{Index: uint32(in.Index), Exists: true,
				Title: decodeText([]byte(in.Title)), Summary: decodeText([]byte(in.Summary)), SavedAt: in.SavedAt}
		}
	}
	return out
}

func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened || s.cur() == nil {
		return errNotOpen
	}
	if slot > 999 || s.family == format.SaveFamilyCVNS && slot == 999 {
		return fmt.Errorf("cmvs: save slot outside native range")
	}
	cp, err := s.captureNativeCheckpoint(s.cur().PC, s.cur().RepeatCount)
	if err != nil {
		return err
	}
	if title != "" {
		cp.title = []byte(encodeText(title))
	}
	return s.writeNativeCheckpoint(int(slot), cp, s.saveThumbnail)
}

func (s *Session) SaveWithMedia(slot uint32, title string, _ []core.AudioPosition, _ []core.PlaybackMoviePosition) error {
	return s.Save(slot, title)
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return core.StepFaulted, errNotOpen
	}
	if slot > 999 || s.family == format.SaveFamilyCVNS && slot == 999 {
		return s.step, fmt.Errorf("cmvs: save slot outside native range")
	}
	if err := s.loadNativeSave(int(format.SaveSlotFileNumber(s.family, uint16(slot)))); err != nil {
		return s.step, err
	}
	s.step = s.pumpLocked(16)
	return s.step, s.lastErrToError()
}

type scriptCheckpoint struct {
	native *nativeCheckpoint
	err    error
}

// Freeze the position before the script enters a menu. Unknown executable builds
// can still run scripts that capture a checkpoint but never write a save.
func (s *Session) captureScriptCheckpoint(nextPC, repeat uint32) *scriptCheckpoint {
	cp, err := s.captureNativeCheckpoint(nextPC, repeat)
	return &scriptCheckpoint{native: cp, err: err}
}

func (s *Session) saveScriptSlot(slot int) error {
	cp := s.scriptCheckpoint
	if cp == nil {
		return nil
	}
	if cp.err != nil {
		return cp.err
	}
	return s.writeNativeCheckpoint(slot, cp.native, s.saveThumbnail)
}

func formatLabelTime(t time.Time) string {
	return t.Format("2006-01-02 15:04:05 ")
}

func (s *Session) nativeSlotPath(fileNumber int) string {
	return filepath.Join(s.saveDirPath(), fmt.Sprintf("save%03d.dat", fileNumber))
}

func (s *Session) updateSlotHeader(fileNumber uint32, requireCMVS bool, update func([]byte)) (bool, error) {
	if fileNumber > 999 || s.family == format.SaveFamilyCVNS && (fileNumber == 0 || requireCMVS) {
		return false, nil
	}
	const maxBytes = 64 << 20
	raw, err := s.readNativeSlotHeader(int(fileNumber), maxBytes+1)
	if err != nil || !nativeSaveSignature(raw, s.family) {
		return false, err
	}
	if len(raw) < nativeSlotHeaderSize {
		if requireCMVS {
			return false, fmt.Errorf("cmvs: slot metadata needs a complete save header")
		}
		return false, nil
	}
	if len(raw) > maxBytes {
		return false, fmt.Errorf("cmvs: native save exceeds 64 MiB")
	}
	update(raw)
	err = replaceNativeSave(s.nativeSlotPath(int(fileNumber)), raw)
	return err == nil, err
}

func (s *Session) setSlotComment(fileNumber uint32, comment []byte) (bool, error) {
	if len(comment) >= 256 {
		return false, fmt.Errorf("cmvs: save comment exceeds native capacity")
	}
	return s.updateSlotHeader(fileNumber, false, func(raw []byte) {
		copy(raw[272:], comment)
		raw[272+len(comment)] = 0
	})
}

func (s *Session) setSlotMeta(fileNumber, first, second uint32) (bool, error) {
	return s.updateSlotHeader(fileNumber, true, func(raw []byte) {
		binary.LittleEndian.PutUint32(raw[532:536], first)
		binary.LittleEndian.PutUint32(raw[536:540], second)
	})
}

type slotRename struct{ from, to string }

type nativeSlotEdit struct {
	first, second uint32
	swap, refresh bool
	steps         []slotRename
	next          int
}

func (s *Session) editSlots(first, second uint32, swap bool) error {
	if first > 999 || second > 999 {
		return nil
	}
	edit := s.slotEdit
	if edit == nil {
		var err error
		edit, err = s.prepareSlotEdit(first, second, swap)
		if err != nil {
			return err
		}
		s.slotEdit = edit
	}
	if edit.first != first || edit.second != second || edit.swap != swap {
		return fmt.Errorf("cmvs: another save slot edit remains unfinished")
	}
	// Resume after the last successful rename if a filesystem operation fails.
	for edit.next < len(edit.steps) {
		step := edit.steps[edit.next]
		if step.to == "" {
			if err := os.Remove(step.from); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		} else {
			if exists, err := savePathExists(step.to); err != nil {
				return err
			} else if exists {
				return fmt.Errorf("cmvs: save rename destination already exists: %s", step.to)
			}
			if err := os.Rename(step.from, step.to); err != nil {
				return err
			}
		}
		edit.next++
	}
	if edit.refresh {
		if err := s.refreshSaveMenu(); err != nil {
			return err
		}
	}
	s.slotEdit = nil
	return nil
}

func (s *Session) prepareSlotEdit(first, second uint32, swap bool) (*nativeSlotEdit, error) {
	a, b := s.nativeSlotPath(int(first)), s.nativeSlotPath(int(second))
	aExists, err := savePathExists(a)
	if err != nil {
		return nil, err
	}
	bExists, err := savePathExists(b)
	if err != nil {
		return nil, err
	}
	name := "savedel.dat"
	if swap {
		name = "savetemp.dat"
	}
	scratch := filepath.Join(s.saveDirPath(), name)
	edit := &nativeSlotEdit{first: first, second: second, swap: swap,
		refresh: first < 10 && second < 10 && (swap || bExists), steps: []slotRename{{from: scratch}}}
	if swap && first != second {
		switch {
		case aExists && bExists:
			edit.steps = append(edit.steps, slotRename{a, scratch}, slotRename{b, a}, slotRename{scratch, b})
		case aExists:
			edit.steps = append(edit.steps, slotRename{a, b})
		case bExists:
			edit.steps = append(edit.steps, slotRename{b, a})
		}
	} else if !swap && bExists {
		if aExists {
			edit.steps = append(edit.steps, slotRename{a, scratch})
		}
		if first != second {
			edit.steps = append(edit.steps, slotRename{b, a})
		}
	}
	return edit, nil
}

func savePathExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
