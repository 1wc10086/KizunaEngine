package runtime

// MediaSnapshot carries the VM's completion latches and handle status. The
// session restores decoder requests independently of these script-visible bits.
type MediaSnapshot struct {
	Audio       map[int]AudioHandleSnapshot
	Movies      map[int]MovieHandleSnapshot
	ActiveMovie int
	BGM         []byte
}

type AudioHandleSnapshot struct {
	Name      []byte
	Role      AudioRole
	Playing   bool
	Completed bool
	Loop      bool
}

type MovieHandleSnapshot struct {
	Name  []byte
	State MovieState
}

func (m *Machine) SnapshotMedia() MediaSnapshot {
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	state := MediaSnapshot{
		Audio: make(map[int]AudioHandleSnapshot, len(m.audioRoles)),
		Movies: make(map[int]MovieHandleSnapshot, len(m.movieStates)),
		ActiveMovie: m.activeMovie,
		BGM: []byte(m.bgm),
	}
	for handle, role := range m.audioRoles {
		state.Audio[handle] = AudioHandleSnapshot{
			Name: []byte(m.audioNames[handle]), Role: role, Loop: m.audioLoop[handle],
			Playing: m.audioPlaying[handle], Completed: m.audioCompleted[handle],
		}
	}
	for handle, status := range m.movieStates {
		state.Movies[handle] = MovieHandleSnapshot{Name: []byte(m.movieNames[handle]), State: status}
	}
	return state
}

// RestoreMedia replaces the media state without triggering a VM instruction
// or sending events for handles belonging to the timeline being left behind.
func (m *Machine) RestoreMedia(state *MediaSnapshot) {
	m.mediaMu.Lock()
	defer m.mediaMu.Unlock()
	clear(m.audioCompleted)
	clear(m.audioPlaying)
	clear(m.audioRoles)
	clear(m.audioNames)
	clear(m.audioLoop)
	clear(m.movieStates)
	clear(m.movieNames)
	m.activeMovie = -1
	m.bgm = ""
	if state == nil {
		if m.waitKind == WaitMovie {
			m.waitKind = WaitNone
		}
		return
	}
	for handle, audio := range state.Audio {
		m.audioRoles[handle], m.audioNames[handle] = audio.Role, string(audio.Name)
		m.audioPlaying[handle], m.audioLoop[handle] = audio.Playing, audio.Loop
		if audio.Completed {
			m.audioCompleted[handle] = true
		}
	}
	for handle, movie := range state.Movies {
		m.movieStates[handle], m.movieNames[handle] = movie.State, string(movie.Name)
	}
	if status := m.movieStates[state.ActiveMovie]; state.ActiveMovie >= 0 &&
		(status == MovieRunning || status == MoviePaused) {
		m.activeMovie = state.ActiveMovie
	}
	m.bgm = string(state.BGM)
}
