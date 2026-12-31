package vm

// Serial PDT animations (module 1:34): snmPlay, snmStretch, snmScroll, their
// background (snmBg*), ready and paused forms, and the controls, ported from
// crates/reallive/src/modules/snm.rs of siglus_rs.

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
)

func snmStateFor(sys *Sys) *format.PDTSerial {
	return &sys.Gfx.SerialPDT
}

// snmReset drops every serial animation (SERIALPDT_RESET).
func snmReset(m *Machine) {
	serial := snmStateFor(m.Sys)
	*serial = format.PDTSerial{}
}

// snmFrames evaluates the (image, time) frame parameters from index on.
func snmFrames(m *Machine, command *format.Command, from int) ([]format.PDTFrame, error) {
	var frames []format.PDTFrame
	for index := from; index < len(command.Params); index++ {
		pieces, err := m.ComplexParam(command, index)
		if err != nil {
			return nil, err
		}
		if len(pieces) == 0 {
			continue
		}
		name, err := m.EvalStr(&pieces[0])
		if err != nil {
			return nil, err
		}
		var time uint64
		if len(pieces) > 1 {
			value, err := m.EvalInt(&pieces[1])
			if err != nil {
				return nil, err
			}
			time = uint64(max(value, 0))
		}
		image, ok := m.Sys.LoadImage(name)
		if !ok {
			return nil, fmt.Errorf("reallive: image %q not found", name)
		}
		frames = append(frames, format.PDTFrame{Image: &image, Time: time})
	}
	return frames, nil
}

// snmWaitOp waits until a serial animation buffer has finished (the
// SerialPdt event of the reference's Wait). A nil buffer waits for all.
type snmWaitOp struct {
	buf *int32
}

// Name identifies the operation in diagnostics.
func (o *snmWaitOp) Name() string { return "snm" }

// Step advances the animations and reports when the waited ones finished.
func (o *snmWaitOp) Step(m *Machine) (bool, error) {
	if m.Sys.ShouldFastForward() {
		return true, nil
	}
	return !snmStateFor(m.Sys).Running(false, o.buf), nil
}

// snmWait suspends the script until a serial animation finishes.
func snmWait(m *Machine, buf *int32) {
	m.PushLongOp(&snmWaitOp{buf: buf})
}

// snmStart starts (or readies) an animation; n is the opcode within its
// hundred: 0-9 frames at a point, 10-19 stretched, 20-22 scrolling, with the
// variant (play / wait / loop) in n % 3.
func snmStart(m *Machine, command *format.Command, back bool, n int32, hold bool) error {
	buffer, err := m.IntParam(command, 0)
	if err != nil {
		return err
	}
	variant := n % 10 % 3
	if n >= 20 {
		variant = n - 20
	}
	looped := variant == 2

	var shape format.PDTShape
	var frames []format.PDTFrame
	switch {
	case n >= 20:
		values, err := m.IntParamsFrom(command, 1)
		if err != nil {
			return err
		}
		if len(values) < 4 {
			return fmt.Errorf("vm: snm scroll needs four corner parameters")
		}
		name, err := m.StrParam(command, 5)
		if err != nil {
			return err
		}
		tail := make([]int32, 0, 5)
		for index := 6; index <= 10; index++ {
			value, err := m.IntParamOr(command, index, 0)
			if err != nil {
				return err
			}
			tail = append(tail, value)
		}
		image, ok := m.Sys.LoadImage(name)
		if !ok {
			return fmt.Errorf("reallive: image %q not found", name)
		}
		width, height := int32(image.Width), int32(image.Height)
		// Never further than the image's own size.
		dx := clamp(tail[0]-tail[2], -width, width)
		dy := clamp(tail[1]-tail[3], -height, height)
		area := format.RectFromCorners(values[0], values[1], values[2]+1, values[3]+1)
		shape = format.PDTShapeScroll(area, dx, dy)
		frames = []format.PDTFrame{{Image: &image, Time: uint64(max(tail[4], 0))}}
	case n >= 10:
		values := make([]int32, 0, 4)
		for index := 1; index <= 4; index++ {
			value, err := m.IntParam(command, index)
			if err != nil {
				return err
			}
			values = append(values, value)
		}
		area := format.RectFromCorners(values[0], values[1], values[2]+1, values[3]+1)
		shape = format.PDTShapeStretch(area)
		frames, err = snmFrames(m, command, 5)
		if err != nil {
			return err
		}
	default:
		x, err := m.IntParam(command, 1)
		if err != nil {
			return err
		}
		y, err := m.IntParam(command, 2)
		if err != nil {
			return err
		}
		shape = format.PDTShapeAt(x, y)
		frames, err = snmFrames(m, command, 3)
		if err != nil {
			return err
		}
	}

	animation := format.PDTNewAnimation(shape, frames, looped, m.Sys.Now())
	if hold {
		animation = animation.Hold()
	}
	snmStateFor(m.Sys).Layer(back)[buffer] = animation
	if variant == 1 && !back && !hold {
		snmWait(m, &buffer)
	}
	return nil
}

// snmControl is STOP / WAIT / CHECK / PAUSE / RESUME (action 0-4) on one
// buffer or, with buf nil, on all.
func snmControl(m *Machine, back bool, action int32, buf *int32) {
	now := m.Sys.Now()
	serial := snmStateFor(m.Sys)
	switch action {
	case 0:
		layer := serial.Layer(back)
		if buf != nil {
			delete(layer, *buf)
		} else {
			clear(layer)
		}
	case 1:
		if !back {
			snmWait(m, buf)
		}
	case 2:
		if serial.Running(back, buf) {
			m.Store = 1
		} else {
			m.Store = 0
		}
	default:
		for buffer, animation := range serial.Layer(back) {
			if buf != nil && buffer != *buf {
				continue
			}
			if action == 3 {
				animation.Pause(now)
			} else {
				animation.Resume(now)
			}
		}
	}
}

// snmSwap exchanges the foreground and background slot of one buffer.
func snmSwap(m *Machine, buffer int32) {
	serial := snmStateFor(m.Sys)
	foreground, background := serial.Layer(false), serial.Layer(true)
	front, hasFront := foreground[buffer]
	back, hasBack := background[buffer]
	delete(foreground, buffer)
	delete(background, buffer)
	if hasFront {
		background[buffer] = front
	}
	if hasBack {
		foreground[buffer] = back
	}
}

// snmFirstParam is the reference's `first` closure: parameter 0 as an
// integer when there is one.
func snmFirstParam(m *Machine, command *format.Command) (value int32, present bool, err error) {
	if len(command.Params) == 0 {
		return 0, false, nil
	}
	value, err = m.IntParam(command, 0)
	return value, true, err
}

// optional turns a (value, present) pair into the reference's Option<i32>.
func snmOptional(value int32, present bool) *int32 {
	if !present {
		return nil
	}
	return &value
}

// dispatchSnm executes module 1:34.
func dispatchSnm(m *Machine, command *format.Command) (Next, error) {
	opcode := int32(command.Op.Opcode)
	back := opcode >= 3000
	local := opcode % 1000
	switch {
	case opcode >= 2000 && opcode <= 2004:
		buf, present, err := snmFirstParam(m, command)
		if err != nil {
			return NextAdvance, err
		}
		snmControl(m, false, opcode-2000, snmOptional(buf, present))
	case opcode >= 2020 && opcode <= 2024:
		snmControl(m, false, opcode-2020, nil)
	// ERASE: both slots of the buffer.
	case opcode == 2050:
		buffer, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		serial := snmStateFor(m.Sys)
		delete(serial.Layer(false), buffer)
		delete(serial.Layer(true), buffer)
	case opcode == 2054:
		snmReset(m)
	// SWAP: exchange the foreground and background slots.
	case opcode == 2055:
		buffer, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		snmSwap(m, buffer)
	case opcode == 2056:
		serial := snmStateFor(m.Sys)
		foreground, background := serial.Layer(false), serial.Layer(true)
		serial.FG, serial.BG = background, foreground
	case local >= 100 && local <= 122:
		if err := snmStart(m, command, back, local-100, false); err != nil {
			return NextAdvance, err
		}
	case local >= 200 && local <= 222 || local >= 300 && local <= 322:
		if err := snmStart(m, command, back, local%100, true); err != nil {
			return NextAdvance, err
		}
	// ADD(buf, (name, time)...): more frames for a buffer.
	case local >= 800 && local <= 802:
		buffer, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		frames, err := snmFrames(m, command, 1)
		if err != nil {
			return NextAdvance, err
		}
		if animation, ok := snmStateFor(m.Sys).Layer(back)[buffer]; ok {
			animation.Add(frames)
		}
	case local >= 850 && local <= 854:
		buf, present, err := snmFirstParam(m, command)
		if err != nil {
			return NextAdvance, err
		}
		snmControl(m, back, local-850, snmOptional(buf, present))
	case local >= 870 && local <= 874:
		snmControl(m, back, local-870, nil)
	default:
		return m.Unimplemented(command)
	}
	return NextAdvance, nil
}
