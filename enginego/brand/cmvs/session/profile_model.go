// 对应 Rust profile/model.rs（数据类型）与 profile.rs 里 EngineProfile 的辅助方法。
// 本文件只放类型、查表与纯函数：
//   - 选择流程与 Registry 在 profile_select.go
//   - 命令门在 profile_gate.go
//   - 构建 quirk 在 profile_quirks.go
//   - playback 数据表在 profile_statuses.go
package session

import (
	"encoding/hex"
	"sort"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/brand/cmvs/vm"
)

// Family 是引擎家系：CMVS 为主系，CVNS 是 2004-2009 的前身引擎。
type Family int

const (
	FamilyCmvs Family = iota
	FamilyCvns
)

// Semantics 只有在命令门授权这次分派之后才会被选中。
// 变体语义不构成 Reviewed 或契约证明（Rust 注释原意）。
type Semantics struct {
	IsVariant bool
	Variant   VariantId
}

// RootSemantics 对应 Semantics::Root。
func RootSemantics() Semantics { return Semantics{} }

// VariantSemantics 对应 Semantics::Variant(v)。
func VariantSemantics(v VariantId) Semantics { return Semantics{IsVariant: true, Variant: v} }

// VariantId 是静态实现标识；具体执行仍受未审阅命令的拦截策略约束。
type VariantId int

// 变体顺序与 Rust model.rs 的 define_variant_ids! 调用顺序完全一致。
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

// variantNames 与上面的常量一一对应（Rust 的 name()）。
var variantNames = [...]string{
	"text-dialog",
	"screen-coordinates",
	"input-press",
	"font-cells",
	"text-alpha",
	"object-queue",
	"list-select",
	"particles",
	"particles-x87",
	"rain",
	"background-audio",
	"se-restart",
	"se-gain",
	"mixer-gain",
	"image-tables",
	"activation-pass",
	"window-scale-motion",
	"window-position-motion",
	"window-opacity-track",
	"logical-text",
	"view-motion",
	"window-full-move",
	"legacy-effects",
	"window-child-image",
	"window-draw-scale",
	"sequence-window-image",
	"draw-query",
	"camera-move-x",
	"camera-move-roll",
	"audio-preload",
	"polar-point",
	"falling-billboards",
	"falling-billboards-x87",
	"collision-particles",
	"fading-particles",
	"fragments",
	"keyed-archives",
	"display-count",
	"fullscreen-monitor",
	"mgv-player",
	"movie-seek",
	"movie-control",
}

// Name 对应 VariantId::name。
func (v VariantId) Name() string {
	if v < 0 || int(v) >= len(variantNames) {
		return ""
	}
	return variantNames[v]
}

// ParseVariantId 对应 VariantId::parse。
func ParseVariantId(name string) (VariantId, bool) {
	for i, n := range variantNames {
		if n == name {
			return VariantId(i), true
		}
	}
	return 0, false
}

// CommandStatus 是命令在某个构建里的审查状态。
type CommandStatus int

const (
	// StatusAbsent：switch 的 default（返回 0），switch 之外的所有命令同样不存在。
	StatusAbsent CommandStatus = iota
	// StatusNoOp：共享 stub，返回 0x4000 且无副作用；基础语义永不适用。
	StatusNoOp
	// StatusBase：仅根 profile；该构建就是语义基准。
	StatusBase
	// StatusInherited：同架构的完整指纹与根一致；证明是强制的。
	StatusInherited
	// StatusReviewed：人工审查记录认为根语义适用；记录是强制的。
	StatusReviewed
	// StatusContractEquivalent：在有效注册证书下完整离线契约一致。
	StatusContractEquivalent
	// StatusPresumed：比较未发现差异，但保守限制（被阻塞的数据、间接调用、
	// 递归、深度）遮住了部分代码；必须提供可比形状证明。默认放行，
	// 显式 block-presumed 策略会拒绝。
	StatusPresumed
	// StatusUnreviewed：命令存在，但尚未与基准比较或审查。
	StatusUnreviewed
)

// Name 对应 CommandStatus::name。
func (s CommandStatus) Name() string {
	switch s {
	case StatusAbsent:
		return "absent"
	case StatusNoOp:
		return "noop"
	case StatusBase:
		return "base"
	case StatusInherited:
		return "inherited"
	case StatusReviewed:
		return "reviewed"
	case StatusContractEquivalent:
		return "contract-equivalent"
	case StatusPresumed:
		return "presumed"
	case StatusUnreviewed:
		return "unreviewed"
	}
	return ""
}

// Arch 是可执行文件架构（Rust format/exe.rs Arch 的 X86/X64 两值）。
type Arch int

const (
	ArchX86 Arch = iota
	ArchX64
)

// Name 对应 Arch::name。
func (a Arch) Name() string {
	switch a {
	case ArchX86:
		return "x86"
	case ArchX64:
		return "x64"
	}
	return ""
}

// ParseArch 对应 Arch::parse。
func ParseArch(name string) (Arch, bool) {
	switch name {
	case "x86":
		return ArchX86, true
	case "x64":
		return ArchX64, true
	}
	return 0, false
}

// Binary 是用于选择构建 quirk 的可执行文件身份。
type Binary struct {
	Arch   Arch
	File   string
	SHA256 [32]byte
}

// VariantCommand 是 (命令号, 变体) 稀疏覆盖项。
type VariantCommand struct {
	Command uint16
	Variant VariantId
}

// EngineProfile 是运行时引擎 profile。
type EngineProfile struct {
	ID       string
	Family   Family
	Base     *string
	Binaries []Binary

	// Rust 里是 pub(super)：状态表按命令号索引，越界即 Absent。
	statuses   []CommandStatus
	variantIDs []VariantCommand
	maps       [][2]uint16
}

// NewEngineProfile 对应 EngineProfile::new：变体表与映射表按命令号排序。
// 每张覆盖表里的命令号必须互不相同（Rust 文档契约）。
func NewEngineProfile(
	id string,
	family Family,
	base *string,
	binaries []Binary,
	statuses []CommandStatus,
	variantIDs []VariantCommand,
	maps [][2]uint16,
) *EngineProfile {
	variants := append([]VariantCommand(nil), variantIDs...)
	sort.SliceStable(variants, func(i, j int) bool { return variants[i].Command < variants[j].Command })
	m := append([][2]uint16(nil), maps...)
	sort.SliceStable(m, func(i, j int) bool { return m[i][0] < m[j][0] })
	return &EngineProfile{
		ID:         id,
		Family:     family,
		Base:       base,
		Binaries:   binaries,
		statuses:   statuses,
		variantIDs: variants,
		maps:       m,
	}
}

func profileVariantLookup(entries []VariantCommand, command uint16) (VariantId, bool) {
	i := sort.Search(len(entries), func(i int) bool { return entries[i].Command >= command })
	if i < len(entries) && entries[i].Command == command {
		return entries[i].Variant, true
	}
	return 0, false
}

func profileMapLookup(maps [][2]uint16, command uint16) (uint16, bool) {
	i := sort.Search(len(maps), func(i int) bool { return maps[i][0] >= command })
	if i < len(maps) && maps[i][0] == command {
		return maps[i][1], true
	}
	return 0, false
}

// Semantics 对应 EngineProfile::semantics。
func (p *EngineProfile) Semantics(command uint16) Semantics {
	if v, ok := profileVariantLookup(p.variantIDs, command); ok {
		return VariantSemantics(v)
	}
	return RootSemantics()
}

// Status 对应 EngineProfile::status：系统命令 0x2000+command 的状态，
// switch 之外的命令一律 Absent。
func (p *EngineProfile) Status(command uint16) CommandStatus {
	if int(command) < len(p.statuses) {
		return p.statuses[command]
	}
	return StatusAbsent
}

// Statuses 对应 EngineProfile::statuses。
func (p *EngineProfile) Statuses() []CommandStatus { return p.statuses }

// Variants 对应 EngineProfile::variants：默认命令语义的稀疏覆盖。
func (p *EngineProfile) Variants() []VariantCommand { return p.variantIDs }

// Map 对应 EngineProfile::map：CVNS 命令翻译后的运行时命令。
func (p *EngineProfile) Map(command uint16) (uint16, bool) {
	return profileMapLookup(p.maps, command)
}

// Maps 返回原始 (源, 运行时) 表（profile.rs 的 command_map 用）。
func (p *EngineProfile) Maps() [][2]uint16 { return p.maps }

// Count 对应 EngineProfile::count。
func (p *EngineProfile) Count(status CommandStatus) int {
	n := 0
	for _, s := range p.statuses {
		if s == status {
			n++
		}
	}
	return n
}

// Binary 对应 EngineProfile::binary：按 SHA-256 找可执行文件身份。
func (p *EngineProfile) Binary(sha256 [32]byte) *Binary {
	for i := range p.Binaries {
		if p.Binaries[i].SHA256 == sha256 {
			return &p.Binaries[i]
		}
	}
	return nil
}

// IsCvns 对应 EngineProfile::is_cvns。
func (p *EngineProfile) IsCvns() bool { return p.Family == FamilyCvns }

// ConfigFileName 对应 EngineProfile::config_file_name。
func (p *EngineProfile) ConfigFileName() string {
	if p.IsCvns() {
		return "cvns.cfg"
	}
	return "cmvs.cfg"
}

// SystemSaveFileName 对应 EngineProfile::system_save_file_name。
func (p *EngineProfile) SystemSaveFileName() string {
	if p.IsCvns() {
		return "save000.dat"
	}
	return "system.dat"
}

// Css1GameID 对应 EngineProfile::css1_game_id：CSS1 头标识与脚本 0x201d 的启动值。
// 20070119/20071117/20080719/20080903/20090815 把 CSS1 头清零且从不写偏移 68，
// 那是格式常量而不是游戏标识，所以固定返回 0。
func (p *EngineProfile) Css1GameID(declared *uint32) *uint32 {
	if b, ok := p.InspectedBuild(); ok {
		switch b {
		case InspectedCmvs20070119, InspectedCmvs20071117, InspectedCmvs20080719,
			InspectedCmvs20080903, InspectedCmvs20090815:
			zero := uint32(0)
			return &zero
		}
	}
	return declared
}

// SaveFamily 对应 EngineProfile::save_family（返回值是 format 包的 SaveFamily 常量）。
func (p *EngineProfile) SaveFamily() int {
	if p.IsCvns() {
		return format.SaveFamilyCVNS
	}
	return format.SaveFamilyCMVS
}

// UsesKeyCfg 对应 EngineProfile::uses_key_cfg：桌面输入是否从 key.cfg 绑键
// （CVNS 是固定按键码，不读 key.cfg）。
func (p *EngineProfile) UsesKeyCfg() bool { return !p.IsCvns() }

// StringSlots 对应 EngineProfile::string_slots：CVNS 256 个字符串槽，CMVS 128。
func (p *EngineProfile) StringSlots() uint32 {
	if p.IsCvns() {
		return 256
	}
	return 128
}

// CommandMap 对应 EngineProfile::command_map：CVNS 返回翻译表，CMVS 返回 nil。
func (p *EngineProfile) CommandMap() *vm.CommandMap {
	if !p.IsCvns() {
		return nil
	}
	return vm.NewCommandMap(p.maps)
}

// RecordFile 是登记过的文件身份。
type RecordFile struct {
	Path   string
	SHA256 [32]byte
}

// GameRecord 把一个游戏的数据映射到它所携带的构建 profile。
type GameRecord struct {
	Game    string
	Profile string
	// StartScripts 是与该游戏身份和脚本封包一致的启动脚本精确变体。
	StartScripts  []RecordFile
	ScriptArchive RecordFile
	// GameID 是启动脚本交给 0x201d 的值。
	GameID      uint32
	Executables []RecordFile
	// SkipAutoResume 是显式 --skip-auto-resume 预览策略要清掉的整数（已验证时）。
	SkipAutoResume *uint32
}

// ResolvedCommand 对应 profile.rs 的 ResolvedCommand。
type ResolvedCommand struct {
	Semantics       Semantics
	FirstUnreviewed *uint16
}

// profileSHA256 解析 64 位小写十六进制 SHA-256（Rust parse_hex 的 expect 语义：
// 非法输入直接 panic，因为数据表是编译期常量，运行时不应出现坏值）。
func profileSHA256(hexStr string) [32]byte {
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) != 32 {
		panic("profile sha256: expected 64-digit lowercase hexadecimal")
	}
	return [32]byte(b)
}

// profileOptString 把 Option<String> 的 Some 值搬进 Go 指针。
func profileOptString(s string) *string { return &s }

// profileOptU32 把 Option<u32> 的 Some 值搬进 Go 指针。
func profileOptU32(v uint32) *uint32 { return &v }
