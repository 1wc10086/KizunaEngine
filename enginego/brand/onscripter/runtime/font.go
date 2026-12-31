package runtime

// Font 对应 FontInfo 的排版状态。字形缓存属于引擎，多个字体状态可共享同一个游戏字体文件。
type Font struct {
	Color [3]uint8

	OnColor     [3]uint8
	OffColor    [3]uint8
	NoFileColor [3]uint8

	FontSizeXY [2]int
	TopXY      [2]int
	NumXY      [2]int
	XY         [2]int
	OldXY      [2]int
	PitchXY    [2]int
	WaitTime   int

	IsBold            bool
	IsShadow          bool
	IsTransparent     bool
	IsNewlineAccepted bool

	WindowColor [3]uint8

	LineOffsetXY [2]int
	RubyOnFlag   bool
	TateyokoMode int
}

// NewFont 构造并复位。
func NewFont() Font {
	f := Font{
		Color:       [3]uint8{255, 255, 255},
		OnColor:     [3]uint8{255, 255, 255},
		OffColor:    [3]uint8{170, 170, 170},
		NoFileColor: [3]uint8{85, 85, 153},
	}
	f.Reset()
	return f
}

// Reset 对应 FontInfo::reset。
func (f *Font) Reset() {
	f.TateyokoMode = YokoMode
	f.Clear()
	f.IsBold = true
	f.IsShadow = true
	f.IsTransparent = true
	f.IsNewlineAccepted = false
}

// OpenFont 校验字体几何，游戏字体由引擎统一加载。
func (f *Font) OpenFont() bool {
	return f.FontSizeXY[0] > 0 && f.FontSizeXY[1] > 0
}

// SetTateyokoMode 切换横排/竖排。
func (f *Font) SetTateyokoMode(mode int) {
	f.TateyokoMode = mode
	f.Clear()
}

// GetTateyokoMode 返回排版方向。
func (f *Font) GetTateyokoMode() int { return f.TateyokoMode }

// HalfWidthUnits 计算一段剧本编码文本占多少个半角格。
//
// 原版用 TTF 的真实字宽推进；字形绘制交给 Flutter 后，Go 侧仍要决定
// 折行与坐标，所以统一按"双字节字符 = 2 格、单字节 = 1 格"排版。
// 这与原版 drawChar 的 advanceCharInHankaku(2/1) 完全一致。
func (e *Engine) HalfWidthUnits(text []byte) int {
	units := 0
	for i := 0; i < len(text); {
		n := e.Script.CharLen(text, i)
		if n > 1 {
			units += 2
		} else {
			units++
		}
		i += n
	}
	return units
}

// MeasureText 按字体 pitch 估算像素宽度。
func (e *Engine) MeasureText(f *Font, text []byte) int {
	axis := f.TateyokoMode
	if axis < 0 || axis > 1 {
		axis = 0
	}
	return e.HalfWidthUnits(text) * f.PitchXY[axis] / 2
}

// GetRemainingLine 返回当前页还能放几行。
func (f *Font) GetRemainingLine() int {
	if f.TateyokoMode == YokoMode {
		return f.NumXY[1] - f.XY[1]/2
	}
	return f.NumXY[1] - f.NumXY[0] + f.XY[0]/2 + 1
}

// X 返回当前横坐标（含 ruby 偏移）。
func (f *Font) X(useRubyOffset bool) int {
	x := f.XY[0]*f.PitchXY[0]/2 + f.TopXY[0] + f.LineOffsetXY[0]
	if useRubyOffset && f.RubyOnFlag && f.TateyokoMode == TateMode {
		x += f.FontSizeXY[0] - f.PitchXY[0]
	}
	return x
}

// Y 返回当前纵坐标（含 ruby 偏移）。
func (f *Font) Y(useRubyOffset bool) int {
	y := f.XY[1]*f.PitchXY[1]/2 + f.TopXY[1] + f.LineOffsetXY[1]
	if useRubyOffset && f.RubyOnFlag && f.TateyokoMode == YokoMode {
		y += f.PitchXY[1] - f.FontSizeXY[1]
	}
	return y
}

// SetXY 设置坐标；-1 表示保持。
func (f *Font) SetXY(x, y int) {
	if x != -1 {
		f.XY[0] = x * 2
	}
	if y != -1 {
		f.XY[1] = y * 2
	}
}

// Clear 回到行首。
func (f *Font) Clear() {
	if f.TateyokoMode == YokoMode {
		f.SetXY(0, 0)
	} else {
		f.SetXY(f.NumXY[0]-1, 0)
	}
	f.LineOffsetXY[0], f.LineOffsetXY[1] = 0, 0
}

// NewLine 换行。
func (f *Font) NewLine() {
	if f.TateyokoMode == YokoMode {
		f.XY[0] = 0
		f.XY[1] += 2
	} else {
		f.XY[0] -= 2
		f.XY[1] = 0
	}
	f.LineOffsetXY[0], f.LineOffsetXY[1] = 0, 0
}

// SetLineArea 设置可用的列/行数。
func (f *Font) SetLineArea(num int) {
	f.NumXY[f.TateyokoMode] = num
	f.NumXY[1-f.TateyokoMode] = 1
}

// IsEndOfLine 报告是否到达行尾。
func (f *Font) IsEndOfLine(margin int) bool {
	return f.XY[f.TateyokoMode]+margin >= f.NumXY[f.TateyokoMode]*2
}

// IsLineEmpty 报告当前行是否还没有字符。
func (f *Font) IsLineEmpty() bool { return f.XY[f.TateyokoMode] == 0 }

// AdvanceCharInHankaku 以半角为单位前进。
func (f *Font) AdvanceCharInHankaku(offset int) {
	f.XY[f.TateyokoMode] += offset
}

// AddLineOffset 为 ruby 调整行偏移。
func (f *Font) AddLineOffset(offset int) {
	f.LineOffsetXY[f.TateyokoMode] += offset
}

// CalcUpdatedArea 对应 FontInfo::calcUpdatedArea。
func (f *Font) CalcUpdatedArea(startXY [2]int) Rect {
	var r Rect
	if f.TateyokoMode == YokoMode {
		if startXY[1] == f.XY[1] {
			r.X = f.TopXY[0] + f.PitchXY[0]*startXY[0]/2
			r.W = f.PitchXY[0]*(f.XY[0]-startXY[0])/2 + 1
		} else {
			r.X = f.TopXY[0]
			r.W = f.PitchXY[0] * f.NumXY[0]
		}
		r.Y = f.TopXY[1] + startXY[1]*f.PitchXY[1]/2
		r.H = f.FontSizeXY[1] + f.PitchXY[1]*(f.XY[1]-startXY[1])/2
		if f.RubyOnFlag {
			r.H += f.PitchXY[1] - f.FontSizeXY[1]
		}
	} else {
		r.X = f.TopXY[0] + f.PitchXY[0]*f.XY[0]/2
		r.W = f.FontSizeXY[0] + f.PitchXY[0]*(startXY[0]-f.XY[0])/2
		if f.RubyOnFlag {
			r.W += f.FontSizeXY[0] - f.PitchXY[0]
		}
		if startXY[0] == f.XY[0] {
			r.Y = f.TopXY[1] + f.PitchXY[1]*startXY[1]/2
			r.H = f.PitchXY[1]*(f.XY[1]-startXY[1])/2 + 1
		} else {
			r.Y = f.TopXY[1]
			r.H = f.PitchXY[1] * f.NumXY[1]
		}
		f.NumXY[0] = (f.XY[0]-startXY[0])/2 + 1
	}
	return r
}

// AddShadeArea 扩展阴影区域。
func (f *Font) AddShadeArea(r *Rect, dx, dy, dw, dh int) {
	r.X += dx
	r.Y += dy
	r.W += dw
	r.H += dh
}

// InitRuby 为注音布局：把 ruby 字体定位到正文上方并返回两侧的余量。
func (f *Font) InitRuby(bodyInfo *Font, bodyCount, rubyCount int) int {
	if (f.TateyokoMode == YokoMode && bodyCount+bodyInfo.XY[0]/2 >= bodyInfo.NumXY[0]-1) ||
		(f.TateyokoMode == TateMode && bodyCount+bodyInfo.XY[1]/2 > bodyInfo.NumXY[1]) {
		bodyInfo.NewLine()
	}
	f.TopXY[0] = bodyInfo.X(true)
	f.TopXY[1] = bodyInfo.Y(true)
	f.PitchXY[0] = f.FontSizeXY[0]
	f.PitchXY[1] = f.FontSizeXY[1]

	margin := 0
	if f.TateyokoMode == YokoMode {
		f.TopXY[1] -= f.FontSizeXY[1]
		f.NumXY[0] = rubyCount
		f.NumXY[1] = 1
	} else {
		f.TopXY[0] += bodyInfo.FontSizeXY[0]
		f.NumXY[0] = 1
		f.NumXY[1] = rubyCount
	}
	if rubyCount*f.FontSizeXY[f.TateyokoMode] >= bodyCount*bodyInfo.PitchXY[f.TateyokoMode] {
		margin = (rubyCount*f.FontSizeXY[f.TateyokoMode] - bodyCount*bodyInfo.PitchXY[f.TateyokoMode] + 1) / 2
	} else {
		offset := 0
		if rubyCount > 0 {
			offset = (bodyCount*bodyInfo.PitchXY[f.TateyokoMode] - rubyCount*f.FontSizeXY[f.TateyokoMode] + rubyCount) / (rubyCount * 2)
		}
		f.TopXY[f.TateyokoMode] += offset
		f.PitchXY[f.TateyokoMode] += offset * 2
	}
	bodyInfo.LineOffsetXY[f.TateyokoMode] += margin
	f.Clear()
	return margin
}
