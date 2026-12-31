package nativeops

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"sync"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// nativeCallOpcode is the script opcode that calls an embedded x86 routine
// ("op_0276 label"): ScnVm::RegisterNativeCall. It is the only native opcode
// the engine's native subsystem installs.
const nativeCallOpcode uint16 = 0x0276

// Script-memory regions the embedded routines receive in ScnNativeArgs
// (ScnVm.h's BRegion, ARegion, SRegion, FRegion, StackRegion).
const (
	bRegion     uint32 = 0x02000000
	aRegion     uint32 = 0x03000000
	sRegion     uint32 = 0x04000000
	fRegion     uint32 = 0x05000000
	stackRegion uint32 = 0x06000000
)

// maxNativeBytes bounds one native-routine allocation/read. The reference
// guards every count it accepts below 0x10000000; the larger bound only stops
// a corrupt count from attempting a multi-gigabyte allocation.
const maxNativeBytes = 1 << 30

// maxStringScan bounds a native string scan. Scripts always terminate their
// strings; this only keeps a corrupt string from reading all 4 GiB.
const maxStringScan = 1 << 24

// nativeArgs mirrors ScnNativeArgs: the addresses of the b, a, s and f areas
// of the calling slot and of the stack top, which the x86 routine's arguments
// are read from (l[0] at Stack, l[1] at Stack+4, ...).
type nativeArgs struct {
	B, A, S, F, Stack uint32
}

// runFunc is one scalar Go implementation of an embedded x86 routine. It reads
// its arguments through c and records any failure in c.err.
type runFunc func(c *nativeCtx)

// nativeEntry is one routine implementation and the name used in diagnostics.
type nativeEntry struct {
	name string
	run  runFunc
}

// routineInfo is what ScnVm::RoutineAt caches for one entry address.
type routineInfo struct {
	signature string
	entry     *nativeEntry // nil when the routine has no Go implementation
}

// machineState is one registered 0276 handler's view of the machine. Routine
// identification is shared through the package-wide cache below.
type machineState struct {
	m *runtime.Machine
}

// routineCacheKey scopes a cached signature to one machine's address space.
type routineCacheKey struct {
	machine *runtime.Machine
	address uint32
}

var (
	routineCacheMu sync.Mutex
	routineCache   = make(map[routineCacheKey]*routineInfo)
)

// Register installs the native-routine dispatcher (opcode 0276) on m if, and
// only if, the machine does not already have a handler for it.
//
// Interface expectations:
//
//   - m is a machine built by runtime.NewMachine; Register must be called
//     after construction because it consults the machine's handler table.
//   - The machine's address space must be the one its tasks load into
//     (Machine.Space), which is also the space routines are identified and run
//     in. Register never touches shared runtime, vm or session state beyond
//     machine.Register and the exported Machine methods.
//   - The handler identifies the routine at the target operand with
//     vm.IdentifyRoutine (the same walk and SHA-1 signature as X86Routine)
//     and dispatches to the Go implementation registered for that signature,
//     falling back to NativeByPattern for the xorstream routines.
func Register(m *runtime.Machine) {
	if m == nil {
		return
	}
	if m.HasHandler(nativeCallOpcode) {
		return
	}
	state := &machineState{m: m}
	m.Register(nativeCallOpcode, state.handleNativeCall)
}

// HandleUnregistered is the delegation entry point for another 0x0276
// handler. A package that installed 0276 first (for example graphicsops, which
// registers before nativeops in the session) calls this after its own
// signature table misses. It evaluates instruction.Args[0] with
// Machine.Value, identifies the routine at that address, and runs the routine
// if nativeops implements the signature.
//
// The returned bool says whether nativeops owns the signature:
//
//   - handled true means nativeops ran (or tried to run) the routine; status
//     and err are that run's result, and err is non-nil for a routine failure
//     or a case the reference leaves to the x86 interpreter.
//   - handled false means the signature has no nativeops implementation;
//     status is StatusOK and err is nil, and the caller should keep its own
//     unsupported-routine handling.
//
// A target that cannot be evaluated or a routine that cannot be identified is
// reported as handled true with an error, because the instruction was a native
// call that could not be completed. Missing arguments and nil inputs return
// handled false.
//
// HandleUnregistered does not depend on Register: the caller's own handler
// remains installed. It shares the package routine cache, keyed by machine and
// entry address, so repeated misses at the same entry are identified once.
func HandleUnregistered(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error, bool) {
	if m == nil || task == nil || instruction == nil || len(instruction.Args) == 0 {
		return runtime.StatusOK, nil, false
	}
	value, err := m.Value(task, instruction.Args[0])
	if err != nil {
		return runtime.StatusScriptError, err, true
	}
	target := uint32(value)
	info, err := cachedRoutineAt(m, target)
	if err != nil {
		return runtime.StatusScriptError, err, true
	}
	if info.entry == nil {
		return runtime.StatusOK, nil, false
	}
	c := newNativeCtx(m, task, target)
	c.sig, c.entryName = info.signature, info.entry.name
	info.entry.run(c)
	if c.err != nil {
		return runtime.StatusScriptError, c.err, true
	}
	return runtime.StatusOK, nil, true
}

// Close removes every routine-cache entry that belongs to m. Call it when a
// machine is disposed (for example from Session.closeLocked) so the package
// routine cache does not retain the machine after its owner releases it. A nil
// machine is ignored.
//
// Close does not unregister opcode 0276 or otherwise change Register's
// behavior: the handler table belongs to the machine and is discarded with it.
// Entries for other machines are untouched.
func Close(m *runtime.Machine) {
	if m == nil {
		return
	}
	routineCacheMu.Lock()
	for key := range routineCache {
		if key.machine == m {
			delete(routineCache, key)
		}
	}
	routineCacheMu.Unlock()
}

// handleNativeCall ports ScnVm's 0276 handler: resolve the target, build the
// ScnNativeArgs the routine sees, run its Go version, and report failures as
// script errors. A routine with no Go version fails with a diagnostic naming
// its signature, exactly where the C++ engine would throw "needs the x86
// interpreter".
func (s *machineState) handleNativeCall(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	if len(instruction.Args) == 0 {
		return runtime.StatusScriptError, fmt.Errorf("native call %04X has no target operand", instruction.Op)
	}
	value, err := m.Value(task, instruction.Args[0])
	if err != nil {
		return runtime.StatusScriptError, err
	}
	target := uint32(value)

	info, err := s.routineAt(target)
	if err != nil {
		return runtime.StatusScriptError, fmt.Errorf("%w: %w", runtime.ErrFatal, err)
	}
	if info.entry == nil {
		return runtime.StatusScriptError, fmt.Errorf("%w: %w", runtime.ErrFatal, s.unportedError(task, target, info.signature))
	}

	c := newNativeCtx(m, task, target)
	c.sig, c.entryName = info.signature, info.entry.name
	info.entry.run(c)
	if c.err != nil {
		return runtime.StatusScriptError, fmt.Errorf("%w: %w", runtime.ErrFatal, c.err)
	}
	return runtime.StatusOK, nil
}

// newNativeCtx builds the ScnNativeArgs a routine sees for the calling task.
func newNativeCtx(m *runtime.Machine, task *vm.Task, target uint32) *nativeCtx {
	return &nativeCtx{
		m:      m,
		task:   task,
		target: target,
		args: nativeArgs{
			B: bRegion,
			A: aRegion,
			S: sRegion,
			F: vm.Add32(fRegion, uint32(task.Slot)*uint32(vm.StackSize)*4),
			Stack: vm.Add32(stackRegion,
				uint32(task.Slot)*uint32(vm.StackSize)*4+uint32(task.SP)*4),
		},
	}
}

// routineAt ports ScnVm::RoutineAt: it identifies the routine once per entry
// address, finds its registered Go version by whole-routine signature, and
// otherwise tries NativeByPattern.
func (s *machineState) routineAt(target uint32) (*routineInfo, error) {
	return cachedRoutineAt(s.m, target)
}

// cachedRoutineAt is the package-wide form of RoutineAt. The key includes the
// machine so two machines' address spaces never share an entry even when an
// entry address happens to be equal.
func cachedRoutineAt(m *runtime.Machine, target uint32) (*routineInfo, error) {
	key := routineCacheKey{machine: m, address: target}
	routineCacheMu.Lock()
	if info, ok := routineCache[key]; ok {
		routineCacheMu.Unlock()
		return info, nil
	}
	routineCacheMu.Unlock()

	routine, err := vm.IdentifyRoutine(m.Space(), target)
	if err != nil {
		return nil, err
	}
	info := &routineInfo{signature: routine.Signature}
	if entry := lookupNative(routine.Signature); entry != nil {
		info.entry = entry
	} else if entry := patternNative(m, target); entry != nil {
		info.entry = entry
	}
	routineCacheMu.Lock()
	routineCache[key] = info
	routineCacheMu.Unlock()
	return info, nil
}

// unportedError is ScnVm::RunX86's diagnostic in Go form: the module offset,
// the routine signature and, like the reference, the first eight stack
// arguments when they can be read.
func (s *machineState) unportedError(task *vm.Task, target uint32, signature string) error {
	offset := vm.Sub32(target, task.Base)
	stack := vm.Add32(stackRegion,
		uint32(task.Slot)*uint32(vm.StackSize)*4+uint32(task.SP)*4)
	args := make([]string, 0, 8)
	for k := 0; k < 8; k++ {
		value, err := s.m.ReadI32(vm.Add32(stack, uint32(4*k)))
		if err != nil {
			break
		}
		args = append(args, fmt.Sprintf("%X", uint32(value)))
	}
	if len(args) == 8 {
		return fmt.Errorf("embedded x86 routine at module offset %05X (signature %s) needs the x86 interpreter (l[0..7] %s)",
			offset, signature, strings.Join(args, " "))
	}
	return fmt.Errorf("embedded x86 routine at module offset %05X (signature %s) needs the x86 interpreter",
		offset, signature)
}

// NativeByPattern ports ScnVm::NativeByPattern: the xorstream routines found by
// their head and tail bytes with the dword count left open. The count is at
// len(head) and the routine ends in "ret" (v2.47+) or "ret 4".
func patternNative(m *runtime.Machine, target uint32) *nativeEntry {
	head := []byte{
		0x9C, 0x60, 0x8B, 0x6C, 0x24, 0x28, 0x83, 0xEC, 0x24, 0xFF, 0x75, 0x00, 0xFF, 0x75, 0x04, 0xFF,
		0x75, 0x08, 0xFF, 0x75, 0x0C, 0xFF, 0x75, 0x10, 0x8B, 0x34, 0x24, 0x8B, 0x06, 0x8B, 0x5E, 0x04, 0xB9,
	}
	tail := []byte{
		0x31, 0x03, 0x40, 0x83, 0xC3, 0x04, 0xC1, 0xC0, 0x03, 0x0F, 0xC8, 0x49, 0x75, 0xF2, 0x83, 0xC4,
		0x38, 0x61, 0x9D,
	}
	length := len(head) + 4 + len(tail)
	code, err := m.Space().Read(target, length+3)
	if err != nil || len(code) < length+3 {
		return nil
	}
	if !bytes.Equal(head, code[:len(head)]) || !bytes.Equal(tail, code[len(head)+4:len(head)+4+len(tail)]) {
		return nil
	}
	if !(code[length] == 0xC3 || (code[length] == 0xC2 && code[length+1] == 0x04 && code[length+2] == 0x00)) {
		return nil
	}
	count := int32(binary.LittleEndian.Uint32(code[len(head):]))
	if count <= 0 || count > 0x4000000 {
		return nil
	}
	return &nativeEntry{name: "xorstream", run: func(c *nativeCtx) { c.xorStream(count) }}
}

// nativeCtx is one running embedded routine: the machine, the calling task,
// the routine's entry address (ScnVm::m_nativeTarget), its ScnNativeArgs, and
// the first error. Memory helpers are sticky: after a failure they read zero
// and write nothing, so a routine body can stay a straight port.
type nativeCtx struct {
	m      *runtime.Machine
	task   *vm.Task
	target uint32
	args   nativeArgs
	err    error
	// sig and entryName name the dispatched routine for fallback diagnostics.
	sig       string
	entryName string
}

// fail records the first error.
func (c *nativeCtx) fail(err error) {
	if err != nil && c.err == nil {
		c.err = err
	}
}

// fallback reports a case the scalar port genuinely cannot model (a count
// the x86 loop would take past 4 billion, a divisor of zero). The error names
// the routine, its module offset and its whole-routine signature, like
// unportedError does for a routine with no Go version at all.
func (c *nativeCtx) fallback(what string) {
	if c.sig != "" {
		name := what
		if c.entryName != "" && c.entryName != what {
			name = c.entryName + " (" + what + ")"
		}
		if c.task != nil {
			c.fail(fmt.Errorf("embedded x86 routine %q at module offset %05X (signature %s) needs the x86 interpreter for this input",
				name, vm.Sub32(c.target, c.task.Base), c.sig))
			return
		}
		c.fail(fmt.Errorf("embedded x86 routine %q (signature %s) needs the x86 interpreter for this input", name, c.sig))
		return
	}
	c.fail(fmt.Errorf("embedded x86 routine %q needs the x86 interpreter for this input", what))
}

// arg returns l[index] (Read32(args.Stack + 4*index)) as the engine's int.
func (c *nativeCtx) arg(index int) int32 {
	return c.i32(vm.Add32(c.args.Stack, uint32(index)*4))
}

// setL writes l[index] (SetL).
func (c *nativeCtx) setL(index int, value int32) {
	c.w32(vm.Add32(c.args.Stack, uint32(index)*4), uint32(value))
}

func (c *nativeCtx) u8(address uint32) byte {
	if c.err != nil {
		return 0
	}
	value, err := c.m.ReadByte(address)
	c.fail(err)
	return value
}

func (c *nativeCtx) u16(address uint32) uint16 {
	if c.err != nil {
		return 0
	}
	value, err := c.m.ReadU16(address)
	c.fail(err)
	return value
}

func (c *nativeCtx) u32(address uint32) uint32 {
	if c.err != nil {
		return 0
	}
	value, err := c.m.ReadU32(address)
	c.fail(err)
	return value
}

func (c *nativeCtx) i32(address uint32) int32 { return int32(c.u32(address)) }

func (c *nativeCtx) w8(address uint32, value byte) {
	if c.err != nil {
		return
	}
	c.fail(c.m.WriteByte(address, value))
}

func (c *nativeCtx) w16(address uint32, value uint16) {
	if c.err != nil {
		return
	}
	c.fail(c.m.WriteU16(address, value))
}

func (c *nativeCtx) w32(address uint32, value uint32) {
	if c.err != nil {
		return
	}
	c.fail(c.m.WriteU32(address, value))
}

// read returns length bytes copied from script memory (ScnVm::ReadBytes).
func (c *nativeCtx) read(address uint32, length int) []byte {
	if length == 0 {
		return []byte{}
	}
	if length < 0 || length > maxNativeBytes {
		c.fail(fmt.Errorf("native routine: read of %d bytes", length))
		return nil
	}
	if c.err != nil {
		return nil
	}
	data, err := c.m.Space().Read(address, length)
	c.fail(err)
	return data
}

// read64 is read with an int64 length computed from routine counts.
func (c *nativeCtx) read64(address uint32, length int64) []byte {
	if length < 0 || length > maxNativeBytes {
		c.fail(fmt.Errorf("native routine: read of %d bytes", length))
		return nil
	}
	return c.read(address, int(length))
}

// write copies data into script memory (ScnVm::WriteBytes).
func (c *nativeCtx) write(address uint32, data []byte) {
	if c.err != nil {
		return
	}
	c.fail(c.m.Space().Write(address, data))
}

// fill is the scripts' memset (ScnVm::FillMemory).
func (c *nativeCtx) fill(address uint32, count int32, value byte) {
	if count <= 0 || c.err != nil {
		return
	}
	c.fail(c.m.FillMemory(address, count, value))
}

// move is the scripts' memmove (ScnVm::MoveMemory).
func (c *nativeCtx) move(destination, source uint32, count int32) {
	if count <= 0 || c.err != nil {
		return
	}
	c.fail(c.m.MoveMemory(destination, source, count))
}

// mapDwords ports ScnVm::MapDwords: dst = f(src) a dword at a time, in chunks,
// with the trailing 0-3 bytes written back unchanged. Callers ensure dst is
// src or apart from it.
func (c *nativeCtx) mapDwords(dst, src uint32, byteCount int64, f func(uint32) uint32) {
	if byteCount <= 0 || c.err != nil {
		return
	}
	const chunk = 1 << 16
	for done := int64(0); done < byteCount; done += chunk {
		n := chunk
		if int64(n) > byteCount-done {
			n = int(byteCount - done)
		}
		data := c.read(vm.Add32(src, uint32(done)), n)
		if c.err != nil {
			return
		}
		for k := 0; k+4 <= n; k += 4 {
			word := binary.LittleEndian.Uint32(data[k:])
			word = f(word)
			binary.LittleEndian.PutUint32(data[k:], word)
		}
		c.write(vm.Add32(dst, uint32(done)), data)
	}
}

// mapDwordsAny is mapDwords for blocks that may overlap: apart (or in
// place) it uses the chunked snapshot path; overlapping it applies f a
// dword at a time in forward order, each dword read before it is written,
// which is the order the x86 loop (rep movsd / a dword load, xor, store)
// gives. Trailing bytes are copied forward unchanged, as MapDwords does.
func (c *nativeCtx) mapDwordsAny(dst, src uint32, byteCount int64, f func(uint32) uint32) {
	if byteCount <= 0 || c.err != nil {
		return
	}
	if dst == src || apart(int64(dst), byteCount, int64(src), byteCount) {
		c.mapDwords(dst, src, byteCount, f)
		return
	}
	words := byteCount / 4
	for i := int64(0); i < words; i++ {
		at := vm.Add32(src, uint32(i*4))
		c.w32(vm.Add32(dst, uint32(i*4)), f(c.u32(at)))
		if c.err != nil {
			return
		}
	}
	for i := words * 4; i < byteCount; i++ {
		c.w8(vm.Add32(dst, uint32(i)), c.u8(vm.Add32(src, uint32(i))))
		if c.err != nil {
			return
		}
	}
}

// span64 is NativeHelpers.h's Span64.
type span64 struct {
	start, length int64
}

// apart reports whether two blocks share no byte (NativeHelpers.h's Apart).
func apart(a, aLength, b, bLength int64) bool {
	return a+aLength <= b || b+bLength <= a
}

func apartSpan(a, b span64) bool { return apart(a.start, a.length, b.start, b.length) }

// rowsSpan ports NativeHelpers.h's RowsSpan: the bytes covered by rows of
// rowBytes at start + k*stride, k below rows.
func rowsSpan(start, stride, rows int32, rowBytes int64) span64 {
	first := int64(start)
	last := int64(start) + int64(stride)*int64(rows-1)
	low := first
	if last < low {
		low = last
	}
	high := first
	if last > high {
		high = last
	}
	return span64{start: low, length: high + rowBytes - low}
}

// wholeSpan reports ScnVm::IsContiguous(span.Start, span.Length).
func wholeSpan(s span64) bool {
	if s.start < 0 || s.length < 0 {
		return false
	}
	return vm.Contiguous(uint32(s.start), s.length) >= s.length
}

// contiguousAt is ScnVm::IsContiguous for an address already in uint32 form.
func contiguousAt(address uint32, length int64) bool {
	return vm.Contiguous(address, length) >= length
}

func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// byteSwap ports the reference's ByteSwap.
func byteSwap(value uint32) uint32 {
	return value<<24 | (value&0xFF00)<<8 | (value>>8)&0xFF00 | value>>24
}

func isLead(value byte) bool {
	return (value >= 0x81 && value <= 0x9F) || (value >= 0xE0 && value <= 0xFC)
}

// upperASCII makes a-z capitals in place; bytes 0x80 and up stay, as the x86
// code's signed-byte compare does.
func upperASCII(data []byte, length int) {
	if length > len(data) {
		length = len(data)
	}
	for i := 0; i < length; i++ {
		if data[i] >= 'a' && data[i] <= 'z' {
			data[i] -= 0x20
		}
	}
}
