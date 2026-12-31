package vm

// SelectOption is one script choice entry.
type SelectOption struct {
	// Text is the resolved display string.
	Text string
	// Target is the point id the script jumps to when this entry is picked.
	Target uint32
	// Rect is the hit rectangle in logical coordinates (left, top, right, bottom).
	Rect [4]int32
	// Flags carry the native visibility (bit 0) and clickable (bit 1) bits.
	Flags int32
	// FrameOffset is the row offset into the option image sheet.
	FrameOffset int32
	Background string
	Label TextLine
	Hover bool
}

// SelectSystem tracks the active choice menu.
//
// The native select is a three-phase protocol: declarations are collected
// (select(1)..select(n)), the commit call turns them into an active menu, and
// every later commit call polls the mouse. The VM mirrors the phases because
// scripts jump straight to a point id stored per option.
type SelectSystem struct {
	// Options are the entries of the running select.
	Options []SelectOption
	// Collecting is true between the begin call and the first commit.
	Collecting bool
	// Active is true while the menu waits for a pick.
	Active bool
	// Declarations counts entries declared in this block (native caps at 16).
	Declarations int32
	// Chosen is the index picked by the host, -1 until chosen.
	Chosen int32
	// Background is the File.dat id of the option sheet.
	Background int32
	// Colors are the normal, hover and text colours (0xAARRGGBB).
	Colors [3]uint32
	// KeyboardIndex is the cursor-warped entry, -1 when the mouse owns it.
	KeyboardIndex int32
	// NavigationIndex is the last keyboard cursor position.
	NavigationIndex int32
	// MousePosition is the last sampled pointer.
	MouseX, MouseY int32
	HasMouse       bool
	// Locked suppresses hover row animation.
	Locked bool
	// Process holds enter, leave and choose callback point ids.
	Process [3]int32
	Key uint32
}

func newSelectSystem() SelectSystem {
	return SelectSystem{Chosen: -1, KeyboardIndex: -1, NavigationIndex: -1}
}

// dispatchSelectExt handles category 6. Implemented in select_ext.go.
func (m *Machine) dispatchSelectExt(index uint16, a *Assets) (Outcome, bool) {
	return m.selectExt(index, a)
}
