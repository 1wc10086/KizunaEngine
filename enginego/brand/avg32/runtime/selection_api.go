// 选择肢对宿主暴露的只读接口。
//
// meswin.go 的 Selection 字段故意不导出;会话层只需要"看选项"和"选第几个",
// 所以在这一个文件里集中做桥接,而不是把内部状态摊到协议层。

package runtime

// ChoiceItem 是宿主可见的一个选择肢。
type ChoiceItem struct {
	Text   []byte
	Enable int32
	ID     int32
}

// SelectionItems 返回当前选择肢列表(顺序即屏幕行序)。
func (s *System) SelectionItems() []ChoiceItem {
	s.Sel.ensure()
	out := make([]ChoiceItem, 0, len(s.Sel.items))
	for _, item := range s.Sel.items {
		out = append(out, ChoiceItem{Text: item.text, Enable: item.enable, ID: item.id})
	}
	return out
}

// ChooseByIndex 选择第 index 个可见选项(0 起)。
//
// 不用直接写结果的旁路,而是把指针放到该行并注入一次左键:选择肢的悬停、
// 音效、闪烁和"隐藏项占用编号"的语义都留在原版状态机里,与玩家真点一次
// 完全相同。selectRowRect 是同一套几何,两列布局也能命中。
func (s *System) ChooseByIndex(index int32) {
	if index < 0 || int(index) >= len(s.Sel.items) {
		return
	}
	rect := s.selectRowRect(index)
	s.MouseMove((rect.X1+rect.X2)/2, (rect.Y1+rect.Y2)/2)
	s.Mouse.click = 0
	s.Mouse.clickTime = s.Now()
}
