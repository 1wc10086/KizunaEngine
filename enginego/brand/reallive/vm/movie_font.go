package vm

// Movie timing and font metrics.
//
// These port crates/reallive/src/movie.rs and font.rs, trimmed to what the VM
// owns in this project: the Flutter host decodes pictures and rasterises
// glyphs, so the engine keeps only the clock, the frame schedule and the
// numbers text layout needs.

import "kizuna/enginego/brand/reallive/format"

// MovieAudioWaitMS is the longest the movie waits for its audio track before
// starting silently. MPEG audio decodes far faster than real time, so waiting
// a moment normally lets picture and sound start together; the timeout keeps
// a missing or broken track from stalling playback.
const MovieAudioWaitMS uint64 = 3000

// MovieFrame is one picture handed over by the host's decoder.
type MovieFrame struct {
	// PTSMS is the presentation timestamp in milliseconds, from the movie's
	// own timebase.
	PTSMS int64
	// Image is the decoded picture. The VM never touches the pixels; it only
	// passes them on to the session.
	Image format.Image
}

// MovieState is the timing/state machine of one running movie.
//
// The host owns decoding and playback (Sys.Movie is the request it acts on),
// so this is the pure schedule from movie.rs: it starts the clock when the
// audio track is ready, releases frames whose PTS has come due and reports
// when the stream has ended. The session reads Current after every Update.
type MovieState struct {
	Path   string
	Dest   *format.Rect
	Looped bool

	// Created is when the state was opened; the audio wait runs from it.
	Created uint64
	// StartedAt is the movie clock's origin, nil until playback starts.
	StartedAt *uint64
	// Current is the latest frame whose PTS is due: what the session draws.
	Current *MovieFrame
	// Audio is the host-reported audio track, for the sound system to play.
	Audio *format.Pcm

	frames   []MovieFrame
	pending  *MovieFrame
	firstPTS *int64
	// videoDone means the stream ended and nothing is pending any more.
	videoDone bool
	// videoFinished is set by FinishVideo: no more frames will arrive.
	videoFinished bool
	// audioPending keeps Update waiting for the audio report or the timeout.
	audioPending bool
	stopped      bool
}

// NewMovieState opens a movie at now (milliseconds). A nil dest means the
// whole screen, as in the Rust engine.
func NewMovieState(path string, dest *format.Rect, looped bool, now uint64) *MovieState {
	return &MovieState{
		Path:         path,
		Dest:         dest,
		Looped:       looped,
		Created:      now,
		audioPending: true,
	}
}

// Started reports whether the movie clock is running.
func (m *MovieState) Started() bool { return m.StartedAt != nil }

// Stopped reports whether Stop was called.
func (m *MovieState) Stopped() bool { return m.stopped }

// PushFrame queues one decoded picture. The queue is unbounded here because
// the host's decoder already bounds how far ahead it produces frames; the
// Rust engine used a small bounded channel for the same reason.
func (m *MovieState) PushFrame(frame MovieFrame) {
	if m.stopped {
		return
	}
	m.frames = append(m.frames, frame)
}

// FinishVideo tells the state machine that the last frame has been queued.
func (m *MovieState) FinishVideo() { m.videoFinished = true }

// SetAudio reports the movie's audio track (nil when it has none) and
// releases Update's wait for sound.
func (m *MovieState) SetAudio(pcm *format.Pcm) {
	m.Audio = pcm
	m.audioPending = false
}

// Update advances the state to now and reports whether the movie is still
// active. It mirrors Movie::update in the Rust engine.
func (m *MovieState) Update(now uint64) bool {
	if m.stopped {
		return false
	}
	if m.StartedAt == nil {
		// Hold the first frame until the audio is known, so the sound
		// system can start it on the same clock tick as the picture.
		if m.audioPending && now < m.Created+MovieAudioWaitMS {
			return true
		}
		m.audioPending = false
		started := now
		m.StartedAt = &started
	}
	elapsed := int64(now - *m.StartedAt)
	for {
		if m.pending == nil {
			if len(m.frames) > 0 {
				frame := m.frames[0]
				m.frames = m.frames[1:]
				m.pending = &frame
			} else if m.videoFinished {
				m.videoDone = true
				break
			} else {
				break
			}
		}
		frame := m.pending
		// The first PTS is the origin: MPEG timestamps may start at any
		// value, so only differences from the first frame are meaningful.
		if m.firstPTS == nil {
			first := frame.PTSMS
			m.firstPTS = &first
		}
		if frame.PTSMS-*m.firstPTS > elapsed {
			// Not due yet. Keep it pending so it is drawn once it is,
			// even if Update runs several times per frame.
			break
		}
		m.Current = frame
		m.pending = nil
	}
	return !(m.videoDone && m.pending == nil)
}

// Stop ends the movie. Go has no Drop, so the session calls this when the
// movie is cancelled; Update then reports the movie as finished.
func (m *MovieState) Stop() {
	m.stopped = true
	m.frames = nil
	m.pending = nil
	m.videoDone = true
}

// FontMetrics holds the numbers text layout needs from a face: where the
// baseline sits in a cell and how wide each glyph is. Rasterisation belongs to
// the host (font.rs's ab_glyph work is not ported), so the values are in em
// units and scale to any pixel size the text runs use.
type FontMetrics struct {
	// AscentEm and DescentEm are the face's ascent above and descent below
	// the baseline, in em units.
	AscentEm  float32
	DescentEm float32
	// LineGapEm is extra space between lines.
	LineGapEm float32
	// Advances maps a rune to its horizontal advance in em units. Runes
	// missing here use MissingAdvanceEm; the host resolves fallback faces
	// when it fills the map.
	Advances map[rune]float32
	// MissingAdvanceEm is the advance for unmapped runes. RealLive text is
	// mostly full-width CJK, so one em is the safest default.
	MissingAdvanceEm float32
}

// NewFontMetrics builds metrics from a face's ascent and descent in em units.
func NewFontMetrics(ascent, descent float32) *FontMetrics {
	return &FontMetrics{
		AscentEm:         ascent,
		DescentEm:        descent,
		Advances:         make(map[rune]float32),
		MissingAdvanceEm: 1,
	}
}

// Ascent is the distance from the top of a pixels-high cell to the baseline.
// Ascent and descent are fitted into the cell (FontSet::ascent), so a face
// with unusually large metrics still lines up with RealLive's fixed grid.
func (m *FontMetrics) Ascent(pixels uint32) float32 {
	cell := float32(max(pixels, 1))
	if m == nil {
		return cell * 0.88
	}
	total := m.AscentEm + m.DescentEm
	if total <= 0 {
		// No face: keep the Rust default, which assumes a typical CJK face.
		return cell * 0.88
	}
	if total < 1 {
		total = 1
	}
	return cell * m.AscentEm / total
}

// Descent is the part of the cell below the baseline. It is the remainder of
// Ascent so the two always add up to the cell height.
func (m *FontMetrics) Descent(pixels uint32) float32 {
	return float32(max(pixels, 1)) - m.Ascent(pixels)
}

// SetAdvance records a rune's horizontal advance in em units.
func (m *FontMetrics) SetAdvance(r rune, em float32) {
	if m.Advances == nil {
		m.Advances = make(map[rune]float32)
	}
	m.Advances[r] = em
}

// AdvanceEm is a rune's advance in em units, with the fallback for runes the
// host did not report.
func (m *FontMetrics) AdvanceEm(r rune) float32 {
	if m != nil {
		if em, ok := m.Advances[r]; ok {
			return em
		}
		if m.MissingAdvanceEm > 0 {
			return m.MissingAdvanceEm
		}
	}
	return 1
}

// GlyphAdvance is a rune's horizontal advance in pixels for a text run at
// pixels (the full-width cell size).
func (m *FontMetrics) GlyphAdvance(r rune, pixels uint32) float32 {
	return m.AdvanceEm(r) * float32(max(pixels, 1))
}

// TextAdvance is the summed advance of a whole run in pixels. Zero-advance
// runes (combining marks) simply contribute nothing.
func (m *FontMetrics) TextAdvance(text string, pixels uint32) float32 {
	scale := float32(max(pixels, 1))
	var total float32
	for _, r := range text {
		total += m.AdvanceEm(r) * scale
	}
	return total
}

// LineHeight is the distance between two baselines at pixels: the cell plus
// the face's line gap.
func (m *FontMetrics) LineHeight(pixels uint32) float32 {
	cell := float32(max(pixels, 1))
	if m == nil {
		return cell
	}
	return cell + m.LineGapEm*cell
}
