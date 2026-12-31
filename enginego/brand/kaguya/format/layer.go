package format

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
)

// PatternLayer 是 [LAYER] 表里的一条图层项。
//
// 字段布局来自对 ママトモ 全部 [LAYER] 流的实测（itemLength 14/26）以及
// ChihanaReloading 对 v5.8 的记录：
//
//	i32 resource_ref        Pattern.FileMap 下标（再映射到文件号）
//	u8  layer               同一 Pattern 内的叠放序号
//	i16 x, y                相对坐标
//	u8  absolute            1 时忽略父级/全局偏移
//	i8  filter              Graphics::CFilterParams 的滤镜号，-1/0 表示无
//	u8  filter_param_count
//	i32 filter_params[...]
//
// 保留保守命名：filter 的具体分派在 Graphics.dll 里，含义由呈现层解释。
type PatternLayer struct {
	ResourceRef  int32
	Layer        uint8
	X, Y         int16
	Absolute     uint8
	Filter       int8
	FilterParams []int32
}

// LayerPattern 是 [SAVE]/[LAYER] 意义上的一个 Pattern：一组按 layer 叠放的图层项。
type LayerPattern struct {
	Layers []PatternLayer
}

// ParseLayerEntries 解析 .scr 的 [LAYER] 尾部记录流。
//
// 每个记录从 LayerOffsets 指向的位置开始，到下一个 offset（按升序）或 tail
// 末尾结束。offset 是 tail 相对位置，不是 code 偏移。
func ParseLayerEntries(s *Script) ([]LayerPattern, error) {
	if s == nil || len(s.LayerOffsets) == 0 {
		return nil, nil
	}
	offsets := append([]uint32(nil), s.LayerOffsets...)
	sort.Slice(offsets, func(i, j int) bool { return offsets[i] < offsets[j] })
	entries := make([]LayerPattern, 0, len(offsets))
	for i, off := range offsets {
		end := len(s.Tail)
		if i+1 < len(offsets) {
			end = int(offsets[i+1])
		}
		entry, err := parseLayerRecord(s.Tail, int(off), end)
		if err != nil {
			return entries, fmt.Errorf("script: [LAYER] 记录 %d: %w", i, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseLayerRecord(tail []byte, off, end int) (LayerPattern, error) {
	var entry LayerPattern
	if off < 0 || off >= end || end > len(tail) {
		return entry, errors.New("偏移越界")
	}
	count := int(tail[off])
	p := off + 1
	for i := 0; i < count; i++ {
		if p+2 > end {
			return entry, errors.New("缺少 itemLength")
		}
		length := int(binary.LittleEndian.Uint16(tail[p:]))
		p += 2
		if length < 2 || p+length-2 > end {
			return entry, fmt.Errorf("item %d 长度 %d 越界", i, length)
		}
		body := tail[p : p+length-2]
		p += length - 2
		layer, err := parseLayerItem(body)
		if err != nil {
			return entry, fmt.Errorf("item %d: %w", i, err)
		}
		entry.Layers = append(entry.Layers, layer)
	}
	return entry, nil
}

func parseLayerItem(b []byte) (PatternLayer, error) {
	var l PatternLayer
	// LINK 早期记录没有 Absolute。滤镜参数均为 32 位，故两个布局
	// 的长度余数不同，不能只按是否超过 12 字节判定带参数的记录。
	fixed := 12
	if len(b)%4 == 3 {
		fixed = 11
	}
	if len(b) < fixed {
		return l, fmt.Errorf("body 只有 %d 字节", len(b))
	}
	l.ResourceRef = int32(binary.LittleEndian.Uint32(b[0:]))
	l.Layer = b[4]
	l.X = int16(binary.LittleEndian.Uint16(b[5:]))
	l.Y = int16(binary.LittleEndian.Uint16(b[7:]))
	if fixed == 12 {
		l.Absolute = b[9]
	}
	l.Filter = int8(b[fixed-2])
	n := int(b[fixed-1])
	if len(b) != fixed+4*n {
		return l, fmt.Errorf("filter 参数 %d 个但只剩 %d 字节", n, len(b)-fixed)
	}
	if n > 0 {
		l.FilterParams = make([]int32, n)
		for i := 0; i < n; i++ {
			l.FilterParams[i] = int32(binary.LittleEndian.Uint32(b[fixed+4*i:]))
		}
	}
	return l, nil
}
