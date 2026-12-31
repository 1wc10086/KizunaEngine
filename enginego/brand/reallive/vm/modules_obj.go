package vm

// Graphics objects: management (60-62), creation (71/72), animation (73/74),
// properties and objEve* (81/82), getters (84/85) and ranges (90/91), ported
// from obj.rs. Modtype 2 addresses child objects: the first parameter is the
// parent.
//
// Property functions are organised as in the interpreter: base id n gives
// obj* at 1000+n, objEve* at 2000+n (immediate with the plain argument count,
// animated with duration, delay and curve appended), *Check at 3000+n,
// *Wait at 4000+n, *WaitC at 5000+n and *End at 6000+n.

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
	"kizuna/enginego/brand/reallive/vm/gfx"
)

// objTargets are the objects a command addresses, and where its own
// arguments start.
type objTargets struct {
	refs []gfx.ObjectRef
	args int
}

func objIsBg(module uint8) bool {
	switch module {
	case 62, 72, 74, 82, 85, 88, 91, 94:
		return true
	}
	return false
}

func objTargetRefs(m *Machine, command *format.Command, rangeTargets bool) (objTargets, error) {
	bg := objIsBg(command.Op.Module)
	child := command.Op.Modtype == 2
	at := 0
	var parent *int32
	if child {
		at = 1
		value, err := m.IntParam(command, 0)
		if err != nil {
			return objTargets{}, err
		}
		parent = &value
	}
	makeRef := func(buf int32) gfx.ObjectRef {
		if parent != nil {
			childBuf := buf
			return gfx.ObjectRef{Bg: bg, Buf: *parent, Child: &childBuf}
		}
		return gfx.ObjectRef{Bg: bg, Buf: buf}
	}
	var refs []gfx.ObjectRef
	if rangeTargets {
		minValue, err := m.IntParam(command, at)
		if err != nil {
			return objTargets{}, err
		}
		maxValue, err := m.IntParam(command, at+1)
		if err != nil {
			return objTargets{}, err
		}
		at += 2
		for buf := max(minValue, 0); buf <= min(maxValue, int32(gfx.ObjectCount-1)); buf++ {
			refs = append(refs, makeRef(buf))
		}
	} else {
		buf, err := m.IntParam(command, at)
		if err != nil {
			return objTargets{}, err
		}
		at++
		refs = []gfx.ObjectRef{makeRef(buf)}
	}
	return objTargets{refs: refs, args: at}, nil
}

// objGet is values[index] or 0.
func objGet(values []int32, index int) int32 {
	if index >= 0 && index < len(values) {
		return values[index]
	}
	return 0
}

func objBool(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

// objSub is a saturating uint64 subtraction.
func objSub(a, b uint64) uint64 {
	if b > a {
		return 0
	}
	return a - b
}

// objSaturatingMul is a saturating int32 multiplication.
func objSaturatingMul(a, b int32) int32 {
	value := int64(a) * int64(b)
	if value > 1<<31-1 {
		return 1<<31 - 1
	}
	if value < -(1 << 31) {
		return -(1 << 31)
	}
	return int32(value)
}

// objInts evaluates every parameter from `from` on as an integer.
func objInts(m *Machine, command *format.Command, from int) ([]int32, error) {
	return m.IntParamsFrom(command, from)
}

// objIntsLenient is objInts, skipping arguments that are not integers (text
// functions).
func objIntsLenient(m *Machine, command *format.Command, from int) ([]int32, error) {
	var out []int32
	for index := from; index < len(command.Params); index++ {
		value, err := m.IntParam(command, index)
		if err != nil {
			break
		}
		out = append(out, value)
	}
	return out, nil
}

// ---- property families ---------------------------------------------------------

type objPropertyOf func(index int) gfx.Property

func objPlain(kind gfx.PropertyKind) objPropertyOf {
	return func(int) gfx.Property { return gfx.Property{Kind: kind} }
}

func objIndexed(kind gfx.PropertyKind) objPropertyOf {
	return func(index int) gfx.Property { return gfx.Property{Kind: kind, Index: index} }
}

// objFamily maps a base id to (takes a repno, properties set in order).
func objFamily(base uint16) (bool, []objPropertyOf, bool) {
	plain := objPlain
	indexed := objIndexed
	switch base {
	case 0:
		return false, []objPropertyOf{plain(gfx.PropertyX), plain(gfx.PropertyY)}, true
	case 1:
		return false, []objPropertyOf{plain(gfx.PropertyX)}, true
	case 2:
		return false, []objPropertyOf{plain(gfx.PropertyY)}, true
	case 3:
		return false, []objPropertyOf{plain(gfx.PropertyAlpha)}, true
	case 4:
		return false, []objPropertyOf{plain(gfx.PropertyVisible)}, true
	case 6:
		return true, []objPropertyOf{indexed(gfx.PropertyAdjustX), indexed(gfx.PropertyAdjustY)}, true
	case 7:
		return true, []objPropertyOf{indexed(gfx.PropertyAdjustX)}, true
	case 8:
		return true, []objPropertyOf{indexed(gfx.PropertyAdjustY)}, true
	case 9:
		return false, []objPropertyOf{plain(gfx.PropertyMono)}, true
	case 10:
		return false, []objPropertyOf{plain(gfx.PropertyInvert)}, true
	case 11:
		return false, []objPropertyOf{plain(gfx.PropertyLight)}, true
	case 12:
		return false, []objPropertyOf{
			plain(gfx.PropertyTintR), plain(gfx.PropertyTintG), plain(gfx.PropertyTintB),
		}, true
	case 13:
		return false, []objPropertyOf{plain(gfx.PropertyTintR)}, true
	case 14:
		return false, []objPropertyOf{plain(gfx.PropertyTintG)}, true
	case 15:
		return false, []objPropertyOf{plain(gfx.PropertyTintB)}, true
	case 16:
		return false, []objPropertyOf{
			plain(gfx.PropertyColR), plain(gfx.PropertyColG),
			plain(gfx.PropertyColB), plain(gfx.PropertyColLevel),
		}, true
	case 17:
		return false, []objPropertyOf{plain(gfx.PropertyColR)}, true
	case 18:
		return false, []objPropertyOf{plain(gfx.PropertyColG)}, true
	case 19:
		return false, []objPropertyOf{plain(gfx.PropertyColB)}, true
	case 20:
		return false, []objPropertyOf{plain(gfx.PropertyColLevel)}, true
	case 34:
		return false, []objPropertyOf{
			plain(gfx.PropertyClipX), plain(gfx.PropertyClipY),
			plain(gfx.PropertyClipW), plain(gfx.PropertyClipH),
		}, true
	case 35, 5:
		return false, []objPropertyOf{
			plain(gfx.PropertyClipX), plain(gfx.PropertyClipY),
			plain(gfx.PropertyClipRight), plain(gfx.PropertyClipBottom),
		}, true
	case 36:
		return false, []objPropertyOf{plain(gfx.PropertyAdjustVert)}, true
	case 70, 72:
		return false, []objPropertyOf{
			plain(gfx.PropertyOwnClipX), plain(gfx.PropertyOwnClipY),
			plain(gfx.PropertyOwnClipRight), plain(gfx.PropertyOwnClipBottom),
		}, true
	case 71:
		return false, []objPropertyOf{
			plain(gfx.PropertyOwnClipX), plain(gfx.PropertyOwnClipY),
			plain(gfx.PropertyOwnClipW), plain(gfx.PropertyOwnClipH),
		}, true
	case 40:
		return true, []objPropertyOf{indexed(gfx.PropertyAdjustAlpha)}, true
	case 46:
		return false, []objPropertyOf{plain(gfx.PropertyWidth), plain(gfx.PropertyHeight)}, true
	case 47:
		return false, []objPropertyOf{plain(gfx.PropertyWidth)}, true
	case 48:
		return false, []objPropertyOf{plain(gfx.PropertyHeight)}, true
	case 49:
		return false, []objPropertyOf{plain(gfx.PropertyRotation)}, true
	case 50:
		return false, []objPropertyOf{plain(gfx.PropertyRepOriginX), plain(gfx.PropertyRepOriginY)}, true
	case 51:
		return false, []objPropertyOf{plain(gfx.PropertyRepOriginX)}, true
	case 52:
		return false, []objPropertyOf{plain(gfx.PropertyRepOriginY)}, true
	case 53:
		return false, []objPropertyOf{plain(gfx.PropertyOriginX), plain(gfx.PropertyOriginY)}, true
	case 54:
		return false, []objPropertyOf{plain(gfx.PropertyOriginX)}, true
	case 55:
		return false, []objPropertyOf{plain(gfx.PropertyOriginY)}, true
	case 61:
		return false, []objPropertyOf{plain(gfx.PropertyHqWidth), plain(gfx.PropertyHqHeight)}, true
	case 62:
		return false, []objPropertyOf{plain(gfx.PropertyHqWidth)}, true
	case 63:
		return false, []objPropertyOf{plain(gfx.PropertyHqHeight)}, true
	}
	return false, nil, false
}

// objSplitFamily splits values into (repno, property values, animation tail).
func objSplitFamily(repno bool, count int, values []int32) (int, []int32, []int32, error) {
	skip := 0
	if repno {
		skip = 1
	}
	if len(values) < skip+count {
		return 0, nil, nil, fmt.Errorf("reallive: expected %d arguments, got %d", skip+count, len(values))
	}
	index := 0
	if repno {
		index = int(clamp(values[0], 0, 7))
	}
	props := values[skip : skip+count]
	tail := values[skip+count:]
	return index, props, tail, nil
}

func objSetFamily(m *Machine, t objTargets, base uint16, values []int32) error {
	repno, props, ok := objFamily(base)
	if !ok {
		return fmt.Errorf("reallive: no property family %d", base)
	}
	index, propValues, _, err := objSplitFamily(repno, len(props), values)
	if err != nil {
		return err
	}
	for _, r := range t.refs {
		object, err := m.Sys.Gfx.ObjectMut(r)
		if err != nil {
			return err
		}
		for i, property := range props {
			property(index).Set(&object.Params, propValues[i])
		}
	}
	return nil
}

func objAnimateFamily(m *Machine, t objTargets, base uint16, values []int32) error {
	repno, props, ok := objFamily(base)
	if !ok {
		return fmt.Errorf("reallive: no property family %d", base)
	}
	index, propValues, tail, err := objSplitFamily(repno, len(props), values)
	if err != nil {
		return err
	}
	if len(tail) == 0 {
		return objSetFamily(m, t, base, values)
	}
	now := m.Sys.Now()
	duration := objGet(tail, 0)
	delay := objGet(tail, 1)
	curve := objGet(tail, 2)
	repnoValue := int32(-1)
	if repno {
		repnoValue = int32(index)
	}
	var repnoArg *int32
	if repno {
		repnoArg = &repnoValue
	}
	for _, r := range t.refs {
		object, err := m.Sys.Gfx.ObjectMut(r)
		if err != nil {
			return err
		}
		targets := make([]gfx.MutatorTarget, 0, len(props))
		for i, property := range props {
			p := property(index)
			targets = append(targets, gfx.MutatorTarget{
				Property: p,
				From:     p.Get(&object.Params),
				To:       propValues[i],
			})
		}
		// A new animation of the same property replaces the old one.
		object.EndMutators(int32(base), repnoArg)
		object.Mutators = append(object.Mutators, gfx.Mutator{
			ID:       int32(base),
			Repno:    repnoValue,
			Targets:  targets,
			Start:    now,
			Duration: duration,
			Delay:    delay,
			Curve:    curve,
		})
	}
	return nil
}

// objDisplayMutators builds the mutators of objEveDisplay from an #OBJDISP
// style description: fade, slide, spin, stretch and a damped vertical wave,
// all at once.
func objDisplayMutators(object *gfx.Object, display bool, duration, delay int32, now uint64, spec []int32) []gfx.Mutator {
	get := func(i int) int32 { return objGet(spec, i) }
	p := &object.Params
	tr, mv := get(1), get(2)
	dx, dy := get(3), get(4)
	rotate, turns := get(5), get(6)
	scaleX, percentX, scaleY, percentY := get(7), get(8), get(9), get(10)
	sin, sinLen, sinCount := get(11), get(12), get(13)
	// (value when hidden, value when shown)
	span := func(hidden, shown int32) (int32, int32) {
		if display {
			return hidden, shown
		}
		return shown, hidden
	}
	targets := []gfx.MutatorTarget{
		{Property: gfx.Property{Kind: gfx.PropertyVisible}, From: 1, To: objBool(display)},
	}
	if tr != 0 {
		from, to := span(0, 255)
		targets = append(targets, gfx.MutatorTarget{Property: gfx.Property{Kind: gfx.PropertyAlpha}, From: from, To: to})
	}
	if mv != 0 {
		x, y := p.X+dx, p.Y+dy
		if display {
			x, y = p.X-dx, p.Y-dy
		}
		fromX, fromY, toX, toY := p.X, p.Y, x, y
		if display {
			fromX, fromY, toX, toY = x, y, p.X, p.Y
		}
		targets = append(targets,
			gfx.MutatorTarget{Property: gfx.Property{Kind: gfx.PropertyX}, From: fromX, To: toX},
			gfx.MutatorTarget{Property: gfx.Property{Kind: gfx.PropertyY}, From: fromY, To: toY})
	}
	if rotate != 0 {
		from, to := span(p.Rotation-3600*turns, p.Rotation)
		targets = append(targets, gfx.MutatorTarget{Property: gfx.Property{Kind: gfx.PropertyRotation}, From: from, To: to})
	}
	if scaleX != 0 {
		from, to := span(percentX, p.Width)
		targets = append(targets, gfx.MutatorTarget{Property: gfx.Property{Kind: gfx.PropertyWidth}, From: from, To: to})
	}
	if scaleY != 0 {
		from, to := span(percentY, p.Height)
		targets = append(targets, gfx.MutatorTarget{Property: gfx.Property{Kind: gfx.PropertyHeight}, From: from, To: to})
	}
	mutators := []gfx.Mutator{{
		ID:       4,
		Repno:    -1,
		Targets:  targets,
		Start:    now,
		Duration: duration,
		Delay:    delay,
	}}
	if sin != 0 && sinLen != 0 {
		mutators = append(mutators, gfx.Mutator{
			ID:    4,
			Repno: -1,
			Targets: []gfx.MutatorTarget{{
				Property: gfx.Property{Kind: gfx.PropertyAdjustVert},
				From:     sinLen,
				To:       max(sinCount, 1),
			}},
			Start:    now,
			Duration: duration,
			Delay:    delay,
			Curve:    gfx.CurveWave,
		})
	}
	return mutators
}

func objEveDisplay(m *Machine, t objTargets, values []int32) error {
	display := objGet(values, 0) != 0
	if len(values) <= 1 {
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return err
			}
			object.Params.Visible = display
		}
		return nil
	}
	duration := objGet(values, 1)
	delay := objGet(values, 2)
	var spec []int32
	if len(values) == 4 {
		// Overload 1: a preset from #OBJDISP.nnn.
		exe := m.Gameexe
		if exe == nil {
			exe = m.Sys.Gameexe
		}
		if exe != nil {
			spec = exe.Ints(fmt.Sprintf("OBJDISP.%03d", values[3]))
		}
	} else {
		spec = values[3:]
	}
	now := m.Sys.Now()
	for _, r := range t.refs {
		object, err := m.Sys.Gfx.ObjectMut(r)
		if err != nil {
			return err
		}
		object.EndMutators(4, nil)
		object.Mutators = append(object.Mutators, objDisplayMutators(object, display, duration, delay, now, spec)...)
	}
	return nil
}

// objMutatorWait waits until the given objects have finished a mutator family
// (or all animations, for id nil).
type objMutatorWait struct {
	refs      []gfx.ObjectRef
	id        *int32
	repno     *int32
	clickable bool
}

func (w *objMutatorWait) Name() string { return "object wait" }

func (w *objMutatorWait) busy(m *Machine) bool {
	for _, r := range w.refs {
		object := m.Sys.Gfx.Object(r)
		if object == nil {
			continue
		}
		if w.id != nil {
			if object.HasMutator(*w.id, w.repno) {
				return true
			}
		} else if object.IsAnimating() {
			return true
		}
	}
	return false
}

func (w *objMutatorWait) finish(m *Machine) {
	for _, r := range w.refs {
		object := m.Sys.Gfx.Object(r)
		if object == nil {
			continue
		}
		if w.id != nil {
			object.EndMutators(*w.id, w.repno)
		} else if object.Animation != nil {
			// Jumping the start to 0 makes every frame look long finished.
			object.Animation.Start = 0
		}
	}
}

func (w *objMutatorWait) Step(m *Machine) (bool, error) {
	skip := m.Sys.ShouldFastForward()
	if w.clickable {
		if _, ok := m.Sys.Input.TakeClick(); ok {
			skip = true
		}
	}
	if skip {
		w.finish(m)
		return true, nil
	}
	return !w.busy(m), nil
}

// objPropertyFunction handles the numbered property families (kind 1..6).
// It reports whether the opcode belonged to one.
func objPropertyFunction(m *Machine, command *format.Command, t objTargets) (bool, error) {
	opcode := command.Op.Opcode
	kind := int32(opcode / 1000)
	base := opcode % 1000
	event := base >= 200 && base <= 216
	repno, _, hasFamily := objFamily(base)
	if kind < 1 || kind > 6 || (!hasFamily && base != 4 && base != 21 && !event) {
		return false, nil
	}
	if (base == 21 || event) && (kind < 3 || kind > 6) {
		return false, nil
	}
	// objRectEria / objBoxEria themselves also clear, and take shorter forms.
	if kind == 1 {
		switch base {
		case 5, 34, 35, 70, 71, 72:
			return false, nil
		}
	}
	values, err := objInts(m, command, t.args)
	if err != nil {
		return true, err
	}
	var repnoArg *int32
	if repno && len(values) > 0 {
		value := values[0]
		repnoArg = &value
	}
	// *EVE_ALLEVE_*: every running animation of the object.
	var id int32
	switch {
	case base == 21:
		id = gfx.AllMutators
	case event:
		id = 2000 + int32(base)
	default:
		id = int32(base)
	}
	switch kind {
	case 1:
		return true, objSetFamily(m, t, base, values)
	case 2:
		if base == 4 {
			return true, objEveDisplay(m, t, values)
		}
		return true, objAnimateFamily(m, t, base, values)
	case 3:
		running := false
		for _, r := range t.refs {
			if object := m.Sys.Gfx.Object(r); object != nil && object.HasMutator(id, repnoArg) {
				running = true
				break
			}
		}
		m.Store = objBool(running)
	case 4, 5:
		m.PushLongOp(&objMutatorWait{
			refs:      append([]gfx.ObjectRef(nil), t.refs...),
			id:        &id,
			repno:     repnoArg,
			clickable: kind == 5,
		})
	default:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return true, err
			}
			object.EndMutators(id, repnoArg)
		}
	}
	return true, nil
}

func objGrpRect(values []int32) format.Rect {
	return format.RectFromCorners(objGet(values, 0), objGet(values, 1), objGet(values, 2), objGet(values, 3))
}

// objProperties executes modules 81/82 and ranges 90/91.
func objProperties(m *Machine, command *format.Command) (Next, error) {
	module := command.Op.Module
	rangeTargets := module == 90 || module == 91 || module == 93 || module == 94
	// OBJFRONTADD(S) / OBJBACKADD(S) (87, 88, 93, 94): add to the value;
	// their 12xx functions stop object events where they are.
	if module == 87 || module == 88 || module == 93 || module == 94 {
		t, err := objTargetRefs(m, command, rangeTargets)
		if err != nil {
			return NextAdvance, err
		}
		return objAddOrStop(m, command, t)
	}
	t, err := objTargetRefs(m, command, rangeTargets)
	if err != nil {
		return NextAdvance, err
	}
	handled, err := objPropertyFunction(m, command, t)
	if err != nil {
		return NextAdvance, err
	}
	if handled {
		return NextAdvance, nil
	}
	v, err := objIntsLenient(m, command, t.args)
	if err != nil {
		return NextAdvance, err
	}
	get := func(i int) int32 { return objGet(v, i) }
	opcode := command.Op.Opcode
	if opcode >= 2200 && opcode <= 2216 {
		if err := objObjectEvent(m, t, opcode, v); err != nil {
			return NextAdvance, err
		}
		return NextAdvance, nil
	}
	switch opcode {
	case 1005:
		switch {
		case len(v) >= 4:
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				rect := objGrpRect(v)
				object.Params.Clip = &rect
			}
		case len(v) == 0:
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				object.Params.Clip = nil
			}
		default:
			return m.Unimplemented(command)
		}
	case 1034:
		if len(v) == 0 {
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				object.Params.Clip = nil
			}
		} else {
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				rect := format.NewRect(get(0), get(1), get(2), get(3))
				object.Params.Clip = &rect
			}
		}
	case 1035:
		switch {
		case len(v) == 0:
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				object.Params.Clip = nil
			}
		case len(v) >= 4:
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				rect := objGrpRect(v)
				object.Params.Clip = &rect
			}
		default:
			for _, r := range t.refs {
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				rect := format.RectFromCorners(0, 0, get(0), get(1))
				object.Params.Clip = &rect
			}
		}
	case 1021:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Composite = get(0)
		}
	case 1022:
		area := format.NewRect(0, 0, m.Sys.Gfx.Width, m.Sys.Gfx.Height)
		if len(v) >= 4 {
			area = objGrpRect(v)
		}
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if object.Data != nil && object.Data.Kind == gfx.ObjectDataRect {
				object.Data.Rect = area
			}
		}
	case 1023:
		area := format.NewRect(0, 0, m.Sys.Gfx.Width, m.Sys.Gfx.Height)
		if len(v) >= 4 {
			area = format.NewRect(get(0), get(1), get(2), get(3))
		}
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if object.Data != nil && object.Data.Kind == gfx.ObjectDataRect {
				object.Data.Rect = area
			}
		}
	case 1024:
		text := ""
		if len(command.Params) > t.args {
			text, err = m.StrParam(command, t.args)
			if err != nil {
				return NextAdvance, err
			}
		}
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Text.Text = text
		}
	case 1025:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			text := &object.Params.Text
			text.Size = get(0)
			text.XSpace = get(1)
			text.YSpace = get(2)
			text.CharCount = get(3)
			text.Colour = get(4)
			text.Shadow = -1
			if len(v) > 5 {
				text.Shadow = v[5]
			}
		}
	case 1026:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.ZLayer = get(0)
		}
	case 1027:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.ZDepth = get(0)
		}
	case 1028:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.ScrollRate = [2]int32{get(0), get(1)}
		}
	case 1029:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.ScrollRate[0] = get(0)
		}
	case 1030:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.ScrollRate[1] = get(0)
		}
	case 1031:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			d := &object.Params.Drift
			d.Count = get(0)
			d.UseAnimation = get(1)
			d.StartPattern = get(2)
			d.EndPattern = get(3)
			d.AnimationTime = get(4)
			d.YTime = get(5)
			d.Period = get(6)
			d.Amplitude = get(7)
			d.UseDrift = get(8)
			d.Unknown = get(9)
			d.DriftSpeed = get(10)
			if len(v) >= 15 {
				d.Area = objGrpRect(v[11:15])
			}
		}
	case 1032:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.ZOrder = get(0)
		}
	case 1033:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.QuarterView = get(0)
		}
	case 1037:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Digits.Value = get(0)
		}
	case 1038:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			d := &object.Params.Digits
			d.Digits = get(0)
			d.Zero = get(1)
			d.Sign = get(2)
			d.Pack = get(3)
			d.Space = get(4)
		}
	case 1039:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Pattern = get(0)
		}
	// objAdjustAll(x, y) / X / Y: every repno's offset.
	case 1041:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.AdjustX = [8]int32{}
			object.Params.AdjustY = [8]int32{}
			object.Params.AdjustX[0] = get(0)
			object.Params.AdjustY[0] = get(1)
		}
	case 1042:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.AdjustX = [8]int32{}
			object.Params.AdjustX[0] = get(0)
		}
	case 1043:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.AdjustY = [8]int32{}
			object.Params.AdjustY[0] = get(0)
		}
	// OBJFRONTSET_ALLREPTR(alpha): every repno's alpha.
	case 1044:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			for i := range object.Params.AdjustAlpha {
				object.Params.AdjustAlpha[i] = get(0)
			}
		}
	// OBJFRONTSET_GANPATNO(set, pattern): show one GAN frame.
	case 1045:
		now := m.Sys.Now()
		set := get(0)
		pattern := get(1)
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if object.Data != nil && object.Data.Kind == gfx.ObjectDataGan && object.Data.Gan != nil {
				var offset int64
				if frames := object.Data.Gan.Set(set); frames != nil {
					for i, frame := range frames {
						if int32(i) >= pattern {
							break
						}
						offset += int64(max(frame.Time, 1))
					}
				}
				object.Animation = &gfx.Animation{
					Start:     objSub(now, uint64(offset)),
					After:     gfx.AfterStop,
					Parameter: set,
				}
			}
		}
		// Frozen on that frame.
		for _, r := range t.refs {
			if !r.Bg && r.Child == nil && r.Buf >= 0 {
				m.Sys.Gfx.PauseAnimation(int(r.Buf), now)
			}
		}
	// OBJFRONTSET_WEATHER_REPCNT(count) / _WEATHERPARAM_TYPEB(...)
	case 1057:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Drift.Count = get(0)
		}
	case 1059:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			d := &object.Params.Drift
			d.Count = get(0)
			d.UseAnimation = get(1)
			d.StartPattern = get(2)
			d.EndPattern = get(3)
			d.AnimationTime = get(4)
			d.YTime = get(5)
			d.Period = get(6)
			d.Amplitude = get(7)
			if len(v) >= 17 {
				d.Area = format.RectFromCorners(get(13), get(14), get(15), get(16))
			}
		}
	// OBJFRONTSET_FILTER_MOD / _MMX_USE / _QUAKE_USE: rendering switches of
	// the original with no counterpart here.
	case 1060, 1073, 1074:
	// OBJFRONTSET_BTNOFF / _BTNPUSHKEEP / _BTNACTIONNO
	case 1065:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Button.IsButton = 0
		}
	case 1067:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if get(0) != 0 {
				object.Params.Button.State = 2
			} else {
				object.Params.Button.State = 0
			}
		}
	case 1068:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Button.Action = get(0)
		}
	// OBJFRONTSET_ERIA / _OWNERIA / _BOXOWNERIA(x1, y1, x2, y2),
	// _RECTOWNERIA(x, y, w, h); no arguments clear.
	case 1072:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if len(v) == 0 {
				object.Params.OwnClip = nil
			} else {
				rect := objGrpRect(v)
				object.Params.OwnClip = &rect
			}
		}
	// OBJFRONTSET_GAN_CUTNO_REP(n): the pattern offset of a GAN object.
	case 1058:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Pattern = get(0)
		}
	case 1056:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			for i := range object.Params.Fade {
				if i < len(v) {
					object.Params.Fade[i] = v[i]
				}
			}
		}
	case 1064:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			b := &object.Params.Button
			b.IsButton = 1
			b.Action = get(0)
			b.SE = get(1)
			b.Group = get(2)
			b.Number = get(3)
		}
	case 1066:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Params.Button.State = get(0)
		}
	case 1070:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if len(v) == 0 {
				object.Params.OwnClip = nil
			} else {
				rect := objGrpRect(v)
				object.Params.OwnClip = &rect
			}
		}
	case 1071:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			if len(v) == 0 {
				object.Params.OwnClip = nil
			} else {
				rect := format.NewRect(get(0), get(1), get(2), get(3))
				object.Params.OwnClip = &rect
			}
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// objAddOrStop handles OBJFRONTADD* (base ids 0..2, 6..8, 36): add to the
// properties; OBJFRONTEVE_*_STOP (1200..1216): stop an object event where it
// is.
func objAddOrStop(m *Machine, command *format.Command, t objTargets) (Next, error) {
	opcode := command.Op.Opcode
	values, err := objInts(m, command, t.args)
	if err != nil {
		return NextAdvance, err
	}
	if opcode >= 1200 && opcode <= 1216 {
		id := 2000 + int32(opcode-1000)
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			kept := object.Mutators[:0]
			for _, mutator := range object.Mutators {
				if mutator.ID != id {
					kept = append(kept, mutator)
				}
			}
			object.Mutators = kept
		}
		return NextAdvance, nil
	}
	base := opcode % 1000
	repno, props, ok := objFamily(base)
	if !ok || opcode >= 2000 {
		return m.Unimplemented(command)
	}
	index, deltas, _, err := objSplitFamily(repno, len(props), values)
	if err != nil {
		return NextAdvance, err
	}
	for _, r := range t.refs {
		object, err := m.Sys.Gfx.ObjectMut(r)
		if err != nil {
			return NextAdvance, err
		}
		for i, property := range props {
			p := property(index)
			p.Set(&object.Params, p.Get(&object.Params)+deltas[i])
		}
	}
	return NextAdvance, nil
}

// objMove is one animated property of an object event: amplitude around the
// property's current value.
type objMove struct {
	property  gfx.Property
	amplitude int32
}

// objObjectEvent handles OBJFRONTEVE_JUMP, _QUAKE*, _FLUSH*, _BLINK* and
// _REPEAT* (2200..2216): damped oscillations of a property around its current
// value. The arguments start with (time, delay); the bound and direction modes
// are not modelled.
func objObjectEvent(m *Machine, t objTargets, opcode uint16, v []int32) error {
	get := func(i int) int32 { return objGet(v, i) }
	time := get(0)
	delay := get(1)
	var moves []objMove
	var count int32
	flash := false
	switch opcode {
	case 2200:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyAdjustY, Index: 7}, -get(2)}}
		count, flash = get(3), true
	case 2201, 2202:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyAdjustX, Index: 7}, get(2)},
			{gfx.Property{Kind: gfx.PropertyAdjustY, Index: 7}, get(3)},
		}
		count = get(4)
	case 2203:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyWidth}, get(2)},
			{gfx.Property{Kind: gfx.PropertyHeight}, get(3)},
		}
		count = get(4)
	case 2204:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyHqWidth}, get(2)},
			{gfx.Property{Kind: gfx.PropertyHqHeight}, get(3)},
		}
		count = get(4)
	case 2205:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyRotation}, get(2)}}
		count = get(3)
	case 2206:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyTintR}, get(2)},
			{gfx.Property{Kind: gfx.PropertyTintG}, get(3)},
			{gfx.Property{Kind: gfx.PropertyTintB}, get(4)},
		}
		count, flash = get(5), true
	case 2207:
		colour := [3]int32{get(2), get(3), get(4)}
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return err
			}
			object.Params.Colour[0] = colour[0]
			object.Params.Colour[1] = colour[1]
			object.Params.Colour[2] = colour[2]
		}
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyColLevel}, 255}}
		count, flash = get(5), true
	case 2208:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyInvert}, 255}}
		count, flash = get(2), true
	case 2209:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyAlpha}, get(2)}}
		count, flash = get(3), true
	// BLINK_PAL / _COL / _REVERSE / _TR: on and off, undamped.
	case 2210:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyTintR}, get(2)},
			{gfx.Property{Kind: gfx.PropertyTintG}, get(3)},
			{gfx.Property{Kind: gfx.PropertyTintB}, get(4)},
		}
		count, flash = get(5), true
	case 2211:
		colour := [3]int32{get(2), get(3), get(4)}
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return err
			}
			object.Params.Colour[0] = colour[0]
			object.Params.Colour[1] = colour[1]
			object.Params.Colour[2] = colour[2]
		}
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyColLevel}, 255}}
		count, flash = get(5), true
	case 2212:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyInvert}, 255}}
		count, flash = get(2), true
	case 2213:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyAlpha}, get(2)}}
		count, flash = get(3), true
	// REPEAT_MOVE / _ROTATE / _SCALE: out and back, again and again.
	case 2214:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyAdjustX, Index: 7}, get(2)},
			{gfx.Property{Kind: gfx.PropertyAdjustY, Index: 7}, get(3)},
		}
		count = get(4)
	case 2215:
		moves = []objMove{{gfx.Property{Kind: gfx.PropertyRotation}, get(2)}}
		count = get(3)
	default:
		moves = []objMove{
			{gfx.Property{Kind: gfx.PropertyWidth}, get(2)},
			{gfx.Property{Kind: gfx.PropertyHeight}, get(3)},
		}
		count = get(4)
	}
	now := m.Sys.Now()
	id := int32(opcode)
	blinkOrRepeat := opcode >= 2210
	// A count of 0 repeats (practically) for ever.
	if blinkOrRepeat && count <= 0 {
		count = 100000
	} else if count < 1 {
		count = 1
	}
	var curve int32
	switch {
	case opcode >= 2210 && opcode <= 2213:
		curve = gfx.CurveBlink
	case opcode >= 2214 && opcode <= 2216:
		curve = gfx.CurveRepeat
	case flash:
		curve = gfx.CurveFlash
	default:
		curve = gfx.CurveWaveAround
	}
	curve += count
	// Blinks and repeats take `time` per cycle.
	if blinkOrRepeat {
		time = objSaturatingMul(time, count)
	}
	for _, r := range t.refs {
		object, err := m.Sys.Gfx.ObjectMut(r)
		if err != nil {
			return err
		}
		object.EndMutators(id, nil)
		targets := make([]gfx.MutatorTarget, 0, len(moves))
		for _, move := range moves {
			base := move.property.Get(&object.Params)
			// Flashes and blinks towards a value: the amplitude is the
			// distance.
			amplitude := move.amplitude
			if flash && move.property.Kind != gfx.PropertyAdjustY {
				amplitude -= base
			}
			targets = append(targets, gfx.MutatorTarget{Property: move.property, From: base, To: amplitude})
		}
		object.Mutators = append(object.Mutators, gfx.Mutator{
			ID:       id,
			Repno:    -1,
			Targets:  targets,
			Start:    now,
			Duration: time,
			Delay:    delay,
			Curve:    curve,
		})
	}
	return nil
}

// ---- creation -------------------------------------------------------------------

// objLoadGan parses a GAN resource into the reduced object-model form.
func objLoadGan(m *Machine, name string) (*gfx.Gan, error) {
	data, ok := m.Sys.Resources.Read(format.KindGan, name)
	if !ok {
		return nil, fmt.Errorf("reallive: GAN file %q not found", name)
	}
	gan, err := format.DecodeGAN(data)
	if err != nil {
		return nil, err
	}
	sets := make([]gfx.GanSet, len(gan.Sets))
	for i, frames := range gan.Sets {
		set := make(gfx.GanSet, len(frames))
		for j, frame := range frames {
			set[j] = gfx.GanFrame{
				Pattern: frame.Pattern,
				X:       frame.X,
				Y:       frame.Y,
				Alpha:   frame.Alpha,
				Time:    frame.Time,
			}
		}
		sets[i] = set
	}
	return &gfx.Gan{Sets: sets}, nil
}

// objInstall replaces an object's contents; its parameters stay (scripts may
// set them before loading).
func objInstall(m *Machine, r gfx.ObjectRef, data gfx.ObjectData) (*gfx.Object, error) {
	object, err := m.Sys.Gfx.ObjectMut(r)
	if err != nil {
		return nil, err
	}
	object.Data = &data
	object.Animation = nil
	object.Mutators = nil
	return object, nil
}

// objCommonArgs applies the optional visible, x, y, pattern arguments.
func objCommonArgs(object *gfx.Object, v []int32, withPattern bool) {
	if len(v) > 0 {
		object.Params.Visible = v[0] != 0
	}
	if len(v) >= 3 {
		object.Params.X = v[1]
		object.Params.Y = v[2]
	}
	if withPattern && len(v) > 3 {
		object.Params.Pattern = v[3]
	}
}

func objCreation(m *Machine, command *format.Command) (Next, error) {
	t, err := objTargetRefs(m, command, false)
	if err != nil {
		return NextAdvance, err
	}
	r := t.refs[0]
	a := t.args
	opcode := command.Op.Opcode
	switch {
	case (opcode >= 1000 && opcode <= 1002) || opcode == 1300 || opcode == 1400:
		name, err := m.StrParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		v, err := objIntsLenient(m, command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		image, ok := m.Sys.LoadImage(name)
		if !ok {
			return NextAdvance, fmt.Errorf("reallive: image %q not found", name)
		}
		kind := gfx.ObjectDataFile
		switch opcode {
		case 1300:
			kind = gfx.ObjectDataDrift
		case 1400:
			kind = gfx.ObjectDataDigits
		}
		object, err := objInstall(m, r, gfx.ObjectData{Kind: kind, Name: name, Image: image})
		if err != nil {
			return NextAdvance, err
		}
		objCommonArgs(object, v, opcode < 1300)
	case opcode == 1005:
		// LOADTHUMBNAIL(slot): the picture saved with a game. The save store
		// belongs to the host, so the object is the reference's empty
		// fallback.
		slot, err := m.IntParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		data := gfx.ObjectData{
			Kind:  gfx.ObjectDataFile,
			Name:  fmt.Sprintf("#thumbnail%d", slot),
			Image: format.Image{Width: 1, Height: 1, Pixels: make([]byte, 4)},
		}
		if _, err := objInstall(m, r, data); err != nil {
			return NextAdvance, err
		}
	// objOfFileGan; LOADGANCOPYPARAM (1004) keeps the parameters too, as
	// every load does here.
	case opcode == 1003 || opcode == 1004:
		imageName, err := m.StrParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		ganName, err := m.StrParam(command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		v, err := objIntsLenient(m, command, a+2)
		if err != nil {
			return NextAdvance, err
		}
		image, ok := m.Sys.LoadImage(imageName)
		if !ok {
			return NextAdvance, fmt.Errorf("reallive: image %q not found", imageName)
		}
		gan, err := objLoadGan(m, ganName)
		if err != nil {
			return NextAdvance, err
		}
		object, err := objInstall(m, r, gfx.ObjectData{
			Kind:    gfx.ObjectDataGan,
			Name:    imageName,
			Image:   image,
			GanName: ganName,
			Gan:     gan,
		})
		if err != nil {
			return NextAdvance, err
		}
		objCommonArgs(object, v, true)
	case opcode == 1100 || opcode == 1101:
		v, err := objIntsLenient(m, command, a)
		if err != nil {
			return NextAdvance, err
		}
		area := format.NewRect(0, 0, m.Sys.Gfx.Width, m.Sys.Gfx.Height)
		switch {
		case len(v) == 0 || len(v) == 1:
		case (len(v) == 2 || len(v) == 3) && opcode == 1101:
			area = format.NewRect(v[0], v[1], m.Sys.Gfx.Width, m.Sys.Gfx.Height)
		case opcode == 1100:
			area = objGrpRect(v)
		default:
			area = format.NewRect(objGet(v, 0), objGet(v, 1), objGet(v, 2), objGet(v, 3))
		}
		object, err := objInstall(m, r, gfx.ObjectData{Kind: gfx.ObjectDataRect, Rect: area})
		if err != nil {
			return NextAdvance, err
		}
		if len(v) > 4 {
			object.Params.Visible = v[4] != 0
		}
	case opcode == 1200:
		text, err := m.StrParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		v, err := objIntsLenient(m, command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		object, err := objInstall(m, r, gfx.ObjectData{Kind: gfx.ObjectDataText})
		if err != nil {
			return NextAdvance, err
		}
		object.Params.Text.Text = text
		objCommonArgs(object, v, false)
	case opcode == 1500:
		v, err := objIntsLenient(m, command, a)
		if err != nil {
			return NextAdvance, err
		}
		count := int(clamp(objGet(v, 0), 0, int32(gfx.ObjectCount)))
		// The file names after the count are not used.
		var rest []int32
		for index := a + 3; index < len(command.Params); index++ {
			value, err := m.IntParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			rest = append(rest, value)
		}
		if count < 1 {
			count = 1
		}
		object, err := objInstall(m, r, gfx.ObjectData{
			Kind:     gfx.ObjectDataParent,
			Children: make([]*gfx.Object, count),
		})
		if err != nil {
			return NextAdvance, err
		}
		object.Params.Visible = len(rest) == 0 || rest[0] != 0
		if len(rest) >= 3 {
			object.Params.X = rest[1]
			object.Params.Y = rest[2]
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// ---- animation (73/74) ------------------------------------------------------------

// objSameRef compares object references by value (the child is a pointer).
func objSameRef(a, b gfx.ObjectRef) bool {
	if a.Bg != b.Bg || a.Buf != b.Buf {
		return false
	}
	if a.Child == nil || b.Child == nil {
		return a.Child == nil && b.Child == nil
	}
	return *a.Child == *b.Child
}

func objAnimation(m *Machine, command *format.Command) (Next, error) {
	opcode := command.Op.Opcode
	now := m.Sys.Now()
	// The *ALL forms (100..106): every object of the layer.
	if opcode >= 100 && opcode <= 106 && opcode != 104 {
		g := m.Sys.Gfx
		var objects []int
		for index := 0; index < gfx.ObjectCount; index++ {
			if g.FG[index] != nil {
				objects = append(objects, index)
			}
		}
		switch opcode {
		case 100:
			for _, index := range objects {
				g.FG[index].Animation = nil
			}
		case 101:
			for _, index := range objects {
				g.PauseAnimation(index, now)
			}
		case 102:
			for _, index := range objects {
				g.ResumeAnimation(index, now)
			}
		case 103:
			animating := false
			for _, index := range objects {
				if g.FG[index].IsAnimating() {
					animating = true
					break
				}
			}
			m.Store = objBool(!animating)
			// KEEPALL / RELEASEALL: nothing is discarded between scenes here.
		}
		return NextAdvance, nil
	}
	if opcode == 104 {
		// objWaitAll: every animating object of the layer.
		bg := objIsBg(command.Op.Module)
		refs := make([]gfx.ObjectRef, 0, gfx.ObjectCount)
		for buf := int32(0); buf < int32(gfx.ObjectCount); buf++ {
			refs = append(refs, gfx.ObjectRef{Bg: bg, Buf: buf})
		}
		m.PushLongOp(&objMutatorWait{refs: refs})
		return NextAdvance, nil
	}
	t, err := objTargetRefs(m, command, false)
	if err != nil {
		return NextAdvance, err
	}
	v, err := objInts(m, command, t.args)
	if err != nil {
		return NextAdvance, err
	}
	switch {
	// OBJFRONTANM_PAUSE / _RESUME
	case opcode == 1 || opcode == 2:
		for _, r := range t.refs {
			if r.Child == nil && !r.Bg && r.Buf >= 0 {
				if opcode == 1 {
					m.Sys.Gfx.PauseAnimation(int(r.Buf), now)
				} else {
					m.Sys.Gfx.ResumeAnimation(int(r.Buf), now)
				}
			}
		}
	// OBJFRONTANM_KEEP / _RELEASE
	case opcode == 5 || opcode == 6:
	// *GANANM_NEXT_LOOP / _ONESHOT / _ONESHOTFREE / _ONESHOTWAIT /
	// _ONESHOTWAITFREE / _EYE / _KOESYNC(set): after the running one.
	case opcode >= 3101 && opcode <= 3109:
		after := gfx.AfterBlink
		switch opcode {
		case 3101, 3102:
			after = gfx.AfterLoop
		case 3103, 3104, 3106:
			after = gfx.AfterStop
		case 3105, 3107:
			after = gfx.AfterClear
		}
		parameter := objGet(v, 0)
		for _, r := range t.refs {
			var due *uint64
			if object := m.Sys.Gfx.Object(r); object != nil {
				if animation := object.Animation; animation != nil &&
					!object.IsAnimating() && animation.After == gfx.AfterLoop {
					if cycle, ok := object.AnimationCycle(); ok {
						if cycle < 1 {
							cycle = 1
						}
						elapsed := objSub(now, animation.Start)
						value := animation.Start + (elapsed+cycle-1)/cycle*cycle
						due = &value
					}
				}
			}
			animation := gfx.Animation{Start: now, After: after, Parameter: parameter}
			queued := m.Sys.Gfx.QueuedAnimations[:0]
			for _, q := range m.Sys.Gfx.QueuedAnimations {
				if !objSameRef(q.Ref, r) {
					queued = append(queued, q)
				}
			}
			m.Sys.Gfx.QueuedAnimations = append(queued, gfx.QueuedAnimation{Ref: r, Due: due, Animation: animation})
		}
		if opcode == 3106 || opcode == 3107 {
			m.PushLongOp(&objMutatorWait{refs: append([]gfx.ObjectRef(nil), t.refs...)})
		}
	// *GANANM_ONESHOTRELEASE / _ONESHOTWAITRELEASE(set)
	case opcode == 3050 || opcode == 3051:
		parameter := objGet(v, 0)
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Animation = &gfx.Animation{Start: now, After: gfx.AfterClear, Parameter: parameter}
			object.Params.Visible = true
		}
		if opcode == 3051 {
			m.PushLongOp(&objMutatorWait{refs: append([]gfx.ObjectRef(nil), t.refs...)})
		}
	case opcode == 0 || opcode == 1000:
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Animation = nil
			if len(v) > 0 {
				object.Params.Pattern = v[0]
			}
		}
	case opcode == 3:
		animating := false
		for _, r := range t.refs {
			if object := m.Sys.Gfx.Object(r); object != nil && object.IsAnimating() {
				animating = true
				break
			}
		}
		m.Store = objBool(!animating)
	case opcode == 4:
		m.PushLongOp(&objMutatorWait{refs: append([]gfx.ObjectRef(nil), t.refs...)})
	default:
		var after gfx.AfterAnimation
		wait := false
		switch opcode % 1000 {
		case 1, 2:
			after = gfx.AfterLoop
		case 3, 4:
			after = gfx.AfterStop
		case 5:
			after = gfx.AfterClear
		case 6:
			after, wait = gfx.AfterStop, true
		case 7:
			after, wait = gfx.AfterClear, true
		case 8, 9:
			after = gfx.AfterBlink
		default:
			return m.Unimplemented(command)
		}
		parameter := objGet(v, 0)
		for _, r := range t.refs {
			object, err := m.Sys.Gfx.ObjectMut(r)
			if err != nil {
				return NextAdvance, err
			}
			object.Animation = &gfx.Animation{Start: now, After: after, Parameter: parameter}
			object.Params.Visible = true
		}
		if wait {
			m.PushLongOp(&objMutatorWait{refs: append([]gfx.ObjectRef(nil), t.refs...)})
		}
	}
	return NextAdvance, nil
}

// ---- getters (84/85) ---------------------------------------------------------------

// objWriteParams writes values to the variables passed from parameter `from`
// on.
func objWriteParams(m *Machine, command *format.Command, from int, values []int32) error {
	for offset, value := range values {
		if from+offset >= len(command.Params) {
			break
		}
		target, err := m.IntTargetParam(command, from+offset)
		if err != nil {
			return err
		}
		if err := m.SetTarget(target, value); err != nil {
			return err
		}
	}
	return nil
}

func objGetters(m *Machine, command *format.Command) (Next, error) {
	t, err := objTargetRefs(m, command, false)
	if err != nil {
		return NextAdvance, err
	}
	r := t.refs[0]
	a := t.args
	now := m.Sys.Now()
	var object *gfx.Object
	if found := m.Sys.Gfx.Object(r); found != nil {
		object = found.Clone()
	} else {
		object = gfx.EmptyObject()
	}
	p := &object.Params
	opcode := command.Op.Opcode
	switch opcode {
	case 1000:
		x, err := m.IntTargetParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntTargetParam(command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(x, p.X); err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(y, p.Y); err != nil {
			return NextAdvance, err
		}
	case 1001:
		m.Store = p.X
	case 1002:
		m.Store = p.Y
	case 1003:
		m.Store = p.Alpha
	case 1004:
		m.Store = objBool(p.Visible)
	case 1006:
		index, err := objParamIndex(m, command, a)
		if err != nil {
			return NextAdvance, err
		}
		x, err := m.IntTargetParam(command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntTargetParam(command, a+2)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(x, p.AdjustX[index]); err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(y, p.AdjustY[index]); err != nil {
			return NextAdvance, err
		}
	case 1007, 1008:
		index, err := objParamIndex(m, command, a)
		if err != nil {
			return NextAdvance, err
		}
		if opcode == 1007 {
			m.Store = p.AdjustX[index]
		} else {
			m.Store = p.AdjustY[index]
		}
	case 1009:
		m.Store = p.Mono
	case 1010:
		m.Store = p.Invert
	case 1011:
		m.Store = p.Light
	// GET_ERIA / GET_BOX / GET_BOXERIA / GET_BOXOWNERIA(x1, y1, x2, y2),
	// GET_RECT / GET_RECTERIA / GET_RECTOWNERIA(x, y, w, h)
	case 1005, 1022, 1035, 1070, 1072, 1023, 1034, 1071:
		var rect format.Rect
		switch {
		case opcode >= 1070 && opcode <= 1072:
			if p.OwnClip != nil {
				rect = *p.OwnClip
			}
		case opcode == 1022 || opcode == 1023:
			if object.Data != nil && object.Data.Kind == gfx.ObjectDataRect {
				rect = object.Data.Rect
			} else if p.Clip != nil {
				rect = *p.Clip
			}
		default:
			if p.Clip != nil {
				rect = *p.Clip
			}
		}
		var values []int32
		if opcode == 1023 || opcode == 1034 || opcode == 1071 {
			values = []int32{rect.X, rect.Y, rect.W, rect.H}
		} else {
			values = []int32{rect.X, rect.Y, rect.Right(), rect.Bottom()}
		}
		if err := objWriteParams(m, command, a, values); err != nil {
			return NextAdvance, err
		}
	case 1012:
		if err := objWriteParams(m, command, a, p.Tint[:]); err != nil {
			return NextAdvance, err
		}
	case 1013, 1014, 1015:
		m.Store = p.Tint[int(opcode-1013)]
	case 1016:
		if err := objWriteParams(m, command, a, p.Colour[:]); err != nil {
			return NextAdvance, err
		}
	case 1017, 1018, 1019, 1020:
		m.Store = p.Colour[int(opcode-1017)]
	case 1021:
		m.Store = p.Composite
	// GET_MOJI(str): a text object's text.
	case 1024:
		target, err := m.StrTargetParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		if err := m.WriteString(target, p.Text.Text); err != nil {
			return NextAdvance, err
		}
	case 1025:
		text := &p.Text
		values := []int32{text.Size, text.XSpace, text.YSpace, text.CharCount, text.Colour, text.Shadow}
		if err := objWriteParams(m, command, a, values); err != nil {
			return NextAdvance, err
		}
	case 1026:
		m.Store = p.ZLayer
	case 1027:
		m.Store = p.ZDepth
	case 1028:
		if err := objWriteParams(m, command, a, []int32{p.ScrollRate[0], p.ScrollRate[1]}); err != nil {
			return NextAdvance, err
		}
	case 1029:
		m.Store = p.ScrollRate[0]
	case 1030:
		m.Store = p.ScrollRate[1]
	case 1032:
		m.Store = p.ZOrder
	case 1033:
		m.Store = p.QuarterView
	case 1036:
		m.Store = p.AdjustVert
	case 1037:
		m.Store = p.Digits.Value
	case 1038:
		d := &p.Digits
		values := []int32{d.Digits, d.Zero, d.Sign, d.Pack, d.Space}
		if err := objWriteParams(m, command, a, values); err != nil {
			return NextAdvance, err
		}
	case 1039:
		m.Store = p.Pattern
	case 1040:
		index, err := objParamIndex(m, command, a)
		if err != nil {
			return NextAdvance, err
		}
		m.Store = p.AdjustAlpha[index]
	case 1045:
		set := int32(0)
		if object.Animation != nil && object.Data != nil && object.Data.Kind == gfx.ObjectDataGan {
			set = object.Animation.Parameter
		}
		pattern, _, _ := object.CurrentFrame(now)
		if err := objWriteParams(m, command, a, []int32{set, pattern}); err != nil {
			return NextAdvance, err
		}
	case 1046:
		if err := objWriteParams(m, command, a, []int32{p.Width, p.Height}); err != nil {
			return NextAdvance, err
		}
	case 1047:
		m.Store = p.Width
	case 1048:
		m.Store = p.Height
	case 1049:
		m.Store = p.Rotation
	case 1050:
		if err := objWriteParams(m, command, a, []int32{p.RepOrigin[0], p.RepOrigin[1]}); err != nil {
			return NextAdvance, err
		}
	case 1051:
		m.Store = p.RepOrigin[0]
	case 1052:
		m.Store = p.RepOrigin[1]
	case 1053:
		if err := objWriteParams(m, command, a, []int32{p.Origin[0], p.Origin[1]}); err != nil {
			return NextAdvance, err
		}
	case 1054:
		m.Store = p.Origin[0]
	case 1055:
		m.Store = p.Origin[1]
	case 1061:
		if err := objWriteParams(m, command, a, []int32{p.HqWidth, p.HqHeight}); err != nil {
			return NextAdvance, err
		}
	case 1062:
		m.Store = p.HqWidth
	case 1063:
		m.Store = p.HqHeight
	case 1064:
		b := &p.Button
		if err := objWriteParams(m, command, a, []int32{b.Action, b.SE, b.Group, b.Number}); err != nil {
			return NextAdvance, err
		}
	case 1066:
		m.Store = p.Button.State
	case 1067:
		m.Store = objBool(p.Button.State == 2)
	// GET_MMX_USE / GET_QUAKE_USE / GET_FILTER_MOD: nothing special here.
	case 1060, 1073:
		m.Store = 0
	case 1058:
		m.Store = p.Pattern
	case 1074:
		m.Store = objBool(object.HasMutator(2201, nil))
	// GET_TYPE: 0 none, then by kind of contents.
	case 1101:
		kind := int32(0)
		if object.Data != nil {
			switch object.Data.Kind {
			case gfx.ObjectDataFile:
				kind = 1
			case gfx.ObjectDataGan:
				kind = 2
			case gfx.ObjectDataText:
				kind = 3
			case gfx.ObjectDataDigits:
				kind = 4
			case gfx.ObjectDataRect:
				kind = 5
			case gfx.ObjectDataDrift:
				kind = 6
			default:
				kind = 7
			}
		}
		m.Store = kind
	// GET_SELCENTER(x, y): the centre of the object on screen.
	case 1102:
		x, err := m.IntTargetParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		y, err := m.IntTargetParam(command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		var parent [2]int32
		if r.Child != nil {
			ref := gfx.ObjectRef{Bg: r.Bg, Buf: r.Buf}
			if parentObject := m.Sys.Gfx.Object(ref); parentObject != nil {
				parent = [2]int32{parentObject.Params.X, parentObject.Params.Y}
			}
		}
		bounds := object.Bounds(now, m.Sys.Gfx.Colours, parent)
		if err := m.SetTarget(x, bounds.X+bounds.W/2); err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(y, bounds.Y+bounds.H/2); err != nil {
			return NextAdvance, err
		}
	// EVE_DISP_ENDALL(speed up): every running change ends at once.
	case 6004:
		if found := m.Sys.Gfx.Object(r); found != nil {
			found.EndMutators(gfx.AllMutators, nil)
		}
	case 1100:
		w, err := m.IntTargetParam(command, a)
		if err != nil {
			return NextAdvance, err
		}
		h, err := m.IntTargetParam(command, a+1)
		if err != nil {
			return NextAdvance, err
		}
		width, height := object.Dimensions(now, m.Sys.Gfx.Colours)
		if err := m.SetTarget(w, width); err != nil {
			return NextAdvance, err
		}
		if err := m.SetTarget(h, height); err != nil {
			return NextAdvance, err
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}

// objParamIndex evaluates a repno index parameter, clamped to 0..7.
func objParamIndex(m *Machine, command *format.Command, index int) (int, error) {
	value, err := m.IntParam(command, index)
	if err != nil {
		return 0, err
	}
	return int(clamp(value, 0, 7)), nil
}

// ---- management (60-62) ----------------------------------------------------------------

func objFree(object *gfx.Object, resetParams bool) {
	object.Data = nil
	object.Animation = nil
	object.Mutators = nil
	if resetParams {
		object.Params = gfx.DefaultObjectParams()
	}
}

func objResetParams(object *gfx.Object) {
	object.Params = gfx.DefaultObjectParams()
	object.Mutators = nil
}

func objManagement(m *Machine, command *format.Command) (Next, error) {
	module := command.Op.Module
	opcode := command.Op.Opcode
	// Module 60 addresses both layers.
	layers := []bool{false}
	switch module {
	case 60:
		layers = []bool{false, true}
	case 62:
		layers = []bool{true}
	}
	everything := (opcode >= 100 && opcode <= 102) || (opcode >= 110 && opcode <= 113) ||
		opcode == 115 || opcode == 116
	child := command.Op.Modtype == 2
	first := 0
	var parent *int32
	if child {
		first = 1
		value, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		parent = &value
	}
	count := len(command.Params)
	refsOn := func(bg bool, bufs []int32) []gfx.ObjectRef {
		refs := make([]gfx.ObjectRef, 0, len(bufs))
		for _, buf := range bufs {
			if parent != nil {
				childBuf := buf
				refs = append(refs, gfx.ObjectRef{Bg: bg, Buf: *parent, Child: &childBuf})
			} else {
				refs = append(refs, gfx.ObjectRef{Bg: bg, Buf: buf})
			}
		}
		return refs
	}
	switch opcode {
	// SAVECHILD_ON / _OFF: children are always saved here.
	case 6, 7:
	// GET_FILENAME / GET_GAN_FILENAME(buf, var); the _ALL forms have
	// nothing to write to.
	case 15, 16:
		buf, err := m.IntParam(command, first)
		if err != nil {
			return NextAdvance, err
		}
		target, err := m.StrTargetParam(command, first+1)
		if err != nil {
			return NextAdvance, err
		}
		r := refsOn(layers[0], []int32{buf})[0]
		name := ""
		var data *gfx.ObjectData
		if object := m.Sys.Gfx.Object(r); object != nil {
			data = object.Data
		}
		if data != nil {
			switch data.Kind {
			case gfx.ObjectDataFile, gfx.ObjectDataDigits, gfx.ObjectDataDrift:
				name = data.Name
			case gfx.ObjectDataGan:
				if opcode == 15 {
					name = data.Name
				} else {
					name = data.GanName
				}
			}
		}
		if opcode == 16 && (data == nil || data.Kind != gfx.ObjectDataGan) {
			name = ""
		}
		if err := m.WriteString(target, name); err != nil {
			return NextAdvance, err
		}
	case 115, 116:
	// OBJCOPYALL: every foreground object to the background.
	case 102:
		g := m.Sys.Gfx
		for index := range g.FG {
			g.BG[index] = g.FG[index].Clone()
		}
		g.Dirty = true
	// objCopy family: (source, destination).
	case 2, 3, 14:
		from, err := m.IntParam(command, first)
		if err != nil {
			return NextAdvance, err
		}
		// objCopyFgToBg(buf): the same number on the other layer.
		to, err := m.IntParamOr(command, first+1, from)
		if err != nil {
			return NextAdvance, err
		}
		var fromBg, toBg bool
		switch {
		case module == 60:
			fromBg, toBg = false, true
		case module == 61 && (opcode == 2 || opcode == 14):
			fromBg, toBg = false, false
		case module == 61:
			fromBg, toBg = false, true
		case module == 62 && opcode == 2:
			fromBg, toBg = true, false
		default:
			fromBg, toBg = true, true
		}
		sourceRef := refsOn(fromBg, []int32{from})[0]
		var source *gfx.Object
		if object := m.Sys.Gfx.Object(sourceRef); object != nil {
			source = object.Clone()
		}
		destRef := refsOn(toBg, []int32{to})[0]
		dest, err := m.Sys.Gfx.ObjectMut(destRef)
		if err != nil {
			return NextAdvance, err
		}
		if source != nil {
			*dest = *source
		} else {
			objFree(dest, true)
		}
	case 0, 1, 4, 5, 10, 11, 12, 13, 100, 101, 110, 111, 112, 113:
		var bufs []int32
		switch {
		case everything || (module == 60 && opcode == 1 && count <= first):
			for index := 0; index < gfx.ObjectCount; index++ {
				bufs = append(bufs, int32(index))
			}
		case count >= first+2:
			minValue, err := m.IntParam(command, first)
			if err != nil {
				return NextAdvance, err
			}
			maxValue, err := m.IntParam(command, first+1)
			if err != nil {
				return NextAdvance, err
			}
			for buf := max(minValue, 0); buf <= min(maxValue, int32(gfx.ObjectCount-1)); buf++ {
				bufs = append(bufs, buf)
			}
		default:
			value, err := m.IntParam(command, first)
			if err != nil {
				return NextAdvance, err
			}
			bufs = []int32{value}
		}
		for _, bg := range layers {
			for _, r := range refsOn(bg, bufs) {
				if m.Sys.Gfx.Object(r) == nil && opcode != 4 && opcode != 5 {
					continue
				}
				object, err := m.Sys.Gfx.ObjectMut(r)
				if err != nil {
					return NextAdvance, err
				}
				switch opcode {
				case 0, 100:
					objFree(object, false)
				case 1, 101:
					object.Params.WipeCopy = false
				case 4:
					object.Params.WipeCopy = true
				case 5:
					object.Params.WipeCopy = false
				case 10, 110:
					objResetParams(object)
				// INITREP: the repetition origin back to zero.
				case 12, 112:
					object.Params.RepOrigin = [2]int32{}
				// WAIPERASE_INITPARAM
				case 13, 113:
					objResetParams(object)
					object.Params.WipeCopy = false
				default:
					objFree(object, true)
				}
			}
		}
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
