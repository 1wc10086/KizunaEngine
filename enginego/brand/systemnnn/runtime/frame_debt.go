package runtime

// FrameDebt ports the PC's CShakin. Elapsed time accumulates as debt, and each
// frame repays a planned number of frames that grows by one per late frame up
// to the limit.
type FrameDebt struct {
	frame   int
	max     int
	window  int
	planned int
	debt    int64
}

// NewFrameDebt returns the source defaults (20 ms frame, 2 max, 10 window).
func NewFrameDebt() *FrameDebt {
	return &FrameDebt{frame: 20, max: 2, window: 10}
}

// Configure sets the frame interval, repayment cap and planning window.
func (f *FrameDebt) Configure(frameMs, maxFrames, window int) {
	f.SetFrame(frameMs)
	f.max = maxFrames
	if f.max < 1 {
		f.max = 1
	}
	f.window = window
	if f.window < 1 {
		f.window = 1
	}
}

// SetFrame sets the frame interval, clamped to at least 1 ms.
func (f *FrameDebt) SetFrame(frameMs int) {
	f.frame = frameMs
	if f.frame < 1 {
		f.frame = 1
	}
}

// Clear forgets accumulated debt and the plan.
func (f *FrameDebt) Clear() {
	f.debt = 0
	f.planned = 0
}

// MaxFrames returns the configured repayment cap.
func (f *FrameDebt) MaxFrames() int { return f.max }

// BeginFrame accumulates elapsed time and plans the next repayment. A
// scheduled Android update can only present the final step; NoSkipFrame repays
// at most one frame so an on-time tick never skips a frame.
func (f *FrameDebt) BeginFrame(elapsedMs uint32, noSkipFrame bool) {
	// The zero FrameDebt adopts the source member defaults on first use.
	if f.frame < 1 {
		f.frame = 20
	}
	if f.max < 1 {
		f.max = 2
	}
	if f.window < 1 {
		f.window = 10
	}
	f.debt += int64(elapsedMs)
	if f.debt < int64(f.frame) {
		f.planned = 0
		return
	}
	span := int64(f.window) * int64(f.frame)
	if int64(f.planned)*span < f.debt+span {
		f.planned++
	}
	if f.planned > 1 && int64(f.planned-1)*span > f.debt+span {
		f.planned--
	}
	limit := f.max
	if noSkipFrame {
		limit = 1
	}
	planned := int64(f.planned)
	if due := f.debt / int64(f.frame); due < planned {
		planned = due
	}
	if int64(limit) < planned {
		planned = int64(limit)
	}
	f.planned = int(planned)
}

// RepayFrames consumes up to wanted planned frames. Debt may go one frame
// negative, matching the source's carry.
func (f *FrameDebt) RepayFrames(wanted int) int {
	if wanted < 0 {
		wanted = 0
	}
	frames := f.planned
	if wanted < frames {
		frames = wanted
	}
	f.debt -= int64(frames) * int64(f.frame)
	if f.debt < -int64(f.frame) {
		f.debt = -int64(f.frame)
	}
	return frames
}

// Repay begins a frame and repays up to wanted frames.
func (f *FrameDebt) Repay(elapsedMs uint32, wanted int, noSkipFrame bool) int {
	f.BeginFrame(elapsedMs, noSkipFrame)
	return f.RepayFrames(wanted)
}

// Debt returns the current accumulated debt (diagnostics).
func (f *FrameDebt) Debt() int64 { return f.debt }

// Planned returns the current planned repayment (diagnostics).
func (f *FrameDebt) Planned() int { return f.planned }
