// SPDX-License-Identifier: MPL-2.0

package session

import (
	"os"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type movieState struct {
	path       string
	srcPath    string // 剥离前的源 .omv 路径（PicH/CodedH/时长探测用）
	serial     uint32
	skip       bool
	hasResult  bool
	x, y       int32 // PLAY 定位参数（缺省全屏）
	w, h       int32
	picH       int32
	codedH     int32
	durationMS uint32
	// 进度跟踪：宿主解码器经 UpdatePlaybackMovie 回告 positionMS/loops；
	// startedAt 是本地兜底时钟（宿主还没回告时用它估算播放位置）。
	startedAt     time.Time
	positionMS    uint32
	loops         uint32
	progressKnown bool
	// waitClock 是 PLAY_WAIT 的本地参考时钟兜底（见 movie_wait.go）。
	// 只承载“宿主不回执 movieDone 时按已知时长放行”的状态，不参与正常回执路径。
	waitClock movieWaitClock
}

var (
	_ core.MovieExposer          = (*Session)(nil)
	_ core.MovieFinisher         = (*Session)(nil)
	_ core.PlaybackMovieReporter = (*Session)(nil)
	_ core.MovieGainExposer      = (*Session)(nil)
)

func (h *hostBridge) movieCommand(op int32, args []vm.Value, returns bool) bool {
	switch op {
	case vm.ELM_MOV_PLAY, vm.ELM_MOV_PLAY_WAIT, vm.ELM_MOV_PLAY_WAIT_KEY:
		name := stringArg(args, 0)
		// 定位参数 x,y,w,h 按 Rust mov.rs 记录进 PlaybackMovie（宿主按矩形贴片）；
		// w/h<=0 回落全屏（Rust raw<=0 → screen 尺寸）。
		gx, gy := int32(intArg(args, 1)), int32(intArg(args, 2))
		gw, gh := int32(intArg(args, 3)), int32(intArg(args, 4))
		if gw <= 0 {
			gw = int32(h.s.info.Width)
		}
		if gh <= 0 {
			gh = int32(h.s.info.Height)
		}
		path, srcPath, err := h.s.movieFileSrc(name)
		if err != nil {
			// 没有宿主路径就不会有 OpMovieDone；同步假装播完并返回结果 0。
			// （ShiinaRio 的 VideoPlay 同理：stub-complete，避免 waitMovie
			// 永远悬挂；与 Rust mov.rs 记 note 后继续的路线一致。）
			core.Logf("siglus: MOV.PLAY %s: %v; stub-completing without entering wait", name, err)
			h.movie.path = ""
			h.movie.srcPath = ""
			h.movie.skip = false
			h.movie.hasResult = false
			h.movie.x, h.movie.y, h.movie.w, h.movie.h = gx, gy, gw, gh
			h.movie.picH, h.movie.codedH, h.movie.durationMS = 0, 0, 0
			h.movie.startedAt = time.Time{}
			h.movie.positionMS, h.movie.loops, h.movie.progressKnown = 0, 0, false
			if returns && op != vm.ELM_MOV_PLAY {
				h.StackPush(vm.IntValue(0))
			}
			return true
		}
		h.movie.serial = h.allocateMovieSerial()
		h.movie.path = path
		h.movie.srcPath = srcPath
		h.movie.x, h.movie.y, h.movie.w, h.movie.h = gx, gy, gw, gh
		h.movie.picH, h.movie.codedH, h.movie.durationMS = 0, 0, 0
		if probe, ok := h.s.probeOMV(srcPath); ok {
			h.movie.picH, h.movie.codedH, h.movie.durationMS = probe.picH, probe.codedH, probe.durationMS
		} else if d, ok := h.s.probeASFDuration(srcPath); ok {
			// ASF/WMV（KMMC 的 op.wmv）没有 OMV 包表，时长取自 ASF header 的
			// File Properties（play_duration - preroll），供参考时钟兜底。
			h.movie.durationMS = d
		}
		h.movie.skip = op == vm.ELM_MOV_PLAY_WAIT_KEY
		h.movie.hasResult = returns && op != vm.ELM_MOV_PLAY
		h.movie.startedAt = time.Now()
		h.movie.positionMS, h.movie.loops, h.movie.progressKnown = 0, 0, false
		if op == vm.ELM_MOV_PLAY {
			h.RequestProcBoundary(vm.ProcDisp)
		} else {
			h.waitKind = waitMovie
			h.blockGen++
			h.RequestProcBoundary(vm.ProcMovieWait)
		}
		return true
	case vm.ELM_MOV_STOP:
		if h.movie.path != "" {
			h.endMovie(0)
			h.RequestProcBoundary(vm.ProcDisp)
		}
		return true
	default:
		// 全仓 ELEMENT 表里 MOV 子操作只有 PLAY*/STOP（Rust mov_op 与
		// codes_gen 的 ELM_MOV_* 一致，没有 CHECK/GET_PLAY_POS）；其余按
		// Rust mov.rs 的 store_or_push_mov_prop 兜底。本函数签名不带 meta，
		// AlID 无从得知，合成一个读取形态的 meta（RetForm 按 returns 推断）。
		meta := vm.CallMeta{Element: []int32{vm.ELM_GLOBAL_MOV, op}, RetForm: int64(vm.FM_VOID)}
		if returns {
			meta.RetForm = int64(vm.FM_INT)
		}
		h.storeOrPushProp(uint32(vm.ELM_GLOBAL_MOV), op, meta, args)
		return true
	}
}

func (h *hostBridge) allocateMovieSerial() uint32 {
	if h.s.stage != nil {
		return h.s.stage.AllocateMovieSerial()
	}
	next := h.movie.serial + 1
	return max(1, next)
}

func (h *hostBridge) endMovie(result int64) {
	h.movie.path = ""
	h.movie.srcPath = ""
	h.movie.picH, h.movie.codedH, h.movie.durationMS = 0, 0, 0
	h.movie.startedAt = time.Time{}
	h.movie.positionMS, h.movie.loops, h.movie.progressKnown = 0, 0, false
	h.movie.waitClock = movieWaitClock{}
	if h.waitKind == waitMovie {
		h.waitKind = waitNone
		h.blockGen++
		if h.movie.hasResult {
			h.StackPush(vm.IntValue(result))
		}
	}
	h.movie.skip, h.movie.hasResult = false, false
}

func (s *Session) CurrentMovie() string {
	return s.PlaybackMovie().Path
}

func (s *Session) MovieSerial() int {
	return int(s.PlaybackMovie().Serial)
}

func (s *Session) PlaybackMovie() core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return core.PlaybackMovie{Gain: 1}
	}
	m := &s.host.movie
	return core.PlaybackMovie{
		Path: m.path, Serial: m.serial,
		// 全局影片无脚本级音量参：增益 = MOV 主控（ALL×MOV×onoff，见 foldedVolume）。
		Gain: s.host.foldedVolume(4, 1),
		X:    m.x, Y: m.y, W: m.w, H: m.h,
		KeySkip: m.skip, // 仅 PLAY_WAIT_KEY 可点跳（PLAY_WAIT 不可跳）
		PicH:    m.picH, CodedH: m.codedH,
	}
}

// MovieAudioGain 实现 core.MovieGainExposer。
func (s *Session) MovieAudioGain() float64 { return s.PlaybackMovie().Gain }

func (s *Session) UpdatePlaybackMovie(serial, positionMS, loops uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.host.movie.path == "" {
		return
	}
	// serial==0 表示宿主不知道序列号，按"当前影片"处理（与 FinishPlaybackMovie 同口径）。
	if serial != 0 && serial != s.host.movie.serial {
		return
	}
	s.host.movie.positionMS = positionMS
	s.host.movie.loops = loops
	s.host.movie.progressKnown = true
}

func (s *Session) FinishMovie() (core.Step, error) {
	return s.FinishPlaybackMovie(0)
}

// omvProbeInfo 是 .omv 源文件的播放探测（format.ProbeOMV 未落地时的会话侧等价）。
type omvProbeInfo struct {
	picH, codedH int32
	durationMS   uint32
}

// probeOMV 读 OMV 头 + 包表推时长/画面高（结果按源路径缓存）。
// PicH/CodedH 走 format.ProbeOMV 的 Theora 识别头探测：只读头部窗口
// （8MB）喂给它——识别头就在内嵌 Ogg 的首批包里，不必整读源文件；
// 时长以 OMVOpen 包表尾时间口径为准（探测失败再回落 ProbeOMV 的估算）。
func (s *Session) probeOMV(path string) (omvProbeInfo, bool) {
	if path == "" {
		return omvProbeInfo{}, false
	}
	if s.omvProbed != nil {
		if v, ok := s.omvProbed[path]; ok {
			return v, true
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return omvProbeInfo{}, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return omvProbeInfo{}, false
	}
	omv, err := format.OMVOpen(f, st.Size())
	if err != nil {
		return omvProbeInfo{}, false
	}
	info := omvProbeInfo{picH: int32(omv.Header.DisplayHeight), codedH: int32(omv.Header.DisplayHeight)}
	if headN := min(st.Size(), int64(8<<20)); headN > 0 {
		head := make([]byte, headN)
		if n, rerr := f.ReadAt(head, 0); rerr == nil || n > 0 {
			if probed, perr := format.ProbeOMV(head[:n]); perr == nil {
				info.picH, info.codedH = probed.PicH, probed.CodedH
				if info.picH <= 0 {
					info.picH = int32(omv.Header.DisplayHeight)
				}
				if info.codedH < info.picH {
					info.codedH = info.picH
				}
				if probed.DurationMS > 0 {
					info.durationMS = uint32(probed.DurationMS)
				}
			}
		}
	}
	if len(omv.Packets) > 0 {
		// 包表 FrameTimeStart/End 的单位是**毫秒**（KMMC 全部 35 个 OMV
		// 实测：30 帧 × 33.333ms 的尾包 end=1000，120 帧的 end=4000；
		// 微秒口径会小 1000 倍）。旧实现按微秒再除 1000，把 4s 的片子
		// 探成 4ms，导致 realTime 对象影片等待立刻到期、GET_MOVIE_SEEK_TIME
		// 取模也错。头里的 FrameTimeUS 才是微秒，两者不能混用。
		if end := omv.Packets[len(omv.Packets)-1].FrameTimeEnd; end > 0 {
			info.durationMS = uint32(end)
		}
	}
	if info.durationMS == 0 && omv.Header.FrameTimeUS > 0 {
		info.durationMS = uint32(uint64(len(omv.Packets)) * uint64(omv.Header.FrameTimeUS) / 1000)
	}
	if s.omvProbed == nil {
		s.omvProbed = make(map[string]omvProbeInfo, 8)
	}
	s.omvProbed[path] = info
	return info, true
}

// PlaybackSurfaceMovies 上报对象影片解码清单（kind 9 对象影片）。
// 舞台只给源 .omv 路径与 Gain=1：这里统一剥离为 .ogv（缓存）、补 PicH/CodedH
// 并覆写 MOV 主控增益。
func (s *Session) PlaybackSurfaceMovies() []core.PlaybackMovie {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == nil {
		return nil
	}
	var movies []core.PlaybackMovie
	for _, rt := range s.stageMovieTargets() {
		if rt == nil {
			continue
		}
		for _, m := range rt.SurfaceMovies() {
			if isOMVPath(m.Path) {
				srcPath := m.Path
				if probe, ok := s.probeOMV(srcPath); ok {
					m.PicH, m.CodedH = probe.picH, probe.codedH
					// 会话锁内回传时长（毫秒），让舞台时钟闭环能自算循环/结束。
					rt.SetMovieTotalMS(m.Serial, uint64(probe.durationMS))
				}
				if dest, ok := s.omvMaterialized[srcPath]; ok {
					m.Path = dest
				} else if dest, err := s.materializeOMV(srcPath); err == nil {
					if s.omvMaterialized == nil {
						s.omvMaterialized = make(map[string]string, 8)
					}
					s.omvMaterialized[srcPath] = dest
					m.Path = dest
				} else {
					core.Logf("siglus: surface movie %s materialize: %v", srcPath, err)
				}
			}
			if s.host != nil {
				m.Gain = s.host.foldedVolume(4, 1)
			}
			movies = append(movies, m)
		}
	}
	return movies
}

// stageMovieTargets 返回持有对象影片的舞台形态：主舞台，加上已 ALLOC 的
// EXCALL 独立舞台（EXCALL 场景也能创建 kind 9 对象影片）。
func (s *Session) stageMovieTargets() []*stage.Runtime {
	if s.excall != nil {
		return []*stage.Runtime{s.stage, s.excall}
	}
	return []*stage.Runtime{s.stage}
}

var _ core.PlaybackSurfaceMovieReporter = (*Session)(nil)

// SubmitMoviePixels 接收宿主解码器回提交的对象影片帧（RGBA）。
func (s *Session) SubmitMoviePixels(serial, position, loops uint32, width, height int, rgba []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stage == nil {
		return false
	}
	for _, rt := range s.stageMovieTargets() {
		if rt != nil && rt.SubmitMovieFrame(serial, position, loops, width, height, rgba) {
			return true
		}
	}
	return false
}

// beginObjectMovieWait 进入对象影片等待（舞台钩子回调，VM 步进内调用）。
// 源文件缺失（舞台 path 为空）时 stub 完成不进入等待，避免宿主永不回执死锁。
func (h *hostBridge) beginObjectMovieWait(stageIdx, objIdx int32, serial uint32, keySkip, returns bool) {
	found, path, realTime, loop := h.lookupSurfaceMovie(serial)
	if !found || path == "" {
		// 未进入等待：DispatchForm 会把舞台返回的 0 压栈（恰好一次）。
		return
	}
	h.movieObjWait.stage, h.movieObjWait.idx = stageIdx, objIdx
	h.movieObjWait.serial = serial
	h.movieObjWait.keySkip = keySkip
	h.movieObjWait.returns = returns
	h.movieObjWait.active = true
	h.movieObjWait.realTime = realTime
	h.movieObjWait.loop = loop
	h.movieObjWait.startedAt = time.Now()
	h.movieObjWait.durationMS = 0
	if probe, ok := h.s.probeOMV(path); ok {
		h.movieObjWait.durationMS = probe.durationMS
		// 会话锁内把已修单位的 OMV 时长回传舞台，供 TickMovies 的
		// 游戏/真实时钟闭环判循环/结束（见 stage/movieobj.go）。
		for _, rt := range h.s.stageMovieTargets() {
			if rt != nil {
				rt.SetMovieTotalMS(serial, uint64(probe.durationMS))
			}
		}
	}
	h.waitKind = waitMovieObject
	h.blockGen++
	h.RequestProcBoundary(vm.ProcMovieWait)
}

// lookupSurfaceMovie 按 serial 在舞台快照里找对象影片（路径/realTime/loop）。
func (h *hostBridge) lookupSurfaceMovie(serial uint32) (bool, string, bool, bool) {
	if h.s == nil || h.s.stage == nil {
		return false, "", false, false
	}
	var found *stage.PictureSnapshot
	var walk func(o *stage.PictureSnapshot)
	walk = func(o *stage.PictureSnapshot) {
		if o == nil || found != nil {
			return
		}
		if o.Movie != nil && o.Movie.Serial == serial {
			found = o
			return
		}
		for i := range o.Children {
			walk(&o.Children[i])
		}
	}
	walkList := func(list []stage.PictureSnapshot) {
		for i := range list {
			walk(&list[i])
		}
	}
	for _, rt := range h.s.stageMovieTargets() {
		if rt == nil {
			continue
		}
		snap := rt.Snapshot()
		for _, l := range snap.Lists {
			walkList(l.Objects)
		}
		for _, l := range snap.Mwnds {
			for _, item := range l.Items {
				walk(item.Object)
				walkList(item.Buttons)
				walkList(item.Faces)
				walkList(item.Objects)
			}
		}
		for _, l := range snap.Btnsels {
			for _, item := range l.Items {
				walkList(item.Objects)
				walkList(item.Generated)
			}
		}
		if found != nil {
			break
		}
	}
	if found == nil || found.Movie == nil {
		return false, "", false, false
	}
	return true, found.Movie.Path, found.Movie.RealTime, found.Movie.Loop
}

// tickMovieObjectRealTime realTime 影片按墙钟到期（游戏时钟停摆时也能结束等待）。
func (h *hostBridge) tickMovieObjectRealTime(now time.Time) {
	w := &h.movieObjWait
	if h.waitKind != waitMovieObject || !w.active || !w.realTime || w.loop || w.durationMS == 0 || w.startedAt.IsZero() {
		return
	}
	if now.Sub(w.startedAt).Milliseconds() < int64(w.durationMS) {
		return
	}
	for _, rt := range h.s.stageMovieTargets() {
		if rt != nil && rt.FinishMovie(w.serial) {
			return // 舞台结束钩子已解除等待
		}
	}
	h.endObjectMovieWait(0)
}

// interceptMovieSeekTime 拦 GET_MOVIE_SEEK_TIME：快照定位对象 → timer % 探测时长。
func (h *hostBridge) interceptMovieSeekTime(chain []int32) bool {
	if len(chain) == 0 || chain[len(chain)-1] != vm.ELM_OBJECT_GET_MOVIE_SEEK_TIME || h.s == nil || h.s.stage == nil {
		return false
	}
	stageIdx, objIdx, ok := parseObjectRootTarget(chain)
	if !ok {
		return false
	}
	rt := h.s.stageForChain(chain)
	if rt == nil {
		return false
	}
	snap := rt.Snapshot()
	if int(stageIdx) < 0 || int(stageIdx) >= len(snap.Lists) {
		return false
	}
	objs := snap.Lists[stageIdx].Objects
	if int(objIdx) < 0 || int(objIdx) >= len(objs) {
		return false
	}
	mv := objs[objIdx].Movie
	if mv == nil {
		h.StackPush(vm.IntValue(0))
		return true
	}
	var pos int64
	if probe, ok := h.s.probeOMV(mv.Path); ok && probe.durationMS > 0 {
		pos = int64(mv.TimerMS % probe.durationMS)
	}
	h.StackPush(vm.IntValue(pos))
	return true
}

// parseObjectRootTarget 解析根对象链的 (stage, idx)（别名与规范两形）。
func parseObjectRootTarget(chain []int32) (int32, int32, bool) {
	stageIdx := int32(1) // FRONT
	rest := chain
	switch chain[0] {
	case vm.ELM_GLOBAL_BACK:
		stageIdx, rest = 0, chain[1:]
	case vm.ELM_GLOBAL_FRONT:
		stageIdx, rest = 1, chain[1:]
	case vm.ELM_GLOBAL_NEXT:
		stageIdx, rest = 2, chain[1:]
	case vm.ELM_GLOBAL_STAGE, vm.FM_STAGELIST, excallStageChainHead():
		if len(chain) < 3 || chain[1] != vm.ElmArray {
			return 0, 0, false
		}
		stageIdx, rest = chain[2], chain[3:]
	default:
		return 0, 0, false
	}
	if len(rest) != 4 || rest[0] != vm.ELM_STAGE_OBJECT || rest[1] != vm.ElmArray {
		return 0, 0, false
	}
	return stageIdx, rest[2], true
}

func (h *hostBridge) endObjectMovieWait(result int64) {
	if h.waitKind == waitMovieObject {
		h.waitKind = waitNone
		h.blockGen++
		if h.movieObjWait.returns {
			h.StackPush(vm.IntValue(result))
		}
	}
	h.movieObjWait.active = false
	h.movieObjWait.returns = false
	h.scriptNeedsPump = true
}

// onObjectMovieFinished 是舞台 TickMovies/FinishMovie 的结束回调：
// 等待的正是该序列时解除等待（结果 0）。
func (h *hostBridge) onObjectMovieFinished(serial uint32) {
	if h.movieObjWait.active && h.movieObjWait.serial == serial {
		h.endObjectMovieWait(0)
	}
}

func (s *Session) FinishPlaybackMovie(serial uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.host == nil {
		return core.StepFaulted, errNotOpen
	}
	// 对象表面影片先行：命中则结束该对象影片（等待经钩子解除）。
	if serial != 0 && s.stage != nil {
		finished := false
		for _, rt := range s.stageMovieTargets() {
			if rt != nil && rt.FinishMovie(serial) {
				finished = true
				break
			}
		}
		if finished {
			if s.host.movieObjWait.active && s.host.movieObjWait.serial == serial {
				s.host.endObjectMovieWait(0)
			}
			return s.pump(), nil
		}
	}
	movie := &s.host.movie
	if movie.path == "" || (serial != 0 && serial != movie.serial) {
		return s.step, nil
	}
	waiting := s.host.waitKind == waitMovie
	s.host.endMovie(0)
	if waiting {
		return s.pump(), nil
	}
	return s.step, nil
}
