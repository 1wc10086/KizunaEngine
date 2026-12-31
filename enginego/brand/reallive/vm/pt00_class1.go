// pt00_class1.go ports actor class 1 of the PT00 subsystem, the catcher
// (crates/reallive/src/pt00/actors/class1.rs, DLL vtable 0x1001C23C).
//
// The Rust port keeps the DLL's flat actor model, so every method is one
// decompiled function that works on `this` through Pt00::r/sr. This file
// keeps that shape: ptC1Catcher embeds PTBase and the methods call the same
// PTVM helpers at the same byte offsets. The interface slots only dispatch
// into the ported functions, so each Rust function keeps its
// PtC1<rustName> name.
package vm

import "math"

// ptC1Vtable is the DLL vtable of actor class 1; PTConstruct's classes table
// pairs it with actor 1 (the catcher).
const ptC1Vtable uint32 = 0x1001_C23C

// ptC1Classes pairs DLL vtables with Go actor constructors. Each
// pt00_classN.go fills its own entry from init(), the Go form of
// PTConstruct's classes table.
var ptC1Classes = map[uint32]func(vm *PTVM, index int32, object uint32) PTActor{}

func init() {
	ptC1Classes[ptC1Vtable] = ptC1New
}

// ptC1New builds the catcher on the object PTConstruct allocated for it.
func ptC1New(vm *PTVM, index int32, object uint32) PTActor {
	return &ptC1Catcher{PTBase: PTBase{VM: vm, Index: index, Addr: object}}
}

// ptC1Catcher is actor class 1: the catcher.
type ptC1Catcher struct {
	PTBase
}

var _ PTActor = (*ptC1Catcher)(nil)

// PTBallIncoming is slot 6: f_10007070.
func (c *ptC1Catcher) PTBallIncoming() { c.PtC1F10007070() }

// PTRun is slot 7: f_10007100.
func (c *ptC1Catcher) PTRun() { c.PtC1F10007100() }

// PTAnimate is slot 8: f_100076f0.
func (c *ptC1Catcher) PTAnimate() { c.PtC1F100076F0() }

// PtC1F10007070 is sub_10007070 (slot 6): decide whether the incoming ball
// is worth reacting to.
func (c *ptC1Catcher) PtC1F10007070() {
	vm := c.VM
	this := c.Addr
	mode := vm.PTR(this, 12)
	switch mode {
	case 2, 4:
		if !c.PtC1F10007300() {
			vm.PTSR(this, 24, 0)
		}
	case 5, 6, 8:
		if !c.PtC1F10007430() {
			vm.PTSR(this, 24, 0)
		}
	default:
		// The guarded arm comes before 0 in the DLL's switch, so a
		// fielder takes it even in mode 0.
		if vm.PTF10005500(this) {
			// (sub_100074E0 always fails.)
			if !c.PtC1F10007430() {
				vm.PTSR(this, 24, 0)
			}
		} else if mode == 0 {
			vm.PTF10004EF0(this)
		}
	}
}

// PtC1F10007100 is sub_10007100 (slot 7): the catcher's per-frame decision.
func (c *ptC1Catcher) PtC1F10007100() {
	vm := c.VM
	this := c.Addr
	mode := vm.PTR(this, 12)
	switch mode {
	case 2:
		vm.PTVcall(this, 20, 1, 0)
	case 4:
		vm.PTVcall(this, 20, 4, 0)
	case 5:
		vm.PTVcall(this, 20, 5, 0)
	case 6:
		if !c.PtC1F100074F0() {
			vm.PTVcall(this, 20, 6, 0)
		}
	case 8:
		state := int32(11)
		if vm.PTB(0x1002_29EC) != 0 {
			state = 12
		}
		vm.PTVcall(this, 20, state, 0)
	default:
		if vm.PTF10005500(this) {
			if !c.PtC1F100074F0() && vm.PTR(this, 16) != 8 {
				vm.PTVcall(this, 20, 7, 0)
			}
		} else if mode == 0 {
			if vm.PTR(this, 24) == 1 {
				if !c.PtC1F10007530() {
					c.PtC1ChaseLanding()
					vm.PTVcall(this, 20, 17, 0)
				}
			} else {
				vm.PTVcall(this, 20, 13, 0)
			}
		}
	}
}

// PtC1ChaseLanding targets the nearest point of the ball's predicted path,
// or where it lands if that is nearer home.
func (c *ptC1Catcher) PtC1ChaseLanding() {
	vm := c.VM
	this := c.Addr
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

// PtC1F10007300 is sub_10007300: take a pitch that comes close.
func (c *ptC1Catcher) PtC1F10007300() bool {
	vm := c.VM
	this := c.Addr
	ball := vm.PTP(this + 16)
	if PTDistance(
		float64(vm.PTI(ball+24)),
		float64(vm.PTI(ball+32)),
		float64(vm.PTR(this, 40)),
		float64(vm.PTR(this, 48)),
	) >= 600.0 {
		return false
	}
	if vm.PTI(ball+32) >= vm.PTR(this, 48) ||
		float64(vm.PTI(ball+28)-vm.PTR(this, 44)) >= 1200.0 {
		return false
	}
	vm.PTVcall(this, 20, 2, 0)
	vm.PTSR(this, 56, vm.PTR(this, 40))
	vm.PTSR(this, 60, vm.PTR(this, 44))
	vm.PTSR(this, 64, vm.PTR(this, 48))
	v7, v8 := int32(0), int32(5000)
	if vm.PTR(this, 12) == 2 {
		v7, v8 = vm.PTR(this, 28), vm.PTR(this, 36)
	}
	vm.PTSR(this, 68, v8+vm.PTR(this, 40)-vm.PTR(this, 48))
	vm.PTSR(this, 72, 0)
	vm.PTSR(this, 76, vm.PTR(this, 40)+vm.PTR(this, 48)-v7)
	vm.PTF10005460(this)
	number := vm.PTW(this, 312)
	vm.PTF10004400(number+10, 50, false)
	return true
}

// PtC1F10007430 is sub_10007430: catch a pitch passing within reach.
func (c *ptC1Catcher) PtC1F10007430() bool {
	return c.PtC1PitchCatch(3, 1)
}

// PtC1PitchCatch catches a pitch passing within reach: enter state when it
// arrives and set F[808] to flag (sub_10007430, sub_10009AB0).
func (c *ptC1Catcher) PtC1PitchCatch(state, flag int32) bool {
	vm := c.VM
	this := c.Addr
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

// PtC1F100074F0 is sub_100074F0: walk home if away from it.
func (c *ptC1Catcher) PtC1F100074F0() bool {
	if c.PtC1AtHome() {
		return false
	}
	c.VM.PTVcall(c.Addr, 20, 18, 0)
	return true
}

// PtC1AtHome reports whether the actor stands on its home position.
func (c *ptC1Catcher) PtC1AtHome() bool {
	vm, this := c.VM, c.Addr
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}

// PtC1AtTarget reports whether the actor reached its target.
func (c *ptC1Catcher) PtC1AtTarget() bool {
	vm, this := c.VM, c.Addr
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtC1F10007530 is sub_10007530: catch a fly ball on its predicted path.
func (c *ptC1Catcher) PtC1F10007530() bool {
	return c.PtC1FlyCatch(14, 15)
}

// PtC1FlyCatch catches a fly ball on its predicted path, low (low) or high
// (high) (sub_10007530, sub_10009810).
func (c *ptC1Catcher) PtC1FlyCatch(low, high int32) bool {
	vm := c.VM
	this := c.Addr
	caught := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(3)
	reach := int32(60)
	for v4 := uint32(PTBall + 44); v4 < 0x1002_29C8; v4 += 36 {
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
			state := int32(0)
			ok := false
			if d >= reachF || height >= 300.0 {
				if d >= reachF || height >= 600.0 {
					ok = false
				} else {
					state, ok = high, true
				}
			} else {
				state, ok = low, true
			}
			if ok {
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
		frame += 3
		reach += 45
	}
	return caught
}

// PtC1WalkToTarget walks towards the target (sub_100051C0 in the field,
// sub_10005310 at the plate).
func (c *ptC1Catcher) PtC1WalkToTarget() {
	vm, this := c.VM, c.Addr
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	if vm.PTR(this, 12) != 0 {
		vm.PTF100051C0(this, 0, 0, first)
	} else {
		vm.PTF10005310(this, 0, 101, first)
	}
	vm.PTF10005100(this, 15.0)
}

// PtC1F100076F0 is sub_100076F0 (slot 8): the catcher's states.
func (c *ptC1Catcher) PtC1F100076F0() {
	vm := c.VM
	this := c.Addr
	state := vm.PTR(this, 16)
	switch state {
	case 1:
		c.PtC1F100079F0()
	case 2:
		// Standing up after the catch.
		table := uint32(0x1002_2AC0)
		vm.PTPrefixTable(table, 0x1001_E200, 0x1001_E214)
		vm.PTTableSeek(this, table, 0x1001_E1EC, 0x1001_E214)
		dx := vm.PTR(this, 68) - vm.PTR(this, 56)
		dz := vm.PTR(this, 76) - vm.PTR(this, 64)
		facing := PTDirection8(float64(dx), float64(dz), vm.PTR(this, 52))
		vm.PTSR(this, 52, facing)
		base := vm.PTI(0x1001_E1EC + 4*uint32(vm.PTR(this, 108)))
		pattern, mirror := int32(0), int32(0)
		hasLook := true
		switch facing {
		case 0:
			pattern, mirror = base, -100
		case 1:
			pattern, mirror = base+4, -100
		case 2:
			pattern, mirror = base+8, -100
		case 3:
			pattern, mirror = base+12, -100
		case 4:
			pattern, mirror = base+16, 100
		case 5:
			pattern, mirror = base+12, 100
		case 6:
			pattern, mirror = base+8, 100
		case 7:
			pattern, mirror = base+4, 100
		default:
			hasLook = false
		}
		if hasLook {
			vm.PTF10005090(this, pattern, mirror)
		}
		step := PTMaxInt32(10*(60-vm.PTR(this, 112))/60, 0)
		vm.PTF10005100(this, float64(step))
		if vm.PTR(this, 112) == 0 {
			vm.PTF10014080(11)
		}
		if vm.PTR(this, 112) == vm.PTI(table+4) {
			vm.PTF10014040(20, 255)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_E214) {
			vm.PTF10005590(this, 30)
		}
	case 3:
		// Throwing back to the pitcher.
		table := uint32(0x1002_2AD4)
		vm.PTPrefixTable(table, 0x1001_E280, 0x1001_E2E8)
		if vm.PTR(this, 112) == 0 {
			ball := vm.PTP(this + 16)
			v := func(n uint32) int32 { return vm.PTI(ball + 4*n) }
			x, y, z := v(6), v(7), v(8)
			dx, dy, dz := v(12), v(13), v(14)
			speed := PTFtol(float64(v(15)) * 0.3)
			lift := PTFtol(float64(v(20)) * 0.3)
			vm.PTF10002BD0(x, y, z, dx, dy, dz, speed, lift)
			vm.PTF10014040(16, 255)
			vm.PTF10014080(10)
			number := vm.PTW(this, 312)
			vm.PTF10004400(number+10, 50, false)
			if vm.PTR(this, 12) == 7 {
				a3, a5 := vm.PTActorAddr(3), vm.PTActorAddr(5)
				vm.PTVcall(a3, 20, 3, 0)
				vm.PTVcall(a5, 20, 3, 0)
			}
		}
		pattern := vm.PTTableSeek(this, table, 0x1001_E218, 0x1001_E2E8)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTI(0x1002_2AE0) {
			vm.PTSR(this, 128, 1)
			vm.PTSR(this, 132, 1)
		}
		end := vm.PTI(0x1002_2B34)
		if vm.PTR(this, 112) == end {
			vm.PTF100140A0(10)
			vm.PTSR(this, 128, 4)
			vm.PTSR(this, 132, 1)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == end {
			vm.PTF10005590(this, 30)
		}
	case 4:
		// Running round the field.
		a := float64(vm.PTR(this, 124))*0.003333333333333334 + PTPi
		vm.PTSR(this, 68, PTFtol(math.Cos(a)*4500.0))
		vm.PTSR(this, 72, 0)
		vm.PTSR(this, 76, PTFtol(math.Sin(a)*4500.0+5000.0))
		first := PTBoolInt32(vm.PTR(this, 112) == 0)
		vm.PTF100051C0(this, 0, 0, first)
		vm.PTF10005100(this, 15.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 5, 6:
		// Looping animations.
		table, source, count, patterns := uint32(0x1002_2B3C), uint32(0x1001_E300), uint32(0x1001_E314), uint32(0x1001_E2EC)
		if state == 6 {
			table, source, count, patterns = 0x1002_2B50, 0x1001_E330, 0x1001_E348, 0x1001_E318
		}
		vm.PTPrefixTable(table, source, count)
		pattern := vm.PTTableSeek(this, table, patterns, count)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, count) {
			vm.PTSR(this, 112, 0)
		}
	case 7:
		vm.PTF10005090(this, 41, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 8:
		sets := [6][4]uint32{
			{0x1001_E35C, 0x1001_E34C, 0x1001_E354, 0x1002_2B68},
			{0x1001_E370, 0x1001_E360, 0x1001_E368, 0x1002_2B70},
			{0x1001_E3BC, 0x1001_E374, 0x1001_E398, 0x1002_2B78},
			{0x1001_E3D0, 0x1001_E3C0, 0x1001_E3C8, 0x1002_2B9C},
			{0x1001_E424, 0x1001_E3D4, 0x1001_E3FC, 0x1002_2BA4},
			{0x1001_E458, 0x1001_E428, 0x1001_E440, 0x1002_2BCC},
		}
		c.PtC1SceneSet(sets, true)
	case 9:
		table := uint32(0x1002_2BE4)
		vm.PTPrefixTable(table, 0x1001_E464, 0x1001_E46C)
		mirror, mode := int32(100), int32(6)
		if vm.PTG(this, 3232) == 3 {
			mirror, mode = -100, 7
		}
		pattern := vm.PTTableSeek(this, table, 0x1001_E45C, 0x1001_E46C)
		vm.PTF10005090(this, pattern, mirror)
		if vm.PTR(this, 112) == 0 {
			vm.PTSR(this, 128, mode)
			vm.PTSR(this, 132, 1)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTG(this, 3232) == 3 && vm.PTG(this, 4496) != 9 {
			vm.PTVcall(this, 20, 7, 0)
		}
		if vm.PTG(this, 3232) == 5 && vm.PTG(this, 4816) != 7 {
			vm.PTVcall(this, 20, 7, 0)
		}
	case 10:
		table := uint32(0x1002_2BEC)
		vm.PTPrefixTable(table, 0x1001_E498, 0x1001_E4C0)
		pattern := vm.PTTableSeek(this, table, 0x1001_E470, 0x1001_E4C0)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == 0 {
			vm.PTF10014040(30, 255)
			vm.PTF10014080(120)
		}
		if vm.PTR(this, 112) < vm.PTI(0x1002_2C04) {
			vm.PTSR(this, 68, vm.PTR(this, 40))
			vm.PTSR(this, 72, vm.PTR(this, 44))
			vm.PTSR(this, 76, vm.PTR(this, 48)+1000)
			vm.PTF10005100(this, 4.0)
		}
		c.PtC1F100083B0()
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 11:
		vm.PTF10005090(this, 54, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 12:
		vm.PTSR(this, 20, 0)
		vm.PTSI(0x1001_E538, 232)
		table := uint32(0x1002_2C3C)
		vm.PTPrefixTable(table, 0x1001_E538, 0x1001_E558)
		total := vm.PTTableTotal(table, 0x1001_E558)
		if total != 0 {
			vm.PTSR(this, 112, vm.PTR(this, 112)%total)
		}
		pattern := vm.PTTableSeek(this, table, 0x1001_E518, 0x1001_E558)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == vm.PTI(table) {
			for _, off := range []uint32{7324, 7356, 7360, 7364} {
				vm.PTSG(this, off, 0)
			}
		}
		if vm.PTR(this, 112) == vm.PTI(0x1002_2C4C) {
			vm.PTSG(this, 7324, 1)
			vm.PTSG(this, 7328, vm.PTR(this, 40))
			vm.PTSG(this, 7332, 300)
			vm.PTSG(this, 7336, vm.PTR(this, 48))
			vm.PTSG(this, 7340, vm.PTG(this, 7328))
			vm.PTSG(this, 7344, vm.PTG(this, 7332))
			vm.PTSG(this, 7348, vm.PTG(this, 7336))
			vm.PTSG(this, 7352, 0)
			vm.PTSG(this, 7356, 34)
			vm.PTSG(this, 7360, 72)
			vm.PTSG(this, 7364, 0)
			if vm.PTG(this, 1400) == 3 {
				vm.PTF10004400(3, 50, true)
			}
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 13:
		c.PtC1Patrol(101)
	case 14, 15:
		// Catching the ball low (14) or high (15).
		if vm.PTR(this, 112) == vm.PTR(this, 120)-50 {
			number := vm.PTW(this, 312)
			vm.PTF10004400(number+10, 50, false)
		}
		t, catchAt := vm.PTR(this, 112), vm.PTR(this, 120)
		if state == 14 {
			if t < catchAt {
				if c.PtC1AtTarget() {
					vm.PTF10005090(this, 135, 100)
				} else {
					first := PTBoolInt32(t == 0)
					vm.PTF10005310(this, 0, 101, first)
					vm.PTF10005100(this, 15.0)
				}
			}
		} else if t >= catchAt {
			vm.PTF10005090(this, 136, 100)
		} else if c.PtC1AtTarget() {
			vm.PTF10005090(this, 137, 100)
		} else {
			first := PTBoolInt32(t == 0)
			vm.PTF10005310(this, 0, 101, first)
			vm.PTF10005100(this, 15.0)
		}
		if vm.PTR(this, 112) == vm.PTR(this, 120) {
			ball := vm.PTP(this + 16)
			vm.PTSI(ball, 0)
			vm.PTSI(ball+60, 0)
			vm.PTF10014040(15, 255)
			if state == 14 {
				vm.PTF10014080(12)
			} else {
				vm.PTF10014080(13)
			}
		}
		if state == 14 && vm.PTR(this, 120) <= vm.PTR(this, 112) {
			vm.PTF10005090(this, 134, 100)
		}
		t = vm.PTR(this, 112)
		if t == vm.PTR(this, 120)+48 {
			vm.PTVcall(this, 20, 16, 0)
		} else {
			vm.PTSR(this, 112, t+1)
		}
	case 16:
		table := uint32(0x1002_2C5C)
		vm.PTPrefixTable(table, 0x1001_E56C, 0x1001_E57C)
		pattern := vm.PTTableSeek(this, table, 0x1001_E55C, 0x1001_E57C)
		vm.PTF10005090(this, pattern, 100)
		if vm.PTR(this, 112) == 36 {
			c.PtC1F1000AC70()
			vm.PTF10014040(6, 255)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_E57C) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 17:
		c.PtC1WalkToTarget()
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 18:
		vm.PTSR(this, 68, vm.PTR(this, 28))
		vm.PTSR(this, 72, vm.PTR(this, 32))
		vm.PTSR(this, 76, vm.PTR(this, 36))
		c.PtC1WalkToTarget()
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if c.PtC1AtHome() {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// PtC1SceneSet chooses a scene animation by this[311] (sets 0 and 1 share a
// table; with mirror, set 0 faces left and set 1 right). Each entry is
// (countAt, patterns, source, table).
func (c *ptC1Catcher) PtC1SceneSet(sets [6][4]uint32, mirror bool) {
	vm, this := c.VM, c.Addr
	set := vm.PTW(this, 311)
	if set == 99 || set < 0 || set > 6 {
		return
	}
	entry := sets[PTMaxInt32(set, 1)-1]
	countAt, patterns, source, table := entry[0], entry[1], entry[2], entry[3]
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

// PtC1Patrol paces between two points either side of home (pattern is the
// walking animation).
func (c *ptC1Catcher) PtC1Patrol(pattern int32) {
	vm, this := c.VM, c.Addr
	hx, hy, hz := vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)
	var a, b [3]int32
	switch {
	case hx > 0:
		a, b = [3]int32{hx - 1400, hy, hz + 700}, [3]int32{hx + 1400, hy, hz - 700}
	case hx < 0:
		a, b = [3]int32{hx - 1400, hy, hz - 700}, [3]int32{hx + 1400, hy, hz + 700}
	default:
		a, b = [3]int32{hx - 1400, hy, hz}, [3]int32{hx + 1400, hy, hz}
	}
	target := [3]int32{vm.PTR(this, 68), vm.PTR(this, 72), vm.PTR(this, 76)}
	if target != a && target != b {
		c.PtC1SetTarget(a)
	}
	if c.PtC1AtTarget() {
		target = [3]int32{vm.PTR(this, 68), vm.PTR(this, 72), vm.PTR(this, 76)}
		if target == a {
			c.PtC1SetTarget(b)
		} else {
			c.PtC1SetTarget(a)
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

// PtC1SetTarget writes the target position (record[17..19]).
func (c *ptC1Catcher) PtC1SetTarget(p [3]int32) {
	c.VM.PTSR(c.Addr, 68, p[0])
	c.VM.PTSR(c.Addr, 72, p[1])
	c.VM.PTSR(c.Addr, 76, p[2])
}

// PtC1F100079F0 is sub_100079F0 (state 1): strolling around home.
func (c *ptC1Catcher) PtC1F100079F0() {
	vm, this := c.VM, c.Addr
	a := float64(vm.PTR(this, 124)%360) * 0.01745329251944444
	vm.PTSR(this, 68, PTFtol(math.Cos(a)*1000.0+float64(vm.PTR(this, 28))))
	vm.PTSR(this, 72, 0)
	vm.PTSR(this, 76, PTFtol(math.Sin(a)*1000.0+float64(vm.PTR(this, 36))))
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF100051C0(this, 0, 20, first)
	vm.PTF10005100(this, 15.0)
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
}

// PtC1F100083B0 is sub_100083B0: the thrown cap (F[1805..=1809]).
func (c *ptC1Catcher) PtC1F100083B0() {
	vm, this := c.VM, c.Addr
	table := uint32(0x1002_2C14)
	vm.PTPrefixTable(table, 0x1001_E4EC, 0x1001_E514)
	vm.PTSR(this, 108, 0)
	count := vm.PTI(0x1001_E514)
	index := int32(0)
	for index < count-1 && vm.PTR(this, 112) >= vm.PTI(table+4*uint32(index)) {
		index++
		vm.PTSR(this, 108, index)
	}
	vm.PTSG(this, 7236, vm.PTI(0x1001_E4C4+4*uint32(vm.PTR(this, 108))))
	if vm.PTR(this, 112) == 0 {
		vm.PTSG(this, 7220, 1)
	}
	vm.PTSG(this, 7224, vm.PTR(this, 28))
	vm.PTSG(this, 7232, vm.PTR(this, 36)-100)
	span := vm.PTI(0x1002_2C20)
	height := PTArc(vm.PTR(this, 112), span/-2, span/2, 100)
	vm.PTSG(this, 7228, PTMaxInt32(height, 0))
}

// PtC1F1000AC70 is sub_1000AC70: throws to the target.
func (c *ptC1Catcher) PtC1F1000AC70() {
	vm, this := c.VM, c.Addr
	vm.PTThrowAtTarget(vm.PTR(this, 40), vm.PTR(this, 44)+200, vm.PTR(this, 48), 400, 400)
}
