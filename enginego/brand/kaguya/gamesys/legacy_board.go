package gamesys

import (
	"path"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// Pre-AF editions do not all carry a product string. Identify the script
// dialect by its installed scenario set, independently of the folder name.
func legacyEdition(a *format.GameSysArchive) string {
	for _, e := range []struct{ script, edition string }{
		{"ep11h_ep", "old-maid"}, {"01舞個人ｂ日常シーン01", "old-mini"},
		{"st0000_op01", "old-kiriya"}, {"day01", "old-splash"},
		{"ev00_01_op", "old-train"}, {"01_op01_01", "old-osakon"},
		{"ep03h", "old-eren"}, {"nao01_09", "old-koki"},
		{"プロット01＿1op1", "old-super"}, {"aya_ex01", "old-quartet"},
		{"■00_プロローグ", "old-ward"},
	} {
		if a.Has(e.script + ".scr") {
			return e.edition
		}
	}
	return ""
}

func isLegacyBoard(product string) bool { return strings.HasPrefix(product, "old-") }

// Keep aliases local to the parts archive. In particular, resolving a
// basename in a flat archive must not redirect a scenario or voice file.
var legacyParts = map[string][]string{
	"adv/avg_namebg.ap3": {"adv/adv_namebg.ap3", "adv/avg_name.ap3", "avg_name.ap3"},
	"title/title_bg_01.ap3": {"title_bg.ap3", "title/title_back.ap3"},
	"title/title_load.ap3": {"title/title_continue.ap3"},
	"title/title_visual.ap3": {"title_cg.ap3", "title/title_gallery.ap3"},
	"title/title_scene.ap3": {"title_event.ap3", "title/title_event.ap3"},
	"title/title_sound.ap3": {"title/title_music.ap3"},
	"adv/avg_mes_window.ap3": {"adv/avg_window.ap3", "avg_message_window.ap3", "adv/message_window.ap3"},
	"adv/avg_mes_go.ap3": {"avg_message_go.ap3", "adv/message_go.ap3", "adv/avg_msg_go.ap3"},
	"adv/avg_button_close.ap3": {"adv/avg_close.ap3", "avg_close.ap3", "adv/close.ap3"},
	"adv/sys_button.ap3": {"system/sys_call.ap3", "adv/main_system.ap3", "sys/main_system.ap3", "avg_button_system.ap3"},
}

func (s *Session) artName(name string) string {
	a := s.archives["parts"]
	if a.Has(name) {
		return name
	}
	for _, alternate := range legacyParts[name] {
		if a.Has(alternate) {
			return alternate
		}
	}
	if a.Has("title_bg.ap3") && a.Has(path.Base(name)) {
		return path.Base(name)
	}
	if a.Has("adv/message_window.ap3") {
		short := strings.Replace(name, "adv/avg_", "adv/", 1)
		short = strings.Replace(short, "system/", "sys/", 1)
		if a.Has(short) {
			return short
		}
	}
	return name
}
