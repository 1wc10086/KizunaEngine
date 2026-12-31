package engine

// 原生设置页。
//
// 兼容性说明：原程序（eden 等）的设置页是一张整页底图，加坐标表上的旋钮与
// 勾选标记。本文件把底图交给软件画布，把动态文字交给 collector，不在这里
// 栅格化字形。扁平 configBase.png 优先，只有它缺失时才用 config/configBase.png
// 的三栏版式，与原程序 resolve_config_layout 的顺序一致。

import (
	"fmt"
	"math"
	"sync"
	"sort"
	"strings"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/gfx"
	"kizuna/enginego/brand/minori/state"
	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// configScreenBackup 是进入设置页时保存的快照。
//
// 本文件只允许新增，不能给 Runtime 或 Phase 加字段，ui.ConfigState 也不持有
// 设置副本；设置页是模态的，每个 Runtime 同时只有一份，所以按指针记在一张
// 小表里，确认/取消时删除，避免泄漏。版面在打开时决定一次，之后底图或 VFS
// 变化不会让热区与绘制错位。
type configScreenBackup struct {
	settings state.Settings
	layout   ui.ConfigLayout
	base     string
	rows *ui.SubdirRows
	flat *ui.FlatVoiceRows
}

var configScreenBackups = struct {
	sync.Mutex
	byRuntime map[*Runtime]configScreenBackup
}{byRuntime: map[*Runtime]configScreenBackup{}}

// configScreenStoreBackup 记下打开设置页时的快照。
func configScreenStoreBackup(r *Runtime, b configScreenBackup) {
	configScreenBackups.Lock()
	configScreenBackups.byRuntime[r] = b
	configScreenBackups.Unlock()
}

// configScreenTakeBackup 取出并删除快照；取消时用它还原设置。
func configScreenTakeBackup(r *Runtime) (configScreenBackup, bool) {
	configScreenBackups.Lock()
	defer configScreenBackups.Unlock()
	b, ok := configScreenBackups.byRuntime[r]
	if ok {
		delete(configScreenBackups.byRuntime, r)
	}
	return b, ok
}

// configScreenDropBackup 丢弃快照（确认时设置已经生效）。
func configScreenDropBackup(r *Runtime) {
	configScreenBackups.Lock()
	delete(configScreenBackups.byRuntime, r)
	configScreenBackups.Unlock()
}

// configScreenCloneSettings 做一份独立副本；VoiceFlags 是 map，
// 浅拷贝会让取消无法还原角色语音开关。
func configScreenCloneSettings(s state.Settings) state.Settings {
	out := s
	if s.VoiceFlags != nil {
		out.VoiceFlags = make(map[string]bool, len(s.VoiceFlags))
		for k, v := range s.VoiceFlags {
			out.VoiceFlags[k] = v
		}
	}
	return out
}

// OpenConfigScreen 打开原生设置页，并把当前界面记到 Phase.Prev。
func (r *Runtime) OpenConfigScreen() {
	if r.Phase.Kind == PhaseConfig {
		return
	}
	if r.Settings == nil {
		s := state.DefaultSettings()
		r.Settings = &s
	}
	if r.Phase.Kind==PhaseGame && r.Host!=nil && r.Host.Audio!=nil {
		r.auto,r.skip=false,false
		r.Host.Audio.StopAll()
		r.flushPendingAudio()
	}
	layout, base := r.configScreenLayout()
	rows, flat := r.deriveConfigRows(layout, base)
	configScreenStoreBackup(r, configScreenBackup{
		rows: rows, flat: flat,
		settings: configScreenCloneSettings(*r.Settings),
		layout:   layout,
		base:     base,
	})
	fontName := r.Settings.FontName
	if r.font!=nil { fontName=r.font.name }
	cfg := ui.NewConfigState(*r.Settings, fontName)
	prev := r.Phase
	r.Phase = Phase{Kind: PhaseConfig, Config: cfg, Prev: &prev}
	// 设置页是模态输入页：脚本停住，宿主只转发指针/按键。
	r.step = core.StepAwaitInput
}

// configScreenLayout 按 VFS 与画布判定版式。
//
// 原程序先看扁平 configBase.png，再退回 config/configBase.png；
// 两张都没有时才按画布尺寸兜底，保证热区仍可用。
func (r *Runtime) configScreenLayout() (ui.ConfigLayout, string) {
	hasFlat := r.image("configBase.png") != nil
	hasSubdir := r.image("config/configBase.png") != nil
	return configScreenLayoutFor(r.uiFamily(), hasFlat, hasSubdir)
}

// configScreenLayoutFor 是纯判定，便于在没有 VFS 的测试里覆盖四种版式。
func configScreenLayoutFor(family ui.UiFamily, hasFlat, hasSubdir bool) (ui.ConfigLayout, string) {
	if hasFlat {
		switch family {
		case ui.UiFamilyHd:
			return ui.ConfigLayoutHD, "configBase.png"
		case ui.UiFamilyClassic:
			return ui.ConfigLayoutClassic, "configBase.png"
		default:
			return ui.ConfigLayoutStandard, "configBase.png"
		}
	}
	if hasSubdir {
		return ui.ConfigLayoutSubdir, "config/configBase.png"
	}
	switch family {
	case ui.UiFamilyHd:
		return ui.ConfigLayoutHD, ""
	case ui.UiFamilyClassic:
		return ui.ConfigLayoutClassic, ""
	default:
		return ui.ConfigLayoutStandard, ""
	}
}

// configScreenCurrentLayout 返回打开时记录的版式；手动构造 Phase 时再现场判定。
func (r *Runtime) configScreenCurrentLayout() (ui.ConfigLayout, string) {
	configScreenBackups.Lock()
	b, ok := configScreenBackups.byRuntime[r]
	configScreenBackups.Unlock()
	if ok {
		return b.layout, b.base
	}
	return r.configScreenLayout()
}

// deriveConfigRows uses the same image-derived controls as Tyranor. Different releases
// share the three-column layout but can have additional audio and character rows.
func (r *Runtime) deriveConfigRows(layout ui.ConfigLayout, name string) (*ui.SubdirRows, *ui.FlatVoiceRows) {
	base := r.image(name)
	if base == nil { return nil, nil }
	if layout != ui.ConfigLayoutSubdir { return nil, ui.DeriveFlatVoiceRows(base, layout) }
	rows := &ui.SubdirRows{Hse: state.HSEChannel()}
	for _, track := range ui.SliderTracks(base) {
		if track[0] >= base.LogicalW/2 { rows.Volume = append(rows.Volume, track) }
	}
	sort.Slice(rows.Volume, func(i,j int) bool { return rows.Volume[i][1] < rows.Volume[j][1] })
	same := len(rows.Volume) == 3
	for _, slider := range ui.SlidersSubdir {
		if slider.Cmd < 17 || slider.Cmd > 19 { continue }
		if same {
			t := rows.Volume[int(slider.Cmd-17)]
			same = math.Abs(float64(t[0]-slider.BaseX)) <= 8 && math.Abs(float64(t[1]-slider.Y)) <= 8
		}
	}
	if len(rows.Volume) < 3 || same { rows.Volume = nil }
	for _, t := range rows.Volume {
		var hit *[4]float32
		if focus := r.image("config/muteFocus.png"); focus != nil {
			if rect, ok := ui.LocateTemplateIn(focus, base, ui.Rect{t[0]-100,t[1]-8,t[0],t[3]+8}); ok {
				value := [4]float32(rect)
				hit = &value
			}
		}
		rows.Mutes = append(rows.Mutes, hit)
	}
	first := ui.VoiceChecksSubdir[0]
	x,y := int(first[0]*float32(base.W)/base.LogicalW), int(first[1]*float32(base.H)/base.LogicalH)
	if x >= 0 && x < base.W && y >= 0 && y < base.H {
		at := (y*base.W+x)*4
		minX,minY,maxY := first[0],first[1],first[1]
		for _, v := range ui.VoiceChecksSubdir { minX=min(minX,v[0]); minY=min(minY,v[1]); maxY=max(maxY,v[1]) }
		dots := ui.ColorDots(base,[3]uint8{base.RGBA[at],base.RGBA[at+1],base.RGBA[at+2]},ui.Rect{minX-24,minY-20,base.LogicalW,maxY+20})
		if len(dots)>len(ui.VoiceChecksSubdir) { rows.Voices=dots }
	}
	return rows,nil
}

func (r *Runtime) configRows() (*ui.SubdirRows, *ui.FlatVoiceRows) {
	configScreenBackups.Lock()
	defer configScreenBackups.Unlock()
	b := configScreenBackups.byRuntime[r]
	return b.rows,b.flat
}

func (r *Runtime) configHit(layout ui.ConfigLayout, x,y float32) (uint8,bool) {
	rows,flat := r.configRows()
	if rows != nil { if cmd,ok:=rows.Hit(x,y); ok { return cmd,true } }
	if flat != nil { if cmd,ok:=flat.Hit(x,y); ok { return cmd,true } }
	cmd,ok := ui.HitLayout(layout,x,y)
	if (rows != nil && rows.TableCmdReplaced(cmd)) || (flat != nil && flat.TableCmdReplaced(cmd)) { return 0,false }
	return cmd,ok
}

// configScreenGeometry 返回版式的坐标表。
//
// 子目录版式的坐标与标准表不同，ui.ArtGeometryFor 只覆盖整页底图的三种，
// 所以这里为 Subdir 单独组装同一结构。
func configScreenGeometry(layout ui.ConfigLayout) ui.ArtGeometry {
	if layout == ui.ConfigLayoutSubdir {
		return ui.ArtGeometry{
			Sliders:     ui.SlidersSubdir,
			MuteChecks:  ui.MuteChecksSubdir,
			VoiceChecks: ui.VoiceChecksSubdir,
			Checks:      ui.ChecksSubdir,
			Hover:       [2][2]float32{{555, 350}, {555, 495}},
			Screen:      [2][2]float32{{274, 520}, {390, 520}},
			FaceBox:     [4]float32{258, 250, 474, 282},
			SampleBox:   [4]float32{258, 284, 474, 340},
		}
	}
	return ui.ArtGeometryFor(layout)
}

// configScreenWidgets 返回版式的控件热区表。
func configScreenWidgets(layout ui.ConfigLayout) []ui.Widget {
	switch layout {
	case ui.ConfigLayoutHD:
		return ui.WidgetsHD
	case ui.ConfigLayoutSubdir:
		return ui.WidgetsSubdir
	case ui.ConfigLayoutClassic:
		return ui.WidgetsClassic
	default:
		return ui.Widgets
	}
}

// configScreenWidgetRect 查某个命令的热区矩形。
func configScreenWidgetRect(layout ui.ConfigLayout, cmd uint8) (gallery.Rect, bool) {
	for _, w := range configScreenWidgets(layout) {
		if w.Cmd == cmd {
			return gallery.Rect{w.X0, w.Y0, w.X1, w.Y1}, true
		}
	}
	return gallery.Rect{}, false
}

// configScreenSliderSpan 是滑杆有效长度：标准/HD/经典 200，子目录 201。
func configScreenSliderSpan(layout ui.ConfigLayout) float32 {
	if layout == ui.ConfigLayoutSubdir {
		return 201
	}
	return 200
}

// configScreenSliderValue 取滑杆对应的设置值。
func configScreenSliderValue(s *state.Settings, cmd uint8) int64 {
	if s == nil {
		return 0
	}
	switch cmd {
	case 1:
		return s.MessageSpeedTBR
	case 2:
		return s.MessageSpeedRead
	case 3:
		return s.MessageSpeedAutoPlay
	case 17:
		return s.VolumeBGM
	case 18:
		return s.VolumeVoice
	case 19:
		return s.VolumeSE
	case ui.HSEVolume:
		return s.VolumeHSE
	default:
		return 0
	}
}

// configScreenIsSlider 报告命令是否是滑杆。
func configScreenIsSlider(cmd uint8) bool {
	switch cmd {
	case 1, 2, 3, 17, 18, 19, ui.HSEVolume:
		return true
	}
	return false
}

// configScreenSetSlider 把 x 坐标换算成 0..100 并写回设置。
func (r *Runtime) configScreenSetSlider(layout ui.ConfigLayout, cmd uint8, x float32) {
	if r.Settings == nil {
		return
	}
	if rows,_ := r.configRows(); rows != nil {
		kw,_ := r.configScreenKnobSize(layout)
		if v,ok:=rows.SliderValue(cmd,x,kw); ok { ui.ConfigSliderSet(r.Settings,cmd,v); return }
	}
	ui.ConfigSliderSet(r.Settings, cmd, ui.SliderValueLayout(layout, cmd, x))
}

// configScreenVoiceKeys 返回当前作品的角色语音键；没有宿主时用默认表。
func (r *Runtime) configScreenVoiceKeys() []string {
	if r.Host == nil {
		return nil
	}
	return r.Host.VoiceKeys
}

// ConfigScreenPointer 处理设置页指针输入，返回 true 表示已消费。
//
// op 沿用 core.PlaybackInput：0 移动、1 按下、2 松开、3 tap、4 右键、
// 5 取消、6 拖动、7 系统取消。按下即应用开关，与原程序在 Click 上处理一致；
// 滑杆按下后持续拖动，松开才结束。
func (r *Runtime) ConfigScreenPointer(op uint32, x, y int32) bool {
	cfg := r.Phase.Config
	if cfg == nil {
		return false
	}
	layout, _ := r.configScreenCurrentLayout()
	px, py := float32(x), float32(y)
	switch op {
	case 0, 6:
		if cmd, ok := r.configHit(layout, px, py); ok && (cmd == 100 || cmd == 101) {
			c := cmd
			cfg.Hover = &c
		} else {
			cfg.Hover = nil
		}
		if drag, ok := cfg.DragCmd(); ok && cfg.IsActive() {
			// 拖动中不要求指针仍在滑杆矩形内，避免快速拖动被边界截断。
			r.configScreenSetSlider(layout, drag, px)
		}
		return true
	case 1:
		if cmd, ok := r.configHit(layout, px, py); ok && cfg.IsActive() {
			r.configScreenPress(layout, cfg, cmd, px, false)
		}
		return true
	case 3:
		if cmd, ok := r.configHit(layout, px, py); ok && cfg.IsActive() {
			r.configScreenPress(layout, cfg, cmd, px, true)
		}
		return true
	case 2:
		cfg.Drag = nil
		pressed, had := cfg.PressedCmd()
		cfg.PressedButton = nil
		if had && cfg.IsActive() {
			if cmd, ok := r.configHit(layout, px, py); ok && cmd == pressed {
				r.configScreenActivate(cfg, cmd)
			}
		}
		return true
	case 4:
		// 右键在设置页不动作：原版把右键留给回看，这里只消费事件。
		return true
	case 5:
		r.configScreenCancel()
		return true
	case 7:
		// 系统取消：丢掉按下/拖动状态，不提交决定。
		cfg.Drag = nil
		cfg.PressedButton = nil
		return true
	}
	return false
}

// configScreenPress 处理按下；tap=true 时在同一次调用里完成松开语义。
func (r *Runtime) configScreenPress(layout ui.ConfigLayout, cfg *ui.ConfigState, cmd uint8, x float32, tap bool) {
	switch {
	case configScreenIsSlider(cmd):
		c := cmd
		cfg.Drag = &c
		r.configScreenSetSlider(layout, cmd, x)
		if tap {
			cfg.Drag = nil
		}
	case cmd == 100 || cmd == 101:
		c := cmd
		cfg.PressedButton = &c
		if tap {
			cfg.PressedButton = nil
			r.configScreenActivate(cfg, cmd)
		}
	default:
		r.configScreenActivate(cfg, cmd)
	}
}

// configScreenActivate 提交一个控件命令。
func (r *Runtime) configScreenActivate(cfg *ui.ConfigState, cmd uint8) {
	switch cmd {
	case 100:
		r.configScreenCommit()
	case 101:
		r.configScreenCancel()
	case 8, 9:
		// 屏幕模式先暂存在 ConfigState，OK 时才写回设置（原版行为）。
		if cmd == 8 {
			cfg.ScreenMode = 1
		} else {
			cfg.ScreenMode = 0
		}
	case 4, 5:
		// 字体切换需要宿主字体列表；Go 引擎没有字体枚举，保持不动作。
	default:
		if r.Settings == nil {
			return
		}
		switch ui.ConfigWidget(r.Settings, cmd, r.configScreenVoiceKeys()) {
		case ui.TestBGM:
			r.configScreenPreview(23)
		case ui.TestVoice:
			r.configScreenPreview(24)
		case ui.TestSE:
			r.configScreenPreview(25)
		case ui.TestHSE:
			r.configScreenPreview(42)
		}
	}
}

// configScreenCommit 确认设置：写回屏幕模式并持久化，然后回到上一层。
func (r *Runtime) configScreenCommit() {
	cfg := r.Phase.Config
	if cfg == nil {
		return
	}
	if r.Settings != nil {
		r.Settings.ScreenMode = cfg.ScreenMode
	}
	r.configScreenPersist()
	configScreenDropBackup(r)
	cfg.BeginClose()
	r.configScreenRestorePrev()
}

// configScreenCancel 取消设置：还原进入前的副本，然后回到上一层。
func (r *Runtime) configScreenCancel() {
	cfg := r.Phase.Config
	if b, ok := configScreenTakeBackup(r); ok && r.Settings != nil {
		*r.Settings = b.settings
	}
	if cfg != nil {
		cfg.FontName = cfg.OriginalFontName
		cfg.BeginClose()
	}
	r.configScreenRestorePrev()
}

// configScreenPersist 把设置写回 settings.tsv。
func (r *Runtime) configScreenPersist() {
	if r.Global == nil || r.Global.SaveDir == "" || r.Settings == nil {
		return
	}
	r.Settings.Persist(r.Global.SettingsPath())
}

// configScreenRestorePrev 回到进入设置页前的界面；没有上一层时回标题，
// 不能落到 Memories（那是鉴赏专用的兜底）。
func (r *Runtime) configScreenRestorePrev() {
	if prev := r.Phase.Prev; prev != nil {
		r.Phase = *prev
	} else {
		r.Phase = TitlePhase()
		r.Phase.TitleHover = -1
	}
	if r.Phase.Kind==PhaseGame && r.Host!=nil && r.Host.Audio!=nil && r.VM!=nil {
		r.Host.Audio.StopAll()
		r.Host.Audio.Restore(r.VM.SystemSnapshot())
		r.flushPendingAudio()
	}
	r.setStepFromVM()
}

// ConfigScreenTick 推进设置页的淡入淡出；Dead 时收尾。
func (r *Runtime) ConfigScreenTick() {
	cfg := r.Phase.Config
	if cfg == nil {
		return
	}
	cfg.Tick()
	if cfg.Dead {
		// 宿主直接调用 BeginClose 自己驱动淡出时，这里负责最终切回。
		configScreenDropBackup(r)
		r.configScreenRestorePrev()
	}
}

// configScreenPreview 排队一条试听事件。
//
// 引擎不播放真实音频，只把事件放进 audioPending；资源不存在时什么都不发，
// 避免宿主为缺失文件报错。子目录界面用 config/ 下的试听音，扁平界面用
// 根目录的旧文件名，与原程序一致。
func (r *Runtime) configScreenPreview(cmd uint8) {
	if r.Settings == nil {
		return
	}
	layout, _ := r.configScreenCurrentLayout()
	subdir := layout == ui.ConfigLayoutSubdir
	name, kind, volume := "", AudioSE, int64(0)
	switch cmd {
	case 23:
		name, kind, volume = "BGMtest.wav", AudioBGM, r.Settings.VolumeBGM
		if subdir {
			name = "config/testBGM.wav"
		}
	case 24:
		name, kind, volume = "VOICEtest.wav", AudioVoice, r.Settings.VolumeVoice
		if subdir {
			name = "config/testVOICE.wav"
		}
	case 25:
		name, kind, volume = "SEtest.wav", AudioSE, r.Settings.VolumeSE
		if subdir {
			name = "config/testSE.wav"
		}
	case 42:
		name, kind, volume = "config/testHSE.wav", AudioSE, r.Settings.VolumeHSE
	default:
		return
	}
	path, ok := r.audioPath(AudioCommand{Kind: kind, Name: name})
	if !ok {
		return
	}
	event := core.AudioEvent{
		Path:   path,
		Volume: float64(max(0, min(100, volume))) / 100,
	}
	switch kind {
	case AudioBGM:
		event.Kind = 0
	case AudioVoice:
		event.Kind = 2
	default:
		event.Kind = 1
	}
	r.audioPending = append(r.audioPending, event)
}

// ComposeConfigScreen 把设置页画进 surface，并把文字交给 collector。
func (r *Runtime) ComposeConfigScreen() {
	cfg := r.Phase.Config
	if cfg == nil || !r.beginScreenFrame() {
		return
	}
	layout, base := r.configScreenCurrentLayout()
	alpha := cfg.Alpha()
	hasArt := r.configScreenDrawBase(base, alpha)
	geom := configScreenGeometry(layout)
	if r.Settings == nil {
		r.finishScreenFrame()
		return
	}
	r.configScreenDrawHover(layout, cfg, geom, alpha)
	r.configScreenDrawSliders(layout, geom, alpha, !hasArt)
	r.configScreenDrawChecks(layout, geom, cfg, alpha)
	r.configScreenDrawCaptions(layout, geom, cfg, !hasArt, alpha)
	r.finishScreenFrame()
}

// configScreenDrawBase 整屏贴底图；没有底图时铺深色底板并返回 false。
func (r *Runtime) configScreenDrawBase(base string, alpha float32) bool {
	if base != "" && r.image(base) != nil {
		r.drawImage(base, [4]float32{0, 0, r.screenW(), r.screenH()}, alpha, gfx.BlendNormal)
		return true
	}
	r.surface.Fill([4]uint8{18, 18, 24, 255})
	return false
}

// configScreenDrawHover 画 OK/CANCEL 的悬停圈；没有 circle.png 时用半透明块。
func (r *Runtime) configScreenDrawHover(layout ui.ConfigLayout, cfg *ui.ConfigState, geom ui.ArtGeometry, alpha float32) {
	cmd, ok := cfg.HoverCmd()
	if !ok || (cmd != 100 && cmd != 101) {
		return
	}
	pos := geom.Hover[cmd-100]
	if layout == ui.ConfigLayoutSubdir {
		name := "config/buttonOK.png"
		if cmd == 101 { name = "config/buttonCancel.png" }
		r.drawNativeImage(name,pos[0],pos[1],alpha)
		return
	}
	if img := r.image("circle.png"); img != nil && img.LogicalW > 0 && img.LogicalH > 0 {
		r.surface.BlitScaled(img, gfx.Rect{}, gfx.Rect{
			X: int(math.Round(float64(pos[0]))), Y: int(math.Round(float64(pos[1]))),
			W: int(math.Round(float64(img.LogicalW))), H: int(math.Round(float64(img.LogicalH))),
		}, &gfx.ScaleOptions{
			BlitOptions: gfx.BlitOptions{Alpha: alphaByte(alpha), Blend: gfx.BlendNormal},
			Mode:        gfx.ScaleNearest,
		})
		return
	}
	if rect, ok := configScreenWidgetRect(layout, cmd); ok {
		r.screenShadeRect(rect, configScreenRGBA([4]uint8{255, 210, 74, 70}, alpha))
	}
}

// configScreenDrawSliders 画滑杆进度条、旋钮和百分比文字。
func (r *Runtime) configScreenDrawSliders(layout ui.ConfigLayout, geom ui.ArtGeometry, alpha float32, noArt bool) {
	if r.Settings == nil {
		return
	}
	span := configScreenSliderSpan(layout)
	knobW, knobH := r.configScreenKnobSize(layout)
	accent := configScreenRGBA([4]uint8{255, 210, 74, 210}, alpha)
	dim := configScreenColor(screenDimColor, alpha)
	rows,_ := r.configRows()
	for _, sl := range geom.Sliders {
		v := max(0, min(100, configScreenSliderValue(r.Settings, sl.Cmd)))
		// 存储值 → 旋钮位置；子目录界面的 1..3 号滑杆方向相反。
		pos := ui.SliderMirror(layout, sl.Cmd, v)
		x := sl.BaseX + span*float32(pos)/100
		if rows != nil && sl.Cmd >= 17 && sl.Cmd <= 19 {
			row := int(sl.Cmd-17)
			if k,ok:=rows.KnobX(row,v,knobW); ok { t:=rows.Volume[row]; r.configScreenDrawKnob(layout,k,(t[1]+t[3]-knobH)/2,alpha); continue }
		}
		if noArt { r.screenShadeRect(gallery.Rect{
			sl.HitX, sl.Y + knobH - 5, x + knobW*0.5, sl.Y + knobH - 2,
		}, accent) }
		r.configScreenDrawKnob(layout, x, sl.Y, alpha)
		if noArt { r.screenAddText(fmt.Sprintf("%d%%", pos), x+knobW+4, sl.Y+knobH*0.7, 14, dim) }
	} 
	if rows != nil && rows.Hse {
		if x,ok:=rows.KnobX(3,r.Settings.VolumeHSE,knobW); ok { t:=rows.Volume[3]; r.configScreenDrawKnob(layout,x,(t[1]+t[3]-knobH)/2,alpha) }
	}
}

// configScreenKnobSize 返回旋钮尺寸：有素材用素材逻辑尺寸，否则用原版近似值。
func (r *Runtime) configScreenKnobSize(layout ui.ConfigLayout) (float32, float32) {
	name := "knob.png"
	if layout == ui.ConfigLayoutSubdir {
		name = "config/knob.png"
	}
	if img := r.image(name); img != nil && img.LogicalW > 0 && img.LogicalH > 0 {
		return img.LogicalW, img.LogicalH
	}
	if layout == ui.ConfigLayoutSubdir {
		return 25, 24
	}
	return 15, 25
}

// configScreenDrawKnob 画一个旋钮；没有素材时画亮色短棒。
func (r *Runtime) configScreenDrawKnob(layout ui.ConfigLayout, x, y, alpha float32) {
	name := "knob.png"
	fallbackH := float32(25)
	if layout == ui.ConfigLayoutSubdir {
		name, fallbackH = "config/knob.png", 24
	}
	if img := r.image(name); img != nil && img.LogicalW > 0 && img.LogicalH > 0 {
		r.surface.BlitScaled(img, gfx.Rect{}, gfx.Rect{
			X: int(math.Round(float64(x))), Y: int(math.Round(float64(y))),
			W: int(math.Round(float64(img.LogicalW))), H: int(math.Round(float64(img.LogicalH))),
		}, &gfx.ScaleOptions{
			BlitOptions: gfx.BlitOptions{Alpha: alphaByte(alpha), Blend: gfx.BlendNormal},
			Mode:        gfx.ScaleNearest,
		})
		return
	}
	r.surface.FillRect(gfx.Rect{
		X: int(math.Round(float64(x))) - 3, Y: int(math.Round(float64(y))) + 2,
		W: 6, H: int(math.Round(float64(fallbackH))) - 4,
	}, configScreenRGBA([4]uint8{255, 210, 74, 230}, alpha))
}

// configScreenDrawChecks 画勾选标记：MUTE、角色语音、各开关和屏幕模式。
func (r *Runtime) configScreenDrawChecks(layout ui.ConfigLayout, geom ui.ArtGeometry, cfg *ui.ConfigState, alpha float32) {
	if r.Settings == nil {
		return
	}
	s := r.Settings
	muted := [4]bool{s.MuteBGM, s.MuteVoice, s.MuteSE, s.MuteHSE}
	rows,flat := r.configRows()
	if rows != nil && len(rows.Volume)>0 {
		for i, m := range rows.Mutes {
			if i >= rows.Rows() || i >= len(muted) || m == nil { continue }
			name := "config/muteBlur.png"
			if muted[i] { name="config/muteFocus.png" }
			r.drawImage(name,[4]float32{m[0],m[1],m[2]-m[0],m[3]-m[1]},alpha,gfx.BlendNormal)
		}
	} else {
	for i, pos := range geom.MuteChecks {
		if i < len(muted) && muted[i] {
			if layout == ui.ConfigLayoutSubdir { r.drawNativeImage("config/muteFocus.png",pos[0],pos[1],alpha) } else { r.configScreenCheckTopLeft(layout, pos[0], pos[1], alpha) }
		}
	}
	}
	if rows != nil && len(rows.Voices)>0 { geom.VoiceChecks=rows.Voices }
	if flat != nil && len(flat.Checks)>0 { geom.VoiceChecks=flat.Checks }
	keys := r.configScreenVoiceKeys()
	for i, pos := range geom.VoiceChecks {
		if i >= ui.MaxVoiceToggles { break }
		if !s.VoiceFlag(state.VoiceKeyAt(keys, i)) {
			continue
		}
		if layout == ui.ConfigLayoutSubdir {
			r.configScreenCheckCenter(layout, pos[0], pos[1], alpha)
		} else {
			r.configScreenCheckTopLeft(layout, pos[0], pos[1], alpha)
		}
	}
	for _, spot := range geom.Checks {
		if !ui.CheckState(*s, spot.Cmd) {
			continue
		}
		if layout == ui.ConfigLayoutSubdir {
			r.configScreenCheckCenter(layout, spot.X, spot.Y, alpha)
		} else {
			r.configScreenCheckTopLeft(layout, spot.X, spot.Y, alpha)
		}
	}
	idx := 0
	if cfg.ScreenMode != 0 {
		idx = 1
	}
	if layout == ui.ConfigLayoutSubdir {
		r.configScreenCheckCenter(layout, geom.Screen[idx][0], geom.Screen[idx][1], alpha)
	} else {
		r.configScreenCheckTopLeft(layout, geom.Screen[idx][0], geom.Screen[idx][1], alpha)
	}
}

// configScreenCheckExtent 返回勾选素材的逻辑尺寸；没有素材时用近似值。
func (r *Runtime) configScreenCheckExtent(layout ui.ConfigLayout) (float32, float32) {
	name := "checkmark.png"
	if layout == ui.ConfigLayoutSubdir {
		name = "config/checkbox.png"
	}
	if img := r.image(name); img != nil {
		w, h := img.LogicalW, img.LogicalH
		if w <= 0 {
			w = float32(img.W)
		}
		if h <= 0 {
			h = float32(img.H)
		}
		if w > 0 && h > 0 {
			return w, h
		}
	}
	if layout == ui.ConfigLayoutSubdir {
		return 9, 13
	}
	return 21, 32
}

// configScreenCheckTopLeft 以左上角画勾选标记。
func (r *Runtime) configScreenCheckTopLeft(layout ui.ConfigLayout, x, y, alpha float32) {
	name := "checkmark.png"
	if layout == ui.ConfigLayoutSubdir {
		name = "config/checkbox.png"
	}
	if img := r.image(name); img != nil && img.LogicalW > 0 && img.LogicalH > 0 {
		r.configScreenBlitCheck(img, x, y, alpha)
		return
	}
	// 没有勾选素材时用实心短杆拼勾；软件画布没有字形层，不能依赖字体。
	if layout == ui.ConfigLayoutSubdir {
		r.configScreenCheckMark(x, y, 9, 13, alpha)
	} else {
		r.configScreenCheckMark(x, y, 14, 20, alpha)
	}
}

// configScreenCheckCenter 以中心点画勾选标记（子目录界面的表给的是中心）。
func (r *Runtime) configScreenCheckCenter(layout ui.ConfigLayout, cx, cy, alpha float32) {
	w, h := r.configScreenCheckExtent(layout)
	r.configScreenCheckTopLeft(layout, cx-w*0.5, cy-h*0.5, alpha)
}

// configScreenBlitCheck 贴勾选素材。
func (r *Runtime) configScreenBlitCheck(img *gfx.Image, x, y, alpha float32) {
	w, h := img.LogicalW, img.LogicalH
	if w <= 0 {
		w = float32(img.W)
	}
	if h <= 0 {
		h = float32(img.H)
	}
	r.surface.BlitScaled(img, gfx.Rect{}, gfx.Rect{
		X: int(math.Round(float64(x))), Y: int(math.Round(float64(y))),
		W: int(math.Round(float64(w))), H: int(math.Round(float64(h))),
	}, &gfx.ScaleOptions{
		BlitOptions: gfx.BlitOptions{Alpha: alphaByte(alpha), Blend: gfx.BlendNormal},
		Mode:        gfx.ScaleNearest,
	})
}

// configScreenCheckMark 用两条斜杆拼一个勾。
func (r *Runtime) configScreenCheckMark(x, y, w, h, alpha float32) {
	color := configScreenRGBA([4]uint8{255, 210, 74, 235}, alpha)
	steps := int(max(w, h))
	if steps < 4 {
		steps = 4
	}
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		var px, py float32
		if t < 0.4 {
			u := t / 0.4
			px, py = w*0.4*u, h*(0.5+0.5*u)
		} else {
			u := (t - 0.4) / 0.6
			px, py = w*(0.4+0.6*u), h*(1-u)
		}
		r.surface.FillRect(gfx.Rect{X: int(x + px), Y: int(y + py), W: 2, H: 2}, color)
	}
}

// configScreenDrawCaptions 把动态文字排成 TextRun：勾选状态、OK/CANCEL、
// 字体预览，以及没有底图时的标题。
func (r *Runtime) configScreenDrawCaptions(layout ui.ConfigLayout, geom ui.ArtGeometry, cfg *ui.ConfigState, noArt bool, alpha float32) {
	textColor := configScreenColor(screenTextColor, alpha)
	dim := configScreenColor(screenDimColor, alpha)
	if noArt {
		r.screenAddText("CONFIG", 24, 44, 28, textColor)
	}
	if noArt {
	for _, spot := range geom.Checks {
		label := "OFF"
		checked := false
		if r.Settings != nil {
			checked = ui.CheckState(*r.Settings, spot.Cmd)
		}
		if checked {
			label = "ON"
		}
		r.screenAddText(label, spot.X+22, spot.Y+16, 12, dim)
	}
	for _, cmd := range []uint8{100, 101} {
		rect, ok := configScreenWidgetRect(layout, cmd)
		if !ok {
			continue
		}
		label := "OK"
		if cmd == 101 {
			label = "CANCEL"
		}
		color := textColor
		if hover, ok := cfg.HoverCmd(); ok && hover == cmd {
			color = configScreenColor(screenAccentColor, alpha)
		}
		r.screenAddCenteredText(label, rect, 20, color)
	}
	}
	font := cfg.FontName
	if i:=strings.LastIndexAny(font, "/\\"); i>=0 { font=font[i+1:] }
	r.screenAddText(font, geom.FaceBox[0], geom.FaceBox[1]+22, 18, textColor)
	sample1,sample2:="フォント表示","　サンプル表示"
	if r.Vfs!=nil && r.Vfs.IsChinese() { sample1,sample2="字体预览","　简体中文示例" }
	if noArt { sample1,sample2="Aa あ 漢","" }
	r.screenAddText(sample1,geom.SampleBox[0],geom.SampleBox[1]+23,18,textColor)
	r.screenAddText(sample2,geom.SampleBox[0],geom.SampleBox[1]+46,18,textColor)
}

// configScreenColor 按 0..1 的 alpha 缩放 0xAARRGGBB 的不透明度。
func configScreenColor(argb uint32, alpha float32) uint32 {
	a := float32((argb>>24)&0xFF) * configScreenClampAlpha(alpha)
	return uint32(math.Round(float64(a)))<<24 | argb&0x00FFFFFF
}

// configScreenRGBA 按 0..1 的 alpha 缩放 [4]uint8 的不透明度。
func configScreenRGBA(c [4]uint8, alpha float32) [4]uint8 {
	c[3] = uint8(math.Round(float64(float32(c[3]) * configScreenClampAlpha(alpha))))
	return c
}

func configScreenClampAlpha(a float32) float32 {
	if a < 0 {
		return 0
	}
	if a > 1 {
		return 1
	}
	return a
}
