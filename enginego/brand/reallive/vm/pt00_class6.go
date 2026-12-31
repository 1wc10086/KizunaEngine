package vm

// Class 6 has the shared reset and update slots. Its animation slot takes
// the script's coordinates and looks up a pattern in the DLL's data table.
type ptClass6 struct {
	PTBase
}

func newPTClass6(vm *PTVM, index int32, object uint32) PTActor {
	return &ptClass6{PTBase: PTBase{VM: vm, Index: index, Addr: object}}
}

func (actor *ptClass6) PTRun() {
	actor.VM.PTVcall(actor.Addr, 20, 1, 0)
}

// PTAnimate is sub_1000CB30, the class's slot 8 in the Rust actor dispatch.
func (actor *ptClass6) PTAnimate() {
	vm, object := actor.VM, actor.Addr
	if vm.PTR(object, 16) != 1 {
		return
	}
	vm.PTSR(object, 40, 2*vm.PTG(object, 2440))
	vm.PTSR(object, 44, vm.PTG(object, 2444))
	vm.PTSR(object, 48, vm.PTG(object, 2448))
	pattern := uint32(vm.PTG(object, 2452))
	vm.PTSR(object, 80, vm.PTI(0x1001_EEE4+4*pattern))
	vm.PTSR(object, 84, 100)
	vm.PTSR(object, 88, 1)
}
