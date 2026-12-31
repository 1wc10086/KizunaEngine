package session

import (
	"strconv"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/brand/systemnnn/render"
	rt "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/textlayout"
)

func (m *originalModal) inventory(state game.ScriptModal) {
	n, v, f := textlayout.Number, textlayout.Value, m.f
	p := m.p
	shop := state.Mode == rt.ModeShop
	cols := textlayout.Clamp(n(f, "itemBlockX", 4), 1, 256)
	w, h := slotSize(n(f, "itemSizeX", 80)), slotSize(n(f, "itemSizeY", 60))
	x, y := n(f, "itemPrintX", 100), n(f, "itemPrintY", 100)
	dx, dy := n(f, "itemPrintNextX", w), n(f, "itemPrintNextY", h)
	prefix, plate, cursor := "haveitemType", "ta_haveitem_plate", "ta_haveitem_cursor"
	if shop {
		prefix, plate, cursor = "shopitemType", "ta_shopitem_plate", "ta_shopitem_cursor"
	}
	count := textlayout.Clamp(n(f, "itemTypeNumber", 1), 1, 256)
	if count > 1 {
		m.tabs(prefix, count, state.Group, nil, func(i int) { m.act(game.ModalGroup, i) }, nil)
	}
	if !shop || state.Selection == 0 {
		m.navigation(state, true)
	} else {
		p.back = func() { m.act(game.ModalBack, 0) }
		p.cancel = func() bool { m.act(game.ModalBack, 0); return true }
	}
	cursorImage := m.tex(v(f, "filenameCursor", cursor))
	low := n(f, "lowCursor", 0) != 0
	nameSize := textlayout.Clamp(n(f, "itemNameFontSize", 24), 1, 256)
	nameColor := textlayout.ConfigColor(f, "itemNameFontColor", 0xffffffff)
	var selected *game.ScriptModalRow
	var boxes []render.Rect
	offset := len(p.controls)
	printNames := n(f, "itemNamePrintFlag", 0) != 0
	for i, row := range state.Rows {
		r := render.Rect{X: x + i%cols*dx, Y: y + i/cols*dy, Width: w, Height: h}
		boxes = append(boxes, r)
		control := panelControl{bounds: r, onRelease: true}
		if row.Flags&game.ModalRowEnabled != 0 && state.Selection == 0 {
			control.action = func(int, int) { m.act(game.ModalChoose, row.ID) }
		}
		p.controls = append(p.controls, control)
		m.picture(row.Asset, r.X, r.Y)
		if row.ID == state.Selection {
			selected = &row
		}
		if printNames {
			m.text(row.Label, r.X+n(f, "itemNamePrintX", 0), r.Y+n(f, "itemNamePrintY", 0), nameSize, nameColor)
			if shop {
				if price, err := strconv.Atoi(row.Detail); err == nil {
					m.number(f, "pricePoint", price, r.X+n(f, "pricePointPrintX", 50), r.Y+n(f, "pricePointPrintY", 0))
				}
				if row.Flags&game.ModalRowNew != 0 && n(f, "newMarkPrintFlag", 0) != 0 {
					m.picture(v(f, "filenameNewMark", ""), r.X+n(f, "newMarkPrintX", 0), r.Y+n(f, "newMarkPrintY", 0))
				}
				if row.Flags&game.ModalRowSoldOut != 0 && n(f, "soldOutPrintFlag", 0) != 0 {
					m.picture(v(f, "filenameSoldOut", ""), r.X+n(f, "soldOutPrintX", 0), r.Y+n(f, "soldOutPrintY", 0))
				}
			}
		}
	}
	gridParts := len(m.parts)
	if selected != nil {
		px, py := n(f, "platePrintX", 100), n(f, "platePrintY", 150)
		m.picture(v(f, "filenamePlate", plate), px, py)
		if n(f, "plateItemPrintFlag", 1) != 0 {
			m.picture(selected.Asset, px+n(f, "plateItemPrintX", 50), py+n(f, "plateItemPrintY", 50))
		}
		for i, line := range state.Text {
			m.text(line, px+n(f, "descPrintX", 300)+i*n(f, "descPrintNextX", 0), py+n(f, "descPrintY", 30)+i*n(f, "descPrintNextY", 30),
				textlayout.Clamp(n(f, "descFontSize", 24), 1, 256), textlayout.ConfigColor(f, "descColor", 0xffffffff))
		}
		if shop {
			var buy func()
			if selected.Flags&game.ModalRowPurchaseEnabled != 0 {
				id := selected.ID
				buy = func() { m.act(game.ModalConfirm, id) }
			}
			p.controls = append(p.controls, m.button(f, "Ok", "购买", render.Rect{X: px + 60, Y: py + 160, Width: 110, Height: 40}, buy),
				m.button(f, "Cancel", "取消", render.Rect{X: px + 200, Y: py + 160, Width: 110, Height: 40}, func() { m.act(game.ModalBack, 0) }))
		} else {
			p.cancel = func() bool { m.act(game.ModalBack, 0); return true }
		}
	}
	if shop {
		m.number(f, "gamePoint", state.Balance, n(f, "gamePointPrintX", 400), n(f, "gamePointPrintY", 550))
	}
	paintCursor := func(out *render.Surface) {
		i := p.hover - offset
		if state.Selection != 0 {
			i = -1
			for j, row := range state.Rows {
				if row.ID == state.Selection {
					i = j
					break
				}
			}
		}
		if i < 0 || i >= len(boxes) || state.Rows[i].Flags&game.ModalRowEnabled == 0 {
			return
		}
		r := boxes[i]
		if n(f, "useCursorPic", 0) != 0 {
			if cursorImage != nil {
				render.PaintTexture(out, cursorImage, fullTexture(cursorImage), render.Point{X: r.X, Y: r.Y}, 100)
			}
		} else {
			color := [3]int{n(f, "cursorColorR", 255), n(f, "cursorColorG", 255), n(f, "cursorColorB", 255)}
			render.PaintRectangle(out, r, color, n(f, "cursorColorA", 50))
		}
	}
	p.custom = func(out *render.Surface) {
		if low {
			paintCursor(out)
		}
		// The item detail plate sits above both the grid and its cursor.
		for i, part := range m.parts {
			if i == gridParts && !low {
				paintCursor(out)
			}
			render.PaintTextureRect(out, part.texture, part.source, part.box, 100)
		}
		if gridParts == len(m.parts) && !low {
			paintCursor(out)
		}
	}
}
