package gamesys

import "strconv"

type collectionLayout struct {
	x [3]int
	y int
}

// SceneCgEvent 把百、十、个位分别定位。字体图集有不同的裁边和字距，
// 不能用一段等宽文本替代，也不能把绘制原点当作 Flutter 文字基线。
func collectionDigits(product string) (collectionLayout, bool) {
	switch product {
	case "old-maid", "old-osakon", "old-eren":
		return collectionLayout{[3]int{71, 96, 121}, 566}, true
	case "old-koki":
		return collectionLayout{[3]int{104, 129, 154}, 569}, true
	case "old-mini":
		return collectionLayout{[3]int{57, 94, 131}, 461}, true
	case "old-super":
		return collectionLayout{[3]int{79, 108, 137}, 521}, true
	case "old-kiriya":
		return collectionLayout{[3]int{9, 38, 67}, 545}, true
	case "old-splash":
		return collectionLayout{[3]int{57, 83, 121}, 513}, true
	case "old-quartet":
		return collectionLayout{[3]int{32, 59, 86}, 560}, true
	case "old-ward":
		return collectionLayout{[3]int{12, 50, 88}, 542}, true
	case "KA-0079":
		return collectionLayout{[3]int{310, 330, 350}, 542}, true
	case "KA-0085":
		return collectionLayout{[3]int{75, 109, 146}, 535}, true
	case "KA-0075":
		return collectionLayout{[3]int{291, 311, 331}, 542}, true
	case "KA-0081":
		return collectionLayout{[3]int{39, 90, 150}, 464}, true
	case "KA-0071":
		return collectionLayout{[3]int{262, 298, 334}, 534}, true
	case "KA-065":
		return collectionLayout{[3]int{94, 124, 154}, 531}, true
	case "KA-0073":
		return collectionLayout{[3]int{98, 136, 174}, 553}, true
	case "KA-0083":
		return collectionLayout{[3]int{347, 367, 387}, 548}, true
	case "KA-0087":
		return collectionLayout{[3]int{307, 327, 347}, 544}, true
	case "KA-0098", "KA-0101":
		return collectionLayout{[3]int{66, 109, 152}, 644}, true
	case "KA-0111":
		return collectionLayout{[3]int{183, 221, 259}, 660}, true
	case "KA-0102":
		return collectionLayout{[3]int{321, 357, 394}, 639}, true
	case "KA-0099", "KA-0095":
		return collectionLayout{[3]int{331, 353, 375}, 650}, true
	case "KA-0089":
		return collectionLayout{[3]int{86, 116, 146}, 561}, true
	case "KA-0093":
		return collectionLayout{[3]int{811, 859, 907}, 444}, true
	}
	return collectionLayout{}, false
}

func (s *Session) galleryDigits(value int, mode string) bool {
	layout, ok := collectionDigits(s.progress.product)
	if !ok {
		return false
	}
	name := "cg_event/menu_point"
	if s.progress.product == "old-ward" {
		name = "cg_event/menu_number"
	}
	if !s.archives["parts"].Has(s.artName(name + ".ap3")) {
		if mode == "cg" {
			name += "_c"
		} else {
			name += "_n"
		}
	}
	tiles := s.menuArt(name)
	if len(tiles) < 10 {
		return false
	}
	digits := strconv.Itoa(min(100, max(0, value)))
	for i, digit := range digits {
		t := tiles[digit-'0']
		t.x += layout.x[3-len(digits)+i]
		t.y += layout.y
		s.menu.add("", []tile{t})
	}
	return true
}
