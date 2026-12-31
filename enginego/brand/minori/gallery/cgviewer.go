package gallery

// CgViewer 是全屏看图的窗口状态：当前图、滚动位置与淡入淡出。
type CgViewer struct {
	Names   []string
	Idx     int
	Fade    uint16
	Closing bool
	WinX    int32
	WinY    int32
}

// NewCgViewer 打开一组图，从第一张开始。
func NewCgViewer(names []string) *CgViewer {
	return &CgViewer{Names: names}
}

// Current 返回当前图名。
func (v *CgViewer) Current() (string, bool) {
	if v == nil || v.Idx < 0 || v.Idx >= len(v.Names) {
		return "", false
	}
	return v.Names[v.Idx], true
}

// Advance 对应参考实现：先补到可见的淡入值，再切下一张；
// 已经是最后一张时进入关闭状态并返回 false。
func (v *CgViewer) Advance() bool {
	if v.Fade < 50 {
		v.Fade = 50
		return true
	}
	if v.Idx+1 < len(v.Names) {
		v.Idx++
		v.Fade = 0
		v.WinX = 0
		v.WinY = 0
		return true
	}
	v.Closing = true
	return false
}

// Scroll 平移大图的窗口；具体夹取由宿主按图片与逻辑尺寸完成。
func (v *CgViewer) Scroll(dx, dy int32) {
	v.WinX += dx
	v.WinY += dy
}

// Tick 推进淡入或关闭；关闭淡出结束的那一帧返回 true，宿主据此丢弃 viewer。
func (v *CgViewer) Tick() bool {
	if v.Closing {
		if v.Fade == 0 {
			return false
		}
		v.Fade = saturatingSub16(v.Fade, 2)
		return v.Fade == 0
	}
	if v.Fade < 50 {
		v.Fade++
	}
	return false
}

// Alpha 是当前透明度 0..1。
func (v *CgViewer) Alpha() float32 {
	return float32(v.Fade) / 50.0
}

func saturatingSub16(v, sub uint16) uint16 {
	if v < sub {
		return 0
	}
	return v - sub
}
