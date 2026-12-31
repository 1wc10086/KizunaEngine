package stage

import (
	"fmt"
	"image"
	"strconv"
	"strings"
)

type GalleryKind uint8

const (
	GalleryImage GalleryKind = 0
	GalleryScene GalleryKind = 1
	GalleryMusic GalleryKind = 3
)

type GalleryView struct {
	Kind                      GalleryKind
	Music                     int
	Thumb                     image.Point
	Plate, SecondPlate        string
	Next, Prev, Exit, Caption image.Rectangle
	PercentAsset              string
	PercentAt                 image.Point
	Points                    map[int]image.Point
	Pages                     []GalleryPage
}

type GalleryPage struct {
	Art, HoverArt string
	Items         []GalleryItem
}

type GalleryItem struct {
	Position int
	Flag     int
	Scenario string
	Caption  string
	Images   []string
}

// ParseGallery reads the same layout and pages used by VIEW, not a list of
// filenames inferred from the graphics archive. For music, the slot number
// is the track number and the source file contains positions, not item rows.
func ParseGallery(lines []string) (map[int]GalleryView, error) {
	if len(lines) == 0 || !strings.EqualFold(strings.TrimSpace(lines[0]), "#RULE_VIEWER") {
		return nil, fmt.Errorf("dxlib: missing #RULE_VIEWER in _VIEW")
	}
	p := galleryParser{lines: lines[1:]}
	out := make(map[int]GalleryView)
	for {
		line := p.next()
		if line == "" || line == "@EXIT" {
			return out, nil
		}
		id, ok := strings.CutPrefix(line, ":VIEW_")
		idx, err := strconv.Atoi(id)
		if !ok || err != nil || idx < 0 {
			return nil, fmt.Errorf("dxlib: invalid gallery section %q", line)
		}
		if _, dup := out[idx]; dup {
			return nil, fmt.Errorf("dxlib: duplicate gallery %d", idx)
		}
		v, err := p.view()
		if err != nil {
			return nil, fmt.Errorf("dxlib: VIEW_%d: %w", idx, err)
		}
		out[idx] = v
	}
}

type galleryParser struct {
	lines []string
	at    int
}

func (p *galleryParser) next() string {
	for p.at < len(p.lines) {
		line := strings.TrimSpace(p.lines[p.at])
		p.at++
		if !inactiveTableLine(line) {
			return line
		}
	}
	return ""
}

func (p *galleryParser) view() (GalleryView, error) {
	v := GalleryView{Points: make(map[int]image.Point)}
	if p.next() != "{" {
		return v, fmt.Errorf("expected layout block")
	}
	pageCount := 0
	for {
		line := p.next()
		if line == "}" {
			break
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			return v, fmt.Errorf("invalid layout field %q", line)
		}
		var err error
		switch key {
		case "TYPE":
			kind, e := strconv.Atoi(value)
			if e != nil || kind != int(GalleryImage) && kind != int(GalleryScene) && kind != int(GalleryMusic) {
				return v, fmt.Errorf("unsupported gallery type %q", value)
			}
			v.Kind = GalleryKind(kind)
		case "SET":
			pageCount, err = strconv.Atoi(value)
			if pageCount < 0 || pageCount > 128 {
				return v, fmt.Errorf("page count out of range")
			}
		case "MUSIC":
			v.Music, err = strconv.Atoi(value)
		case "THM_SIZE":
			v.Thumb, err = parsePoint(value)
		case "PLATE":
			v.Plate = value
		case "PLATE2":
			v.SecondPlate = value
		case "NEXT":
			v.Next, err = inclusiveRect(csv(value))
		case "PREV":
			v.Prev, err = inclusiveRect(csv(value))
		case "EXIT":
			v.Exit, err = inclusiveRect(csv(value))
		case "CAPTION":
			v.Caption, err = inclusiveRect(csv(value))
		case "PER_NUM":
			v.PercentAsset = value
		case "PER_POS":
			v.PercentAt, err = parsePoint(value)
		case "GRA":
			// The music page keeps its art in the layout block.
			if v.Kind != GalleryMusic || len(v.Pages) != 0 {
				return v, fmt.Errorf("unexpected GRA in layout")
			}
			var page GalleryPage
			page.Art, page.HoverArt, err = galleryArt(value)
			v.Pages = append(v.Pages, page)
		default:
			pos, e := strconv.Atoi(key)
			if e != nil || pos <= 0 || pos > 1024 {
				return v, fmt.Errorf("unknown layout field %q", key)
			}
			point, e := parsePoint(value)
			err = e
			v.Points[pos] = point
			if v.Kind == GalleryMusic && len(v.Pages) != 0 {
				v.Pages[0].Items = append(v.Pages[0].Items, GalleryItem{Position: pos})
			}
		}
		if err != nil {
			return v, fmt.Errorf("%s: %w", key, err)
		}
	}
	if pageCount > 0 && (v.Thumb.X <= 0 || v.Thumb.Y <= 0 || v.Thumb.X > 4096 || v.Thumb.Y > 2160) {
		return v, fmt.Errorf("invalid gallery tile size")
	}
	for len(v.Pages) < pageCount {
		if p.next() != "{" {
			return v, fmt.Errorf("expected page %d", len(v.Pages)+1)
		}
		var page GalleryPage
		for {
			line := p.next()
			if line == "}" {
				break
			}
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				return v, fmt.Errorf("invalid page entry %q", line)
			}
			if key == "GRA" {
				var err error
				page.Art, page.HoverArt, err = galleryArt(value)
				if err != nil {
					return v, err
				}
				continue
			}
			pos, e := strconv.Atoi(key)
			if _, found := v.Points[pos]; e != nil || !found {
				return v, fmt.Errorf("unknown tile position %q", key)
			}
			item := GalleryItem{Position: pos}
			if v.Kind == GalleryScene {
				p := strings.SplitN(value, ",", 3)
				flag, err := strconv.Atoi(strings.TrimSpace(p[0]))
				if len(p) < 2 || err != nil || flag < 0 {
					return v, fmt.Errorf("invalid scene reference at %d", pos)
				}
				item.Flag, item.Scenario = flag, strings.TrimSpace(p[1])
				if len(p) == 3 {
					item.Caption = strings.TrimSpace(p[2])
				}
			} else {
				item.Images = csv(value)
			}
			page.Items = append(page.Items, item)
		}
		if page.Art == "" {
			return v, fmt.Errorf("page %d has no art", len(v.Pages)+1)
		}
		v.Pages = append(v.Pages, page)
	}
	return v, nil
}

func parsePoint(value string) (image.Point, error) {
	n, err := numbers(csv(value), 2)
	if err != nil {
		return image.Point{}, err
	}
	return image.Pt(n[0], n[1]), nil
}

func galleryArt(value string) (string, string, error) {
	p := csv(value)
	if len(p) < 2 || len(p) > 3 || p[0] == "" || p[1] == "" {
		return "", "", fmt.Errorf("invalid gallery art %q", value)
	}
	return p[0], p[1], nil
}
