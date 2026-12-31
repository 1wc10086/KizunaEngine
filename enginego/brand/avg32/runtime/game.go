// AVG32 作品目录的打开与资源访问(对应 Rust crates/avg32/src/game.rs)。

package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"kizuna/enginego/brand/avg32/ini"
	"kizuna/enginego/brand/avg32/nls"
	"kizuna/enginego/brand/avg32/pdt"
	"kizuna/enginego/brand/avg32/resource"
	"kizuna/enginego/brand/avg32/scene"
)

// Game 是一部打开的 AVG32 作品:目录、配置和资源路由。
type Game struct {
	Root      string
	Ini       ini.Ini
	Resources *resource.Resources
}

// FindGameDir 供品牌自动选择使用，与打开游戏共用同一套布局判定。
func FindGameDir(dir string) (string, bool) {
	layout, ok := findGameLayout(dir)
	return layout.Root, ok
}

func findGameLayout(dir string) (resource.Layout, bool) {
	if dir == "" {
		return resource.Layout{}, false
	}
	// 库扫描会在六层之内找安装根。直接打开同一个外层目录时也要
	// 覆盖这段深度，尤其是带光盘和安装器子目录的发行包。
	const maxInstallDepth = 6
	type candidate struct {
		path  string
		depth int
	}
	queue := []candidate{{path: dir}}
	for visited := 0; len(queue) > 0 && visited < 8192; visited++ {
		current := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(current.path)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		if layout, ok := resource.ProbeLayout(current.path, names); ok {
			return layout, true
		}
		if current.depth < maxInstallDepth {
			for _, entry := range entries {
				if entry.IsDir() {
					queue = append(queue, candidate{filepath.Join(current.path, entry.Name()), current.depth + 1})
				}
			}
		}
	}
	return resource.Layout{}, false
}

// OpenGame 打开一部 AVG32 作品，使用调用方当前选定的 NLS。
func OpenGame(root string) (*Game, error) {
	return openGame(root, nls.Current(), false)
}

func openGame(root string, encoding nls.Nls, autoEncoding bool) (*Game, error) {
	layout, ok := findGameLayout(root)
	if !ok {
		return nil, fmt.Errorf("avg32: no AVG32 configuration and PACL/TPC32 scenarios found under %s", root)
	}
	if autoEncoding {
		encoding = layout.Encoding
		if value := os.Getenv("AVG32_NLS"); value != "" {
			if override, err := nls.Parse(value); err == nil {
				encoding = override
			}
		}
	}
	gameexe, err := os.ReadFile(layout.ConfigPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", layout.ConfigPath, err)
	}
	nls.Set(encoding)
	var setup *string
	if path, ok := resource.FindComponent(layout.Root, "SETUP.INI"); ok {
		if bytes, err := os.ReadFile(path); err == nil {
			text := encoding.DecodeFileText(bytes)
			setup = &text
		}
	}
	config := ini.Parse(strings.TrimPrefix(encoding.DecodeFileText(gameexe), "\uFEFF"), setup)
	resources := resource.FromIni(layout.Root, &config)
	// 使用判定时确认的剧本位置，兼容配置沿用原盘路径的散盘移植版。
	scriptRoute := resource.Route{Directory: filepath.Dir(layout.ScriptPath)}
	if layout.Packed {
		scriptRoute.Archive = filepath.Base(layout.ScriptPath)
	}
	resources.Routes["TXT"] = scriptRoute
	return &Game{Root: layout.Root, Ini: config, Resources: resources}, nil
}

// SceneNames 返回剧本封包(或散放的 SEEN###.TXT)里的场景名。
func (g *Game) SceneNames() []string {
	route, ok := g.Resources.Route("TXT")
	if !ok {
		return nil
	}
	if entries := g.Resources.ArchiveEntries(route); entries != nil {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if resource.IsSceneName(entry.Name) {
				names = append(names, entry.Name)
			}
		}
		return names
	}
	dirEntries, err := os.ReadDir(route.Directory)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(dirEntries))
	for _, entry := range dirEntries {
		if !entry.IsDir() && resource.IsSceneName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names
}

// ReadScene 读取一个场景文件。
func (g *Game) ReadScene(name string) ([]byte, error) {
	return g.Resources.Read("TXT", name)
}

// ReadSeen 读取 `SEEN%03d.TXT`。
func (g *Game) ReadSeen(seen int32) ([]byte, error) {
	return g.ReadScene(fmt.Sprintf("SEEN%03d.TXT", seen))
}

// SceneHeader 解析场景头。
func (g *Game) SceneHeader(name string) (scene.Header, error) {
	bytes, err := g.ReadScene(name)
	if err != nil {
		return scene.Header{}, err
	}
	return scene.ParseHeader(bytes)
}

// ConfiguredStartScene 返回 `#SEEN_START` 指定的场景名(存在才返回)。
func (g *Game) ConfiguredStartScene() (string, bool) {
	name := fmt.Sprintf("SEEN%03d.TXT", g.Ini.StartSeen)
	if g.Resources.Exists("TXT", name) {
		return name, true
	}
	return "", false
}

// LoadPDT 读取并解码一张 PDT。
func (g *Game) LoadPDT(name string) (pdt.Image, error) {
	bytes, err := g.Resources.Read("PDT", name)
	if err != nil {
		return pdt.Image{}, err
	}
	return pdt.Decode(bytes)
}
