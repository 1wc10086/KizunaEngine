package session

import (
	"fmt"
	"image"
	"image/draw"
	"strings"

	"kizuna/enginego/brand/marble/script"
)

type actorPiece struct {
	Asset string
	At    image.Point
}

// _SPRSET supplies expression patches over a full standing sprite. The
// leading # on a script operand addresses this table, not a file in mg_gra.
// Keep the logical ID in snapshots so no generated bitmaps are serialized.
func parseActorSets(data []byte) (map[string][]actorPiece, error) {
	return parseGraphicSets("_SPRSET", data)
}

func parseGraphicSets(table string, data []byte) (map[string][]actorPiece, error) {
	out := make(map[string][]actorPiece)
	var key string
	for _, record := range script.Records(data) {
		row := strings.TrimSpace(record.Text)
		if row == "" || strings.HasPrefix(row, ";") {
			continue
		}
		if strings.EqualFold(row, ":END") || strings.EqualFold(row, "*end") {
			break
		}
		if name, ok := strings.CutPrefix(row, ":"); ok {
			key = strings.ToUpper(strings.TrimSpace(name))
			if key == "" || len(out) >= 4096 {
				return nil, fmt.Errorf("marble: invalid %s label at row %d", table, record.Line)
			}
			if _, exists := out[key]; !exists {
				out[key] = nil
			}
			continue
		}
		f := fields(row)
		if key == "" || len(out[key]) >= 32 || len(f) != 1 && len(f) != 3 || f[0] == "" || strings.ContainsAny(f[0], "#/\\:") {
			return nil, fmt.Errorf("marble: invalid %s row %d", table, record.Line)
		}
		item := actorPiece{Asset: f[0]}
		if len(f) == 3 {
			x, ex := integer(f[1])
			y, ey := integer(f[2])
			if ex != nil || ey != nil || x < -4096 || y < -4096 || x > 4096 || y > 4096 {
				return nil, fmt.Errorf("marble: invalid %s placement at row %d", table, record.Line)
			}
			item.At = image.Pt(x, y)
		}
		out[key] = append(out[key], item)
	}
	return out, nil
}

func (s *Session) compositeActor(key string) (image.Image, error) {
	parts := s.actorSets[strings.ToUpper(key)]
	if len(parts) == 0 {
		return nil, fmt.Errorf("marble: missing _SPRSET actor %q", key)
	}
	base, err := s.render.Image(parts[0].Asset)
	if err != nil {
		return nil, err
	}
	if len(parts) == 1 {
		return base, nil
	}
	out := image.NewRGBA(image.Rectangle{Max: base.Bounds().Size()})
	draw.Draw(out, out.Bounds(), base, base.Bounds().Min, draw.Src)
	for _, patch := range parts[1:] {
		add, err := s.render.Image(patch.Asset)
		if err != nil {
			return nil, err
		}
		box := image.Rectangle{Min: patch.At, Max: patch.At.Add(add.Bounds().Size())}
		// The original merges each patch using its own coverage. VAL_G uses
		// stage-sized expression sheets whose transparent area covers almost
		// the entire actor. Source replacement would erase the standing sprite.
		draw.Draw(out, box, add, add.Bounds().Min, draw.Over)
	}
	return out, nil
}

func (s *Session) usesPackedActors() bool {
	return len(s.backgroundSets) > 0 || s.packs.ScriptEdition() == "sonic_m"
}

func actorPosition(name string) (int, bool) {
	switch strings.ToUpper(name) {
	case "C":
		return 0, true
	case "L":
		return 1, true
	case "R":
		return 2, true
	}
	return 0, false
}
