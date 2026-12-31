package vm

import "fmt"

var referenceActionOps = [...]uint16{5, 7, 8, 9, 10, 11, 6, 14, 15, 16, 17, 18, 19, 20, 21, 29}

type referenceActionBinding struct {
	Line *runningAction
	Token uint32
	Secondary bool
}

func readReferenceBank(r *referenceReader, pending *[]referenceActionBinding) actionBank {
	bank := actionBank{Mode: uint8(r.count(3)), Argument: r.int(), StartedMS: r.word(), CycleComplete: r.word() != 0}
	for range r.count(64) {
		id, section := r.count(63), r.count(64)
		deadline := r.word()
		line := actionLine{Index: section, Deadline: deadline, Sections: make([]actionSection, r.count(64))}
		for i := range line.Sections {
			op := referenceActionOps[r.count(15)]
			duration := r.word()
			args := r.words(5)
			if len(args) != actionArity(op)-2 || duration == 0 {
				r.err = fmt.Errorf("invalid SENARSAV action section")
			}
			line.Sections[i] = actionSection{Kind: op, Duration: duration}
			copy(line.Sections[i].Args[:], args)
		}
		if section > len(line.Sections) {
			r.err = fmt.Errorf("invalid SENARSAV action cursor")
		}
		if r.word() != 0 {
			line.Current = &runningAction{StartedMS: r.word(), PeriodStartMS: r.word(), MoveDelta: r.float()}
			for i := range r.count(2) {
				token := r.word()
				*pending = append(*pending, referenceActionBinding{Line: line.Current, Token: token, Secondary: i != 0})
			}
		}
		for len(bank.Lines) <= id {
			bank.Lines = append(bank.Lines, actionLine{})
		}
		bank.Lines[id] = line
	}
	return bank
}

func readReferenceLanes(r *referenceReader) map[uint32]actionLanes {
	result := make(map[uint32]actionLanes)
	for range r.count(258) {
		token := r.word()
		lane := actionLanes{
			Position: [3]float32{r.float(), r.float(), r.float()},
			Shake: [2]float32{r.float(), r.float()},
			Rotation: [3]float32{r.float(), r.float(), r.float()},
			Scale: r.float()*100, Alpha: int16(r.int()),
		}
		result[token] = lane
	}
	return result
}

func (m *Machine) readReferenceActions(r *referenceReader, version uint32) {
	if r.word() != 0 {
		seeds := r.words(4096)
		if len(seeds) == 0 {
			r.err = fmt.Errorf("invalid SENARSAV random ring")
		}
		m.Random.cursor = uint32(r.count(max(0, len(seeds)-1)))
		m.Random.lcg = r.word()
		m.Random.ring = make([]uint32, len(seeds))
		for i, seed := range seeds {
			m.Random.ring[i] = uint32(seed)
		}
	}
	m.TimeMS = r.word()
	r.word() // Extended action geometry; the loaded game supplies its profile.
	state := &m.Action
	state.Active, state.LastDurationMS = int32(r.count(15)), r.word()
	if bank := r.word(); bank < 16 {
		id := int32(bank)
		state.WaitBank = &id
	}
	r.word() // Flush latch, local interpolations are restored explicitly.
	var pending []referenceActionBinding
	for i := range state.Banks {
		state.Banks[i] = readReferenceBank(r, &pending)
	}
	if r.word() != 0 {
		id := int32(r.count(15))
		state.Backup = &actionBackup{Index: id, Bank: readReferenceBank(r, &pending)}
	}
	for i := range state.ClearFlags {
		state.ClearFlags[i] = r.word() != 0
	}
	final, temporary := readReferenceLanes(r), readReferenceLanes(r)
	bindings := make(map[uint32]actionTarget)
	for i := range r.count(258) {
		token, kind, group, index := r.word(), r.count(3), r.int(), r.int()
		if token != ^uint32(i) {
			r.err = fmt.Errorf("invalid SENARSAV drawable token")
		}
		x, y, z := r.float(), r.float(), r.float()
		rx, ry, rz, scale := r.float(), r.float(), r.float(), referenceScale(r.float())
		dx, dy, cx, cy, depth := r.int(), r.int(), r.int(), r.int(), r.int()
		color, cw, ch := r.word(), r.int(), r.int()
		visible, center, mode := r.word() != 0, r.word() != 0, r.int()
		r.bytes(8) // Native extra and linear-upscale flags.
		if r.word() != 0 {
			r.bytes(8) // Projection already restored in the surface record.
		}
		name := r.text(4096)
		sy := scale
		if version >= 12 {
			present, value := r.word() != 0, r.float()
			if present {
				sy = referenceScale(value)
			}
		}
		switch kind {
		case 0:
			sp := m.spriteAt(group)
			if sp != nil {
				sp.Asset = name
				if !sp.ScaleAtOrigin && center {
					sp.X, sp.Y = satAdd32(int32(x), dx), satAdd32(int32(y), dy)
					sp.ScaleX, sp.ScaleY = scale, sy
				}
				sp.Z, sp.CenterX, sp.CenterY, sp.Priority = int32(z), cx, cy, depth
				sp.RotX, sp.RotY, sp.RotZ, sp.RenderMode = int32(rx), int32(ry), int32(rz), mode
				sp.Alpha, sp.Color, sp.Visible = int32(color>>24), color, visible
				sp.TintSet = color&0xffffff != 0xffffff
				if cw > 0 && ch > 0 {
					sp.CellWidth, sp.CellHeight = cw, ch
				}
				bindings[token] = actionTarget{Kind: 1, Index: group, Generation: sp.Generation}
			}
		case 1:
			if btn := m.Buttons.Get(group, index); btn != nil {
				btn.VisualScale, btn.VisualRotation = scale, int32(rz)
				bindings[token] = actionTarget{Kind: 2, Group: group, Index: index, Generation: btn.Generation}
			}
		case 2, 3:
			state.SeparateADVName = true
			bindings[token] = actionTarget{Kind: uint8(kind+1)}
		}
	}
	for _, entry := range pending {
		target, ok := bindings[entry.Token]
		if !ok {
			continue
		}
		if entry.Secondary && entry.Line.Target.Kind != 0 {
			entry.Line.Secondary = target
		} else {
			entry.Line.Target = target
		}
	}
	state.Frame = make(map[actionTarget]actionLanes)
	for token, lane := range final {
		if binding, found := bindings[token]; found {
			state.Final[binding] = state.Final[binding].add(lane)
		}
	}
	for token, lane := range temporary {
		if binding, found := bindings[token]; found {
			state.Frame[binding] = lane
		}
	}
}

func referenceWait(r *referenceReader) Wait {
	kind, arg := r.count(6), r.int()
	return Wait{Kind: WaitKind(kind), N: arg}
}

func (m *Machine) readReferenceCheckpoint(r *referenceReader) {
	m.TimeMS, m.CurrentWait = r.word(), referenceWait(r)
	thread := &m.Thread
	r.word() // Next generated work-process id.
	thread.Point, thread.Running = r.int(), r.int()
	r.word() // Original target point number.
	thread.ArgBase, thread.PC = r.int(), r.word()
	thread.HasPC = thread.PC != ^uint32(0)
	thread.Vars = r.words(defaultVarCount)
	if thread.HasPC && len(thread.Vars) < defaultVarCount {
		vars := make([]int32, defaultVarCount)
		copy(vars, thread.Vars)
		thread.Vars = vars
	}
	thread.Stack, thread.ArgStack, thread.CallStack = r.words(defaultStackLimit), r.words(defaultStackLimit), r.pcs()
	r.bytes(r.count(4096)*8)
	thread.Wait = referenceWait(r)
	if thread.Wait.Kind != WaitNone {
		thread.WaitStartMS, thread.WaitFrames = r.word(), r.int()
	}
	m.Run.StackEnabled = r.word() != 0
	m.Run.PendingKind, m.Run.PendingEffectID, m.Run.PendingArg1, m.Run.PendingArg2 = r.int(), r.int(), r.int(), r.int()
	m.Run.EffectActive, m.Run.NoWaitLatch = r.word() != 0, r.word() != 0
	m.Run.LastRunTimeMS, m.Run.LastRunArg1 = r.word(), r.int()
}
