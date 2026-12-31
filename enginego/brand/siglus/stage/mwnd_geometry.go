// SPDX-License-Identifier: MPL-2.0

package stage

import "time"

// MwndPresentation carries just the window fields needed for laying out text.
// Reading it during playback does not serialize unrelated stage objects.
type MwndPresentation struct {
	Pos, Size [2]int32
	RepPos    [2]int32
	MojiSize  int32
	MojiCnt   [2]int32
	MojiColor [3]int32
	NameText  string
	Anim      WindowAnim
}

func (r *Runtime) MwndIsOpen(stageIdx, idx int32) bool {
	m := r.mwndAt(stageIdx, idx)
	return m != nil && m.open
}

func (r *Runtime) MwndPresentation(stageIdx, idx int32, now time.Time) (MwndPresentation, bool) {
	m := r.mwndAt(stageIdx, idx)
	if !r.mwndRenderVisible(m) {
		return MwndPresentation{}, false
	}
	pos := [2]int32{m.object.x, m.object.y}
	if m.hasWindowPos {
		pos = m.windowPos
	}
	tmpl := r.MwndTemplate(int(idx))
	size := tmpl.WindowSize
	if m.hasWindowSize {
		size = m.windowSize
	}
	mojiSize := m.mojiSize
	if mojiSize <= 0 {
		mojiSize = tmpl.MojiSize
	}
	mojiCnt := tmpl.MojiCnt
	if m.hasMojiCnt {
		mojiCnt = m.mojiCnt
	}
	return MwndPresentation{
		Pos: pos, Size: size, RepPos: m.repPos, MojiSize: mojiSize,
		MojiCnt: mojiCnt,
		MojiColor: m.mojiColor, NameText: m.nameText, Anim: r.mwndAnimState(m, now),
	}, true
}

// MWND 模板几何（供会话文本排版读取 Rust MwndTemplate 默认/配置值）。
// 舞台持有解析后的模板表；会话不重复解析 Gameexe，避免两处缺省值漂移。

type MwndTemplateInfo struct {
	WindowPos, WindowSize [2]int32
	MojiCnt               [2]int32
	MojiSize              int32
	MojiSpace             [2]int32
	MojiColors            [3]int32 // body, shadow, outline; -1 inherits the global MWND entry
	MessagePos            [2]int32
	MessageMargin         [4]int32
	ExtendType            int32
	NovelMode             bool
	NameWindowPos         [2]int32
	NameWindowSize        [2]int32
	NameMojiSize          int32
	NameMojiColor         int32 // -1 = 默认色表
	NameEdgeColors        [2]int32
	NameMojiSpace         [2]int32
	NameMojiCnt           int32
	NameMsgPos            [2]int32
	NameMsgPosRep         [2]int32
	NameMsgMargin         [4]int32
	NameExtendType        int32
	NameWindowAlign       int32
	FaceHideName          int32
	RubySize, RubySpace   int32
	WakuNo, NameWakuNo    int32
}

// MwndTemplate 返回第 idx 个 MWND 模板的有效值（越界返回 Rust Default）。
func (r *Runtime) MwndTemplate(idx int) MwndTemplateInfo {
	var t mwndTemplate
	if r != nil && idx >= 0 && idx < len(r.mwndTemplates) {
		t = r.mwndTemplates[idx]
	} else {
		t.windowPos = [2]int32{50, 400}
		t.windowSize = [2]int32{700, 150}
		t.messagePos = [2]int32{20, 20}
		t.messageMargin = [4]int32{20, 20, 20, 20}
		t.mojiCnt = [2]int32{26, 3}
		t.mojiSize = 25
		t.mojiSpace = [2]int32{-1, 10}
		t.rubySize, t.rubySpace = 10, 1
		t.nameMojiSize = 16
		t.nameMojiSpace = [2]int32{-1, 8}
		t.nameMojiCnt = 8
		t.nameWindowPos = [2]int32{0, -100}
		t.nameWindowSize = [2]int32{300, 100}
		t.nameMsgPos = [2]int32{8, 8}
		t.nameMsgMargin = [4]int32{8, 8, 8, 8}
		t.nameMojiColor = -1
		t.mojiColors = [3]int32{-1, -1, -1}
		t.nameEdgeColors = [2]int32{-1, -1}
		t.nameWakuNo = -1
	}
	return MwndTemplateInfo{
		WindowPos: t.windowPos, WindowSize: t.windowSize,
		MojiCnt: t.mojiCnt, MojiSize: t.mojiSize, MojiSpace: t.mojiSpace,
		MojiColors: t.mojiColors, NameEdgeColors: t.nameEdgeColors,
		MessagePos: t.messagePos, MessageMargin: t.messageMargin, ExtendType: t.extendType, NovelMode: t.novelMode,
		NameWindowPos: t.nameWindowPos, NameWindowSize: t.nameWindowSize,
		NameMojiSize: t.nameMojiSize, NameMojiColor: t.nameMojiColor,
		NameMojiSpace: t.nameMojiSpace, NameMojiCnt: t.nameMojiCnt,
		NameMsgPos: t.nameMsgPos, NameMsgPosRep: t.nameMsgPosRep,
		NameMsgMargin: t.nameMsgMargin, NameExtendType: t.nameExtendType,
		NameWindowAlign: t.nameWindowAlign, FaceHideName: t.faceHideName,
		RubySize: t.rubySize, RubySpace: t.rubySpace,
		WakuNo: t.wakuNo, NameWakuNo: t.nameWakuNo,
	}
}

// MwndAnim 返回窗口当前动画状态（供文本覆盖层套用同一变换）。
func (r *Runtime) MwndAnim(stageIdx, idx int32) WindowAnim {
	return r.mwndAnimState(r.mwndAt(stageIdx, idx), time.Now())
}
