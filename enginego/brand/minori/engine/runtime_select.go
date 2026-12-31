package engine

import (
	"math"

	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/vm"
	"kizuna/enginego/core"
)

// composeChoices 把选项菜单画进帧并由引擎自己命中。
//
// 为什么不交给 Flutter 的 ChoicesLayer：本品牌声明了 engineMessageWindow，
// 宿主会把选项层一起隐藏；而且 Minori 原版选项贴的是 SelectBlur/SelectFocus
// 素材，坐标属于引擎。文字仍作为 TextRun 交给宿主字体。
func (r *Runtime) composeChoices() {
	if r.VM == nil || !r.VM.State().Is(vm.RunStateAwaitSelect) {
		return
	}
	choices := r.choices
	if len(choices) == 0 {
		choices = r.VM.State().Choices
	}
	if len(choices) == 0 {
		return
	}
	metrics := r.textMetrics()
	blur := r.image("SelectBLur.png")
	focus := r.image("SelectFocus.png")
	for i, choice := range choices {
		rect := SelectChoiceRect(float32(r.Width), float32(r.Height), len(choices), i)
		drawRect := [4]float32{rect[0], rect[1], rect[2]-rect[0], rect[3]-rect[1]}
		hovered := i == r.selectHover
		if hovered && focus != nil {
			r.drawImage("SelectFocus.png", drawRect, 1, gfx.BlendNormal)
		} else if blur != nil {
			r.drawImage("SelectBLur.png", drawRect, 1, gfx.BlendNormal)
		} else {
			alpha := byte(150)
			if hovered {
				alpha = 210
			}
			r.drawSolid(drawRect, [4]uint8{0, 0, 0, alpha})
		}
		size := float32(24)
		width := float32(0)
		for _, runeValue := range choice.Text {
			width += metrics.Advance(runeValue, size)
		}
		tx := rect[0] + max32((rect[2]-rect[0]-width)*0.5, 24)
		baseline := rect[1] + (rect[3]-rect[1])*0.5 + size*0.35
		color := uint32(0xFFFFFFFF)
		if hovered {
			color = 0xFFFFE08A
		}
		r.collector.AddCore(coreTextRun(choice.Text, tx, baseline, size, color))
	}
}

// moveSelect 在选项之间循环移动键盘焦点。
func (r *Runtime) moveSelect(direction int) {
	count := len(r.choices)
	if count == 0 && r.VM != nil {
		count = len(r.VM.State().Choices)
	}
	if count == 0 {
		return
	}
	r.selectHover = (r.selectHover + direction + count) % count
}

// chooseSelect 提交一个选项，并立即推进脚本。
func (r *Runtime) chooseSelect(index int) {
	if r.VM == nil || !r.VM.ChooseSelect(index) {
		return
	}
	r.choices = nil
	r.selectHover, r.selectPressed = -1, -1
	r.advance(0)
}

// selectIndexAt 命中当前选项；-1 表示点在空白。
func (r *Runtime) selectIndexAt(x, y float32) int {
	count := len(r.choices)
	if count == 0 && r.VM != nil {
		count = len(r.VM.State().Choices)
	}
	if count == 0 {
		return -1
	}
	return SelectHitTest(float32(r.Width), float32(r.Height), count, x, y)
}

// drawSolid 用 1x1 位图铺一个半透明矩形；gfx.FillRect 是不透明覆盖，
// 会盖掉底下的立绘，不能用于菜单底板。
func (r *Runtime) drawSolid(rect [4]float32, color [4]uint8) {
	if r.solid == nil {
		r.solid = &gfx.Image{
			RGBA: make([]byte, 4), W: 1, H: 1, LogicalW: 1, LogicalH: 1,
		}
	}
	copy(r.solid.RGBA, color[:])
	dst := gfx.Rect{
		X: int(math.Round(float64(rect[0]))), Y: int(math.Round(float64(rect[1]))),
		W: int(math.Round(float64(rect[2]))), H: int(math.Round(float64(rect[3]))),
	}
	r.surface.BlitScaled(r.solid, gfx.Rect{}, dst, &gfx.ScaleOptions{Mode: gfx.ScaleNearest})
}

func coreTextRun(value string, x, baseline, size float32, color uint32) core.TextRun {
	return core.TextRun{
		Text: value, X: int32(math.Round(float64(x))), Y: int32(math.Round(float64(baseline))),
		Size: int32(math.Round(float64(size))), Color: color,
	}
}
