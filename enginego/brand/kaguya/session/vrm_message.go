package session

import (
	"strings"
	"time"
	"unicode/utf8"
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

type vrmDialogueStyle struct {
	color, readColor uint32
}

func defaultVRMOpacity(params *format.Params) int {
	if params != nil && params.WindowSettings != nil {
		for _, group := range params.WindowSettings.Children {
			if group.Name != "可変設定" {
				continue
			}
			for _, setting := range group.Values {
				if setting.Key == "透過率" {
					if percent, err := strconv.Atoi(setting.Value); err == nil {
						return (100-min(100, max(0, percent))) * 256 / 100
					}
				}
			}
		}
	}
	return 256
}

func originalVRMDialogueStyle(params *format.Params) vrmDialogueStyle {
	style := vrmDialogueStyle{color: 0xffffffff, readColor: 0xfff5ff63}
	if params == nil || params.ColorSettings == nil {
		return style
	}
	for _, group := range params.ColorSettings.Children {
		if group.Name != "可変設定" {
			continue
		}
		for _, entry := range group.Children {
			for _, setting := range entry.Values {
				if setting.Key != "Value" {
					continue
				}
				color, ok := vrmRGB(setting.Value)
				if !ok {
					continue
				}
				switch entry.Name {
				case "文字色":
					style.color = color
				case "既読色":
					style.readColor = color
				}
			}
		}
	}
	return style
}

func vrmRGB(value string) (uint32, bool) {
	if !strings.HasPrefix(value, "RGB(") || !strings.HasSuffix(value, ")") {
		return 0, false
	}
	components := strings.Split(value[4:len(value)-1], ",")
	if len(components) != 3 {
		return 0, false
	}
	var color uint32
	for _, component := range components {
		channel, err := strconv.ParseUint(strings.TrimSpace(component), 10, 8)
		if err != nil {
			return 0, false
		}
		color = color<<8 | uint32(channel)
	}
	return 0xff000000 | color, true
}

const (
	vrmMessageWidth = 960
	vrmMessageFont = 28
	vrmSceneWindowPause = 70 * time.Millisecond
)

type vrmReveal struct {
	font int
	lines []string
	count int
	first, end time.Time
	interval time.Duration
	batch int
}

func (s *Session) startMessageReveal(now time.Time, interval time.Duration) {
	if s.prestar {
		lines, font := s.prestarLines()
		s.vrmReveal.startLines(lines, now, interval)
		s.vrmReveal.font = font
		return
	}
	s.vrmReveal.start(s.text, now, interval)
}

func (r *vrmReveal) start(text string, now time.Time, interval time.Duration) {
	r.startLines(wrapText(text, vrmMessageWidth*msgFontSize/vrmMessageFont), now, interval)
}

func (r *vrmReveal) startLines(lines []string, now time.Time, interval time.Duration) {
	r.lines = lines[:min(3, len(lines))]
	r.count = 0
	for _, line := range r.lines {
		r.count += utf8.RuneCountInString(line)
	}
	r.interval = interval
	r.batch = 1
	if interval == linkIntervals[0] {
		r.batch, r.interval = 2, tickTime(1)
	}
	r.first = now
	r.end = now.Add(time.Duration(max(0, r.count-1)/r.batch) * r.interval)
}

func (r *vrmReveal) active(now time.Time) bool {
	return now.Before(r.end)
}

func (r *vrmReveal) finish() {
	*r = vrmReveal{}
}

func (r *vrmReveal) visibleGlyphs(now time.Time) int {
	if !r.active(now) || r.interval <= 0 {
		return r.count
	}
	return min(r.count, r.batch*max(1, int(now.Sub(r.first)/r.interval)+1))
}

func (r *vrmReveal) nextGlyph(visible int) time.Time {
	return r.first.Add(time.Duration(visible/r.batch) * r.interval)
}

func (s *Session) vrmMessageVisible(now time.Time) bool {
	// The choice list is fetched once on entry. The short scene pause
	// only delays dialogue, never the hit boxes of an active question.
	if (s.camoUI || s.edition != noPicker) && s.menuPending {
		return !s.dialogueHidden && !s.vrmWipe.active
	}
	return !s.dialogueHidden && (!s.hasOriginalUI() && !s.camoUI ||
		(!s.vrmWipe.active && !now.Before(s.vrmWindowUntil) &&
			(!s.transition.active() || !now.Before(s.transition.end))))
}

func (s *Session) drawVRMMessageAt(now time.Time, full bool) {
	if s.showMessageFrame && len(s.shortAlbum.tabs)>0 {
		s.shortWindow()
	} else if s.showMessageFrame {
		if img := s.vrmImage("メッセ枠.alp"); img != nil {
			source := gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}
			s.frame.Blend(&source, img.OffsetX, img.OffsetY, *s.messageAlpha())
		}
	}
	// The speaker and first body line share the baseline seen in the original
	// save thumbnails. The body keeps the same inset across wrapped lines.
	nameX, bodyX, firstBaseline, lineHeight := 96, 256, 586, 42
	font, width := vrmMessageFont, vrmMessageWidth
	if s.params != nil && s.params.Width == 1024 {
		nameX, bodyX, firstBaseline, lineHeight = 64, 195, 491, 34
		font, width = 22, 780
	}
	color := s.vrmDialogue.color
	if s.vrmReadLine && (!s.linkPreferences() || s.advanced.readColor) {
		color = s.vrmDialogue.readColor
	}
	shadow := int32(1)
	if s.linkPreferences() && !s.camoSettings.Shadow {
		shadow = 0
	}
	draw := func(text string, x, baseline, clipWidth int) {
		if text != "" {
			s.textRuns = append(s.textRuns, core.TextRun{
				Text: text, X: int32(x), Y: int32(baseline), Size: int32(font),
				FontFamily: "MS Gothic", Color: color,
				Width: int32(clipWidth), Align: s.dialogueFlags(), ShadowX: shadow, ShadowY: shadow, ShadowColor: 0xff000000,
			})
		}
	}
	if len(s.shortAlbum.tabs)>0 {
		// 800 宽版本姓名位于独立的上沿，底部约 30 像素留给工具栏。
		top:=460
		if frame:=s.vrmImage("メッセージ枠.alp");frame!=nil && !s.shortAlbum.old { top=frame.OffsetY }
		bodyX,firstBaseline,lineHeight,font,width=28,top+29,32,21,744
		draw(s.speaker,25,top-8,176)
	} else if s.prestar {
		// 消息框起点为 (215,472)，姓名框起点为 (228,434)。
		// 原表记录字格顶边，Flutter TextRun 接收基线。
		bodyX, firstBaseline, lineHeight, font, width = 215, 494, 36, 22, 616
		if s.showMessageFrame && s.speaker != "" {
			draw(s.speaker, 228, 456, s.prestarNamePlate())
		}
	} else {
		draw(s.speaker, nameX, firstBaseline, bodyX-nameX-12)
	}
	lines := s.vrmReveal.lines
	if s.prestar {
		if lines == nil {
			lines, font = s.prestarLines()
		} else if s.vrmReveal.font != 0 {
			font = s.vrmReveal.font
		}
	} else if lines == nil {
		lines = wrapText(s.text, vrmMessageWidth*msgFontSize/vrmMessageFont)
	}
	remaining := -1
	if !full && !s.vrmSkip && !s.menuPending && s.vrmReveal.active(now) {
		remaining = s.vrmReveal.visibleGlyphs(now)
		s.scheduleAnimation(s.vrmReveal.nextGlyph(remaining))
	}
	for i, line := range lines[:min(3, len(lines))] {
		if remaining >= 0 {
			for offset := range line {
				if remaining == 0 {
					draw(line[:offset], bodyX, firstBaseline+i*lineHeight, width)
					return
				}
				remaining--
			}
		}
		draw(line, bodyX, firstBaseline+i*lineHeight, width)
	}
}
