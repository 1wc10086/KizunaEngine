// 对应 Rust render/message/cvns.rs（CVNS 消息窗口、文本排版/揭示、本地精灵与内联按钮）。
//
// 实现范围：CvnsWindow / CvnsMessage 的完整命令集（0x4d0..0x631 中 cvns.rs 负责的部分）、
// write_text_to_window 的逐字排版与 ruby、layout_line_count、等待语义
// （0x512/0x520/0x610/0x611）、本地图像/精灵/按钮、指针命中。
//
// 与其它 Go 文件的边界：
//   - 文本对象用 message_font_cells.go 的 fontCellText/fontCellGlyph；
//   - 辅助文本用 message_auxiliary.go 的 auxText2；
//   - 不修改 message.go 的既有 msgWindow/textObj（旧 CMVS 路径），本文件的 cvnsMsgWindow
//     是 CVNS 专用窗口表（Rust 的 8 个窗口表面 + 4 个消息控制器）。
//
// 命名：本文件符号统一加 cvnsMsg 前缀。cmdCvnsText 已由 dispatch_text.go 提供，
// 本移植提供独立的 cvnsMsgHandle 入口，避免重名。
package session

import (
	"fmt"
	"math"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/core"
)

const (
	cvnsMsgWindows       = 8
	cvnsMsgMessages      = 4
	cvnsMsgLocalImages   = 6
	cvnsMsgLocalSprites  = 20
	cvnsMsgInlineButtons = 12
	cvnsMsgButtonStates  = 6
	cvnsMsgAnimFrames    = 64
)

// ---------------- 窗口表面 ----------------

// cvnsMsgWindow 对应 CvnsWindow：一个窗口表面的排版属性。
type cvnsMsgWindow struct {
	Position    [2]int32
	Size        [2]int32
	Area        [4]int32
	Cursor      [2]int32
	GlyphSize   int32
	Spacing     [2]int32
	Face        []byte
	Colors      [2]uint32
	GradientDir uint32
	CharDelayMS int32
	Reveal      [2]int32
	Kinsoku     bool
	Visible     bool
	Z           int32
	Ruby        bool
	RubySize    int32
	RubySpacing int32
	RubyAlways  bool
}

// newCvnsMsgWindow 对应 CvnsWindow::default。
func newCvnsMsgWindow() *cvnsMsgWindow {
	return &cvnsMsgWindow{
		GlyphSize:   24,
		Colors:      [2]uint32{0x00ffffff, 0x00ffffff},
		CharDelayMS: 30,
		Kinsoku:     true,
		Visible:     true,
		Z:           1,
		RubySize:    12,
	}
}

func (w *cvnsMsgWindow) lineEnd() int32 {
	return w.Area[0] + w.Area[2] - (w.GlyphSize + w.Spacing[0])
}

func (w *cvnsMsgWindow) applyArea(x, y, width, height int32) {
	w.Area = [4]int32{x, y, width, height}
	w.Cursor = [2]int32{x, y}
}

func (w *cvnsMsgWindow) clearGlyphs(text *fontCellText) {
	if text != nil {
		text.Glyphs = nil
	}
	w.Cursor = [2]int32{w.Area[0], w.Area[1]}
}

// newText 对应 CvnsWindow::new_text。
func (w *cvnsMsgWindow) newText(defaultFace []byte, screen [2]int32) *fontCellText {
	text := fontCellNewText(defaultFace, screen)
	w.syncMetadataToText(text, false, defaultFace)
	return text
}

// syncMetadataToText 对应 CvnsWindow::sync_metadata_to_text。
func (w *cvnsMsgWindow) syncMetadataToText(text *fontCellText, paused bool, defaultFace []byte) {
	if text == nil {
		return
	}
	text.Position = w.Position
	text.Area = w.Area
	text.Cursor = w.Cursor
	text.GlyphSize = w.GlyphSize
	text.Spacing = w.Spacing
	text.Color = w.Colors[0]
	text.DecorationColor = w.Colors[1]
	text.Decoration = w.GradientDir
	text.Reveal = w.Reveal
	text.CharDelay = w.CharDelayMS
	text.Layer = w.Z
	text.Visible = w.Visible && !paused
	text.Ruby = w.Ruby
	text.RubySize = w.RubySize
	text.RubySpacing = w.RubySpacing
	text.RubyEveryLine = w.RubyAlways
	face := w.Face
	if len(face) == 0 {
		face = defaultFace
	}
	text.Face = append([]byte{}, face...)
}

// ---------------- 内联按钮 ----------------

// cvnsMsgButtonState 对应 CvnsButtonState。
type cvnsMsgButtonState struct {
	ImageSlot int16
	SX, SY    int16
	SW, SH    int16
	DX, DY    int16
}

// cvnsMsgButton 对应 CvnsInlineButton。
type cvnsMsgButton struct {
	Enabled    bool
	SpriteSlot uint16
	CurState   uint16
	PrevState  uint16
	Hit        [4]int32
	States     [cvnsMsgButtonStates]cvnsMsgButtonState
}

// ---------------- 本地图像与精灵 ----------------

// cvnsMsgImageLayer 对应 CvnsImageLayer 的本地图像部分。
type cvnsMsgImageLayer struct {
	Name     []byte
	Pixels   []byte // RGBA8888
	Width    uint32
	Height   uint32
	UseAlpha bool
	HslFrom  uint32
	HslTo    uint32
	HasHSL   bool
}

func (l *cvnsMsgImageLayer) activePixels() []byte { return l.Pixels }
func (l *cvnsMsgImageLayer) width() int32         { return int32(l.Width) }
func (l *cvnsMsgImageLayer) height() int32        { return int32(l.Height) }

// cvnsMsgSpriteKind 对应 CvnsSpriteKind。
type cvnsMsgSpriteKind int

const (
	cvnsMsgSpriteImage cvnsMsgSpriteKind = iota
	cvnsMsgSpriteSolidRect
	cvnsMsgSpriteVideo
)

// cvnsMsgAnimFrame 是动画帧表的一项。
type cvnsMsgAnimFrame struct {
	Next       int16
	DurationMS int16
	ImageSlot  int16
	SW, SH     int16
	SX, SY     int16
	OX, OY     int16
	Playlist   int32
}

// cvnsMsgSprite 对应 CvnsSprite 的本地精灵字段。
type cvnsMsgSprite struct {
	Visible          bool
	FinishedDelete   bool
	X, Y, Z          int32
	W, H             int32
	OriginX, OriginY int32
	Alpha            uint16
	SrcRect          [4]int32
	BlendMode        uint32
	ScaleX, ScaleY   int32
	Rotation         int32
	Kind             cvnsMsgSpriteKind
	ImageSlot        int16
	Flags            uint32
	SolidColor       uint32
	// 动画：帧表、当前帧、播放状态与已过毫秒。
	Frames   [cvnsMsgAnimFrames]cvnsMsgAnimFrame
	Frame    int
	Playlist int32
	Playing  bool
	Elapsed  uint32
	Dirty    bool
}

func (s *cvnsMsgSprite) snapshot() cvnsMsgSpriteSnapshot {
	return cvnsMsgSpriteSnapshot{
		Visible: s.Visible, X: s.X, Y: s.Y, Z: s.Z, Alpha: s.Alpha,
		SrcRect: s.SrcRect, W: s.W, H: s.H,
	}
}

type cvnsMsgSpriteSnapshot struct {
	Visible bool
	X, Y, Z int32
	Alpha   uint16
	SrcRect [4]int32
	W, H    int32
}

// setSrcRect 对应 CvnsSprite::set_src_rect。
// clamp 为真时把源矩形夹进图像尺寸；resize 为真时同步精灵宽高。
func (s *cvnsMsgSprite) setSrcRect(imageSlot int16, sx, sy, sw, sh int32, dims [2]int32, clamp, resize bool) {
	if clamp {
		if sx < 0 {
			sx = 0
		}
		if sy < 0 {
			sy = 0
		}
		if dims[0] > 0 && sw > dims[0]-sx {
			sw = dims[0] - sx
		}
		if dims[1] > 0 && sh > dims[1]-sy {
			sh = dims[1] - sy
		}
	}
	s.ImageSlot = imageSlot
	s.SrcRect = [4]int32{sx, sy, sw, sh}
	if resize {
		s.W, s.H = sw, sh
	}
	s.Dirty = true
}

// setAnimFrame 对应 CvnsSprite::set_anim_frame。
func (s *cvnsMsgSprite) setAnimFrame(frame int, next, duration, imageSlot, sx, sy, sw, sh, ox, oy int16, playlist int32) {
	if frame < 0 || frame >= cvnsMsgAnimFrames {
		return
	}
	s.Frames[frame] = cvnsMsgAnimFrame{
		Next: next, DurationMS: duration, ImageSlot: imageSlot,
		SX: sx, SY: sy, SW: sw, SH: sh, OX: ox, OY: oy, Playlist: playlist,
	}
	if frame == s.Frame {
		s.applyAnimFrame()
	}
}

func (s *cvnsMsgSprite) applyAnimFrame() {
	if s.Frame < 0 || s.Frame >= cvnsMsgAnimFrames {
		return
	}
	f := s.Frames[s.Frame]
	s.ImageSlot = f.ImageSlot
	s.SrcRect = [4]int32{int32(f.SX), int32(f.SY), int32(f.SW), int32(f.SH)}
	s.W, s.H = int32(f.SW), int32(f.SH)
	s.OriginX, s.OriginY = int32(f.OX), int32(f.OY)
	s.Dirty = true
}

// startAnim 对应 CvnsSprite::start_anim。
func (s *cvnsMsgSprite) startAnim(playlist int32) {
	s.Playlist = playlist
	s.Playing = true
	s.Elapsed = 0
}

// stopAnim 对应 CvnsSprite::stop_anim。
func (s *cvnsMsgSprite) stopAnim() { s.Playing = false }

// advance 对应 CvnsSprite::advance：按帧时长推进动画。
func (s *cvnsMsgSprite) advance(delta uint32) {
	if !s.Playing {
		return
	}
	s.Elapsed += delta
	for s.Playing {
		if s.Frame < 0 || s.Frame >= cvnsMsgAnimFrames {
			s.Playing = false
			break
		}
		f := s.Frames[s.Frame]
		duration := uint32(f.DurationMS)
		if duration == 0 {
			duration = 1
		}
		if s.Elapsed < duration {
			break
		}
		s.Elapsed -= duration
		next := f.Next
		switch {
		case next < -1:
			s.FinishedDelete = true
			s.Visible = false
			s.Playing = false
		case next < 0:
			s.Playing = false
		default:
			s.Frame = int(next)
			s.applyAnimFrame()
		}
	}
}

// ---------------- 消息控制器 ----------------

// cvnsMsgMessage 对应 CvnsMessage。
type cvnsMsgMessage struct {
	WinSlot          int
	X, Y, W, H       int32
	Visible          bool
	Paused           bool
	WaitCursorMode   uint16
	WaitCursorOffset [2]int16
	AttachedFlags    [cvnsMsgLocalSprites]bool
	AttachedOffsets  [cvnsMsgLocalSprites][2]int16
	LocalImages      [cvnsMsgLocalImages]*cvnsMsgImageLayer
	LocalSprites     [cvnsMsgLocalSprites]*cvnsMsgSprite
	Buttons          [cvnsMsgInlineButtons]cvnsMsgButton
	CachedObjects    []*sceneObject
}

// newCvnsMsgMessage 对应 CvnsMessage::new。
func newCvnsMsgMessage(winSlot int, x, y, w, h int32) *cvnsMsgMessage {
	return &cvnsMsgMessage{WinSlot: winSlot, X: x, Y: y, W: w, H: h}
}

// rebuildCachedObjects 对应 CvnsMessage::rebuild_cached_objects。
func (m *cvnsMsgMessage) rebuildCachedObjects() {
	m.CachedObjects = nil
	if !m.Visible {
		return
	}
	for _, sprite := range m.LocalSprites {
		if sprite == nil || !sprite.Visible || sprite.FinishedDelete || sprite.Alpha == 0 {
			continue
		}
		if obj := cvnsMsgLocalSpriteToObject(sprite, &m.LocalImages); obj != nil {
			m.CachedObjects = append(m.CachedObjects, obj)
		}
	}
}

// show 对应 CvnsMessage::show。
func (m *cvnsMsgMessage) show(win *cvnsMsgWindow, show bool) {
	m.Visible = show
	m.Paused = false
	if win != nil {
		win.Visible = show
	}
	if bg := m.LocalSprites[0]; bg != nil {
		if show {
			bg.X = m.X
			bg.Y = m.Y
		}
		bg.Visible = show
	}
	for bi := range m.Buttons {
		btn := &m.Buttons[bi]
		if !btn.Enabled {
			continue
		}
		sp := m.localSprite(btn.SpriteSlot)
		if sp == nil {
			continue
		}
		if show && int(btn.PrevState) < cvnsMsgButtonStates {
			st := btn.States[btn.PrevState]
			dims := [2]int32{int32(st.SW), int32(st.SH)}
			if layer := m.localImage(st.ImageSlot); layer != nil {
				dims = [2]int32{layer.width(), layer.height()}
			}
			sp.setSrcRect(st.ImageSlot, int32(st.SX), int32(st.SY), int32(st.SW), int32(st.SH), dims, false, false)
			sp.X = m.X + int32(st.DX)
			sp.Y = m.Y + int32(st.DY)
		}
		sp.Visible = show
	}
	if !show {
		if cur := m.LocalSprites[1]; cur != nil {
			cur.Visible = false
			cur.stopAnim()
		}
	}
	for slot := 0; slot < cvnsMsgLocalSprites; slot++ {
		if !m.AttachedFlags[slot] {
			continue
		}
		sp := m.LocalSprites[slot]
		if sp == nil {
			continue
		}
		if show {
			sp.X = m.X + int32(m.AttachedOffsets[slot][0])
			sp.Y = m.Y + int32(m.AttachedOffsets[slot][1])
		}
		sp.Visible = show
	}
	m.rebuildCachedObjects()
}

func (m *cvnsMsgMessage) localSprite(slot uint16) *cvnsMsgSprite {
	if int(slot) >= cvnsMsgLocalSprites {
		return nil
	}
	return m.LocalSprites[slot]
}

func (m *cvnsMsgMessage) localImage(slot int16) *cvnsMsgImageLayer {
	if slot < 0 || int(slot) >= cvnsMsgLocalImages {
		return nil
	}
	return m.LocalImages[slot]
}

// setWaitCursor 对应 CvnsMessage::set_wait_cursor。
func (m *cvnsMsgMessage) setWaitCursor(active bool) {
	cur := m.LocalSprites[1]
	if cur == nil {
		return
	}
	if active {
		if !cur.Visible {
			cur.Visible = true
			cur.X = m.X + int32(m.WaitCursorOffset[0])
			cur.Y = m.Y + int32(m.WaitCursorOffset[1])
			cur.startAnim(1)
		}
	} else if cur.Visible {
		cur.stopAnim()
		cur.Visible = false
	}
	m.rebuildCachedObjects()
}

// pollButtons 对应 CvnsMessage::poll_buttons（consume_click 由调用方处理）。
func (m *cvnsMsgMessage) pollButtons(px, py int32, leftDown bool) (hit int32, clicked bool) {
	hit = -1
	for i := range m.Buttons {
		btn := &m.Buttons[i]
		if !btn.Enabled {
			continue
		}
		x, y, w, h := btn.Hit[0], btn.Hit[1], btn.Hit[2], btn.Hit[3]
		if px >= x && py >= y && px < x+w && py < y+h {
			hit = int32(i)
			if leftDown {
				clicked = true
			}
		}
	}
	return hit, clicked
}

// advance 对应 CvnsMessage::advance。
func (m *cvnsMsgMessage) advance(delta uint32) {
	dirty := false
	for _, sp := range m.LocalSprites {
		if sp == nil {
			continue
		}
		was := sp.snapshot()
		sp.advance(delta)
		if sp.FinishedDelete || sp.snapshot() != was {
			dirty = true
		}
	}
	if dirty {
		m.rebuildCachedObjects()
	}
}

// cvnsMsgLocalSpriteToObject 对应 local_sprite_to_scene_object。
func cvnsMsgLocalSpriteToObject(sprite *cvnsMsgSprite, images *[cvnsMsgLocalImages]*cvnsMsgImageLayer) *sceneObject {
	draw := newDrawState()
	draw.Words[2] = uint32(uint16(sprite.SrcRect[0]))
	draw.Words[3] = uint32(uint16(sprite.SrcRect[1]))
	draw.Words[4] = uint32(uint16(sprite.W))
	draw.Words[5] = uint32(uint16(sprite.H))
	draw.Words[6] = uint32(uint16(sprite.OriginX))
	draw.Words[7] = uint32(uint16(sprite.OriginY))
	draw.Words[8] = uint32(sprite.X)
	draw.Words[9] = uint32(sprite.Y)
	draw.Words[10] = uint32(sprite.Z)
	if sprite.BlendMode == 1 {
		draw.Words[16] = 1
	}
	alpha := sprite.Alpha
	if alpha > 256 {
		alpha = 256
	}
	draw.Words[17] = uint32(alpha)
	draw.Words[18] = math.Float32bits(float32(sprite.ScaleX) / 1000.0)
	draw.Words[19] = math.Float32bits(float32(sprite.ScaleY) / 1000.0)
	draw.Words[20] = uint32(sprite.Rotation)
	obj := newSceneObject()
	obj.Shown = sprite.Visible
	obj.Flags = sprite.Flags
	obj.Draw = draw
	switch sprite.Kind {
	case cvnsMsgSpriteImage:
		layer := images[sprite.ImageSlot]
		if layer == nil {
			return nil
		}
		obj.Image = &format.Image{W: int(layer.Width), H: int(layer.Height), RGBA: layer.activePixels()}
		obj.ImageName = append([]byte{}, layer.Name...)
	case cvnsMsgSpriteSolidRect:
		draw.Words[14] = sprite.SolidColor & 0x00ffffff
	case cvnsMsgSpriteVideo:
		return nil
	}
	return obj
}

// ---------------- CVNS 消息宿主 ----------------

// cvnsMsgHost 对应 CvnsMessageHost。
type cvnsMsgHost struct {
	Windows  [cvnsMsgWindows]*cvnsMsgWindow
	Messages [cvnsMsgMessages]*cvnsMsgMessage

	TextShadow bool
	ReadSkip   bool
	AutoSkip   bool

	AutoWaitElapsedMS  uint32
	ClickWaitElapsedMS uint32
	// ExternalGlyphs 是 0x600/0x601 的外部 MSK0 字形表。
	ExternalGlyphs cvnsMsgExternalGlyphBank
}

func (h *cvnsMsgHost) reset() {
	h.Windows = [cvnsMsgWindows]*cvnsMsgWindow{}
	h.Messages = [cvnsMsgMessages]*cvnsMsgMessage{}
	h.AutoWaitElapsedMS = 0
	h.ClickWaitElapsedMS = 0
}

// visibleObjects 对应 CvnsMessageHost::visible_objects。
func (h *cvnsMsgHost) visibleObjects() []*sceneObject {
	var out []*sceneObject
	for _, msg := range h.Messages {
		if msg == nil || !msg.Visible {
			continue
		}
		out = append(out, msg.CachedObjects...)
	}
	return out
}

// advanceFrame 对应 CvnsMessageHost::advance_frame（同时推进字形揭示）。
func (h *cvnsMsgHost) advanceFrame(delta uint32, texts *[textObjects]*fontCellText, defaultFace []byte) {
	for _, msg := range h.Messages {
		if msg == nil {
			continue
		}
		msg.advance(delta)
		winIdx := msg.WinSlot
		if winIdx < 0 || winIdx >= cvnsMsgWindows {
			continue
		}
		if win := h.Windows[winIdx]; win != nil {
			if text := texts[winIdx]; text != nil {
				fontCellAdvance(text, delta)
				win.syncMetadataToText(text, msg.Paused, defaultFace)
			}
		}
	}
}

func (h *cvnsMsgHost) checkWinSlot(slot uint32) (int, error) {
	if slot < cvnsMsgWindows {
		return int(slot), nil
	}
	return 0, fmt.Errorf("CVNS window slot outside 0..7")
}

func (h *cvnsMsgHost) checkMsgSlot(slot uint32) (int, error) {
	if slot < cvnsMsgMessages {
		return int(slot), nil
	}
	return 0, fmt.Errorf("CVNS message slot outside 0..3")
}

func (h *cvnsMsgHost) checkLocalSprite(slot uint32) (int, error) {
	if slot < cvnsMsgLocalSprites {
		return int(slot), nil
	}
	return 0, fmt.Errorf("CVNS local sprite slot outside 0..19")
}

func (h *cvnsMsgHost) checkLocalImage(slot uint32) (int, error) {
	if slot < cvnsMsgLocalImages {
		return int(slot), nil
	}
	return 0, fmt.Errorf("CVNS local image outside 0..5")
}

func (h *cvnsMsgHost) checkButtonSlot(slot uint32) (int, error) {
	if slot < cvnsMsgInlineButtons {
		return int(slot), nil
	}
	return 0, fmt.Errorf("CVNS button slot outside 0..11")
}

func (h *cvnsMsgHost) requireWinMut(slot uint32) (int, error) {
	idx, err := h.checkWinSlot(slot)
	if err != nil {
		return 0, err
	}
	if h.Windows[idx] == nil {
		return 0, fmt.Errorf("CVNS window slot is empty")
	}
	return idx, nil
}

func (h *cvnsMsgHost) requireMsgWinMut(msgSlot uint32) (int, int, error) {
	idx, err := h.checkMsgSlot(msgSlot)
	if err != nil {
		return 0, 0, err
	}
	msg := h.Messages[idx]
	if msg == nil {
		return 0, 0, fmt.Errorf("CVNS message slot is empty")
	}
	winIdx := msg.WinSlot
	if winIdx < 0 || winIdx >= cvnsMsgWindows || h.Windows[winIdx] == nil {
		return 0, 0, fmt.Errorf("CVNS message paired window is empty")
	}
	return idx, winIdx, nil
}

func (h *cvnsMsgHost) requireLocalSpriteMut(msgSlot, spSlot uint32) (int, int, error) {
	m, _, err := h.requireMsgWinMut(msgSlot)
	if err != nil {
		return 0, 0, err
	}
	sp, err := h.checkLocalSprite(spSlot)
	if err != nil {
		return 0, 0, err
	}
	msg := h.Messages[m]
	if msg.LocalSprites[sp] == nil {
		return 0, 0, fmt.Errorf("CVNS local sprite slot is empty")
	}
	return m, sp, nil
}

// initWindow 对应 CvnsMessageHost::init_window。
func (h *cvnsMsgHost) initWindow(winIdx int, texts *[textObjects]*fontCellText, defaultFace []byte, screen [2]int32) {
	win := newCvnsMsgWindow()
	text := win.newText(defaultFace, screen)
	h.Windows[winIdx] = win
	texts[winIdx] = text
}

// deleteWindow 对应 CvnsMessageHost::delete_window。
func (h *cvnsMsgHost) deleteWindow(winIdx int, texts *[textObjects]*fontCellText) {
	h.Windows[winIdx] = nil
	texts[winIdx] = nil
}

// syncWin 对应 CvnsMessageHost::sync_win。
func (h *cvnsMsgHost) syncWin(winIdx int, paused bool, texts *[textObjects]*fontCellText, defaultFace []byte) {
	if winIdx < 0 || winIdx >= cvnsMsgWindows {
		return
	}
	if win, text := h.Windows[winIdx], texts[winIdx]; win != nil && text != nil {
		win.syncMetadataToText(text, paused, defaultFace)
	}
}

// ---------------- 文本输出 ----------------

// cvnsMsgIsSjisLead 对应 is_sjis_lead。
func cvnsMsgIsSjisLead(b byte) bool { return fontCellIsSjisLead(b) }

// cvnsMsgIsKinsokuChar 对应 is_kinsoku_char。
func cvnsMsgIsKinsokuChar(code uint16) bool {
	switch code {
	case 33089, 33090, 33142, 33144:
		return true
	}
	return false
}

// cvnsMsgPunctuationPause 对应 punctuation_pause。
func cvnsMsgPunctuationPause(code uint16, nextPair uint16, hasNext bool) int {
	switch {
	case code == 33089:
		return 1
	case code == 33090:
		return 2
	case hasNext && nextPair == 33088 && code == 33097:
		return 3
	case hasNext && nextPair == 33088 && code == 33096:
		return 4
	}
	return 0
}

// cvnsMsgLayoutLineCount 对应 layout_line_count（sub_443920）。
func cvnsMsgLayoutLineCount(win *cvnsMsgWindow, bytes []byte, rubyLines *[32]uint32) uint32 {
	x := win.Cursor[0]
	line := 0
	limit := win.lineEnd()
	fullStep := win.GlyphSize + win.Spacing[0]
	halfStep := (win.GlyphSize >> 1) + win.Spacing[0]
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		switch bytes[i] {
		case '\\':
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			switch next {
			case 'n':
				x = win.Area[0]
				line++
				i += 2
			case 'c':
				i += 2
			case 'w':
				i += 3
			default:
				i++
			}
		case '{':
			if line < 32 {
				rubyLines[line] = 1
			}
			i++
			for i < len(bytes) && bytes[i] != 0 && bytes[i] != '/' {
				if cvnsMsgIsSjisLead(bytes[i]) && i+1 < len(bytes) && bytes[i+1] != 0 {
					i += 2
					x += fullStep
				} else {
					i++
				}
			}
			if i < len(bytes) && bytes[i] == '/' {
				i++
			}
			for i < len(bytes) && bytes[i] != 0 && bytes[i] != '}' {
				if cvnsMsgIsSjisLead(bytes[i]) && i+1 < len(bytes) && bytes[i+1] != 0 {
					i += 2
				} else {
					i++
				}
			}
			if i < len(bytes) && bytes[i] == '}' {
				i++
			}
		default:
			b := bytes[i]
			if cvnsMsgIsSjisLead(b) && i+1 < len(bytes) && bytes[i+1] != 0 {
				code := uint16(b)<<8 | uint16(bytes[i+1])
				i += 2
				if x >= limit && (!win.Kinsoku || !cvnsMsgIsKinsokuChar(code)) {
					x = win.Area[0]
					line++
				}
				x += fullStep
			} else {
				i++
				if x >= limit {
					x = win.Area[0]
					line++
				}
				x += halfStep
			}
		}
	}
	return uint32(line + 1)
}

// cvnsMsgPushGlyph 对应 push_cvns_glyph。
func cvnsMsgPushGlyph(
	win *cvnsMsgWindow,
	text *fontCellText,
	code uint16,
	pos [2]int32,
	size uint32,
	shadow, animated, wcInstant bool,
	totalDelay *uint32,
	baseStep uint32,
	pauseMult int,
) {
	isAnim := animated && !wcInstant && baseStep > 0
	delayMS := uint32(0)
	if isAnim {
		delayMS = *totalDelay
		next := baseStep
		if pauseMult > 0 {
			next = fontCellSaturatingAdd(next, uint32(pauseMult)*100)
		}
		*totalDelay = fontCellSaturatingAdd(*totalDelay, next)
	}
	outline := [2]uint32{0, 0}
	if shadow {
		outline = [2]uint32{2, 0}
	}
	revealMode := uint32(0)
	durationMS := uint32(0)
	if isAnim {
		revealMode = uint32(win.Reveal[0])
		if win.Reveal[1] > 0 {
			durationMS = uint32(win.Reveal[1])
		}
	}
	shown := !isAnim || delayMS == 0
	opacity := uint32(255)
	if isAnim && revealMode == 1 {
		opacity = 0
	}
	revealWidth := size + 4
	if isAnim && revealMode == 2 {
		revealWidth = 0
	}
	gradient := win.GradientDir
	if gradient > 3 {
		gradient = 3
	}
	text.Glyphs = append(text.Glyphs, fontCellGlyph{
		Face:          append([]byte{}, text.Face...),
		Bold:          text.Bold,
		RevisionAlpha: text.RevisionAlpha,
		Code:          code,
		Position:      pos,
		Size:          size,
		Colors:        win.Colors,
		Gradient:      gradient,
		Outline:       outline,
		DelayMS:       delayMS,
		DurationMS:    durationMS,
		Active:        isAnim,
		Shown:         shown,
		Opacity:       opacity,
		RevealMode:    revealMode,
		RevealWidth:   revealWidth,
	})
}

// writeTextToWindow 对应 CvnsMessageHost::write_text_to_window。
func (h *cvnsMsgHost) writeTextToWindow(
	winIdx int,
	bytes []byte,
	animated, instant bool,
	settings fontCellSettings,
	texts *[textObjects]*fontCellText,
	defaultFace []byte,
) {
	if winIdx < 0 || winIdx >= cvnsMsgWindows {
		return
	}
	win := h.Windows[winIdx]
	text := texts[winIdx]
	if win == nil || text == nil {
		return
	}
	var rubyLines [32]uint32
	if win.Ruby {
		_ = cvnsMsgLayoutLineCount(win, bytes, &rubyLines)
		if rubyLines[0] != 0 || win.RubyAlways {
			win.Cursor[1] += win.RubySize
		}
	}
	baseStep := uint32(0)
	if animated && !instant {
		switch settings.Speed {
		case 0:
			baseStep = 0
		case 1:
			baseStep = uint32(win.CharDelayMS) >> 1
		case 2:
			baseStep = uint32(win.CharDelayMS)
		case 3:
			baseStep = (uint32(win.CharDelayMS) * 3) >> 1
		case 4:
			baseStep = uint32(win.CharDelayMS) * 2
		default:
			baseStep = uint32(win.CharDelayMS)
		}
	}
	limit := win.lineEnd()
	lineStep := win.GlyphSize + win.Spacing[1]
	fullStep := win.GlyphSize + win.Spacing[0]
	halfStep := (win.GlyphSize >> 1) + win.Spacing[0]
	lineIdx := 0
	wcInstant := false
	totalDelay := uint32(0)
	i := 0
	for i < len(bytes) && bytes[i] != 0 {
		if bytes[i] == '\\' {
			next := byte(0)
			if i+1 < len(bytes) {
				next = bytes[i+1]
			}
			switch next {
			case 'n':
				win.Cursor[0] = win.Area[0]
				win.Cursor[1] += lineStep
				lineIdx++
				if win.Ruby && ((lineIdx < 32 && rubyLines[lineIdx] != 0) || win.RubyAlways) {
					win.Cursor[1] += win.RubySize
				}
				i += 2
			case 'c':
				text.Glyphs = nil
				win.Cursor = [2]int32{win.Area[0], win.Area[1]}
				i += 2
			case 'w':
				if i+2 < len(bytes) {
					switch bytes[i+2] {
					case 'c':
						wcInstant = true
						totalDelay = 0
					case 's':
						wcInstant = false
					}
				}
				i += 3
			default:
				i++
			}
			continue
		}
		if bytes[i] == '{' {
			startX := win.Cursor[0]
			rubyY := win.Cursor[1] - win.RubySize
			i++
			for i < len(bytes) && bytes[i] != 0 && bytes[i] != '/' {
				if cvnsMsgIsSjisLead(bytes[i]) && i+1 < len(bytes) && bytes[i+1] != 0 {
					code := uint16(bytes[i])<<8 | uint16(bytes[i+1])
					cvnsMsgPushGlyph(win, text, code, win.Cursor, uint32(win.GlyphSize), h.TextShadow, animated, wcInstant, &totalDelay, baseStep, 0)
					win.Cursor[0] += fullStep
					i += 2
				} else {
					i++
				}
			}
			if i < len(bytes) && bytes[i] == '/' {
				i++
			}
			rubyStart := i
			rubyCount := int32(0)
			scan := rubyStart
			for scan < len(bytes) && bytes[scan] != 0 && bytes[scan] != '}' {
				if cvnsMsgIsSjisLead(bytes[scan]) && scan+1 < len(bytes) && bytes[scan+1] != 0 {
					rubyCount++
					scan += 2
				} else {
					scan++
				}
			}
			if win.Ruby && rubyCount > 0 {
				rubyTotalFP := (rubyCount * win.RubySize) << 10
				baseSpanFP := (win.Cursor[0] - startX) << 10
				var rxFP, stepFP int32
				if rubyTotalFP <= baseSpanFP {
					pad := (baseSpanFP - rubyTotalFP) / (2 * rubyCount)
					rxFP = (startX << 10) + pad
					stepFP = (win.RubySize << 10) + win.RubySpacing + 2*pad
				} else {
					rxFP = (startX << 10) - ((rubyTotalFP - baseSpanFP) >> 1)
					stepFP = win.RubySize << 10
				}
				r := rubyStart
				for r < scan {
					if cvnsMsgIsSjisLead(bytes[r]) && r+1 < scan {
						code := uint16(bytes[r])<<8 | uint16(bytes[r+1])
						cvnsMsgPushGlyph(win, text, code, [2]int32{rxFP >> 10, rubyY}, uint32(win.RubySize), h.TextShadow, animated, wcInstant, &totalDelay, baseStep, 0)
						rxFP += stepFP
						r += 2
					} else {
						r++
					}
				}
			}
			i = scan
			if i < len(bytes) && bytes[i] == '}' {
				i++
			}
			continue
		}
		if cvnsMsgIsSjisLead(bytes[i]) && i+1 < len(bytes) && bytes[i+1] != 0 {
			code := uint16(bytes[i])<<8 | uint16(bytes[i+1])
			nextPair := uint16(0)
			hasNext := i+3 < len(bytes) && cvnsMsgIsSjisLead(bytes[i+2])
			if hasNext {
				nextPair = uint16(bytes[i+2])<<8 | uint16(bytes[i+3])
			}
			pause := 0
			if !(i+2 < len(bytes) && bytes[i+2] == 0) {
				pause = cvnsMsgPunctuationPause(code, nextPair, hasNext)
			}
			i += 2
			if win.Cursor[0] >= limit && (!win.Kinsoku || !cvnsMsgIsKinsokuChar(code)) {
				win.Cursor[0] = win.Area[0]
				win.Cursor[1] += lineStep
				lineIdx++
				if win.Ruby && ((lineIdx < 32 && rubyLines[lineIdx] != 0) || win.RubyAlways) {
					win.Cursor[1] += win.RubySize
				}
			}
			cvnsMsgPushGlyph(win, text, code, win.Cursor, uint32(win.GlyphSize), h.TextShadow, animated, wcInstant, &totalDelay, baseStep, pause)
			win.Cursor[0] += fullStep
		} else {
			code := uint16(bytes[i])
			i++
			if win.Cursor[0] >= limit {
				win.Cursor[0] = win.Area[0]
				win.Cursor[1] += lineStep
				lineIdx++
				if win.Ruby && (lineIdx < 32 && rubyLines[lineIdx] != 0 || win.RubyAlways) {
					win.Cursor[1] += win.RubySize
				}
			}
			cvnsMsgPushGlyph(win, text, code, win.Cursor, uint32(win.GlyphSize), h.TextShadow, animated, wcInstant, &totalDelay, baseStep, 0)
			win.Cursor[0] += halfStep
		}
	}
	win.syncMetadataToText(text, false, defaultFace)
}

// cvnsMsgHandle 对应 CvnsMessageHost::handle（窗口/消息/本地精灵/按钮命令）。
// 返回值 true 表示本帧应停在等待点（这些命令都不会，恒为 false）。
func (h *cvnsMsgHost) cvnsMsgHandle(
	c *callCtx,
	texts *[textObjects]*fontCellText,
	settings fontCellSettings,
	defaultFace []byte,
	screen [2]int32,
) (bool, error) {
	switch c.cmd {
	case 0x4d0: // create window
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := h.checkWinSlot(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		h.initWindow(idx, texts, defaultFace, screen)
	case 0x4d1: // delete window
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := h.checkWinSlot(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		h.deleteWindow(idx, texts)
	case 0x4d2: // position
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Windows[idx].Position = [2]int32{int32(a[1]), int32(a[2])}
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4d3: // size
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Windows[idx].Size = [2]int32{int32(a[1]), int32(a[2])}
	case 0x4d4: // text area
		a, err := c.args(5)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		h.Windows[idx].applyArea(int32(a[1]), int32(a[2]), int32(a[3]), int32(a[4]))
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4d5: // clear
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if win, text := h.Windows[idx], texts[idx]; win != nil && text != nil {
			win.clearGlyphs(text)
			win.syncMetadataToText(text, false, defaultFace)
		}
	case 0x4d6: // font size / spacing
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		win := h.Windows[idx]
		if int32(a[1]) > 0 {
			win.GlyphSize = int32(a[1])
		}
		if int32(a[2]) >= 0 {
			win.Spacing[0] = int32(a[2])
		}
		if int32(a[3]) >= 0 {
			win.Spacing[1] = int32(a[3])
		}
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4d7: // font face
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		faceRef, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(slotV)
		if err != nil {
			return false, err
		}
		face, err := c.m.ResolveString(faceRef)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[idx].Face = append([]byte{}, face...)
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4d8: // colors
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		win := h.Windows[idx]
		if a[1]&0xff000000 == 0 {
			win.Colors[0] = a[1]
		}
		if a[2]&0xff000000 == 0 {
			win.Colors[1] = a[2]
		}
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4d9: // kinsoku
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[idx].Kinsoku = a[1] != 0
	case 0x4dc: // reveal
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Windows[idx].Reveal = [2]int32{int32(a[1]), int32(a[2])}
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4dd: // char delay
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[idx].CharDelayMS = int32(a[1])
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4de: // cursor
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Windows[idx].Cursor = [2]int32{int32(a[1]), int32(a[2])}
		h.syncWin(idx, false, texts, defaultFace)
	case 0x4df: // draw immediate
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		raw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(slotV)
		if err != nil {
			return false, err
		}
		bytes, err := c.m.ResolveString(raw)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.writeTextToWindow(idx, bytes, false, true, settings, texts, defaultFace)
	case 0x500: // gradient direction
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[idx].GradientDir = a[1]
		h.syncWin(idx, false, texts, defaultFace)
	case 0x501: // z priority
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[idx].Z = int32(a[1])
		h.syncWin(idx, false, texts, defaultFace)
	case 0x608, 0x609, 0x60a, 0x60b: // ruby settings
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		win := h.Windows[idx]
		switch c.cmd {
		case 0x608:
			win.Ruby = a[1] != 0
		case 0x609:
			win.RubySize = int32(a[1])
		case 0x60a:
			win.RubySpacing = int32(a[1])
		case 0x60b:
			win.RubyAlways = a[1] != 0
		}
		h.syncWin(idx, false, texts, defaultFace)
	case 0x60f: // line count
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		raw, err := c.arg(2)
		if err != nil {
			return false, err
		}
		idx, err := h.requireWinMut(slotV)
		if err != nil {
			return false, err
		}
		bytes, err := c.m.ResolveString(raw)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		var rubyLines [32]uint32
		count := cvnsMsgLayoutLineCount(h.Windows[idx], bytes, &rubyLines)
		c.set0(count)
	case 0x510: // create message box
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		m, err := h.checkMsgSlot(a[0])
		if err != nil {
			return false, err
		}
		wIdx, err := h.checkWinSlot(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		h.initWindow(wIdx, texts, defaultFace, screen)
		win := h.Windows[wIdx]
		x, y, w, hh := int32(a[2]), int32(a[3]), int32(a[4]), int32(a[5])
		win.Size = [2]int32{w, hh}
		win.Position = [2]int32{x, y}
		win.applyArea(0, 0, w, hh)
		win.GlyphSize = 24
		win.Colors = [2]uint32{0x00ffffff, 0x00ffffff}
		win.GradientDir = 0
		win.CharDelayMS = 30
		win.Reveal = [2]int32{0, 0}
		win.Kinsoku = true
		win.Z = 1
		if text := texts[wIdx]; text != nil {
			win.syncMetadataToText(text, false, defaultFace)
		}
		h.Messages[m] = newCvnsMsgMessage(wIdx, x, y, w, hh)
	case 0x511: // show message
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		show := a[1] != 0
		msg := h.Messages[m]
		if msg.Visible != show {
			msg.show(h.Windows[wIdx], show)
		}
		if msg := h.Messages[m]; msg != nil {
			msg.Paused = false
		}
		h.syncWin(wIdx, false, texts, defaultFace)
	case 0x513: // delete message
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		m, err := h.checkMsgSlot(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if msg := h.Messages[m]; msg != nil {
			h.Messages[m] = nil
			if msg.WinSlot >= 0 && msg.WinSlot < cvnsMsgWindows {
				h.deleteWindow(msg.WinSlot, texts)
			}
		}
	case 0x514: // font size
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		sizeV, err := c.arg(2)
		if err != nil {
			return false, err
		}
		_, wIdx, err := h.requireMsgWinMut(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if int32(sizeV) > 0 {
			h.Windows[wIdx].GlyphSize = int32(sizeV)
		}
		h.syncWin(wIdx, false, texts, defaultFace)
	case 0x515: // attach sprite
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		sp, err := h.checkLocalSprite(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		attach := a[2] != 0
		msg.AttachedFlags[sp] = attach
		if attach {
			if sprt := msg.LocalSprites[sp]; sprt != nil {
				if !msg.Visible || msg.Paused {
					sprt.Visible = false
				} else {
					sprt.X = msg.X + int32(msg.AttachedOffsets[sp][0])
					sprt.Y = msg.Y + int32(msg.AttachedOffsets[sp][1])
					sprt.Visible = true
				}
				msg.rebuildCachedObjects()
			}
		}
	case 0x516: // attach offset
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		sp, err := h.checkLocalSprite(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		h.Messages[m].AttachedOffsets[sp] = [2]int16{int16(a[2]), int16(a[3])}
	case 0x517: // message text
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		bytes, err := c.m.ResolveString(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.writeTextToWindow(wIdx, bytes, false, true, settings, texts, defaultFace)
		paused := h.Messages[m].Paused
		h.syncWin(wIdx, paused, texts, defaultFace)
	case 0x518: // spacing
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		_, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		win := h.Windows[wIdx]
		if int32(a[1]) >= 0 {
			win.Spacing[0] = int32(a[1])
		}
		if int32(a[2]) >= 0 {
			win.Spacing[1] = int32(a[2])
		}
		h.syncWin(wIdx, false, texts, defaultFace)
	case 0x519: // char delay
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		_, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[wIdx].CharDelayMS = int32(a[1])
		h.syncWin(wIdx, false, texts, defaultFace)
	case 0x51a: // wait cursor
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		mode := uint16(a[1])
		msg.WaitCursorMode = mode
		if mode == 1 {
			msg.WaitCursorOffset = [2]int16{int16(a[2]), int16(a[3])}
		} else {
			msg.WaitCursorOffset = [2]int16{}
		}
	case 0x51b: // pause
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		if msg.Visible && h.Windows[wIdx] != nil {
			paused := a[1] != 0
			msg.Paused = paused
			h.syncWin(wIdx, paused, texts, defaultFace)
		}
	case 0x51d: // area
		a, err := c.args(5)
		if err != nil {
			return false, err
		}
		_, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		h.Windows[wIdx].applyArea(int32(a[1]), int32(a[2]), int32(a[3]), int32(a[4]))
		h.syncWin(wIdx, false, texts, defaultFace)
	case 0x51e: // colors
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		_, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		win := h.Windows[wIdx]
		if a[1]&0xff000000 == 0 {
			win.Colors[0] = a[1]
		}
		if a[2]&0xff000000 == 0 {
			win.Colors[1] = a[2]
		}
		h.syncWin(wIdx, false, texts, defaultFace)
	case 0x51f: // paused query
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		m, err := h.checkMsgSlot(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		paused := h.Messages[m] != nil && h.Messages[m].Paused
		c.set0b(paused)
	case 0x521: // clear message text
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		paused := h.Messages[m].Paused
		if win, text := h.Windows[wIdx], texts[wIdx]; win != nil && text != nil {
			win.clearGlyphs(text)
			win.syncMetadataToText(text, paused, defaultFace)
		}
	case 0x522: // cursor
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Windows[wIdx].Cursor = [2]int32{int32(a[1]), int32(a[2])}
		h.syncWin(wIdx, h.Messages[m].Paused, texts, defaultFace)
	case 0x523: // reveal
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Windows[wIdx].Reveal = [2]int32{int32(a[1]), int32(a[2])}
		h.syncWin(wIdx, h.Messages[m].Paused, texts, defaultFace)
	case 0x524: // gradient
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[wIdx].GradientDir = a[1]
		h.syncWin(wIdx, h.Messages[m].Paused, texts, defaultFace)
	case 0x525: // z
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Windows[wIdx].Z = int32(a[1])
		h.syncWin(wIdx, h.Messages[m].Paused, texts, defaultFace)
	case 0x526: // move box
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		x, y := int32(a[2]), int32(a[3])
		var nx, ny, dx, dy int32
		switch a[1] {
		case 0:
			nx, ny = x, y
			dx, dy = x-msg.X, y-msg.Y
		case 1:
			nx, ny = msg.X+x, msg.Y+y
			dx, dy = x, y
		default:
			nx, ny = msg.X, msg.Y
		}
		msg.X, msg.Y = nx, ny
		for _, sp := range msg.LocalSprites {
			if sp != nil {
				sp.X += dx
				sp.Y += dy
			}
		}
		for bi := range msg.Buttons {
			if msg.Buttons[bi].Enabled {
				msg.Buttons[bi].Hit[0] += dx
				msg.Buttons[bi].Hit[1] += dy
			}
		}
		msg.rebuildCachedObjects()
		h.Windows[wIdx].Position = [2]int32{nx, ny}
		h.syncWin(wIdx, h.Messages[m].Paused, texts, defaultFace)
	case 0x527: // message active query
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		m, err := h.checkMsgSlot(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		if h.Messages[m] != nil {
			c.set0(1)
		} else {
			c.set0(0)
		}
	case 0x630: // bounds query
		slotV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(slotV)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		c.setResult(1, uint32(msg.X))
		c.setResult(2, uint32(msg.Y))
		c.setResult(3, uint32(msg.W))
		c.setResult(4, uint32(msg.H))
	case 0x531: // release local image
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		img, err := h.checkLocalImage(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Messages[m].LocalImages[img] = nil
		h.Messages[m].rebuildCachedObjects()
	case 0x534: // local image size query
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		img, err := h.checkLocalImage(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		if layer := h.Messages[m].LocalImages[img]; layer != nil {
			c.set0(1)
			c.setResult(1, layer.Width)
			c.setResult(2, layer.Height)
		} else {
			c.set0(0)
		}
	case 0x535: // HSL tint
		a, err := c.args(5)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		img, err := h.checkLocalImage(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		if a[2] == 0 || a[2] >= 16 {
			if layer := h.Messages[m].LocalImages[img]; layer != nil {
				cvnsMsgApplyHSLTint(layer, a[3], a[4])
				h.Messages[m].rebuildCachedObjects()
			}
		}
	case 0x538: // create local sprite
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		sp, err := h.checkLocalSprite(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Messages[m].LocalSprites[sp] = &cvnsMsgSprite{}
		h.Messages[m].rebuildCachedObjects()
	case 0x539: // delete local sprite
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		sp, err := h.checkLocalSprite(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Messages[m].LocalSprites[sp] = nil
		h.Messages[m].rebuildCachedObjects()
	case 0x53a: // src rect with image dims
		a, err := c.args(7)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if a[2] >= cvnsMsgLocalImages {
			return false, fmt.Errorf("CVNS local image outside 0..5")
		}
		msg := h.Messages[m]
		layer := msg.LocalImages[a[2]]
		if layer == nil {
			return false, fmt.Errorf("CVNS local image slot is empty")
		}
		dims := [2]int32{layer.width(), layer.height()}
		if _, err := c.finish(7); err != nil {
			return false, err
		}
		msg.LocalSprites[sp].setSrcRect(int16(a[2]), int32(a[3]), int32(a[4]), int32(a[5]), int32(a[6]), dims, true, true)
		msg.rebuildCachedObjects()
	case 0x53c: // sprite position
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		sprite := msg.LocalSprites[sp]
		sprite.X = int32(a[2])
		sprite.Y = int32(a[3])
		msg.rebuildCachedObjects()
	case 0x53d: // sprite z
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		if z := int32(a[2]); z >= 0 && z < 128 {
			msg.LocalSprites[sp].Z = z
		}
		msg.rebuildCachedObjects()
	case 0x53e: // sprite alpha
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		alpha := a[2]
		if alpha > 256 {
			alpha = 256
		}
		h.Messages[m].LocalSprites[sp].Alpha = uint16(alpha)
		h.Messages[m].rebuildCachedObjects()
	case 0x540: // sprite origin
		a, err := c.args(4)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(4); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		sprite := msg.LocalSprites[sp]
		sprite.OriginX = int32(a[2])
		sprite.OriginY = int32(a[3])
		msg.rebuildCachedObjects()
	case 0x543: // sprite visibility
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		h.Messages[m].LocalSprites[sp].Visible = a[2] != 0
		h.Messages[m].rebuildCachedObjects()
	case 0x544, 0x545: // animation frame
		n := 13
		if c.cmd == 0x545 {
			n = 12
		}
		a, err := c.args(n)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		frame := int(a[2])
		if frame >= cvnsMsgAnimFrames {
			return false, fmt.Errorf("CVNS animation frame outside 0..63")
		}
		playlist := int32(-1)
		if c.cmd == 0x544 {
			playlist = int32(a[12])
		}
		if _, err := c.finish(n); err != nil {
			return false, err
		}
		h.Messages[m].LocalSprites[sp].setAnimFrame(
			frame,
			int16(a[3]), int16(a[4]), int16(a[5]),
			int16(a[6]), int16(a[7]), int16(a[8]), int16(a[9]),
			int16(a[10]), int16(a[11]), playlist,
		)
	case 0x548: // raw src rect
		a, err := c.args(7)
		if err != nil {
			return false, err
		}
		m, sp, err := h.requireLocalSpriteMut(a[0], a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(7); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		msg.LocalSprites[sp].setSrcRect(
			int16(a[2]),
			int32(int16(a[3])), int32(int16(a[4])), int32(int16(a[5])), int32(int16(a[6])),
			[2]int32{0, 0}, false, true,
		)
		msg.rebuildCachedObjects()
	case 0x54f: // local sprite exists query
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, err := h.checkMsgSlot(a[0])
		if err != nil {
			return false, err
		}
		sp, err := h.checkLocalSprite(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0b(h.Messages[m] != nil && h.Messages[m].LocalSprites[sp] != nil)
	case 0x550: // button state
		a, err := c.args(11)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		btnIdx, err := h.checkButtonSlot(a[1])
		if err != nil {
			return false, err
		}
		stateIdx := int(a[2])
		spSlot, err := h.checkLocalSprite(a[3])
		if err != nil {
			return false, err
		}
		if stateIdx >= cvnsMsgButtonStates {
			return false, fmt.Errorf("CVNS button state outside 0..5")
		}
		if _, err := c.finish(11); err != nil {
			return false, err
		}
		btn := &h.Messages[m].Buttons[btnIdx]
		btn.SpriteSlot = uint16(spSlot)
		btn.States[stateIdx] = cvnsMsgButtonState{
			ImageSlot: int16(a[4]),
			SX:        int16(a[5]), SY: int16(a[6]),
			SW: int16(a[7]), SH: int16(a[8]),
			DX: int16(a[9]), DY: int16(a[10]),
		}
	case 0x551: // button hit rect
		a, err := c.args(6)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		btnIdx, err := h.checkButtonSlot(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(6); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		msg.Buttons[btnIdx].Hit = [4]int32{
			msg.X + int32(int16(a[2])),
			msg.Y + int32(int16(a[3])),
			int32(int16(a[4])),
			int32(int16(a[5])),
		}
	case 0x554: // button enabled query
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		btnIdx, err := h.checkButtonSlot(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		c.set0b(h.Messages[m].Buttons[btnIdx].Enabled)
	case 0x555: // button init
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		btnIdx, err := h.checkButtonSlot(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		btn := &h.Messages[m].Buttons[btnIdx]
		btn.Enabled = true
		btn.PrevState = uint16(a[2])
	case 0x556: // button state change
		a, err := c.args(3)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		btnIdx, err := h.checkButtonSlot(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(3); err != nil {
			return false, err
		}
		if btnIdx < cvnsMsgInlineButtons {
			msg := h.Messages[m]
			btn := &msg.Buttons[btnIdx]
			btn.CurState = uint16(a[2])
			if btn.PrevState != btn.CurState && int(btn.CurState) < cvnsMsgButtonStates {
				st := btn.States[btn.CurState]
				if sp := msg.localSprite(btn.SpriteSlot); sp != nil {
					dims := [2]int32{int32(st.SW), int32(st.SH)}
					if layer := msg.localImage(st.ImageSlot); layer != nil {
						dims = [2]int32{layer.width(), layer.height()}
					}
					sp.setSrcRect(st.ImageSlot, int32(st.SX), int32(st.SY), int32(st.SW), int32(st.SH), dims, false, true)
				}
			}
			msg.Buttons[btnIdx].PrevState = uint16(a[2])
			msg.rebuildCachedObjects()
		}
	case 0x557: // disable button
		a, err := c.args(2)
		if err != nil {
			return false, err
		}
		m, _, err := h.requireMsgWinMut(a[0])
		if err != nil {
			return false, err
		}
		btnIdx, err := h.checkButtonSlot(a[1])
		if err != nil {
			return false, err
		}
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Messages[m].Buttons[btnIdx].Enabled = false
	default:
		return false, fmt.Errorf("unhandled CVNS message command")
	}
	return false, nil
}

// cvnsMsgHandleImage 对应 CvnsMessageHost::handle_image（0x530/0x531）。
// load 是宿主的图片装载回调（成功返回解码后的 RGBA 图）。
func (h *cvnsMsgHost) cvnsMsgHandleImage(
	c *callCtx,
	load func(name []byte) (*format.Image, bool, error),
) (bool, error) {
	msgV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	imgV, err := c.arg(2)
	if err != nil {
		return false, err
	}
	m, _, err := h.requireMsgWinMut(msgV)
	if err != nil {
		return false, err
	}
	img, err := h.checkLocalImage(imgV)
	if err != nil {
		return false, err
	}
	if c.cmd == 0x531 {
		if _, err := c.finish(2); err != nil {
			return false, err
		}
		h.Messages[m].LocalImages[img] = nil
		h.Messages[m].rebuildCachedObjects()
		return false, nil
	}
	if c.cmd != 0x530 {
		return false, fmt.Errorf("unhandled CVNS message image command")
	}
	nameRef, err := c.arg(3)
	if err != nil {
		return false, err
	}
	alphaFlag, err := c.arg(4)
	if err != nil {
		return false, err
	}
	name, err := c.m.ResolveString(nameRef)
	if err != nil {
		return false, err
	}
	decoded, found, err := load(name)
	if err != nil {
		return false, err
	}
	if !found || decoded == nil {
		return false, fmt.Errorf("failed to load CVNS message image")
	}
	if _, err := c.finish(4); err != nil {
		return false, err
	}
	useAlpha := alphaFlag != 0
	pixels := append([]byte{}, decoded.RGBA...)
	if !useAlpha {
		for p := 0; p+3 < len(pixels); p += 4 {
			pixels[p+3] = 255
		}
	}
	layer := &cvnsMsgImageLayer{
		Name:     append([]byte{}, name...),
		Pixels:   pixels,
		Width:    uint32(decoded.W),
		Height:   uint32(decoded.H),
		UseAlpha: useAlpha,
	}
	h.Messages[m].LocalImages[img] = layer
	h.Messages[m].rebuildCachedObjects()
	return false, nil
}

// cvnsMsgHandlePointer 对应 handle_pointer_or_buttons（0x553/0x631）。
// consume 在命中点击时被调用（消费鼠标按下沿）。
func (h *cvnsMsgHost) cvnsMsgHandlePointer(
	c *callCtx,
	px, py int32,
	leftDown bool,
	consume func(),
) (bool, error) {
	msgV, err := c.arg(1)
	if err != nil {
		return false, err
	}
	m, _, err := h.requireMsgWinMut(msgV)
	if err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x553:
		if _, err := c.finish(1); err != nil {
			return false, err
		}
		hit, clicked := h.Messages[m].pollButtons(px, py, leftDown)
		if clicked && consume != nil {
			consume()
		}
		c.setResult(4, uint32(hit))
		if clicked {
			c.setResult(5, 1)
		} else {
			c.setResult(5, 0)
		}
	case 0x631:
		x, err := c.argI(2)
		if err != nil {
			return false, err
		}
		y, err := c.argI(3)
		if err != nil {
			return false, err
		}
		w, err := c.argI(4)
		if err != nil {
			return false, err
		}
		hh, err := c.argI(5)
		if err != nil {
			return false, err
		}
		if _, err := c.finish(5); err != nil {
			return false, err
		}
		msg := h.Messages[m]
		rx, ry := msg.X+x, msg.Y+y
		inside := px >= rx && py >= ry && px < rx+w && py < ry+hh
		c.set0b(inside)
	default:
		return false, fmt.Errorf("unhandled CVNS message input command")
	}
	return false, nil
}

// cvnsMsgWaitContext 汇总等待类命令的输入/设置状态。
type cvnsMsgWaitContext struct {
	Skip          bool
	ReadEligible  bool
	ReadSkip      bool
	Bypass        bool
	AutoAdvance   bool
	SyncVoice     bool
	GestureResult bool
	DeltaMS       uint32
	VoicePlaying  bool
	VoiceWaitMS   uint32
	TextDelayMS   uint32
	PointerX      int32
	PointerY      int32
}

// cvnsMsgAutoAdvanceReady 对应 auto_advance_ready。
func cvnsMsgAutoAdvanceReady(elapsed *uint32, voice int32, glyphs uint32, ctx cvnsMsgWaitContext) bool {
	*elapsed = fontCellSaturatingAdd(*elapsed, ctx.DeltaMS)
	if voice >= 0 && ctx.SyncVoice {
		if ctx.VoicePlaying {
			*elapsed = 0
			return false
		}
		return *elapsed >= fontCellSaturatingAdd(ctx.VoiceWaitMS*100, 250)
	}
	return *elapsed >= ctx.TextDelayMS
}

// cvnsMsgHandleWait 对应 CvnsMessageHost::handle_wait（0x512/0x520/0x610/0x611）。
func (h *cvnsMsgHost) cvnsMsgHandleWait(
	c *callCtx,
	texts *[textObjects]*fontCellText,
	settings fontCellSettings,
	defaultFace []byte,
	ctx cvnsMsgWaitContext,
) (bool, error) {
	switch c.cmd {
	case 0x512, 0x610:
		msgV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		finishFlags := uint16(0xc00c)
		msgID := int32(-1)
		var raw uint32
		if c.cmd == 0x512 {
			idV, err := c.arg(2)
			if err != nil {
				return false, err
			}
			msgID = int32(idV)
			raw, err = c.arg(3)
			if err != nil {
				return false, err
			}
		} else {
			finishFlags = 0xc008
			raw, err = c.arg(2)
			if err != nil {
				return false, err
			}
		}
		bytes, err := c.m.ResolveString(raw)
		if err != nil {
			return false, err
		}
		_ = msgID
		first := c.m.RepeatCount == 0
		m, err := h.checkMsgSlot(msgV)
		if err != nil {
			return false, err
		}
		msg := h.Messages[m]
		if msg == nil {
			return false, fmt.Errorf("CVNS message slot is empty")
		}
		wIdx := msg.WinSlot
		paused := msg.Paused
		if wIdx < 0 || wIdx >= cvnsMsgWindows || h.Windows[wIdx] == nil {
			return false, fmt.Errorf("CVNS message paired window is empty")
		}
		skipEnabled := ctx.Skip
		if c.cmd == 0x512 && h.ReadSkip && msgID >= 0 {
			skipEnabled = ctx.ReadEligible && (ctx.Skip || ctx.ReadSkip)
		}
		skipping := skipEnabled || ctx.Skip || ctx.Bypass
		if first {
			h.writeTextToWindow(wIdx, bytes, true, skipping, settings, texts, defaultFace)
			h.syncWin(wIdx, paused, texts, defaultFace)
		}
		if paused {
			return c.yield()
		}
		active := false
		if t := texts[wIdx]; t != nil {
			for _, g := range t.Glyphs {
				if g.Active {
					active = true
					break
				}
			}
		}
		finishNow := !active
		if active && c.cmd == 0x512 {
			if skipping {
				finishNow = true
			} else if ctx.GestureResult {
				finishNow = true
			}
		}
		if finishNow {
			if active {
				if t := texts[wIdx]; t != nil {
					fontCellFinishReveal(t)
				}
			}
			return c.done(finishFlags)
		}
		return c.yield()
	case 0x520:
		msgV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		if _, err := c.arg(2); err != nil {
			return false, err
		}
		voiceV, err := c.arg(3)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(msgV)
		if err != nil {
			return false, err
		}
		if h.Messages[m].Paused {
			return c.yield()
		}
		voice := int32(voiceV)
		skipNow := ctx.Skip || ctx.Bypass || (ctx.ReadSkip && ctx.ReadEligible)
		done := skipNow
		if !done {
			hover, _ := h.Messages[m].pollButtons(ctx.PointerX, ctx.PointerY, false)
			if hover < 0 && ctx.GestureResult {
				done = true
			}
		}
		if !done && ctx.AutoAdvance {
			glyphs := uint32(0)
			if t := texts[wIdx]; t != nil {
				glyphs = uint32(len(t.Glyphs))
			}
			done = cvnsMsgAutoAdvanceReady(&h.ClickWaitElapsedMS, voice, glyphs, ctx)
		}
		if done {
			h.ClickWaitElapsedMS = 0
			h.Messages[m].setWaitCursor(false)
			return c.done(0xc00c)
		}
		h.Messages[m].setWaitCursor(true)
		return c.yield()
	case 0x611:
		msgV, err := c.arg(1)
		if err != nil {
			return false, err
		}
		voiceV, err := c.arg(2)
		if err != nil {
			return false, err
		}
		m, wIdx, err := h.requireMsgWinMut(msgV)
		if err != nil {
			return false, err
		}
		if h.Messages[m].Paused {
			return c.yield()
		}
		glyphs := uint32(0)
		if t := texts[wIdx]; t != nil {
			glyphs = uint32(len(t.Glyphs))
		}
		if cvnsMsgAutoAdvanceReady(&h.AutoWaitElapsedMS, int32(voiceV), glyphs, ctx) {
			h.AutoWaitElapsedMS = 0
			h.Messages[m].setWaitCursor(false)
			return c.done(0xc008)
		}
		h.Messages[m].setWaitCursor(true)
		return c.yield()
	default:
		return false, fmt.Errorf("unhandled CVNS message wait command")
	}
}

// ---------------- HSL 着色（0x535） ----------------

func cvnsMsgRGBToHSL(color uint32) (hue, sat, light float64) {
	r := float64((color>>16)&0xff) / 255
	g := float64((color>>8)&0xff) / 255
	b := float64(color&0xff) / 255
	maxV := math.Max(r, math.Max(g, b))
	minV := math.Min(r, math.Min(g, b))
	light = (maxV + minV) / 2
	if maxV == minV {
		return 0, 0, light
	}
	d := maxV - minV
	if light > 0.5 {
		sat = d / (2 - maxV - minV)
	} else {
		sat = d / (maxV + minV)
	}
	switch maxV {
	case r:
		hue = (g - b) / d
		if g < b {
			hue += 6
		}
	case g:
		hue = (b-r)/d + 2
	default:
		hue = (r-g)/d + 4
	}
	hue /= 6
	return hue, sat, light
}

func cvnsMsgHSLToRGB(hue, sat, light float64) uint32 {
	if sat == 0 {
		v := uint32(light*255 + 0.5)
		return v<<16 | v<<8 | v
	}
	var q float64
	if light < 0.5 {
		q = light * (1 + sat)
	} else {
		q = light + sat - light*sat
	}
	p := 2*light - q
	hueToChannel := func(t float64) float64 {
		if t < 0 {
			t += 1
		}
		if t > 1 {
			t -= 1
		}
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		default:
			return p
		}
	}
	r := uint32(hueToChannel(hue+1.0/3)*255 + 0.5)
	g := uint32(hueToChannel(hue)*255 + 0.5)
	b := uint32(hueToChannel(hue-1.0/3)*255 + 0.5)
	return r<<16 | g<<8 | b
}

// cvnsMsgApplyHSLTint 对应 scene/cvns.rs 的 apply_hsl_tint：
// 把每个像素的色相/饱和度/明度按 src→dst 的差值平移。
func cvnsMsgApplyHSLTint(layer *cvnsMsgImageLayer, src, dst uint32) {
	sh, ss, sl := cvnsMsgRGBToHSL(src)
	dh, ds, dl := cvnsMsgRGBToHSL(dst)
	hueDelta := dh - sh
	for i := 0; i+3 < len(layer.Pixels); i += 4 {
		r := uint32(layer.Pixels[i])
		g := uint32(layer.Pixels[i+1])
		b := uint32(layer.Pixels[i+2])
		h, sat, light := cvnsMsgRGBToHSL(r<<16 | g<<8 | b)
		h += hueDelta
		if h < 0 {
			h += 1
		}
		if h >= 1 {
			h -= 1
		}
		if ss > 0 {
			sat = sat * ds / ss
		}
		if sl > 0 {
			light = light * dl / sl
		} else {
			light += dl - sl
		}
		if sat < 0 {
			sat = 0
		}
		if sat > 1 {
			sat = 1
		}
		if light < 0 {
			light = 0
		}
		if light > 1 {
			light = 1
		}
		rgb := cvnsMsgHSLToRGB(h, sat, light)
		layer.Pixels[i] = byte(rgb >> 16)
		layer.Pixels[i+1] = byte(rgb >> 8)
		layer.Pixels[i+2] = byte(rgb)
	}
	layer.HslFrom = src
	layer.HslTo = dst
	layer.HasHSL = true
}

// cvnsMsgTextRuns 把可见消息窗口的文本转成宿主 TextRun。
func (h *cvnsMsgHost) cvnsMsgTextRuns(texts *[textObjects]*fontCellText) []core.TextRun {
	var runs []core.TextRun
	for _, msg := range h.Messages {
		if msg == nil || !msg.Visible {
			continue
		}
		winIdx := msg.WinSlot
		if winIdx >= 0 && winIdx < len(h.Windows) && h.Windows[winIdx] != nil && texts[winIdx] != nil {
			t := texts[winIdx]
			runs = append(runs, fontCellTextRuns(t, t.Position)...)
		}
	}
	return runs
}

// ---------------- 外部字形表（0x600/0x601） ----------------

// cvnsMsgGlyphMask 对应 GlyphMask：字形覆盖率位图（每像素一字节）。
type cvnsMsgGlyphMask struct {
	Coverage []byte
}

func newCvnsMsgGlyphMask(coverage []byte) *cvnsMsgGlyphMask {
	return &cvnsMsgGlyphMask{Coverage: coverage}
}

// cvnsMsgExternalGlyphSheet 对应 ExternalGlyphSheet（MSK0 字形表）。
type cvnsMsgExternalGlyphSheet struct {
	GlyphSize uint32
	Width     uint32
	Height    uint32
	Mask      []byte
}

// cvnsMsgExternalGlyphBank 对应 ExternalGlyphBank：按 SJIS 码和字号缓存切出的字形。
type cvnsMsgExternalGlyphBank struct {
	Sheets []cvnsMsgExternalGlyphSheet
	Glyphs map[uint16]map[uint32]*cvnsMsgGlyphMask
}

func (b *cvnsMsgExternalGlyphBank) addSheet(glyphSize, width, height uint32, mask []byte) {
	b.Sheets = append(b.Sheets, cvnsMsgExternalGlyphSheet{GlyphSize: glyphSize, Width: width, Height: height, Mask: mask})
}

// extractGlyph 对应 ExternalGlyphBank::extract_glyph：
// 先按字符码查一次（命中即返回），再按各表的字号切 tile。
func (b *cvnsMsgExternalGlyphBank) extractGlyph(tileIndex uint32, sjisCode uint16) {
	if _, ok := b.Glyphs[sjisCode]; ok {
		return
	}
	sizes := make(map[uint32]*cvnsMsgGlyphMask)
	for _, sheet := range b.Sheets {
		size := sheet.GlyphSize
		if size == 0 || sheet.Width < size || sheet.Height < size {
			continue
		}
		cols := sheet.Width / size
		if cols == 0 {
			continue
		}
		if tileIndex/cols >= sheet.Height/size {
			continue
		}
		if _, ok := sizes[size]; ok {
			continue
		}
		tx := (tileIndex % cols) * size
		ty := (tileIndex / cols) * size
		tile := make([]byte, 0, int(size*size))
		valid := true
		for y := uint32(0); y < size; y++ {
			row := (ty+y)*sheet.Width + tx
			if uint64(row)+uint64(size) > uint64(len(sheet.Mask)) {
				valid = false
				break
			}
			tile = append(tile, sheet.Mask[row:row+size]...)
		}
		if !valid {
			continue
		}
		sizes[size] = newCvnsMsgGlyphMask(tile)
	}
	if len(sizes) > 0 {
		if b.Glyphs == nil {
			b.Glyphs = make(map[uint16]map[uint32]*cvnsMsgGlyphMask)
		}
		b.Glyphs[sjisCode] = sizes
	}
}

func (b *cvnsMsgExternalGlyphBank) glyph(sjisCode uint16, glyphSize uint32) *cvnsMsgGlyphMask {
	sizes, ok := b.Glyphs[sjisCode]
	if !ok {
		return nil
	}
	return sizes[glyphSize]
}

// ---------------- 存档恢复 ----------------

// cvnsMsgRestoredMessage 对应 RestoredCvnsMessage。
type cvnsMsgRestoredMessage struct {
	WinSlot          int
	X, Y, W, H       int32
	Visible          bool
	Paused           bool
	WaitCursorMode   uint16
	WaitCursorOffset [2]int16
	AttachedFlags    [cvnsMsgLocalSprites]bool
	AttachedOffsets  [cvnsMsgLocalSprites][2]int16
	LocalImages      [cvnsMsgLocalImages]*cvnsMsgImageLayer
	LocalSprites     [cvnsMsgLocalSprites]*cvnsMsgSprite
	Buttons          [cvnsMsgInlineButtons]cvnsMsgButton
}

// cvnsMsgFromSaved 对应 CvnsMessage::from_saved：恢复后重建缓存对象。
func cvnsMsgFromSaved(saved cvnsMsgRestoredMessage) *cvnsMsgMessage {
	msg := &cvnsMsgMessage{
		WinSlot:          saved.WinSlot,
		X:                saved.X,
		Y:                saved.Y,
		W:                saved.W,
		H:                saved.H,
		Visible:          saved.Visible,
		Paused:           saved.Paused,
		WaitCursorMode:   saved.WaitCursorMode,
		WaitCursorOffset: saved.WaitCursorOffset,
		AttachedFlags:    saved.AttachedFlags,
		AttachedOffsets:  saved.AttachedOffsets,
		LocalImages:      saved.LocalImages,
		LocalSprites:     saved.LocalSprites,
		Buttons:          saved.Buttons,
	}
	msg.rebuildCachedObjects()
	return msg
}
