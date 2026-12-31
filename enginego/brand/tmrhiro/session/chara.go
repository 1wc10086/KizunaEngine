// 本文件是 CHARACTER VIEWER（立绘鉴赏器）：原版 [CHARAVIEW] + [CHARA01..06] + [BG]。
//
// 原版布局（_charaview，全部是 1280x720 游戏坐标）：
//
//	右侧 x=1008 一列四行，每行 156x30、行距 44：
//	  第 1 行 角色（CharaStat  y=40）    ◀ [マリア]         ▶
//	  第 2 行 服装（CharaCostume y=84）   ◀ [裸]             ▶
//	  第 3 行 表情（CharaExpression y=128）◀ [微笑]           ▶
//	  第 4 行 背景（BGStat       y=172）  ◀ [コックピット_通常] ▶
//	其下是 上下左右 + 拡大/縮小 + デフォルト + 隠す + 戻る：
//	  ▲(1008,352) ▼(1008,438) ◀(1008,395) ▶(1088,395)
//	  拡大(1008,481) 縮小(1088,481) デフォルト(1008,524) 隠す(1008,567) 戻る(1008,649)
//
// 为什么行是"当前值 + 左右箭头"而不是列表：原版每一行只显示一个当前项，
// 点 ◀/▶ 在该类的候选项之间循环。以前的实现把 6 个角色、30 个表情整列铺出来，
// 行高 30、步进 30 直接叠在一起，命中与绘制全错位（玩家看到按钮重叠）。
package session

import (
	"fmt"
	"sort"

	"kizuna/enginego/brand/tmrhiro/config"
	"kizuna/enginego/brand/tmrhiro/grd"
)

// charaView 是立绘鉴赏器的运行态。
type charaView struct {
	// 各列表的当前选择（角色/服装/姿态/アップ/表情/背景）。
	character int
	costume   int
	pose      int
	up        int
	expr      int
	bg        int
	// zoom 是相对"整身铺满屏幕高度"的倍率；offset 是玩家用上下左右挪的像素。
	zoom     float64
	offsetX  int
	offsetY  int
	hidden   bool
	dragging bool
	dragX    int
	dragY    int
	// hoverRow 是当前悬停的列表行（0..3，-1 表示没有）。原版悬停时
	// ◀/▶ 与名称框换成图集的亮色帧。
	hoverRow int
}

// charaViewActive 报告是否停在立绘鉴赏器。
func (s *Session) charaViewActive() bool {
	if s.vm == nil || !s.vm.CharaViewActive() {
		return false
	}
	// 没有 _charaview 的作品不会有这个界面；此时退回脚本界面，
	// 避免玩家停在一条没有返回按钮的黑屏上。
	return s.ui != nil && s.ui.Chara.ListW > 0
}

// charaEntry 返回当前选中角色对应的配置段。
//
// [CHARAVIEW] 的显示名在 CHARA01..06 里是 1:1 对应的（本作 6 个名字 = 6 段），
// 只有多于段数时才按比例折算（兼容把普通/催眠写成 12 个名字的其它作品）。
func (s *Session) charaEntry() (config.CharaEntry, bool) {
	view := s.ui.Chara
	if len(view.Entries) == 0 {
		return config.CharaEntry{}, false
	}
	index := s.chara.character
	if index < 0 {
		index = 0
	}
	if index >= len(view.Characters) {
		index = len(view.Characters) - 1
	}
	if index < 0 {
		index = 0
	}
	per := 1
	if len(view.Characters) > len(view.Entries) {
		per = len(view.Characters) / len(view.Entries)
	}
	entryIndex := index / per
	if entryIndex >= len(view.Entries) {
		entryIndex = len(view.Entries) - 1
	}
	return view.Entries[entryIndex], true
}

// charaCostumes 返回当前角色页的服装显示名。
func (s *Session) charaCostumes() []string {
	if entry, ok := s.charaEntry(); ok {
		return entry.Costumes
	}
	return nil
}

// charaExpressions 返回当前角色页的表情显示名。
func (s *Session) charaExpressions() []string {
	if entry, ok := s.charaEntry(); ok {
		return entry.Expressions
	}
	return nil
}

// charaPoses 返回当前角色页的姿态显示名。
func (s *Session) charaPoses() []string {
	if entry, ok := s.charaEntry(); ok {
		return entry.Poses
	}
	return nil
}

// charaUps 返回当前角色页的アップ显示名。
func (s *Session) charaUps() []string {
	if entry, ok := s.charaEntry(); ok {
		return entry.Ups
	}
	return nil
}

// charaMacro 返回当前选中组合对应的宏名。
//
// _charafilemacro 的键形如 fm_C01a_01_0_0_0_07 = 前缀 + 服装 + 表情后缀，
// 其中 CostumeList 已经是 "01_0_0_0"（含下划线），ExprList 是 "_01"。
func (s *Session) charaMacro() string {
	entry, ok := s.charaEntry()
	if !ok {
		return ""
	}
	costume := ""
	if len(entry.CostumeList) > 0 {
		c := clampIndex(s.chara.costume, len(entry.CostumeList))
		costume = entry.CostumeList[c]
	}
	suffix := ""
	if len(entry.ExprList) > 0 {
		e := clampIndex(s.chara.expr, len(entry.ExprList))
		suffix = entry.ExprList[e]
	}
	if entry.Prefix == "" || costume == "" || suffix == "" {
		return ""
	}
	pose := ""
	if len(entry.PoseList) > 0 {
		pose = entry.PoseList[clampIndex(s.chara.pose, len(entry.PoseList))]
	}
	// アップ段夹在姿态与表情之间：REVENGE/KAZOKUSAIMIN 的宏是
	// C01_00_0_0_0_01，少了 CharaUpList 就少两节，资源永远查不到。
	up := ""
	if len(entry.UpList) > 0 {
		up = entry.UpList[clampIndex(s.chara.up, len(entry.UpList))]
	}
	return entry.Prefix + costume + pose + up + suffix
}

// firstCharaImage 枚举当前角色页的 costume/pose/expression，返回第一个
// 能解码的 GRD。仅作为配置/索引异常时的兜底，正常路径仍用 charaMacro。
func (s *Session) firstCharaImage() *grd.Image {
	entry, ok := s.charaEntry()
	if !ok {
		return nil
	}
	costumes := entry.CostumeList
	if len(costumes) == 0 {
		costumes = []string{""}
	}
	poses := entry.PoseList
	if len(poses) == 0 {
		poses = []string{""}
	}
	ups := entry.UpList
	if len(ups) == 0 {
		ups = []string{""}
	}
	exprs := entry.ExprList
	if len(exprs) == 0 {
		exprs = []string{""}
	}
	for _, c := range costumes {
		for _, p := range poses {
			for _, u := range ups {
				for _, e := range exprs {
					name := entry.Prefix + c + p + u + e
					if img := s.stage.ResolveImage(name); img != nil && img.Height > 0 {
						return img
					}
				}
			}
		}
	}
	return nil
}

// 立绘鉴赏器里行的类型：点击时决定循环哪一个列表。
const (
	charaRowKindCharacter = iota
	charaRowKindBG
	charaRowKindCostume
	charaRowKindPose
	charaRowKindUp
	charaRowKindExpression
)

// charaRow 是鉴赏器里的一行。
type charaRow struct {
	kind     int
	label    string
	rect     config.Rect
	arrowL   config.Rect
	arrowR   config.Rect
	hasLeft  bool
	hasRight bool
}

// charaRows 返回当前角色页的所有行。
//
// 原版并不是固定四行：REVENGE 依次是 角色(y=40)、背景(84)、表情(128)、
// 服装(172)、姿态(216)、アップ(260)；FEMALE 只有 角色/背景/服装/姿态/表情。
// 每个 [CHARAxx] 段自己给出服装/姿态/アップ/表情的 y，不能按 44px 递推——
// 以前把行固定成"角色/服装/表情/背景"四行，行的位置和显示内容全错，
// 玩家看到的就是"明明有名字，列表却叠在一起、立绘也不换"。
func (s *Session) charaRows() []charaRow {
	view := s.ui.Chara
	x, y := view.ListX, view.ListY
	w, h := view.ListW, view.ListH
	if x <= 0 {
		x = 1008
	}
	if y <= 0 {
		y = 40
	}
	if w <= 0 {
		w = 156
	}
	if h <= 0 {
		h = 30
	}
	// 箭头与名称框等高；图集里的箭头约 38px 宽（FEMALE 为 48px 比例）。
	arrowW := 38
	if h >= 41 {
		arrowW = 48
	}

	rows := make([]charaRow, 0, 6)
	add := func(kind int, rect config.Rect, label string) {
		if rect.W <= 0 || rect.H <= 0 {
			rect = config.Rect{X: x, Y: y, W: w, H: h}
		}
		rows = append(rows, charaRow{
			kind:     kind,
			label:    label,
			rect:     rect,
			arrowL:   config.Rect{X: rect.X - arrowW, Y: rect.Y, W: arrowW, H: rect.H},
			arrowR:   config.Rect{X: rect.X + rect.W, Y: rect.Y, W: arrowW, H: rect.H},
			hasLeft:  true,
			hasRight: true,
		})
	}

	entry, hasEntry := s.charaEntry()
	// 角色行
	label := ""
	if len(view.Characters) > 0 {
		label = view.Characters[clampIndex(s.chara.character, len(view.Characters))]
	}
	add(charaRowKindCharacter, view.CharacterRow, label)
	// 背景行（[BG] 段的第二行）
	bgLabel := ""
	if len(view.BGList) > 0 {
		bgLabel = view.BGList[clampIndex(s.chara.bg, len(view.BGList))].Label
	}
	add(charaRowKindBG, view.BGRow, bgLabel)
	if hasEntry {
		if len(entry.Costumes) > 0 {
			add(charaRowKindCostume, entry.CostumeRow, entry.Costumes[clampIndex(s.chara.costume, len(entry.Costumes))])
		}
		if len(entry.Poses) > 0 {
			add(charaRowKindPose, entry.PoseRow, entry.Poses[clampIndex(s.chara.pose, len(entry.Poses))])
		}
		if len(entry.Ups) > 0 && len(entry.UpList) > 0 {
			add(charaRowKindUp, entry.UpRow, entry.Ups[clampIndex(s.chara.up, len(entry.Ups))])
		}
		if len(entry.Expressions) > 0 {
			add(charaRowKindExpression, entry.ExprRow, entry.Expressions[clampIndex(s.chara.expr, len(entry.Expressions))])
		}
	}
	// 按原版配置的 y 排序；若某行没有坐标（旧作品），保留加入顺序。
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].rect.Y < rows[j].rect.Y })
	return rows
}

func clampIndex(value, count int) int {
	if count <= 0 {
		return 0
	}
	if value < 0 {
		return 0
	}
	if value >= count {
		return count - 1
	}
	return value
}

// charaRowAt 返回命中的行下标（0..3），-1 表示没命中。
//
// 命中范围是"◀ + 格子 + ▶"整段：原版点箭头与点格子是同一条切换逻辑，
// 点格子本体等于"下一项"，与箭头等价。
func (s *Session) charaRowAt(x, y int) int {
	for i, row := range s.charaRows() {
		zh := row.rect.H
		rect := config.Rect{X: row.arrowL.X, Y: row.rect.Y, W: row.arrowR.X + row.arrowR.W - row.arrowL.X, H: zh}
		if x >= rect.X && x < rect.X+rect.W && y >= rect.Y && y < rect.Y+zh {
			return i
		}
	}
	return -1
}

// composeCharaView 画立绘鉴赏器。
//
// 层序：背景（[BG] 选中的整屏图）→ 立绘 → 右侧四行 + 操作按钮。
func (s *Session) composeCharaView() {
	view := s.ui.Chara
	// 背景是整屏 GRD；[BG] 为空时原版就是黑底。
	// 注意这里不能只清画布：stage.Compose 每一帧都会按 background/cg/chars
	// 重画整帧，清完立刻被下一帧的舞台内容覆盖。所以把舞台的层数据也一起
	// 清掉，改由 composeCharaView 自己贴背景与立绘。
	s.stage.SetBackground("")
	s.stage.ClearChars()
	s.stage.Clear(0, 0, 0, 0xFF)
	s.stage.SetCG("")
	if len(view.BGList) > 0 {
		if img := s.cache.Get(view.BGList[clampIndex(s.chara.bg, len(view.BGList))].Name); img != nil {
			s.stage.DrawImage(img, img.OffsetX, img.OffsetY)
		}
	}
	if !s.chara.hidden {
		img := s.stage.ResolveImage(s.charaMacro())
		if img == nil {
			// 兜底：某些角色页的 Pose/Expression 列表没有对齐，或当前选择
			// 了空格；枚举配置里第一个真实存在的宏，避免整块立绘消失。
			img = s.firstCharaImage()
		}
		if img != nil && img.Height > 0 {
			// 查看器默认把整张立绘（内容矩形）缩到画面高度，玩家先看到
			// 完整人物，再用拡大/縮小调。按虚拟画布高度缩放会只剩 58%，
			// 看起来就是“查看器里的立绘很小”。
			frame := float64(s.frameH) / float64(img.Height)
			zoom := s.chara.zoom
			if zoom <= 0 {
				zoom = 1
			}
			w := int(float64(img.Width) * frame * zoom)
			h := int(float64(img.Height) * frame * zoom)
			x := (s.frameW-w)/2 + s.chara.offsetX
			y := (s.frameH-h)/2 + s.chara.offsetY
			s.stage.DrawImageScaled(img, x, y, w, h, 255)
		}
	}
	s.drawCharaRows()
	s.drawCharaButtons()
}

// drawCharaRows 画四行：◀ [名称] ▶。
//
// 名称区用图集第 0 格（156x30 的深色描边框）当底，箭头用 (157,0) / (197,0) 的裁片。
//
// 注意不能把名称框"按行宽拉伸"：图集里的框只有 156x30，行宽也是 156，
// 直接贴即可；拉伸会在半像素处把 1px 边框抹成 2px 灰边，看起来像按钮粘连。
// 名称里的长文本（コックピット_通常 这类 9 个全角字）会超出 156px，
// 原版是压缩字号贴进去，这里同样按可用宽度缩一档。
func (s *Session) drawCharaRows() {
	img := s.cache.Get("sys_charaview_button")
	if img == nil {
		return
	}
	view := s.ui.Chara
	arrowSrcL := view.RowArrowLsrc
	arrowSrcR := view.RowArrowRsrc
	if arrowSrcL.W <= 0 {
		if view.ListH >= 41 || view.ListW >= 190 {
			// FEMALE 的图集是 196x41 的大格子，箭头在右侧两个 48x41 素材里。
			arrowSrcL = config.Rect{X: img.Width - 96, Y: 0, W: 48, H: view.ListH}
			arrowSrcR = config.Rect{X: img.Width - 48, Y: 0, W: 48, H: view.ListH}
		} else {
			arrowSrcL = config.Rect{X: 157, Y: 0, W: 38, H: view.ListH}
			arrowSrcR = config.Rect{X: 197, Y: 0, W: 38, H: view.ListH}
		}
	}
	// 图集高度不够时，行高按图集实际裁剪，避免 BlitRegion 因越界整块不画。
	if view.ListH > 0 && arrowSrcL.H > img.Height {
		arrowSrcL.H = img.Height
		arrowSrcR.H = img.Height
	}
	fieldSrc := config.Rect{X: 0, Y: 0, W: img.Width, H: 0}
	fieldSrc.W = view.ListW
	fieldSrc.H = view.ListH
	if img.Width >= 156 && fieldSrc.W <= 0 {
		fieldSrc = config.Rect{X: 0, Y: 0, W: 156, H: 30}
	}
	for rowIndex, row := range s.charaRows() {
		// 名称框：图集第 0 格原尺寸贴（行宽与格宽同为 156）。
		if fieldSrc.W > 0 && fieldSrc.H > 0 {
			s.stage.DrawRegion(img, fieldSrc.X, fieldSrc.Y, fieldSrc.W, fieldSrc.H,
				row.rect.X, row.rect.Y)
		}
		// 悬停的那一行把箭头换成图集第 1 行（亮色），与原版“◀ [名称] ▶”
		// 的悬停反馈一致；其它行用第 0 行（深色）。
		arrowRow := 0
		if rowIndex == s.chara.hoverRow {
			arrowRow = 1
		}
		if arrowRow*view.ListH+view.ListH > img.Height {
			arrowRow = 0
		}
		arrowL := arrowSrcL
		arrowR := arrowSrcR
		arrowL.Y = arrowRow * view.ListH
		arrowR.Y = arrowRow * view.ListH
		s.stage.DrawRegion(img, arrowL.X, arrowL.Y, arrowL.W, arrowL.H, row.arrowL.X, row.arrowL.Y)
		s.stage.DrawRegion(img, arrowR.X, arrowR.Y, arrowR.W, arrowR.H, row.arrowR.X, row.arrowR.Y)
		if row.label == "" {
			continue
		}
		// 名称：先按配置字号贴，放不下就按可用宽度缩字号（原版同样会缩）。
		size := view.FontSize
		if size <= 0 {
			size = 14
		}
		avail := row.rect.W - 12
		for size > 8 && runeAdvance(row.label, size) > avail {
			size--
		}
		textW := runeAdvance(row.label, size)
		tx := row.rect.X + (row.rect.W-textW)/2
		if tx < row.rect.X+6 {
			tx = row.rect.X + 6
		}
		s.drawUIRun(row.label, tx, row.rect.Y+(row.rect.H-size)/2, size, 0xffffffff, avail)
	}
}

// runeAdvance 估算一行文字的像素宽度（全角按字号、半角按字号一半），
// 只用于把名称在 156px 的框里居中。
func runeAdvance(text string, size int) int {
	width := 0
	for _, r := range text {
		if r < 0x80 || (r >= 0xFF61 && r <= 0xFF9F) {
			width += size / 2
			continue
		}
		width += size
	}
	return width
}

// drawCharaButtons 画操作按钮（图集 sys_charaview_button 的裁片）。
//
// 每个按钮的屏幕矩形与图集源矩形都来自 [CHARAVIEW] 的 B_* 行；
// 一行的第二个按钮是相对第一个的偏移（见 config.parseCharaView）。
func (s *Session) drawCharaButtons() {
	img := s.cache.Get("sys_charaview_button")
	if img == nil {
		return
	}
	draw := func(rect, src config.Rect) {
		if rect.Empty() || src.W <= 0 || src.H <= 0 {
			return
		}
		s.stage.DrawRegion(img, src.X, src.Y, src.W, src.H, rect.X, rect.Y)
	}
	view := s.ui.Chara
	// 上下左右：▲ 在上、▼ 在下、◀ 在左、▶ 在右。
	draw(view.MoveY, view.MoveYSrc)
	draw(view.MoveY2, view.MoveY2Src)
	draw(view.MoveX, view.MoveXSrc)
	draw(view.MoveX2, view.MoveX2Src)
	// 拡大 / 縮小（拡大在左、縮小在右）。
	draw(view.Scale2, view.Scale2Src)
	draw(view.Scale, view.ScaleSrc)
	draw(view.Init, view.InitSrc)
	draw(view.Hide, view.HideSrc)
	draw(view.End, view.EndSrc)
}

// pointerCharaView 处理立绘鉴赏器的点击。
//
// 返回值 handled=true 表示这次点击属于本界面，调用方不能再推进剧情。
func (s *Session) pointerCharaView(op uint32, x, y int) (bool, error) {
	view := s.ui.Chara
	if view.ListW <= 0 && view.End.Empty() {
		return false, nil
	}
	// 拖动立绘：触屏上没有"按住立绘"的概念，这里按 pan 的坐标增量平移。
	if op == 6 {
		if s.chara.dragging {
			s.chara.offsetX += x - s.chara.dragX
			s.chara.offsetY += y - s.chara.dragY
		}
		s.chara.dragging = true
		s.chara.dragX, s.chara.dragY = x, y
		s.dirty = true
		return true, nil
	}
	s.chara.dragging = false
	if op == 0 {
		// 悬停只更新高亮行，不改变选择（原版点 ◀/▶ 才换项）。
		s.chara.hoverRow = s.charaRowAt(x, y)
		s.dirty = true
		return true, nil
	}
	if op != 1 && op != 3 {
		// 移动/悬停不改变状态，但属于本界面（不能落到剧情推进）。
		return false, nil
	}
	// 列表行：点左箭头向左循环，点格子本体/右箭头向右循环。
	if index := s.charaRowAt(x, y); index >= 0 {
		rows := s.charaRows()
		row := rows[index]
		delta := 1
		if x < row.rect.X {
			delta = -1
		}
		s.stepCharaRow(row.kind, delta)
		s.dirty = true
		return true, nil
	}
	switch {
	case view.Scale2.Contains(x, y):
		// 拡大（左侧那个）。
		s.chara.zoom *= 1.15
		if s.chara.zoom > 4 {
			s.chara.zoom = 4
		}
	case view.Scale.Contains(x, y):
		// 縮小。
		s.chara.zoom /= 1.15
		if s.chara.zoom < 0.25 {
			s.chara.zoom = 0.25
		}
	case view.Init.Contains(x, y):
		s.chara.zoom = 1
		s.chara.offsetX = 0
		s.chara.offsetY = 0
	case view.Hide.Contains(x, y):
		s.chara.hidden = !s.chara.hidden
	case view.MoveY.Contains(x, y):
		s.chara.offsetY -= 40
	case view.MoveY2.Contains(x, y):
		s.chara.offsetY += 40
	case view.MoveX.Contains(x, y):
		s.chara.offsetX -= 40
	case view.MoveX2.Contains(x, y):
		s.chara.offsetX += 40
	case view.End.Contains(x, y):
		// 戻る：view 脚本里 0xe3 之后那条 0x10 的目标就是 MENU。
		s.vm.LeaveCharaView()
		step := s.vm.SelectLabel("MENU")
		s.absorb()
		s.step = s.mapStep(step)
		s.atTitle = false
		return true, nil
	default:
		return false, nil
	}
	s.dirty = true
	return true, nil
}

// stepCharaRow 按行类型循环移动选择项。
func (s *Session) stepCharaRow(kind, delta int) {
	switch kind {
	case charaRowKindCharacter:
		s.chara.character = cycleIndex(s.chara.character, len(s.ui.Chara.Characters), delta)
		// 换角色时服装/姿态/アップ/表情表整段换掉，下标必须回到 0：
		// 上一角色的第 3 套衣服在新角色页里可能不存在，宏名会拼出空串。
		s.chara.costume = 0
		s.chara.pose = 0
		s.chara.up = 0
		s.chara.expr = 0
	case charaRowKindCostume:
		s.chara.costume = cycleIndex(s.chara.costume, len(s.charaCostumes()), delta)
	case charaRowKindPose:
		s.chara.pose = cycleIndex(s.chara.pose, len(s.charaPoses()), delta)
	case charaRowKindUp:
		s.chara.up = cycleIndex(s.chara.up, len(s.charaUps()), delta)
	case charaRowKindExpression:
		s.chara.expr = cycleIndex(s.chara.expr, len(s.charaExpressions()), delta)
	case charaRowKindBG:
		s.chara.bg = cycleIndex(s.chara.bg, len(s.ui.Chara.BGList), delta)
	}
}

func cycleIndex(value, count, delta int) int {
	if count <= 0 {
		return 0
	}
	value += delta
	for value < 0 {
		value += count
	}
	return value % count
}

// DebugCharaState 是诊断用：立绘鉴赏器的选中项（日志/单测用）。
func (s *Session) DebugCharaState() string {
	return fmt.Sprintf("char=%d costume=%d pose=%d up=%d expr=%d bg=%d zoom=%.2f off=(%d,%d) hidden=%v",
		s.chara.character, s.chara.costume, s.chara.pose, s.chara.up, s.chara.expr, s.chara.bg,
		s.chara.zoom, s.chara.offsetX, s.chara.offsetY, s.chara.hidden)
}
