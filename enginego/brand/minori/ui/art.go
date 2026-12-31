package ui

// ConfigLayout 是设置页的版式来源。
type ConfigLayout int

const (
	// ConfigLayoutStandard 是 eden 1024x640 的整页底图。
	ConfigLayoutStandard ConfigLayout = iota
	// ConfigLayoutHD 是 1280x720 的整页底图。
	ConfigLayoutHD
	// ConfigLayoutSubdir 是 config/ 子目录里的 1280x720 三栏界面。
	ConfigLayoutSubdir
	// ConfigLayoutClassic 是 800x600 的早期界面。
	ConfigLayoutClassic
)

// ArtGeometry 是整页底图式设置页（标准、HD、800x600）的绘制坐标。
type ArtGeometry struct {
	Sliders     []Slider
	MuteChecks  [][2]float32
	VoiceChecks [][2]float32
	Checks      []CheckSpot
	// Hover 是 OK、CANCEL 悬停圈的左上角。
	Hover [2][2]float32
	// Screen 是屏幕模式勾选：窗口、全屏。
	Screen    [2][2]float32
	FaceBox   [4]float32
	SampleBox [4]float32
}

// ArtGeometryFor 返回版式对应的绘制坐标。子目录版式沿用标准版式的
// 整页坐标表（它的差异由 SubdirRows 从底图推导）。
func ArtGeometryFor(layout ConfigLayout) ArtGeometry {
	switch layout {
	case ConfigLayoutHD:
		return ArtGeometry{
			Sliders:     SlidersHD,
			MuteChecks:  MuteChecksHD,
			VoiceChecks: VoiceChecksHD,
			Checks:      ChecksHD,
			Hover:       [2][2]float32{{584, 594}, {700, 594}},
			Screen:      [2][2]float32{{318, 168}, {318, 122}},
			FaceBox:     [4]float32{42, 422, 270, 466},
			SampleBox:   [4]float32{48, 470, 240, 542},
		}
	case ConfigLayoutClassic:
		return ArtGeometry{
			Sliders:     SlidersClassic,
			MuteChecks:  MuteChecksClassic,
			VoiceChecks: VoiceChecksClassic,
			Checks:      ChecksClassic,
			Hover:       [2][2]float32{{579, 541}, {673, 541}},
			Screen:      [2][2]float32{{310, 96}, {310, 52}},
			FaceBox:     [4]float32{24, 358, 256, 406},
			SampleBox:   [4]float32{40, 402, 218, 484},
		}
	default: // Standard、Subdir
		return ArtGeometry{
			Sliders:     Sliders,
			MuteChecks:  MuteChecks,
			VoiceChecks: VoiceChecks,
			Checks:      Checks,
			Hover:       [2][2]float32{{679, 541}, {803, 541}},
			Screen:      [2][2]float32{{415, 112}, {415, 68}},
			FaceBox:     [4]float32{129, 374, 361, 422},
			SampleBox:   [4]float32{145, 418, 323, 500},
		}
	}
}
