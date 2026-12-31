package session

import "kizuna/enginego/brand/onscripter/runtime"

// vkToKey 把宿主（Dart 的 vkForKey 生成的）Win32 虚拟键码翻译成
// runtime 的事件键码。未识别的键返回 KeyNone，事件循环会忽略它。
func vkToKey(vk int) int {
	switch {
	case vk >= 0x30 && vk <= 0x39: // 主键盘数字
		return vk
	case vk >= 0x41 && vk <= 0x5A: // 字母
		return vk
	case vk >= 0x70 && vk <= 0x7B: // F1..F12
		return runtime.KeyF1 + (vk - 0x70)
	case vk >= 0x60 && vk <= 0x69: // 小键盘数字
		return runtime.KeyKp0 + (vk - 0x60)
	}
	switch vk {
	case 0x08:
		return runtime.KeyBackspace
	case 0x09:
		return runtime.KeyTab
	case 0x0D:
		return runtime.KeyReturn
	case 0x10:
		return runtime.KeyShift
	case 0x11:
		return runtime.KeyCtrl
	case 0x1B:
		return runtime.KeyEsc
	case 0x20:
		return runtime.KeySpace
	case 0x21:
		return runtime.KeyPageUp
	case 0x22:
		return runtime.KeyPageDown
	case 0x23:
		return runtime.KeyEnd
	case 0x24:
		return runtime.KeyHome
	case 0x25:
		return runtime.KeyLeft
	case 0x26:
		return runtime.KeyUp
	case 0x27:
		return runtime.KeyRight
	case 0x28:
		return runtime.KeyDown
	case 0x2D:
		return runtime.KeyInsert
	case 0x2E:
		return runtime.KeyDelete
	case 0xBD:
		return runtime.KeyMinus
	case 0x6D:
		return runtime.KeyKpMinus
	}
	return runtime.KeyNone
}
