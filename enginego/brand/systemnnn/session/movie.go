package session

// 影片：引擎只负责"现在该播第几号影片、什么时候继续脚本"，
// 解码与呈现归 Flutter。路径按 spt/movielist.xtx 的条目在 movie/ 目录里解析；
// 找不到时按参考的"不播放影片"分支继续，绝不把脚本卡在 WaitMovie。

import (
	"os"

	"kizuna/enginego/brand/systemnnn/game"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/core"
)

// movieCycle 是一次影片请求的生命周期。
//
// serial 只在"新的一次请求"时递增：宿主用它区分同一文件的重新播放与
// 上一次请求的迟到回调，否则播完回调会被错认成当前影片。
type movieCycle struct {
	serial uint32
	path   string
	active bool
}

// movieNames 读取 movielist.xtx 的文件名列表（每两项：文件名、标题）。
// 列表可能很大，但只读一次并按号惰性使用。
func (s *Session) movieNames() []string {
	if s.movieList != nil {
		return s.movieList
	}
	s.movieList = []string{}
	text, err := nnnruntime.Read(s.dataRoot, "spt", "movielist.xtx", nil)
	if err != nil || text == "" {
		return s.movieList
	}
	cursor := 0
	for {
		name, ok := nnnruntime.NameToken(text, &cursor)
		if !ok {
			break
		}
		// 第二个 token 是标题；缺失说明列表被截断，丢弃这一项。
		if _, ok := nnnruntime.NameToken(text, &cursor); !ok {
			break
		}
		s.movieList = append(s.movieList, name)
	}
	return s.movieList
}

// moviePath 解析 1 基影片号的真实文件。
func (s *Session) moviePath(number uint) (string, bool) {
	names := s.movieNames()
	if number == 0 || number > uint(len(names)) {
		return "", false
	}
	return s.findMovie(names[number-1])
}

func movieFileAvailable(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= 2<<30
}

// settleMovie 在 Step 返回 WaitMovie 后决定"交给宿主播"还是"直接跳过"。
//
// 没有可播文件时连续调用 Step 会走参考的 resumeMovie 分支：清掉影片号、
// 继续执行影片后面的脚本。循环是因为跳过一部后可能马上又请求下一部。
func (s *Session) settleMovie(frame game.FrameState) game.FrameState {
	for frame.Wait == game.WaitMovie {
		path, ok := s.moviePath(frame.Movie)
		if !ok {
			frame = s.engine.Step(game.FrameTiming{}, game.DefaultInput())
			continue
		}
		s.movie.serial++
		s.movie.path = path
		s.movie.active = true
		break
	}
	return frame
}

// CurrentMovie 实现 core.MovieExposer。
func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.movie.active {
		return ""
	}
	return s.movie.path
}

// MovieSerial 实现 core.MovieExposer。
func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int(s.movie.serial)
}

// FinishMovie 实现 core.MovieFinisher：宿主播完/跳过影片后继续脚本。
func (s *Session) FinishMovie() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureOpen(); err != nil {
		return core.StepFaulted, err
	}
	s.movie.active = false
	s.movie.path = ""
	if s.panel != nil {
		s.step = core.StepAwaitSelect
		return s.step, nil
	}
	if s.startup.stage == nnnruntime.ModePrintMovie {
		s.enterStartup(s.startup.next)
		return s.step, nil
	}
	return s.stepLocked(s.input), nil
}

// MovieAudioGain 实现 core.MovieGainExposer。脚本影片没有独立的音量参数
// 暴露在帧状态里，保持满增益；宿主自己的音量设置仍会生效。
func (s *Session) MovieAudioGain() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine == nil {
		return 1
	}
	params := s.engine.Runtime().SnapshotEffectiveParameters()
	return parameterAudioGain(&params, nnnruntime.ParamMovieVolume, nnnruntime.ParamMovieSwitch)
}
