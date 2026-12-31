package vm

// ImageLayout gives wrappers the native cell geometry without coupling the
// interpreter to image decoding or keeping pixel buffers in VM saves.
type ImageLayout struct {
	Width, Height         int32
	CellWidth, CellHeight int32
	OffsetX, OffsetY      int32
}

// Sprite is one script-addressable sprite slot.
//
// The original keeps a game wrapper (position/scale/alpha lanes) around a PAL
// sprite (texture + cell geometry). The VM keeps the lanes and the resolved
// image name; the session decodes pixels through the resource manager and
// turns the lanes into draw ops.
type Sprite struct {
	// Asset is the resolved resource name, "" when unset.
	Asset string
	Generation uint32
	// X, Y is the top-left position in logical coordinates.
	X, Y int32
	// ScaleX, ScaleY are PAL raw scales (100 = 1x).
	ScaleX, ScaleY int32
	ScaleAtOrigin bool
	// Alpha 0..255, Color is 0xAARRGGBB multiply tint.
	Alpha int32
	Color uint32
	// Priority orders the sprite; higher paints on top.
	Priority int32
	// Visible hides the sprite without dropping its state.
	Visible bool
	// CellWidth/Height and OffsetX/Y describe the decoded texture grid.
	CellWidth, CellHeight int32
	OffsetX, OffsetY      int32
	// Width/Height are the source image dimensions.
	Width, Height int32
	// RenderMode selects the PAL blend path.
	RenderMode int32
	// CenterX/CenterY shift the draw origin.
	CenterX, CenterY int32

	// Z is the native depth lane kept alongside X, Y.
	Z int32
	// RotX, RotY, RotZ are the PAL rotation lanes.
	RotX, RotY, RotZ int32
	// CellX, CellY select the active cell inside the source grid.
	CellX, CellY int32
	// Rect is the active source rectangle (left, top, right, bottom).
	Rect [4]int32
	// AspectType is the PAL aspect-position conversion type.
	AspectType int32
	// Text is the last sptext string; glyph rasterization is the host's job.
	Text string
	// Paint is the last surface-image request; the session owns decoding and
	// compositing it onto the sprite surface.
	Paint PaintRequest
	Paints []PaintRequest
	UseCell bool
	TintSet bool
	Solid bool
	Surface []byte
	FilterBackup []byte
	FilterOption uint32
	Movie *SpriteMovie
	Raster RasterEffect
	Thumbnail *thumbnailOverlay
	Motion spriteMotion
	SheetStart uint32
	SheetPlaying bool
}

// PaintRequest records one deferred image paint (sp_set_anim2 / motion lane).
type PaintKind uint8

const (
	PaintImage PaintKind = iota
	PaintFill
	PaintFilter
)

type PaintRequest struct {
	Kind PaintKind
	Color uint32
	Rect [4]int32
	Asset         string
	DstX, DstY    int32
	SrcX, SrcY    int32
	Width, Height int32
	Mode          int32
}

// FaceSlot is one entry of the native face/part table written by face_init.
type FaceSlot struct {
	SpriteSlot   int32
	CenterX      int32
	CenterY      int32
	PriorityLane int32
}

// SpriteSystem owns every sprite slot of one machine.
type SpriteSystem struct {
	slots map[int32]*Sprite
	// nextHandle mirrors the native monotonic sprite handle space.
	nextHandle int32
	// priorityCursor is Game.exe's sprite priority counter.
	priorityCursor int32
	// faceSlots maps face ids to their mapped sprite part (face_init/face_set).
	faceSlots map[int32]FaceSlot
	// animParams stores the per-slot integers of sp_set_anim_param.
	animParams map[int32]int32
	pendingMotion map[int32]spriteMotion
	// childLanes maps (parent slot, lane) to the attached child slot.
	childLanes map[[2]int32]childBinding
	// targetRender is the ordered slot list of sp_target_render_add.
	targetRender []spriteBinding
	transitionSources map[int32]Sprite
	transitions map[int32]SpriteTransition
}

func newSpriteSystem() SpriteSystem {
	return SpriteSystem{
		slots:      make(map[int32]*Sprite),
		nextHandle: 1,
		faceSlots:  make(map[int32]FaceSlot),
		animParams: make(map[int32]int32),
		pendingMotion: make(map[int32]spriteMotion),
		childLanes: make(map[[2]int32]childBinding),
		transitionSources: make(map[int32]Sprite),
		transitions: make(map[int32]SpriteTransition),
	}
}

// Slots exposes the sprite table read-only for the session renderer.
func (s *SpriteSystem) Slots() map[int32]*Sprite { return s.slots }

// reset clears every script-visible sprite lane and the priority cursor.
func (s *SpriteSystem) reset() {
	s.slots = make(map[int32]*Sprite)
	s.priorityCursor = 0
	s.childLanes = make(map[[2]int32]childBinding)
	s.targetRender = nil
	clear(s.pendingMotion)
	clear(s.transitionSources)
	clear(s.transitions)
}

// dispatchSpriteExt handles category 3. Implemented in sprite_ext.go.
func (m *Machine) dispatchSpriteExt(index uint16, a *Assets) (Outcome, bool) {
	return m.spriteExt(index, a)
}


func (m *Machine) ADVDepth() int32 {
	return satSub32(-0x1330, max(0, m.Sprites.priorityCursor))
}

func (m *Machine) HistoryDepth() int32 {
	return satSub32(-0x1330, m.Sprites.priorityCursor)
}
