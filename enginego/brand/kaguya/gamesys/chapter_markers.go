package gamesys

import (
	"image"
	"slices"
)

// Each row follows the script sequence for one actor. The room number
// belongs to the chapter, not to the actor or the order of the art files.
type chapterMap struct {
	rooms [4][]uint8
	anchors []image.Point
}

var chapterMaps = map[string]chapterMap{
	"KA-0079": {
		rooms: [4][]uint8{{1, 3, 6, 2, 5}, {5, 4, 1, 7, 1}, {3, 0, 0, 8, 8}, {2, 9, 6, 11, 9}},
		anchors: []image.Point{
			{373, 391}, {526, 368}, {195, 436}, {780, 4}, {675, 328}, {215, 0},
			{843, 333}, {353, 30}, {440, 145}, {577, 1}, {685, 63}, {15, 90},
		},
	},
	"KA-0071": {
		rooms: [4][]uint8{{6, 7, 1, 2}, {2, 6, 1, 3}, {8, 3, 0, 5}, {1, 1, 1, 4}},
		anchors: []image.Point{
			{220, 177}, {152, 390}, {395, 8}, {439, 389}, {635, 273},
			{635, 11}, {855, 1}, {748, 166}, {871, 204},
		},
	},
	"KA-0087": {
		rooms: [4][]uint8{{1, 1, 4, 1, 0}, {2, 2, 2, 5, 2}, {0, 0, 0, 0, 0}, {3, 0, 5, 0, 3}},
		anchors: []image.Point{{710, 339}, {572, 80}, {765, 26}, {375, 405}, {350, 136}, {91, 274}},
	},
}

// The location tables in CMapView use the number of occupants and their
// original order. KA-0087 has asymmetric spacing at the two shared sites.
func (m chapterMap) marker(product string, room uint8, count, slot int) image.Point {
	at := m.anchors[room]
	switch product {
	case "KA-0079":
		at.X += 100*slot - 50*(count-1)
	case "KA-0071":
		at.X += 114*slot - 57*(count-1)
	case "KA-0087":
		switch {
		case room == 0 && count == 2:
			at.X = [2]int{698, 838}[slot]
		case room == 0 && count == 3:
			at.X = [3]int{638, 766, 893}[slot]
		case room == 5 && count == 2:
			at.X = [2]int{33, 162}[slot]
		}
	}
	return at
}

func (s *Session) placeChapterMarkers(m chapterMap, buttons []menuButton) {
	var rooms [4]uint8
	var count, used [12]int
	for i, row := range m.rooms {
		seq := s.variables[s.routeMap.routes[i].sequence]
		rooms[i] = row[max(0, min(int(seq), len(row)-1))]
		count[rooms[i]]++
	}
	for i, room := range rooms {
		at := m.marker(s.progress.product, room, count[room], used[room])
		used[room]++
		// The preview session shares the atlas with the live map. Translate
		// only the tile metadata and keep all sprite pixels shared.
		states := slices.Clone(buttons[i].states)
		for j := range states {
			states[j].x += at.X
			states[j].y += at.Y
		}
		buttons[i].states = states
	}
}
