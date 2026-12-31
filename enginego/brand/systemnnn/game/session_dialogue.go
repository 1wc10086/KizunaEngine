package game

// 本文件移植消息处理：发言者判定、cutin/长消息行合并、回想列表、
// 选择肢记录与文本替换后的对白状态。

import (
	"strings"

	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// LongDialogueAdded 是 LPRINT 追加时写给回想的新增文本。
type LongDialogueAdded struct {
	ConnectFirst bool
	Text         string
}

// speaker 优先用 namecol.xtx 的名字表，再退回引号判定。
func (s *Session) speaker(text string) string {
	end := strings.IndexAny(text, "\r\n")
	if end >= 0 {
		if _, ok := s.speakerNames[text[:end]]; ok {
			return text[:end]
		}
	}
	return speaking(text)
}

// remember 追加一条回想；超过容量时丢弃最旧一行。
func (s *Session) remember(entry BacklogEntry) {
	if len(entry.Text) > 16384 {
		return
	}
	if len(s.backlog) >= BacklogCapacity {
		s.forgetJump(s.backlog[0].JumpID)
		copy(s.backlog, s.backlog[1:])
		s.backlog = s.backlog[:len(s.backlog)-1]
	}
	s.backlog = append(s.backlog, entry)
}

// initializeBacklog 复刻 CCommonBackLog::Clear 的开场白与分隔线。
func (s *Session) initializeBacklog(setup string) {
	defaultFirst := "#R#c#W start #R#c"
	if !s.oneByteText {
		defaultFirst = "\x23\x90\xd4\x23\x94\x4c\x23\x94\x92\x81\x40\x89\xdf\x8b\x8e\x81\x41" +
			"\x82\xbb\x82\xea\x82\xcd\x92\x50\x82\xc8\x82\xe9\x92\xca\x89\xdf\x93\x5f" +
			"\x82\xcc\x8f\x57\x82\xdc\x82\xe8\x81\x45\x81\x45\x81\x45\x81\x40\x23\x90\xd4\x23\x94\x4c"
	}
	if configInt(setup, "firstMessagePrintFlag", 1) != 0 {
		count := clampInt(configInt(setup, "firstMessageNumber", 0), 0, 100)
		first := ""
		if count == 0 {
			first = defaultFirst
		}
		part := defaultFirst
		for i := 1; i <= count; i++ {
			part = configText(setup, "firstMessage"+itoa(i), part)
			if len(part) > 16384-len(first) {
				s.warn("Backlog opening message exceeds text limit")
				break
			}
			first += part
		}
		s.remember(BacklogEntry{Text: first, Color: 0xffffff, ConfigurationText: true})
	}
	if configInt(setup, "firstBarPrintFlag", 1) != 0 {
		bar := strings.Repeat("\x81\x5c", 23)
		s.remember(BacklogEntry{Text: configText(setup, "barMessage", bar), Color: 0xffffff, ConfigurationText: true})
	}
}

// itoa 避免热路径 fmt.Sprintf。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	var digits [12]byte
	index := len(digits)
	for value != 0 {
		index--
		digits[index] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		index--
		digits[index] = '-'
	}
	return string(digits[index:])
}

// dialogueConnect 返回行首的续行标记长度；LPRINT 不合并。
func (s *Session) dialogueConnect(row string, command script.Word) int {
	if command == lprintCommand || len(row) < 3 {
		return 0
	}
	marker := "#\x91\xb1"
	if s.oneByteText {
		marker = "#-"
	}
	if strings.HasPrefix(row, marker) {
		return len(marker)
	}
	return 0
}

// cutinMessageRows 切行、去掉追加时的发言者名并套用 cutin 名字规则。
func (s *Session) cutinMessageRows(text string, kind int, command script.Word) []string {
	rows := messageRows(text)
	if command == appendCommand && s.appendSkipName && len(rows) > 0 {
		if _, ok := s.speakerNames[rows[0]]; ok {
			rows = rows[1:]
		}
	}
	return s.cutins.StripName(rows, kind)
}

// updateCutinDialogue 维护 cutin 布局下的行表与截断。
func (s *Session) updateCutinDialogue(line *DialogueState, text string, kind int, appending bool) {
	added := s.cutinMessageRows(text, kind, line.Command)
	var rows []string
	if appending {
		rows = messageRows(line.DisplayBytes)
	}
	oldRows := len(rows)
	first := oldRows
	connectedToOld := false
	oldTailBytes := 0
	for _, row := range added {
		if marker := s.dialogueConnect(row, line.Command); marker != 0 {
			row = row[marker:]
			if len(rows) > 0 {
				if len(rows) == oldRows && !connectedToOld {
					connectedToOld = true
					oldTailBytes = len(rows[len(rows)-1])
				}
				first = min(first, len(rows)-1)
				rows[len(rows)-1] += row
				continue
			}
		}
		rows = append(rows, row)
	}
	limit := save.PCMessageLimit
	if line.LayoutCommand == lprintCommand {
		limit = s.fullMessageMax
	}
	if len(rows) > limit {
		drop := len(rows) - limit
		for i := 0; i < min(drop, save.PCMessageLimit); i++ {
			s.cutins.DiscardFirstRow()
		}
		rows = rows[drop:]
		first -= min(first, drop)
		if drop >= oldRows {
			oldRows = 0
			connectedToOld = false
		} else {
			oldRows -= drop
		}
	}
	s.cutins.Tag(first, len(rows)-first, kind)
	line.DisplayBytes = joinMessageRows(rows)
	if !appending || oldRows == 0 {
		s.appendPrefixBytes = 0
		return
	}
	prefix := 0
	for i := 0; i+1 < oldRows; i++ {
		prefix += len(rows[i]) + 2
	}
	if connectedToOld {
		prefix += oldTailBytes
	} else {
		prefix += len(rows[oldRows-1])
	}
	s.appendPrefixBytes = prefix
}

// updateLongDialogue 维护 LPRINT 长消息的行窗口。
func (s *Session) updateLongDialogue(line *DialogueState, text string, appending bool) LongDialogueAdded {
	added := messageRows(text)
	if line.Command == appendCommand && s.appendSkipName && len(added) > 0 {
		if _, ok := s.speakerNames[added[0]]; ok {
			added = added[1:]
		}
	}
	if !appending {
		s.appendPrefixBytes = 0
		if len(added) <= s.fullMessageMax {
			line.DisplayBytes = text
			return LongDialogueAdded{Text: text}
		}
		added = added[len(added)-s.fullMessageMax:]
		line.DisplayBytes = joinMessageRows(added)
		return LongDialogueAdded{Text: text}
	}
	rows := messageRows(line.DisplayBytes)
	oldRows := len(rows)
	connectedToOld := false
	oldTailBytes := 0
	var logAdded LongDialogueAdded
	firstAdded := true
	for _, row := range added {
		if marker := s.dialogueConnect(row, line.Command); marker != 0 {
			row = row[marker:]
			if firstAdded {
				logAdded.ConnectFirst = true
			}
			logAdded.Text += row
			firstAdded = false
			if len(rows) > 0 {
				if len(rows) == oldRows && !connectedToOld {
					connectedToOld = true
					oldTailBytes = len(rows[len(rows)-1])
				}
				rows[len(rows)-1] += row
				continue
			}
		} else {
			if !firstAdded {
				logAdded.Text += "\r\n"
			}
			logAdded.Text += row
			firstAdded = false
		}
		rows = append(rows, row)
	}
	if len(rows) > s.fullMessageMax {
		drop := len(rows) - s.fullMessageMax
		rows = rows[drop:]
		if drop >= oldRows {
			oldRows = 0
			connectedToOld = false
		} else {
			oldRows -= drop
		}
	}
	line.DisplayBytes = joinMessageRows(rows)
	if oldRows == 0 {
		s.appendPrefixBytes = 0
	} else {
		prefix := 0
		for i := 0; i+1 < oldRows; i++ {
			prefix += len(rows[i]) + 2
		}
		if connectedToOld {
			prefix += oldTailBytes
		} else {
			prefix += len(rows[oldRows-1])
		}
		s.appendPrefixBytes = prefix
	}
	return logAdded
}

// selectDialogueFace 在普通 PRINT 布局下按首行名字选择立绘。
func (s *Session) selectDialogueFace() {
	if !s.faces.Enabled() {
		return
	}
	line := s.frame.Dialogue
	if line.LayoutCommand != printCommand || s.cutins.Active() {
		s.faces.Hide()
		return
	}
	text := line.DisplayBytes
	if end := strings.IndexAny(text, "\r\n"); end >= 0 {
		text = text[:end]
	}
	s.faces.Select(text)
}

// markCurrentRead 在当前对白行确认后记录已读。
func (s *Session) markCurrentRead() {
	if s.hasUIMode || s.frame.Wait != WaitDialogue {
		return
	}
	if !s.runtime.MarkRead(s.frame.Dialogue.MessageID) {
		s.warn("Read-history capacity reached; existing read records are retained")
	}
}

// rememberChoice 把 SELECT 的标题、消息与选项写进回想。
func (s *Session) rememberChoice(choice script.ScriptSelection) {
	if s.hasUIMode {
		return
	}
	s.remember(BacklogEntry{Text: " ", Color: s.choiceHeadingColor})
	s.remember(BacklogEntry{Text: s.choiceHeading, Color: s.choiceHeadingColor, ConfigurationText: true})
	for _, text := range choice.Messages {
		s.remember(BacklogEntry{Text: text, Color: 0xffffff})
	}
	for _, text := range choice.Options {
		s.remember(BacklogEntry{Text: text, Color: 0xffffff})
	}
}

// confirmChoice 在选定后给回想行着色并记录鉴赏解锁。
func (s *Session) confirmChoice(choice *script.ScriptSelection, option uint32, timeout bool) {
	if s.hasUIMode {
		return
	}
	if option > 0 && int(option) <= len(choice.Options) {
		fromEnd := len(choice.Options) - int(option) + 1
		if fromEnd <= len(s.backlog) {
			s.backlog[len(s.backlog)-fromEnd].Color = s.choiceColor
		}
	}
	if option > 0 && choice.Serial >= 0 && choice.Serial < 1024 {
		s.runtime.UnlockGallery(nnnruntime.GalleryChoice, script.Word(choice.Serial), script.Word(option-1)&31)
	}
	if timeout {
		s.remember(BacklogEntry{Text: s.choiceTimeup, Color: s.choiceTimeupColor, ConfigurationText: true})
	}
	for _, separator := range s.choiceSeparator {
		s.remember(BacklogEntry{Text: separator, Color: s.choiceDotColor, ConfigurationText: true})
	}
}

// trimBacklog 从头部裁剪回想，供回放/跳转恢复使用。
func (s *Session) trimBacklog(keep uint32) bool {
	if keep == 0 || keep > BacklogCapacity || int(keep) > len(s.backlog) {
		return false
	}
	for len(s.backlog) > int(keep) {
		s.forgetJump(s.backlog[0].JumpID)
		s.backlog = s.backlog[1:]
	}
	return true
}
