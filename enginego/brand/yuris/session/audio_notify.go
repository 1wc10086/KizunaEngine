package session

import "kizuna/enginego/core"

// 宿主音频完成的回传接线（core.AudioNotifier）。
//
// 为什么需要它：本移植的解码在宿主侧（flutter_soloud / fvp），只有宿主知道
// 设备是否真的放完或打不开。官方世界里有两条事实由播放层直接反映到脚本：
//
//  1. 一次性音效（LOOP=1 / END=TOTALTIME）放完后 `SOUNDINFO[PLAY]` 立刻读回 0，
//     脚本 `es.SND.Wait` 之类靠它继续；
//  2. 解码失败时引擎把层退回 Stopped，脚本不会卡在永远等不到的回调上。
//
// 内核侧 `hasStream` 只表示"字节曾在手"，所以这两条都必须由宿主回报。语义
// 边界（保守，不发明）：内核只在"层已到终态"时收口（有限循环走满，或
// 播放头已越过 END），其余情况（无限循环、自定义 END/RESTART）只记一条
// Info 诊断，等内核自己的边界重开 —— 否则宿主的一次 EOF 会掐掉多轮 BGM。
//
// channel + 文件名是联合定位键：宿主事件里的 Path 是物化后的绝对路径
// （缓存目录 + 内容哈希），与脚本的包内名不同名，所以内核两种形态都比对
// （见 rt/sound_state.go 的 completionMatchesLayer），对不上就视为迟到回调。

// 编译期断言：本会话实现完成回报能力（capi 的 OpAudioDone 走类型断言）。
var _ core.AudioNotifier = (*Session)(nil)

// NotifyAudioCompleted 实现 core.AudioNotifier。
func (s *Session) NotifyAudioCompleted(file string, voice bool, channel uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vm == nil || s.disposed {
		return
	}
	// Keep the path intact so a completion from an older voice with the same
	// basename cannot stop its replacement. Do not pump a new VM frame from
	// this asynchronous notification; the next tick observes the new PLAY bit.
	s.vm.NotifySoundCompleted(file, voice, channel)
}
