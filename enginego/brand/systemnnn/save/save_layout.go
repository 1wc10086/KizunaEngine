package save

// Save layout discovery and its on-disk cache, ported from
// platform/scene/src/save_layout.cpp.
//
// The cache is a small whitespace-separated text file,
// init2/emberfall-system.cfg (or init/), versioned 1..4. Older versions lack
// later fields, so every read is strictly ordered and any unknown trailing
// token rejects the whole file. A cached layout is authoritative: upgrading
// never silently starts another EXE/template scan.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	saveConfigName    = "emberfall-system.cfg"
	saveConfigVersion = 4
)

var saveLayoutMutex sync.Mutex

var systemSaveSources = [4]string{"", "exe", "org", "game_files"}
var extensionSizeSources = [4]string{"unknown", "game_files", "exe", "engine"}

// ExecutableSaveLayout is what EXE analysis found. Pointers distinguish
// "not found" from a found zero; a non-nil parent struct means the EXE scan
// completed (even with no hits).
type ExecutableSaveLayout struct {
	LayerRecords      *uint
	MessageWidth      *int
	StatusBytes       *int
	RegistersOkikae   *bool
	SystemSaveVersion *int
	ExtensionCodeBase *uint32
	ExtensionSizes    []int // nil: unknown; empty is never produced by the scanner.
}

// ExtensionSizeSource records who decided one EXT payload size.
type ExtensionSizeSource int

const (
	ExtensionSizeUnknown ExtensionSizeSource = iota
	ExtensionSizeGameFiles
	ExtensionSizeExecutable
	ExtensionSizeEngine
)

// ExtensionSize is one EXT payload size. Bytes is -1 when unknown.
type ExtensionSize struct {
	Bytes  int
	Source ExtensionSizeSource
}

// FileSaveLayout is the game-file default layout (before EXE overrides).
type FileSaveLayout struct {
	LayerRecords      uint
	MessageWidth      int
	StatusBytes       int
	RegistersOkikae   bool
	SystemSaveVersion int
	Trial             bool
	ExtensionSizes    [2][]ExtensionSize
}

// DefaultFileSaveLayout mirrors the reference member initializers.
func DefaultFileSaveLayout() FileSaveLayout {
	return FileSaveLayout{
		LayerRecords: PCLayerCount, MessageWidth: PCExpandedMessageWidth,
		StatusBytes: PCClassicStatusBytes, RegistersOkikae: true, SystemSaveVersion: 1,
	}
}

// SystemSaveSource explains where the system archive version came from.
type SystemSaveSource int

const (
	SystemSaveSourcePending SystemSaveSource = iota
	SystemSaveSourceExecutable
	SystemSaveSourceTemplate
	SystemSaveSourceGameFiles
)

// SystemSaveFormat is the resolved system archive version and edition.
type SystemSaveFormat struct {
	Version int
	Trial   bool
	Source  SystemSaveSource
}

// DirectorySaveLayout merges file defaults, EXE analysis and the system format.
type DirectorySaveLayout struct {
	Files      FileSaveLayout
	Executable ExecutableSaveLayout
	System     SystemSaveFormat
	// nil: unresolved (including old configs); 0: confirmed no EXT blocks.
	ExtensionCodeBase *uint32
	ExtensionSizes    []ExtensionSize
	// V1 and V2 omitted the start code even when a game needed EXT.
	HasExtensionCodeField bool
}

// Layers is the EFFECT/FILENAME record count actually used.
func (l *DirectorySaveLayout) Layers() uint {
	if l.Executable.LayerRecords != nil {
		return *l.Executable.LayerRecords
	}
	return l.Files.LayerRecords
}

// MessageWidth is the MESSAGE row width actually used.
func (l *DirectorySaveLayout) MessageWidth() int {
	if l.Executable.MessageWidth != nil {
		return *l.Executable.MessageWidth
	}
	return l.Files.MessageWidth
}

// StatusBytes is the GAMESTATUS extent actually used.
func (l *DirectorySaveLayout) StatusBytes() int {
	if l.Executable.StatusBytes != nil {
		return *l.Executable.StatusBytes
	}
	return l.Files.StatusBytes
}

// RegistersOkikae reports whether OKIKAE blocks are expected.
func (l *DirectorySaveLayout) RegistersOkikae() bool {
	if l.Executable.RegistersOkikae != nil {
		return *l.Executable.RegistersOkikae
	}
	return l.Files.RegistersOkikae
}

// ExtensionEnabled is 1 enabled, 0 disabled, -1 unresolved. A known start
// code wins; otherwise an older configuration with an EXT field or OKIKAE
// support implies extensions.
func (l *DirectorySaveLayout) ExtensionEnabled() int {
	if l.ExtensionCodeBase != nil {
		if *l.ExtensionCodeBase != 0 {
			return 1
		}
		return 0
	}
	if l.HasExtensionCodeField || l.RegistersOkikae() {
		return 1
	}
	return -1
}

// SaveLayoutConfig pairs a layout with the cache file it came from.
type SaveLayoutConfig struct {
	Layout DirectorySaveLayout
	File   string
}

// PCSaveLayoutConfiguration is the FFI-facing flattened form of a layout.
type PCSaveLayoutConfiguration struct {
	File                   string
	LayerRecords           uint32
	MessageWidth           int
	StatusBytes            int
	SystemSaveVersion      int
	SystemSaveSource       int
	ExecutableLayout       bool
	Okikae                 bool
	ExecutableMessageWidth bool
	ExecutableStatusBytes  bool
	ExecutableOkikae       bool
	ExtensionStartCode     int // -1 unresolved, 0 none, otherwise the EXE operand.
	ExtensionEnabled       int // -1 older configuration without enough information.
	ExtensionSizes         []int
}

func validSaveLayerCount(layers int) bool {
	return layers == PCClassicLayerCount || layers == PCLayerCount
}

func validSaveMessageWidth(width int) bool {
	return width == PCLegacyMessageWidth || width == PCClassicMessageWidth || width == PCExpandedMessageWidth
}

func validSaveStatusBytes(status int) bool {
	return SupportedPCStatusSize(status)
}

// cachedLayout is the exact on-disk cache record.
type cachedLayout struct {
	Files                 FileSaveLayout
	Executable            *ExecutableSaveLayout
	System                SystemSaveFormat
	ExtensionCodeBase     *uint32
	ExtensionSizes        []ExtensionSize
	HasExtensionCodeField bool
}

// configTokens is a locale-classic whitespace tokenizer, matching operator>>.
type configTokens struct {
	text []byte
	at   int
}

func asciiSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}

func (t *configTokens) next() (string, bool) {
	for t.at < len(t.text) && asciiSpace(t.text[t.at]) {
		t.at++
	}
	if t.at >= len(t.text) {
		return "", false
	}
	start := t.at
	for t.at < len(t.text) && !asciiSpace(t.text[t.at]) {
		t.at++
	}
	return string(t.text[start:t.at]), true
}

func (t *configTokens) intField(name string) (int, bool) {
	key, ok := t.next()
	if !ok {
		return 0, false
	}
	raw, ok := t.next()
	if !ok {
		return 0, false
	}
	if key != name {
		return 0, false
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return value, true
}

func (t *configTokens) stringField(name string) (string, bool) {
	key, ok := t.next()
	if !ok {
		return "", false
	}
	value, ok := t.next()
	if !ok {
		return "", false
	}
	if key != name {
		return "", false
	}
	return value, true
}

func (t *configTokens) done() bool {
	_, ok := t.next()
	return !ok
}

// findDirectory resolves a relative directory path case-insensitively, one
// component at a time (the reference searches by folded CP932 filename keys).
// An empty name returns root itself.
func findDirectory(root, name string) string {
	if root == "" {
		return ""
	}
	current := root
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == "" || part == "." {
			continue
		}
		entries, err := os.ReadDir(current)
		if err != nil {
			return ""
		}
		key := asciiLower(part)
		found := ""
		for _, entry := range entries {
			if asciiLower(entry.Name()) == key {
				found = entry.Name()
				break
			}
		}
		if found == "" {
			return ""
		}
		current = filepath.Join(current, found)
	}
	return current
}

func findConfigFile(parent, name string) string {
	if parent == "" {
		return ""
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return ""
	}
	key := asciiLower(name)
	for _, entry := range entries {
		if asciiLower(entry.Name()) == key {
			return filepath.Join(parent, entry.Name())
		}
	}
	return ""
}

// readLayout parses one cache file. Any malformed or truncated field rejects
// the whole record (nil).
func readLayout(file string) *cachedLayout {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	input, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer input.Close()
	// The reference reads exactly 12288 bytes and requires eof afterwards, so
	// a file of 12288 bytes or more is rejected even when it parses.
	text := make([]byte, 12288)
	n, readErr := io.ReadFull(input, text)
	if readErr == io.EOF {
		n = 0
	} else if readErr != nil && readErr != io.ErrUnexpectedEOF {
		return nil
	} else if readErr == nil {
		return nil
	}
	tokens := &configTokens{text: text[:n]}

	version, ok := tokens.intField("emberfall_system")
	if !ok || version < 1 || version > saveConfigVersion {
		return nil
	}
	layers, ok := tokens.intField("file_layer_records")
	if !ok || !validSaveLayerCount(layers) {
		return nil
	}
	width, ok := tokens.intField("file_message_width")
	if !ok || !validSaveMessageWidth(width) {
		return nil
	}
	status, ok := tokens.intField("file_status_bytes")
	if !ok || !validSaveStatusBytes(status) {
		return nil
	}
	okikae, ok := tokens.intField("file_okikae")
	if !ok || (okikae != 0 && okikae != 1) {
		return nil
	}
	systemVersion, ok := tokens.intField("file_system_save_version")
	if !ok || systemVersion < 1 || systemVersion > 3 {
		return nil
	}
	analyzed, ok := tokens.intField("exe_analyzed")
	if !ok || (analyzed != 0 && analyzed != 1) {
		return nil
	}

	layout := &cachedLayout{}
	layout.Files.LayerRecords = uint(layers)
	layout.Files.MessageWidth = width
	layout.Files.StatusBytes = status
	layout.Files.RegistersOkikae = okikae != 0
	layout.Files.SystemSaveVersion = systemVersion
	if analyzed != 0 {
		exeLayers, ok := tokens.intField("exe_layer_records")
		if !ok || (exeLayers != 0 && !validSaveLayerCount(exeLayers)) {
			return nil
		}
		exeWidth, ok := tokens.intField("exe_message_width")
		if !ok || (exeWidth != 0 && !validSaveMessageWidth(exeWidth)) {
			return nil
		}
		exeStatus, ok := tokens.intField("exe_status_bytes")
		if !ok || (exeStatus != 0 && !validSaveStatusBytes(exeStatus)) {
			return nil
		}
		exeOkikae, ok := tokens.intField("exe_okikae")
		if !ok || exeOkikae < -1 || exeOkikae > 1 {
			return nil
		}
		exeSystem, ok := tokens.intField("exe_system_save_version")
		if !ok || exeSystem < 0 || exeSystem > 3 {
			return nil
		}
		if exeLayers == 0 && (exeWidth != 0 || exeStatus != 0 || exeOkikae != -1 || exeSystem != 0) {
			return nil
		}
		exe := &ExecutableSaveLayout{}
		if exeLayers != 0 {
			value := uint(exeLayers)
			exe.LayerRecords = &value
		}
		if exeWidth != 0 {
			value := exeWidth
			exe.MessageWidth = &value
		}
		if exeStatus != 0 {
			value := exeStatus
			exe.StatusBytes = &value
		}
		if exeOkikae != -1 {
			value := exeOkikae != 0
			exe.RegistersOkikae = &value
		}
		if exeSystem != 0 {
			value := exeSystem
			exe.SystemSaveVersion = &value
		}
		layout.Executable = exe
	}
	if version >= 2 {
		system, ok := tokens.intField("system_save_version")
		if !ok || system < 1 || system > 3 {
			return nil
		}
		trial, ok := tokens.intField("system_save_trial")
		if !ok || (trial != 0 && trial != 1) {
			return nil
		}
		source, ok := tokens.stringField("system_save_source")
		if !ok {
			return nil
		}
		origin := -1
		for i := 1; i < len(systemSaveSources); i++ {
			if systemSaveSources[i] == source {
				origin = i
				break
			}
		}
		if origin < 0 {
			return nil
		}
		layout.System = SystemSaveFormat{Version: system, Trial: trial != 0, Source: SystemSaveSource(origin)}
	} else {
		// Existing configurations are authoritative. Upgrading never starts
		// another EXE/template scan behind the user's back.
		cachedVersion := 0
		haveCached := false
		if layout.Executable != nil && layout.Executable.SystemSaveVersion != nil {
			cachedVersion = *layout.Executable.SystemSaveVersion
			haveCached = true
		}
		if haveCached {
			layout.System = SystemSaveFormat{Version: cachedVersion, Source: SystemSaveSourceExecutable}
		} else {
			layout.System = SystemSaveFormat{Version: layout.Files.SystemSaveVersion, Source: SystemSaveSourceGameFiles}
		}
	}
	if version >= 3 {
		layout.HasExtensionCodeField = true
		code, ok := tokens.stringField("ext_start_code")
		if !ok {
			return nil
		}
		if code == "无" {
			zero := uint32(0)
			layout.ExtensionCodeBase = &zero
		} else if code != "解析失败" {
			if !decimalToken(code) {
				return nil
			}
			number, err := strconv.ParseUint(code, 10, 32)
			if err != nil {
				return nil
			}
			if number < PCMinLegacyExtensionCode || number > uint64(1<<31-1)-PCMaxExtensions {
				return nil
			}
			value := uint32(number)
			layout.ExtensionCodeBase = &value
		}
	}
	if version >= 4 {
		count, ok := tokens.intField("ext_block_count")
		if !ok || count < 0 || count > PCMaxExtensions {
			return nil
		}
		knownNonZero := layout.ExtensionCodeBase == nil || *layout.ExtensionCodeBase != 0
		if (count != 0) != knownNonZero {
			return nil
		}
		sizes := make([]ExtensionSize, 0, count)
		for i := 0; i < count; i++ {
			length, ok := tokens.intField("ext_block_size")
			if !ok || length < -1 || (length >= 0 && length > PCMaxExtensionPayload) {
				return nil
			}
			source, ok := tokens.next()
			if !ok {
				return nil
			}
			origin := -1
			for j, name := range extensionSizeSources {
				if name == source {
					origin = j
					break
				}
			}
			if origin < 0 || (length == -1) != (origin == 0) {
				return nil
			}
			sizes = append(sizes, ExtensionSize{Bytes: length, Source: ExtensionSizeSource(origin)})
		}
		layout.ExtensionSizes = sizes
	}
	if !tokens.done() {
		return nil
	}
	return layout
}

func decimalToken(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// writeLayout atomically replaces the cache file.
func writeLayout(file string, layout *cachedLayout) bool {
	directory := filepath.Dir(file)
	if err := os.Mkdir(directory, 0o777); err != nil && !errors.Is(err, os.ErrExist) {
		return false
	}
	var text strings.Builder
	fmt.Fprintf(&text, "emberfall_system %d\n", saveConfigVersion)
	fmt.Fprintf(&text, "file_layer_records %d\n", layout.Files.LayerRecords)
	fmt.Fprintf(&text, "file_message_width %d\n", layout.Files.MessageWidth)
	fmt.Fprintf(&text, "file_status_bytes %d\n", layout.Files.StatusBytes)
	fmt.Fprintf(&text, "file_okikae %d\n", boolInt(layout.Files.RegistersOkikae))
	fmt.Fprintf(&text, "file_system_save_version %d\n", layout.Files.SystemSaveVersion)
	fmt.Fprintf(&text, "exe_analyzed %d\n", boolInt(layout.Executable != nil))
	if exe := layout.Executable; exe != nil {
		layerRecords, messageWidth, statusBytes, okikae, systemVersion := 0, 0, 0, -1, 0
		if exe.LayerRecords != nil {
			layerRecords = int(*exe.LayerRecords)
		}
		if exe.MessageWidth != nil {
			messageWidth = *exe.MessageWidth
		}
		if exe.StatusBytes != nil {
			statusBytes = *exe.StatusBytes
		}
		if exe.RegistersOkikae != nil {
			if *exe.RegistersOkikae {
				okikae = 1
			} else {
				okikae = 0
			}
		}
		if exe.SystemSaveVersion != nil {
			systemVersion = *exe.SystemSaveVersion
		}
		fmt.Fprintf(&text, "exe_layer_records %d\n", layerRecords)
		fmt.Fprintf(&text, "exe_message_width %d\n", messageWidth)
		fmt.Fprintf(&text, "exe_status_bytes %d\n", statusBytes)
		fmt.Fprintf(&text, "exe_okikae %d\n", okikae)
		fmt.Fprintf(&text, "exe_system_save_version %d\n", systemVersion)
	}
	fmt.Fprintf(&text, "system_save_version %d\n", layout.System.Version)
	fmt.Fprintf(&text, "system_save_trial %d\n", boolInt(layout.System.Trial))
	fmt.Fprintf(&text, "system_save_source %s\n", systemSaveSources[layout.System.Source])
	if layout.ExtensionCodeBase == nil {
		fmt.Fprintf(&text, "ext_start_code %s\n", "解析失败")
	} else if *layout.ExtensionCodeBase == 0 {
		fmt.Fprintf(&text, "ext_start_code %s\n", "无")
	} else {
		fmt.Fprintf(&text, "ext_start_code %d\n", *layout.ExtensionCodeBase)
	}
	fmt.Fprintf(&text, "ext_block_count %d\n", len(layout.ExtensionSizes))
	for _, block := range layout.ExtensionSizes {
		fmt.Fprintf(&text, "ext_block_size %d %s\n", block.Bytes, extensionSizeSources[block.Source])
	}
	pending := file + ".tmp-" + strconv.FormatInt(monotonicStamp(), 10)
	if err := os.WriteFile(pending, []byte(text.String()), 0o666); err != nil {
		return false
	}
	if err := os.Rename(pending, file); err != nil {
		_ = os.Remove(pending)
		return false
	}
	return true
}

var layoutSequence uint64

func monotonicStamp() int64 {
	layoutSequence++
	return time.Now().UnixNano() + int64(layoutSequence)
}

func configDirectories(root string) [2]string {
	return [2]string{findDirectory(root, "init2"), findDirectory(root, "init")}
}

func layoutValues(cached *cachedLayout) DirectorySaveLayout {
	executable := ExecutableSaveLayout{}
	if cached.Executable != nil {
		executable = *cached.Executable
	}
	return DirectorySaveLayout{
		Files: cached.Files, Executable: executable, System: cached.System,
		ExtensionCodeBase: cached.ExtensionCodeBase, ExtensionSizes: cached.ExtensionSizes,
		HasExtensionCodeField: cached.HasExtensionCodeField,
	}
}

type locatedLayout struct {
	cache *cachedLayout
	file  string
}

// findLayout returns the first valid cache. strict turns an existing but
// unreadable cache into an error instead of silently regenerating.
func findLayout(directories [2]string, strict bool) (*locatedLayout, error) {
	invalid := false
	for _, directory := range directories {
		if directory == "" {
			continue
		}
		file := filepath.Join(directory, saveConfigName)
		if layout := readLayout(file); layout != nil {
			return &locatedLayout{cache: layout, file: file}, nil
		}
		if _, err := os.Lstat(file); err == nil {
			invalid = true
		}
	}
	if strict && invalid {
		return nil, errors.New("Invalid emberfall-system.cfg; manually regenerate the configuration")
	}
	return nil, nil
}

func readU32(bytes []byte, offset int) (uint32, bool) {
	if offset < 0 || offset > len(bytes)-4 {
		return 0, false
	}
	return uint32(bytes[offset]) | uint32(bytes[offset+1])<<8 |
		uint32(bytes[offset+2])<<16 | uint32(bytes[offset+3])<<24, true
}

func templateSignature(bytes []byte, offset int, expected string) bool {
	if offset < 0 || offset+16+15 > len(bytes) {
		return false
	}
	for i := 0; i < 15; i++ {
		if bytes[offset+16+i] != expected[i] {
			return false
		}
	}
	return true
}

type systemTemplateBlock struct {
	code uint32
	size int
	name string
}

var systemTemplateBlocks = [16]systemTemplateBlock{
	{0, 64, "FILE INFO      "}, {1, 2048, "SYSTEM DATA    "}, {5, 32800, "MES FLAG       "},
	{6, 4128, "SYSTEMVAR      "}, {7, 1312, "CGFLAG         "}, {8, 2080, "SCENEFLAG      "},
	{9, 16416, "FILMFLAG       "}, {10, 1056, "VOICEFLAG      "}, {11, 1056, "MOVIEFLAG      "},
	{12, 1056, "MUSICFLAG      "}, {13, 6432, "OKIKAE         "}, {14, 4128, "ACHIEVEMENT    "},
	{15, 4128, "TERM           "}, {16, 65568, "CHARAVOICEFLAG "}, {17, 1056, "SYSTEMFLAG2    "},
	{18, 4128, "SELECTMESSAGE  "},
}

// validSystemTemplate checks the factory system archive header chain.
func validSystemTemplate(bytes []byte, version int) bool {
	if len(bytes) < systemTemplateBlocks[0].size {
		return false
	}
	count, ok := readU32(bytes, 32)
	if !ok {
		return false
	}
	if count < 10 || count > uint32(len(systemTemplateBlocks)) ||
		(version == 2 && count > 14) || (version == 3 && count != 16) {
		return false
	}
	offset := 0
	for i := uint32(0); i < count; i++ {
		block := systemTemplateBlocks[i]
		size := block.size
		if block.code == 6 && version == 1 {
			size = 544
		}
		if offset > len(bytes) || size > len(bytes)-offset {
			return false
		}
		gotSize, ok := readU32(bytes, offset)
		if !ok || gotSize != uint32(size) {
			return false
		}
		gotCode, ok := readU32(bytes, offset+4)
		if !ok || gotCode != block.code || !templateSignature(bytes, offset, block.name) {
			return false
		}
		offset += size
	}
	return offset == len(bytes)
}

func templateVersion(root string, trial bool) *int {
	directory := findDirectory(root, "sav")
	if directory == "" {
		return nil
	}
	base := "sysfile"
	if trial {
		base = "tsysfile"
	}
	var selected *int
	for version := 1; version <= 3; version++ {
		name := base
		if version != 1 {
			name += strconv.Itoa(version)
		}
		name += ".org"
		file := findConfigFile(directory, name)
		if file == "" {
			continue
		}
		info, err := os.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 147456 {
			continue
		}
		bytes, err := os.ReadFile(file)
		if err != nil || !validSystemTemplate(bytes, version) {
			continue
		}
		if selected != nil {
			return nil // Multiple valid layouts leave the version undecided.
		}
		value := version
		selected = &value
	}
	return selected
}

func systemFormat(root string, files FileSaveLayout, executable *int) SystemSaveFormat {
	if executable != nil {
		return SystemSaveFormat{Version: *executable, Trial: files.Trial, Source: SystemSaveSourceExecutable}
	}
	if version := templateVersion(root, files.Trial); version != nil {
		return SystemSaveFormat{Version: *version, Trial: files.Trial, Source: SystemSaveSourceTemplate}
	}
	return SystemSaveFormat{Version: files.SystemSaveVersion, Trial: files.Trial, Source: SystemSaveSourceGameFiles}
}

func analyzeLayout(root string, analyzeExecutable bool, fileDefaults func() FileSaveLayout) (*cachedLayout, error) {
	var files FileSaveLayout
	if fileDefaults != nil {
		files = fileDefaults()
	} else {
		files = DefaultFileSaveLayout()
	}
	layout := &cachedLayout{Files: files}
	if analyzeExecutable {
		// Always keep the result, even when empty: that caches "scan done".
		found := AnalyzeExecutableSaveLayout(root)
		layout.Executable = &found
	}
	var executableVersion *int
	if layout.Executable != nil {
		executableVersion = layout.Executable.SystemSaveVersion
	}
	layout.System = systemFormat(root, layout.Files, executableVersion)
	okikae := layout.Files.RegistersOkikae
	if layout.Executable != nil && layout.Executable.RegistersOkikae != nil {
		okikae = *layout.Executable.RegistersOkikae
	}
	index := 0
	if okikae {
		index = 1
	}
	sizes := []ExtensionSize(nil)
	if source := layout.Files.ExtensionSizes[index]; source != nil {
		sizes = make([]ExtensionSize, len(source))
		copy(sizes, source)
	}
	if len(sizes) > PCMaxExtensions {
		return nil, errors.New("Too many PC extensions")
	}
	layout.HasExtensionCodeField = true
	layout.ExtensionSizes = sizes
	if len(sizes) == 0 {
		zero := uint32(0)
		layout.ExtensionCodeBase = &zero
	} else if layout.Executable != nil {
		layout.ExtensionCodeBase = layout.Executable.ExtensionCodeBase
		if exeSizes := layout.Executable.ExtensionSizes; exeSizes != nil {
			limit := len(sizes)
			if len(exeSizes) < limit {
				limit = len(exeSizes)
			}
			for i := 0; i < limit; i++ {
				sizes[i] = ExtensionSize{Bytes: exeSizes[i], Source: ExtensionSizeExecutable}
			}
		}
	}
	return layout, nil
}

func storeLayout(root string, directories [2]string, layout *cachedLayout) string {
	for _, directory := range directories {
		if directory == "" {
			continue
		}
		file := filepath.Join(directory, saveConfigName)
		if writeLayout(file, layout) {
			return file
		}
	}
	if root != "" && directories[0] == "" && directories[1] == "" {
		file := filepath.Join(root, "init", saveConfigName)
		if writeLayout(file, layout) {
			return file
		}
	}
	return ""
}

// ResolveDirectorySaveLayout returns the cached layout when valid, otherwise
// analyzes the installation (optionally the EXE) and stores the result.
func ResolveDirectorySaveLayout(root string, analyzeExecutable bool, fileDefaults func() FileSaveLayout) (DirectorySaveLayout, error) {
	saveLayoutMutex.Lock()
	defer saveLayoutMutex.Unlock()
	directories := configDirectories(root)
	if cached, err := findLayout(directories, true); err != nil {
		return DirectorySaveLayout{}, err
	} else if cached != nil {
		return layoutValues(cached.cache), nil
	}
	layout, err := analyzeLayout(root, analyzeExecutable, fileDefaults)
	if err != nil {
		return DirectorySaveLayout{}, err
	}
	storeLayout(root, directories, layout)
	return layoutValues(layout), nil
}

// ReadSaveLayout inspects an existing cache without generating one.
func ReadSaveLayout(root string) (*SaveLayoutConfig, error) {
	saveLayoutMutex.Lock()
	defer saveLayoutMutex.Unlock()
	cached, err := findLayout(configDirectories(root), true)
	if err != nil || cached == nil {
		return nil, err
	}
	return &SaveLayoutConfig{Layout: layoutValues(cached.cache), File: cached.file}, nil
}

// RegenerateSaveLayout always re-analyzes the EXE before applying fallbacks,
// then rewrites the cache.
func RegenerateSaveLayout(root string, fileDefaults func() FileSaveLayout) (*SaveLayoutConfig, error) {
	saveLayoutMutex.Lock()
	defer saveLayoutMutex.Unlock()
	directories := configDirectories(root)
	cached, err := findLayout(directories, false)
	if err != nil {
		return nil, err
	}
	layout, err := analyzeLayout(root, true, fileDefaults)
	if err != nil {
		return nil, err
	}
	if cached != nil {
		if !writeLayout(cached.file, layout) {
			return nil, nil
		}
		return &SaveLayoutConfig{Layout: layoutValues(layout), File: cached.file}, nil
	}
	file := storeLayout(root, directories, layout)
	if file == "" {
		return nil, nil
	}
	return &SaveLayoutConfig{Layout: layoutValues(layout), File: file}, nil
}

// PCSystemSaveVersions returns {game-file default version, EXE version when
// the resolved source is the executable, else 0}.
func PCSystemSaveVersions(root string, analyzeExecutable bool, fileDefaults func() FileSaveLayout) ([2]int, error) {
	layout, err := ResolveDirectorySaveLayout(root, analyzeExecutable, fileDefaults)
	if err != nil {
		return [2]int{}, err
	}
	exeVersion := 0
	if layout.System.Source == SystemSaveSourceExecutable {
		exeVersion = layout.System.Version
	}
	return [2]int{layout.Files.SystemSaveVersion, exeVersion}, nil
}

// PCSystemSaveFormat returns {resolved archive version, trial edition flag}.
func PCSystemSaveFormat(root string, analyzeExecutable bool, fileDefaults func() FileSaveLayout) ([2]int, error) {
	layout, err := ResolveDirectorySaveLayout(root, analyzeExecutable, fileDefaults)
	if err != nil {
		return [2]int{}, err
	}
	return [2]int{layout.System.Version, boolInt(layout.System.Trial)}, nil
}

// PCSaveConfiguration flattens a layout for FFI-style consumers.
func PCSaveConfiguration(root string, regenerate bool, fileDefaults func() FileSaveLayout) (*PCSaveLayoutConfiguration, error) {
	var config *SaveLayoutConfig
	var err error
	if regenerate {
		config, err = RegenerateSaveLayout(root, fileDefaults)
	} else {
		config, err = ReadSaveLayout(root)
	}
	if err != nil || config == nil {
		return nil, err
	}
	layout := &config.Layout
	sizes := make([]int, 0, len(layout.ExtensionSizes))
	for _, block := range layout.ExtensionSizes {
		sizes = append(sizes, block.Bytes)
	}
	extensionStart := -1
	if layout.ExtensionCodeBase != nil {
		extensionStart = int(*layout.ExtensionCodeBase)
	}
	executable := layout.Executable
	return &PCSaveLayoutConfiguration{
		File: config.File, LayerRecords: uint32(layout.Layers()),
		MessageWidth: layout.MessageWidth(), StatusBytes: layout.StatusBytes(),
		SystemSaveVersion: layout.System.Version, SystemSaveSource: int(layout.System.Source),
		ExecutableLayout: executable.LayerRecords != nil, Okikae: layout.RegistersOkikae(),
		ExecutableMessageWidth: executable.MessageWidth != nil,
		ExecutableStatusBytes:  executable.StatusBytes != nil,
		ExecutableOkikae:       executable.RegistersOkikae != nil,
		ExtensionStartCode:     extensionStart, ExtensionEnabled: layout.ExtensionEnabled(),
		ExtensionSizes: sizes,
	}, nil
}
