package fileops

import (
	"container/list"
	"strings"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core/textcodec"
)

// Read-ahead / learned-cache parity (ScnVm.ReadAhead.cpp, ScnVm.Files.cpp
// ReadScriptFile/Kept), implemented synchronously.
//
// Why synchronous is equivalent: native reader threads only change *when*
// a file's bytes are ready, never the bytes or the order scripts observe
// them in. So this port runs the same state machine on the script thread:
// learning a scenario (.TXT) records the media it names in order, the next
// few are read into the file cache ahead of their use, and later reads hit
// that cache in the same order. The only difference is timing — unpack time
// moves from background threads onto the script thread (a hitch at scene
// starts instead of overlapped work) — which no opcode can observe except
// through 00CF polling, and a synchronous 00CE always answers "done".
//
// Bounds mirror native defaults: a 64 MiB LRU file cache, no single entry
// or ahead file over half of it, six files ahead (scanning at most 24 past
// the current position), and shared files named by three or more scenarios
// up to the smaller of 96 MiB and a quarter of the cache.
//
// Approximation: native ReadShared scans every archive scenario on a
// reader thread before first use. Scanning them all synchronously would
// stall the first frame, so shared counting here is incremental over the
// scenarios actually learned, prefetched when the third distinct scenario
// names a file. Availability is later than native's, the bytes are not.
// Likewise the Go Host merges archive and loose reads behind ReadFile, so
// a loose hit reaching readScriptFile is kept and learned where native
// returns its separate loose fallback uncached; same bytes, only the
// retention differs.

const (
	fileCacheBytes   = int64(64) << 20
	aheadFiles       = 6
	sharedScenarios  = 3
	sharedMaxBytes   = int64(96) << 20
)

// cacheEntry is one Kept file in the LRU list.
type cacheEntry struct {
	key  string // folded name
	data []byte
}

// readaheadState is the per-Machine learned/read-ahead state: the file
// cache, the current scenario's media order, the ahead marks, the
// skipped-sound suppression counts and the shared-file tallies.
type readaheadState struct {
	cache      map[string]*list.Element
	order      *list.List // front = most recently used, cacheEntry values
	cacheBytes int64

	ahead map[string]int64 // folded name -> size, files taken ahead

	scenarioName  string // folded name of the scenario being learned from
	scenarioFiles []string
	scenarioSizes []int64 // parallel to scenarioFiles, from the archive index
	scenarioOrder map[string]int

	soundsPassed map[string]int // folded folder -> sounds passed unread

	sharedCounts map[string]int // folded name -> distinct scenarios naming it
	sharedDone   map[string]bool
	sharedBytes  int64
}

func (ah *readaheadState) init() {
	if ah.cache != nil {
		return
	}
	ah.cache = make(map[string]*list.Element)
	ah.order = list.New()
	ah.ahead = make(map[string]int64)
	ah.scenarioOrder = make(map[string]int)
	ah.soundsPassed = make(map[string]int)
	ah.sharedCounts = make(map[string]int)
	ah.sharedDone = make(map[string]bool)
}

func (ah *readaheadState) reset() {
	ah.init()
	clear(ah.cache)
	ah.order.Init()
	ah.cacheBytes = 0
	clear(ah.ahead)
	ah.scenarioName = ""
	ah.scenarioFiles = nil
	ah.scenarioSizes = nil
	clear(ah.scenarioOrder)
	clear(ah.soundsPassed)
	clear(ah.sharedCounts)
	clear(ah.sharedDone)
	ah.sharedBytes = 0
}

// cacheLookup finds name in the file cache. The exact-name probe first
// keeps the common already-folded hit allocation-free; the folded probe
// only allocates on that miss.
func (ah *readaheadState) cacheLookup(name string) (*list.Element, bool) {
	if ah.cache == nil {
		return nil, false
	}
	if el, ok := ah.cache[name]; ok {
		return el, true
	}
	key := fold(name)
	if key == name {
		return nil, false
	}
	el, ok := ah.cache[key]
	return el, ok
}

// kept is ScnVm::Kept minus translation-table application (the Go port
// leaves that to the session layer): cache data LRU under the 64 MiB
// bound, refusing entries over half of it and duplicates.
func (fs *fileState) kept(name string, data []byte) {
	ah := &fs.ahead
	ah.init()
	if int64(len(data)) > fileCacheBytes/2 {
		return
	}
	key := fold(name)
	if _, exists := ah.cache[key]; exists {
		return
	}
	ah.cache[key] = ah.order.PushFront(&cacheEntry{key: key, data: data})
	ah.cacheBytes += int64(len(data))
	for ah.cacheBytes > fileCacheBytes && ah.order.Len() > 0 {
		back := ah.order.Back()
		entry := back.Value.(*cacheEntry)
		ah.order.Remove(back)
		delete(ah.cache, entry.key)
		ah.cacheBytes -= int64(len(entry.data))
	}
}

// forgetKept is ScnVm::ForgetKept(): the whole file cache goes (a mount
// change may make a kept name resolve to another archive's copy).
func (fs *fileState) forgetKept() {
	ah := &fs.ahead
	ah.init()
	clear(ah.cache)
	ah.order.Init()
	ah.cacheBytes = 0
}

// archiveIndexSize answers from the archive index only, as native
// ArchiveFileSize does. Without an index-backed Host there is no size to
// learn from, so learning/prefetch stays off instead of reading files
// just to measure them.
func (fs *fileState) archiveIndexSize(m *runtime.Machine, name string) (int64, bool) {
	if sizer, ok := m.Host().(archiveSizeHost); ok {
		return sizer.ArchiveFileSize(name)
	}
	return 0, false
}

// learnScenario is ScnVm::LearnScenario: record, in order, the pictures
// and sounds a newly read scenario names (deduplicated, archive-resident,
// cacheable size), drop ahead marks that are not part of this scenario,
// prefetch shared files, then start ahead from its first file. Re-reading
// the scenario already learned is a no-op here.
func (fs *fileState) learnScenario(m *runtime.Machine, name string, data []byte) {
	ah := &fs.ahead
	ah.init()
	key := fold(name)
	if key == "" || key == ah.scenarioName {
		return
	}
	ah.scenarioName = key
	ah.scenarioFiles = ah.scenarioFiles[:0]
	ah.scenarioSizes = ah.scenarioSizes[:0]
	clear(ah.scenarioOrder)
	for _, file := range mediaNames(textcodec.DecodeCP932(data)) {
		fileKey := fold(file)
		if _, dup := ah.scenarioOrder[fileKey]; dup {
			continue
		}
		size, ok := fs.archiveIndexSize(m, file)
		if !ok || size > fileCacheBytes/2 {
			continue
		}
		ah.scenarioOrder[fileKey] = len(ah.scenarioFiles)
		ah.scenarioFiles = append(ah.scenarioFiles, file)
		ah.scenarioSizes = append(ah.scenarioSizes, size)
	}
	for aheadKey := range ah.ahead {
		if _, ok := ah.scenarioOrder[aheadKey]; !ok {
			delete(ah.ahead, aheadKey)
		}
	}
	fs.prefetchShared(m)
	fs.startAhead(m, 0)
}

// prefetchShared is the synchronous stand-in for ReadShared: a file named
// by three distinct learned scenarios is read into the cache once, under
// the native shared byte budget.
func (fs *fileState) prefetchShared(m *runtime.Machine) {
	ah := &fs.ahead
	budget := sharedMaxBytes
	if quarter := fileCacheBytes / 4; quarter < budget {
		budget = quarter
	}
	for i, file := range ah.scenarioFiles {
		key := fold(file)
		ah.sharedCounts[key]++
		if ah.sharedCounts[key] < sharedScenarios || ah.sharedDone[key] {
			continue
		}
		ah.sharedDone[key] = true
		size := ah.scenarioSizes[i]
		if size > fileCacheBytes/2 || ah.sharedBytes+size > budget {
			continue
		}
		if _, hit := ah.cacheLookup(file); hit {
			continue
		}
		if _, marked := ah.ahead[key]; marked {
			continue
		}
		if data, cacheable, ok := fs.readArchiveFile(m, file); ok {
			if cacheable {
				fs.kept(file, data)
			}
			ah.sharedBytes += size
		}
	}
}

// readAheadAfter is ScnVm::ReadAheadAfter: reading a named file advances
// the ahead window past it (and clears its folder's skipped-sound count).
func (fs *fileState) readAheadAfter(m *runtime.Machine, name string) {
	ah := &fs.ahead
	at, ok := ah.scenarioOrder[fold(name)]
	if !ok {
		return
	}
	if isSoundName(name) {
		delete(ah.soundsPassed, folderOf(name))
	}
	fs.startAhead(m, at+1)
}

// startAhead is ScnVm::StartAhead made synchronous: expire ahead marks
// left behind the window (counting passed sounds), then read the next
// AheadFiles files into the cache, scanning at most four windows ahead
// and stopping when the outstanding ahead bytes would pass half the
// cache. Files a skipped folder suppresses are not read.
func (fs *fileState) startAhead(m *runtime.Machine, from int) {
	ah := &fs.ahead
	ah.init()
	for key := range ah.ahead {
		order, ok := ah.scenarioOrder[key]
		at := -1
		if ok {
			at = order
		}
		if at < from-aheadFiles {
			if ok && isSoundName(ah.scenarioFiles[order]) {
				ah.soundsPassed[folderOf(ah.scenarioFiles[order])]++
			}
			delete(ah.ahead, key)
		}
	}
	var waiting int64
	for _, size := range ah.ahead {
		waiting += size
	}
	last := from + 4*aheadFiles
	if last > len(ah.scenarioFiles) {
		last = len(ah.scenarioFiles)
	}
	taken := 0
	for k := from; taken < aheadFiles && k < last; k++ {
		name := ah.scenarioFiles[k]
		if ah.skippedSound(name) {
			continue
		}
		taken++
		key := fold(name)
		if _, hit := ah.cache[key]; hit {
			continue
		}
		if _, marked := ah.ahead[key]; marked {
			continue
		}
		size := ah.scenarioSizes[k]
		if waiting+size > fileCacheBytes/2 {
			break
		}
		waiting += size
		ah.ahead[key] = size
		if data, cacheable, ok := fs.readArchiveFile(m, name); ok {
			if cacheable {
				fs.kept(name, data)
			}
		} else {
			delete(ah.ahead, key)
			waiting -= size
		}
	}
}

// skippedSound reports whether a sound's folder has three passed sounds,
// so its remaining sounds wait until the scripts read one again.
func (ah *readaheadState) skippedSound(name string) bool {
	return isSoundName(name) && ah.soundsPassed[folderOf(name)] >= 3
}

// isSoundName mirrors IsSound: a .ogg or .wav media name.
func isSoundName(name string) bool {
	return hasSuffixFoldASCII(name, ".ogg") || hasSuffixFoldASCII(name, ".wav")
}

// folderOf mirrors FolderOf: the folded directory part of a media name.
func folderOf(name string) string {
	at := strings.LastIndexAny(name, "\\/")
	if at < 0 {
		return ""
	}
	return fold(name[:at])
}

func hasSuffixFoldASCII(text, suffix string) bool {
	if len(text) < len(suffix) {
		return false
	}
	tail := text[len(text)-len(suffix):]
	for i := 0; i < len(suffix); i++ {
		a, b := tail[i], suffix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func equalsFoldASCII(a, b string) bool {
	return len(a) == len(b) && hasSuffixFoldASCII(a, b)
}

func isNameCharByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || c == '-'
}

// codePointAtPort is the UTF-8 code point at text[at], as native
// CodePointAt decodes it.
func codePointAtPort(text string, at int) rune {
	b := text[at]
	n := 1
	var c rune
	switch {
	case b < 0x80:
		n = 1
		c = rune(b)
	case b < 0xE0:
		n = 2
		c = rune(b & 0x1F)
	case b < 0xF0:
		n = 3
		c = rune(b & 0x0F)
	default:
		n = 4
		c = rune(b & 0x07)
	}
	for k := 1; k < n && at+k < len(text); k++ {
		c = c<<6 | rune(text[at+k]&0x3F)
	}
	return c
}

// isWordCharPort mirrors IsWordChar: .NET \w over UTF-8 text, with the
// native Japanese punctuation/symbol exclusions.
func isWordCharPort(c rune) bool {
	if c < 0x80 {
		return isNameCharByte(byte(c)) && c != '-'
	}
	if c == 0x3005 || c == 0x3006 {
		return true
	}
	if (c >= 0x3000 && c <= 0x303F) || (c >= 0x2000 && c <= 0x206F) || c == 0x30FB ||
		(c >= 0xFF01 && c <= 0xFF0F) || (c >= 0xFF1A && c <= 0xFF20) ||
		(c >= 0xFF3B && c <= 0xFF40) || (c >= 0xFF5B && c <= 0xFF65) || c == 0xA0 ||
		(c >= 0x2190 && c <= 0x2BFF) || (c >= 0x25A0 && c <= 0x27BF) {
		return false
	}
	return true
}

// mediaNames is ScnVm.ReadAhead's MediaNames: the .s25/.ogg/.wav names in
// decoded scenario text, in the order they come, each a run of name
// characters (with backslash-separated segments) ending at a word boundary.
func mediaNames(text string) []string {
	var names []string
	for at := 0; at < len(text); {
		if !isNameCharByte(text[at]) || (at > 0 && isNameCharByte(text[at-1])) {
			at++
			continue
		}
		end := at
		for end < len(text) && isNameCharByte(text[end]) {
			end++
		}
		for end+1 < len(text) && text[end] == '\\' && isNameCharByte(text[end+1]) {
			end++
			for end < len(text) && isNameCharByte(text[end]) {
				end++
			}
		}
		found := false
		if end+4 <= len(text) && text[end] == '.' {
			ext := text[end+1 : end+4]
			if equalsFoldASCII(ext, "s25") || equalsFoldASCII(ext, "ogg") || equalsFoldASCII(ext, "wav") {
				found = end+4 == len(text) || !isWordCharPort(codePointAtPort(text, end+4))
			}
		}
		if found {
			names = append(names, text[at:end+4])
			at = end + 4
		} else {
			at++
		}
	}
	return names
}
