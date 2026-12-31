package panel

import "math"

// Original 800x600 layout records from the PC panel data. Coordinates are
// deliberately literal: the buttons overlap and the hit order is significant.
var areaRects = [9]Rect{
	{468, 109, 158, 46}, {303, 95, 158, 46}, {150, 163, 158, 46},
	{48, 401, 158, 46}, {519, 312, 158, 46}, {640, 157, 158, 46},
	{2, 230, 158, 46}, {210, 376, 158, 46}, {352, 265, 158, 46},
}

var symbolRects = [9]Rect{
	{481, 148, 48, 39}, {332, 126, 87, 53}, {150, 200, 111, 54},
	{110, 329, 82, 77}, {537, 257, 74, 59}, {677, 189, 75, 91},
	{91, 261, 36, 44}, {273, 342, 45, 36}, {379, 202, 78, 61},
}

// effectRects are the overlay rectangles; areas without an original effect
// keep a zero rectangle, which the blit helper drops.
var effectRects = [9]Rect{
	{0, 0, 0, 0}, {314, 60, 122, 130}, {142, 134, 122, 130},
	{93, 281, 122, 130}, {514, 196, 122, 130}, {0, 0, 0, 0},
	{0, 0, 0, 0}, {0, 0, 0, 0}, {0, 0, 0, 0},
}

// origins[0] is the zero origin; origins[1..9] are the map destinations.
var origins = [10]Rect{
	{0, 0, 0, 0}, {485, 26, 0, 0}, {321, 13, 0, 0}, {167, 80, 0, 0},
	{65, 318, 0, 0}, {536, 228, 0, 0}, {657, 73, 0, 0}, {20, 148, 0, 0},
	{226, 293, 0, 0}, {370, 184, 0, 0},
}

var (
	iconWidth  = [4]int{60, 78, 44, 44}
	iconOffset = [4]int{0, 46, 41, 41}
	menuRect   = Rect{699, 0, 100, 50}
	actionRect = Rect{640, 470, 160, 130}
)

// Precomputed numbered asset names: the state machine asks for them every
// frame, so avoid formatting in the hot path.
var (
	areaButtonAssets = numberedRange("sys/ta_area_bt", 9)
	areaSymbolAssets = numberedRange("sys/ta_area_sym", 9)
	areaEffectAssets = numberedRange("sys/ta_area_effect", 6)
	glowEffectAssets = numberedRange("sys/area_effect", 6)
	characterIcons   = [4]string{
		numbered("sys/ta_charaicon", 1),
		numbered("sys/ta_charaicon", 2),
		numbered("sys/ta_charaicon", 3),
		numbered("sys/ta_charaicon", 3), // Slot 3 intentionally reuses icon 3.
	}
)

// characterIconAsset returns the icon name for a character slot.
func characterIconAsset(slot int) string {
	if slot < 0 || slot >= len(characterIcons) {
		return ""
	}
	return characterIcons[slot]
}

// pingpong maps a phase onto a 0..frames..0 triangle wave.
func pingpong(phase, frames int) int {
	if phase >= frames {
		return frames*2 - 1 - phase
	}
	return phase
}

// coordinate mirrors the original paint_texture clipping: it clamps the drag
// origin into signed 32-bit range minus the sprite extent, so INT_MIN/INT_MAX
// pointers never wrap.
func coordinate(value int64, extent int) int {
	minimum := int64(math.MinInt32)
	maximum := int64(math.MaxInt32) - int64(extent)
	if value < minimum {
		value = minimum
	}
	if value > maximum {
		value = maximum
	}
	return int(value)
}
