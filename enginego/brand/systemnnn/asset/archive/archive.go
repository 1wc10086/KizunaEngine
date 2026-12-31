// Package archive reads SystemNNN GTB index tables and the GPK members they
// describe.
//
// A GTB is a little-endian count followed by two fixed tables (name offsets and
// data offsets) and a NUL-terminated name pool. The extended64 profile appends a
// 64-bit offset table plus a 16-byte marker; its legacy 32-bit offsets are
// deliberately ignored by the original reader. Names are opaque original bytes
// (usually CP932) and are only ever compared byte-for-byte, never resolved as
// filesystem paths.
package archive

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"sort"
	"strings"
	"syscall"
)

// NoByte marks a Status without a meaningful byte offset. It mirrors the C++
// std::numeric_limits<std::size_t>::max() sentinel.
const NoByte = ^uint64(0)

// Limits from the reference implementation. They are checked in the same order
// as the C++ parser so that a malformed input reports the same error family.
const (
	MaxGTBBytes        = 16 * 1024 * 1024
	MaxEntries         = 65536
	MaxNameBytes       = 255
	MaxMemberBytes     = 64 * 1024 * 1024
	MaxClassicGPKBytes = 0x7fffffff
	MaxGPKBytes        = math.MaxInt64
)

// IndexFormat identifies which GTB profile produced an Index.
type IndexFormat int

const (
	// Classic32 is the original 32-bit offset table.
	Classic32 IndexFormat = iota
	// Extended64 is the marked 64-bit offset extension.
	Extended64
)

// String returns the reference probe name of the format.
func (f IndexFormat) String() string {
	if f == Extended64 {
		return "Extended64"
	}
	return "Classic32"
}

// ErrorCode enumerates archive failures. The numeric values are private to
// this port; callers should compare against the exported constants.
type ErrorCode int

const (
	Ok ErrorCode = iota
	NotFound
	ReadFailed
	UnsupportedFormat
	InvalidFormat
	LimitExceeded
	MemberNotFound
	ChangedFile
)

// String returns the stable name used by the reference probe output.
func (c ErrorCode) String() string {
	switch c {
	case Ok:
		return "Ok"
	case NotFound:
		return "NotFound"
	case ReadFailed:
		return "ReadFailed"
	case UnsupportedFormat:
		return "UnsupportedFormat"
	case InvalidFormat:
		return "InvalidFormat"
	case LimitExceeded:
		return "LimitExceeded"
	case MemberNotFound:
		return "MemberNotFound"
	case ChangedFile:
		return "ChangedFile"
	}
	return "Unknown"
}

// Status is a typed result code with an optional byte position and detail.
// The zero Status has Code Ok; ByteOffset is only meaningful for failures.
type Status struct {
	Code       ErrorCode
	ByteOffset uint64
	Detail     string
}

// OK reports whether the operation succeeded.
func (s Status) OK() bool { return s.Code == Ok }

func okStatus() Status { return Status{Code: Ok, ByteOffset: NoByte} }

func failure(code ErrorCode, offset uint64, detail string) Status {
	return Status{Code: code, ByteOffset: offset, Detail: detail}
}

// Entry is one validated archive member. Name holds the original non-NUL name
// bytes; Offset and Length describe its interval in the GPK.
type Entry struct {
	Name   string
	Offset uint64
	Length uint64
}

// Index is a parsed GTB table together with the GPK size it was validated
// against. Entries are sorted by raw name bytes.
type Index struct {
	entries []Entry
	gpkSize uint64
	format  IndexFormat
}

// Entries returns the validated entries in lookup order. The slice is owned by
// the Index and must not be mutated by callers.
func (i Index) Entries() []Entry { return i.entries }

// GPKSize returns the GPK length the index was validated against.
func (i Index) GPKSize() uint64 { return i.gpkSize }

// Format returns the GTB profile that produced the index.
func (i Index) Format() IndexFormat { return i.format }

// IndexResult is either a parsed Index or a failure with an empty Index.
type IndexResult struct {
	Status Status
	Index  Index
}

// EntryResult is either a found Entry or a failure with an empty Entry.
type EntryResult struct {
	Status Status
	Entry  Entry
}

// MemberResult carries a fully read member. Failures always have an empty
// Entry and no partial bytes.
type MemberResult struct {
	Status Status
	Entry  Entry
	Bytes  []byte
}

func u32(data []byte, at uint64) uint32 {
	return binary.LittleEndian.Uint32(data[at : at+4])
}

func u64(data []byte, at uint64) uint64 {
	return binary.LittleEndian.Uint64(data[at : at+8])
}

// compareBytes is the reference unsigned byte-wise ordering. Go string
// comparison is already unsigned-lexicographic, but keeping the helper makes
// the binary-key policy explicit.
func compareBytes(left, right string) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

var extendedMarker = [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 'o', 'v', 'e', 'r', '2', 'G', '!', 0}

func extendedTail(data []byte) bool {
	if uint64(len(data)) < uint64(len(extendedMarker)) {
		return false
	}
	tail := data[uint64(len(data))-uint64(len(extendedMarker)):]
	for i := range extendedMarker {
		if tail[i] != extendedMarker[i] {
			return false
		}
	}
	return true
}

type nameSpan struct {
	relative uint64
	length   uint64
}

func indexFailure(code ErrorCode, offset uint64, detail string) IndexResult {
	return IndexResult{Status: failure(code, offset, detail)}
}

// ParseGTB validates a classic32 or explicitly marked extended64 GTB against a
// known GPK size. Extended64 offsets never pass through signed 32-bit
// arithmetic. On failure the returned Index is empty.
func ParseGTB(data []byte, knownGPKSize uint64) IndexResult {
	size := uint64(len(data))
	if size > MaxGTBBytes {
		return indexFailure(LimitExceeded, NoByte, "GTB exceeds byte limit")
	}
	if knownGPKSize > MaxGPKBytes {
		return indexFailure(LimitExceeded, NoByte, "GPK size exceeds supported seek domain")
	}
	if size < 4 {
		return indexFailure(InvalidFormat, size, "Truncated GTB count")
	}
	rawCount := u32(data, 0)
	if rawCount&0x80000000 != 0 {
		return indexFailure(UnsupportedFormat, 0, "High-bit GTB count is unsupported")
	}
	if uint64(rawCount) > MaxEntries {
		return indexFailure(LimitExceeded, 0, "GTB entry count exceeds limit")
	}
	count := int(rawCount)
	// count is at most 65536, so these products cannot overflow; the checks are
	// kept because the reference rejects arithmetic overflow as a limit error.
	tableBytes := uint64(count) * 8
	namesBegin := 4 + tableBytes
	if namesBegin > size {
		return indexFailure(InvalidFormat, size, "Truncated GTB fixed tables")
	}
	wide := extendedTail(data)
	namesEnd := size
	if wide {
		trailerBytes := tableBytes + 16
		if trailerBytes > size {
			return indexFailure(InvalidFormat, size, "Truncated extended offset table")
		}
		namesEnd = size - trailerBytes
		if namesEnd < namesBegin || namesEnd%8 != 0 {
			return indexFailure(InvalidFormat, namesEnd, "Extended table crosses names or is not 8-byte aligned")
		}
	} else if knownGPKSize > MaxClassicGPKBytes {
		return indexFailure(UnsupportedFormat, NoByte, "Classic32 GPK exceeds signed-31-bit offset domain")
	}
	if count == 0 && knownGPKSize != 0 {
		return indexFailure(InvalidFormat, 0, "Empty GTB cannot describe a nonempty GPK")
	}
	minimumNames := uint64(count) * 2
	if minimumNames > namesEnd-namesBegin {
		return indexFailure(InvalidFormat, namesBegin, "Name pool cannot contain all nonempty names")
	}

	physicalNames := make([]nameSpan, 0, count)
	cursor := namesBegin
	for index := 0; index < count; index++ {
		if cursor >= namesEnd {
			return indexFailure(InvalidFormat, cursor, "Missing GTB name")
		}
		scanLimit := namesEnd - cursor
		if scanLimit > MaxNameBytes+1 {
			scanLimit = MaxNameBytes + 1
		}
		length := uint64(0)
		for length < scanLimit && data[cursor+length] != 0 {
			length++
		}
		if length == 0 {
			return indexFailure(InvalidFormat, cursor, "GTB names must be nonempty")
		}
		if length == scanLimit {
			if scanLimit == MaxNameBytes+1 {
				return indexFailure(LimitExceeded, cursor, "GTB name exceeds byte limit")
			}
			return indexFailure(InvalidFormat, cursor, "Unterminated GTB name")
		}
		physicalNames = append(physicalNames, nameSpan{relative: cursor - namesBegin, length: length})
		cursor += length + 1
	}
	if wide {
		padding := (8 - cursor%8) % 8
		if namesEnd-cursor != padding {
			return indexFailure(InvalidFormat, cursor, "Extended name pool has unexplained bytes or nonzero padding")
		}
		for at := cursor; at < namesEnd; at++ {
			if data[at] != 0 {
				return indexFailure(InvalidFormat, cursor, "Extended name pool has unexplained bytes or nonzero padding")
			}
		}
	} else if cursor != namesEnd {
		return indexFailure(InvalidFormat, cursor, "Classic name pool has trailing or unreferenced bytes")
	}

	index := Index{gpkSize: knownGPKSize, format: Classic32}
	if wide {
		index.format = Extended64
	}
	index.entries = make([]Entry, 0, count)
	used := make([]bool, count)
	for position := 0; position < count; position++ {
		nameField := uint64(4 + position*4)
		nameOffset := u32(data, nameField)
		if nameOffset&0x80000000 != 0 {
			return indexFailure(UnsupportedFormat, nameField, "High-bit name offset is unsupported")
		}
		found := sort.Search(len(physicalNames), func(i int) bool {
			return physicalNames[i].relative >= uint64(nameOffset)
		})
		if found == len(physicalNames) || physicalNames[found].relative != uint64(nameOffset) {
			return indexFailure(InvalidFormat, nameField, "Name offset does not point to a complete string start")
		}
		if used[found] {
			return indexFailure(InvalidFormat, nameField, "Name string is referenced more than once")
		}
		used[found] = true
		span := physicalNames[found]
		name := string(data[namesBegin+span.relative : namesBegin+span.relative+span.length])
		if len(index.entries) != 0 && compareBytes(index.entries[len(index.entries)-1].Name, name) >= 0 {
			return indexFailure(InvalidFormat, nameField, "Names must be strictly byte-sorted and unique")
		}
		dataField := uint64(4 + count*4 + position*4)
		var offset uint64
		if wide {
			offsetAt := namesEnd + uint64(position)*8
			offset = u64(data, offsetAt)
			if offset > MaxGPKBytes {
				return indexFailure(LimitExceeded, offsetAt, "Extended offset exceeds seek domain")
			}
		} else {
			value := u32(data, dataField)
			if value&0x80000000 != 0 {
				return indexFailure(UnsupportedFormat, dataField, "Classic high-bit data offset is unsupported")
			}
			offset = uint64(value)
		}
		if (position == 0 && offset != 0) || offset >= knownGPKSize ||
			(len(index.entries) != 0 && offset <= index.entries[len(index.entries)-1].Offset) {
			at := dataField
			if wide {
				at = namesEnd + uint64(position)*8
			}
			return indexFailure(InvalidFormat, at, "Member offsets must start at zero, increase and remain below GPK EOF")
		}
		if len(index.entries) != 0 {
			last := &index.entries[len(index.entries)-1]
			last.Length = offset - last.Offset
		}
		index.entries = append(index.entries, Entry{Name: name, Offset: offset})
	}
	if len(index.entries) != 0 {
		last := &index.entries[len(index.entries)-1]
		last.Length = knownGPKSize - last.Offset
	}
	return IndexResult{Status: okStatus(), Index: index}
}

func entryFailure(code ErrorCode, detail string) EntryResult {
	return EntryResult{Status: failure(code, NoByte, detail)}
}

// FindEntry looks up an exact original-byte name. It performs no case folding,
// basename stripping or encoding conversion. Empty names are simply not found;
// NUL bytes and names longer than MaxNameBytes are query errors.
func FindEntry(index *Index, rawName string) EntryResult {
	if len(rawName) > MaxNameBytes {
		return entryFailure(LimitExceeded, "Query name exceeds byte limit")
	}
	if strings.IndexByte(rawName, 0) >= 0 {
		return entryFailure(InvalidFormat, "Query name contains NUL")
	}
	if rawName == "" {
		return entryFailure(MemberNotFound, "Archive member was not found")
	}
	entries := index.entries
	found := sort.Search(len(entries), func(i int) bool { return entries[i].Name >= rawName })
	if found == len(entries) || compareBytes(entries[found].Name, rawName) != 0 {
		return entryFailure(MemberNotFound, "Archive member was not found")
	}
	return EntryResult{Status: okStatus(), Entry: entries[found]}
}

// openRegular mirrors the reference adapter: a missing path is NotFound, any
// other stat/open problem or a non-regular file is ReadFailed.
func openRegular(filename string) (*os.File, uint64, Status) {
	info, err := os.Stat(filename)
	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
			return nil, 0, failure(NotFound, NoByte, "Archive file was not found")
		}
		return nil, 0, failure(ReadFailed, NoByte, "Cannot inspect archive file")
	}
	if !info.Mode().IsRegular() {
		return nil, 0, failure(ReadFailed, NoByte, "Archive input must be an ordinary file")
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, 0, failure(ReadFailed, NoByte, "Cannot open archive file")
	}
	stat, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, 0, failure(ReadFailed, NoByte, "Cannot determine archive file length")
	}
	if stat.Size() < 0 {
		file.Close()
		return nil, 0, failure(ReadFailed, NoByte, "Cannot determine archive file length")
	}
	return file, uint64(stat.Size()), okStatus()
}

// checkLength re-reads the current file length, detecting same-path
// replacement or truncation that happened while a read was in progress.
func checkLength(file *os.File, expected uint64) Status {
	end, err := file.Seek(0, io.SeekEnd)
	if err != nil || end < 0 {
		return failure(ReadFailed, NoByte, "Cannot recheck archive file length")
	}
	if uint64(end) != expected {
		return failure(ChangedFile, NoByte, "Archive file length changed")
	}
	return okStatus()
}

// LoadIndex reads a GTB table and sizes the GPK without loading it. Both files
// are rechecked for length changes before parsing.
func LoadIndex(gtbFilename, gpkFilename string) IndexResult {
	table, tableSize, status := openRegular(gtbFilename)
	if !status.OK() {
		return IndexResult{Status: status}
	}
	defer table.Close()
	if tableSize > MaxGTBBytes {
		return indexFailure(LimitExceeded, NoByte, "GTB file exceeds byte limit")
	}
	pack, packSize, status := openRegular(gpkFilename)
	if !status.OK() {
		return IndexResult{Status: status}
	}
	defer pack.Close()
	if packSize > MaxGPKBytes {
		return indexFailure(LimitExceeded, NoByte, "GPK exceeds supported seek domain")
	}
	if tableSize > uint64(int(^uint(0)>>1)) {
		return indexFailure(LimitExceeded, NoByte, "GTB input exceeds container limit")
	}
	data := make([]byte, int(tableSize))
	if _, err := table.Seek(0, io.SeekStart); err != nil {
		return indexFailure(ReadFailed, NoByte, "Cannot seek GTB file")
	}
	if len(data) != 0 {
		if _, err := io.ReadFull(table, data); err != nil {
			if status := checkLength(table, tableSize); !status.OK() {
				return IndexResult{Status: status}
			}
			return indexFailure(ReadFailed, NoByte, "GTB read was incomplete without a detected length change")
		}
	}
	if status := checkLength(table, tableSize); !status.OK() {
		return IndexResult{Status: status}
	}
	if status := checkLength(pack, packSize); !status.OK() {
		return IndexResult{Status: status}
	}
	return ParseGTB(data, packSize)
}

func memberFailure(code ErrorCode, detail string) MemberResult {
	return MemberResult{Status: failure(code, NoByte, detail)}
}

// ReadMember reads exactly one validated member interval from the GPK. The GPK
// length is compared with the index before and after the read; a member is
// never resolved through the filesystem beyond the supplied GPK path.
func ReadMember(gpkFilename string, index *Index, rawName string) MemberResult {
	found := FindEntry(index, rawName)
	if !found.Status.OK() {
		return MemberResult{Status: found.Status}
	}
	entry := found.Entry
	if entry.Length > MaxMemberBytes {
		return memberFailure(LimitExceeded, "Member exceeds read byte limit")
	}
	if entry.Offset > math.MaxInt64 {
		return memberFailure(LimitExceeded, "Member offset exceeds host seek domain")
	}
	file, size, status := openRegular(gpkFilename)
	if !status.OK() {
		return MemberResult{Status: status}
	}
	defer file.Close()
	if size != index.gpkSize {
		return memberFailure(ChangedFile, "GPK length differs from validated index")
	}
	if entry.Offset > size || entry.Length > size-entry.Offset {
		return memberFailure(InvalidFormat, "Member range exceeds GPK EOF")
	}
	if entry.Length > uint64(int(^uint(0)>>1)) {
		return memberFailure(LimitExceeded, "Member exceeds container limit")
	}
	data := make([]byte, int(entry.Length))
	read, err := file.ReadAt(data, int64(entry.Offset))
	if err != nil && err != io.EOF {
		return memberFailure(ReadFailed, "Archive member read failed")
	}
	if uint64(read) != entry.Length {
		if status := checkLength(file, size); !status.OK() {
			return MemberResult{Status: status}
		}
		return memberFailure(ReadFailed, "Member read was incomplete without a detected length change")
	}
	if status := checkLength(file, size); !status.OK() {
		return MemberResult{Status: status}
	}
	return MemberResult{Status: okStatus(), Entry: entry, Bytes: data}
}
