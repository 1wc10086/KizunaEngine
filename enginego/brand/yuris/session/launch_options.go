package session

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

var _ core.YurisLaunchOpener = (*Session)(nil)

type launchOptions struct {
	patch      rt.PatchSelection
	fontFamily string
	fps        uint32
}

func validateLaunchOptions(options core.YurisLaunchOptions) (launchOptions, error) {
	patch := strings.TrimSpace(options.Patch)
	family := strings.TrimSpace(options.DefaultFontFamily)
	if patch == "" {
		patch = "auto" // Omitted host preference is not an explicit CP932 request.
	}
	if len(patch) > 32 {
		return launchOptions{}, fmt.Errorf("yuris: invalid text encoding option")
	}
	selection, err := rt.ParsePatchSelection(patch)
	if err != nil {
		return launchOptions{}, err
	}
	if len(family) > 256 || !utf8.ValidString(family) || strings.ContainsAny(family, "/\\") || strings.ContainsFunc(family, unicode.IsControl) {
		return launchOptions{}, fmt.Errorf("yuris: expected a font family name, not a path")
	}
	fps := options.InitialFPS
	if fps > 240 {
		return launchOptions{}, fmt.Errorf("yuris: invalid initial FPS %d", fps)
	}
	return launchOptions{patch: selection, fontFamily: family, fps: fps}, nil
}

// Startup yscfg.dat is the Windows runtime preferences file, not the compiled
// yscfg.ybn. Only _WINDOW_INIT_POS has a verified mapping; the other words must
// not be interpreted as language, text speed or per-game save settings.
func readWindowInitPosition(root string) int64 {
	const name, size, offset = "yscfg.dat", 32 * 4, 10 * 4
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	filename := ""
	for _, entry := range entries {
		if !strings.EqualFold(entry.Name(), name) || !entry.Type().IsRegular() {
			continue
		}
		if entry.Name() == name || filename == "" {
			filename = entry.Name()
		}
	}
	if filename == "" {
		return 0
	}
	file, err := os.Open(filepath.Join(root, filename))
	if err != nil {
		return 0
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil || info.Size() != size || !info.Mode().IsRegular() {
		return 0
	}
	var data [size]byte
	if _, err := io.ReadFull(file, data[:]); err != nil {
		return 0
	}
	return int64(int32(binary.LittleEndian.Uint32(data[offset : offset+4])))
}
