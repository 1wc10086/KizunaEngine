// SPDX-License-Identifier: GPL-3.0-or-later

package emote

import (
	"fmt"
	"math"
	"sort"
)

const maxTimelineKeys = 131072

type timeline struct {
	tracks           []track
	last, begin, end float64
	difference       bool
}

type track struct {
	name string
	keys []timelineKey
}

type timelineKey struct {
	at, value, easing float64
	hold              bool
}

type timelineRun struct {
	name       string
	time       float64
	active     bool
	difference bool
}

type variableTween struct {
	from, to, elapsed, duration float64
	// easing 为参考 sub_1026AD10 的原始 API easing；0 表示线性。
	easing float64
}

// value 返回 tween 的当前值（eased）。duration<=0 时立即落到 to。
func (t *variableTween) value() float64 {
	tk := 1.0
	if t.duration > 0 {
		tk = bounded(t.elapsed/t.duration, 0, 1)
	}
	return lerp(t.from, t.to, nativeControlEasing(tk, t.easing))
}

// nativeControlEasing 复刻 sub_1026AD10 + pow(progress, exponent)。
func nativeControlEasing(progress, easing float64) float64 {
	return math.Pow(bounded(progress, 0, 1), nativeEasingExponent(easing))
}

func parseTimelines(meta psbObject, defaults map[string]float64) (map[string]*timeline, error) {
	out := make(map[string]*timeline)
	for _, item := range values(meta["variableList"]) {
		def := object(item)
		if name := text(def["label"]); name != "" {
			fallback := defaults[name]
			defaults[name] = firstNumber(def, fallback, "default", "value", "defaultValue")
		}
	}
	total := 0
	for _, item := range values(meta["timelineControl"]) {
		def := object(item)
		label := text(def["label"])
		if label == "" || values(def["variableList"]) == nil {
			continue
		}
		t := &timeline{
			last: number(def["lastTime"], -1), begin: number(def["loopBegin"], -1),
			end: number(def["loopEnd"], -1), difference: number(def["diff"], 0) != 0,
		}
		parsedLast := 0.0
		for _, v := range values(def["variableList"]) {
			d := object(v)
			tr := track{name: text(d["label"])}
			if tr.name == "" {
				continue
			}
			if _, ok := defaults[tr.name]; !ok {
				defaults[tr.name] = 0
			}
			frames := values(d["frameList"])
			total += len(frames)
			if total > maxTimelineKeys {
				return nil, fmt.Errorf("emote: too many timeline keys")
			}
			for _, f := range frames {
				f := object(f)
				c := object(f["content"])
				at := max(0, number(f["time"], 0))
				tr.keys = append(tr.keys, timelineKey{
					at: at, hold: tag(f["type"], 0) == 0,
					value: number(c["value"], 0), easing: number(c["easing"], 0),
				})
				parsedLast = max(parsedLast, at)
			}
			sort.SliceStable(tr.keys, func(i, j int) bool { return tr.keys[i].at < tr.keys[j].at })
			if len(tr.keys) > 0 {
				t.tracks = append(t.tracks, tr)
			}
		}
		if t.last < 0 {
			t.last = parsedLast
		}
		out[label] = t
	}
	return out, nil
}

// A timeline hold key never manufactures a value; it retains the previously
// authored sample. One-shots leave their last sampled variables when stopped.
func (t track) sample(at float64) (float64, bool) {
	i := sort.Search(len(t.keys), func(i int) bool { return t.keys[i].at > at }) - 1
	if i < 0 || t.keys[i].hold {
		return 0, false
	}
	k := t.keys[i]
	if i+1 == len(t.keys) || t.keys[i+1].hold {
		return k.value, true
	}
	n := t.keys[i+1]
	f := (at - k.at) / (n.at - k.at)
	// The SDK scalar conversion is not the pose easing-table spline.
	x := bounded(k.easing, -16, 16)
	if x > 0 {
		f = math.Pow(f, 1+x)
	} else if x < 0 {
		f = math.Pow(f, 1/(1-x))
	}
	return lerp(k.value, n.value, f), true
}

func (p *Player) sampleTimeline(r *timelineRun) {
	t := p.timelines[r.name]
	for _, track := range t.tracks {
		if n, ok := track.sample(r.time); ok {
			if t.difference || r.difference {
				n += p.effective[track.name]
			}
			// 眼睛控制器的 label 由 EPEyeControl 图遍历接管（与
			// set_control_variable 同名分支一致）；采样值已是插值结果，
			// 用零时长（立即）写入图目标，眨眼叠加在 refreshVariables。
			if idx, ok := p.eyeLabels[track.name]; ok {
				setGraphControlTarget(&p.eyeStates[idx].graph, n, 0, 0, false)
				continue
			}
			p.effective[track.name] = n
		}
	}
}

func (p *Player) advanceTimeline(r *timelineRun, dt float64) {
	if !r.active {
		return
	}
	t := p.timelines[r.name]
	r.time += dt
	if t.begin >= 0 && t.end > t.begin && r.time >= t.end {
		r.time = t.begin + math.Mod(r.time-t.begin, t.end-t.begin)
	} else if r.time >= t.last {
		r.time = t.last
		r.active = false
		// Persist absolute final values on a one-shot; difference tracks are
		// offsets over the current pose, not permanent writes each loop.
		if !t.difference && !r.difference {
			for _, tr := range t.tracks {
				if n, ok := tr.sample(r.time); ok {
					p.vars[tr.name] = n
				}
			}
		}
	}
}

// sampleYUrisTimelines 是 YU-RIS 的无状态采样路径，保持既有行为。
func (p *Player) sampleYUrisTimelines() {
	if p.primary.active {
		p.sampleTimeline(&p.primary)
	}
	for i := range p.parallel {
		if run := &p.parallel[i]; run.active {
			p.sampleTimeline(run)
		}
	}
}

func (p *Player) refreshVariables() {
	for name, v := range p.vars {
		p.effective[name] = v
	}
	if p.siglus {
		// 参考顺序：timeline/difference → Mirror/Clamp → 物理解算输出覆盖。
		p.restorePrePhysics()
		p.applySiglusDiff()
	} else {
		p.sampleYUrisTimelines()
	}
	// 参考顺序：motion/timeline 求值 → 运行时控制器（眼/眉/嘴…）→ Clamp。
	// 眨眼状态每帧只推进一次（Render 与 Variable 都会调用本函数）。
	if len(p.eyeControls) > 0 && p.eyeAdvanced != p.frameSeq {
		p.eyeAdvanced = p.frameSeq
		for i := range p.eyeControls {
			evaluateEyeControl(&p.eyeControls[i], &p.eyeStates[i], p.frameDelta)
		}
	}
	for i := range p.eyeControls {
		p.effective[p.eyeControls[i].label] = p.eyeStates[i].output
	}
	for i := range p.eyebrowControls {
		p.effective[p.eyebrowControls[i].label] = p.eyebrowStates[i].graph.current
	}
	for i := range p.mouthControls {
		p.effective[p.mouthControls[i].label] = float64(p.mouthStates[i].beginFrame)
		p.effective[p.mouthControls[i].talkLabel] = p.mouthStates[i].current
	}
	// selector/transition/loop 输出在 Difference 之后覆盖同名变量；随后
	// Mirror → Clamp（物理 solver 输出最后由 overlayPhysicsOutputs 覆盖，
	// 不参与 Mirror/Clamp，与参考 evaluated 顺序一致）。
	p.applySiglusControllerOutputs()
	p.applyMirrorPass()
	for _, c := range p.clamps {
		if v, ok := p.effective[c.name]; ok {
			p.effective[c.name] = bounded(v, c.lo, c.hi)
		}
	}
	if p.siglus {
		p.overlayPhysicsOutputs()
	}
}

// restorePrePhysics 把本帧物理解算前的引用值放回 effective，避免 Mirror/Clamp
// 二次作用于 solver 输出（参考 evaluated_variable_states）。
func (p *Player) restorePrePhysics() {
	for name, v := range p.prePhysicsOutputs {
		p.effective[name] = v
	}
}

func (p *Player) overlayPhysicsOutputs() {
	for name, v := range p.physicsOutputs {
		p.effective[name] = v
	}
}

// applySiglusVariablesOnly 更新 effective 但不推进控制器：物理 anchor 采样前
// 需要当前姿态对应的变量值，而控制器已在 advanceSiglus 中推进过。
func (p *Player) applySiglusVariablesOnly() {
	for name, v := range p.vars {
		p.effective[name] = v
	}
	p.restorePrePhysics()
	p.applySiglusDiff()
	for i := range p.eyeControls {
		p.effective[p.eyeControls[i].label] = p.eyeStates[i].output
	}
	for i := range p.eyebrowControls {
		p.effective[p.eyebrowControls[i].label] = p.eyebrowStates[i].graph.current
	}
	for i := range p.mouthControls {
		p.effective[p.mouthControls[i].label] = float64(p.mouthStates[i].beginFrame)
		p.effective[p.mouthControls[i].talkLabel] = p.mouthStates[i].current
	}
	p.applySiglusControllerOutputs()
	p.applyMirrorPass()
	for _, c := range p.clamps {
		if v, ok := p.effective[c.name]; ok {
			p.effective[c.name] = bounded(v, c.lo, c.hi)
		}
	}
	p.overlayPhysicsOutputs()
}

type variableClamp struct {
	name   string
	lo, hi float64
}

func parseClamps(meta psbObject) []variableClamp {
	var out []variableClamp
	for _, raw := range values(meta["clampControl"]) {
		d := object(raw)
		if number(d["enabled"], 1) == 0 {
			continue
		}
		for _, k := range []string{"var_lr", "var_ud"} {
			if name := text(d[k]); name != "" {
				lo, hi := number(d["min"], 0), number(d["max"], 0)
				if lo < hi {
					out = append(out, variableClamp{name, lo, hi})
				}
			}
		}
	}
	return out
}
