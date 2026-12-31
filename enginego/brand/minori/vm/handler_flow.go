package vm

import (
	"log"

	"kizuna/enginego/brand/minori/format"
)

// execFlow 处理跳转、条件、选择、链式脚本与结束。
func execFlow[H Host](vm *Vm[H]) Step {
	k, ok := vm.currentNodeKind()
	if !ok {
		return Step{Tag: StepContinue}
	}
	switch k.Tag {
	case format.NodeKindGoto:
		if k.Goto == nil {
			return Step{Tag: StepContinue}
		}
		if vm.jumpToLabel(k.Goto.Target) {
			return Step{Tag: StepJumped}
		}
		return Step{Tag: StepContinue}
	case format.NodeKindIf:
		if k.If == nil {
			return Step{Tag: StepContinue}
		}
		hit := vm.evalIf(k.If)
		target := k.If.Target
		if hit && vm.jumpToLabel(target) {
			return Step{Tag: StepJumped}
		}
		return Step{Tag: StepContinue}
	case format.NodeKindChain:
		if k.Chain == nil {
			return Step{Tag: StepContinue}
		}
		next := k.Chain.Script
		ir := vm.host.LoadScript(next)
		if ir == nil {
			log.Printf("minori vm: chain 目标缺失: %s（%s:%d）", next, vm.scriptName, vm.pc)
			vm.state = RunState{Tag: RunStateEnded}
			return Step{Tag: StepEnded}
		}
		clearMap(vm.locals)
		vm.lastMessageNo = nil
		vm.ir = *ir
		vm.labels = labelMap(&vm.ir)
		vm.pc = 1
		vm.scriptName = next
		vm.state = RunState{Tag: RunStateRunning}
		return Step{Tag: StepChain, Next: next}
	case format.NodeKindSelect:
		if k.Select == nil {
			return Step{Tag: StepContinue}
		}
		sel := *k.Select
		vm.host.Select(&sel)
		choices := append([]format.SelectChoice(nil), sel.Choices...)
		vm.state = RunState{Tag: RunStateAwaitSelect, Choices: choices}
		return Step{Tag: StepAwaitSelect}
	case format.NodeKindEnd:
		vm.host.End()
		vm.state = RunState{Tag: RunStateEnded}
		return Step{Tag: StepEnded}
	}
	return Step{Tag: StepContinue}
}
