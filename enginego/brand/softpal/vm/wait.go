package vm

// waitSyncRelease models wait_sync_begin/release: the release call may be
// polled several frames in a row, so the remaining duration is kept between
// polls instead of restarting each time.
type waitSyncRelease struct {
	durationMS uint32
	startMS    uint32
}

// dispatchWaitExt implements the category 7 wait family and its aliases.
func (m *Machine) dispatchWaitExt(index uint16) Outcome {
	switch index {
	case 0: // wait(duration_ms, skip_cancel)
		args := m.popArgs(2)
		duration := int32(1)
		skipCancel := int32(0)
		if len(args) > 0 {
			duration = args[0]
		}
		if len(args) > 1 {
			skipCancel = args[1]
		}
		var request Wait
		if skipCancel != 0 {
			if duration < 0 {
				// No timeout: only a click completes the wait. The HIDE
				// callback uses wait(-1, 1) to park until the player clicks
				// the window back; clamping to 1ms would restore it instantly.
				request = Wait{Kind: WaitClick}
			} else {
				request = Wait{Kind: WaitClickOrTime, N: max32(duration, 1)}
			}
		} else if duration == -1 {
			request = Wait{Kind: WaitFrame, N: -1}
		} else {
			request = Wait{Kind: WaitTime, N: max32(duration, 1)}
		}
		return waitOutcome(1, request)

	case 1: // wait_click(duration_ms)
		args := m.popArgs(1)
		duration := int32(-1)
		if len(args) > 0 {
			duration = args[0]
		}
		if duration == -1 {
			// -1 is the native text-task completion branch. When ADV text is
			// on screen it becomes a click wait; the first click completes
			// the reveal, the next releases the wait.
			if m.Text.Visible && m.Text.LastTextValue != 0 {
				m.Text.ShowWaitMark = true
				m.Text.Dirty = true
				return waitOutcome(1, Wait{Kind: WaitClick})
			}
			return valueOutcome(1)
		}
		m.Text.ShowWaitMark = false
		return waitOutcome(1, Wait{Kind: WaitClickOrTime, N: max32(duration, 1)})

	case 2: // wait_sync_begin
		m.WaitSyncBeginMS = m.TimeMS
		m.WaitSyncRelease = nil
		return valueOutcome(1)

	case 3: // wait_sync_release(duration)
		if active := m.WaitSyncRelease; active != nil {
			elapsed := m.TimeMS - active.startMS
			if elapsed >= active.durationMS {
				m.WaitSyncRelease = nil
				return valueOutcome(1)
			}
			return waitOutcome(1, Wait{Kind: WaitTime, N: int32(active.durationMS - elapsed)})
		}
		args := m.popArgs(1)
		duration := uint32(1)
		if len(args) > 0 && args[0] > 1 {
			duration = uint32(args[0])
		}
		m.WaitSyncRelease = &waitSyncRelease{durationMS: duration, startMS: m.TimeMS}
		return waitOutcome(1, Wait{Kind: WaitTime, N: int32(duration)})

	case 4: // wait_sync_end
		m.WaitSyncBeginMS = 0
		m.WaitSyncRelease = nil
		return valueOutcome(1)

	case 5: // wait_sync_step
		m.WaitSyncRelease = nil
		return waitOutcome(1, Wait{Kind: WaitFrame, N: 1})

	case 6: // wait_clear
		m.WaitSyncBeginMS = 0
		m.WaitSyncRelease = nil
		m.WaitTimeStack = m.WaitTimeStack[:0]
		return valueOutcome(1)

	case 7: // wait_click_no_anim(duration_ms)
		args := m.popArgs(1)
		duration := int32(1)
		if len(args) > 0 {
			duration = args[0]
		}
		m.Text.ShowWaitMark = false
		if duration == -1 {
			if m.Text.Visible && m.Text.LastTextValue != 0 {
				return waitOutcome(1, Wait{Kind: WaitClick})
			}
			return valueOutcome(1)
		}
		return waitOutcome(1, Wait{Kind: WaitClickOrTime, N: max32(duration, 1)})

	case 8: // wait_sync_get_time
		return valueOutcome(int32(m.TimeMS - m.WaitSyncBeginMS))

	case 9: // wait_time_push
		m.WaitTimeStack = append(m.WaitTimeStack, m.TimeMS)
		return valueOutcome(1)

	case 10: // wait_time_pop
		if n := len(m.WaitTimeStack); n > 0 {
			start := m.WaitTimeStack[n-1]
			m.WaitTimeStack = m.WaitTimeStack[:n-1]
			return valueOutcome(int32(m.TimeMS - start))
		}
		return valueOutcome(0)
	}
	return skipOutcome()
}

func max32(v, min int32) int32 {
	if v < min {
		return min
	}
	return v
}
