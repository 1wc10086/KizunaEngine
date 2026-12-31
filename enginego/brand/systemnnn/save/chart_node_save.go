package save

// Chart node checkpoints, ported from platform/scene/src/chart_node_save.hpp.
//
// A chart<N>/slot<M>.dat checkpoint is:
//
//	uint32 GAMESTATUS block size (including these 4 bytes)
//	GAMESTATUS block (starts with its own 32-byte header)
//	RLE section: saved variables  (marker 0)
//	RLE section: move road       (marker 0)
//	RLE section: can select     (marker all-ones)
//
// Each RLE section starts with a uint32 compressed byte length. Inside, a run
// is "marker, unsigned run count" where the count width equals the element
// width (one byte for move-road, four for values/words); anything else is a
// literal element. The graph owns the padded destination sizes.

import (
	"fmt"
)

// SavedVariables is the chart variable array captured in a node file
// (nnn::chart::SavedVariables is std::array<Value,1000>).
type SavedVariables [1000]Value

// RunState follows one playthrough: one move-road byte per slot and the
// can-select bit words (enabled bits; legacy files store them complemented).
type RunState struct {
	MoveRoad  []Byte
	CanSelect []Word
}

// ChartVariant distinguishes the modern select-chart graph from the old
// callback-driven chart.
type ChartVariant int

const (
	// ChartVariantSelect is the modern select chart.
	ChartVariantSelect ChartVariant = iota
	// ChartVariantLegacy is the old mushiex-style chart.
	ChartVariantLegacy
)

// ChartNode is the subset of nnn::chart::Node used here.
type ChartNode struct {
	Page   Value
	Routes Value
}

// ChartProgress is nnn::chart::Progress: one byte per source node in each of
// the original mita/tsuka tables.
type ChartProgress struct {
	Seen      []Byte
	Traversed []Byte
}

// ChartSetup is the subset of nnn::chart::Setup used by the legacy callback.
type ChartSetup struct {
	SlotVar        string
	WorkVar        string
	DisplayPageVar string
}

// ChartEdge is nnn::chart::Road for one recorded transition.
type ChartEdge struct {
	From Value
	Edge uint32
}

// ChartNodeGraph is the minimal graph contract for chart node files. Upper
// layers adapt their chart implementation to this interface instead of
// forcing save to import it.
type ChartNodeGraph interface {
	Configured() bool
	Variant() ChartVariant
	RunDefaults() RunState
	ValidRun(run RunState) bool
	// SlotPath is the relative PC node path (chart<N>/slot<M>.dat), empty for
	// an unknown slot.
	SlotPath(slot Value) string
	// GlobalDefaults sizes the progress tables for this graph.
	GlobalDefaults() ChartProgress
}

// LegacyChartGraph is the full contract used by the legacy chart callback.
type LegacyChartGraph interface {
	ChartNodeGraph
	SlotCapacity() int
	ValidProgress(progress ChartProgress) bool
	Node(slot Value) (ChartNode, bool)
	SetEnabled(run *RunState, slot Value, enabled bool) bool
	Complete(progress *ChartProgress, slot Value) bool
	MarkRoute(progress *ChartProgress, slot Value, route Value) bool
	Percent(progress ChartProgress, chartArgument Value) Value
	PageCount() int
	Setup() ChartSetup
	EdgeIndex(from, to Value) (uint32, bool)
	RecordEdge(run *RunState, edge ChartEdge) bool
}

// ChartNodeSave is one parsed checkpoint. The actor applies
// restore_variables only after a complete parse.
type ChartNodeSave struct {
	Status PCStatus
	Vars   SavedVariables
	Run    RunState
}

func chartNodeInvalid(reason string) error {
	return fmt.Errorf("PC chart node: %s", reason)
}

// sectionElement is the set of RLE element types used by node files.
type sectionElement interface {
	~int32 | ~uint8 | ~uint32
}

func sectionElementSize[T sectionElement]() int {
	var zero T
	switch any(zero).(type) {
	case uint8:
		return 1
	default:
		return 4
	}
}

func sectionMaxCount[T sectionElement]() uint64 {
	var zero T
	switch any(zero).(type) {
	case uint8:
		return 0xff
	default:
		return 0xffffffff
	}
}

func writeSectionElement[T sectionElement](out *SnapshotWriter, value T) {
	switch v := any(value).(type) {
	case int32:
		out.I32(v)
	case uint8:
		out.U8(v)
	case uint32:
		out.U32(v)
	}
}

func writeSectionCount[T sectionElement](out *SnapshotWriter, count uint64) {
	var zero T
	switch any(zero).(type) {
	case uint8:
		out.U8(uint8(count))
	case int32:
		out.I32(int32(count))
	case uint32:
		out.U32(uint32(count))
	}
}

func readSectionElement[T sectionElement](in *SnapshotReader) T {
	var zero T
	switch any(zero).(type) {
	case int32:
		return T(in.I32())
	case uint8:
		return T(in.U8())
	case uint32:
		return T(in.U32())
	}
	return zero
}

func readSectionCount[T sectionElement](in *SnapshotReader) uint64 {
	var zero T
	switch any(zero).(type) {
	case uint8:
		return uint64(in.U8())
	case int32:
		return uint64(uint32(in.I32()))
	case uint32:
		return uint64(in.U32())
	}
	return 0
}

// writeSection RLE-compresses values with marker and appends the length-
// prefixed stream to out.
func writeSection[T sectionElement](out *SnapshotWriter, values []T, marker T) {
	compressed := NewSnapshotWriter(len(values))
	var count uint64
	limit := sectionMaxCount[T]()
	flush := func() {
		if count == 0 {
			return
		}
		writeSectionElement(compressed, marker)
		writeSectionCount[T](compressed, count)
		count = 0
	}
	for _, value := range values {
		if value == marker {
			count++
			if count == limit {
				flush()
			}
		} else {
			flush()
			writeSectionElement(compressed, value)
		}
	}
	flush()
	if compressed.Err() != nil {
		return
	}
	out.U32(uint32(len(compressed.Bytes)))
	out.Raw(compressed.Bytes)
}

// readSection decodes into values, which must already have the graph-defined
// size. It rejects truncated, oversized, zero-length and incomplete runs.
func readSection[T sectionElement](in *SnapshotReader, values []T, marker T) error {
	length := in.U32()
	if in.Err() != nil {
		return in.Err()
	}
	elementSize := sectionElementSize[T]()
	if int(length)%elementSize != 0 || uint64(length) > uint64(in.Remaining()) ||
		uint64(length) > 2*uint64(len(values))*uint64(elementSize) {
		return chartNodeInvalid("invalid compressed extent")
	}
	remaining := int(length) / elementSize
	offset := 0
	for remaining > 0 {
		if in.Err() != nil {
			return in.Err()
		}
		value := readSectionElement[T](in)
		remaining--
		count := uint64(1)
		if value == marker {
			if remaining == 0 {
				return chartNodeInvalid("missing run count")
			}
			count = readSectionCount[T](in)
			remaining--
		}
		if count == 0 || count > uint64(len(values)-offset) {
			return chartNodeInvalid("invalid decoded run")
		}
		for i := 0; i < int(count); i++ {
			values[offset+i] = value
		}
		offset += int(count)
	}
	if in.Err() != nil {
		return in.Err()
	}
	if offset != len(values) {
		return chartNodeInvalid("incomplete decoded section")
	}
	return nil
}

// ParseChartNode reads a modern chart node file. The graph must be
// configured; its padded run sizes define the expected sections.
func ParseChartNode(data []byte, graph ChartNodeGraph) (*ChartNodeSave, error) {
	if graph == nil || !graph.Configured() {
		return nil, chartNodeInvalid("missing chart graph")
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
	in.Raw(int(length) - 4)
	node := &ChartNodeSave{Status: *status, Run: graph.RunDefaults()}
	if err := readSection(in, node.Vars[:], Value(0)); err != nil {
		return nil, err
	}
	if err := readSection(in, node.Run.MoveRoad, Byte(0)); err != nil {
		return nil, err
	}
	if err := readSection(in, node.Run.CanSelect, Word(0xffffffff)); err != nil {
		return nil, err
	}
	if in.Err() != nil {
		return nil, in.Err()
	}
	if in.Remaining() != 0 {
		return nil, chartNodeInvalid("trailing bytes")
	}
	return node, nil
}

// WriteChartNode serializes a modern chart node file after validating the run
// extent against the graph.
func WriteChartNode(node *ChartNodeSave, graph ChartNodeGraph) ([]byte, error) {
	if node == nil {
		return nil, chartNodeInvalid("nil chart node")
	}
	if graph == nil || !graph.Configured() || !graph.ValidRun(node.Run) {
		return nil, chartNodeInvalid("invalid chart state extent")
	}
	statusBytes, err := WritePCStatusBlock(&node.Status, PCPreviewStatusBytes)
	if err != nil {
		return nil, err
	}
	out := NewSnapshotWriter(len(statusBytes) + 3*4 + len(node.Vars)*4 + len(node.Run.MoveRoad) + len(node.Run.CanSelect)*4)
	out.Bytes = append(out.Bytes, statusBytes...)
	writeSection(out, node.Vars[:], Value(0))
	writeSection(out, node.Run.MoveRoad, Byte(0))
	writeSection(out, node.Run.CanSelect, Word(0xffffffff))
	if out.Err() != nil {
		return nil, out.Err()
	}
	return out.Bytes, nil
}
