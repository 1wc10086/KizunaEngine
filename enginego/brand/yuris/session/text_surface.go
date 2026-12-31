package session

// injectTextWindow pushes TEXT[ID]'s live surface size into the VM before every
// tick, mirroring the reference engine's ordering (engine.rs `tick_inner`):
//  1. the reveal typed inside `tick_at` reads the layer rectangle
//     (official `FUN_00404914` reads `*(L+0x34)+0x78/+0x7c`);
//  2. the layer may have been rebuilt/resized by the previous tick's graphics
//     commands, so the size latched by `TEXT[ID]` once is stale.
//
// With a missing layer the reference injects `None`, which stops layout for
// this frame without clearing the latched identifier. Go's zero size clears
// `hasWindow`; the next successful `TEXT[ID]` re-arms it.
func (s *Session) injectTextWindow() {
	if s.vm == nil || s.gfx == nil {
		return
	}
	text := s.vm.Text()
	if text == nil {
		return
	}
	w, h := textWindowFor(text.LayerID, s.gfx.TextLayerSurface)
	s.vm.SetTextWindow(w, h)
}

// textWindowFor applies the reference's size-or-none rule: no target layer (or
// a layer the graphics state cannot resolve) loses the window, which makes the
// next reveal a no-op. Keeping this separate from the tick loop lets the
// semantics be tested without constructing a full VM.
func textWindowFor(id []byte, lookup func([]byte) (int64, int64, bool)) (int64, int64) {
	if len(id) == 0 || lookup == nil {
		return 0, 0
	}
	w, h, ok := lookup(id)
	if !ok || w <= 0 || h <= 0 {
		return 0, 0
	}
	return w, h
}

// syncTextSurface consumes the VM's reveal delta after the logical tick.
// Finishing a line or issuing TEXT[CLEAR] only drops the pending input; the
// pixels remain until a page clear or a graphics command overwrites the layer.
func (s *Session) syncTextSurface() {
	text := s.vm.Text()
	if text == nil || text.OutputMode() != 1 {
		s.gfx.ClearTextPending()
		return
	}
	frame := text.GraphicsFrame(s.textSteps, s.textPage)
	s.textSteps, s.textPage = frame.FirstStep+len(frame.Steps), frame.PageClearSeq
	if len(frame.Steps) != 0 {
		s.gfx.ApplyTextFrame(&frame)
	}
}
