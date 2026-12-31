// AVG32 影片的时钟、循环与脚本等待均由运行时控制。Cinepak AVI 直接
// 渲染到 PDT，其他格式仍可通过会话协议交给设备播放器。
package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"kizuna/enginego/brand/avg32/movie"
	"kizuna/enginego/brand/avg32/pdtmgr"
	"kizuna/enginego/brand/avg32/resource"
)

type moviePlayer struct {
	Path    string
	Rect    pdtmgr.Rect
	Looped  bool
	KeySkip bool
	Serial  int32
	Active  bool

	native    *movie.Movie
	decoder   movie.CinepakDecoder
	nextFrame int
	due       uint64
}

func (m *moviePlayer) tryCinepak(sys *System) {
	if !strings.EqualFold(filepath.Ext(m.Path), ".AVI") {
		return
	}
	data, err := os.ReadFile(m.Path)
	if err != nil {
		return
	}
	avi, err := movie.Parse(data)
	if err != nil || !strings.EqualFold(avi.VideoCodec, "cvid") || len(avi.VideoFrames) == 0 || avi.ExternalAudio {
		return
	}
	m.native = avi
	if err := m.showNext(sys.Gfx); err != nil {
		sys.Warn("movie Cinepak: " + err.Error())
		m.native = nil
		return
	}
	m.due = sys.Now()*1000 + uint64(avi.FrameInterval/time.Microsecond)
	if audio := avi.Audio; audio != nil {
		if err := sys.Sound.MoviePlayPCM(audio.SampleRate, audio.Channels, audio.BitsPerSample, audio.PCM); err != nil {
			sys.Warn("movie PCM: " + err.Error())
		}
	}
}

func (m *moviePlayer) Tick(gfx *pdtmgr.PdtManager, now uint64) error {
	if m.native == nil || !m.Active || now*1000 < m.due {
		return nil
	}
	if err := m.showNext(gfx); err != nil {
		return err
	}
	interval := uint64(m.native.FrameInterval / time.Microsecond)
	m.due += interval
	if m.due < now*1000 {
		m.due = now*1000 + interval
	}
	return nil
}

func (m *moviePlayer) showNext(gfx *pdtmgr.PdtManager) error {
	if m.nextFrame >= len(m.native.VideoFrames) {
		if !m.Looped {
			m.Stop()
			return nil
		}
		m.nextFrame = 0
		m.decoder = movie.CinepakDecoder{}
	}
	frame, err := m.decoder.Decode(m.native.VideoFrames[m.nextFrame])
	if err != nil {
		return err
	}
	source := pdtmgr.NewRect(0, 0, int32(frame.Width)-1, int32(frame.Height)-1)
	gfx.StretchFrom(frame, source, m.Rect, 0)
	m.nextFrame++
	return nil
}

func (m *moviePlayer) Stop() { m.Active = false }

// resolveMoviePath 找到影片文件并返回宿主可播放的绝对路径。
//
// 封包内的影片必须先解出来写到媒体目录:宿主只接受文件路径,不能读 PACL。
// 散盘文件直接用原路径,避免每次播放都复制几十 MB。
func (s *Scenario) resolveMoviePath(sys *System, name string) (string, bool) {
	if loose, err := sys.Game.Resources.LoosePath("AVI", name); err == nil {
		return absolutePath(loose), true
	}
	assetName := resource.WithExtension(name, "AVI")
	if bytes, err := sys.Game.Resources.Read("AVI", name); err == nil {
		path, err := writeMedia(sys.MediaDir, assetName, bytes)
		if err == nil {
			return path, true
		}
		return "", false
	}
	directory := sys.Ini().MovDir
	if path := findFile(sys.Game.Root, directory, assetName); path != "" {
		return absolutePath(path), true
	}
	return "", false
}

// writeMedia 把数据写到媒体目录(会话缓存的 media 子目录)。
func writeMedia(dir, name string, bytes []byte) (string, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	safe := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			safe = append(safe, c)
		} else {
			safe = append(safe, '_')
		}
	}
	path := filepath.Join(dir, "avg32-movie-"+string(safe))
	if err := os.WriteFile(path, bytes, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// absolutePath 把相对路径转成绝对路径(宿主进程的当前目录未必是游戏目录)。
func absolutePath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}

// CurrentMovie 返回当前待播影片(供 session 的影片协议读取)。
func (s *Scenario) CurrentMovie() (path string, rect pdtmgr.Rect, looped bool, serial int32, ok bool) {
	if s.Movie == nil || !s.Movie.Active || s.Movie.native != nil {
		return "", pdtmgr.Rect{}, false, 0, false
	}
	return s.Movie.Path, s.Movie.Rect, s.Movie.Looped, s.Movie.Serial, true
}

// MovieKeySkip 报告当前影片能否被点击跳过。
func (s *Scenario) MovieKeySkip() bool {
	return s.Movie != nil && s.Movie.KeySkip
}

// FinishMovie 由宿主在影片播完后调用,继续等待中的脚本。
func (s *Scenario) FinishMovie() {
	if s.Movie != nil {
		s.Movie.Active = false
		s.Movie = nil
	}
	if s.soundWait >= 0x52 && s.soundWait <= 0x55 {
		s.soundWait = 0
		s.cmd = 0
	}
}
