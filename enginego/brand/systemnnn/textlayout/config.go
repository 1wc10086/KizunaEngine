package textlayout

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits copied from DialogueLayout.
const (
	// MaxVariants bounds the window image variant table.
	MaxVariants = 256
	// MaxLayouts bounds the font-size layout table.
	MaxLayouts = 64
)

// Clamp restricts value to [low,high], matching Math.max(low,Math.min(value,high)).
func Clamp(value, low, high int) int {
	return max(low, min(value, high))
}

// Value looks up a config key (case-insensitively, like the Java code that
// lowercased every lookup) and returns fallback for missing or empty values.
func Value(values map[string]string, key, fallback string) string {
	v := values[strings.ToLower(key)]
	if v == "" {
		return fallback
	}
	return v
}

// Number reads an integer from an ini-style map.
//
// Only the first whitespace-delimited token of the trimmed value is parsed,
// mirroring Integer.parseInt(v.substring(0,end)); any parse failure returns
// fallback. Parsing is ASCII decimal; SystemNNN configs are ASCII.
func Number(values map[string]string, key string, fallback int) int {
	v := strings.TrimSpace(Value(values, key, ""))
	end := 0
	for end < len(v) {
		r, size := utf8.DecodeRuneInString(v[end:])
		if unicode.IsSpace(r) {
			break
		}
		end += size
	}
	n, err := strconv.Atoi(v[:end])
	if err != nil {
		return fallback
	}
	return n
}

// Counts is the window image table shape: config x script x font variants.
type Counts struct {
	Config int
	Script int
	Font   int
}

// Size is the number of window variants.
func (c Counts) Size() int {
	return c.Config * c.Script * c.Font
}

// TextSetting is one font-size layout entry (DialogueLayout.Text): where the
// body starts, where it advances, and the inter-glyph spacing.
type TextSetting struct {
	Font  int
	X     int
	Y     int
	NextX int
	NextY int
	Space int
}

// NameSetting is one speaker-name layout entry (DialogueLayout.Name).
type NameSetting struct {
	X         int
	Y         int
	Font      int
	Space     int
	Columns   int
	Alignment int
	CellWidth int
}

// PrintX returns the name's left edge.
//
// Alignment 0 is left, 1 centers, 2 right-aligns over Columns cells; the
// shift is computed in 64-bit like the Java reference and saturated to the
// int32 range before being added to X.
func (n NameSetting) PrintX(name string) int {
	if n.Alignment == 0 {
		return n.X
	}
	length := utf8.RuneCountInString(name)
	divisor := 1
	if n.Alignment == 1 {
		divisor = 2
	}
	shift := int64(max(0, n.Columns-length)) * int64(n.CellWidth+n.Space) / int64(divisor)
	v := int64(n.X) + shift
	if v < math.MinInt32 {
		v = math.MinInt32
	}
	if v > math.MaxInt32 {
		v = math.MaxInt32
	}
	return int(v)
}

// Message is a dialogue row split into an optional name row and a body.
type Message struct {
	Name       string
	Body       string
	NameWindow bool
}

// WindowBand is one layer of the message window image: which source row to
// read, at what size, with what alpha.
type WindowBand struct {
	SrcY   int
	Width  int
	Height int
	Alpha  int
}

// SharedConfig is the engine-wide UI override the Java code passed as
// GameUiAssets.SharedConfig. Nil means "use the ini values".
type SharedConfig struct {
	MessageFontSize int
	PrintX          int
	PrintY          int
	NextX           int
	NextY           int
	LPrintX         int
	LPrintY         int
	LNextX          int
	LNextY          int
	ScreenWidth     int
	ScreenHeight    int
	SingleByte      bool
}

// CursorName resolves the cursor image variant:
//
//	filenameCursorN with cursorNumberScript x cursorNumberConfig cells.
//
// When both axes have variants, keys are "prefix_script_config"; otherwise
// the single active axis is used. PC builds first read the "_1_1" (or "_1")
// override before the requested cell, so a missing variant inherits the
// first cell instead of the base name.
func CursorName(config map[string]string, kind, scriptVariant, configVariant int) string {
	key := "filenameCursor" + strconv.Itoa(kind+1)
	base := Value(config, key, Value(config, "filenameCursor1", "mes_cur"))
	scripts := Clamp(Number(config, "cursorNumberScript", 1), 1, 64)
	settings := Clamp(Number(config, "cursorNumberConfig", 1), 1, 64)
	if scripts == 1 && settings == 1 {
		return base
	}
	script := Clamp(scriptVariant, 0, scripts-1) + 1
	setting := Clamp(configVariant, 0, settings-1) + 1
	both := scripts > 1 && settings > 1
	if both {
		base = Value(config, key+"_1_1", base)
	} else {
		base = Value(config, key+"_1", base)
	}
	axis := setting
	if scripts > 1 {
		axis = script
	}
	if both {
		return Value(config, key+"_"+strconv.Itoa(script)+"_"+strconv.Itoa(setting), base)
	}
	return Value(config, key+"_"+strconv.Itoa(axis), base)
}

// ParseCounts reads the window variant table dimensions from config.
func ParseCounts(config map[string]string) Counts {
	c := Clamp(Number(config, "windowNumberConfig", 1), 1, 16)
	s := Clamp(Number(config, "windowNumberScript", 1), 1, 16)
	f := Clamp(Number(config, "windowNumberFontSizeType", 1), 1, MaxVariants/(c*s))
	return Counts{Config: c, Script: s, Font: f}
}

// LayoutIndex maps (script, config, font) to the flat variant index, clamping
// each axis like the Java reference.
func LayoutIndex(n Counts, script, config, font int) int {
	j := Clamp(script, 0, n.Script-1)
	i := Clamp(config, 0, n.Config-1)
	k := Clamp(font, 0, n.Font-1)
	return k*n.Script*n.Config + j*n.Config + i
}

// VariantKey builds the ini key for one variant:
// prefix + "script_config" (both axes) or prefix + "axis", plus "_FontN" for
// non-zero font types.
func VariantKey(prefix string, n Counts, script, config, font int) string {
	suffix := ""
	if n.Script > 1 && n.Config > 1 {
		suffix = strconv.Itoa(script+1) + "_" + strconv.Itoa(config+1)
	} else {
		axis := config
		if n.Script > 1 {
			axis = script
		}
		suffix = strconv.Itoa(axis + 1)
	}
	key := prefix + suffix
	if font > 0 {
		key += "_Font" + strconv.Itoa(font)
	}
	return key
}

// Names resolves every window image name, falling back to the base key.
func Names(values map[string]string, prefix, defaultName string, n Counts) []string {
	result := make([]string, n.Size())
	base := Value(values, prefix, defaultName)
	for k := 0; k < n.Font; k++ {
		for j := 0; j < n.Script; j++ {
			for i := 0; i < n.Config; i++ {
				result[LayoutIndex(n, j, i, k)] = Value(values, VariantKey(prefix, n, j, i, k), base)
			}
		}
	}
	return result
}

// TextLayouts is TextLayoutsShared with no shared UI override.
func TextLayouts(values map[string]string) []TextSetting {
	return TextLayoutsShared(values, nil)
}

// TextLayouts builds the font-size layout table (DialogueLayout.layouts).
//
// fontSizeTypeNumber selects 1..MaxLayouts entries. Font sizes are capped at
// 72 but not floored, matching the reference (a negative ini value stays
// negative).
func TextLayoutsShared(values map[string]string, shared *SharedConfig) []TextSetting {
	count := Clamp(Number(values, "fontSizeTypeNumber", 0), 0, MaxLayouts-1) + 1
	font := Number(values, "fontSize", 24)
	x := Number(values, "printX", 100)
	y := Number(values, "printY", 100)
	nx := Number(values, "nextX", 0)
	ny := Number(values, "nextY", font+6)
	space := Number(values, "space", 1)
	if shared != nil {
		font = shared.MessageFontSize
		x, y, nx, ny = shared.PrintX, shared.PrintY, shared.NextX, shared.NextY
	}
	font = min(72, font)
	result := make([]TextSetting, count)
	result[0] = TextSetting{Font: font, X: x, Y: y, NextX: nx, NextY: ny, Space: space}
	for i := 1; i < count; i++ {
		suffix := strconv.Itoa(i)
		result[i] = TextSetting{
			Font:  min(72, Number(values, "fontSizeByFontSizeType"+suffix, font)),
			X:     Number(values, "printXByFontSizeType"+suffix, x),
			Y:     Number(values, "printYByFontSizeType"+suffix, y),
			NextX: Number(values, "nextXByFontSizeType"+suffix, nx),
			NextY: Number(values, "nextYByFontSizeType"+suffix, ny),
			Space: Number(values, "spaceByFontSizeType"+suffix, space),
		}
	}
	return result
}

// SelectTextLayout clamps a font type index into layouts. An empty table
// yields the zero setting instead of the Java ArrayIndexOutOfBounds.
func SelectTextLayout(layouts []TextSetting, font int) TextSetting {
	if len(layouts) == 0 {
		return TextSetting{}
	}
	return layouts[Clamp(font, 0, len(layouts)-1)]
}

// NameLayouts builds the speaker-name layout table.
//
// The type-zero entry caches its spacing before nameSpace is read: with more
// than one font type it uses 1, otherwise the configured nameSpace. That is a
// PC quirk preserved from DialogueLayout.nameLayouts.
func NameLayouts(values map[string]string, normal []TextSetting, singleByte bool) []NameSetting {
	if len(normal) == 0 {
		return nil
	}
	x := Number(values, "nameX", normal[0].X-normal[0].NextX)
	y := Number(values, "nameY", normal[0].Y-normal[0].NextY)
	font := Clamp(Number(values, "nameFontSize", 20), 1, 72)
	space := Clamp(Number(values, "nameSpace", 1), -1024, 1024)
	columns := Clamp(Number(values, "nameLengthMax", 5), 0, 4096)
	alignment := Number(values, "nameCenterFlag", 1)
	cellWidth := font
	if singleByte {
		cellWidth = font / 2
	}
	firstSpace := space
	if len(normal) > 1 {
		firstSpace = 1
	}
	result := make([]NameSetting, len(normal))
	result[0] = NameSetting{
		X: x, Y: y, Font: font, Space: firstSpace,
		Columns: columns, Alignment: alignment, CellWidth: cellWidth,
	}
	for i := 1; i < len(result); i++ {
		suffix := strconv.Itoa(i)
		result[i] = NameSetting{
			X:         Number(values, "nameXByFontSizeType"+suffix, x),
			Y:         Number(values, "nameYByFontSizeType"+suffix, y),
			Font:      font,
			Space:     Clamp(Number(values, "nameSpaceByFontSizeType"+suffix, space), -1024, 1024),
			Columns:   columns,
			Alignment: alignment,
			CellWidth: cellWidth,
		}
	}
	return result
}

// SplitMessage separates the first row as a speaker name.
//
// print=false (LPRINT) keeps the whole text as body. showName=false keeps the
// first row in the body but still reports a recognized name window.
// automatic requires the first row to exist in the name palette; when it does
// not, the row stays in the body.
func SplitMessage(text string, print, showName, automatic bool, names map[string]struct{}) Message {
	if !print {
		return Message{Name: "", Body: text, NameWindow: false}
	}
	end := strings.IndexByte(text, '\n')
	first := text
	if end >= 0 {
		first = text[:end]
	}
	_, known := names[first]
	recognized := automatic && known
	if !showName || (automatic && !recognized) {
		return Message{Name: "", Body: text, NameWindow: recognized}
	}
	body := ""
	if end >= 0 {
		body = text[end+1:]
	}
	return Message{Name: first, Body: body, NameWindow: recognized}
}

// UsesNameTable reports whether the name color table (namecol.xtx/fxf) is
// needed: nameColorChangeFlag defaults on, and automatic name windows also
// consult it.
func UsesNameTable(values map[string]string) bool {
	return Number(values, "nameColorChangeFlag", 1) != 0 || Number(values, "autoNameWindowFlag", 0) != 0
}

// LongLayouts is LongLayoutsShared with no shared UI override.
func LongLayouts(values map[string]string, normal []TextSetting) []TextSetting {
	return LongLayoutsShared(values, normal, nil)
}

// LongLayouts builds the backlog (LPRINT) layout table: same fonts and
// spacing as the normal table, but a separate origin and advance.
func LongLayoutsShared(values map[string]string, normal []TextSetting, shared *SharedConfig) []TextSetting {
	if len(normal) == 0 {
		return nil
	}
	x := Number(values, "LPrintX", 100)
	y := Number(values, "LPrintY", 100)
	nx := Number(values, "LNextX", normal[0].NextX)
	ny := Number(values, "LNextY", normal[0].NextY)
	if shared != nil {
		x, y, nx, ny = shared.LPrintX, shared.LPrintY, shared.LNextX, shared.LNextY
	}
	result := make([]TextSetting, len(normal))
	for i := range result {
		result[i] = TextSetting{
			Font: normal[i].Font, X: x, Y: y, NextX: nx, NextY: ny, Space: normal[i].Space,
		}
	}
	return result
}

// LineX is the x coordinate of logical row on a line: X + row*NextX,
// clamped to [0,right-1] and computed in 64-bit to avoid overflow.
func LineX(layout TextSetting, row, right int) int {
	v := int64(layout.X) + int64(row)*int64(layout.NextX)
	v = max(0, min(int64(right-1), v))
	return int(v)
}

// WindowBands splits the message window image into source bands.
//
// layers bit 1 (value 2) is the name-window underlay, bit 0 (value 1) is the
// opaque border; the translucent body is emitted when opacity is non-zero.
// Alpha uses (opacity*255+50)/100, rounding like the Java code.
func WindowBands(width, height, layers, opacity int) []WindowBand {
	if width <= 0 || height <= 0 {
		return []WindowBand{}
	}
	clampedOpacity := Clamp(opacity, 0, 100)
	count := 0
	if layers&2 != 0 {
		count++
	}
	if clampedOpacity > 0 {
		count++
	}
	if layers&1 != 0 {
		count++
	}
	bands := make([]WindowBand, 0, count)
	if layers&2 != 0 {
		srcY := height
		if layers&1 != 0 {
			srcY = height * 2
		}
		bands = append(bands, WindowBand{SrcY: srcY, Width: width, Height: height, Alpha: 255})
	}
	if clampedOpacity > 0 {
		alpha := 255
		if clampedOpacity < 100 {
			alpha = (clampedOpacity*255 + 50) / 100
		}
		bands = append(bands, WindowBand{SrcY: 0, Width: width, Height: height, Alpha: alpha})
	}
	if layers&1 != 0 {
		bands = append(bands, WindowBand{SrcY: height, Width: width, Height: height, Alpha: 255})
	}
	return bands
}

// Plane key flags used by the Android story plane handshake.
const (
	// PlaneUIHidden marks a presented plane that still has UI on top.
	PlaneUIHidden = 1 << 16
	// PlaneTextComplete marks a presented DIALOGUE plane whose text finished.
	PlaneTextComplete = 1 << 17
)

// PlaneGateTimeoutMS is how long the player waits for the presented plane.
const PlaneGateTimeoutMS int64 = 250

// EvaluatePlaneGate results.
const (
	GateHold = iota
	GateMatched
	GateBypassed
	GateTimedOut
)

// ComposePlaneKey builds a 6-int plane key without the text-complete bit.
func ComposePlaneKey(expected []int, uiHidden bool, choicePage int) [6]int {
	return ComposePlaneKeyComplete(expected, uiHidden, choicePage, false)
}

// ComposePlaneKeyComplete builds a 6-int plane key: the first five expected
// fields, then flags and the 16-bit choice page.
func ComposePlaneKeyComplete(expected []int, uiHidden bool, choicePage int, textComplete bool) [6]int {
	var key [6]int
	for i := 0; i < len(expected) && i < 5; i++ {
		key[i] = expected[i]
	}
	if uiHidden {
		key[5] |= PlaneUIHidden
	} else if textComplete {
		key[5] |= PlaneTextComplete
	}
	key[5] |= max(0, choicePage) & 0xffff
	return key
}

// PlaneKeyMatches reports whether a presented plane matches the expected one
// and is not hidden by UI.
func PlaneKeyMatches(presented, expected []int) bool {
	if presented == nil || expected == nil || len(presented) < 5 || len(expected) < 5 {
		return false
	}
	for i := 0; i < 5; i++ {
		if presented[i] != expected[i] {
			return false
		}
	}
	return len(presented) < 6 || presented[5]&PlaneUIHidden == 0
}

// ChoiceSetID returns the choice set id stored in field 4.
func ChoiceSetID(key []int) int {
	if key != nil && len(key) >= 5 {
		return key[4]
	}
	return 0
}

// PortraitMoving decides whether a portrait animation needs a redraw.
func PortraitMoving(index int, hasImage bool, count int, activeAtFrame bool, waitMax int, frame int64) bool {
	return index == 0 && hasImage && count > 1 && frame >= 0 && (waitMax > 0 || activeAtFrame)
}

// EvaluatePlaneGate decides whether the story may advance.
func EvaluatePlaneGate(presented, expected []int, hasSurface, active, menuOpen bool, elapsedMS int64) int {
	if !hasSurface || !active || menuOpen {
		return GateBypassed
	}
	if expected == nil || len(expected) < 5 || (expected[0] != 3 && expected[0] != 4) {
		return GateMatched
	}
	if PlaneKeyMatches(presented, expected) &&
		(expected[0] != 3 || (len(presented) >= 6 && presented[5]&PlaneTextComplete != 0)) {
		return GateMatched
	}
	if elapsedMS >= PlaneGateTimeoutMS {
		return GateTimedOut
	}
	return GateHold
}
