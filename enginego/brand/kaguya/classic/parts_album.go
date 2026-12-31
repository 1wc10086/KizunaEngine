package classic

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// 同一代的两个 POINT 数组分别对应选择框与底图锚点，不能混用。
// 尤其 APS3 的页签坐标已在图集中，早期 APS 只有源矩形。
type partsAlbumLayout struct {
	cg, event, tab, back string
	pages, prefixes []string
	x,y,dx,dy,rows int
	bx,by int
	tabs []partsPoint
}

type partsRecord struct {
	file, thumb string
}

type partsCard struct {
	thumb, file string
	ids []int
}

type partsAlbum struct {
	rateDrawn bool
	rate int
	rateReady bool
	partsAlbumLayout
	tabIndex, pageIndex int
	entries [][]partsCard
	active []int
	items []core.TitleMenuItem
	base *gfx.Surface
	hover map[string]*format.Image
}

func (s *Session) albumLayout() *partsAlbumLayout {
	a := &partsAlbumLayout{cg: "mode_cg_", event: "mode_event_", tab: "menu_chara_sel_", back: "menu_back", x: 280, y: 94, dx: 90, dy: 85, rows: 5, bx: 711, by: 546}
	set := func(pages, prefixes string) {
		a.pages = strings.Fields(pages)
		a.prefixes = strings.Fields(prefixes)
	}
	row := func(x, y, step int) {
		for i := range a.pages {
			a.tabs = append(a.tabs, partsPoint{x + i*step, y})
		}
	}
	switch {
	case s.hasParts("mode_cg_rydia"):
		set("rydia hilda eleanor nora other", "リディア ヒルダ エレノア ノーラ *")
		row(272, 46, 54)
	case s.hasParts("mode_cg_marina"):
		set("sumire marina tobari mikako", "sum mar tob mik")
		a.cg, a.event, a.tab, a.back = "mode_cg_", "mode_event_", "menu_chara_sel_", "menu_back"
		a.x, a.y, a.dx, a.dy, a.rows, a.bx, a.by = 37, 115, 100, 85, 4, 700, 540
	case s.hasParts("menu_chara_sel_nan"):
		set("nan kaz say tou oth bad", "nan kaz say tou * bad")
		a.cg, a.event, a.tab, a.back = "mode_cg", "mode_scene", "menu_chara_sel_", "menu_back"
		row(272, 36, 54)
		a.x, a.y, a.bx, a.by = 280, 94, 723, 543
	case s.hasParts("mode_cg_ayame"):
		set("iris erica cecilia ayame other01 other02 other03", "iri eri cec aya sub har *")
		if s.panel.page == "replay" {
			a.pages = a.pages[:6]
			a.prefixes[5] = "*"
			a.prefixes = a.prefixes[:6]
		}
		a.x, a.y, a.tab = 37, 115, "mode_chara_sel"
		for i := range a.pages {
			a.tabs = append(a.tabs, partsPoint{42 + 92*(i%4), 27 + 37*(i/4)})
		}
	case s.hasParts("cgサリエル"):
		set("雪那 和佳葉 志弦 サリエル その他", "set wak siz sal *")
		a.x, a.y, a.cg, a.event, a.tab = 37, 115, "cg", "イベント", "menu_chara_"
		a.tabs = []partsPoint{{93, 21}, {202, 23}, {310, 21}, {135, 62}, {280, 62}}
	case s.hasParts("mode_cg_siz"):
		set("siz kus mya tom other", "siz kus mya tom *")
		a.event, a.tab = "mode_ev_", "menu_select_"
		a.y, a.dx, a.dy, a.bx, a.by = 60, 100, 90, 723, 543
	case s.hasParts("mode_cg_sao1"):
		set("sao1 aya1 tkm1 other", "sao aya tkm *")
		a.event, a.tab = "mode_ev_", "menu_evs_"
		a.y, a.dx, a.dy, a.rows, a.bx, a.by = 60, 100, 90, 4, 20, 530
	case s.hasParts("mode_cg_fra"):
		set("fra chl nat ot1 ot2", "fra chl nat ot1 *")
		a.event, a.tab, a.back = "mode_scene_", "menu_chara_sel_", "menu_back"
		a.y, a.dx, a.dy, a.bx, a.by = 60, 100, 90, 683, 552
	case s.hasParts("mode_cg_miy"):
		set("miy mah pri ssr ota yuu kim ext", "miy mah pri ssr ota yuu kim *")
		a.event, a.tab, a.back = "mode_ev_", "menu_sel_", "menu_back"
		a.y, a.dx, a.dy, a.rows, a.bx, a.by = 60, 100, 90, 4, 700, 530
	case s.hasParts("gallery_chara_end"):
		set("end reg mil gly syl kab nad ros oth_1 oth_2", "end reg mil gly syl kab nad ros sub *")
		a.cg, a.event, a.tab, a.back = "gallery_", "gallery_", "gallery_chara_", "back_button"
		a.x, a.y, a.bx, a.by = 327, 53, 683, 548
		for i := range a.pages {
			a.tabs = append(a.tabs, partsPoint{95 + 105*(i%2), 360 + 37*(i/2)})
		}
	case s.arcs["bg_"] != nil && s.arcs["bg_"].Has("bgcg_cre.bg_"):
		set("nat cre sak ris sin oth", "nat cre sak ris sin *")
		a.cg, a.event, a.tab, a.back = "bgcg_", "bgh_", "", ""
		a.x, a.y = 37, 115
	case s.arcs["bg_"] != nil && s.arcs["bg_"].Has("bgcgasu.bg_"):
		// PE 0x4a37d0..0x4a37f4 原生分类只有 5 项（asu/sat/min/rum/000），无 kei。
		set("asu sat min rum 000", "asu sat min rum *")
		a.cg, a.event, a.tab, a.back = "bgcg", "bghscene", "", ""
		a.x, a.y = 37, 115
	default:
		return nil
	}
	return a
}

func (a *partsAlbumLayout) category(name string) int {
	name=strings.TrimPrefix(name,"e_")
	other:=-1
	for i,k:=range a.prefixes {
		if k=="*" { other=i } else if strings.HasPrefix(name,k) { return i }
	}
	return other
}

// 回想以脚本中真实的 47h 解锁点为准。遍历字节码时与 ADV 共用变长
// 操作数规则，不能直接在音频名或对话操作数中搜索 47h。
func (s *Session) partsReplays() []partsRecord {
	if s.recordsOfPlay!=nil { return s.recordsOfPlay }
	s.recordsOfPlay=[]partsRecord{}
	for _,file:=range s.arcs["scr"].Names() {
		if !strings.HasSuffix(strings.ToLower(file),".scr") { continue }
		b,err:=s.read("scr",file)
		if err!=nil || len(b)<16 || b[0]!=1 || b[1]!=12 { continue }
		first,last:="",""
		found:=false
		for pc:=12;pc<=len(b)-4; {
			op,size,x,y:=int(b[pc]),int(b[pc+1]),int(b[pc+2]),int(b[pc+3])
			if size<4 || size>len(b)-pc { break }
			n:=s.extra(op,size,x,y,b[pc+4:pc+size])
			if n<0 || n>len(b)-pc-size { break }
			if op==0x15 && (size==8 && y==7 || size!=8 && x==7) && n>0 {
				k:=strings.ToLower(format.GameSysString(b[pc+size:pc+size+n]))
				if strings.HasPrefix(k,"e_") {
					last=k
					if first=="" || strings.Contains(first,"up") { first=k }
				}
			}
			if op==0x47 { found=true }
			pc+=size+n
		}
		if found {
			if first=="" { first=last }
			s.recordsOfPlay=append(s.recordsOfPlay,partsRecord{strings.ToLower(file),first})
		}
	}
	return s.recordsOfPlay
}

func (s *Session) newPartsAlbum(layout *partsAlbumLayout) *partsAlbum {
	if s.wflBook != nil {
		return s.newWFLPartsAlbum(layout)
	}
	a:=&partsAlbum{partsAlbumLayout:*layout,entries:make([][]partsCard,len(layout.pages))}
	if s.panel.page=="replay" {
		for _,v:=range s.partsReplays() {
			i:=a.category(v.thumb)
			if i<0 { continue }
			a.entries[i]=append(a.entries[i],partsCard{thumb:v.thumb,file:v.file})
		}
	} else {
		// 原图和差分共享文件名前两位编号，一个格内只遍历已读差分。
		group:=make(map[string]int)
		for id,sc:=range s.panel.images {
			name:=sc.Name
			i:=a.category(name)
			if i<0 { continue }
			k:=strings.IndexAny(name,"0123456789")
			if k<0 || k+2>len(name) || strings.Contains(name[:k],"up") { continue }
			base:=name[:k+2]
			j,ok:=group[base]
			if !ok {
				j=len(a.entries[i])
				group[base]=j
				a.entries[i]=append(a.entries[i],partsCard{thumb:name})
			}
			if sc.Unlocked {
				c:=&a.entries[i][j]
				c.ids=append(c.ids,id)
				if len(c.ids)==1 { c.thumb=name }
			}
		}
	}
	for i:=range a.entries {
		sort.SliceStable(a.entries[i],func(j,k int)bool{return a.entries[i][j].thumb<a.entries[i][k].thumb})
	}
	if !a.build(s) { return nil }
	return a
}

// newWFLPartsAlbum 用 PE 表的 group 归属分页；10/12/15/16/18 每个非空 s_ 行开一张卡片，
// 后续空 s_ 行作为该卡差分；02/06/09/20 按共享的 bg_/parts 缩略图资源聚合卡片。
func (s *Session) newWFLPartsAlbum(layout *partsAlbumLayout) *partsAlbum {
	a := &partsAlbum{partsAlbumLayout: *layout, entries: make([][]partsCard, len(layout.pages))}
	c := s.wflBook
	if s.panel.page == "replay" {
		for j, file := range c.entries {
			tab := j
			if j < len(c.entryTab) {
				tab = c.entryTab[j]
			}
			if tab < 0 || tab >= len(a.entries) {
				continue
			}
			thumb := ""
			if j < len(c.replayThumb) {
				thumb = c.replayThumb[j]
			}
			if thumb == "" {
				thumb = file
			}
			a.entries[tab] = append(a.entries[tab], partsCard{thumb: thumb, file: file})
		}
	} else {
		lastCardByTab := map[int]int{}
		for id, sc := range c.scenes {
			tab := 0
			if id < len(c.cardTab) {
				tab = c.cardTab[id]
			}
			if tab < 0 || tab >= len(a.entries) {
				continue
			}
			thumb := ""
			if id < len(c.thumbs) {
				thumb = c.thumbs[id]
			}
			isNew := id < len(c.cardStart) && c.cardStart[id]
			j, exists := lastCardByTab[tab]
			if isNew || !exists {
				j = len(a.entries[tab])
				a.entries[tab] = append(a.entries[tab], partsCard{thumb: thumb})
				lastCardByTab[tab] = j
			}
			card := &a.entries[tab][j]
			if card.thumb == "" {
				card.thumb = thumb
			}
			if sc.Unlocked {
				card.ids = append(card.ids, id)
			}
		}
	}
	for i := range a.entries {
		sort.SliceStable(a.entries[i], func(j, k int) bool { return a.entries[i][j].thumb < a.entries[i][k].thumb })
	}
	if !a.build(s) {
		return nil
	}
	return a
}



// wflThumbSurface 从原生 s_*.parts 或 s_*.bg_ 读取缩略图，不拿原图硬缩充数（缺失时才退回原图）。
func (s *Session) wflThumbSurface(thumb string) *gfx.Surface {
	if thumb == "" {
		return nil
	}
	if f := s.partFrames(thumb, 0, 0); len(f) > 0 {
		return &gfx.Surface{W: f[0].Width, H: f[0].Height, Pix: f[0].Pix}
	}
	if b, err := s.resource(thumb, "bg_"); err == nil {
		if im, err := format.DecodeGameSysPicture(b); err == nil {
			return &gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
		}
	}
	return nil
}

func (a *partsAlbum) picture(s *Session,key string) *format.Image {
	if s.hasParts(key) {
		if f:=s.partFrames(key,0,0);len(f)>0 { return f[0] }
		return s.dungeonImage("parts",key)
	}
	return s.art(key)
}

func (a *partsAlbum) build(s *Session) bool {
	if s.linkAlbum!=nil { return a.buildLink3(s) }
	tab:=a.pages[a.tabIndex]
	prefix:=a.cg
	if s.panel.page=="replay" {
		prefix=a.event
		if a.tab == "menu_evs_" { tab = strings.TrimSuffix(tab, "1") }
	} else if a.pageIndex == 1 && a.tab == "menu_evs_" && strings.HasSuffix(tab, "1") {
		tab = strings.TrimSuffix(tab, "1") + "2"
	}
	name:=prefix+tab
	if prefix=="mode_cg" || prefix=="mode_scene" { name=prefix }
	bg:=a.picture(s,name)
	if bg==nil || bg.Width!=s.info.Width || bg.Height!=s.info.Height { return false }
	a.items=nil
	a.hover=map[string]*format.Image{}
	a.base=&gfx.Surface{W:bg.Width,H:bg.Height,Pix:bg.Pix}
	stamp:=func(v *format.Image,x,y int) {
		if v!=nil { a.base.Blend(&gfx.Surface{W:v.Width,H:v.Height,Pix:v.Pix},x,y,256) }
	}
	control:=func(key,label,asset string,x,y,w,h int,fixed bool) {
		if f:=s.partFrames(asset,x,y);len(f)>0 {
			if !fixed { x,y=f[0].OffsetX,f[0].OffsetY }
			w,h=f[0].Width,f[0].Height
			x=max(0,min(x,bg.Width-w))
			y=max(0,min(y,bg.Height-h))
			frame:=0
			if key=="album:"+strconv.Itoa(a.tabIndex) && len(f)>1 { frame=len(f)-1 }
			stamp(f[frame],x,y)
			label = ""
			if len(f)>1 { a.hover[key]=placed(f[1],x,y) }
		}
		a.items=append(a.items,button(key,label,x,y,w,h))
	}
	var legacy *format.Image
	if a.tab=="" { legacy=s.art("vram01") }
	for j,k:=range a.pages {
		asset:=a.tab+k
		x,y:=24+(j%4)*96,18+(j/4)*38
		if a.tab=="" { asset="" }
		if a.tab=="mode_chara_sel" { asset=a.tab }
		if a.tab=="menu_chara_" { asset=a.tab+strings.Fields("setuna wakaba sizuru sarieru other")[j] }
		if a.tab=="menu_evs_" { asset=a.tab+strings.TrimSuffix(k,"1") }
		if j<len(a.tabs) { x,y=a.tabs[j].x,a.tabs[j].y }
		if a.tab=="" && a.rows==4 { x,y=230+j*66,474 }
		if a.tab=="" && legacy!=nil {
			// 第 2 格是保留位置，旧五角色版跳过该格。
			col:=j
			if len(a.pages)==5 && j>0 { col++ }
			row:=420
			if j==a.tabIndex { row=488 }
			x,y=40+j*91,46
			if j>=4 { x,y=40+(j-4)*91,12 }
			stamp(cut(legacy,col*91,row,91,34,0,0),x,y)
			key:="album:"+strconv.Itoa(j)
			a.hover[key]=cut(legacy,col*91,454,91,34,x,y)
			a.items=append(a.items,button(key,"",x,y,91,34))
			continue
		}
		control("album:"+strconv.Itoa(j),k,asset,x,y,86,32,j<len(a.tabs))
	}
	if a.back == "" {
		id := s.roomEdition()
		b := legacyBack(id, legacy)
		if b.normal != nil {
			x,y := 710,542
			if id=="20" { x,y=702,548 }
			stamp(b.normal,x,y)
			a.hover["back"] = placed(b.over,x,y)
			a.items=append(a.items,button("back","",x,y,b.normal.Width,b.normal.Height))
		} else {
			control("back","戻る","",a.bx,a.by,76,42,true)
		}
	} else {
		control("back","戻る",a.back,a.bx,a.by,76,42,true)
	}
	entries:=a.entries[a.tabIndex]
	span:=5*a.rows
	if a.pageIndex>0 { control("prev","前へ","menu_page_back",560,485,42,36,true) }
	if (a.pageIndex+1)*span<len(entries) { control("next","次へ","menu_page_next",766,485,32,36,true) }
	if s.hasParts("mode_goev") || s.hasParts("menu_goscene") || s.hasParts("gallery_goscene") {
		key:="menu_goscene"
		if s.hasParts("mode_goev") { key="mode_goev" } else if s.hasParts("gallery_goscene") { key="gallery_goscene" }
		if s.panel.page=="replay" { key=strings.ReplaceAll(strings.ReplaceAll(key,"goscene","gocg"),"goev","gocg") }
		sx:=710
		if a.cg=="gallery_" { sx=672 }
		control("album-switch","",key,sx,10,60,36,a.cg=="gallery_" || a.cg=="mode_cg")
	}
	var lock *format.Image
	for _,k:=range []string{"menu_cg_notseen","mode_cg_notseen","gallery_notseen","menu_notseen"} {
		if s.hasParts(k) { lock=a.picture(s,k);break }
	}
	start:=a.pageIndex*span
	for j:=start;j<min(start+span,len(entries));j++ {
		c:=entries[j]
		x,y:=a.x+(j-start)%5*a.dx,a.y+(j-start)/5*a.dy
		w,h:=min(88,a.dx-4),min(66,a.dy-4)
		if a.dx==90 { w,h=80,60 }
		r:=button(fmt.Sprintf("album-cell:%d",j),"",x,y,w,h)
		replayOK := c.file != "" && (s.linkAlbum == nil && s.allCG || s.finishedScenes[c.file])
		if s.wflBook != nil {
			replayOK = false
			for j, ok := range s.wflBook.unlocked {
				if (ok || s.allCG) && j < len(s.wflBook.entries) && s.wflBook.entries[j] == c.file {
					replayOK = true
					break
				}
			}
		}
		r.Enabled=len(c.ids)>0 || replayOK
		if r.Enabled && c.thumb!="" {
			if s.wflBook != nil {
				if im := s.wflThumbSurface(c.thumb); im != nil {
					a.base.Blit(im.Scale(w, h, true), x, y)
				} else if im := s.galleryImage(c.thumb, false); im != nil {
					a.base.Blit(im.Scale(w, h, true), x, y)
				}
			} else if im:=s.galleryImage(c.thumb,true);im!=nil {
				a.base.Blit(im.Scale(w,h,true),x,y)
			}
		} else if lock!=nil { stamp(lock,x+(w-lock.Width)/2,y+(h-lock.Height)/2) }
		a.items=append(a.items,r)
	}
	a.rateDrawn = s.drawAlbumRate(a, stamp, legacy)
	return true
}

func (a *partsAlbum) action(s *Session,key string) (bool,error) {
	p:=&s.panel
	if p.page=="image" {
		switch key {
		case "back":
			p.page="gallery"
		case "next","prev":
			for j,id:=range a.active {
				if p.selected!=id { continue }
				step:=1
				if key=="prev" { step=-1 }
				p.selected=a.active[(j+len(a.active)+step)%len(a.active)]
				break
			}
		}
		return true,nil
	}
	oldTab,oldPage:=a.tabIndex,a.pageIndex
	switch {
	case key=="album-music":
		from:=p.from
		s.openPanel("music")
		s.panel.from=from
		return true,nil
	case key=="album-switch":
		from:=p.from
		dest:="replay"
		if p.page=="replay" { dest="gallery" }
		s.openPanel(dest)
		s.panel.from=from
		if next:=s.panel.partsAlbum; next!=nil && oldTab<len(next.pages) { next.tabIndex=oldTab;next.build(s) }
		return true,nil
	case strings.HasPrefix(key,"album-cell:"):
		j,err:=strconv.Atoi(key[11:])
		v:=a.entries[a.tabIndex]
		if err!=nil || j<0 || j>=len(v) { return true,nil }
		c:=v[j]
		unlockedScene := s.finishedScenes[c.file]
		if s.wflBook != nil && s.wflBook.cg != 0 {
			// wflBook 的回想解锁状态持久化在 ENV 的 events DWORD 中，进入会话前同步到 finishedScenes。
			for j, ok := range s.wflBook.unlocked {
				if ok && j < len(s.wflBook.entries) && s.wflBook.entries[j] == c.file {
					unlockedScene = true
					break
				}
			}
		}
		if c.file!="" && (s.wflBook != nil && unlockedScene || s.wflBook == nil && (s.linkAlbum == nil && s.allCG || s.finishedScenes[c.file])) {
			t:=s.newRestore()
			if err=t.enter(c.file,false);err!=nil { return true,err }
			prev:=*s
			t.parent=&prev
			t.queue(3,"")
			t.queue(4,"")
			*s=t
		} else if len(c.ids)>0 {
			p.page,p.selected="image",c.ids[0]
			a.active=c.ids
		}
		return true,nil
	case strings.HasPrefix(key,"album:"):
		n,err:=strconv.Atoi(key[6:])
		if err!=nil || n<0 || n>=len(a.pages) { return true,nil }
		a.tabIndex,a.pageIndex=n,0
	case key=="next":a.pageIndex++
	case key=="prev" && a.pageIndex>0:a.pageIndex--
	default:return false,nil
	}
	if !a.build(s) { a.tabIndex,a.pageIndex=oldTab,oldPage }
	return true,nil
}

// Keep completion independent of the visible tab. CG counts registered
// variants, and the replay list has its own progress and denominator.
func (s *Session) partsAlbumText(a *partsAlbum) []core.TextRun {
	if s.panel.page != "gallery" && s.panel.page != "replay" {
		return nil
	}
	var runs []core.TextRun
	if !a.rateDrawn {
		runs = append(runs, core.TextRun{
			Text: fmt.Sprintf("%d%%", s.albumRate(a)),
			X: int32(s.info.Width-182), Y: int32(s.info.Height-12), Size: 17,
			Color: 0xffffffff, Outline: 0xff111111,
		})
	}
	for _, item := range a.items {
		if item.Key == "back" && item.Label != "" {
			runs = append(runs, core.TextRun{
				Text: item.Label, X: item.X+3, Y: item.Y+int32(item.Height)/2+5,
				Size: 16, Color: 0xffffffff, Outline: 0xff111111,
			})
			break
		}
	}
	return runs
}


// 切换页签只改变可见的卡片，解锁状态在本次打开期间不变，避免每帧重建回想索引。
func (s *Session) albumRate(a *partsAlbum) int {
	if !a.rateReady {
		seen, total := 0, 0
		if s.panel.page == "gallery" {
			for _, scene := range s.panel.images {
				total++
				if scene.Unlocked {
					seen++
				}
			}
		} else {
			catalog := make(map[string]bool)
			for _, page := range a.entries {
				for _, card := range page {
					if card.file != "" {
						catalog[card.file] = s.finishedScenes[card.file] || s.linkAlbum == nil && s.allCG
					}
				}
			}
			if s.wflBook != nil {
				for i, file := range s.wflBook.entries {
					if _, listed := catalog[file]; listed {
						catalog[file] = s.allCG || i < len(s.wflBook.unlocked) && s.wflBook.unlocked[i]
					}
				}
			}
			total = len(catalog)
			for _, available := range catalog {
				if available {
					seen++
				}
			}
		}
		a.rate = 100*seen/max(1,total)
		a.rateReady = true
	}
	return a.rate
}

type albumDigitLayout struct {
	name string
	x [3]int
	y int
}

// 部分版本按个位到百位创建图层，统一按屏幕从左到右记录。
// 底图已印有百分号，只有十帧全部存在才撤掉 Flutter 文字后备。
var albumDigits = map[string]albumDigitLayout{
	"04": {"mode_percentage", [3]int{625,663,703},468},
	"06": {"mode_percentage", [3]int{625,663,703},463},
	"07": {"tune_point", [3]int{3,33,63},539},
	"09": {"tune_point", [3]int{635,670,705},460},
	"10": {"mode_point", [3]int{3,33,63},539},
	"12": {"tune_point", [3]int{20,50,80},440},
	"15": {"tune_point", [3]int{350,380,410},440},
	"16": {"mode_point", [3]int{3,33,63},539},
	"18": {"tune_point", [3]int{365,395,425},515},
}

func (s *Session) drawAlbumRate(a *partsAlbum, stamp func(*format.Image,int,int), legacy *format.Image) bool {
	id:=s.roomEdition()
	// 早期 VRAM01 横排十个 36×51 数字，DC2 的数据窗竖排十四帧。
	// 百分号均在底图中，三位数字必须在同一栏内右对齐。
	if id=="02" || id=="20" || id=="14" {
		var sheet *format.Image
		if id=="14" { sheet=s.dungeonImage("parts","data_number_l") } else { sheet=legacy }
		if sheet==nil { return false }
		v:=s.albumRate(a)
		for i:=0;i<3;i++ {
			n:=v%10
			if id=="14" {
				if sheet.Width!=13 || sheet.Height!=238 { return false }
				stamp(cut(sheet,0,n*17,13,17,0,0),41-i*13,553)
			} else {
				if sheet.Width<360 || sheet.Height<573 { return false }
				stamp(cut(sheet,n*36,522,36,51,0,0),704-i*36,469)
			}
			v/=10
			if v==0 { break }
		}
		return true
	}
	l,ok := albumDigits[id]
	if !ok { return false }
	digits := s.partFrames(l.name,0,0)
	if len(digits)!=10 { return false }
	rate := s.albumRate(a)
	for i,divisor := range [...]int{100,10,1} {
		if divisor>1 && rate<divisor { continue }
		im := digits[rate/divisor%10]
		stamp(im,l.x[i]+im.OffsetX,l.y+im.OffsetY)
	}
	return true
}
