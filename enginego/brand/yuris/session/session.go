// Package session 是 yuris 品牌的会话适配层：把 rt 运行核适配成
// core.Engine（宿主协议）。
//
// 分层（与参考实现的 L2/L3 对应）：
//   - rt：脚本 VM + 文本层 + 输入状态机 + 声音域（零硬编码，A5）；
//   - rt.GfxState：图层语义状态机（产出"画什么"）；
//   - rt.FrameComposer：把图层帧栅格化成协议位图；
//   - Flutter：位图呈现 + 平台字体画 TextRun + 平台音频。
//
// 会话本身不做语义：所有游戏行为（选择肢、菜单、存档菜单）都由脚本
// 通过图层/按钮/输入状态实现，会话只负责驱动 VM 与搬运协议。
package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/brand/yuris/trace"
	"kizuna/enginego/brand/yuris/vfs"
	"kizuna/enginego/core"
)

// Session 实现 core.Engine。
type Session struct {
	mu sync.Mutex

	dir       string
	extraDirs []string
	cacheDir  string

	opened   bool
	disposed bool
	vm       *rt.Vm
	gfx      *rt.GfxState
	composer *rt.FrameComposer
	saves    *rt.SaveStore
	assets   *rt.TileCache
	// saveHost 是 SAVE/LOAD 命令的落盘实现（save/ 的 .sd 文件）。
	saveHost *SaveHostFS
	// capture 是图层捕获/回放状态机（SAVE[ID] 与 LOAD[ID] 共用）。
	// 它与 FrameComposer 分离：合成器只负责把帧画出来，捕获要保留
	// 命令时刻的图层面（否则存档缩略图会存成玩家停留时的 UI 截图）。
	capture *rt.GfxCaptureState

	info core.Info

	// 最近一次合成收集到的文字覆盖层（core.TextRunReporter）。
	textRuns []core.TextRun
	// 主任务只在结束的那一帧报告 MainFinished。子任务的标题循环
	// 可能继续很久，因此跨帧记住主任务的结束和最终的宿主状态。
	mainFinished bool
	terminalStep core.Step
	taskFailure  string
	// Cursor into the VM's current page; unchanged glyphs are not repainted.
	textPage  uint64
	textSteps int
	// Frame projections borrow live layers, so discard them on a visual revision,
	// not merely because the scheduler advanced a tick with no visible writes.
	frameCache   *rt.GfxFrame
	frameRev     uint64
	frameEpoch   uint64
	lastList     core.DrawList
	lastListRev  uint64
	lastListCaps core.DrawListCapabilities
	listSeq      uint64
	bake         *rt.BakeCache
	perf         framePerf
	// 错误文本（core.LastError）。
	lastErr string
	// 实际播放用单调时钟，rt.TickAt 仍支持固定时刻的对拍。
	clock      playbackClock
	clockMS    uint32
	idlePacer  *idleFramePacer
	frameInput playbackInputState
	// promptDefault 是宿主 IME 同步的输入框当前文字（SetPromptText 写入，
	// DIALOG[INPUT] 的帧内绘制读取；回答时内核用宿主提交的文本）。
	promptDefault string
	// promptDialogID 是 promptDefault 所属的 DIALOG 请求 ID。
	//
	// 宿主我只在挂起时同步 IME 文字；对话框换了一条（ID 变了）就必须把暂存
	// 文字清空，否则上一个 INPUT 的答案会预填到下一个输入框里 —— 玩家会看到
	// 自己没打过的一串字。
	promptDialogID uint64

	// movie 是一次影片请求的会话周期（序号/可播路径，见 movie_flow.go）。
	// 宿主播完的 FinishMovie 必须关闭它，内核播放位才会清 0。
	movie movieCycle
	// movieMat 把封包内的影片字节物化成宿主可打开的文件（懒建）。
	movieMat *movieMaterializer
	// gpuFrameActive 表示上一帧宿主走的是 GPU 清单路径（PrepareFrame）。
	// 位图路径的脏判定只看内容修订号，而清单路径从没写过位图缓冲；切回
	// Compose 时若修订号恰好没变，脏判为 false 会让宿主保留上一份 GPU 画面。
	// 用一个"上一帧是清单"的标记强制切回后的首帧整屏重绘。
	gpuFrameActive bool
	// lastPromptVisible / lastPromptSig 是上一次**真正写入位图**时模态窗的
	// 可见性与投影指纹。DIALOG 的出现/消失/文字变化都不改变图层投影
	// （对话框是会话自绘的，不经过 GfxFrame），脏判定必须自己补这一条。
	lastPromptVisible  bool
	lastPromptSig      uint64
	promptListReady    bool
	promptListBase     uint64
	promptListGeometry uint64
	promptPasses       []core.DrawPass

	// src 是当前数据源(封包挂载栈或散盘);Close 时释放文件映射。
	src vfs.DataSource
	// scriptKey 是宿主显式指定的脚本密钥(8 位十六进制),为空则自动解析。
	scriptKey []byte
	// recorder 是可选的事件录制器（对拍/排障用）。nil = 不录制。
	// 为什么默认关闭:录制会随事件量线性增长,而绝大多数运行不需要它;
	// 开启路径由宿主的诊断开关注入,热路径上只有一个 nil 判断。
	recorder *trace.Recorder
}

var (
	_ core.Engine           = (*Session)(nil)
	_ core.OpenerExtras     = (*Session)(nil)
	_ core.Closer           = (*Session)(nil)
	_ core.StepReporter     = (*Session)(nil)
	_ core.TextRunReporter  = (*Session)(nil)
	_ core.MovieExposer     = (*Session)(nil)
	_ core.MovieFinisher    = (*Session)(nil)
	_ core.MovieGainExposer = (*Session)(nil)
	_ core.KeyReceiver      = (*Session)(nil)
	_ core.WheelReceiver    = (*Session)(nil)
	// DrawListReporter 让宿主走 GPU 合成清单（不传位图）。
	_ core.DrawListReporter = (*Session)(nil)
	// DrawListBakeProvider 让宿主按需逐张取纹理像素（零拷贝）。
	_ core.DrawListBakeProvider = (*Session)(nil)
)

// New 建会话。
func New() *Session { return &Session{} }

// Open 实现 core.Engine。
func (s *Session) Open(dir string) (core.Info, error) { return s.OpenExtras(dir, nil, "") }

// OpenExtras 打开游戏目录。
//
// yuris 的数据源：先试封包（data.ypf / base.ypf / update*.ypf 依次叠加），
// 没有封包则退回散盘目录（ysbin/*.ybn + system/）。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	return s.OpenWithYurisOptions(dir, extraDirs, cacheDir, core.YurisLaunchOptions{})
}

// OpenWithYurisOptions applies host preferences only to this new session.
func (s *Session) OpenWithYurisOptions(dir string, extraDirs []string, cacheDir string, options core.YurisLaunchOptions) (core.Info, error) {
	launch, err := validateLaunchOptions(options)
	if err != nil {
		return core.Info{}, err
	}
	if dir == "" {
		return core.Info{}, errNotOpen
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return core.Info{}, errNotOpen
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened {
		s.closeLocked()
	}
	s.dir = dir
	s.extraDirs = append([]string(nil), extraDirs...)
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "kizuna-yuris")
	}
	s.cacheDir = cacheDir
	s.opened = false
	s.disposed = false
	s.textRuns = nil
	s.lastErr = ""
	s.mainFinished = false
	s.terminalStep = core.StepContinue
	s.taskFailure = ""
	s.clock = playbackClock{}
	s.clockMS = 0
	s.idlePacer = nil
	if launch.fps != 0 {
		s.idlePacer = &idleFramePacer{}
	}
	s.promptDefault = ""
	s.promptDialogID = 0
	// 影片周期/物化缓存/帧路径标记都随会话清零：换游戏后旧序号与旧缓存
	// 路径没有任何意义，留着会让宿主的判重把新影片当成"还在播的那一部"。
	s.movie = movieCycle{}
	s.movieMat = nil
	s.gpuFrameActive = false
	s.lastPromptVisible = false
	s.lastPromptSig = 0
	s.promptListReady = false
	s.promptPasses = nil

	start := time.Now()
	src, derr := openDataSource(dir, extraDirs)
	if derr.Code != "" {
		return core.Info{}, derr
	}
	mountTime := time.Since(start)
	s.src = src
	defer func() {
		if !s.opened {
			s.closeLocked()
		}
	}()
	// The mounted manifest takes precedence over byte heuristics. Only a
	// declared name codec changes VFS keys: translated dialogue alone doesn't
	// imply that the original archive paths were re-encoded.
	phase := time.Now()
	patch, patchErr := launch.patch.MountedProfile(dir, src)
	if patchErr.Code != "" {
		return core.Info{}, patchErr
	}
	hasPatchCodec := patch.Source != rt.PatchSourceDefault
	if hasPatchCodec && patch.Name != src.Codec() {
		// The first mount was only used for metadata. Release its mappings
		// before rebuilding the index for the declared path encoding.
		_ = src.Close()
		s.src = nil
		remounted, d := openDataSourceWithCodec(dir, extraDirs, patch.Name)
		if d.Code != "" {
			return core.Info{}, d
		}
		src, s.src = remounted, remounted
	}
	// LOAD[ID] produces a synthetic image resolvable by the same loaders as CG.
	overlay := vfs.NewSharedMem(src.Codec())
	src.Push(overlay)
	cfg := rt.DefaultBootConfig()
	if launch.fps != 0 {
		cfg.FPS = launch.fps
	}
	cfg.WindowInitPos = readWindowInitPosition(dir)
	var codecs format.CodecConfig
	if hasPatchCodec {
		codecs = patch.Codecs()
		core.Logf("yuris: patch codec %s (%s)", codecs.Summary(), patch.Source.String())
	} else {
		codecs = format.CodecConfig{Script: cfg.Codec, Text: cfg.Codec, Name: src.Codec()}
	}
	cfg.Codecs = &codecs
	cfg.Tunnel = patch.Tunnel
	// 只在宿主显式注入录制器时收集逐命令事件。图形命令始终在 VM
	// 执行时同步落图，不依赖这份高成本的审计流。
	cfg.RecordEvents = s.recorder != nil
	prefixTime := time.Since(phase)
	cfg.SavePathType = readSavePathType(dir)
	// 路径系统变量必须由宿主显式注入，内核不猜（手册 basic/svariable.html）。
	//
	// 旧实现只设了 $_SAVE_PATH，$_SYSTEM_PATH / $_APPDATA_PATH / $_PERSONAL_PATH
	// 恒为空串：脚本按「游戏起動パス」拼出的相对路径（FILEINFO[FOLDER EXIST]、
	// 字体/补丁定位、散盘资源回退）全部查空，表现为**启动后一直黑屏**——
	// 参考 Android 宿主（yu-platform/host-android）正是靠下面这三个覆盖项
	// 规避的，此处逐项对齐：
	//   $_SYSTEM_PATH   = 游戏数据根（脚本里的"当前目录"）
	//   $_APPDATA_PATH  = 存档根（官方把它当用户应用数据目录）
	//   $_PERSONAL_PATH = 游戏数据根（官方=マイドキュメント，仅作路径前缀拼接）
	saveDir := core.FindChildDirectory(dir, "save")
	if saveDir == "" {
		saveDir = filepath.Join(dir, "save")
	}
	paths := rt.ResolveHostPathsWithCodec(saveDir,
		rt.HostPathOverrides{
			SystemPath:   dir,
			HasSystem:    true,
			AppDataPath:  saveDir,
			HasAppData:   true,
			PersonalPath: dir,
			HasPersonal:  true,
		},
		// 平台主目录不参与（三项都已显式覆盖）：传零值避免 Android 上读到
		// 进程环境里的 "/" 之类无意义 HOME，让未覆盖项的缺省语义保持"没有"。
		rt.PlatformHome{}, codecs.Name)
	cfg.Paths = paths
	// 脚本密钥:部分作品使用非默认密钥(换钥)。必须先从真实脚本样本解析,
	// 否则解密结果是一串噪声,结构自检必然失败(表现为"打开失败")。
	phase = time.Now()
	commands, tableErr := rt.LoadCommandTable(src)
	if tableErr.Code != "" {
		return core.Info{}, tableErr
	}
	commandTableTime := time.Since(phase)
	phase = time.Now()
	key, keySrc, kerr := rt.ResolveScriptKey(src, s.scriptKey, len(commands.Commands), dir)
	if kerr != nil {
		return core.Info{}, diag.WithDetail(diag.Fatal("table.incomplete", diag.BoundaryTable),
			"%v", kerr)
	}
	cfg.ScriptKey = key
	if commands.Version >= 500 && commands.Version <= 555 {
		cfg.DiskFreeBytes = diskFreeAt(saveDir)
	}
	keyTime := time.Since(phase)
	phase = time.Now()
	// Reuse the mounted source and resolved key. Detect an execution codec
	// before any string initializers or script declarations are evaluated.
	var codecEvidence string
	if !hasPatchCodec {
		if codec, evidence, ok := rt.ProbeScriptCodec(dir, src, &commands, key); ok {
			codecs.Script, codecs.Text = codec, codec
			codecEvidence = evidence
			core.Logf("yuris: script codec %s (%s)", codec, evidence)
		}
	}
	probeTime := time.Since(phase)
	phase = time.Now()
	patch.Execution, patch.TextDefault, patch.Name = codecs.Script, codecs.Text, codecs.Name
	loaded, translationErr := loadGameTranslation(dir, patch, src, key)
	if translationErr.Code != "" {
		// A malformed optional overlay must not stop the unmodified game.
		core.Logf("yuris: translate.json ignored (%s)", translationErr.Code)
	} else if loaded != nil {
		cfg.Translation, cfg.Tunnel = loaded.Table, loaded.Display.Tunnel
		codecs.Text = loaded.Display.Default
		core.Logf("yuris: translate.json %s", loaded.Report.Summary())
	}
	translationTime := time.Since(phase)
	phase = time.Now()
	vm, berr := rt.BootWithCommandTable(src, cfg, commands)
	if berr.Code != "" {
		return core.Info{}, berr
	}
	// Open 期留痕：这一段是"能打开但黑屏/秒结束"类问题唯一的取证窗口。
	// 密钥来源尤其关键——换钥作品用默认密钥会解出噪声指令流，脚本瞬间跑飞，
	// 现象与"正常结束"无法区分（都是 main finished + 无画面）。
	bootTime := time.Since(phase)
	core.Logf("yuris: booted key_source=%s screen=%dx%d scripts=%d version=%s",
		keySrc.String(), vm.ScreenWidth(), vm.ScreenHeight(), len(vm.Tables().Boot.Scripts.Entries), vm.Version())
	s.vm = vm
	s.frameInput = playbackInputState{}
	// A heuristic only samples decrypted WORD payloads, not encrypted bytes
	// or command tables. Never override a manifest or strong pre-boot evidence.
	phase = time.Now()
	if !hasPatchCodec && codecEvidence == "" && cfg.Translation == nil {
		if c, ok := detectScriptCodec(vm); ok && c != codecs.Script {
			codecs.Script, codecs.Text = c, c
			vm.SetCodec(c)
			core.Logf("yuris: 显示编码探测为 %s（按剧本正文重判）", c.String())
		}
	}
	displayCodecTime := time.Since(phase)
	// 图形状态机必须从工程表构造：yscfg 的 image_ext_order（资产扩展名探测序）
	// 只存在于 yscfg.ybn 里。用 NewGfxState 会得到空探测序，于是所有不带扩展名
	// 的 CG/按钮名都查不到资产——图层建好了但整屏黑。
	gfxCfg := rt.NewGfxConfig(rt.Viewport{
		Width:  uint32(vm.ScreenWidth()),
		Height: uint32(vm.ScreenHeight()),
	}).WithDisplay(codecs.Text)
	if g, d := rt.NewGfxStateFromTables(vm.Tables(), gfxCfg); d.Code == "" {
		s.gfx = g
	} else {
		// yscfg 未带探测序（极少数工程）：退回手册默认序，仍可显示。
		s.gfx = rt.NewGfxStateWithConfig(nil, gfxCfg.WithImageProbeOrder(rt.AppendWebpFallback(rt.DefaultProbeOrder(), false)))
		core.Logf("yuris: yscfg image_ext_order 缺失(%s)，退回默认序 .png/.bmp/.jpg/.gif", d.Code)
	}
	// 参数名解析来自工程 ysc 表（A5）：图形状态机按名字读参数，
	// 槽号随版本漂移时不会失效。
	s.gfx.SetNameResolver(vm.ParamName)
	s.assets = rt.NewTileCache(src, vm.NameCodec())
	s.composer = rt.NewFrameComposer(s.gfx, s.loadAsset)
	s.composer.BindLayerPixels()
	vm.SetRegistryHost(newRegistryHost())
	if opts, err := loadGameEmoteConfig(dir); err != nil {
		core.Logf("yuris: ignoring invalid local E-mote settings")
	} else if opts.enabled {
		s.gfx.EnableEmote(s.readEmoteAsset, opts.key)
		if opts.model != "" {
			if path, d := vm.NameCodec().Encode(opts.model); d.Code != "" || !s.gfx.ProbeEmote(path) {
				core.Logf("yuris: E-mote startup model could not be rendered; keeping traditional fallback")
			}
		}
	}
	if err := s.installTextPainter(dir, format.DisplayConfig{Default: codecs.Text, Tunnel: cfg.Tunnel}, patch.Font, launch.fontFamily); err != nil {
		return core.Info{}, err
	}
	// 烘焙总时长无法区分 replay/project/texture 哪一段慢；分段计时只在合成
	// 发生时各取一次 time.Now，属于诊断必需的少量开销。
	s.composer.SetBakePhaseHook(s.perf.addBakePhase)
	s.bake = rt.NewBakeCache()
	s.capture = rt.NewGfxCaptureState(&overlay)
	// 文本目标层尺寸：TEXT[ID] 的折行宽度取**目标图层**的表面尺寸，
	// 不是屏幕尺寸（对话框通常比屏幕窄）。探针直接接到图形状态机。
	vm.SetTextLayerProbe(s.gfx.TextLayerSurface)
	// 系统本地时间：@_TIME 的手册语义是本地时间；内核自身不读墙钟。
	vm.SetLocalTime(rt.LocalNow())
	// 声音域资产装载：启用官方候选名探测与缺文件语义。
	vm.SetSoundLoaderFromAssets()
	// 音频物化：宿主播放器（flutter_soloud / fvp）只能打开真实文件，
	// 而脚本给的是包内名（`bgm/t01`）。没有这一步每条音频事件都会被宿主
	// 静默丢弃——这是"有画面有文字、全程无声"的唯一根因。
	// 物化目录挂在缓存目录下的 audio/，与存档缩略图等同级、可整体清理。
	vm.SetSoundMaterializer(filepath.Join(s.cacheDir, "audio"))
	// LOAD[ID] 的图层像素回写（存档内 btype 1 图像块）。
	vm.SetLayerRestorer(func(id []byte, img rt.CapturedImage) (bool, diag.Diag) {
		if s.capture == nil {
			return false, diag.Diag{}
		}
		return s.capture.Restore(s.gfx, id, img)
	})
	// 存档宿主：SAVE/LOAD 命令的落盘（内核不碰 fs，A2）。
	s.saveHost = NewSaveHostFSWithVm(saveDir, vm.NameCodec(), vm)
	// 旧 ReserveImage 通道没有尺寸参数；绑定 vm 后官方图像块用屏幕尺寸。
	s.saveHost.SetImageShape(vm.ScreenWidth(), vm.ScreenHeight())
	s.saveHost.ConfigureProject(dir, vm)
	vm.SetSaveHost(s.saveHost)
	// 像素采样端口：CGINFO[ONMOUSE*] 是 ERIS 按钮命中的唯一数据源，
	// 必须由合成器提供"已加载表面的像素"。不接这条线的话按钮永不命中
	// （界面能看不能点，剧情推不下去）。
	s.gfx.SetPixelSampler(s.composer)
	vm.SetGraphicsHost(s.gfx)
	// 显示编码注入图形层:文字绘制与排版按工程 codec 解字节,
	// 否则 CP932 工程之外的文本会整段乱码。
	s.gfx.SetDisplayCodec(vm.TextCodec())
	vm.SetLayerCapture(s.composer.CaptureCurrentLayer)

	s.info = core.Info{
		Width:   int(vm.ScreenWidth()),
		Height:  int(vm.ScreenHeight()),
		Title:   vm.Title(),
		Version: vm.Version(),
	}
	s.opened = true
	if s.recorder != nil {
		s.recorder.WriteHeader()
	}
	core.Logf("yuris: startup open_us=%d mount_us=%d prefix_us=%d command_table_us=%d key_us=%d script_codec_us=%d translation_us=%d boot_us=%d display_codec_us=%d",
		time.Since(start).Microseconds(), mountTime.Microseconds(), prefixTime.Microseconds(),
		commandTableTime.Microseconds(), keyTime.Microseconds(), probeTime.Microseconds(),
		translationTime.Microseconds(), bootTime.Microseconds(), displayCodecTime.Microseconds())
	return s.info, nil
}

// loadGameTranslation probes the optional root overlay without following a
// game-provided link to a file outside the installation.
func loadGameTranslation(dir string, profile rt.PatchProfile, src vfs.DataSource, key [4]byte) (*rt.LoadedTranslation, diag.Diag) {
	path := filepath.Join(dir, rt.TranslateFile)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, diag.Diag{}
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, diag.WithDetail(diag.Recoverable(diag.CodeVfsIO, diag.BoundaryData),
			"translate.json 必须是游戏根中的普通文件")
	}
	return rt.LoadTranslation(path, profile, src, nil, key)
}

// ApplyHostEvent 是 rt 图形宿主的**同步**事件入口（实现 rt.eventApplier）。
//
// 为什么必须同步：YU-RIS 的脚本在同一 tick 内会 `CG[...]` 之后立刻
// `CGINFO[...]` 查询刚建的层（官方命令处理体里就是命令内写层表面）。
// 若把事件攒到帧末回放，CGINFO 读到的是上一帧状态：按钮热区尺寸为 0、
// 存在性判断为假，脚本走进错误分支——玩家看到的是"点不动/文字框不出现"。
func (s *Session) ApplyHostEvent(ev *rt.VmEvent) {
	if s.gfx == nil {
		return
	}
	if s.saveHost != nil {
		s.saveHost.ApplyVmEvent(ev, s.vm)
	}
	s.gfx.ApplyEvent(ev)
}

// loadAsset 读资产（合成器的 loader 回调）。
func (s *Session) loadAsset(path []byte) ([]byte, bool) {
	data, ok := s.readAsset(path)
	return data, ok
}

// readAsset 按工程 yscfg 的扩展名探测序读资产。
//
// 为什么 loader 也要探测：YU-RIS 脚本写的资产名是**基名**
// （`cgsys/title/back`），磁盘/封包里的文件名带 `.png/.bmp/...`。
// 只按原样查会全部落空，图层建好了却没有任何像素——黑屏。
func (s *Session) readAsset(path []byte) ([]byte, bool) {
	if s.assets == nil {
		return nil, false
	}
	if data, d := s.assets.Read(string(path)); d.Code == "" {
		return data, true
	}
	// 已带扩展名的名字不再拼后缀。
	name := string(path)
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	if strings.Contains(name, ".") {
		return nil, false
	}
	var order []rt.ImageFormat
	if s.vm != nil {
		tables := s.vm.Tables()
		order = rt.ProbeOrderForVersion(tables.Boot.Config.ImageExtOrder, tables.Boot.Yscm.Version)
	}
	if len(order) == 0 {
		order = rt.DefaultProbeOrder()
	}
	order = rt.AppendWebpFallback(order, false)
	for _, f := range order {
		ext, ok := f.Extension()
		if !ok {
			continue
		}
		if data, d := s.assets.Read(string(path) + ext); d.Code == "" {
			return data, true
		}
	}
	return nil, false
}

// Info 返回引擎信息。
func (s *Session) Info() core.Info { return s.info }

// Start 启动（入口标签已在 Boot 时解析）。
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	s.clock.reset(time.Now())
	s.clockMS = 0
	s.frameInput = playbackInputState{}
	s.vm.SetRealtimeClock(s.clock.now)
	s.vm.SetLocalTime(rt.LocalNow())
	s.pump()
	return s.mappedStep(), nil
}

// Run advances one idle host frame. Only an explicitly selected launch FPS
// paces this path; Start and input-driven frames are not delayed.
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	if s.idlePacer != nil && !s.idlePacer.ready(time.Now(), s.vm.FPS()) {
		return s.mappedStep(), nil
	}
	s.pump()
	return s.mappedStep(), nil
}

// Advance maps an explicit host auto/skip request to a press only at a
// text-click wait. A synthetic press must not release a held physical button.
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	if s.waitingForTextClick() && len(s.vm.Dialogs()) == 0 && !s.vm.MoviePlaying() &&
		!s.vm.Input().IsPressed("MOUSE_L") {
		s.pulseInput("MOUSE_L")
	} else {
		s.pump()
	}
	return s.mappedStep(), nil
}

// Choose 不使用：YU-RIS 的选择肢是脚本图层 + 输入状态，不是协议选择肢。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	s.pump()
	return s.mappedStep(), nil
}

// 指针事件码（core 协议 KzPointerOp 的镜像）。
const (
	KzPointerPress   = uint32(1)
	KzPointerRelease = uint32(2)
	KzPointerTap     = uint32(3)
	// KzPointerRightClick 是右键点击（宿主菜单/取消）。与 tap 一样按一次
	// MOUSE_R 的按下沿 + 抬起沿处理。
	KzPointerRightClick = uint32(4)
	// KzPointerMove 只是光标跟随：YU-RIS 的鼠标坐标是查询型系统变量，
	// 更新光标即可，绝不能推进逻辑帧。
	KzPointerMove = uint32(0)
	// KzPointerDrag 是触屏拖动（回忆/BGV 滚动）。本引擎的滚动由 Wheel 消费，
	// 拖动本身不推进帧。
	KzPointerDrag = uint32(6)
)

// Pointer 处理指针事件。
//
// YU-RIS 的脚本通过 @_MOUSE_X/@_MOUSE_Y/@_MOUSE_L 读指针，因此这里只
// 更新输入状态机：移动改光标，按下沿在下一帧生效（MOUSE_L 计数器 =1），
// 抬起沿再下一帧生效（计数器回到 -1）。
func (s *Session) Pointer(op uint32, x int32, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	// DIALOG 模态优先：点击落在 prompt 按钮热区时直接回答，不再进入输入状态机。
	// tap 是宿主单次点击的原子形态（press+release），热区判定与 press 等价。
	if len(s.vmDialogs()) > 0 {
		if op == KzPointerRelease {
			s.vm.Input().Press("MOUSE_L", false)
		}
		if (op == KzPointerPress || op == KzPointerTap) && s.promptHit(x, y) {
			return s.mappedStep(), nil
		}
		return s.mappedStep(), nil
	}
	s.setCursorLocked(x, y)
	input := s.vm.Input()
	switch op {
	case KzPointerPress, KzPointerRelease:
		if input.SetPressed("MOUSE_L", op == KzPointerPress) {
			s.pump()
		}
	case KzPointerTap:
		s.pulseInput("MOUSE_L")
	case KzPointerRightClick:
		s.pulseInput("MOUSE_R")
	}
	// Moves, drags and redundant release/cancel messages never run a tick.
	return s.mappedStep(), nil
}

// Tap records one down edge and makes the release visible to script on the
// following tick. A release tick now would run every task twice for one tap.
func (s *Session) pulseInput(key string) {
	input := s.vm.Input()
	if !input.SetPressed(key, true) {
		return
	}
	defer input.Press(key, false)
	// If the previous tap has just ended and no vsync has sampled its up
	// state, deliver that edge first so two quick taps are still distinct.
	if input.Counter(key) > 0 {
		input.Press(key, false)
		s.pump()
		input.Press(key, true)
	}
	s.pump()
}

// Only engine prompts need host text runs. Ordinary dialogue and gaiji have
// already been committed to their layers at the engine's command order.
func (s *Session) buildTextRunsFor(dialog *core.PromptDialog) {
	s.textRuns = s.textRuns[:0]
	if dialog != nil {
		s.textRuns = append(s.textRuns, s.promptRuns(dialog)...)
	}
}

// ComposeWritesBGRA 表明帧已经是宿主所需字节序，FFI 不再交换 R/B。
func (s *Session) ComposeWritesBGRA() bool { return true }

// Scenes 返回场景列表（从 yst_list 投影）。
func (s *Session) Scenes() []core.Scene {
	if s.vm == nil {
		return nil
	}
	infos := s.vm.Scenes()
	out := make([]core.Scene, 0, len(infos))
	for _, in := range infos {
		out = append(out, core.Scene{ID: in.ID, Name: in.Name, Title: in.Title})
	}
	return out
}

// Slots 返回存档槽位（盘上事实，来自 SaveHostFS 的目录扫描）。
func (s *Session) Slots() []core.Slot {
	if s.saveHost == nil {
		return nil
	}
	return s.saveHost.Slots()
}

// Save 写存档（协议层入口：走 SAVE 命令同一套 SaveHost）。
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveHost == nil || s.vm == nil {
		return errNotOpen
	}
	return s.saveHost.WriteSlot(s.vm, slot, title)
}

// Load 读存档（协议层入口）。
func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveHost == nil || s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if err := s.saveHost.ReadSlot(s.vm, slot); err != nil {
		return core.StepFaulted, err
	}
	// ReadSlot restores variables, not the task chain. A terminal VM cannot be
	// resumed by clearing its last report, and a running title task must retain
	// the fact that SYSTEM already finished.
	s.vm.Input().ClearPressed()
	s.frameInput = playbackInputState{}
	s.frameCache = nil
	s.pump()
	return s.mappedStep(), nil
}

// AssetSize 返回资产大小。
func (s *Session) AssetSize(path string) int {
	if data, ok := s.readAsset([]byte(path)); ok {
		return len(data)
	}
	return 0
}

// ReadAsset 读资产到 dst。
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	data, ok := s.readAsset([]byte(path))
	if !ok {
		return 0
	}
	if len(data) > n {
		data = data[:n]
	}
	b := unsafe.Slice((*byte)(dst), len(data))
	copy(b, data)
	return len(data)
}

// Audio 返回音频事件。
func (s *Session) Audio() []core.AudioEvent {
	if s.vm == nil {
		return nil
	}
	events := s.vm.AudioEvents()
	out := make([]core.AudioEvent, 0, len(events))
	for _, e := range events {
		out = append(out, core.AudioEvent{
			Kind: e.Kind, Path: e.Path, Volume: e.Volume, Loop: e.Loop, Channel: e.Channel,
			StartMS: uint32(min(max(e.StartMS, 0), 1<<32-1)),
		})
	}
	return out
}

// Text 仅投影脚本当前正文供宿主交互；正文和名字已经按各自的脚本图层绘制。
func (s *Session) Text() core.TextState {
	if s.vm == nil || s.vm.Text() == nil {
		return core.TextState{}
	}
	return core.TextState{Text: s.vm.DecodeText(s.vm.Text().Bytes)}
}

// Choices 不使用（选择肢是脚本图层）。
func (s *Session) Choices() []core.Choice { return nil }

// State 返回状态快照。
func (s *Session) State() core.State {
	if s.vm == nil {
		return core.State{}
	}
	out := core.State{
		MessageWindowVisible: true,
		EngineMessageWindow:  true,
	}
	// DIALOG 模态：对话框由引擎画进帧（drawPromptOverlay），宿主只留
	// 透明 IME 层（文字输入时）。按钮点击走引擎自绘热区（promptHit）。
	if dialogs := s.vm.Dialogs(); len(dialogs) > 0 {
		out.AwaitingName = true
		out.EnginePrompt = true
		out.PromptIsYesNo = !dialogs[0].Input
		out.PromptMaxLength = dialogs[0].InputLimit
	}
	return out
}

// TextList 返回文本清单（回看用：当前可见页）。
func (s *Session) TextList() []core.TextUnit { return nil }

// LastError 返回最后的错误文本。
func (s *Session) LastError() string { return s.lastErr }

// CurrentStep 实现 core.StepReporter。
func (s *Session) CurrentStep() core.Step { return s.mappedStep() }

// TextRuns 实现 core.TextRunReporter。
func (s *Session) TextRuns() []core.TextRun { return s.textRuns }

// SetOption 实现 core.OptionSetter（yuris 的设置全部走脚本变量）。
func (s *Session) SetOption(key uint32, value bool) {}

// PressKey 实现 core.KeyReceiver。
func (s *Session) PressKey(code uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	if name := rt.VKName(code); name != "" {
		s.pulseInput(name)
	}
	return s.mappedStep(), nil
}

// Wheel 实现 core.WheelReceiver。
func (s *Session) Wheel(delta int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return core.StepFaulted, errNotOpen
	}
	if delta < 0 {
		s.pulseInput("MOUSE_U")
	} else if delta > 0 {
		s.pulseInput("MOUSE_D")
	}
	return s.mappedStep(), nil
}

// CurrentMovie 实现 core.MovieExposer。
//
// 返回的是**宿主可打开的真实文件**的绝对路径：脚本给的是包内名
// （`pac/op_movie.mpg`），封包里没有可直接 open 的路径。物化口径见
// movie_flow.go；物化失败时退回原始名，让宿主显式报错而不是静默黑屏。
func (s *Session) CurrentMovie() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentMovieLocked()
}

// MovieSerial 实现 core.MovieExposer。
//
// 序号只在"新的一次请求"时递增（见 movie_flow.go 的 movieCycle）；播放期间
// 恒定不变，宿主据此判断"是不是新的一条影片"。旧的常量 1 会让宿主把重播的
// 同一部影片当成上一次请求的回调，从而跳过整段脚本。
func (s *Session) MovieSerial() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentMovieSerialLocked()
}

// FinishMovie 实现 core.MovieFinisher。
//
// 宿主播完（或跳过）后调用。原版 `MOVIEINFO[PLAY]` 的数据源是播放器结束
// 事件清 0 的播放位（官方 [0x801760]）；内核必须在这里同步清掉它，否则
// `es_MoviePlay` 的轮询仍然读到 1，脚本永远停在影片模式 —— 表现是影片
// 播完后黑屏不动，宿主却已经销毁了覆盖层。
func (s *Session) FinishMovie() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	// 1) 播放位清零：这是脚本能看到的事实，必须在 pump 之前改。
	s.vm.SetMoviePlaying(false)
	// 2) 若装配了 Go 侧播放后端，把播放位一起停掉：存在后端时
	//    MOVIEINFO[PLAY] 以 `host.IsPlaying()` 为准（官方 [0x801760] 由播放器
	//    结束事件清 0），只清 VM 的意图位不够。这里**不调用 Close()**：
	//    Close 是 MOVIEEND 语义（会丢音量缓存），而"播完"只是停止播放，
	//    脚本随后是否发 MOVIEEND 由它自己决定（几何/音量官方在此都不清）。
	if host := s.vm.MovieHost(); host != nil {
		_ = host.SetPlaying(false)
	}
	// 3) 关闭会话周期：下一次同名请求会拿到 +1 的序号，宿主的迟到回调
	//    也不会再被当成当前影片。
	s.movie.finish()
	s.pump()
	return s.mappedStep(), nil
}

// Close 关闭会话。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeLocked()
	return nil
}

func (s *Session) closeLocked() {
	s.disposed = true
	s.vm = nil
	s.gfx = nil
	s.composer = nil
	s.textPage, s.textSteps = 0, 0
	s.textRuns = nil
	s.frameCache = nil
	s.lastList = core.DrawList{}
	s.lastListRev = 0
	s.lastListCaps = 0
	s.listSeq = 0
	s.bake = nil
	s.perf = framePerf{}
	s.saves = nil
	s.assets = nil
	s.saveHost = nil
	s.capture = nil
	s.recorder = nil
	s.movie = movieCycle{}
	s.movieMat = nil
	s.promptDefault = ""
	s.promptDialogID = 0
	s.gpuFrameActive = false
	s.lastPromptVisible = false
	s.lastPromptSig = 0
	s.promptListReady = false
	s.promptPasses = nil
	if s.src != nil {
		if c, ok := s.src.(interface{ Close() error }); ok {
			_ = c.Close()
		}
		s.src = nil
	}
	s.opened = false
}

// EnableTrace 为下一次 Open 注入录制器。已打开的 VM 不切换事件模式，
// 避免同一份录制从半帧开始。Close 后开启新录制需注入新的录制器。
func (s *Session) EnableTrace(rec *trace.Recorder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		s.recorder = rec
	}
}

// dumpTrace prints a small command tail without enabling per-command
// argument evaluation or recording dialogue during normal gameplay.
func (s *Session) dumpTrace() {
	var sites [32]rt.CommandSite
	for _, site := range sites[:s.vm.RecentCommandSites(sites[:])] {
		if command := s.vm.Tables().Boot.Yscm.Command(int(site.Opcode)); command != nil {
			core.Logf("yuris: trace s%d pc%d %s", site.ScriptID, site.PC, command.Name)
		} else {
			core.Logf("yuris: trace s%d pc%d opcode=%d", site.ScriptID, site.PC, site.Opcode)
		}
	}
	if s.gfx == nil {
		return
	}
	// 图形域诊断（缺资产 / 未接线命令）此前只进 GfxFrame.Diagnostics 且每帧清空，
	// 宿主完全看不到。黑屏最常见的成因就是"层建了但资产读不到"，这里补上。
	// 只报聚合计数 + 前几条样本：逐条全量会淹掉日志。
	missing := 0
	var samples []string
	for _, d := range s.gfx.Diags() {
		missing++
		if len(samples) < 8 {
			samples = append(samples, d.Code+":"+d.Detail)
		}
	}
	core.Logf("yuris: gfx diag count=%d", missing)
	for _, line := range samples {
		core.Logf("yuris: gfx %s", line)
	}
	// 图层快照计数：区分"层根本没建立"（事件链断）与"层在但资产缺失"。
	core.Logf("yuris: frame layers=%d width=%d height=%d",
		len(s.gfx.Frame().Layers), s.info.Width, s.info.Height)
}

// --- 内部 ---

// pump 推进一个 vsync 链。输入按帧计数，计时等待、淡入淡出和声音按
// 同一单调时钟推进；慢帧无需重复执行脚本来补时间。
func (s *Session) pump() { s.pumpAt(time.Now()) }

func (s *Session) pumpAt(now time.Time) {
	if s.vm == nil || s.terminalStep != core.StepContinue {
		return
	}
	s.settleMovieCompletionLocked()
	if s.clock.origin.IsZero() {
		s.clock.reset(now)
		s.vm.SetRealtimeClock(s.clock.now)
	}
	s.clockMS = s.clock.sample(now)
	var droppedBefore uint64
	if s.recorder != nil {
		droppedBefore = s.vm.EventsDropped()
	}
	start := time.Now()
	if s.idlePacer != nil {
		s.idlePacer.mark(now, s.vm.FPS())
	}
	s.injectTextWindow()
	if s.gfx != nil {
		// Sample the character clock at the start of the VM frame. A newly
		// loaded player must not advance by the time preceding its CG command.
		s.gfx.AdvanceEmote(int64(s.clockMS))
	}
	report := s.vm.TickAt(s.clockMS)
	s.syncTextSurface()
	s.perf.recordTick(time.Since(start), report.CommandsPumped)
	// 图形命令已经同步落图；队列中的副本只用于显式启用的录制。
	events := s.vm.TakeEvents()
	if s.recorder != nil {
		s.recorder.RecordEvents(events, s.clockMS)
		if dropped := s.vm.EventsDropped() - droppedBefore; dropped != 0 {
			s.recorder.RecordDiag(s.vm.Scheduler().Frame(), diag.WithDetail(
				diag.Recoverable(diag.CodeTraceReplay, diag.BoundaryScript), "丢弃了 %d 条 VM 事件，本帧录制不完整", dropped))
		}
	}
	// DIALOG 一律交给宿主呈现并等玩家回答，**不在内核自动确认**。
	//
	// 这里曾有一个"纯信息框自动确认"（autoAcknowledgeInfoDialogs）：单按钮、
	// 无 LET/LETSTR 回写的对话框被立刻答掉。实测（双子の恋は見抜けない，ERIS
	// 0.494）正是它把游戏推死的：启动流程 s20→s73 pc288 的 DIALOG 被自动确认后，
	// 脚本不再停在模态态，顺着 GOSUB 链一路跑到 END —— 表现是黑屏几秒后直接
	// "播放结束"，日志里没有任何 Fatal（program exit, pumped≈9.5k）。
	//
	// 参考实现（yu-engine 的 pending_dialogs/answer_dialog）也**从不**自动回答：
	// 宿主不点，脚本就停在原地。信息框的"关闭"同样要玩家点，那才是原版行为。
	// 会话已实现 PromptDialog/drawPromptOverlay/按钮热区，玩家可见可点，
	// 因此内核不需要也不应该代答。

	s.perf.report()

	// 声音域诊断挂在 SoundState 自己的环上，必须显式并入 Vm 的诊断流，
	// 否则 snd.* 诊断会被静默丢弃。
	s.vm.MergeSoundDiags()
	frame := s.vm.Scheduler().Frame()
	diags := s.vm.TakeDiags()
	s.updateLifecycle(report, diags, frame)
	if s.recorder != nil {
		for _, d := range diags {
			s.recorder.RecordDiag(frame, d)
		}
	}
}

func (s *Session) updateLifecycle(report rt.ChainReport, diags []diag.Diag, frame uint64) {
	for _, failure := range report.Failures {
		message := fmt.Sprintf("task %q s%d pc%d: %s", failure.ID, failure.ScriptID, failure.PC, failure.Diag.Error())
		core.Logf("yuris: %s", message)
		// Keep the main failure (or first child failure) for the host if the
		// chain later drains. Do not stop unrelated title/scenario tasks.
		if failure.Main || s.taskFailure == "" {
			s.taskFailure = message
		}
		if s.recorder != nil {
			d := diag.AtScript(failure.Diag, fmt.Sprintf("s%d", failure.ScriptID), int(failure.PC), "")
			s.recorder.RecordDiag(frame, d)
		}
	}
	for _, d := range diags {
		if d.Severity == diag.SeverityFatal {
			core.Logf("yuris: fatal %s", d.Error())
		}
	}
	if report.ProgramExit != nil {
		s.terminalStep = core.StepFinished
		s.lastErr = ""
		core.Logf("yuris: program exit at tick=%d pumped=%d restart=%t", s.clockMS, report.CommandsPumped, report.ProgramExit.Restart)
		s.dumpTrace()
		return
	}
	if report.MainFinished && !s.mainFinished && report.LiveTasks > 0 {
		core.Logf("yuris: main task ended at tick=%d; continuing with %d live tasks", s.clockMS, report.LiveTasks)
	}
	s.mainFinished = s.mainFinished || report.MainFinished
	if !s.mainFinished || report.LiveTasks != 0 {
		return
	}
	s.lastErr = s.taskFailure
	if s.taskFailure != "" {
		s.terminalStep = core.StepFaulted
	} else {
		s.terminalStep = core.StepFinished
	}
	core.Logf("yuris: task chain drained at tick=%d pumped=%d err=%q", s.clockMS, report.CommandsPumped, s.lastErr)
	s.dumpTrace()
}

func (s *Session) waitingForTextClick() bool {
	// TextWaiting 也用于仍在逐字显示的文本段，不能在那时停掉宿主时钟。
	text := s.vm.Text()
	return text != nil && text.OutputMode() == 1 && text.ClickWaiting() && s.vm.Scheduler().TextWaiting()
}

// mappedStep is the same read-only projection used by the frame and command
// APIs. Only the frame pump may transition the session to a terminal state.
func (s *Session) mappedStep() core.Step {
	if s.vm == nil {
		return core.StepFaulted
	}
	if s.terminalStep != core.StepContinue {
		return s.terminalStep
	}
	if s.vm.MoviePlaying() {
		return core.StepAwaitMovie
	}
	if len(s.vm.Dialogs()) > 0 {
		return core.StepAwaitName
	}
	if s.waitingForTextClick() {
		return core.StepAwaitInput
	}
	return core.StepContinue
}

// --- 目录解析 ---

func readSavePathType(dir string) int64 {
	data, err := os.ReadFile(filepath.Join(dir, "yssfs.dat"))
	if err != nil {
		return 0
	}
	return int64(format.SavePathType(data))
}

// Detect translation encoding only from actual WORD payloads. Expression
// operands, resource names and encrypted bytes do not carry the dialogue's codec.
func detectScriptCodec(vm *rt.Vm) (format.Codec, bool) {
	tables := vm.Tables()
	type candidate struct {
		id    uint32
		texts uint32
	}
	var candidates []candidate
	for id, e := range tables.Boot.Scripts.Entries {
		if e.TextCount != 0 && e.TextCount != ^uint32(0) {
			candidates = append(candidates, candidate{uint32(id), e.TextCount})
		}
	}
	sort.SliceStable(candidates, func(a, b int) bool { return candidates[a].texts > candidates[b].texts })

	const maxScripts, maxSamples, maxCommands = 8, 16 << 10, 65536
	var sample []byte
	remaining := maxCommands
	for _, c := range candidates[:min(len(candidates), maxScripts)] {
		sf, d := tables.LoadScript(vm.Source(), c.id)
		if d.Code != "" || sf == nil {
			continue
		}
		for pc := 0; pc < sf.GroupCount() && remaining > 0; pc++ {
			remaining--
			if pc >= len(sf.Commands) || sf.Commands[pc] != "WORD" {
				continue
			}
			windows := sf.GroupWindows(pc)
			if len(windows) != 0 {
				if word := sf.WindowPayload(&windows[0]); len(word)+len(sample) <= maxSamples {
					sample = append(sample, word...)
				}
			}
			if len(sample) >= 2048 {
				break
			}
		}
		if len(sample) >= 2048 || remaining == 0 {
			break
		}
	}
	nonASCII := 0
	for _, b := range sample {
		if b >= 0x80 {
			nonASCII++
		}
	}
	if nonASCII < 32 || len(sample) < 64 {
		return format.CodecCp932, false
	}
	decision := vfs.DetectEncoding(sample, nil)
	if !decision.Decisive {
		return format.CodecCp932, false
	}
	return decision.Codec()
}
