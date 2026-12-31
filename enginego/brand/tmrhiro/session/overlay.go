// 本文件是引擎自绘的模态界面：暂停菜单、存/读档、设置、回想、确认框。
//
// 为什么这些界面必须由引擎画：原版的坐标、按钮图、页签、格子全部来自
// _system 与 AGRD（见 config/ui.go 的 SlotBoard / SystemScreen），Flutter 侧
// 另画一套会出现"按钮图是原版、热区是另一套"的错位。更要紧的是这些界面
// 与原版的状态机绑定（存档写进原版的槽位、设置直接改引擎音量与速度、
// 回想读引擎的已读记录），交给宿主等于承认引擎没有实现原版功能。
//
// 层序：界面底图（sys_save_base / sys_system_base_01 …）→ 格子/控件状态图
// → 文字。底图本身就是深色板，直接贴上即可（不参与舞台的反相混合）。
package session

import (
	"strings"

	"kizuna/enginego/brand/tmrhiro/config"
	"kizuna/enginego/brand/tmrhiro/grd"
)

// overlayKind 是引擎自绘的模态界面。互斥：同一帧至多一个。
type overlayKind uint8

const (
	overlayNone overlayKind = iota
	overlayMenu
	overlaySave
	overlayLoad
	overlayConfig
	overlayBacklog
	overlayConfirm
)

// composeOverlay 画当前界面。
func (s *Session) composeOverlay() {
	switch s.overlay {
	case overlayMenu:
		s.composeMenu()
	case overlaySave:
		s.composeSlotBoard(true)
	case overlayLoad:
		s.composeSlotBoard(false)
	case overlayConfig:
		s.composeConfig()
	case overlayBacklog:
		s.composeBacklog()
	case overlayConfirm:
		s.composeConfirm()
	}
}

// composeMenu 画暂停菜单（屏幕顶端那排「セーブ / ロード / システム /
// タイトル画面 / ゲーム終了 / 回想終了」）。
//
// 底图是 sys_window_menu（1280x48 的深色条），按钮是 sys_window_button 的
// 第 4..5 行（悬停用 sys_window_button02 的同一区域）。
func (s *Session) composeMenu() {
	bar := s.ui.Menu
	if img := s.cache.Get("sys_window_menu"); img != nil {
		s.stage.DrawImage(img, 0, 0)
	}
	// 按钮图 sys_window_button 是 577x165 的图集：
	//   第 0 行 = 常态（Q-SAVE / Q-LOAD / … 与顶栏菜单的 セーブ / ロード / …），
	//   第 1 行 = 悬停/选中。
	// 每个按钮的源矩形已经在 [MESSAGEWINDOW] 的 TWB_* 里给出（SrcX/SrcY），
	// 悬停时把同一块换成下一行（+H）的图——原版就是这么切的。
	// 以前悬停时换整张 sys_window_button02，那张图的排布与常态图不完全一致，
	// 按钮会串位。
	normal := s.cache.Get("sys_window_button")
	if normal == nil {
		return
	}
	hover := s.cache.Get("sys_window_button02")
	if hover == nil {
		hover = normal
	}
	for index, button := range bar.Buttons {
		if !button.Enabled {
			continue
		}
		src := normal
		srcY := button.SrcY
		if index == s.overlayHover {
			src = hover
		}
		if button.SrcY+button.H <= src.Height {
			srcY = button.SrcY
		}
		s.stage.DrawRegion(src, button.SrcX, srcY, button.W, button.H, button.X, button.Y)
	}
}

// slotRect 返回当前页第 index 格（0 起）的矩形。
func (s *Session) slotRect(board config.SlotBoard, index int) config.Rect {
	col := index % board.Cols
	row := index / board.Cols
	x := board.BaseX + col*board.GapX
	y := board.BaseY + row*board.GapY
	return config.Rect{X: x, Y: y, W: board.TileW, H: board.TileH}
}

// slotCount 返回每页格数。
func slotCount(board config.SlotBoard) int {
	if board.Rows > 0 && board.Cols > 0 {
		return board.Rows * board.Cols
	}
	return 10
}

// composeSlotBoard 画存/读档界面。
//
// 原版只画"当前页的 10 格"：两列五行，每格 544x90；左侧缩略图 128x72 在
// (19,9)，右侧从 (200,10) 起三行文字（NO.001 / 日期 / 台词摘要）。
// 空位的格子贴 sys_save_button 里的 "NO DATA" 图块（180x104 那块灰色渐变）。
func (s *Session) composeSlotBoard(saveMode bool) {
	board := s.ui.Save
	base := "sys_save_base"
	button := "sys_save_button"
	label := "SAVE"
	if !saveMode {
		board = s.ui.Load
		base = "sys_load_base"
		button = "sys_load_button"
		label = "LOAD"
	}
	if s.system == nil {
		// 旧世代（MAIMIKO）的存/读档页是 sys_save01 / sys_load01 整屏图，
		// 2 列 × 5 行的格子已经画在图里。以前只找新名字 sys_save_base，
		// 取不到就只剩黑色背景 + 悬空的文字，玩家会以为存档界面坏了。
		s.composeLegacySlotBoard(board, saveMode)
		return
	}
	if img := s.cache.Get(base); img != nil {
		s.stage.DrawImage(img, img.OffsetX, img.OffsetY)
	}
	// 页签：SAVE_PAGE_POS 的 10 个按钮，当前页高亮。
	s.drawPageTabs(board, button)
	// 返回/自动/删档按钮（图集里的裁片）。
	if img := s.cache.Get(button); img != nil {
		s.drawCroppedButton(img, board.ReturnX, board.ReturnY, board.ReturnSrcX, board.ReturnSrcY, board.ReturnW, board.ReturnH)
		s.drawCroppedButton(img, board.AutoX, board.AutoY, board.AutoSrcX, board.AutoSrcY, board.AutoW, board.AutoH)
		s.drawCroppedButton(img, board.DelX, board.DelY, board.DelSrcX, board.DelSrcY, board.DelW, board.DelH)
	}
	perPage := slotCount(board)
	start := s.overlayPage * perPage
	for i := 0; i < perPage; i++ {
		slot := uint32(start + i + 1)
		rect := s.slotRect(board, i)
		entry, has := s.slotEntry(slot)
		s.drawSlotFrame(rect)
		if !has {
			s.drawNoData(button, board, rect)
			s.drawSlotText(board, rect, slot, "", "", false)
			continue
		}
		if thumb, ok := s.store.LoadThumb(slot); ok {
			s.drawThumb(thumb, rect.X+board.ThumbX, rect.Y+board.ThumbY, board.ThumbW, board.ThumbH)
		}
		s.drawSlotText(board, rect, slot, entry.SavedAt, entry.Summary, true)
		if i == s.overlayHover {
			s.drawSlotHover(button, rect)
		}
	}
	// 「SAVE」「ページ」这两个字样已经画在 sys_save_base 的页头上，这里
	// 不再叠字——以前又写了一遍 “SAVE” 和 “ページ 1 / 10”，和底图叠成
	// 两层、还把页签挤到文字下面。当前页由页签的高亮帧表示。
	_ = label
}

// composeLegacySlotBoard 画旧世代（MAIMIKO）的存/读档页。
//
// sys_save01 / sys_load01 是 777x532 的整屏图，里面已经画好：
//   - 顶部 SAVE/LOAD 标题与页码栏
//   - 2 列 × 5 行、每格约 376x88 的存档框
//
// 引擎只需要在格子里补缩略图、No. 与日期/摘要。空位画 "NO DATA"，
// 底部再补页签与“戻る”热区（对应 pointerSlotBoard 的默认坐标）。
func (s *Session) composeLegacySlotBoard(board config.SlotBoard, saveMode bool) {
	baseName := "sys_save01"
	if !saveMode {
		baseName = "sys_load01"
	}
	base := s.cache.Get(baseName)
	if base != nil {
		s.stage.DrawImage(base, base.OffsetX, base.OffsetY)
	} else {
		s.stage.Canvas().Fill(0, 0, s.frameW, s.frameH, 0x10, 0x12, 0x14, 0xFF)
	}
	perPage := slotCount(board)
	start := s.overlayPage * perPage
	for i := 0; i < perPage; i++ {
		slot := uint32(start + i + 1)
		rect := s.slotRect(board, i)
		entry, has := s.slotEntry(slot)
		if has {
			if thumb, ok := s.store.LoadThumb(slot); ok {
				s.drawThumb(thumb, rect.X+8, rect.Y+8, 132, 74)
			}
			s.drawUIRunLines("No."+padSlot(slot), rect.X+148, rect.Y+8, 18, 0xffffffff, rect.W-156, 1)
			if entry.SavedAt != "" {
				s.drawUIRunLines(entry.SavedAt, rect.X+148, rect.Y+30, 15, 0xffc8c8c8, rect.W-156, 1)
			}
			if entry.Summary != "" {
				s.drawUIRunLines(entry.Summary, rect.X+148, rect.Y+52, 14, 0xffe0e0e0, rect.W-156, 1)
			}
		} else {
			s.drawUIRunLines("NO DATA", rect.X+148, rect.Y+28, 18, 0xffa0a0a0, rect.W-156, 1)
		}
		if i == s.overlayHover {
			s.stage.Canvas().FillBlend(rect.X, rect.Y, rect.W, rect.H, 0x50, 0x60, 0x70, 0x40)
		}
	}
	// 页签与返回：位置沿用 pointerSlotBoard 的默认热区，保证画出来的
	// 地方就是能点的地方。
	for page := 0; page < board.PageMax; page++ {
		var col uint32 = 0xFFFFFFFF
		if page == s.overlayPage {
			col = 0xFFFFE060
		}
		x := board.PageX + page*board.PageStepX
		s.drawUIRun(itoa(page+1), x+board.PageW/2-6, board.PageY+4, 20, col, board.PageW)
	}
	s.drawUIRun("戻る", board.ReturnX+20, board.ReturnY+8, 20, 0xffffffff, board.ReturnW)
}

// drawPageTabs 画页签（1..N），当前页用 SetPage 的选中帧。
//
// 页签不是文字：它是 sys_save_button 底部那排“深色方块 + 数字”，选中页
// 用白底黑字的另一帧。图集里 1..10 是 60x27 的格子（x = 60*k，y=270 起），
// 后面接着「オートセーブ」「データ削除」两块 100x27/104x27。
// 以前只用 drawUIRun 在空白处写数字，底图上没有任何方块，所以玩家看到
// “页码孤零零地挂在一条线下面”。
func (s *Session) drawPageTabs(board config.SlotBoard, button string) {
	atlas := s.cache.Get(button)
	if atlas == nil {
		// 缺图集时退回文字（至少能看出当前页）。
		for page := 0; page < board.PageMax; page++ {
			x := board.PageX + page*board.PageStepX
			s.drawUIRun(itoa(page+1), x+board.PageW/2-6, board.PageY+4, 22,
				stateColor(boolToU32(page == s.overlayPage)), board.PageW)
		}
		return
	}
	// 页签数字格：源块 60x27，屏幕 60x27（SAVE_PAGE_POS 的 5/6 字段）。
	cellW, cellH := board.PageW, board.PageH
	if cellW <= 0 {
		cellW = 60
	}
	if cellH <= 0 {
		cellH = 27
	}
	tabTop := atlas.Height - 3*cellH // 三行：常态 / 选中 / 悬停
	if tabTop < 0 {
		tabTop = 270
	}
	step := board.PageStepX
	if step <= 0 {
		step = cellW
	}
	perRow := board.PagePerRow
	if perRow <= 0 {
		perRow = board.PageMax
	}
	for page := 0; page < board.PageMax; page++ {
		col := page % perRow
		row := page / perRow
		x := board.PageX + col*step
		y := board.PageY + row*cellH
		srcX := page * cellW
		state := 0
		if page == s.overlayPage {
			state = 1
		}
		srcY := tabTop + state*cellH
		if srcX+cellW > atlas.Width || srcY+cellH > atlas.Height {
			// 图集里没有这一页的格子：只贴数字。
			s.drawUIRun(itoa(page+1), x+cellW/2-6, y+4, 22,
				stateColor(boolToU32(state == 1)), cellW)
			continue
		}
		s.stage.DrawRegion(atlas, srcX, srcY, cellW, cellH, x, y)
	}
}

// boolToU32 把 bool 变成 stateColor 需要的 0/1。
func boolToU32(on bool) uint32 {
	if on {
		return 1
	}
	return 0
}

// stateColor 是页签/按钮的常态与选中颜色（原版选中态是亮黄）。
func stateColor(state uint32) uint32 {
	if state == 1 {
		return 0xffffff00
	}
	return 0xffffffff
}

// drawSlotFrame 给一个存档格画底板与描边（原版每格是"深色底 + 1px 白框"）。
//
// 底板不透明：存档界面盖在剧情画面上，半透明会让背景透出来、文字难读；
// 原版 SAVE.JPG 里格子内部就是接近纯黑。
func (s *Session) drawSlotFrame(rect config.Rect) {
	s.stage.Canvas().FillBlend(rect.X, rect.Y, rect.W, rect.H, 0x10, 0x12, 0x14, 0xF2)
	s.stage.Canvas().Fill(rect.X, rect.Y, rect.W, 1, 0xC8, 0xC8, 0xC8, 0xFF)
	s.stage.Canvas().Fill(rect.X, rect.Y+rect.H-1, rect.W, 1, 0xC8, 0xC8, 0xC8, 0xFF)
	s.stage.Canvas().Fill(rect.X, rect.Y, 1, rect.H, 0xC8, 0xC8, 0xC8, 0xFF)
	s.stage.Canvas().Fill(rect.X+rect.W-1, rect.Y, 1, rect.H, 0xC8, 0xC8, 0xC8, 0xFF)
}

// drawNoData 画空位的 "NO DATA" 图块。
//
// 图块是 sys_save_button 里 (0,0)-(180,104)，原版贴在格子左侧的缩略图位置
// （与 SAVE_B_THUM_POS 的 19,9 对齐）；右侧留白接 "No.001" 与日期。
func (s *Session) drawNoData(button string, board config.SlotBoard, rect config.Rect) {
	img := s.cache.Get(button)
	if img == nil {
		return
	}
	// NO DATA 图块在缩略图位置（SAVE_B_THUM_POS），尺寸与缩略图一致（128x72）；
	// 按 180x104 原尺寸贴会溢出 90px 高的格子，压住下面一行（手册里图块
	// 就停在格内）。
	w, h := board.ThumbW, board.ThumbH
	if w <= 0 || h <= 0 {
		w, h = 128, 72
	}
	x := rect.X + board.ThumbX
	if board.ThumbX <= 0 {
		x = rect.X + 19
	}
	y := rect.Y + board.ThumbY
	if board.ThumbY <= 0 {
		y = rect.Y + 9
	}
	s.stage.DrawRegionScaled(img, 0, 0, 180, 104, x, y, w, h, 255)
}

// drawSlotHover 给悬停格贴原版的“选中底板”。
//
// sys_save_button 的纵向布局：
//
//	0..90    常态格（黑底 + 左侧 NO DATA/缩略图 + 右侧文字）
//	90..180  悬停格（整格改为浅灰底，文字仍是深色）
//	180..270 第二组常态/悬停（与上一组同形，供另一行的格子用）
//	270..351 页签与「オートセーブ」「データ削除」
//
// 右上角的 return 箭头也在 0..90 这一段（x≈544..637）。以前用 (0,272)
// 那一带（页签行）当悬停底板，格子会被整条页签盖住。
func (s *Session) drawSlotHover(button string, rect config.Rect) {
	img := s.cache.Get(button)
	if img == nil {
		return
	}
	const cellW, cellH = 544, 90
	if rect.W != cellW || rect.H != cellH {
		s.stage.DrawRegionScaled(img, 0, cellH, cellW, cellH,
			rect.X, rect.Y, rect.W, rect.H, 255)
		return
	}
	s.stage.DrawRegion(img, 0, cellH, cellW, cellH, rect.X, rect.Y)
}

// drawSlotText 画格子里的三行文字。
//
// 三行都是**单行**（原版的 SAVE_B_TEXT_POS 给的是"x, y, 行距"，每行一次
// 文本输出，超宽的部分被卡片边界裁掉）。以前这里按默认宽度无限折行，长台词
// 会折成两三行、最后一行的 y 超出格子下沿，玩家看到摘要压在下一格上。
// 现在按格子可用宽度先截断，再显式限定一行。
func (s *Session) drawSlotText(board config.SlotBoard, rect config.Rect, slot uint32, savedAt, summary string, hasData bool) {
	x := rect.X + board.TextX
	y := rect.Y + board.TextY
	line := board.TextNext
	if line <= 0 {
		line = 20
	}
	// 可用宽度：从文字起点到格子右沿留 8px 余量。
	maxWidth := rect.W - board.TextX - 8
	if maxWidth <= 0 {
		maxWidth = 320
	}
	s.drawUIRunLines(truncateToWidth("No."+padSlot(slot), 20, maxWidth),
		x, y, 20, 0xffffffff, maxWidth, 1)
	dateText := "----/--/-- --:--"
	if hasData && savedAt != "" {
		// 存档里记的是 "No.003 : 2026/11/17 09:12"：编号已经单独画了一行，
		// 这里只保留时间，避免"No.003 No.003"重复。
		if idx := strings.Index(savedAt, ": "); idx >= 0 {
			dateText = savedAt[idx+2:]
		} else {
			dateText = savedAt
		}
	}
	s.drawUIRunLines(truncateToWidth(dateText, 16, maxWidth),
		x, y+line, 16, 0xffc0c0c0, maxWidth, 1)
	if hasData && summary != "" {
		s.drawUIRunLines(truncateToWidth(summary, 16, maxWidth),
			x, y+line*2, 16, 0xffe0e0e0, maxWidth, 1)
	}
}

// composeConfig 画设置界面。
//
// 底图是 sys_system_base_01..05（一页一张），左侧导航与每个控件都在
// SYSTEM_PARTS_* 里定义；控件状态图是 sys_system_button_01 里的裁片。
// 原版把这些控件写成"种类 + 矩形 + 状态阵列"，这里按种类分派：
//
//	SW_ONE    单击一次切换（ON/OFF）
//	SW_GROUP  N 个互斥状态（模式选择、档位）
//	SW_SLIDE  滑杆（音量、不透明度）
//	SW_PUSH   立绘/角色设定入口
func (s *Session) composeConfig() {
	// 旧世代（MAIMIKO）没有 _system，但资源里有 sys_system01/02 两张
	// 800x600 设置页（文字设定 / 音设定）。以前这里走新世代的
	// sys_system_base_0N，取不到图就只剩黑屏——玩家看到的就是“設定
	// 画面完全没有”。这两张图本身已经画好页签、滑条与文字，按 GRD 的
	// Offset 贴上就是原版界面。
	if s.system == nil {
		s.composeLegacyConfig()
		return
	}
	page := s.overlayPage
	if page < 0 {
		page = 0
	}
	if page >= s.ui.System.PageMax {
		page = s.ui.System.PageMax - 1
	}
	// 设置页必须挡住剧情画面：底图是 1225x699 的贴图，四角之外（0..28、
	// 1253..1280 等）原本会露出游戏画面，玩家会看到"设置界面压着立绘"。
	// 原版这里是整屏覆盖，所以先铺一层不透明底，再贴底图。
	s.stage.Canvas().Fill(0, 0, s.frameW, s.frameH, 0x08, 0x0A, 0x0C, 0xFF)
	base := "sys_system_base_0" + itoa(page+1)
	if img := s.cache.Get(base); img != nil {
		s.stage.DrawImage(img, img.OffsetX, img.OffsetY)
	}
	// 左侧导航（5 个页签）与底部三个动作按钮。
	//
	// 这些文字**不在底图里**：sys_system_base_0N 只画了面板与分隔线，页签/按钮
	// 的文字都在 sys_system_button_01 里（S_PAGE 给 5 个 144x25 的格子、
	// 图集步进 144；S_GAME/S_END/S_TITLE 各一格）。以前这里只给选中页画一条
	// 下划线，理由是"底图上已经有文字"——对本作不成立，于是设置页左侧
	// 整块空白，但热区仍然工作（点空白处能切页）。现在按图集原样贴：
	// 常态第 0 行、选中/悬停第 1 行。
	s.drawSystemNav(page)
	// 控件：只画当前页的（PARTS 的编号前两位是页号）。
	for _, part := range s.ui.System.Parts {
		// 99xx 是全局导航（5 个页签 + 底部三按钮），每一页都要画：
		// partPage("SYSTEM_PARTS_9901") 得到 99，按页号过滤会让导航整个消失。
		if part.Page == 99 {
			s.drawSystemPart(part)
			continue
		}
		// Page 是 SYSTEM_PARTS_XXYY 的 XX（1 起）；page 是 0 起的当前页。
		if part.Page != page+1 {
			continue
		}
		s.drawSystemPart(part)
	}
}

// composeLegacyConfig 画旧世代（MAIMIKO）的设置页。
//
// 资源只有两张 800x600 整屏图：
//   sys_system01 = 文字设定
//   sys_system02 = 音设定
//
// 图里已经画好页签、滑条、ON/OFF 与底部按钮，引擎只需要按 GRD 的
// (OffsetX,OffsetY) 贴图；交互由 pointerLegacyConfig 的底部热区完成。
func (s *Session) composeLegacyConfig() {
	page := s.overlayPage
	if page < 0 || page > 1 {
		page = 0
	}
	s.stage.Canvas().Fill(0, 0, s.frameW, s.frameH, 0x08, 0x0A, 0x0C, 0xFF)
	name := "sys_system01"
	if page == 1 {
		name = "sys_system02"
	}
	img := s.cache.Get(name)
	if img == nil {
		// 老包缺页时退回一张纯色底，至少不会把剧情画面留在后面。
		s.drawUIRun("設定", 40, 40, 24, 0xffffffff, s.frameW-80)
		return
	}
	s.stage.DrawImage(img, img.OffsetX, img.OffsetY)
}

// drawSystemNav 画设置页的左侧页签与底部三个动作按钮。
//
// 几何全部来自 SYSTEM_PARTS_99xx：S_PAGE 的 5 个页签是"竖排列"写法
// （ColStep=0、RowStepY=30、SrcStep=144），图集里 5 个格子横排；底部
// S_GAME/S_END/S_TITLE 各 144x25，图集源坐标已经由配置给出。
//
// 状态只有两行：第 0 行常态、第 1 行选中/悬停（图集里第 2 行是按下态，
// 本作不需要）。
func (s *Session) drawSystemNav(page int) {
	atlas := s.cache.Get("sys_system_button_01")
	if atlas == nil || s.system == nil {
		return
	}
	for _, part := range s.ui.System.Parts {
		if part.Page != 99 || part.W <= 0 || part.H <= 0 {
			continue
		}
		switch part.Key {
		case "S_PAGE":
			total := part.Total
			if total <= 0 {
				total = s.ui.System.PageMax
			}
			srcStep := part.SrcStep
			if srcStep == 0 {
				srcStep = part.W
			}
			rowStep := part.RowStepY
			if rowStep <= 0 {
				rowStep = part.H
			}
			for i := 0; i < total; i++ {
				sx := part.SrcX + i*srcStep
				sy := part.SrcY
				if i == page || i == s.overlayHover {
					sy += part.H
				}
				s.drawNavFrame(atlas, sx, sy, part.W, part.H, part.X, part.Y+i*rowStep)
			}
		case "S_GAME", "S_TITLE", "S_END":
			rect := config.Rect{X: part.X, Y: part.Y, W: part.W, H: part.H}
			sy := part.SrcY
			if rect.Contains(s.overlayHoverX, s.overlayHoverY) {
				sy += part.H
			}
			s.drawNavFrame(atlas, part.SrcX, sy, part.W, part.H, part.X, part.Y)
		}
	}
}

// drawNavFrame 贴一块导航图集，越界时跳过（不同作品的图集高度不一致）。
func (s *Session) drawNavFrame(atlas *grd.Image, sx, sy, w, h, x, y int) {
	if atlas == nil || sx < 0 || sy < 0 || sx+w > atlas.Width || sy+h > atlas.Height {
		return
	}
	s.stage.DrawRegion(atlas, sx, sy, w, h, x, y)
}

// drawSystemPart 画一个设置控件。
//
// 几何一律来自 config.SystemPart（字段含义见那边的注释），这里不再猜：
//
//   - 第 i 个单元的屏幕位置 = X + i*ColStep，图集源坐标 = SrcX + i*SrcStep；
//     两者都带符号（负 = 向左排）。on/off 组的 ON 在 X-168、图集里在
//     SrcX-160 就是这个原因。
//   - 每行 PerRow 个单元，行距 RowStepY（多行控件：サウンド 8×2、
//     確認メッセージ 8×2）。
//   - 图集里同一单元的三种状态竖排：第 0 行常态、第 1 行选中、第 2 行悬停。
//
// 早期实现把选项一律当成"从 X 往右、从 SrcX 往右"贴，多行控件也当成一行，
// 于是 ON/OFF 左右颠倒、第二行压在第一行上；命中矩形又按整行算，点滑杆
// 会先命中同一行的开关组。
func (s *Session) drawSystemPart(part config.SystemPart) {
	button := s.cache.Get("sys_system_button_01")
	if button == nil || part.W <= 0 || part.H <= 0 || part.SrcX < 0 || part.SrcY < 0 {
		return
	}
	if part.Kind == "SW_SLIDE" {
		s.drawSystemSlide(part, button)
		return
	}
	// 左侧页签与底部三个动作按钮由 drawSystemNav 统一贴图集（文字在图集里，
	// 不在底图上），这里跳过，避免同一格贴两次。
	switch part.Key {
	case "S_PAGE", "S_GAME", "S_TITLE", "S_END":
		return
	}
	options := part.Total
	if options <= 0 {
		options = 1
	}
	perRow := part.PerRow
	if perRow <= 0 {
		perRow = 1
	}
	// 图集步进与屏幕步进同符号：负步进时 SrcX 指向**最右一格**（ON|OFF 的
	// SrcX=160 是 OFF、SrcStep=-160 指向 ON=0）。所以第一格要按
	// SrcX + (perRow-1)*SrcStep 定位，与 systemPartCell 的算法保持一致，
	// 否则 ON/OFF 的文字会左右互换（点 ON 高亮 OFF）。
	srcFirst := part.SrcX
	srcStep := part.SrcStep
	if srcStep < 0 {
		srcFirst = part.SrcX + (perRow-1)*srcStep
		srcStep = -srcStep
	}
	vertical := part.ColStep == 0 && perRow == 1 && options > 1
	for i := 0; i < options; i++ {
		row, col := i/perRow, i%perRow
		x, y := s.systemPartCell(part, i)
		// 竖排列的图集仍是一行横排（S_PAGE 的 5 个页签在 atlas x=0/144/288…），
		// 所以源 x 按单元下标走，而不是列号。
		srcCol := col
		if vertical {
			srcCol = i
		}
		sx := srcFirst + srcCol*srcStep
		if sx < 0 || sx+part.W > button.Width || part.SrcY+part.H > button.Height {
			continue
		}
		// 常态帧（图集第 0 行）。
		s.stage.DrawRegion(button, sx, part.SrcY, part.W, part.H, x, y)
		// 选中帧（图集第 1 行）只贴在当前值那一格。
		if s.systemRowChoice(part, row) == col && part.SrcY+part.H*2 <= button.Height {
			s.stage.DrawRegion(button, sx, part.SrcY+part.H, part.W, part.H, x, y)
		}
	}
}

// systemRowChoice 返回第 row 行当前选中的列号。
//
// 多行控件（サウンド的 8×2、確認メッセージ的 8×2）每一行是**独立的**
// ON/OFF 开关（按键音/打ち付け音/キス音…），不是"一个 8 档选项排成两行"：
// 原版把行号当作第 0..Rows-1 个开关，列号才是 ON/OFF。所以档位按
// "键名+行号"分别保存，绘制时每行各自高亮。
func (s *Session) systemRowChoice(part config.SystemPart, row int) int {
	if part.Rows <= 1 {
		index, _ := s.systemPartState(part)
		if part.Total > 0 && part.PerRow > 0 {
			return index % part.PerRow
		}
		return index
	}
	// 多行控件按"键名#行号"回读；没存过的行用配置的出厂默认：
	// 確認メッセージ四行原版默认全 ON（SYS_DEF_MES_CONFIRM=1,1,1,1），
	// サウンド的按键音/打ち付け音默认 ON、其余 OFF。
	if value, ok := s.systemChoices[part.Key+"#"+itoa(row)]; ok {
		return value
	}
	switch part.Key {
	case "S_MES_CONFIRM":
		return 0
	}
	if lineDefaults, ok := systemRowDefault(part.Key); ok && row < len(lineDefaults) {
		return lineDefaults[row]
	}
	return 0
}

// systemRowDefault 是"多行开关"每组每一行的出厂默认列号（0=ON / 1=OFF）。
//
// 値取自 _system 的 SYS_DEF_*：本作只给了確認メッセージ的 1,1,1,1
// （原版首次进入设置页时四行都是 ON）；サウンド页的两组 8×2 是"効果音の
// 各通道开关"，出厂全 ON（手册 SETTING3.JPG 里射精音/打ち付け音等都是 ON）。
func systemRowDefault(key string) ([]int, bool) {
	switch key {
	case "S_SOUND_HSE", "S_SOUND_HSE03":
		return []int{0, 0, 0, 0}, true
	}
	return nil, false
}

// systemPartCell 返回第 index 个单元在屏幕上的左上角。
//
// 单元按"每行 PerRow 个"排：同一行 i%PerRow 个横向递增 ColStep，
// 行号 i/PerRow 竖向递增 RowStepY。ColStep 为负时从锚点向左铺（本作的
// ON/OFF 组就是这样：SrcX 指向 OFF，第一步往左才是 ON）。
func (s *Session) systemPartCell(part config.SystemPart, index int) (int, int) {
	perRow := part.PerRow
	if perRow <= 0 {
		perRow = 1
	}
	row := index / perRow
	col := index % perRow
	// 竖排列（PerRow==1）的横向步进是 0：S_PAGE 的 5 个页签 ColStep=0、
	// RowStepY=30，只沿 y 铺。以前把 0 当成“整行宽”，页签会横向漂出去。
	step := part.ColStep
	if step == 0 && perRow > 1 {
		step = part.W
	}
	rowStep := part.RowStepY
	if rowStep <= 0 {
		rowStep = part.H
	}
	// 负步进表示"配置里的 X 是**最右一格**的左沿，选项从它向左铺":
	// S_GRAPHIC=449,-168 的两块板实际是 ON 在 281、OFF 在 449；
	// S_MES_CONFIRM=1013,-168 的 8 格是 845/1013 两列。第一格的 x 因此是
	// X + (perRow-1)*step，行内用 |step| 向右递增，否则 ON/OFF 会左右颠倒
	// （点 ON 却落在 OFF 上、画出来也和原版反着）。
	firstX := part.X
	colStep := step
	if step < 0 {
		firstX = part.X + (perRow-1)*step
		colStep = -step
	}
	return firstX + col*colStep, part.Y + row*rowStep
}

// drawSystemSlide 画一组滑杆。
//
// 原版的外观（手册 SETTING_.JPG / SETTING3.JPG）：
//
//	MIN ──────────●────────── MAX
//
// 凹槽是一条 2px 的浅灰细线（两端各有一个小圆点收尾），滑块是图集里
// 12x26 的白色圆角块。凹槽的长度由 part.SlideX 给出（本作 336），
// 起点是 part.X；小圆点的圆心在 (X, y+2) 与 (X+SlideX, y+2)。
//
// 以前只有一条 2px 灰线 + 一个没有任何描边的滑块，在深色底上看不出
// “凹槽”，玩家会以为滑杆只是两行标签。
func (s *Session) drawSystemSlide(part config.SystemPart, atlas *grd.Image) {
	trackW := part.SlideX
	if trackW <= 0 {
		trackW = part.W
	}
	knobW := part.W
	if knobW <= 0 {
		knobW = 12
	}
	count := part.Total
	if count <= 0 {
		count = 1
	}
	rowStep := part.RowStepY
	if rowStep <= 0 {
		rowStep = part.H
	}
	canvas := s.stage.Canvas()
	for i := 0; i < count; i++ {
		rowIndex, rowMax := s.slideRowState(part, i)
		y := part.Y + i*rowStep
		midY := y + part.H/2
		trackY := midY - 1
		// 凹槽底：深色（原版是“凹进去”的槽，不是凸起）
		canvas.FillBlend(part.X, trackY, trackW, 3, 0x10, 0x14, 0x18, 0xB0)
		// 凹槽亮边：上 1px 浅灰，下 1px 更暗
		canvas.Fill(part.X, trackY, trackW, 1, 0xC8, 0xC8, 0xC8, 0xFF)
		canvas.Fill(part.X, trackY+2, trackW, 1, 0x50, 0x50, 0x50, 0xFF)
		// 两端圆点（原版凹槽的端点）
		canvas.Fill(part.X-2, trackY+1, 4, 1, 0xC8, 0xC8, 0xC8, 0xFF)
		canvas.Fill(part.X+trackW-2, trackY+1, 4, 1, 0xC8, 0xC8, 0xC8, 0xFF)
		ratio := 0.0
		if rowMax > 1 {
			ratio = float64(rowIndex) / float64(rowMax-1)
		}
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
		knobX := part.X + int(ratio*float64(trackW-knobW))
		// 滑块：图集里的圆钮（SrcX,SrcY,W,H）。
		if part.SrcX+knobW <= atlas.Width && part.SrcY+part.H <= atlas.Height {
			s.stage.DrawRegion(atlas, part.SrcX, part.SrcY, knobW, part.H, knobX, y)
		}
	}
}

// slideRowState 返回第 i 条滑杆的当前档位与满档数。
//
// 本作的滑杆分两类：
//   - 一条滑杆但多条值（不透明度：4 条分别是不透明度与 R/G/B，原版按
//     "窗口底色"保存 0..100，这里把同一个值画到 4 条轨道的同一位置）；
//   - 每条滑杆各自一个值（音量：BGM/ボイス/通常SE/H系SE 是 4 个独立音量，
//     配置按"每行一个"排列）。区分依据是键名：音量类按行号取各自的设置。
func (s *Session) slideRowState(part config.SystemPart, row int) (int, int) {
	const maxValue = 100
	// 先看有没有玩家拖动过的值（applySystemSlide 按"键名#行号"保存），
	// 有就按它画滑块；没有才回退到引擎里的实际音量/默认档位。
	if value, ok := s.systemChoices[part.Key+"#"+itoa(row)]; ok {
		return clampIntValue(value, maxValue), maxValue
	}
	switch part.Key {
	case "S_SOUND_VOLUME":
		// サウンド页的 4 条音轨：BGM / ボイス / 通常SE / H系SE。
		// H系SE 没有独立字段（原版把它并进 SE），第 3 条沿用 seVolume。
		switch row {
		case 0:
			return clampIntValue(int(s.bgmVolume*maxValue+0.5), maxValue), maxValue
		case 1:
			return clampIntValue(int(s.voiceVolume*maxValue+0.5), maxValue), maxValue
		}
		return clampIntValue(int(s.seVolume*maxValue+0.5), maxValue), maxValue
	case "S_SOUND":
		switch row {
		case 0:
			return clampIntValue(int(s.bgmVolume*maxValue+0.5), maxValue), maxValue
		case 1:
			return clampIntValue(int(s.voiceVolume*maxValue+0.5), maxValue), maxValue
		}
		return clampIntValue(int(s.seVolume*maxValue+0.5), maxValue), maxValue
	case "S_VP_SOUND_DOWN_VOLUME":
		// ボイス再生時の効果音 3 条：通常効果音 / H系効果音 / パンチングラブボイス，
		// 没有独立设置，按原版出厂 100% 画。
		return 100, maxValue
	case "S_WINDOW_STAT":
		// テキストウィンドウ 4 条：不透明度（SYS_DEF_WINDOW_STAT 的 alpha 0.7）
		// 与 R/G/B 255。不透明度按配置换算，其余固定 255。
		if row == 0 {
			return clampIntValue(int(s.windowAlphaScale()*100+0.5), maxValue), maxValue
		}
		return 255, 255
	}
	// 其它滑杆（例如 S_TEST_SLIDE 这类测试用控件）没有可观察行为，
	// 按满档画滑块位置。
	return maxValue, maxValue
}

// systemRowChoice 返回第 row 行当前选中的列号。
//
// 多行控件（サウンド的 8×2、確認メッセージ的 8×2）每一行是**独立的**
// ON/OFF 开关（按键音/打ち付け音/キス音…），不是"一个 8 档选项排成两行"：
// 原版把行号当作第 0..Rows-1 个开关，列号才是 ON/OFF。所以档位按
// "键名+行号"分别保存，绘制时每行各自高亮。
// systemPartState 返回控件当前选中的单元下标与总单元数。
//
// 每个 PART 的单元排布是"每行 PerRow 个、共 Total 个"，所以下标同时用于
// 绘制（选中帧）与命中（点击落在哪一格）。不同键的取值来源不同：
//   - 文本/自动速度：引擎里的 1..10 档 → 0..9；
//   - 音量：0..1 的比例 → 按条数折算；
//   - 开关：引擎里的布尔值（skipUnread/effects/…）；
//   - 其余：systemChoices 里保存的单元下标（原版的选中档位）。
func (s *Session) systemPartState(part config.SystemPart) (int, int) {
	options := part.Total
	if options <= 0 {
		options = 1
	}
	index, ok := s.systemPartValue(part, options)
	if !ok {
		return 0, options
	}
	if index < 0 {
		index = 0
	}
	if index >= options {
		index = options - 1
	}
	return index, options
}

// systemPartValue 按控件键取"当前是第几格"。
func (s *Session) systemPartValue(part config.SystemPart, options int) (int, bool) {
	key := part.Key
	switch key {
	case "S_TEXTSPEED":
		return clampIntValue(s.textSpeed-1, 9), true
	case "S_AUTOSPEED":
		return clampIntValue(s.autoSpeed-1, 9), true
	case "S_SOUND", "S_SOUND_VOLUME":
		volume := s.seVolume
		if key == "S_SOUND_VOLUME" {
			volume = s.bgmVolume
		}
		if options <= 1 {
			return 0, true
		}
		return clampIntValue(int(volume*float64(options-1)+0.5), options-1), true
	case "S_SKIP", "S_SKIP_H_STOP", "S_GRAPHIC", "S_AUTO_VOICE_CUT",
		"S_READ_TEXT_COLOR", "S_VULGAR_WORD", "S_WINDOW_BASE_DRAW",
		"S_SKIP_S_STOP", "S_SKIP_V_STOP", "S_SKIP_E_STOP":
		// ON 是第 0 格、OFF 是第 1 格：布尔为真时高亮左格。
		if s.boolSetting(key) {
			return 0, true
		}
		return 1, true
	}
	if s.systemChoices != nil {
		if value, ok := s.systemChoices[key]; ok {
			return value, true
		}
	}
	// 没有保存过档位的控件停在第一格（与原版首次进入设置页一致）。
	return 0, true
}

// boolSetting 把 SW_ONE 的键映射到引擎里的开关值。
func (s *Session) boolSetting(key string) bool {
	switch key {
	case "S_SKIP":
		return s.skipUnread
	case "S_SKIP_H_STOP":
		return s.ceaseSkip
	case "S_GRAPHIC":
		return s.effects
	case "S_AUTO_VOICE_CUT":
		return s.autoVoiceCut
	case "S_READ_TEXT_COLOR":
		return s.readColorOn
	case "S_VULGAR_WORD":
		return s.vulgarWord
	case "S_WINDOW_BASE_DRAW":
		return s.windowBaseDraw
	}
	return false
}

// intSetting 把滑杆/多态控件的键映射到（当前值, 档位数）。
//
// 选项数用配置的 Cols（本作 S_TEXTSPEED/S_AUTOSPEED/音量都是 10/10/4 档），
// 以前滑杆恒按 100 档换算，滑块位置与"点哪一格"都对不上。

// systemChoice 读取/回显"设备类选项"的选择（右键行为、窗口模式…）。
//
// 这些选项在触屏移植里没有可观察行为，但原版的选中状态必须能回显，
// 否则玩家点完看不到任何变化。存在内存里，并随设置文件落盘。
func (s *Session) systemChoice(key string, options int) int {
	if s.systemChoices == nil {
		return 0
	}
	value, ok := s.systemChoices[key]
	if !ok || value < 0 || value >= options {
		return 0
	}
	return value
}

func (s *Session) storeSystemChoice(key string, index int) {
	if s.systemChoices == nil {
		s.systemChoices = make(map[string]int)
	}
	s.systemChoices[key] = index
}

func clampIntValue(value, max int) int {
	if value < 0 {
		return 0
	}
	if value > max {
		return max
	}
	return value
}

// composeBacklog 画回想界面。
//
// 底图是 sys_backlog_base（1280x720 的深色板 + 右侧滚动条）；正文按
// _system 的 [BACKLOG] 段排版（BACKLOG_MAX 行、行距、起点）。滚动位置由
// 宿主滚轮/拖动改 s.overlayScroll。
func (s *Session) composeBacklog() {
	// 新世代叫 sys_backlog_base；旧世代（MAIMIKO）叫 sys_backlog，而且
	// 是一张 800x600 画布上的 710x590 面板。以前只认新名字，旧作的回想
	// 没有底图，直接把正文画在剧情画面上——这就是“回想页错乱”。
	base := s.cache.Get("sys_backlog_base")
	if base == nil {
		base = s.cache.Get("sys_backlog")
	}
	if base != nil {
		// 旧世代的面板是 800x600 画布里的 710x590，必须按 Offset(68,6) 贴；
		// 新世代底图是 1280x720、Offset 自然为 0。
		s.stage.DrawImage(base, base.OffsetX, base.OffsetY)
	} else {
		// 缺底图时至少铺一层深色，保证正文可读，不能把剧情画面当背景。
		s.stage.Canvas().FillBlend(0, 0, s.frameW, s.frameH, 0x10, 0x12, 0x14, 0xD8)
	}
	// 底图右下角的「VOICE / ▲ / ▼ / return」按钮图集只取需要的几格：
	// sys_backlog_button 是 302x120 的整块图，直接整张贴会把三行按钮
	// 全铺在左下角（原版只画一行，其余是悬停/按下帧）。
	// 旧世代的 sys_backlogbutton 是独立 290x96 面板，原版位置不在 header
	// 的 top 上，硬贴会跑到左上角；只在有底部条带的新图集上画。
	if img := s.cache.Get("sys_backlog_button"); img != nil {
		// 这条是"底部条带"：原版按 header 的 top（600）直接贴。用 OffsetY
		// （= screenH-bottom = 0）会把它画到屏幕顶端——回想页的
		// VOICE/▲/▼/return 全跑到左上角就是这个原因。
		top := img.Top
		if top <= 0 {
			top = img.CanvasH - img.Height
		}
		// 图集是 3 行 × 30px 的按钮（VOICE / ▲▼ / return），只画第一行。
		rowH := 30
		if img.Height >= 90 {
			rowH = img.Height / 4
		}
		s.stage.DrawRegion(img, 0, 0, img.Width, rowH, img.OffsetX, top)
	}
	layout := s.backlogLayout()
	visible := layout.maxLines
	if visible <= 0 {
		visible = 5
	}
	height := layout.lineHeight
	if height <= 0 {
		height = 30
	}
	x := layout.x
	y := layout.y
	start := s.overlayScroll
	if start < 0 {
		start = 0
	}
	if len(s.backlog)-start < visible {
		start = len(s.backlog) - visible
	}
	if start < 0 {
		start = 0
	}
	for i := 0; i < visible; i++ {
		index := start + i
		if index >= len(s.backlog) {
			break
		}
		s.drawUIRun(s.backlog[index].Text, x, y+i*height, layout.fontSize, 0xffffffff, layout.width)
	}
}

// backlogLayout 汇总 [BACKLOG] 段。
type backlogLayout struct {
	maxLines   int
	lineHeight int
	fontSize   int
	x, y       int
	width      int
}

func (s *Session) backlogLayout() backlogLayout {
	out := backlogLayout{maxLines: 5, lineHeight: 124, fontSize: 24, x: 94, y: 100, width: 1060}
	if s.system == nil {
		// 旧世代 800x600：原版没有 1280x720 的 BACKLOG 坐标，套用会把
		// 行距和宽度都撑出屏幕（回想页看起来“错乱”）。sys_backlog 面板
		// 的内容区从 (68,6) 开始，文字必须落在面板里，不能从 x=40 的
		// 面板外起排。
		out.maxLines = 6
		out.lineHeight = 78
		out.fontSize = 22
		out.x = 96
		out.y = 78
		out.width = s.frameW - 192
		return out
	}
	out.maxLines = s.system.Int("BACKLOG", "BACKLOG_MAX", 5)
	out.lineHeight = s.system.Int("BACKLOG", "BACKLOG_NEXT_Y", 124)
	out.fontSize = s.system.Int("BACKLOG", "BACKLOG_FONT_SIZE", 24)
	out.x = s.system.Int("BACKLOG", "BACKLOG_POS_X", 94)
	out.y = s.system.Int("BACKLOG", "BACKLOG_POS_Y", 100)
	return out
}

// composeConfirm 画确认框（存/读/删档、回标题、退出游戏）。
//
// 原版没有"自己画的对话框"：它直接贴 sys_message_base_01..05 这五张
// **已经把文案画在图里**的底图（ゲームを終了します。/ タイトル画面に戻ります。/
// セーブデータを上書きします。/ ロードします。/ データを削除します。），
// 再贴 sys_message_button（2 列 × 3 行的 YES/NO 图集）。
// 位置与按钮几何全部来自 _system 的 [MESSAGE]（MES_POS / MES_B_*）。
//
// 以前这里用代码画黑底 + Flutter 文字 + sys_system_button_02（那是"クイック
// セーブしました"的提示条，不是按钮），于是弹窗里出现两行被压扁的文字和
// 一张完全不相干的图——"按钮和文字错乱"就是这么来的。
func (s *Session) composeConfirm() {
	if s.confirm == nil {
		return
	}
	box := s.confirmBox()
	// 底图：按动作选原版那张已经画好文案的图。
	if img := s.cache.Get(confirmBaseImage(s.confirm.action)); img != nil {
		s.stage.DrawImage(img, box.X, box.Y)
	} else {
		// 没有素材时退回半透明黑底，至少文字可读（不改变几何）。
		s.stage.Canvas().FillBlend(box.X, box.Y, box.W, box.H, 0x10, 0x12, 0x14, 0xD8)
	}
	yes, no := s.confirmButtons()
	buttons := s.cache.Get("sys_message_button")
	if buttons != nil {
		// 图集是 2 列（YES / NO）× 3 行（常态 / 悬停 / 按下），每格
		// 108x30；本作的按钮尺寸正好是 108x30，所以按格原尺寸贴。
		cellW, cellH := 108, 30
		if buttons.Width%2 == 0 {
			cellW = buttons.Width / 2
		}
		if buttons.Height >= 3*cellH {
			cellH = buttons.Height / 3
		}
		drawCell := func(rect config.Rect, col, row int) {
			s.stage.DrawRegionScaled(buttons, col*cellW, row*cellH, cellW, cellH,
				rect.X, rect.Y, rect.W, rect.H, 255)
		}
		row := 0
		if s.overlayHover == 0 {
			row = 1
		}
		drawCell(yes, 0, row)
		row = 0
		if s.overlayHover == 1 {
			row = 1
		}
		drawCell(no, 1, row)
		return
	}
	// 没有按钮图集：退化为文字按钮（仅供缺素材的作品兜底）。
	s.drawUIRun("YES", yes.X+30, yes.Y+6, 20, 0xffffffff, yes.W)
	s.drawUIRun("NO", no.X+38, no.Y+6, 20, 0xffffffff, no.W)
}

// confirmBaseImage 按确认动作选原版底图（文案已经画在图上）。
func confirmBaseImage(action string) string {
	switch action {
	case "exit":
		return "sys_message_base_01" // ゲームを終了します。
	case "title":
		return "sys_message_base_02" // タイトル画面に戻ります。
	case "save":
		return "sys_message_base_03" // セーブデータを上書きします。
	case "load":
		return "sys_message_base_04" // ロードします。
	case "delete":
		return "sys_message_base_05" // データを削除します。
	case "percent100", "percent0":
		// 达成率确认由脚本自绘（menu100/menu000 里已经画好了整块对话框），
		// 这里只用一张通用提示图兜底，实际不会走到。
		return "sys_message_base_04"
	}
	return "sys_message_base_01"
}

// confirmBox 返回确认框底图的屏幕矩形（[MESSAGE] 的 MES_POS/MES_WIDTH）。
func (s *Session) confirmBox() config.Rect {
	layout := s.ui.Message
	box := config.Rect{
		X: layout.ConfirmX,
		Y: layout.ConfirmY,
		W: layout.ConfirmW,
		H: layout.ConfirmH,
	}
	if box.W <= 0 || box.H <= 0 {
		// 缺 [MESSAGE] 时按本作手册的 380x166 兜底。
		box = config.Rect{X: 450, Y: 267, W: 380, H: 166}
	}
	return box
}

// confirmButtons 返回 YES/NO 两个按钮的矩形。
//
// 几何来自 [MESSAGE]：MES_B_POS_X/Y 是第一个按钮在底图内的偏移、
// MES_B_NEXT_X 是第二个按钮相对第一个的横向步进（本作 134）。
func (s *Session) confirmButtons() (config.Rect, config.Rect) {
	layout := s.ui.Message
	box := s.confirmBox()
	w, h := layout.ButtonW, layout.ButtonH
	if w <= 0 || h <= 0 {
		w, h = 108, 30
	}
	nextX := layout.ButtonNextX
	if nextX <= 0 {
		nextX = w + 26
	}
	yes := config.Rect{X: box.X + layout.ButtonX, Y: box.Y + layout.ButtonY, W: w, H: h}
	no := config.Rect{X: yes.X + nextX, Y: yes.Y, W: w, H: h}
	return yes, no
}

// drawCroppedButton 从图集里裁一块贴到屏幕（存档界面的返回/自动/删档按钮）。
//
// 这四组按钮的图集源坐标来自 SAVE_RETURN_POS 等的第 3/4 字段；宽高是第 5/6
// 字段。图集里同一个按钮画了三帧（常态/悬停/按下），源坐标已经指向第一帧。
func (s *Session) drawCroppedButton(img *grd.Image, x, y, srcX, srcY, w, h int) {
	if img == nil || w <= 0 || h <= 0 {
		return
	}
	if srcX < 0 || srcY < 0 || srcX+w > img.Width || srcY+h > img.Height {
		// 源矩形越界：退回整图左上角（至少按钮还看得见）。
		srcX, srcY = 0, 0
	}
	s.stage.DrawRegion(img, srcX, srcY, w, h, x, y)
}
