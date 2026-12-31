package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/classic"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// Progress is installation-wide. Keep it outside slot snapshots so loading an
// earlier save cannot relock artwork the player has since seen.
type galleryProgress struct {
	Refs   map[int32]bool
	Scenes map[int]bool
	KayokoAvailable bool

	catalog    map[int32][]string
	visibleCG  map[string]bool
	sceneCount int
	dirty      bool
}

func loadGalleryProgress(root string, params *format.Params) galleryProgress {
	var progress galleryProgress
	if progress.Refs == nil {
		progress.Refs = make(map[int32]bool)
	}
	if progress.Scenes == nil {
		progress.Scenes = make(map[int]bool)
	}
	if params.NativeSlots() || earlyProgressFile(params) != "" {
		progress.importNative(root, params)
	}
	progress.sceneCount = len(params.SceneEntries)
	progress.catalog = make(map[int32][]string)
	progress.visibleCG = make(map[string]bool)
	for _, group := range params.CgGroups {
		for i, ref := range group.Items {
			if len(group.Variants[i]) == 0 {
				continue
			}
			progress.catalog[ref] = group.Variants[i]
			if progress.Refs[ref] {
				progress.markNames(group.Variants[i])
			}
		}
	}
	return progress
}

func (p *galleryProgress) importNative(root string, params *format.Params) {
	var cgCount int
	for _, group := range params.CgGroups {
		cgCount += len(group.Items)
	}
	file := "secret.ini"
	if earlyProgressFile(params) == "env.ini" {
		file = "env.ini"
	}
	data, err := readSlotBytes(filepath.Join(root, "Save", file), 2<<20)
	if err != nil {
		return
	}
	var cg, scenes []bool
	if file == "env.ini" {
		images, replay, e := embeddedProgress(data)
		if e != nil {
			core.Logf("%v", e)
			return
		}
		for _, b := range images {
			cg = append(cg, b == 1)
		}
		for _, b := range replay {
			scenes = append(scenes, b == 1)
		}
	} else {
			cg, scenes, err = format.NativeGalleryFlags(data, params.BmpKey, cgCount, len(params.SceneEntries))
		if err != nil {
			core.Logf("kaguya: secret.ini: %v", err)
			return
		}
	}
	var index int
	for _, group := range params.CgGroups {
		for _, ref := range group.Items {
			if cg[index] {
				p.Refs[ref] = true
			}
			index++
		}
	}
	diskOrder := sceneDiskOrder(root, params, len(scenes))
	for labelPos, unlocked := range scenes {
		paramIdx := diskOrder[labelPos]
		if unlocked && paramIdx >= 0 {
			p.Scenes[paramIdx] = true
		}
	}
}

// sceneDiskOrder 返回 secret.ini 第 i 个 scene 字节对应的 params.SceneEntries 下标。
// 原生按 PE 标签表的 label id 顺序序列化；对 11/13/17/19 通过 ReadLinkSceneLabels
// 读取 label 名并与 params 名称匹配，其余版本回退恒等映射。
func sceneDiskOrder(root string, params *format.Params, diskCount int) []int {
	identity := make([]int, diskCount)
	for i := range identity {
		identity[i] = i
	}
	if params == nil || diskCount != len(params.SceneEntries) || len(params.BmpKey) != 960000 && len(params.BmpKey) != 1920000 {
		return identity
	}
	// 候选标签表地址（PE 已核实：11/13/17/19 的 label id 指针表）。通过
	// 与 params.SceneEntries 名称的一一双射自验证挑选匹配项，不依赖变体数猜测。
	for _, addr := range []uint32{0x4d7060, 0x4d9118, 0x4e1930, 0x4eca80} {
		labels := classic.ReadLinkSceneLabels(root, "", addr, diskCount)
		if len(labels) != diskCount {
			continue
		}
		byName := make(map[string]int, len(params.SceneEntries))
		for i, e := range params.SceneEntries {
			byName[strings.ToLower(strings.TrimSpace(e.Name))] = i
		}
		out := make([]int, diskCount)
		seen := make([]bool, diskCount)
		valid := true
		for labelPos, name := range labels {
			idx, ok := byName[strings.ToLower(strings.TrimSpace(name))]
			if !ok || seen[idx] {
				valid = false
				break
			}
			seen[idx] = true
			out[labelPos] = idx
		}
		if valid {
			return out
		}
	}
	return identity
}

func galleryKey(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
}

func (p *galleryProgress) unlockScene(index int) bool {
	if index < 0 || index >= p.sceneCount || p.Scenes[index] {
		return false
	}
	p.Scenes[index] = true
	p.dirty = true
	return true
}

func (p *galleryProgress) markNames(names []string) {
	for _, name := range names {
		if name != "" {
			p.visibleCG[galleryKey(name)] = true
		}
	}
}

func (s *Session) recordVisibleCGs() {
	if s.replaying {
		return
	}
	for _, layer := range s.patterns.visibleLayers() {
		// Different variants can share a base image. The game registers the
		// displayed FileMap reference, so a shared layer cannot unlock all
		// other variants of the same artwork.
		if names := s.progress.catalog[layer.ref]; len(names) != 0 && !s.progress.Refs[layer.ref] {
			s.progress.Refs[layer.ref] = true
			s.progress.markNames(names)
			s.progress.dirty = true
		}
	}
	if s.progress.dirty {
		s.flushProgress()
	}
}

func (s *Session) flushProgress() {
	if err := s.Checkpoint(); err != nil {
		core.Logf("kaguya: gallery progress: %v", err)
	}
}

func (s *Session) Checkpoint() error {
	if err := s.flushReadProgress(); err != nil {
		return err
	}
	if err := s.flushNativeGlobal(); err != nil {
		return err
	}
	if !s.progress.dirty {
		return nil
	}
	early := earlyProgressFile(s.params)
	if early == "" && !s.params.NativeSlots() {
		return nil
	}
	var cg []bool
	for _, group := range s.params.CgGroups {
		for _, ref := range group.Items {
			cg = append(cg, s.progress.Refs[ref])
		}
	}
	scenes := make([]bool, len(s.params.SceneEntries))
	diskOrder := sceneDiskOrder(s.root, s.params, len(scenes))
	for labelPos := range scenes {
		paramIdx := diskOrder[labelPos]
		if paramIdx >= 0 && paramIdx < len(scenes) {
			scenes[labelPos] = s.progress.Scenes[paramIdx]
		}
	}
	if early == "env.ini" {
		if err := s.mergeEmbeddedProgress(cg, scenes); err != nil {
			return err
		}
		s.progress.dirty = false
		return nil
	}
	path := filepath.Join(s.root, "Save", "secret.ini")
	data, err := readSlotBytes(path, 2<<20)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && len(data) == 0 {
		return fmt.Errorf("kaguya: empty secret.ini")
	}
	data, err = format.MergeGalleryFlags(data, s.params.BmpKey, cg, scenes)
	if err != nil {
		return err
	}
	if err := writeSaveAtomically(path, data); err != nil {
		return err
	}
	s.progress.dirty = false
	return nil
}

func (s *Session) CgUnlockedByName(name string) bool {
	return s.progress.visibleCG[galleryKey(name)]
}

func (s *Session) SceneUnlocked(index int) bool {
	return s.progress.Scenes[index]
}

func (s *Session) CgGroups() []core.CgGroup {
	if s.params == nil {
		return nil
	}
	out := make([]core.CgGroup, 0, len(s.params.CgGroups))
	for _, group := range s.params.CgGroups {
		out = append(out, core.CgGroup{Name: group.Name, Variants: group.Variants})
	}
	return out
}

func (s *Session) SelectFrame(name string) (core.Frame, bool) {
	if s.res == nil {
		return core.Frame{}, false
	}
	item := s.res.load(name)
	if item == nil {
		return core.Frame{}, false
	}
	img := item.image
	return core.Frame{Width: img.Width, Height: img.Height, Pixels: img.Pix}, true
}

func (s *Session) ComposeImages(names []string) (core.Frame, bool) {
	if !s.opened {
		return core.Frame{}, false
	}
	dst := gfx.New(s.info.Width, s.info.Height)
	dst.Clear(0xff000000)
	if !s.drawGalleryImages(dst, names) {
		return core.Frame{}, false
	}
	return core.Frame{Width: dst.W, Height: dst.H, Pixels: dst.Pix}, true
}

func (s *Session) drawGalleryImages(dst *gfx.Surface, names []string) bool {
	return s.drawGalleryAt(dst, names, time.Time{})
}

// A thumbnail or exported still samples all layers at tick zero and must
// never schedule a redraw. Live variants start on their first rendered frame.
func (s *Session) drawGalleryAt(dst *gfx.Surface, names []string, now time.Time) bool {
	if !now.IsZero() && s.galleryStarted.IsZero() {
		s.galleryStarted = now
	}
	drawn := false
	for _, name := range names {
		if item := s.res.load(name); item != nil {
			if item.animation != nil && (now.IsZero() || s.camoUI && s.camoSettings.FreezeAnimation) {
				item.animation.VisitFrames(0, func(img *format.Image) {
					drawAsset(dst, img, 0, 0, 0, nil)
				})
			} else {
				s.drawAnimated(dst, item, s.galleryStarted, now, 0, 0, 0, nil)
			}
			drawn = true
		}
	}
	return drawn
}

func (s *Session) SetPreview(frame core.Frame) {
	s.preview = frame
	s.invalidate()
}

