package session

import "image"

type camoPopupRow struct {
	key, label string
	enabled    bool
}

func (s *Session) camoPopupRows(title bool) []camoPopupRow {
	display := camoPopupRow{"menu-display", "表示", true}
	settings := camoPopupRow{"config", "設定", true}
	version := camoPopupRow{"version", "バージョン情報", true}
	file := camoPopupRow{"menu-file", "ファイル", true}
	quit := camoPopupRow{"quit", "終了", true}
	// Start.exe has distinct command tables for the title, options page,
	// normal play and replay. Entries reuse the same VRM button artwork.
	if title {
		gallery := []camoPopupRow{{"cg", "CG鑑賞へ", true}, {"scenes", "シーン再生へ", true}, {"music", "音楽鑑賞へ", true}}
		if s.screen == menuCamoGalleryPopup {
			rows := []camoPopupRow{display, settings, version}
			for i, screen := range [...]menuScreen{menuCG, menuScenes, menuMusic} {
				if screen == s.camoGalleryParent {
					continue
				}
				if screen == menuCG && s.camoGalleryParent == menuViewer {
					rows = append(rows, camoPopupRow{"gallery-list", "CG選択", true})
				} else {
					rows = append(rows, gallery[i])
				}
			}
			return append(rows, camoPopupRow{"title", "タイトルに戻る", true})
		}
		if s.camoTitlePage == menuCamoExtras {
			return append(append([]camoPopupRow{display, settings, version}, gallery...), camoPopupRow{"title", "タイトルに戻る", true})
		}
		return append(append([]camoPopupRow{file, display, settings, version}, gallery...), quit)
	}
	onMap := s.camoSuspended == menuCamoMap
	play := []camoPopupRow{
		display, settings, version,
		{"auto", "オートモード", !onMap}, {"skip", "メッセージスキップ", !onMap},
		{"backlog", "メッセージ履歴", len(s.backlog) > 0},
		{"voice-replay", "音声の再生", len(s.lastVoices) > 0},
		{"dialogue-hide", "ウインドウ消去", !onMap},
	}
	if s.replaying {
		return append(play, camoPopupRow{"replay-end", "シーン再生の中止", true})
	}
	return append(append([]camoPopupRow{file}, play...), camoPopupRow{"title", "タイトルに戻る", true}, quit)
}

func (s *Session) camoPopupSubRows(title bool) []camoPopupRow {
	switch s.camoPopupBranch {
	case "menu-display":
		return []camoPopupRow{
			{"fullscreen", "フルスクリーン表示", !s.camoPopupFullscreen},
			{"windowed", "ウインドウ表示", s.camoPopupFullscreen},
		}
	case "menu-file":
		load := camoPopupRow{"load", "ロード", true}
		quickLoad := camoPopupRow{"quick-load", "クイックロード", s.hasQuickSlots}
		if title {
			return []camoPopupRow{load, quickLoad}
		}
		return []camoPopupRow{
			{"save", "セーブ", true}, load,
			{"quick-save", "クイックセーブ", s.camoSuspended != menuCamoMap}, quickLoad,
		}
	}
	return nil
}

func (s *Session) camoPopupOrigin(title bool) (x, y int) {
	x, y = 1004, camoStoryPopupY
	if title {
		x, y = 983, 165
	}
	// 子菜单向左弹出。主菜单要给最长的一列留出完整高度。
	size := s.desktopSize()
	rows := max(len(s.camoPopupRows(title)), len(s.camoPopupSubRows(title)))
	return min(x, size.X-226-12), min(y, size.Y-58-27*rows-8)
}

func (s *Session) camoPopupButtons(title bool) []vrmButton {
	x, y := s.camoPopupOrigin(title)
	// Dismissing on the backdrop keeps the original list free of a synthetic
	// Back entry. Windowed and fullscreen layouts share the same commands.
	buttons := []vrmButton{{key: "back", enabled: true, rect: image.Rectangle{Max: s.desktopSize()}}}
	// Blank areas in each panel absorb taps without selecting a command.
	buttons = append(buttons, s.camoPopupColumn(s.camoPopupRows(title), x, y)...)
	if sub := s.camoPopupSubRows(title); len(sub) > 0 {
		buttons = append(buttons, s.camoPopupColumn(sub, x-212, y)...)
	}
	return buttons
}

func (s *Session) camoPopupColumn(rows []camoPopupRow, x, y int) []vrmButton {
	buttons := []vrmButton{{key: "popup-panel", enabled: true, rect: image.Rect(x, y, x+226, y+58+27*len(rows))}}
	for i, row := range rows {
		button := camoPopupItem(row.key, row.label, x+25, y+31+i*27)
		button.enabled = row.enabled
		button.locked = "popup_" + row.label + "off.alp"
		buttons = append(buttons, button)
	}
	return buttons
}

func (s *Session) drawCamoPopupPanels(title bool) {
	x, y := s.camoPopupOrigin(title)
	rows := s.camoPopupRows(title)
	s.drawCamoPopup(x, y, len(rows))
	for i, row := range rows {
		if row.key == "menu-file" || row.key == "menu-display" {
			s.vrmAt("popup_矢印.alp", x+184, y+31+i*27)
		}
	}
	if sub := s.camoPopupSubRows(title); len(sub) > 0 {
		s.drawCamoPopup(x-212, y, len(sub))
	}
}
