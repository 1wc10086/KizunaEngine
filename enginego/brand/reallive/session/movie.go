package session

import (
	"kizuna/enginego/brand/reallive/vm/gfx"
	"kizuna/enginego/core"
)

var (
	_ core.PlaybackMovieReporter = (*Session)(nil)
	_ core.PlaybackSurfaceMovieReporter = (*Session)(nil)
)

// RealLive composites the decoded picture between the screen effects and
// the game UI. Publish a surface request so the host sends the frame back.
func (s *Session) PlaybackMovie() core.PlaybackMovie { return core.PlaybackMovie{} }

func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil || s.sys.Movie == nil {
		return nil
	}
	request := s.sys.Movie
	movie := core.PlaybackMovie{
		Path:    request.Path,
		Serial:  request.Serial,
		Gain:    request.Gain,
		Loop:    request.Looped,
		KeySkip: s.machine.MovieKeySkip(),
	}
	if rect := request.Dest; rect != nil {
		movie.X, movie.Y, movie.W, movie.H = rect.X, rect.Y, rect.W, rect.H
	}
	return []core.PlaybackMovie{movie}
}

func (s *Session) UpdatePlaybackMovie(_, _, _ uint32) {}

func (s *Session) SubmitMoviePixels(serial, _, _ uint32, width, height int, rgba []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil || s.sys.Movie == nil || s.sys.Movie.Serial != serial ||
		width <= 0 || height <= 0 || width > 4096 || height > 4096 || len(rgba) != width*height*4 {
		return false
	}
	request := s.sys.Movie
	if request.Picture == nil || width != int(request.Picture.Width) || height != int(request.Picture.Height) {
		request.Picture = gfx.NewSurface(int32(width), int32(height))
	}
	// The FFI buffer belongs to the caller and is released after this response.
	copy(request.Picture.RGBA, rgba)
	s.sys.Gfx.RefreshRequested = true
	return true
}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine == nil {
		return core.StepFaulted, errNotOpen
	}
	// Host decoders can finish after the scenario has replaced a movie.
	if s.sys.Movie == nil || s.sys.Movie.Serial != serial {
		return s.step, nil
	}
	s.sys.StopMovie()
	return s.pumpLocked(1)
}
