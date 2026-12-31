package session

// 存档缩略图：引擎的快照是逻辑状态，不含像素；宿主槽位面板仍需要一张
// 预览图。这里在 Save 的时刻从当前合成表面采样，缩放后放在缓存目录
// （不污染游戏自己的 sav 目录），PreviewSlot 再读回来。

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"time"

	"kizuna/enginego/brand/systemnnn/render"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

const (
	thumbnailMaxWidth  = 182
	thumbnailMaxHeight = 102
	thumbnailLimit     = 512
	thumbnailMagic     = "KZTH"
)

// writeSlotThumbnail 在存档时冻结当前画面。
// 必须在持有 s.mu 时调用；采样失败只是没有预览，不影响存档本身。
func (s *Session) writeSlotThumbnail(slot uint32, surface *render.Surface) {
	if surface == nil || surface.Width <= 0 || surface.Height <= 0 {
		return
	}
	f := s.uiFields("dataFile")
	w := textlayout.Clamp(textlayout.Number(f, "picSizeX", thumbnailMaxWidth), 1, thumbnailLimit)
	h := textlayout.Clamp(textlayout.Number(f, "picSizeY", thumbnailMaxHeight), 1, thumbnailLimit)
	frame := scaleSurface(surface, w, h)
	if frame.Width <= 0 || frame.Height <= 0 {
		return
	}
	if s.cacheDir != "" {
		_ = writeThumbnail(filepath.Join(s.cacheDir, "slots"), slot, frame)
	}
}

// PreviewSlot 实现 core.SlotPreviewer：标题/时间取自槽位本身，
// 像素来自缓存目录里的缩略图。
func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return core.SlotPreview{}, false
	}
	preview := core.SlotPreview{}
	native := false
	for _, info := range s.engine.Slots() {
		if info.Index != slot || !info.Exists || info.Corrupt {
			continue
		}
		if info.SavedAt > 0 {
			preview.SavedAt = time.Unix(info.SavedAt, 0).Format("2006-01-02 15:04")
		}
		preview.Summary = info.Summary
		native = true
		break
	}
	if !native {
		return s.pcSlotPreview(slot)
	}
	if s.cacheDir == "" {
		return core.SlotPreview{}, false
	}
	frame, ok := readThumbnail(filepath.Join(s.cacheDir, "slots"), slot)
	if !ok {
		return core.SlotPreview{}, false
	}
	preview.Thumb = frame
	return preview, true
}

// scaleSurface 用最近邻把 RGB 表面缩到不超过 maxW×maxH，输出 RGBA。
// 缩略图不需要高质量重采样：最近邻没有中间分配，也不会模糊文字边缘。
func scaleSurface(surface *render.Surface, maxW, maxH int) core.Frame {
	sw, sh := surface.Width, surface.Height
	if sw <= 0 || sh <= 0 || len(surface.RGB) < sw*sh*3 {
		return core.Frame{}
	}
	w, h := maxW, maxH
	if sw*maxH > sh*maxW {
		h = max(1, sh*maxW/sw)
	} else {
		w = max(1, sw*maxH/sh)
	}
	w, h = min(w, sw), min(h, sh)
	pixels := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		srcY := y * sh / h
		for x := 0; x < w; x++ {
			srcX := x * sw / w
			src := (srcY*sw + srcX) * 3
			dst := (y*w + x) * 4
			pixels[dst] = surface.RGB[src]
			pixels[dst+1] = surface.RGB[src+1]
			pixels[dst+2] = surface.RGB[src+2]
			pixels[dst+3] = 0xFF
		}
	}
	return core.Frame{Width: w, Height: h, Pixels: pixels}
}

// writeThumbnail 原子写：魔数 + 宽高 + RGBA。
func writeThumbnail(dir string, slot uint32, frame core.Frame) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	header := make([]byte, 12)
	copy(header, thumbnailMagic)
	binary.LittleEndian.PutUint32(header[4:], uint32(frame.Width))
	binary.LittleEndian.PutUint32(header[8:], uint32(frame.Height))
	payload := append(header, frame.Pixels...)
	path := filepath.Join(dir, slotName(slot)+".thumb")
	temp, err := os.CreateTemp(dir, ".thumb-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	if _, err := temp.Write(payload); err != nil {
		temp.Close()
		os.Remove(name)
		return err
	}
	if err := temp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

func readThumbnail(dir string, slot uint32) (core.Frame, bool) {
	data, err := os.ReadFile(filepath.Join(dir, slotName(slot)+".thumb"))
	if err != nil || len(data) < 12 || string(data[:4]) != thumbnailMagic {
		return core.Frame{}, false
	}
	width := int(binary.LittleEndian.Uint32(data[4:]))
	height := int(binary.LittleEndian.Uint32(data[8:]))
	if width <= 0 || height <= 0 || width > thumbnailLimit || height > thumbnailLimit ||
		len(data)-12 != width*height*4 {
		return core.Frame{}, false
	}
	pixels := make([]byte, width*height*4)
	copy(pixels, data[12:])
	return core.Frame{Width: width, Height: height, Pixels: pixels}, true
}

func slotName(slot uint32) string {
	var buf [10]byte
	pos := len(buf)
	if slot == 0 {
		return "0"
	}
	for value := slot; value > 0; value /= 10 {
		pos--
		buf[pos] = byte('0' + value%10)
	}
	return string(buf[pos:])
}
