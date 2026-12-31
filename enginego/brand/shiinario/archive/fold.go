package archive

import (
	"strings"

	"kizuna/enginego/core/textcodec"
)

// ShiinaRio archive names are stored as code page 932. OpenShiina's CString
// reads up to the first NUL, then converts CP932 to UTF-8; a malformed name is
// not fatal, it simply decodes to replacement characters.
func cStringCP932(record []byte) string {
	end := 0
	for end < len(record) && record[end] != 0 {
		end++
	}
	return textcodec.DecodeCP932(record[:end])
}

// foldCase is OpenShiina's Text::FoldCase: ASCII a-z and the full-width Latin
// letters U+FF41-FF5A. It deliberately does not case-fold other Unicode,
// because archive names and GameMap keys are ASCII/CP932-derived. Both
// Archive.Find and the FormatManager maps use this same folding.
func foldCase(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c >= 'a' && c <= 'z' {
			b[i] = c - 0x20
			continue
		}
		if c == 0xEF && i+2 < len(b) && b[i+1] == 0xBD {
			t := b[i+2]
			if t >= 0x81 && t <= 0x9A {
				b[i+1] = 0xBC
				b[i+2] = t + 0x20
			}
			i += 2
		}
	}
	return string(b)
}

func containsFold(text, part string) bool {
	return strings.Contains(foldCase(text), foldCase(part))
}

func equalsFold(a, b string) bool {
	return len(a) == len(b) && foldCase(a) == foldCase(b)
}

// fileName is the part after the last slash or backslash, matching
// OpenShiina's Files::FileName (Windows separators are accepted even on Linux).
func fileName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[i+1:]
		}
	}
	return path
}

func directoryName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' || path[i] == '\\' {
			return path[:i]
		}
	}
	return ""
}

func fileNameWithoutExtension(path string) string {
	name := fileName(path)
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[:dot]
	}
	return name
}

func fileExtension(path string) string {
	name := fileName(path)
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[dot:]
	}
	return ""
}

// guessType labels an entry from its extension. The SCN/session layer can use
// Entry.Type to route a file without reopening it.
func guessType(name string) string {
	ext := foldCase(fileExtension(name))
	switch ext {
	case ".S25", ".MI4", ".BMP", ".PNG", ".JPG", ".JPEG", ".CHD":
		return "image"
	case ".WAV", ".OGG", ".OGV", ".PAD", ".MP3":
		return "audio"
	case ".TXT", ".SCR", ".INI", ".CSV", ".JSON", ".LUA":
		return "text"
	}
	return "binary"
}
