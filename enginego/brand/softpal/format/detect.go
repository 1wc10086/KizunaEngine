package format

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

// FindGameRoot accepts an installation directory or its immediate parent.
// Both the engine launcher and library use this rule so they agree on the
// resource directory even when the installation is in a wrapper folder.
func FindGameRoot(root string) (string, bool) {
	if IsGameRoot(root) {
		return root, true
	}
	children, err := os.ReadDir(root)
	if err != nil {
		return "", false
	}
	for _, child := range children {
		if child.IsDir() {
			candidate := filepath.Join(root, child.Name())
			if IsGameRoot(candidate) {
				return candidate, true
			}
		}
	}
	return "", false
}

// IsGameRoot checks a single directory without scanning child directories.
func IsGameRoot(root string) bool {
		pac := gamePath(root, "data.pac")
	if pacHasScript(pac) {
		return true
	}
	loose := gamePath(root, "Script.src")
	if !IsFile(loose) {
		return false
	}
	head, err := ReadRange(loose, 0, 12)
	return err == nil && string(head[:4]) == "Sv20" && (IsFile(pac) || IsFile(gamePath(root, "archive.dat")))
}

func pacHasScript(path string) bool {
	if !IsFile(path) {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false
	}

	// An archive-only distribution can ship the INI and archive list inside
	// PACs. Read just the Script.src bucket and the matching header, so a
	// game library scan never reads an unrelated archive's payload.
	var header [PacRecordBase]byte
	if _, err := file.ReadAt(header[:], 0); err != nil || string(header[:4]) != "PAC " {
		return false
	}
	const bucket = PacBucketTableOffset + int('S')*8
	first := int64(binary.LittleEndian.Uint32(header[bucket:]))
	count := int64(binary.LittleEndian.Uint32(header[bucket+4:]))
	end := int64(PacRecordBase) + (first+count)*PacRecordSize
	if end > info.Size() {
		return false
	}

	var key PacKey
	copy(key[:], "SCRIPT.SRC")
	var record [PacRecordSize]byte
	for offset := int64(PacRecordBase) + first*PacRecordSize; offset < end; offset += PacRecordSize {
		if _, err := file.ReadAt(record[:], offset); err != nil {
			return false
		}
		if PacKey(record[:PacKeySize]) != key {
			continue
		}
		size := int64(binary.LittleEndian.Uint32(record[32:]))
		start := int64(binary.LittleEndian.Uint32(record[36:]))
		var scriptHeader [12]byte
		if size < int64(len(scriptHeader)) || start < end || start+size > info.Size() {
			return false
		}
		_, err := file.ReadAt(scriptHeader[:], start)
		return err == nil && string(scriptHeader[:4]) == "Sv20"
	}
	return false
}

// gamePath preserves an exact disk match, then resolves a case-insensitive
// filename for installs copied from Windows onto case-sensitive storage.
func gamePath(dir, name string) string {
	exact := filepath.Join(dir, name)
	if IsFile(exact) {
		return exact
	}
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.EqualFold(entry.Name(), name) {
				return filepath.Join(dir, entry.Name())
			}
		}
	}
	return exact
}
