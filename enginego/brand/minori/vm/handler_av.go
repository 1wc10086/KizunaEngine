package vm

import (
	"fmt"
	"strconv"

	"kizuna/enginego/brand/minori/format"
)

// execAV 处理 BGM/SE/语音与影片指令。
func execAV[H Host](vm *Vm[H]) Step {
	k, ok := vm.currentNodeKind()
	if !ok {
		return Step{Tag: StepContinue}
	}
	switch k.Tag {
	case format.NodeKindPlayBgm:
		p := k.PlayBgm
		if p == nil {
			return Step{Tag: StepContinue}
		}
		filenameKey := p.StatePrefix() + "_Filename"
		volumeKey := p.StatePrefix() + "_Volume"
		if p.File.Tag == format.ArgStar {
			delete(vm.system, filenameKey)
		} else {
			vm.system[filenameKey] = p.File.String()
		}
		vm.system[volumeKey] = strconv.FormatInt(p.Volume(), 10)
		vm.host.PlayBgm(p)
	case format.NodeKindPlaySe:
		p := k.PlaySe
		if p == nil {
			return Step{Tag: StepContinue}
		}
		key := fmt.Sprintf("se%d_Filename", p.ChannelIndex()+1)
		if p.File.Tag == format.ArgStar || !p.Looping() {
			delete(vm.system, key)
		} else if p.Looping() {
			name := p.File.String()
			if p.Volume != nil {
				name += "[" + strconv.FormatInt(*p.Volume, 10) + "]"
			}
			vm.system[key] = name
		}
		vm.host.PlaySe(p)
	case format.NodeKindPlayVoice:
		p := k.PlayVoice
		if p == nil {
			return Step{Tag: StepContinue}
		}
		vm.host.PlayVoice(p.Name.String(), p.Rest)
	case format.NodeKindMovie:
		m := k.Movie
		if m == nil {
			return Step{Tag: StepContinue}
		}
		// 原程序开播时把 movieInterrupted 清零，玩家跳过时置 1，脚本可据此分支。
		vm.locals[movieInterrupted] = "0"
		vm.host.Movie(m)
		vm.state = RunState{Tag: RunStateAwaitInput}
		return Step{Tag: StepAwaitInput}
	}
	return Step{Tag: StepContinue}
}
