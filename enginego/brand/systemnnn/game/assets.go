package game

// GameAssets 是 SystemNNN 的资源目录：spt 配置、GTB/GPK 图像归档、散盘 DWQ。
// 移植自 platform/scene/src/game_assets.cpp，保持查找优先级与缓存语义。
//
// 设计要点：
//   - 归档索引只在打开时建立一次，成员内容按需读取；
//   - 解码后的纹理走字节上限的 LRU，避免大立绘把内存吃满；
//   - 所有路径键都是 CP932 原始字节的折叠形式，不做 UTF-8 猜测。

import (
	"container/list"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/archive"
	"kizuna/enginego/brand/systemnnn/asset/dwq"
	"kizuna/enginego/brand/systemnnn/asset/image"
	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

const (
	packID     = "@pack/"
	rootPackID = "@root-pack/"
	looseID    = "@loose/"
	dwqDir     = "dwq/"
	// maxAssetIDBytes 与 render.Texture 的资产键上限一致（参考 1024）。
	maxAssetIDBytes = 1024
)

// assetGroups 是原版认作图像资源目录的顶层目录名。
var assetGroups = []string{"bg", "ev", "sc", "sm", "sys", "ta"}

// AssetStats 是资源层诊断计数。
type AssetStats struct {
	Hits        uint64
	Decodes     uint64
	Evictions   uint64
	CachedBytes uint64
	PackedReads uint64
	LooseReads  uint64
}

// pack 是一对 GTB 索引与 GPK 数据。
type pack struct {
	stem   string
	group  string
	level  int
	inDWQ  bool
	pcPack bool
	file   string
	index  archive.Index
	// names 是"折叠后的基名 -> GTB 原始成员名"。
	names map[string]string
}

// graphic 是 findGraphic 的解析结果：指向归档成员或散盘文件。
type graphic struct {
	file     string
	pack     *pack
	member   string
	identity string
	name     string
}

type cachedTexture struct {
	identity string
	texture  *render.Texture
}

// Assets 是游戏资源目录。
type Assets struct {
	root    string
	encode  resource.FilenameEncoder
	scripts map[string]string
	packs   []pack
	loose   map[string]string
	// bareLoose 允许旧存档只给基名；dwq 根优先。
	bareLoose map[string]string
	limit     int
	stats     AssetStats
	recent    *list.List
	cache     map[string]*list.Element
	// identities 记录纹理指针的稳定资源键，供 PC 存档导出校验同源。
	identities map[*render.Texture]string
}

// NewAssets 扫描游戏目录并建立资源索引。cacheLimit 是解码纹理的字节上限。
func NewAssets(root string, cacheLimit int, encode resource.FilenameEncoder) (*Assets, error) {
	a := &Assets{
		root:       root,
		encode:     encode,
		scripts:    make(map[string]string),
		loose:      make(map[string]string),
		bareLoose:  make(map[string]string),
		limit:      cacheLimit,
		recent:     list.New(),
		cache:      make(map[string]*list.Element),
		identities: make(map[*render.Texture]string),
	}
	scripts := resource.FindDirectory(root, "spt", encode)
	if scripts == "" {
		return nil, errors.New("缺少 spt 目录")
	}
	entries, err := os.ReadDir(scripts)
	if err != nil {
		return nil, fmt.Errorf("读取 spt 目录: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if key, ok := resource.FilenameKey(entry.Name(), encode); ok {
			a.scripts[key] = filepath.Join(scripts, entry.Name())
		}
	}

	dir := resource.FindDirectory(root, "dwq", nil)
	type packPair struct {
		inDWQ bool
		stem  string
	}
	tables := make(map[packPair]string)
	data := make(map[packPair]string)
	var looseFiles []string
	indexFile := func(path string) {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		ext := strings.ToLower(filepath.Ext(path))
		parent := filepath.Dir(path)
		switch ext {
		case ".dwq":
			looseFiles = append(looseFiles, path)
		case ".gtb", ".gpk":
			if parent != dir && parent != root {
				return
			}
			key, ok := resource.FilenameKey(coreStem(path), encode)
			if !ok {
				return
			}
			pair := packPair{parent == dir, key}
			if ext == ".gtb" {
				tables[pair] = path
			} else {
				data[pair] = path
			}
		}
	}
	rootEntries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("读取游戏根目录: %w", err)
	}
	for _, entry := range rootEntries {
		path := filepath.Join(root, entry.Name())
		indexFile(path)
		if !entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if !containsString(assetGroups, name) {
			continue
		}
		_ = filepath.WalkDir(path, func(child string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // 权限错误跳过，和原版 skip_permission_denied 一致。
			}
			if !d.IsDir() {
				indexFile(child)
			}
			return nil
		})
	}
	if dir != "" {
		_ = filepath.WalkDir(dir, func(child string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() {
				indexFile(child)
			}
			return nil
		})
	}
	sort.Strings(looseFiles)
	for _, file := range looseFiles {
		relative, err := filepath.Rel(root, file)
		if err != nil {
			continue
		}
		relative = strings.TrimSuffix(relative, filepath.Ext(relative))
		key, ok := resource.RelativeKey(relative, encode)
		if !ok || len(key)+len(looseID) > maxAssetIDBytes {
			continue
		}
		a.loose[key] = file
		base := pathBase(key)
		if filepath.Dir(file) == dir {
			a.bareLoose[base] = key
		} else if _, exists := a.bareLoose[base]; !exists {
			a.bareLoose[base] = key
		}
	}

	levels := configuredPackLevels(root)
	var pairs []packPair
	for pair := range tables {
		if _, ok := data[pair]; ok {
			pairs = append(pairs, pair)
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].inDWQ != pairs[j].inDWQ {
			return !pairs[i].inDWQ
		}
		return pairs[i].stem < pairs[j].stem
	})
	for _, pair := range pairs {
		p := pack{
			inDWQ: pair.inDWQ,
			stem:  pair.stem,
			level: -1,
			names: make(map[string]string),
		}
		for _, group := range assetGroups {
			if !strings.HasPrefix(p.stem, group) {
				continue
			}
			suffix := p.stem[len(group):]
			if level, ok := fullUint(suffix); ok {
				p.level = int(level)
				p.pcPack = p.inDWQ
			}
			if p.level >= 0 || suffix == "" {
				p.group = group
			}
			break
		}
		if p.level >= 0 && p.level >= levels {
			continue
		}
		index := archive.LoadIndex(tables[pair], data[pair])
		if !index.Status.OK() {
			return nil, fmt.Errorf("%s.gtb: %s", p.stem, index.Status.Detail)
		}
		p.file = data[pair]
		p.index = index.Index
		for _, entry := range p.index.Entries() {
			base := pathBase(withoutExtension(pictureKey(entry.Name)))
			// PC 先折叠请求的基名，再与 GTB 原始名比较；dwq 内归档要求完全相等。
			if base != "" && (!p.pcPack || base == entry.Name) {
				p.names[base] = entry.Name
			}
		}
		a.packs = append(a.packs, p)
	}
	sort.SliceStable(a.packs, func(i, j int) bool {
		x, y := a.packs[i], a.packs[j]
		if x.group != y.group {
			return x.group < y.group
		}
		if x.level != y.level {
			return x.level > y.level
		}
		if x.inDWQ != y.inDWQ {
			return !x.inDWQ
		}
		return x.stem < y.stem
	})
	return a, nil
}

// Root 返回资源根目录。
func (a *Assets) Root() string { return a.root }

// Stats 返回只读诊断计数。
func (a *Assets) Stats() AssetStats { return a.stats }

// Config 解析 spt 下的配置文件；.xtx 缺失时回退同名 .fxf（0xFF 异或格式）。
func (a *Assets) Config(name string) string {
	if !resource.ValidComponent(name) {
		return ""
	}
	key := resource.FoldCP932(name)
	path, ok := a.scripts[key]
	if !ok && len(key) >= 4 && strings.EqualFold(key[len(key)-4:], ".xtx") {
		path, ok = a.scripts[key[:len(key)-4]+".fxf"]
	}
	if !ok {
		return ""
	}
	return path
}

// Script 读取 spt 目录下的脚本。relative 可以带 "spt/" 前缀。
func (a *Assets) Script(relative string) script.ReadResult {
	const prefix = "spt/"
	key := resource.NormalizeCP932Path(relative)
	if strings.HasPrefix(key, prefix) {
		key = key[len(prefix):]
	}
	path := a.Config(key)
	if path == "" {
		return script.ReadResult{
			Status: script.Status{Code: script.ErrorNotFound, Word: script.NoWord,
				Detail: "缺少游戏脚本: " + relative},
		}
	}
	return script.ReadScriptFile(path)
}

// HasImage 报告资源是否存在（不解码）。
func (a *Assets) HasImage(name string) bool {
	return a.findGraphic(name, false).file != ""
}

func (a *Assets) findGraphic(name string, pcOnly bool) graphic {
	key := pictureKey(name)
	if key == "" {
		return graphic{}
	}
	packed := func(p *pack, base string) graphic {
		member, ok := p.names[base]
		if !ok {
			return graphic{}
		}
		prefix := rootPackID
		if p.inDWQ {
			prefix = packID
		}
		return graphic{
			file:     p.file,
			pack:     p,
			member:   member,
			identity: prefix + p.stem + "/" + base,
			name:     packReference(p.group, base),
		}
	}
	loose := func(path string) graphic {
		file, ok := a.loose[path]
		if !ok {
			return graphic{}
		}
		display := path
		if strings.HasPrefix(path, dwqDir) {
			display = path[len(dwqDir):]
		}
		return graphic{file: file, identity: looseID + path, name: display}
	}
	rootPack := strings.HasPrefix(key, rootPackID)
	if !pcOnly && (rootPack || strings.HasPrefix(key, packID)) {
		prefix := packID
		if rootPack {
			prefix = rootPackID
		}
		slash := strings.IndexByte(key[len(prefix):], '/')
		if slash < 0 {
			return graphic{}
		}
		slash += len(prefix)
		stem := key[len(prefix):slash]
		for i := range a.packs {
			p := &a.packs[i]
			if p.inDWQ != rootPack && p.stem == stem {
				return packed(p, key[slash+1:])
			}
		}
		return graphic{}
	}
	if !pcOnly && strings.HasPrefix(key, looseID) {
		return loose(key[len(looseID):])
	}

	key = withoutExtension(key)
	base := pathBase(key)
	if base == "" {
		return graphic{}
	}
	if pcOnly || strings.Contains(key, "/") {
		group := pictureGroup(key)
		if group != "" {
			for i := range a.packs {
				p := &a.packs[i]
				if p.group != group || (pcOnly && !p.pcPack) {
					continue
				}
				if found := packed(p, base); found.file != "" {
					return found
				}
			}
		}
		found := loose(dwqDir + key)
		if found.file != "" || pcOnly {
			return found
		}
		return loose(key)
	}
	// 旧存档/旧调用可能只给基名：先散盘，再按前两位分组，最后全归档兜底。
	if path, ok := a.bareLoose[base]; ok {
		return loose(path)
	}
	group := base[:min(2, len(base))]
	if strings.HasPrefix(base, "sys") {
		group = "sys"
	}
	for i := range a.packs {
		if a.packs[i].group == group {
			if found := packed(&a.packs[i], base); found.file != "" {
				return found
			}
		}
	}
	for i := range a.packs {
		if a.packs[i].group != group {
			if found := packed(&a.packs[i], base); found.file != "" {
				return found
			}
		}
	}
	return graphic{}
}

// Image 读取并解码一张图像；同一资源身份在 LRU 里复用。
func (a *Assets) Image(name string, pcOnly bool) (*render.Texture, error) {
	if name == "" {
		return nil, nil
	}
	found := a.findGraphic(name, pcOnly)
	if found.file == "" {
		return nil, errors.New("图像不在散盘或归档中: " + name)
	}
	if element, ok := a.cache[found.identity]; ok {
		a.stats.Hits++
		a.recent.MoveToFront(element)
		return element.Value.(*cachedTexture).texture, nil
	}
	var bytes []byte
	if found.pack != nil {
		member := archive.ReadMember(found.file, &found.pack.index, found.member)
		if !member.Status.OK() {
			return nil, errors.New(member.Status.Detail)
		}
		bytes = member.Bytes
		a.stats.PackedReads++
	} else {
		info, err := os.Stat(found.file)
		if err != nil {
			return nil, err
		}
		if info.Size() > image.MaxInputBytes {
			return nil, errors.New("散盘图像超过大小上限")
		}
		read := script.ReadScriptFile(found.file)
		if read.Status.Code != script.ErrorOK {
			return nil, errors.New(read.Status.Detail)
		}
		bytes = read.Bytes
		a.stats.LooseReads++
	}
	texture, err := decodeTexture(bytes)
	if err != nil {
		return nil, err
	}
	texture.Name = found.name
	texture.Source = filepath.Base(found.file)
	a.identities[texture] = found.identity
	a.stats.Decodes++
	size := len(texture.RGBA)
	if size <= a.limit {
		for a.recent.Len() > 0 && int(a.stats.CachedBytes) > a.limit-size {
			victim := a.recent.Back()
			item := victim.Value.(*cachedTexture)
			a.stats.CachedBytes -= uint64(len(item.texture.RGBA))
			delete(a.identities, item.texture)
			delete(a.cache, item.identity)
			a.recent.Remove(victim)
			a.stats.Evictions++
		}
		item := &cachedTexture{identity: found.identity, texture: texture}
		a.cache[found.identity] = a.recent.PushFront(item)
		a.stats.CachedBytes += uint64(size)
	}
	return texture, nil
}

// PCReference 返回写入 PC 存档的图像名（反斜杠分隔）；纹理必须与
// PC-only 查找解析到同一资源，否则存档会引用错的图。
func (a *Assets) PCReference(texture *render.Texture) string {
	if texture == nil || len(texture.Name) > archive.MaxNameBytes {
		return ""
	}
	found := a.findGraphic(texture.Name, true)
	if found.file == "" || found.identity != a.identities[texture] {
		return ""
	}
	return strings.ReplaceAll(texture.Name, "/", "\\")
}

// decodeTexture 把 DWQ 画布裁成可见内容区，保留画布尺寸与偏移元数据。
func decodeTexture(bytes []byte) (*render.Texture, error) {
	result := dwq.Decode(bytes)
	if !result.Status.OK() {
		return nil, errors.New(result.Status.Detail)
	}
	img := result.Image
	margins := img.Margins
	width := int(img.Width) - int(margins.Left) - int(margins.Right)
	height := int(img.Height) - int(margins.Top) - int(margins.Bottom)
	if width < 0 || height < 0 {
		return nil, errors.New("DWQ 边距超过画布")
	}
	texture := &render.Texture{
		CanvasWidth:  int(img.Width),
		CanvasHeight: int(img.Height),
		ContentX:     int(margins.Left),
		ContentY:     int(margins.Top),
		Width:        width,
		Height:       height,
		HasMask:      img.HasMask,
	}
	if width == int(img.Width) && height == int(img.Height) {
		texture.RGBA = img.RGBA
		return texture, nil
	}
	texture.RGBA = make([]byte, width*height*4)
	rowBytes := width * 4
	for y := 0; y < height; y++ {
		src := (int(margins.Top)+y)*int(img.Width)*4 + int(margins.Left)*4
		copy(texture.RGBA[y*rowBytes:(y+1)*rowBytes], img.RGBA[src:src+rowBytes])
	}
	return texture, nil
}

// pictureKey 规范化脚本给的图片名；超长名字直接拒绝（协议字段有上限）。
func pictureKey(raw string) string {
	if len(raw) > maxAssetIDBytes {
		return ""
	}
	return resource.NormalizeCP932Path(raw)
}

func withoutExtension(key string) string {
	if len(key) >= 4 && key[len(key)-4:] == ".dwq" {
		return key[:len(key)-4]
	}
	return key
}

// pathBase 只按 '/' 取基名：资源键在 NormalizeCP932Path 之后统一用斜杠。
func pathBase(key string) string {
	if slash := strings.LastIndexByte(key, '/'); slash >= 0 {
		return key[slash+1:]
	}
	return key
}

// pictureGroup 复刻 OpenDWQFile 的分组判定顺序：
// sys/sc、sys/sm 两个系统子族先行，再是 ta/bg/ev/sys。
func pictureGroup(name string) string {
	if strings.HasPrefix(name, "sys/sc") {
		return "sc"
	}
	if strings.HasPrefix(name, "sys/sm") {
		return "sm"
	}
	for _, group := range []string{"ta", "bg", "ev", "sys"} {
		if strings.HasPrefix(name, group) {
			return group
		}
	}
	return ""
}

func packReference(group, base string) string {
	if group == "sc" || group == "sm" {
		return "sys/" + group + "/" + base
	}
	if group == "sys" && (strings.HasPrefix(base, "sc") || strings.HasPrefix(base, "sm")) {
		return "sys/sys/" + base
	}
	if group == "" {
		return base
	}
	return group + "/" + base
}

// configuredPackLevels 读 init/game.xtx 的 dwqPackLevel；缺失时视为无限层，
// 让缺少配置文件的独立素材集仍能发现所有归档。
func configuredPackLevels(root string) int {
	text, err := nnnruntime.Read(root, "init", "game.xtx", nil)
	if err != nil {
		return int(^uint(0) >> 1)
	}
	for _, line := range linesOf(text) {
		tokens := strings.Fields(line)
		if len(tokens) >= 2 && resource.FoldCP932(tokens[0]) == "dwqpacklevel" {
			if value, ok := leadingInt(tokens[1]); ok {
				return value
			}
		}
	}
	return int(^uint(0) >> 1)
}

// fullUint 对应 from_chars 的"完整消费且非负"语义：
// "01"、" 1"、"+1" 都不算，保持与原版层号解析一致。
func fullUint(text string) (uint32, bool) {
	if text == "" {
		return 0, false
	}
	value, err := strconv.ParseUint(text, 10, 32)
	if err != nil || strconv.FormatUint(value, 10) != text {
		return 0, false
	}
	return uint32(value), true
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// coreStem 等于 filepath stem，但保留 core 包对大小写扩展名的处理约定。
func coreStem(path string) string {
	base := filepath.Base(path)
	return base[:len(base)-len(filepath.Ext(base))]
}
