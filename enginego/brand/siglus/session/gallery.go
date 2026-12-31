// SPDX-License-Identifier: MPL-2.0

package session

// 鉴赏目录与槽位预览：CGTABLE 来源、G00 合成、解锁位、存档缩略图。
//
// 数据流与其它品牌一致：core.GalleryComposer 给目录与合成图，
// core.GalleryUnlocker 单独回答解锁状态（来自 cgFlags，与目录是两份数据），
// core.SlotPreviewer 回答存档摘要与缩略图。

import (
	"io/fs"
	"os"
	"path"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

var (
	_ core.GalleryComposer = (*Session)(nil)
	_ core.GalleryUnlocker = (*Session)(nil)
	_ core.SlotPreviewer   = (*Session)(nil)
)

// --- CGTABLE 加载 -----------------------------------------------------------

const galleryCgTableCacheKey = "galleryCgTable"

// cgTableLocked 返回已解析的 CGTABLE（文件缺失/解析失败时为 nil）。
// 优先用表单侧的共享惰性加载（ensureCgTableLoaded，脚本与鉴赏共用一份表）；
// 它只认 Gameexe 的 CGTABLE_FILE，未配置时再走下面的约定名回退并缓存在
// host.forms.extra 里。capi 建目录时会逐项调 CgUnlockedByName，不能逐次
// 重解析 LZSS。调用方必须持有 s.mu。
func (s *Session) cgTableLocked() *format.CgTable {
	if s.host != nil && s.host.forms != nil {
		s.host.ensureCgTableLoaded()
		if s.host.forms.cgTable != nil {
			return s.host.forms.cgTable
		}
		if v, ok := s.host.forms.extra[galleryCgTableCacheKey]; ok {
			if t, ok := v.(*format.CgTable); ok && t != nil {
				return t
			}
		}
	}
	table := s.loadCgTable()
	if table != nil && s.host != nil && s.host.forms != nil {
		if s.host.forms.extra == nil {
			s.host.forms.extra = make(map[string]any)
		}
		s.host.forms.extra[galleryCgTableCacheKey] = table
	}
	return table
}

func (s *Session) loadCgTable() *format.CgTable {
	file := s.findCgTableFile()
	if file == "" {
		return nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	table, err := format.CgTableFromBytes(raw)
	if err != nil {
		core.Logf("siglus: cgtable %s: %v", file, err)
		return nil
	}
	return table
}

// findCgTableFile 按参考实现的 resolve_table_path 找表文件：
// 先看 Gameexe 的 CGTABLE_FILE（相对项目根，缺扩展名时补 .cgm），
// 再退到 dat/ 下同名文件，最后是约定名的 dat/cgtable.cgm。
func (s *Session) findCgTableFile() string {
	var rel string
	if s.gameexe != nil {
		if v, ok := s.gameexe.GetUnquoted("CGTABLE_FILE"); ok {
			rel = strings.TrimSpace(v)
		}
	}
	for _, cand := range cgTableFileCandidates(rel) {
		if found := s.findLooseFile(cand); found != "" {
			return found
		}
	}
	return ""
}

func cgTableFileCandidates(rel string) []string {
	var out []string
	add := func(c string) {
		if c == "" || strings.HasPrefix(c, "/") || strings.Contains(c, ":") ||
			c == ".." || strings.HasPrefix(c, "../") || strings.Contains(c, "/../") {
			return
		}
		for _, p := range out {
			if p == c {
				return
			}
		}
		out = append(out, c)
	}
	if rel == "" {
		add("dat/cgtable.cgm")
		add("cgtable.cgm")
		return out
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	add(norm)
	if path.Ext(norm) == "" {
		add(norm + ".cgm")
	}
	base := path.Base(norm)
	add("dat/" + base)
	if path.Ext(base) == "" {
		add("dat/" + base + ".cgm")
	}
	trimmed := strings.TrimPrefix(norm, "dat/")
	add(trimmed)
	if path.Ext(trimmed) == "" {
		add(trimmed + ".cgm")
	}
	return out
}

func (s *Session) cgTableEntriesLocked() []format.CGEntry {
	table := s.cgTableLocked()
	if table == nil {
		return nil
	}
	return table.Entries
}

// cgFlagUnlockedLocked 查某个 flag_no 是否已被标记看过。
// 看过标记由剧本 CGTABLE 命令写入 cgFlags；负数或越界一律视为未解锁。
func (s *Session) cgFlagUnlockedLocked(flagNo int32) bool {
	if flagNo < 0 || s.host == nil || s.host.forms == nil {
		return false
	}
	flags := s.host.forms.cgFlags
	return int(flagNo) < len(flags) && flags[flagNo] != 0
}

// --- Scenes / CgGroups ------------------------------------------------------

func (s *Session) scenesLocked() []core.Scene {
	entries := s.cgTableEntriesLocked()
	if len(entries) == 0 {
		return nil
	}
	out := make([]core.Scene, 0, len(entries))
	for i := range entries {
		e := &entries[i]
		if e.Name == "" {
			continue
		}
		group := uint32(0)
		if e.Code[0] > 0 {
			group = uint32(e.Code[0])
		}
		out = append(out, core.Scene{
			ID:       uint32(i + 1),
			Name:     e.Name,
			Title:    e.Name,
			Group:    group,
			Index:    uint32(i),
			Images:   []string{e.Name},
			Unlocked: s.cgFlagUnlockedLocked(e.FlagNo),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CgGroups 实现 core.GalleryComposer：按基础名分组（末尾字母变体后缀去掉，
// 如 EV001A/EV001B 归到 EV001），变体是单张图片名列表。
func (s *Session) CgGroups() []core.CgGroup {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cgGroupsLocked()
}

func (s *Session) cgGroupsLocked() []core.CgGroup {
	entries := s.cgTableEntriesLocked()
	if len(entries) == 0 {
		return nil
	}
	groups := make([]core.CgGroup, 0, len(entries))
	index := make(map[string]int)
	for i := range entries {
		e := &entries[i]
		if e.Name == "" {
			continue
		}
		base := cgBaseName(e.Name)
		pos, ok := index[base]
		if !ok {
			pos = len(groups)
			index[base] = pos
			groups = append(groups, core.CgGroup{Name: base})
		}
		groups[pos].Variants = append(groups[pos].Variants, []string{e.Name})
	}
	if len(groups) == 0 {
		return nil
	}
	return groups
}

// cgBaseName 取最后一个数字之前的部分：EV001A → EV001；EV001 → EV001。
// 没有数字或数字不在末尾字母段之前时原样返回，避免把整名剥空。
func cgBaseName(name string) string {
	lastDigit := -1
	for i := 0; i < len(name); i++ {
		if name[i] >= '0' && name[i] <= '9' {
			lastDigit = i
		}
	}
	if lastDigit < 0 || lastDigit == len(name)-1 {
		return name
	}
	for i := lastDigit + 1; i < len(name); i++ {
		c := name[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return name
		}
	}
	return name[:lastDigit+1]
}

// --- 解锁状态 ---------------------------------------------------------------

// CgUnlockedByName 实现 core.GalleryUnlocker：按图片名（容忍路径与 .g00 后缀）。
func (s *Session) CgUnlockedByName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	table := s.cgTableLocked()
	if table == nil {
		return false
	}
	entry, ok := table.FindByName(normalizeCgName(name))
	if !ok {
		return false
	}
	return s.cgFlagUnlockedLocked(entry.FlagNo)
}

// SceneUnlocked 实现 core.GalleryUnlocker：按 Scenes() 的下标（即 CGTABLE 行序）。
func (s *Session) SceneUnlocked(index int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := s.cgTableEntriesLocked()
	if index < 0 || index >= len(entries) {
		return false
	}
	return s.cgFlagUnlockedLocked(entries[index].FlagNo)
}

func normalizeCgName(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if strings.HasSuffix(strings.ToLower(name), ".g00") {
		name = name[:len(name)-len(".g00")]
	}
	return name
}

// --- G00 合成 ---------------------------------------------------------------

// ComposeImages 实现 core.GalleryComposer：解出各 G00（BGRA，与 core.Frame
// 约定一致，capi 负责交换成 RGBA 发往宿主）。单图原样返回不缩放；
// 多图竖排左对齐合成（变体声明里通常一张图，多图只来自宿主直传）。
func (s *Session) ComposeImages(names []string) (core.Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(names) == 0 {
		return core.Frame{}, false
	}
	frames := make([]format.G00Frame, 0, len(names))
	for _, name := range names {
		if frame, ok := s.decodeGalleryImageLocked(name); ok {
			frames = append(frames, frame)
		}
	}
	if len(frames) == 0 {
		return core.Frame{}, false
	}
	if len(frames) == 1 {
		f := frames[0]
		return core.Frame{Width: f.Width, Height: f.Height, Pixels: append([]byte(nil), f.Pixels...)}, true
	}
	width, height := 0, 0
	for i := range frames {
		width = max(width, frames[i].Width)
		height += frames[i].Height
	}
	if width <= 0 || height <= 0 || int64(width)*int64(height)*4 > 128<<20 {
		return core.Frame{}, false
	}
	pixels := make([]byte, width*height*4)
	y0 := 0
	for i := range frames {
		f := &frames[i]
		rowBytes := f.Width * 4
		for y := 0; y < f.Height; y++ {
			src := f.Pixels[y*rowBytes : (y+1)*rowBytes]
			dstOff := ((y0 + y) * width) * 4
			copy(pixels[dstOff:dstOff+rowBytes], src)
		}
		y0 += f.Height
	}
	return core.Frame{Width: width, Height: height, Pixels: pixels}, true
}

// SelectFrame 实现 core.GalleryComposer：单张全尺寸图。
// 不在自己加锁，直接走 ComposeImages，避免同锁重入。
func (s *Session) SelectFrame(name string) (core.Frame, bool) {
	return s.ComposeImages([]string{name})
}

// SetPreview 实现 core.GalleryComposer：保存宿主传来的预览帧（最后一帧）。
func (s *Session) SetPreview(f core.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.preview = f
	s.previewSet = f.Width > 0 && f.Height > 0 && len(f.Pixels) > 0
}

func (s *Session) decodeGalleryImageLocked(name string) (format.G00Frame, bool) {
	file := s.galleryImageFile(name)
	if file == "" {
		return format.G00Frame{}, false
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return format.G00Frame{}, false
	}
	g00, err := format.G00Parse(raw)
	if err != nil {
		return format.G00Frame{}, false
	}
	frame, err := g00.DecodeFrame(0)
	if err != nil {
		return format.G00Frame{}, false
	}
	if frame.Width <= 0 || frame.Height <= 0 || len(frame.Pixels) < frame.Width*frame.Height*4 {
		return format.G00Frame{}, false
	}
	return frame, true
}

// galleryImageFile 在项目根与 append 目录里找 G00：显式相对路径优先，
// 否则依次试 g00/、bg/（与 stage 的图床解析顺序一致）。调用方持有 s.mu。
func (s *Session) galleryImageFile(name string) string {
	rel := path.Clean(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if rel == "." || rel == "" || strings.Contains(rel, ":") || !fs.ValidPath(rel) {
		return ""
	}
	candidates := []string{rel}
	if path.Ext(rel) == "" {
		candidates = append(candidates, rel+".g00")
	}
	if s.root != "" {
		for _, cand := range candidates {
			if found := resource.CaseFile(s.root, cand); found != "" {
				return found
			}
		}
	}
	roots := s.assetRoots
	if len(roots) == 0 && s.root != "" {
		roots = []string{s.root}
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		for _, dir := range []string{"g00", "bg"} {
			for _, cand := range candidates {
				if found := resource.CaseFile(root, path.Join(dir, cand)); found != "" {
					return found
				}
			}
		}
	}
	return ""
}

// --- 槽位预览 ---------------------------------------------------------------

// PreviewSlot 实现 core.SlotPreviewer：摘要与缩略图来自槽位文件本身。
// 原版槽位的摘要来自 .sav 文件头，缩略图来自同号 .png/.bmp。
func (s *Session) PreviewSlot(slot uint32) (core.SlotPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.slotInRange(slot) || s.root == "" {
		return core.SlotPreview{}, false
	}
	f, ok := s.slotMetadata(slot)
	if !ok {
		return core.SlotPreview{}, false
	}
	summary := f.Text
	if summary == "" {
		summary = f.Title
	}
	preview := core.SlotPreview{
		SavedAt: f.SavedAt,
		Summary: summary,
		Speaker: f.Speaker,
		Text:    f.Text,
	}
	if f.ThumbWidth > 0 && f.ThumbHeight > 0 && len(f.ThumbPixelsRGBA) >= f.ThumbWidth*f.ThumbHeight*4 {
		pixels := make([]byte, f.ThumbWidth*f.ThumbHeight*4)
		copy(pixels, f.ThumbPixelsRGBA)
		// 文件里存 RGBA，core.Frame 约定 BGRA（capi 会再交换给宿主），换回。
		for i := 0; i+3 < len(pixels); i += 4 {
			pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
		}
		preview.Thumb = core.Frame{Width: f.ThumbWidth, Height: f.ThumbHeight, Pixels: pixels}
	} else if img := s.previewTwinThumb(slot); img != nil {
		// 无内嵌像素（老 .kzs 或只有原版孪生）：解孪生 .png/.bmp。
		pixels := append([]byte(nil), img.rgba...)
		for i := 0; i+3 < len(pixels); i += 4 {
			pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
		}
		preview.Thumb = core.Frame{Width: img.w, Height: img.h, Pixels: pixels}
	}
	return preview, true
}

// previewTwinThumb 依次尝试槽位号对应的孪生缩略图（.png 先于 .bmp）。
func (s *Session) previewTwinThumb(slot uint32) *capturedImage {
	for _, ext := range []string{"png", "bmp"} {
		p := s.twinPath(int32(slot), ext)
		if img, err := decodeImageFile(p); err == nil && img != nil {
			return img
		}
	}
	return nil
}
