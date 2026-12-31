// SPDX-License-Identifier: MPL-2.0

package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

// OriginalConfig 是 config.sav 的全字段状态（Rust
// runtime/forms/syscom/save_versions.rs + globals.rs
// OriginalConfigRuntimeState 的移植）。读支持 1.0（4/5 声道两布局）/
// 1.1 / 1.2 / 1.3 / 1.4，写恒为 1.4（与 Rust write_config_save_file 一致）。
// planetarian [HD Edition] 的 config.sav 头标 1.2、布局却是 1.3：
// ReadOriginalConfigForGame 传对 gameID 时直接按 1.3 读；无 gameID 时
// 1.2 普通读失败会自动回退重试该布局（正常 1.2 文件先成功，不受影响）。
type OriginalConfig struct {
	ScreenSizeMode        int64
	ScreenSizeModeWindow  int64
	ScreenSizeScale       [2]int64
	ScreenSizeFree        [2]int64

	FullscreenChangeResolution bool
	FullscreenDisplayCnt       int64
	FullscreenDisplayNo        int64
	FullscreenResolutionCnt    int64
	FullscreenResolutionNo     int64
	FullscreenResolution       [2]int64
	FullscreenMode             int64
	FullscreenScale            [2]int64
	FullscreenScaleSyncSwitch  bool
	FullscreenMove             [2]int64

	AllSoundUserVolume int64
	SoundUserVolume    [32]int64
	PlayAllSoundCheck  bool
	PlaySoundCheck     [32]bool
	BgmfadeVolume      int64
	BgmfadeUseCheck    bool
	FilterColorARGB    uint32
	FontProportional   bool
	FontName           string
	FontShadow         int64
	FontFutoku         bool
	MessageSpeed       int64
	MessageSpeedNowait bool
	AutoModeOnoff      bool
	AutoModeMojiWait   int64
	AutoModeMinWait    int64

	MouseCursorHideOnoff bool
	MouseCursorHideTime  int64

	JitanNormalOnoff bool
	JitanAutoOnoff   bool
	JitanMsgbkOnoff  bool
	JitanSpeed       int64
	KoeMode          int64
	Chrkoe           []OriginalChrkoe

	MessageChrcolorFlag bool
	ObjectDispFlag      []bool
	GlobalExtraSwitch   []bool
	GlobalExtraMode     []int64

	SleepFlag        bool
	NoWipeAnimeFlag  bool
	SkipWipeAnimeFlag bool
	NoMwndAnimeFlag  bool
	WheelNextMessageFlag bool
	KoeDontStopFlag  bool
	SkipUnreadFlag   bool

	SaveloadAlertFlag     bool
	SaveloadDblclickFlag  bool
	SSPath                string
	EditorPath            string
	KoePath               string
	KoeToolPath           string

	JoypadSwapAB bool
	JoypadSwapXY bool
}

type OriginalChrkoe struct {
	Onoff  bool
	Volume int64
}

// DefaultOriginalConfig 是无 config.sav 时的初始值（Rust Default 实现）。
func DefaultOriginalConfig() OriginalConfig {
	cfg := OriginalConfig{
		ScreenSizeScale:         [2]int64{100, 100},
		FullscreenScale:         [2]int64{100, 100},
		FullscreenScaleSyncSwitch: true,
		AllSoundUserVolume:      255,
		PlayAllSoundCheck:       true,
		BgmfadeVolume:           192,
		BgmfadeUseCheck:         true,
		FilterColorARGB:         0x80000000,
		FontName:                "ＭＳ ゴシック",
		FontShadow:              2,
		MessageSpeed:            20,
		AutoModeMojiWait:        70,
		AutoModeMinWait:         300,
		MouseCursorHideTime:     5000,
		JitanSpeed:              100,
		MessageChrcolorFlag:     true,
		ObjectDispFlag:          []bool{true, true, true, true},
		GlobalExtraSwitch:       []bool{true, true, true, true},
		GlobalExtraMode:         []int64{0, 0, 0, 0},
		SkipWipeAnimeFlag:       true,
		WheelNextMessageFlag:    true,
		SaveloadAlertFlag:       true,
	}
	for i := range cfg.SoundUserVolume {
		cfg.SoundUserVolume[i] = 255
		cfg.PlaySoundCheck[i] = true
	}
	cfg.Chrkoe = make([]OriginalChrkoe, 64)
	for i := range cfg.Chrkoe {
		cfg.Chrkoe[i] = OriginalChrkoe{Onoff: true, Volume: 255}
	}
	return cfg
}

var errConfigSave = errors.New("siglus: invalid original config save")

// ReadOriginalConfig 解析 config.sav（头 12 字节 + 打包流）。
func ReadOriginalConfig(data []byte) (OriginalConfig, error) {
	return ReadOriginalConfigForGame(data, "")
}

// ReadOriginalConfigForGame 同 ReadOriginalConfig，但带 gameID：
// "planetarian [HD Edition]" 的 1.2 头实际是 1.3 屏幕布局（Rust
// save_versions.rs 的 read_config_v1_2 特例），此时直接按 1.3 屏幕读。
// 未传/不匹配 gameID 且普通 1.2 读失败时，会自动回退试一次该怪癖布局。
func ReadOriginalConfigForGame(data []byte, gameID string) (OriginalConfig, error) {
	return ReadOriginalConfigWithDefaults(data, gameID, DefaultOriginalConfig())
}

// ReadOriginalConfigWithDefaults overlays the fields present in a native
// stream onto Gameexe defaults. Older versions omit some screen, audio and
// controller fields entirely.
func ReadOriginalConfigWithDefaults(data []byte, gameID string, defaults OriginalConfig) (OriginalConfig, error) {
	if len(data) < 12 {
		return OriginalConfig{}, errConfigSave
	}
	major := int32(binary.LittleEndian.Uint32(data[0:]))
	minor := int32(binary.LittleEndian.Uint32(data[4:]))
	size := int(int32(binary.LittleEndian.Uint32(data[8:])))
	if major != 1 || minor < 0 || minor > 4 || size < 8 || size > len(data)-12 {
		return OriginalConfig{}, fmt.Errorf("siglus: unsupported config save version %d.%d", major, minor)
	}
	raw, err := readPackedSave(bytes.NewReader(data), 12, size)
	if err != nil {
		return OriginalConfig{}, err
	}
	// planetarian [HD Edition]：1.2 头走 1.3 屏幕布局。
	planetarian := gameID == "planetarian [HD Edition]"
	cfg, perr := readConfigLayout(raw, minor, planetarian, defaults)
	if perr == nil {
		return cfg, nil
	}
	if minor == 2 && !planetarian {
		// 无 gameID 的调用方（旧路径）：普通 1.2 失败时试一次怪癖布局，
		// 正常 1.2 文件上面已成功返回，不会走到这里。
		if cfg2, err2 := readConfigLayout(raw, minor, true, defaults); err2 == nil {
			return cfg2, nil
		}
	}
	return OriginalConfig{}, perr
}

// readConfigLayout 按 minor 版本读已解包流；v12Planetarian 只影响 1.2 的屏幕段。
func readConfigLayout(raw []byte, minor int32, v12Planetarian bool, defaults OriginalConfig) (OriginalConfig, error) {
	r := &saveReader{data: raw}
	cfg := defaults
	var err error
	switch minor {
	case 0:
		err = readConfigV10(r, &cfg)
	case 1:
		readScreenV0(r, &cfg)
		readConfigCommon(r, &cfg, 32)
		readConfigFlags(r, &cfg)
		readConfigPaths(r, &cfg, false)
	case 2:
		if v12Planetarian {
			readScreenV3(r, &cfg)
		} else {
			readScreenV0(r, &cfg)
		}
		readConfigCommon(r, &cfg, 32)
		readCursorAutohide(r, &cfg)
		readConfigFlags(r, &cfg)
		readConfigPaths(r, &cfg, false)
	case 3:
		readScreenV3(r, &cfg)
		readConfigCommon(r, &cfg, 32)
		readCursorAutohide(r, &cfg)
		readConfigFlags(r, &cfg)
		readConfigPaths(r, &cfg, false)
	case 4:
		readScreenV3(r, &cfg)
		readConfigCommon(r, &cfg, 32)
		readCursorAutohide(r, &cfg)
		readConfigFlags(r, &cfg)
		readConfigPaths(r, &cfg, false)
		cfg.JoypadSwapAB = r.boolean()
		cfg.JoypadSwapXY = r.boolean()
	}
	if r.err != nil {
		return OriginalConfig{}, r.err
	}
	if err != nil {
		return OriginalConfig{}, err
	}
	if r.pos != len(raw) {
		return OriginalConfig{}, errConfigSave
	}
	return cfg, nil
}

func readConfigV10(r *saveReader, cfg *OriginalConfig) error {
	// 1.0 有 5 声道与 4 声道两种布局：先试 5 声道整体，失败回滚试 4 声道
	// （Rust candidate 回滚语义）。saveReader 可快照 (pos,err)。
	try := func(soundCount int) error {
		savedPos, savedErr := r.pos, r.err
		r.err = nil
		readScreenV0(r, cfg)
		readConfigCommon(r, cfg, soundCount)
		readConfigFlags(r, cfg)
		if soundCount == 5 {
			r.boolean()
		}
		r.i32() // obsolete
		readConfigPaths(r, cfg, true)
		if r.err == nil && r.pos == len(r.data) {
			return nil
		}
		err := r.err
		if err == nil {
			err = errConfigSave
		}
		r.pos, r.err = savedPos, savedErr
		return err
	}
	defaults := *cfg
	if err5 := try(5); err5 != nil {
		*cfg = defaults
		if err4 := try(4); err4 != nil {
			return err4
		}
	}
	return nil
}

func (r *saveReader) boolean() bool {
	b := r.take(1)
	return b != nil && b[0] != 0
}

func readScreenV0(r *saveReader, cfg *OriginalConfig) {
	cfg.ScreenSizeMode = int64(r.i32())
	cfg.ScreenSizeScale = [2]int64{int64(r.i32()), int64(r.i32())}
}

func readScreenV3(r *saveReader, cfg *OriginalConfig) {
	cfg.ScreenSizeMode = int64(r.i32())
	cfg.ScreenSizeModeWindow = int64(r.i32())
	cfg.ScreenSizeScale = [2]int64{int64(r.i32()), int64(r.i32())}
	cfg.ScreenSizeFree = [2]int64{int64(r.i32()), int64(r.i32())}
}

func readCursorAutohide(r *saveReader, cfg *OriginalConfig) {
	cfg.MouseCursorHideOnoff = r.boolean()
	cfg.MouseCursorHideTime = int64(r.i32())
}

func readConfigPaths(r *saveReader, cfg *OriginalConfig, legacy bool) {
	cfg.SaveloadAlertFlag = r.boolean()
	cfg.SaveloadDblclickFlag = r.boolean()
	cfg.SSPath = r.string()
	cfg.EditorPath = r.string()
	if !legacy {
		cfg.KoePath = r.string()
		cfg.KoeToolPath = r.string()
	}
}

func readConfigCommon(r *saveReader, cfg *OriginalConfig, soundCount int) {
	cfg.FullscreenChangeResolution = r.boolean()
	cfg.FullscreenDisplayCnt = int64(r.i32())
	cfg.FullscreenDisplayNo = int64(r.i32())
	cfg.FullscreenResolutionCnt = int64(r.i32())
	cfg.FullscreenResolutionNo = int64(r.i32())
	cfg.FullscreenResolution = [2]int64{int64(r.i32()), int64(r.i32())}
	cfg.FullscreenMode = int64(r.i32())
	cfg.FullscreenScale = [2]int64{int64(r.i32()), int64(r.i32())}
	cfg.FullscreenScaleSyncSwitch = r.boolean()
	cfg.FullscreenMove = [2]int64{int64(r.i32()), int64(r.i32())}
	cfg.AllSoundUserVolume = int64(r.i32())
	for i := 0; i < soundCount && i < 32; i++ {
		cfg.SoundUserVolume[i] = int64(r.i32())
	}
	cfg.PlayAllSoundCheck = r.boolean()
	for i := 0; i < soundCount && i < 32; i++ {
		cfg.PlaySoundCheck[i] = r.boolean()
	}
	cfg.BgmfadeVolume = int64(r.i32())
	cfg.BgmfadeUseCheck = r.boolean()
	if b := r.take(4); b != nil {
		cfg.FilterColorARGB = binary.LittleEndian.Uint32(b)
	}
	cfg.FontProportional = r.boolean()
	cfg.FontName = r.string()
	cfg.FontShadow = int64(r.i32())
	cfg.FontFutoku = r.boolean()
	cfg.MessageSpeed = int64(r.i32())
	cfg.MessageSpeedNowait = r.boolean()
	cfg.AutoModeOnoff = r.boolean()
	cfg.AutoModeMojiWait = int64(r.i32())
	cfg.AutoModeMinWait = int64(r.i32())
}

func readConfigFlags(r *saveReader, cfg *OriginalConfig) {
	cfg.JitanNormalOnoff = r.boolean()
	cfg.JitanAutoOnoff = r.boolean()
	cfg.JitanMsgbkOnoff = r.boolean()
	cfg.JitanSpeed = int64(r.i32())
	cfg.KoeMode = int64(r.i32())
	chrkoeCnt := int(r.i32())
	if r.err != nil {
		return
	}
	if chrkoeCnt < 0 || chrkoeCnt > 256 {
		r.err = errConfigSave
		return
	}
	cfg.Chrkoe = nil
	for i := 0; i < chrkoeCnt; i++ {
		onoff := r.boolean()
		r.take(3)
		vol := int64(r.i32())
		cfg.Chrkoe = append(cfg.Chrkoe, OriginalChrkoe{Onoff: onoff, Volume: min(max(vol, 0), 255)})
	}
	cfg.MessageChrcolorFlag = r.boolean()
	if n := int(r.i32()); n != 4 {
		if r.err == nil {
			r.err = errConfigSave
		}
	}
	cfg.ObjectDispFlag = nil
	for i := 0; i < 4; i++ {
		cfg.ObjectDispFlag = append(cfg.ObjectDispFlag, r.boolean())
	}
	if n := int(r.i32()); n != 4 {
		if r.err == nil {
			r.err = errConfigSave
		}
	}
	cfg.GlobalExtraSwitch = nil
	for i := 0; i < 4; i++ {
		cfg.GlobalExtraSwitch = append(cfg.GlobalExtraSwitch, r.boolean())
	}
	if n := int(r.i32()); n != 4 {
		if r.err == nil {
			r.err = errConfigSave
		}
	}
	cfg.GlobalExtraMode = nil
	for i := 0; i < 4; i++ {
		cfg.GlobalExtraMode = append(cfg.GlobalExtraMode, int64(r.i32()))
	}
	cfg.SleepFlag = r.boolean()
	cfg.NoWipeAnimeFlag = r.boolean()
	cfg.SkipWipeAnimeFlag = r.boolean()
	cfg.NoMwndAnimeFlag = r.boolean()
	cfg.WheelNextMessageFlag = r.boolean()
	cfg.KoeDontStopFlag = r.boolean()
	cfg.SkipUnreadFlag = r.boolean()
}

// EncodeOriginalConfig 写 1.4 布局（Rust write_config_save_file 同序）。
func EncodeOriginalConfig(cfg *OriginalConfig) []byte {
	var stream saveWriter
	w := func(v int64) { stream.word(int32(v)) }
	b := func(v bool) {
		if v {
			stream = append(stream, 1)
		} else {
			stream = append(stream, 0)
		}
	}
	// screen v1.3
	w(cfg.ScreenSizeMode)
	w(cfg.ScreenSizeModeWindow)
	w(cfg.ScreenSizeScale[0])
	w(cfg.ScreenSizeScale[1])
	w(cfg.ScreenSizeFree[0])
	w(cfg.ScreenSizeFree[1])
	// common (32)
	b(cfg.FullscreenChangeResolution)
	w(cfg.FullscreenDisplayCnt)
	w(cfg.FullscreenDisplayNo)
	w(cfg.FullscreenResolutionCnt)
	w(cfg.FullscreenResolutionNo)
	w(cfg.FullscreenResolution[0])
	w(cfg.FullscreenResolution[1])
	w(cfg.FullscreenMode)
	w(cfg.FullscreenScale[0])
	w(cfg.FullscreenScale[1])
	b(cfg.FullscreenScaleSyncSwitch)
	w(cfg.FullscreenMove[0])
	w(cfg.FullscreenMove[1])
	w(cfg.AllSoundUserVolume)
	for _, v := range cfg.SoundUserVolume {
		w(v)
	}
	b(cfg.PlayAllSoundCheck)
	for _, v := range cfg.PlaySoundCheck {
		b(v)
	}
	w(cfg.BgmfadeVolume)
	b(cfg.BgmfadeUseCheck)
	stream = binary.LittleEndian.AppendUint32(stream, cfg.FilterColorARGB)
	b(cfg.FontProportional)
	stream.text(cfg.FontName)
	w(cfg.FontShadow)
	b(cfg.FontFutoku)
	w(cfg.MessageSpeed)
	b(cfg.MessageSpeedNowait)
	b(cfg.AutoModeOnoff)
	w(cfg.AutoModeMojiWait)
	w(cfg.AutoModeMinWait)
	// cursor autohide
	b(cfg.MouseCursorHideOnoff)
	w(cfg.MouseCursorHideTime)
	// flags
	b(cfg.JitanNormalOnoff)
	b(cfg.JitanAutoOnoff)
	b(cfg.JitanMsgbkOnoff)
	w(cfg.JitanSpeed)
	w(cfg.KoeMode)
	w(int64(len(cfg.Chrkoe)))
	for _, c := range cfg.Chrkoe {
		b(c.Onoff)
		stream = append(stream, 0, 0, 0)
		w(min(max(c.Volume, 0), 255))
	}
	b(cfg.MessageChrcolorFlag)
	w(4)
	for i := 0; i < 4; i++ {
		v := i < len(cfg.ObjectDispFlag) && cfg.ObjectDispFlag[i]
		b(v)
	}
	w(4)
	for i := 0; i < 4; i++ {
		v := i < len(cfg.GlobalExtraSwitch) && cfg.GlobalExtraSwitch[i]
		b(v)
	}
	w(4)
	for i := 0; i < 4; i++ {
		var v int64
		if i < len(cfg.GlobalExtraMode) {
			v = cfg.GlobalExtraMode[i]
		}
		w(v)
	}
	b(cfg.SleepFlag)
	b(cfg.NoWipeAnimeFlag)
	b(cfg.SkipWipeAnimeFlag)
	b(cfg.NoMwndAnimeFlag)
	b(cfg.WheelNextMessageFlag)
	b(cfg.KoeDontStopFlag)
	b(cfg.SkipUnreadFlag)
	// paths (with voice)
	b(cfg.SaveloadAlertFlag)
	b(cfg.SaveloadDblclickFlag)
	stream.text(cfg.SSPath)
	stream.text(cfg.EditorPath)
	stream.text(cfg.KoePath)
	stream.text(cfg.KoeToolPath)
	// v1.4
	b(cfg.JoypadSwapAB)
	b(cfg.JoypadSwapXY)
	return makeSaveFile(1, 4, stream, -1)
}
