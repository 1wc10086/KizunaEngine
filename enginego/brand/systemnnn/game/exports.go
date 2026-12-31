package game

// 本文件只放给宿主适配层使用的小型公开包装，不持有状态。
// 内核内部仍用未导出的实现，避免为了外部调用把内部函数全部公开。

// Speaking 判断消息首行是否是角色名行，并返回名字（见 pc_helpers.go）。
// session 层拆说话人/正文时需要与引擎完全相同的判定。
func Speaking(raw string) string { return speaking(raw) }

// OneByteText 报告本作是否使用单字节 # 命令语法（codeByte==1）。
// 宿主解析对白标记时必须与引擎用同一种语法，否则双字节命令会被拆错。
func (s *Session) OneByteText() bool { return s.oneByteText }

// MessageFontSize 是 init/printmessage.xtx 配置的正文字号。
func (s *Session) MessageFontSize() int { return s.messageFontSize }
