// Package runtime is the executable half of the ShiinaRio SCN interpreter: it
// turns the read-only primitives in kizuna/enginego/brand/shiinario/vm into a
// running script machine.
//
// # Division of work
//
// The sibling vm package owns what can be decided from the script bytes alone:
// the flat 32-bit AddressSpace, per-version Layout tables (Opcodes), the typed
// Instruction decoder, and the fixed 1000-slot TaskSet/Task state. This package
// owns everything that needs a running game around the script:
//
//   - engine-version configuration (RIO.INI's "2.47" and the matching opcode
//     table, window size, colour depth, instruction budget),
//   - module loading from a Host's virtual file system into the code region,
//   - operand evaluation and storage (the engine's GetVar / SetVar / GetVarAdr),
//   - named variables and their per-slot scopes, the script heap, strings and
//     memory opcodes,
//   - the frame/round scheduler, per-task instruction budget, waits, input
//     polling and picture-presentation yields,
//   - branch, call, gosub and return-stack behaviour,
//   - the common core, system, input and text-yield opcode handlers, plus a
//     registry so opcode-family packages can add the rest,
//   - fault reporting that names the slot, script address, opcode and loaded
//     module offset.
//
// The package deliberately does not know about Flutter, Go archives, WARC
// decryption, image/video codecs or glyph rasterisation. A Host supplies game
// files, saves, input, the clock and optional presentation callbacks; media is
// described to the Host by virtual asset name (and optionally embedded bytes),
// so the session can materialise names through its archive layer for Flutter
// decoders. A graphics family package can draw into Framebuffer and call
// ShowFrame; this package only schedules the presentation.
//
// # Fixed-width semantics
//
// Every script address, stack word and engine integer is 32 bits. Address and
// integer arithmetic wraps; helpers in memory.go make that explicit rather than
// relying on Go int width. Module code, stack, named variables, engine arrays
// and the heap live at the same regions and use the same limits as ScnVm.h.
//
// # What is not here
//
// Graphics composition, sprites, effects, text layout/rasterisation, music and
// movie decoding, archive mounting/decryption and the embedded x86 routines
// remain outside this package. Unsupported opcodes are reported as a Fault with
// their address and opcode, never executed as a silent no-op. Unimplemented
// operand forms (for example assignment inside an expression) likewise fault
// with their address, so a family package can replace the handler.
//
// A Handler registered later replaces an earlier one with the same opcode and
// version range, matching the C++ constructor's registration order. The built-in
// handler set is registered first and is intentionally conservative: additional
// packages can override individual opcodes without forking this machine.
package runtime
