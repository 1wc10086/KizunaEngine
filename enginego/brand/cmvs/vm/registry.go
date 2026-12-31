// 对应 Rust vm/dispatch/registry.rs（命令表查找、宿主能力查询、变体元数据）
// 与 vm/dispatch.rs 中 Entry / Capability 的元数据定义。
//
// 数据表分布在：
//   - registry_root.go：ROOT（基础 CMVS 命令）
//   - registry_cvns.go：CVNS（0x400 起的 CVNS-only 命令）
//   - registry_variants.go：VARIANT_TABLES 的 42 张变体表
//
// Rust 的 Entry 同时持有 handler 函数指针；Go 侧的实际执行在
// session/dispatch.go，这里只保留可检查的元数据（命令号、名称、能力位）。
// 命名说明：Rust 的 struct Entry 与 fn entry 在 Go 不能同名共存，按约定
// 查询函数叫 Entry，结构体叫 CommandEntry。
package vm

import "sync"

// Capability 对应 Rust vm::dispatch::hosts::Capability：
// 一条命令需要宿主提供的子系统集合。常量顺序与 Rust 枚举一致。
type Capability uint8

const (
	CapRuntime Capability = iota
	CapSnapshot
	CapMessageWait
	CapScriptControl
	CapSystemRead
	CapSystemWrite
	CapSaveMenu
	CapBootstrap
	CapFunctionKeys
	CapPlatform
	CapFontDialog
	CapTextDialog
	CapColorDialog
	CapCapture
	CapCaptureDevice
	CapSequence
	CapMovieState
	CapMovieScene
	CapMovieStart
	CapMoviePlayer
	CapQuake
	CapStrip
	CapTextState
	CapAuxiliaryScene
	CapWindows
	CapWindowPointer
	CapWindowButtons
	CapWindowImages
	CapInput
	CapButtons
	CapButtonInput
	CapListInput
	CapDragPress
	CapScene
	CapCamera
	CapSceneImages
	CapMaskImages
	CapImageChange
	CapAudio
	CapText
	CapTimers
	CapCvnsTiming
	CapFlags
	CapRandom
	CapSettings
	CapCvnsConfig
	CapHistory
	CapStrings
	CapMath
	CapGesture
	CapPopup
	CapSaveTitle
	CapSaveInfo
	CapEffects
	CapEffectObjects
	CapParticleImages
	CapSceneRandom
	CapFadeWait
	CapMaskWait
	CapQuakeWait
	CapStripWait
	CapChangeWait
	CapCameraWait
)

// UsesInput 对应 Rust Capability::uses_input。
func (c Capability) UsesInput() bool {
	switch c {
	case CapInput, CapButtonInput, CapListInput, CapDragPress, CapWindowPointer, CapWindowButtons:
		return true
	}
	return false
}

// UsesWindows 对应 Rust Capability::uses_windows。
func (c Capability) UsesWindows() bool {
	switch c {
	case CapWindows, CapWindowPointer, CapWindowButtons, CapWindowImages:
		return true
	}
	return false
}

// UsesMessageState 对应 Rust Capability::uses_message_state：
// 字体名查询需要消息后端；窗口类命令与文本状态/辅助场景/字体对话框也要。
func (c Capability) UsesMessageState(command uint16) bool {
	if command == 0x2de || command == CmdGetConfig || command == CmdSetConfig {
		return true
	}
	if c.UsesWindows() {
		return true
	}
	switch c {
	case CapTextState, CapAuxiliaryScene, CapFontDialog:
		return true
	}
	return false
}

// UsesBootstrap 对应 Rust Capability::uses_bootstrap。
func (c Capability) UsesBootstrap() bool {
	return c == CapBootstrap || c == CapFunctionKeys
}

// UsesSettings 对应 Rust Capability::uses_settings。
func (c Capability) UsesSettings() bool {
	return c == CapSettings || c == CapCvnsConfig || c == CapFontDialog
}

// UsesDeviceFrame 对应 Rust Capability::uses_device_frame。
func (c Capability) UsesDeviceFrame() bool {
	switch c {
	case CapCaptureDevice, CapFontDialog, CapTextDialog, CapColorDialog:
		return true
	}
	return false
}

// UsesSceneImages 对应 Rust Capability::uses_scene_images。
func (c Capability) UsesSceneImages() bool {
	switch c {
	case CapSceneImages, CapMaskImages, CapImageChange, CapParticleImages:
		return true
	}
	return false
}

// IsWait 对应 Rust Capability::is_wait（各种等待类宿主）。
func (c Capability) IsWait() bool {
	switch c {
	case CapFadeWait, CapMaskWait, CapQuakeWait, CapStripWait, CapChangeWait, CapCameraWait:
		return true
	}
	return false
}

// VariantId 对应 Rust profile::VariantId：按 profile 显式绑定选择的实现标识。
// 常量顺序与 Rust model.rs 的 define_variant_ids 一致；字符串名见 variantRegistry。
type VariantId uint8

const (
	VariantTextDialog VariantId = iota
	VariantScreenCoordinates
	VariantInputPress
	VariantFontCells
	VariantTextAlpha
	VariantObjectQueue
	VariantListSelect
	VariantParticles
	VariantParticlesX87
	VariantRain
	VariantBackgroundAudio
	VariantSeRestart
	VariantSeGain
	VariantMixerGain
	VariantImageTables
	VariantActivationPass
	VariantWindowScaleMotion
	VariantWindowPositionMotion
	VariantWindowOpacityTrack
	VariantLogicalText
	VariantViewMotion
	VariantWindowFullMove
	VariantLegacyEffects
	VariantWindowChildImage
	VariantWindowDrawScale
	VariantSequenceWindowImage
	VariantDrawQuery
	VariantCameraMoveX
	VariantCameraMoveRoll
	VariantAudioPreload
	VariantPolarPoint
	VariantFallingBillboards
	VariantFallingBillboardsX87
	VariantCollisionParticles
	VariantFadingParticles
	VariantFragments
	VariantKeyedArchives
	VariantDisplayCount
	VariantFullscreenMonitor
	VariantMgvPlayer
	VariantMovieSeek
	VariantMovieControl
)

// variantMeta 汇总一个变体的全部静态元数据。
type variantMeta struct {
	ID    VariantId
	Name  string // Rust VariantId::name 的字符串（profile 绑定名）
	Label string // Rust semantics_name 返回的可读标签
	Table []CommandEntry
}

// variantRegistry 的顺序是 Rust registry.rs 里 define_variant_registry! 的宏顺序，
// 也就是 VARIANT_TABLES 的顺序；entries_any_table 的遍历结果依赖它，不能改成文件顺序。
var variantRegistry = []variantMeta{
	{VariantTextDialog, "text-dialog", "variant text dialog", TextDialogTable},
	{VariantSeGain, "se-gain", "variant SE gain multiplier", SeGainTable},
	{VariantMixerGain, "mixer-gain", "variant device mixer gain", MixerGainTable},
	{VariantImageTables, "image-tables", "variant separate image tables", ImageTablesTable},
	{VariantActivationPass, "activation-pass", "variant activation check reported as passed", ActivationPassTable},
	{VariantWindowScaleMotion, "window-scale-motion", "variant window scale motion", WindowScaleMotionTable},
	{VariantWindowPositionMotion, "window-position-motion", "variant window position motion", WindowPositionMotionTable},
	{VariantWindowOpacityTrack, "window-opacity-track", "variant window opacity track", WindowOpacityTrackTable},
	{VariantLogicalText, "logical-text", "variant text with logical size", LogicalTextTable},
	{VariantViewMotion, "view-motion", "variant device view motion", ViewMotionTable},
	{VariantWindowFullMove, "window-full-move", "variant unscaled fullscreen origin", WindowFullMoveTable},
	{VariantLegacyEffects, "legacy-effects", "variant legacy effect slots", LegacyEffectsTable},
	{VariantWindowChildImage, "window-child-image", "variant window child image", WindowChildImageTable},
	{VariantWindowDrawScale, "window-draw-scale", "variant window draw scale", WindowDrawScaleTable},
	{VariantSequenceWindowImage, "sequence-window-image", "variant sequence window image", SequenceWindowImageTable},
	{VariantDrawQuery, "draw-query", "variant object draw query", DrawQueryTable},
	{VariantCameraMoveX, "camera-move-x", "variant camera X move", CameraMoveXTable},
	{VariantCameraMoveRoll, "camera-move-roll", "variant camera XYZ move with roll", CameraMoveRollTable},
	{VariantMovieControl, "movie-control", "variant scene movie control", MovieControlTable},
	{VariantMovieSeek, "movie-seek", "variant scene movie seek", MovieSeekTable},
	{VariantScreenCoordinates, "screen-coordinates", "variant screen coordinates", ScreenCoordinatesTable},
	{VariantInputPress, "input-press", "variant input down edge", InputPressTable},
	{VariantMgvPlayer, "mgv-player", "variant MGV player", MgvPlayerTable},
	{VariantDisplayCount, "display-count", "variant display count", DisplayCountTable},
	{VariantFullscreenMonitor, "fullscreen-monitor", "variant fullscreen monitor", FullscreenMonitorTable},
	{VariantKeyedArchives, "keyed-archives", "variant keyed archives", KeyedArchivesTable},
	{VariantListSelect, "list-select", "variant list selection", ListSelectTable},
	{VariantObjectQueue, "object-queue", "variant object queue", ObjectQueueTable},
	{VariantTextAlpha, "text-alpha", "variant text alpha revision", TextAlphaTable},
	{VariantFontCells, "font-cells", "variant text override", FontCellsTable},
	{VariantParticles, "particles", "variant particle override", ParticlesTable},
	{VariantParticlesX87, "particles-x87", "variant x87 particle override", ParticlesX87Table},
	{VariantRain, "rain", "variant rain streaks", RainTable},
	{VariantBackgroundAudio, "background-audio", "variant background audio override", BackgroundAudioTable},
	{VariantSeRestart, "se-restart", "variant SE restart", SeRestartTable},
	{VariantAudioPreload, "audio-preload", "variant audio preload", AudioPreloadTable},
	{VariantPolarPoint, "polar-point", "variant integer polar point", PolarPointTable},
	{VariantFallingBillboards, "falling-billboards", "variant falling billboard override", FallingBillboardsTable},
	{VariantFallingBillboardsX87, "falling-billboards-x87", "variant x87 falling billboard override", FallingBillboardsX87Table},
	{VariantCollisionParticles, "collision-particles", "variant collision particle override", CollisionParticlesTable},
	{VariantFadingParticles, "fading-particles", "variant fading particle override", FadingParticlesTable},
	{VariantFragments, "fragments", "variant image fragment override", FragmentsTable},
}

// VariantTables 对应 Rust VARIANT_TABLES：按宏顺序排列的全部变体表。
var VariantTables = func() [][]CommandEntry {
	tables := make([][]CommandEntry, len(variantRegistry))
	for i := range variantRegistry {
		tables[i] = variantRegistry[i].Table
	}
	return tables
}()

// ParseVariantId 对应 Rust VariantId::parse。
func ParseVariantId(name string) (VariantId, bool) {
	for i := range variantRegistry {
		if variantRegistry[i].Name == name {
			return variantRegistry[i].ID, true
		}
	}
	return 0, false
}

// Name 对应 Rust VariantId::name；非法 id 返回空串（Rust 枚举不存在非法值）。
func (v VariantId) Name() string {
	for i := range variantRegistry {
		if variantRegistry[i].ID == v {
			return variantRegistry[i].Name
		}
	}
	return ""
}

// Semantics 对应 Rust profile::Semantics：Root 或显式绑定的变体。
// 零值即 Root。
type Semantics struct {
	Variant *VariantId
}

// Root 是基础语义（Rust Semantics::Root）。
var Root = Semantics{}

// Variant 构造变体语义（Rust Semantics::Variant(id)）。
func Variant(id VariantId) Semantics { return Semantics{Variant: &id} }

// IsRoot 报告是否为基础语义。
func (s Semantics) IsRoot() bool { return s.Variant == nil }

// VariantID 返回绑定的变体；基础语义时 ok=false。
func (s Semantics) VariantID() (VariantId, bool) {
	if s.Variant == nil {
		return 0, false
	}
	return *s.Variant, true
}

// CommandEntry 是 Rust dispatch::Entry 的元数据部分（handler 由 session 层实现）。
type CommandEntry struct {
	// Command 是 VM 系统命令号（opcode 减 0x2000）。
	Command    uint16
	Name       string
	Capability Capability
}

// 以下方法逐一对应 Rust impl Entry 里的能力查询。

func (e CommandEntry) IsLifecycle() bool {
	return e.Capability == CapRuntime && (e.Command == 1 || e.Command == 3)
}

func (e CommandEntry) IsMessageWait() bool { return e.Capability == CapMessageWait }

func (e CommandEntry) IsWait() bool { return e.Capability.IsWait() }

func (e CommandEntry) UsesBootstrap() bool { return e.Capability.UsesBootstrap() }

func (e CommandEntry) UsesSettings() bool { return e.Capability.UsesSettings() }

func (e CommandEntry) UsesInput() bool { return e.Capability.UsesInput() }

func (e CommandEntry) UsesPlatform() bool { return e.Capability == CapPlatform }

func (e CommandEntry) UsesDeviceFrame() bool { return e.Capability.UsesDeviceFrame() }

func (e CommandEntry) UsesSequence() bool { return e.Capability == CapSequence }

func (e CommandEntry) UsesMovieScene() bool { return e.Capability == CapMovieScene }

func (e CommandEntry) UsesMoviePlayer() bool { return e.Capability == CapMoviePlayer }

func (e CommandEntry) UsesWindowImages() bool { return e.Capability == CapWindowImages }

func (e CommandEntry) UsesImages() bool { return e.Capability.UsesSceneImages() }

func (e CommandEntry) UsesWindows() bool { return e.Capability.UsesWindows() }

func (e CommandEntry) UsesMessageState() bool {
	return e.Capability.UsesMessageState(e.Command)
}

// ---------------- 表查找 ----------------

// buildCommandIndex 对应 Rust indexed_entry 的索引构建：
// 先按最大命令号定长，再倒序写入，因此同一命令重复时保留表中先出现的那条。
func buildCommandIndex(table []CommandEntry) []int {
	size := 0
	for i := range table {
		if n := int(table[i].Command) + 1; n > size {
			size = n
		}
	}
	index := make([]int, size)
	for i := range index {
		index[i] = -1
	}
	for at := len(table) - 1; at >= 0; at-- {
		index[table[at].Command] = at
	}
	return index
}

func lookupIndexed(table []CommandEntry, index []int, command uint16) *CommandEntry {
	if int(command) >= len(index) {
		return nil
	}
	at := index[command]
	if at < 0 {
		return nil
	}
	return &table[at]
}

var (
	rootIndexOnce sync.Once
	rootIndex     []int
)

// RootEntry 返回 ROOT 表中该命令的条目（Rust pub(crate) root_entry）。
func RootEntry(command uint16) *CommandEntry {
	rootIndexOnce.Do(func() { rootIndex = buildCommandIndex(RootTable) })
	return lookupIndexed(RootTable, rootIndex, command)
}

var (
	cvnsIndexOnce sync.Once
	cvnsIndex     []int
)

// CvnsEntry 返回 CVNS 表中该命令的条目（Rust pub(crate) cvns_entry）。
func CvnsEntry(command uint16) *CommandEntry {
	cvnsIndexOnce.Do(func() { cvnsIndex = buildCommandIndex(CvnsTable) })
	return lookupIndexed(CvnsTable, cvnsIndex, command)
}

// defaultEntry 对应 Rust default_entry：0x400 起查 CVNS-only 表，否则查 ROOT。
func defaultEntry(command uint16) *CommandEntry {
	if command >= CVNS_ONLY {
		return CvnsEntry(command)
	}
	return RootEntry(command)
}

// VariantEntry 对应 Rust variant_entry：在变体表里线性查找，返回第一条。
func VariantEntry(id VariantId, command uint16) *CommandEntry {
	for i := range variantRegistry {
		if variantRegistry[i].ID != id {
			continue
		}
		table := variantRegistry[i].Table
		for at := range table {
			if table[at].Command == command {
				return &table[at]
			}
		}
		return nil
	}
	return nil
}

var (
	anyIndexOnce sync.Once
	anyIndex     [][]*CommandEntry
)

// entriesAnyTable 对应 Rust entries_any_table：按 ROOT、CVNS、VARIANT_TABLES
// 的顺序收集同一命令的全部条目（Rust 文档注释：in table order）。
func entriesAnyTable(command uint16) []*CommandEntry {
	anyIndexOnce.Do(func() {
		size := 0
		grow := func(n int) {
			if n > size {
				size = n
			}
		}
		for i := range RootTable {
			grow(int(RootTable[i].Command) + 1)
		}
		for i := range CvnsTable {
			grow(int(CvnsTable[i].Command) + 1)
		}
		for _, table := range VariantTables {
			for i := range table {
				grow(int(table[i].Command) + 1)
			}
		}
		anyIndex = make([][]*CommandEntry, size)
		add := func(table []CommandEntry) {
			for i := range table {
				anyIndex[table[i].Command] = append(anyIndex[table[i].Command], &table[i])
			}
		}
		add(RootTable)
		add(CvnsTable)
		for _, table := range VariantTables {
			add(table)
		}
	})
	if int(command) >= len(anyIndex) {
		return nil
	}
	return anyIndex[command]
}

// Entry 对应 Rust registry::entry：按语义解析命令条目。
func Entry(semantics Semantics, command uint16) *CommandEntry {
	return resolveEntry(semantics, command)
}

// resolveEntry 对应 Rust resolve_entry：变体语义绝不回退到基础语义。
func resolveEntry(semantics Semantics, command uint16) *CommandEntry {
	if semantics.Variant != nil {
		return VariantEntry(*semantics.Variant, command)
	}
	return defaultEntry(command)
}

// SemanticsName 对应 Rust semantics_name 的标签部分；
// Rust 版还要先经 EngineProfile::semantics(command) 选语义，那一步由调用方完成。
func SemanticsName(semantics Semantics) string {
	if semantics.Variant == nil {
		return "base semantics"
	}
	for i := range variantRegistry {
		if variantRegistry[i].ID == *semantics.Variant {
			return variantRegistry[i].Label
		}
	}
	return ""
}

// ---------------- 能力查询（registry.rs 的 pub fn 一一对应） ----------------

// UsesMessageState 对应 Rust uses_message_state：跨全部表任一命中即真。
func UsesMessageState(command uint16) bool {
	if command == 0x2de {
		return true
	}
	for _, e := range entriesAnyTable(command) {
		if e.UsesMessageState() {
			return true
		}
	}
	return false
}

// UsesWindows 对应 Rust uses_windows（跨全部表）。
func UsesWindows(command uint16) bool {
	for _, e := range entriesAnyTable(command) {
		if e.UsesWindows() {
			return true
		}
	}
	return false
}

// UsesWindowImages 对应 Rust uses_window_images（跨全部表）。
func UsesWindowImages(command uint16) bool {
	for _, e := range entriesAnyTable(command) {
		if e.UsesWindowImages() {
			return true
		}
	}
	return false
}

// UsesInput 对应 Rust uses_input（基础语义）。
func UsesInput(command uint16) bool {
	return UsesInputFor(Root, command)
}

// UsesInputFor 对应 Rust uses_input_for。
func UsesInputFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.UsesInput()
}

// IsMessageWait 对应 Rust is_message_wait（只查默认表，不含变体）。
func IsMessageWait(command uint16) bool {
	e := defaultEntry(command)
	return e != nil && e.IsMessageWait()
}

// IsLifecycle 对应 Rust is_lifecycle（只查默认表，不含变体）。
func IsLifecycle(command uint16) bool {
	e := defaultEntry(command)
	return e != nil && e.IsLifecycle()
}

// UsesBootstrap 对应 Rust uses_bootstrap（基础语义）。
func UsesBootstrap(command uint16) bool {
	return UsesBootstrapFor(Root, command)
}

// UsesBootstrapFor 对应 Rust uses_bootstrap_for。
func UsesBootstrapFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.UsesBootstrap()
}

// UsesPlatform 对应 Rust uses_platform（基础语义）。
func UsesPlatform(command uint16) bool {
	return UsesPlatformFor(Root, command)
}

// UsesPlatformFor 对应 Rust uses_platform_for。
func UsesPlatformFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.UsesPlatform()
}

// UsesDeviceFrame 对应 Rust uses_device_frame（基础语义）。
func UsesDeviceFrame(command uint16) bool {
	return UsesDeviceFrameFor(Root, command)
}

// UsesDeviceFrameFor 对应 Rust uses_device_frame_for。
func UsesDeviceFrameFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.UsesDeviceFrame()
}

// UsesSequence 对应 Rust uses_sequence（跨全部表）。
func UsesSequence(command uint16) bool {
	for _, e := range entriesAnyTable(command) {
		if e.UsesSequence() {
			return true
		}
	}
	return false
}

// UsesMovieScene 对应 Rust uses_movie_scene（基础语义）。
func UsesMovieScene(command uint16) bool {
	return UsesMovieSceneFor(Root, command)
}

// UsesMovieSceneFor 对应 Rust uses_movie_scene_for。
func UsesMovieSceneFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.UsesMovieScene()
}

// UsesMoviePlayer 对应 Rust uses_movie_player（基础语义）。
func UsesMoviePlayer(command uint16) bool {
	return UsesMoviePlayerFor(Root, command)
}

// UsesMoviePlayerFor 对应 Rust uses_movie_player_for。
func UsesMoviePlayerFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.UsesMoviePlayer()
}

// UsesImages 对应 Rust uses_images（跨全部表）。
func UsesImages(command uint16) bool {
	for _, e := range entriesAnyTable(command) {
		if e.UsesImages() {
			return true
		}
	}
	return false
}

// IsWait 对应 Rust is_wait（基础语义）。
func IsWait(command uint16) bool {
	return IsWaitFor(Root, command)
}

// IsWaitFor 对应 Rust is_wait_for。
func IsWaitFor(semantics Semantics, command uint16) bool {
	e := resolveEntry(semantics, command)
	return e != nil && e.IsWait()
}
