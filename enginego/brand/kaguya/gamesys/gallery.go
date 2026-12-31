package gamesys

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

func (s *Session) galleryGroups() []eventGroup {
	if s.menu.kind == "scene" {
		return s.progress.replay
	}
	return s.progress.cg
}

func (s *Session) buildGallery() {
	m := &s.menu
	mode, backdrop, target := "cg", "cg", "scene"
	if m.kind == "scene" {
		mode, backdrop, target = "ev", "event", "visual"
	}
	bg := s.firstArt("cg_event/mode_"+backdrop+"_bg", "cg_event/menu_"+m.kind+"_bg", "cg_event/menu_"+backdrop+"_bg")
	if s.progress.product == "old-splash" {
		bg = "cg_event/mode_"+mode+s.legacyGroup(m.group)
	}
	s.menuButton("", bg)
	groups := s.galleryGroups()
	// 人物装饰图可延伸到右下角。导航最后绘制，使按钮与命中顺序一致。
	defer func() {
		s.legacyMenuBack("cg_event/menu_"+mode+"_gotitle","cg_event/menu_gotitle")
		other := "event"
		if target == "visual" {
			other = "cg"
		}
		s.menuButton(target, s.firstArt("cg_event/menu_go"+target, "cg_event/menu_go"+other))
	}()
	if len(groups) == 0 {
		return
	}
	m.group = max(0, min(m.group, len(groups)-1))
	portrait := 0
	if !s.archives["parts"].Has("cg_event/menu_chara_01_0.prs") {
		portrait++
	}
	if mode == "ev" {
		portrait++
	}
	if img, err := s.readPicture(fmt.Sprintf("cg_event/menu_chara_%02d_%d", m.group+1, portrait), "parts"); err == nil {
		m.add("", []tile{menuImage(img)})
	}
	total, seen := 0, 0
	for i, group := range groups {
		key := "group:"+strconv.Itoa(i)
		name := s.firstArt(fmt.Sprintf("cg_event/menu_%s_chara_sel_%02d", mode, i+1),fmt.Sprintf("cg_event/menu_chara_sel_%02d",i+1))
		if suffix := s.legacyGroup(i); suffix != "" {
			name = "cg_event/menu_chara_sel"+suffix
		}
		if len(groups) > 1 || !isLegacyBoard(s.progress.product) {
			button := s.menuButton(key, name)
			button.selected = m.group == i
		}
		for _, slot := range group.Slots {
			for _, event := range slot.Events {
				total++
				if event.Unlocked {
					seen++
				}
			}
		}
	}
	if total != 0 && !s.galleryDigits(seen*100/total, mode) {
		x,y,size := 185, 700, 34
		if s.progress.product == "old-train" {
			x, y, size = 92, 588, 38
		} else if s.progress.product == "old-super" {
			x, y, size = 83, 511, 23
		} else if s.info.Width == 800 {
			x, y, size = 54, 534, 20
		} else if s.progress.product == "KA-0089" {
			x,y,size = 85,587,30
		} else if s.env.dorm {
			x,y,size = 201, 686, 58
		}
		if s.progress.product == "old-train" {
			// 这一版只有背景上的百分号，数字由文字层右对齐。
			digits := strconv.Itoa(seen*100/total)
			m.text(digits, x+(3-len(digits))*23, y, 78, size, 0xffffffff)
		} else {
			m.text(fmt.Sprintf("%3d", seen*100/total), x, min(y,s.info.Height-18), 180, size, 0xffffffff)
		}
	}
	slots := groups[m.group].Slots
	columns, rows, left, top, pitchX, pitchY := 3, 4, 306, 134, 164, 122
	// The old SceneCgEvent tables store cell origins, not thumbnail
	// offsets. Paging must use the same grid as display and input.
	switch s.progress.product {
	case "old-mini":
		left,top,pitchX,pitchY = 231,155,165,102
	case "old-super":
		columns,left,top,pitchX,pitchY = 4,187,188,119,89
	case "old-kiriya","old-train","old-ward":
		columns,rows,left,top,pitchX,pitchY = 6,5,162,82,99,91
	case "old-splash":
		columns,rows,left,top,pitchX,pitchY = 5,4,160,114,98,90
	case "old-quartet":
		columns,rows,left,top,pitchX,pitchY = 5,4,146,111,99,92
	case "old-maid","old-koki","old-eren","old-osakon":
		columns,rows,left,top,pitchX,pitchY = 6,5,151,100,90,85
	case "KA-065":
		columns,left,top,pitchX,pitchY = 4,223,153,120,90
	case "KA-0071", "KA-0075", "KA-0079", "KA-0083", "KA-0087":
		columns,left,top,pitchX,pitchY = 4,199,140,120,90
	case "KA-0073":
		left,top,pitchX,pitchY = 268,137,167,100
	case "KA-0081":
		left,top,pitchX,pitchY = 343,109,191,117
	case "KA-0085":
		left,top,pitchX,pitchY = 276,107,166,109
	case "KA-0098","KA-0101":
		columns,left,top,pitchX,pitchY = 4,326,171,152,111
	case "KA-0102":
		columns,left,top,pitchX,pitchY = 4,207,168,152,111
	case "KA-0099","KA-0095":
		columns,left,top,pitchX,pitchY = 4,179,167,152,111
	case "KA-0089":
		left,top,pitchX,pitchY = 258,97,170,115
	case "KA-0093":
		columns,left,top,pitchX,pitchY = 4,310,86,120,115
	}
	galleryPageSize := columns*rows
	pages := (len(slots)+galleryPageSize-1)/galleryPageSize
	m.page = max(0, min(m.page, pages-1))
	for i := range pages {
		if pages == 1 && isLegacyBoard(s.progress.product) && s.info.Width == 800 {
			break
		}
		name := s.firstArt(fmt.Sprintf("cg_event/menu_%s_p%02d", mode,i+1), fmt.Sprintf("cg_event/menu_%s_p%02d",backdrop,i+1), fmt.Sprintf("cg_event/menu_p%02d",i+1))
		c := s.menuButton("page:"+strconv.Itoa(i),name)
		c.selected = i == m.page
	}
	cursor, locked := "menu_cursor", "menu_notseen"
	if s.classicControls() {
		locked = "notseen"
	} else if s.env.dorm {
		cursor, locked = "menu_"+mode+"_cursor", "menu_"+mode+"_notseen"
	}
	highlight := s.menuArt(s.firstArt("cg_event/"+cursor,"cg_event/menu_"+mode+"_cursor","cg_event/menu_cg_sel"))
	if !s.archives["parts"].Has("sum/"+locked+".prs") {
		locked = "notseen"
		if !s.archives["parts"].Has("sum/"+locked+".prs") {
			locked = "menu_"+mode+"_notseen"
			if mode == "ev" && !s.archives["parts"].Has("sum/"+locked+".prs") {
				locked = "menu_cg_notseen"
			}
		}
	}
	start := m.page*galleryPageSize
	for i, slot := range slots[start:min(len(slots), start+galleryPageSize)] {
		available := 0
		for _, event := range slot.Events {
			if event.Unlocked {
				available++
			}
		}
		name := slot.Name
		if available == 0 {
			name = locked
		}
		art := m.art[name]
		if art == nil {
			img, err := s.readPicture(s.legacyThumbnail(name), "parts")
			if err != nil {
				continue
			}
			art = []tile{menuImage(img)}
			m.art[name] = art
		}
		x,y := left+(i%columns)*pitchX, top+(i/columns)*pitchY
		if s.progress.product == "KA-0089" && i == 0 {
			x = 256
		}
		if s.env.dorm {
			x,y = 359+(i%3)*153, 156+(i/3)*112
		}
		m.add("", positioned(art,x,y))
		c := m.add("entry:"+strconv.Itoa(start+i), []tile{{},positioned(highlight,x,y)[0]})
		c.bounds = image.Rect(x,y,x+highlight[0].rect.Dx(),y+highlight[0].rect.Dy())
		c.disabled = available == 0
		if mode == "cg" {
			m.text(fmt.Sprintf("%02d/%02d", available, len(slot.Events)), x+max(0,(highlight[0].rect.Dx()-58)/2),y+min(pitchY-4,highlight[0].rect.Dy()+19),95,17,0xffffffff)
		}
	}
}

func (s *Session) rebuildGallery() (core.Step,error) {
	m := &s.menu
	m.controls, m.runs, m.err = nil,nil,nil
	// Keep the common atlas art. Variable thumbnails are scoped to one page.
	for name := range m.art {
		if !strings.HasPrefix(name, "cg_event/") {
			delete(m.art,name)
		}
	}
	s.buildGallery()
	s.dirty = true
	return s.step,m.err
}

func (s *Session) buildMusic() {
	s.menuButton("", s.firstArt("music/menu_sound_bg","music/mode_music"))
	s.legacyMenuBack("music/menu_sound_back","music/menu_back")
	s.menuButton("stop", s.firstArt("music/menu_sound_stop","music/mode_music_stop"))
	archive := s.archives["bgm"]
	if archive == nil {
		return
	}
	// End credits and incidental tracks can exist without a track button.
	// The number of available track buttons depends on the release.
	for i, track := range archive.Names() {
		if len(track) < 3 || !strings.HasSuffix(track,".ogg") {
			continue
		}
		n := musicTrackNumber(s.progress.product, track)
		button := fmt.Sprintf("music/menu_sound_m%02d", n)
		if isLegacyBoard(s.progress.product) {
			n, button = s.legacyTrack(track, i)
		}
		if n < 1 || !s.archives["parts"].Has(button+".ap3") && !s.archives["parts"].Has(button+".prs") {
			continue
		}
		name := strings.TrimSuffix(track,".ogg")
		c := s.menuButton("track:"+name, button)
		c.selected = name == s.bgm
	}
}

func (s *Session) selectGallery(key string) (core.Step,error) {
	m := &s.menu
	switch key {
	case "visual","scene":
		return s.openMenu(key)
	case "stop":
		s.stopBGM()
	case "previous":
		return s.showVariant(m.variant-1)
	case "next":
		return s.showVariant(m.variant+1)
	}
	action, value, _ := strings.Cut(key,":")
	if action == "track" || key == "stop" {
		if err := s.startBGM(value); err != nil {
			return s.step,err
		}
		for i := range m.controls {
			m.controls[i].selected = m.controls[i].key == "track:"+value
		}
		return s.step,nil
	}
	index, err := strconv.Atoi(value)
	if err != nil || index < 0 {
		return s.step,nil
	}
	switch action {
	case "group":
		m.group, m.page = index, 0
		return s.rebuildGallery()
	case "page":
		m.page = index
		return s.rebuildGallery()
	case "entry":
		groups := s.galleryGroups()
		if m.group >= len(groups) || index >= len(groups[m.group].Slots) {
			return s.step,nil
		}
		m.cg = nil
		for _, event := range groups[m.group].Slots[index].Events {
			if !event.Unlocked {
				continue
			}
			if m.kind == "scene" {
				return s.startReplay(event.Name)
			}
			m.cg = append(m.cg,event.Name)
		}
		if len(m.cg) != 0 {
			return s.showVariant(0)
		}
	}
	return s.step,nil
}

func (s *Session) showVariant(index int) (core.Step,error) {
	m := &s.menu
	if index < 0 || index >= len(m.cg) {
		return s.menuBack()
	}
	img, err := s.readPicture(m.cg[index], "cg_","cgw")
	if err != nil {
		return s.step,err
	}
	m.kind, m.variant = "picture", index
	m.controls, m.runs = nil,nil
	m.add("", []tile{menuImage(img)})
	w,h := s.info.Width,s.info.Height
	m.add("close", []tile{{}}).bounds = image.Rect(w-110,0,w,90)
	m.add("previous", []tile{{}}).bounds = image.Rect(0,0,w/4,h)
	m.add("next", []tile{{}}).bounds = image.Rect(w/4,0,w,h)
	s.dirty = true
	return s.step,nil
}

// In KA-0115 and KA-0120 result occupies slot 0. The replay branch
// reads slot 1 instead. Resolve by the same value.tbl used by native saves
// so choice results cannot turn replay mode off mid-scene.
func (s *Session) replayFlag() int32 {
	if index := slices.Index(s.progress.names, "kaisou_fg"); index >= 0 {
		return int32(index)
	}
	return 0
}

func (s *Session) startReplay(name string) (core.Step,error) {
	prev := s.menu
	s.resetMenu()
	s.menu.replaying = true
	s.menu.replayGroup, s.menu.replayPage = prev.group, prev.page
	s.resetScript()
	clear(s.variables)
	// The script tests kaisou_fg itself and jumps to its replay entry.
	// Entering at a guessed dialogue offset skips the scene's initialization.
	s.variables[s.replayFlag()] = 1
	if err := s.loadScript(name+".scr"); err != nil {
		s.menu = prev
		return s.step,err
	}
	s.stopBGM()
	s.resetVisual()
	s.step, s.showWindow = core.StepContinue,true
	return s.Run(4096)
}

func (s *Session) finishReplay() error {
	group,page := s.menu.replayGroup,s.menu.replayPage
	if _, err := s.Start(0); err != nil {
		return err
	}
	s.menu = gameMenu{kind:"scene", group:group, page:page, art:make(map[string][]tile)}
	s.buildGallery()
	return s.menu.err
}

// WFL1 filenames are not always numbered. These two SoundMode tables
// explicitly bind each button to a file, independently of archive order.
var namedMusicTracks = map[string]map[string]int{
	"KA-065": {
		"楽しい夏休み！.ogg": 1,
		"真夏の昼.ogg": 2,
		"今日は何してあそぶ？.ogg": 3,
		"あとは寝るだけ.ogg": 4,
		"不安な夜.ogg": 5,
		"ぼうそうちゅうい！.ogg": 6,
		"目が回る～.ogg": 7,
		"初めての恋.ogg": 8,
		"高まる想い.ogg": 9,
		"愛しあう二人.ogg": 10,
		"アブノーマルなエッチ.ogg": 11,
		"勝負しようよ.ogg": 12,
		"子供の時の思い出.ogg": 13,
		"また明日.ogg": 14,
		"南海のテーマ.ogg": 15,
		"蓬のテーマ.ogg": 16,
		"刹那のテーマ.ogg": 17,
		"ひかりのテーマ.ogg": 18,
	},
	"KA-0073": {
		"タイトル.ogg": 1,
		"日常（普通）.ogg": 2,
		"日常（焦り）.ogg": 3,
		"練習.ogg": 4,
		"特訓時.ogg": 5,
		"闇バレー.ogg": 6,
		"恥辱.ogg": 7,
		"調教.ogg": 8,
		"快楽堕ち.ogg": 9,
		"スタッフロール.ogg": 19,
		"悲しい.ogg": 10,
		"不安.ogg": 11,
		"陰謀.ogg": 12,
		"美香のテーマ.ogg": 13,
		"菜摘のテーマ.ogg": 14,
		"茉希のテーマ.ogg": 15,
		"成実のテーマ.ogg": 16,
		"智子のテーマ.ogg": 17,
		"遥のテーマ.ogg": 18,
	},
}

func musicTrackNumber(product, file string) int {
	if named := namedMusicTracks[product]; named != nil {
		return named[file]
	}
	// Normalize only the two button digits. Audio requests must use
	// the original archive key, including full-width punctuation.
	n := 0
	count := 0
	for _, r := range file {
		if r >= '０' && r <= '９' {
			r = '0' + r - '０'
		}
		if r < '0' || r > '9' {
			break
		}
		n = 10*n + int(r-'0')
		count++
		if count == 2 {
			return n
		}
	}
	return 0
}
