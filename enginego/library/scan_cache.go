package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	dxlibresource "kizuna/enginego/brand/dxlib/resource"
	"kizuna/enginego/brand/fvp/layout"
	marbleresource "kizuna/enginego/brand/marble/resource"
	siglusresource "kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/core"
)

// 一次扫描（Scan 或一次独立 Describe）内的目录快照缓存。
//
// 为什么需要它：识别一部游戏要依次跑 ShiinaRio 探测、FindDataDirectory、
// matchKind、CompanionDataDirs、FindCover 等多条链，每条链各自 descend 整棵
// 树、每个目录被 os.ReadDir 重复 20–30 次（ListFilesTop 还会排序）。Android
// 共享存储上每次 ReadDir 都是一次 FUSE 往返。把"目录 → 文件名/子目录名清单"
// 与几个只看名字的锚点结论（DxLib/Marble/Siglus/YPF 魔数/子目录解析）在
// 单次扫描内缓存后，每目录只读一次盘，后续链路全部命中内存。
//
// 缓存域严格限定在单次扫描：Scan 通过 begin/end 配对扩展到全部子目录的
// 并行 Describe；独立 Describe 入口先清一遍。进程内不跨扫描保留，避免文件
// 在两次扫描间变化（解压、补丁替换）后读到陈旧结论。
type dirListing struct {
	files []string
	dirs  []string
}

type scanScope struct {
	mu        sync.Mutex
	listings  map[string]*dirListing
	listErr   map[string]bool
	fvp       map[string]string
	dxlib     map[string]bool
	marble    map[string]bool
	siglus    map[string]bool
	ypfMagic  map[string]bool
	childDir  map[string]string
}

const maxCachedListings = 16384

func newScanScope() *scanScope {
	return &scanScope{
		listings: make(map[string]*dirListing, 64),
		listErr:  make(map[string]bool),
		fvp:       make(map[string]string),
		dxlib:    make(map[string]bool),
		marble:   make(map[string]bool),
		siglus:   make(map[string]bool),
		ypfMagic: make(map[string]bool),
		childDir: make(map[string]string),
	}
}

func (s *scanScope) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.listings)
	clear(s.listErr)
	clear(s.fvp)
	clear(s.dxlib)
	clear(s.marble)
	clear(s.siglus)
	clear(s.ypfMagic)
	clear(s.childDir)
}

var (
	scope       = newScanScope()
	activeScans atomic.Int32
)

func beginScanScope() {
	if activeScans.Add(1) == 1 {
		scope.reset()
	}
}

func endScanScope() { activeScans.Add(-1) }

// freshScopeForStandalone 在独立 Describe 入口清缓存（Scan 期间不清，并行
// 子任务共享同一份快照）。
func freshScopeForStandalone() {
	if activeScans.Load() == 0 {
		scope.reset()
	}
}

// listing 返回 dir 的顶层文件/子目录名（os.ReadDir 序，与 ListFilesTop 同序）。
// descend 与锚点检查共用这一份清单：同一目录在整次扫描内只 ReadDir 一次。
func listing(dir string) (*dirListing, error) {
	scope.mu.Lock()
	if l, ok := scope.listings[dir]; ok {
		scope.mu.Unlock()
		return l, nil
	}
	if scope.listErr[dir] {
		scope.mu.Unlock()
		return nil, errDirListing
	}
	scope.mu.Unlock()

	entries, err := os.ReadDir(dir)
	if err != nil {
		scope.mu.Lock()
		scope.listErr[dir] = true
		scope.mu.Unlock()
		return nil, err
	}
	l := &dirListing{}
	for _, e := range entries {
		if e.IsDir() {
			l.dirs = append(l.dirs, e.Name())
		} else {
			l.files = append(l.files, e.Name())
		}
	}
	scope.mu.Lock()
	if len(scope.listings) < maxCachedListings {
		scope.listings[dir] = l
	}
	scope.mu.Unlock()
	return l, nil
}

var errDirListing = errors.New("library scan: cached listing error")

// topNames 是 core.ListFilesTop 的扫描内缓存版（语义相同：顶层文件名、
// ReadDir 顺序），供 library 包内全部锚点检查共用。
func topNames(dir string) ([]string, error) {
	l, err := listing(dir)
	if err != nil {
		return nil, err
	}
	return l.files, nil
}

// topName 按大小写折叠返回 dir 里与 want 匹配的真实文件名。原先 FindScript/
// FindCover 对每个候选名做 FileExists（一次 Stat），且不认大小写变体；走清单
// 后零额外系统调用，并与其它锚点的折叠口径一致。
func topName(dir, want string) (string, bool) {
	l, err := listing(dir)
	if err != nil {
		return "", false
	}
	for _, name := range l.files {
		if strings.EqualFold(name, want) {
			return name, true
		}
	}
	return "", false
}

// Cache the selected script for the duration of a scan. Directory detection,
// brand selection and the game entry all use the same header probe.
func fvpScriptFile(dir string) string {
	scope.mu.Lock()
	path, ok := scope.fvp[dir]
	scope.mu.Unlock()
	if ok {
		return path
	}
	if names, err := topNames(dir); err == nil {
		game, _ := layout.Probe(dir, names)
		path = game.ScriptPath
	}
	scope.mu.Lock()
	if len(scope.fvp) < maxCachedListings {
		scope.fvp[dir] = path
	}
	scope.mu.Unlock()
	return path
}

func dxlibGameDir(dir string) bool {
	scope.mu.Lock()
	if v, ok := scope.dxlib[dir]; ok {
		scope.mu.Unlock()
		return v
	}
	scope.mu.Unlock()
	v := dxlibresource.IsGameDir(dir)
	scope.mu.Lock()
	scope.dxlib[dir] = v
	scope.mu.Unlock()
	return v
}

func marbleGameDir(dir string) bool {
	scope.mu.Lock()
	if v, ok := scope.marble[dir]; ok {
		scope.mu.Unlock()
		return v
	}
	scope.mu.Unlock()
	v := marbleresource.IsGameDir(dir)
	scope.mu.Lock()
	scope.marble[dir] = v
	scope.mu.Unlock()
	return v
}

func siglusGameDir(dir string) bool {
	scope.mu.Lock()
	if v, ok := scope.siglus[dir]; ok {
		scope.mu.Unlock()
		return v
	}
	scope.mu.Unlock()
	scene, config := siglusresource.GameFiles(dir)
	v := scene != "" && config != ""
	scope.mu.Lock()
	scope.siglus[dir] = v
	scope.mu.Unlock()
	return v
}

func ypfMagicDir(dir string) bool {
	scope.mu.Lock()
	if v, ok := scope.ypfMagic[dir]; ok {
		scope.mu.Unlock()
		return v
	}
	scope.mu.Unlock()
	v := hasYpfMagicUncached(dir)
	scope.mu.Lock()
	scope.ypfMagic[dir] = v
	scope.mu.Unlock()
	return v
}

func childDir(root, name string) string {
	key := root + "\x00" + strings.ToLower(name)
	scope.mu.Lock()
	if v, ok := scope.childDir[key]; ok {
		scope.mu.Unlock()
		return v
	}
	scope.mu.Unlock()
	// 先查本次扫描的目录清单（descend 已把子目录名缓存），避免再 ReadDir。
	resolved := ""
	if l, err := listing(root); err == nil {
		for _, d := range l.dirs {
			if strings.EqualFold(d, name) {
				resolved = filepath.Join(root, d)
				break
			}
		}
	} else {
		resolved = core.FindChildDirectory(root, name)
	}
	scope.mu.Lock()
	scope.childDir[key] = resolved
	scope.mu.Unlock()
	return resolved
}
