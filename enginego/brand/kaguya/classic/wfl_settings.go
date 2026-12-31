package classic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

// WFL 的 102、103 页共用控件编号。先区分页号，避免将角色开关
// 当作自动播放等待，或把角色列表中的编号误用于 LINK 的选项。
func (s *Session) wflEffectKey(page, id int) string {
	if s.roomEdition() == "" { return "" }
	switch page {
	case 102:
		switch id {
		case 1005: return "fade"
		case 1006: return "wipe"
		case 32771: return "loopSE"
		case 1025: return "effectSkip"
		}
	case 103:
		switch id {
		case 1013: return "blockMovie"
		case 1008: return "waitVoice"
		case 1001: return "repeatVoice"
		case 1002, 32772: return "mapSkip"
		}
	}
	return ""
}

// 未核实 ENV 偏移的选项按发行版隔离在播放器私有目录。已有原版
// 字段始终由 ENV 载入，避免覆盖玩家在原程序中修改的音量等设置。
type wflPreferences struct {
	Version int
	Fade, Wipe, Loop, Wait, Repeat, MapSkip, EffectSkip, BlockMovie bool
	ReadOnly, StopAtChoice, KeepVoice bool
	Rate, Speed int
	Disabled [3]bool
	DB [3]int
	Muted map[string]bool
}

func (s *Session) wflPreferencesPath() string {
	if s.displayFile == "" { return "" }
	id := s.roomEdition()
	if id == "" { return "" }
	return filepath.Join(filepath.Dir(s.displayFile), "kaguya-wfl-"+id+".json")
}

func (s *Session) loadWFLPreferences() {
	path := s.wflPreferencesPath()
	if path == "" { return }
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 16384 { return }
	b, err := os.ReadFile(path)
	var v wflPreferences
	if err != nil || json.Unmarshal(b,&v) != nil || v.Version != 1 { return }
	s.fade, s.wipe, s.loopSE = v.Fade, v.Wipe, v.Loop
	s.blockMovie = v.BlockMovie
	s.waitVoice, s.effectOptions.repeatVoice, s.continueMap = v.Wait, v.Repeat, v.MapSkip
	s.blockEffectSkip = !v.EffectSkip
	if s.nativeOptions.voice == 0 { s.keepVoice = v.KeepVoice }
	if s.nativeOptions == (optionLayout{}) {
		s.readOnly, s.stopAtChoice = v.ReadOnly, v.StopAtChoice
		s.textRate, s.speed = max(0,min(4,v.Rate)), max(0,min(100,v.Speed))
		s.disabled = v.Disabled
		for j, db := range v.DB { s.db[j] = max(-10000,min(0,db)) }
	}
	if s.muted == nil { s.muted = make(map[string]bool) }
	for label, muted := range v.Muted {
		if strings.TrimSpace(label) != "" { s.muted[label] = muted }
	}
}

func (s *Session) storeWFLPreferences(m mixer, p playback) error {
	path := s.wflPreferencesPath()
	if path == "" { return nil }
	b, err := json.Marshal(wflPreferences{
		Version: 1, Fade: p.fade, Wipe: p.wipe, Loop: p.loopSE,
		Wait: p.waitVoice, Repeat: p.repeatVoice, MapSkip: p.continueMap, BlockMovie: p.blockMovie,
		EffectSkip: !p.blockEffectSkip, ReadOnly: p.readOnly, StopAtChoice: p.stopAtChoice,
		KeepVoice: p.keepVoice, Rate: p.textRate, Speed: p.speed,
		Disabled: m.disabled, DB: m.db, Muted: p.muted,
	})
	if err != nil { return err }
	return core.AtomicWrite(path,b)
}
