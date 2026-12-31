package core

import (
	"os"
	"path/filepath"
	"strings"
)

func ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func WriteAll(path string, data []byte) error {
	if err := EnsureParentDir(path); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func AtomicWrite(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := WriteAll(tmp, data); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func FileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

func DirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// FindChildDirectory resolves a conventional directory name used by Windows
// game layouts on both case-sensitive and case-insensitive filesystems. An
// exact spelling takes precedence; two folded matches are not interchangeable.
func FindChildDirectory(root, name string) string {
	if root == "" || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return ""
	}
	exact := filepath.Join(root, name)
	if DirExists(exact) {
		return exact
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var match string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.EqualFold(entry.Name(), name) {
			continue
		}
		if match != "" {
			return ""
		}
		match = filepath.Join(root, entry.Name())
	}
	return match
}

func PathExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func ReadFileString(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func ListFilesTop(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	return names, nil
}
