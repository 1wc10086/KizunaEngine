package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

// Save file format:
//
//	magic  "KZSP" (4)
//	u32    version (1)
//	u32    title length
//	u64    unix milliseconds
//	u32    snapshot length
//	bytes  title (UTF-8)
//	bytes  VM snapshot (gob)
//
// The header is deliberately fixed and little-endian so a future native
// SoftPAL save importer can wrap the same snapshot blob without rewriting the
// slot files.
const (
	saveMagic     = "KZSP"
	saveVersion   = uint32(1)
	saveSlotCount = 1000
	saveHeaderLen = 4 + 4 + 4 + 8 + 4
	portableSnapshotLimit = 256*1024*1024
)

// Save writes the current VM state into a slot.
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(int32(slot), title, nil)
}

// saveLocked is the shared implementation for host saves and script requests.
func (s *Session) saveLocked(slot int32, title string, snapshot []byte) error {
	if s.machine == nil {
		return errNotOpen
	}
	if slot < -1 || slot >= saveSlotCount {
		return fmt.Errorf("softpal: save slot %d out of range", slot)
	}
	thumbnail := s.checkpointThumbnail
	if snapshot == nil {
		thumbnail = s.captureThumbnailLocked()
		var err error
		snapshot, err = s.machine.Snapshot()
		if err != nil {
			return err
		}
	}
	if title == "" {
		title = s.machine.Text.Body
		if s.machine.Text.Name != "" {
			title = s.machine.Text.Name + " " + title
		}
	}
	if err := s.writePortableSlotLocked(slot, title, snapshot, thumbnail); err != nil {
		return err
	}
	s.refreshSlotsLocked()
	s.machine.Save.RememberedSlot = slot
	return s.exportReferenceSlotLocked(slot, title, snapshot, thumbnail)
}

// Load restores a slot into the running VM.
func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(int32(slot)); err != nil {
		return s.step, err
	}
	return s.pumpLocked(0)
}

// loadLocked reads and restores one slot.
func (s *Session) loadLocked(slot int32) error {
	if s.machine == nil {
		return errNotOpen
	}
	if slot < -1 || slot >= saveSlotCount {
		return fmt.Errorf("softpal: save slot %d out of range", slot)
	}
	path, err := s.findSlotFile(slot)
	if err != nil {
		return fmt.Errorf("softpal: read save %d: %w", slot, err)
	}
	locks := s.machine.Save.Locks
	readLines := s.machine.ReadTextIDs
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := make([]byte, saveHeaderLen)
	if _, err := io.ReadFull(file, header); err != nil {
		return err
	}
	if string(header[:4]) == saveMagic {
		if err := readPortableSlot(file, header, s.machine); err != nil {
			return err
		}
	} else {
		reference := isReferenceSlot(file)
		limit := format.NativeSaveMaxSize
		if reference {
			limit = portableSnapshotLimit
		} else if !s.nativeKoikake {
			return fmt.Errorf("softpal: original save layout is unknown for this game build")
		}
		data, err := io.ReadAll(io.LimitReader(io.MultiReader(bytes.NewReader(header), file), int64(limit)+1))
		if err != nil {
			return err
		}
		if len(data) > limit {
			return fmt.Errorf("softpal: save file exceeds supported size")
		}
		machine, _, err := s.importSlotLocked(data)
		if err != nil {
			return err
		}
		s.clearMovieLocked()
		machine.HostGPURenderer = s.machine.HostGPURenderer
		s.machine = machine
	}
	s.machine.Save.Locks = locks
	for id := range readLines {
		s.machine.ReadTextIDs[id] = true
	}
	s.restoreSceneLocked()
	s.machine.Save.Armed = true
	s.machine.Save.LastResult = 1
	s.machine.Save.RememberedSlot = slot
	s.refreshSlotsLocked()
	s.captureSavepointLocked(s.machine, false)
	s.updateStepLocked(vm.Tick{Status: s.machine.Status})
	return nil
}

func (s *Session) restoreSceneLocked() {
	s.clearMovieLocked()
	s.clearSurfaceMoviesLocked()
	profile := 0
	if state := s.machine.System; state.ArchiveProfileSelected {
		profile = int(state.SystemPaths)
	}
	_ = s.assets.SelectArchiveProfile(profile)
	s.restoreAudioLocked()
	s.machine.RestoreFontResources(&s.assets)
	s.prepareSurfaceMoviesLocked()
	s.totalMS = s.machine.TimeMS
	s.lastTick = time.Now()
	s.waiting, s.hasWait = s.machine.WaitingOn()
	s.waitFrames = s.waiting.N
	s.waitStart = s.lastTick
	s.parkedWait = nil
	s.effectSerial, s.transition = 0, nil
	if s.machine.HistoryReplaying() {
		s.machine.Resume()
		s.waiting, s.hasWait = vm.Wait{}, false
	}
}

// Script saves use the armed scene, so calling save from a menu does not
// store menu stacks, sprites or its own post-save instruction as the resume PC.
func (s *Session) captureSavepointLocked(machine *vm.Machine, drop bool) {
	if drop {
		s.checkpoint, s.checkpointThumbnail = nil, vm.Thumbnail{}
		return
	}
	data, err := machine.Snapshot()
	if err == nil {
		s.checkpoint = data
		s.checkpointThumbnail = s.captureThumbnailLocked()
	}
}

// processSaveRequestsLocked applies script-requested save/load at the frame
// boundary, like the native engine's deferred slot operations.
func (s *Session) processSaveRequestsLocked() {
	if s.machine == nil {
		return
	}
	req := &s.machine.Save
	if req.RequestSave {
		req.RequestSave = false
		if err := s.saveLocked(req.RequestSlot, req.RequestTitle, s.checkpoint); err != nil {
			s.lastErr = err.Error()
		}
	}
	if req.RequestLoad {
		req.RequestLoad = false
		if err := s.loadLocked(req.RequestSlot); err != nil {
			s.lastErr = err.Error()
		}
	}
}

// The portable extension keeps writes separate from original saves. Older
// Kizuna installs used .dat, so reads still accept the KZSP header there.
func (s *Session) slotPath(slot int32) string {
	return filepath.Join(s.saveDir, saveStem(slot)+".kzsp")
}

func saveStem(slot int32) string {
	if slot < 0 {
		return "continue"
	}
	return fmt.Sprintf("save%03d", slot)
}

func (s *Session) findSlotFile(slot int32) (string, error) {
	for _, path := range []string{s.slotPath(slot), filepath.Join(s.saveDir, saveStem(slot)+".dat"),
		s.referenceSlotPath(slot)} {
		if _, err := os.Stat(path); err == nil {
			if s.readSlotMetadata(slot, path).Exists {
				return path, nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", os.ErrNotExist
}

func readPortableSlot(file *os.File, header []byte, machine *vm.Machine) error {
	version := binary.LittleEndian.Uint32(header[4:])
	if version != saveVersion {
		return fmt.Errorf("softpal: unsupported portable save version %d", version)
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	titleLen := int64(binary.LittleEndian.Uint32(header[8:]))
	snapLen := int64(binary.LittleEndian.Uint32(header[20:]))
	if titleLen+snapLen > info.Size()-saveHeaderLen || snapLen > portableSnapshotLimit {
		return fmt.Errorf("softpal: invalid portable snapshot length")
	}
	if _, err := file.Seek(titleLen, io.SeekCurrent); err != nil {
		return err
	}
	data := make([]byte, int(snapLen))
	if _, err := io.ReadFull(file, data); err != nil {
		return err
	}
	return machine.Restore(data)
}

// Read only the header and title for each existing slot. A slot scan must
// not allocate a snapshot or inspect all 1000 possible paths.
func (s *Session) refreshSlotsLocked() {
	entries, _ := os.ReadDir(s.saveDir)
	bySlot := make(map[int32]vm.SaveSlot)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		var index int32
		name := entry.Name()
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		if ext != ".kzsp" && ext != ".dat" {
			continue
		}
		if stem == "continue" {
			index = -1
		} else if _, err := fmt.Sscanf(stem, "save%d", &index); err != nil || index < 0 ||
			index >= saveSlotCount || saveStem(index) != stem {
			continue
		}
		if _, ok := bySlot[index]; ok && ext == ".dat" {
			continue
		}
		if slot := s.readSlotMetadata(index, filepath.Join(s.saveDir, name)); slot.Exists {
			if lock, ok := s.machine.Save.Locks[index]; ok {
				slot.Locked = lock != 0
			}
			bySlot[index] = slot
		}
	}
	entries, _ = os.ReadDir(filepath.Join(s.saveDir, "sena_rs"))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sav") {
			continue
		}
		stem := strings.TrimSuffix(name, ".sav")
		index := int32(-1)
		if stem != "continue" {
			if _, err := fmt.Sscanf(stem, "save%d", &index); err != nil || index < 0 || index >= saveSlotCount || stem != saveStem(index) {
				continue
			}
		}
		if _, preferred := bySlot[index]; preferred {
			continue
		}
		if slot := s.readSlotMetadata(index, filepath.Join(s.saveDir, "sena_rs", name)); slot.Exists {
			bySlot[index] = slot
		}
	}
	slots := make([]vm.SaveSlot, 0, len(bySlot))
	for _, slot := range bySlot {
		slots = append(slots, slot)
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].Index < slots[j].Index })
	s.machine.Save.Slots = slots
}

func (s *Session) readSlotMetadata(index int32, path string) vm.SaveSlot {
	slot := vm.SaveSlot{Index: index}
	file, err := os.Open(path)
	if err != nil {
		return slot
	}
	defer file.Close()
	data := make([]byte, format.NativeSaveHeaderSize)
	n, _ := io.ReadFull(file, data)
	data = data[:n]
	if n >= saveHeaderLen && string(data[:4]) == saveMagic {
		info, err := file.Stat()
		size := int64(binary.LittleEndian.Uint32(data[8:]))
		snapshot := int64(binary.LittleEndian.Uint32(data[20:]))
		if err != nil || size > 64*1024 || size+snapshot > info.Size()-saveHeaderLen {
			return slot
		}
		title := make([]byte, int(size))
		if _, err := file.ReadAt(title, saveHeaderLen); err != nil {
			return slot
		}
		slot.Exists, slot.Title = true, string(title)
		slot.SavedMS = uint32(binary.LittleEndian.Uint64(data[12:])/1000)
		return slot
	}
	if isReferenceSlot(file) {
		slot.Exists, slot.Title = true, saveStem(index)
		if header, ok := format.ParseNativeSaveHeader(data, s.nls); ok {
			slot.Title, slot.Locked = header.Title, header.Lock != 0
		} else if preview, ok := readReferenceSlotPreview(file); ok && preview.title != "" {
			slot.Title = preview.title
		}
		if info, err := file.Stat(); err == nil {
			slot.SavedMS = uint32(info.ModTime().Unix())
		}
		return slot
	}
	if s.nativeKoikake {
		if header, ok := format.ParseNativeSaveHeader(data, s.nls); ok &&
			uint64(header.ResumePC)+16 <= uint64(s.assets.Script.Len()) {
			slot.Exists, slot.Title, slot.Locked = true, header.Title, header.Lock != 0
			if info, err := file.Stat(); err == nil {
				slot.SavedMS = uint32(info.ModTime().Unix())
			}
		}
	}
	return slot
}

func isReferenceSlot(file *os.File) bool {
	_, ok := referenceSlotOffset(file)
	return ok
}

func referenceSlotOffset(file *os.File) (int64, bool) {
	var header [format.NativeSaveHeaderSize]byte
	n, _ := file.ReadAt(header[:], 0)
	if n >= 12 && string(header[:8]) == "SENARSAV" {
		version := binary.LittleEndian.Uint32(header[8:])
		return 0, version >= 1 && version <= 17
	}
	if n != len(header) {
		return 0, false
	}
	w, h, size := int32(binary.LittleEndian.Uint32(header[0x214:])), int32(binary.LittleEndian.Uint32(header[0x218:])), int32(binary.LittleEndian.Uint32(header[0x21c:]))
	if w < 0 || h < 0 || size < 0 || size > 8<<20 || (size != 0 && uint64(w)*uint64(h)*4 != uint64(size)) {
		return 0, false
	}
	var tag [12]byte
	offset := int64(len(header))+int64(size)
	_, err := file.ReadAt(tag[:], offset)
	version := binary.LittleEndian.Uint32(tag[8:])
	return offset, err == nil && string(tag[:8]) == "SENARSAV" && version >= 1 && version <= 17
}

func (s *Session) importSlotLocked(data []byte) (*vm.Machine, vm.Thumbnail, error) {
	if vm.IsReferenceSave(data) {
		return vm.ImportReferenceSave(data, &s.assets)
	}
	native, err := format.ParseKoikakeSave(data, s.nls)
	if err != nil {
		return nil, vm.Thumbnail{}, err
	}
	m, err := vm.ImportKoikakeSave(native, &s.assets)
	return m, vm.Thumbnail{}, err
}
