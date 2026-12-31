// pt00_class8.go ports crates/reallive/src/pt00/actors/class8.rs: actor 8
// (vtable 0x1001C164), actor 7's partner.
//
// The Rust port keeps every actor method in one impl Pt00, so class8.rs calls
// helpers written in class7.rs (lap_catch, lap_collision, f_1000e3e0,
// f_1000e430, throw_to_partner), class1.rs (at_home, at_target, set_target),
// class2.rs (hold_ball, go_to_target) and class4.rs (camera_before_catch).
// The Go port splits the actors into one file per Rust file, so this file
// carries its own PtC8-prefixed copies of those helpers instead of relying on
// another class file being present.
package vm

// ptC8Receive is RECEIVE: animation rows by facing for state 9: approach
// (three frames), then holding and settling.
var ptC8Receive = [4][5]int32{
	{150, 149, 148, 149, 150},
	{32, 143, 142, 143, 32},
	{28, 145, 144, 145, 28},
	{24, 147, 146, 147, 24},
}

// ptC8Clamp is i32::clamp.
func ptC8Clamp(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ---- actor kind registration ---------------------------------------------

// ptC8Class is the constructor of one actor class the DLL selects by vtable.
type ptC8Class struct {
	size  uint32
	build func(vm *PTVM, index int32, addr uint32) PTActor
}

// ptC8Classes is this file's actor-kind registry. PTConstruct in pt00.go
// builds the actors from its own hard-coded class list, so this table records
// the mapping of the class this file implements (actor 8, vtable 0x1001C164,
// size 0x4F4, exactly PTConstruct's classes[8]) and lets a later PTConstruct
// consult it without touching this file.
var ptC8Classes = map[uint32]ptC8Class{}

func init() {
	ptC8Classes[0x1001_C164] = ptC8Class{
		size: 0x4F4,
		build: func(vm *PTVM, index int32, addr uint32) PTActor {
			return &PTC8{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
		},
	}
}

// ---- the actor object ----------------------------------------------------

// PTC8 is the Go form of class8.rs. The behaviour lives in the PtC8* methods
// of PTVM (the Go form of impl Pt00); this type only routes the three vtable
// slots class8.rs overrides.
type PTC8 struct {
	PTBase
}

var _ PTActor = (*PTC8)(nil)

// PTBallIncoming is slot 6 (sub_1000E7F0).
func (c *PTC8) PTBallIncoming() { c.VM.PtC8F1000e7f0(c.Addr) }

// PTRun is slot 7 (sub_1000E840).
func (c *PTC8) PTRun() { c.VM.PtC8F1000e840(c.Addr) }

// PTAnimate is slot 8 (sub_1000EE90).
func (c *PTC8) PTAnimate() { c.VM.PtC8F1000ee90(c.Addr) }

// ---- class8.rs -----------------------------------------------------------

// PtC8F1000e7f0 is sub_1000E7F0 (slot 6).
func (vm *PTVM) PtC8F1000e7f0(this uint32) {
	switch vm.PTR(this, 12) {
	case 3, 4:
		if !vm.PtC8LapCatch(this, false) {
			vm.PTSR(this, 24, 0)
		}
	case 0:
		if !vm.PtC8F1000e8c0(this) {
			vm.PTSR(this, 24, 0)
		}
	}
}

// PtC8F1000e840 is sub_1000E840 (slot 7).
func (vm *PTVM) PtC8F1000e840(this uint32) {
	var state int32
	switch vm.PTR(this, 12) {
	case 4:
		state = 3
	case 3:
		state = 4
	default:
		if vm.PTG(this, 360) == 1 {
			state = 2
		} else if vm.PtC8AtHome(this) {
			state = 1
		} else {
			state = 12
		}
	}
	vm.PTVcall(this, 20, state, 0)
}

// PtC8F1000e8c0 is sub_1000E8C0: run under a fly ball (offset for the glove),
// or in the practice mode F[90], wait for it.
func (vm *PTVM) PtC8F1000e8c0(this uint32) bool {
	found := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	if vm.PTG(this, 360) != 1 {
		frame := int32(42)
		reach := int32(300)
		for p := uint32(0x1002_26E4); p < 0x1002_299C; p += 36 {
			v := func(n uint32) int32 { return vm.PTI(p + 4*n) }
			d := PTSegmentFoot(
				float64(v(0)-300),
				float64(v(2)+200),
				float64(v(9)-300),
				float64(v(11)+200),
				float64(vm.PTR(this, 40)),
				float64(vm.PTR(this, 48)),
			).Distance
			if float64(reach) > d &&
				float64(v(10)-vm.PTR(this, 44)) < 300.0 &&
				vm.PTF10004310(v(9), v(11), nil) == 0 &&
				d < best {
				best = d
				vm.PTVcall(this, 20, 6, 0)
				vm.PtC8SetTarget(this, [3]int32{v(9) - 300, 0, v(11) + 200})
				vm.PTSR(this, 120, frame)
				vm.PTF10005460(this)
				found = true
			}
			frame += 3
			reach += 60
		}
		return found
	}
	frame := int32(40)
	for p := uint32(0x1002_26CC); p < 0x1002_299C; p += 36 {
		v := func(n uint32) int32 { return vm.PTI(p + 4*n) }
		height := float64(v(10) - vm.PTR(this, 44))
		d := PTSegmentFoot(
			float64(v(0)),
			float64(v(2)),
			float64(v(9)),
			float64(v(11)),
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
		).Distance
		if d < best && d < 240.0 && height < 400.0 {
			best = d
			vm.PTVcall(this, 20, 7, 0)
			here := [3]int32{vm.PTR(this, 40), 0, vm.PTR(this, 48)}
			vm.PtC8SetTarget(this, here)
			vm.PTSR(this, 120, frame)
			vm.PTF10005460(this)
			found = true
		}
		frame += 3
	}
	return found
}

// PtC8F1000ee90 is sub_1000EE90 (slot 8).
func (vm *PTVM) PtC8F1000ee90(this uint32) {
	state := vm.PTR(this, 16)
	switch state {
	case 1, 2:
		var table, source, count, patterns uint32
		if state == 1 {
			table, source, count, patterns = 0x1002_31EC, 0x1001_F184, 0x1001_F1B4, 0x1001_F154
		} else {
			table, source, count, patterns = 0x1002_321C, 0x1001_F1E8, 0x1001_F218, 0x1001_F1B8
		}
		vm.PTPrefixTable(table, source, count)
		if vm.PTR(this, 112) == 0 {
			start := vm.PTRand() % 36
			vm.PTSR(this, 112, start)
		}
		pattern := vm.PTTableStep(this, table, patterns)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTTableTotal(table, count) <= vm.PTR(this, 112) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 3:
		p := vm.PTF10005690(this, 0)
		vm.PtC8SetTarget(this, p)
		first := vm.PTR(this, 112) == 0
		vm.PtC8F1000e430(this, first)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 4:
		saved := [3]int32{vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)}
		p := vm.PTF100057A0(this, 0)
		vm.PtC8SetTarget(this, p)
		first := vm.PTR(this, 112) == 0
		vm.PtC8F1000e430(this, first)
		partner := vm.PTActorAddr(7)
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
	case 5:
		vm.PtC8LapCollision(this, 81, false)
	case 6, 7, 8:
		vm.PtC8CameraBeforeCatch(this)
		if state == 8 && vm.PTR(this, 112) == 0 {
			p := [3]int32{vm.PTW(this, 314), vm.PTW(this, 315), vm.PTW(this, 316)}
			vm.PtC8SetTarget(this, p)
		}
		var lead int32
		var table, source, count, patterns uint32
		switch state {
		case 6:
			lead, table, source, count, patterns = 42, 0x1002_324C, 0x1001_F244, 0x1001_F26C, 0x1001_F21C
		case 7:
			lead, table, source, count, patterns = 40, 0x1002_3274, 0x1001_F298, 0x1001_F2C0, 0x1001_F270
		default:
			lead, table, source, count, patterns = 10, 0x1002_329C, 0x1001_F2E4, 0x1001_F304, 0x1001_F2C4
		}
		if vm.PTR(this, 112) >= vm.PTR(this, 120)-lead {
			vm.PTPrefixTable(table, source, count)
			offset := lead - vm.PTR(this, 120)
			pattern := vm.PTI(patterns + 4*uint32(vm.PTR(this, 108)))
			vm.PTF10005090(this, pattern, 100)
			if offset+vm.PTR(this, 112) == lead {
				if state == 8 {
					partner := vm.PTActorAddr(7)
					vm.PtC8ThrowToPartner(this, partner, 4)
				} else {
					ball := vm.PTP(this + 16)
					x, y, z := vm.PTI(ball+24), vm.PTI(ball+28), vm.PTI(ball+32)
					vm.PTThrowAtTarget(x, y, z, 700, 300)
				}
				vm.PTF10014040(13, 255)
				vm.PTF10014080(80)
			}
			vm.PTSR(this, 112, vm.PTR(this, 112)+1)
			index := vm.PTR(this, 108)
			if vm.PTI(table+4*uint32(index)) <= offset+vm.PTR(this, 112) {
				vm.PTSR(this, 108, index+1)
				if vm.PTI(count) <= vm.PTR(this, 108) {
					vm.PTVcall(this, 16, 0, 0)
				}
			}
		} else if state == 7 {
			vm.PTF10005090(this, 162, 100)
			vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		} else if vm.PtC8AtTarget(this) {
			vm.PTF10005090(this, 129, 100)
			vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		} else {
			first := PTBoolInt32(vm.PTR(this, 112) == 0)
			vm.PtC8F1000e3e0(this, 20.0, first)
			vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		}
	// Taking a relay from actor 9.
	case 9:
		if vm.PTR(this, 112) == 0 {
			from := vm.PTActorAddr(9)
			facing := PTDirection8(
				float64(vm.PTR(from, 40)-vm.PTR(this, 40)),
				float64(vm.PTR(from, 48)-vm.PTR(this, 48)),
				vm.PTR(this, 52),
			)
			var row int32
			switch facing {
			case 5:
				row = 3
			case 6:
				row = 2
			case 7:
				row = 1
			default:
				row = 0
			}
			vm.PTSR(this, 52, row)
		}
		row := ptC8Receive[ptC8Clamp(vm.PTR(this, 52), 0, 3)]
		t, at := vm.PTR(this, 112), vm.PTR(this, 120)
		var pattern int32
		switch {
		case t >= at:
			if t < at+8 {
				pattern = row[3]
			} else {
				pattern = row[4]
			}
		case t < 8:
			pattern = row[0]
		case t >= 16:
			pattern = row[2]
		default:
			pattern = row[1]
		}
		vm.PTF10005090(this, pattern, 100)
		if t == at {
			vm.PtC8HoldBall(this)
			vm.PTF10014040(15, 255)
			vm.PTF10014080(82)
		}
		if t >= at {
			vm.PTVcall(this, 20, 10, 0)
		} else {
			vm.PTSR(this, 112, t+1)
		}
	case 10:
		table := uint32(0x1002_32BC)
		vm.PTPrefixTable(table, 0x1001_F33C, 0x1001_F370)
		index := int32(0)
		for vm.PTR(this, 112) >= vm.PTI(table+4*uint32(index)) {
			index++
			if index > 1000 {
				break
			}
		}
		count := vm.PTI(0x1001_F370)
		vm.PTSR(this, 108, ptC8Clamp(index, 0, PTMaxInt32(count-1, 0)))
		pattern := vm.PTI(0x1001_F308 + 4*uint32(vm.PTR(this, 108)))
		vm.PTF10005090(this, pattern, 100)
		t := vm.PTR(this, 112)
		if t == vm.PTI(table) {
			x := vm.PTR(this, 40) - 240
			y := vm.PTR(this, 44) + 400
			z := vm.PTR(this, 48) - 1
			vm.PTF10002BD0(x, y, z, 0, 1, 0, 0, 130)
		}
		if t == vm.PTI(0x1002_32D0) {
			vm.PtC8HoldBall(this)
			ball := vm.PTP(this + 16)
			vm.PTSR(this, 56, vm.PTI(ball+24))
			vm.PTSR(this, 60, vm.PTI(ball+28))
			vm.PTSR(this, 64, vm.PTI(ball+32))
		}
		if t == vm.PTI(0x1002_32E0) {
			x, y, z := vm.PTR(this, 56), vm.PTR(this, 60), vm.PTR(this, 64)
			vm.PTThrowAtTarget(x, y, z, 700, 300)
		}
		vm.PTSR(this, 112, t+1)
		if vm.PTR(this, 112) >= vm.PTTableTotal(table, 0x1001_F370) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 11:
		first := PTBoolInt32(vm.PTR(this, 112) == 0)
		vm.PtC8F1000e3e0(this, 20.0, first)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 12:
		home := [3]int32{vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)}
		vm.PtC8SetTarget(this, home)
		first := PTBoolInt32(vm.PTR(this, 112) == 0)
		vm.PtC8F1000e3e0(this, 20.0, first)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PtC8AtTarget(this) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// ---- helpers shared with other Rust actor files --------------------------

// PtC8AtHome is class1.rs at_home: is the actor at its home position?
func (vm *PTVM) PtC8AtHome(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}

// PtC8AtTarget is class1.rs at_target: is the actor at its target?
func (vm *PTVM) PtC8AtTarget(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtC8SetTarget is class1.rs set_target: records the target position.
func (vm *PTVM) PtC8SetTarget(this uint32, p [3]int32) {
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtC8GoToTarget is class2.rs go_to_target: teleports onto the target.
func (vm *PTVM) PtC8GoToTarget(this uint32) {
	vm.PTSR(this, 40, vm.PTR(this, 68))
	vm.PTSR(this, 44, vm.PTR(this, 72))
	vm.PTSR(this, 48, vm.PTR(this, 76))
}

// PtC8HoldBall is class2.rs hold_ball: takes the ball out of play (a catch).
func (vm *PTVM) PtC8HoldBall(this uint32) {
	ball := vm.PTP(this + 16)
	vm.PTSI(ball, 0)
	vm.PTSI(ball+60, 0)
}

// PtC8CameraBeforeCatch is class4.rs camera_before_catch: points the camera at
// the fielder 50 frames before the catch.
func (vm *PTVM) PtC8CameraBeforeCatch(this uint32) {
	if vm.PTR(this, 112) == vm.PTR(this, 120)-50 {
		number := vm.PTW(this, 312)
		vm.PTF10004400(number+10, 50, false)
	}
}

// PtC8CapSet is class7.rs cap_set: pattern offset for the actor's cap
// (bytes 1252/1253 of the object).
func (vm *PTVM) PtC8CapSet(this uint32) int32 {
	var set int32
	if vm.PTB(this+1252) != 0 {
		set += 0x20
	}
	if vm.PTB(this+1253) != 0 {
		set += 0x40
	}
	return set
}

// PtC8F1000e3e0 is class7.rs sub_1000E3E0: walks to the target.
func (vm *PTVM) PtC8F1000e3e0(this uint32, step float64, first int32) {
	set := vm.PtC8CapSet(this)
	vm.PTF10005310(this, 0, set, first)
	vm.PTF10005100(this, step)
}

// PtC8F1000e430 is class7.rs sub_1000E430 / sub_1000FC80: follows the lap
// circle exactly.
func (vm *PTVM) PtC8F1000e430(this uint32, first bool) {
	set := vm.PtC8CapSet(this)
	var facing int32
	if vm.PTR(this, 12) == 4 {
		facing = vm.PTF100056F0(this, 0)
	} else {
		facing = vm.PTF10005800(this, 0)
	}
	vm.PTSR(this, 52, facing)
	a2 := PTBoolInt32(first)
	var mirror, pattern int32
	if facing >= 0 && facing <= 7 {
		mirror, pattern = 100, set+4*facing
	} else {
		mirror, pattern = a2, a2
	}
	if first {
		vm.PTF100050C0(this, 0, mirror, pattern, false)
	} else if mirror != vm.PTR(this, 96) || pattern != vm.PTR(this, 100) {
		vm.PTF100050C0(this, 0, mirror, pattern, true)
	}
	vm.PtC8GoToTarget(this)
}

// PtC8ThrowToPartner is class7.rs throw_to_partner: a long throw to the
// partner, who runs to catch it.
func (vm *PTVM) PtC8ThrowToPartner(this, partner uint32, state int32) {
	ball := vm.PTP(this + 16)
	vm.PTSI(ball+28, 400)
	bx, bz := vm.PTI(ball+24), vm.PTI(ball+32)
	px, pz := vm.PTR(partner, 40), vm.PTR(partner, 48)
	d := PTDistance(float64(bx), float64(bz), float64(px), float64(pz))
	time := d * 0.01
	x, y, z := bx, vm.PTI(ball+28), bz
	// The DLL passes an uninitialised y component; it is taken as 0.
	vm.PTF10002BD0(
		x,
		y,
		z,
		PTFtol(float64(px-bx)/d*1000.0),
		0,
		PTFtol(float64(pz-bz)/d*1000.0),
		1000,
		PTFtol(time*6.0),
	)
	vm.PTVcall(partner, 20, state, 0)
	vm.PTF10005460(partner)
	vm.PTSR(partner, 120, PTFtol(time))
	vm.PTF10004400(1, 50, false)
}

// PtC8LapCatch is class7.rs sub_1000D0D0 (actor 7) / sub_1000EBB0 (actor 8):
// while both run laps, meet the ball where the lap crosses its path.
func (vm *PTVM) PtC8LapCatch(this uint32, lowAndHigh bool) bool {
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
				point := func(at int32) [3]int32 {
					if clockwise {
						return vm.PTF10005690(this, at)
					}
					return vm.PTF100057A0(this, at)
				}
				here := point(lead)
				before := point(lead - 10)
				bx := vm.PTI(v16)
				bz := vm.PTI(v16 + 8)
				dot := float64((here[0]-before[0])*(bx-here[0]) + (here[2]-before[2])*(bz-here[2]))
				mode := vm.PTR(this, 12)
				if (mode == 4 && dot > 0.0) || (mode == 3 && dot < 0.0) {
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

// PtC8LapCollision is class7.rs lap_collision: the collision while both run
// laps (actor 7 state 4, actor 8 state 5): the ball hits the runner; the caps
// fly; afterwards the two swap directions.
func (vm *PTVM) PtC8LapCollision(this uint32, line int32, swapSelfFirst bool) {
	if vm.PTR(this, 112) == 0 {
		if vm.PTR(this, 12) == 4 {
			p := vm.PTF10005690(this, 0)
			vm.PtC8SetTarget(this, p)
		} else {
			n := uint32(7)
			if swapSelfFirst {
				n = 8
			}
			partner := vm.PTActorAddr(n)
			p := [3]int32{vm.PTR(partner, 40), vm.PTR(partner, 44), vm.PTR(partner, 48)}
			vm.PtC8SetTarget(this, p)
		}
		vm.PtC8F1000e3e0(this, 0.0, 1)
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
		vm.PtC8F1000e3e0(this, 0.0, 1)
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
		var d7, d8 int32
		if vm.PTR(this, 12) == 4 {
			d7, d8 = 3, 4
		} else {
			d7, d8 = 4, 3
		}
		if !swapSelfFirst {
			d7, d8 = d8, d7
		}
		lap := func(at uint32, dir int32) [3]int32 {
			if dir == 4 {
				return vm.PTF10005690(at, 0)
			}
			return vm.PTF100057A0(at, 0)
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
