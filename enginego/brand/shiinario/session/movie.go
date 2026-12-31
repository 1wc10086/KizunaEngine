package session

import (
	"strings"

	runtime "kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core"
)

type movieCycle struct {
	serial int
	path   string
	handle int
	open   bool
	paused bool
	loop   bool
	start  uint32
	position uint32
	loops uint32
	loopsBase uint32
	progressKnown bool
	pixels []byte
	width, height int
	frame uint64
}

// moviePath gives an MPEG-1 sibling the same precedence as OpenShiina's
// OpenMovie. This also keeps those titles on the Flutter decoder's MPEG path.
func (s *Session) moviePath(name string, data []byte) string {
	if sibling := mpegMovieSibling(name); sibling != "" {
		if path := s.mediaPath(sibling, nil); path != "" {
			if _, _, ok := movieFileSize(path); ok {
				return path
			}
		}
	}
	return s.mediaPath(name, data)
}

func mpegMovieSibling(name string) string {
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".wmv") {
		return name[:len(name)-4] + ".mpg"
	}
	return ""
}

func (c *movieCycle) begin(serial uint32, handle int, path string, startMS int, loop, paused bool) {
	c.serial = int(serial)
	c.handle = handle
	c.path = path
	c.open = true
	c.start = uint32(min(uint64(max(startMS, 0)), uint64(^uint32(0))))
	c.loop = loop
	c.paused = paused
	c.progressKnown = false
	c.loops, c.loopsBase = 0, 0
	c.frame = 0
	c.width, c.height = 0, 0
	c.pixels = nil
}

func (c *movieCycle) finish() {
	c.open = false
	c.path = ""
	c.handle = -1
	c.pixels = nil
}

// Video sends media locators to Flutter and tracks the active movie request.
// Flutter returns the serial when playback ends, so replacing a movie does
// not let a delayed completion stop its successor.
func (s *Session) Video(command runtime.VideoCommand) {
	handle := command.Handle
	if handle < 0 {
		return
	}
	cycle := &s.movie
	if command.SurfaceFrames {
		if s.surfaceMovies == nil {
			s.surfaceMovies = make(map[int]*movieCycle)
		}
		cycle = s.surfaceMovies[handle]
		if cycle == nil {
			cycle = &movieCycle{handle: -1}
			s.surfaceMovies[handle] = cycle
		}
	}
	path := s.moviePaths[handle]
	name := command.Name
	switch command.Kind {
	case runtime.VideoOpen:
		if cycle.open && cycle.handle == handle {
			cycle.finish()
		}
		path = s.moviePath(name, command.Data)
		if path == "" {
			delete(s.moviePaths, handle)
		} else {
			s.moviePaths[handle] = path
		}
		core.Logf("shiinario: movie open handle=%d name=%q path=%q", handle, name, path)
		return
	case runtime.VideoPlay, runtime.VideoResume, runtime.VideoSeek:
		if command.Kind == runtime.VideoResume && cycle.open && cycle.handle == handle {
			cycle.paused = false
			cycle.loop = command.Loop
			return
		}
		if path == "" && (name != "" || len(command.Data) != 0) {
			path = s.moviePath(name, command.Data)
			if path != "" {
				s.moviePaths[handle] = path
			}
		}
		if path == "" {
			core.Logf("shiinario: movie play handle=%d name=%q has no materialized path; stub-completing", handle, name)
			// EmitVideo has already marked this handle running/active
			// before calling us, but with no host path Dart never sees a
			// movie request and no OpMovieDone will ever arrive. Mirror
			// native OpenMovie returning false (the movie is as if played
			// to its end, state stopped): finish the cycle and complete
			// synchronously so waitMovie and status/position polls
			// terminate instead of deadlocking the script.
			if cycle.open && cycle.handle == handle {
				cycle.finish()
			}
			if s.machine != nil {
				s.machine.NotifyMovieDone(handle)
			}
			return
		}
		paused := command.Kind == runtime.VideoSeek && s.machine != nil && s.machine.MovieStatus(handle) == runtime.MoviePaused
		if cycle.open && cycle.handle != handle && s.machine != nil {
			s.machine.NotifyMovieDone(cycle.handle)
		}
		s.movieSequence++
		cycle.begin(s.movieSequence, handle, path, command.StartOffsetMs, command.Loop, paused)
		if command.Kind != runtime.VideoSeek {
			core.Logf("shiinario: movie play handle=%d name=%q path=%q", handle, name, path)
		}
	case runtime.VideoPause:
		if cycle.open && cycle.handle == handle {
			cycle.paused = true
		} else if path != "" && command.SurfaceFrames {
			// Pausing an opened but stopped stream leaves its first frame
			// available to the graph grabber without starting its sound.
			s.movieSequence++
			cycle.begin(s.movieSequence, handle, path, 0, command.Loop, true)
		}
	case runtime.VideoStop, runtime.VideoClose:
		if cycle.open && cycle.handle == handle {
			cycle.finish()
		}
		if command.Kind == runtime.VideoClose {
			delete(s.moviePaths, handle)
			delete(s.movieVolumes, handle)
			delete(s.surfaceMovies, handle)
		}
	}
}

// MovieProgress is called inside RunFrame with the session already locked.
func (s *Session) MovieProgress(handle int) (position, loops uint32, ok bool) {
	cycle := s.surfaceMovies[handle]
	if cycle == nil {
		cycle = &s.movie
	}
	if !cycle.open || handle != cycle.handle || !cycle.progressKnown {
		return 0, 0, false
	}
	return cycle.position, cycle.loops, true
}

// MoviePixels is only called by the SCN scheduler while the session lock
// owns the cache. The decoder may replace the frame after the round ends.
func (s *Session) MoviePixels(handle int) ([]byte, int, int, uint64) {
	cycle := s.surfaceMovies[handle]
	if cycle == nil || !cycle.open {
		return nil, 0, 0, 0
	}
	return cycle.pixels, cycle.width, cycle.height, cycle.frame
}

// SubmitMoviePixels keeps a single latest frame per slot. Conversion occurs
// once here, rather than every time an SCN opcode blits the frame.
func (s *Session) SubmitMoviePixels(serial, position, loops uint32, width, height int, rgba []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if width <= 0 || height <= 0 || width > 4096 || height > 4096 || len(rgba) != width*height*4 {
		return false
	}
	for _, cycle := range s.surfaceMovies {
		if !cycle.open || uint32(cycle.serial) != serial {
			continue
		}
		loops += cycle.loopsBase
		if len(cycle.pixels) != 0 && cycle.position == position && cycle.loops == loops {
			return true
		}
		size := width*height*3
		if cap(cycle.pixels) < size {
			cycle.pixels = make([]byte, size)
		}
		cycle.pixels = cycle.pixels[:size]
		for i := 0; i < width*height; i++ {
			cycle.pixels[i*3] = rgba[i*4+2]
			cycle.pixels[i*3+1] = rgba[i*4+1]
			cycle.pixels[i*3+2] = rgba[i*4]
		}
		cycle.width, cycle.height = width, height
		cycle.position, cycle.loops, cycle.progressKnown = position, loops, true
		s.movieFrameSequence++
		cycle.frame = s.movieFrameSequence
		return true
	}
	return false
}
func (s *Session) UpdatePlaybackMovie(serial, positionMS, loops uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.updateMovieProgress(serial, positionMS, loops)
}

func (s *Session) updateMovieProgress(serial, positionMS, loops uint32) {
	if s.movie.open && serial == uint32(s.movie.serial) {
		s.movie.position = positionMS
		s.movie.loops = s.movie.loopsBase + loops
		s.movie.progressKnown = true
		return
	}
	for _, cycle := range s.surfaceMovies {
		if cycle.open && serial == uint32(cycle.serial) {
			cycle.position = positionMS
			cycle.loops = cycle.loopsBase + loops
			cycle.progressKnown = true
			return
		}
	}
}

var _ runtime.VideoSink = (*Session)(nil)
