package state

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
)

// HSE 通道开关：原程序按游戏 exe 是否带 volumeHSE 设置键决定是否启用 H 场景音效。
// Rust 用全局 AtomicBool，这里用 atomic.Bool 保持同样的进程级语义。
var hseChannel atomic.Bool

// SetHSEChannel 开关 HSE 音效通道。
func SetHSEChannel(on bool) { hseChannel.Store(on) }

// HSEChannel 返回 HSE 音效通道是否启用。
func HSEChannel() bool { return hseChannel.Load() }

// IsHSEFile 去掉目录和 `,音量,声像` 参数后，判断文件名是否以 `hse_` 开头（ASCII 不分大小写）。
func IsHSEFile(file string) bool {
	base := lastPathComponent(file)
	if len(base) < 4 {
		return false
	}
	// 手工做 ASCII 折叠，避免依赖 UTF-8 字符边界（原实现 get(..4) 只在边界处成功）。
	return asciiLower(base[0]) == 'h' &&
		asciiLower(base[1]) == 's' &&
		asciiLower(base[2]) == 'e' &&
		base[3] == '_'
}

// Settings 对应原程序 settings.tsv 的全部字段。字段名与 TSV 键名保持一一对应，
// 以便读取旧版 settings.tsv 并写回兼容格式。
type Settings struct {
	MessageSpeedTBR      int64
	MessageSpeedRead     int64
	MessageSpeedAutoPlay int64
	FontName             string
	PlayMode             int64
	// ModeNNL 演出脚本版本：0 = 初版（`[j]` 行），非 0 = 优化版（`[e]` 行，原程序默认）。
	ModeNNL                int64
	ScreenMode             int64
	ScreenEffect           int64
	Animation              int64
	Shadow                 int64
	SkipShowing            int64
	BacklogVoicePlayback   int64
	StopVoiceAtNext        int64
	ProgressInBackground   int64
	VolumeBGM              int64
	VolumeVoice            int64
	VolumeSE               int64
	VolumeHSE              int64
	FullScreenMode         int64
	SetWindowPriority      int64
	MuteBGM                bool
	MuteVoice              bool
	MuteSE                 bool
	MuteHSE                bool
	QuickSaveFileNumber    int64
	LastSavePageNumber     int64
	AutoSaveCycle          int64
	AutoSaveBacklogLimit   int64
	BGCacheCount           int64
	STCacheCount           int64
	EffectDrawInterval     int64
	TransitionDrawInterval int64
	ScrollDrawInterval     int64
	ShakeDrawInterval      int64
	JoystickUsage          int64
	BltOnce                int64
	CursorControl          int64
	Cls                    int64
	StretchAcc             int64
	StretchAA              int64
	// VoiceFlags 单角色配音开关表（键为原程序角色前缀或 `voiceN`，缺省视为 true）。
	// 保留任意数量的角色键，兼容 5/7/8/10/12 项及更多作品。
	VoiceFlags   map[string]bool
	WindowX      int64
	WindowY      int64
	WindowWidth  int64
	WindowHeight int64
	WindowMode   int64
}

// DefaultFontName 是原程序默认字体，必须保留全角字符。
const DefaultFontName = "ＭＳ Ｐゴシック"

// VoiceKeys 是默认角色语音键（无 PE 且无 voice.paz 推导时的回退；前 8 项为 eden* 语音前缀）。
var VoiceKeys = [...]string{
	"sio",
	"ryo",
	"eri",
	"ina",
	"rav",
	"may",
	"nat",
	"etc",
	"voice9",
	"voice10",
}

// DefaultSettings 返回与原程序一致的默认设置。
func DefaultSettings() Settings {
	return Settings{
		MessageSpeedTBR:        50,
		MessageSpeedRead:       50,
		MessageSpeedAutoPlay:   50,
		FontName:               DefaultFontName,
		PlayMode:               1,
		ModeNNL:                1,
		ScreenMode:             0,
		ScreenEffect:           1,
		Animation:              1,
		Shadow:                 1,
		SkipShowing:            1,
		BacklogVoicePlayback:   1,
		StopVoiceAtNext:        0,
		ProgressInBackground:   0,
		VolumeBGM:              100,
		VolumeVoice:            100,
		VolumeSE:               100,
		VolumeHSE:              100,
		FullScreenMode:         -1,
		SetWindowPriority:      0,
		MuteBGM:                false,
		MuteVoice:              false,
		MuteSE:                 false,
		MuteHSE:                false,
		QuickSaveFileNumber:    1,
		LastSavePageNumber:     0,
		AutoSaveCycle:          200,
		AutoSaveBacklogLimit:   100,
		BGCacheCount:           3,
		STCacheCount:           10,
		EffectDrawInterval:     10,
		TransitionDrawInterval: 5,
		ScrollDrawInterval:     2,
		ShakeDrawInterval:      3,
		JoystickUsage:          1,
		BltOnce:                1,
		CursorControl:          0,
		Cls:                    0,
		StretchAcc:             1,
		StretchAA:              1,
		VoiceFlags:             map[string]bool{},
		WindowX:                0,
		WindowY:                0,
		WindowWidth:            0,
		WindowHeight:           0,
		WindowMode:             0,
	}
}

// Load 从 path 读取设置；文件不存在或不可读时返回默认值。
// 路径由调用方提供，引擎不再在这里写死 save_dir。
func Load(path string) Settings {
	bytes, err := os.ReadFile(path)
	if err != nil {
		return DefaultSettings()
	}
	return SettingsFromBytes(bytes)
}

// Persist 把设置写到 path，并创建所需目录。与 Rust 版一样忽略 I/O 错误。
func (s Settings) Persist(path string) {
	if dir := filepath.Dir(path); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	_ = os.WriteFile(path, s.ToBytes(), 0o644)
}

// SettingsFromBytes 解析 settings.tsv。无法识别的行与键会被忽略，
// 未知的短小写键按单角色配音开关持久化，从而兼容不同角色数量的作品。
func SettingsFromBytes(bytes []byte) Settings {
	s := DefaultSettings()
	// Rust 用 from_utf8_lossy：旧文件可能是 Shift-JIS，非法字节统一替换。
	text := strings.ToValidUTF8(string(bytes), "\uFFFD")
	for _, line := range rustLines(text) {
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		n := func() int64 {
			value, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return 0
			}
			return value
		}
		switch k {
		case "messageSpeedTBR":
			s.MessageSpeedTBR = n()
		case "messageSpeedRead":
			s.MessageSpeedRead = n()
		case "messageSpeedAutoPlay":
			s.MessageSpeedAutoPlay = n()
		case "fontname":
			s.FontName = v
		case "playMode":
			s.PlayMode = n()
		case "modeNNL":
			s.ModeNNL = n()
		case "screenMode":
			s.ScreenMode = n()
		case "screenEffect":
			s.ScreenEffect = n()
		case "animation":
			s.Animation = n()
		case "shadow":
			s.Shadow = n()
		case "skipShowing":
			s.SkipShowing = n()
		case "backlogVoicePlayback":
			s.BacklogVoicePlayback = n()
		case "stopVoiceAtNext":
			s.StopVoiceAtNext = n()
		case "progressInBackground":
			s.ProgressInBackground = n()
		case "volumeBGM":
			s.VolumeBGM = n()
		case "volumeVoice":
			s.VolumeVoice = n()
		case "volumeSE":
			s.VolumeSE = n()
		case "volumeHSE":
			s.VolumeHSE = n()
		case "fullScreenMode":
			s.FullScreenMode = n()
		case "setWindowPriority":
			s.SetWindowPriority = n()
		case "muteBGM":
			s.MuteBGM = n() != 0
		case "muteVoice":
			s.MuteVoice = n() != 0
		case "muteSE":
			s.MuteSE = n() != 0
		case "muteHSE":
			s.MuteHSE = n() != 0
		case "quickSaveFileNumber":
			s.QuickSaveFileNumber = n()
		case "lastSavePageNumber":
			s.LastSavePageNumber = n()
		case "autoSaveCycle":
			s.AutoSaveCycle = n()
		case "autoSaveBacklogLimit":
			s.AutoSaveBacklogLimit = n()
		case "bgCacheCount":
			s.BGCacheCount = n()
		case "stCacheCount":
			s.STCacheCount = n()
		case "effectDrawInterval":
			s.EffectDrawInterval = n()
		case "transitionDrawInterval":
			s.TransitionDrawInterval = n()
		case "scrollDrawInterval":
			s.ScrollDrawInterval = n()
		case "shakeDrawInterval":
			s.ShakeDrawInterval = n()
		case "joystickUsage":
			s.JoystickUsage = n()
		case "bltOnce":
			s.BltOnce = n()
		case "cursorControl":
			s.CursorControl = n()
		case "cls":
			s.Cls = n()
		case "stretchAcc":
			s.StretchAcc = n()
		case "stretchAA":
			s.StretchAA = n()
		case "windowXpos":
			s.WindowX = n()
		case "windowYpos":
			s.WindowY = n()
		case "windowWidth":
			s.WindowWidth = n()
		case "windowHeight":
			s.WindowHeight = n()
		case "windowMode":
			s.WindowMode = n()
		default:
			if isVoiceSettingKey(k) {
				if val, err := strconv.ParseInt(v, 10, 64); err == nil {
					if s.VoiceFlags == nil {
						s.VoiceFlags = map[string]bool{}
					}
					s.VoiceFlags[k] = val != 0
				}
			}
		}
	}
	return s
}

// ToBytes 按原程序顺序序列化。字体名为空时不写 fontname 行；
// 角色键排序写出，保证与 Rust BTreeMap 的稳定顺序一致。
func (s Settings) ToBytes() []byte {
	var out strings.Builder
	line := func(k string, v int64) {
		out.WriteString(k)
		out.WriteByte('=')
		out.WriteString(strconv.FormatInt(v, 10))
		out.WriteByte('\n')
	}
	line("messageSpeedTBR", s.MessageSpeedTBR)
	line("messageSpeedRead", s.MessageSpeedRead)
	line("messageSpeedAutoPlay", s.MessageSpeedAutoPlay)
	if s.FontName != "" {
		out.WriteString("fontname=")
		out.WriteString(s.FontName)
		out.WriteByte('\n')
	}
	line("playMode", s.PlayMode)
	line("modeNNL", s.ModeNNL)
	line("screenMode", s.ScreenMode)
	line("screenEffect", s.ScreenEffect)
	line("animation", s.Animation)
	line("shadow", s.Shadow)
	line("skipShowing", s.SkipShowing)
	line("backlogVoicePlayback", s.BacklogVoicePlayback)
	line("stopVoiceAtNext", s.StopVoiceAtNext)
	line("progressInBackground", s.ProgressInBackground)
	line("volumeBGM", s.VolumeBGM)
	line("volumeVoice", s.VolumeVoice)
	line("volumeSE", s.VolumeSE)
	line("volumeHSE", s.VolumeHSE)
	line("fullScreenMode", s.FullScreenMode)
	line("setWindowPriority", s.SetWindowPriority)
	line("muteBGM", boolInt(s.MuteBGM))
	line("muteVoice", boolInt(s.MuteVoice))
	line("muteSE", boolInt(s.MuteSE))
	line("muteHSE", boolInt(s.MuteHSE))
	line("quickSaveFileNumber", s.QuickSaveFileNumber)
	line("lastSavePageNumber", s.LastSavePageNumber)
	line("autoSaveCycle", s.AutoSaveCycle)
	line("autoSaveBacklogLimit", s.AutoSaveBacklogLimit)
	line("bgCacheCount", s.BGCacheCount)
	line("stCacheCount", s.STCacheCount)
	line("effectDrawInterval", s.EffectDrawInterval)
	line("transitionDrawInterval", s.TransitionDrawInterval)
	line("scrollDrawInterval", s.ScrollDrawInterval)
	line("shakeDrawInterval", s.ShakeDrawInterval)
	line("joystickUsage", s.JoystickUsage)
	line("bltOnce", s.BltOnce)
	line("cursorControl", s.CursorControl)
	line("cls", s.Cls)
	line("stretchAcc", s.StretchAcc)
	line("stretchAA", s.StretchAA)
	line("windowXpos", s.WindowX)
	line("windowYpos", s.WindowY)
	line("windowWidth", s.WindowWidth)
	line("windowHeight", s.WindowHeight)
	line("windowMode", s.WindowMode)
	keys := make([]string, 0, len(s.VoiceFlags))
	for k := range s.VoiceFlags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		line(k, boolInt(s.VoiceFlags[k]))
	}
	return []byte(out.String())
}

// SEMix 返回某个 `.playSE` 文件实际使用的（音量, 静音）。
// 作品启用 HSE 通道时，`hse_` 开头的音效走 VolumeHSE/MuteHSE，其余走普通音效。
func (s Settings) SEMix(file string) (int64, bool) {
	return s.SEMixWith(file, HSEChannel())
}

// SEMixWith 是 SEMix 的显式通道版本，便于测试与无全局状态调用。
func (s Settings) SEMixWith(file string, hse bool) (int64, bool) {
	if hse && IsHSEFile(file) {
		return s.VolumeHSE, s.MuteHSE
	}
	return s.VolumeSE, s.MuteSE
}

// EnsureVoiceKeys 确保 activeKeys 中的角色键都已登记在 VoiceFlags（缺省 true），
// 便于落盘完整持久化。
func (s *Settings) EnsureVoiceKeys(activeKeys []string) {
	if s.VoiceFlags == nil {
		s.VoiceFlags = map[string]bool{}
	}
	for _, k := range activeKeys {
		if _, ok := s.VoiceFlags[k]; !ok {
			s.VoiceFlags[k] = true
		}
	}
}

// VoiceFlag 返回角色配音开关；未登记的键视为开启。
func (s Settings) VoiceFlag(key string) bool {
	on, ok := s.VoiceFlags[key]
	if !ok {
		return true
	}
	return on
}

// SetVoiceFlag 设置角色配音开关。
func (s *Settings) SetVoiceFlag(key string, enabled bool) {
	if s.VoiceFlags == nil {
		s.VoiceFlags = map[string]bool{}
	}
	s.VoiceFlags[key] = enabled
}

// ToggleVoiceFlag 翻转角色配音开关并返回新值。
func (s *Settings) ToggleVoiceFlag(key string) bool {
	next := !s.VoiceFlag(key)
	s.SetVoiceFlag(key, next)
	return next
}

// VoiceAllowed 判定某条语音是否允许按单角色配音开关播放，返回（允许播放, 命中的开关名）。
// 第二个返回值为空串表示没有命中任何开关（对应 Rust 的 None）。
// 若语音前缀命中 activeKeys 中的命名角色，则用该角色开关；
// 否则若 activeKeys 含 "etc"（“其他”），则归入 "etc" 开关。
func (s Settings) VoiceAllowed(file string, activeKeys []string) (bool, string) {
	prefix, ok := VoiceFilePrefix(file)
	if !ok {
		return true, ""
	}
	if len(activeKeys) > 0 {
		for _, k := range activeKeys {
			if k == prefix {
				return s.VoiceFlag(prefix), prefix
			}
		}
		for _, k := range activeKeys {
			if k == "etc" {
				return s.VoiceFlag("etc"), "etc"
			}
		}
		return true, ""
	}
	if on, ok := s.VoiceFlags[prefix]; ok {
		return on, prefix
	}
	if on, ok := s.VoiceFlags["etc"]; ok {
		return on, "etc"
	}
	return true, ""
}

// WindowRect 返回窗口位置和大小；宽高非正时表示不恢复窗口几何。
func (s Settings) WindowRect() (x, y int32, width, height uint32, ok bool) {
	if s.WindowWidth <= 0 || s.WindowHeight <= 0 {
		return 0, 0, 0, 0, false
	}
	return int32(s.WindowX), int32(s.WindowY), uint32(s.WindowWidth), uint32(s.WindowHeight), true
}

// WindowMaximized 对应原程序 windowMode == 3。
func (s Settings) WindowMaximized() bool { return s.WindowMode == 3 }

// VoiceKeyAt 按下标取当前作品的角色语音键名；超出已知列表时回退为 voice{i+1}。
func VoiceKeyAt(activeKeys []string, index int) string {
	if index >= 0 && index < len(activeKeys) {
		return activeKeys[index]
	}
	if len(activeKeys) == 0 && index >= 0 && index < len(VoiceKeys) {
		return VoiceKeys[index]
	}
	return fmt.Sprintf("voice%d", index+1)
}

// VoiceFilePrefix 提取语音文件名中的角色前缀：去掉目录与 `,音量,声像` 参数后，
// 取首个 `-` / `_` 前的 ASCII 字母串小写；无分隔符时若开头至少 3 个 ASCII 字母则取前 3 字节。
func VoiceFilePrefix(file string) (string, bool) {
	base := lastPathComponent(file)
	name := base
	if i := strings.IndexByte(name, ','); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	if pos := strings.IndexAny(name, "-_"); pos >= 0 {
		head := name[:pos]
		if len(head) >= 2 && len(head) <= 12 && asciiAlpha(head) {
			return strings.ToLower(head), true
		}
	}
	n := len(name)
	if n >= 3 && asciiAlpha(name[:3]) {
		return strings.ToLower(name[:3]), true
	}
	if n >= 2 && asciiAlpha(name[:2]) {
		return strings.ToLower(name[:2]), true
	}
	return "", false
}

// isVoiceSettingKey 对应原程序的判定：2..=12 字节的全小写 ASCII 键，
// 或 `voice` 加非空数字后缀。
func isVoiceSettingKey(k string) bool {
	if len(k) < 2 || len(k) > 12 {
		return false
	}
	allLower := true
	for i := 0; i < len(k); i++ {
		if k[i] < 'a' || k[i] > 'z' {
			allLower = false
			break
		}
	}
	if allLower {
		return true
	}
	rest, ok := strings.CutPrefix(k, "voice")
	if !ok || rest == "" {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return false
		}
	}
	return true
}

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// rustLines 复刻 Rust str::lines：按 '\n' 分割并去掉行尾 '\r'，
// 末尾换行不产生额外空行。
func rustLines(text string) []string {
	var lines []string
	for len(text) > 0 {
		i := strings.IndexByte(text, '\n')
		var line string
		if i < 0 {
			line = text
			text = ""
		} else {
			line = text[:i]
			text = text[i+1:]
		}
		lines = append(lines, strings.TrimSuffix(line, "\r"))
	}
	return lines
}

func lastPathComponent(file string) string {
	if i := strings.LastIndexAny(file, `/\`); i >= 0 {
		return file[i+1:]
	}
	return file
}

func asciiLower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func asciiAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if (b < 'a' || b > 'z') && (b < 'A' || b > 'Z') {
			return false
		}
	}
	return true
}
