package engine

import (
	"math"

	"kizuna/enginego/brand/minori/text"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// MessageCursor 是“等待点击”提示条的贴图状态。
type MessageCursor struct {
	Image string
	Rect  [4]float32
	UV    [4]float32
}

// MessageLayout 是一帧消息窗的绘制描述。
//
// 底板是引擎坐标系里的图片矩形，文字是宿主字体 run；两者分开是因为
// 底板要进软件帧，文字由 Flutter 用平台字体画。
type MessageLayout struct {
	Panel     string
	PanelRect [4]float32
	Alpha     float32
	Runs      []core.TextRun
	Cursor    *MessageCursor
}

// PanelAsset 返回消息窗 mode 对应的底图名。
func PanelAsset(mode int64) string {
	switch mode {
	case 1:
		return "msgPanel.png"
	case 2:
		return "fullPanel.png"
	case 3, 6:
		return "BLACK1024x75.png"
	case 4:
		return "fullPanel2.png"
	case 5:
		return "TRANS1024x75.png"
	default:
		return ""
	}
}

// PanelAssetFor 处理 800x600 的另一套黑条尺寸。
func PanelAssetFor(family ui.UiFamily, mode int64) string {
	switch {
	case family == ui.UiFamilyClassic && (mode == 3 || mode == 6):
		return "BLACK800x75.png"
	case family == ui.UiFamilyClassic && mode == 5:
		return "TRANS800x75.png"
	default:
		return PanelAsset(mode)
	}
}

// PanelRectForMode 是标准 1024x640 面板矩形。
func PanelRectForMode(mode int64) [4]float32 {
	switch mode {
	case 1:
		return [4]float32{0, 457, 1024, 183}
	case 2, 4:
		return [4]float32{0, 0, 1024, 640}
	case 3, 5, 6:
		return [4]float32{0, 565, 1024, 75}
	default:
		return [4]float32{}
	}
}

// PanelTextVisible 报告该模式是否显示文字。
func PanelTextVisible(mode int64) bool { return mode != 0 }

// LayoutMessage 按原程序的 panel/姓名/正文规则排版。
//
// panelHeight 是 msgPanel.png 的实际逻辑高度（标准界面固定 183；HD/800x600
// 贴底）。调用方拿不到图片时传 0，函数按界面族给默认值。
func LayoutMessage(
	speaker, body string,
	revealed, visibleTotal int,
	isRead, awaiting bool,
	panelMode int64,
	family ui.UiFamily,
	logicalW, logicalH int,
	panelHeight float32,
	alpha float32,
	frameNo uint64,
	metrics text.Metrics,
) MessageLayout {
	out := MessageLayout{Alpha: alpha}
	if !PanelTextVisible(panelMode) || alpha <= 0 {
		return out
	}
	hd := family == ui.UiFamilyHd
	lw, lh := float32(logicalW), float32(logicalH)
	if panelHeight <= 0 {
		if hd {
			panelHeight = 264
		} else {
			panelHeight = 183
		}
	}
	panel1Rect := PanelRectForMode(1)
	if family != ui.UiFamilyStandard {
		panel1Rect = [4]float32{0, lh - panelHeight, lw, panelHeight}
	}
	var msgBox text.TextBox
	var nameBox *text.TextBox
	switch panelMode {
	case 1:
		if hd {
			msgBox, nameBox = text.MSG_BOX_HD, ptr(text.NAME_BOX_HD)
		} else {
			msgBox, nameBox = text.MSG_BOX_PANEL1, ptr(text.NAME_BOX_PANEL1)
		}
	case 2:
		if family != ui.UiFamilyStandard {
			msgBox, nameBox = text.MSG_BOX_HD_FULL, ptr(text.NAME_BOX_HD_FULL)
		} else {
			msgBox, nameBox = text.MSG_BOX_FULL, ptr(text.NAME_BOX_FULL)
		}
	case 3, 5, 6:
		msgBox, nameBox = text.MSG_BOX_BAR, ptr(text.NAME_BOX_BAR)
	case 4:
		if hd {
			msgBox = text.MSG_BOX_HD_FULL
		} else {
			msgBox = text.MSG_BOX_FULL2
		}
	default:
		return out
	}
	if family == ui.UiFamilyClassic {
		bodyBox, name := ui.ClassicMessageBoxes(panelMode, panel1Rect[3])
		msgBox = bodyBox
		nameBox = name
	}
	out.Panel = PanelAssetFor(family, panelMode)
	if panelMode == 1 {
		out.Panel = "msgPanel.png"
	} else if panelMode == 2 {
		out.Panel = "fullPanel.png"
	} else if panelMode == 4 {
		out.Panel = "fullPanel2.png"
	}
	out.PanelRect = panel1Rect
	if panelMode == 2 || panelMode == 4 {
		out.PanelRect = [4]float32{0, 0, lw, lh}
	} else if panelMode == 3 || panelMode == 5 || panelMode == 6 {
		out.PanelRect = [4]float32{0, lh - 75, lw, 75}
	}

	fontSize, rubySize := float32(22), float32(10)
	if hd {
		fontSize, rubySize = 24, 11
	}
	collector := TextCollector{}
	if name := displaySpeaker(speaker, panelMode); name != "" && nameBox != nil {
		for _, run := range text.LayoutName(metrics, name, *nameBox, fontSize, rubySize, text.Color{1, 1, 1, 1}, hd) {
			collector.Add(run, 0xFFFFFFFF)
		}
	}
	firstLine := 0
	if !hd && nameBox != nil && displaySpeaker(speaker, panelMode) != "" && panelMode == 1 {
		firstLine = 1
	}
	reveal := revealed
	for _, run := range text.Layout(metrics, body, msgBox, text.LayoutOptions{
		Size: fontSize, RubySize: rubySize, Color: text.Color{1, 1, 1, 1},
		Shadow: true, FirstLine: firstLine, Reveal: &reveal, Wrap: true,
	}) {
		collector.Add(run, 0xFFFFFFFF)
	}
	runs := collector.Runs()
	for i := range runs {
		runs[i].Color = scaleAlpha(runs[i].Color, alpha)
	}
	out.Runs = runs
	if awaiting && revealed >= visibleTotal && len(runs) > 0 {
		last := runs[len(runs)-1]
		strip := "pauseAnime.png"
		if (panelMode == 2 || panelMode == 4) && !isRead {
			strip = "pauseAnimeNextPage.png"
		}
		const cursorFrame float32 = 22
		const stripWidth float32 = 264
		frames := uint64(math.Max(float64(stripWidth/cursorFrame), 1))
		f := float32((frameNo / 10) % frames)
		x := float32(int32(last.X+5) &^ 1)
		y := float32(last.Y) + 2 - cursorFrame
		out.Cursor = &MessageCursor{
			Image: strip,
			Rect:  [4]float32{x, y, cursorFrame, cursorFrame},
			UV:    [4]float32{f * cursorFrame / stripWidth, 0, cursorFrame / stripWidth, 1},
		}
	}
	return out
}

func displaySpeaker(speaker string, panelMode int64) string {
	shown, _ := text.SpeakerDisplayForPanel(speaker, panelMode)
	return shown
}

func scaleAlpha(color uint32, alpha float32) uint32 {
	if alpha >= 1 {
		return color
	}
	a := float32(color>>24) * alpha
	return uint32(math.Round(float64(a)))<<24 | color&0x00FFFFFF
}

func ptr[T any](v T) *T { return &v }
