// nact_init、nact_reset 与 sys_reset 的 VM 状态衔接。
package engine

func (e *Engine) resetScriptState() {
	e.IsQuit, e.Restart = false, false
	e.sysSetCharacterEncoding(ShiftJIS)
	e.Msg, e.Sel = Message{}, Selection{}
	e.msgInit()
	e.selInit()
	e.IsMsgOut = true
	e.MsgHankakuMode = 0
	e.messageWaitEnable, e.messageWaitCancelled, e.messageWaitCancel = false, false, false
	e.messageWaitTime = 0
	e.FncReturnValue = 0
	e.CurrentPage, e.CurrentAddr = e.Page, e.Index
	if e.DataTableFile != nil {
		e.DataTableFile.Release()
		e.DataTableFile = nil
	}
	e.DataTableAddr = nil
	e.lastMessage = ""
	e.LastErr = ""
	e.waitMS = 0
	e.mouseButton, e.mousePulse, e.inputPulse = 0, 0, 0
	e.mousePulseRead, e.inputPulseRead = false, false
	e.gameTitle = ""
	clear(e.rawKey[:])
	e.resetVariables()
	e.vaReset()
	e.cmdzReset()
	e.cmd2FReset()
	e.schedOnEvent(schedSleep)
	setPatchEC(!e.IsS380)
	patchEmen, patchG0 = false, false
}

// restartScript 在当前 VM 协程内回到剧本第 0 页，保留已挂载的资源和存档路径。
func (e *Engine) restartScript() error {
	if err := e.slReinit(); err != nil {
		return err
	}
	e.resetScriptState()
	e.AGS.MouseWarpEnabled = true
	e.AGS.InitPalette()
	e.cgReset()
	if e.Music != nil {
		e.Music.Reset()
	}
	e.cdTrack, e.cdNextLoop = 0, 0
	e.s39ainReset()
	return nil
}

func (e *Engine) tickBackgroundAnimation() {
	if cmdVIsVaAnimation && e.AGS != nil {
		e.vaAnimation()
	}
}
