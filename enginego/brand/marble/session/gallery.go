package session

import (
	"fmt"
	"image"
	"sort"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/resource"
	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

type replayState struct {
	position    position
	panel       panelState
	history     []message
	checkpoints []checkpoint
	index       int
	route       []routeInput
	routeResume time.Duration
	sequence    []string
	recording   *routeRecord
}

func (s *Session) openGallery(name string) error {
	key := strings.ToLower(strings.TrimSpace(name))
	if number, err := strconv.Atoi(key); err == nil && number >= 0 {
		key = fmt.Sprintf("view_%d", number)
	}
	g, ok := s.galleries[key]
	if !ok {
		return fmt.Errorf("missing VIEW section %q", key)
	}
	s.openPanel(panelGallery)
	s.ui.gallery = key
	if g.Music != 0 && g.Type != 3 {
		return s.music(strconv.Itoa(g.Music))
	}
	return nil
}

func (s *Session) unlocked(name string) bool {
	return s.global.Images[strings.ToUpper(name)]
}

func (s *Session) replayUnlocked(id int) bool {
	return s.reg(fmt.Sprintf("E%03d", id)) != 0
}

func galleryId(v string) string {
	return strings.ToUpper(strings.TrimSpace(v))
}

func (s *Session) photos(item galleryItem) []string {
	var out []string
	// Use the native token list so the on-screen gallery and the CAPI
	// catalogue agree with the viewed-bit ordinal (an empty field ends a row).
	for _, name := range cgTokenNames(item.Payload) {
		if s.unlocked(name) && s.isImage(name) {
			out = append(out, name)
		}
	}
	return out
}

func (s *Session) replayThumb(item galleryItem) string {
	key := galleryId(item.Script)
	if name, cached := s.replayThumbs[key]; cached {
		return name
	}
	// A scene replay references a script, not a separately packaged thumb.
	// Resolve the first still reached through its calls, excluding Sxxx fills.
	seen := make(map[string]bool)
	var walk func(string, int) string
	walk = func(name string, depth int) string {
		if seen[name] || depth > 8 {
			return ""
		}
		seen[name] = true
		data, err := s.scriptBytes(name)
		if err != nil {
			return ""
		}
		for _, record := range script.Records(data) {
			b := strings.TrimSpace(record.Text)
			end := strings.IndexAny(b, " \t")
			if end < 0 {
				continue
			}
			cmd, args := b[:end], strings.TrimSpace(b[end:])
			switch strings.ToLower(cmd) {
			case "*gra", "@gra", "*bg", "@bg":
				asset := fields(args)[0]
				if !isSolidName(galleryId(asset)) && s.isImage(asset) {
					return asset
				}
			case "*call", "@call":
				file, _, _ := strings.Cut(strings.TrimSpace(args), ":")
				if name := walk(galleryId(file), depth+1); name != "" {
					return name
				}
			}
		}
		return ""
	}
	name := walk(key, 0)
	if s.replayThumbs == nil {
		s.replayThumbs = make(map[string]string)
	}
	s.replayThumbs[key] = name
	return name
}

func (s *Session) beginReplay(target string) error {
	return s.beginReplayList([]string{target})
}

func (s *Session) beginReplayList(targets []string) error {
	if len(targets) == 0 {
		return fmt.Errorf("marble: empty recollection")
	}
	target := targets[0]
	back := &replayState{
		position: s.position(), panel: s.ui, history: s.history,
		checkpoints: s.checkpoints, index: s.checkpointIndex, recording: s.routeRecord,
		sequence: append([]string(nil), targets[1:]...),
	}
	// Install the return continuation before running the entry. A short scene
	// can reach *exit during its first pump, including scenes without text.
	s.replay = back
	step, err := s.startLocked(target)
	if err != nil || step == core.StepFaulted {
		message := s.lastErr
		if restoreErr := s.restore(back.position); restoreErr != nil {
			return restoreErr
		}
		s.replay, s.routeRecord = nil, back.recording
		s.ui, s.history, s.checkpoints, s.checkpointIndex = back.panel, back.history, back.checkpoints, back.index
		s.step = core.StepAwaitSelect
		if err != nil {
			return err
		}
		return fmt.Errorf("marble: replay %s: %s", target, message)
	}
	return nil
}

// finishReplay advances the native playlist without replacing the captured
// gallery position. An explicit cancel still calls leaveReplay and discards
// the remaining clips. Starting just the VM avoids a recursive pump for
// adjacent clips that contain no waits.
func (s *Session) finishReplay() error {
	if s.replay != nil && len(s.replay.sequence) != 0 {
		next := s.replay.sequence[0]
		s.replay.sequence = s.replay.sequence[1:]
		return s.resetScenario(next)
	}
	return s.leaveReplay()
}

func (s *Session) leaveReplay() error {
	back := s.replay
	if back == nil {
		s.step = core.StepFinished
		return nil
	}
	if err := s.writeProgress(); err != nil {
		return err
	}
	if err := s.restore(back.position); err != nil {
		return err
	}
	s.replay, s.routeRecord = nil, back.recording
	s.ui, s.history, s.checkpoints, s.checkpointIndex = back.panel, back.history, back.checkpoints, back.index
	s.step = core.StepAwaitSelect
	s.dirty()
	return nil
}

func (s *Session) musicCatalog() []string {
	rows := s.packs.Names(resource.Music)
	// Numbered BGM banks use the same order on the viewer and in *music.
	sort.Strings(rows)
	return rows
}

func (s *Session) galleryWheel(d int) {
	if len(s.ui.photos) != 0 {
		s.ui.variant = (s.ui.variant + len(s.ui.photos) + d%len(s.ui.photos)) % len(s.ui.photos)
	} else if g := s.galleries[s.ui.gallery]; len(g.Sets) > 0 {
		s.ui.page = min(max(0, s.ui.page+d), len(g.Sets)-1)
	} else if g.Type == 3 && len(g.Slots) > 0 {
		p := max(0, len(s.musicCatalog())-1) / len(g.Slots)
		s.ui.page = min(max(0, s.ui.page+d), p)
	}
	s.dirty()
}

func (s *Session) clickGallery(pt image.Point) error {
	g, ok := s.galleries[s.ui.gallery]
	if !ok {
		return nil
	}
	if len(s.ui.photos) > 0 {
		if s.ui.variant+1 >= len(s.ui.photos) {
			s.ui.photos, s.ui.variant = nil, 0
		} else {
			s.ui.variant++
		}
		s.dirty()
		return nil
	}
	for _, hot := range g.Hotspots {
		if !pt.In(hot.Rect) {
			continue
		}
		key := strings.ToUpper(hot.Key)
		switch key {
		case "EXIT":
			s.dismissPanel()
		case "NEXT":
			s.galleryWheel(1)
		case "PREV":
			s.galleryWheel(-1)
		default:
			if strings.HasPrefix(key, "P") {
				n, err := strconv.Atoi(key[1:])
				if err == nil && n >= 0 && n < len(g.Sets) {
					s.ui.page = n
					s.dirty()
				}
			}
		}
		return nil
	}
	for i, cell := range g.Slots {
		if !pt.In(cell) {
			continue
		}
		if g.Type == 3 {
			// The TYPE:3 slot key is the music number itself: VAL_G VIEW_5
			// starts at slot 22 and maps to M22, and EXEC/ELF/BIK use 1..N.
			// g.Slots is padded to the largest key, so the slice index is
			// always slot-1 even when the numbering starts late.
			tracks := s.musicCatalog()
			slot := i + 1
			if slot < 1 || slot > len(tracks) {
				return nil
			}
			s.ui.index = i
			s.dirty()
			return s.startMusic(tracks[slot-1])
		}
		if s.ui.page >= len(g.Sets) {
			return nil
		}
		for _, item := range g.Sets[s.ui.page].Items {
			if item.Index != i+1 {
				continue
			}
			if g.Type == 1 && item.Script != "" && s.replayUnlocked(item.Unlock) {
				return s.beginReplay(item.Script)
			}
			if g.Type == 0 {
				s.ui.photos, s.ui.variant = s.photos(item), 0
				s.dirty()
			}
			break
		}
	}
	return nil
}

func place(f *stage.Frame, name string, dst image.Rectangle) {
	l := stage.Sprite(name, dst.Min.X, dst.Min.Y)
	l.W, l.H = dst.Dx(), dst.Dy()
	f.Add(l)
}

func (s *Session) paintGallery(f *stage.Frame, ui panelState) {
	g, ok := s.galleries[ui.gallery]
	if !ok {
		return
	}
	f.Text = nil
	f.Scene.Clear = 0xff000000
	f.Scene.Background("")
	if len(ui.photos) > 0 {
		f.Scene.Background(ui.photos[ui.variant])
		return
	}
	pt := image.Pt(s.x, s.y)
	bg := g.Backgrounds
	var items []galleryItem
	if ui.page >= 0 && ui.page < len(g.Sets) {
		set := g.Sets[ui.page]
		bg, items = set.Backgrounds, set.Items
	}
	if s.isImage(bg[0]) {
		f.Scene.Background(bg[0])
	}
	s.paintGalleryPercent(f, g)
	for _, h := range g.Hotspots {
		if pt.In(h.Rect) && s.isImage(bg[1]) {
			s.piece(f, bg[1], h.Rect, h.Rect.Min)
		}
	}
	if g.Type == 3 {
		for i, box := range g.Slots {
			if pt.In(box) || ui.index == i {
				s.piece(f, bg[1], box, box.Min)
			}
		}
		return
	}
	for i, box := range g.Slots {
		if box.Empty() {
			continue
		}
		var item galleryItem
		for _, entry := range items {
			if entry.Index == i+1 {
				item = entry
				break
			}
		}
		if g.Type == 1 {
			if item.Script != "" && s.replayUnlocked(item.Unlock) {
				if name := s.replayThumb(item); s.isImage(name) {
					place(f, name, box)
					if pt.In(box) && g.HasCaption {
						addText(f, fit(item.Title, 14, g.Caption.Dx()), g.Caption.Min.X, g.Caption.Min.Y+14, 14, paper)
					}
					continue
				}
			}
			s.paintGalleryPlate(f, g.Plate, box, pt.In(box))
			continue
		}
		pictures := s.photos(item)
		if len(pictures) == 0 {
			s.paintGalleryPlate(f, g.Plate, box, pt.In(box))
		} else if len(pictures) < len(cgTokenNames(item.Payload)) && s.isImage(g.Plate2) {
			s.paintGalleryPlate(f, g.Plate2, box, pt.In(box))
		} else {
			place(f, pictures[0], box)
		}
	}
}

func (s *Session) paintGalleryPlate(f *stage.Frame, asset string, box image.Rectangle, hover bool) {
	if !s.isImage(asset) {
		return
	}
	start := 0
	if hover && s.imageContains(asset, image.Rect(box.Dx(), 0, box.Dx()*2, box.Dy())) {
		start = box.Dx()
	}
	s.piece(f, asset, image.Rect(start, 0, start+box.Dx(), box.Dy()), box.Min)
}

// paintGalleryPercent draws the native TYPE:0 completion counter. The
// executable does not use a progress bar here: it samples PER_NUM (SYS_VWNUM),
// blits one digit per needed place, and paints three fixed slots.
//
// Evidence (EXECUTIVE pseudo-C):
//   - 4113-4130 / 4262-4276 / 4330-4340: per-range counters 5593060 (total) and
//     5593056 (viewed) advance once per comma token, using the same viewed-bit
//     test as the gallery.
//   - 3876-3880: cell width = PER_NUM image width >> 1, cell height = image
//     height / 10.
//   - 4959-4971: value = 100*viewed/total; <10 paints only x+2*cellW; >=10
//     paints x+cellW (tens) and x+2*cellW (units); viewed==total paints
//     1,0,0 at x, x+cellW, x+2*cellW.
//   - L0040DAAC (5043) passes the right half of each cell to L00432ECC as an
//     alpha mask, so the atlas is colour (left half) + coverage (right half).
//
// coveredTexture builds that colour+coverage sheet once; the key is cached per
// atlas name so repeated frames do not re-extract the mask.
func (s *Session) paintGalleryPercent(f *stage.Frame, g gallery) {
	if g.PercentFont == "" || g.Type != 0 {
		return
	}
	key := "#gallery-percent-" + strings.ToUpper(g.PercentFont)
	texture := s.coveredTexture(g.PercentFont, key)
	if texture == nil {
		return
	}
	// coveredTexture already halved the width, so cellW is its full width.
	b := texture.Bounds()
	cellW, cellH := b.Dx(), b.Dy()/10
	if cellW <= 0 || cellH <= 0 {
		return
	}
	// Count in native token order: an empty comma field ends a row, so a
	// trailing comma must not inflate the denominator.
	total, seen := 0, 0
	for _, page := range g.Sets {
		for _, item := range page.Items {
			for _, name := range cgTokenNames(item.Payload) {
				total++
				if s.unlocked(name) {
					seen++
				}
			}
		}
	}
	if total == 0 {
		return
	}
	value := seen * 100 / total
	at := g.PercentAt
	digit := func(slot, d int) {
		if d < 0 || d > 9 {
			return
		}
		// Rows are digits 0-9 top to bottom.
		src := image.Rect(0, d*cellH, cellW, (d+1)*cellH)
		s.pieceGenerated(f, key, src, image.Pt(at.X+slot*cellW, at.Y))
	}
	switch {
	case value >= 100:
		digit(0, 1)
		digit(1, 0)
		digit(2, 0)
	case value >= 10:
		digit(1, value/10)
		digit(2, value%10)
	default:
		digit(2, value)
	}
}

func (s *Session) galleryKeys() []string {
	return galleryKeyOrder(s.galleries)
}

// unlockAllGalleryCG mirrors the original `cgfull` command. That command
// (case 0x3a) walks the game's CG surface table and, for each loaded surface,
// marks its native viewed bit; it does not blit. Because the executable keys
// those bits by the same TYPE:0 token ordinal the viewer uses, unlocking every
// entry in galleryViewedEntries is the faithful effect. unlockGraphic records
// the image name in globalState.Images, which is exactly what the CAPI
// CgGroups path queries, so the on-screen gallery and the exported catalogue
// stay consistent.
//
// The caller runs this under s.mu (command dispatch) and marks the session
// dirty; unlockGraphic itself flips globalDirty so the progress bank is
// written on the next save/close.
func (s *Session) unlockAllGalleryCG() {
	for _, entry := range galleryViewedEntries(s.galleries) {
		if entry.Name == "" {
			continue
		}
		s.unlockGraphic(entry.Name)
	}
	s.dirty()
}

func (s *Session) Scenes() []core.Scene {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scenesLocked()
}

func (s *Session) scenesLocked() []core.Scene {
	if s.vm == nil {
		return nil
	}
	var out []core.Scene
	for group, key := range s.galleryKeys() {
		g := s.galleries[key]
		if g.Type != 1 {
			continue
		}
		for _, set := range g.Sets {
			for _, item := range set.Items {
				title := item.Title
				if title == "" {
					title = item.Script
				}
				out = append(out, core.Scene{ID: uint32(item.Unlock), Name: item.Script, Title: title, Group: uint32(group), Index: uint32(item.Index), Unlocked: s.replayUnlocked(item.Unlock)})
			}
		}
	}
	return out
}
