package layers

import (
	"container/list"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"

	xdraw "golang.org/x/image/draw"

	"kizuna/enginego/core"
)

const imageBudget = 56 << 20

// Loader maps names to immutable game textures. The frame cache owns only the
// decoded working set; it never expands all of mg_gra on Open.
type Loader func(string) (image.Image, error)

type textureKey struct {
	asset string
	crop  image.Rectangle
	argb  uint32
	solid bool
}

type texture struct {
	id  uint32
	key textureKey
	img image.Image
}

type cachedImage struct {
	name string
	img  image.Image
	size int
}

type Renderer struct {
	load    Loader
	bounds  image.Rectangle
	nearest bool

	images map[string]*list.Element
	lru    list.List
	bytes  int
	budget int

	ids           map[textureKey]uint32
	nextID        uint32
	visible       map[uint32]texture
	sequence      uint64
	lastSig       uint64
	projected     core.DrawList
	projectedAt   uint64
	projectedCaps core.DrawListCapabilities
}

func NewRenderer(width, height int, nearest bool, load Loader) *Renderer {
	return &Renderer{
		load: load, bounds: image.Rect(0, 0, width, height), nearest: nearest,
		budget: imageBudget, images: make(map[string]*list.Element),
		ids: make(map[textureKey]uint32), visible: make(map[uint32]texture),
	}
}

// Forget drops a generated texture's decoded value and identities for all
// crops. The currently published list still owns its immutable pixel snapshot;
// a later publication, even with the same logical name, needs a fresh ID.
func (r *Renderer) Forget(name string) {
	key := strings.ToLower(name)
	if e := r.images[key]; e != nil {
		r.evict(e)
	}
	for k := range r.ids {
		if k.asset == key && !k.solid {
			delete(r.ids, k)
		}
	}
}

// LowMemory shrinks the decoded cache while keeping live texture references.
// The original setting was chiefly a memory/performance tradeoff.
func (r *Renderer) LowMemory(enable bool) {
	r.budget = imageBudget
	if enable {
		r.budget = 24 << 20
	}
	for r.bytes > r.budget {
		r.evict(r.lru.Back())
	}
}

func (r *Renderer) evict(e *list.Element) {
	c := e.Value.(cachedImage)
	r.bytes -= c.size
	delete(r.images, c.name)
	r.lru.Remove(e)
}

func (r *Renderer) Image(name string) (image.Image, error) {
	key := strings.ToLower(name)
	if e := r.images[key]; e != nil {
		r.lru.MoveToFront(e)
		return e.Value.(cachedImage).img, nil
	}
	if r.load == nil {
		return nil, fmt.Errorf("layers: no source for %q", name)
	}
	img, err := r.load(name)
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("layers: empty texture %q", name)
	}
	b := img.Bounds()
	if b.Empty() || b.Dx() > 16384 || b.Dy() > 16384 || int64(b.Dx())*int64(b.Dy())*4 > 64<<20 {
		return nil, fmt.Errorf("layers: invalid texture size %s: %v", name, b)
	}
	size := b.Dx() * b.Dy() * 4
	if size <= r.budget {
		for r.bytes+size > r.budget {
			r.evict(r.lru.Back())
		}
		r.images[key] = r.lru.PushFront(cachedImage{key, img, size})
		r.bytes += size
	}
	return img, nil
}

func rgba(argb uint32) color.NRGBA {
	return color.NRGBA{R: byte(argb >> 16), G: byte(argb >> 8), B: byte(argb), A: byte(argb >> 24)}
}

func (r *Renderer) resolve(layer Layer) (textureKey, image.Image, image.Rectangle, error) {
	key := textureKey{strings.ToLower(layer.Asset), layer.Source, layer.Color, layer.Solid}
	var img image.Image
	var err error
	if layer.Solid {
		c := image.NewNRGBA(image.Rect(0, 0, 1, 1))
		c.SetNRGBA(0, 0, rgba(layer.Color))
		img = c
	} else if img, err = r.Image(layer.Asset); err != nil {
		return key, nil, image.Rectangle{}, err
	}
	b := img.Bounds()
	if !layer.Source.Empty() {
		cut := layer.Source.Add(b.Min)
		if !cut.In(b) {
			return key, nil, image.Rectangle{}, fmt.Errorf("layers: texture %s cutout %v outside %v", layer.Asset, cut, b)
		}
		if v, ok := img.(interface {
			SubImage(image.Rectangle) image.Image
		}); ok {
			img = v.SubImage(cut)
		} else {
			part := image.NewRGBA(cut)
			draw.Draw(part, cut, img, cut.Min, draw.Src)
			img = part
		}
	}
	w, h := layer.W, layer.H
	if w <= 0 {
		w = img.Bounds().Dx()
	}
	if h <= 0 {
		h = img.Bounds().Dy()
	}
	return key, img, image.Rect(layer.X, layer.Y, layer.X+w, layer.Y+h), nil
}

// DrawList is deliberately immutable after publication: a texture upload can
// arrive after the next logic tick, but before the next published draw list.
func (r *Renderer) DrawList(scene Scene, caps core.DrawListCapabilities, revision uint64) (core.DrawList, error) {
	r.sequence++
	if r.projected.Version != 0 && r.projectedAt == revision && r.projectedCaps == caps {
		copy := r.projected
		copy.ListID, copy.TextOnly = r.sequence, true
		return copy, nil
	}
	dl := core.DrawList{
		Version: 1, ListID: r.sequence, Width: int32(r.bounds.Dx()), Height: int32(r.bounds.Dy()), Nearest: r.nearest,
		Clear: scene.Clear | 0xff000000,
	}
	ops := make([]core.DrawOp, 0, len(scene.Layers))
	visible := make(map[uint32]texture)
	for _, l := range scene.Layers {
		if l.Opacity == 0 || !l.Solid && l.Asset == "" {
			continue
		}
		if l.Solid && l.Clip.Empty() && l.Opacity == 255 && caps&core.DrawListSolidRects != 0 {
			ops = append(ops, core.DrawOp{Kind: core.OpKindSolid, X: int32(l.X), Y: int32(l.Y), W: int32(l.W), H: int32(l.H), Color: l.Color, Alpha: 1})
			continue
		}
		key, img, rect, err := r.resolve(l)
		if err != nil {
			return core.DrawList{}, err
		}
		if !rect.Overlaps(r.bounds) {
			continue
		}
		id := r.ids[key]
		if id == 0 {
			if len(r.ids) >= 1<<18 || r.nextID == ^uint32(0) {
				return core.DrawList{}, fmt.Errorf("layers: texture identity limit reached")
			}
			r.nextID++
			id = r.nextID
			r.ids[key] = id
		}
		if _, ok := visible[id]; !ok {
			kind := core.TexAsset
			if key.solid {
				kind = core.TexSolid
			}
			visible[id] = texture{id, key, img}
			dl.Textures = append(dl.Textures, core.TexDesc{
				ID: id, Kind: kind, Asset: l.Asset, W: uint32(img.Bounds().Dx()), H: uint32(img.Bounds().Dy()),
				RGBA: l.Color, Rev: 1,
			})
		}
		op := core.DrawOp{
			Kind: core.OpKindLayer, Tex: id, X: int32(rect.Min.X), Y: int32(rect.Min.Y),
			W: int32(rect.Dx()), H: int32(rect.Dy()), Alpha: float32(l.Opacity) / 255,
		}
		if l.FlipX {
			op.W = -op.W
		}
		if l.FlipY {
			op.H = -op.H
		}
		if c := l.Clip; !c.Empty() {
			op.Clip = &[4]int32{int32(c.Min.X), int32(c.Min.Y), int32(c.Max.X), int32(c.Max.Y)}
		}
		ops = append(ops, op)
	}
	dl.Passes = []core.DrawPass{{Target: core.PassScreen, W: uint32(r.bounds.Dx()), H: uint32(r.bounds.Dy()), Ops: ops}}
	dl.Sig = listSignature(dl.Clear, ops)
	dl.TextOnly = dl.Sig == r.lastSig
	r.visible, r.lastSig = visible, dl.Sig
	r.projected, r.projectedAt, r.projectedCaps = dl, revision, caps
	return dl, nil
}

// Only the drawable list is part of the signature. A changed text overlay can
// ride the retained-list reply without invalidating the host's GPU textures.
func listSignature(clear uint32, ops []core.DrawOp) uint64 {
	sig := uint64(14695981039346656037)
	add := func(n uint32) {
		sig ^= uint64(n)
		sig *= 1099511628211
	}
	add(clear)
	for _, op := range ops {
		for _, n := range [...]uint32{uint32(op.Kind), op.Tex, uint32(op.X), uint32(op.Y), uint32(op.W), uint32(op.H), uint32(op.Alpha*255 + 0.5), op.Color} {
			add(n)
		}
		if op.Clip != nil {
			add(1)
			for _, n := range *op.Clip {
				add(uint32(n))
			}
		} else {
			add(0)
		}
	}
	if sig == 0 {
		return 1
	}
	return sig
}

func (r *Renderer) BakeTextureInto(id uint32, dst []byte) (core.BakedTexInfo, int) {
	t, ok := r.visible[id]
	if !ok {
		return core.BakedTexInfo{}, 0
	}
	b := t.img.Bounds()
	return core.BakedTexInfo{W: b.Dx(), H: b.Dy(), Rev: 1}, EncodeBGRA(dst, t.img)
}

// Raster is the same composition for thumbnails and older hosts. The clipped
// destination keeps its original coordinates when scaled; scaling the clipped
// source independently would shift a sprite while it crosses the screen edge.
func (r *Renderer) Raster(scene Scene) (*image.RGBA, error) {
	dst := image.NewRGBA(r.bounds)
	draw.Draw(dst, dst.Rect, image.NewUniform(rgba(scene.Clear|0xff000000)), image.Point{}, draw.Src)
	for _, l := range scene.Layers {
		if l.Opacity == 0 || !l.Solid && l.Asset == "" {
			continue
		}
		_, img, rect, err := r.resolve(l)
		if err != nil {
			return nil, err
		}
		clip := rect.Intersect(dst.Rect)
		if !l.Clip.Empty() {
			clip = clip.Intersect(l.Clip)
		}
		if clip.Empty() {
			continue
		}
		target := dst.SubImage(clip).(*image.RGBA)
		b := img.Bounds()
		if l.FlipX || l.FlipY {
			img = flipped{img, l.FlipX, l.FlipY}
		}
		if rect.Size() == b.Size() {
			var mask image.Image
			if l.Opacity != 255 {
				mask = image.NewUniform(color.Alpha{A: l.Opacity})
			}
			draw.DrawMask(target, clip, img, b.Min.Add(clip.Min.Sub(rect.Min)), mask, image.Point{}, draw.Over)
			continue
		}
		var options *xdraw.Options
		if l.Opacity != 255 {
			options = &xdraw.Options{DstMask: image.NewUniform(color.Alpha{A: l.Opacity})}
		}
		if r.nearest {
			xdraw.NearestNeighbor.Scale(target, rect, img, b, draw.Over, options)
		} else {
			xdraw.BiLinear.Scale(target, rect, img, b, draw.Over, options)
		}
	}
	return dst, nil
}

type flipped struct {
	image.Image
	x, y bool
}

func (f flipped) At(x, y int) color.Color {
	b := f.Bounds()
	if f.x {
		x = b.Min.X + b.Max.X - 1 - x
	}
	if f.y {
		y = b.Min.Y + b.Max.Y - 1 - y
	}
	return f.Image.At(x, y)
}
