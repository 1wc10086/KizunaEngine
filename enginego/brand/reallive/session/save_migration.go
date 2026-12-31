package session

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Copy the old per-install private files once. Keep both directories intact
// if a slot already exists and avoid bringing back slots the player deletes
// from the new directory on a later launch.
func migratePrivateSaves(oldDir, newDir string) error {
	return migrateSaves(oldDir, newDir, ".kizuna-private-saves-imported")
}

func migrateSaves(oldDir, newDir, markerName string) error {
	marker := filepath.Join(newDir, markerName)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(oldDir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, dir := range []string{filepath.Join(oldDir, "savedata"), oldDir} {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				continue
			}
			name := entry.Name()
			slot, isSlot := saveSessionSlotIndex(name)
			if strings.HasPrefix(name, "slot") && strings.HasSuffix(name, ".sav") {
				digits := strings.TrimSuffix(strings.TrimPrefix(name, "slot"), ".sav")
				value, err := strconv.ParseUint(digits, 10, 31)
				slot, isSlot = uint32(value), err == nil
			}
			if isSlot {
				present, err := gameSlotExists(newDir, slot)
				if err != nil {
					return err
				}
				if present {
					continue
				}
				if strings.HasPrefix(name, "slot") {
					name = fmt.Sprintf("slot%03d.sav", slot)
				} else {
					name = fmt.Sprintf("save%03d.sav", slot)
				}
			} else if name != "global.sav" && name != "settings.dat" {
				continue
			}
			if err := copySaveIfAbsent(filepath.Join(dir, entry.Name()), filepath.Join(newDir, name)); err != nil {
				return err
			}
		}
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(marker, nil, 0o644)
}

func gameSlotExists(dir string, slot uint32) (bool, error) {
	for _, name := range []string{
		fmt.Sprintf("save%03d.sav", slot), fmt.Sprintf("%04d.sav", slot),
		fmt.Sprintf("slot%03d.sav", slot), fmt.Sprintf("slot%d.sav", slot),
	} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			return err == nil, err
		}
	}
	return false, nil
}

func copySaveIfAbsent(src, dst string) error {
	input, err := os.Open(src)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// Shared Android storage does not generally support hard links. Use
	// exclusive creation so migration cannot overwrite a competing save.
	output, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	if err := errors.Join(copyErr, output.Close()); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}
