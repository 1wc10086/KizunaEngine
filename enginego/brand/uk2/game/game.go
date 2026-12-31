// Package game 提供 UK2 作品目录的访问层。
//
// 它把散文件与 DLB 归档统一成一个按名字（不区分大小写）查找的资源表，
// 并负责虚拟扩展名（.mes1/.pdt1/.map1 -> .mes/.pdt/.map）的映射。
// 上层引擎只按 UK2 自己的命名读资源，不需要知道资源来自散文件还是封包。
package game

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/uk2/config"
	"kizuna/enginego/brand/uk2/dlb"
	"kizuna/enginego/brand/uk2/mapres"
	"kizuna/enginego/brand/uk2/mes"
	"kizuna/enginego/brand/uk2/music"
	"kizuna/enginego/brand/uk2/nls"
	"kizuna/enginego/brand/uk2/pdt"
)

// Game 是一个打开的 UK2 作品目录。
type Game struct {
	root     string
	Config   config.Config
	Encoding nls.Encoding
	files    map[string]string
	names    []string
	archives []*dlb.Archive
}

// Open 扫描目录、解析 UK2.CFG 并索引 DLB。
func Open(root string, encoding nls.Encoding) (*Game, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("uk2: invalid game root %s: %w", root, err)
	}
	info, err := os.Stat(absolute)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("uk2: %s is not a directory", absolute)
	}
	g := &Game{root: absolute, Encoding: encoding, files: map[string]string{}}
	entries, err := os.ReadDir(absolute)
	if err != nil {
		return nil, fmt.Errorf("uk2: failed to list %s: %w", absolute, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		g.files[strings.ToUpper(name)] = filepath.Join(absolute, name)
		g.names = append(g.names, strings.ToUpper(name))
	}
	sort.Strings(g.names)
	cfgPath, ok := g.files["UK2.CFG"]
	if !ok {
		return nil, fmt.Errorf("uk2: %s has no UK2.CFG", absolute)
	}
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("uk2: failed to read %s: %w", cfgPath, err)
	}
	g.Config, err = config.Parse(cfgBytes, encoding)
	if err != nil {
		return nil, err
	}
	for _, name := range g.names {
		if strings.HasSuffix(name, ".DLB") {
			path := g.files[name]
			bytes, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("uk2: failed to read DLB %s: %w", path, err)
			}
			archive, err := dlb.Parse(bytes, encoding)
			if err != nil {
				return nil, fmt.Errorf("uk2: failed to parse DLB %s: %w", path, err)
			}
			g.archives = append(g.archives, archive)
		}
	}
	return g, nil
}

// Root 是规范化后的作品目录。
func (g *Game) Root() string { return g.root }

// Resolve 返回散文件的绝对路径。
func (g *Game) Resolve(engineName string) (string, bool) {
	name := music.MapVirtualExtension(engineName)
	path, ok := g.files[strings.ToUpper(name)]
	return path, ok
}

// Contains 判断散文件或归档里是否有这个资源。
func (g *Game) Contains(engineName string) bool {
	name := music.MapVirtualExtension(engineName)
	if _, ok := g.files[strings.ToUpper(name)]; ok {
		return true
	}
	for _, archive := range g.archives {
		if _, ok := archive.Lookup(name); ok {
			return true
		}
	}
	return false
}

// Read 读取资源：先找散文件，再依次查 DLB。
func (g *Game) Read(engineName string) ([]byte, error) {
	if path, ok := g.Resolve(engineName); ok {
		return os.ReadFile(path)
	}
	name := music.MapVirtualExtension(engineName)
	for _, archive := range g.archives {
		if data, err := archive.Read(name); err == nil {
			// 归档切片指向归档缓冲；复制一份，避免调用方修改归档内容。
			return append([]byte(nil), data...), nil
		}
	}
	return nil, fmt.Errorf("uk2: resource %q was not found", engineName)
}

// ReadRawFile 按真实文件名读散文件（绕过虚拟扩展名与归档）。
func (g *Game) ReadRawFile(name string) ([]byte, error) {
	path, ok := g.files[strings.ToUpper(name)]
	if !ok {
		return nil, fmt.Errorf("uk2: %s has no %s", g.root, name)
	}
	return os.ReadFile(path)
}

// WriteFile 把存档/实体表写回作品目录（散文件）。
func (g *Game) WriteFile(engineName string, bytes []byte) error {
	name := music.MapVirtualExtension(engineName)
	key := strings.ToUpper(name)
	path, ok := g.files[key]
	if !ok {
		path = filepath.Join(g.root, key)
	}
	if err := os.WriteFile(path, bytes, 0o644); err != nil {
		return fmt.Errorf("uk2: failed to write %s: %w", path, err)
	}
	if !ok {
		g.files[key] = path
		g.names = append(g.names, key)
		sort.Strings(g.names)
	}
	return nil
}

// LoadMES 读取并校验 MES。
func (g *Game) LoadMES(engineName string) (*mes.Program, error) {
	bytes, err := g.Read(engineName)
	if err != nil {
		return nil, err
	}
	program, err := mes.FromBytes(bytes)
	if err != nil {
		return nil, fmt.Errorf("uk2: failed to parse UK2 MES %q: %w", engineName, err)
	}
	return program, nil
}

// LoadPDT 解码 PDT34。
func (g *Game) LoadPDT(engineName string) (pdt.Image, error) {
	bytes, err := g.Read(engineName)
	if err != nil {
		return pdt.Image{}, err
	}
	image, err := pdt.Decode(bytes)
	if err != nil {
		return pdt.Image{}, fmt.Errorf("uk2: failed to decode UK2 PDT %q: %w", engineName, err)
	}
	return image, nil
}

// LoadMap 解析 MAP。
func (g *Game) LoadMap(engineName string) (*mapres.Layout, error) {
	bytes, err := g.Read(engineName)
	if err != nil {
		return nil, err
	}
	layout, err := mapres.FromBytes(bytes, g.Encoding)
	if err != nil {
		return nil, fmt.Errorf("uk2: failed to decode UK2 MAP %q: %w", engineName, err)
	}
	return layout, nil
}

// FindMapForResource 在全部 .MAP 里找引用某个 PDT 的地图。
func (g *Game) FindMapForResource(resourceName string) (*mapres.Layout, error) {
	wanted := music.MapVirtualExtension(resourceName)
	same := func(a, b string) bool {
		return strings.EqualFold(music.MapVirtualExtension(a), music.MapVirtualExtension(b))
	}
	for _, name := range g.names {
		if !strings.HasSuffix(name, ".MAP") {
			continue
		}
		path := g.files[name]
		bytes, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("uk2: failed to read %s: %w", path, err)
		}
		layout, err := mapres.FromBytes(bytes, g.Encoding)
		if err != nil {
			return nil, fmt.Errorf("uk2: failed to decode UK2 MAP %s: %w", path, err)
		}
		if same(layout.Base, wanted) || same(layout.Overlay, wanted) {
			return layout, nil
		}
	}
	for _, archive := range g.archives {
		for _, entry := range archive.Entries() {
			if !strings.HasSuffix(strings.ToUpper(entry.Name), ".MAP") {
				continue
			}
			data, err := archive.Read(entry.Name)
			if err != nil {
				return nil, err
			}
			layout, err := mapres.FromBytes(data, g.Encoding)
			if err != nil {
				return nil, fmt.Errorf("uk2: failed to decode DLB MAP %s: %w", entry.Name, err)
			}
			if same(layout.Base, wanted) || same(layout.Overlay, wanted) {
				return layout, nil
			}
		}
	}
	return nil, nil
}

// PreviewMap 合成底图与覆盖图，得到一个 640x400 的场景预览。
func (g *Game) PreviewMap(layout *mapres.Layout) (pdt.Image, error) {
	base := blankImage()
	if bytes, ok, err := g.readOptional(layout.Base); err != nil {
		return pdt.Image{}, err
	} else if ok {
		base, err = pdt.Decode(bytes)
		if err != nil {
			return pdt.Image{}, fmt.Errorf("uk2: failed to decode base PDT %s: %w", layout.Base, err)
		}
	}
	if bytes, ok, err := g.readOptional(layout.Overlay); err != nil {
		return pdt.Image{}, err
	} else if ok {
		overlay, err := pdt.Decode(bytes)
		if err != nil {
			return pdt.Image{}, fmt.Errorf("uk2: failed to decode overlay PDT %s: %w", layout.Overlay, err)
		}
		for pixel := 0; pixel < len(overlay.RGBA)/4; pixel++ {
			packed := overlay.Indexed[pixel/2]
			var color byte
			if pixel&1 == 0 {
				color = packed >> 4
			} else {
				color = packed & 0x0f
			}
			if color == 0 {
				overlay.RGBA[pixel*4+3] = 0
			} else {
				if pixel&1 == 0 {
					base.Indexed[pixel/2] = (base.Indexed[pixel/2] & 0x0f) | color<<4
				} else {
					base.Indexed[pixel/2] = (base.Indexed[pixel/2] & 0xf0) | color
				}
			}
		}
		alphaBlendRGBA(base.RGBA, overlay.RGBA)
	}
	return base, nil
}

// RenderMap 按滚动位置把 MAP 的 16x16 chip 集画成 640x400 预览。
func (g *Game) RenderMap(layout *mapres.Layout, scrollX, scrollY uint16) (pdt.Image, error) {
	const chipSize = 16
	bytes, err := g.Read(layout.Base)
	if err != nil {
		return pdt.Image{}, err
	}
	header, err := pdt.ParseHeader(bytes)
	if err != nil {
		return pdt.Image{}, err
	}
	atlas, err := header.Decode(bytes)
	if err != nil {
		return pdt.Image{}, err
	}
	atlasLeft := int(header.Rect.Left) * 8
	atlasTop := int(header.Rect.Top)
	atlasWidth := (int(header.Rect.Right-header.Rect.Left) + 1) * 8
	atlasHeight := int(header.Rect.Bottom-header.Rect.Top) + 1
	if atlasWidth%chipSize != 0 || atlasHeight%chipSize != 0 {
		return pdt.Image{}, fmt.Errorf("uk2: MAP chip atlas %s is not aligned to 16-pixel cells", layout.Base)
	}
	atlasColumns := atlasWidth / chipSize
	atlasCount := atlasColumns * (atlasHeight / chipSize)
	frame := blankImage()
	for screenY := 0; screenY < pdt.Height/chipSize; screenY++ {
		mapY := int(scrollY) + screenY
		if mapY >= int(layout.Height) {
			break
		}
		for screenX := 0; screenX < pdt.Width/chipSize; screenX++ {
			mapX := int(scrollX) + screenX
			if mapX >= int(layout.Width) {
				break
			}
			word := layout.Tiles()[mapY*int(layout.Width)+mapX]
			chip := int(word & 0x01ff)
			if chip >= atlasCount {
				return pdt.Image{}, fmt.Errorf("uk2: MAP chip %d exceeds %d-cell atlas %s", chip, atlasCount, layout.Base)
			}
			sourceX := atlasLeft + (chip%atlasColumns)*chipSize
			sourceY := atlasTop + (chip/atlasColumns)*chipSize
			targetX := screenX * chipSize
			targetY := screenY * chipSize
			for row := 0; row < chipSize; row++ {
				sourcePixel := (sourceY+row)*pdt.Width + sourceX
				targetPixel := (targetY+row)*pdt.Width + targetX
				copy(frame.Indexed[targetPixel/2:targetPixel/2+chipSize/2], atlas.Indexed[sourcePixel/2:sourcePixel/2+chipSize/2])
				copy(frame.RGBA[targetPixel*4:targetPixel*4+chipSize*4], atlas.RGBA[sourcePixel*4:sourcePixel*4+chipSize*4])
			}
		}
	}
	return frame, nil
}

// LoadMusic 按 UK2.CFG 的扩展名读一首曲子。
func (g *Game) LoadMusic(engineName string) (*music.File, error) {
	candidates := configuredMusicCandidates(g.Config, engineName)
	for _, candidate := range candidates {
		if !g.Contains(candidate.Name) {
			continue
		}
		bytes, err := g.Read(candidate.Name)
		if err != nil {
			return nil, err
		}
		file, err := music.FromBytes(candidate.Kind, bytes)
		if err != nil {
			return nil, fmt.Errorf("uk2: failed to parse UK2 music %q: %w", candidate.Name, err)
		}
		return file, nil
	}
	return nil, fmt.Errorf("uk2: music resource %q was not found using UK2.CFG extensions", engineName)
}

type musicCandidate struct {
	Name string
	Kind music.Kind
}

func configuredMusicCandidates(cfg config.Config, engineName string) []musicCandidate {
	normalized := music.MapVirtualExtension(engineName)
	dot := strings.LastIndexByte(normalized, '.')
	extension := ""
	if dot >= 0 {
		extension = normalized[dot+1:]
	}
	if strings.EqualFold(extension, "mmd") || strings.EqualFold(extension, cfg.MidiExt) {
		return []musicCandidate{{Name: normalized, Kind: music.Mmd}}
	}
	if strings.EqualFold(extension, "mmm") || strings.EqualFold(extension, cfg.FmExt) {
		return []musicCandidate{{Name: normalized, Kind: music.Mmm}}
	}
	base := normalized
	if dot >= 0 {
		base = normalized[:dot]
	}
	// FM 优先，然后 MIDI：与参考配置的优先级一致。
	return []musicCandidate{
		{Name: base + "." + cfg.FmExt, Kind: music.Mmm},
		{Name: base + "." + cfg.MidiExt, Kind: music.Mmd},
	}
}

// DecodeEngineName 把字节码里的 Shift-JIS 资源名解成字符串。
func (g *Game) DecodeEngineName(bytes []byte) string {
	return nls.DecodeName(g.Encoding, bytes)
}

// LoadMESEngineName 是字节码资源名到 MES 的直接桥。
func (g *Game) LoadMESEngineName(engineName []byte) (*mes.Program, error) {
	return g.LoadMES(g.DecodeEngineName(engineName))
}

// StartMES 加载 UK2.CFG 配置的启动剧本。
func (g *Game) StartMES() (*mes.Program, error) {
	return g.LoadMES(g.Config.Start)
}

func (g *Game) readOptional(engineName string) ([]byte, bool, error) {
	if !g.Contains(engineName) {
		return nil, false, nil
	}
	bytes, err := g.Read(engineName)
	return bytes, err == nil, err
}

func blankImage() pdt.Image {
	return pdt.Image{
		Width:   pdt.Width,
		Height:  pdt.Height,
		Indexed: make([]byte, pdt.Width*pdt.Height/2),
		RGBA:    make([]byte, pdt.Width*pdt.Height*4),
	}
}

func alphaBlendRGBA(dst, src []byte) {
	for pixel := 0; pixel < len(dst)/4 && pixel < len(src)/4; pixel++ {
		alpha := uint16(src[pixel*4+3])
		inv := 255 - alpha
		for i := 0; i < 3; i++ {
			dst[pixel*4+i] = byte((uint16(dst[pixel*4+i])*inv + uint16(src[pixel*4+i])*alpha) / 255)
		}
		dst[pixel*4+3] = 255
	}
}
