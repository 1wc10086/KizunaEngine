package vm

// Button is one script-registered UI button.
type Button struct {
	Group  int32
	Index  int32
	Asset  string
	Generation uint32
	VisualOffset [2]int32
	VisualScale int32
	VisualRotation int32
	Motion spriteMotion
	Raster RasterEffect
	Surface []byte
	TextureWidth, TextureHeight int32
	ParentSprite int32
	HasParentSprite bool
	ParentButton int32
	HasParentButton bool
	AttachmentOffset [2]int32
	X, Y   int32
	Width  int32
	Height int32
	// HitRect overrides the geometry for hit-testing when the script set an
	// explicit rectangle: x, y, width, height. Nil means use X/Y/Width/Height.
	HitRect      *[4]int32
	Visible      bool
	Enabled      bool
	Locked       bool
	Alpha        uint8
	Toggle       int32
	SliderOffset int32
	Priority int32
	Flags uint32
	Solid bool
	Color uint32
	// GosubPoint is the callback injected when the button activates.
	GosubPoint int32
	HoverEnter, HoverLeave int32
	HistoryIcon bool
	Tint uint32
	TintSet bool
}

// Contains reports whether (x, y) hits the button. PAL buttons hit-test their
// cell rectangle in logical coordinates.
func (b *Button) Contains(x, y int32) bool {
	if b == nil || !b.Visible {
		return false
	}
	rect := [4]int32{b.X, b.Y, b.Width, b.Height}
	if b.HitRect != nil {
		rect = *b.HitRect
	}
	return x >= rect[0] && y >= rect[1] && x < rect[0]+rect[2] && y < rect[1]+rect[3]
}

// ButtonSystem owns the button table and press latching.
type ButtonSystem struct {
	buttons map[int64]*Button
	aux *buttonAuxTable
	// order preserves registration order, newest last; hit-testing walks it
	// backwards so the topmost button wins like the native button table.
	order []int64
	// pressed is the button holding the mouse press, if any.
	pressed *Button
	hovered *Button
	// pushQueue holds latched button pushes per group.
	pushQueue map[int32][]int32
	// releaseMode mirrors Block+616: react on release instead of press.
	releaseMode bool
}

func newButtonSystem() ButtonSystem {
	return ButtonSystem{buttons: make(map[int64]*Button), pushQueue: make(map[int32][]int32)}
}

func buttonKey(group, index int32) int64 { return int64(group)<<32 | int64(uint32(index)) }

// Register adds or replaces a button and keeps the order list unique.
func (b *ButtonSystem) Register(btn *Button) {
	key := buttonKey(btn.Group, btn.Index)
	if _, ok := b.buttons[key]; !ok {
		b.order = append(b.order, key)
	}
	b.buttons[key] = btn
}

// Remove drops a button.
func (b *ButtonSystem) Remove(group, index int32) {
	key := buttonKey(group, index)
	delete(b.buttons, key)
	for i, k := range b.order {
		if k == key {
			b.order = append(b.order[:i], b.order[i+1:]...)
			break
		}
	}
}

// Get returns a button or nil.
func (b *ButtonSystem) Get(group, index int32) *Button { return b.buttons[buttonKey(group, index)] }

// All returns buttons in registration order.
func (b *ButtonSystem) All() []*Button {
	out := make([]*Button, 0, len(b.order))
	for _, key := range b.order {
		if btn := b.buttons[key]; btn != nil {
			out = append(out, btn)
		}
	}
	return out
}

// Hit returns the frontmost cell. A disabled cell still occludes cells
// behind it, so the eligibility check must come after resolving priority.
func (b *ButtonSystem) Hit(x, y int32) *Button {
	return b.hitWhere(func(btn *Button) bool { return btn.Contains(x, y) })
}

func (b *ButtonSystem) hitWhere(contains func(*Button) bool) *Button {
	var front *Button
	for i := len(b.order) - 1; i >= 0; i-- {
		btn := b.buttons[b.order[i]]
		if contains(btn) && (front == nil || btn.Priority > front.Priority) {
			front = btn
		}
	}
	return front
}

func (b *ButtonSystem) Press(x, y int32) bool {
	return b.pressButton(b.Hit(x, y))
}

func (b *ButtonSystem) pressButton(btn *Button) bool {
	b.pressed = nil
	if btn != nil && btn.Enabled && !btn.Locked {
		b.pressed = btn
		return true
	}
	return false
}

func (b *ButtonSystem) ReleaseMode() bool { return b.releaseMode }

func (b *ButtonSystem) CancelPress() { b.pressed = nil }

// CellRow returns the standard PAL button atlas row for the current pointer
// state. Flag bit 2 keeps the script-selected state instead of auto cycling.
func (b *ButtonSystem) CellRow(btn, hover *Button) int32 {
	if btn.Flags&4 == 0 && btn.Enabled && !btn.Locked && btn == hover {
		if btn == b.pressed {
			return btn.Toggle + 2
		}
		return btn.Toggle + 1
	}
	return btn.Toggle
}

// Release finishes a press. It returns the activated button (nil when the
// pointer left the button or nothing was pressed), and latches the push.
func (b *ButtonSystem) Release(x, y int32) *Button {
	return b.releaseButton(b.Hit(x, y))
}

func (b *ButtonSystem) releaseButton(hit *Button) *Button {
	btn := b.pressed
	b.pressed = nil
	if btn == nil || !btn.Enabled || btn.Locked || btn != hit {
		return nil
	}
	b.pushQueue[btn.Group] = append(b.pushQueue[btn.Group], btn.Index)
	return btn
}

// TakePush pops one latched push for a group, -1 when empty.
func (b *ButtonSystem) TakePush(group int32) int32 {
	queue := b.pushQueue[group]
	if len(queue) == 0 {
		return -1
	}
	value := queue[0]
	b.pushQueue[group] = queue[1:]
	return value
}

// dispatchButtonExt handles categories 8 and 12. Implemented in button_ext.go.
func (m *Machine) dispatchButtonExt(category, index uint16, a *Assets) (Outcome, bool) {
	return m.buttonExt(category, index, a)
}
