// pt00_class10.go ports the actor classes of class10.rs and cats.rs.
//
// class10.rs is actor 10 (vtable 0x1001C11C): it follows actor 1 around.
// cats.rs is actors 11-19 (vtable 0x1001C0F8): the cats that idle, chase the
// ball and play with the toy.
//
// The Rust port puts these methods on Pt00; here they are methods on *PTVM
// with the ptC10/ptCats prefixes, so each actor file of the package can live
// in its own file without clashes. `this` is the actor object address and the
// helpers keep the DLL's units: r/sr address the actor's record by byte
// offset, w/sw a word of the object, g/sg intF through the object.
package vm

import "math"

// ---- actor 10: follows actor 1 (class10.rs) -------------------------------

// ptC10Vtable is actor 10's vtable (class10.rs).
const ptC10Vtable uint32 = 0x1001_C11C

// ptC10Actor is the Go implementation of actor 10's vtable slots.
type ptC10Actor struct {
	PTBase
}

var _ PTActor = (*ptC10Actor)(nil)

// PTReset is slot 2 (sub_10011F10).
func (a *ptC10Actor) PTReset() { a.VM.PtC10F10011F10(a.Addr) }

// PTBallIncoming is slot 6 (sub_10011F70).
func (a *ptC10Actor) PTBallIncoming() { a.VM.PtC10F10011F70(a.Addr) }

// PTRun is slot 7 (sub_10011F80).
func (a *ptC10Actor) PTRun() { a.VM.PtC10F10011F80(a.Addr) }

// PTAnimate is slot 8 (sub_10011F30).
func (a *ptC10Actor) PTAnimate() { a.VM.PtC10F10011F30(a.Addr) }

// ptC10NewActor builds actor 10's Go class on an existing object.
func ptC10NewActor(vm *PTVM, index int32, addr uint32) PTActor {
	return &ptC10Actor{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
}

// ptC10ActorClasses is the extension point for the ported class10 actor, in
// the spirit of DTNativeMethods: a vtable address maps to its Go factory.
// PTConstruct still builds PTBase actors, so ptC10InstallActorClasses swaps
// the ported class in by vtable.
var ptC10ActorClasses = map[uint32]func(*PTVM, int32, uint32) PTActor{}

// ptC10InstallActorClasses replaces the base actors of vm with the ported
// class10 implementation, matching objects by their DLL vtable.
func ptC10InstallActorClasses(vm *PTVM) {
	for vtable, newActor := range ptC10ActorClasses {
		for i := int32(0); i < int32(PTActorCount); i++ {
			addr := vm.PTActorAddr(uint32(i))
			if vm.PTP(addr) == vtable {
				vm.actors[i] = newActor(vm, i, addr)
			}
		}
	}
}

// PtC10F10011F10 is sub_10011F10 (slot 2): reset, then clear the follow state.
func (vm *PTVM) PtC10F10011F10(this uint32) {
	vm.PTF10004AB0(this)
	vm.PTSW(this, 314, 0)
	vm.PTSW(this, 313, 0)
	vm.PTSW(this, 315, 0)
}

// PtC10F10011F70 is sub_10011F70 (slot 6): the ball is not coming.
func (vm *PTVM) PtC10F10011F70(this uint32) {
	vm.PTSR(this, 24, 0)
}

// PtC10F10011F80 is sub_10011F80 (slot 7): in mode 2 or 3 enter state 2 or 1.
func (vm *PTVM) PtC10F10011F80(this uint32) {
	switch vm.PTR(this, 12) {
	case 3:
		vm.PTVcall(this, 20, 1, 0)
	case 2:
		vm.PTVcall(this, 20, 2, 0)
	}
}

// PtC10F10011F30 is sub_10011F30 (slot 8): run the current state.
func (vm *PTVM) PtC10F10011F30(this uint32) {
	switch vm.PTR(this, 16) {
	case 1:
		vm.PtC10F10011FB0(this)
	case 2:
		vm.PtC10F10012140(this)
	case 3:
		vm.PtC10WalkField(this, 1, 15.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 4:
		// The DLL sets the target to the current position.
		here := [3]int32{vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)}
		vm.PtC10SetTarget(this, here)
		vm.PtC10WalkField(this, 1, 15.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PtC10AtTarget(this) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// PtC10Bark is the occasional bark when on camera.
func (vm *PTVM) PtC10Bark(this uint32) {
	// Both modulos keep C's truncating semantics in Go, so the parity tests
	// match the DLL exactly.
	if vm.PTF10004770(vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)) &&
		vm.PTR(this, 124)%30 == 0 &&
		vm.PTRand()%6 == 0 {
		vm.PTF10014040(29, 255)
	}
}

// PtC10F10011FB0 is sub_10011FB0 (state 1): circles actor 1 in mode
// F[1044] == 2, otherwise trails 50 frames behind it.
func (vm *PTVM) PtC10F10011FB0(this uint32) {
	leader := vm.PTActorAddr(1)
	if vm.PTG(this, 4176) == 2 {
		n := vm.PTW(this, 313)
		if n == 0 {
			start := float64(vm.PTR(this, 124)%360)*0.01745329251944444 - 1.2566370614
			vm.PTSd(this+1256, start)
		}
		a := float64(n%360)*0.03490658503888889 + vm.PTD(this+1256)
		vm.PTSR(this, 68, PTFtol(math.Cos(a)*500.0+float64(vm.PTR(leader, 40))))
		vm.PTSR(this, 72, 0)
		vm.PTSR(this, 76, PTFtol(math.Sin(a)*500.0+float64(vm.PTR(leader, 48))))
		vm.PTSW(this, 313, n+1)
	} else {
		vm.PTSW(this, 313, 0)
		p := vm.PTF10005510(leader, 50)
		vm.PtC10SetTarget(this, p)
	}
	vm.PtC10WalkField(this, 1, 15.0)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	vm.PtC10Bark(this)
}

// PtC10F10012140 is sub_10012140 (state 2): strolling round home.
func (vm *PTVM) PtC10F10012140(this uint32) {
	a := float64(vm.PTR(this, 124)%360) * 0.01745329251944444
	vm.PTSR(this, 68, PTFtol(math.Cos(a)*1000.0+float64(vm.PTR(this, 28))))
	vm.PTSR(this, 72, 0)
	vm.PTSR(this, 76, PTFtol(math.Sin(a)*1000.0+float64(vm.PTR(this, 36))))
	vm.PtC10WalkField(this, 1, 15.0)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	vm.PtC10Bark(this)
}

// ---- cats: actors 11-19 (cats.rs) -----------------------------------------

// ptCatsVtable is the cats' shared vtable (actors 11-19).
const ptCatsVtable uint32 = 0x1001_C0F8

// ptCatsActor is the Go implementation of the cats' vtable slots.
type ptCatsActor struct {
	PTBase
}

var _ PTActor = (*ptCatsActor)(nil)

// PTReset is slot 2 (sub_100122F0).
func (a *ptCatsActor) PTReset() { a.VM.PtCatsF100122F0(a.Addr) }

// PTRun is slot 7 (sub_10012320).
func (a *ptCatsActor) PTRun() { a.VM.PtCatsF10012320(a.Addr) }

// PTAnimate is slot 8 (sub_100126B0).
func (a *ptCatsActor) PTAnimate() { a.VM.PtCatsF100126B0(a.Addr) }

// ptCatsNewActor builds a cat's Go class on an existing object.
func ptCatsNewActor(vm *PTVM, index int32, addr uint32) PTActor {
	return &ptCatsActor{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
}

// ptCatsActorClasses is the extension point for the ported cats, mirroring
// ptC10ActorClasses for the shared vtable of actors 11-19.
var ptCatsActorClasses = map[uint32]func(*PTVM, int32, uint32) PTActor{}

// ptCatsInstallActorClasses replaces the base actors of vm with the ported
// cats, matching objects by their DLL vtable.
func ptCatsInstallActorClasses(vm *PTVM) {
	for vtable, newActor := range ptCatsActorClasses {
		for i := int32(0); i < int32(PTActorCount); i++ {
			addr := vm.PTActorAddr(uint32(i))
			if vm.PTP(addr) == vtable {
				vm.actors[i] = newActor(vm, i, addr)
			}
		}
	}
}

// init registers the ported actor kinds by vtable; the install helpers above
// are what turn the registration into live actors on a constructed VM.
func init() {
	ptC10ActorClasses[ptC10Vtable] = ptC10NewActor
	ptCatsActorClasses[ptCatsVtable] = ptCatsNewActor
}

// PtCatsF100122F0 is sub_100122F0 (slot 2): reset, facing a random side.
func (vm *PTVM) PtCatsF100122F0(this uint32) {
	vm.PTF10004AB0(this)
	facing := int32(6)
	if vm.PTRand()%2 != 0 {
		facing = 2
	}
	vm.PTSR(this, 52, facing)
}

// PtCatsF10012320 is sub_10012320 (slot 7): idle decisions, or chasing the
// ball.
func (vm *PTVM) PtCatsF10012320(this uint32) {
	switch vm.PTR(this, 24) {
	case 0:
		x, z := float64(vm.PTR(this, 40)), float64(vm.PTR(this, 48))
		if PTDistance(x, z, float64(vm.PTR(this, 28)), float64(vm.PTR(this, 36))) > 3000.0 {
			vm.PTVcall(this, 20, 3, 0)
			return
		}
		toToy := PTDistance(x, z, float64(vm.PTG(this, 7408)), float64(vm.PTG(this, 7416)))
		if vm.PTG(this, 7400) != 0 && toToy < 3000.0 {
			var state int32
			switch vm.PTRand() % 1000 {
			case 0:
				state = 4
			case 1:
				state = 6
			case 2:
				state = 5
			default:
				state = 9
			}
			vm.PTVcall(this, 20, state, 0)
		} else if !vm.PtCatsAtHome(this) {
			vm.PTVcall(this, 20, 3, 0)
		} else {
			var state int32
			switch vm.PTRand() % 3 {
			case 0:
				state = 4
			case 1:
				state = 6
			default:
				state = 5
			}
			vm.PTVcall(this, 20, state, 0)
		}
	case 1:
		vm.PtCatsCatChase(this)
	}
}

// PtCatsCatChase is the ball coming: pounce on it low (8), jump for it (7),
// or run to where it lands (2).
func (vm *PTVM) PtCatsCatChase(this uint32) {
	if vm.PTI(PTBall) != 0 || vm.PTI(PTBall+4) != 0 || vm.PTI(PTBall+8) != 0 {
		frame := int32(10)
		// The ball object holds 100 predicted positions of three words
		// each, 36 bytes apart.
		for v11 := uint32(0x1002_258C); v11 < 0x1002_276C; v11 += 36 {
			at := func(n int32) int32 { return vm.PTI(uint32(int32(v11) + 4*n)) }
			distance := PTSegmentFoot(
				float64(at(-10)), float64(at(-8)),
				float64(at(-1)), float64(at(1)),
				float64(vm.PTR(this, 40)), float64(vm.PTR(this, 48)),
			).Distance
			if distance < 120.0 {
				height := at(0)
				flat := vm.PTF10004310(at(-1), at(1), nil) == 0
				point := PTBall + 12*uint32(frame)
				if height < 300 && flat {
					vm.PTVcall(this, 20, 8, 0)
					vm.PTSR(this, 120, frame)
					vm.PtCatsSetTarget(this, [3]int32{vm.PTI(point), 0, vm.PTI(point + 8)})
					vm.PTF10005460(this)
					return
				}
				if height >= 300 && height < 600 && flat {
					vm.PTVcall(this, 20, 7, 49-frame)
					vm.PTSR(this, 56, vm.PTR(this, 40))
					vm.PTSR(this, 60, vm.PTR(this, 44))
					vm.PTSR(this, 64, vm.PTR(this, 48))
					vm.PtCatsSetTarget(this, [3]int32{vm.PTI(point), vm.PTI(point + 4), vm.PTI(point + 8)})
					vm.PTF10005460(this)
					return
				}
			}
			frame += 3
		}
	}
	vm.PTVcall(this, 20, 2, 0)
	ball := vm.PTP(this + 16)
	x, z := vm.PTI(ball+92), vm.PTI(ball+100)
	vm.PtCatsSetTarget(this, [3]int32{x, 0, z})
}

// PtCatsDeflectBall is the ball glancing off the cat into the toy slot.
func (vm *PTVM) PtCatsDeflectBall(this uint32) {
	ball := vm.PTP(this + 16)
	v := func(n uint32) int32 { return vm.PTI(ball + 4*n) }
	speed := PTFtol(float64(v(15)) * 0.1)
	x, y, z := v(6), v(7), v(8)
	dx, dy, dz := -v(12), -v(13), -v(14)
	vm.PTF10013F20(x, y, z, dx, dy, dz, speed)
}

// PtCatsCatMirror is the mirror for the facing (sub_100021A0).
func (vm *PTVM) PtCatsCatMirror(this uint32) int32 {
	return PTF100021a0(vm.PTR(this, 52))
}

// PtCatsCatTable plays a one-shot table; it reports true at its end.
func (vm *PTVM) PtCatsCatTable(this, table, source, countAt, patterns uint32) bool {
	vm.PTPrefixTable(table, source, countAt)
	mirror := vm.PtCatsCatMirror(this)
	index := vm.PTR(this, 108)
	pattern := vm.PTI(patterns + 4*uint32(index))
	vm.PTF10005090(this, pattern, mirror)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTI(table+4*uint32(index)) <= vm.PTR(this, 112) {
		vm.PTSR(this, 108, index+1)
		return true
	}
	return false
}

// PtCatsTumbleDirection is the direction of the rebound for the knocked-over
// animations: (base pattern, mirror).
func (vm *PTVM) PtCatsTumbleDirection(this uint32) (int32, int32) {
	dx := vm.PTR(this, 68) - vm.PTR(this, 56)
	dz := vm.PTR(this, 76) - vm.PTR(this, 64)
	if dx > 0 && dx > dz {
		return 4, 100
	}
	if dx < 0 && vm.PTR(this, 56)-vm.PTR(this, 68) > dz {
		return 4, -100
	}
	return 0, 100
}

// PtCatsAfterHit: after being hit, the pitcher comes over (frameCall) and
// the cat leaves (frameEnd); frameFlag sets the scene flag.
func (vm *PTVM) PtCatsAfterHit(this uint32, frameFlag, line, frameCall, frameEnd int32) {
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	t := vm.PTR(this, 112)
	if t == frameFlag {
		vm.PTSR(this, 128, 1)
		vm.PTSR(this, 132, 1)
		vm.PTF10014080(line)
	}
	if t == frameCall {
		pitcher := vm.PTActorAddr(0)
		vm.PTVcall(pitcher, 20, 7, 0)
		vm.PTF10005460(pitcher)
	}
	if t == frameEnd {
		vm.PTVcall(this, 16, 0, 0)
	}
}

// PtCatsF100126B0 is sub_100126B0 (slot 8): run the cat's current state.
func (vm *PTVM) PtCatsF100126B0(this uint32) {
	switch vm.PTR(this, 16) {
	case 1:
		if vm.PTR(this, 112) == 0 {
			wait := vm.PTRand() % 30
			vm.PTSR(this, 112, vm.PTR(this, 112)+wait)
		}
		mirror := vm.PtCatsCatMirror(this)
		vm.PTF10005090(this, 0, mirror)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) >= 50 {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 2:
		first := PTBoolInt32(vm.PTR(this, 112) == 0)
		vm.PTF100051C0(this, 0, 0, first)
		saved := [3]int32{vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)}
		vm.PTF10005100(this, 15.0)
		// Do not walk into the slope or off the field.
		if vm.PTF10004310(vm.PTR(this, 40), vm.PTR(this, 48), nil) > 0 {
			vm.PTSR(this, 40, saved[0])
			vm.PTSR(this, 44, saved[1])
			vm.PTSR(this, 48, saved[2])
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 3:
		home := [3]int32{vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)}
		vm.PtCatsSetTarget(this, home)
		vm.PtCatsWalkField(this, 0, 15.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PtCatsAtTarget(this) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 4:
		if vm.PtCatsCatTable(this, 0x1002_3350, 0x1001_F45C, 0x1001_F474, 0x1001_F444) &&
			vm.PTI(0x1001_F474) <= vm.PTR(this, 108) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 5:
		if vm.PtCatsCatTable(this, 0x1002_33BC, 0x1001_F574, 0x1001_F5C4, 0x1001_F524) &&
			vm.PTI(0x1001_F5C4) <= vm.PTR(this, 108) {
			vm.PTVcall(this, 16, 0, 0)
		}
	// Grooming, which usually loops back.
	case 6:
		table := uint32(0x1002_3368)
		if vm.PtCatsCatTable(this, table, 0x1001_F4CC, 0x1001_F520, 0x1001_F478) {
			count := vm.PTI(0x1001_F520)
			if count-2 == vm.PTR(this, 112) {
				if vm.PTRand()%10 < 9 {
					vm.PTSR(this, 108, 2)
					vm.PTSR(this, 112, vm.PTI(table+4))
				}
			} else if count <= vm.PTR(this, 108) {
				vm.PTVcall(this, 16, 0, 0)
			}
		}
	case 7:
		vm.PtCatsCatJump(this)
	// The pounce.
	case 8:
		t, at := vm.PTR(this, 112), vm.PTR(this, 120)
		if t < at {
			if vm.PtCatsAtTarget(this) {
				vm.PTF10005090(this, 12, 100)
			} else {
				first := PTBoolInt32(t == 0)
				vm.PTF100051C0(this, 0, 0, first)
				vm.PTF10005100(this, 15.0)
			}
		}
		ball := vm.PTP(this + 16)
		t, at = vm.PTR(this, 112), vm.PTR(this, 120)
		if t == at-1 && vm.PTI(ball+60) > 400 {
			vm.PtCatsKnockedOver(this, 11)
		} else {
			if t == at {
				vm.PtCatsDeflectBall(this)
				vm.PTF10004400(4, 50, false)
				vm.PTF10005480(this)
				vm.PTF10014040(25, 255)
				vm.PTF10014080(110)
			}
			vm.PTSR(this, 112, t+1)
			if t+1 >= at+10 {
				vm.PTF100054E0(this)
			}
		}
	case 9:
		vm.PtCatsCatPlay(this)
	// Knocked flying by a fast ball.
	case 10:
		if vm.PTR(this, 112) == 0 {
			vm.PtCatsDeflectBall(this)
			vm.PTF10005480(this)
			vm.PTF10014040(27, 255)
			vm.PTF10014080(112)
		}
		base, mirror := vm.PtCatsTumbleDirection(this)
		lift := float64(PTMaxInt32(vm.PTR(this, 60), 0))
		flight := math.Sqrt(lift * 4.999999925494195)
		t := float64(vm.PTR(this, 112))
		var pattern int32
		if t < flight {
			vm.PTF10005100(this, 7.0)
			h := PTFtol(lift - lift/(flight*flight)*(t*t))
			vm.PTSR(this, 44, PTMaxInt32(h, 0))
			if t >= 8.0 {
				pattern = base + 37
			} else {
				pattern = base + 36
			}
		} else {
			vm.PTSR(this, 44, 0)
			if t < flight+8.0 || t >= flight+16.0 {
				pattern = base + 38
			} else {
				pattern = base + 39
			}
		}
		vm.PTF10005090(this, pattern, mirror)
		end := PTFtol(flight)
		vm.PtCatsAfterHit(this, end+16, 64, end+120, end+240)
	case 11:
		if vm.PTR(this, 112) == 0 {
			vm.PtCatsDeflectBall(this)
			vm.PTF10005480(this)
			vm.PTF10014040(27, 255)
			vm.PTF10014080(112)
		}
		t := float64(vm.PTR(this, 112))
		if t >= 35.0 {
			vm.PTSR(this, 44, 0)
		} else {
			h := PTFtol(67.5 - (t-15.0)*(t-15.0)*0.3)
			vm.PTSR(this, 44, PTMaxInt32(h, 0))
			vm.PTF10005100(this, 7.0)
		}
		base, mirror := vm.PtCatsTumbleDirection(this)
		n := vm.PTR(this, 112)
		var pattern int32
		switch {
		case n < 8:
			pattern = base + 36
		case n < 30:
			pattern = base + 37
		case n >= 38 && n < 46:
			pattern = base + 39
		default:
			pattern = base + 38
		}
		vm.PTF10005090(this, pattern, mirror)
		vm.PtCatsAfterHit(this, 46, 63, 150, 270)
	}
}

// PtCatsKnockedOver: knocked over (state) by the ball: starts from here,
// flies along the ball's direction.
func (vm *PTVM) PtCatsKnockedOver(this uint32, state int32) {
	vm.PTVcall(this, 20, state, 0)
	vm.PTSR(this, 56, vm.PTR(this, 40))
	vm.PTSR(this, 60, vm.PTR(this, 44))
	vm.PTSR(this, 64, vm.PTR(this, 48))
	ball := vm.PTP(this + 16)
	target := [3]int32{
		vm.PTR(this, 40) + vm.PTI(ball+48),
		vm.PTR(this, 44) + vm.PTI(ball+52),
		vm.PTR(this, 48) + vm.PTI(ball+56),
	}
	vm.PtCatsSetTarget(this, target)
}

// PtCatsCatJump is state 7: leaping for the ball, landing at frame 49.
func (vm *PTVM) PtCatsCatJump(this uint32) {
	top := float64(PTMaxInt32(vm.PTR(this, 72)-200, 0))
	half := math.Sqrt(top + top)
	start := 49.0 - half
	end := half + 49.0
	t := float64(vm.PTR(this, 112))
	if start > t || t >= end {
		vm.PTSR(this, 44, 0)
		pattern := vm.PTI(0x1001_F5C8)
		vm.PTSR(this, 80, pattern)
	} else {
		k := (t - start) / (49.0 - start)
		vm.PTSR(this, 40, PTFtol(float64(vm.PTR(this, 68)-vm.PTR(this, 56))*k+float64(vm.PTR(this, 56))))
		vm.PTSR(this, 48, PTFtol(float64(vm.PTR(this, 76)-vm.PTR(this, 64))*k+float64(vm.PTR(this, 64))))
		h := PTFtol(top - top/((start-49.0)*(start-49.0))*((t-49.0)*(t-49.0)))
		vm.PTSR(this, 44, PTMaxInt32(h, 0))
		var pattern int32
		if t < (end-start)*0.5+start {
			pattern = vm.PTI(0x1001_F5CC)
		} else if t >= (end-start)*0.75+start {
			pattern = vm.PTI(0x1001_F5D4)
		} else {
			pattern = vm.PTI(0x1001_F5D0)
		}
		vm.PTSR(this, 80, pattern)
	}
	pattern := vm.PTR(this, 80)
	vm.PTF10005090(this, pattern, 100)
	if uint32(vm.PTR(this, 112)) == uint32(PTFtol(start)) {
		vm.PTF10014040(23, 255)
	}
	n := vm.PTR(this, 112)
	ball := vm.PTP(this + 16)
	if n == 49 && vm.PTI(ball+60) > 400 {
		vm.PtCatsKnockedOver(this, 10)
		return
	}
	if n == 50 {
		vm.PtCatsDeflectBall(this)
		vm.PTF10005480(this)
		vm.PTF10014040(26, 255)
		vm.PTF10014080(111)
		vm.PTF10004400(4, 50, false)
	}
	if float64(vm.PTR(this, 112)) < end+16.0 {
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	} else {
		vm.PTF100054E0(this)
	}
}

// PtCatsCatPlay is state 9: chasing the toy and batting it along.
func (vm *PTVM) PtCatsCatPlay(this uint32) {
	if vm.PTG(this, 7400) == 0 {
		vm.PTVcall(this, 16, 0, 0)
		return
	}
	vm.PTSR(this, 68, vm.PTG(this, 7408))
	vm.PTSR(this, 72, 0)
	vm.PTSR(this, 76, vm.PTG(this, 7416))
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF100051C0(this, 0, 0, first)
	saved := [3]int32{vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)}
	vm.PTF10005100(this, 15.0)
	// Earlier cats already chasing it have priority.
	number := vm.PTW(this, 312)
	for n := int32(0); n < 9; n++ {
		if n+11 >= number {
			continue
		}
		other := vm.PTActorAddr(uint32(n) + 11)
		if vm.PTR(other, 16) == 9 &&
			PTDistance(
				float64(vm.PTR(this, 40)), float64(vm.PTR(this, 48)),
				float64(vm.PTR(other, 40)), float64(vm.PTR(other, 48)),
			) < 240.0 {
			vm.PTSR(this, 40, saved[0])
			vm.PTSR(this, 44, saved[1])
			vm.PTSR(this, 48, saved[2])
			break
		}
	}
	d := PTDistance(
		float64(vm.PTR(this, 40)), float64(vm.PTR(this, 48)),
		float64(vm.PTR(this, 68)), float64(vm.PTR(this, 76)),
	)
	if vm.PTF(1864) == 1 && vm.PTF(1853) < 300 && d < 120.0 {
		vm.PTSF(1855, vm.PTF(1852))
		vm.PTSF(1856, vm.PTF(1853))
		vm.PTSF(1857, vm.PTF(1854))
		speed := vm.PTRand()%50 + 100
		vm.PTSF(1861, speed)
		lift := vm.PTRand()%200 + 50
		vm.PTSF(1862, lift)
		vm.PTSF(1863, 0)
		vm.PTSF(1864, 0)
		x, z := float64(vm.PTF(1858)), float64(vm.PTF(1860))
		c, s := math.Cos(0.785398163375), math.Sin(0.785398163375)
		vm.PTSF(1858, 2*PTFtol(c*x*0.5-s*z))
		vm.PTSF(1860, PTFtol(s*x*0.5+c*z))
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTR(this, 112)%200 == 0 {
		vm.PTSR(this, 20, 0)
	}
}

// ---- helpers shared by the two classes ------------------------------------

// PtC10WalkField walks with sub_100051C0 at step (class5.rs walk_field).
func (vm *PTVM) PtC10WalkField(this uint32, set int32, step float64) {
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF100051C0(this, set, 0, first)
	vm.PTF10005100(this, step)
}

// PtC10SetTarget writes the target position (class1.rs set_target).
func (vm *PTVM) PtC10SetTarget(this uint32, p [3]int32) {
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtC10AtTarget reports whether the actor has reached its target.
func (vm *PTVM) PtC10AtTarget(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtCatsWalkField walks with sub_100051C0 at step (class5.rs walk_field).
func (vm *PTVM) PtCatsWalkField(this uint32, set int32, step float64) {
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF100051C0(this, set, 0, first)
	vm.PTF10005100(this, step)
}

// PtCatsSetTarget writes the target position (class1.rs set_target).
func (vm *PTVM) PtCatsSetTarget(this uint32, p [3]int32) {
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtCatsAtTarget reports whether the actor has reached its target.
func (vm *PTVM) PtCatsAtTarget(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtCatsAtHome reports whether the actor is at its home position
// (class1.rs at_home).
func (vm *PTVM) PtCatsAtHome(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}
