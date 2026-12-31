// pt00_class7.go ports actor class 7 of the RealLive PT00 subsystem
// (crates/reallive/src/pt00/actors/class7.rs, vtable 0x1001C188) to Go.
//
// Classes 7 and 8 are the pair of runners that lap the field and throw to
// each other. The Rust port keeps every method on the single Pt00 struct and
// dispatches by vtable address; this Go port keeps the memory-model methods
// on PTVM (the counterpart of Pt00) and lets ptC7Actor bind the class-7
// vtable slots to them. Helpers that other Rust class files own (at_home,
// set_target, ...) are duplicated here with the class-7 prefix so each class
// file stays independent, which is the same choice the other class ports in
// this package make.
package vm

import "math"

// ---- actor kind ----------------------------------------------------------

// ptC7Vtable is the DLL vtable of actor class 7 (PTConstruct's classes[7]).
const ptC7Vtable uint32 = 0x1001_C188

// ptC7Actor is the Go form of the C++ actor object for class 7. It overrides
// exactly the vtable slots class7.rs implements: slot 2 (sub_1000CBC0,
// reset), slot 6 (sub_1000CBE0, incoming ball), slot 7 (sub_1000CC80, run)
// and slot 8 (sub_1000D480, animate).
type ptC7Actor struct {
	PTBase
}

var _ PTActor = (*ptC7Actor)(nil)

// PTReset is slot 2 (sub_1000CBC0): the base reset plus clearing the two cap
// flags.
func (a *ptC7Actor) PTReset() { a.VM.PtC7F1000CBC0(a.Addr) }

// PTBallIncoming is slot 6 (sub_1000CBE0).
func (a *ptC7Actor) PTBallIncoming() { a.VM.PtC7F1000CBE0(a.Addr) }

// PTRun is slot 7 (sub_1000CC80).
func (a *ptC7Actor) PTRun() { a.VM.PtC7F1000CC80(a.Addr) }

// PTAnimate is slot 8 (sub_1000D480).
func (a *ptC7Actor) PTAnimate() { a.VM.PtC7F1000D480(a.Addr) }

// ptC7NewActor builds the class-7 actor for an object PTConstruct allocated.
func ptC7NewActor(vm *PTVM, index int32, addr uint32) PTActor {
	return &ptC7Actor{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
}

// ptC7ActorFactories maps an actor vtable to its constructor. Each class file
// registers here from init(), keyed by the vtable PTConstruct's classes table
// uses, so actor kinds stay in their own files.
var ptC7ActorFactories = map[uint32]func(*PTVM, int32, uint32) PTActor{}

func init() {
	ptC7ActorFactories[ptC7Vtable] = ptC7NewActor
}

// ---- shared actor helpers (class1.rs / class2.rs / class4.rs) ------------

// PtC7AtHome is at_home (class1.rs): the actor stands on its home position.
func (vm *PTVM) PtC7AtHome(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}

// PtC7AtTarget is at_target (class1.rs): the actor stands on its walk target.
func (vm *PTVM) PtC7AtTarget(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtC7SetTarget is set_target (class1.rs): points the walk target at p.
func (vm *PTVM) PtC7SetTarget(this uint32, p [3]int32) {
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtC7GoToTarget is go_to_target (class2.rs): snaps the position onto the
// target.
func (vm *PTVM) PtC7GoToTarget(this uint32) {
	vm.PTSR(this, 40, vm.PTR(this, 68))
	vm.PTSR(this, 44, vm.PTR(this, 72))
	vm.PTSR(this, 48, vm.PTR(this, 76))
}

// PtC7CameraBeforeCatch is camera_before_catch (class4.rs): fifty frames
// before the catch, point the camera at this actor so the catch is on screen.
func (vm *PTVM) PtC7CameraBeforeCatch(this uint32) {
	if vm.PTR(this, 112) == vm.PTR(this, 120)-50 {
		number := vm.PTW(this, 312)
		vm.PTF10004400(number+10, 50, false)
	}
}

// ---- class7.rs methods ---------------------------------------------------

// PtC7F1000CBC0 is sub_1000CBC0 (slot 2 of classes 7 and 8): the base reset
// plus clearing the two cap flags (bytes 1252/1253 of the object).
func (vm *PTVM) PtC7F1000CBC0(this uint32) {
	vm.PTF10004AB0(this)
	vm.PTSB(this+1252, 0)
	vm.PTSB(this+1253, 0)
}

// PtC7CapSet is cap_set: the animation pattern set for the actor's cap, bit
// 0x20 for the first flag and 0x40 for the second.
func (vm *PTVM) PtC7CapSet(this uint32) int32 {
	var set int32
	if vm.PTB(this+1252) != 0 {
		set += 0x20
	}
	if vm.PTB(this+1253) != 0 {
		set += 0x40
	}
	return set
}

// PtC7F1000E3E0 is sub_1000E3E0: walks to the target. The cap flags choose
// the animation set and first restarts it.
func (vm *PTVM) PtC7F1000E3E0(this uint32, step float64, first int32) {
	set := vm.PtC7CapSet(this)
	vm.PTF10005310(this, 0, set, first)
	vm.PTF10005100(this, step)
}

// PtC7F1000E430 is sub_1000E430 / sub_1000FC80: follows the lap circle
// exactly. The facing comes from the circle point (clockwise or not); the
// animation is only restarted when the mirror/pattern pair changes, so the
// walk cycle is not reset every frame.
func (vm *PTVM) PtC7F1000E430(this uint32, first bool) {
	set := vm.PtC7CapSet(this)
	var facing int32
	if vm.PTR(this, 12) == 4 {
		facing = vm.PTF100056F0(this, 0)
	} else {
		facing = vm.PTF10005800(this, 0)
	}
	vm.PTSR(this, 52, facing)
	a2 := PTBoolInt32(first)
	mirror, pattern := a2, a2
	if facing >= 0 && facing <= 7 {
		mirror, pattern = 100, set+4*facing
	}
	if first {
		vm.PTF100050C0(this, 0, mirror, pattern, false)
	} else if mirror != vm.PTR(this, 96) || pattern != vm.PTR(this, 100) {
		vm.PTF100050C0(this, 0, mirror, pattern, true)
	}
	vm.PtC7GoToTarget(this)
}

// PtC7F1000E5D0 is sub_1000E5D0: relays the ball from where it is to the
// target.
func (vm *PTVM) PtC7F1000E5D0(this uint32) {
	ball := vm.PTP(this + 16)
	x, y, z := vm.PTI(ball+24), vm.PTI(ball+28), vm.PTI(ball+32)
	vm.PTThrowAtTarget(x, y, z, 700, 300)
}

// PtC7ThrowToPartner is sub_1000E6B0 (to actor 8) / sub_1000FDA0 (to actor
// 7): a long throw to the partner, who runs to catch it. The flight time
// comes from the horizontal distance; the lift keeps the arc so the ball
// peaks half-way.
func (vm *PTVM) PtC7ThrowToPartner(this, partner uint32, state int32) {
	ball := vm.PTP(this + 16)
	vm.PTSI(ball+28, 400)
	bx, bz := vm.PTI(ball+24), vm.PTI(ball+32)
	px, pz := vm.PTR(partner, 40), vm.PTR(partner, 48)
	d := PTDistance(float64(bx), float64(bz), float64(px), float64(pz))
	flight := d * 0.01
	x, y, z := bx, vm.PTI(ball+28), bz
	// (The DLL passes an uninitialised y component; it is taken as 0.)
	vm.PTF10002BD0(
		x,
		y,
		z,
		PTFtol(float64(px-bx)/d*1000.0),
		0,
		PTFtol(float64(pz-bz)/d*1000.0),
		1000,
		PTFtol(flight*6.0),
	)
	vm.PTVcall(partner, 20, state, 0)
	vm.PTF10005460(partner)
	vm.PTSR(partner, 120, PTFtol(flight))
	vm.PTF10004400(1, 50, false)
}

// PtC7F1000E550 is sub_1000E550: throws in at 100 degrees.
func (vm *PTVM) PtC7F1000E550(this uint32) {
	ball := vm.PTP(this + 16)
	x, y, z := vm.PTI(ball+24), vm.PTI(ball+28), vm.PTI(ball+32)
	a := 1.745329251944444
	vm.PTF10002BD0(
		x,
		y,
		z,
		PTFtol(math.Cos(a)*1000.0),
		0,
		PTFtol(math.Sin(a)*1000.0),
		700,
		700,
	)
	vm.PTF10004400(1, 50, false)
}

// PtC7F1000CBE0 is sub_1000CBE0 (slot 6): a ball is incoming. When the
// partner is lapping, the ball is met where the lap crosses its path;
// otherwise the ordinary fly-ball catch applies. A failed attempt drops the
// incoming flag so the actor stops chasing it.
func (vm *PTVM) PtC7F1000CBE0(this uint32) {
	partner := vm.PTActorAddr(8)
	lapping := vm.PTR(partner, 0) == 1 && (vm.PTR(partner, 12) == 3 || vm.PTR(partner, 12) == 4)
	switch vm.PTR(this, 12) {
	case 3, 4:
		ok := false
		if lapping {
			ok = vm.PtC7LapCatch(this, true)
		} else {
			ok = vm.PtC7F1000CE90(this)
		}
		if !ok {
			vm.PTSR(this, 24, 0)
		}
	case 11:
		if !vm.PtC7F1000D3E0(this) {
			vm.PTSR(this, 24, 0)
		}
	case 0:
		if !vm.PtC7F1000CCF0(this) {
			vm.PTSR(this, 24, 0)
		}
	}
}

// PtC7F1000CC80 is sub_1000CC80 (slot 7): choose the next state from the
// actor's mode.
func (vm *PTVM) PtC7F1000CC80(this uint32) {
	switch vm.PTR(this, 12) {
	case 4:
		vm.PTVcall(this, 20, 2, 0)
	case 3:
		vm.PTVcall(this, 20, 3, 0)
	case 11:
		vm.PTVcall(this, 20, 1, 0)
	case 0:
		state := int32(13)
		if vm.PtC7AtHome(this) {
			state = 1
		}
		vm.PTVcall(this, 20, state, 0)
	}
}

// PtC7F1000CCF0 is sub_1000CCF0: run under a fly ball. It walks the ball's
// predicted positions (nine words each, three frames apart) and takes the
// nearest one the actor can reach at that time: reach grows 60 per step
// because the samples are three frames apart.
func (vm *PTVM) PtC7F1000CCF0(this uint32) bool {
	found := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(40)
	reach := int32(20)
	for p := uint32(0x1002_26CC); p < 0x1002_299C; p += 36 {
		v := func(n uint32) int32 { return vm.PTI(p + 4*n) }
		d := PTSegmentFoot(
			float64(v(0)),
			float64(v(2)),
			float64(v(9)),
			float64(v(11)),
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
		).Distance
		if float64(reach) > d &&
			float64(v(10)-vm.PTR(this, 44)) < 300.0 &&
			vm.PTF10004310(v(9), v(11), nil) == 0 &&
			d < best {
			best = d
			state := int32(5)
			if vm.PTG(this, 304) == 3 {
				state = 11
			}
			vm.PTVcall(this, 20, state, 0)
			vm.PtC7SetTarget(this, [3]int32{v(9), 0, v(11)})
			vm.PTSR(this, 120, frame)
			vm.PTF10005460(this)
			found = true
		}
		frame += 3
		reach += 60
	}
	return found
}

// PtC7F1000CE90 is sub_1000CE90: catch while running laps (no partner
// running). The predicted path starts ahead of the ball, hence the negative
// initial reach; two catch heights are tried, the low one only once the
// samples are far enough along.
func (vm *PTVM) PtC7F1000CE90(this uint32) bool {
	found := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(24)
	reach := int32(-500)
	for v4 := uint32(0x1002_2638); v4 < 0x1002_29C8; v4 += 36 {
		at := func(n int32) int32 { return vm.PTI(uint32(int32(v4) + 4*n)) }
		d := PTSegmentFoot(
			float64(at(-11)),
			float64(at(-9)),
			float64(at(-2)),
			float64(at(0)),
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
		).Distance
		height := float64(at(-1) - vm.PTR(this, 44))
		x, z := at(-2), at(0)
		candidates := [2]struct {
			state int32
			ok    bool
		}{
			{6, float64(reach+520) > d && height >= 300.0 && height < 600.0},
			{7, float64(reach) > d && height < 300.0 && v4 >= 0x1002_2770},
		}
		for _, c := range candidates {
			if c.ok && vm.PTF10004310(x, z, nil) == 0 && d < best {
				best = d
				vm.PTVcall(this, 20, c.state, 0)
				vm.PtC7SetTarget(this, [3]int32{x, 0, z})
				vm.PTSR(this, 120, frame)
				vm.PTF10005460(this)
				found = true
			}
		}
		frame += 3
		reach += 60
	}
	return found
}

// PtC7LapCatch is sub_1000D0D0 (actor 7) / sub_1000EBB0 (actor 8): while both
// run laps, meet the ball where the lap crosses its path. It scans the lap
// points ahead in steps of six and, when the circle point moves towards the
// ball, measures how close the ball's predicted path passes to that point.
func (vm *PTVM) PtC7LapCatch(this uint32, lowAndHigh bool) bool {
	found := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	v3 := int32(-4)
	v16 := uint32(0x1002_2558)
	v20 := int32(-4)
	v17 := int32(-150)
	for {
		lead := int32(6)
		if v3 > 6 {
			frame := v3 + 4
			reach := v17
			for {
				clockwise := vm.PTR(this, 12) == 4
				point := func(a int32) [3]int32 {
					if clockwise {
						return vm.PTF10005690(this, a)
					}
					return vm.PTF100057A0(this, a)
				}
				here := point(lead)
				before := point(lead - 10)
				bx := vm.PTI(v16)
				bz := vm.PTI(v16 + 8)
				dot := int32((here[0]-before[0])*(bx-here[0]) + (here[2]-before[2])*(bz-here[2]))
				mode := vm.PTR(this, 12)
				if (mode == 4 && float64(dot) > 0.0) || (mode == 3 && float64(dot) < 0.0) {
					d := PTSegmentFoot(
						float64(vm.PTI(v16-72)),
						float64(vm.PTI(v16-64)),
						float64(bx),
						float64(bz),
						float64(here[0]),
						float64(here[2]),
					).Distance
					height := float64(vm.PTI(v16+4) - here[1])
					if float64(reach) > d && height < 600.0 && d < best {
						best = d
						state := int32(8)
						if lowAndHigh && height < 300.0 {
							state = 9
						}
						vm.PTF10005570(this, state, lead)
						vm.PTSR(this, 56, vm.PTR(this, 40))
						vm.PTSR(this, 60, vm.PTR(this, 44))
						vm.PTSR(this, 64, vm.PTR(this, 48))
						vm.PTSW(this, 314, bx)
						vm.PTSW(this, 315, 0)
						vm.PTSW(this, 316, bz)
						vm.PTSR(this, 120, frame)
						vm.PTF10005460(this)
						found = true
					}
				}
				lead += 6
				reach -= 90
				frame -= 6
				if lead >= v20 {
					break
				}
			}
			v3 = v20
		}
		v3 += 6
		v17 += 90
		v20 = v3
		v16 += 72
		if v3+10 >= 100 {
			break
		}
	}
	return found
}

// PtC7F1000D3E0 is sub_1000D3E0: catch the ball arriving at the plate. The
// predicted landing point is compared with the actor horizontally and
// vertically, then the catch state starts.
func (vm *PTVM) PtC7F1000D3E0(this uint32) bool {
	x := float64(vm.PTG(this, 1024))
	// (The DLL compares against (x, x).)
	if PTDistance(x, x, float64(vm.PTR(this, 40)), float64(vm.PTR(this, 48))) >= 240.0 ||
		float64(vm.PTG(this, 1028)-vm.PTR(this, 44)) >= 600.0 {
		return false
	}
	vm.PTVcall(this, 20, 10, 0)
	vm.PTF10005460(this)
	return true
}

// ptC7AnimTable is a keyed animation table: prefix sums are built at table
// from the durations at source, patterns holds the pattern per row and
// countAt the number of rows.
type ptC7AnimTable struct {
	table, source, countAt, patterns uint32
}

// PtC7KeyedTable plays a relay table offset so that frame key falls on the
// catch frame (record[120]); atKey runs there. This is how the throw tables
// stay aligned with the catch regardless of when the state started.
func (vm *PTVM) PtC7KeyedTable(this uint32, t ptC7AnimTable, key int32, atKey func()) {
	vm.PTPrefixTable(t.table, t.source, t.countAt)
	offset := key - vm.PTR(this, 120)
	pattern := vm.PTI(t.patterns + 4*uint32(vm.PTR(this, 108)))
	vm.PTF10005090(this, pattern, 100)
	if offset+vm.PTR(this, 112) == key {
		atKey()
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	index := vm.PTR(this, 108)
	if vm.PTI(t.table+4*uint32(index)) <= offset+vm.PTR(this, 112) {
		vm.PTSR(this, 108, index+1)
		if vm.PTI(t.countAt) <= vm.PTR(this, 108) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// PtC7Fidget is fidget: waiting at the target with a fidget that grows with
// time (record[116] counts up through the three waiting animations).
func (vm *PTVM) PtC7Fidget(this uint32) {
	var pattern int32
	switch n := vm.PTR(this, 116); {
	case n < 4:
		pattern = 149
	case n < 8:
		pattern = 153
	default:
		pattern = 154
	}
	vm.PTF10005090(this, pattern, 100)
	vm.PTSR(this, 116, vm.PTR(this, 116)+1)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
}

// PtC7RunToCatch walks to the catch point at 20 per frame.
func (vm *PTVM) PtC7RunToCatch(this uint32) {
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PtC7F1000E3E0(this, 20.0, first)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
}

// PtC7LapCollision is lap_collision: the collision while both run laps
// (actor 7 state 4, actor 8 state 5). The ball hits the runner, the caps fly,
// and afterwards the two swap directions. line selects the voice line.
func (vm *PTVM) PtC7LapCollision(this uint32, line int32, swapSelfFirst bool) {
	if vm.PTR(this, 112) == 0 {
		if vm.PTR(this, 12) == 4 {
			p := vm.PTF10005690(this, 0)
			vm.PtC7SetTarget(this, p)
		} else {
			partnerIndex := uint32(7)
			if swapSelfFirst {
				partnerIndex = 8
			}
			partner := vm.PTActorAddr(partnerIndex)
			p := [3]int32{
				vm.PTR(partner, 40),
				vm.PTR(partner, 44),
				vm.PTR(partner, 48),
			}
			vm.PtC7SetTarget(this, p)
		}
		vm.PtC7F1000E3E0(this, 0.0, 1)
	}
	if vm.PTR(this, 112) == vm.PTR(this, 120) {
		var sx, sz int32
		switch vm.PTR(this, 52) {
		case 0:
			sx, sz = 0, 1
		case 1:
			sx, sz = 1, 1
		case 2:
			sx, sz = 1, 0
		case 3:
			sx, sz = 1, -1
		case 4:
			sx, sz = 0, -1
		case 5:
			sx, sz = -1, -1
		case 6:
			sx, sz = -1, 0
		case 7:
			sx, sz = -1, 1
		}
		ball := vm.PTP(this + 16)
		if sx*vm.PTI(ball+48)+sz*vm.PTI(ball+56) <= 0 {
			vm.PTSB(this+1252, 1)
			vm.PTF10014040(18, 255)
		} else {
			vm.PTSB(this+1253, 1)
			vm.PTF10014040(19, 255)
		}
		vm.PTF10014080(line)
		vm.PtC7F1000E3E0(this, 0.0, 1)
		vm.PTSI(ball, 0)
		vm.PTSI(ball+60, 0)
		number := vm.PTW(this, 312)
		vm.PTF10004400(number+10, 50, false)
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTR(this, 112) == vm.PTR(this, 120)+90 {
		vm.PTF10005590(this, 30)
	}
	if vm.PTR(this, 112) == vm.PTR(this, 120)+119 {
		a7, a8 := vm.PTActorAddr(7), vm.PTActorAddr(8)
		d7, d8 := int32(4), int32(3)
		if vm.PTR(this, 12) == 4 {
			d7, d8 = 3, 4
		}
		if !swapSelfFirst {
			d7, d8 = d8, d7
		}
		lap := func(a uint32, dir int32) [3]int32 {
			if dir == 4 {
				return vm.PTF10005690(a, 0)
			}
			return vm.PTF100057A0(a, 0)
		}
		vm.PTSR(a7, 12, d7)
		p := lap(a7, d7)
		vm.PTSR(a7, 40, p[0])
		vm.PTSR(a7, 44, p[1])
		vm.PTSR(a7, 48, p[2])
		if !swapSelfFirst {
			vm.PTVcall(a7, 16, 0, 0)
		}
		vm.PTSR(a8, 12, d8)
		p = lap(a8, d8)
		vm.PTSR(a8, 40, p[0])
		vm.PTSR(a8, 44, p[1])
		vm.PTSR(a8, 48, p[2])
		if swapSelfFirst {
			vm.PTVcall(a8, 16, 0, 0)
		}
	}
}

// PtC7F1000D480 is sub_1000D480 (slot 8): the class's animation state
// machine. Record[16] is the state, record[112] the frame within it and
// record[120] the frame of the catch; the animation tables are built lazily
// into the DLL's data section.
func (vm *PTVM) PtC7F1000D480(this uint32) {
	switch vm.PTR(this, 16) {
	case 1:
		table := uint32(0x1002_3108)
		vm.PTPrefixTable(table, 0x1001_EF94, 0x1001_EFBC)
		pattern := vm.PTTableSeek(this, table, 0x1001_EF6C, 0x1001_EFBC)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_EFBC) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 2:
		// Laps, clockwise.
		p := vm.PTF10005690(this, 0)
		vm.PtC7SetTarget(this, p)
		first := vm.PTR(this, 112) == 0
		vm.PtC7F1000E430(this, first)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 3:
		// Laps, anticlockwise: if the partner is closer than 720 the step is
		// undone so the two do not overlap while lapping.
		saved := [3]int32{vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)}
		p := vm.PTF100057A0(this, 0)
		vm.PtC7SetTarget(this, p)
		first := vm.PTR(this, 112) == 0
		vm.PtC7F1000E430(this, first)
		partner := vm.PTActorAddr(8)
		if PTDistance(
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
			float64(vm.PTR(partner, 40)),
			float64(vm.PTR(partner, 48)),
		) < 720.0 {
			vm.PTSR(this, 40, saved[0])
			vm.PTSR(this, 44, saved[1])
			vm.PTSR(this, 48, saved[2])
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 4:
		vm.PtC7LapCollision(this, 72, true)
	case 5:
		vm.PtC7CameraBeforeCatch(this)
		t, at := vm.PTR(this, 112), vm.PTR(this, 120)
		if t >= at-40 {
			table := uint32(0x1002_3130)
			vm.PTPrefixTable(table, 0x1001_EFE8, 0x1001_F010)
			offset := 40 - at
			vm.PTSR(this, 108, 0)
			count := vm.PTI(0x1001_F010)
			index := int32(0)
			for index < count-1 && offset+vm.PTR(this, 112) >= vm.PTI(table+4*uint32(index)) {
				index++
				vm.PTSR(this, 108, index)
			}
			pattern := vm.PTI(0x1001_EFC0 + 4*uint32(vm.PTR(this, 108)))
			vm.PTF10005090(this, pattern, 100)
			if offset+vm.PTR(this, 112) == 40 {
				vm.PtC7F1000E5D0(this)
				vm.PTF10014040(13, 255)
				vm.PTF10014080(70)
			}
			vm.PTSR(this, 112, vm.PTR(this, 112)+1)
			if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_F010) {
				vm.PTVcall(this, 16, 0, 0)
			}
		} else if vm.PtC7AtTarget(this) {
			vm.PTF10005090(this, 129, 100)
			vm.PTSR(this, 112, t+1)
		} else {
			vm.PtC7RunToCatch(this)
		}
	case 6:
		vm.PtC7CameraBeforeCatch(this)
		if vm.PTR(this, 112) >= vm.PTR(this, 120)-24 {
			vm.PtC7KeyedTable(
				this,
				ptC7AnimTable{0x1002_3180, 0x1001_F078, 0x1001_F088, 0x1001_F068},
				24,
				func() {
					vm.PtC7F1000E5D0(this)
					vm.PTF10014040(33, 255)
					vm.PTF10014080(73)
				},
			)
		} else if vm.PtC7AtTarget(this) {
			vm.PTF10005090(this, 149, 100)
			vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		} else {
			vm.PtC7RunToCatch(this)
		}
	case 7:
		vm.PtC7CameraBeforeCatch(this)
		if vm.PTR(this, 112) >= vm.PTR(this, 120)-6 {
			vm.PtC7KeyedTable(
				this,
				ptC7AnimTable{0x1002_3190, 0x1001_F0A4, 0x1001_F0BC, 0x1001_F08C},
				6,
				func() {
					vm.PtC7F1000E5D0(this)
					vm.PTF10014040(33, 255)
					vm.PTF10014080(73)
				},
			)
		} else if vm.PtC7AtTarget(this) {
			vm.PtC7Fidget(this)
		} else {
			vm.PtC7RunToCatch(this)
		}
	case 8, 9:
		// The two heights of a lap catch: state 8 is the high ball, state 9
		// the low one; the throw tables are keyed differently.
		state := vm.PTR(this, 16)
		vm.PtC7CameraBeforeCatch(this)
		if vm.PTR(this, 112) == 0 {
			p := [3]int32{vm.PTW(this, 314), vm.PTW(this, 315), vm.PTW(this, 316)}
			vm.PtC7SetTarget(this, p)
		}
		lead := int32(10)
		t := ptC7AnimTable{0x1002_31A8, 0x1001_F0D0, 0x1001_F0E0, 0x1001_F0C0}
		if state == 9 {
			lead = 6
			t = ptC7AnimTable{0x1002_31B8, 0x1001_F0FC, 0x1001_F114, 0x1001_F0E4}
		}
		if vm.PTR(this, 112) >= vm.PTR(this, 120)-lead {
			partner := vm.PTActorAddr(8)
			vm.PtC7KeyedTable(this, t, lead, func() {
				vm.PtC7ThrowToPartner(this, partner, 5)
				vm.PTF10014040(33, 255)
				vm.PTF10014080(73)
			})
		} else if vm.PtC7AtTarget(this) {
			if state == 8 {
				vm.PTF10005090(this, 149, 100)
				vm.PTSR(this, 112, vm.PTR(this, 112)+1)
			} else {
				vm.PtC7Fidget(this)
			}
		} else {
			vm.PtC7RunToCatch(this)
		}
	case 10:
		vm.PtC7F1000E270(this)
	case 11:
		vm.PtC7CameraBeforeCatch(this)
		t, at := vm.PTR(this, 112), vm.PTR(this, 120)
		if t >= at-40 {
			table := uint32(0x1002_3158)
			vm.PTPrefixTable(table, 0x1001_F03C, 0x1001_F064)
			offset := 40 - at
			vm.PTSR(this, 108, 0)
			count := vm.PTI(0x1001_F064)
			index := int32(0)
			for index < count-1 && offset+vm.PTR(this, 112) >= vm.PTI(table+4*uint32(index)) {
				index++
				vm.PTSR(this, 108, index)
			}
			pattern := vm.PTI(0x1001_F014+4*uint32(vm.PTR(this, 108))) + 10
			vm.PTF10005090(this, pattern, 100)
			if offset+vm.PTR(this, 112) == vm.PTI(0x1002_316C) {
				vm.PtC7F1000E550(this)
				vm.PTF10014040(13, 255)
				vm.PTF10014080(70)
			}
			mark := vm.PTI(0x1002_3178)
			if offset+vm.PTR(this, 112) == mark+60 {
				vm.PTF10014080(68)
			}
			if vm.PTR(this, 112) == mark+180 {
				vm.PTSG(this, 160, 123)
				vm.PTSG(this, 168, 0)
			}
		} else {
			vm.PTF10005090(this, 139, 100)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 12:
		first := PTBoolInt32(vm.PTR(this, 112) == 0)
		vm.PtC7F1000E3E0(this, 20.0, first)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 13:
		home := [3]int32{vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)}
		vm.PtC7SetTarget(this, home)
		first := PTBoolInt32(vm.PTR(this, 112) == 0)
		vm.PtC7F1000E3E0(this, 20.0, first)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PtC7AtTarget(this) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// PtC7F1000E270 is sub_1000E270 (state 10): the ball bounces off the actor
// and a cut-in follows. The ball keeps its position but gets the negated
// velocity of its incoming record, scaled to a tenth of the speed.
func (vm *PTVM) PtC7F1000E270(this uint32) {
	table := uint32(0x1002_31D0)
	vm.PTPrefixTable(table, 0x1001_F134, 0x1001_F150)
	pattern := vm.PTTableSeek(this, table, 0x1001_F118, 0x1001_F150)
	vm.PTF10005090(this, pattern, 100)
	if vm.PTR(this, 112) == 0 {
		vm.PTF10014040(16, 255)
		vm.PTF10014080(71)
		ball := vm.PTP(this + 16)
		v := func(n uint32) int32 { return vm.PTI(ball + 4*n) }
		x, y, z := v(6), v(7), v(8)
		dx, dy, dz := -v(12), -v(13), -v(14)
		speed := PTFtol(float64(v(15)) * 0.1)
		vm.PTF10002BD0(x, y, z, dx, dy, dz, speed, 0)
		number := vm.PTW(this, 312)
		vm.PTF10004400(number+10, 50, false)
	}
	if vm.PTR(this, 112) == 80 {
		vm.PTF10014080(67)
	}
	if vm.PTR(this, 112) == 120 {
		vm.PTSG(this, 160, 123)
		vm.PTSG(this, 168, 0)
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
}
