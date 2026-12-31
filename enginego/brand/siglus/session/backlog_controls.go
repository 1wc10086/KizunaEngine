// SPDX-License-Identifier: MPL-2.0

package session

import (
	"fmt"
	"image"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
)

type backlogControl struct {
	art   stage.SystemOverlayItem
	sound int32
}

type backlogControls struct {
	close, up, down, slider, voice, load backlogControl
	extra [4]backlogControl
	sliderBottom                  int
	sliderHeld                    bool
	visible                       []stage.SystemOverlayItem
}

func (h *hostBridge) loadBacklogControls(screen image.Rectangle) {
	v := &h.backlogView
	cfg := h.s.gameexe
	if cfg == nil || h.s.stage == nil {
		return
	}
	load := func(key string, x, y int, relative bool) backlogControl {
		file, _ := cfg.GetUnquoted(key + ".FILE")
		pos := [2]int{x, y}
		backlogTuple(cfg, key+".POS", pos[:])
		at := image.Pt(pos[0], pos[1])
		if !relative {
			at = at.Add(v.bounds.Min)
		}
		action := cfgInt(cfg, key+".ACTION", 0)
		pattern := h.PatternFor(int32(action), 0).RepPatNo
		asset := h.s.stage.LoadSystemOverlayImage(file, pattern)
		if (stage.SystemOverlayItem{Image: asset}).Bounds().Empty() && pattern != 0 {
			asset = h.s.stage.LoadSystemOverlayImage(file, 0)
		}
		return backlogControl{
			art: stage.SystemOverlayItem{Image: asset, Position: at, Clip: screen},
			sound: int32(cfgInt(cfg, key+".SE", -1)),
		}
	}
	c := &v.controls
	c.close = load("MSGBK_ITEM.CLOSE_BTN", 0, 0, false)
	c.up = load("MSGBK_ITEM.MSG_UP_BTN", 0, 0, false)
	c.down = load("MSGBK_ITEM.MSG_DOWN_BTN", 0, 0, false)
	c.slider = load("MSGBK_ITEM.SLIDER", 0, 0, false)
	c.voice = load("MSGBK_ITEM.KOE_BTN", -20, -10, true)
	c.load = load("MSGBK_ITEM.LOAD_BTN", -20, 0, true)
	for i := range c.extra {
		c.extra[i] = load(fmt.Sprintf("MSGBK_ITEM.EX_BTN_%d", i+1), 0, 0, false)
	}
	track := [3]int{}
	backlogTuple(cfg, "MSGBK_ITEM.SLIDER.POS", track[:])
	c.sliderBottom = v.bounds.Min.Y+track[2]
	if bounds := c.close.art.Bounds().Intersect(screen); !bounds.Empty() {
		v.close = bounds
		v.graphicClose = true
	}
}

func (v *backlogViewState) sliderItem() stage.SystemOverlayItem {
	item := v.controls.slider.art
	travel := max(0, v.controls.sliderBottom-item.Position.Y)
	item.Position.Y += travel*v.first/max(1, v.maxFirst())
	return item
}

func (v *backlogViewState) entryItem(control backlogControl, row int) stage.SystemOverlayItem {
	item := control.art
	item.Position = item.Position.Add(image.Pt(v.x, v.body.Min.Y+row*v.pitch))
	item.Clip = image.Rect(v.bounds.Min.X, v.body.Min.Y, v.bounds.Max.X, v.body.Max.Y)
	return item
}

func (h *hostBridge) syncBacklogControls() {
	if h.s.stage == nil {
		return
	}
	v := &h.backlogView
	c := &v.controls
	items := append(c.visible[:0], c.close.art, c.up.art, c.down.art, v.sliderItem())
	for _, extra := range c.extra {
		items = append(items, extra.art)
	}
	history := h.forms.msgbk
	for i, row := range v.visibleRows() {
		switch {
		case !row.picture.Bounds().Empty() && (i == 0 || row.pictureLine == 0):
			item := row.picture
			x := v.x
			if row.pictureAtLeft {
				x = v.bounds.Min.X
			}
			item.Position = item.Position.Add(image.Pt(x, v.body.Min.Y+(i-row.pictureLine)*v.pitch))
			item.Clip = v.body
			items = append(items, item)
		case row.startsEntry && row.slot >= 0 && history != nil:
			entry := history.history[row.slot]
			if len(entry.voices) != 0 {
				items = append(items, v.entryItem(c.voice, i))
			}
			if entry.saveAvailable {
				items = append(items, v.entryItem(c.load, i))
			}
		}
	}
	c.visible = items
	h.s.stage.SetSystemOverlayItems(items)
}

func (h *hostBridge) playBacklogClick(sound int32) {
	if sound >= 0 {
		h.seCommand(vm.ELM_SE_PLAY_BY_SE_NO, []vm.Value{vm.IntValue(int64(sound))}, false)
	}
}

func (h *hostBridge) dragBacklogSlider(y int) {
	v := &h.backlogView
	top := v.controls.slider.art.Position.Y
	if travel := v.controls.sliderBottom-top; travel > 0 {
		pos := min(travel, max(0, y-top))
		h.scrollBacklog((pos*v.maxFirst()+travel/2)/travel-v.first)
	}
}
