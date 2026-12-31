package rt

import (
	"os"
	"path/filepath"
	"strings"
)

// FILEINFO only probes host paths below the roots injected by the launcher.
// A name from a script is not a capability to inspect arbitrary host files.
func (v *Vm) saveRootExists(path []byte) bool {
	_, ok := v.saveFileStat(path)
	return ok
}

// The engine does not report sizes for files in archives. FILEINFO[SIZE] is
// used for save files, so resolve it against the same root as EXIST.
func (v *Vm) resolveFileSize(path []byte) int64 {
	info, ok := v.saveFileStat(path)
	if !ok {
		return 0
	}
	return info.Size()
}

func (v *Vm) saveFileStat(path []byte) (os.FileInfo, bool) {
	root := v.paths.SavePath
	rest, exact, ok := relativeToHostDir(path, root)
	if !ok || exact {
		return nil, false
	}
	info, ok := v.relativeFileStat(hostRoot(v.paths.saveRoot, root), rest)
	return info, ok && info.Mode().IsRegular()
}

// diskDirExists 报告散盘目录是否存在（FILEINFO[FOLDER EXIST]）。
//
// Official relative queries use the game's working directory; the host
// supplies it as $_SYSTEM_PATH. Keep explicit absolute directories in the
// injected roots as well, since a script can construct a path from a variable.
func (v *Vm) diskDirExists(path []byte) bool {
	paths := &v.paths
	for _, dir := range [...]struct {
		visible []byte
		real    string
	}{
		{paths.SystemPath, paths.systemRoot}, {paths.SavePath, paths.saveRoot},
		{paths.AppDataPath, paths.appDataRoot}, {paths.PersonalPath, paths.personalRoot},
	} {
		if rest, exact, ok := relativeToHostDir(path, dir.visible); ok {
			root := hostRoot(dir.real, dir.visible)
			if exact {
				return isDir(root)
			}
			if info, ok := v.relativeFileStat(root, rest); ok && info.IsDir() {
				return true
			}
		}
	}
	info, ok := v.relativeFileStat(hostRoot(paths.systemRoot, paths.SystemPath), path)
	return ok && info.IsDir()
}

func hostRoot(real string, visible []byte) string {
	if real != "" {
		return real
	}
	// Older callers may supply their raw disk paths directly in BootConfig.
	return string(visible)
}

func relativeToHostDir(path, root []byte) (rest []byte, exact, ok bool) {
	// Match only the full script-visible prefix. Decode the suffix separately
	// and perform I/O underneath the corresponding real host directory.
	prefix := strings.TrimRight(string(root), "/\\")
	if prefix == "" || !strings.HasPrefix(string(path), prefix) {
		return nil, false, false
	}
	suffix := path[len(prefix):]
	if len(suffix) == 0 {
		return nil, true, true
	}
	if suffix[0] != '/' && suffix[0] != '\\' {
		return nil, false, false
	}
	return suffix[1:], len(suffix) == 1, true
}

func (v *Vm) relativeFileStat(root string, path []byte) (os.FileInfo, bool) {
	text := strings.ReplaceAll(v.NameCodec().Decode(path), "\\", "/")
	if root == "" || text == "" || strings.HasPrefix(text, "/") || strings.Contains(text, ":") {
		return nil, false
	}
	for _, seg := range strings.Split(text, "/") {
		if seg == ".." {
			return nil, false
		}
	}
	// os.Root keeps symlink resolution and the stat in the same confined
	// operation, including when a file is replaced during gameplay.
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, false
	}
	defer dir.Close()
	info, err := dir.Stat(filepath.FromSlash(text))
	return info, err == nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
