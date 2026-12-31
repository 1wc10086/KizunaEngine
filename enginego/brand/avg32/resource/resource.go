// Package resource 实现 AVG32 的 `#DIRC.*` 资源路由
// （对应 Rust crates/avg32/src/resource.rs）。
//
// 每种文件类型（PDT、TXT、ANM、ARD、CUR、WAV,其余走 ***)在 GAMEEXE.INI 里
// 指定一个目录,以及文件是散放的(`N`)还是打进 PACL 封包(`P:"ARCHIVE"`)。
// 封包只打开一次并缓存。
package resource

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"kizuna/enginego/brand/avg32/archive"
	"kizuna/enginego/brand/avg32/ini"
	"kizuna/enginego/brand/avg32/nls"
)

// Route 是一个文件类型的路由:目录 + 可选的封包名。
type Route struct {
	Directory string
	Archive   string
}

// Resources 是路由表和已打开封包的缓存。
type Resources struct {
	root   string
	Routes map[string]Route

	// mu 保护 archives。Rust 用 RefCell(单线程);Go 侧资源可能在加载 goroutine
	// 里访问,所以用互斥锁,并且只锁查表本身,读取封包内容时不持锁。
	mu       sync.Mutex
	archives map[string]*archive.Archive
}

// FromIni 按 GAMEEXE.INI 的目录表建立路由。
func FromIni(root string, config *ini.Ini) *Resources {
	routes := make(map[string]Route)
	for kind, directory := range config.Directories {
		if directory.Directory == "" {
			continue
		}
		route := Route{Directory: resolveDir(root, directory.Directory)}
		if directory.Mode == 'P' && directory.Archive != "" {
			route.Archive = directory.Archive
		}
		routes[strings.ToUpper(kind)] = route
	}
	return &Resources{root: root, Routes: routes, archives: make(map[string]*archive.Archive)}
}

// Root 返回游戏目录。
func (r *Resources) Root() string { return r.root }

// Route 返回文件类型的路由;未知类型回退到 `***`。
func (r *Resources) Route(kind string) (Route, bool) {
	kind = strings.ToUpper(strings.TrimPrefix(kind, "."))
	if route, ok := r.Routes[kind]; ok {
		return route, true
	}
	route, ok := r.Routes["***"]
	return route, ok
}

// openArchive 打开并缓存一个 PACL。
func (r *Resources) openArchive(path string) (*archive.Archive, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if cached, ok := r.archives[path]; ok {
		return cached, nil
	}
	opened, err := archive.FromPath(path)
	if err != nil {
		return nil, err
	}
	r.archives[path] = opened
	return opened, nil
}

// ArchiveEntries returns the directory from the same PACL instance used for reads.
func (r *Resources) ArchiveEntries(route Route) []archive.Entry {
	if route.Archive == "" {
		return nil
	}
	if path, ok := FindCaseInsensitive(route.Directory, route.Archive); ok {
		if opened, err := r.openArchive(path); err == nil {
			return opened.Entries()
		}
	}
	return nil
}

// Read 读取按 kind 路由的文件(名字没有扩展名时补上 kind)。
//
// 封包路由会先查封包;封包里没有该条目时继续找同目录的散文件,
// 这样"半解包"的安装目录也能玩。
func (r *Resources) Read(kind, name string) ([]byte, error) {
	kind = strings.ToUpper(strings.TrimPrefix(kind, "."))
	name = WithExtension(strings.TrimSpace(name), kind)
	route, ok := r.Route(kind)
	if !ok {
		return nil, fmt.Errorf("avg32: no route for .%s files", kind)
	}
	var archiveErr error
	if route.Archive != "" {
		if archivePath, found := FindCaseInsensitive(route.Directory, route.Archive); found {
			opened, err := r.openArchive(archivePath)
			if err != nil {
				archiveErr = fmt.Errorf("failed to open archive %s: %w", archivePath, err)
			} else if entry, found := opened.Entry(name); found {
				data, err := opened.ReadEntry(entry)
				if err != nil {
					return nil, fmt.Errorf("failed to read %s in %s: %w", name, archivePath, err)
				}
				return data, nil
			}
		}
	}
	path, found := FindCaseInsensitive(route.Directory, name)
	if !found && route.Directory != r.root {
		path, found = FindCaseInsensitive(r.root, name)
	}
	if !found {
		// 散盘文件仍可补足封包资源。两处都无法读取时保留封包错误及其路径。
		if archiveErr != nil {
			return nil, archiveErr
		}
		return nil, fmt.Errorf("avg32: resource %s was not found in %s", name, route.Directory)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s: %w", path, err)
	}
	return bytes, nil
}

// Exists 判断资源是否存在。
func (r *Resources) Exists(kind, name string) bool {
	_, err := r.Read(kind, name)
	return err == nil
}

// LoosePath 返回散文件的真实路径(给需要流式读取的后端用)。
func (r *Resources) LoosePath(kind, name string) (string, error) {
	kind = strings.ToUpper(strings.TrimPrefix(kind, "."))
	route, ok := r.Route(kind)
	if !ok {
		return "", fmt.Errorf("avg32: no route for .%s files", kind)
	}
	if route.Archive != "" {
		return "", fmt.Errorf("avg32: .%s is stored in a PACL archive, not a loose file", kind)
	}
	path, found := FindCaseInsensitive(route.Directory, WithExtension(name, kind))
	if !found {
		return "", fmt.Errorf("avg32: resource %s was not found", name)
	}
	return path, nil
}

// resolveDir 把配置里的目录名解析成真实路径,逐段做大小写折叠。
func resolveDir(root, directory string) string {
	path := root
	for _, part := range strings.FieldsFunc(directory, func(r rune) bool {
		return r == '/' || r == '\\' || r == ':'
	}) {
		if resolved, ok := FindCaseInsensitive(path, part); ok {
			path = resolved
		} else {
			path = filepath.Join(path, part)
		}
	}
	return path
}

// WithExtension 在名字没有扩展名时补上 kind;kind 为 `***` 时原样返回。
func WithExtension(name, extension string) string {
	if extension == "***" || filepath.Ext(name) != "" {
		return name
	}
	return name + "." + extension
}

// FindCaseInsensitive 在 directory 下逐段大小写不敏感地查找 wanted。
func FindCaseInsensitive(directory, wanted string) (string, bool) {
	current := directory
	for _, component := range strings.FieldsFunc(wanted, func(r rune) bool {
		return r == '/' || r == '\\'
	}) {
		next, ok := FindComponent(current, component)
		if !ok {
			return "", false
		}
		current = next
	}
	return current, true
}

// FindComponent 在目录里找一项,先按原样大小写折叠,再按 Shift-JIS 读法重试。
func FindComponent(directory, wanted string) (string, bool) {
	// 资源文件通常沿用脚本里的大小写。先探测原路径，避免每次读取都枚举
	// 含数千张图或语音的目录；混合大小写安装仍走下面的兼容查找。
	if wanted == "" || wanted == "." || wanted == ".." || strings.ContainsAny(wanted, "/\\:") {
		return "", false
	}
	path := filepath.Join(directory, wanted)
	if _, err := os.Stat(path); err == nil {
		return path, true
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", false
	}
	find := func(name string) (string, bool) {
		for _, entry := range entries {
			if strings.EqualFold(entry.Name(), name) {
				return filepath.Join(directory, entry.Name()), true
			}
		}
		return "", false
	}
	if path, ok := find(wanted); ok {
		return path, true
	}
	if fallback, ok := nls.SjisFallback(wanted); ok {
		return find(fallback)
	}
	return "", false
}

// ErrNotFound 是资源缺失的哨兵错误(调用方用 errors.Is 区分"没有"与"读失败")。
var ErrNotFound = errors.New("avg32: resource not found")
