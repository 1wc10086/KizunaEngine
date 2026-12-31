package classic

import (
	"fmt"
	"strings"
)

// 曲目顺序由程序决定。不能按归档文件名字典序排列，例如初回版与 DVD 版
// 即便有同名曲目也使用不同的播放顺序、按钮编号和图集。
type musicRow struct {
	file       string
	tiles      [2][4]int
	x, y, w, h int
}

func (p program) musicRows(cg uint32) []musicRow {
	var names, points uint32
	count, step, xyStep := 0, 4, 8
	switch cg {
	case 0x4e65f8:
		names, count = 0x4f4b80, 18
	case 0x4d7b50:
		names, count = 0x4e48f0, 18
	case 0x49ed18:
		names, count = 0x49d240, 18
	case 0x4cc410:
		names, count = 0x4d5328, 18
	case 0x4fd300:
		names, points, count = 0x509948, 0x509988, 15
	case 0x51a3e0:
		names, points, count = 0x522408, 0x522458, 19
	case 0x42da48:
		names, points, count = 0x42c63c, 0x42c6a0, 24
	case 0x46c0a0:
		names, points, count = 0x464de0, 0x464e48, 25
	case 0x49c158:
		names, points, count, step, xyStep = 0x49f6a8, 0x49f6ac, 21, 20, 20
	case 0x4a8790:
		names, points, count, step, xyStep = 0x4b05b4, 0x4b05b8, 25, 16, 16
	case 0x4a9618:
		names, points, count, step, xyStep = 0x4b2530, 0x4b2534, 28, 20, 20
	case 0x4a43b8:
		names, points, count, step, xyStep = 0x4a0170, 0x4a0160, 29, 20, 20
	case 0x49aa80:
		names, points, count, step, xyStep = 0x496360, 0x496350, 25, 20, 20
	case adv03Table:
		points, count, xyStep = 0x4287c8, 20, 12
	default:
		return nil
	}
	rows := make([]musicRow, count)
	for i := range rows {
		m := &rows[i]
		if cg == adv03Table {
			m.file = fmt.Sprintf("bgm%d", i+1)
		} else {
			m.file = p.name(names + uint32(i*step))
			if m.file == "" || strings.ContainsAny(m.file, "/\\:") {
				return nil
			}
		}
		// DVD 第五首插入在图集末行，不能由屏幕行号推算源坐标。
		var src uint32
		delta := 16
		switch cg {
		case 0x49aa80:
			src = 0x499758 + uint32(i*32)
		case 0x4a9618:
			src = 0x4a3a58 + uint32(i*32)
		case 0x42da48:
			src = 0x42bac8 + uint32(i*16)
			delta = 24 * 16
		case 0x49c158:
			src = 0x4968c0 + uint32(i*16)
			delta = 0
		case 0x4a8790:
			src = 0x492278 + uint32(i*16)
			delta = 0
		}
		if src != 0 {
			for j := range m.tiles {
				r := p.at(src + uint32(j*delta))
				if len(r) < 16 {
					return nil
				}
				x, y := num(r), num(r[4:])
				if x < 0 || y < 0 || x >= 800 || y >= 1440 {
					return nil
				}
				w, h := num(r[8:])-x, num(r[12:])-y
				if w < 1 || w > 800-x || h < 1 || h > 1440-y {
					return nil
				}
				m.tiles[j] = [4]int{x, y, w, h}
			}
		}
		if points == 0 {
			continue
		}
		v := p.at(points + uint32(i*xyStep))
		if len(v) < 8 {
			return nil
		}
		m.x, m.y = num(v), num(v[4:])
		if m.x < 0 || m.x >= 800 || m.y < 0 || m.y >= 600 {
			return nil
		}
		if points+16 == names {
			if len(v) < 16 {
				return nil
			}
			m.w, m.h = num(v[8:])-m.x, num(v[12:])-m.y
			if m.w < 1 || m.h < 1 || m.w > 800-m.x || m.h > 600-m.y {
				return nil
			}
		}
	}
	return rows
}
