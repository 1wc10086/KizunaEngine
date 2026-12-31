// Package panel ports SystemNNN's native asset panels: the AREA ASSIGNMENT
// map/result screen and the DATE CARD host. It is a pure layout and state
// machine: it never loads images, plays sounds or touches the script itself.
// The host feeds Input and a HitTest, and consumes the Output draw records,
// sound indices, variable writes and system-mode requests.
//
// The date card clock lives in the runtime package and is reused here, not
// duplicated. Names in this package keep the game's original CP932 bytes.
package panel

// Rect is a rectangle in the original 800x600 logical canvas.
type Rect struct {
	X, Y, Width, Height int
}

// Contains reports whether the point lies inside the half-open rectangle.
// The reference widens to 64-bit before adding width/height so extreme pointer
// coordinates cannot wrap; Go's int is already wide enough, but the explicit
// conversion keeps the same saturation behaviour on 32-bit hosts.
func (r Rect) Contains(px, py int) bool {
	return int64(px) >= int64(r.X) && int64(py) >= int64(r.Y) &&
		int64(px) < int64(r.X)+int64(r.Width) && int64(py) < int64(r.Y)+int64(r.Height)
}

// Blit is one sprite draw record in the original canvas.
//
// Alpha selects the masked sprite path; the opaque full-screen background
// clears the canvas instead. Additive is CPicture::AddBlt (applied after any
// preceding masked image) and Translucent is CPicture::TransLucentBlt2,
// including its 100% endpoint.
type Blit struct {
	Asset            string
	X, Y             int
	SourceX, SourceY int
	Width, Height    int
	Alpha            bool
	OpacityPercent   int
	AddRed           int
	AddGreen         int
	AddBlue          int
	Additive         bool
	Translucent      bool
}

// Input is one host frame batch.
//
// The C++ struct defaulted to one frame with a hidden pointer at (-1,-1).
// Go's zero value cannot carry defaults, so NewInput returns those original
// defaults; a zero Input advances zero frames.
type Input struct {
	Frames     uint
	PointerX   int
	PointerY   int
	Click      bool // One PC CheckClick(0) event, consumed on the first frame.
	Cancel     bool // One PC CheckClick(1) event.
	Confirm    bool
	SystemMode int // A host-mapped L/S/C/M/O shortcut; zero means none.
}

// NewInput returns the reference defaults: one frame and a hidden pointer.
func NewInput() Input {
	return Input{Frames: 1, PointerX: -1, PointerY: -1}
}

// ReadVariable reads a script variable by its original CP932 name. The bool is
// false when the variable is not bound.
type ReadVariable func(name string) (int32, bool)

// HitTest reports whether an asset pixel is opaque. The host owns image
// loading, so the panel only asks about the pixels it would draw.
type HitTest func(asset string, x, y int) bool

// HasName reports whether a variable or asset name is registered.
type HasName func(name string) bool

// VariableWrite is one deferred script variable assignment.
type VariableWrite struct {
	Name  string
	Value int32
}

// Output is one frame of panel presentation and side effects.
//
// Sounds and Writes are one-time events produced by Advance, not by Render;
// Render is pure and may be called repeatedly.
type Output struct {
	Mode         int
	Blits        []Blit
	BlackPercent int
	Sounds       []int
	Writes       []VariableWrite
	Finished     bool
	SystemMode   int
}
