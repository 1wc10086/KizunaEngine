package session

import (
	"fmt"
	"image"
	"strings"

	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

// A gallery is one VIEW_* section of the game's view table. The first brace
// block that carries header fields describes the whole section (type, thumbnail
// size, plate names, slot and hotspot geometry); later blocks describe the
// gallery's pages. Coordinates in the table are inclusive, while the rest of the
// player tests exclusive rectangles, so every parsed rectangle grows its far edge
// by one.
type gallery struct {
	Type        int
	Sets        []gallerySet
	Backgrounds [3]string
	ThumbWidth  int
	ThumbHeight int
	Plate       string
	Plate2      string
	PercentFont string
	PercentAt   image.Point
	// Caption is the TYPE:1 title strip (the executable's CAPTION rectangle).
	// It is a text area, not a click target, so it is kept out of Hotspots.
	Caption    image.Rectangle
	HasCaption bool
	Music      int
	Slots      []image.Rectangle
	Hotspots   []galleryHotspot
}

// A set is one page: its three layered backgrounds and the items placed on the
// page's slots. Item rows carry only the slot number, so the slot table in the
// header is the single source of geometry.
type gallerySet struct {
	Backgrounds [3]string
	Items       []galleryItem
}

// An item is a slot's content. Index is the one-based slot number used by the
// header slot table. CG galleries list image names; scene galleries store the
// unlock register number and the replay script, with an optional title.
type galleryItem struct {
	Index  int
	Unlock int
	Pos    image.Point
	Images []string
	Script string
	Title  string
	// Payload is the raw comma list of a TYPE:0 row, kept so the native
	// viewed-bit ordinal can be derived with the executable's exact token
	// rules (which differ from Images: an empty field ends the row, and a
	// leading '#' composite name is a real slot rather than a decoration).
	Payload string
}

// A hotspot is a named header rectangle. NEXT, PREV, EXIT and the Pn page
// selectors all share this representation; click handling owns their meaning.
type galleryHotspot struct {
	Key  string
	Rect image.Rectangle
}

// Limits keep a corrupt table from driving a large allocation or an unbounded
// click surface. They are generous relative to the shipped data (tens of slots,
// 800×600 hotspots) while still bounding the rectangle slices.
const (
	maxViewSlots     = 128
	maxViewHotspots  = 256
	maxViewPageItems = 256
	maxViewSets      = 64
)

// readGalleries parses the view table. The archive stores it CP932-encoded and
// NUL-delimited, with brace blocks inside each :VIEW_n section and an @exit/*end
// trailer. Section keys are lowercased so callers can look them up by the same
// name used for the panel.
func readGalleries(data []byte) (map[string]gallery, error) {
	out := make(map[string]gallery)
	for _, section := range viewSections(data) {
		g, err := parseViewSection(section.rows)
		if err != nil {
			return nil, fmt.Errorf("marble: VIEW %s: %w", section.key, err)
		}
		out[section.key] = g
	}
	return out, nil
}

type viewSection struct {
	key  string
	rows []string
}

// viewSections splits the table into sections. Rows between a section label and
// the next label belong to that section; the trailer ends the table.
func viewSections(data []byte) []viewSection {
	var out []viewSection
	for _, row := range viewRows(data) {
		switch {
		case row == "":
			continue
		case strings.EqualFold(row, "@exit"), strings.EqualFold(row, "*end"),
			strings.HasPrefix(strings.ToLower(row), "@exit "),
			strings.HasPrefix(strings.ToLower(row), "*end "):
			return out
		case strings.HasPrefix(row, ":"):
			key := strings.ToLower(strings.TrimSpace(row[1:]))
			if key == "" {
				continue
			}
			out = append(out, viewSection{key: key})
		case len(out) == 0:
			continue
		default:
			i := len(out) - 1
			out[i].rows = append(out[i].rows, row)
		}
	}
	return out
}

// VIEW is a textual script table, so a translated replacement uses the same
// record and encoding rules as a scenario.
func viewRows(data []byte) []string {
	records := script.Records(data)
	rows := make([]string, 0, len(records))
	for _, row := range records {
		rows = append(rows, strings.TrimSpace(row.Text))
	}
	return rows
}

// parseViewSection turns one section's rows into a gallery. The first block that
// carries fields is the header; every later block is a page. A leading empty
// "{ }" block is ignored. A section without braces is still valid: its rows form
// one block whose coordinate rows become slots and whose numbered rows become
// items.
func parseViewSection(rows []string) (gallery, error) {
	var g gallery
	blocks := viewBlocks(rows)
	header := -1
	for i, block := range blocks {
		// A block qualifies as the header when it carries header fields. An
		// empty "{ }" stub and a page that starts with GRA do not; those
		// sections simply have no header fields to read.
		if viewHeaderBlock(block) {
			header = i
			break
		}
	}
	slots := make(map[int][]int)
	setIndex := -1
	pageBgSet := false
	ensureSet := func(backgrounds [3]string) (int, error) {
		if setIndex >= 0 {
			return setIndex, nil
		}
		if len(g.Sets) >= maxViewSets {
			return 0, fmt.Errorf("more than %d pages", maxViewSets)
		}
		g.Sets = append(g.Sets, gallerySet{Backgrounds: backgrounds})
		setIndex = len(g.Sets) - 1
		// Leave pageBgSet false: a GRA row later in this block still owns
		// the page's backgrounds and must fill it in place.
		return setIndex, nil
	}

	for bi, block := range blocks {
		if bi < header {
			continue
		}
		inHeader := bi == header
		setIndex = -1
		pageBgSet = false
		for _, row := range block {
			for _, attr := range viewAttrs(row) {
				key, val, ok := strings.Cut(attr, ":")
				if !ok {
					// The table occasionally carries placeholder tokens. They
					// carry no geometry and do not belong to any field.
					continue
				}
				key = strings.TrimSpace(key)
				val = strings.TrimSpace(val)
				switch upper := strings.ToUpper(key); upper {
				case "TYPE":
					n, err := integer(val)
					if err != nil {
						return g, fmt.Errorf("TYPE: %w", err)
					}
					g.Type = n
				case "SET":
					// SET counts page blocks, but the brace structure is
					// authoritative: padding from the count would invent empty
					// pages and break wheel paging bounds.
					if n, err := integer(val); err == nil && n > maxViewSets {
						return g, fmt.Errorf("SET %d exceeds %d pages", n, maxViewSets)
					}
				case "THM_SIZE":
					f := fields(val)
					if len(f) < 2 {
						return g, fmt.Errorf("THM_SIZE %q: expected width,height", val)
					}
					w, err := integer(f[0])
					if err != nil {
						return g, fmt.Errorf("THM_SIZE width: %w", err)
					}
					h, err := integer(f[1])
					if err != nil {
						return g, fmt.Errorf("THM_SIZE height: %w", err)
					}
					if w <= 0 || h <= 0 || w > stage.Width || h > stage.Height {
						return g, fmt.Errorf("THM_SIZE %dx%d outside 1..%dx1..%d", w, h, stage.Width, stage.Height)
					}
					g.ThumbWidth, g.ThumbHeight = w, h
				case "PLATE":
					g.Plate = val
				case "PLATE2":
					g.Plate2 = val
				case "PER_NUM":
					g.PercentFont = val
				case "PER_POS":
					if nums, ok := viewInts(val); ok && len(nums) == 2 {
						g.PercentAt = image.Pt(nums[0], nums[1])
					}
				case "CAPTION":
					if nums, ok := viewInts(val); ok && len(nums) == 4 {
						if err := viewCheckBounds(nums, val); err == nil {
							// TYPE:1 title strip. Inclusive far edge, clipped
							// to the canvas like the other hit rectangles.
							g.Caption = image.Rect(nums[0], nums[1], nums[2]+1, nums[3]+1).Intersect(image.Rect(0, 0, stage.Width, stage.Height))
							g.HasCaption = true
						}
					}
				case "MUSIC":
					g.Music, _ = integer(val)
				case "GRA":
					backgrounds := viewBackgrounds(val)
					if inHeader && setIndex < 0 {
						// A TYPE 3 header carries its own background and has
						// no page blocks to hold it.
						g.Backgrounds = backgrounds
						break
					}
					// Items normally follow GRA, but a block that listed items
					// first already created its page. Fill that page in rather
					// than appending a duplicate. The flag is block-scoped so a
					// later block's GRA cannot overwrite an earlier page.
					if setIndex >= 0 && !pageBgSet {
						g.Sets[setIndex].Backgrounds = backgrounds
						pageBgSet = true
						break
					}
					if len(g.Sets) >= maxViewSets {
						return g, fmt.Errorf("more than %d pages", maxViewSets)
					}
					g.Sets = append(g.Sets, gallerySet{Backgrounds: backgrounds})
					setIndex = len(g.Sets) - 1
					pageBgSet = true
				default:
					if viewSlotKey(key) {
						n, err := integer(key)
						if err != nil {
							return g, fmt.Errorf("slot %q: %w", key, err)
						}
						if n < 1 || n > maxViewSlots {
							return g, fmt.Errorf("slot %d outside 1..%d", n, maxViewSlots)
						}
						// Slot geometry belongs to the header. Numbered rows
						// on a page block are always items, so a scene name that
						// happens to be numeric cannot be mistaken for a cell.
						if inHeader {
							if nums, all := viewInts(val); all && (len(nums) == 2 || len(nums) == 4) {
								// Geometry is resolved after the header so a
								// THM_SIZE row that follows the slots still
								// supplies the implicit cell size.
								if err := viewCheckBounds(nums, val); err != nil {
									return g, fmt.Errorf("slot %d: %w", n, err)
								}
								slots[n] = nums
								continue
							}
						}
						item, err := viewItem(n, val, g.Type)
						if err != nil {
							return g, fmt.Errorf("slot %d item: %w", n, err)
						}
						idx, err := ensureSet(g.Backgrounds)
						if err != nil {
							return g, err
						}
						if len(g.Sets[idx].Items) >= maxViewPageItems {
							return g, fmt.Errorf("page has more than %d items", maxViewPageItems)
						}
						g.Sets[idx].Items = append(g.Sets[idx].Items, item)
						continue
					}
					if nums, all := viewInts(val); all && len(nums) == 4 {
						if len(g.Hotspots) >= maxViewHotspots {
							return g, fmt.Errorf("more than %d hotspots", maxViewHotspots)
						}
						if err := viewCheckBounds(nums, val); err != nil {
							return g, fmt.Errorf("hotspot %s: %w", key, err)
						}
						g.Hotspots = append(g.Hotspots, galleryHotspot{
							Key:  key,
							Rect: image.Rect(nums[0], nums[1], nums[2]+1, nums[3]+1).Intersect(image.Rect(0, 0, stage.Width, stage.Height)),
						})
					}
				}
			}
		}
	}

	if len(slots) > 0 {
		maxSlot := 0
		for n := range slots {
			if n > maxSlot {
				maxSlot = n
			}
		}
		g.Slots = make([]image.Rectangle, maxSlot)
		for n, nums := range slots {
			rect, err := viewSlotRect(nums, g.ThumbWidth, g.ThumbHeight)
			if err != nil {
				return g, fmt.Errorf("slot %d: %w", n, err)
			}
			g.Slots[n-1] = rect
		}
	}
	for i := range g.Sets {
		if g.Sets[i].Backgrounds == [3]string{} {
			g.Sets[i].Backgrounds = g.Backgrounds
		}
		for j := range g.Sets[i].Items {
			item := &g.Sets[i].Items[j]
			if item.Index > 0 && item.Index <= len(g.Slots) {
				item.Pos = g.Slots[item.Index-1].Min
			}
		}
	}
	return g, nil
}

// viewHeaderBlock reports whether a block carries header fields. GRA alone is
// not enough because every page also begins with its background row; a header
// is identified by its type, size, plates or geometry instead.
func viewHeaderBlock(block []string) bool {
	for _, row := range block {
		for _, attr := range viewAttrs(row) {
			key, val, ok := strings.Cut(attr, ":")
			if !ok {
				continue
			}
			switch strings.ToUpper(strings.TrimSpace(key)) {
			case "TYPE", "SET", "THM_SIZE", "PLATE", "PLATE2":
				return true
			}
			if viewSlotKey(strings.TrimSpace(key)) {
				if nums, all := viewInts(strings.TrimSpace(val)); all && (len(nums) == 2 || len(nums) == 4) {
					return true
				}
			}
			if nums, all := viewInts(strings.TrimSpace(val)); all && len(nums) == 4 {
				return true
			}
		}
	}
	return false
}

// viewBlocks splits brace-delimited blocks. Braces may share a row with
// attributes, as in "{ TYPE:0 ... }"; a section that starts with attributes
// without braces still yields one block.
func viewBlocks(rows []string) [][]string {
	var blocks [][]string
	for _, row := range rows {
		row = strings.TrimSpace(row)
		if row == "" {
			continue
		}
		if strings.HasPrefix(row, "{") {
			blocks = append(blocks, nil)
			row = strings.TrimSpace(row[1:])
		} else if len(blocks) == 0 {
			blocks = append(blocks, nil)
		}
		if strings.HasSuffix(row, "}") {
			row = strings.TrimSpace(row[:len(row)-1])
		}
		if row != "" && row != "}" {
			blocks[len(blocks)-1] = append(blocks[len(blocks)-1], row)
		}
	}
	return blocks
}

// viewAttrs splits a row into KEY:value fields. Whitespace is a field boundary
// only when the next word is an ASCII key ending in a colon, so an item title
// may keep its spaces.
func viewAttrs(row string) []string {
	var out []string
	start := 0
	for i := 0; i < len(row); i++ {
		if row[i] != ' ' && row[i] != '\t' {
			continue
		}
		j := i
		for j < len(row) && (row[j] == ' ' || row[j] == '\t') {
			j++
		}
		if idx := viewKeyEnd(row, j); idx > 0 {
			if s := strings.TrimSpace(row[start:i]); s != "" {
				out = append(out, s)
			}
			start = j
			i = j - 1
		}
	}
	if s := strings.TrimSpace(row[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

// viewKeyEnd returns the colon index of an ASCII uppercase token beginning at
// start, or 0 when the text there is not a key. Keys in this table are Pn,
// NEXT, PREV, EXIT and the header fields; restricting to ASCII uppercase keeps
// a CP932 item title with spaces from being split into fake fields.
func viewKeyEnd(row string, start int) int {
	i := start
	for i < len(row) {
		c := row[i]
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c == '_':
			i++
		case c == ':':
			if i > start {
				return i
			}
			return 0
		default:
			return 0
		}
	}
	return 0
}

// viewSlotKey reports whether a key is a numbered slot rather than a named
// hotspot. Named keys never consist of digits only.
func viewSlotKey(key string) bool {
	if key == "" {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return false
		}
	}
	return true
}

// viewInts parses a comma-separated integer list. It reports false on the first
// non-numeric field so callers can distinguish slot geometry from item payloads.
func viewInts(val string) ([]int, bool) {
	f := fields(val)
	out := make([]int, len(f))
	for i, s := range f {
		n, err := integer(s)
		if err != nil {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

// VIEW rectangles use inclusive coordinates and sometimes name the right or
// bottom boundary itself (e.g. EXIT in NANAKO). Accept that convention and
// clip when projecting to our exclusive canvas, not when interpreting a row.
func viewCheckBounds(nums []int, val string) error {
	if len(nums) != 2 && len(nums) != 4 {
		return fmt.Errorf("%q: expected two or four coordinates", val)
	}
	if nums[0] < 0 || nums[1] < 0 || nums[0] >= stage.Width || nums[1] >= stage.Height {
		return fmt.Errorf("%q: origin outside 800×600", val)
	}
	if len(nums) == 4 {
		if nums[2] < nums[0] || nums[3] < nums[1] ||
			nums[2] > stage.Width || nums[3] > stage.Height {
			return fmt.Errorf("%q: invalid extent", val)
		}
	}
	return nil
}

// viewSlotRect reads a thumbnail origin or an inclusive hit rectangle. The
// original clipper allows a nominal thumbnail to extend beyond the canvas.
func viewSlotRect(nums []int, width, height int) (image.Rectangle, error) {
	var rect image.Rectangle
	switch len(nums) {
	case 2:
		if width <= 0 || height <= 0 {
			return image.Rectangle{}, fmt.Errorf("slot %d,%d needs a THM_SIZE", nums[0], nums[1])
		}
		rect = image.Rect(nums[0], nums[1], nums[0]+width, nums[1]+height)
	case 4:
		rect = image.Rect(nums[0], nums[1], nums[2]+1, nums[3]+1)
	default:
		return image.Rectangle{}, fmt.Errorf("expected two or four coordinates, got %d", len(nums))
	}
	return rect, nil
}

// viewItem parses one numbered page row. Scene galleries (TYPE 1) prefix the
// replay script with its unlock register number; CG galleries list images.
func viewItem(index int, val string, typ int) (galleryItem, error) {
	item := galleryItem{Index: index}
	parts := strings.Split(val, ",")
	if typ == 1 {
		unlock, err := integer(parts[0])
		if err != nil {
			return item, err
		}
		item.Unlock = unlock
		if len(parts) >= 2 {
			item.Script = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			// The title is free text; commas and spaces inside it are kept.
			item.Title = strings.TrimSpace(strings.Join(parts[2:], ","))
		}
		return item, nil
	}
	// Keep the verbatim payload for the native viewed-bit ordinal; the
	// native parser stops at an empty comma field, so Images cannot be
	// reconstructed from it after the fact.
	item.Payload = val
	for _, part := range parts {
		if name := strings.TrimSpace(part); name != "" {
			item.Images = append(item.Images, name)
		}
	}
	return item, nil
}

// viewBackgrounds reads the up to three names of a GRA row, leaving the rest of
// the array empty when the row lists fewer layers.
func viewBackgrounds(val string) [3]string {
	var out [3]string
	for i, name := range fields(val) {
		if i >= len(out) {
			break
		}
		out[i] = name
	}
	return out
}
