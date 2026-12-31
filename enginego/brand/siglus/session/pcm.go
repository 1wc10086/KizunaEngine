// SPDX-License-Identifier: MPL-2.0

package session

import (
	"fmt"

	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

// 全局 PCM（GLOBAL.PCM，chain[0]=43）的宿主通道基址。
//
// 为什么 PCMCH 从 +1 起算：Rust 内部全局 PCM 占槽 0、PCMCH[channel] 占槽
// channel+1（audio/sfx_engine.rs PcmEngine::channel_slot），两者是独立播放器。
// 若共用同一宿主通道，PCMCH[0] 播放会把全局 PCM 顶掉；故全局 PCM 用基址本身，
// PCMCH[channel] 用 基址+1+channel，见 pcmchChannel。
const (
	pcmBaseChannel   = voiceChannel + 1 // 18：全局 PCM
	pcmchBaseChannel = pcmBaseChannel + 1
	// 全局 1 个 + PCMCH 最多 256 个通道（Rust 原版存档口径上限，见 pcmchCount）。
	pcmMaxChannels = 257
)

// pcmState 是全局 PCM 的单实例状态（Rust ctx.pcm 的全局槽）。
type pcmState struct {
	path    string
	serial  uint32
	playing bool
	volume  int64
}

func (h *hostBridge) globalPCM() *pcmState {
	return formExtra[*pcmState](h, "pcmState", func() *pcmState {
		return &pcmState{volume: 255}
	})
}

// pcmAudioFile 按 Rust PcmEngine 的子目录解析 PCM 文件：其 sub_dir 为 "wav"
// （sfx_engine.rs PcmEngine::new），不是字面上的 "pcm"。再依次回退 "pcm" 与
// 仓库根目录，兼容个别按 Go 习惯摆放的游戏目录。
func (h *hostBridge) pcmAudioFile(name string) (string, error) {
	return h.tryAudioFile(name, "wav", "pcm", "")
}

func (h *hostBridge) tryAudioFile(name string, subdirs ...string) (string, error) {
	var lastErr error
	for _, subdir := range subdirs {
		path, err := h.s.audioFile(subdir, name)
		if err == nil {
			return path, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("audio %q not found", name)
	}
	return "", lastErr
}

// playGlobalPCM 播放全局 PCM。失败只记日志并返回 false（Rust 同为记 note 后
// 继续，既不 fault 脚本也不产生事件），调用方据此决定后续状态。
func (h *hostBridge) playGlobalPCM(name string) bool {
	if name == "" {
		return false
	}
	path, err := h.pcmAudioFile(name)
	if err != nil {
		core.Logf("siglus: PCM.PLAY %s: %v", name, err)
		return false
	}
	return h.playGlobalPCMPath(path)
}

// playGlobalPCMPath 在已解析路径上发全局 PCM 事件（PCMEVENT 行播放复用）。
func (h *hostBridge) playGlobalPCMPath(path string) bool {
	st := h.globalPCM()
	h.sound.nextSerial++
	st.path, st.serial, st.playing = path, h.sound.nextSerial, true
	h.soundEvent(soundSE, pcmBaseChannel, core.AudioEvent{
		Path: path, Serial: st.serial, Volume: float64(st.volume) / 255,
	})
	return true
}

func (h *hostBridge) stopGlobalPCM() {
	st := h.globalPCM()
	if st.playing || st.path != "" {
		h.soundEvent(soundStopSE, pcmBaseChannel, core.AudioEvent{})
	}
	volume := st.volume
	*st = pcmState{volume: volume}
}

func (h *hostBridge) pcmCommand(op int32, args []vm.Value, meta vm.CallMeta) bool {
	switch op {
	case vm.ELM_PCM_PLAY:
		name := stringArg(args, 0)
		if name == "" {
			// Rust pcm.rs：无字符串参数时落到通用属性存取。
			h.storeOrPushProp(uint32(vm.ELM_GLOBAL_PCM), op, meta, args)
			return true
		}
		// Rust PLAY 成功也不压栈返回值（返回值由 VM 的 dispatchCommand
		// 默认逻辑补），这里同样不 push。
		h.playGlobalPCM(name)
	case vm.ELM_PCM_STOP:
		h.stopGlobalPCM()
	default:
		h.storeOrPushProp(uint32(vm.ELM_GLOBAL_PCM), op, meta, args)
	}
	return true
}
