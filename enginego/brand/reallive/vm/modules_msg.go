package vm

import (
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// Text output (module 0:3) and plain text elements.

// TextOut displays text from a text element or `strout`.
func (m *Machine) TextOut(value string) error {
	value = text.InterpretNames(value, func(local bool, index int) string {
		return m.Memory.Name(local, index)
	})
	if value == "" {
		return nil
	}
	if m.Sys.Text.PageIsEmpty() && m.ShouldSetSavepoint(SavepointMessage) {
		m.MarkSavepoint()
	}
	m.Sys.Text.Log = append(m.Sys.Text.Log, value)
	m.PushLongOp(newTextoutOp(m, value))
	return nil
}

// paragraph is `par`: a new paragraph (line break, indentation reset).
func paragraph(m *Machine) {
	sys := m.Sys
	index := sys.Text.Active
	config := sys.Text.Windows[index]
	state := &sys.Text.States[index]
	state.Indent = 0
	if state.X > 0 || len(state.Chars) > 0 {
		state.X = 0
		state.Y += text.LineHeight(&config)
		state.Line++
		sys.Text.CurrentPage.Lines = append(sys.Text.CurrentPage.Lines, "")
	}
	state.LastWasName = false
}

func hardBreak(m *Machine) {
	sys := m.Sys
	index := sys.Text.Active
	config := sys.Text.Windows[index]
	state := &sys.Text.States[index]
	state.X = state.Indent
	state.Y += text.LineHeight(&config)
	state.Line++
	sys.Text.CurrentPage.Lines = append(sys.Text.CurrentPage.Lines, "")
}

func colourParam(m *Machine, command *format.Command) (colour, shadow int32, err error) {
	colour, err = m.IntParamOr(command, 0, 0)
	if err != nil {
		return 0, 0, err
	}
	shadow, err = m.IntParamOr(command, 1, -1)
	return colour, shadow, err
}

func activeWindows(m *Machine) []int {
	var out []int
	for index := range m.Sys.Text.States {
		if m.Sys.Text.States[index].Visible {
			out = append(out, index)
		}
	}
	return out
}

// dispatchMsg executes module 0:3 message-window commands.
func dispatchMsg(m *Machine, command *format.Command) (Next, error) {
	sys := m.Sys
	active := sys.Text.Active
	switch command.Op.Opcode {
	case 3, 202:
		paragraph(m)
	case 17:
		return pause(m, text.PauseKindPause), nil
	case 15, 205, 206:
		return pause(m, text.PauseKindSpause), nil
	case 207:
		return pause(m, text.PauseKindPauseAll), nil
	case 210:
		return pause(m, text.PauseKindPage), nil
	// SetFontColour: the window's default colour.
	case 100:
		colour, shadow, err := colourParam(m, command)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].Colour = &text.ColourPair{Text: colour, Shadow: shadow}
	case 101:
		size := int32(0)
		hasSize := len(command.Params) > 0
		if hasSize {
			value, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			size = value
		}
		if hasSize {
			sys.Text.States[active].SizeOverride = &size
		} else {
			sys.Text.States[active].SizeOverride = nil
		}
	case 102:
		window, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		count := int32(len(sys.Text.States))
		sys.Text.Active = int(clamp(window, 0, count-1))
	case 103:
		sys.Text.FastText = true
	case 104:
		sys.Text.FastText = false
	// FontColour: until the next pause.
	case 105:
		colour, shadow, err := colourParam(m, command)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].ColourOverride = &text.ColourPair{Text: colour, Shadow: shadow}
	case 106:
		colour, shadow, err := colourParam(m, command)
		if err != nil {
			return NextAdvance, err
		}
		for index := range sys.Text.States {
			pair := text.ColourPair{Text: colour, Shadow: shadow}
			sys.Text.States[index].Colour = &pair
		}
	case 107:
		size := int32(0)
		hasSize := len(command.Params) > 0
		if hasSize {
			value, err := m.IntParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			size = value
		}
		for index := range sys.Text.States {
			if hasSize {
				value := size
				sys.Text.States[index].SizeOverride = &value
			} else {
				sys.Text.States[index].SizeOverride = nil
			}
		}
	case 109:
		sys.Settings.MessageNoWait = true
	case 110:
		sys.Settings.MessageNoWait = false
	case 111:
		m.Store = int32(active)
	// `\ruby{base}={ruby}`: begin, then display the ruby text.
	case 120:
		if len(command.Params) == 0 {
			sys.Text.States[active].RubyStart = &sys.Text.States[active].X
		} else {
			ruby, err := m.StrParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			state := &sys.Text.States[active]
			if state.RubyStart != nil {
				start := *state.RubyStart
				state.RubyStart = nil
				state.Rubies = append(state.Rubies, text.Ruby{Text: ruby, X1: start, X2: state.X, Y: state.Y})
			}
		}
	case 151:
		text.CloseWindow(sys.Text, active, sys.Now())
	case 152:
		text.ClearWindow(sys.Text, active)
	case 161:
		for _, index := range activeWindows(m) {
			text.CloseWindow(sys.Text, index, sys.Now())
		}
	case 162:
		for _, index := range activeWindows(m) {
			text.ClearWindow(sys.Text, index)
		}
	case 170:
		showBackground(m)
	case 201:
		hardBreak(m)
	case 300:
		sys.Text.States[active].Indent = sys.Text.States[active].X
	case 301:
		sys.Text.States[active].Indent = 0
	case 310:
		x, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		state := &sys.Text.States[active]
		state.X = x
		state.Y = y + sys.Text.Windows[active].LubySize
	case 311:
		x, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].X = x
	case 312:
		y, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].Y = y + sys.Text.Windows[active].LubySize
	case 320:
		x, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].X += x
		sys.Text.States[active].Y += y
	case 321:
		x, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].X += x
	case 322:
		y, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.States[active].Y += y
	case 330:
		luby := sys.Text.Windows[active].LubySize
		x := sys.Text.States[active].X
		y := sys.Text.States[active].Y - luby
		if len(command.Params) >= 2 {
			tx, err := m.IntTargetParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			ty, err := m.IntTargetParam(command, 1)
			if err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(tx, x); err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(ty, y); err != nil {
				return NextAdvance, err
			}
		} else if len(command.Params) == 1 {
			// With one argument it receives Y.
			ty, err := m.IntTargetParam(command, 0)
			if err != nil {
				return NextAdvance, err
			}
			if err := m.SetTarget(ty, y); err != nil {
				return NextAdvance, err
			}
		}
	case 340:
		window, err := m.IntParamOr(command, 0, int32(active))
		if err != nil {
			return NextAdvance, err
		}
		if window >= 0 && int(window) < len(sys.Text.States) {
			m.Store = int32(len(sys.Text.States[window].Chars))
		} else {
			m.Store = 0
		}
	case 341:
		total := 0
		for index := range sys.Text.States {
			total += len(sys.Text.States[index].Chars)
		}
		m.Store = int32(total)
	case 1000:
		file, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		slot, err := m.IntParamOr(command, 1, 0)
		if err != nil {
			return NextAdvance, err
		}
		if slot >= 0 && slot < 8 {
			sys.Text.States[active].Faces[slot] = &file
		}
	case 1001:
		slot, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		if slot >= 0 && slot < 8 {
			sys.Text.States[active].Faces[slot] = nil
		}
	// MESSAGE_SPEED(speed): this message's speed.
	case 108:
		speed, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sys.Text.SpeedOverride = &speed
	// MULTI_MESSAGE(window...): the text goes to the first window named.
	case 112:
		window, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		count := int32(len(sys.Text.States))
		sys.Text.Active = int(clamp(window, 0, count-1))
	// SYSBTN_OPEN / _CLOSE([time]) and the pattern getters/setters: the
	// floating system buttons are host UI in this project, so their state is
	// only remembered for scripts that read it back.
	case 400, 401, 402, 403, 404, 405, 406, 407, 408, 409,
		500, 502, 503, 504, 505, 506, 507, 508, 509:
		return rememberedButtons(m, command)
	// FLAGINDEX(var): a debugging aid of the original's message window.
	case 2000:
		return NextAdvance, nil
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// remembered keys: the system button bar's state, then its pattern numbers
// (user, owner) and mode; the full-screen backlog's patterns.
const (
	sysbtnKey    uint16 = 30400
	msgbkPattern uint16 = 30500
)

// rememberedButtons ports the SYSBTN/MSGBK pattern bookkeeping. It lives in
// Sys.Remembered because the host owns the actual buttons.
func rememberedButtons(m *Machine, command *format.Command) (Next, error) {
	opcode := command.Op.Opcode
	base := sysbtnKey + 1
	if opcode >= 500 {
		base = msgbkPattern
	}
	switch opcode % 100 {
	case 2, 4, 6:
		m.Store = m.Sys.Remembered[base+(opcode%100-2)/2]
	case 3, 5:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Remembered[base+(opcode%100-3)/2] = value
	// PATMOD: 0 the user's pattern, 1 the owner's.
	case 7:
		m.Sys.Remembered[base+2] = 0
	case 8:
		m.Sys.Remembered[base+2] = 1
	default:
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.Sys.Remembered[base+2] = value
	}
	return NextAdvance, nil
}

func pause(m *Machine, kind text.PauseKind) Next {
	m.PushLongOp(newPauseOp(m, kind))
	return NextAdvance
}

// showBackground hides the text windows until the player clicks.
func showBackground(m *Machine) {
	m.Sys.Text.HiddenTemporarily = true
	m.PushLongOp(&showBackgroundOp{})
}

type showBackgroundOp struct{}

func (o *showBackgroundOp) Name() string { return "show background" }

func (o *showBackgroundOp) Step(m *Machine) (bool, error) {
	input := m.Sys.Input
	_, clicked := input.TakeClick()
	done := clicked || input.TakeKey(sysenv.KeyEnter) || input.TakeKey(sysenv.KeySpace) || m.Sys.ShouldFastForward()
	m.Sys.Text.HiddenTemporarily = !done
	return done, nil
}

// ---- long operations -------------------------------------------------

// textoutOp displays text one character at a time.
type textoutOp struct {
	chars   []rune
	at      int
	last    uint64
	budget  float64
	instant bool
}

func newTextoutOp(m *Machine, value string) *textoutOp {
	sys := m.Sys
	speed := sys.Settings.MessageSpeed
	if sys.Text.SpeedOverride != nil {
		speed = *sys.Text.SpeedOverride
	}
	instant := sys.Text.FastText || sys.Settings.MessageNoWait || sys.ShouldFastForward() || speed <= 0
	return &textoutOp{chars: []rune(value), last: sys.Now(), budget: 1, instant: instant}
}

func (o *textoutOp) Name() string { return "textout" }

// display shows up to count characters; it returns true when all are shown,
// false when stopped (window full: a pause was pushed).
func (o *textoutOp) display(m *Machine, count int) bool {
	index := m.Sys.Text.Active
	for o.at < len(o.chars) && count > 0 {
		c := o.chars[o.at]
		if c == '【' {
			end := -1
			for i := o.at; i < len(o.chars); i++ {
				if o.chars[i] == '】' {
					end = i - o.at
					break
				}
			}
			if end >= 0 {
				name := string(o.chars[o.at+1 : o.at+end])
				if o.at+end+1 < len(o.chars) {
					next := o.chars[o.at+end+1]
					text.SetName(m.Sys.Text, index, name, &next)
				} else {
					text.SetName(m.Sys.Text, index, name, nil)
				}
				o.at += end + 1
				continue
			}
		}
		if !text.PlaceChar(m.Sys.Text, index, c, o.chars[o.at+1:]) {
			m.PushLongOp(newPauseOp(m, text.PauseKindPageFull))
			return false
		}
		o.at++
		count--
	}
	return o.at >= len(o.chars)
}

func (o *textoutOp) Step(m *Machine) (bool, error) {
	active := m.Sys.Text.Active
	text.OpenWindow(m.Sys.Text, active, m.Sys.Now())
	// A click shows the rest of the text at once.
	if m.Sys.Input.TakePress(sysenv.ButtonLeft) || m.Sys.ShouldFastForward() {
		o.instant = true
	}
	if o.instant {
		return o.display(m, int(^uint(0)>>1)), nil
	}
	now := m.Sys.Now()
	speed := m.Sys.Settings.MessageSpeed
	if m.Sys.Text.SpeedOverride != nil {
		speed = *m.Sys.Text.SpeedOverride
	}
	if speed < 1 {
		speed = 1
	}
	o.budget += float64(now-o.last) / float64(speed)
	o.last = now
	count := int(o.budget)
	o.budget -= float64(count)
	return o.display(m, count), nil
}

// pauseOp waits for the player at the end of a paragraph or page.
type pauseOp struct {
	kind      text.PauseKind
	start     uint64
	skipStart *uint64
}

func newPauseOp(m *Machine, kind text.PauseKind) *pauseOp {
	return &pauseOp{kind: kind, start: m.Sys.Now()}
}

func (o *pauseOp) Name() string { return "pause" }

func (o *pauseOp) Step(m *Machine) (bool, error) {
	now := m.Sys.Now()
	sys := m.Sys
	if sys.Text.WaitingSince == nil {
		start := o.start
		sys.Text.WaitingSince = &start
	}
	// The backlog, when open, takes the input.
	if BacklogIsOpen(sys) {
		BacklogHandleInput(sys)
		return false, nil
	}
	// Hidden windows: any click shows them again.
	if sys.Text.HiddenTemporarily {
		if _, clicked := sys.Input.TakeClick(); clicked || sys.Input.TakeKey(sysenv.KeySpace) {
			sys.Text.HiddenTemporarily = false
		}
		return false, nil
	}
	done := false
	events := sys.Input.Events
	sys.Input.Events = nil
	var rest []sysenv.InputEvent
	for _, event := range events {
		switch event.Kind {
		case sysenv.InputEventPress:
			switch event.Button {
			case sysenv.ButtonLeft:
				// Window controls take priority over advancing the text.
				if kind, hit := WindowButtonHit(sys); hit {
					sys.Input.Events = rest
					_, err := WindowButtonPress(m, kind)
					return false, err
				}
				done = true
			case sysenv.ButtonWheelDown:
				done = true
			case sysenv.ButtonWheelUp:
				BacklogOpen(sys)
			default:
				rest = append(rest, event)
			}
		case sysenv.InputEventKeyDown:
			switch event.Key {
			case sysenv.KeyEnter, sysenv.KeyPageDown:
				done = true
			case sysenv.KeyPageUp:
				BacklogOpen(sys)
			case sysenv.KeySpace:
				sys.Text.HiddenTemporarily = true
			default:
				rest = append(rest, event)
			}
		default:
			rest = append(rest, event)
		}
	}
	sys.Input.Events = rest
	// A game may supply its own right-click menu. Its farcall runs above
	// the pause and returns to the same line via rtlCancel.
	if !done && (sys.Input.TakePress(sysenv.ButtonRight) || sys.Input.TakeKey(sysenv.KeyEscape)) {
		invoked, err := invokeCancelCall(m)
		if err != nil {
			return false, err
		}
		if !invoked {
			openContextMenu(m)
		}
		return false, nil
	}
	if sys.ShouldFastForward() {
		done = true
	}
	// Skip mode fast-forwards through text already read.
	if sys.Syscom.SkipMode && sys.Text.KidokuRead() {
		done = true
	}
	if sys.Settings.AutoMode {
		chars := sys.Text.States[sys.Text.Active].CharsSincePause
		wait := sys.Settings.AutoBaseTime + sys.Settings.AutoCharTime*chars
		voiceBusy := sys.VoicePlaying()
		if !voiceBusy && now >= o.start+uint64(max(wait, 0)) {
			done = true
		}
	}
	if done {
		sys.Text.WaitingSince = nil
		text.FinishPause(sys.Text, o.kind, now)
	}
	return done, nil
}

func clamp(value, low, high int32) int32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
