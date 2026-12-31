package session

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/vm"
)

const referencePrefixOwner = "KZ17"

func (s *Session) referenceSlotPath(slot int32) string {
	return filepath.Join(s.saveDir, "sena_rs", saveStem(slot)+".sav")
}

func (s *Session) exportReferenceSlotLocked(slot int32, title string, snapshot []byte, thumb vm.Thumbnail) error {
	// Export the same checkpoint as KZSP. A script saving from a menu must
	// export the parked ADV scene, not the currently displayed menu.
	saved := vm.Boot(s.assets.Script.EntryPC())
	if err := saved.Restore(snapshot); err != nil {
		return fmt.Errorf("softpal: export reference save: %w", err)
	}
	data, err := saved.ExportReferenceSave(title, thumb, s.copySpritePixelsLocked)
	if err != nil {
		return fmt.Errorf("softpal: export reference save: %w", err)
	}
	path := filepath.Join(s.saveDir, saveStem(slot)+".dat")
	owned, err := referencePrefixWritable(path)
	if err != nil {
		return fmt.Errorf("softpal: check reference save slot: %w", err)
	}
	if owned {
		// Rust's load menu reads the prefix directly for labels and previews.
		// Only replace prefixes created here, since the same filename can
		// belong to a Windows or Rust save already in the game directory.
		data = s.wrapReferenceSave(data, title, slot, saved.PC, thumb)
	} else {
		path = s.referenceSlotPath(slot)
	}
	if err := writeAtomic(path, data); err != nil {
		return fmt.Errorf("softpal: write reference save: %w", err)
	}
	return nil
}

func referencePrefixWritable(path string) (bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	var owner [4]byte
	if _, err := file.ReadAt(owner[:], 4); err != nil || string(owner[:]) != referencePrefixOwner {
		return false, nil
	}
	return isReferenceSlot(file), nil
}

func (s *Session) wrapReferenceSave(data []byte, title string, slot int32, pc uint32, thumb vm.Thumbnail) []byte {
	if thumb.Width <= 0 || thumb.Height <= 0 ||
		uint64(thumb.Width)*uint64(thumb.Height)*4 != uint64(len(thumb.RGBA)) {
		thumb = vm.Thumbnail{Width: 128, Height: 72, RGBA: make([]byte, 128*72*4)}
	}
	const titleBytes = 0x200 - 1
	for len(title) > titleBytes {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	encoded, err := s.nls.Encode(title)
	if err != nil {
		encoded = []byte(title)
	}
	for len(encoded) > titleBytes {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
		encoded, _ = s.nls.Encode(title)
	}
	header := make([]byte, format.NativeSaveHeaderSize, format.NativeSaveHeaderSize+len(thumb.RGBA)+len(data))
	binary.LittleEndian.PutUint32(header[0:], uint32(s.machine.Save.LockValue(slot)))
	copy(header[4:8], referencePrefixOwner)
	copy(header[8:], encoded)
	binary.LittleEndian.PutUint32(header[0x20c:], pc)
	binary.LittleEndian.PutUint32(header[0x210:], ^uint32(0))
	binary.LittleEndian.PutUint32(header[0x214:], uint32(thumb.Width))
	binary.LittleEndian.PutUint32(header[0x218:], uint32(thumb.Height))
	binary.LittleEndian.PutUint32(header[0x21c:], uint32(len(thumb.RGBA)))
	binary.LittleEndian.PutUint32(header[0x220:], 1)
	return append(append(header, thumb.RGBA...), data...)
}
