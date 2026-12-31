package gamesys

import (
	"fmt"
	"image"
)

// The index is the native per-speaker setting slot, in panel order.
// Empty slots are generic cast controls with no dedicated preview clip.
var earlyVoices = map[string][]string{
	"KA-065":  {"nam", "yom", "set", "hik", "yuz", "", ""},
	"KA-0071": {"sio", "rio", "suz", "air", "kar", ""},
	"KA-0073": {"mik", "nat", "mak", "tom", "nar", "har", "", ""},
	"KA-0075": {"kag", "mit", "hin", "", ""},
	"KA-0079": {"iri", "cre", "aya", "eir", "sar", "sor", "", ""},
	"KA-0081": {"hon", "kan", "ren", "nin", "aoi", "mid", "", ""},
	"KA-0083": {"kyo", "ain", "mam", "mih", "", ""},
	"KA-0085": {"mom", "aya", "air", "sae"},
	"KA-0087": {"rin", "hik", "san", "man", "aki", "aka", "", ""},
	"KA-0098": {"iro","asa","mah","yuu"},
	"KA-0101": {"sak","miy","iti"},
	"KA-0111": {"sat","tih","sor"},
	"KA-0102": {"min","ren","hut","koy",""},
	"KA-0099": {"har","nar","tug","suz","",""},
	"KA-0095": {"kok","yut","miy","you","kae","azu","",""},
	"KA-0089": {"kya","rei","sio","mik","tak"},
	"KA-0093": {"mit","miy","suz","nat"},
}

// These panels bake the labels into the background. Only the mark is
// a sprite, but clicking the adjacent caption must change the same field.
func (s *Session) earlyMark(x,y,width,offset,level int) {
	name := "setting/con_chbox"
	on := s.env.enabled(offset) != (offset == 0x350)
	if level >= 0 {
		name = "setting/con_radiobutton"
		on = s.env.value(offset) == level
	}
	frames := s.menuArt(name)
	index := 0
	if on && len(frames)>1 {
		index = 1
	}
	r := frames[index].rect
	c := s.menu.add(fmt.Sprintf("option:%x:%d",offset,level),positioned(frames[index:index+1],x-r.Dx()/2,y-r.Dy()/2))
	c.bounds = image.Rect(x-14,y-14,x+width,y+14)
	c.offset,c.level = offset,level
}

func (s *Session) earlySoundSettings() {
	product := s.progress.product
	x,y,dy,muteX,muteDY := 166,216,66,85,0
	cx,cy,cy2 := 78,546,600
	main,person := "snd","chara"
	switch product {
	case "KA-0111":
		x,y,dy,muteX,person = 301,190,56,220,"snd"
	case "KA-0102","KA-0099","KA-0095":
		x,y,dy,muteX,muteDY = 80,193,74,37,-20
		cx,cy,cy2 = 59,536,578
		if product != "KA-0102" {
			x,cy2,main,person = 37,565,"chara","charavolume"
		}
	case "KA-0089":
		x,y,dy,muteX = 266,134,55,190
		cx,cy,cy2 = 110,435,495
	case "KA-0093":
		x,y,dy,muteX,main = 290,166,49,214,"chara"
		cx,cy,cy2 = 116,442,490
	}
	if product == "KA-0111" {
		s.settingLabel("a",0x10,-1,false)
		s.settingLabel("b",0x350,-1,true)
	} else {
		s.earlyMark(cx,cy,290,0x10,-1)
		s.earlyMark(cx,cy2,310,0x350,-1)
	}
	for i, mute := range []int{8,12,20,24} {
		s.addGauge(main,x,y+i*dy,0x74+4*i,100,false)
		s.addMute("snd",muteX,y+i*dy+muteDY,mute)
	}
	for i, prefix := range earlyVoices[product] {
		col,row := i%2,i/2
		gx,gy := 668+col*374,310+row*224
		mx,my,sx,sy := gx-18,gy-32,gx+52,gy-32
		switch product {
		case "KA-0101":
			gx,gy = 552+249*i,576
			mx,my,sx,sy = gx-17,535,gx+64,535
		case "KA-0111":
			gx,gy = 602+225*i,456
			mx,my,sx,sy = gx+121,508,gx+121,545
		case "KA-0102","KA-0099","KA-0095":
			gx,gy = 648+col*415,251+row*148
			if product == "KA-0095" {
				gy = 185+row*138
			}
			mx,my,sx,sy = gx+7,gy-30,gx+91,gy-30
		case "KA-0089":
			gx,gy = 670,140+i*90
			mx,my,sx,sy = 639,gy,896,gy
		case "KA-0093":
			gx,gy = 780,166+i*108
			mx,my,sx,sy = 720,gy-11,720,gy+24
		}
		s.addGauge(person,gx,gy,0x22c+4*i,100,false)
		s.addMute("chara",mx,my,0x9c+4*i)
		if prefix != "" && prefix != "tak" {
			s.addMute("chara",sx,sy,0x164+4*i)
		}
	}
}

func (s *Session) earlyMessageSettings() {
	product := s.progress.product
	offsets := []int{0x40,0x44,0x3c,0x48,0x28,0x88}
	x,y,pitch,x2,y2 := 482,209,52,482,534
	rx,ry,rx2,ry2,step := 1004,255,1004,468,50
	gx,gy,gap,group := 130,244,105,"mes"
	switch product {
	case "KA-0102","KA-0099","KA-0095":
		x,y,pitch,x2,y2 = 543,219,36,910,215
		rx,ry,rx2,ry2,step = 619,485,989,485,36
		gx,gy,gap = 118,233,92
		if product != "KA-0102" {
			gx,group = 99,"message"
		}
	case "KA-0089","KA-0093":
		offsets[0],offsets[1],offsets[2] = 0x3c,0x40,0x44
		x,y,pitch,x2,y2 = 380,134,44,380,410
		rx,ry,rx2,ry2,step = 810,164,810,360,46
		gx,gy,gap,group = 59,170,108,"chara"
		if product == "KA-0093" {
			x,y,pitch,x2 = 399,171,41,399
			rx,ry,rx2,ry2,step = 786,191,786,371,42
			gx,gy,gap,group = 96,199,97,"mes"
		}
	}
	for i, offset := range offsets {
		if i < 4 {
			s.earlyMark(x,y+i*pitch,320,offset,-1)
		} else {
			s.earlyMark(x2,y2+(i-4)*pitch,320,offset,-1)
		}
	}
	for i, limit := range []int{100,5000,255} {
		s.earlyMark(rx,ry+i*step,215,0x4c,i)
		s.earlyMark(rx2,ry2+i*step,215,0x50,i)
		if i == 2 && group == "message" {
			group = "window"
		}
		s.addGauge(group,gx,gy+i*gap,0x1c+i*4,limit,i==2)
	}
}

func (s *Session) earlyScreenSettings() {
	x,x2,y,step := 86,326,221,72
	cx,cx2,ex,ex2,ey,gap := 714,951,76,491,533,52
	switch s.progress.product {
	case "KA-0102","KA-0099","KA-0095":
		x,x2,step = 164,377,48
		cx,cx2,ex,ex2,ey,gap = 689,913,165,533,464,48
		s.earlyMark(810,464,185,0x364,1280)
		s.earlyMark(810,512,185,0x364,1024)
	case "KA-0089","KA-0093":
		x,x2,y,step = 48,256,180,53
		cx,cx2,ex,ex2,ey,gap = 548,755,60,434,416,53
	default:
		s.earlyMark(798,553,185,0x364,1280)
		s.earlyMark(1016,553,185,0x364,1024)
	}
	for i, shortcut := range []int{3,2,1,5,0,4} {
		s.earlyMark(x+i/3*(x2-x),y+i%3*step,190,0x54,shortcut)
	}
	for i, offset := range []int{0x58,0x68,0x5c,0x60,0x64,0x6c} {
		s.earlyMark(cx+i/3*(cx2-cx),y+i%3*step,190,offset,-1)
	}
	for i, offset := range []int{0x38,0x2c,0x30,0x34} {
		s.earlyMark(ex+i/2*(ex2-ex),ey+i%2*gap,235,offset,-1)
	}
}
