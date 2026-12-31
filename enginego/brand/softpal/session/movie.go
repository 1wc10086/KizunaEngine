package session

import (
	"io"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

// prepareMovieLocked publishes a request only after its file is available.
// A missing asset or unwritable cache cannot leave the VM parked forever.
func (s *Session) prepareMovieLocked() {
	movie := &s.machine.Movie
	if !movie.Playing || movie.Path != "" {
		return
	}
	path, err := s.materializeMovieLocked(movie.Name)
	if err != nil {
		s.machine.FinishMovie()
		return
	}
	movie.Path = path
	movie.Requested = false
}

func (s *Session) materializeMovieLocked(name string) (string, error) {
	src, err := s.rm.OpenStream(name)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dir := s.cacheDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, "softpal-movie-*"+filepath.Ext(name))
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(file, src)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(file.Name())
		if copyErr != nil {
			return "", copyErr
		}
		return "", closeErr
	}
	return file.Name(), nil
}

// CurrentMovie returns the prepared file for the Flutter playback layer.
func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return ""
	}
	return s.machine.Movie.Path
}

func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return 0
	}
	return int(s.machine.Movie.Serial)
}

func (s *Session) clearMovieLocked() {
	if s.machine == nil {
		return
	}
	if path := s.machine.Movie.Path; path != "" {
		_ = os.Remove(path)
	}
	s.machine.FinishMovie()
}

// FinishMovie is called by the host when playback ends or is skipped.
func (s *Session) FinishMovie() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearMovieLocked()
	return s.pumpLocked(0)
}

func (s *Session) PlaybackMovie() core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.machine
	if m == nil || !m.Movie.Playing {
		return core.PlaybackMovie{}
	}
	return core.PlaybackMovie{
		Path: m.Movie.Path, Serial: uint32(m.Movie.Serial),
		Gain: s.movieGainLocked(), KeySkip: true, StartMS: m.Movie.Position,
	}
}

func (s *Session) MovieAudioGain() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.movieGainLocked()
}

func (s *Session) movieGainLocked() float64 {
	m := s.machine
	if m == nil {
		return 1
	}
	group0 := float64(m.Movie.VolumeRaw) / 10000
	if !m.Movie.VolumeSet {
		group0 = 1
	}
	if m.Movie.Muted {
		group0 = 0
	}
	group0 = min(1, max(0, group0))
	group3 := float64(m.Audio.BGM.Effective()) / 100
	gain := group3
	switch m.Movie.VolumeType {
	case 1:
		gain = group0
	case 2:
		gain = group0 * group3
	case 3:
		gain = max(0, group3 - group0)
	}
	return gain * float64(m.Audio.Master.Effective()) / 100
}

func (s *Session) UpdatePlaybackMovie(serial, position, _ uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine != nil && s.machine.Movie.Playing && uint32(s.machine.Movie.Serial) == serial {
		s.machine.Movie.Position = position
	}
}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for movie, decoder := range s.surfaceMovies {
		if decoder.serial == serial && movie.State&vm.SpriteMovieFinished == 0 {
			s.finishSurfacePassLocked(movie, decoder)
			break
		}
	}
	if s.machine != nil && s.machine.Movie.Playing && uint32(s.machine.Movie.Serial) == serial {
		s.clearMovieLocked()
		return s.pumpLocked(0)
	}
	return s.step, nil
}

var _ core.PlaybackMovieReporter = (*Session)(nil)
