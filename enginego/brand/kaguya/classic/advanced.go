package classic

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
)

type playback struct {
	hideDuringVoice bool
	effectOptions
	muteSkipVoice, muteSkipSE, stopAnimation, noShadow bool
	unreadColor, readColor                             uint32
	choiceInside                                       bool
	textRate                                           int
	readOnly, stopAtChoice, keepVoice                  bool
	speed, transparency, font, difficulty              int
	muted                                              map[string]bool
	oldVoice                                           []bool
	castDB                                             []int
}
type position struct {
	file string
	pc   int
}

func (s *Session) speakerNames() []string {
	if len(s.voices.labels) != 0 {
		return s.voices.labels
	}
	var labels []string
	seen := make(map[string]bool)
	for _, v := range s.speakers {
		if v != "" && !seen[v] {
			labels = append(labels, v)
			seen[v] = true
		}
	}
	return labels
}
func (s *Session) advancedItems(add func(string, string, int, int, int, int)) {
	p := &s.panel.options
	toggle := func(k, label string, on bool, x, y int) {
		if on {
			label += "  ON"
		} else {
			label += "  OFF"
		}
		add(k, label, x, y, 420, 95)
	}
	// 早期版本没有透明度或缩放字段，明确标记仅本次有效的宿主调整。
	caption := func(label string, native bool) string {
		if !native && s.env != "" {
			return label + " ※"
		}
		return label
	}
	l := s.nativeOptions
	toggle("unread", caption("未読スキップ", l.flags != 0 || l.unread != 0), !p.readOnly, 60, 64)
	toggle("choiceStop", caption("選択肢で停止", l.flags != 0 || l.continuation != 0), p.stopAtChoice, 520, 64)
	toggle("holdVoice", caption("音声継続", l.flags != 0 || l.voice != 0), p.keepVoice, 60, 187)
	if len(s.speakers) > 0 || len(s.voices.labels) > 0 {
		add("speakers", caption("キャラクター音声", s.voices.adv.offset != 0 || l.count > 0 && l.count == len(s.voices.labels)), 520, 187, 420, 95)
	}
	row := func(key, label string, j int) {
		y := 315 + 123*j
		add(key+"-", "−", 60, y, 120, 95)
		add("display"+key, label, 205, y, 590, 95)
		add(key+"+", "＋", 820, y, 120, 95)
	}
	row("auto", caption(fmt.Sprintf("オート速度   %d", p.speed), l.wait != 0), 0)
	row("shade", caption(fmt.Sprintf("ウィンドウ濃度   %d%%", 100-p.transparency), s.displayFile != ""), 1)
	row("font", caption(fmt.Sprintf("文字サイズ   %d%%", p.font), s.displayFile != ""), 2)
	if s.vfs != nil && (s.vfs.HasEntry("scr.arc", "診察イベント.scr") || s.vfs.HasEntry("scr.arc", "map_jump.scr")) {
		row("level", fmt.Sprintf("ゲーム難易度   %d / 3", p.difficulty+1), 3)
	}
	label := "適用（今回のみ）"
	if s.env != "" {
		label = "適用（※は今回のみ）"
	}
	add("apply", label, 60, 862, 390, 85)
	add("reset", "初期設定", 475, 862, 245, 85)
}
func defaults() playback {
	return playback{
		effectOptions: effectOptions{fade: true, wipe: true, loopSE: true, smooth: true, showChoice: true, freeScrollRate: 2},
		unreadColor:   defaultUnreadColor,
		readColor:     defaultReadColor,
		choiceInside:  true,
		speed:         50,
		font:          100,
		difficulty:    1,
		muted:         map[string]bool{},
	}
}
func (s *Session) changePlayback(key string) {
	p := &s.panel.options
	delta := 1
	if strings.HasSuffix(key, "-") {
		delta = -1
	}
	switch key {
	case "auto+", "auto-":
		step := 5
		if s.nativeOptions.wait > 0 {
			step = 25
		}
		p.speed = min(100, max(0, p.speed+delta*step))
	case "shade+", "shade-":
		p.transparency = min(100, max(0, p.transparency-delta*10))
	case "font+", "font-":
		p.font = min(140, max(70, p.font+delta*10))
	case "level+", "level-":
		p.difficulty = min(2, max(0, p.difficulty+delta))
	case "unread":
		p.readOnly = !p.readOnly
	case "choiceStop":
		p.stopAtChoice = !p.stopAtChoice
	case "hideVoice":
		p.hideDuringVoice = !p.hideDuringVoice
	case "skipVoice":
		p.muteSkipVoice = !p.muteSkipVoice
	case "skipSE":
		p.muteSkipSE = !p.muteSkipSE
	case "stopAnimation":
		p.stopAnimation = !p.stopAnimation
	case "shadow":
		p.noShadow = !p.noShadow
	case "holdVoice":
		p.keepVoice = !p.keepVoice
	case "reset":
		*p = defaults()
	case "speakers":
		s.panel.page = "speakers"
		s.panel.offset = 0
		s.panel.labels = s.speakerNames()
	default:
		if strings.HasPrefix(key, "speaker:") {
			j, err := strconv.Atoi(key[8:])
			if err == nil && j >= 0 && j < len(s.panel.labels) {
				name := s.panel.labels[j]
				p.muted[name] = !p.muted[name]
			}
		}
	}
}
func (s *Session) draftPlayback() playback {
	draft := s.playback
	draft.muted = maps.Clone(draft.muted)
	if draft.muted == nil {
		draft.muted = map[string]bool{}
	}
	draft.oldVoice = append([]bool(nil), draft.oldVoice...)
	draft.castDB = append([]int(nil), draft.castDB...)
	return draft
}
func (s *Session) speak(speaker, clip string) {
	s.voiceName = s.voiceKey(speaker, clip)
	s.clip = clip
	if s.muted[s.voiceName] {
		s.queue(4, "")
		return
	}
	s.queue(2, clip)
}

// 回看重播只投递声音，不把历史语音变成当前台词的重播目标。
func (s *Session) repeatVoice(speaker, clip string) {
	if clip == "" || s.muted[s.voiceKey(speaker, clip)] {
		return
	}
	current := s.clip
	s.queue(2, clip)
	s.clip = current
}
