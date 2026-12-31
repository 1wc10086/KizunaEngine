package vm

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// execText 处理 .message：通知宿主显示、记录 backlog，并进入等待。
//
// 正文里的 \a 表示自动播放（等宿主报告消息放完），\v 表示还要等语音结束；
// \p 是排版分页，由 text 包/宿主处理，不是本 VM 的等待状态。
func execText[H Host](vm *Vm[H]) Step {
	k, ok := vm.currentNodeKind()
	if !ok || k.Tag != format.NodeKindMessage || k.Message == nil {
		return Step{Tag: StepContinue}
	}
	m := k.Message
	vm.host.Message(m, vm.host.MessageIsRead(m.No))
	no := m.No
	vm.lastMessageNo = &no
	voice := ""
	if m.Voice != nil {
		voice = m.Voice.Name
		if len(m.Voice.Coords) > 0 {
			coords := make([]string, len(m.Voice.Coords))
			for i, c := range m.Voice.Coords {
				coords[i] = strconv.FormatInt(int64(c), 10)
			}
			voice += "[" + strings.Join(coords, ",") + "]"
		}
	}
	speaker := ""
	if m.Speaker != nil {
		speaker = m.Speaker.Token()
	}
	vm.backlog = append(vm.backlog, BacklogEntry{
		Script:  vm.scriptName,
		Line:    vm.pc,
		No:      m.No,
		Voice:   voice,
		Speaker: speaker,
		Body:    m.BodyText(),
		View:    captureMessageView(vm.system),
	})
	auto, waitVoice := false, false
	for _, t := range m.Body {
		if t.Tag != format.BodyCtrl {
			continue
		}
		switch t.Text {
		case "\\a":
			auto = true
		case "\\v":
			waitVoice = true
		}
	}
	if auto {
		vm.state = RunState{Tag: RunStateAwaitAutoMessage, WaitVoice: waitVoice}
	} else {
		vm.state = RunState{Tag: RunStateAwaitInput}
	}
	return Step{Tag: StepAwaitInput}
}
