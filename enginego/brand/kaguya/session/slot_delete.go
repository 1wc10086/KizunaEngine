package session

import (
	"image"
	"os"
	"strconv"

	"kizuna/enginego/core"
)

func (s *Session) slotDeleteButtons(buttons []vrmButton, prefix string) []vrmButton {
	anySlot := false
	for i := range slotsPerPage {
		id := s.visibleSlotBase()+uint32(i)
		if !s.slotMenu.slots[id].Exists {
			continue
		}
		anySlot = true
		pos := vrmSlotRect(i).Min.Add(image.Pt(10, 140))
		b := vrmStates("delete:"+strconv.Itoa(int(id)), "セーブデータ削除",
			prefix+"サムネ削除×", "ノーマル", "タゲ", "クリック", "オフ", true)
		b.drawAt, b.rect = true, image.Rectangle{Min: pos, Max: pos.Add(image.Pt(24, 21))}
		buttons = append(buttons, b)
	}
	return append(buttons, vrmStates("delete-all", "このページの全削除", prefix+"全消",
		"ノーマル", "タゲ", "クリック", "オフ", anySlot))
}

func (s *Session) requestSlotDelete(action, value string) (core.Step, error) {
	if !s.linkControls() || s.screen != menuLoad && s.screen != menuSave {
		return s.step, nil
	}
	if action == "delete" {
		index, err := strconv.ParseUint(value, 10, 32)
		first := s.visibleSlotBase()
		if err != nil || uint32(index) < first || uint32(index) >= first+slotsPerPage || !s.slotMenu.slots[uint32(index)].Exists {
			return s.step, nil
		}
		s.slotMenu.pending = uint32(index)
	}
	s.vrmConfirm = action
	s.invalidate()
	if !s.askBefore(action) {
		return s.activateVRM("confirm-yes", 0)
	}
	return s.step, nil
}

// The native "all" control applies to one visible page, including the
// separate quick and auto banks. Never glob the Save directory. Only unlink
// the canonical DAT and matching thumbnail for slots shown to the player.
func (s *Session) deleteVisibleSlots(all bool) error {
	if !s.linkControls() || s.screen != menuLoad && s.screen != menuSave {
		return nil
	}
	defer func() {
		s.hasSlots, s.hasQuickSlots = len(s.slotMenu.slots) != 0, false
		for index := range s.slotMenu.slots {
			if s.isQuickSlot(index) {
				s.hasQuickSlots = true
				break
			}
		}
		s.loadSlotPage()
		s.invalidate()
	}()
	first := s.visibleSlotBase()
	for id := first; id < first+slotsPerPage && id < s.slotLimit(); id++ {
		if !s.slotMenu.slots[id].Exists || !all && id != s.slotMenu.pending {
			continue
		}
		path := s.nativeSlotPath(id)
		if err := removeSlotFile(path); err != nil {
			return err
		}
		delete(s.slotMenu.slots, id)
		if err := removeSlotFile(nativeThumbnailPath(path)); err != nil {
			return err
		}
	}
	return nil
}

func removeSlotFile(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &os.PathError{Op: "remove", Path: path, Err: os.ErrInvalid}
	}
	return os.Remove(path)
}

func (s *Session) drawDeleteConfirm(action string) {
	s.vrmSprite("確認大枠.alp")
	if action == "delete-all" && s.vrmSlotKind == nativeQuickSlots {
		s.vrmSprite("確認クイックセーブ全削除.alp")
	} else if action == "delete-all" && s.vrmSlotKind == nativeAutoSlots {
		s.vrmSprite("確認オートセーブデータ全削除.alp")
	} else {
		label := "このページのセーブデータをすべて削除しますか？"
		if action == "delete" {
			label = "セーブデータ "+strconv.Itoa(int(s.slotMenu.pending%slotsPerPage)+1)+" を削除しますか？"
		}
		s.drawCamoCenteredText(label, image.Rect(308, 277, 970, 345), 24, 0xff533d49)
	}
}
