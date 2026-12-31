package mediaops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/render"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// movieState is the script-visible part of ScnVm's Movie record that the
// runtime does not expose: name, loop count, volume and the clock needed by
// the position opcodes. Dimensions stay zero unless a header-only probe of
// the materialised/loose file supplies them (see movieSize); the host still
// owns decoding, so unknown containers keep reporting zero.
type movieState struct {
	name      string
	open      bool
	loop      bool
	loopCount int
	volume    int
	start     uint32
	pausedAt  uint32
	surface   int
	x         int
	y         int
	width     int
	height    int
	target bool
	directSurface int
	windowRect render.Rect
	lastFrame uint64
}

// registerMovie installs the regular movie player (05B5-05C3), the graph
// player (05C9-05D8), the surface-transfer ops the movie scripts use to show
// a frame (0514, 0516, 055E) and, for pre-2.40 engines, the window movie
// (0578-0581).
func (o *State) registerMovie() {
	o.add(0x0514, o.bitBltOp)
	o.add(0x0516, o.stretchedBltOp)
	o.add(0x055E, o.surfaceToPictureOp)

	o.add(0x05B5, o.openMovie)
	o.add(0x05B6, o.stopMovie)
	o.add(0x05B7, o.pauseMovie)
	o.add(0x05B8, o.playMovie)
	o.add(0x05B9, o.getMovieStatus)
	o.add(0x05BA, o.getMoviePosition)
	o.add(0x05BC, o.getMovieLoopCount)
	o.add(0x05BF, o.getMovieSize)
	o.add(0x05C0, o.waitMovieFrame)
	o.add(0x05C1, o.waitMovieFrameBlit)
	o.add(0x05C3, o.setMovieVolumeOp)

	o.add(0x05C9, o.graphOpenPlay)
	o.add(0x05CA, o.graphClose)
	o.add(0x05CB, o.graphPause)
	o.add(0x05CC, o.graphPlay)
	o.add(0x05CD, o.graphStatus)
	o.add(0x05CE, o.graphPosition)
	o.add(0x05CF, o.graphSeek)
	o.add(0x05D0, o.graphLoopCount)
	o.add(0x05D1, o.graphOpen)
	o.add(0x05D2, o.graphPlayAll)
	o.add(0x05D3, o.graphSize)
	o.add(0x05D4, o.graphDrawWait)
	o.add(0x05D5, o.graphDrawOrVolume)
	o.add(0x05D6, o.graphWaitOrVolume)
	o.add(0x05D7, o.graphGetVolume)
	o.add(0x05D8, o.graphSetVolume)
	o.m.AddFrameHook(o.pumpGraphMovies)

	if o.m.Version() < 240 {
		o.addRange(0, 239, 0x0578, o.windowRect)
		o.addRange(0, 239, 0x0579, o.windowOpenPlay)
		o.addRange(0, 239, 0x057A, o.windowClose)
		o.addRange(0, 239, 0x057E, o.windowStatus)
		o.addRange(0, 239, 0x057F, o.windowPosition)
		o.addRange(234, 239, 0x0580, o.windowSeek)
		o.addRange(234, 239, 0x0581, o.windowLoopCount)
		o.addRange(0, 239, 0x09CF, o.moviePlayerMode)
	}
}

// movieExists mirrors OpenMovie's lookup: a loose game-folder file first, then
// an archive entry. LooseFileSize avoids reading a large movie just to test it.
func (o *State) movieExists(name string, looseOnly bool) bool {
	if name == "" {
		return false
	}
	if _, ok := o.m.Host().LooseFileSize(name); ok {
		return true
	}
	if looseOnly {
		return false
	}
	// The archive index can answer common existence checks without allocating
	// a copy of the entire movie before the Flutter adapter opens it.
	if index, ok := o.m.Host().(interface{ ArchiveFileSize(string) (int64, bool) }); ok {
		if _, exists := index.ArchiveFileSize(name); exists {
			return true
		}
	}
	_, ok := o.m.ReadScriptFile(name)
	return ok
}

func (o *State) emitVideo(command runtime.VideoCommand) {
	command.SurfaceFrames = true
	o.m.EmitVideo(command)
}

type moviePixelsHost interface {
	MoviePixels(handle int) ([]byte, int, int, uint64)
}

func (o *State) moviePixels(handle int) ([]byte, int, int, bool) {
	host, ok := o.m.Host().(moviePixelsHost)
	if !ok {
		return nil, 0, 0, false
	}
	pixels, width, height, revision := host.MoviePixels(handle)
	if len(pixels) == 0 {
		return nil, 0, 0, false
	}
	state := o.movie(handle)
	advanced := revision != state.lastFrame
	state.lastFrame = revision
	state.width, state.height = width, height
	return pixels, width, height, advanced
}

func (o *State) paintGraphFrame(handle int, onlyNew bool) bool {
	pixels, width, height, advanced := o.moviePixels(handle)
	state := o.movie(handle)
	if len(pixels) != 0 && (!onlyNew || advanced) {
		target := state.surface
		if state.directSurface >= 0 {
			target = state.directSurface
		}
		o.m.WriteMovieSurface(target, state.x, state.y, width, height, pixels)
	}
	return advanced
}

func (o *State) pumpGraphMovies(m *runtime.Machine) {
	if m.Version() < 249 {
		return
	}
	for handle := graphMovie; handle < graphMovie+movieSlots; handle++ {
		if state := o.movies[handle]; state != nil && state.target && m.MovieStatus(handle) == runtime.MovieRunning {
			o.paintGraphFrame(handle, true)
		}
	}
}

// startMovie opens and plays a movie at handle. Open is separate from Play so
// the session records the path before the request becomes visible.
func (o *State) startMovie(handle, channel int, name string, loop bool, offsetMs int) {
	state := o.movie(handle)
	state.name = name
	state.open = true
	state.loop = loop
	state.loopCount = 0
	state.start = o.now() - uint32(max(offsetMs, 0))
	state.pausedAt = 0
	state.width, state.height = 0, 0
	if handle >= graphMovie && handle < windowMovie {
		state.target = false
	}
	o.emitVideo(runtime.VideoCommand{
		Kind:    runtime.VideoOpen,
		Name:    name,
		Channel: channel,
		Handle:  handle,
		Loop:    loop,
	})
	o.emitVideo(runtime.VideoCommand{
		Kind:          runtime.VideoPlay,
		Name:          name,
		Channel:       channel,
		Handle:        handle,
		Loop:          loop,
		StartOffsetMs: offsetMs,
	})
}

// playMovieHandle starts, resumes, or leaves running the movie at handle,
// matching ScnVm::RunMovie's three states.
func (o *State) playMovieHandle(handle, channel int, loop bool) {
	state := o.movie(handle)
	state.loop = loop
	now := o.now()
	switch o.m.MovieStatus(handle) {
	case runtime.MoviePaused:
		state.start += now - state.pausedAt
		o.emitVideo(runtime.VideoCommand{
			Kind:    runtime.VideoResume,
			Name:    state.name,
			Channel: channel,
			Handle:  handle,
			Loop:    state.loop,
		})
	case runtime.MovieRunning:
		// RunMovie does nothing for a movie already playing.
	default:
		if !state.open {
			state.open = true
			o.emitVideo(runtime.VideoCommand{
				Kind:    runtime.VideoOpen,
				Name:    state.name,
				Channel: channel,
				Handle:  handle,
				Loop:    state.loop,
			})
		}
		state.start = now
		o.emitVideo(runtime.VideoCommand{
			Kind:    runtime.VideoPlay,
			Name:    state.name,
			Channel: channel,
			Handle:  handle,
			Loop:    state.loop,
		})
	}
}

func (o *State) movieStateCode(handle int) int32 {
	switch o.m.MovieStatus(handle) {
	case runtime.MovieRunning:
		return 0x20E
	case runtime.MoviePaused:
		return 0x211
	default:
		return 0x20D
	}
}

func (o *State) moviePosition(handle int) int32 {
	state := o.movie(handle)
	status := o.m.MovieStatus(handle)
	if status == runtime.MovieRunning || status == runtime.MoviePaused {
		if position, _, ok := o.movieProgress(handle); ok {
			return int32(position)
		}
	}
	switch status {
	case runtime.MovieRunning:
		return int32(o.now() - state.start)
	case runtime.MoviePaused:
		return int32(state.pausedAt - state.start)
	default:
		return -1
	}
}

func (o *State) movieProgress(handle int) (uint32, uint32, bool) {
	if player, ok := o.m.Host().(interface {
		MovieProgress(int) (uint32, uint32, bool)
	}); ok {
		return player.MovieProgress(handle)
	}
	return 0, 0, false
}

func (o *State) movieLoopCount(handle int) int32 {
	if _, loops, ok := o.movieProgress(handle); ok {
		o.movie(handle).loopCount = int(loops)
	}
	return int32(o.movie(handle).loopCount)
}

// setMovieVolume stores the script value for 05D5/05D7 and sends it to the
// active Flutter video player's audio track.
func (o *State) setMovieVolume(handle, volume int) {
	state := o.movie(handle)
	state.volume = volume
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioSetVolume,
		Role:    runtime.AudioRoleMovie,
		Group:   groupMovie,
		Name:    state.name,
		Channel: noAudioChan,
		Handle:  handle,
		Volume:  volume,
	})
}

// openMovie is 05B5 n, file, loop, surface: open and play. A missing file is a
// script error (the C++ handler returns 2).
func (o *State) openMovie(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	fileValue, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	name, err := m.ReadString(uint32(fileValue))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	loopValue, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	surfaceValue, err := arg(m, task, instruction, 3)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if !o.movieExists(name, false) {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot read movie %q", name)
	}
	if surfaceValue == -1 {
		surfaceValue = m.DisplaySurface()
	}
	if pixels, err := m.SurfaceField(int(surfaceValue), 2); err != nil || pixels == 0 {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie surface %d is unavailable", surfaceValue)
	}
	state := o.movie(handle)
	state.surface = int(surfaceValue)
	o.startMovie(handle, int(n), name, loopValue != 0, 0)
	return runtime.StatusOK, nil
}

// stopMovie is 05B6 n: stop a paused/running movie; the loop count becomes -1.
func (o *State) stopMovie(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	switch o.m.MovieStatus(handle) {
	case runtime.MovieRunning, runtime.MoviePaused:
		o.emitVideo(runtime.VideoCommand{
			Kind:    runtime.VideoStop,
			Name:    state.name,
			Channel: int(n),
			Handle:  handle,
			Loop:    state.loop,
		})
	}
	state.loopCount = -1
	return runtime.StatusOK, nil
}

// pauseMovie is 05B7 n.
func (o *State) pauseMovie(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	status := o.m.MovieStatus(handle)
	if status == runtime.MovieStopped {
		state.start = o.now()
	}
	if status == runtime.MovieStopped || status == runtime.MovieRunning {
		state.pausedAt = o.now()
		o.emitVideo(runtime.VideoCommand{
			Kind:    runtime.VideoPause,
			Name:    state.name,
			Channel: int(n),
			Handle:  handle,
			Loop:    state.loop,
		})
	}
	return runtime.StatusOK, nil
}

// playMovie is 05B8 n: play from the start, or resume from a pause.
func (o *State) playMovie(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	status := o.m.MovieStatus(handle)
	if status == runtime.MovieNone && !state.open && state.name == "" {
		return runtime.StatusOK, nil
	}
	if status == runtime.MovieNone && !state.open {
		o.startMovie(handle, int(n), state.name, state.loop, 0)
	} else {
		o.playMovieHandle(handle, int(n), state.loop)
	}
	return runtime.StatusOK, nil
}

// getMovieStatus is 05B9 n, v.
func (o *State) getMovieStatus(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if o.waitForMoviePoll(task, handle) {
		return runtime.StatusWait, nil
	}
	if err := storeArg(m, task, instruction, 1, o.movieStateCode(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// getMoviePosition is 05BA n, v: ms, or -1 when neither playing nor paused.
func (o *State) getMoviePosition(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if o.waitForMoviePoll(task, handle) {
		return runtime.StatusWait, nil
	}
	if err := storeArg(m, task, instruction, 1, o.moviePosition(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// getMovieLoopCount is 05BC n, v.
func (o *State) getMovieLoopCount(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if o.waitForMoviePoll(task, handle) {
		return runtime.StatusWait, nil
	}
	if err := storeArg(m, task, instruction, 1, o.movieLoopCount(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// movieSizer is the optional host capability behind 05BF/05D3: dimensions
// from the container header only, without decoding (the session probes the
// first bytes of a materialised or loose file). Hosts without it keep the
// historical zero size; no codec is implied either way.
type movieSizer interface {
	MovieSize(name string) (int, int, bool)
}

// movieSize returns the movie's dimensions, probing the header once and
// caching the result on the state. Unknown containers report 0,0 exactly as
// before this probe existed.
func (o *State) movieSize(state *movieState) (int, int) {
	if (state.width <= 0 || state.height <= 0) && state.name != "" {
		if sizer, ok := o.m.Host().(movieSizer); ok {
			if w, h, ok := sizer.MovieSize(state.name); ok && w > 0 && h > 0 {
				state.width, state.height = w, h
			}
		}
	}
	return state.width, state.height
}

// getMovieSize is 05BF n, w, h.
func (o *State) getMovieSize(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	width, height := o.movieSize(o.movie(handle))
	if err := storeArg(m, task, instruction, 1, int32(width)); err != nil {
		return runtime.StatusScriptError, err
	}
	if err := storeArg(m, task, instruction, 2, int32(height)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// waitMovieFrame is 05C0 n: update the movie at its current clock. Flutter
// supplies the current video image, so the SCN task keeps running.
func (o *State) waitMovieFrame(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	return o.updateMovieSurface(m, task, instruction, false)
}

// waitMovieFrameBlit draws the current movie surface into the window after 05C0.
func (o *State) waitMovieFrameBlit(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	return o.updateMovieSurface(m, task, instruction, true)
}

func (o *State) updateMovieSurface(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, blit bool) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusOK, nil
	}
	state := o.movie(handle)
	if m.MovieStatus(handle) == runtime.MovieRunning {
		pixels, width, height, advanced := o.moviePixels(handle)
		if advanced {
			m.WriteMovieSurface(state.surface, 0, 0, width, height, pixels)
		} else {
			// A decoder tick can only arrive from Flutter after this SCN
			// frame returns. Keep the VM responsive while waiting for it.
			return runtime.StatusWait, nil
		}
	}
	if blit && state.width > 0 && state.height > 0 {
		if surface, _ := m.Surface(state.surface); surface != nil {
			rect := render.RectOf(0, 0, state.width, state.height)
			m.BlitToWindow(state.surface, surface, rect, rect)
		}
	}
	return runtime.StatusOK, nil
}

// setMovieVolumeOp is 05C3 n, volume (0..100).
func (o *State) setMovieVolumeOp(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := movieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	volume, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	o.setMovieVolume(handle, int(volume))
	return runtime.StatusOK, nil
}

// graphOpenPlay is 05C9 n, file, flags: open and play the graph player. In
// 2.49+ file 0 keeps the current movie and flags bit 0 loops, bit 31 selects a
// surface in bits 16-23; earlier engines treat flags as the loop value.
func (o *State) graphOpenPlay(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	fileValue, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	flagsValue, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state := o.movie(handle)
	var name string
	loop := flagsValue != 0
	if m.Version() >= 249 {
		loop = flagsValue&1 != 0
		state.directSurface = -1
		if flagsValue < 0 {
			state.directSurface = int(flagsValue>>16) & 0xFF
		}
		state.loopCount = 0
		if fileValue != 0 {
			name, err = m.ReadString(uint32(fileValue))
			if err != nil {
				return runtime.StatusScriptError, err
			}
			if !o.movieExists(name, false) {
				return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot read movie %q", name)
			}
			if state.open {
				o.emitVideo(runtime.VideoCommand{
					Kind:    runtime.VideoClose,
					Name:    state.name,
					Channel: int(n),
					Handle:  handle,
				})
			}
			state.open = false
			o.startMovie(handle, int(n), name, loop, 0)
		} else if !state.open {
			if state.name == "" || !o.movieExists(state.name, false) {
				return runtime.StatusScriptError, fmt.Errorf("mediaops: no graph movie is open in slot %d", n)
			}
			o.startMovie(handle, int(n), state.name, loop, 0)
		} else {
			o.playMovieHandle(handle, int(n), loop)
		}
	} else {
		name, err = m.ReadString(uint32(fileValue))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if !o.movieExists(name, false) {
			return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot read movie %q", name)
		}
		state.loopCount = 0
		o.startMovie(handle, int(n), name, loop, 0)
	}
	return runtime.StatusOK, nil
}

// graphClose is 05CA n: stop and close; the loop count becomes -1.
func (o *State) graphClose(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	switch o.m.MovieStatus(handle) {
	case runtime.MovieRunning, runtime.MoviePaused:
		o.emitVideo(runtime.VideoCommand{
			Kind:    runtime.VideoClose,
			Name:    state.name,
			Channel: int(n),
			Handle:  handle,
		})
	}
	state.open = false
	state.loopCount = -1
	return runtime.StatusOK, nil
}

// graphPause is 05CB n.
func (o *State) graphPause(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	status := o.m.MovieStatus(handle)
	if status == runtime.MovieStopped {
		state.start = o.now()
	}
	if status == runtime.MovieStopped || status == runtime.MovieRunning {
		state.pausedAt = o.now()
		o.emitVideo(runtime.VideoCommand{
			Kind:    runtime.VideoPause,
			Name:    state.name,
			Channel: int(n),
			Handle:  handle,
			Loop:    state.loop,
		})
	}
	return runtime.StatusOK, nil
}

// graphPlay is 05CC n: play, opening the file again when it was closed.
func (o *State) graphPlay(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	if !state.open && state.name != "" {
		if !o.movieExists(state.name, false) {
			return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot reopen movie %q", state.name)
		}
		o.startMovie(handle, int(n), state.name, state.loop, 0)
	} else {
		o.playMovieHandle(handle, int(n), state.loop)
	}
	return runtime.StatusOK, nil
}

// graphStatus is 05CD n, v: advance (host-side) and read the state word.
func (o *State) graphStatus(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if o.waitForMoviePoll(task, handle) {
		return runtime.StatusWait, nil
	}
	if err := storeArg(m, task, instruction, 1, o.movieStateCode(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// graphPosition is 05CE n, v.
func (o *State) graphPosition(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if o.waitForMoviePoll(task, handle) {
		return runtime.StatusWait, nil
	}
	if err := storeArg(m, task, instruction, 1, o.moviePosition(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// graphSeek is 05CF n, seconds: reposition the movie without changing whether
// it is running or paused.
func (o *State) graphSeek(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	seconds, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state := o.movie(handle)
	status := o.m.MovieStatus(handle)
	if status != runtime.MoviePaused && status != runtime.MovieRunning {
		return runtime.StatusOK, nil
	}
	base := o.now()
	if status == runtime.MoviePaused {
		base = state.pausedAt
	}
	offset := int32(uint32(seconds) * 1000)
	state.start = base - uint32(offset)
	o.emitVideo(runtime.VideoCommand{
		Kind:          runtime.VideoSeek,
		Name:          state.name,
		Channel:       int(n),
		Handle:        handle,
		Loop:          state.loop,
		StartOffsetMs: int(offset),
	})
	return runtime.StatusOK, nil
}

// graphLoopCount is 05D0 n, v.
func (o *State) graphLoopCount(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if o.waitForMoviePoll(task, handle) {
		return runtime.StatusWait, nil
	}
	if err := storeArg(m, task, instruction, 1, o.movieLoopCount(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// graphOpen is 05D1 n, file, loop: open without playing.
func (o *State) graphOpen(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	fileValue, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	loopValue, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	name, err := m.ReadString(uint32(fileValue))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if !o.movieExists(name, false) {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot read movie %q", name)
	}
	state := o.movie(handle)
	state.name = name
	state.open = true
	if m.Version() < 249 {
		state.loop = loopValue != 0
		state.loopCount = 0
	}
	o.emitVideo(runtime.VideoCommand{
		Kind:    runtime.VideoOpen,
		Name:    name,
		Channel: int(n),
		Handle:  handle,
		Loop:    state.loop,
	})
	return runtime.StatusOK, nil
}

// graphPlayAll is 05D2 n, ..., -1: play every listed movie that is open.
func (o *State) graphPlayAll(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	for index := 0; index < len(instruction.Args); index++ {
		n, err := arg(m, task, instruction, index)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if n == -1 {
			break
		}
		handle, ok := graphMovieHandle(n)
		if !ok {
			continue
		}
		state := o.movie(handle)
		if state.open && state.name != "" {
			o.playMovieHandle(handle, int(n), state.loop)
		}
	}
	return runtime.StatusOK, nil
}

// graphSize is 05D3 n, w, h.
func (o *State) graphSize(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	width, height := o.movieSize(o.movie(handle))
	if err := storeArg(m, task, instruction, 1, int32(width)); err != nil {
		return runtime.StatusScriptError, err
	}
	if err := storeArg(m, task, instruction, 2, int32(height)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// graphDrawWait is 05D4 n, surface, x, y: draw the latest decoded frame and
// end the host frame if the next video frame is yet to arrive.
func (o *State) graphDrawWait(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	state := o.movie(handle)
	status := o.m.MovieStatus(handle)
	if status != runtime.MoviePaused && status != runtime.MovieRunning {
		return runtime.StatusOK, nil
	}
	state.surface, err = intArg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state.x, err = intArg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state.y, err = intArg(m, task, instruction, 3)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state.target = true
	if !o.paintGraphFrame(handle, false) {
		m.ShowFrame()
	}
	return runtime.StatusOK, nil
}

// graphDrawOrVolume is 05D5. In 2.49+ it sets where the grabber draws without
// waiting; before that it reads back the movie volume.
func (o *State) graphDrawOrVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if m.Version() < 249 {
		if err := storeArg(m, task, instruction, 1, int32(o.movie(handle).volume)); err != nil {
			return runtime.StatusScriptError, err
		}
		return runtime.StatusOK, nil
	}
	state := o.movie(handle)
	state.surface, err = intArg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state.x, err = intArg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state.y, err = intArg(m, task, instruction, 3)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state.target = true
	return runtime.StatusOK, nil
}

// graphWaitOrVolume is 05D6. In 2.49+ it waits for the frame that is due; in
// 2.47 it sets the movie volume.
func (o *State) graphWaitOrVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if m.Version() < 249 {
		volume, err := arg(m, task, instruction, 1)
		if err != nil {
			return runtime.StatusScriptError, err
		}
		o.setMovieVolume(handle, int(volume))
		return runtime.StatusOK, nil
	}
	status := o.m.MovieStatus(handle)
	if (status == runtime.MoviePaused || status == runtime.MovieRunning) && !o.paintGraphFrame(handle, true) {
		m.ShowFrame()
	}
	return runtime.StatusOK, nil
}

// graphGetVolume is 05D7 n, v (2.49+).
func (o *State) graphGetVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	if err := storeArg(m, task, instruction, 1, int32(o.movie(handle).volume)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// graphSetVolume is 05D8 n, volume.
func (o *State) graphSetVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	n, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, ok := graphMovieHandle(n)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: movie slot %d outside [0,%d)", n, movieSlots)
	}
	volume, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	o.setMovieVolume(handle, int(volume))
	return runtime.StatusOK, nil
}

// windowRect is 0578 x, y, w, h: the pre-2.40 movie window's rectangle.
func (o *State) windowRect(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	v, err := operandValues(m, task, instruction, 4)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	o.movie(windowMovie).windowRect = render.RectOf(int(v[0]), int(v[1]), int(v[2]), int(v[3]))
	return runtime.StatusOK, nil
}

func (o *State) updateWindowMovie() {
	if o.m.MovieStatus(windowMovie) != runtime.MovieRunning {
		return
	}
	pixels, width, height, advanced := o.moviePixels(windowMovie)
	if advanced {
		source := render.Surface{Width: width, Height: height, BPP: 3, Stride: width*3, Pix: pixels}
		o.m.BlitToWindow(-1, &source, o.movie(windowMovie).windowRect, render.RectOf(0, 0, width, height))
	} else {
		o.m.ShowFrame()
	}
}

// windowOpenPlay is 0579 file, loop: open a game-folder movie in the window and
// play it. A movie that cannot be opened is treated as already finished, as the
// C++ handler does.
func (o *State) windowOpenPlay(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	fileValue, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	loopValue, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	name, err := m.ReadString(uint32(fileValue))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	state := o.movie(windowMovie)
	state.name = name
	state.loop = loopValue != 0
	state.loopCount = 0
	if !o.movieExists(name, true) {
		state.open = true
		return runtime.StatusOK, nil
	}
	o.startMovie(windowMovie, 0, name, state.loop, 0)
	return runtime.StatusOK, nil
}

// windowClose is 057A: stop and close the window movie.
func (o *State) windowClose(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	state := o.movie(windowMovie)
	status := o.m.MovieStatus(windowMovie)
	if status == runtime.MovieRunning || status == runtime.MoviePaused {
		o.emitVideo(runtime.VideoCommand{
			Kind:   runtime.VideoClose,
			Name:   state.name,
			Handle: windowMovie,
		})
		// CloseGraphMovie leaves the record stopped, so 0581 still reports the
		// loop count while 057F reports 1.
		state.open = true
	}
	return runtime.StatusOK, nil
}

// Movie status polls need a scheduling boundary when a script loops
// inside one SCN frame. The Flutter decoder can deliver a new sample only
// after the batch returns to its host.
func (o *State) waitForMoviePoll(task *vm.Task, handle int) bool {
	if o.m.MovieStatus(handle) != runtime.MovieRunning {
		return false
	}
	key := moviePollKey{slot: task.Slot, pc: task.Current, handle: handle}
	frame := o.m.FrameNumber()
	if o.moviePollFrame != frame {
		clear(o.moviePolls)
		o.moviePollFrame = frame
	}
	if o.moviePolls == nil {
		o.moviePolls = make(map[moviePollKey]struct{})
	}
	_, repeated := o.moviePolls[key]
	o.moviePolls[key] = struct{}{}
	return repeated
}

type moviePollKey struct {
	slot, handle int
	pc           uint32
}

// windowStatus is 057E v: 0x20E playing, 0x20D otherwise.
func (o *State) windowStatus(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	if o.waitForMoviePoll(task, windowMovie) {
		return runtime.StatusWait, nil
	}
	o.updateWindowMovie()
	value := int32(0x20D)
	if o.m.MovieStatus(windowMovie) == runtime.MovieRunning {
		value = 0x20E
	}
	if err := storeArg(m, task, instruction, 0, value); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// windowPosition is 057F v: 0 before it plays, 1 once finished, else elapsed ms
// (at least 1).
func (o *State) windowPosition(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	if o.waitForMoviePoll(task, windowMovie) {
		return runtime.StatusWait, nil
	}
	o.updateWindowMovie()
	state := o.movie(windowMovie)
	var value int32
	switch {
	case !state.open:
		value = 0
	case o.m.MovieStatus(windowMovie) == runtime.MovieRunning:
		value = o.moviePosition(windowMovie)
		if value < 1 {
			value = 1
		}
	default:
		value = 1
	}
	if err := storeArg(m, task, instruction, 0, value); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// windowSeek is 0580 seconds: the player has no seek, so it is evaluated and
// ignored.
func (o *State) windowSeek(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	if _, err := arg(m, task, instruction, 0); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// windowLoopCount is 0581 v: -1 before the window movie opens, else the loop
// count.
func (o *State) windowLoopCount(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	if o.waitForMoviePoll(task, windowMovie) {
		return runtime.StatusWait, nil
	}
	o.updateWindowMovie()
	state := o.movie(windowMovie)
	value := o.movieLoopCount(windowMovie)
	if !state.open {
		value = -1
	}
	if err := storeArg(m, task, instruction, 0, value); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// moviePlayerMode is 09CF mode: the window player selector. The host has one
// player, so the value is read and ignored.
func (o *State) moviePlayerMode(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	if _, err := arg(m, task, instruction, 0); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// operandValues evaluates n operands in order; evaluation order matters
// because operands may have side effects (calls, increments).
func operandValues(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, n int) ([]int32, error) {
	out := make([]int32, n)
	for i := range out {
		value, err := arg(m, task, instruction, i)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

// loadCopySurface loads a numbered surface for 0514/0516. Out-of-range and
// uncreated surfaces are nil (the native helpers no-op on a zero pixel
// pointer); the caller decides whether that is an error (0516) or a no-op.
func loadCopySurface(m *runtime.Machine, index int32) *render.Surface {
	if index < 0 {
		return nil
	}
	if _, err := m.SurfaceField(int(index), 7); err != nil {
		return nil
	}
	surface, err := m.Surface(int(index))
	if err != nil {
		return nil
	}
	return surface
}

// finishCopySurface writes a staged destination back and presents it when it
// is the display surface, mirroring graphicsops.finishSurface.
func finishCopySurface(m *runtime.Machine, index int32, dst *render.Surface, dirty render.Rect) error {
	if dst == nil {
		return nil
	}
	dirty = dirty.Clip(dst.Width, dst.Height)
	if !dirty.IsEmpty() {
		dst.MarkDirty(dirty)
	}
	if err := m.StoreSurface(int(index), dst); err != nil {
		return err
	}
	if index == m.DisplaySurface() {
		m.ShowFrame()
	}
	return nil
}

// copyPixel converts one BGR(A) pixel between staged surfaces. Both layouts
// are B,G,R[,A], so conversion only invents (0xFF) or drops the alpha byte
// while preserving the colour bytes.
func copyPixel(dst *render.Surface, dstOff int, src *render.Surface, srcOff int) {
	if dst.BPP == src.BPP {
		copy(dst.Pix[dstOff:dstOff+dst.BPP], src.Pix[srcOff:srcOff+src.BPP])
		return
	}
	dst.Pix[dstOff] = src.Pix[srcOff]
	dst.Pix[dstOff+1] = src.Pix[srcOff+1]
	dst.Pix[dstOff+2] = src.Pix[srcOff+2]
	if dst.BPP == 4 {
		dst.Pix[dstOff+3] = 0xFF
	}
}

// bitBltSurfaces is ScnVm::BitBlt on staged surfaces, including its exact
// clip order (destination edges first, then source edges, each moving the
// other). It returns the clipped destination rectangle for dirty tracking.
func bitBltSurfaces(dst *render.Surface, x, y, w, h int, src *render.Surface, sx, sy int) render.Rect {
	if dst == nil || src == nil {
		return render.Rect{}
	}
	if x < 0 {
		sx -= x
		w += x
		x = 0
	}
	if y < 0 {
		sy -= y
		h += y
		y = 0
	}
	if sx < 0 {
		x -= sx
		w += sx
		sx = 0
	}
	if sy < 0 {
		y -= sy
		h += sy
		sy = 0
	}
	w = min(w, min(dst.Width-x, src.Width-sx))
	h = min(h, min(dst.Height-y, src.Height-sy))
	if w <= 0 || h <= 0 {
		return render.Rect{}
	}
	for row := 0; row < h; row++ {
		dstOff := (y+row)*dst.Stride + x*dst.BPP
		srcOff := (sy+row)*src.Stride + sx*src.BPP
		if dst.BPP == src.BPP {
			copy(dst.Pix[dstOff:dstOff+w*dst.BPP], src.Pix[srcOff:srcOff+w*src.BPP])
			continue
		}
		for px := 0; px < w; px++ {
			copyPixel(dst, dstOff+px*dst.BPP, src, srcOff+px*src.BPP)
		}
	}
	return render.Rect{L: x, T: y, R: x + w, B: y + h}
}

// stretchCopySurfaces is ScnVm::StretchCopy on staged surfaces: an equal-size
// copy goes through BitBlt, otherwise nearest pixels with the native signed
// division (negative sizes walk backwards). Returns the destination span.
func stretchCopySurfaces(dst *render.Surface, x, y, w, h int, src *render.Surface, sx, sy, sw, sh int) render.Rect {
	if dst == nil || src == nil {
		return render.Rect{}
	}
	if w == sw && h == sh {
		return bitBltSurfaces(dst, x, y, w, h, src, sx, sy)
	}
	if w == 0 || h == 0 || sw == 0 || sh == 0 {
		return render.Rect{}
	}
	aw, ah := w, h
	if aw < 0 {
		aw = -aw
	}
	if ah < 0 {
		ah = -ah
	}
	for row := 0; row < ah; row++ {
		ty := y + row
		fy := sy + int(int64(row)*int64(sh)/int64(h))
		if ty < 0 || ty >= dst.Height || fy < 0 || fy >= src.Height {
			continue
		}
		for col := 0; col < aw; col++ {
			tx := x + col
			fx := sx + int(int64(col)*int64(sw)/int64(w))
			if tx < 0 || tx >= dst.Width || fx < 0 || fx >= src.Width {
				continue
			}
			copyPixel(dst, ty*dst.Stride+tx*dst.BPP, src, fy*src.Stride+fx*src.BPP)
		}
	}
	return render.Rect{L: x, T: y, R: x + aw, B: y + ah}
}

// bitBltOp is 0514 dst, x, y, w, h, src, sx, sy, rop: BitBlt SRCCOPY (src -1
// is the display surface); drawing into the shown surface also shows it,
// exactly as ScnVm.Movie.cpp's 0514 does. Only rop 0xCC0020 (SRCCOPY) is
// accepted, anything else is the native script error.
func (o *State) bitBltOp(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	v, err := operandValues(m, task, instruction, 9)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if v[8] != 0xCC0020 {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: 0514 rop %08X is not SRCCOPY", uint32(v[8]))
	}
	dstIndex := v[0]
	srcIndex := v[5]
	if srcIndex == -1 {
		srcIndex = m.DisplaySurface()
	}
	dst := loadCopySurface(m, dstIndex)
	src := loadCopySurface(m, srcIndex)
	if dst == nil || src == nil {
		// The native still marks the frame shown for a display-surface
		// destination even when BitBlt itself no-ops.
		if dstIndex == m.DisplaySurface() {
			m.ShowFrame()
		}
		return runtime.StatusOK, nil
	}
	dirty := bitBltSurfaces(dst, int(v[1]), int(v[2]), int(v[3]), int(v[4]), src, int(v[6]), int(v[7]))
	commitText := m.TrackSurfaceTextCopy(int(dstIndex), int(srcIndex), dirty,
		dirty.Translate(int(v[6])-int(v[1]), int(v[7])-int(v[2])))
	if err := finishCopySurface(m, dstIndex, dst, dirty); err != nil {
		return runtime.StatusScriptError, err
	}
	if commitText != nil {
		commitText()
	}
	if dstIndex == m.DisplaySurface() && m.Version() >= 249 {
		m.InvalidateRect(dirty)
	}
	return runtime.StatusOK, nil
}

// stretchedBltOp is 0516 dst, l, t, r, b, src, sl, st, sr, sb, flags, fx:
// DirectDraw Blt of a stretched rectangle. dst -1 targets the window DIB.
func (o *State) stretchedBltOp(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	v, err := operandValues(m, task, instruction, 12)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if uint32(v[10])&^0x01000000 != 0 || v[11] != 0 {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: 0516 flags %08X fx %d unsupported", uint32(v[10]), v[11])
	}
	if _, err := m.SurfaceField(int(v[5]), 7); err != nil {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: 0516 source surface %d outside table", v[5])
	}
	src := loadCopySurface(m, v[5])
	if src == nil {
		return runtime.StatusOK, nil
	}
	dstIndex := v[0]
	if dstIndex == -1 {
		m.BlitToWindow(int(v[5]), src,
			render.Rect{L: int(v[1]), T: int(v[2]), R: int(v[3]), B: int(v[4])},
			render.Rect{L: int(v[6]), T: int(v[7]), R: int(v[8]), B: int(v[9])})
		return runtime.StatusOK, nil
	} else if _, err := m.SurfaceField(int(dstIndex), 7); err != nil {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: 0516 destination surface %d outside table", v[0])
	}
	dst := loadCopySurface(m, dstIndex)
	if dst == nil {
		if dstIndex == m.DisplaySurface() {
			m.ShowFrame()
		}
		return runtime.StatusOK, nil
	}
	dirty := stretchCopySurfaces(dst,
		int(v[1]), int(v[2]), int(v[3])-int(v[1]), int(v[4])-int(v[2]),
		src, int(v[6]), int(v[7]), int(v[8])-int(v[6]), int(v[9])-int(v[7]))
	commitText := m.TrackSurfaceTextCopy(int(dstIndex), int(v[5]),
		render.Rect{L: int(v[1]), T: int(v[2]), R: int(v[3]), B: int(v[4])},
		render.Rect{L: int(v[6]), T: int(v[7]), R: int(v[8]), B: int(v[9])})
	if err := finishCopySurface(m, dstIndex, dst, dirty); err != nil {
		return runtime.StatusScriptError, err
	}
	if commitText != nil {
		commitText()
	}
	return runtime.StatusOK, nil
}

// pictureFrameBytes is ScnVm::FrameBytes: a frame whose first row code word
// is negative holds four-byte (A,B,G,R) pixels, otherwise three-byte.
func pictureFrameBytes(m *runtime.Machine, frame uint32) int {
	row, err := m.ReadU32(vm.Add32(frame, 0x14))
	if err != nil || row == 0 {
		return 3
	}
	code, err := m.ReadI32(row)
	if err != nil {
		return 3
	}
	if code < 0 {
		return 4
	}
	return 3
}

// surfaceToPictureOp is 055E slot, frame, x, y, w, h, surface, sx, sy: a
// rectangle of a surface into a picture's frame, clipped to the surface only
// (rows additionally clipped to the frame height), exactly as
// ScnVm::SurfaceToPicture. The copy runs on live script memory row by row,
// so 3-to-4-byte frames gain an 0xFF alpha byte in the first position and
// the native row-stride quirks are preserved.
func (o *State) surfaceToPictureOp(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	v, err := operandValues(m, task, instruction, 9)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	slot, frame := int(v[0]), int(v[1])
	x, y, w, h := int(v[2]), int(v[3]), int(v[4]), int(v[5])
	surface, sx, sy := int(v[6]), int(v[7]), int(v[8])

	picture, err := m.Picture(slot)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if picture == 0 {
		return runtime.StatusOK, nil
	}
	frames, err := m.ReadU32(vm.Add32(picture, 4))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if uint32(frame) > frames {
		return runtime.StatusOK, nil
	}
	swidth, err := m.SurfaceField(surface, 7)
	if err != nil {
		return runtime.StatusOK, nil
	}
	sheight, _ := m.SurfaceField(surface, 8)
	pitchWide, _ := m.SurfaceField(surface, 10)
	pixels, _ := m.SurfaceField(surface, 2)
	sw, sh, pitch := int(swidth), int(sheight), int(pitchWide)
	// Malformed descriptors (script-forged geometry) are a no-op, as a zero
	// pixel pointer is below; created surfaces are far smaller than this.
	if sw < 0 || sh < 0 || pitch < 0 || sw > 1<<20 || sh > 1<<20 || pitch > 1<<20 {
		return runtime.StatusOK, nil
	}
	l, t, r, b := sx, sy, sx+w, sy+h
	if l > sw || t > sh {
		return runtime.StatusOK, nil
	}
	if l < 0 {
		if r <= 0 {
			return runtime.StatusOK, nil
		}
		x -= l
		l = 0
	}
	if t < 0 {
		if b <= 0 {
			return runtime.StatusOK, nil
		}
		y -= t
		t = 0
	}
	r = min(r, sw)
	b = min(b, sh)
	framePtr, err := m.ReadU32(vm.Add32(picture, uint32(8+4*frame)))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if framePtr == 0 || pixels == 0 {
		return runtime.StatusOK, nil
	}
	width, rows := r-l, b-t
	if width <= 0 || rows <= 0 {
		return runtime.StatusOK, nil
	}
	frameW, err := m.ReadU32(framePtr)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	frameH, err := m.ReadU32(vm.Add32(framePtr, 4))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	frameWidth, frameHeight := int(frameW), int(frameH)
	if frameWidth < 0 || frameHeight < 0 || frameWidth > 1<<20 || frameHeight > 1<<20 {
		return runtime.StatusOK, nil
	}
	bytesPerPixel := pictureFrameBytes(m, framePtr)
	stride := frameWidth*bytesPerPixel + 8
	src := vm.Add32(pixels, uint32(int64(t)*int64(pitch)+int64(l)*int64(bytesPerPixel)))
	if y < 0 || x < 0 || y+rows > frameHeight {
		rows = max(0, min(rows, frameHeight-y))
	}
	if y < 0 || x < 0 {
		return runtime.StatusOK, nil
	}
	dstRow, err := m.ReadU32(vm.Add32(framePtr, uint32(0x14+4*y)))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	dst := vm.Add32(vm.Add32(dstRow, uint32(int64(bytesPerPixel)*int64(x))), 8)
	var wide []byte
	if bytesPerPixel == 4 {
		wide = make([]byte, width*4)
	}
	for row := 0; row < rows; row++ {
		data, err := m.ReadBytes(src, int32(width*3))
		if err != nil {
			return runtime.StatusScriptError, err
		}
		if wide == nil {
			if err := m.WriteBytes(dst, data); err != nil {
				return runtime.StatusScriptError, err
			}
		} else {
			for px := 0; px < width; px++ {
				wide[px*4] = 0xFF
				wide[px*4+1] = data[px*3]
				wide[px*4+2] = data[px*3+1]
				wide[px*4+3] = data[px*3+2]
			}
			if err := m.WriteBytes(dst, wide); err != nil {
				return runtime.StatusScriptError, err
			}
		}
		src = vm.Add32(src, uint32(pitch))
		dst = vm.Add32(dst, uint32(stride))
	}
	return runtime.StatusOK, nil
}

func intArg(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction, index int) (int, error) {
	value, err := arg(m, task, instruction, index)
	return int(value), err
}
