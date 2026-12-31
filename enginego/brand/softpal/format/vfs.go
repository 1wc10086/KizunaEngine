package format

import (
	"io"
	"os"
	"path/filepath"
)

// IsFile reports whether path exists and is a regular file.
func IsFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// FileLen returns the size of a file in bytes.
func FileLen(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, ioError(path, err)
	}
	return info.Size(), nil
}

// ReadAll reads an entire (small) file. PAC payloads must go through
// PacArchive.ReadEntry instead.
func ReadAll(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ioError(path, err)
	}
	return data, nil
}

// ReadRange reads exactly length bytes at offset from a file.
func ReadRange(path string, offset, length int64) ([]byte, error) {
	if offset < 0 || length < 0 {
		return nil, &AssetError{Kind: AssetErrVFS, Path: path, Reason: "negative offset or length"}
	}
	if length > int64(maxInt()) {
		return nil, &AssetError{Kind: AssetErrVFS, Path: path, Reason: "range is too large for this platform"}
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, ioError(path, err)
	}
	defer f.Close()

	buf := make([]byte, int(length))
	if length == 0 {
		return buf, nil
	}
	if _, err := io.ReadFull(io.NewSectionReader(f, offset, length), buf); err != nil {
		return nil, ioError(path, err)
	}
	return buf, nil
}

// SaveDirectory is where the engine writes user save data for a game root.
func SaveDirectory(root string) string {
	return filepath.Join(root, "save")
}

func maxInt() int {
	return int(^uint(0) >> 1)
}
