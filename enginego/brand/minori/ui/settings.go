package ui

import "kizuna/enginego/brand/minori/state"

// CheckState 返回开关命令 cmd 对应的勾选状态。
// 字段名沿用 state.Settings 的 TSV 键映射；未知命令一律不勾选。
func CheckState(s state.Settings, cmd uint8) bool {
	switch cmd {
	case 6:
		return s.PlayMode != 0
	case 7:
		return s.PlayMode == 0
	case 36:
		return s.ModeNNL == 0
	case 37:
		return s.ModeNNL != 0
	case 10:
		return s.SkipShowing != 0
	case 11:
		return s.ScreenEffect != 0
	case 12:
		return s.Shadow != 0
	case 13:
		return s.Animation != 0
	case 14:
		return s.BacklogVoicePlayback != 0
	case 15:
		return s.StopVoiceAtNext != 0
	case 16:
		return s.ProgressInBackground != 0
	default:
		return false
	}
}

// TestChannel 是设置页试听音要走的通道；TestNone 表示该命令不试听。
type TestChannel int

const (
	TestNone TestChannel = iota
	TestBGM
	TestVoice
	TestSE
	TestHSE
)

// ConfigWidget 应用控件命令对设置的修改，返回需要播放的试听通道。
// 它对应原程序 config_widget 的纯设置部分；音频实现不在本包，
// 调用方拿到通道后自行播放并刷新音量。
//
// 36/37（演出脚本）在原程序里由引擎的点击分支直接写 mode_nnl，这里一并收进，
// 保持「一个命令入口改设置」的用法。voiceKeys 是当前作品的角色语音键。
func ConfigWidget(s *state.Settings, cmd uint8, voiceKeys []string) TestChannel {
	switch cmd {
	case 6:
		s.PlayMode = 1
	case 7:
		s.PlayMode = 0
	case 10:
		s.SkipShowing = boolToInt(s.SkipShowing == 0)
	case 11:
		s.ScreenEffect = boolToInt(s.ScreenEffect == 0)
	case 12:
		s.Shadow = boolToInt(s.Shadow == 0)
	case 13:
		s.Animation = boolToInt(s.Animation == 0)
	case 14:
		s.BacklogVoicePlayback = boolToInt(s.BacklogVoicePlayback == 0)
	case 15:
		s.StopVoiceAtNext = boolToInt(s.StopVoiceAtNext == 0)
	case 16:
		s.ProgressInBackground = boolToInt(s.ProgressInBackground == 0)
	case 20:
		s.MuteBGM = !s.MuteBGM
	case 21:
		s.MuteVoice = !s.MuteVoice
	case 22:
		s.MuteSE = !s.MuteSE
	case HSEMute:
		s.MuteHSE = !s.MuteHSE
	case HSETest:
		return TestHSE
	case 23, 24, 25:
		// 子目录界面用 config/ 下的试听音，扁平界面用根目录的旧文件名；
		// 本包只报告通道，文件选择留给音频层。
		switch cmd {
		case 23:
			return TestBGM
		case 24:
			return TestVoice
		default:
			return TestSE
		}
	case 36:
		s.ModeNNL = 0
	case 37:
		s.ModeNNL = 1
	default:
		if i, ok := VoiceCmdIndex(cmd); ok {
			s.ToggleVoiceFlag(state.VoiceKeyAt(voiceKeys, i))
		}
	}
	return TestNone
}

// ConfigSliderSet 把滑杆值写回设置。
func ConfigSliderSet(s *state.Settings, cmd uint8, v int64) {
	switch cmd {
	case 1:
		s.MessageSpeedTBR = v
	case 2:
		s.MessageSpeedRead = v
	case 3:
		s.MessageSpeedAutoPlay = v
	case 17:
		s.VolumeBGM = v
	case 18:
		s.VolumeVoice = v
	case 19:
		s.VolumeSE = v
	case HSEVolume:
		s.VolumeHSE = v
	}
}

func boolToInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
