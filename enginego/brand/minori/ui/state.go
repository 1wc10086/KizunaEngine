package ui

import "kizuna/enginego/brand/minori/state"

// ConfigState 是设置页的淡入淡出状态机与交互暂存。
// 可选命令字段用指针表示 Rust 的 Option<u8>，nil 即 None。
type ConfigState struct {
	fadeIn  uint32
	fadeOut uint32
	closing bool

	// Dead 表示关闭动画结束，设置页可以从场景里移除。
	Dead bool
	// Drag 是正在拖动的滑杆命令。
	Drag *uint8
	// Hover 是鼠标悬停的控件命令。
	Hover *uint8
	// PressedButton 是按下的 OK / CANCEL 按钮命令。
	PressedButton *uint8
	// ScreenMode 是设置页里暂存的屏幕模式选择：0 窗口、其它全屏。
	// 关闭时由调用方交回窗口层，本包不实现窗口平台代码。
	ScreenMode int64
	// FontName 是当前预览字体；OriginalFontName 是打开设置页时的字体。
	FontName         string
	OriginalFontName string
}

// NewConfigState 打开设置页：读取设置里的屏幕模式与当前字体。
func NewConfigState(s state.Settings, activeFont string) *ConfigState {
	return &ConfigState{
		ScreenMode:       s.ScreenMode,
		FontName:         activeFont,
		OriginalFontName: activeFont,
	}
}

// IsActive 表示淡入完成且没有在关闭，此时才接收输入。
func (c *ConfigState) IsActive() bool {
	return !c.closing && c.fadeIn >= 255
}

// BeginClose 开始关闭：清掉拖动与按下的按钮，悬停保留到下一帧。
func (c *ConfigState) BeginClose() {
	c.closing = true
	c.Drag = nil
	c.PressedButton = nil
}

// Tick 推进一帧（每帧 4/255 的淡入或淡出）。
func (c *ConfigState) Tick() {
	if c.closing {
		c.fadeOut += 4
		if c.fadeOut > 255 {
			c.fadeOut = 255
		}
		if c.fadeOut >= 255 {
			c.Dead = true
		}
		return
	}
	c.fadeIn += 4
	if c.fadeIn > 255 {
		c.fadeIn = 255
	}
}

// Alpha 是当前不透明度 0..1：淡入减淡出，饱和到 0。
func (c *ConfigState) Alpha() float32 {
	var a uint32
	if c.fadeIn > c.fadeOut {
		a = c.fadeIn - c.fadeOut
	}
	if a > 255 {
		a = 255
	}
	return float32(a) / 255
}

// DragCmd 返回拖动中的命令；未拖动时 ok=false。
func (c *ConfigState) DragCmd() (uint8, bool) {
	if c.Drag == nil {
		return 0, false
	}
	return *c.Drag, true
}

// HoverCmd 返回悬停的命令；没有悬停时 ok=false。
func (c *ConfigState) HoverCmd() (uint8, bool) {
	if c.Hover == nil {
		return 0, false
	}
	return *c.Hover, true
}

// PressedCmd 返回按下的按钮命令；没有按下时 ok=false。
func (c *ConfigState) PressedCmd() (uint8, bool) {
	if c.PressedButton == nil {
		return 0, false
	}
	return *c.PressedButton, true
}
