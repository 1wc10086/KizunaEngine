package classic

import (
	"fmt"
	
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/core"
)

// 初代的每层独占一个 DAN 条目，续作把各层及其控制表放到同一个
// MAP 容器里。两者都使用 30×30 网格，但事件号的偏移和格子类型不同。
type dungeonFloor struct {
	sequel bool
	level, floorLabel int
	arg, target [900]int
	cells [900]byte
	event [900]int
	visited, fired, locked [900]bool
	switchTo [900]uint16
	symbols [23]*format.Image
	x, y, dir int
	texture [3]*format.Image
	markers [4]*format.Image
	tiles [3]*format.Image
	controls []storyButton
	view *format.Image
}

func parseDungeonFloor(data []byte, sequel bool, floor int) (*dungeonFloor,error) {
	d := &dungeonFloor{sequel:sequel, x:-1, level:floor}
	stride := 8
	if sequel {
		// 900 格后紧跟一个同宽的层尾记录。每层余下的 288 字节
		// 属于所有地图之后的附表，不能把它们算进下一层起点。
		const section = 901*40
		if len(data)<44 || string(data[:4])!="\x03MAP" || num(data[4:])!=100 {
			return nil,bad
		}
		count := num(data[8:])
		if floor<0 || floor>=count || count>(len(data)-44)/(section+288) {
			return nil,bad
		}
		data,stride = data[12+section*floor:],40
		d.floorLabel = num(data[36000+8:]) + 1
		if d.floorLabel < 1 || d.floorLabel > count { return nil, bad }
	} else if len(data)!=7200 || floor<0 {
		return nil,bad
	}
	for j := range d.cells {
		row := data[j*stride:][:stride]
		d.cells[j],d.event[j] = row[0],int(row[1])
		if !sequel && (row[0] == 6 || row[0] == 3 || row[0] == 8 || row[0] == 13) {
			d.arg[j], d.target[j] = int(row[2]), int(row[3])
		}
		if sequel {
			d.arg[j],d.event[j],d.target[j] = num(row[8:]),num(row[12:]),num(row[16:])
			if row[0] == 21 && d.event[j] >= 0 && d.event[j] < 4 {
				d.x,d.y = j%30,j/30
			}
		}
	}
	d.bindSwitches()
	if !sequel {
		for j,v := range d.cells {
			if v==9 && floor==0 {
				d.x,d.y = j%30,j/30
				break
			}
		}
		// C01_00 的 PE 起点 (14,2) 以左下角为原点。
		if d.x==14 && d.y==28 && !d.blocked(14,27) { d.y-- }
	}
	if d.x<0 {
		// 非入口层从与上一层配对的楼梯落地，具体坐标由换层方传入。
		for j,v := range d.cells {
			if v==9 || v==10 {
				d.x,d.y = j%30,j/30
				break
			}
		}
	}
	if d.x<0 {
		// 无楼梯入口的地图由主程序指定出生点。先选择有效落脚格，
		// 等 openDungeon 校验已登记的坐标后再向宿主提交画面。
		for j,v:=range d.cells {
			if v==2 { d.x,d.y=j%30,j/30;break }
		}
	}
	if d.x<0 || d.blocked(d.x,d.y) {
		return nil,bad
	}
	if sequel && d.cells[d.y*30+d.x] == 21 {
		d.dir = d.event[d.y*30+d.x]
		return d, nil
	}
	for dir,p := range dungeonDirs {
		if !d.blocked(d.x+p.x,d.y+p.y) {
			d.dir = dir
			break
		}
	}
	return d,nil
}

var dungeonDirs = [4]partsPoint{{0,-1},{1,0},{0,1},{-1,0}}

func (d *dungeonFloor) blocked(x,y int) bool {
	if x < 0 || x >= 30 || y < 0 || y >= 30 {
		return true
	}
	j := y*30 + x
	return d.cells[j] < 2 || d.locked[j] && !d.fired[j]
}

func (s *Session) dungeonImage(group,name string) *format.Image {
	data,err := s.read(group,name+"."+group)
	if err!=nil {
		return nil
	}
	return keyedPicture(data,group=="parts")
}

func (s *Session) equipDungeonView(d *dungeonFloor, theme int) error {
	sequel := d.sequel
	suffix := ""
	if sequel { suffix = "_low" }
	file := s.expedition.file
	for j,key := range []string{"floor","roof","wall"} {
		im := s.dungeonImage("dan",fmt.Sprintf("%02d_%s%s",theme,key,suffix))
		if im==nil && theme!=1 { im=s.dungeonImage("dan","01_"+key+suffix) }
		if im==nil {
			return fmt.Errorf("kaguya: %s missing %s texture",file,key)
		}
		d.texture[j] = im
	}
	for j,key := range []string{"nothing","wall","way"} {
		d.tiles[j] = s.dungeonImage("parts","minimap_"+key)
	}
	for j,key := range []string{"forward","right","back","left"} {
		d.markers[j] = s.dungeonImage("parts","minimap_"+key)
	}
	icons := map[int]string{3:"chute", 8:"door", 9:"up", 10:"down", 13:"switch", 16:"bossdoor"}
	if sequel {
		icons = map[int]string{3:"chute", 4:"damage", 7:"door", 9:"up", 10:"down", 21:"exit", 22:"door_locked"}
	}
	for id, name := range icons {
		im := s.dungeonImage("parts", "minimap_"+name)
		if im != nil && im.Width <= 18 && im.Height <= 18 { d.symbols[id] = im }
	}
	// 续作方向键的目的坐标来自 APS3。初代使用地图方向图块。
	for j,key := range []string{"foward","turnleft","turnright","back","left","right"} {
		b := storyButton{place:j}
		if sequel {
			f := s.partFrames("dungeon_cursor_"+key,0,0)
			if len(f)>0 {
				b.normal = f[0]
			}
			if len(f)>1 {
				b.over = f[1]
			}
		} else if j<4 {
			im := d.markers[[]int{0,3,1,2}[j]]
			if im!=nil {
				point := [...]partsPoint{{391,426},{332,486},{450,486},{391,540}}[j]
				icon := *im
				if icon.Width>60 {
					point.x, point.y = 400-icon.Width/2,600-icon.Height
				}
				b.normal = placed(&icon,point.x,point.y)
			}
		}
		if b.normal!=nil {
			d.controls = append(d.controls,b)
		}
	}
	if len(d.controls)<4 {
		return fmt.Errorf("kaguya: %s missing direction controls",file)
	}
	d.view = &format.Image{Width:800,Height:600,Pix:make([]byte,800*600*4)}
	return nil
}

func (s *Session) showDungeon() error {
	d := s.dungeon
	s.expedition.begin("walk")
	d.render()
	if err := s.directPage(d.view); err!=nil {
		return err
	}
	s.world.dungeon = true
	for _,b := range d.controls {
		s.addMapButton(b, [...]string{"前進","左を向く","右を向く","後退","左移動","右移動"}[b.place])
	}
	s.dungeonHUD()
	return nil
}

func (s *Session) stepDungeon(action int) (core.Step,error) {
	if action<0 || action>5 {
		return s.expeditionAction(action)
	}
	d := s.dungeon
	if d==nil {
		return s.fail(bad)
	}
	switch action {
	case 1,2:
		d.dir = (d.dir+[]int{0,3,1}[action])%4
	case 0,3,4,5:
		v := dungeonDirs[(d.dir+[]int{0,0,0,2,3,1}[action])%4]
		x,y := d.x+v.x,d.y+v.y
		if !d.blocked(x,y) {
			d.x,d.y = x,y
			return s.enterCell(y*30+x)
		}
	default:
		return s.fail(bad)
	}
	d.render()
	s.down,s.focus,s.dirty = false,"",true
	return s.step,nil
}
