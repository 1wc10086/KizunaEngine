package ui

import "math"

// FlatVoiceRows 是扁平设置页（HD / 标准 / 800x600）从 configBase.png
// 推导出的角色语音勾选框位置与点击区。
type FlatVoiceRows struct {
	// Checks 是每个角色配音开关对应的 checkmark.png 左上角坐标
	// （按当前版式的角色顺序排列）。
	Checks [][2]float32
	// Hits 是每个角色配音开关对应的点击命中矩形 [x0, y0, x1, y1]
	// （覆盖方框及右侧文字）。
	Hits [][4]float32
}

// Hit 返回命中 (x, y) 的角色语音命令。下标与 Hits 一一对应；
// 下标超出 MaxVoiceToggles 时与 Rust 版一样直接返回失败。
func (f *FlatVoiceRows) Hit(x, y float32) (uint8, bool) {
	for i, r := range f.Hits {
		if x >= r[0] && x < r[2] && y >= r[1] && y < r[3] {
			return VoiceCmd(i)
		}
	}
	return 0, false
}

// TableCmdReplaced 报告坐标表里的 cmd 是否被推导出的热区接管。
// 没推导出任何行时坐标表原样生效。
func (f *FlatVoiceRows) TableCmdReplaced(cmd uint8) bool {
	if len(f.Hits) == 0 {
		return false
	}
	_, ok := VoiceCmdIndex(cmd)
	return ok
}

// SubdirRows 是子目录设置页里与坐标表版式不同的部分，从底图推导。
// 例如 genesis 的音量有四行且每行带 MUTE、角色语音有八项；
// 前奏诗是三行无 MUTE、七项。
type SubdirRows struct {
	// Volume 是右栏音量滑轨，从上到下：BGM、语音、音效、H 场景音效
	// （作品有这项设置时）。
	Volume [][4]float32
	// Mutes 是每行音量左侧的 MUTE 按钮（底图上画着）；没有时为 nil。
	Mutes []*[4]float32
	// Voices 是全部角色语音选项的圆点中心，按列排（左列从上到下，再右列）。
	Voices [][2]float32
	// Hse 表示作品有 H 场景音效设置，第 4 行接 HSEVolume/HSEMute。
	Hse bool
}

// Hit 返回命中 (x, y) 的控件命令。返回失败时再查坐标表
// （TableCmdReplaced 为 true 的命令跳过）。
func (r *SubdirRows) Hit(x, y float32) (uint8, bool) {
	inside := func(rect [4]float32) bool {
		return x >= rect[0] && x < rect[2] && y >= rect[1] && y < rect[3]
	}
	rows := r.Rows()
	for i, t := range r.Volume {
		if i >= rows {
			break
		}
		// 滑轨热区上下各放宽一点，方便拖动旋钮。
		if inside([4]float32{t[0] - 6, t[1] - 3, t[2] + 6, t[3] + 3}) {
			if i == 3 {
				return HSEVolume, true
			}
			return uint8(17 + i), true
		}
	}
	for i, m := range r.Mutes {
		if i >= rows {
			break
		}
		if m == nil {
			continue
		}
		if inside(*m) {
			if i == 3 {
				return HSEMute, true
			}
			return uint8(20 + i), true
		}
		// TEST 在 MUTE 左边。
		if inside([4]float32{m[0] - 48, m[1], m[0], m[3]}) {
			if i == 3 {
				return HSETest, true
			}
			return uint8(23 + i), true
		}
	}
	for i, v := range r.Voices {
		if i >= MaxVoiceToggles {
			break
		}
		if inside([4]float32{v[0] - 16, v[1] - 15, v[0] + 140, v[1] + 15}) {
			return VoiceCmd(i)
		}
	}
	return 0, false
}

// Rows 返回有设置对应的音量行数：BGM、语音、音效，加上可选的 H 场景音效。
func (r *SubdirRows) Rows() int {
	if r.Hse {
		return 4
	}
	return 3
}

// TableCmdReplaced 报告坐标表里被推导结果取代的命令
// （音量、MUTE、TEST、角色语音）。
func (r *SubdirRows) TableCmdReplaced(cmd uint8) bool {
	if len(r.Volume) > 0 && cmd >= 17 && cmd <= 25 {
		return true
	}
	if len(r.Voices) > 0 {
		if _, ok := VoiceCmdIndex(cmd); ok {
			return true
		}
	}
	return false
}

// KnobX 返回音量滑轨第 row 行上旋钮的左端（旋钮宽 knobW，值 0..100）。
func (r *SubdirRows) KnobX(row int, value int64, knobW float32) (float32, bool) {
	if row < 0 || row >= len(r.Volume) {
		return 0, false
	}
	t := r.Volume[row]
	v := float32(clampI64(value, 0, 100))
	return t[0] + (t[2]-t[0]-knobW)*v/100, true
}

// SliderValue 把滑杆上的 x 坐标换算成 0..100 的值。
func (r *SubdirRows) SliderValue(cmd uint8, x, knobW float32) (int64, bool) {
	var row int
	switch {
	case cmd >= 17 && cmd <= 19:
		row = int(cmd - 17)
	case cmd == HSEVolume && r.Hse:
		row = 3
	default:
		return 0, false
	}
	if row >= len(r.Volume) {
		return 0, false
	}
	t := r.Volume[row]
	span := maxF32(t[2]-t[0]-knobW, 1)
	v := clampF32((x-t[0]-knobW/2)/span, 0, 1)
	return roundToI64(v * 100), true
}

func roundToI64(v float32) int64 {
	f := math.Round(float64(v))
	if math.IsNaN(f) {
		// Rust 的 `as i64` 对 NaN 饱和为 0，这里保持一致。
		return 0
	}
	return int64(f)
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampI64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
