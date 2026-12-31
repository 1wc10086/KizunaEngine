package session

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/kaguya/classic"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

type shortAlbum struct {
	tabs []string
	pages []classic.LinkPage
	old, split, readInk bool
}

func (s *Session) loadShortAlbum(params *format.Params, has func(string,string)bool) {
	s.shortAlbum=shortAlbum{}
	if !s.shortTitle || params.Width!=800 { return }
	for _,names:=range []string{
		"あすか 琴音 エミリー その他",
		"美咲 優月 璃菜 その他",
		"吉乃川 綾島 小南 その他",
		"さくら なつき 曖璃 麗子 その他",
		"綾華 百花 ななか その他",
	} {
		tabs:=strings.Fields(names)
		if !has("vrm.arc","cgモード"+tabs[0]+"1.bmp") { continue }
		d:=classic.ReadLinkAlbum(s.root,tabs[0],len(params.CgGroups),len(params.SceneEntries))
		if d==nil || len(d.CG)!=len(tabs) || len(d.Scenes)!=len(tabs) { return }
		a:=shortAlbum{tabs:tabs,pages:d.Pages,old:tabs[0]=="あすか",split:tabs[0]=="美咲" || tabs[0]=="吉乃川"}
		cat:=vrmGalleryCatalog{cg:make([][]vrmGalleryEntry,len(tabs)),scenes:make([][]vrmGalleryEntry,len(tabs))}
		byName:=map[string]int{}
		for i,item:=range params.SceneEntries { byName[strings.ToLower(item.Name)]=i }
		for i:=range tabs {
			for _,v:=range d.CG[i] {
				name:=params.CgGroups[v.ID].Name
				if !strings.EqualFold(name,fmt.Sprintf("cg%03d",v.ID)) { return }
				cat.cg[i]=append(cat.cg[i],vrmGalleryEntry{v.ID,name})
			}
			for _,v:=range d.Scenes[i] {
				id,ok:=byName[v.Label]
				if !ok { return }
				cat.scenes[i]=append(cat.scenes[i],vrmGalleryEntry{id,v.Thumb})
			}
		}
		s.shortAlbum,s.vrmCatalog=a,cat
		return
	}
}

// 早期三列按行填写。后两版按列填写，其中一版把第三列放在
// 角色插画的另一侧。触摸和绘制都使用同一个原始 POINT。
func (a shortAlbum) card(j int) image.Rectangle {
	x,y:=382+j/4*140,58+j%4*110
	if a.old { x,y=377+j%3*147,111+j/3*100 }
	if a.split { x,y=[...]int{92,232,672}[j/4],54+j%4*110 }
	return image.Rect(x,y,x+100,y+75)
}

func (s *Session) shortAlbumButtons() []vrmButton {
	a:=s.shortAlbum
	if s.screen==menuViewer {
		if !a.old { return s.cgmViewerButtons() }
		return []vrmButton{
			{key:"next",label:"次へ",rect:image.Rect(0,0,800,600),enabled:true},
			{key:"previous",label:"前へ",rect:image.Rect(0,0,140,600),enabled:true},
		}
	}
	var buttons []vrmButton
	add:=func(key,label,stem string) {
		over:="ターゲット"
		if a.old { over="重" }
		v:=vrmStates(key,label,"ボタン"+stem,"クリック",over,"クリック","",true)
		v.backdrop=true
		buttons=append(buttons,v)
	}
	mode:="1"
	if s.screen==menuScenes { mode="2" }
	if s.screen==menuMusic { mode="3" }
	if a.old { mode="" }
	if s.screen!=menuScenes { add("scenes","再生",mode+"再生") }
	if s.screen!=menuCG { add("cg","CG",mode+"ｃｇ") }
	if s.screen!=menuMusic { add("music","音楽",mode+"音楽") }
	add("back","タイトル",mode+"ｔｏｐ")
	if s.screen==menuMusic {
		for j,track:=range s.musicTracks {
			stem:=fmt.Sprintf("音楽%02d",j+1)
			if !s.vfs.HasEntry("vrm.arc",stem+"クリック.alp") { break }
			v:=vrmStates("track:"+strconv.Itoa(j),track.label,stem,"クリック","重なり","クリック","",true)
			v.backdrop=true
			if s.bgmTrack==track.fileID { v.base,v.backdrop=stem+"決定.alp",false }
			buttons=append(buttons,v)
		}
		return buttons
	}
	for j,name:=range a.tabs { add("character:"+strconv.Itoa(j),name,name) }
	entries:=s.galleryEntries()
	start:=min(len(entries),max(0,s.menuPage)*12)
	if start>0 { add("previous","前へ","前") }
	if start+12<len(entries) { add("next","次へ","次") }
	for j,e:=range entries[start:min(start+12,len(entries))] {
		v:=vrmButton{key:"item:"+strconv.Itoa(e.index),rect:a.card(j),drawAt:true}
		if s.screen==menuCG {
			group:=s.params.CgGroups[e.index]
			v.label=group.Name
			for _,id:=range group.Items { if s.progress.Refs[id] { v.enabled=true;break } }
		} else {
			v.label=s.params.SceneEntries[e.index].Name
			v.enabled=s.SceneUnlocked(e.index)
		}
		if v.enabled {
			v.base=e.thumbnail+".bmp"
			v.target=e.thumbnail+"on.bmp"
			v.click=v.target
		}
		buttons=append(buttons,v)
	}
	return buttons
}

func (s *Session) drawShortAlbum(now time.Time) {
	a:=s.shortAlbum
	switch s.screen {
	case menuViewer:
		if !a.old { s.drawCGMViewer(now); return }
		group:=s.params.CgGroups[s.galleryItem]
		if s.galleryPart>=0 && s.galleryPart<len(group.Variants) {
			s.drawGalleryAt(s.frame,group.Variants[s.galleryPart],now)
		}
		return
	case menuMusic:
		if a.old { s.vrmSprite("音楽bg.bmp") } else { s.vrmSprite("音楽ｂｇ.bmp") }
		return
	}
	name,prefix:=a.tabs[s.vrmCharacter],"cgモード"
	if s.screen==menuScenes {
		prefix="再生モード"
		if name=="エミリー" { name="エミリ－" }
	}
	s.vrmSprite(prefix+name+strconv.Itoa(s.menuPage+1)+".bmp")
	total, seen := 0, 0
	if s.screen == menuScenes {
		total = len(s.params.SceneEntries)
		for index := range s.params.SceneEntries {
			if s.SceneUnlocked(index) {
				seen++
			}
		}
	} else {
		for _, group := range s.params.CgGroups {
			for _, ref := range group.Items {
				total++
				if s.progress.Refs[ref] {
					seen++
				}
			}
		}
	}
	if total==0 { return }
	x,y:=[3]int{721,700,679},3
	if a.old { x,y=[3]int{727,702,677},61 }
	if a.split {
		// 竖排栏的百分号在下方，按实际位数以 x=372 为中心排版。
		// 水平栏则需要个位始终靠近右侧百分号。
		right:=362+len(strconv.Itoa(seen*100/total))*10-10
		x,y=[3]int{right,right-20,right-40},133
	}
	percent:=seen*100/total
	for j:=0;j<3;j++ {
		s.vrmAt(fmt.Sprintf("数％%d.alp",percent%10),x[j],y)
		percent/=10
		if percent==0 { break }
	}
}

func (s *Session) shortDialogueButtons() []vrmButton {
	var out []vrmButton
	for _,cmd:=range []menuButton{
		{"back","back",len(s.backlog)>0},{"auto","auto",true},{"skip","skip",true},
		{"voice-replay","voice",len(s.lastVoices)>0},{"quick-save","qsave",!s.replaying},
		{"quick-load","qload",s.hasQuickSlots && !s.replaying},{"save","save",!s.replaying},
		{"load","load",s.hasSlots && !s.replaying},{"dialogue-hide","×",true},
	} {
		stem:="メッセ"+cmd.label
		b:=vrmStates(cmd.key,cmd.label,stem,"クリック","ターゲット","クリック","オフ",cmd.enabled)
		b.backdrop=true
		if cmd.key=="auto" && s.vrmAuto || cmd.key=="skip" && s.vrmSkip {
			b.base,b.backdrop=stem+"オン.alp",false
		}
		out=append(out,b)
	}
	return out
}

func (s *Session) shortWindow() {
	if !s.shortAlbum.old {
		if s.camoSettings.PlateColor!=0 {
			s.drawCamoPlate(&s.camoDialoguePlate,"メッセージ板.alp")
		} else if img:=s.vrmImage("メッセージ板.alp");img!=nil {
			s.frame.Blend(&gfx.Surface{W:img.Width,H:img.Height,Pix:img.Pix},img.OffsetX,img.OffsetY,s.vrmOpacity)
		}
	}
	s.vrmSprite("メッセージ枠.alp")
	if s.speaker!="" {
		s.vrmSprite("メッセージ名前板.alp")
		s.vrmSprite("メッセージ名前枠.alp")
		s.vrmSprite("メッセージ名前枠板.alp")
	}
}
