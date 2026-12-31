package textops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// Register installs the text opcode family on m. Call it after NewMachine:
// the handlers replace the base 0078/0079/0083/0084/00A0 handlers (documented
// fidelity improvements in doc.go), add 0064/0065/0066/007A/008C/008D/
// 00A1/00AA/00AE/00B4/00B6 when the selected opcode table defines them, and
// register 009C plain (its GLYPH250 layout exists only in the v2.50 table).
func Register(m *runtime.Machine) {
	if m == nil {
		return
	}
	s := newState(m)
	m.SetTaskTextStep(s.stepTaskText)

	// 0096 n: the task's text record. The executable also marks the record's
	// font dirty and drops its glyph cache; the record model needs the same
	// reset so a stale style is not reused.
	m.Register(0x0096, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		n, err := argValue(m, task, instruction, 0)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if n < 0 || int(n) >= s.count() {
			return runtime.StatusScriptError, fmt.Errorf("textops: text record %d", n)
		}
		task.TextRecord = uint32(n)
		rec := s.record(int(n))
		rec.fontDirty = 1
		rec.glyphsDirty = 0
		return runtime.StatusOK, nil
	})

	// 009C index, text, w, h, pixels (v2.50 only, registered plain as native
	// does; the GLYPH250 layout gates decoding): the task's text record's
	// character at index becomes the first (double-byte, big-endian) character
	// of text, drawn as the w x h coverage bytes at pixels; text 0 removes it.
	m.Register(0x009C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		index, err := argValue(m, task, instruction, 0)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		text, err := argValue(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		key := glyph250Key{record: int(task.TextRecord), index: int(index)}
		if text == 0 {
			// The GLYPH250 layout carries no further operands in this form.
			delete(s.glyphs250, key)
			return runtime.StatusOK, nil
		}
		address := uint32(text)
		hi, err := m.ReadByte(address)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		lo, err := m.ReadByte(address + 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		w, err := argValue(m, task, instruction, 2)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		h, err := argValue(m, task, instruction, 3)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		pixels, err := argValue(m, task, instruction, 4)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		size := int64(w) * int64(h)
		if w < 0 || h < 0 || size > 0x1000000 {
			return runtime.StatusScriptError, fmt.Errorf("textops: 009C glyph %dx%d", w, h)
		}
		var coverage []byte
		if size > 0 {
			coverage, err = m.ReadBytes(uint32(pixels), int32(size))
			if err != nil {
				return runtime.StatusScriptError, err
			}
		}
		s.glyphs250[key] = &glyph250Def{
			code: uint16(hi)<<8 | uint16(lo), width: int(w), height: int(h), coverage: coverage,
		}
		return runtime.StatusOK, nil
	})

	// 0078 x, y: the pen and left margin.
	m.Register(0x0078, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		x, err := argValue(m, task, instruction, 0)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		y, err := argValue(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		rec := s.current(task)
		rec.x = int(x)
		rec.left = int(x)
		rec.y = int(y)
		return runtime.StatusOK, nil
	})

	// 0079 x, y: the record's current pen, not merely the last 0078 origin.
	m.Register(0x0079, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		rec := s.current(task)
		if err := argStore(m, task, instruction, 0, int32(rec.x)); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, argStore(m, task, instruction, 1, int32(rec.y))
	})

	// 0084 surface, text: parse the whole string now; surface -1 takes only
	// the control codes and draws nothing.
	m.Register(0x0084, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		surfaceValue, err := argValue(m, task, instruction, 0)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		textValue, err := argValue(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		surface := s.surface(surfaceValue)
		rec := s.current(task)
		s.startText(rec, uint32(textValue))
		rec.contextSlot = task.Slot
		waits := rec.waits
		rec.waits = false
		for rec.state != 0 {
			s.textStep(rec, surface, true)
		}
		rec.waits = waits

		return runtime.StatusOK, nil
	})

	// 0083 starts a record and lets the scheduler advance it between rounds.
	m.Register(0x0083, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
		surfaceValue, err := argValue(m, task, instruction, 0)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		textValue, err := argValue(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		rec := s.current(task)
		s.startText(rec, uint32(textValue))
		task.TextSurface = uint32(surfaceValue)
		task.Flags |= vm.FlagTextWait
		if rec.skipKeys&8 != 0 {
			m.SetEngineGlobal(0x13B52B4, 0)
		}
		return runtime.StatusOK, nil
	})

	// 00A0 text: set the text and keep the per-record snapshot 00A1 redraws.
	// The executable does not draw here.
	if m.Opcodes().HasLayout(0x00A0) {
		m.Register(0x00A0, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			textValue, err := argValue(m, task, instruction, 0)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			rec := s.current(task)
			s.startText(rec, uint32(textValue))
			rec.contextSlot = task.Slot
			s.snapshots[rec.index] = snapshot{
				rec:       cloneRecord(rec),
				limit:     rec.progress,
				charTime:  rec.charTime,
				waitStart: rec.waitStart,
				waits:     rec.waits,
			}
			return runtime.StatusOK, nil
		})
	}

	// 0066 v: the next character (one or two bytes) and advance past it.
	if m.Opcodes().HasLayout(0x0066) {
		m.Register(0x0066, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			rec := s.current(task)
			if len(rec.cursor) == 0 {
				return runtime.StatusScriptError, fmt.Errorf("textops: 0066 without text")
			}
			first := s.peek(rec, 0)
			if rec.utf8 {
				size := 1
				if first >= 0xC2 && first <= 0xDF {
					size = 2
				} else if first >= 0xE0 && first <= 0xEF {
					size = 3
				} else if first >= 0xF0 && first <= 0xF4 {
					size = 4
				}
				data := s.peekN(rec, size)
				s.advance(rec, len(data))
				value := int32(0)
				for _, b := range data {
					value = value<<8 | int32(b)
				}
				if err := m.Store(task, instruction.Args[0], value); err != nil {
					return runtime.StatusScriptError, err
				}
				return runtime.StatusOK, nil
			}
			length := 1
			value := int32(first)
			if isLead(first) {
				length = 2
				value = int32(first) | int32(s.peek(rec, 1))<<8
			}
			s.advance(rec, length)
			if err := m.Store(task, instruction.Args[0], value); err != nil {
				return runtime.StatusScriptError, err
			}
			return runtime.StatusOK, nil
		})
	}

	// 007A x, y, left: pen and left margin.
	if m.Opcodes().HasLayout(0x007A) {
		m.Register(0x007A, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			x, err := argValue(m, task, instruction, 0)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			y, err := argValue(m, task, instruction, 1)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			left, err := argValue(m, task, instruction, 2)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			rec := s.current(task)
			rec.x, rec.y, rec.left = int(x), int(y), int(left)
			return runtime.StatusOK, nil
		})
	}

	// 0064 l, t, r, b: the box of the character just drawn for "_t n".
	if m.Opcodes().HasLayout(0x0064) {
		m.Register(0x0064, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			for i := 0; i < 4 && i < len(instruction.Args); i++ {
				if err := m.Store(task, instruction.Args[i], int32(s.charBox[i])); err != nil {
					return runtime.StatusScriptError, err
				}
			}
			return runtime.StatusOK, nil
		})
	}

	// 0065 v: the bytes of the character just drawn, NUL-terminated.
	if m.Opcodes().HasLayout(0x0065) {
		m.Register(0x0065, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			addressValue, err := argValue(m, task, instruction, 0)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			address := uint32(addressValue)
			if s.charLength > 0 {
				if err := m.WriteBytes(address, s.charBytes[:s.charLength]); err != nil {
					return runtime.StatusScriptError, err
				}
			}
			return runtime.StatusOK, m.WriteByte(address+uint32(s.charLength), 0)
		})
	}

	// 00AA / 00AE r, g, b: the record's text/background colour, taken at the
	// next character.
	if m.Opcodes().HasLayout(0x00AA) {
		m.Register(0x00AA, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			if err := s.recordColor(m, task, instruction, false); err != nil {
				return runtime.StatusScriptError, err
			}
			return runtime.StatusOK, nil
		})
	}
	if m.Opcodes().HasLayout(0x00AE) {
		m.Register(0x00AE, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			if err := s.recordColor(m, task, instruction, true); err != nil {
				return runtime.StatusScriptError, err
			}
			return runtime.StatusOK, nil
		})
	}

	// 00B4 layer, index / 00B6 x, y: layer placement of text glyphs.
	if m.Opcodes().HasLayout(0x00B4) {
		m.Register(0x00B4, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			layer, err := argValue(m, task, instruction, 0)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			index, err := argValue(m, task, instruction, 1)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			rec := s.current(task)
			rec.layer, rec.layerIndex = int(layer), int(index)
			return runtime.StatusOK, nil
		})
	}
	if m.Opcodes().HasLayout(0x00B6) {
		m.Register(0x00B6, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			x, err := argValue(m, task, instruction, 0)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			y, err := argValue(m, task, instruction, 1)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			rec := s.current(task)
			rec.offsetX, rec.offsetY = int(x), int(y)
			return runtime.StatusOK, nil
		})
	}

	// 008C / 008D: one engine-wide record copy. Before v2.48 these opcodes
	// are other instructions, so only their v2.48+ meaning is installed.
	if m.Opcodes().HasLayout(0x008C) {
		if m.Version() < 248 {
			m.Register(0x008C, func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
				return runtime.StatusScriptError, fmt.Errorf("textops: op_008C of v2.47 is not implemented")
			})
			m.Register(0x008D, func(*runtime.Machine, *vm.Task, *vm.Instruction) (runtime.Status, error) {
				return runtime.StatusScriptError, fmt.Errorf("textops: op_008D of v2.47 is not implemented")
			})
		} else {
			m.Register(0x008C, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
				s.saved = cloneRecord(s.current(task))
				return runtime.StatusOK, nil
			})
			m.Register(0x008D, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
				rec := s.current(task)
				if s.saved != nil {
					savedCopy(rec, s.saved)
					rec.fontDirty = 1
					rec.glyphsDirty = 0
				}
				return runtime.StatusOK, nil
			})
		}
	}

	// 00A1 slot, v: redraw the 00A0 snapshot into the owner's text surface,
	// first catching up to the previously shown character, then one step with
	// the waits on; v receives RState.
	if m.Opcodes().HasLayout(0x00A1) {
		m.Register(0x00A1, func(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
			owner, err := argValue(m, task, instruction, 0)
			if err != nil {
				return runtime.StatusScriptError, err
			}
			rec := s.current(task)
			snap := &s.snapshots[rec.index]
			if snap.rec == nil {
				return runtime.StatusOK, nil
			}
			saved := cloneRecord(snap.rec)
			savedCopy(rec, saved)
			rec.contextSlot = task.Slot

			surface := -1
			if owner >= 0 && owner < vm.SlotCount {
				if target := s.m.Task(int(owner)); target != nil {
					surface = s.surface(int32(target.TextSurface))
				}
			}

			if rec.progress < snap.limit {
				waits := rec.waits
				rec.waits = false
				for rec.progress < snap.limit && rec.state != 0 {
					s.textStep(rec, surface, true)
				}
				rec.waits = waits
			}
			if rec.state != 0 {
				rec.fontDirty = 1
				// The first step after catching up is the one the waits control.
				// 00A1 keeps the state value in v even when that step blocks.
				s.textStep(rec, surface, false)
			}
			snap.limit = rec.progress
			snap.charTime = rec.charTime
			snap.waitStart = rec.waitStart
			snap.waits = rec.waits
			if err := argStore(m, task, instruction, 1, int32(rec.state)); err != nil {
				return runtime.StatusScriptError, err
			}
			return runtime.StatusOK, nil
		})
	}
}

func argValue(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, index int) (int32, error) {
	if index < 0 || index >= len(instruction.Args) {
		return 0, fmt.Errorf("textops: opcode %04X lacks argument %d", instruction.Op, index)
	}
	return m.Value(task, instruction.Args[index])
}

func argStore(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, index int, value int32) error {
	if index < 0 || index >= len(instruction.Args) {
		return fmt.Errorf("textops: opcode %04X lacks argument %d", instruction.Op, index)
	}
	return m.Store(task, instruction.Args[index], value)
}

// recordColor is ScnVm::RecordColor.
func (s *State) recordColor(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, background bool) error {
	r, err := argValue(m, task, instruction, 0)
	if err != nil {
		return err
	}
	g, err := argValue(m, task, instruction, 1)
	if err != nil {
		return err
	}
	b, err := argValue(m, task, instruction, 2)
	if err != nil {
		return err
	}
	rec := s.current(task)
	if background {
		rec.bkR, rec.bkG, rec.bkB = byte(r), byte(g), byte(b)
		rec.colorDirty |= 2
	} else {
		rec.textR, rec.textG, rec.textB = byte(r), byte(g), byte(b)
		rec.colorDirty |= 1
	}
	return nil
}

// savedCopy assigns src's fields onto dst without changing dst's index. It is
// a helper because *dst = *src would also copy the source's pointer identity.
func savedCopy(dst, src *record) *record {
	index := dst.index
	*dst = *src
	dst.index = index
	return dst
}
