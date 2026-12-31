// pt00_class3.go ports class3.rs: actor class 3 (vtable 0x1001C1F4).
//
// The Rust class only implements three vtable slots (6 PTBallIncoming,
// 7 PTRun, 8 PTAnimate) plus private helpers. Those helpers call base
// helpers that class1.rs defines (at_home, at_target, chase_landing,
// fly_catch, pitch_catch, patrol, scene_set, set_target, f_1000ac70).
// They are ported here under the ptC3 prefix so this file is self-contained
// while the other actor classes are ported in separate files.
package vm

// ---- actor kind ----------------------------------------------------------

// ptC3Actor is the Go form of actor class 3. It only overrides the slots
// class3.rs implements; everything else stays PTBase.
type ptC3Actor struct {
	PTBase
}

var _ PTActor = (*ptC3Actor)(nil)

// ptC3NewActor builds a class-3 actor on an object allocated by PTAlloc.
func ptC3NewActor(vm *PTVM, index int32, object uint32) PTActor {
	return &ptC3Actor{PTBase: PTBase{VM: vm, Index: index, Addr: object}}
}

// ptC3Kinds maps the DLL vtable of each class-3 actor to its Go
// constructor. PTConstruct builds the 20 actors from the DLL's class table;
// this mirrors the class-3 entry (0x1001_C1F4) so the kind can also be built
// from a vtable alone.
var ptC3Kinds = map[uint32]func(*PTVM, int32, uint32) PTActor{}

func init() {
	ptC3Kinds[0x1001_C1F4] = ptC3NewActor
}

// PTBallIncoming is slot 6 (sub_100095B0).
func (a *ptC3Actor) PTBallIncoming() { a.VM.PtC3F100095B0(a.Addr) }

// PTRun is slot 7 (sub_10009630).
func (a *ptC3Actor) PTRun() { a.VM.PtC3F10009630(a.Addr) }

// PTAnimate is slot 8 (sub_10009B60).
func (a *ptC3Actor) PTAnimate() { a.VM.PtC3F10009B60(a.Addr) }

// ---- class 3 methods -----------------------------------------------------

// PtC3F100095B0 is sub_100095B0 (slot 6): react to an incoming ball.
func (vm *PTVM) PtC3F100095B0(this uint32) {
	// The arms keep the Rust match order: the `_ if` arm is tried before
	// the literal 0 arm.
	switch mode := vm.PTR(this, 12); {
	case mode == 3:
		if !vm.PtC3F100099D0(this) {
			vm.PTSR(this, 24, 0)
		}
	case mode == 8:
		if !vm.PtC3PitchCatch(this, 9, 3) {
			vm.PTSR(this, 24, 0)
		}
	case vm.PTF10005500(this):
		if !vm.PtC3PitchCatch(this, 9, 3) {
			vm.PTSR(this, 24, 0)
		}
	case mode == 0:
		vm.PTF10004EF0(this)
	}
}

// PtC3F10009630 is sub_10009630 (slot 7): decide the next action.
func (vm *PTVM) PtC3F10009630(this uint32) {
	if vm.PTF10005500(this) {
		if vm.PtC3AtHome(this) {
			if vm.PTR(this, 16) != 2 {
				vm.PTVcall(this, 20, 1, 0)
			}
		} else {
			vm.PTVcall(this, 20, 15, 0)
			vm.PTSR(this, 68, vm.PTR(this, 28))
			vm.PTSR(this, 72, vm.PTR(this, 32))
			vm.PTSR(this, 76, vm.PTR(this, 36))
		}
		return
	}
	switch vm.PTR(this, 12) {
	case 8:
		state := int32(5)
		if vm.PTB(0x1002_29EC) != 0 {
			state = 6
		}
		vm.PTVcall(this, 20, state, 0)
	case 3:
		vm.PTVcall(this, 20, 7, 0)
	case 0:
		if vm.PTR(this, 24) == 1 {
			if !vm.PtC3FlyCatch(this, 11, 12) {
				vm.PtC3ChaseLanding(this)
				vm.PTVcall(this, 20, 14, 0)
			}
		} else {
			vm.PTVcall(this, 20, 10, 0)
		}
	}
}

// PtC3F100099D0 is sub_100099D0: take a pitch that comes close.
func (vm *PTVM) PtC3F100099D0(this uint32) bool {
	ball := vm.PTP(this + 16)
	if PTDistance(
		float64(vm.PTI(ball+24)),
		float64(vm.PTI(ball+32)),
		float64(vm.PTR(this, 40)),
		float64(vm.PTR(this, 48)),
	) >= 600.0 || vm.PTI(ball+32) >= vm.PTR(this, 48) {
		return false
	}
	vm.PTVcall(this, 20, 8, 0)
	vm.PTSR(this, 56, vm.PTR(this, 40))
	vm.PTSR(this, 60, vm.PTR(this, 44))
	vm.PTSR(this, 64, vm.PTR(this, 48))
	vm.PTSR(this, 68, vm.PTR(this, 36)+vm.PTR(this, 40)-vm.PTR(this, 48))
	vm.PTSR(this, 72, 0)
	vm.PTSR(this, 76, vm.PTR(this, 40)+vm.PTR(this, 48)-vm.PTR(this, 28))
	vm.PTF10005460(this)
	number := vm.PTW(this, 312)
	vm.PTF10004400(number+10, 50, false)
	return true
}

// PtC3CatchAtFrame is catch_at_frame: catches at record[120] (low/high
// pattern depending on the handedness of the catch).
func (vm *PTVM) PtC3CatchAtFrame(this uint32, high bool, patterns [2]int32, line int32) {
	if vm.PTR(this, 112) == vm.PTR(this, 120)-50 {
		number := vm.PTW(this, 312)
		vm.PTF10004400(number+10, 50, false)
	}
	t, at := vm.PTR(this, 112), vm.PTR(this, 120)
	if !high {
		if t < at {
			if vm.PtC3AtTarget(this) {
				vm.PTF10005090(this, patterns[1], 100)
			} else {
				first := PTBoolInt32(t == 0)
				vm.PTF10005310(this, 0, 108, first)
				vm.PTF10005100(this, 15.0)
			}
		}
	} else if t >= at {
		vm.PTF10005090(this, patterns[0], 100)
	} else if vm.PtC3AtTarget(this) {
		vm.PTF10005090(this, patterns[1], 100)
	} else {
		first := PTBoolInt32(t == 0)
		vm.PTF10005310(this, 0, 108, first)
		vm.PTF10005100(this, 15.0)
	}
	if vm.PTR(this, 112) == vm.PTR(this, 120) {
		vm.PTF10005480(this)
		vm.PTF10014040(15, 255)
		vm.PTF10014080(line)
	}
	if !high && vm.PTR(this, 120) <= vm.PTR(this, 112) {
		vm.PTF10005090(this, patterns[0], 100)
	}
	t = vm.PTR(this, 112)
	if t == vm.PTR(this, 120)+48 {
		vm.PTVcall(this, 20, 13, 0)
	} else {
		vm.PTSR(this, 112, t+1)
	}
}

// ptC3SceneSets are the six (count_at, patterns, source, table) sets of
// state 2's scene animation, indexed by this[311].
var ptC3SceneSets = [6][4]uint32{
	{0x1001_E8C4, 0x1001_E8B4, 0x1001_E8BC, 0x1002_2E00},
	{0x1001_E8D8, 0x1001_E8C8, 0x1001_E8D0, 0x1002_2E08},
	{0x1001_E924, 0x1001_E8DC, 0x1001_E900, 0x1002_2E10},
	{0x1001_E938, 0x1001_E928, 0x1001_E930, 0x1002_2E34},
	{0x1001_E98C, 0x1001_E93C, 0x1001_E964, 0x1002_2E3C},
	{0x1001_E9C0, 0x1001_E990, 0x1001_E9A8, 0x1002_2E64},
}

// PtC3F10009B60 is sub_10009B60 (slot 8): the actor's animation states.
func (vm *PTVM) PtC3F10009B60(this uint32) {
	switch vm.PTR(this, 16) {
	case 1:
		vm.PTF10005090(this, 48, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 2:
		vm.PtC3SceneSet(this, ptC3SceneSets[:], false)
	case 3:
		table := uint32(0x1002_2E7C)
		vm.PTPrefixTable(table, 0x1001_E9CC, 0x1001_E9D4)
		pattern := vm.PTTableSeek(this, table, 0x1001_E9C4, 0x1001_E9D4)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == 0 {
			vm.PTSR(this, 128, 6)
			vm.PTSR(this, 132, 1)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTG(this, 3232) == 1 && vm.PTG(this, 4176) != 3 {
			vm.PTVcall(this, 20, 1, 0)
		}
		if vm.PTG(this, 3232) == 5 && vm.PTG(this, 4816) != 7 {
			vm.PTVcall(this, 20, 1, 0)
		}
	// Hopping sideways with the thrown cap and glove.
	case 4:
		table := uint32(0x1002_2F20)
		vm.PTPrefixTable(table, 0x1001_EB2C, 0x1001_EB40)
		pattern := vm.PTTableSeek(this, table, 0x1001_EB18, 0x1001_EB40)
		vm.PTF10005090(this, pattern, 100)
		t := vm.PTR(this, 112)
		slide := vm.PTI(0x1002_2F2C)
		vm.PTSR(this, 40, vm.PTR(this, 28)+3*ptC3MinInt32(t, slide))
		hop := vm.PTI(0x1002_2F24)
		var a2, a3, a4 int32
		if t >= hop {
			a2, a3, a4 = hop, (hop+slide)/2, 30
		} else {
			a2, a3, a4 = 0, hop/2, 50
		}
		vm.PTSR(this, 44, PTMaxInt32(PTArc(t, a2, a3, a4), 0))
		vm.PtC3F1000A4E0(this)
		vm.PtC3F1000A600(this)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 5:
		vm.PTF10005090(this, 33, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 6:
		vm.PTSR(this, 20, 0)
		vm.PTSI(0x1001_E9F8, 232)
		table := uint32(0x1002_2E84)
		vm.PTPrefixTable(table, 0x1001_E9F8, 0x1001_EA18)
		total := vm.PTTableTotal(table, 0x1001_EA18)
		if total == 0 {
			return
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)%total)
		// Half a cycle out of phase with actor 1.
		phase := (vm.PTR(this, 112) + total/2) % total
		vm.PTSR(this, 108, 0)
		count := vm.PTI(0x1001_EA18)
		index := int32(0)
		for index < count-1 && phase >= vm.PTI(table+4*uint32(index)) {
			index++
			vm.PTSR(this, 108, index)
		}
		pattern := vm.PTI(0x1001_E9D8 + 4*uint32(vm.PTR(this, 108)))
		vm.PTF10005090(this, pattern, 100)
		if phase == vm.PTI(table) {
			for _, off := range []uint32{7324, 7356, 7360, 7364} {
				vm.PTSG(this, off, 0)
			}
		}
		if phase == vm.PTI(0x1002_2E94) {
			vm.PTSG(this, 7324, 1)
			vm.PTSG(this, 7328, vm.PTR(this, 40))
			vm.PTSG(this, 7332, 300)
			vm.PTSG(this, 7336, vm.PTR(this, 48))
			vm.PTSG(this, 7340, vm.PTG(this, 7328))
			vm.PTSG(this, 7344, vm.PTG(this, 7332))
			vm.PTSG(this, 7348, vm.PTG(this, 7336))
			vm.PTSG(this, 7352, 0)
			vm.PTSG(this, 7356, -33)
			vm.PTSG(this, 7360, 72)
			vm.PTSG(this, 7364, 0)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 7:
		vm.PtC3F1000A730(this)
	case 8:
		table := uint32(0x1002_2F94)
		vm.PTPrefixTable(table, 0x1001_EC20, 0x1001_EC34)
		vm.PTTableSeek(this, table, 0x1001_EC0C, 0x1001_EC34)
		dx := vm.PTR(this, 68) - vm.PTR(this, 56)
		dz := vm.PTR(this, 76) - vm.PTR(this, 64)
		facing := PTDirection8(float64(dx), float64(dz), vm.PTR(this, 52))
		vm.PTSR(this, 52, facing)
		if facing >= 0 && facing <= 7 {
			base := vm.PTI(0x1001_EC0C + 4*uint32(vm.PTR(this, 108)))
			vm.PTF10005090(this, base+4*facing, 100)
		}
		step := PTMaxInt32(10*(60-vm.PTR(this, 112))/60, 0)
		vm.PTF10005100(this, float64(step))
		if vm.PTR(this, 112) == 0 {
			vm.PTF10014080(31)
		}
		if vm.PTR(this, 112) == vm.PTI(table+4) {
			vm.PTF10014040(20, 255)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_EC34) {
			vm.PTF10005590(this, 30)
		}
	case 9:
		table := uint32(0x1002_2EA4)
		vm.PTPrefixTable(table, 0x1001_EA98, 0x1001_EB14)
		if vm.PTR(this, 112) == 0 {
			ball := vm.PTP(this + 16)
			v := func(n uint32) int32 { return vm.PTI(ball + 4*n) }
			x, y, z := v(6), v(7), v(8)
			dx, dy, dz := v(12), v(13), v(14)
			speed := PTFtol(float64(v(15)) * 0.3)
			lift := PTFtol(float64(v(20)) * 0.3)
			vm.PTF10002BD0(x, y, z, dx, dy, dz, speed, lift)
			vm.PTF10014040(16, 255)
			vm.PTF10014080(30)
			number := vm.PTW(this, 312)
			vm.PTF10004400(number+10, 50, false)
			if vm.PTR(this, 12) == 7 {
				a1, a5 := vm.PTActorAddr(1), vm.PTActorAddr(5)
				vm.PTVcall(a1, 20, 9, 0)
				vm.PTVcall(a5, 20, 3, 0)
			}
		}
		pattern := vm.PTTableSeek(this, table, 0x1001_EA1C, 0x1001_EB14)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTI(table+8) {
			vm.PTSR(this, 128, 1)
			vm.PTSR(this, 132, 1)
		}
		if vm.PTR(this, 112) == vm.PTI(0x1002_2F1C) {
			vm.PTF100140A0(30)
			vm.PTSR(this, 128, 4)
			vm.PTSR(this, 132, 1)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_EB14) {
			vm.PTF10005590(this, 30)
		}
	case 10:
		vm.PtC3Patrol(this, 108)
	case 11:
		vm.PtC3CatchAtFrame(this, false, [2]int32{141, 142}, 32)
	case 12:
		vm.PtC3CatchAtFrame(this, true, [2]int32{143, 144}, 33)
	case 13:
		table := uint32(0x1002_2FA8)
		vm.PTPrefixTable(table, 0x1001_EC48, 0x1001_EC58)
		pattern := vm.PTTableSeek(this, table, 0x1001_EC38, 0x1001_EC58)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == 36 {
			vm.PtC3F1000AC70(this)
			vm.PTF10014040(6, 255)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_EC58) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 14:
		vm.PtC3WalkPlate(this)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 15:
		vm.PtC3WalkPlate(this)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PtC3AtHome(this) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// PtC3WalkPlate walks towards the target with pattern set 0 (in the field)
// or 108 (at the plate).
func (vm *PTVM) PtC3WalkPlate(this uint32) {
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	pattern := int32(108)
	if vm.PTR(this, 12) != 0 {
		pattern = 0
	}
	vm.PTF10005310(this, 0, pattern, first)
	vm.PTF10005100(this, 15.0)
}

// PtC3F1000A4E0 is sub_1000A4E0: the thrown cap (F[1810..=1814]).
func (vm *PTVM) PtC3F1000A4E0(this uint32) {
	table := uint32(0x1002_2F34)
	vm.PTPrefixTable(table, 0x1001_EB64, 0x1001_EB84)
	pattern := vm.PTTableSeek(this, table, 0x1001_EB44, 0x1001_EB84)
	vm.PTSG(this, 7256, pattern)
	if vm.PTR(this, 112) == 0 {
		vm.PTSG(this, 7240, 1)
	}
	t := vm.PTR(this, 112)
	span := vm.PTI(0x1002_2F38)
	x := vm.PTR(this, 28) - 5*(t+10)
	vm.PTSG(this, 7244, PTMaxInt32(x, vm.PTR(this, 28)-(5*span+50)))
	vm.PTSG(this, 7252, vm.PTR(this, 36))
	vm.PTSG(this, 7248, PTMaxInt32(PTArc(t, -span, 0, 50), 0))
}

// PtC3F1000A600 is sub_1000A600: the thrown glove (F[1815..=1819]).
func (vm *PTVM) PtC3F1000A600(this uint32) {
	table := uint32(0x1002_2F54)
	vm.PTPrefixTable(table, 0x1001_EBC8, 0x1001_EC08)
	pattern := vm.PTTableSeek(this, table, 0x1001_EB88, 0x1001_EC08)
	vm.PTSG(this, 7276, pattern)
	t := vm.PTR(this, 112)
	if t == vm.PTI(table) {
		vm.PTSG(this, 7260, 1)
	}
	span := vm.PTI(0x1002_2F88)
	x := vm.PTR(this, 40) - 2*t
	limit := vm.PTR(this, 40) - 2*span
	if limit <= x {
		vm.PTSG(this, 7264, x)
	} else {
		vm.PTSG(this, 7264, limit)
	}
	vm.PTSG(this, 7272, vm.PTR(this, 48))
	height := PTArc(t, vm.PTI(table), span/2, 400) + 400
	vm.PTSG(this, 7268, PTMaxInt32(height, 100))
}

// PtC3F1000A730 is sub_1000A730 (state 7): follow actor 10's trail,
// 50 frames behind.
func (vm *PTVM) PtC3F1000A730(this uint32) {
	leader := vm.PTActorAddr(10)
	p := vm.PTF10005510(leader, 50)
	vm.PtC3SetTarget(this, p)
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF10005310(this, 0, 0, first)
	vm.PTF10005100(this, 15.0)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
}

// ---- helpers shared with class 1 ----------------------------------------

// PtC3AtHome reports whether the actor stands at its home position.
func (vm *PTVM) PtC3AtHome(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}

// PtC3AtTarget reports whether the actor reached its target position.
func (vm *PTVM) PtC3AtTarget(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtC3SetTarget sets the target position (record[68..=76]).
func (vm *PTVM) PtC3SetTarget(this uint32, p [3]int32) {
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtC3ChaseLanding targets the nearest point of the ball's predicted path,
// or where it lands if that is nearer home.
func (vm *PTVM) PtC3ChaseLanding(this uint32) {
	foot := PTSegmentFoot(
		float64(vm.PTI(PTBall)),
		float64(vm.PTI(PTBall+8)),
		float64(vm.PTI(0x1002_29B4)),
		float64(vm.PTI(0x1002_29BC)),
		float64(vm.PTR(this, 40)),
		float64(vm.PTR(this, 48)),
	)
	ball := vm.PTP(this + 16)
	if float64(vm.PTI(ball+100)) <= foot.Y {
		vm.PTSR(this, 68, PTFtol(foot.X))
		vm.PTSR(this, 72, 0)
		vm.PTSR(this, 76, PTFtol(foot.Y))
	} else {
		vm.PTSR(this, 68, vm.PTI(ball+92))
		vm.PTSR(this, 72, 0)
		vm.PTSR(this, 76, vm.PTI(ball+100))
	}
}

// PtC3PitchCatch catches a pitch passing within reach: enter state when it
// arrives and set F[808] to flag (sub_10007430, sub_10009AB0).
func (vm *PTVM) PtC3PitchCatch(this uint32, state, flag int32) bool {
	frame := int32(0)
	point := uint32(PTBall)
	for {
		near := PTDistance(
			float64(vm.PTI(point)),
			float64(vm.PTI(point+8)),
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
		) < 160.0 &&
			float64(vm.PTI(point+4)-vm.PTR(this, 44)) < 600.0
		if near {
			break
		}
		point += 36
		frame += 3
		if point >= PTBall+1200 {
			return false
		}
	}
	vm.PTF10005570(this, state, frame)
	vm.PTF10005460(this)
	vm.PTSG(this, 3232, flag)
	return true
}

// PtC3FlyCatch catches a fly ball on its predicted path, low or high
// (sub_10007530, sub_10009810).
func (vm *PTVM) PtC3FlyCatch(this uint32, low, high int32) bool {
	caught := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(3)
	reach := int32(60)
	v4 := uint32(PTBall + 44)
	for v4 < 0x1002_29C8 {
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
		if d < best {
			reachF := float64(reach)
			state := int32(-1)
			if d >= reachF || height >= 300.0 {
				if d >= reachF || height >= 600.0 {
					state = -1
				} else {
					state = high
				}
			} else {
				state = low
			}
			if state >= 0 {
				best = d
				x, z := at(-2), at(0)
				vm.PTVcall(this, 20, state, 0)
				vm.PTSR(this, 68, x)
				vm.PTSR(this, 72, 0)
				vm.PTSR(this, 76, z)
				vm.PTSR(this, 120, frame)
				vm.PTF10005460(this)
				caught = true
			}
		}
		v4 += 36
		frame += 3
		reach += 45
	}
	return caught
}

// PtC3SceneSet plays the scene animation chosen by this[311] (sets 0 and 1
// share a table; with mirror, set 0 faces left and set 1 right).
func (vm *PTVM) PtC3SceneSet(this uint32, sets [][4]uint32, mirror bool) {
	set := vm.PTW(this, 311)
	if set == 99 || set < 0 || set > 6 {
		return
	}
	index := set
	if index < 1 {
		index = 1
	}
	info := sets[index-1]
	countAt, patterns, source, table := info[0], info[1], info[2], info[3]
	vm.PTPrefixTable(table, source, countAt)
	if mirror {
		switch set {
		case 0:
			vm.PTSR(this, 84, -100)
		case 1:
			vm.PTSR(this, 84, 100)
		}
	}
	pattern := vm.PTTableSeek(this, table, patterns, countAt)
	speed := vm.PTR(this, 84)
	vm.PTF10005090(this, pattern, speed)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
}

// PtC3Patrol paces between two points either side of home (pattern is the
// walking animation).
func (vm *PTVM) PtC3Patrol(this uint32, pattern int32) {
	hx, hy, hz := vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)
	var a, b [3]int32
	switch {
	case hx > 0:
		a = [3]int32{hx - 1400, hy, hz + 700}
		b = [3]int32{hx + 1400, hy, hz - 700}
	case hx < 0:
		a = [3]int32{hx - 1400, hy, hz - 700}
		b = [3]int32{hx + 1400, hy, hz + 700}
	default:
		a = [3]int32{hx - 1400, hy, hz}
		b = [3]int32{hx + 1400, hy, hz}
	}
	target := [3]int32{vm.PTR(this, 68), vm.PTR(this, 72), vm.PTR(this, 76)}
	if target != a && target != b {
		vm.PtC3SetTarget(this, a)
	}
	if vm.PtC3AtTarget(this) {
		target = [3]int32{vm.PTR(this, 68), vm.PTR(this, 72), vm.PTR(this, 76)}
		if target == a {
			vm.PtC3SetTarget(this, b)
		} else {
			vm.PtC3SetTarget(this, a)
		}
	}
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF10005310(this, 0, pattern, first)
	vm.PTF10005100(this, 15.0)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTR(this, 112) >= 200 {
		vm.PTSR(this, 20, 0)
	}
}

// PtC3F1000AC70 is sub_1000AC70: throws to the target.
func (vm *PTVM) PtC3F1000AC70(this uint32) {
	x, y, z := vm.PTR(this, 40), vm.PTR(this, 44)+200, vm.PTR(this, 48)
	vm.PTThrowAtTarget(x, y, z, 400, 400)
}

// ptC3MinInt32 is the Go form of i32::min.
func ptC3MinInt32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}
