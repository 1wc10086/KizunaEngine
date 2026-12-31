package classic

import (
	"math"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
)

// 本地地面、屋顶和墙面共用同一组采样坐标。方向变化才重画视图，
// 按钮悬停只需要重叠绘制原生控件，不重新解压纹理或遍历迷宫。
func (d *dungeonFloor) render() {
	const w,h = 800,600
	const focal = 480.0
	pix := d.view.Pix
	v := dungeonDirs[d.dir]
	px,py := float64(d.x)+0.5,float64(d.y)+0.5
	fx,fy := float64(v.x),float64(v.y)
	for y:=h/2; y<h; y++ {
		dist := (focal/2)/(float64(y-h/2)+0.5)
		sx,sy := -fy*dist/focal,fx*dist/focal
		x0,y0 := px+dist*fx-w/2*sx,py+dist*fy-w/2*sy
		light := int(256/(1+dist*0.12))
		for x:=0; x<w; x++ {
			u,t := x0-math.Floor(x0),y0-math.Floor(y0)
			sampleDungeon(pix,4*(y*w+x),d.texture[0],u,t,light)
			sampleDungeon(pix,4*((h-y-1)*w+x),d.texture[1],u,t,light)
			x0,y0 = x0+sx,y0+sy
		}
	}
	for x:=0; x<w; x++ {
		plane := (float64(x-w/2)+0.5)/focal
		dx,dy := fx-fy*plane,fy+fx*plane
		ix,iy := d.x,d.y
		ax,ay := math.Abs(1/dx),math.Abs(1/dy)
		tx,ty := 0.5*ax,0.5*ay
		stepX,stepY := 1,1
		if dx<0 { stepX = -1 }
		if dy<0 { stepY = -1 }
		dist,u := 0.0,0.0
		side := false
		for !d.blocked(ix,iy) {
			side = tx<ty
			if side {
				ix,dist,tx = ix+stepX,tx,tx+ax
			} else {
				iy,dist,ty = iy+stepY,ty,ty+ay
			}
		}
		if side {
			u = py+dist*dy
		} else {
			u = px+dist*dx
		}
		u -= math.Floor(u)
		light := int(256/(1+dist*0.12))
		if side {
			light = light*7/8
		}
		span := focal/dist
		top := float64(h/2)-span/2
		for y:=max(0,int(math.Ceil(top))); y<min(h,int(top+span)); y++ {
			sampleDungeon(pix,4*(y*w+x),d.texture[2],u,(float64(y)-top)/span,light)
		}
	}
	d.drawFloorMap()
}

func sampleDungeon(dst []byte, off int, im *format.Image, u,v float64, light int) {
	x,y := int(u*float64(im.Width)),int(v*float64(im.Height))
	p := 4*(min(im.Height-1,y)*im.Width+min(im.Width-1,x))
	src := im.Pix[p:p+4]
	out := dst[off:off+4]
	out[0],out[1],out[2],out[3] = byte(int(src[0])*light>>8),byte(int(src[1])*light>>8),byte(int(src[2])*light>>8),255
}

func (d *dungeonFloor) drawFloorMap() {
	if d.tiles[0]==nil {
		return
	}
	surface := gfx.Surface{W:d.view.Width,H:d.view.Height,Pix:d.view.Pix}
	draw := func(im *format.Image,x,y int) {
		if im!=nil {
			surface.Blit(&gfx.Surface{W:im.Width,H:im.Height,Pix:im.Pix},x,y)
		}
	}
	for yy:=-4; yy<=4; yy++ {
		for xx:=-4; xx<=4; xx++ {
			x,y := d.x+xx,d.y+yy
			im := d.tiles[0]
			if x>=0 && x<30 && y>=0 && y<30 {
				i := y*30+x
				if xx*xx+yy*yy<=5 {
					d.visited[i] = true
				}
				if d.visited[i] {
					im = d.tiles[1]
					if !d.blocked(x,y) {
						im = d.tiles[2]
					}
				}
			}
			if xx==0 && yy==0 {
				im = d.markers[d.dir]
			}
			left, top := 620+(xx+4)*18, 21+(yy+4)*18
			draw(im, left, top)
			if xx == 0 && yy == 0 || x < 0 || x >= 30 || y < 0 || y >= 30 { continue }
			j := y*30 + x
			if !d.visited[j] { continue }
			id := d.cells[j]
			if d.locked[j] && !d.fired[j] && d.symbols[22] != nil { id = 22 }
			if int(id) < len(d.symbols) && d.symbols[id] != nil {
				v := d.symbols[id]
				surface.Blend(&gfx.Surface{W:v.Width, H:v.Height, Pix:v.Pix}, left, top, 256)
			}
		}
	}
}
