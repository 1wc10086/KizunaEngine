package format

import "strings"

// Some LINK6 tables use the archive stem as a virtual extension. A scene
// numbered .cg02 can be a background, a transparent overlay or an animation.
// Keep the script's original ID and choose a physical name only on access.
func numberedArchive(s, prefix string) bool {
	return len(s) == len(prefix)+2 && strings.HasPrefix(s, prefix) &&
		s[len(prefix)] >= '0' && s[len(prefix)] <= '9' &&
		s[len(prefix)+1] >= '0' && s[len(prefix)+1] <= '9'
}

func splitLINKName(name string) (stem, archive string) {
	if strings.Contains(name, ":") {
		return "", ""
	}
	i := strings.LastIndexByte(name, '.')
	if i <= 0 {
		return "", ""
	}
	return name[:i], strings.ToLower(name[i+1:])
}

// ResolveLINKAudio also restores the container extension for the host's
// file cache. Already-qualified references from later games pass through.
func ResolveLINKAudio(name string) string {
	stem, archive := splitLINKName(name)
	if archive == "bgm" || archive == "sed" || numberedArchive(archive, "voice") {
		return archive + ":\\" + stem + ".ogg"
	}
	return name
}

func (v *VFS) ResolveLINKImage(name string) string {
	stem, archive := splitLINKName(name)
	// 旧版 Pattern 用 cgd 或单数字 cgN。部分发行版磁盘名补了零，
	// 先查同名封包，只有查不到该条目时才检查补零的文件。
	shortCG := len(archive)==3 && archive[:2]=="cg" && archive[2]>='0' && archive[2]<='9'
	if v == nil || !(shortCG || archive=="cgd" || archive == "bgd" || archive == "spd" || numberedArchive(archive, "sp") || numberedArchive(archive, "cg")) {
		return name
	}
	stem = strings.TrimLeft(stem, "\\/")
	find := func(group string) string {
		for _, ext := range [...]string{".bmp", ".alp", ".anm", ".plt"} {
			if v.HasEntry(group+".arc", stem+ext) {
				return group + ":\\" + stem + ext
			}
		}
		return ""
	}
	if physical := find(archive); physical != "" {
		return physical
	}
	if shortCG {
		if physical := find("cg0"+archive[2:]); physical != "" {
			return physical
		}
	}
	return name
}
