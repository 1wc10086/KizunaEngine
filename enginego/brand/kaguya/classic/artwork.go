package classic

import (
	"fmt"
	"kizuna/enginego/brand/kaguya/format"
	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
	"strings"
)

// ADV01 的 TransparentBlt 只在前景位图上使用 COLORREF 0x00ff00。
// AP 自带逐像素遮罩，即使 RGB 恰好为绿色也必须保留原来的 alpha。
func keyedPicture(b []byte, key bool) *format.Image {
	im, err := format.DecodeGameSysPicture(b)
	if err != nil {
		return nil
	}
	if key && len(b) >= 30 && string(b[:2]) == "BM" && le.Uint16(b[28:]) == 24 {
		for p := im.Pix; len(p) >= 4; p = p[4:] {
			if p[0] == 0 && p[1] == 255 && p[2] == 0 {
				p[1], p[3] = 0, 0
			}
		}
	}
	return im
}

// 旧版 VRAM 是整页图集，脚本保存的是源 RECT 及独立的目标点。
// 只在初始化时复制需要的矩形，避免把多张 1440 行图集常驻到游戏结束。
func cut(im *format.Image, l, t, w, h, x, y int) *format.Image {
	if im == nil || l < 0 || t < 0 || w <= 0 || h <= 0 || w > im.Width-l || h > im.Height-t {
		return nil
	}
	dst := &format.Image{Width: w, Height: h, OffsetX: x, OffsetY: y, Pix: make([]byte, w*h*4)}
	for j := 0; j < h; j++ {
		off := ((t+j)*im.Width + l) * 4
		copy(dst.Pix[j*w*4:], im.Pix[off:off+w*4])
	}
	return dst
}
func (s *Session) art(name string) *format.Image {
	if name == "" {
		return nil
	}
	b, err := s.resource(name, "vrm", "bg_", "bgd")
	if err != nil {
		return nil
	}
	return keyedPicture(b, s.plain && strings.HasPrefix(name, "vram"))
}
func placed(im *format.Image, x, y int) *format.Image {
	if im != nil {
		im.OffsetX, im.OffsetY = x, y
	}
	return im
}
func (s *Session) stamp(im *format.Image, x, y, a int) {
	if im != nil {
		s.frame.Blend(&gfx.Surface{W: im.Width, H: im.Height, Pix: im.Pix}, x, y, a)
	}
}

type plates struct {
	commands                                         map[string]string
	tools                                            []messageTool
	locked                                           *format.Image
	dialogs                                          []dialogPage
	message, name, bar, choice, highlight, choiceBox *format.Image
	wait                                             *format.Image
	buttons, over, pressed                           map[string]*format.Image
	main, extra                                      []core.TitleMenuItem
	gallery, load, save, replay, music               string
	textX, textY, textW, fontSize                    int
	speakerX, speakerY                               int
	lastPanel                                        string
}

func (s *Session) addTitle(key string, normal, over, pressed *format.Image) {
	if normal == nil || normal.OffsetX < 0 || normal.OffsetY < 0 || normal.OffsetX+normal.Width > s.info.Width || normal.OffsetY+normal.Height > s.info.Height {
		return
	}
	u := &s.ui
	list := &u.main
	if strings.HasPrefix(key, "extra.") {
		list = &u.extra
	}
	u.buttons[key], u.over[key], u.pressed[key] = normal, over, pressed
	*list = append(*list, button(key, "", normal.OffsetX, normal.OffsetY, normal.Width, normal.Height))
}

func (s *Session) loadArtwork() {
	u := &s.ui
	u.buttons = make(map[string]*format.Image)
	u.over = make(map[string]*format.Image)
	u.pressed = make(map[string]*format.Image)
	if s.earlyWFLArtwork() {
		return
	}
	if s.arcs["parts"] != nil {
		s.partsUI()
		return
	}
	if s.vfs != nil {
		s.linkArtwork()
		s.linkTools()
		return
	}
	if a := s.arcs["vrm"]; a != nil && a.Has("tit_1off.vrm") {
		for j, key := range []string{"start", "load", "extras", "exit", "extra.gallery", "extra.music"} {
			y := 45 + 43*[]int{0, 1, 2, 3, 1, 2}[j]
			stem := fmt.Sprintf("tit_%d", j+1)
			s.addTitle(key, placed(s.art(stem+"off"), 12, y), s.art(stem+"on"), nil)
		}
		u.gallery, u.music = "alb_bg", "sound_bg"
		u.load, u.save = "load_bg", "load_bg"
		u.message = placed(s.art("m_waku"), 98, 359)
		u.choice, u.highlight = s.art("menu_off"), s.art("menu_on")
		u.wait = s.art("wait")
		u.textX, u.textY, u.textW, u.fontSize = 110, 371, 476, 16
		return
	}
	if s.plain {
		a := s.art("vram03")
		for j, key := range []string{"start", "load", "gallery", "exit"} {
			s.addTitle(key, cut(a, 0, j*82, 299, 41, 170, 246+j*50), cut(a, 0, j*82+41, 299, 41, 0, 0), nil)
		}
		// sub_404550 初始化对话框，sub_409bf0 以 18 像素行距从 (64,365) 输出。
		bg := gfx.New(532, 104)
		bg.Clear(0xfff59657)
		bg.FillRect(1, 1, 530, 102, 0xffffffff)
		bg.FillRect(2, 2, 528, 100, 0xfff59657)
		bg.FillRect(3, 3, 526, 98, 0x80002d6e)
		u.message = &format.Image{Width: 532, Height: 104, OffsetX: 54, OffsetY: 358, Pix: bg.Pix}
		// sub_4094e0 每行最多 60 列（约 30 个全角字），半列宽即 8 像素。
		u.textX, u.textY, u.textW, u.fontSize = 64, 365, 480, 16
		u.locked = cut(s.art("vram02"), 140, 0, 120, 90, 0, 0)
		u.gallery, u.save, u.load = "cgmoback", "savebg", "savebg"
		return
	}
	if a := s.arcs["bg_"]; a != nil && a.Has("vram1.bg_") {
		im := s.art("vram1")
		for j, key := range []string{"start", "load", "gallery", "exit"} {
			s.addTitle(key, cut(im, 0, 640+j*40, 300, 40, 270, 50+j*35), cut(im, 0, 480+j*40, 300, 40, 0, 0), nil)
		}
		u.message = cut(im, 0, 0, 608, 132, 16, 348)
		// ADV02 的两枚按钮在 vram1 消息底板下方，原 RECT 是 44×16。
		s.addTool("skip", cut(im, 0, 132, 44, 16, 0, 0), cut(im, 44, 132, 44, 16, 0, 0), nil, 575, 391)
		s.addTool("back", cut(im, 88, 132, 44, 16, 0, 0), cut(im, 132, 132, 44, 16, 0, 0), nil, 575, 411)
		u.textX, u.textY, u.textW, u.fontSize = 30, 358, 514, 16
		u.locked = s.art("midoku")
		u.gallery, u.load, u.save = "album1", "load", "load"
		if s.art("save") != nil {
			u.save = "save"
		}
		return
	}
	if s.book == nil {
		return
	}
	var a, b *format.Image
	// 图集版本跟随已验证的 PE 目录，避免按用户重命名后的文件夹推断。
	u.gallery, u.replay, u.load, u.save, u.music = "cgbg", "eventbg", "loadbg", "savebg", "soundbg"
	tx, ty, tw, th, dy := 0, 0, 0, 0, 0
	keys := []string{"start", "load", "gallery", "replay", "music", "exit"}
	switch s.book.cg {
	case 0x42da48:
		a, b = s.art("vram01"), s.art("vram04")
		tx, ty, tw, th, dy = 313, 173, 170, 29, 29
		keys = []string{"start", "load", "gallery", "replay", "music", "bonus", "exit"}
		u.gallery, u.replay, u.load, u.save, u.music = "cg", "event", "load", "save", "music"
		u.message = cut(b, 0, 205, 622, 140, 9, 340)
		u.choice = cut(b, 156, 345, 420, 30, 0, 0)
		u.highlight = cut(b, 156, 375, 420, 30, 0, 0)
		u.textX, u.textY, u.textW, u.fontSize = 26, 354, 522, 16
	case 0x46c0a0:
		a, b = s.art("vram01"), s.art("vram02")
		tx, ty, tw, th, dy = 51, 246, 224, 33, 33
		u.gallery, u.replay, u.load, u.save, u.music = "cg", "scene", "load1", "save1", "music"
		u.message = cut(b, 0, 106, 575, 127, 32, 353)
		u.choice = cut(b, 0, 289, 575, 34, 0, 0)
		u.highlight = cut(b, 0, 323, 575, 34, 0, 0)
		u.textX, u.textY, u.textW, u.fontSize = 50, 397, 536, 16
	case 0x49c158, 0x4a8790, 0x49aa80:
		a, b = s.art("vram01"), s.art("vram02")
		tx, ty, tw, th, dy = 393, 249, 200, 24, 24
		keys = []string{"start", "load", "gallery", "replay", "event", "music", "exit"}
		y := 0
		if s.book.cg == 0x49c158 {
			u.locked = cut(b, 400, 67, 80, 60, 0, 0)
			a, b = b, a
			tx, ty, th, dy = 400, 120, 30, 36
			keys = []string{"start", "load", "gallery", "replay", "event", "music", "bonus", "exit"}
		} else if s.book.cg == 0x49aa80 {
			u.gallery, u.load, u.save = "bgcg", "bgload", "bgsave"
			u.replay, u.music = "bghscene", "bgsound"
			tx, ty, tw, th, dy = 470, 179, 162, 25, 29
			y = 90
			keys = []string{"start", "load", "gallery", "replay", "music", "bonus", "route.gun", "route.hiro", "exit"}
		}
		u.message = cut(b, 0, y, 640, 113, 0, 367)
		u.choice = cut(b, 0, 289, 586, 36, 0, 0)
		u.highlight = cut(b, 0, 325, 586, 36, 0, 0)
		u.textX, u.textY, u.textW, u.fontSize = 36, 378, 552, 16
	case 0x4a43b8:
		a, b = s.art("vram01"), s.art("vram02")
		u.gallery, u.replay = "bgcgsil", "bghscenesil"
		if s.art(u.replay) == nil {
			u.replay = "eventbg"
		}
		tw, th = 250, 60
		keys = []string{"start", "load", "gallery", "replay", "music", "bonus", "exit"}
		u.message = cut(b, 0, 0, 800, 120, 0, 480)
		u.choice = cut(b, 0, 301, 520, 36, 0, 0)
		u.highlight = cut(b, 0, 265, 520, 36, 0, 0)
		u.textX, u.textY, u.textW, u.fontSize = 133, 518, 548, 18
	case 0x4a9618:
		a, b = s.art("vram01"), s.art("vram02")
		tx, ty, tw, th, dy = 30, 282, 182, 25, 28
		u.message = cut(b, 0, 0, 640, 120, 0, 360)
		u.choice = cut(b, 0, 173, 520, 40, 0, 0)
		u.highlight = cut(b, 0, 213, 520, 40, 0, 0)
		u.textX, u.textY, u.textW, u.fontSize = 40, 369, 560, 16
	case adv03Table:
		// ADV03 的图库底图是 bg_.arc 的 alb_bg（没有默认的 cgbg）。若 u.gallery 保持 cgbg，
		// openPanel 会让 p.background=nil，makeBoard 守卫直接拒绝创建 board，百分比也随之消失。
		// 标题按钮已由 ADV03 分支之外的早期流程建立，这里只修正图库资源名后直接返回。
		u.gallery = "alb_bg"
		return
	default:
		return
	}
	s.advTools(b)
	for j, key := range keys {
		y, row := ty+j*dy, j
		if s.book.cg == 0x49aa80 && (key == "route.gun" || key == "route.hiro") {
			u.buttons[key+".lock"] = cut(a, 0, 225, 162, 25, tx, y)
		}
		if s.book.cg == 0x4a43b8 {
			// 两套标题表只替换第六项。vram01 第 3 列只有 y=0 一行是原版锁定「???」精灵，
			// 其余行是 24bpp 解码被强制不透明的空白填充区（裁过去会画出黑块），且没有高亮帧。
			tx = [...]int{133, 416, 17, 267, 517, 133, 416}[j]
			y = [...]int{370, 370, 430, 430, 430, 490, 490}[j]
			if key == "bonus" {
				u.buttons["bonus.lock"] = cut(a, 2*tw, 0, tw, th, tx, y)
			}
		}
		if s.book.cg == 0x42da48 && key == "exit" {
			y = 356
		}
		s.addTitle(key, cut(a, 0, row*th, tw, th, tx, y), cut(a, tw, row*th, tw, th, 0, 0), nil)
	}
}

func (s *Session) linkArtwork() {
	u := &s.ui
	u.message = s.plate("メッセージ枠", "メッセージ枠0", "メッセ枠01", "枠メッセ", "文字枠")
	u.name = s.plate("枠名前", "名前枠")
	u.bar = s.plate("ボタンバー")
	u.choiceBox = s.plate("選択肢", "選択枠")
	u.music, u.load, u.save = "音楽bg", "ロード画面", "セーブ画面"
	if s.vfs.HasEntry("vrm.arc", "tai_b1.alp") {
		for j, key := range []string{"start", "load", "extras", "exit", "extra.music", "extra.gallery", "extra.replay", "extra.clinic"} {
			stem := fmt.Sprintf("tai_b%d", j+1)
			s.addTitle(key, placed(s.art(stem), 446, 260+48*(j%4)), s.art(stem+"on"), nil)
		}
		u.message = placed(s.art("waku00"), 12, 380)
		u.name = placed(s.art("waku01"), 12, 349)
		u.choice, u.highlight = s.art("sen00"), s.art("sen01")
		u.gallery, u.music, u.load, u.save = "cgk_bg11", "mus_bg", "load画面", "save画面"
	} else if s.vfs.HasEntry("vrm.arc", "titl1on.bmp") {
		// 此版初始按钮已经画进背景，只有焦点图独立成文件。
		for i, key := range []string{"start", "load", "gallery", "music", "exit"} {
			x, y := []int{415, 415, 343, 486, 415}[i], []int{235, 277, 319, 319, 360}[i]
			im := cut(&format.Image{Width: s.title.W, Height: s.title.H, Pix: s.title.Pix}, x, y, 147, 42, x, y)
			var over *format.Image
			if i < 2 || i == 4 {
				over = s.art(fmt.Sprintf("titl%don", min(3, i+1)))
			}
			s.addTitle(key, im, over, nil)
		}
		u.message = placed(s.art("waku"), 27, 380)
		u.choice, u.highlight = s.art("sen"), s.art("senon")
		u.gallery, u.music, u.load, u.save = "cg_bg1", "mus_bg", "load画面", "save画面"
	} else {
		for j, key := range []string{"start", "load", "extras", "exit", "extra.gallery", "extra.replay", "extra.music", "extra.back"} {
			prefix := "タ画"
			if s.vfs.HasEntry("vrm.arc", "タ画面はじめ.alp") {
				prefix = "タ画面"
			}
			stem := prefix + []string{"はじめ", "つづき", "オプシ", "終わる", "ｃｇ鑑", "シーン", "音楽鑑", "戻る"}[j]
			s.addTitle(key, s.plate(stem), s.plate(stem+"on1"), s.plate(stem+"on2"))
		}
		switch {
		case s.art("選択バー1") != nil:
			u.choice = s.art("選択バー1")
			u.highlight = s.art("選択バー2")
		case s.art("選択バーカ") != nil:
			u.choice = s.art("選択バーカ")
			u.highlight = s.art("選択バーク")
		case s.art("選択バー重") != nil:
			u.choice = s.art("選択バー重")
			u.highlight = s.art("選択バークリック")
		}
		if u.highlight == nil {
			u.highlight = s.art("選択バー1")
		}
		if u.highlight == nil {
			u.highlight = u.choice
		}
		if u.choice == nil && u.highlight != nil {
			u.choice = s.art("選択バー2")
		}
		if s.vfs.HasEntry("bgd.arc", "ｃｇm玲子1.bmp") {
			u.gallery, u.music, u.replay = "ｃｇm玲子1", "音楽室ベース", "再生玲子"
		}
		for _, k := range []string{"cgモード理央1", "cgモード涼子1", "鑑賞bg茜1"} {
			if s.vfs.HasEntry("vrm.arc", k+".bmp") || s.vfs.HasEntry("vrm.arc", k+".alp") {
				u.gallery = k
				break
			}
		}
	}
	if s.vfs.HasEntry("vrm.arc", "load画面.alp") {
		u.load, u.save = "load画面", "save画面"
	}
	if u.music != "" && s.art(u.music) == nil {
		for _, k := range []string{"mus_bg", "音楽bg"} {
			if k != u.music && s.art(k) != nil {
				u.music = k
				break
			}
		}
	}
	if u.load != "" && s.art(u.load) == nil && s.art(u.save) == nil {
		// 没有存读档位图的版本退回自绘底框。
		u.load, u.save = "", ""
	}
	if m := u.message; m != nil {
		u.textX, u.textY, u.textW, u.fontSize = m.OffsetX+20, m.OffsetY+8, m.Width-40, s.info.Height/30
	}
}
func (s *Session) titleArt() []core.TitleMenuItem {
	// 这些切片在加载图集时确定。标题与附加页只暴露盘片上的实际按钮。
	if s.panel.page == "extras" {
		return s.ui.extra
	}
	if c := s.book; c != nil && (c.cg == 0x42da48 || c.cg == 0x4a43b8) {
		for i := range s.ui.main {
			if s.ui.main[i].Key == "bonus" {
				s.ui.main[i].Enabled = c.bonusEnabled()
			}
		}
	}
	if c := s.book; c != nil && c.cg == 0x49aa80 {
		for i, v := range s.ui.main {
			switch v.Key {
			case "route.gun":
				s.ui.main[i].Enabled = c.gunRoute
			case "route.hiro":
				s.ui.main[i].Enabled = c.hiroRoute
			}
		}
	}
	return s.ui.main
}
func (s *Session) buttonArt(key string) *format.Image {
	if !s.hasPlate(key) {
		return nil
	}
	u := &s.ui
	if c := s.book; c != nil && (key == "route.gun" && !c.gunRoute || key == "route.hiro" && !c.hiroRoute) {
		return u.buttons[key+".lock"]
	}
	if key == "bonus" && s.book != nil && !s.book.bonusEnabled() {
		if locked := u.buttons["bonus.lock"]; locked != nil {
			return locked
		}
		return u.buttons[key]
	}
	if s.focus == key {
		if v := u.pressed[key]; s.down && v != nil {
			return v
		}
		if v := u.over[key]; v != nil {
			return v
		}
	}
	return u.buttons[key]
}
func (s *Session) choiceArt() bool {
	return s.panel.page == "" && s.step == core.StepAwaitChoice && !s.camera.active && !s.clinic.active && !s.campus.active && len(s.routes) == 0 && (s.ui.choice != nil || s.ui.choiceBox != nil)
}

// AP-2 的边框与高亮条分别携带定位信息。选项过多时扩展中间段，
// 保持边框圆角和各行命中区域，避免多选项退回通用色块。
func (s *Session) choiceGeometry(n int) (left, top, gap, width, height, boxY, boxH int) {
	u := &s.ui
	im := u.choice
	if im == nil {
		im = u.highlight
	}
	if n < 1 || im == nil {
		return
	}
	width = im.Width
	left = (s.info.Width - width) / 2
	gap = min(im.Height+4, s.info.Height/n)
	if b := u.choiceBox; b != nil {
		left = b.OffsetX + (b.Width-width)/2
		if im.OffsetX > 0 {
			left = im.OffsetX
		}
		margin := max(0, (b.Height-2*im.Height)/2)
		if im.OffsetY > b.OffsetY {
			margin = im.OffsetY - b.OffsetY
		}
		gap = min(im.Height, max(1, (s.info.Height-2*margin)/n))
		boxH = min(s.info.Height, max(b.Height, 2*margin+gap*n))
		boxY = max(0, min(s.info.Height-boxH, b.OffsetY-(boxH-b.Height)/2))
		top = boxY + (boxH-n*gap)/2
	} else {
		top = max(0, (s.info.Height-n*gap)/2)
	}
	if width > s.info.Width {
		width = s.info.Width
	}
	if left < 0 {
		left = 0
	}
	if left+width > s.info.Width {
		left = max(0, s.info.Width-width)
	}
	height = min(gap, im.Height)
	return
}
func (s *Session) placeChoices(items []core.TitleMenuItem) {
	x, y, gap, w, h, _, _ := s.choiceGeometry(len(items))
	if w <= 0 || h <= 0 {
		return
	}
	for j := range items {
		r := &items[j]
		r.X = int32(x)
		r.Y = int32(y + gap*j)
		r.Width = uint32(w)
		r.Height = uint32(h)
	}
}
func (s *Session) drawChoiceBox(n int) {
	b := s.ui.choiceBox
	if b == nil {
		return
	}
	_, _, _, _, _, y, h := s.choiceGeometry(n)
	if h <= b.Height {
		s.stamp(b, b.OffsetX, b.OffsetY, 256)
		return
	}
	middle := b.Height / 2
	row := b.Width * 4
	// 直接引用原图行，扩展选框时不再分配或重采样整张位图。
	strip := func(start, count, dy int) {
		s.frame.Blend(&gfx.Surface{W: b.Width, H: count, Pix: b.Pix[start*row : (start+count)*row]}, b.OffsetX, dy, 256)
	}
	strip(0, middle, y)
	for j := 0; j < h-b.Height; j++ {
		strip(middle, 1, y+middle+j)
	}
	strip(middle, b.Height-middle, y+middle+h-b.Height)
}
