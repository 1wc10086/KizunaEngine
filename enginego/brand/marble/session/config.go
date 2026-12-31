package session

import (
	"image"
	"math"
	"strconv"

	"kizuna/enginego/brand/marble/script"
	"kizuna/enginego/brand/marble/stage"
)

type settingKind uint8

const (
	settingGroup settingKind = iota
	settingRadio
	settingCheck
	settingSlider
	settingVertical
	settingButton
	settingNote
)

type setting struct {
	kind  settingKind
	box   image.Rectangle
	label string
	id    string
	val   int
	max   int
}

var configTabs = [...]string{"システム設定", "音設定", "テキスト設定", "著作権表示", "射精選択"}
var fontFamilies = [...]string{"ＭＳ Ｐゴシック", "ＭＳ ゴシック", "ＭＳ 明朝", "標準"}

func (o *options) renderFont() string {
	// Family aliases use platform fallbacks on Android when the original
	// Windows face is unavailable. The Go layout still uses Marble's cells.
	return [...]string{"sans-serif", "monospace", "serif", ""}[min(max(0,o.FontFamily),len(fontFamilies)-1)]
}

const configZoom = 3.0 / 2.0

func configScale(v int) int { return int(math.Round(float64(v) * configZoom)) }

var configBox = image.Rect(0, 0, configScale(407), configScale(366))

func configOrigin() image.Point {
	// A uniform scale fits Form11's controls into the game canvas without
	// changing their relative alignment or hit areas.
	return image.Pt((stage.Width-configBox.Dx())/2, (stage.Height-configBox.Dy())/2)
}

// Keep the same control table for paint and input. Rectangles are transcribed
// from EXE.DAT Form11's TPF0 properties, not inferred from the translated text.
func configLayout(tab int, opts *options, preset *[3]int) []setting {
	var out []setting
	r := func(x, y, w, h int) image.Rectangle {
		return image.Rect(configScale(x), configScale(y), configScale(x+w), configScale(y+h)).Add(configOrigin())
	}
	put := func(k settingKind, x, y, w, h int, label, id string, val, limit int) {
		out = append(out, setting{k, r(x, y, w, h), label, id, val, limit})
	}
	group := func(x, y, w, h int, label string) { put(settingGroup, x, y, w, h, label, "", 0, 0) }
	radio := func(x, y, w, h, cols int, label, id string, index int, labels ...string) {
		group(x, y, w, h, label)
		n := (len(labels) + cols - 1) / cols
		dx, dy := (w-8)/cols, (h-14)/n
		for i, text := range labels {
			selected := 0
			if i == index {
				selected = 1
			}
			put(settingRadio, x+4+i/n*dx, y+13+i%n*dy, dx, dy, text, id, i, selected)
		}
	}
	flag := func(x, y, w int, label, id string, checked bool) {
		val := 0
		if checked {
			val = 1
		}
		put(settingCheck, x, y, w, 17, label, id, val, 0)
	}
	val := func(on bool) int {
		if on {
			return 1
		}
		return 0
	}
	button := func(x,y,w,h int,label,id string) { put(settingButton,x,y,w,h,label,id,0,0) }
	label := func(x,y,w int,text string) { put(settingNote,x,y,w,14,text,"",0,0) }
	for i, text := range configTabs {
		put(settingButton, 9+i*75, 36, 74, 21, text, "tab", i, val(i == tab))
	}
	const x, y = 12, 65
	switch tab {
	case 0:
		radio(x+8, y+8, 113, 65, 1, "スクリーンモード", "screen", val(opts.Fullscreen), "ウィンドウ", "全画面")
		radio(x+136, y+8, 105, 65, 1, "グラフィック表示", "graphic", val(opts.GraphicSpeed == 0), "通常", "高速")
		radio(x+256, y+8, 97, 65, 1, "文字表示速度", "text", val(opts.TextSpeed == 0), "通常", "高速")
		radio(x+8, y+80, 105, 113, 1, "右クリック割り当て", "right", opts.RightClick, "メニュー", "枠消し", "スキップ", "オート", "パニック")
		radio(x+128, y+80, 233, 41, 2, "ホイール割り当て", "wheel", opts.Wheel, "シーン巻き戻し", "バックログ")
		radio(x+128, y+128, 225, 65, 1, "Ctrl Shift", "swap", val(opts.SwapModifiers), "Ctrl-スキップ Shift-オート", "Ctrl-オート Shift-スキップ")
		flag(x+8, y+200, 170, "未読でスキップ等を止める", "unread", !opts.SkipUnread)
		flag(x+184, y+200, 175, "スキップ時、揺らし等を抑制", "suppress", opts.SuppressEffects)
		flag(x+8, y+224, 175, "選択時にスキップ等を解除", "cease", opts.CeaseSkip)
		flag(x+8, y+248, 232, "メモリ使用を節約する", "memory", opts.SaveMemory)
	case 1:
		group(x+8, y+8, 73, 137, "音声出力")
		flag(x+16, y+24, 57, "BGM", "bgm", opts.SoundEnabled[audioMusic])
		flag(x+16, y+56, 57, "ボイス", "voice", opts.SoundEnabled[audioVoice])
		flag(x+16, y+72, 57, "男声", "male", opts.MaleVoice)
		flag(x+16, y+96, 57, "効果音", "se", opts.SoundEnabled[audioEffect])
		group(x+96, y+8, 161, 137, "ボリューム")
		labels := [...]string{"全体音量", "BGM", "その他", "ボイス"}
		offsets := [...]int{32, 64, 112, 88}
		for i, dy := range offsets {
			label(x+104, y+dy+4, 55, labels[i])
			put(settingSlider, x+160, y+dy, 89, 21, "", "vol"+strconv.Itoa(i), opts.Volume[i], 100)
		}
		button(x+120, y+87, 40, 20, "ボイス", "sample")
		group(x+264, y+8, 105, 137, "効果音詳細設定")
		for i, label := range [...]string{"射精音", "フェラ音", "キス・舐め音", "挿入音", "打ち付け音"} {
			flag(x+272, y+24+i*24, 95, label, "detail"+strconv.Itoa(i), opts.SEDetail[i])
		}
		flag(x+8, y+152, 220, "クリックで音声再生を止めない", "voiceclick", !opts.StopVoiceOnClick)
	case 2:
		group(x, y+8, 345, 137, "テキスト表示")
		label(x+8, y+24, 128, "フォント指定")
		button(x+8, y+40, 153, 23, fontFamilies[min(max(opts.FontFamily, 0), len(fontFamilies)-1)], "font")
		flag(x+176, y+40, 50, "太字", "bold", opts.FontBold)
		label(x+248, y+24, 80, "フォントサイズ")
		button(x+248, y+40, 20, 22, "−", "fontdown")
		label(x+273, y+43, 28, strconv.Itoa(opts.FontSize))
		button(x+301, y+40, 20, 22, "+", "fontup")
		radio(x+8, y+72, 313, 41, 2, "フォント描画方法", "smooth", opts.FontSmoothing, "アンチ処理あり", "アンチ処理なし")
		group(x, y+152, 249, 113, "テキスト背景")
		for i, text := range [...]string{"R", "G", "B", "透過"} {
			left := x + 8 + i*34
			shift := uint(24)
			if i == 3 {
				left = x+120
			} else {
				shift = uint((2 - i) * 8)
			}
			put(settingVertical, left, y+168, 25, 72, "", "color"+strconv.Itoa(int(shift)), int(opts.TextBackground>>shift&255), 255)
			label(left, y+241, 38, text)
		}
		put(settingGroup, x+160, y+168, 73, 49, "", "swatch", 0, 0)
		button(x+160, y+224, 73, 25, "Default", "default")
	case 3:
		label(x+16, y+8, 340, "本製品は以下の技術及び著作物を利用しております")
		label(x+16, y+33, 340, "Ogg Vorbis - Copyright (c) 2002, Xiph.Org Foundation")
	case 4:
		for i, name := range [...]string{"＜挿入＞", "＜フェラチオ＞", "＜パイズリ＞"} {
			items := [...][3]string{{"選択肢を表示", "中に出す", "外に出す"}, {"選択肢を表示", "口に出す", "顔に出す"}, {"選択肢を表示", "胸にかける", "顔にかける"}}
			radio(x+8, y+8+72*i, 337, 57, 3, name, "preset"+strconv.Itoa(i), preset[i], items[i][:]...)
		}
	}
	button(288, 333, 81, 28, "閉じる", "close")
	return out
}

func (s *Session) clickConfig(pt image.Point) error {
	for _, c := range configLayout(s.ui.page, s.settings(), &s.choicePreset) {
		if !pt.In(c.box) || c.kind == settingGroup || c.kind == settingNote {
			continue
		}
		if c.kind == settingSlider || c.kind == settingVertical {
			return s.adjustSlider(pt)
		}
		opts := s.settings()
		switch c.id {
		case "tab":
			s.ui.page = c.val
		case "close":
			_, err := s.backPanel()
			return err
		case "screen":
			opts.Fullscreen = c.val != 0
			if opts.Fullscreen {
				s.request("fullscreen:on")
			} else {
				s.request("fullscreen:off")
			}
		case "graphic":
			opts.GraphicSpeed = 2 * (1-c.val)
		case "text":
			opts.TextSpeed = 2 * (1-c.val)
		case "right":
			opts.RightClick = c.val
		case "wheel":
			opts.Wheel = c.val
		case "swap":
			opts.SwapModifiers = c.val != 0
		case "unread":
			opts.SkipUnread = !opts.SkipUnread
		case "cease":
			opts.CeaseSkip = !opts.CeaseSkip
		case "memory":
			opts.SaveMemory = !opts.SaveMemory
			s.render.LowMemory(opts.SaveMemory)
		case "suppress":
			opts.SuppressEffects = !opts.SuppressEffects
		case "bgm":
			opts.SoundEnabled[audioMusic] = !opts.SoundEnabled[audioMusic]
			s.updateGain()
		case "voice":
			opts.SoundEnabled[audioVoice] = !opts.SoundEnabled[audioVoice]
			if !opts.SoundEnabled[audioVoice] {
				s.stopVoice()
			}
		case "male":
			opts.MaleVoice = !opts.MaleVoice
		case "se":
			opts.SoundEnabled[audioEffect] = !opts.SoundEnabled[audioEffect]
			s.updateGain()
		case "voiceclick":
			opts.StopVoiceOnClick = !opts.StopVoiceOnClick
		case "sample":
			return s.playVoice("SAMPLECV")
		case "font":
			opts.FontFamily = (opts.FontFamily+1)%len(fontFamilies)
		case "fontdown":
			opts.FontSize = max(18, opts.FontSize-1)
		case "fontup":
			opts.FontSize = min(24, opts.FontSize+1)
		case "bold":
			opts.FontBold = !opts.FontBold
		case "smooth":
			opts.FontSmoothing = c.val
		case "default":
			opts.TextBackground = s.edition.TextColor
		default:
			for i := range opts.SEDetail {
				if c.id == "detail"+strconv.Itoa(i) {
					opts.SEDetail[i] = !opts.SEDetail[i]
				}
			}
			for i := range s.choicePreset {
				if c.id == "preset"+strconv.Itoa(i) {
					s.choicePreset[i] = c.val
					// These registers are read by the original switch immediately
					// before its fallback choice menu (0 = ask every time).
					s.vm.SetVar("V"+strconv.Itoa(200+i), script.IntValue(int64(c.val)))
				}
			}
		}
		s.globalDirty = true
		s.dirty()
		return nil
	}
	return nil
}

func (s *Session) adjustSlider(pt image.Point) error {
	for _, c := range configLayout(s.ui.page, s.settings(), &s.choicePreset) {
		if !pt.In(c.box) {
			continue
		}
		if c.kind == settingSlider {
			i, _ := strconv.Atoi(c.id[3:])
			s.settings().Volume[i] = pt.Sub(c.box.Min).X * c.max / max(1, c.box.Dx()-1)
			s.updateGain()
		} else if c.kind == settingVertical {
			shift, _ := strconv.Atoi(c.id[5:])
			v := (c.box.Max.Y-1-pt.Y) * c.max / max(1, c.box.Dy()-1)
			opt := s.settings()
			opt.TextBackground = (opt.TextBackground &^ (255 << uint(shift))) | (uint32(v) << uint(shift))
		} else {
			continue
		}
		s.globalDirty = true
		s.dirty()
		return nil
	}
	return nil
}
