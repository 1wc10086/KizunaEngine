package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

type hotspot struct {
	Hit, Source image.Rectangle
	Destination image.Point
	Extended    bool
	// Sprite marks the `$` form: the executable blits a graphic at the hit
	// rectangle instead of a source crop, and the leading token is a mode
	// digit rather than a rectangle marker. See readHotspot.
	Sprite bool
	Mode   int
}

// MAP rectangles are inclusive. A # record separates its source crop and
// destination from the screen hit box; some crops lie outside 800×600.
//
// Four record forms ship in this family. The first character selects the form,
// and the executable's loader (L004? MAP reader) branches on it:
//
//	*,x0,y0,x1,y1              plain hit box, no source crop
//	#,x0,y0,x1,y1,sx0,sy0,sx1,sy1,dx,dy   hit box + source crop + destination
//	$,mode,x0,y0,x1,y1,...     sprite button; leading digit is the draw mode
//
// `$` rows carry a variable number of coordinates because the loader reads
// them on demand (two per loop iteration) and stops when the row ends. The
// shipped EXECUTIVE table uses exactly six coordinates plus the mode digit.
func readMaps(data []byte) (map[string][]hotspot, error) {
	out := make(map[string][]hotspot)
	var label string
	var labelLine, count, used int
	for _, row := range script.Records(data) {
		text := strings.TrimSpace(row.Text)
		cmd := strings.ToLower(text)
		if at := strings.IndexAny(cmd, " \t"); at >= 0 {
			cmd = cmd[:at]
		}
		if text == "" || strings.HasPrefix(text, ";") || cmd == "*mark" || cmd == "@mark" {
			continue
		}
		if strings.EqualFold(text, "*end") || strings.EqualFold(text, "@end") || strings.EqualFold(text, ":end") {
			break
		}
		if name, ok := strings.CutPrefix(text, ":"); ok {
			if label != "" && count < 0 {
				return nil, fmt.Errorf("marble: MAP %s row %d is missing its hotspot count", label, labelLine)
			}
			label, labelLine = strings.ToLower(strings.TrimSpace(name)), row.Line
			if label == "" {
				return nil, fmt.Errorf("marble: MAP row %d has an empty label", row.Line)
			}
			if _, exists := out[label]; exists {
				return nil, fmt.Errorf("marble: MAP row %d has duplicate label %q", row.Line, label)
			}
			count, used = -1, 0
			continue
		}
		if label == "" {
			return nil, fmt.Errorf("marble: MAP row %d is not a map label", row.Line)
		}
		if count < 0 {
			n, err := strconv.Atoi(text)
			if err != nil || n < 0 || n > 128 {
				return nil, fmt.Errorf("marble: MAP %s row %d has an invalid hotspot count", label, row.Line)
			}
			count = n
			out[label] = make([]hotspot, count)
			continue
		}
		hot, err := readHotspot(text)
		if err != nil {
			return nil, fmt.Errorf("marble: MAP %s row %d: %w", label, row.Line, err)
		}
		// Original lookup seeks by label and reads only that label's declared
		// slots. Extra valid rows don't become buttons on this or the next
		// table; short tables keep their reserved indices unclickable.
		if used < count {
			out[label][used] = hot
			used++
		}
	}
	if label != "" && count < 0 {
		return nil, fmt.Errorf("marble: MAP %s row %d is missing its hotspot count", label, labelLine)
	}
	return out, nil
}

// readHotspot parses one MAP rectangle row. The first field is the form
// marker: `*` and `#` carry inclusive screen rectangles, and `$` carries a
// hexadecimal availability flag glued to the marker ($F00,...) followed by
// coordinate pairs.
func readHotspot(row string) (hotspot, error) {
	f := fields(row)
	if len(f) < 5 {
		return hotspot{}, fmt.Errorf("invalid hotspot record")
	}
	marker := f[0][:1]
	switch marker {
	case "*", "#":
		if len(f) != 5 && len(f) != 11 || marker == "#" && len(f) != 11 {
			return hotspot{}, fmt.Errorf("invalid hotspot record")
		}
	case "$":
		// `$flag,x0,y0,...`: the loader consumes coordinate pairs until the
		// record ends. Require at least one pair beyond the flag field.
		if len(f) < 3 || (len(f)-1)%2 != 0 {
			return hotspot{}, fmt.Errorf("invalid sprite hotspot record")
		}
	default:
		return hotspot{}, fmt.Errorf("invalid hotspot record")
	}
	var xy [10]int
	flag := 0
	if marker == "$" {
		// The leading field is a hexadecimal availability flag (F00, 0F0,
		// 100, ...) rather than a coordinate: each digit names a system
		// register whose bit gates the button.
		n, err := strconv.ParseInt(strings.TrimSpace(f[0][1:]), 16, 32)
		if err != nil || n < 0 || n > 0xFFF {
			return hotspot{}, fmt.Errorf("invalid sprite hotspot flag %q", f[0])
		}
		flag = int(n)
	}
	coords := f[1:]
	for i, value := range coords {
		n, err := integer(value)
		if err != nil || n < -32768 || n > 32767 {
			return hotspot{}, fmt.Errorf("invalid hotspot coordinate %q", value)
		}
		xy[i] = n
	}
	if marker == "$" {
		// Sprite rows carry a destination point and a source crop, not a
		// screen rectangle: `$flag,dx,dy,sx0,sy0,sx1,sy1`. The shipped
		// EXECUTIVE character-select table confirms it — reading the six
		// numbers as two rectangles makes every row reversed, while
		// dest+crop yields a valid 287x150 (or similar) tile for all six.
		// The hit box is the tile the blit occupies at the destination.
		if len(coords) != 6 {
			return hotspot{}, fmt.Errorf("invalid sprite hotspot record")
		}
		src := image.Rect(xy[2], xy[3], xy[4]+1, xy[5]+1)
		if src.Dx() <= 0 || src.Dy() <= 0 {
			return hotspot{}, fmt.Errorf("reversed sprite crop")
		}
		at := image.Pt(xy[0], xy[1])
		hit := image.Rectangle{Min: at, Max: at.Add(src.Size())}
		return hotspot{Hit: hit, Source: src, Destination: at, Extended: true, Sprite: true, Mode: flag}, nil
	}
	if xy[0] > xy[2] || xy[1] > xy[3] || len(f) == 11 && (xy[4] > xy[6] || xy[5] > xy[7]) {
		return hotspot{}, fmt.Errorf("reversed hotspot rectangle")
	}
	box := image.Rect(xy[0], xy[1], xy[2]+1, xy[3]+1).Intersect(image.Rect(0, 0, stage.Width, stage.Height))
	hot := hotspot{Hit: box, Source: box, Destination: box.Min}
	if len(f) == 11 {
		hot.Source = image.Rect(xy[4], xy[5], xy[6]+1, xy[7]+1)
		hot.Destination = image.Pt(xy[8], xy[9])
		hot.Extended = true
	}
	return hot, nil
}

type selection struct {
	Mode  string
	Map   string
	Rows  []script.Choice
	Hot   []image.Rectangle
	Title bool
}

func (s *Session) returnToTitle() (core.Step, error) {
	// In the original return-to-title dispatcher the outgoing script and
	// pending selections are discarded, then STITLE is loaded from its start.
	s.saveRecording()
	if err := s.writeProgress(); err != nil {
		return s.step, err
	}
	if _, ok := s.packs.Stat(resource.Script, "stitle"); ok {
		return s.startLocked("stitle")
	}
	return s.startLocked("main")
}

func (s *Session) findTitleMap() string {
	// STITLE is the normal entry; the original interpreter can also build
	// the title directly from MAIN when there is no separate title scenario.
	for _, name := range []string{"stitle", "main"} {
		data, err := s.scriptBytes(name)
		if err != nil {
			continue
		}
		isTitle := name == "stitle"
		for _, record := range script.Records(data) {
			line := strings.TrimSpace(record.Text)
			if strings.EqualFold(strings.ReplaceAll(line, " ", ""), "!S000=3") {
				isTitle = true
			}
			end := strings.IndexAny(line, " \t")
			if isTitle && end >= 0 && strings.EqualFold(strings.TrimLeft(line[:end], "*@"), "clickmap") {
				return strings.ToLower(strings.TrimSpace(line[end:]))
			}
		}
	}
	return ""
}

func (s *Session) openSelection(mode, mapName string) error {
	all, pending := s.vm.Pending()
	if !pending {
		return fmt.Errorf("%s has no pending branch", mode)
	}
	mapName = strings.ToLower(strings.TrimSpace(mapName))
	sel := selection{Mode: mode, Map: mapName, Title: mode == "clickmap" && mapName != "" && mapName == s.titleMap}
	s.keyboardItem = -1
	if mode == "clickmap" {
		hots := s.maps[mapName]
		if len(hots) == 0 {
			return fmt.Errorf("missing MAP table %q", mapName)
		}
		for _, box := range hots {
			sel.Hot = append(sel.Hot, box.Hit)
		}
		for _, row := range all {
			// The script may define unused arms (BYOUTOU puts a fifth arm in
			// its four-button title). They have no hit target or keyboard index.
			if row.Available && row.Index >= 0 && row.Index < len(hots) && !hots[row.Index].Hit.Empty() {
				sel.Rows = append(sel.Rows, row)
			}
		}
		s.step = core.StepAwaitSelect
		if sel.Title {
			s.step = core.StepAwaitTitle
		}
	} else {
		for _, row := range all {
			if row.Available {
				sel.Rows = append(sel.Rows, row)
			}
		}
		// Text choices are positioned by the VM, not centered by a Flutter
		// list. S020/S021 reserve space for the optional gauge and textbox.
		x0, x1 := s.reg("S020"), s.reg("S021")
		if x1 <= x0 || x0 < 0 || x1 > stage.Width {
			x0, x1 = 220, 580
			if s.edition.NativeConfig != nil {
				x0, x1 = x0-s.edition.ChoiceExpand, x1+s.edition.ChoiceExpand
			}
		}
		// L0042F5B0 draws its choice plate inside a distinct input row.
		h := s.edition.ChoicePitch
		top := s.edition.ChoiceY - len(sel.Rows)*h/2
		if s.edition.NativeConfig == nil && s.reg("S004") != 0 {
			top = 408 - len(sel.Rows)*22
		}
		for i := range sel.Rows {
			y := top + i*h
			sel.Hot = append(sel.Hot, image.Rect(x0, y, x1, y+h))
		}
		s.step = core.StepAwaitChoice
	}
	if len(sel.Rows) == 0 {
		return fmt.Errorf("%s has no enabled hit target", mode)
	}
	s.selection = sel
	if s.settings().CeaseSkip {
		s.skipBlocked = true
	}
	s.revealAll()
	s.rememberCheckpoint()
	s.dirty()
	return nil
}

func (s *Session) choiceIndexAt(pt image.Point) int {
	for i, row := range s.selection.Rows {
		j := i
		if s.selection.Mode == "clickmap" {
			j = row.Index
		}
		if j >= 0 && j < len(s.selection.Hot) && pt.In(s.selection.Hot[j]) {
			return row.Index
		}
	}
	return -1
}

func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.step != core.StepAwaitChoice {
		return nil
	}
	out := make([]core.Choice, len(s.selection.Rows))
	for i, row := range s.selection.Rows {
		out[i] = core.Choice{Name: choiceText(row), Value: int32(row.Index)}
	}
	return out
}

func choiceText(row script.Choice) string {
	if row.Text != "" {
		return row.Text
	}
	return row.Label
}

func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index >= uint32(len(s.selection.Rows)) {
		return s.step, fmt.Errorf("marble: invalid choice %d", index)
	}
	s.clock.sample(timeNow(), 0)
	return s.selectLocked(s.selection.Rows[index].Index)
}

func (s *Session) selectLocked(index int) (core.Step, error) {
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.ui.kind != panelNone || len(s.selection.Rows) == 0 {
		return s.step, nil
	}
	if err := s.vm.Select(index); err != nil {
		return s.step, err
	}
	s.recordBranch(index)
	s.selection = selection{}
	s.keyboardItem = -1
	s.hidden = false
	s.step = core.StepContinue
	s.dirty()
	return s.pump(defaultBudget)
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.selection.Title || s.ui.kind != panelNone {
		return nil
	}
	out := make([]core.TitleMenuItem, 0, len(s.selection.Rows))
	for _, row := range s.selection.Rows {
		j := row.Index
		hot := s.selection.Hot[j]
		// Empty labels denote artwork-only buttons; the order differs across
		// releases, so inventing a text label can misidentify (for example) Exit.
		label := choiceText(row)
		// Non-standard keys keep host quit confirmation out of the game's
		// own title branch. The VM alone decides what a button means.
		out = append(out, core.TitleMenuItem{Key: strconv.Itoa(j), Label: label, X: int32(hot.Min.X), Y: int32(hot.Min.Y), Width: uint32(hot.Dx()), Height: uint32(hot.Dy()), Enabled: true})
	}
	return out
}

func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.selection.Title {
		return s.step, nil
	}
	i, err := strconv.Atoi(key)
	if err != nil {
		return s.step, fmt.Errorf("marble: invalid title item %q", key)
	}
	s.clock.sample(timeNow(), 0)
	return s.selectLocked(i)
}
