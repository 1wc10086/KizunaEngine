package vm

import (
	"strconv"
	"strings"

	"kizuna/enginego/brand/minori/format"
)

// execScene 处理舞台、特效、滚动与滤镜指令。
func execScene[H Host](vm *Vm[H]) Step {
	k, ok := vm.currentNodeKind()
	if !ok {
		return Step{Tag: StepContinue}
	}
	switch k.Tag {
	case format.NodeKindStage:
		s := k.Stage
		if s == nil {
			return Step{Tag: StepContinue}
		}
		vm.system["stage_BGFilename"] = s.File.String()
		vm.system["stage_BGX"] = s.X.String()
		vm.system["stage_BGY"] = s.Y.String()
		vm.system["stage_FGX"] = "0"
		vm.system["stage_FGY"] = "0"
		vm.system["stage_Layer"] = s.Layer.String()
		if len(s.RawArgs) > 0 {
			tokens := make([]string, len(s.RawArgs))
			for i, a := range s.RawArgs {
				tokens[i] = a.String()
			}
			vm.system["stage_Tokens"] = strings.Join(tokens, " ")
		}
		vm.host.Stage(s)
	case format.NodeKindChar:
		if k.Char != nil {
			vm.host.CharCmd(k.Char)
		}
	case format.NodeKindTransition:
		t := k.Transition
		if t == nil {
			return Step{Tag: StepContinue}
		}
		vm.system["tr_Method"] = t.Kind.String()
		vm.system["tr_Param"] = t.Frames.String()
		vm.host.Transition(t)
	case format.NodeKindVscroll:
		if s := k.Vscroll; s != nil {
			vm.host.ScrollVH(true, argI(s.A), optI(s.B, 10))
		}
	case format.NodeKindHscroll:
		if s := k.Hscroll; s != nil {
			vm.host.ScrollVH(false, argI(s.A), optI(s.B, 10))
		}
	case format.NodeKindScroll:
		if s := k.Scroll; s != nil {
			vm.host.Scroll(argI(s.X), optI(s.Y, 0), optI(s.N, 10))
		}
	case format.NodeKindScrollXf:
		if s := k.ScrollXf; s != nil {
			vm.host.ScrollXf(s)
		}
	case format.NodeKindEndScroll:
		e := k.EndScroll
		if e == nil {
			return Step{Tag: StepContinue}
		}
		flag, _ := e.Flag.AsFlag()
		active := vm.host.EndScroll(flag)
		if flag || !active {
			return Step{Tag: StepContinue}
		}
		vm.state = RunState{Tag: RunStateWaitScroll}
		return Step{Tag: StepAwaitInput}
	case format.NodeKindShakeScreen:
		s := k.ShakeScreen
		if s == nil {
			return Step{Tag: StepContinue}
		}
		vm.host.ShakeScreen(s.Mode.String(), argI(s.A), argI(s.B))
		vm.state = RunState{Tag: RunStateWaitShake}
		return Step{Tag: StepWaitShake}
	case format.NodeKindEffect:
		if k.Effect != nil {
			vm.host.Effect(k.Effect)
		}
	case format.NodeKindEffect2:
		if k.Effect2 != nil {
			vm.host.Effect2(k.Effect2)
		}
	case format.NodeKindScreen, format.NodeKindOverlay:
		f := k.Screen
		keys := ScreenKeys
		if k.Tag == format.NodeKindOverlay {
			f = k.Overlay
			keys = OverlayKeys
		}
		if f == nil {
			return Step{Tag: StepContinue}
		}
		if f.Fg != nil {
			vm.system[keys[0]] = *f.Fg
		}
		vm.system[keys[1]] = f.Bg
		vm.system[keys[2]] = f.St
		filters := StageFiltersFromSystem(vm.system)
		vm.host.StageFilters(&filters)
	case format.NodeKindHsvFilter:
		h := k.HsvFilter
		if h == nil {
			return Step{Tag: StepContinue}
		}
		// 原程序把 H 夹到 ±180、S/V 夹到 ±100 后保存（渲染器 +0x42c..0x440）。
		for i, key := range HsvKeys {
			limit := int64(100)
			if i%3 == 0 {
				limit = 180
			}
			v := h.Values[i]
			if v < -limit {
				v = -limit
			} else if v > limit {
				v = limit
			}
			vm.system[key] = strconv.FormatInt(v, 10)
		}
		filters := StageFiltersFromSystem(vm.system)
		vm.host.StageFilters(&filters)
	case format.NodeKindFrame:
		f := k.Frame
		if f == nil {
			return Step{Tag: StepContinue}
		}
		vm.system["frameFilename"] = f.File
		vm.host.Frame(f.File)
	case format.NodeKindCutin:
		if k.Cutin != nil {
			vm.host.Cutin(k.Cutin)
		}
	case format.NodeKindRotateFg:
		if k.RotateFg != nil {
			vm.host.RotateFG(k.RotateFg)
		}
	}
	return Step{Tag: StepContinue}
}

// argI 把必选参数转成整数，失败为 0。
func argI(a format.Arg) int64 { return optI(&a, 0) }

// optI 把可选参数转成整数，失败用默认值。
func optI(a *format.Arg, def int64) int64 {
	if a == nil {
		return def
	}
	v, err := strconv.ParseInt(a.String(), 10, 64)
	if err != nil {
		return def
	}
	return v
}
