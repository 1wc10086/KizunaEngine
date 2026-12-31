// SPDX-License-Identifier: MPL-2.0

package session

// TextRun 构建（core.TextRunReporter）：三路来源汇成一帧文字覆盖层。
//   1. MWND 窗：舞台快照取几何（开窗/位置/大小/字号/颜色），正文来自
//      会话 mwndTextState（含逐字揭示、注音行、滑入偏移、竖排）。
//   2. 文字对象：由舞台按 OBJECT/MWND/BTNSEL 和 CHILD 的实际排序、继承
//      变换收集。会话负责字号、间距、色表和字形布局。
//   3. 编辑框：已创建且可见的 editbox 文本（密码掩码）。
//
// 快照整树构建较贵，故按 stage.Revision + textRev + 揭示字数三键缓存：
// 静止画面下每帧只是命中缓存。揭示进行中每帧字数变化、必然重建——
// 这是逐字显示本身要求的（每帧只有几条 run）。

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"kizuna/enginego/brand/siglus/stage"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

var _ core.TextRunReporter = (*Session)(nil)

// TextRuns 实现 core.TextRunReporter（最近一次构建的缓存直接返回）。
func (s *Session) TextRuns() []core.TextRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil || s.stage == nil {
		return nil
	}
	h := s.host
	h.updateReveal(time.Now())
	h.syncGlobalTextFromMwnd()
	rev := [2]uint64{s.stage.Revision(), 0}
	if s.excall != nil {
		rev[1] = s.excall.Revision()
	}
	revealKey := h.mwndRevealKey()
	fontStyle := [2]int64{h.effectiveShadowMode(), boolInt(h.fontBold())}
	if h.cachedRunsRev == rev && h.cachedSnapRev == h.textRev &&
		h.cachedRunsReveal == revealKey && h.cachedFontStyle == fontStyle {
		return h.cachedRuns
	}
	runs := h.buildTextRuns()
	if h.forms.backlogActive {
		runs = append(runs, h.backlogTextRuns()...)
	}
	h.cachedRuns = runs
	h.cachedRunsRev = rev
	h.cachedSnapRev = h.textRev
	h.cachedRunsReveal = revealKey
	h.cachedFontStyle = fontStyle
	return runs
}

// effectiveShadowMode 当前生效的字体阴影模式（SCRIPT 优先于 SYSCOM 装饰配置）。
func (h *hostBridge) effectiveShadowMode() int64 {
	if !h.forms.backlogActive {
		mode := h.script.fontShadow
		if h.globals.ExcallState.ExCallFlag {
			mode = h.excallFont.fontShadow
		}
		if mode >= 0 {
			return mode
		}
	}
	return h.cfgGetInt(vm.ELM_SYSCOM_GET_FONT_DECORATION, 2)
}

func (h *hostBridge) fontBold() bool {
	if !h.forms.backlogActive {
		bold := h.script.fontBold
		if h.globals.ExcallState.ExCallFlag {
			bold = h.excallFont.fontBold
		}
		if bold >= 0 {
			return bold != 0
		}
	}
	return h.cfgGetInt(vm.ELM_SYSCOM_GET_FONT_BOLD, 0) != 0
}

// shadowModeFlags 把模式号拆成 (shadow,fuchi)。
func shadowModeFlags(mode int64) (shadow, fuchi bool) {
	switch mode {
	case 1:
		return true, false
	case 2:
		return false, true
	case 3:
		return true, true
	}
	return false, false
}

func applyShadowMode(run *core.TextRun, mode int64, shadowColor, fuchiColor uint32) {
	shadow, fuchi := shadowModeFlags(mode)
	if shadow {
		run.ShadowX, run.ShadowY, run.ShadowColor = 2, 2, shadowColor
	}
	if fuchi {
		run.StrokeColor = fuchiColor
		run.StrokeWidth = 1
	}
}

// mwndWindowGeom 是一扇开窗的布局几何（快照 + 模板默认合并后的结果）。
type mwndWindowGeom struct {
	stageIdx int32
	idx      int32
	x, y     int32
	w, h     int32
	mojiSize int32
	mojiCnt  [2]int32
	color    uint32
	nameText string
	tmpl     stage.MwndTemplateInfo
	hasTmpl  bool
	anim     mwndAnimView
	repPos   [2]int32
}

func (h *hostBridge) mwndGeometry(rt *stage.Runtime, node stage.TextNode, now time.Time) (mwndWindowGeom, bool) {
	p, ok := rt.MwndPresentation(node.StageIndex, node.WindowIndex, now)
	if !ok {
		return mwndWindowGeom{}, false
	}
	g := mwndWindowGeom{
		stageIdx: node.StageIndex, idx: node.WindowIndex,
		x: p.Pos[0], y: p.Pos[1], w: p.Size[0], h: p.Size[1],
		nameText: p.NameText, repPos: p.RepPos, mojiSize: p.MojiSize, mojiCnt: p.MojiCnt,
		tmpl: rt.MwndTemplate(int(node.WindowIndex)), hasTmpl: true,
	}
	if g.w <= 0 {
		g.w = int32(h.s.info.Width)
	}
	if g.h <= 0 {
		g.h = int32(h.s.info.Height) / 3
	}
	g.color = h.colorFromTable(h.forms.mwndRenderMojiIdx, 0xFFFFFFFF)
	g.color = h.colorFromTable(g.tmpl.MojiColors[0], g.color)
	// Old Kizuna slots could store an RGB value without text spans.
	if p.MojiColor != [3]int32{} && h.forms.mwndTexts[mwndWindowKey(node.Excall, node.StageIndex, node.WindowIndex)] == nil {
		g.color = 0xFF000000 |
			uint32(clampInt64(int64(p.MojiColor[0]), 0, 255))<<16 |
			uint32(clampInt64(int64(p.MojiColor[1]), 0, 255))<<8 |
			uint32(clampInt64(int64(p.MojiColor[2]), 0, 255))
	}
	if a := p.Anim; a.Active {
		g.anim = mwndAnimView{
			Active: true, DX: a.DX, DY: a.DY,
			ScaleX: a.ScaleX, ScaleY: a.ScaleY, RotDeg: a.RotDeg, Alpha: a.Alpha,
			PivotX: a.PivotX, PivotY: a.PivotY,
		}
	}
	return g, true
}

func (h *hostBridge) mwndTemplateDefaultAt(idx int) *mwndTemplateDefault {
	if idx >= 0 && idx < len(h.forms.mwndTemplateDefs) {
		return &h.forms.mwndTemplateDefs[idx]
	}
	return nil
}

// addRunLayer saturates base+rep into int32 (Rust i64 saturating_add + clamp).
func addRunLayer(base, rep int32) int32 {
	v := int64(base) + int64(rep)
	if v < math.MinInt32 {
		return math.MinInt32
	}
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(v)
}

// splitRunLayers expands each laid-out run into its shadow/fuchi/body sprites,
// each carrying its own layer rep (Rust object_backend_sprite_layer_offset).
// base is the node sorter WITHOUT the glyph layer rep, so the body lands back
// on the original sorter and shadow/outline get their separate slots.
//
// The split is what lets MWND and BTNSEL shadow/outline sort independently of
// the foreground: a later object can cover the shadow but not the text, which
// a single combined TextRun cannot express.
func splitRunLayers(runs []core.TextRun, base stage.Sorter, shadowRep, fuchiRep, mojiRep int32) []core.TextRun {
	if len(runs) == 0 {
		return runs
	}
	out := make([]core.TextRun, 0, len(runs)+len(runs)/2)
	for _, run := range runs {
		// An image glyph ignores the fill colour, so splitting it would paint
		// the same image two or three times. Vertical text is fine: the host
		// painter now renders shadow and outline per glyph too.
		if run.ImageAsset != "" {
			run.Order, run.Layer = base.Order, addRunLayer(base.Layer, mojiRep)
			out = append(out, run)
			continue
		}
		// The legacy scalar Shadow still drives old clients' offset when the
		// per-axis fields are absent (same rule as the painter).
		shadowDX, shadowDY := run.ShadowX, run.ShadowY
		if shadowDX == 0 && shadowDY == 0 {
			shadowDX, shadowDY = run.Shadow, run.Shadow
		}
		// The painter only draws a shadow when it has an offset; a colour
		// alone must not add a duplicate glyph at the body position.
		hasShadow := shadowDX != 0 || shadowDY != 0
		// Same selection as the painter: an explicit stroke width means the
		// new StrokeColor field, otherwise the legacy Outline field.
		outline := run.Outline
		strokeWidth := int32(1)
		if run.StrokeWidth > 0 {
			outline, strokeWidth = run.StrokeColor, run.StrokeWidth
		}
		hasOutline := (outline >> 24) != 0
		if hasShadow {
			shadow := run
			shadow.X += shadowDX
			shadow.Y += shadowDY
			shadow.Color = run.ShadowColor
			shadow.Order, shadow.Layer = base.Order, addRunLayer(base.Layer, shadowRep)
			shadow.Shadow, shadow.ShadowX, shadow.ShadowY, shadow.ShadowColor = 0, 0, 0, 0
			shadow.Outline, shadow.StrokeColor, shadow.StrokeWidth = 0, 0, 0
			shadow.Color2, shadow.HasColor2, shadow.Gradation = 0, false, 0
			out = append(out, shadow)
		}
		if hasOutline {
			fuchi := run
			// Transparent fill: _paintRun still draws the stroke (alpha is
			// shared by fill and stroke, so zeroing Alpha would hide both).
			fuchi.Color = 0
			fuchi.Outline, fuchi.StrokeColor = outline, outline
			fuchi.StrokeWidth = strokeWidth
			fuchi.Order, fuchi.Layer = base.Order, addRunLayer(base.Layer, fuchiRep)
			fuchi.Shadow, fuchi.ShadowX, fuchi.ShadowY, fuchi.ShadowColor = 0, 0, 0, 0
			fuchi.Color2, fuchi.HasColor2, fuchi.Gradation = 0, false, 0
			out = append(out, fuchi)
		}
		body := run
		body.Order, body.Layer = base.Order, addRunLayer(base.Layer, mojiRep)
		body.Shadow, body.ShadowX, body.ShadowY, body.ShadowColor = 0, 0, 0, 0
		body.Outline, body.StrokeColor, body.StrokeWidth = 0, 0, 0
		out = append(out, body)
	}
	return out
}

// stampNode applies the WIPE band and DFS ordinal of one text node to
// already-composited runs.
func stampNode(runs []core.TextRun, node stage.TextNode, bounds stage.WipeBounds) {
	part := bounds.Partition(node.WipeSorter.Order, node.WipeSorter.Layer)
	for i := range runs {
		runs[i].WipeOrder, runs[i].WipeLayer = node.WipeSorter.Order, node.WipeSorter.Layer
		runs[i].WipePartition = part
		runs[i].Seq, runs[i].SeqBefore = node.Seq, node.SeqBefore
	}
}

// captureWipeOldRuns snapshots the previous frame's runs when a WIPE starts.
//
// The old scene pass must contain the text that was on screen before the
// wipe, otherwise target text can only fade the new text in (a real crossfade
// needs both sides). Only target-band runs are kept: under text is drawn from
// the current runs into both scenes, over text is drawn once after the
// transition, exactly like the sprite partitions.
func (h *hostBridge) captureWipeOldRuns(bounds stage.WipeBounds) {
	if bounds.Active && !h.wipeWasActive {
		h.wipeOldRuns = h.wipeOldRuns[:0]
		h.wipeOldStoryText = h.wipeOldStoryText[:0]
		for i, run := range h.cachedRuns {
			if run.WipeOld || run.Order == math.MaxInt32 || run.Seq == stage.SystemOverlaySeq && run.Order == math.MaxInt32-1 {
				continue
			}
			if bounds.Partition(run.WipeOrder, run.WipeLayer) != stage.WipePartitionTarget {
				continue
			}
			run.WipeOld = true
			// The snapshot's DFS ordinals belong to the previous frame's
			// tree, not this frame's NEXT flatten: park it after the old
			// pass ops instead of merging it by a stale key.
			run.Seq, run.SeqBefore = math.MaxInt32-1, false
			h.wipeOldRuns = append(h.wipeOldRuns, run)
			h.wipeOldStoryText = append(h.wipeOldStoryText, i < len(h.cachedStoryText) && h.cachedStoryText[i])
		}
	} else if !bounds.Active {
		h.wipeOldRuns = h.wipeOldRuns[:0]
		h.wipeOldStoryText = h.wipeOldStoryText[:0]
	}
	h.wipeWasActive = bounds.Active
}

// buildTextRuns 汇三路来源。调用方持锁且已 updateReveal/sync。
func (h *hostBridge) buildTextRuns() []core.TextRun {
	var excall *stage.Runtime
	if h.s.excallVisible() {
		excall = h.s.excall
	}
	// Same wipe band the joint sprite projection partitions on: EXCALL's wipe
	// (shifted by EXCALL.ORDER) wins, otherwise the main stage's.
	bounds := h.s.stage.JointWipeBounds(excall, h.s.stage.ExcallOrder())
	// Shadow/outline/foreground of one glyph are separate sprites with their
	// own layer reps in the reference; keep their sorters distinct here too.
	shadowRep, fuchiRep, mojiRep := h.s.stage.MwndMojiLayerReps()
	appendLayered := func(dst []core.TextRun, nodeRuns []core.TextRun, node stage.TextNode, base stage.Sorter) []core.TextRun {
		start := len(dst)
		dst = append(dst, nodeRuns...)
		dst = append(dst[:start], splitRunLayers(dst[start:], base, shadowRep, fuchiRep, mojiRep)...)
		stampNode(dst[start:], node, bounds)
		return dst
	}
	h.captureWipeOldRuns(bounds)
	h.cachedStoryText = h.cachedStoryText[:0]
	now := time.Now()
	var runs []core.TextRun
	engineWindow := false
	for _, node := range h.s.stage.CollectTextNodes(excall) {
		if !node.Window {
			// Object text: the node sorter is the object's own accumulated
			// sorter, so glyph layers add their reps on top of it.
			runs = appendLayered(runs, h.textObjectRuns(node.Surface), node, node.Sorter)
			for len(h.cachedStoryText) < len(runs) {
				h.cachedStoryText = append(h.cachedStoryText, false)
			}
			continue
		}
		rt := h.s.stage
		if node.Excall {
			rt = excall
		}
		g, ok := h.mwndGeometry(rt, node, now)
		if !ok {
			continue
		}
		main := h.mwndTargetIsMainCurrent(node.Excall, g.stageIdx, g.idx)
		if main && !h.messageVisible && !g.anim.Active {
			continue
		}
		var windowRuns []core.TextRun
		key := mwndWindowKey(node.Excall, node.StageIndex, node.WindowIndex)
		if st := h.forms.mwndTexts[key]; st != nil {
			windowRuns = h.mwndWindowRuns(g, st)
		} else if g.nameText != "" {
			windowRuns = h.mwndNameRun(g, nil, g.nameText)
		} else {
			continue
		}
		// Window glyphs use the raw window sorter as base (node.Sorter is
		// already base+moji; WipeSorter is exactly the raw window sorter).
		runs = appendLayered(runs, windowRuns, node, node.WipeSorter)
		for len(h.cachedStoryText) < len(runs) {
			h.cachedStoryText = append(h.cachedStoryText, !node.Excall)
		}
		engineWindow = engineWindow || main
	}
	// Old-scene target text (captured at wipe start) joins the list so the
	// host can paint it into the old pass for a real crossfade.
	for i, run := range h.wipeOldRuns {
		// The frozen NEXT pass otherwise resurrects story text even after
		// the main MWND has been hidden by the cancel menu.
		if (h.menuStageActive() || h.mwndHidden()) && i < len(h.wipeOldStoryText) && h.wipeOldStoryText[i] {
			continue
		}
		runs = append(runs, run)
	}
	h.engineWindow = engineWindow && len(h.choicesList) == 0
	// Editboxes are a UI overlay owned by the session, not a stage subtree:
	// pin them above every sprite/text sorter (the cursor is MaxInt32).
	start := len(runs)
	runs = append(runs, h.editboxRuns()...)
	for i := start; i < len(runs); i++ {
		runs[i].Order, runs[i].Layer = math.MaxInt32, math.MaxInt32-1
		runs[i].Seq, runs[i].SeqBefore = math.MaxInt32, false
		if bounds.Active {
			runs[i].WipePartition = stage.WipePartitionOver
		}
	}
	return runs
}

// mwndWindowRuns 发一扇窗的名字行 + 正文行 + 注音行。
func (h *hostBridge) mwndWindowRuns(g mwndWindowGeom, st *mwndTextState) []core.TextRun {
	var runs []core.TextRun
	size := g.mojiSize
	if g.tmpl.MojiSize > 0 {
		size = g.tmpl.MojiSize
	}
	if size <= 0 {
		size = 26
	}
	size = int32(clampInt64(int64(size), 1, 4096))
	color := g.color
	shadowColor := h.colorFromTable(h.forms.mwndRenderShadowIdx, 0xFF000000)
	fuchiColor := h.colorFromTable(h.forms.mwndRenderFuchiIdx, 0xFF000000)
	if g.hasTmpl {
		shadowColor = h.colorFromTable(g.tmpl.MojiColors[1], shadowColor)
		fuchiColor = h.colorFromTable(g.tmpl.MojiColors[2], fuchiColor)
	}
	pad := int32(clampInt64(int64(float64(size)*0.75+0.5), 12, 32))
	now := time.Now()
	slideX := st.slideOffsetX(now)

	// 消息区几何（Rust msg_rect）：EXTEND_TYPE=1 用四边 margin，否则用
	// MESSAGE_POS 定位、右侧/底部按 basePadding 留白。
	mx, my := pad, pad
	mw, mh := g.w-2*pad, g.h-2*pad
	if g.hasTmpl {
		if g.tmpl.ExtendType == 1 {
			m := g.tmpl.MessageMargin
			mx, my = m[0], m[1]
			mw, mh = g.w-m[0]-m[2], g.h-m[1]-m[3]
		} else {
			mx, my = g.tmpl.MessagePos[0], g.tmpl.MessagePos[1]
			mw, mh = g.w-mx-pad, g.h-my-pad
		}
	}
	if mw < 1 {
		mw = 1
	}
	if mh < 1 {
		mh = 1
	}

	name := st.name
	if name == "" {
		name = g.nameText
	}
	nameSize := int32(clampInt64(int64(float64(size)*0.9+0.5), 10, 72))
	if g.hasTmpl && g.tmpl.NameMojiSize > 0 {
		nameSize = int32(clampInt64(int64(g.tmpl.NameMojiSize), 10, 72))
	}
	nameBand := int32(0)
	if name != "" {
		nameBand = nameSize + pad/2
		if nameBand < 20 {
			nameBand = 20
		}
		nameX, nameTop := g.x+pad, g.y+pad
		nameWidth := g.w - pad*2
		nameColor := color
		if g.hasTmpl {
			nameWidth = g.tmpl.NameWindowSize[0]
			// Rust name_layout：base = 窗口原点 + NAME_WINDOW_POS。名字 glyph
			// 在 mwnd_rebuild_name_glyphs 里已按实际字宽预平移（align1 居中于
			// base、align2 右对齐到 base），这里换算回未平移的 TextRun 起点。
			baseX := g.x + g.tmpl.NameWindowPos[0]
			baseY := g.y + g.tmpl.NameWindowPos[1]
			repX, repY := g.tmpl.NameMsgPosRep[0], g.tmpl.NameMsgPosRep[1]
			estW := mwndNameTextWidth(name, nameSize, g.tmpl.NameMojiSpace[0])
			if g.tmpl.NameExtendType == 1 {
				nameTop = baseY + g.tmpl.NameMsgMargin[1] + repY
				switch g.tmpl.NameWindowAlign {
				case 1:
					nameX = baseX - estW/2 + repX
				case 2:
					nameX = baseX - g.tmpl.NameMsgMargin[2] - estW + repX
				default:
					nameX = baseX + g.tmpl.NameMsgMargin[0] + repX
				}
			} else {
				nameTop = baseY + g.tmpl.NameMsgPos[1] + repY
				switch g.tmpl.NameWindowAlign {
				case 1:
					nameX = baseX - estW/2 + repX
				case 2:
					nameX = baseX - g.tmpl.NameMsgPos[0] - estW + repX
				default:
					nameX = baseX + g.tmpl.NameMsgPos[0] + repX
				}
			}
			if g.tmpl.NameMojiColor >= 0 {
				nameColor = h.colorFromTable(g.tmpl.NameMojiColor, color)
			}
		}
		// 名字颜色继承（Rust mwnd_rebuild_name_glyphs）：NAMAE= 命中时
		// chara_* 优先，未指定（-1）回落窗口模板/渲染默认。
		nameShadow := h.colorFromTable(g.tmpl.NameEdgeColors[0], h.colorFromTable(h.forms.mwndRenderShadowIdx, 0xFF000000))
		nameFuchi := h.colorFromTable(g.tmpl.NameEdgeColors[1], h.colorFromTable(h.forms.mwndRenderFuchiIdx, 0xFF000000))
		if st.nameMojiIdx >= 0 {
			nameColor = h.colorFromTable(st.nameMojiIdx, nameColor)
		}
		if st.nameShadowIdx >= 0 {
			nameShadow = h.colorFromTable(st.nameShadowIdx, nameShadow)
		}
		if st.nameFuchiIdx >= 0 {
			nameFuchi = h.colorFromTable(st.nameFuchiIdx, nameFuchi)
		}
		nameRun := core.TextRun{
			Text: name, X: nameX + slideX, Y: nameTop + nameSize,
			Size: nameSize, Color: nameColor,
			ShadowColor: nameShadow, StrokeColor: nameFuchi,
			Bold: h.fontBold(), Width: nameWidth,
		}
		applyShadowMode(&nameRun, h.effectiveShadowMode(), nameShadow, nameFuchi)
		runs = append(runs, nameRun)
	}

	visible := revealedPrefix(st.text, st.revealLen)
	if visible != "" {
		originX := g.x + mx + slideX
		originY := g.y + my
		if !g.hasTmpl {
			originY = g.y + pad + nameBand
		}
		cols := int32(26)
		spaceY := int32(10)
		if g.hasTmpl {
			if g.mojiCnt[0] > 0 {
				cols = g.mojiCnt[0]
			}
			spaceY = g.tmpl.MojiSpace[1]
		}
		if len(st.styles) == 0 && st.repPos == ([2]int32{}) {
			// Slots predating per-span offsets only stored the live stage
			// position. New text samples REP_POS into each appended span.
			originX += g.repPos[0]
			originY += g.repPos[1]
		}
		if len(st.styles) != 0 || strings.ContainsRune(visible, '\a') {
			runs = append(runs, h.styledMwndRuns(g, st, visible, originX, originY,
				size, cols, mw, color, shadowColor, fuchiColor)...)
		} else if h.forms.verticalWriting {
			// Flutter 的单条 Vertical run 会按 Width（列高）自动换列（从右向左）。
			vRun := core.TextRun{
				Text: visible, X: originX + mw - size, Y: originY,
				Size: size, Color: color, Vertical: true,
				ShadowColor: shadowColor, StrokeColor: fuchiColor,
				Bold: h.fontBold(), Width: mh,
			}
			applyShadowMode(&vRun, h.effectiveShadowMode(), shadowColor, fuchiColor)
			runs = append(runs, vRun)
		} else {
			maxCols := int(cols) * 2
			if maxCols <= 0 && size > 0 {
				maxCols = int(mw/size) * 2
			}
			if maxCols <= 0 {
				maxCols = 52
			}
			lineH := size + spaceY
			if lineH < size {
				lineH = size
			}
			lines := mwndWrapCells(visible, maxCols)
			for lineNo, ln := range lines {
				if ln.text == "" {
					continue
				}
				lineRun := core.TextRun{
					Text: ln.text, X: originX, Y: originY + size + int32(lineNo)*lineH,
					Size: size, Color: color,
					ShadowColor: shadowColor, StrokeColor: fuchiColor,
					Bold: h.fontBold(), Width: mw,
				}
				applyShadowMode(&lineRun, h.effectiveShadowMode(), shadowColor, fuchiColor)
				runs = append(runs, lineRun)
			}
			// 注音：按 Rust mwnd_finish_ruby 的 Native 分支逐字分配（见
			// mwndRubyRuns）。段已全揭示才发，跨行段整段抑制。
			runs = append(runs, h.mwndRubyRuns(g, st, lines, originX, originY, size, lineH,
				color, shadowColor, fuchiColor, mw)...)
		}
	}

	// 窗口开/关动画：文本层与窗口图套用同一变换（位置/缩放/旋转/透明度）。
	if g.anim.Active {
		out := runs[:0]
		alphaMul := float32(g.anim.Alpha) / 255
		if alphaMul > 0 {
			scale := (float64(g.anim.ScaleX) + float64(g.anim.ScaleY)) / 2
			if scale < 0.001 {
				scale = 0.001
			}
			for i := range runs {
				r := runs[i]
				curA := float32(1)
				if r.HasAlpha {
					curA = r.Alpha
				}
				r.Alpha = curA * alphaMul
				r.HasAlpha = true
				r.Size = max(1, int32(float64(r.Size)*scale+0.5))
				nx, ny := mwndAnimatedPoint(g.anim, float64(r.X), float64(r.Y))
				r.X, r.Y = int32(nx), int32(ny)
				r.Rotation += float64(g.anim.RotDeg)
				out = append(out, r)
			}
		}
		runs = out
	}
	return runs
}

// styledMwndRuns positions glyphs in window coordinates so a size change
// affects the new glyphs' advance and line breaks, not the existing text.
func (h *hostBridge) styledMwndRuns(g mwndWindowGeom, st *mwndTextState, text string,
	originX, originY, defaultSize, cols, width int32, color, shadow, outline uint32,
) []core.TextRun {
	type glyphPosition struct{ x, y, advance int32 }
	var positions []glyphPosition
	var runs []core.TextRun
	vertical := h.forms.verticalWriting
	spaceX, spaceY := g.tmpl.MojiSpace[0], g.tmpl.MojiSpace[1]
	extent := int32(clampInt64(int64(defaultSize)*int64(cols)+int64(spaceX)*int64(cols-1), 1, math.MaxInt32/2))
	var crossExtent int32
	if rows := g.mojiCnt[1]; rows > 0 {
		crossExtent = int32(clampInt64(int64(defaultSize)*int64(rows)+int64(spaceY)*int64(rows-1), 1, math.MaxInt32/2))
	}
	if vertical {
		originX += width
	}
	var axis, cross int32
	var indent int32
	var indentChar rune
	var indentDepth int
	lineHead := true
	styleIndex := 0
	style := mwndStyleSpan{}
	lineBreak := func(size int32) {
		axis = indent
		cross += max(1, size+spaceY)
		lineHead = true
	}
	for offset, ch := range text {
		trackRuby := !vertical && len(st.rubies) != 0
		if trackRuby {
			positions = append(positions, glyphPosition{})
		}
		for styleIndex < len(st.styles) && st.styles[styleIndex].start <= offset {
			style = st.styles[styleIndex]
			styleIndex++
		}
		size := style.size
		if size == 0 {
			size = defaultSize
		}
		switch ch {
		case '\r':
			continue
		case '\a':
			indent, indentChar, indentDepth = 0, 0, 0
			lineBreak(size)
			continue
		case '\n':
			lineBreak(size)
			continue
		}
		cells := int32(mwndRuneCols(ch))
		advance := max(1, size*cells/2+spaceX)
		if cells == 0 {
			advance = 0
		}
		if axis+advance > extent &&
			(axis+advance > extent+defaultSize || !mwndKinsokuStart(ch)) {
			lineBreak(size)
			if ch == ' ' || ch == '\u3000' {
				continue
			}
		}
		if crossExtent > 0 && cross >= crossExtent {
			break
		}
		x, y := originX+axis, originY+cross
		if vertical {
			x, y = originX-cross-size, originY+axis
		}
		x += style.repPos[0]
		y += style.repPos[1]
		if cells == 0 && len(runs) != 0 {
			x, y = runs[len(runs)-1].X, runs[len(runs)-1].Y
		}
		run := core.TextRun{
			Text: string(ch), X: x, Y: y, Size: size, Color: color,
			Align: core.TextRunTopAligned, Vertical: vertical, Bold: h.fontBold(),
		}
		if style.color != 0 {
			run.Color = style.color
		}
		glyphShadow, glyphOutline := shadow, outline
		if style.shadow != 0 {
			glyphShadow = style.shadow
		}
		if style.outline != 0 {
			glyphOutline = style.outline
		}
		if trackRuby {
			positions[len(positions)-1] = glyphPosition{x: run.X, y: run.Y, advance: advance}
		}
		applyShadowMode(&run, h.effectiveShadowMode(), glyphShadow, glyphOutline)
		runs = append(runs, run)
		axis += advance
		// Native Siglus hangs a wrapped quote after the first opening
		// punctuation and keeps the indent through nested matching quotes.
		switch ch {
		case '「', '『', '（':
			if lineHead {
				indent, indentChar, indentDepth = axis, ch, 1
			} else if ch == indentChar {
				indentDepth++
			}
		case '」', '』', '）':
			if ch == '」' && indentChar == '「' || ch == '』' && indentChar == '『' || ch == '）' && indentChar == '（' {
				indentDepth--
				if indentDepth == 0 {
					indent, indentChar = 0, 0
				}
			}
		}
		lineHead = false
	}
	for _, ruby := range st.rubies {
		if ruby.start < 0 || ruby.end <= ruby.start || ruby.end > len(positions) || st.revealLen < ruby.revealAt {
			continue
		}
		first, last := positions[ruby.start], positions[ruby.end-1]
		if first.y != last.y {
			continue
		}
		rs, gap := mwndRubyMetrics(g, defaultSize)
		runs = h.appendMwndRuby(runs, ruby.text, first.x, first.y-gap, last.x+last.advance-first.x,
			rs, originX+extent+defaultSize, color, shadow, outline)
	}
	return runs
}

func mwndRubyMetrics(g mwndWindowGeom, size int32) (rubySize, rubySpace int32) {
	rubySize = int32(clampInt64(int64(float64(size)*0.6+0.5), 1, 96))
	rubySpace = 1
	if g.hasTmpl {
		if g.tmpl.RubySize > 0 {
			rubySize = int32(clampInt64(int64(g.tmpl.RubySize), 1, 96))
		}
		rubySpace = g.tmpl.RubySpace
	}
	return
}

// mwndRubyRuns 复刻 Rust mwnd_finish_ruby 的 Native 分支：红宝石字逐字等距
// 铺在 body 段所占的整段宽度上（剩余空间均分），越行（body 跨行）时整段
// 抑制，半角字按 ruby_size/4 右移。坐标是 core.TextRun 的基线口径。
func (h *hostBridge) mwndRubyRuns(g mwndWindowGeom, st *mwndTextState, lines []mwndLine,
	originX, originY, size, lineH int32, color, shadowColor, fuchiColor uint32, mw int32,
) []core.TextRun {
	if len(st.rubies) == 0 || len(lines) == 0 {
		return nil
	}
	rubySize, rubySpace := mwndRubyMetrics(g, size)
	defSize := size
	if g.hasTmpl && g.tmpl.MojiSize > 0 {
		defSize = g.tmpl.MojiSize
	}
	half := size / 2
	if half < 1 {
		half = 1
	}
	var runs []core.TextRun
	for _, seg := range st.rubies {
		if seg.text == "" || st.revealLen < seg.revealAt {
			continue
		}
		startLine, startCol := mwndLocateRune(lines, seg.start)
		endLine, endCol := mwndLocateRune(lines, seg.end)
		if startLine != endLine {
			// Rust：body 跨行时静默抑制这段注音（不画）。
			continue
		}
		body := int32(endCol-startCol) * half
		// Rust y = start_y - ruby_size - ruby_space（格子顶）；TextRun.Y 是
		// 基线，故加回 ruby_size，即 body 行格顶再减去 ruby_space。
		y := originY + int32(startLine)*lineH - rubySpace
		runs = h.appendMwndRuby(runs, seg.text, originX+int32(startCol)*half, y,
			body, rubySize, originX+mw+defSize, color, shadowColor, fuchiColor)
	}
	return runs
}

func (h *hostBridge) appendMwndRuby(runs []core.TextRun, text string, x, y, body, size, right int32,
	color, shadow, outline uint32,
) []core.TextRun {
	n := int32(utf8.RuneCountInString(text))
	if n == 0 {
		return runs
	}
	spacing := (body - size*n) / (n + 1)
	start := x + spacing
	if spacing < 0 {
		spacing = 0
		start = x + max(0, body/2-size*n/2)
		if start+size*n >= right {
			start = x + body - size*n
		}
	}
	for _, ch := range text {
		glyphX := start
		if mwndRuneCols(ch) == 1 {
			glyphX += size / 4
		}
		run := core.TextRun{
			Text: string(ch), X: glyphX, Y: y, Size: size, Color: color,
			ShadowColor: shadow, StrokeColor: outline, Bold: h.fontBold(),
		}
		applyShadowMode(&run, h.effectiveShadowMode(), shadow, outline)
		runs = append(runs, run)
		start += size + spacing
	}
	return runs
}

func (h *hostBridge) mwndNameRun(g mwndWindowGeom, st *mwndTextState, name string) []core.TextRun {
	// 无正文状态时名字行借用同一布局（字号取默认 26）。
	fake := &mwndTextState{name: name, nameMojiIdx: -1, nameShadowIdx: -1, nameFuchiIdx: -1}
	return h.mwndWindowRuns(g, fake)
}

// wrapRunes 按 rune 数切行（空串返回一项空，调用方跳过）。
func wrapRunes(s string, perLine int) []string {
	if s == "" {
		return nil
	}
	if perLine <= 0 {
		return []string{s}
	}
	runes := []rune(s)
	var out []string
	for i := 0; i < len(runes); i += perLine {
		j := min(i+perLine, len(runes))
		out = append(out, string(runes[i:j]))
	}
	return out
}

// lineColOfRune 把全局 rune 下标换成 (行, 列)（列不含已折行偏移，近似）。
func lineColOfRune(s string, target int) (line, col int) {
	n := 0
	for _, r := range s {
		if n >= target {
			break
		}
		n++
		if r == '\n' {
			line++
			col = 0
		} else {
			col++
		}
	}
	return line, col
}

func (h *hostBridge) textObjectRuns(o stage.TextSurface) []core.TextRun {
	params := o.Params
	style := objectStringStyle{
		size: params[0], color: params[4], spacingX: params[1], spacingY: params[2],
		lineCells: int64(params[3]) * 2, vertical: h.forms.verticalWriting,
	}
	_, _, scale := o.ProjectGlyph(0, 0)
	if scale <= 0 || o.Alpha <= 0 {
		return nil
	}
	shadowColor := h.colorFromTable(params[5], 0xFF000000)
	fuchiColor := h.colorFromTable(params[6], 0xFF000000)
	color := h.colorFromTable(style.color, 0xFFFFFFFF)
	mode := int64(params[7])
	if mode == -1 {
		mode = h.effectiveShadowMode()
	}
	base := core.TextRun{
		Align: core.TextRunTopAligned, Bold: h.fontBold(), Vertical: style.vertical,
		Rotation: o.Rotation, Alpha: o.Alpha, HasAlpha: o.HasAlpha,
	}
	var runs []core.TextRun
	for _, glyph := range layoutObjectString(o.Text, style) {
		x, y, _ := o.ProjectGlyph(glyph.x, glyph.y)
		run := base
		run.X = int32(min(math.MaxInt32, max(math.MinInt32, math.Round(x))))
		run.Y = int32(min(math.MaxInt32, max(math.MinInt32, math.Round(y))))
		run.Text = string(glyph.character)
		run.Size = int32(min(math.MaxInt32, max(1, math.Round(float64(glyph.size)*scale))))
		run.Color = h.colorFromTable(glyph.color, color)
		applyShadowMode(&run, mode, shadowColor, fuchiColor)
		runs = append(runs, run)
	}
	return runs
}

// editboxRuns 已创建编辑框的文本（密码掩码为 •）。
func (h *hostBridge) editboxRuns() []core.TextRun {
	if h.forms == nil {
		return nil
	}
	var runs []core.TextRun
	for _, eb := range h.forms.editboxes {
		if eb == nil || !eb.created || !eb.visible || eb.text == "" {
			continue
		}
		size := eb.mojiSize
		if size <= 0 {
			size = 26
		}
		text := eb.text
		if eb.password {
			text = strings.Repeat("•", utf8.RuneCountInString(text))
		}
		color := uint32(0xFFFFFFFF)
		if eb.color > 0 {
			// CREATE 命名的 moji color：当作颜色表编号（与 Rust editbox 渲染同口径）。
			color = h.colorFromTable(eb.color, color)
		}
		runs = append(runs, core.TextRun{
			Text: text, X: eb.x, Y: eb.y + size, Size: size, Color: color,
			Width: eb.w,
		})
	}
	return runs
}
