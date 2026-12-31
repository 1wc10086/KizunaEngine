package vm

// General-purpose long operations.

// WaitEventKind is what a Wait waits for, besides its optional deadline.
type WaitEventKind uint8

const (
	WaitNone WaitEventKind = iota
	// WaitTimer waits until timer `counter` of `layer` exceeds `time`.
	WaitTimer
	// WaitBgm waits until the music has stopped.
	WaitBgm
	// WaitWav waits until a PCM channel is silent.
	WaitWav
	// WaitKoe waits until the voice has finished.
	WaitKoe
	// WaitPcmEvent waits until a PCMEVENT has finished.
	WaitPcmEvent
	// WaitSerialPdt waits until a serial animation has finished.
	WaitSerialPdt
	// WaitFlash waits until the screen flash has ended.
	WaitFlash
	// WaitHaikeiScroll waits until the background stopped scrolling.
	WaitHaikeiScroll
)

// WaitEvent describes a Wait's condition payload.
type WaitEvent struct {
	Kind    WaitEventKind
	Layer   int
	Counter int32
	Time    int32
	Channel int
	Number  int32
}

// Wait is `wait`, `waitC`, `time`, `timeC`, `GetClick`, `WaitClick`.
//
// When clicks break the wait, Store receives 1 for a left click, -1 for a
// right click and 0 when the wait ended by itself; with ClickLocation the
// cursor position is written to the two variables.
type Wait struct {
	Until         *uint64
	Event         WaitEvent
	BreakOnClick  bool
	ClickLocation *[2]IntTarget
	// Unskippable means skip mode does not cut it short (DONTJUMP_*).
	Unskippable bool
}

// ForMS waits at least ms milliseconds.
func ForMS(m *Machine, ms int32) *Wait {
	until := m.Sys.Now() + uint64(max(ms, 0))
	return &Wait{Until: &until}
}

// WaitForEvent waits for a host event.
func WaitForEvent(event WaitEvent) *Wait { return &Wait{Event: event} }

// Unskippable marks the wait as not cut short by skip mode.
func (w *Wait) UnskippableWait() *Wait {
	w.Unskippable = true
	return w
}

// Cancellable lets a click end the wait.
func (w *Wait) Cancellable() *Wait {
	w.BreakOnClick = true
	return w
}

// Recording also stores the click position.
func (w *Wait) Recording(x, y IntTarget) *Wait {
	w.BreakOnClick = true
	w.ClickLocation = &[2]IntTarget{x, y}
	return w
}

func (w *Wait) recordLocation(m *Machine) error {
	if w.ClickLocation == nil {
		return nil
	}
	if err := m.SetTarget(w.ClickLocation[0], m.Sys.Input.Mouse[0]); err != nil {
		return err
	}
	return m.SetTarget(w.ClickLocation[1], m.Sys.Input.Mouse[1])
}

// Name identifies the operation in diagnostics.
func (w *Wait) Name() string { return "wait" }

// Step advances the wait.
func (w *Wait) Step(m *Machine) (bool, error) {
	if w.BreakOnClick {
		if button, ok := m.Sys.Input.TakeClick(); ok {
			if err := w.recordLocation(m); err != nil {
				return false, err
			}
			m.Store = button
			return true, nil
		}
	}
	now := m.Sys.Now()
	done := !w.Unskippable && m.Sys.ShouldFastForward()
	if w.Until != nil && now >= *w.Until {
		done = true
	}
	switch w.Event.Kind {
	case WaitTimer:
		if m.Sys.Timers.Read(w.Event.Layer, w.Event.Counter, now) > w.Event.Time {
			done = true
		}
	case WaitBgm:
		done = done || m.Sys.Sound.BgmStatus(now) == 0
	case WaitWav:
		done = done || !m.Sys.Sound.WavPlaying(w.Event.Channel, now)
	case WaitKoe:
		done = done || !m.Sys.Sound.KoePlaying(now)
	case WaitPcmEvent:
		_, running := m.Sys.PCMEvents[w.Event.Number]
		done = done || !running
	case WaitSerialPdt:
		done = done || !m.Sys.Gfx.SerialPDT.Running(false, &w.Event.Number)
	case WaitFlash:
		flash := m.Sys.Gfx.Flash
		done = done || flash == nil || flash.Finished(now)
	case WaitHaikeiScroll:
		done = done || m.Sys.Gfx.HaikeiScroll == nil
	}
	if done && w.BreakOnClick {
		if err := w.recordLocation(m); err != nil {
			return false, err
		}
		m.Store = 0
	}
	return done, nil
}

func waitEvent(m *Machine, event WaitEvent, cancellable bool) {
	w := WaitForEvent(event)
	if cancellable {
		w.Cancellable()
	}
	m.PushLongOp(w)
}
