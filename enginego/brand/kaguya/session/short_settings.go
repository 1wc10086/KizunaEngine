package session

import (
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/kaguya/classic"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 控件 ID 在不同 PropertySheet 页重复使用，必须先选对话框再查 ID。
// 空键控件仍按资源显示，但不会把未识别按钮交给剧情或删除存档。
var shortControls = map[int]map[int]string{
	102:{1200:"shadow",1201:"antialias",1202:"cut-voice",1203:"skip-unread",1204:"skip-choice",1205:"skip-voice",1206:"skip-effects",
		1503:"@speed",1504:"@wait",1300:"short-ink:0",1301:"short-ink:1",1500:"@R",1501:"@G",1502:"@B",1100:"short-default:ink"},
	104:{1200:"hide-replay",1503:"@opacity",1500:"@R",1501:"@G",1502:"@B",1100:"short-default:window"},
	105:{1200:"mute:bgm",1201:"mute:effects",1202:"mute:voice",1500:"@bgm",1501:"@effects",1502:"@voice",1206:"loop"},
	106:{1200:"thumb",1201:"autosave",1202:"ask-quick-save",1203:"ask-quick-load",1204:"history"},
	107:{1200:"hide-startup",1201:"freeze-animation",1202:"disable-effects",1203:"freeze-choice",1500:"@effect"},
	108:{1200:"hide-name"},
	210:{1011:"mute:bgm",1012:"@bgm",1013:"mute:effects",1015:"@effects",1016:"mute:voice",1018:"@voice",2000:"loop"},
	211:{1021:"skip-unread",1022:"skip-choice",1023:"skip-voice",1024:"skip-effects",1025:"hide-replay",1027:"freeze-animation"},
	212:{1000:"shadow",1001:"antialias",1008:"@speed",1009:"@wait",1010:"cut-voice"},
	216:{2003:"thumb",2002:"autosave",2000:"ask-quick-save",2001:"ask-quick-load"},
	217:{1028:"disable-effects",1029:"@effect"},
}

func (s *Session) shortPage() *classic.LinkPage {
	if s.screen!=menuSettings || len(s.shortAlbum.pages)==0 { return nil }
	return &s.shortAlbum.pages[min(max(0,s.vrmSettingsTab),len(s.shortAlbum.pages)-1)]
}

func (s *Session) shortInk() *uint32 {
	if p:=s.shortPage();p!=nil && p.ID==104 { return &s.camoSettings.PlateColor }
	if s.shortAlbum.readInk { return &s.vrmDialogue.readColor }
	return &s.vrmDialogue.color
}

func (s *Session) shortLevel(key string) (int,int) {
	switch key {
	case "@speed":return 3-s.linkSpeedIndex(),3
	case "@wait":return s.advanced.wait,4
	case "@opacity":return 256-s.vrmOpacity,256
	case "@effect":return s.advanced.effectSpeed,3
	case "@R","@G","@B":
		return int(*s.shortInk()>>(8*strings.IndexByte("BGR",key[1])))&255,255
	}
	return s.originalVolume(key[1:]),100
}

func (s *Session) applyShortLevel(key string, n int) error {
	s.invalidate()
	switch key {
	case "@speed":s.vrmTextInterval=linkIntervals[3-n];return s.saveLINKDisplay()
	case "@wait":s.advanced.wait=n;return s.saveAdvanced("wait")
	case "@opacity":s.vrmOpacity=256-n;return s.saveLINKDisplay()
	case "@effect":s.advanced.effectSpeed=n;return s.saveAdvanced("effect-speed")
	case "@R","@G","@B":
		ink:=s.shortInk()
		s.camoDialoguePlate=nil
		shift:=8*strings.IndexByte("BGR",key[1])
		*ink=0xff000000 | *ink &^ (uint32(255)<<shift) | uint32(n)<<shift
		return s.saveShortColors()
	}
	return s.writeOriginalVolume(key[1:],n)
}

func (s *Session) shortLevelPointer(op uint32,key string,x,y int32) (bool,error) {
	if s.shortPage()==nil { return false,nil }
	if strings.HasPrefix(s.vrmPressed,"@") { key=s.vrmPressed }
	if !strings.HasPrefix(key,"@") || (op!=pointerPress && op!=pointerTap && s.vrmPressed!=key) { return false,nil }
	for _,v:=range s.shortSettings(false) {
		if v.key!=key { continue }
		r:=v.rect
		_,limit:=s.shortLevel(key)
		pos,span:=int(x)-r.Min.X-6,r.Dx()-12
		if r.Dy()>r.Dx() { pos,span=r.Max.Y-6-int(y),r.Dy()-12 }
		if span<=0 { return true,nil }
		s.vrmVolumeDrag=min(limit,max(0,(pos*limit+span/2)/span))
		s.invalidate()
		if op==pointerTap || op==pointerRelease {
			s.vrmPressed=""
			return true,s.applyShortLevel(key,s.vrmVolumeDrag)
		}
		s.vrmPressed=key
		return true,nil
	}
	return false,nil
}

// 由同一份对话框模板构建绘制矩形与触摸区域。这里的控件坐标是
// 对话框单位，不能直接套用 1280×720 版本的像素位置。
func (s *Session) shortSettings(draw bool) []vrmButton {
	p:=s.shortPage()
	if p==nil { return nil }
	var buttons []vrmButton
	add:=func(key,label string,r image.Rectangle,active bool) {
		if key!="" { buttons=append(buttons,vrmButton{key:key,label:label,rect:r,enabled:true}) }
		if !draw { return }
		x,y:=r.Min.X,r.Min.Y
		cx,cy:=x+r.Dx()/2,y+r.Dy()/2
		color:=uint32(0xff141414)
		if strings.HasPrefix(key,"@") {
			n,m:=s.shortLevel(key)
			if key==s.vrmPressed { n=s.vrmVolumeDrag }
			if r.Dy()>r.Dx() {
				s.frame.FillRect(cx-1,y+6,3,r.Dy()-12,0xff777777)
				s.frame.FillRect(cx-9,r.Max.Y-11-(r.Dy()-12)*n/m,19,10,0xff265d95)
			} else {
				s.frame.FillRect(x+6,cy-1,r.Dx()-12,3,0xff777777)
				s.frame.FillRect(x+1+(r.Dx()-12)*n/m,cy-9,10,18,0xff265d95)
			}
			return
		}
		if strings.HasPrefix(key,"pref:") || strings.HasPrefix(key,"mute:") || strings.HasPrefix(key,"short-ink:") {
			s.frame.FillRect(x,cy-6,13,13,0xff727272)
			s.frame.FillRect(x+1,cy-5,11,11,0xffffffff)
			if active { s.frame.FillRect(x+3,cy-3,7,7,0xff115ea9) }
			x+=17
		} else if key!="" {
			fill:=uint32(0xffd9d9d9)
			if active || key==s.menuHover { fill=0xffffffff }
			s.frame.FillRect(x,y,r.Dx(),r.Dy(),0xff707070)
			s.frame.FillRect(x+1,y+1,r.Dx()-2,r.Dy()-2,fill)
			x+=5
		} else { color=0xff656565 }
		if label=="" { return }
		size:=min(16,max(9,r.Dy()-2),max(9,(r.Max.X-x)/utf8.RuneCountInString(label)))
		s.vrmText(label,x,cy+size/2,size,color)
	}
	if draw { s.frame.FillRect(12,10,776,580,0xffeeeeee) }
	tabW:=752/len(s.shortAlbum.pages)
	for j,t:=range s.shortAlbum.pages {
		add("tab:"+strconv.Itoa(j),t.Title,image.Rect(24+j*tabW,20,24+(j+1)*tabW,54),j==s.vrmSettingsTab)
	}
	scale:=min(3000,736000/p.W,470000/p.H)
	left,top:=400-p.W*scale/2000,296-p.H*scale/2000
	for _,c:=range p.Controls {
		x,y:=left+c.X*scale/1000,top+c.Y*scale/1000
		r:=image.Rect(x,y,x+c.W*scale/1000,y+c.H*scale/1000)
		key:=shortControls[p.ID][c.ID]
		if p.ID==105 {
			// PE 实测：11/13 的循环复选框是 1206（标签 音声をループして再生する），
			// 17/19 的循环复选框是 1204；其余 1204（如类型别效果的 ON 复选框）不能映射成 loop。
			switch {
			case c.ID==1206:
				if strings.ReplaceAll(c.Label,"&","")=="音声をループして再生する" { key="loop" } else { key="" }
			case c.ID==1204:
				if strings.ReplaceAll(c.Label,"&","")=="音声をループして再生する" { key="loop" } else { key="" }
			}
		}
		checked:=false
		if flag:=s.preference(key);flag!=nil {
			checked=*flag
			key="pref:"+key+":"+strconv.Itoa(boolValue(!checked))
		} else if strings.HasPrefix(key,"mute:") {
			checked=s.originalVolume(key[5:])>0
		} else if strings.HasPrefix(key,"short-ink:") { checked=s.shortAlbum.readInk==(key=="short-ink:1") }
		if c.Class==128 && c.Style&15==7 {
			if draw {
				s.frame.FillRect(x,y,r.Dx(),1,0xffb0b0b0)
				s.vrmText(c.Label,x+5,y+6,13,0xff333333)
			}
			continue
		}
		add(key,strings.ReplaceAll(c.Label,"&",""),r,checked)
	}
	add("back","OK",image.Rect(637,546,768,581),false)
	return buttons
}

func (s *Session) saveShortColors() error {
	path := filepath.Join(s.root, "Save", "env.ini")
	data, err := readSlotBytes(path, 1<<20)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	colors := [3]uint32{s.vrmDialogue.color, s.vrmDialogue.readColor, s.camoSettings.PlateColor}
	if !format.EarlyEnvironment(data) || !format.SetCamoColors(data, colors) {
		return nil
	}
	return writeSaveAtomically(path, data)
}

func (s *Session) shortDefault(which string) (core.Step,error) {
	if which=="window" {
		s.camoSettings.PlateColor=0
		s.camoDialoguePlate=nil
		s.vrmOpacity=defaultVRMOpacity(s.params)
		s.invalidate()
		if err := s.saveLINKDisplay(); err != nil { return s.step, err }
		return s.step, s.saveShortColors()
	}
	s.vrmDialogue=originalVRMDialogueStyle(s.params)
	s.invalidate()
	return s.step, s.saveShortColors()
}
