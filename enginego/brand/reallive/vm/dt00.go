// DT00: the native-function runtime of Tomoyo After's dt00.dll ("Dungeons
// & Takafumi", the dungeon RPG), ported from siglus_rs (MPL-2.0)
// crates/reallive/src/dt00/mod.rs and rt.rs.
//
// The DLL is plain integer C++ (no floating point), so every ported function
// keeps C's integer semantics exactly: wrapping arithmetic and the sign and
// width of every value. Memory is one flat, byte-addressed image: the DLL's
// .text/.rdata/.data (read from the game's own dt00.dll, so no game data
// lives here), a stack for locals whose address is taken, RealLive's
// interface structure and the integer banks it points at.
//
// This file is the runtime only: memory access, the calling convention and
// the dispatch registry. The per-function ports live in sibling files as
// methods on *DTRuntime (DT01c50 for f_10001c50) and register themselves in
// DTNativeMethods from init(); see DTRegisterMethod.

package vm

import (
	"encoding/binary"
	"fmt"
	"os"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// ---- image layout -----------------------------------------------------------

const (
	// DTImageStart is the first mapped byte. .text is mapped too because
	// switch tables live in it.
	DTImageStart uint32 = 0x1000_1000
	// DTImageEnd is the end of the mapped image (.data with its BSS).
	DTImageEnd uint32 = 0x1008_7000
	// DTRdata is where .rdata starts (the import table before it is not
	// mapped).
	DTRdata uint32 = 0x1002_70F0
	// DTStackLow and DTStackTop bound the frames of functions with
	// address-taken locals (the stack grows down).
	DTStackLow uint32 = 0x1009_0000
	DTStackTop uint32 = 0x100B_0000
	// DTIface is RealLive's RealLiveState.
	DTIface uint32 = 0x100B_0000
	// DTBanks is intA; DTBankStride apart follow intB..intF, intG, intZ.
	// The DLL addresses them through the pointers RealLiveState holds, so
	// keeping that layout is what makes the ported code see the same banks
	// as the bytecode VM.
	DTBanks      uint32 = 0x100C_0000
	DTBankStride uint32 = 0x2000
	// DTBankCount is intA-intF, intG, intZ.
	DTBankCount = 8
	// DTBankLen is the number of 32-bit words per bank.
	DTBankLen = 2000
	// DTMemoryEnd is one past the last mapped byte.
	DTMemoryEnd uint32 = DTBanks + DTBankCount*DTBankStride
)

// ---- runtime ----------------------------------------------------------------

// DTRuntime is the memory and register state of one dt00.dll instance.
type DTRuntime struct {
	mem      []byte
	sp       uint32
	holdrand uint32 // MSVC rand() state

	// Log receives diagnostics; nil discards them.
	Log func(format string, args ...any)
	// reported records native entry points already reported as unported,
	// so an incremental port logs each missing function once instead of on
	// every call.
	reported map[uint32]bool
}

// DTNew allocates an empty runtime with a fresh rand() state. The image is
// zeroed, which is enough for unit tests of single ported functions.
func DTNew(seed uint32) *DTRuntime {
	return &DTRuntime{
		mem:      make([]byte, DTMemoryEnd-DTImageStart),
		sp:       DTStackTop,
		holdrand: seed,
	}
}

// DTLoad is reallive_dll_func_load: it maps the DLL's sections and
// initializes RealLiveState. seed is the initial MSVC rand() state.
func DTLoad(dll []byte, seed uint32) (*DTRuntime, error) {
	d := DTNew(seed)
	sections, err := DTPESections(dll)
	if err != nil {
		return nil, err
	}
	found := make(map[string]bool, 3)
	for _, section := range sections {
		switch section.Name {
		case ".text", ".rdata", ".data":
		default:
			continue
		}
		end := uint64(section.Address) + uint64(len(section.Data))
		if section.Address < DTImageStart || end > uint64(DTImageEnd) {
			return nil, fmt.Errorf("DT00: section %s at %#x outside the expected image", section.Name, section.Address)
		}
		at := int(section.Address - DTImageStart)
		copy(d.mem[at:], section.Data)
		found[section.Name] = true
	}
	for _, name := range []string{".text", ".rdata", ".data"} {
		if !found[name] {
			return nil, fmt.Errorf("DT00: the DLL has no %s section", name)
		}
	}
	// RealLiveState: cbSize, hMainWindow, intA..intF, intG, intZ.
	d.DTWrite32(DTIface, 0x100)
	for bank := uint32(0); bank < DTBankCount; bank++ {
		d.DTWrite32(DTIface+8+4*bank, DTBanks+bank*DTBankStride)
	}
	d.DTConstruct(DTIface)
	return d, nil
}

// DTConstruct is the body of reallive_dll_func_load (0x100012A0), with the
// object each call runs on taken from the disassembly.
func (d *DTRuntime) DTConstruct(iface uint32) {
	const root uint32 = 0x1008_59EC
	d.DTInvoke(0x10002330, DTContext{This: root})
	d.DTInvoke(0x10001c70, DTContext{This: root, A2: int32(iface)})
	d.DTInvoke(0x10002330, DTContext{This: 0x1008_59E4})
	d.DTInvoke(0x10001c70, DTContext{This: 0x1008_59E4, A2: int32(root)})
	d.DTInvoke(0x10002330, DTContext{This: 0x1008_59C8})
	d.DTInvoke(0x10002350, DTContext{This: 0x1008_59C8, A2: int32(root)})
	d.DTInvoke(0x100048b0, DTContext{This: 0x1008_2160})
	d.DTInvoke(0x100048e0, DTContext{This: 0x1008_2160, A2: int32(root)})
	d.DTInvoke(0x10006120, DTContext{This: 0x1008_2160, A2: int32(0x1008_59C8)})
	d.DTInvoke(0x100048f0, DTContext{This: 0x1008_2160, A2: int32(0x1008_2150)})
	d.DTInvoke(0x100048b0, DTContext{This: 0x1008_2150})
	d.DTInvoke(0x10001c70, DTContext{This: 0x1008_2150, A2: int32(root)})
	d.DTInvoke(0x10006120, DTContext{This: 0x1008_2150, A2: int32(0x1008_59C8)})
	d.DTInvoke(0x100048f0, DTContext{This: 0x1008_2150, A2: int32(0x1008_2160)})
	d.DTInvoke(0x10002330, DTContext{This: 0x1008_59D8})
	d.DTInvoke(0x10005b80, DTContext{This: 0x1008_59D8, A2: int32(root)})
	d.DTInvoke(0x10002330, DTContext{This: 0x1008_59E8})
	d.DTInvoke(0x10001c70, DTContext{This: 0x1008_59E8, A2: int32(root)})
	d.DTInvoke(0x10001e80, DTContext{This: 0x1008_59C0})
	d.DTInvoke(0x10001c70, DTContext{This: 0x1008_59C0, A2: int32(root)})
	d.DTInvoke(0x10006120, DTContext{This: 0x1008_59C0, A2: int32(0x1008_2060)})
	d.DTInvoke(0x10002330, DTContext{This: 0x1008_59B8})
	d.DTInvoke(0x10001c70, DTContext{This: 0x1008_59B8, A2: int32(root)})
	d.DTInvoke(0x100048b0, DTContext{This: 0x1008_2060})
	d.DTInvoke(0x10006110, DTContext{This: 0x1008_2060, A2: int32(root)})
	d.DTInvoke(0x10006120, DTContext{This: 0x1008_2060, A2: int32(0x1008_59C8)})
	d.DTInvoke(0x100048f0, DTContext{This: 0x1008_2060, A2: int32(0x1008_2160)})
}

// ---- dispatch -----------------------------------------------------------------

// DTContext is one invocation of a native dt00 function: the object the DLL
// passed as `this` plus the integer arguments a2..a9.
//
// reallive_dll_func_call itself only supplies a2..a5, but the native
// functions call each other directly with more: f_1001bca0 takes this plus
// a2..a9 (ten words), the widest signature in the translation, and the Rust
// dispatcher call_by_address forwards up to a(8) for exactly that reason.
// Six fields (this..A5) would silently drop arguments, so the context carries
// all nine; call sites that do not use the extras leave them zero.
// The ported methods take only the fields they use, mirroring the Rust
// signatures (DT02380(this, a2, a3) and so on).
type DTContext struct {
	This                           uint32
	A2, A3, A4, A5, A6, A7, A8, A9 int32
}

// DTMethod is one ported native function.
type DTMethod func(d *DTRuntime, c DTContext)

// DTNativeMethods is the extension point for the per-function ports: it maps
// a dt00.dll entry address (the f_xxxxxxxx names of the decompilation) to
// the Go method that ports it. Later files install their ports from init():
//
//	func init() {
//	    DTRegisterMethod(0x10002380, func(d *DTRuntime, c DTContext) {
//	        d.DT02380(c.This, c.A2, c.A3)
//	    })
//	}
//
// init() runs after every package-level variable is initialized and before
// any runtime exists, so the map is effectively immutable once the program
// starts; DTCall and DTConstruct only read it.
var DTNativeMethods = map[uint32]DTMethod{}

// DTRegisterMethod installs one ported function. Registering the same entry
// address twice is a porting bug and panics at startup.
func DTRegisterMethod(address uint32, method DTMethod) {
	if _, exists := DTNativeMethods[address]; exists {
		panic(fmt.Sprintf("dt00: native function %#08x registered twice", address))
	}
	DTNativeMethods[address] = method
}

// DTCallTarget is one row of reallive_dll_func_call's dispatch table: the
// native entry point and the object the DLL passes it as `this`.
type DTCallTarget struct {
	Address uint32
	This    uint32
}

// DTCallTable is reallive_dll_func_call's switch, as data. Function ids that
// are absent are no-ops in the DLL as well.
var DTCallTable = map[int32]DTCallTarget{
	// 0x100859C8: the scenario/script object.
	20: {Address: 0x10002380, This: 0x100859C8},
	21: {Address: 0x100027d0, This: 0x100859C8},
	22: {Address: 0x10002970, This: 0x100859C8},
	23: {Address: 0x10002b10, This: 0x100859C8},
	24: {Address: 0x10002cc0, This: 0x100859C8},
	25: {Address: 0x10002d20, This: 0x100859C8},
	26: {Address: 0x10003180, This: 0x100859C8},
	27: {Address: 0x10003340, This: 0x100859C8},
	// 0x10082160: the sound object.
	30: {Address: 0x10004960, This: 0x10082160},
	31: {Address: 0x100049d0, This: 0x10082160},
	32: {Address: 0x10004a10, This: 0x10082160},
	33: {Address: 0x10004aa0, This: 0x10082160},
	34: {Address: 0x10004b50, This: 0x10082160},
	35: {Address: 0x100053d0, This: 0x10082160},
	36: {Address: 0x100055a0, This: 0x10082160},
	37: {Address: 0x100055f0, This: 0x10082160},
	38: {Address: 0x10005650, This: 0x10082160},
	39: {Address: 0x10005690, This: 0x10082160},
	40: {Address: 0x100057e0, This: 0x10082160},
	41: {Address: 0x100059d0, This: 0x10082160},
	42: {Address: 0x10005b10, This: 0x10082160},
	// 0x10082150: the graphics object.
	50: {Address: 0x100035a0, This: 0x10082150},
	51: {Address: 0x100035f0, This: 0x10082150},
	52: {Address: 0x10003720, This: 0x10082150},
	53: {Address: 0x10003aa0, This: 0x10082150},
	54: {Address: 0x10003b60, This: 0x10082150},
	55: {Address: 0x10003c50, This: 0x10082150},
	56: {Address: 0x10003ca0, This: 0x10082150},
	57: {Address: 0x10003cf0, This: 0x10082150},
	58: {Address: 0x10003f60, This: 0x10082150},
	// 0x100859D8: the message/text object.
	100: {Address: 0x10005bb0, This: 0x100859D8},
	// 0x100859E8: the save/load object.
	110: {Address: 0x10001c80, This: 0x100859E8},
	111: {Address: 0x10001d00, This: 0x100859E8},
	112: {Address: 0x10001d80, This: 0x100859E8},
	113: {Address: 0x10001dc0, This: 0x100859E8},
	114: {Address: 0x10001e10, This: 0x100859E8},
	// 0x100859C0: the menu object.
	120: {Address: 0x10001eb0, This: 0x100859C0},
	121: {Address: 0x10001f00, This: 0x100859C0},
	122: {Address: 0x10002060, This: 0x100859C0},
	123: {Address: 0x10002120, This: 0x100859C0},
	124: {Address: 0x100021c0, This: 0x100859C0},
	125: {Address: 0x10002210, This: 0x100859C0},
	// 0x100859B8: the timer object.
	130: {Address: 0x10005da0, This: 0x100859B8},
	131: {Address: 0x10006080, This: 0x100859B8},
	// The game object (0x10082060), addressed directly.
	132: {Address: 0x100077a0, This: 0x10082060},
	// The game object: the main loop and its subsystems.
	200: {Address: 0x100163e0, This: 0x10082060},
	201: {Address: 0x1000a480, This: 0x10082060},
	202: {Address: 0x1000a5f0, This: 0x10082060},
	203: {Address: 0x1000c1c0, This: 0x10082060},
	204: {Address: 0x1000c530, This: 0x10082060},
	205: {Address: 0x1000c5b0, This: 0x10082060},
	206: {Address: 0x1000cf80, This: 0x10082060},
	207: {Address: 0x1000dee0, This: 0x10082060},
	208: {Address: 0x10013c40, This: 0x10082060},
	209: {Address: 0x10013f70, This: 0x10082060},
	210: {Address: 0x100145a0, This: 0x10082060},
	220: {Address: 0x100163e0, This: 0x10082060},
	221: {Address: 0x10014970, This: 0x10082060},
	222: {Address: 0x10014a20, This: 0x10082060},
	223: {Address: 0x10016130, This: 0x10082060},
	224: {Address: 0x100163e0, This: 0x10082060},
	225: {Address: 0x100163e0, This: 0x10082060},
	226: {Address: 0x100163e0, This: 0x10082060},
	227: {Address: 0x100163e0, This: 0x10082060},
	228: {Address: 0x10016400, This: 0x10082060},
	229: {Address: 0x100164b0, This: 0x10082060},
	230: {Address: 0x100163e0, This: 0x10082060},
}

// DTInvoke runs the port registered for a native entry address. It reports
// false when no port has registered the function yet, which lets an
// incremental port keep loading the DLL.
func (d *DTRuntime) DTInvoke(address uint32, context DTContext) bool {
	if method, ok := DTNativeMethods[address]; ok {
		method(d, context)
		return true
	}
	if !d.reported[address] {
		if d.reported == nil {
			d.reported = make(map[uint32]bool)
		}
		d.reported[address] = true
		if d.Log != nil {
			d.Log("dt00: native function %#08x is not ported yet", address)
		}
	}
	return false
}

// DTCall is reallive_dll_func_call. It returns 1, as the DLL does.
func (d *DTRuntime) DTCall(function int32, a2, a3, a4, a5 int32) int32 {
	if target, ok := DTCallTable[function]; ok {
		d.DTInvoke(target.Address, DTContext{This: target.This, A2: a2, A3: a3, A4: a4, A5: a5})
	}
	return 1
}

// ---- RealLive memory ------------------------------------------------------------

// DTBankAddress is the base of an integer bank: 0-5 = intA-intF, 6 = intG,
// 7 = intZ.
func (d *DTRuntime) DTBankAddress(bank int) (uint32, bool) {
	if bank < 0 || bank >= DTBankCount {
		return 0, false
	}
	return DTBanks + uint32(bank)*DTBankStride, true
}

// DTWriteBank copies an integer bank in before a call. Values past the bank's
// DTBankLen words are dropped, and an out-of-range bank writes nothing: the
// Rust original relied on the flat-memory bounds check for exactly that.
func (d *DTRuntime) DTWriteBank(bank int, values []int32) {
	base, ok := d.DTBankAddress(bank)
	if !ok {
		return
	}
	for i, value := range values {
		if i >= DTBankLen {
			break
		}
		d.DTWrite32(base+4*uint32(i), uint32(value))
	}
}

// DTReadBank copies a bank back out after a call, filling at most DTBankLen
// entries of values.
func (d *DTRuntime) DTReadBank(bank int, values []int32) {
	base, ok := d.DTBankAddress(bank)
	if !ok {
		return
	}
	for i := range values {
		if i >= DTBankLen {
			break
		}
		values[i] = int32(d.DTRead32(base + 4*uint32(i)))
	}
}

// ---- flat memory ----------------------------------------------------------------

// DTOffset maps a DLL address range into the backing slice. Out-of-range
// accesses are dropped instead of trapping: the decompiled code does
// unchecked pointer arithmetic, and the Rust port kept that lenient policy
// (reads yield 0, writes are ignored), so the Go port does too.
func (d *DTRuntime) DTOffset(address, length uint32) (int, bool) {
	if address < DTImageStart || uint64(address)+uint64(length) > uint64(DTMemoryEnd) {
		return 0, false
	}
	return int(address - DTImageStart), true
}

// DTRead8 reads a byte; an unmapped address reads as 0.
func (d *DTRuntime) DTRead8(address uint32) uint8 {
	at, ok := d.DTOffset(address, 1)
	if !ok {
		return 0
	}
	return d.mem[at]
}

// DTRead16 reads a little-endian 16-bit word.
func (d *DTRuntime) DTRead16(address uint32) uint16 {
	at, ok := d.DTOffset(address, 2)
	if !ok {
		return 0
	}
	return binary.LittleEndian.Uint16(d.mem[at:])
}

// DTRead32 reads a little-endian 32-bit word.
func (d *DTRuntime) DTRead32(address uint32) uint32 {
	at, ok := d.DTOffset(address, 4)
	if !ok {
		return 0
	}
	return binary.LittleEndian.Uint32(d.mem[at:])
}

// DTReadI32 is DTRead32 with C's signed int type.
func (d *DTRuntime) DTReadI32(address uint32) int32 { return int32(d.DTRead32(address)) }

// DTRead64 reads a little-endian 64-bit word. The two halves use wrapping
// addition like the Rust r64.
func (d *DTRuntime) DTRead64(address uint32) uint64 {
	return uint64(d.DTRead32(address)) | uint64(d.DTRead32(address+4))<<32
}

// DTWrite8 writes a byte; an unmapped address is ignored.
func (d *DTRuntime) DTWrite8(address uint32, value uint8) {
	at, ok := d.DTOffset(address, 1)
	if !ok {
		return
	}
	d.mem[at] = value
}

// DTWrite16 writes a little-endian 16-bit word.
func (d *DTRuntime) DTWrite16(address uint32, value uint16) {
	at, ok := d.DTOffset(address, 2)
	if !ok {
		return
	}
	binary.LittleEndian.PutUint16(d.mem[at:], value)
}

// DTWrite32 writes a little-endian 32-bit word.
func (d *DTRuntime) DTWrite32(address, value uint32) {
	at, ok := d.DTOffset(address, 4)
	if !ok {
		return
	}
	binary.LittleEndian.PutUint32(d.mem[at:], value)
}

// DTWriteI32 is DTWrite32 with C's signed int type.
func (d *DTRuntime) DTWriteI32(address uint32, value int32) {
	d.DTWrite32(address, uint32(value))
}

// DTWrite64 writes a little-endian 64-bit word.
func (d *DTRuntime) DTWrite64(address uint32, value uint64) {
	d.DTWrite32(address, uint32(value))
	d.DTWrite32(address+4, uint32(value>>32))
}

// DTMemset is memset; it returns the destination.
func (d *DTRuntime) DTMemset(dest uint32, value uint8, length uint32) uint32 {
	for i := uint32(0); i < length; i++ {
		d.DTWrite8(dest+i, value)
	}
	return dest
}

// DTMemcpy is qmemcpy (a plain forward copy); it returns the destination.
func (d *DTRuntime) DTMemcpy(dest, src, length uint32) uint32 {
	for i := uint32(0); i < length; i++ {
		d.DTWrite8(dest+i, d.DTRead8(src+i))
	}
	return dest
}

// ---- native strings ---------------------------------------------------------------

// DTCString reads a NUL-terminated byte string, at most max bytes. Bytes
// outside the image read as 0 and therefore terminate it, matching DTRead8.
func (d *DTRuntime) DTCString(address uint32, max int) []byte {
	out := make([]byte, 0, 16)
	for i := 0; i < max; i++ {
		value := d.DTRead8(address + uint32(i))
		if value == 0 {
			break
		}
		out = append(out, value)
	}
	return out
}

// DTReadShiftJIS reads and decodes a NUL-terminated native string.
func (d *DTRuntime) DTReadShiftJIS(address uint32, max int) string {
	return DTDecodeShiftJIS(d.DTCString(address, max))
}

// DTDecodeShiftJIS decodes the DLL's native text. Invalid sequences are
// dropped: x/text returns the decoded prefix together with the error.
func DTDecodeShiftJIS(b []byte) string {
	decoded, _ := japanese.ShiftJIS.NewDecoder().Bytes(b)
	return string(decoded)
}

// DTEncodeShiftJIS encodes text for the DLL's native buffers. Unmappable
// runes become '?' instead of failing the whole string.
func DTEncodeShiftJIS(s string) []byte {
	encoded, _, _ := transform.Bytes(encoding.ReplaceUnsupported(japanese.ShiftJIS.NewEncoder()), []byte(s))
	return encoded
}

// DTWriteBytes writes b and returns how many bytes the image accepted.
func (d *DTRuntime) DTWriteBytes(address uint32, b []byte) uint32 {
	written := uint32(0)
	for i, value := range b {
		if _, ok := d.DTOffset(address+uint32(i), 1); !ok {
			break
		}
		d.DTWrite8(address+uint32(i), value)
		written++
	}
	return written
}

// DTWriteCString writes s as Shift-JIS plus a NUL terminator and returns the
// byte length written without the terminator.
func (d *DTRuntime) DTWriteCString(address uint32, s string) uint32 {
	encoded := DTEncodeShiftJIS(s)
	written := d.DTWriteBytes(address, encoded)
	d.DTWrite8(address+written, 0)
	return written
}

// ---- stack and rand -----------------------------------------------------------------

// DTEnter allocates a stack frame for a function with address-taken locals.
// The stack grows down from DTStackTop towards DTStackLow.
func (d *DTRuntime) DTEnter(size uint32) uint32 {
	if size > d.sp || d.sp-size < DTStackLow {
		panic("DT00: stack overflow")
	}
	d.sp -= size
	d.DTMemset(d.sp, 0, size)
	return d.sp
}

// DTLeave releases a frame allocated by DTEnter.
func (d *DTRuntime) DTLeave(size uint32) {
	d.sp += size
}

// DTRand is MSVC rand(): the same LCG as the DLL, so scripts that depend on
// its sequence behave identically.
func (d *DTRuntime) DTRand() int32 {
	d.holdrand = d.holdrand*214013 + 2531011
	return int32((d.holdrand >> 16) & 0x7fff)
}

// DTSetRand resets the rand() state (for differential testing).
func (d *DTRuntime) DTSetRand(seed uint32) { d.holdrand = seed }

// DTMessageBox is the DLL's MessageBoxA, which it uses to report internal
// errors. window and flags are unused, as in the original.
func (d *DTRuntime) DTMessageBox(window, text, caption, flags uint32) int32 {
	fmt.Fprintf(os.Stderr, "DT00: %s: %s\n", d.DTReadShiftJIS(caption, 256), d.DTReadShiftJIS(text, 256))
	return 1
}

// ---- image inspection ---------------------------------------------------------------

// DTImage is the DLL's .rdata and .data.
func (d *DTRuntime) DTImage() []byte {
	return d.mem[int(DTRdata-DTImageStart):int(DTImageEnd-DTImageStart)]
}

// DTImageHash is FNV-1a over the DLL's sections, for comparing the loaded
// image with the original.
func (d *DTRuntime) DTImageHash() uint64 {
	hash := uint64(0xcbf2_9ce4_8422_2325)
	for _, b := range d.DTImage() {
		hash ^= uint64(b)
		hash *= 0x100_0000_01b3
	}
	return hash
}

// DTMemoryMut exposes the whole flat memory for differential testing: it
// returns the base address and the backing bytes.
func (d *DTRuntime) DTMemoryMut() (uint32, []byte) {
	return DTImageStart, d.mem
}

// ---- C integer semantics ------------------------------------------------------------

// The translation relies on C's division and remainder: they truncate towards
// zero and never trap. Go panics on a zero divisor, so these guard it and
// yield 0, where the original would have crashed.

func DTCdivI8(a, b int8) int8 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremI8(a, b int8) int8 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivU8(a, b uint8) uint8 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremU8(a, b uint8) uint8 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivI16(a, b int16) int16 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremI16(a, b int16) int16 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivU16(a, b uint16) uint16 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremU16(a, b uint16) uint16 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivI32(a, b int32) int32 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremI32(a, b int32) int32 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivU32(a, b uint32) uint32 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremU32(a, b uint32) uint32 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivI64(a, b int64) int64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremI64(a, b int64) int64 {
	if b == 0 {
		return 0
	}
	return a % b
}

func DTCdivU64(a, b uint64) uint64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func DTCremU64(a, b uint64) uint64 {
	if b == 0 {
		return 0
	}
	return a % b
}

// ---- PE sections ----------------------------------------------------------------------

// DTPESection is one section of a PE image, at its virtual address.
type DTPESection struct {
	Name    string
	Address uint32
	Data    []byte
}

// DTPESections reads a PE32/PE32+ section table. Address is
// ImageBase+VirtualAddress, the same address space the DLL's own pointers
// use, so the sections land at the offsets the decompiled code expects.
func DTPESections(dll []byte) ([]DTPESection, error) {
	if len(dll) < 0x40 || dll[0] != 'M' || dll[1] != 'Z' {
		return nil, fmt.Errorf("DT00: not a PE image")
	}
	pe := int(binary.LittleEndian.Uint32(dll[0x3c:]))
	if pe < 0 || pe+4+20 > len(dll) {
		return nil, fmt.Errorf("DT00: PE header at %#x is outside the file", pe)
	}
	if string(dll[pe:pe+4]) != "PE\x00\x00" {
		return nil, fmt.Errorf("DT00: bad PE signature")
	}
	coff := pe + 4
	count := int(binary.LittleEndian.Uint16(dll[coff+2:]))
	optionalSize := int(binary.LittleEndian.Uint16(dll[coff+16:]))
	optional := coff + 20
	if optional+optionalSize > len(dll) {
		return nil, fmt.Errorf("DT00: optional header is outside the file")
	}
	var imageBase uint64
	switch magic := binary.LittleEndian.Uint16(dll[optional:]); magic {
	case 0x10b: // PE32
		if optionalSize < 32 {
			return nil, fmt.Errorf("DT00: short optional header")
		}
		imageBase = uint64(binary.LittleEndian.Uint32(dll[optional+28:]))
	case 0x20b: // PE32+
		if optionalSize < 32 {
			return nil, fmt.Errorf("DT00: short optional header")
		}
		imageBase = binary.LittleEndian.Uint64(dll[optional+24:])
	default:
		return nil, fmt.Errorf("DT00: unknown optional header magic %#x", magic)
	}
	if imageBase > 0xFFFF_FFFF {
		return nil, fmt.Errorf("DT00: image base %#x does not fit in 32 bits", imageBase)
	}
	table := optional + optionalSize
	if table+count*40 > len(dll) {
		return nil, fmt.Errorf("DT00: section table is outside the file")
	}
	sections := make([]DTPESection, 0, count)
	for i := 0; i < count; i++ {
		header := dll[table+i*40 : table+i*40+40]
		nameEnd := 0
		for nameEnd < 8 && header[nameEnd] != 0 {
			nameEnd++
		}
		name := string(header[:nameEnd])
		rawSize := binary.LittleEndian.Uint32(header[16:])
		rawPointer := binary.LittleEndian.Uint32(header[20:])
		var data []byte
		if rawSize > 0 {
			end := uint64(rawPointer) + uint64(rawSize)
			if end > uint64(len(dll)) {
				return nil, fmt.Errorf("DT00: section %s data is outside the file", name)
			}
			data = dll[int(rawPointer):int(end)]
		}
		sections = append(sections, DTPESection{
			Name:    name,
			Address: uint32(imageBase) + binary.LittleEndian.Uint32(header[12:]),
			Data:    data,
		})
	}
	return sections, nil
}
