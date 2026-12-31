package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

const camoThumbsPerPage = 12
const camoVariantsPerPage = 5 * 10

var camoGalleryNames = [...]string{"彩葉", "琉奈", "碧衣", "透子", "その他"}

// CG and scene replay share the same column-major grid in the original executable.
var camoGalleryRows = [...]int{59, 199, 340, 479}

type camoGalleryCard struct {
	thumbnail string
	indices   []int
}

// The 600-line executable uses a different table of pixel coordinates.
// Scaling the 720-line layout also shifts the AP-2 buttons, which already
// contain absolute coordinates for the correct canvas.
func (s *Session) compactCamo() bool {
	return s.params != nil && s.params.Width == 1024
}

func (s *Session) camoCardRect(pos int) image.Rectangle {
	col,row := pos/4,pos%4
	if s.compactCamo() {
		x,y := 425+col*200,59+row*110
		return image.Rect(x,y,x+150,y+88)
	}
	x,y := 552+col*240,camoGalleryRows[row]
	return image.Rect(x,y,x+185,y+108)
}

func (s *Session) buildCamoGallery(vfs *format.VFS) {
	s.loadLegacyAlbum(vfs)
	// Only the backdrop varies between releases. The page numbers and
	// navigation sprites use their own spelling, even within one archive.
	background := func(name, primary, fallback string) string {
		if s.compactCamo() {
			// The page number and locked thumbnails are part of each BMP.
			stems := []string{primary, fallback}
			if primary == "再生モード" {
				stems = append(stems,"シーン再生")
			}
			for _, stem := range stems {
				if vfs.HasEntry("vrm.arc", stem+name+"1.bmp") {
					return stem+name
				}
			}
		}
		file := primary + name + ".bmp"
		if vfs.HasEntry("vrm.arc", file) {
			return file
		}
		return fallback + name + ".bmp"
	}
	cgIndices := make(map[string]int, len(s.params.CgGroups))
	sceneIndices := make(map[string]int, len(s.params.SceneEntries))
	for i, group := range s.params.CgGroups {
		cgIndices[group.Name] = i
	}
	for i, scene := range s.params.SceneEntries {
		sceneIndices[scene.Name] = i
	}
	for char, name := range s.camoGalleryCast() {
		if len(s.archiveTabs) == 1 {
			s.camoGalleryArt[char].cg = "ノーマルボタンＣＧ.bmp"
			s.camoGalleryArt[char].replay = "ノーマルボタン回想.bmp"
			continue
		}
		s.camoGalleryArt[char].cg = background(name, "ＣＧモード", "CGモード")
		s.camoGalleryArt[char].replay = background(name, "再生モード", "シーン再生モード")
		if name == "すぐみ" && vfs.HasEntry("vrm.arc","再生モードすくみ1.bmp") {
			s.camoGalleryArt[char].replay = "再生モードすくみ"
		}
		if name == "その他" && vfs.HasEntry("vrm.arc","CGモード他1.bmp") {
			s.camoGalleryArt[char].cg = "CGモード他"
			if vfs.HasEntry("vrm.arc","再生モード他1.bmp") {
				s.camoGalleryArt[char].replay = "再生モード他"
			}
		}
		// Homestay uses country abbreviations on the artwork but full
		// names in both registration tables.
		if s.mapStyle == &homeMap {
			name = homeMap.voiceLabels[char]
		}
		for _, group := range s.params.RegistCg {
			if group.Name == name {
				for _, item := range group.Items {
					if index, ok := cgIndices[item.Name]; ok {
						s.camoCG[char] = append(s.camoCG[char], camoGalleryCard{item.Name, []int{index}})
					}
				}
			}
		}
		for _, group := range s.params.RegistScene {
			if group.Name == name {
				for _, item := range group.Items {
					card := camoGalleryCard{thumbnail: item.Name}
					for _, label := range item.Files {
						if index, ok := sceneIndices[label]; ok {
							card.indices = append(card.indices, index)
						}
					}
					if len(card.indices) > 0 {
						s.camoScenes[char] = append(s.camoScenes[char], card)
					}
				}
			}
		}
	}
}

func (s *Session) camoCards() []camoGalleryCard {
	if s.screen == menuCG || s.screen == menuViewer {
		return s.camoCG[s.vrmCharacter]
	}
	return s.camoScenes[s.vrmCharacter]
}

func (s *Session) camoCardEnabled(card camoGalleryCard) bool {
	unlocked, _ := s.camoCardProgress(card)
	return unlocked > 0
}

func (s *Session) camoCardProgress(card camoGalleryCard) (unlocked, total int) {
	if s.screen == menuCG {
		refs := s.params.CgGroups[card.indices[0]].Items
		total = len(refs)
		for _, ref := range refs {
			if s.progress.Refs[ref] {
				unlocked++
			}
		}
	} else {
		total = len(card.indices)
		for _, index := range card.indices {
			if s.SceneUnlocked(index) {
				unlocked++
			}
		}
	}
	return
}

func albumTabBounds(previous, current image.Rectangle) image.Rectangle {
	if !previous.Empty() && previous.Min == current.Min &&
		previous.Max.X == current.Max.X && previous.Max.Y < current.Max.Y {
		current.Min.Y = previous.Max.Y
	}
	return current
}

func (s *Session) camoGalleryButtons() []vrmButton {
	switch s.screen {
	case menuMusic:
		buttons := make([]vrmButton, 0, len(s.musicTracks)+3)
		for i, track := range s.musicTracks {
			stem := fmt.Sprintf("音楽%02d", i+1)
			button := camoHot("track:"+strconv.Itoa(i), track.label, stem, "重なり", "クリック", true)
			if s.bgmTrack == track.fileID {
				button.base, button.target, button.backdrop = stem+"決定.alp", stem+"決定重なり.alp", false
			}
			buttons = append(buttons, button)
		}
		return append(buttons, camoGalleryTabs(3, "ＣＧ", "cg", "再生", "scenes")...)
	case menuViewer:
		return s.cgmViewerButtons()
	}
	if len(s.archiveTabs) == 1 {
		return s.singleAlbumButtons()
	}
	cards := s.camoCards()
	if s.camoReplayCard >= 0 && s.screen == menuScenes {
		indices := cards[s.camoReplayCard].indices
		buttons := make([]vrmButton, 0, len(indices)+1)
		for i, index := range indices {
			x, y := 502, 320+i*35
			button := camoAt("replay:"+strconv.Itoa(index), s.params.SceneEntries[index].Name, "popup_シーン再生へ", "", "on", "on", image.Rect(x, y, x+276, y+28))
			button.base, button.target, button.click = "", "", ""
			button.enabled = s.SceneUnlocked(index)
			buttons = append(buttons, button)
		}
		return append(buttons, camoAt("cancel", "戻る", "popup_戻る", "", "on", "on", image.Rect(562, 434, 719, 461)))
	}
	first := s.menuPage * camoThumbsPerPage
	buttons := make([]vrmButton, 0, camoThumbsPerPage+10)
	for i := first; i < min(len(cards), first+camoThumbsPerPage); i++ {
		pos := i - first
		buttons = append(buttons, vrmButton{
			key: fmt.Sprintf("card:%d", i), label: cards[i].thumbnail, enabled: s.camoCardEnabled(cards[i]),
			rect: s.camoCardRect(pos), drawAt: true,
		})
	}
	var previousTab image.Rectangle
	for i, name := range s.camoGalleryCast() {
		target := "ターゲット"
		if s.mapStyle == &rentalMap || s.mapStyle == &nieceMap {
			target = "カーソル"
		}
		button := camoHot("character:"+strconv.Itoa(i), name, "ボタン"+name, target, "クリック", true)
		if s.mapStyle == &meetMap {
			// These sprites include transparent rows extending over the
			// adjacent tabs. Keep the AP origin for drawing only.
			y := [...]int{211, 311, 412, 512, 612}[i]
			button.rect = image.Rect(29, y, 127, y+98)
		}
		if len(s.archiveTabs) > 1 && s.res != nil {
			// EROTICA 的后续页签共用第一行的图像原点。只裁去前面行的
			// 命中范围，原始 AP-2 仍按自身坐标绘制，避免整列只选中最后一项。
			raw := s.vrmRect(button)
			button.rect = albumTabBounds(previousTab, raw)
			previousTab = raw
		}
		button.backdrop = i != s.vrmCharacter
		buttons = append(buttons, button)
	}
	mode := "ＣＧ"
	if s.screen == menuScenes {
		mode = "再生"
	}
	for _, item := range []struct{ key, dir string; enabled bool }{
		{"previous", "前", s.menuPage > 0}, {"next", "次", first+camoThumbsPerPage < len(cards)},
	} {
		stem := "ボタン"+item.dir
		button := vrmStates(item.key, item.dir, stem, "ノーマル"+mode+"モード", "ターゲット", "クリック", "", item.enabled)
		if s.compactCamo() {
			// Idle arrows are baked into each numbered BMP. AP-2 hover
			// sprites provide the hit rectangle even on locked pages.
			button = camoHot(item.key,item.dir,stem,"ターゲット","クリック",item.enabled)
		}
		buttons = append(buttons, button)
	}
	if s.screen == menuCG {
		return append(buttons, camoGalleryTabs(1, "再生", "scenes", "音楽", "music")...)
	}
	return append(buttons, camoGalleryTabs(2, "ＣＧ", "cg", "音楽", "music")...)
}

func camoGalleryTabs(i int, first, firstKey, second, secondKey string) []vrmButton {
	stem := fmt.Sprintf("ボタン%d", i)
	return []vrmButton{
		vrmStates("gallery-menu", "メニュー", "モードメニューボタン", "ノーマル", "カーソル", "クリック", "", true),
		camoHot(firstKey, first, stem+first, "ターゲット", "クリック", true),
		camoHot(secondKey, second, stem+second, "ターゲット", "クリック", true),
		camoHot("back", "タイトルに戻る", stem+"ＴＯＰ", "ターゲット", "クリック", true),
	}
}

// CGM is shared by the early 1024 LINK releases and the Camo viewer.
// Both use a 5 × 10 picker, independent of the later two-column viewer.
func (s *Session) cgmViewerButtons() []vrmButton {
	if s.vrmGalleryHidden {
		return []vrmButton{{key: "gallery-show", enabled: true, rect: image.Rectangle{Max: s.desktopSize()}}}
	}
	if s.vrmVariants {
		return s.camoVariantButtons()
	}
	buttons := []vrmButton{
		{key: "gallery-menu", label: "メニュー", base: "ＣＧＭメニュー.alp", target: "ＣＧＭメニューターゲット.alp",
			click: "ＣＧＭメニュークリック.alp", backdrop: true, enabled: true},
		camoHot("previous", "前へ", "ＣＧＭバー前", "ターゲット", "クリック", true),
		camoHot("next", "次へ", "ＣＧＭバー次", "ターゲット", "クリック", true),
		camoHot("variants", "差分一覧", "ＣＧＭバーＰアップ", "ターゲット", "クリック", true),
		camoHot("gallery-hide", "非表示", "ＣＧＭバー×", "ターゲット", "クリック", true),
		camoHot("back", "戻る", "ＣＧＭバー戻る", "ターゲット", "クリック", true),
	}
	if !s.camoUI {
		// LINK has the same CGM bar but no system-menu popup.
		return buttons[1:]
	}
	return buttons
}

func (s *Session) camoVariantButtons() []vrmButton {
	refs := s.params.CgGroups[s.galleryItem].Items
	first := s.vrmVariantPage * camoVariantsPerPage
	// Hit testing runs back to front. The plate absorbs gaps and locked
	// cells, while a tap anywhere outside closes only the variant list.
	buttons := make([]vrmButton, 0, 4+camoVariantsPerPage)
	origin := image.Pt(366,126)
	if s.compactCamo() {
		origin = image.Pt(258,42)
	}
	buttons = append(buttons,
		vrmButton{key: "variants", label: "戻る", enabled: true, rect: image.Rectangle{Max: s.desktopSize()}},
		vrmButton{key: "variant-panel", enabled: true, rect: image.Rect(0,0,507,508).Add(origin)},
	)
	for _, dir := range []struct {
		key, name string
		enabled   bool
	}{
		{"variant-page:-1", "前", first > 0},
		{"variant-page:1", "次", first+camoVariantsPerPage < len(refs)},
	} {
		stem := "Ｐアップ" + dir.name
		button := vrmStates(dir.key, dir.name+"へ", stem, "", "ターゲット", "クリック", "", dir.enabled)
		button.base = stem + ".alp"
		buttons = append(buttons, button)
	}
	for i := first; i < min(first+camoVariantsPerPage, len(refs)); i++ {
		pos := i - first
		x, y := origin.X+36+pos%5*90, origin.Y+24+pos/5*42
		buttons = append(buttons, vrmButton{
			key: "variant:"+strconv.Itoa(i), label: strconv.Itoa(i+1), enabled: s.progress.Refs[refs[i]],
			rect: image.Rect(x, y, x+75, y+35), target: "Ｐアップカーソル.alp", click: "Ｐアップカーソルクリック.alp", drawAt: true,
		})
	}
	return buttons
}

func (s *Session) drawCamoGallery(now time.Time) {
	switch s.screen {
	case menuMusic:
		s.vrmSprite("音楽ＢＧ.bmp")
		for i, track := range s.musicTracks {
			if track.fileID == s.bgmTrack {
				x, y := 95+(i/9)*570, 93+(i%9)*59
				if s.compactCamo() {
					x,y = 105+i/9*446,78+i%9*45
				}
				s.drawAnimated(s.frame, s.res.load("vrm:再生マーク.anm"), s.messageStarted, now, x, y, 0, nil)
				break
			}
		}
	case menuViewer:
		s.drawCGMViewer(now)
	default:
		art := s.camoGalleryArt[s.vrmCharacter]
		background, page := art.cg, "CGモード"
		if s.screen == menuScenes {
			background, page = art.replay, "再生モード"
		}
		paged := s.compactCamo() && !strings.HasSuffix(background,".bmp")
		if paged {
			background += strconv.Itoa(s.menuPage+1)+".bmp"
		}
		s.vrmSprite(background)
		if !paged && s.desktopDialogs() && s.menuPage >= 2 {
			s.vrmText(fmt.Sprint(s.menuPage+1), 880, 690, 22, 0xffffffff)
		} else if !paged {
			s.vrmSprite(fmt.Sprintf("%sページ数%d.alp", page, s.menuPage+1))
		}
		unlocked, total := 0, 0
		for _, card := range s.camoCards() {
			seen, count := s.camoCardProgress(card)
			unlocked, total = unlocked+seen, total+count
		}
		percent := unlocked * 100 / max(1, total)
		right,top,advance := 1191,4,32
		if len(s.archiveTabs) == 1 {
			camoDigits(percent, "達成率", "", 757-(len(strconv.Itoa(percent))-1)*19, 23, 19, s.vrmAt)
			return
		}
		if s.compactCamo() {
			right,top,advance = 941,3,22
		}
		camoDigits(percent, "数％", "", right-(len(strconv.Itoa(percent))-1)*advance, top, advance, s.vrmAt)
		if s.camoReplayCard >= 0 && s.screen == menuScenes {
			s.frame.MulColor(134, 134, 134)
			s.vrmAt("dialog_ベース00.alp", 457, 240)
			s.vrmText("シーン再生", 522, 294, 27, 0xff4d2440)
		}
	}
}

// Both the toolbar and picker reserve three fixed digit slots, including
// leading zeroes. Completion counters instead use variable-width positions.
func (s *Session) drawCGMViewer(now time.Time) {
	group := s.params.CgGroups[s.galleryItem]
	if s.galleryPart >= 0 && s.galleryPart < len(group.Variants) {
		s.drawGalleryAt(s.frame, group.Variants[s.galleryPart], now)
	}
	if s.vrmVariants {
		s.vrmSprite("Ｐアップ板.alp")
	} else if !s.vrmGalleryHidden {
		s.vrmSprite("ＣＧＭバー.alp")
		if s.camoUI {
			s.vrmSprite("ＣＧＭメニュー.alp")
		}
		if s.compactCamo() {
			s.drawCamoIndex(s.galleryPart+1,"ＣＧＭ数字",216,561,19)
		} else {
			s.drawCamoIndex(s.galleryPart+1, "ＣＧＭ数字", 272, 685, 22)
		}
	}
}

func (s *Session) drawCamoIndex(value int, prefix string, x, y, spacing int) {
	for i := 2; i >= 0; i-- {
		s.vrmAt(prefix+strconv.Itoa(value%10)+".alp", x+i*spacing, y)
		value /= 10
	}
}

func camoCountOffsets(seen, total int) (left, right int) {
	left, right = 92, 138
	if seen >= 100 {
		left = 67
	} else if seen >= 10 {
		left = 82
	}
	if total >= 10 {
		right = 133
	}
	return
}

func (s *Session) drawCamoGalleryOverlay(button vrmButton) {
	prefix, value, _ := strings.Cut(button.key, ":")
	switch prefix {
	case "card":
		index, _ := strconv.Atoi(value)
		card := s.camoCards()[index]
		at := button.rect.Min
		if button.enabled {
			name := card.thumbnail
			if s.menuHover == button.key {
				name += "on"
			}
			s.vrmAt(name+".bmp", at.X, at.Y)
		} else if !s.compactCamo() {
			s.vrmAt("サムネイルなし枠.alp", at.X, at.Y)
		}
		if s.screen == menuCG {
			unlocked, total := s.camoCardProgress(card)
			if len(s.archiveTabs) == 1 {
				camoDigits(unlocked,"差分数","",at.X+44,button.rect.Max.Y,10,s.vrmAt)
				return
			}
			if s.compactCamo() {
				y := button.rect.Max.Y
				camoDigits(unlocked,"数","",at.X+88-10*(len(strconv.Itoa(unlocked))-1),y,10,s.vrmAt)
				camoDigits(total,"数","",at.X+127-10*(len(strconv.Itoa(total))-1),y,10,s.vrmAt)
				return
			}
			y := 168 + (index%len(camoGalleryRows))*140
			left, right := camoCountOffsets(unlocked, total)
			s.vrmAt("スラッシュ.alp", at.X+116, y)
			camoDigits(unlocked, "数", "", at.X+left, y, 15, s.vrmAt)
			camoDigits(total, "数", "", at.X+right, y, 15, s.vrmAt)
		}
	case "replay":
		color := uint32(0xff4d2440)
		if !button.enabled {
			color = 0xffaf889a
		}
		s.vrmText(button.label, button.rect.Min.X+9, button.rect.Min.Y+22, 20, color)
	case "variant":
		i, _ := strconv.Atoi(value)
		name := "Ｐアップ数字"
		if !button.enabled {
			name += "オフ"
		}
		s.drawCamoIndex(i+1, name, button.rect.Min.X, button.rect.Min.Y, 25)
	}
}

func (s *Session) closeCamoGalleryPopup() {
	s.screen, s.menuPage = s.camoGalleryParent, s.camoGalleryPage
	s.menuHover, s.vrmPressed, s.camoPopupBranch = "", "", ""
	s.invalidate()
}

// Settings resets menuPage. Keep the underlying catalogue page separate
// from both the popup and vrmGalleryPage (where the viewer was opened).
func (s *Session) drawCamoGalleryParent(now time.Time) {
	page, hover, pressed, confirm := s.menuPage, s.menuHover, s.vrmPressed, s.vrmConfirm
	s.screen, s.menuPage = s.camoGalleryParent, s.camoGalleryPage
	s.menuHover, s.vrmPressed, s.vrmConfirm = "", "", ""
	s.drawCamoGallery(now)
	s.drawVRMButtons()
	s.screen, s.menuPage = menuCamoGalleryPopup, page
	s.menuHover, s.vrmPressed, s.vrmConfirm = hover, pressed, confirm
}

func (s *Session) activateCamoGallery(key string) (core.Step, error) {
	group, value, _ := strings.Cut(key, ":")
	index, _ := strconv.Atoi(value)
	switch group {
	case "gallery-menu":
		s.camoGalleryParent, s.camoGalleryPage = s.screen, s.menuPage
		s.screen = menuCamoGalleryPopup
		s.menuHover, s.vrmPressed, s.camoPopupBranch = "", "", ""
	case "variant-panel":
		return s.step, nil
	case "character":
		s.vrmCharacter, s.menuPage = index, 0
	case "card":
		if s.screen == menuCG {
			return s.selectMenuItem("item:" + strconv.Itoa(s.camoCards()[index].indices[0]))
		}
		card := s.camoCards()[index]
		if len(card.indices) == 1 {
			return s.selectMenuItem("item:" + strconv.Itoa(card.indices[0]))
		}
		s.camoReplayCard = index
	case "replay":
		return s.selectMenuItem("item:" + value)
	case "cancel":
		s.camoReplayCard = -1
	case "track":
		if s.bgmTrack == s.musicTracks[index].fileID {
			s.stopMusic()
		} else {
			s.camoPlayTrack(index)
			s.messageStarted = time.Now()
		}
	case "cg", "scenes", "music":
		s.stopMusic()
		s.vrmCharacter, s.camoReplayCard = 0, -1
		if group != "music" {
			s.camoPlayTrack(2)
		}
		return s.selectMenuItem(key)
	case "gallery-hide", "gallery-show":
		s.vrmGalleryHidden = key == "gallery-hide"
	case "variants":
		s.vrmVariants = !s.vrmVariants
		s.vrmVariantPage = max(0, s.galleryPart) / camoVariantsPerPage
	case "variant":
		s.galleryPart, s.vrmVariants = index, false
		s.galleryStarted = time.Time{}
	case "variant-page":
		s.vrmVariantPage += index
	case "back":
		if s.screen == menuViewer {
			if s.vrmVariants || s.vrmGalleryHidden {
				s.vrmVariants, s.vrmGalleryHidden = false, false
				break
			}
			s.setMenu(menuCG)
			s.menuPage = s.vrmGalleryPage
			return s.step, nil
		}
		if s.camoReplayCard >= 0 {
			s.camoReplayCard = -1
			break
		}
		if s.mapStyle != nil || len(s.archiveTabs) == 1 {
			s.showTitle()
		} else {
			s.setMenu(menuCamoExtras)
			s.camoPlayTrack(0)
		}
	default:
		return s.selectMenuItem(key)
	}
	s.invalidate()
	return s.step, nil
}
