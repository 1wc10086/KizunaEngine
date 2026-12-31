// SPDX-License-Identifier: MPL-2.0

package resource

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

type SelectIniEntry struct {
	Dir  string
	Name string
}

// SelectIniEntries reads the append roots in launcher order.
func SelectIniEntries(root string) []SelectIniEntry {
	path := CaseFile(root, "Select.ini")
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	// Select.ini 通常是 UTF-8，但老发行版可能是 CP932。
	if !utf8.Valid(raw) {
		if decoded, derr := japanese.ShiftJIS.NewDecoder().Bytes(raw); derr == nil {
			text = string(decoded)
		}
	}
	var out []SelectIniEntry
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) > 2 {
			continue
		}
		e := SelectIniEntry{Dir: cols[0]}
		if len(cols) == 2 {
			e.Name = cols[1]
		}
		out = append(out, e)
	}
	return out
}

// gameexeCandidates 是 Gameexe 的文件名候选（本地化发行版用 ZH/EN 等后缀）。
var gameexeCandidates = []string{
	"Gameexe.dat", "Gameexe.ini", "gameexe.dat", "gameexe.ini",
	"GameexeEN.dat", "GameexeEN.ini",
	"GameexeZH.dat", "GameexeZH.ini",
	"GameexeZHTW.dat", "GameexeZHTW.ini",
	"GameexeDE.dat", "GameexeDE.ini",
	"GameexeES.dat", "GameexeES.ini",
	"GameexeFR.dat", "GameexeFR.ini",
	"GameexeID.dat", "GameexeID.ini",
}

// GameFiles uses the launcher's first Select.ini entry. A single directory
// read resolves all localized Gameexe candidates and avoids retrying every
// extension and spelling on Android shared storage.
func GameFiles(root string) (scene, config string) {
	if root == "" {
		return "", ""
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", ""
	}
	dir := root
	appendEntries := []SelectIniEntry(nil)
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), "Select.ini") && !entry.IsDir() {
			appendEntries = SelectIniEntries(root)
			break
		}
	}
	useAppend := false
	if len(appendEntries) > 0 {
		relative := normalizeRelative(appendEntries[0].Dir)
		if relative == "" {
			return "", ""
		}
		if relative != "." {
			useAppend = true
			dir = casePath(root, relative, true)
			if dir == "" {
				return "", ""
			}
			entries, err = os.ReadDir(dir)
			if err != nil {
				return "", ""
			}
		}
	}
	best := len(gameexeCandidates)
	dataDir := ""
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			if strings.EqualFold(name, "Data") && (dataDir == "" || name == "Data") {
				dataDir = filepath.Join(dir, name)
			}
			continue
		}
		if strings.EqualFold(name, "Scene.pck") && (scene == "" || name == "Scene.pck") {
			scene = filepath.Join(dir, name)
			continue
		}
		if !strings.HasPrefix(strings.ToLower(name), "gameexe") {
			continue
		}
		for i, candidate := range gameexeCandidates {
			if i > best {
				break
			}
			if strings.EqualFold(name, candidate) {
				if i < best || name == candidate {
					best, config = i, filepath.Join(dir, name)
				}
				break
			}
		}
	}
	if !useAppend && scene == "" && dataDir != "" {
		scene = CaseFile(dataDir, "Scene.pck")
		if scene != "" && config == "" {
			for _, candidate := range gameexeCandidates {
				if config = CaseFile(dataDir, candidate); config != "" {
					break
				}
			}
		}
	}
	return scene, config
}

// AppendRoot resolves the selected directory with the same spelling used
// for the initial Scene.pck lookup.
func AppendRoot(project, appendDir string) string {
	return casePath(project, appendDir, true)
}

// SceneFileForAppend never searches subsequent appends: each Scene.pck owns
// its scene numbers, user command table and bytecode offsets.
func SceneFileForAppend(project, appendDir string) string {
	base := AppendRoot(project, appendDir)
	scene := CaseFile(base, "Scene.pck")
	if scene == "" && normalizeRelative(appendDir) == "." {
		scene = CaseFile(project, "Data/Scene.pck")
	}
	return scene
}

// AppendRoots mirrors the Rust runtime's resource search: begin at the active
// Select.ini entry and continue forward. Never borrow an earlier episode's
// version of an asset when opening a later one.
func AppendRoots(project string, entries []SelectIniEntry, active string) []string {
	if len(entries) == 0 {
		return []string{project}
	}
	current := foldASCII(normalizeRelative(active))
	if current != "." {
		for i, entry := range entries {
			if foldASCII(normalizeRelative(entry.Dir)) == current {
				entries = entries[i:]
				break
			}
		}
	}
	roots := make([]string, 0, len(entries))
	for _, entry := range entries {
		if dir := AppendRoot(project, entry.Dir); dir != "" {
			roots = append(roots, dir)
		}
	}
	return roots
}
