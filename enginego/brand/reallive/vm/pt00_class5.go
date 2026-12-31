// pt00_class5.go ports class 5 of the RealLive PT00 actors
// (crates/reallive/src/pt00/actors/class5.rs, vtable 0x1001C1AC): a fielder
// that runs for the ball, relays it and walks back home.
//
// The Rust port implements every entry point on Pt00 itself; the Go port keeps
// that shape with methods on *PTVM, and ptC5Actor is the vtable slot set that
// binds the class-5 slots (6 PTBallIncoming, 7 PTRun, 8 PTAnimate) to them.
package vm

// ptC5Actor is class 5. It only overrides the three slots class5.rs defines;
// everything else (reset, update, idle, state changes) is PTBase.
type ptC5Actor struct {
	PTBase
}

var _ PTActor = (*ptC5Actor)(nil)

// ptC5NewActor builds a class-5 actor on a VM.
func ptC5NewActor(vm *PTVM, index int32, addr uint32) PTActor {
	return &ptC5Actor{PTBase: PTBase{VM: vm, Index: index, Addr: addr}}
}

// ptC5ActorKinds is the class-5 entry of the vtable-to-constructor table.
// pt00.go's PTConstruct builds actors from a vtable list; keeping the entry
// here lets this class own its kind without editing PTConstruct.
var ptC5ActorKinds = map[uint32]func(*PTVM, int32, uint32) PTActor{}

func init() {
	ptC5ActorKinds[0x1001_C1AC] = ptC5NewActor
}

// PTBallIncoming is slot 6 (sub_1000C2B0).
func (a *ptC5Actor) PTBallIncoming() { a.VM.PtC5F1000C2B0(a.Addr) }

// PTRun is slot 7 (sub_1000C300).
func (a *ptC5Actor) PTRun() { a.VM.PtC5F1000C300(a.Addr) }

// PTAnimate is slot 8 (sub_1000C490).
func (a *ptC5Actor) PTAnimate() { a.VM.PtC5F1000C490(a.Addr) }

// PtC5F1000C2B0 is sub_1000C2B0 (slot 6): if the ball is coming this way and
// cannot be taken in the next frames, drop the incoming-ball flag so the
// fielder stops reacting to it.
func (vm *PTVM) PtC5F1000C2B0(this uint32) {
	mode := vm.PTR(this, 12)
	if (mode == 9 || mode == 10 || vm.PTF10005500(this)) && !vm.PtC5F1000C380(this) {
		vm.PTSR(this, 24, 0)
	}
}

// PtC5F1000C300 is sub_1000C300 (slot 7): choose the next state from the
// actor's mode.
func (vm *PTVM) PtC5F1000C300(this uint32) {
	switch vm.PTR(this, 12) {
	case 9:
		vm.PTVcall(this, 20, 5, 0)
	case 10:
		vm.PTVcall(this, 20, 6, 0)
	default:
		if vm.PTF10005500(this) {
			if vm.PtC5AtHome(this) {
				// At the fielding position, only re-enter idle when not
				// already running something.
				if vm.PTR(this, 16) != 2 {
					vm.PTVcall(this, 20, 1, 0)
				}
			} else {
				// Away from home, walk back.
				vm.PTVcall(this, 20, 9, 0)
			}
		}
	}
}

// PtC5F1000C380 is sub_1000C380: take a throw arriving at predicted frames
// 35-38. The ball must be moving, pass close to the fielder in the ground
// plane, and be low enough to reach.
func (vm *PTVM) PtC5F1000C380(this uint32) bool {
	if vm.PTI(PTBall) == 0 && vm.PTI(PTBall+4) == 0 && vm.PTI(PTBall+8) == 0 {
		return false
	}
	// The predicted path is a segment; the fielder reaches it when the foot
	// of the perpendicular is close enough horizontally and vertically.
	d := PTSegmentFoot(
		float64(vm.PTI(0x1002_26B4)),
		float64(vm.PTI(0x1002_26BC)),
		float64(vm.PTI(0x1002_26D8)),
		float64(vm.PTI(0x1002_26E0)),
		float64(vm.PTR(this, 40)),
		float64(vm.PTR(this, 48)),
	).Distance
	if d >= 160.0 || float64(vm.PTI(0x1002_26DC)-vm.PTR(this, 44)) >= 600.0 {
		return false
	}
	vm.PTVcall(this, 20, 7, 0)
	vm.PTF10005460(this)
	number := vm.PTW(this, 312)
	vm.PTF10004400(number+10, 50, false)
	// 5 is the "ball caught" state for the fielding logic.
	vm.PTSG(this, 3232, 5)
	return true
}

// PtC5F1000CA80 is sub_1000CA80: relays the ball back the way it came.
func (vm *PTVM) PtC5F1000CA80(this uint32) {
	ball := vm.PTP(this + 16)
	v := func(n uint32) int32 { return vm.PTI(ball + 4*n) }
	x, y, z := v(6), v(7), v(8)
	// The ball's velocity is negated: a relay is a throw back along the
	// incoming direction.
	dx, dy, dz := -v(12), -v(13), -v(14)
	vm.PTF10002BD0(x, y, z, dx, dy, dz, 100, 300)
	vm.PTF10004400(1, 50, false)
}

// PtC5WalkField is walking with sub_100051C0 at step: the first call starts
// the animation, later ones continue it.
func (vm *PTVM) PtC5WalkField(this uint32, set int32, step float64) {
	first := PTBoolInt32(vm.PTR(this, 112) == 0)
	vm.PTF100051C0(this, set, 0, first)
	vm.PTF10005100(this, step)
}

// PtC5F1000C490 is sub_1000C490 (slot 8): the per-state animation of class 5.
func (vm *PTVM) PtC5F1000C490(this uint32) {
	switch vm.PTR(this, 16) {
	case 1:
		vm.PTF10005090(this, 1, -100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 2:
		// Six scene sets of (count_at, patterns, source, table).
		sets := [6][4]uint32{
			{0x1001_EDA0, 0x1001_ED90, 0x1001_ED98, 0x1002_306C},
			{0x1001_EDB4, 0x1001_EDA4, 0x1001_EDAC, 0x1002_3074},
			{0x1001_EE00, 0x1001_EDB8, 0x1001_EDDC, 0x1002_307C},
			{0x1001_EE14, 0x1001_EE04, 0x1001_EE0C, 0x1002_30A0},
			{0x1001_EE68, 0x1001_EE18, 0x1001_EE40, 0x1002_30A8},
			{0x1001_EE9C, 0x1001_EE6C, 0x1001_EE84, 0x1002_30D0},
		}
		vm.PtC5SceneSet(this, &sets, false)
	case 3:
		vm.PTF10005090(this, 9, -100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		// A throw is coming: face it unless the receiver is already in the
		// matching state.
		if vm.PTG(this, 3232) == 1 && vm.PTG(this, 4176) != 3 {
			vm.PTVcall(this, 20, 1, 0)
		}
		if vm.PTG(this, 3232) == 3 && vm.PTG(this, 4496) != 9 {
			vm.PTVcall(this, 20, 1, 0)
		}
	case 4:
		vm.PTF10005090(this, 9, -100)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 5:
		if vm.PTR(this, 112) == 0 {
			vm.PTF100050C0(this, 2, 100, 0, false)
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 6:
		// Jogging between two points beyond the base: initialise the two
		// endpoints once (the flag bits remember that they are set).
		if vm.PTB(0x1002_3048)&1 == 0 {
			vm.PTSI(0x1002_3060, 11500)
			vm.PTSI(0x1002_3064, 310)
			vm.PTSI(0x1002_3068, 4000)
			flags := vm.PTB(0x1002_3048) | 1
			vm.PTSB(0x1002_3048, flags)
		}
		if vm.PTB(0x1002_3048)&2 == 0 {
			vm.PTSI(0x1002_3050, 7500)
			vm.PTSI(0x1002_3054, 310)
			vm.PTSI(0x1002_3058, 2000)
			flags := vm.PTB(0x1002_3048) | 2
			vm.PTSB(0x1002_3048, flags)
		}
		far := [3]int32{
			vm.PTI(0x1002_3060),
			vm.PTI(0x1002_3064),
			vm.PTI(0x1002_3068),
		}
		near := [3]int32{
			vm.PTI(0x1002_3050),
			vm.PTI(0x1002_3054),
			vm.PTI(0x1002_3058),
		}
		// One leg of the jog takes span frames, so alternate every span.
		span := PTFtol(PTDistance(
			float64(far[0]),
			float64(far[2]),
			float64(near[0]),
			float64(near[2]),
		) * 0.1333333333333333)
		period := PTMaxInt32(2*span, 1)
		var target [3]int32
		if vm.PTR(this, 124)%period >= period/2 {
			target = near
		} else {
			target = far
		}
		vm.PtC5SetTarget(this, target)
		vm.PtC5WalkField(this, 0, 7.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
	case 7:
		table := uint32(0x1002_30E8)
		vm.PTPrefixTable(table, 0x1001_EEC0, 0x1001_EEE0)
		if vm.PTR(this, 112) == 0 {
			ball := vm.PTP(this + 16)
			// Face the ball from the side it is on.
			mirror := int32(100)
			if vm.PTI(ball+48) > 0 {
				mirror = -100
			}
			vm.PTSR(this, 84, mirror)
		}
		pattern := vm.PTTableSeek(this, table, 0x1001_EEA0, 0x1001_EEE0)
		speed := vm.PTR(this, 84)
		vm.PTF10005090(this, pattern, speed)
		if vm.PTR(this, 112) == 38 {
			// The throw arrives: relay it and put the catcher in position.
			vm.PTF10014040(17, 255)
			vm.PTF10014080(50)
			vm.PtC5F1000CA80(this)
			if vm.PTR(this, 12) == 7 {
				a1 := vm.PTActorAddr(1)
				a3 := vm.PTActorAddr(3)
				vm.PTVcall(a1, 20, 9, 0)
				vm.PTVcall(a3, 20, 3, 0)
			}
		}
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PTR(this, 112) == vm.PTTableTotal(table, 0x1001_EEE0) {
			vm.PTF10005590(this, 30)
		}
	case 8:
		vm.PtC5WalkField(this, 0, 15.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		vm.PTSR(this, 20, 0)
	case 9:
		home := [3]int32{
			vm.PTR(this, 28),
			vm.PTR(this, 32),
			vm.PTR(this, 36),
		}
		vm.PtC5SetTarget(this, home)
		vm.PtC5WalkField(this, 0, 15.0)
		vm.PTSR(this, 112, vm.PTR(this, 112)+1)
		if vm.PtC5AtHome(this) {
			vm.PTVcall(this, 16, 0, 0)
		}
	}
}

// PtC5AtHome is at_home (class1.rs, sub_100074F0's test): the actor stands on
// its home position.
func (vm *PTVM) PtC5AtHome(this uint32) bool {
	return vm.PTR(this, 40) == vm.PTR(this, 28) &&
		vm.PTR(this, 44) == vm.PTR(this, 32) &&
		vm.PTR(this, 48) == vm.PTR(this, 36)
}

// PtC5SetTarget is set_target (class1.rs): points the walk target at p.
func (vm *PTVM) PtC5SetTarget(this uint32, p [3]int32) {
	vm.PTSR(this, 68, p[0])
	vm.PTSR(this, 72, p[1])
	vm.PTSR(this, 76, p[2])
}

// PtC5SceneSet is scene_set (class1.rs): plays the scene animation set
// selected by this[311] from a table of six (count_at, patterns, source,
// table) rows; with mirror, set 0 faces left and set 1 right.
func (vm *PTVM) PtC5SceneSet(this uint32, sets *[6][4]uint32, mirror bool) {
	set := vm.PTW(this, 311)
	if set == 99 || set < 0 || set > 6 {
		return
	}
	// Sets 0 and 1 share the first row.
	index := set
	if index < 1 {
		index = 1
	}
	row := sets[index-1]
	countAt, patterns, source, table := row[0], row[1], row[2], row[3]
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
