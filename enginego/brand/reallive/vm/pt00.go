// pt00.go ports the PT00 object-actor subsystem of RealLive
// (crates/reallive/src/pt00/mod.rs, base.rs and special.rs) to Go.
//
// The Rust port keeps the DLL's C++ object model: flat, byte-addressed memory
// holds the DLL's data sections, the heap objects the DLL allocates and
// RealLive's intF array, and every method translates one decompiled function
// (f_10002710 is sub_10002710). This port keeps that model because the actor
// records are read and written by byte offset throughout base.rs; PTVM is the
// Rust Pt00 and PTMemoryBase/PTFBase mirror its address space.
//
// The actors themselves are C++ objects reached through their vtables. Go has
// no vtable, so PTActor is the Go form of one vtable slot set: PTBase
// implements the slots base.rs defines. Actor classes override only the
// slots their own vtables replace. PTVcall maps a vtable offset to the interface method.
//
// Rendering: the DLL draws actors with its own GDI code, which has no Go
// counterpart. PTDrawOps therefore only describes the sprite an actor would
// show, at its projected position, as gfx.DrawOp values; PTSprite (the
// Go stand-in for the actor's bitmap state) is a gfx.ObjectData. Rotation,
// clipping and colour effects are not represented, exactly like the rest of
// the Go gfx port.
package vm

import (
	"encoding/binary"
	"fmt"
	"math"

	"kizuna/enginego/brand/reallive/vm/gfx"
)

// ---- memory map (Rust pt00::mod) -----------------------------------------

const (
	// PTImageStart is the first address of the DLL image mapped into
	// memory (.rdata).
	PTImageStart uint32 = 0x1001_C000
	// PTImageEnd is the end of .data (virtual size) rounded up.
	PTImageEnd uint32 = 0x1002_4000
	// PTHeap is the heap for objects created by operator new.
	PTHeap uint32 = 0x1003_0000
	// PTIface is RealLive's DLL interface structure (+20 points at intF).
	PTIface uint32 = 0x1004_0000
	// PTFBase is intF itself.
	PTFBase uint32 = 0x1005_0000
	// PTFLen is the number of intF values mapped.
	PTFLen int = 2000
	// PTMemoryEnd is one past the last mapped byte.
	PTMemoryEnd uint32 = PTFBase + uint32(PTFLen)*4

	// PTHolder is dword_100229F0: the interface pointer given to load.
	PTHolder uint32 = 0x1002_29F0
	// PTField is the object whose first word is intF (dword_10022500).
	PTField uint32 = 0x1002_2500
	// PTBall is the ball object (dword_10022510): 100 predicted positions,
	// then the interface holder, a "dead ball" flag and its counters.
	PTBall uint32 = 0x1002_2510
	// PTActors is dword_100224A4: the 20 actor pointers.
	PTActors uint32 = 0x1002_24A4
	// PTActorCount is the number of actors.
	PTActorCount uint32 = 20
)

// PTSection is a PE section loaded at its virtual address.
type PTSection struct {
	Address uint32
	Data    []byte
}

// PTDataSections returns the DLL's data sections: (virtual address, raw
// bytes), as data_sections does in the Rust port.
func PTDataSections(dll []byte) ([]PTSection, error) {
	return PTPeSections(dll, ".rdata", ".data")
}

// PTPeSections returns the named sections of a DLL based at 0x10000000.
func PTPeSections(dll []byte, wanted ...string) ([]PTSection, error) {
	u16At := func(at int) (uint16, error) {
		if at < 0 || at+2 > len(dll) {
			return 0, fmt.Errorf("DLL: truncated PE")
		}
		return binary.LittleEndian.Uint16(dll[at : at+2]), nil
	}
	u32At := func(at int) (uint32, error) {
		if at < 0 || at+4 > len(dll) {
			return 0, fmt.Errorf("DLL: truncated PE")
		}
		return binary.LittleEndian.Uint32(dll[at : at+4]), nil
	}
	if len(dll) < 2 || dll[0] != 'M' || dll[1] != 'Z' {
		return nil, fmt.Errorf("DLL: not a PE file")
	}
	peOffset, err := u32At(0x3c)
	if err != nil {
		return nil, err
	}
	pe := int(peOffset)
	if pe+4 > len(dll) || string(dll[pe:pe+4]) != "PE\x00\x00" {
		return nil, fmt.Errorf("DLL: not a PE file")
	}
	sections, err := u16At(pe + 6)
	if err != nil {
		return nil, err
	}
	optional, err := u16At(pe + 20)
	if err != nil {
		return nil, err
	}
	imageBase, err := u32At(pe + 24 + 28)
	if err != nil {
		return nil, err
	}
	if imageBase != 0x1000_0000 {
		return nil, fmt.Errorf("DLL: unexpected image base %#x", imageBase)
	}
	var out []PTSection
	for i := 0; i < int(sections); i++ {
		at := pe + 24 + int(optional) + 40*i
		if at+8 > len(dll) {
			return nil, fmt.Errorf("DLL: truncated PE")
		}
		name := dll[at : at+8]
		virtualAddress, err := u32At(at + 12)
		if err != nil {
			return nil, err
		}
		rawSize, err := u32At(at + 16)
		if err != nil {
			return nil, err
		}
		rawAt, err := u32At(at + 20)
		if err != nil {
			return nil, err
		}
		n := 8
		for j, c := range name {
			if c == 0 {
				n = j
				break
			}
		}
		nameString := string(name[:n])
		wantedSection := false
		for _, w := range wanted {
			if nameString == w {
				wantedSection = true
				break
			}
		}
		if !wantedSection {
			continue
		}
		if uint64(rawAt)+uint64(rawSize) > uint64(len(dll)) {
			return nil, fmt.Errorf("DLL: truncated section")
		}
		raw := make([]byte, rawSize)
		copy(raw, dll[rawAt:rawAt+rawSize])
		out = append(out, PTSection{Address: imageBase + virtualAddress, Data: raw})
	}
	return out, nil
}

// PTFtol converts like the compiler's __ftol: truncation towards zero through
// a saturating i64 (Rust's `as`), then the low 32 bits.
func PTFtol(x float64) int32 {
	switch {
	case math.IsNaN(x):
		return 0
	case x >= 9223372036854775808.0:
		return -1 // i64::MAX truncated to i32
	case x <= -9223372036854775808.0:
		return 0 // i64::MIN truncated to i32
	}
	return int32(int64(x))
}

// ---- geometry helpers (Rust base.rs) -------------------------------------

const (
	// PTHalfPi and friends are the DLL's own constants: its pi is not
	// math.Pi, and the decompilation keeps that.
	PTHalfPi      = 1.57079632675
	PTPi          = 3.1415926535
	PTThreeHalfPi = 4.71238898025
)

// PTNormalize is sub_100019A0: normalises (x, y); zero stays zero.
func PTNormalize(x, y *float64) {
	length := math.Sqrt((*y)*(*y) + (*x)*(*x))
	if length == 0.0 {
		*x = 0.0
		*y = 0.0
		return
	}
	*x /= length
	*y /= length
}

// PTLength3 is sub_100019F0.
func PTLength3(x, y, z float64) float64 {
	return math.Sqrt(x*x + y*y + z*z)
}

// PTDistance is sub_10001A10: distance between (x1, y1) and (x2, y2).
func PTDistance(x1, y1, x2, y2 float64) float64 {
	return math.Sqrt((y2-y1)*(y2-y1) + (x2-x1)*(x2-x1))
}

// PTFoot is the closest-point result: the point, the vector from the query
// point to it, and its length.
type PTFoot struct {
	X        float64
	Y        float64
	Dx       float64
	Dy       float64
	Distance float64
}

// PTLineFoot is sub_10001A40: perpendicular foot of (px, py) on the line
// through (x1, y1)-(x2, y2).
func PTLineFoot(x1, y1, x2, y2, px, py float64) PTFoot {
	c := math.Cos(-PTHalfPi)
	s := math.Sin(-PTHalfPi)
	nx := (x2-x1)*c - (y2-y1)*s
	ny := s*(x2-x1) + (y2-y1)*c
	PTNormalize(&nx, &ny)
	d := (px-x1)*nx + (py-y1)*ny
	x := px - d*nx
	y := py - d*ny
	return PTFoot{X: x, Y: y, Dx: x - px, Dy: y - py, Distance: math.Abs(d)}
}

// PTSegmentFoot is sub_10001AF0: closest point of the segment
// (x1, y1)-(x2, y2).
func PTSegmentFoot(x1, y1, x2, y2, px, py float64) PTFoot {
	end := func(x, y float64) PTFoot {
		dx, dy := x-px, y-py
		return PTFoot{X: x, Y: y, Dx: dx, Dy: dy, Distance: PTLength3(dx, dy, 0.0)}
	}
	// The degenerate-segment result is overwritten by the general case,
	// exactly as in the DLL.
	foot := PTLineFoot(x1, y1, x2, y2, px, py)
	fx := foot.X
	var first bool
	if x1 < fx {
		first = x2 <= x1
	} else {
		first = x1 < x2 || x1 <= fx
	}
	if first {
		return end(x1, y1)
	}
	var second bool
	if fx > x2 {
		if x1 >= x2 {
			return foot
		}
		second = true
	} else {
		second = x2 <= x1 || x2 <= fx
	}
	if second {
		return end(x2, y2)
	}
	return foot
}

// PTLineIntersection is sub_10001CD0: intersection of the lines through
// (a1, a2)-(a3, a4) and (a5, a6)-(a7, a8), with the unit vector and distance
// from (a5, a6) to it.
func PTLineIntersection(a [8]float64) (PTFoot, bool) {
	a1, a2, a3, a4 := a[0], a[1], a[2], a[3]
	a5, a6, a7, a8 := a[4], a[5], a[6], a[7]
	m1 := 0.0
	if a1 != a3 {
		m1 = (a4 - a2) / (a3 - a1)
	}
	m2 := 0.0
	if a5 != a7 {
		m2 = (a8 - a6) / (a7 - a5)
	}
	var x, y float64
	if a1 != a3 {
		if a5 == a7 {
			x = a5
		} else {
			if m1 == m2 {
				return PTFoot{}, false
			}
			x = (m1*a1 - a2 - m2*a5 + a6) / (m1 - m2)
		}
		y = (x-a1)*m1 + a2
	} else if a5 != a7 {
		x = a1
		y = (a1-a5)*m2 + a6
	} else {
		return PTFoot{}, false
	}
	dx0, dy0 := x-a5, y-a6
	dx, dy := dx0, dy0
	PTNormalize(&dx, &dy)
	return PTFoot{X: x, Y: y, Dx: dx, Dy: dy, Distance: math.Sqrt(dy0*dy0 + dx0*dx0)}, true
}

// PTSegmentIntersection is sub_10001E40: segment intersection.
func PTSegmentIntersection(a [8]float64) (PTFoot, bool) {
	a1, a2, a3, a4 := a[0], a[1], a[2], a[3]
	a5, a6, a7, a8 := a[4], a[5], a[6], a[7]
	foot, ok := PTLineIntersection(a)
	if !ok {
		return PTFoot{}, false
	}
	x, y := foot.X, foot.Y
	outside := func(lo, hi, v float64) bool {
		return (lo > v || v > hi) && (hi > v || v > lo)
	}
	if outside(a1, a3, x) || outside(a2, a4, y) || outside(a5, a7, x) || outside(a6, a8, y) {
		return PTFoot{}, false
	}
	return foot, true
}

// PTDirection8 is sub_10001FA0: one of eight directions for a vector (-1 for
// none). Angles above 3600 leave current unchanged.
func PTDirection8(x, y float64, current int32) int32 {
	var angle float64
	if x == 0.0 {
		if y == 0.0 {
			return -1
		}
		if y < 0.0 {
			angle = PTPi
		} else {
			angle = 0.0
		}
	} else {
		a := math.Atan(y / x)
		if x >= 0.0 {
			angle = PTHalfPi - a
		} else {
			angle = PTThreeHalfPi - a
		}
	}
	tenths := angle * 572.9577951471996
	switch {
	case tenths <= 225.0:
		return 0
	case tenths <= 675.0:
		return 1
	case tenths <= 1125.0:
		return 2
	case tenths <= 1575.0:
		return 3
	case tenths <= 2025.0:
		return 4
	case tenths <= 2475.0:
		return 5
	case tenths <= 2925.0:
		return 6
	case tenths <= 3375.0:
		return 7
	case tenths <= 3600.0:
		return 0
	default:
		return current
	}
}

// PTF100021a0 is sub_100021A0: 100 beyond 4, else -100.
func PTF100021a0(a1 int32) int32 {
	if a1 > 4 {
		return 100
	}
	return -100
}

// PTSide is sub_100021C0: which side of the line through (x, z) with
// direction (dx, dz) the point (px, pz) lies on: 1, -1, or 0 on it.
func PTSide(x, z, dx, dz, px, pz float64) int32 {
	if dx == 0.0 {
		if px == 0.0 {
			return 0
		}
		if px > 0.0 {
			return 1
		}
		return -1
	}
	line := (px-x)*(dz/dx) + z
	if pz == line {
		return 0
	}
	if dx < 0.0 {
		if pz > line {
			return 1
		}
		return -1
	}
	if pz < line {
		return 1
	}
	return -1
}

// PTArc is sub_100022B0: a parabolic arc: a4 at a1 == a3, 0 at a2.
func PTArc(a1, a2, a3, a4 int32) int32 {
	span := float64(a2 - a3)
	if span == 0.0 {
		return 0
	}
	t := float64(a1 - a3)
	return PTFtol((1.0 - t*t/(span*span)) * float64(a4))
}

// PTMat3 is a row-major 3x3 matrix.
type PTMat3 [9]float64

// PTIdentity is the identity matrix.
var PTIdentity = PTMat3{1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0}

// PTMatMul is sub_100023C0.
func PTMatMul(a, b *PTMat3) PTMat3 {
	var m PTMat3
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			m[3*r+c] = a[3*r]*b[c] + a[3*r+1]*b[3+c] + a[3*r+2]*b[6+c]
		}
	}
	return m
}

// PTRotateX is sub_100024D0.
func PTRotateX(m *PTMat3, a float64) PTMat3 {
	c, s := math.Cos(a), math.Sin(a)
	rot := PTMat3{1.0, 0.0, 0.0, 0.0, c, -s, 0.0, s, c}
	return PTMatMul(m, &rot)
}

// PTRotateY is sub_10002560.
func PTRotateY(m *PTMat3, a float64) PTMat3 {
	c, s := math.Cos(a), math.Sin(a)
	rot := PTMat3{c, 0.0, s, 0.0, 1.0, 0.0, -s, 0.0, c}
	return PTMatMul(m, &rot)
}

// PTRotateZ is sub_10002600.
func PTRotateZ(m *PTMat3, a float64) PTMat3 {
	c, s := math.Cos(a), math.Sin(a)
	rot := PTMat3{c, -s, 0.0, s, c, 0.0, 0.0, 0.0, 1.0}
	return PTMatMul(m, &rot)
}

// PTTransform is sub_10002690.
func PTTransform(m *PTMat3, v [3]float64) [3]float64 {
	return [3]float64{
		m[2]*v[2] + m[1]*v[1] + m[0]*v[0],
		m[3]*v[0] + m[5]*v[2] + m[4]*v[1],
		m[6]*v[0] + m[8]*v[2] + m[7]*v[1],
	}
}

// PTFacingFrom is the DLL's mapping from the angle octant to a facing.
func PTFacingFrom(octant int32) int32 {
	switch octant {
	case 0:
		return 0
	case 1:
		return 7
	case 2:
		return 6
	case 3:
		return 5
	case 4:
		return 4
	case 5:
		return 3
	case 6:
		return 2
	case 7:
		return 1
	default:
		return octant
	}
}

// ---- the virtual machine -------------------------------------------------

// PTVM is the Go form of the Rust Pt00: the DLL's memory image plus the
// actor objects that interpret it.
type PTVM struct {
	mem     []byte
	heapTop uint32
	// holdrand is the MSVC rand() state.
	holdrand uint32
	// actors maps actor objects to their Go implementations. The DLL keeps
	// the same table in memory at PTActors; both are filled by PTConstruct.
	actors [PTActorCount]PTActor
}

// PTLoad is reallive_dll_func_load: maps the DLL's data and builds the
// actors. seed is the initial rand() state.
func PTLoad(dll []byte, seed uint32) (*PTVM, error) {
	vm := &PTVM{
		mem:      make([]byte, PTMemoryEnd-PTImageStart),
		heapTop:  PTHeap,
		holdrand: seed,
	}
	sections, err := PTDataSections(dll)
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		end := section.Address + uint32(len(section.Data))
		if section.Address < PTImageStart || end > PTImageEnd {
			return nil, fmt.Errorf("PT00: section at %#x outside the expected image", section.Address)
		}
		at := section.Address - PTImageStart
		copy(vm.mem[at:at+uint32(len(section.Data))], section.Data)
	}
	// Static initialisers (sub_10004A10).
	vm.PTSI(0x1002_2A00, 2100)
	vm.PTSI(0x1002_29F8, 0)
	vm.PTSI(0x1002_29FC, 0)
	// The interface structure: +20 is intF.
	vm.PTSI(PTIface+20, int32(PTFBase))
	vm.PTConstruct()
	// Scripts call PT00 without a separate graphics bridge. Install the
	// actor overrides here so its ordinary DLL entry point uses each class.
	vm.PTBridgeSpawnActors()
	return vm, nil
}

// PTConstruct builds the 20 actors and the DLL's holder objects. It is the
// constructor half of PTLoad, split out so the memory model can be tested
// without a real DLL.
func (vm *PTVM) PTConstruct() {
	// Actor classes by vtable, and their object sizes.
	classes := [...]struct {
		vtable uint32
		size   uint32
	}{
		{0x1001_C260, 0x4E4},
		{0x1001_C23C, 0x4E4},
		{0x1001_C218, 0x4E4},
		{0x1001_C1F4, 0x4E4},
		{0x1001_C1D0, 0x4E4},
		{0x1001_C1AC, 0x4E4},
		{0x1001_C548, 0x4E4},
		{0x1001_C188, 0x4F4},
		{0x1001_C164, 0x4F4},
		{0x1001_C140, 0x4E4},
		{0x1001_C11C, 0x4F0},
	}
	for i, class := range classes {
		object := vm.PTAlloc(class.size)
		vm.PTSI(object, int32(class.vtable))
		actor := &PTBase{VM: vm, Index: int32(i), Addr: object}
		if i == 6 {
			actor.PTInit()
		}
		vm.actors[i] = actor
		vm.PTSI(PTActors+4*uint32(i), int32(object))
	}
	for i := uint32(11); i < PTActorCount; i++ {
		object := vm.PTAlloc(0x4E4)
		vm.PTSI(object, int32(0x1001_C0F8))
		vm.actors[i] = &PTBase{VM: vm, Index: int32(i), Addr: object}
		vm.PTSI(PTActors+4*i, int32(object))
	}
	vm.PTSI(PTHolder, int32(PTIface))
	// Objects that keep a pointer to the holder.
	for _, object := range []uint32{0x1002_29E0, 0x1002_2490, 0x1002_24F8} {
		vm.PTSI(object, int32(PTHolder))
	}
	// The ball keeps it at +1200.
	vm.PTSI(PTBall+1200, int32(PTHolder))
	// Objects that keep intF itself.
	for _, object := range []uint32{
		PTField,
		0x1002_24FC,
		0x1002_29D0,
		0x1002_29E8,
		0x1002_24F4,
		0x1002_2498,
	} {
		vm.PTSI(object, int32(PTFBase))
	}
	for i := uint32(0); i < PTActorCount; i++ {
		vm.PTF10004A70(vm.PTActorAddr(i), int32(i))
	}
}

// PTAlloc is operator new on the DLL heap.
func (vm *PTVM) PTAlloc(size uint32) uint32 {
	object := vm.heapTop
	vm.heapTop = (vm.heapTop + size + 15) &^ 15
	if vm.heapTop > PTIface {
		panic("PT00: heap exhausted")
	}
	return object
}

// PTActorAddr is the pointer of actor index in the DLL's actor table.
func (vm *PTVM) PTActorAddr(index uint32) uint32 {
	return vm.PTP(PTActors + 4*index)
}

// PTActorAt finds the Go actor for an object address.
func (vm *PTVM) PTActorAt(object uint32) PTActor {
	for _, actor := range vm.actors {
		if actor != nil && actor.PTObject() == object {
			return actor
		}
	}
	return nil
}

// ---- memory --------------------------------------------------------------

// PTOffset converts an address into an index into mem, like Pt00::offset.
func (vm *PTVM) PTOffset(address, length uint32) (uint32, bool) {
	if address < PTImageStart {
		return 0, false
	}
	end := address + length
	if end < address || end > PTMemoryEnd {
		return 0, false
	}
	return address - PTImageStart, true
}

// PTI reads an i32 word; unmapped addresses read as zero, as in the Rust port.
func (vm *PTVM) PTI(address uint32) int32 {
	at, ok := vm.PTOffset(address, 4)
	if !ok {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(vm.mem[at : at+4]))
}

// PTP reads a pointer-valued word.
func (vm *PTVM) PTP(address uint32) uint32 {
	return uint32(vm.PTI(address))
}

// PTSI writes an i32 word.
func (vm *PTVM) PTSI(address uint32, value int32) {
	at, ok := vm.PTOffset(address, 4)
	if !ok {
		return
	}
	binary.LittleEndian.PutUint32(vm.mem[at:at+4], uint32(value))
}

// PTAdd adds to a word (wrapping, like the DLL's 32-bit arithmetic).
func (vm *PTVM) PTAdd(address uint32, value int32) {
	vm.PTSI(address, vm.PTI(address)+value)
}

// PTB reads a byte.
func (vm *PTVM) PTB(address uint32) byte {
	at, ok := vm.PTOffset(address, 1)
	if !ok {
		return 0
	}
	return vm.mem[at]
}

// PTSB writes a byte.
func (vm *PTVM) PTSB(address uint32, value byte) {
	at, ok := vm.PTOffset(address, 1)
	if !ok {
		return
	}
	vm.mem[at] = value
}

// PTD reads an f64 stored as two little-endian words.
func (vm *PTVM) PTD(address uint32) float64 {
	lo := uint64(uint32(vm.PTI(address)))
	hi := uint64(uint32(vm.PTI(address + 4)))
	return math.Float64frombits(lo | (hi << 32))
}

// PTSd writes an f64 as two little-endian words.
func (vm *PTVM) PTSd(address uint32, value float64) {
	bits := math.Float64bits(value)
	vm.PTSI(address, int32(uint32(bits)))
	vm.PTSI(address+4, int32(uint32(bits>>32)))
}

// PTFill fills a range with a byte.
func (vm *PTVM) PTFill(address, length uint32, value byte) {
	at, ok := vm.PTOffset(address, length)
	if !ok {
		return
	}
	for i := at; i < at+length; i++ {
		vm.mem[i] = value
	}
}

// PTF reads intF[index].
func (vm *PTVM) PTF(index uint32) int32 {
	return vm.PTI(PTFBase + 4*index)
}

// PTSF writes intF[index].
func (vm *PTVM) PTSF(index uint32, value int32) {
	vm.PTSI(PTFBase+4*index, value)
}

// PTWriteF copies RealLive's intF in before a call.
func (vm *PTVM) PTWriteF(values []int32) {
	for i, value := range values {
		if i >= PTFLen {
			break
		}
		vm.PTSF(uint32(i), value)
	}
}

// PTReadF copies intF back out after a call.
func (vm *PTVM) PTReadF(values []int32) {
	for i := range values {
		if i >= PTFLen {
			break
		}
		values[i] = vm.PTF(uint32(i))
	}
}

// PTRand is MSVC rand().
func (vm *PTVM) PTRand() int32 {
	vm.holdrand = vm.holdrand*214013 + 2531011
	return int32((vm.holdrand >> 16) & 0x7fff)
}

// ---- actor interface -----------------------------------------------------

// PTActor is the Go form of an actor's vtable plus the non-virtual entry
// points the Rust port calls directly.
//
// PTVcall maps vtable byte offsets to methods: 8 PTReset, 12 PTUpdate,
// 16 PTIdle, 20 PTSetState, 24 PTBallIncoming, 28 PTRun, 32 PTAnimate.
// PTBind is slot 1 (sub_10004A70), PTInit is sub_1000CAE0 and PTCommand is
// sub_1000CB40; PTSetPattern stands for sub_10008A50/sub_1000AE10.
type PTActor interface {
	PTObject() uint32
	PTInit()
	PTCommand()
	PTBind(index int32)
	PTReset()
	PTUpdate()
	PTIdle()
	PTSetState(state, arg int32)
	PTBallIncoming()
	PTRun()
	PTAnimate()
	PTSetPattern(actor, set int32)
	PTData() *gfx.ObjectData
	PTDrawOps(now uint64) []gfx.DrawOp
}

// PTBase is the base actor class of base.rs: every slot it defines works on
// the actor object in PT memory. Actor-specific classes embed it and override
// PTRun/PTAnimate/PTSetPattern/PTInit/PTCommand.
type PTBase struct {
	VM    *PTVM
	Index int32
	// Addr is the actor object in the DLL's memory.
	Addr uint32
	// Sprite is the bitmap state the actor would draw. PTDrawOps turns it
	// into DrawOps; nil means the actor is not drawn.
	Sprite *gfx.ObjectData
}

var _ PTActor = (*PTBase)(nil)

// PTObject returns the actor's address in PT memory.
func (b *PTBase) PTObject() uint32 { return b.Addr }

// PTData returns the actor's sprite description.
func (b *PTBase) PTData() *gfx.ObjectData { return b.Sprite }

// PTInit is sub_1000CAE0: class-specific construction of an actor. The
// classes live in the actors module, so the base does nothing.
func (b *PTBase) PTInit() {}

// PTCommand is sub_1000CB40: the actor-specific part of DLL call 100.
func (b *PTBase) PTCommand() {}

// PTSetPattern is sub_10008A50 (actor 1) / sub_1000AE10 (the others): pick a
// cut-in pattern set. The actor knows which of the two it is.
func (b *PTBase) PTSetPattern(actor, set int32) {}

// PTBind is slot 1 (sub_10004A70): binds the actor to intF and its record.
func (b *PTBase) PTBind(index int32) { b.VM.PTF10004A70(b.Addr, index) }

// PTReset is slot 2 (sub_10004AB0): resets the delayed action and timer.
func (b *PTBase) PTReset() { b.VM.PTF10004AB0(b.Addr) }

// PTUpdate is slot 3 (sub_10004DF0): one frame of an actor.
func (b *PTBase) PTUpdate() { b.VM.PTF10004DF0(b.Addr) }

// PTIdle is slot 4 (sub_10005010): back to the idle state.
func (b *PTBase) PTIdle() { b.VM.PTF10005010(b.Addr) }

// PTSetState is slot 5 (sub_10005050): enters a state with a parameter.
func (b *PTBase) PTSetState(state, arg int32) { b.VM.PTF10005050(b.Addr, state, arg) }

// PTBallIncoming is slot 6 (sub_10004EF0): is the ball coming this way?
func (b *PTBase) PTBallIncoming() { b.VM.PTF10004EF0(b.Addr) }

// PTRun is slot 7, overridden by the actor classes.
func (b *PTBase) PTRun() {}

// PTAnimate is slot 8, overridden by the actor classes.
func (b *PTBase) PTAnimate() {}

// PTDrawOps describes the actor's sprite at its projected position. The DLL
// draws the actor itself; gfx.DrawOp is the reduced Go form of that drawing
// (see the file comment).
func (b *PTBase) PTDrawOps(now uint64) []gfx.DrawOp {
	if b.VM == nil || b.Sprite == nil {
		return nil
	}
	pattern := b.VM.PTR(b.Addr, 80)
	region := gfx.RegionOf(b.Sprite.Image, pattern)
	if region.Rect.Empty() {
		return nil
	}
	x := b.VM.PTR(b.Addr, 28)
	y := b.VM.PTR(b.Addr, 32)
	z := b.VM.PTR(b.Addr, 36)
	screenX, screenY := b.VM.PTProject(x, y, z)
	image := b.Sprite.Image
	return []gfx.DrawOp{{
		X:     screenX,
		Y:     screenY,
		W:     region.Rect.W,
		H:     region.Rect.H,
		Src:   region.Rect,
		Image: &image,
		Alpha: 255,
		Order: z,
		Layer: b.Index,
		Kind:  gfx.DrawOpImage,
	}}
}

// PTProject applies the fixed camera of sub_10002710 to a world point
// without writing the intF projection slots.
func (vm *PTVM) PTProject(x, y, z int32) (int32, int32) {
	m := PTRotateZ(&PTIdentity, 0.0)
	m = PTRotateY(&m, 0.0)
	m = PTRotateX(&m, -0.4363323129861111)
	v := PTTransform(&m, [3]float64{float64(x), float64(y) - 2000.0, float64(z) - 1000.0})
	if v[2] == 0.0 {
		return 0, 0
	}
	return 620 - PTFtol(v[0]*-850.0/v[2]), 176 - PTFtol(v[1]*400.0/v[2])
}

// ---- virtual calls -------------------------------------------------------

// PTVcall calls slot offset/4 of object's vtable. The C++ classes have more
// slots than base.rs implements; unknown slots do nothing, just as the
// actors module's overrides would be needed to handle them.
func (vm *PTVM) PTVcall(object, offset uint32, a, b int32) int32 {
	actor := vm.PTActorAt(object)
	if actor == nil {
		return 0
	}
	switch offset {
	case 8:
		actor.PTReset()
	case 12:
		actor.PTUpdate()
	case 16:
		actor.PTIdle()
	case 20:
		actor.PTSetState(a, b)
	case 24:
		actor.PTBallIncoming()
	case 28:
		actor.PTRun()
	case 32:
		actor.PTAnimate()
	}
	return 0
}

// ---- entry point ---------------------------------------------------------

// PTCall is reallive_dll_func_call. It returns 1, as the DLL does.
func (vm *PTVM) PTCall(function, a2, a3, a4, a5 int32) int32 {
	actor := func(n int32) (uint32, bool) {
		if n >= 0 && n < int32(PTActorCount) {
			return vm.PTActorAddr(uint32(n)), true
		}
		return 0, false
	}
	switch function {
	case 10:
		vm.PTF10002710(a2, a3, a4, a5)
	case 11:
		vm.PTF10002710(a2/2, a3, a4, a5)
	case 12:
		vm.PTF10002990(a2, a3, a4, a5)
	case 30:
		vm.PTF10002A30()
	case 31:
		vm.PTF10002CD0()
	case 50:
		vm.PTF10003B50()
	case 60:
		vm.PTF10004310(a2, a3, nil)
	case 61:
		vm.PTF10004400(a2, a3, a4 == 1)
	case 70:
		if object, ok := actor(a2); ok {
			vm.PTVcall(object, 8, 0, 0)
		}
	case 71:
		if object, ok := actor(a2); ok {
			vm.PTVcall(object, 12, 0, 0)
		}
	case 72:
		if object, ok := actor(a2); ok {
			vm.PTF10004AD0(object)
		}
	case 100:
		// sub_1000CB40 applies directly to actor 0, whose own vtable
		// supplies the state transition.
		vm.PTVcall(vm.PTActorAddr(0), 20, 1, 0)
	case 101:
		object := vm.PTActorAddr(0)
		vm.PTVcall(object, 20, 2, 0)
	case 102:
		object := vm.PTActorAddr(0)
		vm.PTVcall(object, 20, 11, 0)
	case 103:
		object := vm.PTActorAddr(0)
		vm.PTVcall(object, 20, 4, 0)
	case 190:
		object := vm.PTActorAddr(9)
		vm.PTVcall(object, 20, 2, 0)
	case 900:
		vm.PTF100135A0()
	case 901:
		vm.PTF10013600()
	case 910:
		vm.PTF10013A20()
	case 911:
		vm.PTF10013AF0()
	case 920:
		vm.PTF10013BF0()
	case 921:
		vm.PTF10013D10()
	case 930:
		vm.PTF10013FF0()
	case 931:
		vm.PTF10014000()
	}
	return 1
}

// ---- projection (calls 10-12) --------------------------------------------

// PTF10002710 is sub_10002710: projects (x, 0, z) to the screen
// (F[1900..=1902]) and gives the screen heights of y = y0 and y = y1
// (F[1903], F[1904]).
func (vm *PTVM) PTF10002710(x, y0, z, y1 int32) {
	m := PTRotateZ(&PTIdentity, 0.0)
	m = PTRotateY(&m, 0.0)
	m = PTRotateX(&m, -0.4363323129861111)
	project := func(y int32) [3]float64 {
		v := [3]float64{float64(x), float64(y) - 2000.0, float64(z) - 1000.0}
		return PTTransform(&m, v)
	}
	v := project(0)
	sy := PTFtol(v[1] * 400.0 / v[2])
	depth := PTFtol(v[2])
	vm.PTSF(1900, 620-PTFtol(v[0]*-850.0/v[2]))
	vm.PTSF(1901, 176-sy)
	vm.PTSF(1902, depth)
	v = project(y0)
	base := vm.PTF(1901)
	vm.PTSF(1903, 176-PTFtol(v[1]*400.0/v[2])-base)
	v = project(y1)
	vm.PTSF(1904, 176-PTFtol(v[1]*400.0/v[2])-base)
}

// PTF10002990 is sub_10002990: the overhead map projection.
func (vm *PTVM) PTF10002990(a2, a3, a4, a5 int32) {
	vm.PTSF(1902, 0)
	vm.PTSF(1900, a2/10+1300)
	vm.PTSF(1901, 1100-a4/10)
	vm.PTSF(1903, a3/-10)
	vm.PTSF(1904, a5/-10)
}

// ---- the ball (calls 30/31) ----------------------------------------------

// PTF10002A30 is sub_10002A30: clears both ball records and the prediction.
func (vm *PTVM) PTF10002A30() {
	vm.PTSF(210, 0)
	for i := uint32(220); i <= 246; i++ {
		vm.PTSF(i, 0)
	}
	vm.PTSF(221, 255)
	for i := uint32(250); i <= 280; i++ {
		vm.PTSF(i, 0)
	}
	vm.PTSF(251, 255)
	vm.PTFill(PTBall, 0x4B0, 0)
	vm.PTSB(PTBall+1204, 0)
	vm.PTSI(PTBall+1208, 0)
	vm.PTSI(PTBall+1212, 0)
}

// PTF10002BD0 is sub_10002BD0: throws the ball (record F[250]) from
// (x, y, z) in direction (dx, dy, dz)/1000 at speed, rising at lift.
func (vm *PTVM) PTF10002BD0(x, y, z, dx, dy, dz, speed, lift int32) {
	r := uint32(250)
	vm.PTSF(r, 1)
	vm.PTSF(r+1, 255)
	vm.PTSF(r+2, 0)
	for _, base := range []uint32{r + 3, r + 6, r + 9} {
		vm.PTSF(base, x)
		vm.PTSF(base+1, y)
		vm.PTSF(base+2, z)
	}
	vm.PTSF(r+12, dx)
	vm.PTSF(r+13, dy)
	vm.PTSF(r+14, dz)
	vm.PTSF(r+15, speed)
	px, py, pz := vm.PTF(r+6), vm.PTF(r+7), vm.PTF(r+8)
	vm.PTSF(r+21, 0)
	vm.PTSF(r+22, 0)
	vm.PTSF(r+16, 2000*(5*px))
	vm.PTSF(r+17, 10000*py)
	vm.PTSF(r+20, lift)
	vm.PTSF(r+18, 10000*pz)
	vm.PTSF(r+19, vm.PTF(r+4))
	for i := uint32(23); i <= 27; i++ {
		vm.PTSF(r+i, 0)
	}
	vm.PTFill(PTBall, 0x4B0, 0)
}

// PTF10002CD0 is sub_10002CD0: advances the ball by one frame.
func (vm *PTVM) PTF10002CD0() {
	vm.PTF10002E20()
	state := vm.PTF(210)
	if state == 1 {
		if vm.PTF(228) < 1500 {
			vm.PTSF(210, 0)
			vm.PTSF(20, 3)
		}
	} else if state == 2 && vm.PTB(PTBall+1204) == 0 {
		// A fielder holding the ball?
		held := false
		for n := uint32(0); n < 20; n++ {
			if vm.PTF(1006+40*n) == 2 {
				held = true
				break
			}
		}
		if vm.PTI(0x1002_29DC) == 0 && !held {
			limit := int32(12000)
			if vm.PTF(76) == 7 {
				limit = 2000
			}
			away := int64(PTDistance(0.0, 2000.0, float64(vm.PTF(256)), float64(vm.PTF(258))))
			if vm.PTF(265) == 0 || away > int64(limit) || vm.PTF(258) < 1000 {
				vm.PTF10003B10()
			}
		}
	}
	if vm.PTB(PTBall+1204) == 0 {
		return
	}
	count := vm.PTI(PTBall+1212) + 1
	vm.PTSI(PTBall+1212, count)
	if count == vm.PTI(PTBall+1208)-30 {
		vm.PTSF(30, 7)
	}
	if vm.PTI(PTBall+1212) >= vm.PTI(PTBall+1208) {
		vm.PTF10003AE0()
		vm.PTSB(PTBall+1204, 0)
		vm.PTSI(PTBall+1208, 0)
		vm.PTSI(PTBall+1212, 0)
	}
}

// PTF10002E20 is sub_10002E20.
func (vm *PTVM) PTF10002E20() {
	switch vm.PTF(210) {
	case 1:
		vm.PTF10002E50()
	case 2:
		vm.PTF10003180()
	}
}

// PTF10002E50 is sub_10002E50: the pitch in flight (record F[220]),
// mirrored into F[250].
func (vm *PTVM) PTF10002E50() {
	bounced := vm.PTF10002EC0(PTFBase + 880)
	if bounced {
		v := vm.PTF(220 + 23)
		if v > 10 && vm.PTF(220) == 1 {
			vm.PTF10014040(1, 10*v-10)
		}
	}
	vm.PTF10003140(PTFBase+880, PTFBase+1000)
}

// PTF10002EC0 is sub_10002EC0: moves a pitched ball; true when it bounced.
func (vm *PTVM) PTF10002EC0(a2 uint32) bool {
	at := func(i uint32) uint32 { return a2 + 4*i }
	bounced := false
	v4 := vm.PTI(at(15))
	v5 := vm.PTI(at(19))
	vm.PTSI(at(9), vm.PTI(at(6)))
	vm.PTSI(at(10), vm.PTI(at(7)))
	vm.PTSI(at(11), vm.PTI(at(8)))
	v6 := v4*vm.PTI(at(12))/100 + v5
	v7 := v4*vm.PTI(at(14))/100 + vm.PTI(at(21))
	vm.PTSI(at(19), v6)
	vm.PTSI(at(16), v6)
	v8 := v6 / 100
	vm.PTSI(at(21), v7)
	vm.PTSI(at(18), v7)
	hi := v7 / 100
	vm.PTSI(at(6), v8)
	vm.PTSI(at(8), v7/100)
	// Breaking pitches, by type (F[500]).
	kind := vm.PTF(500)
	if kind == 2 || kind == 3 {
		d := float64(v7/100) - 3000.0
		bend := PTFtol(60.0 - d*d*0.00005999999999999999)
		x := v8
		if kind == 2 {
			x = v8 - bend
		} else {
			x = bend + v8
		}
		hi = v7 / 100
		vm.PTSI(at(6), x)
	}
	kind = vm.PTF(500)
	if kind == 4 || kind == 5 {
		var bend int32
		if hi <= 2000 {
			bend = (hi - 2000) / 2
		} else {
			q := 4000.0 - float64((hi-4000)*(hi-4000))*0.0005 - 3000.0
			bend = PTFtol(30.0 - q*q*0.00003)
		}
		x := vm.PTI(at(6))
		if kind == 4 {
			vm.PTSI(at(6), x-bend)
		} else {
			vm.PTSI(at(6), bend+x)
		}
	}
	if vm.PTF(500) == 6 {
		jitter := vm.PTRand()%40 - 20
		vm.PTAdd(at(6), jitter)
		jitter = vm.PTRand()%40 - 20
		vm.PTAdd(at(8), jitter)
	}
	v16 := vm.PTI(at(23))
	v17 := vm.PTI(at(24)) + 1
	vm.PTSI(at(24), v17)
	vm.PTSI(at(25), 0)
	height := float64(v17*v16) - float64(v17)*float64(v17)*0.3 + float64(vm.PTI(at(22)))
	if height < 0.0 {
		height = 0.0
		slow := 2 * (-4 - v16/20)
		speed := vm.PTI(at(15)) + slow
		vm.PTSI(at(15), speed)
		if speed < 0 {
			vm.PTSI(at(15), 0)
		}
		vm.PTSI(at(22), 0)
		vm.PTSI(at(23), PTFtol(-(float64(v16) - float64(v17-1)*0.6)))
		vm.PTSI(at(24), 0)
		v := PTFtol(float64(vm.PTI(at(23))) * 0.7)
		vm.PTSI(at(23), v)
		if v < 0 {
			vm.PTSI(at(23), 0)
		}
		bounced = true
	}
	vm.PTSI(at(7), PTFtol(height))
	return bounced
}

// PTF10003140 is sub_10003140: copies the pitch record into the ball record
// (x doubled).
func (vm *PTVM) PTF10003140(from, to uint32) {
	vm.PTSI(to+24, 2*vm.PTI(from+24))
	vm.PTSI(to+28, vm.PTI(from+28))
	vm.PTSI(to+32, vm.PTI(from+32))
	vm.PTSI(to+36, 2*vm.PTI(from+36))
	vm.PTSI(to+40, vm.PTI(from+40))
	vm.PTSI(to+44, vm.PTI(from+44))
	vm.PTSI(to, vm.PTI(from))
}

// PTF10003180 is sub_10003180: the batted ball (record F[250]).
func (vm *PTVM) PTF10003180() {
	record := PTFBase + 1000
	fence := PTFBase + 1640
	oldLift := vm.PTF(270)
	var flags [5]byte
	vm.PTF10003280(record, fence, true, &flags)
	if flags[3] != 0 {
		vm.PTF10014040(4, 255)
	} else if flags[4] != 0 {
		vm.PTF10014040(5, 255)
	} else if flags[0] != 0 {
		if flags[1] != 0 {
			v := vm.PTI(record + 80)
			if v > 30 && vm.PTI(record) == 1 {
				vm.PTF10014040(2, v-30)
			}
		} else if flags[2] != 0 {
			if oldLift > 30 {
				vm.PTF10014040(3, oldLift-30)
				vm.PTSI(record+116, 1)
			}
		} else {
			v := vm.PTI(record + 80)
			if v > 30 && vm.PTI(record) == 1 {
				vm.PTF10014040(1, v-30)
			}
		}
	}
	vm.PTF10003460(record, fence)
	vm.PTF100035F0(PTFBase+880, record)
}

// PTF10003280 is sub_10003280: moves a batted ball one frame. flags receives
// bounced, on the slope, a fence hit, over the fence (home run) and out of the
// ground.
func (vm *PTVM) PTF10003280(a2, fence uint32, collide bool, flags *[5]byte) {
	at := func(i uint32) uint32 { return a2 + 4*i }
	v6 := vm.PTI(at(18))
	vm.PTSI(at(9), vm.PTI(at(6)))
	vm.PTSI(at(10), vm.PTI(at(7)))
	vm.PTSI(at(11), vm.PTI(at(8)))
	speed := vm.PTI(at(15))
	x16 := speed*vm.PTI(at(12)) + vm.PTI(at(16))
	z18 := speed*vm.PTI(at(14)) + v6
	vm.PTSI(at(16), x16)
	vm.PTSI(at(18), z18)
	x := x16 / 10000
	z := z18 / 10000
	vm.PTSI(at(6), x)
	vm.PTSI(at(8), z)
	var slopeFlags [2]bool
	vm.PTF10004310(x, z, &slopeFlags)
	flags[1] = PTBoolByte(slopeFlags[0])
	flags[2] = PTBoolByte(slopeFlags[1])
	ground := vm.PTF(320)
	vm.PTSI(at(22), ground)
	if collide {
		vm.PTF10003640(a2, fence, flags, &ground)
		vm.PTF100038F0(a2, fence, flags)
	}
	lift := vm.PTI(at(20))
	t := vm.PTI(at(21)) + 1
	vm.PTSI(at(21), t)
	height := (float64(t*lift)-float64(t)*float64(t)*6.0)*0.1 + float64(vm.PTI(at(19)))
	floor := float64(ground)
	if height < floor {
		vm.PTSI(at(19), ground)
		if flags[3] == 0 {
			height = floor
		}
		if flags[1] == 1 {
			vm.PTAdd(at(15), 2*(-4-lift/20))
		} else if flags[1] == 0 {
			vm.PTAdd(at(15), -4-lift/20)
		}
		if vm.PTI(at(15)) < 0 {
			vm.PTSI(at(15), 0)
		}
		bounce := PTFtol(-(float64(lift) - float64(t-1)*12.0))
		v := PTFtol(float64(bounce) * 0.7)
		vm.PTSI(at(20), v)
		if v < 0 {
			vm.PTSI(at(20), 0)
		}
		if flags[2] == 1 {
			vm.PTSI(at(20), 0)
			vm.PTSI(at(15), 0)
			vm.PTSI(at(0), 0)
		}
		vm.PTSI(at(21), 0)
		flags[0] = 1
	}
	vm.PTSI(at(7), PTFtol(height))
}

// PTF10003460 is sub_10003460: predicts 100 frames of the batted ball into
// the ball object and computes where it will land (F[273..=277]).
func (vm *PTVM) PTF10003460(a2, fence uint32) {
	// Simulate on copies, as the DLL does (31 words of the record, 7 words
	// of the fence state).
	var record [31]int32
	for i := range record {
		record[i] = vm.PTI(a2 + 4*uint32(i))
	}
	var fenceCopy [7]int32
	for i := range fenceCopy {
		fenceCopy[i] = vm.PTI(fence + 4*uint32(i))
	}
	// Work in scratch memory (the heap end) to reuse the same code.
	scratch := PTHeap + 0xF000
	scratchFence := scratch + 0x100
	for i, v := range record {
		vm.PTSI(scratch+4*uint32(i), v)
	}
	for i, v := range fenceCopy {
		vm.PTSI(scratchFence+4*uint32(i), v)
	}
	var flags [5]byte
	for step := uint32(0); step < 100; step++ {
		vm.PTF10003280(scratch, scratchFence, true, &flags)
		point := PTBall + 12*step
		vm.PTSI(point, vm.PTI(scratch+24))
		vm.PTSI(point+4, vm.PTI(scratch+28))
		vm.PTSI(point+8, vm.PTI(scratch+32))
	}
	at := func(i uint32) uint32 { return a2 + 4*i }
	v8 := float64(vm.PTI(at(20)))
	v9 := vm.PTI(at(22))
	drop := 2 * (5 * (vm.PTI(at(19)) - v9))
	disc := v8*v8 - float64(drop)*-24.0
	var t float64
	if disc < 0.0 {
		t = v8 * 0.1666666666666667
	} else {
		root := math.Sqrt(disc)
		a := (-v8 - root) * -0.08333333333333333
		b := (root - v8) * -0.08333333333333333
		if a <= b {
			t = b
		} else {
			t = a
		}
	}
	v14 := vm.PTI(at(21))
	speed := vm.PTI(at(15))
	frames := PTFtol(t) - v14
	travel := speed * frames
	angle := math.Atan2(t*12.0-v8, float64(speed))
	vm.PTSI(at(26), frames)
	vm.PTSI(at(24), v9)
	x := vm.PTI(at(16)) + travel*vm.PTI(at(12))
	vm.PTSI(at(23), x/10000)
	z := vm.PTI(at(18)) + travel*vm.PTI(at(14))
	vm.PTSI(at(25), z/10000)
	vm.PTSI(at(27), PTFtol(angle*57.29577951471995))
}

// PTF100035F0 is sub_100035F0: copies the ball record back into the pitch
// record.
func (vm *PTVM) PTF100035F0(to, from uint32) {
	vm.PTSI(to+24, vm.PTI(from+24)/2)
	vm.PTSI(to+28, vm.PTI(from+28))
	vm.PTSI(to+32, vm.PTI(from+32))
	vm.PTSI(to+36, vm.PTI(from+36)/2)
	vm.PTSI(to+40, vm.PTI(from+40))
	vm.PTSI(to+44, vm.PTI(from+44))
	vm.PTSI(to, vm.PTI(from))
}

// PTReflect reflects the ball's horizontal motion off a surface through
// fence (shared by the fence and the net).
func (vm *PTVM) PTReflect(a1, fence uint32) bool {
	v12 := vm.PTI(a1 + 24)
	v29 := float64(vm.PTI(a1+12) - v12)
	v30 := float64(vm.PTI(a1+20) - vm.PTI(a1+32))
	v28 := float64(v12 - vm.PTI(fence))
	v27 := float64(vm.PTI(a1+32) - vm.PTI(fence+8))
	PTNormalize(&v29, &v30)
	PTNormalize(&v28, &v27)
	dot := v27*v30 + v28*v29
	if dot < 0.0 {
		return false
	}
	rx := dot*v28 + dot*v28 - v29
	rz := dot*v27 + dot*v27 - v30
	PTNormalize(&rx, &rz)
	vm.PTSI(a1+12, vm.PTI(a1+24))
	vm.PTSI(a1+16, vm.PTI(a1+28))
	vm.PTSI(a1+20, vm.PTI(a1+32))
	vm.PTSI(a1+48, PTFtol(rx*1000.0))
	vm.PTSI(a1+52, 0)
	vm.PTSI(a1+56, PTFtol(rz*1000.0))
	vm.PTSI(a1+60, PTFtol(float64(vm.PTI(a1+60))*0.75))
	return true
}

// PTF10003640 is sub_10003640: the outfield fence.
func (vm *PTVM) PTF10003640(a1, fence uint32, flags *[5]byte, ground *int32) {
	if vm.PTI(fence+12) == 1 {
		n := vm.PTI(fence+20) + 1
		vm.PTSI(fence+20, n)
		if n > 60 {
			vm.PTSI(fence+12, 0)
			vm.PTSI(fence+20, 0)
		}
		return
	}
	dx := float64(vm.PTI(a1+24) - vm.PTI(fence))
	dy := float64(vm.PTI(a1+28) - vm.PTI(fence+4))
	dz := float64(vm.PTI(a1+32) - vm.PTI(fence+8))
	r := math.Sqrt(dz*dz + dx*dx)
	hit := (r < 460.0 && dy >= 700.0 && dy < 900.0) ||
		(r < 410.0 && dy >= 900.0 && dy < 1100.0) ||
		(r < 330.0 && dy >= 1100.0 && dy < 1300.0) ||
		(r < 180.0 && dy >= 1300.0 && dy < 1500.0)
	if hit {
		flags[3] = 1
	}
	if flags[3] != 1 {
		if flags[3] == 0 {
			vm.PTSI(fence+12, 0)
			vm.PTSI(fence+20, 0)
		}
		return
	}
	vm.PTReflect(a1, fence)
	*ground = vm.PTI(a1 + 28)
	vm.PTSI(fence+12, 1)
	vm.PTSI(fence+20, 0)
}

// PTF100038F0 is sub_100038F0: the backstop net.
func (vm *PTVM) PTF100038F0(a1, fence uint32, flags *[5]byte) {
	if vm.PTI(fence+16) == 1 {
		n := vm.PTI(fence+24) + 1
		vm.PTSI(fence+24, n)
		if n > 60 {
			vm.PTSI(fence+16, 0)
			vm.PTSI(fence+24, 0)
		}
		return
	}
	dx := float64(vm.PTI(a1+24) - vm.PTI(fence))
	dz := float64(vm.PTI(a1+32) - vm.PTI(fence+8))
	if math.Sqrt(dz*dz+dx*dx) < 100.0 &&
		float64(vm.PTI(a1+28)-vm.PTI(fence+4)) < 700.0 {
		flags[4] = 1
	}
	if flags[4] != 1 {
		if flags[4] == 0 {
			vm.PTSI(fence+16, 0)
			vm.PTSI(fence+24, 0)
		}
		return
	}
	if vm.PTReflect(a1, fence) {
		vm.PTSI(fence+16, 1)
		vm.PTSI(fence+24, 0)
	}
}

// PTF10003AE0 is sub_10003AE0: the play is over.
func (vm *PTVM) PTF10003AE0() {
	vm.PTSF(20, 3)
	vm.PTSF(210, 0)
	vm.PTF10004550(0, false)
}

// PTF10003B10 is sub_10003B10: the ball is dead; the play ends in 120
// frames.
func (vm *PTVM) PTF10003B10() {
	vm.PTSB(PTBall+1204, 1)
	vm.PTSI(PTBall+1208, 120)
	vm.PTSI(PTBall+1212, 0)
	vm.PTSF(252, 0)
}

// ---- the bat (call 50) ---------------------------------------------------

// PTF10003B50 is sub_10003B50: does the swing (F[620..=626]) meet the pitch?
func (vm *PTVM) PTF10003B50() {
	v36 := float64(vm.PTF(229))
	v29 := float64(vm.PTF(231))
	v32 := float64(vm.PTF(226))
	v41 := float64(vm.PTF(228))
	v39 := float64(vm.PTF(624))
	angle := (v39 + 2700.0) * 0.001745329251944444
	v27 := float64(vm.PTF(620))
	v31 := float64(vm.PTF(622))
	v34 := math.Cos(angle)*150.0 + v27
	v4 := math.Sin(angle)*150.0 + v31
	v5 := v32 - v27
	v42 := v41 - v31
	reach := math.Sqrt(v42*v42 + v5*v5)
	inArc := false
	if reach >= 50.0 && reach < 150.0 {
		var a float64
		if v5 != 0.0 {
			a = math.Atan(v42 / v5)
			if v5 >= 0.0 {
				a += PTHalfPi
			} else {
				a += PTThreeHalfPi
			}
		} else if v42 < 0.0 {
			a = 0.0
		} else {
			a = PTPi
		}
		a *= 572.9577951471996
		if a >= 0.0 && a < 1800.0 && v39-350.0 < a && a < v39 {
			inArc = true
		}
	}
	v46 := v29 - v41
	v40 := v34 - v27
	v45 := v36 - v32
	v43 := v4 - v31
	if (v4+v46-v31)*v40-(v34+v45-v27)*v43 <= 0.0 || !inArc {
		return
	}
	// Where the ball's path crosses the bat.
	hit, ok := PTLineIntersection([8]float64{v36, v29, v32, v41, v27, v31, v34, v4})
	if !ok {
		return
	}
	v10, v14 := hit.X, hit.Y
	v30 := v14 + v46
	v35 := PTHalfPi
	if v40 != 0.0 {
		v35 = math.Atan(v43 / v40)
	}
	v15 := v10 + v45 - v10
	c, s := math.Cos(-v35), math.Sin(-v35)
	v33 := c*v15 - s*(v30-v14)
	v17 := v15*s + c*(v30-v14)
	var base float64
	if v33 == 0.0 {
		if v17 < 0.0 {
			base = PTThreeHalfPi
		} else {
			base = PTHalfPi
		}
	} else {
		a := math.Atan(v17 / v33)
		switch {
		case v33 >= 0.0 && v17 >= 0.0:
			base = PTHalfPi - a + PTHalfPi
		case v33 >= 0.0 && v17 < 0.0:
			base = PTThreeHalfPi - (PTHalfPi + a)
		case v33 < 0.0 && v17 >= 0.0:
			base = PTHalfPi - (PTHalfPi + a)
		default:
			base = PTHalfPi - a + PTThreeHalfPi
		}
	}
	jitter := float64(vm.PTRand()%400-200) * 0.001745329251944444
	direction := jitter + base + v35
	dx, dz := math.Cos(direction), math.Sin(direction)
	PTNormalize(&dx, &dz)
	vm.PTSF(625, 1)
	vm.PTSF(210, 2)
	vm.PTSF(221, 255)
	vm.PTSF(250, 1)
	vm.PTSF(251, 255)
	vm.PTSF(252, 1)
	vm.PTSF(253, 2*vm.PTF(226))
	vm.PTSF(254, vm.PTF(227))
	vm.PTSF(255, vm.PTF(228))
	for i := uint32(0); i < 3; i++ {
		vm.PTSF(256+i, vm.PTF(253+i))
		vm.PTSF(259+i, vm.PTF(256+i))
	}
	vm.PTSF(262, PTFtol(dx*2000.0))
	vm.PTSF(263, 0)
	vm.PTSF(264, PTFtol(dz*1000.0))
	speed := vm.PTRand()%300 + 300
	vm.PTSF(265, speed)
	vm.PTSF(266, 10000*vm.PTF(256))
	vm.PTSF(267, 10000*vm.PTF(257))
	vm.PTSF(268, 10000*vm.PTF(258))
	vm.PTSF(269, vm.PTF(254))
	lift := vm.PTRand()%200 + 300
	vm.PTSF(270, lift)
	vm.PTSF(271, 0)
	vm.PTSF(272, 0)
	vm.PTSF(280, 0)
	vm.PTFill(PTBall, 0x4B0, 0)
	switch vm.PTF(626) {
	case 1:
		vm.PTSF(270, vm.PTF(270)+300)
		vm.PTF10014040(13, 255)
	case 2:
		vm.PTSF(270, vm.PTF(270)/2)
		vm.PTF10014040(11, 255)
	default:
		vm.PTF10014040(12, 255)
	}
	vm.PTF10004400(1, 0, false)
}

// ---- the field and camera (calls 60/61) ----------------------------------

// PTF10004310 is sub_10004310: ground height at (x, z) -> F[320]. flags
// receives (on the slope, beyond the fence).
func (vm *PTVM) PTF10004310(x, z int32, flags *[2]bool) int32 {
	slope := false
	beyond := false
	var height int32
	if x < 0 {
		d := -z - x/2
		switch {
		case d < 280:
			height = 0
		case d < 1255:
			slope = true
			height = (d - 280) / 3
		default:
			height = 325
		}
	} else {
		d := x/2 - z
		switch {
		case d < 310:
			height = 0
		case d < 1240:
			slope = true
			height = (d - 310) / 3
		case d < 2260:
			height = 310
		case d < 4113:
			slope = true
			height = (3190 - d) / 3
		case d >= 4523:
			beyond = true
			height = -567
		default:
			height = -307
		}
	}
	vm.PTSF(320, height)
	if flags != nil {
		*flags = [2]bool{slope, beyond}
	}
	return vm.PTF(320)
}

// PTF10004400 is sub_10004400: points the camera (F[350..=362]) at target
// mode (1 ball, 3/4 special targets, 10+n actor n).
func (vm *PTVM) PTF10004400(mode, speed int32, force bool) {
	if vm.PTF(351) != 0 && !force {
		return
	}
	vm.PTSF(350, mode)
	vm.PTSF(355, vm.PTF(352))
	vm.PTSF(356, vm.PTF(353))
	vm.PTSF(357, vm.PTF(354))
	vm.PTSF(361, 0)
	vm.PTSF(362, speed)
	for n := int32(0); n < 20; n++ {
		if mode == n+10 {
			record := uint32(1010) + 40*uint32(n)
			vm.PTSF(358, vm.PTF(record))
			vm.PTSF(359, vm.PTF(record+1))
			vm.PTSF(360, vm.PTF(record+2))
		}
	}
	source := int32(-1)
	switch mode {
	case 1:
		source = 256
	case 3:
		source = 1835
	case 4:
		source = 1852
	}
	if source >= 0 {
		vm.PTSF(358, vm.PTF(uint32(source)))
		vm.PTSF(359, vm.PTF(uint32(source+1)))
		vm.PTSF(360, vm.PTF(uint32(source+2)))
	}
}

// PTF10004550 is sub_10004550: points the camera at a random active fielder
// (or, failing that, a random active cat).
func (vm *PTVM) PTF10004550(speed int32, force bool) {
	if vm.PTF(351) != 0 && !force {
		return
	}
	candidates := make([]int32, 0, 11)
	for n := int32(0); n <= 9; n++ {
		if n != 6 && vm.PTF(1000+40*uint32(n)) == 1 {
			candidates = append(candidates, n)
		}
	}
	candidates = append(candidates, -1)
	pick := candidates[int(vm.PTRand())%len(candidates)]
	var target int32
	if pick == -1 {
		cats := make([]int32, 0, 9)
		for n := int32(0); n <= 8; n++ {
			if vm.PTF(1440+40*uint32(n)) == 1 {
				cats = append(cats, n+11)
			}
		}
		if len(cats) == 0 {
			return
		}
		target = cats[int(vm.PTRand())%len(cats)]
	} else {
		target = pick
	}
	vm.PTSF(350, target+10)
	vm.PTSF(355, vm.PTF(352))
	vm.PTSF(356, vm.PTF(353))
	vm.PTSF(357, vm.PTF(354))
	vm.PTSF(361, 0)
	vm.PTSF(362, speed)
}

// PTF10004770 is sub_10004770: is (x, z) within 2000 of the camera?
func (vm *PTVM) PTF10004770(x, _ int32, z int32) bool {
	return PTIntAbs(x-vm.PTF(352)) < 2000 && PTIntAbs(z-vm.PTF(354)) < 2000
}

// ---- sounds --------------------------------------------------------------

// PTF10014040 is sub_10014040: a sound effect for the script (F[50], volume
// F[51]).
func (vm *PTVM) PTF10014040(se, volume int32) {
	vm.PTSF(50, se)
	if volume < 0 {
		volume = 0
	} else if volume > 255 {
		volume = 255
	}
	vm.PTSF(51, volume)
}

// PTF10014080 is sub_10014080: a voice/line for the script (F[48], F[49]).
func (vm *PTVM) PTF10014080(line int32) {
	vm.PTSF(48, line)
	vm.PTSF(49, 150)
}

// PTF100140A0 is sub_100140A0: a cut-in (F[40]).
func (vm *PTVM) PTF100140A0(a2 int32) {
	vm.PTSF(40, a2)
	for i := uint32(42); i <= 45; i++ {
		vm.PTSF(i, 0)
	}
}

// ---- the actor base class ------------------------------------------------

// PTW is word n of an actor object.
func (vm *PTVM) PTW(this, n uint32) int32 { return vm.PTI(this + 4*n) }

// PTSW writes word n of an actor object.
func (vm *PTVM) PTSW(this, n uint32, v int32) { vm.PTSI(this+4*n, v) }

// PTR is the actor's record (this[2]), field at byte off.
func (vm *PTVM) PTR(this, off uint32) int32 { return vm.PTI(vm.PTP(this+8) + off) }

// PTSR writes the actor's record field at byte off.
func (vm *PTVM) PTSR(this, off uint32, v int32) {
	record := vm.PTP(this + 8)
	vm.PTSI(record+off, v)
}

// PTG is intF through the actor (this[1]), field at byte off.
func (vm *PTVM) PTG(this, off uint32) int32 { return vm.PTI(vm.PTP(this+4) + off) }

// PTSG writes intF through the actor.
func (vm *PTVM) PTSG(this, off uint32, v int32) {
	base := vm.PTP(this + 4)
	vm.PTSI(base+off, v)
}

// PTF10004A70 is sub_10004A70 (slot 1): binds the actor to intF and its
// record.
func (vm *PTVM) PTF10004A70(this uint32, index int32) {
	vm.PTSW(this, 1, int32(PTFBase))
	vm.PTSW(this, 3, int32(PTFBase+840))
	vm.PTSW(this, 4, int32(PTFBase+1000))
	vm.PTSW(this, 312, index)
	vm.PTSW(this, 2, int32(PTFBase+32*(5*uint32(index)+125)))
}

// PTF10004AB0 is sub_10004AB0 (slot 2): resets the delayed action and timer.
func (vm *PTVM) PTF10004AB0(this uint32) {
	vm.PTSW(this, 5, 0)
	vm.PTSW(this, 6, 0)
	vm.PTSW(this, 7, 0)
	vm.PTSB(this+32, 0)
	vm.PTSW(this, 9, 0)
	vm.PTSW(this, 10, 0)
	vm.PTSW(this, 311, 0)
}

// PTF10004AD0 is sub_10004AD0 (call 72): the fielding position for the
// actor's position number (record[2]).
func (vm *PTVM) PTF10004AD0(this uint32) {
	var position [3]int32
	hasPosition := true
	switch vm.PTR(this, 8) {
	case -1:
		position = [3]int32{0, 0, 0}
	case 0:
		position = [3]int32{0, 0, 4050}
	case 1:
		position = [3]int32{0, 0, 1500}
	case 2:
		position = [3]int32{4000, 0, 4000}
	case 3:
		position = [3]int32{2000, 0, 6000}
	case 4:
		position = [3]int32{-4000, 0, 4000}
	case 5:
		position = [3]int32{-2000, 0, 6000}
	case 6:
		position = [3]int32{4500, 0, 7000}
	case 7:
		position = [3]int32{0, 0, 8000}
	case 8:
		position = [3]int32{-4500, 0, 7000}
	case 9:
		position = [3]int32{6000, 0, 3500}
	case 10:
		position = [3]int32{-6000, 0, 3500}
	case 11:
		position = [3]int32{-7000, 0, 5000}
	case 12:
		position = [3]int32{7000, 0, 5000}
	case 13:
		position = [3]int32{0, 0, 2000}
	case 14:
		position = [3]int32{-4500, 0, 5000}
	case 15:
		position = [3]int32{2000, 0, 2000}
	case 16:
		position = [3]int32{7500, 320, 2000}
	default:
		hasPosition = false
	}
	if hasPosition {
		vm.PTSR(this, 28, position[0])
		vm.PTSR(this, 32, position[1])
		vm.PTSR(this, 36, position[2])
	}
	number := vm.PTW(this, 312)
	if number == 3 && vm.PTR(this, 12) == 7 {
		vm.PTSR(this, 28, vm.PTR(this, 28)+500)
		vm.PTSR(this, 36, vm.PTR(this, 36)-200)
	}
	if number == 5 && vm.PTR(this, 12) == 7 {
		vm.PTSR(this, 28, vm.PTR(this, 28)-500)
		vm.PTSR(this, 36, vm.PTR(this, 36)-200)
	}
	if number == 1 && vm.PTR(this, 8) == 17 {
		vm.PTSR(this, 28, -2000)
		vm.PTSR(this, 32, 0)
		vm.PTSR(this, 36, 8000)
	}
	if number == 3 && vm.PTR(this, 8) == 17 {
		vm.PTSR(this, 28, 2000)
		vm.PTSR(this, 32, 0)
		vm.PTSR(this, 36, 8000)
	}
	// Position 18: somewhere random, away from the other cats.
	for vm.PTR(this, 8) == 18 {
		angle := float64(vm.PTRand()%360) * 0.01745329251944444
		radius := float64(vm.PTRand()%500 + 500)
		c := math.Cos(angle)
		vm.PTSR(this, 28, PTFtol(c*radius+c*radius))
		vm.PTSR(this, 32, 0)
		vm.PTSR(this, 36, PTFtol(math.Sin(angle)*radius)+4000)
		clash := false
		for n := uint32(0); n < 9; n++ {
			if int32(n)+11 == number {
				continue
			}
			other := uint32(1440) + 40*n
			if vm.PTF(other) != 0 && vm.PTF(other+2) == 18 &&
				PTDistance(
					float64(vm.PTR(this, 28)),
					float64(vm.PTR(this, 36)),
					float64(vm.PTF(other+7)),
					float64(vm.PTF(other+9)),
				) < 500.0 {
				clash = true
				break
			}
		}
		if !clash {
			return
		}
	}
}

// PTF10004DF0 is sub_10004DF0 (slot 3, call 71): one frame of an actor.
func (vm *PTVM) PTF10004DF0(this uint32) {
	if vm.PTR(this, 0) != 1 {
		return
	}
	v3 := vm.PTR(this, 24)
	if v3 != 2 {
		if vm.PTI(vm.PTP(this+12)) == 2 && vm.PTI(vm.PTP(this+16)+8) == 1 {
			vm.PTVcall(this, 24, 0, 0)
		} else {
			vm.PTSR(this, 24, 0)
		}
	}
	var runSlot7 bool
	if vm.PTR(this, 20) == 0 {
		runSlot7 = true
	} else if v3 != 0 {
		runSlot7 = v3 == 1 && vm.PTR(this, 24) == 0
	} else {
		runSlot7 = vm.PTR(this, 24) == 1
	}
	if runSlot7 {
		vm.PTVcall(this, 28, 0, 0)
	}
	vm.PTVcall(this, 32, 0, 0)
	// Shift the position history.
	for k := int32(99); k >= 1; k-- {
		for j := int32(0); j < 3; j++ {
			v := vm.PTW(this, uint32(11+3*(k-1)+j))
			vm.PTSW(this, uint32(11+3*k+j), v)
		}
	}
	vm.PTSW(this, 11, vm.PTR(this, 40))
	vm.PTSW(this, 12, vm.PTR(this, 44))
	vm.PTSW(this, 13, vm.PTR(this, 48))
	if vm.PTW(this, 5) != 0 {
		n := vm.PTW(this, 7) + 1
		vm.PTSW(this, 7, n)
		if n >= vm.PTW(this, 6) {
			pending := vm.PTW(this, 5)
			vm.PTVcall(this, 20, pending, 0)
			vm.PTSW(this, 5, 0)
			vm.PTSW(this, 6, 0)
			vm.PTSW(this, 7, 0)
		}
	}
	if vm.PTB(this+32) != 0 {
		n := vm.PTW(this, 10) + 1
		vm.PTSW(this, 10, n)
		if n >= vm.PTW(this, 9) {
			vm.PTF100054A0(this)
			vm.PTSB(this+32, 0)
			vm.PTSW(this, 9, 0)
			vm.PTSW(this, 10, 0)
		}
	}
	vm.PTSR(this, 124, vm.PTR(this, 124)+1)
}

// PTF10004EF0 is sub_10004EF0 (slot 6): is the ball coming this way?
func (vm *PTVM) PTF10004EF0(this uint32) {
	ball := vm.PTP(this + 16)
	bi := func(n uint32) int32 { return vm.PTI(ball + 4*n) }
	moving := bi(3) != bi(6) || bi(4) != bi(7) || bi(5) != bi(8)
	if moving {
		if vm.PTR(this, 8) <= 5 {
			v4 := bi(23)
			var limit int32
			if v4 < 0 {
				limit = v4/2 + 8000
			} else {
				limit = 8000 - v4/2
			}
			if bi(25) > limit {
				vm.PTSR(this, 24, 0)
				return
			}
		}
		if vm.PTF10004310(bi(6), bi(8), nil) != 0 {
			vm.PTSR(this, 24, 0)
			return
		}
		ballDir := math.Atan2(float64(bi(6)-bi(3)), float64(bi(8)-bi(5)))
		meDir := math.Atan2(float64(vm.PTR(this, 28)-bi(3)), float64(vm.PTR(this, 36)-bi(5)))
		diff := ballDir - meDir
		if !(diff >= 0.5235987755833333 && diff <= 5.759586531416667) {
			vm.PTSR(this, 24, 1)
			return
		}
	}
	vm.PTSR(this, 24, 0)
}

// PTF10005010 is sub_10005010 (slot 4): back to the idle state.
func (vm *PTVM) PTF10005010(this uint32) {
	for _, off := range []uint32{16, 20, 24, 108, 112, 116, 128} {
		vm.PTSR(this, off, 0)
	}
	vm.PTSR(this, 132, 1)
}

// PTF10005050 is sub_10005050 (slot 5): enters state a2 with parameter a3.
func (vm *PTVM) PTF10005050(this uint32, a2, a3 int32) {
	if vm.PTR(this, 16) != a2 {
		vm.PTSR(this, 16, a2)
		vm.PTSR(this, 20, 1)
		vm.PTSR(this, 108, 0)
		vm.PTSR(this, 112, a3)
		vm.PTSR(this, 116, 0)
	}
}

// PTF10005090 is sub_10005090: shows animation pattern a2 at speed a3.
func (vm *PTVM) PTF10005090(this uint32, a2, a3 int32) {
	vm.PTSR(this, 80, a2)
	vm.PTSR(this, 84, a3)
	vm.PTSR(this, 88, 1)
}

// PTF100050C0 is sub_100050C0: shows an animation range.
func (vm *PTVM) PTF100050C0(this uint32, a2, a3, a4 int32, restart bool) {
	vm.PTSR(this, 92, a2)
	vm.PTSR(this, 96, a3)
	vm.PTSR(this, 100, a4)
	vm.PTSR(this, 80, -PTBoolInt32(restart))
	vm.PTSR(this, 104, 1)
}

// PTF10005100 is sub_10005100: moves towards the target at step per frame.
func (vm *PTVM) PTF10005100(this uint32, step float64) {
	dx := float64(vm.PTR(this, 68) - vm.PTR(this, 40))
	dz := float64(vm.PTR(this, 76) - vm.PTR(this, 48))
	d := PTLength3(dx, 0.0, dz)
	if d >= step {
		vm.PTSR(this, 40, vm.PTR(this, 40)+PTFtol(dx/d*step))
		vm.PTSR(this, 48, vm.PTR(this, 48)+PTFtol(dz/d*step))
	} else {
		vm.PTSR(this, 40, vm.PTR(this, 68))
		vm.PTSR(this, 48, vm.PTR(this, 76))
	}
}

// PTUpdateFacing faces the actor towards its target in eight directions
// (record[13]).
func (vm *PTVM) PTUpdateFacing(this uint32) {
	dz := float64(vm.PTR(this, 76) - vm.PTR(this, 48))
	dx := float64(vm.PTR(this, 68) - vm.PTR(this, 40))
	dir := PTDirection8(dx, dz, -1)
	if dir == -1 {
		dir = vm.PTR(this, 52)
		if dir == -1 {
			dir = 5
		}
	}
	vm.PTSR(this, 52, dir)
}

// PTF100051C0 is sub_100051C0: a walking animation facing the target
// (mirrored for the left-hand directions).
func (vm *PTVM) PTF100051C0(this uint32, a2, a3, a4 int32) {
	vm.PTUpdateFacing(this)
	var mirror, pattern int32
	switch vm.PTR(this, 52) {
	case 0:
		mirror, pattern = -100, a3
	case 1:
		mirror, pattern = -100, a3+4
	case 2:
		mirror, pattern = -100, a3+8
	case 3:
		mirror, pattern = -100, a3+12
	case 4:
		mirror, pattern = 100, a3+16
	case 5:
		mirror, pattern = 100, a3+12
	case 6:
		mirror, pattern = 100, a3+8
	case 7:
		mirror, pattern = 100, a3+4
	default:
		mirror, pattern = a4, a4
	}
	vm.PTWalk(this, a2, mirror, pattern, a4)
}

// PTF10005310 is sub_10005310: as above with eight separate patterns.
func (vm *PTVM) PTF10005310(this uint32, a2, a3, a4 int32) {
	vm.PTUpdateFacing(this)
	var mirror, pattern int32
	switch d := vm.PTR(this, 52); {
	case d >= 0 && d <= 7:
		mirror, pattern = 100, a3+4*d
	default:
		mirror, pattern = a4, a4
	}
	vm.PTWalk(this, a2, mirror, pattern, a4)
}

func (vm *PTVM) PTWalk(this uint32, a2, mirror, pattern, a4 int32) {
	if (a4 & 0xff) != 0 {
		vm.PTF100050C0(this, a2, mirror, pattern, false)
	} else if mirror != vm.PTR(this, 96) || pattern != vm.PTR(this, 100) {
		vm.PTF100050C0(this, a2, mirror, pattern, true)
	}
}

// PTF10005460 is sub_10005460: runs for the ball.
func (vm *PTVM) PTF10005460(this uint32) {
	ball := vm.PTP(this + 16)
	vm.PTSI(ball+8, 0)
	vm.PTSR(this, 24, 2)
}

// PTF10005480 is sub_10005480: catches the ball.
func (vm *PTVM) PTF10005480(this uint32) {
	ball := vm.PTP(this + 16)
	vm.PTSI(ball, 0)
	vm.PTSI(ball+60, 0)
	vm.PTSI(ball+120, 1)
}

// PTF100054A0 is sub_100054A0: the play ends.
func (vm *PTVM) PTF100054A0(this uint32) {
	vm.PTSR(this, 24, 0)
	vm.PTSG(this, 840, 0)
	vm.PTSG(this, 80, 3)
	vm.PTF10004550(0, false)
	vm.PTVcall(this, 16, 0, 0)
}

// PTF100054E0 is sub_100054E0: as above without moving the camera.
func (vm *PTVM) PTF100054E0(this uint32) {
	vm.PTSR(this, 24, 0)
	vm.PTSG(this, 840, 0)
	vm.PTSG(this, 80, 3)
	vm.PTVcall(this, 16, 0, 0)
}

// PTF10005500 is sub_10005500.
func (vm *PTVM) PTF10005500(this uint32) bool {
	return vm.PTR(this, 12) == 7
}

// PTF10005510 is sub_10005510: the position frames ago (or the home
// position).
func (vm *PTVM) PTF10005510(this uint32, frames int32) [3]int32 {
	if frames > 0 && frames <= 100 && vm.PTR(this, 124) >= frames {
		n := 3*uint32(frames) + 8
		return [3]int32{vm.PTW(this, n), vm.PTW(this, n+1), vm.PTW(this, n+2)}
	}
	return [3]int32{vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)}
}

// PTF10005570 is sub_10005570: a delayed state change.
func (vm *PTVM) PTF10005570(this uint32, state, delay int32) {
	vm.PTSW(this, 5, state)
	vm.PTSW(this, 6, delay)
	vm.PTSW(this, 7, 0)
}

// PTF10005590 is sub_10005590: ends the play after frames.
func (vm *PTVM) PTF10005590(this uint32, frames int32) {
	vm.PTSB(this+32, 1)
	vm.PTSW(this, 9, frames)
	vm.PTSW(this, 10, 0)
	vm.PTSG(this, 120, 7)
}

// PTF100055B0 is sub_100055B0: four dust clouds around the actor
// (F[450..=461]).
func (vm *PTVM) PTF100055B0(this uint32) {
	for i := uint32(0); i < 48; i += 12 {
		x := vm.PTRand()%400 + vm.PTR(this, 40) - 200
		vm.PTSG(this, 1800+i, x)
		vm.PTSG(this, 1804+i, vm.PTR(this, 44))
		z := vm.PTRand()%400 + vm.PTR(this, 48) - 200
		vm.PTSG(this, 1808+i, z)
		a := float64(2-vm.PTR(this, 52)) * 0.785398163375
		vm.PTSG(this, 1800+i, PTFtol(math.Cos(a)*300.0+float64(vm.PTG(this, 1800+i))))
		vm.PTSG(this, 1808+i, PTFtol(math.Sin(a)*300.0+float64(vm.PTG(this, 1808+i))))
	}
	vm.PTSG(this, 1920, 1)
}

// PTF10005690 is sub_10005690: a point on a circle round the field.
func (vm *PTVM) PTF10005690(this uint32, a3 int32) [3]int32 {
	a := float64(a3+vm.PTR(this, 124))*0.003333333333333334 + PTPi
	return [3]int32{PTFtol(math.Cos(a) * 4500.0), 0, PTFtol(math.Sin(a)*4500.0 + 5000.0)}
}

// PTF100056F0 is sub_100056F0: the facing for that point.
func (vm *PTVM) PTF100056F0(this uint32, a2 int32) int32 {
	a := float64(a2+vm.PTR(this, 124))*0.003333333333333334 + PTPi
	return PTFacingFrom(PTFtol(a*1.273239544771555+0.3926990816875) % 8)
}

// PTF100057A0 is sub_100057A0: another circle point (50 frames behind).
func (vm *PTVM) PTF100057A0(this uint32, a3 int32) [3]int32 {
	a := float64(vm.PTR(this, 124)+a3-50)*0.003333333333333334 + PTPi
	return [3]int32{PTFtol(math.Cos(a) * 4500.0), 0, PTFtol(math.Sin(a)*4500.0 + 5000.0)}
}

// PTF10005800 is sub_10005800.
func (vm *PTVM) PTF10005800(this uint32, a2 int32) int32 {
	a := float64(vm.PTR(this, 124)+a2-50)*0.003333333333333334 + 9.4247779605
	return PTFacingFrom(PTFtol(a*1.273239544771555+0.3926990816875) % 8)
}

// ---- lookup tables -------------------------------------------------------

// PTPrefixTable is sub_10002270 on first use: prefix sums of count durations
// at source into table.
func (vm *PTVM) PTPrefixTable(table, source, countAt uint32) {
	count := vm.PTI(countAt)
	vm.PTPrefixN(table, source, count)
}

// PTPrefixN builds the prefix sums if they are not there yet.
func (vm *PTVM) PTPrefixN(table, source uint32, count int32) {
	if vm.PTI(table) != 0 {
		return
	}
	sum := int32(0)
	limit := count
	if limit < 0 {
		limit = 0
	}
	for n := int32(0); n < limit; n++ {
		sum += vm.PTI(source + 4*uint32(n))
		vm.PTSI(table+4*uint32(n), sum)
	}
}

// PTTableStep is the pattern of an animation table at frame record[112],
// advancing record[108] by at most one step (the common form).
func (vm *PTVM) PTTableStep(this, table, patterns uint32) int32 {
	index := vm.PTR(this, 108)
	if vm.PTI(table+4*uint32(index)) <= vm.PTR(this, 112) {
		vm.PTSR(this, 108, index+1)
	}
	return vm.PTI(patterns + 4*uint32(vm.PTR(this, 108)))
}

// PTTableSeek is the pattern with record[108] recomputed from scratch.
func (vm *PTVM) PTTableSeek(this, table, patterns, countAt uint32) int32 {
	count := vm.PTI(countAt)
	return vm.PTSeekN(this, table, patterns, count)
}

// PTSeekN is the shared body of PTTableSeek.
func (vm *PTVM) PTSeekN(this, table, patterns uint32, count int32) int32 {
	vm.PTSR(this, 108, 0)
	index := int32(0)
	for index < count-1 {
		if vm.PTR(this, 112) < vm.PTI(table+4*uint32(index)) {
			break
		}
		index++
		vm.PTSR(this, 108, index)
	}
	return vm.PTI(patterns + 4*uint32(vm.PTR(this, 108)))
}

// PTThrowAtTarget throws the ball from (x, y, z) towards the target at
// (dword_100229F8, dword_10022A00) and follows it with the camera
// (sub_10006F00, sub_100093F0, sub_100094D0, sub_1000AC70, ...).
func (vm *PTVM) PTThrowAtTarget(x, y, z, speed, lift int32) {
	dx := vm.PTI(0x1002_29F8) - x
	dz := vm.PTI(0x1002_2A00) - z
	length := math.Sqrt(float64(dx*dx + dz*dz))
	var ux, uy, uz int32
	if length != 0.0 {
		ux = PTFtol(float64(dx) * 1000.0 / length)
		uy = PTFtol(0.0 / length)
		uz = PTFtol(float64(dz) * 1000.0 / length)
	}
	vm.PTF10002BD0(x, y, z, ux, uy, uz, speed, lift)
	vm.PTF10004400(1, 50, false)
}

// PTTableTotal is the total length of an animation table (its last prefix
// sum).
func (vm *PTVM) PTTableTotal(table, countAt uint32) int32 {
	return vm.PTI(table - 4 + 4*uint32(vm.PTI(countAt)))
}

// PTFieldObject is the field object's intF (for functions that take it as
// this).
func (vm *PTVM) PTFieldObject() uint32 {
	return vm.PTP(PTField)
}

// ---- special actors (Rust special.rs) -----------------------------------

// Addresses of the DLL's scripted-extra state.
const (
	// PTCutInAddr is unk_100229D0: [1] loop frame, [2] cut-in frame,
	// [3] cut-in on.
	PTCutInAddr uint32 = 0x1002_29D0
	// PTCapAddr is unk_100229E8: byte [4] shows the cap.
	PTCapAddr uint32 = 0x1002_29E8
	// PTTimerAddr is unk_10022498: [1] mode, [2] frame.
	PTTimerAddr uint32 = 0x1002_2498
)

// PTSpecialKind selects the scripted extra a PTSpecial drives.
type PTSpecialKind uint8

const (
	// PTSpecialCutIn is the cut-in with actors 1, 3 and 5 (calls 900/901).
	PTSpecialCutIn PTSpecialKind = iota
	// PTSpecialCap is the thrown cap (calls 910/911).
	PTSpecialCap
	// PTSpecialToy is the toy the cats play with (calls 920/921).
	PTSpecialToy
	// PTSpecialTimer is the timed camera reset (calls 930/931).
	PTSpecialTimer
)

// PTSpecial is a script-driven actor: the Rust port keeps its state in the
// DLL memory and drives it from PTCall, so the Go form exposes the same
// state as an actor whose reset/run slots map to the call pairs.
type PTSpecial struct {
	PTBase
	Kind PTSpecialKind
}

var _ PTActor = (*PTSpecial)(nil)

// PTNewSpecial builds a special actor on a VM.
func PTNewSpecial(vm *PTVM, kind PTSpecialKind) *PTSpecial {
	return &PTSpecial{PTBase: PTBase{VM: vm}, Kind: kind}
}

// PTReset resets the extra, like calls 900/910/920/930.
func (s *PTSpecial) PTReset() {
	if s.VM == nil {
		return
	}
	switch s.Kind {
	case PTSpecialCutIn:
		s.VM.PTF100135A0()
	case PTSpecialCap:
		s.VM.PTF10013A20()
	case PTSpecialToy:
		s.VM.PTF10013BF0()
	case PTSpecialTimer:
		s.VM.PTF10013FF0()
	}
}

// PTRun advances the extra, like calls 901/911/921/931.
func (s *PTSpecial) PTRun() {
	if s.VM == nil {
		return
	}
	switch s.Kind {
	case PTSpecialCutIn:
		s.VM.PTF10013600()
	case PTSpecialCap:
		s.VM.PTF10013AF0()
	case PTSpecialToy:
		s.VM.PTF10013D10()
	case PTSpecialTimer:
		s.VM.PTF10014000()
	}
}

// PTDrawOps describes the extra's sprite from the intF slots the DLL writes.
// The DLL blits it itself; this is the reduced Go form of that drawing.
func (s *PTSpecial) PTDrawOps(now uint64) []gfx.DrawOp {
	if s.VM == nil {
		return nil
	}
	var x, y, z, pattern int32
	visible := false
	switch s.Kind {
	case PTSpecialCutIn:
		visible = s.VM.PTF(1800) == 1
		x, y, z, pattern = s.VM.PTF(1801), s.VM.PTF(1802), s.VM.PTF(1803), s.VM.PTF(1804)
	case PTSpecialCap:
		visible = s.VM.PTF(1830) == 1
		x, y, z = s.VM.PTF(1835), s.VM.PTF(1836), s.VM.PTF(1837)
	case PTSpecialToy:
		visible = s.VM.PTF(1850) == 1
		x, y, z, pattern = s.VM.PTF(1852), s.VM.PTF(1853), s.VM.PTF(1854), 1
	default:
		return nil
	}
	if !visible {
		return nil
	}
	screenX, screenY := s.VM.PTProject(x, y, z)
	op := gfx.DrawOp{
		X:     screenX,
		Y:     screenY,
		Alpha: 255,
		Order: int32(s.Kind),
		Layer: s.Index,
		Kind:  gfx.DrawOpImage,
	}
	if s.Sprite != nil {
		region := gfx.RegionOf(s.Sprite.Image, pattern)
		op.Src = region.Rect
		op.W, op.H = region.Rect.W, region.Rect.H
		op.Image = &s.Sprite.Image
	}
	return []gfx.DrawOp{op}
}

// PTRecordMode is the actor's record[3] (its mode).
func (vm *PTVM) PTRecordMode(actor uint32) int32 {
	return vm.PTR(vm.PTActorAddr(actor), 12)
}

// PTRecordState is the actor's record[4] (its state).
func (vm *PTVM) PTRecordState(actor uint32) int32 {
	return vm.PTR(vm.PTActorAddr(actor), 16)
}

// PTSetActorState enters a state through the actor's vtable.
func (vm *PTVM) PTSetActorState(actor uint32, state int32) {
	object := vm.PTActorAddr(actor)
	vm.PTVcall(object, 20, state, 0)
}

// PTF100135A0 is sub_100135A0 (call 900).
func (vm *PTVM) PTF100135A0() {
	vm.PTSF(1800, 0)
	vm.PTSF(1801, -6000)
	vm.PTSF(1802, 0)
	vm.PTSF(1803, 3100)
	if vm.PTF(1043) == 7 && vm.PTF(1123) == 7 && vm.PTF(1203) == 7 {
		vm.PTSF(1800, 1)
	}
	vm.PTSI(PTCutInAddr+4, 0)
	vm.PTSI(PTCutInAddr+12, 0)
}

// PTF10013600 is sub_10013600 (call 901).
func (vm *PTVM) PTF10013600() {
	if vm.PTF(1800) != 1 {
		return
	}
	if vm.PTF(210) == 2 &&
		vm.PTF(252) == 1 &&
		PTDistance(
			float64(vm.PTI(PTBall+600)),
			float64(vm.PTI(PTBall+608)),
			float64(vm.PTF(1801)),
			float64(vm.PTF(1803)),
		) < 160.0 &&
		float64(vm.PTI(PTBall+604)-vm.PTF(1802)) < 600.0 {
		vm.PTSF(252, 0)
		vm.PTSI(PTCutInAddr+12, 1)
		vm.PTSI(PTCutInAddr+8, 0)
		vm.PTF10004400(11, 50, false)
	}
	if vm.PTI(PTCutInAddr+12) != 0 {
		table := uint32(0x1002_340C)
		vm.PTPrefixTable(table, 0x1001_F60C, 0x1001_F63C)
		count := vm.PTI(0x1001_F63C)
		frame := vm.PTI(PTCutInAddr + 8)
		index := int32(0)
		for index < count-1 {
			if frame < vm.PTI(table+4*uint32(index)) {
				break
			}
			index++
		}
		vm.PTSF(1804, vm.PTI(0x1001_F5DC+4*uint32(index)))
		switch frame {
		case 50:
			vm.PTSetActorState(1, 10)
			vm.PTSetActorState(3, 4)
			vm.PTSetActorState(5, 4)
			vm.PTF10014080(121)
		case 80:
			vm.PTF10014080(122)
		case 140:
			vm.PTF10014080(123)
		case 290:
			vm.PTSF(30, 7)
		}
		vm.PTSI(PTCutInAddr+8, frame+1)
		if frame+1 == 320 {
			vm.PTSI(PTCutInAddr+12, 0)
			vm.PTSF(210, 0)
			vm.PTSF(20, 3)
			vm.PTSF(1804, 0)
			vm.PTF10004550(0, false)
			for _, actor := range []uint32{1, 3, 5} {
				object := vm.PTActorAddr(actor)
				vm.PTVcall(object, 16, 0, 0)
			}
			vm.PTSF(1805, 0)
			vm.PTSF(1810, 0)
			vm.PTSF(1815, 0)
		}
	}
	if vm.PTRecordState(1) == 7 && vm.PTRecordState(3) == 1 && vm.PTRecordState(5) == 1 {
		vm.PTSetActorState(1, 8)
		vm.PTSetActorState(3, 2)
		vm.PTSetActorState(5, 2)
		vm.PTSI(PTCutInAddr+4, 0)
	}
	if vm.PTRecordState(1) == 8 && vm.PTRecordState(3) == 2 && vm.PTRecordState(5) == 2 {
		lines := [3]struct {
			actor, table, source, countAt, first, sets uint32
		}{
			{1, 0x1002_343C, 0x1001_F66C, 0x1001_F698, 0x1001_F640, 0x1001_F644},
			{3, 0x1002_3468, 0x1001_F6C8, 0x1001_F6F4, 0x1001_F69C, 0x1001_F6A0},
			{5, 0x1002_3494, 0x1001_F724, 0x1001_F750, 0x1001_F6F8, 0x1001_F6FC},
		}
		for _, line := range lines {
			vm.PTPrefixTable(line.table, line.source, line.countAt)
			total := vm.PTTableTotal(line.table, line.countAt)
			frame := int32(0)
			if total != 0 {
				frame = vm.PTI(PTCutInAddr+4) % total
			}
			vm.PTSI(PTCutInAddr+4, frame)
			object := vm.PTActorAddr(line.actor)
			if frame == 0 {
				set := vm.PTI(line.first)
				vm.PTCutInSet(line.actor, object, set)
			}
			limit := vm.PTI(line.countAt) - 1
			if limit < 0 {
				limit = 0
			}
			for i := uint32(0); i < uint32(limit); i++ {
				if vm.PTI(PTCutInAddr+4) == vm.PTI(line.table+4*i) {
					set := vm.PTI(line.sets + 4*i)
					vm.PTCutInSet(line.actor, object, set)
				}
			}
		}
		vm.PTAdd(PTCutInAddr+4, 1)
	}
}

// PTCutInSet is sub_10008A50 (actor 1) / sub_1000AE10 (the others); the
// actor implementation picks the right pattern setter.
func (vm *PTVM) PTCutInSet(actor, object uint32, set int32) {
	if a := vm.PTActorAt(object); a != nil {
		a.PTSetPattern(int32(actor), set)
	}
}

// PTF10013A20 is sub_10013A20 (call 910).
func (vm *PTVM) PTF10013A20() {
	if vm.PTF(1043) == 8 && vm.PTF(1123) == 8 {
		vm.PTSF(1830, 1)
		vm.PTSF(1835, vm.PTF(1130))
		vm.PTSF(1836, vm.PTF(1131))
		vm.PTSF(1837, vm.PTF(1132))
	} else {
		vm.PTSF(1830, 0)
		vm.PTSF(1835, 0)
		vm.PTSF(1836, 0)
		vm.PTSF(1837, 0)
	}
	vm.PTSF(1831, 0)
	vm.PTSF(1832, vm.PTF(1835))
	vm.PTSF(1833, vm.PTF(1836))
	vm.PTSF(1834, vm.PTF(1837))
	vm.PTSF(1839, 0)
	vm.PTSF(1840, 0)
	vm.PTSF(1841, 0)
	vm.PTSB(PTCapAddr+4, 0)
}

// PTF10013AF0 is sub_10013AF0 (call 911).
func (vm *PTVM) PTF10013AF0() {
	if vm.PTF(1830) != 1 {
		return
	}
	var shown bool
	if vm.PTRecordMode(1) != 8 || vm.PTRecordState(1) == 11 || vm.PTRecordState(1) == 12 {
		shown = !(vm.PTRecordMode(3) == 8 && vm.PTRecordState(3) != 5 && vm.PTRecordState(3) != 6)
	} else {
		shown = false
	}
	vm.PTSB(PTCapAddr+4, PTBoolByte(shown))
	if vm.PTF(1831) == 1 {
		t := vm.PTF(1838)
		vm.PTSF(1835, vm.PTF(1832)+t*vm.PTF(1839))
		y := vm.PTF(1833) + t*vm.PTF(1840) - PTFtol(float64(t)*float64(t)*0.6)
		vm.PTSF(1836, y)
		vm.PTSF(1837, vm.PTF(1834)+t*vm.PTF(1841))
		vm.PTSF(1838, t+1)
	}
	if vm.PTF(1836) < 0 {
		vm.PTSF(1831, 0)
	}
}

// PTF10013BF0 is sub_10013BF0 (call 920): the toy appears only when a cat
// (class 18 in the records' +8) is on the field.
func (vm *PTVM) PTF10013BF0() {
	for n := uint32(1850); n <= 1865; n++ {
		vm.PTSF(n, 0)
	}
	vm.PTSF(1858, 2000)
	present := false
	for n := uint32(11); n < PTActorCount; n++ {
		object := vm.PTActorAddr(n)
		if vm.PTR(object, 8) == 18 {
			present = true
			break
		}
	}
	if present {
		vm.PTSF(1850, 1)
		vm.PTSF(1851, 1)
		for _, n := range []uint32{1852, 1853, 1854, 1855, 1856, 1857} {
			vm.PTSF(n, -1000)
		}
	}
}

// PTF10013D10 is sub_10013D10 (call 921): moves the toy.
func (vm *PTVM) PTF10013D10() {
	if vm.PTF(1850) != 1 {
		return
	}
	t := vm.PTF(1863) + 1
	vm.PTSF(1863, t)
	run := vm.PTF(1861)
	x := vm.PTF(1855) + vm.PTF(1858)*run*t/10/1000
	vm.PTSF(1852, x)
	y := float64(vm.PTF(1856)+t*vm.PTF(1862)/10) - float64(t*t)*0.6
	vm.PTSF(1853, PTFtol(y))
	z := vm.PTF(1857) + vm.PTF(1860)*run*t/10/1000
	vm.PTSF(1854, z)
	if vm.PTF10004310(x, z, nil) > 0 {
		vm.PTF10013FD0()
		return
	}
	if vm.PTF(1853) < 0 {
		run = PTMaxInt32(run-4-vm.PTF(1862)/20, 0)
		vm.PTSF(1861, run)
		lift := PTFtol((float64(vm.PTF(1862))*0.1 - float64(t)*1.2) * -0.7 * 10.0)
		vm.PTSF(1862, lift)
		vm.PTSF(1853, 0)
		vm.PTSF(1855, vm.PTF(1852))
		vm.PTSF(1856, vm.PTF(1853))
		vm.PTSF(1857, vm.PTF(1854))
		vm.PTSF(1863, 0)
		vm.PTSF(1864, 1)
	}
}

// PTF10013F20 is sub_10013F20: sets the toy moving.
func (vm *PTVM) PTF10013F20(x, y, z, dx, dy, dz, speed int32) {
	vm.PTSF(1850, 1)
	vm.PTSF(1851, 1)
	vm.PTSF(1852, x)
	vm.PTSF(1853, y)
	vm.PTSF(1854, z)
	vm.PTSF(1855, x)
	vm.PTSF(1856, y)
	vm.PTSF(1857, z)
	vm.PTSF(1861, speed)
	vm.PTSF(1858, dx)
	vm.PTSF(1859, dy)
	vm.PTSF(1860, dz)
	vm.PTSF(1862, 0)
	vm.PTSF(1863, 0)
	vm.PTSF(1864, 0)
}

// PTF10013FD0 is sub_10013FD0: the toy is gone.
func (vm *PTVM) PTF10013FD0() {
	vm.PTSF(1850, 0)
	vm.PTSF(1851, 0)
}

// PTF10013FF0 is sub_10013FF0 (call 930).
func (vm *PTVM) PTF10013FF0() {
	vm.PTSI(PTTimerAddr+4, -1)
	vm.PTSI(PTTimerAddr+8, 0)
}

// PTF10014000 is sub_10014000 (call 931).
func (vm *PTVM) PTF10014000() {
	frame := vm.PTI(PTTimerAddr + 8)
	if vm.PTI(PTTimerAddr+4) == 0 {
		if frame == 0 {
			vm.PTSF(30, 7)
		} else if frame == 30 {
			vm.PTF10004550(0, false)
		}
	}
	vm.PTSI(PTTimerAddr+8, frame+1)
}

// ---- small helpers -------------------------------------------------------

// PTBoolByte converts a bool to the DLL's 0/1 byte.
func PTBoolByte(value bool) byte {
	if value {
		return 1
	}
	return 0
}

// PTBoolInt32 converts a bool to the DLL's 0/1 word.
func PTBoolInt32(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// PTIntAbs is abs for int32 without importing anything else.
func PTIntAbs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// PTMaxInt32 is the Go form of i32::max.
func PTMaxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
