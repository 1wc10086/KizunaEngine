package session

import "image"

// The island and the inn use the same VRM screens, but the character
// indices in the prologue are independent of the map and gallery indices.
// Start.exe 0x60e378 lists the four columns from left to right. Returning
// the gallery index here would exchange the second and fourth story flags.
var summerPrologue = [...]string{"夏音", "心夏", "鈴夏", "和夏菜"}
var summerMapPeople = [...]string{"夏音", "和夏菜", "鈴夏", "心夏", "ハーレム"}
var summerGalleryNames = [...]string{"夏音", "和夏菜", "鈴夏", "心夏", "その他"}

// GameMapProgram counts preceding occupants of the same place and reads
// the next coordinate pair in that room's record at 0x60e150. The unused
// pairs are zero padding, never a fallback destination at the screen origin.
var summerMapPlaces = []mapDestination{
	{"玄関居間", []image.Point{{232, 327}, {332, 359}}},
	{"シーサイドの間", []image.Point{{660, 135}, {614, 233}, {560, 103}, {514, 201}}},
	{"サンセットの間", []image.Point{{812, 488}, {766, 586}, {666, 564}, {712, 456}}},
	{"ハイビスカスの間", []image.Point{{806, 274}, {852, 176}, {906, 306}}},
	{"縁側", []image.Point{{56, 271}, {10, 369}}},
	{"台所", []image.Point{{370, 119}, {416, 21}, {270, 87}}},
	{"風呂洗面便所", []image.Point{{594, 414}, {548, 512}, {448, 480}}},
	{"外", []image.Point{{996, 161}, {1096, 193}, {1142, 95}, {1042, 63}}},
}

func (s *Session) camoPrologueCast() []string {
	if s.mapStyle != nil {
		return s.mapStyle.chooser
	}
	if s.summer {
		return summerPrologue[:]
	}
	return camoCharacters[:]
}

func (s *Session) camoGalleryCast() []string {
	if len(s.archiveTabs) != 0 {
		return s.archiveTabs
	}
	if s.mapStyle != nil {
		return s.mapStyle.tabs
	}
	if s.summer {
		return summerGalleryNames[:]
	}
	return camoGalleryNames[:]
}

func (s *Session) camoMapCast() []string {
	if s.mapStyle != nil {
		return s.mapStyle.people
	}
	if s.summer {
		return summerMapPeople[:]
	}
	return camoMapPeople[:]
}

func (s *Session) camoDestinations() []mapDestination {
	if s.mapStyle != nil {
		return s.mapStyle.places
	}
	if s.summer {
		return summerMapPlaces
	}
	return camoMapPlaces
}

func (s *Session) camoMapHit(at image.Point) image.Rectangle {
	size := 64
	if s.summer {
		// mapコマhitcheck.alp has an 81px mask inset by one pixel.
		size = 81
		at = at.Add(image.Pt(1, 1))
	}
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(size, size))}
}
