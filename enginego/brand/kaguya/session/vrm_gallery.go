package session

import (
	"fmt"
	"image"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

const (
	galleryThumbsPerPage = 9
	vrmVariantsPerPage = 22
)

var galleryCharacters = [...]string{"心菜", "雪愛", "ブリュエット", "夏代子", "その他"}

type vrmGalleryEntry struct {
	index     int
	thumbnail string
}

type vrmGalleryCatalog struct {
	cg, scenes [][]vrmGalleryEntry
}

// RegistCg and RegistScene store the display order and character tabs.
// The archive filename's prefix belongs to the storage layout and does
// not identify the character or the scene associated with a thumbnail.
func buildVRMGallery(params *format.Params) vrmGalleryCatalog {
	return buildGalleryFor(params, galleryCharacters[:])
}

// The gallery is independent of the status panel. Extra cast members
// in the registration table must not be truncated to its five slots.
func (s *Session) galleryTabs() []string {
	if len(s.shortAlbum.tabs)!=0 { return s.shortAlbum.tabs }
	if s.prestar {
		return []string{"陽菜","亜璃亜","鈿女","霧羽","その他"}
	}
	switch s.edition {
	case campusPicker:
		return []string{"佳純","汐梨","百香","依里子","紅伽","その他"}
	case lovePicker:
		return []string{"紅音","鈴鹿","セイラ","舞凍","アヴリル","桔梗","その他"}
	case mamaPicker:
		return []string{"舞凍","夜叉","サリー","茜","ミーメ","その他"}
	case anePicker:
		return []string{"藍衣","青葉","時雨","詩子","その他"}
	}
	cast := s.galleryCast()
	return cast[:]
}

func buildGalleryFor(params *format.Params, cast []string) vrmGalleryCatalog {
	catalog := vrmGalleryCatalog{cg: make([][]vrmGalleryEntry, len(cast)), scenes: make([][]vrmGalleryEntry, len(cast))}
	cgIndices := make(map[string]int, len(params.CgGroups))
	sceneIndices := make(map[string]int, len(params.SceneEntries))
	for i, group := range params.CgGroups {
		cgIndices[group.Name] = i
	}
	for i, scene := range params.SceneEntries {
		sceneIndices[scene.Name] = i
	}
	for character, name := range cast {
		// Prestar uses different spellings in the tab artwork and registry.
		if len(cast) == 5 && cast[0] == "陽菜" {
			name = []string{"ハルナ","亜璃亜","細女","霧羽","その他"}[character]
		}
		for _, group := range params.RegistCg {
			if group.Name != name {
				continue
			}
			for _, item := range group.Items {
				if index, ok := cgIndices[item.Name]; ok {
					catalog.cg[character] = append(catalog.cg[character], vrmGalleryEntry{index, item.Name})
				}
			}
		}
		for _, group := range params.RegistScene {
			if group.Name != name && !(cast[0] == "陽菜" && name == "その他" && group.Name == "マナナ") {
				continue
			}
			for _, item := range group.Items {
				for _, file := range item.Files {
					if index, ok := sceneIndices[file]; ok {
						catalog.scenes[character] = append(catalog.scenes[character], vrmGalleryEntry{index, item.Name})
					}
				}
			}
		}
	}
	return catalog
}

func (s *Session) originalCharacterAvailable(character int) bool {
	for _, scene := range s.vrmCatalog.scenes[character] {
		if s.SceneUnlocked(scene.index) {
			return true
		}
	}
	return false
}

func (s *Session) galleryEntries() []vrmGalleryEntry {
	if s.screen == menuCG {
		return s.vrmCatalog.cg[s.vrmCharacter]
	}
	return s.vrmCatalog.scenes[s.vrmCharacter]
}

func (s *Session) originalGalleryButtons() []vrmButton {
	if len(s.shortAlbum.tabs)!=0 { return s.shortAlbumButtons() }
	if s.screen == menuViewer {
		if s.smallLINK() {
			return s.cgmViewerButtons()
		}
		if s.vrmGalleryHidden {
			return []vrmButton{{key: "gallery-show", enabled: true, rect: image.Rect(0, 0, 1280, 720)}}
		}
		buttons := []vrmButton{
			vrmStates("previous", "前の差分", "CG鑑賞中画面_差分戻り", "オン", "ターゲット", "クリック", "", true),
			vrmStates("next", "次の差分", "CG鑑賞中画面_差分送り", "オン", "ターゲット", "クリック", "", true),
			vrmStates("variants", "差分一覧", "CG鑑賞中画面_差分枠表示", "オン", "ターゲット", "クリック", "", true),
			vrmStates("gallery-hide", "非表示", "CG鑑賞中画面_非表示", "オン", "ターゲット", "クリック", "", true),
			vrmStates("back", "戻る", "CG鑑賞中画面_戻る", "オン", "ターゲット", "クリック", "", true),
		}
		if s.vrmVariants {
			group := s.params.CgGroups[s.galleryItem]
			first := s.vrmVariantPage * vrmVariantsPerPage
			for i := first; i < min(first+vrmVariantsPerPage, len(group.Items)); i++ {
				relative := i - first
				x, y := 1023+relative%2*113, 123+relative/2*40
				button := vrmStates(fmt.Sprintf("variant:%d", i), fmt.Sprint(i+1), "CG鑑賞中画面_差分数値ボタン",
					"オン", "ターゲット", "クリック", "", s.progress.Refs[group.Items[i]])
				button.rect, button.drawAt = image.Rect(x, y, x+97, y+35), true
				buttons = append(buttons, button)
			}
			if first > 0 {
				buttons = append(buttons, vrmStates("variant-page:-1", "前へ", "CG鑑賞中画面_ページ戻り",
					"オン", "ターゲット", "クリック", "", true))
			}
			if first+vrmVariantsPerPage < len(group.Items) {
				buttons = append(buttons, vrmStates("variant-page:1", "次へ", "CG鑑賞中画面_ページ送り",
					"オン", "ターゲット", "クリック", "", true))
			}
		}
		return buttons
	}
	var buttons []vrmButton
	if s.screen == menuMusic {
		rows := [...]int{139, 194, 249, 305, 361, 416, 472, 528, 583}
		for index, track := range s.musicTracks {
			if s.earlyTitle {
				stem := fmt.Sprintf("音楽鑑賞%d", index+1)
				if s.prestar {
					stem = "音楽鑑賞画面"+track.label
				}
				v := vrmStates(fmt.Sprintf("track:%d", index), track.label, stem, "ターゲット", "ターゲット", "クリック", "", true)
				v.backdrop = true
				if s.bgmTrack == track.fileID {
					v.base, v.backdrop = stem+"プレイ.alp", false
					if s.prestar {
						v.target = stem+"ターゲット2.alp"
					}
				}
				buttons = append(buttons,v)
				continue
			}
			row := index / 2
			x, y := 162+index%2*523-row*14, rows[row]
			item := vrmButton{
				key: fmt.Sprintf("track:%d", index), label: track.label, enabled: true,
				rect: image.Rect(x, y, x+490, y+53), drawAt: true, base: "音楽鑑賞画面_枠.alp",
				target: "音楽鑑賞画面_選択範囲.alp", click: "音楽鑑賞画面_選択範囲.alp",
			}
			if s.bgmTrack == track.fileID {
				item.base = "音楽鑑賞画面_選択範囲.alp"
			}
			buttons = append(buttons, item)
			suffix, label := "オフ", "再生"
			if s.bgmTrack == track.fileID {
				suffix, label = "オン", "停止"
			}
			button := vrmStates(item.key, track.label+" "+label, "音楽鑑賞画面_"+suffix,
				"", "ターゲット", "クリック", "", true)
			button.base = "音楽鑑賞画面_"+suffix+".alp"
			// This sprite's anchor is relative to its 490×53 card.
			button.rect = image.Rect(x+395, y+9, x+463, y+42)
			button.drawAt = true
			buttons = append(buttons, button)
		}
	} else {
		entries := s.galleryEntries()
		first := min(s.menuPage*galleryThumbsPerPage, len(entries))
		for index, original := range entries[first:min(first+galleryThumbsPerPage, len(entries))] {
			box := galleryThumbRect(index)
			if s.earlyTitle && s.params.Width == 1024 {
				x, y := 64+index%3*206, 110+index/3*116
				box = image.Rect(x,y,x+156,y+92)
			}
			button := vrmButton{key: fmt.Sprintf("item:%d", original.index), rect: box, preview: original.thumbnail,
				drawAt: true, base: "鑑賞画面サムネイルオフ.alp",
				target: "鑑賞画面サムネターゲット.alp", click: "鑑賞画面サムネクリック.alp"}
			if s.screen == menuCG {
				group := s.params.CgGroups[original.index]
				for _, ref := range group.Items {
					button.enabled = button.enabled || s.progress.Refs[ref]
				}
				button.label = group.Name
			} else {
				button.enabled = s.SceneUnlocked(original.index)
				button.label = s.params.SceneEntries[original.index].Name
			}
			buttons = append(buttons, button)
		}
		cast := s.galleryTabs()
		characterSprites := append([]string(nil), cast...)
		for i, name := range cast {
			if name == "" || name == "その他" {
				continue
			}
			characterSprites[i] = fmt.Sprintf("%d（%s）", i+1, name)
		}
		if !s.prestar && s.edition == noPicker && !s.originalCharacterAvailable(3) {
			characterSprites[3] = "4（夏代子　未開放）"
		}
		for i, name := range characterSprites {
			if name == "" {
				continue
			}
			if s.earlyTitle && s.params.Width == 1024 {
				stem := fmt.Sprintf("鑑賞キャラ選択_%d",i+1)
				if cast[0] == "陽菜" {
					stem = "シーン鑑賞画面キャラ選択"+cast[i]
				}
				switch s.edition {
				case sistersCardPicker:
					stem = "鑑賞画面キャラ選択_"+cast[i]
				case clockworkPicker, petCardPicker, spiritPicker:
					stem = "鑑賞キャラ選択_"+cast[i]
				}
				v := vrmStates(fmt.Sprintf("character:%d",i),cast[i],stem,"ターゲット","ターゲット","クリック","",true)
				v.backdrop = true
				if s.edition == lovePicker {
					x := 265+i*84
					v.rect, v.drawAt, v.backdrop = image.Rect(x,507,x+82,589), true, false
					v.base = stem+"オフ.alp"
					if s.vrmCharacter == i {
						v.base = stem+"オン.alp"
					}
				}
				buttons = append(buttons,v)
				continue
			}
			button := vrmStates(fmt.Sprintf("character:%d", i), cast[i], "鑑賞キャラ選択_"+name,
				"オフ", "ターゲット", "クリック", "", true)
			if i == s.vrmCharacter {
				button.base = "鑑賞キャラ選択_" + name + "オン.alp"
			}
			button.drawAt = true
			button.rect = image.Rect(291+i*96, 590, 381+i*96, 680)
			buttons = append(buttons, button)
		}
		pageStem := "鑑賞画面ページ"
		if s.prestar {
			pageStem = "シーン鑑賞画面1ページ"
		}
		buttons = append(buttons,
			vrmStates("previous", "前へ", pageStem+"戻る", "オン", "ターゲット", "クリック", "", s.menuPage > 0),
			vrmStates("next", "次へ", pageStem+"進む", "オン", "ターゲット", "クリック", "", first+galleryThumbsPerPage < len(entries)),
		)
	}
	tab := 0
	for _, entry := range []struct {
		key, name string
		screen    menuScreen
	}{
		{"cg", "CG", menuCG}, {"scenes", "シーン", menuScenes}, {"music", "音楽", menuMusic}, {"back", "タイトル", menuTitle},
	} {
		if s.screen == entry.screen {
			continue
		}
		if s.earlyTitle && s.params.Width == 1024 {
			screen := map[menuScreen]string{menuCG:"CG",menuScenes:"シーン",menuMusic:"音楽"}[s.screen]
			name := map[string]string{"cg":"CG鑑賞","scenes":"シーン再生","music":"音楽鑑賞","back":"タイトルヘ"}[entry.key]
			v := vrmStates(entry.key,entry.name,screen+"鑑賞画面"+name,"ターゲット","ターゲット","クリック","",true)
			v.backdrop = true
			buttons = append(buttons,v)
			continue
		}
		button := vrmStates(entry.key, entry.name, "鑑賞画面切替"+entry.name, "オン", "ターゲット", "クリック", "", true)
		button.drawAt = true
		button.rect = image.Rect(1061, 566+tab*55, 1280, 605+tab*55)
		buttons = append(buttons, button)
		tab++
	}
	return buttons
}

func galleryThumbRect(index int) image.Rectangle {
	// The CG and scene menus share the same original 3×3 plate positions.
	x, y := 112+index%3*237, 157+index/3*142
	return image.Rect(x, y, x+196, y+112)
}

func (s *Session) drawOriginalGallery(now time.Time) {
	if len(s.shortAlbum.tabs)!=0 { s.drawShortAlbum(now); return }
	switch s.screen {
	case menuViewer:
		if s.smallLINK() {
			s.drawCGMViewer(now)
			return
		}
		group := s.params.CgGroups[s.galleryItem]
		if s.galleryPart >= 0 && s.galleryPart < len(group.Variants) {
			s.drawGalleryAt(s.frame, group.Variants[s.galleryPart], now)
		}
		if !s.vrmGalleryHidden {
			s.vrmSprite("CG鑑賞中画面_オフ.alp")
			s.vrmText(fmt.Sprintf("%d / %d", s.galleryPart+1, len(group.Items)), 903, 692, 20, 0xfff5edf5)
			if s.vrmVariants {
				s.vrmSprite("CG鑑賞中画面_差分ページ枠.alp")
			}
		}
	case menuMusic:
		if s.earlyTitle {
			s.vrmSprite("音楽鑑賞画面.bmp")
		} else {
			s.vrmSprite("音楽鑑賞画面_ベース.bmp")
		}
	default:
		prefix := "CG鑑賞画面_"
		if s.screen == menuScenes {
			prefix = "シーン鑑賞画面_"
		}
		character := s.galleryTabs()[s.vrmCharacter]
		if !s.prestar && s.edition == noPicker && s.vrmCharacter == 3 && !s.originalCharacterAvailable(3) {
			character += "未開放"
		}
		s.vrmSprite(prefix + character + ".bmp")
		pageStem := "鑑賞画面"
		if s.prestar {
			pageStem = "シーン鑑賞画面"
		}
		s.vrmSprite(fmt.Sprintf("%s%dページ.alp", pageStem, min(3, s.menuPage+1)))
		s.drawVRMCollection()
	}
}

// The percent sign is part of the backdrop. Use the original digits on the
// left of it and count individual registered variants in the CG view.
func (s *Session) drawVRMCollection() {
	unlocked, total := 0, 0
	if s.screen == menuCG {
		for _, entries := range s.vrmCatalog.cg {
			for _, entry := range entries {
				for _, ref := range s.params.CgGroups[entry.index].Items {
					total++
					if s.progress.Refs[ref] {
						unlocked++
					}
				}
			}
		}
	} else {
		for _, entries := range s.vrmCatalog.scenes {
			for _, entry := range entries {
				total++
				if s.SceneUnlocked(entry.index) {
					unlocked++
				}
			}
		}
	}
	digits := fmt.Sprint(unlocked * 100 / max(1, total))
	for i, digit := range digits {
		// 1024 版只抬高了回收率栏，百分号与 1280 版仍在同一横坐标。
		place := len(digits) - 1 - i
		x, y := 216-18*place, 690
		if s.earlyTitle {
			x = [...]int{216, 198, 187}[place]
			if s.params.Width == 1024 {
				x, y = 216-19*place, 567
			}
		}
		s.vrmAt(fmt.Sprintf("鑑賞画面回収率数値%c.alp", digit), x, y)
	}
}

func (s *Session) drawOriginalGalleryOverlay(button vrmButton) {
	if button.preview != "" && button.enabled {
		s.vrmAt(button.preview+".bmp", button.rect.Min.X+2, button.rect.Min.Y+2)
	}
	if strings.HasPrefix(button.key, "variant:") {
		if s.smallLINK() {
			s.drawCamoGalleryOverlay(button)
			return
		}
		suffix := ""
		if !button.enabled {
			suffix = "オフ"
		}
		for i, digit := range button.label {
			s.vrmAt(fmt.Sprintf("CG鑑賞中画面_差分数値%c%s.alp", digit, suffix), button.rect.Min.X+22+i*25, button.rect.Min.Y+5)
		}
	}
}

func (s *Session) vrmText(text string, x, y, size int, color uint32) {
	if text != "" {
		s.textRuns = append(s.textRuns, core.TextRun{
			Text: text, X: int32(x), Y: int32(y), Size: int32(size), Color: color,
		})
	}
}

// Replay has its own VM and sound channels. Drop both on exit but retain
// the gallery selection, even when the script ended without a stop tap.
// 早期 LINK 的回放列表按资源页签组织，不一定有角色地图。
// 自然结束和手动中止都应回到启动回放的角色及页码。
func (s *Session) finishReplay() {
	if s.hasOriginalUI() || s.camoUI && (s.mapStyle != nil || len(s.archiveTabs) != 0) {
		s.returnToScenes()
		return
	}
	s.showTitle()
}

func (s *Session) returnToScenes() {
	s.resetRun()
	s.setMenu(menuScenes)
	s.menuPage = s.vrmGalleryPage
	if s.camoUI {
		s.camoPlayTrack(2)
	} else {
		s.vrmTitleMusicPending = true
	}
}
