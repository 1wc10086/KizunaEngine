package session

import (
	"strconv"

	"kizuna/enginego/brand/kaguya/vm"
)

// The two choice modes read different signed words. A negative word asks
// the player. Ordinary choices, including the end-of-route menu, stay manual.
func (s *Session) presetChoice(cmd vm.MenuCmd) (int, bool) {
	if !(s.linkPreferences() || s.desktopDialogs()) || (cmd.Mode != 1 && cmd.Mode != 2) {
		return 0, false
	}
	n := int(int16(s.programWords[1+cmd.Mode]))
	return n, n >= 0 && n < len(cmd.Choice)
}

const countdownSuffix = 40

// Each script sets countdown_suffix immediately before the matching line.
// A save or a skip can jump straight to any digit, so no timer is involved.
func (s *Session) drawCountdown() {
	if s.machine == nil || !s.showMessageFrame || s.menuPending {
		return
	}
	digit := int(s.machine.Variables().Get(countdownSuffix))
	side, size := int(s.programWords[5]), int(s.programWords[6])
	if digit < 0 || digit > 4 || side < 0 || side > 1 || size < 0 || size > 2 {
		return
	}
	color := "ホワイト"
	if s.programWords[7] == 1 {
		color = "グレー"
	}
	if s.programWords[8] == 1 {
		color += "半透明"
	}
	// The executable's two coordinate tables put the right column first.
	x := 1222 - size*12
	if side == 1 {
		x = 36 - size*12
	}
	scale := [...]string{"小", "中", "大"}[size]
	const stem = "射精カウントダウン_"
	s.vrmAt(stem+color+"射精まで"+scale+".alp", x, 627-17*size)
	s.vrmAt(stem+strconv.Itoa(digit+1)+color+scale+".alp", x, 640-13*size)
}
