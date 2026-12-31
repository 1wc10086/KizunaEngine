package session

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

type musicTrack struct {
	fileID int32
	label  string
}

func musicCatalog(files []string) []musicTrack {
	var out []musicTrack
	seen := make(map[string]bool)
	for i, name := range files {
		archive, entry, ok := strings.Cut(name, ":")
		ext := path.Ext(entry)
		if !ok || (!strings.EqualFold(archive, "bgm") && !strings.EqualFold(archive, "bgm.arc")) ||
			!strings.EqualFold(ext, ".ogg") || seen[galleryKey(name)] {
			continue
		}
		seen[galleryKey(name)] = true
		label := path.Base(strings.ReplaceAll(entry, "\\", "/"))
		out = append(out, musicTrack{int32(i), strings.TrimSuffix(label, ext)})
	}
	return out
}

func (s *Session) musicButtons() []menuButton {
	first := s.menuPage * menuPageSize
	last := min(len(s.musicTracks), first+menuPageSize)
	out := make([]menuButton, 0, last-first+4)
	for index := first; index < last; index++ {
		track := s.musicTracks[index]
		label := track.label
		if track.fileID == s.bgmTrack {
			label = "♪  " + label
		}
		out = append(out, menuButton{"track:" + strconv.Itoa(index), label, true})
	}
	return append(out,
		menuButton{"previous", "前へ", s.menuPage > 0},
		menuButton{"next", "次へ", last < len(s.musicTracks)},
		menuButton{"music-stop", "停止", s.bgmTrack >= 0},
		menuButton{"back", "戻る", true},
	)
}

func (s *Session) stopMusic() {
	if s.bgmTrack >= 0 {
		s.bgmTrack = -1
		s.audioEvents = append(s.audioEvents, core.AudioEvent{Kind: audioStopBGM})
	}
	s.invalidate()
}

// The original music dialog registers BGM01 through BGM18 in this order.
// Some of these songs are absent from the script table but present in
// bgm.arc. Give gallery-only files audio IDs after the script's ID range.
func originalMusicCatalog(files []string) ([]string, []musicTrack) {
	ids := make(map[string]int32)
	for _, track := range musicCatalog(files) {
		ids[strings.ToUpper(track.label)] = track.fileID
	}
	audioFiles := append([]string(nil), files...)
	tracks := make([]musicTrack, 0, 18)
	for number := 1; number <= 18; number++ {
		label := fmt.Sprintf("BGM%02d", number)
		index, ok := ids[label]
		if !ok {
			index = int32(len(audioFiles))
			audioFiles = append(audioFiles, "bgm:"+label+".ogg")
		}
		tracks = append(tracks, musicTrack{fileID: index, label: label})
	}
	return audioFiles, tracks
}

func originalAudioID(files []string, name string) ([]string, int32) {
	key := audioResourceKey(name)
	for index, existing := range files {
		if audioResourceKey(existing) == key {
			return files, int32(index)
		}
	}
	return append(files, name), int32(len(files))
}

func audioResourceKey(name string) string {
	archive, inner, ok := strings.Cut(name, ":")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(archive, ".arc") + ":" + strings.TrimLeft(strings.ReplaceAll(inner, "\\", "/"), "/"))
}

func (s *Session) playVRMMusic(id int32) {
	event := s.audio.bgmEvent(id)
	s.bgmTrack = -1
	if event.Kind == audioBGM {
		s.bgmTrack = id
	}
	s.audioEvents = append(s.audioEvents, event)
	s.invalidate()
}

// Prestar 的音轨表包含剧本没有直接引用的 OP、ED 和两首 BGM。
// 依照原作的按钮表逐项关联，追加鉴赏专用 ID 时保留剧本文件编号。
func prestarMusicCatalog(files []string) ([]string, []musicTrack) {
	names := [...]string{
		"OP_シャムロック", "日常A", "日常B", "日常C", "陽菜のテーマ", "亜璃亜のテーマ",
		"細女のテーマ", "霧羽のテーマ", "マナナのテーマ", "亜璃亜ピアノ曲01",
		"亜璃亜ピアノ曲02", "穏やか", "シリアス", "哀愁", "戦闘", "メインテーマ",
		"緊迫", "感動", "ラジオのテーマ", "Hシーン1", "Hシーン2", "ED",
	}
	audioFiles := append([]string(nil), files...)
	tracks := make([]musicTrack, len(names))
	for i, name := range names {
		stem := fmt.Sprintf("BGM%02d", i)
		switch i {
		case 0:
			stem = "OP_Shamrock_short"
		case len(names)-1:
			stem = "Presta_ED_short2"
		}
		audioFiles, tracks[i].fileID = originalAudioID(audioFiles, "bgm:"+stem+".ogg")
		tracks[i].label = name
	}
	return audioFiles, tracks
}
