package classic

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/format"
)

// LINK3 的 10 号程序分开处理预览和结算。计量完成时由脚本自己
// 增加瓶数，程序只更新本次命令负责的寄存器。快进也必须提交结果。
func (s *Session) bottleEvent() bool {
	if !strings.HasPrefix(s.file,"汁ゲージ") {
		return false
	}
	v := s.vars
	switch v[14] {
	case 0:
		v[25] = min(3,v[25]+1)
	case 1:
		v[25] = max(0,v[25]-1)
	case 2:
		v[25] = 0
	case 3:
		v[29] = max(0,min(40,v[29]+v[30]))
	case 4:
		v[28] = v[29]
	case 5:
		v[29] = v[28]
	default:
		return false
	}
	s.dirty = true
	return true
}

func (s *Session) bottleImage(name string) *format.Image {
	if s.bottleArt == nil {
		s.bottleArt = make(map[string]*format.Image)
	}
	im,ok := s.bottleArt[name]
	if !ok {
		im = s.art(name)
		s.bottleArt[name] = im
	}
	return im
}

func (s *Session) drawBottleGauge() {
	v := s.vars
	who := int(v[26])
	if who<0 || who>=3 {
		return
	}
	draw := func(name string,x,y int) {
		s.stamp(s.bottleImage(name),x,y,256)
	}
	draw("汁ゲージ"+[...]string{"恭子","涼子","杏子"}[who],722,390)
	draw("本数"+[...]string{"１","２","３"}[min(2,max(0,v[27]))]+"本目",722,437)
	draw("ピンクバー"+[...]string{"０","１","２","MAX"}[min(3,max(0,v[25]))],722,303)
	for j,key := range []string{"暫定汁","決定汁"} {
		im := s.bottleImage(key)
		h := 2*max(0,min(40,int(v[29-j])))
		if im!=nil && h>0 && h<=im.Height {
			part := *im
			part.Height = h
			part.Pix = im.Pix[(im.Height-h)*im.Width*4:]
			s.stamp(&part,754,348+80-h,256)
		}
	}
	n := max(0,min(40,int(v[29])))
	if n>=10 {
		draw("汁数"+strconv.Itoa(n/10),778,336)
		draw("汁数"+strconv.Itoa(n%10),788,336)
	} else {
		draw("汁数"+strconv.Itoa(n),784,336)
	}
	for j:=0;j<3;j++ {
		if actor:=v[31+j]; actor>=0 && actor<3 {
			draw("大瓶"+[...]string{"恭","涼","杏"}[actor],785,443-j*15)
		}
	}
}
