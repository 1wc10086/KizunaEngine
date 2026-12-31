package vm

import "strings"

type historyIcons struct {
	VoiceName string
	VoiceEnabled bool
	FaceEnabled, FaceCapture bool
	FacePosition [2]int32
	FaceGroup, FaceClick int32
	SecondaryEnabled bool
	SecondaryName string
	SecondaryPosition [2]int32
	SecondaryGroup, SecondaryClick, SecondaryHover, SecondaryUpdate int32
}

func (m *Machine) historyNavigationExt(index uint16, a *Assets) Outcome {
	h := &m.History
	if index == 37 {
		m.captureHistoryCheckpoint(a)
		return continueOutcome()
	}
	args := m.popArgs(1)
	if len(args) == 0 {
		return blockOutcome()
	}
	id := args[0]
	if index == 39 {
		return valueOutcome(boolToI32(id > 0 && a.HistoryCheckpointExists != nil && a.HistoryCheckpointExists(id)))
	}
	if id <= 0 || m.inThread || a.ReadHistoryCheckpoint == nil {
		return valueOutcome(0)
	}
	data, err := a.ReadHistoryCheckpoint(id)
	if err != nil {
		return valueOutcome(0)
	}
	target, replaying := h.replayTarget, h.replaying
	if err := m.Restore(data); err != nil {
		return valueOutcome(0)
	}
	h.replayTarget, h.replaying = target, replaying
	h.active = false
	m.HistoryRestored = true
	m.ShortcutGateSet, m.ShortcutGateMS = true, m.TimeMS
	return yieldOutcome(-1)
}

func (m *Machine) captureHistoryCheckpoint(a *Assets) {
	h := &m.History
	if m.inThread || !h.icons.SecondaryEnabled || a.NextHistoryCheckpoint == nil || a.WriteHistoryCheckpoint == nil {
		return
	}
	previous := h.checkpoint
	id := a.NextHistoryCheckpoint()
	if id <= 0 {
		return
	}
	h.checkpoint = id
	data, err := m.Snapshot()
	if err != nil || a.WriteHistoryCheckpoint(id, data) != nil {
		h.checkpoint = previous
	}
}

func (m *Machine) setHistoryReplayTarget() Outcome {
	args := m.popArgs(1)
	if len(args) == 0 {
		return blockOutcome()
	}
	m.History.replayTarget, m.History.replaying = uint32(args[0]), true
	return continueOutcome()
}

func (m *Machine) HistoryReplaying() bool { return m.History.replaying }

// Complete just before the target instruction. The target text then runs
// normally, with no replay skip, and parks at its ordinary ADV wait.
func (m *Machine) finishHistoryReplay(a *Assets) bool {
	h := &m.History
	if !h.replaying || m.PC-h.replayTarget >= 12 {
		return false
	}
	h.replaying = false
	m.Save.Armed = true
	m.SkipEnabled, m.System.SceneSkip = false, false
	m.RefreshSkipState()
	m.ShortcutGateSet, m.ShortcutGateMS = true, m.TimeMS
	if a.SaveCheckpoint != nil {
		a.SaveCheckpoint(m, false)
	}
	point := h.icons.SecondaryUpdate
	if point > 0 && len(m.CallStack) < defaultStackLimit {
		if pc, ok, err := a.Points.ResolveTargetPC(uint32(point)); err == nil && ok {
			m.CallStack = append(m.CallStack, m.PC)
			m.PC = pc
		}
	}
	return true
}

func (m *Machine) historyIconExt(index uint16, a *Assets) Outcome {
	count := 0
	switch index {
	case 13, 15, 24:
		count = 3
	case 14, 17, 18, 21:
		count = 1
	case 22:
		count = 5
	}
	args := m.popArgs(count)
	if len(args) != count {
		return blockOutcome()
	}
	h := &m.History
	c := &h.icons
	switch index {
	case 13:
		c.FaceEnabled = args[0] != 0
		c.FaceCapture = c.FaceEnabled
		c.FacePosition = [2]int32{args[1], args[2]}
	case 14:
		c.FaceCapture = c.FaceEnabled && args[0] != 0
	case 15:
		c.FaceGroup, c.FaceClick = args[0], 0
		if c.FaceEnabled {
			c.FaceClick = args[2]
		}
	case 17:
		c.FaceClick = args[0]
	case 21:
		ordinal := args[0]
		if ordinal >= 0 && int(ordinal) < len(h.records) {
			id := h.records[len(h.records)-1-int(ordinal)].Checkpoint
			if id > 0 {
				return valueOutcome(id)
			}
		}
		return valueOutcome(-1)
	case 22:
		c.SecondaryGroup, c.SecondaryClick, c.SecondaryUpdate = 0, 0, 0
		if c.SecondaryEnabled {
			c.SecondaryGroup = args[0]
			c.SecondaryName, _ = m.resolveResourceString(args[1], a)
			c.SecondaryClick, c.SecondaryHover, c.SecondaryUpdate = args[2], args[3], args[4]
		}
	case 23:
		if c.SecondaryEnabled {
			c.SecondaryGroup, c.SecondaryClick, c.SecondaryHover = 0, 0, 0
		}
	case 24:
		c.SecondaryEnabled = args[0] != 0
		c.SecondaryPosition = [2]int32{args[1], args[2]}
	}
	return continueOutcome()
}

// SyncHistoryIcons uses the same wrapped rows as the backlog text so icon
// positions and button ordinals stay aligned while the window scrolls.
func (m *Machine) SyncHistoryIcons(a *Assets) {
	h := &m.History
	h.iconSprites = h.iconSprites[:0]
	visible := make(map[int64]bool)
	c := h.icons
	if h.active && a.ImageLayout != nil {
		ordinal := int32(0)
		m.historyRows(func(i int, row historyRow, top int32) bool {
			rec := h.records[i]
			voice := m.historyVoice(rec, a)
			hasVoice := voice != "" && voice != "#" && row.name != ""
			priority := ordinal - (m.Sprites.priorityCursor + 4866)
			left := h.rect[0]
			if c.VoiceEnabled && hasVoice {
				if layout, ok := a.ImageLayout(c.VoiceName); ok {
					h.iconSprites = append(h.iconSprites, Sprite{
						Asset: c.VoiceName, X: left+h.layout[4], Y: top+h.layout[5],
						Width: layout.Width, Height: layout.Height, Visible: true,
						Priority: -(m.Sprites.priorityCursor + 4871), ScaleX: 100, ScaleY: 100, Alpha: 255,
					})
				}
			}
			if c.FaceEnabled && rec.FaceIcon && c.VoiceEnabled && hasVoice && len(voice) >= 2 && strings.EqualFold(voice[:2], "VO") {
				name := "IC99"
				if len(voice) >= 4 && voice[2] >= '0' && voice[2] <= '9' {
					name = "IC"+voice[2:4]
				}
				y := top + m.historyLayout().nameBlock + c.FacePosition[1]
				if m.historyIconButton(a, c.FaceGroup, ordinal, c.FaceClick, 0, name, left+c.FacePosition[0], y, priority) {
					visible[buttonKey(c.FaceGroup, ordinal)] = true
				}
			}
			if c.SecondaryEnabled && rec.Checkpoint > 0 && c.SecondaryName != "" {
				if m.historyIconButton(a, c.SecondaryGroup, ordinal, c.SecondaryClick, c.SecondaryHover, c.SecondaryName,
					left+c.SecondaryPosition[0], top+c.SecondaryPosition[1], priority) {
					visible[buttonKey(c.SecondaryGroup, ordinal)] = true
				}
			}
			ordinal++
			return true
		})
	}
	for _, btn := range m.Buttons.All() {
		if btn.HistoryIcon && !visible[buttonKey(btn.Group, btn.Index)] {
			m.Buttons.Remove(btn.Group, btn.Index)
		}
	}
}

func (m *Machine) HistoryIconSprites() []Sprite { return m.History.iconSprites }

func (m *Machine) historyIconButton(a *Assets, group, index, click, hover int32, name string, x, y, depth int32) bool {
	if group < 0 || group >= 16 || m.lookupButtonGroup(group) == nil {
		return false
	}
	graphic, hasGraphic := a.GraphicIndex.Lookup(name)
	if hasGraphic && graphic.Image != "" {
		name = graphic.Image
	}
	btn := m.Buttons.Get(group, index)
	if btn == nil || !btn.HistoryIcon || btn.Asset != name {
		m.createButtonFromName([]int32{group, index, 0, click, hover, 0, 1}, name, a)
		btn = m.Buttons.Get(group, index)
		if btn == nil {
			return false
		}
		btn.HistoryIcon = true
		if hasGraphic && graphic.Animation != "" {
			if motion, ok := m.openAnimation(graphic.Animation, a); ok {
				m.bindButtonMotion(btn, motion)
			}
		}
	}
	btn.X, btn.Y, btn.Priority = x, y, depth
	btn.GosubPoint, btn.HoverEnter = click, hover
	if hasGraphic {
		btn.X, btn.Y = satAdd32(x, graphic.X), satAdd32(y, graphic.Y)
		btn.Priority = satSub32(depth, satMul32(graphic.Priority, 134))
		if graphic.Scale > 0 {
			btn.VisualScale = graphic.Scale
		}
		btn.Tint, btn.TintSet = graphic.Color, graphic.HasColor
	}
	return true
}

// Queue hover edges along with click callbacks. Changes while hiding a
// button group drop its own leave callback with the removed entry.
func (m *Machine) UpdateButtonHover(x, y int32) {
	if m.ButtonInputSuppressed() {
		return
	}
	btn := m.HitButton(x, y)
	old := m.Buttons.hovered
	if btn == old {
		return
	}
	m.Buttons.hovered = btn
	if old != nil && old.HoverLeave > 0 && m.Buttons.Get(old.Group, old.Index) == old {
		m.PendingGosubPoints = append(m.PendingGosubPoints, uint32(old.HoverLeave))
	}
	if btn != nil && btn.HoverEnter > 0 {
		m.PendingGosubPoints = append(m.PendingGosubPoints, uint32(btn.HoverEnter))
	}
}
