package game

// DialogueVisuals 描述对白窗口的"装饰层"：立绘与 cutin 行。
//
// 这些数据来自引擎（位置、素材名、动画参数），实际像素由宿主绘制：
// Go 不栅格化立绘，也不画文字，只告诉 Flutter 画什么、画在哪。
type DialogueVisuals struct {
	// PortraitDepth 1 = 窗口下方，2 = 窗口上方；0 表示不画立绘。
	PortraitDepth int
	Cutin         bool
	Portraits     []PortraitVisual
	Rows          []CutinRowVisual
}

// PortraitVisual 是一张立绘：素材名 + 画布坐标 + 可选动画参数。
type PortraitVisual struct {
	Image         string
	X, Y          int
	Width, Height int
	AnimationType int
	Frames        int
	Speed         int
	WaitMin       int
	WaitMax       int
}

// CutinRowVisual 是 cutin 消息的一行：文字偏移、窗口背景与配色。
type CutinRowVisual struct {
	Positioned  bool
	X, Y        int
	FontDelta   int
	WindowType  int
	WindowX     int
	WindowY     int
	PadX        int
	PadY        int
	StepX       int
	StepY       int
	WindowRows  int
	WindowColor uint32
	WindowImage string
}
