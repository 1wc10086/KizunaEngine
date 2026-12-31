package panel

import (
	"strconv"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
)

// appendBlit mirrors the reference blit(): zero-sized rectangles are dropped
// and every sprite defaults to the masked, fully opaque path. add is applied
// to all three channels, as the original does.
func appendBlit(out *[]Blit, asset string, rect Rect, sx, sy, opacity, add int, additive, translucent bool) {
	if rect.Width <= 0 || rect.Height <= 0 {
		return
	}
	*out = append(*out, Blit{
		Asset: asset, X: rect.X, Y: rect.Y, SourceX: sx, SourceY: sy,
		Width: rect.Width, Height: rect.Height, Alpha: true, OpacityPercent: opacity,
		AddRed: add, AddGreen: add, AddBlue: add, Additive: additive, Translucent: translucent,
	})
}

// appendSprite is the common masked blit with only a source X offset.
func appendSprite(out *[]Blit, asset string, rect Rect, sx int) {
	appendBlit(out, asset, rect, sx, 0, 100, 0, false, false)
}

// appendRuntimeHud converts the runtime date HUD records into panel blits.
// The shared HUD bypasses the assignment blit() helper, so zero-width entries
// (for example a zero power bar) are kept exactly like the original.
func appendRuntimeHud(output *[]Blit, hud []nnnruntime.Blit) {
	for _, b := range hud {
		*output = append(*output, Blit{
			Asset: b.Asset, X: b.X, Y: b.Y, SourceX: b.SX, SourceY: b.SY,
			Width: b.W, Height: b.H, Alpha: true, OpacityPercent: 100,
		})
	}
}

// appendRemainingDays reuses the runtime HUD: 99 is the game's infinity symbol.
func appendRemainingDays(output *[]Blit, days int, small bool) {
	hud := make([]nnnruntime.Blit, 0, 4)
	nnnruntime.AppendRemainingDays(&hud, days, small)
	appendRuntimeHud(output, hud)
}

// appendPower reuses the runtime blood-power portrait and pulsing bar.
func appendPower(output *[]Blit, power, pulse int) {
	hud := make([]nnnruntime.Blit, 0, 4)
	nnnruntime.AppendPower(&hud, power, pulse)
	appendRuntimeHud(output, hud)
}

// appendAreaEffect draws the animated area overlay and its additive glow.
// Values 5..6 use a slower half-rate animation in the original.
func appendAreaEffect(out *[]Blit, area, value, frame, slow int) {
	if value < 1 || value > 6 || area < 0 || area >= len(effectRects) {
		return
	}
	rect := effectRects[area]
	phase := frame
	if phase < 0 {
		phase = 0
	}
	imageFrame := (phase / slow) % 8
	if value >= 5 {
		imageFrame = (phase / slow) / 2
	}
	appendSprite(out, areaEffectAssets[value-1], rect, rect.Width*imageFrame)
	appendBlit(out, glowEffectAssets[value-1], rect, rect.Width*imageFrame, 0, 100, 0, true, false)
}

// Render builds the draw list without changing the panel state. It never
// produces sounds or writes; Advance owns those one-time events.
func (a *AreaAssignment) Render() Output {
	s := &a.state
	out := Output{Mode: s.Mode, Finished: s.Finished, Blits: make([]Blit, 0, 32)}
	background := "sys/map_bg01"
	if s.Values.Date.Moon == 10 {
		background = "sys/map_bg02"
	}
	out.Blits = append(out.Blits, Blit{Asset: background, Width: 800, Height: 600})
	moonBase := "sys/ta_moon_base01"
	if s.Values.Date.Easy == 1 {
		moonBase = "sys/ta_moon_base02"
	}
	appendSprite(&out.Blits, moonBase, Rect{0, 0, 100, 174}, 0)
	appendSprite(&out.Blits, "sys/ta_moon_pt01", Rect{10, 5, 50, 50}, (s.Values.Date.Moon-1)*50)
	if s.Values.Date.Easy == 1 {
		appendRemainingDays(&out.Blits, s.Values.Date.RemainingDays, true)
	}
	drawAreas := func(result bool) {
		for i := 0; i < 9; i++ {
			if !s.Values.AreaVisible[i] {
				continue
			}
			appendSprite(&out.Blits, areaSymbolAssets[i], symbolRects[i], s.Symbols[i].State*symbolRects[i].Width)
			appendSprite(&out.Blits, areaButtonAssets[i], areaRects[i], s.Areas[i].State*areaRects[i].Width)
			if s.Memory.AreaTarget[i] != 0 && (!result || s.ResultAreaState[i] != int(s.Memory.PreviousAreaState[i])) {
				value := int(s.Memory.PreviousAreaState[i])
				if result {
					value = s.ResultAreaState[i]
				}
				appendAreaEffect(&out.Blits, i, value, s.AreaFrame, s.Values.SlowPattern)
			}
		}
	}
	switch {
	case s.Mode == SelectionMode:
		drawAreas(false)
		for i := 0; i < 4; i++ {
			if !s.Values.CharacterVisible[i] || i == s.Selected {
				continue
			}
			rect := a.characterRect(i)
			b := s.Characters[i]
			if b.State != 0 && b.State != 1 {
				continue
			}
			atlas := pingpong(b.Phase/s.Values.SlowPattern, 8)
			if b.State == 1 {
				atlas = 8
			}
			appendSprite(&out.Blits, characterIconAsset(i), rect, atlas*rect.Width)
		}
		appendSprite(&out.Blits, "sys/ta_sysmenu1_base01", Rect{699, 0, 100, 65}, 0)
		appendSprite(&out.Blits, "sys/ta_sysmenu1_bt01", menuRect, s.Menu.State*100)
		if s.Action.Activated {
			frame := s.Action.ActivatedCount / s.Values.SlowPattern
			if s.Action.Ready {
				frame = 8
			}
			appendBlit(&out.Blits, "sys/ta_action_bt1", actionRect, frame*160, 130, 100, 0, false, false)
		} else if s.Action.State == 1 {
			appendBlit(&out.Blits, "sys/ta_action_bt1", actionRect, 0, 130, 100, 0, false, false)
		} else {
			// The idle animation has no source Y offset in the original.
			appendBlit(&out.Blits, "sys/ta_action_bt1", actionRect, pingpong(s.Action.Phase/s.Values.SlowPattern, 10)*160, 0, 100, 0, false, false)
		}
		if s.Values.Date.Easy == 1 {
			appendPower(&out.Blits, s.Values.Date.Power, s.Pulse)
		}
		if s.Selected >= 0 {
			slot := s.Selected
			rect := Rect{
				X:      coordinate(int64(s.PointerX)-int64(iconWidth[slot]/2), iconWidth[slot]),
				Y:      coordinate(int64(s.PointerY)-90, 94),
				Width:  iconWidth[slot],
				Height: 94,
			}
			appendSprite(&out.Blits, characterIconAsset(slot), rect, 8*iconWidth[slot])
		}
	case int(s.ResultIndex) < len(s.Results):
		row := s.Results[int(s.ResultIndex)]
		id := row.Character
		if found := indexOfCharacterID(id); found >= 0 {
			portrait := portraitIDs[found]
			old := int(s.Memory.PreviousCharacterState[id])
			now := s.Values.CharacterState[id]
			character := Rect{240, 97, 319, 342}
			alpha := 100
			if s.ResultHold && s.ResultCount >= 40 {
				alpha = (49 - s.ResultCount) * 10
			}
			add := 0
			if s.ResultFlash && s.ResultCount < 10 {
				add = (s.ResultCount + 1) * 25
			}
			if s.ResultFlash && s.ResultCount >= 10 {
				appendBlit(&out.Blits, resultCharacterAsset(portrait, now), character, 0, 0, 100, 255, false, false)
				appendBlit(&out.Blits, resultCharacterAsset(portrait, now), character, 0, 0, (s.ResultCount-9)*10, 0, false, true)
			} else {
				shown := old
				if s.ResultHold {
					shown = now
				}
				appendBlit(&out.Blits, resultCharacterAsset(portrait, shown), character, 0, 0, alpha, add, false,
					s.ResultHold && s.ResultCount >= 40)
			}
			pulse := pingpong(max(0, s.ResultPulse), 8)
			growing := !s.ResultHold && !s.ResultFlash
			units := int64(row.Base)
			if growing {
				units += int64(s.ResultCount / 5)
			} else {
				units += int64(row.Gain)
			}
			if units > 100 {
				units = 100
			}
			height := int(units) * 3
			bar := Rect{257, 421 - height, 63, height}
			if s.ResultFlash && s.ResultCount >= 10 {
				appendBlit(&out.Blits, "sys/ta_resultbar01", bar, pulse*63, 300-height, (s.ResultCount-9)*10, 0, false, true)
			} else {
				appendBlit(&out.Blits, "sys/ta_resultbar01", bar, pulse*63, 300-height, alpha, add, false,
					s.ResultHold && s.ResultCount >= 40)
			}
			if growing {
				appendBlit(&out.Blits, "sys/ta_resultbar01", Rect{257, 418 - height, 63, 3}, pulse*63, 297-height, 100, 0, false, false)
			}
		}
	case s.AreaChanged:
		drawAreas(true)
	}
	if !s.SuppressFade {
		if s.FadeIn > 0 {
			out.BlackPercent = s.FadeIn * 10
		} else {
			out.BlackPercent = max(0, s.FadeOut) * 10
		}
	}
	return out
}

// resultCharacterAsset is the original non-padded result portrait naming.
func resultCharacterAsset(portrait, state int) string {
	return "sys/ta_resultchara" + strconv.Itoa(portrait) + strconv.Itoa(state)
}
