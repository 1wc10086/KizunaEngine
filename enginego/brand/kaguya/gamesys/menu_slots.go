package gamesys

import (
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

const slotsPerPage = 15

type slotThumbnail struct {
	modified int64
	image *format.Image
}

// Numbered DATs describe their layers but contain no pixels. Rebuild
// one preview per display tick so a full page does not block the menu.
// Keep only the drawing data. Message history can be several MB per slot.
type thumbnailJob struct {
	index uint32
	modified int64
	control int
	layers []saveLayer
	mapValues []int32
}

func (s *Session) nextThumbnail() {
	m := &s.menu
	job := m.thumbnails[0]
	m.thumbnails[0] = thumbnailJob{}
	m.thumbnails = m.thumbnails[1:]
	s.dirty = true
	// Use a separate layer graph with the existing output canvas. The
	// opaque menu redraws that canvas before it is published to Flutter.
	preview := Session{archives: s.archives, centers: s.centers, actorDefaults: s.actorDefaults, frame: s.frame}
	preview.progress.product = s.progress.product
	preview.visual.cursor = s.visual.cursor
	if job.mapValues != nil {
		if err := s.prepareMap(); err != nil {
			return
		}
		preview.mapButtons, preview.mapBackground, preview.routeMap = s.mapButtons, s.mapBackground, s.routeMap
		preview.routeMap.confirming = s.routeMap.combined != "" && job.mapValues[s.routeMap.cancel] == 0 &&
			s.completedMapRoutes()
		preview.variables = make(map[int32]int32)
		if s.progress.product == "KA-0089" && len(s.routeMap.bonus) > 0 {
			preview.variables[s.routeMap.cancel] = job.mapValues[s.routeMap.cancel]
		}
		if preview.routeMap.monster != nil || len(preview.routeMap.bonus) > 0 {
			preview.progress.global = s.progress.global
		}
		for _, route := range preview.routeMap.routes {
			if route.sequence >= 0 {
				preview.variables[route.sequence] = job.mapValues[route.sequence]
			}
		}
		if p := preview.routeMap.practice; p != nil {
			view := *p
			preview.routeMap.practice = &view
			preview.progress.global = s.progress.global
			for _, index := range []int32{p.character, p.date, p.cancel} {
				preview.variables[index] = job.mapValues[index]
			}
			if preview.showPractice(int(preview.variables[p.character])) != nil {
				return
			}
		}
		preview.drawMap()
	} else {
		if err := preview.restoreLayers(&nativeSave{layers: job.layers}); err != nil {
			return
		}
		preview.renderLayers(s.frame, 0, 0, 0)
	}
	s.cacheThumbnail(job.index, job.modified)
	m.controls[job.control].frames[0].image = s.slotThumbs[job.index].image
}

func (s *Session) rememberSlot(index uint32) {
	info, err := os.Stat(s.slotPath(index))
	if err != nil || s.frame == nil {
		return
	}
	if s.choosingRoute {
		s.drawStage()
	} else {
		s.renderLayers(s.frame, 0, 0, 0)
	}
	s.cacheThumbnail(index, info.ModTime().UnixNano())
}

func (s *Session) cacheThumbnail(index uint32, modified int64) {
	const w,h = 128,72
	img := &format.Image{Width:w, Height:h, Pix:make([]byte,w*h*4)}
	for y := range h {
		sy := (2*y+1)*s.frame.H/(h*2)
		for x := range w {
			sx := (2*x+1)*s.frame.W/(w*2)
			p := (sy*s.frame.W+sx)*4
			copy(img.Pix[4*(y*w+x):],s.frame.Pix[p:p+4])
		}
	}
	if s.slotThumbs == nil {
		s.slotThumbs = make(map[uint32]slotThumbnail)
	}
	s.slotThumbs[index] = slotThumbnail{modified: modified, image: img}
}

// The early save tables enumerate from top to bottom, then move
// right. Keep the DAT index independent of the later row-major layout.
func nativeSlotOrigin(product string,i int) (int,int) {
	col,row := i/5,i%5
	switch product {
	case "old-mini":
		return 65+391*col, [...]int{295,347,398,450,502}[row]
	case "old-super":
		return 24+201*(i/2), 184+210*(i%2)
	case "old-kiriya", "old-ward", "old-train":
		return 45+365*(i%2), 61+98*(i/2)
	case "old-maid", "old-splash", "old-osakon", "old-eren", "old-koki", "old-quartet":
		return 45+365*(i%2), 65+100*(i/2)
	case "KA-065":
		return 132+384*(i/4), 101+105*(i%4)
	case "KA-0071":
		return 58+384*(i/4), 118+98*(i%4)
	case "KA-0073":
		return 22+502*(i/4), [...]int{125,229,334,438}[i%4]
	case "KA-0075":
		return 6+426*col, 68+100*row
	case "KA-0079", "KA-0083", "KA-0087":
		return 5+427*col, 69+100*row
	case "KA-0081":
		return 39+487*col, [...]int{85,181,277,372,468}[row]
	case "KA-0085":
		return 35+493*col, [...]int{92,183,275,366,457}[row]
	case "KA-0098","KA-0101","KA-0099":
		return [...]int{10,436,861}[col],133+(201*row+1)/2
	case "KA-0102":
		return 7+425*col,150+(201*row+1)/2
	case "KA-0095":
		return 7+425*col,151+100*row
	case "KA-0089":
		return 87+443*col,63+97*row
	case "KA-0093":
		return 77+463*col,63+97*row
	}
	return 15+(i%3)*421,110+(i/3)*106
}

func (s *Session) buildSlots() {
	m := &s.menu
	m.thumbnails = nil
	base := "save_load/menu_"
	s.menuButton("",base+"bg_"+m.kind)
	back := s.menuButton("close", s.firstArt(base+m.kind+"_back", base+"back", "system/menu_back"))
	if isLegacyBoard(s.progress.product) && back.bounds.Min.X == 0 && back.bounds.Min.Y == 0 {
		// Shared system buttons carry local, not screen, coordinates.
		x, y := s.info.Width-back.bounds.Dx()-10, s.info.Height-back.bounds.Dy()-6
		back.frames = positioned(back.frames, x, y)
		back.bounds = back.bounds.Add(image.Pt(x, y))
	}
	if m.kind == "save" {
		s.menuButton("load",base+"goload")
	} else if s.menuCanSave() {
		s.menuButton("save",base+"gosave")
	}
	for page := range 10 {
		c := s.menuButton("page:"+strconv.Itoa(page), s.firstArt(fmt.Sprintf("%s%s_p%02d",base,m.kind,page+1),fmt.Sprintf("%sp%02d",base,page+1)))
		c.selected = m.page == page
	}
	frames := s.menuArt(s.firstArt(base+m.kind+"_slot", base+"slot"))
	var latest int64
	var latestX,latestY int
	perPage := slotsPerPage
	if s.info.Width == 1024 || s.info.Width == 800 {
		perPage = 10
		// The earliest SaveLoad table contains two columns of four
		// records. Page stride is part of the native file numbering.
		switch s.progress.product {
		case "KA-065", "KA-0071", "KA-0073":
			perPage = 8
		}
	}
	for i := range perPage {
		index := uint32(m.page*perPage+i)
		x,y := nativeSlotOrigin(s.progress.product,i)
		dx,dy := 12,7
		if s.progress.product == "old-super" {
			dx,dy = 23,29
		}
		switch s.progress.product {
		case "KA-065", "KA-0071":
			dx = 7
		case "KA-0073":
			dx, dy = 15, 9
		case "KA-0075", "KA-0079", "KA-0083", "KA-0087":
			dx = 10
		case "KA-0081":
			dx, dy = 3, 3
		case "KA-0085":
			dx, dy = 4, 4
		}
		if s.env.dorm {
			x,y = 29+(i%3)*411,124+(i/3)*109-(i%3)*19
			dx,dy = 18,17
		}
		info, fileErr := os.Stat(s.slotPath(index))
		c := m.add(fmt.Sprintf("slot:%d",index), positioned(frames,x,y))
		c.normal, c.hover = 1,3
		c.disabled = m.kind == "load"
		id := fmt.Sprintf("%03d",index+1)
		tx, ty := x+151, y+dy+17
		if s.progress.product == "old-super" {
			tx, ty = x+8, y+117
		} else if s.progress.product == "old-mini" {
			tx, ty = x+8, y+12
		}
		if fileErr != nil {
			m.text(id,tx,ty,60,17,0xffffffff)
			continue
		}
		v, err := s.readSlot(index)
		if err != nil {
			// An incompatible save still occupies its slot. Don't silently
			// turn a failed decode into permission to overwrite it.
			c.disabled = true
			m.text(id+"  —",tx,ty,156,17,0xffffffff)
			continue
		}
		c.normal, c.hover, c.disabled = 0,2,false
		if stamp := info.ModTime().UnixNano(); stamp > latest {
			latest,latestX,latestY = stamp,x+dx,y+dy
		}
		if s.progress.product == "old-mini" {
			m.text(id+"   "+v.stamp()+"   "+slotCaption(v.title, 8), tx,ty,365,15,0xffffffff)
			continue
		}
		if thumb, ok := s.slotThumbs[index]; ok && thumb.modified == info.ModTime().UnixNano() {
			art := menuImage(thumb.image)
			art.x,art.y = x+dx,y+dy
			m.add("", []tile{art})
		} else {
			job := thumbnailJob{index: index, modified: info.ModTime().UnixNano(), control: len(m.controls), layers: v.layers}
			if strings.EqualFold(v.script, "prog") {
				job.mapValues = append([]int32(nil), v.locals[:]...)
			}
			m.thumbnails = append(m.thumbnails, job)
			m.add("", []tile{{x: x+dx, y: y+dy, rect: image.Rect(0, 0, 128, 72)}})
		}
		p := s.preview(v)
		if s.progress.product == "old-super" {
			m.text(id+" "+p.SavedAt, tx,ty,162,13,0xffffffff)
			m.text(slotCaption(p.Summary,10), tx,ty+29,162,14,0xffffffff)
			continue
		}
		m.text(id+"   "+p.SavedAt,x+151,y+dy+17,240,16,0xffffffff)
		m.text(slotCaption(v.title,14),x+151,y+dy+40,240,16,0xffffffff)
		m.text(slotCaption(p.Summary,14),x+151,y+dy+62,240,16,0xffffffff)
	}
	if latest != 0 {
		m.add("",positioned(s.menuArt(s.firstArt(base+"new", base+m.kind+"_new")),latestX,latestY))
	}
	if m.kind == "load" {
		if _,err := os.Stat(s.slotPath(quickSlot)); err == nil {
			c := m.add("quick", positioned(s.menuArt("adv/avg_button_qload"), 30, s.info.Height-39))
			c.bounds = c.bounds.Inset(-6)
		}
	}
}

func slotCaption(text string,n int) string {
	value := []rune(strings.ReplaceAll(strings.ReplaceAll(text,"\n"," "), "\r",""))
	if len(value) > n {
		return string(value[:n-1])+"…"
	}
	return string(value)
}

func (s *Session) selectSlot(key string) (core.Step,error) {
	switch key {
	case "save","load":
		return s.openMenu(key)
	case "quick":
		return s.loadFromMenu(quickSlot)
	}
	action,value,ok := strings.Cut(key,":")
	index,err := strconv.ParseUint(value,10,32)
	if !ok || err != nil {
		return s.step,nil
	}
	if action == "page" && index < 10 {
		s.menu.page = int(index)
		s.menu.controls,s.menu.runs = nil,nil
		s.buildSlots()
		return s.step,s.menu.err
	}
	if action != "slot" || index >= uint64(quickSlot) {
		return s.step,nil
	}
	slot := uint32(index)
	if s.menu.kind == "load" {
		return s.loadFromMenu(slot)
	}
	if _,err := os.Stat(s.slotPath(slot)); err == nil {
		return s.confirmMenu("write:"+value, "menu_save_checkwindow",0x58)
	} else if !os.IsNotExist(err) {
		return s.step,err
	}
	return s.saveFromMenu(slot)
}

func (s *Session) saveFromMenu(index uint32) (core.Step,error) {
	if err := s.Save(index, ""); err != nil {
		return s.step,err
	}
	s.rememberSlot(index)
	s.dismissMenu()
	return s.step,nil
}

func (s *Session) loadFromMenu(index uint32) (core.Step,error) {
	step,err := s.Load(index)
	if err == nil {
		s.resetMenu()
	}
	return step,err
}
