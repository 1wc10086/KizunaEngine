// Package layout locates FVP scripts without loading the bytecode or asset packs.
package layout

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/fvp/script"
	"kizuna/enginego/core/textcodec"
)

// Game describes the script selected from a single FVP data directory.
type Game struct {
	DataDirectory string
	ScriptPath    string
	NLS           script.NLS
	MissingHCB    string
}

// Probe uses the same script selection for the library and runtime. A configured
// script takes precedence, followed by translated BCH files and original HCBs.
func Probe(dir string, names []string) (Game, bool) {
	var bch, hcb []string
	var cfg Config
	var configName, nlsName string
	for _, name := range names {
		if strings.HasPrefix(name, "._") {
			continue
		}
		switch strings.ToLower(name) {
		case "config.toml":
			configName = name
		case "nls.txt":
			nlsName = name
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".bch":
			bch = append(bch, name)
		case ".hcb":
			hcb = append(hcb, name)
		}
	}

	game := Game{DataDirectory: dir}
	if configName != "" {
		if parsed, err := loadConfig(filepath.Join(dir, configName)); err == nil {
			cfg = parsed
		}
		if cfg.HCB != "" {
			if path, ok := resolveInDir(dir, cfg.HCB); ok {
				if title, ok := probeHeader(path); ok {
					return Game{DataDirectory: dir, ScriptPath: path, NLS: selectNLS(dir, nlsName, cfg, title)}, true
				}
			}
			// Keep the install visible if its original script exists. Opening it
			// can then report the explicit configuration error to the player.
			game.MissingHCB = cfg.HCB
		}
	}
	sort.Strings(bch)
	sort.Strings(hcb)
	for _, name := range append(bch, hcb...) {
		path := filepath.Join(dir, name)
		if title, ok := probeHeader(path); ok {
			game.ScriptPath = path
			game.NLS = selectNLS(dir, nlsName, cfg, title)
			return game, true
		}
	}
	return Game{}, false
}

// Find checks the shallowest data directory first, including DVD installer
// layouts such as "program files/FAVORITE/Hoshimemo_EH".
func Find(root string) (Game, bool) {
	const maxDepth, maxDirectories = 6, 8192
	queue := []string{root}
	for depth, visited := 0, 0; depth <= maxDepth && len(queue) > 0; depth++ {
		var next []string
		for _, dir := range queue {
			if visited == maxDirectories {
				return Game{}, false
			}
			visited++
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			var names []string
			for _, entry := range entries {
				if !entry.IsDir() {
					names = append(names, entry.Name())
					continue
				}
				switch strings.ToLower(entry.Name()) {
				case ".git", "save", "saves", "savedata_rs", "movie", "movies", "cache":
					continue
				}
				if depth < maxDepth && len(next) < maxDirectories {
					next = append(next, filepath.Join(dir, entry.Name()))
				}
			}
			if game, ok := Probe(dir, names); ok {
				return game, true
			}
		}
		queue = next
	}
	return Game{}, false
}

// HCB has no magic. Validate the descriptor offset, entry point, title and
// minimum syscall table size using a few bounded reads instead of loading code.
func probeHeader(path string) ([]byte, bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	var pointer [4]byte
	if _, err := file.ReadAt(pointer[:], 0); err != nil {
		return nil, false
	}
	offset := int64(binary.LittleEndian.Uint32(pointer[:]))
	var header [11]byte
	if offset < 5 || offset+int64(len(header))+4 > info.Size() {
		return nil, false
	}
	if _, err := file.ReadAt(header[:], offset); err != nil {
		return nil, false
	}
	entry := int64(binary.LittleEndian.Uint32(header[:4]))
	if entry < 4 || entry >= offset {
		return nil, false
	}
	var metadata [257]byte
	titleLen := int(header[10])
	tail := offset + int64(len(header))
	if _, err := file.ReadAt(metadata[:titleLen+2], tail); err != nil {
		return nil, false
	}
	count := int64(binary.LittleEndian.Uint16(metadata[titleLen:]))
	if tail+int64(titleLen)+4+2*count > info.Size() {
		return nil, false
	}
	title, _, _ := bytes.Cut(metadata[:titleLen], []byte{0})
	return title, true
}

func selectNLS(dir, nlsName string, cfg Config, title []byte) script.NLS {
	if nls, err := script.ParseNLS(cfg.NLS); err == nil {
		return nls
	}
	if nlsName != "" {
		if data, err := os.ReadFile(filepath.Join(dir, nlsName)); err == nil {
			if nls, err := script.ParseNLS(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))); err == nil {
				return nls
			}
		}
	}
	// HCB stores no encoding marker. Keep rfvp's Shift-JIS default when the
	// title is ambiguous; select GBK only with a clear score margin and a
	// clean decode. The same NLS also drives the VM and archive filename table.
	if textcodec.IsUtf8Block(title) {
		return script.NlsUTF8
	}
	if textcodec.ScoreGBK(title)-textcodec.ScoreCP932(title) >= 12 &&
		!strings.ContainsRune(textcodec.DecodeGBK(title), utf8.RuneError) {
		return script.NlsGBK
	}
	return script.NlsShiftJIS
}
