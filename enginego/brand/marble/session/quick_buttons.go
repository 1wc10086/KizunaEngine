package session

import (
	"fmt"
	"image"

	"kizuna/enginego/brand/marble/stage"
)

type quickButton struct {
	Action      panelAction
	Sheet       int
	Source      image.Rectangle
	At          image.Point
	WindowSide  int // 1: show the move-up button; 2: show the move-down button
	StateHeight int // legacy atlas with three states stacked above one another
}

// QB_* entries carry the atlas number, tile size, destination and source
// origin. Sheet 1 moves with the text window, while sheet 2 uses stage pixels.
func readQuickButtons(config map[string]string) []quickButton {
	var buttons []quickButton
	for _, binding := range [...]struct {
		key    string
		action panelAction
		side   int
	}{
		{"QB_MS", actionSkip, 0}, {"QB_AT", actionAuto, 0}, {"QB_WC", actionHide, 0},
		{"QB_QS", actionQuickSave, 0}, {"QB_QL", actionQuickLoad, 0},
		{"QB_BL", actionBacklog, 0}, {"QB_VR", actionVoice, 0}, {"QB_CF", actionSettings, 0},
		{"QB_M1", actionWindowPosition, 1}, {"QB_M2", actionWindowPosition, 2},
		{"QB_A+", actionAutoFaster, 0}, {"QB_A-", actionAutoSlower, 0},
		{"QB_S1", actionStatus, 0},
	} {
		row := fields(config[binding.key])
		if len(row) != 7 {
			continue
		}
		var v [7]int
		valid := true
		for i, f := range row {
			n, err := integer(f)
			if err != nil || n < 0 || n > 8192 {
				valid = false
				break
			}
			v[i] = n
		}
		if valid && (v[0] == 1 || v[0] == 2) && v[1] > 0 && v[2] > 0 {
			buttons = append(buttons, quickButton{
				Action: binding.action, Sheet: v[0], WindowSide: binding.side,
				Source: image.Rect(v[5], v[6], v[5]+v[1], v[6]+v[2]),
				At:     image.Pt(v[3], v[4]),
			})
		}
	}
	return buttons
}

func (s *Session) messageWindowOffset() image.Point {
	if s.messageAtTop {
		return image.Pt(0, s.edition.WindowTopY-s.edition.Text[0].Window.Min.Y)
	}
	return image.Point{}
}

func (s *Session) quickButtonBounds(button quickButton) image.Rectangle {
	if button.WindowSide == 1 && s.messageAtTop || button.WindowSide == 2 && !s.messageAtTop {
		return image.Rectangle{}
	}
	at := button.At
	if button.Sheet != 2 {
		if s.fullText() {
			return image.Rectangle{}
		}
		at = at.Add(s.edition.Text[0].Window.Min).Add(s.messageWindowOffset())
	}
	return image.Rectangle{Min: at, Max: at.Add(button.Source.Size())}
}

func (s *Session) quickButtonTexture(button quickButton, state int) string {
	if button.Sheet <= 0 {
		return s.legacyQuickTexture(button, state)
	}
	asset := fmt.Sprintf("SYS_QBTN%d", button.Sheet) + [...]string{"", "_OM", "_ON"}[state]
	key := fmt.Sprintf("#quick:%s:%v", asset, button.Source)
	if s.generated[key] != nil {
		return key
	}
	img, err := s.render.Image(asset)
	if err != nil {
		return ""
	}
	texture, err := verticalCoverage(img, button.Source)
	if err != nil {
		return ""
	}
	s.generated[key] = texture
	return key
}

func (s *Session) paintQuickButtons(f *stage.Frame, pt image.Point) {
	for _, button := range s.edition.QuickButtons {
		bounds := s.quickButtonBounds(button)
		if bounds.Empty() {
			continue
		}
		state := 0
		if pt.In(bounds) && s.actionEnabled(button.Action) {
			state = 1
		}
		if button.Action == actionAuto && s.lastAuto || button.Action == actionSkip && s.lastSkip {
			state = 2
		}
		key := s.quickButtonTexture(button, state)
		if key == "" && state != 0 {
			key = s.quickButtonTexture(button, 0)
		}
		if key != "" {
			f.Add(stage.Sprite(key, bounds.Min.X, bounds.Min.Y))
		}
	}
}

// The two earlier executables embed six parallel tables for their quickbar.
// Both use side-by-side coverage with the three states stacked vertically.
func legacyQuickButtons(edition string) []quickButton {
	var at image.Point
	var size image.Point
	var rows []panelAction
	switch edition {
	case "elf_twin_p":
		at, size = image.Pt(591, 3), image.Pt(79, 17)
		rows = []panelAction{actionHide, actionQuickSave, actionQuickLoad, actionVoice, actionAuto, actionSkip, actionBacklog}
	case "val_g":
		at, size = image.Pt(612, 6), image.Pt(56, 19)
		rows = []panelAction{actionQuickSave, actionQuickLoad, actionVoice, actionAuto, actionBacklog, actionSkip, actionSettings}
	}
	var buttons []quickButton
	for i, action := range rows {
		delta := image.Pt(0, i*size.Y)
		buttons = append(buttons, quickButton{
			Action: action, At: at.Add(delta), StateHeight: len(rows) * size.Y,
			Source: image.Rectangle{Min: delta, Max: delta.Add(size)},
		})
	}
	if edition == "val_g" {
		buttons = append(buttons, quickButton{Action: actionHide, At: image.Pt(638, 4),
			Source: image.Rect(0, 0, 24, 20), StateHeight: 20, Sheet: -1})
	}
	return buttons
}

func (s *Session) legacyQuickTexture(button quickButton, state int) string {
	asset := "SYS_QBTN"
	if button.Sheet == -1 {
		asset = "SYS_QBTN2"
	}
	key := "#quick-" + asset
	if s.coveredTexture(asset, key) == nil {
		return ""
	}
	rect := button.Source.Add(image.Pt(0, state*button.StateHeight))
	texture := s.generated[key]
	if !rect.In(texture.Bounds()) {
		return ""
	}
	crop := key + rect.String()
	if s.generated[crop] == nil {
		// coveredTexture always returns NRGBA backed by the shared atlas. The
		// crop is immutable, so it can share pixels with the other states.
		s.generated[crop] = texture.(*image.NRGBA).SubImage(rect)
	}
	return crop
}

func (s *Session) coveredTexture(asset, key string) image.Image {
	if img := s.generated[key]; img != nil {
		return img
	}
	img, err := s.render.Image(asset)
	if err != nil {
		return nil
	}
	b := img.Bounds()
	if b.Dx() < 2 || b.Dx()%2 != 0 {
		return nil
	}
	texture, err := sheetCoverage(img, b.Dx()/2, b.Dy(), 0)
	if err != nil {
		return nil
	}
	s.generated[key] = texture
	return texture
}

func (s *Session) fullText() bool {
	return s.textMode != 0 || s.reg("S004") != 0
}
