// Package ard 解析 AVG32 的 .ARD 点击区域图（对应 Rust
// crates/avg32/src/ard.rs）。
//
// 文件头之后是每像素一字节的区域编号表；原版按作者尺寸绘制，再缩放到
// 固定的 640x480 剧情坐标系里使用。
package ard

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// AreaMap 是一张区域编号图（对应 Rust AreaMap）。
type AreaMap struct {
	width  int
	height int
	ids    []byte
}

// Parse 解析 .ARD 文件。
func Parse(bytes []byte) (*AreaMap, error) {
	if len(bytes) < 0x120 {
		return nil, fmt.Errorf("avg32: ARD file is shorter than its header")
	}
	width := int(binary.LittleEndian.Uint32(bytes[8:12]))
	height := int(binary.LittleEndian.Uint32(bytes[12:16]))
	maxInt := int(^uint(0) >> 1)
	if width < 0 || height < 0 || (width != 0 && height > maxInt/width) {
		return nil, fmt.Errorf("avg32: ARD dimensions overflow")
	}
	length := width * height
	if length > len(bytes)-0x120 {
		return nil, fmt.Errorf("avg32: ARD map is truncated")
	}
	ids := make([]byte, length)
	copy(ids, bytes[0x120:0x120+length])
	return &AreaMap{width: width, height: height, ids: ids}, nil
}

// AreaAt 返回 640x480 坐标 (x, y) 对应的区域编号；越界为 0。
func (m *AreaMap) AreaAt(x, y int32) byte {
	if x < 0 || x >= 640 || y < 0 || y >= 480 {
		return 0
	}
	column := int(x) * m.width / 640
	row := int(y) * m.height / 480
	return m.ids[row*m.width+column]
}

// AreaIDs 返回出现过的区域编号（升序去重）。
func (m *AreaMap) AreaIDs() []byte {
	ids := append([]byte(nil), m.ids...)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	unique := ids[:0]
	for i, id := range ids {
		if i == 0 || id != ids[i-1] {
			unique = append(unique, id)
		}
	}
	return unique
}

// FirstPointFor 返回编号 wanted 第一次出现的位置换算到 640x480 坐标系的点。
func (m *AreaMap) FirstPointFor(wanted byte) (int32, int32, bool) {
	index := -1
	for i, id := range m.ids {
		if id == wanted {
			index = i
			break
		}
	}
	if index < 0 {
		return 0, 0, false
	}
	x := index % m.width
	y := index / m.width
	// AreaAt 用向下取整，所以逆变换必须向上取整，否则落在作者网格边界上
	// 的点会被算进前一个格子。
	px := divCeil(x*640, m.width)
	if px > 639 {
		px = 639
	}
	py := divCeil(y*480, m.height)
	if py > 479 {
		py = 479
	}
	return int32(px), int32(py), true
}

// divCeil 等价于 Rust 的 div_ceil：(value + divisor - 1) / divisor。
func divCeil(value, divisor int) int {
	return (value + divisor - 1) / divisor
}
