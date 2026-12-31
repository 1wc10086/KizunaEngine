package session

import (
	"image"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"

	"kizuna/enginego/brand/marble/stage"
	"kizuna/enginego/core"
)

var (
	nameBox     = image.Rect(208, 188, 592, 411)
	nameFields  = [...]image.Rectangle{image.Rect(308, 246, 551, 280), image.Rect(308, 292, 551, 326)}
	nameReset   = image.Rect(231, 353, 339, 382)
	nameConfirm = image.Rect(351, 353, 459, 382)
	nameCancel  = image.Rect(471, 353, 571, 382)
)

const nameBytes = 31

type nameInput struct {
	Values [2]string
	Field  int
}

var (
	_ core.NamePrompter        = (*Session)(nil)
	_ core.PromptDialogExposer = (*Session)(nil)
	_ core.PromptTextSetter    = (*Session)(nil)
)

func (s *Session) substituteNames(text string) string {
	if !strings.ContainsAny(text, "$＄") {
		return text
	}
	names := s.settings().Names
	pairs := []string{"＄０", names[0], "＄１", names[1], "$0", names[0], "$1", names[1]}
	for n := 2; n < 10; n++ {
		if slot := s.vm.StringSlot(n); slot != "" {
			pairs = append(pairs, "$"+string(rune('0'+n)), slot, "＄"+string(rune('０'+n)), slot)
		}
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

func (s *Session) beginNames() {
	s.openPanel(panelNames)
	s.ui.names.Values = s.settings().Names
	s.step = core.StepAwaitName
}

func (s *Session) promptLimit() uint32 {
	if s.ui.kind == panelNames {
		return nameBytes
	}
	return 0
}

func (s *Session) promptFieldID() string {
	if s.ui.kind != panelNames {
		return ""
	}
	return s.namePrompt()
}

func (s *Session) namePrompt() string {
	if s.ui.names.Field == 0 {
		return "名前"
	}
	return "もう一つの名前"
}

func constrainName(value string) string {
	// The native script substitutes two CP932 fields from a table of 32-byte
	// cells. Budget the encoded bytes, not UTF-8 units or displayed characters.
	// Keep unencodable Unicode editable in the port, using a full-width cell.
	value = strings.TrimSpace(value)
	var out strings.Builder
	left := nameBytes
	var enc = japanese.ShiftJIS.NewEncoder()
	for _, r := range value {
		if unicode.IsControl(r) || r == utf8.RuneError {
			continue
		}
		b, err := enc.String(string(r))
		n := len(b)
		if err != nil {
			n = 2
		}
		if n > left {
			break
		}
		left -= n
		out.WriteRune(r)
	}
	return out.String()
}

func (s *Session) finishNames(accept bool) error {
	if accept {
		for i, name := range s.ui.names.Values {
			if name = constrainName(name); name == "" {
				name = s.edition.Names[i]
			}
			s.settings().Names[i] = name
		}
		s.globalDirty = true
	}
	s.vm.SetNameMode(s.settings().Names != s.edition.Names)
	s.dismissPanel()
	return s.writeProgress()
}

func (s *Session) SetPromptText(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ui.kind != panelNames {
		return
	}
	name := constrainName(value)
	if slot := &s.ui.names.Values[s.ui.names.Field]; *slot != name {
		*slot = name
		s.dirty()
	}
}

func (s *Session) SubmitName(value string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ui.kind != panelNames {
		return false
	}
	s.ui.names.Values[s.ui.names.Field] = constrainName(value)
	if err := s.finishNames(true); err != nil {
		_, _ = s.fail(err)
		return false
	}
	return true
}

func (s *Session) PromptDialog() core.PromptDialog {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ui.kind != panelNames {
		return core.PromptDialog{}
	}
	button := func(id string, area image.Rectangle) core.PromptButton {
		return core.PromptButton{ID: id, X: int32(area.Min.X), Y: int32(area.Min.Y), W: int32(area.Dx()), H: int32(area.Dy())}
	}
	return core.PromptDialog{Active: true, Title: "名前入力", Prompt: s.namePrompt(), Edit: s.ui.names.Values[s.ui.names.Field], MaxLength: nameBytes,
		DefaultButton: 1, Buttons: []core.PromptButton{button(core.PromptButtonConfirm, nameConfirm), button(core.PromptButtonCancel, nameCancel)}}
}

func (s *Session) clickNames(pt image.Point) error {
	switch {
	case pt.In(nameConfirm):
		return s.finishNames(true)
	case pt.In(nameCancel):
		return s.finishNames(false)
	case pt.In(nameReset):
		s.ui.names.Values = s.edition.Names
		s.dirty()
	default:
		for i, area := range nameFields {
			if pt.In(area) && s.ui.names.Field != i {
				s.ui.names.Field = i
				s.dirty()
			}
		}
	}
	return nil
}

func (s *Session) paintNames(f *stage.Frame, pt image.Point) {
	bezel(f, nameBox, face, false)
	f.Add(stage.Rect(image.Rect(211, 191, 589, 218), selected))
	addText(f, "名前入力", 222, 211, 16, paper)
	for i, area := range nameFields {
		label := [...]string{"名前", "別名"}[i]
		addText(f, label, 235, area.Min.Y+22, 17, ink)
		bezel(f, area, paper, true)
		value := s.ui.names.Values[i]
		addText(f, fit(value, 19, area.Dx()-15), area.Min.X+7, area.Min.Y+24, 19, ink)
		if s.ui.names.Field == i {
			x := min(area.Max.X-6, area.Min.X+7+widthOf(value, 19))
			f.Add(stage.Rect(image.Rect(x, area.Min.Y+7, x+1, area.Max.Y-7), ink))
		}
	}
	panelButton(f, nameReset, "標準", pt.In(nameReset))
	panelButton(f, nameConfirm, "決定", pt.In(nameConfirm))
	panelButton(f, nameCancel, "キャンセル", pt.In(nameCancel))
}
