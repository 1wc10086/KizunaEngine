package session

import (
	"image"

	"kizuna/enginego/brand/marble/stage"
)

type autoSpeedControl struct {
	At, Dot     image.Point
	Size, Steps int
	Window      bool
	Across      bool
}

func readAutoSpeed(config map[string]string, edition string) autoSpeedControl {
	if steps := boundedConfig(config, "SPD_MAX", 0, 1, 32); steps != 0 {
		// SPD_TW 1/2 follows the text window; 3/4 uses screen coordinates.
		return autoSpeedControl{
			At: image.Pt(boundedConfig(config, "SPD_OFS_X", 0, 0, stage.Width), boundedConfig(config, "SPD_OFS_Y", 0, 0, stage.Height)),
			Dot: image.Pt(boundedConfig(config, "SPD_DOT_OFS_X", 0, 0, 128),
				boundedConfig(config, "SPD_DOT_OFS_Y", boundedConfig(config, "SPD_DOT_OFS", 0, 0, 128), 0, 128)),
			Size: boundedConfig(config, "SPD_DOT_SIZE", 10, 1, 64), Steps: steps,
			Window: boundedConfig(config, "SPD_TW", 1, 1, 4) <= 2,
			Across: config["SPD_DIR"] == "1",
		}
	}
	switch edition {
	case "val_g":
		return autoSpeedControl{At: image.Pt(700, 0), Dot: image.Pt(2, 7), Size: 8, Steps: 16, Window: true}
	case "elf_twin_p":
		return autoSpeedControl{At: image.Pt(674, 0), Dot: image.Pt(0, 8), Size: 12, Steps: 10, Window: true}
	}
	return autoSpeedControl{}
}

const autoSpeedBar, autoSpeedDots = "#marble-auto-bar", "#marble-auto-dots"

func (s *Session) autoSpeedBounds() image.Rectangle {
	control := s.edition.AutoSpeed
	if control.Steps < 2 || (control.Window && s.fullText()) {
		return image.Rectangle{}
	}
	if img := s.coveredTexture("SYS_AUTOBAR", autoSpeedBar); img != nil {
		at := control.At
		if control.Window {
			at = at.Add(s.edition.Text[0].Window.Min).Add(s.messageWindowOffset())
		}
		return image.Rectangle{Min: at, Max: at.Add(img.Bounds().Size())}
	}
	return image.Rectangle{}
}

func (s *Session) paintAutoSpeed(f *stage.Frame) {
	bounds := s.autoSpeedBounds()
	if bounds.Empty() {
		return
	}
	f.Add(stage.Sprite(autoSpeedBar, bounds.Min.X, bounds.Min.Y))
	img := s.coveredTexture("SYS_AUTO", autoSpeedDots)
	if img == nil {
		return
	}
	control := s.edition.AutoSpeed
	// Higher Go speed means a shorter delay. Original vertical bars fill
	// from the bottom while horizontal versions fill from the left.
	filled := 1 + (control.Steps-1)*s.settings().AutoSpeed/100
	size := img.Bounds().Size()
	if !control.Across && size.Y >= bounds.Dy() {
		y := control.Dot.Y + (control.Steps-filled)*control.Size
		crop := image.Rect(0, min(y, size.Y), size.X, size.Y)
		if !crop.Empty() {
			f.Add(stage.Piece(autoSpeedDots, crop, bounds.Min.X, bounds.Min.Y+crop.Min.Y))
		}
		return
	}
	for i := range filled {
		at := bounds.Min.Add(control.Dot)
		if control.Across {
			at.X += i * control.Size
		} else {
			at.Y += (control.Steps - i - 1) * control.Size
		}
		layer := stage.Sprite(autoSpeedDots, at.X, at.Y)
		layer.Clip = bounds
		f.Add(layer)
	}
}

func (s *Session) changeAutoSpeedAt(pt image.Point) bool {
	bounds := s.autoSpeedBounds()
	if !pt.In(bounds) {
		return false
	}
	control := s.edition.AutoSpeed
	pos := pt.Sub(bounds.Min).Sub(control.Dot)
	dot := pos.X / control.Size
	if !control.Across {
		dot = control.Steps - 1 - pos.Y/control.Size
	}
	s.setAutoSpeed((dot*100 + (control.Steps-1)/2) / (control.Steps - 1))
	return true
}

func (s *Session) setAutoSpeed(speed int) {
	speed = min(100, max(0, speed))
	if s.settings().AutoSpeed != speed {
		s.settings().AutoSpeed = speed
		s.advanceAt = 0
		s.globalDirty = true
		s.dirty()
	}
}
