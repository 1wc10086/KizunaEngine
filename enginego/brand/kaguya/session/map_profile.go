package session

import "image"

// The map program reads five consecutive script variables. Older builds
// omit selected_menu, shifting every marker back one slot. Room anchors
// are in script order, independent of filenames and archive order.
type mapProfile struct {
	people, tabs, chooser []string
	// The sound menu uses full names for sprites and short names in env.ini.
	voiceLabels [5]string
	places []mapDestination
	first int32
	perPersonMask bool
	desktop bool
}

// Start.exe room table 0x550898.
var friendMap = mapProfile{
	voiceLabels: [5]string{"小倉結希乃", "宮下颯葵", "南沢真菜果", "水卜羽音", "その他"},
	people: []string{"結希乃", "颯葵", "真菜果", "羽音", "ハーレム"},
	tabs: []string{"結希乃", "颯葵", "真菜果", "羽音", "その他"},
	first: 39,
	perPersonMask: true,
	places: []mapDestination{
		{"自分の部屋", []image.Point{{139, 66}, {47, 53}, {231, 78}, {62, 174}}},
		{"結希乃の部屋", []image.Point{{965, 1}}},
		{"真菜果の部屋", []image.Point{{408, 9}}},
		{"羽音の部屋", []image.Point{{452, 186}}},
		{"縁側", []image.Point{{886, 417}, {794, 404}, {978, 430}}},
		{"キッチン", []image.Point{{839, 247}, {931, 260}}},
		{"リビング", []image.Point{{408, 375}, {316, 362}, {500, 388}}},
		{"風呂洗面", []image.Point{{1098, 186}, {1098, 311}, {1098, 436}}},
		{"庭", []image.Point{{71, 291}, {8, 418}, {100, 418}, {163, 291}}},
		{"屋外", []image.Point{{80, 547}, {172, 547}, {264, 547}}},
	},
}

// Start.exe room table 0x552898.
var sisterMap = mapProfile{
	voiceLabels: [5]string{"南部凛帆", "南部伊桜里", "南部悠華", "南部月花紗", "その他"},
	people: []string{"凛帆", "伊桜里", "悠華", "月花紗", "ハーレム"},
	tabs: []string{"凛帆", "伊桜里", "悠華", "月花紗", "その他"},
	first: 40,
	chooser: []string{"悠華", "凛帆", "伊桜里", "月花紗"},
	places: []mapDestination{
		{"自分の部屋", []image.Point{{640, 36}, {733, 36}, {826, 36}, {686, 168}}},
		{"凛帆の部屋", []image.Point{{520, 195}}},
		{"伊桜里の部屋", []image.Point{{581, 401}}},
		{"悠華の部屋", []image.Point{{796, 314}}},
		{"月花紗の部屋", []image.Point{{976, 257}}},
		{"キッチン", []image.Point{{151, 128}, {244, 128}, {337, 128}, {58, 128}}},
		{"風呂洗面", []image.Point{{262, 444}, {355, 444}, {309, 576}}},
		{"外出", []image.Point{{13, 521}, {106, 521}, {13, 389}}},
	},
}

// Start.exe room table 0x54e7d0.
var meetMap = mapProfile{
	voiceLabels: [5]string{"渚坂乃堵架", "月森日菜", "棗マコト", "宮乃亜月", "その他"},
	people: []string{"乃堵架", "日菜", "マコト", "亜月", "ハーレム"},
	tabs: []string{"乃堵架", "日菜", "マコト", "亜月", "その他"},
	first: 39,
	places: []mapDestination{
		{"男子寮", []image.Point{{19, 31}, {19, 151}, {184, 150}, {131, 92}}},
		{"女子寮", []image.Point{{803, 104}, {915, 74}}},
		{"給湯室", []image.Point{{482, 57}, {594, 57}, {594, 177}, {482, 177}}},
		{"寮エントランス", []image.Point{{466, 239}, {578, 239}, {690, 239}}},
		{"浴場", []image.Point{{368, 11}, {256, 11}}},
		{"漫研部室", []image.Point{{177, 412}, {177, 532}, {289, 532}, {65, 412}}},
		{"校内", []image.Point{{613, 441}, {725, 441}}},
		{"校外", []image.Point{{1149, 4}, {1149, 124}, {1149, 244}, {1149, 364}}},
	},
}

func (s *Session) markerVariable(person int) int32 {
	if s.mapStyle == &officeMap && person >= 0 && person < len(officeMap.people) {
		// マップ処理.scr 按 35、34、37、36 写入房间，随后根据
		// prog_result 0..3 调用对应角色的事件，不能按变量号排列头像。
		return [...]int32{35, 34, 37, 36}[person]
	}
	if s.mapStyle != nil {
		return s.mapStyle.first + int32(person)
	}
	return 40 + int32(person)
}

func (s *Session) markerMask(name string) string {
	switch s.mapStyle {
	case &nieceMap:
		return "コマ"+name+"クリック.alp"
	case &officeMap:
		return "マップコマ"+name+"クリック.alp"
	case &rentalMap, &clinicMap, &milkMap:
		return "mapコマ"+name+"click.alp"
	case &innMap:
		if name == "石採集" {
			return "mapコマ石採集click.alp"
		}
	case &trainingMap:
		if name == "精霊" {
			return "mapコマhitcheck精霊.alp"
		}
	}
	if s.mapStyle != nil && s.mapStyle.perPersonMask {
		return "mapコマ"+name+"hitcheck.alp"
	}
	return "mapコマhitcheck.alp"
}

func (s *Session) markerBounds(name string, at image.Point) image.Rectangle {
	if s.mapStyle != nil {
		// Both AP (local origin) and AP-2 (inset) masks occur in LINK6.
		if mask := s.vrmImage(s.markerMask(name)); mask != nil {
			if s.mapStyle == &trainingMap && name == "精霊" {
				// Unlike the other masks its origin is canvas-relative.
				at = image.Point{}
			}
			at = at.Add(image.Pt(mask.OffsetX, mask.OffsetY))
			return image.Rectangle{Min: at, Max: at.Add(image.Pt(mask.Width, mask.Height))}
		}
	}
	return s.camoMapHit(at)
}
