// Package mapres 读取 UK2 的 MAP 资源。
//
// MAP 是场景/资源布局表：
//
//	0x00 u16 宽  0x02 u16 高
//	0x04 16 字节 NUL 结尾的 Shift-JIS 底图 PDT 名
//	0x14 16 字节 NUL 结尾的 Shift-JIS 覆盖 PDT 名
//	0x24 22 字节 per-map 头（前两个字节是 tile 字节数）
//	...  宽*高 个小端 tile 字
//	...  entityCount 个 17 字节实体
//	...  triggerCount 个 10 字节触发器
package mapres

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/uk2/nls"
)

const (
	// HeaderSize 是共享头长度。
	HeaderSize        = 0x24
	resourceNameSize  = 16
	mapDataHeaderSize = 22
	// EntitySize 是一个实体记录的长度。
	EntitySize  = 0x11
	triggerSize = 0x0a
)

// Entity 是 17 字节的实体记录。
//
// 字段：+0 x、+2 y、+4 精灵基址、+6 id、+0C 地图 id、+0D AI、
// +0E 高度类（高半字节）/朝向（低半字节）、+0F 阻挡方向（高）/速度除数（低）、
// +10 标志（1/2 静态、4 玩家、8 AI 目标）。
type Entity struct {
	Raw [EntitySize]byte
}

// ID 是 +6 的实体编号。
func (e Entity) ID() uint16 { return binary.LittleEndian.Uint16(e.Raw[6:]) }

// Position 返回 (x, y)。
func (e Entity) Position() (uint16, uint16) {
	return binary.LittleEndian.Uint16(e.Raw[0:]), binary.LittleEndian.Uint16(e.Raw[2:])
}

// ApplyFA 对应 sub_1BD89：1000 表示保留原值；最终值替换属性低半字节，
// 每次匹配的更新都会翻转标志位 1（异或 2）。
func (e *Entity) ApplyFA(values [5]uint16) {
	for i, offset := range []int{0, 2} {
		if values[i] != 1000 {
			binary.LittleEndian.PutUint16(e.Raw[offset:], values[i])
		}
	}
	if values[2] != 1000 {
		e.Raw[0x0c] = byte(values[2])
	}
	e.Raw[0x0e] = (e.Raw[0x0e] & 0xf0) | byte(values[4]&0x0f)
	flags := binary.LittleEndian.Uint16(e.Raw[4:]) ^ 2
	binary.LittleEndian.PutUint16(e.Raw[4:], flags)
}

// Layout 是一个已解析的 MAP。
type Layout struct {
	Width   uint16
	Height  uint16
	Base    string
	Overlay string

	mapDataHeader [mapDataHeaderSize]byte
	tiles         []uint16
	entities      []Entity
	triggers      [][triggerSize]byte
	payload       []byte
}

// FromBytes 解析 MAP。
func FromBytes(bytes []byte, encoding nls.Encoding) (*Layout, error) {
	if len(bytes) < HeaderSize+mapDataHeaderSize {
		return nil, fmt.Errorf("uk2: MAP is smaller than its header")
	}
	layout := &Layout{
		Width:   binary.LittleEndian.Uint16(bytes[0:]),
		Height:  binary.LittleEndian.Uint16(bytes[2:]),
		Base:    decodeName(bytes[4:4+resourceNameSize], encoding),
		Overlay: decodeName(bytes[4+resourceNameSize:HeaderSize], encoding),
	}
	copy(layout.mapDataHeader[:], bytes[HeaderSize:HeaderSize+mapDataHeaderSize])
	tileBytes := int(binary.LittleEndian.Uint16(layout.mapDataHeader[0:]))
	expected := int(layout.Width) * int(layout.Height) * 2
	if tileBytes != expected {
		return nil, fmt.Errorf("uk2: MAP tile byte count is %d, expected %d for %dx%d", tileBytes, expected, layout.Width, layout.Height)
	}
	tileStart := HeaderSize + mapDataHeaderSize
	tileEnd := tileStart + tileBytes
	if tileEnd > len(bytes) {
		return nil, fmt.Errorf("uk2: MAP declares %d tile bytes but only %d remain", tileBytes, len(bytes)-tileStart)
	}
	layout.tiles = make([]uint16, 0, layout.Width*uint16(layout.Height))
	for at := tileStart; at < tileEnd; at += 2 {
		layout.tiles = append(layout.tiles, binary.LittleEndian.Uint16(bytes[at:]))
	}
	entityCount := int(layout.mapDataHeader[2])
	triggerCount := int(layout.mapDataHeader[4])
	if len(bytes)-tileEnd != entityCount*EntitySize+triggerCount*triggerSize {
		return nil, fmt.Errorf("uk2: MAP has %d tail bytes, expected %d for %d entities and %d triggers",
			len(bytes)-tileEnd, entityCount*EntitySize+triggerCount*triggerSize, entityCount, triggerCount)
	}
	entityEnd := tileEnd + entityCount*EntitySize
	for at := tileEnd; at < entityEnd; at += EntitySize {
		var entity Entity
		copy(entity.Raw[:], bytes[at:at+EntitySize])
		layout.entities = append(layout.entities, entity)
	}
	for at := entityEnd; at < len(bytes); at += triggerSize {
		var trigger [triggerSize]byte
		copy(trigger[:], bytes[at:at+triggerSize])
		layout.triggers = append(layout.triggers, trigger)
	}
	layout.payload = append([]byte(nil), bytes[HeaderSize:]...)
	return layout, nil
}

// Payload 是共享头之后的原始字节（per-map 头 + tile + 实体 + 触发器）。
// 原版把这块当可变工作区；ApplyFA/ApplyFB/SetTriggerEnabled 会同步写回。
func (l *Layout) Payload() []byte { return l.payload }

// MapDataHeader 是 22 字节的 per-map 头。
func (l *Layout) MapDataHeader() [mapDataHeaderSize]byte { return l.mapDataHeader }

// Tiles 是行优先的小端 tile 字。
func (l *Layout) Tiles() []uint16 { return l.tiles }

// Entities 返回实体表。
func (l *Layout) Entities() []Entity { return l.entities }

// Triggers 返回触发器表。
func (l *Layout) Triggers() [][triggerSize]byte { return l.triggers }

// ApplyFA 更新与 values[3] 匹配的第一个实体；返回是否命中。
func (l *Layout) ApplyFA(values [5]uint16) bool {
	for index := range l.entities {
		entity := &l.entities[index]
		if entity.ID() != values[3] {
			continue
		}
		entity.ApplyFA(values)
		start := mapDataHeaderSize + len(l.tiles)*2 + index*EntitySize
		copy(l.payload[start:start+EntitySize], entity.Raw[:])
		return true
	}
	return false
}

// ApplyFB 对应 sub_1C2E3：改一个地图格。chip 超过 0x1FF 或 layer 超过 3
// 时保留原分量。
func (l *Layout) ApplyFB(x, y, chip, layer uint16) bool {
	if x >= l.Width || y >= l.Height {
		return false
	}
	index := int(y)*int(l.Width) + int(x)
	previous := l.tiles[index]
	if chip <= 0x01ff {
		// 保留调用者的值。
	} else {
		chip = previous & 0x01ff
	}
	if layer > 3 {
		layer = (previous >> 9) & 3
	}
	updated := (previous & 0xf800) | (layer << 9) | chip
	l.tiles[index] = updated
	start := mapDataHeaderSize + index*2
	binary.LittleEndian.PutUint16(l.payload[start:], updated)
	return true
}

// SetTriggerEnabled 对应 FC/FD：找到 +4 匹配 id 的第一个触发器，
// 把 +8 设为 0 或 1。
func (l *Layout) SetTriggerEnabled(id uint16, enabled bool) bool {
	for index := range l.triggers {
		trigger := &l.triggers[index]
		if binary.LittleEndian.Uint16(trigger[4:]) != id {
			continue
		}
		if enabled {
			trigger[8] = 1
		} else {
			trigger[8] = 0
		}
		start := mapDataHeaderSize + len(l.tiles)*2 + len(l.entities)*EntitySize + index*triggerSize
		l.payload[start+8] = trigger[8]
		return true
	}
	return false
}

// CellCount 是格子数。
func (l *Layout) CellCount() int { return int(l.Width) * int(l.Height) }

func decodeName(bytes []byte, encoding nls.Encoding) string {
	return nls.DecodeName(encoding, bytes)
}
