package engine

// Rect 是左上右下的浮点矩形（右下不含），与参考实现一致。
type Rect [4]float32

// InRect 报告点是否在矩形内；右/下边界不含。
func InRect(x, y float32, r Rect) bool {
	return x >= r[0] && x < r[2] && y >= r[1] && y < r[3]
}

// SelectChoiceRect 是选项按钮的版面：宽最多 800，垂直在画面 42% 处居中。
func SelectChoiceRect(logicalW, logicalH float32, count, index int) Rect {
	w := min32(800, logicalW-80)
	const h, gap = 52, 18
	total := float32(count)*h + float32(maxInt(count-1, 0))*gap
	startY := max32(logicalH*0.42-total*0.5, 40)
	x0 := (logicalW - w) * 0.5
	y0 := startY + float32(index)*(h+gap)
	return Rect{x0, y0, x0 + w, y0 + h}
}

// SelectHitTest 返回命中的选项下标；没有命中返回 -1。
func SelectHitTest(logicalW, logicalH float32, count int, x, y float32) int {
	for i := 0; i < count; i++ {
		if InRect(x, y, SelectChoiceRect(logicalW, logicalH, count, i)) {
			return i
		}
	}
	return -1
}

// MenuReleaseCommit 只有按下与松开落在同一项时才提交，避免拖出按钮仍触发。
func MenuReleaseCommit(pressed, released int) int {
	if pressed >= 0 && pressed == released {
		return released
	}
	return -1
}

// GalleryWheelSteps 把宿主滚轮增量换算成图库滚动像素。
func GalleryWheelSteps(dx, dy float32) (int32, int32) {
	return int32(-dx * 50), int32(-dy * 50)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
