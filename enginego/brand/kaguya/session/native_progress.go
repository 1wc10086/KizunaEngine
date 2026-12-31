package session

import (
	"os"
	"path/filepath"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

type readProgress struct {
	flags format.ReadFlags
	dirty bool
}

func loadReadProgress(root string, message *format.Message, twoSections bool) readProgress {
	if message == nil {
		return readProgress{}
	}
	counts := [3]int{len(message.Commands), len(message.Choices), len(message.Texts)}
	// ver3 只有一张混排表。额外的零长度表头也会改变原版文件尺寸。
	if message.Version == "ver3" {
		counts[1], counts[2] = 0, 0
	}
	path := filepath.Join(root, "Save", "unread.ini")
	if data, err := readSlotBytes(path, int64(12+counts[0]+counts[1]+counts[2])); err == nil {
		if flags, err := decodeReadProgress(data, counts, twoSections); err == nil {
			return readProgress{flags: flags}
		}
	}
	flags := format.ReadFlags{
		make([]byte, counts[0]), make([]byte, counts[1]), make([]byte, counts[2]),
	}
	if message.Version == "ver3" {
		flags[1], flags[2] = nil, nil
	} else if twoSections {
		flags[2] = nil
	}
	return readProgress{flags: flags}
}

func decodeReadProgress(data []byte, counts [3]int, twoSections bool) (format.ReadFlags, error) {
	if twoSections {
		nativeCounts := counts
		nativeCounts[2] = 0
		if flags, err := format.ReadUnreadFlags(data, nativeCounts); err == nil {
			return flags, nil
		}
	}
	// Older Kizuna builds appended a third table even for CAMOCAMO. Preserve
	// the player's flags when rewriting one of those files in native format.
	flags, err := format.ReadUnreadFlags(data, counts)
	if twoSections {
		flags[2] = nil
	}
	return flags, err
}

func (s *Session) commandWasRead(command int32) bool {
	flags := s.readFlags.flags[0]
	return command >= 0 && int(command) < len(flags) && flags[command] != 0
}

func (s *Session) markRead(section int, index int32) {
	flags := s.readFlags.flags[section]
	if flags == nil && s.message != nil && s.message.Version == "ver3" {
		flags = s.readFlags.flags[0]
	}
	if index >= 0 && int(index) < len(flags) && flags[index] == 0 {
		flags[index] = 1
		s.readFlags.dirty = true
	}
}

func (s *Session) recordCommand(command int32) {
	if s.replaying {
		return
	}
	s.commandHistory = append(s.commandHistory, command)
	s.markRead(0, command)
}

func (s *Session) flushReadProgress() error {
	if !s.readFlags.dirty || !s.params.NativeSlots() {
		return nil
	}
	path := filepath.Join(s.root, "Save", "unread.ini")
	flags := s.readFlags.flags
	counts := [3]int{len(flags[0]), len(flags[1]), len(s.message.Texts)}
	if s.message.Version == "ver3" {
		counts[2] = 0
	}
	if data, err := readSlotBytes(path, int64(12+counts[0]+counts[1]+counts[2])); err == nil {
		if disk, err := decodeReadProgress(data, counts, flags[2] == nil); err == nil {
			// Read and chosen marks accumulate across saves. Keep the latest
			// reserved table as it can contain data from another player.
			for section := range 2 {
				for i, value := range disk[section] {
					if value != 0 {
						flags[section][i] = value
					}
				}
			}
			flags[2] = disk[2]
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := writeSaveAtomically(path, flags.MarshalBinary()); err != nil {
		return err
	}
	s.readFlags = readProgress{flags: flags}
	return nil
}

func (s *Session) loadNativeGlobal() {
	s.globalValues = format.GlobalValues{}
	s.globalAvailable = false
	s.globalDirty = false
	if !s.params.NativeSlots() || len(s.params.BmpKey)/2 < len(s.globalValues) {
		return
	}
	path := filepath.Join(s.root, "Save", "global.ini")
	data, err := readSlotBytes(path, 64)
	if os.IsNotExist(err) {
		if s.params.Version == "[SCR-PARAMS]v04" || s.params.Version == "[SCR-PARAMS]v05" || s.params.Version == "[SCR-PARAMS]v05.1" {
			return
		}
		s.globalValues[2], s.globalValues[3], s.globalValues[6] = 0xffff, 0xffff, 1
		s.globalAvailable = true
		return
	}
	if err == nil {
		s.globalValues, err = format.ReadGlobalValues(data, s.params.BmpKey)
		s.globalAvailable = err == nil
	}
	if err != nil {
		core.Logf("kaguya: global.ini: %v", err)
	}
}

func (s *Session) resetProgramWords() {
	s.programWords = [32]int32{}
	if (s.linkPreferences() || s.desktopDialogs()) && !s.globalAvailable {
		for i, value := range sceneDefaults {
			s.programWords[i] = int32(value)
		}
	}
	if s.globalAvailable {
		for i, value := range s.globalValues {
			s.programWords[i] = int32(value)
		}
	}
}

func (s *Session) writeProgramWord(index int, value int32) {
	if s.globalAvailable {
		word := uint16(value)
		value = int32(word)
		if s.globalValues[index] != word {
			s.globalValues[index] = word
			s.globalDirty = true
		}
	}
	s.programWords[index] = value
}

func (s *Session) flushNativeGlobal() error {
	if !s.globalDirty {
		return nil
	}
	data, err := s.globalValues.Encode(s.params.BmpKey)
	if err != nil {
		return err
	}
	if err := writeSaveAtomically(filepath.Join(s.root, "Save", "global.ini"), data); err != nil {
		return err
	}
	s.globalDirty = false
	return nil
}
