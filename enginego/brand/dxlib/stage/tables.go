package stage

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"kizuna/enginego/core/layers"
)

// Composites are the runtime records from _BGSET and _SPRSET. The line after
// each #name is the base surface; each subsequent line names an overlay and
// its origin on that surface. The resulting order is also used by the gallery.
type Composites map[string][]layers.Layer

func ParseComposites(lines []string) (Composites, error) {
	out := make(Composites)
	var name string
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if inactiveTableLine(line) {
			continue
		}
		if head, ok := strings.CutPrefix(line, "#"); ok {
			if name != "" && len(out[name]) == 0 {
				return nil, fmt.Errorf("dxlib: missing base for composite %s", name)
			}
			if head == "" || strings.EqualFold(head, "END") {
				break
			}
			name = strings.ToUpper(line)
			// The original lookup builds a plain name->record table: a later
			// definition replaces an earlier one (SORETUMA's _SPRSET intentionally
			// redefines 13 expressions). Do not reject a valid shipped table.
			out[name] = nil
			continue
		}
		if name == "" {
			return nil, fmt.Errorf("dxlib: composite data outside a record at row %d", i+1)
		}
		parts := csv(line)
		var at image.Point
		if len(out[name]) == 0 && len(parts) != 1 || len(out[name]) != 0 && len(parts) != 3 || parts[0] == "" {
			return nil, fmt.Errorf("dxlib: invalid composite row %d", i+1)
		}
		if len(parts) == 3 {
			n, err := numbers(parts[1:], 2)
			if err != nil {
				return nil, fmt.Errorf("dxlib: composite row %d: %w", i+1, err)
			}
			at = image.Pt(n[0], n[1])
		}
		out[name] = append(out[name], layers.Sprite(parts[0], at.X, at.Y))
	}
	if name != "" && len(out[name]) == 0 {
		return nil, fmt.Errorf("dxlib: missing base for composite %s", name)
	}
	return out, nil
}

func (c Composites) Place(name string, at image.Point) ([]layers.Layer, error) {
	if name == "" {
		return nil, nil
	}
	if !strings.HasPrefix(name, "#") {
		return []layers.Layer{layers.Sprite(name, at.X, at.Y)}, nil
	}
	parts, ok := c[strings.ToUpper(name)]
	if !ok {
		return nil, fmt.Errorf("dxlib: unknown composite %s", name)
	}
	result := append([]layers.Layer(nil), parts...)
	for i := range result {
		result[i].X += at.X
		result[i].Y += at.Y
	}
	return result, nil
}

type Map struct {
	Normal, Highlight string
	Mode              int
	Buttons           []image.Rectangle
}

// ParseMaps reads #RULE_MAP_OLD. Button order, not coordinates or text, is
// the value returned to the script. Native rectangles have inclusive edges.
func ParseMaps(lines []string) (map[string]Map, error) {
	out := make(map[string]Map)
	if len(lines) == 0 || !strings.EqualFold(strings.TrimSpace(lines[0]), "#RULE_MAP_OLD") {
		return nil, fmt.Errorf("dxlib: missing #RULE_MAP_OLD in _MAP")
	}
	var name string
	for i, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if inactiveTableLine(line) {
			continue
		}
		if header, ok := strings.CutPrefix(line, ":"); ok {
			name = strings.ToUpper(header)
			if _, found := out[name]; name == "" || found {
				return nil, fmt.Errorf("dxlib: invalid map name at row %d", i+2)
			}
			out[name] = Map{}
			continue
		}
		if name == "" {
			return nil, fmt.Errorf("dxlib: map data outside a section at row %d", i+2)
		}
		m := out[name]
		switch {
		case strings.HasPrefix(strings.ToUpper(line), "GRA:"):
			p := csv(line[4:])
			if len(p) != 3 || p[0] == "" || p[1] == "" || m.Normal != "" {
				return nil, fmt.Errorf("dxlib: invalid map graphics for %s", name)
			}
			mode, err := strconv.Atoi(p[2])
			if err != nil || mode != 3 {
				return nil, fmt.Errorf("dxlib: unsupported map mode %q for %s", p[2], name)
			}
			m.Normal, m.Highlight, m.Mode = p[0], p[1], mode
		case strings.HasPrefix(line, "*,"):
			r, err := inclusiveRect(csv(line[2:]))
			if err != nil {
				return nil, fmt.Errorf("dxlib: map %s row %d: %w", name, i+2, err)
			}
			m.Buttons = append(m.Buttons, r)
		default:
			return nil, fmt.Errorf("dxlib: unsupported map row %d %q", i+2, line)
		}
		out[name] = m
	}
	for name, m := range out {
		if m.Normal == "" || len(m.Buttons) == 0 {
			return nil, fmt.Errorf("dxlib: incomplete map %s", name)
		}
	}
	return out, nil
}

func (m Map) Hit(p image.Point) int {
	for i, rect := range m.Buttons {
		if p.In(rect) {
			return i + 1
		}
	}
	return 0
}

// Paint draws the map sheet plus the hovered button's highlight. The GRA
// row names two full-screen sheets: the plain one and one with only the
// hovered hot zone redrawn (the bright button art). The native screen copies
// those hot-zone pixels out of the hover sheet, never the whole sheet, so a
// hovered button is picked out against the unchanged background.
func (m Map) Paint(f *layers.Frame, hover int) {
	f.Add(layers.Sprite(m.Normal, 0, 0))
	if hover > 0 && hover <= len(m.Buttons) {
		r := m.Buttons[hover-1]
		f.Add(layers.Piece(m.Highlight, r, r.Min.X, r.Min.Y))
	}
}

func inactiveTableLine(line string) bool {
	return line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//")
}

func csv(s string) []string {
	p := strings.Split(s, ",")
	for i := range p {
		p[i] = strings.TrimSpace(p[i])
	}
	return p
}

func numbers(p []string, size int) ([]int, error) {
	if len(p) != size {
		return nil, fmt.Errorf("expected %d numbers, got %d", size, len(p))
	}
	values := make([]int, size)
	for i, str := range p {
		n, err := strconv.ParseInt(str, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("invalid coordinate %q", str)
		}
		values[i] = int(n)
	}
	return values, nil
}

func inclusiveRect(p []string) (image.Rectangle, error) {
	n, err := numbers(p, 4)
	if err != nil {
		return image.Rectangle{}, err
	}
	if n[2] < n[0] || n[3] < n[1] {
		return image.Rectangle{}, fmt.Errorf("inverted rectangle %v", n)
	}
	return image.Rect(n[0], n[1], n[2]+1, n[3]+1), nil
}
