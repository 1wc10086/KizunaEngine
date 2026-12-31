package session

import (
	"strings"
	"unicode/utf8"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	"kizuna/enginego/brand/systemnnn/textlayout"
	"kizuna/enginego/core"
)

type windowSkin struct {
	texture *render.Texture
	rect    render.Rect
	layers  int
}

type messagePlane struct {
	configured bool
	window     map[string]string
	geometry   textlayout.WindowGeometry
	counts     textlayout.Counts
	windows    []string
	nameImages []string
	loaded     map[string]*render.Texture
	body       []textlayout.TextSetting
	long       []textlayout.TextSetting
	names      []textlayout.NameSetting
	palette    map[string]uint32
	markup     textlayout.MarkupStyle
	color      uint32
	shade      uint32
	nameColor  uint32
	nameShade  uint32
	showName   bool
	autoName   bool
	nameWindow bool
	bold       bool
}

type messageText struct {
	source   string
	sequence uint64
	long     bool
	speaker  string
	nameSkin bool
	body     textlayout.Markup
}

func (s *Session) configureMessagePlane() {
	window := uiConfig(s.engine.UIConfig("messageWindow"))
	print := uiConfig(s.engine.UIConfig("printmessage"))
	gameConfig := uiConfig(s.engine.UIConfig("game"))
	m := &s.message
	m.configured = len(window) != 0 || len(print) != 0
	m.window = window
	m.geometry = textlayout.NewWindowGeometry(window, s.info.Width, s.info.Height)
	m.counts = textlayout.ParseCounts(window)
	m.windows = textlayout.Names(window, "filenameWindow", "ta_meswin", m.counts)
	m.nameImages = textlayout.Names(window, "filenameNameWindow", "ta_namewin", m.counts)
	m.loaded = make(map[string]*render.Texture)
	m.body = textlayout.TextLayouts(print)
	m.long = textlayout.LongLayouts(print, m.body)
	m.names = textlayout.NameLayouts(print, m.body, s.engine.OneByteText())
	m.markup = textlayout.ParseMarkupStyle(gameConfig)
	m.markup.SingleByte = s.engine.OneByteText()
	m.palette = textlayout.ParseNamePalette(s.decodeGameText(s.engine.NamePalette()))
	m.color = textlayout.ConfigColor(print, "color", 0xffffffff)
	m.shade = textlayout.ConfigColor(print, "shadeColor", 0xff000000)
	m.nameColor = textlayout.ConfigColor(print, "nameColor", m.color)
	m.nameShade = textlayout.ConfigColor(print, "nameShadeColor", m.shade)
	m.showName = textlayout.Number(print, "nameFlag", 1) != 0
	m.autoName = textlayout.Number(print, "autoNameWindowFlag", 0) != 0
	m.nameWindow = textlayout.Number(window, "nameWindowFlag", 0) != 0
	m.bold = textlayout.FontWeight(gameConfig) >= 600
}

func (s *Session) prepareMessage(d game.DialogueState) *messageText {
	m := &s.dialogue
	if m.sequence == d.Sequence && m.source == d.DisplayBytes && m.long == d.IsLongMessage() {
		return m
	}
	decoded := strings.ReplaceAll(s.decodeGameText(d.DisplayBytes), "\r\n", "\n")
	decoded = strings.ReplaceAll(decoded, "\r", "\n")
	name, body, skin := "", decoded, false
	if s.message.configured {
		head, tail, multiline := strings.Cut(decoded, "\n")
		_, known := s.message.palette[head]
		skin = !d.IsLongMessage() && (known || !s.message.autoName)
		if multiline && !d.IsLongMessage() && s.message.showName && (known || !s.message.autoName) {
			name, body = head, tail
		}
	} else {
		name, body = s.splitSpeaker(d.DisplayBytes)
	}
	*m = messageText{sequence: d.Sequence, source: d.DisplayBytes, long: d.IsLongMessage(),
		speaker: name, nameSkin: skin && name != "", body: s.message.markup.Parse(body)}
	return m
}

func (s *Session) messageVisibility() (window, text bool) {
	if s.messageHidden || s.title != nil {
		return false, false
	}
	d := s.engine.Text()
	switch s.engine.State().Wait {
	case game.WaitDialogue, game.WaitChoice:
		return s.showMessageArt && d.WindowVisible, d.DisplayBytes != ""
	case game.WaitDraw:
		switch s.engine.DrawMessage() {
		case game.DrawWindow:
			return s.showMessageArt, false
		case game.DrawRetainedMessage:
			return s.showMessageArt, d.DisplayBytes != ""
		}
	}
	return false, false
}

func (s *Session) skin(name string, rect render.Rect, layers int) windowSkin {
	m := &s.message
	texture, found := m.loaded[name]
	if !found {
		texture = s.engine.UITexture(name)
		m.loaded[name] = texture
	}
	return windowSkin{texture: texture, rect: rect, layers: layers}
}

func (skin windowSkin) paint(out *render.Surface, opacity int, fallback bool) {
	rect := skin.rect
	if skin.texture == nil {
		if fallback {
			render.PaintRectangle(out, rect, [3]int{0, 0, 0}, opacity*3/4)
		}
		return
	}
	for _, band := range textlayout.WindowBands(rect.Width, rect.Height, skin.layers, opacity) {
		src := render.Rect{Y: band.SrcY, Width: band.Width, Height: band.Height}
		render.PaintTexture(out, skin.texture, src, render.Point{X: rect.X, Y: rect.Y}, (band.Alpha*100+127)/255)
	}
}

func (s *Session) paintMessageWindow(out *render.Surface, config, opacity int) {
	d, m := s.engine.Text(), &s.message
	index := textlayout.LayoutIndex(m.counts, d.WindowType, config, d.FontType)
	g := m.geometry
	body := render.Rect{X: g.WindowX, Y: g.WindowY, Width: g.WindowWidth, Height: g.WindowHeight}
	s.skin(m.windows[index], body, textlayout.Number(m.window, "notTransWindowUse", 0)).paint(out, opacity, true)
	if m.nameWindow && s.prepareMessage(d).nameSkin {
		name := render.Rect{X: g.NameX, Y: g.NameY, Width: g.NameWidth, Height: g.NameHeight}
		s.skin(m.nameImages[index], name, textlayout.Number(m.window, "notTransNameWindowUse", 0)).paint(out, opacity, false)
	}
}

type messageMetrics struct {
	font, spacing, height int
}

func (m messageMetrics) Advance(r rune) int {
	advance := m.font
	if r < 0x80 || r >= 0xff61 && r <= 0xff9f {
		advance = (advance + 1) / 2
	}
	return max(1, advance+m.spacing)
}

func (m messageMetrics) LineHeight() int { return m.height }
func (m messageMetrics) Ascent() int     { return m.font }

type messageRunKey struct {
	sequence uint64
	visible  int
	font     int
	text     bool
}

func (s *Session) messageRuns() []core.TextRun {
	_, visible := s.messageVisibility()
	if !s.message.configured || !visible || s.hostMenu {
		return nil
	}
	d, m := s.engine.Text(), &s.message
	message := s.prepareMessage(d)
	count := message.body.GlyphCount
	if d.Sequence == s.revealSequence && !s.engine.TextComplete() {
		count = int(s.engine.VisibleText())
	}
	key := messageRunKey{sequence: d.Sequence, visible: count, font: d.FontType, text: visible}
	if key == s.lastMessageRuns {
		return s.textRuns
	}
	s.lastMessageRuns = key
	runs := s.textRuns[:0]
	font := textlayout.Clamp(d.FontType, 0, len(m.body)-1)
	setting := m.body[font]
	if message.long {
		setting = m.long[font]
	}
	if message.speaker != "" {
		name := m.names[font]
		color := m.nameColor
		if c, ok := m.palette[message.speaker]; ok {
			color = c
		}
		runs = append(runs, messageRun(message.speaker, name.PrintX(message.speaker),
			name.Y+name.Font, name.Font, color, m.nameShade, m.bold))
	}
	if count > 0 {
		size := max(1, setting.Font)
		metrics := messageMetrics{font: size, spacing: setting.Space, height: max(size, setting.NextY)}
		// Layout from the full message keeps line breaks stable during reveal.
		layout := textlayout.Build(message.body, metrics, textlayout.Options{
			MaxWidth: m.geometry.BodyWidth(setting), FontSize: size, Color: m.color,
			Outline: true, Bold: m.bold, Reveal: count, MarkupStyle: m.markup,
		})
		for line, row := range layout.Lines {
			x := textlayout.LineX(setting, line, s.info.Width)
			for _, run := range row.Runs {
				y := setting.Y + run.Y
				runs = append(runs, messageRun(run.Text, x+run.X, y, size, run.Style.Color, m.shade, m.bold))
				if run.Style.RubyText != "" {
					rubySize := max(1, size*m.markup.Percent/100)
					baseWidth := utf8.RuneCountInString(run.Text) * size
					rubyWidth := utf8.RuneCountInString(run.Style.RubyText) * rubySize
					runs = append(runs, messageRun(run.Style.RubyText, x+run.X+(baseWidth-rubyWidth)/2,
						y-size-run.Style.RubyOffsetY, rubySize, m.markup.Color, m.shade, m.bold))
				}
			}
		}
	}
	s.textRuns = runs
	return runs
}

func messageRun(text string, x, baseline, size int, color, shade uint32, bold bool) core.TextRun {
	return core.TextRun{Text: text, X: int32(x), Y: int32(baseline), Size: int32(size),
		Color: color, Outline: shade, StrokeColor: shade, StrokeWidth: 1, Bold: bold}
}
