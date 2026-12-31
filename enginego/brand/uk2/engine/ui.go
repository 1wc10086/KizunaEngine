// 鼠标驱动的窗口 UI（seg014 尾部）：菜单（W8）、每条解释指令前运行的
// 点击服务、窗口移动/缩放，以及 seg042-seg044 的按键/按钮等待。
package engine

// waitAllReleased 是 sub_213D4：清掉点击事件并等到全部松开。
func (e *Engine) waitAllReleased() error {
	e.SetW(LEFT_PRESSES, 0)
	e.SetW(RIGHT_PRESSES, 0)
	for {
		if e.PressedASCII() == 0 && e.W(LEFT_HELD) == 0 && e.W(RIGHT_HELD) == 0 {
			return nil
		}
		if err := e.Idle(); err != nil {
			return err
		}
	}
}

// waitKeyOrClick 是 sub_213B6：等空格、回车或左键点击。
func (e *Engine) waitKeyOrClick() error {
	if err := e.waitAllReleased(); err != nil {
		return err
	}
	for {
		key := e.PressedASCII()
		if key == ' ' || key == '\r' || e.W(LEFT_PRESSES) != 0 {
			return nil
		}
		if err := e.Idle(); err != nil {
			return err
		}
	}
}

// waitButtonCycle 是 sub_21384。
func (e *Engine) waitButtonCycle() error {
	for e.W(RIGHT_HELD) != 0 || e.W(LEFT_HELD) != 0 {
		if err := e.Idle(); err != nil {
			return err
		}
	}
	for {
		if e.Key(ScanSpace) || e.Key(ScanReturn) ||
			e.W(RIGHT_HELD) != 0 || e.W(LEFT_HELD) != 0 {
			return nil
		}
		if err := e.Idle(); err != nil {
			return err
		}
	}
}

// menuCommand 是 sub_1B068：解析 W8 操作数并调用菜单。
func (e *Engine) menuCommand() error {
	dst, err := e.operand()
	if err != nil {
		return err
	}
	id, err := e.exprWord()
	if err != nil {
		return err
	}
	width, err := e.exprWord()
	if err != nil {
		return err
	}
	style, err := e.exprWord()
	if err != nil {
		return err
	}
	var items []FarPtr
	for {
		if len(items) >= 0x14 {
			return e.Fatal(0x0e)
		}
		item, err := e.expression()
		if err != nil {
			return err
		}
		if item == 0 {
			break
		}
		items = append(items, item)
	}
	result, err := e.menuSelect(id, width, style, items)
	if err != nil {
		return err
	}
	e.Mem.Ww(dst, result)
	for _, item := range items {
		if item != 0 {
			e.freeExpr(item)
		}
	}
	return nil
}

// menuSelect 是 sub_1AAF9(id, width, style, items)：显示菜单并等待选择。
// 返回从 1 开始的原始下标；取消时返回 0。
func (e *Engine) menuSelect(id, width, style uint16, items []FarPtr) (uint16, error) {
	list := e.Mem.Alloc(0x78)
	mapPtr := e.Mem.Alloc(0x3c)
	count := int32(0)
	for k := range items {
		item := items[k]
		a := e.Mem.Rb(item)
		b := e.Mem.Rb(ptrAdd(item, 1))
		if a == '\\' && b == '0' {
			continue
		}
		count++
		e.Mem.Wd(ptrAdd(list, (count-1)*4), item)
		e.Mem.Wd(ptrAdd(list, count*4), 0)
		items[k] = 0
		e.Mem.Ww(ptrAdd(mapPtr, (count-1)*2), uint16(k))
	}
	cx := int32(0)
	cy := int32(0)
	obj := e.objPtr(id)
	if obj != 0 {
		cx = e.osw(obj, 0x0a) / 2
		cy = e.osw(obj, 0x0c) / 16
		e.menuFree(id)
		e.setOw(obj, 0x26, 0)
	}
	rowH := int32(24)
	if style != 0 {
		rowH = 16
	}
	wCells := int32(width)
	hCells := (count*rowH + 15) / 16
	if e.W(W_28FFC) != 0 && obj != 0 {
		mx := int32(e.Sw(MOUSE_X))/8 + int32(e.Sw(W_28FFA))*2
		if e.osw(obj, 0x0a) > mx || e.osw(obj, 0x0a)+wCells*2 < mx {
			cx = mx/2 - 1
		}
		my := int32(e.Sw(W_28FF8))*16 + int32(e.Sw(MOUSE_Y))
		if e.osw(obj, 0x0c) > my || e.osw(obj, 0x0c)+hCells*16 < my {
			cy = my/16 - 1
		}
	}
	reuse := obj != 0 &&
		wCells*2 == e.osw(obj, 0x0e)-e.osw(obj, 0x0a) &&
		hCells*16 == e.osw(obj, 0x10)-e.osw(obj, 0x0c) &&
		e.ow(obj, 0x28)&objFlagVisible != 0
	if !reuse {
		styleSaved := e.W(FRAME_STYLE)
		e.SetW(FRAME_STYLE, 0x15)
		freeSaved := e.W(W_29004)
		e.SetW(W_29004, 0)
		var err error
		obj, err = e.windowDefine(cx, cy, cx+wCells, cy+hCells, 0x10, 0, id)
		if err != nil {
			return 0, err
		}
		if _, err := e.objRaise(id); err != nil {
			return 0, err
		}
		e.SetW(W_29004, freeSaved)
		e.SetW(FRAME_STYLE, styleSaved)
		f := e.ow(obj, 0x28) | objFlagVisible
		e.setOw(obj, 0x28, f)
	}
	e.SetW(W_2900C, uint16(e.osw(obj, 0x0a)/2))
	e.SetW(W_2900A, uint16(e.osw(obj, 0x0c)/16))
	e.setOd(obj, 0, contentMenu)
	bits := (style & 1) | ((e.W(W_28FCC) & 1) << 1)
	state := e.ow(obj, 0x26) | bits
	e.setOw(obj, 0x26, state)
	if style&1 != 0 {
		f := e.ow(obj, 0x28) | objFlagMenuActive
		e.setOw(obj, 0x28, f)
	}
	e.setOd(obj, 0x52, list)
	e.SetW(W_28FC6, 1)
	cursor := e.cursorShow(0)
	if _, err := e.objRedraw(-1); err != nil {
		return 0, err
	}
	e.cursorShow(cursor)
	e.SetW(W_28FC6, 0)
	for e.W(RIGHT_HELD) != 0 || e.W(LEFT_HELD) != 0 {
		if err := e.Idle(); err != nil {
			return 0, err
		}
	}
	e.SetB(WAIT_OBJECT, byte(id))
	choice := uint16(0)
	for {
		if e.W(RIGHT_HELD) != 0 {
			if e.W(TOP_OBJECT) != id {
				if _, err := e.objRaise(id); err != nil {
					return 0, err
				}
				cursor := e.cursorShow(0)
				if err := e.menuDraw(-1); err != nil {
					return 0, err
				}
				e.cursorShow(cursor)
				for e.W(RIGHT_HELD) != 0 {
					if err := e.Idle(); err != nil {
						return 0, err
					}
				}
				e.SetW(RIGHT_PRESSES, 0)
				continue
			}
			choice = 0
			break
		}
		if e.W(LEFT_HELD) != 0 {
			top := e.objAt(e.objCount() - 1)
			hit := false
			if uint16(e.ob(top, 0x2b)) == id {
				left := e.osw(obj, 0x0a)
				right := e.osw(obj, 0x0e) - 1
				mx := int32(e.Sw(MOUSE_X))
				my := int32(e.Sw(MOUSE_Y))
				if left*8 <= mx && right*8 >= mx {
					compact := e.ow(obj, 0x26)&1 != 0
					var y int32
					var span, step int32
					if compact {
						y = e.osw(obj, 0x20) + e.osw(obj, 0x0c) + 1
						span, step = 14, 16
					} else {
						y = e.osw(obj, 0x0c) + 6
						span, step = 19, 24
					}
					row := int32(0)
					for {
						if e.Mem.Rd(ptrAdd(list, row*4)) == 0 {
							break
						}
						if my >= y && y+span >= my {
							if !compact {
								cursor := e.cursorShow(0)
								bottom := y + 19
								e.Vram.frameRectLines(int(left), int(y), int(right), int(bottom))
								e.cursorShow(cursor)
								for e.W(LEFT_HELD) != 0 {
									if err := e.Idle(); err != nil {
										return 0, err
									}
								}
							}
							choice = e.Mem.Rw(ptrAdd(mapPtr, row*2)) + 1
							hit = true
							break
						}
						y += step
						row++
					}
				}
			}
			if hit {
				break
			}
			if _, err := e.mouseService(); err != nil {
				return 0, err
			}
		}
		if e.ow(obj, 0x28)&objFlagMenuActive != 0 {
			if _, err := e.mouseService(); err != nil {
				return 0, err
			}
		}
		if choice != 0 {
			break
		}
		if err := e.Idle(); err != nil {
			return 0, err
		}
	}
	e.Mem.Free(mapPtr)
	state = e.ow(obj, 0x26) | 4
	e.setOw(obj, 0x26, state)
	f := e.ow(obj, 0x28) &^ objFlagMenuActive
	e.setOw(obj, 0x28, f)
	if e.ow(obj, 0x26)&2 == 0 {
		if err := e.objClose(id, 0); err != nil {
			return 0, err
		}
	}
	e.SetB(WAIT_OBJECT, 0)
	return choice, nil
}

// menuFree 是 sub_1AFD9：释放已结束菜单的项列表。
func (e *Engine) menuFree(id uint16) {
	obj := e.objPtr(id)
	if obj == 0 || e.ow(obj, 0x26)&4 == 0 {
		return
	}
	list := e.od(obj, 0x52)
	if list != 0 {
		i := int32(0)
		for {
			item := e.Mem.Rd(ptrAdd(list, i*4))
			if item == 0 {
				break
			}
			e.Mem.Free(item)
			i++
		}
		e.Mem.Free(list)
	}
	e.setOd(obj, 0x52, 0)
	e.setOd(obj, 4, 0)
	e.setOd(obj, 0, 0)
}

// menuDraw 是 sub_1A782：绘制菜单行与悬停高亮。
func (e *Engine) menuDraw(index int32) error {
	idx := index
	obj := e.objActive(&idx)
	if obj == 0 {
		return nil
	}
	index = idx
	x1 := e.osw(obj, 0x0a)
	y1 := e.osw(obj, 0x0c)
	x2 := e.osw(obj, 0x0e)
	y2 := e.osw(obj, 0x10)
	flags := e.ow(obj, 0x28)
	id := uint16(e.ob(obj, 0x2b))
	var fx1, fx2, fy1, fy2 int32
	if flags&objFlagFrameless == 0 {
		fx1, fx2, fy1, fy2 = x1-2, x2+2, y1-16, y2+16
	} else {
		fx1, fx2, fy1, fy2 = x1, x2, y1, y2
	}
	visible := int32(0)
	for x := fx1; x < fx2; x += 2 {
		for y := fy1; y < fy2; y += 16 {
			state := e.cellState(x, y, id)
			if state == 1 || state == 2 {
				visible++
			}
		}
	}
	state := e.ow(obj, 0x26)
	hover := int32(0)
	previous := int32(0)
	if state&5 != 0 {
		previous = int32((state & 0xff) >> 3)
		if state&4 == 0 && e.objCount()-1 == idx {
			mx := int32(e.Sw(MOUSE_X)) / 8
			my := int32(e.Sw(MOUSE_Y)) &^ 0xf
			if x1 <= mx && x2 > mx && y1 <= my && y2 > my {
				hover = (my-y1)/16 + 1
			}
		}
	}
	if visible != 0 && e.W(W_28FC6) != 0 {
		list := e.od(obj, 0x52)
		if list == 0 {
			return e.Fatal(0x1a)
		}
		style := e.W(GLYPH_STYLE)
		e.SetW(GLYPH_STYLE, 0)
		e.setOw(obj, 0x22, 0)
		e.setOw(obj, 0x24, 0)
		left := x1
		right := x2 - 1
		top := y1 + 6
		bottom := top + 0x13
		e.SetW(FORCE_REDRAW, 0)
		if err := e.objClear(idx); err != nil {
			return err
		}
		compact := state&1 != 0
		row := int32(0)
		for {
			item := e.Mem.Rd(ptrAdd(list, row*4))
			if item == 0 {
				break
			}
			if !compact {
				y := e.ow(obj, 0x24) + 8
				e.setOw(obj, 0x24, y)
				x := e.ow(obj, 0x22) + 1
				e.setOw(obj, 0x22, x)
			}
			e.setOd(obj, 0x36, item)
			e.setOd(obj, 0x2e, item)
			if err := e.drawText(idx); err != nil {
				return err
			}
			e.setOd(obj, 0x36, 0)
			e.setOd(obj, 0x2e, 0)
			e.setOd(obj, 0x32, 0)
			if !compact {
				e.Vram.FrameRect(int(left), int(top), int(right), int(top), 7)
				e.Vram.FrameRect(int(left), int(top), int(left), int(bottom), 7)
				e.Vram.FrameRect(int(right), int(top), int(right), int(bottom), 0)
				e.Vram.FrameRect(int(left), int(bottom), int(right), int(bottom), 0)
				top += 24
				bottom += 24
			} else {
				top += 16
				bottom += 16
			}
			row++
		}
		e.SetW(GLYPH_STYLE, style)
		mapPtr := e.Mem.D(CELL_MAPS + (e.W(CELL_MAP_SEL)&1)*4)
		for x := fx1; x < fx2; x += 2 {
			for y := fy1; y < fy2; y += 16 {
				e.Mem.Wb(ptrAdd(mapPtr, (y/16)*40+x/2), 0xf0)
			}
		}
		hover = 0
	}
	if previous != hover && visible != 0 {
		cursor := e.cursorShow(0)
		rightCell := e.osw(obj, 0x12)/2 - 1
		if previous != 0 {
			e.invertCells(0, previous-1, rightCell, previous-1, id, 0x0f)
		}
		if hover != 0 {
			e.invertCells(0, hover-1, rightCell, hover-1, id, 0x0f)
		}
		e.cursorShow(cursor)
		if state&4 == 0 {
			newState := (e.ow(obj, 0x26) & 0xff07) + uint16(hover*8)
			e.setOw(obj, 0x26, newState)
		}
	}
	return nil
}

// hitTest 是 sub_1B2BC：给上一次左键点击分类（见 mouseService）。
func (e *Engine) hitTest() uint16 {
	col := int32(e.Sw(MOUSE_X)) / 8
	y := int32(e.Sw(MOUSE_Y))
	count := e.objCount()
	di := count
	rect := [4]int32{}
	obj := FarPtr(0)
	for di > 0 {
		obj = e.objAt(di - 1)
		flags := e.ow(obj, 0x28)
		x1, y1 := e.osw(obj, 0x0a), e.osw(obj, 0x0c)
		x2, y2 := e.osw(obj, 0x0e), e.osw(obj, 0x10)
		if flags&objFlagFrameless == 0 {
			x1 -= 2
			x2 += 2
			y1 -= 16
			y2 += 16
		} else if flags&objFlagInsetHit != 0 {
			x1 += 2
			x2 -= 2
			y1 += 16
			y2 -= 16
		}
		rect = [4]int32{x1, y1, x2, y2}
		if flags&objFlagVisible != 0 && col >= x1 && col < x2 && y >= y1 && y < y2 {
			break
		}
		di--
	}
	if e.W(W_2901A) != 0 && di != count {
		di = 0
	}
	if di == 0 {
		return 0
	}
	e.SetW(W_29018, uint16(di-1))
	x1, top, x2, bottom := rect[0], rect[1], rect[2], rect[3]
	chip := uint16(e.ob(obj, 0x2a))
	gadgets := e.ob(obj, 0x2d)
	id := uint16(e.ob(obj, 0x2b))
	chips := e.Mem.D(WIN_CHIPS)
	press := func(x, yy int32, index uint16) {
		cursor := e.W(CURSOR_SHOWN)
		e.drawChip(x, yy, chips, index, 1, id)
		e.cursorShow(cursor)
	}
	if top <= y && top+16 >= y && x2-2 > col && x2-4 <= col && gadgets&1 != 0 {
		press(x2-4, top, chip+0x0f)
		return 1
	}
	if top <= y && top+16 >= y {
		if x1+2 <= col && x1+10 >= col {
			if gadgets&0x10 != 0 {
				return 2
			}
			return 0
		}
		if di == count {
			return 0
		}
		return 9
	}
	if bottom >= y && bottom-16 <= y && x2-2 > col && x2-4 <= col && gadgets&2 != 0 {
		press(x2-4, bottom-16, chip+0x14)
		return 3
	}
	if count-1 == int32(e.W(W_29018)) {
		bottomRow := bottom >= y && bottom-16 <= y
		arrows := []struct {
			hi, lo int32
			bit    byte
			index  uint16
			code   uint16
		}{
			{x2 - 4, x2 - 6, 4, 0x13, 5},
			{x2 - 6, x2 - 8, 4, 0x12, 6},
			{x2 - 8, x2 - 10, 8, 0x11, 7},
			{x2 - 10, x2 - 12, 8, 0x10, 8},
		}
		found := false
		hitX := int32(0)
		hitIndex := uint16(0)
		hitCode := uint16(0)
		for _, arrow := range arrows {
			if bottomRow && arrow.hi > col && arrow.lo <= col && gadgets&arrow.bit != 0 {
				found = true
				hitX, hitIndex, hitCode = arrow.lo, arrow.index, arrow.code
			}
		}
		if found {
			press(hitX, bottom-16, chip+hitIndex)
			return hitCode
		}
		return 4
	}
	return 9
}

// mouseService 是 sub_1B115：处理窗口点击（关闭框、拖动、缩放、滚动箭头、
// 文本翻页）。每条指令前调用。
func (e *Engine) mouseService() (uint16, error) {
	if e.objCount() > 0 {
		top := e.objAt(e.objCount() - 1)
		if e.ow(top, 0x28)&0x101 == 0x101 {
			if err := e.objDrawContent(-1); err != nil {
				return 0, err
			}
		}
	}
	result := uint16(0)
	if e.W(LEFT_PRESSES) != 0 {
		si := e.hitTest()
		result = si
		obj := e.objAt(int32(e.W(W_29018)))
		wait := uint16(e.B(WAIT_OBJECT))
		switch {
		case (si == 0 || si == 4 || si == 9) && (si != 9 || wait != 0):
			if wait != 0 {
				target := e.objPtr(wait)
				if wait != e.W(TOP_OBJECT) || e.ow(target, 0x28)&objFlagVisible == 0 {
					si = 1
					if _, err := e.objRaise(wait); err != nil {
						return 0, err
					}
				} else if e.od(target, 0x52) == 0 {
					si = 1
					if e.W(TEXT_DONE) != 0 {
						e.SetB(WAIT_OBJECT, 0)
						e.SetB(WAIT_FLAG, 0)
					} else {
						cursor := e.cursorShow(0)
						if _, err := e.textScrollRequest(5); err != nil {
							return 0, err
						}
						e.cursorShow(cursor)
					}
				} else {
					si = 0
				}
			} else {
				si = 0
			}
		case si == 9:
			id := uint16(e.ob(obj, 0x2b))
			if id != e.W(TOP_OBJECT) {
				if _, err := e.objRaise(id); err != nil {
					return 0, err
				}
			}
		case si == 1:
			id := uint16(e.ob(obj, 0x2b))
			if err := e.objClose(id, 0); err != nil {
				return 0, err
			}
		case si == 2 || si == 3:
			index := int32(e.W(W_29018))
			if err := e.windowDrag(si, index); err != nil {
				return 0, err
			}
		case si >= 5 && si <= 8:
			direction := si
			si = 0
			for {
				if si == 0 {
					var err error
					si, err = e.textScrollRequest(direction)
					if err != nil {
						return 0, err
					}
				}
				if e.W(LEFT_HELD) == 0 {
					break
				}
				if err := e.Idle(); err != nil {
					return 0, err
				}
			}
			cursor := e.cursorShow(0)
			if err := e.objDrawFrame(-1); err != nil {
				return 0, err
			}
			e.cursorShow(cursor)
		}
		if si != 0 {
			for e.W(LEFT_HELD) != 0 {
				if err := e.Idle(); err != nil {
					return 0, err
				}
			}
		}
	}
	if result != 0 {
		e.SetW(W_28FFE, result)
	}
	e.SetW(LEFT_PRESSES, 0)
	return result, nil
}

// windowDrag 是 sub_1B60E(mode, index)：交互式窗口移动（2）/缩放（3）。
func (e *Engine) windowDrag(mode uint16, index int32) error {
	if index == -1 {
		index = e.objCount() - 1
	}
	if index < 0 || index >= e.objCount() {
		return nil
	}
	obj := e.objAt(index)
	snap := e.Mem.ReadBytes(obj, OBJ_SIZE)
	sw := func(at int) int32 {
		return int32(int16(uint16(snap[at]) | uint16(snap[at+1])<<8))
	}
	flags := uint16(sw(0x28))
	id := uint16(snap[0x2b])
	if flags&objFlagResizable != 0 && mode == 3 {
		if sw(0x12) == sw(0x1a) {
			e.setOsw(obj, 0x0e, sw(0x0a)+sw(0x16))
			e.setOsw(obj, 0x10, sw(0x0c)+sw(0x18))
		} else {
			e.setOsw(obj, 0x0e, sw(0x0a)+sw(0x1a))
			e.setOsw(obj, 0x10, sw(0x0c)+sw(0x1c))
			if flags&objFlagFreePosition != 0 {
				if e.osw(obj, 0x0e) > 0x4e {
					x := e.osw(obj, 0x0a) - (e.osw(obj, 0x0e) - 0x4e)
					e.setOsw(obj, 0x0a, x)
				}
				if sw(0x0a) < 2 {
					e.setOw(obj, 0x0a, 2)
				}
				if e.osw(obj, 0x10) > 0x180 {
					y := e.osw(obj, 0x0c) - (e.osw(obj, 0x10) - 0x180)
					e.setOsw(obj, 0x0c, y)
				}
				if sw(0x0c) < 0x10 {
					e.setOw(obj, 0x0c, 0x10)
				}
			}
		}
		if id != e.W(TOP_OBJECT) {
			if _, err := e.objRaise(id); err != nil {
				return err
			}
		} else {
			e.computeOwners()
			if _, err := e.objRedraw(-1); err != nil {
				return err
			}
		}
		return nil
	}
	cursor := e.cursorShow(0)
	left := sw(0x0a) * 8
	right := sw(0x0e) * 8
	top := sw(0x0c)
	bottom := sw(0x10)
	startMouse := [2]int32{int32(e.Sw(MOUSE_X)), int32(e.Sw(MOUSE_Y))}
	if flags&objFlagFrameless == 0 {
		left -= 16
		right += 16
		top -= 16
		bottom += 16
	}
	e.Vram.XorOutline(int(left), int(top), int(right-1), int(bottom-1))
	limits := [4]uint16{e.W(MOUSE_MIN_X), e.W(MOUSE_MAX_X), e.W(MOUSE_MIN_Y), e.W(MOUSE_MAX_Y)}
	var holdW, holdH int32
	if mode == 2 {
		mx := int32(e.Sw(MOUSE_X))
		my := int32(e.Sw(MOUSE_Y))
		if flags&objFlagFreePosition != 0 {
			lc := left / 8
			left = lc
			e.SetW(MOUSE_MIN_X, uint16(mx-(lc+6)*8))
			e.SetW(MOUSE_MIN_Y, uint16(my-top))
			e.SetW(MOUSE_MAX_X, uint16(0x27f-((lc+4)*8-mx)))
			e.SetW(MOUSE_MAX_Y, uint16(0x18f-(top+16-my)))
			left = lc * 8
		} else {
			e.SetW(MOUSE_MIN_X, uint16(mx-left))
			e.SetW(MOUSE_MIN_Y, uint16(my-top))
			e.SetW(MOUSE_MAX_X, uint16(0x27f-(right-mx)))
			e.SetW(MOUSE_MAX_Y, uint16(0x18f-(bottom-my)))
		}
	} else {
		holdW = right - int32(e.Sw(MOUSE_X)) + 1
		holdH = bottom - int32(e.Sw(MOUSE_Y)) + 1
		e.SetW(MOUSE_MIN_X, uint16(left+sw(0x16)*8+0x20-holdW))
		e.SetW(MOUSE_MIN_Y, uint16(top+sw(0x18)+0x20-holdH))
		e.SetW(MOUSE_MAX_X, uint16(left+sw(0x1a)*8+0x20-holdW))
		e.SetW(MOUSE_MAX_Y, uint16(top+sw(0x1c)+0x20-holdH))
	}
	if e.Sw(MOUSE_MIN_X) < 0 {
		e.SetW(MOUSE_MIN_X, 0)
	}
	if 0x27f-holdW < int32(e.Sw(MOUSE_MAX_X)) {
		e.SetW(MOUSE_MAX_X, uint16(0x27f-holdW))
	}
	if e.Sw(MOUSE_MIN_Y) < 0 {
		e.SetW(MOUSE_MIN_Y, 0)
	}
	if 0x18f-holdH < int32(e.Sw(MOUSE_MAX_Y)) {
		e.SetW(MOUSE_MAX_Y, uint16(0x18f-holdH))
	}
	if e.Sw(MOUSE_MAX_X) < e.Sw(MOUSE_MIN_X) {
		e.SetW(MOUSE_MAX_X, e.W(MOUSE_MIN_X))
	}
	if e.Sw(MOUSE_MAX_Y) < e.Sw(MOUSE_MIN_Y) {
		e.SetW(MOUSE_MAX_Y, e.W(MOUSE_MIN_Y))
	}
	last := startMouse
	for {
		now := [2]int32{int32(e.Sw(MOUSE_X)), int32(e.Sw(MOUSE_Y))}
		if e.W(RIGHT_HELD) != 0 || e.W(LEFT_HELD) == 0 {
			break
		}
		if now != last {
			dx, dy := now[0]-last[0], now[1]-last[1]
			e.Vram.XorOutline(int(left), int(top), int(right-1), int(bottom-1))
			right += dx
			bottom += dy
			if mode == 2 {
				left += dx
				top += dy
			}
			e.Vram.XorOutline(int(left), int(top), int(right-1), int(bottom-1))
			last = now
		}
		if err := e.Idle(); err != nil {
			return err
		}
	}
	e.Vram.XorOutline(int(left), int(top), int(right-1), int(bottom-1))
	left += 8
	right += 8
	top += 8
	bottom += 8
	left = (left / 8) &^ 1
	right = (right / 8) &^ 1
	top = top &^ 0xf
	bottom = bottom &^ 0xf
	e.SetW(MOUSE_MIN_X, limits[0])
	e.SetW(MOUSE_MAX_X, limits[1])
	e.SetW(MOUSE_MIN_Y, limits[2])
	e.SetW(MOUSE_MAX_Y, limits[3])
	finishCompose := true
	if mode == 2 {
		if e.osw(obj, 0x0a) == left && e.osw(obj, 0x0c) == top {
			if _, err := e.objRaise(id); err != nil {
				return err
			}
			finishCompose = false
		} else {
			clampedLeft := min(left, 0x4e)
			clampedTop := min(top, 0x180)
			e.setOsw(obj, 0x0a, clampedLeft)
			e.setOsw(obj, 0x0c, clampedTop)
			e.setOsw(obj, 0x0e, clampedLeft+sw(0x12))
			e.setOsw(obj, 0x10, clampedTop+sw(0x14))
			if e.ow(obj, 0x28)&objFlagFrameless == 0 {
				for _, d := range []struct {
					off   int32
					delta int32
				}{{0x0a, 2}, {0x0e, 2}, {0x0c, 16}, {0x10, 16}} {
					v := e.osw(obj, d.off) + d.delta
					e.setOsw(obj, d.off, v)
				}
			}
		}
	}
	if mode == 3 && finishCompose {
		w := right - left - 4
		h := bottom - top - 0x20
		if e.osw(obj, 0x12) == w && e.osw(obj, 0x14) == h {
			raised, err := e.objRaise(id)
			if err != nil {
				return err
			}
			if raised == 0 {
				if err := e.objDrawFrame(-1); err != nil {
					return err
				}
			}
			e.cursorShow(cursor)
			return nil
		}
		e.setOsw(obj, 0x12, w)
		e.setOsw(obj, 0x0e, left+w+2)
		e.setOsw(obj, 0x14, h)
		e.setOsw(obj, 0x10, top+h+16)
		mapPtr := e.od(obj, 0x4e)
		if mapPtr != 0 {
			cols := (w - 4) / 2
			if e.osw(obj, 0x22)+cols >= int32(int16(e.Mem.Rw(mapPtr))) {
				v := int32(int16(e.Mem.Rw(mapPtr))) - cols
				e.setOsw(obj, 0x22, v)
			}
			rows := (h - 0x20) / 16
			if e.osw(obj, 0x24)+rows >= int32(int16(e.Mem.Rw(ptrAdd(mapPtr, 2)))) {
				v := int32(int16(e.Mem.Rw(ptrAdd(mapPtr, 2)))) - rows
				e.setOsw(obj, 0x24, v)
			}
			if uint16(sw(0x28))&objFlagNoFree == 0 {
				player := e.Mem.D(PLAYER)
				if player != 0 &&
					e.Mem.Rb(ptrAdd(mapPtr, 0x27)) == e.Mem.Rb(ptrAdd(player, 0x0c)) {
					px := e.Mem.Rw(player)
					py := e.Mem.Rw(ptrAdd(player, 2))
					e.mapCenterView(obj, px, py)
				}
			}
		}
		if e.od(obj, 0x5a) != 0 {
			if e.osw(obj, 0x22)*2+w >= sw(0x1a) {
				v := max((sw(0x1a)-w)/2, int32(0))
				e.setOsw(obj, 0x22, v)
			}
			if e.osw(obj, 0x24)*16+h >= sw(0x1c) {
				v := max((sw(0x1c)-h)/16, int32(0))
				e.setOsw(obj, 0x24, v)
			}
		}
	}
	if finishCompose {
		cancelled := e.W(RIGHT_HELD) != 0
		if cancelled {
			for i := e.objCount() - 2; i >= 0; i-- {
				e.objSwap(i, i+1)
			}
		} else {
			for i := index; e.objCount()-1 > i; i++ {
				e.objSwap(i, i+1)
			}
		}
		below := e.objCount() - 2
		if err := e.objDrawGadgets(below); err != nil {
			return err
		}
		e.SetW(W_27152, 0)
		cancelledFlag := uint16(0)
		if cancelled {
			cancelledFlag = 1
		}
		if err := e.compose(cancelledFlag); err != nil {
			return err
		}
	}
	e.cursorShow(cursor)
	return nil
}

// frameRectLines 是菜单行被点击时画的按下态轮廓。
func (v *Vram) frameRectLines(left, top, right, bottom int) {
	v.FrameRect(left, top, right, top, 0)
	v.FrameRect(left, top, left, bottom, 0)
	v.FrameRect(right, top, right, bottom, 7)
	v.FrameRect(left, bottom, right, bottom, 7)
}
