package vm

import "kizuna/enginego/brand/softpal/script"

// selectExt ports category 6, the choice-menu protocol.
//
// Three phases matter for correctness:
//  1. select(1) starts collecting declarations and clears the old menu.
//  2. select(2) declares one option; hidden declarations (flag bit 0 clear)
//     do not occupy an index.
//  3. the next select(3) commits and rewinds the PC so every following frame
//     polls the same instruction; a pick replaces the PC with the option's
//     point target. The rewind is why the commit arm must not advance the PC.
func (m *Machine) selectExt(index uint16, a *Assets) (Outcome, bool) {
	switch index {
	case 0: // select_init(background, color_normal, color_hover, color_text)
		args := m.popArgs(4)
		if len(args) != 4 {
			return blockOutcome(), true
		}
		m.Select.Background = args[0]
		m.Select.Colors = [3]uint32{
			uint32(args[1]) | 0xFF000000,
			uint32(args[2]) | 0xFF000000,
			uint32(args[3]) | 0xFF000000,
		}
		return valueOutcome(1), true

	case 1: // select_begin(adv_visible)
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		m.Select.Options = nil
		m.Select.Collecting = true
		m.Select.Active = false
		m.Select.Declarations = 0
		m.Select.Key = 0
		m.Select.Chosen = -1
		m.Select.KeyboardIndex = -1
		m.Select.NavigationIndex = -1
		m.Select.HasMouse = false
		m.Text.Visible = args[0] != 0
		m.Text.ShowWaitMark = false
		m.Text.RevealMS = 0
		m.Text.Dirty = true
		return valueOutcome(1), true

	case 2: // select_item(text, point, x, y, flags, row)
		args := m.popArgs(6)
		if len(args) != 6 || !m.Select.Collecting {
			return blockOutcome(), true
		}
		m.Select.Declarations++
		if m.Select.Declarations > 16 {
			return blockOutcome(), true
		}
		// Pop order is text, point, x, y, flags, row; only visible entries
		// (bit 0) become selectable indices.
		if args[4]&1 != 0 {
			m.Select.Options = append(m.Select.Options, m.makeSelectOption(args, a))
		}
		return valueOutcome(1), true

	case 3: // select_commit / poll
		if m.Select.Collecting {
			m.Select.Collecting = false
			m.Select.Active = true
			// Ignore the click that opened the menu: rewind to the commit
			// instruction and poll it next frame.
			m.PC -= m.ExtcallInstrSize
			return yieldNoValueOutcome(), true
		}
		if !m.Select.Active {
			return valueOutcome(1), true
		}
		return m.pollSelect(a), true

	case 4: // select_clear
		m.Select.Active = false
		m.Select.Collecting = false
		m.Select.Options = nil
		return valueOutcome(1), true

	case 5: // select_set_frame(index, row)
		args := m.popArgs(2)
		if len(args) != 2 {
			return blockOutcome(), true
		}
		if i := int(args[0]); i >= 0 && i < len(m.Select.Options) {
			m.Select.Options[i].FrameOffset = satMul32(args[1], 3)
		}
		return valueOutcome(1), true

	case 6: // select_set_process(enter, leave, choose)
		args := m.popArgs(3)
		if len(args) != 3 {
			return blockOutcome(), true
		}
		copy(m.Select.Process[:], args)
		return valueOutcome(1), true
	case 7: // select_lock changes the image row base
		args := m.popArgs(1)
		if len(args) != 1 {
			return blockOutcome(), true
		}
		m.Select.Locked = args[0] != 0
		return valueOutcome(1), true
	case 8:
		return valueOutcome(int32(m.Select.Key&0xff)-1), true
	case 9:
		return valueOutcome(int32(m.Select.Key>>16&0xff)-1), true
	case 10:
		if m.Select.Key&0x200 == 0 {
			return valueOutcome(-1), true
		}
		return valueOutcome(int32(m.Select.Key&0xff)-1), true
	case 12, 13, 14, 15, 16:
		return m.systemExt(index-12, a)
	case 17:
		return m.systemExt(5, a)
	}
	return Outcome{}, false
}

func selectCoordinate(value, size, base int32) int32 {
	if size <= 0 || value > 4096 {
		return value
	}
	return int32(float32(value)*float32(size)/float32(base))
}

func (m *Machine) makeSelectOption(args []int32, a *Assets) SelectOption {
	text, _ := m.resolveScriptString(args[0], a)
	text, _ = textStripDirectives(text)
	tw, th := max(1, m.Font.Measure(text)), max(1, m.Font.Size)
	w, h := tw, th
	x := selectCoordinate(args[2], a.Width, 1280)
	y := selectCoordinate(args[3], a.Height, 720)
	background, _ := m.resolveResourceString(m.Select.Background, a)
	if a.ImageLayout != nil && background != "" {
		if image, ok := a.ImageLayout(background); ok {
			w, h = image.CellWidth, image.CellHeight
		} else {
			background = ""
		}
	}
	color := m.Select.Colors[0]
	if color == 0 {
		color = 0xffffffff
	}
	if args[4]&2 == 0 {
		color = color&0xffffff | 0x7f000000
	}
	return SelectOption{
		Text: text, Target: uint32(args[1]), Flags: args[4], FrameOffset: args[5],
		Background: background, Rect: [4]int32{x, y, satAdd32(x, w), satAdd32(y, h)},
		Label: TextLine{Text: text, X: x+(w-tw)/2, Y: y+(h-th)/2+selectCoordinate(4, a.Height, 720), Size: th, Color: color},
	}
}

func (m *Machine) SelectVisuals() ([]Sprite, []TextLine) {
	if !m.Select.Active {
		return nil, nil
	}
	priority := -satAdd32(m.Sprites.priorityCursor, 4871)
	sprites := make([]Sprite, 0, len(m.Select.Options))
	lines := make([]TextLine, 0, len(m.Select.Options))
	for _, option := range m.Select.Options {
		row, color := option.FrameOffset, option.Label.Color
		if m.Select.Locked {
			row = 0
		}
		if option.Hover && option.Flags&2 != 0 {
			row++
			if hoverColor := m.Select.Colors[1]; hoverColor != 0 {
				color = hoverColor
			}
		}
		if option.Background != "" {
			sprites = append(sprites, Sprite{
				Asset: option.Background, X: option.Rect[0], Y: option.Rect[1],
				ScaleX: 100, ScaleY: 100, Alpha: int32(color>>24),
				TintSet: true, Color: color, Visible: true, UseCell: true, CellY: row,
				Priority: priority,
			})
		}
		line := option.Label
		line.Color = color
		if line.Text != "" {
			lines = append(lines, line)
		}
	}
	return sprites, lines
}

// The commit instruction stays parked during input polling and callbacks.
// Overlapping choices all highlight, while the first hit owns a click.
func (m *Machine) pollSelect(a *Assets) Outcome {
	m.PC -= m.ExtcallInstrSize
	state := &m.Select
	mouseX, mouseY := m.Input.MouseX, m.Input.MouseY
	if !state.HasMouse || mouseX != state.MouseX || mouseY != state.MouseY {
		state.KeyboardIndex = -1
	}
	state.HasMouse, state.MouseX, state.MouseY = true, mouseX, mouseY
	n := len(state.Options)
	if n > 0 && m.Input.KeyPush&(KeyUp|KeyDown) != 0 {
		if m.Input.KeyPush&KeyUp != 0 {
			state.NavigationIndex = max(0, state.NavigationIndex-1)
		} else {
			state.NavigationIndex = min(int32(n-1), state.NavigationIndex+1)
		}
		state.KeyboardIndex = state.NavigationIndex
		return yieldNoValueOutcome()
	}
	if focus := int(state.KeyboardIndex); focus >= 0 && focus < n {
		r := state.Options[focus].Rect
		mouseX, mouseY = r[0]+(r[2]-r[0])/2, r[1]+(r[3]-r[1])/2
	}

	first, last := -1, -1
	for i := range state.Options {
		opt := &state.Options[i]
		r := opt.Rect
		opt.Hover = opt.Flags&2 != 0 && mouseX >= r[0] && mouseX < r[2] && mouseY >= r[1] && mouseY < r[3]
		if opt.Hover {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	accept := m.Input.ClickPush || m.Input.KeyPush&(KeyReturn|KeySpace) != 0
	if m.Buttons.ReleaseMode() {
		accept = m.Input.KeyPull&(KeyMouseLeft|KeyReturn|KeySpace) != 0
	}
	selected := int(state.Chosen)
	state.Chosen = -1
	if selected < 0 && accept {
		selected = first
	}
	current := uint32(last+1)
	if selected >= 0 && selected < n && state.Options[selected].Flags&2 != 0 {
		target := state.Options[selected].Target
		if target == 0 {
			m.PC = script.CodeBase
		} else if pc, ok, err := a.Points.ResolveTargetPC(target); err == nil && ok {
			m.PC = pc
		} else {
			return blockOutcome()
		}
		state.Active = false
		m.Text.ShowWaitMark = false
		if m.SkipState == 0 {
			m.ShortcutGateSet, m.ShortcutGateMS = true, m.TimeMS
		}
		current = uint32(selected+1) | 0x200
		m.captureHistoryCheckpoint(a)
	}

	previous := state.Key & 0xffff
	state.Key = current | previous<<16
	if current != previous {
		action, leave := int32(0), int32(0)
		if current&0x200 != 0 {
			action = state.Process[2]
		} else if current != 0 {
			action = state.Process[0]
		}
		if previous != 0 {
			leave = state.Process[1]
		}
		// Reverse execution order through the call stack so leave runs first.
		for _, point := range []int32{action, leave} {
			if point > 0 && len(m.CallStack) < defaultStackLimit {
				if pc, ok, err := a.Points.ResolveTargetPC(uint32(point)); err == nil && ok {
					m.CallStack = append(m.CallStack, m.PC)
					m.PC = pc
				}
			}
		}
	}
	return yieldNoValueOutcome()
}
