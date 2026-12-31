package session

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/image/bmp"

	"kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/core"
	"kizuna/enginego/core/layers"
)

type visualState struct {
	background string
	standing   []string
	overlay    [50]string
	overlayAt  [50]image.Point
	interlude  bool
	mask       string
	viewport   string
	shake      screenShake
	fade       fadeState
	frozen     *layers.Scene
	transition transitionState
}

type transitionState struct {
	mode       int
	start, end time.Duration
	previous   *image.RGBA
	rule       *image.Gray
}

func (v visualState) clone() visualState {
	v.standing = append([]string(nil), v.standing...)
	return v
}

func (s *Session) image(name string) (image.Image, error) {
	if name == transitionTexture && s.visual.transition.previous != nil {
		return s.visual.transition.texture(s.clock.now), nil
	}
	if name == "@panic" {
		path := foldedGameFile(s.gameDir, "panic.bmp")
		if path == "" {
			return nil, fmt.Errorf("dxlib: panic.bmp not found")
		}
		return readPanic(path)
	}
	if strings.HasPrefix(name, "@slot/") {
		return s.slotImage(name)
	}
	return s.pack.Image(name)
}

func readPanic(path string) (image.Image, error) {
	f, err := openBoundedFile(path, 64<<20)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, err := bmp.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 16<<20 {
		return nil, fmt.Errorf("dxlib: invalid panic bitmap dimensions")
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	return bmp.Decode(f)
}

func (s *Session) assetDimensions(name string) (image.Point, bool) {
	if s.gfx == nil {
		return image.Point{}, false
	}
	img, err := s.gfx.Image(name)
	if err != nil {
		return image.Point{}, false
	}
	return img.Bounds().Size(), true
}

func solidBackground(name string) (uint32, bool) {
	if len(name) != 4 || name[0] != 'S' {
		return 0, false
	}
	argb := uint32(0xff000000)
	for i := 1; i <= 3; i++ {
		// The original shifts a hex digit four bits, and maps any other
		// character to 255 (SGGG is white, SFFF is 240 per channel).
		v, err := strconv.ParseUint(name[i:i+1], 16, 4)
		if err == nil {
			v <<= 4
		} else {
			v = 255
		}
		argb |= uint32(v) << (8 * (3 - i))
	}
	return argb, true
}

var spriteCenters = [][]int{
	nil, {0}, {-200, 200}, {-320, 0, 320}, {-450, -150, 150, 450}, {-500, -250, 0, 250, 500},
}

func (s *Session) layoutScene() (layers.Scene, error) {
	out := layers.Scene{}
	if color, ok := solidBackground(s.visual.background); ok {
		out.Clear = color
	} else {
		b, err := s.bgTable.Place(s.visual.background, image.Point{})
		if err != nil {
			return out, err
		}
		out.Layers = append(out.Layers, b...)
	}
	if n := len(s.visual.standing); n > 0 {
		if n >= len(spriteCenters) {
			return out, fmt.Errorf("dxlib: too many standing characters: %d", n)
		}
		centers := spriteCenters[n]
		for i, name := range s.visual.standing {
			if name == "-" || name == "" {
				continue
			}
			parts, err := s.sprites.Place(name, image.Point{})
			if err != nil {
				return out, err
			}
			base, err := s.gfx.Image(parts[0].Asset)
			if err != nil {
				return out, err
			}
			size := base.Bounds().Size()
			at := image.Pt(s.cfg.Size.X/2+centers[i]-size.X/2, s.cfg.Size.Y-size.Y)
			for _, l := range parts {
				l.X += at.X
				l.Y += at.Y
				out.Add(l)
			}
		}
	}
	for index, name := range s.visual.overlay {
		if name == "" {
			continue
		}
		parts, err := s.bgTable.Place(name, s.visual.overlayAt[index])
		if err != nil {
			return out, err
		}
		out.Layers = append(out.Layers, parts...)
	}
	if s.visual.interlude {
		out.Add(layers.Sprite("WP_BASE", 0, 0))
	}
	if name := s.visual.viewport; name != "" {
		bounds := image.Rectangle{Max: s.cfg.Size}
		if len(name) == 5 && name[0] == 'S' {
			rgb, _ := solidBackground(name[:4])
			alpha := uint64(255)
			if v, err := strconv.ParseUint(name[4:], 16, 4); err == nil {
				alpha = v << 4
			}
			out.Add(layers.Rect(bounds, rgb&0x00ffffff|uint32(alpha)<<24))
		} else {
			parts, err := s.bgTable.Place(name, image.Point{})
			if err != nil {
				return out, err
			}
			out.Layers = append(out.Layers, parts...)
		}
	}
	return out, nil
}

func (s *Session) setBackground(name string, mode int, clearStanding bool) error {
	name = strings.ToUpper(strings.TrimSpace(name))
	if name == "OFF" || name == "-" {
		return nil
	}
	before, err := s.visibleScene()
	if err != nil {
		return err
	}
	if clearStanding {
		s.visual.standing = nil
	}
	s.visual.background = name
	s.speaker = ""
	s.message.speaker = ""
	if name != "" && strings.HasPrefix(name, "#") {
		s.markImage(name)
	}
	return s.commitVisual(before, mode)
}

func (s *Session) visibleScene() (layers.Scene, error) {
	return s.sceneWithEffects()
}

func (s *Session) sceneFrame() (layers.Frame, error) {
	scene, err := s.visibleScene()
	if err != nil {
		return layers.Frame{}, err
	}
	f := layers.Frame{Scene: scene.Clone()}
	if s.panel.kind == panelPanic {
		f.Scene.Background("@panic")
		s.applyFade(&f)
		return f, nil
	}
	if s.choice.hitmap == nil && s.showWindow && !s.hidden && s.message.text != "" && s.panel.kind != panelGallery && s.panel.kind != panelSlots {
		// The strip layout (quickFlag) depends on the active screen, so it is
		// derived on every layout pass, not only on clicks: otherwise the
		// drawn strip and the hit-test table can disagree (a button visible
		// but not clickable, or vice versa).
		s.syncQuickFlag()
		s.cfg.PaintMessage(&f, s.message.speaker, s.message.text, s.message.shown, s.settings.windowOpacity)
		if s.step == core.StepAwaitInput && s.message.shown == s.message.total && s.panel.kind == panelNone && !s.skip {
			// One cell per 1/60 s: the sheet holds 60 square cells and the
			// native animation advances one cell per update at 60 fps, so a
			// cycle is one second. The two _CONFIG bytes that used to drive
			// this are the default text/auto speeds, not a frame step.
			frame := int(s.clock.now / (time.Second / 60))
			s.cfg.PaintWait(&f, s.waitArt, frame)
		}
		s.paintQuick(&f)
	}
	// The day plate is an overlay of the scenario view; the modal info
	// panel draws it through paintPanel instead, so it is not doubled.
	if s.panel.kind != panelInfo {
		s.paintInfoOverlay(&f)
	}
	if len(s.choice.items) != 0 && s.panel.kind == panelNone {
		s.paintChoice(&f)
	}
	s.paintPanel(&f)
	// The native brightness filter covers the whole backbuffer, so it is the
	// last paint in every frame including message, choices and panels.
	s.applyFade(&f)
	return f, nil
}

func (s *Session) frameLocked() (layers.Frame, error) {
	if s.frameVersion != s.version || s.frameVersion == 0 {
		f, err := s.sceneFrame()
		if err != nil {
			return f, err
		}
		s.frame, s.frameVersion = f, s.version
	}
	return s.frame, nil
}

func (s *Session) DrawList() core.DrawList { return s.DrawListWithCapabilities(0) }

// The list path needs every layer's decoded image in the renderer cache
// before it projects; otherwise the first projection decodes them all while
// the host is waiting on this RPC. sceneFrame already resolves each layer
// through gfx.Image while painting (PaintMessage/paintQuick just *add*
// layers, they do not resolve them), so drawListLocked does the resolving
// pass itself: gfx.DrawList calls resolve(layer) for every layer and caches
// the decoded image in the renderer's bounded LRU.

// DrawListWithCapabilities projects the current frame onto the GPU draw list.
//
// Ordering constraint (the reason this is not called from Compose): the
// renderer resolves *every* layer through its image cache on the first
// projection, and the image cache is shared with Compose. Calling it from
// inside Compose would make a nested Renderer.Image call while the session
// lock is held by the compose dispatch — a deadlock (Compose -> gfx ->
// Image -> loader -> pack.Read -> session). The capi compose dispatch holds
// the session mutex while it runs, so the two entry points must stay
// separate: the host calls OpDrawList and OpCompose on the same logical
// thread, and the renderer's own mutex protects the shared cache.
func (s *Session) DrawListWithCapabilities(caps core.DrawListCapabilities) core.DrawList {
	s.mu.Lock()
	defer s.mu.Unlock()
	dl, _ := s.drawListLocked(caps)
	return dl
}

func (s *Session) drawListLocked(caps core.DrawListCapabilities) (core.DrawList, []core.TextRun) {
	if s.gfx == nil {
		return core.DrawList{}, nil
	}
	f, err := s.layoutFrame()
	if err != nil {
		return core.DrawList{Version: 1, Unsupported: err.Error()}, nil
	}
	if s.visual.transition.needsRaster() && s.visual.transition.previous != nil {
		// The rule-mask wipe is a per-pixel composite of the captured frame,
		// which the list/GPU path cannot express. Report it as unsupported so
		// the host falls back to the bitmap for that frame; the transition
		// ends and the next frame is a list again.
		return core.DrawList{Version: 1, Width: int32(s.cfg.Size.X), Height: int32(s.cfg.Size.Y),
			Unsupported: "dxlib rule transition uses raster composition"}, nil
	}
	// Fade and the click-wait strip ride the list: fade is a solid black
	// rectangle (applyFade adds it below) and the wait strip is an image
	// slice, both expressible as list ops. Shake only offsets layer
	// coordinates, which the list already carries.
	dl, err := s.gfx.DrawList(f.Scene, caps, s.version)
	if err != nil {
		return core.DrawList{Version: 1, Unsupported: err.Error()}, nil
	}
	s.frameOnly = true
	// Keep the composed frame (with its text runs) so TextRuns() and the
	// next Compose see exactly what the list was built from.
	s.frame, s.frameVersion, s.frame.Text = f, s.version, f.Text
	return dl, f.Text
}

// layoutFrame builds the current frame at the native surface size. The
// renderer projects the layers at (0,0); a scene taller than the canvas
// (nothing in the shipped installs) is clipped by the renderer bounds.
func (s *Session) layoutFrame() (layers.Frame, error) {
	if s.gfx == nil {
		return layers.Frame{}, errNotOpen
	}
	return s.sceneFrame()
}

func (s *Session) BakeTextureInto(id uint32, dst []byte) (core.BakedTexInfo, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gfx == nil {
		return core.BakedTexInfo{}, 0
	}
	return s.gfx.BakeTextureInto(id, dst)
}

// TextRuns returns the text overlay of the most recently projected frame.
// The playback packet pairs it with the draw list built from the same frame,
// so both must come from the same layout pass; drawListLocked stores that
// frame. Before the first projection the list is empty (there is nothing on
// screen yet), which is what the host expects.
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]core.TextRun(nil), s.frame.Text...)
}

func (s *Session) ComposeWritesBGRA() bool { return true }

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gfx == nil {
		return false, errNotOpen
	}
	size := s.info.Width * s.info.Height * 4
	if dst == nil || n < size {
		return false, fmt.Errorf("dxlib: output buffer has %d bytes, need %d", n, size)
	}
	if !s.frameOnly && s.version == s.bitmap {
		return false, nil
	}
	f, err := s.frameLocked()
	if err != nil {
		return false, err
	}
	img, err := s.composeScene(f.Scene)
	if err != nil {
		return false, err
	}
	layers.EncodeBGRA(unsafe.Slice((*byte)(dst), size), img)
	// A Compose answers with pixels, so the frame is no longer "list only":
	// the next Compose may skip rendering only if the version still matches.
	s.bitmap, s.frameOnly = s.version, false
	// The native backbuffer is replaced wholesale by every composite; the
	// host needs the text overlay that belongs to these pixels.
	s.frame, s.frameVersion = f, s.version
	return true, nil
}

func (s *Session) asset(path string) ([]byte, error) {
	if s.pack == nil {
		return nil, errNotOpen
	}
	if _, ok := s.pack.Stat(resource.Graphics, path); ok || strings.HasPrefix(path, "@slot/") {
		img, err := s.gfx.Image(path)
		if err != nil {
			return nil, err
		}
		var data bytes.Buffer
		err = png.Encode(&data, img)
		return data.Bytes(), err
	}
	return s.pack.Read(resource.Other, path)
}

func (s *Session) AssetSize(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, _ := s.asset(path)
	return len(data)
}

func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dst == nil || n <= 0 {
		return 0
	}
	data, err := s.asset(path)
	if err != nil || len(data) > n {
		return 0
	}
	return copy(unsafe.Slice((*byte)(dst), len(data)), data)
}
