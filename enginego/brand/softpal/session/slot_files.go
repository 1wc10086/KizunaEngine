package session

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kizuna/enginego/brand/softpal/vm"
)

func (s *Session) deleteSlotLocked(slot int32) bool {
	if slot < -1 || slot >= saveSlotCount {
		return false
	}
	deleted := false
	for _, path := range []string{s.slotPath(slot), filepath.Join(s.saveDir, saveStem(slot)+".dat"), s.referenceSlotPath(slot)} {
		if !s.readSlotMetadata(slot, path).Exists {
			continue
		}
		if err := os.Remove(path); err != nil {
			s.lastErr = err.Error()
		} else {
			deleted = true
		}
	}
	if deleted {
		delete(s.machine.Save.Locks, slot)
		s.refreshSlotsLocked()
		if err := s.writeSystemDataLocked(s.machine); err != nil {
			s.lastErr = err.Error()
		}
	}
	return deleted
}

func (s *Session) copySlotLocked(dest, src int32) bool {
	if dest < -1 || dest >= saveSlotCount || src < -1 || src >= saveSlotCount {
		return false
	}
	path, err := s.findSlotFile(src)
	if err != nil {
		return false
	}
	slot := s.readSlotMetadata(src, path)
	if !slot.Exists {
		return false
	}
	if src == dest {
		return true
	}
	data, err := readBoundedFile(path, portableSnapshotLimit+64*1024+thumbnailLimit*thumbnailLimit*4+saveHeaderLen+12)
	if err != nil {
		s.lastErr = err.Error()
		return false
	}
	var snapshot []byte
	thumbnail := s.loadThumbnailLocked(src)
	if bytes.HasPrefix(data, []byte(saveMagic)) {
		start := saveHeaderLen+int(binary.LittleEndian.Uint32(data[8:]))
		end := start+int(binary.LittleEndian.Uint32(data[20:]))
		if start < saveHeaderLen || end < start || end > len(data) {
			return false
		}
		snapshot = data[start:end]
	} else {
		m, importedThumbnail, err := s.importSlotLocked(data)
		if err != nil {
			s.lastErr = err.Error()
			return false
		}
		snapshot, err = m.Snapshot()
		if err != nil {
			s.lastErr = err.Error()
			return false
		}
		if len(importedThumbnail.RGBA) != 0 {
			thumbnail = importedThumbnail
		}
		data = encodeSaveSlot(slot.Title, snapshot, thumbnail)
	}
	if err := writeAtomic(s.slotPath(dest), data); err != nil {
		s.lastErr = err.Error()
		return false
	}
	s.machine.Save.SetLock(dest, s.machine.Save.LockValue(src))
	if err := s.exportReferenceSlotLocked(dest, slot.Title, snapshot, thumbnail); err != nil {
		s.lastErr = err.Error()
	}
	s.refreshSlotsLocked()
	if err := s.writeSystemDataLocked(s.machine); err != nil {
		s.lastErr = err.Error()
	}
	return true
}

func encodeSaveSlot(title string, snapshot []byte, thumbnail vm.Thumbnail) []byte {
	header := make([]byte, saveHeaderLen)
	copy(header, saveMagic)
	binary.LittleEndian.PutUint32(header[4:], saveVersion)
	binary.LittleEndian.PutUint32(header[8:], uint32(len(title)))
	binary.LittleEndian.PutUint64(header[12:], uint64(time.Now().UnixMilli()))
	binary.LittleEndian.PutUint32(header[20:], uint32(len(snapshot)))
	body := append(header, title...)
	body = append(body, snapshot...)
	return appendThumbnail(body, thumbnail)
}

func (s *Session) saveThumbnailLocked(value string) {
	if value == "" {
		s.checkpointThumbnail = s.captureThumbnailLocked()
		return
	}
	if texture := s.loadTexture(value); texture != nil {
		s.checkpointThumbnail = s.makeThumbnailLocked(texture.rgba, texture.width, texture.height)
	}
}

func (s *Session) writePortableSlotLocked(slot int32, title string, snapshot []byte, thumbnail vm.Thumbnail) error {
	if err := writeAtomic(s.slotPath(slot), encodeSaveSlot(title, snapshot, thumbnail)); err != nil {
		return fmt.Errorf("softpal: write save: %w", err)
	}
	return nil
}
