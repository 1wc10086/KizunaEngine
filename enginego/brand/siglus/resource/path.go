// SPDX-License-Identifier: MPL-2.0

// Package resource resolves the Windows asset paths used by Siglus scripts
// to local game files on case-sensitive and case-insensitive hosts.
package resource

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type directoryIndex struct {
	modified time.Time
	names    map[string]string
}

var indexedDirectories = struct {
	sync.Mutex
	entries map[string]directoryIndex
}{entries: make(map[string]directoryIndex)}

// The Rust resolver folds ASCII only. Distinct Japanese names and non-ASCII
// translations must keep their spelling instead of being Unicode-normalized.
func foldASCII(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			buf := []byte(s)
			for j := i; j < len(buf); j++ {
				if buf[j] >= 'A' && buf[j] <= 'Z' {
					buf[j] += 'a' - 'A'
				}
			}
			return string(buf)
		}
	}
	return s
}

func indexedName(dir, name string, refresh bool) string {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	key := foldASCII(name)
	indexedDirectories.Lock()
	index, cached := indexedDirectories.entries[dir]
	indexedDirectories.Unlock()
	if !refresh && cached && index.modified.Equal(info.ModTime()) {
		return index.names[key]
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	index = directoryIndex{modified: info.ModTime(), names: make(map[string]string, len(entries))}
	for _, entry := range entries {
		key := foldASCII(entry.Name())
		if _, exists := index.names[key]; exists {
			// Two entries match the folded spelling. Only an exact request
			// can distinguish them, as in resolve_windows_case_insensitive_path.
			index.names[key] = ""
		} else {
			index.names[key] = entry.Name()
		}
	}
	indexedDirectories.Lock()
	// Bound the process-wide index when the library contains many games.
	if len(indexedDirectories.entries) >= 256 {
		clear(indexedDirectories.entries)
	}
	indexedDirectories.entries[dir] = index
	indexedDirectories.Unlock()
	return index.names[key]
}

func normalizeRelative(name string) string {
	relative := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if !fs.ValidPath(relative) || strings.ContainsAny(relative, ":\x00") {
		return ""
	}
	return relative
}

// CaseFile resolves a validated forward-slash path relative to root. The
// exact spelling wins when a case-sensitive filesystem contains duplicates.
func CaseFile(root, relative string) string {
	return casePath(root, relative, false)
}

// PathExists implements the script's file-existence check, which accepts
// directories as well as files and resolves case after trying the exact path.
func PathExists(name string) bool {
	if _, err := os.Stat(name); err == nil {
		return true
	}
	absolute, err := filepath.Abs(name)
	if err != nil {
		return false
	}
	volume := filepath.VolumeName(absolute)
	root := volume + string(filepath.Separator)
	relative := strings.TrimLeft(filepath.ToSlash(absolute[len(volume):]), "/")
	return CaseFile(root, relative) != "" || casePath(root, relative, true) != ""
}

func casePath(root, relative string, directory bool) string {
	relative = normalizeRelative(relative)
	if root == "" || relative == "" {
		return ""
	}
	isWanted := func(info fs.FileInfo) bool {
		if directory {
			return info.IsDir()
		}
		return info.Mode().IsRegular()
	}
	exact := filepath.Join(root, filepath.FromSlash(relative))
	if info, err := os.Stat(exact); err == nil {
		if isWanted(info) {
			return exact
		}
		return ""
	}
	parts := strings.Split(relative, "/")
	for i, part := range parts {
		candidate := filepath.Join(root, part)
		info, err := os.Stat(candidate)
		if os.IsNotExist(err) {
			name := indexedName(root, part, false)
			if name == "" {
				// A file may have been created after the directory was indexed.
				name = indexedName(root, part, true)
			}
			if name == "" {
				return ""
			}
			candidate = filepath.Join(root, name)
			info, err = os.Stat(candidate)
			if os.IsNotExist(err) {
				// An external rename may invalidate a cached spelling even
				// on filesystems that report coarse directory mtimes.
				name = indexedName(root, part, true)
				if name == "" {
					return ""
				}
				candidate = filepath.Join(root, name)
				info, err = os.Stat(candidate)
			}
		}
		if err != nil {
			return ""
		}
		if i == len(parts)-1 {
			if isWanted(info) {
				return candidate
			}
			return ""
		}
		if !info.IsDir() {
			return ""
		}
		root = candidate
	}
	return ""
}

// Find searches explicit relative paths from the project, then the selected
// append directories in their declared order. An explicit extension fixes
// the format searched, even if another format with that stem exists.
func Find(project string, roots []string, subdir, name string, extensions []string) string {
	rel := normalizeRelative(name)
	if rel == "" || rel == "." {
		return ""
	}
	if strings.Contains(rel, "/") {
		if candidate := CaseFile(project, rel); candidate != "" {
			return candidate
		}
	}
	if path.Ext(rel) != "" {
		extensions = []string{""}
	}
	for _, root := range roots {
		for _, ext := range extensions {
			if candidate := CaseFile(root, path.Join(subdir, rel+ext)); candidate != "" {
				return candidate
			}
		}
	}
	return ""
}
