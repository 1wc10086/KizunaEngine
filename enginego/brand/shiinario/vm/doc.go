// Package vm is the pure-Go foundation of the ShiinaRio SCN interpreter: the
// scripts' flat 32-bit memory, the engine's per-version opcode layouts, typed
// instruction decoding, task/slot state, and the x86 routine walk used to
// identify embedded native routines.
//
// # What this package is
//
// The types here mirror the foundational layer of OpenShiina
// native/src/scripting (ScnAddressSpace, ScnOpcodes, ScnTypes, parts of ScnVm's
// decoder, X86Decoder and X86Routine). Nothing executes an opcode: there are no
// opcode handlers, no scheduler loop, no graphics/audio/host integration and no
// script-expression calculator. A session layer is expected to own those and
// to drive the exported primitives here.
//
// # Ported
//
//   - 32-bit SCN address space with 1 MiB commit parts, lazy []byte storage and
//     the 64 KiB guard above 4 GiB. Reads, writes, wrapping, commit and discard
//     follow ScnAddressSpace; only raw contiguous views differ, as noted under
//     memory invariants.
//   - Opcode operand layouts for engine versions 2.02 through 2.50, parsed from
//     the ScnOps tables embedded by brand/shiinario/data, including the table
//     selection in ScnOpcodes::TableName and the global/versioned operand
//     overrides (SPRITE234, GLYPH250, counted operands, switch tables, case
//     tables, variadic operand lists).
//   - Typed operand, instruction and task/slot models, plus read-only
//     instruction decoding from an address space.
//   - 32-bit x86 instruction length/flow decoding and reachable-code walk with
//     the SHA-1 routine signature used by OpenShiina.
//
// # Not ported
//
//   - Operand evaluation/storage (ScnVm::Value, AddressOf, Store), the script
//     expression calculator, and named-variable address resolution.
//   - Any opcode handler, execution budget, frame/round scheduler, host ABI,
//     module file lookup or asset/engine subsystem.
//   - The x86 interpreter, MMX/SSE operation semantics, or execution of native
//     routines. Only identification (walk + signature) is present.
//   - Save/load, archives, text rendering and version-specific behavioural
//     differences outside the opcode layout tables.
//
// # Memory invariants
//
// Addresses are uint32; the addressable range is [0, 1<<32). Arithmetic on
// addresses is 32-bit and wraps (Add32/Sub32). A small read at the very top may
// enter the 64 KiB guard owned by the address space; a read/write whose length
// crosses the top wraps to address 0 exactly as ScnVm::ReadBytes and
// ScnVm::WriteBytes do.
//
// Storage is sparse: each 1 MiB part is a separately allocated []byte, created
// on first use. Part `p` covers [p<<20, (p+1)<<20). Reading or writing an
// uncommitted part first commits it (zero-filled), matching the C++ At/Block
// behaviour. Discard releases whole interior parts and zeroes the edges; a
// released part reads as zero again when reached.
//
// Unlike ScnAddressSpace's single reserved 4 GiB block, separate Go allocations
// cannot be aliased as one contiguous region. Block therefore returns a
// writable []byte only for a range inside one part and reports ErrPartBoundary
// for a range that spans parts; Window returns a copy of the guard-inclusive
// 16-byte access. Read and Write copy across parts (and across the top) and
// preserve the engine's wrapping behaviour. Callers that need contiguous
// storage across parts must use Read/Write rather than a raw pointer.
//
// # Malformed input
//
// Every decode and memory operation that can fail returns an error; no input
// may cause an out-of-bounds slice access or an unbounded scan. Text and
// operand-list scans are capped (DecoderOptions), x86 decoding stops at 15
// bytes per instruction, and routine walks stop at MaxRoutineInstructions.
package vm
