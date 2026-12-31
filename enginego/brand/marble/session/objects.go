package session

import (
	"fmt"
	"image"
	"image/draw"
	"slices"
	"strings"
	"time"

	"kizuna/enginego/brand/marble/stage"
)

// Marble releases object load slots and composed pixels independently. Keeping
// the committed blits as layers lets OBJ_DEL free an object without erasing it.
type objectState struct {
	Slots   [64]string
	Painted []stage.Layer
	Bank    objectBank
	Overlay string
	Scroll  objectScroll
	Effect  objectAnimation
}

type objectBank struct {
	Base  string
	Blits []objectBlit
}

type objectBlit struct {
	Slot  int
	Asset string
	At    image.Point
	Size  image.Point
}

type objectScroll struct {
	Asset           string
	Start, End      image.Point
	At, Every       time.Duration
	Distance, Index int
}

type objectAnimation struct {
	Frames    []string
	At, Every time.Duration
	Index     int
}

func (o objectState) clone() objectState {
	o.Painted = slices.Clone(o.Painted)
	o.Bank.Blits = slices.Clone(o.Bank.Blits)
	o.Effect.Frames = slices.Clone(o.Effect.Frames)
	return o
}

func (o *objectState) shiftClock(delta time.Duration) {
	if o.Scroll.Every > 0 {
		o.Scroll.At += delta
	}
	if o.Effect.Every > 0 {
		o.Effect.At += delta
	}
}

func (o objectState) valid() bool {
	for _, p := range o.Bank.Blits {
		if p.Slot < 0 || p.Slot >= len(o.Slots) {
			return false
		}
	}
	return len(o.Painted) <= 128 && len(o.Bank.Blits) <= 128 && len(o.Effect.Frames) <= 100 &&
		o.Effect.Index >= 0 && (len(o.Effect.Frames) == 0 || o.Effect.Index < len(o.Effect.Frames)) &&
		o.Effect.Every >= 0 && o.Effect.Every <= 5*time.Second && o.Scroll.Distance >= 0 && o.Scroll.Distance <= 16384 &&
		o.Scroll.Index >= 0 && o.Scroll.Index <= o.Scroll.Distance && o.Scroll.Every >= 0 && o.Scroll.Every <= 5*time.Second
}

func (o *objectState) clearBlits() {
	o.Painted = nil
	o.Scroll = objectScroll{}
}

func (s *Session) objectCommand(name, args string) error {
	o := &s.visual.Objects
	f := fields(args)
	bad := func() error { return fmt.Errorf("invalid %s operands %q", name, args) }
	if name == "ovr" {
		return s.overlayObject(f)
	}
	if name == "scroll" {
		return s.scrollObject(f)
	}
	if name == "efxanim" {
		return s.animateObjects(f)
	}
	slot := func() (int, bool) {
		n, err := integer(f[0])
		return n, err == nil && n >= 0 && n < len(o.Slots)
	}
	placement := func() (objectBlit, bool) {
		i, ok := slot()
		if !ok || len(f) != 3 && len(f) != 5 {
			return objectBlit{}, false
		}
		v := [4]int{}
		for j, a := range f[1:] {
			n, err := integer(a)
			if err != nil || n < -8192 || n > 8192 {
				return objectBlit{}, false
			}
			v[j] = n
		}
		p := objectBlit{Slot: i, At: image.Pt(v[0], v[1])}
		if len(f) == 5 {
			p.Size = image.Pt(v[2]-v[0], v[3]-v[1])
			if p.Size.X <= 0 || p.Size.Y <= 0 {
				return objectBlit{}, false
			}
		}
		return p, true
	}
	switch name {
	case "obj_load":
		i, ok := slot()
		if !ok || len(f) != 2 || f[1] == "" {
			return bad()
		}
		asset := objectTexturePrefix + f[1]
		if _, err := s.render.Image(asset); err != nil {
			return err
		}
		o.Slots[i] = asset
	case "obj_del":
		i, ok := slot()
		if !ok || len(f) != 1 {
			return bad()
		}
		o.Slots[i] = ""
	case "obj_fix":
		p, ok := placement()
		if !ok {
			return bad()
		}
		o.applyBlit(p)
	case "obj_b_make":
		if len(f) != 1 || f[0] == "" {
			return bad()
		}
		if _, err := s.render.Image(f[0]); err != nil {
			return err
		}
		o.Bank = objectBank{Base: f[0]}
	case "obj_b_reset":
		o.Bank.Blits = nil
	case "obj_b_set":
		p, ok := placement()
		if !ok || len(o.Bank.Blits) >= 128 {
			return bad()
		}
		// A bank records the blit using the object loaded at this point. Scripts
		// can reuse that load slot while the bank is still being assembled.
		if p.Asset = o.Slots[p.Slot]; p.Asset != "" {
			o.Bank.Blits = append(o.Bank.Blits, p)
		}
	case "obj_b_show":
		// The operand list is empty: the command composites every bank blit
		// that obj_b_set staged. The original reads no arguments here, and the
		// shipped VAL_G script calls it as a bare `*obj_b_show`.
		//
		// An empty bank is not an error. VAL_G's SELECT block makes a bank
		// only in the arms whose event flags are set, so the fall-through arm
		// (`*gra AEPI_SEL_00A`) reaches this command with no base graphic. The
		// original simply has nothing to composite and continues.
		if o.Bank.Base == "" {
			s.dirty()
			return nil
		}
		o.clearBlits()
		o.Painted = append(o.Painted, stage.Sprite(o.Bank.Base, 0, 0))
		for _, p := range o.Bank.Blits {
			o.applyBlit(p)
		}
	case "obj_b_end":
		o.Bank = objectBank{}
	default:
		return bad()
	}
	s.dirty()
	return nil
}

func (o *objectState) applyBlit(p objectBlit) {
	name := p.Asset
	if name == "" {
		// Older portable saves stored only the slot in each retained blit.
		name = o.Slots[p.Slot]
	}
	if name == "" || len(o.Painted) >= 128 {
		return
	}
	l := stage.Sprite(name, p.At.X, p.At.Y)
	l.W, l.H = p.Size.X, p.Size.Y
	o.Painted = append(o.Painted, l)
}

const objectTexturePrefix = "#marble:object:"

func (s *Session) objectTexture(name string) (image.Image, error) {
	sheet, err := s.render.Image(backgroundSourcePrefix + name)
	if err != nil {
		return nil, err
	}
	return decodeObjectTexture(sheet)
}

func decodeObjectTexture(sheet image.Image) (image.Image, error) {
	b := sheet.Bounds()
	rgb, ok := sheet.(*image.RGBA)
	if !ok || b.Dy()%2 != 0 {
		return sheet, nil
	}
	// The original object loader splits the sheet vertically. A decoded PRS
	// has opaque RGB in both planes. Keep loose or already-alpha assets intact
	// when the lower half contains color or transparency of its own.
	half := b.Dy() / 2
	for y := b.Min.Y + half; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := rgb.RGBAAt(x, y)
			if c.R != c.G || c.R != c.B || c.A != 255 {
				return sheet, nil
			}
		}
	}
	return verticalCoverage(sheet, image.Rect(0, 0, b.Dx(), half))
}

// Vertical sheets store each color tile directly above its coverage tile.
// Coordinates are texture-local, including for a tile inside a packed atlas.
func verticalCoverage(sheet image.Image, tile image.Rectangle) (image.Image, error) {
	b := sheet.Bounds()
	at := b.Min.Add(tile.Min)
	covered := tile.Add(b.Min).Add(image.Pt(0, tile.Dy()))
	if tile.Empty() || !tile.Add(b.Min).In(b) || !covered.In(b) {
		return nil, fmt.Errorf("marble: coverage tile %v outside image %v", tile, b)
	}
	bounds := image.Rectangle{Max: tile.Size()}
	color, mask := image.NewNRGBA(bounds), image.NewNRGBA(bounds)
	draw.Draw(color, bounds, sheet, at, draw.Src)
	draw.Draw(mask, bounds, sheet, covered.Min, draw.Src)
	return stage.ActorCoverage(color, mask)
}

func (s *Session) overlayObject(f []string) error {
	if len(f) < 1 || len(f) > 2 || f[0] == "" {
		return fmt.Errorf("invalid OVR operands")
	}
	mode := 6
	if len(f) == 2 {
		var err error
		mode, err = integer(f[1])
		if err != nil {
			return err
		}
	}
	key := ""
	if !strings.EqualFold(f[0], "OFF") {
		key = overlayTexturePrefix + f[0]
		if _, err := s.render.Image(key); err != nil {
			return err
		}
	}
	old := s.sceneAt()
	s.visual.Objects.Overlay = key
	s.playTransition(old, mode)
	s.dirty()
	return nil
}

const overlayTexturePrefix = "#marble:overlay:"

func (s *Session) overlayTexture(name string) (image.Image, error) {
	img, err := s.packs.Image(name)
	if err != nil {
		return nil, err
	}
	// OVR and EFXANIM use a 1600x600 RGB+coverage sheet. Use a single
	// premultiplied texture so the CPU and CAPI drawing paths agree.
	if img.Bounds().Dx() == 2*stage.Width && img.Bounds().Dy() == stage.Height {
		return sheetCoverage(img, stage.Width, stage.Height, 0)
	}
	return img, nil
}

func (s *Session) scrollObject(f []string) error {
	if len(f) != 4 || f[0] == "" {
		return fmt.Errorf("invalid SCROLL operands")
	}
	var v [3]int
	for i, a := range f[1:] {
		n, err := integer(a)
		if err != nil {
			return err
		}
		v[i] = n
	}
	direction, ms, transition := v[0], v[1], v[2]
	if direction < 0 || direction > 3 || ms < 1 || ms > 5000 {
		return fmt.Errorf("invalid SCROLL direction or interval")
	}
	img, err := s.render.Image(f[0])
	if err != nil {
		return err
	}
	// Original SCROLL blits a destination-sized viewport of the source and
	// advances by one pixel per tick. The third operand is the blit effect.
	b := img.Bounds().Size()
	w, h := max(0, b.X-stage.Width), max(0, b.Y-stage.Height)
	var start, end image.Point
	switch direction {
	case 0:
		start.Y = h
	case 1:
		end.X = w
	case 2:
		end.Y = h
	case 3:
		start.X = w
	}
	distance := max(max(start.X, end.X), max(start.Y, end.Y))
	old := s.sceneAt()
	every := time.Duration(ms) * time.Millisecond
	s.visual.Objects.Scroll = objectScroll{Asset: f[0], Start: start, End: end, At: s.clock.now, Every: every, Distance: distance}
	s.unlockGraphic(f[0])
	s.playTransition(old, transition)
	if s.visual.Transition.Duration > 0 {
		s.visual.Objects.Scroll.At += s.visual.Transition.Duration
	}
	if distance > 0 {
		s.wait(s.visual.Transition.Duration+time.Duration(distance)*every, true)
	}
	s.dirty()
	return nil
}

func (s *Session) animateObjects(f []string) error {
	if len(f) < 1 || len(f) > 102 || f[0] == "" {
		return fmt.Errorf("invalid EFXANIM operands")
	}
	ms := 50
	if len(f) >= 2 && f[1] != "" {
		var err error
		ms, err = integer(f[1])
		if err != nil || ms < 1 || ms > 5000 {
			return fmt.Errorf("invalid EFXANIM interval")
		}
	}
	var names []string
	readFrame := func(n int) bool {
		name := fmt.Sprintf("%s_%03d", f[0], n)
		if !s.isImage(name) {
			return false
		}
		names = append(names, overlayTexturePrefix+name)
		return true
	}
	if len(f) > 2 {
		for _, a := range f[2:] {
			n, err := integer(a)
			if err != nil || n < 0 || n > 999 {
				return fmt.Errorf("invalid EFXANIM frame %q", a)
			}
			if !readFrame(n) {
				break // native loader stops at the first unavailable frame
			}
		}
	} else {
		for n := 0; n < 100 && readFrame(n); n++ {
		}
	}
	if len(names) == 0 {
		return nil
	}
	every := time.Duration(ms) * time.Millisecond
	s.visual.Objects.Effect = objectAnimation{Frames: names, At: s.clock.now, Every: every}
	s.wait(time.Duration(len(names))*every, true)
	s.dirty()
	return nil
}

func (s *Session) objectLayers(scene *stage.Scene) {
	o := &s.visual.Objects
	for _, l := range o.Painted {
		scene.Add(l)
	}
	if a := o.Scroll; a.Asset != "" {
		point := a.End
		if a.Distance > 0 && a.Every > 0 {
			point = a.Start.Add(image.Pt((a.End.X-a.Start.X)*a.Index/a.Distance, (a.End.Y-a.Start.Y)*a.Index/a.Distance))
		}
		scene.Add(stage.Sprite(a.Asset, -point.X, -point.Y))
	}
	if o.Overlay != "" {
		scene.Add(stage.Sprite(o.Overlay, 0, 0))
	}
	if a := o.Effect; len(a.Frames) > 0 {
		scene.Add(stage.Sprite(a.Frames[a.Index], 0, 0))
	}
}

func (s *Session) updateObjects() bool {
	o := &s.visual.Objects
	changed := false
	if a := &o.Scroll; a.Every > 0 && a.Distance > 0 {
		n := int(min(time.Duration(a.Distance), max(0, s.clock.now-a.At)/a.Every))
		if n != a.Index {
			a.Index = n
			changed = true
		}
		if n == a.Distance {
			a.Every = 0
		}
	}
	if a := &o.Effect; len(a.Frames) > 0 && a.Every > 0 {
		index := int(max(0, s.clock.now-a.At) / a.Every)
		if index >= len(a.Frames) {
			*a = objectAnimation{}
			return true
		}
		if a.Index != index {
			a.Index = index
			changed = true
		}
	}
	return changed
}

func (s *Session) skipObjectWait() {
	o := &s.visual.Objects
	if o.Scroll.Every > 0 {
		o.Scroll.Index, o.Scroll.Every = o.Scroll.Distance, 0
	}
	o.Effect = objectAnimation{}
}
