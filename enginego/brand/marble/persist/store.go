// Package persist stores portable Marble state without modifying the original
// game's files. Save payloads belong to the session, not the storage backend.
package persist

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"kizuna/enginego/core"
)

const (
	version = 1
	maxFile = 16 << 20
)

type Store struct {
	dir string
}

func New(gameDir string) Store {
	// Use a separate namespace: mixing portable saves with the executable's
	// saveXX.dat would make either runtime interpret the other's file format.
	return Store{dir: filepath.Join(gameDir, ".kizuna", "marble")}
}

type Record struct {
	Version int             `json:"version"`
	Title   string          `json:"title"`
	SavedAt time.Time       `json:"savedAt"`
	Speaker string          `json:"speaker,omitempty"`
	Text    string          `json:"text,omitempty"`
	Thumb   []byte          `json:"thumbnail,omitempty"`
	Data    json.RawMessage `json:"state"`
}

func (s Store) slotPath(index uint32) string {
	return filepath.Join(s.dir, fmt.Sprintf("slot-%03d.json", index))
}

func (s Store) Read(index uint32) (Record, error) {
	var rec Record
	if err := read(s.slotPath(index), &rec); err != nil {
		return rec, err
	}
	if rec.Version != version || len(rec.Data) == 0 {
		return rec, fmt.Errorf("marble: unsupported save schema %d", rec.Version)
	}
	return rec, nil
}

func (s Store) Write(index uint32, rec Record) error {
	rec.Version = version
	if rec.SavedAt.IsZero() {
		rec.SavedAt = time.Now()
	}
	return write(s.slotPath(index), rec)
}

func (s Store) Exists(index uint32) bool {
	return core.FileExists(s.slotPath(index))
}

func (s Store) Delete(index uint32) error {
	return os.Remove(s.slotPath(index))
}

func (s Store) Slots(indices []uint32) []core.Slot {
	out := make([]core.Slot, len(indices))
	for i, index := range indices {
		out[i].Index = index
		rec, err := s.Read(index)
		if err == nil {
			out[i].Title = rec.Title
			out[i].Summary = rec.Text
			out[i].SavedAt = rec.SavedAt.Format(time.RFC3339)
			out[i].Exists = true
		}
	}
	return out
}

func (s Store) ReadGlobal(v any) error {
	err := read(filepath.Join(s.dir, "global.json"), v)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s Store) WriteGlobal(v any) error {
	return write(filepath.Join(s.dir, "global.json"), v)
}

func read(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return err
	}
	if len(data) > maxFile {
		return fmt.Errorf("marble: save %s exceeds %d bytes", filepath.Base(path), maxFile)
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("marble: save %s: %w", filepath.Base(path), err)
	}
	return nil
}

func write(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxFile {
		return fmt.Errorf("marble: save exceeds %d bytes", maxFile)
	}
	return core.AtomicWrite(path, data)
}
