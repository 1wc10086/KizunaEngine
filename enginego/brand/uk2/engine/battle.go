// Real-time map battles (seg013): I0 start, I3 round, I1 end, I2 HP panels,
// I4 full heal, plus the enemy AI helpers.
//
// Battle slots live at DS:391C (13 x 0x1D bytes): +0 entity id, +2 "showing
// hit sprite" flag, +4 HP, +6 FIGHT.TAB record, +8 entity pointer, +0C saved
// 17-byte entity. Slots 0-3 are the party, 4-12 are three enemy groups of
// three. FIGHT.TAB records are 0x29 bytes: name at +0, +1B player-controlled
// flag, +1D AI kind, +1F level, +21 current HP, +23 maximum HP.
package engine

const (
	BATTLE_SLOTS         uint16 = 0x391C
	BATTLE_SLOT_SIZE     uint16 = 0x1D
	BATTLE_PANEL_TIMERS  uint16 = 0x3910
	BATTLE_FIGHT_TAB     uint16 = 0x270E7 - dsBase
	BATTLE_FIGHT_COUNT   uint16 = 0x270E5 - dsBase
	BATTLE_LEVEL_TAB     uint16 = 0x270F9 - dsBase
	BATTLE_LEVEL_COUNT   uint16 = 0x270F7 - dsBase
	BATTLE_ENTITY_BACKUP uint16 = 0x270F3 - dsBase
	BATTLE_PARTY_PANEL   uint16 = 0x270EF - dsBase
	BATTLE_ENEMY_PANEL   uint16 = 0x270EB - dsBase
	BATTLE_MAP           uint16 = 0x270DF - dsBase
	BATTLE_EVENT_CHANCE  uint16 = 0x270E3 - dsBase
	BATTLE_DIFFICULTY    uint16 = 0x26F1E - dsBase
	BATTLE_ROUND_MODE    uint16 = 0x26F1A - dsBase
	BATTLE_AUTO_BATTLE   uint16 = 0x28EB1 - dsBase
	BATTLE_MODE          uint16 = 0x27150 - dsBase
)

// BATTLE_FIGHT_REC is the size of one FIGHT.TAB record.
const BATTLE_FIGHT_REC = 0x29

// battleAbs is the i32 absolute value used by the AI helpers.
func battleAbs(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (e *Engine) slot(index uint16) uint16 {
	return BATTLE_SLOTS + index*BATTLE_SLOT_SIZE
}

func (e *Engine) slotW(index, off uint16) uint16 {
	return e.W(e.slot(index) + off)
}

func (e *Engine) slotSw(index, off uint16) int32 {
	return int32(e.Sw(e.slot(index) + off))
}

func (e *Engine) setSlotW(index, off, value uint16) {
	at := e.slot(index) + off
	e.SetW(at, value)
}

func (e *Engine) fightRec(kind uint16) FarPtr {
	return ptrAdd(e.Mem.D(BATTLE_FIGHT_TAB), int32(kind)*BATTLE_FIGHT_REC)
}

// battleSpotFree is sub_17FDE(x, y): free spot on the battle map.
func (e *Engine) battleSpotFree(x, y int32) bool {
	list := e.Mem.D(ENTITIES)
	count := int32(e.W(ENTITY_COUNT))
	hit := count
	for i := int32(0); i < count; i++ {
		ent := ptrAdd(list, i*EntitySize)
		if e.ob(ent, 0x0c) == 0xfe && e.osw(ent, 0) == x && e.osw(ent, 2) == y {
			hit = i
			break
		}
	}
	mapPtr := e.Mem.D(BATTLE_MAP)
	tiles := e.od(mapPtr, 0x2e)
	index := y*e.osw(mapPtr, 0) + x
	layer := (e.Mem.Rw(ptrAdd(tiles, index*2)) >> 9) & 3
	if layer == 0 {
		layer = (e.Mem.Rw(ptrAdd(tiles, (index+1)*2)) >> 9) & 3
	}
	return hit == count && layer == 0
}

// battlePlace is sub_17EF9(id, remove, x, y): place (0) / remove (1) a battle
// actor.
func (e *Engine) battlePlace(id, remove, x, y uint16) {
	ent := e.findEntity(id, 0)
	if ent == 0 {
		return
	}
	slot := uint16(13)
	for cx := uint16(0); cx < 13; cx++ {
		if e.slotW(cx, 6) != 0 && e.slotW(cx, 0) == id {
			slot = cx
			break
		}
	}
	if slot < 13 {
		if remove == 0 {
			at := e.slot(slot) + 8
			e.Mem.SetD(at, ent)
		}
		if remove == 1 && e.slotW(slot, 2) != 0 {
			e.Mem.Memcpy(ent, dsPtr(e.slot(slot)+0x0c), 0x11)
		}
	}
	e.setOw(ent, 0, x)
	e.setOw(ent, 2, y)
	if remove == 0 {
		e.setOb(ent, 0x0c, 0xfe)
	} else {
		e.setOb(ent, 0x0c, 0xff)
	}
	if id >= 0xe6 && id <= 0xef {
		v := (e.ob(ent, 0x0e) & 0xf0) + 3
		e.setOb(ent, 0x0e, v)
	}
	if id >= 0xdc && id <= 0xe5 {
		v := (e.ob(ent, 0x0e) & 0xf0) + 2
		e.setOb(ent, 0x0e, v)
	}
}

func (e *Engine) loadTable(name []byte, record int, ptrSlot, countSlot uint16) error {
	data, err := e.readResource(name)
	if err != nil {
		return err
	}
	e.SetW(countSlot, uint16(len(data)/record))
	buf := e.Mem.Alloc(len(data))
	e.Mem.WriteBytes(buf, data)
	e.Mem.SetD(ptrSlot, buf)
	return nil
}

// battleStart is sub_1806E(map name, party/enemy kinds, enemies per group): I0.
func (e *Engine) battleStart(name []byte, kinds []uint16, perGroup uint16) error {
	table := uint16(0x4C0)
	for e.W(table) != 0 {
		ent := e.findEntity(e.W(table), 0)
		if ent != 0 {
			sprite := e.W(table + 2)
			e.setOw(ent, 4, sprite)
		}
		table += 4
	}
	if err := e.loadTable([]byte("fight.tab1"), BATTLE_FIGHT_REC, BATTLE_FIGHT_TAB, BATTLE_FIGHT_COUNT); err != nil {
		return err
	}
	if err := e.loadTable([]byte("level.tab1"), 2, BATTLE_LEVEL_TAB, BATTLE_LEVEL_COUNT); err != nil {
		return err
	}
	count := int(e.W(ENTITY_COUNT)) * EntitySize
	list := e.Mem.D(ENTITIES)
	backup := e.Mem.Alloc(count)
	e.Mem.Memcpy(backup, list, count)
	e.Mem.SetD(BATTLE_ENTITY_BACKUP, backup)
	party := e.objPtr(0x67)
	e.Mem.SetD(BATTLE_PARTY_PANEL, party)
	enemy := e.objPtr(0x66)
	e.Mem.SetD(BATTLE_ENEMY_PANEL, enemy)
	mapPtr, err := e.mapLoad(name, 1)
	if err != nil {
		return err
	}
	e.Mem.SetD(BATTLE_MAP, mapPtr)
	if err := e.mapAttach(6, mapPtr, name); err != nil {
		return err
	}
	e.Mem.Memset(dsPtr(BATTLE_SLOTS), 0, 0x1b3)
	e.battleSyncHp()
	e.Mem.Memset(dsPtr(BATTLE_PANEL_TIMERS), 0, 0x0c)
	partyCount := 0
	spriteID := uint16(0)
	for di := uint16(0); di < 4; di++ {
		kind := kinds[di]
		if kind == 0 {
			continue
		}
		switch kind {
		case 1:
			spriteID = 0xe6
		case 2:
			spriteID = 0xe7
		case 3:
			spriteID = 0xe8
		case 4:
			spriteID = 0xec
		case 5:
			spriteID = 0xeb
		}
		var x, y int32
		for {
			x = (e.RandN(0x0f) + 2) &^ 1
			y = (e.RandN(9) + 7) &^ 1
			if e.battleSpotFree(x, y) {
				break
			}
		}
		partyCount++
		e.setSlotW(di, 0, spriteID)
		e.setSlotW(di, 6, kind)
		hp := e.ow(e.fightRec(kind), 0x21)
		e.setSlotW(di, 4, hp)
		e.battlePlace(spriteID, 0, uint16(x), uint16(y))
	}
	id := uint16(0xdc)
	enemyCount := 0
	e.SetW(l(0x26F1C), 0)
	for group := 0; group < 3; group++ {
		kind := kinds[group+4]
		for di := uint16(0); di < 3; di++ {
			if di < perGroup && kind != 0 {
				var x, y int32
				for {
					x = (e.RandN(0x0f) + 0x11) &^ 1
					y = (e.RandN(9) + 7) &^ 1
					if e.battleSpotFree(x, y) {
						break
					}
				}
				enemyCount++
				slot := id - 0xdc + 4
				e.setSlotW(slot, 0, id)
				e.setSlotW(slot, 6, kind)
				hp := e.ow(e.fightRec(kind), 0x21)
				e.setSlotW(slot, 4, hp)
				e.battlePlace(id, 0, uint16(x), uint16(y))
			}
			id++
		}
	}
	var difficulty int32
	if enemyCount > partyCount {
		difficulty = int32(enemyCount-partyCount)*10 + 10
	} else {
		difficulty = 10
	}
	e.SetW(BATTLE_DIFFICULTY, uint16(difficulty))
	for _, panel := range [2]uint16{BATTLE_PARTY_PANEL, BATTLE_ENEMY_PANEL} {
		obj := e.Mem.D(panel)
		if obj == 0 {
			continue
		}
		buf := e.Mem.Alloc(300)
		e.setOd(obj, 0x2e, buf)
		e.setOd(obj, 0x32, buf)
		e.setOd(obj, 0x36, buf)
	}
	if err := e.battlePanels(1000); err != nil {
		return err
	}
	if _, err := e.objRaise(6); err != nil {
		return err
	}
	e.SetW(FRAME_COUNTER, 0)
	if _, err := e.mapFrame(-1); err != nil {
		return err
	}
	return nil
}

// battleSyncHp is sub_18FA0: copy party HP back into FIGHT.TAB.
func (e *Engine) battleSyncHp() {
	for cx := uint16(0); cx < 4; cx++ {
		kind := e.slotW(cx, 6)
		if kind != 0 {
			hp := e.slotW(cx, 4)
			rec := e.fightRec(kind)
			e.setOw(rec, 0x21, hp)
		}
	}
}

// battleHeal is sub_18F76: I4 - restore every FIGHT.TAB record to full HP.
func (e *Engine) battleHeal() {
	for kind := uint16(1); kind <= 10; kind++ {
		rec := e.fightRec(kind)
		maxHp := e.ow(rec, 0x23)
		e.setOw(rec, 0x21, maxHp)
	}
}

// battleEnd is sub_184CD: I1 - tear the battle down.
func (e *Engine) battleEnd() error {
	for i := uint16(0); i < 6; i++ {
		if e.W(BATTLE_PANEL_TIMERS+i*2) != 0 {
			e.SetW(BATTLE_PANEL_TIMERS+i*2, 1)
		}
	}
	e.battleHighlight(-1)
	obj := e.objPtr(6)
	if err := e.objClose(6, 0); err != nil {
		return err
	}
	e.freeObjMap(obj)
	for id := uint16(0xdc); id <= 0xed; id++ {
		e.battlePlace(id, 1, 0, 0)
	}
	fight := e.Mem.D(BATTLE_FIGHT_TAB)
	e.Mem.Free(fight)
	level := e.Mem.D(BATTLE_LEVEL_TAB)
	e.Mem.Free(level)
	for _, panel := range [2]uint16{BATTLE_PARTY_PANEL, BATTLE_ENEMY_PANEL} {
		obj := e.Mem.D(panel)
		if obj == 0 {
			continue
		}
		buf := e.od(obj, 0x2e)
		e.Mem.Free(buf)
		e.setOd(obj, 0x2e, 0)
		e.setOd(obj, 0x32, 0)
		e.setOd(obj, 0x36, 0)
	}
	backup := e.Mem.D(BATTLE_ENTITY_BACKUP)
	count := int(e.W(ENTITY_COUNT)) * EntitySize
	list := e.Mem.D(ENTITIES)
	e.Mem.Memcpy(list, backup, count)
	e.Mem.Free(backup)
	if _, err := e.objRaise(5); err != nil {
		return err
	}
	return nil
}

// battleHighlight is sub_185FA(slot): highlight a HP panel row (negative:
// tick timers).
func (e *Engine) battleHighlight(cx int32) {
	if cx == 3 {
		return
	}
	party := e.Mem.D(BATTLE_PARTY_PANEL)
	enemy := e.Mem.D(BATTLE_ENEMY_PANEL)
	if cx >= 0 {
		var row int32
		var timer uint16
		var panel FarPtr
		if cx < 4 {
			row, timer, panel = cx, uint16(cx), party
		} else {
			row = (cx - 4) / 3
			timer = uint16((cx-4)/3 + 3)
			panel = enemy
		}
		at := BATTLE_PANEL_TIMERS + timer*2
		if e.W(at) != 0 {
			return
		}
		e.SetW(at, 2)
		id := uint16(e.ob(panel, 0x2b))
		e.invertCells(0, row*2, 0x0c, row*2, id, 0x0f)
		return
	}
	for _, entry := range []struct {
		base  uint16
		panel FarPtr
	}{{0, party}, {3, enemy}} {
		id := uint16(e.ob(entry.panel, 0x2b))
		for row := uint16(0); row < 3; row++ {
			at := BATTLE_PANEL_TIMERS + (entry.base+row)*2
			v := e.W(at)
			if v != 0 {
				e.SetW(at, v-1)
				if v == 1 {
					e.invertCells(0, int32(row)*2, 0x0c, int32(row)*2, id, 0x0f)
				}
			}
		}
	}
}

// battlePanels is sub_186F7(slot): redraw the HP panels (1000 = no row refresh).
func (e *Engine) battlePanels(cx uint16) error {
	if cx == 3 {
		return nil
	}
	if cx != 1000 {
		var row uint16
		if cx < 4 {
			row = cx
		} else {
			row = (cx - 4) / 3
		}
		column := uint16(0x30)
		if cx < 4 {
			column = 8
		}
		cursor := e.cursorShow(0)
		temp := e.Mem.Alloc(128)
		for _, step := range [3]uint16{0, 2, 4} {
			e.setPages(0, 1)
			e.cellsGrab(column+step, (row*2+0x13)*16, 2, 16, temp, 0)
			e.setPages(0, 0)
			e.cellPut(column+step, (row*2+0x13)*16, temp, 0, 2)
		}
		e.Mem.Free(temp)
		e.cursorShow(cursor)
	}
	format := []byte("\\C7%-26.26s\\r\\kHP%4d\\r")
	party := e.Mem.D(BATTLE_PARTY_PANEL)
	if party != 0 {
		var text []byte
		for slot := uint16(0); slot < 3; slot++ {
			kind := e.slotW(slot, 6)
			rec := e.fightRec(kind)
			hp := e.slotW(slot, 4)
			if hp == 0 {
				text = append(text, []byte("\\r\\r")...)
			} else {
				text = append(text, e.sprintf(format, []PrintfArg{PrintfArg{Far: rec, IsFar: true}, PrintfArg{Word: hp}})...)
			}
		}
		if err := e.panelText(party, text); err != nil {
			return err
		}
	}
	enemy := e.Mem.D(BATTLE_ENEMY_PANEL)
	if enemy != 0 {
		var text []byte
		for _, group := range [3]uint16{4, 7, 10} {
			kind := e.slotW(group, 6)
			rec := e.fightRec(kind)
			total := uint16(0)
			for s := group; s < group+3; s++ {
				total += e.slotW(s, 4)
			}
			if total == 0 {
				text = append(text, []byte("\\r\\r")...)
			} else {
				text = append(text, e.sprintf(format, []PrintfArg{PrintfArg{Far: rec, IsFar: true}, PrintfArg{Word: total}})...)
			}
		}
		if err := e.panelText(enemy, text); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) panelText(obj FarPtr, text []byte) error {
	buf := e.od(obj, 0x2e)
	if len(text) > 299 {
		text = text[:299]
	}
	e.Mem.StrcpyBytes(buf, text)
	ox, oy := e.ow(obj, 0x1e), e.ow(obj, 0x20)
	e.setOw(obj, 0x22, ox)
	e.setOw(obj, 0x24, oy)
	index := e.objIndex(uint16(e.ob(obj, 0x2b)))
	return e.drawText(index)
}

// battleStep is sub_18937(e, dir, &x, &y).
func (e *Engine) battleStep(ent FarPtr, dir uint16) (int32, int32) {
	x, y := e.osw(ent, 0), e.osw(ent, 2)
	switch dir {
	case 0:
		y--
	case 1:
		y++
	case 2:
		x--
	case 3:
		x++
	}
	v := (e.ob(ent, 0x0e) & 0xf0) + byte(dir)
	e.setOb(ent, 0x0e, v)
	return x, y
}

// battleToward is sub_18995(e, tx, ty): direction towards a target.
func (e *Engine) battleToward(ent FarPtr, tx, ty int32) uint16 {
	ex, ey := e.osw(ent, 0), e.osw(ent, 2)
	if ex != tx && ey != ty {
		if (int32(int16(e.Rand()))*2)/0x8000 == 0 {
			tx = ex
		} else {
			ty = ey
		}
	}
	dir := uint16(e.ob(ent, 0x0e) & 0xf)
	if ex > tx {
		dir = 2
	}
	if ex < tx {
		dir = 3
	}
	if ey > ty {
		dir = 0
	}
	if ey < ty {
		dir = 1
	}
	return dir
}

func (e *Engine) opponentRange(ent FarPtr) (uint16, uint16) {
	if e.ow(ent, 6) < 0xe6 {
		return 0, 3
	}
	return 4, 0x0c
}

// battleAiWeakest is sub_18A15: chase the opponent with the lowest recorded HP.
func (e *Engine) battleAiWeakest(ent FarPtr) (int32, int32) {
	first, last := e.opponentRange(ent)
	bestHp := int32(1000)
	best := uint16(0)
	for s := first; s <= last; s++ {
		kind := e.slotW(s, 6)
		if e.slotW(s, 4) == 0 {
			continue
		}
		hp := int32(int16(e.ow(e.fightRec(kind), 0x21)))
		if hp < bestHp {
			bestHp = hp
			best = s
		}
	}
	target := e.Mem.D(e.slot(best) + 8)
	dir := e.battleToward(ent, e.osw(target, 0), e.osw(target, 2))
	return e.battleStep(ent, dir)
}

// battleNearest is sub_18A5D: nearest opponent by x distance (the original
// compares x twice).
func (e *Engine) battleNearest(ent FarPtr) (int32, int32) {
	first, last := e.opponentRange(ent)
	bx, by := int32(1000), int32(1000)
	ex := e.osw(ent, 0)
	for s := first; s <= last; s++ {
		if e.slotW(s, 4) == 0 {
			continue
		}
		t := e.Mem.D(e.slot(s) + 8)
		if battleAbs(ex-bx) > battleAbs(ex-e.osw(t, 0)) {
			bx = e.osw(t, 0)
			by = e.osw(t, 2)
		}
	}
	return bx, by
}

// battleAiNearest is sub_18AC5: chase the nearest opponent.
func (e *Engine) battleAiNearest(ent FarPtr) (int32, int32) {
	tx, ty := e.battleNearest(ent)
	dir := e.battleToward(ent, tx, ty)
	return e.battleStep(ent, dir)
}

// battleAiRandom is sub_18BB0: random walk.
func (e *Engine) battleAiRandom(ent FarPtr) (int32, int32) {
	r := e.RandN(0x50)
	var dir uint16
	switch {
	case r >= 0 && r <= 4:
		dir = 0
	case r >= 5 && r <= 9:
		dir = 1
	case r >= 10 && r <= 14:
		dir = 2
	case r >= 15 && r <= 19:
		dir = 3
	default:
		dir = uint16(e.ob(ent, 0x0e) & 0xf)
	}
	stepX, stepY := e.battleStep(ent, dir)
	if r > 0x28 {
		return e.osw(ent, 0), e.osw(ent, 2)
	}
	return stepX, stepY
}

// battleAiFlee is sub_18C46: keep away from the nearest opponent.
func (e *Engine) battleAiFlee(ent FarPtr) (int32, int32) {
	tx, ty := e.battleNearest(ent)
	if battleAbs(e.osw(ent, 0)-tx) > 3 && battleAbs(e.osw(ent, 2)-ty) > 3 {
		return e.battleAiRandom(ent)
	}
	dir := e.battleToward(ent, tx, ty) ^ 1
	return e.battleStep(ent, dir)
}

// battleEvent is sub_18D63: random battle event.
func (e *Engine) battleEvent() error {
	chance := e.W(BATTLE_EVENT_CHANCE)
	if chance == 0 {
		return nil
	}
	r := e.RandN(int32(int16(chance)))
	damage := int32(0)
	if r == 1 {
		if err := e.fadeToBank(0, 3); err != nil {
			return err
		}
		if err := e.fadeToBank(0, 1); err != nil {
			return err
		}
		damage = 7
	} else if r < 10 {
		damage = 5
		sprite := uint16(0x1b0)
		if r >= 5 {
			sprite = 0x1b4
		}
		var places [][2]int32
		for id := uint16(0xf0); id < 0xf5; id++ {
			x := e.RandN(0x14) + 0x0a
			y := e.RandN(0x0a) + 4
			places = append(places, [2]int32{x, y})
			e.battlePlace(id, 0, uint16(x), uint16(y))
			ent := e.findEntity(id, 0)
			if ent != 0 {
				e.setOw(ent, 4, sprite)
				v := (e.ob(ent, 0x0f) & 0xf0) + 1
				e.setOb(ent, 0x0f, v)
			}
		}
		view := e.objIndex(6)
		e.SetW(FRAME_COUNTER, 0)
		loops := 0
		for {
			for id := uint16(0xf0); id < 0xf5; id++ {
				ent := e.findEntity(id, 0)
				if ent != 0 {
					v := e.ow(ent, 4) ^ 2
					e.setOw(ent, 4, v)
				}
				if id == 0xf0 {
					loops++
				}
			}
			for {
				ok, err := e.mapFrame(view)
				if err != nil {
					return err
				}
				if ok {
					break
				}
				if err := e.Idle(); err != nil {
					return err
				}
			}
			if e.ShiftState()&1 != 0 || loops >= 2 {
				break
			}
		}
		for k := 0; k < 5; k++ {
			id := uint16(0xf0 + k)
			x, y := places[k][0], places[k][1]
			e.battlePlace(id, 1, uint16(x), uint16(y))
		}
	}
	if damage != 0 {
		for s := uint16(4); s < 0x0d; s++ {
			if e.slotW(s, 4) == 0 {
				continue
			}
			hit := e.RandN(3) + damage
			hp := e.slotSw(s, 4) - hit
			if hp <= 0 {
				e.setSlotW(s, 4, 0)
				id := e.slotW(s, 0)
				e.battlePlace(id, 1, 0, 0)
				e.SetW(FRAME_COUNTER, 0)
				if _, err := e.mapFrame(-1); err != nil {
					return err
				}
			} else {
				e.setSlotW(s, 4, uint16(hp))
			}
			if err := e.battlePanels(s); err != nil {
				return err
			}
		}
	}
	return nil
}

// battleRound is sub_18FD0(mode): I3 - run one battle frame. Returns 1
// victory, 2 defeat / retreat refused, 0 continue.
func (e *Engine) battleRound(mode uint16) (uint16, error) {
	e.SetW(BATTLE_ROUND_MODE, mode)
	if mode == 3 {
		for s := uint16(0); s < 4; s++ {
			kind := e.slotW(s, 6)
			maxHp := int32(int16(e.ow(e.fightRec(kind), 0x23)))
			if e.slotSw(s, 4) < maxHp/2 {
				return 2, nil
			}
		}
	}
	allDown := true
	for s := uint16(4); s < 0x0d; s++ {
		if e.slotW(s, 4) != 0 {
			allDown = false
			break
		}
	}
	if allDown {
		return 1, nil
	}
	e.SetW(BATTLE_EVENT_CHANCE, 0)
	heroAlive := false
	for s := uint16(0); s < 4; s++ {
		if e.slotW(0, 4) != 0 {
			heroAlive = true
		}
		kind := e.slotW(s, 6)
		if e.slotW(s, 4) != 0 && kind != 1 && kind != 3 {
			e.SetW(BATTLE_EVENT_CHANCE, 0x50)
		}
	}
	if !heroAlive {
		return 2, nil
	}
	view := e.objIndex(6)
	e.SetW(BATTLE_MODE, 2)
	ok, err := e.mapFrame(view)
	if err != nil {
		return 0, err
	}
	if !ok {
		e.SetW(BATTLE_MODE, 1)
		return 0, nil
	}
	e.battleHighlight(-1)
	mapPtr := e.Mem.D(BATTLE_MAP)
	ents := e.od(mapPtr, 0x32)
	count := int32(e.ob(mapPtr, 0x26))
	for i := int32(0); i < count; i++ {
		ent := ptrAdd(ents, i*EntitySize)
		divider := uint16(e.ob(ent, 0x0f) & 0xf)
		if divider != 0 && e.W(FRAME_COUNTER)%divider == 0 {
			v := e.ow(ent, 4) ^ 2
			e.setOw(ent, 4, v)
		}
	}
	for di := uint16(0); di < 0x0d; di++ {
		kind := e.slotW(di, 6)
		ent := e.Mem.D(e.slot(di) + 8)
		rec := e.fightRec(kind)
		if e.slotW(di, 4) == 0 || ent == 0 {
			continue
		}
		divider := uint16(e.ob(ent, 0x0f) & 0xf)
		if divider == 0 || e.W(FRAME_COUNTER)%divider != 0 {
			continue
		}
		v := e.ow(ent, 4) ^ 2
		e.setOw(ent, 4, v)
		if e.slotW(di, 2) == 1 {
			e.Mem.Memcpy(ent, dsPtr(e.slot(di)+0x0c), 0x11)
			e.setSlotW(di, 2, 0)
			continue
		}
		target := int32(0)
		if e.ow(rec, 0x1b) == 1 || e.B(BATTLE_AUTO_BATTLE) == 1 {
			ai := int32(int16(e.ow(rec, 0x1d)))
			if ai >= 10 {
				if int32(int16(e.ow(rec, 0x21))) > int32(int16(e.ow(rec, 0x23)))/3 {
					ai -= 10
				} else {
					ai = 3
				}
			}
			var nx, ny int32
			for {
				if ai != 2 && e.RandN(0x0a) == 0 {
					ai = 2
				}
				switch ai {
				case 0:
					nx, ny = e.battleAiWeakest(ent)
				case 1:
					nx, ny = e.battleAiNearest(ent)
				case 2:
					nx, ny = e.battleAiRandom(ent)
				case 3:
					nx, ny = e.battleAiFlee(ent)
				default:
					nx, ny = e.osw(ent, 0), e.osw(ent, 2)
				}
				if ai == 2 {
					break
				}
				tiles := e.od(mapPtr, 0x2e)
				tile := e.Mem.Rw(ptrAdd(tiles, (ny*e.osw(mapPtr, 0)+nx)*2))
				if (tile>>9)&3 == 0 {
					break
				}
				var turn uint16
				switch e.ob(ent, 0x0e) & 0xf {
				case 0:
					turn = 3
				case 1:
					turn = 2
				case 3:
					turn = 1
				default:
					turn = 0
				}
				v := (e.ob(ent, 0x0e) & 0xf0) + byte(turn)
				e.setOb(ent, 0x0e, v)
				ai = 2
			}
			target = e.entityStep(ent, mapPtr, nx, ny)
		} else {
			moved, err := e.playerMove(ent)
			if err != nil {
				return 0, err
			}
			if moved == 5 {
				target = int32(e.W(INTERACT_ID))
			}
		}
		valid := (di < 3 && target < 0xe6) || (di > 3 && target >= 0xe6)
		if target < 1 || !valid {
			continue
		}
		victim := uint16(0)
		for victim < 0x0d {
			if int32(e.slotW(victim, 0)) == target {
				break
			}
			victim++
		}
		if victim >= 0x0d {
			continue
		}
		victimRec := e.fightRec(e.slotW(victim, 6))
		e.battleHighlight(int32(victim))
		var damage int32
		if mode == 1 && di > 3 {
			damage = e.slotSw(victim, 4) / 10
		} else if mode == 2 && di < 4 {
			damage = 0
		} else {
			diff := int32(int16(e.ow(victimRec, 0x1f))) - int32(int16(e.ow(rec, 0x1f)))
			maxHp := int32(int16(e.ow(victimRec, 0x23)))
			var d int32
			if diff == 0 {
				d = maxHp / 0x0a
			} else if diff > 0 {
				d = maxHp / 0x0f
			} else {
				d = maxHp / 5
			}
			if di > 3 {
				divisor := int32(e.Sw(BATTLE_DIFFICULTY))
				if divisor < 1 {
					divisor = 1
				}
				d = d * 10 / divisor
			}
			if d == 0 {
				damage = 1
			} else {
				damage = d
			}
		}
		hp := e.slotSw(victim, 4) - damage
		e.setSlotW(victim, 4, uint16(hp))
		if e.slotW(victim, 2) != 0 {
			ve := e.Mem.D(e.slot(victim) + 8)
			v := e.ob(ve, 0x0e) & 0xf0
			e.setOb(ve, 0x0e, v)
		}
		if hp <= 0 {
			e.battlePlace(uint16(target), 1, 0, 0)
			e.setSlotW(victim, 4, 0)
			if _, err := e.objRaise(6); err != nil {
				return 0, err
			}
			e.SetW(FRAME_COUNTER, 0)
			if _, err := e.mapFrame(-1); err != nil {
				return 0, err
			}
		}
		if err := e.battlePanels(victim); err != nil {
			return 0, err
		}
		if err := e.battleEvent(); err != nil {
			return 0, err
		}
		if e.slotW(victim, 2) == 0 {
			e.setSlotW(victim, 2, 1)
			ve := e.Mem.D(e.slot(victim) + 8)
			e.Mem.Memcpy(dsPtr(e.slot(victim)+0x0c), ve, 0x11)
			var sprite uint16
			if victim > 3 {
				sprite = e.W(0x4FC + victim*2)
			} else {
				switch e.slotW(victim, 6) {
				case 1:
					sprite = 0xf0
				case 2:
					sprite = 0xf4
				case 3:
					sprite = 0xf8
				case 4:
					sprite = 0xfc
				case 5:
					sprite = 0x110
				default:
					sprite = e.ow(ve, 4)
				}
			}
			e.setOw(ve, 4, sprite)
			v := e.ob(ve, 0x0e) & 0xf0
			e.setOb(ve, 0x0e, v)
		}
	}
	e.SetW(BATTLE_MODE, 1)
	return 0, nil
}
