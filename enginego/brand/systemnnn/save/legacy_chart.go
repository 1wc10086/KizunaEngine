package save

// Legacy chart callback bridge, ported from
// platform/scene/src/legacy_chart.{hpp,cpp}.
//
// The old chart stores fixed buffers regardless of how many chart pages the
// game exposes: 10000 move-road bytes and 320 selection words (10004 seen
// bytes are the mita table), with can-select bits stored *disabled* in files.
// The graph and game configuration arrive through interfaces so this package
// stays independent of the chart/game packages.

import (
	"errors"
)

const (
	// LegacySlotCapacity is nnn::chart::legacy_slot_capacity.
	LegacySlotCapacity = 10000
	// LegacySelectionWords is nnn::chart::legacy_selection_words.
	LegacySelectionWords = 320
	// LegacySeenBytes is nnn::chart::legacy_seen_bytes (slot table plus a
	// four-byte tail preserved by the original files).
	LegacySeenBytes = 10004
	// LegacyExtensionBytes is the extSaveDataSize1 contract:
	// selection words * 4 + move-road bytes.
	LegacyExtensionBytes = LegacySelectionWords*4 + LegacySlotCapacity
)

// Raw CP932 variable names used by the old chart callback.
const (
	legacyCurrentVar  = "\x8c\xbb\x8d\xdd\x92\x6e"         // 現在地
	legacyReservedVar = "\x8c\xa9\x82\xbd\x97\x5c\x96\xf1" // 見た予約
	legacyEnabledVar  = "\x83\x58\x83\x8d\x83\x62\x83\x67\x81\x45\x82\x6e\x82\x6d\x82\x6e\x82\x65\x82\x65"
	legacyCompleteVar = "\x83\x58\x83\x8d\x83\x62\x83\x67\x81\x45\x83\x52\x83\xf3\x83\x76\x83\x8a\x81\x5b\x83\x67"
	legacyEventVar    = "\x83\x58\x83\x8d\x83\x62\x83\x67\x81\x45\x82\x64\x82\x75\x82\x64\x82\x6d\x82\x73"
	legacyPercentPfx  = "\x83\x52\x83\xf3\x83\x50\x81\x45\x82\x6c\x82\x60\x82\x6f"
	legacyTotalVar    = "\x83\x52\x83\xf3\x83\x50\x81\x45\x82\x6c\x82\x60\x82\x6f\x82\x73\x82\x6e\x82\x73\x82\x60\x82\x6b"
)

// LegacyFunction is one old chart command exposed to scripts.
type LegacyFunction int

const (
	LegacyMark LegacyFunction = iota
	LegacyEnable
	LegacyComplete
	LegacyEnabled
	LegacyEvent
	LegacyPosition
	LegacyRefresh
)

// LegacyFunctionKind maps a script command name (ASCII, case-insensitive) to
// the legacy callback function.
func LegacyFunctionKind(name string) (LegacyFunction, bool) {
	switch asciiLower(name) {
	case "mita":
		return LegacyMark, true
	case "eraberu":
		return LegacyEnable, true
	case "slotcomplete":
		return LegacyComplete, true
	case "slotonoff":
		return LegacyEnabled, true
	case "slotevent":
		return LegacyEvent, true
	case "genzaichi":
		return LegacyPosition, true
	case "checkallcomp":
		return LegacyRefresh, true
	}
	return 0, false
}

// LegacyWrite is one variable assignment requested by the callback.
type LegacyWrite struct {
	Name  string
	Value Value
}

// LegacyAction reports what the callback changed. Writes are applied by the
// caller; SaveNode (when set) is captured AFTER writes/progress/run and does
// not replace the last-selected-node variable for Position.
type LegacyAction struct {
	Handled         bool
	ProgressChanged bool
	RunChanged      bool
	FlushGlobal     bool
	Writes          []LegacyWrite
	SaveNode        *Value
}

// ReadVariable resolves a chart variable. Missing variables are unresolved,
// not a resolved zero.
type ReadVariable func(name string) (Value, bool)

// LegacyChartHost supplies the installation view needed for recognition. The
// game/session layer implements it (file lookup, text reading, setup numbers
// and construction of a bounded legacy graph).
type LegacyChartHost interface {
	FindConfig(folder, name string) string
	ReadText(path string) string
	GameInteger(key string) int
	NewLegacyGraph(root string, logicalWidth, logicalHeight int) LegacyChartGraph
}

func asciiLower(text string) string {
	bytes := []byte(text)
	for i, c := range bytes {
		if c >= 'A' && c <= 'Z' {
			bytes[i] = c + 'a' - 'A'
		}
	}
	return string(bytes)
}

func requireLegacyGraph(graph LegacyChartGraph) error {
	if graph == nil || !graph.Configured() || graph.Variant() != ChartVariantLegacy ||
		graph.SlotCapacity() != LegacySlotCapacity {
		return errors.New("Legacy chart requires its explicit graph contract")
	}
	return nil
}

func legacyValidSlot(slot Value) bool {
	return slot >= 0 && int(slot) < LegacySlotCapacity
}

func legacyEnabled(run RunState, slot Value) bool {
	if !legacyValidSlot(slot) {
		return false
	}
	index := int(slot)
	wordIndex := index / 32
	if wordIndex >= len(run.CanSelect) {
		return false
	}
	return run.CanSelect[wordIndex]&(Word(1)<<uint(index%32)) != 0
}

func legacyWrite(action *LegacyAction, read ReadVariable, name string, value Value) {
	if read == nil {
		return
	}
	if _, ok := read(name); ok {
		action.Writes = append(action.Writes, LegacyWrite{Name: name, Value: value})
	}
}

func legacyPercentages(action *LegacyAction, graph LegacyChartGraph, progress ChartProgress,
	read ReadVariable, page *Value) {
	appendPercent := func(id Value) {
		name := legacyPercentPfx + string([]byte{0x82, byte(0x50 + id)})
		legacyWrite(action, read, name, graph.Percent(progress, id+1))
	}
	if page != nil {
		appendPercent(*page)
	} else {
		limit := Value(8)
		if pages := Value(graph.PageCount()); pages < limit {
			limit = pages
		}
		for id := Value(0); id < limit; id++ {
			appendPercent(id)
		}
	}
	legacyWrite(action, read, legacyTotalVar, graph.Percent(progress, 0))
}

// LegacyApply executes one old chart function against copies of progress and
// run, committing them only after all graph operations succeed.
func LegacyApply(graph LegacyChartGraph, command LegacyFunction, arguments []Value,
	progress *ChartProgress, run *RunState, read ReadVariable) (LegacyAction, error) {
	var result LegacyAction
	if err := requireLegacyGraph(graph); err != nil {
		return result, err
	}
	if progress == nil || run == nil || !graph.ValidProgress(*progress) || !graph.ValidRun(*run) {
		return result, errors.New("Invalid legacy chart state extent")
	}
	nextProgress := ChartProgress{
		Seen:      append([]Byte(nil), progress.Seen...),
		Traversed: append([]Byte(nil), progress.Traversed...),
	}
	nextRun := RunState{
		MoveRoad:  append([]Byte(nil), run.MoveRoad...),
		CanSelect: append([]Word(nil), run.CanSelect...),
	}
	slot := Value(0)
	if len(arguments) != 0 {
		slot = arguments[0]
	}
	second := Value(1)
	if len(arguments) > 1 {
		second = arguments[1]
	}
	node, hasNode := graph.Node(slot)
	result.Handled = true
	switch command {
	case LegacyEnable:
		result.RunChanged = graph.SetEnabled(&nextRun, slot, second != 0)
	case LegacyEnabled:
		value := Value(0)
		if legacyEnabled(nextRun, slot) {
			value = 1
		}
		legacyWrite(&result, read, legacyEnabledVar, value)
	case LegacyComplete:
		value := Value(0)
		if graph.Complete(&nextProgress, slot) {
			value = 1
		}
		legacyWrite(&result, read, legacyCompleteVar, value)
	case LegacyEvent:
		value := Value(0)
		if hasNode {
			index := int(slot)
			if index >= 0 && index < len(nextProgress.Seen) {
				mask := Word(1)<<uint(node.Routes) - 1
				if nextProgress.Seen[index]&Byte(mask) != 0 {
					value = 1
				}
			}
		}
		legacyWrite(&result, read, legacyEventVar, value)
	case LegacyMark:
		if hasNode {
			result.ProgressChanged = graph.MarkRoute(&nextProgress, slot, second)
			legacyPercentages(&result, graph, nextProgress, read, &node.Page)
		}
	case LegacyPosition:
		if hasNode {
			legacyWrite(&result, read, legacyCurrentVar, slot)
			setup := graph.Setup()
			legacyWrite(&result, read, setup.SlotVar, slot)
			legacyWrite(&result, read, setup.DisplayPageVar, node.Page+1)
			result.ProgressChanged = graph.MarkRoute(&nextProgress, slot, 1)
			legacyPercentages(&result, graph, nextProgress, read, &node.Page)
			previous := Value(0)
			if read != nil {
				if value, ok := read(setup.WorkVar); ok {
					previous = value
				}
			}
			if previous > 0 && legacyValidSlot(previous) {
				if edge, ok := graph.EdgeIndex(previous, slot); ok {
					result.RunChanged = graph.RecordEdge(&nextRun, ChartEdge{From: previous, Edge: edge})
					if edge < 8 {
						index := int(previous)
						if index < len(nextProgress.Traversed) {
							before := nextProgress.Traversed[index]
							bits := before | Byte(1<<edge)
							nextProgress.Traversed[index] = bits
							if before != bits {
								result.ProgressChanged = true
							}
						}
					}
				}
			}
			saved := slot
			result.SaveNode = &saved
		}
	case LegacyRefresh:
		if read != nil {
			if reserved, ok := read(legacyReservedVar); ok && reserved != 0 {
				result.ProgressChanged = graph.MarkRoute(&nextProgress, reserved, 1)
				legacyWrite(&result, read, legacyReservedVar, 0)
			}
		}
		legacyPercentages(&result, graph, nextProgress, read, nil)
	}
	result.FlushGlobal = result.ProgressChanged
	*progress = nextProgress
	*run = nextRun
	return result, nil
}

// LegacyParseExtension decodes the 11280-byte extSaveData payload. Stored
// can-select words are disabled bits, so they are complemented on read.
func LegacyParseExtension(data []byte, graph LegacyChartGraph) (*RunState, error) {
	if err := requireLegacyGraph(graph); err != nil {
		return nil, err
	}
	if len(data) != LegacyExtensionBytes {
		return nil, errors.New("Invalid legacy chart extension size")
	}
	run := graph.RunDefaults()
	in := NewSnapshotReader(data)
	for i := range run.CanSelect {
		run.CanSelect[i] = ^in.U32()
	}
	copy(run.MoveRoad, in.Raw(len(run.MoveRoad)))
	if in.Err() != nil {
		return nil, in.Err()
	}
	return &run, nil
}

// LegacyWriteExtension encodes the extSaveData payload (can-select words
// complemented back to the disabled-bit file representation).
func LegacyWriteExtension(run RunState, graph LegacyChartGraph) ([]byte, error) {
	if err := requireLegacyGraph(graph); err != nil {
		return nil, err
	}
	if !graph.ValidRun(run) {
		return nil, errors.New("Invalid legacy chart state extent")
	}
	out := NewSnapshotWriter(len(run.CanSelect)*4 + len(run.MoveRoad))
	for _, word := range run.CanSelect {
		out.U32(^word)
	}
	out.Raw(run.MoveRoad)
	if out.Err() != nil {
		return nil, out.Err()
	}
	return out.Bytes, nil
}

// LegacyParseNode reads a mushiex-style node file. It has no outer story-save
// header; the status block carries its own layout and all three following RLE
// markers are zero (can-select is complemented after decoding).
func LegacyParseNode(data []byte, graph LegacyChartGraph) (*ChartNodeSave, error) {
	if err := requireLegacyGraph(graph); err != nil {
		return nil, err
	}
	in := NewSnapshotReader(data)
	length := in.U32()
	if in.Err() != nil {
		return nil, in.Err()
	}
	if length < 4 || uint64(length) > uint64(len(data)) {
		return nil, chartNodeInvalid("invalid status extent")
	}
	status, err := ParsePCStatusBlock(data[:length])
	if err != nil {
		return nil, err
	}
	node := &ChartNodeSave{Status: *status, Run: graph.RunDefaults()}
	in.Raw(int(length) - 4)
	if err := readSection(in, node.Vars[:], Value(0)); err != nil {
		return nil, err
	}
	if err := readSection(in, node.Run.MoveRoad, Byte(0)); err != nil {
		return nil, err
	}
	if err := readSection(in, node.Run.CanSelect, Word(0)); err != nil {
		return nil, err
	}
	for i := range node.Run.CanSelect {
		node.Run.CanSelect[i] = ^node.Run.CanSelect[i]
	}
	if in.Err() != nil {
		return nil, in.Err()
	}
	if in.Remaining() != 0 {
		return nil, chartNodeInvalid("trailing bytes")
	}
	return node, nil
}

// LegacyWriteNode serializes a mushiex-style node file at the legacy 5024-byte
// status width.
func LegacyWriteNode(node *ChartNodeSave, graph LegacyChartGraph) ([]byte, error) {
	if node == nil {
		return nil, chartNodeInvalid("nil chart node")
	}
	if err := requireLegacyGraph(graph); err != nil {
		return nil, err
	}
	if !graph.ValidRun(node.Run) {
		return nil, chartNodeInvalid("invalid legacy state extent")
	}
	statusBytes, err := WritePCStatusBlock(&node.Status, PCLegacyStatusBytes)
	if err != nil {
		return nil, err
	}
	out := NewSnapshotWriter(len(statusBytes) + len(node.Vars)*4 + len(node.Run.MoveRoad) + len(node.Run.CanSelect)*4)
	out.Bytes = append(out.Bytes, statusBytes...)
	writeSection(out, node.Vars[:], Value(0))
	writeSection(out, node.Run.MoveRoad, Byte(0))
	disabled := append([]Word(nil), node.Run.CanSelect...)
	for i := range disabled {
		disabled[i] = ^disabled[i]
	}
	writeSection(out, disabled, Word(0))
	if out.Err() != nil {
		return nil, out.Err()
	}
	return out.Bytes, nil
}

// LegacyRecognizes performs configuration-only detection: it opens no
// executable and no save. A successfully bounded legacy graph corroborates
// the old page/block contract; no inference is made from a PC save or title.
func LegacyRecognizes(root string, host LegacyChartHost) bool {
	if host == nil {
		return false
	}
	if host.FindConfig("init", "chart.xtx") == "" ||
		!legacyNamed(host, "command.xtx", "chartmap") ||
		(!legacyNamed(host, "function.xtx", "eraberu") && !legacyNamed(host, "function.xtx", "genzaichi")) {
		return false
	}
	if host.GameInteger("extSaveDataNumber") < 1 ||
		host.GameInteger("extSaveDataSize1") != LegacyExtensionBytes {
		return false
	}
	graph := host.NewLegacyGraph(root, 800, 600)
	return graph != nil && graph.Configured()
}

// legacyNamed checks whether a two-column name list contains name in its
// first column. Rows are comma/whitespace separated CP932 tokens; a row with
// fewer than two fields ends the list, matching read_name_row.
func legacyNamed(host LegacyChartHost, list, name string) bool {
	path := host.FindConfig("spt", list)
	if path == "" {
		return false
	}
	text := host.ReadText(path)
	cursor := 0
	for {
		first, ok := legacyNameToken(text, &cursor)
		if !ok {
			return false
		}
		if _, ok := legacyNameToken(text, &cursor); !ok {
			return false
		}
		if asciiLower(first) == name {
			return true
		}
	}
}

// legacyNameToken mirrors game_config::name_token for the subset needed by
// recognition: one optional comma, ASCII whitespace, then a CP932-aware token.
func legacyNameToken(text string, cursor *int) (string, bool) {
	space := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
	at := *cursor
	if at < len(text) && text[at] == ',' {
		at++
	}
	for at < len(text) && space(text[at]) {
		at++
	}
	if at == len(text) || text[at] == 0 {
		*cursor = at
		return "", false
	}
	start := at
	for at < len(text) && text[at] != 0 && !space(text[at]) && text[at] != ',' {
		if cp932Lead(text[at]) && at+1 < len(text) && text[at+1] != 0 {
			at += 2
		} else {
			at++
		}
	}
	*cursor = at
	return text[start:at], true
}
