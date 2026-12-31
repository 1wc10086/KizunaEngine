package gamesys

import (
	"fmt"
	"image"

	"kizuna/enginego/core"
)

// 旧版 CSettingDlg 使用 Windows 的 205、206、207 号对话框。
// 这些版本没有 con_* 图集，底板与控件在 Go 帧中绘制，文字仍由
// Flutter 排版。每个控件的 bounds 同时用于显示、指针和 CAPI。
func (s *Session) buildLegacySettings() {
	if s.progress.product == "old-mini" {
		s.miniSettings()
		return
	}
	m := &s.menu
	m.desktop = true
	x := (s.info.Width-720)/2
	m.runs = append(m.runs, core.TextRun{Text: "環境設定", X: int32(x+24), Y: 94, Size: 23, Width: 320, Color: 0xffffffff})
	add := func(key, label string, left, top, width, field int) *menuControl {
		r := image.Rect(x+left, top, x+left+width, top+42)
		c := m.add(key, []tile{{}})
		c.bounds, c.offset = r, field
		color := uint32(0xff1e344d)
		if key == m.kind {
			c.selected, color = true, 0xffffffff
		}
		pad := 14
		if field >= 0 {
			pad = 38
		}
		m.runs = append(m.runs, core.TextRun{Text: label, X: int32(r.Min.X+pad), Y: int32(top+28),
			Width: int32(width-pad-4), Size: 17, Color: color})
		return c
	}
	for i, key := range [...]string{"snd", "scr", "mes"} {
		add(key, [...]string{"サウンド", "画面・効果", "メッセージ"}[i], 20+i*183, 126, 177, -1)
	}
	add("close", "閉じる", 595, 126, 105, -1)
	toggle := func(col, row int, label string, offset int) {
		add(fmt.Sprintf("option:%x", offset), label, 20+col*344, 190+row*49, 336, offset)
	}
	gauge := func(col, y int, label string, offset, limit int) {
		left := x+38+col*344
		m.runs = append(m.runs, core.TextRun{Text: label, X: int32(left), Y: int32(y-21), Width: 308, Size: 17, Color: 0xff1e344d})
		track := tile{x: left, y: y-4, rect: image.Rect(0,0,296,8)}
		c := m.add(fmt.Sprintf("volume:%d", offset), []tile{track})
		c.offset, c.gauge = offset, &menuGauge{max: limit}
		c.bounds = c.bounds.Inset(-12)
	}
	switch m.kind {
	case "snd":
		toggle(0, 0, "ＢＧＭを再生する", 0x0c)
		toggle(1, 0, "すべての音声を再生する", 0x10)
		toggle(0, 1, "効果音を再生する", 0x14)
		toggle(1, 1, "ループ効果音を再生する", 0x18)
		toggle(0, 2, "メッセージ進行時、音声を切らない", 0x350)
		gauge(0, 397, "ＢＧＭ", 0x78, 100)
		if legacyKeyOffset(s.progress.product) == 0x164 {
			gauge(1, 397, "音声", 0x228, 100)
		}
		gauge(0, 480, "効果音", 0x7c, 100)
		gauge(1, 480, "ループ効果音", 0x80, 100)
	case "scr":
		toggle(0, 0, "アスペクト比固定", 4)
		toggle(1, 0, "画面効果中の入力でスキップ", 0x38)
		toggle(0, 1, "フェード効果", 0x2c)
		toggle(1, 1, "フラッシュ効果", 0x30)
		toggle(0, 2, "画面揺れ効果", 0x34)
		toggle(1, 2, "ムービーを再生しない", 0x374)
		add("display", "フルスクリーン表示", 20, 387, 336, 0)
	case "mes":
		toggle(0, 0, "未読でもスキップ", 0x3c)
		toggle(1, 0, "オート時に音声の終了を待つ", 0x28)
		toggle(0, 1, "未読を挟んでもスキップ継続", 0x40)
		toggle(1, 1, "音声リピート無限", 0x88)
		toggle(0, 2, "選択肢を挟んでもスキップ継続", 0x44)
		if legacyKeyOffset(s.progress.product) != 0x158 {
			toggle(1, 2, "マップを挟んでもスキップ継続", 0x48)
		}
		gauge(0, 415, "メッセージ表示速度　速い ～ 遅い", 0x1c, 4)
		gauge(1, 415, "オート待ち時間　短い ～ 長い", 0x20, 4)
	}
}

func (s *Session) drawLegacySettings() {
	x := (s.info.Width-720)/2
	s.frame.FillRect(x, 53, 720, 478, 0xff526d86)
	s.frame.FillRect(x+2, 55, 716, 474, 0xfff5f8fc)
	s.frame.FillRect(x+2, 55, 716, 57, 0xff305f89)
	for _, c := range s.menu.controls {
		r := c.bounds
		if c.gauge != nil {
			t := c.frames[0]
			s.frame.FillRect(t.x, t.y, t.rect.Dx(), 8, 0xffccd8e3)
			w := t.rect.Dx()*s.settingPosition(c)/c.gauge.max
			s.frame.FillRect(t.x, t.y, w, 8, 0xff3677b2)
			s.frame.FillRect(t.x+w-6, t.y-9, 12, 26, 0xff245986)
			continue
		}
		color := uint32(0xffe2ebf3)
		if c.selected {
			color = 0xff305f89
		} else if s.buttonHover == c.key {
			color = 0xffbddbf5
		}
		s.frame.FillRect(r.Min.X,r.Min.Y,r.Dx(),r.Dy(),color)
		if c.offset >= 0 {
			xx, yy := r.Min.X+9, r.Min.Y+12
			s.frame.FillRect(xx, yy, 18, 18, 0xff526d86)
			s.frame.FillRect(xx+1, yy+1, 16, 16, 0xffffffff)
			if s.env.enabled(c.offset) != (c.offset == 0x350) {
				s.frame.FillRect(xx+4, yy+4, 10, 10, 0xff205d93)
			}
		}
	}
}

// MiniPai 的滑轨和说明文字已在底图里，tab 的 AP3 原点则相对
// 四个侧栏槽位的起始行。不得再叠画通用设置页的英文标签。
func (s *Session) miniSettings() {
	page := s.menu.kind
	s.menuButton("", "setting/con_"+page+"_bg")
	for _, key := range []string{"snd", "scr", "mes"} {
		frames := append([]tile(nil), s.menuArt("setting/con_tab_"+key)...)
		for i := range frames {
			frames[i].y += 189
		}
		s.menu.add(key, frames).selected = page == key
	}
	s.menuButton("close", "setting/con_back")
	switch page {
	case "snd":
		for i, field := range []int{0x78, 0x7c, 0x80, 0x228} {
			y := 215+i*68
			s.compactGauge("snd", 137, y, 280, field, 100)
			s.addMute("snd", 94, y, []int{12,20,24,16}[i])
			s.compactGauge("snd", 576, y, 230, 0x22c+i*4, 100)
			s.addMute("snd", 535, y, 0x9c+i*4)
		}
		for i, off := range []int{16, 0x9c+4*4, 0x9c+5*4, 0x350} {
			x, y := 100+i%2*387, 500+i/2*30
			s.earlyMark(x,y,310,off,-1)
		}
	case "mes":
		s.compactGauge("mes",117,239,280,0x1c,4)
		s.compactGauge("mes",502,239,280,0x20,4)
		for i, field := range []int{0x3c,0x40,0x44,0x48} {
			s.earlyMark(109,435+i*31,305,field,-1)
		}
		s.earlyMark(506,440,310,0x28,-1)
		s.earlyMark(506,484,310,0x88,-1)
		s.menu.text("メッセージ表示速度のサンプルです。",102,320,325,17,0xff36302f)
	case "scr":
		s.earlyMark(367,223,211,4,-1)
		for i, field := range []int{0x38,0x2c,0x30,0x34} {
			s.earlyMark(109,410+i*39,345,field,-1)
		}
		s.menu.text("1024 × 600",106,225,170,18,0xff36302f)
		s.menuButton("display","setting/con_scr_dispchange")
	}
}

// 这两根滑杆用的是档位。渲染和自动播放只读取换算后的毫秒数。
func (s *Session) settingPosition(c menuControl) int {
	value := s.env.value(c.offset)
	if c.gauge.max == 4 {
		if c.offset == 0x20 {
			value /= 500
		} else {
			for i, ms := range legacyDelay {
				if value <= ms {
					return i
				}
			}
		}
	}
	return min(c.gauge.max, max(0,value))
}
