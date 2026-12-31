package persist

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	nativeReadBytes = 10240
	// Three shipped layouts observed in the sample set: 128 flags + viewed +
	// 256 event bits + 10240 read marks. The older build views 256 entries and
	// sometimes omits the trailing CRC; the later build views 512 entries.
	// All fields are little-endian.
	nativeSize        = 128 + 256 + 256 + nativeReadBytes + 4 // 10884
	nativeSizeNoCRC   = nativeSize - 4                        // 10880
	nativeWideSize    = 128 + 512 + 256 + nativeReadBytes + 4 // 11140
	nativeMaxProgress = nativeWideSize
)

type NativeProgress struct {
	Flags  [128]byte
	Viewed [512]byte // the trailing 256 entries stay zero on the 256-view build
	Events [256]byte
	Read   [nativeReadBytes]byte
}

// nativeLayout returns the viewed-bank width and whether a CRC is present.
// The payload is always four fixed banks, so viewed width also locates events
// and the read-mark bank. Only sizes present in the sample set are accepted:
// 10880 (narrow, no CRC), 10884 (narrow, CRC), 11140 (wide, CRC).
func nativeLayout(size int) (viewed int, checksum bool, ok bool) {
	switch size {
	case nativeSizeNoCRC:
		return 256, false, true
	case nativeSize:
		return 256, true, true
	case nativeWideSize:
		return 512, true, true
	}
	return 0, false, false
}

// ImportNativeProgress is read-only. Marble writes a raw IEEE CRC starting
// at 1234 without either standard complement; crc32.Update complements at
// both ends, so invert both boundaries. Some initial files omit the CRC.
func ImportNativeProgress(dir string) (NativeProgress, error) {
	var out NativeProgress
	files, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	var path string
	for _, d := range files {
		if !d.IsDir() && strings.EqualFold(d.Name(), "save0.dat") {
			path = filepath.Join(dir, d.Name())
			break
		}
	}
	if path == "" {
		return out, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, nativeMaxProgress+1))
	if err != nil {
		return out, err
	}
	viewed, checksum, ok := nativeLayout(len(b))
	if !ok {
		return out, fmt.Errorf("marble: invalid native progress size %d", len(b))
	}
	payload := len(b)
	if checksum {
		payload -= 4
		if crc := ^crc32.Update(^uint32(1234), crc32.IEEETable, b[:payload]); crc != binary.LittleEndian.Uint32(b[payload:]) {
			return out, fmt.Errorf("marble: native progress checksum mismatch")
		}
	}
	copy(out.Flags[:], b[:128])
	copy(out.Viewed[:], b[128:128+viewed])
	events := 128 + viewed
	copy(out.Events[:], b[events:events+256])
	read := events + 256
	copy(out.Read[:], b[read:read+nativeReadBytes])
	return out, nil
}

func HasBit(b []byte, bit int) bool {
	return bit >= 0 && bit/8 < len(b) && b[bit/8]&(1<<uint(bit%8)) != 0
}
