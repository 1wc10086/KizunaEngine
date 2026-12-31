package vm

// VisualAnimating keeps the host on its normal presentation cadence even
// if the script is parked in a choice or history menu during a PAL effect.
func (m *Machine) VisualAnimating() bool {
	now := m.TimeMS
	effects := m.Effects
	if effects.Raster.State != 0 || now-effects.Shake.Started < effects.Shake.Duration ||
		now-effects.Flash.Started < effects.Flash.Duration ||
		m.Text.Visible && now-m.Text.RevealStartMS < m.Text.RevealMS {
		return true
	}
	for i := range m.Action.Banks {
		if m.Action.Banks[i].Mode != 0 {
			return true
		}
	}
	for _, transition := range m.Sprites.transitions {
		if now-transition.Start < transition.Duration {
			return true
		}
	}
	for _, sprite := range m.Sprites.slots {
		if sprite.Visible && (sprite.SheetPlaying || sprite.Raster.State != 0 ||
			sprite.Motion.active(now) || sprite.Movie != nil) {
			return true
		}
	}
	for _, button := range m.Buttons.buttons {
		if button.Visible && (button.Raster.State != 0 ||
			button.Motion.active(now)) {
			return true
		}
	}
	return false
}
