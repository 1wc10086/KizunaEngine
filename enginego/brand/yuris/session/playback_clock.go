package session

import "time"

// playbackClock keeps script time tied to elapsed (monotonic) time, not to the
// number of host RPCs. Multiple input frames can therefore share a timestamp.
type playbackClock struct {
	origin time.Time
	last   time.Time
}

func (c *playbackClock) reset(now time.Time) { c.origin, c.last = now, now }

func (c *playbackClock) sample(now time.Time) uint32 {
	c.last = now
	return c.elapsedAt(now)
}

func (c *playbackClock) elapsedAt(now time.Time) uint32 {
	if c.origin.IsZero() || now.Before(c.origin) {
		return 0
	}
	// YU-RIS uses a 32-bit millisecond clock, including wraparound.
	return uint32(now.Sub(c.origin) / time.Millisecond)
}

func (c *playbackClock) now() uint32 { return c.elapsedAt(time.Now()) }

// resumeBehind removes time while the display was suspended, as the reference
// host's reset_realtime_clock does. Never rewind past the last submitted tick:
// the host's lifecycle callback and the last in-flight RPC can overlap.
func (c *playbackClock) resumeBehind(now time.Time, pause time.Duration) {
	if c.origin.IsZero() || c.last.IsZero() || pause <= 0 {
		return
	}
	if removed := min(pause, now.Sub(c.last)); removed > 0 {
		c.origin = c.origin.Add(removed)
	}
}

// idleFramePacer caps ordinary host ticks without synthesizing catch-up frames.
// Read FPS from the VM each time so a script's FPS command takes precedence.
// Explicit input never waits here and updates the same baseline in pump.
type idleFramePacer struct {
	last time.Time
	next time.Time
	fps  uint32
}

func (p *idleFramePacer) ready(now time.Time, fps uint32) bool {
	if fps == 0 || p.last.IsZero() {
		return true
	}
	if fps != p.fps {
		return !now.Before(p.last.Add(time.Second / time.Duration(fps)))
	}
	return !now.Before(p.next)
}

func (p *idleFramePacer) mark(now time.Time, fps uint32) {
	if fps == 0 {
		p.next = time.Time{}
	} else {
		interval := time.Second / time.Duration(fps)
		delay := now.Sub(p.next)
		if p.fps == fps && !p.next.IsZero() && delay >= 0 && delay < interval {
			// Preserve phase when the host tick was only slightly late. Using
			// now+interval every time turns a 60 Hz cap into ~30 Hz on a 16 ms pump.
			p.next = p.next.Add(interval)
		} else {
			p.next = now.Add(interval)
		}
	}
	p.last, p.fps = now, fps
}
