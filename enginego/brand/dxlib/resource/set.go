package resource

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// errNotFound is wrapped by Set lookups when a name is absent.
var errNotFound = errors.New("dxlib: resource not found")

// Set is the collection of MED and DXA archives found in one game directory,
// plus the loose files the loader also reads directly from disk.
//
// Extra directories (patches, translation data) are searched after the
// primary directory and after all primary archives, so they never shadow the
// installation. Archive order inside a kind follows the executable's family
// order (md_scr, md_gra, md_jpg, md_bgm, md_ogm, md_cv, md_se, md_anim) and
// then the numeric variant ascending, which is how the original loader
// resolves the numbered packs.
//
// Observed precedence: the shipped entries across md_gra, md_gra2 and md_gra3
// have no overlapping names, so the numbered packs extend each other rather
// than patch each other. Lookup therefore resolves the first matching archive
// in that order without guesswork; callers that need an exact pack use
// Archives or Archive.
type Set struct {
	dir      string
	extras   []string
	loose    []string
	archives []*Archive
	byKind   map[Kind][]*Archive
	closed   bool
	// edition is proven from the script archive anchor or _CONFIG.MED game id.
	edition string
	// diagnostics records non-fatal skips so a host can log them.
	diagnostics []string
}

// Open indexes the archives in dir. extraDirs are searched afterwards.
//
// A recognisable but corrupt archive is a hard error: silently dropping
// md_scr.med or a graphic pack would present a half-working install. Files
// from the loader's family list that do not start with a verified magic are
// diagnosed and skipped (an empty md_mf*.mbl is normal, and the shipped
// PURE_GODDESS mg_mf1.mbl is periodic installer filler rather than an
// archive). _CONFIG.MED and unrelated .dat/.med files are never indexed.
func Open(dir string, extraDirs ...string) (*Set, error) {
	if dir == "" {
		return nil, errors.New("dxlib: empty resource directory")
	}
	dir = filepath.Clean(dir)
	if info, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("dxlib: %w", err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("dxlib: %s is not a directory", dir)
	}
	sources := []string{dir}
	for _, extra := range extraDirs {
		if extra == "" {
			continue
		}
		extra = filepath.Clean(extra)
		if extra == dir {
			continue
		}
		dup := false
		for _, seen := range sources {
			if seen == extra {
				dup = true
				break
			}
		}
		if !dup {
			sources = append(sources, extra)
		}
	}
	set := &Set{dir: dir, extras: sources[1:], byKind: make(map[Kind][]*Archive), edition: "unknown"}

	type candidate struct {
		path string
		src  int
		rank int
	}
	var found []candidate
	for src, source := range sources {
		entries, err := os.ReadDir(source)
		if err != nil {
			if src == 0 {
				return nil, fmt.Errorf("dxlib: read %s: %w", source, err)
			}
			set.diagnostics = append(set.diagnostics, fmt.Sprintf("read %s: %v", source, err))
			continue
		}
		for _, de := range entries {
			if de.IsDir() {
				continue
			}
			name := de.Name()
			path := filepath.Join(source, name)
			if !knownPack(name) {
				continue
			}
			info, err := de.Info()
			if err != nil {
				set.diagnostics = append(set.diagnostics, fmt.Sprintf("stat %s: %v", path, err))
				continue
			}
			if info.Size() == 0 {
				// The original writes zero-length mg_mf*.mbl placeholders.
				set.diagnostics = append(set.diagnostics, fmt.Sprintf("empty optional pack %s", path))
				continue
			}
			rank, _ := packRank(name)
			found = append(found, candidate{path: path, src: src, rank: rank})
		}
	}
	sort.SliceStable(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.src != b.src {
			return a.src < b.src
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return naturalLess(filepath.Base(a.path), filepath.Base(b.path))
	})

	for _, c := range found {
		arc, err := OpenArchive(c.path)
		if err != nil {
			base := filepath.Base(c.path)
			if errors.Is(err, ErrUnknownFormat) || errors.Is(err, ErrEmptyArchive) {
				// The loader's family list includes names these installs do
				// not ship (md_jpg, md_anim, md_ogm). A file that is present
				// but not the expected format is a diagnostic, not fatal; a
				// verified-magic pack with a corrupt index is fatal instead.
				set.diagnostics = append(set.diagnostics, fmt.Sprintf("skip %s: %v", base, err))
				continue
			}
			_ = set.Close()
			return nil, fmt.Errorf("dxlib: %s: %w", base, err)
		}
		set.archives = append(set.archives, arc)
		set.byKind[arc.Kind()] = append(set.byKind[arc.Kind()], arc)
	}
	if len(set.archives) == 0 {
		return nil, fmt.Errorf("dxlib: no verified archives in %s: %w", dir, ErrMissingRequired)
	}
	set.collectLoose()
	if err := set.requireAnchors(); err != nil {
		_ = set.Close()
		return nil, err
	}
	set.resolveEdition()
	return set, nil
}

// requireAnchors rejects directories that are not one of the covered games:
// a script archive must be present, and so must a graphic pack.
func (s *Set) requireAnchors() error {
	hasScript, hasGraphic := false, false
	for _, arc := range s.archives {
		switch arc.format {
		case FormatMED0:
			hasScript = true
		case FormatMED1:
			hasGraphic = true
		}
	}
	if !hasScript || !hasGraphic {
		return fmt.Errorf("%w (script=%v graphic=%v)", ErrMissingRequired, hasScript, hasGraphic)
	}
	return nil
}

// collectLoose records regular non-archive files whose names the loader must
// also be able to open, e.g. panic.bmp or a translated overlay. They are
// resolved only after every archive, so a pack member always wins.
func (s *Set) collectLoose() {
	for _, source := range append([]string{s.dir}, s.extras...) {
		entries, err := os.ReadDir(source)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if de.IsDir() {
				continue
			}
			if knownPack(de.Name()) {
				continue
			}
			s.loose = append(s.loose, filepath.Join(source, de.Name()))
		}
	}
}

// Close releases every open archive. It is safe to call more than once.
func (s *Set) Close() error {
	if s == nil || s.closed {
		return nil
	}
	s.closed = true
	var err error
	for _, arc := range s.archives {
		err = errors.Join(err, arc.Close())
	}
	return err
}

// Dir is the primary game directory.
func (s *Set) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// Edition names the recognised title, proven from the _CONFIG.MED game id or
// the script index's leading record set. "unknown" when neither is available.
func (s *Set) Edition() string {
	if s == nil || s.edition == "" {
		return "unknown"
	}
	return s.edition
}

// Diagnostics returns the non-fatal skips recorded while opening.
func (s *Set) Diagnostics() []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.diagnostics...)
}

// Archives returns every open archive in lookup order.
func (s *Set) Archives() []*Archive {
	if s == nil {
		return nil
	}
	return append([]*Archive(nil), s.archives...)
}

// Archive resolves a pack by base file name case-insensitively.
func (s *Set) Archive(name string) (*Archive, bool) {
	if s == nil || s.closed {
		return nil, false
	}
	key := normalizeKey(filepath.Base(name))
	for _, arc := range s.archives {
		if normalizeKey(filepath.Base(arc.Path())) == key {
			return arc, true
		}
	}
	return nil, false
}

// Names lists distinct member names of kind in lookup order. Any lists all
// kinds, content classes before scripts.
func (s *Set) Names(kind Kind) []string {
	if s == nil || s.closed {
		return nil
	}
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, arc := range s.archivesFor(kind) {
		for i := range arc.entries {
			key := normalizeKey(arc.entries[i].Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, arc.entries[i].Name)
		}
	}
	return out
}

// Stat reports the stored size of a member.
func (s *Set) Stat(kind Kind, name string) (int64, bool) {
	_, e, ok := s.find(kind, name)
	if !ok {
		return 0, false
	}
	return e.Size, true
}

// Entry resolves a member.
func (s *Set) Entry(kind Kind, name string) (Entry, bool) {
	_, e, ok := s.find(kind, name)
	return e, ok
}

// Read returns the member payload. DXA members are XOR-decrypted; MED script
// bytes are the stored record stream. Members above maxArchiveRead are
// rejected with ErrTooLarge; use Stream for those.
func (s *Set) Read(kind Kind, name string) ([]byte, error) {
	if s == nil || s.closed {
		return nil, errors.New("dxlib: set is closed")
	}
	if arc, e, ok := s.find(kind, name); ok {
		return arc.readEntry(e)
	}
	if data, ok := s.readLoose(name); ok {
		return data, nil
	}
	return nil, fmt.Errorf("%w: %s %q", errNotFound, kind, name)
}

// Stream returns a bounded reader over a member without buffering. DXA
// members are decrypted while reading. Loose files fall back to a section
// reader over the file.
func (s *Set) Stream(kind Kind, name string) (io.ReadCloser, error) {
	if s == nil || s.closed {
		return nil, errors.New("dxlib: set is closed")
	}
	if arc, e, ok := s.find(kind, name); ok {
		return arc.streamEntry(e)
	}
	if path, ok := s.loosePath(name); ok {
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("dxlib: open %s: %w", path, err)
		}
		return &readCloser{Reader: f, close: f}, nil
	}
	return nil, fmt.Errorf("%w: %s %q", errNotFound, kind, name)
}

// Copy writes a member to w, buffering small entries and streaming large ones
// so a multi-hundred-megabyte member never lands in memory.
func (s *Set) Copy(kind Kind, name string, w io.Writer) error {
	if w == nil {
		return errors.New("dxlib: nil writer")
	}
	if arc, e, ok := s.find(kind, name); ok {
		if e.Size <= maxArchiveRead {
			data, err := arc.readEntry(e)
			if err != nil {
				return err
			}
			_, err = w.Write(data)
			return err
		}
		r, err := arc.streamEntry(e)
		if err != nil {
			return err
		}
		defer r.Close()
		_, err = io.Copy(w, r)
		return err
	}
	r, err := s.Stream(kind, name)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(w, r)
	return err
}

// ReadBase returns the MDE0 record read base for a script member. Native line
// addressing is ReadBase plus the script instruction line. The value is the
// u32 stored in the last four bytes of the fixed name field, captured before
// the CP932 name is trimmed at its first NUL.
func (s *Set) ReadBase(name string) (int, bool) {
	e, ok := s.Entry(Scripts, name)
	if !ok || !e.HasReadBase() {
		return 0, false
	}
	return e.ReadBase, true
}

// ScriptNames lists script member names.
func (s *Set) ScriptNames() []string { return s.Names(Scripts) }

// ScriptArchive is the primary MDE0 archive path, or "" when absent.
func (s *Set) ScriptArchive() string {
	arc := s.firstArchive(Scripts, FormatMED0)
	if arc == nil {
		return ""
	}
	return arc.Path()
}

// GraphicArchivePaths lists the MDE1 packs in lookup order.
func (s *Set) GraphicArchivePaths() []string {
	var out []string
	for _, arc := range s.byKind[Graphics] {
		if arc.format == FormatMED1 {
			out = append(out, arc.Path())
		}
	}
	return out
}

func (s *Set) firstArchive(kind Kind, format Format) *Archive {
	for _, arc := range s.byKind[kind] {
		if format == FormatUnknown || arc.format == format {
			return arc
		}
	}
	return nil
}

// archivesFor is the lookup order for a kind. Any is content-first, then
// scripts, so an image name cannot resolve to a same-stem scenario record.
func (s *Set) archivesFor(kind Kind) []*Archive {
	if kind == Any {
		var out []*Archive
		for _, k := range []Kind{Graphics, Movie, Music, Sound, Voice, Scripts, Other} {
			out = append(out, s.byKind[k]...)
		}
		return out
	}
	return s.byKind[kind]
}

func (s *Set) find(kind Kind, name string) (*Archive, Entry, bool) {
	if s == nil || s.closed || name == "" {
		return nil, Entry{}, false
	}
	for _, arc := range s.archivesFor(kind) {
		if e, ok := arc.Entry(name); ok {
			return arc, e, true
		}
	}
	return nil, Entry{}, false
}

// readLoose loads a non-archive file resolved by name, refusing oversized or
// non-regular inputs.
func (s *Set) readLoose(name string) ([]byte, bool) {
	path, ok := s.loosePath(name)
	if !ok {
		return nil, false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxArchiveRead {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

func (s *Set) loosePath(name string) (string, bool) {
	key := normalizeKey(name)
	for _, path := range s.loose {
		base := normalizeKey(filepath.Base(path))
		if base == key || stemKey(base) == stemKey(key) {
			return path, true
		}
	}
	return "", false
}

type readCloser struct {
	io.Reader
	close io.Closer
}

func (r *readCloser) Close() error { return r.close.Close() }

// naturalLess orders md_gra, md_gra2, md_gra10 the way a human counts.
func naturalLess(a, b string) bool {
	la, lb := strings.ToLower(a), strings.ToLower(b)
	ia, ib := 0, 0
	for ia < len(la) && ib < len(lb) {
		ca, cb := la[ia], lb[ib]
		if ca >= '0' && ca <= '9' && cb >= '0' && cb <= '9' {
			ja := ia
			for ja < len(la) && la[ja] >= '0' && la[ja] <= '9' {
				ja++
			}
			jb := ib
			for jb < len(lb) && lb[jb] >= '0' && lb[jb] <= '9' {
				jb++
			}
			na := strings.TrimLeft(la[ia:ja], "0")
			nb := strings.TrimLeft(lb[ib:jb], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			ia, ib = ja, jb
			continue
		}
		if ca != cb {
			return ca < cb
		}
		ia++
		ib++
	}
	return len(la)-ia < len(lb)-ib
}
