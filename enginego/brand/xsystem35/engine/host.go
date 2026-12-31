// 宿主适配：把 VM 实现成 core.Engine。
//
// 对应上游 xsystem35.c 的 main/初始化顺序，以及 nact.c 的主循环。区别在于
// 窗口/音频/输入由 Flutter 宿主提供，这里只做状态编排。
package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"kizuna/enginego/brand/xsystem35/ald"
	"kizuna/enginego/brand/xsystem35/gfx"
	"kizuna/enginego/core"
)

// frameRate 是引擎默认刷新率；System35 没有固定帧率，宿主按 60Hz tick。
const frameRate = 60

// 确认 Engine 满足 core.Engine。
var _ core.Engine = (*Engine)(nil)

// Open 定位游戏数据并初始化整台 VM（不带额外目录）。
func (e *Engine) Open(dir string) (core.Info, error) {
	return e.OpenExtras(dir, nil, "")
}

// OpenExtras 是 core.OpenerExtras：cacheDir 由宿主给出，用于音频物化与临时文件。
func (e *Engine) OpenExtras(dir string, extraDirs []string, cacheDir string) (core.Info, error) {
	gameDir, ok := ald.FindGameDir(gameDirPath(dir))
	if !ok {
		// 有些光盘镜像解包后多一层子目录；extraDirs 里可能藏着真正的数据根。
		for _, extra := range extraDirs {
			if d, ok := ald.FindGameDir(gameDirPath(extra)); ok {
				gameDir, ok = d, true
				break
			}
		}
		if !ok {
			return core.Info{}, fmt.Errorf("xsystem35: no System35 data (*SA.ALD / xsystem35.gr) in %s", dir)
		}
	}
	if e.DRI != nil {
		_ = e.Close()
	}
	e.GameDir = gameDir
	e.DRI = ald.NewManager()
	e.Files = ald.GameResource{}
	e.SavePath = ""
	opened := false
	defer func() {
		if !opened {
			_ = e.Close()
		}
	}()

	saveDir := gameDir
	if !dirWritable(gameDir) {
		// 只读的游戏目录（共享存储/SELinux）退回应用缓存；.asd 与 .msgskip
		// 都写这里，缓存被清掉会丢存档，所以优先游戏目录。
		if cacheDir == "" {
			cacheDir = os.TempDir()
		}
		saveDir = filepath.Join(cacheDir, "xsystem35-save")
	}
	if err := ensureDir(saveDir); err != nil {
		return core.Info{}, err
	}

	files, err := ald.LoadGameResource(gameDir, "xsystem35.gr", saveDir)
	if err != nil {
		return core.Info{}, err
	}
	e.Files = *files
	// 防御性归一化：C 版本依赖进程 CWD 就是游戏目录；Go 进程没有 chdir，
	// 所有相对路径都必须显式拼到游戏目录上（ALD 层可能已经解析过，幂等）。
	resolve := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(gameDir, p)
	}
	for typ := range e.Files.GameFile {
		for i := range e.Files.GameFile[typ] {
			e.Files.GameFile[typ][i] = resolve(e.Files.GameFile[typ][i])
		}
	}
	for i := range e.Files.SaveFile {
		e.Files.SaveFile[i] = resolve(e.Files.SaveFile[i])
	}
	e.Files.AIN = resolve(e.Files.AIN)
	e.Files.WAI = resolve(e.Files.WAI)
	e.Files.BGI = resolve(e.Files.BGI)
	e.Files.SACT01 = resolve(e.Files.SACT01)
	e.Files.Init = resolve(e.Files.Init)
	e.Files.MsgSkip = resolve(e.Files.MsgSkip)
	for i := range e.Files.ALK {
		e.Files.ALK[i] = resolve(e.Files.ALK[i])
	}
	e.Files.SavePath = resolve(e.Files.SavePath)
	for typ := 0; typ < ald.DRIFileTypeMax; typ++ {
		cnt := e.Files.Count[typ]
		if cnt == 0 {
			continue
		}
		names := e.Files.GameFile[typ][:cnt]
		if err := e.DRI.Init(typ, names, true); err != nil {
			return core.Info{}, err
		}
	}
	if e.Files.Count[ald.DRIFileSCO] == 0 {
		return core.Info{}, fmt.Errorf("xsystem35: no scenario data (*SA.ALD)")
	}
	if e.Files.SavePath != "" {
		e.SavePath = e.Files.SavePath
	}
	if e.SavePath != "" {
		// QE/LE 等命令按原版规则在存档目录里做大小写不敏感查找。
		e.fcInit(e.SavePath)
	}
	e.CacheDir = cacheDir
	if e.CacheDir == "" {
		e.CacheDir = filepath.Join(saveDir, ".xsystem35-cache")
	}
	if abs, err := filepath.Abs(e.CacheDir); err == nil {
		e.CacheDir = abs
	}
	if err := ensureDir(e.CacheDir); err != nil {
		return core.Info{}, err
	}

	e.AGS = gfx.NewAGS()
	e.cursorType = 1
	e.cgInit()

	if err := e.slInit(); err != nil {
		return core.Info{}, fmt.Errorf("xsystem35: scenario page 0: %w", err)
	}
	e.legacyEncoding = gameTextEncoding(e.Files.Init)
	e.resetScriptState()
	e.menuInit()

	e.AIN = AIN{}
	e.VarNames = nil
	e.MsgSkip = MsgSkip{}
	if e.Files.AIN != "" {
		e.s39ainInit(e.Files.AIN)
	}
	e.msgSkipInit(e.Files.MsgSkip)

	e.cdTrack, e.cdNextLoop, e.cdMaxTrack, e.s3xMusicCurrentNo = 0, 0, 0, 0
	if e.Music != nil {
		loader := func(kind, no int) []byte {
			data, err := e.DRI.Get(kind, no)
			if err != nil || data == nil {
				return nil
			}
			// 复制后立刻释放：mmap 的数据在音频层异步解码期间可能被换页。
			out := append([]byte(nil), data.Bytes...)
			data.Release()
			return out
		}
		if err := e.Music.Init(e.CacheDir, loader); err != nil {
			e.logWarning("music init failed: %v", err)
		}
		if e.Files.WAI != "" {
			if data, err := os.ReadFile(e.Files.WAI); err == nil {
				e.Music.LoadWAI(data)
			}
		}
		if e.Files.BGI != "" {
			if data, err := os.ReadFile(e.Files.BGI); err == nil {
				e.Music.LoadBGI(data)
			}
		}
		e.cdUsesArchive = e.DRI.MaxNo(ald.DRIFileBGM) > 0
		e.cdPlaylist = nil
		if e.cdUsesArchive {
			e.cdMaxTrack = e.DRI.MaxNo(ald.DRIFileBGM) + 1
		} else {
			e.cdPlaylist = loadCDPlaylist(gameDir)
			for track := range e.cdPlaylist {
				e.cdMaxTrack = max(e.cdMaxTrack, track)
			}
		}
	}

	e.startTime = time.Now()
	e.nowMS, e.hostNowMS, e.lastMusicTick = 0, 0, 0
	e.maybeStartVM()
	opened = true

	info := e.Info()
	core.Logf("xsystem35: open %s (%dx%d) s380=%v", gameDir, info.Width, info.Height, e.IsS380)
	return info, nil
}

// Info 返回静态信息。
func (e *Engine) Info() core.Info {
	w, h := 640, 480
	if e.AGS != nil {
		w, h = e.AGS.ViewArea.W, e.AGS.ViewArea.H
	}
	return core.Info{
		Width:      w,
		Height:     h,
		Title:      "xsystem35",
		Version:    "kizuna-xsystem35/1.0",
		SceneCount: 0,
		EntryCount: 1,
	}
}

// CurrentStep 实现 core.StepReporter。
func (e *Engine) CurrentStep() core.Step { return e.Step }

// Start 开始执行。System35 只有一个入口（剧本第 0 页），entry 仅用于宿主重启时区分。
func (e *Engine) Start(entry uint32) (core.Step, error) {
	if !e.vmStarted {
		return core.StepFaulted, fmt.Errorf("xsystem35: not open")
	}
	if entry != 0 {
		// 非 0 入口在上游不存在；回到第 0 页头部，而不是假装启动了别的剧本。
		_ = e.slJmpFar(0)
	}
	return e.submitBudget(nil, commandBudget)
}

// Run 推进 VM 最多 budget 条命令，直到阻塞或预算耗尽。
func (e *Engine) Run(budget uint32) (core.Step, error) {
	if !e.vmStarted {
		return core.StepFaulted, fmt.Errorf("xsystem35: not open")
	}
	b := int(budget)
	if b <= 0 {
		b = commandBudget
	}
	return e.submitBudget(nil, b)
}

// Advance 对应玩家点击/回车推进。
func (e *Engine) Advance() (core.Step, error) {
	if !e.vmStarted {
		return core.StepFaulted, fmt.Errorf("xsystem35: not open")
	}
	return e.submitBudget(&inputEvent{kind: evAdvance}, commandBudget)
}

// Choose 选择一个选择肢（0 基）。
func (e *Engine) Choose(index uint32) (core.Step, error) {
	if !e.selChoose(index) {
		return e.Step, nil
	}
	return e.submitBudget(&inputEvent{kind: evChoice, choice: int(index)}, commandBudget)
}

// Pointer 处理指针事件。op 约定与 core.Engine 相同：
// 0=移动 1=按下 2=抬起 3=点击 4=右键 6=拖动。
func (e *Engine) Pointer(op uint32, x, y int32) (core.Step, error) {
	if !e.vmStarted {
		return core.StepFaulted, fmt.Errorf("xsystem35: not open")
	}
	return e.submitBudget(&inputEvent{kind: evPointer, pointerOp: op, x: x, y: y}, commandBudget)
}

// PressKey 实现 core.KeyReceiver。code 是全仓约定的 VK 风格键码，
// 第 16 位为抬起标志；System3.x 的 enum keycode 正好也是 VK，因此一一对应。
func (e *Engine) PressKey(code uint32) (core.Step, error) {
	if !e.vmStarted {
		return core.StepFaulted, fmt.Errorf("xsystem35: not open")
	}
	down := code&0x10000 == 0
	return e.submitBudget(&inputEvent{kind: evKey, key: code & 0xffff, keyDown: down}, commandBudget)
}

// Wheel 实现 core.WheelReceiver：正 delta 向下滚。
func (e *Engine) Wheel(delta int32) (core.Step, error) {
	if !e.vmStarted {
		return core.StepFaulted, fmt.Errorf("xsystem35: not open")
	}
	return e.submitBudget(&inputEvent{kind: evWheel, wheel: delta}, commandBudget)
}

// submitBudget 是 submit 的带预算版本。
func (e *Engine) submitBudget(ev *inputEvent, budget int) (core.Step, error) {
	if !e.vmStarted {
		e.startVM()
	}
	e.hostNowMS = e.clockNow()
	// 音频层的淡出/等待按真实时间推进；用增量而不是绝对值，读档后时钟
	// 即使跳变也不会把淡出一次性推完。
	if e.Music != nil {
		delta := e.hostNowMS - e.lastMusicTick
		if delta < 0 {
			delta = 0
		}
		if delta > 0 {
			e.Music.Tick(delta)
			e.lastMusicTick = e.hostNowMS
		}
	}
	e.reqCh <- vmRequest{budget: budget, event: ev, nowMS: e.hostNowMS}
	resp := <-e.respCh
	return resp.step, resp.err
}

// clockNow 返回 VM 时钟（毫秒）。startTime 为零（测试）时用注入的 hostNowMS。
func (e *Engine) clockNow() int64 {
	if e.startTime.IsZero() {
		return e.hostNowMS
	}
	return time.Since(e.startTime).Milliseconds()
}

// stopVM 丢弃当前执行栈并让协程退出。
func (e *Engine) stopVM() {
	if !e.vmStarted {
		return
	}
	// 先置退出标记：取消请求处理完后 vmLoop 会看到它并返回，
	// 不会再去接收下一条请求（否则第二次握手会永远等不到响应）。
	e.vmQuit = true
	e.reqCh <- vmRequest{cancel: true, nowMS: e.clockNow()}
	<-e.respCh
	e.vmStarted = false
}

// Close 释放资源。
func (e *Engine) Close() error {
	// 先停掉 VM 协程，避免它继续持有剧本页或画布。
	e.stopVM()
	e.msgSkipSync()
	if e.Music != nil {
		e.Music.Exit()
	}
	if e.ScoFile != nil {
		e.ScoFile.Release()
		e.ScoFile = nil
	}
	if e.DataTableFile != nil {
		e.DataTableFile.Release()
		e.DataTableFile = nil
	}
	e.SCO, e.DataTableAddr = nil, nil
	e.gpxSfFreeAll()
	if e.DRI != nil {
		e.DRI.Close()
		e.DRI = nil
	}
	return nil
}

// Compose 把 8/16/24bpp 画布展开成宿主使用的 BGRA，写进 dst。
func (e *Engine) Compose(dst unsafe.Pointer, n int) (bool, error) {
	if e.AGS == nil || e.AGS.DIB == nil || dst == nil {
		return false, nil
	}
	view := e.AGS.ViewArea
	if view.Empty() || n/4/view.W < view.H {
		return false, nil
	}
	out := unsafe.Slice((*byte)(dst), view.W*view.H*4)
	e.AGS.ToBGRA(out)
	e.AGS.DrawCursorBGRA(out, e.mouseX, e.mouseY)
	return true, nil
}

// ComposeFrame 实现 core.RasterFrameComposer。
//
// 与 Compose 是同一份实现：OpRun 的批处理路径会在响应里附带真实画布尺寸，
// 所以游戏用 WW 改变分辨率后宿主能在一个坏帧之后重新分配缓冲。
func (e *Engine) ComposeFrame(dst unsafe.Pointer, n int) (bool, error) {
	return e.Compose(dst, n)
}

// ComposeWritesBGRA 确认普通合成与批量光栅帧都直接写出 BGRA。
func (e *Engine) ComposeWritesBGRA() bool { return true }

// TextRuns 实现 core.TextRunReporter。
func (e *Engine) TextRuns() []core.TextRun {
	if e.AGS == nil {
		return nil
	}
	return e.AGS.ViewTextRuns()
}

// Scenes 没有鉴赏目录（System35 的 CG 鉴赏由脚本自己实现）。
func (e *Engine) Scenes() []core.Scene { return nil }

// Slots 列出 26 个原版存档槽。
func (e *Engine) Slots() []core.Slot {
	out := make([]core.Slot, 0, saveMaxNumber)
	for i := 0; i < saveMaxNumber; i++ {
		slot := core.Slot{Index: uint32(i), Title: fmt.Sprintf("Slot %d", i+1)}
		if e.Files.SaveFile[i] == "" {
			out = append(out, slot)
			continue
		}
		if st, err := os.Stat(e.Files.SaveFile[i]); err == nil && st.Size() > 0 {
			slot.Exists = true
			slot.SavedAt = st.ModTime().Format("2006-01-02 15:04")
			slot.Summary = fmt.Sprintf("%d KB", (st.Size()+1023)/1024)
		}
		out = append(out, slot)
	}
	return out
}

// Save 写槽位。.asd 本身不含标题；标题由宿主界面维护。
func (e *Engine) Save(slot uint32, title string) error {
	if slot >= saveMaxNumber {
		return fmt.Errorf("xsystem35: save slot %d out of range", slot)
	}
	if st := e.saveSaveAll(int(slot)); st != saveSaveOK1 {
		return fmt.Errorf("xsystem35: save failed (status %d)", st)
	}
	e.msgSkipSync()
	return nil
}

// Load 读槽位：先丢弃当前执行栈，再恢复 VM 状态并继续。
func (e *Engine) Load(slot uint32) (core.Step, error) {
	if slot >= saveMaxNumber {
		return core.StepFaulted, fmt.Errorf("xsystem35: save slot %d out of range", slot)
	}
	if e.vmStarted {
		// 旧命令栈里的局部状态无法与存档合并，必须整体丢弃。
		e.reqCh <- vmRequest{cancel: true, nowMS: e.clockNow()}
		<-e.respCh
	}
	if st := e.saveLoadAll(int(slot)); st != saveLoadOK {
		return core.StepFaulted, fmt.Errorf("xsystem35: load failed (status %d)", st)
	}
	e.lastMessage = ""
	// 存档里的窗口信息已恢复，但文字层是内存状态：清空后由脚本重画。
	if e.AGS != nil {
		e.AGS.ClearTextRect(gfx.Rect{W: e.AGS.WorldWidth, H: e.AGS.WorldHeight})
	}
	return e.submitBudget(nil, commandBudget)
}

// AssetSize 返回素材字节数。path 可以是游戏目录下的相对路径，或 ALD 里的
// "类型:编号"（如 "cg:12"）。
func (e *Engine) AssetSize(path string) int {
	if data, release := e.readAsset(path); data != nil {
		size := len(data)
		release()
		return size
	}
	return 0
}

// ReadAsset 把素材读进宿主缓冲。
func (e *Engine) ReadAsset(path string, dst unsafe.Pointer, n int) int {
	if dst == nil || n <= 0 {
		return 0
	}
	data, release := e.readAsset(path)
	if data == nil {
		return 0
	}
	defer release()
	if len(data) > n {
		data = data[:n]
	}
	copy(unsafe.Slice((*byte)(dst), n), data)
	return len(data)
}

// readAsset 解析 "cg:12" / "wave:3" 或文件路径。
func (e *Engine) readAsset(path string) ([]byte, func()) {
	if kind, no, ok := parseAssetRef(path); ok && e.DRI != nil {
		data, err := e.DRI.Get(kind, no)
		if err != nil || data == nil {
			return nil, func() {}
		}
		return data.Bytes, data.Release
	}
	full := path
	if !filepath.IsAbs(full) && e.GameDir != "" {
		full = filepath.Join(e.GameDir, path)
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return nil, func() {}
	}
	return raw, func() {}
}

// parseAssetRef 解析 "名字:编号"。
func parseAssetRef(path string) (kind, no int, ok bool) {
	name, num, found := strings.Cut(path, ":")
	if !found {
		return 0, 0, false
	}
	switch strings.ToLower(name) {
	case "sco", "scenario":
		kind = ald.DRIFileSCO
	case "cg", "graphics":
		kind = ald.DRIFileCG
	case "wave", "pcm":
		kind = ald.DRIFileWAVE
	case "midi":
		kind = ald.DRIFileMIDI
	case "data":
		kind = ald.DRIFileDATA
	case "rsc", "resource":
		kind = ald.DRIFileRSC
	case "bgm":
		kind = ald.DRIFileBGM
	default:
		return 0, 0, false
	}
	n := 0
	for i := 0; i < len(num); i++ {
		if num[i] < '0' || num[i] > '9' {
			return 0, 0, false
		}
		n = n*10 + int(num[i]-'0')
	}
	return kind, n, true
}

// Audio 取走本帧的音频事件。
func (e *Engine) Audio() []core.AudioEvent { return e.drainAudio() }

// Text 返回最近一条对白（转成 UTF-8 交给宿主）。
func (e *Engine) Text() core.TextState {
	return core.TextState{Speaker: "", Text: e.toUTF8(e.lastMessage), Awaiting: uint32(e.Step)}
}

// Choices 在当前选择肢等待时返回元素，宿主据此绘制选择层。
func (e *Engine) Choices() []core.Choice {
	if e.Step != core.StepAwaitChoice || !e.Sel.Active {
		return nil
	}
	out := make([]core.Choice, len(e.Sel.Elements))
	for i := range e.Sel.Elements {
		out[i] = core.Choice{Name: e.toUTF8(e.Sel.Elements[i].Text), Value: int32(i)}
	}
	return out
}

// State 返回状态快照。
func (e *Engine) State() core.State {
	st := core.State{
		PC:                   uint32(e.CurrentAddr),
		Scene:                uint32(e.Page),
		Animating:            e.Step == core.StepWait,
		WaitMs:               uint32(e.waitMS),
		MessageWindowVisible: true,
		EngineMessageWindow:  true,
		HostRequest:          e.hostRequest,
		HostRequestSerial:    e.hostSerial,
		CeaseSkip:            e.MsgSkip.Flags&msgskipStopOnMenu != 0,
		SkipUnread:           e.MsgSkip.Flags&msgskipStopOnUnseen != 0,
		AutoWait:             50,
	}
	if e.Step == core.StepAwaitName {
		prompt := e.PromptDialog()
		st.AwaitingName = prompt.Active
		st.NamePrompt = prompt.Title
		st.PromptMaxLength = uint32(max(0, prompt.MaxLength))
	}
	return st
}

// TextList 返回捕获的文本历史与 .ain 消息名表，供翻译/检索。
func (e *Engine) TextList() []core.TextUnit {
	out := e.TextLogEntries()
	for i, msg := range e.AIN.Msgs {
		out = append(out, core.TextUnit{ID: fmt.Sprintf("ain:%d", i), File: "System39.ain", Text: e.toUTF8(msg)})
	}
	return out
}

// LastError 返回最近错误。
func (e *Engine) LastError() string { return e.LastErr }

// Checkpoint 实现 core.Checkpointer：把消息已读位图落盘。
// 宿主在切后台/退出时调用，避免 .msgskip 只在 Close 时才写。
func (e *Engine) Checkpoint() error {
	e.msgSkipSync()
	return nil
}

// hostRequestCmd 登记一个宿主动作（设置/退出等）。
func (e *Engine) hostRequestCmd(cmd string) {
	e.hostRequest = cmd
	e.hostSerial++
}

// dirWritable 通过实际写一个探针文件判断目录可写。
func dirWritable(dir string) bool {
	file, err := os.CreateTemp(dir, ".kizuna-write-*")
	if err != nil {
		return false
	}
	_ = file.Close()
	_ = os.Remove(file.Name())
	return true
}
