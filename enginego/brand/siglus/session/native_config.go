// SPDX-License-Identifier: MPL-2.0

package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// config.sav 的会话接线（格式在 format/configsave.go）。
//
// 双向同步的映射逐项对齐 Rust runtime/forms/syscom.rs 的
// apply_original_config_to_runtime / config_state_for_save，但落点是
// Go 的实际存储：syscom 配置走 host 的 cfg int/str 存储（syscomFormID
// 表，见 syscom.go 的 cfg* 助手），音量三路另有 host.sound 字段，
// PCM 音量在 globalPCM，字体在 scriptState，摇杆交换在 forms。
// 没有 Go 存储的字段（FontProportional、路径四项、SaveloadDblclick、
// 屏幕全屏明细、MessageChrcolorFlag）保持"载入原样、写回原样"：
// 从 s.nativeConfig 克隆后只覆盖有存储的字段，这样原版 config.sav
// 在 Go 往返不丢字段。
//
// 无 config.sav 时的默认值不再用硬编码 DefaultOriginalConfig，而是
// originalConfigDefaultsFromGameexe 按 Rust original_config_defaults
// 从 Gameexe CONFIG.* 派生（含 CHRKOE 行数与每行 onoff/volume、
// 滤镜色、字体名），并应用进运行时。

// clamp255Config 把配置量钳到字节范围（Rust OriginalConfig 字段本身是 u8）。
func clamp255Config(v int64) int64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func cloneOriginalConfig(cfg format.OriginalConfig) format.OriginalConfig {
	out := cfg
	out.Chrkoe = append([]format.OriginalChrkoe(nil), cfg.Chrkoe...)
	out.ObjectDispFlag = append([]bool(nil), cfg.ObjectDispFlag...)
	out.GlobalExtraSwitch = append([]bool(nil), cfg.GlobalExtraSwitch...)
	out.GlobalExtraMode = append([]int64(nil), cfg.GlobalExtraMode...)
	return out
}

func parseOrigConfigInt(s string) (int64, bool) {
	t := trimQuotes(strings.TrimSpace(s))
	if t == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// configChrkoeCount 是 config.sav 里 CHRKOE 行数口径（Rust
// configured_chrkoe_count）：CHRKOE.CNT，缺省 64，上限 256。
func (s *Session) configChrkoeCount() int {
	if s == nil || s.gameexe == nil {
		return 64
	}
	if v, ok := s.gameexe.GetI64("CHRKOE.CNT"); ok {
		return int(clampInt64(v, 0, 256))
	}
	return 64
}

// originalConfigDefaultsFromGameexe 移植 Rust original_config_defaults：
// 在 format.DefaultOriginalConfig 基础上用 Gameexe CONFIG.* 覆盖默认值。
func (s *Session) originalConfigDefaultsFromGameexe() format.OriginalConfig {
	cfg := format.DefaultOriginalConfig()
	g := s.gameexe
	gi := func(key string, def int64) int64 {
		if g != nil {
			if v, ok := g.GetI64(key); ok {
				return v
			}
		}
		return def
	}
	gb := func(key string, def bool) bool {
		d := int64(0)
		if def {
			d = 1
		}
		return gi(key, d) != 0
	}
	cfg.ScreenSizeMode = clampInt64(gi("CONFIG.WINDOW_MODE", 0), 0, 1)
	screenW, screenH := screenSize(g)
	cfg.ScreenSizeFree = [2]int64{int64(screenW), int64(screenH)}
	cfg.FullscreenDisplayCnt = 1
	cfg.FullscreenDisplayNo = 0
	cfg.FullscreenResolutionCnt = 1
	cfg.FullscreenResolutionNo = 0
	cfg.FullscreenResolution = [2]int64{int64(screenW), int64(screenH)}
	cfg.AllSoundUserVolume = clamp255Config(gi("CONFIG.VOLUME.ALL", 255))
	for i, key := range []string{"CONFIG.VOLUME.BGM", "CONFIG.VOLUME.KOE", "CONFIG.VOLUME.PCM", "CONFIG.VOLUME.SE", "CONFIG.VOLUME.MOV"} {
		cfg.SoundUserVolume[i] = clamp255Config(gi(key, 255))
		cfg.PlaySoundCheck[i] = true
	}
	cfg.BgmfadeVolume = clamp255Config(gi("CONFIG.BGMFADE_VOLUME", 192))
	cfg.BgmfadeUseCheck = gb("CONFIG.BGMFADE_ONOFF", true)
	if g != nil {
		if e, ok := g.GetEntry("CONFIG.FILTER_COLOR"); ok && len(e.ValueItems) >= 4 {
			rgba := make([]int64, 4)
			parsed := true
			for i := 0; i < 4; i++ {
				v, ok2 := parseOrigConfigInt(e.ValueItems[i])
				if !ok2 {
					parsed = false
					break
				}
				rgba[i] = clamp255Config(v)
			}
			if parsed {
				cfg.FilterColorARGB = uint32(rgba[3])<<24 | uint32(rgba[0])<<16 | uint32(rgba[1])<<8 | uint32(rgba[2])
			}
		}
	}
	// 字体名派生复用 syscom 的 fontDefaultName（CONFIG.FONT.TYPE/NAME）。
	if s.host != nil {
		cfg.FontName = s.host.fontDefaultName()
	}
	cfg.FontFutoku = gb("CONFIG.FONT.FUTOKU", false)
	cfg.FontShadow = clampInt64(gi("CONFIG.FONT.SHADOW", 2), 0, 3)
	cfg.MessageSpeed = gi("CONFIG.MESSAGE_SPEED", 20)
	cfg.MessageSpeedNowait = gb("CONFIG.MESSAGE_SPEED_NOWAIT.ONOFF", false)
	cfg.MouseCursorHideOnoff = gi("CONFIG.MOUSE_CURSOR_HIDE_ONOFF", 0) != 0
	cfg.MouseCursorHideTime = max(0, gi("CONFIG.MOUSE_CURSOR_HIDE_TIME", 5000))
	// CHRKOE 行：行数来自 CHRKOE.CNT（缺省 64），每行 onoff/volume 取
	// Gameexe 条目第 3/4 项（Rust config_default_chrkoe）。
	cnt := s.configChrkoeCount()
	cfg.Chrkoe = make([]format.OriginalChrkoe, cnt)
	for i := 0; i < cnt; i++ {
		row := format.OriginalChrkoe{Onoff: true, Volume: 255}
		if g != nil {
			if e, ok := g.GetIndexedEntry("CHRKOE", i); ok {
				if len(e.ValueItems) > 3 {
					if v, ok2 := parseOrigConfigInt(e.ValueItems[3]); ok2 {
						row.Onoff = v != 0
					}
				}
				if len(e.ValueItems) > 4 {
					if v, ok2 := parseOrigConfigInt(e.ValueItems[4]); ok2 {
						row.Volume = clamp255Config(v)
					}
				}
			}
		}
		cfg.Chrkoe[i] = row
	}
	cfg.MessageChrcolorFlag = gb("CONFIG.MESSAGE_CHRCOLOR.ONOFF", true)
	indexedBool := func(prefix string, idx int, def bool) bool {
		if g != nil {
			if v, ok := g.GetIndexedFieldUnquoted(prefix, idx, "ONOFF"); ok {
				if n, ok2 := parseOrigConfigInt(v); ok2 {
					return n != 0
				}
			}
		}
		return def
	}
	cfg.ObjectDispFlag = make([]bool, 4)
	cfg.GlobalExtraSwitch = make([]bool, 4)
	cfg.GlobalExtraMode = make([]int64, 4)
	for i := 0; i < 4; i++ {
		cfg.ObjectDispFlag[i] = indexedBool("CONFIG.OBJECT_DISP", i, true)
		cfg.GlobalExtraSwitch[i] = indexedBool("CONFIG.GLOBAL_EXTRA_SWITCH", i, true)
		if g != nil {
			if v, ok := g.GetIndexedFieldUnquoted("CONFIG.GLOBAL_EXTRA_MODE", i, "MODE"); ok {
				if n, ok2 := parseOrigConfigInt(v); ok2 {
					cfg.GlobalExtraMode[i] = n
				}
			}
		}
	}
	cfg.SleepFlag = gb("CONFIG.SLEEP.ONOFF", false)
	cfg.NoWipeAnimeFlag = gb("CONFIG.NO_WIPE_ANIME.ONOFF", false)
	cfg.SkipWipeAnimeFlag = gb("CONFIG.SKIP_WIPE_ANIME.ONOFF", true)
	cfg.NoMwndAnimeFlag = gb("CONFIG.NO_MWND_ANIME.ONOFF", false)
	cfg.WheelNextMessageFlag = gb("CONFIG.WHEEL_NEXT_MESSAGE.ONOFF", true)
	cfg.KoeDontStopFlag = gb("CONFIG.KOE_DONT_STOP.ONOFF", false)
	cfg.SkipUnreadFlag = gb("CONFIG.SKIP_UNREAD_MESSAGE.ONOFF", false)
	return cfg
}

func (s *Session) loadNativeConfig() {
	s.nativeConfig = s.originalConfigDefaultsFromGameexe()
	s.configBlocked = false
	s.configStat = nil
	s.nativeSave.lastWrittenConfigOK = false
	dir := filepath.Join(s.root, "savedata")
	path := nativeSidecarPath(dir, "config.sav")
	data, stat, err := readNativeSidecar(path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.configBlocked = true
			core.Logf("siglus: config.sav: %v", err)
			s.applyNativeConfig(s.nativeConfig)
			return
		}
		// 无文件：Gameexe 默认值进运行时，之后有改动才经脏检查落盘
		// （存档/关闭时的 writeNativeConfig 仍会建文件，与既有行为一致）。
		s.applyNativeConfig(s.nativeConfig)
		s.nativeSave.lastWrittenConfig = cloneOriginalConfig(s.nativeConfig)
		s.nativeSave.lastWrittenConfigOK = true
		return
	}
	gameID := ""
	if s.gameexe != nil {
		gameID, _ = s.gameexe.GetUnquoted("GAMEID")
	}
	cfg, perr := format.ReadOriginalConfigWithDefaults(data, gameID, s.nativeConfig)
	if perr != nil {
		s.configBlocked = true
		core.Logf("siglus: config.sav: %v", perr)
		s.applyNativeConfig(s.nativeConfig)
		return
	}
	s.configStat = stat
	// Apply the configured row count before the first script. Older saves
	// lack some rows, which inherit this game's voice defaults.
	defaultRows := s.nativeConfig.Chrkoe
	rows := append([]format.OriginalChrkoe(nil), defaultRows...)
	copy(rows, cfg.Chrkoe)
	cfg.Chrkoe = rows
	s.nativeConfig = cfg
	s.applyNativeConfig(cfg)
	s.nativeSave.lastWrittenConfig = cloneOriginalConfig(cfg)
	s.nativeSave.lastWrittenConfigOK = true
}

// applyNativeConfig 把配置灌进运行时存储（cfg 表 + host 字段双写，
// 与各 GET 命令的实际读取口径对齐）。方向对应 Rust
// apply_original_config_to_runtime，资产层不发音量事件（开档时静默）。
func (s *Session) applyNativeConfig(cfg format.OriginalConfig) {
	h := s.host
	if h == nil {
		return
	}
	h.ensureForms()
	clamp255 := clamp255Config
	h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE, clampInt64(cfg.ScreenSizeMode, 0, 1))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_WINDOW_MODE_SIZE, max(1, cfg.ScreenSizeScale[0]))
	// 音量：BGM/KOE/SE 进声状态字段并同步 elm 键；PCM 另进 globalPCM
	// 本体（PCM 命令读它）与 indexed 键（syscom GET_PCM_VOLUME 读它）。
	h.sound.bgmVolume = clamp255(cfg.SoundUserVolume[0])
	h.sound.voiceVolume = clamp255(cfg.SoundUserVolume[1])
	h.sound.seVolume = clamp255(cfg.SoundUserVolume[3])
	h.globalPCM().volume = clamp255(cfg.SoundUserVolume[2])
	volKeys := []int32{
		vm.ELM_SYSCOM_GET_BGM_VOLUME, vm.ELM_SYSCOM_GET_KOE_VOLUME,
		vm.ELM_SYSCOM_GET_PCM_VOLUME, vm.ELM_SYSCOM_GET_SE_VOLUME,
		vm.ELM_SYSCOM_GET_MOV_VOLUME,
	}
	for i, key := range volKeys {
		h.cfgSetInt(key, clamp255(cfg.SoundUserVolume[i]))
	}
	h.cfgSetInt(cfgKeySoundVolIndexed+2, clamp255(cfg.SoundUserVolume[2]))
	h.cfgSetInt(cfgKeySoundVolIndexed+4, clamp255(cfg.SoundUserVolume[4]))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_VOLUME, clamp255(cfg.AllSoundUserVolume))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_ALL_ONOFF, boolInt64(cfg.PlayAllSoundCheck))
	onoffKeys := []int32{
		vm.ELM_SYSCOM_GET_BGM_ONOFF, vm.ELM_SYSCOM_GET_KOE_ONOFF,
		vm.ELM_SYSCOM_GET_PCM_ONOFF, vm.ELM_SYSCOM_GET_SE_ONOFF,
		vm.ELM_SYSCOM_GET_MOV_ONOFF,
	}
	for i, key := range onoffKeys {
		h.cfgSetInt(key, boolInt64(cfg.PlaySoundCheck[i]))
	}
	h.cfgSetInt(vm.ELM_SYSCOM_GET_BGMFADE_VOLUME, clamp255(cfg.BgmfadeVolume))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_BGMFADE_ONOFF, boolInt64(cfg.BgmfadeUseCheck))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_A, int64((cfg.FilterColorARGB>>24)&0xff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_R, int64((cfg.FilterColorARGB>>16)&0xff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_G, int64((cfg.FilterColorARGB>>8)&0xff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_B, int64(cfg.FilterColorARGB&0xff))
	h.cfgSetStr(vm.ELM_SYSCOM_GET_FONT_NAME, cfg.FontName)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_FONT_BOLD, boolInt64(cfg.FontFutoku))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_FONT_DECORATION, cfg.FontShadow)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_SPEED, cfg.MessageSpeed)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_MESSAGE_NOWAIT, boolInt64(cfg.MessageSpeedNowait))
	h.script.msgNowait = cfg.MessageSpeedNowait
	h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG, boolInt64(cfg.AutoModeOnoff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT, cfg.AutoModeMojiWait)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT, cfg.AutoModeMinWait)
	h.auto.perCharMS, h.auto.minWaitMS = cfg.AutoModeMojiWait, cfg.AutoModeMinWait
	h.cfgSetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF, boolInt64(cfg.MouseCursorHideOnoff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_TIME, cfg.MouseCursorHideTime)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF, boolInt64(cfg.JitanNormalOnoff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF, boolInt64(cfg.JitanAutoOnoff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF, boolInt64(cfg.JitanMsgbkOnoff))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_JITAN_SPEED, cfg.JitanSpeed)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_KOEMODE, cfg.KoeMode)
	h.cfgSetInt(vm.ELM_SYSCOM_GET_SLEEP_ONOFF, boolInt64(cfg.SleepFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_NO_WIPE_ANIME_ONOFF, boolInt64(cfg.NoWipeAnimeFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_SKIP_WIPE_ANIME_ONOFF, boolInt64(cfg.SkipWipeAnimeFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_NO_MWND_ANIME_ONOFF, boolInt64(cfg.NoMwndAnimeFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_WHEEL_NEXT_MESSAGE_ONOFF, boolInt64(cfg.WheelNextMessageFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_KOE_DONT_STOP_ONOFF, boolInt64(cfg.KoeDontStopFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF, boolInt64(cfg.SkipUnreadFlag))
	h.cfgSetInt(vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF, boolInt64(cfg.SaveloadAlertFlag))
	for i, c := range cfg.Chrkoe {
		h.cfgSetInt(cfgKeyCharakoeOnOffBase+int32(i), boolInt64(c.Onoff))
		h.cfgSetInt(cfgKeyCharakoeVolBase+int32(i), clamp255(c.Volume))
	}
	for i := 0; i < 4; i++ {
		if i < len(cfg.ObjectDispFlag) {
			h.cfgSetInt(cfgKeyObjectDispBase+int32(i), boolInt64(cfg.ObjectDispFlag[i]))
		}
		if i < len(cfg.GlobalExtraSwitch) {
			h.cfgSetInt(cfgKeyGlobalExtraSwBase+int32(i), boolInt64(cfg.GlobalExtraSwitch[i]))
		}
		if i < len(cfg.GlobalExtraMode) {
			h.cfgSetInt(cfgKeyGlobalExtraModeBase+int32(i), cfg.GlobalExtraMode[i])
		}
	}
	if h.forms != nil {
		h.forms.joySwapAB = cfg.JoypadSwapAB
		h.forms.joySwapXY = cfg.JoypadSwapXY
	}
}

// pullNativeConfig 从运行时存储反向拼出配置全量（以 s.nativeConfig
// 为底克隆，所以无存储字段天然原样保留）。方向对应 Rust
// config_state_for_save；双存储字段的取舍见各注释行。
func (s *Session) pullNativeConfig() format.OriginalConfig {
	cfg := cloneOriginalConfig(s.nativeConfig)
	h := s.host
	if h == nil {
		return cfg
	}
	h.ensureForms()
	clamp255 := clamp255Config
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_WINDOW_MODE); ok {
		cfg.ScreenSizeMode = clampInt64(v, 0, 1)
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_WINDOW_MODE_SIZE); ok && v >= 1 {
		cfg.ScreenSizeScale = [2]int64{v, v}
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_ALL_VOLUME); ok {
		cfg.AllSoundUserVolume = clamp255(v)
	}
	// 音量：有 host 字段的以字段为准（与既有写回口径一致）；PCM 的
	// syscom GET 读 indexed 键，字段是 globalPCM 本体，两边任一有值
	// 就用它（indexed 优先，与 GET_PCM_VOLUME 的读取顺序一致）。
	cfg.SoundUserVolume[0] = clamp255(h.sound.bgmVolume)
	cfg.SoundUserVolume[1] = clamp255(h.sound.voiceVolume)
	cfg.SoundUserVolume[3] = clamp255(h.sound.seVolume)
	if v, ok := h.cfgHasInt(cfgKeySoundVolIndexed + 2); ok {
		cfg.SoundUserVolume[2] = clamp255(v)
	} else if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_PCM_VOLUME); ok {
		cfg.SoundUserVolume[2] = clamp255(v)
	} else {
		cfg.SoundUserVolume[2] = clamp255(h.globalPCM().volume)
	}
	if v, ok := h.cfgHasInt(cfgKeySoundVolIndexed + 4); ok {
		cfg.SoundUserVolume[4] = clamp255(v)
	} else if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_MOV_VOLUME); ok {
		cfg.SoundUserVolume[4] = clamp255(v)
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_ALL_ONOFF); ok {
		cfg.PlayAllSoundCheck = v != 0
	}
	onoffKeys := []int32{
		vm.ELM_SYSCOM_GET_BGM_ONOFF, vm.ELM_SYSCOM_GET_KOE_ONOFF,
		vm.ELM_SYSCOM_GET_PCM_ONOFF, vm.ELM_SYSCOM_GET_SE_ONOFF,
		vm.ELM_SYSCOM_GET_MOV_ONOFF,
	}
	for i, key := range onoffKeys {
		if v, ok := h.cfgHasInt(key); ok {
			cfg.PlaySoundCheck[i] = v != 0
		}
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_BGMFADE_VOLUME); ok {
		cfg.BgmfadeVolume = clamp255(v)
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_BGMFADE_ONOFF); ok {
		cfg.BgmfadeUseCheck = v != 0
	}
	{
		// 滤镜色按通道覆盖：有哪个键用哪个，缺的保留文件原值（Rust 同序）。
		argb := cfg.FilterColorARGB
		if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_R); ok {
			argb = argb&0xff00ffff | uint32(clamp255(v))<<16
		}
		if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_G); ok {
			argb = argb&0xffff00ff | uint32(clamp255(v))<<8
		}
		if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_B); ok {
			argb = argb&0xffffff00 | uint32(clamp255(v))
		}
		if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_FILTER_COLOR_A); ok {
			argb = argb&0x00ffffff | uint32(clamp255(v))<<24
		}
		cfg.FilterColorARGB = argb
	}
	// 字体名：syscom str 存储优先（SYSCOM.GET_FONT_NAME 读它），
	// 空时退 scriptState（SCRIPT 表单的字体名），都没有保留文件原值。
	fontName := h.forms.strProps[syscomFormID()][vm.ELM_SYSCOM_GET_FONT_NAME]
	if fontName == "" {
		fontName = h.script.fontName
	}
	if fontName != "" {
		cfg.FontName = fontName
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_FONT_BOLD); ok {
		cfg.FontFutoku = v != 0
	} else if h.script.fontBold >= 0 {
		cfg.FontFutoku = h.script.fontBold != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_FONT_DECORATION); ok {
		cfg.FontShadow = v
	} else if h.script.fontShadow >= 0 {
		cfg.FontShadow = h.script.fontShadow
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_MESSAGE_SPEED); ok {
		cfg.MessageSpeed = v
	}
	cfg.MessageSpeedNowait = h.script.msgNowait
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_AUTO_MODE_ONOFF_FLAG); ok {
		cfg.AutoModeOnoff = v != 0
	}
	// siglus_rs persists the effective runtime auto timing. Negative values
	// in Go mean that the script wants the SYSCOM default.
	if h.auto.perCharMS >= 0 {
		cfg.AutoModeMojiWait = h.auto.perCharMS
	} else if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MOJI_WAIT); ok {
		cfg.AutoModeMojiWait = v
	}
	if h.auto.minWaitMS >= 0 {
		cfg.AutoModeMinWait = h.auto.minWaitMS
	} else if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_AUTO_MODE_MIN_WAIT); ok {
		cfg.AutoModeMinWait = v
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_ONOFF); ok {
		cfg.MouseCursorHideOnoff = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_MOUSE_CURSOR_HIDE_TIME); ok {
		cfg.MouseCursorHideTime = v
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_JITAN_NORMAL_ONOFF); ok {
		cfg.JitanNormalOnoff = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_JITAN_AUTO_MODE_ONOFF); ok {
		cfg.JitanAutoOnoff = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_JITAN_KOE_REPLAY_ONOFF); ok {
		cfg.JitanMsgbkOnoff = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_JITAN_SPEED); ok {
		cfg.JitanSpeed = v
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_KOEMODE); ok {
		cfg.KoeMode = v
	}
	// CHRKOE 行数至少补到配置口径（老版本 config.sav 行数不足时补默认行）。
	if want := s.configChrkoeCount(); len(cfg.Chrkoe) < want {
		for len(cfg.Chrkoe) < want {
			cfg.Chrkoe = append(cfg.Chrkoe, format.OriginalChrkoe{Onoff: true, Volume: 255})
		}
	}
	for i := range cfg.Chrkoe {
		if v, ok := h.cfgHasInt(cfgKeyCharakoeOnOffBase + int32(i)); ok {
			cfg.Chrkoe[i].Onoff = v != 0
		}
		if v, ok := h.cfgHasInt(cfgKeyCharakoeVolBase + int32(i)); ok {
			cfg.Chrkoe[i].Volume = clamp255(v)
		}
	}
	padBool4 := func(in []bool, def bool) []bool {
		out := make([]bool, 4)
		for i := range out {
			out[i] = def
			if i < len(in) {
				out[i] = in[i]
			}
		}
		return out
	}
	cfg.ObjectDispFlag = padBool4(cfg.ObjectDispFlag, true)
	cfg.GlobalExtraSwitch = padBool4(cfg.GlobalExtraSwitch, true)
	for i := 0; i < 4; i++ {
		if v, ok := h.cfgHasInt(cfgKeyObjectDispBase + int32(i)); ok {
			cfg.ObjectDispFlag[i] = v != 0
		}
		if v, ok := h.cfgHasInt(cfgKeyGlobalExtraSwBase + int32(i)); ok {
			cfg.GlobalExtraSwitch[i] = v != 0
		}
	}
	if len(cfg.GlobalExtraMode) != 4 {
		mode := make([]int64, 4)
		copy(mode, cfg.GlobalExtraMode)
		cfg.GlobalExtraMode = mode
	}
	for i := 0; i < 4; i++ {
		if v, ok := h.cfgHasInt(cfgKeyGlobalExtraModeBase + int32(i)); ok {
			cfg.GlobalExtraMode[i] = v
		}
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_SLEEP_ONOFF); ok {
		cfg.SleepFlag = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_NO_WIPE_ANIME_ONOFF); ok {
		cfg.NoWipeAnimeFlag = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_SKIP_WIPE_ANIME_ONOFF); ok {
		cfg.SkipWipeAnimeFlag = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_NO_MWND_ANIME_ONOFF); ok {
		cfg.NoMwndAnimeFlag = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_WHEEL_NEXT_MESSAGE_ONOFF); ok {
		cfg.WheelNextMessageFlag = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_KOE_DONT_STOP_ONOFF); ok {
		cfg.KoeDontStopFlag = v != 0
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_SKIP_UNREAD_MESSAGE_ONOFF); ok {
		cfg.SkipUnreadFlag = v != 0
	} else {
		cfg.SkipUnreadFlag = h.skipUnread
	}
	if v, ok := h.cfgHasInt(vm.ELM_SYSCOM_GET_SAVELOAD_ALERT_ONOFF); ok {
		cfg.SaveloadAlertFlag = v != 0
	}
	if h.forms != nil {
		cfg.JoypadSwapAB = h.forms.joySwapAB
		cfg.JoypadSwapXY = h.forms.joySwapXY
	}
	return cfg
}

// writeNativeConfigValue 落盘一份已拼好的配置并更新基线（nativeConfig、
// 文件 stat、脏检查副本）。返回是否写成功。
func (s *Session) writeNativeConfigValue(cfg format.OriginalConfig) bool {
	path := nativeSidecarPath(filepath.Join(s.root, "savedata"), "config.sav")
	if err := writeUnchangedNative(path, s.configStat, format.EncodeOriginalConfig(&cfg)); err != nil {
		core.Logf("siglus: config.sav: %v", err)
		return false
	}
	s.nativeConfig = cfg
	s.nativeSave.lastWrittenConfig = cloneOriginalConfig(cfg)
	s.nativeSave.lastWrittenConfigOK = true
	s.configStat, _ = os.Stat(path)
	return true
}

func (s *Session) writeNativeConfig() {
	if s.configBlocked || s.host == nil {
		return
	}
	if s.configStat == nil {
		s.writeNativeConfigValue(s.pullNativeConfig())
		return
	}
	s.persistNativeConfigIfChanged()
}

// Native config also reads settings kept outside SYSCOM maps. Keep those
// values in the key so idle frames can skip cloning CHRKOE and config slices.
type nativeConfigSample struct {
	revision uint64
	bgm, voice, se, pcm int64
	font string
	bold, shadow, autoChar, autoMin int64
	nowait, skipUnread, joyAB, joyXY bool
}

// persistNativeConfigIfChanged returns true when it writes a new config.

func (s *Session) persistNativeConfigIfChanged() bool {
	if s == nil || s.configBlocked || s.host == nil {
		return false
	}
	h := s.host
	sample := nativeConfigSample{
		revision: h.configRevision,
		bgm: h.sound.bgmVolume, voice: h.sound.voiceVolume, se: h.sound.seVolume,
		pcm: h.globalPCM().volume,
		font: h.script.fontName, bold: h.script.fontBold, shadow: h.script.fontShadow,
		autoChar: h.auto.perCharMS, autoMin: h.auto.minWaitMS,
		nowait: h.script.msgNowait, skipUnread: h.skipUnread,
		joyAB: h.forms.joySwapAB, joyXY: h.forms.joySwapXY,
	}
	if h.configSampleValid && h.configSample == sample {
		return false
	}
	cfg := s.pullNativeConfig()
	if s.nativeSave.lastWrittenConfigOK && reflect.DeepEqual(cfg, s.nativeSave.lastWrittenConfig) {
		h.configSample, h.configSampleValid = sample, true
		return false
	}
	if !s.writeNativeConfigValue(cfg) {
		return false
	}
	h.configSample, h.configSampleValid = sample, true
	return true
}
