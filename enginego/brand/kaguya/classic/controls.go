package classic

import (
	"fmt"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"path/filepath"

	"kizuna/enginego/core"
	"strconv"
	"strings"
)

type controls struct {
	slotArtSet *slotArtwork
	partsAlbum *partsAlbum
	room                *sceneRoom
	music               *musicRoom
	dvd                 *dvdAlbum
	board               *galleryBoard
	parts               map[string]*format.Image
	previewKey          int
	preview             *format.Image
	album               *adv01Album
	tab                 int
	speakerReturn       string
	background          *format.Image
	from, previousMusic string
	percent             int
	options             playback
	labels              []string
	page                string
	offset, selected    int
	draft               mixer
	slots               map[int]core.Slot
	images              []core.Scene
	summaryReady        map[int]bool
	summaries           map[int]string
	latestSet           bool
	latest              int
	// KATEONE 216 页自动存档/快存删除前的模态确认状态（对应原版 MessageBoxA MB_YESNO）。
	// 打开确认层时只允许 delete:confirm / delete:cancel / back，防止穿透到底层滑块和复选框。
	deleteConfirm string
	deleteErr     string
}

func button(key, label string, x, y, w, h int) core.TitleMenuItem {
	return core.TitleMenuItem{Key: key, Label: label, X: int32(x), Y: int32(y), Width: uint32(w), Height: uint32(h), Enabled: true}
}

func (s *Session) openPanel(page string) {
	if page == "backlog" && len(s.review.rows) == 0 {
		s.syncReview()
	}
	s.dirty = true
	s.pauseText()
	from := s.panel.page
	s.panel = controls{page: page, from: from, draft: s.mixer, options: s.draftPlayback()}
	p := &s.panel
	u := &s.ui
	if key := map[string]string{"save": u.save, "load": u.load, "gallery": u.gallery, "replay": u.replay, "music": u.music}[page]; key != "" {
		p.background = s.art(key)
	}
	if p.background == nil {
		var candidates []string
		switch page {
		case "load":
			candidates = []string{"menu_bg_load", "data_load_bg", "menu_load"}
		case "save":
			candidates = []string{"menu_bg_save", "data_save_bg", "menu_save"}
		}
		for _, name := range candidates {
			im := s.panelPart(name)
			if im != nil && im.Width == s.info.Width && im.Height == s.info.Height {
				p.background = im
				break
			}
		}
	}
	if (page=="gallery" || page=="replay") && s.book==nil {
		if s.linkAlbum!=nil {
			if a:=s.openLink3Album();a!=nil { p.partsAlbum=a;return }
		} else if layout:=s.albumLayout();layout!=nil {
			if page=="gallery" { p.images=s.Scenes() }
			if a:=s.newPartsAlbum(layout);a!=nil {
				p.partsAlbum=a
				return
			}
		}
	}
	switch page {
	case "event":
		p.background = s.art("molestbg")
		if p.background == nil {
			p.background = s.art(u.replay)
		}
		s.openRailwayRoom()
		if p.room == nil {
			p.images = s.replayScenes()
		}
	case "bonus":
		if b := s.art("mmbg"); b != nil {
			p.background = b
		}
	case "music":
		p.previousMusic = s.bgm
		if room := s.newMusicRoom(); room != nil {
			p.music = room
			p.selected = -1
			for _, m := range s.book.music {
				p.labels = append(p.labels, m.file)
			}
			s.queue(3, "")
			break
		}
		if s.vfs != nil {
			for _, name := range s.vfs.Names() {
				if s.vfs.HasEntry("bgm.arc", name) {
					p.labels = append(p.labels, name)
				}
			}
		} else {
			for _, key := range []string{"bgm", "mid"} {
				if a := s.arcs[key]; a != nil {
					p.labels = append(p.labels, a.Names()...)
				}
			}
		}
		if room := s.partsMusicRoom(); room != nil {
			p.music, p.selected = room, -1
			s.queue(3, "")
		} else {
			// A legacy music backdrop can already contain a complete track
			// list. The host playlist needs its own surface in that case.
			p.background = nil
		}
	case "replay":
		s.openSceneRoom()
		if p.room == nil {
			p.images = s.replayScenes()
		}
	case "clinic":
		s.openClinicRoom()
		if p.room == nil {
			p.images = s.clinicReplays()
		}
	case "gallery":
		scenes := s.Scenes()
		p.images = scenes
		if s.book != nil && s.book.cg == adv01Table {
			p.album = s.newADV01Album()
		}
		unlocked := 0
		for _, v := range scenes {
			if v.Unlocked {
				unlocked++
			}
		}
		p.percent = unlocked * 100 / max(1, len(scenes))
		// 原版多数相册统计有 n>=1 且商为 0 时取 1% 的下限（如 Cosplay sub_41ba70、Serina sub_42c4d0、
		// SCD1 sub_42c5f0、SCD2 sub_42b4b0、MWA sub_422c00、TeacherDVD sub_423790）。
		// 例外：Onnakyou 相册 sub_4090e0 与 ADV03 无此下限；回想页各走原公式，不在此改动。
		if s.book != nil && unlocked > 0 && p.percent == 0 {
			switch s.book.cg {
			case 0x46c0a0, 0x4a9618, 0x49c158, 0x4a8790, 0x4a43b8, 0x49aa80:
				p.percent = 1
			}
		}
		p.board = s.makeBoard()
	case "save", "load":
		p.slotArtSet = s.prepareSlotArtwork()
		s.panel.slots = make(map[int]core.Slot)
		for _, v := range s.Slots() {
			s.panel.slots[int(v.Index)] = v
		}
	}
}

func (s *Session) panelItems() []core.TitleMenuItem {
	w, h := s.info.Width, s.info.Height
	p := &s.panel
	var out []core.TitleMenuItem
	add := func(key, label string, x, y, width, height int) {
		out = append(out, button(key, label, x*w/1000, y*h/1000, width*w/1000, height*h/1000))
	}
	middle := func(k, l string, row int) { add(k, l, 290, 160+row*117, 420, 94) }
	back := func() { add("back", "戻る", 760, 862, 190, 85) }
	turn := func(count int) {
		if p.offset > 0 {
			add("prev", "前へ", 50, 862, 155, 85)
		}
		if p.offset+9 < count {
			add("next", "次へ", 460, 862, 155, 85)
		}
		add("page", fmt.Sprintf("%d / %d", p.offset/9+1, max(1, (count+8)/9)), 225, 862, 215, 85)
		back()
	}
	if a:=p.partsAlbum;a!=nil {
		if p.page=="image" {
			if len(a.active)>1 {
				return []core.TitleMenuItem{button("prev","",0,0,w/3,h),button("back","",w/3,0,w/3,h),button("next","",2*w/3,0,w-2*w/3,h)}
			}
			return []core.TitleMenuItem{button("back","",0,0,w,h)}
		}
		return a.items
	}
	if p.room != nil {
		return p.room.items
	}
	if p.page == "backlog" {
		return s.reviewItems()
	}
	if a := p.dvd; a != nil {
		if a.full != nil {
			return []core.TitleMenuItem{button("back", "", 0, 0, w, h)}
		}
		return a.items
	}
	if p.page == "load" || p.page == "save" {
		return s.slotItems()
	}
	if p.board != nil {
		return s.boardItems()
	}
	if p.album != nil {
		return p.album.items(p)
	}
	switch p.page {
	case "menu":
		if len(s.ui.commands) > 0 {
			return s.commandItems()
		}
		i := 0
		if s.hasNativeSlots() {
			if s.step == core.StepAwaitInput {
				middle("save", "セーブ", i)
				i++
			}
			middle("load", "ロード", i)
			i++
		}
		middle("gallery", "ＣＧ鑑賞", i)
		if s.book != nil && len(s.book.entries) > 0 {
			i++
			middle("replay", "シーン回想", i)
		}
		middle("settings", "環境設定", i+1)
		if s.step != core.StepAwaitTitle {
			middle("title", "タイトルへ", i+2)
		}
		back()
	case "bonus":
		// mmbg 底图已烘焙 M&M 插画格，只提供返回热区。
		if p.background == nil {
			for i, name := range []string{"諸田追加イベント", "先輩追加イベント", "玲子追加イベント"} {
				if a := s.arcs["scr"]; a != nil && a.Has(name+".scr") {
					middle("bonus."+name, name, i+1)
				}
			}
		}
		back()
	case "exit":
		middle("confirm", "ゲームを終了する", 2)
		back()
	case "music":
		if p.music != nil {
			return p.music.items
		}
		for j := 0; j < 9 && p.offset+j < len(p.labels); j++ {
			n := p.offset + j
			name := p.labels[n]
			add(fmt.Sprintf("track:%d", n), strings.TrimSuffix(name, filepath.Ext(name)), 120+255*(j%3), 155+205*(j/3), 236, 170)
		}
		add("stop", "停止", 655, 862, 95, 85)
		turn(len(p.labels))
	case "qsave", "qload":
		middle("confirm", map[string]string{"qsave": "クイックセーブしますか？", "qload": "クイックロードしますか？"}[p.page], 2)
		back()
	case "title", "overwrite":
		middle("confirm", map[string]string{"title": "タイトルに戻る", "overwrite": "上書きする"}[p.page], 2)
		back()
	case "advanced":
		s.advancedItems(add)
		back()
	case "speakers":
		for j := 0; j < 9 && j+p.offset < len(p.labels); j++ {
			i := p.offset + j
			label := p.labels[i]
			state := "ON"
			if p.options.muted[label] {
				state = "OFF"
			}
			add(fmt.Sprintf("speaker:%d", i), label+"  "+state, 40+312*(j%3), 43+266*(j/3), 295, 246)
		}
		turn(len(p.labels))
	case "settings":
		if s.nativeDialog() {
			return s.dialogItems()
		}
		add("advanced", "詳細設定", 70, 670, 800, 105)
		for i, label := range []string{"ＢＧＭ", "効果音", "音声"} {
			key := strconv.Itoa(i)
			y := 150 + i*160
			status := "ON"
			if p.draft.disabled[i] {
				status = "OFF"
			}
			add("switch"+key, label+"  "+status, 70, y, 300, 105)
			add("minus"+key, "−", 400, y, 100, 105)
			add("value"+key, fmt.Sprintf("%d / 80", max(0, 80+p.draft.db[i]/50)), 525, y, 220, 105)
			add("plus"+key, "＋", 770, y, 100, 105)
		}
		save := "適用"
		if s.env == "" {
			save = "適用（今回のみ）"
		}
		add("apply", save, 70, 862, 350, 85)
		back()
	case "gallery", "replay", "clinic", "event":
		count := s.slotCount()
		if p.page == "replay" || p.page == "clinic" || p.page == "event" {
			count = len(p.images)
			if count == 0 {
				middle("empty", "回想できるシーンはありません", 2)
			}
		} else if p.page == "gallery" {
			count = len(p.images)
			if count == 0 {
				middle("empty", "鑑賞できるＣＧはありません", 2)
			}
		}
		for j := 0; j < 9 && p.offset+j < count; j++ {
			n := p.offset + j
			label := ""
			if p.page == "replay" || p.page == "clinic" || p.page == "event" {
				if p.background != nil && (p.page == "replay" || p.page == "event") {
					label = fmt.Sprintf("%03d", p.images[n].ID+1)
				} else {
					label = fmt.Sprintf("%03d  %s", p.images[n].ID+1, p.images[n].Title)
				}
			} else if p.page != "gallery" {
				label = fmt.Sprintf("%03d   ----", n+1)
				if v, ok := p.slots[n]; ok {
					label = fmt.Sprintf("%03d  %s", n+1, v.SavedAt)
				}
			}
			if p.page == "gallery" && p.background != nil {
				x, y, cw, ch := s.galleryCell(j)
				out = append(out, button(fmt.Sprintf("cell:%d", n), label, x, y, cw, ch))
			} else {
				add(fmt.Sprintf("cell:%d", n), label, 40+312*(j%3), 43+266*(j/3), 295, 246)
			}
			if p.page == "gallery" && !p.images[n].Unlocked {
				out[len(out)-1].Enabled = false
				out[len(out)-1].Key = fmt.Sprintf("locked:%d", n)
			}
			if p.page == "load" && !p.slots[n].Exists {
				out[len(out)-1].Enabled = false
			}
		}
		turn(count)
	case "image":
		if p.adjacent(-1) >= 0 {
			add("prev", "前へ", 20, 890, 130, 76)
		}
		if p.adjacent(1) >= 0 {
			add("next", "次へ", 172, 890, 130, 76)
		}
		back()
	}
	return out
}

func (s *Session) panelAction(key string) error {
	p := &s.panel
	s.dirty = true
	// 删除确认是系统级模态框（原版 MessageBoxA），未回答前吞掉一切底层操作。
	if p.page == "settings" && p.deleteConfirm != "" {
		switch key {
		case "delete:confirm":
			scope := p.deleteConfirm
			p.deleteErr = ""
			if err := s.deleteSaveSet(scope); err != nil {
				// 原版删除失败必须提示错误，不能静默吞掉。dialog_ui.go 只在
				// p.deleteConfirm != "" 时绘制 p.deleteErr（delete:err 行），
				// 因此失败时保留模态确认框：はい 重试、いいえ 放弃并返回属性页。
				p.deleteConfirm = scope
				p.deleteErr = "削除に失敗しました"
				s.last = "kaguya: " + err.Error()
			} else {
				p.deleteConfirm = ""
			}
			// 删除后让存读档界面下次打开时重新从磁盘枚举槽位和缩略图。
			p.slots, p.summaryReady, p.summaries = nil, nil, nil
			p.previewKey, p.preview, p.latestSet = 0, nil, false
			return nil
		case "delete:cancel", "back":
			p.deleteConfirm = ""
			p.deleteErr = ""
			return nil
		default:
			return nil
		}
	}
	if p.page == "settings" {
		switch key {
		case "color:unread:change":
			p.options.unreadColor = nextTextColor(p.options.unreadColor)
			return nil
		case "color:read:change":
			p.options.readColor = nextTextColor(p.options.readColor)
			return nil
		case "color:unread:default":
			p.options.unreadColor = defaultTextColor(true)
			return nil
		case "color:read:default":
			p.options.readColor = defaultTextColor(false)
			return nil
		case "showChoice":
			p.options.showChoice, p.options.choiceInside = true, true
			return nil
		case "choice:inside":
			p.options.showChoice, p.options.choiceInside = false, true
			return nil
		case "choice:outside":
			p.options.showChoice, p.options.choiceInside = false, false
			return nil
		case "delete:autosave":
			p.deleteConfirm = "asave"
			p.deleteErr = ""
			return nil
		case "delete:quicksave":
			p.deleteConfirm = "qsave"
			p.deleteErr = ""
			return nil
		}
	}
	if a:=p.partsAlbum;a!=nil {
		if handled,err:=a.action(s,key);handled { return err }
	}
	if p.room != nil && key != "back" {
		return s.sceneAction(key)
	}
	if s.slotPage(key) {
		return nil
	}
	if p.page == "backlog" {
		switch key {
		case "older":
			p.offset = min(p.offset+1, s.reviewMaxOffset())
		case "newer":
			p.offset = max(0, p.offset-1)
		case "back":
			s.openPanel("")
		default:
			if strings.HasPrefix(key, "speak:") {
				n, _ := strconv.Atoi(key[6:])
				row := s.review.line(n)
				s.repeatVoice(row.speaker, row.voice)
			}
		}
		return nil
	}
	if p.dvd != nil {
		return s.dvdAction(key)
	}
	if p.board != nil && s.boardAction(key) {
		return nil
	}
	if p.album != nil && s.albumAction(key) {
		return nil
	}
	if strings.HasPrefix(key, "extra.") {
		key = strings.TrimPrefix(key, "extra.")
	}
	switch key {
	case "bonus", "route.gun", "route.hiro":
		if s.book != nil {
			// 入口自身再次校验解锁条件，防止绕过标题菜单 Enabled 直接调用 panelAction。
			if key == "bonus" && (s.book.cg == 0x42da48 || s.book.cg == 0x4a43b8) && !s.book.bonusEnabled() {
				return nil
			}
			// DVD 标题第 7/8 槽位在 sub_440980 中仅当两组 flag 满足时才切换为命令 0xf/0x10；
			// 锁定槽位（命令 13/14）在原版不会启动脚本。
			if key == "route.gun" && !s.book.gunRoute {
				return nil
			}
			if key == "route.hiro" && !s.book.hiroRoute {
				return nil
			}
			if key == "bonus" && s.book.cg == 0x49aa80 {
				return s.openDVDAlbum()
			}
			file := map[uint32]string{0x42da48: "gun_op", 0x4a43b8: "har001"}[s.book.cg]
			if key == "route.gun" {
				file = "gun_op"
			} else if key == "route.hiro" {
				file = "浩巳ハーレム１"
			}
			if file != "" && s.arcs["scr"] != nil && s.arcs["scr"].Has(file+".scr") {
				t := s.newRestore()
				if err := t.enter(file, false); err != nil {
					return err
				}
				if s.book.cg == 0x42da48 {
					t.selectorBank[3], t.selArr[5] = 2, 2
					if key == "bonus" {
						// 标题「???」附加脚本：engine+0x402c=2 表示回上层标题窗口。
						t.returnTarget = 1
					}
				}
				*s = t
			} else {
				s.openPanel("bonus")
			}
		}
	case "extras", "exit", "music":
		s.openPanel(key)
	case "music-cg", "music-replay":
		if p.page!="music" || s.linkAlbum==nil { return nil }
		from:=p.from
		if s.bgm!=p.previousMusic { s.queue(3,""); s.queue(0,p.previousMusic) }
		dest:="gallery"
		if key=="music-replay" { dest="replay" }
		s.openPanel(dest)
		s.panel.from=from
	case "stop":
		if p.music != nil {
			p.selected = -1
		}
		s.queue(3, "")
	case "clinic":
		s.openPanel("clinic")
	case "event":
		s.openPanel("event")
	case "back":
		switch p.page {
		case "advanced":
			p.page = "settings"
			p.options = s.draftPlayback()
		case "speakers":
			p.page = p.speakerReturn
			if p.page == "" {
				p.page = "advanced"
			}
			p.offset = 0
		case "image":
			p.page = "gallery"
			p.offset = p.selected / 9 * 9
		case "overwrite":
			p.page = "save"
		case "menu", "extras":
			s.openPanel("")
		default:
			if p.page == "music" && s.bgm != p.previousMusic {
				s.queue(3, "")
				s.queue(0, p.previousMusic)
			}
			if p.from == "extras" || p.from == "" {
				s.openPanel(p.from)
			} else {
				s.openPanel("menu")
			}
		}
	case "menu", "load", "save", "settings", "gallery", "title", "replay":
		if err := s.flushProgress(); err != nil {
			return err
		}
		s.openPanel(key)
	case "confirm":
		if p.page == "qsave" || p.page == "qload" {
			save := p.page == "qsave"
			s.openPanel("")
			return s.quick(save)
		}
		if p.page == "exit" {
			s.openPanel("")
			s.queue(3, "")
			s.queue(4, "")
			s.step = core.StepFinished
			s.host("exit")
		} else if p.page == "title" {
			s.returnToTitle()
		} else if p.page == "overwrite" {
			if err := s.Save(uint32(p.selected), ""); err != nil {
				return err
			}
			s.openPanel("")
		}
	case "next", "prev":
		d := 1
		if key == "prev" {
			d = -1
		}
		if p.page == "image" {
			if n := p.adjacent(d); n >= 0 {
				p.selected = n
			}
		} else if p.page == "save" || p.page == "load" {
			g := s.slotGrid()
			span := max(1, g.cols*g.rows)
			pages := s.slotMaxPages(s.slotCount())
			cur := p.offset / span
			cur = max(0, min(pages-1, cur+d))
			p.offset = cur * span
		} else if p.page == "backlog" {
			p.offset = max(0, min(s.reviewMaxOffset(), p.offset+s.reviewPageRows()*d))
		} else {
			p.offset = max(0, p.offset+9*d)
		}
	case "advanced":
		p.page = "advanced"
	case "speakers":
		p.speakerReturn = p.page
		s.changePlayback(key)
	case "unread", "hideVoice", "holdVoice", "choiceStop", "skipVoice", "skipSE", "stopAnimation", "shadow":
		s.changePlayback(key)
	case "apply":
		if err := s.applyOptions(p.draft, p.options); err != nil {
			return err
		}
		s.openPanel("menu")
	default:
		if p.page == "bonus" && strings.HasPrefix(key, "bonus.") {
			return s.startReplay(key[6:], 0)
		}
		if p.page == "settings" && strings.HasPrefix(key, "voice:") {
			s.voicePanelAction(key)
			return nil
		}
		if p.page == "settings" {
			if value := p.options.setting(key); value != nil {
				*value = !*value
				return nil
			}
		}
		if p.page == "settings" && strings.HasPrefix(key, "speakerMute:") {
			label := strings.TrimPrefix(key, "speakerMute:")
			for _, item := range s.dialogItems() {
				if item.Key == key {
					if p.options.muted == nil { p.options.muted = make(map[string]bool) }
					p.options.muted[label] = !p.options.muted[label]
					break
				}
			}
			return nil
		}
		if p.page == "settings" && strings.HasPrefix(key, "cast:") {
			id, err := strconv.Atoi(key[5:])
			if label := s.voices.adv.controls[id]; err == nil && label != "" {
				p.options.muted[label] = !p.options.muted[label]
			}
			return nil
		}
		if p.page == "settings" && strings.HasPrefix(key, "tab:") {
			n, err := strconv.Atoi(key[4:])
			if err == nil && n >= 0 && n < len(s.ui.dialogs) {
				p.tab = n
			}
			return nil
		}
		if p.page == "settings" && strings.HasPrefix(key, "level:") {
			p.options.difficulty = int(key[6] - '0')
			return nil
		}
		if p.page == "advanced" || p.page == "speakers" {
			s.changePlayback(key)
			return nil
		}
		if p.page == "music" && strings.HasPrefix(key, "track:") {
			n, err := strconv.Atoi(key[6:])
			if err == nil && n >= 0 && n < len(p.labels) {
				if p.music != nil {
					if p.selected == n {
						s.queue(3, "")
						p.selected = -1
						return nil
					}
					p.selected = n
				}
				s.queue(0, p.labels[n])
			}
			return nil
		}
		if strings.HasPrefix(key, "cell:") {
			n, err := strconv.Atoi(key[5:])
			if err != nil {
				return err
			}
			p.selected = n
			switch p.page {
			case "event", "replay", "clinic":
				return s.startReplay(p.images[n].Name, p.images[n].ID)
			case "load":
				_, err = s.Load(uint32(n))
				return err
			case "save":
				if p.slots[n].Exists {
					p.page = "overwrite"
					return nil
				}
				if err = s.Save(uint32(n), ""); err != nil {
					return err
				}
				s.openPanel("")
			case "gallery":
				p.page = "image"
			}
		} else if p.page == "settings" && len(key) > 1 {
			i := int(key[len(key)-1] - '0')
			if i > 2 {
				return nil
			}
			v := max(-4000, p.draft.db[i])
			switch key[:len(key)-1] {
			case "switch", "mute":
				p.draft.disabled[i] = !p.draft.disabled[i]
				return nil
			case "minus":
				v -= 50
			case "plus":
				v += 50
			default:
				return nil
			}
			if v <= -4000 {
				v = -10000
			}
			p.draft.db[i] = min(0, v)
		}
	}
	return nil
}

// 绘制和命中都取同一个矩形。鉴赏不借用剧情层，关闭时无需重读脚本或恢复 PC。
func (s *Session) drawMenu(items []core.TitleMenuItem) {
	if s.world != nil && s.panel.page == "" {
		s.drawWorld()
		return
	}
	if s.town != nil && s.panel.page == "" {
		s.drawClinicMap()
		return
	}
	if a:=s.panel.partsAlbum;a!=nil {
		if s.panel.page=="image" {
			s.frame.Clear(0xff000000)
			s.drawCG(s.panel.images[s.panel.selected],0,0,s.info.Width,s.info.Height,false)
		} else {
			s.frame.Blit(a.base,0,0)
			if v:=a.hover[s.focus];v!=nil { s.stamp(v,v.OffsetX,v.OffsetY,256) }
		}
		return
	}
	if room := s.panel.room; room != nil && room.base != nil {
		s.frame.Blit(room.base, 0, 0)
		if v := room.hover[s.focus]; v != nil {
			s.stamp(v, v.OffsetX, v.OffsetY, 256)
		}
		return
	}
	if s.panel.music != nil {
		s.drawMusic()
		return
	}
	if s.panel.page == "" && s.campusModalActive() {
		s.drawCampusWindow()
		return
	}
	if s.panel.page == "" && s.protagonists != nil {
		s.drawProtagonists(items)
		return
	}
	if s.focusRound.active {
		return
	}
	switch s.panel.page {
	case "save", "load":
		s.drawSlots(items)
		return
	case "backlog":
		s.drawReview(items)
		return
	}
	if s.panel.dvd != nil {
		s.drawDVDAlbum()
		return
	}
	if s.panel.board != nil {
		s.drawBoard()
		return
	}
	if s.panel.album != nil {
		s.drawAlbum()
		return
	}
	if s.commandWindow() {
		s.drawCommands(items)
		return
	}
	if s.nativeDialog() {
		s.drawDialog()
		return
	}
	p := &s.panel
	if p.page != "" && p.page != "extras" {
		s.frame.Clear(0xff101828)
		if b := p.background; b != nil && p.page != "image" {
			s.stamp(b, b.OffsetX, b.OffsetY, 256)
		}
		if p.page == "image" {
			s.drawCG(p.images[p.selected], 0, 0, s.info.Width, s.info.Height, false)
		}
	}
	choices := s.choiceArt()
	if choices {
		s.drawChoiceBox(len(items))
	}
	for i, r := range items {
		if s.drawCampus(i) {
			continue
		}
		x, y, w, h := int(r.X), int(r.Y), int(r.Width), int(r.Height)
		if s.drawTool(r) {
			continue
		}
		if m := s.buttonArt(r.Key); m != nil {
			s.stamp(m, x, y, 256)
			continue
		}
		if choices && h > 0 {
			im := s.ui.choice
			if s.focus == r.Key && s.ui.highlight != nil {
				im = s.ui.highlight
			}
			if im == nil {
				im = s.ui.highlight
			}
			if im != nil {
				if im.Height > h {
					scaled := (&gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}).Scale(w, h, true)
					s.frame.Blend(scaled, x, y, 256)
				} else {
					s.stamp(im, x, y, 256)
				}
			}
			continue
		}
		color := uint32(0xff25344b)
		if s.focus == r.Key {
			color = 0xff416188
		}
		if !r.Enabled {
			color = 0xff1a2334
		}
		if p.page == "gallery" && strings.HasPrefix(r.Key, "locked:") {
			s.frame.FillRect(x, y, w, h, 0xff171820)
			if s.ui.locked != nil {
				im := s.ui.locked
				s.stamp(im, x+(w-im.Width)/2, y+(h-im.Height)/2, 256)
			}
			continue
		}
		if (p.page != "gallery" && p.page != "replay" && p.page != "event") || p.background == nil || !strings.HasPrefix(r.Key, "cell:") {
			s.frame.FillRect(x, y, w, h, color)
		}
		if p.page == "gallery" && strings.HasPrefix(r.Key, "cell:") {
			n, _ := strconv.Atoi(r.Key[5:])
			s.drawCG(p.images[n], x, y, w, h, true)
		}
	}
}

func (s *Session) hasPlate(key string) bool {
	return s.step == core.StepAwaitTitle && (s.panel.page == "" || s.panel.page == "extras") && s.ui.buttons[key] != nil
}

// returnToTitle 复用 Start 保留 catalog/profile/语音设置与全局 flag，重建干净标题会话。
func (s *Session) returnToTitle() {
	// Start 会清空音频队列。先保留已交给宿主的循环声道，重建后再发停止事件。
	music, voice, ambience := s.bgm, s.voice, s.loopEffect
	s.Start(0)
	s.bgm, s.voice, s.loopEffect = music, voice, ambience
	s.queue(3, "")
	s.queue(4, "")
	s.setLoopEffect("")
	s.movie = ""
	s.stack = nil
	s.options, s.routes, s.world = nil, nil, nil
	s.returnTarget = 0
	s.step = core.StepAwaitTitle
	s.dirty = true
}
