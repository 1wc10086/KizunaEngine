package ui

// Hit 是标准版式的控件命中。
func Hit(x, y float32) (uint8, bool) {
	return HitFor(false, x, y)
}

// HitFor 按 hd 选择 HD 或标准版式做控件命中。
func HitFor(hd bool, x, y float32) (uint8, bool) {
	if hd {
		return HitLayout(ConfigLayoutHD, x, y)
	}
	return HitLayout(ConfigLayoutStandard, x, y)
}

// IsEditionWidget 报告命令是否是演出脚本选项（36 初版、37 优化）。
func IsEditionWidget(cmd uint8) bool {
	return cmd == 36 || cmd == 37
}

// HitLayout 在指定版式的控件表里查找 (x, y)，返回第一个命中的命令。
// 矩形右、下边界不含，与 Rust 版一致。
func HitLayout(layout ConfigLayout, x, y float32) (uint8, bool) {
	var list []Widget
	switch layout {
	case ConfigLayoutHD:
		list = WidgetsHD
	case ConfigLayoutSubdir:
		list = WidgetsSubdir
	case ConfigLayoutClassic:
		list = WidgetsClassic
	default:
		list = Widgets
	}
	for _, w := range list {
		if x >= w.X0 && x < w.X1 && y >= w.Y0 && y < w.Y1 {
			return w.Cmd, true
		}
	}
	return 0, false
}

// SliderValue 是标准版式滑杆的取值换算。
func SliderValue(cmd uint8, x float32) int64 {
	return SliderValueFor(false, cmd, x)
}

// SliderValueFor 按 hd 选择 HD 或标准版式做滑杆换算。
func SliderValueFor(hd bool, cmd uint8, x float32) int64 {
	if hd {
		return SliderValueLayout(ConfigLayoutHD, cmd, x)
	}
	return SliderValueLayout(ConfigLayoutStandard, cmd, x)
}

// SliderValueLayout 把滑杆 x 坐标换算成 0..100 的存储值。
// pad/span 是各版式轨道相对命中左端的留白与有效长度。
func SliderValueLayout(layout ConfigLayout, cmd uint8, x float32) int64 {
	var list []Slider
	var pad, span float32
	switch layout {
	case ConfigLayoutHD:
		list, pad, span = SlidersHD, 0, 200
	case ConfigLayoutSubdir:
		list, pad, span = SlidersSubdir, 12, 201
	case ConfigLayoutClassic:
		list, pad, span = SlidersClassic, 11, 200
	default:
		list, pad, span = Sliders, 11, 200
	}
	var x0 float32
	for _, s := range list {
		if s.Cmd == cmd {
			x0 = s.HitX
			break
		}
	}
	v := clampF32(x-x0-pad, 0, span)
	return SliderMirror(layout, cmd, roundToI64(v*100/span))
}

// SliderMirror 在滑杆存储值与旋钮位置之间换算（映射是自身的逆）。
// 消息速度存的是等待时间，而子目录界面把轨道标成慢 → 快，
// 所以那里 1..=3 号滑杆的旋钮方向相反。
func SliderMirror(layout ConfigLayout, cmd uint8, value int64) int64 {
	if layout == ConfigLayoutSubdir && cmd >= 1 && cmd <= 3 {
		return 100 - value
	}
	return value
}
