// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"
	"time"

	"kizuna/enginego/brand/siglus/vm"
)

// MWND 窗口开/关动画（Rust runtime/ui.rs MwndAnimRuntime / current_window_anim
// 的舞台侧移植）。
//
// 为什么窗口动画状态放在舞台而不是会话：窗口图、内嵌按钮/脸、filter 与
// 子对象都经舞台统一收集成 sprite；只有把平移/缩放/旋转/透明度在收集时
// 合成进父级仿射，窗口关闭动画才不会被下一帧的 open=false 立即抹掉。文本
// 覆盖层通过快照里的动画字段获得同一组变换（见 snapshot.go），保证字随框动。
//
// 动画类型表（9..48）逐值来自 Rust：ud/lr 缩放方向、中心锚点与旋转圈数。
// 不做"归一化"或"合理近似"：这些编号是原厂脚本按作品配表写死的。

// MwndEvent 是窗口生命周期事件（会话侧用于维护 messageVisible、阻塞等待
// 与消息背景显隐）。
type MwndEvent struct {
	Op          int32 // 触发命令的 ELM_MWND_* 码
	List        bool  // true = 列表级命令（MWNDLIST_*，数值与单窗命令重叠）
	Stage       int32
	Index       int32 // -1 表示列表级操作（MWND.CLOSE 全体）
	AnimeType   int32
	AnimeTimeMS int32
	Wait        bool // 脚本应阻塞到动画结束（且 AnimeTimeMS>0）
	// CloseDone 表示这次关闭已收尾（动画结束/END_CLOSE/无时长的 CLOSE）：
	// Rust begin_mwnd_close(clear_on_close=true) 在收尾时 clear_message() +
	// clear_name()，会话据此清掉该窗正文状态。
	CloseDone bool
}

// WindowAnim 是窗口当前帧的动画变换（供快照/文本层使用）。
type WindowAnim struct {
	Active bool
	DX, DY int32
	ScaleX float32
	ScaleY float32
	RotDeg float32
	Alpha  uint8
	PivotX float32
	PivotY float32
}

// animSpec 是 9..48 动画类型表的一行。
type animSpec struct {
	udMod, udCenter int32
	lrMod, lrCenter int32
	rotCnt          int32
}

// mwndAnimSpecs 与 Rust current_window_anim 的 match ty 分支逐值一致。
var mwndAnimSpecs = map[int32]animSpec{
	9: {1, 0, 1, 0, 0}, 10: {2, 0, 1, 0, 0}, 11: {0, 0, 1, 0, 0},
	12: {1, 0, 2, 0, 0}, 13: {2, 0, 2, 0, 0}, 14: {0, 0, 2, 0, 0},
	15: {1, 0, 0, 0, 0}, 16: {2, 0, 0, 0, 0}, 17: {0, 0, 2, 1, 0},
	18: {0, 0, 2, 2, 0}, 19: {2, 1, 0, 0, 0}, 20: {2, 2, 0, 0, 0},
	21: {2, 1, 2, 1, 0}, 22: {2, 1, 2, 2, 0}, 23: {2, 2, 2, 1, 0},
	24: {2, 2, 2, 2, 0}, 25: {0, 0, 2, 3, 0}, 26: {0, 0, 2, 4, 0},
	27: {2, 3, 0, 0, 0}, 28: {2, 4, 0, 0, 0}, 29: {2, 0, 2, 0, -4},
	30: {2, 0, 2, 0, 4}, 31: {2, 0, 2, 0, -8}, 32: {2, 0, 2, 0, 8},
	33: {1, 0, 1, 0, -4}, 34: {1, 0, 1, 0, 4}, 35: {1, 0, 1, 0, -8},
	36: {1, 0, 1, 0, 8}, 37: {2, 0, 0, 0, -4}, 38: {2, 0, 0, 0, 4},
	39: {0, 0, 2, 0, -4}, 40: {0, 0, 2, 0, 4}, 41: {2, 0, 0, 0, -2},
	42: {2, 0, 0, 0, 2}, 43: {0, 0, 2, 0, -2}, 44: {0, 0, 2, 0, 2},
	45: {2, 0, 0, 0, -1}, 46: {2, 0, 0, 0, 1}, 47: {0, 0, 2, 0, -1},
	48: {0, 0, 2, 0, 1},
}

// mwndAnimProgress 返回 0..1 的动画进度。未在动画中时，进度由逻辑 open 决定
// （打开=1、关闭=0），与 Rust anim.visible/progress 的终态一致。
func (m *mwnd) animProgress(now time.Time) float32 {
	if m == nil {
		return 0
	}
	if !m.animActive {
		if m.open {
			return 1
		}
		return 0
	}
	dur := m.animDurMS
	if dur <= 0 {
		return m.animTo
	}
	t := float32(now.Sub(m.animStart).Seconds()) / (float32(dur) / 1000)
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return m.animFrom + (m.animTo-m.animFrom)*t
}

// beginMwndAnim 开始一次开/关动画。duration<=0 时立即到终态（不活跃）。
func (r *Runtime) beginMwndAnim(m *mwnd, opening bool, animType, durationMS int32) {
	if m == nil {
		return
	}
	now := time.Now()
	from := m.animProgress(now)
	to := float32(0)
	if opening {
		to = 1
	}
	if durationMS <= 0 {
		m.animActive = false
		m.animStart = time.Time{}
		m.animType = animType
		m.animDurMS = 0
		m.animFrom, m.animTo = to, to
	} else {
		m.animActive = true
		m.animStart = now
		m.animType = animType
		m.animDurMS = durationMS
		m.animFrom, m.animTo = from, to
	}
}

// emitMwndEvent 把窗口生命周期事件交给会话（未注册时静默）。
func (r *Runtime) emitMwndEvent(ev MwndEvent) {
	if r != nil && r.mwndHook != nil {
		r.mwndHook(ev)
	}
}

// endMwndAnim 立刻终止当前动画（MWND.END_CLOSE 只停动画，不改 open）。
// Rust finish_mwnd_animation 在 !target_visible 且 clear_text_on_close_end
// 时收尾清正文，故这里对已关窗补发 CloseDone。
func (r *Runtime) endMwndAnim(m *mwnd, stageIdx, idx int) {
	if m == nil {
		return
	}
	m.animActive = false
	m.animFrom = m.animTo
	m.animStart = time.Time{}
	if !m.open {
		r.emitMwndEvent(MwndEvent{
			Op: vm.ELM_MWND_CLOSE, Stage: int32(stageIdx), Index: int32(idx),
			AnimeType: m.animType, CloseDone: true,
		})
	}
}

// tickMwndAnims 推进全部窗口动画；由 host 每帧的 TickWipe 入口调用
// （TickWipe 是唯一同时具备 now 且每帧必调用的舞台 tick）。
func (r *Runtime) tickMwndAnims(now time.Time) {
	changed := false
	var closeDone []MwndEvent
	for st := 0; st < stageCount; st++ {
		for index, m := range r.mwnds[st].items {
			if m == nil || !m.animActive {
				continue
			}
			changed = true
			dur := m.animDurMS
			if dur <= 0 {
				m.animActive = false
				m.animFrom = m.animTo
				if !m.open && m.animTo <= 0 {
					closeDone = append(closeDone, MwndEvent{
						Op: vm.ELM_MWND_CLOSE, Stage: int32(st), Index: int32(index),
						AnimeType: m.animType, CloseDone: true,
					})
				}
				continue
			}
			t := float32(now.Sub(m.animStart).Seconds()) / (float32(dur) / 1000)
			if t >= 1 {
				m.animActive = false
				m.animFrom = m.animTo
				m.animStart = time.Time{}
				if !m.open && m.animTo <= 0 {
					closeDone = append(closeDone, MwndEvent{
						Op: vm.ELM_MWND_CLOSE, Stage: int32(st), Index: int32(index),
						AnimeType: m.animType, CloseDone: true,
					})
				}
			}
		}
	}
	if changed {
		r.revision++
	}
	for _, ev := range closeDone {
		r.emitMwndEvent(ev)
	}
}

// mwndRenderVisible 是渲染可见性：关闭动画期间保持可见直到进度归零；
// 逻辑可见性仍以 open 为准（CHECK_OPEN/存档不读这个）。
func (r *Runtime) mwndRenderVisible(m *mwnd) bool {
	if m == nil || r.mwndHidden {
		return false
	}
	if m.open {
		return true
	}
	return m.animActive && m.animProgress(time.Now()) > 0
}

// currentWindowAnim 复刻 Rust current_window_anim。
// rectX/Y/W/H 是窗口矩形（引擎坐标），sw/sh 是画布尺寸。
func (r *Runtime) currentWindowAnim(m *mwnd, rectX, rectY, rectW, rectH, sw, sh int32, now time.Time) WindowAnim {
	if m == nil || !m.animActive {
		a := uint8(255)
		if m != nil && !m.open {
			a = 0
		}
		return WindowAnim{ScaleX: 1, ScaleY: 1, Alpha: a}
	}
	p := m.animProgress(now)
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	ty := resolveMwndAnimType(m.animType, rectX, rectY, rectW, rectH, sw, sh)
	var dx, dy float32
	scaleX, scaleY := float32(1), float32(1)
	var rotateDeg float32
	alpha := float32(255)
	if p <= 0 {
		alpha = 0
	}
	pivotX := float32(rectX) + float32(rectW)*0.5
	pivotY := float32(rectY) + float32(rectH)*0.5
	ease := p * p * (3 - 2*p)
	fade := func(t float32) float32 {
		if t <= 0 {
			return 0
		}
		v := 255 * t
		if v > 255 {
			v = 255
		}
		return v
	}
	slideFrom := func(start, t float32) float32 { return start * (1 - t) }
	scaleFrom := func(start, t float32) float32 { return start + (1-start)*t }
	anchorX := func(code int32) float32 {
		switch code {
		case 0:
			return float32(rectX) + float32(rectW)*0.5
		case 1:
			return float32(rectX)
		case 2:
			return float32(rectX) + float32(rectW)
		case 3:
			return -float32(sw) / 16
		case 4:
			return float32(sw) + float32(sw)/16
		}
		return 0
	}
	anchorY := func(code int32) float32 {
		switch code {
		case 0:
			return float32(rectY) + float32(rectH)*0.5
		case 1:
			return float32(rectY)
		case 2:
			return float32(rectY) + float32(rectH)
		case 3:
			return -float32(sh) / 16
		case 4:
			return float32(sh) + float32(sh)/16
		}
		return 0
	}
	switch {
	case ty == 0:
	case ty == 1:
		alpha = fade(ease)
	case ty == 2:
		dy = slideFrom(-float32(rectY+rectH), ease)
		alpha = fade(ease)
	case ty == 3:
		dy = slideFrom(float32(sh-rectY), ease)
		alpha = fade(ease)
	case ty == 4:
		dx = slideFrom(-float32(rectX+rectW), ease)
		alpha = fade(ease)
	case ty == 5:
		dx = slideFrom(float32(sw-rectX), ease)
		alpha = fade(ease)
	case ty >= 9 && ty <= 48:
		alpha = fade(ease*(224.0/255.0) + p*(31.0/255.0))
		spec, ok := mwndAnimSpecs[ty]
		if ok {
			if spec.udMod != 0 {
				pivotY = anchorY(spec.udCenter)
				start := float32(0)
				if spec.udMod == 1 {
					start = 3
				}
				scaleY = scaleFrom(start, ease)
			}
			if spec.lrMod != 0 {
				pivotX = anchorX(spec.lrCenter)
				start := float32(0)
				if spec.lrMod == 1 {
					start = 3
				}
				scaleX = scaleFrom(start, ease)
			}
			if spec.rotCnt != 0 {
				rotateDeg = float32(spec.rotCnt*90) * (1 - ease)
			}
		}
	case ty == 99:
		dx = float32(math.Round(float64((1 - ease) * 800)))
	default:
		alpha = fade(p)
	}
	if scaleX < 0.001 {
		scaleX = 0.001
	}
	if scaleX > 8 {
		scaleX = 8
	}
	if scaleY < 0.001 {
		scaleY = 0.001
	}
	if scaleY > 8 {
		scaleY = 8
	}
	a := int(math.Round(float64(alpha)))
	if a < 0 {
		a = 0
	}
	if a > 255 {
		a = 255
	}
	return WindowAnim{
		Active: true,
		DX:     int32(math.Round(float64(dx))),
		DY:     int32(math.Round(float64(dy))),
		ScaleX: scaleX, ScaleY: scaleY,
		RotDeg: rotateDeg,
		Alpha:  uint8(a),
		PivotX: pivotX + dx,
		PivotY: pivotY + dy,
	}
}

// resolveMwndAnimType 复刻 Rust resolve_mwnd_anim_type。
func resolveMwndAnimType(ty, rectX, rectY, rectW, rectH, sw, sh int32) int32 {
	switch ty {
	case 6:
		up := rectY + rectH
		down := sh - rectY
		if up <= down {
			return 2
		}
		return 3
	case 7:
		left := rectX + rectW
		right := sw - rectX
		if left <= right {
			return 4
		}
		return 5
	case 8:
		up := rectY + rectH
		down := sh - rectY
		left := rectX + rectW
		right := sw - rectX
		udTy, udLen := int32(2), up
		if up > down {
			udTy, udLen = 3, down
		}
		lrTy, lrLen := int32(4), left
		if left > right {
			lrTy, lrLen = 5, right
		}
		if udLen <= lrLen {
			return udTy
		}
		return lrTy
	}
	return ty
}

// mwndAnimAffine 把窗口动画的平移/缩放/旋转表达成以 pivot 为中心的仿射。
func (a WindowAnim) mwndAnimAffine() affine {
	if !a.Active {
		return affine{ax: 1, by: 1}
	}
	rad := float64(a.RotDeg) * math.Pi / 180
	s, c := math.Sincos(rad)
	ax, ay := c*float64(a.ScaleX), s*float64(a.ScaleX)
	bx, by := -s*float64(a.ScaleY), c*float64(a.ScaleY)
	// PivotX/PivotY 是 Rust 的 pivot_abs（已含 dx/dy）；旋转缩放绕原始
	// 中心 pivot，再整体平移 (dx,dy)。
	px, py := float64(a.PivotX)-float64(a.DX), float64(a.PivotY)-float64(a.DY)
	return affine{
		ax: ax, ay: ay, bx: bx, by: by,
		tx: float64(a.PivotX) - ax*px - bx*py,
		ty: float64(a.PivotY) - ay*px - by*py,
	}
}

// DispatchMwndDirect 供会话把 GLOBAL.OPEN/CLOSE 等命令映射到当前 MWND 窗口
// （Rust global_mwnd_op_from_global_op → dispatch_current_mwnd_global_op）。
// 不接受链形参数，只处理窗口级标量/开关类 op。
func (r *Runtime) DispatchMwndDirect(stageIdx, idx, op int32, args []vm.Value) (vm.Value, bool) {
	if r == nil {
		return vm.Value{}, false
	}
	return r.dispatchMwndItem(stageIdx, idx, op, nil, nil, 0, 0, args)
}

// mwndAnimState 给收集器用的一帧动画结果：变换与透明度一次算好。
func (r *Runtime) mwndAnimState(m *mwnd, now time.Time) WindowAnim {
	if m == nil || !m.animActive {
		a := uint8(255)
		if m != nil && !m.open {
			a = 0
		}
		return WindowAnim{ScaleX: 1, ScaleY: 1, Alpha: a}
	}
	x, y := m.object.x, m.object.y
	if m.hasWindowPos {
		x, y = m.windowPos[0], m.windowPos[1]
	}
	w, h := r.mwndWindowSize(m)
	sw, sh := int32(r.bounds.Dx()), int32(r.bounds.Dy())
	return r.currentWindowAnim(m, x, y, w, h, sw, sh, now)
}
