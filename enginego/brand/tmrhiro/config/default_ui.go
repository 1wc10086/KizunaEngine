package config

// DefaultUI 为没有 _system 的旧世代作品（MAIMIKO）生成一套可玩的默认界面。
//
// 原版把布局写在 EXE 的固定表里，srp.pac 没有 _system 可读；这里用
// 800x600 的经典 Lune 版式：底部对话框、名字在框内左上、正文 3 行。
// 只保证“能读、能点、位置合理”，不冒充像素级还原——有 _system 的作品
// 仍然走 ParseUI，不会被这套默认值覆盖。
func DefaultUI(width, height int) *UILayout {
	if width <= 0 {
		width = 800
	}
	if height <= 0 {
		height = 600
	}
	board := SlotBoard{
		Kind: 0, TileW: 360, TileH: 96, Cols: 2, Rows: 5,
		BaseX: 20, BaseY: 70, GapX: 20, GapY: 10,
		TextX: 100, TextY: 8, TextNext: 20,
		ThumbX: 8, ThumbY: 10, ThumbW: 128, ThumbH: 72,
		PageMax: 10, SlotMax: 100,
		PageX: 20, PageY: height - 30, PageW: 60, PageH: 27, PageStepX: 62,
		PagePerRow: 10,
		ReturnX: width - 120, ReturnY: height - 70, ReturnW: 100, ReturnH: 40,
		AutoX: width - 240, AutoY: height - 70, AutoW: 100, AutoH: 40,
		DelX: width - 360, DelY: height - 70, DelW: 100, DelH: 40,
		SaveType: 101,
	}
	return &UILayout{
		ScreenW: width,
		ScreenH: height,
		Save: board, Load: board,
		CharaL:  -150,
		CharaR:  150,
		Message: MessageWindow{
			// MAIMIKO 的 sys_textwindow 是 708x166、偏移 (70,430)（800x600
			// 画布）。默认布局跟这张图对齐；缺图时同一块区域画半透明底。
			X: 70, Y: height - 170, Width: 708, Height: 166,
			FontName: "ＭＳ ゴシック", FontSize: 24, FontWeight: 0,
			TextColor: 0xffffffff, ReadColor: 0xffffff80, VulgarColor: 0xffff6060,
			LineMax: 3, TextMax: 36, FrontH: 0, BackH: 0,
			TextX: 28, TextY: 44, TextNext: 30,
			NameDraw: true, NameX: 18, NameY: 8, NameWidth: 260, NameHeight: 30,
			WaitX: width - 140, WaitY: height - 70, WaitW: 24, WaitH: 24,
			WaitTimeMs: 80, WaitFrames: 4,
			TextDrawShade: 1,
		},
		Select: SelectScreen{
			// sys_select 是 456x120 的三行条（每行 40）。
			Width: 456, Height: 40, PosY: 280, NextY: 0,
			FontSize: 20, TextType: 1,
		},
		Toolbar: Toolbar{
			// MAIMIKO 的 sys_windowbutton 是 436x60，横向 6 格。
			// 这是旧世代唯一常驻的“工具按钮”入口：QSAVE/QLOAD/
			// BACKLOG/AUTO/SKIP/SYSTEM。
			//
			// 位置必须落在 sys_textwindow 的 660px 黑色面板内：
			// 窗口 X=70、内容宽 660（右侧 48px 是装饰渐变）。436 宽的
			// 工具条右对齐到黑色面板右沿 → X=70+660-436=294。
			// 以前写 800-436=364，整条工具条伸出窗口 70px 到屏幕边，
			// 玩家看到的就是“按钮位置错、点起来也对不上”。
			Width: 436, Height: 60,
			Buttons: []ToolbarButton{
				{Key: "QSAVE", Enabled: true, Kind: 0, Image: "sys_windowbutton", X: 294, Y: 140, SrcX: 0, SrcY: 0, W: 72, H: 20},
				{Key: "QLOAD", Enabled: true, Kind: 0, Image: "sys_windowbutton", X: 294 + 72, Y: 140, SrcX: 72, SrcY: 0, W: 72, H: 20},
				{Key: "BACKLOG", Enabled: true, Kind: 0, Image: "sys_windowbutton", X: 294 + 144, Y: 140, SrcX: 144, SrcY: 0, W: 72, H: 20},
				{Key: "AUTO", Enabled: true, Kind: 0, Image: "sys_windowbutton", X: 294 + 216, Y: 140, SrcX: 216, SrcY: 0, W: 72, H: 20},
				{Key: "SKIP", Enabled: true, Kind: 0, Image: "sys_windowbutton", X: 294 + 288, Y: 140, SrcX: 288, SrcY: 0, W: 72, H: 20},
				// 436 的图集实际是 6 列 × 72px（360..432），最后一格要按 72
				// 裁，宽 76 会带进右侧 4px 空白，按钮看起来多一条边。
				{Key: "SYSTEM", Enabled: true, Kind: 0, Image: "sys_windowbutton", X: 294 + 360, Y: 140, SrcX: 360, SrcY: 0, W: 72, H: 20},
			},
		},
		Defaults: make(map[string]int),
	}
}
