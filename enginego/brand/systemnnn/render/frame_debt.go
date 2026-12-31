package render

// FrameDebt mirrors nnn::FrameDebt (the PC's CShakin). Elapsed time
// accumulates as debt, and each frame repays a planned number of frames that
// grows by one per late frame up to the limit. Hosts feed it the elapsed
// milliseconds and pass the repaid count to Layers.Advance, which is why the
// port lives beside the composition state.
type FrameDebt struct {
	frame   int
	max     int
	window  int
	planned int
	debt    int64
}

// Configure sets the frame length, the maximum catch-up frames and the debt
// window.
func (d *FrameDebt) Configure(frameMS, maxFrames, window int) {
	d.SetFrame(frameMS)
	d.max = maxInt(1, maxFrames)
	d.window = maxInt(1, window)
}

// SetFrame updates the nominal frame length in milliseconds.
func (d *FrameDebt) SetFrame(frameMS int) { d.frame = maxInt(1, frameMS) }

// Clear drops the accumulated debt and plan.
func (d *FrameDebt) Clear() { d.debt = 0; d.planned = 0 }

// MaxFrames is the configured catch-up limit.
func (d *FrameDebt) MaxFrames() int { return d.max }

// BeginFrame adds elapsed time and recomputes the planned repayment. A
// scheduled Android update can only present the final step, so noSkipFrame
// caps the plan at one frame.
func (d *FrameDebt) BeginFrame(elapsedMS uint32, noSkipFrame bool) {
	d.debt += int64(elapsedMS)
	if d.debt < int64(d.frame) {
		d.planned = 0
		return
	}
	span := int64(d.window) * int64(d.frame)
	if int64(d.planned)*span < d.debt+span {
		d.planned++
	}
	if d.planned > 1 && int64(d.planned-1)*span > d.debt+span {
		d.planned--
	}
	limit := d.max
	if noSkipFrame {
		limit = 1
	}
	d.planned = int(min64(int64(d.planned), min64(int64(limit), d.debt/int64(d.frame))))
}

// RepayFrames consumes up to wanted frames from the plan and returns how many
// were actually repaid.
func (d *FrameDebt) RepayFrames(wanted int) int {
	frames := minInt(d.planned, maxInt(0, wanted))
	d.debt = max64(d.debt-int64(frames)*int64(d.frame), -int64(d.frame))
	return frames
}

// Repay is BeginFrame followed by RepayFrames.
func (d *FrameDebt) Repay(elapsedMS uint32, wanted int, noSkipFrame bool) int {
	d.BeginFrame(elapsedMS, noSkipFrame)
	return d.RepayFrames(wanted)
}
