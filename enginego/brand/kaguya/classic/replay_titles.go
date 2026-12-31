package classic

import "strings"

// replayTitle 返回回想列表的显示名。WFL1 原版在格子里贴缩略图（s_...）而不印文字标题，
// 这里保留去掉后缀的名称供无障碍/文本回退；LINK3 脚本文件名本身就是日文事件标题。
func replayTitle(c *catalog, i int, file string) string {
	name := strings.TrimSuffix(file, ".scr")
	if c != nil && len(c.replayThumb) > i && c.replayThumb[i] != "" {
		return name
	}
	return name
}
