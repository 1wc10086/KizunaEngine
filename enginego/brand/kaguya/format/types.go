package format

// Image 是引擎内部统一的图像表示：BGRA8888、原点左上、行优先。
//
// 为什么统一成 BGRA：原版 Graphics.dll 的输出格式就是 BGRA（DIB 32bpp），
// wire 层再统一转 RGBA。中间不换成 RGBA 可以少一次全图遍历，1280×720 的
// 每帧遍历在 Android 上是实打实的 3.7MB 内存带宽。
type Image struct {
	Width  int
	Height int
	// OffsetX/OffsetY 是原版锚点（AP-2/AP-3 头里带），用于立绘定位；
	// 其余格式为 0。
	OffsetX int
	OffsetY int
	Pix     []byte // len == Width*Height*4
}

// Mount 是一个需要挂载的封包（来自 params.dat 的 Install 表）。
// Name 是逻辑名（如 "bgd.arc"），Source 是原始介质说明（如 "DVD-ROM"）。
type Mount struct {
	Name   string
	Source string
}
