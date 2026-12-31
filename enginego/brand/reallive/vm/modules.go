package vm

import "kizuna/enginego/brand/reallive/format"

// Opcode modules, addressed by (modtype, module).
//
// The switch mirrors the reference dispatch table one-to-one so a ported
// module file always has a home here. Unknown combinations fall back to
// Machine.Unimplemented, which records them for engine.log instead of
// aborting the script.
func dispatch(m *Machine, command *format.Command) (Next, error) {
	op := command.Op
	// Both opcode types address the same object modules. The handlers
	// interpret type 2 as a child object and type 1 as a top-level object.
	if op.Modtype == 1 || op.Modtype == 2 {
		switch op.Module {
		case 60, 61, 62:
			return objManagement(m, command)
		case 71, 72:
			return objCreation(m, command)
		case 73, 74:
			return objAnimation(m, command)
		case 81, 82, 87, 88, 90, 91, 93, 94:
			return objProperties(m, command)
		case 84, 85:
			return objGetters(m, command)
		}
	}
	switch op.Modtype {
	case 0:
		switch op.Module {
		case 1, 5, 6:
			return dispatchPlainFlow(m, command)
		case 2:
			return dispatchSel(m, command)
		case 3:
			return dispatchMsg(m, command)
		case 4:
			return dispatchSysEventLoop(m, command)
		}
	case 1:
		switch op.Module {
		case 4:
			return dispatchSys(m, command)
		case 5:
			return osCommand(m, command)
		case 10:
			return dispatchStr(m, command)
		case 11:
			return dispatchMem(m, command)
		case 12, 13:
			return dispatchShake(m, command)
		case 14:
			return g00Buffers(m, command)
		case 20:
			return dispatchBGM(m, command)
		case 21:
			return dispatchPCM(m, command)
		case 22:
			return dispatchSE(m, command)
		case 23:
			return dispatchKOE(m, command)
		case 26:
			return dispatchMovie(m, command)
		case 30:
			return scrCommand(m, command)
		// refresh: end the frame so the screen is drawn.
		case 31:
			m.YieldFrame = true
			m.Sys.Gfx.RefreshRequested = true
			return NextAdvance, nil
		case 33:
			return dispatchGrp(m, command)
		case 34:
			return dispatchSnm(m, command)
		case 40:
			return scrBgr(m, command)
		case 41:
			return flashCommand(m, command)
		case 255:
			return scrDebug(m, command)
		}
	case 2:
		switch op.Module {
		case 1:
			return dllCommand(m, command)
		}
	}
	return m.Unimplemented(command)
}
