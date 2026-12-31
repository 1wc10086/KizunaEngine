package vm

import (
	"log"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// execSystem 处理变量赋值、pragma、面板、等待与未识别指令。
func execSystem[H Host](vm *Vm[H]) Step {
	k, ok := vm.currentNodeKind()
	if !ok {
		return Step{Tag: StepContinue}
	}
	switch k.Tag {
	case format.NodeKindSetGlobal:
		a := k.SetGlobal
		if a == nil {
			return Step{Tag: StepContinue}
		}
		vm.setVar(true, a.Var, a.Value)
	case format.NodeKindSet:
		a := k.Set
		if a == nil {
			return Step{Tag: StepContinue}
		}
		vm.setVar(false, a.Var, a.Value)
	case format.NodeKindPanel:
		p := k.Panel
		if p == nil {
			return Step{Tag: StepContinue}
		}
		changed := vm.host.Panel(p)
		if len(p.Args) > 0 {
			vm.system["panel_Mode"] = p.Args[0].String()
		} else {
			vm.system["panel_Mode"] = "0"
		}
		if changed {
			speed := int64(-1)
			if len(p.Args) > 1 {
				speed = p.Args[1].ScriptInt(-1)
			}
			if speed <= 0 {
				speed = 16
			}
			sp := uint32(speed)
			var frames uint32
			// 原程序是 256/speed；speed 截断成 u32 后为 0 的极端输入在这里按 0 帧处理，不 panic。
			if sp != 0 {
				frames = 256 / sp
			}
			if frames > 0 {
				vm.state = RunState{Tag: RunStateWaitFrames, Frames: frames}
				return Step{Tag: StepWait, Frames: frames}
			}
		}
	case format.NodeKindWait:
		w := k.Wait
		if w == nil {
			return Step{Tag: StepContinue}
		}
		v, ok := w.Frames.AsI64()
		if !ok || v < 0 {
			v = 0
		}
		frames := uint32(v)
		vm.state = RunState{Tag: RunStateWaitFrames, Frames: frames}
		return Step{Tag: StepWait, Frames: frames}
	case format.NodeKindPragma:
		p := k.Pragma
		if p == nil {
			return Step{Tag: StepContinue}
		}
		name := p.Name
		vm.pragmas[name] = struct{}{}
		if base, ok := strings.CutPrefix(name, "enable_"); ok {
			delete(vm.pragmas, "disable_"+base)
		}
		// monologue 让后面的独白被跳过，直接落到 monologue_end。
		if name == "monologue" {
			for i := int(vm.pc); i < len(vm.ir.Nodes); i++ {
				n := &vm.ir.Nodes[i]
				if n.Kind.Tag == format.NodeKindPragma && n.Kind.Pragma != nil && n.Kind.Pragma.Name == "monologue_end" {
					vm.pc = n.Line
					return Step{Tag: StepJumped}
				}
			}
		}
		vm.host.Pragma(name)
		switch name {
		case "clear_global_var":
			clearMap(vm.globals)
		case "clear_local_var":
			clearMap(vm.locals)
		}
	case format.NodeKindRaw:
		r := k.Raw
		if r == nil {
			return Step{Tag: StepContinue}
		}
		log.Printf("minori vm: Minori unsupported instruction %s at %s:%d", r.Tag, vm.scriptName, vm.pc)
		vm.host.Unknown(r)
	}
	return Step{Tag: StepContinue}
}
