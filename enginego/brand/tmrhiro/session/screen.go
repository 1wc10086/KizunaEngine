// 本文件把 VM 收集的"脚本定义界面"画出来并处理命中。
//
// 原版这些页面全部由脚本定义：底图来自 0x92（或 op4/0xc3 的四张图），每一格
// 的矩形与跳转标签来自 op4/0x64，页面按钮（PREVIOUS/RETURN/NEXT）来自 0x23。
// 引擎只是照这些数字贴图 + 画字；玩家点格子时，引擎把同一行的"标签"
// 交回脚本（`TitleSelect`），所以跳转逻辑仍属于原作。
//
// 分类：view（CG/场景/BGM 鉴赏）、chara（立绘查看）、select（站选择）、
// confirm（PERCENT 100/0 这类选择框）。分类依据是图形集与按钮标签的组合，
// 不写死在脚本名上——同一条 `view` 脚本里有 20 多个页面。
package session

import (
	"strings"

	"kizuna/enginego/brand/tmrhiro/config"
	"kizuna/enginego/brand/tmrhiro/grd"
	"kizuna/enginego/brand/tmrhiro/vm"
)

// syncScreen 把 VM 的界面状态取回 session（在 absorb 末尾调用）。
//
// 只保留脚本真的开过界面的情况：0x82 开一张新的界面 → vm.ScreenState 非空；
// 界面定义收尾（那条 0x10）后 VM 停在 StepAwaitTitle，此时界面仍然有效，
// 玩家点格子/按钮后脚本按标签跳转。
func (s *Session) syncScreen() {
	screen := s.vm.ScreenState()
	if screen == nil {
		s.screen = nil
		return
	}
	s.screen = screen
	// 界面菜单的悬停下标由 Pointer 维护，但换界面时必须清掉，
	// 否则新页面的第一格会带着上一页的高亮。
	if s.screenHover >= len(screen.Buttons) {
		s.screenHover = -1
	}
}

// composeScreen 画脚本定义的界面（鉴赏/立绘/选择/确认）。
//
// 层序：底图（或 cgmodeNN 整屏图）→ 网格单元 → 页面按钮 → 文字。
// 网格里的缩略图由 session 现场合成（fm_ 宏 → 部件贴到一起），
// 未完成的格子用 Graphic.Incomplete 盖一层 "NO DATA"。
func (s *Session) composeScreen() {
	screen := s.screen
	if screen == nil {
		return
	}
	origin := 0
	base := screen.Base
	if base == "" {
		base = screen.Graphic.Base
	}
	if base != "" {
		if img := s.cache.Get(base); img != nil {
			// 界面的整屏图（menu/cgmode01/hsmode01…）都是 1280x720、偏移 0，直接贴。
			s.stage.DrawImage(img, img.OffsetX, img.OffsetY+origin)
		}
	}
	// 页面按钮（PREVIOUS/RETURN/NEXT、CG GALLERY 的页签等）已经画在底图上，
	// 只需要把悬停那一块换成 *_on 的高亮版本。
	// 注意不能整张铺 *_on：它把所有按钮都画成亮色，看起来像全部被选中。
	if s.screenHover >= 0 && screen.BaseOn != "" {
		if rect, ok := s.screenHoverRect(); ok && rect.X >= 0 && rect.W > 0 {
			if hover := s.cache.Get(screen.BaseOn); hover != nil {
				s.stage.DrawRegion(hover, rect.X, rect.Y, rect.W, rect.H, rect.X, rect.Y)
			}
		}
	}
	// 网格单元。
	s.drawScreenItems(screen)
	// 角色选择（op1/0xb2 + 0x43）：底图、三张立绘卡、卡上的选中高亮。
	s.drawCharaSelect(screen)
	// 达成率：原版**只有 CG GALLERY（cgmodeNN）**的底图上写着
	// 「達成率 __%」；MEMORY（hsmodeNN）与 MUSIC GALLERY（musmode）的
	// 底图没有这行字，右侧是「マリア -1-」这类页码，再画数字会叠字。
	// 所以按底图名判断，而不是“只要有格子就画”。
	if strings.HasPrefix(strings.ToLower(base), "cgmode") {
		percent := screen.Percent
		if percent < 0 {
			// 数值不在脚本里，由全局解锁位算出来。
			percent = s.galleryPercent()
		}
		s.drawPercentValue(percent)
	}
}

// drawCharaSelect 画 CHARACTER SELECT（立绘选择界面）。
//
// 结构：cha_select_base 整屏底图 + select_button 图集里的三张立绘卡。
//
// select_button 是 720x2388 的 3 列 × 8 行图集（每格 240x298）：
//   - 第 0 行 常态；
//   - 第 1 行 选中（卡片发亮，原版用这一行表示"这套立绘被选中"）；
//   - 第 7 行 灰色 "complete"（剧情里已完成的立绘，原版压暗并写 complete）。
//
// 0x43 的每条记录给一张卡的位置与尺寸（见 vm.addCharaButton），
// 顺序即第 0/1/2 张。以前整个界面没有任何绘制代码，
// 玩家点 CHARACTER SELECT 只会看到底图（或者干脆什么都没画）。
func (s *Session) drawCharaSelect(screen *vm.Screen) {
	if screen.Chara.Base == "" && len(screen.Buttons) == 0 {
		return
	}
	base := screen.Chara.Base
	if base != "" {
		if img := s.cache.Get(base); img != nil {
			s.stage.DrawImage(img, img.OffsetX, img.OffsetY)
		}
	}
	atlas := s.cache.Get(screen.Chara.Button)
	if atlas == nil {
		return
	}
	// 图集里每张卡是**四行状态**（常态 / 选中 / 按下 / 已完成），同一列共用
	// 一个格子尺寸。0x43 给的 w/h 就是格子尺寸（本作 416x619），所以行高
	// 必须用它算，不能写死——以前固定成 597（那是别的作品的 240x597 卡），
	// 本作第二行以后的源 Y 会逐行偏移 22px，选中框贴到相邻状态上。
	for index, button := range screen.Buttons {
		if button.W <= 0 || button.H <= 0 {
			continue
		}
		cellW, cellH := button.W, button.H
		stateRows := atlas.Height / cellH
		if stateRows <= 0 {
			stateRows = 1
		}
		// 图集源坐标由脚本给出；缺失时按列号推（三列一组）。
		srcX := button.SrcX
		if srcX <= 0 && cellW > 0 && atlas.Width >= cellW*3 {
			srcX = (index % 3) * cellW
		}
		// SrcY 给出的是"这张卡当前的状态行"的起始：MGGW 的角色选择是 0
		// （常态），戦乙女 的技能树会给 183（3×61，已习得）。悬停时在
		// 该状态行的下一行取高亮帧，超出图集就保持原样。
		baseRow := 0
		if cellH > 0 {
			baseRow = button.SrcY / cellH
		}
		if baseRow >= stateRows {
			baseRow = stateRows - 1
		}
		row := baseRow
		if index == s.screenHover {
			row = baseRow + 1
		}
		if row >= stateRows {
			row = stateRows - 1
		}
		srcY := row * cellH
		if srcY+cellH > atlas.Height {
			srcY = baseRow * cellH
		}
		s.stage.DrawRegionScaled(atlas, srcX, srcY, cellW, cellH,
			button.X, button.Y, button.W, button.H, 255)
	}
}

// drawScreenPageButtons 画页面按钮（PREVIOUS/RETURN/NEXT、CGMODE 页签），
// 直接从当前底图里裁出按钮那一块再贴上：这些按钮不是独立贴图，而是画在
// cgmodeNN/hsmodeNN/menu 底图上的文字，原版就是用同一张图重贴一次表示按下。
//
// 高亮态用 *_on 底图的同一矩形（原版把所有按钮的亮色版本画在另一张整屏图上）。
func (s *Session) drawScreenPageButtons(screen *vm.Screen) {
	if screen.Base == "" {
		return
	}
	base := s.cache.Get(screen.Base)
	hover := s.cache.Get(screen.BaseOn)
	index := 0
	for _, item := range screen.Buttons {
		rect := config.Rect{X: item.X, Y: item.Y, W: item.W, H: item.H}
		if rect.W <= 0 || rect.H <= 0 {
			index++
			continue
		}
		if hover != nil && index == s.screenHover {
			s.stage.DrawRegion(hover, rect.X, rect.Y, rect.W, rect.H, rect.X, rect.Y)
			index++
			continue
		}
		if base != nil {
			s.stage.DrawRegion(base, rect.X, rect.Y, rect.W, rect.H, rect.X, rect.Y)
		}
		index++
	}
}

// drawScreenButtons 画（并高亮）界面的按钮。
//
// 按钮没有独立贴图：高亮态来自 hover 底图（"xxx_on"），也就是原版
// "同一张整屏图、只是按钮区域换成亮色版"。所以这里按按钮矩形裁 hover 图
// 的同一块贴上去，而不是整张铺开——整张铺开会让所有按钮同时发亮。
func (s *Session) drawScreenButtons(screen *vm.Screen) {
	// 旧世代 H 场景回想的按钮文字不在底图里（hscbase01a 中央是空白），
	// 必须由引擎画出来；否则玩家只看到一片空白，点哪里都可能命中
	// 看不见的重叠热区。先铺半透明底，再画显示文字。
	for _, button := range screen.Buttons {
		if button.Text == "" {
			continue
		}
		s.stage.Canvas().FillBlend(button.X, button.Y, button.W, button.H, 0x18, 0x20, 0x28, 0xB0)
		size := 15
		if button.H >= 26 {
			size = 14
		}
		avail := button.W - 8
		for size > 9 && runeAdvance(button.Text, size) > avail {
			size--
		}
		s.drawUIRun(button.Text, button.X+4, button.Y+(button.H-size)/2,
			size, 0xffffffff, avail)
	}
	for index, button := range screen.Buttons {
		if index != s.screenHover {
			continue
		}
		hover := screen.BaseOn
		if hover == "" {
			hover = screen.Graphic.BaseOn
		}
		if hover == "" {
			continue
		}
		if img := s.cache.Get(hover); img != nil {
			s.stage.DrawRegion(img, button.X, button.Y, button.W, button.H, button.X, button.Y)
		}
	}
}

// drawScreenItems 画网格单元。
func (s *Session) drawScreenItems(screen *vm.Screen) {
	for index, item := range screen.Items {
		switch item.Kind {
		case vm.ScreenItemCG:
			s.drawCgCell(screen, item, index)
		case vm.ScreenItemScene:
			s.drawSceneCell(screen, item, index)
		case vm.ScreenItemBGM:
			s.drawBGMRow(screen, item, index)
		}
	}
}

// drawCgCell 画一个 CG 格子：缩略图 + （未解锁时）NO DATA 覆盖。
//
// 一个格子里是同一组 CG 的若干变体（fm_A02_0001..0004）：原版只要看过其中
// 任意一张，整格就显示缩略图。缩略图也取**第一张已解锁的变体**，因为未看过
// 的变体不该被剧透。
func (s *Session) drawCgCell(screen *vm.Screen, item vm.ScreenItem, index int) {
	if len(item.Names) == 0 {
		s.drawMissingCell(screen, item)
		return
	}
	var frame *grd.Image
	for _, name := range item.Names {
		if !s.CgUnlockedByName(name) {
			continue
		}
		if img := s.stage.ResolveImage(name); img != nil && img.Width > 0 && img.Height > 0 {
			frame = img
			break
		}
	}
	if frame == nil {
		s.drawMissingCell(screen, item)
		return
	}
	// 原版把整屏 1280x720 的 CG 等比缩进 180x104 的格子（两者都是 16:9，
	// 所以缩放会铺满整格，不需要裁切）。
	s.stage.DrawImageScaled(frame, item.X, item.Y, item.W, item.H, 255)
	// 悬停：格子边框用 *_on 的同位置裁片（原版的高亮框就在底图上）。
	s.drawCellHover(screen, item, index)
}

// drawCellHover 给悬停的格子盖一层高亮框（来自 BaseOn 的同矩形）。
func (s *Session) drawCellHover(screen *vm.Screen, item vm.ScreenItem, index int) {
	if s.screenHover != len(screen.Buttons)+index || screen.BaseOn == "" {
		return
	}
	hover := s.cache.Get(screen.BaseOn)
	if hover == nil {
		return
	}
	if item.X+item.W > hover.Width || item.Y+item.H > hover.Height {
		return
	}
	s.stage.DrawRegion(hover, item.X, item.Y, item.W, item.H, item.X, item.Y)
}

// drawSceneCell 画场景单元：封面取该脚本里的第一张 CG。
func (s *Session) drawSceneCell(screen *vm.Screen, item vm.ScreenItem, index int) {
	if len(item.Names) == 0 {
		s.drawMissingCell(screen, item)
		return
	}
	// 解锁位按"脚本名"查，而不是按网格下标：HSCMODE 的每一页是按顺序列出
	// 若干脚本名（02_04、02_05…），下标与 _var 的 [HSC] 全局顺序不一致，
	// 用 index 查会把"看过的第一页"画成 NO DATA、把没看过的画成缩略图。
	if !s.sceneUnlockedByName(item.Names[0]) {
		s.drawMissingCell(screen, item)
		return
	}
	cover := s.sceneCover(item.Names[0])
	if cover == nil {
		s.drawMissingCell(screen, item)
		return
	}
	s.stage.DrawImageScaled(cover, item.X, item.Y, item.W, item.H, 255)
	s.drawCellHover(screen, item, index)
}

// drawBGMRow 画一行 BGM。
//
// 曲名**不在脚本里**：musmode 底图已经把 16 首曲子的标题画在格子里，
// musmode_on 是同一块的"反白"版本（白底 + 深色字）。所以这里只负责
// 换底板：悬停或正在播放的那一行贴 *_on 的同一矩形，其余保持底图。
//
// 以前这里用 drawUIRun 把名字（BGM01）画在格子上，并且拿"网格内下标"和
// screenHover（按钮数 + 网格下标）比较——两个下标口径不同，悬停永远不亮，
// 同时底图上的日文标题旁边又多出一行 "BGM01"。
func (s *Session) drawBGMRow(screen *vm.Screen, item vm.ScreenItem, index int) {
	hoverIndex := len(screen.Buttons) + index
	playing := len(item.Names) > 0 && s.galleryBGM == item.Names[0]
	if hoverIndex != s.screenHover && !playing {
		return
	}
	img := s.cache.Get(screen.BaseOn)
	if img == nil || item.W <= 0 || item.H <= 0 {
		return
	}
	if item.X+item.W > img.Width || item.Y+item.H > img.Height {
		return
	}
	s.stage.DrawRegion(img, item.X, item.Y, item.W, item.H, item.X, item.Y)
}

// drawMissingCell 画"空位/未完成"格子：原版的 nodata / incomplete 贴图。
func (s *Session) drawMissingCell(screen *vm.Screen, item vm.ScreenItem) {
	// 旧世代（MAIMIKO）0xC8 的第三个资源是 `plate`（128x96 的 NO DATA 板），
	// VM 把它收进 Graphic.Incomplete；新世代同位置也是格子用的未解锁遮罩。
	// 以前只看 Graphic.Empty，"nodata" 在旧作里又不存在，未解锁格子干脆
	// 什么都不画，鉴赏页看起来就是一片空底图。
	image := screen.Graphic.Incomplete
	if image == "" {
		image = screen.Graphic.Empty
	}
	if image == "" {
		image = "nodata"
	}
	if img := s.cache.Get(image); img != nil {
		// nodata 是 180x104，比格子小时居中；比格子大时缩到格子内。
		if img.Width > item.W || img.Height > item.H {
			s.stage.DrawImageScaled(img, item.X, item.Y, item.W, item.H, 255)
			return
		}
		x := item.X + (item.W-img.Width)/2
		y := item.Y + (item.H-img.Height)/2
		s.stage.DrawImage(img, x, y)
	}
}

// drawScreenPercent 画达成率（右上角「達成率 NN%」）。
//
// 原版底图 cgmodeNN 上已经画好「達成率」和「%」两个字样，中间的数字用
// sys_number 图集（197x26 的 10 个数字，每个 20x26）逐位贴上去。
// 以前这里用 drawUIRun 把整句文字画一遍：底图上的「%」还在，中间却又多出
// 一段文字，字号与位置都对不上，看上去就是"达成率没正常显示"。
// 现在按原版做法只贴数字，x 从 VIEW_CG_PERCENT 的坐标起逐位推进。
func (s *Session) drawScreenPercent(screen *vm.Screen) {
	s.drawPercentValue(screen.Percent)
}

// drawPercentValue 按数值画达成率数字（没有界面上下文时也能用）。
//
// 底图 cgmodeNN 上「達成率」结束于 x≈1127、后面的「%」从 x≈1233 起，
// 中间 1128..1232 这段空白就是放数字的位置。_system 的 VIEW_CG_PERCENT
// 给的是 1031（“%”的起点）——右对齐到 % 前才是原版的样子：个位数时
// 数字紧贴 %，两位数时向左延伸。
func (s *Session) drawPercentValue(percent int) {
	v := s.ui.View
	right := v.PercentX
	y := v.PercentY
	if right <= 0 {
		right = 1231
	}
	if y <= 0 {
		y = 86
	}
	digits := itoaPercent(percent)
	img := s.cache.Get("sys_number")
	if img == nil {
		// 没有数字图集时退回文字（其它世代的作品仍能显示）。
		s.drawUIRun("達成率 "+digits+"%", right-140, y, 20, 0xffffffff, 200)
		return
	}
	// 图集是 10 个等宽数字：第 i 个的源 x = i*字数宽，宽度 = 图宽/10。
	digitW := img.Width / 10
	if digitW <= 0 {
		return
	}
	unitW := v.NumberW
	if unitW <= 0 {
		unitW = digitW
	}
	unitH := v.NumberH
	if unitH <= 0 {
		unitH = img.Height
	}
	// 1 = 右对齐到 PercentX（本作）：个位数贴着「%」、两位数向左延伸。
	cx := right
	if v.PercentAlign != 0 {
		cx = right - unitW*len(digits)
	}
	for _, ch := range digits {
		if ch < '0' || ch > '9' {
			continue
		}
		src := int(ch-'0') * digitW
		s.stage.DrawRegionScaled(img, src, 0, digitW, img.Height, cx, y, unitW, unitH, 255)
		cx += unitW
	}
}

func itoaPercent(value int) string {
	if value <= 0 {
		return "0"
	}
	if value > 100 {
		value = 100
	}
	return itoa(value)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	out := make([]byte, 0, 4)
	for value > 0 {
		out = append([]byte{byte('0' + value%10)}, out...)
		value /= 10
	}
	return string(out)
}

// hitScreenButton 返回命中的按钮下标（含网格单元；-1 表示没命中）。
//
// 网格单元也是"按钮"：点 CG 格子等于选那个宏对应的页面。单元没有单独的
// 标签时，用它的名字（原版就是把宏名当标签传给 0x10 跳转）。
func (s *Session) hitScreenButton(x, y int) int {
	screen := s.screen
	if screen == nil {
		return -1
	}
	for index, item := range screen.Items {
		if item.W <= 0 || item.H <= 0 {
			continue
		}
		rect := config.Rect{X: item.X, Y: item.Y, W: item.W, H: item.H}
		if rect.Contains(x, y) {
			return len(screen.Buttons) + index
		}
	}
	for index, button := range screen.Buttons {
		rect := config.Rect{X: button.X, Y: button.Y, W: button.W, H: button.H}
		if rect.Contains(x, y) {
			return index
		}
	}
	return -1
}

// screenItemAt 把"命中下标"换算成网格单元（按钮下标不算单元）。
//
// 本作把两类可点项放在同一份命中列表里：先按钮后网格单元。MUSIC GALLERY
// 的曲目行是网格单元，但点它们不能走"标签跳转"，所以需要这个反查。
func (s *Session) screenItemAt(index int) (vm.ScreenItem, bool) {
	screen := s.screen
	if screen == nil || index < 0 {
		return vm.ScreenItem{}, false
	}
	itemIndex := index - len(screen.Buttons)
	if itemIndex < 0 || itemIndex >= len(screen.Items) {
		return vm.ScreenItem{}, false
	}
	return screen.Items[itemIndex], true
}

// screenLabel 返回某个命中下标对应的跳转标签。
func (s *Session) screenLabel(index int) string {
	screen := s.screen
	if screen == nil || index < 0 {
		return ""
	}
	if index < len(screen.Buttons) {
		return screen.Buttons[index].Label
	}
	itemIndex := index - len(screen.Buttons)
	if itemIndex < len(screen.Items) {
		item := screen.Items[itemIndex]
		if item.Label != "" {
			return item.Label
		}
		if len(item.Names) > 0 {
			return item.Names[0]
		}
	}
	return ""
}

// screenHoverLabel 用于绘制：网格单元悬停时返回它的矩形。
func (s *Session) screenHoverRect() (config.Rect, bool) {
	screen := s.screen
	if screen == nil || s.screenHover < 0 {
		return config.Rect{}, false
	}
	if s.screenHover < len(screen.Buttons) {
		b := screen.Buttons[s.screenHover]
		return config.Rect{X: b.X, Y: b.Y, W: b.W, H: b.H}, true
	}
	index := s.screenHover - len(screen.Buttons)
	if index >= 0 && index < len(screen.Items) {
		item := screen.Items[index]
		return config.Rect{X: item.X, Y: item.Y, W: item.W, H: item.H}, true
	}
	return config.Rect{}, false
}

// screenDefaultOr 返回界面的默认标签；没有时用给定的后备名。
func (s *Session) screenDefaultOr(fallback string) string {
	if s.screen != nil && s.screen.Default != "" {
		return s.screen.Default
	}
	return fallback
}

// displayName 把脚本名整理成可读标题（只用于日志/无障碍文本）。
func displayName(name string) string {
	return strings.TrimSpace(name)
}
