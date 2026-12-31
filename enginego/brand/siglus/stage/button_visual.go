// SPDX-License-Identifier: MPL-2.0

package stage

// 普通 OBJECT 按钮的 5 状态动作模板视觉（Rust runtime/mod.rs 的
// button_real_state_for_visual + apply_button_state_visual +
// collect_button_visuals_recursive 的 Go 移植）。
//
// 此前 BUTTON.ACTION 表只接到 SELBTN（见 session/selbtn.go），普通
// SET_BUTTON 按钮仍然只画自己的 PATNO：悬停/按下/选中/禁用帧、位移、
// 透明度与明暗全部缺失。KMMC 标题的 CONTINUE/EXTRA 等按钮正是这种
// 普通对象按钮（5 张 131×144 cut），所以悬停高亮与禁用表现都要靠这里。
//
// 模板表仍在 session（Gameexe 解析在 tables_load.go），舞台通过
// ButtonActionTable 接口取用，避免跨包依赖与重复解析。

// ButtonActionPattern 是 BUTTON.ACTION 模板的一个状态行（Rust
// tables::ButtonActionPattern）。字段顺序与 Gameexe 的 6 元组一致。
type ButtonActionPattern struct {
	RepPatNo  int32
	RepPosX   int32
	RepPosY   int32
	RepTR     int32
	RepBright int32
	RepDark   int32
}

// DefaultButtonActionPattern 返回 Rust ButtonActionTemplate::default()
// 的对应状态行：全状态 repTR=255，HIT 加亮 32，PUSH 加亮 32 且位移
// (1,1)。未配置模板/动作号越界时按它渲染，避免按钮在悬停时透明。
func DefaultButtonActionPattern(state int32) ButtonActionPattern {
	p := ButtonActionPattern{RepTR: 255}
	switch state {
	case btnStateHit:
		p.RepBright = 32
	case btnStatePush:
		p.RepBright = 32
		p.RepPosX = 1
		p.RepPosY = 1
	}
	return p
}

// ButtonActionTable 提供 action_no/state → 动作模板行。session 用
// 已装载的 BUTTON.ACTION 表实现（见 session/button_visual.go）。
type ButtonActionTable interface {
	PatternFor(actionNo, state int32) ButtonActionPattern
}

type systemButtonState interface {
	SystemButtonState(kind, option, mode int32) (visible, enabled bool)
	SystemButtonTouchDisabled() bool
}

// InvalidateSystemButtons refreshes both retained draw lists and hover tests
// when script or player settings change without moving a stage object.
func (r *Runtime) InvalidateSystemButtons() { r.revision++ }

func (r *Runtime) buttonModeVisible(o *object) bool {
	if o == nil || !o.btnEnabled || o.sysType == 0 {
		return true
	}
	if sys, ok := r.buttonActions.(systemButtonState); ok {
		visible, _ := sys.SystemButtonState(o.sysType, o.sysTypeOpt, o.btnMode)
		return visible
	}
	return o.btnMode == 0
}

func (r *Runtime) buttonFeatureEnabled(o *object) bool {
	if sys, ok := r.buttonActions.(systemButtonState); ok && o.sysType != 0 {
		_, enabled := sys.SystemButtonState(o.sysType, o.sysTypeOpt, o.btnMode)
		return enabled
	}
	return true
}

func (r *Runtime) buttonTouchDisabled() bool {
	sys, ok := r.buttonActions.(systemButtonState)
	return ok && sys.SystemButtonTouchDisabled()
}

// SetButtonActionTable 注册 BUTTON.ACTION 模板来源（session 在 Open 里调用）。
func (r *Runtime) SetButtonActionTable(t ButtonActionTable) {
	if r != nil {
		r.buttonActions = t
	}
}

// buttonVisual 是一帧内普通按钮视觉修正的结果。
type buttonVisual struct {
	patNo              int32
	repX, repY         int32
	repTR              int32
	repBright, repDark int32
}

// buttonRealState 复刻 Rust button_real_state_for_visual：
//   - 禁用（对象 state=DISABLE / MWND 模板禁用）→ DISABLE
//   - state=SELECT/DISABLE 原样保留
//   - 分组：decided→PUSH，hit→HIT，pushed→PUSH
//   - 独立：pushed→PUSH，hit→HIT
//   - 其余 NORMAL
func (r *Runtime) buttonRealState(o *object, stage int32) int32 {
	if !r.buttonFeatureEnabled(o) || (o.mwndBtnIdx >= 0 && (r.mwndBtnOffAll || r.mwndBtnOff[o.mwndBtnIdx])) {
		return btnStateDisable
	}
	if o.btnState == btnStateSelect || o.btnState == btnStateDisable {
		return o.btnState
	}
	if r.buttonTouchDisabled() {
		return btnStateNormal
	}
	if o.groupNo >= 0 {
		if g := r.groupAt(int(stage), int(o.groupNo)); g != nil {
			switch o.btnNo {
			case g.decidedNo:
				return btnStatePush
			case g.hitNo:
				return btnStateHit
			case g.pushedNo:
				return btnStatePush
			}
		}
	} else if o.btnPushed {
		return btnStatePush
	} else if o.btnHit {
		return btnStateHit
	}
	return btnStateNormal
}

// buttonSpriteVisual 计算普通按钮一帧的视觉修正。返回 false 表示该对象
// 当前没有可应用按钮视觉（未注册按钮）。
func (r *Runtime) buttonSpriteVisual(o *object, stage int32) (buttonVisual, bool) {
	if o == nil {
		return buttonVisual{}, false
	}
	// Rust collect_button_visuals_recursive：只有注册按钮或显式 DISABLE
	// 的对象才参与动作模板；其余对象保持原样。
	if !o.btnEnabled && o.btnState != btnStateDisable {
		return buttonVisual{}, false
	}
	state := r.buttonRealState(o, stage)
	pat := DefaultButtonActionPattern(state)
	if r.buttonActions != nil {
		pat = r.buttonActions.PatternFor(o.actionNo, state)
	}
	pat.RepTR = clampByte(pat.RepTR)
	pat.RepBright = clampByte(pat.RepBright)
	pat.RepDark = clampByte(pat.RepDark)
	patNo := o.pattern + o.btnCut + pat.RepPatNo
	if patNo < 0 {
		patNo = 0
	}
	return buttonVisual{
		patNo:     patNo,
		repX:      pat.RepPosX,
		repY:      pat.RepPosY,
		repTR:     pat.RepTR,
		repBright: pat.RepBright,
		repDark:   pat.RepDark,
	}, true
}
