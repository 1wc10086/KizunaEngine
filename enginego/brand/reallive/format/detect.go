package format

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RealLive installation detection, ported from siglus_rs engine-detect.
//
// AVG32 and RealLive both read Gameexe.ini and SEEN.TXT, so the file names
// alone cannot decide the engine: AVG32's archive starts with "PACL" and its
// loose scenes with "TPC32", while RealLive's archive is a 10 000-entry table
// of scenarios whose header starts with 0x1d0 (or 0x1cc for AVG2000). The
// library scan uses this probe before the AVG32 one.

// RealLive header sizes: RealLive (0x1d0) and its AVG2000 predecessor
// (0x1cc).
var realLiveHeaderSizes = [2]uint32{0x1d0, 0x1cc}

// FindGameDir reports whether root is (or contains) a RealLive game and
// returns the directory holding the data files.
func FindGameDir(root string) (string, bool) {
	for _, candidate := range []string{root, filepath.Join(root, "setupdata", "gamedata")} {
		if !dirExists(candidate) {
			continue
		}
		ini, ok := findFileFold(candidate, "Gameexe.ini")
		if !ok {
			continue
		}
		gameexe, err := OpenGameexe(ini, Sjis)
		if err != nil {
			continue
		}
		if _, ok := findSeenArchive(candidate, gameexe); ok {
			return candidate, true
		}
	}
	return "", false
}

// FindSeenArchive locates the scenario archive (or the first loose scene)
// of a RealLive installation. The library scan uses it as the script path.
func FindSeenArchive(root string) (string, bool) {
	ini, ok := findFileFold(root, "Gameexe.ini")
	if !ok {
		return "", false
	}
	gameexe, err := OpenGameexe(ini, Sjis)
	if err != nil {
		return "", false
	}
	return findSeenArchive(root, gameexe)
}

// FindConfigFile locates Gameexe.ini in a directory (case-insensitive).
func FindConfigFile(root string) (string, bool) { return findFileFold(root, "Gameexe.ini") }

// findSeenArchive locates SEEN.TXT through #FOLDNAME.TXT, falling back to
// the game root and DAT/.
func findSeenArchive(root string, gameexe *Gameexe) (string, bool) {
	type location struct{ dir, file string }
	var locations []location
	if folder, ok := gameexe.Str("FOLDNAME.TXT"); ok {
		file := "SEEN.TXT"
		if entry, ok := gameexe.Get("FOLDNAME.TXT"); ok {
			if names := entry.Strs(); len(names) >= 2 && names[1] != "" {
				file = names[1]
			}
		}
		locations = append(locations, location{resolveDirFold(root, folder), file})
		locations = append(locations, location{root, file})
	}
	locations = append(locations,
		location{root, "SEEN.TXT"},
		location{filepath.Join(root, "DAT"), "SEEN.TXT"},
	)
	for _, loc := range locations {
		if path, ok := findFileFold(loc.dir, loc.file); ok && isRealLiveArchive(path) {
			return path, true
		}
	}
	// Loose scenarios (no archive): SEEN####.TXT with a RealLive header.
	for _, dir := range []string{root, filepath.Join(root, "DAT")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if !entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if isLooseSceneName(name) && isRealLiveScenario(filepath.Join(dir, name)) {
				return filepath.Join(dir, name), true
			}
		}
	}
	return "", false
}

// isLooseSceneName recognizes SEEN followed by four digits and .TXT.
func isLooseSceneName(name string) bool {
	upper := strings.ToUpper(name)
	if len(upper) != 12 || !strings.HasPrefix(upper, "SEEN") || !strings.HasSuffix(upper, ".TXT") {
		return false
	}
	for i := 4; i < 8; i++ {
		if upper[i] < '0' || upper[i] > '9' {
			return false
		}
	}
	return true
}

// isRealLiveArchive verifies that the first table entry points at a
// RealLive scenario header. An empty table is not evidence.
func isRealLiveArchive(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var toc [tocEntries * 8]byte
	if n, _ := file.Read(toc[:]); n < 8 {
		return false
	}
	for index := 0; index < tocEntries; index++ {
		at := index * 8
		offset := int(leU32(toc[at:]))
		length := int(leU32(toc[at+4:]))
		if offset == 0 {
			continue
		}
		if length < 4 {
			return false
		}
		if _, err := file.Seek(int64(offset), 0); err != nil {
			return false
		}
		var head [4]byte
		if _, err := file.Read(head[:]); err != nil {
			return false
		}
		return isRealLiveHeader(head[:])
	}
	return false
}

func isRealLiveScenario(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	var head [4]byte
	if _, err := file.Read(head[:]); err != nil {
		return false
	}
	return isRealLiveHeader(head[:])
}

func isRealLiveHeader(head []byte) bool {
	if len(head) < 4 {
		return false
	}
	value := leU32(head)
	for _, size := range realLiveHeaderSizes {
		if value == size {
			return true
		}
	}
	return false
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// findFileFold finds a file by case-insensitive name in one directory.
func findFileFold(dir, name string) (string, bool) {
	wanted := strings.ToLower(name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.ToLower(entry.Name()) == wanted {
			return filepath.Join(dir, entry.Name()), true
		}
	}
	return "", false
}

// resolveDirFold resolves a configured directory, trying the literal name
// first and then a case-insensitive match (Windows paths are written with
// the installer's casing).
func resolveDirFold(root, name string) string {
	if name == "" {
		return root
	}
	direct := filepath.Join(root, name)
	if dirExists(direct) {
		return direct
	}
	current := root
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == "" || part == "." {
			continue
		}
		entries, err := os.ReadDir(current)
		if err != nil {
			return direct
		}
		matched := ""
		for _, entry := range entries {
			if entry.IsDir() && strings.EqualFold(entry.Name(), part) {
				matched = entry.Name()
				break
			}
		}
		if matched == "" {
			return direct
		}
		current = filepath.Join(current, matched)
	}
	return current
}
