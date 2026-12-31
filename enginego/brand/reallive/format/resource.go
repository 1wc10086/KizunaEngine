package format

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Kind is a resource type. Each kind is looked up in one or more folders
// (from `#FOLDNAME.key` or conventions) and tried with an ordered list of
// extensions, because a type may be stored in several formats (music as
// nwa/ogg/wav/mp3, pictures as g00/pdt).
type Kind int

const (
	KindImage Kind = iota
	KindAnm
	KindGan
	KindHik
	KindBgm
	KindWav
	KindKoe
	KindMovie
	KindData
	KindArd
	KindCursor
)

// allKinds is the reference's Kind order; folder setup walks every kind.
var allKinds = []Kind{
	KindImage, KindAnm, KindGan, KindHik, KindBgm, KindWav, KindKoe,
	KindMovie, KindData, KindArd, KindCursor,
}

// Extensions is the ordered extension list tried for the kind. The empty
// extension means "the name as written, without one".
func (k Kind) Extensions() []string {
	switch k {
	case KindImage:
		return []string{"g00", "pdt", "png", "bmp", "jpg"}
	case KindAnm:
		return []string{"anm"}
	case KindGan:
		return []string{"gan"}
	case KindHik:
		return []string{"hik"}
	case KindBgm:
		return []string{"nwa", "ogg", "wav", "mp3", "owp"}
	case KindWav:
		return []string{"wav", "nwa", "ogg", "owp"}
	case KindKoe:
		return []string{"koe", "ovk", "nwk", "ogg", "wav", "nwa"}
	case KindMovie:
		return []string{"mpg", "mpeg", "avi", "wmv", "ogv", "mp4"}
	case KindData:
		return []string{"dat", "cgm", "tcc", ""}
	case KindArd:
		return []string{"ard"}
	case KindCursor:
		return []string{"pdt", "g00"}
	default:
		return nil
	}
}

// folders returns the `#FOLDNAME` keys and the conventional folder names.
func (k Kind) folders() (keys, defaults []string) {
	switch k {
	case KindImage:
		return []string{"G00", "PDT"}, []string{"g00", "pdt"}
	case KindAnm:
		return []string{"ANM"}, []string{"anm"}
	case KindGan:
		return []string{"GAN"}, []string{"gan"}
	case KindHik:
		return []string{"HIK"}, []string{"hik"}
	case KindBgm:
		return []string{"BGM"}, []string{"bgm"}
	case KindWav:
		return []string{"WAV"}, []string{"wav"}
	case KindKoe:
		return []string{"KOE"}, []string{"koe"}
	case KindMovie:
		return []string{"MOV"}, []string{"mov"}
	case KindData:
		return []string{"DAT", "TXT"}, []string{"dat"}
	case KindArd:
		return []string{"ARD"}, []string{"ard", "dat"}
	case KindCursor:
		return []string{"PDT", "G00"}, []string{"pdt", "g00"}
	default:
		return nil, nil
	}
}

// Resources locates game files under a root directory.
//
// The reference goes through game_fs (which may serve archives); this port
// uses the OS filesystem directly.
type Resources struct {
	root string
	nls  Nls
	// folders per kind, from `#FOLDNAME` or conventions.
	folders map[Kind][]string
	// listings caches lower-cased directory listings.
	mu       sync.Mutex
	listings map[string]map[string]string
}

// NewResources builds a resource locator for root, reading folder overrides
// from gameexe (may be nil).
func NewResources(root string, gameexe *Gameexe, nls Nls) *Resources {
	resources := &Resources{
		root:     root,
		nls:      nls,
		folders:  make(map[Kind][]string),
		listings: make(map[string]map[string]string),
	}
	for _, kind := range allKinds {
		keys, defaults := kind.folders()
		var dirs []string
		for _, key := range keys {
			if gameexe == nil {
				break
			}
			folder, ok := gameexe.Str("FOLDNAME." + key)
			if !ok || folder == "" {
				continue
			}
			dirs = append(dirs, filepath.Join(root, strings.ReplaceAll(folder, `\`, "/")))
		}
		for _, folder := range defaults {
			dirs = append(dirs, filepath.Join(root, folder))
		}
		dirs = append(dirs, root)
		resources.folders[kind] = dedupConsecutive(dirs)
	}
	return resources
}

// Root is the game directory.
func (r *Resources) Root() string { return r.root }

func dedupConsecutive(paths []string) []string {
	out := paths[:0]
	for _, path := range paths {
		if len(out) == 0 || out[len(out)-1] != path {
			out = append(out, path)
		}
	}
	return out
}

// listingLookup resolves lowerName inside directory, case-insensitively.
//
// The listing is cached even when the directory does not exist: a missing
// folder must not be rescanned for every script lookup.
func (r *Resources) listingLookup(directory, lowerName string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	listing, ok := r.listings[directory]
	if !ok {
		listing = make(map[string]string)
		if entries, err := os.ReadDir(directory); err == nil {
			for _, entry := range entries {
				listing[strings.ToLower(entry.Name())] = filepath.Join(directory, entry.Name())
			}
		}
		// Case-insensitive directory resolution for the folder itself.
		if len(listing) == 0 {
			parent := filepath.Dir(directory)
			if parent != "." || strings.ContainsRune(directory, os.PathSeparator) {
				leaf := strings.ToLower(filepath.Base(directory))
				if entries, err := os.ReadDir(parent); err == nil {
					for _, entry := range entries {
						if strings.ToLower(entry.Name()) != leaf {
							continue
						}
						inner, err := os.ReadDir(filepath.Join(parent, entry.Name()))
						if err != nil {
							continue
						}
						for _, file := range inner {
							listing[strings.ToLower(file.Name())] = filepath.Join(parent, entry.Name(), file.Name())
						}
					}
				}
			}
		}
		r.listings[directory] = listing
	}
	path, found := listing[lowerName]
	return path, found
}

func (r *Resources) findIn(directory, name string, kind Kind) (string, bool) {
	lower := strings.ToLower(name)
	extensions := kind.Extensions()
	ext := strings.TrimPrefix(filepath.Ext(lower), ".")
	hasExtension := ext != "" && (slices.Contains(extensions, ext) || len(ext) == 3)
	if hasExtension {
		if path, ok := r.listingLookup(directory, lower); ok {
			return path, true
		}
	}
	for _, extension := range extensions {
		candidate := lower
		if extension != "" {
			candidate = lower + "." + extension
		}
		if path, ok := r.listingLookup(directory, candidate); ok {
			return path, true
		}
	}
	return "", false
}

// Find locates a resource by script name (case-insensitive, extension
// optional). It returns the real path.
func (r *Resources) Find(kind Kind, name string) (string, bool) {
	// Scripts may append `?nnn` ("CGMS12?030"); only the part before it
	// names a file.
	if at := strings.IndexByte(name, '?'); at >= 0 {
		name = name[:at]
	}
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if name == "" {
		return "", false
	}
	dirs, ok := r.folders[kind]
	if !ok {
		return "", false
	}
	candidates := []string{name}
	if fallback, ok := r.nls.SjisFallback(name); ok {
		candidates = append(candidates, fallback)
	}
	for _, candidate := range candidates {
		// Names may include a sub-directory.
		sub, leaf := "", candidate
		if at := strings.LastIndexByte(candidate, '/'); at >= 0 {
			sub, leaf = candidate[:at], candidate[at+1:]
		}
		for _, dir := range dirs {
			target := dir
			if sub != "" {
				target = filepath.Join(dir, sub)
			}
			if path, ok := r.findIn(target, leaf, kind); ok {
				return path, true
			}
		}
	}
	return "", false
}

// Read returns the contents of a resource.
func (r *Resources) Read(kind Kind, name string) ([]byte, bool) {
	path, ok := r.Find(kind, name)
	if !ok {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

// RootFile resolves a path relative to the game root, case-insensitively at
// every level. `..` and absolute escapes are rejected.
func (r *Resources) RootFile(name string) (string, bool) {
	path := r.root
	for _, part := range strings.FieldsFunc(name, func(c rune) bool { return c == '/' || c == '\\' }) {
		if part == "." {
			continue
		}
		if part == ".." {
			return "", false
		}
		next, ok := r.listingLookup(path, strings.ToLower(part))
		if !ok {
			return "", false
		}
		path = next
	}
	if path == r.root {
		return "", false
	}
	return path, true
}
