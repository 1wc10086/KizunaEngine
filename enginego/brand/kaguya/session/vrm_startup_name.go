package session

func (s *Session) startupNameButtons() []vrmButton {
	buttons := s.originalNameButtons()
	buttons = append(buttons,
		vrmStates("startup-show", "する", "タイトル画面_名前変更_する", "on", "target", "click", "", true),
		vrmStates("startup-hide", "しない", "タイトル画面_名前変更_しない", "on", "target", "click", "", true),
	)
	for i := len(buttons)-2; i < len(buttons); i++ {
		if s.vrmHideStartupName == (buttons[i].key == "startup-hide") {
			buttons[i].base = buttons[i].target
		}
	}
	return buttons
}

func (s *Session) drawStartupName() {
	// Both name flows use the artwork from the installed game. Only the
	// startup prompt includes the option to show it on the next new game.
	s.drawOriginalName()
	s.vrmSprite(s.namePlate("_ダイアログ"))
}
