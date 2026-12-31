package session

import (
	"errors"
	"fmt"

	"kizuna/enginego/brand/shiinario/archive"
	"kizuna/enginego/brand/shiinario/game"
	"kizuna/enginego/core"
)

type warcOpener struct {
	manager *archive.Manager
}

func (o warcOpener) OpenArchive(path, schemeName string) (game.Archive, error) {
	if o.manager == nil {
		return nil, errors.New("shiinario: format manager is unavailable")
	}
	var scheme *archive.EncryptionScheme
	if schemeName != "" {
		scheme = o.manager.Scheme(schemeName)
		if scheme == nil {
			if version, ok := archive.ArchiveVersion(path); ok && archive.NeedsNoScheme(version) {
				scheme = archive.NewWarc110(schemeName)
			} else {
				return nil, fmt.Errorf("shiinario: unknown encryption scheme %q", schemeName)
			}
		}
	}
	opened, err := archive.Open(path, scheme)
	if err != nil {
		return nil, err
	}
	return &warcArchive{path: path, archive: opened}, nil
}

type warcArchive struct {
	path    string
	archive *archive.Archive
	entries []game.ArchiveEntry
}

func (a *warcArchive) FileName() string { return a.path }
func (a *warcArchive) Close() error    { return a.archive.Close() }

func (a *warcArchive) Entries() []game.ArchiveEntry {
	if a.entries != nil {
		return a.entries
	}
	a.entries = make([]game.ArchiveEntry, 0, len(a.archive.Entries))
	for i, entry := range a.archive.Entries {
		a.entries = append(a.entries, warcEntry{owner: a, index: i, entry: entry})
	}
	return a.entries
}

func (a *warcArchive) ReadEntry(entry game.ArchiveEntry) ([]byte, error) {
	indexed, ok := entry.(warcEntry)
	if !ok || indexed.owner != a || indexed.index < 0 || indexed.index >= len(a.archive.Entries) {
		return nil, errors.New("shiinario: archive entry does not belong to this archive")
	}
	return a.archive.ReadAt(indexed.index)
}

type warcEntry struct {
	owner *warcArchive
	index int
	entry archive.Entry
}

func (e warcEntry) Name() string       { return e.entry.Name }
func (e warcEntry) UnpackedSize() int64 { return int64(e.entry.UnpackedSize) }

func selectScheme(dir string, extraDirs []string, manager *archive.Manager) (*archive.EncryptionScheme, error) {
	if manager == nil {
		return nil, errors.New("shiinario: format manager is unavailable")
	}
	roots := make([]string, 0, len(extraDirs)+1)
	roots = append(roots, dir)
	roots = append(roots, extraDirs...)
	var trusted *archive.EncryptionScheme
	for _, root := range roots {
		path, ok := game.FindArchive(root)
		if !ok {
			continue
		}
		scheme := manager.SchemeForArchive(path)
		if scheme == nil {
			continue
		}
		if trusted == nil {
			trusted = scheme
		}
		// Native trusts the exe/GameMap scheme blindly (Engine.cpp:478-488);
		// sampling can only warn. Several schemes share sampled prefixes and
		// differ beyond them, so discarding the exe mapping on one failed
		// sample can select a wrong-but-plausible scheme. Log a conclusive
		// mismatch, but keep the trusted scheme; OpenExtras retries with a
		// detected scheme only if no archive opens under this one.
		if valid, conclusive := game.SchemeValidatesSmallestArchive(root, scheme.Name, warcOpener{manager: manager}); conclusive && !valid {
			core.Logf("shiinario: trusted scheme %q does not decode sample in %s (keeping it; native trusts the exe mapping)", scheme.Name, path)
		}
		return scheme, nil
	}
	names := make([]string, 0)
	for _, scheme := range manager.KnownSchemes() {
		if scheme != nil && scheme.Name != "" {
			names = append(names, scheme.Name)
		}
	}
	for _, root := range roots {
		candidates := game.DetectSchemes(root, names, warcOpener{manager: manager})
		if len(candidates) == 0 {
			continue
		}
		if scheme := manager.Scheme(candidates[0].Name); scheme != nil {
			core.Logf("shiinario: scheme detection picked %q", scheme.Name)
			return scheme, nil
		}
	}
	// Native throws here, but detection sampling is bounded heuristics: a
	// game whose first entries carry no sampleable magic (.s25/.ogg/.wav)
	// would be rejected even under its correct exe-mapped scheme. Prefer
	// playing under the trusted scheme and logging over refusing to open.
	if trusted != nil {
		core.Logf("shiinario: no scheme validated; opening with trusted scheme %q anyway", trusted.Name)
		return trusted, nil
	}
	return nil, errors.New("shiinario: no matching WARC encryption scheme")
}

// detectSchemeName runs the bounded native detector over the roots and
// returns the first validating scheme name, or "".
func detectSchemeName(dir string, extraDirs []string, manager *archive.Manager) string {
	names := make([]string, 0, len(manager.KnownSchemes()))
	for _, scheme := range manager.KnownSchemes() {
		if scheme != nil && scheme.Name != "" {
			names = append(names, scheme.Name)
		}
	}
	roots := make([]string, 0, len(extraDirs)+1)
	roots = append(roots, dir)
	roots = append(roots, extraDirs...)
	for _, root := range roots {
		if candidates := game.DetectSchemes(root, names, warcOpener{manager: manager}); len(candidates) > 0 {
			return candidates[0].Name
		}
	}
	return ""
}
