package classic

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"unsafe"

	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

type layer struct {
	group, name        string
	bodyName, faceName string
	body               *format.Image
	image              *format.Image
	tried              bool
	dx, dy             int
	tone               uint32
	animation          *format.ANM
	start              time.Time
}

func (s *Session) plate(names ...string) *format.Image {
	for _, name := range names {
		b, err := s.resource(name, "vrm")
		if err != nil || len(b) < 24 || string(b[:4]) != "AP-2" {
			continue
		}
		im, err := format.DecodeGameSysPicture(b)
		if err == nil && im.OffsetX >= 0 && im.OffsetY >= 0 && im.OffsetX+im.Width <= s.info.Width && im.OffsetY+im.Height <= s.info.Height {
			return im
		}
	}
	return nil
}

func (s *Session) loadTitle() error {
	if s.arcs["parts"] != nil && s.partsTitle() {
		return nil
	}
	for _, key := range []string{"title", "teback", "title_bg", "タイトル画面", "titl_bg", "tai_bg", "title01"} {
		b, err := s.resource(key, "bg_", "vrm", "bgd")
		if err != nil {
			continue
		}
		im, err := format.DecodeGameSysPicture(b)
		if err != nil {
			return fmt.Errorf("kaguya: title %s: %w", key, err)
		}
		if im.Width > 4096 || im.Height > 4096 || im.Width < 160 || im.Height < 120 {
			return bad
		}
		s.info.Width, s.info.Height = im.Width, im.Height
		s.title = &gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
		return nil
	}
	return fmt.Errorf("kaguya: classic title image missing")
}

func (s *Session) setADVLayer(slot int, name string) {
	var group string
	switch slot {
	case 6:
		// VRAM01/02 等是供按钮和文字框取矩形的离屏图集，不属于舞台背景。
		if name == "" || strings.HasPrefix(strings.ToLower(name), "vram") {
			return
		}
		fallthrough
	case 0, 1:
		// ADV01/02 的 1 号指令切换的是背景，只有 7 号使用事件 CG。
		if name == "" && slot == 0 {
			clear(s.layers[1:5])
		}
		if name != "" {
			s.layers[1] = layer{}
		}
		group = "bg_"
		slot = 0
	case 7:
		// 切入事件图时废弃之前的三个人物通道。后续指令仍可显式放入新立绘。
		if name != "" {
			clear(s.layers[2:5])
		}
		group = "cg_"
		slot = 1
	case 2, 3, 4:
		// 中央单人和左右双人使用同一角色平面，不可叠放旧布局。
		if name != "" || s.plain {
			if slot == 2 {
				clear(s.layers[3:5])
			} else {
				s.layers[2] = layer{}
			}
		}
		group = "sp_"
	case 5:
		s.stageChanged = true
		for i := 2; i <= 4; i++ {
			s.layers[i] = layer{}
		}
		s.dirty = true
		return
	default:
		return
	}
	s.stageChanged = true
	if name != "" {
		s.stageColor = 0
	}
	if name == "" {
		group = ""
	}
	s.markCG(group, name)
	next := layer{name: name, group: group}
	if group == "sp_" {
		next.bodyName, next.faceName = s.spriteParts(name)
		if next.bodyName != "" && s.layers[slot].bodyName == next.bodyName {
			next.body = s.layers[slot].body
		}
	}
	s.layers[slot] = next
	s.dirty = true
}

// Reuse decoded planes when only the expression or caption changes.
// Fast-forward can update the table repeatedly without doing any image IO.
func (s *Session) replaceLayers(next [16]layer) {
	s.markComposite(next)
	used := make([]bool, len(s.layers))
	for i, l := range next {
		if l.name == "" {
			continue
		}
		s.markCG(l.group, l.name)
		// 先找同名同组平面整层复用（表情、动画相位与位移都保留），
		// 只有表情变化时再复用已解码的身体图，避免每句对白重新解码。
		for j, old := range s.layers {
			if old.group != l.group {
				continue
			}
			if old.name == l.name && !used[j] {
				next[i] = old
				next[i].dx, next[i].dy = l.dx, l.dy
				used[j] = true
				break
			}
			if l.bodyName != "" && l.body == nil && old.bodyName == l.bodyName && old.body != nil {
				next[i].body = old.body
			}
		}
	}
	s.stageColor = 0
	s.stageChanged = true
	s.layers = next
	s.dirty = true
}

// 合成立绘名的第 4 字节选择服装，随后两位选择表情。保留末尾的
// 光照后缀，避免用白天的身体搭配夜间表情。
func (s *Session) spriteParts(name string) (string, string) {
	if s.rpgNative != nil { return s.dungeonPortrait(name) }
	a := s.arcs["sp_"]
	if a == nil || len(name) < 6 || name[4:6] == "00" {
		return "", ""
	}
	for _, c := range name[:6] {
		if c >= 128 {
			return "", ""
		}
	}
	body, face := name[:4]+"00"+name[6:], name[:3]+"0"+name[4:]
	// ADV 的四个分层版本中，xxx001 本身就是表情，xxx000 是默认身体。
	// 例如 g01001 和 g01000 在其他版本却是两张完整立绘，不能只按文件名判断。
	if a.Has(name + ".sp_") {
		if s.book == nil {
			return "", ""
		}
		switch s.book.cg {
		case 0x46c0a0, 0x4a8790, 0x4a43b8, 0x4a9618:
			face = name
		default:
			return "", ""
		}
	}
	if a.Has(body+".sp_") && a.Has(face+".sp_") {
		return body, face
	}
	return "", ""
}

func (s *Session) paint(i int, now time.Time) {
	l := &s.layers[i]
	if l.name == "" {
		return
	}
	if !l.tried {
		l.tried = true
		name := l.name
		if l.bodyName != "" {
			name = l.faceName
			if l.body == nil {
				if b, err := s.resource(l.bodyName, l.group); err == nil {
					l.body = keyedPicture(b, l.group == "sp_")
				}
			}
		}
		b, err := s.resource(name, l.group)
		if err == nil {
			if s.rpgNative != nil && (l.group == "bg_" || l.group == "cg_") {
				// 背景的 24 位 AP 第四字节是填充，立绘则保留遮罩。
				l.image, _ = format.DecodeImage(b)
			} else if format.IsANM(b) {
				l.animation, _ = format.DecodeANM(b)
				l.start = now
			} else {
				l.image = keyedPicture(b, l.group == "sp_")
			}
		}
	}
	// 部分表情是 ANM。身体必须在动画帧下面每次重画，不能只在静态图
	// 分支合成，否则面部动画会把身体所在的整层替换掉。
	s.drawPlane(i, l, l.body)
	if l.animation != nil {
		if l.start.IsZero() {
			l.start = now
		}
		if s.stopAnimation {
			// 暂停/快进/读档后从第一帧静态图重新计时，恢复播放时不会突然跳到旧相位。
			l.start = now
			tick := int64(0)
			_ = l.animation.VisitFrames(tick, func(im *format.Image) { s.drawPlane(i, l, im) })
			return
		}
		elapsed := now.Sub(l.start)
		if elapsed < 0 {
			elapsed = 0
		}
		tick := elapsed.Nanoseconds() * 60 / int64(time.Second)
		next := l.animation.VisitFrames(tick, func(im *format.Image) { s.drawPlane(i, l, im) })
		if next > 0 {
			due := l.start.Add(time.Duration(next/60)*time.Second + time.Duration((next%60*int64(time.Second)+59)/60))
			if s.next.IsZero() || due.Before(s.next) {
				s.next = due
			}
		}
		return
	}
	s.drawPlane(i, l, l.image)
}

func (s *Session) drawPlane(i int, l *layer, im *format.Image) {
	if im == nil {
		return
	}
	x, y := im.OffsetX, im.OffsetY
	// LINK3 的坐标包括零值。尤其不能在显式位移上再补一次居中和贴底。
	if s.rpgNative != nil && l.group == "sp_" {
		// 初代的全屏 AP 和续作的裁边 AO 都以舞台为原点。
		// 双人站位要平移整个人物，身体与表情共用同一位移。
		if i == 3 { x -= s.stage.W / 4 }
		if i == 4 { x += s.stage.W / 4 }
	} else if l.group != "spd" && l.group != "bgd" && l.group != "cgd" && l.group != "vrm" && x == 0 && y == 0 && im.Width < s.stage.W {
		x = (s.stage.W - im.Width) / 2
		y = s.stage.H - im.Height
		if l.group == "sp_" && i == 3 {
			x -= s.stage.W / 4
		}
		if l.group == "sp_" && i == 4 {
			x += s.stage.W / 4
		}
	}
	src := gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}
	if l.tone != 0 {
		s.stage.BlendTone(&src, x+l.dx, y+l.dy, l.tone)
		return
	}
	s.stage.Blend(&src, x+l.dx, y+l.dy, 256)
}

func (s *Session) ComposeWritesBGRA() bool { return true }

func (s *Session) Compose(dst unsafe.Pointer, n int) (bool, error) {
	w, h := s.info.Width, s.info.Height
	if dst == nil || w < 1 || h < 1 || n < w*h*4 {
		return false, bad
	}
	// Advance 与 Run 可能跨越多个 Flutter 帧。解释器尚未走到下一个
	// 可展示状态前，保留已提交的画面及文本，不能提交一帧裸背景。
	if s.holding() {
		return false, nil
	}
	now := s.clockNow()
	if s.panel.page != s.ui.lastPanel {
		// 关闭面板后强制重合成一次，避免面板期间动画被冻结后留下旧舞台。
		if s.panel.page == "" {
			s.stageChanged = true
		}
		s.ui.lastPanel = s.panel.page
	}
	s.tickText(now)
	changed := s.transition.from != nil && s.transition.tick(now) != s.transition.last
	if !changed && !s.dirty && (s.next.IsZero() || now.Before(s.next)) {
		return false, nil
	}
	if s.frame == nil {
		s.frame = gfx.New(w, h)
	}
	if s.panel.page == "extras" {
		s.frame.Blit(s.title, 0, 0)
	} else if s.panel.page != "" {
		// 菜单会覆盖整帧，暂停剧情动画，避免翻页时反复解码缩略图。
		if !s.next.IsZero() {
			s.stageChanged = true
			s.next = time.Time{}
		}
	} else if s.step == core.StepAwaitTitle {
		s.frame.Blit(s.title, 0, 0)
	} else {
		// Keep the message plate and hit areas out of the cached scene.
		// Text-only steps, hide/show, and choice dismissal should not
		// recomposite every background, body and expression plane.
		mini := s.focusRound.active || s.clinic.active || s.camera.active || s.trainRunning()
		due := !s.next.IsZero() && !now.Before(s.next)
		if s.stage == nil || s.stageChanged || due && !mini {
			if s.stage == nil {
				s.stage = gfx.New(w, h)
			}
			s.next = time.Time{}
			if s.stageColor != 0 {
				s.stage.Clear(s.stageColor)
			} else {
				s.stage.Clear(0xff000000)
			}
			for i := range s.layers {
				s.paint(i, now)
			}
			s.stageChanged = false
		} else if due {
			// 小游戏直接画在帧上，不需要为过期的小游戏动画时间戳反复重合成。
			s.next = time.Time{}
		}
		copy(s.frame.Pix, s.stage.Pix)
		s.transition.draw(s.frame, s.stage, now)
		if s.gauge.active {
			s.drawGauge(now)
		} else if s.records != nil && s.vars[24] != 0 && s.world == nil && s.vfs.HasEntry("vrm.arc","汁ゲージ恭子.alp") {
			s.drawBottleGauge()
		}
	}
	if s.panel.page == "" && s.showLine() {
		if m := s.ui.message; m != nil {
			a := (100 - s.transparency) * 256 / 100
			s.stamp(m, m.OffsetX, m.OffsetY, a)
			if n := s.ui.name; n != nil && s.line.Speaker != "" {
				s.stamp(n, n.OffsetX, n.OffsetY, a)
			}
			if b := s.ui.bar; b != nil {
				s.stamp(b, b.OffsetX, b.OffsetY, a)
			}
		} else {
			if s.transparency == 0 {
				s.frame.FillRect(w/32, h*7/10, w-w/16, h*28/100, 0xff192235)
			} else if s.transparency < 100 {
				if s.backdrop == nil {
					s.backdrop = gfx.New(w-w/16, h*28/100)
					s.backdrop.Clear(0xff192235)
				}
				s.frame.Blend(s.backdrop, w/32, h*7/10, (100-s.transparency)*256/100)
			}
		}
	}
	if s.panel.page == "" && s.step == core.StepAwaitInput && s.showLine() && !s.textPending() && !s.auto && !s.skip && s.ui.wait != nil {
		// 等待点击图标只在整句显示完毕且不在自动/快进时出现，保持原版坐标。
		s.stamp(s.ui.wait, s.ui.wait.OffsetX, s.ui.wait.OffsetY, (100-s.transparency)*256/100)
	}
	if s.focusRound.active {
		s.drawFocus(now)
	}
	if s.camera.active && s.panel.page == "" {
		s.drawCamera(now)
	}
	if s.trainRunning() && s.panel.page == "" {
		s.drawTrain(now)
	}
	if s.clinic.active && s.panel.page == "" {
		s.drawClinic(now)
	}
	if s.railway2Active() && s.panel.page == "" {
		s.drawRailway2(now)
	}
	s.drawMenu(s.TitleMenu())
	copy(unsafe.Slice((*byte)(dst), len(s.frame.Pix)), s.frame.Pix)
	s.dirty = false
	return true, nil
}

func (s *Session) TitleMenu() []core.TitleMenuItem {
	w, h := s.info.Width, s.info.Height
	if s.panel.page == "extras" {
		return s.titleArt()
	}
	if s.panel.page != "" {
		return s.panelItems()
	}
	if s.step == core.StepAwaitTitle {
		if s.hasPlate("start") {
			return s.titleArt()
		}
		items := []core.TitleMenuItem{button("start", "はじめから", w/3, h*57/100, w/3, h/12)}
		if s.hasNativeSlots() {
			items = append(items, button("load", "つづきから", w/3, h*67/100, w/3, h/12))
		}
		return append(items, button("menu", "メニュー", w/3, h*77/100, w/3, h/12))
	}
	if s.showLine() || s.step == core.StepFinished {
		if s.parent != nil {
			return nil
		}
		var items []core.TitleMenuItem
		if s.step == core.StepAwaitInput && s.transparency < 100 {
			for _, t := range s.ui.tools {
				item := t.item
				if item.Key == "msg.qload" || item.Key == "msg.qsave" {
					// 迷宫版需同时保存队伍与地图，不能用纯对白槽覆盖原档。
					item.Enabled = s.wflSlots || s.rpgNative != nil || s.linkSave.streamNames() || (s.book != nil && s.book.cg == 0x4a43b8)
				}
				items = append(items, item)
			}
		}
		return items
	}
	if s.step != core.StepAwaitChoice || len(s.options) == 0 {
		return nil
	}
	if s.world != nil {
		return s.worldItems()
	}
	if s.town != nil {
		return s.town.items
	}
	if s.focusRound.active {
		return []core.TitleMenuItem{button("choice:0", "", 0, 0, w, h)}
	}
	if s.protagonists != nil {
		return s.protagonistItems()
	}
	if s.campus.active {
		return s.campus.items
	}
	gap := min(h/10, h/(len(s.options)+1))
	top := (h - gap*len(s.options)) / 2
	items := make([]core.TitleMenuItem, len(s.options))
	for i, c := range s.options {
		items[i] = core.TitleMenuItem{Key: fmt.Sprintf("choice:%d", i), Label: c.Name, Enabled: !c.Disabled, X: int32(w / 10), Y: int32(top + i*gap), Width: uint32(w * 4 / 5), Height: uint32(max(1, gap-4))}
	}
	if s.choiceArt() {
		s.placeChoices(items)
	}
	return items
}

// stageTextStyle 集中提供消息/姓名文字颜色与描边阴影。默认值来自伪C的
// GDI 白色文字；LINK3 的“文字に影”和显示选项由设置代理后续在此接线。
type stageTextStyle struct {
	Message, Name       uint32
	Read, Unread        uint32
	Outline             uint32
	ShadowColor         uint32
	ShadowX, ShadowY    int32
	Shadow              bool
}

func (s *Session) stageTextColors() stageTextStyle {
	st := stageTextStyle{Message: 0xffffffff, Name: 0xffffffff, Read: 0xffffffff, Unread: 0xffffffff, Outline: 0xff101421}
	if s.linkDisplayOffset() > 0 {
		// LINK3 env.ini 的 COLORREF（0x00BBGGRR）分别对应已读/未读正文色。
		st.Message = s.messageColor(false)
		st.Read = st.Message
		st.Unread = s.messageColor(true)
		st.Outline = 0
		if !s.noShadow {
			st.Shadow = true
			st.ShadowX, st.ShadowY = 1, 1
			st.ShadowColor = 0xff101421
		}
	}
	return st
}

func (s *Session) TextRuns() []core.TextRun {
	if s.panel.page == "" && s.world != nil && s.world.dungeon && s.expedition != nil {
		return s.expedition.text
	}
	if s.panel.page == "" && s.campusModalActive() {
		return nil
	}
	if s.panel.page == "" && (s.world != nil || s.protagonists != nil || s.town != nil) {
		return nil
	}
	switch s.panel.page {
	case "save", "load":
		return s.slotText()
	case "backlog":
		return s.reviewText()
	}
	if s.panel.board != nil {
		return s.boardText()
	}
	if a := s.panel.partsAlbum; a != nil {
		return s.partsAlbumText(a)
	}
	if s.panel.room != nil || s.panel.album != nil || s.panel.dvd != nil || s.panel.music != nil {
		return nil
	}
	if s.commandWindow() {
		return s.commandText()
	}
	if s.nativeDialog() {
		return s.dialogText()
	}
	w, h := s.info.Width, s.info.Height
	var runs []core.TextRun
	style := s.stageTextColors()
	addColor := func(text string, x, y, size, width int, color uint32) {
		if text == "" {
			return
		}
		// Go 已按行切好并算好居中 X，Width 只作裁剪提示不交给 Flutter 二次折行（传 0 不折行）。
		runs = append(runs, core.TextRun{X: int32(x), Y: int32(y), Size: int32(size), Text: text, Color: color, Outline: style.Outline})
	}
	add := func(text string, x, y, size, width int) {
		addColor(text, x, y, size, width, style.Message)
	}
	if s.panel.page == "gallery" && s.panel.background != nil {
		x, y, size, sign := s.ratePosition()
		label := fmt.Sprint(s.panel.percent)
		if sign {
			label += "%"
		}
		add(label, x-utf8.RuneCountInString(label)*size, y, size, 4*size)
	}
	choiceStep := s.panel.page == "" && s.step == core.StepAwaitChoice
	for i, r := range s.TitleMenu() {
		// 剧情选项在下方专用分支按选项条样式只画一次，避免通用循环叠重影。
		if choiceStep && strings.HasPrefix(r.Key, "choice:") {
			continue
		}
		if s.campus.active && i < len(s.campus.art) && s.campus.art[i] != nil {
			continue
		}
		if s.hasPlate(r.Key) {
			continue
		}
		count := max(1, utf8.RuneCountInString(r.Label))
		size := max(8, min(h/23, int(r.Width-8)/count, int(r.Height)*2/3))
		x := int(r.X) + (int(r.Width)-count*size)/2
		add(r.Label, x, int(r.Y)+int(r.Height)/2+size/3, size, int(r.Width))
	}
	// 剧情中的选项框和选项条由 drawMenu 画成位图，这里把对应文字按同一组
	// TitleMenu 矩形叠加上去。之前漏了这一段：玩家只看到一排空白选项条。
	if choiceStep {
		items := s.TitleMenu()
		// 底板平均亮度决定用深字还是亮字：浅色纸纹框配深字，深色条配白字。
		darkText := choiceSurfaceLight(s.ui.choice)
		for i, r := range items {
			if i >= len(s.options) || r.Label == "" || !strings.HasPrefix(r.Key, "choice:") {
				continue
			}
			if s.hasPlate(r.Key) || s.campus.active && i < len(s.campus.art) && s.campus.art[i] != nil {
				continue
			}
			w, h := int(r.Width), int(r.Height)
			count := max(1, utf8.RuneCountInString(r.Label))
			size := max(10, min(h*2/3, int(w-24)/count, h*2/5+6))
			maxW := (w - 20) / max(1, size)
			label := r.Label
			if utf8.RuneCountInString(label) > maxW && maxW > 1 {
				label = string([]rune(label)[:maxW-1]) + "…"
			}
			n := max(1, utf8.RuneCountInString(label))
			x := int(r.X) + (w-n*size)/2
			y := int(r.Y) + (h+size)/2 - size/6
			col, out := uint32(0xff1c2438), uint32(0xffffffff)
			if !r.Enabled {
				col, out = 0xff8a8f9a, uint32(0x00000000)
			} else if !darkText {
				col, out = 0xffffffff, 0xff151522
				if s.focus == r.Key {
					col = 0xffffe28a
				}
			} else if s.focus == r.Key {
				col = 0xffa82820
			}
			runs = append(runs, core.TextRun{
				Text: label, X: int32(x), Y: int32(y), Size: int32(size),
				Color: col, Outline: out,
			})
		}
	}
	if s.panel.page != "" || !s.showLine() {
		return runs
	}
	messageStart := len(runs)
	top, bottom := h*7/10, h*96/100
	if m := s.ui.message; m != nil {
		top = m.OffsetY
		bottom = m.OffsetY + m.Height - 4
	}
	width := w * 7 / 8
	size := max(12, h*s.font/2400)
	left, spacing := w/16, 4
	if u := &s.ui; u.textW > 0 {
		left, top, width = u.textX, u.textY, u.textW
		size = max(10, u.fontSize*s.font/100)
		spacing = 2
		if b := u.bar; b != nil {
			bottom = min(bottom, b.OffsetY)
		}
	}
	inside := s.line.Speaker != "" && s.ui.name == nil && s.ui.speakerY == 0
	rows := 0
	if inside {
		rows = 1
	}
	text := strings.TrimSpace(s.line.Text)
	msgColor := style.Message
	if s.unread {
		msgColor = style.Unread
	}
	var lines []string
	for ; size >= 10; size-- {
		// 原版按字节列宽折行，换算成像素即每列半个字号。
		maxCols := max(2, width*2/size)
		lines = lines[:0]
		for _, para := range strings.Split(text, "\n") {
			lines = append(lines, wrapMessageLines(para, maxCols)...)
		}
		if (len(lines)+rows)*(size+spacing) <= bottom-top {
			break
		}
	}
	if size < 10 {
		size = 10
	}
	remaining := s.visibleRunes
	y := top + size
	if n := s.ui.name; n != nil {
		addColor(s.line.Speaker, n.OffsetX+12, n.OffsetY+(n.Height+size)/2, size, n.Width-24, style.Name)
	} else if s.ui.speakerY > 0 {
		addColor(s.line.Speaker, s.ui.speakerX, s.ui.speakerY+size, size, width, style.Name)
	} else if inside {
		addColor(s.line.Speaker, left, y, size, width, msgColor)
		y += size + spacing
	}
	for _, line := range lines {
		if remaining > 0 {
			if n := utf8.RuneCountInString(line); n >= remaining {
				addColor(string([]rune(line)[:remaining]), left, y, size, width, msgColor)
				break
			} else {
				remaining -= n
			}
		}
		addColor(line, left, y, size, width, msgColor)
		y += size + spacing
	}
	for i := messageStart; i < len(runs); i++ {
		r := &runs[i]
		r.Outline = style.Outline
		if style.Shadow {
			r.ShadowX, r.ShadowY = style.ShadowX, style.ShadowY
			r.ShadowColor = style.ShadowColor
		}
	}
	return runs
}

// choiceSurfaceLight 采样选项条图像中心一行像素，判断它是不是浅色底。
// 只看非透明像素；无图时按原版深蓝选项条处理（白字+描边）。
func choiceSurfaceLight(im *format.Image) bool {
	if im == nil || im.Width == 0 || im.Height == 0 || len(im.Pix) < im.Width*im.Height*4 {
		return false
	}
	var sum, count int
	step := max(1, im.Width/32)
	for x := 0; x < im.Width; x += step {
		p := (im.Height/2*im.Width + x) * 4
		// BGRA
		if im.Pix[p+3] < 128 {
			continue
		}
		sum += (int(im.Pix[p]) + int(im.Pix[p+1]) + int(im.Pix[p+2])) / 3
		count++
	}
	return count > 0 && sum/count >= 150
}
