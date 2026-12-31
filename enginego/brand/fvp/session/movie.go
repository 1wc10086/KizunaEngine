package session

import (
	fvpres "kizuna/enginego/brand/fvp/resource"
	fvpsys "kizuna/enginego/brand/fvp/syscall"
	"kizuna/enginego/core"
)

var (
	_ core.PlaybackMovieReporter        = (*Session)(nil)
	_ core.PlaybackSurfaceMovieReporter = (*Session)(nil)
)

func (s *Session) PlaybackMovie() core.PlaybackMovie { return core.PlaybackMovie{} }
func (s *Session) UpdatePlaybackMovie(_, _, _ uint32) {}

func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil || !w.MoviePlaying {
		return nil
	}
	path, err := s.materialize(w.CurrentMoviePath, "fvp-movie")
	if err != nil {
		core.Logf("fvp: movie %q: %v", w.CurrentMoviePath, err)
		fvpsys.MovieStop(w, nil)
		return nil
	}
	movie := core.PlaybackMovie{Path: path, Serial: w.MovieSerial}
	if w.MovieWithAudio {
		movie.Gain = 1
	}
	return []core.PlaybackMovie{movie}
}

func (s *Session) SubmitMoviePixels(serial, _, _ uint32, width, height int, rgba []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.world
	if w == nil || !w.MoviePlaying || serial != w.MovieSerial ||
		width <= 0 || height <= 0 || width > 4096 || height > 4096 || len(rgba) != width*height*4 {
		return false
	}
	slot := w.Graphs.Get(fvpsys.MovieGraphID)
	img := slot.Image
	if img == nil || img.Width != width || img.Height != height {
		img = &fvpres.Image{Width: width, Height: height, RGBA: make([]byte, len(rgba))}
	}
	// Flutter owns the submitted buffer only for the duration of the call.
	copy(img.RGBA, rgba)
	slot.LoadFromImage(img)
	return true
}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.world == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.world.MoviePlaying && serial == s.world.MovieSerial {
		fvpsys.MovieStop(s.world, nil)
	}
	return s.step, nil
}
