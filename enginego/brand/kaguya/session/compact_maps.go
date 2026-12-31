package session

import "image"

// Table order is the value returned to the map script. Room numbers index
// these rows directly, including rooms not visited on the first day.

// Original room table 0x529220.
var siblingsMap = mapProfile{
	desktop: true,
	people: []string{"一夏", "魅月", "花音", "ハーレム"},
	chooser: []string{"一夏", "魅月", "花音"},
	tabs: []string{"一夏", "魅月", "花音", "その他"},
	voiceLabels: [5]string{"一夏", "魅月", "花音", "その他"},
	first: 34,
	places: []mapDestination{
		{"庭", []image.Point{{827, 389}, {911, 361}}},
		{"部屋一夏", []image.Point{{734, 406}, {734, 487}, {652, 406}}},
		{"部屋魅月", []image.Point{{314, 219}, {314, 301}, {231, 219}}},
		{"部屋洋輔", []image.Point{{226, 1}, {226, 82}, {308, 82}}},
		{"花音宅", []image.Point{{918, 15}}},
		{"２階廊下", []image.Point{{150, 275}, {150, 193}}},
		{"風呂脱衣場", []image.Point{{428, 76}, {510, 76}}},
		{"リビング", []image.Point{{719, 29}, {719, 112}, {636, 29}}},
		{"ダイニング", []image.Point{{611, 200}, {611, 283}, {694, 200}}},
		{"書斎", []image.Point{{415, 315}, {415, 398}, {415, 480}}},
		{"玄関", []image.Point{{557, 383}}},
	},
}

// Original room table 0x50fe48.
var innMap = mapProfile{
	desktop: true,
	people: []string{"楓花", "乃々果", "みのり", "石採集", "ハーレム"},
	chooser: []string{"楓花", "乃々果", "みのり"},
	tabs: []string{"楓花", "乃々果", "みのり", "その他"},
	voiceLabels: [5]string{"楓花", "乃々果", "みのり", "その他"},
	first: 35,
	places: []mapDestination{
		{"帳場", []image.Point{{351, 382}, {282, 382}, {351, 313}}},
		{"部屋自分", []image.Point{{427, 316}, {498, 316}, {427, 247}}},
		{"松の間", []image.Point{{671, 286}, {749, 347}}},
		{"２階洗面所", []image.Point{{763, 151}}},
		{"１階洗面所", []image.Point{{267, 304}}},
		{"温泉Ａ更衣室", []image.Point{{82, 279}}},
		{"温泉Ａ", []image.Point{{160, 138}, {160, 217}}},
		{"温泉Ｂ", []image.Point{{398, 68}}},
		{"玄関ロビー", []image.Point{{218, 438}, {147, 438}}},
		{"調整小屋", []image.Point{{47, 27}}},
	},
}

// Original room table 0x529268.
var trainingMap = mapProfile{
	desktop: true,
	people: []string{"彩乃", "澪火", "つばめ", "精霊", "ハーレム"},
	chooser: []string{"彩乃", "澪火", "つばめ"},
	tabs: []string{"彩乃", "澪火", "つばめ", "その他"},
	voiceLabels: [5]string{"彩乃", "澪火", "つばめ", "その他"},
	first: 35,
	places: []mapDestination{
		{"中庭", []image.Point{{934, 404}, {934, 464}, {934, 524}}},
		{"部屋自分", []image.Point{{82, 362}, {142, 362}, {23, 362}}},
		{"部屋彩乃", []image.Point{{513, 174}, {453, 174}, {453, 0}}},
		{"部屋つばめ", []image.Point{{83, 174}, {143, 174}, {83, 114}}},
		{"部屋澪火", []image.Point{{390, 362}, {330, 362}, {330, 302}}},
		{"オカルト研究会部室", []image.Point{{271, 174}, {331, 174}, {271, 114}}},
		{"１階廊下", []image.Point{{14, 445}, {14, 505}, {74, 505}}},
		{"２階廊下", []image.Point{{173, 239}, {233, 239}, {113, 239}}},
		{"回廊", []image.Point{{798, 523}, {798, 463}, {798, 403}}},
		{"共同バス", []image.Point{{892, 258}, {952, 258}, {892, 198}}},
		{"共同キッチン", []image.Point{{761, 322}, {701, 322}, {641, 322}}},
		{"超常現象", []image.Point{{668, 86}}},
		{"古びた部屋", []image.Point{{643, 481}, {583, 481}, {523, 481}}},
	},
}

// Original room table 0x52f790.
var rentalMap = mapProfile{
	desktop: true,
	people: []string{"七海", "莉瑚", "まなつ", "湊", "ハーレム"},
	chooser: []string{"七海", "莉瑚", "まなつ", "湊"},
	tabs: []string{"七海", "莉瑚", "湊", "まなつ", "その他"},
	voiceLabels: [5]string{"七海", "莉瑚", "まなつ", "湊", "その他"},
	first: 35,
	places: []mapDestination{
		{"共同浴場", []image.Point{{655, 454}}},
		{"洗濯室", []image.Point{{342, 432}, {342, 471}}},
		{"食堂", []image.Point{{829, 85}, {873, 85}}},
		{"屋上", []image.Point{{178, 377}, {178, 422}, {178, 469}}},
		{"１階廊下", []image.Point{{767, 277}, {368, 325}, {304, 325}}},
		{"２階廊下", []image.Point{{438, 218}}},
		{"部屋七海", []image.Point{{331, 323}}},
		{"部屋莉瑚", []image.Point{{500, 254}}},
		{"部屋まなつ", []image.Point{{701, 181}}},
		{"部屋湊", []image.Point{{836, 323}}},
		{"炊事場", []image.Point{{493, 97}}},
	},
}

// Original room table 0x5290d0.
var clinicMap = mapProfile{
	desktop: true,
	people: []string{"くるみ", "怜亜", "マロン"},
	chooser: []string{"くるみ", "怜亜", "マロン"},
	tabs: []string{"くるみ", "怜亜", "マロン", "その他"},
	voiceLabels: [5]string{"くるみ", "怜亜", "マロン", "その他"},
	first: 33,
	places: []mapDestination{
		{"風呂", []image.Point{{65, 169}, {1, 169}, {76, 104}}},
		{"洗濯室", []image.Point{{136, 262}, {136, 194}, {136, 330}}},
		{"病室", []image.Point{{211, 96}, {275, 96}, {275, 32}}},
		{"廊下", []image.Point{{325, 166}, {257, 166}, {394, 166}}},
		{"薬事室", []image.Point{{304, 261}, {368, 325}, {304, 325}}},
		{"トイレ", []image.Point{{393, 96}, {393, 32}, {457, 96}}},
		{"処置室", []image.Point{{528, 124}, {528, 193}, {528, 56}}},
		{"診察室", []image.Point{{633, 124}, {633, 193}, {633, 56}}},
		{"待合室", []image.Point{{805, 307}, {874, 307}, {737, 307}}},
		{"外出", []image.Point{{869, 506}, {933, 442}, {869, 442}}},
	},
}

// Original room table 0x533840.
var nieceMap = mapProfile{
	desktop: true,
	people: []string{"雪穂", "朋実", "音々", "小夏", "ハーレム"},
	chooser: []string{"雪穂", "朋実", "音々", "小夏"},
	tabs: []string{"雪穂", "朋実", "音々", "小夏", "その他"},
	voiceLabels: [5]string{"雪穂", "朋実", "音々", "小夏", "その他"},
	first: 35,
	places: []mapDestination{
		{"場所1バー物干台", []image.Point{{445, 43}, {379, 43}, {313, 43}, {247, 43}}},
		{"場所2バー朋音部屋", []image.Point{{445, 109}, {379, 109}, {313, 109}, {247, 109}}},
		{"場所3バー雪夏部屋", []image.Point{{445, 175}, {379, 175}, {313, 175}, {247, 175}}},
		{"場所4バー脱衣場", []image.Point{{445, 241}, {379, 241}, {313, 241}, {247, 241}}},
		{"場所5バー自分部屋", []image.Point{{445, 307}, {379, 307}, {313, 307}, {247, 307}}},
		{"場所6バーリビング", []image.Point{{445, 373}, {379, 373}, {313, 373}, {247, 373}}},
		{"場所7バー調理場", []image.Point{{445, 439}, {379, 439}, {313, 439}, {247, 439}}},
		{"場所8バー喫茶店", []image.Point{{445, 505}, {379, 505}, {313, 505}, {247, 505}}},
	},
}
