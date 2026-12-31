package textlayout

import "errors"

// Decorations is the data half of DialogueDecorations: portrait animation
// geometry and CUTIN bubble rows for one message.
//
// Android keeps decoded Bitmaps here; this package never draws, so images are
// referred to by their resource names. The zero value is the empty decoration.
type Decorations struct {
	Depth     int
	Cutin     bool
	Portraits []Portrait
	Rows      []DecorationRow
}

// Portrait is one animated dialogue portrait layer.
type Portrait struct {
	Name   string
	X      int
	Y      int
	Width  int
	Height int
	Type   int
	Count  int
	Speed  int
	// WaitMin/WaitMax are the idle delay range before the next cycle.
	WaitMin int
	WaitMax int
	// Cycle is the looping animation length in ticks: Count*Speed.
	Cycle int
}

// PingPongCycle is the animation length when the sprite animation plays
// ping-pong: max(1,2*(Count-1))*Speed ticks.
//
// SpriteAnimation decides which mode applies; that class is outside this
// package, so both lengths are exposed.
func (p Portrait) PingPongCycle() int {
	return max(1, 2*(p.Count-1)) * p.Speed
}

// DecorationRow is one CUTIN bubble row.
type DecorationRow struct {
	Name       string
	Positioned bool
	X          int
	Y          int
	FontDelta  int
	Type       int
	WindowX    int
	WindowY    int
	PadX       int
	PadY       int
	StepX      int
	StepY      int
	Rows       int
	Color      int
}

// ParseDecorations decodes the first buffer of a message decoration resource.
//
// fields is raw[0] as stored by the game (little-endian signed 32-bit ints);
// imageNames are raw[1:] decoded by the caller (the Java code used
// ISO-8859-1), one name per portrait followed by one per row. Validation
// matches DialogueDecorations.load: 0..2 portraits, 0..64 rows, exactly one
// name per image, and exactly 9 ints per portrait plus 13 per row after the
// four header ints.
func ParseDecorations(fields []byte, imageNames []string) (Decorations, error) {
	if len(fields) < 16 {
		return Decorations{}, errors.New("textlayout: missing dialogue decoration fields")
	}
	depth := int(int32(le32(fields, 0)))
	cutin := int32(le32(fields, 4)) != 0
	portraits := int(int32(le32(fields, 8)))
	rows := int(int32(le32(fields, 12)))
	if portraits < 0 || portraits > 2 || rows < 0 || rows > 64 ||
		len(imageNames) != portraits+rows ||
		len(fields)-16 != 4*(9*portraits+13*rows) {
		return Decorations{}, errors.New("textlayout: invalid dialogue decoration fields")
	}
	result := Decorations{
		Depth:     depth,
		Cutin:     cutin,
		Portraits: make([]Portrait, portraits),
		Rows:      make([]DecorationRow, rows),
	}
	at := 16
	for i := 0; i < portraits; i++ {
		portrait := Portrait{Name: imageNames[i]}
		portrait.X = int(int32(le32(fields, at)))
		portrait.Y = int(int32(le32(fields, at+4)))
		portrait.Width = int(int32(le32(fields, at+8)))
		portrait.Height = int(int32(le32(fields, at+12)))
		portrait.Type = int(int32(le32(fields, at+16)))
		portrait.Count = int(int32(le32(fields, at+20)))
		portrait.Speed = int(int32(le32(fields, at+24)))
		portrait.WaitMin = int(int32(le32(fields, at+28)))
		portrait.WaitMax = max(portrait.WaitMin, int(int32(le32(fields, at+32))))
		portrait.Cycle = portrait.Count * portrait.Speed
		result.Portraits[i] = portrait
		at += 4 * 9
	}
	for i := 0; i < rows; i++ {
		row := DecorationRow{Name: imageNames[portraits+i]}
		row.Positioned = int32(le32(fields, at)) != 0
		row.X = int(int32(le32(fields, at+4)))
		row.Y = int(int32(le32(fields, at+8)))
		row.FontDelta = int(int32(le32(fields, at+12)))
		row.Type = int(int32(le32(fields, at+16)))
		row.WindowX = int(int32(le32(fields, at+20)))
		row.WindowY = int(int32(le32(fields, at+24)))
		row.PadX = int(int32(le32(fields, at+28)))
		row.PadY = int(int32(le32(fields, at+32)))
		row.StepX = int(int32(le32(fields, at+36)))
		row.StepY = int(int32(le32(fields, at+40)))
		row.Rows = int(int32(le32(fields, at+44)))
		row.Color = int(int32(le32(fields, at+48)))
		result.Rows[i] = row
		at += 4 * 13
	}
	return result, nil
}

// le32 reads a little-endian uint32; callers guarantee the bounds.
func le32(b []byte, at int) uint32 {
	return uint32(b[at]) | uint32(b[at+1])<<8 | uint32(b[at+2])<<16 | uint32(b[at+3])<<24
}
