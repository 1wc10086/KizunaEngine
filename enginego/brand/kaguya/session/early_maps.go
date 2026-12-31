package session

import "image"

// Room order and anchor order are both significant. The script writes a
// room index per actor, and the executable assigns the next free anchor
// in that room. The final marker represents a group event.

// Room table 0x50ccf8.
var familyMap = mapProfile{
	chooser: []string{"岬","唯那","希実華"},
	desktop: true,
	people: []string{"岬", "唯那", "希実華", "ハーレム"},
	tabs: []string{"岬", "唯那", "希実華", "その他"},
	voiceLabels: [5]string{"岬", "唯那", "希実華", "その他"},
	first: 34,
	places: []mapDestination{
		{"リビング", []image.Point{{761, 144}}},
		{"ダイニング", []image.Point{{831, 290}, {888, 232}}},
		{"部屋自分", []image.Point{{373, 213}, {302, 213}, {373, 287}}},
		{"部屋岬", []image.Point{{529, 330}}},
		{"部屋唯那", []image.Point{{734, 304}}},
		{"部屋希実華", []image.Point{{241, 380}}},
		{"風呂洗面所", []image.Point{{587, 209}, {646, 261}}},
		{"庭", []image.Point{{943, 136}, {885, 82}}},
		{"２階庭", []image.Point{{19, 223}, {19, 297}}},
		{"２階廊下", []image.Point{{314, 98}}},
		{"屋外", []image.Point{{140, 446}, {140, 372}, {211, 446}}},
	},
}

// Room table 0x50ee10.
var teachersMap = mapProfile{
	chooser: []string{"柚月","智美","まどか","愛子"},
	desktop: true,
	people: []string{"まどか", "智美", "愛子", "柚月", "ハーレム"},
	tabs: []string{"まどか", "智美", "愛子", "柚月", "その他"},
	voiceLabels: [5]string{"まどか", "智美", "愛子", "柚月", "その他"},
	first: 43,
	places: []mapDestination{
		{"音楽室", []image.Point{{3, 89}, {52, 89}, {101, 89}}},
		{"屋内運動場", []image.Point{{3, 159}, {52, 159}, {101, 159}, {150, 159}}},
		{"教室", []image.Point{{3, 229}, {52, 229}, {101, 229}}},
		{"運動場", []image.Point{{3, 299}, {52, 299}, {101, 299}}},
		{"教職員寮", []image.Point{{3, 369}, {52, 369}, {101, 369}, {150, 369}}},
		{"社会科準備室", []image.Point{{974, 89}, {925, 89}, {876, 89}}},
		{"ゼミ棟", []image.Point{{974, 159}, {925, 159}, {876, 159}, {827, 159}}},
		{"体育準備室", []image.Point{{974, 229}, {925, 229}, {876, 229}, {827, 229}}},
		{"国語準備室", []image.Point{{974, 369}, {925, 369}, {876, 369}}},
	},
}

// Room table 0x50ddd0.
var littleSisterMap = mapProfile{
	desktop: true,
	people: []string{"愛結架", "紬", "恋", "ハーレム"},
	tabs: []string{"愛結架", "紬", "恋", "その他"},
	voiceLabels: [5]string{"愛結架", "紬", "恋", "その他"},
	first: 38,
	places: []mapDestination{
		{"自分の部屋", []image.Point{{1065, 241}, {1160, 184}, {1160, 282}}},
		{"愛結架の部屋", []image.Point{{887, 317}}},
		{"紬の部屋", []image.Point{{856, 0}}},
		{"恋の部屋", []image.Point{{682, 118}}},
		{"ベランダ", []image.Point{{934, 132}, {934, 224}}},
		{"リビング", []image.Point{{330, 339}, {330, 481}, {235, 396}}},
		{"ダイニング", []image.Point{{516, 455}, {611, 455}}},
		{"庭", []image.Point{{502, 210}, {502, 304}, {410, 261}}},
		{"バス洗面トイレ", []image.Point{{260, 149}, {352, 91}, {168, 207}}},
		{"外", []image.Point{{632, 616}, {724, 616}}},
	},
}

// Room table 0x50ddf0.
var lodgingMap = mapProfile{
	desktop: true,
	people: []string{"七菜海", "佳恋", "美雨", "ハーレム"},
	tabs: []string{"七菜海", "佳恋", "美雨", "その他"},
	voiceLabels: [5]string{"七菜海", "佳恋", "美雨", "その他"},
	first: 38,
	places: []mapDestination{
		{"自分の部屋", []image.Point{{341, 122}, {249, 100}, {249, 192}}},
		{"七菜海の部屋", []image.Point{{137, 78}}},
		{"佳恋の部屋", []image.Point{{1040, 503}}},
		{"美雨の部屋", []image.Point{{1187, 340}}},
		{"開かずの物置", []image.Point{{871, 198}, {871, 290}, {963, 321}}},
		{"リビング", []image.Point{{981, 620}, {889, 620}}},
		{"共同キッチン", []image.Point{{786, 495}, {694, 495}, {878, 495}}},
		{"共同浴場", []image.Point{{871, 382}, {779, 359}, {687, 334}}},
		{"裏庭", []image.Point{{1070, 304}, {1070, 212}}},
		{"廊下", []image.Point{{986, 395}}},
		{"隣のキッチン", []image.Point{{669, 207}}},
		{"ヘアーサロン", []image.Point{{560, 352}, {510, 444}}},
	},
}

// Room table 0x50fe30.
var beachMap = mapProfile{
	chooser: []string{"環","志帆","夏華","あやね"},
	desktop: true,
	people: []string{"夏華", "環", "志帆", "あやね", "宝", "ハーレム"},
	tabs: []string{"夏華", "環", "志帆", "あやね", "その他"},
	voiceLabels: [5]string{"夏華", "環", "志帆", "あやね", "その他"},
	first: 43,
	places: []mapDestination{
		{"ビーチ", []image.Point{{31, 244}, {94, 182}, {31, 182}, {31, 306}}},
		{"洗面所", []image.Point{{206, 176}, {266, 213}, {416, 352}}},
		{"ランドリー", []image.Point{{144, 255}}},
		{"共同リビング", []image.Point{{329, 315}, {329, 253}, {269, 285}, {269, 347}}},
		{"受付", []image.Point{{208, 393}, {148, 361}, {268, 425}}},
		{"共同キッチン", []image.Point{{412, 413}, {412, 351}, {352, 384}, {412, 289}}},
		{"シャワー", []image.Point{{537, 394}, {476, 463}, {415, 532}}},
		{"自分部屋", []image.Point{{606, 59}, {606, 121}, {546, 92}, {546, 30}}},
		{"女子大生部屋", []image.Point{{747, 389}, {747, 327}, {687, 360}}},
		{"テラス", []image.Point{{730, 76}, {793, 76}, {760, 136}}},
		{"空き部屋1", []image.Point{{623, 441}, {686, 441}, {623, 503}}},
		{"空き部屋2", []image.Point{{951, 58}, {888, 58}, {951, 120}}},
		{"空き部屋3", []image.Point{{454, 136}, {514, 168}, {454, 74}}},
		{"いとこ部屋", []image.Point{{875, 142}}},
		{"宝", []image.Point{{973, 218}}},
	},
}
