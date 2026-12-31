package session

import (
	"strings"

	"kizuna/enginego/brand/systemnnn/game"
	"kizuna/enginego/core"
	"kizuna/enginego/core/textcodec"
)

// decodeGameText 把游戏原始字节转成显示文本。
//
// 优先使用 SystemNNN 自己的解码器：它处理 CP932 + sjis_ext 隧道映射与
// UIF 字符替换，汉化作品正是靠这套表把中文塞进 CP932 字节流。
// 没有隧道表时退回"严格 UTF-8，否则 CP932"的通用判定。
func (s *Session) decodeGameText(raw string) string {
	if raw == "" {
		return ""
	}
	bytes := []byte(raw)
	if s.textDecoder != nil {
		if decoded, err := s.textDecoder.Decode(bytes); err == nil {
			return decoded
		}
	}
	if textcodec.IsStrictUtf8(bytes) {
		return string(bytes)
	}
	return textcodec.DecodeCP932(bytes)
}

// splitSpeaker 把 "角色名\r\n正文" 拆成说话人与正文。
//
// 原版由 speaking() 判定首行是否真的是名字（引号/括号开头），
// 这里复用它，避免把普通的首行对白误当成名字。
func (s *Session) splitSpeaker(raw string) (speaker, body string) {
	if name := game.Speaking(raw); name != "" {
		rest := raw[len(name):]
		rest = strings.TrimLeft(rest, "\r\n")
		return s.decodeGameText(name), s.decodeGameText(rest)
	}
	return "", s.decodeGameText(raw)
}

// modalText 把原生菜单的说明文字拼成一段。
//
// 词条、道具、状态的详情都在 ScriptModal.Text 里；Flutter 的通用消息框
// 显示它，用户才看得到说明（行标签由 SelectOverlay 画）。
func modalText(modal game.ScriptModal) string {
	if len(modal.Text) == 0 {
		return ""
	}
	if len(modal.Text) == 1 {
		return modal.Text[0]
	}
	var b strings.Builder
	for i, line := range modal.Text {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return b.String()
}

// textState 投影当前对白行。Awaiting 由 step 决定：只有停在输入等待时
// 宿主才应把这句话当作"可点击推进"。
//
// 正文先经过 textlayout 的标记解析：SystemNNN 的消息里混着 # 开头的
// 颜色/ruby/换行命令，原样交给 Flutter 会显示成乱码。解析器与引擎使用
// 同一种 codeByte 语法，保证单字节/双字节作品都拆得对。
func (s *Session) textState(dialogue game.DialogueState, step core.Step) core.TextState {
	message := s.prepareMessage(dialogue)
	body := message.body.Text
	if s.haveReveal && dialogue.Sequence == s.revealSequence && !s.engine.TextComplete() {
		body = truncateRunes(body, message.body.OffsetForGlyphs(int(s.engine.VisibleText())))
	}
	if s.messageHidden {
		body = ""
	}
	var awaiting uint32
	if step == core.StepAwaitInput || step == core.StepAwaitChoice {
		awaiting = 1
	}
	return core.TextState{Speaker: message.speaker, Text: body, Awaiting: awaiting}
}

// truncateRunes 截取前 count 个 rune；count 超过长度时原样返回。
// 按 rune 而不是字节，避免把多字节字符切成半个。
func truncateRunes(text string, count int) string {
	if count <= 0 {
		return ""
	}
	index := 0
	for at := range text {
		if index == count {
			return text[:at]
		}
		index++
	}
	return text
}
