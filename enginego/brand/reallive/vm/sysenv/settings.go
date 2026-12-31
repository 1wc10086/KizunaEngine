// Package sysenv ports the RealLive system environment from siglus_rs-main
// (crates/reallive): player settings and system command state, keyboard and
// mouse state, clocks and timers, and the data behind the in-engine dialogs.
package sysenv

import (
	"fmt"

	"kizuna/enginego/brand/reallive/format"
)

// System command numbers (#SYSCOM, InvokeSyscom).
const (
	SyscomSave                      int32 = 0
	SyscomLoad                      int32 = 1
	SyscomMessageSpeed              int32 = 2
	SyscomWindowAttributes          int32 = 3
	SyscomVolumeSettings            int32 = 4
	SyscomDisplayMode               int32 = 5
	SyscomMiscellaneousSettings     int32 = 6
	SyscomVoiceSettings             int32 = 8
	SyscomFontSelection             int32 = 9
	SyscomBgmFade                   int32 = 10
	SyscomBgmSettings               int32 = 11
	SyscomWindowDecorationStyle     int32 = 12
	SyscomAutoModeSettings          int32 = 13
	SyscomReturnToPreviousSelection int32 = 14
	SyscomUseKoe                    int32 = 15
	SyscomDisplayVersion            int32 = 16
	SyscomShowWeather               int32 = 17
	SyscomShowObject1               int32 = 18
	SyscomShowObject2               int32 = 19
	SyscomClassifyText              int32 = 20
	SyscomGeneric1                  int32 = 21
	SyscomGeneric2                  int32 = 22
	SyscomOpenManualPath            int32 = 24
	SyscomSetSkipMode               int32 = 25
	SyscomAutoMode                  int32 = 26
	SyscomMenuReturn                int32 = 28
	SyscomExitGame                  int32 = 29
	SyscomHideMenu                  int32 = 30
	SyscomShowBackground            int32 = 31
	SyscomCount                           = 32
)

// DefaultLabel is the label the built-in menu uses when #SYSCOM.nnn gives
// none.
func DefaultLabel(index int32) string {
	switch index {
	case SyscomSave:
		return "セーブ"
	case SyscomLoad:
		return "ロード"
	case SyscomMessageSpeed:
		return "文字表示速度"
	case SyscomWindowAttributes:
		return "ウィンドウ背景色"
	case SyscomVolumeSettings:
		return "音量"
	case SyscomDisplayMode:
		return "フルスクリーン"
	case SyscomMiscellaneousSettings:
		return "その他の設定"
	case SyscomVoiceSettings:
		return "音声モード"
	case SyscomFontSelection:
		return "フォント"
	case SyscomBgmFade:
		return "BGMフェード"
	case SyscomWindowDecorationStyle:
		return "ウィンドウデザイン"
	case SyscomAutoModeSettings:
		return "オートモード設定"
	case SyscomReturnToPreviousSelection:
		return "前の選択肢に戻る"
	case SyscomUseKoe:
		return "キャラクターボイス"
	case SyscomDisplayVersion:
		return "バージョン情報"
	case SyscomShowWeather:
		return "天候エフェクト"
	case SyscomShowObject1:
		return "オブジェクト１"
	case SyscomShowObject2:
		return "オブジェクト２"
	case SyscomClassifyText:
		return "既読文字色"
	case SyscomGeneric1:
		return "設定１"
	case SyscomGeneric2:
		return "設定２"
	case SyscomOpenManualPath:
		return "マニュアル"
	case SyscomSetSkipMode:
		return "既読スキップ"
	case SyscomAutoMode:
		return "オートモード"
	case SyscomMenuReturn:
		return "タイトルに戻る"
	case SyscomExitGame:
		return "ゲーム終了"
	case SyscomHideMenu:
		return "メニューを閉じる"
	case SyscomShowBackground:
		return "ウィンドウを消す"
	default:
		return ""
	}
}

// WindowAttr is the five components of a window background (#WINDOW_ATTR).
type WindowAttr struct {
	R, G, B, Alpha int32
	// Filter is 0 for subtractive, 1 for alpha blend.
	Filter int32
}

// DefaultWindowAttr is the window background used when #WINDOW_ATTR is
// missing or malformed.
func DefaultWindowAttr() WindowAttr {
	return WindowAttr{Alpha: 128, Filter: 1}
}

// WindowAttrFromSlice parses the values of #WINDOW_ATTR. Five or more values
// take the filter from the fifth; exactly four use alpha blending.
func WindowAttrFromSlice(values []int32) (WindowAttr, bool) {
	switch {
	case len(values) >= 5:
		return WindowAttr{
			R: values[0], G: values[1], B: values[2],
			Alpha: values[3], Filter: values[4],
		}, true
	case len(values) == 4:
		return WindowAttr{
			R: values[0], G: values[1], B: values[2],
			Alpha: values[3], Filter: 1,
		}, true
	default:
		return WindowAttr{}, false
	}
}

// Indices into the per-channel volume and enable arrays.
const (
	ChannelBGM = iota
	ChannelKOE
	ChannelPCM
	ChannelSE
)

// Settings are the player settings behind the system command menu.
type Settings struct {
	// MessageSpeed is 0 (slowest) .. 255 (fastest); MessageNoWait shows text
	// at once.
	MessageSpeed  int32
	MessageNoWait bool
	// KoeMode is text only, text and voice, or voice only.
	KoeMode       int32
	BgmKoeFade    bool
	BgmKoeFadeVol int32
	// Volume and Enabled are BGM, KOE, PCM and SE (volumes 0-255).
	Volume  [4]int32
	Enabled [4]bool

	AutoMode     bool
	AutoCharTime int32
	AutoBaseTime int32
	FontQuality  int32
	FontWeight   int32
	FontShadow   int32
	WindowAttr   WindowAttr
	ShowObject   [2]bool
	ShowWeather  bool
	ClassifyText bool
	Generic      [2]int32
	// ScreenMode is 1 windowed, 0 full screen.
	ScreenMode       int32
	CursorMono       bool
	SkipAnimations   bool
	LowPriority      bool
	ConfirmSaveLoad  bool
	ReduceDistortion bool
	SoundQuality     int32
	// UseKoe holds per-character voice switches (SetUseKoe), keyed by
	// character id.
	UseKoe map[int32]bool
	// WakuAll is the waku pattern for all windows (SetWakuAll).
	WakuAll int32
}

// Defaults wraps the initial settings the Def* functions report.
type Defaults struct{ Settings }

// SettingsFromGameexe reads the initial player settings.
func SettingsFromGameexe(exe *format.Gameexe) Settings {
	flag := func(key string, fallback bool) bool {
		if value, ok := exe.Int(key); ok {
			return value != 0
		}
		return fallback
	}
	windowAttr, ok := WindowAttrFromSlice(exe.Ints("WINDOW_ATTR"))
	if !ok {
		windowAttr = DefaultWindowAttr()
	}
	return Settings{
		MessageSpeed:  exe.IntOr("INIT_MESSAGE_SPEED", 30),
		MessageNoWait: flag("INIT_MESSAGE_SPEED_MOD", false),
		KoeMode:       exe.IntOr("INIT_KOEMODE", 0),
		BgmKoeFade:    flag("INIT_BGMKOEFADE", true),
		BgmKoeFadeVol: exe.IntOr("INIT_BGMKOEFADEVOL", 128),
		Volume: [4]int32{
			exe.IntOr("INIT_BGMVOLUME_MOD", 255),
			exe.IntOr("INIT_KOEVOLUME_MOD", 255),
			exe.IntOr("INIT_PCMVOLUME_MOD", 255),
			exe.IntOr("INIT_SEVOLUME_MOD", 255),
		},
		Enabled: [4]bool{
			flag("INIT_BGMONOFF_MOD", true),
			flag("INIT_KOEONOFF_MOD", true),
			flag("INIT_PCMONOFF_MOD", true),
			flag("INIT_SEONOFF_MOD", true),
		},
		AutoMode:         flag("INIT_AUTOMODE_ONOFF_MOD", false),
		AutoCharTime:     exe.IntOr("INIT_AUTOCHARTIME_MOD", 100),
		AutoBaseTime:     exe.IntOr("INIT_AUTOBASETIME_MOD", 2000),
		FontQuality:      exe.IntOr("INIT_FONT_QUALITY", 2),
		FontWeight:       exe.IntOr("INIT_FONT_WEIGHT", 0),
		FontShadow:       exe.IntOr("INIT_FONT_SHADOW", 1),
		WindowAttr:       windowAttr,
		ShowObject:       [2]bool{flag("INIT_OBJECT1_ONOFF_MOD", true), flag("INIT_OBJECT2_ONOFF_MOD", true)},
		ShowWeather:      flag("INIT_WEATHER_ONOFF_MOD", true),
		ClassifyText:     flag("INIT_CLASSIFYTEXT_MOD", false),
		Generic:          [2]int32{exe.IntOr("INIT_ORIGINALSETING1_MOD", 0), exe.IntOr("INIT_ORIGINALSETING2_MOD", 0)},
		ScreenMode:       exe.IntOr("INIT_SCREENMODE", 1),
		CursorMono:       false,
		SkipAnimations:   false,
		LowPriority:      false,
		ConfirmSaveLoad:  true,
		ReduceDistortion: false,
		SoundQuality:     5,
		UseKoe:           make(map[int32]bool),
		WakuAll:          0,
	}
}

// Syscom is the visibility and enablement of each system command: 0 hidden,
// 1 shown, 2 shown but disabled.
type Syscom struct {
	States [SyscomCount]int32
	// MenuEnabled is HideSyscom()/EnableSyscom() without an argument.
	MenuEnabled bool
	// SkipModeAllowed is EnableSkipMode/DisableSkipMode.
	SkipModeAllowed bool
	// SkipMode is the main game's skip mode (SetSkipMode/SetLocalSkipMode).
	SkipMode bool
}

// SyscomFromGameexe reads the initial system command state.
func SyscomFromGameexe(exe *format.Gameexe) Syscom {
	states := [SyscomCount]int32{}
	for index := range states {
		states[index] = 1
	}
	// Games list the commands they use; others start hidden.
	if len(exe.Filter("SYSCOM.")) > 0 {
		for index := range states {
			if !exe.Exists(fmt.Sprintf("SYSCOM.%03d", index)) {
				states[index] = 0
			}
		}
	}
	menuEnabled := true
	if value, ok := exe.Int("SYSCOM_USE"); ok {
		menuEnabled = value != 0
	}
	return Syscom{
		States:          states,
		MenuEnabled:     menuEnabled,
		SkipModeAllowed: true,
		SkipMode:        false,
	}
}

// State is the state of a system command (0 when the index is out of range).
func (s Syscom) State(index int32) int32 {
	if index < 0 || int(index) >= SyscomCount {
		return 0
	}
	return s.States[index]
}

// SetState changes the state of a system command, ignoring bad indices.
func (s *Syscom) SetState(index int32, state int32) {
	if index < 0 || int(index) >= SyscomCount {
		return
	}
	s.States[index] = state
}
