package vm

import "math"

// ActionSystem stores parallel lines of sequential sections. Completed lanes
// are kept separately from this frame's interpolations until a bank finishes.
type ActionSystem struct {
	Banks          [16]actionBank
	Active         int32
	Backup         *actionBackup
	ClearFlags     [16]bool
	WaitBank       *int32
	Final          map[actionTarget]actionLanes
	Frame          map[actionTarget]actionLanes
	TextBase       actionLanes
	NameBase       actionLanes
	SeparateADVName bool
	LastDurationMS uint32
}

type actionBank struct {
	Lines []actionLine
	Mode uint8
	Argument int32
	StartedMS uint32
	CycleComplete bool
}

type actionBackup struct {
	Index int32
	Bank  actionBank
}

type actionLine struct {
	Sections []actionSection
	Index    int
	Deadline uint32
	Current  *runningAction
}

type actionSection struct {
	Kind uint16
	Args [5]int32
	Duration uint32
}

type runningAction struct {
	Target actionTarget
	Secondary actionTarget
	StartedMS, PeriodStartMS uint32
	MoveDelta float32
}

// The generation binds a running section to the object that existed when
// it started. A script can replace a sprite in the same slot mid-animation.
type actionTarget struct {
	Kind uint8
	Index, Group int32
	Generation uint32
}

type actionLanes struct {
	Position, Rotation [3]float32
	Shake [2]float32
	Alpha int16
	Scale float32
}

func (lane actionLanes) add(delta actionLanes) actionLanes {
	for i := range lane.Position {
		lane.Position[i] += delta.Position[i]
		lane.Rotation[i] += delta.Rotation[i]
	}
	lane.Alpha += delta.Alpha
	lane.Scale += delta.Scale
	return lane
}

func newActionSystem() ActionSystem {
	return ActionSystem{Final: make(map[actionTarget]actionLanes)}
}

func (m *Machine) nextDrawable() uint32 {
	m.DrawableSerial++
	return m.DrawableSerial
}

func (m *Machine) actionLimits() (int32, int) {
	if m.Extended {
		return 16, 64
	}
	return 8, 32
}

func (m *Machine) actionBankID(id int32) (int32, bool) {
	if id == -1 {
		id = m.Action.Active
	}
	count, _ := m.actionLimits()
	return id, id >= 0 && id < count
}

func actionArity(index uint16) int {
	switch index {
	case 5, 10, 14, 15, 17, 29:
		return 6
	case 6, 7, 16, 18, 20:
		return 5
	case 8, 11:
		return 4
	case 9:
		return 2
	case 19, 21:
		return 7
	}
	return 0
}

func (m *Machine) actionExt(index uint16, assets *Assets) Outcome {
	if arity := actionArity(index); arity != 0 {
		return m.appendAction(index, arity)
	}
	state := &m.Action
	count, _ := m.actionLimits()
	switch index {
	case 0, 1, 2, 25, 26, 27:
		first, last, mode := int32(0), count, uint8(index+1)
		arity := 2
		if index >= 25 {
			arity, mode = 1, uint8(index-24)
		}
		args := m.popArgs(arity)
		if len(args) != arity {
			return blockOutcome()
		}
		if arity == 2 {
			id, ok := m.actionBankID(args[0])
			if !ok {
				return valueOutcome(1)
			}
			first, last = id, id+1
		}
		arg := args[arity-1]
		started := false
		for bank := first; bank < last; bank++ {
			b := &state.Banks[bank]
			if b.Mode != 0 {
				continue
			}
			b.Mode, b.Argument, b.StartedMS, b.CycleComplete = mode, arg, m.TimeMS, false
			started = true
			if m.System.EffectEnabled == 0 || (m.SkipState != 0 && mode != 3) {
				m.finishActionBank(b, assets)
			}
		}
		state.LastDurationMS = uint32(max(0, arg))
		if mode == 2 && started && m.SkipState == 0 && m.System.EffectEnabled != 0 {
			return waitOutcome(1, Wait{Kind: WaitTime, N: max(1, arg)})
		}
	case 3, 28:
		if index == 28 {
			for i := int32(0); i < count; i++ {
				m.finishActionBank(&state.Banks[i], assets)
			}
		} else if args := m.popArgs(1); len(args) != 0 {
			if id, ok := m.actionBankID(args[0]); ok {
				m.finishActionBank(&state.Banks[id], assets)
			}
		}
	case 4:
		id := state.WaitBank
		if id == nil {
			if args := m.popArgs(1); len(args) != 0 {
				if bank, ok := m.actionBankID(args[0]); ok {
					id = &bank
				}
			}
		}
		if id == nil {
			return valueOutcome(1)
		}
		state.WaitBank = nil
		for i := int32(0); i <= *id; i++ {
			b := &state.Banks[i]
			if b.Mode != 0 && !b.CycleComplete && m.SkipState == 0 {
				state.WaitBank = id
				m.PC -= m.ExtcallInstrSize
				break
			}
		}
		return waitOutcome(1, Wait{Kind: WaitFrame, N: 1})
	case 12:
		if id, ok := m.actionBankID(-1); ok && state.Banks[id].Mode != 0 {
			if old := state.Backup; old != nil {
				m.finishActionBank(&state.Banks[old.Index], assets)
				m.finishActionBank(&old.Bank, assets)
			}
			state.Backup = &actionBackup{Index: id, Bank: state.Banks[id]}
			state.Banks[id] = actionBank{}
		}
	case 13:
		if saved := state.Backup; saved != nil {
			m.finishActionBank(&state.Banks[saved.Index], assets)
			state.Banks[saved.Index] = saved.Bank
			state.Backup = nil
		}
	case 23:
		old := state.Active
		if args := m.popArgs(1); len(args) != 0 && args[0] >= 0 && args[0] < count {
			state.Active = args[0]
		}
		return valueOutcome(old)
	case 24:
		return valueOutcome(state.Active)
	case 30:
		if args := m.popArgs(1); len(args) != 0 {
			if id, ok := m.actionBankID(args[0]); ok {
				state.ClearFlags[id] = true
			}
		}
	default:
		return skipOutcome()
	}
	return valueOutcome(1)
}

func (m *Machine) appendAction(kind uint16, arity int) Outcome {
	line := m.popArgs(1)
	if len(line) == 0 {
		return blockOutcome()
	}
	id, ok := m.actionBankID(-1)
	_, limit := m.actionLimits()
	if !ok || line[0] < 0 || int(line[0]) >= limit {
		return valueOutcome(1)
	}
	bank := &m.Action.Banks[id]
	for len(bank.Lines) <= int(line[0]) {
		bank.Lines = append(bank.Lines, actionLine{})
	}
	dest := &bank.Lines[line[0]]
	if len(dest.Sections) >= limit {
		return valueOutcome(1)
	}
	args := m.popArgs(arity-1)
	if len(args) != arity-1 {
		return blockOutcome()
	}
	section := actionSection{Kind: kind, Duration: max(1, uint32(args[len(args)-1]))}
	copy(section.Args[:], args[:len(args)-1])
	if kind == 29 && m.Extended {
		for i := 1; i <= 3; i++ {
			section.Args[i] = int32(float32(section.Args[i]) * 1.5)
		}
	}
	dest.Sections = append(dest.Sections, section)
	return valueOutcome(1)
}

// AdvanceActions moves at most one boundary per active line per frame. The
// bank clock owns cumulative deadlines; each section samples its own clock.
func (m *Machine) AdvanceActions(assets *Assets) {
	state := &m.Action
	clear(state.Frame)
	count, _ := m.actionLimits()
	for i := int32(0); i < count; i++ {
		b := &state.Banks[i]
		if b.Mode == 0 {
			continue
		}
		b.CycleComplete = false
		elapsed := m.TimeMS - b.StartedMS
		if b.Mode == 2 && (m.SkipState != 0 || elapsed >= uint32(b.Argument)) {
			m.finishActionBank(b, assets)
			continue
		}
		complete := true
		for i := range b.Lines {
			line := &b.Lines[i]
			if line.Index >= len(line.Sections) {
				continue
			}
			if line.Current != nil {
				section := line.Sections[line.Index]
				if elapsed < line.Deadline {
					m.evaluateAction(section, line.Current, assets)
					complete = false
					continue
				}
				m.finishActionSection(section, *line.Current, assets)
				line.Current = nil
				line.Index++
			}
			if line.Index < len(line.Sections) {
				section := line.Sections[line.Index]
				running := m.startActionSection(section, assets)
				if section.Kind == 18 || section.Kind == 19 || (section.Kind == 16 && !m.Extended) {
					line.Index++
				} else {
					line.Current = &running
					line.Deadline += section.Duration
				}
			}
			complete = complete && line.Index >= len(line.Sections)
		}
		if b.Mode == 1 && elapsed >= uint32(b.Argument) {
			m.finishActionBank(b, assets)
		} else if b.Mode == 3 && complete {
			b.StartedMS = m.TimeMS
			for i := range b.Lines {
				b.Lines[i].Index, b.Lines[i].Deadline, b.Lines[i].Current = 0, 0, nil
			}
			if b.Argument == -1 {
				b.CycleComplete = true
			} else {
				b.Argument--
				if b.Argument == 0 {
					m.finishActionBank(b, assets)
				}
			}
		}
	}
}

func (m *Machine) FlushDeferredActions(assets *Assets) {
	for i, marked := range m.Action.ClearFlags {
		if !marked {
			continue
		}
		if bank := &m.Action.Banks[i]; bank.Mode != 0 {
			m.finishActionBank(bank, assets)
		} else {
			m.Action.Banks[i] = actionBank{}
		}
		m.Action.ClearFlags[i] = false
	}
}

func (m *Machine) actionTarget(value int32) actionTarget {
	if value == 255 || value == -255 {
		return actionTarget{Kind: 3}
	}
	raw := uint32(value)
	if raw&0x0F00_0000 == 0x0200_0000 {
		group, index := int32((raw>>20)&0xF), int32(raw&0xFFFF)
		if btn := m.Buttons.Get(group, index); btn != nil {
			return actionTarget{Kind: 2, Group: group, Index: index, Generation: btn.Generation}
		}
		return actionTarget{}
	}
	if slot, ok := decodePALSpriteSlot(value); ok {
		if sp := m.spriteAt(slot); sp != nil {
			return actionTarget{Kind: 1, Index: slot, Generation: sp.Generation}
		}
	}
	return actionTarget{}
}

// Action sections stay bound to the drawable that was live at their start.
func (m *Machine) actionSprite(key actionTarget) (*Sprite, bool) {
	if sp := m.spriteAt(key.Index); sp != nil && sp.Generation == key.Generation {
		return sp, false
	}
	if sp, ok := m.Sprites.transitionSources[key.Index]; ok && sp.Generation == key.Generation {
		return &sp, true
	}
	return nil, false
}

func (m *Machine) separateADVName() {
	if m.Action.SeparateADVName {
		return
	}
	m.Action.SeparateADVName = true
	m.Action.NameBase = m.Action.TextBase
	body, name := actionTarget{Kind: 3}, actionTarget{Kind: 4}
	for _, lanes := range []map[actionTarget]actionLanes{m.Action.Final, m.Action.Frame} {
		if lane, ok := lanes[body]; ok {
			lanes[name] = lane
		}
	}
}

func (m *Machine) startActionSection(section actionSection, assets *Assets) runningAction {
	a := section.Args
	run := runningAction{Target: m.actionTarget(a[0]), StartedMS: m.TimeMS, PeriodStartMS: m.TimeMS}
	if run.Target.Kind == 3 && section.Kind != 9 && section.Kind != 16 {
		m.separateADVName()
		if m.Text.HasName {
			run.Secondary = actionTarget{Kind: 4}
		}
	}
	switch section.Kind {
	case 6:
		if sp := m.spriteAt(run.Target.Index); run.Target.Kind == 1 && sp != nil {
			layout := ImageLayout{CellWidth: sp.CellWidth}
			x, _ := spritePosition(a[1], 0, false, layout, assets.Width, assets.Height)
			run.MoveDelta = float32(x-sp.X) - m.Action.Final[run.Target].Position[0]
		}
	case 9:
		run.Target = actionTarget{}
	case 16:
		run.Target = actionTarget{}
		if snd := m.audioSlot(audioGroupSE, a[0]); snd != nil && snd.Asset != "" {
			fade := a[2]
			if m.Extended && fade != 0 {
				fade = int32(section.Duration)
			}
			m.playAudio(audioGroupSE, a[0], snd.Asset, a[1] != 0, snd.Volume, fade)
		}
	case 18, 19:
		if sp := m.spriteAt(run.Target.Index); run.Target.Kind == 1 && sp != nil {
			if section.Kind == 18 {
				sp.CellX, sp.CellY, sp.UseCell = a[1], a[2], true
			} else {
				sp.Rect = [4]int32{a[1], a[2], satAdd32(a[1], a[3]), satAdd32(a[2], a[4])}
				sp.UseCell = false
			}
		}
	}
	return run
}

func (m *Machine) finishActionBank(bank *actionBank, assets *Assets) {
	for i := range bank.Lines {
		line := &bank.Lines[i]
		for index := line.Index; index < len(line.Sections); index++ {
			section := line.Sections[index]
			switch section.Kind {
			case 7, 9, 16, 17, 18, 19:
				continue
			}
			if index == line.Index && line.Current != nil {
				m.finishActionSection(section, *line.Current, assets)
			} else {
				m.finishActionSection(section, m.startActionSection(section, assets), assets)
			}
		}
	}
	for key, lane := range m.Action.Final {
		lane.Position[2] = 0 // The native commit helper clears z without storing it.
		switch key.Kind {
		case 1:
			if sp, outgoing := m.actionSprite(key); sp != nil {
				applySpriteLanes(sp, lane)
				if outgoing {
					m.Sprites.transitionSources[key.Index] = *sp
				}
			}
		case 2:
			if btn := m.Buttons.Get(key.Group, key.Index); btn != nil && key.Generation == btn.Generation {
				btn.VisualOffset[0] += int32(lane.Position[0])
				btn.VisualOffset[1] += int32(lane.Position[1])
				btn.VisualScale += int32(lane.Scale)
				btn.VisualRotation += int32(lane.Rotation[2])
				btn.Alpha = uint8(clampI32(int32(int16(btn.Alpha)+lane.Alpha), 0, 255))
			}
		case 3:
			m.Action.TextBase = m.Action.TextBase.add(lane)
		case 4:
			m.Action.NameBase = m.Action.NameBase.add(lane)
		}
	}
	clear(m.Action.Final)
	clear(m.Action.Frame)
	*bank = actionBank{}
}

func (m *Machine) finishActionSection(section actionSection, run runningAction, assets *Assets) {
	if run.Target.Kind == 0 {
		return
	}
	switch section.Kind {
	case 7, 9, 16, 17, 18, 19:
		return
	}
	if m.Action.Final == nil {
		m.Action.Final = make(map[actionTarget]actionLanes)
	}
	delta := m.actionDelta(section, &run, section.Duration, assets)
	for _, target := range [...]actionTarget{run.Target, run.Secondary} {
		if target.Kind != 0 {
			m.Action.Final[target] = m.Action.Final[target].add(delta)
		}
	}
}

func (m *Machine) evaluateAction(section actionSection, run *runningAction, assets *Assets) {
	if run.Target.Kind == 0 {
		return
	}
	if m.Action.Frame == nil {
		m.Action.Frame = make(map[actionTarget]actionLanes)
	}
	delta := m.actionDelta(section, run, min(section.Duration, m.TimeMS-run.StartedMS), assets)
	for _, target := range [...]actionTarget{run.Target, run.Secondary} {
		if target.Kind == 0 {
			continue
		}
		lane := m.Action.Frame[target]
		if section.Kind == 7 || section.Kind == 17 {
			lane.Shake = delta.Shake
		} else {
			lane = lane.add(delta)
		}
		m.Action.Frame[target] = lane
	}
}

func actionCurve(mode int32, elapsed, duration uint32) float32 {
	t := float32(elapsed) / float32(duration)
	next := min(uint64(duration), uint64(elapsed)+1)
	switch mode {
	case 1:
		return min(1, -0.55*float32(math.Log10(float64(uint64(duration)-next)/float64(duration))))
	case 2:
		return 1 - min(1, -0.8*float32(math.Log10(float64(next)/float64(duration))))
	case 3:
		return float32(math.Sin(float64(t) * (math.Pi / 2)))
	}
	return t
}

func biasedActionDelta(value int32, ratio float32) float32 {
	offset := float32(0.5)
	if value < 0 {
		offset = -offset
	}
	return float32(int32((float32(value) + offset) * ratio))
}

func (m *Machine) actionDelta(section actionSection, run *runningAction, elapsed uint32, assets *Assets) actionLanes {
	delta := actionLanes{}
	t := actionCurve(0, elapsed, section.Duration)
	a := section.Args
	switch section.Kind {
	case 5, 14, 15, 29:
		mode := int32(0)
		switch section.Kind {
		case 14:
			mode = 2
		case 15:
			mode = 1
		case 29:
			mode = 3
		}
		ratio := actionCurve(mode, elapsed, section.Duration)
		for i := range delta.Position {
			delta.Position[i] = biasedActionDelta(a[1+i], ratio)
		}
		width, height := float32(1280), float32(720)
		if m.Extended {
			width, height = 1920, 1080
		}
		delta.Position[0] *= float32(assets.Width) / width
		delta.Position[1] *= float32(assets.Height) / height
	case 6:
		delta.Position[0] = biasedActionDelta(int32(run.MoveDelta), actionCurve(a[2], elapsed, section.Duration))
	case 7:
		span := uint32(max(0, int32((1-t)*float32(a[2])))) + 1
		if a[1] == 1 || a[1] == 2 {
			delta.Shake[0] = float32(int32(uint32(m.Random.RandomEx())%span) - int32(span/2))
		}
		if a[1] == 0 || a[1] == 2 {
			delta.Shake[1] = float32(int32(uint32(m.Random.RandomEx())%span) - int32(span/2))
		}
	case 8:
		delta.Alpha = int16(float32(int16(a[1])) * t)
	case 10:
		for i := range delta.Rotation {
			delta.Rotation[i] = float32(a[i+1]) * t
		}
	case 11:
		delta.Scale = float32(a[1]) * t
	case 17:
		phase := float32(m.TimeMS-run.PeriodStartMS) / float32(max(1, a[3]))
		if phase > 1 {
			run.PeriodStartMS, phase = m.TimeMS, 1
		}
		angle := float32(int32(phase*360)) * math.Float32frombits(0x40490FD8) / 180
		amplitude := float32(a[2])
		if a[1] >= 2 {
			amplitude = float32(int32(amplitude * (1-t)))
		}
		offset := float32(int32(math.Sin(float64(angle)) * float64(amplitude)))
		if a[1] == 0 || a[1] == 2 {
			delta.Shake[1] = offset
		}
		if a[1] == 1 || a[1] == 3 {
			delta.Shake[0] = offset
		}
	case 20:
		delta.Scale = float32(a[2]) * actionCurve(a[1], elapsed, section.Duration)
	case 21:
		ratio := actionCurve(a[1], elapsed, section.Duration)
		for i := range delta.Rotation {
			delta.Rotation[i] = biasedActionDelta(a[i+2], ratio)
		}
	}
	return delta
}

func (m *Machine) actionVisual(key actionTarget) actionLanes {
	frame := m.Action.Frame[key]
	result := m.Action.Final[key].add(frame)
	result.Shake = frame.Shake
	return result
}

func applySpriteLanes(sp *Sprite, lane actionLanes) {
	sp.X += int32(lane.Position[0] + lane.Shake[0])
	sp.Y += int32(lane.Position[1] + lane.Shake[1])
	sp.Z += int32(lane.Position[2])
	sp.RotX += int32(lane.Rotation[0])
	sp.RotY += int32(lane.Rotation[1])
	sp.RotZ += int32(lane.Rotation[2])
	sp.ScaleX += int32(lane.Scale)
	sp.ScaleY += int32(lane.Scale)
	sp.Alpha = clampI32(int32(int16(sp.Alpha)+lane.Alpha), 0, 255)
}

func (m *Machine) SpriteVisual(slot int32, sprite *Sprite) Sprite {
	visual := *sprite
	key := actionTarget{Kind: 1, Index: slot, Generation: sprite.Generation}
	applySpriteLanes(&visual, m.actionVisual(key).add(sprite.Motion.sample(m.TimeMS)))
	if sprite.SheetPlaying {
		applySheetFrame(&visual, m.TimeMS)
	}
	return visual
}

func (m *Machine) ApplyButtonVisual(btn *Button, sprite *Sprite) {
	m.applyButtonLocalVisual(btn, sprite)
	if !btn.HasParentButton {
		return
	}
	parent := m.Buttons.Get(btn.Group, btn.ParentButton)
	if parent == nil || parent == btn {
		return
	}
	base := buttonGeometry(parent)
	m.applyButtonLocalVisual(parent, &base)
	localX, localY := sprite.X-btn.X, sprite.Y-btn.Y
	offset := btn.AttachmentOffset
	cx := parent.Width/2-btn.Width/2-offset[0]-localX
	cy := parent.Height/2-btn.Height/2-offset[1]-localY
	sprite.X = base.X + cx - int32(float32(cx)*float32(base.ScaleX)/100) + offset[0] + localX
	sprite.Y = base.Y + cy - int32(float32(cy)*float32(base.ScaleY)/100) + offset[1] + localY
	sprite.ScaleX, sprite.ScaleY, sprite.RotZ, sprite.Z = base.ScaleX, base.ScaleY, base.RotZ, base.Z
}

func (m *Machine) applyButtonLocalVisual(btn *Button, sprite *Sprite) {
	if btn.HasParentSprite {
		if parent := m.spriteAt(btn.ParentSprite); parent != nil {
			stacked := m.SpriteVisual(btn.ParentSprite, parent)
			sprite.X, sprite.Y = sprite.X+stacked.X, sprite.Y+stacked.Y
		}
	}
	sprite.X += btn.VisualOffset[0]
	sprite.Y += btn.VisualOffset[1]
	sprite.RotZ += btn.VisualRotation
	if btn.VisualScale != 0 {
		sprite.ScaleX, sprite.ScaleY = btn.VisualScale, btn.VisualScale
	}
	key := actionTarget{Kind: 2, Index: btn.Index, Group: btn.Group, Generation: btn.Generation}
	applySpriteLanes(sprite, m.actionVisual(key).add(btn.Motion.sample(m.TimeMS)))
}

func (m *Machine) ADVVisual(line TextLine) TextLine {
	return applyADVAction(line, m.advActionLane(false))
}

func (m *Machine) advActionLane(name bool) actionLanes {
	if name && m.Action.SeparateADVName {
		lane := m.actionVisual(actionTarget{Kind: 4})
		result := m.Action.NameBase.add(lane)
		result.Shake = lane.Shake
		return result
	}
	lane := m.actionVisual(actionTarget{Kind: 3})
	result := m.Action.TextBase.add(lane)
	result.Shake = lane.Shake
	return result
}

func applyADVAction(line TextLine, lane actionLanes) TextLine {
	line.X += int32(lane.Position[0] + lane.Shake[0])
	line.Y += int32(lane.Position[1] + lane.Shake[1])
	if lane.Scale != 0 {
		line.Size = max(1, line.Size*(100+int32(lane.Scale))/100)
		if line.ClipWidth > 0 {
			line.ClipWidth = max(1, line.ClipWidth*(100+int32(lane.Scale))/100)
		}
		for i := range line.RevealBands {
			band := &line.RevealBands[i]
			band.Left = int32(int64(band.Left)*(100+int64(lane.Scale))/100)
			band.Right = int32(int64(band.Right)*(100+int64(lane.Scale))/100)
		}
	}
	// PAL's action lane changes whole-sprite opacity. Keep the original
	// glyph colors immutable so fading text does not regenerate textures.
	line.Opacity = uint8(clampI32(255+int32(lane.Alpha),0,255))
	line.HasOpacity = true
	return line
}
