package session

import (
	"fmt"
	"image"
	"math"
	"strings"

	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

type textLayout struct {
	Window image.Rectangle
	Origin image.Point
	Pitch  image.Point
	Cells  image.Point
}

type edition struct {
	Title        string
	Names        [2]string
	Text         [2]textLayout
	WindowTopY   int
	NamePlate    image.Rectangle
	NameRelative bool
	Wait         image.Rectangle
	WaitRelative bool
	WaitFrames   int
	WaitTicks    int
	ChoiceY      int
	ChoicePitch  int
	ChoiceExpand int
	ChoiceTextY  int
	QuickButtons []quickButton
	AutoSpeed    autoSpeedControl
	FontSize     int
	FontFamily   int
	TextColor    uint32
	FullAlpha    uint8
	PanelOrigin  image.Point
	PanelYes     image.Point
	PanelNo      image.Point
	UsePanel     bool
	Volume       [4]int
	NativeConfig map[string]string
}

func legacyEdition() edition {
	return edition{
		Names: [2]string{"想念", "琢磨"},
		Text: [2]textLayout{
			{image.Rect(0, 412, 800, 562), image.Pt(88, 420), image.Pt(11, 36), image.Pt(57, 4)},
			{image.Rect(16, 17, 784, 564), image.Pt(32, 33), image.Pt(11, 28), image.Pt(57, 19)},
		},
		ChoiceY: 234, ChoicePitch: 50, ChoiceExpand: 20,
		FontSize: 22, TextColor: 0xa0000000, FullAlpha: 160,
		Volume: [4]int{100, 100, 100, 100},
	}
}

// Pre-_CONFIG releases loaded these defaults from constants in EXE.DAT
// beside the PlayerName and PlayerName2 registry keys. The cipher and title
// artwork identify that layout without depending on an install directory.
func (s *Session) embeddedEdition() edition {
	e := legacyEdition()
	switch s.packs.ScriptEdition() {
	case "byoutou":
		e.Names = [2]string{"朝比奈", "琢磨"}
		e.Wait, e.WaitFrames, e.WaitTicks = image.Rect(704, 520, 736, 550), 4, 1
	case "nanako":
		e.Names = [2]string{"太郎", "山田"}
		e.Wait, e.WaitFrames, e.WaitTicks = image.Rect(712, 525, 736, 565), 10, 1
	case "val1":
		e.Names = [2]string{"デューク", "ディー"}
		e.Wait, e.WaitFrames, e.WaitTicks = image.Rect(712, 525, 736, 549), 16, 1
	case "yu_ko_dc":
		e.Names = [2]string{"慶介", "なまえ"}
		e.Wait, e.WaitFrames, e.WaitTicks = image.Rect(712, 514, 744, 539), 4, 1
	case "mofukuduma":
		if s.isImage("ATOP03") {
			e.Title = "－喪服妻－「許してアナタ・・・私、弱い未亡人です」"
		}
		e.Wait, e.WaitFrames, e.WaitTicks = image.Rect(712, 520, 744, 545), 4, 1
	}
	return e
}

func boundedConfig(m map[string]string, key string, def, lo, hi int) int {
	v, err := integer(m[key])
	if err != nil || v < lo || v > hi {
		return def
	}
	return v
}

// _CONFIG replaces setup constants in the later executable. Only consume
// in-game settings; registry strings and installer pack counts are not paths.
func readEdition(base edition, data []byte) (edition, error) {
	if len(data) > 65536 {
		return base, fmt.Errorf("marble: _CONFIG is too large")
	}
	props := make(map[string]string)
	for _, record := range script.Records(data) {
		for _, line := range strings.Split(record.Text, "\n") {
			key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok {
				continue
			}
			key = strings.ToUpper(strings.TrimSpace(key))
			if key != "NAME" {
				props[key] = strings.TrimSpace(value)
			}
		}
	}
	get := func(k string, def, hi int) int { return boundedConfig(props, k, def, 0, hi) }
	box := func(x, y, w, h string, fallback image.Rectangle) image.Rectangle {
		p := image.Pt(get(x, fallback.Min.X, stage.Width), get(y, fallback.Min.Y, stage.Height))
		return image.Rectangle{Min: p, Max: p.Add(image.Pt(get(w, fallback.Dx(), stage.Width), get(h, fallback.Dy(), stage.Height)))}
	}
	base.NativeConfig = props
	base.Title = props["TITLE"]
	for i, key := range [...]string{"DEFAULT_NAME", "DEFAULT_NAME2"} {
		if val, ok := props[key]; ok {
			base.Names[i] = val
		}
	}
	base.FontSize = boundedConfig(props, "FONT_SIZE", base.FontSize, 18, 24)
	font := strings.ReplaceAll(props["FONT_NAME"], "　", " ")
	switch {
	case strings.Contains(font, "明朝"):
		base.FontFamily = 2
	case strings.Contains(font, "ＭＳ ゴシック"):
		base.FontFamily = 1
	}
	lay := &base.Text[0]
	lay.Window = box("TXW_OFS_X", "TXW_OFS_Y", "TXW_SIZE_X", "TXW_SIZE_Y", lay.Window)
	base.WindowTopY = get("TXW_OFS_Y2", lay.Window.Min.Y, stage.Height)
	lay.Origin = lay.Window.Min.Add(image.Pt(get("TX_OFS_X", 0, stage.Width), boundedConfig(props, "TX_OFS_Y", 0, -stage.Height, stage.Height)))
	lay.Pitch = image.Pt(boundedConfig(props, "TX_PITCH_X", 11, 1, 200), boundedConfig(props, "TX_PITCH_Y", 36, 1, 200))
	lay.Cells = image.Pt(boundedConfig(props, "MOJI_MAX_X", 42, 1, 200), boundedConfig(props, "MOJI_MAX_Y", 4, 1, 50))
	lay = &base.Text[1]
	lay.Origin = image.Pt(get("TX2_OFS_X", 32, stage.Width), get("TX2_OFS_Y", 32, stage.Height))
	lay.Pitch = image.Pt(boundedConfig(props, "TX2_PITCH_X", 13, 1, 200), boundedConfig(props, "TX2_PITCH_Y", 40, 1, 200))
	lay.Cells = image.Pt(boundedConfig(props, "MOJI_MAX2_X", 52, 1, 200), boundedConfig(props, "MOJI_MAX2_Y", 12, 1, 50))
	base.NamePlate = box("NP_OFS_X", "NP_OFS_Y", "NP_SZ_X", "NP_SZ_Y", base.NamePlate)
	_, base.NameRelative = props["NP_TYPE"]
	base.Wait = box("CLICK_WAIT_OFS_X", "CLICK_WAIT_OFS_Y", "CLICK_WAIT_SIZE_X", "CLICK_WAIT_SIZE_Y", base.Wait)
	// The relocatable windows store this cursor relative to their plate.
	_, base.WaitRelative = props["TXW_OFS_Y2"]
	base.WaitFrames = get("CLICK_WAIT_PAT", 0, 256)
	base.WaitTicks = boundedConfig(props, "CLICK_WAIT_TIMING", 1, 1, 100)
	base.ChoiceY = get("SELECT_Y_POS", base.ChoiceY, stage.Height)
	base.ChoicePitch = boundedConfig(props, "SELECT_Y_PITCH", base.ChoicePitch, 1, stage.Height)
	base.ChoiceExpand = get("SELECT_EXPAND", base.ChoiceExpand, stage.Width/2)
	base.ChoiceTextY = boundedConfig(props, "SELECT_TXT_OY", 0, -stage.Height, stage.Height)
	base.QuickButtons = readQuickButtons(props)
	r, g, b := get("TXW_COLOR_R", 0, 255), get("TXW_COLOR_G", 0, 255), get("TXW_COLOR_B", 0, 255)
	base.TextColor = uint32(get("TXW_ALPHA", int(base.TextColor>>24), 255))<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
	base.FullAlpha = uint8(get("TXW_ALPHA2", int(base.FullAlpha), 255))
	point := func(key string) image.Point {
		f := fields(props[key])
		if len(f) != 2 {
			return image.Point{}
		}
		x, _ := integer(f[0])
		y, _ := integer(f[1])
		return image.Pt(min(stage.Width, max(0, x)), min(stage.Height, max(0, y)))
	}
	base.UsePanel = get("PANEL_USE", 0, 1) != 0
	base.PanelOrigin, base.PanelYes, base.PanelNo = point("PANEL_BASE"), point("PANEL_YES"), point("PANEL_NO")
	for i, key := range [...]string{"VOLUME1", "VOLUME2", "VOLUME3", "VOLUME4"} {
		// DirectSound volume is a signed level in hundredths of a dB. The
		// portable options and device events use linear amplitude instead.
		if v, err := integer(props[key]); err == nil && v >= -10000 && v <= 0 {
			base.Volume[i] = int(math.Round(100 * math.Pow(10, float64(v)/2000)))
		}
	}
	return base, nil
}

func (e edition) defaults() options {
	o := defaultOptions()
	o.Names, o.FontSize, o.FontFamily, o.TextBackground, o.Volume = e.Names, e.FontSize, e.FontFamily, e.TextColor, e.Volume
	return o
}
