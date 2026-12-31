// 本文件是 NAME（主人公姓名入力）界面与它的弹簧输入框。
//
// 原版不是脚本自绘，而是引擎自己在装载 `sys_name_change` 这张整屏图时弹出的
// Windows 对话框（手册 NAME.JPG 就是"引擎底图 + 系统对话框"的组合）：
//
//	┌ 名前の入力 ────────────────┐
//	│ 主人公の名前を設定してください。（全角文 │
//	│ [アーロン                ] │
//	│ [ 決定 ]      [ デフォルト ] │
//	└───────────────────────────┘
//
// 说明文字里的"全角文"是字数限制，默认值来自 _system 的 [GAMESYSTEM]
// PLAYER_NAME01（本作是 アーロン）。
//
// 字段数不是固定 1 个：脚本在 sys_name_change 之后紧跟一条 op0/0x41，载荷的
// 第一个字节是"额外字段数"。教师（巨乳人妻女教師催眠）的主角全名写作
// `＄α＄β`（姓 + 名），那条记录是 `01 00`——要两个输入框，确认后同时写
// ＄α 与 ＄β。只写 ＄α 的话，台词里的人名会原样显示「＄β」。
//
// 输入法：安卓上没有硬件键盘，宿主会叠一层透明的 TextField 只负责 IME，
// 通过 core.PromptDialogExposer / PromptTextSetter 把文字同步进引擎，
// 由引擎把文字画进输入框（与 emon 的 prompt 对话框同一套协议）。
package session

import (
	"strings"

	"kizuna/enginego/core"
)

// nameEntry 是姓名输入的模态状态。
type nameEntry struct {
	active bool
	// texts 是各字段当前编辑中的文字（宿主 IME 写入 focus 指向的那个字段）。
	texts []string
	// defaults 是 _system 的 PLAYER_NAME0N，デフォルト 按钮回到它。
	defaults []string
	// focus 是当前聚焦的字段下标（0 = 第一个）。
	focus int
	// hover 是悬停的按钮下标（0=決定，1=デフォルト）。
	hover int
	// 以下几何在 beginNameEntry 时按字段数算好，绘制与命中共用一份。
	box      irect
	titleBar irect
	edits    []irect
	confirm  irect
	defBtn   irect
}

type irect struct{ X, Y, W, H int }

func rectOf(x, y, w, h int) irect      { return irect{X: x, Y: y, W: w, H: h} }
func (r irect) contains(x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

// nameEntryActive 报告姓名输入是否开着。
func (s *Session) nameEntryActive() bool { return s.nameEntry.active }

// maxNameFields 是原版姓名槽的上限（PLAYER_NAME01..10，实际用到 ＄α..＄ε）。
const maxNameFields = 5

// nameVarKey 返回第 index 个姓名字段的脚本变量名（＄α / ＄β / …）。
func nameVarKey(index int) string {
	if index < 0 || index >= maxNameFields {
		return ""
	}
	return "＄" + string(rune('α'+index))
}

// beginNameEntry 打开姓名输入（脚本装载 sys_name_change 时调用）。
//
// 默认名优先用 _system 的 PLAYER_NAME01..；脚本变量里已经有值时沿用它
// （读档后再次进入名字画面时，原版会回填上次输入的名字）。
func (s *Session) beginNameEntry() {
	if s.nameEntry.active {
		return
	}
	fields := 1
	if s.vm != nil {
		if n := s.vm.NameFields(); n > 1 {
			fields = n
		}
	}
	if fields > maxNameFields {
		fields = maxNameFields
	}
	entry := nameEntry{
		active:   true,
		defaults: s.defaultPlayerNames(fields),
		texts:    make([]string, fields),
	}
	for i := 0; i < fields; i++ {
		current := ""
		if s.vm != nil {
			current = strings.TrimSpace(s.vm.StrVar(nameVarKey(i)))
		}
		if current == "" {
			current = entry.defaults[i]
		}
		entry.texts[i] = current
	}
	entry.layout()
	s.nameEntry = entry
	s.step = core.StepAwaitName
	s.dirty = true
}

// layout 按字段数算出对话框几何。
//
// 一字段时与原版手册的 343x205 一致；每多一个字段把对话框加高 46px，
// 输入框纵向排，按钮跟着下移——不这样做第二个输入框会压在按钮上。
func (e *nameEntry) layout() {
	const x, y, w = 466, 233, 343
	fields := len(e.texts)
	if fields < 1 {
		fields = 1
	}
	height := 205 + (fields-1)*46
	e.box = rectOf(x, y, w, height)
	e.titleBar = rectOf(x, y, w, 38)
	e.edits = e.edits[:0]
	for i := 0; i < fields; i++ {
		e.edits = append(e.edits, rectOf(x+16, y+89+i*46, w-32, 40))
	}
	btnY := y + 89 + fields*46 + 14
	e.confirm = rectOf(x+10, btnY, 150, 42)
	e.defBtn = rectOf(x+174, btnY, 150, 42)
}

// defaultPlayerNames 取 _system 的 PLAYER_NAME01..0N，缺省用 アーロン。
func (s *Session) defaultPlayerNames(count int) []string {
	out := make([]string, count)
	for i := 0; i < count; i++ {
		name := ""
		if s.system != nil {
			key := "PLAYER_NAME0" + itoa(i+1)
			name = strings.TrimSpace(s.system.Get("GAMESYSTEM", key))
		}
		if name == "" && i == 0 {
			name = "アーロン"
		}
		out[i] = name
	}
	return out
}

// confirmNameEntry 把输入写进脚本变量并继续执行。
//
// 全角 5 字以内的限制是原版的（_system 的 NAME_DRAW_WIDTH 与手册说明）；
// 超出部分截断，而不是拒绝输入——拒绝会让玩家在触屏上以为"決定 没反应"。
func (s *Session) confirmNameEntry() (core.Step, error) {
	if !s.nameEntry.active {
		return s.step, nil
	}
	for i := range s.nameEntry.texts {
		name := strings.TrimSpace(s.nameEntry.texts[i])
		if name == "" {
			name = s.nameEntry.defaults[i]
		}
		name = truncateRunes(name, 5)
		// 主角名的脚本变量是 ＄α（第一个字段）、＄β（第二个）……
		// 剧本里所有主角台词的名字都是它们，少写一个就会看到字面的「＄β」。
		if key := nameVarKey(i); key != "" {
			s.vm.SetVar(key, name)
		}
	}
	s.nameEntry.active = false
	// 旧世代 0xAA 是“名字变更”命令，本身不是对白/图片；确认后继续执行
	// 下一条即可。若同样 Replay 会再次执行 0xAA，对话框被重新打开。
	if !s.nameEntryNoReplay {
		s.vm.Replay()
	}
	s.nameEntryNoReplay = false
	s.step = core.StepContinue
	// 名字确认后脚本继续往下跑（start 脚本随后会切到 00_00）。
	return s.pump(commandBudget)
}

// truncateRunes 按字符数截断（日文一个全角字就是一个 rune）。
func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// SetPromptText 由宿主 IME 调用：把当前编辑文字同步进聚焦字段。
func (s *Session) SetPromptText(text string) {
	if !s.nameEntry.active {
		return
	}
	if s.nameEntry.focus < 0 || s.nameEntry.focus >= len(s.nameEntry.texts) {
		s.nameEntry.focus = 0
	}
	s.nameEntry.texts[s.nameEntry.focus] = text
	s.dirty = true
}

// PromptDialog 是 core.PromptDialogExposer 的实现。
//
// 只暴露按钮与文案；输入框的文字由引擎自己画（宿主只留透明 IME 层）。
func (s *Session) PromptDialog() core.PromptDialog {
	if !s.nameEntry.active {
		return core.PromptDialog{}
	}
	edit := ""
	if s.nameEntry.focus >= 0 && s.nameEntry.focus < len(s.nameEntry.texts) {
		edit = s.nameEntry.texts[s.nameEntry.focus]
	}
	return core.PromptDialog{
		Active:    true,
		YesNo:     false,
		Title:     "名前の入力",
		Prompt:    "主人公の名前を設定してください。",
		Edit:      edit,
		MaxLength: 5,
		Buttons: []core.PromptButton{
			{ID: core.PromptButtonConfirm, X: int32(s.nameEntry.confirm.X), Y: int32(s.nameEntry.confirm.Y), W: int32(s.nameEntry.confirm.W), H: int32(s.nameEntry.confirm.H)},
			{ID: core.PromptButtonCancel, X: int32(s.nameEntry.defBtn.X), Y: int32(s.nameEntry.defBtn.Y), W: int32(s.nameEntry.defBtn.W), H: int32(s.nameEntry.defBtn.H)},
		},
	}
}

// pointerNameEntry 处理姓名画面的点击。返回 handled=false 表示交给外层。
func (s *Session) pointerNameEntry(op uint32, x, y int) (bool, error) {
	if !s.nameEntry.active {
		return false, nil
	}
	switch op {
	case 0:
		switch {
		case s.nameEntry.confirm.contains(x, y):
			s.nameEntry.hover = 0
		case s.nameEntry.defBtn.contains(x, y):
			s.nameEntry.hover = 1
		default:
			s.nameEntry.hover = -1
		}
		return true, nil
	case 1, 3:
		switch {
		case s.nameEntry.confirm.contains(x, y):
			_, err := s.confirmNameEntry()
			return true, err
		case s.nameEntry.defBtn.contains(x, y):
			// デフォルト：把所有字段填回默认名（原版就是"重置为默认"，
			// 不是"取消"——手册截图两个按钮的字就是 決定 / デフォルト）。
			copy(s.nameEntry.texts, s.nameEntry.defaults)
			s.nameEntry.focus = 0
			s.dirty = true
			return true, nil
		}
		// 点到输入框：切换焦点（宿主下一次拉 PromptDialog 时把 IME 文字
		// 指到这一格，正文的 Edit 也跟着换）。
		for i, rect := range s.nameEntry.edits {
			if rect.contains(x, y) {
				s.nameEntry.focus = i
				s.dirty = true
				return true, nil
			}
		}
		return true, nil
	}
	return true, nil
}

// composeNameEntry 把姓名对话框画进帧。
//
// 底图是脚本刚装载的 sys_name_change（舞台层已经贴好），这里只叠对话框：
// 标题条 + 说明文字 + 输入框 + 两个按钮。
func (s *Session) composeNameEntry() {
	if !s.nameEntry.active {
		return
	}
	entry := &s.nameEntry
	canvas := s.stage.Canvas()
	// 外框：系统对话框的浅灰底 + 深色标题条。
	canvas.Fill(entry.box.X, entry.box.Y, entry.box.W, entry.box.H, 0xE6, 0xE6, 0xE6, 0xFF)
	canvas.Fill(entry.titleBar.X, entry.titleBar.Y, entry.titleBar.W, entry.titleBar.H, 0x4A, 0x40, 0x3C, 0xFF)
	// 输入框：白底 + 细边框；聚焦的那个边框用深色强调，玩家才知道 IME 写哪一格。
	for index, rect := range entry.edits {
		canvas.Fill(rect.X, rect.Y, rect.W, rect.H, 0xFF, 0xFF, 0xFF, 0xFF)
		edge := byte(0x80)
		if index == entry.focus {
			edge = 0x20
		}
		for _, line := range [][4]int{
			{rect.X, rect.Y, rect.W, 1},
			{rect.X, rect.Y + rect.H - 1, rect.W, 1},
			{rect.X, rect.Y, 1, rect.H},
			{rect.X + rect.W - 1, rect.Y, 1, rect.H},
		} {
			canvas.Fill(line[0], line[1], line[2], line[3], edge, edge, edge, 0xFF)
		}
	}
	// 两个按钮的底与边框。
	for i, btn := range []irect{entry.confirm, entry.defBtn} {
		light := 0xF2
		if entry.hover == i {
			light = 0xD0
		}
		canvas.Fill(btn.X, btn.Y, btn.W, btn.H, byte(light), byte(light), byte(light), 0xFF)
		for _, line := range [][4]int{
			{btn.X, btn.Y, btn.W, 1},
			{btn.X, btn.Y + btn.H - 1, btn.W, 1},
			{btn.X, btn.Y, 1, btn.H},
			{btn.X + btn.W - 1, btn.Y, 1, btn.H},
		} {
			canvas.Fill(line[0], line[1], line[2], line[3], 0x60, 0x60, 0x60, 0xFF)
		}
	}
	// 文字：标题、说明、输入内容、按钮字。原版的系统对话框用黑字。
	const dark = 0xFF101010
	s.drawUIRun("名前の入力", entry.box.X+14, entry.box.Y+10, 20, 0xFFF0F0F0, entry.titleBar.W-24)
	s.drawUIRun("主人公の名前を設定してください。（全角文）", entry.box.X+14, entry.box.Y+59, 16, dark, entry.box.W-24)
	for index, rect := range entry.edits {
		s.drawUIRunLines(entry.texts[index], rect.X+10, rect.Y+10, 20, dark, rect.W-20, 1)
		// 聚焦字段画一条输入位置的下划线（触屏上看不到光标，至少要有提示）。
		if index == entry.focus {
			canvas.Fill(rect.X+10, rect.Y+rect.H-8, rect.W-20, 1, 0x20, 0x20, 0x20, 0xFF)
		}
	}
	s.drawUIRun("決定", entry.confirm.X+entry.confirm.W/2-20, entry.confirm.Y+10, 18, dark, entry.confirm.W)
	s.drawUIRun("デフォルト", entry.defBtn.X+entry.defBtn.W/2-45, entry.defBtn.Y+10, 18, dark, entry.defBtn.W)
}

// SubmitName 是 core.NamePrompter 的实现：宿主 NameDialog 路径（非引擎自绘）
// 提交名字时走这里。本作的对话框是引擎自绘，但保留这个入口让旧宿主也能用。
func (s *Session) SubmitName(name string) bool {
	if !s.nameEntry.active {
		return false
	}
	s.SetPromptText(name)
	if _, err := s.confirmNameEntry(); err != nil {
		s.lastErr = err.Error()
		return false
	}
	return true
}
