package session

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/vfs"
	"kizuna/enginego/core"
)

// 全屏影片（MOVIE 族）的会话侧流程。
//
// rt 只持有内核状态（FILE/PLAY/VOLUME/几何与 MOVIEINFO 查询）；解码与呈现
// 归宿主。宿主要打开的是**真实文件**，而脚本给的是包内名
// （`pac/op_movie.mpg`、`movie/op`），封包里没有可直接打开的文件路径。
// 这里把同一份字节按内容哈希物化到缓存目录，再把绝对路径交给宿主。
//
// 序号语义（宿主 MovieLayer 依赖，见 player_notifier.finishMovie）：
//   - 每次**新的**影片请求（从"没有影片"进入"有影片"，或上一部已经
//     FinishMovie）序号 +1；宿主据此判断"是不是新的一条"，也不会把上一次
//     影片的迟到回调（dispose/解码线程收尾）记到新影片上；
//   - 同一请求在播放期间序号恒定（宿主每帧轮询 current_movie 会读回同一个
//     值，路径与序号都没变 = "这一部已经在播"）；
//   - FinishMovie 关闭当前周期。内核清播放位（官方 [0x801760] 由播放器
//     结束事件清 0），脚本里 `MOVIEINFO[PLAY]` 的轮询才能读回 0 并退出。

// movieCycle 是一次影片请求的会话周期。
type movieCycle struct {
	serial int
	// raw 是脚本给的包内名（区分"是不是同一次请求"）。
	raw string
	// path 是交给宿主的可播路径（物化失败时保留原始名字，让宿主显式报错，
	// 不要伪造一个不存在的路径）。
	path string
	// open 表示当前周期仍在播；FinishMovie 或内核离开影片模式时清掉。
	open bool
}

// begin 推进周期状态并返回 (序号, 是否为新周期)。
//
// raw 为空 = 内核当前没有影片（MOVIEEND 或 FILE 装载失败）：关闭周期并返回
// (0,false)。同一 raw 且周期仍开着时原样返回缓存序号，绝不重复换号 ——
// 宿主每帧轮询 current_movie 读到的必须是同一条。
func (c *movieCycle) begin(raw []byte) (int, bool) {
	name := string(raw)
	if name == "" {
		c.finish()
		return 0, false
	}
	if c.open && c.raw == name {
		return c.serial, false
	}
	// 新请求：换片，或同一部影片播完后脚本重新请求。序号必须单调 +1：
	// 宿主用序号判重，恒定序号会把"重播同一部影片"当成上一次的回调。
	c.serial++
	c.open = true
	c.raw = name
	c.path = ""
	return c.serial, true
}

// resolve 返回 (序号, 可播路径)。materialize 只在新周期或路径还没算出来时
// 调用一次；失败时保留原始名字。
func (c *movieCycle) resolve(raw []byte, materialize func([]byte) string) (int, string) {
	serial, fresh := c.begin(raw)
	if serial == 0 {
		return 0, ""
	}
	if fresh || c.path == "" {
		c.path = materialize(raw)
		if c.path == "" {
			// 物化失败：交原始包内名。宿主打不开会走它自己的失败兜底
			// （错误停留后调用 movieDone），脚本不会卡在永远等不到的回调上。
			c.path = string(raw)
		}
	}
	return c.serial, c.path
}

// finish 关闭当前周期（保留序号，下一次请求会 +1）。
func (c *movieCycle) finish() {
	c.open = false
	c.raw = ""
	c.path = ""
}

// movieMaterializer 把封包/散盘里的影片字节落成宿主可打开的绝对路径。
//
// 与声音物化（rt/sound_materialize.go）同一思路，但这里是**会话侧**：
// 影片只在宿主轮询 current_movie 的瞬间被物化一次，按内容哈希命名保证
// 不同作品的同名影片（`op.mpg`）共用缓存目录时不会互相顶掉；扩展名取自
// 脚本给的文件名（或按容器头补一个），因为部分平台解码器按扩展名选入口。
type movieMaterializer struct {
	dir      string
	resolved map[string]string // 包内名 → 已落盘路径
	failed   map[string]bool   // 确认物化失败的包内名（候选全不存在/写盘失败）
}

// movieMaterializeCacheCap 限制缓存表大小（病态脚本可能反复请求不存在的影片）。
const movieMaterializeCacheCap = 64

func newMovieMaterializer(dir string) *movieMaterializer {
	// 宿主的 File(path) 以进程工作目录为基准：缓存目录即便是相对路径
	// （宿主传进来的 cacheDir）也要先收口成绝对路径，否则物化结果对宿主
	// 而言可能是另一个文件。
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return &movieMaterializer{
		dir:      dir,
		resolved: map[string]string{},
		failed:   map[string]bool{},
	}
}

// materialize 把一个包内影片名落成宿主可打开的绝对路径。
//
// 返回空串 = 无法物化（资产不存在 / 写盘失败）。load 与内核的资产读取
// 同一口径（候选扩展名序见 movieCandidates），保证"引擎判定存在的影片"
// 与"宿主打开的文件"是同一份字节。
func (m *movieMaterializer) materialize(raw []byte, load func([]byte) ([]byte, bool)) string {
	name := string(raw)
	if path, ok := m.resolved[name]; ok {
		return path
	}
	if m.failed[name] {
		return ""
	}
	data, ok := load(raw)
	if !ok || len(data) == 0 {
		m.markFailed(name)
		return ""
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		m.markFailed(name)
		return ""
	}
	dst := filepath.Join(m.dir, movieCacheName(raw, data))
	// 内容哈希 ⇒ 同名必同内容；已存在且大小一致时直接复用，避免重播时
	// 把几百 MB 影片再写一遍。
	if st, err := os.Stat(dst); err == nil && st.Size() == int64(len(data)) {
		m.remember(name, dst)
		return dst
	}
	// 原子写入：先写 .tmp 再 rename，读取方永远看不到半写文件。
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		m.markFailed(name)
		return ""
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		m.markFailed(name)
		return ""
	}
	m.remember(name, dst)
	return dst
}

func (m *movieMaterializer) remember(name, path string) {
	if len(m.resolved) >= movieMaterializeCacheCap {
		m.resolved = map[string]string{}
	}
	m.resolved[name] = path
}

func (m *movieMaterializer) markFailed(name string) {
	if len(m.failed) >= movieMaterializeCacheCap {
		m.failed = map[string]bool{}
	}
	m.failed[name] = true
}

// movieCacheName 是物化文件名：内容哈希（96 bit）+ 扩展名。
func movieCacheName(raw []byte, data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12]) + movieExt(raw, data)
}

// movieExt 选物化文件的扩展名。
//
// 优先沿用脚本给的名字（引擎实际装载的就是它）；名字没带扩展名时按容器头
// 补一个 —— 平台解码器（fvp/MediaCodec）常按扩展名挑入口，无扩展名的
// 临时文件会被部分设备直接拒绝。
func movieExt(raw []byte, data []byte) string {
	name := string(raw)
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		ext := strings.ToLower(name[dot:])
		if ext == ".ypf" {
			// Some releases use the archive suffix for standalone media.
			// The device player should see the container, not the disguise.
			return movieSniffExt(data)
		}
		if movieSafeExt(ext) {
			return ext
		}
	}
	return movieSniffExt(data)
}

// movieSafeExt 只接受短且纯 ASCII 字母数字的扩展名：包内名可能带 CP932
// 字节，直接拼进文件名会造出宿主打不开/非法的路径。
func movieSafeExt(ext string) bool {
	if len(ext) < 2 || len(ext) > 7 {
		return false
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// movieSniffExt 按容器头给一个保守的后缀（只用于没有扩展名的名字）。
func movieSniffExt(data []byte) string {
	const asfHeaderGUID = "\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c"
	if len(data) >= len(asfHeaderGUID) && string(data[:len(asfHeaderGUID)]) == asfHeaderGUID {
		return ".asf"
	}
	if len(data) >= 4 && string(data[:4]) == "YSMV" {
		return ".ymv"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "AVI " {
		return ".avi"
	}
	if len(data) >= 8 && string(data[4:8]) == "ftyp" {
		return ".mp4"
	}
	// 全屏影片语料都是 MPEG program stream（官方 MOVIE 只认 MPEG-1/2 头）。
	return ".mpg"
}

// movieCandidates 返回影片名的候选路径：原样，其后按常见容器扩展名补齐。
//
// 官方 MOVIE[FILE] 直接按名字 fopen，不做扩展名探测；但散盘/汉化补丁里
// 省略扩展名的写法确实存在。多试几个后缀只影响"找不到"的分支，语义安全。
// 已带扩展名的名字不再补，避免 `op.mpg.mpg` 这类无意义探测。
func movieCandidates(raw []byte) [][]byte {
	if len(raw) == 0 {
		return nil
	}
	out := [][]byte{append([]byte(nil), raw...)}
	base := string(raw)
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		base = base[i+1:]
	}
	if strings.Contains(base, ".") {
		return out
	}
	for _, ext := range []string{".mpg", ".mpeg", ".avi", ".mp4", ".ymv"} {
		out = append(out, append(append([]byte(nil), raw...), ext...))
	}
	return out
}

// settleMovieCompletionLocked 把"宿主后端已经停下"折算成官方播放结束事件。
//
// 只在**已注入后端**时动作：Go 侧不装配播放器时 `MovieHost()==nil`，宿主自己
// 播片并回调 FinishMovie，这条线不该替宿主做任何判定。
//
// 为什么必须在会话里清一次意图位：`MOVIEINFO[PLAY]` 的数据源是"播放器结束
// 事件清 0 的位"，而 Go 侧意图位由 `MOVIE[PLAY]` 写入。后端自行播完（解码到
// EOS、设备报错）后意图位仍是 1 ⇒ 脚本轮询永远读到 1，停在 AwaitMovie 黑屏。
// 这里清位并让 movieCycle 关闭周期，下一次同名请求会拿到 +1 序号。
func (s *Session) settleMovieCompletionLocked() {
	if s.vm == nil || !s.vm.MoviePlaying() {
		return
	}
	host := s.vm.MovieHost()
	if host == nil || host.IsPlaying() {
		return
	}
	s.vm.SetMoviePlaying(false)
	s.movie.finish()
}

// currentMovieLocked 实现 CurrentMovie 的已锁定版本。
func (s *Session) currentMovieLocked() string {
	s.settleMovieCompletionLocked()
	if s.vm == nil || !s.vm.MovieEffectivePlaying() || len(s.vm.MovieFile()) == 0 {
		// 不在播放：关闭周期。MOVIE[PLAY=0] 在原版里只是暂停（画面仍在，
		// 直到 MOVIEEND），宿主协议没有暂停通道，按"本轮结束"处理最稳：
		// 之后再次 PLAY=1 会换新序号，宿主会重新打开文件。
		s.movie.finish()
		return ""
	}
	_, path := s.movie.resolve(s.vm.MovieFile(), s.materializeMovieLocked)
	return path
}

// currentMovieSerialLocked 实现 MovieSerial 的已锁定版本。
//
// 注意不能按 MoviePlaying() 单独判 0：序号是"当前请求的身份"，必须与
// CurrentMovie 同源推进，否则两个 RPC 交错时宿主会拿到"新路径 + 旧序号"。
func (s *Session) currentMovieSerialLocked() int {
	s.settleMovieCompletionLocked()
	if s.vm == nil || !s.vm.MovieEffectivePlaying() {
		return 0
	}
	serial, _ := s.movie.resolve(s.vm.MovieFile(), s.materializeMovieLocked)
	return serial
}

// MovieAudioGain 实现 core.MovieGainExposer：把官方 MOVIE[VOLUME]（0..256）
// 折成宿主播放器认的 0..1。无影片/无 VM 时返回 1.0（原引擎缺省 256）。
func (s *Session) MovieAudioGain() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return 1.0
	}
	return movieVolumeGain(s.vm.MovieVolume())
}

// movieVolumeGain 把官方 0..256 的音量折成宿主播放器的 0..1 增益。
//
// `MOVIE[VOLUME]` 是原值（`MOVIEEND` 重置 256），宿主 setVolume 只认 0..1：
// 不换算就会把 128 当成 128 倍。曲线**不是线性**：官方 COM 路径
// （`0x44b664` → `IBasicAudio::put_Volume`）把 0..256 映射成
// `4000*log10(n/256)`（1/100 dB），DirectSound 的振幅是 `10^(dB/20)`，
// 合起来等于 `(n/256)^2` —— 与 SOUND 层树的 `volume_gain` 同一式。
// 线性 0.5 在半音量时听起来比原版响一倍；语料里的 OP 都靠这条线。
//
// 语料里偶见 >256 的脚本值：先钳到 256（⇒ 1.0），否则部分平台把越界值
// 当异常而静音。
func movieVolumeGain(volume int64) float64 {
	clamped := volume
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 256 {
		clamped = 256
	}
	gain := float64(clamped) / 256.0
	return gain * gain
}

// materializeMovieLocked 把当前影片物化成宿主可打开的绝对路径。
//
// 绝对且真实存在的路径视为"脚本已经给了可直接播放的文件"，原样返回；
// 否则按 VFS 读字节落盘。失败返回空串（调用方会退回原始名字）。
func (s *Session) materializeMovieLocked(raw []byte) string {
	name := string(raw)
	if filepath.IsAbs(name) {
		if st, err := os.Stat(name); err == nil && !st.IsDir() {
			return name
		}
	}
	if s.movieMat == nil {
		dir := s.cacheDir
		if dir == "" {
			// 未经 Open 直接构造的会话（测试/诊断）：仍然给一个合法缓存根，
			// 不要落到相对路径——宿主的 File(path) 以进程工作目录为基准。
			dir = filepath.Join(os.TempDir(), "kizuna-yuris")
		}
		s.movieMat = newMovieMaterializer(filepath.Join(dir, "movie"))
	}
	path := s.movieMat.materialize(raw, s.loadMovieBytes)
	if path == "" {
		core.Logf("yuris: movie %q is not readable from VFS; host will fail to open it",
			format.DecodeText(raw))
	}
	return path
}

// loadMovieBytes 按内核的资产读取口径装载影片字节。
//
// 与 probeMovieCodec 一样走 vfs.NewLookupKey（同一 codec、同一归一规则）；
// 只有真正读到的字节才会被物化，因此 MOVIEINFO[CODEC] 的判定与宿主播放
// 内容来自同一份文件。
func (s *Session) loadMovieBytes(raw []byte) ([]byte, bool) {
	if s.src == nil || s.vm == nil {
		return nil, false
	}
	codec := s.vm.NameCodec()
	for _, candidate := range movieCandidates(raw) {
		key, d := vfs.NewLookupKey(candidate, codec)
		if d.Code != "" {
			continue
		}
		data, d := s.src.Open(key)
		if d.Code == "" && len(data) > 0 {
			return data, true
		}
	}
	return nil, false
}
