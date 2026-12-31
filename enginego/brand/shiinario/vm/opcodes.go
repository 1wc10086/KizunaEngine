package vm

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"kizuna/enginego/brand/shiinario/data"
)

// The opcode tables are owned by the shiinario/data package, which embeds the
// 18 ScnOps/*.tsv files copied from OpenShiina. This package parses those raw
// tables into typed layouts; it keeps no copy of its own.

// maxRawLayoutBytes bounds the size field of a "bN" layout item so that a
// corrupt table cannot make the decoder advance an unbounded distance.
const maxRawLayoutBytes = 1 << 20

// LayoutKind is the kind of one item of an opcode's operand signature.
type LayoutKind uint8

const (
	// LayoutOperand is "V": one typed operand.
	LayoutOperand LayoutKind = iota
	// LayoutRawBytes is "b1" / "b2" / "b4" / ...: raw bytes, Size of them.
	LayoutRawBytes
	// LayoutCounted is "N2V": a uint16 count followed by that many operands.
	LayoutCounted
	// LayoutSwitch is "SW": a switch table (relative end, index operand,
	// then targets up to that end).
	LayoutSwitch
	// LayoutCase is "CASE": one case entry of a case table.
	LayoutCase
	// LayoutUpToFF is "VARGS": operands up to an FF terminator byte.
	LayoutUpToFF
	// LayoutUpToMinus1 is "M1V": operands up to a constant -1 operand.
	LayoutUpToMinus1
	// LayoutSprite234 is "SPRITE234": opcode 04BD of the older engines, whose
	// operand count depends on its flags operand.
	LayoutSprite234
	// LayoutGlyph250 is "GLYPH250": opcode 009C of v2.50, which carries three
	// more operands only for a text glyph.
	LayoutGlyph250
)

// String returns the table spelling of the layout kind.
func (k LayoutKind) String() string {
	switch k {
	case LayoutOperand:
		return "V"
	case LayoutRawBytes:
		return "bN"
	case LayoutCounted:
		return "N2V"
	case LayoutSwitch:
		return "SW"
	case LayoutCase:
		return "CASE"
	case LayoutUpToFF:
		return "VARGS"
	case LayoutUpToMinus1:
		return "M1V"
	case LayoutSprite234:
		return "SPRITE234"
	case LayoutGlyph250:
		return "GLYPH250"
	default:
		return fmt.Sprintf("LayoutKind(%d)", uint8(k))
	}
}

// LayoutItem is one item of an opcode's operand signature. Size is meaningful
// only when Kind is LayoutRawBytes.
type LayoutItem struct {
	Kind LayoutKind
	Size int
}

// Layout is the operand signature of one opcode as the selected engine version
// decodes it. Callers must treat a Layout returned by Layout as read-only.
type Layout []LayoutItem

// Opcodes is one engine version's opcode table. It is immutable after Load.
type Opcodes struct {
	name    string
	layouts map[uint16]Layout
}

// Name returns the table name, for example "ops_v247".
func (o *Opcodes) Name() string { return o.name }

// Layout returns the layout for op, or false when the table has no such
// opcode. Opcode numbers are uint16; values outside the table are unknown.
func (o *Opcodes) Layout(op uint16) (Layout, bool) {
	if o == nil {
		return nil, false
	}
	layout, ok := o.layouts[op]
	return layout, ok
}

// HasLayout reports whether the table defines op.
func (o *Opcodes) HasLayout(op uint16) bool {
	_, ok := o.Layout(op)
	return ok
}

// TableName returns the opcode table an engine version uses, following
// ScnOpcodes::TableName. version is as RIO.INI names it ("2.45"); game is the
// scheme's display name, needed only to distinguish the two v2.36 builds.
func TableName(version, game string) string {
	switch {
	case strings.HasPrefix(version, "2.36") && v236a(game):
		return "ops_v236a"
	case strings.HasPrefix(version, "2.47"), strings.HasPrefix(version, "2.46"),
		strings.HasPrefix(version, "2.45"), strings.HasPrefix(version, "2.36"):
		return "ops_v247"
	case strings.HasPrefix(version, "2.44"):
		return "ops_v244"
	case strings.HasPrefix(version, "2.34"):
		return "ops_v234"
	case strings.HasPrefix(version, "2.35"):
		return "ops_v235"
	case strings.HasPrefix(version, "2.33"):
		return "ops_v233"
	case strings.HasPrefix(version, "2.31"):
		return "ops_v231"
	case strings.HasPrefix(version, "2.30"):
		return "ops_v230"
	case strings.HasPrefix(version, "2.20"):
		return "ops_v220"
	case strings.HasPrefix(version, "2.02"):
		return "ops_v202"
	case strings.HasPrefix(version, "2.10"):
		return "ops_v211"
	case strings.HasPrefix(version, "2.11"):
		return "ops_v211"
	case strings.HasPrefix(version, "2.15"):
		return "ops_v215"
	case strings.HasPrefix(version, "2.16"):
		return "ops_v216"
	case strings.HasPrefix(version, "2.18"):
		return "ops_v218"
	case strings.HasPrefix(version, "2.19"):
		return "ops_v219"
	case strings.HasPrefix(version, "2.37"):
		return "ops_v237"
	case strings.HasPrefix(version, "2.39"):
		return "ops_v239"
	case strings.HasPrefix(version, "2.50"):
		return "ops_v250"
	default:
		return "ops_v249"
	}
}

// v236a reports the two v2.36 builds that use v2.34's 04BD layout: Wana
// (2005) and Hitozuma OL (2005). All other v2.36 games use v2.47's table.
func v236a(game string) bool {
	return game == "Wana ~Hakudaku Mamire no Houkago~" ||
		game == "Hitozuma OL -Chijoku no Gyoumu Meirei-"
}

// LoadOpcodes returns the cached table for an engine version. It mirrors
// ScnOpcodes::ForVersion, reading the raw table from brand/shiinario/data.
// ops_v236a uses v2.47's embedded table and then applies its own 04BD override.
func LoadOpcodes(version, game string) (*Opcodes, error) {
	name := TableName(version, game)
	if cached, ok := opcodeCache.Load(name); ok {
		return cached.(*Opcodes), nil
	}
	fileVersion, ok := tableNumber(name)
	if !ok {
		return nil, fmt.Errorf("%w: %s for version %q", ErrTableMissing, name, version)
	}
	raw, ok := data.ScnOpTable(fileVersion)
	if !ok {
		return nil, fmt.Errorf("%w: %s for version %q", ErrTableMissing, name, version)
	}
	table, err := parseTable(name, raw)
	if err != nil {
		return nil, err
	}
	actual, _ := opcodeCache.LoadOrStore(name, table)
	return actual.(*Opcodes), nil
}

// tableNumber maps an ops table name to the numeric version data.ScnOpTable
// expects. ops_v236a has no file of its own: it is v2.47's table with v2.34's
// 04BD layout.
func tableNumber(name string) (int, bool) {
	if name == "ops_v236a" {
		return 247, true
	}
	if !strings.HasPrefix(name, "ops_v") {
		return 0, false
	}
	version, err := strconv.Atoi(strings.TrimPrefix(name, "ops_v"))
	if err != nil || version < 0 {
		return 0, false
	}
	return version, true
}

var opcodeCache sync.Map

// globalOverrides are the variable-length instructions whose table signature
// is replaced in every version (ScnOpcodes::Overrides).
var globalOverrides = map[uint16][]string{
	0x03CF: {"N2V"},                    // local declarations
	0x03CE: {"N2V"},                    // global declarations
	0x0283: {"V", "V", "N2V"},          // callmod result, slot, arguments
	0x0281: {"V", "V", "N2V"},          // call a label with arguments
	0x0280: {"N2V"},                    // a called slot takes its arguments
	0x0259: {"SW"},
	0x0263: {"SW"},                     // gosub by index, the same table
	0x0209: {"CASE"},
	0x02DB: {"VARGS"},                  // printf-like message
	0x01A4: {"V", "V", "V", "VARGS", "V"}, // DLL call: -, dll, function, arguments, result
	0x05D2: {"M1V"},                    // movies to play, up to -1
	0x0001: {"V", "V"},                 // loadmod slot, file
	0x0002: {"V", "V"},
	0x0213: {"b4", "b4"},               // loop: counter, target
	0x039C: {"V", "V"},                 // rotate right n, v: the handler re-reads v to store it,
	0x039D: {"V", "V"},                 // which the table took for a third operand
}

// versionOverrides are layouts that differ in one engine version only
// (ScnOpcodes::VersionOverrides).
var versionOverrides = map[string]map[uint16][]string{
	"ops_v234":  {0x04BD: {"SPRITE234"}},
	"ops_v235":  {0x04BD: {"SPRITE234"}},
	"ops_v233":  {0x04BD: {"SPRITE234"}},
	"ops_v231":  {0x04BD: {"SPRITE234"}},
	"ops_v230":  {0x04BD: {"SPRITE234"}},
	"ops_v220":  {0x04BD: {"SPRITE234"}},
	"ops_v202":  {0x04BD: {"SPRITE234"}},
	"ops_v211":  {0x04BD: {"SPRITE234"}},
	"ops_v215":  {0x04BD: {"SPRITE234"}},
	"ops_v216":  {0x04BD: {"SPRITE234"}},
	"ops_v218":  {0x04BD: {"SPRITE234"}},
	"ops_v219":  {0x04BD: {"SPRITE234"}},
	"ops_v236a": {0x04BD: {"SPRITE234"}},
	"ops_v250":  {0x009C: {"GLYPH250"}},
}

func parseTable(name string, text []byte) (*Opcodes, error) {
	rows, err := data.ParseScnOps(text)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrMalformed, name, err)
	}
	table := &Opcodes{name: name, layouts: make(map[uint16]Layout, len(rows))}
	for _, row := range rows {
		signature := splitSignature(row.Sig)
		// Runs of "b8" come from a file loader that walks its own structure,
		// not from the script (ScnOpcodes' table reader).
		if countToken(signature, "b8") >= 3 {
			signature = removeTokens(signature, "b8", "b")
		}
		layout, err := buildLayout(signature)
		if err != nil {
			return nil, fmt.Errorf("%w: %s opcode %04X: %v", ErrMalformed, name, row.Op, err)
		}
		table.layouts[row.Op] = layout
	}
	for op, signature := range globalOverrides {
		layout, err := buildLayout(signature)
		if err != nil {
			return nil, fmt.Errorf("%w: %s override %04X: %v", ErrMalformed, name, op, err)
		}
		table.layouts[op] = layout
	}
	for op, signature := range versionOverrides[name] {
		layout, err := buildLayout(signature)
		if err != nil {
			return nil, fmt.Errorf("%w: %s override %04X: %v", ErrMalformed, name, op, err)
		}
		table.layouts[op] = layout
	}
	return table, nil
}

func splitSignature(text string) []string {
	parts := strings.Split(text, " ")
	kept := parts[:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return kept
}

func countToken(items []string, want string) int {
	count := 0
	for _, item := range items {
		if item == want {
			count++
		}
	}
	return count
}

func removeTokens(items []string, drop ...string) []string {
	kept := items[:0]
	for _, item := range items {
		remove := false
		for _, candidate := range drop {
			if item == candidate {
				remove = true
				break
			}
		}
		if !remove {
			kept = append(kept, item)
		}
	}
	return kept
}

func buildLayout(items []string) (Layout, error) {
	layout := make(Layout, 0, len(items))
	for _, item := range items {
		switch item {
		case "V":
			layout = append(layout, LayoutItem{Kind: LayoutOperand})
		case "N2V":
			layout = append(layout, LayoutItem{Kind: LayoutCounted})
		case "SW":
			layout = append(layout, LayoutItem{Kind: LayoutSwitch})
		case "CASE":
			layout = append(layout, LayoutItem{Kind: LayoutCase})
		case "VARGS":
			layout = append(layout, LayoutItem{Kind: LayoutUpToFF})
		case "M1V":
			layout = append(layout, LayoutItem{Kind: LayoutUpToMinus1})
		case "SPRITE234":
			layout = append(layout, LayoutItem{Kind: LayoutSprite234})
		case "GLYPH250":
			layout = append(layout, LayoutItem{Kind: LayoutGlyph250})
		default:
			if len(item) < 2 || item[0] != 'b' {
				return nil, fmt.Errorf("unknown layout item %q", item)
			}
			size, err := strconv.Atoi(item[1:])
			if err != nil {
				return nil, fmt.Errorf("bad raw-byte item %q", item)
			}
			if size < 0 || size > maxRawLayoutBytes {
				return nil, fmt.Errorf("raw-byte item %q out of range", item)
			}
			layout = append(layout, LayoutItem{Kind: LayoutRawBytes, Size: size})
		}
	}
	return layout, nil
}
