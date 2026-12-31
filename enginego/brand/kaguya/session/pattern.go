package session

import (
	"container/list"
	"path"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/brand/kaguya/vm"
)

// layerPos 是 opcode 6 flags=8 的位置覆盖。
type layerPos struct{ x, y int32 }

// patternSlot 是一个被脚本激活的 Pattern 实例。
//
// 原版把每个 `update` 指令作用的 Pattern 当成独立对象：同一个 Pattern
// 可以反复显示/隐藏、被换成别的表情图、单独挪动某个图层。这里保留这些
// 可变字段，渲染时再和 params 的静态图层表合并。
type patternSlot struct {
	entry       int32
	visible     bool
	started     time.Time
	override    int32 // opcode 6 flags=4：替换第一层的 resource_ref
	hasOverride bool
	positions   map[int]layerPos // keyed by the script layer number
}

// patternStack 是当前脚本里所有 Pattern 实例的状态。
type patternStack struct {
	slots   map[int32]*patternSlot
	order   []int32
	entries []format.LayerPattern
	active  int32
	layers  []drawLayer
	valid   bool
	epoch   uint64
}

func newPatternStack() *patternStack {
	return &patternStack{slots: make(map[int32]*patternSlot), active: -1}
}

// reset 在换脚本时清空：Pattern 表是脚本局部的（[LAYER] 跟随脚本加载）。
func (p *patternStack) reset(entries []format.LayerPattern) {
	p.slots = make(map[int32]*patternSlot)
	p.order = p.order[:0]
	p.entries = entries
	p.active = -1
	p.layers = p.layers[:0]
	p.valid = false
	p.epoch++
}

// Each [LAYER] record describes the entire scene in v5.8, including
// background layer 0. An omitted layer must disappear on activation.
func (p *patternStack) selectEntry(entry int32) bool {
	if entry < 0 || int(entry) >= len(p.entries) || p.active == entry {
		return false
	}
	// 即使 VM 在两次绘制之间切换了多个布置，也要保留每次切换的
	// 图层连续性。否则离场后又出现的同一资源会继承上一条轨道。
	p.visibleLayers()
	if previous := p.slots[p.active]; previous != nil {
		previous.visible = false
	}
	slot := p.slot(entry)
	slot.visible = true
	// 零起点表示轨道尚未首次可见提交；Compose 在首个非捕获帧统一锚定，
	// 避免把起播前的解码/读档耗时计入相位。未换图层的连续时钟由 visibleLayers 保留。
	slot.started = time.Time{}
	p.active = entry
	p.valid = false
	p.epoch++
	return true
}

func (p *patternStack) slot(entry int32) *patternSlot {
	if slot := p.slots[entry]; slot != nil {
		return slot
	}
	slot := &patternSlot{entry: entry}
	p.slots[entry] = slot
	p.order = append(p.order, entry)
	return slot
}

func (p *patternStack) apply(cmd vm.LayerCmd) {
	entry := cmd.PatternEntry
	if entry < 0 || int(entry) >= len(p.entries) {
		return
	}
	switch cmd.Flags {
	case 0, 1, 4:
		p.selectEntry(entry)
	case 8:
		if len(cmd.Payload) == 0 {
			return
		}
		p.selectEntry(entry)
		slot := p.slot(entry)
		if slot.positions == nil {
			slot.positions = make(map[int]layerPos)
		}
		count := min(int(cmd.Payload[0]), (len(cmd.Payload)-1)/5)
		for i := range count {
			pos := 1+5*i
			layer := int(cmd.Payload[pos])
			x := int16(uint16(cmd.Payload[pos+1]) | uint16(cmd.Payload[pos+2])<<8)
			y := int16(uint16(cmd.Payload[pos+3]) | uint16(cmd.Payload[pos+4])<<8)
			slot.positions[layer] = layerPos{int32(x), int32(y)}
		}
		p.valid = false
		p.epoch++
	}
}

// patternSave 是 Pattern 状态的可序列化形式（存档用）。
type patternSave struct {
	Entry       int32
	Visible     bool
	Override    int32
	HasOverride bool
	Positions   []layerPosSave
}

type layerPosSave struct {
	Index int
	X, Y  int32
}

// snapshot 导出当前 Pattern 状态；按激活顺序保存，读档后叠放次序不变。
func (p *patternStack) snapshot() []patternSave {
	if len(p.order) == 0 {
		return nil
	}
	out := make([]patternSave, 0, len(p.order))
	for _, key := range p.order {
		slot := p.slots[key]
		if slot == nil {
			continue
		}
		saved := patternSave{
			Entry:       slot.entry,
			Visible:     slot.visible,
			Override:    slot.override,
			HasOverride: slot.hasOverride,
		}
		for index, pos := range slot.positions {
			saved.Positions = append(saved.Positions, layerPosSave{Index: index, X: pos.x, Y: pos.y})
		}
		out = append(out, saved)
	}
	return out
}

// restore 在读档后恢复 Pattern 状态。entries 必须已经由当前脚本重置。
func (p *patternStack) restore(saved []patternSave) {
	p.slots = make(map[int32]*patternSlot)
	p.order = p.order[:0]
	p.active = -1
	p.layers = p.layers[:0]
	p.valid = false
	p.epoch++
	for _, item := range saved {
		slot := &patternSlot{
			entry:       item.Entry,
			visible:     item.Visible,
			started:     time.Time{},
			override:    item.Override,
			hasOverride: item.HasOverride,
			positions:   make(map[int]layerPos),
		}
		for _, pos := range item.Positions {
			slot.positions[pos.Index] = layerPos{pos.X, pos.Y}
		}
		if item.Visible {
			if previous := p.slots[p.active]; previous != nil {
				previous.visible = false
			}
			p.active = item.Entry
		}
		p.slots[slot.entry] = slot
		p.order = append(p.order, slot.entry)
	}
}

type drawLayer struct {
	ref     int32
	x, y    int
	filter  int8
	params  []int32
	started time.Time
	number uint8
	generation uint64
}

// visibleLayers resolves the active Pattern stack only when a script changes
// it. Animation ticks reuse the same ordered layers and their start times.
func (p *patternStack) visibleLayers() []drawLayer {
	if p.valid {
		return p.layers
	}
	var layers [256]drawLayer
	var present [256]bool
	if slot := p.slots[p.active]; slot != nil && slot.entry >= 0 && int(slot.entry) < len(p.entries) {
		for i, layer := range p.entries[slot.entry].Layers {
			ref := layer.ResourceRef
			if i == 0 && slot.hasOverride {
				ref = slot.override
			}
			x, y := int(layer.X), int(layer.Y)
			if pos, ok := slot.positions[int(layer.Layer)]; ok {
				x, y = int(pos.x), int(pos.y)
			}
			start := slot.started
			generation := p.epoch
			for _, old := range p.layers {
				if old.number == layer.Layer && old.ref == ref {
					start = old.started
					generation = old.generation
					break
				}
			}
			layers[layer.Layer] = drawLayer{ref, x, y, layer.Filter, layer.FilterParams, start, layer.Layer, generation}
			present[layer.Layer] = true
		}
	}
	p.layers = p.layers[:0]
	for i, layer := range layers {
		if present[i] {
			p.layers = append(p.layers, layer)
		}
	}
	p.valid = true
	return p.layers
}

// resourceLoader 负责把 params 的资源名解析成可绘制的 Surface。
//
// 缓存按名字保存解码结果：一个表情图在同一场景里会被反复引用（每句
// 台词都刷新一次 Pattern），重复解码 1.9MB 的 AP-2 会直接卡顿。
type resourceLoader struct {
	vfs   *format.VFS
	files []string  // Pattern.Files：文件号 -> 资源名
	index [][]int32 // Pattern.FileMap：ref -> 文件号列表
	aliases map[string][]string
	groups  map[string][]string
	positions map[string]format.PatternFileList
	cache map[string]*list.Element
	recent list.List
	bytes int
	// failed 记录解析不了的名字，避免每帧重复尝试与日志刷屏。
	failed map[string]bool
}

func newResourceLoader(vfs *format.VFS, files []string, index [][]int32) *resourceLoader {
	r := &resourceLoader{
		vfs:     vfs,
		files:   files,
		index:   index,
		aliases: make(map[string][]string),
		cache:   make(map[string]*list.Element),
		failed:  make(map[string]bool),
	}
	for _, name := range files {
		if _, inner, qualified := strings.Cut(name, ":"); qualified {
			key := strings.ToLower(path.Base(strings.ReplaceAll(inner, "\\", "/")))
			r.aliases[key] = append(r.aliases[key], name)
		}
	}
	return r
}

// readAsset 读取一个资源名对应的原始字节。
//
// 名字形如 "sp00:\日野心菜私服小.alp"：冒号前是封包基名（补 .arc），
// 后面是包内路径。没有前缀的名字先按原样查找（UI 资源常直接放在根目录）。
func (r *resourceLoader) readAsset(name string) ([]byte, bool) {
	if r == nil || r.vfs == nil || name == "" {
		return nil, false
	}
	if archive, inner, qualified := strings.Cut(name, ":"); qualified {
		return r.readQualified(archive, inner)
	}
	if data, err := r.vfs.Read(name); err == nil {
		return data, true
	}
	key := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
	for _, candidate := range r.aliases[key] {
		archive, inner, _ := strings.Cut(candidate, ":")
		if data, ok := r.readQualified(archive, inner); ok {
			return data, true
		}
	}
	return nil, false
}

func (r *resourceLoader) readQualified(archive, inner string) ([]byte, bool) {
	if !strings.HasSuffix(strings.ToLower(archive), ".arc") {
		archive += ".arc"
	}
	data, err := r.vfs.ReadFrom(archive, strings.TrimLeft(inner, "\\/"))
	return data, err == nil
}

// cachedImage keeps only one copy of decoded pixels. Static and animated
// resources share the same cache budget because a single animation can hold
// as many pixels as several full-screen backgrounds.
type cachedImage struct {
	name string
	image *format.Image
	animation *format.ANM
	timings   map[string]*cachedImage
	bytes int
	opaque bool
}

const imageCacheBytes = 96 << 20

func (r *resourceLoader) bindPatternGroups(lists []format.PatternFileList) {
	r.groups = make(map[string][]string)
	r.positions = make(map[string]format.PatternFileList)
	for _, list := range lists {
		if list.Type == 1 && list.Name != "" && len(list.Files) > 0 {
			r.groups[list.Name] = list.Files
		} else if list.Type == 2 && list.Name != "" && list.ExcName != "" {
			r.positions[list.Name] = list
		}
	}
}

// Keep logical names in PatternFileMap for saves and unlocks. Resolve them
// only at the image boundary, shared by story, thumbnails and gallery.
func (r *resourceLoader) load(name string) *cachedImage {
	files := r.groups[name]
	if len(files) == 0 {
		if alias, ok := r.positions[name]; ok {
			src := r.loadFile(alias.ExcName)
			if src == nil || src.animation != nil {
				return src
			}
			// ExcPosition shares pixels with its source. An offset belongs
			// only to this placement, never to the cached original.
			img := *src.image
			img.OffsetX, img.OffsetY = int(alias.ExcX), int(alias.ExcY)
			return &cachedImage{name: name, image: &img, opaque: src.opaque}
		}
		return r.loadFile(name)
	}
	if len(files) == 2 && !strings.Contains(files[1], ":") {
		// Resolve the pair on first use, before testing its physical suffix.
		// Never modify PatternFileList.Files: saves use the logical names.
		if plate := r.vfs.ResolveLINKImage(files[1]); plate != files[1] {
			files = []string{r.vfs.ResolveLINKImage(files[0]), plate}
			r.groups[name] = files
		}
	}
	if len(files) == 2 && strings.HasSuffix(strings.ToLower(files[1]), ".plt") {
		plate := r.loadFile(files[1])
		if plate == nil || plate.animation == nil {
			return r.loadFile(files[0])
		}
		// Cache each timing on its plate. Evicting the plate also releases
		// its timelines and charges the decoded pixels to the LRU only once.
		if item := plate.timings[files[0]]; item != nil {
			return item
		}
		if plate.timings == nil {
			plate.timings = make(map[string]*cachedImage)
		}
		item := &cachedImage{name: name, image: plate.image, animation: plate.animation}
		if data, ok := r.readAsset(files[0]); ok {
			if anim, err := format.BindAN20(data, plate.animation); err == nil {
				item.animation = anim
			}
		}
		plate.timings[files[0]] = item
		return item
	}
	// The other observed groups have one physical BMP, ALP or ANM.
	// Go directly to the cache even if a group and member share a name.
	return r.loadFile(files[0])
}

func (r *resourceLoader) loadFile(name string) *cachedImage {
	if entry := r.cache[name]; entry != nil {
		r.recent.MoveToFront(entry)
		return entry.Value.(*cachedImage)
	}
	if r.failed[name] {
		return nil
	}
	data, ok := r.readAsset(r.vfs.ResolveLINKImage(name))
	if !ok {
		r.failed[name] = true
		return nil
	}
	item := &cachedImage{name: name}
	var err error
	if format.IsANM(data) {
		item.animation, err = format.DecodeANM(data)
		if err == nil {
			for _, frame := range item.animation.Frames {
				item.bytes += len(frame.Pix)
			}
			item.image = item.animation.Frames[0]
		}
	} else {
		if strings.HasPrefix(name, "vrm:") {
			item.image, err = format.DecodeVRMImage(data)
		} else {
			item.image, err = format.DecodeImage(data)
		}
		if err == nil {
			item.bytes = len(item.image.Pix)
			item.opaque = true
			for i := 3; i < item.bytes; i += 4 {
				if item.image.Pix[i] != 255 {
					item.opaque = false
					break
				}
			}
		}
	}
	if err != nil {
		r.failed[name] = true
		return nil
	}
	for r.bytes+item.bytes > imageCacheBytes && r.recent.Len() != 0 {
		entry := r.recent.Back()
		old := entry.Value.(*cachedImage)
		r.recent.Remove(entry)
		delete(r.cache, old.name)
		r.bytes -= old.bytes
	}
	r.cache[name] = r.recent.PushFront(item)
	r.bytes += item.bytes
	return item
}

// applyFilter 实现 [LAYER] 项里的滤镜。
//
// 滤镜号与 Graphics.dll 的导出分派（Chihana 对 v5.8 sub_4339A0 的记录）对齐：
// 1=单色、3=模糊/高斯模糊、4=加/减色、7=马赛克、8=乘色、11=翻转。没有参数的项按
// 无滤镜处理；所有操作都在副本上做，缓存里的原图不能被改。
func applyFilter(src *gfx.Surface, filter int8, params []int32) *gfx.Surface {
	if src == nil || filter <= 0 {
		return src
	}
	param := func(i int) int {
		if i < len(params) {
			return int(params[i])
		}
		return 0
	}
	switch filter {
	case 1: // SurfaceFilter，白色为灰阶，暖色为回忆场景的单色调。
		if len(params) != 3 {
			return src
		}
		out := src.Clone()
		out.Monochrome(byte(params[0]), byte(params[1]), byte(params[2]))
		return out
	case 3: // SurfaceBlur / SurfaceGaussBlur
		radius := param(0)
		if radius <= 0 {
			return src
		}
		out := src.Clone()
		out.GaussBlur(radius)
		return out
	case 4: // SurfaceAddColor / SurfaceSubColor：参数带符号
		out := src.Clone()
		r, g, b := param(0), param(1), param(2)
		if r < 0 || g < 0 || b < 0 {
			out.AddColor(-abs(r), -abs(g), -abs(b))
		} else {
			out.AddColor(r, g, b)
		}
		return out
	case 7: // SurfaceMosaic
		block := param(0)
		if block <= 1 {
			return src
		}
		out := src.Clone()
		out.Mosaic(block)
		return out
	case 8: // SurfaceMulColor
		out := src.Clone()
		out.MulColor(param(0), param(1), param(2))
		return out
	case 11: // SurfaceFlip
		out := src.Clone()
		if param(0)&1 != 0 {
			out.FlipX()
		}
		if param(0)&2 != 0 {
			out.FlipY()
		}
		return out
	}
	return src
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// refFiles returns FileMap entries in their original compositing order.
func (r *resourceLoader) refFiles(ref int32) []int32 {
	if ref < 0 || int(ref) >= len(r.index) {
		return nil
	}
	return r.index[ref]
}

func (r *resourceLoader) fileName(index int32) string {
	if index <= 0 || int(index) >= len(r.files) {
		return ""
	}
	return r.files[index]
}

func drawAsset(dst *gfx.Surface, img *format.Image, x, y int, filter int8, params []int32) {
	if img == nil {
		return
	}
	surface := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
	dst.Blend(applyFilter(&surface, filter, params), x+img.OffsetX, y+img.OffsetY, 256)
}
