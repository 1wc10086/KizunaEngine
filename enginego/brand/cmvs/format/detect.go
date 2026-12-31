package format

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 已知可执行文件名（Rust profile/select.rs EXECUTABLE_NAMES，大小写比对）。
var ExecutableNames = []string{"cmvs.exe", "cmvs32.exe", "cmvs64.exe", "cvns.exe"}

var detectStartNames = []string{"start.ps3", "start.ps2", "start.pss"}

// GameLayout 为游戏目录识别结果（Rust select.rs 的 GameFiles + 家系）。
// StartScript/ScriptArchive/ConfigFile 为已找到文件的完整路径（未找到为 ""）。
// StartScript 为空而 ScriptArchive 非空表示启动脚本只在 .cpz 封包内，本层只认包存在、不解包。
// DataDir 为 data 目录：找到 data/pack/ 时是 pack 的父目录，pack/ 散放或根目录散放时为 Root。
type GameLayout struct {
	Root          string
	DataDir       string
	StartScript   string
	ScriptArchive string
	ConfigFile    string
	Executable    string // 找到的已知 exe 完整路径（未找到为 ""）
	Family        int    // 0=CMVS，1=CVNS
	StartSHA256   string // start 脚本 hex 摘要（读不到为空）
	ExeSHA256     string // exe hex 摘要（读不到为空）
}

// FileSHA256Hex 流式计算文件 SHA-256 hex（Rust format/digest.rs sha256_reader 同款语义）。
func FileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func detectIsFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// detectFindFile 先精确名、再大小写不敏感地在父目录内找同名文件，返回实际路径。
func detectFindFile(path string) (string, bool) {
	if detectIsFile(path) {
		return path, true
	}
	dir, base := filepath.Dir(path), filepath.Base(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(e.Name(), base) {
			return filepath.Join(dir, e.Name()), true
		}
	}
	return "", false
}

// FindGameDir 依次在 dir 本身及 dir/data 下、以及 data/pack/、pack/、根目录三处位置找：
// start.ps3/ps2/pss、script.cpz、cmvs.cfg/cvns.cfg 与已知 exe 名（按 select.rs 规则并放宽位置）。
// 认出 start 脚本或 script.cpz 任一即算游戏目录；家系由 exe/cfg 名判定（cvns.* 优先于 cmvs.*）。
func FindGameDir(dir string) (GameLayout, bool) {
	roots := []string{dir, filepath.Join(dir, "data")}
	prefixes := []string{"data/pack", "pack", ""}
	var startScript, scriptArchive, configCMVS, configCVNS, exeCMVS, exeCVNS string
	// data 目录记录：首个在 data/pack 下命中时的 data 目录；都没有则用根 dir/data 是否存在兜底。
	dataDir := ""
	for _, root := range roots {
		for _, pre := range prefixes {
			base := root
			if pre != "" {
				base = filepath.Join(root, pre)
			}
			if startScript == "" {
				for _, n := range detectStartNames {
					if p, ok := detectFindFile(filepath.Join(base, n)); ok {
						startScript = p
						break
					}
				}
			}
			if scriptArchive == "" {
				if p, ok := detectFindFile(filepath.Join(base, "script.cpz")); ok {
					scriptArchive = p
				}
			}
			if pre == "data/pack" && dataDir == "" && (startScript != "" || scriptArchive != "") &&
				strings.HasPrefix(startScript+scriptArchive, filepath.Join(root, "data", "pack")) {
				dataDir = filepath.Join(root, "data")
			}
		}
	}
	for _, name := range []string{"cmvs.cfg", "cvns.cfg"} {
		if p, ok := detectFindFile(filepath.Join(dir, name)); ok {
			if name == "cmvs.cfg" {
				configCMVS = p
			} else {
				configCVNS = p
			}
		}
	}
	for _, name := range ExecutableNames {
		if p, ok := detectFindFile(filepath.Join(dir, name)); ok {
			if name == "cvns.exe" {
				exeCVNS = p
			} else if exeCMVS == "" {
				exeCMVS = p
			}
		}
	}
	if startScript == "" && scriptArchive == "" {
		return GameLayout{}, false
	}
	family := 0
	configFile := configCMVS
	exe := exeCMVS
	if exeCVNS != "" || (configCVNS != "" && exeCMVS == "") {
		family = 1
		if configCVNS != "" {
			configFile = configCVNS
		}
		if exeCVNS != "" {
			exe = exeCVNS
		}
	}
	if dataDir == "" {
		dataDir = dir
	}
	layout := GameLayout{
		Root: dir, DataDir: dataDir, StartScript: startScript,
		ScriptArchive: scriptArchive, ConfigFile: configFile,
		Executable: exe, Family: family,
	}
	if startScript != "" {
		layout.StartSHA256, _ = FileSHA256Hex(startScript)
	}
	if exe != "" {
		layout.ExeSHA256, _ = FileSHA256Hex(exe)
	}
	return layout, true
}

// IsCMVSDir 判断 dir 是否为 CMVS（family=0）游戏目录（CVNS 目录返回 false）。
func IsCMVSDir(dir string) bool {
	layout, ok := FindGameDir(dir)
	return ok && layout.Family == 0
}
