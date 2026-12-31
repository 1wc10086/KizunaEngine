// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
)

const (
	maxPictureBytes     = 128 << 20
	recentPictureBudget = 32 << 20
	recentPictureCount  = 32
)

type picture struct {
	format.G00Frame
	id  uint32
	rev uint32
}

type album struct {
	g00      *format.G00
	frames   []*picture
	retained int
}

type albumCacheEntry struct {
	name string
	data *album
}

type pictureStore struct {
	gameDir string
	roots   []string
	nextID  uint32
	recent  []albumCacheEntry
	buffers map[int]albumCacheEntry
	// movieSerial 是跨舞台形态共享的对象影片序列号计数器：主舞台与 EXCALL
	// 独立舞台共用一个 store，若各自计数会发出相同 serial，宿主按 serial
	// 回提交时会歧义。
	movieSerial uint32
}

// SetAssetRoots updates named lookup when a save selects a different append.
// Objects still holding an old texture keep it until the script replaces it.
func (r *Runtime) SetAssetRoots(roots []string) {
	if !slices.Equal(r.store.roots, roots) {
		r.store.roots = roots
		r.store.recent = nil
		clear(r.store.buffers)
		r.cursor.name, r.cursor.frames = "", nil
	}
}

// RestoreWithAssetRoots prepares every restored object against its append's
// resources before publishing the saved stage. A failed validation leaves
// the current stage's lookup paths and pinned albums in place.
func (r *Runtime) RestoreWithAssetRoots(snapshot Snapshot, now time.Time, roots []string) error {
	if slices.Equal(r.store.roots, roots) {
		return r.Restore(snapshot, now)
	}
	oldRoots, oldRecent, oldBuffers := r.store.roots, r.store.recent, r.store.buffers
	r.store.roots, r.store.recent, r.store.buffers = roots, nil, nil
	if err := r.Restore(snapshot, now); err != nil {
		r.store.roots, r.store.recent, r.store.buffers = oldRoots, oldRecent, oldBuffers
		return err
	}
	r.cursor.name, r.cursor.frames = "", nil
	return nil
}

// SetG00Buffer uses the same lookup as the script's sprites. A live slot
// keeps the album reachable even if the recent-picture cache evicts it.
func (r *Runtime) SetG00Buffer(slot int, name string) error {
	var a *album
	var err error
	var key string
	if strings.Contains(name, "|") {
		key = compositePictureKey(name)
		a, _, err = r.store.load(name, 0)
	} else {
		rel := path.Clean(strings.ReplaceAll(name, "\\", "/"))
		key = namedPictureKey(rel, false)
		a, _, err = r.store.loadFrom(rel, 0, false, false)
	}
	if err != nil {
		delete(r.store.buffers, slot)
		return err
	}
	if r.store.buffers == nil {
		r.store.buffers = make(map[int]albumCacheEntry)
	}
	r.store.buffers[slot] = albumCacheEntry{name: key, data: a}
	return nil
}

func (r *Runtime) FreeG00Buffer(slot int) { delete(r.store.buffers, slot) }

func (r *Runtime) FreeG00Buffers() { clear(r.store.buffers) }

func compositePictureKey(name string) string {
	return "compose:" + strings.ToLower(strings.ReplaceAll(name, " ", ""))
}

func namedPictureKey(rel string, background bool) string {
	if background {
		return "bg:" + strings.ToLower(rel)
	}
	return "g00:" + strings.ToLower(rel)
}

// frame lazily decodes one pattern. Geometry and PATNO queries reuse the
// selected picture, while the album preserves the other pattern indices.
func (ps *pictureStore) frame(a *album, pattern int32) (*picture, error) {
	index := int(max(0, pattern))
	if index >= len(a.frames) {
		return nil, fmt.Errorf("picture pattern %d outside album of %d", index, len(a.frames))
	}
	if p := a.frames[index]; p != nil {
		return p, nil
	}
	frame, err := a.g00.DecodeFrame(index)
	if err != nil {
		return nil, err
	}
	p := ps.newPicture(frame)
	// A large animated album must not accumulate one full texture per PATNO.
	// Active objects retain their current picture independently of this cache.
	if a.retained+len(p.Pixels) > recentPictureBudget {
		for i, old := range a.frames {
			if old != nil {
				a.frames[i] = nil
				a.retained -= len(old.Pixels)
			}
		}
	}
	a.frames[index] = p
	a.retained += len(p.Pixels)
	ps.trim()
	return p, nil
}

func (ps *pictureStore) newPicture(frame format.G00Frame) *picture {
	ps.nextID++
	return &picture{G00Frame: frame, id: ps.nextID}
}

func (ps *pictureStore) load(name string, pattern int32) (*album, *picture, error) {
	if strings.Contains(name, "|") {
		if pattern != 0 {
			return nil, nil, fmt.Errorf("composed G00 only has pattern 0")
		}
		descriptor := strings.ReplaceAll(name, " ", "")
		cacheKey := compositePictureKey(descriptor)
		a := ps.reuse(cacheKey)
		if a == nil {
			p, err := ps.composeAlbum(descriptor)
			if err != nil {
				return nil, nil, err
			}
			a = &album{frames: []*picture{p}, retained: len(p.Pixels)}
			ps.remember(cacheKey, a)
		}
		return a, a.frames[0], nil
	}
	a, img, err := ps.loadFrom(name, pattern, false, false)
	if err == nil {
		return a, img, nil
	}
	// Background loading searches g00 then bg within each append directory
	// and always selects the first cut if the requested sprite cut failed.
	if bg, first, bgErr := ps.loadFrom(name, 0, true, false); bgErr == nil {
		return bg, first, nil
	}
	return nil, nil, err
}

func (ps *pictureStore) loadFrom(name string, pattern int32, background, g00Only bool) (*album, *picture, error) {
	rel := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if rel == "." || !fs.ValidPath(rel) || strings.Contains(rel, ":") {
		return nil, nil, fmt.Errorf("invalid picture path %q", name)
	}
	cacheKey := namedPictureKey(rel, background)
	if a := ps.reuse(cacheKey); a != nil {
		if g00Only && a.g00 == nil {
			return nil, nil, fmt.Errorf("picture %q is not G00", name)
		}
		if g00Only {
			pattern = min(pattern, int32(len(a.frames)-1))
		}
		p, err := ps.frame(a, pattern)
		return a, p, err
	}

	file := ps.resolve(rel, background)
	if file == "" {
		return nil, nil, fmt.Errorf("picture %q: %w", name, fs.ErrNotExist)
	}
	a, err := ps.read(file)
	if err != nil {
		return nil, nil, err
	}
	if g00Only && a.g00 == nil {
		return nil, nil, fmt.Errorf("picture %q is not G00", name)
	}
	if g00Only {
		pattern = min(pattern, int32(len(a.frames)-1))
	}
	p, err := ps.frame(a, pattern)
	if err != nil {
		return nil, nil, err
	}
	ps.remember(cacheKey, a)
	return a, p, nil
}

func (ps *pictureStore) resolve(rel string, background bool) string {
	if strings.Contains(rel, "/") {
		// A full relative path is resolved from the project before searching
		// the append directories, just as C_tnm_ini resolves PCT resources.
		if candidate := resource.CaseFile(ps.gameDir, rel); candidate != "" {
			return candidate
		}
	}
	extensions := []string{".g00", ".bmp", ".png", ".jpg", ".dds"}
	if path.Ext(rel) != "" {
		extensions = []string{""}
	}
	directories := []string{"g00"}
	if background {
		directories = []string{"g00", "bg"}
	}
	for _, root := range ps.roots {
		for _, dir := range directories {
			for _, ext := range extensions {
				if candidate := resource.CaseFile(root, path.Join(dir, rel+ext)); candidate != "" {
					return candidate
				}
			}
		}
	}
	return ""
}

func (ps *pictureStore) read(name string) (*album, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() <= 0 || info.Size() > maxPictureBytes {
		return nil, fmt.Errorf("picture %q has unsupported size %d", name, info.Size())
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".g00":
		raw := make([]byte, info.Size())
		if _, err := io.ReadFull(file, raw); err != nil {
			return nil, err
		}
		g00, err := format.G00Parse(raw)
		if err != nil {
			return nil, err
		}
		return &album{
			g00: g00, frames: make([]*picture, len(g00.Cuts)),
			retained: g00.StorageBytes(),
		}, nil
	case ".dds":
		src, err := format.DecodeDDS(io.LimitReader(file, info.Size()))
		if err != nil {
			return nil, err
		}
		return ps.fromImage(src), nil
	}

	config, _, err := image.DecodeConfig(file)
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 ||
		config.Width > 16384 || config.Height > 16384 ||
		int64(config.Width)*int64(config.Height) > (64<<20)/4 {
		return nil, errors.New("picture dimensions exceed texture limit")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(io.LimitReader(file, info.Size()))
	if err != nil {
		return nil, err
	}
	return ps.fromImage(src), nil
}

func (ps *pictureStore) fromImage(src image.Image) *album {
	size := src.Bounds().Size()
	bounds := image.Rectangle{Max: size}
	// Convert into straight bytes once. The C API premultiplies directly
	// into the host's buffer when a texture is requested.
	pixels := image.NewNRGBA(bounds)
	draw.Draw(pixels, bounds, src, src.Bounds().Min, draw.Src)
	for i := 0; i < len(pixels.Pix); i += 4 {
		pixels.Pix[i], pixels.Pix[i+2] = pixels.Pix[i+2], pixels.Pix[i]
	}
	p := ps.newPicture(format.G00Frame{
		Width: size.X, Height: size.Y,
		OriginalWidth: size.X, OriginalHeight: size.Y,
		Pixels: pixels.Pix,
	})
	return &album{frames: []*picture{p}, retained: len(p.Pixels)}
}

func (ps *pictureStore) reuse(name string) *album {
	for i, e := range ps.recent {
		if e.name == name {
			copy(ps.recent[1:i+1], ps.recent[:i])
			ps.recent[0] = e
			return e.data
		}
	}
	for _, entry := range ps.buffers {
		if entry.name == name {
			return entry.data
		}
	}
	return nil
}

func (ps *pictureStore) remember(name string, data *album) {
	ps.recent = append(ps.recent, albumCacheEntry{})
	copy(ps.recent[1:], ps.recent)
	ps.recent[0] = albumCacheEntry{name, data}
	ps.trim()
}

func (ps *pictureStore) trim() {
	n, size := 0, 0
	for n < min(recentPictureCount, len(ps.recent)) {
		size += ps.recent[n].data.retained
		if size > recentPictureBudget {
			break
		}
		n++
	}
	clear(ps.recent[n:])
	ps.recent = ps.recent[:n]
}

func (p *picture) cloneFrame() format.G00Frame {
	frame := p.G00Frame
	frame.Pixels = bytes.Clone(frame.Pixels)
	return frame
}
