package vm

// MovieSystem holds the script-visible movie transport state.
//
// The Go engine never decodes video: movie_play resolves the script name and
// publishes a request; the Flutter host plays the file (its own decoder) and
// calls FinishMovie when playback ends or is skipped. That keeps the VM free
// of codec code while preserving the script contract (the script may query
// state or adjust volume while the movie runs).
type MovieSystem struct {
	// Name is the selected archive entry, including its native suffix.
	Name string
	// Path is the host-visible path once the session probed a suffix.
	Path string
	// Serial increments on every play request so the host can tell a restart
	// from a poll of the same request.
	Serial int32
	// Requested is set by movie_play and cleared when the host takes it.
	Requested bool
	// Playing is true from the request until FinishMovie.
	Playing bool
	// Flags are the script's playback flags (cancel mask source).
	Flags int32
	// VolumeType/VolumeRaw/Muted mirror the movie volume controls.
	VolumeType int32
	VolumeRaw  int32
	VolumeSet bool
	Position uint32
	Muted      bool
}

// FinishMovie is called by the host when playback ends.
func (m *Machine) FinishMovie() {
	m.Movie.Playing = false
	m.Movie.Position = 0
	m.Movie.Requested = false
	m.Movie.Path = ""
}

// RequestMovie queues a movie for the host, returning false when the script
// asked for something empty.
func (m *Machine) RequestMovie(name string, flags int32) bool {
	if name == "" {
		return false
	}
	m.Movie.Name = name
	m.Movie.Path = ""
	m.Movie.Flags = flags
	m.Movie.Serial++
	m.Movie.Requested = true
	m.Movie.Playing = true
	return true
}

// movieExt ports category 11 volume/state controls. Playback itself is a named
// handler (movie_play), dispatched from extcallByName.
func (m *Machine) movieExt(index uint16, a *Assets) (Outcome, bool) {
	if index >= 1 && index <= 7 {
		return m.spriteMovieExt(index, a)
	}
	switch index {
	case 8: // volume type
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		m.Movie.VolumeType = args[0] & 3
		return continueOutcome(), true
	case 9: // volume
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		m.Movie.VolumeRaw = args[0] * 100
		m.Movie.VolumeSet = true
		return continueOutcome(), true
	case 10: // get volume
		return valueOutcome(m.Movie.VolumeRaw * 100 / 10000), true
	case 11: // mute
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		m.Movie.Muted = args[0] != 0
		return continueOutcome(), true
	case 12: // movie state of a sprite slot
		args := m.popArgs(1)
		if len(args) < 1 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if args[0] < 0 || args[0] >= 128 || sp == nil {
			return valueOutcome(-1), true
		}
		if sp.Movie != nil {
			return valueOutcome(sp.Movie.State), true
		}
		return valueOutcome(0), true
	case 13: // movie volume of a slot
		args := m.popArgs(2)
		if len(args) < 2 {
			return blockOutcome(), true
		}
		sp := m.spriteAt(args[0])
		if args[0] < 0 || args[0] >= 128 || sp == nil {
			return valueOutcome(-1), true
		}
		if sp.Movie == nil {
			return valueOutcome(0), true
		}
		sp.Movie.Volume = clampI32(args[1], 0, 100)
		return valueOutcome(1), true
	}
	return Outcome{}, false
}

// PAL tries these containers in order for its standalone movie command.
func movieResource(name string, exists func(string) bool) string {
	if name == "" {
		return ""
	}
	for _, ext := range []string{".wmv", ".mpg", ".avi"} {
		candidate := name + ext
		if exists(candidate) {
			return candidate
		}
	}
	return ""
}
