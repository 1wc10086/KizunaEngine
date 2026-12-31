package session

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type cgVariant struct {
	name             string
	index            uint32
	start, frames    int
	difference, gore bool
	scrollX, scrollY galleryAxis
}
type galleryAxis struct{ tiles, direction, period, wait int }
type galleryScene struct {
	project       uint32
	script, thumb string
	films         []int32
	hidden        uint32
}
type gallerySong struct {
	label, locked, name, variable, duration string
	number                                  int
}
type galleryMovie struct {
	number      int
	title, path string
}
type galleryState struct {
	albums             [][][]cgVariant
	scenes             [][]galleryScene
	sceneNames         []string
	songs              []gallerySong
	movies             []galleryMovie
	song               int
	mode               rt.RuntimeMode
	group, page, index int
	keys               []uint32
	revision           uint64
	musicPlaying       bool
	musicPaused        bool
	musicVolume        int
	animeBuffer        int
}

func (s *Session) openGallery() {
	if s.gallery == nil {
		s.gallery = s.loadGallery()
	}
	s.showGallery(rt.ModeOmake, 0, 0, 0)
}

func (s *Session) loadGallery() *galleryState {
	g := &galleryState{song: -1, musicVolume: 100}
	gameFields := s.uiFields("game")
	if textlayout.Number(gameFields, "animeEffectEnable", 0) != 0 {
		g.animeBuffer = textlayout.Clamp(textlayout.Number(gameFields, "animeBufferMax", 60), 1, 16384)
	}
	for i := 1; i <= 80; i++ {
		names := s.engine.GalleryList("spt", fmt.Sprintf("cglist%02d.xtx", i), true)
		if len(names) == 0 {
			break
		}
		var album [][]cgVariant
		for j, name := range names {
			cg := parseGalleryCG(name, uint32(j), s.decodeGameText)
			if !cg.difference || len(album) == 0 {
				album = append(album, nil)
			}
			k := len(album) - 1
			album[k] = append(album[k], cg)
		}
		g.albums = append(g.albums, album)
	}
	g.scenes = decodeGalleryScenes(s.engine.GalleryData(), s.engine.GalleryList("spt", "project.xtx", false))
	group, index := -1, 0
	for i := range g.scenes {
		g.sceneNames = append(g.sceneNames, "回想 "+panelIndex(i))
	}
	for _, token := range s.engine.GalleryList("nya", "sceneVoice.xtx", false) {
		if strings.HasPrefix(token, "[") {
			group++
			index = 0
			if group < len(g.sceneNames) {
				g.sceneNames[group] = s.decodeGameText(strings.Trim(token, "[]"))
			}
		} else if strings.HasPrefix(token, "@") && group >= 0 && group < len(g.scenes) && index < len(g.scenes[group]) {
			g.scenes[group][index].thumb = strings.TrimPrefix(token, "@")
			index++
		} else if strings.HasPrefix(token, "#") && group >= 0 && group < len(g.scenes) && index > 0 && index <= len(g.scenes[group]) {
			layer, err := strconv.Atoi(strings.TrimPrefix(token, "#"))
			if err == nil && layer >= 0 && layer < 32 {
				g.scenes[group][index-1].hidden |= 1 << uint(layer)
			}
		}
	}
	rows := s.engine.GalleryList("nya", "listenBGMlist.xtx", false)
	for i := 0; i+7 < len(rows); i += 8 {
		number, _ := strconv.Atoi(rows[i+5])
		minute, _ := strconv.Atoi(rows[i+2])
		second, _ := strconv.Atoi(rows[i+3])
		if number <= 0 && rows[i+5] != "*" && s.audio != nil {
			if a, err := s.audio.ensureAssets(); err == nil {
				number = a.BgmNumber(rows[i+1])
			}
		}
		g.songs = append(g.songs, gallerySong{label: s.decodeGameText(rows[i]), name: rows[i+1],
			locked: s.decodeGameText(rows[i+4]), variable: rows[i+6], number: number, duration: fmt.Sprintf("%02d:%02d", minute, second)})
	}
	movieCfg := s.uiFields("selectmovie")
	if textlayout.Number(movieCfg, "UseOpeningMovie", 0) != 0 {
		if path, ok := s.findMovie(textlayout.Value(s.uiFields("printmovie"), "movieFileName", "")); ok {
			g.movies = append(g.movies, galleryMovie{title: "开场动画", path: path})
		}
	}
	rows = s.engine.GalleryList("spt", "movielist.xtx", false)
	for i := 0; i+1 < len(rows); i += 2 {
		path, _ := s.findMovie(rows[i])
		g.movies = append(g.movies, galleryMovie{number: i/2 + 1, title: s.decodeGameText(rows[i+1]), path: path})
	}
	return g
}

func parseGalleryCG(name string, index uint32, decode func(string) string) cgVariant {
	variant := cgVariant{index: index}
	variant.gore = strings.HasPrefix(name, "*")
	name = strings.TrimPrefix(name, "*")
	variant.difference = strings.HasPrefix(name, "@")
	name = strings.TrimPrefix(name, "@")
	name = strings.TrimPrefix(name, "!")
	if strings.HasPrefix(name, "#") {
		head, tail, ok := strings.Cut(name[1:], "/")
		if ok {
			first, count, split := strings.Cut(head, ",")
			start, a := strconv.Atoi(first)
			frames, b := strconv.Atoi(count)
			if split && a == nil && b == nil && start >= 0 && start <= 1<<30 && frames > 0 && frames <= 16384 {
				variant.start, variant.frames = start, frames
			}
			name = tail
		}
	}
	if strings.HasPrefix(name, "[") {
		if spec, tail, ok := strings.Cut(name[1:], "]"); ok {
			variant.scrollX, variant.scrollY = parseGalleryScroll(decode(spec))
			name = tail
		}
	}
	variant.name = strings.TrimSuffix(name, ".dwq")
	return variant
}

func parseGalleryScroll(spec string) (galleryAxis, galleryAxis) {
	var axes [2]galleryAxis
	for i := range axes {
		axes[i] = galleryAxis{tiles: 1, wait: -1}
	}
	active, field := -1, 0
	value := -1
	flush := func() {
		if active >= 0 && value >= 0 {
			a := &axes[active]
			switch field {
			case 0:
				a.tiles = textlayout.Clamp(value, 1, 32)
			case 1:
				a.period = max(1, value)
			case 2:
				a.wait = value
			}
		}
		value = -1
	}
	for _, r := range spec {
		if r >= '0' && r <= '9' {
			value = min(100000, max(value, 0)*10+int(r-'0'))
			continue
		}
		flush()
		switch r {
		case '<', '←':
			active, field = 0, 0
			axes[0].direction = -1
		case '>', '→':
			active, field = 0, 0
			axes[0].direction = 1
		case '^', '↑':
			active, field = 1, 0
			axes[1].direction = -1
		case '|', '↓':
			active, field = 1, 0
			axes[1].direction = 1
		case ':':
			field = 1
		case '_':
			field = 2
		}
	}
	flush()
	return axes[0], axes[1]
}

func decodeGalleryScenes(data string, projects []string) [][]galleryScene {
	if len(data) < 8 || len(data) > 1<<20 || len(data)%4 != 0 {
		return nil
	}
	bytes := []byte(data)
	head := binary.LittleEndian.Uint32(bytes)
	if head != uint32(len(bytes)) && head != 0 {
		return nil
	}
	at := 4
	take := func() (uint32, bool) {
		if at+4 > len(bytes) {
			return 0, false
		}
		v := binary.LittleEndian.Uint32(bytes[at:])
		at += 4
		return v, true
	}
	groups, _ := take()
	if groups > 80 {
		return nil
	}
	out := make([][]galleryScene, groups)
	for i := range out {
		count, ok := take()
		if !ok || count > 4096 {
			return nil
		}
		for range count {
			raw, ok := take()
			if !ok {
				return nil
			}
			id := int64(int32(raw))
			if id < 0 {
				id = -id
			}
			films, ok := take()
			if !ok || id >= int64(len(projects)) || films == 0 || films > 4096 || int(films)*4 > len(bytes)-at {
				return nil
			}
			row := galleryScene{project: uint32(id), script: projects[id], films: make([]int32, films)}
			for j := range row.films {
				raw, _ := take()
				film := int32(raw)
				if film == 0 || film < -65536 || film > 65536 {
					return nil
				}
				row.films[j] = film
			}
			out[i] = append(out[i], row)
		}
	}
	if at != len(bytes) {
		return nil
	}
	return out
}

func (g *galleryState) unlocked(kind rt.GalleryKind, group int, index uint32) bool {
	_, ok := slices.BinarySearch(g.keys, game.GalleryKey(kind, uint32(group), index))
	return ok
}
func (g *galleryState) cgUnlocked(group, block int) []cgVariant {
	var list []cgVariant
	for _, image := range g.albums[group][block] {
		if g.unlocked(rt.GalleryCg, group, image.index) {
			list = append(list, image)
		}
	}
	return list
}
func (g *galleryState) sceneUnlocked(scene galleryScene) bool {
	for _, film := range scene.films {
		if film > 0 && !g.unlocked(rt.GalleryFilm, int(scene.project), uint32(film-1)) {
			return false
		}
	}
	return true
}

func (s *Session) showGallery(mode rt.RuntimeMode, group, page, index int) {
	g := s.gallery
	ctx := s.engine.Runtime()
	if g.keys == nil || g.revision != ctx.GalleryRevision() {
		g.keys = ctx.SnapshotGallery()
		g.revision = ctx.GalleryRevision()
	}
	prev := g.mode
	g.mode, g.group, g.page, g.index = mode, group, page, index
	name := rt.SystemModeName(mode)
	defaults := map[rt.RuntimeMode]string{rt.ModeOmake: "title_bg2", rt.ModeSelectCg: "cg_bg", rt.ModeSelectScene: "scene_bg",
		rt.ModeSelectCgCharacter: "cgm_bg", rt.ModeSelectSceneCharacter: "scenem_bg", rt.ModeListenBgm: "bgm_bg", rt.ModeSelectMovie: "movie_bg"}
	f := s.uiFields(name)
	p := s.panel
	if p == nil || prev != mode || p.mode != mode {
		if mode == rt.ModeListenBgm && prev != mode {
			g.musicVolume = textlayout.Clamp(int(ctx.GetSystemParameter(rt.ParamMusicVolume)), 0, 100)
		}
		p = s.newPanel(mode, f, defaults[mode])
		s.openPanel(p)
		if prev == rt.ModeListenBgm && mode != rt.ModeListenBgm {
			g.song = -1
			g.musicPlaying = false
			g.musicPaused = false
			s.stopTitleBGM = true
		}
		if number := textlayout.Number(f, "bgmNumber", 0); number > 0 && p.layer != nil {
			p.layer.MenuMusic(number, textlayout.Number(f, "bgmLoop", 0), textlayout.Number(f, "bgmVolume", 0), textlayout.Number(f, "bgmFadeInTime", -1))
		}
	} else {
		p.controls, p.runs = p.controls[:0], p.runs[:0]
		p.revision++
	}
	p.back = func() { s.showGallery(rt.ModeOmake, 0, 0, 0) }
	switch mode {
	case rt.ModeOmake:
		s.galleryHome(p)
	case rt.ModeSelectCgCharacter, rt.ModeSelectSceneCharacter:
		count := len(g.albums)
		next := rt.ModeSelectCg
		if mode == rt.ModeSelectSceneCharacter {
			count = len(g.scenes)
			next = rt.ModeSelectScene
		}
		for i := 0; i < count; i++ {
			k := i
			label := "CG " + panelIndex(i)
			if mode == rt.ModeSelectSceneCharacter {
				label = g.sceneNames[i]
			}
			tag := "menu1Button" + panelIndex(i)
			p.controls = append(p.controls, s.panelButton(f, tag, label, render.Rect{X: 40 + i%3*220, Y: 90 + i/3*70, Width: 200, Height: 55},
				func() { s.showGallery(next, k, 0, 0) }))
		}
	case rt.ModeSelectCg, rt.ModeSelectScene, rt.ModeSelectMovie:
		s.galleryGrid(p)
	case rt.ModePrintCg:
		s.galleryImage(p)
	case rt.ModeListenBgm:
		s.galleryMusic(p)
	}
	if mode != rt.ModeOmake {
		p.controls = append(p.controls, s.panelBackButton(p))
	}
}

func (s *Session) galleryHome(p *gamePanel) {
	g := s.gallery
	cg, scene := rt.ModeSelectCg, rt.ModeSelectScene
	n := textlayout.Number
	if len(g.albums) > 1 && n(p.config, "autoCGCharaFlag", 0) == 0 {
		cg = rt.ModeSelectCgCharacter
	}
	if len(g.scenes) > 1 && n(p.config, "autoSceneCharaFlag", 0) == 0 {
		scene = rt.ModeSelectSceneCharacter
	}
	basic := textlayout.Clamp(n(p.config, "basicButtonNumber", 4), 4, 64)
	for i, row := range []struct {
		label     string
		mode      rt.RuntimeMode
		available bool
	}{
		{"CG 鉴赏", cg, len(g.albums) > 0 && n(p.config, "cgModeExistFlag", 1) != 0},
		{"场景回想", scene, len(g.scenes) > 0 && n(p.config, "sceneModeExistFlag", 1) != 0},
		{"音乐鉴赏", rt.ModeListenBgm, len(g.songs) > 0 && n(p.config, "bgmModeExistFlag", 1) != 0},
		{"返回标题", rt.ModeTitle, true},
		{"动画鉴赏", rt.ModeSelectMovie, len(g.movies) > 0 && n(p.config, "movieModeExistFlag", 0) != 0},
	} {
		tag := "menu1Button" + panelIndex(i)
		if row.mode == rt.ModeTitle && textlayout.Value(p.config, tag+"FileName", "") == "" {
			p.controls = append(p.controls, s.panelBackButton(p))
			continue
		}
		if i >= basic || n(p.config, tag+"ExistFlag", 1) == 0 || i == 4 && !row.available {
			continue
		}
		var action func()
		if row.available && n(p.config, tag+"EnableFlag", 1) != 0 {
			action = func() {
				if row.mode == rt.ModeTitle {
					s.panelBack()
				} else {
					s.leavePanel(func() { s.showGallery(row.mode, 0, 0, 0) })
				}
			}
		}
		x, y := s.info.Width*(i*2+1)/10, s.info.Height/2
		if row.mode == rt.ModeTitle {
			x, y = s.info.Width*4/10, s.info.Height*3/4
		}
		p.controls = append(p.controls, s.panelButtonWithDefaults(p.config, tag, "menu1Button1", row.label,
			render.Rect{X: x, Y: y, Width: 216, Height: 52}, action))
	}
	p.back = func() {
		s.closePanel()
		if s.title != nil {
			s.prepareTitleEntrance()
			s.configureTitleBackground()
		}
	}
	s.appendGalleryModes(p, basic)
	s.appendMiniEntries(p, "omake")
}

func (s *Session) appendGalleryModes(p *gamePanel, basic int) {
	f := p.config
	n, v := textlayout.Number, textlayout.Value
	modes := textlayout.Clamp(n(f, "extModeNumber", 0), 0, 32)
	extra, variant := 0, 0
	if modes != 0 {
		extra = textlayout.Clamp(n(f, "extButtonNumber", 1), 0, 64)
		variant = int(s.engine.NamedVariable(v(f, "extModeCheckVarName", ""), false, 0))
		if variant < 0 || variant > modes {
			variant = 0
		}
	}
	builtIn := min(5, basic)
	dx, dy := n(f, "menuNextX", 0), n(f, "menuNextY", n(f, "menu1Button1SizeY", 16))
	box := render.Rect{Width: 216, Height: 52}
	previous := ""
	for i := 0; i < basic+extra; i++ {
		tag := "menu1Button" + panelIndex(i)
		if i > 0 {
			box.X, box.Y = box.X+dx, box.Y+dy
		}
		box.X, box.Y = n(f, tag+"PrintX", box.X), n(f, tag+"PrintY", box.Y)
		box.Width, box.Height = n(f, tag+"SizeX", box.Width), n(f, tag+"SizeY", box.Height)
		fallback := previous
		if v(f, tag+"FileName", "") != "" {
			previous = tag
		}
		if i < builtIn {
			continue
		}
		target := n(f, "basicButtonSpecialMode"+panelIndex(i), -1)
		if i >= basic {
			target = n(f, "extButtonSpecialMode"+panelIndex(i-basic), -1)
		}
		if target <= 0 || target > int(rt.ModePrintParty) {
			continue
		}
		exists := n(f, tag+"ExistFlag", flag(i < basic)) != 0
		enabled := n(f, tag+"EnableFlag", flag(exists)) != 0
		bounds := box
		for mode := 1; mode <= variant; mode++ {
			base := tag
			tag = "menu" + panelIndex(mode) + "Button" + panelIndex(i)
			exists = n(f, tag+"ExistFlag", flag(exists || i >= basic && mode == 1)) != 0
			enabled = n(f, tag+"EnableFlag", flag(exists && (i >= basic || enabled))) != 0
			bounds.X, bounds.Y = n(f, tag+"PrintX", bounds.X), n(f, tag+"PrintY", bounds.Y)
			bounds.Width, bounds.Height = n(f, tag+"SizeX", bounds.Width), n(f, tag+"SizeY", bounds.Height)
			if v(f, base+"FileName", "") != "" {
				fallback = base
			}
		}
		if !exists {
			continue
		}
		mode := rt.RuntimeMode(target)
		var action func()
		if enabled {
			action = func() {
				s.leavePanel(func() {
					if mode == rt.ModeLoad {
						s.openSlots(false)
						return
					}
					if s.engine.OpenModal(mode, rt.ModeOmake, true) {
						s.releasePanel()
						s.galleryModal = true
						s.step = mapWait(s.engine.State().Wait)
						s.lastComposeValid = false
						s.presentOriginalView()
					}
				})
			}
		}
		label := s.decodeGameText(v(f, tag+"Name", rt.SystemModeName(mode)))
		p.controls = append(p.controls, s.panelButtonWithDefaults(f, tag, fallback, label, bounds, action))
	}
}

func (s *Session) restoreGalleryModal() bool {
	if !s.galleryModal || s.engine.State().HasModal {
		return false
	}
	s.galleryModal = false
	s.step = s.panelReturn
	s.showGallery(rt.ModeOmake, 0, 0, 0)
	return true
}

func (s *Session) galleryGrid(p *gamePanel) {
	g := s.gallery
	n, v := textlayout.Number, textlayout.Value
	f := p.config
	cols := textlayout.Clamp(n(f, "blockNumberX", 4), 1, 16)
	rows := textlayout.Clamp(n(f, "blockNumberY", 3), 1, 16)
	w, h := textlayout.Clamp(n(f, "sizeX", 133), 1, 4096), textlayout.Clamp(n(f, "sizeY", 100), 1, 4096)
	gridX, gridY := n(f, "printX", 85), n(f, "printY", 113)
	stepX, stepY := n(f, "nextX", w), n(f, "nextY", h)
	frame := s.engine.UITexture(v(f, "filenameFuta", "ta_futa1"))
	total := 0
	switch p.mode {
	case rt.ModeSelectCg:
		total = len(g.albums[g.group])
	case rt.ModeSelectScene:
		total = len(g.scenes[g.group])
	case rt.ModeSelectMovie:
		total = len(g.movies)
	}
	size := cols * rows
	pages := max(1, (total+size-1)/size)
	g.page = textlayout.Clamp(g.page, 0, pages-1)
	unlocked, totalVariants := 0, total
	if p.mode == rt.ModeSelectCg {
		totalVariants = 0
		for i, block := range g.albums[g.group] {
			unlocked += len(g.cgUnlocked(g.group, i))
			totalVariants += len(block)
		}
	} else if p.mode == rt.ModeSelectScene {
		for _, scene := range g.scenes[g.group] {
			unlocked += flag(g.sceneUnlocked(scene))
		}
	} else {
		for _, m := range g.movies {
			unlocked += flag(m.number == 0 || g.unlocked(rt.GalleryMovie, 0, uint32(m.number-1)))
		}
	}
	paintCounters := n(f, "differencePrintFlag", 1)&1 != 0
	group, page, mode := g.group, g.page, g.mode
	for i := page * size; i < min(total, (page+1)*size); i++ {
		slot := i - page*size
		r := render.Rect{X: gridX + slot%cols*stepX, Y: gridY + slot/cols*stepY, Width: w, Height: h}
		var click func()
		var thumb, label, detail string
		switch mode {
		case rt.ModeSelectCg:
			list := g.cgUnlocked(group, i)
			total := len(g.albums[group][i])
			label = "CG " + panelIndex(i)
			if paintCounters && (total >= 2 || n(f, "differencePrintFlag", 1)&2 != 0) && (len(list) > 0 || n(f, "differencePrintByGetFlag", 1) != 0) {
				detail = fmt.Sprintf("%d/%d", len(list), total)
			}
			if len(list) > 0 {
				thumb = "sys/sm/sm" + galleryBasename(list[0].name)
				click = func() { s.showGallery(rt.ModePrintCg, group, 0, i) }
			}
		case rt.ModeSelectScene:
			entry := g.scenes[group][i]
			label = "回想 " + panelIndex(i)
			if g.sceneUnlocked(entry) {
				if entry.thumb != "" {
					thumb = "sys/sc/" + entry.thumb
				}
				click = func() { s.startGalleryReplay(entry) }
			}
		case rt.ModeSelectMovie:
			entry := g.movies[i]
			label = entry.title
			open := entry.number == 0 || g.unlocked(rt.GalleryMovie, 0, uint32(entry.number-1))
			if open && entry.path != "" {
				click = func() { s.playGalleryMovie(entry.path) }
			}
			key, def := "prefixOff", "ta_sm_movie_off"
			if open {
				key, def = "prefixOn", "ta_sm_movie_on"
			}
			thumb = "sys/" + v(f, key, def) + strconv.Itoa(entry.number)
		}
		image := s.engine.Artwork(thumb)
		c := panelControl{bounds: r, art: frame, label: label, front: image}
		if image != nil {
			x, y := n(f, "picPrintX", 4), n(f, "picPrintY", 12)
			c.frontBounds = render.Rect{X: r.X + x, Y: r.Y + y, Width: min(image.CanvasWidth, max(1, w-2*x)), Height: min(image.CanvasHeight, max(1, h-y))}
		}
		if click != nil {
			c.action = func(int, int) { click() }
		}
		p.controls = append(p.controls, c)
		if detail != "" {
			p.runs = append(p.runs, messageRun(detail, r.X+n(f, "differencePrintX", 20), r.Y+n(f, "differencePrintY", h-25)+20, 19, 0xffffffff, 0xff000000, true))
		}
	}
	if n(f, "totalPercentPrintFlag", 1) != 0 {
		p.runs = append(p.runs, messageRun(fmt.Sprintf("%d%%", unlocked*100/max(1, totalVariants)), n(f, "totalPercentPrintX", s.info.Width-100), n(f, "totalPercentPrintY", 15)+22, 22, 0xffffffff, 0xff000000, true))
	}
	s.galleryPages(p, pages, func(next int) { s.showGallery(mode, group, next, 0) })
	if mode == rt.ModeSelectCg && len(g.albums) > 1 && n(s.uiFields("omake"), "autoCGCharaFlag", 0) == 0 {
		p.back = func() { s.showGallery(rt.ModeSelectCgCharacter, 0, 0, 0) }
	}
	if mode == rt.ModeSelectScene && len(g.scenes) > 1 && n(s.uiFields("omake"), "autoSceneCharaFlag", 0) == 0 {
		p.back = func() { s.showGallery(rt.ModeSelectSceneCharacter, 0, 0, 0) }
	}
}

func galleryBasename(name string) string {
	name = resource.NormalizeCP932Path(name)
	return name[strings.LastIndexByte(name, '/')+1:]
}

func (s *Session) galleryPages(p *gamePanel, pages int, change func(int)) {
	if pages <= 1 {
		return
	}
	page := s.gallery.page
	y := s.info.Height - 52
	p.controls = append(p.controls, s.panelButton(p.config, "Up", "上一页", render.Rect{X: 22, Y: y, Width: 100, Height: 40}, func() { change((page + pages - 1) % pages) }),
		s.panelButton(p.config, "Down", "下一页", render.Rect{X: 136, Y: y, Width: 100, Height: 40}, func() { change((page + 1) % pages) }))
	p.wheel = func(delta int) {
		if delta < 0 {
			change((page + pages - 1) % pages)
		} else {
			change((page + 1) % pages)
		}
	}
	p.runs = append(p.runs, messageRun(fmt.Sprintf("%d / %d", page+1, pages), textlayout.Number(p.config, "pagePrintX", 250), y+28, 20, 0xffffffff, 0xff101010, true))
}

func (s *Session) galleryImage(p *gamePanel) {
	g := s.gallery
	group, index := g.group, g.index
	options := g.cgUnlocked(group, index)
	if len(options) == 0 {
		return
	}
	page := (g.page%len(options) + len(options)) % len(options)
	g.page = page
	item := options[page]
	f := p.config
	name := item.name
	if !strings.ContainsAny(name, "/\\") && len(name) >= 2 {
		name = name[:2] + "/" + name
	}
	if item.gore && textlayout.Number(f, "goreFlag", 0) != 0 {
		name += textlayout.Value(f, "goreCGTag", "_gore")
	}
	cols := max(1, item.scrollX.tiles)
	rows := min(max(1, item.scrollY.tiles), 32/cols)
	hold := max(1, textlayout.Number(f, "animeFrame", 1))
	frameNumber := func(tick int) int {
		frame := tick / hold % item.frames
		if frame >= g.animeBuffer-1 && item.frames > g.animeBuffer {
			frame = item.frames - 1
		}
		return frame
	}
	readFrame := func(frame int) *render.Texture {
		return s.engine.Artwork(fmt.Sprintf("bg/bganime%d", item.start+frame))
	}
	var activeFrame *render.Texture
	missing := make(map[int]bool)
	frame := -1
	if item.frames > 0 && g.animeBuffer > 0 {
		frame = frameNumber(0)
		activeFrame = readFrame(frame)
	}
	animate := activeFrame != nil
	tiles := make([]*render.Texture, 0, cols*rows)
	if !animate {
		budget := 24 << 20
		for i := 0; i < cols*rows; i++ {
			path := name
			if i > 0 {
				path += "_" + panelIndex(i)
			}
			tile := s.engine.Artwork(path)
			if tile == nil || i > 0 && len(tile.RGBA) > budget {
				if len(tiles) > 0 {
					cols, rows, tiles = 1, 1, tiles[:1]
				}
				break
			}
			budget -= len(tile.RGBA)
			tiles = append(tiles, tile)
		}
	}
	tileWidth, tileHeight := s.info.Width, s.info.Height
	if len(tiles) > 0 {
		tileWidth, tileHeight = tiles[0].CanvasWidth, tiles[0].CanvasHeight
	}
	travelX, travelY := max(0, cols*tileWidth-s.info.Width), max(0, rows*tileHeight-s.info.Height)
	if animate || len(tiles) == 0 {
		travelX, travelY = 0, 0
	}
	xAxis, yAxis := galleryPan(item.scrollX, f, "X"), galleryPan(item.scrollY, f, "Y")
	var down, origin, pan render.Point
	var pressed, manual, dragging bool
	clock := func() int { return int((p.age - min(p.age, p.revealFrom)) / max(1, s.frameMSLocked())) }
	p.custom = func(out *render.Surface) {
		tick := clock()
		if animate {
			if wanted := frameNumber(tick); wanted != frame && !missing[wanted] {
				if texture := readFrame(wanted); texture != nil {
					frame, activeFrame = wanted, texture
				} else {
					missing[wanted] = true
				}
			}
			render.PaintTexture(out, activeFrame, fullTexture(activeFrame), render.Point{}, 100)
			return
		}
		if !manual {
			pan.X, pan.Y = xAxis.offset(tick, travelX), yAxis.offset(tick, travelY)
			p.animate = travelX > 0 && tick < xAxis.period+xAxis.wait || travelY > 0 && tick < yAxis.period+yAxis.wait
		}
		for i, tile := range tiles {
			render.PaintTexture(out, tile, fullTexture(tile), render.Point{X: i%cols*tileWidth - pan.X, Y: i/cols*tileHeight - pan.Y}, 100)
		}
	}
	p.animate = animate && item.frames > 1 && g.animeBuffer > 1 || travelX > 0 || travelY > 0
	next := func() {
		if page+1 >= len(options) {
			s.panelBack()
			return
		}
		s.controls.pendingSE = textlayout.Number(f, "nextSound", 1)
		s.showGallery(rt.ModePrintCg, group, page+1, index)
	}
	p.input = func(op uint32, x, y int) bool {
		switch op {
		case pointerTap:
			next()
		case pointerPress:
			pressed, dragging = true, false
			down, origin = render.Point{X: x, Y: y}, pan
		case pointerDrag, pointerMove:
			dx, dy := down.X-x, down.Y-y
			if pressed && (travelX > 0 || travelY > 0) && (dragging || dx < -6 || dx > 6 || dy < -6 || dy > 6) {
				manual, dragging, p.animate = true, true, false
				pan.X = textlayout.Clamp(origin.X+dx, 0, travelX)
				pan.Y = textlayout.Clamp(origin.Y+dy, 0, travelY)
				p.revision++
			}
		case pointerRelease:
			if pressed && !dragging {
				next()
			}
			pressed = false
		}
		return true
	}
	p.wheel = func(delta int) { s.showGallery(rt.ModePrintCg, group, page+delta, index) }
	p.back = func() { s.showGallery(rt.ModeSelectCg, group, index/max(1, nGalleryGrid(s.uiFields("selectcg"))), 0) }
}

func galleryPan(axis galleryAxis, fields map[string]string, key string) galleryAxis {
	if axis.period <= 0 {
		axis.period = max(1, textlayout.Number(fields, "scrollTime"+key, 30))
	}
	if axis.wait < 0 {
		axis.wait = max(0, textlayout.Number(fields, "scrollWait"+key, 10))
	}
	if axis.direction == 0 {
		axis.direction = -1
		if textlayout.Number(fields, "scrollDirection"+key, 0) != 0 {
			axis.direction = 1
		}
	}
	return axis
}

func (axis galleryAxis) offset(clock, travel int) int {
	at := min(max(0, clock-axis.wait), axis.period) * travel / axis.period
	if axis.direction < 0 {
		return travel - at
	}
	return at
}

func nGalleryGrid(f map[string]string) int {
	return textlayout.Clamp(textlayout.Number(f, "blockNumberX", 4), 1, 16) * textlayout.Clamp(textlayout.Number(f, "blockNumberY", 3), 1, 16)
}

func (s *Session) gallerySongUnlocked(index int, config map[string]string) bool {
	g := s.gallery
	if index < 0 || index >= len(g.songs) {
		return false
	}
	entry := g.songs[index]
	if entry.variable != "" && entry.variable != "@" {
		return s.engine.NamedVariable(entry.variable, true, 0) != 0
	}
	return entry.number <= 0 || textlayout.Number(config, "checkListen", 0) == 0 ||
		g.unlocked(rt.GalleryMusic, 0, uint32(entry.number-1))
}

func (s *Session) galleryMusic(p *gamePanel) {
	g := s.gallery
	f := p.config
	n, v := textlayout.Number, textlayout.Value
	size := textlayout.Clamp(n(f, "musicPrintNumber", 8), 1, 32)
	pages := max(1, (len(g.songs)+size-1)/size)
	g.page = textlayout.Clamp(g.page, 0, pages-1)
	for i := g.page * size; i < min(len(g.songs), (g.page+1)*size); i++ {
		entry := g.songs[i]
		open := s.gallerySongUnlocked(i, f)
		label := entry.label
		if !open {
			label = entry.locked
			if label == "" || label == "@" {
				label = s.decodeGameText(v(f, "cannotMusicName", "???"))
			}
		}
		row := i % size
		x, y := n(f, "cursorPrintX", 70)+row*n(f, "cursorNextX", 0), n(f, "cursorPrintY", 88)+row*n(f, "cursorNextY", 35)
		bounds := render.Rect{X: x, Y: y, Width: n(f, "cursorSizeX", s.info.Width-2*x), Height: n(f, "cursorSizeY", 33)}
		c := panelControl{bounds: bounds, label: label, selected: g.song == i}
		if open {
			c.action = func(int, int) { s.playGallerySong(i); s.showGallery(rt.ModeListenBgm, 0, i/size, 0) }
		}
		if sprite := s.engine.UITexture(v(f, "filenameCursor", "")); sprite != nil && g.song == i {
			c.art = sprite
			c.source = render.Rect{Width: bounds.Width, Height: bounds.Height}
			p.runs = append(p.runs, messageRun(label, x+n(f, "musicNamePrintX", 20), y+n(f, "musicNamePrintY", 3)+n(f, "messageFontSize", 22), n(f, "messageFontSize", 22), textlayout.ConfigColor(f, "messageColor", 0xffffffff), 0xff121212, true))
		}
		if n(f, "trackAndTimePrintFlag", 0) != 0 {
			p.runs = append(p.runs, messageRun(entry.duration, x+bounds.Width-70, y+bounds.Height-6, 19, 0xffffffff, 0xff000000, true))
		}
		p.controls = append(p.controls, c)
	}
	s.galleryPages(p, pages, func(next int) { s.showGallery(rt.ModeListenBgm, 0, next, 0) })
	y := s.info.Height - 100
	playTag, pauseTag, stopTag := "play1", "pause1", "stop1"
	if g.musicPaused {
		pauseTag = "pause2"
	} else if g.musicPlaying {
		playTag = "play2"
	} else if v(f, "stop2FileName", "") != "" {
		stopTag = "stop2"
	}
	move := func(direction int) {
		count := len(g.songs)
		start := g.song
		if start < 0 {
			start = g.page*size - direction
		}
		for i := 1; i <= count; i++ {
			index := (start + i*direction + count) % count
			if s.gallerySongUnlocked(index, f) {
				s.playGallerySong(index)
				s.showGallery(rt.ModeListenBgm, 0, index/size, 0)
				return
			}
		}
	}
	buttonWidth := min(90, max(24, (s.info.Width-24)/5-4))
	button := func(i int) render.Rect {
		return render.Rect{X: s.info.Width/2 + (i-2)*(buttonWidth+4) - buttonWidth/2, Y: y, Width: buttonWidth, Height: 38}
	}
	p.controls = append(p.controls,
		s.panelButtonWithDefaults(f, stopTag, "stop1", "停止", button(4), func() {
			g.musicPlaying = false
			g.musicPaused = false
			s.stopTitleBGM = true
			s.showGallery(rt.ModeListenBgm, 0, g.page, 0)
		}),
		s.panelButtonWithDefaults(f, playTag, "play1", "播放", button(1), func() {
			if g.song < 0 {
				move(1)
				return
			}
			s.playGallerySong(g.song)
			s.showGallery(rt.ModeListenBgm, 0, g.song/size, 0)
		}),
		s.panelButtonWithDefaults(f, pauseTag, "pause1", "暂停", button(3), func() {
			if g.musicPlaying {
				g.musicPaused = !g.musicPaused
				kind := audioKzResume
				if g.musicPaused {
					kind = audioKzPause
				}
				s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: kind})
				s.showGallery(rt.ModeListenBgm, 0, g.page, 0)
			}
		}),
		s.panelButton(f, "rew1", "上一曲", button(0), func() { move(-1) }),
		s.panelButton(f, "ff1", "下一曲", button(2), func() { move(1) }))
	volume := render.Rect{X: n(f, "volumePrintX", s.info.Width/4), Y: n(f, "volumePrintY", y-52), Width: max(1, n(f, "volumeSizeX", s.info.Width/2)), Height: max(1, n(f, "volumeSizeY", 25))}
	low, high := textlayout.Clamp(n(f, "volumeMin", 0), 0, 100), textlayout.Clamp(n(f, "volumeMax", 100), 0, 100)
	high = max(high, low)
	volumeArt := s.engine.UITexture(v(f, "filenameVolume", "ta_opt_bar"))
	if volumeArt == nil && v(f, "filenameVolume", "") == "" {
		volumeArt = s.engine.UITexture("ta_musicbar01")
	}
	p.controls = append(p.controls, panelControl{bounds: volume, art: volumeArt,
		label: "音量", drag: true, fraction: func() int { return (textlayout.Clamp(g.musicVolume, low, high) - low) * 100 / max(1, high-low) },
		action: func(x, y int) {
			g.musicVolume = low + (high-low)*textlayout.Clamp(x-volume.X, 0, volume.Width)/volume.Width
			s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: audioKzVolume, Volume: float64(g.musicVolume) / 100})
			p.revision++
		}})

}

func (s *Session) playGallerySong(song int) {
	if s.audio == nil || !s.gallerySongUnlocked(song, s.uiFields("listenbgm")) {
		return
	}
	entry := s.gallery.songs[song]
	g := s.gallery
	if g.song == song && g.musicPlaying {
		if g.musicPaused {
			g.musicPaused = false
			s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: audioKzResume})
		}
		return
	}
	if path, ok := s.audio.galleryMusicPath(entry.name); ok {
		g.song, g.musicPlaying, g.musicPaused = song, true, false
		s.uiAudio = append(s.uiAudio, core.AudioEvent{Kind: audioKzBGM, Path: path, Volume: float64(g.musicVolume) / 100,
			Loop: textlayout.Number(s.uiFields("listenbgm"), "bgmLoopFlag", 0) != 0})
	}
}

func (s *Session) playGalleryMovie(path string) {
	s.movie.serial++
	s.stopTitleBGM = true
	s.movie.path, s.movie.active = path, true
	s.step = core.StepAwaitMovie
}

func (s *Session) startGalleryReplay(entry galleryScene) {
	films := make([]uint32, len(entry.films))
	for i, v := range entry.films {
		if v < 0 {
			v = -v
		}
		films[i] = uint32(v - 1)
	}
	replay, err := s.engine.NewGalleryReplay(entry.script, films, entry.hidden)
	if err != nil {
		core.Logf("systemnnn: gallery replay: %v", err)
		return
	}
	s.replayStory = s.engine
	s.engine = replay
	s.replayGalleryGroup, s.replayGalleryPage = s.gallery.group, s.gallery.page
	s.releasePanel()
	s.retireTitle()
	s.haveReveal = false
	s.lastMessageRuns = messageRunKey{}
	s.lastTick = time.Now()
	s.stepStory(game.InputState{ExpireChoices: true, PlayMovies: true}, 0)
}

func (s *Session) finishGalleryReplay() {
	_ = s.engine.Close()
	s.engine, s.replayStory = s.replayStory, nil
	s.openTitle()
	if s.title != nil {
		s.configureTitleBackground()
	}
	s.haveReveal = false
	s.showGallery(rt.ModeSelectScene, s.replayGalleryGroup, s.replayGalleryPage, 0)
}
