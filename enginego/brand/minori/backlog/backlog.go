// Package backlog 维护回看列表的纯状态：当前条目、翻页与滚动条位置。
//
// 绘制、字体和语音播放留在 engine/session；这里不依赖平台，方便把原版的
// “从最新一条往上排、滚轮翻一条、拖滚动条跳转”逐条测试。
package backlog

import "kizuna/enginego/brand/minori/vm"

// GaugeTrackTop 是滚动条轨道相对画布顶部的偏移（138 像素高）。
const (
	GaugeWidth    float32 = 18
	GaugeTrackTop float32 = 499
	GaugeTrackH   float32 = 138
	GaugeBallSize float32 = 14
)

// GaugeRectFor 返回滚动条区域（x0,y0,x1,y1）。
func GaugeRectFor(logicalW, logicalH float32) [4]float32 {
	return [4]float32{logicalW - GaugeWidth, logicalH - 144, logicalW, logicalH}
}

// GaugeTrackTopFor 返回 138 像素轨道在当前画布上的起点。
func GaugeTrackTopFor(logicalH float32) float32 { return logicalH - 141 }

// View 是回看列表的游标。
type View struct {
	entries []vm.BacklogEntry
	index   int
	// DraggingGauge 由界面在拖动滚动条时置位，松开后清空。
	DraggingGauge bool
}

// New 建列表；没有历史时返回 false（原版不打开空回看）。
func New(entries []vm.BacklogEntry) (*View, bool) {
	if len(entries) == 0 {
		return nil, false
	}
	v := &View{entries: append([]vm.BacklogEntry(nil), entries...)}
	v.index = len(v.entries) - 1
	return v, true
}

// Len 是条目数。
func (v *View) Len() int {
	if v == nil {
		return 0
	}
	return len(v.entries)
}

// Index 是当前条目下标。
func (v *View) Index() int {
	if v == nil {
		return 0
	}
	return v.index
}

// Entry 返回指定条目。
func (v *View) Entry(index int) (vm.BacklogEntry, bool) {
	if v == nil || index < 0 || index >= len(v.entries) {
		return vm.BacklogEntry{}, false
	}
	return v.entries[index], true
}

// Current 返回当前条目。
func (v *View) Current() vm.BacklogEntry {
	entry, _ := v.Entry(v.Index())
	return entry
}

// Older 向历史更早的方向移动 count 条。
func (v *View) Older(count int) {
	if v == nil {
		return
	}
	if count < 1 {
		count = 1
	}
	v.index -= count
	if v.index < 0 {
		v.index = 0
	}
}

// Newer 向更新的方向移动；已经在最新一条时返回 false，调用方据此关闭回看。
func (v *View) Newer(count int) bool {
	if v == nil {
		return false
	}
	if count < 1 {
		count = 1
	}
	next := v.index + count
	if next >= len(v.entries) {
		return false
	}
	v.index = next
	return true
}

// Oldest 跳到最旧一条。
func (v *View) Oldest() {
	if v != nil {
		v.index = 0
	}
}

// Newest 跳到最新一条。
func (v *View) Newest() {
	if v != nil {
		v.index = len(v.entries) - 1
	}
}

// SetFromGaugeY 按滚动条上的 y 跳转；y 在轨道外时夹到两端。
func (v *View) SetFromGaugeY(y, logicalH float32) {
	if v == nil || len(v.entries) == 0 {
		return
	}
	ratio := (y - GaugeTrackTopFor(logicalH)) / GaugeTrackH
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	v.index = int(ratio*float32(len(v.entries)-1) + 0.5)
}

// BallYFor 是滚动条圆球在当前画布的 y 坐标。
func (v *View) BallYFor(logicalH float32) float32 {
	if v == nil || len(v.entries) == 0 {
		return GaugeTrackTopFor(logicalH)
	}
	span := GaugeTrackH - GaugeBallSize
	y := float32(span*float32(v.index)/float32(len(v.entries))) - 7
	if y < 0 {
		y = 0
	}
	if y > span {
		y = span
	}
	return y + GaugeTrackTopFor(logicalH)
}
