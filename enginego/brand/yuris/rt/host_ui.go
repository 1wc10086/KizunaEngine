package rt

import (
	"strings"

	"kizuna/enginego/brand/yuris/format"
)

// 宿主 UI 契约：`DIALOG` 的呈现视图 + 回答（对应参考 yu-engine/src/host_ui.rs）。
//
// 内核权威状态仍是 rt 的 DialogRequest（CP932 原始字节，LET/LETSTR 写回也由
// 内核完成）。本文件只做**呈现层**的稳定映射，不改变任何脚本语义：
//
//   - Go 壳直接用 HostDialog / HostDialogAnswer；
//   - 非 Go 壳（Android JNI、wasm/serve）用 DialogsJSON 的稳定 JSON 契约。
//
// 官方 `MessageBoxA` 的按钮语义是 1 基序号，所以这里只给**角色名**
// （`ok/cancel/yes/no`），按钮文案由各壳按自己的语言/主题决定 —— 这就是
// 「统一接口，实现看壳」。
//
// 证据锚点：rt/dialog.go（手册 other/dialog.html + REA 0x43fc74 的
// MessageBoxA 映射）；呈现/回答分离是内核侧既有契约，不是新语义。

// HostDialogKind 是宿主对话框类型（旧形态，保留给既有调用方）。
type HostDialogKind int

const (
	HostDialogMessage HostDialogKind = iota
	HostDialogInput
	HostDialogYesNo
	HostDialogYesNoCancel
)

func (k HostDialogKind) String() string {
	switch k {
	case HostDialogInput:
		return "input"
	case HostDialogYesNo:
		return "yesno"
	case HostDialogYesNoCancel:
		return "yesnocancel"
	default:
		return "message"
	}
}

// HostDialog 是一条待回答 DIALOG 的**呈现视图**（CP932 已解码；内核语义
// 仍是原始字节）。
//
// 所有字段都是宿主只读数据；回答走 HostDialogAnswer。
type HostDialog struct {
	// ID 是内核分配的稳定 ID（宿主回答时回传）。
	ID uint64
	// Task 是发起任务 ID（诊断用；呈现层可忽略）。
	Task string
	// Caption 是 `CAPTION` 的显示文本。
	Caption string
	// Text 是 `STR` 的显示文本。
	Text string
	// Buttons 是按钮组合（1 基序号即 LET 的写回值）。
	Buttons DialogButtons
	// DefaultButton 是 `DEFBUTTON` 原值（0 = 未指定；1..4 = 左起第几个）。
	DefaultButton uint8
	// Icon 是 `ICON` 映射结果。
	Icon DialogIcon
	// Input 是 `INPUT=…` 是否存在（存在 = 文本输入框；按钮固定为 OK）。
	Input bool
	// InputLimit 是 `INPUTLIMIT`（0 = 不限；壳侧输入框应据此限制字符数）。
	InputLimit uint32
	// DefaultInput 是 `DEFSTR`（输入框初始文本）。
	DefaultInput string
}

// HostDialogFromRequest 从内核请求映射出呈现视图（只做显示解码，不改原始字节）。
//
// codec 是显示层编解码器（补丁路线可能不是 CP932）；传需要显示解码的那个
// codec（通常来自 PatchProfile.Display().Default）。
func HostDialogFromRequest(request *DialogRequest, codec format.Codec) HostDialog {
	if request == nil {
		return HostDialog{}
	}
	return HostDialog{
		ID:            request.ID,
		Task:          string(request.Task),
		Caption:       request.CaptionDisplay(codec),
		Text:          request.TextDisplay(codec),
		Buttons:       request.Buttons,
		DefaultButton: request.DefaultButton,
		Icon:          request.Icon,
		Input:         request.Input,
		InputLimit:    request.InputLimit,
		DefaultInput:  request.DefaultInputDisplay(codec),
	}
}

// ButtonRole 返回第 `index`（1 基）个按钮的**角色名**（`ok/cancel/yes/no`）。
//
// 壳据此决定本地化文案；越界返回空串（与 DialogButtons.Label 同口径）。
func (d HostDialog) ButtonRole(index int) string { return d.Buttons.Label(index) }

// ButtonsRoles 返回全部按钮的角色名（1 基顺序）。
func (d HostDialog) ButtonsRoles() []string {
	out := make([]string, 0, d.Buttons.Count())
	for i := 1; i <= d.Buttons.Count(); i++ {
		out = append(out, d.Buttons.Label(i))
	}
	return out
}

// dialogIconName 是 DialogIcon 的稳定 JSON 名（与参考实现 `DialogIcon::as_str`
// 逐项一致：none/information/question/warning/error）。
func dialogIconName(icon DialogIcon) string {
	switch icon {
	case DialogIconInformation:
		return "information"
	case DialogIconQuestion:
		return "question"
	case DialogIconWarning:
		return "warning"
	case DialogIconError:
		return "error"
	default:
		return "none"
	}
}

// HostDialogAnswer 是宿主对一条 DIALOG 的回答。
type HostDialogAnswer struct {
	// ID 对应 HostDialog.ID。
	ID uint64
	// Button 是 1 基按钮序号（官方 MessageBox 语义，写回 LET）。
	Button int
	// InputText 是 INPUT 模式的编辑文本（Unicode；由内核统一编码回工程 codec）。
	// 非 INPUT 模式必须为 nil。
	InputText *string
}

// DialogsJSON 把呈现视图序列化成稳定的 JSON 契约（非 Go 壳使用）。
//
// 顶层固定 `{"protocol":1,"dialogs":[...]}`；数组为空时也返回合法 JSON。
// 字符串是 UTF-8 显示文本（已解码），壳不需要也不应重新解码；
// `buttons` 按 1 基顺序给角色名，壳自己映射成本地化文案。
func DialogsJSON(dialogs []HostDialog) string {
	entries := make([]JSONValue, 0, len(dialogs))
	for _, dialog := range dialogs {
		roles := make([]JSONValue, 0, dialog.Buttons.Count())
		for i := 1; i <= dialog.Buttons.Count(); i++ {
			roles = append(roles, JSONStringValue(dialog.ButtonRole(i)))
		}
		entries = append(entries, JSONObjectValue(map[string]JSONValue{
			"id":             JSONNumberValue(float64(dialog.ID)),
			"task":           JSONStringValue(dialog.Task),
			"caption":        JSONStringValue(dialog.Caption),
			"text":           JSONStringValue(dialog.Text),
			"buttons":        JSONArrayValue(roles),
			"default_button": JSONNumberValue(float64(dialog.DefaultButton)),
			"icon":           JSONStringValue(dialogIconName(dialog.Icon)),
			"input":          JSONBoolValue(dialog.Input),
			"input_limit":    JSONNumberValue(float64(dialog.InputLimit)),
			"default_input":  JSONStringValue(dialog.DefaultInput),
		}))
	}
	return JSONObjectValue(map[string]JSONValue{
		"protocol": JSONNumberValue(1),
		"dialogs":  JSONArrayValue(entries),
	}).ToCompact()
}

// HostRequest 是内核请求宿主执行的动作（设置页/退出等）。
//
// 为什么用「名字 + 单调递增序号」而不是回调：内核与宿主跨语言/跨线程，
// 序号让宿主能判断「这是不是新请求」（同一请求会被状态轮询反复读到）。
type HostRequest struct {
	Name   string
	Serial uint32
}

// HostRequest 的已知取值（集中定义，避免拼写漂移）。
var knownHostRequests = []string{
	"open_settings", // 打开环境设定
	"quit_game",     // 退出游戏(回到标题/配置)
	"restart_game",  // 重开
	"open_backlog",  // 回看
	"open_save",     // 存档菜单
	"open_load",     // 读档菜单
	"open_skip",     // 跳过设置
}

// NormalizeHostRequest 校验并规范化宿主请求名（未知名字原样返回 ——
// 宿主可能认识内核不认识的请求，内核不该吞掉）。
func NormalizeHostRequest(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return name
}

// IsKnownHostRequest 报告该请求是否在已知集合内（诊断用）。
func IsKnownHostRequest(name string) bool {
	for _, k := range knownHostRequests {
		if k == name {
			return true
		}
	}
	return false
}
