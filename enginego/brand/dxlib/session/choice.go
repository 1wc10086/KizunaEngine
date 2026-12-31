package session

import (
	"encoding/binary"
	"fmt"
	"image"
	"strings"

	"kizuna/enginego/brand/dxlib/script"
	"kizuna/enginego/brand/dxlib/stage"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

type choiceItem struct {
	label   string
	target  int
	enabled bool
}

type choiceState struct {
	items  []choiceItem
	hitmap *stage.Map
	end    int
	title  bool
}

func words(data []byte, at int) (int, error) {
	if at < 0 || at > len(data)-2 {
		return 0, fmt.Errorf("missing 16-bit operand at %d", at)
	}
	return int(binary.LittleEndian.Uint16(data[at:])), nil
}

func stringAt(p *script.Program, data []byte, at int) (string, error) {
	index, err := words(data, at)
	if err != nil {
		return "", err
	}
	if index >= len(p.Text) {
		return "", fmt.Errorf("string index %d out of range", index)
	}
	return p.Text[index], nil
}

func commandAt(p *script.Program, offset int) (script.Instr, bool) {
	// Command byte offsets are the stable identity used by labels, branch
	// tables and saves; line numbers can repeat within a choice.
	lo, hi := 0, len(p.Cmds)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if p.Cmds[mid].Off < offset {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(p.Cmds) && p.Cmds[lo].Off == offset {
		return p.Cmds[lo], true
	}
	return script.Instr{}, false
}

func (s *Session) openChoice(p *script.Program, cmd script.Instr) error {
	args := cmd.Args
	var c choiceState
	automatic := cmd.Op == 0x2a
	// A 0x21/0x22 header word is a *variable id* (getter 0x413dac at
	// 0x4123c5), whose value is a 1-based branch the native handler takes
	// immediately instead of showing the menu. 0xffff means "no default".
	// Treating the word as a map or label index would misread every plain
	// 0x21 choice: 0xffff/0xffff is the common sentinel and a small id like
	// 0x00c8 is E200, not a graphic.
	var defaultBranch int32
	if !automatic {
		if len(args) < 2 {
			return fmt.Errorf("missing choice header")
		}
		if cmd.Op == 0x22 {
			// 0x22's first header word names a _MAP block; the second byte is
			// the reserved zero the native handler consumes at 0x4123fd.
			name, err := stringAt(p, args, 0)
			if err != nil {
				return err
			}
			m, ok := s.maps[strings.ToUpper(name)]
			if !ok {
				return fmt.Errorf("unknown map %q", name)
			}
			c.hitmap = &m
			c.title = strings.EqualFold(name, "TITLE_MAP")
		} else if v, err := words(args, 0); err == nil && v != 0xffff {
			if defaultBranch, err = s.vm.VarNumber(v); err != nil {
				return err
			}
		}
		args = args[2:]
	}
	if len(args) < 3 || int(args[0]) > 20 || len(args) != 1+(int(args[0])+1)*2 {
		return fmt.Errorf("invalid selection target table")
	}
	count := int(args[0])
	c.end, _ = words(args, 1+2*count)
	if err := s.vm.BeginChoice(c.end); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		target, _ := words(args, 1+i*2)
		marker, ok := commandAt(p, target)
		if !ok || marker.Op != 0x0a || len(marker.Args) < 3 {
			return fmt.Errorf("missing choice marker at %#x", target)
		}
		// The case body starts after the marker instruction. Span is the parsed
		// extent, which is what Next advances by; Len is only the stored byte
		// count and would drift if the compiler emitted a stale length.
		item := choiceItem{target: target + marker.Span, enabled: true}
		label, _ := words(marker.Args, 0)
		if label != 0xffff {
			if label >= len(p.Text) {
				return fmt.Errorf("invalid choice label %d", label)
			}
			item.label = s.expand(p.Text[label])
		}
		condition := marker.Args[2:]
		if len(condition) > 0 && condition[0] != 0xff {
			ok, err := s.vm.Eval(condition)
			if err != nil {
				return err
			}
			item.enabled = ok
			if automatic && ok {
				return s.vm.JumpOffset(item.target)
			}
		}
		// The native handler takes the stored default branch before showing
		// anything (0x4127b4: if the resolved value is non-zero it jumps to
		// the (value-1)th branch). This is how an auto-selected choice skips
		// the menu while still honouring the per-branch conditions.
		if defaultBranch > 0 && int(defaultBranch) == i+1 && item.enabled {
			return s.vm.JumpOffset(item.target)
		}
		// Disabled branches are still kept: the native hides them from the
		// pointer hit test but keeps the row indices aligned with the branch
		// table, and a map choice must have exactly one hot zone per branch.
		// Skipping a disabled entry here shifted every later branch onto the
		// wrong hot zone (SKST's 30-map selection was the visible symptom).
		c.items = append(c.items, item)
	}
	if automatic || len(c.items) == 0 {
		return s.vm.JumpOffset(c.end)
	}
	if c.hitmap != nil && len(c.items) != len(c.hitmap.Buttons) {
		return fmt.Errorf("map has %d hot zones for %d branches", len(c.hitmap.Buttons), len(c.items))
	}
	s.choice, s.keyChoice = c, -1
	s.step = core.StepAwaitChoice
	if c.hitmap != nil {
		// A map choice is one hot-zone screen. The title map is also a map,
		// but it is reported as AwaitTitle so the host can tell the title
		// stage from a scene's location map.
		s.step = core.StepAwaitSelect
		if c.title {
			s.step = core.StepAwaitTitle
		}
	}
	s.dirty()
	return nil
}

// choiceBox lays the plain-choice list out the way the native selection
// screen does: the SYS_SEL bar is full-canvas width (1280x40), the list is
// vertically centred in the upper half of the screen above the message
// window, and each row is the bar plus a small pitch (the art already has
// the rounded ends and the translucent fill baked in). Hover selects the
// SYS_SEL2 variant, which is the same bar with the ornamental pattern.
func (s *Session) choiceBox(i int) image.Rectangle {
	if m := s.choice.hitmap; m != nil {
		return m.Buttons[i]
	}
	size, _ := s.assetDimensions("SYS_SEL")
	pitch := size.Y + 8
	total := pitch*len(s.choice.items) - 8
	y := max(0, s.cfg.Message.Box.Min.Y/2-total/2) + i*pitch
	x := (s.cfg.Size.X - size.X) / 2
	return image.Rect(x, y, x+size.X, y+size.Y)
}

// choiceLabel is the text as the script stores it. The native selection
// painter centres it inside the row using the message pitch, which is why
// the stock rows are drawn with the full 1280-wide bar and the text only
// occupies the middle.
func (s *Session) choiceLabelAt(i int, r image.Rectangle, label string) image.Point {
	width := stage.CellCount(label) * s.cfg.Message.Pitch.X
	return image.Pt(r.Min.X+(r.Dx()-width)/2, r.Min.Y+(r.Dy()-s.cfg.FontSize)/2)
}

func (s *Session) choiceAt(at image.Point) int {
	for i, item := range s.choice.items {
		if item.enabled && at.In(s.choiceBox(i)) {
			return i
		}
	}
	return -1
}

func (s *Session) paintChoice(f *layers.Frame) {
	hover := s.keyChoice
	if hover < 0 {
		hover = s.choiceAt(s.cursor)
	}
	if m := s.choice.hitmap; m != nil {
		// Title/extras maps use two full-screen sheets (ATITLE3 plain and
		// ATITLE4 with the hover brightness). The map painter copies only the
		// hovered hot zone out of the highlight sheet.
		if s.choice.title {
			s.paintTitleMenu(f, m)
			return
		}
		m.Paint(f, hover+1)
		return
	}
	for i, item := range s.choice.items {
		r := s.choiceBox(i)
		name := "SYS_SEL"
		if hover == i {
			name = "SYS_SEL2"
		}
		f.Add(layers.Sprite(name, r.Min.X, r.Min.Y))
		stage.AddText(f, item.label, s.choiceLabelAt(i, r, item.label), s.cfg.FontSize, 0xffffffff)
	}
}

// paintTitleMenu draws the title/extra menu. The title script's TITLE_MAP
// normally carries the menu into the *choice* mechanism, and the original
// screen only highlights the hovered button; the scenario then branches from
// the marker table. The full-screen sheet is the map art itself.
func (s *Session) paintTitleMenu(f *layers.Frame, m *stage.Map) {
	f.Scene.Background(m.Normal)
	f.Text = f.Text[:0]
	hover := s.keyChoice
	if hover < 0 {
		hover = s.choiceAt(s.cursor)
	}
	if hover >= 0 && hover < len(m.Buttons) {
		r := m.Buttons[hover]
		f.Add(layers.Piece(m.Highlight, r, r.Min.X, r.Min.Y))
	}
}

// chooseLocked commits the branch. The branch table already pushed the
// common exit PC (BeginChoice), so a selected case runs through its own calls
// and returns to the block terminator as the native block stack does.
func (s *Session) chooseLocked(index int) error {
	if index < 0 || index >= len(s.choice.items) || !s.choice.items[index].enabled {
		return nil
	}
	item := s.choice.items[index]
	if err := s.vm.JumpOffset(item.target); err != nil {
		return err
	}
	s.choice = choiceState{}
	s.keyChoice = -1
	s.step = core.StepContinue
	s.autoAt = 0
	s.dirty()
	return nil
}

func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if len(s.choice.items) != 0 && s.panel.kind == panelNone {
		if err := s.chooseLocked(int(index)); err != nil {
			return s.fail(err)
		}
	}
	return s.runLocked(runBudget)
}

func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.choice.hitmap != nil || s.panel.kind != panelNone {
		return nil
	}
	result := make([]core.Choice, len(s.choice.items))
	for i, item := range s.choice.items {
		result[i] = core.Choice{Name: item.label, Value: int32(i)}
	}
	return result
}

// TitleMenu exposes the script's TITLE_MAP hot zones to the host. Keys are
// stable branch indexes; labels come from the choice markers themselves.
func (s *Session) TitleMenu() []core.TitleMenuItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.choice.hitmap == nil || !s.choice.title {
		return nil
	}
	items := make([]core.TitleMenuItem, 0, len(s.choice.items))
	for i, item := range s.choice.items {
		r := s.choiceBox(i)
		key := fmt.Sprintf("t%d", i)
		label := item.label
		// TITLE_MAP markers carry no operand string (bitmap artwork supplies
		// the visible text); keep a stable semantic key for the host and leave
		// the label empty rather than inventing translated text.
		items = append(items, core.TitleMenuItem{
			Key: key, Label: label,
			X: int32(r.Min.X), Y: int32(r.Min.Y),
			Width: uint32(r.Dx()), Height: uint32(r.Dy()),
			Enabled: item.enabled,
		})
	}
	return items
}

// SelectTitleItem resolves the key emitted by TitleMenu back to the branch
// table entry and resumes the native scenario there.
func (s *Session) SelectTitleItem(key string) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.choice.hitmap == nil || !s.choice.title {
		return s.step, nil
	}
	var index int
	if _, err := fmt.Sscanf(key, "t%d", &index); err != nil || index < 0 || index >= len(s.choice.items) {
		return s.step, fmt.Errorf("dxlib: unknown title item %q", key)
	}
	if err := s.chooseLocked(index); err != nil {
		return s.fail(err)
	}
	return s.runLocked(runBudget)
}
