package session

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	res "kizuna/enginego/brand/fvp/resource"
	rf "kizuna/enginego/brand/fvp/rfvpsave"
	"kizuna/enginego/core"
)

// Native saves carry rfvp's standard prefix and RFVS state plus an optional
// prefix extension for Kizuna state outside the reference's V1 schema.
type slotExtension struct {
	Flags           []byte
	Volatile        []valueDTO
	History         []historyDTO
	CurrentTextSlot int32
	TextWaitThreads [32]uint32
	ThumbW, ThumbH  int32
	Containers      *res.MotionContainersSnapshot
	Snow            []res.SnowSnapshot
	Timers          []res.TimerSnapshot
	SlotTimers      *res.SlotTimerManager
}

func (s *Session) nativeSlotPath(slot uint32) string {
	return filepath.Join(s.dataDir, "save", fmt.Sprintf("rfvp_s%03d.bin", slot))
}

func (s *Session) slotCandidates(slot uint32) []string {
	dir := filepath.Join(s.dataDir, "save")
	return []string{s.nativeSlotPath(slot), s.slotPath(slot),
		filepath.Join(dir, fmt.Sprintf("s%03d.bin", slot)), filepath.Join(dir, fmt.Sprintf("s%d.bin", slot))}
}

func (s *Session) resolveSlot(slot uint32) string {
	for _, path := range s.slotCandidates(slot) {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return s.nativeSlotPath(slot)
}

func (s *Session) buildSlot(snap snapshotDTO, now time.Time) ([]byte, error) {
	var extras bytes.Buffer
	e := slotExtension{Flags: snap.FlagsBitmap, Volatile: snap.GlobalsVolatile, History: snap.History,
		CurrentTextSlot: snap.CurrentTextSlot, TextWaitThreads: snap.TextWaitThreads, ThumbW: snap.ThumbW, ThumbH: snap.ThumbH,
		Containers: snap.MotionContainers, Snow: snap.Snows, Timers: snap.Timers, SlotTimers: snap.SlotTimers}
	if err := gob.NewEncoder(&extras).Encode(e); err != nil {
		return nil, err
	}
	h := rf.Header{Time: now, Title: snap.Title, Scene: snap.SceneTitle, Content: snap.Content}
	return rf.EncodeSlot(h, s.parser.NLS, s.captureThumbnailLocked(), extras.Bytes(), s.nativeSnapshot(snap))
}

func (s *Session) readSlot(data []byte) (snapshotDTO, error) {
	if bytes.HasPrefix(data, []byte(saveMagic+"\n")) {
		return decodeSnapshotFile(data)
	}
	h, err := rf.ReadHeader(bytes.NewReader(data), s.parser.NLS)
	if err != nil {
		return snapshotDTO{}, err
	}
	native, err := rf.DecodeSlot(data)
	if err != nil {
		return snapshotDTO{}, err
	}
	snap, err := s.importedSnapshot(h, native)
	if err != nil {
		return snapshotDTO{}, err
	}
	if data := rf.SlotExtension(data); len(data) > 0 {
		var extra slotExtension
		if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&extra); err != nil {
			return snapshotDTO{}, fmt.Errorf("fvp: read slot extension: %w", err)
		}
		snap.FlagsBitmap, snap.GlobalsVolatile, snap.History = extra.Flags, extra.Volatile, extra.History
		snap.CurrentTextSlot, snap.TextWaitThreads = extra.CurrentTextSlot, extra.TextWaitThreads
		snap.ThumbW, snap.ThumbH = extra.ThumbW, extra.ThumbH
		snap.MotionContainers, snap.Snows, snap.Timers = extra.Containers, extra.Snow, extra.Timers
		snap.SlotTimers = extra.SlotTimers
	}
	return snap, nil
}

func (s *Session) captureThumbnailLocked() []byte {
	width, height := int(s.world.ThumbW), int(s.world.ThumbH)
	if width <= 0 || height <= 0 || width > 200 || height > 150 {
		return nil
	}
	thumb := make([]byte, width*height*4)
	// SaveUI can request a thumbnail on the very first tick. In that case
	// render the scene once; subsequent saves use the frame actually shown.
	fw, fh := s.info.Width, s.info.Height
	if len(s.framePixels) != fw*fh*4 {
		if fw < 1 || fh < 1 {
			return thumb
		}
		s.updateTextSurfacesLocked()
		scratch := make([]byte, fw*fh*4)
		for i := 3; i < len(scratch); i += 4 {
			scratch[i] = 255
		}
		runs, seq, feedback := s.textRuns, s.composeSeq, s.wantsPrevFrame
		s.textRuns, s.composeSeq = nil, 0
		s.drawPrimsLocked(scratch, fw, fh, nil)
		s.textRuns, s.composeSeq, s.wantsPrevFrame = runs, seq, feedback
		resizeThumbnail(thumb, width, height, scratch, fw, fh)
		return thumb
	}
	resizeThumbnail(thumb, width, height, s.framePixels, fw, fh)
	return thumb
}

func resizeThumbnail(thumb []byte, width, height int, pixels []byte, fw, fh int) {
	image := res.Image{Width: fw, Height: fh, RGBA: pixels}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			color := sampleLinear(&image, (float64(x)+0.5)*float64(fw-1)/float64(width),
				(float64(y)+0.5)*float64(fh-1)/float64(height))
			idx := (y*width + x) * 4
			copy(thumb[idx:idx+4], color[:])
		}
	}
}

func (s *Session) readThumbnail(slot uint32) *res.Image {
	w, h := int(s.world.ThumbW), int(s.world.ThumbH)
	if w <= 0 || h <= 0 || w > 200 || h > 150 {
		return nil
	}
	path := s.resolveSlot(slot)
	if !strings.HasSuffix(path, ".bin") {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := rf.ReadHeader(f, s.parser.NLS); err != nil {
		return nil
	}
	pixels := make([]byte, w*h*4)
	if _, err := io.ReadFull(f, pixels); err != nil {
		return nil
	}
	return &res.Image{Width: w, Height: h, RGBA: pixels}
}

func writeSaveAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".fvp-save-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func (s *Session) nativeGlobalPath() string { return filepath.Join(s.dataDir, "save", "rfvp_global.bin") }

type globalStamp struct {
	variables, flags                       uint64
	readCount                              int
	thumbW, thumbH, cursor, render, fontID int32
	firstFrame, closeImmediate             bool
}

func (s *Session) globalStampLocked() globalStamp {
	w := s.world
	return globalStamp{
		variables: w.Globals.VolatileRevision, flags: w.Flags.Revision, readCount: len(w.ReadedText),
		thumbW: w.ThumbW, thumbH: w.ThumbH, cursor: w.CursorIndex, render: w.RenderFlag, fontID: w.FontCurrentID,
		firstFrame: w.IsFirstFrame, closeImmediate: w.CloseImmediate,
	}
}

func (s *Session) captureGlobalLocked() rf.Global {
	w := s.world
	bitmap := make([]uint32, readBitmapWords)
	for addr := range w.ReadedText {
		if addr/32 < uint32(len(bitmap)) {
			bitmap[addr/32] |= 1 << (addr % 32)
		}
	}
	font, _ := w.FontNameByID(w.FontCurrentID)
	return rf.Global{Version: 1, NonVolatile: uint16(len(w.Globals.NonVolatile)), Volatile: uint16(len(w.Globals.Volatile)),
		Globals: toRFValues(valuesToDTOs(w.Globals.Volatile)), Flags: w.Flags.SnapshotMap(), Read: bitmap,
		ThumbW: uint32(w.ThumbW), ThumbH: uint32(w.ThumbH), Cursor: uint32(w.CursorIndex), Render: w.RenderFlag,
		FirstFrame: w.IsFirstFrame, CloseImmediate: w.CloseImmediate, FontID: w.FontCurrentID, Font: font}
}

func writeNativeGlobal(path string, state rf.Global) error {
	data, err := rf.EncodeGlobal(state)
	if err == nil {
		err = writeSaveAtomically(path, data)
	}
	return err
}

func (s *Session) finishGlobalWriteLocked(err error) {
	s.globalWrite = nil
	if err != nil {
		s.globalHasSaved = false
		core.Logf("fvp: write rfvp global: %v", err)
	}
}

func (s *Session) checkpointGlobalLocked(now time.Time, wait bool) error {
	if s.world == nil || s.dataDir == "" {
		return nil
	}
	if !wait && now.Before(s.globalNextCheck) {
		return nil
	}
	// Only one snapshot may write at a time. An older background write must
	// finish before the lifecycle checkpoint commits a newer snapshot.
	s.globalNextCheck = now.Add(2 * time.Second)
	if s.globalWrite != nil {
		if wait {
			s.finishGlobalWriteLocked(<-s.globalWrite)
		} else {
			select {
			case err := <-s.globalWrite:
				s.finishGlobalWriteLocked(err)
			default:
				return nil
			}
		}
	}
	stamp := s.globalStampLocked()
	if s.globalHasSaved && s.globalSaved == stamp {
		return nil
	}
	path, state := s.nativeGlobalPath(), s.captureGlobalLocked()
	s.globalSaved, s.globalHasSaved = stamp, true
	if wait {
		err := writeNativeGlobal(path, state)
		s.finishGlobalWriteLocked(err)
		return err
	}
	done := make(chan error, 1)
	s.globalWrite = done
	go func() {
		done <- writeNativeGlobal(path, state)
	}()
	return nil
}

// Checkpoint flushes the current game's system settings before Android can
// terminate its background process, without advancing the script.
func (s *Session) Checkpoint() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkpointGlobalLocked(time.Now(), true)
}

func (s *Session) loadNativeGlobalLocked() bool {
	data, err := os.ReadFile(s.nativeGlobalPath())
	if err != nil {
		return false
	}
	state, err := rf.DecodeGlobal(data)
	if err != nil {
		core.Logf("fvp: read rfvp global: %v", err)
		return false
	}
	w := s.world
	if int(state.NonVolatile) != len(w.Globals.NonVolatile) || int(state.Volatile) != len(w.Globals.Volatile) {
		core.Logf("fvp: global counts differ: saved %d/%d, current %d/%d",
			state.NonVolatile, state.Volatile, len(w.Globals.NonVolatile), len(w.Globals.Volatile))
	}
	w.Globals.RestoreVolatile(valuesFromDTOs(fromRFValues(state.Globals)))
	w.Flags.RestoreMap(state.Flags)
	clear(w.ReadedText)
	for _, addr := range readAddresses(state.Read) {
		w.ReadedText[addr] = true
	}
	if state.ThumbW >= 20 && state.ThumbW <= 200 && state.ThumbH >= 15 && state.ThumbH <= 150 {
		w.ThumbW, w.ThumbH = int32(state.ThumbW), int32(state.ThumbH)
	}
	w.CursorIndex, w.RenderFlag = int32(state.Cursor), state.Render
	w.IsFirstFrame, w.CloseImmediate = state.FirstFrame, state.CloseImmediate
	w.FontCurrentID = state.FontID
	for i, name := range w.FontNames {
		if state.Font == name {
			w.FontCurrentID = int32(i)
			break
		}
	}
	return true
}
