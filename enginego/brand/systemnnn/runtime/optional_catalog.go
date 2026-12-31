package runtime

import (
	"os"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/script"
)

const (
	optionalMaxTabs         = 256
	optionalMaxVoiceEntries = 65536
)

// optionalCompare is the source's ASCII case-insensitive byte compare.
func optionalCompare(a, b string) int {
	limit := len(a)
	if len(b) < limit {
		limit = len(b)
	}
	for i := 0; i < limit; i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return int(ca) - int(cb)
		}
	}
	if len(a) == len(b) {
		return 0
	}
	if len(a) < len(b) {
		return -1
	}
	return 1
}

func optionalUnknownTitle(oneByte bool) string {
	if oneByte {
		return "???"
	}
	return "\x81\x48\x81\x48\x81\x48"
}

// TermEntry is one dictionary term row.
type TermEntry struct {
	ID       script.Value
	Title    string
	Type     script.Value
	Sort     script.Value
	TextName string
	Unlocked bool
	IsNew    bool
}

// TermCatalog reads init/printterm.xtx, spt/termList.xtx and term descriptions.
type TermCatalog struct {
	root       string
	encode     FilenameEncoder
	configured bool
	perPage    script.Value
	filters    [][]script.Value
	terms      []TermEntry
	order      []int
}

// NewTermCatalog loads the term catalogue; a missing setup is unconfigured.
func NewTermCatalog(root string, encode FilenameEncoder) (*TermCatalog, error) {
	catalog := &TermCatalog{root: root, encode: encode, perPage: 10}
	path, err := Find(root, "init", "printterm.xtx", encode)
	if err != nil {
		return nil, err
	}
	catalog.configured = path != ""
	settings, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	setup := NewNameListSetup(settings)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	catalog.filters = make([][]script.Value, int(clampValue(setup.Integer("termTypeNumber", 1), 1, optionalMaxTabs)))
	catalog.perPage = clampValue(setup.Integer("termPerPage", 10), 1, TermCount)
	for i := range catalog.filters {
		category := strconv.Itoa(i + 1)
		count := clampValue(setup.Integer("termTypeDataNumber"+category, 1), 0, TermCount)
		for j := script.Value(1); j <= count; j++ {
			kind := setup.Integer("termTypeData"+category+"_"+strconv.FormatInt(int64(j), 10), script.Value(i+1))
			if kind != 0 {
				catalog.filters[i] = append(catalog.filters[i], kind)
			}
		}
	}
	list, err := Read(root, "spt", "termList.xtx", encode)
	if err != nil {
		return nil, err
	}
	cursor := 0
	var fields [4]string
	for {
		ok, err := ReadNameRow(list, &cursor, fields[:])
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if len(catalog.terms) >= TermCount {
			return nil, optionalError("Term list exceeds TERM slot count")
		}
		catalog.terms = append(catalog.terms, TermEntry{
			ID:       script.Value(len(catalog.terms)),
			Title:    fields[0],
			Type:     NameNumber(fields[1]),
			Sort:     NameNumber(fields[2]),
			TextName: fields[3],
		})
	}
	catalog.order = make([]int, len(catalog.terms))
	for i := range catalog.order {
		catalog.order[i] = i
	}
	// commonPrintTerm sets sort-by-title only, leaving type and param
	// available for filtering and data respectively.
	sort.SliceStable(catalog.order, func(a, b int) bool {
		return optionalCompare(catalog.terms[catalog.order[a]].Title,
			catalog.terms[catalog.order[b]].Title) < 0
	})
	return catalog, nil
}

// Configured reports whether printterm.xtx exists.
func (c *TermCatalog) Configured() bool { return c.configured }

// CategoryCount returns the filter tab count.
func (c *TermCatalog) CategoryCount() int { return len(c.filters) }

// PerPage returns the configured rows per page.
func (c *TermCatalog) PerPage() script.Value { return c.perPage }

// UnknownTitle returns the placeholder for an unknown one-byte or CP932 title.
func (c *TermCatalog) UnknownTitle(oneByte bool) string { return optionalUnknownTitle(oneByte) }

// Entries returns the terms of a category with live unlock state.
func (c *TermCatalog) Entries(category script.Value, runtime *Context) []TermEntry {
	if category < 0 || int(category) >= len(c.filters) {
		return nil
	}
	filter := c.filters[category]
	progress := runtime.OptionalProgressView()
	var rows []TermEntry
	for _, id := range c.order {
		term := c.terms[id]
		if len(filter) == 0 || containsValue(filter, term.Type) {
			rows = append(rows, termWithProgress(term, progress))
		}
	}
	return rows
}

// Entry returns one term with live unlock state.
func (c *TermCatalog) Entry(id script.Value, runtime *Context) (TermEntry, bool) {
	if id < 0 || int(id) >= len(c.terms) {
		return TermEntry{}, false
	}
	return termWithProgress(c.terms[id], runtime.OptionalProgressView()), true
}

// Text returns the description lines of a term.
func (c *TermCatalog) Text(id script.Value) ([]string, error) {
	if id < 0 || int(id) >= len(c.terms) {
		return nil, nil
	}
	name := normalizeCP932Path(c.terms[id].TextName)
	if name == "" {
		return nil, nil
	}
	path := FindNameList(c.root, "nya/term/"+name+".xtx", c.encode)
	data, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	var lines []string
	cursor := 0
	for {
		line, ok, err := BoundedNameToken(data, &cursor)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if len(lines) >= TermCount {
			return nil, optionalError("Term description exceeds line limit")
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func termWithProgress(term TermEntry, progress *OptionalProgress) TermEntry {
	term.Unlocked = progress.TermUnlocked(term.ID)
	term.IsNew = term.Unlocked && !progress.TermRead(term.ID)
	return term
}

// VoiceFlagRange is a variant group of voiceflag.tbl rows.
type VoiceFlagRange struct {
	First int
	End   int
}

type voiceFlagRow struct {
	Name  string
	Flag  script.Word
	Range VoiceFlagRange
}

// VoiceFlagTable indexes spt/voiceflag.tbl. Records are sorted by raw
// filename; a nonzero short at offset 10 points back to the first variant and
// offset 12 is the SYS flag id.
type VoiceFlagTable struct {
	rows []voiceFlagRow
}

// NewVoiceFlagTable loads the voice flag table; a missing file is empty.
func NewVoiceFlagTable(root string, encode FilenameEncoder) (*VoiceFlagTable, error) {
	table := &VoiceFlagTable{}
	path, err := Find(root, "spt", "voiceflag.tbl", encode)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return table, nil
	}
	const headerBytes, recordBytes = 32, 16
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	length := info.Size()
	if length < headerBytes || length > headerBytes+VoiceFlagCount*recordBytes {
		return nil, optionalError("Invalid voiceflag.tbl extent")
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if int64(len(bytes)) != length {
		return nil, optionalError("Cannot read complete voiceflag.tbl")
	}
	byteAt := func(offset int) script.Word { return script.Word(bytes[offset]) }
	wordAt := func(offset int) script.Word {
		return byteAt(offset) | byteAt(offset+1)<<8 | byteAt(offset+2)<<16 | byteAt(offset+3)<<24
	}
	count := int(wordAt(16))
	if !strings.HasPrefix(string(bytes[:16]), "VOICEFLAGANDNAME") ||
		count > VoiceFlagCount || len(bytes) != headerBytes+count*recordBytes {
		return nil, optionalError("Invalid voiceflag.tbl header or record count")
	}
	table.rows = make([]voiceFlagRow, 0, count)
	first := 0
	for i := 0; i < count; i++ {
		offset := headerBytes + i*recordBytes
		field := bytes[offset : offset+10]
		end := -1
		for j, b := range field {
			if b == 0 {
				end = j
				break
			}
		}
		if end == 0 || end < 0 {
			return nil, optionalError("Invalid voiceflag.tbl filename")
		}
		filename := string(field[:end])
		if len(table.rows) != 0 && optionalCompare(table.rows[len(table.rows)-1].Name, filename) > 0 {
			return nil, optionalError("Unsorted voiceflag.tbl records")
		}
		delta := int(byteAt(offset + 10))
		delta |= int(byteAt(offset+11)) << 8
		if delta == 0 {
			first = i
		}
		if delta > 32767 || delta != i-first {
			return nil, optionalError("Invalid voiceflag.tbl variant group")
		}
		table.rows = append(table.rows, voiceFlagRow{Name: filename, Flag: wordAt(offset + 12),
			Range: VoiceFlagRange{First: first}})
	}
	end := len(table.rows)
	for i := len(table.rows); i > 0; {
		i--
		group := &table.rows[i].Range
		group.End = end
		if group.First == i {
			end = i
		}
	}
	return table, nil
}

// Size returns the row count.
func (t *VoiceFlagTable) Size() int { return len(t.rows) }

// Range binary-searches the variant group of a filename.
func (t *VoiceFlagTable) Range(filename string) (VoiceFlagRange, bool) {
	if len(t.rows) == 0 {
		return VoiceFlagRange{}, false
	}
	first, last := 0, len(t.rows)-1
	for first < last {
		middle := first + (last-first)/2
		order := optionalCompare(filename, t.rows[middle].Name)
		if order == 0 {
			return t.rows[middle].Range, true
		}
		if order < 0 {
			last = middle
		} else {
			first = middle
		}
		// Match the source's last-row check without an iteration cap.
		if first+1 == last {
			if optionalCompare(filename, t.rows[last].Name) == 0 {
				return t.rows[last].Range, true
			}
			break
		}
	}
	if optionalCompare(filename, t.rows[first].Name) == 0 {
		return t.rows[first].Range, true
	}
	return VoiceFlagRange{}, false
}

// Played reports whether any flag in a group was played.
func (t *VoiceFlagTable) Played(group VoiceFlagRange, progress *OptionalProgress) bool {
	if group.End > len(t.rows) {
		return false
	}
	for i := group.First; i < group.End; i++ {
		flag := t.rows[i].Flag
		if flag < VoiceFlagCount && progress.VoicePlayed(script.Value(flag)) {
			return true
		}
	}
	return false
}

// VoiceEntry is one row of the voice listener.
type VoiceEntry struct {
	Character     script.Value
	ID            script.Value
	Control       string
	Filename      string
	Title         string
	Played        bool
	Available     bool
	FlagDependent bool
	ValidSource   bool
}

// VoiceResolveVariable resolves a control name to a voice type.
type VoiceResolveVariable func(name string) script.Value

// VoiceReadVariable reads a numeric voice-type switch.
type VoiceReadVariable func(id script.Value) script.Value

type voiceItem struct {
	Entry      VoiceEntry
	Numeric    script.Value
	HasNumeric bool
	Flags      VoiceFlagRange
	HasFlags   bool
}

// VoiceCatalog reads init/listenvoice.xtx and nya/charaVoiceList*.xtx.
type VoiceCatalog struct {
	flags             *VoiceFlagTable
	flagTableError    string
	missingFlagRanges int
	characters        [][]voiceItem
	unknown           string
	hasUnknown        bool
	configured        bool
	perPage           script.Value
}

// NewVoiceCatalog loads the voice catalogue. A broken voiceflag.tbl is
// recorded rather than fatal, like the source's caught exception.
func NewVoiceCatalog(root string, encode FilenameEncoder) (*VoiceCatalog, error) {
	catalog := &VoiceCatalog{perPage: 10}
	if flags, err := NewVoiceFlagTable(root, encode); err != nil {
		catalog.flagTableError = err.Error()
	} else {
		catalog.flags = flags
	}
	path, err := Find(root, "init", "listenvoice.xtx", encode)
	if err != nil {
		return nil, err
	}
	catalog.configured = path != ""
	settings, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	setup := NewNameListSetup(settings)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	catalog.unknown, catalog.hasUnknown = setup.Field("unknownVoice")
	characterCount := clampValue(setup.Integer("voiceCharaNumber", 1), 1, optionalMaxTabs)
	catalog.perPage = clampValue(setup.Integer("voicePerPage", 10), 1, optionalMaxVoiceEntries)
	catalog.characters = make([][]voiceItem, int(characterCount))
	total := 0
	for i := range catalog.characters {
		list, err := Read(root, "nya", "charaVoiceList"+strconv.Itoa(i+1)+".xtx", encode)
		if err != nil {
			return nil, err
		}
		cursor := 0
		var fields [3]string
		character := &catalog.characters[i]
		for {
			ok, err := ReadNameRow(list, &cursor, fields[:])
			if err != nil {
				return nil, err
			}
			if !ok {
				break
			}
			total++
			if total > optionalMaxVoiceEntries {
				return nil, optionalError("Voice list exceeds entry limit")
			}
			numeric := fields[0] != "" && fields[0][0] >= '0' && fields[0][0] <= '9'
			item := voiceItem{}
			if numeric {
				item.Numeric = NameNumber(fields[0])
				item.HasNumeric = true
			}
			if catalog.flags != nil {
				item.Flags, item.HasFlags = catalog.flags.Range(fields[1])
			}
			if item.HasNumeric && item.Numeric == 1 && catalog.flags != nil && !item.HasFlags {
				catalog.missingFlagRanges++
			}
			entry := VoiceEntry{
				Character: script.Value(i),
				ID:        script.Value(len(*character)),
				Control:   fields[0],
				Filename:  fields[1],
				Title:     fields[2],
			}
			entry.ValidSource = normalizeCP932Path(entry.Filename) != ""
			item.Entry = entry
			*character = append(*character, item)
		}
	}
	return catalog, nil
}

// Configured reports whether listenvoice.xtx exists.
func (c *VoiceCatalog) Configured() bool { return c.configured }

// CharacterCount returns the configured character tab count.
func (c *VoiceCatalog) CharacterCount() int { return len(c.characters) }

// EntryCount returns the row count for one character.
func (c *VoiceCatalog) EntryCount(character script.Value) int {
	if character < 0 || int(character) >= len(c.characters) {
		return 0
	}
	return len(c.characters[character])
}

// HasFlagTable reports a non-empty parsed voiceflag.tbl.
func (c *VoiceCatalog) HasFlagTable() bool { return c.flags != nil && c.flags.Size() != 0 }

// FlagTableError returns the caught voiceflag.tbl error, if any.
func (c *VoiceCatalog) FlagTableError() string { return c.flagTableError }

// MissingFlagRanges counts type-1 voices with no flag group.
func (c *VoiceCatalog) MissingFlagRanges() int { return c.missingFlagRanges }

// PerPage returns the configured rows per page.
func (c *VoiceCatalog) PerPage() script.Value { return c.perPage }

// UnknownTitle returns the configured unknown title or the encoded fallback.
func (c *VoiceCatalog) UnknownTitle(oneByte bool) string {
	if c.hasUnknown {
		return c.unknown
	}
	return optionalUnknownTitle(oneByte)
}

// Entries resolves every voice of one character.
func (c *VoiceCatalog) Entries(character script.Value, runtime *Context,
	resolve VoiceResolveVariable, read VoiceReadVariable) []VoiceEntry {
	if character < 0 || int(character) >= len(c.characters) {
		return nil
	}
	progress := runtime.OptionalProgressView()
	items := c.characters[character]
	rows := make([]VoiceEntry, 0, len(items))
	for i := range items {
		rows = append(rows, c.withProgress(items[i], progress, resolve, read))
	}
	return rows
}

// Entry resolves one voice row.
func (c *VoiceCatalog) Entry(character, id script.Value, runtime *Context,
	resolve VoiceResolveVariable, read VoiceReadVariable) (VoiceEntry, bool) {
	if character < 0 || int(character) >= len(c.characters) ||
		id < 0 || int(id) >= len(c.characters[character]) {
		return VoiceEntry{}, false
	}
	return c.withProgress(c.characters[character][id], runtime.OptionalProgressView(), resolve, read), true
}

func (c *VoiceCatalog) withProgress(voice voiceItem, progress *OptionalProgress,
	resolve VoiceResolveVariable, read VoiceReadVariable) VoiceEntry {
	entry := voice.Entry
	kind := script.Value(-1)
	if voice.HasNumeric {
		kind = voice.Numeric
	} else if resolve != nil {
		kind = resolve(entry.Control)
	}
	entry.FlagDependent = kind == 1
	entry.ValidSource = entry.ValidSource && (!entry.FlagDependent || voice.HasFlags)
	entry.Played = entry.FlagDependent && c.flags != nil && voice.HasFlags &&
		c.flags.Played(voice.Flags, progress)
	entry.Available = entry.ValidSource && (kind <= 0 || entry.Played ||
		(kind > 1 && read != nil && read(kind) != 0))
	return entry
}

func containsValue(values []script.Value, wanted script.Value) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

type optionalError string

func (e optionalError) Error() string { return string(e) }
