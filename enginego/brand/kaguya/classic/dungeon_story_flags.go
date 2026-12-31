package classic

import "strings"

// DC2 的 value.scr 将 RESULT 放在 141。126 是 sub.scr 的任务返回值，
// 不能用它回答城镇和 ruf_001 的已完成查询。只在脚本执行 0x6c 时登记，
// 提前退出剧情、进入探索或仅拥有相应的回想均不等于完成事件。
func (s *Session) sequelStoryFlag(op int, name string) {
	if name == "" { name = s.file }
	key := strings.TrimSuffix(strings.ToLower(name), ".scr")
	e := s.initExpedition(true)
	if op == 0x6c {
		if e.storyFlags == nil { e.storyFlags = make(map[string]bool) }
		e.storyFlags[key] = true
		return
	}
	s.vars[141] = 0
	if e.storyFlags[key] { s.vars[141] = 1 }
}
