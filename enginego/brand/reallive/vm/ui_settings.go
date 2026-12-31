package vm

import (
	"fmt"

	"kizuna/enginego/brand/reallive/vm/sysenv"
)

// uiSettingsDialog handles the two settings offered by the reference
// system menu. Store edits in the same Settings fields the script commands
// use so Get* commands and the global save see the result immediately.
type uiSettingsDialog struct {
	command int32
	overlay sysenv.Overlay
	actions []func()
	values  []func()
}

func newUISettingsDialog(m *Machine, command int32) *uiSettingsDialog {
	dialog := &uiSettingsDialog{command: command}
	settings := &m.Sys.Settings
	dialog.overlay.Title, _ = m.Gameexe.Str(fmt.Sprintf("SYSCOM.%03d", command))
	if dialog.overlay.Title == "" {
		dialog.overlay.Title = sysenv.DefaultLabel(command)
	}
	if command == sysenv.SyscomMessageSpeed {
		dialog.addLevel("−", &settings.MessageSpeed, -15)
		dialog.addLevel("+", &settings.MessageSpeed, 15)
		dialog.addToggle("瞬時表示", &settings.MessageNoWait)
	} else {
		for channel, label := range [...]string{"BGM", "KOE", "PCM", "SE"} {
			if m.Gameexe.IntOr("SYSCOM.004."+label, 1) == 0 {
				continue
			}
			// Keep each channel's control on one row of the volume list.
			// The row opens its own controls and leaves the list in place.
			dialog.addRow(label, func() {
				child := &uiSettingsDialog{command: command}
				child.overlay.Title = label
				child.addLevel("−", &settings.Volume[channel], -15)
				child.addLevel("+", &settings.Volume[channel], 15)
				child.addToggle(label, &settings.Enabled[channel])
				child.addRow("OK", nil)
				m.PushLongOp(child)
			})
		}
	}
	dialog.addRow("OK", nil)
	return dialog
}

func (o *uiSettingsDialog) addRow(label string, action func()) int {
	row := len(o.actions)
	o.actions = append(o.actions, action)
	o.overlay.Rows = append(o.overlay.Rows, sysenv.Row{Text: label, Enabled: true})
	return row
}

func (o *uiSettingsDialog) addLevel(label string, value *int32, delta int32) {
	o.addValue(label, func() string { return fmt.Sprintf("%d / 255", *value) }, func() {
		*value = clamp(*value+delta, 0, 255)
	})
}

func (o *uiSettingsDialog) addToggle(label string, enabled *bool) {
	o.addValue(label, func() string {
		if *enabled {
			return "ON"
		}
		return "OFF"
	}, func() { *enabled = !*enabled })
}

func (o *uiSettingsDialog) addValue(label string, value func() string, change func()) {
	// Both +/- rows display the live value. Keep their text builders for
	// refresh after either row edits the same setting.
	row := o.addRow(label, change)
	o.overlay.Rows[row].Text = label + "  " + value()
	o.values = append(o.values, func() { o.overlay.Rows[row].Text = label + "  " + value() })
}

func (o *uiSettingsDialog) Step(m *Machine) (bool, error) {
	if m.Sys.UI.Overlay == &o.overlay {
		UIDialogSyncHitRects(m, &o.overlay)
	}
	row, decided := UIDialogNavigate(m, &o.overlay)
	m.Sys.Gfx.RefreshRequested = true
	if decided {
		if row < 0 || o.actions[row] == nil {
			m.Sys.UI.Overlay = nil
			return true, nil
		}
		previousDepth := len(m.LongOps)
		o.actions[row]()
		if len(m.LongOps) > previousDepth {
			o.overlay.HitRects = nil
			m.Sys.UI.Overlay = nil
			return false, nil
		}
		if o.command == sysenv.SyscomVolumeSettings {
			m.Sys.VolumesChanged = true
		}
		for _, refresh := range o.values {
			refresh()
		}
	}
	m.Sys.UI.Overlay = &o.overlay
	return false, nil
}

func (*uiSettingsDialog) Name() string { return "settings dialog" }
