// 对应 music_cdrom.c、cdrom.bgm.c 与 cdrom.mp3.c。早期作品使用播放列表，
// 新版作品通过相同的 CD 命令选择 ALD 内的音轨。
package engine

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

func loadCDPlaylist(dir string) map[int]string {
	path := fcSearch("playlist.txt", dir)
	skipHeader := path != ""
	if !skipHeader {
		path = fcSearch("_inmm.ini", dir)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if skipHeader {
		scanner.Scan()
	}
	tracks := make(map[int]string)
	for track := 2; track < 256 && scanner.Scan(); track++ {
		name := strings.ReplaceAll(scanner.Text(), "\\", "/")
		if name == "" {
			continue
		}
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, filepath.FromSlash(name))
		}
		tracks[track] = name
	}
	return tracks
}

func (e *Engine) cmdSCDStop() {
	if e.Music != nil && e.cdTrack > 0 {
		no := e.cdTrack
		if !e.cdUsesArchive {
			no = -1
		}
		e.Music.BGMStop(no, 0)
	}
	e.cdTrack = 0
}

func (e *Engine) cmdSCDStart(track, loop int) {
	if !e.cmdSCDIsAvailable() || track == e.cdTrack {
		return
	}
	e.cmdSCDStop()
	e.cdTrack = track
	if e.cdUsesArchive {
		e.Music.BGMPlay(track, 0, 100, loop)
	} else if path := e.cdPlaylist[track]; path != "" {
		e.Music.BGMPlayFile(path, loop)
	}
}

func (e *Engine) cmdSCDGetPosition(t, m, s, f *int) bool {
	if e.Music == nil || e.cdTrack == 0 {
		return false
	}
	no := e.cdTrack
	if !e.cdUsesArchive {
		no = -1
	}
	pos := e.Music.BGMPosition(no)
	if pos == 0 {
		return false
	}
	*t, *m, *s, *f = e.cdTrack, pos/6000, (pos/100)%60, (pos%100)*75/100
	return true
}

func (e *Engine) cmdSCDIsAvailable() bool {
	return e.Music != nil && (e.cdUsesArchive || e.cdPlaylist != nil)
}
