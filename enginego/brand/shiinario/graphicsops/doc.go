// Package graphicsops adds the CPU-side graphics opcode families that the
// base shiinario runtime intentionally leaves to family packages.
//
// It ports the script-visible parts of OpenShiina's ScnVm.Effects.cpp,
// ScnVm.Draw.cpp, ScnVm.Gdi.cpp (the GDI calls that reach DibShapes.cpp), and
// the embedded x86 kernel entry point ScnVm.Native.cpp for the picture kernels
// in ScnVm.Scale16.cpp, ScnVm.Scale32.cpp, ScnVm.ScaleArea.cpp,
// ScnVm.Enlarge16.cpp, ScnVm.Enlarge32.cpp, ScnVm.Subpixel32.cpp and
// ScnVm.Blur32.cpp.
//
// What is registered
//
// Register inspects runtime.Machine.HasHandler first and installs only
// opcodes that are missing, so the package composes with the base runtime and
// with a session that may already have supplied another family:
//
//   - 04D8 FillRect, 04FB/04FC AddSubtract, 055F PictureToPicture,
//   - 0564 Mosaic, 0566 Wave, 056C Ripple, 0574 RotateZoom,
//   - 04E8/04E7 renderer selection and query,
//   - 04EE/04F0/04EF/04F1 window rectangle and scale queries,
//   - 006F the fixed-pitch Japanese face-name block (32-byte slots, an
//     empty one last),
//   - 01A4 DLL calls: ScnVm.Gdi.cpp's whole DllCall dispatch — the GDI
//     subset above (DibShapes.cpp), the kernel32 memory/version helpers,
//     the user32 window answers, RIOSUB's colour changes (render.Rio* on
//     staged pixels) and dialog, the HID/Steam function-name shims and
//     the exe-resource walk; kernel32!CreateDirectoryA is delegated to
//     fileops so the shared save-folder state survives other DLL calls,
//   - 0276 embedded native routine calls for the CPU picture kernels named
//     above, with misses delegated to nativeops for its general scalar routines.
//
// Pixel formats and clipping
//
// Surfaces keep the engine's byte order: 3 bytes per pixel are B, G, R and
// 4 bytes are B, G, R, A. Effect colours are the scripts' 0x00BBGGRR word;
// render.FillSurface writes the corresponding bytes. Rectangles follow
// FUN_00417790: destination first, then the source rectangle follows the
// clipped left/top edges. Helpers mark the destination rectangle in the
// returned render.Surface.Dirty region before the pixels are written back.
//
// Work buffers
//
// One Register call creates one state object. It owns reusable scale, enlarge,
// subpixel, blur, ripple and GDI tables, so a steady frame loop does not
// allocate them again. The state is tied to a single Machine and is not safe
// for concurrent use; the runtime's scheduler calls handlers serially.
//
// Intentional limitations
//
//   - The embedded kernels are matched by their whole-routine SHA-1 signature
//     (vm.IdentifyRoutine), as OpenShiina does. Their concurrency, SSE/MMX
//     vector paths and GPU paths are not reproduced; the scalar Go paths give
//     the same arithmetic where the render package implements them.
//
//   - Scale32/Enlarge32/Subpixel32/Blur32 are staged through render.Surface
//     views of the script rectangles. Overlapping source and destination
//     memory therefore sees a snapshot of the source rather than the
//     row-by-row in-place reads of the x86 code. Scale32's Can Fes! and
//     Entremets table quirks are likewise not reproduced.
//
//   - 01A4 follows the native dispatch order and error path: a call the
//     native chain does not answer (BitBlt and friends are not in it) is a
//     script error. Answers that need state the runtime does not export
//     degrade to the native's "none": VirtualAlloc blocks are tracked here
//     (HeapFree/VirtualQuery/IsBlock see only those), there is no font
//     backend or exe-name export for AddFontMemResourceEx,
//     GetModuleFileNameA and FindResourceA, and GetClientRect reports the
//     configured screen size. A few kernel32 conveniences the native chain
//     lacks (GetTickCount, Sleep, the lstr* helpers, fake GetProcAddress
//     results for handles handed out here) are answered as extensions.
//
//   - 0276 tries the graphics kernels above, then delegates to nativeops. The 49
//     vector zoom/blur kernels not implemented by either package still report an
//     explicit script error.
//
// No cgo, SIMD, GPU backend or host UI is used.
package graphicsops
