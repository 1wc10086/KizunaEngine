package vm

// Screen shaking (module 1:13) and layer shaking (module 1:12), ported from
// crates/reallive/src/modules/shk.rs of siglus_rs.

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
)

// A script may run one screen shake and one layer shake simultaneously.
type shkCmdShakes struct {
	screen ShakeSet
	layer  ShakeSet
}

// shkCmdSet picks the screen or the layer shake set.
func shkCmdSet(state *shkCmdShakes, layered bool) *ShakeSet {
	if layered {
		return &state.layer
	}
	return &state.screen
}

// shkCmdWait waits for a shake to finish (the Ex variants and shake()).
type shkCmdWait struct {
	layer bool
}

// Name identifies the operation in diagnostics.
func (w *shkCmdWait) Name() string { return "shake" }

// Step advances the wait: it expires finished shakes and reports when none
// are left running.
func (w *shkCmdWait) Step(m *Machine) (bool, error) {
	now := m.Sys.Now()
	state := &m.Sys.shakes
	// Expire finished shakes, like gfx.shake_offsets(now), which updates
	// both kinds.
	state.screen.Prune(now)
	state.layer.Prune(now)
	set := shkCmdSet(state, w.layer)
	if m.Sys.ShouldFastForward() {
		*set = nil
		return true, nil
	}
	return len(*set) == 0, nil
}

// shkCmdPattern reads #SHAKE.spec, falling back to #SHAKE.000 when the spec
// has no entries (the reference's pattern()).
func shkCmdPattern(m *Machine, spec int32) []ShakePatternStep {
	if m.Gameexe == nil {
		return nil
	}
	values := m.Gameexe.Ints(fmt.Sprintf("SHAKE.%03d", spec))
	if len(values) == 0 {
		values = m.Gameexe.Ints("SHAKE.000")
	}
	// chunks_exact(3): a trailing partial triple is ignored.
	steps := make([]ShakePatternStep, 0, len(values)/3)
	for at := 0; at+2 < len(values); at += 3 {
		steps = append(steps, ShakePatternStep{X: values[at], Y: values[at+1], Wait: values[at+2]})
	}
	return steps
}

func startPatternShake(m *Machine, index int32) {
	m.Sys.shakes.screen = ShakeSet{NewShakePattern(shkCmdPattern(m, index), m.Sys.Now(), 1, 0, ShakeLayersAll)}
	m.PushLongOp(&shkCmdWait{})
}

// SceneMotion samples the same script shake for each layer, keeping the
// window bitmap and laid-out text aligned with their own layer flags.
func (s *Sys) SceneMotion(now uint64) (screen ScreenOffset, background, objects, window, text [2]int32) {
	s.shakes.screen.Prune(now)
	s.shakes.layer.Prune(now)
	sample, flags, offset := s.Gfx.ShakeOffsets(now)
	screen = ScreenOffset{DX: float64(sample.X), DY: float64(sample.Y), Zoom: sample.Zoom}
	if len(s.shakes.screen) > 0 {
		value, _ := s.shakes.screen[0].Offsets(now)
		screen.DX += value.DX
		screen.DY += value.DY
		screen.Zoom += value.Zoom
	}
	layers := s.shakes.layer.Offsets(now)
	pixels := func(layer ShakeLayer, legacy bool) [2]int32 {
		x, y := ScreenRound(layers[layer].DX), ScreenRound(layers[layer].DY)
		if legacy {
			x, y = x+offset.X, y+offset.Y
		}
		return [2]int32{x, y}
	}
	return screen, pixels(ShakeLayerBackground, flags.Background), pixels(ShakeLayerObjects, flags.Objects),
		pixels(ShakeLayerWindow, flags.Foreground), pixels(ShakeLayerText, flags.Foreground)
}

// shkCmdMotionOf maps a motion opcode (motion_of).
func shkCmdMotionOf(opcode uint16) (ShakeMotion, bool) {
	switch opcode {
	case 100:
		return ShakeMotionDownUp, true
	case 101:
		return ShakeMotionRightLeft, true
	case 200:
		return ShakeMotionUp, true
	case 201:
		return ShakeMotionDown, true
	case 202:
		return ShakeMotionLeft, true
	case 203:
		return ShakeMotionRight, true
	case 400:
		return ShakeMotionZoom, true
	}
	return 0, false
}

// dispatchShake executes modules 1:12 and 1:13.
//
// Both modules share numbering: 1xxx starts a shake, 3xxx starts it and waits;
// xx100-xx203 are motions, xx102 is 2D, xx300 uses #SHAKE.
func dispatchShake(m *Machine, command *format.Command) (Next, error) {
	layered := command.Op.Module == 12
	opcode := command.Op.Opcode
	now := m.Sys.Now()
	set := shkCmdSet(&m.Sys.shakes, layered)

	// ShakeStop([time]) / ShakeLayersStop([time][, flag]).
	if opcode == 0 {
		time, err := m.IntParamOr(command, 0, 0)
		if err != nil {
			return NextAdvance, err
		}
		if time < 0 {
			time = 0
		}
		if time > 0 && len(*set) > 0 {
			set.StopAll(now, uint64(time))
		} else {
			*set = nil
		}
		return NextAdvance, nil
	}

	wait := opcode >= 3000
	sub := opcode % 1000
	index := 0
	next := func() (int32, error) {
		value, err := m.IntParam(command, index)
		if err != nil {
			return 0, err
		}
		index++
		return value, nil
	}
	read := func(targets ...*int32) error {
		for _, target := range targets {
			value, err := next()
			if err != nil {
				return err
			}
			*target = value
		}
		return nil
	}

	kind := ShakeKindPattern
	var (
		steps   []ShakePatternStep
		motion  ShakeMotion
		amount  int32
		speed   int32
		hAmount int32
		hSpeed  int32
		vAmount int32
		vSpeed  int32
	)
	switch sub {
	// QUAKE_CIRCLE(power1, time1, power2, time2, count, endCount, window,
	// text, background, objects[, buf[, waipCopy]]), layer module only.
	case 103:
		if !layered {
			return m.Unimplemented(command)
		}
		kind = ShakeKindCircle
		if err := read(&hAmount, &hSpeed, &vAmount, &vSpeed); err != nil {
			return NextAdvance, err
		}
	case 102:
		kind = ShakeKindTwoD
		if err := read(&hAmount, &hSpeed, &vAmount, &vSpeed); err != nil {
			return NextAdvance, err
		}
	case 300:
		kind = ShakeKindPattern
		spec, err := next()
		if err != nil {
			return NextAdvance, err
		}
		steps = shkCmdPattern(m, spec)
	default:
		resolved, ok := shkCmdMotionOf(sub)
		if !ok {
			return m.Unimplemented(command)
		}
		kind = ShakeKindSingle
		motion = resolved
		if err := read(&amount, &speed); err != nil {
			return NextAdvance, err
		}
	}

	var rep, fadeRep int32
	if err := read(&rep, &fadeRep); err != nil {
		return NextAdvance, err
	}
	layers := ShakeLayersAll
	if layered {
		var window, text, background, objects int32
		if err := read(&window, &text, &background, &objects); err != nil {
			return NextAdvance, err
		}
		layers = ShakeLayers{
			Window:     window != 0,
			Text:       text != 0,
			Background: background != 0,
			Objects:    objects != 0,
		}
	}

	var shake ShakeState
	switch kind {
	case ShakeKindSingle:
		shake = NewShakeSingle(motion, amount, speed, now, rep, fadeRep, layers)
	case ShakeKindTwoD:
		shake = NewShakeTwoD(hAmount, hSpeed, vAmount, vSpeed, now, rep, fadeRep, layers)
	case ShakeKindCircle:
		shake = NewShakeCircle(hAmount, hSpeed, vAmount, vSpeed, now, rep, fadeRep, layers)
	default:
		shake = NewShakePattern(steps, now, rep, fadeRep, layers)
	}
	// One shake per kind, like the reference's Option<Shake>: replace.
	*set = ShakeSet{shake}
	if wait && (rep != 0 || fadeRep != 0) {
		m.PushLongOp(&shkCmdWait{layer: layered})
	}
	return NextAdvance, nil
}
