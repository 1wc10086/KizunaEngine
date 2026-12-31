// 引擎启动、文件、存档、背景过渡，以及 sub_19640 剩下的 opcode 处理。
//
// 对应参考实现的 engine/system.rs。
package engine

import (
	"fmt"
	"os"
	"strings"
)

// SAVE_COMMENT_LEN 是存档槽注释的长度。
const SAVE_COMMENT_LEN = 0x28

// ---- files ----

// engineName 把 MES 里的 Shift-JIS 资源名解成作品访问层用的名字。
func (e *Engine) engineName(name []byte) string {
	return e.Game.DecodeEngineName(trimName(name))
}

// readResource 是 sub_2231D + read：按引擎名读资源（先散文件，再 DLB）。
func (e *Engine) readResource(name []byte) ([]byte, error) {
	engineName := e.engineName(name)
	data, err := e.Game.Read(engineName)
	if err != nil {
		return nil, fmt.Errorf("uk2: missing resource %q: %w", engineName, err)
	}
	return data, nil
}

// resourceExists 判断资源名能否解析到散文件。
func (e *Engine) resourceExists(name []byte) bool {
	_, ok := e.Game.Resolve(e.engineName(name))
	return ok
}

// readDataFile 读一个数据文件；第二个返回值对应 Rust 的 Option。
func (e *Engine) readDataFile(name []byte) ([]byte, bool) {
	path, ok := e.Game.Resolve(e.engineName(name))
	if !ok {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return data, true
}

// writeDataFile 写一个数据文件。
func (e *Engine) writeDataFile(name []byte, data []byte) error {
	return e.Game.WriteFile(e.engineName(name), data)
}

// ---- start-up ----

// resetState 是 sub_1EE5B：重置解释器可见的引擎状态。
func (e *Engine) resetState() {
	for _, off := range []uint16{
		W_29008,
		W_27140,
		GLYPH_STYLE,
		W_27152,
		MAP_ACTIVE,
		W_29014,
		W_28FC6,
		W_29016,
	} {
		e.SetW(off, 1)
	}
	for _, off := range []uint16{
		W_28FFC,
		W_28FF8,
		W_28FFA,
		W_28FEC,
		W_28FF2,
		W_29000,
		W_29002,
		W_29004,
		TEXT_DONE,
		WAIT_MODE,
		FORCE_REDRAW,
		CELL_MAP_SEL,
		MAP_CELL_SEL,
		l(0x2714A),
		l(0x2714C),
		MAP_EVENT,
		ENTITY_COUNT,
		W_28FC4,
		OBJ_COUNT,
		FRAME_STYLE,
		W_2901A,
		W_29012,
	} {
		e.SetW(off, 0)
	}
	e.SetB(WAIT_FLAG, 0)
	e.SetB(WAIT_OBJECT, 0)
	e.SetW(l(0x27150), 1)
	e.SetW(FRAME_DELAY, 1)
	e.SetW(TEXT_COLOUR, 0)
	e.SetW(TEXT_OUTLINE, 7)
	e.SetW(TEXT_SHADOW, 0)
	e.Mem.Memset(dsPtr(INDEXED_5), 0, 0x100)
	e.Mem.Memset(dsPtr(INDEXED_8), 0, 0x100)
	e.Mem.Memset(dsPtr(SYSTEM_WORDS), 0, 0x34)
	e.Mem.Memset(dsPtr(FIXED_STRINGS), 0, 0x3a2)
}

// init 是 sub_15939 + sub_1EF24：配置与引擎初始化。
func (e *Engine) init() error {
	// sub_14A52 / sub_15939: configuration.
	e.Mem.StrcpyBytes(dsPtr(ENTITY_FILE), []byte("font.tab1"))
	config := e.Game.Config
	e.Mem.StrcpyBytes(dsPtr(l(0x25DCC)), []byte(config.MidiExt))
	e.Mem.StrcpyBytes(dsPtr(l(0x25DD0)), []byte(config.FmExt))
	e.Mem.StrcpyBytes(dsPtr(NEXT_MES_NAME), []byte(config.Start))
	if config.Font != "" {
		e.Mem.StrcpyBytes(dsPtr(ENTITY_FILE), []byte(config.Font))
	}
	if value, ok := config.ExtraValue("NOTE"); ok && strings.EqualFold(value, "ON") {
		e.SetW(PDT_PALETTE, 0)
		e.Mem.StrcpyBytes(dsPtr(0x7e0), []byte("note.tbl1"))
	}
	e.SetW(EMS_ACTIVE, 0)
	e.SetW(EMS_WANTED, 0)
	// sub_1EF24
	e.Mem.SetD(OBJ_TABLE, 0)
	e.SetW(OPCODES_ENABLED, 0)
	e.SetW(TEMPLATE_COUNT, 0)
	e.SetW(MES_LEN, 0)
	e.SetW(MES_STACK, 0)
	e.resetState()
	work := e.Mem.Alloc(0x55f0)
	e.Mem.SetD(l(0x2710C), work)
	e.Mem.SetD(CELL_MAPS, work)
	e.Mem.SetD(CELL_MAPS+4, ptrAdd(work, 0x3e8))
	e.Mem.SetD(MAP_CELLS, ptrAdd(work, 0x7d0))
	e.Mem.SetD(MAP_CELLS+4, ptrAdd(work, 0x2ee0))
	e.Mem.Memset(work, 0xf0, 0x3e8)
	e.Mem.Memset(ptrAdd(work, 0x3e8), 0xf0, 0x3e8)
	tiles := e.Mem.Alloc(0x4e20)
	e.Mem.SetD(SHARED_TILES, tiles)
	overlay := e.Mem.Alloc(0xe100)
	e.Mem.SetD(CHIP_OVERLAY, overlay)
	base := e.Mem.Alloc(0xfa00)
	e.Mem.SetD(CHIP_BASE, base)
	table := e.Mem.Alloc(0x118)
	e.Mem.SetD(OBJ_TABLE, table)
	pool := e.Mem.Alloc(0x1acc)
	e.Mem.SetD(l(0x2901E), pool)
	for i := 0; i < 70; i++ {
		e.Mem.Wd(ptrAdd(table, int32(i*4)), ptrAdd(pool, int32(i)*int32(OBJ_SIZE)))
	}
	// sub_21A7B: mouse driver, keyboard hook, music drivers.
	e.SetW(CURSOR_ENABLED, 1)
	e.SetW(CURSOR_MODE, 0)
	e.SetW(CURSOR_SHOWN, 0)
	e.SetW(CURSOR_SHOWN2, 0)
	e.SetB(EVENT_LIFETIME, 0x13)
	e.Mem.Memset(dsPtr(KEY_TABLE), 0, 0x100)
	drivers := e.Platform.MusicDrivers()
	e.SetW(l(0x25DC6), drivers)
	e.cursorShow(1)
	// sub_1F835: graphics mode, black palette, page 0.
	e.Mem.Memset(dsPtr(PALETTE), 0, 0x20)
	if err := e.applyPalette(); err != nil {
		return err
	}
	e.setPages(0, 0)
	e.SetW(GLYPH_OP, 1)
	win := e.Mem.Cstr(e.Mem.D(l(0x23BDE)))
	chips, err := e.pdtToCells(win, 0)
	if err != nil {
		return err
	}
	e.Mem.SetD(WIN_CHIPS, chips)
	disp := e.Mem.Cstr(e.Mem.D(l(0x23BE2)))
	parts, err := e.pdtToCells(disp, 0)
	if err != nil {
		return err
	}
	e.Mem.SetD(WIN_DISP_CHIPS, parts)
	if err := e.pdtShow([]byte("kana.pdt1")); err != nil {
		return err
	}
	e.captureAnkFont()
	e.Vram.ClearPlanes(0x0f)
	e.setPages(0, 0)
	e.Vram.ClearPlanes(0x0f)
	if err := e.loadColorTable(); err != nil {
		return err
	}
	if err := e.selectPaletteBank(2); err != nil {
		return err
	}
	entityFile := e.Mem.Cstr(dsPtr(ENTITY_FILE))
	if err := e.entitiesLoad(entityFile); err != nil {
		return err
	}
	for slot := uint16(0); slot < 10; slot++ {
		name := fmt.Sprintf("flag%02d.dat1", slot)
		e.Mem.StrcpyBytes(dsPtr(SAVE_NAMES+slot*16), []byte(name))
	}
	return nil
}

// captureAnkFont 是 sub_21CE6：抓取 kana.pdt1 画出的 8x16 半角字模。
func (e *Engine) captureAnkFont() {
	out := ANK_FONT_DATA
	src := 0
	for i := 0; i < 0xa0; i++ {
		for row := 0; row < 16; row++ {
			value := e.Vram.Get(0, src+row*80)
			e.SetB(out, value)
			out++
		}
		src++
		if src == 0x50 {
			src = 0x500
		}
	}
	e.Mem.SetD(ANK_FONT, dsPtr(ANK_FONT_DATA))
}

// loadColorTable 是 sub_1F726：COLOR.TBL 调色板组。
func (e *Engine) loadColorTable() error {
	name := e.Mem.Cstr(dsPtr(0x7e0))
	data, err := e.readResource(name)
	if err != nil {
		return err
	}
	banks := len(data) / 0x20
	if banks > 10 {
		banks = 10
	}
	e.SetW(PALETTE_BANK_COUNT, uint16(banks))
	e.Mem.WriteBytes(dsPtr(PALETTE_BANKS), data[:banks*0x20])
	return nil
}

// run 是 sub_14A52：运行 MES 文件，直到返回的不是 J3/load 重启。
func (e *Engine) Run() error {
	if err := e.init(); err != nil {
		return err
	}
	if e.StartOverride != nil {
		e.Mem.StrcpyBytes(dsPtr(NEXT_MES_NAME), e.StartOverride)
		e.StartOverride = nil
	}
	for {
		name := e.Mem.Cstr(dsPtr(NEXT_MES_NAME))
		result, err := e.callMes(name)
		if err != nil {
			if QuitRequested(err) {
				return nil
			}
			return err
		}
		if result != 5 {
			return nil
		}
	}
}

// ---- save data ----

// saveName 返回存档槽的文件名。
func (e *Engine) saveName(slot uint16) []byte {
	return e.Mem.Cstr(dsPtr(SAVE_NAMES + slot*16))
}

// saveGame 是 sub_17A5F：U6 存档。
func (e *Engine) saveGame(slot uint16, comment FarPtr) error {
	if err := e.objCloseAll(2); err != nil {
		return err
	}
	out := e.Mem.ReadBytes(comment, SAVE_COMMENT_LEN)
	out = append(out, e.Mem.ReadBytes(dsPtr(GLOBAL_SLOTS), 0x54)...)
	count := e.W(ENTITY_COUNT)
	out = append(out, byte(count), byte(count>>8))
	size := int(count) * int(EntitySize)
	out = append(out, e.Mem.ReadBytes(e.Mem.D(ENTITIES), size)...)
	out = append(out, e.Mem.ReadBytes(dsPtr(INDEXED_5), 0x100)...)
	out = append(out, e.Mem.ReadBytes(dsPtr(INDEXED_8), 0x100)...)
	out = append(out, e.Mem.ReadBytes(dsPtr(l(0x27142)), 2)...)
	out = append(out, e.Mem.ReadBytes(dsPtr(NEXT_MES_NAME), 0x0e)...)
	var saved []FarPtr
	for i := int32(0); i < e.objCount(); i++ {
		obj := e.objAt(i)
		if value := e.ob(obj, 0x2b); value >= 1 && value <= 0x95 {
			saved = append(saved, obj)
		}
	}
	for copy := 0; copy < 2; copy++ {
		out = append(out, byte(uint16(len(saved))), byte(uint16(len(saved))>>8))
		for _, obj := range saved {
			out = append(out, e.Mem.ReadBytes(obj, int(OBJ_SIZE))...)
		}
	}
	name := e.saveName(slot)
	return e.writeDataFile(name, out)
}

// loadGame 是 sub_17827：U7 读档。恢复了存档时返回 true。
func (e *Engine) loadGame(slot uint16) (bool, error) {
	name := e.saveName(slot)
	bytes, ok := e.readDataFile(name)
	if !ok || len(bytes) == 0 {
		return false, nil
	}
	if err := e.fadeToBank(5, 2); err != nil {
		return false, err
	}
	if err := e.objCloseAll(1); err != nil {
		return false, err
	}
	e.resetState()
	le16 := func(data []byte) uint16 {
		var value uint16
		if len(data) > 0 {
			value = uint16(data[0])
		}
		if len(data) > 1 {
			value |= uint16(data[1]) << 8
		}
		return value
	}
	at := SAVE_COMMENT_LEN
	take := func(n int) []byte {
		end := at + n
		if end > len(bytes) {
			end = len(bytes)
		}
		var chunk []byte
		if at < len(bytes) {
			chunk = append([]byte(nil), bytes[at:end]...)
		}
		at += n
		return chunk
	}
	e.Mem.WriteBytes(dsPtr(GLOBAL_SLOTS), take(0x54))
	count := le16(take(2))
	e.SetW(ENTITY_COUNT, count)
	size := int(count) * int(EntitySize)
	list := e.Mem.D(ENTITIES)
	list = e.Mem.Realloc(list, size)
	e.Mem.SetD(ENTITIES, list)
	e.Mem.WriteBytes(list, take(size))
	e.Mem.WriteBytes(dsPtr(INDEXED_5), take(0x100))
	e.Mem.WriteBytes(dsPtr(INDEXED_8), take(0x100))
	e.Mem.WriteBytes(dsPtr(l(0x27142)), take(2))
	e.Mem.WriteBytes(dsPtr(NEXT_MES_NAME), take(0x0e))
	cursor := e.cursorShow(0)
	objects := le16(take(2))
	e.SetW(OBJ_COUNT, 0)
	for i := uint16(0); i < objects; i++ {
		index := e.objCount()
		e.SetW(OBJ_COUNT, uint16(index+1))
		obj := e.objAt(index)
		record := take(int(OBJ_SIZE))
		e.Mem.WriteBytes(obj, record)
		for _, off := range []int32{0, 0x2e, 0x36, 0x32, 0x4e, 0x56} {
			e.setOd(obj, off, 0)
		}
		e.setOw(obj, 0x28, e.ow(obj, 0x28)&0x00fe)
	}
	templates := le16(take(2))
	e.SetW(TEMPLATE_COUNT, templates)
	size = int(templates) * int(OBJ_SIZE)
	table := e.Mem.Realloc(e.Mem.D(TEMPLATES), max(size, 1))
	e.Mem.SetD(TEMPLATES, table)
	e.Mem.WriteBytes(table, take(size))
	e.cursorShow(cursor)
	return true, nil
}

// saveInfo 是 sub_17774：UJ 存档槽摘要。
func (e *Engine) saveInfo(slot uint16) uint16 {
	name := e.saveName(slot)
	engineName := e.engineName(name)
	data, ok := e.readDataFile(name)
	if !ok || len(data) == 0 {
		e.SetB(SAVE_DATE, 0)
		e.SetB(SAVE_COMMENT, 0)
		return 0
	}
	comment := data
	if len(comment) > SAVE_COMMENT_LEN {
		comment = comment[:SAVE_COMMENT_LEN]
	}
	e.Mem.WriteBytes(dsPtr(SAVE_COMMENT), comment)
	stamp := ""
	if path, ok := e.Game.Resolve(engineName); ok {
		if info, err := os.Stat(path); err == nil {
			modified := info.ModTime().Local()
			stamp = fmt.Sprintf("%02d/%02d %02d:%02d",
				int(modified.Month()), modified.Day(), modified.Hour(), modified.Minute())
		}
	}
	e.Mem.StrcpyBytes(dsPtr(SAVE_DATE), []byte(stamp))
	return 1
}

// ---- backgrounds ----

// showBackground 是 sub_1EB9E(name)：W5 / UE 背景过渡。name 为 nil 表示无名字。
func (e *Engine) showBackground(name []byte) error {
	cursor := e.cursorShow(0)
	hasName := len(name) > 0 && name[0] != 0
	if hasName {
		e.accessBack()
		if err := e.pdtShow(name); err != nil {
			return err
		}
		stored := append([]byte(nil), trimName(name)...)
		if len(stored) > 13 {
			stored = stored[:13]
		}
		for len(stored) < 13 {
			stored = append(stored, ' ')
		}
		e.Mem.StrcpyBytes(dsPtr(BG_NAME), stored)
		e.accessFront()
	}
	mode := e.W(W_29000)
	switch mode {
	case 0:
		if err := e.fadeToBank(3, 2); err != nil {
			return err
		}
		display := e.W(DISPLAY_PAGE)
		e.copyPage(display^1, display, 0x0f)
		if err := e.fadeToBank(3, 1); err != nil {
			return err
		}
	case 1:
		if err := e.selectPaletteBank(1); err != nil {
			return err
		}
		if err := e.dissolve(0x50, 0x190, 0, 0); err != nil {
			return err
		}
	case 2, 3:
		if mode == 2 {
			if err := e.selectPaletteBank(1); err != nil {
				return err
			}
		}
		cellMap := e.Mem.D(CELL_MAPS + ((e.W(CELL_MAP_SEL)^1)&1)*4)
		for cell := 0; cell < 1000; cell++ {
			p := ptrAdd(cellMap, int32(cell))
			if e.Mem.Rb(p) == 0xf0 {
				e.Mem.Wb(p, 0xf1)
			}
		}
	}
	if hasName && mode < 4 {
		if err := e.compose(1); err != nil {
			return err
		}
	}
	e.cursorShow(cursor)
	return nil
}

// backgroundSprite 是 sub_16E46(name, x, y)：把精灵 PDT（颜色 8 透明）
// 合成到背景页上。
func (e *Engine) backgroundSprite(name []byte, x, y uint16) error {
	cursor := e.cursorShow(0)
	e.accessBack()
	buf, err := e.loadFile(name)
	if err != nil {
		return err
	}
	rect := ptrAdd(buf, 0x23)
	if x != 1000 {
		w := e.Mem.Rw(ptrAdd(rect, 4)) - e.Mem.Rw(rect)
		if int16(x+w) < 0x50 {
			e.Mem.Ww(rect, x)
			e.Mem.Ww(ptrAdd(rect, 4), w+x)
		}
	}
	if y != 1000 {
		h := e.Mem.Rw(ptrAdd(rect, 6)) - e.Mem.Rw(ptrAdd(rect, 2))
		if int16(y+h) < 0x18f {
			e.Mem.Ww(ptrAdd(rect, 2), y)
			e.Mem.Ww(ptrAdd(rect, 6), h+y)
		}
	}
	left := e.Mem.Rw(rect)
	right := e.Mem.Rw(ptrAdd(rect, 4))
	top := e.Mem.Rw(ptrAdd(rect, 2))
	bottom := e.Mem.Rw(ptrAdd(rect, 6))
	e.SetW(PDT_LEFT, left)
	e.SetW(PDT_RIGHT, right)
	e.SetW(PDT_TOP, top)
	e.SetW(PDT_BOTTOM, bottom)
	page := e.W(ACCESS_PAGE)
	saved := e.gbufAllocGet(int32(left), int32(top), int32(right), int32(bottom), page)
	e.pdtDecode(buf)
	e.gbufMergeSprite(saved)
	page = e.W(ACCESS_PAGE)
	e.gbufPut(int32(left), int32(top), saved, page)
	e.Mem.Free(saved)
	e.Mem.Free(buf)
	e.accessFront()
	e.cursorShow(cursor)
	return nil
}

// ---- music ----

// musicLoad 是 sub_22AB8：M0，按配置的扩展名载入谱面并开始播放。
func (e *Engine) musicLoad(name []byte) error {
	drivers := e.W(l(0x25DC6))
	if drivers == 0 {
		return nil
	}
	file := append([]byte(nil), trimName(name)...)
	midi := drivers&1 != 0
	dot := -1
	for i, c := range file {
		if c == '.' {
			dot = i
			break
		}
	}
	if dot >= 0 {
		var ext []byte
		if midi {
			ext = e.Mem.Cstr(dsPtr(l(0x25DCC)))
		} else {
			ext = e.Mem.Cstr(dsPtr(l(0x25DD0)))
		}
		tail := append([]byte(nil), file[dot+1:]...)
		file = file[:dot+1]
		if len(ext) > 3 {
			ext = ext[:3]
		}
		file = append(file, ext...)
		if len(tail) > 3 {
			file = append(file, tail[3:]...)
		}
	}
	data, err := e.readResource(file)
	if err != nil {
		// Rust 在这里只记一条警告，然后继续。
		return nil
	}
	e.Music(MusicCommand{Kind: MusicLoad, Name: e.engineName(file), Data: data, Midi: midi})
	e.Music(MusicCommand{Kind: MusicStart})
	return nil
}

// ---- remaining opcodes ----

// store 把一个字写回操作数指向的位置。
func (e *Engine) store(dst FarPtr, value uint16) {
	e.Mem.Ww(dst, value)
}

// dispatchService 是 sub_19640 里的 Ext命令分派。
func (e *Engine) dispatchService(a, b byte) (uint16, error) {
	var status uint16
	switch a {
	// ---- A: EMS effect sequencer (inactive without EMS) ----
	case 'A':
		switch b {
		case '0':
			if _, err := e.operand(); err != nil {
				return 0, err
			}
			e.SetW(l(0x264C2), e.W(CURSOR_SHOWN))
		case '1':
			e.cursorShow(e.W(l(0x264C2)))
		case '2':
			for i := 0; i < 6; i++ {
				if _, err := e.operand(); err != nil {
					return 0, err
				}
			}
		case '3', '4':
			if _, err := e.exprList(0x14); err != nil {
				return 0, err
			}
		case '5':
			if _, err := e.operand(); err != nil {
				return 0, err
			}
			e.SetW(TIMER_A, 0)
		case '6':
		default:
			return 0, e.Fatal(4)
		}
	// ---- D: debugging ----
	case 'D':
		switch b {
		case '0':
			if err := e.textCommand(1); err != nil {
				return 0, err
			}
		case '1':
			if _, err := e.exprWord(); err != nil {
				return 0, err
			}
			name, err := e.expression()
			if err != nil {
				return 0, err
			}
			e.freeExpr(name)
		default:
			return 0, e.Fatal(4)
		}
	// ---- F: maps ----
	case 'F':
		switch b {
		case '0':
			name, err := e.readName(false)
			if err != nil {
				return 0, err
			}
			mapPtr, err := e.mapLoad(name, 0)
			if err != nil {
				return 0, err
			}
			e.Mem.SetD(LAST_MAP, mapPtr)
			e.lastMapName = trimName(name)
		case 'G':
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			mapPtr, err := e.mapLoad(e.Mem.Cstr(ptr), 1)
			if err != nil {
				return 0, err
			}
			e.Mem.SetD(LAST_MAP, mapPtr)
		case '1':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			if err := e.chipView(id, e.Mem.Cstr(ptr)); err != nil {
				return 0, err
			}
		case '4':
			x, err := e.operand()
			if err != nil {
				return 0, err
			}
			y, err := e.operand()
			if err != nil {
				return 0, err
			}
			m, err := e.operand()
			if err != nil {
				return 0, err
			}
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			dir, err := e.operand()
			if err != nil {
				return 0, err
			}
			place, err := e.operand()
			if err != nil {
				return 0, err
			}
			vx, vy, vm, vd, vp := e.entityQuery(id)
			if vp != 2 {
				e.store(x, vx)
				e.store(y, vy)
				e.store(m, vm)
				e.store(dir, vd)
			}
			e.store(place, vp)
		case '5':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			mapPtr := e.Mem.D(LAST_MAP)
			name := append([]byte(nil), e.lastMapName...)
			if err := e.mapAttach(id, mapPtr, name); err != nil {
				return 0, err
			}
		case '6':
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			if err := e.entitiesLoad(e.Mem.Cstr(ptr)); err != nil {
				return 0, err
			}
		case '7':
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			if err := e.entitiesSave(e.Mem.Cstr(ptr)); err != nil {
				return 0, err
			}
		case '8':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if err := e.objClose(id, 0); err != nil {
				return 0, err
			}
			e.freeObjMap(e.objPtr(id))
		case '9', 'J':
			values, err := e.exprArray(3)
			if err != nil {
				return 0, err
			}
			x, y, id := values[0], values[1], values[2]
			obj := e.objPtr(id)
			if obj != 0 {
				if b == '9' {
					sx := int32(int16(x)) - e.osw(obj, 0x12)/2
					sy := int32(int16(y)) - e.osw(obj, 0x14)/2
					e.setOsw(obj, 0x22, sx)
					e.setOsw(obj, 0x24, sy)
				}
				e.mapCenterView(obj, x, y)
			}
		case 'A':
			values, err := e.exprArray(5)
			if err != nil {
				return 0, err
			}
			e.entityUpdate(values)
		case 'B':
			values, err := e.exprArray(5)
			if err != nil {
				return 0, err
			}
			x, y, id, chip, layer := values[0], values[1], values[2], values[3], values[4]
			obj := e.objPtr(id)
			if obj != 0 {
				e.mapSetTile(x, y, e.od(obj, 0x4e), chip, layer)
			}
		case 'C', 'D':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			trigger := byte(0)
			if b == 'D' {
				trigger = 1
			}
			e.mapSetTrigger(values[0], values[1], trigger)
		case 'E':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			count := e.objCount()
			var obj FarPtr
			if count >= 1 {
				obj = e.objAt(count - 1)
			}
			value := uint16(0)
			if count >= 1 && e.od(obj, 0x4e) != 0 {
				value = uint16(e.ob(e.od(obj, 0x4e), 0x27))
			}
			e.store(dst, value)
		case 'H':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			x, y := values[0], values[1]
			result, err := e.operand()
			if err != nil {
				return 0, err
			}
			cx, err := e.operand()
			if err != nil {
				return 0, err
			}
			cy, err := e.operand()
			if err != nil {
				return 0, err
			}
			entity, err := e.operand()
			if err != nil {
				return 0, err
			}
			trigger, err := e.operand()
			if err != nil {
				return 0, err
			}
			id, vx, vy, ve, vt := e.mapProbe(x, y)
			if id != 0 {
				e.store(cx, vx)
				e.store(cy, vy)
				e.store(entity, ve)
				e.store(trigger, vt)
			}
			e.store(result, id)
		case 'I':
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			if err := e.loadOverlayChips(e.Mem.Cstr(ptr)); err != nil {
				return 0, err
			}
		case 'K':
			index := int32(-1)
			if e.W(l(0x2714C)) == 0 {
				index = e.objCount() - 1
			}
			if _, err := e.mapFrame(index); err != nil {
				return 0, err
			}
		default:
			return 0, e.Fatal(4)
		}
	// ---- I: battles ----
	case 'I':
		switch b {
		case '0':
			name, err := e.readName(false)
			if err != nil {
				return 0, err
			}
			values, err := e.exprArray(8)
			if err != nil {
				return 0, err
			}
			if err := e.battleStart(name, values, values[7]); err != nil {
				return 0, err
			}
		case '1':
			if err := e.battleEnd(); err != nil {
				return 0, err
			}
		case '2':
			if err := e.battlePanels(1000); err != nil {
				return 0, err
			}
		case '3':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			values, err := e.exprArray(1)
			if err != nil {
				return 0, err
			}
			result, err := e.battleRound(values[0])
			if err != nil {
				return 0, err
			}
			e.store(dst, result)
		case '4':
			e.battleHeal()
		case '5':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			e.store(dst, e.nearbyNpc())
		default:
			return 0, e.Fatal(4)
		}
	// ---- M: music ----
	case 'M':
		switch b {
		case '0':
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			if err := e.musicLoad(e.Mem.Cstr(ptr)); err != nil {
				return 0, err
			}
		case '1':
			values, err := e.exprArray(1)
			if err != nil {
				return 0, err
			}
			volume := int16(values[0])
			if volume < 0 || volume > 0x7f {
				volume = 0x7f
			}
			e.Music(MusicCommand{Kind: MusicFade, Speed: byte(volume)})
		case '2':
			e.Music(MusicCommand{Kind: MusicStop})
		case '3':
		case '4':
			e.Music(MusicCommand{Kind: MusicStart})
		case '5':
			if _, err := e.exprArray(2); err != nil {
				return 0, err
			}
		default:
			return 0, e.Fatal(4)
		}
	// ---- U: system ----
	case 'U':
		switch b {
		case '0':
			state, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			e.cursorShow(state)
		case '1':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			if err := e.fadeToBank(values[0], values[1]); err != nil {
				return 0, err
			}
		case '2':
			e.SetW(W_27144, 0)
			if err := e.textCommand(0); err != nil {
				return 0, err
			}
		case '3':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			page, palette := values[0], values[1]
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			name := e.Mem.Cstr(ptr)
			cursor := e.cursorShow(0)
			display := e.W(DISPLAY_PAGE)
			e.setPages(display, page)
			saved := e.W(PDT_PALETTE)
			e.SetW(PDT_PALETTE, palette)
			if err := e.pdtShow(name); err != nil {
				return 0, err
			}
			e.SetW(PDT_PALETTE, saved)
			e.setPages(display, display)
			e.cursorShow(cursor)
		case '5':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			rng, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			e.store(dst, uint16(e.RandN(int32(int16(rng)))))
		case '6':
			slot, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			comment, err := e.expression()
			if err != nil {
				return 0, err
			}
			if slot >= 10 {
				return 0, e.Fatal(0x10)
			}
			if err := e.saveGame(slot, comment); err != nil {
				return 0, err
			}
			e.freeExpr(comment)
		case '7':
			slot, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if slot >= 10 {
				return 0, e.Fatal(0x10)
			}
			loaded, err := e.loadGame(slot)
			if err != nil {
				return 0, err
			}
			if loaded {
				status = 5
			} else {
				status = 0
			}
		case '8':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			if values[0] < 2 && values[1] < 2 {
				e.setPages(values[0], values[1])
			}
		case '9':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			e.store(dst, uint16(e.ShiftState()&1))
		case 'B':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			missing := uint16(0)
			if !e.resourceExists(e.Mem.Cstr(ptr)) {
				missing = 1
			}
			e.store(dst, missing)
		case 'D':
			shape, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			if shape >= 6 {
				return 0, e.Fatal(0x13)
			}
			data, err := e.readResource(e.Mem.Cstr(ptr))
			if err != nil {
				return 0, err
			}
			length := len(data)
			if length > int(CURSOR_SIZE) {
				length = int(CURSOR_SIZE)
			}
			e.Mem.WriteBytes(dsPtr(CURSOR_DATA+shape*CURSOR_SIZE), data[:length])
		case 'E':
			mode, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			e.SetW(W_29000, mode)
			for {
				name, err := e.expression()
				if err != nil {
					return 0, err
				}
				if name == 0 {
					break
				}
				values, err := e.exprArray(2)
				if err != nil {
					return 0, err
				}
				if err := e.backgroundSprite(e.Mem.Cstr(name), values[0], values[1]); err != nil {
					return 0, err
				}
				e.freeExpr(name)
			}
			if err := e.showBackground(nil); err != nil {
				return 0, err
			}
		case 'H':
			planes, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			cursor := e.cursorShow(0)
			e.Vram.ClearPlanes(planes)
			e.cursorShow(cursor)
		case 'I':
			values, err := e.exprArray(6)
			if err != nil {
				return 0, err
			}
			e.invertCells(
				int32(int16(values[0])),
				int32(int16(values[1])),
				int32(int16(values[2])),
				int32(int16(values[3])),
				values[4],
				values[5],
			)
		case 'J':
			slot, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			if slot >= 10 {
				return 0, e.Fatal(0x10)
			}
			e.store(dst, e.saveInfo(slot))
		case 'K':
			shape, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if shape < 6 {
				cursor := e.cursorShow(0)
				e.SetW(CURSOR_SHAPE, shape)
				e.SetW(CURSOR_FRAME, 0)
				e.cursorShow(cursor)
			}
		default:
			return 0, e.Fatal(4)
		}
	// ---- W: windows ----
	case 'W':
		switch b {
		case '1':
			values, err := e.exprArray(7)
			if err != nil {
				return 0, err
			}
			if _, err := e.windowDefine(
				int32(int16(values[0])),
				int32(int16(values[1])),
				int32(int16(values[2])),
				int32(int16(values[3])),
				values[4],
				values[5],
				values[6],
			); err != nil {
				return 0, err
			}
		case '2':
			if err := e.waitKeyOrClick(); err != nil {
				return 0, err
			}
			if err := e.waitAllReleased(); err != nil {
				return 0, err
			}
		case '3':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if _, err := e.objRaise(id); err != nil {
				return 0, err
			}
			if err := e.objClear(-1); err != nil {
				return 0, err
			}
		case '4':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			id, mode := values[0], values[1]
			index := e.objIndex(id)
			if index >= 0 {
				obj := e.objAt(index)
				e.setOw(obj, 0x28, e.ow(obj, 0x28)|objFlagOwnText)
				if err := e.objClose(id, mode); err != nil {
					return 0, err
				}
			}
		case '5':
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			mode, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			e.SetW(W_29000, mode)
			if err := e.showBackground(e.Mem.Cstr(ptr)); err != nil {
				return 0, err
			}
		case '6':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			ptr, err := e.operand()
			if err != nil {
				return 0, err
			}
			keep, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if err := e.imageWindow(id, e.Mem.Cstr(ptr), keep); err != nil {
				return 0, err
			}
		case '7':
			id, err := e.exprByte()
			if err != nil {
				return 0, err
			}
			e.SetB(WAIT_OBJECT, id)
			e.SetW(WAIT_MODE, 0)
		case '8':
			if err := e.menuCommand(); err != nil {
				return 0, err
			}
		case '9':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if _, err := e.windowClone(1000, 1000, 1000, 1000, 1000, id); err != nil {
				return 0, err
			}
		case 'A':
			e.SetW(W_2901A, 0)
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if _, err := e.objRaise(id); err != nil {
				return 0, err
			}
		case 'B':
			values, err := e.exprArray(2)
			if err != nil {
				return 0, err
			}
			id, direction := values[0], values[1]
			if e.W(TOP_OBJECT) != id {
				if _, err := e.objRaise(id); err != nil {
					return 0, err
				}
			}
			cursor := e.cursorShow(0)
			if _, err := e.textScrollRequest(direction); err != nil {
				return 0, err
			}
			e.cursorShow(cursor)
		case 'C':
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			index := e.objIndex(id)
			if index >= 0 {
				if _, err := e.objRedraw(index); err != nil {
					return 0, err
				}
			}
		case 'D':
			mode, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			for i := int32(0); i < e.objCount(); i++ {
				obj := e.objAt(i)
				e.setOw(obj, 0x28, e.ow(obj, 0x28)|objFlagOwnText)
			}
			if err := e.objCloseAll(mode); err != nil {
				return 0, err
			}
		case 'E':
			mode, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if err := e.compose(mode); err != nil {
				return 0, err
			}
		case 'F':
			id, err := e.exprByte()
			if err != nil {
				return 0, err
			}
			e.SetB(WAIT_OBJECT, id)
			e.SetB(WAIT_FLAG, 1)
			e.SetW(WAIT_MODE, 0)
		case 'G':
			for i := int32(0); i < e.objCount(); i++ {
				obj := e.objAt(i)
				e.setOw(obj, 0x28, e.ow(obj, 0x28)|objFlagVisible)
			}
			if err := e.compose(1); err != nil {
				return 0, err
			}
		case 'H':
			values, err := e.exprArray(5)
			if err != nil {
				return 0, err
			}
			obj := e.objPtr(values[0])
			if obj != 0 {
				e.setOw(obj, 0x16, values[1]*2)
				e.setOw(obj, 0x18, values[2]*16)
				e.setOw(obj, 0x1a, values[3]*2)
				e.setOw(obj, 0x1c, values[4]*16)
			}
		case 'I':
			e.SetW(WAIT_MODE, 1)
			id, err := e.exprByte()
			if err != nil {
				return 0, err
			}
			e.SetB(WAIT_OBJECT, id)
		case 'J':
			dst, err := e.operand()
			if err != nil {
				return 0, err
			}
			id, err := e.exprWord()
			if err != nil {
				return 0, err
			}
			if _, err := e.operand(); err != nil {
				return 0, err
			}
			result, err := e.imageSelect(id)
			if err != nil {
				return 0, err
			}
			e.store(dst, result)
		case 'K':
			values, err := e.exprArray(6)
			if err != nil {
				return 0, err
			}
			if _, err := e.windowClone(values[0], values[1], values[2], values[3], values[4], values[5]); err != nil {
				return 0, err
			}
		case 'L':
			values, err := e.exprArray(4)
			if err != nil {
				return 0, err
			}
			e.markBackgroundDirty(
				int32(int16(values[0])),
				int32(int16(values[1])),
				int32(int16(values[2])),
				int32(int16(values[3])),
			)
			if err := e.compose(2); err != nil {
				return 0, err
			}
		default:
			return 0, e.Fatal(4)
		}
	default:
		return 0, e.Fatal(4)
	}
	return status, nil
}

// imageSelect 是 sub_1E443 (WJ)：用鼠标从图像窗口里选一个 4x32 单元。
// 提供的作品没有用到；这里实现为点击窗口返回单元序号。
func (e *Engine) imageSelect(id uint16) (uint16, error) {
	for e.W(LEFT_HELD) != 0 {
		if err := e.Idle(); err != nil {
			return 0, err
		}
	}
	e.SetW(LEFT_PRESSES, 0)
	obj := e.objPtr(id)
	if obj == 0 {
		var err error
		obj, err = e.windowDefault(id)
		if err != nil {
			return 0, err
		}
	}
	if _, err := e.objRaise(id); err != nil {
		return 0, err
	}
	perRow := e.osw(obj, 0x12) / 4
	for {
		if e.W(LEFT_PRESSES) != 0 {
			col := (int32(e.Sw(MOUSE_X)) / 8) &^ 1
			y := int32(e.Sw(MOUSE_Y)) &^ 0xf
			e.SetW(LEFT_PRESSES, 0)
			if e.osw(obj, 0x0a) <= col &&
				e.osw(obj, 0x0e) > col &&
				e.osw(obj, 0x0c) <= y &&
				e.osw(obj, 0x10) > y {
				cx := (col - e.osw(obj, 0x0a)) / 4
				cy := (y - e.osw(obj, 0x0c)) / 32
				for e.W(LEFT_HELD) != 0 {
					if err := e.Idle(); err != nil {
						return 0, err
					}
				}
				return uint16(cy*max(perRow, 1) + cx), nil
			}
		}
		if e.W(RIGHT_PRESSES) != 0 {
			e.SetW(RIGHT_PRESSES, 0)
			return 0xffff, nil
		}
		if err := e.Idle(); err != nil {
			return 0, err
		}
	}
}
