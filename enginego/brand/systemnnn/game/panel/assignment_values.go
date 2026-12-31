package panel

import (
	"math"
	"strconv"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
)

// Original character numbers in portrait order: 東5, まりか8, 那津美9, 涼10,
// 田上11, 江梨衣12, アナベラ13, Dust15. Other slots retain the PC helper
// defaults.
var characterIDs = [8]int{5, 8, 9, 10, 11, 12, 13, 15}

// portraitIDs maps characterIDs to the sys/ta_resultchara<N><state> atlas.
var portraitIDs = [8]int{2, 1, 3, 4, 6, 5, 7, 8}

// All UI strings stay in the game's CP932 byte encoding, exactly as the
// original PE data stores them.
var peopleNames = [4]string{
	"\x82\xb5\x82\xb8\x82\xe9", // しずる
	"\x8e\x6f\x96\x85",         // 姉妹
	"",
	"\x97\x49\x8d\x81", // 悠香
}

var placeNames = [9]string{
	"\x8d\xb2\x94\x8c\x93\x40",
	"\x90\xb9\x83\x86\x83\x8a\x83\x41\x83\x93\x8f\x97\x8a\x77\x89\x80",
	"\x8f\x5a\x91\xee\x8a\x58",
	"\x90\xe7\x8d\xbb\x91\x71\x92\x86\x89\x9b\x92\xca\x82\xe8",
	"\x90\xe7\x8d\xbb\x91\x71\x91\x8d\x8d\x87\x95\x61\x89\x40",
	"\x90\xe7\x8d\xbb\x91\x71\x83\x5e\x83\x8f\x81\x5b\x97\x5c\x92\xe8\x92\x6e",
	"\x82\x72\x82\x64\x82\x77\x82\x63\x82\x64\x82\x60\x82\x6c\x82\x6e\x82\x6d",
	"\x82\x76\x82\x68\x82\x6d\x82\x73\x82\x64\x82\x71\x82\x67\x82\x64\x82\x60\x82\x71\x82\x73\x82\x72",
	"\x9f\x4e\x96\xd8\x8c\xf6\x89\x80",
}

var characterNames = [8]string{
	"\x93\x8c",
	"\x82\xdc\x82\xe8\x82\xa9",
	"\x93\xdf\x92\xc3\x94\xfc",
	"\x97\xc1",
	"\x93\x63\x8f\xe3",
	"\x8d\x5d\x97\x9c\x88\xdf",
	"\x83\x41\x83\x69\x83\x78\x83\x89",
	"\x82\x63\x82\x95\x82\x93\x82\x94",
}

const (
	visibleSuffix     = "\x95\x5c\x8e\xa6"
	positionSuffix    = "\x88\xca\x92\x75"
	destinationSuffix = "\x88\xda\x93\xae\x90\xe6"
	targetSuffix      = "\x8a\xd7\x97\x8e\x91\xce\x8f\xdb"
	statusSuffix      = "\x8f\xf3\x91\xd4"
	submissionSuffix  = "\x95\x9e\x8f\x5d\x93\x78"
	gainSuffix        = "\x83\x41\x83\x62\x83\x76\x93\x78"
)

// AssignmentValues is the script-visible state the map displays.
type AssignmentValues struct {
	Date             nnnruntime.DateValues
	SlowPattern      int
	CharacterVisible [4]bool // 0=しずる, 1=姉妹, 2 unused, 3=悠香
	Position         [4]int
	AreaVisible      [9]bool
	AreaTarget       [9]int
	AreaState        [9]int
	CharacterState   [29]int
	Submission       [29]int
	Gain             [29]int
}

// NewAssignmentValues returns the reference defaults: helper character state
// starts at 1 while submission/gain are unset (-1); visible area state is 1.
// The C++ default constructor applied these same fills.
func NewAssignmentValues() AssignmentValues {
	var values AssignmentValues
	values.SlowPattern = 1
	for i := range values.CharacterState {
		values.CharacterState[i] = 1
		values.Submission[i] = -1
		values.Gain[i] = -1
	}
	for i := range values.AreaState {
		values.AreaState[i] = 1
	}
	return values
}

// ReadAssignmentValues reads all map variables through read. slowPattern is
// the host's animation speed (the original passes the script's slow mode).
// Missing bindings, an invalid date or out-of-range values return false.
func ReadAssignmentValues(read ReadVariable, slowPattern int) (AssignmentValues, bool) {
	if read == nil {
		return AssignmentValues{}, false
	}
	dateRead := nnnruntime.DateReadVariable(func(name string) (int, bool) {
		value, ok := read(name)
		return int(value), ok
	})
	date, ok := nnnruntime.ReadDateValues(dateRead)
	if !ok {
		return AssignmentValues{}, false
	}
	result := NewAssignmentValues()
	result.Date = date
	result.SlowPattern = slowPattern
	get := func(prefix, suffix string, value *int) bool {
		found, ok := read(prefix + suffix)
		if !ok {
			return false
		}
		*value = int(found)
		return true
	}
	for i := range peopleNames {
		if i == 2 {
			continue // The unused slot has no script variables.
		}
		show := 0
		if !get(peopleNames[i], visibleSuffix, &show) ||
			!get(peopleNames[i], positionSuffix, &result.Position[i]) {
			return AssignmentValues{}, false
		}
		result.CharacterVisible[i] = show == 1
	}
	for i := range placeNames {
		show := 0
		if !get(placeNames[i], visibleSuffix, &show) ||
			!get(placeNames[i], targetSuffix, &result.AreaTarget[i]) {
			return AssignmentValues{}, false
		}
		if i >= 1 && i <= 4 {
			if !get(placeNames[i], statusSuffix, &result.AreaState[i]) {
				return AssignmentValues{}, false
			}
		}
		result.AreaVisible[i] = show == 1
	}
	for i := range characterNames {
		id := characterIDs[i]
		if !get(characterNames[i], statusSuffix, &result.CharacterState[id]) ||
			!get(characterNames[i], submissionSuffix, &result.Submission[id]) ||
			!get(characterNames[i], gainSuffix, &result.Gain[id]) {
			return AssignmentValues{}, false
		}
	}
	if !validValues(result) {
		return AssignmentValues{}, false
	}
	return result, true
}

// validValues mirrors the reference guards. Unused slots are intentionally not
// checked: hidden characters and areas keep whatever the script left there.
func validValues(values AssignmentValues) bool {
	if _, ok := nnnruntime.NewDateCard(values.Date); !ok {
		return false
	}
	if values.SlowPattern <= 0 || values.SlowPattern > math.MaxInt32/32 {
		return false
	}
	if values.CharacterVisible[2] {
		return false
	}
	for i := range values.Position {
		if values.CharacterVisible[i] && (values.Position[i] < 0 || values.Position[i] > 9) {
			return false
		}
	}
	for _, id := range characterIDs {
		if values.Gain[id] > (math.MaxInt32-100)/5 {
			return false
		}
	}
	return true
}

// destinationNames are the four script variables the map writes when the
// action button completes. Slot 2 is unused and stays empty.
var destinationNames = [4]string{
	peopleNames[0] + destinationSuffix,
	peopleNames[1] + destinationSuffix,
	"",
	peopleNames[3] + destinationSuffix,
}

// AssignmentDestinationName returns the destination variable for a character
// slot, or an empty string for an unused/out-of-range slot.
func AssignmentDestinationName(slot uint) string {
	if slot >= uint(len(destinationNames)) {
		return ""
	}
	return destinationNames[slot]
}

var assignmentVariableNames = buildAssignmentVariableNames()

// AssignmentVariableNames returns the original script variables the panel
// requires. The slice is shared and must be treated as read-only.
func AssignmentVariableNames() []string {
	return assignmentVariableNames
}

func buildAssignmentVariableNames() []string {
	dateNames := nnnruntime.DateVariableNames()
	names := make([]string, 0, 59)
	for _, name := range dateNames {
		names = append(names, name)
	}
	for _, person := range peopleNames {
		if person == "" {
			continue
		}
		for _, suffix := range [3]string{visibleSuffix, positionSuffix, destinationSuffix} {
			names = append(names, person+suffix)
		}
	}
	for i, place := range placeNames {
		names = append(names, place+visibleSuffix, place+targetSuffix)
		if i >= 1 && i <= 4 {
			names = append(names, place+statusSuffix)
		}
	}
	for _, character := range characterNames {
		names = append(names, character+statusSuffix, character+submissionSuffix, character+gainSuffix)
	}
	return names
}

var assignmentAssets = buildAssignmentAssets()

// AssignmentAssets returns every image the panel can reference. The slice is
// shared and must be treated as read-only.
func AssignmentAssets() []string {
	return assignmentAssets
}

func buildAssignmentAssets() []string {
	assets := []string{
		"sys/day_bg01", "sys/day_bg02", "sys/map_bg01", "sys/map_bg02",
		"sys/ta_font_01", "sys/ta_font_02", "sys/ta_day_pt01", "sys/ta_mugen01", "sys/ta_mugen02",
		"sys/ta_bloodpower01", "sys/ta_bloodbar01", "sys/ta_bloodpowpt01", "sys/ta_bloodpowpt02", "sys/ta_bloodpowpt03",
		"sys/ta_moon_base01", "sys/ta_moon_base02", "sys/ta_moon_pt01", "sys/ta_sysmenu1_base01", "sys/ta_sysmenu1_bt01",
		"sys/ta_action_bt1", "sys/ta_resultbar01",
	}
	for i := 1; i <= 10; i++ {
		assets = append(assets, numbered("sys/ta_day_moon", i))
	}
	for i := 1; i <= 9; i++ {
		for _, prefix := range [2]string{"sys/ta_area_bt", "sys/ta_area_sym"} {
			assets = append(assets, numbered(prefix, i))
		}
	}
	for i := 1; i <= 6; i++ {
		for _, prefix := range [2]string{"sys/ta_area_effect", "sys/area_effect"} {
			assets = append(assets, numbered(prefix, i))
		}
	}
	for i := 1; i <= 3; i++ {
		assets = append(assets, numbered("sys/ta_charaicon", i))
	}
	for i := 1; i <= 8; i++ {
		for j := 1; j <= 3; j++ {
			// std::to_string, unlike numbered(), is not zero padded.
			assets = append(assets, "sys/ta_resultchara"+strconv.Itoa(i)+strconv.Itoa(j))
		}
	}
	return assets
}

// RecognizeAssignmentContract is the pure capability check: six EXT blocks of
// the exact sizes, each private command registered once, and every variable
// and asset present. The caller owns cached configuration/resource lookup.
func RecognizeAssignmentContract(commands []string, extensionCount int, sizes []int,
	hasVariable, hasAsset HasName) bool {
	if extensionCount != 6 || len(sizes) != 6 || hasVariable == nil || hasAsset == nil {
		return false
	}
	for i, size := range sizes {
		if size != AssignmentBlockSizes[i] {
			return false
		}
	}
	for _, name := range [3]string{"printdate", "selectplace", "result"} {
		count := 0
		for _, command := range commands {
			if command == name {
				count++
			}
		}
		if count != 1 {
			return false
		}
	}
	for _, name := range assignmentVariableNames {
		if !hasVariable(name) {
			return false
		}
	}
	for _, name := range assignmentAssets {
		if !hasAsset(name) {
			return false
		}
	}
	return true
}

// key concatenates a CP932 prefix and suffix without decoding either.
func key(prefix, suffix string) string {
	return prefix + suffix
}

// numbered mirrors the original "%02d" asset naming.
func numbered(prefix string, index int) string {
	number := strconv.Itoa(index)
	if len(number) < 2 {
		number = "0" + number
	}
	return prefix + number
}

// numberedRange precomputes "%02d" asset names for the hot render path.
func numberedRange(prefix string, count int) []string {
	names := make([]string, count)
	for i := range names {
		names[i] = numbered(prefix, i+1)
	}
	return names
}
