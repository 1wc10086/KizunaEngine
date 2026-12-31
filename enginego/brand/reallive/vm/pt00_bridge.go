// pt00_bridge.go connects the PT00 actor system (pt00.go and the
// pt00_class*.go files) to the RealLive machine and its graphics object tree.
//
// The Rust reference (siglus_rs crates/reallive/src/pt00) keeps the actors as
// C++ objects that the DLL itself draws with GDI. This port has no GDI: an
// actor's drawing is described as gfx.DrawOp, and pictures live in the gfx
// object tree. The bridge is the seam between the two worlds:
//
//   - spawn: actor slots start as plain PTBase (PTConstruct); the bridge
//     replaces each one with the class implementation registered by the
//     pt00_class*.go files, matching the DLL vtable stored in the actor object;
//   - step: one frame advances every actor through vtable slot 3 (PTUpdate,
//     which itself runs the class's run/animate slots) and every scripted
//     special through PTRun;
//   - route: actor n is foreground object n. The actor record's pattern and
//     projected position are written into that gfx object, so the ordinary gfx
//     draw list (DrawObjects) renders them as DrawOps.
//
// Machine and PTVM have no fields pointing at each other (machine.go and
// pt00.go are shared with other ports), so the connections live in side tables
// keyed by their pointers, the same pattern dll.go uses for DLL slots.
package vm

import (
	"fmt"
	"sync"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// PTBridgeState is the per-machine bridge between the PT00 actor system, the
// graphics object tree and the machine that runs the scripts.
type PTBridgeState struct {
	Machine *Machine
	VM      *PTVM
	Gfx     *gfx.Graphics
	// Specials are the script-driven extras (cut-in, cap, toy, timer) that
	// PTCall also drives. Stepping them with the actors keeps their animation
	// running even in frames where the script issues no call.
	Specials []*PTSpecial
	// Now is the time of the last stepped frame, and Frame counts the steps;
	// both are bookkeeping for hosts that need to know how far the actor
	// system has advanced.
	Now   uint64
	Frame uint64
}

var (
	// PTBridgeMu guards the two tables: machines and VMs are used from the
	// session goroutine, but a host may query them from another one.
	PTBridgeMu sync.Mutex
	// PTBridgeByMachine finds a machine's bridge.
	PTBridgeByMachine = map[*Machine]*PTBridgeState{}
	// PTBridgeByVM finds a bridge from its VM, so PTVM methods can reach the
	// graphics and the machine without extra fields.
	PTBridgeByVM = map[*PTVM]*PTBridgeState{}
)

// PTBridgeOf returns the bridge of a machine, or nil.
func PTBridgeOf(m *Machine) *PTBridgeState { return m.PTBridge() }

// PTBridgeOfVM returns the bridge of a PT00 VM, or nil.
func PTBridgeOfVM(vm *PTVM) *PTBridgeState {
	if vm == nil {
		return nil
	}
	PTBridgeMu.Lock()
	defer PTBridgeMu.Unlock()
	return PTBridgeByVM[vm]
}

// PTBridgeNew connects a VM to a machine and its graphics, spawning the actor
// classes on first use. Attaching the same VM again only retargets it.
func PTBridgeNew(m *Machine, vm *PTVM) *PTBridgeState {
	if m == nil || vm == nil {
		return nil
	}
	PTBridgeMu.Lock()
	defer PTBridgeMu.Unlock()
	if bridge := PTBridgeByVM[vm]; bridge != nil {
		bridge.Machine = m
		if m.Sys != nil {
			bridge.Gfx = m.Sys.Gfx
		}
		PTBridgeByMachine[m] = bridge
		return bridge
	}
	bridge := &PTBridgeState{Machine: m, VM: vm}
	if m.Sys != nil {
		bridge.Gfx = m.Sys.Gfx
	}
	// Spawn while the tables are locked: spawning only reads the class
	// registries, so it cannot re-enter the bridge.
	vm.PTBridgeSpawnActors()
	PTBridgeByMachine[m] = bridge
	PTBridgeByVM[vm] = bridge
	return bridge
}

// PTBridgeRelease drops a machine's bridge (when the machine goes away).
func PTBridgeRelease(m *Machine) {
	if m == nil {
		return
	}
	PTBridgeMu.Lock()
	defer PTBridgeMu.Unlock()
	if bridge := PTBridgeByMachine[m]; bridge != nil {
		delete(PTBridgeByVM, bridge.VM)
		delete(PTBridgeByMachine, m)
	}
}

// PTBridgeClassFactory is the Go form of the DLL's vtable dispatch: every
// actor class file registers its vtable in its own table, so the factory looks
// through them in turn and returns the constructor of the matching class.
func PTBridgeClassFactory(vtable uint32) func(*PTVM, int32, uint32) PTActor {
	if vtable == 0x1001_C548 {
		return newPTClass6
	}
	tables := []map[uint32]func(*PTVM, int32, uint32) PTActor{
		ptC0ActorKinds,
		ptC1Classes,
		ptC2ActorFactories,
		ptC3Kinds,
		ptC4Kinds,
		ptC5ActorKinds,
		ptC7ActorFactories,
		ptC9ActorClasses,
		ptC10ActorClasses,
		ptCatsActorClasses,
	}
	for _, table := range tables {
		if build, ok := table[vtable]; ok {
			return build
		}
	}
	// Class 8 keeps a richer registry (object size plus constructor).
	if class, ok := ptC8Classes[vtable]; ok {
		return class.build
	}
	return nil
}

// ---- PTVM: spawning, stepping and routing ----------------------------------

// PTBridgeGraphics is the graphics object tree this VM renders into.
func (vm *PTVM) PTBridgeGraphics() *gfx.Graphics {
	if bridge := PTBridgeOfVM(vm); bridge != nil {
		return bridge.Gfx
	}
	return nil
}

// PTBridgeMachine is the machine driving this VM.
func (vm *PTVM) PTBridgeMachine() *Machine {
	if bridge := PTBridgeOfVM(vm); bridge != nil {
		return bridge.Machine
	}
	return nil
}

// PTBridgeEnsureBase returns the actor of slot index, creating the plain
// PTBase PTConstruct would have made when the slot is empty.
func (vm *PTVM) PTBridgeEnsureBase(index int32) PTActor {
	if vm == nil || index < 0 || index >= int32(PTActorCount) {
		return nil
	}
	if vm.actors[index] == nil {
		addr := vm.PTActorAddr(uint32(index))
		if addr == 0 {
			return nil
		}
		vm.actors[index] = &PTBase{VM: vm, Index: index, Addr: addr}
	}
	return vm.actors[index]
}

// PTBridgeInstallActor replaces the actor of slot index with the class
// implementation registered for its DLL vtable.
func (vm *PTVM) PTBridgeInstallActor(index int32) {
	if vm == nil || index < 0 || index >= int32(PTActorCount) {
		return
	}
	actor := vm.actors[index]
	if actor == nil {
		return
	}
	addr := actor.PTObject()
	if build := PTBridgeClassFactory(vm.PTP(addr)); build != nil {
		vm.actors[index] = build(vm, index, addr)
	}
}

// PTBridgeSpawnActor upgrades actor slot index from the plain PTBase to its
// ported class. It is idempotent: an already upgraded actor is returned as is,
// so an object command cannot reset a running actor.
func (vm *PTVM) PTBridgeSpawnActor(index int32) PTActor {
	actor := vm.PTBridgeEnsureBase(index)
	if actor == nil {
		return nil
	}
	if _, plain := actor.(*PTBase); plain {
		vm.PTBridgeInstallActor(index)
	}
	return vm.actors[index]
}

// PTBridgeSpawnActors spawns every one of the twenty actor slots.
func (vm *PTVM) PTBridgeSpawnActors() {
	for index := int32(0); index < int32(PTActorCount); index++ {
		vm.PTBridgeSpawnActor(index)
	}
}

// PTBridgeSpawnSpecials builds the four script-driven extras. They are not
// part of the DLL's actor table (the Rust port drives them from the call
// pairs 900/901, ...), so the bridge keeps them beside the actors.
func (vm *PTVM) PTBridgeSpawnSpecials() []*PTSpecial {
	kinds := []PTSpecialKind{PTSpecialCutIn, PTSpecialCap, PTSpecialToy, PTSpecialTimer}
	specials := make([]*PTSpecial, 0, len(kinds))
	for index, kind := range kinds {
		special := PTNewSpecial(vm, kind)
		special.Index = int32(index)
		specials = append(specials, special)
	}
	return specials
}

// PTBridgeStepFrame advances the actor system by one frame.
func (vm *PTVM) PTBridgeStepFrame(now uint64) {
	if vm == nil {
		return
	}
	for index := uint32(0); index < PTActorCount; index++ {
		addr := vm.PTActorAddr(index)
		if addr == 0 {
			continue
		}
		// Slot 3 is PTUpdate: it runs the actor's own logic and animation
		// slots and shifts the position history, exactly like the DLL's
		// per-frame call 71.
		vm.PTVcall(addr, 12, 0, 0)
	}
	if bridge := PTBridgeOfVM(vm); bridge != nil {
		for _, special := range bridge.Specials {
			special.PTRun()
		}
		bridge.Now = now
		bridge.Frame++
	}
	vm.PTBridgeSyncObjects(now)
}

// PTBridgeSyncObjects routes the actor records into the gfx object tree:
// actor n is foreground object n. The DLL would blit from the record; here the
// record's pattern and projected position become the object's parameters, so
// the normal gfx pipeline draws them.
func (vm *PTVM) PTBridgeSyncObjects(now uint64) {
	g := vm.PTBridgeGraphics()
	if g == nil {
		return
	}
	for index := int32(0); index < int32(PTActorCount); index++ {
		actor := vm.actors[index]
		if actor == nil {
			continue
		}
		object, err := g.ObjectMut(gfx.FgObjectRef(index))
		if err != nil {
			continue
		}
		this := actor.PTObject()
		// Pattern is record +80; position is +40/+44/+48 (the home
		// position at +28 is only where the actor started).
		object.Params.Pattern = vm.PTR(this, 80)
		x, y, z := vm.PTR(this, 40), vm.PTR(this, 44), vm.PTR(this, 48)
		screenX, screenY := vm.PTProject(x, y, z)
		object.Params.X, object.Params.Y = screenX, screenY
		// When the actor has sprite state its own draw description is more
		// precise (it already applied the pattern region), so prefer it.
		if ops := actor.PTDrawOps(now); len(ops) > 0 {
			op := ops[0]
			object.Params.X, object.Params.Y = op.X, op.Y
			object.Params.Alpha = op.Alpha
			if op.Image != nil {
				object.Data = &gfx.ObjectData{Kind: gfx.ObjectDataFile, Image: *op.Image}
			}
		}
		object.Params.ZOrder = z
		object.Params.ZLayer = index
		object.Params.Visible = object.Data != nil
	}
}

// PTBridgeDrawOps is the frame's complete draw list: the gfx object tree
// (which now includes the actors) plus the extras, whose output has no object
// representation.
func (vm *PTVM) PTBridgeDrawOps(now uint64) []gfx.DrawOp {
	vm.PTBridgeSyncObjects(now)
	var ops []gfx.DrawOp
	if g := vm.PTBridgeGraphics(); g != nil {
		ops = g.DrawObjects(now)
	}
	if bridge := PTBridgeOfVM(vm); bridge != nil {
		for _, special := range bridge.Specials {
			ops = append(ops, special.PTDrawOps(now)...)
		}
	}
	return ops
}

// PTBridgeObjectActor is the actor behind a foreground object buffer. The DLL
// has exactly twenty actors, so higher object buffers have none and are drawn
// by gfx alone.
func (vm *PTVM) PTBridgeObjectActor(buf int32) PTActor {
	if buf < 0 || buf >= int32(PTActorCount) {
		return nil
	}
	return vm.PTBridgeSpawnActor(buf)
}

// ---- Machine: loading, frames and object commands --------------------------

// PTBridge is the machine's bridge, or nil.
func (m *Machine) PTBridge() *PTBridgeState {
	if m == nil {
		return nil
	}
	PTBridgeMu.Lock()
	defer PTBridgeMu.Unlock()
	return PTBridgeByMachine[m]
}

// PTBridgeAttach connects an already loaded VM to this machine.
func (m *Machine) PTBridgeAttach(vm *PTVM) *PTBridgeState {
	return PTBridgeNew(m, vm)
}

// PTBridgeLoad builds the PT00 VM from the game's own PT00.dll and connects it
// to this machine. The DLL bytes come from the caller because file access is
// the host's job (see DllReadFile).
func (m *Machine) PTBridgeLoad(dll []byte, seed uint32) error {
	if m == nil {
		return fmt.Errorf("pt00: no machine")
	}
	vm, err := PTLoad(dll, seed)
	if err != nil {
		return err
	}
	bridge := PTBridgeNew(m, vm)
	if bridge == nil {
		return fmt.Errorf("pt00: cannot attach the VM")
	}
	bridge.Specials = vm.PTBridgeSpawnSpecials()
	return nil
}

// PTBridgeCall runs one PT00 entry point against the machine's intD bank. The
// DLL's intF is the script's intD (pt00/mod.rs), so the words are copied in
// before the call and back after it, like dll.rs's pt00_call.
func (m *Machine) PTBridgeCall(function, a2, a3, a4, a5 int32) int32 {
	bridge := m.PTBridge()
	if bridge == nil {
		return 0
	}
	words, err := DllBanksOf(m).DllBank(DllBankD)
	if err != nil {
		return bridge.VM.PTCall(function, a2, a3, a4, a5)
	}
	count := len(words)
	if count > PTFLen {
		count = PTFLen
	}
	bridge.VM.PTWriteF(words[:count])
	result := bridge.VM.PTCall(function, a2, a3, a4, a5)
	bridge.VM.PTReadF(words[:count])
	return result
}

// PTBridgeFrame advances the actor system one frame and returns the frame's
// draw list.
func (m *Machine) PTBridgeFrame(now uint64) []gfx.DrawOp {
	bridge := m.PTBridge()
	if bridge == nil {
		return nil
	}
	bridge.PTBridgeStep(now)
	return bridge.PTBridgeDraw(now)
}

// PTBridgeDrawOps returns the current draw list without stepping.
func (m *Machine) PTBridgeDrawOps(now uint64) []gfx.DrawOp {
	if bridge := m.PTBridge(); bridge != nil {
		return bridge.VM.PTBridgeDrawOps(now)
	}
	return nil
}

// PTBridgeSyncObjectCommand mirrors an object command into the actor system:
// every foreground object it addresses gets a spawned actor, and the animation
// pattern the script set is copied into the actor record the actor animates.
// Positions flow the other way (the actor owns the simulation), so only the
// pattern is mirrored here.
func (m *Machine) PTBridgeSyncObjectCommand(command *format.Command) {
	if m == nil || command == nil || command.Op.Modtype != 2 || m.Sys == nil || m.Sys.Gfx == nil {
		return
	}
	bridge := m.PTBridge()
	if bridge == nil {
		return
	}
	switch command.Op.Module {
	case 60, 61, 62, 71, 72, 73, 74, 81, 82, 87, 88, 90, 91, 93, 94:
	default:
		return
	}
	module := command.Op.Module
	rangeTargets := module == 90 || module == 91 || module == 93 || module == 94
	targets, err := objTargetRefs(m, command, rangeTargets)
	if err != nil {
		return
	}
	for _, ref := range targets.refs {
		if ref.Bg || ref.Child != nil {
			continue
		}
		actor := bridge.VM.PTBridgeObjectActor(ref.Buf)
		if actor == nil {
			continue
		}
		object := m.Sys.Gfx.Object(ref)
		if object == nil {
			continue
		}
		bridge.VM.PTSR(actor.PTObject(), 80, object.Params.Pattern)
	}
}

// PTBridgeObjectCommand is the bridge's object-command entry point: it runs
// the command through the normal dispatcher and then mirrors it into the actor
// system. A session with PT00 active routes object modules through it instead
// of dispatch.
func (m *Machine) PTBridgeObjectCommand(command *format.Command) (Next, error) {
	next, err := dispatch(m, command)
	if err != nil {
		return next, err
	}
	m.PTBridgeSyncObjectCommand(command)
	return next, nil
}

// ---- PTBridgeState --------------------------------------------------------

// PTBridgeStep advances the bridge's VM one frame.
func (s *PTBridgeState) PTBridgeStep(now uint64) {
	if s == nil || s.VM == nil {
		return
	}
	s.VM.PTBridgeStepFrame(now)
}

// PTBridgeDraw returns the bridge's draw list at now.
func (s *PTBridgeState) PTBridgeDraw(now uint64) []gfx.DrawOp {
	if s == nil || s.VM == nil {
		return nil
	}
	return s.VM.PTBridgeDrawOps(now)
}
