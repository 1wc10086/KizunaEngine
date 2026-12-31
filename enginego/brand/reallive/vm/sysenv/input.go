package sysenv

// Button is a mouse button or a wheel direction.
type Button int

const (
	ButtonLeft Button = iota
	ButtonRight
	ButtonWheelUp
	ButtonWheelDown
)

// KeyKind tags a Key. Fixed keys use only the kind; KeyKindFunction and
// KeyKindChar carry a payload in Key.Value.
type KeyKind int

const (
	KeyKindEnter KeyKind = iota
	KeyKindSpace
	KeyKindEscape
	KeyKindUp
	KeyKindDown
	KeyKindLeft
	KeyKindRight
	KeyKindPageUp
	KeyKindPageDown
	KeyKindHome
	KeyKindEnd
	KeyKindCtrl
	KeyKindShift
	KeyKindTab
	KeyKindBackspace
	KeyKindFunction
	KeyKindChar
)

// Key is a keyboard key. Fixed keys are compared by identity; function and
// character keys also compare their Value.
type Key struct {
	Kind  KeyKind
	Value rune
}

// KeyF is the function key F(n).
func KeyF(n uint8) Key { return Key{Kind: KeyKindFunction, Value: rune(n)} }

// KeyChar is a printable character.
func KeyChar(c rune) Key { return Key{Kind: KeyKindChar, Value: c} }

// The fixed keys. Treat them as constants and do not modify them.
var (
	KeyEnter     = Key{Kind: KeyKindEnter}
	KeySpace     = Key{Kind: KeyKindSpace}
	KeyEscape    = Key{Kind: KeyKindEscape}
	KeyUp        = Key{Kind: KeyKindUp}
	KeyDown      = Key{Kind: KeyKindDown}
	KeyLeft      = Key{Kind: KeyKindLeft}
	KeyRight     = Key{Kind: KeyKindRight}
	KeyPageUp    = Key{Kind: KeyKindPageUp}
	KeyPageDown  = Key{Kind: KeyKindPageDown}
	KeyHome      = Key{Kind: KeyKindHome}
	KeyEnd       = Key{Kind: KeyKindEnd}
	KeyCtrl      = Key{Kind: KeyKindCtrl}
	KeyShift     = Key{Kind: KeyKindShift}
	KeyTab       = Key{Kind: KeyKindTab}
	KeyBackspace = Key{Kind: KeyKindBackspace}
)

// InputEventKind tags an InputEvent.
type InputEventKind int

const (
	InputEventPress InputEventKind = iota
	InputEventRelease
	InputEventKeyDown
	InputEventKeyUp
	// InputEventText is committed text from an input method or the keyboard.
	InputEventText
)

// InputEvent is one host event. Only the fields matching its Kind are
// meaningful.
type InputEvent struct {
	Kind   InputEventKind
	Button Button // Press, Release
	Key    Key    // KeyDown, KeyUp
	Text   string // Text
}

func PressEvent(button Button) InputEvent { return InputEvent{Kind: InputEventPress, Button: button} }
func ReleaseEvent(button Button) InputEvent {
	return InputEvent{Kind: InputEventRelease, Button: button}
}
func KeyDownEvent(key Key) InputEvent  { return InputEvent{Kind: InputEventKeyDown, Key: key} }
func KeyUpEvent(key Key) InputEvent    { return InputEvent{Kind: InputEventKeyUp, Key: key} }
func TextEvent(text string) InputEvent { return InputEvent{Kind: InputEventText, Text: text} }

// KeyCode is the RealLive key-table code of an input (GET_KEYTABLE_DATA and
// friends), if it has one.
//
// The codes are RealLive's own, not Windows virtual keys. They are inferred
// from how scripts use them: 0-3 are the cursor keys (scripts pair 0/3
// against 2/1 for "previous"/"next"), 4 and 5 decide and cancel, 49 the space
// bar, 65/66 the mouse wheel, 80-89 the digit keys 0-9, 100/101 the mouse
// buttons.
func KeyCode(event InputEvent) (int32, bool) {
	switch event.Kind {
	case InputEventKeyDown, InputEventKeyUp:
		switch event.Key.Kind {
		case KeyKindUp:
			return 0, true
		case KeyKindDown:
			return 1, true
		case KeyKindRight:
			return 2, true
		case KeyKindLeft:
			return 3, true
		case KeyKindEnter:
			return 4, true
		case KeyKindEscape, KeyKindBackspace:
			return 5, true
		case KeyKindSpace:
			return 49, true
		case KeyKindPageUp:
			return 65, true
		case KeyKindPageDown:
			return 66, true
		case KeyKindChar:
			if c := event.Key.Value; c >= '0' && c <= '9' {
				return 80 + int32(c-'0'), true
			}
		}
	case InputEventPress, InputEventRelease:
		switch event.Button {
		case ButtonWheelUp:
			return 65, true
		case ButtonWheelDown:
			return 66, true
		case ButtonLeft:
			return 100, true
		case ButtonRight:
			return 101, true
		}
	}
	return 0, false
}

// Point is a screen position.
type Point struct{ X, Y int32 }

// Click is the position and button of the last mouse press.
type Click struct {
	X, Y   int32
	Button Button
}

// pressRecord remembers a press for double-click detection.
type pressRecord struct {
	at   uint64
	x, y int32
}

// doubleClickMs is the window in which two nearby presses are a double click.
const doubleClickMs uint64 = 400

// Input is the keyboard and mouse state, fed by the host once per frame.
type Input struct {
	Mouse     [2]int32
	LeftHeld  bool
	RightHeld bool
	Ctrl      bool
	Shift     bool
	// Events are the events of the current frame, oldest first; long
	// operations and handlers take the ones they use.
	Events []InputEvent
	// KeyMouse is KeyMouseOn/KeyMouseOff: whether the cursor keys move the
	// mouse.
	KeyMouse bool
	// LastClick is the last click position for GetClick-style queries.
	LastClick *Click
	// ButtonState is GetCursorPos's button states (left, right): 0 nothing,
	// 1 pressed, 2 released since the last FlushClick.
	ButtonState [2]int32
	// KeysHeld are the RealLive key-table codes held now.
	KeysHeld map[int32]bool
	// KeysPressed are the key-table codes pressed since CLEAR_KEYTABLE.
	KeysPressed map[int32]bool
	// Wheel is the wheel movement since MOUSEWHEELCLEAR: up negative, down
	// positive.
	Wheel int32
	// DoubleClicks are the double clicks (left, right) since DBLCLKCLEAR,
	// and where they were.
	DoubleClicks [2]*Point
	// Now is the frame time, used for double-click detection.
	Now uint64

	// lastPress is the last press of each button: time and position.
	lastPress [2]*pressRecord
}

// NewInput returns an input state with its sets allocated.
func NewInput() Input {
	return Input{
		KeysHeld:    make(map[int32]bool),
		KeysPressed: make(map[int32]bool),
	}
}

func abs32(value int32) int32 {
	if value < 0 {
		return -value
	}
	return value
}

// CancelLeftPress clears an OS-cancelled touch without dispatching a
// release edge to the script, where that edge would activate a button.
func (in *Input) CancelLeftPress() {
	in.LeftHeld = false
	in.ButtonState[0] = 0
	code, _ := KeyCode(PressEvent(ButtonLeft))
	delete(in.KeysHeld, code)
}

// Push records an event and updates the derived state.
func (in *Input) Push(event InputEvent) {
	switch {
	case event.Kind == InputEventPress && event.Button == ButtonLeft:
		in.LeftHeld = true
		in.ButtonState = [2]int32{1, 0}
	case event.Kind == InputEventRelease && event.Button == ButtonLeft:
		in.LeftHeld = false
		in.ButtonState[0] = 2
	case event.Kind == InputEventPress && event.Button == ButtonRight:
		in.RightHeld = true
		in.ButtonState = [2]int32{0, 1}
	case event.Kind == InputEventRelease && event.Button == ButtonRight:
		in.RightHeld = false
		in.ButtonState[1] = 2
	case event.Kind == InputEventKeyDown && event.Key == KeyCtrl:
		in.Ctrl = true
	case event.Kind == InputEventKeyUp && event.Key == KeyCtrl:
		in.Ctrl = false
	case event.Kind == InputEventKeyDown && event.Key == KeyShift:
		in.Shift = true
	case event.Kind == InputEventKeyUp && event.Key == KeyShift:
		in.Shift = false
	}

	if event.Kind == InputEventPress {
		button := event.Button
		in.LastClick = &Click{X: in.Mouse[0], Y: in.Mouse[1], Button: button}
		switch button {
		case ButtonWheelUp:
			in.Wheel--
		case ButtonWheelDown:
			in.Wheel++
		case ButtonLeft, ButtonRight:
			side := 0
			if button == ButtonRight {
				side = 1
			}
			here := in.Mouse
			double := false
			if press := in.lastPress[side]; press != nil {
				elapsed := uint64(0)
				if in.Now >= press.at {
					elapsed = in.Now - press.at
				}
				double = elapsed <= doubleClickMs &&
					abs32(press.x-here[0]) <= 4 &&
					abs32(press.y-here[1]) <= 4
			}
			if double {
				in.DoubleClicks[side] = &Point{X: here[0], Y: here[1]}
				in.lastPress[side] = nil
			} else {
				in.lastPress[side] = &pressRecord{at: in.Now, x: here[0], y: here[1]}
			}
		}
	}

	if code, ok := KeyCode(event); ok {
		if in.KeysHeld == nil {
			in.KeysHeld = make(map[int32]bool)
		}
		if in.KeysPressed == nil {
			in.KeysPressed = make(map[int32]bool)
		}
		switch event.Kind {
		case InputEventKeyDown, InputEventPress:
			in.KeysHeld[code] = true
			in.KeysPressed[code] = true
			// Wheel "presses" have no release.
			if code == 65 || code == 66 {
				delete(in.KeysHeld, code)
			}
		default:
			delete(in.KeysHeld, code)
		}
	}

	in.Events = append(in.Events, event)
}

func (in *Input) removeEvent(index int) InputEvent {
	event := in.Events[index]
	in.Events = append(in.Events[:index], in.Events[index+1:]...)
	return event
}

// TakePress takes the first press of button (Enter and Space count as a left
// click, Escape as a right click, PageUp/PageDown as the wheel).
func (in *Input) TakePress(button Button) bool {
	for index, event := range in.Events {
		match := false
		switch {
		case event.Kind == InputEventPress:
			match = event.Button == button
		case event.Kind == InputEventKeyDown && button == ButtonLeft:
			match = event.Key == KeyEnter || event.Key == KeySpace
		case event.Kind == InputEventKeyDown && button == ButtonRight:
			match = event.Key == KeyEscape
		case event.Kind == InputEventKeyDown && button == ButtonWheelUp:
			match = event.Key == KeyPageUp
		case event.Kind == InputEventKeyDown && button == ButtonWheelDown:
			match = event.Key == KeyPageDown
		}
		if match {
			in.removeEvent(index)
			return true
		}
	}
	return false
}

// TakeClick takes the first left or right click: 1 for left, -1 for right.
func (in *Input) TakeClick() (int32, bool) {
	for index, event := range in.Events {
		result := int32(0)
		switch {
		case event.Kind == InputEventPress && (event.Button == ButtonLeft || event.Button == ButtonRight):
			result = 1
			if event.Button == ButtonRight {
				result = -1
			}
		case event.Kind == InputEventKeyDown && (event.Key == KeyEnter || event.Key == KeySpace):
			result = 1
		case event.Kind == InputEventKeyDown && event.Key == KeyEscape:
			result = -1
		default:
			continue
		}
		in.removeEvent(index)
		return result, true
	}
	return 0, false
}

// TakeKey takes the first press of key.
func (in *Input) TakeKey(key Key) bool {
	for index, event := range in.Events {
		if event.Kind == InputEventKeyDown && event.Key == key {
			in.removeEvent(index)
			return true
		}
	}
	return false
}

// HasPending reports whether unconsumed events remain.
func (in *Input) HasPending() bool { return len(in.Events) > 0 }

// FlushClicks drops all pending clicks (FlushClick).
func (in *Input) FlushClicks() {
	kept := in.Events[:0]
	for _, event := range in.Events {
		click := event.Kind == InputEventPress ||
			(event.Kind == InputEventKeyDown &&
				(event.Key == KeyEnter || event.Key == KeySpace || event.Key == KeyEscape))
		if !click {
			kept = append(kept, event)
		}
	}
	in.Events = kept
	in.LastClick = nil
	in.ButtonState = [2]int32{}
}

// EndFrame expires the events left unconsumed at the end of a frame.
func (in *Input) EndFrame() { in.Events = in.Events[:0] }
