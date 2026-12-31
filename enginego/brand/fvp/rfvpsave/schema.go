// Package rfvpsave defines the rfvp desktop/mobile V1 slot and global formats.
// Field order and integer widths match the reference Rust serde structures.
package rfvpsave

type Color struct{ R, G, B, A uint8 }

type Prim struct {
	Type    uint8
	Draw    bool
	Alpha   uint8
	Blend   bool
	Paused  bool
	Parent, Sprt, Prev, Next, First, Last int16
	X, Y, W, H, U, V                     int16
	OpX, OpY, Rotation, FactorX, FactorY  int16
	Texture, Z, Tile, TextIndex          int16
	Attr                                 uint32
}

type Prims struct {
	Root  uint16
	Items []Prim
	IDs   []uint16
}

type Graph struct {
	ID                 uint16
	R, G, B            uint8
	Ready              bool
	Path               string
	OffsetX, OffsetY   uint16
	W, H               uint16
	DisplayW, DisplayH uint16
	U, V               uint16
	LoadKind           uint32
	Pixels             *[]byte
}

// Char uses the special serde char representation: one UTF-8 scalar, with no
// length prefix. The containing vector carries its count in characters.
type Char rune

type TextWait struct {
	Column uint64
	MS     int32
}

type TextItem struct {
	OffsetX, OffsetY uint16
	Forbidden        []Char
	TextContent, ContentText string
	Font, RubyFont           int32
	Size, RubySize           uint8
	Outline, RubyOutline     uint8
	Shadow                   uint8
	Color, Stroke, Shade     Color
	SpecialMode, RubyMode, WaitMode uint8
	LineGap, MainGap                int16
	LineStart, WrapReserve          uint16
	RubyExtra, RubyGap              int16
	Skip                            uint8
	Suspended                       bool
	X, Y, W, H                      uint16
	Speed                           int32
	Loaded                          bool
	Pixels                          []byte
	Dirty                           bool
	Elapsed                         uint32
	Total, Visible                  uint64
	Waits                           []TextWait
	NextWait                        uint64
	PendingMS                       uint32
	PendingSpecial                  bool
}

type TextManager struct {
	Items []TextItem
	Read  []uint32
}

type Part struct {
	PrimID      uint16
	R, G, B     uint8
	Running     bool
	TextureName string
	Loaded      bool
}

type PartMotion struct {
	Running              bool
	PartsID, EntryID, ID uint8
	Elapsed, Duration    uint32
}

type Parts struct {
	Items   []Part
	Motions []PartMotion
	Pool    []uint8
	Current uint8
}

type Gaiji struct {
	Key     string
	Size    uint8
	Texture Graph
}

type Dissolve struct {
	Kind                     uint8
	Color, Duration, Elapsed uint32
	Alpha                    float32
	Prim                     Prim
	Mask                     Graph
}

type Overlay struct {
	Mode                     uint8
	Color, Duration, Elapsed uint32
	Alpha                    float32
	Pending                  bool
}

type Motion struct {
	Colors   []Color
	Prims    Prims
	Graphs   []Graph
	Texts    TextManager
	Parts    Parts
	Gaiji    []Gaiji
	Dissolve Dissolve
	Overlay  Overlay
}

type AudioSlot struct {
	Path                   *string
	Type                   *int32
	Volume                 float32
	Muted, Playing, Repeat bool
	Pan                    float32
}

type BGM struct {
	Slot  uint8
	Track AudioSlot
}

type Sound struct {
	Slot  uint16
	Track AudioSlot
}

type Audio struct {
	BGMVersion   uint16
	BGM          []BGM
	SoundVersion uint16
	Sounds       []Sound
}

type CallFrame struct {
	Base, Position, Return, Args uint64
}

type Table struct {
	Entries     map[uint32]Value
	Count, Next uint32
}

// Value is an enum. Only the payload of its selected discriminant is present.
type Value struct {
	Kind  uint32
	Int   int32
	Float float32
	Text  string
	Addr  uint32
	Table Table
	Frame CallFrame
}

type Context struct {
	ID                    uint32
	Stack                 []Value
	Cursor, Position, Base uint64
	Start                  uint32
	Result                 Value
	State                  uint32
	Wait, Sleep            uint64
	Exit, Break            bool
}

type Threads struct {
	Current  uint32
	Break    bool
	Contexts []Context
}

type Slot struct {
	Version uint16
	Motion  Motion
	Audio   Audio
	Globals []Value
	Threads Threads
}

type Global struct {
	Version, NonVolatile, Volatile uint16
	Globals                       []Value
	Flags                         map[uint8]uint8
	Read                          []uint32
	ThumbW, ThumbH, Cursor        uint32
	Render                        int32
	FirstFrame, CloseImmediate    bool
	FontID                        int32
	Font                          string
}
