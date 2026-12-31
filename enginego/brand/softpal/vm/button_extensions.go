package vm

import "math"

func (m *Machine) buttonInputBlocked() bool {
	return m.TimeMS-m.System.ButtonBlockStarted < m.System.ButtonBlockDuration
}

func (m *Machine) ButtonInputSuppressed() bool {
	return m.System.ButtonRunSkip != 0 || m.buttonInputBlocked()
}

func buttonGeometry(btn *Button) Sprite {
	return Sprite{X: btn.X, Y: btn.Y, Width: btn.Width, Height: btn.Height, ScaleX: 100, ScaleY: 100}
}

// Explicit hit rectangles are absolute screen coordinates. Implicit regions
// follow the same placement and transform used by the renderer.
func (m *Machine) hitButtonInGroup(x, y, group int32, respectLock bool) *Button {
	if x < 0 || y < 0 {
		return nil
	}
	return m.Buttons.hitWhere(func(btn *Button) bool {
		visible,_:=m.ADVButtonPresentation(btn)
		if !visible || (group >= 0 && btn.Group != group) || (respectLock && btn.Locked) {
			return false
		}
		if btn.HitRect != nil {
			return btn.Contains(x, y)
		}
		sp := buttonGeometry(btn)
		m.ApplyButtonVisual(btn, &sp)
		if sp.ScaleX <= 0 || sp.ScaleY <= 0 {
			return false
		}
		w, h := float64(btn.Width), float64(btn.Height)
		dx := float64(x)-float64(sp.X)-w/2
		dy := float64(y)-float64(sp.Y)-h/2
		sin, cos := math.Sincos(float64(sp.RotZ%512)*2*math.Pi/512)
		u := (dx*cos+dy*sin)*100/float64(sp.ScaleX)+w/2
		v := (dy*cos-dx*sin)*100/float64(sp.ScaleY)+h/2
		return u >= 0 && v >= 0 && u < w && v < h
	})
}

func (m *Machine) HitButton(x, y int32) *Button {
	return m.hitButtonInGroup(x, y, -1, true)
}

func (m *Machine) PressButton(x, y int32) bool {
	if m.ButtonInputSuppressed() {
		m.Buttons.CancelPress()
		return false
	}
	return m.Buttons.pressButton(m.HitButton(x, y))
}

func (m *Machine) ReleaseButton(x, y int32) *Button {
	if m.ButtonInputSuppressed() {
		m.Buttons.CancelPress()
		return nil
	}
	return m.Buttons.releaseButton(m.HitButton(x, y))
}

func (m *Machine) registeredButtonExt(index uint16) Outcome {
	count := 1
	if index == 45 {
		count = 5
	}
	args := m.popArgs(count)
	if len(args) != count {
		return blockOutcome()
	}
	switch index {
	case 42:
		m.System.ButtonBlockStarted = m.TimeMS
		m.System.ButtonBlockDuration = uint32(args[0])
	case 43:
		m.System.ButtonRunSkip = args[0]
	case 45:
		group, parent, child := args[0], args[1], args[2]
		if uint32(group) >= 16 || uint32(child) >= 128 || parent != -1 && uint32(parent) >= 128 {
			return continueOutcome()
		}
		if btn := m.Buttons.Get(group, child); btn != nil {
			btn.HasParentButton = parent != -1
			btn.ParentButton = parent
			if btn.HasParentButton {
				btn.AttachmentOffset = [2]int32{args[3], args[4]}
			}
		}
	case 47:
		group := args[0]
		if uint32(group) < 16 && m.lookupButtonGroup(group) != nil {
			if btn := m.hitButtonInGroup(m.Input.MouseX, m.Input.MouseY, group, false); btn != nil && btn.Enabled {
				return valueOutcome(btn.Index)
			}
		}
		return valueOutcome(-1)
	}
	return continueOutcome()
}
