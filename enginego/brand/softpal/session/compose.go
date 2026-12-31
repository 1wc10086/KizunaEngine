package session

import (
	"fmt"
	"strings"
	"unsafe"

	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/gfx"
	"kizuna/enginego/brand/softpal/vm"
)

// decodedTexture is one cached RGBA image.
type decodedTexture struct {
	id uint32
	tinted bool
	tint uint32
	width, height int
	rgba          []byte
	cellW, cellH  int
	offsetX       int32
	offsetY       int32
}

// imageExtensions are the suffixes the original resource probes for a bare
// image name, in lookup order.
var imageExtensions = []string{"", ".PGD", ".pgd", ".PNG", ".png", ".TGA", ".tga", ".BMP", ".bmp", ".JPG", ".jpg"}

// loadTexture resolves an asset name through the resource manager and decodes
// it once. Misses are cached as nil so a script polling a missing image does
// not hit the archive every frame.
func (s *Session) loadTexture(name string) *decodedTexture {
	if tex, ok := s.textures.get(name); ok {
		return tex
	}
	var tex *decodedTexture
	if raw, err := s.openImageLocked(name); err == nil {
		visited := map[string]bool{imageKey(name): true}
		resolve := func(base string) ([]byte, error) {
			// Each PGD3 header points to one base. A repeated stem is a
			// cycle even if intermediate headers vary case or suffix.
			key := imageKey(base)
			if visited[key] {
				return nil, fmt.Errorf("softpal: cyclic PGD3 base %q", base)
			}
			visited[key] = true
			return s.openImageLocked(base)
		}
		if img, err := gfx.DecodeWithResolver(raw, resolve); err == nil {
			tex = &decodedTexture{
				width: int(img.Width), height: int(img.Height), rgba: img.RGBA,
				cellW: int(img.CellWidth), cellH: int(img.CellHeight),
				offsetX: img.OffsetX, offsetY: img.OffsetY,
			}
		}
	}
	s.textures.put(name, tex)
	return tex
}

func imageKey(name string) string {
	name = strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	return strings.TrimSuffix(name, ".pgd")
}

func (s *Session) openImageLocked(name string) ([]byte, error) {
	for _, ext := range imageExtensions {
		asset, err := s.rm.Open(name + ext)
		if err == nil {
			return asset.Bytes, nil
		}
		if !format.IsAssetNotFound(err) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("softpal: missing image %q", name)
}

func (s *Session) imageLayoutLocked(name string) (vm.ImageLayout, bool) {
	tex := s.loadTexture(name)
	if tex == nil {
		return vm.ImageLayout{}, false
	}
	return vm.ImageLayout{
		Width: int32(tex.width), Height: int32(tex.height),
		CellWidth: int32(max(1, tex.cellW)), CellHeight: int32(max(1, tex.cellH)),
		OffsetX: tex.offsetX, OffsetY: tex.offsetY,
	}, true
}

// AssetSize returns the byte length of a host-requested asset, or 0.
func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	bytes, err := s.assetLocked(path)
	if err != nil {
		return 0
	}
	return len(bytes)
}

// ReadAsset copies an asset into the host buffer and returns the byte count.
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	bytes, err := s.assetLocked(path)
	if err != nil || dst == nil || n <= 0 {
		return 0
	}
	if n > len(bytes) {
		n = len(bytes)
	}
	copy(unsafe.Slice((*byte)(dst), n), bytes[:n])
	if n == len(bytes) {
		delete(s.assetsCache, path)
	}
	return n
}

// assetLocked opens and caches one asset by the exact host path. The host uses
// this to fetch audio/movie files referenced by AudioEvents, so the path is
// looked up verbatim first and then with the archive's normalisation.
func (s *Session) assetLocked(path string) ([]byte, error) {
	if cached, ok := s.assetsCache[path]; ok {
		return cached, nil
	}
	if s.rm == nil {
		return nil, errNotOpen
	}
	asset, err := s.rm.Open(path)
	if err != nil {
		return nil, err
	}
	s.assetsCache[path] = asset.Bytes
	return asset.Bytes, nil
}
