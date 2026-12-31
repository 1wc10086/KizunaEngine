package vm

import (
	"fmt"
	"strconv"
	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/brand/reallive/vm/sysenv"
)

// Miscellaneous modules: the OS shell, G00 buffers, screen flash, shake,
// movies, screen commands, DLL emulation and the object command families.
//
// The object and graphics command tables of RealLive are enormous (the
// reference grp.rs alone is ~1100 lines). This file ports the commands that
// the presentation layer can honour today; everything else is recorded as
// unimplemented instead of aborting the script, exactly like the reference's
// fallback. Each TODO names the Rust file so the remaining table can be
// filled in without guessing.

// osCommand executes module 1:5.
func osCommand(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	// shell(file[, arguments]) / launch(file): only the game's own files
	// (its manual) are passed on, for the host to open.
	case 0, 10:
		name, err := m.StrParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		name = replaceBackslashes(name)
		if path, ok := m.Sys.Resources.RootFile(name); ok {
			m.Sys.UI.Request(sysenv.NewOpenFileRequest(path))
		} else {
			m.NoteUnimplemented("shell " + name)
		}
	// DUMMYCHECK_DISC(file, key, code): the disc is always there.
	case 114:
		m.Store = 1
	// GET_COMPUTER_ID: a fixed identity (scripts only compare it with the
	// value they stored before).
	case 120:
		m.Store = 1
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

func replaceBackslashes(value string) string {
	out := []byte(value)
	for i := range out {
		if out[i] == '\\' {
			out[i] = '/'
		}
	}
	return string(out)
}

// g00Buffers executes G00BUF_LOAD / FREE / FREEALL (1:14): images held in
// memory ahead of use.
func g00Buffers(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	case 1000:
		buf, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		name, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, m.Sys.preloadImage(buf, name)
	case 1001:
		buf, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		delete(m.Sys.Gfx.Preloaded, buf)
	case 1002:
		clear(m.Sys.Gfx.Preloaded)
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// flashCommand executes the Box module (1:41): BOXFLUSH, RECTFLUSH (flash
// the screen or an area), their FADE forms, BOXPIKACHU / RECTPIKACHU (blink
// cnt times); NEXT forms do not wait. BOX areas are corners, RECT areas
// position and size.
func flashCommand(m *Machine, command *format.Command) (Next, error) {
	opcode := command.Op.Opcode
	// FLUSHSTOP / FLUSHWAIT / FLUSHCHECK, PIKACHUSTOP / _WAIT / _CHECK
	if opcode >= 100 && opcode <= 102 || opcode >= 110 && opcode <= 112 {
		blink := opcode >= 110
		now := m.Sys.Now()
		flash := m.Sys.Gfx.Flash
		running := flash != nil && flash.Blink == blink && !flash.Finished(now)
		switch opcode % 10 {
		case 0:
			if running {
				m.Sys.Gfx.Flash = nil
				m.Sys.Gfx.RefreshRequested = true
			}
		case 1:
			m.PushLongOp(WaitForEvent(WaitEvent{Kind: WaitFlash}))
		default:
			if running {
				m.Store = 1
			} else {
				m.Store = 0
			}
		}
		return NextAdvance, nil
	}
	if opcode > 33 || opcode%10 > 3 {
		return m.Unimplemented(command)
	}
	rectForm := opcode%2 == 1
	wait := opcode%10 < 2
	fade := opcode/10 == 1 || opcode/10 == 3
	blink := opcode >= 20
	values, err := m.IntParamsFrom(command, 0)
	if err != nil {
		return NextAdvance, err
	}
	colourAt := 0
	if len(values) >= 7 {
		colourAt = 4
	}
	var area *format.Rect
	if len(values) >= 7 {
		rect := format.Rect{X: values[0], Y: values[1], W: values[2], H: values[3]}
		if !rectForm {
			rect = format.RectFromCorners(values[0], values[1], values[2], values[3])
		}
		area = &rect
	}
	byteAt := func(i int) uint8 {
		if i >= len(values) {
			return 0
		}
		return uint8(clamp(values[i], 0, 255))
	}
	colour := [3]uint8{byteAt(colourAt), byteAt(colourAt + 1), byteAt(colourAt + 2)}
	rest := values[min(colourAt+3, len(values)):]
	count := uint32(1)
	time := uint64(50)
	if blink {
		count = 1
		if len(rest) > 0 {
			count = uint32(max(rest[0], 1))
		}
		if len(rest) > 1 {
			time = uint64(max(rest[1], 1))
		} else {
			time = 100
		}
	} else if len(rest) > 0 {
		time = uint64(max(rest[0], 1))
	}
	now := m.Sys.Now()
	m.Sys.Gfx.Flash = &gfx.Flash{Area: area, Colour: colour, Start: now, Time: time, Count: count, Fade: fade, Blink: blink}
	if wait {
		m.PushLongOp(ForMS(m, int32(time*uint64(count))))
	}
	return NextAdvance, nil
}

// scrDebug executes the debug module (1:255).
func scrDebug(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	case 0, 1, 2, 10, 11, 12:
		message := ""
		if len(command.Params) > 0 {
			var err error
			message, err = m.StrParam(command, 0)
			if err != nil {
				value, err := m.IntParam(command, 0)
				if err != nil {
					return NextAdvance, err
				}
				message = strconv.FormatInt(int64(value), 10)
			}
		}
		m.Report(fmt.Sprintf("SEEN%04d line %d: debug message: %s", m.SceneNumber(), m.Line, message))
		m.Store = 1
	case 3:
		m.Store = 1
	case 20, 21, 40, 41:
		m.Store = 0
	case 13, 14, 15, 16, 17, 32, 50, 100, 101:
		// These are commands for the original debug build's instrumentation.
	case 30, 31:
		// Debug input supplies an empty value to the script's output target.
		if len(command.Params) > 1 {
			if command.Op.Opcode == 30 {
				target, err := m.StrTargetParam(command, 1)
				if err != nil {
					return NextAdvance, err
				}
				return NextAdvance, m.WriteString(target, "")
			}
			target, err := m.IntTargetParam(command, 1)
			if err != nil {
				return NextAdvance, err
			}
			return NextAdvance, m.SetTarget(target, 0)
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// dllCommand routes script calls through the machine's emulated DLL slots.
func dllCommand(m *Machine, command *format.Command) (Next, error) {
	switch command.Op.Opcode {
	case 10:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		name, err := m.StrParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		m.dlls.DllLoad(slot, name)
	case 11:
		slot, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		m.dlls.DllUnload(slot)
	case 12:
		slot, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		var args [5]int32
		for i := range args {
			args[i], err = m.IntParamOr(command, i+1, 0)
			if err != nil {
				return NextAdvance, err
			}
		}
		m.Store, err = m.dlls.DllCall(m, DllBanksOf(m), slot, args)
		return NextAdvance, err
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
