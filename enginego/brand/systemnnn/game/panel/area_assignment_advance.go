package panel

// Advance advances the original frame clock and consumes input. It returns
// one-time sounds/writes/system-mode requests merged into the rendered frame;
// Render itself stays pure.
//
// Only the first frame of a batch sees click/cancel/confirm/system-mode, as in
// the original PC loop.
func (a *AreaAssignment) Advance(input Input, hit HitTest) Output {
	events := Output{}
	for frame := uint(0); frame < input.Frames && !a.state.Finished && !a.state.SystemDispatched; frame++ {
		s := &a.state
		s.Pulse = (s.Pulse + 1) % 16
		if s.FadeIn > 0 {
			s.FadeIn--
			if s.FadeIn == 0 {
				s.SuppressFade = false
			}
		}
		if s.FadeOut >= 0 || s.PendingSystemMode != 0 {
			if s.FadeOut >= 0 {
				if s.FadeOut+1 < 10 {
					s.FadeOut++
				} else {
					s.FadeOut = 10
				}
			}
			// The original completes on exit delay 12 (>10), not on the
			// tenth fade step.
			if s.ExitDelay > 10 {
				if s.PendingSystemMode != 0 {
					events.SystemMode = s.PendingSystemMode
					s.SystemDispatched = true
				} else {
					s.Finished = true
				}
			} else {
				s.ExitDelay++
			}
			continue
		}
		s.AreaFrame = (s.AreaFrame + 1) % (s.Values.SlowPattern * 16)
		current := input
		if frame > 0 {
			current.Click = false
			current.Cancel = false
			current.Confirm = false
			current.SystemMode = 0
		}
		moved := current.PointerX != s.PointerX || current.PointerY != s.PointerY
		s.PointerX = current.PointerX
		s.PointerY = current.PointerY
		if s.Mode == SelectionMode {
			a.advanceSelection(current, moved, hit, &events)
		} else {
			a.advanceResult(current.Click || current.Cancel || current.Confirm, &events)
		}
	}
	out := a.Render()
	out.Sounds = events.Sounds
	out.Writes = events.Writes
	out.SystemMode = events.SystemMode
	return out
}

// beginExit starts the delayed return. A system mode keeps the map resumable
// and suppresses the private entrance fade when the menu returns; a normal
// completion clears the choosing flag and plays the exit fade.
func (a *AreaAssignment) beginExit(systemMode int) {
	s := &a.state
	s.ExitDelay = 0
	s.PendingSystemMode = systemMode
	if systemMode != 0 {
		s.Memory.Resume = true
		s.Memory.SuppressEntrance = true
		s.SuppressFade = true
	} else {
		s.Memory.Choosing = false
		s.FadeIn = 0
		s.FadeOut = 0
	}
}

// characterRect is the icon rectangle for a character slot, anchored at the
// origin of its current destination.
func (a *AreaAssignment) characterRect(slot int) Rect {
	if slot < 0 || slot >= 4 {
		return Rect{}
	}
	destination := int(a.state.Memory.Destination[slot])
	if destination < 0 || destination >= len(origins) {
		return Rect{}
	}
	origin := origins[destination]
	return Rect{X: origin.X + iconOffset[slot], Y: origin.Y, Width: iconWidth[slot], Height: 94}
}

// updateButton advances one button and reports whether the pointer is over an
// opaque pixel. Phase always advances first, even when the button is disabled,
// matching the original call order.
func (a *AreaAssignment) updateButton(b *Button, rect Rect, asset string, animationFrames int,
	enabled bool, input Input, moved bool, hit HitTest) bool {
	slow := a.state.Values.SlowPattern
	if animationFrames > 0 {
		b.Phase = (b.Phase + 1) % (animationFrames * 2 * slow)
		if b.Activated {
			b.ActivatedCount++
			if b.ActivatedCount > 9*slow {
				b.ActivatedCount = 9 * slow
			}
			b.Ready = b.ActivatedCount >= 9*slow
		}
	}
	if !enabled {
		return false
	}
	if b.Activated {
		return b.Ready
	}
	on := rect.Contains(input.PointerX, input.PointerY) && hit != nil &&
		hit(asset, input.PointerX-rect.X+b.State*rect.Width, input.PointerY-rect.Y)
	if moved && b.State == 0 && on {
		b.State = 1
	} else if moved && b.State == 1 && !on {
		b.State = 0
	}
	if b.State == 1 && input.Click {
		b.State = 2
		if animationFrames == 10 {
			b.Activated = true
			b.Ready = false
			b.ActivatedCount = 0
		}
	}
	return on
}

func (a *AreaAssignment) advanceSelection(input Input, moved bool, hit HitTest, events *Output) {
	s := &a.state
	if s.Selected < 0 {
		if !s.Action.Activated {
			menuOn := a.updateButton(&s.Menu, menuRect, "sys/ta_sysmenu1_bt01", 0, true, input, moved, hit)
			menuClick := menuOn && input.Click
			shortcut := input.SystemMode == 5 || input.SystemMode == 6 ||
				input.SystemMode == 12 || input.SystemMode == 13
			if menuClick || shortcut {
				events.Sounds = append(events.Sounds, 0)
				mode := input.SystemMode
				if menuClick {
					mode = 13 // Clicking the menu button is the M shortcut.
				}
				a.beginExit(mode)
				return
			}
			picked := -1
			for i := 0; i < 4; i++ {
				if !s.Values.CharacterVisible[i] {
					continue
				}
				if a.updateButton(&s.Characters[i], a.characterRect(i), characterIconAsset(i), 8, true, input, moved, hit) && input.Click {
					picked = i
					events.Sounds = append(events.Sounds, 3)
				}
			}
			if picked >= 0 {
				s.Selected = picked
				s.Characters[picked] = Button{}
				s.Characters[picked].State = 4
				s.Areas = [9]Button{}
				s.Symbols = [9]Button{}
			}
		}
		actionInput := input
		if input.Confirm && s.Selected < 0 && !s.Action.Activated {
			// Keyboard activation is a host action for the action button.
			s.Action.State = 2
			s.Action.Activated = true
			s.Action.ActivatedCount = 0
			events.Sounds = append(events.Sounds, 1)
		} else {
			was := s.Action.Activated
			on := a.updateButton(&s.Action, actionRect, "sys/ta_action_bt1", 10, true, actionInput, moved, hit)
			if !was && s.Action.Activated {
				events.Sounds = append(events.Sounds, 1)
			}
			if on && s.Action.Activated && s.Action.Ready && s.Selected < 0 {
				// Destinations are private until the action animation
				// completes; clear then write only visible characters.
				for _, i := range [3]int{0, 1, 3} {
					events.Writes = append(events.Writes, VariableWrite{Name: AssignmentDestinationName(uint(i)), Value: 0})
				}
				for _, i := range [3]int{0, 1, 3} {
					if s.Values.CharacterVisible[i] {
						events.Writes = append(events.Writes, VariableWrite{Name: AssignmentDestinationName(uint(i)), Value: s.Memory.Destination[i]})
					}
				}
				a.beginExit(0)
			}
		}
		return
	}
	noClick := input
	noClick.Click = false
	noClick.Confirm = false
	for i := 0; i < 4; i++ {
		if s.Values.CharacterVisible[i] && i != s.Selected {
			a.updateButton(&s.Characters[i], a.characterRect(i), characterIconAsset(i), 8, true, noClick, moved, hit)
		}
	}
	a.updateButton(&s.Action, actionRect, "sys/ta_action_bt1", 10, true, noClick, moved, hit)
	area := -1
	for i := 0; i < 9; i++ {
		if !s.Values.AreaVisible[i] {
			continue
		}
		areaOn := a.updateButton(&s.Areas[i], areaRects[i], areaButtonAssets[i], 0, true, input, moved, hit)
		symbolOn := a.updateButton(&s.Symbols[i], symbolRects[i], areaSymbolAssets[i], 0, true, input, moved, hit)
		if (areaOn || symbolOn) && input.Click {
			area = i
		}
	}
	if area >= 0 || input.Cancel {
		selected := s.Selected
		if area >= 0 {
			s.Memory.Destination[selected] = int32(area + 1)
		}
		s.Characters[selected] = Button{}
		s.Selected = -1
		sound := 4
		if area >= 0 {
			sound = 2
		}
		events.Sounds = append(events.Sounds, sound)
	}
}

func (a *AreaAssignment) advanceResult(click bool, events *Output) {
	s := &a.state
	s.ResultCount++
	s.ResultPulse = (s.ResultPulse + 1) % 16
	if int(s.ResultIndex) < len(s.Results) {
		row := s.Results[s.ResultIndex]
		duration := row.Gain * 5
		if !s.ResultHold && !s.ResultFlash && s.ResultCount == 0 {
			events.Sounds = append(events.Sounds, 5)
		}
		if !s.ResultHold && !s.ResultFlash && (s.ResultCount >= duration || click) {
			s.ResultCount = 0
			if int(s.Memory.PreviousCharacterState[row.Character]) != s.Values.CharacterState[row.Character] {
				s.ResultFlash = true
				events.Sounds = append(events.Sounds, 6)
			} else {
				s.ResultHold = true
			}
		} else if s.ResultFlash {
			if s.ResultCount >= 20 || click {
				s.ResultCount = 0
				s.ResultFlash = false
				s.ResultHold = true
			}
		} else if s.ResultHold && (s.ResultCount >= 50 || click) {
			// Click is consumed by the row change so it cannot also skip
			// the following area phase.
			click = false
			s.ResultCount = 0
			s.ResultIndex++
			if int(s.ResultIndex) < len(s.Results) {
				s.ResultHold = false
			}
		}
	}
	if int(s.ResultIndex) < len(s.Results) {
		return
	}
	if !s.AreaHold {
		if !s.AreaChanged {
			for i := 0; i < 9; i++ {
				if s.Values.AreaVisible[i] && s.Memory.AreaTarget[i] != 0 &&
					s.ResultAreaState[i] != int(s.Memory.PreviousAreaState[i]) {
					s.AreaChanged = true
					s.AreaFrame = 0
					s.ResultCount = 0
					sound := 7
					if s.ResultAreaState[i] < 5 {
						sound = 6
					}
					events.Sounds = append(events.Sounds, sound)
					break
				}
			}
		}
		if s.AreaChanged && s.ResultCount < 60 && click {
			s.ResultCount = 60
		}
		if !s.AreaChanged || s.ResultCount >= 60 {
			s.AreaHold = true
			if s.AreaChanged {
				s.ResultCount = 40
			} else {
				s.ResultCount = 0
			}
		}
	}
	if s.AreaHold && s.ResultCount < 40 && click {
		s.ResultCount = 40
	}
	if s.AreaHold && s.ResultCount >= 40 {
		if s.AreaChanged {
			for i := 0; i < 9; i++ {
				if s.Values.AreaVisible[i] && s.Memory.AreaTarget[i] != 0 {
					s.Memory.PreviousAreaState[i] = int32(s.ResultAreaState[i])
				}
			}
		}
		a.beginExit(0)
	}
}
