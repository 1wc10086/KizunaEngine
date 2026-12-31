package format

import (
	"encoding/binary"
	"os"
)

// PacBucket is one entry of the 255-entry bucket table at 0x0C. A bucket
// groups records whose key starts with the bucket index; records are stored
// contiguously starting at FirstRecordIndex.
type PacBucket struct {
	FirstRecordIndex uint32
	RecordCount      uint32
}

// PacEntry is one 40-byte record: a 32-byte key plus the data region.
type PacEntry struct {
	Key        PacKey
	DataSize   uint32
	DataOffset uint32
	Bucket     uint8
}

// DisplayNameLossy renders the entry key for logs.
func (e *PacEntry) DisplayNameLossy(nls Nls) string {
	return KeyDisplayLossy(e.Key, nls)
}

// PacArchive is an open PAC file. The bucket/record tables are parsed once at
// open time; entry payloads are read on demand with ReadAt, so only the
// tables (not the archive contents) stay in memory.
//
// The embedded *os.File is opened read-only and kept for the archive's
// lifetime; Close releases it. The zero value is not usable.
type PacArchive struct {
	path       string
	file       *os.File
	archiveLen int64
	buckets    []PacBucket
	entries    []PacEntry
	entryByKey map[PacKey]int
}

// OpenPacFile opens and indexes a PAC archive. Only the header, bucket table,
// and record table are read up front; payloads are read lazily.
func OpenPacFile(path string) (*PacArchive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, ioError(path, err)
	}
	archive, err := openPacFile(f, path)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return archive, nil
}

func openPacFile(f *os.File, path string) (*PacArchive, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, ioError(path, err)
	}
	archiveLen := info.Size()
	if archiveLen < PacRecordBase {
		return nil, &AssetError{Kind: AssetErrPacTooSmall, Path: path, Len: archiveLen}
	}

	header := make([]byte, PacRecordBase)
	if _, err := f.ReadAt(header, 0); err != nil {
		return nil, ioError(path, err)
	}
	buckets, err := parseBuckets(path, header)
	if err != nil {
		return nil, err
	}

	tableEnd, err := recordTableEnd(path, archiveLen, buckets)
	if err != nil {
		return nil, err
	}
	recordBytesLen := tableEnd - PacRecordBase
	var recordBytes []byte
	if recordBytesLen > 0 {
		recordBytes = make([]byte, recordBytesLen)
		if _, err := f.ReadAt(recordBytes, PacRecordBase); err != nil {
			return nil, ioError(path, err)
		}
	}

	return fromPacParts(path, f, archiveLen, buckets, recordBytes)
}

func fromPacParts(path string, f *os.File, archiveLen int64, buckets []PacBucket, recordBytes []byte) (*PacArchive, error) {
	entries := make([]PacEntry, 0)
	entryByKey := make(map[PacKey]int)

	for bucketIndex, bucket := range buckets {
		first := uint64(bucket.FirstRecordIndex)
		count := uint64(bucket.RecordCount)
		if count == 0 {
			continue
		}

		lastExclusive := first + count
		lastRecordEnd := uint64(PacRecordBase) + lastExclusive*uint64(PacRecordSize)
		if lastRecordEnd > uint64(archiveLen) {
			return nil, bucketRangeError(path, bucketIndex, bucket)
		}

		for recordIndex := first; recordIndex < lastExclusive; recordIndex++ {
			off := int(recordIndex) * PacRecordSize
			if off+PacRecordSize > len(recordBytes) {
				return nil, &AssetError{
					Kind:        AssetErrPacRecordOutOfRange,
					Path:        path,
					RecordIndex: uint32(recordIndex),
				}
			}

			var key PacKey
			copy(key[:], recordBytes[off:off+PacKeySize])
			dataSize := binary.LittleEndian.Uint32(recordBytes[off+32:])
			dataOffset := binary.LittleEndian.Uint32(recordBytes[off+36:])

			// The record table itself may sit anywhere below archiveLen, so
			// validate the payload region against the real file length before
			// trusting it for ReadAt.
			dataEnd := uint64(dataOffset) + uint64(dataSize)
			if dataEnd > uint64(archiveLen) {
				return nil, &AssetError{
					Kind:   AssetErrPacDataOutOfRange,
					Path:   path,
					Offset: dataOffset,
					Size:   dataSize,
				}
			}

			entryIndex := len(entries)
			entries = append(entries, PacEntry{
				Key:        key,
				DataSize:   dataSize,
				DataOffset: dataOffset,
				Bucket:     uint8(bucketIndex),
			})
			entryByKey[key] = entryIndex
		}
	}

	return &PacArchive{
		path:       path,
		file:       f,
		archiveLen: archiveLen,
		buckets:    buckets,
		entries:    entries,
		entryByKey: entryByKey,
	}, nil
}

func parseBuckets(path string, bytes []byte) ([]PacBucket, error) {
	if len(bytes) < PacRecordBase {
		return nil, &AssetError{Kind: AssetErrPacTooSmall, Path: path, Len: int64(len(bytes))}
	}
	buckets := make([]PacBucket, 0, PacBucketCount)
	for i := 0; i < PacBucketCount; i++ {
		off := PacBucketTableOffset + i*8
		buckets = append(buckets, PacBucket{
			FirstRecordIndex: binary.LittleEndian.Uint32(bytes[off:]),
			RecordCount:      binary.LittleEndian.Uint32(bytes[off+4:]),
		})
	}
	return buckets, nil
}

// recordTableEnd finds the end of the record table from the highest
// first+count across buckets and checks it against the file length. Note that
// zero-count buckets still contribute their first index, matching the Rust
// original.
func recordTableEnd(path string, archiveLen int64, buckets []PacBucket) (int64, error) {
	var maxRecordIndex uint64
	for _, bucket := range buckets {
		end := uint64(bucket.FirstRecordIndex) + uint64(bucket.RecordCount)
		if end > maxRecordIndex {
			maxRecordIndex = end
		}
	}

	end := uint64(PacRecordBase) + maxRecordIndex*uint64(PacRecordSize)
	if end > uint64(archiveLen) {
		return 0, &AssetError{
			Kind:   AssetErrPacBucketOutOfRange,
			Path:   path,
			Bucket: 0,
			First:  0,
			Count:  uint32(maxRecordIndex),
		}
	}
	return int64(end), nil
}

func bucketRangeError(path string, bucketIndex int, bucket PacBucket) error {
	return &AssetError{
		Kind:   AssetErrPacBucketOutOfRange,
		Path:   path,
		Bucket: bucketIndex,
		First:  bucket.FirstRecordIndex,
		Count:  bucket.RecordCount,
	}
}

// Path returns the host path this archive was opened from.
func (p *PacArchive) Path() string { return p.path }

// Buckets returns the parsed bucket table (read-only).
func (p *PacArchive) Buckets() []PacBucket { return p.buckets }

// Entries returns the parsed record table (read-only).
func (p *PacArchive) Entries() []PacEntry { return p.entries }

// FindEntry looks a key up in the archive. It returns (nil, nil) when the key
// is absent, and an error when the key's first byte cannot address a bucket.
func (p *PacArchive) FindEntry(key PacKey) (*PacEntry, error) {
	bucket, err := firstBucketByte(key)
	if err != nil {
		return nil, err
	}
	if int(bucket) >= PacBucketCount {
		return nil, &AssetError{Kind: AssetErrPacUnsupportedBucket, FirstByte: key[0]}
	}
	index, ok := p.entryByKey[key]
	if !ok {
		return nil, nil
	}
	return &p.entries[index], nil
}

// ReadEntry reads one entry's payload via ReadAt.
func (p *PacArchive) ReadEntry(entry *PacEntry) ([]byte, error) {
	if uint64(entry.DataSize) > uint64(maxInt()) {
		return nil, &AssetError{
			Kind:   AssetErrPacDataOutOfRange,
			Path:   p.path,
			Offset: entry.DataOffset,
			Size:   entry.DataSize,
		}
	}
	buf := make([]byte, int(entry.DataSize))
	if len(buf) == 0 {
		return buf, nil
	}
	if _, err := p.file.ReadAt(buf, int64(entry.DataOffset)); err != nil {
		return nil, ioError(p.path, err)
	}
	return buf, nil
}

// ReadKey reads the payload for a key. found is false when the key is absent.
func (p *PacArchive) ReadKey(key PacKey) (data []byte, found bool, err error) {
	entry, err := p.FindEntry(key)
	if err != nil || entry == nil {
		return nil, false, err
	}
	data, err = p.ReadEntry(entry)
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// Close releases the underlying file handle. It is safe to call more than
// once.
func (p *PacArchive) Close() error {
	if p.file == nil {
		return nil
	}
	err := p.file.Close()
	p.file = nil
	return err
}
