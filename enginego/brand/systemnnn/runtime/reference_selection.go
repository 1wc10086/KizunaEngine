package runtime

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/script"
)

// ReferenceSetup supplies game setup numbers and original-byte strings.
type ReferenceSetup struct {
	Number func(key string, fallback int) int
	Text   func(key, fallback string) string
}

// ReferenceRead reads a script variable by its original byte name.
type ReferenceRead func(variable string) script.Value

// ReferenceWrite writes a script variable by its original byte name.
type ReferenceWrite func(variable string, value script.Value)

// ReferenceEnabled is the row flag for an unlocked entry.
const ReferenceEnabled = 1

// ReferenceRow is one hint/zukan row.
type ReferenceRow struct {
	ID     int
	Flags  int
	Label  string
	Asset  string
	Detail string
}

// ReferencePage is one page of hint/zukan rows. Page indices are zero-based;
// group and row IDs start at 1.
type ReferencePage struct {
	Page      int
	Pages     int
	Group     int
	Selection int
	Rows      []ReferenceRow
}

// ReferenceFlag reads a named flag, treating an empty name or nil reader as
// false.
func ReferenceFlag(read ReferenceRead, variable string) bool {
	return variable != "" && read != nil && read(variable) != 0
}

// Hints is the hint (reference) selector/printer.
type Hints struct {
	selectSetup ReferenceSetup
	printSetup  ReferenceSetup
}

// NewHints binds the selection and printing setup sources.
func NewHints(selectSetup, printSetup ReferenceSetup) *Hints {
	return &Hints{selectSetup: selectSetup, printSetup: printSetup}
}

// Unlocked reports whether a hint group is unlocked.
func (h *Hints) Unlocked(read ReferenceRead, group int) bool {
	return group >= 1 && group <= h.groupCount() &&
		ReferenceFlag(read, h.selectSetup.Text("group"+strconv.Itoa(group)+"Flag", ""))
}

// HasGroup reports whether a group exists in the print configuration.
func (h *Hints) HasGroup(group int) bool {
	return group >= 1 && group <= clampInt(h.printSetup.Number("hintAllNumber", 1), 0, 256)
}

// Groups lists unlocked hint groups.
func (h *Hints) Groups(read ReferenceRead) ReferencePage {
	var result ReferencePage
	count := h.groupCount()
	asset := ""
	for id := 1; id <= count; id++ {
		key := "group" + strconv.Itoa(id)
		asset = h.selectSetup.Text(key+"FileName", asset)
		if ReferenceFlag(read, h.selectSetup.Text(key+"Flag", "")) {
			result.Rows = append(result.Rows, ReferenceRow{
				ID: id, Flags: ReferenceEnabled, Label: h.selectSetup.Text(key+"Name", ""), Asset: asset,
			})
		}
	}
	return result
}

// Pictures lists the hint pictures of a group page.
func (h *Hints) Pictures(read ReferenceRead, group, page int) ReferencePage {
	var result ReferencePage
	if !h.HasGroup(group) {
		return result
	}
	result.Group = group
	perPage := clampInt(h.printSetup.Number("picNumX", 2), 1, 64) *
		clampInt(h.printSetup.Number("picNumY", 1), 1, 64)
	key := "hint" + strconv.Itoa(group)
	count := clampInt(h.printSetup.Number(key+"Number", 1), 0, 4096)
	result.Pages = 1
	if count > 0 {
		result.Pages = (count + perPage - 1) / perPage
	}
	if result.Pages < 1 {
		result.Pages = 1
	}
	result.Page = clampInt(page, 0, result.Pages-1)
	locked := h.printSetup.Text("nopicFilename", "")
	first := result.Page*perPage + 1
	end := first + perPage
	if end > count+1 {
		end = count + 1
	}
	for id := first; id < end; id++ {
		suffix := strconv.Itoa(id)
		seen := ReferenceFlag(read, h.printSetup.Text(key+"flag"+suffix, ""))
		row := ReferenceRow{ID: id, Asset: locked}
		if seen {
			row.Flags = ReferenceEnabled
			row.Asset = h.printSetup.Text(key+"filename"+suffix, "")
		}
		result.Rows = append(result.Rows, row)
	}
	return result
}

func (h *Hints) groupCount() int {
	return clampInt(h.selectSetup.Number("groupNumber", 1), 0, 256)
}

// MaxZukanEntries is the verified zukan entry limit.
const MaxZukanEntries = 4096

// DefaultZukanVariable is the CP932 "図鑑番号" selection variable.
const DefaultZukanVariable = "\x90\x7d\x8a\xd3\x94\xd4\x8d\x86"

const (
	zukanBitsPerVariable = 30
	// defaultZukanAppear is the CP932 "図鑑見たフラグ" seen flag.
	defaultZukanAppear = "\x90\x7d\x8a\xd3\x8c\xa9\x82\xbd\x83\x74\x83\x89\x83\x4f"
)

// Zukan is the gallery/encyclopedia grid and selection.
type Zukan struct {
	setup ReferenceSetup
}

// NewZukan binds the setup source.
func NewZukan(setup ReferenceSetup) *Zukan { return &Zukan{setup: setup} }

// SelectionVariable returns the variable holding the selected entry.
func (z *Zukan) SelectionVariable() string {
	return z.setup.Text("returnVarName", DefaultZukanVariable)
}

// Grid builds the visible grid page. A nonzero selection returns an empty
// page carrying that selection (the detail view is open).
func (z *Zukan) Grid(read ReferenceRead, selection int) ReferencePage {
	var result ReferencePage
	count := z.entryCount()
	result.Selection = clampInt(selection, 0, count)
	if result.Selection != 0 {
		return result
	}
	sheet := z.setup.Text("filenameSeat", "")
	selectable := z.selectableCount()
	for first := 1; first <= count; first += zukanBitsPerVariable {
		variable := z.appearVariable(first)
		if variable == "" {
			continue
		}
		bits := script.Value(0)
		if read != nil {
			bits = read(variable)
		}
		end := first + zukanBitsPerVariable
		if end > count+1 {
			end = count + 1
		}
		for id := first; id < end; id++ {
			if bits&zukanBit(id) != 0 {
				flags := 0
				if id <= selectable {
					flags = ReferenceEnabled
				}
				result.Rows = append(result.Rows, ReferenceRow{ID: id, Flags: flags, Asset: sheet})
			}
		}
	}
	return result
}

// Choose selects an unlocked entry.
func (z *Zukan) Choose(read ReferenceRead, write ReferenceWrite, id int) bool {
	if id < 1 || id > z.entryCount() || id > z.selectableCount() {
		return false
	}
	variable := z.appearVariable(id)
	if variable == "" || read == nil || read(variable)&zukanBit(id) == 0 {
		return false
	}
	result := z.SelectionVariable()
	if result != "" && write != nil {
		write(result, script.Value(id))
	}
	return true
}

// Clear resets the selection variable.
func (z *Zukan) Clear(write ReferenceWrite) {
	variable := z.SelectionVariable()
	if variable != "" && write != nil {
		write(variable, 0)
	}
}

// Unlock marks an entry as seen.
func (z *Zukan) Unlock(read ReferenceRead, write ReferenceWrite, id int) bool {
	blocks := (z.entryCount() + zukanBitsPerVariable - 1) / zukanBitsPerVariable
	if id < 1 || id > blocks*zukanBitsPerVariable {
		return false
	}
	variable := z.appearVariable(id)
	if variable != "" && read != nil && write != nil {
		write(variable, read(variable)|zukanBit(id))
	}
	return true
}

func zukanBit(id int) script.Value {
	return script.Value(1) << uint((id-1)%zukanBitsPerVariable)
}

func (z *Zukan) entryCount() int {
	return clampInt(z.setup.Number("zukanNumber", 1), 0, MaxZukanEntries)
}

func (z *Zukan) selectableCount() int {
	return clampInt(z.setup.Number("zukanNumberX", 5), 0, MaxZukanEntries) *
		clampInt(z.setup.Number("zukanNumberY", 4), 0, MaxZukanEntries)
}

func (z *Zukan) appearVariable(id int) string {
	block := (id-1)/zukanBitsPerVariable + 1
	fallback := defaultZukanAppear
	if block == 1 {
		fallback = z.setup.Text("appearVarName", defaultZukanAppear)
	}
	return z.setup.Text("appearVarName"+strconv.Itoa(block), fallback)
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
