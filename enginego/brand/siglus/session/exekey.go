package session

// EXE 密钥解析：key.toml 已配置的先校验，缺失/不匹配时从加密资源本身
// 恢复，恢复成功写回 key.toml（对应 Rust resource.rs 的
// resolve_project_exe_key；恢复算法本身在 format/keyrecovery.go）。
//
// 进程内按游戏目录缓存结论：同一进程内重开同一游戏不重复爆破
//（几秒到几分钟的成本不能每次打开都付一遍）。写回失败只影响下次启动
//（目录只读时每次都要重新恢复），本次打开用内存密钥照常进行。

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/core"
)

var exeKeyCache = struct {
	sync.Mutex
	byDir map[string]*[16]byte
}{byDir: make(map[string]*[16]byte)}

// resolveExeKey 返回本次打开应使用的 EXE 密钥（无则 nil）。
// gamePath/scenePath 只是用来判断 Gameexe 是否是 .dat——纯文本 .ini
// 没有加密资源对，爆破无从谈起，直接用已配置密钥。
func resolveExeKey(dir, gamePath string, gameRaw, sceneRaw []byte) *[16]byte {
	if cached, ok := exeKeyCacheLookup(dir); ok {
		return cached
	}
	var configured *[16]byte
	if kt, err := format.LoadKeyTomlFromDir(dir); err == nil && kt != nil && kt.HasExeKey16 {
		k := kt.ExeKey16
		configured = &k
	} else if err != nil {
		// key.toml 里无关配置写坏不应让有效密钥看起来不存在——但密钥
		// 本身解析失败时与没有密钥等价，记一笔后继续尝试恢复。
		core.Logf("siglus: load configured EXE key from %s failed: %v; trying recovery", dir, err)
	}
	result := resolveExeKeyUncached(dir, gamePath, gameRaw, sceneRaw, configured)
	exeKeyCacheStore(dir, result)
	return result
}

func exeKeyCacheLookup(dir string) (*[16]byte, bool) {
	exeKeyCache.Lock()
	defer exeKeyCache.Unlock()
	v, ok := exeKeyCache.byDir[dir]
	return v, ok
}

func exeKeyCacheStore(dir string, key *[16]byte) {
	exeKeyCache.Lock()
	defer exeKeyCache.Unlock()
	(exeKeyCache.byDir)[dir] = key
}

func resolveExeKeyUncached(dir, gamePath string, gameRaw, sceneRaw []byte, configured *[16]byte) *[16]byte {
	// 纯文本 Gameexe.ini 没有加密资源对，爆破无从谈起。
	if !strings.EqualFold(filepath.Ext(gamePath), ".dat") {
		return configured
	}
	requires, err := format.ResourcesRequireExeKey(gameRaw, sceneRaw)
	if err != nil {
		core.Logf("siglus: inspect EXE-key headers in %s failed: %v; keeping configured key", dir, err)
		return configured
	}
	if !requires {
		return configured
	}
	if configured != nil {
		status, cerr := format.CheckExeKey(gameRaw, sceneRaw, configured)
		switch {
		case cerr == nil && status == format.KeyAccepted:
			return configured
		case cerr == nil && status == format.KeyUnverifiable:
			// easy-link 包的块未压缩，结构上不可校验、也爆不出来，
			// 保留已配置密钥而不是白花几分钟。
			core.Logf("siglus: %s stores uncompressed scene chunks; keeping configured EXE key", dir)
			return configured
		case cerr == nil && status == format.KeyMismatch:
			core.Logf("siglus: configured EXE key for %s failed validation; recovering from resources", dir)
		default:
			core.Logf("siglus: configured EXE key for %s could not be validated (%v); recovering", dir, cerr)
		}
	} else {
		core.Logf("siglus: no EXE key configured for %s; recovering from resources", dir)
	}
	compressed, err := format.ScenePackIsCompressed(sceneRaw)
	if err == nil && !compressed {
		core.Logf("siglus: Scene.pck in %s is uncompressed; skipping EXE key recovery", dir)
		return configured
	}
	key, rerr := format.RecoverExeKeyFromResources(gameRaw, sceneRaw)
	if rerr != nil {
		core.Logf("siglus: EXE key recovery failed for %s: %v; continuing with configured key state", dir, rerr)
		return configured
	}
	core.Logf("siglus: recovered and hard-validated EXE key for %s", dir)
	if path, werr := format.WriteKey16ToDir(dir, key); werr != nil {
		core.Logf("siglus: recovered key for %s but writing key.toml failed: %v; using in-memory key", dir, werr)
	} else {
		core.Logf("siglus: stored recovered EXE key in %s", path)
	}
	return &key
}

// readFileBytes 是 resolveExeKey 的小 helper（打开流程复用，避免重复读盘）。
func readFileBytes(path string) ([]byte, error) { return os.ReadFile(path) }
