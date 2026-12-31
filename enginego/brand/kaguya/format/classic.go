package format

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

// 早期光盘将所有包直接放在程序旁。不能只凭 scr.arc 名称探测，
// 其他品牌也用这个文件名，且 ADV01 的 LINK 后四字节本身就是条目数。
func ClassicScriptPath(dir string) string {
	path := findKaguyaChild(dir, "scr.arc", false)
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var h [12]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return ""
	}
	has := func(name string) bool { return findKaguyaChild(dir, name+".arc", false) != "" }
	switch {
	case string(h[:8]) == "LINK3scr":
		if has("bgd") && (has("tblname") && has("tblstr") || hasScriptParams(dir) && findKaguyaChild(dir, "message.dat", false) != "") {
			return path
		}
	case string(h[:4]) == "LIN2" || string(h[:4]) == "WFL1" || string(h[:4]) == "FL03":
		if has("tblstr") && has("bg_") && has("sp_") {
			return path
		}
	case string(h[:4]) == "LINK" && binary.LittleEndian.Uint32(h[4:]) <= 65535:
		if has("bg_") && has("cg_") && has("sp_") && has("mid") {
			return path
		}
	}
	return ""
}

// LINK 先排所有文件名再排偏移表。LIN2 改成每项独立的变长记录。
// 目录一次读入，媒体正文始终按需 ReadAt。
func (a *GameSysArchive) readClassicIndex(h []byte) error {
	u := binary.LittleEndian.Uint32
	n := int(u(h[4:]))
	bad := errors.New("kaguya: invalid LINK/LIN2 directory")
	if n <= 0 || n > 1<<18 {
		return bad
	}
	info, err := a.file.Stat()
	if err != nil {
		return err
	}
	r := bufio.NewReader(io.NewSectionReader(a.file, 8, info.Size()-8))
	linear := string(h[:4]) == "LINK"
	var names []byte
	if linear {
		size := int(u(h[8:]))
		if size < n || size > 16<<20 {
			return bad
		}
		names = make([]byte, size)
		if _, err = io.ReadFull(io.NewSectionReader(a.file, 12, int64(size)), names); err != nil {
			return err
		}
		r.Reset(io.NewSectionReader(a.file, int64(12+size), int64(8*n)))
	}
	a.entries = make(map[string]gameSysEntry, n)
	for range n {
		var b [258]byte
		var name string
		length := 10
		if linear {
			p := bytes.IndexByte(names, 0)
			if p <= 0 || p > 256 {
				return bad
			}
			name = decodeCP932Plain(names[:p])
			names = names[p+1:]
			length = 8
		} else {
			if _, err = io.ReadFull(r, b[:2]); err != nil {
				return err
			}
			size := int(binary.LittleEndian.Uint16(b[:]))
			if size < 1 || size > 256 {
				return bad
			}
			if _, err = io.ReadFull(r, b[:size]); err != nil {
				return err
			}
			name = gameSysString(b[:size])
		}
		if _, err = io.ReadFull(r, b[:length]); err != nil {
			return err
		}
		name = gameSysKey(name)
		entry := gameSysEntry{offset: int64(u(b[:])), size: u(b[4:])}
		if name == "" || entry.offset+int64(entry.size) > info.Size() {
			return bad
		}
		entry.shortWindow = (!linear && b[8] == 1) || (linear && (strings.HasSuffix(name, ".bg_") || strings.HasSuffix(name, ".sp_") || strings.HasSuffix(name, ".cg_")))
		a.entries[name] = entry
		a.names = append(a.names, name)
	}
	return nil
}

// LIN2 的控制位从高到低，两个复制指令共用一个长度字节；即使
// 中途插入字面量或跨过控制字节，前一个指令留下的高半字节仍有效。
func unpackShortWindow(src []byte) ([]byte, error) {
	if len(src) < 4 {
		return nil, io.ErrUnexpectedEOF
	}
	n := int(binary.LittleEndian.Uint32(src))
	if n <= 0 || n > gameSysMaxEntry || n > len(src)*17 {
		return nil, errors.New("kaguya: invalid LIN2 extent")
	}
	return unpackLZSSLin2(src[4:], n), nil
}
