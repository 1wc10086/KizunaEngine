package format

import (
	"bytes"
	"encoding/binary"
)

// v02/v03 的混音器没有组名。分辨率记录和角色数决定姓名起点，
// 两个姓名都是变长的 CP932 字符串，后面的显示记录不能用绝对偏移。
func earlyEnvironment(data []byte) (start, split, end int, levels [3]int, ok bool) {
	if len(data) < 4 {
		return
	}
	base := 13
	switch environmentLayout(data) {
	case 0x02ef0100:
		start = 106
	case 0x02f00100:
		start = 124
	case 0x02fe0100:
		start, base = 132, 33
	case 0x02610100:
		start, base = 126, 33
	default:
		return
	}
	end = len(data) - 126
	if end <= start || data[end] != 0 {
		return
	}
	split = start + bytes.IndexByte(data[start:end], 0)
	if split < start || bytes.IndexByte(data[split+1:end], 0) >= 0 {
		return
	}
	for i := range levels {
		j := base + i*5
		if data[j-1] > 1 || binary.LittleEndian.Uint32(data[j:]) > 100 {
			return
		}
		levels[i] = j
	}
	speed := binary.LittleEndian.Uint32(data[start-13:])
	t := data[end+1:]
	ok = speed >= 1 && speed <= 4 && binary.LittleEndian.Uint32(data[start-5:]) <= 4 &&
		binary.LittleEndian.Uint32(t[4:]) <= 256 && t[8] <= 1 && t[9] <= 1 &&
		t[3] == 0 && t[15] == 0 && t[19] == 0
	return
}

func EarlyEnvironment(data []byte) bool {
	_, _, _, _, ok := earlyEnvironment(data)
	return ok
}
