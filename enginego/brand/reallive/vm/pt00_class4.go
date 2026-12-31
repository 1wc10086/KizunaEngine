// pt00_class4.go ports actor class 4 of RealLive's PT00 subsystem
// (crates/reallive/src/pt00/actors/class4.rs) to Go.
//
// The Rust port keeps the DLL's C++ object model: class4.rs adds methods to
// the shared Pt00 object, and the vtable of actor class 4 (0x1001C1D0)
// selects them for slots 7 (run), 8 (animate) and the cut-in pattern setter.
// Go has no vtable, so ptC4Actor embeds PTBase and overrides those slots.
// The helpers stay methods for the same reason they are methods in Rust:
// they read and write the actor record through `this`, the DLL object
// address, via the PT* memory helpers of pt00.go.
package vm

// ptC4Actor is actor class 4 (vtable 0x1001C1D0, actor index 4): the fielder
// that catches fly balls, dives for ground balls, throws and plays the catch
// animations. The actor-specific slots live here; everything else is PTBase.
type ptC4Actor struct {
	PTBase
}

var _ PTActor = (*ptC4Actor)(nil)

// ptC4Kinds maps a DLL actor vtable to the Go implementation of that class.
// pt00.go's PTConstruct builds the twenty actors from the DLL's vtable table
// (its `classes` array); this registry is the Go side of the same table,
// filled from init() by each actor class file.
var ptC4Kinds = map[uint32]func(vm *PTVM, index int32, object uint32) PTActor{}

// ptC4RegisterKind installs one actor class. A duplicate vtable is a porting
// bug, so it panics at startup (the same policy as dt00's DTRegisterMethod).
func ptC4RegisterKind(vtable uint32, build func(vm *PTVM, index int32, object uint32) PTActor) {
	if _, exists := ptC4Kinds[vtable]; exists {
		panic("pt00: actor class registered twice")
	}
	ptC4Kinds[vtable] = build
}

func init() {
	// Class 4 is the fifth row of PTConstruct's classes table.
	ptC4RegisterKind(0x1001_C1D0, func(vm *PTVM, index int32, object uint32) PTActor {
		actor := &ptC4Actor{PTBase: PTBase{VM: vm, Index: index, Addr: object}}
		if index >= 0 && index < int32(PTActorCount) {
			vm.actors[index] = actor
		}
		return actor
	})
}

// ---- vtable slots --------------------------------------------------------

// PTRun is vtable slot 7 (sub_1000AE40).
func (a *ptC4Actor) PTRun() { a.PtC4F1000AE40(a.Addr) }

// PTAnimate is vtable slot 8 (sub_1000B4A0).
func (a *ptC4Actor) PTAnimate() { a.PtC4F1000B4A0(a.Addr) }

// PTSetPattern is sub_1000AE10: the cut-in pattern setter shared with actors
// 3 and 5. The Rust signature takes `this`; the caller's actor argument is
// not used by this class.
func (a *ptC4Actor) PTSetPattern(actor, set int32) { a.PtC4F1000AE10(a.Addr, set) }

// ---- class 4 -------------------------------------------------------------

// PtC4F1000AE10 is sub_1000AE10: plays scene animation set `set`.
func (a *ptC4Actor) PtC4F1000AE10(this uint32, set int32) {
	a.VM.PTSR(this, 16, 0)
	a.VM.PTVcall(this, 20, 2, 0)
	a.VM.PTSW(this, 311, set)
}

// PtC4F1000AE40 is sub_1000AE40 (slot 7): in state 0 pick a random idle
// state; in state 1 try to catch the ball, else chase where it will land.
func (a *ptC4Actor) PtC4F1000AE40(this uint32) {
	switch a.VM.PTR(this, 24) {
	case 0:
		state := int32(2)
		if a.VM.PTRand()%3 > 1 {
			state = 3
		}
		a.VM.PTVcall(this, 20, state, 0)
	case 1:
		if !a.PtC4F1000AF90(this) && !a.PtC4F1000B1D0(this) {
			a.PtC4ChaseLanding(this)
			a.VM.PTVcall(this, 20, 12, 0)
		}
	}
}

// PtC4F1000AF90 is sub_1000AF90: catch a fly ball: low (4), high (5) or
// jumping (8).
func (a *ptC4Actor) PtC4F1000AF90(this uint32) bool {
	return a.PtC4InfieldFlyCatch(this, [3]int32{4, 5, 8})
}

// PtC4InfieldFlyCatch is the body shared by sub_1000AF90 and sub_1000CCF0:
// walk the ball's predicted path (36-byte points, growing reach) and take the
// nearest point the fielder can reach with a low, high or jumping catch.
func (a *ptC4Actor) PtC4InfieldFlyCatch(this uint32, states [3]int32) bool {
	caught := false
	best := 99999999.0
	if a.VM.PTI(PTBall) == 0 && a.VM.PTI(PTBall+4) == 0 && a.VM.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(3)
	reach := int32(60)
	v4 := PTBall + 44
	for v4 < 0x1002_29C8 {
		// at(n) is the n-th word of the predicted path point v4; negative n
		// reaches back into the point's start position, as the DLL does.
		at := func(n int32) int32 { return a.VM.PTI(v4 + uint32(4*n)) }
		d := PTSegmentFoot(
			float64(at(-11)),
			float64(at(-9)),
			float64(at(-2)),
			float64(at(0)),
			float64(a.VM.PTR(this, 40)),
			float64(a.VM.PTR(this, 48)),
		).Distance
		height := float64(at(-1) - a.VM.PTR(this, 44))
		if d < best {
			reachF := float64(reach)
			x, y, z := at(-2), at(-1), at(0)
			var (
				state  int32
				target [3]int32
				jump   bool
				take   bool
			)
			if d >= reachF || height >= 300.0 {
				if d < reachF && height < 600.0 {
					state, target, take = states[1], [3]int32{x, 0, z}, true
				} else if float64(reach-525) <= d || height >= 900.0 {
					take = false
				} else {
					state, target, jump, take = states[2], [3]int32{x, y, z}, true, true
				}
			} else {
				state, target, take = states[0], [3]int32{x, 0, z}, true
			}
			if take {
				best = d
				a.VM.PTVcall(this, 20, state, 0)
				if jump {
					// Remember where the jump started so the jump animation
					// can return there.
					a.VM.PTSR(this, 56, a.VM.PTR(this, 40))
					a.VM.PTSR(this, 60, a.VM.PTR(this, 44))
					a.VM.PTSR(this, 64, a.VM.PTR(this, 48))
				}
				a.PtC4SetTarget(this, target)
				a.VM.PTSR(this, 120, frame)
				a.VM.PTF10005460(this)
				caught = true
			}
		}
		v4 += 36
		frame += 3
		reach += 45
	}
	return caught
}

// PtC4F1000B1D0 is sub_1000B1D0: dive for a ground ball.
func (a *ptC4Actor) PtC4F1000B1D0(this uint32) bool {
	return a.PtC4DiveForBall(this, 9)
}

// PtC4DiveForBall is the body shared by sub_1000B1D0 and sub_1000CE90: it
// dives (state `state`) when the glove, offset by the facing direction, can
// reach the ball's path and the ball is coming towards the fielder.
func (a *ptC4Actor) PtC4DiveForBall(this uint32, state int32) bool {
	found := false
	best := 99999999.0
	frame := int32(3)
	reach := int32(60)
	var ox, oy, oz int32
	point := PTBall
	for {
		p := func(n uint32) int32 { return a.VM.PTI(point + 4*n) }
		facing := PTDirection8(
			float64(p(9)-a.VM.PTR(this, 40)),
			float64(p(11)-a.VM.PTR(this, 48)),
			a.VM.PTR(this, 52),
		)
		a.VM.PTSR(this, 52, facing)
		// The glove is offset from the fielder by the facing direction.
		switch facing {
		case 0:
			ox, oy, oz = 0, 0, 320
		case 1:
			ox, oy, oz = 360, 0, 200
		case 2:
			ox, oy, oz = 420, 0, -80
		case 3:
			ox, oy, oz = 270, 0, -140
		case 4:
			ox, oy, oz = 80, 0, -200
		case 5:
			ox, oy, oz = -440, 0, -80
		case 6:
			ox, oy, oz = -520, 0, 0
		case 7:
			ox, oy, oz = -320, 0, 160
		}
		foot := PTSegmentFoot(
			float64(p(0)-ox),
			float64(p(2)-oz),
			float64(p(9)-ox),
			float64(p(11)-oz),
			float64(a.VM.PTR(this, 40)),
			float64(a.VM.PTR(this, 48)),
		)
		if float64(reach) > foot.Distance && float64(p(10)-a.VM.PTR(this, 44)) < 300.0 {
			ball := a.VM.PTP(this + 16)
			toward := (foot.Y-float64(a.VM.PTR(this, 48)))*float64(a.VM.PTI(ball+56)) +
				(foot.X-float64(a.VM.PTR(this, 40)))*float64(a.VM.PTI(ball+48))
			if a.VM.PTI(ball+60) > 100 && foot.Distance < best && toward >= 0.0 {
				best = foot.Distance
				a.VM.PTVcall(this, 20, state, 0)
				a.VM.PTSR(this, 56, a.VM.PTR(this, 40))
				a.VM.PTSR(this, 60, a.VM.PTR(this, 44))
				a.VM.PTSR(this, 64, a.VM.PTR(this, 48))
				target := [3]int32{p(9) - ox, p(10) - oy, p(11) - oz}
				a.PtC4SetTarget(this, target)
				a.VM.PTSR(this, 120, frame)
				a.VM.PTF10005460(this)
				found = true
			}
		}
		reach += 45
		frame += 3
		point += 36
		if point >= 0x1002_299C {
			break
		}
	}
	return found
}

// PtC4F1000B4A0 is sub_1000B4A0 (slot 8): dispatch on the animation state,
// then update which glove frame the current pattern shows.
func (a *ptC4Actor) PtC4F1000B4A0(this uint32) {
	switch a.VM.PTR(this, 16) {
	case 1:
		a.PtC4F1000B5A0(this)
	case 2:
		a.PtC4F1000B600(this)
	case 3:
		a.PtC4F1000B710(this)
	case 4:
		a.PtC4F1000B850(this)
	case 5:
		a.PtC4F1000B970(this)
	case 6:
		a.PtC4F1000B940(this)
	case 7:
		a.PtC4F1000BAA0(this)
	case 8:
		a.PtC4F1000BD60(this)
	case 9:
		a.PtC4F1000BAC0(this)
	case 10:
		a.PtC4F1000C120(this)
	case 11:
		a.PtC4F1000BFD0(this)
	case 12:
		a.PtC4F1000B790(this)
	case 13:
		a.PtC4F1000B7D0(this)
	}
	a.PtC4GloveFrame(this)
}

// PtC4GloveFrame picks which of the eight glove frames the current pattern
// shows (record[34], 0 for none). The DLL's pattern table has eight entries
// at 51, 55, ... 79, each covering [top-2, top].
func (a *ptC4Actor) PtC4GloveFrame(this uint32) {
	a.VM.PTSR(this, 136, 0)
	pattern := a.VM.PTR(this, 80)
	for n := int32(0); 51+4*n < 83; n++ {
		top := 51 + 4*n
		if top-2 <= pattern && pattern <= top {
			a.VM.PTSR(this, 136, n+1)
		}
	}
}

// PtC4F1000B5A0 is sub_1000B5A0 (state 1): idle for a random while.
func (a *ptC4Actor) PtC4F1000B5A0(this uint32) {
	if a.VM.PTR(this, 112) == 0 {
		facing := a.VM.PTR(this, 52)
		a.VM.PTF10005090(this, facing, 100)
		wait := a.VM.PTRand() % 200
		a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+wait)
	}
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	if a.VM.PTR(this, 112) >= 300 {
		a.VM.PTVcall(this, 16, 0, 0)
	}
}

// PtC4F1000B600 is sub_1000B600 (state 2): pacing, switching ends every
// 400 frames.
func (a *ptC4Actor) PtC4F1000B600(this uint32) {
	phase := a.VM.PTR(this, 124) % 800
	hx, hz := a.VM.PTR(this, 28), a.VM.PTR(this, 36)
	near := !(phase >= 200 && phase < 600)
	var target [3]int32
	switch {
	case hx > 0:
		if near {
			target = [3]int32{hx - 1400, 0, hz + 700}
		} else {
			target = [3]int32{hx + 1400, 0, hz - 700}
		}
	case hx == 0:
		x := hx - 1400
		if near {
			x = hx + 1400
		}
		target = [3]int32{x, 0, hz}
	case near:
		target = [3]int32{hx + 1400, 0, hz + 700}
	default:
		target = [3]int32{hx - 1400, 0, hz - 700}
	}
	a.PtC4SetTarget(this, target)
	first := PTBoolInt32(a.VM.PTR(this, 112) == 0)
	a.VM.PTF10005310(this, 1, 0, first)
	a.VM.PTF10005100(this, 7.0)
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	if a.VM.PTR(this, 112) >= 200 {
		a.VM.PTSR(this, 20, 0)
	}
}

// PtC4F1000B710 is sub_1000B710 (state 3): play the warm-up pattern table.
func (a *ptC4Actor) PtC4F1000B710(this uint32) {
	const table uint32 = 0x1002_2FB8
	a.VM.PTPrefixTable(table, 0x1001_EC80, 0x1001_ECA4)
	pattern := a.VM.PTTableStep(this, table, 0x1001_EC5C)
	a.VM.PTF10005090(this, pattern, 100)
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	if a.VM.PTTableTotal(table, 0x1001_ECA4) <= a.VM.PTR(this, 112) {
		a.VM.PTVcall(this, 16, 0, 0)
	}
}

// PtC4F1000B790 is sub_1000B790 (state 12): running to the ball.
func (a *ptC4Actor) PtC4F1000B790(this uint32) {
	first := PTBoolInt32(a.VM.PTR(this, 112) == 0)
	a.VM.PTF10005310(this, 0, 0, first)
	a.VM.PTF10005100(this, 15.0)
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	a.VM.PTSR(this, 20, 0)
}

// PtC4F1000B7D0 is sub_1000B7D0 (state 13): back home.
func (a *ptC4Actor) PtC4F1000B7D0(this uint32) {
	home := [3]int32{a.VM.PTR(this, 28), a.VM.PTR(this, 32), a.VM.PTR(this, 36)}
	a.PtC4SetTarget(this, home)
	first := PTBoolInt32(a.VM.PTR(this, 112) == 0)
	a.VM.PTF10005310(this, 0, 0, first)
	a.VM.PTF10005100(this, 15.0)
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	if a.PtC4AtTarget(this) {
		a.VM.PTVcall(this, 16, 0, 0)
	}
}

// PtC4F1000B850 is sub_1000B850 (state 4): a low catch.
func (a *ptC4Actor) PtC4F1000B850(this uint32) {
	a.PtC4CameraBeforeCatch(this)
	t, at := a.VM.PTR(this, 112), a.VM.PTR(this, 120)
	if t < at {
		if a.PtC4AtTarget(this) {
			a.VM.PTF10005090(this, 45, 100)
		} else {
			first := PTBoolInt32(t == 0)
			a.VM.PTF10005310(this, 0, 0, first)
			a.VM.PTF10005100(this, 15.0)
		}
	}
	if a.VM.PTR(this, 112) == a.VM.PTR(this, 120) {
		a.VM.PTF10005480(this)
		a.VM.PTF10014040(15, 255)
		a.VM.PTF10014080(40)
	}
	if a.VM.PTR(this, 120) <= a.VM.PTR(this, 112) {
		a.VM.PTF10005090(this, 44, 100)
	}
	a.PtC4AdvanceOr(this, 24, 10)
}

// PtC4CameraBeforeCatch points the camera at the fielder 50 frames before
// the catch, so the cut-in is already framed when it starts.
func (a *ptC4Actor) PtC4CameraBeforeCatch(this uint32) {
	if a.VM.PTR(this, 112) == a.VM.PTR(this, 120)-50 {
		number := a.VM.PTW(this, 312)
		a.VM.PTF10004400(number+10, 50, false)
	}
}

// PtC4AdvanceOr advances the frame counter, or enters `next` `after` frames
// past the catch.
func (a *ptC4Actor) PtC4AdvanceOr(this uint32, after, next int32) {
	t := a.VM.PTR(this, 112)
	if t == a.VM.PTR(this, 120)+after {
		a.VM.PTVcall(this, 20, next, 0)
	} else {
		a.VM.PTSR(this, 112, t+1)
	}
}

// PtC4F1000B940 is sub_1000B940 (state 6).
func (a *ptC4Actor) PtC4F1000B940(this uint32) {
	a.VM.PTSR(this, 80, 45)
	a.VM.PTSR(this, 84, 100)
	a.VM.PTSR(this, 88, 1)
	a.VM.PTSR(this, 20, 0)
}

// PtC4F1000B970 is sub_1000B970 (state 5): a high catch, which may be
// dropped: one frame before the catch, a random roll against the actor's
// skill (intF[932]) can send it to state 11 instead.
func (a *ptC4Actor) PtC4F1000B970(this uint32) {
	a.PtC4CameraBeforeCatch(this)
	t, at := a.VM.PTR(this, 112), a.VM.PTR(this, 120)
	if t >= at {
		a.VM.PTF10005090(this, 46, 100)
	} else if a.PtC4AtTarget(this) {
		a.VM.PTF10005090(this, 47, 100)
	} else {
		first := PTBoolInt32(t == 0)
		a.VM.PTF10005310(this, 0, 0, first)
		a.VM.PTF10005100(this, 15.0)
	}
	if a.VM.PTR(this, 112) == a.VM.PTR(this, 120)-1 {
		chance := 25 - a.VM.PTG(this, 3728)/2
		if a.VM.PTRand()%100 < chance {
			a.VM.PTVcall(this, 20, 11, 0)
			return
		}
	}
	if a.VM.PTR(this, 112) == a.VM.PTR(this, 120) {
		a.VM.PTF10005480(this)
		a.VM.PTF10014040(15, 255)
		a.VM.PTF10014080(41)
	}
	a.PtC4AdvanceOr(this, 24, 10)
}

// PtC4F1000BAA0 is sub_1000BAA0 (state 7).
func (a *ptC4Actor) PtC4F1000BAA0(this uint32) {
	a.VM.PTF10005090(this, 47, 100)
	a.VM.PTSR(this, 20, 0)
}

// PtC4F1000BAC0 is sub_1000BAC0 (state 9): the dive.
func (a *ptC4Actor) PtC4F1000BAC0(this uint32) {
	a.VM.PTPrefixTable(0x1002_2FDC, 0x1001_ECBC, 0x1001_ECD0)
	a.PtC4Dive(this, [3]uint32{0x1001_ECAC, 0x1001_ECB0, 0x1001_ECB4}, 42)
}

// PtC4Dive is shared by sub_1000BAC0 and sub_1000D0D0: slides from the start
// to the target, arriving at record[120], with three pattern phases and a
// dust cloud 10 frames before the end.
func (a *ptC4Actor) PtC4Dive(this uint32, patterns [3]uint32, line int32) {
	a.PtC4CameraBeforeCatch(this)
	dx := a.VM.PTR(this, 68) - a.VM.PTR(this, 56)
	dz := a.VM.PTR(this, 76) - a.VM.PTR(this, 64)
	facing := PTDirection8(float64(dx), float64(dz), a.VM.PTR(this, 52))
	a.VM.PTSR(this, 52, facing)
	sx, sy, sz := a.VM.PTR(this, 56), a.VM.PTR(this, 60), a.VM.PTR(this, 64)
	v3 := a.VM.PTR(this, 68) - sx
	v4 := a.VM.PTR(this, 72) - sy
	v5 := a.VM.PTR(this, 76) - sz
	at := a.VM.PTR(this, 120)
	span := at
	if at <= 1 {
		span = 1
	}
	t := a.VM.PTR(this, 112)
	slide := func() {
		a.VM.PTSR(this, 40, t*v3/span+sx)
		a.VM.PTSR(this, 44, t*v4/span+sy)
		a.VM.PTSR(this, 48, sz+t*v5/span)
		a.VM.PTSR(this, 44, 0)
	}
	patternOf := func(base uint32) int32 { return a.VM.PTI(base) + 4*a.VM.PTR(this, 52) }
	if t >= at-10 {
		if t >= at {
			if t >= at+15 {
				if t >= at+22 {
					a.VM.PTVcall(this, 20, 10, 0)
					return
				}
				a.VM.PTF10005090(this, patternOf(patterns[2]), 100)
			} else {
				slide()
				a.VM.PTF10005090(this, patternOf(patterns[1]), 100)
			}
		} else {
			slide()
			a.VM.PTF10005090(this, patternOf(patterns[0]), 100)
		}
	} else {
		if t == 0 {
			a.VM.PTF10005310(this, 0, 0, 1)
		}
		slide()
	}
	if a.VM.PTR(this, 112) == a.VM.PTR(this, 120)-10 {
		a.VM.PTF10014040(24, 255)
		a.VM.PTF10014080(line)
		a.VM.PTF100055B0(this)
	}
	if a.VM.PTR(this, 112) == a.VM.PTR(this, 120) {
		a.VM.PTF10005480(this)
	}
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
}

// PtC4F1000BD60 is sub_1000BD60 (state 8): the jumping catch.
func (a *ptC4Actor) PtC4F1000BD60(this uint32) {
	a.VM.PTPrefixTable(0x1002_2FF0, 0x1001_ECE4, 0x1001_ECF4)
	a.PtC4JumpCatch(this, [4]uint32{0x1001_ECD4, 0x1001_ECD8, 0x1001_ECDC, 0x1001_ECE0}, 43)
}

// PtC4JumpCatch is shared by sub_1000BD60 and the other jumping catches:
// four pattern phases (approach, rise, fall, land), with the jump arc
// computed from the target height.
func (a *ptC4Actor) PtC4JumpCatch(this uint32, patterns [4]uint32, line int32) {
	a.VM.PTSR(this, 84, 100)
	a.PtC4CameraBeforeCatch(this)
	at := a.VM.PTR(this, 120)
	t := a.VM.PTR(this, 112)
	arrived := a.VM.PTR(this, 40) == a.VM.PTR(this, 68) && a.VM.PTR(this, 48) == a.VM.PTR(this, 76)
	if t >= at-34 || arrived {
		jump := func() {
			a.PtC4GoToTarget(this)
			h := PTArc(a.VM.PTR(this, 112), at-24, at, a.VM.PTR(this, 72)-400)
			a.VM.PTSR(this, 44, PTMaxInt32(h, 0))
		}
		var pattern int32
		if t >= at-24 {
			if t >= at {
				if t >= at+23 {
					a.PtC4GoToTarget(this)
					a.VM.PTSR(this, 44, 0)
					if t >= at+35 {
						a.VM.PTVcall(this, 20, 10, 0)
						return
					}
					pattern = a.VM.PTI(patterns[3])
				} else {
					jump()
					pattern = a.VM.PTI(patterns[2])
				}
			} else {
				jump()
				pattern = a.VM.PTI(patterns[1])
			}
		} else {
			a.PtC4GoToTarget(this)
			a.VM.PTSR(this, 44, 0)
			pattern = a.VM.PTI(patterns[0])
		}
		a.VM.PTSR(this, 80, pattern)
		a.VM.PTSR(this, 88, 1)
	} else {
		if t == 0 {
			a.VM.PTF10005310(this, 0, 0, 1)
		}
		a.VM.PTF10005100(this, 15.0)
	}
	if a.VM.PTR(this, 112) == at-24 {
		a.VM.PTF10014040(23, 255)
	}
	if a.VM.PTR(this, 112) == at {
		a.VM.PTF10005480(this)
		a.VM.PTF10014040(15, 255)
		a.VM.PTF10014080(line)
	}
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
}

// PtC4F1000BFD0 is sub_1000BFD0 (state 11): the ball pops out of the glove.
func (a *ptC4Actor) PtC4F1000BFD0(this uint32) {
	const table uint32 = 0x1002_3000
	a.VM.PTPrefixTable(table, 0x1001_ED30, 0x1001_ED68)
	pattern := a.VM.PTTableSeek(this, table, 0x1001_ECF8, 0x1001_ED68)
	a.VM.PTF10005090(this, pattern, 100)
	if a.VM.PTR(this, 112) == 0 {
		a.PtC4FDropBall(this)
	}
	if a.VM.PTR(this, 112) == 120 {
		a.VM.PTF10014080(44)
	}
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	if a.VM.PTR(this, 112) == a.VM.PTTableTotal(table, 0x1001_ED68) {
		a.VM.PTF10005590(this, 30)
	}
}

// PtC4FDropBall is the error: the ball bounces back off the glove, keeping
// its position but reversing its velocity (at a tenth of its speed).
func (a *ptC4Actor) PtC4FDropBall(this uint32) {
	ball := a.VM.PTP(this + 16)
	a.VM.PTSI(ball+120, 1)
	v := func(n uint32) int32 { return a.VM.PTI(ball + 4*n) }
	x, y, z := v(6), v(7), v(8)
	dx, dy, dz := -v(12), -v(13), -v(14)
	speed := PTFtol(float64(v(15)) * 0.1)
	a.VM.PTF10002BD0(x, y, z, dx, dy, dz, speed, 0)
	a.VM.PTF10014040(15, 255)
}

// PtC4F1000C120 is sub_1000C120 (state 10): the throw, then home. The throw
// animation's pattern comes from a per-step table; index record[108] walks it
// and at its end the actor idles and goes home.
func (a *ptC4Actor) PtC4F1000C120(this uint32) {
	const table uint32 = 0x1002_3038
	a.VM.PTPrefixTable(table, 0x1001_ED7C, 0x1001_ED8C)
	pattern := a.VM.PTI(0x1001_ED6C + 4*uint32(a.VM.PTR(this, 108)))
	a.VM.PTF10005090(this, pattern, 100)
	if a.VM.PTR(this, 112) == 23 {
		x, y, z := a.VM.PTR(this, 40), a.VM.PTR(this, 44)+400, a.VM.PTR(this, 48)
		a.VM.PTThrowAtTarget(x, y, z, 500, 300)
		a.VM.PTF10014040(6, 255)
	}
	a.VM.PTSR(this, 112, a.VM.PTR(this, 112)+1)
	index := a.VM.PTR(this, 108)
	if a.VM.PTI(table+4*uint32(index)) <= a.VM.PTR(this, 112) {
		a.VM.PTSR(this, 108, index+1)
		if a.VM.PTI(0x1001_ED8C) <= a.VM.PTR(this, 108) {
			a.VM.PTVcall(this, 16, 0, 0)
			a.VM.PTVcall(this, 20, 13, 0)
		}
	}
}

// ---- shared helpers ------------------------------------------------------
//
// These are defined in other class files of the Rust port (class1.rs and
// class2.rs). They are repeated here under the ptC4 prefix because each actor
// class file is a separate porting unit and must not depend on which other
// class files exist in the package.

// PtC4SetTarget writes the actor's target position (record words 17..=19).
func (a *ptC4Actor) PtC4SetTarget(this uint32, target [3]int32) {
	a.VM.PTSR(this, 68, target[0])
	a.VM.PTSR(this, 72, target[1])
	a.VM.PTSR(this, 76, target[2])
}

// PtC4AtTarget reports whether the actor has reached its target.
func (a *ptC4Actor) PtC4AtTarget(this uint32) bool {
	return a.VM.PTR(this, 40) == a.VM.PTR(this, 68) &&
		a.VM.PTR(this, 44) == a.VM.PTR(this, 72) &&
		a.VM.PTR(this, 48) == a.VM.PTR(this, 76)
}

// PtC4GoToTarget snaps the actor onto its target.
func (a *ptC4Actor) PtC4GoToTarget(this uint32) {
	a.VM.PTSR(this, 40, a.VM.PTR(this, 68))
	a.VM.PTSR(this, 44, a.VM.PTR(this, 72))
	a.VM.PTSR(this, 48, a.VM.PTR(this, 76))
}

// PtC4ChaseLanding targets the nearest point of the ball's predicted path,
// or where it lands if that is nearer home.
func (a *ptC4Actor) PtC4ChaseLanding(this uint32) {
	foot := PTSegmentFoot(
		float64(a.VM.PTI(PTBall)),
		float64(a.VM.PTI(PTBall+8)),
		float64(a.VM.PTI(0x1002_29B4)),
		float64(a.VM.PTI(0x1002_29BC)),
		float64(a.VM.PTR(this, 40)),
		float64(a.VM.PTR(this, 48)),
	)
	ball := a.VM.PTP(this + 16)
	if float64(a.VM.PTI(ball+100)) <= foot.Y {
		a.VM.PTSR(this, 68, PTFtol(foot.X))
		a.VM.PTSR(this, 72, 0)
		a.VM.PTSR(this, 76, PTFtol(foot.Y))
	} else {
		a.VM.PTSR(this, 68, a.VM.PTI(ball+92))
		a.VM.PTSR(this, 72, 0)
		a.VM.PTSR(this, 76, a.VM.PTI(ball+100))
	}
}
