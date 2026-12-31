package vm

// Message backlog browsing, ported from crates/reallive/src/backlog.rs.
//
// The Rust backlog draws nothing itself: the full-screen message box is
// painted by the system's presentation layer. In this project the Flutter
// host draws text, so this file keeps the view index and exposes the page and
// rows the host needs to paint.

import (
	"kizuna/enginego/brand/reallive/vm/sysenv"
	"kizuna/enginego/brand/reallive/vm/text"
)

// BacklogOpen opens the backlog on the most recent committed page.
// It does nothing when the backlog is empty or the active window turned the
// backlog off (MSGBK_USE = 0).
func BacklogOpen(sys *Sys) {
	if len(sys.Text.Backlog) == 0 {
		return
	}
	// A missing window entry counts as allowed, like Rust's is_none_or.
	if config, ok := sys.Text.Window(int32(sys.Text.Active)); ok && !config.MsgbkUse {
		return
	}
	last := len(sys.Text.Backlog) - 1
	sys.Text.BacklogView = &last
}

// BacklogClose closes the backlog.
func BacklogClose(sys *Sys) {
	sys.Text.BacklogView = nil
}

// BacklogHandleInput handles input while the backlog is open: wheel up and
// Up/PageUp go to older pages; wheel down and Down/PageDown go to newer ones
// and close the backlog past the last page; Home/End jump to the ends;
// left/right clicks and Enter/Escape close it.
//
// TODO(integrator): pauseOp in modules_msg.go currently sends wheel-up and
// PageUp to the syscom menu. Wire it to call BacklogOpen / BacklogHandleInput
// when the real backlog should be browsable.
func BacklogHandleInput(sys *Sys) {
	if sys.Text.BacklogView == nil {
		return
	}
	page := *sys.Text.BacklogView
	last := len(sys.Text.Backlog) - 1
	if last < 0 {
		last = 0 // Rust's saturating_sub.
	}
	events := sys.Input.Events
	sys.Input.Events = nil
	// Unlike the Rust loop, which drops every event it took, unhandled events
	// are put back: the VM's pause ops share the same queue and expect to see
	// what the backlog did not use.
	var rest []sysenv.InputEvent
	keepRemaining := func(index int) {
		sys.Input.Events = append(rest, events[index+1:]...)
	}
	for index, event := range events {
		switch event.Kind {
		case sysenv.InputEventPress:
			switch event.Button {
			case sysenv.ButtonWheelUp:
				if page > 0 {
					page--
				}
			case sysenv.ButtonWheelDown:
				if page >= last {
					sys.Text.BacklogView = nil
					keepRemaining(index)
					return
				}
				page++
			case sysenv.ButtonLeft, sysenv.ButtonRight:
				sys.Text.BacklogView = nil
				keepRemaining(index)
				return
			default:
				rest = append(rest, event)
			}
		case sysenv.InputEventKeyDown:
			switch event.Key {
			case sysenv.KeyUp, sysenv.KeyPageUp:
				if page > 0 {
					page--
				}
			case sysenv.KeyDown, sysenv.KeyPageDown:
				if page >= last {
					sys.Text.BacklogView = nil
					keepRemaining(index)
					return
				}
				page++
			case sysenv.KeyHome:
				page = 0
			case sysenv.KeyEnd:
				page = last
			case sysenv.KeyEscape, sysenv.KeyEnter:
				sys.Text.BacklogView = nil
				keepRemaining(index)
				return
			default:
				rest = append(rest, event)
			}
		default:
			rest = append(rest, event)
		}
	}
	// Pages can be trimmed while the backlog is open; never point past the end.
	if page > last {
		page = last
	}
	sys.Text.BacklogView = &page
	sys.Input.Events = rest
}

// BacklogIsOpen reports whether the backlog is showing.
func BacklogIsOpen(sys *Sys) bool {
	return sys.Text.BacklogView != nil
}

// BacklogPageCount returns the number of committed backlog pages.
func BacklogPageCount(sys *Sys) int {
	return len(sys.Text.Backlog)
}

// BacklogViewIndex returns the index of the page being viewed, or -1 when the
// backlog is closed.
func BacklogViewIndex(sys *Sys) int {
	if sys.Text.BacklogView == nil {
		return -1
	}
	return *sys.Text.BacklogView
}

// BacklogViewedPage returns the page the backlog is showing and its index.
// The host draws its Name and Lines (Voices can drive replay buttons); ok is
// false when the backlog is closed or empty.
func BacklogViewedPage(sys *Sys) (page text.BacklogPage, index int, ok bool) {
	if sys.Text.BacklogView == nil || len(sys.Text.Backlog) == 0 {
		return text.BacklogPage{}, -1, false
	}
	index = *sys.Text.BacklogView
	if index < 0 {
		index = 0
	}
	if index >= len(sys.Text.Backlog) {
		index = len(sys.Text.Backlog) - 1
	}
	return sys.Text.Backlog[index], index, true
}

// BacklogRows flattens the viewed page into drawable lines, the speaker name
// first when the page has one. It returns nil when the backlog is closed.
func BacklogRows(sys *Sys) []string {
	page, _, ok := BacklogViewedPage(sys)
	if !ok {
		return nil
	}
	rows := make([]string, 0, len(page.Lines)+1)
	if page.Name != "" {
		rows = append(rows, page.Name)
	}
	rows = append(rows, page.Lines...)
	return rows
}
