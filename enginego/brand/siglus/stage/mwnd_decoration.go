// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"image"
	"strconv"
	"time"

	"kizuna/enginego/brand/siglus/format"
)

type mwndIconTemplate struct {
	file string
	frames int64
	speed time.Duration
}

type mwndIconState struct {
	stage, window int32
	position image.Point
	icon, pattern int32
	picture *picture
}

func parseMwndIcons(cfg *format.GameexeConfig) []mwndIconTemplate {
	if cfg == nil {
		return nil
	}
	idx := wakuFieldIndex(cfg)
	icons := make([]mwndIconTemplate, cfgCount(idx, "ICON.CNT", 2, 256))
	for i := range icons {
		key := "ICON." + strconv.Itoa(i)
		icon := &icons[i]
		for _, suffix := range []string{".FILE_NAME", ".FILE", ""} {
			if file, ok := cfgScalar(idx, key+suffix); ok && file != "" {
				icon.file = file
				break
			}
		}
		getInt := func(fallback int64, suffixes ...string) int64 {
			for _, suffix := range suffixes {
				if v, ok := cfgI64(idx, key+suffix); ok {
					return max(1, v)
				}
			}
			return fallback
		}
		icon.frames = min(65536, getInt(1, ".ANIME_PAT_CNT", ".CNT", ".PAT_CNT"))
		icon.speed = time.Duration(min(60000, getInt(100, ".ANIME_SPEED", ".SPEED"))) * time.Millisecond
	}
	return icons
}

func (r *Runtime) SetMwndFilterARGB(argb uint32) {
	if r.mwndFilterARGB() != argb {
		r.revision++
	}
	r.mwndFilterConfig, r.mwndFilterConfigSet = argb, true
}

func (r *Runtime) mwndFilterARGB() uint32 {
	if r.mwndFilterConfigSet {
		return r.mwndFilterConfig
	}
	return 0x80000000
}

func (r *Runtime) applyNameWaku(m *mwnd, no int32) {
	m.nameWakuNo, m.nameWakuFile, m.nameFilterFile = -1, "", ""
	if tmpl, ok := r.wakuTemplateAt(no); ok {
		m.nameWakuNo, m.nameWakuFile, m.nameFilterFile = no, tmpl.file, tmpl.filterFile
	}
}

func (r *Runtime) SetMwndNamed(stage, index int32, visible bool) {
	if m := r.mwndAt(stage, index); m != nil && m.nameDecorationVisible != visible {
		m.nameDecorationVisible = visible
		r.revision++
	}
}

func (r *Runtime) SetMwndWaitIcon(stage, index int32, page bool, cursor image.Point, elapsed time.Duration) {
	m := r.mwndAt(stage, index)
	if !r.mwndRenderVisible(m) {
		r.ClearMwndWaitIcon()
		return
	}
	tmpl, ok := r.wakuTemplateAt(m.wakuNo)
	if !ok {
		r.ClearMwndWaitIcon()
		return
	}
	no := tmpl.iconNo
	if page {
		no = tmpl.pageIconNo
	}
	if no < 0 || int(no) >= len(r.mwndIcons) || r.mwndIcons[no].file == "" {
		r.ClearMwndWaitIcon()
		return
	}
	icon := r.mwndIcons[no]
	pattern := int32((max(0, elapsed) / icon.speed) % time.Duration(icon.frames))
	prev := r.mwndIcon
	picture := prev.picture
	if prev.icon != no || prev.pattern != pattern || picture == nil {
		picture = r.LoadSystemOverlayImage(icon.file, pattern).picture
	}
	position := image.Pt(int(tmpl.iconPos[0]), int(tmpl.iconPos[1]))
	if tmpl.iconPosType == 1 {
		position = cursor
	} else if tmpl.iconPosType == 0 && picture != nil {
		w, h := r.mwndWindowSize(m)
		if tmpl.iconPosBase&1 != 0 {
			position.X = int(w)-position.X-picture.Width
		}
		if tmpl.iconPosBase&2 != 0 {
			position.Y = int(h)-position.Y-picture.Height
		}
	}
	next := mwndIconState{stage, index, position, no, pattern, picture}
	if prev != next {
		r.mwndIcon = next
		r.revision++
	}
}

func (r *Runtime) ClearMwndWaitIcon() {
	if r.mwndIcon.picture != nil {
		r.revision++
	}
	r.mwndIcon = mwndIconState{}
}

func (r *Runtime) appendMwndDecorations(tree *stageRenderTree, m *mwnd, stage, index, order, layer int32) {
	icon := r.mwndIcon
	if m.nameWakuFile == "" && (icon.picture == nil || icon.stage != stage || icon.window != index) {
		return
	}
	a := r.mwndAnimState(m, time.Now())
	alpha := int32(a.Alpha)
	if alpha == 0 {
		return
	}
	parent := r.mwndWindowParent(m)
	appendPicture := func(p *picture, x, y, layerRep int32, useAnchor bool) {
		if p == nil {
			return
		}
		local := affine{ax: 1, by: 1, tx: float64(x), ty: float64(y)}
		if useAnchor {
			local.tx -= float64(p.CenterX)
			local.ty -= float64(p.CenterY)
		}
		aff := parent.compose(local)
		s := sprite{pic:p, src:image.Rect(0,0,p.Width,p.Height), dstClip:r.bounds,
			ax:aff.ax, ay:aff.ay, bx:aff.bx, by:aff.by, tx:aff.tx, ty:aff.ty, alpha:alpha,
			order:order, layer:clampToI32(int64(layer)+int64(layerRep)), wipeOrder:order, wipeLayer:layer}
		start := len(tree.sprites)
		tree.sprites = append(tree.sprites, s)
		root := tree.addNode(s.order, s.layer, true, start)
		tree.nodes[root].spriteEnd = len(tree.sprites)
		tree.roots = append(tree.roots, root)
	}
	if m.nameWakuNo >= 0 && (m.nameDecorationVisible || m.nameText != "") {
		if m.nameDecorationFile != m.nameWakuFile {
			m.nameDecorationFile = m.nameWakuFile
			m.nameDecorationPic = r.LoadSystemOverlayImage(m.nameWakuFile, 0)
		}
		tmpl := r.MwndTemplate(int(index))
		x, y := tmpl.NameWindowPos[0], tmpl.NameWindowPos[1]
		w := max(1, tmpl.NameWindowSize[0])
		switch tmpl.NameWindowAlign {
		case 1:
			x -= w / 2
		case 2:
			x -= w
		}
		appendPicture(m.nameDecorationPic.picture, x, y, r.mwndRender.wakuLayerRep, true)
	}
	if icon.picture != nil && icon.stage == stage && icon.window == index {
		appendPicture(icon.picture, int32(icon.position.X), int32(icon.position.Y), r.mwndRender.mojiLayerRep+1, false)
	}
}
