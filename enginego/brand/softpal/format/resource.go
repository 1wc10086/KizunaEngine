package format

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AssetSourceKind distinguishes loose files from PAC-backed assets.
type AssetSourceKind int

const (
	AssetSourceLoose AssetSourceKind = iota
	AssetSourcePac
)

// AssetSource records where a LoadedAsset came from. LoosePath is set for
// loose files; PacPath and Key are set for PAC entries.
type AssetSource struct {
	Kind      AssetSourceKind
	LoosePath string
	PacPath   string
	Key       PacKey
}

// LoadedAsset is one asset read through a ResourceManager.
type LoadedAsset struct {
	Name   string
	Bytes  []byte
	Source AssetSource
}

// ResourceManager resolves PAL asset names against a game root using the
// search path list from ARCHIVE.DAT.
//
// Search order per path base: loose <root>/<base>/<name>, then
// <root>/<base>.pac. After all bases, the root itself is tried:
// <root>/<name>, then <root>.pac. With lastPathWins (newer PalSystemPathSet)
// the path list is searched in reverse, so the most recently registered base
// shadows older ones.
//
// Like the Rust version, ResourceManager is not safe for concurrent use and
// caches opened PAC files until SelectArchiveProfile or Close drops them.
type ResourceManager struct {
	root            string
	nls             Nls
	paths           []string
	pacs            map[string]*PacArchive
	languageArchive string
	lastPathWins    bool
}

// NewResourceManager creates an empty manager. Use Bootstrap (or
// BootstrapWithLanguage / BootstrapWithPathOrder) to load ARCHIVE.DAT.
func NewResourceManager(root string, nls Nls) *ResourceManager {
	return &ResourceManager{
		root: root,
		nls:  nls,
		pacs: make(map[string]*PacArchive),
	}
}

// Bootstrap loads ARCHIVE.DAT profile 0 with no language archive list.
func Bootstrap(root string, nls Nls) (*ResourceManager, error) {
	return BootstrapWithLanguage(root, nls, "")
}

// BootstrapWithLanguage is Bootstrap plus a per-language archive list.
//
// Localized FHD releases ship ARCHIVE_CN.DAT / ARCHIVE_TC.DAT next to
// ARCHIVE.DAT. They name localized archives (system_cn, etc_cn, ...) that are
// meant to shadow the base archives, so the language list is added before the
// base list. An empty languageArchive means "none"; a missing list file is
// not an error, so single-language installs behave exactly like Bootstrap.
func BootstrapWithLanguage(root string, nls Nls, languageArchive string) (*ResourceManager, error) {
	return BootstrapWithPathOrder(root, nls, languageArchive, false)
}

// BootstrapWithPathOrder also selects the path precedence. Newer
// PalSystemPathSet prepends each path to its native linked list, which this
// models as lastPathWins: later registrations win and are searched first.
func BootstrapWithPathOrder(root string, nls Nls, languageArchive string, lastPathWins bool) (*ResourceManager, error) {
	manager := NewResourceManager(root, nls)
	manager.languageArchive = languageArchive
	manager.lastPathWins = lastPathWins
	if err := manager.SelectArchiveProfile(0); err != nil {
		_ = manager.Close()
		return nil, err
	}
	return manager, nil
}

// SelectArchiveProfile reloads ARCHIVE.DAT with a different comma-separated
// profile. Game.exe set_system_path clears the previous path list before
// reloading, so cached PAC files are dropped here as well.
func (m *ResourceManager) SelectArchiveProfile(profile int) error {
	m.paths = m.paths[:0]
	m.dropPacs()
	m.AddPath("data")

	archive, err := m.Open("archive.dat")
	if err != nil {
		if !IsAssetNotFound(err) {
			return err
		}
		key, kerr := MakePacKey("archive.dat", m.nls)
		if kerr != nil {
			return kerr
		}
		archive, err = m.tryOpenInBase("csv", "archive.dat", key)
		if err != nil {
			return err
		}
		if archive == nil {
			return &AssetError{Kind: AssetErrAssetNotFound, Name: "archive.dat"}
		}
	}

	paths, err := ParseArchiveDatProfile(archive.Bytes, m.nls, profile)
	if err != nil {
		return err
	}
	if m.languageArchive != "" && !m.lastPathWins {
		if _, err := m.AddArchivePaths(m.languageArchive); err != nil {
			return err
		}
	}
	for _, path := range paths {
		m.AddPath(path)
	}
	if m.languageArchive != "" && m.lastPathWins {
		if _, err := m.AddArchivePaths(m.languageArchive); err != nil {
			return err
		}
	}
	return nil
}

// LastPathWins reports the current path precedence mode.
func (m *ResourceManager) LastPathWins() bool { return m.lastPathWins }

// SetLastPathWins changes path precedence for future AddPath calls and opens.
func (m *ResourceManager) SetLastPathWins(enabled bool) { m.lastPathWins = enabled }

// AddArchivePaths appends every search path named by an archive*.dat list.
// It returns false when the list itself is absent (non-fatal).
func (m *ResourceManager) AddArchivePaths(listName string) (bool, error) {
	list, err := m.Open(listName)
	if err != nil {
		if IsAssetNotFound(err) {
			return false, nil
		}
		return false, err
	}
	paths, err := ParseArchiveDatPaths(list.Bytes, m.nls)
	if err != nil {
		return false, err
	}
	for _, path := range paths {
		m.AddPath(path)
	}
	return true, nil
}

// Root returns the game root directory.
func (m *ResourceManager) Root() string { return m.root }

// Nls returns the name encoding used for PAC keys.
func (m *ResourceManager) Nls() Nls { return m.nls }

// Paths returns the current search path list (read-only).
func (m *ResourceManager) Paths() []string { return m.paths }

// AddPath registers a search base (for example "data" or "system_cn").
// Duplicates are ignored unless lastPathWins is set, in which case a repeated
// registration moves to the end as the newest list node.
func (m *ResourceManager) AddPath(path string) {
	normalized := normalizeRelativePath(path)
	if normalized == "" {
		return
	}
	if m.lastPathWins {
		kept := m.paths[:0]
		for _, existing := range m.paths {
			if existing != normalized {
				kept = append(kept, existing)
			}
		}
		m.paths = append(kept, normalized)
		return
	}
	for _, existing := range m.paths {
		if existing == normalized {
			return
		}
	}
	m.paths = append(m.paths, normalized)
}

// PreloadPacs opens every existing <base>.pac for the current paths.
func (m *ResourceManager) PreloadPacs() error {
	for _, path := range m.paths {
		pacPath := m.pacPathForBase(path)
		if IsFile(pacPath) {
			if _, err := m.ensurePacLoaded(pacPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// Open resolves the visible copy, then reads its payload. Existence probes
// share this lookup so scripts can test large assets without allocating them.
func (m *ResourceManager) Open(name string) (*LoadedAsset, error) {
	location, err := m.find(name)
	if err != nil {
		return nil, err
	}
	return location.load(name)
}

// OpenStream allows media to be copied without materializing all its bytes.
// An archive stream borrows the manager's file until the stream is closed.
func (m *ResourceManager) OpenStream(name string) (io.ReadCloser, error) {
	loc, err := m.find(name)
	if err != nil {
		return nil, err
	}
	if loc.pac == nil {
		return os.Open(loc.loose)
	}
	reader := io.NewSectionReader(loc.pac.file, int64(loc.entry.DataOffset), int64(loc.entry.DataSize))
	return io.NopCloser(reader), nil
}

func (m *ResourceManager) Exists(name string) bool {
	_, err := m.find(name)
	return err == nil
}

type assetLocation struct {
	loose string
	pac   *PacArchive
	entry *PacEntry
}

func (loc assetLocation) load(name string) (*LoadedAsset, error) {
	var err error
	var data []byte
	if loc.pac == nil {
		data, err = ReadAll(loc.loose)
	} else {
		data, err = loc.pac.ReadEntry(loc.entry)
	}
	if err != nil {
		return nil, err
	}
	source := AssetSource{Kind: AssetSourceLoose, LoosePath: loc.loose}
	if loc.pac != nil {
		source = AssetSource{Kind: AssetSourcePac, PacPath: loc.pac.Path(), Key: loc.entry.Key}
	}
	return &LoadedAsset{Name: name, Bytes: data, Source: source}, nil
}

func (m *ResourceManager) find(name string) (assetLocation, error) {
	key, err := MakePacKey(name, m.nls)
	if err != nil {
		return assetLocation{}, err
	}
	for i := range m.paths {
		index := i
		if m.lastPathWins {
			index = len(m.paths) - 1 - i
		}
		base := m.paths[index]
		loc, err := m.findLocation(m.loosePathForBase(base, name), m.pacPathForBase(base), key)
		if err != nil || loc.loose != "" || loc.entry != nil {
			return loc, err
		}
	}
	loc, err := m.findLocation(actualFilePath(joinPalPath(m.root, name)), appendPacExtension(m.root), key)
	if err != nil || loc.loose != "" || loc.entry != nil {
		return loc, err
	}
	return assetLocation{}, &AssetError{Kind: AssetErrAssetNotFound, Name: name}
}

// OpenDecrypting is Open plus the `$` payload transform for PAC-sourced data.
// Loose files are assumed to have been decrypted by the PAC unpacker already,
// matching the native pipeline.
func (m *ResourceManager) OpenDecrypting(name string) (*LoadedAsset, error) {
	asset, err := m.Open(name)
	if err != nil {
		return nil, err
	}
	if asset.Source.Kind == AssetSourcePac {
		if _, err := DecryptPalDollarFile(name, asset.Bytes); err != nil {
			return nil, err
		}
	}
	return asset, nil
}

// ListLoadedPacs returns the cached archives sorted by path for deterministic
// iteration (the Rust version exposed an unordered HashMap iterator).
func (m *ResourceManager) ListLoadedPacs() []*PacArchive {
	keys := make([]string, 0, len(m.pacs))
	for key := range m.pacs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]*PacArchive, 0, len(keys))
	for _, key := range keys {
		out = append(out, m.pacs[key])
	}
	return out
}

// Close releases every cached PAC file handle.
func (m *ResourceManager) Close() error {
	var firstErr error
	for _, pac := range m.pacs {
		if err := pac.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	m.pacs = make(map[string]*PacArchive)
	return firstErr
}

func (m *ResourceManager) dropPacs() {
	for _, pac := range m.pacs {
		_ = pac.Close()
	}
	m.pacs = make(map[string]*PacArchive)
}

func (m *ResourceManager) tryOpenInBase(base, name string, key PacKey) (*LoadedAsset, error) {
	loc, err := m.findLocation(m.loosePathForBase(base, name), m.pacPathForBase(base), key)
	if err != nil {
		return nil, err
	}
	if loc.loose != "" || loc.entry != nil {
		return loc.load(name)
	}
	return nil, nil
}

func (m *ResourceManager) findLocation(loose, pacPath string, key PacKey) (assetLocation, error) {
	if IsFile(loose) {
		return assetLocation{loose: loose}, nil
	}
	if !IsFile(pacPath) {
		return assetLocation{}, nil
	}
	pac, err := m.ensurePacLoaded(pacPath)
	if err != nil {
		return assetLocation{}, err
	}
	entry, err := pac.FindEntry(key)
	return assetLocation{pac: pac, entry: entry}, err
}

func (m *ResourceManager) loosePathForBase(base, name string) string {
	return actualFilePath(joinPalPath(joinPalPath(m.root, base), name))
}

func (m *ResourceManager) pacPathForBase(base string) string {
	return actualFilePath(appendPacExtension(joinPalPath(m.root, base)))
}

func (m *ResourceManager) ensurePacLoaded(pacPath string) (*PacArchive, error) {
	if pac, ok := m.pacs[pacPath]; ok {
		return pac, nil
	}
	pac, err := OpenPacFile(pacPath)
	if err != nil {
		return nil, err
	}
	m.pacs[pacPath] = pac
	return pac, nil
}

// normalizeRelativePath trims leading/trailing separators and converts to
// the engine's backslash form.
func normalizeRelativePath(path string) string {
	trimmed := strings.Trim(path, "\\/")
	return strings.ReplaceAll(trimmed, "/", "\\")
}

// joinPalPath appends a PAL-style (backslash or slash separated) relative path
// to a host directory, honoring "." and ".." like PathBuf::push/pop.
func joinPalPath(base, palPath string) string {
	out := base
	for _, part := range strings.FieldsFunc(palPath, func(r rune) bool { return r == '\\' || r == '/' }) {
		switch part {
		case ".":
			continue
		case "..":
			out = filepath.Dir(out)
		default:
			out = filepath.Join(out, part)
		}
	}
	return out
}

func actualFilePath(path string) string {
	return gamePath(filepath.Dir(path), filepath.Base(path))
}

func appendPacExtension(path string) string {
	return path + ".pac"
}
