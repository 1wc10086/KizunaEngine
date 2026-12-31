package session

import (
	"fmt"
	"strconv"
	"strings"

	"kizuna/enginego/brand/kaguya/gfx"
	"kizuna/enginego/core"
)

const slotsPerPage = 8

type slotMenu struct {
	slots    map[uint32]core.Slot
	previews map[uint32]core.SlotPreview
	pending  uint32
	confirm  bool
	pageList bool
	listFirst int
}

func (s *Session) showSlots(screen menuScreen) {
	s.vrmSlotKind = nativeNormalSlots
	s.slotMenu = slotMenu{slots: make(map[uint32]core.Slot)}
	// The original screen only needs existence for other pages. Opening the
	// panel should not deserialize hundreds of VM snapshots and thumbnails.
	if s.hasOriginalUI() || s.camoUI {
		for _, index := range s.slotIndices() {
			s.slotMenu.slots[index] = core.Slot{Index: index, Exists: true}
		}
	} else {
		for _, slot := range s.Slots() {
			s.slotMenu.slots[slot.Index] = slot
		}
	}
	s.enterSubmenu(screen)
	s.loadSlotPage()
}

func (s *Session) loadSlotPage() {
	s.slotMenu.previews = make(map[uint32]core.SlotPreview)
	first := s.visibleSlotBase()
	for slot := first; slot < first+uint32(s.slotsPerPanel()); slot++ {
		if s.slotMenu.slots[slot].Exists {
			if preview, ok := s.PreviewSlot(slot); ok {
				s.slotMenu.previews[slot] = preview
			}
		}
	}
}

func (s *Session) slotButtons() []menuButton {
	if s.slotMenu.confirm {
		return []menuButton{
			{"overwrite", "上書き保存", true},
			{"cancel", "キャンセル", true},
		}
	}
	var buttons []menuButton
	first := s.menuPage * slotsPerPage
	for index := first; index < min(first+slotsPerPage, maxSlots); index++ {
		slot := s.slotMenu.slots[uint32(index)]
		label := fmt.Sprintf("%03d　空き", index+1)
		if slot.Exists {
			label = fmt.Sprintf("%03d　%s", index+1, slot.SavedAt)
		}
		buttons = append(buttons, menuButton{fmt.Sprintf("slot:%d", index), label, s.screen == menuSave || slot.Exists})
	}
	return append(buttons,
		menuButton{"previous", "前へ", s.menuPage > 0},
		menuButton{"next", "次へ", first+slotsPerPage < maxSlots},
		menuButton{"back", "戻る", true})
}

func (s *Session) selectSlot(key string) (core.Step, error) {
	if s.slotMenu.confirm && key == "cancel" {
		s.slotMenu.confirm = false
		s.invalidate()
		return s.step, nil
	}
	if key == "back" || key == "cancel" {
		return s.openSystemMenu()
	}
	if key == "previous" || key == "next" {
		delta := 1
		if key == "previous" {
			delta = -1
		}
		s.menuPage += delta
		s.loadSlotPage()
		s.invalidate()
		return s.step, nil
	}
	slot := s.slotMenu.pending
	if key != "overwrite" && key != "load-confirm" {
		index, err := strconv.Atoi(strings.TrimPrefix(key, "slot:"))
		if err != nil || index < 0 || uint32(index) >= s.slotLimit() {
			return s.step, nil
		}
		slot = uint32(index)
		if s.screen == menuLoad && !s.hasOriginalUI() && !s.camoUI {
			step, err := s.Load(slot)
			if err == nil {
				s.slotMenu = slotMenu{}
			}
			return step, err
		}
		confirm := s.slotMenu.slots[slot].Exists
		if s.linkPreferences() {
			action := "save"
			if s.screen == menuLoad {
				action = "load"
			} else if confirm {
				action = "overwrite"
			}
			confirm = s.askBefore(action)
		}
		if confirm {
			s.slotMenu.pending, s.slotMenu.confirm = slot, true
			s.invalidate()
			return s.step, nil
		}
	}
	if s.screen == menuLoad {
		step, err := s.Load(slot)
		if err == nil {
			s.slotMenu = slotMenu{}
		}
		return step, err
	}
	if err := s.Save(slot, s.info.Title); err != nil {
		return s.step, err
	}
	s.slotMenu = slotMenu{}
	if s.routePicker.active() {
		s.screen, s.step = s.routePicker.screen, core.StepAwaitTitle
	} else if s.camoUI {
		s.resumeVRMStory()
	} else {
		s.screen, s.step = menuNone, s.resumeStep
	}
	s.invalidate()
	return s.step, nil
}

func (s *Session) renderSlotPreview(item core.TitleMenuItem) {
	if len(item.Key) <= len("slot:") || item.Key[:len("slot:")] != "slot:" {
		return
	}
	slot, err := strconv.Atoi(item.Key[len("slot:"):])
	if err != nil {
		return
	}
	preview := s.slotMenu.previews[uint32(slot)]
	if preview.Thumb.Width == 0 {
		return
	}
	source := gfx.Surface{W: preview.Thumb.Width, H: preview.Thumb.Height, Pix: preview.Thumb.Pixels}
	if image := source.Scale(int(item.Height)*16/9, int(item.Height)-4, false); image != nil {
		s.frame.Blend(image, int(item.X)+int(item.Width)-image.W-8, int(item.Y)+2, 256)
	}
}
