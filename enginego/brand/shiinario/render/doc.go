// Package render is a pure-Go port of the CPU-side picture, layer, sprite and
// effect pixel routines of ShiinaRio's scripting VM as documented by
// OpenShiina (native/src/scripting/ScnVm.*.cpp and
// native/src/platform/DibShapes.cpp).
//
// The port deliberately keeps the original pixel formats and arithmetic:
//
//   - Surfaces are top-down DIBs. Bytes per pixel are 3 (BGR) or 4 (BGRA).
//     Byte order is always blue, green, red, alpha; a Color's numeric layout
//     is 0x00BBGGRR, which is what the original fill helpers receive.
//   - The default row pitch is width*bytesPerPixel, as CreateSurface makes it.
//     Surfaces copied from another DIB may pass a larger stride.
//   - 24-bit fills write only the first three bytes. 32-bit fills write the
//     colour as the executable does (its fourth byte is normally zero).
//   - Picture frames keep their run stream (ScnVm.Sprites.cpp RunEnd /
//     ReadRunAt). Drawing walks the runs, so transparent runs, one-colour
//     runs, per-pixel ABGR runs and the block/table blend quirks are preserved
//     instead of being flattened into a decoded bitmap first.
//   - A frame's native four-byte memory order is A,B,G,R (the layer
//     pictures' alpha-first convention); Surface is B,G,R,A. Frame.Materialize
//     converts between them. Op_055B's FillPicture keeps its raw executable
//     byte writes on purpose.
//   - Alpha blending, add/tint/silhouette/mask modes, clipping, dirty
//     rectangles and the 1/16-pixel scalers reproduce the integer formulas of
//     the original, including the 16-bit wrapping of the MMX lanes where the
//     original leaves those results observable.
//
// Text is not rasterised here. Drawing text appends a TextRecord to the
// surface; the Flutter host draws it over the composed pixels. Records carry
// positions in the surface's coordinate system, the colour, font and clip.
//
// Scope and intentional omissions:
//
//   - Covered: ScnVm.Pictures, ScnVm.Sprites, ScnVm.Layers, ScnVm.Paint,
//     ScnVm.Scale32 (main Oreimo/Re:Rem path), ScnVm.Enlarge32,
//     ScnVm.Subpixel32, ScnVm.Effects, ScnVm.Draw, ScnVm.Surfaces,
//     ScnVm.Blur32, ScaleDivider.h, the scalar side of VectorRows' Over /
//     AlphaPixels, and DibShapes.cpp.
//   - Not covered: the game-specific Scale16, Enlarge16 and ScaleArea kernels
//     (this package exposes the shared area-average and nearest-neighbour
//     operations instead), ScnVm.Scale32Sse's SSE-only quirks, GPU/AVX2/NEON
//     vector paths, audio/video, cgo and any GPU backend. The two variant
//     quirks of Scale32 named lastAlways (Can Fes!) and carryShared
//     (Oshikake! Entremets) are documented but not reproduced; the normal
//     area-average result is produced.
//
// All buffers are caller-owned and reusable. The hot paths (run walking,
// sprite composition, row blending) take scratch slices where the original
// used per-thread buffers, so a frame loop can run without allocating.
package render
