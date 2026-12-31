package engine

import (
	"math"
	"strings"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/text"
	"kizuna/enginego/core"
)

// SubtitlePanel 是一条字幕背后的半透明底板（引擎坐标，右下不含）。
type SubtitlePanel struct {
	X, Y, W, H int32
	// Color 是 0xAARRGGBB。
	Color uint32
}

// SubtitleLayout 是一帧字幕的绘制结果：底板进帧位图，文字作为 run 交给宿主。
type SubtitleLayout struct {
	Panels []SubtitlePanel
	Runs   []core.TextRun
}

// LayoutSubtitles 按参考实现排当前时刻生效的 ASS 字幕。
//
// ASS 的 PlayRes 是字幕脚本自己的坐标系，必须按引擎画布等比换算；cue 的
// \pos 是绝对位置，没有时按 alignment 在画面上下方堆叠。字号被限制在
// 18..36，避免不同作品的字幕脚本在小画布上过大或过小。
func LayoutSubtitles(sub *format.AssSubtitle, positionMs uint64, logicalW, logicalH int, metrics text.Metrics) SubtitleLayout {
	var out SubtitleLayout
	if sub == nil || logicalW <= 0 || logicalH <= 0 || metrics == nil {
		return out
	}
	cues := sub.ActiveCues(positionMs)
	if len(cues) == 0 {
		return out
	}
	lw, lh := float32(logicalW), float32(logicalH)
	sx := lw / max32(sub.PlayResX, 1)
	sy := lh / max32(sub.PlayResY, 1)
	var bottomStack, topStack float32
	for _, cue := range cues {
		size := clamp32(lh*0.04, 20, 30)
		if cue.FontSize != nil {
			size = clamp32(*cue.FontSize*sy, 18, 36)
		}
		lines := strings.Split(cue.Text, "\n")
		if len(lines) == 0 {
			continue
		}
		lineH := size * 1.28
		totalH := float32(len(lines)) * lineH
		maxW := float32(0)
		for _, line := range lines {
			var w float32
			for _, r := range line {
				w += metrics.Advance(r, size)
			}
			if w > maxW {
				maxW = w
			}
		}
		maxW = min32(maxW, lw*0.9)
		const padX, padY float32 = 14, 6
		var baseX, baseY float32
		if cue.Pos != nil {
			cx := clamp32(cue.Pos[0]*sx, maxW*0.5+padX, lw-maxW*0.5-padX)
			cy := clamp32(cue.Pos[1]*sy, padY, lh-totalH-padY)
			baseX, baseY = cx-maxW*0.5, cy
		} else {
			switch cue.Alignment {
			case format.AssBottomLeft, format.AssMiddleLeft, format.AssTopLeft:
				baseX = lw * 0.05
			case format.AssBottomRight, format.AssMiddleRight, format.AssTopRight:
				baseX = max32(lw*0.95-maxW, lw*0.05)
			default:
				baseX = max32((lw-maxW)*0.5, lw*0.05)
			}
			switch cue.Alignment {
			case format.AssTopLeft, format.AssTopCenter, format.AssTopRight:
				baseY = 24 + topStack
				topStack += totalH + padY*2 + 6
			case format.AssMiddleLeft, format.AssMiddleCenter, format.AssMiddleRight:
				baseY = max32((lh-totalH)*0.5, 20)
			default:
				baseY = max32(lh-34-totalH-bottomStack, 20)
				bottomStack += totalH + padY*2 + 6
			}
		}
		panelX := max32(baseX-padX, 0)
		panelY := max32(baseY-padY, 0)
		panelW := min32(maxW+padX*2, lw)
		panelH := min32(totalH+padY*2, lh)
		alpha := uint32(math.Round(float64(clamp32(cue.Color[3], 0, 1) * 0.55 * 255)))
		out.Panels = append(out.Panels, SubtitlePanel{
			X: int32(math.Round(float64(panelX))), Y: int32(math.Round(float64(panelY))),
			W: int32(math.Round(float64(panelW))), H: int32(math.Round(float64(panelH))),
			Color: alpha<<24 | 0x000000,
		})
		color := ColorARGB(text.Color{cue.Color[0], cue.Color[1], cue.Color[2], cue.Color[3]})
		for li, line := range lines {
			var lineW float32
			for _, r := range line {
				lineW += metrics.Advance(r, size)
			}
			lx := baseX
			switch cue.Alignment {
			case format.AssBottomLeft, format.AssMiddleLeft, format.AssTopLeft:
			case format.AssBottomRight, format.AssMiddleRight, format.AssTopRight:
				lx += max32(maxW-lineW, 0)
			default:
				lx += max32((maxW-lineW)*0.5, 0)
			}
			top := baseY + float32(li)*lineH
			out.Runs = append(out.Runs, core.TextRun{
				Text:        line,
				X:           int32(math.Round(float64(lx))),
				Y:           int32(math.Round(float64(top + metrics.Ascent(size)))),
				Size:        int32(math.Round(float64(size))),
				Color:       color,
				Outline:     0xFF000000,
				StrokeWidth: 1,
				ShadowX:     1,
				ShadowY:     1,
				ShadowColor: 0xFF000000,
				Width:       int32(math.Round(float64(min32(lineW+16, lw)))),
				ClipWidth:   int32(math.Round(float64(max32(lw-lx, 0)))),
			})
		}
	}
	return out
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func clamp32(v, low, high float32) float32 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}
