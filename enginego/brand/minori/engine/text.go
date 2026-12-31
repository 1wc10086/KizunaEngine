// Package engine 负责把 Minori 的 VM、舞台与宿主协议接起来。
//
// 本包不直接解码音频/视频，也不把字形栅格进帧：音频与影片以事件交给
// Flutter，文字以 core.TextRun 交给宿主字体。session 只是 core.Engine 的
// 适配层，品牌逻辑集中在这里。
package engine

import (
	"math"

	"kizuna/enginego/brand/minori/text"
	"kizuna/enginego/core"
)

// TextCollector 收集一帧里要交给宿主的文字 run。
//
// Minori 的文字在合成阶段才按消息窗布局产生，宿主每帧取一次；复用底层
// 切片避免每句对白都分配一份新的 run 列表。
type TextCollector struct {
	runs []core.TextRun
}

// Reset 清空上一帧，保留容量。
func (c *TextCollector) Reset() { c.runs = c.runs[:0] }

// Add 追加一个已排版的 run。
//
// text.Run 的颜色是 0..1 的 RGBA；协议用 0xAARRGGBB，所以在边界一次转换。
// Ruby 由排版层已经拆成独立 run，这里不再处理。
func (c *TextCollector) Add(run text.Run, fallbackColor uint32) {
	if run.Text == "" {
		return
	}
	color := fallbackColor
	if run.Color != nil {
		color = ColorARGB(*run.Color)
	}
	c.runs = append(c.runs, core.TextRun{
		Text:  run.Text,
		X:     int32(math.Round(float64(run.X))),
		Y:     int32(math.Round(float64(run.Y))),
		Size:  int32(math.Round(float64(run.Size))),
		Color: color,
	})
}

// AddCore 追加一条已经带协议字段的 run（例如引擎自绘 UI 的按钮文字）。
func (c *TextCollector) AddCore(run core.TextRun) {
	if run.Text != "" {
		c.runs = append(c.runs, run)
	}
}

// Runs 返回本帧的只读快照；切片在下一次 Reset 前有效。
func (c *TextCollector) Runs() []core.TextRun { return c.runs }

// ColorARGB 把 0..1 的 RGBA 转成协议使用的 0xAARRGGBB。
func ColorARGB(c text.Color) uint32 {
	channel := func(v float32) uint32 {
		v = float32(math.Max(0, math.Min(1, float64(v))))
		return uint32(math.Round(float64(v) * 255))
	}
	return channel(c[3])<<24 | channel(c[0])<<16 | channel(c[1])<<8 | channel(c[2])
}
