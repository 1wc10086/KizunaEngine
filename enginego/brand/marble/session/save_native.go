package session

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/persist"
	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

// A portable save on the same slot shadows the imported view. Re-read at load
// time rather than caching session state indefinitely: a desktop installation
// may have updated the native file since the slot list was first shown.
func (s *Session) nativeSlot(id uint32) (persist.NativeSlot, error) {
	return persist.ReadNativeSlot(s.root, id)
}

func (s *Session) slotAvailable(id uint32) bool {
	if s.store.Exists(id) {
		return true
	}
	_, err := s.nativeSlot(id)
	return err == nil
}

func portableOrNativeError(portable, native error) error {
	if errors.Is(portable, os.ErrNotExist) && !errors.Is(native, os.ErrNotExist) {
		return native
	}
	return portable
}

// nativeCursor validates a byte offset recorded by the original executable.
// A native save always refers to the base CP932 NUL stream. When a patch
// shadows that entry, the offset must be projected onto the active record
// only if the record layout and control flow are structurally identical.
// Guessing a translated offset would resume in the middle of a record.
func (s *Session) nativeCursor(vm *script.Machine, file string, offset int) (script.Cursor, error) {
	data, err := s.scriptBytes(file)
	if err != nil {
		return script.Cursor{}, err
	}
	base, baseErr := s.packs.ReadBaseScript(file)
	switch {
	case baseErr == nil:
		// Prefer the original stream whenever it is available; this also
		// covers an ASCII replacement patch that happens to look native.
		return vm.NativeCursorFrom(file, offset, base)
	case !errors.Is(baseErr, os.ErrNotExist):
		return script.Cursor{}, baseErr
	case !script.TranslatedRecords(data):
		return vm.NativeCursor(file, offset)
	case offset == 0:
		// Every representation starts its first record at zero, so the native
		// cursor at a scenario start is safe without an original stream.
		return vm.NativeCursor(file, 0)
	default:
		return script.Cursor{}, fmt.Errorf("marble: native save offset %s:%d cannot be mapped onto a translated scenario without its original base", file, offset)
	}
}

func (s *Session) loadNativePosition(src persist.NativeSlot) (core.Step, error) {
	// Interpret the shared value/flag banks, then validate each script offset
	// against the installed pack before exchanging the active interpreter.
	vm := script.New(s.scriptBytes)
	cursor, err := s.nativeCursor(vm, src.Cursor.File, src.Cursor.Offset)
	if err != nil {
		return s.step, err
	}
	st := script.State{Cursor: cursor, Offset: cursor.Offset, Pending: -1, Random: 1,
		Vars: make(map[string]script.Value), Strings: src.Names}
	for _, ret := range src.Stack {
		c, err := s.nativeCursor(vm, ret.File, ret.Offset)
		if err != nil {
			return s.step, err
		}
		st.Stack = append(st.Stack, c)
	}
	if s.settings().Names != s.edition.Names {
		st.NameMode = 1
	}
	for i, v := range src.System {
		if v != 0 {
			st.Vars[fmt.Sprintf("S%03d", i)] = script.IntValue(int64(v))
		}
	}
	for i, v := range src.Values {
		if v != 0 {
			st.Vars[fmt.Sprintf("V%03d", i)] = script.IntValue(int64(v))
		}
		if persist.HasBit(src.Flags[:], i) {
			st.Vars[fmt.Sprintf("F%03d", i)] = script.IntValue(1)
		}
	}
	for i := range len(src.Tree) * 8 {
		if persist.HasBit(src.Tree[:], i) {
			st.Vars[fmt.Sprintf("T%04d", i)] = script.IntValue(1)
		}
	}

	v := picture{Scene: stage.Scene{Clear: 0xff000000}}
	bg := strings.ToUpper(src.Background)
	switch {
	case isSolidName(bg):
		v.Scene.Clear = solidColor(bg)
	case s.isImage(bg):
		v.Base = bg
	}
	f := fields(src.ActorSpec)
	slots := [...]int{1, 0, 2}
	if len(f) == 1 {
		slots[0] = 0
	} else if len(f) == 2 {
		slots[1] = 2
	}
	for i := 0; i < min(len(f), 3); i++ {
		if s.isImage(f[i]) {
			v.Actor[slots[i]] = f[i]
		}
	}
	bgm := ""
	if id := src.System[5]; id > 0 && id < 1000 {
		name := fmt.Sprintf("M%02d", id)
		if _, found := s.packs.Stat(resource.Music, name); found {
			bgm = name
		}
	}
	p := position{VM: st, Visual: v, Step: core.StepContinue, LastVoice: src.Voice, Caption: src.Title, Bgm: bgm,
		Clock: s.clock.now, MessageOpen: src.System[0] == 0, TextMode: src.TextMode}
	if err := s.restore(p); err != nil {
		return s.step, err
	}
	// The slot's 81920-bit read bank records what was shown up to the save. OR
	// it into the session bank the unread test consults, but only after restore
	// succeeded: a rejected slot must not leave half its history marked read.
	for i := range src.Read {
		s.native.Read[i] |= src.Read[i]
	}
	s.history, s.checkpoints, s.checkpointIndex = nil, nil, -1
	s.buildPicture()
	return s.pump(defaultBudget)
}

type slotRow struct {
	title, text       string
	at                time.Time
	thumb             image.Image
	ok, loadedPreview bool
}

// Mouse movement invalidates the panel frame. Do not read and decode twenty
// saves at that rate; populate the row cache on demand until the panel is
// reopened or a slot changes. Only the selected row needs its actual preview.
func (s *Session) panelSlot(id uint32, preview bool) slotRow {
	if s.slotRows == nil {
		s.slotRows = make(map[uint32]slotRow)
	}
	if row, ok := s.slotRows[id]; ok && (!preview || row.loadedPreview || !row.ok) {
		return row
	}
	title, text, at, thumb, ok := s.displaySlot(id, preview)
	row := slotRow{title, text, at, thumb, ok, preview}
	s.slotRows[id] = row
	return row
}

func (s *Session) displaySlot(id uint32, preview bool) (title, text string, at time.Time, thumb image.Image, ok bool) {
	if rec, err := s.store.Read(id); err == nil {
		if preview {
			thumb = slotBitmap(rec.Thumb)
		}
		return rec.Title, rec.Text, rec.SavedAt, thumb, true
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", time.Time{}, nil, false
	}
	if rec, err := s.nativeSlot(id); err == nil {
		if preview {
			thumb = rec.Thumb
		}
		return rec.Title, rec.Summary, rec.SavedAt, thumb, true
	}
	return "", "", time.Time{}, nil, false
}
