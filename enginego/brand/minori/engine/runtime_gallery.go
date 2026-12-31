package engine

import (
	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/core"
)

// CgGroups 实现 core.GalleryComposer：从 sys 缩略图与 bg 原图整理鉴赏目录，
// 同一主干的差分合成一个变体组。
func (r *Runtime) CgGroups() []core.CgGroup {
	if r.Vfs == nil {
		return nil
	}
	entries := gallery.DiscoverDynamicCgs(r.Vfs.EntryNames("sys"), r.Vfs.EntryNames("bg"))
	out := make([]core.CgGroup, 0, len(entries))
	for _, entry := range entries {
		variants := make([][]string, 0, len(entry.Variants))
		for _, name := range entry.Variants {
			variants = append(variants, []string{name})
		}
		out = append(out, core.CgGroup{Name: entry.Name, Variants: variants})
	}
	return out
}

// ComposeImages 把一组差分按顺序叠在画布上，返回宿主可显示的 RGBA 帧。
func (r *Runtime) ComposeImages(names []string) (core.Frame, bool) {
	if r.Vfs == nil || len(names) == 0 {
		return core.Frame{}, false
	}
	surface := gfx.NewSurface(r.Width, r.Height)
	surface.Clear()
	drawn := false
	for _, name := range names {
		img := r.Vfs.Image(name)
		if img == nil {
			continue
		}
		surface.Blit(img, gfx.Rect{}, 0, 0, nil)
		drawn = true
	}
	if !drawn {
		return core.Frame{}, false
	}
	pixels := make([]byte, len(surface.Pix))
	copy(pixels, surface.Pix)
	return core.Frame{Width: r.Width, Height: r.Height, Pixels: pixels}, true
}

// SelectFrame 返回单张全尺寸 CG。
func (r *Runtime) SelectFrame(name string) (core.Frame, bool) {
	return r.ComposeImages([]string{name})
}

// SetPreview 保存宿主传来的最后一帧；鉴赏界面用它做过渡预览。
func (r *Runtime) SetPreview(frame core.Frame) { r.preview = frame }

// CgUnlockedByName 查询 CG 解锁集。
func (r *Runtime) CgUnlockedByName(name string) bool { return r.Global.Cg.Contains(name) }

// SceneUnlocked 目前没有独立的场景解锁位：能从回想脚本进入即视为解锁。
func (r *Runtime) SceneUnlocked(index int) bool { return true }
