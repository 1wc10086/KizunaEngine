// Package layout identifies the loose script that OnscripterYuri starts with.
package layout

import (
	"os"
	"path/filepath"
	"strings"
)

// scriptNames follows ScriptHandler::readScript's precedence. An asset
// archive alone cannot start the interpreter.
var scriptNames = [...]string{
	"0.txt", "00.txt", "nscr_sec.dat", "nscript.___", "nscript.dat",
	"onscript.nt2", "onscript.nt3",
}

// EntryName returns the original spelling so case-sensitive hosts can open it.
func EntryName(names []string) string {
	for _, candidate := range scriptNames {
		for _, name := range names {
			if strings.EqualFold(name, candidate) {
				return name
			}
		}
	}
	return ""
}

// FindScript checks the selected directory and any data directories below it.
// Installer layouts may wrap the actual game in a SETUP directory.
func FindScript(root string) string {
	if root == "" {
		return ""
	}
	type directory struct {
		path  string
		depth int
	}
	dirs := []directory{{root, 0}}
	for i := 0; i < len(dirs) && i < 8192; i++ {
		dir := dirs[i]
		entries, err := os.ReadDir(dir.path)
		if err != nil {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				if dir.depth < 6 && len(dirs) < 8192 {
					dirs = append(dirs, directory{filepath.Join(dir.path, entry.Name()), dir.depth + 1})
				}
				continue
			}
			if entry.Type().IsRegular() {
				names = append(names, entry.Name())
			}
		}
		if name := EntryName(names); name != "" {
			return filepath.Join(dir.path, name)
		}
	}
	return ""
}
