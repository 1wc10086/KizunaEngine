// SPDX-License-Identifier: MPL-2.0

package session

import (
	"os"
	"time"

	"kizuna/enginego/brand/siglus/format"
)

// 全屏 MOV.PLAY / MOV.PLAY_WAIT 的本地参考时钟兜底。
//
// 背景：Rust 的 GlobalMovieState::tick（crates/siglus_scene_vm/src/runtime/
// globals.rs）按墙钟推进 timer_ms，到 total_ms 就 playing=false；
// wait.rs::is_blocked 随即将 global_movie 等待置为不阻塞。Go 侧此前把
// startedAt/durationMS 写进 movieState 却不读，waitMovie 只能靠宿主
// FinishPlaybackMovie 或按键跳过结束。KMMC 的 OP（mov/op.wmv）走
// MOV.PLAY_WAIT（movie.go 里 skip=false，**不可跳过**），一旦宿主回执丢失
// 就永久停在 waitMovie。
//
// 时长来源：OMV 走 probeOMV 包表；ASF/WMV 走 format.ProbeASFHeaderDuration
// （File Properties 的 play_duration-preroll，见 movie.go 的 movieCommand）。
//
// 职责边界：
//   - 只处理**全屏影片**（movie.path 非空）且**已知时长**（durationMS>0）；
//     对象影片等待走 movieObjWait，与本文件无关；
//   - 时长未知/资源失败（movieCommand 已 stub-complete）不接管；
//   - 不改变正常 movieDone 回执路径；MOV.PLAY（无 Wait）也按同一时钟在自然
//     结束时清理影片状态，贴近原版 GlobalMovieState::tick 的行为。
//
// 时钟语义：
//   - generation：serial 变化（换片/首次）重建；
//   - 宿主上报优先：新位置直接重建累计（seek、暂停恢复、宿主进度跳变）；
//   - 宿主停在某个位置不再上报：累计继续按墙钟推进，到点照样结束；
//   - 循环（loops>0）：参考时钟不决定终点，交回宿主；
//   - 明确暂停标记：冻结累计（Rust globals.rs 的 audio master clock 语义）。
type movieWaitClock struct {
	serial  uint32
	epoch   time.Time // 上一拍时刻（墙钟增量基准）
	accumMS uint64    // 已累计的播放毫秒（会被宿主进度重建）
	lastPos uint64    // 最近一次宿主上报位置
	paused  bool      // 宿主明确的播放/暂停标记；有则冻结累计
	valid   bool
}

// resetMovieWaitClock 在影片代际变化时重建参考时钟。
func (h *hostBridge) resetMovieWaitClock(now time.Time) {
	c := &h.movie.waitClock
	c.serial = h.movie.serial
	c.epoch = now
	c.accumMS = uint64(h.movie.positionMS)
	c.lastPos = uint64(h.movie.positionMS)
	c.valid = true
}

// probeASFDuration 读取 ASF/WMV header 的 File Properties 播放时长（毫秒）。
// 失败返回 (0,false)：时长未知，交给宿主媒体回报。
func (s *Session) probeASFDuration(path string) (uint32, bool) {
	if path == "" {
		return 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	info, err := format.ProbeASFHeaderDuration(f)
	if err != nil || info.PlayDurationMS == 0 || info.PlayDurationMS > uint64(^uint32(0)) {
		return 0, false
	}
	return uint32(info.PlayDurationMS), true
}

// SetPlaybackMoviePaused 记录宿主对当前全屏影片的明确播放/暂停标记。
//
// Rust 的 GlobalMovieState::tick 在“音频作为主钟”（audio_id 非空）时冻结
// 本地 timer_ms；这里给宿主一个对称的开关：一旦宿主上报明确暂停，参考时钟
// 冻结累计，避免把暂停时间算成播放。当前 wire 的 UpdatePlaybackMovie 只带
// serial/position/loops，没有暂停位；宿主如有明确标记，经此入口设置即可。
func (s *Session) SetPlaybackMoviePaused(paused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host != nil {
		s.host.movie.waitClock.paused = paused
	}
}

// tickMovieWait 每帧调用一次，在宿主没有回执 movieDone 时按已知时长放行
// 全屏 MOV.PLAY_WAIT，并为无 Wait 的 MOV.PLAY 在自然结束时清理状态。它只做
// 减法：不改变正常回执路径，也不接管对象影片/音频/时间等待。
//
// 调用点：hostBridge.TickFrame 内，与 tickMovieObjectRealTime(now) 同参
// （同一个 now），这样本地墙钟与对象影片的 realTime 兜底共用同一帧基准。
func (h *hostBridge) tickMovieWait(now time.Time) {
	if h == nil || h.s == nil {
		return
	}
	m := &h.movie
	// 只处理全屏影片且已知时长；资源失败/未知时长不接管。
	if m.path == "" || m.durationMS == 0 {
		m.waitClock.valid = false
		return
	}
	c := &m.waitClock
	// generation 变化（含首次）：重建基点，本拍不判定，避免换片瞬间误判。
	if !c.valid || c.serial != m.serial {
		h.resetMovieWaitClock(now)
		return
	}
	delta := now.Sub(c.epoch).Milliseconds()
	if delta < 0 {
		delta = 0 // 时钟回拨不推进
	}
	c.epoch = now
	// 宿主上报优先：真实新进度重建累计（seek、暂停恢复、循环边界）。
	if m.progressKnown {
		if m.loops > 0 {
			// 循环播放：参考时钟无法决定终点，交回宿主/玩家跳过。
			c.lastPos = uint64(m.positionMS)
			return
		}
		pos := uint64(m.positionMS)
		if pos != c.lastPos {
			c.accumMS = pos
			c.lastPos = pos
			if c.accumMS >= uint64(m.durationMS) {
				h.endMovie(0)
			}
			return
		}
	}
	// 宿主停在原位置不再上报：继续按墙钟累计，到点照样结束。
	if !c.paused {
		c.accumMS += uint64(delta)
	}
	if c.accumMS >= uint64(m.durationMS) {
		h.endMovie(0)
	}
}
