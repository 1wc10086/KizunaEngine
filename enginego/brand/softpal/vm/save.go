package vm

// SaveSlot is the metadata of one save slot as the scripts see it.
type SaveSlot struct {
	Index   int32
	Title   string
	SavedMS uint32
	Exists  bool
	Locked  bool
}

// SaveSystem owns the slot table and the remembered slot for quick save/load.
type SaveSystem struct {
	Slots []SaveSlot
	// RememberedSlot is the most recent slot, -1 before any save (native
	// sub_44D320 initialises it to -1).
	RememberedSlot int32
	// RequestSave/RequestLoad are picked up by the session adapter.
	RequestSave  bool
	RequestLoad  bool
	RequestSlot  int32
	RequestTitle string
	CaptureCheckpoint bool
	DropCheckpoint bool

	// Title is the raw save_set_title value; TitleText is its resolved
	// string, used when the ADV line has no text of its own.
	Title     int32
	TitleText string
	// LastSlot/LastResult mirror the native save subsystem latches
	// (last slot touched, last operation result).
	LastSlot   int32
	LastResult int32
	// Armed is the savepoint latch: savepoint arms it and save_point_clear
	// drops it. The native save writes only while it is set.
	Armed bool
	// Locked is save_point_lock: a locked savepoint keeps its image.
	Locked bool
	// Locks caches per-slot lock dwords written by save_lock. The session
	// persists the real file header; this table is the VM-side view.
	Locks map[int32]int32
	// MosaicEnabled is save_thumbnail_mosaic_set.
	MosaicEnabled bool
	// CaptureFromScreen is set by load_thumbnail's capture sentinel.
	CaptureFromScreen bool
	// ThumbnailSize is save_set_thumbnail_size (width, height).
	ThumbnailSize [2]int32
	// TextRect is save_set_text_rect (x, y, width, height).
	TextRect [4]int32
	// Font size/type/effect/colour configure the save-menu text sprites.
	FontSize   int32
	FontType   int32
	FontEffect int32
	FontColor  int32
	// LoadAfterPoint is set_load_after_process's point; HasLoadAfterPoint
	// distinguishes a real point 0 from the default.
	LoadAfterPoint    int32
	HasLoadAfterPoint bool
}

func newSaveSystem() SaveSystem {
	return SaveSystem{RememberedSlot: -1, Locks: make(map[int32]int32)}
}

// Slot returns the metadata for one slot when the session published it.
func (s *SaveSystem) Slot(index int32) (SaveSlot, bool) {
	for i := range s.Slots {
		if s.Slots[i].Index == index {
			return s.Slots[i], true
		}
	}
	return SaveSlot{}, false
}

// HasSave reports whether a slot exists. -1 means "any slot" and mirrors the
// native is_save(-1) scan of save000..save999 (continue.dat is not consulted).
func (s *SaveSystem) HasSave(index int32) bool {
	if index == -1 {
		for i := range s.Slots {
			if s.Slots[i].Index >= 0 && s.Slots[i].Exists {
				return true
			}
		}
		return false
	}
	slot, ok := s.Slot(index)
	return ok && slot.Exists
}

// LockValue returns the lock dword of a slot: the cached write first, then
// the session's slot metadata.
func (s *SaveSystem) LockValue(index int32) int32 {
	if v, ok := s.Locks[index]; ok {
		return v
	}
	if slot, ok := s.Slot(index); ok && slot.Locked {
		return 1
	}
	return 0
}

// SetLock records a lock dword for a slot and keeps the slot table in sync.
func (s *SaveSystem) SetLock(index, value int32) {
	if s.Locks == nil {
		s.Locks = make(map[int32]int32)
	}
	s.Locks[index] = value
	for i := range s.Slots {
		if s.Slots[i].Index == index {
			s.Slots[i].Locked = value != 0
		}
	}
}

// dispatchSaveExt handles categories 10 and 15. Implemented in save_ext.go.
func (m *Machine) dispatchSaveExt(category, index uint16, a *Assets) (Outcome, bool) {
	return m.saveExt(category, index, a)
}


// Thumbnail owns pixels captured from a frame or read from a save prefix.
type Thumbnail struct {
	Width, Height int32
	RGBA []byte
}

type thumbnailOverlay struct {
	Image Thumbnail
	X, Y int32
	Revision uint32
}
