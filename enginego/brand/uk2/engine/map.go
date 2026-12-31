// 地图与角色（seg015）。
//
// 地图是 .MAP 文件里的 0x3A 字节头，后面依次是图块字、17 字节实体和
// 10 字节触发器。地图视图是窗口对象：内容例程把每个可见的 16x16 单元
// 由基础图块集（dword_27110）、最多两个覆盖图块集（dword_27114）里的
// 角色精灵和图块的亮度掩码合成出来。
//
// 实体记录：+0 x、+2 y、+4 精灵基号、+6 id、+0C 地图 id、+0D AI、
// +0E 高半字节高度等级 / 低半字节朝向、+0F 高半字节封锁方向 / 低半字节
// 速度分频、+10 标志（1/2 静止、4 玩家、8 AI 目标）。
package engine

import "bytes"

// EntitySize 是一条实体记录的字节数。
const EntitySize = 0x11

// mapHeader 是 .MAP 文件头的字节数。
const mapHeader = 0x3a

// 碰撞辅助例程的全局暂存字。
const (
	mapTileIndex    uint16 = 0x27146 - dsBase
	mapTileChip     uint16 = 0x27108 - dsBase
	mapTileLayer    uint16 = 0x27106 - dsBase
	mapTileOccupied uint16 = 0x270FE - dsBase
	mapTileTrigger  uint16 = 0x27100 - dsBase
	mapHitType      uint16 = 0x27102 - dsBase
	mapHitSprite    uint16 = 0x27104 - dsBase
	mapHitEntity    uint16 = 0x2715A - dsBase
	mapHitTrigger   uint16 = 0x27156 - dsBase
	mapName         uint16 = 0x2712A - dsBase
	mapMovePref     uint16 = 0x2714A - dsBase
	mapBattleMode   uint16 = 0x27150 - dsBase
	mapMoveTargetX  uint16 = 0x2907A - dsBase
	mapMoveTargetY  uint16 = 0x2907C - dsBase
	mapW23B5C       uint16 = 0x23B5C - dsBase
)

// entities 返回全局实体表与数量。
func (e *Engine) entities() (FarPtr, int32) {
	return e.Mem.D(ENTITIES), int32(e.W(ENTITY_COUNT))
}

// mapEntities 返回地图自己的实体表与数量。
func (e *Engine) mapEntities(mapPtr FarPtr) (FarPtr, int32) {
	return e.od(mapPtr, 0x32), int32(e.ob(mapPtr, 0x26))
}

// mapLoad 是 sub_1CC8D(name, own_tiles)：装入一个 MAP（F0 / FG）。
func (e *Engine) mapLoad(name []byte, ownTiles uint16) (FarPtr, error) {
	cursor := e.cursorShow(0)
	padded := append([]byte(nil), trimName(name)...)
	if len(padded) > 13 {
		padded = padded[:13]
	}
	for len(padded) < 13 {
		padded = append(padded, ' ')
	}
	e.Mem.StrcpyBytes(dsPtr(mapName), padded)
	data, err := e.readResource(name)
	if err != nil {
		return 0, err
	}
	mapPtr := e.Mem.Alloc(mapHeader)
	header := data
	if len(header) > mapHeader {
		header = header[:mapHeader]
	}
	e.Mem.WriteBytes(mapPtr, header)
	// chunk 对应 Rust 的 bytes.get(from..to).unwrap_or(&[])。
	chunk := func(from, to int32) []byte {
		if from < 0 || int(from) > len(data) {
			return nil
		}
		if int(to) > len(data) {
			to = int32(len(data))
		}
		if to < from {
			to = from
		}
		return data[from:to]
	}
	at := int32(mapHeader)
	tileBytes := int(e.ow(mapPtr, 0x24))
	var tiles FarPtr
	if ownTiles == 0 {
		tiles = e.Mem.D(SHARED_TILES)
	} else {
		tiles = e.Mem.Alloc(tileBytes)
	}
	e.setOd(mapPtr, 0x2e, tiles)
	e.Mem.WriteBytes(tiles, chunk(at, at+int32(tileBytes)))
	at += int32(tileBytes)
	e.setOd(mapPtr, 0x32, 0)
	entityBytes := int(e.ob(mapPtr, 0x26)) * int(EntitySize)
	if entityBytes > 0 {
		p := e.Mem.Alloc(entityBytes)
		e.Mem.WriteBytes(p, chunk(at, at+int32(entityBytes)))
		e.setOd(mapPtr, 0x32, p)
	}
	at += int32(entityBytes)
	e.setOd(mapPtr, 0x36, 0)
	triggerBytes := int(e.ob(mapPtr, 0x28)) * 10
	if triggerBytes > 0 {
		p := e.Mem.Alloc(triggerBytes)
		e.Mem.WriteBytes(p, chunk(at, at+int32(triggerBytes)))
		e.setOd(mapPtr, 0x36, p)
	}
	list, count := e.entities()
	var player FarPtr
	for i := int32(0); i < count; i++ {
		ent := ptrAdd(list, i*EntitySize)
		if e.ob(ent, 0x10)&4 != 0 {
			player = ent
			break
		}
	}
	e.Mem.SetD(PLAYER, player)
	e.SetW(FRAME_COUNTER, 0)
	e.SetW(W_27144, 0)
	e.accessBack()
	if ownTiles == 0 {
		base := e.Mem.Cstr(ptrAdd(mapPtr, 4))
		overlay := e.Mem.Cstr(ptrAdd(mapPtr, 0x14))
		baseBuf := e.Mem.D(CHIP_BASE)
		overlayBuf := e.Mem.D(CHIP_OVERLAY)
		if _, err := e.pdtToCells(base, baseBuf); err != nil {
			return 0, err
		}
		if _, err := e.pdtToCells(overlay, overlayBuf); err != nil {
			return 0, err
		}
	}
	e.Vram.ClearPlanes(0x0f)
	bg := e.Mem.Cstr(dsPtr(BG_NAME))
	if err := e.pdtShow(trimName(bg)); err != nil {
		return 0, err
	}
	e.accessFront()
	e.cursorShow(cursor)
	return mapPtr, nil
}

// freeObjMap 是 sub_1CBFD：释放对象的地图资源。
func (e *Engine) freeObjMap(obj FarPtr) {
	if obj == 0 {
		return
	}
	mapPtr := e.od(obj, 0x4e)
	if mapPtr == 0 {
		return
	}
	entities := e.od(mapPtr, 0x32)
	triggers := e.od(mapPtr, 0x36)
	e.Mem.Free(entities)
	e.Mem.Free(triggers)
	tiles := e.od(mapPtr, 0x2e)
	if tiles != e.Mem.D(SHARED_TILES) {
		e.Mem.Free(tiles)
	}
	e.Mem.Free(mapPtr)
	e.setOd(obj, 0x4e, 0)
}

// mapCenterView 是 sub_1CEC9(obj, x, y)：把地图视图居中到一个单元。
func (e *Engine) mapCenterView(obj FarPtr, x, y uint16) {
	if obj == 0 {
		return
	}
	mapPtr := e.od(obj, 0x4e)
	if mapPtr == 0 {
		return
	}
	cols := e.osw(obj, 0x12) / 2
	rows := e.osw(obj, 0x14) / 16
	cx := int32(int16(x)) - cols/2
	cy := int32(int16(y)) - rows/2
	mw := e.osw(mapPtr, 0)
	mh := e.osw(mapPtr, 2)
	if cx+cols > mw {
		cx = mw - cols
	}
	if mh < cy+rows {
		cy = mh - rows
	}
	if cx < 0 {
		cx = 0
	}
	if cy < 0 {
		cy = 0
	}
	e.setOsw(obj, 0x22, cx)
	e.setOsw(obj, 0x24, cy)
}

// mapAttach 是 sub_1CF65(id, map, name)：把地图挂到视图对象上（F5）。
func (e *Engine) mapAttach(id uint16, mapPtr FarPtr, name []byte) error {
	obj := e.objPtr(id)
	if obj == 0 {
		var err error
		obj, err = e.windowDefault(id)
		if err != nil {
			return err
		}
	}
	if e.od(obj, 0x4e) != 0 {
		e.freeObjMap(obj)
	}
	e.setOd(obj, 0x4e, mapPtr)
	e.setOd(obj, 0, contentMapView)
	stored := name
	if len(stored) > 19 {
		stored = stored[:19]
	}
	e.Mem.StrcpyBytes(ptrAdd(obj, 0x3a), stored)
	visible := e.ow(obj, 0x28) & objFlagVisible
	si := (e.osw(mapPtr, 0) * 2) &^ 1
	if si > 0x50 {
		si = 0x50
	}
	di := (e.osw(mapPtr, 2) * 16) &^ 0xf
	if di > 0x190 {
		di = 0x190
	}
	if e.osw(obj, 0x12) >= si || e.osw(obj, 0x14) >= di {
		if err := e.objClose(id, 0); err != nil {
			return err
		}
		x := e.osw(obj, 0x0a) + si
		y := e.osw(obj, 0x0c) + di
		e.setOsw(obj, 0x0e, x)
		e.setOsw(obj, 0x10, y)
		e.setOsw(obj, 0x12, si)
		e.setOsw(obj, 0x14, di)
	}
	e.setOsw(obj, 0x1a, si)
	e.setOsw(obj, 0x1c, di)
	e.setOw(obj, 0x22, 0)
	e.setOw(obj, 0x24, 0)
	if visible != 0 {
		raised, err := e.objRaise(id)
		if err != nil {
			return err
		}
		if raised == 0 {
			index := e.objIndex(id)
			if _, err := e.objRedraw(index); err != nil {
				return err
			}
		}
	}
	player := e.Mem.D(PLAYER)
	if player != 0 && e.ob(player, 0x0c) == e.ob(mapPtr, 0x27) {
		px, py := e.ow(player, 0), e.ow(player, 2)
		e.mapCenterView(obj, px, py)
	}
	e.SetW(W_27152, 0)
	e.cellBuffersSwap()
	e.mapFillCells(obj)
	return nil
}

// findEntity 是 sub_1D0D0(id, map)：按 id 找实体。
func (e *Engine) findEntity(id uint16, mapPtr FarPtr) FarPtr {
	list, count := e.entities()
	for i := int32(0); i < count; i++ {
		ent := ptrAdd(list, i*EntitySize)
		if e.ow(ent, 6) == id {
			return ent
		}
	}
	if mapPtr != 0 {
		list, count := e.mapEntities(mapPtr)
		for i := int32(0); i < count; i++ {
			ent := ptrAdd(list, i*EntitySize)
			if e.ow(ent, 6) == id {
				return ent
			}
		}
	}
	return 0
}

// entityQuery 是 sub_1BC6E：F4 实体查询，返回 (x, y, 地图 id, 朝向, 位置)，
// 位置 0 = 全局表、1 = 地图、2 = 未找到。
func (e *Engine) entityQuery(id uint16) (uint16, uint16, uint16, uint16, uint16) {
	var ent FarPtr
	if id == 1000 {
		ent = e.Mem.D(PLAYER)
	} else {
		ent = e.findEntity(id, 0)
	}
	if ent != 0 {
		return e.ow(ent, 0), e.ow(ent, 2),
			uint16(e.ob(ent, 0x0c)), uint16(e.ob(ent, 0x0e) & 0xf), 0
	}
	for index := int32(0); index < e.objCount(); index++ {
		obj := e.objAt(index)
		if e.ow(obj, 0x28)&objFlagVisible == 0 {
			continue
		}
		mapPtr := e.od(obj, 0x4e)
		if mapPtr == 0 {
			continue
		}
		ent := e.findEntity(id, mapPtr)
		if ent != 0 {
			return e.ow(ent, 0), e.ow(ent, 2),
				uint16(e.ob(ent, 0x0c)), uint16(e.ob(ent, 0x0e) & 0xf), 1
		}
	}
	return 0, 0, 0, 0, 2
}

// entityUpdate 是 sub_1BD89(values)：FA 实体更新。
func (e *Engine) entityUpdate(values []uint16) {
	apply := func(ent FarPtr) {
		if values[0] != 1000 {
			e.setOw(ent, 0, values[0])
		}
		if values[1] != 1000 {
			e.setOw(ent, 2, values[1])
		}
		if values[2] != 1000 {
			e.setOb(ent, 0x0c, byte(values[2]))
		}
		dir := (e.ob(ent, 0x0e) & 0xf0) + byte(values[4]&0x0f)
		e.setOb(ent, 0x0e, dir)
		frame := e.ow(ent, 4) ^ 2
		e.setOw(ent, 4, frame)
		e.SetW(FRAME_COUNTER, 0)
		e.SetW(W_27144, 0)
	}
	list, count := e.entities()
	for i := int32(0); i < count; i++ {
		ent := ptrAdd(list, i*EntitySize)
		if e.ow(ent, 6) == values[3] {
			apply(ent)
			return
		}
	}
	for index := int32(0); index < e.objCount(); index++ {
		obj := e.objAt(index)
		mapPtr := e.od(obj, 0x4e)
		if mapPtr == 0 {
			continue
		}
		list, count := e.mapEntities(mapPtr)
		for i := int32(0); i < count; i++ {
			ent := ptrAdd(list, i*EntitySize)
			if e.ow(ent, 6) == values[3] {
				apply(ent)
				return
			}
		}
	}
}

// mapSetTile 是 sub_1C2E3：FB 图块更新。
func (e *Engine) mapSetTile(x, y uint16, mapPtr FarPtr, chip, layer uint16) {
	if mapPtr == 0 || e.ow(mapPtr, 0) <= x || e.ow(mapPtr, 2) <= y {
		return
	}
	index := y*e.ow(mapPtr, 0) + x
	tiles := e.od(mapPtr, 0x2e)
	at := ptrAdd(tiles, int32(index)*2)
	old := e.Mem.Rw(at)
	if chip > 0x1ff {
		chip = old & 0x1ff
	}
	if layer > 3 {
		layer = (old >> 9) & 3
	}
	e.Mem.Ww(at, (layer<<9)+chip+(old&0xf800))
}

// mapSetTrigger 是 FC / FD：给所有匹配的触发器 id 设置 +8 字节。
func (e *Engine) mapSetTrigger(id, trigger uint16, value byte) {
	obj := e.objPtr(id)
	if obj == 0 {
		return
	}
	mapPtr := e.od(obj, 0x4e)
	if mapPtr == 0 {
		return
	}
	triggers := e.od(mapPtr, 0x36)
	for i := int32(0); i < int32(e.ob(mapPtr, 0x28)); i++ {
		t := ptrAdd(triggers, i*10)
		if e.ow(t, 4) == trigger {
			e.setOb(t, 8, value)
		}
	}
}

// tileInfo 是 sub_1D671：读图块字并解码属性。
func (e *Engine) tileInfo(mapPtr FarPtr, x, y int32) uint16 {
	index := int32(int16(y))*int32(int16(e.ow(mapPtr, 0))) + x
	e.SetW(mapTileIndex, uint16(index))
	tiles := e.od(mapPtr, 0x2e)
	tile := e.Mem.Rw(ptrAdd(tiles, index*2))
	e.SetW(mapTileChip, tile&0x21ff)
	e.SetW(mapTileLayer, (tile>>9)&3)
	e.SetW(mapTileOccupied, tile&0x1000)
	e.SetW(mapTileTrigger, tile&0x800)
	return tile
}

// entityAt 是 sub_1D146(x, y, map, start, global)：找一个 2x2 足迹覆盖
// 该单元的实体。
func (e *Engine) entityAt(x, y int32, mapPtr FarPtr, start int32, global bool) int32 {
	e.Mem.SetD(mapHitEntity, 0)
	e.SetW(mapHitType, 0)
	var list FarPtr
	var count int32
	if global {
		list, count = e.entities()
		if list == 0 {
			return -1
		}
	} else {
		list, count = e.mapEntities(mapPtr)
	}
	mapID := e.ob(mapPtr, 0x27)
	dx := start
	found := int32(-1)
	for dx < count {
		ent := ptrAdd(list, dx*EntitySize)
		e.Mem.SetD(mapHitEntity, ent)
		if e.ob(ent, 0x0c) == mapID {
			ex := e.osw(ent, 0)
			ey := e.osw(ent, 2)
			sprite := e.ow(ent, 4)
			var kind uint16
			if ex == x && ey == y {
				kind = 3
			} else if ex == x && ey-1 == y {
				sprite -= 0x20
				kind = 1
			} else if ex+1 == x && ey == y {
				sprite++
				kind = 4
			} else if ex+1 == x && ey-1 == y {
				sprite -= 0x1f
				kind = 2
			}
			if kind != 0 {
				e.SetW(mapHitType, kind)
				dir := uint16(e.ob(ent, 0x0e)&0xf) * 4
				e.SetW(mapHitSprite, sprite+dir)
				found = dx
				break
			}
		}
		dx++
	}
	if found == -1 {
		e.Mem.SetD(mapHitEntity, 0)
	}
	return found
}

// triggerAt 是 sub_1D279：单元上的触发器 id（0 = 没有）。
func (e *Engine) triggerAt(x, y int32, mapPtr FarPtr) uint16 {
	triggers := e.od(mapPtr, 0x36)
	count := int32(e.ob(mapPtr, 0x28))
	var id uint16
	var hit FarPtr
	for i := int32(0); i < count; i++ {
		t := ptrAdd(triggers, i*10)
		if int32(int16(e.ow(t, 0))) == x && int32(int16(e.ow(t, 2))) == y {
			id = e.ow(t, 4)
			hit = t
			break
		}
	}
	if id == 0 {
		hit = 0
	}
	e.Mem.SetD(mapHitTrigger, hit)
	return id
}

// mapCollide 是 sub_1C356(x, y, entity, map)：0 可走、4 被挡、5 撞到实体、
// 6 踩到已激活的触发器。
func (e *Engine) mapCollide(x, y int32, entity, mapPtr FarPtr) uint16 {
	for dx := int32(0); dx < 2; dx++ {
		e.tileInfo(mapPtr, x+dx, y)
		height := uint16(e.ob(entity, 0x0e) >> 4)
		if height < e.W(mapTileLayer) {
			return 4
		}
		if e.W(mapTileOccupied) != 0 {
			for _, global := range []bool{false, true} {
				start := int32(0)
				for {
					hit := e.entityAt(x+dx, y, mapPtr, start, global) + 1
					start = hit
					if hit <= 0 {
						break
					}
					other := e.Mem.D(mapHitEntity)
					if e.W(mapHitType) > 2 && e.ow(other, 6) != e.ow(entity, 6) {
						e.SetW(INTERACT_ID, e.ow(other, 6))
						ox := e.osw(other, 0)
						oy := e.osw(other, 2)
						otherDir := e.ob(other, 0x0e)
						dist := ox - e.osw(entity, 0)
						if dist < 0 {
							dist = -dist
						}
						battle := e.W(mapBattleMode) == 2
						var mine, theirs uint16
						if e.osw(entity, 2) <= oy && dist < 2 {
							mine, theirs = 1, 0
						} else if e.osw(entity, 2) > oy && dist < 2 {
							mine, theirs = 0, 1
						} else if e.osw(entity, 0) <= ox {
							mine, theirs = 3, 2
						} else {
							mine, theirs = 2, 3
						}
						dir := (e.ob(entity, 0x0e) & 0xf0) + byte(mine)
						e.setOb(entity, 0x0e, dir)
						if !battle {
							e.setOb(other, 0x0e, (otherDir&0xf0)+byte(theirs))
						}
						return 5
					}
				}
			}
		}
		if e.W(mapTileTrigger) != 0 {
			id := e.triggerAt(x+dx, y, mapPtr)
			e.SetW(INTERACT_ID, id)
			t := e.Mem.D(mapHitTrigger)
			if t != 0 && e.ob(t, 8) == 0 {
				return 6
			}
		}
	}
	return 0
}

// playerMove 是 sub_1C535(entity)：按键或鼠标驱动的玩家移动。
func (e *Engine) playerMove(entity FarPtr) (uint16, error) {
	if e.W(MAP_ACTIVE) != 1 {
		return 0, nil
	}
	foundIndex := int32(-1)
	var obj, mapPtr FarPtr
	for index := int32(0); index < e.objCount(); index++ {
		candidate := e.objAt(index)
		m := e.od(candidate, 0x4e)
		if e.ow(candidate, 0x28)&objFlagNoFree == 0 &&
			m != 0 &&
			e.ob(m, 0x27) == e.ob(entity, 0x0c) &&
			e.ow(candidate, 0x28)&objFlagVisible != 0 {
			foundIndex, obj, mapPtr = index, candidate, m
			break
		}
	}
	if foundIndex == -1 {
		return 0, nil
	}
	if e.objCount()-1 != foundIndex {
		id := uint16(e.ob(obj, 0x2b))
		if _, err := e.objRaise(id); err != nil {
			return 0, err
		}
	}
	keys := e.DirectionKeys()
	si := e.osw(entity, 0)
	di := e.osw(entity, 2)
	if keys != 0 {
		var dir byte
		if keys&1 != 0 {
			di--
			dir = 0
		}
		if keys&2 != 0 {
			di++
			dir = 1
		}
		if keys&4 != 0 {
			si--
			dir = 2
		}
		if keys&8 != 0 {
			si++
			dir = 3
		}
		v := (e.ob(entity, 0x0e) & 0xf0) + dir
		e.setOb(entity, 0x0e, v)
	} else {
		if e.W(LEFT_PRESSES) == 2 {
			e.SetW(mapMoveTargetX, uint16(int32(e.Sw(LEFT_PRESS_X))/8))
			e.SetW(mapMoveTargetY, e.W(LEFT_PRESS_Y))
			e.SetW(W_27144, 1)
		} else if e.W(LEFT_HELD) != 0 {
			e.SetW(mapMoveTargetX, uint16(int32(e.Sw(MOUSE_X))/8))
			e.SetW(mapMoveTargetY, e.W(MOUSE_Y))
			e.SetW(W_27144, 1)
		}
		if e.W(W_27144) == 0 || e.W(LEFT_HELD) == 0 {
			return 0, nil
		}
		tx := int32(e.Sw(mapMoveTargetX))
		ty := int32(e.Sw(mapMoveTargetY))
		if !(e.osw(obj, 0x0a) <= tx &&
			e.osw(obj, 0x0e) > tx &&
			e.osw(obj, 0x0c) <= ty &&
			e.osw(obj, 0x10) > ty) {
			e.SetW(W_27144, 0)
			return 0, nil
		}
		cx := e.osw(obj, 0x22) + (tx-e.osw(obj, 0x0a))/2
		cy := e.osw(obj, 0x24) + (ty-e.osw(obj, 0x0c))/16
		dir := int32(-1)
		if e.W(mapMovePref) != 0 {
			if di-1 > cy {
				di++
				dir = 1
			}
			if di < cy {
				di--
				dir = 0
			}
			if si > cx {
				si++
				dir = 3
			}
			if si+1 < cx {
				si--
				dir = 2
			}
		} else {
			if di < cy {
				di++
				dir = 1
			}
			if di-1 > cy {
				di--
				dir = 0
			}
			if si+1 < cx {
				si++
				dir = 3
			}
			if si > cx {
				si--
				dir = 2
			}
		}
		if dir != -1 {
			v := (e.ob(entity, 0x0e) & 0xf0) + byte(dir)
			e.setOb(entity, 0x0e, v)
		} else {
			e.SetW(W_27144, 0)
		}
	}
	if si < 0 || e.osw(mapPtr, 0) <= si {
		si = e.osw(entity, 0)
	}
	if di < 0 || e.osw(mapPtr, 2) <= di {
		di = e.osw(entity, 2)
	}
	if e.osw(entity, 0) == si && e.osw(entity, 2) == di {
		e.SetW(W_27144, 0)
		return 3, nil
	}
	result := e.mapCollide(si, di, entity, mapPtr)
	if result == 4 {
		ey := e.osw(entity, 2)
		result = e.mapCollide(si, ey, entity, mapPtr)
		if result == 0 || result == 6 {
			di = ey
		}
		if result == 4 {
			ex := e.osw(entity, 0)
			result = e.mapCollide(ex, di, entity, mapPtr)
			if result == 0 || result == 6 {
				si = ex
			}
			if result == 4 {
				si = ex
				di = e.osw(entity, 2)
			}
		}
		dir := int32(-1)
		if e.osw(entity, 2) < di {
			dir = 1
		}
		if e.osw(entity, 2) > di {
			dir = 0
		}
		if e.osw(entity, 0) < si {
			dir = 3
		}
		if e.osw(entity, 0) > si {
			dir = 2
		}
		if dir != -1 {
			v := (e.ob(entity, 0x0e) & 0xf0) + byte(dir)
			e.setOb(entity, 0x0e, v)
		}
	}
	if result == 5 {
		return 5, nil
	}
	if result == 4 {
		return 4, nil
	}
	e.setOsw(entity, 0, si)
	e.setOsw(entity, 2, di)
	cols := e.osw(obj, 0x12) / 2
	scrollX := e.osw(obj, 0x22)
	if scrollX+0x11 > si {
		if scrollX > 0 {
			e.setOsw(obj, 0x22, scrollX-1)
		}
	} else if scrollX+cols-0x11 < si && scrollX+cols < e.osw(mapPtr, 0) {
		e.setOsw(obj, 0x22, scrollX+1)
	}
	rows := e.osw(obj, 0x14) / 16
	scrollY := e.osw(obj, 0x24)
	if scrollY+8 > di {
		if scrollY > 0 {
			e.setOsw(obj, 0x24, scrollY-1)
		}
	} else if scrollY+rows-8 < di && e.osw(mapPtr, 2) > scrollY+rows {
		e.setOsw(obj, 0x24, scrollY+1)
	}
	return result, nil
}

// entityPlan 是 sub_1D71C(entity)：NPC 行走规划。返回目标单元；
// 第三个结果为假表示实体不动。
func (e *Engine) entityPlan(ent FarPtr) (int32, int32, bool) {
	abs := func(v int32) int32 { return max(v, -v) }
	if e.ob(ent, 0x10)&3 != 0 {
		return 0, 0, false
	}
	si := e.osw(ent, 0)
	di := e.osw(ent, 2)
	mapID := e.ob(ent, 0x0c)
	ai := e.ob(ent, 0x0d)
	id := e.ow(ent, 6)
	wander := false
	if ai != 0 {
		list, count := e.entities()
		rng := int32(ai & 0x0f)
		bestX, bestY, bestIndex := int32(1000), int32(1000), int32(-1)
		for i := int32(0); i < count; i++ {
			t := ptrAdd(list, i*EntitySize)
			if e.ob(t, 0x10)&8 != 0 && e.ob(t, 0x0c) == mapID && e.ow(t, 6) != id {
				dx := abs(si - e.osw(t, 0))
				dy := abs(di - e.osw(t, 2))
				if dx < bestX && dy < bestY {
					bestX, bestY, bestIndex = dx, dy, i
				}
			}
		}
		if bestX == 1000 {
			wander = true
		} else {
			t := ptrAdd(list, bestIndex*EntitySize)
			dx := si - e.osw(t, 0)
			dy := di - e.osw(t, 2)
			if ai&0x20 != 0 && abs(dx) > 0 && abs(dy) > 0 {
				wander = true
			}
			if abs(dx) > rng || abs(dy) > rng {
				wander = true
			}
			if !wander {
				dir := int32(e.ob(ent, 0x0e) & 0xf)
				if dx > 0 {
					si--
					dir = 2
				}
				if dx < 0 {
					si++
					dir = 3
				}
				if dy > 0 {
					di--
					dir = 0
				}
				if dy < 0 {
					di++
					dir = 1
				}
				v := (e.ob(ent, 0x0e) & 0xf0) + byte(dir)
				e.setOb(ent, 0x0e, v)
			}
		}
	}
	if e.ob(ent, 0x0d) == 0 || wander {
		r := e.RandN(0x1e)
		if r < 4 {
			v := (e.ob(ent, 0x0e) & 0xf0) + byte(r)
			e.setOb(ent, 0x0e, v)
		}
		bit := uint16(1) << (uint16(e.ob(ent, 0x0e)&0xf) + 4)
		if uint16(e.ob(ent, 0x0f))&bit != 0 {
			return 0, 0, false
		}
		switch bit {
		case 0x10:
			di--
		case 0x20:
			di++
		case 0x40:
			si--
		case 0x80:
			si++
		}
	}
	return si, di, true
}

// entityStep 是 sub_1D95F(entity, map, x, y)：目标单元空闲时移动 NPC。
func (e *Engine) entityStep(ent FarPtr, mapPtr FarPtr, x, y int32) int32 {
	if x < 1 || y < 1 || e.osw(mapPtr, 0)-1 <= x || e.osw(mapPtr, 2)-1 <= y {
		return -3
	}
	for dx := int32(0); dx < 2; dx++ {
		e.tileInfo(mapPtr, x+dx, y)
		if uint16(e.ob(ent, 0x0e)>>4) < e.W(mapTileLayer) {
			r := byte(e.RandN(3))
			v := (e.ob(ent, 0x0e) & 0xf0) + r
			e.setOb(ent, 0x0e, v)
			return -4
		}
		if e.W(mapTileOccupied) != 0 {
			for _, global := range []bool{false, true} {
				start := int32(0)
				for {
					hit := e.entityAt(x+dx, y, mapPtr, start, global) + 1
					start = hit
					if hit <= 0 {
						break
					}
					other := e.Mem.D(mapHitEntity)
					if e.W(mapHitType) > 2 && e.ow(other, 6) != e.ow(ent, 6) {
						// 原版把挡路角色的 id 放在 AX 里返回。
						return int32(e.ow(other, 6))
					}
				}
			}
		}
	}
	e.setOsw(ent, 0, x)
	e.setOsw(ent, 2, y)
	return 0
}

// mapUpdateEntities 是 sub_1DA67(obj, pass)：动画 / 移动一个视图的实体。
func (e *Engine) mapUpdateEntities(obj FarPtr, mapList bool) (bool, error) {
	id := e.ob(obj, 0x2b)
	if id >= 0x96 && id <= 0xef {
		return true, nil
	}
	mapPtr := e.od(obj, 0x4e)
	mapID := e.ob(mapPtr, 0x27)
	var list FarPtr
	var count int32
	if mapList {
		list, count = e.mapEntities(mapPtr)
	} else {
		list, count = e.entities()
	}
	for i := int32(0); i < count; i++ {
		ent := ptrAdd(list, i*EntitySize)
		if e.ob(ent, 0x0c) != mapID {
			continue
		}
		divider := uint16(e.ob(ent, 0x0f) & 0xf)
		if divider == 0 || e.W(FRAME_COUNTER)%divider != 0 {
			continue
		}
		frame := e.ow(ent, 4) ^ 2
		e.setOw(ent, 4, frame)
		if e.W(MAP_ACTIVE) == 2 {
			continue
		}
		if e.ob(ent, 0x10)&4 != 0 {
			result, err := e.playerMove(ent)
			if err != nil {
				return false, err
			}
			if result == 5 {
				e.SetW(W_27144, 0)
			}
			if result == 5 || result == 6 {
				e.SetW(MAP_EVENT, result)
				return false, nil
			}
		} else if x, y, ok := e.entityPlan(ent); ok {
			e.entityStep(ent, mapPtr, x, y)
		}
	}
	return true, nil
}

// cellBuffer 返回第 which 张单元缓冲。
func (e *Engine) cellBuffer(which uint16) FarPtr {
	return e.Mem.D(MAP_CELLS + (which&1)*4)
}

// cellBuffersSwap 是 sub_1D2D9：切换单元缓冲并清空新的那张。
func (e *Engine) cellBuffersSwap() {
	sel := e.W(MAP_CELL_SEL) ^ 1
	e.SetW(MAP_CELL_SEL, sel)
	buf := e.cellBuffer(sel)
	e.Mem.Memset(buf, 0, 10000)
}

// mapFillCells 是 sub_1D305(obj)：填当前视图的单元缓冲。
func (e *Engine) mapFillCells(obj FarPtr) {
	cells := e.cellBuffer(e.W(MAP_CELL_SEL))
	owner := uint16(e.ob(obj, 0x2b))
	mapPtr := e.od(obj, 0x4e)
	if mapPtr == 0 {
		return
	}
	tiles := e.od(mapPtr, 0x2e)
	mapID := e.ob(mapPtr, 0x27)
	x1 := e.osw(obj, 0x0a)
	y1 := e.osw(obj, 0x0c)
	cols := e.osw(obj, 0x12) / 2
	rows := e.osw(obj, 0x14) / 16
	sx := e.osw(obj, 0x22)
	sy := e.osw(obj, 0x24)
	ex := sx + cols
	ey := sy + rows
	mw := e.osw(mapPtr, 0)
	for pass := 0; pass < 2; pass++ {
		var list FarPtr
		var count int32
		if pass == 0 {
			list, count = e.entities()
		} else {
			list, count = e.mapEntities(mapPtr)
		}
		for i := int32(0); i < count; i++ {
			ent := ptrAdd(list, i*EntitySize)
			if e.ob(ent, 0x0c) != mapID {
				continue
			}
			sprite := e.ow(ent, 4) + uint16(e.ob(ent, 0x0e)&0xf)*4 + 1
			px, py := e.osw(ent, 0), e.osw(ent, 2)
			y := py
			for k := 0; k < 2; k++ {
				x := e.osw(ent, 0)
				for j := 0; j < 2; j++ {
					screenX := (x-sx)*2 + x1
					screenY := (y-sy)*16 + y1
					state := e.cellState(screenX, screenY, owner)
					if state == 1 || state == 3 {
						tile := ptrAdd(tiles, (y*mw+x)*2)
						v := e.Mem.Rw(tile) | 0x1000
						e.Mem.Ww(tile, v)
						cell := (screenY/16)*40 + screenX/2
						entry := ptrAdd(cells, cell*10)
						rec := e.Mem.ReadBytes(entry, 10)
						s1 := uint16(rec[4]) | uint16(rec[5])<<8
						s2 := uint16(rec[6]) | uint16(rec[7])<<8
						set1 := func() {
							rec[0] = byte(px)
							rec[1] = byte(py)
							rec[4] = byte(sprite)
							rec[5] = byte(sprite >> 8)
						}
						if s1 == 0 {
							set1()
						} else if int32(rec[1]) > py || (int32(rec[1]) == py && int32(rec[0]) < px) {
							rec[2] = rec[0]
							rec[3] = rec[1]
							rec[6] = rec[4]
							rec[7] = rec[5]
							set1()
						} else if s2 == 0 || int32(rec[3]) > py || (int32(rec[3]) == py && int32(rec[2]) < px) {
							rec[2] = byte(px)
							rec[3] = byte(py)
							rec[6] = byte(sprite)
							rec[7] = byte(sprite >> 8)
						}
						e.Mem.WriteBytes(entry, rec)
					}
					x++
					sprite++
				}
				y--
				sprite -= 0x22
			}
		}
	}
	screenRow := y1 / 16
	screenY := y1
	for y := sy; y < ey; y++ {
		entry := ptrAdd(cells, (screenRow*40+x1/2)*10)
		tile := ptrAdd(tiles, (y*mw+sx)*2)
		screenX := x1
		for i := sx; i < ex; i++ {
			state := e.cellState(screenX, screenY, owner)
			if state == 1 || state == 3 {
				v := e.Mem.Rw(tile) & 0x21ff
				e.Mem.Ww(ptrAdd(entry, 8), v)
			}
			entry = ptrAdd(entry, 10)
			tile = ptrAdd(tile, 2)
			screenX += 2
		}
		screenRow++
		screenY += 16
	}
}

// mapViewDraw 是地图视图内容例程（seg015:1A55）。
func (e *Engine) mapViewDraw(index int32) error {
	obj := e.objAt(index)
	if e.od(obj, 0x4e) == 0 {
		return nil
	}
	saved := e.W(W_27152)
	if e.ow(obj, 0x28)&objFlagNoFree != 0 {
		e.SetW(W_27152, 0)
	}
	e.SetW(FRAME_COUNTER, 0)
	active := e.W(MAP_ACTIVE)
	e.SetW(MAP_ACTIVE, 2)
	if _, err := e.mapFrame(index); err != nil {
		return err
	}
	e.SetW(MAP_ACTIVE, active)
	e.SetW(W_27152, saved)
	return nil
}

// mapFrame 是 sub_1DB80(index)：一帧地图（FK）。帧计时器未到返回 false。
func (e *Engine) mapFrame(index int32) (bool, error) {
	if e.W(MAP_ACTIVE) == 0 {
		return false, nil
	}
	if e.W(FRAME_COUNTER) != 0 && e.ShiftState()&1 == 0 {
		if e.W(FRAME_TIMER) != 0 {
			return false, nil
		}
		delay := e.W(FRAME_DELAY)
		e.SetW(FRAME_TIMER, delay)
	}
	first := int32(0)
	last := int32(0)
	if index == -1 {
		first = 0
		last = e.objCount() - 1
	} else {
		first, last = index, index
	}
	counter := e.W(FRAME_COUNTER) + 1
	e.SetW(FRAME_COUNTER, counter)
	if counter != 1 && e.W(mapBattleMode) == 1 {
		for i := first; i <= last; i++ {
			obj := e.objAt(i)
			if e.ow(obj, 0x28)&9 == 1 && e.od(obj, 0x4e) != 0 {
				if _, err := e.mapUpdateEntities(obj, false); err != nil {
					return false, err
				}
				if _, err := e.mapUpdateEntities(obj, true); err != nil {
					return false, err
				}
			}
		}
	}
	e.cellBuffersSwap()
	previous := e.cellBuffer(e.W(MAP_CELL_SEL) ^ 1)
	current := e.cellBuffer(e.W(MAP_CELL_SEL))
	for i := first; i <= last; i++ {
		obj := e.objAt(i)
		if e.ow(obj, 0x28)&objFlagVisible != 0 && e.od(obj, 0x4e) != 0 {
			e.mapFillCells(obj)
		}
	}
	savedMode := e.W(CURSOR_MODE)
	if savedMode == 0 {
		e.SetW(CURSOR_MODE, 1)
	}
	temp := e.Mem.Alloc(128)
	for i := first; i <= last; i++ {
		obj := e.objAt(i)
		if e.ow(obj, 0x28)&objFlagVisible == 0 || e.od(obj, 0x4e) == 0 {
			continue
		}
		mapPtr := e.od(obj, 0x4e)
		owner := uint16(e.ob(obj, 0x2b))
		x1 := e.osw(obj, 0x0a)
		y1 := e.osw(obj, 0x0c)
		cols := e.osw(obj, 0x12) / 2
		rows := e.osw(obj, 0x14) / 16
		sx := e.osw(obj, 0x22)
		sy := e.osw(obj, 0x24)
		for row := int32(0); row < rows; row++ {
			y := sy + row
			screenY := y1 + row*16
			for col := int32(0); col < cols; col++ {
				x := sx + col
				screenX := x1 + col*2
				state := e.cellState(screenX, screenY, owner)
				if state != 1 && state != 3 {
					continue
				}
				cell := (screenY/16)*40 + screenX/2
				cur := ptrAdd(current, cell*10)
				prev := ptrAdd(previous, cell*10)
				same := bytes.Equal(e.Mem.ReadBytes(cur, 10), e.Mem.ReadBytes(prev, 10))
				if same && e.W(W_27152) != 0 {
					continue
				}
				sprite1 := e.ow(cur, 4)
				tile := e.ow(cur, 8)
				overlay := e.Mem.D(CHIP_OVERLAY)
				base := e.Mem.D(CHIP_BASE)
				if sprite1 != 0 {
					e.cellCopy(temp, overlay, sprite1-1)
					sprite2 := e.ow(cur, 6)
					if sprite2 != 0 {
						e.cellOverlayMask(temp, overlay, sprite2-1)
					}
					if e.W(mapW23B5C) != 0 {
						e.cellOverlayAnd(temp, base, tile)
					} else {
						e.cellOverlayEither(temp, base, tile)
					}
				} else {
					e.cellCopy(temp, base, tile)
				}
				highlight := e.W(W_29012)
				if highlight != 0 {
					e.tileInfo(mapPtr, x, y)
					layerBit := uint16(1) << e.W(mapTileLayer)
					hit := highlight&layerBit != 0 ||
						(highlight&0x10 != 0 && e.W(mapTileTrigger) != 0)
					if hit {
						for k := int32(0); k < 128; k += 2 {
							v := e.Mem.Rw(ptrAdd(temp, k)) ^ 0xffff
							e.Mem.Ww(ptrAdd(temp, k), v)
						}
					}
				}
				mode := uint16(3)
				if e.W(mapW23B5C) != 0 {
					mode = 2
				}
				e.drawChip(screenX, screenY, temp, 0, mode, owner)
			}
		}
	}
	e.Mem.Free(temp)
	e.SetW(CURSOR_MODE, savedMode)
	e.SetW(W_27152, 1)
	return true, nil
}

// nearbyNpc 是 sub_17E5F：I5 — 玩家旁边的可交互 NPC（0xC8..0xD6）。
func (e *Engine) nearbyNpc() uint16 {
	player := e.Mem.D(PLAYER)
	if player == 0 {
		return 0
	}
	mapID := uint16(e.ob(player, 0x0c))
	px := e.ow(player, 0)
	py := e.ow(player, 2)
	e.SetW(INTERACT_ID, 0)
	for id := uint16(0xc8); id < 0xd7; id++ {
		x, y, m, _, place := e.entityQuery(id)
		if place == 1 &&
			m == mapID &&
			py-2 <= y && py+1 >= y &&
			px-1 <= x && px+2 >= x {
			e.SetW(MAP_EVENT, 5)
			e.SetW(INTERACT_ID, id)
			return 1
		}
	}
	return 0
}

// mapProbe 是 sub_1C1ED：FH — 顶层视图某屏幕位置下的地图单元。
func (e *Engine) mapProbe(x, y uint16) (uint16, uint16, uint16, uint16, uint16) {
	count := e.objCount()
	if count == 0 {
		return 0, 0, 0, 0, 0
	}
	obj := e.objAt(count - 1)
	col := int32(int16(x)) / 8
	yy := int32(int16(y))
	if !(e.osw(obj, 0x0a) <= col &&
		e.osw(obj, 0x0e) > col &&
		e.osw(obj, 0x0c) <= yy &&
		e.osw(obj, 0x10) > yy) {
		return 0, 0, 0, 0, 0
	}
	cx := e.osw(obj, 0x22) + (col-e.osw(obj, 0x0a))/2
	cy := e.osw(obj, 0x24) + (yy-e.osw(obj, 0x0c))/16
	var entity, trigger uint16
	mapPtr := e.od(obj, 0x4e)
	if mapPtr != 0 {
		for _, global := range []bool{false, true} {
			if e.entityAt(cx, cy, mapPtr, 0, global) != -1 {
				entity = e.ow(e.Mem.D(mapHitEntity), 6)
			}
		}
		trigger = e.triggerAt(cx, cy, mapPtr)
	}
	return uint16(e.ob(obj, 0x2b)), uint16(cx), uint16(cy), entity, trigger
}

// chipView 是 sub_1CA90(id, name)：F1 图块表视图。
func (e *Engine) chipView(id uint16, name []byte) error {
	obj := e.objPtr(id)
	if obj == 0 {
		obj = e.objAt(e.objCount() - 1)
	}
	e.setOd(obj, 0, contentChipView)
	cursor := e.cursorShow(0)
	old := e.od(obj, 0x5a)
	e.Mem.Free(old)
	e.accessBack()
	chips, err := e.pdtToCells(name, 0)
	if err != nil {
		return err
	}
	e.setOd(obj, 0x5a, chips)
	e.accessFront()
	w := (e.W(PDT_RIGHT) - e.W(PDT_LEFT) + 1) & 0xfffe
	h := (e.W(PDT_BOTTOM) - e.W(PDT_TOP) + 1) & 0xfff0
	e.setOw(obj, 0x1a, w)
	e.setOw(obj, 0x1c, h)
	e.setOw(obj, 0x22, 0)
	e.setOw(obj, 0x24, 0)
	if int16(w) < int16(e.ow(obj, 0x12)) || int16(h) < int16(e.ow(obj, 0x14)) {
		if err := e.objClose(id, 0); err != nil {
			return err
		}
		e.setOw(obj, 0x12, w)
		x2 := e.ow(obj, 0x0a) + w
		e.setOw(obj, 0x0e, x2)
		e.setOw(obj, 0x14, h)
		y2 := e.ow(obj, 0x0c) + h
		e.setOw(obj, 0x10, y2)
		if _, err := e.objRaise(id); err != nil {
			return err
		}
	}
	e.accessBack()
	e.Vram.ClearPlanes(0x0f)
	bg := e.Mem.Cstr(dsPtr(BG_NAME))
	if err := e.pdtShow(trimName(bg)); err != nil {
		return err
	}
	e.accessFront()
	f := e.ow(obj, 0x28) | objFlagVisible
	e.setOw(obj, 0x28, f)
	if err := e.chipViewDraw(e.objCount() - 1); err != nil {
		return err
	}
	e.cursorShow(cursor)
	return nil
}

// chipViewDraw 是 sub_1C9E4：绘制图块表视图。
func (e *Engine) chipViewDraw(index int32) error {
	obj := e.objAt(index)
	if e.ow(obj, 0x28)&objFlagVisible == 0 {
		return nil
	}
	cursor := e.W(CURSOR_SHOWN)
	perRow := e.osw(obj, 0x1a) / 2
	owner := uint16(e.ob(obj, 0x2b))
	chips := e.od(obj, 0x5a)
	row := e.osw(obj, 0x24)
	y := int32(0)
	for y < e.osw(obj, 0x14) {
		col := e.osw(obj, 0x22)
		x := int32(0)
		for x < e.osw(obj, 0x12) {
			index := row*perRow + col
			sx := e.osw(obj, 0x0a) + x
			sy := e.osw(obj, 0x0c) + y
			e.drawChip(sx, sy, chips, uint16(index), 2, owner)
			x += 2
			col++
		}
		y += 16
		row++
	}
	e.cursorShow(cursor)
	return nil
}

// loadOverlayChips 是 sub_1C0B0(name)：FI — 把 PDT 装进覆盖图块集。
func (e *Engine) loadOverlayChips(name []byte) error {
	cursor := e.cursorShow(0)
	e.accessBack()
	overlay := e.Mem.D(CHIP_OVERLAY)
	index := uint16(0)
	y := uint16(0x10)
	for y < 0xf0 {
		x := uint16(6)
		for x < 0x46 {
			e.cellPut(x, y, overlay, index, 2)
			x += 2
			index++
		}
		y += 0x10
	}
	if err := e.pdtShow(name); err != nil {
		return err
	}
	e.cellsGrab(6, 0x10, 0x40, 0xe0, overlay, 0)
	e.Vram.ClearPlanes(0x0f)
	bg := e.Mem.Cstr(dsPtr(BG_NAME))
	if err := e.pdtShow(trimName(bg)); err != nil {
		return err
	}
	e.accessFront()
	e.cursorShow(cursor)
	return nil
}

// entitiesLoad 是 sub_1C964：F6 — 装入全局实体表。
func (e *Engine) entitiesLoad(name []byte) error {
	data, err := e.readResource(name)
	if err != nil {
		return err
	}
	count := len(data) / int(EntitySize)
	e.SetW(ENTITY_COUNT, uint16(count))
	old := e.Mem.D(ENTITIES)
	list := e.Mem.Realloc(old, len(data))
	e.Mem.SetD(ENTITIES, list)
	if count > 0 {
		e.Mem.WriteBytes(list, data)
	}
	return nil
}

// entitiesSave 是 sub_1C920：F7 — 保存全局实体表。
func (e *Engine) entitiesSave(name []byte) error {
	list, count := e.entities()
	data := e.Mem.ReadBytes(list, int(count*EntitySize))
	return e.writeDataFile(name, data)
}
