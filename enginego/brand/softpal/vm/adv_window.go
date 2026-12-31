package vm

// ADVWindowSprite creates the PAL message-panel layer from the same resource
// selected by text_set_base. Text coordinates are authored in stage pixels;
// full-width bases are anchored at x=0 and the speaker-name Y lane.
func (m *Machine) ADVWindowSprite(a *Assets) (Sprite, bool) {
	t := &m.Text
	if !t.Initialized || !t.Visible || t.Body == "" || m.History.active {
		return Sprite{}, false
	}
	_, bodyY, wrap, size, pitch := m.textGeometry()
	x,y := t.InitArgs[6],bodyY-18
	if x==0 {
		x=t.Rect[0]
		if x==0 { x=72 }
	}
	panel := Sprite{X: x, Y: y, ScaleX: 100, ScaleY: 100,
		Alpha: 255, Visible: true, Priority: m.ADVDepth(), ScaleAtOrigin: true}
	if t.Base != 0 && t.Base != 0x0fffffff && a.ImageLayout != nil {
		if name, ok := m.resolveResourceString(t.Base, a); ok && name != "" {
			if image, ok := a.ImageLayout(name); ok && image.Width > 0 && image.Height > 0 {
				panel.Asset = name
				panel.Width, panel.Height = image.Width, image.Height
				panel.Y = t.InitArgs[1]
				if image.Width >= a.Width {
					panel.X = 0
				}
				panel.Alpha = clampI32(t.Alpha, 0, 255)
				m.applyADVPanelAction(&panel)
				return panel, true
			}
		}
	}
	// The reference player synthesizes the fallback as a PAL sprite too.
	// Preserve the same padding and minimum size when no base was selected.
	font := m.Font
	font.Size = size
	var textWidth int32
	for _, line := range t.Lines {
		textWidth = max(textWidth, font.Measure(line.Text))
	}
	panel.Width = max(760, wrap, textWidth+48)
	panel.Height = max(88, int32(len(t.Lines))*pitch+36)
	panel.Solid = true
	panel.Color = 0xff101014
	panel.Alpha = t.Alpha
	if panel.Alpha <= 0 {
		panel.Alpha = 184
	}
	panel.Alpha = clampI32(panel.Alpha, 0, 255)
	m.applyADVPanelAction(&panel)
	return panel, true
}

func (m *Machine) applyADVPanelAction(panel *Sprite) {
	lane := m.advActionLane(false)
	applySpriteLanes(panel, lane)
}
