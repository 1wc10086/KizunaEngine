package runtime

import "math"

// Animation 对应 AnimationInfo.h：一张可动画的图片（背景、立绘、精灵、文字层等）。
type Animation struct {
	TransMode    int
	DefaultAlpha uint8
	LayerNo      int

	DirectColor    [3]uint8
	PalletteNumber int
	Color          [3]uint8

	OrigPos   Rect // 缩放前的位置和大小
	Pos       Rect // 当前 cell 的位置和大小
	AffinePos Rect // 仿射变换的左上角与宽高

	NumOfCells     int
	CurrentCell    int
	Direction      int
	DurationList   []int
	ColorList      [][3]uint8
	LoopMode       int
	IsAnimatable   bool
	IsSingleLine   bool
	IsTightRegion  bool
	IsRubyDrawable bool

	FileName     string
	MaskFileName string

	Visible         bool
	AbsFlag         bool
	AffineFlag      bool
	Trans           int
	ImageName       string
	SurfaceName     string
	MaskSurfaceName string
	ImageSurface    *Surface
	AlphaBuf        []uint8
	TextureFormat   uint32

	ScaleX, ScaleY, Rot int
	Mat, InvMat         [2][2]int
	CornerXY            [4][2]int
	BoundingRect        Rect
	BlendingMode        int
	CosI, SinI          int

	FontSizeXY [2]int
	FontPitch  [2]int
	NextTime   int

	Param    int
	MaxParam int
	MaxWidth int
}

// ScalePosXY 对应 AnimationInfo::scalePosXY：按缩放比更新显示位置。
func (a *Animation) ScalePosXY(ratio1, ratio2 int) {
	a.Pos.X = a.OrigPos.X * ratio1 / ratio2
	a.Pos.Y = a.OrigPos.Y * ratio1 / ratio2
}

// ScalePosWH 对应 AnimationInfo::scalePosWH：按缩放比更新显示尺寸。
func (a *Animation) ScalePosWH(ratio1, ratio2 int) {
	a.Pos.W = a.OrigPos.W * ratio1 / ratio2
	a.Pos.H = a.OrigPos.H * ratio1 / ratio2
}

// NewAnimation 等价于 C++ 的 new AnimationInfo()：先构造再 reset，
// 保证 TransMode/Direction/Mat 等默认值与原版一致。
func NewAnimation() *Animation {
	a := &Animation{}
	a.Reset()
	return a
}

// Reset 对应 AnimationInfo::reset。
func (a *Animation) Reset() {
	a.Remove()
	a.Trans = -1
	a.DefaultAlpha = 0xff
	a.OrigPos.X, a.OrigPos.Y = 0, 0
	a.Pos.X, a.Pos.Y = 0, 0
	a.Visible = false
	a.AbsFlag = true
	a.ScaleX, a.ScaleY, a.Rot = 0, 0, 0
	a.BlendingMode = BlendNormal
	a.FontSizeXY[0], a.FontSizeXY[1] = -1, -1
	a.FontPitch[0], a.FontPitch[1] = -1, -1
	a.Mat[0][0], a.Mat[0][1] = 1024, 0
	a.Mat[1][0], a.Mat[1][1] = 0, 1024
	a.LayerNo = -1
}

// DeleteImageName 清空图片名。
func (a *Animation) DeleteImageName() { a.ImageName = "" }

// SetImageName 设置图片名。
func (a *Animation) SetImageName(name string) {
	a.ImageName = name
}

// DeleteSurface 释放位图与 alpha 缓冲。
func (a *Animation) DeleteSurface(deleteSurfaceName bool) {
	if deleteSurfaceName {
		a.SurfaceName = ""
		a.MaskSurfaceName = ""
	}
	a.ImageSurface = nil
	a.AlphaBuf = nil
}

// Remove 对应 AnimationInfo::remove。
func (a *Animation) Remove() {
	a.DeleteImageName()
	a.DeleteSurface(true)
	a.RemoveTag()
}

// RemoveTag 清空标签相关字段（cell 数、颜色、文件名等）。
func (a *Animation) RemoveTag() {
	a.DurationList = nil
	a.ColorList = nil
	a.FileName = ""
	a.MaskFileName = ""
	a.CurrentCell = 0
	a.NumOfCells = 0
	a.NextTime = 0
	a.IsAnimatable = false
	a.IsSingleLine = true
	a.IsTightRegion = true
	a.IsRubyDrawable = false
	a.Direction = 1
	a.Color[0], a.Color[1], a.Color[2] = 0, 0, 0
}

// ProceedAnimation 推进一帧动画；返回是否发生变化。
func (a *Animation) ProceedAnimation(currentTime int) bool {
	if !a.Visible || !a.IsAnimatable || a.NextTime > currentTime {
		return false
	}
	changed := false
	for a.NextTime <= currentTime {
		if a.LoopMode != 3 && a.NumOfCells > 0 {
			a.CurrentCell += a.Direction
			changed = true
		}
		if a.CurrentCell < 0 { // loop_mode 必须是 2
			if a.NumOfCells == 1 {
				a.CurrentCell = 0
			} else {
				a.CurrentCell = 1
			}
			a.Direction = 1
		} else if a.CurrentCell >= a.NumOfCells {
			if a.LoopMode == 0 {
				a.CurrentCell = 0
			} else if a.LoopMode == 1 {
				a.CurrentCell = a.NumOfCells - 1
				changed = false
			} else {
				a.CurrentCell = a.NumOfCells - 2
				if a.CurrentCell < 0 {
					a.CurrentCell = 0
				}
				a.Direction = -1
			}
		}
		if a.CurrentCell >= 0 && a.CurrentCell < len(a.DurationList) {
			a.NextTime += a.DurationList[a.CurrentCell]
			if a.DurationList[a.CurrentCell] <= 0 {
				a.NextTime = currentTime
				break
			}
		} else {
			break
		}
	}
	return changed
}

// SetCell 选择 cell（越界会夹到合法范围）。
func (a *Animation) SetCell(cell int) {
	if cell < 0 {
		cell = 0
	} else if cell >= a.NumOfCells {
		cell = a.NumOfCells - 1
	}
	a.CurrentCell = cell
}

// CalcAffineMatrix 计算正向/逆向仿射矩阵与包围盒（对应原版同名函数）。
func (a *Animation) CalcAffineMatrix() {
	cosI, sinI := 1024, 0
	if a.Rot != 0 {
		cosI = int(1024.0 * math.Cos(-math.Pi*float64(a.Rot)/180))
		sinI = int(1024.0 * math.Sin(-math.Pi*float64(a.Rot)/180))
	}
	a.CosI, a.SinI = cosI, sinI
	a.Mat[0][0] = cosI * a.ScaleX / 100
	a.Mat[0][1] = -sinI * a.ScaleY / 100
	a.Mat[1][0] = sinI * a.ScaleX / 100
	a.Mat[1][1] = cosI * a.ScaleY / 100

	minXY := [2]int{0, 0}
	maxXY := [2]int{0, 0}
	for i := 0; i < 4; i++ {
		cX := -a.AffinePos.W / 2
		if i >= 2 {
			cX = a.AffinePos.W / 2
		}
		cY := -a.AffinePos.H / 2
		if (i+1)&2 != 0 {
			cY = a.AffinePos.H / 2
		}
		if a.ScaleX < 0 {
			cX = -cX
		}
		if a.ScaleY < 0 {
			cY = -cY
		}
		a.CornerXY[i][0] = (a.Mat[0][0]*cX+a.Mat[0][1]*cY)/1024 + a.Pos.X
		a.CornerXY[i][1] = (a.Mat[1][0]*cX+a.Mat[1][1]*cY)/1024 + a.Pos.Y
		if i == 0 || minXY[0] > a.CornerXY[i][0] {
			minXY[0] = a.CornerXY[i][0]
		}
		if i == 0 || maxXY[0] < a.CornerXY[i][0] {
			maxXY[0] = a.CornerXY[i][0]
		}
		if i == 0 || minXY[1] > a.CornerXY[i][1] {
			minXY[1] = a.CornerXY[i][1]
		}
		if i == 0 || maxXY[1] < a.CornerXY[i][1] {
			maxXY[1] = a.CornerXY[i][1]
		}
	}
	a.BoundingRect = Rect{X: minXY[0], Y: minXY[1], W: maxXY[0] - minXY[0] + 1, H: maxXY[1] - minXY[1] + 1}

	denom := a.ScaleX * a.ScaleY
	if denom == 0 {
		return
	}
	a.InvMat[0][0] = a.Mat[1][1] * 10000 / denom
	a.InvMat[0][1] = -a.Mat[0][1] * 10000 / denom
	a.InvMat[1][0] = -a.Mat[1][0] * 10000 / denom
	a.InvMat[1][1] = a.Mat[0][0] * 10000 / denom
}

// GetAlpha 返回图片在屏幕坐标 (x,y) 处的 alpha。
func (a *Animation) GetAlpha(x, y int) uint8 {
	if a.ImageSurface == nil {
		return 0
	}
	x -= a.Pos.X
	y -= a.Pos.Y
	offsetX := 0
	if a.NumOfCells > 0 {
		offsetX = (a.ImageSurface.W / a.NumOfCells) * a.CurrentCell
	}
	p := a.ImageSurface.At(offsetX+x, y)
	return Alpha(p)
}
