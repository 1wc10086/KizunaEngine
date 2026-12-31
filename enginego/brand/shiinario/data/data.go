// Package data carries the runtime data files that OpenShiina's ShiinaRio
// engine consumes: Formats.Json (the archive encryption schemes) and the
// ScnOps opcode tables used by the SCN virtual machine.
//
// The files are copied verbatim from OpenShiina (GPL-3.0-or-later). Formats.Json
// itself is derived from GARbro's ShiinaRio scheme data (MIT). See NOTICE.md and
// LICENSE in this directory.
//
// Everything here is immutable. Accessors return the embedded bytes directly so
// callers can hand them to the archive/session layers without an extra copy;
// callers must not modify the returned slices.
package data

import (
	"embed"
	"fmt"
	"strconv"
	"strings"
)

// formatsJSON is the scheme database exactly as shipped by OpenShiina.
//go:embed Formats.Json
var formatsJSON []byte

// FormatsJSON returns the embedded scheme database. The slice is shared and
// must not be modified; callers can pass it to archive.NewManagerBytes.
func FormatsJSON() []byte {
	return formatsJSON
}

// scnOpFiles holds the 18 opcode tables named ops_v<version>.tsv.
//go:embed ScnOps/*.tsv
var scnOpFiles embed.FS

// ScnOpDir is the embedded directory holding the opcode tables.
const ScnOpDir = "ScnOps"

// ScnOpVersions lists the embedded table versions as their numeric engine
// version (for example 202 for ops_v202.tsv), in ascending order.
func ScnOpVersions() []string {
	entries, err := scnOpFiles.ReadDir(ScnOpDir)
	if err != nil {
		return nil
	}
	versions := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "ops_v") || !strings.HasSuffix(entry.Name(), ".tsv") {
			continue
		}
		versions = append(versions, strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "ops_v"), ".tsv"))
	}
	return versions
}

// ScnOpFileName returns the embedded path of a version's opcode table.
func ScnOpFileName(version int) string {
	return fmt.Sprintf("%s/ops_v%d.tsv", ScnOpDir, version)
}

// ScnOpTable returns a version's raw TSV table (for example version 250). The
// bytes are the embedded file and must not be modified.
func ScnOpTable(version int) ([]byte, bool) {
	table, err := scnOpFiles.ReadFile(ScnOpFileName(version))
	if err != nil {
		return nil, false
	}
	return table, true
}

// ScnOp is one row of an ops_v*.tsv table.
//
// The TSV records the handlers an executable dispatches to for a given engine
// version. Sig is the operand signature ("V", "V V", ...), Loop says the
// handler can run the script loop, PCWrite says it writes the program counter,
// and Unknown marks an opcode OpenShiina has not identified yet.
type ScnOp struct {
	Op      uint16
	Handler uint32
	Sig     string
	Loop    bool
	PCWrite bool
	Unknown bool
}

// ParseScnOps parses one embedded table. The file is small (at most a few
// thousand rows), so a single sequential parse is enough; the archive layer
// never needs these rows, only the future SCN VM does.
func ParseScnOps(table []byte) ([]ScnOp, error) {
	lines := strings.Split(string(table), "\n")
	if len(lines) == 0 {
		return nil, fmt.Errorf("data: empty ScnOps table")
	}
	const header = "op\thandler\tsig\tloop\tpcWrite\tunknown"
	if strings.TrimSuffix(lines[0], "\r") != header {
		return nil, fmt.Errorf("data: ScnOps header is %q, want %q", lines[0], header)
	}
	ops := make([]ScnOp, 0, len(lines)-1)
	for lineNo, line := range lines[1:] {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 6 {
			return nil, fmt.Errorf("data: ScnOps line %d has %d fields", lineNo+2, len(fields))
		}
		op, err := strconv.ParseUint(fields[0], 16, 16)
		if err != nil {
			return nil, fmt.Errorf("data: ScnOps line %d has a bad op: %w", lineNo+2, err)
		}
		handler, err := strconv.ParseUint(fields[1], 16, 32)
		if err != nil {
			return nil, fmt.Errorf("data: ScnOps line %d has a bad handler: %w", lineNo+2, err)
		}
		loop, err := parseFlag(fields[3])
		if err != nil {
			return nil, fmt.Errorf("data: ScnOps line %d: %w", lineNo+2, err)
		}
		pcWrite, err := parseFlag(fields[4])
		if err != nil {
			return nil, fmt.Errorf("data: ScnOps line %d: %w", lineNo+2, err)
		}
		unknown, err := parseFlag(fields[5])
		if err != nil {
			return nil, fmt.Errorf("data: ScnOps line %d: %w", lineNo+2, err)
		}
		ops = append(ops, ScnOp{
			Op:      uint16(op),
			Handler: uint32(handler),
			Sig:     fields[2],
			Loop:    loop,
			PCWrite: pcWrite,
			Unknown: unknown,
		})
	}
	return ops, nil
}

func parseFlag(text string) (bool, error) {
	switch text {
	case "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, fmt.Errorf("flag %q is not 0 or 1", text)
	}
}
