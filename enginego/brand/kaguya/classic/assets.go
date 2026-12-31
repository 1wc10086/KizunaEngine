// Package classic handles the pre-params.dat ADV and LINK3 interpreters.
// They share a stage, but have different script counters and resource IDs.
package classic

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/encoding/japanese"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/media"
	"kizuna/enginego/core"
)

var le = binary.LittleEndian
var bad = errors.New("kaguya: invalid classic record")

type assets struct {
	arcs            map[string]*format.GameSysArchive
	vfs             *format.VFS
	records         *format.Message
	labels          []wflLabel
	wideVars        bool
	names, speakers []string
	table, index    []byte
	plain           bool
	cache           string
	discPath        string // 光盘音轨在游戏根目录，不能跟随存档目录切换。
}

func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

func (s *Session) OpenExtras(dir string, _ []string, cache string) (info core.Info, err error) {
	root, ok := format.FindGameDir(dir)
	if !ok {
		return info, bad
	}
	path := format.ClassicScriptPath(root)
	f, err := os.Open(path)
	if err != nil {
		return info, err
	}
	var h [8]byte
	_, err = f.ReadAt(h[:], 0)
	f.Close()
	if err != nil {
		return info, err
	}
	*s = Session{}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	s.plain = string(h[:4]) == "LINK" && string(h[:8]) != "LINK3scr"
	// ADV01 plays the loose opening from AVI. Keep movie decoding
	// on the host and let MovieDone enter the interactive title.
	if s.plain {
		p := filepath.Join(root, "AVI", "OP.avi")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			s.opening = p
		}
	}
	s.cache = media.AudioDir(cache, root)
	if !core.EnsureDir(s.cache) {
		s.cache = ""
	}
	s.arcs = make(map[string]*format.GameSysArchive)
	files, err := os.ReadDir(root)
	if err != nil {
		return info, err
	}
	var mounts []format.Mount
	for _, file := range files {
		name := strings.ToLower(file.Name())
		p := filepath.Join(root, file.Name())
		switch name {
		case "audio_track_lba114105.wav":
			s.discPath = p
		case "tblstr.arc", "tblname.arc", "tblstr.ari":
			st, err := os.Stat(p)
			if err != nil || st.Size() > 32<<20 {
				return info, bad
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return info, err
			}
			switch name {
			case "tblstr.arc":
				s.table = b
			case "tblstr.ari":
				s.index = b
			case "tblname.arc":
				if err = s.readNames(b); err != nil {
					return info, err
				}
			}
			continue
		}
		if !strings.HasSuffix(name, ".arc") {
			continue
		}
		if string(h[:8]) == "LINK3scr" {
			mounts = append(mounts, format.Mount{Name: file.Name()})
			continue
		}
		key := strings.TrimSuffix(name, ".arc")
		switch key {
		case "parts", "stand", "dan", "scr", "bg_", "cg_", "cgw", "sp_", "wav", "vo1", "vo2", "vo3", "vo4", "vo5", "voi", "voi_new", "voi_old", "bgm", "mid", "vrm":
			a, err := format.OpenGameSysArchive(p)
			if err != nil {
				return info, err
			}
			s.arcs[key] = a
		}
	}
	if len(mounts) > 0 {
		var key []byte
		if len(s.names) == 0 && len(s.table) == 0 {
			key, err = s.readVer3(root)
			if err != nil {
				return info, err
			}
		} else if len(s.names) == 0 || !bytes.HasPrefix(s.table, []byte("[STRTBL]")) {
			return info, bad
		}
		s.vfs = format.OpenGameVFS(root, mounts, key)
		s.entry = "start.scr"
	} else {
		if s.arcs["scr"] == nil {
			return info, bad
		}
		for _, name := range []string{"init.scr", "start.scr", "day_01.scr", "buss.scr"} {
			if s.arcs["scr"].Has(name) {
				s.entry = name
				break
			}
		}
	}
	if s.entry == "" {
		return info, fmt.Errorf("kaguya: classic entry scenario missing")
	}
	title := filepath.Base(root)
	if strings.EqualFold(title, "data") {
		title = filepath.Base(filepath.Dir(root))
	}
	s.info = core.Info{Width: 640, Height: 480, Title: title, Version: "Kaguya " + string(h[:4])}
	if s.vfs != nil {
		s.info.Version = "Kaguya LINK3"
	}
	if err = s.loadTitle(); err != nil {
		return info, err
	}
	if s.arcs["parts"] != nil {
		s.wideVars = s.arcs["scr"].Has("globalvalue.scr")
	}
	s.initStore(root)
	s.readProfile(root)
	s.readCatalog(root)
	s.loadArtwork()
	s.loadOptions(root)
	s.loadDisplay(cache)
	s.loadWFLPreferences()
	return s.info, nil
}

func (s *Session) Close() error {
	err := s.flushProgress()
	for _, a := range s.arcs {
		err = errors.Join(err, a.Close())
	}
	if s.vfs != nil {
		err = errors.Join(err, s.vfs.Close())
	}
	*s = Session{}
	return err
}

func plain(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	v, _ := japanese.ShiftJIS.NewDecoder().Bytes(b)
	return string(v)
}

// MESNAM uses plain Shift-JIS names. F-NAME has a separate count and
// inverted resource strings. Empty entries still occupy a script ID.
func (a *assets) readNames(b []byte) error {
	if len(b) < 12 || string(b[:8]) != "[MESNAM]" {
		return bad
	}
	n, p := int(le.Uint16(b[10:])), 12
	for section := 0; section < 2; section++ {
		if section == 1 {
			if len(b)-p < 16 || string(b[p:p+8]) != "[F-NAME]" {
				return bad
			}
			n = int(le.Uint32(b[p+8:]))
			p += 16
		}
		if n < 0 || n > (len(b)-p)/2 {
			return bad
		}
		table := make([]string, n)
		for i := range table {
			if p+2 > len(b) {
				return bad
			}
			size := int(le.Uint16(b[p:]))
			p += 2
			if size > len(b)-p {
				return bad
			}
			if section == 0 {
				name := plain(b[p : p+size])
				// 部分作品 [MESNAM] 0 号存的是私用区图标字形（如 KATEONE f040 解码为 U+FFFD），
				// 不是角色名；置空可避免对话框顶部/回想出现孤立的 "�" 名签，同时不进入语音人名表。
				if strings.ContainsRune(name, '\ufffd') || strings.ContainsRune(name, '\ue000') {
					name = ""
				}
				table[i] = name
			} else {
				table[i] = strings.ToLower(format.GameSysString(b[p : p+size]))
			}
			p += size
		}
		if section == 0 {
			a.speakers = table
		} else {
			a.names = table
		}
	}
	return nil
}

func at(t []string, i int) string {
	if i < 0 || i >= len(t) {
		return ""
	}
	return t[i]
}

func (a *assets) textAt(ref int, body bool) string {
	if ref < 0 {
		return ""
	}
	if a.vfs != nil {
		if a.records != nil {
			return at(a.records.Choices, ref)
		}
		if ref > len(a.table)-6 {
			return ""
		}
		n := int(le.Uint16(a.table[ref+4:]))
		if n > len(a.table)-ref-6 {
			return ""
		}
		return format.GameSysString(a.table[ref+6 : ref+6+n])
	}
	if body && len(a.index) > 0 {
		if ref >= len(a.index)/4 {
			return ""
		}
		ref = int(le.Uint32(a.index[ref*4:]))
	}
	if ref < 4 || ref > len(a.table)-8 {
		return ""
	}
	n := int(le.Uint32(a.table[ref+4:]))
	if n < 0 || n > len(a.table)-ref-8 {
		return ""
	}
	b := a.table[ref+8 : ref+8+n]
	if p := bytes.IndexByte(b, 0); p >= 0 {
		b = b[:p]
	}
	return format.GameSysString(b)
}

func (a *assets) read(group, name string) ([]byte, error) {
	if a.vfs != nil {
		return a.vfs.ReadFrom(group+".arc", name)
	}
	if arc := a.arcs[group]; arc != nil {
		return arc.Read(name)
	}
	return nil, os.ErrNotExist
}

func (a *assets) resource(name string, groups ...string) ([]byte, error) {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	for _, g := range groups {
		if a.vfs != nil {
			for _, ext := range []string{".bmp", ".alp", ".ogg", ".wav", ".mid", ".anm"} {
				if a.vfs.HasEntry(g+".arc", base+ext) {
					return a.read(g, base+ext)
				}
			}
		} else if arc := a.arcs[g]; arc != nil {
			for _, k := range []string{name, base + "." + g, base + ".ogg", base + ".wav", base + ".prs"} {
				if arc.Has(k) {
					return arc.Read(k)
				}
			}
		}
	}
	return nil, os.ErrNotExist
}
