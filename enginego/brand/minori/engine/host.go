package engine

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/stage"
	"kizuna/enginego/brand/minori/state"
	minoriText "kizuna/enginego/brand/minori/text"
	"kizuna/enginego/brand/minori/vfs"
	"kizuna/enginego/brand/minori/vm"
	"kizuna/enginego/core"
)

// MovieCue 是脚本请求宿主播放的一部影片。
type MovieCue struct {
	File        string
	Width       int
	Height      int
	X, Y        int
	SkipAllowed bool
	AudioTrack  string
}

// Host 实现 vm.Host，把脚本指令落到舞台、消息窗和音频命令。
//
// 它刻意不持有播放器或解码器：影片只产生 MovieCue 交给 session，
// 音频只产生 AudioCommand 交给 Flutter。这样 VM 的语义可以在没有平台
// 依赖的 Go 单测里完整跑。
type Host struct {
	vm.HostDefaults

	Resources   *vfs.Vfs
	Scene       *stage.Scene
	Settings    *state.Settings
	ReadHistory *state.ReadHistory
	CgSeen      *gallery.CgSeen
	Audio       *AudioMixer

	// OnMovie 由运行时设置；没有影片后端时仍记录错误而不是丢指令。
	OnMovie func(MovieCue)
	OnVoicePlaying func() bool
	// OnCgUnlock 在 CG 解锁集变化时调用，运行时可在这里落盘。
	OnCgUnlock func(name string)

	Strict    bool
	VoiceKeys []string
	LastError string
}

// NewHost 建宿主桥。resources 不能为 nil；其余缺省值按“没有平台能力”处理。
func NewHost(resources *vfs.Vfs, scene *stage.Scene, settings *state.Settings, reads *state.ReadHistory, seen *gallery.CgSeen) *Host {
	if settings == nil {
		s := state.DefaultSettings()
		settings = &s
	}
	if reads == nil {
		reads = state.NewReadHistory()
	}
	if seen == nil {
		seen = gallery.NewCgSeen()
	}
	if scene == nil {
		scene = stage.NewScene()
	}
	return &Host{
		Resources: resources, Scene: scene, Settings: settings,
		ReadHistory: reads, CgSeen: seen,
		Audio: NewAudioMixer(settings),
	}
}

// Fail 记录一条不立即终止脚本的运行错误（原程序多数情况下继续演下去）。
func (h *Host) Fail(message string) {
	h.LastError = message
	if h.Scene != nil && h.Scene.RuntimeError == nil {
		h.Scene.RuntimeError = &message
	}
	core.Logf("minori: %s", message)
}

func (h *Host) scene() *stage.Scene {
	if h.Scene == nil {
		h.Scene = stage.NewScene()
	}
	return h.Scene
}

// Message 建立/续接消息窗并触发语音。
func (h *Host) Message(msg *format.Message, isRead bool) {
	if msg == nil {
		return
	}
	scene := h.scene()
	if previous := scene.Message; previous != nil && previous.MessageNo != msg.No {
		h.ReadHistory.Mark(previous.MessageNo)
	}
	body := msg.BodyText()
	var speaker, voice *string
	if msg.Speaker != nil {
		token := msg.Speaker.Token()
		speaker = &token
	}
	if msg.Voice != nil && msg.Voice.Name != "" {
		name := msg.Voice.Name
		voice = &name
	}
	speed := h.Settings.MessageSpeedTBR
	if isRead {
		speed = h.Settings.MessageSpeedRead
	}
	interval := uint32(min(max64(speed, 0), 100)) / stage.MessageSpeedDiv
	if current := scene.Message; current != nil && current.MessageNo == msg.No {
		current.AppendText(body, minoriText.VisibleChars(body), speaker, voice)
	} else {
		scene.Message = stage.NewMessage(msg.No, speaker, body, voice, isRead, interval)
	}
	if voice != nil {
		h.Audio.PlayVoice(*voice)
	}
}

// MessageIsRead 查已读位图。
func (h *Host) MessageIsRead(messageNo uint32) bool { return h.ReadHistory.Contains(messageNo) }

// MessageComplete 报告打字机是否已经显示完当前段。
func (h *Host) MessageComplete() bool {
	if h.Scene == nil || h.Scene.Message == nil {
		return true
	}
	return h.Scene.Message.Done()
}

// VoicePlaying uses the runtime audio completion state for voice-gated script waits.
func (h *Host) VoicePlaying() bool { return h.OnVoicePlaying != nil && h.OnVoicePlaying() }

// Stage 记录 CG 解锁并更新舞台。
func (h *Host) Stage(s *format.Stage) {
	if s == nil {
		return
	}
	h.unlock(s.File.String())
	if s.Native != nil {
		for _, layer := range []*string{
			s.Native.Foreground.Main, s.Native.Foreground.Second,
			s.Native.Foreground.Third, s.Native.Foreground.Plus,
		} {
			if layer != nil {
				h.unlock(*layer)
			}
		}
		if s.Native.Background != nil {
			h.unlock(s.Native.Background.Resource)
		}
		for i := range s.Native.Stands {
			h.unlock(s.Native.Stands[i].Resource)
		}
		h.scene().StageNative(s.Native)
		return
	}
	h.scene().Stage(s.File.String(), s.X.ScriptInt(0), s.Y.ScriptInt(0))
}

func (h *Host) unlock(name string) {
	if name == "" || name == "*" {
		return
	}
	h.CgSeen.Insert(name)
	if h.OnCgUnlock != nil {
		h.OnCgUnlock(name)
	}
}

// CharCmd 映射全部 .char 子命令。
func (h *Host) CharCmd(c *format.CharCmd) {
	if c == nil {
		return
	}
	s := h.scene()
	switch c.Tag {
	case format.CharNamed:
		if c.Named != nil {
			s.NamedLayer(c.Named)
		}
	case format.CharLoad:
		s.CharLoadEx(c.ID, c.File, c.Position)
	case format.CharPos:
		s.CharPos(c.ID, c.X, c.Y)
	case format.CharKeep:
		s.CharKeep(c.ID)
	case format.CharOrder2:
		s.CharOrder2(c.ID, c.Z)
	case format.CharAvailable:
		s.CharAvailable(c.ID)
	case format.CharBlendRate:
		s.CharBlendrate(c.Target, c.Rate)
	case format.CharVisible:
		s.CharVisible(c.Target, c.Visible)
	case format.CharMoveOfs:
		s.CharMoveofs(c.ID, c.Dx, c.Dy, c.Duration, c.TargetAlpha)
	case format.CharMovie:
		s.CharMovie(c.Target, c.File)
	case format.CharSeq:
		s.CharSeq(c.ID, c.Play, c.Count, c.FPS)
	case format.CharOther:
		core.Logf("minori: 跳过未实现的 .char 子命令 %s", c.Subcmd)
	}
}

// Select 只是把 VM 的选项状态暴露给运行时的 Choices()；宿主不需要额外记录。
func (h *Host) Select(*format.Select) {}

// Transition 设置舞台转场。
func (h *Host) Transition(t *format.Transition) {
	if t == nil {
		return
	}
	mask := ""
	if t.Mask.Tag == format.ArgWord {
		mask = t.Mask.Word
	}
	h.scene().SetTransition(t.Kind.ScriptInt(0), mask, uint32(max64(t.Frames.ScriptInt(0), 0)))
}

func (h *Host) ScrollVH(vertical bool, a, b int64) { h.scene().ScrollVH(vertical, a, b) }
func (h *Host) Scroll(x, y, n int64)               { h.scene().ScrollXY(x, y, n) }
func (h *Host) ScrollXf(s *format.ScrollXf)        { h.scene().ScrollXf(s) }

func (h *Host) EndScroll(flag bool) bool { return h.scene().EndScroll(flag) }

func (h *Host) ShakeScreen(mode string, a, b int64) { h.scene().ShakeScreen(mode, a, b) }

// Effect 处理 .effect 的舞台特效。
func (h *Host) Effect(e *format.Effect) {
	if e == nil {
		return
	}
	s := h.scene()
	name := e.Name.String()
	switch name {
	case "CrossFade", "CrossFade2":
		s.EndEffect()
		if e.Name2 != nil {
			ints := argInts(e.Ints)
			step, interval := int64(0), int64(0)
			if len(ints) > 0 {
				step = ints[0]
			}
			if len(ints) > 1 {
				interval = ints[1]
			}
			if !s.StartBackgroundCrossFade(e.Name2.String(), step, interval) {
				core.Logf("minori: CrossFade 参数无效")
			}
		}
	case "Firefly":
		prefix := "Firefly"
		if e.Name2 != nil && e.Name2.String() != "" && e.Name2.String() != "*" {
			prefix = e.Name2.String()
		}
		ints := argInts(e.Ints)
		count, life := int64(45), int64(6000)
		if len(ints) > 0 {
			count = ints[0]
		}
		if len(ints) > 1 {
			life = ints[1]
		}
		s.StartFireflyPrefix(prefix, count, life)
	case "Snow", "SnowH":
		s.StartEffectSnow()
	case "Snow2", "Snow2H", "Snow2HR":
		prefix := ""
		if e.Name2 != nil {
			prefix = e.Name2.String()
		}
		ints := argInts(e.Ints)
		count, speed := int64(0), int64(0)
		if len(ints) > 0 {
			count = ints[0]
		}
		if len(ints) > 1 {
			speed = ints[1]
		}
		if effect := stage.NewSnow2(name, prefix, count, speed); effect != nil {
			s.StartSnow2(*effect)
		}
	case "Cutin":
		h.effectCutin(e)
	case "WScroll2":
		spec := ""
		if e.Name2 != nil {
			spec = e.Name2.String()
		}
		var table []int32
		if strings.HasPrefix(spec, "sync:") {
			table = h.swayTable(strings.TrimSpace(strings.TrimPrefix(spec, "sync:")))
		}
		ints := argInts(e.Ints)
		if len(ints) >= 2 {
			walk := stage.NewWalkScroll(ints[0], ints[1])
			walk.SetSync(s.Wscroll2Ratio, table)
			s.StartWalk(*walk)
		} else {
			s.EndEffect()
		}
	case "WScrollST":
		h.wscrollST(e, s)
	case "fadeout":
		s.FadeoutEffect()
	case "end", "*":
		s.EndEffect()
	default:
		core.Logf("minori: effect(%s) 暂无粒子覆盖，继续执行", name)
	}
}

func (h *Host) swayTable(name string) []int32 {
	if h.Resources == nil || name == "" {
		return nil
	}
	for _, group := range []vfs.ResourceGroup{vfs.GroupSt, vfs.GroupSys, vfs.GroupBg} {
		if res := h.Resources.RequestBytes(group, name); res.Kind() == vfs.ResourceReady {
			if bytes, ok := res.Ready(); ok {
				return stage.ParseSwayTable(bytes)
			}
		}
	}
	return nil
}

func (h *Host) wscrollST(e *format.Effect, s *stage.Scene) {
	spec := ""
	if e.Name2 != nil {
		spec = e.Name2.String()
	}
	parts := strings.Split(spec, ",")
	prefix := strings.TrimSpace(parts[0])
	charPrefix := ""
	if len(parts) > 1 {
		charPrefix = strings.TrimSpace(parts[1])
	}
	tableName := ""
	if len(parts) > 2 {
		tableName = strings.TrimSpace(parts[2])
	}
	overlay := ""
	if prefix != "" && prefix != "*" {
		for _, suffix := range []string{"_sc.png", "_ov.png", "_ml.png", "_ad.png"} {
			candidate := prefix + suffix
			if h.Resources != nil {
				if img := h.Resources.Image(candidate); img != nil {
					overlay = candidate
					break
				}
			}
		}
	}
	var table []int32
	if tableName != "" && tableName != "*" {
		table = h.swayTable(tableName)
	}
	ints := argInts(e.Ints)
	period, speed := int64(150), int64(0)
	if len(ints) > 0 {
		period = ints[0]
	}
	if len(ints) > 1 {
		speed = ints[1]
	}
	s.EndEffect()
	ratio := s.Wscroll2Ratio
	var charPtr, overlayPtr *string
	if charPrefix != "" {
		charPtr = &charPrefix
	}
	if overlay != "" {
		overlayPtr = &overlay
	}
	walk := stage.NewWalkScrollST(prefix, charPtr, overlayPtr, table, period, speed, ratio)
	s.Walk = walk
}

func (h *Host) effectCutin(e *format.Effect) {
	if e.Name2 == nil || e.Name2.String() == "" || e.Name2.String() == "*" {
		core.Logf("minori: effect(Cutin) 缺少图片名，忽略")
		return
	}
	image := e.Name2.String()
	h.unlock(image)
	if h.scene().SkipEffects() { return }
	ints := argInts(e.Ints)
	hold, speed := int64(0), int64(0)
	if len(ints) > 0 {
		hold = ints[0]
	}
	if len(ints) > 1 {
		speed = ints[1]
	}
	width, height := stage.Canvas()
	if h.Resources != nil {
		if img := h.Resources.Image(image); img != nil {
			width, height = int32(img.W), int32(img.H)
		}
	}
	h.scene().StartEffectCutin(*stage.NewEffectCutin(image, width, height, hold, speed))
}

// Effect2 处理 .effect2 的雪特效。
func (h *Host) Effect2(e *format.Effect) {
	if e == nil {
		return
	}
	switch e.Name.String() {
	case "Snow", "SnowH":
		h.scene().StartSnow()
	case "fadeout":
		h.scene().FadeoutSnow()
	case "end", "*":
		h.scene().EndEffect2()
	default:
		core.Logf("minori: effect2(%s) 暂无特效实现，继续执行", e.Name.String())
	}
}

// PlayBgm/PlaySe/PlayVoice 交给 AudioMixer，session 再把命令物化成平台路径。
func (h *Host) PlayBgm(p *format.PlayBgm) { h.Audio.PlayBGM(p) }
func (h *Host) PlaySe(p *format.PlaySe)   { h.Audio.PlaySE(p) }

func (h *Host) PlayVoice(name string, rest []format.Arg) {
	h.Audio.PlayVoice(name)
}

// Movie 把影片指令变成宿主请求；真正的解码和播放由 Flutter 完成。
func (h *Host) Movie(m *format.Movie) {
	if m == nil {
		return
	}
	cue := MovieCue{
		File: m.File.String(), Width: 1024, Height: 640,
		SkipAllowed: true,
	}
	if m.W != nil {
		cue.Width = int(m.W.ScriptInt(1024))
	}
	if m.H != nil {
		cue.Height = int(m.H.ScriptInt(640))
	}
	if m.Skip != nil {
		if flag, ok := m.Skip.AsFlag(); ok {
			cue.SkipAllowed = flag
		}
	}
	if m.X != nil {
		cue.X = int(m.X.ScriptInt(0))
	}
	if m.Y != nil {
		cue.Y = int(m.Y.ScriptInt(0))
	}
	if m.Audio != nil && m.Audio.File.String() != "*" {
		cue.AudioTrack = m.Audio.File.String()
	}
	if h.OnMovie != nil {
		h.OnMovie(cue)
	} else {
		core.Logf("minori: 无影片后端，跳过 %s", cue.File)
	}
}

// Panel 切换消息窗模式，返回是否真的发生变化（VM 据此决定是否等待淡入）。
func (h *Host) Panel(p *format.Panel) bool {
	if p == nil || len(p.Args) == 0 {
		return h.scene().SetPanelWithOverride(0, -1, "")
	}
	speed := int64(-1)
	if len(p.Args) > 1 {
		speed = p.Args[1].ScriptInt(-1)
	}
	override := ""
	if len(p.Args) > 2 {
		value := p.Args[2].String()
		if value != "" && value != "*" {
			override = value
		}
	}
	return h.scene().SetPanelWithOverride(p.Args[0].ScriptInt(0), speed, override)
}

func (h *Host) Pragma(name string) { core.Logf("minori: pragma %s", name) }

func (h *Host) End() {
	if h.Scene != nil && h.Scene.Message != nil {
		h.ReadHistory.Mark(h.Scene.Message.MessageNo)
	}
}

// LoadScript 从 VFS 取脚本；缺失时把错误写进舞台而不是 panic。
func (h *Host) LoadScript(name string) *format.ScriptIR {
	if h.Resources == nil {
		return nil
	}
	script := h.Resources.Script(strings.ToLower(name))
	if script == nil {
		h.Fail("Minori 无法加载脚本 " + name + "：缺少资源、解码失败或 include 不完整。")
	}
	return script
}

// ScriptEdition 是演出脚本版本：设置里 mode_nnl 非零选优化版 [e]。
func (h *Host) ScriptEdition() rune {
	if h.Settings.ModeNNL != 0 {
		return 'e'
	}
	return 'j'
}

// StageFilters 把 VM 的滤镜状态复制到舞台（两者字段相同但类型不同）。
func (h *Host) StageFilters(f *vm.StageFilters) {
	if f == nil {
		return
	}
	h.scene().Filters = stage.StageFilters{
		Screen: f.Screen, Overlay: f.Overlay, HSV: f.Hsv,
	}
}

func (h *Host) Frame(file string) {
	if file == "" || file == "*" {
		h.scene().Frame = ""
	} else {
		h.scene().Frame = file
	}
}

func (h *Host) Cutin(c *format.Cutin) {
	if c == nil {
		return
	}
	exists := func(name string) bool {
		return h.Resources != nil && h.Resources.Image(name) != nil
	}
	s := h.scene()
	switch c.Tag {
	case format.CutinLoad:
		if !s.Cutin.Load(c.Name, exists) {
			core.Logf("minori: cutin load %s：图片载入失败，按原程序不缓存", c.Name)
		}
	case format.CutinPresent:
		s.Cutin.Present(c.Name, exists)
	case format.CutinRelease:
		s.Cutin.Release(c.Name)
	case format.CutinReleaseAll:
		s.Cutin.ReleaseAll()
	}
}

func (h *Host) RotateFG(r *format.Rotate) {
	stage.RotateCommand(&h.scene().Rotation, r)
}

// LocalVarSet 处理原程序对个别变量名的钩子。
func (h *Host) LocalVarSet(name, value string) {
	switch name {
	case "finderCounter":
		seconds, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		h.scene().Finder.SetSeconds(seconds)
		h.scene().FinderWritten = h.scene().Finder.Seconds()
	case "wscroll2Ratio":
		ratio, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err == nil {
			if ratio >= 1 {
				h.scene().Wscroll2Ratio = ratio
			} else {
				h.scene().Wscroll2Ratio = 5
			}
		}
	}
}

// Unknown 在严格模式停下，默认只记录并继续（与原程序忽略未登记行一致）。
func (h *Host) Unknown(raw *format.Raw) {
	if raw == nil {
		return
	}
	if h.Strict {
		h.Fail("Minori 未实现脚本指令：" + raw.Tag + "。严格模式已暂停推进，请提供日志以补充该指令支持。")
	} else {
		core.Logf("minori: 跳过未实现脚本指令（优雅降级）：%s", raw.Tag)
	}
}

func argInts(args []format.Arg) []int64 {
	out := make([]int64, len(args))
	for i := range args {
		out[i] = args[i].ScriptInt(0)
	}
	return out
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
