// 窗口对象（seg005、seg006、seg016）。
//
// 对象是固定池里的 0x62 字节记录；OBJ_TABLE 是 70 个远指针的表，按后到前
// 排列，OBJ_COUNT 是存活项数。屏幕在 VRAM 第 0 页上叠加合成，背景保存在
// 第 1 页。两张 40x25 的“单元归属”图记录每个 16x16 单元属于哪个对象；
// 绘制按单元裁剪到归属者，回到背景的单元从第 1 页拷回。
//
// 记录布局（偏移）：
// +00 内容绘制例程，+04 第二个绘制例程，+08 类型字，
// +0A/+0C/+0E/+10 内容矩形（字节列/行），
// +12/+14 内容尺寸，+16..+1C 尺寸限制，+1E/+20 文本原点，
// +22/+24 文本光标或地图滚动，+26 菜单状态，+28 标志，
// +2A 边框图块基号，+2B id，+2C 标题样式，+2D 边框小部件，
// +2E/+32/+36 文本缓冲/页首/页尾，+3A 名字，
// +4E 地图，+52 菜单项，+56 图像缓冲，+5A 图块缓冲。
package engine

// OBJ_SIZE 是一个对象记录的字节数。
const OBJ_SIZE = 0x62

// MAX_OBJECTS 是对象池容量。
const MAX_OBJECTS = 70

// 对象标志（记录 +28）。
const (
	objFlagVisible      uint16 = 0x01
	objFlagHiddenDraw   uint16 = 0x02
	objFlagOwnImage     uint16 = 0x04
	objFlagNoFree       uint16 = 0x08
	objFlagOwnText      uint16 = 0x10
	objFlagFrameless    uint16 = 0x20
	objFlagResizable    uint16 = 0x40
	objFlagFreePosition uint16 = 0x80
	objFlagMenuActive   uint16 = 0x100
	objFlagInsetHit     uint16 = 0x200
)

// 存在记录 +00 的内容绘制例程（原版存的是远代码指针）。
const (
	contentChipView FarPtr = 0xF0000001 // sub_1C9E4 (F1)
	contentMapView  FarPtr = 0xF0000002 // seg015:1A55 (F5)
	contentImage    FarPtr = 0xF0000003 // sub_1E76B (W6)
	contentMenu     FarPtr = 0xF0000004 // sub_1A782 (W8)
)

// contentCode 把远代码指针换算成例程编号。
func contentCode(value FarPtr) FarPtr {
	return value - far(0xF000, 0)
}

// ---- 记录访问 ----

// ow 读对象记录里的字。
func (e *Engine) ow(obj FarPtr, off int32) uint16 {
	return e.Mem.Rw(ptrAdd(obj, off))
}

// osw 读对象记录里的有符号字。
func (e *Engine) osw(obj FarPtr, off int32) int32 {
	return int32(int16(e.Mem.Rw(ptrAdd(obj, off))))
}

// setOw 写对象记录里的字。
func (e *Engine) setOw(obj FarPtr, off int32, value uint16) {
	e.Mem.Ww(ptrAdd(obj, off), value)
}

// setOsw 写对象记录里的有符号字。
func (e *Engine) setOsw(obj FarPtr, off int32, value int32) {
	e.Mem.Ww(ptrAdd(obj, off), uint16(value))
}

// ob 读对象记录里的字节。
func (e *Engine) ob(obj FarPtr, off int32) byte {
	return e.Mem.Rb(ptrAdd(obj, off))
}

// setOb 写对象记录里的字节。
func (e *Engine) setOb(obj FarPtr, off int32, value byte) {
	e.Mem.Wb(ptrAdd(obj, off), value)
}

// od 读对象记录里的远指针。
func (e *Engine) od(obj FarPtr, off int32) FarPtr {
	return e.Mem.Rd(ptrAdd(obj, off))
}

// setOd 写对象记录里的远指针。
func (e *Engine) setOd(obj FarPtr, off int32, value FarPtr) {
	e.Mem.Wd(ptrAdd(obj, off), value)
}

// objCount 是存活对象数。
func (e *Engine) objCount() int32 {
	return int32(e.Sw(OBJ_COUNT))
}

func (e *Engine) setObjCount(count int32) {
	e.SetW(OBJ_COUNT, uint16(count))
}

// objAt 返回表里第 index 个对象的远指针。
func (e *Engine) objAt(index int32) FarPtr {
	table := e.Mem.D(OBJ_TABLE)
	return e.Mem.Rd(ptrAdd(table, index*4))
}

// objSwap 是两个相邻表项上的 sub_20D33。
func (e *Engine) objSwap(a, b int32) {
	table := e.Mem.D(OBJ_TABLE)
	e.Mem.Memswap(ptrAdd(table, a*4), ptrAdd(table, b*4), 4)
}

// objIndex 是 sub_1E70B：对象 id 在表里的下标，找不到为 -1。
func (e *Engine) objIndex(id uint16) int32 {
	for index := int32(0); index < e.objCount(); index++ {
		if uint16(e.ob(e.objAt(index), 0x2b)) == id {
			return index
		}
	}
	return -1
}

// objPtr 是 sub_1E73F。
func (e *Engine) objPtr(id uint16) FarPtr {
	index := e.objIndex(id)
	if index == -1 {
		return 0
	}
	return e.objAt(index)
}

// objActive 是 sub_1F505：index 处的可见对象（负数表示最上层）。
func (e *Engine) objActive(index *int32) FarPtr {
	count := e.objCount()
	if count == 0 {
		return 0
	}
	if *index < 0 {
		*index = count - 1
	}
	if *index >= count {
		return 0
	}
	obj := e.objAt(*index)
	if e.ow(obj, 0x28)&objFlagVisible == 0 {
		return 0
	}
	return obj
}

// ---- 单元归属 ----

// cellMap 返回第 which 张单元归属图。
func (e *Engine) cellMap(which uint16) FarPtr {
	return e.Mem.D(CELL_MAPS + (which&1)*4)
}

// cellState 是 sub_16A40(x, y, owner)：4 = 屏幕外，2 = 背景，
// 0 = 别的对象，3 = 未变，1 = 新归属。
func (e *Engine) cellState(x, y int32, owner uint16) uint16 {
	cx := uint16(x) / 2
	cy := uint16(y) / 16
	if cx > 0x27 || cy > 0x18 {
		return 4
	}
	cell := int32(cy)*40 + int32(cx)
	sel := e.W(CELL_MAP_SEL)
	now := uint16(e.Mem.Rb(ptrAdd(e.cellMap(sel^1), cell)))
	before := uint16(e.Mem.Rb(ptrAdd(e.cellMap(sel), cell)))
	switch {
	case now == 0xf0:
		return 2
	case now != owner:
		return 0
	case now == before:
		return 3
	}
	return 1
}

// drawChip 是 sub_16AC9(x, y, buf, index, mode, owner)：单元属于 owner 时
// 画一个图块。
func (e *Engine) drawChip(x, y int32, buf FarPtr, index, mode, owner uint16) bool {
	state := e.cellState(x, y, owner)
	if state == 4 || (state == 3 && e.W(FORCE_REDRAW) != 0) || state == 0 {
		return false
	}
	if mode >= 1 && mode <= 3 {
		e.cellPut(uint16(x), uint16(y), buf, index, mode)
	}
	return true
}

// computeOwners 是 sub_1DF70：把单元归属重新算进另一张图。
func (e *Engine) computeOwners() {
	sel := e.W(CELL_MAP_SEL)
	mapPtr := e.cellMap(sel)
	e.SetW(CELL_MAP_SEL, sel^1)
	e.Mem.Memset(mapPtr, 0xf0, 1000)
	for index := int32(0); index < e.objCount(); index++ {
		obj := e.objAt(index)
		flags := e.ow(obj, 0x28)
		if flags&objFlagVisible == 0 {
			continue
		}
		x1 := e.osw(obj, 0x0a) / 2
		x2 := e.osw(obj, 0x0e) / 2
		y1 := e.osw(obj, 0x0c) / 16
		y2 := e.osw(obj, 0x10) / 16
		if flags&objFlagFrameless == 0 {
			x1--
			x2++
			y1--
			y2++
		}
		x1 = max(x1, 0)
		x2 = min(x2, 40)
		y1 = max(y1, 0)
		y2 = min(y2, 25)
		id := e.ob(obj, 0x2b)
		for cy := y1; cy < y2; cy++ {
			for cx := x1; cx < x2; cx++ {
				e.Mem.Wb(ptrAdd(mapPtr, cy*40+cx), id)
			}
		}
	}
}

// markBackgroundDirty 是 sub_1EB40(x1, y1, x2, y2)：把当前图里矩形内的
// 背景单元标成脏（F1）。
func (e *Engine) markBackgroundDirty(x1, y1, x2, y2 int32) {
	mapPtr := e.cellMap(e.W(CELL_MAP_SEL) ^ 1)
	for cy := int32(0); cy < 25; cy++ {
		if !(y1 <= cy && cy <= y2) {
			continue
		}
		for cx := int32(0); cx < 40; cx++ {
			if x1 <= cx && cx <= x2 {
				p := ptrAdd(mapPtr, cy*40+cx)
				if e.Mem.Rb(p) == 0xf0 {
					e.Mem.Wb(p, 0xf1)
				}
			}
		}
	}
}

// compose 是 sub_16455(mode)：重画所有窗口，并把露出的单元从背景页恢复。
func (e *Engine) compose(mode uint16) error {
	e.computeOwners()
	force := uint16(0)
	if mode != 1 {
		force = 1
	}
	e.SetW(FORCE_REDRAW, force)
	cursor := e.cursorShow(0)
	count := e.objCount()
	index := int32(0)
	for index < e.objCount() {
		obj := e.objAt(index)
		if e.ow(obj, 0x28)&3 == 1 {
			if mode == 0 && index == count-1 {
				e.SetW(FORCE_REDRAW, 0)
			}
			if _, err := e.objRedraw(index); err != nil {
				return err
			}
		}
		index++
	}
	e.SetW(FORCE_REDRAW, 0)
	display := e.W(DISPLAY_PAGE)
	back := int(display^1) & 1
	front := int(display) & 1
	sel := e.W(CELL_MAP_SEL)
	before := e.cellMap(sel)
	now := e.cellMap(sel ^ 1)
	for cell := int32(0); cell < 1000; cell++ {
		n := e.Mem.Rb(ptrAdd(now, cell))
		if n == 0xf0 && n != e.Mem.Rb(ptrAdd(before, cell)) {
			x := int(cell%40) * 2
			y := int(cell/40) * 16
			for plane := 0; plane < 4; plane++ {
				for row := 0; row < 16; row++ {
					at := (y+row)*80 + x
					for k := 0; k < 2; k++ {
						value := e.Vram.GetPage(back, plane, at+k)
						e.Vram.SetPage(front, plane, at+k, value)
					}
				}
			}
		}
	}
	e.setPages(display, display)
	e.cursorShow(cursor)
	top := e.objAt(e.objCount() - 1)
	id := uint16(0)
	if e.objCount() > 0 {
		id = uint16(e.ob(top, 0x2b))
	}
	e.SetW(TOP_OBJECT, id)
	return nil
}

// ---- 绘制 ----

// objRedraw 是 sub_15E4B。
func (e *Engine) objRedraw(index int32) (bool, error) {
	i := index
	if e.objActive(&i) != 0 {
		e.SetW(W_28FC6, 1)
		if err := e.objDrawFrame(i); err != nil {
			return false, err
		}
		if err := e.objDrawContent(i); err != nil {
			return false, err
		}
		e.SetW(W_28FC6, 0)
	}
	return true, nil
}

// objDrawContent 是 sub_15E82：绘制文本与内容例程。
func (e *Engine) objDrawContent(index int32) error {
	i := index
	obj := e.objActive(&i)
	if obj == 0 {
		return nil
	}
	index = i
	if e.od(obj, 0x2e) != 0 {
		e.SetW(TEXT_DONE, 0)
		start := e.od(obj, 0x32)
		e.setOd(obj, 0x36, start)
		if err := e.objClear(index); err != nil {
			return err
		}
		if err := e.drawText(index); err != nil {
			return err
		}
	}
	first := e.od(obj, 0)
	if first != 0 {
		if err := e.callContent(first, index); err != nil {
			return err
		}
	}
	second := e.od(obj, 4)
	if second != 0 {
		if err := e.callContent(second, index); err != nil {
			return err
		}
	}
	if e.od(obj, 0) == 0 && e.od(obj, 4) == 0 && e.od(obj, 0x2e) == 0 {
		if err := e.objClear(index); err != nil {
			return err
		}
	}
	return nil
}

// callContent 调用记录里存的内容例程。
func (e *Engine) callContent(routine FarPtr, index int32) error {
	switch routine {
	case contentChipView:
		return e.chipViewDraw(index)
	case contentMapView:
		return e.mapViewDraw(index)
	case contentImage:
		return e.imageWindowDraw(index)
	case contentMenu:
		return e.menuDraw(index)
	}
	return nil
}

// objClear 是 sub_17583：用边框中央图块填满内容区，并复位文本光标。
func (e *Engine) objClear(index int32) error {
	i := index
	obj := e.objActive(&i)
	if obj == 0 {
		return nil
	}
	index = i
	flags := e.ow(obj, 0x28)
	if flags&objFlagFrameless == 0 {
		cursor := e.W(CURSOR_SHOWN)
		chip := uint16(e.ob(obj, 0x2a)) + 4
		owner := uint16(e.ob(obj, 0x2b))
		chips := e.Mem.D(WIN_CHIPS)
		y := e.osw(obj, 0x0c) + e.osw(obj, 0x20)
		for y < e.osw(obj, 0x10) {
			x := e.osw(obj, 0x0a) + e.osw(obj, 0x1e)
			for x < e.osw(obj, 0x0e) {
				e.drawChip(x, y, chips, chip, 2, owner)
				x += 2
			}
			y += 16
		}
		e.cursorShow(cursor)
		ox, oy := e.ow(obj, 0x1e), e.ow(obj, 0x20)
		e.setOw(obj, 0x22, ox)
		e.setOw(obj, 0x24, oy)
	}
	return nil
}

// objDrawFrame 是 sub_15F2D：把窗口钳制在屏幕内并画边框。
func (e *Engine) objDrawFrame(index int32) error {
	i := index
	obj := e.objActive(&i)
	if obj == 0 {
		return nil
	}
	index = i
	flags := e.ow(obj, 0x28)
	id := uint16(e.ob(obj, 0x2b))
	if flags&objFlagFreePosition == 0 {
		clamped := false
		x1, y1 := e.osw(obj, 0x0a), e.osw(obj, 0x0c)
		w, h := e.osw(obj, 0x12), e.osw(obj, 0x14)
		var minX, minY, maxX, maxY int32
		if flags&objFlagFrameless != 0 {
			minX, minY, maxX, maxY = 0, 0, 0x50, 0x190
		} else {
			minX, minY, maxX, maxY = 2, 0x10, 0x4e, 0x180
		}
		if x1 < minX {
			x1 = minX
			clamped = true
		}
		if y1 < minY {
			y1 = minY
			clamped = true
		}
		x2 := x1 + w
		y2 := y1 + h
		if x2 > maxX {
			x2 = maxX
			clamped = true
		}
		if y2 > maxY {
			y2 = maxY
			clamped = true
		}
		x1 = x2 - w
		y1 = y2 - h
		e.setOsw(obj, 0x0a, x1)
		e.setOsw(obj, 0x0e, x2)
		e.setOsw(obj, 0x0c, y1)
		e.setOsw(obj, 0x10, y2)
		if clamped {
			if err := e.objClose(id, 0); err != nil {
				return err
			}
			if _, err := e.objRaise(id); err != nil {
				return err
			}
		}
	}
	if e.osw(obj, 0x22) < 0 {
		e.setOw(obj, 0x22, 0)
	}
	if e.osw(obj, 0x24) < 0 {
		e.setOw(obj, 0x24, 0)
	}
	if flags&objFlagFrameless != 0 {
		return nil
	}
	left := e.osw(obj, 0x0a) - 2
	top := e.osw(obj, 0x0c) - 16
	bottom := e.osw(obj, 0x10) + 16
	rightInner := e.osw(obj, 0x0e)
	cursor := e.W(CURSOR_SHOWN)
	chips := e.Mem.D(WIN_CHIPS)
	chip := uint16(e.ob(obj, 0x2a))
	y := top
	x := rightInner
	for y < bottom {
		e.drawChip(left, y, chips, chip, 2, id)
		chip++
		if y == top || bottom-16 == y {
			x = e.osw(obj, 0x0a)
			for x < e.osw(obj, 0x0e) {
				e.drawChip(x, y, chips, chip, 2, id)
				x += 2
			}
		}
		chip++
		e.drawChip(x, y, chips, chip, 2, id)
		chip++
		if y > top && bottom-32 > y {
			chip -= 3
		}
		y += 16
	}
	if err := e.objDrawGadgets(index); err != nil {
		return err
	}
	e.cursorShow(cursor)
	return nil
}

// objDrawGadgets 是 sub_15C80：标题装饰与边框小部件。
func (e *Engine) objDrawGadgets(index int32) error {
	i := index
	obj := e.objActive(&i)
	if obj == 0 || e.ow(obj, 0x28)&objFlagFrameless != 0 {
		return nil
	}
	index = i
	id := uint16(e.ob(obj, 0x2b))
	chip := uint16(e.ob(obj, 0x2c)) * 8
	if e.objCount()-1 == index {
		chip += 4
	}
	right := e.osw(obj, 0x0e) + 2
	top := e.osw(obj, 0x0c) - 16
	bottom := e.osw(obj, 0x10) + 16
	x := e.osw(obj, 0x0a)
	parts := e.Mem.D(WIN_DISP_CHIPS)
	for k := 0; k < 4; k++ {
		e.drawChip(x, top, parts, chip, 2, id)
		x += 2
		chip++
	}
	base := uint16(e.ob(obj, 0x2a))
	gadgets := e.ob(obj, 0x2d)
	chips := e.Mem.D(WIN_CHIPS)
	if gadgets&1 != 0 {
		e.drawChip(right-4, top, chips, base+9, 2, id)
	}
	if gadgets&2 != 0 {
		e.drawChip(right-4, bottom-16, chips, base+0x0e, 2, id)
	}
	if gadgets&4 != 0 {
		e.drawChip(right-8, bottom-16, chips, base+0x0c, 2, id)
		e.drawChip(right-6, bottom-16, chips, base+0x0d, 2, id)
	}
	if gadgets&8 != 0 {
		e.drawChip(right-12, bottom-16, chips, base+0x0a, 2, id)
		e.drawChip(right-10, bottom-16, chips, base+0x0b, 2, id)
	}
	return nil
}

// ---- 生命周期 ----

// objClose 是 sub_16234(id, mode)：0 隐藏、1 销毁、2 摘除。
func (e *Engine) objClose(id, mode uint16) error {
	index := e.objIndex(id)
	if index == -1 {
		return nil
	}
	obj := e.objAt(index)
	flags := e.ow(obj, 0x28)
	owns := flags&objFlagNoFree == 0
	if flags&objFlagVisible == 0 && mode == 0 {
		return nil
	}
	for e.objCount()-1 > index {
		e.objSwap(index, index+1)
		index++
	}
	if flags&objFlagOwnImage != 0 && mode != 2 && owns {
		image := e.od(obj, 0x56)
		e.Mem.Free(image)
		e.setOd(obj, 0x56, 0)
	}
	if flags&objFlagOwnText != 0 && mode != 2 && owns {
		text := e.od(obj, 0x2e)
		e.Mem.Free(text)
		e.setOd(obj, 0x2e, 0)
		e.setOd(obj, 0x32, 0)
		e.setOd(obj, 0x36, 0)
	}
	e.menuFree(id)
	wasVisible := e.ow(obj, 0x28) & objFlagVisible
	if mode == 0 {
		f := e.ow(obj, 0x28) & 0x00fe
		e.setOw(obj, 0x28, f)
	}
	if mode == 1 {
		if owns {
			for _, off := range []int32{0x5a, 0x2e, 0x56} {
				p := e.od(obj, off)
				e.Mem.Free(p)
			}
			e.freeObjMap(obj)
		}
		e.setObjCount(e.objCount() - 1)
	}
	if mode == 2 && !owns {
		e.setObjCount(e.objCount() - 1)
	}
	count := e.objCount()
	if count > 0 {
		top := e.objAt(count - 1)
		if e.ow(top, 0x28)&objFlagVisible == 0 {
			si := count - 1
			for si >= 0 {
				if e.ow(e.objAt(si), 0x28)&objFlagVisible != 0 {
					break
				}
				si--
			}
			if si >= 0 {
				table := e.Mem.D(OBJ_TABLE)
				e.Mem.Memswap(ptrAdd(table, si*4), ptrAdd(table, (count-1)*4), 4)
			}
		}
	}
	if wasVisible != 0 && e.W(W_29016) != 0 {
		saved := e.W(W_27152)
		e.SetW(W_27152, 0)
		if err := e.compose(2); err != nil {
			return err
		}
		e.SetW(W_27152, saved)
	}
	return nil
}

// objCloseAll 是 sub_16177(mode)：关闭所有对象（WD、读档、退出）。
func (e *Engine) objCloseAll(mode uint16) error {
	passesFrom := mode
	if mode == 1 {
		passesFrom = 2
	}
	saved := e.W(W_29016)
	e.SetW(W_29016, 0)
	pass := passesFrom
	for pass >= mode {
		count := e.objCount()
		ids := make([]uint16, 0, count)
		for i := int32(0); i < count; i++ {
			ids = append(ids, uint16(e.ob(e.objAt(i), 0x2b)))
		}
		for _, id := range ids {
			if err := e.objClose(id, pass); err != nil {
				return err
			}
		}
		if pass == 0 {
			break
		}
		pass--
	}
	e.SetW(W_29016, saved)
	return e.compose(0)
}

// windowCreate 是 sub_1669B(x1, y1, x2, y2, gadgets, title, id)：以 16x16
// 单元坐标创建一个（隐藏）窗口。
func (e *Engine) windowCreate(x1, y1, x2, y2 int32, gadgets, title, id uint16) (FarPtr, error) {
	if e.objCount() >= MAX_OBJECTS {
		return 0, e.Fatal(0x18)
	}
	previous := e.objIndex(id)
	if err := e.objClose(id, 1); err != nil {
		return 0, err
	}
	obj := e.objAt(e.objCount())
	e.Mem.Memset(obj, 0, OBJ_SIZE)
	e.setObjCount(e.objCount() + 1)
	x1 = int32(int16(x1 * 2))
	x2 = int32(int16(x2 * 2))
	y1 = int32(int16(y1 * 16))
	y2 = int32(int16(y2 * 16))
	if x1 > x2 || y1 > y2 {
		return 0, e.Fatal(0x16)
	}
	w := uint16(x2 - x1)
	h := uint16(y2 - y1)
	if w < 10 || w > 80 {
		w = 10
	}
	if h < 16 || h > 400 {
		h = 16
	}
	e.setOsw(obj, 0x0a, x1)
	e.setOsw(obj, 0x0c, y1)
	e.setOsw(obj, 0x0e, x1+int32(w))
	e.setOsw(obj, 0x10, y1+int32(h))
	e.setOw(obj, 0x12, w)
	e.setOw(obj, 0x14, h)
	e.setOw(obj, 0x16, 0x0a)
	e.setOw(obj, 0x18, 0x10)
	e.setOw(obj, 0x1a, 0x50)
	e.setOw(obj, 0x1c, 0x190)
	if previous == -1 {
		templates := e.Mem.D(TEMPLATES)
		for t := int32(0); t < int32(e.W(TEMPLATE_COUNT)); t++ {
			template := ptrAdd(templates, t*OBJ_SIZE)
			if uint16(e.ob(template, 0x2b)) == id {
				for off := int32(0x0a); off <= 0x1c; off += 2 {
					value := e.ow(template, off)
					e.setOw(obj, off, value)
				}
				break
			}
		}
	}
	e.setOd(obj, 0, 0)
	e.setOd(obj, 4, 0)
	e.setOw(obj, 0x1e, 0)
	e.setOw(obj, 0x20, 0)
	e.setOb(obj, 0x2a, byte(e.W(FRAME_STYLE)))
	e.setOb(obj, 0x2b, byte(id))
	e.setOw(obj, 0x28, objFlagVisible)
	e.setOb(obj, 0x2d, byte(gadgets))
	e.setOb(obj, 0x2c, byte(title))
	if e.W(W_29008) == 0 {
		f := e.ow(obj, 0x28) | objFlagFrameless
		e.setOw(obj, 0x28, f)
		g := e.ob(obj, 0x2d) & 0x11
		e.setOb(obj, 0x2d, g)
	}
	if e.W(W_29004) != 0 && e.od(obj, 0x56) == 0 {
		f := e.ow(obj, 0x28) | objFlagFreePosition
		e.setOw(obj, 0x28, f)
	}
	if e.W(W_29002) != 0 {
		f := e.ow(obj, 0x28) | objFlagResizable
		e.setOw(obj, 0x28, f)
	}
	if err := e.objClose(id, 0); err != nil {
		return 0, err
	}
	if previous != -1 && e.ow(e.objAt(previous), 0x28)&objFlagVisible != 0 {
		if _, err := e.objRaise(id); err != nil {
			return 0, err
		}
	}
	return e.objPtr(id), nil
}

// windowDefine 是 sub_1690E：W1 窗口定义（可选择相对鼠标定位）。
func (e *Engine) windowDefine(x1, y1, x2, y2 int32, gadgets, title, id uint16) (FarPtr, error) {
	w := x2 - x1
	h := y2 - y1
	if e.W(W_28FFC) != 0 {
		obj := e.objPtr(id)
		cx := (int32(e.Sw(MOUSE_X)) / 8) &^ 1
		cy := int32(e.Sw(MOUSE_Y)) &^ 0xf
		if obj != 0 {
			if e.osw(obj, 0x0c) > cy ||
				e.osw(obj, 0x10) < cy ||
				e.osw(obj, 0x0a) > cx ||
				e.osw(obj, 0x0e) < cx {
				obj = 0
			} else {
				x1 = e.osw(obj, 0x0a) / 2
				y1 = e.osw(obj, 0x0c) / 16
			}
		}
		if obj == 0 {
			cx += int32(e.Sw(W_28FFA)) * 2
			cy += int32(e.Sw(W_28FF8)) * 16
			x1 = max(cx/2, 0)
			y1 = max(cy/16, 0)
		}
	}
	return e.windowCreate(x1, y1, x1+w, y1+h, gadgets, title, id)
}

// windowDefault 是 sub_16A0E：默认文本窗口。
func (e *Engine) windowDefault(id uint16) (FarPtr, error) {
	obj, err := e.windowDefine(10, 3, 30, 15, 0x17, 0, id)
	if err != nil {
		return 0, err
	}
	if _, err := e.objRaise(id); err != nil {
		return 0, err
	}
	return obj, nil
}

// objRaise 是 sub_1EA69：显示并置顶一个对象。已经是可见顶层对象时返回 0。
func (e *Engine) objRaise(id uint16) (FarPtr, error) {
	index := e.objIndex(id)
	if index == -1 {
		return 0, nil
	}
	obj := e.objAt(index)
	if e.objCount()-1 == index && e.ow(obj, 0x28)&objFlagVisible != 0 {
		return 0, nil
	}
	e.SetW(FORCE_REDRAW, 0)
	f := e.ow(obj, 0x28) | objFlagVisible
	e.setOw(obj, 0x28, f)
	i := index
	for e.objCount()-1 > i {
		e.objSwap(i, i+1)
		i++
	}
	cursor := e.cursorShow(0)
	below := e.objCount() - 2
	if err := e.objDrawGadgets(below); err != nil {
		return 0, err
	}
	e.computeOwners()
	saved := e.W(W_27152)
	e.SetW(W_27152, 0)
	if _, err := e.objRedraw(-1); err != nil {
		return 0, err
	}
	e.SetW(W_27152, saved)
	e.cursorShow(cursor)
	e.SetW(TOP_OBJECT, id)
	return obj, nil
}

// windowClone 是 sub_1E07C(x, y, gadgets?, title, new_id, src_id)：克隆一个
// 窗口（W9 / WK）。返回新对象。
func (e *Engine) windowClone(x, y, gadgets, title, newID, srcID uint16) (FarPtr, error) {
	src := e.objPtr(srcID)
	if src == 0 || e.objCount() >= MAX_OBJECTS {
		return 0, nil
	}
	if newID == 1000 {
		candidate := uint16(0x96)
		for candidate <= 0xef {
			if e.objIndex(candidate) == -1 {
				break
			}
			candidate++
		}
		if candidate > 0xef {
			return 0, nil
		}
		newID = candidate
	}
	snapshot := e.Mem.ReadBytes(src, OBJ_SIZE)
	word := func(at int) int32 {
		return int32(int16(uint16(snapshot[at]) | uint16(snapshot[at+1])<<8))
	}
	x1 := int32(0)
	if x == 1000 {
		x1 = word(0x0a)
	} else {
		x1 = int32(x) * 2
	}
	y1 := int32(0)
	if y == 1000 {
		y1 = word(0x0c)
	} else {
		y1 = int32(y) * 16
	}
	x2 := x1 + word(0x0e) - word(0x0a)
	y2 := y1 + word(0x10) - word(0x0c)
	if title == 1000 {
		title = uint16(snapshot[0x2c])
	}
	if gadgets == 1000 {
		gadgets = 0x1f
	}
	saved := e.W(W_29008)
	if int32(snapshot[0x28])&int32(objFlagFrameless) != 0 {
		e.SetW(W_29008, 0)
	}
	obj, err := e.windowDefine(x1/2, y1/16, x2/2, y2/16, gadgets, title, newID)
	if err != nil {
		return 0, err
	}
	e.SetW(W_29008, saved)
	e.Mem.WriteBytes(obj, snapshot)
	e.setOsw(obj, 0x0a, x1)
	e.setOsw(obj, 0x0e, x2)
	e.setOsw(obj, 0x0c, y1)
	e.setOsw(obj, 0x10, y2)
	f := e.ow(obj, 0x28) | 9
	e.setOw(obj, 0x28, f)
	e.setOb(obj, 0x2b, byte(newID))
	e.setOb(obj, 0x2d, byte(gadgets))
	e.setOb(obj, 0x2c, byte(title))
	e.SetW(W_27152, 0)
	if _, err := e.objRaise(newID); err != nil {
		return 0, err
	}
	return obj, nil
}

// imageWindow 是 sub_1E90B(id, name, keep)：显示 PDT 图像的窗口（W6）。
func (e *Engine) imageWindow(id uint16, name []byte, keep uint16) error {
	obj := e.objPtr(id)
	if err := e.pdtRect(name); err != nil {
		return err
	}
	w := int32((e.W(PDT_RIGHT) - e.W(PDT_LEFT) + 1) & 0xfffe)
	h := int32((e.W(PDT_BOTTOM) - e.W(PDT_TOP) + 1) & 0xfff0)
	if obj == 0 {
		var err error
		obj, err = e.windowDefine(1, 1, 1+w/2, 1+h/16, 0x17, 0, id)
		if err != nil {
			return err
		}
		if _, err := e.objRaise(id); err != nil {
			return err
		}
	}
	stored := append([]byte(nil), name...)
	if len(stored) > 13 {
		stored = stored[:13]
	}
	e.Mem.StrcpyBytes(ptrAdd(obj, 0x3a), stored)
	e.setOw(obj, 0x08, 3)
	e.setOd(obj, 0, contentImage)
	image := e.od(obj, 0x56)
	e.Mem.Free(image)
	e.setOd(obj, 0x56, 0)
	e.setOsw(obj, 0x1e, w)
	e.setOw(obj, 0x20, 0)
	e.setOsw(obj, 0x16, w)
	e.setOsw(obj, 0x1c, h)
	e.setOsw(obj, 0x18, h)
	if keep != 0 {
		f := e.ow(obj, 0x28) | objFlagOwnImage
		e.setOw(obj, 0x28, f)
	}
	if !(e.osw(obj, 0x12) >= w &&
		e.osw(obj, 0x14) == h &&
		e.osw(obj, 0x0a) >= 2 &&
		e.osw(obj, 0x0c) >= 0x10) {
		if err := e.objClose(id, 0); err != nil {
			return err
		}
		e.setOw(obj, 0x0a, 2)
		e.setOsw(obj, 0x0e, w+2)
		e.setOw(obj, 0x0c, 0x10)
		e.setOsw(obj, 0x10, h+0x10)
		e.setOsw(obj, 0x12, w)
		e.setOsw(obj, 0x14, h)
	}
	if _, err := e.objRaise(id); err != nil {
		return err
	}
	cursor := e.cursorShow(0)
	if err := e.imageWindowDraw(-1); err != nil {
		return err
	}
	e.cursorShow(cursor)
	return nil
}

// imageWindowDraw 是 sub_1E76B：绘制 W6 窗口的图像。
func (e *Engine) imageWindowDraw(index int32) error {
	i := index
	obj := e.objActive(&i)
	if obj == 0 {
		return nil
	}
	index = i
	owner := uint16(e.ob(obj, 0x2b))
	x1, y1 := e.osw(obj, 0x0a), e.osw(obj, 0x0c)
	x2, y2 := e.osw(obj, 0x0e), e.osw(obj, 0x10)
	touched := 0
	total := 0
	for x := x1; x <= x2; x += 2 {
		for y := y1; y <= y2; y += 16 {
			state := e.cellState(x, y, owner)
			if state == 1 || (state == 3 && e.W(FORCE_REDRAW) == 0) {
				touched++
			}
			total++
		}
	}
	if touched == 0 {
		return nil
	}
	image := e.od(obj, 0x56)
	if image == 0 {
		name := e.Mem.Cstr(ptrAdd(obj, 0x3a))
		var err error
		image, err = e.loadFile(name)
		if err != nil {
			return err
		}
		e.setOd(obj, 0x56, image)
	}
	rect := ptrAdd(image, 0x23)
	rw := e.Mem.Rw(ptrAdd(rect, 4)) - e.Mem.Rw(rect)
	rh := e.Mem.Rw(ptrAdd(rect, 6)) - e.Mem.Rw(ptrAdd(rect, 2))
	e.Mem.Ww(rect, uint16(x1))
	e.Mem.Ww(ptrAdd(rect, 2), uint16(y1))
	e.Mem.Ww(ptrAdd(rect, 4), uint16(x1)+rw)
	e.Mem.Ww(ptrAdd(rect, 6), uint16(y1)+rh)
	saved := e.W(PDT_PALETTE)
	e.SetW(PDT_PALETTE, 0)
	e.pdtDecode(image)
	e.SetW(PDT_PALETTE, saved)
	flags := e.ow(obj, 0x28)
	cx1, cx2, cy1, cy2 := x1, x2, y1, y2
	if flags&objFlagFrameless == 0 {
		cx1 -= 2
		cx2 += 2
		cy1 -= 16
		cy2 += 16
	}
	cx1, cx2, cy1, cy2 = cx1/2, cx2/2, cy1/16, cy2/16
	if total > touched {
		mapPtr := e.cellMap(e.W(CELL_MAP_SEL))
		for cy := cy1; cy < cy2; cy++ {
			for cx := cx1; cx < cx2; cx++ {
				e.Mem.Wb(ptrAdd(mapPtr, cy*40+cx), 0xf0)
			}
		}
	}
	return nil
}

func _unused(seg uint16) FarPtr {
	return far(seg, 0)
}
