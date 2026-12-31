// pt00_class9.go ports actor 9 (vtable 0x1001C140) of pt00.dll:
// crates/reallive/src/pt00/actors/class9.rs.
//
// The Rust port dispatches a virtual call on the function address stored in
// the DLL's vtable. Go has no vtable, so PTVcall dispatches on the PTActor
// interface: ptC9Actor embeds PTBase and overrides the two slots class 9
// owns, slot 7 (PTRun, sub_1000FFC0) and slot 8 (PTAnimate, sub_1000FEE0).
//
// The Rust helpers at_home/at_target/set_target/chase_landing (class1.rs)
// and hold_ball (class2.rs) have no counterpart in the Go pt00.go yet, so
// this file carries local copies under its own prefix rather than reaching
// into another class's file.
package vm

import "math"

// ptC9Glove is the glove offset by facing for actor 9's dives (GLOVE).
var ptC9Glove = [8][2]int32{
	{0, 320},
	{320, 160},
	{520, 0},
	{440, -80},
	{80, -200},
	{-270, -140},
	{-420, -80},
	{-360, 200},
}

// ptC9Vtable is actor 9's vtable in PTConstruct's class table.
const ptC9Vtable uint32 = 0x1001_C140

// ptC9Actor is the Go class for actor 9, the diving fielder.
type ptC9Actor struct {
	PTBase
}

var _ PTActor = (*ptC9Actor)(nil)

// ptC9New builds actor 9 on an object PTConstruct has already allocated.
func ptC9New(vm *PTVM, index int32, object uint32) PTActor {
	return &ptC9Actor{PTBase: PTBase{VM: vm, Index: index, Addr: object}}
}

// ptC9ActorClasses maps a vtable address to the Go class implementing it.
// PTConstruct stores the vtable in every actor object, so a class file can
// add its override here from init() without editing pt00.go's class table.
var ptC9ActorClasses = map[uint32]func(vm *PTVM, index int32, object uint32) PTActor{}

// ptC9Register installs one actor class.
func ptC9Register(vtable uint32, new func(vm *PTVM, index int32, object uint32) PTActor) {
	ptC9ActorClasses[vtable] = new
}

func init() {
	ptC9Register(ptC9Vtable, ptC9New)
}

// PTRun is slot 7: sub_1000FFC0.
func (c *ptC9Actor) PTRun() { c.PtC9F1000ffc0(c.Addr) }

// PTAnimate is slot 8: sub_1000FEE0.
func (c *ptC9Actor) PTAnimate() { c.PtC9F1000fee0(c.Addr) }

// PtC9F1000ffc0 is sub_1000FFC0 (slot 7): decide what the fielder does.
// State 0 picks a random idle when at home, otherwise walks back; state 1
// tries to catch, dive or block, and otherwise chases the landing point.
func (c *ptC9Actor) PtC9F1000ffc0(this uint32) {
	vm := c.VM
	switch vm.PTR(this, 24) {
	case 0:
		if c.PtC9AtHome(this) {
			state := int32(2)
			if vm.PTRand()%2 == 0 {
				state = 1
			}
			vm.PTVcall(this, 20, state, 0)
		} else {
			vm.PTVcall(this, 20, 4, 0)
		}
	case 1:
		if !c.PtC9F10010160(this) && !c.PtC9F10010580(this) && !c.PtC9F10010880(this) {
			c.PtC9ChaseLanding(this)
			vm.PTVcall(this, 20, 3, 0)
		}
	}
}

// PtC9F10010160 is sub_10010160: catch at the ball, or reach to either side
// of it. The predicted path is walked in 36-byte steps; each step widens the
// reach, and only the closest candidate is taken.
func (c *ptC9Actor) PtC9F10010160(this uint32) bool {
	vm := c.VM
	ball := vm.PTP(this + 16)
	sideOf := PTSide(
		float64(vm.PTI(ball+12)),
		float64(vm.PTI(ball+20)),
		float64(vm.PTI(ball+48)),
		float64(vm.PTI(ball+56)),
		float64(vm.PTR(this, 40)),
		float64(vm.PTR(this, 48)),
	)
	found := false
	best := 99999999.0
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	frame := int32(3)
	reach := int32(80)
	for p := uint32(PTBall); p < 0x1002_299C; p += 36 {
		v := func(n uint32) int32 { return vm.PTI(p + 4*n) }
		px := float64(vm.PTR(this, 40))
		py := float64(vm.PTR(this, 48))
		foot := func(dx int32) float64 {
			return PTSegmentFoot(
				float64(v(0)+dx),
				float64(v(2)),
				float64(v(9)+dx),
				float64(v(11)),
				px, py,
			).Distance
		}
		reachF := float64(reach)
		d := foot(0)
		height := float64(v(10) - vm.PTR(this, 44))
		take := func(state, dx int32, d float64) {
			best = d
			vm.PTVcall(this, 20, state, 0)
			c.PtC9SetTarget(this, [3]int32{v(9) + dx, 0, v(11)})
			vm.PTSR(this, 120, frame)
			vm.PTF10005460(this)
			found = true
		}
		if d >= reachF || height >= 300.0 {
			if d < reachF && height < 600.0 && d < best {
				take(6, 0, d)
			}
		} else if d < best {
			take(5, 0, d)
		}
		low := float64(v(10)-vm.PTR(this, 44)) < 150.0
		d = foot(-230)
		if sideOf == -1 && d < reachF && low && d < best {
			take(7, -230, d)
		}
		d = foot(230)
		if sideOf == 1 && d < reachF && low && d < best {
			take(8, 230, d)
		}
	}
	return found
}

// PtC9F10010580 is sub_10010580: dive for a ground ball. The glove offset
// follows the facing, and the dive only goes for a point in front of the
// actor (the dot product with the ball's direction).
func (c *ptC9Actor) PtC9F10010580(this uint32) bool {
	vm := c.VM
	found := false
	best := 99999999.0
	frame := int32(3)
	reach := int32(120)
	var ox, oz int32
	p := uint32(PTBall)
	for {
		v := func(n uint32) int32 { return vm.PTI(p + 4*n) }
		facing := PTDirection8(
			float64(v(9)-vm.PTR(this, 40)),
			float64(v(11)-vm.PTR(this, 48)),
			vm.PTR(this, 52),
		)
		vm.PTSR(this, 52, facing)
		if facing >= 0 && facing < int32(len(ptC9Glove)) {
			ox, oz = ptC9Glove[facing][0], ptC9Glove[facing][1]
		}
		foot := PTSegmentFoot(
			float64(v(0)-ox),
			float64(v(2)-oz),
			float64(v(9)-ox),
			float64(v(11)-oz),
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
		)
		ball := vm.PTP(this + 16)
		if float64(reach) > foot.Distance &&
			float64(v(10)-vm.PTR(this, 44)) < 100.0 &&
			vm.PTI(ball+60) > 100 &&
			vm.PTF10004310(v(9), v(11), nil) == 0 &&
			foot.Distance < best &&
			(foot.Y-float64(vm.PTR(this, 48)))*float64(vm.PTI(ball+56))+
				(foot.X-float64(vm.PTR(this, 40)))*float64(vm.PTI(ball+48)) >= 0.0 {
			best = foot.Distance
			vm.PTVcall(this, 20, 9, 0)
			vm.PTSR(this, 56, vm.PTR(this, 40))
			vm.PTSR(this, 60, vm.PTR(this, 44))
			vm.PTSR(this, 64, vm.PTR(this, 48))
			c.PtC9SetTarget(this, [3]int32{v(9) - ox, v(10), v(11) - oz})
			vm.PTSR(this, 120, frame)
			vm.PTF10005460(this)
			found = true
		}
		frame += 3
		reach += 90
		p += 36
		if p >= 0x1002_299C {
			break
		}
	}
	return found
}

// PtC9F10010880 is sub_10010880: a long flying dive towards the ball. The
// reach grows with every prediction step; the dive target is the glove
// point pushed by the reach along the path direction.
func (c *ptC9Actor) PtC9F10010880(this uint32) bool {
	vm := c.VM
	found := false
	best := 99999999.0
	frame := int32(3)
	length := int32(120)
	var ox, oz int32
	v2 := uint32(PTBall) + 44
	for {
		at := func(n int32) int32 { return vm.PTI(uint32(int32(v2) + 4*n)) }
		facing := PTDirection8(
			float64(at(-2)-vm.PTR(this, 40)),
			float64(at(0)-vm.PTR(this, 48)),
			vm.PTR(this, 52),
		)
		vm.PTSR(this, 52, facing)
		if facing >= 0 && facing < int32(len(ptC9Glove)) {
			ox, oz = ptC9Glove[facing][0], ptC9Glove[facing][1]
		}
		foot := PTSegmentFoot(
			float64(at(-11)-ox),
			float64(at(-9)-oz),
			float64(at(-2)-ox),
			float64(at(0)-oz),
			float64(vm.PTR(this, 40)),
			float64(vm.PTR(this, 48)),
		)
		ball := vm.PTP(this + 16)
		if float64(length+270) > foot.Distance &&
			float64(at(-1)-vm.PTR(this, 44)) < 100.0 &&
			vm.PTI(ball+60) > 100 &&
			vm.PTF10004310(at(-2), at(0), nil) == 0 &&
			foot.Distance < best &&
			(foot.Y-float64(vm.PTR(this, 48)))*float64(vm.PTI(ball+56))+
				(foot.X-float64(vm.PTR(this, 40)))*float64(vm.PTI(ball+48)) >= 0.0 {
			best = foot.Distance
			vm.PTVcall(this, 20, 10, 0)
			vm.PTSR(this, 56, vm.PTR(this, 40))
			vm.PTSR(this, 60, vm.PTR(this, 44))
			vm.PTSR(this, 64, vm.PTR(this, 48))
			vm.PTSR(this, 120, frame-3)
			dx, dz := foot.Dx, foot.Dy
			PTNormalize(&dx, &dz)
			reach := float64(length)
			c.PtC9SetTarget(this, [3]int32{
				PTFtol(reach*dx) + vm.PTR(this, 40),
				vm.PTR(this, 44),
				PTFtol(reach*dz) + vm.PTR(this, 48),
			})
			found = true
		}
		v2 += 36
		frame += 3
		length += 90
		if length >= 3030 {
			break
		}
	}
	return found
}

// PtC9F1000fee0 is sub_1000FEE0 (slot 8): per-state animation and motion.
// After the state runs, record[136] is set from the current pattern so the
// drawing code knows which sprite layer the actor shows.
func (c *ptC9Actor) PtC9F1000fee0(this uint32) {
	vm := c.VM
	switch vm.PTR(this, 16) {
	case 1:
		if vm.PTR(this, 112) == 0 {
			wait := vm.PTRand() % 200
			vm.PTSR(this, 112, vm.PTR(this, 112)+wait)
		}
		vm.PTF10005090(this, 0, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) >= 300 {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 2:
		table := uint32(0x1002_32F0)
		vm.PTPrefixTable(table, 0x1001_F398, 0x1001_F3BC)
		pattern := vm.PTTableSeek(this, table, 0x1001_F374, 0x1001_F3BC)
		vm.PTF10005090(this, pattern, 100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_F3BC) {
			vm.PTVcall(this, 16, 0, 0)
		}
	case 3:
		c.PtC9WalkQuick(this)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 4:
		home := [3]int32{vm.PTR(this, 28), vm.PTR(this, 32), vm.PTR(this, 36)}
		c.PtC9SetTarget(this, home)
		c.PtC9WalkQuick(this)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if c.PtC9AtTarget(this) {
			vm.PTVcall(this, 20, 2, 0)
		}
	case 5:
		c.PtC9CatchFrames(this, [3]int32{68, 68, 69})
	case 6:
		c.PtC9CatchFrames(this, [3]int32{70, 70, 71})
	case 7:
		c.PtC9CatchFrames(this, [3]int32{74, 75, 73})
	case 8:
		c.PtC9CatchFrames(this, [3]int32{82, 83, 81})
	case 9:
		c.PtC9F10011210(this)
	case 10:
		c.PtC9F10011700(this)
	case 11:
		c.PtC9F100110c0(this)
	}
	vm.PTSR(this, 136, 0)
	pattern := vm.PTR(this, 80)
	n := int32(0)
	for top := int32(87); top < 119; top += 4 {
		if top-2 <= pattern && pattern <= top {
			vm.PTSR(this, 136, n+1)
		}
		n++
	}
}

// PtC9WalkQuick is walk_quick: walk animation at 20 units per frame.
func (c *ptC9Actor) PtC9WalkQuick(this uint32) {
	vm := c.VM
	first := int32(0)
	if vm.PTR(this, 112) == 0 {
		first = 1
	}
	vm.PTF10005310(this, 0, 0, first)
	vm.PTF10005100(this, 20.0)
}

// PtC9CatchFrames is catch_frames (states 5-8): run to the target and catch
// at record[120]. patterns are (caught, settled 24 frames later, waiting).
func (c *ptC9Actor) PtC9CatchFrames(this uint32, patterns [3]int32) {
	vm := c.VM
	t := vm.PTR(this, 112)
	at := vm.PTR(this, 120)
	if t >= at {
		pattern := patterns[0]
		if t >= at+24 {
			pattern = patterns[1]
		}
		vm.PTF10005090(this, pattern, 100)
	} else if c.PtC9AtTarget(this) {
		vm.PTF10005090(this, patterns[2], 100)
	} else {
		c.PtC9WalkQuick(this)
	}
	if vm.PTR(this, 112) == vm.PTR(this, 120) {
		c.PtC9HoldBall(this)
		vm.PTF10014040(15, 255)
		vm.PTF10014080(90)
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTR(this, 112) == vm.PTR(this, 120)+10 {
		vm.PTVcall(this, 20, 11, 0)
	}
}

// PtC9DiveFlight is dive_flight: move through a dive and return (takeoff,
// catch, landing) frames. patterns are (run-in, rising, sliding, after)
// pattern bases; the facing selects one of four consecutive patterns.
func (c *ptC9Actor) PtC9DiveFlight(this uint32, patterns [4]uint32) (int32, int32, int32) {
	vm := c.VM
	sx, sy, sz := vm.PTR(this, 56), vm.PTR(this, 60), vm.PTR(this, 64)
	tx, ty, tz := vm.PTR(this, 68), vm.PTR(this, 72), vm.PTR(this, 76)
	dx, dy, dz := tx-sx, ty-sy, tz-sz
	capped := ty
	if capped > 300 {
		capped = 300
	}
	at := vm.PTR(this, 120)
	if at < 1 {
		at = 1
	}
	atf := float64(at)
	takeoff := PTFtol(atf - math.Sqrt(float64(ty-capped)*1.666666666666667))
	top := float64(ty)
	land := PTFtol(math.Sqrt(top*1.666666666666667) + atf)
	t := vm.PTR(this, 112)
	facing := vm.PTR(this, 52)
	pattern := func(base uint32) int32 { return vm.PTI(base) + 4*facing }
	height := func(frame int32) int32 {
		h := PTFtol(top - float64(frame-at)*float64(frame-at)*0.6)
		if h < 0 {
			h = 0
		}
		return h
	}
	if t >= takeoff {
		switch {
		case t < at:
			vm.PTSR(this, 40, t*dx/at+sx)
			vm.PTSR(this, 44, sy+t*dy/at)
			vm.PTSR(this, 48, sz+t*dz/at)
			vm.PTSR(this, 44, height(t))
			vm.PTF10005090(this, pattern(patterns[0]), 100)
		case t < land:
			vm.PTSR(this, 40, 5*dx*(t-at)/(2*at)+tx)
			vm.PTSR(this, 44, 5*(t-at)*dy/(2*at)+ty)
			vm.PTSR(this, 48, tz+5*(t-at)*dz/(2*at))
			vm.PTSR(this, 44, height(t))
			vm.PTF10005090(this, pattern(patterns[1]), 100)
		case t < land+15:
			vm.PTSR(this, 40, tx+5*dx*(land-at)/(2*at))
			vm.PTSR(this, 44, 5*(land-at)*dy/(2*at)+ty)
			vm.PTSR(this, 48, tz+5*(land-at)*dz/(2*at))
			k := 225 - (t-land-15)*(t-land-15)
			ddx := k * (vm.PTR(this, 68) - vm.PTR(this, 56)) / at / 15
			ddy := k * (vm.PTR(this, 72) - vm.PTR(this, 60)) / at / 15
			ddz := k * (vm.PTR(this, 76) - vm.PTR(this, 64)) / at / 15
			vm.PTSR(this, 40, vm.PTR(this, 40)+ddx/2)
			vm.PTSR(this, 44, ddy/2+vm.PTR(this, 44))
			vm.PTSR(this, 48, ddz/2+vm.PTR(this, 48))
			vm.PTSR(this, 44, 0)
			vm.PTF10005090(this, pattern(patterns[2]), 100)
		case t < land+19:
			vm.PTF10005090(this, pattern(patterns[3]), 100)
		}
	} else {
		if t == 0 {
			vm.PTF10005310(this, 0, 0, 1)
		}
		vm.PTSR(this, 40, sx+t*dx/at)
		vm.PTSR(this, 44, 0)
		vm.PTSR(this, 48, sz+t*dz/at)
	}
	return takeoff, at, land
}

// PtC9F10011210 is sub_10011210 (state 9): the diving catch.
func (c *ptC9Actor) PtC9F10011210(this uint32) {
	vm := c.VM
	x0, z0 := vm.PTR(this, 40), vm.PTR(this, 48)
	if vm.PTR(this, 112) == vm.PTR(this, 120)-50 {
		number := vm.PTW(this, 312)
		vm.PTF10004400(number+10, 50, false)
	}
	vm.PTPrefixTable(0x1002_3328, 0x1001_F400, 0x1001_F414)
	takeoff, at, land := c.PtC9DiveFlight(this, [4]uint32{0x1001_F3F0, 0x1001_F3F4, 0x1001_F3F8, 0x1001_F3EC})
	t := vm.PTR(this, 112)
	if t == takeoff {
		vm.PTF10014080(91)
	}
	if t == at {
		c.PtC9HoldBall(this)
		vm.PTF10014040(15, 255)
		vm.PTF10014080(91)
	}
	if t == land {
		vm.PTF10014040(24, 255)
		vm.PTF100055B0(this)
	}
	// Keep the dive on the ground: undo the position when it left the field.
	if vm.PTF10004310(vm.PTR(this, 40), vm.PTR(this, 48), nil) > 0 {
		vm.PTSR(this, 40, x0)
		vm.PTSR(this, 48, z0)
	}
	vm.PTSR(this, 112, t+1)
	if t+1 == land+19 {
		vm.PTVcall(this, 20, 11, 0)
	}
}

// PtC9F10011700 is sub_10011700 (state 10): the long dive, which ends the
// play. A ball that went dead also ends it before takeoff.
func (c *ptC9Actor) PtC9F10011700(this uint32) {
	vm := c.VM
	vm.PTSR(this, 24, 2)
	vm.PTPrefixTable(0x1002_333C, 0x1001_F42C, 0x1001_F440)
	takeoff, _, land := c.PtC9DiveFlight(this, [4]uint32{0x1001_F41C, 0x1001_F420, 0x1001_F424, 0x1001_F418})
	t := vm.PTR(this, 112)
	if t == land {
		vm.PTF10014040(24, 255)
		vm.PTF100055B0(this)
	}
	ball := vm.PTP(this + 16)
	if t < takeoff && vm.PTI(ball+120) == 1 {
		vm.PTVcall(this, 16, 0, 0)
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTR(this, 112) == land+19 {
		vm.PTVcall(this, 16, 0, 0)
	}
}

// PtC9RelayBlocked is relay_blocked: actor 8 cannot take a relay, or the
// camera is already busy.
func (c *ptC9Actor) PtC9RelayBlocked(this uint32) bool {
	vm := c.VM
	partner := vm.PTActorAddr(8)
	return vm.PTR(partner, 0) != 1 || vm.PTR(partner, 12) != 0 || vm.PTG(this, 360) != 0
}

// PtC9F100110c0 is sub_100110C0 (state 11): the throw. The target is the
// relay actor 8 when it is available, otherwise the scripted target in
// dword_100229F8/dword_10022A00.
func (c *ptC9Actor) PtC9F100110c0(this uint32) {
	vm := c.VM
	table := uint32(0x1002_3314)
	vm.PTPrefixTable(table, 0x1001_F3D4, 0x1001_F3E8)
	var tx, tz int32
	if c.PtC9RelayBlocked(this) {
		tx, tz = vm.PTI(0x1002_29F8), vm.PTI(0x1002_2A00)
	} else {
		partner := vm.PTActorAddr(8)
		tx, tz = vm.PTR(partner, 40), vm.PTR(partner, 48)
	}
	facing := PTDirection8(
		float64(tx-vm.PTR(this, 40)),
		float64(tz-vm.PTR(this, 48)),
		vm.PTR(this, 52),
	)
	vm.PTSR(this, 52, facing)
	vm.PTTableSeek(this, table, 0x1001_F3C0, 0x1001_F3E8)
	pattern := vm.PTI(0x1001_F3C0+4*uint32(vm.PTR(this, 108))) + 4*vm.PTR(this, 52)
	vm.PTF10005090(this, pattern, 100)
	if vm.PTR(this, 112) == 24 {
		c.PtC9F10011ba0(this)
	}
	vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_F3E8) {
		vm.PTVcall(this, 16, 0, 0)
	}
}

// PtC9F10011ba0 is sub_10011BA0: throw to the target, or relay to actor 8
// and hand the ball over to it.
func (c *ptC9Actor) PtC9F10011ba0(this uint32) {
	vm := c.VM
	x, y, z := vm.PTR(this, 40), vm.PTR(this, 44)+200, vm.PTR(this, 48)
	if c.PtC9RelayBlocked(this) {
		vm.PTThrowAtTarget(x, y, z, 500, 300)
		return
	}
	partner := vm.PTActorAddr(8)
	px, pz := vm.PTR(partner, 40), vm.PTR(partner, 48)
	time := (PTDistance(float64(x), float64(z), float64(px), float64(pz)) - 240.0) * 0.00625
	dx, dz := px-x, pz-z
	length := math.Sqrt(float64(dx*dx + dz*dz))
	var ux, uy, uz int32
	if length != 0.0 {
		ux = PTFtol(float64(dx) * 1000.0 / length)
		uy = PTFtol(0.0 / length)
		uz = PTFtol(float64(dz) * 1000.0 / length)
	}
	vm.PTF10002BD0(x, y, z, ux, uy, uz, 1600, PTFtol(time*6.0))
	vm.PTF10004400(1, 50, false)
	vm.PTVcall(partner, 20, 9, 0)
	vm.PTF10005460(partner)
	vm.PTSR(partner, 120, PTFtol(time))
}

// ---- helpers ported from the other class files ---------------------------

// PtC9AtHome is at_home (class1.rs): the actor stands at its home spot.
func (c *ptC9Actor) PtC9AtHome(this uint32) bool {
	vm := c.VM
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}

// PtC9AtTarget is at_target (class1.rs): the actor reached its target.
func (c *ptC9Actor) PtC9AtTarget(this uint32) bool {
	vm := c.VM
	return vm.PTR(this, 40) == vm.PTR(this, 68) &&
		vm.PTR(this, 44) == vm.PTR(this, 72) &&
		vm.PTR(this, 48) == vm.PTR(this, 76)
}

// PtC9SetTarget is set_target (class1.rs): record[68..=76] is the target.
func (c *ptC9Actor) PtC9SetTarget(this uint32, p [3]int32) {
	vm := c.VM
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtC9ChaseLanding is chase_landing (class1.rs): target the nearest point of
// the ball's predicted path, or where it lands if that is nearer home.
func (c *ptC9Actor) PtC9ChaseLanding(this uint32) {
	vm := c.VM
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

// PtC9HoldBall is hold_ball (class2.rs): takes the ball out of play.
func (c *ptC9Actor) PtC9HoldBall(this uint32) {
	vm := c.VM
	ball := vm.PTP(this + 16)
	vm.PTSI(ball, 0)
	vm.PTSI(ball+60, 0)
}
