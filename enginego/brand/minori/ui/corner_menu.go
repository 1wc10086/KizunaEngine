package ui

// CornerMenu implements the original flat gameMenu*.png overlay. It expands
// from the lower right corner and preserves the original five button positions.
type CornerMenu struct {
	state uint8
	ticks int
	alpha [5]uint8
	hover [5]bool
	pressed int
	CornerPause bool
	StopAdvance bool
}

var CornerButtons = [5][4]float32{
	{869,497,52,39}, {946,478,50,51}, {958,553,36,27},
	{918,583,33,34}, {873,557,37,37},
}

var CornerImages = [5]string{
	"gameMenuSkip.png", "gameMenuQSave.png", "gameMenuSystem.png",
	"gameMenuLoad.png", "gameMenuSave.png",
}

const (
	cornerClosed uint8 = iota
	cornerOpening
	cornerOpen
	cornerClosing
)

func (m *CornerMenu) Visible() bool { return m.state!=cornerClosed }

func (m *CornerMenu) Hide() {
	*m=CornerMenu{pressed:-1}
}

func (m *CornerMenu) close() {
	if m.Visible() {
		m.state=cornerClosing
		m.ticks=0
		m.hover=[5]bool{}
		m.pressed=-1
	}
}

func cornerButtonAt(x,y float32) int {
	for i,b:=range CornerButtons {
		if subdirInside([4]float32{b[0],b[1],b[0]+b[2],b[1]+b[3]},x,y) { return i }
	}
	return -1
}

func cornerSaveGuard(i int) bool { return i==1 || i==3 || i==4 }

func (m *CornerMenu) Tick(allowed,prohibit bool,x,y float32) {
	if !allowed && (m.state==cornerOpen || m.state==cornerOpening) { m.close() }
	switch m.state {
	case cornerOpening:
		m.ticks++
		if m.ticks*10>=172 { m.state=cornerOpen }
	case cornerClosing:
		m.ticks++
		if 172-m.ticks*20<=1 { m.Hide() }
	case cornerOpen:
		hit:=cornerButtonAt(x,y)
		for i:=range m.alpha {
			m.hover[i]=i==hit && !(prohibit && cornerSaveGuard(i))
			target:=165
			if m.hover[i] { target=255 }
			v:=int(m.alpha[i])
			if v<target { v=min(v+2,target) } else { v=max(v-2,target) }
			m.alpha[i]=uint8(v)
		}
	}
}

func (m *CornerMenu) Background(dx,dy float32) ([4]float32,float32,bool) {
	w,h,a:=172,169,255
	switch m.state {
	case cornerClosed: return [4]float32{},0,false
	case cornerOpening:
		w,h=min(172,m.ticks*10),min(169,m.ticks*10)
		a=max(1,200*w/172)
	case cornerClosing:
		w,h=max(1,172-m.ticks*20),max(1,169-m.ticks*20)
	}
	return [4]float32{1018-float32(w)+dx,625-float32(h)+dy,float32(w),float32(h)},float32(a)/255,true
}

func (m *CornerMenu) Button(i int,dx,dy float32) ([4]float32,float32,bool) {
	if m.state!=cornerOpen || i<0 || i>=len(CornerButtons) { return [4]float32{},0,false }
	rect:=CornerButtons[i]
	rect[0]+=dx
	rect[1]+=dy
	if m.hover[i] {
		rect[0]-=rect[2]/4
		rect[1]-=rect[3]/4
		rect[2]*=1.5
		rect[3]*=1.5
	}
	return rect,float32(m.alpha[i])/255,true
}

// Pointer returns an optional command and whether the story input is consumed.
func (m *CornerMenu) Pointer(op uint32,x,y float32,allowed,prohibit bool) (int,bool) {
	if m.state==cornerClosed {
		if subdirInside([4]float32{984,600,1024,640},x,y) {
			m.StopAdvance=true
			m.CornerPause=!allowed
			if allowed { m.state=cornerOpening;m.ticks=0;m.pressed=-1 }
			return -1,op==1 || op==3
		}
		return -1,false
	}
	if m.state!=cornerOpen { return -1,false }
	hit:=cornerButtonAt(x,y)
	if hit<0 {
		if !subdirInside([4]float32{858,465,1024,640},x,y) { m.close() }
		return -1,false
	}
	if prohibit && cornerSaveGuard(hit) { return -1,true }
	switch op {
	case 1: m.pressed=hit
	case 2:
		if m.pressed==hit { m.close();return hit,true }
		m.pressed=-1
	case 3: m.close();return hit,true
	case 7: m.pressed=-1
	}
	return -1,true
}
