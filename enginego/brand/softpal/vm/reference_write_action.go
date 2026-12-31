package vm

import (
 "fmt"
 "slices"
)

type referenceDrawable struct {
	key actionTarget
	target [3]int32
	base Sprite
}

func (m *Machine) writeReferenceActions(w *referenceWriter, sprites []referenceSpriteRecord, buttons []referenceButtonRecord) {
	state := &m.Action
	drawables := make([]referenceDrawable, 0, len(sprites)+len(buttons)+2)
	for _, record := range sprites {
		// The Rust binding table only names live game slots. The outgoing
		// texture is serialized separately and has no stable action token.
		if !record.outgoing {
			sp := record.sprite
			drawables = append(drawables, referenceDrawable{actionTarget{Kind: 1, Index: record.slot, Generation: sp.Generation},
				[3]int32{0, record.slot, 0}, sp})
		}
	}
	for _, record := range buttons {
		btn := record.button
		base := Sprite{X: btn.X+btn.VisualOffset[0], Y: btn.Y+btn.VisualOffset[1], Priority: btn.Priority,
			ScaleX: max(btn.VisualScale, 1), ScaleY: max(btn.VisualScale, 1), RotZ: btn.VisualRotation,
			Alpha: int32(btn.Alpha), Color: btn.Tint, TintSet: btn.TintSet, Asset: btn.Asset,
			Visible: btn.Visible, CellWidth: btn.Width, CellHeight: btn.Height}
		if btn.VisualScale == 0 {
			base.ScaleX, base.ScaleY = 100, 100
		}
		drawables = append(drawables, referenceDrawable{actionTarget{Kind: 2, Group: btn.Group, Index: btn.Index, Generation: btn.Generation},
			[3]int32{1, btn.Group, btn.Index}, base})
	}
	if m.Text.Visible {
		for _, name := range [...]bool{false, true} {
			if name && !m.Text.HasName {
				continue
			}
			key := actionTarget{Kind: 3}
			x, y, _, _, _ := m.textGeometry()
			if name {
				key.Kind = 4
				x, y = m.Text.NameLine.X, m.Text.NameLine.Y
			} else {
				x, y = m.Text.InitArgs[6], m.Text.InitArgs[1]
			}
			committed := state.TextBase
			if name && state.SeparateADVName {
				committed = state.NameBase
			}
			if committed == (actionLanes{}) && state.Final[key] == (actionLanes{}) && state.Frame[key] == (actionLanes{}) &&
				!referenceActionAttached(state, key) {
				continue
			}
			base := Sprite{X:x, Y:y, Priority:m.ADVDepth(), ScaleX:100, ScaleY:100, Alpha:255, Visible:true}
			applySpriteLanes(&base, committed)
			drawables = append(drawables, referenceDrawable{key, [3]int32{int32(key.Kind)-1, 0, 0}, base})
		}
	}
	tokens := make(map[actionTarget]uint32, len(drawables))
	for i, drawable := range drawables {
		tokens[drawable.key] = ^uint32(i)
	}

	w.flag(len(m.Random.ring) != 0)
	if len(m.Random.ring) != 0 {
		w.vectorPCs(m.Random.ring, 4096)
		w.word(m.Random.cursor%uint32(len(m.Random.ring)))
		w.word(m.Random.lcg)
	}
	w.word(m.TimeMS)
	w.flag(m.Extended)
	w.ints(state.Active)
	w.word(state.LastDurationMS)
	if state.WaitBank == nil {
		w.word(^uint32(0))
	} else {
		w.ints(*state.WaitBank)
	}
	w.flag(false)
	for _, bank := range state.Banks {
		w.actionBank(bank, tokens)
	}
	w.flag(state.Backup != nil)
	if state.Backup != nil {
		w.ints(state.Backup.Index)
		w.actionBank(state.Backup.Bank, tokens)
	}
	for _, flag := range state.ClearFlags {
		w.flag(flag)
	}
	for i, lanes := range []map[actionTarget]actionLanes{state.Final, state.Frame} {
		count := 0
		for _, drawable := range drawables {
			if _, ok := lanes[drawable.key]; ok {
				count++
			}
		}
		w.word(uint32(count))
		for _, drawable := range drawables {
			lane, ok := lanes[drawable.key]
			if !ok {
				continue
			}
			w.word(tokens[drawable.key])
			w.floats(lane.Position[:]...)
			if i == 0 {
				lane.Shake = [2]float32{}
			}
			w.floats(lane.Shake[:]...)
			w.floats(lane.Rotation[:]...)
			w.floats(lane.Scale/100)
			w.ints(int32(lane.Alpha))
		}
	}
	w.word(uint32(len(drawables)))
	for i, drawable := range drawables {
		sp := drawable.base
		w.word(^uint32(i))
		w.ints(drawable.target[:]...)
		w.floats(float32(sp.X), float32(sp.Y), float32(sp.Z),
			float32(sp.RotX), float32(sp.RotY), float32(sp.RotZ), float32(sp.ScaleX)/100)
		w.ints(0, 0, sp.CenterX, sp.CenterY, sp.Priority)
		w.word(referenceColor(sp.Color, sp.TintSet && !sp.Solid, sp.Alpha))
		w.ints(sp.CellWidth, sp.CellHeight)
		w.flag(sp.Visible)
		w.flag(!sp.ScaleAtOrigin)
		w.ints(sp.RenderMode, 0, 0)
		w.flag(false)
		w.text(sp.Asset, 4096)
		w.flag(sp.ScaleY != sp.ScaleX)
		w.floats(float32(sp.ScaleY)/100)
	}
}

func referenceActionAttached(state *ActionSystem, key actionTarget) bool {
	for _, bank := range state.Banks {
		for _, line := range bank.Lines {
			if line.Current != nil && (line.Current.Target == key || line.Current.Secondary == key) {
				return true
			}
		}
	}
	if state.Backup != nil {
		for _, line := range state.Backup.Bank.Lines {
			if line.Current != nil && (line.Current.Target == key || line.Current.Secondary == key) {
				return true
			}
		}
	}
	return false
}

func (w *referenceWriter) actionBank(bank actionBank, tokens map[actionTarget]uint32) {
	w.word(uint32(bank.Mode))
	w.ints(bank.Argument)
	w.word(bank.StartedMS)
	w.flag(bank.CycleComplete)
	count := 0
	for _, line := range bank.Lines {
		if len(line.Sections) != 0 {
			count++
		}
	}
	w.word(uint32(count))
	for id, line := range bank.Lines {
		if len(line.Sections) == 0 {
			continue
		}
		w.ints(int32(id), int32(line.Index))
		w.word(line.Deadline)
		w.word(uint32(len(line.Sections)))
		for _, section := range line.Sections {
			op := slices.Index(referenceActionOps[:], section.Kind)
			if op < 0 || section.Duration == 0 {
				w.err = fmt.Errorf("invalid SENARSAV action section %d", section.Kind)
				return
			}
			w.word(uint32(op))
			w.word(section.Duration)
			w.vectorWords(section.Args[:actionArity(section.Kind)-2], len(section.Args))
		}
		w.flag(line.Current != nil)
		if run := line.Current; run != nil {
			w.word(run.StartedMS)
			w.word(run.PeriodStartMS)
			w.floats(run.MoveDelta)
			bound := make([]uint32, 0, 2)
			for _, key := range [...]actionTarget{run.Target, run.Secondary} {
				if token, exists := tokens[key]; exists {
					bound = append(bound, token)
				}
			}
			w.vectorPCs(bound, 2)
		}
	}
}
