package classic

import (
	"strconv"

	"kizuna/enginego/brand/kaguya/format"
)

// 地图只在玩家作出选择后才推进日期、库存和完熟度。进入地图时解码一次，
// 光标移动和动画重绘时复用图像；装饰不参与不规则地点蒙版命中。
func (s *Session) mapStatus() []*format.Image {
	var out []*format.Image
	add := func(key string, x, y int) {
		im := s.art(key)
		if im == nil {
			return
		}
		if x >= 0 {
			placed(im, x, y)
		}
		out = append(out, im)
	}
	switch s.book.cg {
	case 0x4e65f8:
		// sub_43d2a0 使用独立的十位和个位坐标。个位日期不补零。
		month, day, weekday := int(s.vars[2]), int(s.vars[3]), int(s.vars[4])
		if month >= 1 && month <= 12 && day >= 1 && day <= 31 && weekday >= 0 && weekday < 7 {
			digits := func(n, right int) {
				if n >= 10 {
					add("map数"+strconv.Itoa(n/10), right-19, 299)
				}
				add("map数"+strconv.Itoa(n%10), right, 299)
			}
			digits(month, 593)
			digits(day, 664)
			add("map"+[...]string{"月", "火", "水", "木", "金", "土", "日"}[weekday]+"曜", 716, 299)
		}
		if n := int(s.vars[21]); n >= 1 && n <= 6 {
			add("mapドリンク"+strconv.Itoa(n)+"本", -1, -1)
		}
	case 0x4cc410:
		// 0x4d5798 记录四条进度条的左上角，0x4d57b8 按进度 1..4 取图。
		// 人名 ALP 自带坐标，进度为零时仍显示名字。
		for j, label := range [...]string{"茜", "葵", "日", "シ"} {
			add("map完熟"+label, -1, -1)
			if n := int(s.vars[15+j]); n >= 1 && n <= 4 {
				add("map完熟"+strconv.Itoa(n), 7+j*94, 467)
			}
		}
	}
	return out
}
