// pt00_class2.go ports actor class 2 of the RealLive PT00 subsystem
// (crates/reallive/src/pt00/actors/class2.rs) to Go.
//
// The Rust port keeps every actor method on the single Pt00 struct and
// dispatches by vtable function address. This Go port keeps the memory-model
// methods on PTVM (the counterpart of Pt00) and lets the actor class implement
// the PTActor slots. Class 2's vtable is 0x1001_C218, the third entry of
// PTConstruct's classes table (actor 2).
package vm

// ptC2Vtable is the DLL vtable of actor class 2 (PTConstruct's classes[2]).
const ptC2Vtable uint32 = 0x1001_C218

// ptC2Actor is the Go form of the C++ actor object for class 2. It overrides
// exactly the slots class2.rs implements: sub_10008A50 (set pattern),
// sub_10008AD0 (slot 6), sub_10008B10 (slot 7) and sub_10008A80 (slot 8).
type ptC2Actor struct {
	PTBase
}

var _ PTActor = (*ptC2Actor)(nil)

// PTSetPattern is sub_10008A50: plays scene animation set `set`.
func (a *ptC2Actor) PTSetPattern(actor, set int32) { a.VM.PtC2F10008A50(a.Addr, set) }

// PTBallIncoming is sub_10008AD0 (slot 6).
func (a *ptC2Actor) PTBallIncoming() { a.VM.PtC2F10008AD0(a.Addr) }

// PTRun is sub_10008B10 (slot 7).
func (a *ptC2Actor) PTRun() { a.VM.PtC2F10008B10(a.Addr) }

// PTAnimate is sub_10008A80 (slot 8).
func (a *ptC2Actor) PTAnimate() { a.VM.PtC2F10008A80(a.Addr) }

// ptC2NewActor builds the class-2 actor for an object PTConstruct allocated.
func ptC2NewActor(vm *PTVM, index int32, addr uint32) PTActor {
	return &ptC2Actor{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
}

// ptC2ActorFactories maps an actor vtable to its constructor. Each class file
// registers here from init(), keyed by the vtable PTConstruct's classes table
// uses, so actor kinds stay in their own files.
var ptC2ActorFactories = map[uint32]func(*PTVM, int32, uint32) PTActor{}

func init() {
	ptC2ActorFactories[ptC2Vtable] = ptC2NewActor
}

// ---- class2.rs methods ---------------------------------------------------

// PtC2F10008A50 is sub_10008A50: plays scene animation set `set` (used on
// actor 1). The state is cleared, slot 5 gets state 8, and the set number is
// stored in the record word the animation code reads.
func (vm *PTVM) PtC2F10008A50(this uint32, set int32) {
	vm.PTSR(this, 16, 0)
	vm.PTVcall(this, 20, 8, 0)
	vm.PTSW(this, 311, set)
}

// PtC2F10008AD0 is sub_10008AD0 (slot 6): a ball is incoming. Mode 0 cuts it
// off, mode 11 tries to catch it; a failed attempt drops the incoming flag.
func (vm *PTVM) PtC2F10008AD0(this uint32) {
	switch vm.PTR(this, 12) {
	case 0:
		if !vm.PtC2F10008B40(this) {
			vm.PTSR(this, 24, 0)
		}
	case 11:
		if !vm.PtC2F10008D10(this) {
			vm.PTSR(this, 24, 0)
		}
	}
}

// PtC2F10008B10 is sub_10008B10 (slot 7): enter the cut-off or catch state.
func (vm *PTVM) PtC2F10008B10(this uint32) {
	switch vm.PTR(this, 12) {
	case 0:
		vm.PTVcall(this, 20, 1, 0)
	case 11:
		vm.PTVcall(this, 20, 5, 0)
	}
}

// PtC2F10008B40 is sub_10008B40: cut the ball off where its path crosses the
// actor's diagonal. It walks the ball's 17 predicted positions (nine words
// each, three frames apart) and, on a crossing below height 600, aims the
// actor at the crossing point and schedules a catch or a dive.
func (vm *PTVM) PtC2F10008B40(this uint32) bool {
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(49)
	point := uint32(0x1002_2738)
	state := int32(0)
	for {
		hx, hz := vm.PTR(this, 28), vm.PTR(this, 36)
		v := func(n uint32) float64 { return float64(vm.PTI(point + 4*n)) }
		crossing, ok := PTSegmentIntersection([8]float64{
			v(0), v(2), v(9), v(11),
			float64(hx + 1400), float64(hz + 700),
			float64(hx - 1400), float64(hz - 700),
		})
		if ok && vm.PTI(point+40) < 600 {
			d := PTDistance(
				float64(vm.PTR(this, 40)),
				float64(vm.PTR(this, 48)),
				crossing.X,
				crossing.Y,
			)
			// The crossing point becomes the actor's target.
			vm.PTSR(this, 68, PTFtol(crossing.X))
			vm.PTSR(this, 72, 0)
			vm.PTSR(this, 76, PTFtol(crossing.Y))
			switch {
			case d <= 160.0:
				state = 2 // catch
			case d <= 640.0:
				state = 4 // dive
			default:
				// A far crossing is only chased when partner actor 8 is active.
				if vm.PTR(vm.PTActorAddr(8), 0) == 1 {
					state = 3
				}
			}
			if state != 0 {
				break
			}
		}
		point += 36
		frame += 3
		if point >= 0x1002_299C {
			return false
		}
	}
	vm.PTF10005570(this, state, frame-49)
	vm.PTF10005460(this)
	return true
}

// PtC2F10008D10 is sub_10008D10: take a throw arriving at predicted frame 48.
// It only fires when the predicted path really passes the actor, is close and
// low enough.
func (vm *PTVM) PtC2F10008D10(this uint32) bool {
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	height := float64(vm.PTI(0x1002_2760) - vm.PTR(this, 44))
	d := PTSegmentFoot(
		float64(vm.PTI(0x1002_2750)),
		float64(vm.PTI(0x1002_2758)),
		float64(vm.PTI(0x1002_275C)),
		float64(vm.PTI(0x1002_2764)),
		float64(vm.PTR(this, 40)),
		float64(vm.PTR(this, 48)),
	).Distance
	if d >= 99999999.0 || d >= 160.0 || height >= 600.0 {
		return false
	}
	vm.PTVcall(this, 20, 6, 0)
	number := vm.PTW(this, 312)
	vm.PTF10004400(number+10, 50, false)
	vm.PTF10005460(this)
	return true
}

// PtC2HoldBall takes the ball out of play (a catch).
func (vm *PTVM) PtC2HoldBall(this uint32) {
	ball := vm.PTP(this + 16)
	vm.PTSI(ball, 0)
	vm.PTSI(ball+60, 0)
}

// PtC2GoToTarget copies the target (record 68/72/76) into the position
// (record 40/44/48).
func (vm *PTVM) PtC2GoToTarget(this uint32) {
	vm.PTSR(this, 40, vm.PTR(this, 68))
	vm.PTSR(this, 44, vm.PTR(this, 72))
	vm.PTSR(this, 48, vm.PTR(this, 76))
}

// PtC2GoHome copies the home position (record 28/32/36) into the position.
func (vm *PTVM) PtC2GoHome(this uint32) {
	vm.PTSR(this, 40, vm.PTR(this, 28))
	vm.PTSR(this, 44, vm.PTR(this, 32))
	vm.PTSR(this, 48, vm.PTR(this, 36))
}

// PtC2F100093F0 is sub_100093F0: throws on from the actor's spot, 400 high.
func (vm *PTVM) PtC2F100093F0(this uint32) {
	x, z := vm.PTR(this, 40), vm.PTR(this, 48)
	vm.PTThrowAtTarget(x, 400, z, 500, 300)
}

// PtC2F100094D0 is sub_100094D0: relays the ball from where it is.
func (vm *PTVM) PtC2F100094D0(this uint32) {
	ball := vm.PTP(this + 16)
	x, y, z := vm.PTI(ball+24), vm.PTI(ball+28), vm.PTI(ball+32)
	vm.PTThrowAtTarget(x, y, z, 700, 300)
}

// PtC2F10008A80 is sub_10008A80 (slot 8): the class's animation state machine.
// Record[16] is the state, record[112] the frame within it; the animation
// tables are built lazily into the DLL's data section.
func (vm *PTVM) PtC2F10008A80(this uint32) {
	switch vm.PTR(this, 16) {
	case 1:
		if vm.PTR(this, 112) == 0 {
			vm.PTF100050C0(this, 0, 100, 0, false)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 2:
		table := uint32(0x1002_2C6C)
		vm.PTPrefixTable(table, 0x1001_E5DC, 0x1001_E638)
		pattern := vm.PTTableSeek(this, table, 0x1001_E580, 0x1001_E638)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == 48 {
			vm.PtC2HoldBall(this)
			vm.PTF10014040(15, 255)
			vm.PTF10014080(20)
		}
		if vm.PTR(this, 112) == vm.PTI(0x1002_2C8C) {
			vm.PtC2F100093F0(this)
			vm.PTF10014040(6, 255)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_E638) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 3, 4:
		// Diving catches: frames 0 (sound), 5 (land), 10 (catch),
		// 15 (throw) and 25 (back home) of the table.
		state := vm.PTR(this, 16)
		var table, source, count, patterns uint32
		var se, line int32
		if state == 3 {
			table, source, count, patterns, se, line = 0x1002_2D3C, 0x1001_E79C, 0x1001_E810, 0x1001_E728, 22, 21
		} else {
			table, source, count, patterns, se, line = 0x1002_2CC8, 0x1001_E6B0, 0x1001_E724, 0x1001_E63C, 21, 20
		}
		vm.PTPrefixTable(table, source, count)
		pattern := vm.PTTableSeek(this, table, patterns, count)
		vm.PTF10005090(this, pattern, 100)
		key := func(n uint32) int32 { return vm.PTI(table + 4*n) }
		if vm.PTR(this, 112) == key(0) {
			vm.PTF10014040(se, 255)
		}
		if vm.PTR(this, 112) == key(5) {
			vm.PtC2GoToTarget(this)
			number := vm.PTW(this, 312)
			vm.PTF10004400(number+10, 50, false)
		}
		if vm.PTR(this, 112) == key(10) {
			vm.PtC2HoldBall(this)
			vm.PTF10014040(15, 255)
			vm.PTF10014080(line)
		}
		if vm.PTR(this, 112) == key(15) {
			vm.PtC2F100093F0(this)
			vm.PTF10014040(6, 255)
		}
		if vm.PTR(this, 112) == key(25) {
			vm.PtC2GoHome(this)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, count) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 5:
		table := uint32(0x1002_2DB0)
		vm.PTPrefixN(table, 0x1001_E83C, 10)
		pattern := vm.PTSeekN(this, table, 0x1001_E814, 10)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTI(0x1002_2DD4) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 6:
		table := uint32(0x1002_2DD8)
		vm.PTPrefixN(table, 0x1001_E88C, 10)
		pattern := vm.PTSeekN(this, table, 0x1001_E864, 10)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTI(0x1002_2DE8) {
			vm.PtC2F100094D0(this)
			vm.PTF10014040(12, 255)
			vm.PTF10014080(22)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTI(0x1002_2DFC) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}
