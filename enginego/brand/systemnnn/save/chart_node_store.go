package save

// Chart node file storage, ported from
// platform/scene/src/chart_node_store.hpp.
//
// Relative chart paths come only from validated source node IDs. The original
// installation is a read-only fallback when a private node is absent, and the
// old chart's mita/tsuka flag tables prefer the private directory.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ChartNodeMaxBytes is the per-node storage limit (2 MiB).
const ChartNodeMaxBytes = 2 * 1024 * 1024

// ChartNodeStore resolves node files under a private writable root and an
// optional original installation root.
type ChartNodeStore struct {
	OriginalRoot string
	PrivateRoot  string

	mu       sync.Mutex
	sequence uint64
}

// Read loads a node checkpoint, or returns (nil, nil) when no file exists.
// Legacy charts use the legacy node layout; the graph must then implement
// LegacyChartGraph.
func (s *ChartNodeStore) Read(slot Value, graph ChartNodeGraph) (*ChartNodeSave, error) {
	if graph == nil {
		return nil, chartNodeInvalid("missing chart graph")
	}
	relative, err := chartNodeRelativePath(slot, graph)
	if err != nil {
		return nil, err
	}
	file := ""
	if s.PrivateRoot != "" {
		file = filepath.Join(s.PrivateRoot, relative)
	}
	if file == "" || !pathExists(file) {
		if s.OriginalRoot == "" {
			return nil, nil
		}
		directory := findDirectory(s.OriginalRoot, filepath.Dir(relative))
		if filepath.Dir(relative) == "." {
			directory = s.OriginalRoot
		}
		if directory == "" {
			return nil, nil
		}
		file = findConfigFile(directory, filepath.Base(relative))
	}
	if file == "" {
		return nil, nil
	}
	data, err := readExactFile(file, ChartNodeMaxBytes)
	if err != nil {
		return nil, err
	}
	if graph.Variant() == ChartVariantLegacy {
		legacy, ok := graph.(LegacyChartGraph)
		if !ok {
			return nil, chartNodeInvalid("legacy graph contract is incomplete")
		}
		return LegacyParseNode(data, legacy)
	}
	return ParseChartNode(data, graph)
}

// Write atomically stores a node checkpoint under the private root.
func (s *ChartNodeStore) Write(slot Value, state *ChartNodeSave, graph ChartNodeGraph) error {
	if s.PrivateRoot == "" {
		return errors.New("Chart node storage has no private directory")
	}
	if graph == nil {
		return chartNodeInvalid("missing chart graph")
	}
	relative, err := chartNodeRelativePath(slot, graph)
	if err != nil {
		return err
	}
	var data []byte
	if graph.Variant() == ChartVariantLegacy {
		legacy, ok := graph.(LegacyChartGraph)
		if !ok {
			return chartNodeInvalid("legacy graph contract is incomplete")
		}
		data, err = LegacyWriteNode(state, legacy)
	} else {
		data, err = WriteChartNode(state, graph)
	}
	if err != nil {
		return err
	}
	return s.writeAtomic(filepath.Join(s.PrivateRoot, relative), data)
}

// LegacyProgress loads the original mita/tsuka progress tables into the graph
// defaults. Legacy charts prefer the private copies; modern charts read the
// installation files.
func (s *ChartNodeStore) LegacyProgress(graph ChartNodeGraph) (ChartProgress, error) {
	if graph == nil {
		return ChartProgress{}, chartNodeInvalid("missing chart graph")
	}
	result := graph.GlobalDefaults()
	old := graph.Variant() == ChartVariantLegacy
	seenName, roadName := "mita.dat", "tsuka.dat"
	if old {
		seenName, roadName = "mushiex/mita.dat", "mushiex/tsuka.dat"
	}
	if err := s.readFlags(seenName, result.Seen, old); err != nil {
		return ChartProgress{}, err
	}
	if err := s.readFlags(roadName, result.Traversed, old); err != nil {
		return ChartProgress{}, err
	}
	return result, nil
}

func (s *ChartNodeStore) readFlags(name string, target []Byte, preferPrivate bool) error {
	relative := filepath.FromSlash(name)
	file := ""
	if preferPrivate && s.PrivateRoot != "" {
		file = filepath.Join(s.PrivateRoot, relative)
	}
	if file == "" || !pathExists(file) {
		if s.OriginalRoot == "" {
			return nil
		}
		directory := s.OriginalRoot
		if parent := filepath.Dir(relative); parent != "." {
			directory = findDirectory(s.OriginalRoot, parent)
		}
		if directory == "" {
			return nil
		}
		file = findConfigFile(directory, filepath.Base(relative))
	}
	if file == "" {
		return nil
	}
	data, err := readExactFile(file, len(target))
	if err != nil {
		return err
	}
	if len(data) != len(target) {
		return errors.New("Invalid legacy chart flag count")
	}
	copy(target, data)
	return nil
}

func (s *ChartNodeStore) writeAtomic(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		return err
	}
	s.mu.Lock()
	s.sequence++
	serial := s.sequence
	s.mu.Unlock()
	pending := fmt.Sprintf("%s.new-%d-%d", file, time.Now().UnixNano(), serial)
	out, err := os.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
	if err != nil {
		return err
	}
	cleanup := func() {
		out.Close()
		os.Remove(pending)
	}
	if _, err := out.Write(data); err != nil {
		cleanup()
		return errors.New("Cannot write the chart node")
	}
	if err := out.Sync(); err != nil {
		cleanup()
		return errors.New("Cannot flush chart node data")
	}
	if err := out.Close(); err != nil {
		os.Remove(pending)
		return errors.New("Cannot close the chart node")
	}
	if err := os.Rename(pending, file); err != nil {
		os.Remove(pending)
		return err
	}
	return nil
}

func chartNodeRelativePath(slot Value, graph ChartNodeGraph) (string, error) {
	name := graph.SlotPath(slot)
	if name == "" {
		return "", errors.New("Unknown chart node")
	}
	if graph.Variant() == ChartVariantLegacy {
		return filepath.Join("mushiex", filepath.FromSlash(name)), nil
	}
	return filepath.FromSlash(name), nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// readExactFile reads a whole file only after its size is known to fit limit.
func readExactFile(file string, limit int) ([]byte, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	if info.Size() > int64(limit) {
		return nil, errors.New("Chart data exceeds its storage limit")
	}
	in, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	data := make([]byte, int(info.Size()))
	if len(data) != 0 {
		if _, err := io.ReadFull(in, data); err != nil {
			return nil, errors.New("Cannot read complete chart data")
		}
	}
	var extra [1]byte
	if n, err := in.Read(extra[:]); n != 0 || (err != nil && err != io.EOF) {
		return nil, errors.New("Cannot read complete chart data")
	}
	return data, nil
}
