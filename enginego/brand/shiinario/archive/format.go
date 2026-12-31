package archive

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	shiinariodata "kizuna/enginego/brand/shiinario/data"
)

// FormatManager loads the per-game schemes from Formats.Json and maps game
// executables/archive names to schemes. It mirrors OpenShiina's FormatManager,
// including its ordered case-insensitive maps: GameMap order matters because a
// folder can contain several known executables, and scheme-name matching takes
// the first name in SchemeMap order.
//
// A Manager is immutable after construction and safe for concurrent readers.
type Manager struct {
	path       string
	loadErrors []string
	gameMap    caseInsensitiveMap[string]
	schemes    caseInsensitiveMap[*EncryptionScheme]
	known      []*EncryptionScheme
}

// GameMapEntry is one "executable -> game title" pair from Formats.Json.
type GameMapEntry struct {
	Exe   string
	Title string
}

type ciItem[T any] struct {
	key   string
	value T
}

// caseInsensitiveMap stores the first spelling of each key and replaces the
// value on a later set, preserving insertion order like .NET's Dictionary with
// StringComparer.OrdinalIgnoreCase.
type caseInsensitiveMap[T any] struct {
	items []ciItem[T]
	index map[string]int
}

func (m *caseInsensitiveMap[T]) set(key string, value T) {
	folded := foldCase(key)
	if m.index == nil {
		m.index = make(map[string]int)
	}
	if i, ok := m.index[folded]; ok {
		m.items[i].value = value
		return
	}
	m.index[folded] = len(m.items)
	m.items = append(m.items, ciItem[T]{key: key, value: value})
}

func (m *caseInsensitiveMap[T]) find(key string) (T, bool) {
	var zero T
	if m.index == nil {
		return zero, false
	}
	i, ok := m.index[foldCase(key)]
	if !ok {
		return zero, false
	}
	return m.items[i].value, true
}

func (m *caseInsensitiveMap[T]) all() []ciItem[T] { return m.items }

// NewManager loads a Formats.Json from disk. As in OpenShiina, per-scheme
// problems are collected in LoadErrors while the usable schemes are kept; only
// an unreadable/invalid root file leaves no schemes.
func NewManager(jsonPath string) *Manager {
	m := &Manager{path: jsonPath}
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		m.loadErrors = append(m.loadErrors, fmt.Sprintf("Failed to read %s: %v", jsonPath, err))
		return m
	}
	if err := m.load(jsonPath, raw); err != nil {
		m.loadErrors = append(m.loadErrors, fmt.Sprintf("Failed to read %s: %v", jsonPath, err))
	}
	return m
}

// NewManagerBytes loads a Formats.Json held in memory. label is used in error
// messages; the bytes are not modified.
func NewManagerBytes(label string, raw []byte) *Manager {
	m := &Manager{path: label}
	if err := m.load(label, raw); err != nil {
		m.loadErrors = append(m.loadErrors, fmt.Sprintf("Failed to read %s: %v", label, err))
	}
	return m
}

// NewEmbeddedManager loads the Formats.Json embedded in the data package. A
// non-nil error means at least one scheme was skipped; the returned Manager is
// still usable for the schemes that did load.
func NewEmbeddedManager() (*Manager, error) {
	m := NewManagerBytes("embedded Formats.Json", shiinariodata.FormatsJSON())
	if len(m.loadErrors) != 0 {
		return m, fmt.Errorf("shiinario: %s", strings.Join(m.loadErrors, "; "))
	}
	return m, nil
}

var (
	defaultManagerMu sync.RWMutex
	defaultManager   *Manager
)

// DefaultManager returns the process-wide manager used by Open/OpenAuto. It is
// nil until SetDefaultManager or EnsureDefaultManager is called.
func DefaultManager() *Manager {
	defaultManagerMu.RLock()
	defer defaultManagerMu.RUnlock()
	return defaultManager
}

// SetDefaultManager replaces the process-wide manager. Passing nil clears it.
func SetDefaultManager(manager *Manager) {
	defaultManagerMu.Lock()
	defaultManager = manager
	defaultManagerMu.Unlock()
}

// EnsureDefaultManager installs the embedded Formats.Json manager if none is
// set and returns the manager now in use. The embedded database is known-good,
// so the error is ignored here; call NewEmbeddedManager directly to inspect it.
func EnsureDefaultManager() *Manager {
	if manager := DefaultManager(); manager != nil {
		return manager
	}
	manager, _ := NewEmbeddedManager()
	if manager == nil {
		manager = NewManagerBytes("embedded Formats.Json", nil)
	}
	SetDefaultManager(manager)
	return manager
}

// SchemeFilePath is the path (or label for a bytes-loaded manager) given at
// construction.
func (m *Manager) SchemeFilePath() string { return m.path }

// LoadErrors lists the schemes/files that could not be parsed. The slice is
// owned by the manager and must not be modified.
func (m *Manager) LoadErrors() []string { return m.loadErrors }

// KnownSchemes returns parsed schemes in Formats.Json order. Treat the slice
// and the schemes as read-only.
func (m *Manager) KnownSchemes() []*EncryptionScheme { return m.known }

// GameMap returns the executable->title pairs in source order.
func (m *Manager) GameMap() []GameMapEntry {
	items := m.gameMap.all()
	out := make([]GameMapEntry, len(items))
	for i := range items {
		out[i] = GameMapEntry{Exe: items[i].key, Title: items[i].value}
	}
	return out
}

// Scheme returns a scheme by its Formats.Json Name, case-insensitively.
func (m *Manager) Scheme(name string) *EncryptionScheme {
	if m == nil {
		return nil
	}
	scheme, _ := m.schemes.find(name)
	return scheme
}

// SchemeForArchive resolves the scheme for an archive path: first a known
// executable in the same folder (via GameMap) or an archive-name match; for
// WARC 1.0/1.1, which have no keys, a keyless scheme named after the folder.
// It returns nil when nothing fits.
func (m *Manager) SchemeForArchive(arcPath string) *EncryptionScheme {
	if m == nil {
		return nil
	}
	if title, ok := m.LookupGame(arcPath); ok {
		if scheme := m.Scheme(title); scheme != nil {
			return scheme
		}
	}
	if version, ok := ArchiveVersion(arcPath); ok && NeedsNoScheme(version) {
		folder := fileName(directoryName(arcPath))
		if folder == "" {
			folder = "ShiinaRio"
		}
		return NewWarc110(folder)
	}
	return nil
}

// LookupGame returns the game title the archive's folder or name tells. It
// first scans the folder for any GameMap executable (case-insensitively), then
// matches the archive basename against executable stems, longest stem first,
// then against scheme names.
func (m *Manager) LookupGame(arcPath string) (string, bool) {
	if m == nil {
		return "", false
	}
	dir := directoryName(arcPath)
	if dir == "" {
		dir = "."
	}

	// The folder may be on a case-sensitive filesystem while Formats.Json keeps
	// the Windows spelling.
	files := make(map[string]struct{})
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				files[foldCase(entry.Name())] = struct{}{}
			}
		}
	}
	for _, item := range m.gameMap.all() {
		if _, ok := files[foldCase(item.key)]; ok {
			return item.value, true
		}
	}

	// Archive file name comparison. The longest executable stem wins; this is
	// why CHOSAIMIN_TD.WAR is not opened with SAIMIN's scheme.
	type nameTitle struct {
		name  string
		title string
	}
	base := fileNameWithoutExtension(arcPath)
	candidates := make([]nameTitle, 0, len(m.gameMap.all()))
	for _, item := range m.gameMap.all() {
		candidates = append(candidates, nameTitle{
			name:  fileNameWithoutExtension(item.key),
			title: item.value,
		})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return len(candidates[i].name) > len(candidates[j].name)
	})
	for _, candidate := range candidates {
		if containsFold(base, candidate.name) {
			return candidate.title, true
		}
	}

	for _, item := range m.schemes.all() {
		if containsFold(base, item.key) {
			return item.key, true
		}
	}
	return "", false
}

// ---------------------------------------------------------------------------
// Formats.Json parsing.

type headerJSON struct {
	Name              json.RawMessage `json:"Name"`
	OriginalTitle     json.RawMessage `json:"OriginalTitle"`
	Version           json.RawMessage `json:"Version"`
	EntryNameSize     json.RawMessage `json:"EntryNameSize"`
	CryptKey          json.RawMessage `json:"CryptKey"`
	HelperKey         json.RawMessage `json:"HelperKey"`
	Region            json.RawMessage `json:"Region"`
	DecodeBin         json.RawMessage `json:"DecodeBin"`
	ShiinaImage       json.RawMessage `json:"ShiinaImage"`
	ExtraCrypt        json.RawMessage `json:"ExtraCrypt"`
	LargeAddressAware json.RawMessage `json:"LargeAddressAware"`
}

type sharedData struct {
	hex    map[string]string
	common map[string][]byte
}

func (m *Manager) load(label string, raw []byte) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}

	shared := &sharedData{
		hex:    make(map[string]string),
		common: make(map[string][]byte),
	}
	if value, ok := root["SharedData"]; ok && !isJSONNull(value) {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(value, &obj); err != nil {
			return fmt.Errorf("SharedData: %w", err)
		}
		for name, item := range obj {
			shared.hex[name] = rawString(item)
		}
	}
	if value, ok := root["CommonImages"]; ok && !isJSONNull(value) {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(value, &obj); err != nil {
			return fmt.Errorf("CommonImages: %w", err)
		}
		for name, item := range obj {
			decoded, err := decodeBase64(rawString(item))
			if err != nil {
				return fmt.Errorf("CommonImages[%q]: %w", name, err)
			}
			shared.common[name] = decoded
		}
		// Fatal in OpenShiina too: a broken common image breaks every scheme
		// that refers to it, and the failure happens before scheme parsing.
	}
	if value, ok := root["GameMap"]; ok && !isJSONNull(value) {
		pairs, err := orderedObject(value)
		if err != nil {
			return fmt.Errorf("GameMap: %w", err)
		}
		for _, pair := range pairs {
			m.gameMap.set(pair.key, rawString(pair.value))
		}
	}

	value, ok := root["SchemeMap"]
	if !ok || isJSONNull(value) {
		return fmt.Errorf("missing 'SchemeMap'")
	}
	pairs, err := orderedObject(value)
	if err != nil {
		return fmt.Errorf("SchemeMap: %w", err)
	}
	for _, format := range pairs {
		var formatObject map[string]json.RawMessage
		if err := json.Unmarshal(format.value, &formatObject); err != nil {
			return fmt.Errorf("SchemeMap[%q]: %w", format.key, err)
		}
		knownRaw, ok := formatObject["KnownSchemes"]
		if !ok || isJSONNull(knownRaw) {
			continue
		}
		var known []json.RawMessage
		if err := json.Unmarshal(knownRaw, &known); err != nil {
			return fmt.Errorf("SchemeMap[%q].KnownSchemes: %w", format.key, err)
		}
		for _, item := range known {
			name := ""
			var header struct {
				Name json.RawMessage `json:"Name"`
			}
			if json.Unmarshal(item, &header) == nil {
				name = rawString(header.Name)
			}
			scheme, err := parseScheme(item, shared)
			if err != nil {
				m.loadErrors = append(m.loadErrors, fmt.Sprintf("Scheme '%s' skipped: %v", name, err))
				continue
			}
			m.schemes.set(scheme.Name, scheme)
			m.known = append(m.known, scheme)
		}
	}
	return nil
}

func parseScheme(item json.RawMessage, shared *sharedData) (*EncryptionScheme, error) {
	var header headerJSON
	if err := json.Unmarshal(item, &header); err != nil {
		return nil, fmt.Errorf("scheme is not an object: %w", err)
	}
	s := &EncryptionScheme{}
	s.Name = rawString(header.Name)
	s.OriginalTitle = rawString(header.OriginalTitle)

	var err error
	s.Version, err = rawInt32(header.Version, "Version")
	if err != nil {
		return nil, err
	}
	s.EntryNameSize, err = rawInt32(header.EntryNameSize, "EntryNameSize")
	if err != nil {
		return nil, err
	}
	if s.EntryNameSize <= 0 || s.EntryNameSize > 0x10000 {
		return nil, fmt.Errorf("%w: EntryNameSize out of range", ErrCorrupt)
	}
	if s.CryptKey, err = getHex(header.CryptKey, "CryptKey", shared); err != nil {
		return nil, err
	}
	if s.HelperKey, err = getHexUInts(header.HelperKey, "HelperKey"); err != nil {
		return nil, err
	}
	if s.Region, err = getHex(header.Region, "Region", shared); err != nil {
		return nil, err
	}
	if s.DecodeBin, err = getHex(header.DecodeBin, "DecodeBin", shared); err != nil {
		return nil, err
	}
	if s.ShiinaImage, err = loadShiinaImage(header.ShiinaImage, shared); err != nil {
		return nil, err
	}
	if s.ExtraCrypt, err = loadExtraCrypt(header.ExtraCrypt, shared); err != nil {
		return nil, err
	}
	s.LargeAddressAware = rawBool(header.LargeAddressAware)
	return s, nil
}

func getHex(raw json.RawMessage, name string, shared *sharedData) ([]byte, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		// OpenShiina's GetHex returns nullopt for a non-string value.
		return nil, nil
	}
	if strings.HasPrefix(text, "@") {
		value, ok := shared.hex[text[1:]]
		if !ok {
			return nil, fmt.Errorf("%w: %s names %q, which SharedData does not have", ErrCorrupt, name, text)
		}
		text = value
	}
	return decodeHex(text)
}

func decodeHex(text string) ([]byte, error) {
	if text == "" {
		// Present but empty: the decoder must distinguish this from an absent
		// key and report an empty CryptKey/DecodeBin as corrupt.
		return []byte{}, nil
	}
	if len(text)%2 != 0 {
		return nil, fmt.Errorf("%w: odd hex length", ErrCorrupt)
	}
	decoded, err := hex.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid hex: %v", ErrCorrupt, err)
	}
	return decoded, nil
}

func getHexUInts(raw json.RawMessage, name string) ([]uint32, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil, nil
	}
	var values []json.RawMessage
	if json.Unmarshal(raw, &values) != nil {
		return nil, nil
	}
	out := make([]uint32, 0, len(values))
	for _, item := range values {
		var text string
		if json.Unmarshal(item, &text) != nil {
			return nil, fmt.Errorf("%w: %s has a non-string value", ErrCorrupt, name)
		}
		text = strings.Trim(text, " \t")
		if len(text) >= 2 && text[0] == '0' && (text[1] == 'x' || text[1] == 'X') {
			text = text[2:]
		}
		if text == "" || len(text) > 8 || strings.IndexFunc(text, func(r rune) bool {
			return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F')
		}) >= 0 {
			return nil, fmt.Errorf("%w: %s has a value that is not a hex number", ErrCorrupt, name)
		}
		v, err := strconvParseUint32(text)
		if err != nil {
			return nil, fmt.Errorf("%w: %s has a value that is not a hex number", ErrCorrupt, name)
		}
		out = append(out, v)
	}
	return out, nil
}

func strconvParseUint32(text string) (uint32, error) {
	var v uint64
	for _, c := range text {
		v <<= 4
		switch {
		case c >= '0' && c <= '9':
			v |= uint64(c - '0')
		case c >= 'a' && c <= 'f':
			v |= uint64(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v |= uint64(c-'A') + 10
		default:
			return 0, fmt.Errorf("not hex")
		}
	}
	if v > 0xFFFFFFFF {
		return 0, fmt.Errorf("out of range")
	}
	return uint32(v), nil
}

func loadShiinaImage(raw json.RawMessage, shared *sharedData) (*ImageArray, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil, nil
	}
	var image map[string]json.RawMessage
	if err := json.Unmarshal(raw, &image); err != nil {
		return nil, fmt.Errorf("%w: ShiinaImage: %v", ErrCorrupt, err)
	}
	commonName := rawString(image["Common"])
	common, ok := shared.common[commonName]
	if !ok {
		return nil, fmt.Errorf("%w: ShiinaImage names the common part %q, which CommonImages does not have", ErrCorrupt, commonName)
	}
	commonLength := len(common)
	var err error
	if value, ok := image["CommonLength"]; ok {
		commonLength, err = rawInt32(value, "CommonLength")
		if err != nil {
			return nil, err
		}
		if commonLength < 0 || commonLength > len(common) {
			return nil, fmt.Errorf("%w: the common part %q is shorter than CommonLength", ErrCorrupt, commonName)
		}
	}
	var tail []byte
	if value, ok := image["Tail"]; ok {
		decoded, err := decodeBase64(rawString(value))
		if err != nil {
			return nil, fmt.Errorf("%w: ShiinaImage Tail: %v", ErrCorrupt, err)
		}
		tail = decoded
	}
	// "Length" and "Sha256" describe the assembled image; they turn silent data
	// corruption into a load error.
	assembled, err := NewImageArray(common, commonLength, tail)
	if err != nil {
		return nil, err
	}
	if value, ok := image["Length"]; ok {
		want, err := rawInt32(value, "Length")
		if err != nil {
			return nil, err
		}
		if want != assembled.Len() {
			return nil, fmt.Errorf("%w: ShiinaImage is not of the length Formats.Json gives", ErrCorrupt)
		}
	}
	if value, ok := image["Sha256"]; ok {
		hash := sha256.New()
		hash.Write(common[:commonLength])
		hash.Write(tail)
		got := hex.EncodeToString(hash.Sum(nil))
		if !equalsFold(got, rawString(value)) {
			return nil, fmt.Errorf("%w: ShiinaImage SHA-256 does not match Formats.Json", ErrCorrupt)
		}
	}
	return assembled, nil
}

func loadExtraCrypt(raw json.RawMessage, shared *sharedData) (DecryptExtra, error) {
	if len(raw) == 0 || isJSONNull(raw) {
		return nil, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		return nil, fmt.Errorf("%w: ExtraCrypt: %v", ErrCorrupt, err)
	}
	params := ExtraCryptParameters{}
	fullType := rawString(object["$type"])
	if dot := strings.LastIndexByte(fullType, '.'); dot >= 0 {
		params.Type = fullType[dot+1:]
	} else {
		params.Type = fullType
	}
	needsSeed := params.Type == "YuruPlusCrypt" || params.Type == "MakiFesCrypt" ||
		params.Type == "KeyAdlerCrypt" || params.Type == "ShojoMamaCrypt" ||
		params.Type == "TestamentCrypt"
	if value, ok := object["Seed"]; ok {
		seed, err := rawUInt32(value, "Seed")
		if err != nil {
			return nil, err
		}
		params.Seed = seed
	} else if needsSeed {
		return nil, fmt.Errorf("%w: missing 'Seed'", ErrCorrupt)
	}
	if table, err := getHex(object["DecodeTable"], "DecodeTable", shared); err != nil {
		return nil, err
	} else if table != nil {
		params.Table = table
	}
	if key, ok := object["Key"]; ok {
		var text string
		if !isJSONNull(key) && json.Unmarshal(key, &text) == nil {
			bytes, err := getHex(key, "Key", shared)
			if err != nil {
				return nil, err
			}
			params.KeyBytes = bytes
		} else {
			value, err := rawUInt32(key, "Key")
			if err != nil {
				return nil, err
			}
			params.Key = value
		}
	} else if params.Type == "UshimitsuCrypt" {
		return nil, fmt.Errorf("%w: missing 'Key'", ErrCorrupt)
	}
	return NewExtraCrypt(params)
}

func decodeBase64(text string) ([]byte, error) {
	if text == "" {
		return []byte{}, nil
	}
	// .NET's Convert.FromBase64String accepts padded input; OpenShiina's own
	// FromBase64 also accepts a missing final padding. Normalise that case.
	switch len(text) % 4 {
	case 1:
		return nil, fmt.Errorf("%w: invalid base64 length", ErrCorrupt)
	case 2:
		text += "=="
	case 3:
		text += "="
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid base64: %v", ErrCorrupt, err)
	}
	return decoded, nil
}
