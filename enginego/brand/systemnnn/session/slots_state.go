package session

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

const slotStateFile = "systemnnn-slots.json"

type slotDecoration struct {
	SavedAt int64
	Art     int
	Date    save.PCGameDate
}

type slotUIState struct {
	Selected int
	Last     int
	LastTime int64
	Written  map[uint32]slotDecoration
}

func (s *Session) slotUI() *slotUIState {
	if s.slotState != nil {
		return s.slotState
	}
	state := &slotUIState{Selected: -1, Last: -1, Written: make(map[uint32]slotDecoration)}
	if s.cacheDir != "" {
		var stored slotUIState
		data := readSlotUIFile(filepath.Join(s.cacheDir, slotStateFile), 1<<20)
		if json.Unmarshal(data, &stored) == nil && stored.Written != nil && len(stored.Written) <= game.MaxSlotCount {
			s.slotState = &stored
			return s.slotState
		}
	}
	if dir := s.pcSlotDirectory(); dir != "" {
		// Emberfall's indices store physical PC slot numbers. Keep these
		// files read-only, alongside the original .sav files they describe.
		if data := readSlotUIFile(filepath.Join(dir, ".last-slot"), 8); len(data) == 8 && string(data[:4]) == "LST2" {
			index := binary.BigEndian.Uint32(data[4:])
			if index < game.MaxSlotCount {
				state.Selected = int(index)
			}
		}
		if data := readSlotUIFile(filepath.Join(dir, ".slot-ui"), 20+game.MaxSlotCount*16); len(data) >= 20 && string(data[:4]) == "SLU2" {
			last, count := binary.BigEndian.Uint32(data[4:]), binary.BigEndian.Uint32(data[16:])
			if count <= game.MaxSlotCount && len(data) == 20+int(count)*16 && last < game.MaxSlotCount {
				state.Last, state.LastTime = int(last), int64(binary.BigEndian.Uint64(data[8:16]))/1000
			}
		}
	}
	s.slotState = state
	return state
}

func readSlotUIFile(path string, limit int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

func (s *Session) persistSlotUI(state *slotUIState) {
	if s.cacheDir != "" {
		if data, err := json.Marshal(state); err == nil {
			_ = writeGameCache(s.cacheDir, slotStateFile, data)
		}
	}
}

func (s *Session) rememberSlot(index uint32) {
	state := s.slotUI()
	state.Selected = int(index)
	s.persistSlotUI(state)
}

func (s *Session) noteSlotWrite(slot uint32, quick bool) {
	info, ok := s.engine.SlotInfoAt(slot)
	if !ok || info.Corrupt {
		return
	}
	yearID, dateID := s.engine.YearVariableIndex(), s.engine.DateVariableIndex()
	var values [2]script.Value
	year, date := -1, -1
	if yearID >= 0 {
		year, values[0] = 0, s.engine.Variable(uint32(yearID))
	}
	if dateID >= 0 {
		date, values[1] = 1, s.engine.Variable(uint32(dateID))
	}
	state := s.slotUI()
	state.Written[slot] = slotDecoration{SavedAt: info.SavedAt, Art: int(s.engine.SaveSlotArt()),
		Date: save.ResolveGameDate(values[:], year, date)}
	marker := 1
	if quick {
		marker = textlayout.Number(s.uiFields("save"), "quickSetLastFlag", 0)
	}
	switch marker {
	case -1:
		state.Last, state.LastTime = -1, 0
	case 0:
		if state.Last == int(slot) {
			state.LastTime = info.SavedAt
		}
	default:
		state.Last, state.LastTime = int(slot), info.SavedAt
	}
	s.rememberSlot(slot)
}

func (s *Session) slotCardPreview(index uint32, native bool) slotCardPreview {
	if native {
		out := slotCardPreview{}
		if s.cacheDir != "" {
			if frame, ok := readThumbnail(filepath.Join(s.cacheDir, "slots"), index); ok {
				out.thumb = slotThumb(frame)
			}
		}
		if metadata, ok := s.slotUI().Written[index]; ok {
			if info, ok := s.engine.SlotInfoAt(index); ok && info.SavedAt == metadata.SavedAt {
				out.art, out.hasArt, out.date = metadata.Art, true, metadata.Date
			}
		}
		return out
	}
	pc, ok := s.inspectPCSlot(index, true)
	if !ok {
		return slotCardPreview{}
	}
	return slotCardPreview{thumb: slotThumb(pcSlotFrame(pc)), art: pc.Artwork, hasArt: true,
		date: save.ResolveGameDate(pc.Vars, s.engine.YearVariableIndex(), s.engine.DateVariableIndex())}
}
