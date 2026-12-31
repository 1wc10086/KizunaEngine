// 菜单逻辑：menu.c 的移植。
//
// 上游用 microui 在 SDL 窗口里画右键菜单（存档/读档/设置/跳过/退出）。
// Kizuna 的宿主已经用 Flutter 提供这些界面，所以这里只保留菜单状态与
// 动作逻辑：菜单项触发时设置 HostRequest，由宿主打开对应页面。
package engine

// menuState 对应 menu.c 的静态状态。
type menuState struct {
	skipEnabled   bool
	skipActivated bool
	menuOpen      bool
}

var menu menuState

// menuInit 对应 menu_init。
func (e *Engine) menuInit() {
	menu = menuState{skipEnabled: true}
}

// menuSetSkipState 对应 menu_setSkipState：宿主菜单据此显示跳过开关。
func (e *Engine) menuSetSkipState(enabled, activated bool) {
	menu.skipEnabled = enabled
	menu.skipActivated = activated
}

// menuOpenMenu 对应 menu_open：右键菜单。
func (e *Engine) menuOpenMenu() {
	menu.menuOpen = true
	e.hostRequestCmd("menu")
}

// menuQuitMenuOpen 对应 menu_quitmenu_open。
func (e *Engine) menuQuitMenuOpen() {
	e.hostRequestCmd("exit")
}

// menuResetMenuOpen 对应 menu_resetmenu_open。
func (e *Engine) menuResetMenuOpen() {
	e.hostRequestCmd("restart")
}
