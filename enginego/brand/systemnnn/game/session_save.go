package game

// 本文件移植原生会话快照（SnapshotMagic/SnapshotVersion）与槽位读写。
//
// 字段顺序尽量沿用参考 save_snapshot：魔数/版本、帧位置、模态、对白、
// 变量、窗口与跳过状态、回想、可选类、脚本控制字段、原生面板、VM、音频。
// 参考里由 renderer/PlayerBehavior 自己保存的部分在本移植暂不序列化：
// 图层可由脚本重建，文字节奏在恢复后重新开始。
//
// 槽位使用 sav/ 目录下的私有快照文件（见 SlotInfo）；PC 原生格式的
// 导入/导出在 pc_save_restore.go / pc_save_export.go。

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"kizuna/enginego/brand/systemnnn/game/panel"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// SlotInfo 是一个存档槽位的摘要。
type SlotInfo struct {
	Index   uint32
	Title   string
	SavedAt int64
	Summary string
	Exists  bool
	Corrupt bool
}

// scriptSnapshotWriter 把 save.SnapshotWriter 适配成 script.SnapshotWriter。
type scriptSnapshotWriter struct{ out *save.SnapshotWriter }

func (w scriptSnapshotWriter) WriteBool(value bool)         { w.out.Bool(value) }
func (w scriptSnapshotWriter) WriteUint8(value uint8)       { w.out.U8(value) }
func (w scriptSnapshotWriter) WriteWord(value script.Word)  { w.out.U32(uint32(value)) }
func (w scriptSnapshotWriter) WriteUint64(value uint64)     { w.out.U64(value) }
func (w scriptSnapshotWriter) WriteString(value string)     { w.out.String(value) }
func (w scriptSnapshotWriter) WriteSize(value, maximum int) { w.out.Size(value, maximum) }

// scriptSnapshotReader 把 save.SnapshotReader 适配成 script.SnapshotReader。
type scriptSnapshotReader struct{ in *save.SnapshotReader }

func (r scriptSnapshotReader) ReadBool() bool           { return r.in.Bool() }
func (r scriptSnapshotReader) ReadUint8() uint8         { return r.in.U8() }
func (r scriptSnapshotReader) ReadWord() script.Word    { return script.Word(r.in.U32()) }
func (r scriptSnapshotReader) ReadUint64() uint64       { return r.in.U64() }
func (r scriptSnapshotReader) ReadString() string       { return r.in.String() }
func (r scriptSnapshotReader) ReadSize(maximum int) int { return r.in.Size(maximum) }

// snapshotState 是读档的暂存区：全部字段校验通过后才提交给会话。
type snapshotState struct {
	wait            Wait
	endReason       EndReason
	script          string
	word            uint32
	remaining       uint32
	scriptCursor    int
	nextMessageType int

	dialogue DialogueState

	vars [VariableCount]script.Value

	windowType        int
	fontType          int
	nextWindow        int
	nextMessageSpeed  int
	nextMessageEffect int
	optionOff         int
	autoMessage       int
	cannotClick       int
	cannotSkip        int
	effectGate        bool
	messageHasVoice   bool
	messageVoiceMS    uint32
	speakingMS        uint32
	backlogVoices     [4]string
	remainder         uint32
	drawRemaining     uint32
	input             InputState
	mode              script.Value
	returnMode        script.Value
	skipActive        bool
	autoMode          script.Value

	period                uint32
	defaultPeriod         uint32
	layerVariables        [32]script.Value
	demoMode              int
	configMask            int
	filmName              string
	storyName             string
	choiceLimitMS         uint32
	choiceRemainingMS     uint32
	choiceAppearRemaining uint32

	layoutCommand uint32
	replacements  []string
	surname       string
	givenName     string
	choiceAuto    script.Value
	choiceSpecial script.Value

	randomState       uint32
	legacyRandomState uint32
	logLayout         uint8
	logVoices         uint8
	initialCalendar   bool

	skipFlags script.SkipFlags

	backlog []BacklogEntry

	faces      FaceSaveState
	hasFaces   bool
	cutin      save.CutinWords
	cutinClick bool
	omake      *save.OmakeWords

	renameLayers       uint32
	filmSkipEnabled    bool
	dialogueEffectType int
	scriptMouse        int

	hasModal        bool
	modal           ScriptModal
	modeBeforeModal script.Value

	nativePanel NativePanelRun
	audio       AudioSaveState

	chartRun    *nnnruntime.ChartRunState
	chartVisit  *ChartInteraction
	chartScroll int
}

// SaveSnapshot 把会话编码成原生快照字节。
func (s *Session) SaveSnapshot() []byte {
	if !s.snapshotModeOK() {
		s.warn("Cannot snapshot this game mode")
		return nil
	}
	writer := save.NewSnapshotWriter(64 * 1024)
	if err := s.writeSnapshot(writer, true); err != nil {
		s.warn("Snapshot: " + err.Error())
		return nil
	}
	return writer.Bytes
}

// writeSnapshot 编码一帧现场。includeBacklog 为 false 时只写回想容量，
// 这是回跳检查点：可见日志保留在原地，快照不复制整份日志。
func (s *Session) writeSnapshot(out *save.SnapshotWriter, includeBacklog bool) error {
	savePlace := s.externalPlace()
	wait := s.frame.Wait
	if savePlace {
		wait = WaitPlace
	}
	pendingModal := !savePlace && s.modalSavable()
	out.U32(SnapshotMagic)
	out.U32(SnapshotVersion)
	out.U8(uint8(clampInt(s.lastHeroine, 0, 255)))
	out.U32(uint32(s.frame.ScriptCursor))
	out.I32(int32(s.nextMessageType))
	out.U32(s.defaultPeriod)
	out.U8(uint8(wait))
	out.String(s.frame.Script)
	out.U32(s.frame.Word)
	out.U32(s.frame.RemainingFrames)
	if pendingModal {
		request := &s.frame.Modal
		out.I32(int32(request.Mode))
		out.I32(s.modeBeforeModal)
		out.Records(len(request.Arguments), 65536, func(i int) { out.I32(request.Arguments[i]) })
		out.I32(int32(request.Group))
		out.I32(int32(request.Page))
		out.I32(int32(request.Selection))
		if request.Mode == nnnruntime.ModeSelectChart && s.chartVisit != nil {
			out.I32(s.chartVisit.Visit.ScrollY)
			out.I32(s.chartVisit.Hit.Description)
			out.I32(s.chartVisit.PointerY)
		}
	}

	// dialogue_fields：与参考完全相同的字段顺序。
	d := &s.frame.Dialogue
	out.String(d.Script)
	out.String(d.Speaker)
	out.String(d.RawBytes)
	out.String(d.DisplayBytes)
	out.U32(d.MessageID)
	out.U32(d.TableIndex)
	out.U32(d.Command)
	out.U64(d.Sequence)
	out.I32(int32(d.WindowType))
	out.I32(int32(d.FontType))
	out.Bool(d.WindowVisible)

	for i := range s.vars {
		out.I32(s.vars[i])
	}
	out.I32(int32(s.windowType))
	out.I32(int32(s.fontType))
	out.I32(int32(s.nextWindow))
	out.I32(int32(s.nextMessageSpeed))
	out.I32(int32(s.optionOff))
	out.I32(int32(s.autoMessage))
	out.I32(int32(s.cannotClick))
	out.I32(int32(s.cannotSkip))
	out.Bool(s.effectGate)
	out.Bool(s.messageHasVoice)
	out.U32(s.messageVoiceMS)
	for i := range s.backlogVoices {
		out.String(s.backlogVoices[i])
	}
	out.U32(s.remainder)
	out.U32(s.drawRemaining)
	out.I32(int32(s.lastInput.MouseX))
	out.I32(int32(s.lastInput.MouseY))
	out.Bool(s.lastInput.Advance)
	out.Bool(s.lastInput.Held)
	out.U32(s.lastInput.Choice)
	out.I32(s.runtime.Mode())
	out.I32(s.runtime.ReturnMode())
	out.Bool(s.runtime.SkipActive())
	out.I32(s.runtime.GetSystemParameter(nnnruntime.ParamAutoMode))

	out.U32(s.period)
	for i := range s.layerVariables {
		out.I32(s.layerVariables[i])
	}
	out.I32(int32(s.frame.DemoMode))
	out.I32(int32(s.frame.ConfigMask))
	out.String(s.frame.FilmName)
	out.String(s.frame.StoryName)
	choiceLimit, choiceRemaining, choiceAppear := s.frame.ChoiceLimitMS, s.frame.ChoiceRemainingMS, s.choiceAppearRemaining
	if savePlace {
		choiceLimit, choiceRemaining, choiceAppear = 0, 0, 0
	}
	out.U32(choiceLimit)
	out.U32(choiceRemaining)
	out.U32(choiceAppear)

	out.U32(d.LayoutCommand)
	out.Records(len(s.replacements), 64, func(i int) { out.String(s.replacements[i]) })
	out.String(s.surname)
	out.String(s.givenName)
	if s.frame.HasSelection && !savePlace {
		out.I32(s.frame.Selection.AutoSelect)
		out.I32(s.frame.Selection.Special)
	} else {
		out.I32(0)
		out.I32(0)
	}

	out.U32(s.speakingMS)
	out.U32(s.randomState)
	out.U8(uint8(s.pcLogLayout))
	out.U8(uint8(s.pcLogVoices))
	out.Bool(s.initialCalendar)

	flags := s.GetSkipFlags()
	out.Bool(flags.SkipF4Mode)
	out.Bool(flags.SkipF5Mode)
	out.Bool(flags.SkipNextCommand)
	out.Bool(flags.SkipEffectCommand)
	out.Bool(flags.SkipToFilmEnd)

	if includeBacklog {
		out.Size(len(s.backlog), BacklogCapacity)
		for i := range s.backlog {
			line := &s.backlog[i]
			out.String(line.Speaker)
			out.String(line.Text)
			for j := range line.Voices {
				out.String(line.Voices[j])
			}
			out.I32(int32(line.Color))
			out.Bool(line.ConfigurationText)
		}
	} else {
		out.Size(0, BacklogCapacity)
	}

	// chart 运行态：参考格式用可选布尔 + 有界 records。
	if s.chartRun != nil {
		out.Bool(true)
		out.I32(int32(s.chartScroll))
		out.Records(len(s.chartRun.MoveRoad), nnnruntime.MaxProgressSlots, func(i int) {
			out.U8(s.chartRun.MoveRoad[i])
		})
		out.Records(len(s.chartRun.CanSelect), nnnruntime.MaxSelectionWords, func(i int) {
			out.U32(uint32(s.chartRun.CanSelect[i]))
		})
	} else {
		out.Bool(false)
	}

	out.Bool(s.faces.Enabled())
	if s.faces.Enabled() {
		state := s.faces.State()
		for i := range state.Words {
			out.I32(state.Words[i])
		}
		out.Bool(state.PinNext)
		out.I32(int32(state.SpeakerSide))
	}
	out.Bool(s.cutins.Enabled())
	if s.cutins.Enabled() {
		for i := range s.cutins.Words {
			out.I32(s.cutins.Words[i])
		}
		out.Bool(s.cutins.WaitClick)
	}
	out.Bool(s.omake != nil)
	if s.omake != nil {
		for i := range s.omake {
			out.I32(s.omake[i])
		}
	}

	out.U32(s.renameLayers)
	out.Bool(s.filmSkipEnabled)
	out.I32(int32(s.nextMessageEffect))
	out.I32(int32(d.EffectType))
	out.I32(int32(s.frame.ScriptMouse))

	// 原生面板：外层字段顺序保持不变，内部状态在 ByteString 里。
	out.Bool(s.nativePanel.Available())
	out.I32(int32(s.nativePanel.Mode()))
	out.U32(uint32(s.nativePanel.Command))
	out.U32(s.nativePanel.ArgumentCount)
	out.I32(int32(s.nativePanel.X))
	out.I32(int32(s.nativePanel.Y))
	out.I32(int32(s.nativePanel.Menu))
	out.Bool(s.nativePanel.Paused)
	out.ByteString(s.nativePanel.encodeState())

	// 简化音频状态：只有号/音量/语音名，不含 PCM。
	out.I32(s.audio.BGMNumber)
	out.I32(s.audio.BGMPlays)
	out.I32(s.audio.BGMVolume)
	for i := range s.audio.Sound {
		out.I32(s.audio.Sound[i])
	}
	for i := range s.audio.Voice {
		out.I32(s.audio.Voice[i])
	}
	for i := range s.audio.VoiceName {
		out.String(s.audio.VoiceName[i])
	}
	for i := range s.audio.VoiceSeen {
		out.U32(s.audio.VoiceSeen[i])
	}

	writer := scriptSnapshotWriter{out: out}
	if status := s.vm.SaveSnapshot(writer, true, true); !status.OK() {
		return errors.New(status.Detail)
	}
	if out.Err() != nil {
		return out.Err()
	}
	return nil
}

// Snapshot 返回当前可存档状态的快照。
func (s *Session) Snapshot() []byte {
	if !s.snapshotModeOK() {
		s.warn("Cannot snapshot this game mode")
		return nil
	}
	return s.SaveSnapshot()
}

// snapshotModeOK 复刻参考的 save_snapshot 模式校验。
func (s *Session) snapshotModeOK() bool {
	if s.hasUIMode || s.replayActive() {
		return false
	}
	wait := s.frame.Wait
	if wait <= WaitChoice || wait == WaitPlace {
		return true
	}
	if s.modalSavable() {
		return true
	}
	return wait == WaitNativePanel && s.nativePanel.Available()
}

// RestoreSnapshot 从原生快照恢复。
func (s *Session) RestoreSnapshot(data []byte) error {
	if s.hasUIMode || s.replayActive() {
		return errors.New("Cannot restore into a decorative or replay session")
	}
	reader := save.NewSnapshotReader(data)
	if err := s.readSnapshot(reader); err != nil {
		return err
	}
	// restore_snapshot 包装层：普通读档丢弃回跳检查点。
	s.clearJumps()
	return nil
}

func (s *Session) readSnapshot(in *save.SnapshotReader) error {
	var next snapshotState
	if magic := in.U32(); magic != SnapshotMagic {
		return errors.New("Unsupported native session snapshot")
	}
	if version := in.U32(); version != SnapshotVersion {
		return fmt.Errorf("Unsupported native session snapshot version %d", version)
	}
	lastHeroine := int(in.U8())
	if lastHeroine >= HeroineLimit {
		return errors.New("Invalid last heroine in snapshot")
	}
	next.scriptCursor = int(in.U32())
	next.nextMessageType = int(in.I32())
	next.defaultPeriod = in.U32()
	next.wait = Wait(in.U8())
	if next.wait > WaitNativePanel {
		return errors.New("Unsupported native session snapshot")
	}
	next.script = in.String()
	next.word = in.U32()
	next.remaining = in.U32()
	if next.wait == WaitModal {
		next.hasModal = true
		next.modal.Mode = nnnruntimeMode(in.I32())
		next.modeBeforeModal = in.I32()
		count := in.Size(65536)
		next.modal.Arguments = make([]script.Value, 0, count)
		for i := 0; i < count; i++ {
			next.modal.Arguments = append(next.modal.Arguments, in.I32())
		}
		next.modal.Group = int(in.I32())
		next.modal.Page = int(in.I32())
		next.modal.Selection = int(in.I32())
		if next.modal.Mode == nnnruntime.ModeSelectChart {
			state := newChartInteraction()
			state.Visit.Current = script.Value(next.modal.Selection)
			state.Visit.Page = script.Value(next.modal.Page)
			state.Hit.Candidate = script.Value(next.modal.Group)
			state.Visit.ScrollY = in.I32()
			state.Hit.Description = in.I32()
			state.PointerY = in.I32()
			next.chartVisit = &state
		}
	}

	d := &next.dialogue
	d.Script = in.String()
	d.Speaker = in.String()
	d.RawBytes = in.String()
	d.DisplayBytes = in.String()
	d.MessageID = in.U32()
	d.TableIndex = in.U32()
	d.Command = in.U32()
	d.Sequence = in.U64()
	d.WindowType = int(in.I32())
	d.FontType = int(in.I32())
	d.WindowVisible = in.Bool()

	for i := range next.vars {
		next.vars[i] = in.I32()
	}
	next.windowType = int(in.I32())
	next.fontType = int(in.I32())
	next.nextWindow = int(in.I32())
	next.nextMessageSpeed = int(in.I32())
	next.optionOff = int(in.I32())
	next.autoMessage = int(in.I32())
	next.cannotClick = int(in.I32())
	next.cannotSkip = int(in.I32())
	next.effectGate = in.Bool()
	next.messageHasVoice = in.Bool()
	next.messageVoiceMS = in.U32()
	for i := range next.backlogVoices {
		next.backlogVoices[i] = in.String()
	}
	next.remainder = in.U32()
	next.drawRemaining = in.U32()
	next.input.MouseX = int(in.I32())
	next.input.MouseY = int(in.I32())
	next.input.Advance = in.Bool()
	next.input.Held = in.Bool()
	next.input.Choice = in.U32()
	next.mode = in.I32()
	next.returnMode = in.I32()
	next.skipActive = in.Bool()
	next.autoMode = in.I32()

	next.period = in.U32()
	for i := range next.layerVariables {
		next.layerVariables[i] = in.I32()
	}
	next.demoMode = int(in.I32())
	next.configMask = int(in.I32())
	next.filmName = in.String()
	next.storyName = in.String()
	next.choiceLimitMS = in.U32()
	next.choiceRemainingMS = in.U32()
	next.choiceAppearRemaining = in.U32()

	next.layoutCommand = in.U32()
	count := in.Size(64)
	next.replacements = make([]string, 0, count)
	for i := 0; i < count; i++ {
		next.replacements = append(next.replacements, in.String())
	}
	next.surname = in.String()
	next.givenName = in.String()
	next.choiceAuto = in.I32()
	next.choiceSpecial = in.I32()

	next.speakingMS = in.U32()
	next.randomState = in.U32()
	next.logLayout = in.U8()
	next.logVoices = in.U8()
	next.initialCalendar = in.Bool()

	next.skipFlags.SkipF4Mode = in.Bool()
	next.skipFlags.SkipF5Mode = in.Bool()
	next.skipFlags.SkipNextCommand = in.Bool()
	next.skipFlags.SkipEffectCommand = in.Bool()
	next.skipFlags.SkipToFilmEnd = in.Bool()

	backlogCount := in.Size(BacklogCapacity)
	next.backlog = make([]BacklogEntry, 0, backlogCount)
	for i := 0; i < backlogCount; i++ {
		var line BacklogEntry
		line.Speaker = in.String()
		line.Text = in.String()
		for j := range line.Voices {
			line.Voices[j] = in.String()
		}
		line.Color = int(in.I32())
		line.ConfigurationText = in.Bool()
		next.backlog = append(next.backlog, line)
	}

	if in.Bool() {
		run := &nnnruntime.ChartRunState{}
		next.chartScroll = int(in.I32())
		in.Records(nnnruntime.MaxProgressSlots, func(int) { run.MoveRoad = append(run.MoveRoad, in.U8()) })
		in.Records(nnnruntime.MaxSelectionWords, func(int) {
			run.CanSelect = append(run.CanSelect, script.Word(in.U32()))
		})
		next.chartRun = run
	}

	next.hasFaces = in.Bool()
	if next.hasFaces {
		for i := range next.faces.Words {
			next.faces.Words[i] = in.I32()
		}
		next.faces.PinNext = in.Bool()
		next.faces.SpeakerSide = int(in.I32())
	}
	if in.Bool() {
		for i := range next.cutin {
			next.cutin[i] = in.I32()
		}
		next.cutinClick = in.Bool()
	}
	if in.Bool() {
		words := save.OmakeWords{}
		for i := range words {
			words[i] = in.I32()
		}
		next.omake = &words
	}

	next.renameLayers = in.U32()
	next.filmSkipEnabled = in.Bool()
	next.nextMessageEffect = int(in.I32())
	next.dialogueEffectType = int(in.I32())
	next.scriptMouse = int(in.I32())

	available := in.Bool()
	modeValue := int(in.I32())
	panelCommand := script.Word(in.U32())
	panelArguments := in.U32()
	panelX := int(in.I32())
	panelY := int(in.I32())
	panelMenu := int(in.I32())
	panelPaused := in.Bool()
	panelState := in.ByteString()
	if !available {
		modeValue = 0
	}
	if modeValue != 0 || len(panelState) != 0 {
		run, ok := decodeNativePanelState(panelState, modeValue, panelCommand, panelArguments,
			panelX, panelY, panelMenu, panelPaused)
		if !ok {
			return errors.New("Invalid native panel state in snapshot")
		}
		next.nativePanel = run
	}

	next.audio.BGMNumber = in.I32()
	next.audio.BGMPlays = in.I32()
	next.audio.BGMVolume = in.I32()
	for i := range next.audio.Sound {
		next.audio.Sound[i] = in.I32()
	}
	for i := range next.audio.Voice {
		next.audio.Voice[i] = in.I32()
	}
	for i := range next.audio.VoiceName {
		next.audio.VoiceName[i] = in.String()
	}
	for i := range next.audio.VoiceSeen {
		next.audio.VoiceSeen[i] = in.U32()
	}
	if in.Err() != nil {
		return in.Err()
	}

	// 字段级校验：与参考 read_snapshot_progress 的 invalid() 检查对应。
	if next.script == "" || len(next.script) > 255 || strings.IndexByte(next.script, 0) >= 0 {
		return errors.New("Invalid native session position")
	}
	if next.period == 0 || next.period > 1000 || next.remainder >= next.period {
		return errors.New("Invalid native session frame period")
	}
	if len(next.filmName) > 62 || len(next.storyName) > 62 {
		return errors.New("Invalid native session names")
	}
	if next.choiceRemainingMS > next.choiceLimitMS || next.choiceLimitMS > uint32(1<<31-1) {
		return errors.New("Invalid native session choice clock")
	}
	if next.dialogue.Sequence > uint64(1<<31-1) {
		return errors.New("Invalid native session dialogue")
	}
	if next.wait == WaitDraw && next.remaining != next.drawRemaining {
		return errors.New("Invalid native session draw wait")
	}
	for _, id := range next.layerVariables {
		if id < 0 || id >= script.Value(VariableCount) {
			return errors.New("Invalid layer variable binding")
		}
	}
	if next.hasFaces && (next.faces.SpeakerSide < -1 || next.faces.SpeakerSide > 1) {
		return errors.New("Invalid face side in snapshot")
	}
	if next.hasModal {
		switch next.modal.Mode {
		case nnnruntime.ModeSelectHeroin:
			if next.modal.Page < 0 || next.modal.Selection < 0 || next.modal.Group < 1 || next.modal.Group > 3 {
				return errors.New("Invalid saved heroine selection")
			}
		case nnnruntime.ModeSelectObject:
			if next.modal.Page != 0 || next.modal.Group < 1 || next.modal.Selection < 0 {
				return errors.New("Invalid saved object selection")
			}
		case nnnruntime.ModeSelectChart:
			if !s.configureChart() || next.chartVisit == nil || next.chartRun == nil {
				return errors.New("Invalid chart snapshot")
			}
			state := next.chartVisit
			visit := &state.Visit
			belongs := func(id script.Value) bool {
				if id == -1 {
					return true
				}
				node := s.chartGraph.Node(id)
				return node != nil && node.Page == visit.Page
			}
			if s.chartGraph.Node(visit.Current) == nil || s.chartGraph.Page(visit.Page) == nil ||
				visit.ScrollY < s.chartGraph.ScrollMin(visit.Page) || visit.ScrollY > s.chartGraph.ScrollLimit(visit.Page) ||
				state.PointerY < -1 || state.PointerY >= s.chartGraph.Setup().Height ||
				!belongs(state.Hit.Candidate) || !belongs(state.Hit.Description) {
				return errors.New("Invalid chart visit in snapshot")
			}
		default:
			return errors.New("Invalid saved modal mode")
		}
	}
	if next.wait != WaitChoice && (next.choiceLimitMS != 0 || next.choiceAppearRemaining != 0) {
		return errors.New("Unexpected selection clock")
	}
	if next.wait == WaitPlace {
		setup := s.placeConfig(next.mode)
		if setup == nil || setup.Result >= script.Word(VariableCount) {
			return errors.New("Invalid place selection mode in snapshot")
		}
	}
	if next.wait == WaitNativePanel && next.nativePanel.Mode() == 0 {
		return errors.New("Snapshot native panel mode is missing")
	}
	if next.nativePanel.Available() && next.wait != WaitNativePanel {
		return errors.New("Native panel exists outside its frame wait")
	}
	if next.nativePanel.Paused {
		// 快照不恢复外部系统菜单：与参考 load_snapshot 一样直接回到地图。
		values, ok := panel.ReadAssignmentValues(s.nativePanelVariables(&next.vars), s.assignmentSlowPattern)
		if !ok {
			return errors.New("Invalid saved assignment menu return")
		}
		area, ok := panel.Enter(panel.SelectionMode, values, next.nativePanel.Memory)
		if !ok {
			return errors.New("Invalid saved assignment menu return")
		}
		next.nativePanel.Area = area
		next.nativePanel.Memory = area.Memory()
		next.nativePanel.Input = nil
		next.nativePanel.X, next.nativePanel.Y = -1, -1
		next.nativePanel.Paused = false
		next.nativePanel.Menu = 0
		next.nativePanel.Dirty = true
		next.mode = script.Value(panel.SelectionMode)
	}
	if !nnnruntime.ValidText(next.surname, nnnruntime.RuntimeNameBytes) ||
		!nnnruntime.ValidText(next.givenName, nnnruntime.RuntimeNameBytes) {
		return errors.New("Invalid snapshot names")
	}
	if next.chartRun != nil {
		minimum := 0
		if s.legacyChartActive {
			minimum = -300
		}
		if next.chartScroll < minimum || next.chartScroll > 16*1024*1024 ||
			!s.configureChart() || !s.chartGraph.ValidRun(*next.chartRun) {
			return errors.New("Invalid chart run state in snapshot")
		}
	}
	if next.chartVisit != nil && next.chartRun == nil {
		return errors.New("Chart visit has no run state")
	}

	nextVM := s.makeScheduler()
	reader := scriptSnapshotReader{in: in}
	if status := nextVM.LoadSnapshot(reader, s.vm, true); !status.OK() {
		return errors.New(status.Detail)
	}
	if in.Err() != nil {
		return in.Err()
	}
	if next.hasModal {
		active := nextVM.GetVM(nextVM.ActiveMode())
		if active == nil || active.Identity() != next.script || uint32(active.GetPC()) != next.word {
			return errors.New("Snapshot modal does not match the VM")
		}
		command, ok := active.SavedUserCommand()
		mapped, mappedOK := s.modalCommands[command.Command]
		if !ok || !mappedOK || mapped != next.modal.Mode || next.mode != script.Value(next.modal.Mode) {
			return errors.New("Snapshot modal does not match the VM")
		}
	}
	// VM 现场匹配后才重建 chart 菜单；重建失败只关闭菜单，脚本从挂起点继续。
	if next.hasModal && next.modal.Mode == nnnruntime.ModeSelectChart {
		state := next.chartVisit
		read := s.chartVariables(&next.vars)
		slot := s.variableID(s.chartGraph.Setup().SlotVar)
		current, hasCurrent := read(s.chartGraph.Setup().SlotVar)
		if hasCurrent && current != state.Visit.Current {
			if !s.systemVariable(slot) {
				return errors.New("Chart visit differs from the saved current slot")
			}
			*state = newChartInteraction()
			state.Visit = s.chartGraph.BeginVisit(current, script.Value(next.chartScroll), read)
		}
		progress, hasProgress := s.chartProgress()
		if hasProgress {
			state.Hit.Access = s.chartGraph.Access(progress, *next.chartRun, state.Visit.Current,
				state.Hit.Candidate, read)
		}
		rebuilt := ScriptModal{Mode: next.modal.Mode, Arguments: next.modal.Arguments,
			Group: next.modal.Group, Page: next.modal.Page, Selection: next.modal.Selection}
		if !hasCurrent || !hasProgress || !s.chartViewModel.Ready(s.chartGraph, s.assets) ||
			!s.setChartPage(&rebuilt, *state, progress, *next.chartRun, read) {
			next.hasModal = false
			next.wait = WaitRunning
			next.mode = next.modeBeforeModal
			next.chartVisit = nil
		} else {
			next.modal = rebuilt
		}
	}

	// 校验通过，提交。
	s.lastHeroine = lastHeroine
	s.frame = FrameState{}
	s.frame.Wait = next.wait
	s.frame.Script = next.script
	s.frame.Word = next.word
	s.frame.RemainingFrames = next.remaining
	s.frame.Dialogue = next.dialogue
	s.frame.Dialogue.LayoutCommand = next.layoutCommand
	s.frame.Dialogue.EffectType = next.dialogueEffectType
	s.frame.DemoMode = next.demoMode
	s.frame.ConfigMask = next.configMask
	s.frame.FilmName = next.filmName
	s.frame.StoryName = next.storyName
	s.frame.ChoiceLimitMS = next.choiceLimitMS
	s.frame.ChoiceRemainingMS = next.choiceRemainingMS
	s.frame.ScriptMouse = next.scriptMouse
	if next.hasModal {
		next.modal.Request = s.newModalRequest()
		s.frame.Modal = next.modal
		s.frame.HasModal = true
	} else {
		s.frame.Modal = ScriptModal{}
		s.frame.HasModal = false
	}
	if next.wait == WaitChoice {
		active := nextVM.GetVM(nextVM.ActiveMode())
		if active != nil && active.PendingSelection() != nil {
			s.frame.Selection = *active.PendingSelection()
			s.frame.Selection.Options = append([]string(nil), s.frame.Selection.Options...)
			s.frame.Selection.Messages = append([]string(nil), s.frame.Selection.Messages...)
			s.frame.Selection.AutoSelect = next.choiceAuto
			s.frame.Selection.Special = next.choiceSpecial
			s.frame.HasSelection = true
			s.choiceSequence++
		}
	}
	s.vars = next.vars
	for i := FirstSystemVariable; i < s.systemVariableEnd && i < len(s.vars); i++ {
		s.vars[i] = 0
	}
	s.windowType = next.windowType
	s.fontType = next.fontType
	s.nextWindow = next.nextWindow
	s.nextMessageSpeed = next.nextMessageSpeed
	s.nextMessageEffect = next.nextMessageEffect
	s.optionOff = next.optionOff
	s.autoMessage = next.autoMessage
	s.cannotClick = next.cannotClick
	s.cannotSkip = next.cannotSkip
	s.effectGate = next.effectGate
	s.messageHasVoice = next.messageHasVoice
	s.messageVoiceMS = next.messageVoiceMS
	s.speakingMS = next.speakingMS
	s.backlogVoices = next.backlogVoices
	s.remainder = next.remainder
	s.drawRemaining = next.drawRemaining
	s.lastInput = next.input
	s.period = next.period
	s.layerVariables = next.layerVariables
	s.choiceAppearRemaining = next.choiceAppearRemaining
	s.replacements = next.replacements
	s.surname = next.surname
	s.givenName = next.givenName
	s.randomState = next.randomState
	if next.logVoices >= 1 && next.logVoices <= 8 {
		s.pcLogVoices = int(next.logVoices)
	}
	if next.logLayout <= uint8(save.PCLogLayoutMultiVoice) {
		s.pcLogLayout = save.PCLogLayout(next.logLayout)
	}
	s.initialCalendar = next.initialCalendar
	s.SetSkipFlags(next.skipFlags)
	s.backlog = next.backlog
	if next.hasFaces {
		s.faces.Restore(next.faces)
	} else if s.faces.Enabled() {
		s.faces.Reset()
	}
	s.cutins.Words = next.cutin
	s.cutins.WaitClick = next.cutinClick
	if next.omake != nil && s.omake != nil {
		*s.omake = *next.omake
	}
	s.renameLayers = next.renameLayers
	s.filmSkipEnabled = next.filmSkipEnabled
	s.audio = next.audio
	s.nativePanel = next.nativePanel
	if s.frame.Wait == WaitNativePanel && s.nativePanel.Available() {
		s.paintNativePanel(&s.nativePanel)
	}
	s.modeBeforeModal = next.modeBeforeModal
	s.waitBeforeModal = WaitRunning
	s.modalCaller = nil
	s.suspendedModal = nil
	s.resetMenuVisits()
	s.chartRun = next.chartRun
	s.chartVisit = next.chartVisit
	s.chartScroll = next.chartScroll
	s.chartTitleStory = nil
	s.hasPresentedPCThumbnail = false
	if s.chartRun != nil && s.chartGraph != nil {
		s.runtime.SetChartSelection(s.chartGraph.SlotCapacity(), s.chartRun.CanSelect, s.chartStorageLayout())
	}
	s.sampledClock = nil
	s.pendingVoice = false
	s.vm = nextVM
	s.pacing.SetFrame(int(s.period))
	s.pacing.Clear()
	s.runtime.SetModeValue(next.mode)
	s.runtime.SetReturnModeValue(next.returnMode)
	s.runtime.SetSkipActive(next.skipActive)
	s.runtime.SetSystemParameter(nnnruntime.ParamAutoMode, next.autoMode)
	if s.frame.Dialogue.LayoutCommand != 0 &&
		(s.frame.Wait == WaitDraw || s.frame.Wait == WaitOverlap ||
			(s.frame.Wait == WaitRunning && next.mode == script.Value(nnnruntime.ModePrintOverlap))) {
		s.frame.Dialogue.LayoutCommand = printCommand
	}
	if next.surname != "" || next.givenName != "" {
		surname, given := next.surname, next.givenName
		s.runtime.SetSystemName(&surname, &given)
	}
	if s.frame.HasModal {
		switch s.frame.Modal.Mode {
		case nnnruntime.ModeSelectHeroin:
			s.setupHeroine(&s.frame.Modal, s.frame.Modal.Selection-1)
		case nnnruntime.ModeSelectObject:
			saved := s.frame.Modal.Selection
			if s.setupObjects(&s.frame.Modal) && s.objectHoverValid(&s.frame.Modal, saved) {
				s.frame.Modal.Selection = saved
			}
		}
	}
	return nil
}

// nnnruntimeMode 只是 script.Value 到 RuntimeMode 的显式转换。
func nnnruntimeMode(value script.Value) nnnruntime.RuntimeMode {
	return nnnruntime.RuntimeMode(value)
}

// 槽位文件常量。
const (
	slotFileMagic   = "NNNSLOT1"
	slotFileVersion = 1
	slotFileExt     = ".nns"
	slotFilePrefix  = "slot"
	MaxSlotCount    = 4096
	maxSlotIndex    = MaxSlotCount - 1
)

// slotDirectory 返回 sav 目录；PC 存档布局由 save 包在后续适配层解析，
// 这里使用游戏根目录下的 sav/。
func (s *Session) slotDirectory() string { return filepath.Join(s.root, "sav") }

// slotPath 返回槽位文件路径。
func (s *Session) slotPath(slot uint32) string {
	return filepath.Join(s.slotDirectory(), fmt.Sprintf("%s%03d%s", slotFilePrefix, slot, slotFileExt))
}

// slotSummary 生成当前画面的短摘要。
func (s *Session) slotSummary() string {
	text := s.frame.Dialogue.DisplayBytes
	if text == "" {
		return ""
	}
	compact := compactMessage(text)
	if len(compact) > 254 {
		compact = compact[:254]
	}
	return compact
}

// Save 把当前会话写入槽位（私有快照格式）。
func (s *Session) Save(slot uint32, title string) error {
	if slot > maxSlotIndex {
		return fmt.Errorf("save slot is outside 0..%d", maxSlotIndex)
	}
	snapshot := s.SaveSnapshot()
	if len(snapshot) == 0 {
		return errors.New("Snapshot is unavailable in this mode")
	}
	if len(title) > 126 {
		title = title[:126]
	}
	summary := s.slotSummary()
	var header [28]byte
	copy(header[:8], slotFileMagic)
	binary.LittleEndian.PutUint32(header[8:], slotFileVersion)
	binary.LittleEndian.PutUint32(header[12:], slot)
	binary.LittleEndian.PutUint64(header[16:], uint64(nowUnix()))
	binary.LittleEndian.PutUint16(header[24:], uint16(len(title)))
	binary.LittleEndian.PutUint16(header[26:], uint16(len(summary)))

	data := make([]byte, 0, len(header)+len(title)+len(summary)+4+len(snapshot))
	data = append(data, header[:]...)
	data = append(data, title...)
	data = append(data, summary...)
	var length [4]byte
	binary.LittleEndian.PutUint32(length[:], uint32(len(snapshot)))
	data = append(data, length[:]...)
	data = append(data, snapshot...)

	if err := os.MkdirAll(s.slotDirectory(), 0o755); err != nil {
		return err
	}
	target := s.slotPath(slot)
	temporary := target + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, target)
}

// InspectPCSave 只解析 PC 存档头、状态与缩略图，不改变会话。
// 完整的 PC 存档导入/导出见 RestorePCSave / ExportPCSave；
// 这里的只读检查供宿主菜单显示槽位信息。
func InspectPCSave(data []byte, pictureBudget int) (*save.PCPreview, error) {
	return save.InspectPCSave(data, pictureBudget)
}

// slotRecord 是槽位文件头。
type slotRecord struct {
	info     SlotInfo
	snapshot []byte
}

// parseSlot 解析槽位文件。
func parseSlot(data []byte, expected uint32) (slotRecord, error) {
	var record slotRecord
	if len(data) < 28 || string(data[:8]) != slotFileMagic {
		return record, errors.New("Invalid save slot")
	}
	if version := binary.LittleEndian.Uint32(data[8:]); version != slotFileVersion {
		return record, errors.New("Unsupported save slot version")
	}
	record.info.Index = binary.LittleEndian.Uint32(data[12:])
	if expected != ^uint32(0) && record.info.Index != expected {
		return record, errors.New("Save slot index differs from its filename")
	}
	record.info.SavedAt = int64(binary.LittleEndian.Uint64(data[16:]))
	titleLength := int(binary.LittleEndian.Uint16(data[24:]))
	summaryLength := int(binary.LittleEndian.Uint16(data[26:]))
	position := 28
	if titleLength > len(data)-position {
		return record, errors.New("Truncated save slot title")
	}
	record.info.Title = string(data[position : position+titleLength])
	position += titleLength
	if summaryLength > len(data)-position {
		return record, errors.New("Truncated save slot summary")
	}
	record.info.Summary = string(data[position : position+summaryLength])
	position += summaryLength
	if 4 > len(data)-position {
		return record, errors.New("Truncated save slot snapshot length")
	}
	length := int(binary.LittleEndian.Uint32(data[position:]))
	position += 4
	if length < 0 || length > len(data)-position {
		return record, errors.New("Truncated save slot snapshot")
	}
	record.snapshot = data[position : position+length]
	record.info.Exists = true
	return record, nil
}

// nowUnix 单独成函数便于测试替换。
var nowUnix = func() int64 { return time.Now().Unix() }

// Load 从槽位恢复会话并返回恢复后的等待状态。
func (s *Session) Load(slot uint32) (Wait, error) {
	if slot > maxSlotIndex {
		return WaitError, fmt.Errorf("save slot is outside 0..%d", maxSlotIndex)
	}
	data, err := os.ReadFile(s.slotPath(slot))
	if err != nil {
		return WaitError, err
	}
	record, err := parseSlot(data, slot)
	if err != nil {
		return WaitError, err
	}
	if err := s.RestoreSnapshot(record.snapshot); err != nil {
		return WaitError, err
	}
	return s.frame.Wait, nil
}

// SlotInfoAt reads only the slot header and labels. The original grid visits
// many slots, so copying every snapshot just to show a timestamp is costly.
func (s *Session) SlotInfoAt(slot uint32) (SlotInfo, bool) {
	info := SlotInfo{Index: slot}
	path := s.slotPath(slot)
	st, err := os.Lstat(path)
	if err != nil || slot > maxSlotIndex {
		return info, false
	}
	info.Exists, info.Corrupt = true, true
	if !st.Mode().IsRegular() {
		return info, true
	}
	file, err := os.Open(path)
	if err != nil {
		return info, true
	}
	defer file.Close()
	var header [28]byte
	if _, err = io.ReadFull(file, header[:]); err != nil || string(header[:8]) != slotFileMagic ||
		binary.LittleEndian.Uint32(header[8:]) != slotFileVersion ||
		binary.LittleEndian.Uint32(header[12:]) != slot {
		return info, true
	}
	title := int(binary.LittleEndian.Uint16(header[24:]))
	summary := int(binary.LittleEndian.Uint16(header[26:]))
	body := make([]byte, title+summary+12)
	if _, err = io.ReadFull(file, body); err != nil {
		return info, true
	}
	end := title + summary
	length := int64(binary.LittleEndian.Uint32(body[end:]))
	if length < 8 || length > save.SnapshotMaxBytes || int64(len(header)+end+4)+length > st.Size() ||
		binary.LittleEndian.Uint32(body[end+4:]) != SnapshotMagic {
		return info, true
	}
	info.SavedAt = int64(binary.LittleEndian.Uint64(header[16:]))
	info.Title, info.Summary = string(body[:title]), string(body[title:end])
	info.Corrupt = false
	return info, true
}

// Slots 返回槽位摘要：0..99 固定列出，更高编号只列已存在的文件。
func (s *Session) Slots() []SlotInfo {
	const fixed = 100
	out := make([]SlotInfo, fixed)
	for i := 0; i < fixed; i++ {
		out[i].Index = uint32(i)
	}
	entries, err := os.ReadDir(s.slotDirectory())
	if err == nil {
		extra := make([]SlotInfo, 0)
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || len(name) < len(slotFilePrefix)+3+len(slotFileExt) ||
				name[:len(slotFilePrefix)] != slotFilePrefix ||
				name[len(name)-len(slotFileExt):] != slotFileExt {
				continue
			}
			digits := name[len(slotFilePrefix) : len(name)-len(slotFileExt)]
			number, err := strconv.ParseUint(digits, 10, 32)
			if err != nil || number > maxSlotIndex || digits != fmt.Sprintf("%03d", number) {
				continue
			}
			index := uint32(number)
			info, ok := s.SlotInfoAt(index)
			if !ok {
				continue
			}
			if index < fixed {
				out[index] = info
			} else {
				extra = append(extra, info)
			}
		}
		sort.Slice(extra, func(i, j int) bool { return extra[i].Index < extra[j].Index })
		out = append(out, extra...)
	}
	return out
}
