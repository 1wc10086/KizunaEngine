package session

import "image"

// Marker positions are relative to the original 1280×720 map. Each row
// lists the anchors in occupant order. Unused (0,0) pairs are padding.

// Room table 0x50edf0.
var homeMap = mapProfile{
	desktop: true,
	people: []string{"露", "英", "米", "ハーレム"},
	tabs: []string{"露", "英", "米", "その他"},
	voiceLabels: [5]string{"ナターシャ", "グレース", "ブリア", "その他"},
	first: 38,
	places: []mapDestination{
		{"俺の部屋", []image.Point{{1086, 211}, {1180, 314}, {1067, 335}}},
		{"和室", []image.Point{{921, 52}, {877, 161}, {892, 186}}},
		{"洋間", []image.Point{{724, 111}, {774, 4}}},
		{"はなれ廊下", []image.Point{{737, 214}, {619, 174}}},
		{"台所", []image.Point{{288, 140}, {404, 176}}},
		{"リビング", []image.Point{{149, 337}, {265, 373}}},
		{"庭", []image.Point{{702, 439}, {814, 471}}},
		{"洗面風呂", []image.Point{{383, 424}, {383, 529}, {489, 376}}},
		{"外", []image.Point{{13, 604}, {13, 491}, {128, 606}}},
	},
}

// Room table 0x510df0.
var bubbleMap = mapProfile{
	desktop: true,
	people: []string{"凪咲", "楓花", "千聖", "彌月", "ハーレム"},
	tabs: []string{"凪咲", "楓花", "千聖", "彌月", "その他"},
	voiceLabels: [5]string{"凪咲", "楓花", "千聖", "彌月", "その他"},
	first: 39,
	places: []mapDestination{
		{"俺の部屋", []image.Point{{1066, 22}, {964, 22}, {964, 124}}},
		{"楓花の部屋", []image.Point{{724, 382}}},
		{"千聖の部屋", []image.Point{{1130, 145}}},
		{"２階廊下", []image.Point{{983, 405}, {1081, 303}, {1081, 405}}},
		{"リビングダイニング", []image.Point{{313, 208}, {415, 310}, {313, 310}}},
		{"浴室　明シャワー", []image.Point{{10, 126}, {112, 208}, {10, 228}}},
		{"浴室　暗シャワー", []image.Point{{212, 532}, {294, 430}}},
		{"浴室大", []image.Point{{45, 333}, {147, 398}, {45, 435}}},
		{"浴室小", []image.Point{{111, 23}, {213, 79}, {315, 79}, {9, 23}}},
		{"浴室ジャグジー", []image.Point{{702, 173}, {804, 71}}},
		{"学校町", []image.Point{{540, 538}, {642, 538}, {744, 593}, {438, 593}}},
	},
}

// Room table 0x511f08.
var juiceMap = mapProfile{
	desktop: true,
	people: []string{"朱莉", "桃華", "蒼唯", "ひより", "ハーレム"},
	tabs: []string{"朱莉", "桃華", "蒼唯", "ひより", "その他"},
	voiceLabels: [5]string{"朱莉", "桃華", "ひより", "蒼唯", "その他"},
	first: 39,
	places: []mapDestination{
		{"俺の部屋", []image.Point{{407, 130}, {295, 150}, {184, 150}}},
		{"桃華の部屋", []image.Point{{552, 435}}},
		{"蒼唯の部屋", []image.Point{{341, 5}}},
		{"ひよりの部屋", []image.Point{{484, 250}}},
		{"朱莉の家", []image.Point{{56, 532}}},
		{"2階廊下", []image.Point{{218, 334}, {290, 454}}},
		{"屋外", []image.Point{{821, 569}, {934, 569}}},
		{"屋上", []image.Point{{832, 161}, {898, 279}, {1014, 246}, {1131, 215}}},
		{"ベランダ", []image.Point{{600, 197}, {672, 316}}},
		{"喫茶店", []image.Point{{252, 600}, {539, 599}, {652, 565}}},
	},
}

// The translated marker names in these editions are not necessarily
// the speaker names or the order used in the native sound records.
func (p *mapProfile) speakers() []string {
	if p.desktop {
		return p.voiceLabels[:len(p.tabs)]
	}
	return p.tabs
}
