// 对应 Rust：crates/cmvs-core/src/format/snapshot/cvns.rs
// （CVNS `cvns-20090203` / `CSP1` 的 cmvs-rs 快照记录流，0xa00..=0xa09）。
//
// 实现范围：
//   - CvnsSnapshot.Encode / ParseCvnsSnapshot：0xa00..=0xa09 记录的编码与解码；
//     VM 块、场景元数据、消息元数据、图像缓冲、精灵、窗口、消息、文本（CvnsCsp1 布局）。
//   - CvnsLocalVariables 的 Capture/ApplyToState（对变量状态用接口，避免 format -> vm 的导入环）。
//   - SavedCvnsMaskTransition.Restore（LZSS 解压 + 像素预算）。
//   - CVNS 文本记录 0xa06 的编解码（Rust visual/text.rs 的 CvnsCsp1 路径，本文件内自洽实现）。
//
// 与 snapshot.go 的衔接：snapshot.go 的根 Snapshot 容器只负责 CSV2 外层与记录切分；
// 本文件自带 Reader/Writer/记录解析（cvnsReader/cvnsWriter/cvnsParseRecords），不引用它的
// 任何符号。根容器把 section 0 的字节交给 ParseCvnsSnapshot，或把 CvnsSnapshot 交给
// CvnsSnapshot.Encode 后按 0xa00..0xa09 写回即可。
//
// 注意事项：
//   - Rust 的 BTreeMap/BTreeSet 有确定的键序；Go map 无序，编码时必须按键排序，否则输出不稳定。
//   - 运行时恢复（load 图像、重建合成层、消息主循环、音频恢复）属于渲染/会话层，不在本文件。
//   - 记录框架表与 snapshot.rs 的 framing 一致，保留原生 cvns.exe 0x100.. 载荷的识别能力。
package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"sort"
)

// 表规模与常量来源：
//   - CVNS_SNAPSHOT_SCHEMA_VERSION：cvns.rs L5-7。
//   - CVNS_IMAGES/CVNS_LAYERS/CVNS_SPRITES/CVNS_ANIM_FRAMES/CVNS_PLAYLISTS：render/scene/cvns.rs L16-22。
//   - CVNS_WINDOWS/CVNS_MESSAGES/CVNS_LOCAL_IMAGES/CVNS_LOCAL_SPRITES/CVNS_INLINE_BUTTONS/
//     CVNS_BUTTON_STATES：render/message/cvns.rs L20-36。
//   - CVNS_CURTAIN_TILE_LIMIT：render/scene/cvns.rs L22。
//   - CVNS_SE_CHANNELS/AUX_SE_CHANNELS：host/audio.rs L363-366（原生 CSP1 解析用）。
//   - HISTORY_CAPACITY/MAX_HISTORY_TEXT：runtime/history.rs L12-15。
//   - CALLBACK_RECORD：runtime/script_control.rs L831（4 + 64*28）。
const (
	// CvnsSnapshotSchemaVersion 是 0xa00 记录头的显式 schema 版本，记录布局变化时递增。
	CvnsSnapshotSchemaVersion uint32 = 1

	CvnsImages                  = 128   // CVNS_IMAGES
	CvnsLayers                  = 16    // CVNS_LAYERS
	CvnsSprites                 = 1536  // CVNS_SPRITES
	CvnsAnimFrames              = 64    // CVNS_ANIM_FRAMES
	CvnsPlaylists               = 6     // CVNS_PLAYLISTS
	CvnsWindows                 = 8     // CVNS_WINDOWS
	CvnsMessages                = 4     // CVNS_MESSAGES
	CvnsLocalImages             = 6     // CVNS_LOCAL_IMAGES
	CvnsLocalSprites            = 20    // CVNS_LOCAL_SPRITES
	CvnsInlineButtons           = 12    // CVNS_INLINE_BUTTONS
	CvnsButtonStates            = 6     // CVNS_BUTTON_STATES
	CvnsCurtainTileLimit uint32 = 65536 // CVNS_CURTAIN_TILE_LIMIT

	CvnsMaxDim          = 8192      // cvns.rs L41 MAX_DIM
	cvnsMaxPayload      = 64 << 20  // Rust crate::MAX_PAYLOAD（lib.rs L111）；注意 CPZ 的 maxPayload 是 512MiB
	cvnsMaxSnapshot     = 0x30_0000 // snapshot.rs MAX_SNAPSHOT（3MiB 固定缓冲）
	cvnsSeChannels      = 48        // CVNS_SE_CHANNELS
	cvnsAuxSeChannels   = 4         // AUX_SE_CHANNELS
	cvnsHistoryCapacity = 128       // HISTORY_CAPACITY
	cvnsMaxHistoryText  = 64 * 1024 // MAX_HISTORY_TEXT
	cvnsCallbackRecord  = 4 + 64*28 // CALLBACK_RECORD
)

// cvnsDefaultFontFace 对应 host/settings.rs 的 DEFAULT_FONT_FACE（SJIS "ＭＳ ゴシック"）。
const cvnsDefaultFontFace = "\x82l\x82r \x83S\x83V\x83b\x83N"

// ---------------------------------------------------------------------------
// 持久变量起点与本地变量
// ---------------------------------------------------------------------------

// CvnsStarts 对应 Rust format/system_save/css0.rs L18-32 的 PersistentStarts：
// CSS0 持久位/整数/字符串变量在各自银行中的起始下标。
type CvnsStarts struct {
	Bit     uint32
	Integer uint32
	String  uint32
}

// DefaultCvnsStarts 是 CSS0 构造器的初值（bit 0x1000、integer 0x400、string 0x20）。
func DefaultCvnsStarts() CvnsStarts {
	return CvnsStarts{Bit: 0x1000, Integer: 0x400, String: 0x20}
}

// Checked 对应 PersistentStarts::checked（css0.rs L99-107）：
// bit>>3 不超过 0x8000 字节位银行，integer 不超过 4096，string 不超过 256。
func (s CvnsStarts) Checked() (CvnsStarts, error) {
	if s.Bit>>3 > 0x8000 || s.Integer > 4096 || s.String > 256 {
		return CvnsStarts{}, errors.New("CSS0 persistent start beyond its variable bank")
	}
	return s, nil
}

// CvnsLocalVariables 对应 cvns.rs L43-116 的 CvnsLocalVariables。
type CvnsLocalVariables struct {
	Starts   CvnsStarts
	Integers []int32
	Bits     []byte
	Strings  [][]byte
}

// CvnsVariableState 是 Capture/ApplyToState 需要的最小状态面。
// Rust 直接引用 vm::evaluate::State；Go 的 vm 包已依赖 format 包（vm/machine.go 导入
// format），format 不能反向导入 vm，故用接口解耦。vm.State 的 Integer/Bit/String/
// SetInteger/SetBit/SetString 天然满足本接口，session 层可直接传入。
type CvnsVariableState interface {
	Integer(index uint32) (int32, bool)
	Bit(index uint32) (bool, bool)
	String(index uint32) ([]byte, bool)
	SetInteger(index uint32, value int32) error
	SetBit(index uint32, value bool) error
	SetString(index uint32, bytes []byte) error
}

// CaptureCvnsLocalVariables 对应 CvnsLocalVariables::capture（cvns.rs L52-89）：
// 只导出 starts 之前的持久区间；位图的第 0 位在快照镜像里强制置 1（原版 0x140069270 的语义）。
func CaptureCvnsLocalVariables(state CvnsVariableState, starts CvnsStarts) (*CvnsLocalVariables, error) {
	checked, err := starts.Checked()
	if err != nil {
		return nil, err
	}
	starts = checked
	integers := make([]int32, 0, starts.Integer)
	for i := uint32(0); i < starts.Integer; i++ {
		v, ok := state.Integer(i)
		if !ok {
			return nil, errors.New("CVNS snapshot reads unknown local integer")
		}
		integers = append(integers, v)
	}
	bitBytes := int(starts.Bit >> 3)
	bits := make([]byte, bitBytes)
	for i := 0; i < bitBytes*8; i++ {
		v, ok := state.Bit(uint32(i))
		if !ok {
			return nil, errors.New("CVNS snapshot reads unknown local bit")
		}
		if v {
			bits[i/8] |= 1 << (i % 8)
		}
	}
	if len(bits) != 0 {
		bits[0] |= 1
	}
	strings := make([][]byte, 0, starts.String)
	for i := uint32(0); i < starts.String; i++ {
		s, ok := state.String(i)
		if !ok {
			return nil, errors.New("CVNS snapshot reads unknown local string")
		}
		if len(s) >= 1024 || bytes.IndexByte(s, 0) >= 0 {
			return nil, errors.New("CVNS snapshot local string invalid")
		}
		strings = append(strings, append([]byte(nil), s...))
	}
	return &CvnsLocalVariables{Starts: starts, Integers: integers, Bits: bits, Strings: strings}, nil
}

// ApplyToState 对应 CvnsLocalVariables::apply_to_state（cvns.rs L91-115）。
// 注意位图按整字节恢复（含 starts.Bit 之后的补齐位），字符串与整数只覆盖快照中存在的项。
func (v *CvnsLocalVariables) ApplyToState(state CvnsVariableState, expected CvnsStarts) error {
	if v.Starts != expected {
		return errors.New("CVNS snapshot persistent starts disagree with startup script")
	}
	for i, value := range v.Integers {
		if err := state.SetInteger(uint32(i), value); err != nil {
			return err
		}
	}
	for byteIdx, b := range v.Bits {
		for bit := 0; bit < 8; bit++ {
			if err := state.SetBit(uint32(byteIdx*8+bit), b&(1<<bit) != 0); err != nil {
				return err
			}
		}
	}
	for i, s := range v.Strings {
		if err := state.SetString(uint32(i), s); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 文本对象（TextObject / RecordedGlyph 的序列化子集）
// ---------------------------------------------------------------------------

// CvnsLineBreakRules 对应 render/message.rs L124-134 的 LineBreakRules。
type CvnsLineBreakRules struct {
	MaxOverflow int32
	Hanging     []byte
	Inseparable []byte
}

// CvnsRecordedGlyph 对应 render/message/output.rs L22-50 的 RecordedGlyph。
type CvnsRecordedGlyph struct {
	SnapshotIndices *[2]uint32 // 仅用于无损重编码；渲染只用逻辑字段
	Face            []byte
	Bold            bool
	RevisionAlpha   bool
	Code            uint16
	Position        [2]int32
	Size            uint32
	Colors          [2]uint32
	Gradient        uint32
	Outline         [2]uint32
	DelayMs         uint32
	ElapsedMs       uint32
	DurationMs      uint32
	Active          bool
	Shown           bool
	Opacity         uint32
	RevealMode      uint32
	RevealWidth     uint32
}

// CvnsTextObject 对应 render/message.rs L140-227 的 TextObject（字段逐一照抄）。
type CvnsTextObject struct {
	FontFace        []byte
	Face            []byte // Rust 为 Arc<[u8]>，共享优化与语义无关
	Bold            bool
	RevisionAlpha   bool
	ScaleBits       uint32
	LogicalSize     [2]int32
	Position        [2]int32
	Area            [4]int32
	Cursor          [2]int32
	RubyLines       [32]uint32
	LayoutScratch   [2]uint32
	Glyphs          []CvnsRecordedGlyph
	GlyphSize       int32
	Spacing         [2]int32
	Color           uint32
	DecorationColor uint32
	OutlineMode     uint32
	GlyphParameter  uint32
	Decoration      int32
	Reveal          [2]int32
	CharDelay       int32
	Layer           int32
	Visible         bool
	Ruby            bool
	RubyEveryLine   bool
	RubySize        int32
	RubySpacing     int32
	LineBreak       *CvnsLineBreakRules
	GlyphCapacity   uint32
}

// ---------------------------------------------------------------------------
// 窗口
// ---------------------------------------------------------------------------

// CvnsWindow 对应 render/message/cvns.rs L39-58 的 CvnsWindow。
type CvnsWindow struct {
	Position    [2]int32
	Size        [2]int32
	Area        [4]int32
	Cursor      [2]int32
	GlyphSize   int32
	Spacing     [2]int32
	Face        []byte
	Colors      [2]uint32
	GradientDir uint32
	CharDelayMs int32
	Reveal      [2]int32
	Kinsoku     bool
	Visible     bool
	Z           int32
	Ruby        bool
	RubySize    int32
	RubySpacing int32
	RubyAlways  bool
}

// DefaultCvnsWindow 对应 CvnsWindow 的 Default 实现（render/message/cvns.rs L60-83）。
func DefaultCvnsWindow() CvnsWindow {
	return CvnsWindow{
		GlyphSize:   24,
		Colors:      [2]uint32{0x00ff_ffff, 0x00ff_ffff},
		CharDelayMs: 30,
		Kinsoku:     true,
		Visible:     true,
		Z:           1,
		RubySize:    12,
	}
}

// cvnsWindowNewText 对应 CvnsWindow::new_text（render/message/cvns.rs L100-134）。
func cvnsWindowNewText(win *CvnsWindow, defaultFace []byte, screenSize [2]int32) CvnsTextObject {
	text := CvnsTextObject{
		FontFace:        append([]byte(nil), defaultFace...),
		Face:            append([]byte(nil), defaultFace...),
		ScaleBits:       math.Float32bits(1.0),
		LogicalSize:     screenSize,
		Color:           0xff_ffff,
		DecorationColor: 0xff_ffff,
		OutlineMode:     2,
		CharDelay:       30,
		Layer:           1,
		Visible:         true,
		RubySize:        12,
		GlyphCapacity:   4096,
	}
	cvnsSyncWindowMetadata(&text, win, false, defaultFace)
	return text
}

// cvnsSyncWindowMetadata 对应 CvnsWindow::sync_metadata_to_text（render/message/cvns.rs L136-162）。
func cvnsSyncWindowMetadata(text *CvnsTextObject, win *CvnsWindow, paused bool, defaultFace []byte) {
	text.Position = win.Position
	text.Area = win.Area
	text.Cursor = win.Cursor
	text.GlyphSize = win.GlyphSize
	text.Spacing = win.Spacing
	text.Color = win.Colors[0]
	text.DecorationColor = win.Colors[1]
	text.Decoration = int32(win.GradientDir)
	text.Reveal = win.Reveal
	text.CharDelay = win.CharDelayMs
	text.Layer = win.Z
	text.Visible = win.Visible && !paused
	text.Ruby = win.Ruby
	text.RubySize = win.RubySize
	text.RubySpacing = win.RubySpacing
	text.RubyEveryLine = win.RubyAlways
	text.FontFace = append([]byte(nil), win.Face...)
	face := win.Face
	if len(face) == 0 {
		face = defaultFace
	}
	text.Face = append([]byte(nil), face...)
}

// ---------------------------------------------------------------------------
// 精灵
// ---------------------------------------------------------------------------

// 精灵种类（Rust CvnsSpriteKind，render/scene/cvns.rs L273-278）。
const (
	CvnsSpriteImage uint8 = iota
	CvnsSpriteVideo
	CvnsSpriteSolidRect
)

// CvnsSpriteKind 是 CvnsSpriteKind 枚举的扁平表示：Kind 为 0/1/2，SolidRect 时 Color 有效。
type CvnsSpriteKind struct {
	Kind  uint8
	Color uint32
}

// CvnsAnimFrame 对应 render/scene/cvns.rs L280-291（可比较，供非默认帧筛选）。
type CvnsAnimFrame struct {
	ImageSlot  int16
	Sx         int16
	Sy         int16
	Sw         int16
	Sh         int16
	Ox         int16
	Oy         int16
	DurationMs int16
	NextFrame  int16
}

// CvnsSpriteAnim 对应 render/scene/cvns.rs L293-298。
type CvnsSpriteAnim struct {
	Track        int16
	CurrentFrame int16
	RemainingMs  uint32
}

// CvnsMoveTween 对应 render/scene/cvns.rs L300-315。
type CvnsMoveTween struct {
	Active     bool
	StartX     int32
	StartY     int32
	StartAlpha int32
	DstX       int32
	DstY       int32
	CtrlX      int32
	CtrlY      int32
	DstAlpha   int32
	Flags      uint32
	DurationMs uint32
	ElapsedMs  uint32
	DelayMs    uint32
}

// CvnsCurtainTile 对应 render/scene/cvns.rs L317-326。
type CvnsCurtainTile struct {
	Sx    int32
	Sy    int32
	Ex    int32
	Ey    int32
	Dx    int32
	Dy    int32
	Alpha uint16
}

// CvnsCurtain 对应 render/scene/cvns.rs L328-342。
type CvnsCurtain struct {
	Mode           uint32
	DeleteOnFinish bool
	Cols           uint32
	Rows           uint32
	IntervalMs     uint32
	Steps          uint32
	BandSize       int32
	DelayStep      uint32
	Speed          int32
	ElapsedMs      uint32
	WavePhase      uint32
	Tiles          []CvnsCurtainTile
}

// CvnsSprite 对应 render/scene/cvns.rs L344-373 的 CvnsSprite。
type CvnsSprite struct {
	Kind           CvnsSpriteKind
	Visible        bool
	FinishedDelete bool
	Dirty          bool
	ImageSlot      int16
	SrcRect        [4]int32
	X              int32
	Y              int32
	W              int32
	H              int32
	OriginX        int32
	OriginY        int32
	ScaleX         int32
	ScaleY         int32
	Rotation       int32
	Z              int32
	BlendMode      int16
	ColorStrength  int16
	Color          uint32
	Alpha          uint16
	Flags          uint32
	MaskMode       int16
	Anim           *CvnsSpriteAnim
	Playlists      [CvnsPlaylists]int16
	Frames         []CvnsAnimFrame
	MoveTween      *CvnsMoveTween
	Curtain        *CvnsCurtain
}

// DefaultCvnsSprite 对应 CvnsSprite 的 Default 实现（render/scene/cvns.rs L375-407）。
func DefaultCvnsSprite() CvnsSprite {
	sp := CvnsSprite{
		Kind:          CvnsSpriteKind{Kind: CvnsSpriteImage},
		Visible:       true,
		ImageSlot:     -1,
		ScaleX:        1000,
		ScaleY:        1000,
		Z:             1,
		ColorStrength: 256,
		Alpha:         256,
		MaskMode:      -1,
		Frames:        make([]CvnsAnimFrame, CvnsAnimFrames),
	}
	for i := range sp.Playlists {
		sp.Playlists[i] = -1
	}
	return sp
}

// ---------------------------------------------------------------------------
// 图像层与图像缓冲
// ---------------------------------------------------------------------------

// SavedLayerPixels 的 Kind（Rust SavedLayerPixels 枚举，cvns.rs L118-135）。
const (
	CvnsPixelsBlankFill uint8 = iota
	CvnsPixelsAsset
	CvnsPixelsRawLzss
)

// SavedLayerPixels 是 Rust SavedLayerPixels 枚举的扁平表示：
//   - BlankFill：Width/Height/Color；
//   - Asset：Name/Part/Frame（Frame 为 nil 表示 None）；
//   - RawLzss：Width/Height/Packed。
type SavedLayerPixels struct {
	Kind   uint8
	Width  uint32
	Height uint32
	Color  uint32
	Name   []byte
	Part   []byte
	Frame  *uint32
	Packed []byte
}

// SavedCvnsLayer 对应 cvns.rs L137-149。
type SavedCvnsLayer struct {
	Source     SavedLayerPixels
	UseAlpha   bool
	Dx         int32
	Dy         int32
	FilterMode uint32
	FilterArg  int32
	Monochrome uint32
	HslFrom    int32
	HslTo      int32
	RgbMul     int32
}

// 遮罩来源（Rust SavedMaskSource，cvns.rs L296-304）；Kind 即盘上 tag：1=Asset，2=RawLzss。
const (
	CvnsMaskAsset   uint8 = 1
	CvnsMaskRawLzss uint8 = 2
)

// SavedMaskSource 是 Rust SavedMaskSource 枚举的扁平表示。
type SavedMaskSource struct {
	Kind   uint8
	Name   []byte
	Width  uint32
	Height uint32
	Packed []byte
}

// SavedCvnsImageBuffer 对应 cvns.rs L306-311。
type SavedCvnsImageBuffer struct {
	Layers       []*SavedCvnsLayer // 长度 CVNS_LAYERS
	HasComposite bool
	Mask         *SavedMaskSource
}

// SavedCvnsMaskTransition 对应 cvns.rs L385-395。
type SavedCvnsMaskTransition struct {
	SpriteSlot uint16
	Reveal     bool
	DurationMs uint32
	RampMs     uint32
	ElapsedMs  uint32
	Width      uint32
	Height     uint32
	MaskPacked []byte
}

// CvnsMaskTransition 是运行时遮罩过渡（render/scene/cvns.rs L993-1006）的纯数据子集。
type CvnsMaskTransition struct {
	SpriteSlot uint16
	Reveal     bool
	DurationMs uint32
	RampMs     uint32
	ElapsedMs  uint32
	Width      uint32
	Height     uint32
	Mask       []byte
	Thresholds [256]uint32
}

// CvnsComputeThresholds 对应 CvnsMaskTransition::compute_thresholds（render/scene/cvns.rs L1030-1036）。
func CvnsComputeThresholds(durationMs uint32) [256]uint32 {
	var thresholds [256]uint32
	for i := range thresholds {
		thresholds[i] = uint32(uint64(i) * uint64(durationMs) / 255)
	}
	return thresholds
}

// Restore 对应 SavedCvnsMaskTransition::restore（cvms.rs L411-425）：
// 像素预算按 width*height*4 扣除，遮罩用 LZSS 解压出 width*height 字节。
func (t *SavedCvnsMaskTransition) Restore(budget *int) (*CvnsMaskTransition, error) {
	pixels, err := cvnsChargePixels(budget, t.Width, t.Height)
	if err != nil {
		return nil, err
	}
	mask, err := LZSSDecode(t.MaskPacked, pixels/4)
	if err != nil {
		return nil, err
	}
	return &CvnsMaskTransition{
		SpriteSlot: t.SpriteSlot,
		Reveal:     t.Reveal,
		DurationMs: t.DurationMs,
		RampMs:     t.RampMs,
		ElapsedMs:  t.ElapsedMs,
		Width:      t.Width,
		Height:     t.Height,
		Mask:       mask,
		Thresholds: CvnsComputeThresholds(t.DurationMs),
	}, nil
}

// cvnsChargePixels 对应 cvns.rs L277-294：尺寸非零且不超过 MAX_DIM，字节数不超过
// MAX_PAYLOAD（64MiB），并从预算中扣除。
func cvnsChargePixels(budget *int, width, height uint32) (int, error) {
	if width == 0 || height == 0 || width > CvnsMaxDim || height > CvnsMaxDim {
		return 0, errors.New("CVNS snapshot image dimensions out of bounds")
	}
	bytes := uint64(width) * uint64(height) * 4
	if bytes > cvnsMaxPayload {
		return 0, errors.New("CVNS snapshot image exceeds single-image limit")
	}
	if budget == nil || *budget < 0 || uint64(*budget) < bytes {
		return 0, errors.New("CVNS snapshot image allocation exceeds budget")
	}
	*budget -= int(bytes)
	return int(bytes), nil
}

// ---------------------------------------------------------------------------
// 消息与按钮
// ---------------------------------------------------------------------------

// CvnsButtonState 对应 render/message/cvns.rs L165-174。
type CvnsButtonState struct {
	ImageSlot int16
	Sx        int16
	Sy        int16
	Sw        int16
	Sh        int16
	Dx        int16
	Dy        int16
}

// CvnsInlineButton 对应 render/message/cvns.rs L176-185。
type CvnsInlineButton struct {
	Enabled    bool
	SpriteSlot uint16
	CurState   uint16
	PrevState  uint16
	Hit        [4]int32
	States     [CvnsButtonStates]CvnsButtonState
}

// SavedCvnsMessage 对应 cvns.rs L428-444。
type SavedCvnsMessage struct {
	WinSlot          int
	X                int32
	Y                int32
	W                int32
	H                int32
	Visible          bool
	Paused           bool
	WaitCursorMode   uint16
	WaitCursorOffset [2]int16
	AttachedFlags    [CvnsLocalSprites]bool
	AttachedOffsets  [CvnsLocalSprites][2]int16
	LocalImages      []*SavedCvnsLayer
	LocalSprites     []*CvnsSprite
	Buttons          [CvnsInlineButtons]CvnsInlineButton
}

// ---------------------------------------------------------------------------
// 淡变与地震
// ---------------------------------------------------------------------------

// CvnsFade 对应 render/scene/cvns.rs L961-967。
type CvnsFade struct {
	ToNormal   bool
	Color      uint32
	DurationMs uint32
	ElapsedMs  uint32
}

// CvnsQuake 对应 render/scene/cvns.rs L1071-1084；rng 在 Rust 是私有字段。
type CvnsQuake struct {
	Kind       uint32
	Amplitude  int32
	IntervalMs uint32
	Count      int32
	Phase      uint32
	Paused     bool
	ElapsedMs  uint32
	StepCount  int32
	OffsetX    int32
	OffsetY    int32
	rng        uint32
}

// RNG 返回内部随机状态（Rust CvnsQuake::rng）。
func (q CvnsQuake) RNG() uint32 { return q.rng }

// NewCvnsQuakeFromSaved 对应 CvnsQuake::from_saved（render/scene/cvns.rs L1091-1118）。
func NewCvnsQuakeFromSaved(kind uint32, amplitude int32, intervalMs uint32, count int32, phase uint32, paused bool, elapsedMs uint32, stepCount int32, offsetX, offsetY int32, rng uint32) CvnsQuake {
	return CvnsQuake{
		Kind: kind, Amplitude: amplitude, IntervalMs: intervalMs, Count: count,
		Phase: phase, Paused: paused, ElapsedMs: elapsedMs, StepCount: stepCount,
		OffsetX: offsetX, OffsetY: offsetY, rng: rng,
	}
}

// ---------------------------------------------------------------------------
// 快照根类型
// ---------------------------------------------------------------------------

// CvnsSnapshot 对应 cvns.rs L504-543 的 CvnsSnapshot。
// map 键即 Rust BTreeMap 的键；编码时按键排序以复现 BTreeMap 的确定顺序。
// CgSeen 用 map[string]struct{} 承载 BTreeSet<Vec<u8>>（Go 不能以 []byte 为键）。
type CvnsSnapshot struct {
	SaveTitle          []byte
	SceneTitle         []byte
	ScriptNames        [4][]byte
	ScriptSizes        [4]uint32
	ActiveSlot         uint32
	Pc                 uint32
	RepeatCount        uint32
	Timers             [10]uint32
	Popup              uint32
	Callbacks          []byte
	StackPointer       uint32
	FrameDepth         uint32
	Frames             [64]uint32
	Stack              []byte
	SystemResults      [11]uint32
	ScriptData         []byte
	Variables          CvnsLocalVariables
	ClearColor         uint32
	ClearDepth         bool
	BackdropDisabled   bool
	LayerFadeAlpha     *uint16
	Fade               *CvnsFade
	MaskTransition     *SavedCvnsMaskTransition
	Quake              *CvnsQuake
	CgSeen             map[string]struct{}
	Images             map[uint16]SavedCvnsImageBuffer
	Sprites            map[uint16]CvnsSprite
	TextShadow         bool
	ReadSkip           bool
	AutoSkip           bool
	AutoWaitElapsedMs  uint32
	ClickWaitElapsedMs uint32
	Windows            map[uint16]CvnsWindow
	Texts              map[uint16]*CvnsTextObject
	Messages           map[uint16]*SavedCvnsMessage
	Audio              []byte
	History            []byte
}

// HasCmvsRsRecords 对应 CvnsSnapshot::has_cmvs_rs_records（cvns.rs L671-673）：
// 只检查前两字节是否为 0xa00 记录 tag。
func HasCmvsRsRecords(data []byte) bool {
	return len(data) >= 10 && binary.LittleEndian.Uint16(data) == 0xa00
}

// ParseCvnsSnapshot 对应 CvnsSnapshot::decode（cvns.rs L721-814）。
// 返回的 int 为消费的字节数：成功时等于 len(data)，失败时为 0（记录流自定界，无部分解析）。
func ParseCvnsSnapshot(data []byte) (*CvnsSnapshot, int, error) {
	records, err := cvnsParseRecords(data)
	if err != nil {
		return nil, 0, err
	}
	vmBody, err := cvnsUniqueBody(data, records, 0xa00)
	if err != nil {
		for _, rec := range records {
			if rec.Tag >= 0x100 && rec.Tag < 0xa00 {
				return nil, 0, errors.New("native cvns.exe CSP1 snapshot payload is not supported")
			}
		}
		return nil, 0, err
	}
	vm, err := decodeCvnsVMBlock(vmBody)
	if err != nil {
		return nil, 0, err
	}
	sceneBody, err := cvnsUniqueBody(data, records, 0xa01)
	if err != nil {
		return nil, 0, err
	}
	scene, err := decodeCvnsSceneMeta(sceneBody)
	if err != nil {
		return nil, 0, err
	}
	msgBody, err := cvnsUniqueBody(data, records, 0xa04)
	if err != nil {
		return nil, 0, err
	}
	textShadow, readSkip, autoSkip, autoWait, clickWait, err := decodeCvnsMessageMeta(msgBody)
	if err != nil {
		return nil, 0, err
	}
	audioBody, err := cvnsUniqueBody(data, records, 0xa08)
	if err != nil {
		return nil, 0, err
	}
	historyBody, err := cvnsUniqueBody(data, records, 0xa09)
	if err != nil {
		return nil, 0, err
	}

	images := make(map[uint16]SavedCvnsImageBuffer)
	sprites := make(map[uint16]CvnsSprite)
	windows := make(map[uint16]CvnsWindow)
	texts := make(map[uint16]*CvnsTextObject)
	messages := make(map[uint16]*SavedCvnsMessage)

	for _, rec := range records {
		body := data[rec.BodyStart:rec.BodyEnd]
		switch rec.Tag {
		case 0xa00, 0xa01, 0xa04, 0xa08, 0xa09:
		case 0xa02:
			slot, err := cvnsRequireSlot(rec, CvnsImages)
			if err != nil {
				return nil, 0, err
			}
			buf, err := decodeCvnsImageBuffer(body)
			if err != nil {
				return nil, 0, err
			}
			if err := cvnsInsertUnique(images, slot, buf); err != nil {
				return nil, 0, err
			}
		case 0xa03:
			slot, err := cvnsRequireSlot(rec, CvnsSprites)
			if err != nil {
				return nil, 0, err
			}
			r := newCvnsReader(body)
			sp, err := readCvnsSprite(r, CvnsImages)
			if err != nil {
				return nil, 0, err
			}
			if err := r.finish(); err != nil {
				return nil, 0, err
			}
			if err := cvnsInsertUnique(sprites, slot, sp); err != nil {
				return nil, 0, err
			}
		case 0xa05:
			slot, err := cvnsRequireSlot(rec, CvnsWindows)
			if err != nil {
				return nil, 0, err
			}
			win, err := decodeCvnsWindow(body)
			if err != nil {
				return nil, 0, err
			}
			if err := cvnsInsertUnique(windows, slot, win); err != nil {
				return nil, 0, err
			}
		case 0xa06:
			slot, err := cvnsRequireSlot(rec, CvnsWindows)
			if err != nil {
				return nil, 0, err
			}
			text, err := decodeCvnsText(body)
			if err != nil {
				return nil, 0, err
			}
			if err := cvnsInsertUnique(texts, slot, &text); err != nil {
				return nil, 0, err
			}
		case 0xa07:
			slot, err := cvnsRequireSlot(rec, CvnsMessages)
			if err != nil {
				return nil, 0, err
			}
			msg, err := decodeCvnsMessage(body)
			if err != nil {
				return nil, 0, err
			}
			if err := cvnsInsertUnique(messages, slot, &msg); err != nil {
				return nil, 0, err
			}
		default:
			return nil, 0, errors.New("unexpected record tag in CVNS snapshot")
		}
	}

	snap := &CvnsSnapshot{
		SaveTitle:          vm.SaveTitle,
		SceneTitle:         vm.SceneTitle,
		ScriptNames:        vm.ScriptNames,
		ScriptSizes:        vm.ScriptSizes,
		ActiveSlot:         vm.ActiveSlot,
		Pc:                 vm.Pc,
		RepeatCount:        vm.RepeatCount,
		Timers:             vm.Timers,
		Popup:              vm.Popup,
		Callbacks:          vm.Callbacks,
		StackPointer:       vm.StackPointer,
		FrameDepth:         vm.FrameDepth,
		Frames:             vm.Frames,
		Stack:              vm.Stack,
		SystemResults:      vm.SystemResults,
		ScriptData:         vm.ScriptData,
		Variables:          vm.Variables,
		ClearColor:         scene.ClearColor,
		ClearDepth:         scene.ClearDepth,
		BackdropDisabled:   scene.BackdropDisabled,
		LayerFadeAlpha:     scene.LayerFadeAlpha,
		Fade:               scene.Fade,
		MaskTransition:     scene.MaskTransition,
		Quake:              scene.Quake,
		CgSeen:             scene.CgSeen,
		Images:             images,
		Sprites:            sprites,
		TextShadow:         textShadow,
		ReadSkip:           readSkip,
		AutoSkip:           autoSkip,
		AutoWaitElapsedMs:  autoWait,
		ClickWaitElapsedMs: clickWait,
		Windows:            windows,
		Texts:              texts,
		Messages:           messages,
		Audio:              append([]byte(nil), audioBody...),
		History:            append([]byte(nil), historyBody...),
	}
	return snap, len(data), nil
}

// Encode 对应 CvnsSnapshot::encode（cvns.rs L675-719）。
// Rust 返回 Result；Go 保留同名错误语义，故签名带 error（父任务示例的 `Encode() []byte` 是“之类”的简写）。
func (s *CvnsSnapshot) Encode() ([]byte, error) {
	w := &cvnsWriter{}
	vmBody, err := s.encodeVMBlock()
	if err != nil {
		return nil, err
	}
	if err := w.record(0xa00, nil, vmBody); err != nil {
		return nil, err
	}
	sceneBody, err := s.encodeSceneMeta()
	if err != nil {
		return nil, err
	}
	if err := w.record(0xa01, nil, sceneBody); err != nil {
		return nil, err
	}
	for _, slot := range cvnsSortedU16Keys(s.Images) {
		if int(slot) >= CvnsImages {
			return nil, errors.New("CVNS image slot out of bounds")
		}
		buf := s.Images[slot]
		body, err := encodeCvnsImageBuffer(&buf)
		if err != nil {
			return nil, err
		}
		slotCopy := slot
		if err := w.record(0xa02, &slotCopy, body); err != nil {
			return nil, err
		}
	}
	for _, slot := range cvnsSortedU16Keys(s.Sprites) {
		if int(slot) >= CvnsSprites {
			return nil, errors.New("CVNS sprite slot out of bounds")
		}
		sp := s.Sprites[slot]
		body, err := writeCvnsSprite(nil, &sp)
		if err != nil {
			return nil, err
		}
		slotCopy := slot
		if err := w.record(0xa03, &slotCopy, body); err != nil {
			return nil, err
		}
	}
	if err := w.record(0xa04, nil, s.encodeMessageMeta()); err != nil {
		return nil, err
	}
	for _, slot := range cvnsSortedU16Keys(s.Windows) {
		if int(slot) >= CvnsWindows {
			return nil, errors.New("CVNS window slot out of bounds")
		}
		win := s.Windows[slot]
		body, err := encodeCvnsWindow(&win)
		if err != nil {
			return nil, err
		}
		slotCopy := slot
		if err := w.record(0xa05, &slotCopy, body); err != nil {
			return nil, err
		}
	}
	for _, slot := range cvnsSortedU16Keys(s.Texts) {
		if int(slot) >= CvnsWindows {
			return nil, errors.New("CVNS text slot out of bounds")
		}
		if s.Texts[slot] == nil {
			return nil, errors.New("CVNS text slot is nil")
		}
		body, err := encodeCvnsText(s.Texts[slot])
		if err != nil {
			return nil, err
		}
		slotCopy := slot
		if err := w.record(0xa06, &slotCopy, body); err != nil {
			return nil, err
		}
	}
	for _, slot := range cvnsSortedU16Keys(s.Messages) {
		if int(slot) >= CvnsMessages {
			return nil, errors.New("CVNS message slot out of bounds")
		}
		if s.Messages[slot] == nil {
			return nil, errors.New("CVNS message slot is nil")
		}
		body, err := encodeCvnsMessage(s.Messages[slot])
		if err != nil {
			return nil, err
		}
		slotCopy := slot
		if err := w.record(0xa07, &slotCopy, body); err != nil {
			return nil, err
		}
	}
	if err := w.record(0xa08, nil, s.Audio); err != nil {
		return nil, err
	}
	if err := w.record(0xa09, nil, s.History); err != nil {
		return nil, err
	}
	return w.out, nil
}

// ---------------------------------------------------------------------------
// VM 块（0xa00）
// ---------------------------------------------------------------------------

type cvnsDecodedVM struct {
	SaveTitle     []byte
	SceneTitle    []byte
	ScriptNames   [4][]byte
	ScriptSizes   [4]uint32
	ActiveSlot    uint32
	Pc            uint32
	RepeatCount   uint32
	Timers        [10]uint32
	Popup         uint32
	Callbacks     []byte
	StackPointer  uint32
	FrameDepth    uint32
	Frames        [64]uint32
	Stack         []byte
	SystemResults [11]uint32
	ScriptData    []byte
	Variables     CvnsLocalVariables
}

// encodeVMBlock 对应 cvns.rs L816-863。
func (s *CvnsSnapshot) encodeVMBlock() ([]byte, error) {
	out := make([]byte, 0, 4096)
	out = binary.LittleEndian.AppendUint32(out, CvnsSnapshotSchemaVersion)
	out = cvnsPutBytes(out, s.SaveTitle)
	out = cvnsPutBytes(out, s.SceneTitle)
	for _, name := range s.ScriptNames {
		out = cvnsPutBytes(out, name)
	}
	for _, size := range s.ScriptSizes {
		out = binary.LittleEndian.AppendUint32(out, size)
	}
	// 顺序与 Rust 结构体字面量一致：active_slot, pc, repeat_count, popup, stack_pointer, frame_depth。
	for _, word := range []uint32{s.ActiveSlot, s.Pc, s.RepeatCount, s.Popup, s.StackPointer, s.FrameDepth} {
		out = binary.LittleEndian.AppendUint32(out, word)
	}
	for _, t := range s.Timers {
		out = binary.LittleEndian.AppendUint32(out, t)
	}
	out = cvnsPutBytes(out, s.Callbacks)
	for _, f := range s.Frames {
		out = binary.LittleEndian.AppendUint32(out, f)
	}
	out = cvnsPutBytes(out, s.Stack)
	for _, res := range s.SystemResults {
		out = binary.LittleEndian.AppendUint32(out, res)
	}
	out = cvnsPutBytes(out, s.ScriptData)
	out = binary.LittleEndian.AppendUint32(out, s.Variables.Starts.Bit)
	out = binary.LittleEndian.AppendUint32(out, s.Variables.Starts.Integer)
	out = binary.LittleEndian.AppendUint32(out, s.Variables.Starts.String)
	for _, v := range s.Variables.Integers {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	out = append(out, s.Variables.Bits...)
	for _, str := range s.Variables.Strings {
		if len(str) >= 1024 || bytes.IndexByte(str, 0) >= 0 {
			return nil, errors.New("CVNS snapshot variable string invalid")
		}
		out = cvnsPutBytes(out, str)
	}
	return out, nil
}

// decodeCvnsVMBlock 对应 cvns.rs L1017-1096。
func decodeCvnsVMBlock(data []byte) (cvnsDecodedVM, error) {
	var d cvnsDecodedVM
	r := newCvnsReader(data)
	version, err := r.u32()
	if err != nil {
		return d, err
	}
	if version != CvnsSnapshotSchemaVersion {
		return d, errors.New("unsupported CVNS snapshot VM block version")
	}
	if d.SaveTitle, err = cvnsReadBytes(r, 256); err != nil {
		return d, err
	}
	if d.SceneTitle, err = cvnsReadBytes(r, 256); err != nil {
		return d, err
	}
	for i := 0; i < 4; i++ {
		if d.ScriptNames[i], err = cvnsReadBytes(r, 256); err != nil {
			return d, err
		}
	}
	for i := 0; i < 4; i++ {
		if d.ScriptSizes[i], err = r.u32(); err != nil {
			return d, err
		}
	}
	six, err := r.words(6)
	if err != nil {
		return d, err
	}
	d.ActiveSlot, d.Pc, d.RepeatCount, d.Popup, d.StackPointer, d.FrameDepth =
		six[0], six[1], six[2], six[3], six[4], six[5]
	ten, err := r.words(10)
	if err != nil {
		return d, err
	}
	copy(d.Timers[:], ten)
	if d.Callbacks, err = cvnsReadBytes(r, 1796); err != nil {
		return d, err
	}
	if len(d.Callbacks) != 1796 {
		return d, errors.New("CVNS snapshot callback table length mismatch")
	}
	frames, err := r.words(64)
	if err != nil {
		return d, err
	}
	copy(d.Frames[:], frames)
	if d.Stack, err = cvnsReadBytes(r, 0x10000); err != nil {
		return d, err
	}
	if len(d.Stack) != 0x10000 {
		return d, errors.New("CVNS snapshot stack size mismatch")
	}
	eleven, err := r.words(11)
	if err != nil {
		return d, err
	}
	copy(d.SystemResults[:], eleven)
	if d.ScriptData, err = cvnsReadBytes(r, 0x30_0000); err != nil {
		return d, err
	}
	bit, err := r.u32()
	if err != nil {
		return d, err
	}
	integer, err := r.u32()
	if err != nil {
		return d, err
	}
	str, err := r.u32()
	if err != nil {
		return d, err
	}
	starts, err := CvnsStarts{Bit: bit, Integer: integer, String: str}.Checked()
	if err != nil {
		return d, err
	}
	d.Variables.Starts = starts
	for i := uint32(0); i < starts.Integer; i++ {
		v, err := r.i32()
		if err != nil {
			return d, err
		}
		d.Variables.Integers = append(d.Variables.Integers, v)
	}
	bitBytes := int(starts.Bit >> 3)
	bits, err := r.take(bitBytes)
	if err != nil {
		return d, err
	}
	d.Variables.Bits = append([]byte(nil), bits...)
	for i := uint32(0); i < starts.String; i++ {
		s, err := cvnsReadBytes(r, 1023)
		if err != nil {
			return d, err
		}
		if bytes.IndexByte(s, 0) >= 0 {
			return d, errors.New("CVNS snapshot variable string contains NUL")
		}
		d.Variables.Strings = append(d.Variables.Strings, s)
	}
	if err := r.finish(); err != nil {
		return d, err
	}
	return d, nil
}

// ---------------------------------------------------------------------------
// 场景元数据（0xa01）
// ---------------------------------------------------------------------------

type cvnsDecodedSceneMeta struct {
	ClearColor       uint32
	ClearDepth       bool
	BackdropDisabled bool
	LayerFadeAlpha   *uint16
	Fade             *CvnsFade
	MaskTransition   *SavedCvnsMaskTransition
	Quake            *CvnsQuake
	CgSeen           map[string]struct{}
}

// encodeSceneMeta 对应 cvns.rs L865-923。
func (s *CvnsSnapshot) encodeSceneMeta() ([]byte, error) {
	out := make([]byte, 0, 256)
	out = binary.LittleEndian.AppendUint32(out, s.ClearColor)
	out = append(out, cvnsBoolByte(s.ClearDepth), cvnsBoolByte(s.BackdropDisabled))
	if s.LayerFadeAlpha != nil {
		out = append(out, 1)
		out = binary.LittleEndian.AppendUint16(out, *s.LayerFadeAlpha)
	} else {
		out = append(out, 0)
	}
	if f := s.Fade; f != nil {
		out = append(out, 1, cvnsBoolByte(f.ToNormal))
		out = binary.LittleEndian.AppendUint32(out, f.Color)
		out = binary.LittleEndian.AppendUint32(out, f.DurationMs)
		out = binary.LittleEndian.AppendUint32(out, f.ElapsedMs)
	} else {
		out = append(out, 0)
	}
	if tr := s.MaskTransition; tr != nil {
		out = append(out, 1)
		out = binary.LittleEndian.AppendUint16(out, tr.SpriteSlot)
		out = append(out, cvnsBoolByte(tr.Reveal))
		out = binary.LittleEndian.AppendUint32(out, tr.DurationMs)
		out = binary.LittleEndian.AppendUint32(out, tr.RampMs)
		out = binary.LittleEndian.AppendUint32(out, tr.ElapsedMs)
		out = binary.LittleEndian.AppendUint32(out, tr.Width)
		out = binary.LittleEndian.AppendUint32(out, tr.Height)
		out = cvnsPutBytes(out, tr.MaskPacked)
	} else {
		out = append(out, 0)
	}
	if q := s.Quake; q != nil {
		out = append(out, 1)
		out = binary.LittleEndian.AppendUint32(out, q.Kind)
		out = binary.LittleEndian.AppendUint32(out, uint32(q.Amplitude))
		out = binary.LittleEndian.AppendUint32(out, q.IntervalMs)
		out = binary.LittleEndian.AppendUint32(out, uint32(q.Count))
		out = binary.LittleEndian.AppendUint32(out, q.Phase)
		out = append(out, cvnsBoolByte(q.Paused))
		out = binary.LittleEndian.AppendUint32(out, q.ElapsedMs)
		out = binary.LittleEndian.AppendUint32(out, uint32(q.StepCount))
		out = binary.LittleEndian.AppendUint32(out, uint32(q.OffsetX))
		out = binary.LittleEndian.AppendUint32(out, uint32(q.OffsetY))
		out = binary.LittleEndian.AppendUint32(out, q.rng)
	} else {
		out = append(out, 0)
	}
	out = binary.LittleEndian.AppendUint32(out, uint32(len(s.CgSeen)))
	cgKeys := make([]string, 0, len(s.CgSeen))
	for name := range s.CgSeen {
		cgKeys = append(cgKeys, name)
	}
	sort.Strings(cgKeys) // BTreeSet<Vec<u8>> 的字典序
	for _, name := range cgKeys {
		out = cvnsPutBytes(out, []byte(name))
	}
	return out, nil
}

// decodeCvnsSceneMeta 对应 cvns.rs L1098-1184。
func decodeCvnsSceneMeta(data []byte) (cvnsDecodedSceneMeta, error) {
	var d cvnsDecodedSceneMeta
	r := newCvnsReader(data)
	var err error
	if d.ClearColor, err = r.u32(); err != nil {
		return d, err
	}
	if d.ClearDepth, err = cvnsReadBool(r); err != nil {
		return d, err
	}
	if d.BackdropDisabled, err = cvnsReadBool(r); err != nil {
		return d, err
	}
	present, err := cvnsReadBool(r)
	if err != nil {
		return d, err
	}
	if present {
		alpha, err := r.u16()
		if err != nil {
			return d, err
		}
		if alpha > 256 {
			alpha = 256
		}
		d.LayerFadeAlpha = &alpha
	}
	if present, err = cvnsReadBool(r); err != nil {
		return d, err
	}
	if present {
		toNormal, err := cvnsReadBool(r)
		if err != nil {
			return d, err
		}
		color, err := r.u32()
		if err != nil {
			return d, err
		}
		duration, err := r.u32()
		if err != nil {
			return d, err
		}
		elapsed, err := r.u32()
		if err != nil {
			return d, err
		}
		d.Fade = &CvnsFade{ToNormal: toNormal, Color: color, DurationMs: duration, ElapsedMs: elapsed}
	}
	if present, err = cvnsReadBool(r); err != nil {
		return d, err
	}
	if present {
		tr := &SavedCvnsMaskTransition{}
		if tr.SpriteSlot, err = r.u16(); err != nil {
			return d, err
		}
		if int(tr.SpriteSlot) >= CvnsSprites {
			return d, errors.New("CVNS mask transition sprite out of range")
		}
		if tr.Reveal, err = cvnsReadBool(r); err != nil {
			return d, err
		}
		if tr.DurationMs, err = r.u32(); err != nil {
			return d, err
		}
		if tr.RampMs, err = r.u32(); err != nil {
			return d, err
		}
		if tr.ElapsedMs, err = r.u32(); err != nil {
			return d, err
		}
		if tr.Width, err = r.u32(); err != nil {
			return d, err
		}
		if tr.Height, err = r.u32(); err != nil {
			return d, err
		}
		if tr.MaskPacked, err = cvnsReadBytes(r, 0x30_0000); err != nil {
			return d, err
		}
		if tr.DurationMs > math.MaxUint32-tr.RampMs {
			return d, errors.New("CVNS mask transition duration exceeds range")
		}
		d.MaskTransition = tr
	}
	if present, err = cvnsReadBool(r); err != nil {
		return d, err
	}
	if present {
		kind, err := r.u32()
		if err != nil {
			return d, err
		}
		amplitude, err := r.i32()
		if err != nil {
			return d, err
		}
		interval, err := r.u32()
		if err != nil {
			return d, err
		}
		count, err := r.i32()
		if err != nil {
			return d, err
		}
		phase, err := r.u32()
		if err != nil {
			return d, err
		}
		paused, err := cvnsReadBool(r)
		if err != nil {
			return d, err
		}
		elapsed, err := r.u32()
		if err != nil {
			return d, err
		}
		stepCount, err := r.i32()
		if err != nil {
			return d, err
		}
		offsetX, err := r.i32()
		if err != nil {
			return d, err
		}
		offsetY, err := r.i32()
		if err != nil {
			return d, err
		}
		rng, err := r.u32()
		if err != nil {
			return d, err
		}
		q := NewCvnsQuakeFromSaved(kind, amplitude, interval, count, phase, paused, elapsed, stepCount, offsetX, offsetY, rng)
		maxInterval := q.IntervalMs
		if maxInterval < 1 {
			maxInterval = 1
		}
		if q.Phase > 1 || q.StepCount < 0 || q.ElapsedMs >= maxInterval {
			return d, errors.New("invalid CVNS quake progress")
		}
		d.Quake = &q
	}
	cgCount, err := r.u32()
	if err != nil {
		return d, err
	}
	if cgCount > 65536 {
		return d, errors.New("CVNS snapshot CG count exceeds bounds")
	}
	d.CgSeen = make(map[string]struct{})
	for i := uint32(0); i < cgCount; i++ {
		name, err := cvnsReadBytes(r, 256)
		if err != nil {
			return d, err
		}
		d.CgSeen[string(name)] = struct{}{}
	}
	if err := r.finish(); err != nil {
		return d, err
	}
	return d, nil
}

// ---------------------------------------------------------------------------
// 消息元数据（0xa04）
// ---------------------------------------------------------------------------

// encodeMessageMeta 对应 cvns.rs L925-933。
func (s *CvnsSnapshot) encodeMessageMeta() []byte {
	out := make([]byte, 0, 11)
	out = append(out, cvnsBoolByte(s.TextShadow), cvnsBoolByte(s.ReadSkip), cvnsBoolByte(s.AutoSkip))
	out = binary.LittleEndian.AppendUint32(out, s.AutoWaitElapsedMs)
	out = binary.LittleEndian.AppendUint32(out, s.ClickWaitElapsedMs)
	return out
}

// decodeCvnsMessageMeta 对应 cvns.rs L1186-1197。
func decodeCvnsMessageMeta(data []byte) (textShadow, readSkip, autoSkip bool, autoWait, clickWait uint32, err error) {
	r := newCvnsReader(data)
	if textShadow, err = cvnsReadBool(r); err != nil {
		return
	}
	if readSkip, err = cvnsReadBool(r); err != nil {
		return
	}
	if autoSkip, err = cvnsReadBool(r); err != nil {
		return
	}
	if autoWait, err = r.u32(); err != nil {
		return
	}
	clickWait, err = r.u32()
	if err != nil {
		return
	}
	err = r.finish()
	return
}

// ---------------------------------------------------------------------------
// 图像层 / 图像缓冲（0xa02）
// ---------------------------------------------------------------------------

// writeCvnsLayer 对应 cvns.rs L1199-1247。
func writeCvnsLayer(out []byte, l *SavedCvnsLayer) ([]byte, error) {
	switch l.Source.Kind {
	case CvnsPixelsBlankFill:
		out = append(out, 0)
		out = binary.LittleEndian.AppendUint32(out, l.Source.Width)
		out = binary.LittleEndian.AppendUint32(out, l.Source.Height)
		out = binary.LittleEndian.AppendUint32(out, l.Source.Color)
	case CvnsPixelsAsset:
		out = append(out, 1)
		out = cvnsPutBytes(out, l.Source.Name)
		out = cvnsPutBytes(out, l.Source.Part)
		if l.Source.Frame != nil {
			out = append(out, 1)
			out = binary.LittleEndian.AppendUint32(out, *l.Source.Frame)
		} else {
			out = append(out, 0)
		}
	case CvnsPixelsRawLzss:
		out = append(out, 2)
		out = binary.LittleEndian.AppendUint32(out, l.Source.Width)
		out = binary.LittleEndian.AppendUint32(out, l.Source.Height)
		out = cvnsPutBytes(out, l.Source.Packed)
	default:
		return nil, errors.New("unknown CVNS snapshot image source tag")
	}
	out = append(out, cvnsBoolByte(l.UseAlpha))
	// Rust 按 [dx, dy, filter_mode as i32, filter_arg, monochrome as i32, hsl_from, hsl_to, rgb_mul]
	// 以 i32 小端写出；filter_mode/monochrome 是 u32，按位重解释。
	for _, v := range []int32{l.Dx, l.Dy, int32(l.FilterMode), l.FilterArg, int32(l.Monochrome), l.HslFrom, l.HslTo, l.RgbMul} {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	return out, nil
}

// readCvnsLayer 对应 cvns.rs L1249-1282。
func readCvnsLayer(r *cvnsReader) (*SavedCvnsLayer, error) {
	l := &SavedCvnsLayer{}
	tag, err := r.u8()
	if err != nil {
		return nil, err
	}
	switch tag {
	case 0:
		l.Source.Kind = CvnsPixelsBlankFill
		if l.Source.Width, err = r.u32(); err != nil {
			return nil, err
		}
		if l.Source.Height, err = r.u32(); err != nil {
			return nil, err
		}
		if l.Source.Color, err = r.u32(); err != nil {
			return nil, err
		}
	case 1:
		l.Source.Kind = CvnsPixelsAsset
		if l.Source.Name, err = cvnsReadBytes(r, 256); err != nil {
			return nil, err
		}
		if l.Source.Part, err = cvnsReadBytes(r, 256); err != nil {
			return nil, err
		}
		hasFrame, err := cvnsReadBool(r)
		if err != nil {
			return nil, err
		}
		if hasFrame {
			frame, err := r.u32()
			if err != nil {
				return nil, err
			}
			l.Source.Frame = &frame
		}
	case 2:
		l.Source.Kind = CvnsPixelsRawLzss
		if l.Source.Width, err = r.u32(); err != nil {
			return nil, err
		}
		if l.Source.Height, err = r.u32(); err != nil {
			return nil, err
		}
		if l.Source.Packed, err = cvnsReadBytes(r, 0x30_0000); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unknown CVNS snapshot image source tag")
	}
	if l.UseAlpha, err = cvnsReadBool(r); err != nil {
		return nil, err
	}
	if l.Dx, err = r.i32(); err != nil {
		return nil, err
	}
	if l.Dy, err = r.i32(); err != nil {
		return nil, err
	}
	if l.FilterMode, err = r.u32(); err != nil {
		return nil, err
	}
	if l.FilterArg, err = r.i32(); err != nil {
		return nil, err
	}
	if l.Monochrome, err = r.u32(); err != nil {
		return nil, err
	}
	if l.HslFrom, err = r.i32(); err != nil {
		return nil, err
	}
	if l.HslTo, err = r.i32(); err != nil {
		return nil, err
	}
	if l.RgbMul, err = r.i32(); err != nil {
		return nil, err
	}
	return l, nil
}

// encodeCvnsImageBuffer 对应 cvns.rs L1284-1312。
func encodeCvnsImageBuffer(buf *SavedCvnsImageBuffer) ([]byte, error) {
	out := make([]byte, 0, 256)
	for idx, layer := range buf.Layers {
		if layer == nil {
			continue
		}
		out = append(out, byte(idx)) // Rust `idx as u8`；层数固定 16
		var err error
		out, err = writeCvnsLayer(out, layer)
		if err != nil {
			return nil, err
		}
	}
	out = append(out, 0xff, cvnsBoolByte(buf.HasComposite))
	if buf.Mask == nil {
		out = append(out, 0)
	} else {
		switch buf.Mask.Kind {
		case CvnsMaskAsset:
			out = append(out, 1)
			out = cvnsPutBytes(out, buf.Mask.Name)
		case CvnsMaskRawLzss:
			out = append(out, 2)
			out = binary.LittleEndian.AppendUint32(out, buf.Mask.Width)
			out = binary.LittleEndian.AppendUint32(out, buf.Mask.Height)
			out = cvnsPutBytes(out, buf.Mask.Packed)
		default:
			return nil, errors.New("invalid CVNS snapshot mask kind")
		}
	}
	return out, nil
}

// decodeCvnsImageBuffer 对应 cvns.rs L1314-1347。
func decodeCvnsImageBuffer(data []byte) (SavedCvnsImageBuffer, error) {
	var buf SavedCvnsImageBuffer
	buf.Layers = make([]*SavedCvnsLayer, CvnsLayers)
	r := newCvnsReader(data)
	for {
		idx, err := r.u8()
		if err != nil {
			return buf, err
		}
		if idx == 0xff {
			break
		}
		if int(idx) >= CvnsLayers {
			return buf, errors.New("CVNS snapshot image layer outside 0..15")
		}
		if buf.Layers[idx] != nil {
			return buf, errors.New("duplicate CVNS snapshot image layer")
		}
		layer, err := readCvnsLayer(r)
		if err != nil {
			return buf, err
		}
		buf.Layers[idx] = layer
	}
	var err error
	if buf.HasComposite, err = cvnsReadBool(r); err != nil {
		return buf, err
	}
	tag, err := r.u8()
	if err != nil {
		return buf, err
	}
	switch tag {
	case 0:
	case 1:
		name, err := cvnsReadBytes(r, 256)
		if err != nil {
			return buf, err
		}
		buf.Mask = &SavedMaskSource{Kind: CvnsMaskAsset, Name: name}
	case 2:
		mask := &SavedMaskSource{Kind: CvnsMaskRawLzss}
		if mask.Width, err = r.u32(); err != nil {
			return buf, err
		}
		if mask.Height, err = r.u32(); err != nil {
			return buf, err
		}
		if mask.Packed, err = cvnsReadBytes(r, 0x30_0000); err != nil {
			return buf, err
		}
		buf.Mask = mask
	default:
		return buf, errors.New("invalid CVNS snapshot mask kind")
	}
	if err := r.finish(); err != nil {
		return buf, err
	}
	return buf, nil
}

// ---------------------------------------------------------------------------
// 精灵（0xa03，以及消息内的本地精灵）
// ---------------------------------------------------------------------------

// writeCvnsSprite 对应 cvns.rs L1349-1472。
func writeCvnsSprite(out []byte, sp *CvnsSprite) ([]byte, error) {
	switch sp.Kind.Kind {
	case CvnsSpriteImage:
		out = append(out, 0)
	case CvnsSpriteVideo:
		out = append(out, 1)
	case CvnsSpriteSolidRect:
		out = append(out, 2)
		out = binary.LittleEndian.AppendUint32(out, sp.Kind.Color)
	default:
		return nil, errors.New("unknown CVNS snapshot sprite kind")
	}
	out = append(out, cvnsBoolByte(sp.Visible), cvnsBoolByte(sp.FinishedDelete), cvnsBoolByte(sp.Dirty))
	out = binary.LittleEndian.AppendUint16(out, uint16(sp.ImageSlot))
	for _, v := range sp.SrcRect {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	for _, v := range []int32{sp.X, sp.Y, sp.W, sp.H, sp.OriginX, sp.OriginY, sp.ScaleX, sp.ScaleY, sp.Rotation, sp.Z} {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	out = binary.LittleEndian.AppendUint16(out, uint16(sp.BlendMode))
	out = binary.LittleEndian.AppendUint16(out, uint16(sp.ColorStrength))
	out = binary.LittleEndian.AppendUint32(out, sp.Color)
	out = binary.LittleEndian.AppendUint16(out, sp.Alpha)
	out = binary.LittleEndian.AppendUint32(out, sp.Flags)
	out = binary.LittleEndian.AppendUint16(out, uint16(sp.MaskMode))
	if sp.Anim != nil {
		out = append(out, 1)
		out = binary.LittleEndian.AppendUint16(out, uint16(sp.Anim.Track))
		out = binary.LittleEndian.AppendUint16(out, uint16(sp.Anim.CurrentFrame))
		out = binary.LittleEndian.AppendUint32(out, sp.Anim.RemainingMs)
	} else {
		out = append(out, 0)
	}
	for _, p := range sp.Playlists {
		out = binary.LittleEndian.AppendUint16(out, uint16(p))
	}
	defaultFrame := CvnsAnimFrame{}
	type frameEntry struct {
		idx uint16
		f   CvnsAnimFrame
	}
	var nonDefault []frameEntry
	for i, f := range sp.Frames {
		if f != defaultFrame {
			nonDefault = append(nonDefault, frameEntry{uint16(i), f})
		}
	}
	out = binary.LittleEndian.AppendUint16(out, uint16(len(nonDefault)))
	for _, nf := range nonDefault {
		out = binary.LittleEndian.AppendUint16(out, nf.idx)
		for _, w := range []int16{nf.f.ImageSlot, nf.f.Sx, nf.f.Sy, nf.f.Sw, nf.f.Sh, nf.f.Ox, nf.f.Oy, nf.f.DurationMs, nf.f.NextFrame} {
			out = binary.LittleEndian.AppendUint16(out, uint16(w))
		}
	}
	if t := sp.MoveTween; t != nil {
		out = append(out, 1, cvnsBoolByte(t.Active))
		for _, v := range []int32{t.StartX, t.StartY, t.StartAlpha, t.DstX, t.DstY, t.CtrlX, t.CtrlY, t.DstAlpha} {
			out = binary.LittleEndian.AppendUint32(out, uint32(v))
		}
		for _, u := range []uint32{t.Flags, t.DurationMs, t.ElapsedMs, t.DelayMs} {
			out = binary.LittleEndian.AppendUint32(out, u)
		}
	} else {
		out = append(out, 0)
	}
	if c := sp.Curtain; c != nil {
		out = append(out, 1)
		for _, u := range []uint32{
			c.Mode, cvnsBoolWord(c.DeleteOnFinish), c.Cols, c.Rows, c.IntervalMs, c.Steps,
			uint32(c.BandSize), c.DelayStep, uint32(c.Speed), c.ElapsedMs, c.WavePhase, uint32(len(c.Tiles)),
		} {
			out = binary.LittleEndian.AppendUint32(out, u)
		}
		for _, tile := range c.Tiles {
			for _, v := range []int32{tile.Sx, tile.Sy, tile.Ex, tile.Ey, tile.Dx, tile.Dy} {
				out = binary.LittleEndian.AppendUint32(out, uint32(v))
			}
			out = binary.LittleEndian.AppendUint16(out, tile.Alpha)
		}
	} else {
		out = append(out, 0)
	}
	return out, nil
}

// readCvnsSprite 对应 cvns.rs L1474-1657。
func readCvnsSprite(r *cvnsReader, imageSlots int) (CvnsSprite, error) {
	sp := DefaultCvnsSprite()
	kind, err := r.u8()
	if err != nil {
		return sp, err
	}
	switch kind {
	case 0:
		sp.Kind = CvnsSpriteKind{Kind: CvnsSpriteImage}
	case 1:
		sp.Kind = CvnsSpriteKind{Kind: CvnsSpriteVideo}
	case 2:
		color, err := r.u32()
		if err != nil {
			return sp, err
		}
		sp.Kind = CvnsSpriteKind{Kind: CvnsSpriteSolidRect, Color: color}
	default:
		return sp, errors.New("unknown CVNS snapshot sprite kind")
	}
	if sp.Visible, err = cvnsReadBool(r); err != nil {
		return sp, err
	}
	if sp.FinishedDelete, err = cvnsReadBool(r); err != nil {
		return sp, err
	}
	if sp.Dirty, err = cvnsReadBool(r); err != nil {
		return sp, err
	}
	if sp.ImageSlot, err = r.i16(); err != nil {
		return sp, err
	}
	for i := range sp.SrcRect {
		if sp.SrcRect[i], err = r.i32(); err != nil {
			return sp, err
		}
	}
	for _, dst := range []*int32{&sp.X, &sp.Y, &sp.W, &sp.H, &sp.OriginX, &sp.OriginY, &sp.ScaleX, &sp.ScaleY, &sp.Rotation, &sp.Z} {
		if *dst, err = r.i32(); err != nil {
			return sp, err
		}
	}
	if sp.BlendMode, err = r.i16(); err != nil {
		return sp, err
	}
	if sp.ColorStrength, err = r.i16(); err != nil {
		return sp, err
	}
	if sp.Color, err = r.u32(); err != nil {
		return sp, err
	}
	if sp.Alpha, err = r.u16(); err != nil {
		return sp, err
	}
	// Rust `!(-1..image_slots as i16).contains(&image_slot)`：-1 允许，上限不含。
	if sp.ImageSlot < -1 || int(sp.ImageSlot) >= imageSlots || sp.Alpha > 256 {
		return sp, errors.New("invalid CVNS sprite image slot or alpha")
	}
	if sp.Flags, err = r.u32(); err != nil {
		return sp, err
	}
	if sp.MaskMode, err = r.i16(); err != nil {
		return sp, err
	}
	hasAnim, err := cvnsReadBool(r)
	if err != nil {
		return sp, err
	}
	if hasAnim {
		anim := &CvnsSpriteAnim{}
		if anim.Track, err = r.i16(); err != nil {
			return sp, err
		}
		if anim.CurrentFrame, err = r.i16(); err != nil {
			return sp, err
		}
		if anim.RemainingMs, err = r.u32(); err != nil {
			return sp, err
		}
		sp.Anim = anim
	}
	for i := 0; i < CvnsPlaylists; i++ {
		if sp.Playlists[i], err = r.i16(); err != nil {
			return sp, err
		}
	}
	sp.Frames = make([]CvnsAnimFrame, CvnsAnimFrames)
	nFrames, err := r.u16()
	if err != nil {
		return sp, err
	}
	if int(nFrames) > CvnsAnimFrames {
		return sp, errors.New("CVNS sprite animation frame count out of range")
	}
	for i := 0; i < int(nFrames); i++ {
		idx, err := r.u16()
		if err != nil {
			return sp, err
		}
		if int(idx) >= CvnsAnimFrames {
			return sp, errors.New("CVNS sprite animation frame index out of range")
		}
		var f CvnsAnimFrame
		for _, dst := range []*int16{&f.ImageSlot, &f.Sx, &f.Sy, &f.Sw, &f.Sh, &f.Ox, &f.Oy, &f.DurationMs, &f.NextFrame} {
			if *dst, err = r.i16(); err != nil {
				return sp, err
			}
		}
		sp.Frames[idx] = f
	}
	hasTween, err := cvnsReadBool(r)
	if err != nil {
		return sp, err
	}
	if hasTween {
		t := &CvnsMoveTween{}
		if t.Active, err = cvnsReadBool(r); err != nil {
			return sp, err
		}
		for _, dst := range []*int32{&t.StartX, &t.StartY, &t.StartAlpha, &t.DstX, &t.DstY, &t.CtrlX, &t.CtrlY, &t.DstAlpha} {
			if *dst, err = r.i32(); err != nil {
				return sp, err
			}
		}
		for _, dst := range []*uint32{&t.Flags, &t.DurationMs, &t.ElapsedMs, &t.DelayMs} {
			if *dst, err = r.u32(); err != nil {
				return sp, err
			}
		}
		sp.MoveTween = t
	}
	hasCurtain, err := cvnsReadBool(r)
	if err != nil {
		return sp, err
	}
	if hasCurtain {
		c := &CvnsCurtain{}
		if c.Mode, err = r.u32(); err != nil {
			return sp, err
		}
		var deleteWord uint32
		if deleteWord, err = r.u32(); err != nil {
			return sp, err
		}
		c.DeleteOnFinish = deleteWord != 0
		if c.Cols, err = r.u32(); err != nil {
			return sp, err
		}
		if c.Rows, err = r.u32(); err != nil {
			return sp, err
		}
		if c.IntervalMs, err = r.u32(); err != nil {
			return sp, err
		}
		if c.Steps, err = r.u32(); err != nil {
			return sp, err
		}
		if c.BandSize, err = r.i32(); err != nil {
			return sp, err
		}
		if c.DelayStep, err = r.u32(); err != nil {
			return sp, err
		}
		if c.Speed, err = r.i32(); err != nil {
			return sp, err
		}
		if c.ElapsedMs, err = r.u32(); err != nil {
			return sp, err
		}
		if c.WavePhase, err = r.u32(); err != nil {
			return sp, err
		}
		tileCount, err := r.u32()
		if err != nil {
			return sp, err
		}
		if c.Cols < 1 || c.Cols > CvnsCurtainTileLimit || c.Rows < 1 || c.Rows > CvnsCurtainTileLimit ||
			c.IntervalMs == 0 || c.Steps == 0 || c.BandSize < 1 || c.DelayStep == 0 || c.Speed < 1 || c.WavePhase >= 720 {
			return sp, errors.New("invalid CVNS curtain geometry or timing")
		}
		if tileCount > CvnsCurtainTileLimit {
			return sp, errors.New("CVNS sprite curtain tile count exceeds limit")
		}
		tileBytes, err := r.take(int(tileCount) * 26)
		if err != nil {
			return sp, err
		}
		tileReader := newCvnsReader(tileBytes)
		tiles := make([]CvnsCurtainTile, 0, tileCount)
		for i := uint32(0); i < tileCount; i++ {
			var tile CvnsCurtainTile
			words, err := tileReader.words(6)
			if err != nil {
				return sp, err
			}
			tile.Sx, tile.Sy, tile.Ex, tile.Ey, tile.Dx, tile.Dy =
				int32(words[0]), int32(words[1]), int32(words[2]), int32(words[3]), int32(words[4]), int32(words[5])
			if tile.Alpha, err = tileReader.u16(); err != nil {
				return sp, err
			}
			if tile.Alpha > 256 {
				return sp, errors.New("invalid CVNS curtain tile alpha")
			}
			tiles = append(tiles, tile)
		}
		c.Tiles = tiles
		sp.Curtain = c
	}
	return sp, nil
}

// ---------------------------------------------------------------------------
// 窗口（0xa05）
// ---------------------------------------------------------------------------

// encodeCvnsWindow 对应 cvns.rs L1659-1696。
func encodeCvnsWindow(win *CvnsWindow) ([]byte, error) {
	if len(win.Face) >= 64 || bytes.IndexByte(win.Face, 0) >= 0 {
		return nil, errors.New("CVNS window font face invalid")
	}
	out := make([]byte, 0, 100)
	// 字段顺序照 Rust 字面量：position, size, area, cursor, glyph_size, spacing,
	// colors, gradient_dir, char_delay_ms, reveal, z, ruby_size, ruby_spacing。
	for _, v := range []int32{
		win.Position[0], win.Position[1], win.Size[0], win.Size[1],
		win.Area[0], win.Area[1], win.Area[2], win.Area[3],
		win.Cursor[0], win.Cursor[1], win.GlyphSize, win.Spacing[0], win.Spacing[1],
		int32(win.Colors[0]), int32(win.Colors[1]), int32(win.GradientDir),
		win.CharDelayMs, win.Reveal[0], win.Reveal[1], win.Z, win.RubySize, win.RubySpacing,
	} {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	out = append(out, cvnsBoolByte(win.Kinsoku), cvnsBoolByte(win.Visible), cvnsBoolByte(win.Ruby), cvnsBoolByte(win.RubyAlways))
	out = cvnsPutBytes(out, win.Face)
	return out, nil
}

// decodeCvnsWindow 对应 cvns.rs L1698-1727。
func decodeCvnsWindow(data []byte) (CvnsWindow, error) {
	var win CvnsWindow
	r := newCvnsReader(data)
	var err error
	for i := range win.Position {
		if win.Position[i], err = r.i32(); err != nil {
			return win, err
		}
	}
	for i := range win.Size {
		if win.Size[i], err = r.i32(); err != nil {
			return win, err
		}
	}
	for i := range win.Area {
		if win.Area[i], err = r.i32(); err != nil {
			return win, err
		}
	}
	for i := range win.Cursor {
		if win.Cursor[i], err = r.i32(); err != nil {
			return win, err
		}
	}
	if win.GlyphSize, err = r.i32(); err != nil {
		return win, err
	}
	for i := range win.Spacing {
		if win.Spacing[i], err = r.i32(); err != nil {
			return win, err
		}
	}
	for i := range win.Colors {
		if win.Colors[i], err = r.u32(); err != nil {
			return win, err
		}
	}
	if win.GradientDir, err = r.u32(); err != nil {
		return win, err
	}
	if win.CharDelayMs, err = r.i32(); err != nil {
		return win, err
	}
	for i := range win.Reveal {
		if win.Reveal[i], err = r.i32(); err != nil {
			return win, err
		}
	}
	if win.Z, err = r.i32(); err != nil {
		return win, err
	}
	if win.RubySize, err = r.i32(); err != nil {
		return win, err
	}
	if win.RubySpacing, err = r.i32(); err != nil {
		return win, err
	}
	if win.Kinsoku, err = cvnsReadBool(r); err != nil {
		return win, err
	}
	if win.Visible, err = cvnsReadBool(r); err != nil {
		return win, err
	}
	if win.Ruby, err = cvnsReadBool(r); err != nil {
		return win, err
	}
	if win.RubyAlways, err = cvnsReadBool(r); err != nil {
		return win, err
	}
	if win.Face, err = cvnsReadBytes(r, 63); err != nil {
		return win, err
	}
	if err := r.finish(); err != nil {
		return win, err
	}
	return win, nil
}

// ---------------------------------------------------------------------------
// 消息（0xa07）
// ---------------------------------------------------------------------------

// encodeCvnsMessage 对应 cvns.rs L1729-1773。
func encodeCvnsMessage(msg *SavedCvnsMessage) ([]byte, error) {
	out := make([]byte, 0, 512)
	for _, v := range []int32{int32(msg.WinSlot), msg.X, msg.Y, msg.W, msg.H} {
		out = binary.LittleEndian.AppendUint32(out, uint32(v))
	}
	out = append(out, cvnsBoolByte(msg.Visible), cvnsBoolByte(msg.Paused))
	out = binary.LittleEndian.AppendUint16(out, msg.WaitCursorMode)
	out = binary.LittleEndian.AppendUint16(out, uint16(msg.WaitCursorOffset[0]))
	out = binary.LittleEndian.AppendUint16(out, uint16(msg.WaitCursorOffset[1]))
	for i := 0; i < CvnsLocalSprites; i++ {
		out = append(out, cvnsBoolByte(msg.AttachedFlags[i]))
		out = binary.LittleEndian.AppendUint16(out, uint16(msg.AttachedOffsets[i][0]))
		out = binary.LittleEndian.AppendUint16(out, uint16(msg.AttachedOffsets[i][1]))
	}
	for idx, slot := range msg.LocalImages {
		if slot != nil {
			out = append(out, byte(idx))
			var err error
			out, err = writeCvnsLayer(out, slot)
			if err != nil {
				return nil, err
			}
		}
	}
	out = append(out, 0xff)
	for idx, sp := range msg.LocalSprites {
		if sp != nil {
			out = append(out, byte(idx))
			var err error
			out, err = writeCvnsSprite(out, sp)
			if err != nil {
				return nil, err
			}
		}
	}
	out = append(out, 0xff)
	for _, b := range msg.Buttons {
		out = append(out, cvnsBoolByte(b.Enabled))
		out = binary.LittleEndian.AppendUint16(out, b.SpriteSlot)
		out = binary.LittleEndian.AppendUint16(out, b.CurState)
		out = binary.LittleEndian.AppendUint16(out, b.PrevState)
		for _, h := range b.Hit {
			out = binary.LittleEndian.AppendUint32(out, uint32(h))
		}
		for _, st := range b.States {
			for _, w := range []int16{st.ImageSlot, st.Sx, st.Sy, st.Sw, st.Sh, st.Dx, st.Dy} {
				out = binary.LittleEndian.AppendUint16(out, uint16(w))
			}
		}
	}
	return out, nil
}

// decodeCvnsMessage 对应 cvns.rs L1775-1861。
func decodeCvnsMessage(data []byte) (SavedCvnsMessage, error) {
	msg := SavedCvnsMessage{
		LocalImages:  make([]*SavedCvnsLayer, CvnsLocalImages),
		LocalSprites: make([]*CvnsSprite, CvnsLocalSprites),
	}
	r := newCvnsReader(data)
	winSlot, err := r.u32()
	if err != nil {
		return msg, err
	}
	if winSlot >= CvnsWindows {
		return msg, errors.New("CVNS message window index outside 0..7")
	}
	msg.WinSlot = int(winSlot)
	if msg.X, err = r.i32(); err != nil {
		return msg, err
	}
	if msg.Y, err = r.i32(); err != nil {
		return msg, err
	}
	if msg.W, err = r.i32(); err != nil {
		return msg, err
	}
	if msg.H, err = r.i32(); err != nil {
		return msg, err
	}
	if msg.Visible, err = cvnsReadBool(r); err != nil {
		return msg, err
	}
	if msg.Paused, err = cvnsReadBool(r); err != nil {
		return msg, err
	}
	if msg.WaitCursorMode, err = r.u16(); err != nil {
		return msg, err
	}
	for i := range msg.WaitCursorOffset {
		if msg.WaitCursorOffset[i], err = r.i16(); err != nil {
			return msg, err
		}
	}
	for i := 0; i < CvnsLocalSprites; i++ {
		if msg.AttachedFlags[i], err = cvnsReadBool(r); err != nil {
			return msg, err
		}
		for j := range msg.AttachedOffsets[i] {
			if msg.AttachedOffsets[i][j], err = r.i16(); err != nil {
				return msg, err
			}
		}
	}
	for {
		idx, err := r.u8()
		if err != nil {
			return msg, err
		}
		if idx == 0xff {
			break
		}
		if int(idx) >= CvnsLocalImages {
			return msg, errors.New("CVNS local image index outside 0..5")
		}
		if msg.LocalImages[idx] != nil {
			return msg, errors.New("duplicate CVNS local image index")
		}
		layer, err := readCvnsLayer(r)
		if err != nil {
			return msg, err
		}
		msg.LocalImages[idx] = layer
	}
	for {
		idx, err := r.u8()
		if err != nil {
			return msg, err
		}
		if idx == 0xff {
			break
		}
		if int(idx) >= CvnsLocalSprites {
			return msg, errors.New("CVNS local sprite index outside 0..19")
		}
		if msg.LocalSprites[idx] != nil {
			return msg, errors.New("duplicate CVNS local sprite index")
		}
		sp, err := readCvnsSprite(r, CvnsLocalImages)
		if err != nil {
			return msg, err
		}
		msg.LocalSprites[idx] = &sp
	}
	for i := range msg.Buttons {
		b := &msg.Buttons[i]
		if b.Enabled, err = cvnsReadBool(r); err != nil {
			return msg, err
		}
		if b.SpriteSlot, err = r.u16(); err != nil {
			return msg, err
		}
		if b.CurState, err = r.u16(); err != nil {
			return msg, err
		}
		if b.PrevState, err = r.u16(); err != nil {
			return msg, err
		}
		for j := range b.Hit {
			if b.Hit[j], err = r.i32(); err != nil {
				return msg, err
			}
		}
		for j := range b.States {
			st := &b.States[j]
			if st.ImageSlot, err = r.i16(); err != nil {
				return msg, err
			}
			if st.Sx, err = r.i16(); err != nil {
				return msg, err
			}
			if st.Sy, err = r.i16(); err != nil {
				return msg, err
			}
			if st.Sw, err = r.i16(); err != nil {
				return msg, err
			}
			if st.Sh, err = r.i16(); err != nil {
				return msg, err
			}
			if st.Dx, err = r.i16(); err != nil {
				return msg, err
			}
			if st.Dy, err = r.i16(); err != nil {
				return msg, err
			}
		}
	}
	if err := r.finish(); err != nil {
		return msg, err
	}
	return msg, nil
}

// ---------------------------------------------------------------------------
// 文本（0xa06）：Rust visual/text.rs 的 CvnsCsp1 布局（text version 3）
// ---------------------------------------------------------------------------

// decodeCvnsText 对应 text.rs L25-175 在 SnapshotLayout::CvnsCsp1 下的路径。
// 布局：u16 version=3、u32 +324 capacity、NUL 字体名(+44)、+552/+556 逻辑尺寸、
// 156 字节 A(+8..+164)、148 字节 B(+176..+324)、208 字节 C(+328..+536)、
// u16 字形数（每字形 11 个 u32 描述符）。
func decodeCvnsText(data []byte) (CvnsTextObject, error) {
	var text CvnsTextObject
	r := newCvnsReader(data)
	version, err := r.u16()
	if err != nil {
		return text, err
	}
	if version != 3 {
		return text, errors.New("unsupported snapshot text version")
	}
	glyphCapacity, err := r.u32()
	if err != nil {
		return text, err
	}
	if glyphCapacity != 0 && glyphCapacity != 196 && glyphCapacity != 4096 {
		return text, errors.New("unsupported snapshot text atlas capacity")
	}
	fontFace, err := r.string(64)
	if err != nil {
		return text, err
	}
	fontFace = append([]byte(nil), fontFace...)
	if len(fontFace) > 31 {
		return text, errors.New("snapshot font face exceeds native capacity")
	}
	logical, err := r.words(2)
	if err != nil {
		return text, err
	}
	logicalSize := [2]int32{int32(logical[0]), int32(logical[1])}
	if logicalSize[0] <= 0 || logicalSize[1] <= 0 {
		return text, errors.New("snapshot text logical size must be positive")
	}
	blockA, err := r.take(156)
	if err != nil {
		return text, err
	}
	blockB, err := r.take(148)
	if err != nil {
		return text, err
	}
	blockC, err := r.take(208)
	if err != nil {
		return text, err
	}
	word := func(block []byte, at int) uint32 { return binary.LittleEndian.Uint32(block[at:]) }
	aw := func(offset int) uint32 { return word(blockA, offset-8) }
	bw := func(offset int) uint32 { return word(blockB, offset-176) }
	cw := func(offset int) uint32 { return word(blockC, offset-328) }
	var faceField [64]byte
	copy(faceField[:], fontFace)
	if !bytes.Equal(blockA[36:100], faceField[:]) || aw(108) > 1 || aw(112) != 1 || bw(180) != 148 {
		return text, errors.New("unsupported snapshot text font or layout mode")
	}
	if cw(328) > 1 {
		return text, errors.New("unsupported snapshot line-break flag")
	}
	var lineBreak *CvnsLineBreakRules
	if cw(328) == 0 {
		for _, v := range blockC[4:200] {
			if v != 0 {
				return text, errors.New("disabled snapshot line-break rules keep residual bytes")
			}
		}
	} else {
		readField := func(field []byte, limit int) ([]byte, error) {
			fr := newCvnsReader(field)
			out, err := fr.string(limit)
			if err != nil {
				return nil, err
			}
			for _, v := range field[len(out):] {
				if v != 0 {
					return nil, errors.New("snapshot line-break field keeps residual bytes")
				}
			}
			return append([]byte(nil), out...), nil
		}
		hanging, err := readField(blockC[8:72], 64)
		if err != nil {
			return text, err
		}
		inseparable, err := readField(blockC[72:200], 128)
		if err != nil {
			return text, err
		}
		lineBreak = &CvnsLineBreakRules{MaxOverflow: int32(cw(332)), Hanging: hanging, Inseparable: inseparable}
	}
	count, err := r.u16()
	if err != nil {
		return text, err
	}
	if count > 4096 {
		return text, errors.New("snapshot glyph count exceeds research limit")
	}
	glyphs := make([]CvnsRecordedGlyph, 0, count)
	for i := 0; i < int(count); i++ {
		w, err := r.words(11)
		if err != nil {
			return text, err
		}
		if w[1]&0xffff != 40 || w[6] < 1 || w[6] > 128 {
			return text, errors.New("unsupported snapshot glyph descriptor or size")
		}
		face := fontFace
		if len(face) == 0 {
			face = []byte(cvnsDefaultFontFace)
		}
		glyphs = append(glyphs, CvnsRecordedGlyph{
			SnapshotIndices: &[2]uint32{w[0], w[2]},
			Face:            append([]byte(nil), face...),
			Bold:            aw(108) != 0,
			RevisionAlpha:   false,
			Code:            uint16(w[1] >> 16),
			Position:        [2]int32{int32(w[4]), int32(w[5])},
			Size:            w[6],
			Colors:          [2]uint32{w[7], w[8]},
			Gradient:        w[3],
			Outline:         [2]uint32{w[9], w[10]},
			DelayMs:         0,
			ElapsedMs:       0,
			DurationMs:      350,
			Active:          false,
			Shown:           true,
			Opacity:         255,
			RevealMode:      0,
			RevealWidth:     w[6] + 4,
		})
	}
	if err := r.finish(); err != nil {
		return text, err
	}
	face := fontFace
	if len(face) == 0 {
		face = []byte(cvnsDefaultFontFace)
	}
	text = CvnsTextObject{
		FontFace:        fontFace,
		Face:            append([]byte(nil), face...),
		Bold:            aw(108) != 0,
		RevisionAlpha:   false,
		ScaleBits:       math.Float32bits(1.0),
		LogicalSize:     logicalSize,
		Position:        [2]int32{int32(aw(8)), int32(aw(12))},
		Area:            [4]int32{int32(aw(16)), int32(aw(20)), int32(aw(24)), int32(aw(28))},
		Cursor:          [2]int32{int32(aw(156)), int32(aw(160))},
		Glyphs:          glyphs,
		GlyphSize:       int32(aw(32)),
		Spacing:         [2]int32{int32(aw(36)), int32(aw(40))},
		Color:           aw(116),
		DecorationColor: aw(120),
		OutlineMode:     aw(124),
		GlyphParameter:  aw(128),
		Decoration:      int32(aw(132)),
		Reveal:          [2]int32{int32(aw(136)), int32(aw(140))},
		CharDelay:       int32(aw(144)),
		Layer:           int32(aw(152)),
		Visible:         aw(148) != 0,
		Ruby:            bw(176) != 0,
		RubyEveryLine:   bw(184) != 0,
		RubySize:        int32(bw(188)),
		RubySpacing:     int32(bw(192)),
		LineBreak:       lineBreak,
		GlyphCapacity:   glyphCapacity,
	}
	for i := range text.RubyLines {
		text.RubyLines[i] = bw(196 + i*4)
	}
	text.LayoutScratch = [2]uint32{cw(528), cw(532)}
	return text, nil
}

// encodeCvnsText 对应 text.rs L183-292 在 SnapshotLayout::CvnsCsp1 下的路径。
func encodeCvnsText(text *CvnsTextObject) ([]byte, error) {
	if text.GlyphCapacity != 0 && text.GlyphCapacity != 196 && text.GlyphCapacity != 4096 {
		return nil, errors.New("unsupported snapshot text atlas capacity")
	}
	if len(text.FontFace) > 31 || bytes.IndexByte(text.FontFace, 0) >= 0 {
		return nil, errors.New("snapshot font face exceeds native capacity")
	}
	if len(text.Glyphs) > 4096 {
		return nil, errors.New("snapshot glyph count exceeds research limit")
	}
	blockA := make([]byte, 156)
	copy(blockA[36:], text.FontFace)
	blockB := make([]byte, 148)
	blockC := make([]byte, 208)
	put := func(block []byte, base, offset int, value uint32) {
		binary.LittleEndian.PutUint32(block[offset-base:], value)
	}
	for _, wv := range []struct {
		offset int
		value  uint32
	}{
		{8, uint32(text.Position[0])},
		{12, uint32(text.Position[1])},
		{16, uint32(text.Area[0])},
		{20, uint32(text.Area[1])},
		{24, uint32(text.Area[2])},
		{28, uint32(text.Area[3])},
		{32, uint32(text.GlyphSize)},
		{36, uint32(text.Spacing[0])},
		{40, uint32(text.Spacing[1])},
		{108, cvnsBoolWord(text.Bold)},
		{112, 1},
		{116, text.Color},
		{120, text.DecorationColor},
		{124, text.OutlineMode},
		{128, text.GlyphParameter},
		{132, uint32(text.Decoration)},
		{136, uint32(text.Reveal[0])},
		{140, uint32(text.Reveal[1])},
		{144, uint32(text.CharDelay)},
		{148, cvnsBoolWord(text.Visible)},
		{152, uint32(text.Layer)},
		{156, uint32(text.Cursor[0])},
		{160, uint32(text.Cursor[1])},
	} {
		put(blockA, 8, wv.offset, wv.value)
	}
	put(blockB, 176, 176, cvnsBoolWord(text.Ruby))
	put(blockB, 176, 180, 148)
	put(blockB, 176, 184, cvnsBoolWord(text.RubyEveryLine))
	put(blockB, 176, 188, uint32(text.RubySize))
	put(blockB, 176, 192, uint32(text.RubySpacing))
	for i, line := range text.RubyLines {
		put(blockB, 176, 196+i*4, line)
	}
	if rules := text.LineBreak; rules != nil {
		if len(rules.Hanging) >= 64 || len(rules.Inseparable) >= 128 {
			return nil, errors.New("line-break rules exceed their snapshot fields")
		}
		put(blockC, 328, 328, 1)
		put(blockC, 328, 332, uint32(rules.MaxOverflow))
		copy(blockC[8:], rules.Hanging)
		copy(blockC[72:], rules.Inseparable)
	}
	put(blockC, 328, 528, text.LayoutScratch[0])
	put(blockC, 328, 532, text.LayoutScratch[1])

	out := binary.LittleEndian.AppendUint16(nil, 3)
	out = binary.LittleEndian.AppendUint32(out, text.GlyphCapacity)
	out = append(out, text.FontFace...)
	out = append(out, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(text.LogicalSize[0]))
	out = binary.LittleEndian.AppendUint32(out, uint32(text.LogicalSize[1]))
	out = append(out, blockA...)
	out = append(out, blockB...)
	out = append(out, blockC...)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(text.Glyphs)))
	for i, glyph := range text.Glyphs {
		if glyph.Size < 1 || glyph.Size > 128 {
			return nil, errors.New("unsupported snapshot glyph descriptor or size")
		}
		child, atlas := uint32(i), uint32(i)+1
		if glyph.SnapshotIndices != nil {
			child, atlas = glyph.SnapshotIndices[0], glyph.SnapshotIndices[1]
		}
		for _, wv := range []uint32{
			child,
			40 | uint32(glyph.Code)<<16,
			atlas,
			glyph.Gradient,
			uint32(glyph.Position[0]),
			uint32(glyph.Position[1]),
			glyph.Size,
			glyph.Colors[0],
			glyph.Colors[1],
			glyph.Outline[0],
			glyph.Outline[1],
		} {
			out = binary.LittleEndian.AppendUint32(out, wv)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// 小工具
// ---------------------------------------------------------------------------

func cvnsBoolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

func cvnsBoolWord(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

// cvnsPutBytes 对应 cvns.rs L984-987：u32 小端长度前缀 + 原始字节。
func cvnsPutBytes(out, b []byte) []byte {
	out = binary.LittleEndian.AppendUint32(out, uint32(len(b)))
	return append(out, b...)
}

// cvnsReadBytes 对应 cvns.rs L989-995：长度前缀超过 limit 即报错。
func cvnsReadBytes(r *cvnsReader, limit int) ([]byte, error) {
	n, err := r.u32()
	if err != nil {
		return nil, err
	}
	if uint64(n) > uint64(limit) {
		return nil, errors.New("CVNS snapshot byte field exceeds limit")
	}
	taken, err := r.take(int(n))
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), taken...), nil
}

// cvnsReadBool 对应 cvns.rs L1001-1007：只接受 0/1。
func cvnsReadBool(r *cvnsReader) (bool, error) {
	b, err := r.u8()
	if err != nil {
		return false, err
	}
	switch b {
	case 0:
		return false, nil
	case 1:
		return true, nil
	}
	return false, errors.New("invalid CVNS snapshot boolean")
}

// cvnsSortedU16Keys 复现 BTreeMap 的键序遍历。
func cvnsSortedU16Keys[T any](m map[uint16]T) []uint16 {
	keys := make([]uint16, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// cvnsInsertUnique 对应 cvns.rs L977-982。
func cvnsInsertUnique[T any](m map[uint16]T, key uint16, value T) error {
	if _, exists := m[key]; exists {
		return errors.New("duplicate CVNS snapshot slot record")
	}
	m[key] = value
	return nil
}

// cvnsRequireSlot 对应 cvns.rs L967-975。
func cvnsRequireSlot(rec cvnsRecord, limit int) (uint16, error) {
	if !rec.HasIndex {
		return 0, errors.New("CVNS indexed record lacks slot")
	}
	if int(rec.Index) >= limit {
		return 0, errors.New("CVNS snapshot slot exceeds table limit")
	}
	return rec.Index, nil
}

// ---------------------------------------------------------------------------
// Reader / Writer / 记录框架
// ---------------------------------------------------------------------------

// cvnsReader 对应 visual.rs L415-478 的 Reader。Rust 的 take 用 checked_add 防止
// 偏移回绕；Go 里同时检查负长度与 end < at。
type cvnsReader struct {
	bytes []byte
	at    int
}

func newCvnsReader(b []byte) *cvnsReader { return &cvnsReader{bytes: b} }

func (r *cvnsReader) take(count int) ([]byte, error) {
	end := r.at + count
	if count < 0 || end < r.at || end > len(r.bytes) {
		return nil, errors.New("truncated snapshot visual record")
	}
	out := r.bytes[r.at:end]
	r.at = end
	return out, nil
}

func (r *cvnsReader) u8() (byte, error) {
	b, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return b[0], nil
}

func (r *cvnsReader) u16() (uint16, error) {
	b, err := r.take(2)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint16(b), nil
}

func (r *cvnsReader) u32() (uint32, error) {
	b, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

func (r *cvnsReader) i16() (int16, error) {
	v, err := r.u16()
	return int16(v), err
}

func (r *cvnsReader) i32() (int32, error) {
	v, err := r.u32()
	return int32(v), err
}

func (r *cvnsReader) words(n int) ([]uint32, error) {
	out := make([]uint32, n)
	for i := range out {
		v, err := r.u32()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// string 对应 visual.rs L446-457：在剩余字节的前 limit 个里找 NUL；
// 找不到即报错（不检查剩余长度是否足够 limit）。
func (r *cvnsReader) string(limit int) ([]byte, error) {
	if r.at > len(r.bytes) {
		return nil, errors.New("snapshot visual string exceeds bound or lacks NUL")
	}
	search := r.bytes[r.at:]
	if limit < len(search) {
		search = search[:limit]
	}
	n := bytes.IndexByte(search, 0)
	if n < 0 {
		return nil, errors.New("snapshot visual string exceeds bound or lacks NUL")
	}
	out, err := r.take(n)
	if err != nil {
		return nil, err
	}
	if _, err := r.take(1); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *cvnsReader) finish() error {
	if !r.isEmpty() {
		return errors.New("trailing snapshot visual bytes")
	}
	return nil
}

func (r *cvnsReader) isEmpty() bool { return r.at == len(r.bytes) }

// 记录框架种类（snapshot.rs L137-147 Framing）。
const (
	cvnsFramingShort = iota
	cvnsFramingLong
	cvnsFramingIndexed
	cvnsFramingStringPair
)

// cvnsFraming 对应 snapshot.rs L151-179 的 framing 表（原样照抄 tag 分组）。
// CVNS 自己的记录只用 0xa00..0xa09；其余 tag 保留是为了能识别原生 cvns.exe 载荷。
func cvnsFraming(tag uint16) (int, bool) {
	switch {
	case (tag >= 0x100 && tag <= 0x10b) || (tag >= 0x112 && tag <= 0x115) ||
		(tag >= 0x200 && tag <= 0x203) || tag == 0x240 || tag == 0x241 || tag == 0x248 || tag == 0x300:
		return cvnsFramingShort, true
	case tag == 0x242 || tag == 0x243 || (tag >= 0x280 && tag <= 0x283) ||
		tag == 0x310 || tag == 0x318 || tag == 0x540 || tag == 0x600 || tag == 0x610 ||
		tag == 0x620 || tag == 0x630 || tag == 0x6e0 || (tag >= 0x880 && tag <= 0x883) ||
		tag == 0x900 || tag == 0xa00 || tag == 0xa01 || tag == 0xa04 || tag == 0xa08 || tag == 0xa09:
		return cvnsFramingLong, true
	case tag == 0x380 || tag == 0x400 || tag == 0x6a0 || tag == 0x700 || tag == 0x800 ||
		tag == 0x8c0 || tag == 0x8c8 || tag == 0x8e8 || tag == 0xa02 || tag == 0xa03 ||
		tag == 0xa05 || tag == 0xa06 || tag == 0xa07:
		return cvnsFramingIndexed, true
	case tag == 0x304:
		return cvnsFramingStringPair, true
	}
	return 0, false
}

// cvnsRecord 对应 snapshot.rs L181-188 的 SnapshotRecord（body 用起止下标表示区间）。
type cvnsRecord struct {
	Offset    int
	Tag       uint16
	Index     uint16
	HasIndex  bool
	BodyStart int
	BodyEnd   int
}

// cvnsParseRecords 对应 snapshot.rs L208-251 的 parse_records。
func cvnsParseRecords(data []byte) ([]cvnsRecord, error) {
	if len(data) > cvnsMaxSnapshot {
		return nil, errors.New("snapshot exceeds original 3 MiB buffer")
	}
	at := 0
	take := func(n int) (int, int, error) {
		end := at + n
		if n < 0 || end < at || end > len(data) {
			return 0, 0, errors.New("snapshot record exceeds stream")
		}
		start := at
		at = end
		return start, end, nil
	}
	word := func() (uint16, error) {
		start, end, err := take(2)
		if err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint16(data[start:end]), nil
	}
	dword := func() (uint32, error) {
		start, end, err := take(4)
		if err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint32(data[start:end]), nil
	}
	var records []cvnsRecord
	for at < len(data) {
		offset := at
		tag, err := word()
		if err != nil {
			return nil, err
		}
		kind, ok := cvnsFraming(tag)
		if !ok {
			return nil, errors.New("unknown snapshot record tag")
		}
		rec := cvnsRecord{Offset: offset, Tag: tag}
		switch kind {
		case cvnsFramingShort:
			n, err := word()
			if err != nil {
				return nil, err
			}
			if rec.BodyStart, rec.BodyEnd, err = take(int(n)); err != nil {
				return nil, err
			}
		case cvnsFramingLong:
			n, err := dword()
			if err != nil {
				return nil, err
			}
			if uint64(n) > uint64(len(data)) {
				return nil, errors.New("snapshot record exceeds stream")
			}
			if rec.BodyStart, rec.BodyEnd, err = take(int(n)); err != nil {
				return nil, err
			}
		case cvnsFramingIndexed:
			index, err := word()
			if err != nil {
				return nil, err
			}
			rec.Index, rec.HasIndex = index, true
			n, err := dword()
			if err != nil {
				return nil, err
			}
			if uint64(n) > uint64(len(data)) {
				return nil, errors.New("snapshot record exceeds stream")
			}
			if rec.BodyStart, rec.BodyEnd, err = take(int(n)); err != nil {
				return nil, err
			}
		case cvnsFramingStringPair:
			rec.BodyStart = at
			for i := 0; i < 2; i++ {
				n, err := word()
				if err != nil {
					return nil, err
				}
				if _, _, err := take(int(n)); err != nil {
					return nil, err
				}
			}
			rec.BodyEnd = at
		}
		records = append(records, rec)
	}
	return records, nil
}

// cvnsUniqueBody 对应 snapshot.rs L118-131 的 unique_body。
func cvnsUniqueBody(data []byte, records []cvnsRecord, tag uint16) ([]byte, error) {
	found := false
	var body []byte
	for _, rec := range records {
		if rec.Tag != tag {
			continue
		}
		if found {
			return nil, errors.New("duplicate snapshot record")
		}
		found = true
		body = data[rec.BodyStart:rec.BodyEnd]
	}
	if !found {
		return nil, errors.New("missing required snapshot record")
	}
	return body, nil
}

// cvnsWriter 对应 engine.rs L412-443 的 Writer：u16 tag、可选 u16 index、u32 长度、body。
type cvnsWriter struct {
	out []byte
}

func (w *cvnsWriter) record(tag uint16, index *uint16, body []byte) error {
	kind, ok := cvnsFraming(tag)
	if !ok {
		return errors.New("unknown snapshot record tag")
	}
	w.out = binary.LittleEndian.AppendUint16(w.out, tag)
	switch kind {
	case cvnsFramingShort:
		if len(body) > 0xffff {
			return errors.New("snapshot record too long")
		}
		w.out = binary.LittleEndian.AppendUint16(w.out, uint16(len(body)))
	case cvnsFramingLong, cvnsFramingIndexed:
		if kind == cvnsFramingIndexed {
			if index == nil {
				return errors.New("indexed snapshot record lacks index")
			}
			w.out = binary.LittleEndian.AppendUint16(w.out, *index)
		}
		if uint64(len(body)) > math.MaxUint32 {
			return errors.New("snapshot record too long")
		}
		w.out = binary.LittleEndian.AppendUint32(w.out, uint32(len(body)))
	case cvnsFramingStringPair:
		return errors.New("string-pair snapshot record is written separately")
	}
	w.out = append(w.out, body...)
	return nil
}
