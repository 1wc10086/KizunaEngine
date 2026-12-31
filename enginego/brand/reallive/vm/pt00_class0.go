// pt00_class0.go ports actor class 0 of RealLive's PT00 subsystem, the
// pitcher (vtable 0x1001C260), from the Rust actors/class0.rs.
//
// Class 0 overrides only two vtable slots: slot 7 (run, sub_10005950) and slot
// 8 (animate, sub_100058B0). Everything else (set-state, idle, the per-frame
// update loop, ...) is inherited from PTBase. The state machine lives in
// sub_100058B0, which is why that function is so large.
//
// Every package-level name in this file starts with ptC0 so that the actor
// class files can be written independently and still share package vm.
package vm

import "math"

// ptC0PredictionEnd is the end of the ball prediction scanned by the catch
// checks (Rust PREDICTION_END).
const ptC0PredictionEnd uint32 = 0x1002_299C

// ptC0ClassVtable is actor class 0's vtable. PTConstruct gives actor 0 the
// first class entry, 0x1001C260, which is the pitcher.
const ptC0ClassVtable uint32 = 0x1001_C260

// ptC0Pitcher is actor class 0, the pitcher. The DLL reaches it through its
// vtable; in Go the class is a PTBase with the overridden slots.
type ptC0Pitcher struct {
	PTBase
}

var _ PTActor = (*ptC0Pitcher)(nil)

// ptC0NewPitcher builds the pitcher on an actor object.
func ptC0NewPitcher(vm *PTVM, index int32, addr uint32) *ptC0Pitcher {
	return &ptC0Pitcher{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
}

// PTRun is slot 7: sub_10005950.
func (a *ptC0Pitcher) PTRun() { a.PtC0F10005950() }

// PTAnimate is slot 8: sub_100058B0.
func (a *ptC0Pitcher) PTAnimate() { a.PtC0F100058b0() }

// ptC0ActorKinds is this file's class registry: vtable -> constructor. Each
// class file keeps its own (prefixed) table so the files stay independent;
// ptC0Install applies them to a loaded VM.
var ptC0ActorKinds = map[uint32]func(vm *PTVM, index int32, addr uint32) PTActor{}

func init() {
	// Register the pitcher under the vtable PTConstruct assigns to actor 0.
	ptC0ActorKinds[ptC0ClassVtable] = func(vm *PTVM, index int32, addr uint32) PTActor {
		return ptC0NewPitcher(vm, index, addr)
	}
}

// ptC0Install replaces the base actors PTConstruct built with the class
// implementations registered here, matching each actor object by its vtable.
func ptC0Install(vm *PTVM) {
	for i := 0; i < int(PTActorCount); i++ {
		addr := vm.PTActorAddr(uint32(i))
		if build, ok := ptC0ActorKinds[vm.PTP(addr)]; ok {
			vm.actors[i] = build(vm, int32(i), addr)
		}
	}
}

// PtC0F10005950 is sub_10005950 (slot 7): when the play starts, try to catch.
func (a *ptC0Pitcher) PtC0F10005950() {
	vm, this := a.VM, a.Addr
	switch vm.PTR(this, 24) {
	case 0:
		vm.PTVcall(this, 20, 1, 0)
	case 1:
		if !a.PtC0F10005990() && !a.PtC0F10005b00() {
			vm.PTVcall(this, 20, 1, 0)
		}
	}
}

// PtC0PredictionDistance is prediction_distance: distance from the actor to
// the predicted segment at point.
func (a *ptC0Pitcher) PtC0PredictionDistance(point uint32) float64 {
	vm := a.VM
	v := func(n uint32) float64 { return float64(vm.PTI(point + 4*n)) }
	return PTSegmentFoot(
		v(0), v(2), v(9), v(11),
		float64(vm.PTR(a.Addr, 40)), float64(vm.PTR(a.Addr, 48)),
	).Distance
}

// PtC0BallPredicted is ball_predicted: is there a prediction to scan?
func (a *ptC0Pitcher) PtC0BallPredicted() bool {
	vm := a.VM
	return vm.PTI(PTBall) != 0 || vm.PTI(PTBall+4) != 0 || vm.PTI(PTBall+8) != 0
}

// PtC0F10005990 is sub_10005990: catch the ball on the fly (low or high).
func (a *ptC0Pitcher) PtC0F10005990() bool {
	vm, this := a.VM, a.Addr
	caught := false
	best := 99999999.0
	if !a.PtC0BallPredicted() {
		return false
	}
	frame := int32(3)
	for point := uint32(PTBall); point < ptC0PredictionEnd; point += 36 {
		d := a.PtC0PredictionDistance(point)
		height := float64(vm.PTI(point+40) - vm.PTR(this, 44))
		if d < best && d < 80.0 {
			state := int32(0)
			found := true
			if height < 300.0 {
				state = 5
			} else if height < 600.0 {
				state = 6
			} else {
				found = false
			}
			if found {
				best = d
				vm.PTVcall(this, 20, state, 0)
				vm.PTSR(this, 120, frame)
				vm.PTF10005460(this)
				caught = true
			}
		}
		frame += 3
	}
	return caught
}

// PtC0F10005b00 is sub_10005B00: field a ground ball to the side.
func (a *ptC0Pitcher) PtC0F10005b00() bool {
	vm, this := a.VM, a.Addr
	moved := false
	best := 99999999.0
	if !a.PtC0BallPredicted() {
		return false
	}
	frame := int32(14)
	for point := uint32(PTBall + 132); point < ptC0PredictionEnd; point += 36 {
		d := a.PtC0PredictionDistance(point)
		if d < best && d < 320.0 && float64(vm.PTI(point+40)-vm.PTR(this, 44)) < 600.0 {
			best = d
			state := int32(8)
			if vm.PTI(point+36) <= vm.PTR(this, 40) {
				state = 9
			}
			vm.PTF10005570(this, state, frame-14)
			moved = true
			vm.PTSR(this, 120, frame)
			vm.PTSR(this, 20, 1)
		}
		frame += 3
	}
	return moved
}

// PtC0F100058b0 is sub_100058B0 (slot 8): the pitcher's states.
func (a *ptC0Pitcher) PtC0F100058b0() {
	vm, this := a.VM, a.Addr
	switch state := vm.PTR(this, 16); state {
	case 1:
		vm.PTF10005090(this, 0, 100)
	case 2:
		a.PtC0F10005c50()
	// Waiting on the mound, swaying.
	case 3:
		vm.PTF10005090(this, 0, 100)
		x := vm.PTR(this, 40)
		if vm.PTR(this, 52) == 2 {
			x += 3
		} else {
			x -= 3
		}
		vm.PTSR(this, 40, x)
		x = vm.PTR(this, 40)
		if x > 50 {
			vm.PTSR(this, 40, 100-x)
			vm.PTSR(this, 52, 6)
		} else if x < -50 {
			vm.PTSR(this, 40, -100-x)
			vm.PTSR(this, 52, 2)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) >= vm.PTR(this, 120) {
			vm.PTVcall(this, 20, 11, 0)
		}
	case 4:
		table := uint32(0x1002_2A2C)
		vm.PTPrefixTable(table, 0x1001_E0EC, 0x1001_E128)
		pattern := vm.PTTableStep(this, table, 0x1001_E0B0)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTTableTotal(table, 0x1001_E128) <= vm.PTR(this, 112) {
			vm.PTVcall(this, 16, 0, 0)
		}
	// Catching low (5) or high (6).
	case 5, 6:
		held, reaching, line := int32(17), int32(18), int32(1)
		if state == 6 {
			held, reaching, line = 19, 20, 2
		}
		pattern := reaching
		if vm.PTR(this, 112) >= vm.PTR(this, 120) {
			pattern = held
		}
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTR(this, 120) {
			vm.PTF10005480(this)
			vm.PTF10014040(15, 255)
			vm.PTF10014080(line)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTR(this, 120)+30 {
			if vm.PTG(this, 304) == 7 {
				vm.PTF10005590(this, 30)
			} else {
				vm.PTVcall(this, 20, 10, 0)
			}
		}
	case 7:
		table := uint32(0x1002_2A68)
		vm.PTPrefixTable(table, 0x1001_E148, 0x1001_E164)
		if vm.PTR(this, 112) == 0 {
			number := vm.PTW(this, 312)
			vm.PTF10004400(number+10, 50, false)
		}
		pattern := vm.PTTableSeek(this, table, 0x1001_E12C, 0x1001_E164)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTI(table+8) {
			vm.PTSR(this, 128, 5)
			vm.PTSR(this, 132, 1)
		}
		if vm.PTR(this, 112) == vm.PTI(table+4) {
			vm.PTF10014080(4)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_E164) {
			vm.PTF10005590(this, 30)
		}
	// Diving to either side.
	case 8, 9:
		vm.PTSR(this, 24, 2)
		table, source, count, patterns := uint32(0x1002_2A84), uint32(0x1001_E17C), uint32(0x1001_E190), uint32(0x1001_E168)
		if state == 9 {
			table, source, count, patterns = 0x1002_2A98, 0x1001_E1A8, 0x1001_E1BC, 0x1001_E194
		}
		vm.PTPrefixTable(table, source, count)
		pattern := vm.PTTableSeek(this, table, patterns, count)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == 0 {
			vm.PTF10014080(3)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, count) {
			vm.PTVcall(this, 16, 0, 0)
		}
	// Throwing the ball on.
	case 10:
		table := uint32(0x1002_2AAC)
		vm.PTPrefixTable(table, 0x1001_E1D4, 0x1001_E1E8)
		pattern := vm.PTTableSeek(this, table, 0x1001_E1C0, 0x1001_E1E8)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTI(table+4) {
			a.PtC0F10006f00()
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_E1E8) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 11:
		table := uint32(0x1002_2A04)
		vm.PTPrefixTable(table, 0x1001_E054, 0x1001_E058)
		pattern := vm.PTTableStep(this, table, 0x1001_E050)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTTableTotal(table, 0x1001_E058) <= vm.PTR(this, 112) {
			next := int32(13)
			if vm.PTG(this, 364) == 1 || vm.PTG(this, 320) == 1 {
				next = 12
			} else if kind := vm.PTG(this, 2000); kind >= 7 && kind <= 8 {
				next = 14
			}
			vm.PTVcall(this, 20, next, 0)
		}
	case 12:
		table := uint32(0x1002_2A08)
		vm.PTPrefixTable(table, 0x1001_E060, 0x1001_E064)
		index := vm.PTR(this, 108)
		if vm.PTI(table+4*uint32(index)) <= vm.PTR(this, 112) {
			vm.PTSR(this, 108, index+1)
		}
		if vm.PTR(this, 112) == 0 {
			vm.PTF10014040(31, 255)
			mode := int32(3)
			if vm.PTG(this, 304) == 4 {
				mode = 8
			}
			vm.PTSR(this, 128, mode)
			vm.PTSR(this, 132, 1)
		}
		pattern := vm.PTI(0x1001_E05C + 4*uint32(vm.PTR(this, 108)))
		vm.PTF10005090(this, pattern, 100)
		if vm.PTG(this, 304) == 4 && vm.PTR(this, 112) == 50 {
			vm.PTF100140A0(127)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTG(this, 304) == 4 && vm.PTR(this, 112) == 51 {
			vm.PTVcall(this, 20, 13, 0)
		}
		if vm.PTTableTotal(table, 0x1001_E064) <= vm.PTR(this, 112) {
			vm.PTVcall(this, 20, 13, 0)
		}
	case 13:
		a.PtC0F100061f0()
	case 14:
		table := uint32(0x1002_2A0C)
		vm.PTPrefixTable(table, 0x1001_E06C, 0x1001_E070)
		pattern := vm.PTTableStep(this, table, 0x1001_E068)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTTableTotal(table, 0x1001_E070) <= vm.PTR(this, 112) {
			vm.PTVcall(this, 20, 13, 0)
		}
	}
}

// PtC0F10005c50 is sub_10005C50 (state 2): chooses the next pitch (F[500]).
func (a *ptC0Pitcher) PtC0F10005c50() {
	vm, this := a.VM, a.Addr
	vm.PTF10005090(this, 0, 100)
	vm.PTSR(this, 40, ptC0Clamp(vm.PTR(this, 40), -50, 50))
	vm.PTSR(this, 44, 0)
	vm.PTSR(this, 48, vm.PTR(this, 36))
	wait := vm.PTRand()%20 + 10
	vm.PTSR(this, 120, wait)
	facing := int32(2)
	if vm.PTRand()%2 != 0 {
		facing = 6
	}
	vm.PTSR(this, 52, facing)
	// Straight balls three times over, plus every pitch unlocked.
	pitches := []int32{0, 0, 0}
	for n := uint32(0); n < 9; n++ {
		if vm.PTG(this, 4*n+2080) == 1 {
			pitches = append(pitches, int32(n))
		}
	}
	pick := pitches[int(vm.PTRand())%len(pitches)]
	vm.PTSG(this, 2000, pick)
	mode := vm.PTG(this, 304)
	if mode >= 1 && mode <= 3 {
		vm.PTSR(this, 120, 10)
		vm.PTSR(this, 52, 2)
		vm.PTSG(this, 2000, 0)
	}
	if mode == 4 || mode == 5 {
		vm.PTSG(this, 2000, 7)
	}
	if vm.PTG(this, 304) == 6 {
		vm.PTSG(this, 2000, 1)
		vm.PTF10014080(130)
	}
	if vm.PTG(this, 364) == 1 {
		vm.PTSG(this, 2000, vm.PTG(this, 368))
	}
	switch kind := vm.PTG(this, 2000); {
	case kind >= 2 && kind <= 6:
		vm.PTSG(this, 3224, vm.PTG(this, 3224)+1)
	case kind == 7 || kind == 8:
		vm.PTSG(this, 3224, vm.PTG(this, 3224)+2)
	}
	vm.PTVcall(this, 20, 3, 0)
}

// PtC0F100061f0 is sub_100061F0 (state 13): the delivery; the ball leaves the
// hand at frame 2 of the animation.
func (a *ptC0Pitcher) PtC0F100061f0() {
	vm, this := a.VM, a.Addr
	table := uint32(0x1002_2A10)
	vm.PTPrefixTable(table, 0x1001_E090, 0x1001_E0AC)
	pattern := vm.PTTableStep(this, table, 0x1001_E074)
	vm.PTF10005090(this, pattern, 100)
	release := vm.PTI(table + 8)
	if vm.PTR(this, 112) == release {
		aim := a.PtC0F10006390()
		speed := a.PtC0F10006470()
		lift := ptC0F10006500(float64(speed))
		a.PtC0F10006530(float64(aim), -2000.0, speed, lift)
		se := int32(6)
		switch vm.PTG(this, 2000) {
		case 7:
			se = 8
		case 8:
			se = 9
		}
		vm.PTF10014040(se, 255)
		if vm.PTG(this, 304) == 6 {
			vm.PTF10014040(7, 255)
		}
	}
	if vm.PTR(this, 112) == release+15 {
		mode := vm.PTG(this, 304)
		if mode == 5 || mode == 6 {
			vm.PTSG(this, 2400, 3)
			vm.PTSG(this, 2520, 0)
		}
	}
	total := vm.PTTableTotal(table, 0x1001_E0AC)
	if vm.PTR(this, 112) == total-1 && vm.PTG(this, 364) == 1 {
		vm.PTF10014080(66)
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if total <= vm.PTR(this, 112) {
		vm.PTVcall(this, 16, 0, 0)
	}
}

// PtC0F10006390 is sub_10006390: where across the plate the pitch goes
// (F[715]: 1 strike zone, 2 outside).
func (a *ptC0Pitcher) PtC0F10006390() int32 {
	vm, this := a.VM, a.Addr
	spread := vm.PTRand() % 150
	if vm.PTG(this, 312) == 1 {
		spread = vm.PTRand()%100 + 50
	}
	kind := vm.PTG(this, 2000)
	if kind == 7 || kind == 8 {
		spread = 0
	}
	v5 := spread * (130 - vm.PTG(this, 3616))
	v6 := int32(0)
	if v5/100 >= 0 {
		v6 = v5 / 100
		if v6 > 125 {
			v6 = 125
		}
	}
	side := int32(1)
	if vm.PTRand()%2 != 0 {
		side = -1
	}
	mode := vm.PTG(this, 304)
	offset := v6 * side
	if mode == 4 || mode == 5 {
		offset = 0
	}
	zone := int32(1)
	if mode == 6 {
		offset = 150
		zone = 2
	} else if offset <= -50 || offset >= 50 {
		zone = 2
	}
	vm.PTSG(this, 2860, zone)
	return offset - vm.PTR(this, 40)
}

// PtC0F10006470 is sub_10006470: the pitch speed.
func (a *ptC0Pitcher) PtC0F10006470() int32 {
	vm, this := a.VM, a.Addr
	speed := PTFtol((float64(vm.PTRand())*0.000003051850947599719 + 0.9) * 400.0)
	switch vm.PTG(this, 2000) {
	case 7:
		speed = 3 * speed / 2
	case 8:
		speed *= 2
	case 1, 6:
		speed = 2 * speed / 3
	}
	switch vm.PTG(this, 304) {
	case 4, 5:
		speed = 1200
	case 6:
		speed = 260
	}
	return speed
}

// PtC0F10006530 is sub_10006530: releases the pitch (record F[220]) towards
// (dx, dz) at speed with lift.
func (a *ptC0Pitcher) PtC0F10006530(dx, dz float64, speed, lift int32) {
	vm, this := a.VM, a.Addr
	a2, a3 := dx, dz
	PTNormalize(&a2, &a3)
	vm.PTSG(this, 840, 1)
	vm.PTSG(this, 880, 1)
	vm.PTSG(this, 884, 255)
	vm.PTSG(this, 888, 1)
	vm.PTSG(this, 892, vm.PTR(this, 40))
	vm.PTSG(this, 896, vm.PTR(this, 44)+500)
	vm.PTSG(this, 900, vm.PTR(this, 48))
	vm.PTSG(this, 904, vm.PTG(this, 892))
	vm.PTSG(this, 908, vm.PTG(this, 896))
	vm.PTSG(this, 912, vm.PTG(this, 900))
	vm.PTSG(this, 928, PTFtol(a2*1000.0))
	vm.PTSG(this, 932, 0)
	vm.PTSG(this, 936, PTFtol(a3*1000.0))
	vm.PTSG(this, 940, speed)
	vm.PTSG(this, 916, vm.PTG(this, 904))
	vm.PTSG(this, 920, vm.PTG(this, 908))
	vm.PTSG(this, 924, vm.PTG(this, 912))
	for i, from := range []uint32{904, 908, 912, 904, 908, 912} {
		vm.PTSG(this, 944+4*uint32(i), 100*vm.PTG(this, from))
	}
	vm.PTSG(this, 968, vm.PTG(this, 896))
	vm.PTSG(this, 972, lift)
	vm.PTSG(this, 976, 0)
	vm.PTSG(this, 980, 0)
	vm.PTSG(this, 2004, vm.PTG(this, 940)/5)
	mode := vm.PTG(this, 304)
	// Practice modes 1 and 3: the ball goes straight to the catcher.
	if mode == 1 || mode == 3 {
		a.PtC0ThrowToCatcher()
	}
	if mode == 2 {
		length := math.Sqrt(4032400.0)
		x, z := int32(0), int32(0)
		if length != 0.0 {
			x = PTFtol(-180000.0 / length)
			z = PTFtol(-2000000.0 / length)
		}
		vm.PTSG(this, 928, x)
		vm.PTSG(this, 932, 0)
		vm.PTSG(this, 936, z)
		vm.PTSG(this, 940, 600)
		vm.PTSG(this, 972, 0)
	}
}

// PtC0ThrowToCatcher is part of sub_10006530: a throw from the pitch
// position to actor 7 (the catcher).
func (a *ptC0Pitcher) PtC0ThrowToCatcher() {
	vm, this := a.VM, a.Addr
	catcher := vm.PTActorAddr(7)
	x, y, z := vm.PTG(this, 892), vm.PTG(this, 896), vm.PTG(this, 900)
	dx := vm.PTR(catcher, 40) - vm.PTR(this, 40)
	dy := vm.PTR(catcher, 44) - vm.PTR(this, 44)
	dz := vm.PTR(catcher, 48) - vm.PTR(this, 48)
	length := math.Sqrt(float64(dx*dx + dz*dz + dy*dy))
	ux, uy, uz := int32(0), int32(0), int32(0)
	if length != 0.0 {
		ux = PTFtol(float64(dx) * 1000.0 / length)
		uy = PTFtol(float64(dy) * 1000.0 / length)
		uz = PTFtol(float64(dz) * 1000.0 / length)
	}
	vm.PTF10002BD0(x, y, z, ux, uy, uz, 600, 250)
	vm.PTSG(this, 840, 2)
	vm.PTSG(this, 1008, 1)
}

// PtC0F10006f00 is sub_10006F00: throws the ball on to the target; the lift
// grows with the distance.
func (a *ptC0Pitcher) PtC0F10006f00() {
	vm, this := a.VM, a.Addr
	x, y, z := vm.PTR(this, 40), vm.PTR(this, 44)+200, vm.PTR(this, 48)
	tx, tz := vm.PTI(0x1002_29F8), vm.PTI(0x1002_2A00)
	lift := PTFtol((PTDistance(float64(x), float64(z), float64(tx), float64(tz)) - 240.0) * 0.03333333333333333 * 6.0)
	vm.PTThrowAtTarget(x, y, z, 300, lift)
}

// ptC0F10006500 is sub_10006500: the lift for a pitch speed.
func ptC0F10006500(speed float64) int32 {
	t := 2000.0 / (speed * 0.1)
	return PTFtol(t*0.3 - 250.0/t)
}

// ptC0Clamp is i32::clamp.
func ptC0Clamp(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
