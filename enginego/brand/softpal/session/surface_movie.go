package session

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"slices"

	"kizuna/enginego/brand/softpal/vm"
	"kizuna/enginego/core"
)

type surfaceMovie struct {
	sprite *vm.Sprite
	path string
	serial, restart, start uint32
	received bool
	failed bool
	texture *decodedTexture
}

// The map tracks live script sprite identities. A surface with the same
// resource name in a new slot still gets its own decoder and playback clock.
func (s *Session) prepareSurfaceMoviesLocked() {
	if s.surfaceMovies == nil {
		s.surfaceMovies = make(map[*vm.SpriteMovie]*surfaceMovie)
	}
	active := make(map[*vm.SpriteMovie]*vm.Sprite)
	for _, sp := range s.machine.Sprites.Slots() {
		if sp.Movie != nil {
			active[sp.Movie] = sp
		}
	}
	for movie, decoder := range s.surfaceMovies {
		if active[movie] == nil {
			_ = os.Remove(decoder.path)
			delete(s.surfaceMovies, movie)
		}
	}
	for movie, sp := range active {
		if decoder := s.surfaceMovies[movie]; decoder != nil {
			if decoder.restart != movie.Restart {
				s.restartSurfaceMovieLocked(decoder, movie)
			}
			continue
		}
		path, err := s.materializeMovieLocked(sp.Asset)
		if err != nil {
			movie.State = vm.SpriteMovieStopped | vm.SpriteMovieFinished
			s.surfaceMovies[movie] = &surfaceMovie{sprite: sp, failed: true}
			continue
		}
		if w, h := mpegSourceSize(path); w > 0 && h > 0 {
			s.machine.SetSpriteMovieSize(sp, w, h, s.assets.Width, s.assets.Height)
		}
		decoder := &surfaceMovie{sprite: sp, path: path}
		s.restartSurfaceMovieLocked(decoder, movie)
		s.surfaceMovies[movie] = decoder
	}
}

func (s *Session) restartSurfaceMovieLocked(decoder *surfaceMovie, movie *vm.SpriteMovie) {
	s.surfaceMovieSerial = (s.surfaceMovieSerial + 1) & 0x7fffffff
	decoder.serial = s.surfaceMovieSerial | 0x80000000
	decoder.restart = movie.Restart
	decoder.start = movie.Position
	decoder.received = false
}

func (s *Session) clearSurfaceMoviesLocked() {
	for _, decoder := range s.surfaceMovies {
		_ = os.Remove(decoder.path)
	}
	clear(s.surfaceMovies)
	s.surfaceRevision++
}

func mpegSourceSize(path string) (int32, int32) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	header := make([]byte, 64*1024)
	n, _ := io.ReadFull(f, header)
	i := bytes.Index(header[:n], []byte{0, 0, 1, 0xb3})
	if i < 0 || i+7 > n {
		return 0, 0
	}
	width := int32(header[i+4])<<4 | int32(header[i+5]>>4)
	height := int32(header[i+5]&0xf)<<8 | int32(header[i+6])
	return width, height
}

func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.PlaybackMovie, 0, len(s.surfaceMovies))
	for movie, decoder := range s.surfaceMovies {
		// Decode one initial frame for a freshly loaded (unplayed) sprite.
		if decoder.failed || (movie.State&vm.SpriteMovieFinished != 0 && decoder.texture != nil) {
			continue
		}
		gain := float64(movie.Volume*s.machine.Audio.Master.Effective()) / 10000
		out = append(out, core.PlaybackMovie{
			Path: decoder.path, Serial: decoder.serial, StartMS: decoder.start,
			Paused: movie.State != vm.SpriteMoviePlaying, Gain: gain,
			W: decoder.sprite.Width, H: decoder.sprite.Height,
		})
	}
	slices.SortFunc(out, func(a, b core.PlaybackMovie) int {
		return cmp.Compare(a.Serial, b.Serial)
	})
	return out
}

func (s *Session) SubmitMoviePixels(serial, position, _ uint32, width, height int, rgba []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if width <= 0 || height <= 0 || width > 4096 || height > 4096 || len(rgba) != width*height*4 {
		return false
	}
	for movie, decoder := range s.surfaceMovies {
		if decoder.failed || decoder.serial != serial {
			continue
		}
		movie.Position, decoder.received = position, true
		if decoder.texture == nil || decoder.texture.width != width || decoder.texture.height != height {
			decoder.texture = &decodedTexture{width: width, height: height, cellW: width, cellH: height, rgba: make([]byte, len(rgba))}
		}
		copy(decoder.texture.rgba, rgba)
		if decoder.sprite.Width == 0 || decoder.sprite.Height == 0 {
			s.machine.SetSpriteMovieSize(decoder.sprite, int32(width), int32(height), s.assets.Width, s.assets.Height)
		}
		s.surfaceRevision++
		if movie.State == vm.SpriteMoviePlaying && movie.ActiveEnd > 0 && position >= movie.ActiveEnd {
			s.finishSurfacePassLocked(movie, decoder)
		}
		return true
	}
	return false
}

// PAL plays the intro to EOF on its first pass. Only a restart installs
// the loop interval, so a nonzero loop start never skips the initial intro.
func (s *Session) finishSurfacePassLocked(movie *vm.SpriteMovie, decoder *surfaceMovie) {
	if movie.State == vm.SpriteMoviePlaying && movie.LoopMode != 0 && decoder.received &&
		(movie.LoopEnd == 0 || movie.LoopEnd > movie.LoopStart) {
		movie.Position = movie.LoopStart
		movie.ActiveEnd = movie.LoopEnd
		movie.Restart++
		s.restartSurfaceMovieLocked(decoder, movie)
		return
	}
	decoder.failed = !decoder.received
	movie.State = vm.SpriteMovieStopped | vm.SpriteMovieFinished
}

var _ core.PlaybackSurfaceMovieReporter = (*Session)(nil)
