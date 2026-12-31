package classic

import (
	"time"

	"kizuna/enginego/core"
)

// LINK 的扩展调用 33 和 402 在自己的消息循环中推进。进入普通选项状态
// 会让宿主停掉计时器，还会把「中止」当成脚本选项绘制并抢占触摸区域。
func (s *Session) startTimedGame(now time.Time) {
	s.step = core.StepWait
	s.next = now
	s.dirty = true
}

// CAPI 的帧驱动路径调用 Run，普通等待定时器调用 Advance。两者共用同一
// 单调时钟，不能把定时唤醒算作一次按键。游戏结果只交给后续 SCR 一次。
func (s *Session) tickTimedGame() bool {
	if s.railway2Active() && s.panel.page == "" {
		s.tickRailway2(time.Now())
		return true
	}
	if s.campusModalActive() && s.panel.page == "" {
		// 原版子窗口（结局 CG / 窃盗 HUD / 倒计时）在 Run/Advance 路径上推进。
		s.tickCampusWindow(time.Now())
		return true
	}
	if s.step != core.StepWait || s.panel.page != "" {
		return false
	}
	switch {
	case s.trainRunning():
		s.tickTrain(time.Now())
	case s.camera.active:
		s.camera.update(time.Now())
		if s.camera.done() {
			s.finishCamera()
		}
	case s.clinic.active:
		s.clinic.update(time.Now())
		if s.clinic.finished {
			s.playClinic()
		}
	default:
		return false
	}
	return true
}

func (s *Session) leaveTimedGame() {
	if s.gameHeld {
		s.discardGameUp = true
		s.gameHeld = false
	}
	s.step = core.StepContinue
	s.dirty = true
	s.next = time.Time{}
}
