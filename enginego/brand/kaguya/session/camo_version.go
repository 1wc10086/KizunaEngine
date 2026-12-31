package session

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

// The version bitmap contains only captions. These releases put their
// VS_FIXEDFILEINFO at the end of Start.exe. Read a bounded tail on demand,
// so opening the game never depends on a Windows executable being present.
func readCamoVersions(root string) [2]string {
	f, err := os.Open(filepath.Join(root, "Start.exe"))
	for _, file := range []string{"start_CHS.exe", "start_GPT.exe"} {
		if !os.IsNotExist(err) {
			break
		}
		f, err = os.Open(filepath.Join(root, file))
	}
	if err != nil {
		return [2]string{}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return [2]string{}
	}
	data := make([]byte, min(info.Size(), 64<<10))
	if _, err := f.ReadAt(data, info.Size()-int64(len(data))); err != nil {
		return [2]string{}
	}
	sig := []byte{0xbd, 0x04, 0xef, 0xfe, 0, 0, 1, 0}
	offset := bytes.LastIndex(data, sig)
	if offset < 38 || len(data)-offset < 52 || !bytes.Equal(data[offset-38:offset-34], []byte{52, 0, 0, 0}) {
		return [2]string{}
	}
	version := func(p []byte) string {
		high, low := binary.LittleEndian.Uint32(p), binary.LittleEndian.Uint32(p[4:])
		return fmt.Sprintf("%d.%d.%d.%d", high>>16, high&65535, low>>16, low&65535)
	}
	return [2]string{version(data[offset+16:]), version(data[offset+8:])}
}

func (s *Session) drawCamoVersion() {
	if s.desktopDialogs() {
		d := s.dialogOffset()
		s.desktopPanel(407+d.X, 257+d.Y, 870+d.X, 478+d.Y)
		s.vrmText("Version  "+s.camoVersions[0], 448+d.X, 324+d.Y, 21, desktopInk)
		s.vrmText("Engine   "+s.camoVersions[1], 448+d.X, 363+d.Y, 21, desktopInk)
		return
	}
	s.vrmAt("dialog_ベース01.alp", 415, 267)
	s.vrmAt("dialog_version.bmp", 443, 301)
	for row, version := range s.camoVersions {
		for i, c := range version {
			label := string(c)
			if c == '.' {
				label = "dot"
			}
			s.vrmAt("dialog_"+label+"小.alp", 738+i*9, 348+row*16)
		}
	}
}
