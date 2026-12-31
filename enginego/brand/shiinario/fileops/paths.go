package fileops

import (
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/shiinario/gaiji"
	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core/textcodec"
)

// translationFolder is the engine's translation folder prefix, with the
// Windows separator the script-side names use.
const translationFolder = "translation\\"

// archiveSizeHost is the optional extension a Host may implement to answer a
// file's unpacked archive size from the archive index instead of reading it.
// The runtime Host interface does not require it.
type archiveSizeHost interface {
	ArchiveFileSize(name string) (int64, bool)
}

// archiveMemberSizeHost is the optional extension for op_0113: the size of a
// file specifically inside the named archive. The runtime Host interface does
// not require it either.
type archiveMemberSizeHost interface {
	ArchiveFileSizeIn(archive, name string) (int64, bool)
}

// normalized returns text as UTF-8. Runtime strings are usually UTF-8 after
// opcode decoding, while older tables and loose game files carry raw CP932;
// the same heuristic as the session's decodeScriptPath keeps valid UTF-8 and
// decodes only malformed byte sequences.
func normalized(text string) string {
	if utf8.ValidString(text) {
		return text
	}
	return textcodec.DecodeCP932([]byte(text))
}

// fold is OpenShiina's SjisFold: CP932 to UTF-8, then Text::FoldCase.
func fold(text string) string { return game.FoldCase(normalized(text)) }

func equalFoldText(a, b string) bool { return fold(a) == fold(b) }

func startsWithFold(text, prefix string) bool {
	t, p := fold(text), fold(prefix)
	return len(t) >= len(p) && t[:len(p)] == p
}

func endsWithFold(text, suffix string) bool {
	t, s := fold(text), fold(suffix)
	return len(t) >= len(s) && t[len(t)-len(s):] == s
}

// isLead reports a Shift-JIS lead byte. ASCII separators never occur as a
// trail byte, so the same scan also finds path separators in UTF-8 text.
func isLead(b byte) bool { return (b >= 0x81 && b <= 0x9F) || (b >= 0xE0 && b <= 0xFC) }

// sjisFind returns the index of c at or after from, skipping trail bytes. It
// mirrors ScnVm::SjisFind and returns -1 when c is not there.
func sjisFind(text string, c byte, from int) int {
	for at := 0; at < len(text); {
		step := 1
		if isLead(text[at]) && at+1 < len(text) {
			step = 2
		}
		if at >= from && text[at] == c {
			return at
		}
		at += step
	}
	return -1
}

// sjisFindLast mirrors ScnVm::SjisFindLast.
func sjisFindLast(text string, c byte) int {
	found := -1
	for at := 0; at < len(text); {
		step := 1
		if isLead(text[at]) && at+1 < len(text) {
			step = 2
		}
		if text[at] == c {
			found = at
		}
		at += step
	}
	return found
}

// lastSeparator mirrors LastIndexOfAny(['\\', '/']) over decoded characters.
func lastSeparator(path string) int {
	a := sjisFindLast(path, '\\')
	b := sjisFindLast(path, '/')
	if a < 0 {
		return b
	}
	if b < 0 {
		return a
	}
	if a > b {
		return a
	}
	return b
}

// sjisTrim mirrors ScnVm::SjisTrim: ASCII white space and the ideographic
// space 81 40, walking characters so a trail byte is never taken for a space.
func sjisTrim(text string) string {
	white := func(at int) (int, bool) {
		b := text[at]
		if b == ' ' || (b >= 0x09 && b <= 0x0D) {
			return 1, true
		}
		if b == 0x81 && at+1 < len(text) && text[at+1] == 0x40 {
			return 2, true
		}
		return 0, false
	}
	start := 0
	for start < len(text) {
		n, ok := white(start)
		if !ok {
			break
		}
		start += n
	}
	end, at := start, start
	for at < len(text) {
		n := 1
		if isLead(text[at]) && at+1 < len(text) {
			n = 2
		}
		if _, ok := white(at); !ok {
			end = at + n
		}
		at += n
	}
	return text[start:end]
}

// slashes replaces '/' with '\\', skipping double-byte characters.
func slashes(path string) string {
	out := []byte(path)
	for at := 0; at < len(out); at++ {
		if isLead(out[at]) && at+1 < len(out) {
			at++
			continue
		}
		if out[at] == '/' {
			out[at] = '\\'
		}
	}
	return string(out)
}

// trimEndSeparators mirrors ScnVm::TrimEndSeparators.
func trimEndSeparators(path string) string {
	for len(path) > 0 && (path[len(path)-1] == '\\' || path[len(path)-1] == '/') {
		last := lastSeparator(path)
		if last != len(path)-1 {
			break
		}
		path = path[:len(path)-1]
	}
	return path
}

// folderMade is ScnVm::FolderMade: a folder kernel32!CreateDirectoryA made in
// the game folder is a save folder from then on. Paths elsewhere and paths
// with ".." are ignored, and a repeat is kept only once (case-insensitively).
func (fs *fileState) folderMade(path string) {
	folder := trimEndSeparators(slashes(path))
	if folder == "" || sjisFind(folder, ':', 0) >= 0 || folder[0] == '\\' {
		return
	}
	start := 0
	for start <= len(folder) {
		end := sjisFind(folder, '\\', start)
		part := folder[start:]
		if end >= 0 {
			part = folder[start:end]
		}
		if part == ".." {
			return
		}
		if end < 0 {
			break
		}
		start = end + 1
	}
	for _, made := range fs.madeFolders {
		if equalFoldText(made, folder) {
			return
		}
	}
	fs.madeFolders = append(fs.madeFolders, folder)
}

// inMadeFolder is ScnVm::InMadeFolder.
func (fs *fileState) inMadeFolder(path string, folderItself bool) bool {
	p := slashes(path)
	for _, folder := range fs.madeFolders {
		if folderItself {
			if equalFoldText(trimEndSeparators(p), folder) {
				return true
			}
		} else if startsWithFold(p, folder+"\\") {
			return true
		}
	}
	return false
}

// resolvePath is ScnVm::ResolvePath. The returned name is a save name when
// save is true, otherwise the game-relative name. ok is false for a full path
// elsewhere whose base name is not a game file.
func (fs *fileState) resolvePath(m *runtime.Machine, path string) (save bool, name string, ok bool) {
	data := m.DataPath()
	name = path
	if separator := lastSeparator(path); separator >= 0 {
		name = path[separator+1:]
	}
	if startsWithFold(path, data) || fs.inMadeFolder(path, false) {
		return true, name, true
	}
	// A full path elsewhere: not found, but for a file of the archives by its
	// name alone (the engine finds archive files by name alone).
	if sjisFind(path, ':', 0) >= 0 {
		if name != "" && fs.archiveFileExists(m, name) {
			return false, name, true
		}
		return false, "", false
	}
	return false, path, true
}

// archiveFileExists checks the archives by base name. The Host contract has
// no archive-only size call, so an extending Host is used when it provides
// one and ReadFile otherwise (archive first, loose folder second).
func (fs *fileState) archiveFileExists(m *runtime.Machine, name string) bool {
	if sizer, ok := m.Host().(archiveSizeHost); ok {
		_, found := sizer.ArchiveFileSize(name)
		return found
	}
	_, found := m.Host().ReadFile(name)
	return found
}

// translationByFileName is ScnVm::TranslationByFileName: translation\<base>.
func translationByFileName(name string) (string, bool) {
	at := lastSeparator(name)
	if at < 0 {
		return "", false
	}
	return translationFolder + name[at+1:], true
}

// translationFileSize is ScnVm::TranslationFileSize.
func (fs *fileState) translationFileSize(m *runtime.Machine, name string) (int64, bool) {
	if size, ok := m.Host().LooseFileSize(translationFolder + name); ok {
		return size, true
	}
	if plain, ok := translationByFileName(name); ok {
		if size, ok := m.Host().LooseFileSize(plain); ok {
			return size, true
		}
	}
	return 0, false
}

// readArchiveFile is ScnVm::ReadArchiveFile: translation folder first, then
// the archives and the game folder through the Host. The middle result
// reports whether the bytes may enter the kept cache: native keeps
// archive and translation-folder reads, but its loose game-folder fallback
// is re-read from disk every time (a patch dropped mid-session must be
// seen). When the Host exposes the archive index, a name absent from it
// can only have come from that loose fallback.
func (fs *fileState) readArchiveFile(m *runtime.Machine, name string) ([]byte, bool, bool) {
	if data, ok := m.Host().ReadLooseFile(translationFolder + name); ok {
		return data, true, true
	}
	if plain, ok := translationByFileName(name); ok {
		if data, ok := m.Host().ReadLooseFile(plain); ok {
			return data, true, true
		}
	}
	data, ok := m.Host().ReadFile(name)
	if !ok {
		return nil, false, false
	}
	cacheable := true
	if sizer, hasSizer := m.Host().(archiveSizeHost); hasSizer {
		if _, found := sizer.ArchiveFileSize(name); !found {
			cacheable = false
		}
	}
	return data, cacheable, true
}

// translateScriptFile applies scenario tables before encoding BOM-marked text
// as CP932 and gaiji. The SCN parser and lookahead both see the same bytes.
func (fs *fileState) translateScriptFile(m *runtime.Machine, name string, data []byte) []byte {
	if !endsWithFold(name, ".txt") || len(data) == 0 {
		return data
	}
	if gaiji.HasBOM(data) {
		return m.Gaiji().Scenario(data)
	}
	if fs.translations == nil {
		fs.translations = game.NewTranslationStore(func(file string) ([]byte, bool) {
			return m.Host().ReadLooseFile(translationFolder + file)
		})
	}
	if tables := fs.translations.Tables(); tables != nil {
		base := name[lastSeparator(name)+1:]
		if translated, ok := tables.Apply(base, data); ok {
			return m.Gaiji().Scenario(translated)
		}
	}
	return data
}

func (fs *fileState) moduleFileBytes(m *runtime.Machine, name string) ([]byte, bool) {
	if fs.moduleFile == "" || !equalFoldText(name, fs.moduleFile) {
		return nil, false
	}
	if !fs.moduleLooked {
		fs.moduleLooked = true
		if host, ok := m.Host().(interface{ ExecutableCopy(string) ([]byte, bool) }); ok {
			fs.moduleCopy, fs.moduleFound = host.ExecutableCopy(fs.moduleFile)
		}
	}
	return fs.moduleCopy, fs.moduleFound
}

// readScriptFile is ScnVm::ReadScriptFile with
// the read-ahead made synchronous (readahead.go): a resolved save name
// comes from the save folder and bypasses the cache, as native does;
// anything else is served from the kept-file cache when present, else
// read from the translation folder, the archives or the game folder
// through readArchiveFile. Hits advance the read-ahead window and a .TXT
// hit or read (re)learns its scenario; fresh archive reads are kept after
// translation-table application (translateScriptFile), as native Kept does.
func (fs *fileState) readScriptFile(m *runtime.Machine, path string) ([]byte, bool) {
	save, name, ok := fs.resolvePath(m, path)
	if !ok {
		return nil, false
	}
	if save {
		return m.Host().ReadSaveFile(name)
	}
	if data, ok := fs.moduleFileBytes(m, name); ok {
		return data, true
	}
	if epoch := m.Gaiji().Epoch(); epoch != fs.gaijiEpoch {
		// Kept .TXT files hold already encoded gaiji cells from the previous
		// assignment. Rebuild these reads before returning any stale codes.
		fs.ahead.reset()
		fs.gaijiEpoch = epoch
	}
	if el, hit := fs.ahead.cacheLookup(name); hit {
		fs.ahead.order.MoveToFront(el)
		entry := el.Value.(*cacheEntry)
		// Consume the ahead mark as native TakeAheadRead does on its take
		// path: a prefetched sound the scripts actually read must not later
		// be counted as passed unread when its mark expires.
		delete(fs.ahead.ahead, entry.key)
		data := entry.data
		fs.readAheadAfter(m, name)
		if endsWithFold(name, ".txt") {
			fs.learnScenario(m, name, data)
		}
		return data, true
	}
	// Native takes a shared/ahead read here; the synchronous ahead reads
	// already landed in the cache above, so only the ahead mark is taken
	// and the archive read below produces the same bytes.
	delete(fs.ahead.ahead, fold(name))
	data, cacheable, ok := fs.readArchiveFile(m, name)
	if !ok {
		return nil, false
	}
	fs.readAheadAfter(m, name)
	if cacheable {
		data = fs.translateScriptFile(m, name, data)
		fs.kept(name, data)
		if endsWithFold(name, ".txt") {
			fs.learnScenario(m, name, data)
		}
	}
	return data, true
}

// archiveSize returns the unpacked size of a game file. A Host that exposes
// the archive index answers without reading; otherwise the Host's ReadFile
// (archive first, loose folder second) is read and measured, matching the
// engine's archive-first order.
func (fs *fileState) archiveSize(m *runtime.Machine, name string) (int64, bool) {
	if sizer, ok := m.Host().(archiveSizeHost); ok {
		if size, found := sizer.ArchiveFileSize(name); found {
			return size, true
		}
		return m.Host().LooseFileSize(name)
	}
	if data, ok := m.Host().ReadFile(name); ok {
		return int64(len(data)), true
	}
	if size, ok := m.Host().LooseFileSize(name); ok {
		return size, true
	}
	return 0, false
}

// scriptFileSize is ScnVm::ScriptFileSize. A translated .TXT is read so its
// translated length is answered. The original executable copy must return
// the same size the script's following ReadFile call will see.
func (fs *fileState) scriptFileSize(m *runtime.Machine, path string) (int64, bool) {
	save, name, ok := fs.resolvePath(m, path)
	if !ok {
		return 0, false
	}
	if save {
		data, ok := m.Host().ReadSaveFile(name)
		if !ok {
			return 0, false
		}
		return int64(len(data)), true
	}
	if data, ok := fs.moduleFileBytes(m, name); ok {
		return int64(len(data)), true
	}
	if endsWithFold(name, ".txt") {
		data, ok := fs.readScriptFile(m, path)
		if !ok {
			return 0, false
		}
		return int64(len(data)), true
	}
	if _, translated := fs.translationFileSize(m, name); translated {
		data, ok := fs.readScriptFile(m, path)
		if !ok {
			return 0, false
		}
		return int64(len(data)), true
	}
	return fs.archiveSize(m, name)
}

// isSaveFolder is ScnVm::IsSaveFolder: the save folder, a folder in it, or a
// folder a script created. A name containing '.' is a file, not a folder.
func (fs *fileState) isSaveFolder(m *runtime.Machine, path string) bool {
	if fs.inMadeFolder(path, true) {
		return true
	}
	folder := fold(trimEndSeparators(m.DataPath()))
	p := fold(path)
	if !strings.HasPrefix(p, folder) {
		return false
	}
	rest := trimEndSeparators(p[len(folder):])
	if rest == "" {
		return true
	}
	if rest[0] != '\\' && rest[0] != '/' {
		return false
	}
	name := rest
	if last := lastSeparator(rest); last >= 0 {
		name = rest[last+1:]
	}
	return sjisFind(name, '.', 0) < 0
}

// writesEnabled reads the live 0xAA82 flag so restoring a snapshot can
// also restore the previous state of the file-write switch.
func (fs *fileState) writesEnabled(m *runtime.Machine) bool {
	return m.FileWritesEnabled() || !m.Opcodes().HasLayout(0xAA82)
}

// writeScriptFile is ScnVm::WriteScriptFile. With writes switched off the
// engine reports success and writes nothing. A resolved save path writes the
// base name; a bare file name also goes to the save folder, while a path with
// a separator or drive letter is refused.
func (fs *fileState) writeScriptFile(m *runtime.Machine, path string, data []byte) bool {
	if !fs.writesEnabled(m) {
		return true
	}
	save, name, ok := fs.resolvePath(m, path)
	if !ok || !save {
		if path == "" || strings.ContainsAny(path, "\\/:") {
			return false
		}
		_ = m.Host().WriteSaveFile(path, data)
		return true
	}
	_ = m.Host().WriteSaveFile(name, data)
	return true
}
