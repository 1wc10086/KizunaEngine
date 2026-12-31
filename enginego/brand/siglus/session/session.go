// Package session 是 Siglus 品牌的会话适配层：把 format（容器）与 vm（脚本
// 解释器）适配成 core.Engine（宿主协议）。
//
// 分层：
//   - format：Scene.pck / Gameexe / LZSS / G00 / DBS 等字节格式；
//   - vm：SCN 字节码虚拟机 + 属性空间 + 命令分派；
//   - 本包：打开流程、宿主泵（每帧推进一步）、状态快照、存读档、与 Flutter
//     之间的协议搬运；
//   - Flutter：画面呈现、平台字体画文字、平台音频/影片解码。
//
// Go 解码 G00 并投影舞台。Flutter 按需上传纹理并呈现图层。
package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

var errNotOpen = errors.New("siglus: session is not open")

// Session 实现 core.Engine 及其可选能力。
type Session struct {
	mu sync.Mutex

	root            string
	cacheDir        string
	assetRoots      []string
	appendEntries   []resource.SelectIniEntry
	extraAssetRoots []string
	mediaTempDir    string
	opened          bool
	disposed        bool

	info core.Info

	// 打开后的资源。
	pck             *format.ScenePck
	scenePckPath    string
	scenePckOptions format.ScenePckOptions
	gameexe         *format.GameexeConfig
	sceneSrc        *sceneSource
	nativeSave      nativeGlobalState
	// shakeTemplates 是 Gameexe SHAKE.n 步进表（SCREEN.SHAKE 用）。
	shakeTemplates [][]shakeStep
	// appendDir/appendName 跟随当前 Select.ini 项（存档头 APPEND_*）。
	appendDir, appendName string
	// 总游玩时长（秒）：playBase 为载入/设定时的累计，playStarted 计会话增量。
	playBase    int64
	playStarted time.Time
	// 原版 config.sav 状态（见 native_config.go）。
	nativeConfig  format.OriginalConfig
	configStat    os.FileInfo
	configBlocked bool

	// 解释器与宿主桥。
	vm   *vm.VM
	host *hostBridge
	// stage 是主（游戏）舞台；excall 是 EXCALL[1] 的独立舞台形态，ALLOC 时
	// 建立、FREE 时释放。两者共用图片仓库（纹理 ID 不撞车），对象/MWND/分组/
	// 效果各自独立，见 stage.NewExcallStage 与 excall.go。
	stage  *stage.Runtime
	excall *stage.Runtime

	// 当前步与错误。
	step    core.Step
	lastErr string

	// 启动/标题场景（Gameexe 的 START_SCENE/MENU_SCENE）。bootedMenu 区分
	// “已到过标题”：启动场景跑完（EOF/停机）且未到过标题时按原版回到
	// 标题，而不是直接 Finished（见 pump 的返回标题逻辑）。
	startScene string
	menuScene  string
	menuZ      int32
	bootedMenu bool

	// 文字/音频：VM 把 CD_TEXT 的结果交给 hostBridge，这里缓存并随状态发布。
	speaker string
	text    string

	// 鉴赏预览图：宿主 OpSetPreview 传入的最后一帧（呈现层暂不消费，仅保存）。
	preview    core.Frame
	previewSet bool

	// innerSaves 是 INNER_SAVE 的内存快照（序号 -> 原版 local 流字节）。
	// 由 innersave.go 维护：SYSCOM.INNER_SAVE 写入、INNER_LOAD/MSG_BACK_LOAD
	// 恢复，写原版 .sav 时作为 InnerStreams 落盘（见 originalsave.go）。
	innerSaves map[int32][]byte

	// SAVEPOINT（自动/显式）状态，见 savepoint.go：
	//   - pendingAutoSavepoint 是消息块起点挂起的自动存档点请求；
	//   - localSaveSnapshot 是最近一次快照（GLOBAL.SAVEPOINT / 自动块边界），
	//     SYSCOM.SAVE/QUICK_SAVE/END_SAVE 从它落盘而不是序列化当前菜单状态；
	//   - curSaveMsg/curSaveFullMsg 是当前消息块摘要（Rust current_save_message
	//     / current_save_full_message 的等价物）。
	pendingAutoSavepoint bool
	localSaveSnapshot    *localSaveSnapshot
	curSaveMsg           string
	curSaveFullMsg       string

	// 媒体探测缓存（movie.go/media_files.go）：OMV 剥离结果与时长按源路径缓存，
	// 避免每帧上报表面影片时重复 stat/解头。
	omvMaterialized map[string]string
	omvProbed       map[string]omvProbeInfo
	audioDuration   map[string]uint32
}

// 编译期接口断言。
var (
	_ core.Engine       = (*Session)(nil)
	_ core.OpenerExtras = (*Session)(nil)
	_ core.Closer       = (*Session)(nil)
	_ core.StepReporter = (*Session)(nil)
)

// New 建会话。
func New() *Session { return &Session{} }

// Open 实现 core.Engine。
func (s *Session) Open(dir string) (core.Info, error) {
	return s.OpenExtras(dir, nil, "")
}

// OpenExtras 打开游戏目录并装载 Scene.pck / Gameexe.dat。
func (s *Session) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	if dir == "" {
		return core.Info{}, errNotOpen
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return core.Info{}, fmt.Errorf("siglus: %s is not a directory", dir)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened {
		_ = s.closeLocked()
	}
	// 库扫描/播放传进来的可能是发行包外层目录（数据在 setupdata/gamedata
	// 这类子层）。先解析到真正的 exe 数据目录再往下走——后面所有路径
	// （Scene.pck/Gameexe/key.toml/素材根/savedata）都以它为基准，与
	// Rust 启动器把内层目录作为 project_dir 的契约一致。
	if resolved, ok := FindSiglusGameDir(dir); ok {
		if resolved != dir {
			core.Logf("siglus: data directory %s resolved to %s", dir, resolved)
		}
		dir = resolved
	}
	s.root = dir
	s.cacheDir = cacheDir
	s.appendEntries = resource.SelectIniEntries(dir)
	s.extraAssetRoots = append([]string(nil), extraDirs...)
	initialAppend := resource.SelectIniEntry{}
	if len(s.appendEntries) > 0 {
		initialAppend = s.appendEntries[0]
	}
	s.setActiveAppendLocked(initialAppend.Dir, initialAppend.Name)
	s.opened, s.disposed = false, false
	s.lastErr = ""
	s.step = core.StepContinue
	s.text, s.speaker = "", ""
	s.bootedMenu = false
	core.Logf("siglus: opening %s", dir)

	scenePath, gameexePath := resource.GameFiles(dir)
	if scenePath == "" {
		return core.Info{}, fmt.Errorf("siglus: Scene.pck not found under %s", dir)
	}
	hasGameexe := gameexePath != ""
	// 两份资源先整读进来：EXE 密钥解析（key.toml 校验/资源爆破）需要
	// 原始密文字节，且必须在任何解码之前完成，否则猜错密钥只会把
	// Gameexe 与每个场景块都解成乱码、错误定位在后面很难看出来。
	sceneRaw, rerr := os.ReadFile(scenePath)
	if rerr != nil {
		return core.Info{}, fmt.Errorf("siglus: read Scene.pck: %w", rerr)
	}
	var gameRaw []byte
	if hasGameexe {
		var gerr error
		gameRaw, gerr = os.ReadFile(gameexePath)
		if gerr != nil {
			return core.Info{}, fmt.Errorf("siglus: read Gameexe.dat: %w", gerr)
		}
	}
	var exeKey *[16]byte
	if hasGameexe && len(gameRaw) > 0 {
		exeKey = resolveExeKey(dir, gameexePath, gameRaw, sceneRaw)
	} else {
		// 没有 Gameexe 时仍可能只有场景包加了 exe 密钥：用空 Gameexe
		// 头走同一解析（模式字读取失败即降级为已配置密钥，不爆破）。
		exeKey = resolveExeKey(dir, "", nil, sceneRaw)
	}
	var gameexe *format.GameexeConfig
	if hasGameexe && strings.EqualFold(filepath.Ext(gameexePath), ".ini") {
		// An explicitly named INI is already configuration text. The DAT
		// decoder's text heuristic would reject legitimate small overrides.
		gameexe = format.GameexeFromText(decodeLooseText(gameRaw))
	} else if hasGameexe {
		raw := gameRaw
		opts := format.DefaultGameexeOptions()
		// key.toml 提供 per-game 密钥（可选）；exeKey 是已校验/已恢复的
		// 结论，优先级高于 key.toml 原始值（配置错误时恢复密钥为准）。
		if kt, kerr := format.LoadKeyTomlFromDir(dir); kerr == nil && kt != nil {
			if kt.HasExeKey16 {
				opts.ExeKey16 = kt.ExeKey16
				opts.HasExeKey16 = true
			}
			if len(kt.GameAngouCode) > 0 {
				opts.GameAngouCode = kt.GameAngouCode
				opts.HasGameCode = true
			}
			if len(kt.BaseAngouCode) > 0 {
				opts.BaseAngouCode = kt.BaseAngouCode
			}
			if len(kt.ChainOrder) > 0 {
				opts.ChainOrder = kt.ChainOrder
			}
		}
		if exeKey != nil {
			opts.ExeKey16 = *exeKey
			opts.HasExeKey16 = true
		}
		text, _, derr := format.DecodeGameexeDat(raw, &opts)
		if derr != nil {
			core.Logf("siglus: Gameexe.dat decode failed (%v); using defaults", derr)
		} else {
			gameexe = format.GameexeFromText(text)
		}
	}
	s.gameexe = gameexe
	s.shakeTemplates = loadShakeTemplates(gameexe)

	opt := format.ScenePckOptions{EasyAngou: format.SceneCode[:], Strings: format.StringsOverrideXor}
	if kt, kerr := format.LoadKeyTomlFromDir(dir); kerr == nil && kt != nil {
		opt.Strings = kt.OverrideStrings
	}
	if exeKey != nil {
		key := make([]byte, 16)
		copy(key, exeKey[:])
		opt.ExeAngou = key
	}
	// Lazy 模式：手机内存预算下只解密不解压，场景首次引用时才解。
	pck, perr := format.ScenePckLazyFromBytes(sceneRaw, opt)
	if perr != nil {
		return core.Info{}, fmt.Errorf("siglus: open Scene.pck: %w", perr)
	}
	s.pck = pck
	s.scenePckPath = scenePath
	s.scenePckOptions = opt
	s.sceneSrc = &sceneSource{pck: pck}

	// 启动场景：Gameexe 的 START_SCENE（缺省 _start）；标题场景为
	// MENU_SCENE（缺省 _menu），RETURNMENU 与启动场景跑完时用它。
	startScene := "_start"
	startZ := int32(0)
	s.menuScene, s.menuZ = "_menu", int32(0)
	if gameexe != nil {
		if scene, z, ok := gameexeSceneEntry(gameexe, "START_SCENE"); ok {
			startScene, startZ = scene, z
		}
		if scene, z, ok := gameexeSceneEntry(gameexe, "MENU_SCENE"); ok {
			s.menuScene, s.menuZ = scene, z
		}
	}
	s.host = newHostBridge(s)
	s.host.script.cursorNo = s.defaultMouseCursorNo()
	if err := s.initVM(startScene, startZ); err != nil {
		_ = s.closeLocked()
		return core.Info{}, err
	}
	// 启动期全局状态：先按 Gameexe 把定长标志表建好，再恢复上次会话的
	// 全局量（G/Z/M、已读标记、鉴赏解锁）。原版在第一个场景执行前完成
	// 这一步（load_global_save），否则脚本在首帧探查 FLAG.CNT 等状态
	// 时会看到空表。
	s.host.applyGameexeFlagDefaults()
	s.loadTablesLocked()
	s.loadNativeGlobalState()
	s.loadGlobalStateLocked()

	title := filepath.Base(dir)
	if t, ok := s.titleFromGameexe(); ok && t != "" {
		title = t
	}
	width, height := screenSize(gameexe)
	s.stage = stage.New(width, height, dir, s.assetRoots, gameexe)
	s.configureStage(s.stage)
	s.info = core.Info{
		Width:      width,
		Height:     height,
		Title:      title,
		Version:    "SiglusEngine",
		SceneCount: pck.SceneCount(),
		EntryCount: 0,
	}
	s.step = core.StepContinue
	s.opened = true
	core.Logf("siglus: opened %s (%dx%d, %d scenes), start %q, menu %q", scenePath, width, height, pck.SceneCount(), s.startScene, s.menuScene)
	return s.info, nil
}

// configureStage 把会话侧的舞台回调挂到一个 Runtime 上。主舞台与 EXCALL
// 独立舞台共用同一组回调（回调内部通过 h.s.active* 判定当前形态）。
func (s *Session) configureStage(rt *stage.Runtime) {
	if rt == nil {
		return
	}
	rt.SetPictureSeenHook(s.host.markPictureSeen)
	// MWND 链上的文本/选择/语音调用转交会话消息管线（见 mwnd_text.go）。
	// 按 runtime 注册闭包：显式 EXCALL 独立舞台的窗坐标落进自己的命名空间，
	// 不污染主窗；裸 GLOBAL/普通 CD_TEXT 仍走主窗。
	rt.SetMwndTextHook(func(stageIdx, idx int32, op int32, args []vm.Value) {
		s.host.mwndTextDispatch(rt == s.excall, stageIdx, idx, op, args)
	})
	// 窗口开/关/清理的生命周期回调：显示状态与动画时长阻塞（见 mwnd_anim.go）。
	rt.SetMwndHook(func(ev stage.MwndEvent) {
		s.host.onMwndEvent(rt == s.excall, ev)
	})
	// SET_BUTTON_CALL 按设置时场景快照（见 stage/button.go）。
	rt.SetSceneNameHook(func() string { return s.vm.SceneName() })
	// GROUP.SEL 进入选择等待（见 groupwait.go）——没有这条，标题菜单
	// 的 GET_DECIDED_NO 轮询会在单次 proc 内死循环。
	rt.SetGroupSelHook(func(stageIdx, idx int32, retForm int64) {
		s.host.onGroupSel(rt, stageIdx, idx, retForm)
	})
	rt.SetEmoteWaitHook(s.host.beginEmoteWait)
	rt.SetStageWaitHook(s.host.onStageWait)
	rt.SetMovieWaitHook(s.host.beginObjectMovieWait)
	rt.SetMovieFinishHook(s.host.onObjectMovieFinished)
	rt.SetFrameActionHook(s.host.objectFrameActionHook)
	// 普通 OBJECT 按钮的 5 状态动作模板（BUTTON.ACTION）来源。
	rt.SetButtonActionTable(s.host)
	rt.SetEmoteMouthHook(s.host.emoteMouth)
	rt.SetMwndHidden(s.host.mwndHidden())
	rt.SetMwndFilterARGB(s.host.mwndFilterConfig())
}

func (s *Session) initVM(sceneName string, z int32) error {
	cfg := vm.DefaultVMConfig()
	callFlagCount := vm.DefaultCallFlagCount
	if s.gameexe != nil {
		if n, ok := s.gameexe.GetI64("CALL_FLAG.CNT"); ok && n > 0 && n <= vm.MaxCallFlagCount {
			callFlagCount = int(n)
		}
	}
	no := s.pck.FindSceneNo(sceneName)
	if no < 0 {
		no = 0
		sceneName = s.pck.SceneName(no)
	}
	data := s.pck.SceneData(no)
	codec := vm.SceneCodecFromFormat(s.pck.Codec == format.SceneStringsXor)
	stream, err := vm.NewSceneStream(data, codec)
	if err != nil {
		return fmt.Errorf("siglus: scene stream for %q: %w", sceneName, err)
	}
	s.vm = vm.NewVM(cfg, stream, s.host, s.sceneSrc, callFlagCount)
	s.vm.SetSceneForStart(no, sceneName)
	s.startScene = sceneName
	if err := s.vm.StartScene(sceneName, z); err != nil {
		return fmt.Errorf("siglus: start scene %q at Z%d: %w", sceneName, z, err)
	}
	return nil
}

func (s *Session) titleFromGameexe() (string, bool) {
	if s.gameexe == nil {
		return "", false
	}
	// GAMENAME is the runtime title. Some Gameexe files use a nested key;
	// scan those in declaration order from newest to oldest.
	if title, _ := s.gameexe.GetUnquoted("GAMENAME"); strings.TrimSpace(title) != "" {
		return strings.TrimSpace(title), true
	}
	for i := len(s.gameexe.Entries) - 1; i >= 0; i-- {
		entry := &s.gameexe.Entries[i]
		if len(entry.KeyParts) == 0 || entry.KeyParts[len(entry.KeyParts)-1] != "GAMENAME" {
			continue
		}
		raw := entry.Value
		if len(entry.ValueItems) > 0 {
			raw = entry.ValueItems[0]
		}
		if title := strings.TrimSpace(trimQuotes(raw)); title != "" {
			return title, true
		}
	}
	// Keep the older aliases for Gameexe fixtures and translations using them.
	for _, key := range []string{"TITLE", "GAME_TITLE", "TITLE_STR"} {
		if v, ok := s.gameexe.GetUnquoted(key); ok && v != "" {
			return v, true
		}
	}
	return "", false
}

func (s *Session) defaultMouseCursorNo() int64 {
	if s.gameexe == nil {
		return -1
	}
	if no, ok := s.gameexe.GetI64("MOUSE_CURSOR.DEFAULT"); ok && no >= 0 && no < s.mouseCursorCount() {
		return no
	}
	return -1
}

// screenSize uses the script canvas size rather than the Android window size.
func screenSize(g *format.GameexeConfig) (int, int) {
	if g != nil {
		if entry, ok := g.GetEntry("SCREEN_SIZE"); ok && len(entry.ValueItems) >= 2 {
			w, wErr := strconv.ParseUint(strings.TrimSpace(trimQuotes(entry.ValueItems[0])), 10, 32)
			h, hErr := strconv.ParseUint(strings.TrimSpace(trimQuotes(entry.ValueItems[1])), 10, 32)
			if wErr == nil && hErr == nil && w > 0 && h > 0 && w <= 8192 && h <= 8192 {
				return int(w), int(h)
			}
		}
	}
	return screenWidth(g), screenHeight(g)
}

// screenWidth/screenHeight 从 Gameexe 读画布尺寸（缺省 1280×720）。
func screenWidth(g *format.GameexeConfig) int {
	if g != nil {
		if v, ok := g.GetI64("SCREEN.W"); ok && v > 0 && v <= 8192 {
			return int(v)
		}
		if v, ok := g.GetI64("WINDOW.W"); ok && v > 0 && v <= 8192 {
			return int(v)
		}
	}
	return 1280
}

func screenHeight(g *format.GameexeConfig) int {
	if g != nil {
		if v, ok := g.GetI64("SCREEN.H"); ok && v > 0 && v <= 8192 {
			return int(v)
		}
		if v, ok := g.GetI64("WINDOW.H"); ok && v > 0 && v <= 8192 {
			return int(v)
		}
	}
	return 720
}

func gameexeSceneEntry(g *format.GameexeConfig, key string) (string, int32, bool) {
	e, ok := g.GetEntry(key)
	if !ok {
		return "", 0, false
	}
	scene := ""
	if len(e.ValueItems) > 0 {
		scene = trimQuotes(e.ValueItems[0])
	} else {
		scene = trimQuotes(e.Value)
	}
	if scene == "" {
		return "", 0, false
	}
	var z int32
	if len(e.ValueItems) > 1 {
		z = parseInt(trimQuotes(e.ValueItems[1]))
	}
	return scene, z, true
}

func trimQuotes(s string) string {
	for len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	return s
}

func parseInt(s string) int32 {
	var out int32
	i := 0
	neg := false
	if len(s) > 0 && s[0] == '-' {
		neg = true
		i++
	}
	any := false
	for ; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		any = true
		out = out*10 + int32(c-'0')
	}
	if !any {
		return 0
	}
	if neg {
		return -out
	}
	return out
}

// Close 实现 core.Closer。
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closeLocked()
}

func (s *Session) closeLocked() error {
	// 关会话前落一次全局状态（正常退出路径的主要保存点）。
	if s.opened {
		s.writeNativeGlobalState()
	}
	s.pck = nil
	s.scenePckPath = ""
	s.scenePckOptions = format.ScenePckOptions{}
	s.vm = nil
	s.host = nil
	s.stage = nil
	s.excall = nil
	s.assetRoots = nil
	s.appendEntries = nil
	s.extraAssetRoots = nil
	if s.mediaTempDir != "" {
		_ = os.RemoveAll(s.mediaTempDir)
		s.mediaTempDir = ""
	}
	s.sceneSrc = nil
	s.gameexe = nil
	s.opened = false
	s.disposed = true
	return nil
}

// Info 实现 core.Engine。
func (s *Session) Info() core.Info { return s.info }

// Start 实现 core.Engine：从场景开头跑脚本，直到第一个会让出的命令。
func (s *Session) Start(entry uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if entry != 0 {
		return s.step, fmt.Errorf("siglus: unknown entry %d", entry)
	}
	return s.pump(), nil
}

// Run 实现 core.Engine：每次调用允许通过一个 DISP/FRAME 边界。
func (s *Session) Run(budget uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	s.host.resumeAfterRedraw = false
	return s.pump(), nil
}

func (s *Session) pump() (step core.Step) {
	defer func() {
		s.step = step
		// A settings scene may apply its changes and return at this frame
		// boundary. Persist the resulting state before the host can close or
		// suspend playback, including when the next VM wait is modal.
		if s.opened {
			s.persistNativeConfigIfChanged()
		}
	}()
	if s.step == core.StepFaulted {
		return core.StepFaulted
	}
	// 脚本已不在停机态（多半是刚读档恢复）时，旧的 END_GAME 标记作废，
	// 否则之后一次普通 EOF 也会被当成真结束而不再回标题。
	if s.host != nil && !s.vm.IsHalted() {
		s.host.gameEnded = false
	}
	if s.vm.IsHalted() {
		return core.StepFinished
	}
	if s.host.resumeAfterRedraw {
		return s.mapStep()
	}

	s.vm.TickFrame()
	// 悬停态随指针位置与舞台修订每帧刷新（对象移动到静止指针下也要更新
	// HIT 状态）；无变化时跳过整轮命中搜索（collect 是全树遍历）。
	s.host.refreshHoverTick()
	for {
		if s.processSyscomPending() {
			return s.mapStep()
		}
		s.host.drainPendingButtons()
		if s.processSyscomPending() || s.vm.IsBlocked() {
			return s.mapStep()
		}
		s.host.scriptNeedsPump = false
		s.vm.TakePendingSelPoint()
		if _, err := s.vm.RunScriptProc(16384); err != nil {
			s.lastErr = fmt.Sprintf("%s:%d (PC %#x): %v", s.vm.SceneName(), s.vm.LineNo(), s.vm.PC(), err)
			core.Logf("siglus: script error: %s", s.lastErr)
			return core.StepFaulted
		}
		s.host.finishExcallFree()
		s.drainRuntimeSaveLoadRequests()
		// EXCALL 系统场景的进入/返回（含返回步本身）都在本轮
		// RunScriptProc 的 proc 边界处停下。EXCALL[1] 现在是独立舞台形态，
		// 调用方舞台不再被系统场景触碰，故这里只需取走 VM 的 proc 请求位。
		s.syncExcallProc()
		// Resolve startup completion before publishing Finished. The
		// playback ticker treats a presented terminal frame as final.
		if s.vm.IsHalted() && s.shouldAutoReturnToMenu() {
			s.returnToMenuScene()
			if s.vm.IsHalted() {
				s.lastErr = fmt.Sprintf("siglus: could not start menu scene %q", s.menuScene)
				return core.StepFaulted
			}
			continue
		}
		return s.mapStep()
	}
}

// syncExcallProc 取走 VM 的 EXCALL proc 请求位。EXCALL[1] 现在是独立舞台
// 形态，系统场景不再触碰调用方舞台，故不再需要快照/恢复；但两位必须由宿主
// 取走（Rust take_script_proc_request/pop 同），否则 EXCALL.IS_EXCALL 之外的
// 消费方会误判。
func (s *Session) syncExcallProc() {
	h := s.host
	if h == nil || h.globals == nil {
		return
	}
	st := &h.globals.ExcallState
	st.ScriptProcRequested = false
	st.ScriptProcPopRequested = false
	h.syncMwndVisibility()
}

// snapshotExcallStage 保留旧入口：独立舞台下进入系统场景不再拍快照，只取走
// proc 请求位（泵也会取，幂等）。
func (s *Session) snapshotExcallStage() { s.syncExcallProc() }

// excallStageFormID 是 EXCALL[1] 私有舞台形态的链头码（normal^0x4000）。
func (s *Session) excallStageFormID() uint32 {
	return uint32(vm.ELM_GLOBAL_STAGE) ^ 0x4000
}

// stageForChain 按链头选择舞台形态（Rust current_stage_form_id）：EXCALL
// 本地链 → excall；其余（含 BACK/FRONT/NEXT 别名与普通 STAGE）→ 主舞台。
// A saved local reference must never resolve to the main stage after FREE.
func (s *Session) stageForChain(chain []int32) *stage.Runtime {
	if len(chain) > 0 && uint32(chain[0]) == s.excallStageFormID() {
		return s.excall
	}
	return s.stage
}

// activeButtonStage 对应 Rust active_button_stage_form_id：脚本处于 EXCALL
// 调用上下文时，只有 ALLOC 就绪才有舞台（否则没有任何按钮可点）；否则用主
// 舞台。返回 nil 表示当前不该有任何舞台按钮命中。
func (s *Session) activeButtonStage() *stage.Runtime {
	if s.host == nil {
		return s.stage
	}
	// GROUP.SEL stores the stage explicitly, independent of the active call.
	if s.host.waitKind == waitGroup && s.host.forms.groupWait != nil {
		return s.host.forms.groupWait.runtime
	}
	if s.host.menuStageActive() {
		if s.host.forms != nil && s.host.forms.excallReady {
			return s.excall
		}
		return nil
	}
	return s.stage
}

// activeWipeStage 对应 Rust active_wipe_stage_form_id：只看 ALLOC 就绪标志
// （不看 ex_call_flag），就绪时 WIPE 落在 EXCALL 舞台，否则主舞台。
func (s *Session) activeWipeStage() *stage.Runtime {
	if s.excall != nil && s.host != nil && s.host.forms != nil && s.host.forms.excallReady {
		return s.excall
	}
	return s.stage
}

// excallVisible 表示 EXCALL 独立舞台已分配、应参与合成树。按原版
// build_siglus_object_render_list，只要 stage_forms 里有 EXCALL 形态就进树，
// 与调用 flag 无关；ExCallFlag 只决定输入/按钮归属（见 activeButtonStage）。
func (s *Session) excallVisible() bool {
	return s.excall != nil
}

// restoreStageForReturnToSel 保留旧入口：独立舞台下恢复选择点不再需要补
// 舞台快照（EXCALL 从不改主舞台），只清掉 proc 请求位。
func (s *Session) restoreStageForReturnToSel() { s.syncExcallProc() }

// shouldAutoReturnToMenu 判定 VM 停机后是否应回游戏标题场景而不是
// 发布 Finished。基础条件沿用 shouldReturnToMenuOnHalt（restart.go：
// 启动场景跑完且未到过标题时进标题）；另外覆盖两类停机：
//   - 已到过标题后再次停在启动场景（特殊布局的跳板场景）；
//   - 停在 Gameexe 配置的系统场景（SAVE/LOAD/CONFIG/CANCEL/CLOSE）里：
//     这些场景被标题以 JUMP（而非 FARCALL）进入时，EOF 没有调用方
//     可返回，VM 停机；不回标题就以清完的舞台呈现 Finished，
//     playback 泵此后短路、画面永久黑屏无响应。
//
// 停在标题场景本身时不自动重启（会死循环：标题立刻再停一次），
// END_GAME 已确认时不回（真结束）。
func (s *Session) shouldAutoReturnToMenu() bool {
	if s.host != nil && s.host.gameEnded {
		return false
	}
	if s.shouldReturnToMenuOnHalt() {
		return true
	}
	if s.pck == nil || s.vm == nil || s.vm.SceneName() == s.menuScene {
		return false
	}
	if s.pck.FindSceneNo(s.menuScene) < 0 {
		return false
	}
	cur := s.vm.SceneName()
	if cur == s.startScene {
		return true
	}
	if s.gameexe != nil {
		for _, key := range []string{"SAVE_SCENE", "LOAD_SCENE", "CONFIG_SCENE", "CANCEL_SCENE", "CLOSE_SCENE"} {
			if name, _, ok := gameexeSceneEntry(s.gameexe, key); ok && name == cur {
				return true
			}
		}
	}
	return false
}

// mapStep 把 VM 状态映射为核心协议 step。
func (s *Session) mapStep() core.Step {
	switch {
	case s.vm.IsHalted():
		return core.StepFinished
	case s.host.titleMenuActive():
		return core.StepAwaitTitle
	case s.host.waitKind == waitMovie || s.host.waitKind == waitMovieObject:
		return core.StepAwaitMovie
	case s.host.forms.backlogActive:
		return core.StepWait
	case s.host.waitKind == waitModal:
		if s.host.hostMenuWait != nil && s.host.forms.prompt.kind == promptNone {
			return core.StepWait
		}
		return core.StepAwaitName
	case s.host.waitKind == waitSelection:
		return core.StepAwaitChoice
	case s.host.waitingForInput():
		return core.StepAwaitInput
	case s.host.blocked(), s.host.resumeAfterRedraw:
		return core.StepWait
	}
	return core.StepContinue
}

// Advance 实现 core.Engine：玩家点击推进。
func (s *Session) Advance() (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	s.host.keyDownSeen = true // Advance 是融合 down-up 的一拍（TIMEWAIT_KEY 配对口径）
	s.host.pressAdvance()
	return s.pump(), nil
}

// Choose 实现 core.Engine：选择肢选择。
func (s *Session) Choose(index uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if s.host.waitKind != waitSelection || uint64(index) >= uint64(len(s.host.choicesList)) {
		return s.step, nil
	}
	// SELBTN itemType=0 的项不可选（Disabled），宿主误点也不放行。
	if s.host.choicesList[index].Disabled {
		return s.step, nil
	}
	s.host.choose(s.host.choicesList[index].Value)
	return s.pump(), nil
}

// Pointer 实现 core.Engine。
func (s *Session) Pointer(op uint32, x, y int32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	s.host.recordPointer(op, x, y)
	s.host.pointer(op)
	if !s.host.scriptNeedsPump {
		return s.step, nil
	}
	return s.pump(), nil
}

// Scenes 实现 core.Engine：场景表来自 CGTABLE（见 gallery.go）。
func (s *Session) Scenes() []core.Scene {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scenesLocked()
}

// Slots 实现 core.Engine。
func (s *Session) Slots() []core.Slot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.slots()
}

// Save 实现 core.Engine（保存到会话保存目录）。
func (s *Session) Save(slot uint32, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return errNotOpen
	}
	return s.saveSlot(slot, title)
}

// Load 实现 core.Engine。
func (s *Session) Load(slot uint32) (core.Step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return core.StepFaulted, errNotOpen
	}
	if err := s.loadSlot(slot); err != nil {
		return s.step, err
	}
	s.lastErr = ""
	s.step = core.StepContinue
	s.host.resumeAfterRedraw = false
	return s.pump(), nil
}

// AssetSize/ReadAsset 实现 core.Engine：Siglus 的资源由 Flutter 侧按文件
// 直接读取（引擎不给字节），返回 0 表示"没有可下发资产"。
func (s *Session) AssetSize(path string) int                            { return 0 }
func (s *Session) ReadAsset(path string, dst unsafe.Pointer, n int) int { return 0 }

// Audio 实现 core.Engine：把 VM 产生的音频事件排空交给宿主。
func (s *Session) Audio() []core.AudioEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return nil
	}
	return s.host.drainAudio()
}

// Text 实现 core.Engine：正文只发逐字揭示已见部分（全量在 s.text 供存档头）。
func (s *Session) Text() core.TextState {
	s.mu.Lock()
	defer s.mu.Unlock()
	awaiting := uint32(s.step)
	text := s.text
	if s.host != nil {
		s.host.updateReveal(time.Now())
		s.host.syncGlobalTextFromMwnd()
		st := s.host.currentMwndText()
		text = revealedPrefix(st.text, st.revealLen)
	}
	return core.TextState{Speaker: s.speaker, Text: strings.ReplaceAll(text, "\a", "\n"), Awaiting: awaiting}
}

// Choices 实现 core.Engine：Siglus 的选择肢由表单状态机维护。
func (s *Session) Choices() []core.Choice {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return nil
	}
	return s.host.choices()
}

// State 实现 core.Engine。
func (s *Session) State() core.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	engineWindow := s.host != nil && (s.host.menuStageActive() && s.host.waitKind != waitSelection ||
		s.host.engineWindow && len(s.host.choicesList) == 0)
	// SELBTN 模板选项由引擎画在舞台上（底图+文字），宿主不能再用通用
	// ChoicesOverlay 盖一层，所以置 EngineMessageWindow 让 Flutter 的选项层
	// 与消息兜底层都让位，点击走引擎命中矩形。
	if s.host != nil && s.host.selbtnActive() {
		engineWindow = true
	}
	st := core.State{
		MessageWindowVisible: s.host != nil && s.host.messageVisible && !s.host.mwndHidden() && !s.host.menuStageActive(),
		// MWND 几何就绪且无选择肢浮层时由 TextRuns 画字，宿主不再叠兜底框（见 textruns.go）。
		EngineMessageWindow: engineWindow,
		Animating:           s.stage != nil && s.stage.Wiping(),
		// 本会话不保存“選択肢でスキップを解除する”设置项，按其它品牌默认开启；
		// 宿主只在选择肢步骤时实际停跳（player_notifier 的 stopForChoice）。
		CeaseSkip: true,
	}
	if s.vm != nil {
		st.PC = uint32(s.vm.PC())
		st.Scene = uint32(s.vm.SceneNo() + 1)
	}
	if s.host != nil {
		if s.stage != nil && s.host.mouseCursor.speedMS > 0 && s.stage.HasAnimatedMouseCursor() {
			st.Animating = true
		}
		st.Bgm = s.host.sound.bgmName
		st.WaitMs = s.host.remainingWaitMs()
		st.MessageUnread = s.host.messageUnread()
		st.SkipUnread = s.host.allowsUnreadSkip()
		if s.host.autoModeActive() {
			st.PlaybackModes |= core.PlaybackModeAuto
		}
		if s.host.readSkipActive() {
			st.PlaybackModes |= core.PlaybackModeSkip
		}
		// The history is projected by Go. BackLogActive is reserved for host overlays.
		st.HostRequest = s.host.hostRequest
		st.HostRequestSerial = s.host.hostRequestSerial
		if s.host.forms != nil && s.host.forms.prompt.kind != promptNone && !s.host.forms.prompt.hasResult {
			p := s.host.forms.prompt
			st.AwaitingName = p.kind == promptName
			st.PromptIsYesNo = p.kind == promptYesNo || p.kind == promptYesNoCancel
			st.NamePrompt = p.title
			if st.NamePrompt == "" && p.kind != promptName {
				st.NamePrompt = p.text
			}
			if p.kind == promptName && p.editTarget != nil && p.editTarget.maxLen > 0 {
				st.PromptMaxLength = uint32(p.editTarget.maxLen)
			}
		}
		// AutoWait 保持 0：本会话没有自动播放速度设置，宿主见 0 时退回
		// 文本长度公式；skipUnread 是另一项设置，已单独发布在 SkipUnread，
		// 不能拿它冒充速度值（1 会被宿主当成最慢档）。
	}
	return st
}

// TextList 实现 core.Engine。
//
// 优先返回脚本历史环（MSGBK 表单写入的实际播放记录）供宿主回溯界面
// 展示；历史环为空（脚本未使用 MSGBK 表单）时回退到全包字符串表——
// 那份数据翻译工具也在用，不能删。注意原版宿主回溯同样读历史环，
// 全包字符串表只是本引擎的兼容退路，不是原版语义。
func (s *Session) TextList() []core.TextUnit {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host != nil && s.host.forms != nil && s.host.forms.backlogActive {
		if units := s.msgbkTextUnitsLocked(); len(units) > 0 {
			return units
		}
		return s.host.backlogUnits()
	}
	if s.host != nil && s.host.forms != nil && s.host.forms.msgbk != nil {
		if units := s.msgbkTextUnitsLocked(); len(units) > 0 {
			return units
		}
	}
	if s.pck == nil {
		return nil
	}
	var out []core.TextUnit
	for no := 0; no < s.pck.SceneCount(); no++ {
		name := s.pck.SceneName(no)
		if name == "" {
			continue
		}
		cnt := s.pck.SceneStringCount(no)
		for id := 0; id < cnt; id++ {
			str, ok := s.pck.SceneString(no, id)
			if !ok || str == "" {
				continue
			}
			out = append(out, core.TextUnit{
				ID:   fmt.Sprintf("%s:%d", name, id),
				File: name,
				Text: str,
			})
		}
	}
	return out
}

// msgbkTextUnitsLocked 按历史环顺序导出已播放记录（图/KOE 条目无正文，跳过）。
func (s *Session) msgbkTextUnitsLocked() []core.TextUnit {
	st := s.host.forms.msgbk
	if st == nil || st.cntMax <= 0 || len(st.history) == 0 {
		return nil
	}
	var out []core.TextUnit
	for i := 0; i < st.cnt; i++ {
		e := st.history[(st.startPos+i)%st.cntMax]
		if e.kind != 2 && e.kind != 4 {
			continue
		}
		sceneName := ""
		if s.pck != nil && e.scnNo >= 0 && int(e.scnNo) < s.pck.SceneCount() {
			sceneName = s.pck.SceneName(int(e.scnNo))
		}
		id := ""
		if sceneName != "" {
			id = fmt.Sprintf("%s:%d", sceneName, e.lineNo)
		}
		if e.name != "" {
			out = append(out, core.TextUnit{ID: id, File: sceneName, Text: e.name})
		}
		if e.msg != "" {
			out = append(out, core.TextUnit{ID: id, File: sceneName, Text: e.msg})
		}
	}
	return out
}

// LastError 实现 core.Engine。
func (s *Session) LastError() string { return s.lastErr }

// CurrentStep 实现 core.StepReporter（让 OpFrame 不必再推进一步）。
func (s *Session) CurrentStep() core.Step { return s.step }
