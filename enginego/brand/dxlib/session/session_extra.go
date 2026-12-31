package session

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/dxlib/persist"
	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/dxlib/script"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

// session_extra.go completes the optional interfaces and small helpers used by
// the command, save, and panel code. The split is deliberate: commands owns
// opcode translation, this file owns state transitions and host contracts.

func openBoundedFile(path string, limit int64) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("dxlib: %s is not a regular file or exceeds %d bytes", path, limit)
	}
	return os.Open(path)
}

func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if err := s.loadSlotLocked(int(slot)); err != nil {
		return s.step, err
	}
	return s.runLocked(runBudget)
}

func (s *Session) joinBacklog() string {
	var lines []string
	for _, h := range s.history {
		lines = append(lines, h.line)
	}
	return strings.Join(lines, "\n")
}

func (s *Session) saveSettings() {
	if s.saves.global == nil {
		return
	}
	s.storeOptions(&s.saves.global.Options)
	s.saves.dirty = true
}

// quickSlotFor returns the slot the next quick save should write, mirroring
// 0x42888a..0x4288c4: start at 91 and take the first free slot; when the ring
// is full the caller must shift 92..100 down and reuse 100.
func quickSlotFor(used func(int) bool) (slot int, full bool) {
	for slot = 91; slot < 100; slot++ {
		if !used(slot) {
			return slot, false
		}
	}
	if !used(100) {
		return 100, false
	}
	return 100, true
}

// quickSave writes the rolling quick-save ring the native writer implements at
// 0x428880..0x42893c. Starting at slot 91 it takes the first free slot up to
// 100; if all ten are occupied it shifts 92..100 down to 91..99 and reuses 100,
// so the ten newest quick saves are always retained. Quick load always reads 100.
func (s *Session) quickSave() error {
	slot, full := quickSlotFor(func(i int) bool { return s.saves.slots[i] })
	if full {
		for from := 92; from <= 100; from++ {
			if err := s.shiftSlot(from); err != nil {
				return err
			}
		}
	}
	if err := s.saveSlotLocked(uint32(slot), ""); err != nil {
		return err
	}
	s.saves.quickSlot = slot
	return nil
}

// shiftSlot moves one ring entry down by one index, replacing the target.
func (s *Session) shiftSlot(from int) error {
	to := from - 1
	src, err := s.slotPath(from)
	if err != nil {
		return err
	}
	dst, err := s.slotPath(to)
	if err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		// A hole in the ring (the player deleted one slot) must not abort the
		// whole quick save; the native loop simply skips files that are absent.
		if errors.Is(err, os.ErrNotExist) {
			s.forgetSlot(from)
			return nil
		}
		return err
	}
	// The thumbnail and caption moved with the file, so re-read them rather
	// than leaving the old slot's cache behind.
	s.forgetSlot(to)
	if native, err := persist.LoadSlot(dst, s.cfg.Slots.Capture); err == nil {
		s.rememberSlot(to, native)
	}
	return nil
}

// quickLoad loads the newest quick save. The ring always fills the lowest
// free slot from 91 upward and shifts down when full, so the newest file is
// the highest-numbered existing slot in 91..100. Scanning instead of trusting
// an in-memory cursor means a quick save from a previous session is still
// found after the app restarts (the original behaves the same).
func (s *Session) quickLoad() error {
	slot := -1
	for i := 100; i >= 91; i-- {
		path, err := s.slotPath(i)
		if err != nil {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			slot = i
			break
		}
	}
	if slot < 0 {
		return nil
	}
	s.saves.quickSlot = slot
	return s.loadSlotLocked(slot)
}

func (s *Session) composeScene(scene layers.Scene) (*image.RGBA, error) {
	return s.gfx.Raster(scene)
}

// scriptText parses an auxiliary script table (e.g. _MAP) using the title key
// discovered during Open. It returns only the operand string pool.
func (s *Session) scriptText(name string) ([]string, error) {
	raw, err := s.pack.Read(resource.Scripts, name)
	if err != nil {
		return nil, err
	}
	prog, err := script.Parse(raw, []byte(s.scriptKey))
	if err != nil {
		return nil, err
	}
	return prog.Text, nil
}

func (s *Session) showStatus(args []byte) (bool, error) {
	if s.edition != "pure-goddess" {
		return false, nil
	}
	// The status button and opcode 0x34 share this screen. Opening it while
	// a panel is already up would stack modals, so the native handler first
	// returns to the scenario step.
	if s.panel.kind == panelStatus {
		return true, nil
	}
	s.closeIfPanel()
	s.setPanel(panelStatus)
	s.step = core.StepAwaitSelect
	s.dirty()
	return true, nil
}

// calendar grid in STAT_BASE2: seven weekday columns, five rows. The
// calendar cells are the pink "no event" paper; the values drawn on them are
// the due-date marks, which the script drives through the A-family words and
// the 0x34 command.
var calendarCols = [7][2]int{{432, 491}, {493, 550}, {552, 609}, {611, 668}, {670, 727}, {729, 786}, {788, 845}}
var calendarRows = [5][2]int{{216, 303}, {305, 392}, {394, 481}, {483, 570}, {572, 659}}

// statusDueVariables are the five heroine due-date slots SMAIN fills at the
// start of each day: E7680, E7936, E8192, E8448 and E8704, one 256-word slot
// apart. A zero means "not pregnant"; 1..31 is an absolute story day.
var statusDueVariables = [5]int{0x1e00, 0x1f00, 0x2000, 0x2100, 0x2200}

// paintStatus draws the PURE_GODDESS status screen. The native handler
// (0x421e38 for the values, 0x418d50 for the opening) blits STAT_BASE2 over
// the captured backdrop, then the header STAT_HT. STAT_BASE on its own is
// only the translucent backdrop: drawing it as the panel background leaves
// the live scene visible behind the text, which is what made the screen look
// unfinished.
//
// The calendar is a real grid: day 1 sits in the last column of the first
// row (the story starts on a Saturday), and the day cells hold the due-date
// plates (DAY_nn) of every heroine whose expectant date is that day. The
// script has already set those cells before it issues 0x34, so the plates the
// painter places are the engine's view of the A-bank words. Without a valid
// day the screen still opens (the native always shows the calendar) with an
// empty cell set.
func (s *Session) paintStatus(f *layers.Frame) {
	if _, ok := s.pack.Stat(resource.Graphics, "STAT_BASE2"); ok {
		f.Scene.Background("STAT_BASE2")
	} else if _, ok := s.pack.Stat(resource.Graphics, "STAT_BASE"); ok {
		f.Scene.Background("STAT_BASE")
	} else {
		f.Scene.Background(s.visual.background)
		return
	}
	f.Text = f.Text[:0]
	// STAT_HT is the small header strip (56x86); its ink cluster is the
	// heart at (35,1)-(54,22), so the sprite sits at the top-right of the
	// calendar frame, where the original blits it beside the date header.
	if _, ok := s.pack.Stat(resource.Graphics, "STAT_HT"); ok {
		f.Add(layers.Sprite("STAT_HT", calendarCols[6][1]-56, calendarRows[0][0]-86))
	}
	// Due dates. SMAIN precomputes one absolute day number per heroine at the
	// start of every day (E7680/E7936/E8192/E8448/E8704 = E30..E34 - 1, each in
	// its own 256-word slot, only when the matching C flag says the heroine is
	// pregnant). Those are exactly the numbers the calendar shows, so the
	// engine reads the same slots instead of inventing its own countdown: the
	// screen then agrees with the script that decides when the birth scene fires.
	for _, id := range statusDueVariables {
		v, ok := s.vm.Var(id)
		if !ok || v < 1 || v > 31 {
			continue
		}
		name := fmt.Sprintf("DAY_%02d", v)
		wh, ok := s.assetDimensions(name)
		if !ok {
			continue
		}
		pos := calendarDayCell(int(v))
		f.Add(layers.Sprite(name, pos.X-wh.X/2, pos.Y-wh.Y/2))
	}
}

// calendarDayCell maps a 1-based day number to the centre of its grid cell.
// The art's first row begins on Saturday, so day 1 and 2 sit in the last two
// columns and every later row starts at Monday (column 0). The topmost row
// also holds the weekday header, and the 31 cells cover rows 1..5.
func calendarDayCell(day int) image.Point {
	if day < 1 {
		day = 1
	}
	row, col := 0, 0
	switch {
	case day <= 2:
		row, col = 0, day+4
	default:
		row, col = (day-3)/7+1, (day-3)%7
	}
	if row >= len(calendarRows) {
		row = len(calendarRows) - 1
	}
	y0, y1 := calendarRows[row][0], calendarRows[row][1]
	x0, x1 := calendarCols[col][0], calendarCols[col][1]
	return image.Pt((x0+x1)/2, (y0+y1)/2)
}

// paintInfo draws the L-PHONE date plate (native entry 0x418d50). DAY_%02d is a
// round 104x99 card whose *art already contains the day digit* (DAY_01 and
// DAY_02 differ only in the 19x27 digit area at (42,42)), so the card is drawn
// on its own: blitting SYS_VWNUM over it would paint a second, unrelated digit
// strip on top of the card's own number.
//
// The plate is anchored to the bottom-right corner of the canvas, 16px in from
// the edges, which is where the phone's date stamp sits in the shipped art.
// There is no _CONFIG field for it; the native layout routine hardcodes the
// corner relative to the canvas size.
func (s *Session) paintInfo(f *layers.Frame) {
	if s.infoDay < 1 || s.infoDay > 31 {
		return
	}
	name := fmt.Sprintf("DAY_%02d", s.infoDay)
	plate, ok := s.assetDimensions(name)
	if !ok {
		return
	}
	at := image.Pt(s.cfg.Size.X-16-plate.X, s.cfg.Size.Y-16-plate.Y)
	f.Add(layers.Sprite(name, at.X, at.Y))
}

// paintInfoOverlay is the always-on day plate drawn over the scenario view
// while 0x34 mode 1 is active (the modal panel routes to paintInfo itself).
func (s *Session) paintInfoOverlay(f *layers.Frame) {
	if !s.infoVisible {
		return
	}
	s.paintInfo(f)
}

// showInfo opens the information window on the current day. Opcode 0x34 mode
// 1 shows the plate; the 0x2c scene title supplies its caption.
func (s *Session) showInfo(day int, text string) {
	s.infoDay, s.infoText, s.infoVisible = day, text, true
	s.setPanel(panelInfo)
	s.dirty()
}

func slotLabel(i int) string { return "セーブデータ " + strconv.Itoa(i+1) }
