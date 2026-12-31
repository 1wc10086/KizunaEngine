// SPDX-License-Identifier: MPL-2.0

package session

// The slot summary belongs to the save picker. In-game dialogue may be
// longer, styled or in a different window, so its state travels separately.
type slotMwndState struct {
	Stage, Index int32
	ScriptHidden bool
	Windows      map[int64]slotMwndText
}

type slotMwndText struct {
	Text, Name string
	Size       int32
	Color      [3]int32
	HasColor   bool
	RepPos     [2]int32
	NameColors [3]int32
	Styles     []slotMwndStyle
	Ruby       []slotMwndRuby
}

type slotMwndStyle struct {
	Offset                 int
	Size                   int32
	RepPos                 [2]int32
	Color, Shadow, Outline uint32
}

type slotMwndRuby struct {
	Text                 string
	Start, End, RevealAt int
}

func (h *hostBridge) snapshotMwndText() *slotMwndState {
	stage, index := h.currentMwndStageIdx()
	out := &slotMwndState{
		Stage: stage, Index: index, ScriptHidden: h.hideMessages,
		Windows: make(map[int64]slotMwndText, len(h.forms.mwndTexts)),
	}
	for key, msg := range h.forms.mwndTexts {
		if msg == nil || int32(key>>32)&mwndExcallStageFlag != 0 {
			continue
		}
		entry := slotMwndText{
			Text: msg.text, Name: msg.name, Size: msg.sizeOverride,
			Color: msg.colorOverride, HasColor: msg.hasColor, RepPos: msg.repPos,
			NameColors: [3]int32{msg.nameMojiIdx, msg.nameShadowIdx, msg.nameFuchiIdx},
		}
		for _, span := range msg.styles {
			entry.Styles = append(entry.Styles, slotMwndStyle{
				Offset: span.start, Size: span.size, RepPos: span.repPos, Color: span.color, Shadow: span.shadow, Outline: span.outline,
			})
		}
		for _, ruby := range msg.rubies {
			entry.Ruby = append(entry.Ruby, slotMwndRuby{Text: ruby.text, Start: ruby.start, End: ruby.end, RevealAt: ruby.revealAt})
		}
		out.Windows[key] = entry
	}
	return out
}

func (h *hostBridge) restoreSlotMwndText(saved *slotMwndState) {
	if saved == nil {
		return // Older slots use the summary as their fallback dialogue.
	}
	clear(h.forms.mwndTexts)
	h.waitMwnd = nil
	h.forms.curMwndStage, h.forms.curMwndNo = int(saved.Stage), int64(saved.Index)
	h.hideMessages = saved.ScriptHidden
	for key, entry := range saved.Windows {
		msg := h.mwndTextStateForKey(key)
		msg.text, msg.name, msg.sizeOverride = entry.Text, entry.Name, entry.Size
		msg.colorOverride, msg.hasColor, msg.repPos = entry.Color, entry.HasColor, entry.RepPos
		msg.nameMojiIdx, msg.nameShadowIdx, msg.nameFuchiIdx = entry.NameColors[0], entry.NameColors[1], entry.NameColors[2]
		for _, span := range entry.Styles {
			msg.styles = append(msg.styles, mwndStyleSpan{
				start: span.Offset, size: span.Size, repPos: span.RepPos, color: span.Color, shadow: span.Shadow, outline: span.Outline,
			})
		}
		for _, ruby := range entry.Ruby {
			msg.rubies = append(msg.rubies, rubySeg{text: ruby.Text, start: ruby.Start, end: ruby.End, revealAt: ruby.RevealAt})
		}
		msg.revealAll()
	}
	if _, ok := saved.Windows[mwndTextKey(saved.Stage, saved.Index)]; ok {
		msg := h.currentMwndText()
		h.waitMwnd = msg
		h.s.text, h.s.speaker = msg.text, msg.name
	}
	h.syncMwndVisibility()
}
