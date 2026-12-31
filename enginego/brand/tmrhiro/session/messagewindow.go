// 本文件是"引擎自绘的消息框"：底图、角色名、正文、催促图标和底部工具条。
//
// 为什么必须由引擎画：原版的对话框底图 sys_window_base 是一张 1280x181 的
// 白色渐变遮罩，靠 D3D 的反相混合画成深色（dst = dst*(1-a) + (255-dst)*a）。
// 普通 alpha 叠加会把它画成一整片白；而 Flutter 的对话框又完全不是原版排版
// （字体、行距、名字位置、工具条全不一样）。所以这里按 _system 的
// [MESSAGEWINDOW] 逐像素复刻。
//
// 坐标关系：MW_DRAW_POS_Y 是底图在屏幕上的 y；正文/名字/催促图标的配置坐标
// 都相对这个原点。工具条（TWB_* 种类 0）的 Y 也相对它，X 是屏幕绝对坐标。
package session

import (
	"strings"
	"time"

	"kizuna/enginego/brand/tmrhiro/config"
	"kizuna/enginego/core/textrender"
)

// MessageAction 是工具条/菜单按钮的动作。
type MessageAction uint8

const (
	ActionNone MessageAction = iota
	ActionQSave
	ActionQLoad
	ActionBacklog
	ActionAuto
	ActionSkip
	ActionVoice
	ActionSystem
	ActionClose
	ActionSave
	ActionLoad
	ActionTitle
	ActionExit
	ActionMenu
	ActionConfig
	ActionScene
)

// toolbarAction 把原版按钮键名映射成动作。
//
// 键名来自 _system 的 TWB_*（底部工具条）与 MMB_*（暂停菜单）。两套名字有
// 重叠（TWB_SAVE / MMB_SAVE），动作也相同，所以一张表即可。
func toolbarAction(key string) MessageAction {
	switch key {
	case "QSAVE":
		return ActionQSave
	case "QLOAD":
		return ActionQLoad
	case "BACKLOG":
		return ActionBacklog
	case "AUTO":
		return ActionAuto
	case "SKIP":
		return ActionSkip
	case "VOICE":
		return ActionVoice
	case "SYSTEM", "SYSTEM2":
		return ActionSystem
	case "CLOSE":
		return ActionClose
	case "SAVE":
		return ActionSave
	case "LOAD":
		return ActionLoad
	case "TITLE":
		return ActionTitle
	case "EXIT":
		return ActionExit
	case "MENU":
		return ActionMenu
	case "SCENE_BACK":
		return ActionScene
	}
	return ActionNone
}

// drawMessageWindow 把对话框画到舞台画布。
//
// 层序与原版一致：底图（反相混合）→ 边框 → 名字 → 正文 → 催促图标 → 工具条。
// 工具条在消息框之上，因为按钮图里已经画好了文字；正文只到工具条上沿为止。
func (s *Session) composeMessageWindow() {
	if s.stage == nil || s.ui == nil || !s.messageVisible {
		return
	}
	// 模态界面开着时不画对话框：原版的设置/存读档/鉴赏/回想都是整屏界面，
	// 对话框（含底部工具条）不会留在上面。以前只靠 layer 顺序去盖，
	// 但工具条压在界面下方，玩家会看到"System 界面 + 一条对话框文字"。
	if s.overlay != overlayNone || s.charaViewActive() {
		return
	}
	if s.screen != nil && s.pointerScreenOwns() {
		return
	}
	layout := s.ui.Message
	originX, originY := layout.X, layout.Y
	// 「テキストウィンドウのベースを表示する」关掉时原版只留文字、不画
	// 底图渐变（设置页那一项就是干这个的）。
	baseName := ""
	if s.windowBaseDraw {
		baseName = messageBaseName(layout)
	}
	if s.system == nil {
		// 旧世代没有 _system，但 MAIMIKO 的资源里有一张 sys_textwindow
		// （原版对话框底图）。优先贴它；缺图时才退回半透明深色底。
		if img := s.cache.Get("sys_textwindow"); img != nil {
			s.stage.DrawImage(img, originX, originY)
		} else {
			s.stage.Canvas().Fill(originX, originY, layout.Width, layout.Height, 0, 0, 0, 180)
		}
	}
	if baseName != "" {
		if img := s.cache.Get(baseName); img != nil {
			// 底图**不能**纵向拉伸到 MW_DRAW_HEIGHT(257)。
			//
			// sys_window_base 是 1280x181 的白色渐变 + alpha，GRD 头里的
			// canvas 是 257 行、图像矩形是 0..181，所以 OffsetY = 257-181 = 76。
			// 原版把图贴在 MW_DRAW_POS_Y + OffsetY = 463 + 76 = 539 处、按原始
			// 181 行高画出，alpha 从 0 渐变到底部满值。
			//
			// 以前把它拉满 257 行并从 463 起画：渐变被压扁、暗部提前 76px，
			// 结果是"信息框的黑阴影又重又高"——手册截图里 y≈540 才开始变暗、
			// 600 以下才接近纯黑，与原版一致。
			width := layout.Width
			if width <= 0 {
				width = s.frameW
			}
			y := originY + img.OffsetY
			s.stage.ShadeImageScaledAlpha(img, originX, y, width, img.Height, s.windowAlphaScale())
			// 边框装饰（MW_FRAM_DRAW）：sys_window_frame 的矩形是 canvas 里的
			// 649..1280 x 8..30，按 OffsetY(=227) 落在窗口底部 690..712，
			// 正是工具条下面那条深色带。原版先画它、再把按钮压上去，
			// 不画会让工具条悬在透明背景上（"信息框少了一圈黑边"）。
			if layout.FrameDraw {
				if frame := s.cache.Get("sys_window_frame"); frame != nil {
					s.stage.ShadeImageScaledAlpha(frame, originX+frame.OffsetX,
						originY+frame.OffsetY, frame.Width, frame.Height, s.windowAlphaScale())
				}
			}
		}
	}
	// 「既読文章の色を変更する」开关关掉时，已读句也保持未读色（原版这个
	// 选项就是给"不想看黄字"的玩家准备的）。
	textColor := layout.TextColor
	if s.lastMessageWasRead && s.readColorOn {
		textColor = layout.ReadColor
	}
	// 「卑語台詞時に色を変更する」：正文里出现淫语词时整句改用
	// VULGAR_WORD_COLOR（原版按“这一句含词”着色，不逐词分段）。
	if s.vulgarWord && s.containsVulgar(s.text) && layout.VulgarColor != 0 {
		textColor = layout.VulgarColor
	}
	lineHeight := layout.TextNext
	if lineHeight <= 0 {
		lineHeight = layout.FontSize + 6
	}
	// 名字。NP_DRAW_FLAG 关闭时原版不画名字区域（个别作品把名字写进正文），
	// 这里仍然画：本作 start 的名字表是独立的（c01a_name），缺了玩家分不清谁在说话。
	if s.speaker != "" {
		nameX := originX + layout.NameX + layout.NamePlusX
		nameY := originY + layout.NameY + layout.NamePlusY
		s.drawUIRun(s.speaker, nameX, nameY, layout.FontSize, textColor, layout.NameWidth)
	}
	// 正文：逐字显示。reveal < 0 表示整段。
	body := s.visibleText()
	if body != "" {
		// 可用宽度按“窗口自身右边距”算，不能改成整屏宽度：MAIMIKO 的
		// sys_textwindow 只有 708 宽，用 800-TextX-40 会让正文一直排到
		// 窗口外（长句压到屏幕右缘）。新世代窗口更宽，取两者较小值。
		maxWidth := layout.Width - layout.TextX - 20
		if frameMax := s.ui.ScreenW - layout.TextX - 20; frameMax < maxWidth {
			maxWidth = frameMax
		}
		// 正文按 [MESSAGEWINDOW] TEXT_LINE_MAX 限行（本作 2 行，68 字/行）；
		// 其它界面的 drawUIRun 不继承这个限制，否则回想/设置说明会被砍。
		s.drawUIRunLines(body, originX+layout.TextX, originY+layout.TextY,
			layout.FontSize, textColor, maxWidth, layout.LineMax)
		// 文字条目直接追加在标题画布/输入画布上时，也可能被下一次 Compose 的
		// Clear 清掉；这里统一由 Compose 末尾 TakeRuns 收口，不在这里处理。
	}
	// 催促图标：原版是 1 列 N 帧的竖条，按 CW_DRAW_TIME 循环。
	if s.showPrompt {
		s.drawWaitIcon(originX+layout.WaitX, originY+layout.WaitY, layout)
	}
	s.drawToolbar(originX, originY)
	s.drawNotice(originX, originY)
}

// drawNotice 画短暂的操作反馈（"クイックセーブしました"等）。
//
// 原版没有这条；但工具条里的 QSAVE/QLOAD 在成功时除了缩略图没有任何可见反馈，
// 触屏上玩家会以为按钮没响应。提示画在对话框上沿外侧，几秒后由 tickNotice 清掉。
func (s *Session) drawNotice(originX, originY int) {
	if s.notice == "" {
		return
	}
	s.drawUIRun(s.notice, originX+30, originY-34, 18, 0xffffffff, 600)
}

// tickNotice 到期清掉提示（由 Compose 每帧调用）。
func (s *Session) tickNotice(now time.Time) {
	if s.notice == "" {
		return
	}
	if s.noticeAt.IsZero() {
		s.noticeAt = now
		return
	}
	if now.Sub(s.noticeAt) > 3*time.Second {
		s.notice = ""
		s.noticeAt = time.Time{}
	}
}

// messageBaseName 选出当前该用的对话框底图。
//
// MW_GRAPHIC_COUNT 给出底图变体张数：本作是 2，sys_window_base 与
// sys_window_base01 只差一像素描边；多出来的 02 用作"窗口位置切换"的另一档。
// 原版按 window stat 选，这里固定用第一张（与手册截图一致）。
func messageBaseName(layout config.MessageWindow) string {
	return "sys_window_base"
}

// windowAlphaScale 返回对话框遮罩的整体不透明度系数（0..1）。
//
// 原版把 SYS_DEF_WINDOW_STAT（0xB3000000）当作 D3D 材质色，A=0xB3=0.7，
// 底图的每像素 alpha 乘以它才是实际混合强度。以前直接用满 alpha，把画面
// 压成纯黑；这里按配置还原（缺省 0.7 与本作默认值一致）。
func (s *Session) windowAlphaScale() float64 {
	const fallback = 0.7
	if s.system == nil {
		return fallback
	}
	value := strings.TrimSpace(s.system.Get("SYSTEM", "SYS_DEF_WINDOW_STAT"))
	// 值写成 "B3000000" 这样的 32 位十六进制 ARGB。
	if len(value) != 8 {
		return fallback
	}
	var parsed uint32
	for i := 0; i < 8; i++ {
		ch := value[i]
		var digit uint32
		switch {
		case ch >= '0' && ch <= '9':
			digit = uint32(ch - '0')
		case ch >= 'a' && ch <= 'f':
			digit = uint32(ch-'a') + 10
		case ch >= 'A' && ch <= 'F':
			digit = uint32(ch-'A') + 10
		default:
			return fallback
		}
		parsed = parsed<<4 | digit
	}
	alpha := float64((parsed>>24)&0xFF) / 255.0
	if alpha <= 0 || alpha > 1 {
		return fallback
	}
	return alpha
}

// containsVulgar 报告正文里是否出现 _vulgarword 里的词。
//
// 词表是“按词匹配”而不是正则：本作的词条含省略号版本
// （オ……マ……ン……コ），直接按子串比较即可，避免为正则转义操心。
func (s *Session) containsVulgar(text string) bool {
	if text == "" || len(s.vulgarWords) == 0 {
		return false
	}
	for _, word := range s.vulgarWords {
		if word != "" && strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// visibleText 返回"按逐字进度截断"的正文。
//
// 原版把一句话按正文速度一个字一个字地送进消息窗；整段一次贴出会让
// 玩家的第一次点击变成"瞬间全显"，观感与原作完全不同。进度由 session
// 的时钟推进（见 tickReveal），这里只负责截断。
//
// 返回空串是刻意的：句子的第一帧必须是空的。以前这里在 revealAt 为零值时
// 返回整句，结果对话框里从不出现"逐字"过程（第一帧就是满字，之后每帧
// 只会更长），玩家看到的永远是整句。
func (s *Session) visibleText() string {
	if s.text == "" {
		return ""
	}
	if s.revealDone {
		return s.text
	}
	return s.revealedText
}

// tickReveal 推进逐字显示。返回 true 表示本帧需要重绘。
func (s *Session) tickReveal(now time.Time) bool {
	if s.text == "" {
		s.revealedText = ""
		return false
	}
	if s.revealDone {
		if s.revealedText != s.text {
			s.revealedText = s.text
			return true
		}
		return false
	}
	if s.revealAt.IsZero() {
		// 第一次显示这句：从头开始。
		//
		// 注意：这里只记起点，不把前缀写空——revealAt 为 0 时 visibleText()
		// 会退回整句（见 visibleText 的注释），否则"第一帧还没排版"的那一帧
		// 会显示成空对话框。
		runes := []rune(s.text)
		s.revealRunes = 0
		s.revealAt = now
		s.revealDone = len(runes) == 0
	}
	runes := []rune(s.text)
	// 正文速度来自 SYS_DEF_TEXTSPEED（1..10，越大越快）：原版每字 30ms 起，
	// 每档减 3ms，最快 3ms/字。
	speed := s.textSpeed
	if speed <= 0 {
		speed = 1
	}
	if speed > 10 {
		speed = 10
	}
	per := time.Duration(30-(speed-1)*3) * time.Millisecond
	if s.hostSkip || s.autoActive {
		// AUTO 与 SKIP 走固定快节奏（原版 AUTO 也加速正文）。
		per = 12 * time.Millisecond
	}
	if per < 3*time.Millisecond {
		per = 3 * time.Millisecond
	}
	limit := int(now.Sub(s.revealAt)/per) + 1
	if limit < 1 {
		limit = 1
	}
	if limit > len(runes) {
		limit = len(runes)
	}
	if limit <= s.revealRunes {
		return false
	}
	s.revealRunes = limit
	s.revealedText = string(runes[:limit])
	if limit >= len(runes) {
		s.revealDone = true
	}
	return true
}

// textHasRevealed 报告正文是否已经显示完（催促图标只在这时出现）。
//
// 新建/读档/切过场时 revealAt 为零值，此时不能要求 revealedText == text：
// 逐字显示要到下一次 tickReveal 才真正开始，这期间如果拿"前缀等于全文"
// 判定，正文会卡成空字符串（玩家看到的是只有底图的对话框）。
func (s *Session) textHasRevealed() bool {
	if s.text == "" {
		return true
	}
	if s.revealAt.IsZero() {
		return false
	}
	return s.revealDone || s.revealedText == s.text
}

// drawWaitIcon 画催促图标。
func (s *Session) drawWaitIcon(x, y int, layout config.MessageWindow) {
	frames := layout.WaitFrames
	if frames <= 0 {
		return
	}
	img := s.cache.Get("sys_click_wait")
	if img == nil {
		return
	}
	frameH := layout.WaitH
	if frameH <= 0 {
		frameH = img.Height
	}
	rows := img.Height / frameH
	if rows <= 0 {
		return
	}
	speed := layout.WaitTimeMs
	if speed <= 0 {
		speed = 50
	}
	frame := int((time.Now().UnixMilli() / int64(speed)) % int64(frames))
	if frame >= rows {
		frame = rows - 1
	}
	s.stage.DrawRegion(img, 0, frame*frameH, layout.WaitW, frameH, x, y)
}

// drawToolbar 画底部工具条。
//
// 按钮图 sys_window_button 是一张 577x165 的横排大图，按配置里的源矩形裁出
// 每一格（Q-SAVE / Q-LOAD / BACKLOG / AUTO / SKIP / VOICE / SYSTEM / CLEAR）。
// 悬停用 sys_window_button02（同一张图的高亮版本）。
func (s *Session) drawToolbar(originX, originY int) {
	if s.ui == nil || s.ui.Message.Width <= 0 {
		return
	}
	buttonImage := "sys_window_button"
	if s.hoveredToolbar >= 0 {
		buttonImage = "sys_window_button02"
	}
	if len(s.ui.Toolbar.Buttons) > 0 && s.ui.Toolbar.Buttons[0].Image != "" {
		buttonImage = s.ui.Toolbar.Buttons[0].Image
	}
	img := s.cache.Get(buttonImage)
	legacyAtlas := false
	if img == nil {
		// 旧世代（MAIMIKO）的文件名没有下划线：sys_windowbutton。
		// 这张 436x60 是 6 列 × 3 行状态（常态/悬停/按下），每格 72x20。
		img = s.cache.Get("sys_windowbutton")
		legacyAtlas = img != nil
	}
	// 默认布局已经把 Image 直接写成 sys_windowbutton，此时 img 能取到，
	// 但仍然是旧世代的三行状态图集；只按“取不到”判断会让悬停高亮失效。
	if strings.EqualFold(buttonImage, "sys_windowbutton") {
		legacyAtlas = img != nil
	}
	if img == nil {
		return
	}
	for index, button := range s.ui.Toolbar.Buttons {
		if !button.Enabled {
			continue
		}
		srcX, srcY := button.SrcX, button.SrcY
		if legacyAtlas && img.Height >= 3*button.H {
			// 旧世代图集的状态行：第 0 行常态、第 1 行悬停、第 2 行按下。
			// AUTO/SKIP 是“开关”，打开后应保持按下态，否则点完看不出效果。
			active := (strings.EqualFold(button.Key, "AUTO") && s.autoActive) ||
				(strings.EqualFold(button.Key, "SKIP") && s.hostSkip)
			pressed := index == s.toolbarPressed && time.Since(s.toolbarPressedAt) < 160*time.Millisecond
			switch {
			case pressed || active:
				srcY += 2 * button.H
			case index == s.hoveredToolbar:
				srcY += button.H
			}
		}
		w, h := button.W, button.H
		if w <= 0 || h <= 0 {
			continue
		}
		s.stage.DrawRegion(img, srcX, srcY, w, h, button.X, originY+button.Y)
	}
}

// drawUIRun 把一行文字排到舞台画布（引擎只排版，字形由宿主画）。
//
// edge/shadow 来自 _system 的 [SYSTEM] SYS_DEF_TEXT_DRAW_SHADOW：
// 原版这个值是 2，含义就是“带 1px 描边 + 1px 阴影”。本作的对话框底图是
// 深色渐变，白字没有描边/阴影时边缘会糊进背景——手册截图里每个字都有
// 明显的黑描边，正是这个开关的效果。0 表示不描边。
//
// 对话框正文的两行用 TEXT_LINE_MAX 限制，**其它界面**（工具条标签、回想、
// 设置页的值）不能共用这个限制：回想一行就要画一整句、设置页的说明文字
// 有 3~4 行，套 2 行会被砍掉一半。所以这里只在调用方明确要求时限制行数。
func (s *Session) drawUIRun(text string, x, y, size int, color uint32, maxWidth int) {
	s.drawUIRunLines(text, x, y, size, color, maxWidth, 0)
}

// drawUIRunLines 是 drawUIRun 的“显式行数”版本：maxLines<=0 表示不限。
func (s *Session) drawUIRunLines(text string, x, y, size int, color uint32, maxWidth, maxLines int) {
	if text == "" || s.stage == nil {
		return
	}
	renderer := uiTextRenderer()
	if renderer == nil {
		return
	}
	lineHeight := size + 6
	edge, shadow := 0, 0
	if s.ui != nil && s.ui.Message.TextDrawShade > 0 {
		edge, shadow = 1, 1
	}
	// 描边色取“与正文反相的黑/白”：原版白字配黑边、黑字配白边（手册里
	// 姓名输入框的深色字就是白描边）。以前两个分支都写黑边，浅色底上的
	// 深色字会被黑边糊成一团。
	outline := uint32(0xFF000000)
	if luminance(color) < 0x80*3 {
		outline = 0xFFFFFFFF
	}
	rendered := renderer.RenderOutline(text, size, edge, shadow, lineHeight,
		maxWidth, maxLines, color, outline)
	if rendered == nil {
		return
	}
	s.stage.Canvas().AppendRuns(rendered.RunsAt(x, y))
}

// luminance 估算颜色亮度（用 r+g+b，与阈值 0x80*3 比较即可）。
func luminance(color uint32) int {
	r := int((color >> 16) & 0xFF)
	g := int((color >> 8) & 0xFF)
	b := int(color & 0xFF)
	return r + g + b
}

var uiRenderer = func() *textrender.Renderer {
	r, _ := textrender.New()
	return r
}()

func uiTextRenderer() *textrender.Renderer { return uiRenderer }

// hitToolbar 返回命中的工具条按钮下标（-1 表示没命中）。
func (s *Session) hitToolbar(x, y int) int {
	if s.ui == nil {
		return -1
	}
	originY := s.ui.Message.Y
	for index, button := range s.ui.Toolbar.Buttons {
		if !button.Enabled {
			continue
		}
		rect := config.Rect{X: button.X, Y: originY + button.Y, W: button.W, H: button.H}
		if rect.Contains(x, y) {
			return index
		}
	}
	return -1
}
