// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"os"
	"strings"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// 对象影片（kind 9，Rust ObjectMovieState + forms/stage.rs 的 CREATE_MOVIE*
// 家族移植）。对象影片是 OMV-only（原版 tnm_find_omv），宿主解码器经
// PlaybackSurfaceMovieReporter 拿到清单、回提交帧（SubmitMovieFrame），
// 舞台把帧光栅进对象自己的 picture（稳定纹理 id、每帧 rev++，与 E-mote
// 烘焙帧同机制），两条呈现路径都直接能画，不需要 wire 扩展。
// 全局 MOV（定位影片）继续走全屏通道（见 session/movie.go 的降级说明）。

type movieObjectState struct {
	serial   uint32
	path     string
	loop     bool
	autoFree bool
	realTime bool
	paused   bool
	playing  bool

	timerMS    uint64
	totalMS    uint64 // OMV 时长（毫秒），由会话探测后经 SetMovieTotalMS 回传；0=未知
	positionMS uint32
	loops      uint32
	startMS    uint32
	width      int32
	height     int32
	// lastTick 是 realTime 影片的墙钟基准（Rust ObjectMovieState::last_tick）。
	// 每帧刷新，暂停期间不累积，恢复时不会一次性补播暂停时长。
	lastTick time.Time

	justFinished bool
	justLooped   bool
	seeked       bool

	pic   *picture
	spare *picture
}

// SetMovieWaitHook 注册 CREATE_MOVIE_WAIT/WAIT_MOVIE 的会话等待入口。
func (r *Runtime) SetMovieWaitHook(hook func(stageIdx, objIdx int32, serial uint32, keySkip, returns bool)) {
	r.movieWaitHook = hook
}

// SetMovieFinishHook 注册对象影片结束回调（会话解除等待用）。
func (r *Runtime) SetMovieFinishHook(hook func(serial uint32)) {
	r.movieFinishHook = hook
}

// SetMovieTotalMS 由会话在持有会话锁时把探测到的 OMV 时长（毫秒）回传给
// 舞台，供 TickMovies 的循环/结束闭环使用。serial 是影片创建/seek 时的
// 序列号；找不到（已 autoFree 或 serial 已变）返回 false。
func (r *Runtime) SetMovieTotalMS(serial uint32, totalMS uint64) bool {
	if serial == 0 {
		return false
	}
	return r.findMovieObject(serial, func(o *object, m *movieObjectState) bool {
		m.totalMS = totalMS
		return true
	})
}

func namedMovieArg(args []vm.Value, id int32, def int64) int64 {
	for _, a := range args {
		if a.Kind == vm.VNamed && a.Name == id {
			if n, ok := a.AsI64(); ok {
				return n
			}
		}
	}
	return def
}

// resolveOMVPath 定位对象影片文件（OMV-only：根/omv/movie/dat 四处找，
// 无扩展名补 .omv）。返回绝对路径，找不到返回空。
func (r *Runtime) resolveOMVPath(file string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(file), "\\", "/")
	if norm == "" {
		return ""
	}
	var candidates []string
	add := func(rel string) {
		candidates = append(candidates, rel)
		if !strings.Contains(rel, ".omv") {
			candidates = append(candidates, rel+".omv")
		}
	}
	add(norm)
	for _, sub := range []string{"omv", "movie", "dat"} {
		add(sub + "/" + norm)
	}
	roots := append([]string{r.store.gameDir}, r.store.roots...)
	seen := make(map[string]bool)
	for _, root := range roots {
		for _, cand := range candidates {
			if seen[cand+"|"+root] {
				continue
			}
			seen[cand+"|"+root] = true
			if f := resource.CaseFile(root, cand); f != "" {
				return f
			}
		}
	}
	return ""
}

func probeOMVSize(path string) (int32, int32) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	hdr, err := format.OMVReadHeader(f)
	if err != nil {
		return 0, 0
	}
	return int32(hdr.DisplayWidth), int32(hdr.DisplayHeight)
}

// createMovieObject 处理 CREATE_MOVIE[_LOOP|_WAIT|_WAIT_KEY]。
func (r *Runtime) createMovieObject(o *object, stageIdx, objIdx int32, op int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	file, _ := stringArg(args, 0)
	resetKeepChildren(o)
	o.kind = 9
	o.file = file
	loop := op == vm.ELM_OBJECT_CREATE_MOVIE_LOOP
	waitKey := op == vm.ELM_OBJECT_CREATE_MOVIE_WAIT_KEY
	wait := waitKey || op == vm.ELM_OBJECT_CREATE_MOVIE_WAIT
	autoFree := namedMovieArg(args, 0, 1) != 0
	realTime := namedMovieArg(args, 1, 1) != 0
	readyOnly := namedMovieArg(args, 2, 0) != 0
	// disp/x/y：al_id>=1 取位置参数 1，>=2 取 2/3（Rust create_args 同序）。
	if overload >= 1 {
		o.disp = intArg(args, 1)
	} else if len(args) >= 2 {
		if _, named := args[1].AsI64(); named {
			o.disp = intArg(args, 1)
		}
	}
	if overload >= 2 {
		o.x, o.y = intArg(args, 2), intArg(args, 3)
	}
	path := r.resolveOMVPath(file)
	w, h := int32(0), int32(0)
	if path != "" {
		w, h = probeOMVSize(path)
	}
	m := &movieObjectState{
		serial:   r.nextMovieSerialLocked(),
		path:     path,
		loop:     loop,
		autoFree: autoFree,
		realTime: realTime,
		paused:   readyOnly,
		playing:  !readyOnly,
		width:    w,
		height:   h,
		lastTick: time.Now(),
	}
	// 稳定的 1x1 空纹理占位：首帧提交前对象不可见（alpha 全 0），
	// 提交后按 E-mote 的 spare 交换填充（id 稳定、rev 递增）。
	m.pic = r.store.newPicture(format.G00Frame{Width: 1, Height: 1, OriginalWidth: 1, OriginalHeight: 1, Pixels: []byte{0, 0, 0, 0}})
	o.movie = m
	o.picture = m.pic
	r.revision++
	if wait && o.movie != nil && o.movie.playing && r.movieWaitHook != nil {
		r.movieWaitHook(stageIdx, objIdx, m.serial, waitKey, waitKey && retForm != int64(vm.FM_VOID))
	}
	return vm.IntValue(0), true
}

// movieOp 处理暂停/继续/跳转/查询/等待/循环/自动释放（对象必须是影片对象）。
func (r *Runtime) movieOp(o *object, stageIdx, objIdx int32, op int32, retForm int64, args []vm.Value) (vm.Value, bool) {
	m := o.movie
	if m == nil {
		return vm.IntValue(0), true
	}
	switch op {
	case vm.ELM_OBJECT_PAUSE_MOVIE:
		m.paused = true
	case vm.ELM_OBJECT_RESUME_MOVIE:
		m.paused = false
		m.playing = true
	case vm.ELM_OBJECT_SEEK_MOVIE:
		t := intArg(args, 0)
		if t < 0 {
			t = 0
		}
		m.timerMS = uint64(t)
		m.seeked = true
		m.startMS = uint32(t)
		m.serial = r.nextMovieSerialLocked()
		// Rust seek_movie 重置 last_tick：seek 后的第一帧不该把seek前
		// 的墙钟间隔算进去。
		m.lastTick = time.Now()
		r.revision++
	case vm.ELM_OBJECT_GET_MOVIE_SEEK_TIME:
		if m.totalMS > 0 {
			return vm.IntValue(int64(m.timerMS % m.totalMS)), true
		}
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_CHECK_MOVIE:
		return vm.IntValue(boolToInt(m.playing)), true
	case vm.ELM_OBJECT_WAIT_MOVIE:
		if m.playing && r.movieWaitHook != nil {
			r.movieWaitHook(stageIdx, objIdx, m.serial, false, false)
		}
	case vm.ELM_OBJECT_WAIT_MOVIE_KEY:
		if m.playing {
			if r.movieWaitHook != nil {
				r.movieWaitHook(stageIdx, objIdx, m.serial, true, retForm != int64(vm.FM_VOID))
			}
			return vm.IntValue(0), true
		}
		return vm.IntValue(0), true
	case vm.ELM_OBJECT_END_MOVIE_LOOP:
		m.loop = false
	case vm.ELM_OBJECT_SET_MOVIE_AUTO_FREE:
		m.autoFree = intArg(args, 0) != 0
	}
	r.revision++
	return vm.IntValue(0), true
}

// SurfaceMovies 枚举当前所有对象影片（供 session 上报解码清单）。
func (r *Runtime) SurfaceMovies() []core.PlaybackMovie {
	var out []core.PlaybackMovie
	for st := range r.lists {
		var walk func(o *object)
		walk = func(o *object) {
			if o == nil {
				return
			}
			if o.movie != nil && o.movie.path != "" && (o.movie.playing || o.movie.paused) {
				m := o.movie
				out = append(out, core.PlaybackMovie{
					Path: m.path, Serial: m.serial, StartMS: m.startMS,
					Paused: m.paused, Loop: m.loop, Gain: 1,
				})
			}
			for _, ch := range o.children {
				walk(ch)
			}
		}
		for _, o := range r.lists[st].objects {
			walk(o)
		}
		for _, m := range r.mwnds[st].items {
			if m == nil {
				continue
			}
			walk(&m.object)
			for _, o := range m.buttonList {
				walk(o)
			}
			for _, o := range m.faceList {
				walk(o)
			}
			for _, o := range m.objectList {
				walk(o)
			}
		}
		for _, item := range r.btnsels[st] {
			if item == nil {
				continue
			}
			for _, o := range item.objects {
				walk(o)
			}
			for _, o := range item.generated {
				walk(o)
			}
		}
	}
	return out
}

func (r *Runtime) findMovieObject(serial uint32, fn func(o *object, m *movieObjectState) bool) bool {
	found := false
	var walk func(o *object) bool
	walk = func(o *object) bool {
		if o == nil {
			return false
		}
		if o.movie != nil && o.movie.serial == serial {
			return fn(o, o.movie)
		}
		for _, ch := range o.children {
			if walk(ch) {
				return true
			}
		}
		return false
	}
	for st := range r.lists {
		for _, o := range r.lists[st].objects {
			if walk(o) {
				found = true
				return found
			}
		}
		for _, m := range r.mwnds[st].items {
			if m == nil {
				continue
			}
			if walk(&m.object) {
				return true
			}
			for _, o := range m.buttonList {
				if walk(o) {
					return true
				}
			}
			for _, o := range m.faceList {
				if walk(o) {
					return true
				}
			}
			for _, o := range m.objectList {
				if walk(o) {
					return true
				}
			}
		}
		for _, item := range r.btnsels[st] {
			if item == nil {
				continue
			}
			for _, o := range item.objects {
				if walk(o) {
					return true
				}
			}
			for _, o := range item.generated {
				if walk(o) {
					return true
				}
			}
		}
	}
	return found
}

// SubmitMovieFrame 接收宿主解码器提交的 RGBA 帧：填进对象纹理（稳定 id、
// rev++），并以宿主位置为时钟真值（timer 直接取 positionMS）。
func (r *Runtime) SubmitMovieFrame(serial uint32, positionMS, loops uint32, width, height int, rgba []byte) bool {
	if width <= 0 || height <= 0 || len(rgba) != width*height*4 {
		return false
	}
	return r.findMovieObject(serial, func(o *object, m *movieObjectState) bool {
		next := m.spare
		need := width * height * 4
		if next == nil || len(next.Pixels) != need {
			next = &picture{G00Frame: format.G00Frame{Pixels: make([]byte, need)}}
		}
		next.id = m.pic.id
		next.rev = m.pic.rev + 1
		if next.rev == 0 {
			next.rev = 1
		}
		for i := 0; i < need; i += 4 {
			next.Pixels[i], next.Pixels[i+1], next.Pixels[i+2], next.Pixels[i+3] =
				rgba[i+2], rgba[i+1], rgba[i], rgba[i+3]
		}
		next.Width, next.Height = width, height
		next.OriginalWidth, next.OriginalHeight = width, height
		m.spare, m.pic = m.pic, next
		o.picture = next
		o.album = nil
		m.width, m.height = int32(width), int32(height)
		// 宿主位置只用于渲染/快照（positionMS/loops）。timerMS 归引擎
		// 时钟（TickMovies + totalMS）所有，避免游戏时钟停摆/skip 加速时
		// 被宿主实时位置顶掉；结束仍由引擎到点或宿主 FinishMovie 去重触发。
		m.positionMS = positionMS
		m.loops = loops
		r.revision++
		return true
	})
}

// FinishMovie 标记指定序列影片结束（宿主解码器播完回报）：
// autoFree 时释放对象，否则只停播保留末帧。返回是否命中。
//
// 去重：TickMovies 的时钟闭环可能先一步结束同一序列。此时只认命中，
// 不再重复释放/回调，避免会话侧收到两次结束（脚本多推一句）。
func (r *Runtime) FinishMovie(serial uint32) bool {
	hit, finishedNow := false, false
	r.findMovieObject(serial, func(o *object, m *movieObjectState) bool {
		hit = true
		if !m.playing {
			return true
		}
		m.playing = false
		m.justFinished = true
		finishedNow = true
		if m.autoFree {
			o.movie = nil
			o.picture = nil
			o.kind = 0
			o.file = ""
		}
		r.revision++
		return true
	})
	if finishedNow && r.movieFinishHook != nil {
		r.movieFinishHook(serial)
	}
	return hit
}

// MovieFinished 报告序列影片是否已结束（等待轮询用）。
func (r *Runtime) MovieFinished(serial uint32) bool {
	finished := false
	r.findMovieObject(serial, func(o *object, m *movieObjectState) bool {
		finished = !m.playing && m.justFinished
		return true
	})
	return finished
}

// TickMovies 按游戏/真实时钟推进影片计时（session 每帧调用）。
//
// 与 Rust ObjectMovieState::tick 同口径：
//   - real_time_flag 用墙钟增量，否则用游戏时钟增量；
//   - total_ms>0 时到点取模循环，非循环则结束（just_finished）；
//   - 结束只走一次：playing 已假时不再回调（宿主 FinishMovie 去重）。
//
// 时钟归引擎所有：宿主帧只更新 position/loops 供渲染与快照，不改 timerMS，
// 否则游戏时钟停摆/加速（skip 32×）时会被宿主实时位置顶掉。
func (r *Runtime) TickMovies() {
	nowGame := r.ganClock.game
	gameDelta := nowGame - r.movieClock
	r.movieClock = nowGame
	now := time.Now()
	var tickObj func(o *object)
	tickObj = func(o *object) {
		if o == nil {
			return
		}
		if m := o.movie; m != nil {
			delta := gameDelta
			if m.realTime {
				if m.lastTick.IsZero() {
					delta = 0
				} else {
					delta = now.Sub(m.lastTick).Milliseconds()
				}
			}
			// 每帧刷新墙钟基准（含暂停）：暂停期间不累积，恢复时不补播。
			m.lastTick = now
			if m.playing && !m.paused && delta > 0 {
				m.timerMS += uint64(delta)
				if m.totalMS > 0 && m.timerMS >= m.totalMS {
					if m.loop {
						m.timerMS %= m.totalMS
						m.justLooped = true
					} else {
						m.playing = false
						m.justFinished = true
						serial := m.serial
						if m.autoFree {
							o.movie = nil
							o.picture = nil
							o.kind = 0
							o.file = ""
						}
						r.revision++
						if r.movieFinishHook != nil {
							r.movieFinishHook(serial)
						}
					}
				}
			}
		}
		for _, ch := range o.children {
			tickObj(ch)
		}
	}
	for st := range r.lists {
		for _, o := range r.lists[st].objects {
			tickObj(o)
		}
		for _, m := range r.mwnds[st].items {
			if m == nil {
				continue
			}
			tickObj(&m.object)
			for _, o := range m.buttonList {
				tickObj(o)
			}
			for _, o := range m.faceList {
				tickObj(o)
			}
			for _, o := range m.objectList {
				tickObj(o)
			}
		}
		for _, item := range r.btnsels[st] {
			if item == nil {
				continue
			}
			for _, o := range item.objects {
				tickObj(o)
			}
			for _, o := range item.generated {
				tickObj(o)
			}
		}
	}
}

func (r *Runtime) nextMovieSerialLocked() uint32 {
	r.store.movieSerial++
	if r.store.movieSerial == 0 {
		r.store.movieSerial = 1
	}
	return r.store.movieSerial
}

// AllocateMovieSerial shares one decoder ID namespace with fullscreen MOV.
// The session lock also protects the stage, including its EXCALL instance.
func (r *Runtime) AllocateMovieSerial() uint32 {
	return r.nextMovieSerialLocked()
}
