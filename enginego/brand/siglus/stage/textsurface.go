// SPDX-License-Identifier: MPL-2.0

package stage

import "math"

// TextSurface is one script string object (kind=3) flattened
// for the session text renderer (the stage owns the object state; the
// session owns fonts, the color table and layout).
//
// Field semantics (session contract):
//   - Text holds o.text with inline #C/#S/#X/#Y/#D commands intact.
//   - X,Y is the composed origin of the text block.
//   - Size is the object moji size.
//   - Color/ShadowColor/Outline/StrokeColor: RAW color-table indices
//     (uint32 of the stored int32; -1 reads as 0xFFFFFFFF). They are
//     indices into the session color table, NOT packed ARGB: Rust
//     resolves them with table_color_or_default (moji -1→white,
//     shadow/fuchi -1→black). Outline and StrokeColor both carry the
//     fuchi index (strParam[6]).
//   - StrokeWidth: 1 when the fuchi flag is on (shadow mode 2/3), else
//     0. The original fuchi texture is a 1px outline pass.
//   - ShadowX/ShadowY: Rust shadow_offset_for_style(size, mode) (a
//     single scalar offset applied to both axes); 0 when shadow is off.
//   - Width: wrap width in pixels = mojiCnt*size (0 = unlimited).
//   - Align: 0 = left (no source in the stage object).
//   - Bold: false (bold is a global font state owned by the session).
//   - Rotation: rotateZ in degrees (object units are tenths).
//   - Alpha/HasAlpha: transparency product /255; HasAlpha is true only
//     when alpha != 1 (no-op fast path for the session).
//   - Vertical: false (string objects carry no vertical flag in the
//     stage; MWND writing mode lives in the session).
//   - Kind: object kind, 3.
type TextSurface struct {
	Text        string
	X, Y        int32
	Size        int32
	Color       uint32
	Outline     uint32
	ShadowColor uint32
	StrokeColor uint32
	StrokeWidth int32
	ShadowX     int32
	ShadowY     int32
	Width       int32
	Align       uint32
	Bold        bool
	Rotation    float64
	Alpha       float32
	HasAlpha    bool
	Vertical    bool
	Kind        int
	Params      [8]int32
	affine      affine
}

// ProjectGlyph applies the same parent transforms as the object's sprite
// tree. The session keeps ownership of glyph layout and font settings.
func (s TextSurface) ProjectGlyph(x, y float64) (screenX, screenY, scale float64) {
	a := s.affine
	return a.ax*x + a.bx*y + a.tx, a.ay*x + a.by*y + a.ty, math.Hypot(a.bx, a.by)
}

// TextNode refers either to a stage string object or to the dialogue in a
// message window. Layering belongs to the shared stage render tree; message
// contents remain owned by the session.
//
// Sorter is the draw sorter the node occupies in the flattened render tree
// (Rust RenderSprite::sorter_*): MWND window text sits at
// (window.Order, window.Layer+MOJI_LAYER_REP), BTNSEL text at
// ChildSorter(BtnselBaseSorter(), obj.Order, obj.Layer). WipeSorter is the
// top-level sorter WIPE partitions on (Rust set_stage_metadata): the whole
// MWND/BTNSEL/OBJECT subtree shares one wipe sorter.
type TextNode struct {
	Surface     TextSurface
	Excall      bool
	Window      bool
	StageIndex  int32
	WindowIndex int32
	Sorter      Sorter
	WipeSorter  Sorter

	// owner is the stage object this text belongs to (the message window's
	// waku object for window text). It lets CollectTextNodes attach the DFS
	// ordinal recorded for that object group in the front sprite flatten.
	owner *object
	// Seq is the first sprite index of Owner's group in that flatten
	// (-1 when no projection has run yet); SeqBefore is true when the group
	// drew no sprite, so the text must go before the op at Seq.
	Seq       int32
	SeqBefore bool
}

type textNodeCollector struct {
	excall  bool
	byNode  map[int32]TextNode
	ordered []TextNode
}

// CollectTextNodes uses the front render tree for both forms, so the UI
// receives the same top-level and CHILD order as regular stage renderables.
func (r *Runtime) CollectTextNodes(excall *Runtime) []TextNode {
	if r == nil {
		return nil
	}
	collector := textNodeCollector{byNode: make(map[int32]TextNode)}
	tree := stageRenderTree{text: &collector}
	r.collectStageNodes(&tree, front, 0, buttonHitContext{})
	if excall != nil {
		collector.excall = true
		excall.collectStageNodes(&tree, front, r.ExcallOrder(), buttonHitContext{})
	}
	tree.flatten(nil)
	// Attach the DFS ordinal recorded for each owner object by the last front
	// sprite flatten. Nodes without an owner (or before the first projection)
	// keep Seq=-1 and the host falls back to numeric-sorter merging.
	for i := range collector.ordered {
		node := &collector.ordered[i]
		node.Seq = 0 // 0 = no sequence (wire default)
		if node.owner == nil {
			continue
		}
		seq, ok := r.textOrdinal[node.owner]
		if !ok {
			continue
		}
		// The sprite stream is 1-based; the group ordinal is its 0-based
		// first index, so +1 puts text on exactly the same key as its ops.
		node.Seq = seq + 1
		node.SeqBefore = !r.textOrdinalDrawn[node.owner]
	}
	return collector.ordered
}

// TextSurfaces collects front-stage string objects in the shared render order.
func (r *Runtime) TextSurfaces() []TextSurface {
	var out []TextSurface
	for _, node := range r.CollectTextNodes(nil) {
		if !node.Window {
			out = append(out, node.Surface)
		}
	}
	return out
}

func textSurfaceOf(o *object, aff affine, alpha int32) TextSurface {
	s := TextSurface{
		X:        int32(math.Round(aff.tx)),
		Y:        int32(math.Round(aff.ty)),
		Rotation: math.Atan2(aff.ay, aff.ax) * 180 / math.Pi,
		Alpha:    float32(alpha) / 255,
		HasAlpha: alpha != 255,
		Kind:     int(o.kind),
		affine:   aff,
	}
	copy(s.Params[:], o.strParam[:])
	s.Text = o.text
	s.Size = o.strParam[0]
	s.Color = uint32(o.strParam[4])
	s.ShadowColor = uint32(o.strParam[5])
	s.Outline = uint32(o.strParam[6])
	s.StrokeColor = s.Outline
	mode := int(o.strParam[7])
	shadow, fuchi := shadowModeFlags(mode)
	if fuchi {
		s.StrokeWidth = 1
	}
	if shadow {
		off := shadowOffsetForSurface(s.Size, mode)
		s.ShadowX, s.ShadowY = off, off
	}
	if cnt := o.strParam[3]; cnt > 0 && s.Size > 0 {
		s.Width = cnt * s.Size
	}
	return s
}

// shadowModeFlags is Rust font_shadow_mode_flags (mode clamped 0..3:
// 0 none, 1 shadow, 2 fuchi, 3 both; -1 auto clamps to none here — the
// session's effective mode overrides when strParam[7] < 0).
func shadowModeFlags(mode int) (shadow, fuchi bool) {
	switch min(max(mode, 0), 3) {
	case 1:
		return true, false
	case 2:
		return false, true
	case 3:
		return true, true
	}
	return false, false
}

// shadowOffsetForSurface is Rust shadow_offset_for_style (scalar offset
// applied to both axes by the text renderer).
func shadowOffsetForSurface(size int32, mode int) int32 {
	if size < 0 {
		size = 0
	}
	t := float64(size) / 32
	if t > 1 {
		t = 1
	}
	if min(max(mode, 0), 3) == 3 {
		return int32(math.Round(0.5 + (1.5-0.5)*t - 1.0))
	}
	v := int32(math.Round(0.5 + (2.0-0.5)*t))
	if v < 1 {
		v = 1
	}
	return v
}
