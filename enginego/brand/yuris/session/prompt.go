package session

import (
	"fmt"

	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/core"
)

// DIALOG 的宿主桥（core.PromptDialogExposer / NamePrompter / YesNoPrompter）。
//
// YU-RIS 的 DIALOG 是引擎模态窗（官方 MessageBox 家族）；内核把它变成
// 「任务挂起 + 宿主回答」。这里把挂起请求投影成协议的 prompt 对话框：
//   - 按钮询问（OK/OKCANCEL/YESNO/YESNOCANCEL）→ yes/no/cancel 按钮；
//   - 文本输入（INPUT）→ 输入框 + confirm 按钮。
//
// 回答路径有三条：OpSubmitYesNo（是/否）、OpSubmitName（文本）、以及
// 宿主按按钮热区发来的 Pointer。三条路径都落到 answerDialog。

var (
	_ core.PromptDialogExposer = (*Session)(nil)
	_ core.NamePrompter        = (*Session)(nil)
	_ core.YesNoPrompter       = (*Session)(nil)
)

// promptButtonSize 是投影按钮的统一尺寸（引擎坐标）。
const (
	promptButtonW = int32(160)
	promptButtonH = int32(56)
	promptGap     = int32(24)
)

// PromptDialog 实现 core.PromptDialogExposer。
func (s *Session) PromptDialog() core.PromptDialog {
	s.mu.Lock()
	defer s.mu.Unlock()
	dialogs := s.vmDialogs()
	if len(dialogs) == 0 {
		return core.PromptDialog{}
	}
	return s.promptDialogLocked(dialogs[0])
}

// promptDialogLocked 投影一条挂起请求（已锁定会话）。
func (s *Session) promptDialogLocked(req rt.DialogRequest) core.PromptDialog {
	out := core.PromptDialog{
		Active: true, YesNo: !req.Input,
		Title: req.CaptionDisplayDefault(), Prompt: req.TextDisplayDefault(),
		Edit: req.DefaultInputDisplayDefault(), DefaultButton: int(req.DefaultButton),
		Icon: int(req.Icon), MaxLength: int(req.InputLimit),
	}
	if req.Input {
		out.Buttons = append(out.Buttons, core.PromptButton{ID: core.PromptButtonConfirm})
	} else {
		count := req.Buttons.Count()
		for i := 1; i <= count; i++ {
			switch req.Buttons.Label(i) {
			case "ok":
				out.Buttons = append(out.Buttons, core.PromptButton{ID: core.PromptButtonConfirm})
			case "yes":
				out.Buttons = append(out.Buttons, core.PromptButton{ID: core.PromptButtonYes})
			case "no":
				out.Buttons = append(out.Buttons, core.PromptButton{ID: core.PromptButtonNo})
			default:
				out.Buttons = append(out.Buttons, core.PromptButton{ID: core.PromptButtonCancel})
			}
		}
	}
	// Return a host-facing copy with computed hitboxes; the VM request remains untouched.
	layout := promptLayoutFor(int(s.info.Width), int(s.info.Height), &out)
	out.Buttons = layout.buttons
	return out
}

// SetPromptText 实现 core.PromptTextSetter：宿主 IME 的当前文字缓存起来，
// DIALOG[INPUT] 的帧内绘制用它显示；回答文本以 SubmitName 提交的为准。
//
// 记录所属请求 ID：下一条 INPUT 出现时 promptRuns 据此丢弃上一条的暂存文字。
func (s *Session) SetPromptText(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.promptDefault = text
	if id := s.currentDialogID(); id != 0 {
		s.promptDialogID = id
	}
}

// SubmitYesNo 实现 core.YesNoPrompter。
func (s *Session) SubmitYesNo(yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	dialogs := s.vmDialogs()
	if len(dialogs) == 0 {
		return false
	}
	req := dialogs[0]
	button := 2
	if yes {
		button = 1
	}
	// YesNoCancel 的 cancel 只能由按钮热区回答（协议没有第三个答案）。
	if req.Buttons.Count() < 2 {
		button = 1
	}
	return s.answerDialog(req.ID, button, "")
}

// SubmitName 实现 core.NamePrompter（INPUT 模式的文本回答）。
func (s *Session) SubmitName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	dialogs := s.vmDialogs()
	if len(dialogs) == 0 || !dialogs[0].Input {
		return false
	}
	return s.answerDialog(dialogs[0].ID, 1, name)
}

// promptHit 处理 prompt 按钮热区（Pointer 已锁定会话）。
// 命中返回 true（事件已消费，不再进入输入状态机）。
func (s *Session) promptHit(x, y int32) bool {
	dialogs := s.vmDialogs()
	if len(dialogs) == 0 {
		return false
	}
	dialog := s.promptDialogLocked(dialogs[0])
	for _, b := range dialog.Buttons {
		if x >= b.X && y >= b.Y && x < b.X+b.W && y < b.Y+b.H {
			text := ""
			if dialogs[0].Input && b.ID == core.PromptButtonConfirm {
				// INPUT 模式的确认按钮必须提交**玩家正在输入的文字**。
				// 宿主把 IME 当前文字同步在 promptDefault（OpPromptText），
				// 而按钮点击走 Pointer，不带文本参数；旧实现直接传空串，
				// 玩家敲进去的名字会被丢成 DEFSTR 缺省甚至空串。
				// 用 promptIMETextLocked：只认属于本条请求的文字。
				text = s.promptIMETextLocked()
			}
			return s.answerDialog(dialogs[0].ID, promptButtonIndex(dialog, b.ID), text)
		}
	}
	return false
}

// promptButtonIndex 把按钮 ID 映射成内核的 1 基按钮序号。
func promptButtonIndex(dialog core.PromptDialog, id string) int {
	for i, b := range dialog.Buttons {
		if b.ID == id {
			return i + 1
		}
	}
	return 1
}

// answerDialog 回答最老的挂起 DIALOG（已锁定会话）。
func (s *Session) answerDialog(id uint64, button int, text string) bool {
	if s.vm == nil {
		return false
	}
	for _, req := range s.vm.Dialogs() {
		if req.ID != id || !req.Input || req.InputLimit == 0 {
			continue
		}
		if uint64(len([]rune(text))) > uint64(req.InputLimit) {
			s.lastErr = fmt.Sprintf("DIALOG#%d 输入 %d 字，超过 INPUTLIMIT=%d", id, len([]rune(text)), req.InputLimit)
			return false
		}
		break
	}
	if d := s.vm.AnswerDialog(id, button, text); d.Code != "" {
		s.lastErr = d.Detail
		return false
	}
	// 回答后一并清掉 IME 暂存文字及其所属请求：它属于刚结束的那一次 INPUT。
	// 留着会让下一个 INPUT 对话框预填上一次的答案（玩家会以为自己打的字
	// 没被清掉）。
	s.promptDefault = ""
	s.promptDialogID = 0
	// 回答后立即推进一帧：任务从模态挂起恢复。
	s.pumpLocked()
	return true
}

// vmDialogs 返回挂起请求（已锁定会话）。
func (s *Session) vmDialogs() []rt.DialogRequest {
	if s.vm == nil {
		return nil
	}
	return s.vm.Dialogs()
}

// pumpLocked is also used when an answer releases the task immediately.
func (s *Session) pumpLocked() { s.pump() }
