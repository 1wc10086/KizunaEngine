package format

import (
	"bytes"
	"fmt"
	"strings"
)

// ParseArchiveDatPaths parses profile 0 of an ARCHIVE.DAT file.
func ParseArchiveDatPaths(data []byte, nls Nls) ([]string, error) {
	return ParseArchiveDatProfile(data, nls, 0)
}

// ParseArchiveDatProfile selects a comma-delimited archive profile from
// ARCHIVE.DAT and splits its pipe-delimited path list.
//
// Newer Game.exe uses set_system_path(index) to switch profiles at runtime.
// The text is decoded before splitting so a Shift-JIS/GBK trail byte can never
// be mistaken for a delimiter. Returned paths use backslashes, like the native
// engine's internal names.
func ParseArchiveDatProfile(data []byte, nls Nls, profile int) ([]string, error) {
	if len(data) == 0 {
		return nil, &AssetError{Kind: AssetErrInvalidArchiveDat, Reason: "file is empty"}
	}

	end := bytes.IndexByte(data, 0)
	if end < 0 {
		end = len(data)
	}
	text, err := nls.Decode(data[:end])
	if err != nil {
		return nil, err
	}

	profiles := strings.Split(text, ",")
	if profile < 0 || profile >= len(profiles) {
		return nil, &AssetError{
			Kind:   AssetErrInvalidArchiveDat,
			Reason: fmt.Sprintf("archive profile %d is absent", profile),
		}
	}
	selected := profiles[profile]
	compact := strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', ' ', '\t':
			return -1
		}
		return r
	}, selected)

	paths := make([]string, 0)
	for _, item := range strings.Split(compact, "|") {
		if item == "" {
			continue
		}
		paths = append(paths, strings.ReplaceAll(item, "/", "\\"))
	}
	if len(paths) == 0 {
		return nil, &AssetError{Kind: AssetErrInvalidArchiveDat, Reason: "no path entries"}
	}
	return paths, nil
}
