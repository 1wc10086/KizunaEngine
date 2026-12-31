package classic

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

type link3Album struct {
	tabs []string
	cg, replay [][]LinkAlbumItem
	files map[string]bool
	wide bool
}

func (s *Session) readLink3Album(p program) *link3Album {
	if s.vfs==nil { return nil }
	a:=&link3Album{files:map[string]bool{}}
	switch {
	case s.vfs.HasEntry("vrm.arc","cgモード恭子1.bmp"):
		a.wide=true
		a.tabs=strings.Fields("恭子 涼子 杏子 悠 クリ その他")
		a.cg=p.albumRows(0x4f13f0,0,6,12,100)
		a.replay=p.albumRows(0x4f15f8,0x4fd948,6,8,58)
	case s.vfs.HasEntry("vrm.arc","cgモード小桃1.bmp"):
		a.tabs=strings.Fields("小桃 蛍 遥 雫 すみれ その他")
		a.cg=p.albumRows(0x4f3520,0,6,16,108)
		a.replay=p.albumRows(0x4f3758,0x4f5f18,6,8,62)
	default:return nil
	}
	if a.cg==nil || a.replay==nil { return nil }
	// 编号存在空洞。只要求实际被页签引用的剧本可读取。
	for _,row:=range a.replay {
		for _,v:=range row {
			if !s.vfs.HasEntry("scr.arc",v.Label) { return nil }
			a.files[v.Label]=true
		}
	}
	return a
}

func (s *Session) openLink3Album() *partsAlbum {
	d:=s.linkAlbum
	a:=&partsAlbum{partsAlbumLayout:partsAlbumLayout{pages:d.tabs},entries:make([][]partsCard,len(d.tabs))}
	ids:=map[string]int{}
	if s.panel.page=="gallery" {
		s.panel.images=s.Scenes()
		for i,v:=range s.panel.images { if v.Unlocked { ids[v.Name]=i } }
	}
	for i:=range d.tabs {
		if s.panel.page=="replay" {
			for _,v:=range d.replay[i] {
				a.entries[i]=append(a.entries[i],partsCard{thumb:v.Thumb,file:v.Label})
			}
			continue
		}
		for _,v:=range d.cg[i] {
			name:=fmt.Sprintf("cg%03d",v.ID)
			c:=partsCard{thumb:name}
			if id,ok:=ids[name];ok { c.ids=[]int{id} }
			a.entries[i]=append(a.entries[i],c)
		}
	}
	if !a.buildLink3(s) { return nil }
	return a
}

func (a *partsAlbum) buildLink3(s *Session) bool {
	d:=s.linkAlbum
	prefix,other:="cgモード","再生"
	if s.panel.page=="replay" { prefix,other="再生モード","ｃｇ" }
	bg:=s.art(prefix+a.pages[a.tabIndex]+strconv.Itoa(a.pageIndex+1))
	if bg==nil || bg.Width!=800 || bg.Height!=600 { return false }
	a.base=&gfx.Surface{W:bg.Width,H:bg.Height,Pix:bg.Pix}
	a.hover=map[string]*format.Image{}
	a.items=nil
	stamp:=func(im *format.Image,x,y int) {
		if im!=nil { a.base.Blend(&gfx.Surface{W:im.Width,H:im.Height,Pix:im.Pix},x,y,256) }
	}
	control:=func(key,label string) {
		stem,suffix:="ボタン"+label,"重なり"
		if d.wide {
			suffix="重"
			if label=="次" || label=="前" { stem=label }
		}
		im:=s.art(stem+"クリック")
		if im==nil { return }
		a.items=append(a.items,button(key,label,im.OffsetX,im.OffsetY,im.Width,im.Height))
		if h:=s.art(stem+suffix);h!=nil { a.hover[key]=h }
	}
	for j,label:=range d.tabs { control("album:"+strconv.Itoa(j),label) }
	control("back","ｔｏｐ")
	control("album-switch",other)
	control("album-music","音楽")
	entries:=a.entries[a.tabIndex]
	start:=a.pageIndex*12
	if start>0 { control("prev","前") }
	if start+12<len(entries) { control("next","次") }
	for j:=start;j<min(start+12,len(entries));j++ {
		v:=entries[j]
		x,y:=377+j%3*147,111+j%12/3*100
		if d.wide {
			x,y=336+j%3*167,117+j%12/3*100
			if s.panel.page=="replay" { x-=18 }
		}
		key:="album-cell:"+strconv.Itoa(j)
		r:=button(key,"",x,y,100,75)
		r.Enabled=len(v.ids)>0 || v.file!="" && s.finishedScenes[v.file]
		if r.Enabled {
			stamp(s.art(v.thumb),x,y)
			if h:=s.art(v.thumb+"on");h!=nil { a.hover[key]=placed(h,x,y) }
		}
		a.items=append(a.items,r)
	}
	// 两种背景共用同一块回收率栏，百分号在底图里。
	value:=s.albumRate(a)
	a.rateDrawn=true
	for x:=727;x>=677;x-=25 {
		digit:=s.art("数％"+strconv.Itoa(value%10))
		if digit==nil { a.rateDrawn=false; break }
		stamp(digit,x,61)
		value/=10
		if value==0 { break }
	}
	return true
}

// 只解析活动目录中的原版进度。两个版本没有长度头，必须先用
// 对应程序的目录验证版本，再验证整个标志区。回想编号不含分页空位。
func (s *Session) readLink3Progress(root string, p program, a *link3Album) {
	dir := core.FindChildDirectory(root, "Save")
	if dir == "" {
		return
	}
	start, count, scenes := 254, 776, 62
	if a.wide {
		start, count, scenes = 256, 1463, 58
	}
	path := filepath.Join(dir, "env.ini")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(start+count+scenes) {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) != start+count+scenes {
		return
	}
	for _, flag := range b[start:] {
		if flag > 1 {
			return
		}
	}
	for _, page := range a.replay {
		for _, v := range page {
			if b[start+count+v.ID] != 0 {
				s.finishedScenes[v.Label] = true
			}
		}
	}
	s.allCG = true
	for i, flag := range b[start:start+count] {
		if flag == 0 {
			s.allCG = false
			continue
		}
		// 宽版每个差分由七个文件指针构成。只有首列是可单独选取的底图。
		if a.wide {
			name := p.name(0x4f2f78 + 28*uint32(i))
			if strings.HasSuffix(name, ".cgd") {
				s.viewed[strings.TrimSuffix(name, ".cgd")] = true
			}
		}
	}
}
