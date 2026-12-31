// 对应 Rust host/gesture.rs 与 gesture/drag.rs。字段编号保留原版对象偏移，
// 方便对照命令契约和共享的拖动/甩动识别状态。
package session

import (
	"fmt"
	"math"
)

type pointerGesture struct {
	fields [77]int32
}

func newPointerGesture() pointerGesture {
	g := pointerGesture{}
	for offset, value := range map[int]int32{32: 64, 36: 90, 40: 4, 96: 700, 112: 1500, 116: 1} {
		g.set(offset, value)
	}
	g.reset()
	return g
}

func (g *pointerGesture) get(offset int) int32 { return g.fields[offset/4] }
func (g *pointerGesture) set(offset int, value int32) { g.fields[offset/4] = value }
func (g *pointerGesture) reset() {
	for _, offset := range []int{44, 88, 172} { g.set(offset,-1) }
	for _, offset := range []int{48,52,72,76,80,84,92,108,120,180,184} { g.set(offset,0) }
}
func (g *pointerGesture) idle() {
	g.set(44,-1)
	g.set(88,-1)
	for _, offset := range []int{48,52,72,76,84,92,120} { g.set(offset,0) }
}
func (g *pointerGesture) enabled() bool {
	for _, at := range []int{0,8,12,16,20} { if g.get(at)==0 { return false } }
	return true
}
func (s *Session) clearGestureEdges() {
	s.pressedAct = [actionCount]bool{}
	s.releasedAct = [actionCount]bool{}
	s.wheelAcc = 0
}
func gestureMeasure(x0,y0,x,y int32) (int32,int32) {
	dx,dy:=x*100-x0*100,y*100-y0*100
	theta:=math.Atan2(float64(dy),float64(dx))
	angle:=int32(theta/math.Pi*-180)
	if angle<0 { angle+=360 }
	angle=(360-angle)%360
	distance:=gestureAbs(dy)
	if dx!=0 { distance=int32(float64(dx)/math.Cos(theta)) }
	return (angle+135)%360,distance/100
}
func gestureAbs(v int32) int32 { if v<0 { return -v }; return v }

func (g *pointerGesture) track(s *Session, side, active, wheelHold, anchor int, base,wheel,previous int32) {
	if g.get(active)==0 {
		if s.pressedAct[side] {
			g.set(anchor,s.pointerX); g.set(anchor+4,s.pointerY)
			g.set(44,-1);g.set(active,1);g.set(92,int32(s.clockMS))
			g.set(100,s.pointerX);g.set(104,s.pointerY);g.set(108,int32(s.clockMS))
		}
		return
	}
	if g.get(wheelHold)==0 && wheel!=0 { g.set(wheelHold,1) }
	if g.get(wheelHold)!=0 {
		switch {
		case s.releasedAct[side]:
			s.clearGestureEdges();g.set(44,-1);g.set(active,0);g.set(wheelHold,0)
		case s.heldAct[side]:
			g.set(80,wheel);s.clearGestureEdges()
		default:
			g.set(44,-1);g.set(active,0);g.set(wheelHold,0);g.set(80,0)
		}
	} else if s.releasedAct[side] {
		angle,distance:=gestureMeasure(g.get(anchor),g.get(anchor+4),s.pointerX,s.pointerY)
		if distance>=g.get(32) {
			g.set(44,min(3,max(0,angle/90))+base);s.clearGestureEdges()
		} else if previous>=0 { s.clearGestureEdges() }
		g.set(active,0)
	} else if !s.heldAct[side] {
		g.set(44,-1);g.set(active,0)
	}
}
func (g *pointerGesture) frame(s *Session) error {
	g.set(44,-1)
	switch g.get(4) {
	case 0:
	case 1: g.frameDrag(s);return nil
	case 2: return fmt.Errorf("cmvs: gesture mode 2 is not modeled by the reference")
	default: return nil
	}
	previous:=g.get(88)
	g.set(80,0);g.set(88,-1)
	if g.get(0)==0 {g.idle();return nil}
	wheel:=int32(0)
	if s.pressedAct[actionWheelUp] || s.releasedAct[actionWheelUp] {wheel=1}
	if s.pressedAct[actionWheelDn] || s.releasedAct[actionWheelDn] {wheel=-1}
	if s.heldAct[actionLeft] && s.heldAct[actionRight] {g.set(84,1)}
	if g.get(84)!=0 {
		if s.releasedAct[actionLeft] || s.releasedAct[actionRight] || wheel!=0 {
			s.clearGestureEdges();g.reset()
		}
		if !s.heldAct[actionLeft] && !s.heldAct[actionRight] {g.set(84,0)}
	}
	if !g.enabled() {g.idle();return nil}
	if g.get(24)!=0 {g.track(s,actionLeft,48,72,56,0,wheel,previous)}
	if g.get(28)!=0 {g.track(s,actionRight,52,76,64,4,wheel,previous)}
	tracking:=g.get(48)!=0 || g.get(52)!=0
	x,y:=s.pointerX,s.pointerY
	if tracking {
		if gestureAbs(x-g.get(100))>=3 || gestureAbs(y-g.get(104))>=3 {
			g.set(100,x);g.set(104,y);g.set(108,int32(s.clockMS))
		}
		if s.clockMS-uint32(g.get(108))>=uint32(g.get(112)) {
			for _, side:=range [][2]int{{48,56},{52,64}} {
				if g.get(side[0])!=0 {g.set(side[1],x);g.set(side[1]+4,y);g.set(44,-1)}
			}
			g.set(100,y);g.set(104,y);g.set(108,int32(s.clockMS))
		}
	}
	if g.get(84)==0 && tracking && s.clockMS-uint32(g.get(92))>=uint32(g.get(96)) {
		for _,side:=range []struct{active,wheel,anchor int;plain,wheeled,base int32}{{48,72,56,98,20,0},{52,76,64,99,21,4}} {
			if g.get(side.active)==0 {continue}
			g.set(88,side.plain)
			if g.get(side.wheel)!=0 {g.set(88,side.wheeled)} else {
				angle,distance:=gestureMeasure(g.get(side.anchor),g.get(side.anchor+4),x,y)
				if distance>=g.get(32) {g.set(88,min(side.base+3,max(side.base,angle/90+side.base)))}
			}
		}
	}
	return nil
}
func (g *pointerGesture) hitRegion(x,y int32) int {
	hit:=-1
	for i:=0;i<6;i++ {
		at:=188+20*i
		left,top:=g.get(at+4),g.get(at+8)
		if g.get(at)!=0 && x>=left && y>=top && x<left+g.get(at+12) && y<top+g.get(at+16) {hit=i}
	}
	return hit
}
func (g *pointerGesture) startDrag(x,y int32, now uint32) {
	for _, at:=range []int{100,132,140,148} {g.set(at,x);g.set(at+4,y)}
	g.set(156,int32(now));g.set(160,int32(now));g.set(172,-1);g.set(120,1)
}
func (g *pointerGesture) frameDrag(s *Session) {
	g.set(80,0);g.set(88,-1)
	if !g.enabled() {g.idle();g.set(172,-1);return}
	x,y:=s.pointerX,s.pointerY
	if g.get(48)==0 {
		if !s.pressedAct[actionLeft] {return}
		g.set(56,x);g.set(60,y);g.set(100,x);g.set(104,y)
		if slot:=g.hitRegion(x,y);slot>=0 {g.set(48,1);g.set(44,-1);g.set(172,-1);g.set(176,int32(slot))}
		return
	}
	if g.get(120)!=0 {g.set(124,x-g.get(100));g.set(128,y-g.get(104))} else {
		diff:=x-g.get(100)
		if g.get(116)!=0 {diff=y-g.get(104)}
		if gestureAbs(diff)>=4 {g.startDrag(x,y,s.clockMS)}
		g.set(124,0);g.set(128,0)
	}
	if g.get(120)!=0 {
		near:=gestureAbs(x-g.get(140))<4 && gestureAbs(y-g.get(144))<4
		if !near || s.clockMS-uint32(g.get(160))>=100 {
			if near {g.set(132,x);g.set(136,y);g.set(156,int32(s.clockMS))}
			g.set(140,x);g.set(144,y);g.set(160,int32(s.clockMS))
		}
	}
	if !s.releasedAct[actionLeft] && s.heldAct[actionLeft] {return}
	if g.get(120)!=0 {
		dx,dy:=x-g.get(132),y-g.get(136)
		distance,axis:=dx,int32(0)
		if gestureAbs(dx)<gestureAbs(dy) {distance,axis=dy,1}
		if gestureAbs(distance)<4 {axis=-1}
		g.set(164,int32(s.clockMS-uint32(g.get(156))));g.set(168,distance);g.set(172,axis)
		s.clearGestureEdges()
	}
	if !s.releasedAct[actionLeft] {g.set(44,-1)}
	g.set(48,0);g.set(120,0)
}

func (s *Session) cmdGesture(c *callCtx) (bool,error) {
	g:=&s.gesture
	switch c.cmd {
	case 0x353,0x359,0x360,0x365,0x367,0x368:
		if _,err:=c.finish(0);err!=nil{return false,err}
		switch c.cmd {
		case 0x353: c.set0(uint32(g.get(44)))
		case 0x360: c.set0(uint32(g.get(88)))
		case 0x359:
			if (g.get(72)!=0)==(g.get(76)!=0){g.set(80,0)}
			c.set0(uint32(g.get(80)));c.setResult(4,boolU32(g.get(76)!=0))
		case 0x365:
			active:=g.get(120)!=0;c.set0b(active)
			if active {for slot,off:=range map[int]int{1:124,2:128,4:100,5:104}{c.setResult(slot,uint32(g.get(off)))}}
			c.setResult(6,uint32(g.get(176)))
		case 0x367: g.set(172,-1)
		case 0x368:
			for slot,off:=range map[int]int{0:172,4:168,5:164,6:176}{c.setResult(slot,uint32(g.get(off)))}
		}
		return false,nil
	case 0x366:
		a,err:=c.args(6);if err!=nil{return false,err}
		if _,err:=c.finish(6);err!=nil{return false,err}
		if a[0]<6 {
			at:=188+int(a[0])*20;g.set(at,int32(boolU32(a[1]!=0)))
			for i,v:=range a[2:] {g.set(at+4*(i+1),int32(v))}
		}
		return false,nil
	case 0x351:
		a,err:=c.args(2);if err!=nil{return false,err}
		if _,err:=c.finish(2);err!=nil{return false,err}
		g.set(24,int32(boolU32(a[0]!=0)));g.set(28,int32(boolU32(a[1]!=0)));g.reset();return false,nil
	case 0x350,0x352,0x356,0x357,0x358,0x35a,0x35b,0x362,0x364,0x369:
		a,err:=c.arg(1);if err!=nil{return false,err}
		if _,err:=c.finish(1);err!=nil{return false,err}
		switch c.cmd {
		case 0x350,0x352,0x356,0x357,0x358:
			offset:=map[uint16]int{0x350:0,0x352:8,0x356:12,0x357:16,0x358:20}[c.cmd]
			g.set(offset,int32(boolU32(a!=0)));g.reset()
		case 0x35a: if a>=1 && a<=90 {g.set(36,int32(a))}
		case 0x35b: if int32(a)>=0 {g.set(32,int32(a))}
		case 0x362: c.set0b(a==1 && g.get(88)>=0)
		case 0x364: g.set(4,int32(a));g.reset()
		case 0x369:
			hit:=g.get(4)==1 && s.pressedAct[actionLeft] && g.hitRegion(s.pointerX,s.pointerY)>=0
			if hit && a!=0 && g.get(120)==0 && g.enabled() {
				g.set(56,s.pointerX);g.set(60,s.pointerY);g.startDrag(s.pointerX,s.pointerY,s.clockMS)
				g.set(44,-1);g.set(124,0);g.set(128,0);g.set(48,1)
			}
			c.set0b(hit)
		}
		return false,nil
	}
	return false,fmt.Errorf("cmvs: unregistered gesture command 0x%x",c.cmd)
}
