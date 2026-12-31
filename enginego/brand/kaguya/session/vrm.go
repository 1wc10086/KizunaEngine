package session

import (
	"image"
	"time"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// 原版 AP-2 图块的偏移就是全屏坐标。按钮外观和命中区域共享资源
// 锚点，避免渲染和触控分别维护一份坐标表。
type vrmButton struct {
	key, label       string
	preview, mask    string
	base, target     string
	click, locked    string
	rect             image.Rectangle
	drawAt           bool
	backdrop         bool
	enabled          bool
}

func (s *Session) vrmImage(name string) *format.Image {
	if name == "" {
		return nil
	}
	if asset := s.res.load("vrm:" + name); asset != nil {
		return asset.image
	}
	return nil
}

func (s *Session) hasOriginalUI() bool {
	return s.originalUI
}

func (s *Session) vrmSprite(name string) {
	if name == "" {
		return
	}
	asset := s.res.load("vrm:" + name)
	if asset == nil {
		return
	}
	img := asset.image
	source := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
	if asset.opaque {
		s.frame.Blit(&source, img.OffsetX, img.OffsetY)
	} else {
		s.frame.Blend(&source, img.OffsetX, img.OffsetY, 256)
	}
}

func (s *Session) vrmAt(name string, x, y int) {
	if img := s.vrmImage(name); img != nil {
		dst := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
		s.frame.Blend(&dst, x, y, 256)
	}
}

func (s *Session) vrmRect(button vrmButton) image.Rectangle {
	if !button.rect.Empty() {
		return button.rect
	}
	if rect, ok := s.vrmRects[button.base]; ok {
		return rect
	}
	var rect image.Rectangle
	if img := s.vrmImage(button.base); img != nil {
		rect = image.Rect(img.OffsetX, img.OffsetY, img.OffsetX+img.Width, img.OffsetY+img.Height)
		if button.mask == button.base && s.screen == menuCamoMap {
			// 早期上下两个按钮都占整张画布。只在首次加载时扫描，
			// 命中仍使用逐像素遮罩，CAPI 则返回各自可见区域。
			rect = visibleMaskBounds(img)
		}
	}
	s.vrmRects[button.base] = rect
	return rect
}

func (s *Session) drawVRMButton(button vrmButton) {
	name := button.base
	if button.backdrop {
		name = ""
	}
	switch {
	case !button.enabled && button.locked != "":
		name = button.locked
	case button.enabled && s.vrmPressed == button.key && s.menuHover == button.key && button.click != "":
		name = button.click
	case button.enabled && s.menuHover == button.key && button.target != "":
		name = button.target
	}
	if button.drawAt {
		s.vrmAt(name, button.rect.Min.X, button.rect.Min.Y)
		return
	}
	s.vrmSprite(name)
}

func vrmStates(key, label, stem, base, target, click, locked string, enabled bool) vrmButton {
	name := func(suffix string) string {
		if suffix == "" {
			return ""
		}
		return stem + suffix + ".alp"
	}
	return vrmButton{
		key: key, label: label, base: name(base), target: name(target),
		click: name(click), locked: name(locked), enabled: enabled,
	}
}

func (s *Session) originalTitleButtons() []vrmButton {
	if s.shortTitle {
		// 两页按钮在同一组坐标上。绘制与点击必须始终使用同一页的原图。
		page := [4][2]string{{"start", "はじめ"}, {"load", "つづき"}, {"extras", "オプシ"}, {"quit", "終わる"}}
		if s.shortExtras {
			page = [4][2]string{{"cg", "ＣＧ鑑"}, {"scenes", "シーン"}, {"music", "音楽鑑"}, {"extras", "戻る"}}
		}
		buttons := make([]vrmButton, 0, len(page))
		for _, item := range page {
			base := "タ画面" + item[1]
			buttons = append(buttons, vrmButton{key: item[0], label: item[1], base: base+".alp", target: base+"on1.alp", click: base+"on2.alp", enabled: true})
		}
		return buttons
	}
	if s.earlyTitle && s.vfs != nil && s.vfs.HasEntry("vrm.arc", "はじめタゲ.alp") {
		return s.embeddedTitleButtons(true)
	}
	var buttons []vrmButton
	for _, item := range []menuButton{
		{"start", "はじめから", true},
		{"load", "つづきから", true},
		{"cg", "ＣＧ鑑賞", len(s.params.CgGroups) != 0},
		{"scenes", "Ｓｃｅｎｅ鑑賞", len(s.params.SceneEntries) != 0},
		{"music", "音楽鑑賞", len(s.musicTracks) != 0},
		{"quit", "ゲーム終了", true},
	} {
		if s.earlyTitle || s.modeTitle || s.edition == sistersPicker || s.edition == friendPicker || s.edition == bunnyPicker {
			switch item.key {
			case "cg":
				item.label = "CGモード"
			case "scenes":
				item.label = "回想モード"
			}
		}
		if s.earlyTitle {
			if item.key == "quit" {
				item.label = "ゲームを終了"
			}
			b := vrmStates(item.key, item.label, "タイトル画面"+item.label, "オフ", "ターゲット", "クリック", "", item.enabled)
			// Continue is printed on the title plate and has no idle sprite.
			if item.key == "load" {
				b.base, b.backdrop = b.target, true
			}
			buttons = append(buttons, b)
			continue
		}
		buttons = append(buttons, vrmStates(item.key, item.label, "タイトル画面_"+item.label,
			"_off", "_target", "_click", "_lock", item.enabled))
	}
	return buttons
}

func originalTopButtons() []vrmButton {
	return []vrmButton{
		{key: "windowed", label: "ウィンドウ画面", base: "メニューオフウィンドウ画面.alp",
			target: "メニューターゲットウィンドウ画面.alp", click: "メニュークリックウィンドウ画面.alp", enabled: true},
		{key: "fullscreen", label: "フルスクリーン画面", base: "メニューオフフルスクリーン画面.alp",
			target: "メニューターゲットフルスクリーン画面.alp", click: "メニュークリックフルスクリーン画面.alp", enabled: true},
		{key: "config", label: "設定画面", base: "メニューオフ設定画面.alp",
			target: "メニューターゲット設定画面.alp", click: "メニュークリック設定画面.alp", enabled: true},
		{key: "quit", label: "ゲーム終了", base: "メニューオフゲーム終了.alp",
			target: "メニューターゲットゲーム終了.alp", click: "メニュークリックゲーム終了.alp", enabled: true},
	}
}

func (s *Session) vrmButtons() []vrmButton {
	if s.moviePath != "" {
		return nil
	}
	if s.camoUI {
		return s.desktopButtons(s.camoButtons())
	}
	if s.vrmConfirm != "" {
		if len(s.shortAlbum.tabs)>0 {
			return []vrmButton{
				{key:"confirm-yes",label:"はい",rect:image.Rect(281,310,388,345),enabled:true},
				{key:"confirm-no",label:"いいえ",rect:image.Rect(412,310,519,345),enabled:true},
			}
		}
		return []vrmButton{
			{key: "confirm-yes", label: "はい", base: "確認選択_はい.alp", target: "確認選択_はいカーソル.alp", click: "確認選択_はいクリック.alp", enabled: true},
			{key: "confirm-no", label: "いいえ", base: "確認選択_いいえ.alp", target: "確認選択_いいえカーソル.alp", click: "確認選択_いいえクリック.alp", enabled: true},
		}
	}
	switch s.screen {
	case menuShortMap:
		return s.shortMap.buttons
	case menuTitle:
		buttons := s.originalTitleButtons()
		if s.vrmTop || len(s.shortAlbum.pages)>0 {
			buttons = append(buttons, s.topButtons()...)
		}
		return buttons
	case menuSettings:
		return s.originalSettingsButtons()
	case menuSave, menuLoad:
		return s.originalSlotButtons()
	case menuCG, menuScenes, menuViewer, menuMusic:
		return s.originalGalleryButtons()
	case menuBacklog:
		return s.originalLogButtons()
	case menuName:
		return s.originalNameButtons()
	case menuStartupName:
		return s.startupNameButtons()
	case menuStatus:
		return s.originalStatusButtons()
	case menuEdition:
		return s.editionButtons()
	case menuDiet, menuSpring:
		return s.routeButtons()
	case menuNone:
		if !s.menuPending && !s.vrmMessageVisible(time.Now()) && s.awaitingText {
			return nil
		}
		if s.menuPending {
			return s.originalChoiceButtons()
		}
		if s.vrmTop || s.awaitingText && !s.dialogueHidden && !s.menuPending && s.showMessageFrame {
			var buttons []vrmButton
			if s.vrmTop {
				buttons = append(buttons, s.topButtons()...)
			}
			if s.awaitingText && !s.dialogueHidden && !s.menuPending && s.showMessageFrame {
				buttons = append(buttons, s.originalDialogueButtons()...)
			}
			return buttons
		}
	}
	return nil
}

// Both script choices and native menus use the same button coordinates.
func (s *Session) originalMenuItems(buttons []vrmButton) []core.TitleMenuItem {
	var out []core.TitleMenuItem
	for _, button := range buttons {
		rect := s.vrmRect(button)
		if !rect.Empty() {
			out = append(out, core.TitleMenuItem{
				Key: button.key, Label: button.label, Enabled: button.enabled,
				X: int32(rect.Min.X), Y: int32(rect.Min.Y), Width: uint32(rect.Dx()), Height: uint32(rect.Dy()),
			})
		}
	}
	return out
}

func (s *Session) drawVRMMenu(now time.Time) {
	s.frame.Clear(0xff000000)
	if s.camoUI {
		s.drawCamoScreen(now)
		return
	}
	switch s.screen {
	case menuShortMap:
		s.drawShortMap()
	case menuTitle:
		if s.earlyTitle {
			s.vrmSprite("タイトル画面.bmp")
		} else {
			s.vrmSprite("タイトル画面ベース.bmp")
		}
		if s.vrmTop {
			s.vrmSprite("メニュー枠.alp")
		}
	case menuSettings:
		s.drawOriginalSettings()
	case menuSave, menuLoad:
		s.drawOriginalSlots(now)
	case menuCG, menuScenes, menuViewer, menuMusic:
		s.drawOriginalGallery(now)
	case menuBacklog:
		s.drawOriginalLog()
	case menuName:
		s.drawOriginalName()
	case menuStartupName:
		s.drawStartupName()
	case menuStatus:
		s.drawOriginalStatus()
	case menuEdition:
		if s.tradingItems() {
			s.drawTrade()
		} else if s.ritualChoice() {
			s.drawRitual()
		} else if s.earlyCommand() {
			s.drawEarlyCommand(now)
		} else {
			s.drawEditionPicker()
		}
	case menuDiet, menuSpring:
		s.drawRouteScreen(now)
	case menuSystem:
		s.renderStory(now, true)
		s.textRuns = s.textRuns[:0]
	}
	// モーダル確認の背後に元画面のボタンは残るが、命中候補は確認の
	// 二択に限定する。確認中のクリックが下のメニューへ貫通しない。
	if choice := s.vrmConfirm; choice != "" {
		s.vrmConfirm = ""
		s.drawVRMButtons()
		s.drawRouteBadges()
		s.vrmConfirm = choice
		if len(s.shortAlbum.tabs)>0 {
			// 早期版本调用系统消息框，VRM 中没有确认用的 ALP 图块。
			s.desktopPanel(192,228,608,368)
			message:=map[string]string{
				"quit":"ゲームを終了しますか？","quick-load":"クイックロードしますか？",
				"quick-save":"クイックセーブしますか？","title":"タイトルに戻りますか？",
			}[choice]
			if message=="" { message="実行しますか？" }
			s.vrmText(message,230,279,18,0xff222222)
			for _,b:=range s.vrmButtons() {
				s.frame.FillRect(b.rect.Min.X,b.rect.Min.Y,b.rect.Dx(),b.rect.Dy(),0xffdddddd)
				s.vrmText(b.label,b.rect.Min.X+27,b.rect.Min.Y+24,17,0xff111111)
			}
			return
		}
		if choice == "delete" || choice == "delete-all" {
			s.drawDeleteConfirm(choice)
			s.drawVRMButtons()
			return
		}
		s.vrmSprite("確認枠.alp")
		message := "確認メッセ_タイトル.alp"
		if choice == "quit" {
			message = "確認メッセ_終了.alp"
		} else if choice == "reset-settings" {
			message = "確認メッセ_初期設定.alp"
		} else if choice == "quick-load" {
			message = "確認メッセ_クイックロード.alp"
		} else if choice == "quick-save" {
			message = "確認メッセ_クイックセーブ.alp"
		}
		s.vrmSprite(message)
	}
	s.drawVRMButtons()
	if s.vrmConfirm == "" {
		s.drawRouteBadges()
	}
	if s.screen == menuMusic {
		s.vrmSprite("音楽鑑賞画面_タイトル.alp")
	}
}

func (s *Session) drawVRMButtons() {
	if s.shortPage()!=nil { return }
	if len(s.shortAlbum.pages)>0 && (s.screen==menuTitle || s.vrmTop && s.screen==menuNone) {
		r:=s.shortConfigRect()
		s.frame.FillRect(r.Min.X,r.Min.Y,r.Dx(),r.Dy(),0xffeeeeee)
		s.vrmText("設定",r.Min.X+41,28,18,0xff111111)
	}
	for _, button := range s.vrmButtons() {
		if (s.desktopDialogs() || s.earlyTitle && s.screen == menuName) && s.drawDesktopControl(button) {
			continue
		}
		s.drawVRMButton(button)
		if s.camoUI {
			s.drawCamoButtonOverlay(button)
			continue
		}
		switch s.screen {
		case menuCG, menuScenes, menuMusic, menuViewer:
			s.drawOriginalGalleryOverlay(button)
		case menuSave, menuLoad:
			s.drawOriginalSlotOverlay(button)
		case menuNone:
			if s.menuPending && !button.rect.Empty() {
				s.drawOriginalChoiceLabel(button)
			}
		}
	}
}

func (s *Session) vrmHit(x, y int32) (key string, disabled bool) {
	buttons := s.vrmButtons()
	for i := len(buttons) - 1; i >= 0; i-- {
		button := buttons[i]
		// Locked variant cells and disabled arrows must not fall through
		// to the full-screen dismiss target behind the picker.
		ownsDisabled := s.screen == menuNone || (s.camoUI || s.smallLINK()) && s.screen == menuViewer && s.vrmVariants
		if (button.enabled || ownsDisabled) && image.Pt(int(x), int(y)).In(s.vrmRect(button)) {
			if button.mask != "" {
				if mask := s.vrmImage(button.mask); mask != nil {
					px, py := int(x)-mask.OffsetX, int(y)-mask.OffsetY
					if button.drawAt && s.edition == spiritPicker {
						// A relocated ALP target carries a local mask. Subtract
						// the board translation once, retaining any crop delta.
						if img := s.vrmImage(button.base); img != nil {
							px += img.OffsetX-button.rect.Min.X
							py += img.OffsetY-button.rect.Min.Y
						}
					}
					if px < 0 || py < 0 || px >= mask.Width || py >= mask.Height || mask.Pix[(py*mask.Width+px)*4+3] == 0 {
						continue
					}
				}
			}
			if (s.summer || s.mapStyle != nil) && s.screen == menuCamoMap && button.drawAt {
				// Only the opaque part of the marker owns the tap. The
				// rectangular AP extent includes transparent corners.
				if mask := s.vrmImage(s.markerMask(button.label)); mask != nil {
					pt := image.Pt(int(x), int(y)).Sub(button.rect.Min)
					if pt.X >= mask.Width || pt.Y >= mask.Height || mask.Pix[(pt.Y*mask.Width+pt.X)*4+3] == 0 {
						continue
					}
				}
			}
			if !button.enabled {
				return "", true
			}
			return button.key, false
		}
	}
	return "", false
}

// 这两版标题的常态图已合入背景。用各自的悬停图缓存命中范围，
// 不给所有按钮共用一个空文件名，否则首个按钮会吞掉其它热区。
func (s *Session) embeddedTitleButtons(short bool) []vrmButton {
	items := []menuButton{
		{"start", "はじめ", true}, {"load", "つづき", true},
		{"cg", "ＣＧ", len(s.params.CgGroups) > 0},
		{"scenes", "シーン", len(s.params.SceneEntries) > 0},
		{"quit", "終わる", true}, {"title-menu", "メニュー", true},
	}
	if short {
		items[1].label, items[2].label, items[3].label = "続き", "CG", "回想"
		items[4].label = "タイトル　終了"
		items[5] = menuButton{"music", "音楽", len(s.musicTracks) > 0}
	}
	var buttons []vrmButton
	for _, item := range items {
		target := "タイトル画面ターゲット" + item.label + ".alp"
		click := "タイトル画面クリック" + item.label + ".alp"
		if short {
			target, click = item.label+"タゲ.alp", item.label+"クリック.alp"
		}
		buttons = append(buttons, vrmButton{key: item.key, label: item.label, enabled: item.enabled,
			base: target, target: target, click: click, backdrop: true})
	}
	return buttons
}

func visibleMaskBounds(img *format.Image) image.Rectangle {
	x0, y0, x1, y1 := img.Width, img.Height, 0, 0
	for y := 0; y < img.Height; y++ {
		row := img.Pix[y*img.Width*4:][:img.Width*4]
		for x := 0; x < img.Width; x++ {
			if row[x*4+3] != 0 {
				x0, y0 = min(x0, x), min(y0, y)
				x1, y1 = max(x1, x+1), y+1
			}
		}
	}
	if x1 <= x0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1, y1).Add(image.Pt(img.OffsetX, img.OffsetY))
}
