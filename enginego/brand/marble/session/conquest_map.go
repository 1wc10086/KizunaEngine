package session

import (
	"fmt"
	"image"
	"image/color"

	"kizuna/enginego/brand/marble/stage"
)

func (s *Session) conquestSlots() [24]execPlace {
	var slots [24]execPlace
	var counts [3]int
	var drawn [3][15]bool
	// Active scenarios are packed into the rank's eight display slots. More
	// than one scenario can share an icon, so the original keeps the earliest
	// active scenario for that icon on this visit to the map.
	for _, place := range s.world.Exec {
		rank := place.Rank - 1
		if s.reg(fmt.Sprintf("V%03d", 800+place.ID)) == 0 || counts[rank] == 8 || drawn[rank][place.Icon] {
			continue
		}
		place.Slot = counts[rank]
		slots[8*rank+place.Slot] = place
		counts[rank]++
		drawn[rank][place.Icon] = true
	}
	return slots
}

func (s *Session) conquestHit(pt image.Point, slots [24]execPlace) int {
	if pt.In(image.Rect(15, 10, 184, 57)) {
		return execStatusID
	}
	if s.reg("F026") == 0 {
		if pt.In(image.Rect(315, 290, 484, 327)) {
			return execQuitID
		}
		if pt.In(image.Rect(432, 500, 538, 594)) {
			return execSummonID
		}
	}
	img, err := s.render.Image("MAP_COLOR")
	if err != nil || !pt.In(img.Bounds()) {
		return 0
	}
	c := color.NRGBAModel.Convert(img.At(pt.X, pt.Y)).(color.NRGBA)
	// L00461E74 reads the logical RGB value from the marker sheet. Only
	// exact matches of the original 24 colors are buttons.
	for rank, channel := range [...]uint8{c.R, c.G, c.B} {
		other := [...][2]uint8{{c.G, c.B}, {c.R, c.B}, {c.R, c.G}}[rank]
		if channel < 0x11 || (255-int(channel))%34 != 0 || other[0] != 0 || other[1] != 0 {
			continue
		}
		i := 8*rank + (255-int(channel))/34
		if slots[i].ID != 0 {
			return i + 1
		}
	}
	return 0
}

func (s *Session) clickConquestMap(pt image.Point) error {
	if s.ui.variant != 0 {
		s.ui.variant = 0
		s.dirty()
		return nil
	}
	slots := s.conquestSlots()
	id := s.conquestHit(pt, slots)
	var target string
	switch id {
	case 0:
		return nil
	case execStatusID:
		s.ui.variant = 1
		s.dirty()
		return nil
	case execQuitID:
		target = "evBP1502"
	case execSummonID:
		target = "evBP1501"
	default:
		target = slots[id-1].Call
	}
	if err := s.vm.Call(target); err != nil {
		return err
	}
	s.dismissPanel()
	return nil
}

func (s *Session) paintConquestMap(f *stage.Frame, pt image.Point) {
	f.Text = nil
	if s.ui.variant != 0 {
		f.Scene.Background("STAT_BASE")
		s.paintConquestStatus(f)
		return
	}
	f.Scene.Background("MAP_BASE")
	s.paintConquestStatus(f)
	slots := s.conquestSlots()
	active := s.conquestHit(pt, slots)
	for i, slot := range slots {
		if slot.ID == 0 {
			continue
		}
		s.paintConquestIcon(f, slot.Icon, execSlotAt(slot.Rank, slot.Slot), active == i+1)
	}
	for _, item := range execFixed {
		if item.ID == execStatusID || s.reg("F026") == 0 {
			s.paintConquestIcon(f, item.Icon, image.Pt(item.X, item.Y), active == item.ID)
		}
	}
}

func (s *Session) paintConquestIcon(f *stage.Frame, icon int, at image.Point, hover bool) {
	state := 1
	if hover {
		state = 2
	}
	s.paintCoveredSheet(f, fmt.Sprintf("MPI%02d%d", icon, state), at)
}
