package fileops

import (
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// virtualDiscRoot is the drive 0A30 answers for a game whose disc files are
// not needed: every file on it is the size 0158 reports.
const virtualDiscRoot = "Q:\\"

// discCheckLookAhead is how many instructions after 0158 the virtual-disc
// size looks through for the comparison the script makes.
const discCheckLookAhead = 8

// registerVirtualDisc installs the disc/folder helpers 0158 uses. 0A30 hands
// the scripts a private drive, 0A31 takes an extra data folder (accepted
// and ignored: the player only looks in the game's own folder), and 0A3D
// adds archive lookup folders (likewise a no-op).
func (fs *fileState) registerVirtualDisc(m *runtime.Machine, add func(uint16, runtime.Handler)) {
	// 0A30 file, dest: "X:\" of the CD/DVD drive holding the file, or "". The
	// player answers for it: a drive of its own, whose files are the size the
	// scripts check for.
	add(0x0A30, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if _, err := textArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		dest, err := valueArg(m, task, ins, 1)
		if err != nil {
			return fail(err)
		}
		fs.discRoot = virtualDiscRoot
		fs.discSet = true
		if err := m.WriteString(uint32(dest), []byte(virtualDiscRoot)); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	// 0A31 path: an extra folder files are looked for in; "" for none. The
	// player only looks in the game's own folder and archives, so the
	// folder is accepted and ignored — a real path (the disc 0A30 found or
	// any other folder) must not fault the script. Native ScnVm.Misc.cpp
	// throws for a path that is not the disc root; accepting it here only
	// spares the script the passed-over error.
	add(0x0A31, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if _, err := textArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
	// 0A3D folders: more folders whose archives are looked in. Only the game's
	// own folder is looked in here.
	add(0x0A3D, func(m *runtime.Machine, task *vm.Task, ins *vm.Instruction) (runtime.Status, error) {
		if _, err := valueArg(m, task, ins, 0); err != nil {
			return fail(err)
		}
		return runtime.StatusOK, nil
	})
}

// virtualDiscSize is ScnVm::VirtualDiscSize. For a file on the emulated disc
// it looks through the next instructions for an 01F4/01FE comparison between
// the size slot 0158 just set and a number, and answers the number (one more
// or one less for > and <, 1 for "&", and the number for ==, >=, <= and !=).
// Without such a comparison it answers 1: the file is there.
func (fs *fileState) virtualDiscSize(m *runtime.Machine, task *vm.Task, ins *vm.Instruction, path string) (int, bool) {
	if !fs.discSet || !startsWithFold(path, fs.discRoot) {
		return 0, false
	}
	sets := func(operand vm.Operand) bool {
		for index := 1; index < len(ins.Args); index++ {
			if sameOperand(ins.Args[index], operand) {
				return true
			}
		}
		return false
	}

	decoder := vm.NewDecoder(m.Space(), m.Opcodes(), vm.DecoderOptions{
		OldEngine: m.OldEngine(),
		Resolve: func(operand vm.Operand) (int32, error) {
			return m.Value(task, operand)
		},
	})
	at := vm.Add32(ins.Address, ins.Length)
	for count := 0; count < discCheckLookAhead; count++ {
		next, err := decoder.DecodeAt(at, task.Base)
		if err != nil {
			break
		}
		at = vm.Add32(at, next.Length)
		if (next.Op == 0x01F4 || next.Op == 0x01FE) && len(next.Args) >= 2 {
			left := sets(next.Args[0])
			right := sets(next.Args[1])
			if left == right {
				continue
			}
			numberOperand := next.Args[0]
			if left {
				numberOperand = next.Args[1]
			}
			number, err := m.Value(task, numberOperand)
			if err != nil || len(next.Raw) == 0 {
				break
			}
			// The comparison reads as "size cmp number".
			cmp := next.Raw[0]
			if !left {
				switch cmp {
				case 2:
					cmp = 4
				case 3:
					cmp = 5
				case 4:
					cmp = 2
				case 5:
					cmp = 3
				}
			}
			switch cmp {
			case 3:
				return int(number + 1), true
			case 5:
				return int(number - 1), true
			case 7:
				return 1, true
			default:
				return int(number), true
			}
		}
		// A jump, call or end: the check goes on elsewhere.
		if len(next.Targets) > 0 || next.Op == 0x0000 || next.Op == 0x0258 ||
			next.Op == 0x0267 || next.Op == 0x026D {
			break
		}
	}
	return 1, true
}

// sameOperand is ScnVm.Misc.cpp's SameOperand.
func sameOperand(a, b vm.Operand) bool {
	return a.Kind == b.Kind && a.Relative == b.Relative && a.AddressOf == b.AddressOf &&
		a.Value == b.Value && string(a.Text) == string(b.Text)
}
