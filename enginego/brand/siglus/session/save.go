package session

// 新存档使用原版槽位布局。slotFile 保留旧 Kizuna 槽位的读取兼容。

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

const (
	slotMagic            = "KIZUNA-SIGLUS2" // 旧版本，仅读取兼容
	slotMagicV1          = "KIZUNA-SIGLUS1" // 旧版本，仅读取兼容
	slotMagicPrefix      = "KIZUNA-SIGLUS"
	slotExt              = ".kzs"
	defaultHostSlotCount = 20
	defaultSlot          = 0
	legacyEndSlot        = 99
)

var errSlotNotFound = errors.New("siglus: save slot not found")

// slotPayload 去掉文件头魔数（V1/V2 均为 14 字节），返回 gob 负载。
// 没有可识别文件头时原样返回，交给后面的解码/魔数校验报错。
func slotPayload(data []byte) []byte {
	for _, magic := range []string{slotMagic, slotMagicV1} {
		if bytes.HasPrefix(data, []byte(magic)) {
			return bytes.TrimSuffix(data[len(magic):], []byte("\n"))
		}
	}
	return data
}

// validSlotMagic 接受本格式的任意小版本头（V1/V2 的 Magic 字段）。
func validSlotMagic(magic string) bool {
	return strings.HasPrefix(magic, slotMagicPrefix)
}

// 存档目录：<root>/savedata（与原引擎同名），不存在时新建。
func (s *Session) saveDir() string {
	dir := filepath.Join(s.root, "savedata")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (s *Session) slotPath(slot uint32) string {
	// Older Kizuna releases stored the first end save as kizuna099.kzs,
	// regardless of its original file number. Keep that file associated
	// with the end save and give the actual slot 99 a distinct path.
	if slot == uint32(s.endSaveBase()) {
		legacy := filepath.Join(s.saveDir(), "kizuna099"+slotExt)
		if _, err := os.Stat(legacy); !os.IsNotExist(err) {
			return legacy
		}
	} else if slot == legacyEndSlot {
		return filepath.Join(s.saveDir(), "kizuna0099"+slotExt)
	}
	return filepath.Join(s.saveDir(), fmt.Sprintf("kizuna%03d%s", slot, slotExt))
}

type slotFile struct {
	Magic     string
	Version   uint32
	Title     string
	SavedAt   string
	Speaker   string
	Text      string
	SceneNo   int
	SceneName string
	PC        int
	IntStack  []int32
	StrStack  []string
	ElmPoints []int
	UserProps map[uint16]vm.UserPropCell
	RNGState  uint32
	Stage     *stage.Snapshot
	Counters  []counterSlot
	BGM       *bgmSlot

	// V2 新增字段。V1 文件解码时这些字段为零值，读取端据此区分"未存"
	// 与"存了空"，不覆盖当前会话状态——这是 V1 兼容的关键，勿删检查。
	ReadFlags         []readFlagEntry
	HasReadFlags      bool
	CgFlags           []int32
	BgmFlags          []bool
	IntProps          map[uint32]map[int32]int64
	StrProps          map[uint32]map[int32]string
	IntLists          map[uint32][]int32
	StrLists          map[uint32][]string
	MessageVisible    bool
	HasMessageVisible bool
	AudioPos          []core.AudioPosition
	MoviePos          []core.PlaybackMoviePosition
	MoviePath         string
	MovieSerial       uint32
	ThumbWidth        int
	ThumbHeight       int
	ThumbPixelsRGBA   []byte

	// V2 追加：原版槽位头等价字段（GET_SAVE_FULL_MESSAGE / APPEND_*）。
	AppendDir  string
	AppendName string
	FullText   string
	// HasAppend 区分"旧 V1/V2 文件没存 append"与"存了空 append"：为 false
	// 时读档保持会话当前 append（Select.ini 首项），为 true 时按槽位值切换。
	HasAppend bool
	// G00BufNames 是 G00BUF 槽位名清单（与原版 local 流同源，见 g00buf.go）。
	G00BufNames []string

	// V2 追加：VM 调用帧 / gosub 返回栈 / 场景用户属性作用域（原版 .sav
	// 孪生文件同源，见 originalsave.go）。gob 追加字段，旧文件读零值。
	Frames            []vm.CallFrame
	GosubReturns      []vm.GosubReturnSnapshot
	HasGosubReturns   bool
	SceneUserProps    map[int]map[uint16]vm.UserPropCell
	HasSceneUserProps bool
	LineNo            int32

	// 追加字段（gob 按名解码，旧文件读零值）：
	// Comment/Flags 与原版 .sav 头同源（SET_SAVE_COMMENT / GET_SAVE_VALUE），
	// SavedAtMS 是 SavedAt 的毫秒精度版本（SavedAt 字符串保持兼容不动）；
	// InnerSaves 是 INNER_SAVE 内存快照表在本槽位落盘的副本（见 innersave.go），
	// 让只有 .kzs、没有孪生 .sav 的读档也能恢复 inner 快照。
	Comment     string
	Flags       []int32
	SavedAtMS   int64
	InnerSaves  map[int32][]byte
	MouseCursor *slotMouseCursor
	Mwnd        *slotMwndState
}

type readFlagEntry struct {
	Scene  int
	Number int32
}

type counterSlot struct {
	Elapsed, Start, End, Duration int64
	Running, Real, Frame, Loop    bool
}

type bgmSlot struct {
	Name           string
	Serial         uint32
	Sample, Volume int64
	Loop, Paused   bool
}

// saveSlot 把当前 VM 状态写盘。
func (s *Session) saveSlot(slot uint32, title string) error {
	return s.saveSlotWithMedia(slot, title, nil, nil)
}

// SaveWithMedia accepts the common host API. The native Siglus layout stores
// its sound state and movie timers, independent of the host decoder serials.
func (s *Session) SaveWithMedia(slot uint32, title string, audio []core.AudioPosition, movies []core.PlaybackMoviePosition) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil {
		return errNotOpen
	}
	return s.saveSlotWithMedia(slot, title, audio, movies)
}

var _ core.SlotMediaSaver = (*Session)(nil)

// saveSlotWithMedia 写盘（活状态，调用方必须持有 s.mu）。Flutter 公共 Save /
// SaveWithMedia 走这条：不做 SAVEPOINT 覆盖，保持既有行为。
func (s *Session) saveSlotWithMedia(slot uint32, title string, _ []core.AudioPosition, _ []core.PlaybackMoviePosition) error {
	var point *localSaveSnapshot
	if s.host != nil && s.host.hostMenuWait != nil && s.host.hostMenuWait.kind == "save" {
		// The host panel is the fallback for CALL_SAVE_MENU. A save made
		// there uses the story's savepoint, just like a scripted menu does.
		point = s.localSaveSnapshot
	}
	return s.saveSlotFromSource(slot, title, point)
}

// saveSlotWithSnapshot 用指定 SAVEPOINT 快照写盘（SYSCOM.SAVE/QUICK_SAVE/
// END_SAVE）。调用方必须持有 s.mu。snap 为 nil 时退回活状态，与
// saveSlotWithMedia 等价。
func (s *Session) saveSlotWithSnapshot(slot uint32, title string, _ []core.AudioPosition, _ []core.PlaybackMoviePosition, snap *localSaveSnapshot) error {
	return s.saveSlotFromSource(slot, title, snap)
}

// SAVEPOINT contains the story state before a scripted save menu opened.
func (s *Session) saveSlotFromSource(slot uint32, title string, snap *localSaveSnapshot) error {
	if !s.slotInRange(slot) {
		return fmt.Errorf("siglus: slot %d out of range", slot)
	}
	if s.vm == nil || s.host == nil {
		return errNotOpen
	}
	if err := s.writeOriginalSlot(slot, title, snap); err != nil {
		return err
	}
	s.writeNativeGlobalState()
	s.afterHostSlotAction()
	return nil
}

func (s *Session) loadSlot(slot uint32) error {
	if !s.slotInRange(slot) {
		return fmt.Errorf("siglus: slot %d out of range", slot)
	}
	if err := s.loadOriginalSlot(slot); !errors.Is(err, errSlotNotFound) {
		if err == nil {
			s.afterHostSlotAction()
		}
		return err
	}
	return s.loadLegacySlot(slot)
}

func (s *Session) loadLegacySlot(slot uint32) error {
	data, err := os.ReadFile(s.slotPath(slot))
	if err != nil {
		if os.IsNotExist(err) {
			return errSlotNotFound
		}
		return err
	}
	payload := slotPayload(data)
	var f slotFile
	if err := gob.NewDecoder(bytes.NewReader(payload)).Decode(&f); err != nil {
		return fmt.Errorf("siglus: decode slot %d: %w", slot, err)
	}
	if len(f.Counters) > 1<<16 {
		return fmt.Errorf("siglus: invalid counter list in slot %d", slot)
	}
	if len(f.ReadFlags) > 1<<16 {
		return fmt.Errorf("siglus: invalid read flag list in slot %d", slot)
	}
	if !validSlotMagic(f.Magic) {
		return fmt.Errorf("siglus: slot %d has unknown format", slot)
	}
	// 先校验目标 append 的字节码 PC 和舞台布局，再提交场景包切换。
	// 旧档没有 HasAppend 时沿用当前 append。
	appendDir, appendName := s.appendDir, s.appendName
	if f.HasAppend {
		appendDir, appendName = f.AppendDir, f.AppendName
	}
	sceneNo := f.SceneNo
	var install func()
	if s.pck != nil {
		resolved, commit, err := s.prepareSceneRestoreLocked(appendDir, appendName, f.SceneName, f.SceneNo, f.PC)
		if err != nil {
			return fmt.Errorf("siglus: slot %d: %w", slot, err)
		}
		install = commit
		sceneNo = resolved
	}
	if s.stage != nil && f.Stage != nil {
		if err := s.stage.RestoreWithAssetRoots(*f.Stage, time.Now(), s.assetRootsForAppend(appendDir)); err != nil {
			return fmt.Errorf("siglus: restore stage from slot %d: %w", slot, err)
		}
	}
	if install != nil {
		install()
	}
	s.resetTransientAfterSlotLoad()
	s.speaker, s.text = f.Speaker, f.Text
	if s.vm != nil {
		s.vm.RestoreState(vm.VMState{
			SceneNo: sceneNo, SceneName: f.SceneName, PC: f.PC, LineNo: f.LineNo,
			IntStack: f.IntStack, StrStack: f.StrStack,
			ElementPoints: f.ElmPoints, UserProps: f.UserProps,
			Frames: f.Frames, GosubReturns: f.GosubReturns, HasGosubReturns: f.HasGosubReturns,
			SceneUserProps: f.SceneUserProps, HasSceneUserProps: f.HasSceneUserProps,
		})
		h := s.host
		h.StackClear()
		h.rngState = f.RNGState
		h.clearMessageOnAdvance = false
		h.waitKind = waitMessage
		h.counterWait = counterThreshold{}
		h.counterClock = time.Now()
		h.counters = h.counters[:0]
		for _, c := range f.Counters {
			h.counters = append(h.counters, counter{
				elapsed: c.Elapsed, start: c.Start, end: c.End, duration: c.Duration,
				running: c.Running, real: c.Real, frame: c.Frame, loop: c.Loop,
			})
		}
		h.restoreSlotMedia(s.bgmSlotWithAudioPos(&f))
		s.restoreSlotExtended(&f)
		h.restoreSlotMwndText(f.Mwnd)
		// G00BUF 名清单随槽位恢复（与原版 local 流同源，见 g00buf.go）。
		if f.HasAppend || f.G00BufNames != nil {
			h.restoreG00Buffers(f.G00BufNames)
		}
	}
	// inner 快照随槽位回滚（槽位里没有 InnerSaves 的旧文件不动当前表）。
	if f.InnerSaves != nil {
		s.innerSaves = make(map[int32][]byte, len(f.InnerSaves))
		for idx, b := range f.InnerSaves {
			s.innerSaves[idx] = append([]byte(nil), b...)
		}
		s.syncInnerSaveMap()
	}
	s.afterHostSlotAction()
	return nil
}

func (s *Session) resetTransientAfterSlotLoad() {
	s.clearLocalSaveSnapshot()
	s.curSaveMsg, s.curSaveFullMsg = "", ""
	if h := s.host; h != nil {
		h.waitKind = waitNone
		h.releaseExcallStage()
		h.wipeWaitStage = nil
		h.cancelPointerPress()
		h.waitMwnd = nil
		h.buttonWaits = nil
		h.pendingButtons = nil
		h.cfgSetInt(vm.ELM_SYSCOM_GET_HIDE_MWND_ONOFF_FLAG, 0)
		h.backlogCheckpoints = nil
		h.latestBacklogCheckpoint = backlogSaveID{}
		h.pendingBacklogCheckpoint = nil
		delete(h.forms.extra, "selSaveStock")
		delete(h.forms.extra, "selSaveIDs")
		h.closeBacklogWindow()
		clear(h.forms.mwndTexts)
		h.textRev++
		h.globals.ExcallState = vm.ExcallState{}
	}
}

// bgmSlotWithAudioPos 在存档的 BGM 样本偏移基础上，用宿主回报的音频位置
// （同通道、同 serial）修正偏移；对不上时原样返回存档里的 bgmSlot。
func (s *Session) bgmSlotWithAudioPos(f *slotFile) *bgmSlot {
	if f == nil || f.BGM == nil || len(f.AudioPos) == 0 {
		if f == nil {
			return nil
		}
		return f.BGM
	}
	saved := *f.BGM
	for _, pos := range f.AudioPos {
		if pos.Channel != 0 && pos.Channel != 1 {
			continue
		}
		if saved.Serial != 0 && pos.Serial != saved.Serial {
			continue
		}
		file, _ := s.bgmResource(saved.Name)
		path, err := s.audioFile("bgm", file)
		if err != nil {
			break
		}
		if rate := soundtrackRate(path); rate > 0 {
			saved.Sample = int64(pos.PositionMS) * rate / 1000
		}
		break
	}
	return &saved
}

// restoreSlotExtended 在 VM/stage/媒体恢复后恢复 V2 扩展状态。
// 必须排在 restoreSlotMedia 之后：它先清掉旧影片状态，这里再装回存档的影片。
func (s *Session) restoreSlotExtended(f *slotFile) {
	h := s.host
	if h == nil || f == nil {
		return
	}
	settings := s.pullNativeConfig()
	h.restoreMouseCursor(f.MouseCursor)
	if f.HasMessageVisible {
		h.messageVisible = f.MessageVisible
	}
	if f.HasReadFlags {
		readFlags := make(map[readFlag]struct{}, len(f.ReadFlags))
		for _, entry := range f.ReadFlags {
			readFlags[readFlag{scene: entry.Scene, number: entry.Number}] = struct{}{}
		}
		h.readFlags = readFlags
	}
	// 表单状态只在槽位里有数据时覆盖：V1 槽位没有这些字段，不能把当前会话清掉。
	if forms := h.forms; forms != nil {
		if len(f.CgFlags) > 0 {
			forms.cgFlags = f.CgFlags
		}
		if len(f.BgmFlags) > 0 {
			forms.bgmFlags = f.BgmFlags
		}
		if len(f.IntProps) > 0 {
			forms.intProps = f.IntProps
		}
		if len(f.StrProps) > 0 {
			forms.strProps = f.StrProps
		}
		if len(f.IntLists) > 0 {
			forms.intLists = f.IntLists
		}
		if len(f.StrLists) > 0 {
			forms.strLists = f.StrLists
		}
	}
	// Legacy Kizuna slots include the SYSCOM property maps. Restore script
	// state from them without replacing current config.sav preferences.
	s.applyNativeConfig(settings)
	h.movie.startedAt = time.Time{}
	h.movie.positionMS, h.movie.loops, h.movie.progressKnown = 0, 0, false
	if f.MoviePath != "" {
		// PlaybackMoviePosition 只有位置没有路径，路径来自存档时一并存的 MoviePath。
		// serial 重新递增：宿主在 load 回执里把它当新的一条影片。
		h.movie.path = f.MoviePath
		h.movie.serial = h.allocateMovieSerial()
		h.movie.skip, h.movie.hasResult = false, false
		for _, pos := range f.MoviePos {
			if f.MovieSerial == 0 || pos.Serial == f.MovieSerial {
				h.movie.positionMS, h.movie.loops, h.movie.progressKnown = pos.PositionMS, pos.Loops, true
				h.movie.startedAt = time.Now()
				break
			}
		}
	}
}

func (h *hostBridge) restoreSlotMedia(saved *bgmSlot) {
	h.movie.path = ""
	h.movie.skip, h.movie.hasResult = false, false
	h.audioEvents = h.audioEvents[:0]
	h.soundEvent(soundStopAll, soundNoGroup, core.AudioEvent{})
	h.sound = soundState{
		nextSerial: h.sound.nextSerial,
		bgmVolume:  h.sound.bgmVolume, seVolume: h.sound.seVolume,
		voiceVolume: h.sound.voiceVolume,
	}
	if saved == nil || saved.Name == "" {
		return
	}
	// The slot restores the track and playback point. Its historic BGM
	// volume must not replace the player's current config.sav preference.
	op := vm.ELM_BGM_PLAY
	if saved.Paused {
		op = vm.ELM_BGM_READY
	}
	h.bgmCommand(op, []vm.Value{
		vm.StrValue(saved.Name),
		vm.NamedArg(1, vm.IntValue(boolInt(saved.Loop))),
		vm.NamedArg(3, vm.IntValue(saved.Sample)),
	}, false)
}

// slots exposes all ordinary slots configured for the title to the fallback
// picker. Keep the historical count for games without an explicit SAVE.CNT.
func (s *Session) slots() []core.Slot {
	out := make([]core.Slot, s.configuredSlotCount("SAVE.CNT", defaultHostSlotCount))
	for i := range out {
		out[i].Index = uint32(i)
	}
	if s.root == "" {
		return out
	}
	for i := range out {
		if f, ok := s.slotMetadata(uint32(i)); ok {
			out[i].Exists = true
			out[i].Title = f.Title
			out[i].SavedAt = f.SavedAt
			out[i].Summary = f.Text
		}
	}
	return out
}

// readSlotHeader 读槽位文件头（枚举列表用）。
func readSlotHeader(path string) (slotFile, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return slotFile{}, false
	}
	payload := slotPayload(data)
	var f slotFile
	if err := gob.NewDecoder(bytes.NewReader(payload)).Decode(&f); err != nil {
		return slotFile{}, false
	}
	if !validSlotMagic(f.Magic) {
		return slotFile{}, false
	}
	return f, true
}

func (s *Session) slotInRange(slot uint32) bool {
	// The host historically exposed the first 100 slots if SAVE.CNT was
	// unspecified. Script commands separately enforce the Gameexe ranges.
	return int64(slot) < max(s.endSaveBase()+s.endSaveCount(), s.configuredSlotCount("SAVE.CNT", 100))
}

func (s *Session) configuredSlotCount(key string, fallback int64) int64 {
	if s != nil && s.gameexe != nil {
		for _, k := range [...]string{"#" + key, key} {
			if n, ok := s.gameexe.GetI64(k); ok && n >= 0 {
				return min(n, 10000)
			}
		}
	}
	return fallback
}

func (s *Session) endSaveBase() int64 {
	return s.configuredSlotCount("SAVE.CNT", 10) + s.configuredSlotCount("QUICK_SAVE.CNT", 3)
}

func (s *Session) endSaveCount() int64 {
	return s.configuredSlotCount("END_SAVE.CNT", 1)
}

func (s *Session) originalSlotHeader(slot uint32) (format.OriginalSlotHeader, bool) {
	return s.originalHeaderForFileNo(int64(slot))
}

// originalHeaderForFileNo 直接按原版文件名号读头。
func (s *Session) originalHeaderForFileNo(fileNo int64) (format.OriginalSlotHeader, bool) {
	path := nativeSidecarPath(filepath.Join(s.root, "savedata"), fmt.Sprintf("%04d.sav", fileNo))
	f, err := os.Open(path)
	if err != nil {
		return format.OriginalSlotHeader{}, false
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return format.OriginalSlotHeader{}, false
	}
	header, err := format.ReadOriginalSlotHeader(f, stat.Size())
	return header, err == nil
}

// slotFileFromOriginalHeader 把原版头投影成 slotFile（列表/查询共用）。
func slotFileFromOriginalHeader(header format.OriginalSlotHeader) slotFile {
	savedAt := ""
	var savedAtMS int64
	if header.Year >= 1 && header.Month >= 1 && header.Month <= 12 && header.Day >= 1 && header.Day <= 31 {
		t := time.Date(int(header.Year), time.Month(header.Month), int(header.Day),
			int(header.Hour), int(header.Minute), int(header.Second), int(header.MS)*1000000, time.Local)
		savedAt = t.Format("2006-01-02 15:04:05.999")
		savedAtMS = t.UnixMilli()
	}
	return slotFile{
		Title: header.Title, SavedAt: savedAt, SavedAtMS: savedAtMS, Text: header.Message,
		FullText: header.FullMessage, AppendDir: header.AppendDir, AppendName: header.AppendName,
		Comment: header.Comment,
		Flags:   append([]int32(nil), header.Flags[:]...),
	}
}

func (s *Session) slotMetadata(slot uint32) (slotFile, bool) {
	if header, ok := s.originalSlotHeader(slot); ok {
		return slotFileFromOriginalHeader(header), true
	}
	return readSlotHeader(s.slotPath(slot))
}

// --- 原版孪生文件助手（SYSCOM COPY/CHANGE/DELETE_SAVE 与注释/Flags 落盘） ---

// Current 头布局偏移（与 format.EncodeOriginalSlotHeader 同源）：
// 10 个 i32（版本+日期时间）后是 7 个 256×u16 固定串（AppendDir、
// AppendName、Title、Message、FullMessage、Comment、Comment2），
// 然后 Flags[256]，最后 mainSize。合计 4652 字节。
const (
	origHeaderCurrentSize   = 4652
	origHeaderCommentOffset = 40 + 5*512
	origHeaderFlagsOffset   = 40 + 7*512
)

var slotFileExts = []string{"sav", "png", "bmp"}

func (s *Session) twinPath(slot int32, ext string) string {
	return nativeSidecarPath(s.saveDir(), fmt.Sprintf("%04d.%s", slot, ext))
}

func (s *Session) slotTwinCopy(src, dst int32) {
	if s == nil || src < 0 || dst < 0 {
		return
	}
	for _, ext := range slotFileExts {
		sp, dp := s.twinPath(src, ext), s.twinPath(dst, ext)
		data, err := os.ReadFile(sp)
		if err != nil {
			if !os.IsNotExist(err) {
				core.Logf("siglus: twin copy %s: %v", sp, err)
				continue
			}
			_ = os.Remove(dp)
			continue
		}
		if err := core.AtomicWrite(dp, data); err != nil {
			core.Logf("siglus: twin copy %s: %v", dp, err)
		}
	}
}

// slotTwinSwap exchanges native saves and their thumbnail files.
func (s *Session) slotTwinSwap(a, b int32) {
	if s == nil || a < 0 || b < 0 || a == b {
		return
	}
	for _, ext := range slotFileExts {
		pa, pb := s.twinPath(a, ext), s.twinPath(b, ext)
		tmp := pa + ".swap"
		_, errA := os.Stat(pa)
		aExists := errA == nil
		_, errB := os.Stat(pb)
		bExists := errB == nil
		if aExists {
			if err := os.Rename(pa, tmp); err != nil {
				core.Logf("siglus: twin swap %s: %v", pa, err)
				continue
			}
		}
		if bExists {
			if err := os.Rename(pb, pa); err != nil {
				core.Logf("siglus: twin swap %s: %v", pb, err)
			}
		} else {
			_ = os.Remove(pa)
		}
		if aExists {
			if err := os.Rename(tmp, pb); err != nil {
				core.Logf("siglus: twin swap %s: %v", pb, err)
			}
		} else {
			_ = os.Remove(pb)
		}
		_ = os.Remove(tmp)
	}
}

func (s *Session) slotTwinDelete(slot int32) {
	if s == nil || slot < 0 {
		return
	}
	for _, ext := range slotFileExts {
		p := s.twinPath(slot, ext)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			core.Logf("siglus: twin delete %s: %v", p, err)
		}
	}
	if err := os.Remove(s.slotPath(uint32(slot))); err != nil && !os.IsNotExist(err) {
		core.Logf("siglus: delete legacy slot %d: %v", slot, err)
	}
}

// patchOriginalSlotHeader atomically replaces the Current header field while
// retaining the packed payload. Older header layouts use different offsets.
func (s *Session) patchOriginalSlotHeader(slot int32, offset int, field []byte) (bool, error) {
	if slot < 0 {
		return false, errSlotNotFound
	}
	path := s.twinPath(slot, "sav")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	header, err := format.ReadOriginalSlotHeader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false, err
	}
	if header.HeaderSize() != origHeaderCurrentSize {
		return false, format.ErrUnsupportedLayout
	}
	copy(data[offset:], field)
	if err := core.AtomicWrite(path, data); err != nil {
		return false, err
	}
	return true, nil
}

// persistNativeSlotComment updates the fixed-width UTF-16 field in the native header.
func (s *Session) persistNativeSlotComment(slot int32, comment string) error {
	if s == nil {
		return errSlotNotFound
	}
	if s.host != nil && s.host.forms != nil && slot >= 0 {
		s.host.saveCommentMap()[uint32(slot)] = comment
	}
	units := utf16.Encode([]rune(comment))
	if len(units) > 255 {
		units = units[:255]
	}
	field := make([]byte, 512)
	for i, u := range units {
		binary.LittleEndian.PutUint16(field[i*2:], u)
	}
	savedSav, err := s.patchOriginalSlotHeader(slot, origHeaderCommentOffset, field)
	if err != nil {
		return err
	}
	if !savedSav {
		return errSlotNotFound
	}
	return nil
}

// nativeSlotFlags reads the 256 script-visible values from the slot header.
func (s *Session) nativeSlotFlags(slot int32) []int32 {
	out := make([]int32, 256)
	if s == nil || slot < 0 {
		return out
	}
	if header, ok := s.originalHeaderForFileNo(int64(slot)); ok {
		copy(out, header.Flags[:])
	} else if f, ok := readSlotHeader(s.slotPath(uint32(slot))); ok {
		copy(out, f.Flags)
	}
	return out
}

func (s *Session) storeNativeSlotFlags(slot int32, flags []int32) error {
	if s == nil {
		return errSlotNotFound
	}
	padded := origPadInts(flags, 256)
	field := make([]byte, 256*4)
	for i, v := range padded {
		binary.LittleEndian.PutUint32(field[i*4:], uint32(v))
	}
	savedSav, err := s.patchOriginalSlotHeader(slot, origHeaderFlagsOffset, field)
	if err != nil {
		return err
	}
	if !savedSav {
		return errSlotNotFound
	}
	return nil
}

// host 侧转发（syscom 命令在 hostBridge 上下文里调用，省得层层取 h.s）。
func (h *hostBridge) slotTwinCopy(src, dst int32) {
	if h != nil && h.s != nil {
		h.s.slotTwinCopy(src, dst)
	}
}

func (h *hostBridge) slotTwinSwap(a, b int32) {
	if h != nil && h.s != nil {
		h.s.slotTwinSwap(a, b)
	}
}

func (h *hostBridge) slotTwinDelete(slot int32) {
	if h != nil && h.s != nil {
		h.s.slotTwinDelete(slot)
	}
}

func (h *hostBridge) persistNativeSlotComment(slot int32, comment string) error {
	if h == nil || h.s == nil {
		return errSlotNotFound
	}
	return h.s.persistNativeSlotComment(slot, comment)
}

func (h *hostBridge) nativeSlotFlags(slot int32) []int32 {
	if h == nil || h.s == nil {
		return make([]int32, 256)
	}
	return h.s.nativeSlotFlags(slot)
}

func (h *hostBridge) storeNativeSlotFlags(slot int32, flags []int32) error {
	if h == nil || h.s == nil {
		return errSlotNotFound
	}
	return h.s.storeNativeSlotFlags(slot, flags)
}
