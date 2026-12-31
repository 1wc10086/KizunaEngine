package session

import (
	"fmt"
	"time"
	"unsafe"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

// drawTitlePrompt 画脚本内嵌的标题文字。
//
// 原版标题画面是内嵌 VRM 定义的 UI（图片在 vrm.arc，布局不在游戏目录里），
// 无法逐像素还原；这里把 opcode 21 的提示文字居中显示，点击由
// Pointer/decideLatch 交给脚本，行为与流程保持一致。
func (s *Session) drawTitlePrompt() {
	// 一层浅色横条让文字在纯黑背景上不显得像报错。
	s.frame.FillRect(0, s.frame.H/2-90, s.frame.W, 220, 0x40101828)
	center := func(text string, y int, size int, color uint32) {
		tw := 0
		for _, r := range text {
			tw += textWidth(r) * size / msgFontSize
		}
		s.textRuns = append(s.textRuns, core.TextRun{
			Text:  text,
			X:     int32((s.frame.W - tw) / 2),
			Y:     int32(y),
			Size:  int32(size),
			Color: color,
		})
	}
	if s.params != nil && s.params.Title != "" {
		center(s.params.Title, s.frame.H/2-40, msgFontSize+8, 0xffffe9a0)
	}
	center(s.titleText, s.frame.H/2, msgFontSize, 0xffffffff)
}

// 对话框布局常量。
//
// 原版的窗口位置由 VRM 定义（メッセ枠 这张 1280×245 的图自带锚点 y=475），
// 文字区则在脚本参数里。没有 VRM 定义时按实测图尺寸放窗口，文字区留出
// 左 90、上 40 的安全边距，保证 5 行对白不会压到边框。
const (
	textX        = 90
	textY        = 530
	textWidthMax = 1100
	textHeight   = 160
	nameY        = 500
	choiceWidth  = 760
	choiceHeight = 56
	choiceGap    = 12
	choiceTop    = 190
)

// Compose leaves the retained BGRA buffer untouched until the story changes
// or a visible animation crosses its next frame boundary.
func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	if !s.opened || s.frame == nil {
		return false, errNotOpen
	}
	now := s.clockNow()
	if s.composed && s.revision == s.composedRevision &&
		(s.animationDue.IsZero() || now.Before(s.animationDue)) {
		return false, nil
	}
	if dst == nil || n < len(s.frame.Pix) {
		return false, fmt.Errorf("kaguya: 帧缓冲 %d 字节，需要 %d", n, len(s.frame.Pix))
	}
	// C API 的目标缓冲只在这次调用中借用。直接写 BGRA，避免每帧再
	// 从 Go 画布向原生缓冲复制一整屏。
	pixels := s.frame.Pix
	s.frame.Pix = unsafe.Slice((*byte)(dst), len(pixels))
	s.renderFrame(now)
	s.frame.Pix = pixels
	s.composed = true
	s.composedRevision = s.revision
	if !s.warmStarted {
		s.warmStarted = true
		core.Logf("kaguya: first frame composed in %s", time.Since(s.openedAt))
		go s.vfs.WarmAll()
	}
	return true, nil
}

func (s *Session) renderFrame(now time.Time) {
	s.finishExpiredVRMWipe(now)
	s.animationDue = time.Time{}
	s.textRuns = s.textRuns[:0]
	if s.camoDemo.commands != nil && s.screen == menuNone {
		s.drawCamoDemo(now)
		return
	}
	if s.preview.Width == s.frame.W && s.preview.Height == s.frame.H &&
		len(s.preview.Pixels) == len(s.frame.Pix) {
		copy(s.frame.Pix, s.preview.Pixels)
		return
	}
	if s.screen != menuNone {
		if s.hasOriginalUI() || s.camoScreen() {
			s.drawVRMMenu(now)
			s.drawVRMWipe(now)
		} else {
			s.renderMenu()
		}
		return
	}
	s.renderStory(now, false)
	if s.routeStat.active(now) {
		s.drawRouteStat(now)
	}
	if s.camoUI {
		s.drawVRMButtons()
		s.drawVRMWipe(now)
	} else if s.hasOriginalUI() {
		if s.vrmWipe.active {
			s.drawVRMWipe(now)
			return
		}
		if s.vrmTop {
			s.vrmSprite("メニュー枠.alp")
		}
		s.drawVRMButtons()
		if s.vrmOpacityOpen && s.awaitingText && !s.dialogueHidden && !s.menuPending {
			if s.prestar {
				s.vrmSprite("メッセプレイ透明度.alp")
			} else {
				s.vrmSprite("コマンドプレイ透明度.alp")
			}
			s.storyOpacity().draw(s, *s.messageAlpha(), 256)
		}
	}
}

func (s *Session) renderStory(now time.Time, fullMessage bool) {
	s.drawScene(s.frame, now)
	if (s.edition == campusPicker || s.edition == lovePicker) && s.machine != nil {
		v := s.machine.Variables()
		if v.Get(35) != 0 {
			s.drawCommandGauge(int(v.Get(38)))
		}
	}
	if s.dialogueHidden || (!fullMessage && !s.vrmMessageVisible(now)) {
		if now.Before(s.vrmWindowUntil) {
			s.scheduleAnimation(s.vrmWindowUntil)
		}
		return
	}
	switch {
	case s.menuPending, s.awaitingText:
		s.drawMessage(now, fullMessage)
		if s.awaitingText && !s.menuPending && s.screen == menuNone && !s.hasOriginalUI() && !s.camoUI {
			s.drawSystemButton()
		}
		if s.showMessageFrame && s.awaitingText && !s.menuPending &&
			(fullMessage || s.vrmSkip || !s.vrmReveal.active(now)) {
			s.drawWaitMark(now)
		}
	case s.polling && s.titleText != "":
		s.drawTitlePrompt()
	}
}

func (s *Session) drawWaitMark(now time.Time) {
	name := "vrm:マーク.anm"
	var x, y int
	if s.camoUI {
		name = "vrm:メッセージ送り.anm"
		// AN00 stores the book at (0,0); Start.exe sets its canvas origin.
		x, y = 1221, 664
	}
	if s.hasOriginalUI() {
		// Start.exe replaces the AN20 canvas origins with (1100,650)
		// and (1095,650) for the normal and auto marks. Their asset
		// origins differ by the same 5 px, so both need this offset.
		x, y = 268, 111
		if s.vrmAuto {
			name = "vrm:オートマーク.anm"
		}
	}
	s.drawAnimated(s.frame, s.res.load(name), s.messageStarted, now, x, y, 0, nil)
}

// invalidate 标记画面需要重新合成。
func (s *Session) invalidate() { s.revision++ }

type messageArtwork struct {
	surface *gfx.Surface
	x, y    int
}

func (s *Session) windowSurface() *messageArtwork {
	if s.windowTried {
		return s.windowArt
	}
	s.windowTried = true
	data, ok := s.res.readAsset("vrm:メッセ枠.alp")
	if !ok {
		data, ok = s.res.readAsset("メッセ枠.alp")
	}
	if ok {
		if img, err := format.DecodeImage(data); err == nil {
			x, y := img.OffsetX, img.OffsetY
			if x == 0 && y == 0 && img.Height < s.frame.H {
				y = s.frame.H - img.Height
			}
			s.windowArt = &messageArtwork{surface: &gfx.Surface{W: img.Width, H: img.Height, Pix: img.Pix}, x: x, y: y}
		}
	}
	return s.windowArt
}

// drawMessage 画对话框与正文。
func (s *Session) drawMessage(now time.Time, full bool) {
	if s.camoUI {
		s.drawCamoMessage(now, full)
		return
	}
	if s.hasOriginalUI() {
		s.drawVRMMessageAt(now, full)
		if s.linkControls() || s.edition == mamaPicker {
			s.drawCountdown()
		}
		return
	}
	x := textX * s.frame.W / 1280
	y := textY * s.frame.H / 720
	name := nameY * s.frame.H / 720
	width := textWidthMax * s.frame.W / 1280
	height := textHeight * s.frame.H / 720
	if s.showMessageFrame {
		if art := s.windowSurface(); art != nil {
			s.frame.Blend(art.surface, art.x, art.y, 256)
			y = art.y + 55*s.frame.H/720
			name = art.y + 25*s.frame.H/720
		} else {
			s.frame.FillRect(x/2, name-20, s.frame.W-x, s.frame.H-name+20, 0xff101010)
		}
	}
	if s.speaker != "" {
		s.textRuns = append(s.textRuns, core.TextRun{
			Text:  s.speaker,
			X:     int32(x),
			Y:     int32(name + msgFontSize),
			Size:  msgFontSize,
			Color: 0xffffd27a,
		})
	}
	s.textRuns = append(s.textRuns, layoutMessage(s.text, "", x, y, width, height)...)
}
