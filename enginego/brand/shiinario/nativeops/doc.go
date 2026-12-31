// Package nativeops ports the engine's embedded native-routine subsystem
// (OpenShiina's ScnVm.Native.cpp, ScnVm.NativeKernels.cpp and
// ScnVm.NativeRoutines.cpp) to pure Go.
//
// # What an embedded routine is
//
// ShiinaRio SCN modules carry raw x86 code beside the script. A script calls
// it with "0276 label". ScnVm::RegisterNativeCall builds a ScnNativeArgs
// record — the addresses of the calling slot's b, a, s and f areas and of the
// stack top — and dispatches to a hand-written implementation found by the
// whole routine's signature. The reference's X86Routine walks the code from
// the entry, hashes the offset and bytes of every reachable instruction into
// an uppercase SHA-1, and uses that signature as the key. Routines that are
// not in the table stop the game ("needs the x86 interpreter").
//
// This package reproduces that dispatch exactly with vm.IdentifyRoutine and
// the machine's shared address space. The opcode handler is installed by
// Register only when Machine.HasHandler(0x0276) is already false, so it never
// replaces an existing handler; no other opcode is touched.
//
// # Interface
//
//	func Register(m *runtime.Machine)
//
//	func HandleUnregistered(m *runtime.Machine, task *vm.Task,
//	    instruction *vm.Instruction) (runtime.Status, error, bool)
//
//	func Close(m *runtime.Machine)
//
// Call Register after runtime.NewMachine, in the same process that runs the
// machine:
//
//	m, err := runtime.NewMachine(cfg, host)
//	// ...
//	nativeops.Register(m)
//
// Call Close when the machine is disposed (the session calls it from
// closeLocked). The package routine cache is keyed by machine and entry
// address, so Close deletes every key for that machine and nothing else; it
// does not unregister 0276, whose handler table is discarded with the machine.
//
// Register only needs the exported Machine API: Register, HasHandler, Value,
// Space, Read*/Write* (through the address-space methods), FillMemory,
// MoveMemory and the Task fields. It does not modify runtime, vm, session or
// any shared package, and it keeps no C++ or cgo code.
//
// When another package installed 0x0276 first (the session registers
// graphicsops before nativeops), Register correctly leaves that handler alone.
// Such a handler can delegate a target its own table does not recognise to
// HandleUnregistered. It evaluates instruction.Args[0], identifies the routine
// and, when nativeops owns the signature, runs it and returns handled true with
// the routine's status and error. When the signature is not nativeops's, it
// returns StatusOK, nil, false so the caller keeps its own handling. A target
// that cannot be evaluated or identified is reported as handled true with an
// error. HandleUnregistered does not depend on Register and shares the package
// routine cache (keyed by machine and entry address).
//
// A routine's first argument (instruction.Args[0]) is evaluated with
// Machine.Value and used as the entry address. The routine cache is keyed by
// that entry address, as ScnVm::RoutineAt is. The TaskSet's code region only
// grows (TaskSet.LoadModule advances CodeTop), so in normal operation an
// address is never reused for different code; there is no ForgetRoutines
// hook, but a cache entry can only become stale if a caller rewrites module
// code over the same address.
//
// # Exactness
//
// All addresses are uint32 and wrap through vm.Add32; engine integers are
// int32. Products, lane sums and rotations use fixed-width types so the
// signed/unsigned wrapping of the x86 code is preserved:
//
//   - move16, shift32 and rulealpha use uint16 lane products and sums, as the
//     MMX pmullw/paddw paths do;
//   - blend32 masks its 16-bit sum and shifts by 8, as VectorRows'
//     Blend32Plain does;
//   - xor streams rotate key+1 left by 3 and byte-swap it, all in uint32;
//   - checksum rotates a uint32 sum right by 3 (bits.RotateLeft32 with -3);
//   - Saturation uses the reference's signed int32 products and arithmetic
//     shifts, including its singleton correction of negative values.
//
// Signature identification is vm.IdentifyRoutine, whose X86Decoder mirrors
// the reference's instruction subset, and its signature is the same uppercase
// SHA-1 of instruction offsets and bytes.
//
// Memory is always read and written through Machine's AddressSpace Read and
// Write, which wrap at 4 GiB exactly as ScnVm::ReadBytes and
// ScnVm::WriteBytes do. The reference sometimes takes a raw writable Bytes
// view, which throws instead of wrapping for a range that crosses the top of
// the 4 GiB space; that difference is reachable only by an out-of-range
// routine argument, which a valid call does not produce.
//
// # Covered routines
//
// Every ScnVm.NativeRoutines.cpp registration is implemented as a scalar Go
// loop: ret, cpuid, all thumbnail/ThumbnailAt builds (including the framed
// and F-area variants), row/block/rowsApart copies, xor dwords, enlarge
// whole/3:2, 24-to-32 and BGR<->32 bit, first-byte samples/masks (mask22/24/
// 28/44/45, samples25/26, mask, mask 1920 and mask byte 0), clear frame, scale
// first bytes, copy/not/invert/xor32/sub32/add32 dwords, invert dwords, all
// xorstream builds (fixed counts, and the pattern form with an open count),
// text width (including the table and 0x24/0x22 variants), wcsindex (l and f),
// strindex, strrchr, strnicmp, fullwidth, escape copy, find mark, skip double
// bytes, space 8740, memcmp, montage upper/find, match records, rule wipe
// (both pixel counts), count 32x32, copy 856x482, unrelocate/blank S25,
// grey 400x300, mix two, sepia (both builds), grid24, red line, palette8 2x,
// copy32, bgr<->32, saturation (all three table layouts), swap, checksum and
// the 32x32 pixel counts.
//
// From ScnVm.NativeKernels.cpp the scalar kernels are covered: movie 3:2
// (EnlargeMovie), compare16, blend32, shift32 and rulealpha (both argument
// shapes). They run the same plain per-byte arithmetic the C++ plain loops
// use; those plain loops are the reference every SIMD path is checked
// against, so their bytes are the x86 bytes.
//
// Inputs the reference leaves to the x86 interpreter are handled scalarly:
// overlapping blocks run in forward sequential order (rows are read before
// written, as the C++ plain loops do) and oversized counts are chunked.
// Only genuine traps remain script errors (division by zero in thumbnail
// block size, rule wipe span and rule alpha range); the error names the
// routine, its module offset and its signature.
//
// # Not reproduced here
//
// The large fixed-point zoom/pan/blur kernels of ScnVm.NativeKernels.cpp
// (subpixel32, enlarge32, scale32, blur32, scale16, enlarge16, scale area)
// are NOT in this package: graphicsops registers them (see
// graphicsops/native.go) and is tried first for opcode 0276. Together the
// two packages cover every native signature; an unknown signature still
// returns the explicit unsupported-routine error.
//
// # Safety limits
//
// Two limits differ from an unbounded C++ loop for a corrupt input only:
//
//   - a native string scan stops after 16 MiB of characters (maxStringScan);
//     real strings are NUL-terminated long before that;
//   - one allocation/read is capped at 1 GiB (maxNativeBytes); every accepted
//     reference count is already below 0x10000000.
//
// Neither limit changes the result for a valid routine call.
package nativeops
