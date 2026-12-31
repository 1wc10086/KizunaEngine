// Package textops installs the ShiinaRio text-record machinery on top of the
// base shiinario runtime. It ports the parts of native/src/scripting/ScnVm.Text.cpp
// that the base machine stops short of: the 38 record model, the "_" control
// codes, ruby, line wrapping, kinsoku, alignment, record save/restore, the
// character wait clock and the 0083 timed reveal.
//
// Text records lay out glyphs and blend them into SCN surfaces or picture
// frames. The Flutter host presents those pixels and can also read the
// semantic runs. Surface -1 interprets control codes without drawing.
//
//// Call Register once, after runtime.NewMachine:
//
//	m, _ := runtime.NewMachine(cfg, host)
//	textops.Register(m)
//
// Register installs the text opcodes on the machine. Base handlers that were
// already present are replaced only where the base version cannot express the
// original behaviour:
//
//   - 0084 and 0083 previously emitted one run for the whole string without
//     parsing control codes, wrapping, ruby or record state. The replacements
//     run the real TextStep state machine.
//   - 0096 only set the task's record; the replacement also marks the record's
//     font dirty, as the executable's 0096 does.
//   - 0078/0079 previously returned the origin set by 0078; the originals
//     return the record's current pen (RX/RY), so 0079 now agrees with what was
//     drawn.
//   - 00A0 previously emitted the full text immediately. In the executable
//     00A0 only stores the text and a snapshot; 00A1 redraws it. The replacement
//     matches that split.
//
// Everything else is additive: 0064, 0065, 0066, 007A, 008C, 008D, 00A1,
// 00AA, 00AE, 00B4, 00B6 and 009C (the v2.50 picture glyph). Image glyphs
// cross the bridge via the same asset path as other engines' glyph images.
//
// Known gaps are deliberate and compatible with the semantic boundary:
// glyph pixels, GDI font handles/GetGlyphOutline, CPU BitBlt of a backing
// surface, layer compositing and the original per-frame InvalidateRect are
// left to the host. Translation files use UTF-8 directly for Flutter.
package textops
