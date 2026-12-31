package rt

import (
	"fmt"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
)

// DIALOG 的内核侧状态机（对应参考实现 yu-rt::dialog）。
//
// 官方是同步阻塞的 MessageBox；内核改为「任务挂起 + 宿主回答」：
// DIALOG 处理器把请求挂进 vm.dialogs 并让当前任务停住，宿主通过
// AnswerDialog 回答后才恢复。内核只持有事实（原始字节），不做呈现。
//
// 扩展参数（STR2..8/A*/E*/FILEOPEN/CHECK* 等）在官方 0.495 处理体里
// 没有任何读取点：内核按官方行为接受并忽略，只保留名字供诊断。

// DialogButtons 是按钮组合（顺序即 LET 的 1 基下标）。
type DialogButtons int

const (
	DialogOK DialogButtons = iota
	DialogOKCancel
	DialogYesNo
	DialogYesNoCancel
)

// Count 是可按下的按钮数（= LET 的最大合法值）。
func (b DialogButtons) Count() int {
	switch b {
	case DialogOK:
		return 1
	case DialogOKCancel, DialogYesNo:
		return 2
	default:
		return 3
	}
}

// String 是宿主呈现用标签。
func (b DialogButtons) String() string {
	switch b {
	case DialogOK:
		return "ok"
	case DialogOKCancel:
		return "ok_cancel"
	case DialogYesNo:
		return "yes_no"
	default:
		return "yes_no_cancel"
	}
}

// Label 返回第 index（1 基）个按钮的标签名。
func (b DialogButtons) Label(index int) string {
	switch b {
	case DialogOK:
		if index == 1 {
			return "ok"
		}
	case DialogOKCancel:
		if index == 1 {
			return "ok"
		}
		if index == 2 {
			return "cancel"
		}
	case DialogYesNo:
		if index == 1 {
			return "yes"
		}
		if index == 2 {
			return "no"
		}
	case DialogYesNoCancel:
		if index == 1 {
			return "yes"
		}
		if index == 2 {
			return "no"
		}
		if index == 3 {
			return "cancel"
		}
	}
	return ""
}

// DialogIcon 是图标（官方 ICON 槽 1..4）。
type DialogIcon int

const (
	DialogIconNone DialogIcon = iota
	DialogIconInformation
	DialogIconQuestion
	DialogIconWarning
	DialogIconError
)

// DialogIconFromSlot 由 ICON 参数映射。
func DialogIconFromSlot(v int64) DialogIcon {
	switch v {
	case 1:
		return DialogIconInformation
	case 2:
		return DialogIconQuestion
	case 3:
		return DialogIconWarning
	case 4:
		return DialogIconError
	}
	return DialogIconNone
}

// DialogRequest 是一次待回答的 DIALOG。
type DialogRequest struct {
	ID      uint64
	Task    TaskID
	Caption []byte
	Text    []byte
	Buttons DialogButtons
	// DefaultButton 是 DEFBUTTON 原值（0 = 未指定）。
	DefaultButton byte
	Icon          DialogIcon
	// Input 表示文本输入框（按钮固定为 OK）。
	Input      bool
	InputLimit uint32
	// DefaultInput 是输入框初始文本（DEFSTR）。
	DefaultInput []byte
	// LetTarget 是 LET 目标（按钮序号写回）。
	LetTarget *LValue
	// LetStrTarget 是 LETSTR 目标（仅 INPUT 模式写回输入文本）。
	LetStrTarget *LValue
	// IgnoredParams 是官方从不读取的已声明参数名。
	IgnoredParams []string
	// Codec 是发起时脚本的文本 codec（caption/text/default_input 的字节解释）。
	// 缺省零值 = CP932（Codec 的 iota 首项），与原版一致；GBK/Big5/UTF-8
	// 补丁版按各域 codec 呈现输入框文本。
	Codec format.Codec
}

// DisplayCodec 返回呈现用 codec（零值即 CP932，无需哨兵）。
func (r *DialogRequest) DisplayCodec() format.Codec { return r.Codec }

// AcceptsButton 报告按钮序号是否合法。
func (r *DialogRequest) AcceptsButton(button int) bool {
	return button >= 1 && button <= r.Buttons.Count()
}

// CaptionDisplay 是 CAPTION 的显示文本（显式 codec；宿主可用 DisplayCodec()）。
func (r *DialogRequest) CaptionDisplay(codec format.Codec) string {
	return codec.Decode(r.Caption)
}

// TextDisplay 是 STR 的显示文本（显式 codec）。
func (r *DialogRequest) TextDisplay(codec format.Codec) string {
	return codec.Decode(r.Text)
}

// DefaultInputDisplay 是 DEFSTR 的显示文本（显式 codec）。
func (r *DialogRequest) DefaultInputDisplay(codec format.Codec) string {
	return codec.Decode(r.DefaultInput)
}

// CaptionDisplayDefault 用请求自带的 codec 呈现 CAPTION（零值即 CP932）。
func (r *DialogRequest) CaptionDisplayDefault() string { return r.Codec.Decode(r.Caption) }

// TextDisplayDefault 用请求自带的 codec 呈现 STR。
func (r *DialogRequest) TextDisplayDefault() string { return r.Codec.Decode(r.Text) }

// DefaultInputDisplayDefault 用请求自带的 codec 呈现 DEFSTR。
func (r *DialogRequest) DefaultInputDisplayDefault() string {
	return r.Codec.Decode(r.DefaultInput)
}

// pendingDialog 是内核侧的挂起记录（请求 + 唯一 ID）。
type pendingDialog struct {
	req DialogRequest
}

// PushDialog 挂起一个 DIALOG（返回内核分配的 ID）。
func (v *Vm) PushDialog(req DialogRequest) uint64 {
	v.dialogSeq++
	req.ID = v.dialogSeq
	v.dialogs = append(v.dialogs, pendingDialog{req: req})
	return req.ID
}

// Dialogs 返回挂起请求的快照（宿主轮询用）。
func (v *Vm) Dialogs() []DialogRequest {
	out := make([]DialogRequest, 0, len(v.dialogs))
	for i := range v.dialogs {
		out = append(out, v.dialogs[i].req)
	}
	return out
}

// DialogPending 报告任务是否在等一条回答。
func (v *Vm) DialogPending(task TaskID) bool {
	for i := range v.dialogs {
		if v.dialogs[i].req.Task == task {
			return true
		}
	}
	return false
}

// AnswerDialog 回答一条 DIALOG。
// button = 1 基按钮序号（非 INPUT 模式）；text = 输入框文本（INPUT 模式）。
//
// 官方 LET = **原始按钮号**（左起第几个按钮，REA 0x440056/0x4400ea/…）——
// 不是 MessageBox 返回码映射。INPUT 模式的自绘对话框只有 OK（模板
// `0x8083c4`），所以合法按钮恒为 1；LET 写回同一原始序号。LETSTR 只在
// INPUT 模式写输入文本，且按**请求发起时捕获的 codec**编码（补丁工程可能
// 不是 CP932）。空文本合法（官方 `Some(b\"\")`）。
func (v *Vm) AnswerDialog(id uint64, button int, text string) diag.Diag {
	idx := -1
	for i := range v.dialogs {
		if v.dialogs[i].req.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return diag.WithDetail(diag.Recoverable(diag.CodeDialog, diag.BoundaryScript),
			"DIALOG#%d 不存在或已回答", id)
	}
	req := v.dialogs[idx].req
	// Validate before removing: a rejected host answer keeps the modal request live.
	// 参考 `answer_dialog` 对**所有**模式都先做 accepts_button 校验（INPUT 的
	// 合法范围也是 1..=Count()，即恒 1）。
	if !req.AcceptsButton(button) {
		return diag.WithDetail(diag.Recoverable(diag.CodeDialog, diag.BoundaryScript),
			"DIALOG#%d 按钮序号 %d 越界（合法 1..=%d）", id, button, req.Buttons.Count())
	}
	v.dialogs = append(v.dialogs[:idx], v.dialogs[idx+1:]...)
	if req.LetTarget != nil {
		if d := v.WriteLValue(*req.LetTarget, IntValue(int64(button))); d.Code != "" {
			return d
		}
	}
	if req.Input && req.LetStrTarget != nil {
		encoded, d := req.Codec.Encode(text)
		if d.Code != "" {
			encoded = []byte(text)
		}
		if d := v.WriteLValue(*req.LetStrTarget, StrValue(encoded)); d.Code != "" {
			return d
		}
	}
	return diag.Diag{}
}

// IgnoredDIALOGParams 是官方处理体从不读取的参数名（按 0.495 ysc 表）。
var IgnoredDIALOGParams = []string{
	"STR2", "STR3", "STR4", "STR5", "STR6", "STR7", "STR8",
	"A", "A2", "A3", "A4", "A5", "A6", "A7", "A8",
	"E", "E2", "E3", "E4", "E5", "E6", "E7", "E8",
	"FILEOPEN", "FILEEXT", "FOLDER", "CHECKBOX", "SLIDER", "NOWAIT",
}

var _ = fmt.Sprintf
