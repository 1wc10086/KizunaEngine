package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/core"
)

const pcSlotLimit = game.MaxSlotCount

func (s *Session) pcSlotPrefix() string {
	if layout := s.engine.SaveLayout(); layout != nil && layout.System.Trial {
		return "tdata"
	}
	return "data"
}

func (s *Session) pcSlotDirectory() string {
	return resource.FindDirectory(s.dataRoot, "sav", nil)
}

func (s *Session) pcSlotData(slot uint32) ([]byte, error) {
	dir := s.pcSlotDirectory()
	if dir == "" || slot >= pcSlotLimit {
		return nil, os.ErrNotExist
	}
	name := fmt.Sprintf("%s%d.sav", s.pcSlotPrefix(), slot)
	for _, candidate := range []string{name, name + ".bak"} {
		if path := resource.FindFile(dir, candidate, nil); path != "" {
			return readPCSlot(path)
		}
	}
	return nil, os.ErrNotExist
}

func readPCSlot(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > save.PCMaxSaveBytes {
		return nil, errors.New("systemnnn: invalid PC slot file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, save.PCMaxSaveBytes+1))
	if err == nil && len(data) > save.PCMaxSaveBytes {
		return nil, errors.New("systemnnn: PC slot exceeds size limit")
	}
	return data, err
}

func (s *Session) inspectPCSlot(index uint32, pixels bool) (*save.PCPreview, bool) {
	data, err := s.pcSlotData(index)
	if err != nil {
		return nil, false
	}
	budget := 0
	if pixels {
		budget = 512 * 512
	}
	preview, err := save.InspectPCSave(data, budget)
	return preview, err == nil
}

func (s *Session) pcSlots(native []game.SlotInfo) []game.SlotInfo {
	dir := s.pcSlotDirectory()
	if dir == "" {
		return native
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return native
	}
	prefix := s.pcSlotPrefix()
	known := make(map[uint32]bool, len(native))
	for _, slot := range native {
		known[slot.Index] = slot.Exists && !slot.Corrupt
	}
	for _, entry := range entries {
		name := strings.TrimSuffix(strings.ToLower(entry.Name()), ".bak")
		if entry.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".sav") {
			continue
		}
		digits := name[len(prefix) : len(name)-4]
		index, err := strconv.ParseUint(digits, 10, 32)
		if err != nil || index >= pcSlotLimit || digits != strconv.FormatUint(index, 10) || known[uint32(index)] {
			continue
		}
		slot := uint32(index)
		info := game.SlotInfo{Index: slot, Exists: true, Corrupt: true}
		if preview, ok := s.inspectPCSlot(slot, false); ok {
			info.Corrupt = false
			info.Summary = s.decodeGameText(preview.Summary)
			if at := previewTime(preview); !at.IsZero() {
				info.SavedAt = at.Unix()
			}
		}
		at, found := slices.BinarySearchFunc(native, info, func(a, b game.SlotInfo) int { return int(a.Index) - int(b.Index) })
		if !found {
			native = slices.Insert(native, at, info)
		} else if !native[at].Exists || !info.Corrupt {
			native[at] = info
		}
		known[slot] = true
	}
	return native
}

func previewTime(preview *save.PCPreview) time.Time {
	t := preview.Time
	if t[0] < 1 || t[1] < 1 || t[1] > 12 || t[2] < 1 || t[2] > 31 {
		return time.Time{}
	}
	return time.Date(t[0], time.Month(t[1]), t[2], t[3], t[4], t[5], 0, time.Local)
}

func (s *Session) pcSlotPreview(slot uint32) (core.SlotPreview, bool) {
	preview, ok := s.inspectPCSlot(slot, true)
	if !ok {
		return core.SlotPreview{}, false
	}
	out := core.SlotPreview{Summary: s.decodeGameText(preview.Summary), Thumb: pcSlotFrame(preview)}
	if at := previewTime(preview); !at.IsZero() {
		out.SavedAt = at.Format("2006-01-02 15:04")
	}
	return out, true
}

func pcSlotFrame(preview *save.PCPreview) core.Frame {
	if len(preview.Pixels) == 0 {
		return core.Frame{}
	}
	pixels := make([]byte, len(preview.Pixels)*4)
	for i, p := range preview.Pixels {
		at := i * 4
		pixels[at], pixels[at+1], pixels[at+2], pixels[at+3] = byte(p>>16), byte(p>>8), byte(p), 0xff
	}
	return core.Frame{Width: preview.Width, Height: preview.Height, Pixels: pixels}
}

func (s *Session) loadSlot(slot uint32) (game.Wait, error) {
	wait, nativeErr := s.engine.Load(slot)
	if nativeErr == nil {
		return wait, nil
	}
	data, err := s.pcSlotData(slot)
	if errors.Is(err, os.ErrNotExist) {
		return wait, nativeErr
	}
	if err == nil {
		err = s.engine.RestorePCSave(data)
	}
	return s.engine.State().Wait, err
}
