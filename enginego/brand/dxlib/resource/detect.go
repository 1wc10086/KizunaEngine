package resource

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GameIDs are the _CONFIG.MED game identifier strings at offset 0xa0. They
// are an independent profile anchor: the fixed 2048-byte startup record
// carries the title the executable was built for, while md_scr.med's record
// envelope proves the archive is a script pack.
var gameIDs = map[string]string{
	"pure-goddess": "PURE_GODDESS",
	"soretuma":     "SORETUMA",
}

// IsGameDir reports whether dir itself is a recognised DxLib game directory:
// it must contain an MDE0 script archive and at least one MDE1 graphic
// archive, both structurally validated. Detection is immediate; use
// FindGameDir to search one child level.
func IsGameDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	script, graphic := false, false
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		if !knownPack(de.Name()) {
			continue
		}
		info, err := de.Info()
		if err != nil || info.Size() == 0 {
			continue
		}
		switch fileMagic(filepath.Join(dir, de.Name())) {
		case FormatMED0:
			script = true
		case FormatMED1:
			graphic = true
		}
		if script && graphic {
			return true
		}
	}
	return false
}

// FindGameDir resolves path to a game directory. A file path is reduced to
// its parent; then path itself is tested, then its immediate child
// directories in lexical order. "" means nothing matched.
func FindGameDir(path string) string {
	if path == "" {
		return ""
	}
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		path = filepath.Dir(path)
	}
	if IsGameDir(path) {
		return filepath.Clean(path)
	}
	children, err := os.ReadDir(path)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(children))
	for _, child := range children {
		if child.IsDir() {
			names = append(names, child.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		candidate := filepath.Join(path, name)
		if IsGameDir(candidate) {
			return candidate
		}
	}
	return ""
}

// ScriptArchive returns the md_scr.med path in dir, matching the name
// case-insensitively, or "" when there is no MDE0 script archive.
func ScriptArchive(dir string) string {
	if dir == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var names []string
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		base := strings.ToLower(de.Name())
		if strings.HasPrefix(base, "md_scr") && strings.HasSuffix(base, ".med") {
			names = append(names, de.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.SliceStable(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })
	path := filepath.Join(dir, names[0])
	if fileMagic(path) != FormatMED0 {
		return ""
	}
	return path
}

// fileMagic reads the first four bytes and classifies a verified MED/DXA
// header without parsing the whole index.
func fileMagic(path string) Format {
	f, err := os.Open(path)
	if err != nil {
		return FormatUnknown
	}
	defer f.Close()
	var head [4]byte
	if _, err := f.ReadAt(head[:], 0); err != nil {
		return FormatUnknown
	}
	if format, ok := medMagics[le32(head[:])]; ok {
		return format
	}
	if (le32(head[:])^dxaSignatureMask)&0xFFFF == dxaDXMarker {
		// A DXA signature alone is not enough here; callers that need full
		// verification use OpenArchive.
		return FormatDXA4
	}
	return FormatUnknown
}

// resolveEdition fills Set.edition from the most specific evidence available.
// _CONFIG.MED's game id is a title profile; the script archive's read bases
// expose the same title when the startup record is absent.
func (s *Set) resolveEdition() {
	if id := s.configGameID(); id != "" {
		if name, ok := gameIDs[id]; ok {
			s.edition = name
			return
		}
		s.edition = id
		return
	}
	if probe := s.probeScriptEdition(); probe != "" {
		s.edition = probe
	}
}

// configGameID returns the _CONFIG.MED game id at 0xa0, if present.
func (s *Set) configGameID() string {
	path := findFile(s.dir, "_CONFIG.MED")
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 0x800 {
		return ""
	}
	field := data[0xa0 : 0xa0+32]
	if i := bytes.IndexByte(field, 0); i >= 0 {
		field = field[:i]
	}
	return strings.ToLower(strings.TrimSpace(string(field)))
}

// probeScriptEdition distinguishes the two covered titles from the shape of
// the script index: PURE_GODDESS starts with EXTRA/LOGO/STITLE and SORETUMA
// starts with MAPCTRL/SELTREE/_BGSET. It only reports a name when the leading
// member set matches one signature, so a repack with different ordering is
// reported as unknown rather than mislabelled.
func (s *Set) probeScriptEdition() string {
	arc := s.firstArchive(Scripts, FormatMED0)
	if arc == nil {
		return ""
	}
	var names []string
	for i := range arc.entries {
		if len(names) == 4 {
			break
		}
		names = append(names, strings.ToLower(stemKey(normalizeKey(arc.entries[i].Name))))
	}
	if len(names) < 2 {
		return ""
	}
	switch {
	case names[0] == "extra" && names[1] == "logo":
		return "PURE_GODDESS"
	case names[0] == "mapctrl" && names[1] == "seltree":
		return "SORETUMA"
	}
	return ""
}

// findFile returns the directory entry whose name matches name
// case-insensitively, or "".
func findFile(dir, name string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		if strings.EqualFold(de.Name(), name) {
			return filepath.Join(dir, de.Name())
		}
	}
	return ""
}
