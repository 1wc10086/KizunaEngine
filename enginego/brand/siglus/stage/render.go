// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"cmp"
	"image"
	"math"
	"slices"
	"time"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type sprite struct {
	hitOwner *object
	pic      *picture
	// maskPic 非 nil 时本 sprite 乘遮罩（CPU blit 路径；清单路径拒绝）。
	maskPic            *picture
	maskOffX, maskOffY int32
	order, layer       int32
	// wipeOrder/wipeLayer 是整棵对象树的顶层排序器（Rust RenderSprite 的
	// wipe_sorter_*）：WIPE 分区按顶层对象判，子对象不单独被切开。
	wipeOrder, wipeLayer   int32
	src, dstClip           image.Rectangle
	ax, ay, bx, by, tx, ty float64
	alpha, blend           int32
	// alphaTest/opaque 是 OBJECT.ALPHA_TEST/ALPHA_BLEND 的有效渲染状态：
	// alphaTest 丢弃最终 alpha 为 0 的像素；opaque 表示管线无混合（直接
	// 覆盖）。能烘焙的 opaque 已在 collect 时把语义烘进像素并清零这两位，
	// 只剩无法烘焙的（如旋转遮罩）留给位图路径。
	alphaTest, opaque                      bool
	reverse, mono, bright, dark, colorRate int32
	color, colorAdd                        [3]int32
	// 来源对象与逻辑位置（HitButton 回溯用）。
	obj      *object
	stage    int32
	objIndex int32
	// seq 是本 sprite 在本次 flatten 里的全局下标。文字 run 用所属对象组的
	// 首个 seq 对齐同一条流，从而在子树之间也保持精确的 DFS 顺序。
	seq int32
}

// affine 是与既有 sprite 相同的轴对齐/旋转仿射：屏幕点 = A·图片点 + t，
// 其中第一轴 (ax,ay)、第二轴 (bx,by)。
type affine struct {
	ax, ay, bx, by, tx, ty float64
}

// compose 返回 a∘child（child 先变换、再由 a 变换到屏幕）。
func (a affine) compose(child affine) affine {
	return affine{
		ax: a.ax*child.ax + a.bx*child.ay,
		ay: a.ay*child.ax + a.by*child.ay,
		bx: a.ax*child.bx + a.bx*child.by,
		by: a.ay*child.bx + a.by*child.by,
		tx: a.ax*child.tx + a.bx*child.ty + a.tx,
		ty: a.ay*child.tx + a.by*child.ty + a.ty,
	}
}

// objectAffine 计算无父变换时单对象的仿射（矩形 kind=1 时以宽高拉伸 1x1 色块）。
func objectAffine(o *object) affine {
	cx := float64(o.centerX) + float64(o.centerRepX)
	cy := float64(o.centerY) + float64(o.centerRepY)
	x := float64(o.x) + float64(o.repeatOffset(0, o.xRep))
	y := float64(o.y) + float64(o.repeatOffset(1, o.yRep))
	sx, sy := float64(o.scaleX)/1000, float64(o.scaleY)/1000
	switch o.kind {
	case 1, 3:
		// Untextured rectangles and string glyphs rotate around the object
		// pivot but do not subtract that pivot from their screen position.
		x += cx + float64(o.centerRepX)
		y += cy + float64(o.centerRepY)
	case 4, 5:
		// The weather and number backends apply their own local anchors.
	default:
		x += float64(o.centerRepX)
		y += float64(o.centerRepY)
		if o.picture != nil {
			cx += float64(o.picture.CenterX)
			cy += float64(o.picture.CenterY)
		}
	}
	a := scaleRotate2D(sx, sy, o.rotateZ)
	a.tx = x - cx*a.ax - cy*a.bx
	a.ty = y - cx*a.ay - cy*a.by
	if o.kind == 1 {
		// The rect's left/top is in object pixels. Apply that offset before
		// stretching the backing 1×1 texture to the rectangle's size.
		a = a.compose(rectTextureAffine(o))
	}
	return a
}

func scaleRotate2D(sx, sy float64, angleTenths int32) affine {
	sin, cos := 0.0, 1.0
	if angle := angleTenths % 3600; angle != 0 {
		sin, cos = math.Sincos(float64(angle) * math.Pi / 1800)
	}
	return affine{ax: cos * sx, ay: sin * sx, bx: -sin * sy, by: cos * sy}
}

func rectTextureAffine(o *object) affine {
	w, h := o.rectSize()
	return affine{ax: float64(w), by: float64(h), tx: float64(o.rect[0]), ty: float64(o.rect[1])}
}

// childObjectSpace mirrors build_parent_render_state: CHILD coordinates use
// the script scale and CENTER_REP, independent of the parent's texture trim,
// CENTER, GAN frame, and rectangle size.
func childObjectSpace(o *object) affine {
	a := scaleRotate2D(float64(o.scaleX)/1000, float64(o.scaleY)/1000, o.rotateZ)
	rx, ry := float64(o.centerRepX), float64(o.centerRepY)
	a.tx = float64(o.x) + float64(o.repeatOffset(0, o.xRep)) + rx - rx*a.ax - ry*a.bx
	a.ty = float64(o.y) + float64(o.repeatOffset(1, o.yRep)) + ry - rx*a.ay - ry*a.by
	return a
}

// 3D object placement (render_math.rs transform_local_point /
// transform_billboard_point / project_point): objects with a WORLD
// assigned, billboards (kind=7), or any X/Y-rotation, scaleZ, centerZ or
// nonzero z are transformed in world space and projected through the
// WORLD camera; the resulting quad is fitted to the 2D affine the sprite
// pipeline uses (exact without a camera, perspective-approximate with
// one — keystone is lost, as with every affine sprite here). Mesh
// objects (kind=6) keep the legacy affine because rasterizeMesh bakes
// the full 3D transform into the picture and pre-inverts scale/rotateZ.
// The common case (world=-1, no 3D props, not a billboard) uses
// objectAffine. ok=false means the quad is culled
// (behind the near plane or back-facing with culling on).
func (r *Runtime) objectAffine3D(o *object, stage int32) (affine, bool) {
	if o == nil {
		return affine{}, false
	}
	if o.kind == 6 {
		return objectAffine(o), true
	}
	world := r.worldAt(stage, o.world)
	hasWorld := o.world >= 0 && world != nil
	billboard := o.kind == 7
	z := int64(o.z) + o.repeatOffset(2, o.zRep)
	has3D := o.rotateX != 0 || o.rotateY != 0 || o.scaleZ != 1000 ||
		o.centerZ+o.centerRepZ != 0 || z != 0
	if !hasWorld && !billboard && !has3D {
		return objectAffine(o), true
	}
	var cx, cy float64
	if o.picture != nil {
		cx = float64(o.centerX+o.centerRepX) + float64(o.picture.CenterX)
		cy = float64(o.centerY+o.centerRepY) + float64(o.picture.CenterY)
	} else {
		cx = float64(o.centerX + o.centerRepX)
		cy = float64(o.centerY + o.centerRepY)
	}
	cz := float64(o.centerZ + o.centerRepZ)
	sx, sy, sz := float64(o.scaleX)/1000, float64(o.scaleY)/1000, float64(o.scaleZ)/1000
	localW, localH := 1.0, 1.0
	if o.kind == 1 {
		// Rect angles stretch the 1x1 solid: local units are rect pixels
		// and the scale folds the rect size in, exactly like legacy.
		w, h := o.rectSize()
		localW, localH = float64(w), float64(h)
		sx *= localW
		sy *= localH
	} else if o.picture != nil {
		localW, localH = float64(o.picture.Width), float64(o.picture.Height)
	}
	X := float64(int64(o.x) + o.repeatOffset(0, o.xRep))
	Y := float64(int64(o.y) + o.repeatOffset(1, o.yRep))
	Z := float64(z)
	// WORLD mode==0 (2.5D rescale in Rust apply_world_to_sprite) has no
	// dispatch path in Go (worldState.mode is only ever 1 or snapshot-
	// restored), so the mode-1 camera path below is unconditional.
	var basis cameraBasis
	camOn := false
	angDeg := 45.0
	if hasWorld {
		basis, angDeg, _ = r.worldCamera(stage, o.world)
		camOn = true
	} else if billboard {
		// CREATE_BILLBOARD enables the camera in Rust even without a
		// WORLD (stage.rs kind=7): default eye/target/up/45deg apply.
		basis = defaultCameraBasis()
		camOn = true
	}
	winW, winH := float64(r.bounds.Dx()), float64(r.bounds.Dy())
	rotZ := float64(o.rotateZ) * math.Pi / 1800
	rotX := float64(o.rotateX) * math.Pi / 1800
	rotY := float64(o.rotateY) * math.Pi / 1800
	transform := func(px, py float64) [3]float64 {
		if billboard {
			lx := (px - cx) * sx
			ly := -(py - cy) * sy // texture Y down, world Y up
			s, c := math.Sincos(rotZ)
			rx, ry := lx*c-ly*s, lx*s+ly*c
			anchor := [3]float64{X, Y, Z + cz}
			return camAdd(anchor, camAdd(
				[3]float64{basis.right[0] * rx, basis.right[1] * rx, basis.right[2] * rx},
				[3]float64{basis.up[0] * ry, basis.up[1] * ry, basis.up[2] * ry}))
		}
		v := [3]float64{(px - cx) * sx, (py - cy) * sy, -cz * sz}
		v = rotZ3(v, rotZ)
		v = rotX3(v, rotX)
		v = rotY3(v, rotY)
		return [3]float64{v[0] + X, v[1] + Y, v[2] + Z + cz}
	}
	project := func(px, py float64) (float64, float64, bool) {
		p := transform(px, py)
		if !camOn {
			return p[0], p[1], true
		}
		x, y, _, ok := projectPoint(basis, angDeg, winW, winH, p)
		return x, y, ok
	}
	x0, y0, ok0 := project(0, 0)
	x1, y1, ok1 := project(localW, 0)
	x2, y2, ok2 := project(0, localH)
	_, _, ok3 := project(localW, localH)
	if !ok0 || !ok1 || !ok2 || !ok3 {
		return affine{}, false
	}
	if o.culling != 0 {
		area := (x1-x0)*(y2-y0) - (y1-y0)*(x2-x0)
		if area <= 0 {
			return affine{}, false
		}
	}
	if localW == 0 {
		localW = 1
	}
	if localH == 0 {
		localH = 1
	}
	return affine{
		ax: (x1 - x0) / localW, ay: (y1 - y0) / localW,
		bx: (x2 - x0) / localH, by: (y2 - y0) / localH,
		tx: x0, ty: y0,
	}, true
}

// rotZ3/rotX3/rotY3 are render_math.rs rotate_z/x/y (roll, pitch, yaw
// application order in objectAffine3D).
func rotZ3(v [3]float64, a float64) [3]float64 {
	if a == 0 {
		return v
	}
	s, c := math.Sincos(a)
	return [3]float64{v[0]*c - v[1]*s, v[0]*s + v[1]*c, v[2]}
}
func rotX3(v [3]float64, a float64) [3]float64 {
	if a == 0 {
		return v
	}
	s, c := math.Sincos(a)
	return [3]float64{v[0], v[1]*c - v[2]*s, v[1]*s + v[2]*c}
}
func rotY3(v [3]float64, a float64) [3]float64 {
	if a == 0 {
		return v
	}
	s, c := math.Sincos(a)
	return [3]float64{v[0]*c + v[2]*s, v[1], -v[0]*s + v[2]*c}
}

func makeSprite(o *object, p *picture, aff affine, alpha int32, clip image.Rectangle, stage, objIndex int32) (sprite, bool) {
	if o == nil || p == nil || o.scaleX == 0 || o.scaleY == 0 {
		return sprite{}, false
	}
	if alpha == 0 {
		return sprite{}, false
	}
	s := sprite{
		pic: p, order: o.order, layer: o.layer,
		src: image.Rect(0, 0, p.Width, p.Height), dstClip: clip,
		ax: aff.ax, ay: aff.ay, bx: aff.bx, by: aff.by, tx: aff.tx, ty: aff.ty,
		alpha: alpha, blend: min(4, max(0, o.blend)),
		reverse: clampByte(o.reverse), mono: clampByte(o.mono),
		bright: clampByte(o.bright), dark: clampByte(o.dark),
		colorRate: clampByte(o.colorRate),
		color:     o.color, colorAdd: o.colorAdd,
		obj: o, stage: stage, objIndex: objIndex,
	}
	cx := float64(o.centerX) + float64(o.centerRepX) + float64(p.CenterX)
	cy := float64(o.centerY) + float64(o.centerRepY) + float64(p.CenterY)
	if srcClip := o.sourceClip; srcClip[0] != 0 {
		// Source clipping uses coordinates relative to the texture anchor.
		src := image.Rectangle{
			Min: image.Pt(int(float64(srcClip[1])+cx), int(float64(srcClip[2])+cy)),
			Max: image.Pt(int(float64(srcClip[3])+cx), int(float64(srcClip[4])+cy)),
		}
		s.src = s.src.Intersect(src)
	}
	if dstClipEntry := o.clip; dstClipEntry[0] != 0 {
		dst := image.Rectangle{Min: image.Pt(int(dstClipEntry[1]), int(dstClipEntry[2])), Max: image.Pt(int(dstClipEntry[3]), int(dstClipEntry[4]))}
		s.dstClip = s.dstClip.Intersect(dst)
	}
	if s.src.Empty() || s.dstClip.Empty() {
		return sprite{}, false
	}
	return s, true
}

func objectSprite(o *object, screen image.Rectangle) (sprite, bool) {
	if o == nil || o.disp == 0 {
		return sprite{}, false
	}
	alpha := clampByte(o.transparency) * o.repeatAlpha() / 255
	return makeSprite(o, o.picture, objectAffine(o), alpha, screen, 0, 0)
}

// collectObjectNodes recursively collects one OBJECT subtree as render nodes
// (Rust append_object_tree_nodes). Each node carries the accumulated
// (order, layer) sorter of its object; siblings are sorted at flatten time
// when the parent keeps the DEFAULT child sort. wipeOrder/wipeLayer are the
// root sorter used by WIPE partitioning and never change inside a subtree.
//
// Children inherit the logical object transform. The parent's texture
// geometry and per-frame sprite offsets only affect its own draw.
func (r *Runtime) collectObjectNodes(tree *stageRenderTree, o *object, stage, rootIdx int32, parent affine, hasParent bool, parentAlpha int32, parentTone int32, parentMask int32, parentEffects spriteEffects, parentOrder, parentLayer int64, wipeOrder, wipeLayer int32, clip image.Rectangle, hit buttonHitContext) []int32 {
	if o == nil || o.disp == 0 || !r.buttonModeVisible(o) {
		return nil
	}
	// One group per object visit: the sprite stream records its DFS ordinal
	// and the text stream reuses the same key through the owner pointer.
	group := tree.newGroup(o)
	if hit.enabled && buttonRegistered(o) {
		hit.owner = o
	}
	// Hover uses the same sorter and transforms, but a sprite with no hit
	// owner cannot win the search. Avoid decoding, baking and rasterizing it
	// a second time during input; its children can still register as buttons.
	collectSprites := tree.text == nil && (!hit.enabled || (hit.owner != nil && o.clickDisable == 0))
	if collectSprites {
		r.refreshEmote(o)
	}
	local, ok3d := r.objectAffine3D(o, stage)
	if !ok3d {
		// Camera-culled: whole subtree is behind the near plane. Keep the
		// group's empty node so both traversals count it identically (no text
		// exists for a culled object, so its position is irrelevant).
		return tree.finishGroup(nil, group, 0, 0)
	}
	aff := local
	if hasParent {
		aff = parent.compose(local)
	}
	alpha := clampByte(o.transparency) * o.repeatAlpha() / 255 * parentAlpha / 255
	fx := effectsOf(o)
	if hasParent {
		fx.compose(parentEffects)
	}
	childClip := clip
	if c := o.clip; c[0] != 0 {
		dstRect := image.Rectangle{Min: image.Pt(int(c[1]), int(c[2])), Max: image.Pt(int(c[3]), int(c[4]))}
		childClip = childClip.Intersect(dstRect)
	}
	picture, spriteAffine, spriteAlpha := o.picture, aff, alpha
	// Input follows the object's base cut, as in the reference button
	// manager. GAN and BUTTON.ACTION offsets are presentation effects.
	if frame := o.gan.frame(&r.ganClock); !hit.enabled && frame != nil {
		spriteAffine.tx += float64(frame.X)
		spriteAffine.ty += float64(frame.Y)
		spriteAlpha = spriteAlpha * int32(frame.Alpha) / 255
		if collectSprites && frame.Pattern != 0 && o.album != nil {
			pattern := int32(min(int64(math.MaxInt32), max(0, int64(o.pattern)+int64(frame.Pattern))))
			if replacement, err := r.store.frame(o.album, pattern); err == nil {
				picture = replacement
			}
		}
	}
	// 色调曲线与逐像素效果在 GAN 换图之后、合成之前烘焙进派生纹理（原版
	// shader 对最终纹理采样后做 LUT+效果链）；子对象未设曲线号时继承父级
	// （render_plan 的 sprite 合并语义）。派生图带独立纹理 id，两条呈现
	// 路径（清单/位图）共用同一结果，DrawList 不再因效果整帧回退。
	tone := o.toneNo
	if tone < 0 {
		tone = parentTone
	}
	effMask := o.maskNo
	if effMask < 0 {
		effMask = parentMask
	}
	// 普通 OBJECT 按钮的 5 状态动作模板（BUTTON.ACTION）：换 cut、位移、
	// 透明度与明暗（见 button_visual.go）。在烘焙前换图，色调/效果链仍作用
	// 在按钮当前帧上；明暗作为 sprite 级修正叠加上去。
	var btnVis *buttonVisual
	if bv, ok := r.buttonSpriteVisual(o, stage); !hit.enabled && ok {
		b := bv
		btnVis = &b
		if tree.text == nil && o.album != nil && (b.patNo != o.pattern || picture != o.picture) {
			if frame, err := r.store.frame(o.album, b.patNo); err == nil {
				// BUTTON.ACTION replaces the texture anchor along with the
				// cut. Different trimmed widths must keep the same script
				// position, even on mirrored or scaled buttons.
				if base := o.picture; base != nil {
					dx := float64(base.CenterX) - float64(frame.CenterX)
					dy := float64(base.CenterY) - float64(frame.CenterY)
					spriteAffine.tx += spriteAffine.ax*dx + spriteAffine.bx*dy
					spriteAffine.ty += spriteAffine.ay*dx + spriteAffine.by*dy
				}
				picture = frame
			}
		}
		spriteAffine.tx += float64(b.repX)
		spriteAffine.ty += float64(b.repY)
		spriteAlpha = spriteAlpha * b.repTR / 255
	}
	totalOrder := satAdd64(parentOrder, int64(o.order))
	totalLayer := satAdd64(parentLayer, int64(o.layer))
	order, layer := clampToI32(totalOrder), clampToI32(totalLayer)
	start := len(tree.sprites)
	if collectSprites {
		switch o.kind {
		case 4:
			tree.sprites = r.appendWeatherSprites(tree.sprites, o, spriteAffine, spriteAlpha, clip, stage, rootIdx, order, layer, wipeOrder, wipeLayer, tone, effMask, fx)
		case 5:
			tree.sprites = r.appendNumberSprites(tree.sprites, o, spriteAffine, spriteAlpha, clip, stage, rootIdx, order, layer, wipeOrder, wipeLayer, tone, effMask, fx)
		default:
			tree.sprites = r.appendObjectSprite(tree.sprites, o, picture, spriteAffine, spriteAlpha, clip, stage, rootIdx, order, layer, wipeOrder, wipeLayer, tone, effMask, fx, btnVis)
		}
	}
	ownEnd := len(tree.sprites)
	if hit.enabled {
		for i := start; i < ownEnd; i++ {
			tree.sprites[i].hitOwner = hit.owner
		}
	}
	// The sprite sorter is the accumulated node sorter (Rust rs.set_sorter);
	// capture's until-range compares against it. WIPE keeps the root sorter.
	for i := start; i < ownEnd; i++ {
		tree.sprites[i].order, tree.sprites[i].layer = order, layer
	}

	// STRING/NUMBER/WEATHER attach CHILD to a new dummy, which always
	// has DEFAULT sorting regardless of the owning object's mode.
	childSort := o.childSort
	if o.kind >= 3 && o.kind <= 5 {
		childSort = 0
	}
	var childNodes []int32
	childParent := childObjectSpace(o)
	if hasParent {
		childParent = parent.compose(childParent)
	}
	for _, child := range objectTreeChildren(o, childSort) {
		childNodes = append(childNodes, r.collectObjectNodes(tree, child, stage, rootIdx, childParent, true, alpha, tone, effMask, fx, totalOrder, totalLayer, wipeOrder, wipeLayer, childClip, hit)...)
	}

	switch {
	case o.kind >= 3 && o.kind <= 5:
		// STRING/NUMBER/WEATHER: every own sprite is a separate sibling node;
		// the CHILD tree is wrapped in a dummy node that always sorts its
		// children (Rust 3..=5 arm). Collapsing them into one group would let
		// the dummy's children cross unrelated top-level objects incorrectly.
		var out []int32
		if tree.text != nil && o.kind == 3 && spriteAlpha != 0 && !childClip.Empty() && o.text != "" {
			idx := tree.addGroupNode(group, order, layer, true, start)
			tree.text.byNode[idx] = TextNode{
				Surface:    textSurfaceOf(o, spriteAffine, spriteAlpha),
				Excall:     tree.text.excall,
				Sorter:     Sorter{Order: order, Layer: layer},
				WipeSorter: Sorter{Order: wipeOrder, Layer: wipeLayer},
				owner:      o,
			}
			out = append(out, idx)
		}
		for i := start; i < ownEnd; i++ {
			idx := tree.addGroupNode(group, order, layer, true, i)
			tree.nodes[idx].spriteEnd = i + 1
			out = append(out, idx)
		}
		if len(childNodes) > 0 {
			idx := tree.addGroupNode(group, order, layer, true, ownEnd)
			tree.nodes[idx].children = append(tree.nodes[idx].children, childNodes...)
			out = append(out, idx)
		}
		return tree.finishGroup(out, group, order, layer)
	case o.kind == 0:
		// TYPE_NONE contributes only a dummy node (Rust 0 arm). Its own
		// sprites are never emitted; the node is kept even when empty so the
		// object-group ordinal exists in both traversals.
		idx := tree.addGroupNode(group, order, layer, childSort == 0, ownEnd)
		tree.nodes[idx].children = append(tree.nodes[idx].children, childNodes...)
		return []int32{idx}
	default:
		idx := tree.addGroupNode(group, order, layer, childSort == 0, start)
		tree.nodes[idx].spriteEnd = ownEnd
		tree.nodes[idx].children = append(tree.nodes[idx].children, childNodes...)
		return []int32{idx}
	}
}

func objectTreeChildren(o *object, mode int32) []*object {
	if mode < 2 || mode > 8 {
		return o.children
	}
	if mode >= 3 && o.kind != 0 {
		// The native X/Y/Z modes are only defined on TYPE_NONE.
		return nil
	}
	children := make([]*object, 0, len(o.children))
	for _, child := range o.children {
		if child != nil && child.disp != 0 {
			children = append(children, child)
		}
	}
	if mode == 2 {
		slices.SortStableFunc(children, func(a, b *object) int {
			return cmp.Compare(objectSortTexture(a), objectSortTexture(b))
		})
		return children
	}
	axis := int((mode - 3) / 2)
	direction := 1 - 2*int((mode-3)%2)
	slices.SortStableFunc(children, func(a, b *object) int {
		return direction * cmp.Compare(a.objectSortAxis(axis), b.objectSortAxis(axis))
	})
	return children
}

func objectSortTexture(o *object) uint32 {
	// Untextured sprites compare before bound textures. Use the source
	// picture, not a per-frame baked mask or color-effect derivative.
	if o.picture == nil || o.kind == 0 || o.kind == 1 {
		return 0
	}
	return o.picture.id
}

func (r *Runtime) appendObjectSprite(dst []sprite, o *object, picture *picture, spriteAffine affine, spriteAlpha int32, clip image.Rectangle, stage, rootIdx, sorterOrder, sorterLayer, rootOrder, rootLayer, tone, effMask int32, fx spriteEffects, btnVis *buttonVisual) []sprite {
	if picture == nil || spriteAlpha == 0 {
		return dst
	}
	// 帧效果（顺序与 Rust apply_stage_render_effects 一致）：SCREEN 效果 →
	// SCREEN 震屏 → 本 stage 效果 → 本 stage 震屏 → SHAKE 平移。范围按
	// sprite 的累积排序器键 (sorterOrder,sorterLayer)：Rust 在整棵树拍平后按
	// rs.sorter_order/layer 过滤，子对象含父级与 EXCALL.ORDER 偏移，不是对象
	// 自身的 ORDER/LAYER。效果先并进 fx 再烘焙（与对象自身效果同链），
	// 震屏/抖动改仿射。
	applyEffectList(&fx, &spriteAffine, sorterOrder, sorterLayer, r.frameFx.ScreenEffects)
	pivotX := float64(o.centerX+o.centerRepX) + float64(picture.CenterX)
	pivotY := float64(o.centerY+o.centerRepY) + float64(picture.CenterY)
	applyQuakeList(&spriteAffine, sorterOrder, r.frameFx.ScreenQuakes, pivotX, pivotY)
	applyEffectList(&fx, &spriteAffine, sorterOrder, sorterLayer, r.stageFxCache[stage])
	applyQuakeList(&spriteAffine, sorterOrder, r.stageQuakeCache[stage], pivotX, pivotY)
	spriteAffine.tx += float64(r.frameFx.ShakeX)
	spriteAffine.ty += float64(r.frameFx.ShakeY)
	if btnVis != nil {
		// A hover highlight is part of the sprite color chain. Baking it
		// here avoids sending the entire frame through the CPU compositor.
		fx.bright = clampByte(fx.bright + btnVis.repBright)
		fx.dark = clampByte(fx.dark + btnVis.repDark)
	}
	// WORLD mono folds into the object mono (Rust apply_world_to_sprite).
	if w := r.worldAt(stage, o.world); w != nil && w.mono != 0 {
		parentMono := clampByte(w.mono)
		fx.mono = 255 - (255-clampByte(fx.mono))*(255-parentMono)/255
	}
	// 遮罩继承：自身 MASK_NO=-1 时继承父级有效号；任意显式值（包括无效
	// 下标或未命名遮罩）阻断继承（Rust apply_object_masks_recursive）。
	// Resolved before baking so an axis-aligned masked sprite can bake
	// the mask multiply into its derived picture (see bake.go) and go
	// through DrawList; rotated/skewed masked sprites keep maskPic and
	// fall back to the bitmap blit, which samples the mask in screen
	// space correctly.
	var bakeOpts bakeOpts
	maskedBake := false
	if effMask >= 0 {
		if b, bound := r.maskBindings[effMask]; bound && b.pic != nil && len(b.pic.Pixels) > 0 &&
			spriteAffine.ay == 0 && spriteAffine.bx == 0 {
			bakeOpts.mask, bakeOpts.maskOffX, bakeOpts.maskOffY = b.pic, b.x, b.y
			bakeOpts.maskAffine = true
			bakeOpts.ax, bakeOpts.by = spriteAffine.ax, spriteAffine.by
			bakeOpts.tx, bakeOpts.ty = spriteAffine.tx, spriteAffine.ty
			maskedBake = true
		}
	}
	if fog := r.fogForObject(o, stage); fog.has {
		bakeOpts.fog = &fogBake{
			tex: fog.tex, scrollX: fog.scrollX, factor: fog.factor, color: fog.color,
			aff: spriteAffine, viewW: r.bounds.Dx(), viewH: r.bounds.Dy(),
		}
	}
	// OBJECT.ALPHA_TEST/ALPHA_BLEND: an effectively opaque draw is baked with
	// a forced alpha channel (see alpha.go); otherwise only alpha_test
	// remains, which is a no-op for blended output and stays on the sprite.
	alphaTest, opaque := r.applyAlphaRenderState(o, spriteAlpha, tone, effMask, &bakeOpts)
	baked := false
	if tone >= 0 || fx.any() || maskedBake || bakeOpts.fog != nil || bakeOpts.alphaMode != bakeAlphaKeep {
		if derived := r.bakePictureOpts(picture, tone, fx, bakeOpts); derived != picture {
			picture, baked = derived, true
		}
	}
	if item, ok := makeSprite(o, picture, spriteAffine, spriteAlpha, clip, stage, rootIdx); ok {
		item.wipeOrder, item.wipeLayer = rootOrder, rootLayer
		item.alphaTest = alphaTest && !baked
		item.opaque = opaque && !baked
		if opaque {
			// BlendState::NONE ignores the object blend mode.
			item.blend = 0
		}
		if !maskedBake && effMask >= 0 {
			if b, bound := r.maskBindings[effMask]; bound && b.pic != nil {
				item.maskPic, item.maskOffX, item.maskOffY = b.pic, b.x, b.y
			}
		}
		if baked {
			// 效果已进像素，sprite 不再重复执行（blit 与清单都只画派生图）。
			item.mono, item.reverse, item.bright, item.dark, item.colorRate = 0, 0, 0, 0, 0
			item.color, item.colorAdd = [3]int32{}, [3]int32{}
		} else {
			item.mono, item.reverse, item.bright, item.dark = fx.mono, fx.reverse, fx.bright, fx.dark
			item.colorRate, item.color, item.colorAdd = fx.colorRate, fx.color, fx.colorAdd
		}
		dst = append(dst, item)
	}
	return dst
}

// mwndWindowParent 是 MWND 内嵌对象的父级仿射（窗口原点 + 窗口 scale/rotate）。
// Rust 的 mwnd_parent_render_state_at 基态只有窗口位置，窗口开闭动画的
// UI 状态（mwnd_anim_parent_from_ui_state）再在外层 compose 缩放/旋转；
// Go 没有该 UI 状态，但窗口对象本身经 SET_SCALE/SET_ROTATE 委托后持有
// scale/rotateZ，这里把它们传播进内嵌列表（绕窗口中心 c：
// screen(p) = winPos + A·(p−c)）。identity 时早退，常见情形与旧的纯
// 平移逐位一致。内嵌父级在 Rust 恒 world=-1（2D），故只用 2D scale/rotZ。
// 打开/关闭动画的窗口变换（平移/缩放/旋转）在最外层 compose，窗口内的
// 按钮/脸/子对象与文字快照因此随窗口一起动。
func (r *Runtime) mwndWindowParent(m *mwnd) affine {
	x, y := m.object.x, m.object.y
	if m.hasWindowPos {
		x, y = m.windowPos[0], m.windowPos[1]
	}
	o := &m.object
	var base affine
	if o.scaleX == 1000 && o.scaleY == 1000 && o.rotateZ == 0 {
		base = affine{ax: 1, by: 1, tx: float64(x), ty: float64(y)}
	} else {
		b := objectAffine(o)
		var cx, cy float64
		if o.picture != nil {
			cx = float64(o.centerX+o.centerRepX) + float64(o.picture.CenterX)
			cy = float64(o.centerY+o.centerRepY) + float64(o.picture.CenterY)
		} else {
			cx = float64(o.centerX + o.centerRepX)
			cy = float64(o.centerY + o.centerRepY)
		}
		base = affine{
			ax: b.ax, ay: b.ay, bx: b.bx, by: b.by,
			tx: float64(x) - (b.ax*cx + b.bx*cy),
			ty: float64(y) - (b.ay*cx + b.by*cy),
		}
	}
	if m.animActive {
		now := time.Now()
		winW, winH := r.mwndWindowSize(m)
		if winW <= 0 || winH <= 0 {
			winW, winH = int32(r.bounds.Dx()), int32(r.bounds.Dy())
		}
		anim := r.currentWindowAnim(m, x, y, winW, winH,
			int32(r.bounds.Dx()), int32(r.bounds.Dy()), now)
		if anim.Active {
			base = anim.mwndAnimAffine().compose(base)
		}
	}
	return base
}

func (r *Runtime) mwndWindowSize(m *mwnd) (int32, int32) {
	if m.hasWindowSize {
		return m.windowSize[0], m.windowSize[1]
	}
	w, h := m.object.pictureSize(m.object.pattern)
	return int32(w), int32(h)
}

// mwndButtonParent 复刻 Rust mwnd_button_parent_render_state 的 pos_base
// 四象限规则：0=左上直加、1=右上 (W-x,y)、2=左下 (x,H-y)、3=右下。
func (r *Runtime) mwndButtonParent(m *mwnd, btnIdx int) affine {
	p := r.mwndWindowParent(m)
	if btnIdx < 0 || btnIdx >= len(m.btnLayout) {
		return p
	}
	posBase, x, y := m.btnLayout[btnIdx][0], m.btnLayout[btnIdx][1], m.btnLayout[btnIdx][2]
	winW, winH := r.mwndWindowSize(m)
	var lx, ly int32
	switch posBase {
	case 1:
		lx, ly = winW-x, y
	case 2:
		lx, ly = x, winH-y
	case 3:
		lx, ly = winW-x, winH-y
	default:
		lx, ly = x, y
	}
	// Layout offsets live in window-local space: run them through the
	// parent 2x2 so a scaled/rotated window carries its buttons along
	// (identity parent reduces to the old plain addition).
	p.tx += p.ax*float64(lx) + p.bx*float64(ly)
	p.ty += p.ay*float64(lx) + p.by*float64(ly)
	return p
}

func (r *Runtime) mwndFaceParent(m *mwnd, faceIdx int) affine {
	p := r.mwndWindowParent(m)
	if faceIdx >= 0 && faceIdx < len(m.tmplFacePos) {
		lx, ly := float64(m.tmplFacePos[faceIdx][0]), float64(m.tmplFacePos[faceIdx][1])
		p.tx += p.ax*lx + p.bx*ly
		p.ty += p.ay*lx + p.by*ly
	}
	return p
}

// mwndFilterSprite projects the textured filter at its intrinsic cut size.
// The picture is cached on the mwnd struct so collect() (per revision)
// does not re-resolve the file every time.
func (r *Runtime) mwndFilterSprite(m *mwnd, stage, idx int32) (sprite, bool) {
	tmpl, templated := r.wakuTemplateAt(m.wakuNo)
	if m.filterFile == "" && (!templated || m.wakuNo < 0) {
		return sprite{}, false
	}
	if m.filterPicFile != m.filterFile {
		m.filterPicFile = m.filterFile
		m.filterPic = r.LoadSystemOverlayImage(m.filterFile, 0).picture
	}
	pic := m.filterPic
	local := affine{ax: 1, by: 1}
	if pic != nil {
		local.tx, local.ty = -float64(pic.CenterX), -float64(pic.CenterY)
	}
	if templated {
		local.tx += float64(tmpl.filterMargin[0])
		local.ty += float64(tmpl.filterMargin[1])
		if pic == nil {
			w, h := r.mwndWindowSize(m)
			local.ax = float64(w-tmpl.filterMargin[0]-tmpl.filterMargin[2])
			local.by = float64(h-tmpl.filterMargin[1]-tmpl.filterMargin[3])
			if local.ax <= 0 || local.by <= 0 {
				return sprite{}, false
			}
			pic = r.solidPicture(int32(tmpl.filterColor | 0xff000000))
		}
	}
	if pic == nil || pic.Width <= 0 || pic.Height <= 0 {
		return sprite{}, false
	}
	aff := r.mwndWindowParent(m).compose(local)
	alpha := clampByte(m.object.transparency) * m.object.repeatAlpha() / 255
	if anim := r.mwndAnimState(m, time.Now()); anim.Active && anim.Alpha < 255 {
		alpha = alpha * int32(anim.Alpha) / 255
	}
	var filterRGB [3]int32
	if templated {
		config := r.mwndFilterARGB()
		if tmpl.filterConfigTR {
			alpha = alpha * int32(config>>24) / 255
		} else if m.filterPic == nil {
			alpha = alpha * int32(tmpl.filterColor>>24) / 255
		}
		if tmpl.filterConfigColor {
			filterRGB = [3]int32{int32(config>>16 & 255), int32(config>>8 & 255), int32(config & 255)}
		}
	}
	if filterRGB != ([3]int32{}) {
		pic = r.bakePicture(pic, -1, spriteEffects{colorAdd: filterRGB})
	}
	s, ok := makeSprite(&m.object, pic, aff, alpha, r.bounds, stage, idx)
	if !ok {
		return sprite{}, false
	}
	// The filter is a MWND UI sprite: its draw sorter is the window sorter
	// plus FILTER_LAYER_REP, while WIPE selection uses the unmodified window
	// sorter (Rust mwnd_base_sorter_for_ui_layer).
	s.order = clampToI32(int64(m.object.order))
	s.layer = clampToI32(satAdd64(int64(m.object.layer), int64(r.mwndRender.filterLayerRep)))
	s.wipeOrder, s.wipeLayer = clampToI32(int64(m.object.order)), clampToI32(int64(m.object.layer))
	s.blend = 0
	return s, true
}

// collect projects a single stage using the same root sort as the joint
// EXCALL projection so allocating an empty stage cannot reorder the frame.
func (r *Runtime) collect(dst []sprite, stage int) []sprite {
	return r.collectStage(dst, stage, buttonHitContext{})
}

type buttonHitContext struct {
	enabled bool
	owner   *object
}

func (r *Runtime) collectStage(dst []sprite, stage int, hit buttonHitContext) []sprite {
	r.collectStageNodes(&r.renderTree, stage, 0, hit)
	return r.renderTree.flatten(dst)
}

// renderNode mirrors Rust SiglusRenderNode (runtime/mod.rs): one sorter key,
// a contiguous span of sprites and child nodes. flatten emits the node's own
// sprites first, then sorts its immediate children by (order, layer) when
// sortChildren is set and recurses; subtrees therefore stay contiguous and a
// descendant can never cross an unrelated top-level node.
type renderNode struct {
	order, layer int32
	spriteStart  int
	spriteEnd    int
	sortChildren bool
	children     []int32
	// group 是产生该节点的对象访问序号（见 stageRenderTree.newGroup）。
	// 同一对象的多个节点（字形 sprite、文本节点、子级 dummy）共享它。
	group int32
}

// stageRenderTree is the reusable node arena for one projection. nodes keep
// their children capacity across frames (used is reset instead of the slice
// length), so steady-state collection does not allocate per node.
type stageRenderTree struct {
	nodes           []renderNode
	roots           []int32
	sprites         []sprite
	used            int
	text            *textNodeCollector
	windowTextRoots []int32

	// 对象组对齐（见 flatten）：每个对象访问分到一个组，flatten 时记录该组
	// 首个 sprite 的全局下标。文字节点带所属对象指针，会话据此拿到同一个
	// 下标，于是文字与图片可以在子树之间精确合并，而不只是比较数值排序器。
	groups       int32
	groupOwner   []*object
	groupOrdinal []int32
	groupDrawn   []bool
	ordinals     map[*object]int32
	ordinalDrawn map[*object]bool
}

// newGroup starts one object group. Ids follow the collection order (identical
// in the sprite and text traversals), while the ordinal is assigned at flatten
// time in real DFS order.
func (t *stageRenderTree) newGroup(owner *object) int32 {
	g := t.groups
	t.groups++
	if int(g) < len(t.groupOwner) {
		t.groupOwner[g] = owner
		t.groupOrdinal[g] = -1
		t.groupDrawn[g] = false
	} else {
		t.groupOwner = append(t.groupOwner, owner)
		t.groupOrdinal = append(t.groupOrdinal, -1)
		t.groupDrawn = append(t.groupDrawn, false)
	}
	return g
}

// addGroupNode is addNode tagged with the owning object group.
func (t *stageRenderTree) addGroupNode(group, order, layer int32, sortChildren bool, start int) int32 {
	idx := t.addNode(order, layer, sortChildren, start)
	t.nodes[idx].group = group
	return idx
}

// finishGroup guarantees at least one node per object group. Without it a
// group that emits no sprite and has no children would vanish from flatten,
// and the text side (which creates a node for its text) would then disagree
// about that group's ordinal. order/layer are the group's real sorter so the
// placeholder is visited at the same DFS position as the text node it stands
// for.
func (t *stageRenderTree) finishGroup(out []int32, group, order, layer int32) []int32 {
	if len(out) != 0 {
		return out
	}
	return append(out, t.addGroupNode(group, order, layer, true, 0))
}

// adoptTextOrdinals copies the last front flatten's group ordinals into r so
// CollectTextNodes can attach them to text nodes by owner object.
func (r *Runtime) adoptTextOrdinals(t *stageRenderTree) {
	if r.textOrdinal == nil {
		r.textOrdinal = make(map[*object]int32, len(t.ordinals))
		r.textOrdinalDrawn = make(map[*object]bool, len(t.ordinals))
	}
	clear(r.textOrdinal)
	clear(r.textOrdinalDrawn)
	for o, seq := range t.ordinals {
		r.textOrdinal[o] = seq
		r.textOrdinalDrawn[o] = t.ordinalDrawn[o]
	}
}

func (t *stageRenderTree) addNode(order, layer int32, sortChildren bool, start int) int32 {
	idx := t.used
	if idx == len(t.nodes) {
		t.nodes = append(t.nodes, renderNode{})
	}
	n := &t.nodes[idx]
	keep := n.children[:0]
	*n = renderNode{
		order: order, layer: layer, sortChildren: sortChildren,
		spriteStart: start, spriteEnd: start, children: keep, group: -1,
	}
	t.used++
	return int32(idx)
}

func (t *stageRenderTree) flatten(dst []sprite) []sprite {
	clear(dst)
	dst = dst[:0]
	if t.ordinals == nil {
		t.ordinals = make(map[*object]int32)
		t.ordinalDrawn = make(map[*object]bool)
	}
	clear(t.ordinals)
	clear(t.ordinalDrawn)
	sortNodes := func(ids []int32) {
		slices.SortStableFunc(ids, func(a, b int32) int {
			na, nb := &t.nodes[a], &t.nodes[b]
			return CompareSorter(
				Sorter{Order: na.order, Layer: na.layer},
				Sorter{Order: nb.order, Layer: nb.layer},
			)
		})
	}
	var visit func(idx int32)
	visit = func(idx int32) {
		n := &t.nodes[idx]
		// First visit of an object group records where its sprites start in
		// the DFS stream; text of that object uses the same ordinal.
		if n.group >= 0 && t.groupOrdinal[n.group] < 0 {
			t.groupOrdinal[n.group] = int32(len(dst))
		}
		if n.group >= 0 && n.spriteEnd > n.spriteStart {
			t.groupDrawn[n.group] = true
		}
		start := len(dst)
		dst = append(dst, t.sprites[n.spriteStart:n.spriteEnd]...)
		// 1-based: 0 stays "no sequence" on the wire for engines that don't
		// participate, while sprite 0 is seq 1.
		for i := start; i < len(dst); i++ {
			dst[i].seq = int32(i) + 1
		}
		if t.text != nil {
			if text, ok := t.text.byNode[idx]; ok {
				t.text.ordered = append(t.text.ordered, text)
			}
		}
		if n.sortChildren && len(n.children) > 1 {
			sortNodes(n.children)
		}
		for _, child := range n.children {
			visit(child)
		}
	}
	// C_tnm_wnd::disp_proc_sprite_tree_to_sprite_list stable-sorts the root
	// node's immediate children too (Rust render_nodes.sort_by).
	// Message glyphs have their own sorter and are submitted after the
	// ordinary roots on ties, independently of the window frame sprite.
	t.roots = append(t.roots, t.windowTextRoots...)
	t.windowTextRoots = t.windowTextRoots[:0]
	if len(t.roots) > 1 {
		sortNodes(t.roots)
	}
	for _, root := range t.roots {
		visit(root)
	}
	// Publish group ordinals for the text side before the tree is recycled.
	for g := int32(0); g < t.groups; g++ {
		if t.groupOrdinal[g] < 0 {
			continue
		}
		owner := t.groupOwner[g]
		t.ordinals[owner] = t.groupOrdinal[g]
		t.ordinalDrawn[owner] = t.groupDrawn[g]
	}
	clear(t.sprites)
	clear(t.groupOwner)
	t.groups = 0
	t.roots, t.sprites = t.roots[:0], t.sprites[:0]
	t.used = 0
	return dst
}

// collectStageNodes appends one stage's top-level OBJECT, MWND and BTNSELITEM
// subtrees to tree. EXCALL's top-level OBJECTs get topOrderOffset on their
// sorter (Rust stage_parent_order); MWND/BTNSEL do not, because the original
// stage frame calls their frame methods without the EXCALL order value.
func (r *Runtime) collectStageNodes(tree *stageRenderTree, stage int, topOrderOffset int32, hit buttonHitContext) {
	identity := affine{ax: 1, by: 1}
	now := time.Now()
	for i, obj := range r.lists[stage].objects {
		if obj == nil {
			continue
		}
		order := clampToI32(satAdd64(int64(topOrderOffset), int64(obj.order)))
		layer := obj.layer
		tree.roots = append(tree.roots, r.collectObjectNodes(tree, obj, int32(stage), int32(i), identity, false, 255, -1, -1, spriteEffects{},
			int64(topOrderOffset), 0, order, layer, r.bounds, hit)...)
	}
	for i, m := range r.mwnds[stage].items {
		if !r.mwndRenderVisible(m) || (hit.enabled && !m.open) {
			continue
		}
		parentAlpha := int32(255)
		if anim := r.mwndAnimState(m, now); anim.Active {
			parentAlpha = int32(anim.Alpha)
		}
		r.collectMwndNodes(tree, m, int32(stage), int32(i), parentAlpha, hit)
	}
	for i, item := range r.btnsels[stage] {
		if item == nil {
			continue
		}
		legacyUninitialized := !item.visible && item.itemType == 0 &&
			item.animTR == 0 && item.patTR == 0 && item.buttonState == 0
		if !item.visible && !legacyUninitialized {
			continue
		}
		par := affine{
			ax: 1, by: 1,
			tx: float64(item.pos[0] + item.animOffset[0] + item.repX),
			ty: float64(item.pos[1] + item.animOffset[1] + item.repY),
		}
		alpha := clampByte(item.animTR) * clampByte(item.patTR) / 255
		if legacyUninitialized {
			par = identity
			alpha = 255
		}
		// Rust append_btnselitem_groups seeds every embedded BTNSELITEM object
		// with (MWND.ORDER, 0) as parent sorter and as WIPE sorter; the object's
		// own ORDER/LAYER accumulate on top.
		baseOrder, baseLayer := r.mwndRender.order, int64(0)
		appendObj := func(o *object, parent affine, hasParent bool, a int32) {
			if o == nil {
				return
			}
			tree.roots = append(tree.roots, r.collectObjectNodes(tree, o, int32(stage), int32(i), parent, hasParent, a, -1, -1, spriteEffects{},
				baseOrder, baseLayer, clampToI32(baseOrder), 0, r.bounds, hit)...)
		}
		// Rust append_btnselitem_groups walks generated_objects before the
		// script object_list, which decides stable ties for equal sorters.
		for _, o := range item.generated {
			if o == nil {
				continue
			}
			if o.kind == 3 {
				// Generated text has absolute coordinates and precomputed alpha.
				appendObj(o, identity, false, 255)
				continue
			}
			appendObj(o, par, true, alpha)
		}
		for _, o := range item.objects {
			appendObj(o, par, true, alpha)
		}
	}
}

// collectMwndNodes appends one MWND's waku, filter and embedded lists.
// Rust append_mwnd_embedded_groups uses mwnd_order = max(1, MWND.ORDER) while
// m.order <= 0 (mwnd_sort_base), then seeds:
//
//	BUTTON parent = (mwnd_order, m.layer + WAKU_LAYER_REP)
//	FACE   parent = (mwnd_order, m.layer + FACE_LAYER_REP)
//	OBJECT parent = (mwnd_order, m.layer)
//
// Waku/filter are UI sprites at the unmodified window sorter plus their own
// layer reps, and every MWND sprite keeps (mwnd_order, m.layer) as WIPE sorter.
// Stable insertion order here is waku, filter, embedded; equal-sorter ties
// therefore keep the window frame behind its buttons, matching the existing
// visual order (the reference separates them through moji_layer_rep anyway).
func (r *Runtime) collectMwndNodes(tree *stageRenderTree, m *mwnd, stage, index int32, parentAlpha int32, hit buttonHitContext) {
	baseOrder := int64(m.object.order)
	baseLayer := int64(m.object.layer)
	embeddedOrder := baseOrder
	if embeddedOrder <= 0 {
		embeddedOrder = max(1, r.mwndRender.order)
	}
	identity := affine{ax: 1, by: 1}
	// Waku/filter WIPE selection uses the unmodified window sorter
	// (mwnd_base_sorter_for_ui_layer); embedded lists use the defaulted
	// mwnd_order that set_stage_metadata stamps on their whole subtree.
	windowWipeOrder, windowWipeLayer := clampToI32(baseOrder), clampToI32(baseLayer)
	embeddedWipeOrder, embeddedWipeLayer := clampToI32(embeddedOrder), clampToI32(baseLayer)

	// Waku (window frame) is a UI sprite: window sorter plus WAKU_LAYER_REP.
	tree.roots = append(tree.roots, r.collectObjectNodes(tree, &m.object, stage, index, identity, false, parentAlpha, -1, -1, spriteEffects{},
		0, int64(r.mwndRender.wakuLayerRep), windowWipeOrder, windowWipeLayer, r.bounds, hit)...)
	if tree.text == nil && !hit.enabled {
		if fs, ok := r.mwndFilterSprite(m, stage, index); ok {
			start := len(tree.sprites)
			tree.sprites = append(tree.sprites, fs)
			idx := tree.addNode(fs.order, fs.layer, true, start)
			tree.nodes[idx].spriteEnd = len(tree.sprites)
			tree.roots = append(tree.roots, idx)
		}
	}
	if tree.text == nil && !hit.enabled {
		r.appendMwndDecorations(tree, m, stage, index, windowWipeOrder, windowWipeLayer)
	}
	textOrder := clampToI32(baseOrder)
	textLayer := clampToI32(satAdd64(baseLayer, int64(r.mwndRender.mojiLayerRep)))
	// This separate empty group supersedes the WAKU object's ordinal
	// when we publish the look-up table for the text pass.
	group := tree.newGroup(&m.object)
	textRoot := tree.addGroupNode(group, textOrder, textLayer, true, len(tree.sprites))
	tree.windowTextRoots = append(tree.windowTextRoots, textRoot)
	if tree.text != nil {
		tree.text.byNode[textRoot] = TextNode{
			Window: true, Excall: tree.text.excall, StageIndex: stage, WindowIndex: index,
			Sorter:     Sorter{Order: textOrder, Layer: textLayer},
			WipeSorter: Sorter{Order: windowWipeOrder, Layer: windowWipeLayer},
			owner:      &m.object,
		}
	}
	for bi, o := range m.buttonList {
		if o == nil {
			continue
		}
		tree.roots = append(tree.roots, r.collectObjectNodes(tree, o, stage, index, r.mwndButtonParent(m, bi), true, parentAlpha, -1, -1, spriteEffects{},
			embeddedOrder, satAdd64(baseLayer, int64(r.mwndRender.wakuLayerRep)), embeddedWipeOrder, embeddedWipeLayer, r.bounds, hit)...)
	}
	for fi, o := range m.faceList {
		if o == nil {
			continue
		}
		tree.roots = append(tree.roots, r.collectObjectNodes(tree, o, stage, index, r.mwndFaceParent(m, fi), true, parentAlpha, -1, -1, spriteEffects{},
			embeddedOrder, satAdd64(baseLayer, int64(r.mwndRender.faceLayerRep)), embeddedWipeOrder, embeddedWipeLayer, r.bounds, hit)...)
	}
	for _, o := range m.objectList {
		if o == nil {
			continue
		}
		tree.roots = append(tree.roots, r.collectObjectNodes(tree, o, stage, index, r.mwndWindowParent(m), true, parentAlpha, -1, -1, spriteEffects{},
			embeddedOrder, baseLayer, embeddedWipeOrder, embeddedWipeLayer, r.bounds, hit)...)
	}
}

// mwndRenderConfig contains the sorter and text defaults of MwndRenderTemplate
// (runtime/tables.rs load_mwnd_render_template). order stays int64 because
// the reference keeps it as i64 and only clamps when a sorter is materialized.
type mwndRenderConfig struct {
	order          int64
	wakuLayerRep   int32
	faceLayerRep   int32
	filterLayerRep int32
	shadowLayerRep int32
	fuchiLayerRep  int32
	mojiLayerRep   int32
	mojiColor      int32
	shadowColor    int32
	fuchiColor     int32
}

// parseMwndRenderConfig reads the MWND render defaults. Missing keys keep the
// Rust MwndRenderTemplate::default values (order 1, waku 1, face 2, filter 0,
// shadow 3, fuchi 4, moji 5).
func parseMwndRenderConfig(cfg *format.GameexeConfig) mwndRenderConfig {
	out := mwndRenderConfig{
		order: 1, wakuLayerRep: 1, faceLayerRep: 2,
		shadowLayerRep: 3, fuchiLayerRep: 4, mojiLayerRep: 5,
		shadowColor: 1, fuchiColor: 1,
	}
	if cfg == nil {
		return out
	}
	if v, ok := cfg.GetI64("MWND.ORDER"); ok {
		out.order = v
	}
	if v, ok := cfg.GetI64("MWND.WAKU_LAYER_REP"); ok {
		out.wakuLayerRep = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.FACE_LAYER_REP"); ok {
		out.faceLayerRep = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.FILTER_LAYER_REP"); ok {
		out.filterLayerRep = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.SHADOW_LAYER_REP"); ok {
		out.shadowLayerRep = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.FUCHI_LAYER_REP"); ok {
		out.fuchiLayerRep = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.MOJI_LAYER_REP"); ok {
		out.mojiLayerRep = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.MOJI_COLOR"); ok {
		out.mojiColor = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.SHADOW_COLOR"); ok {
		out.shadowColor = clampToI32(v)
	}
	if v, ok := cfg.GetI64("MWND.FUCHI_COLOR"); ok {
		out.fuchiColor = clampToI32(v)
	}
	return out
}

// satAdd64 and clampToI32 keep the accumulation identical to Rust's i64
// saturating_add followed by the i32 clamp of SiglusRenderNode.
func satAdd64(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

func clampToI32(v int64) int32 {
	if v < math.MinInt32 {
		return math.MinInt32
	}
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(v)
}

// --- Sorter API for text projection (session) ---
//
// The stage render tree sorts nodes by their accumulated (order, layer).
// Text runs are drawn outside the sprite list, but they must land in the same
// relative order, so the same sorter arithmetic is exposed here:
//
//	MWND window text:  MwndBaseSorter + (0, MojiLayerRep)
//	MWND object text:  ChildSorter(MwndPartSorter(..., OBJECT), obj.Order, obj.Layer)
//	MWND face/button:  MwndPartSorter(..., FACE|BUTTON), then ChildSorter per node
//	BTNSEL text:       ChildSorter(BtnselBaseSorter(), obj.Order, obj.Layer)
//	CHILD objects:     ChildSorter(parent, child.Order, child.Layer) per level

// Sorter is an (order, layer) pair, the Go twin of Rust's SiglusRenderNode /
// RenderSprite sorter fields.
type Sorter struct {
	Order, Layer int32
}

// CompareSorter orders sorters ascending by (order, layer), the stable
// comparator of the render tree (Rust siglus_render_node_cmp). Text traversal
// can reuse it to interleave text runs with the same keys.
func CompareSorter(a, b Sorter) int {
	if a.Order != b.Order {
		if a.Order < b.Order {
			return -1
		}
		return 1
	}
	if a.Layer < b.Layer {
		return -1
	}
	if a.Layer > b.Layer {
		return 1
	}
	return 0
}

// Add accumulates an object's own ORDER/LAYER with saturation and clamping.
func (s Sorter) Add(order, layer int32) Sorter {
	return Sorter{
		Order: clampToI32(satAdd64(int64(s.Order), int64(order))),
		Layer: clampToI32(satAdd64(int64(s.Layer), int64(layer))),
	}
}

// ChildSorter accumulates a CHILD object's own sorter onto its parent's.
func ChildSorter(parent Sorter, order, layer int32) Sorter { return parent.Add(order, layer) }

// mwndAt resolves a window by stage and index.
func (r *Runtime) mwndAt(stage, index int32) *mwnd {
	if r == nil || stage < 0 || int(stage) >= stageCount {
		return nil
	}
	list := r.mwnds[stage].items
	if index < 0 || int(index) >= len(list) {
		return nil
	}
	return list[index]
}

// MwndBaseSorter returns C_elm_mwnd's own sorter: the window's
// OBJECT.ORDER/LAYER. Waku and filter sprites draw at this sorter plus
// WAKU_LAYER_REP / FILTER_LAYER_REP (MwndLayerReps), and WIPE uses it as-is.
func (r *Runtime) MwndBaseSorter(stage, index int32) (Sorter, bool) {
	m := r.mwndAt(stage, index)
	if m == nil {
		return Sorter{}, false
	}
	return Sorter{Order: m.object.order, Layer: m.object.layer}, true
}

// MwndEmbeddedBaseSorter returns the sorter that seeds MWND BUTTON/FACE/OBJECT
// subtrees: the base sorter, with ORDER replaced by max(1, MWND.ORDER) while
// it is <= 0 (Rust mwnd_sort_base / append_mwnd_embedded_groups).
func (r *Runtime) MwndEmbeddedBaseSorter(stage, index int32) (Sorter, bool) {
	m := r.mwndAt(stage, index)
	if m == nil {
		return Sorter{}, false
	}
	order := int64(m.object.order)
	if order <= 0 {
		order = max(1, r.mwndRender.order)
	}
	return Sorter{Order: clampToI32(order), Layer: m.object.layer}, true
}

// MwndPartSorter returns the parent sorter of one embedded list:
// BUTTON adds WAKU_LAYER_REP, FACE adds FACE_LAYER_REP, OBJECT adds nothing.
// selector is vm.ELM_MWND_BUTTON / ELM_MWND_FACE / ELM_MWND_OBJECT.
func (r *Runtime) MwndPartSorter(stage, index int32, selector int32) (Sorter, bool) {
	base, ok := r.MwndEmbeddedBaseSorter(stage, index)
	if !ok {
		return Sorter{}, false
	}
	switch selector {
	case vm.ELM_MWND_BUTTON:
		base.Layer = clampToI32(satAdd64(int64(base.Layer), int64(r.mwndRender.wakuLayerRep)))
	case vm.ELM_MWND_FACE:
		base.Layer = clampToI32(satAdd64(int64(base.Layer), int64(r.mwndRender.faceLayerRep)))
	case vm.ELM_MWND_OBJECT:
	default:
		return Sorter{}, false
	}
	return base, true
}

// BtnselBaseSorter returns the BTNSELITEM parent sorter: (MWND.ORDER, 0),
// taken raw like Rust append_btnselitem_groups (not max(1)).
func (r *Runtime) BtnselBaseSorter() Sorter {
	return Sorter{Order: clampToI32(r.mwndRender.order)}
}

// MwndLayerReps exposes the MWND template layer increments
// for the frame, face, filter, and glyphs.
func (r *Runtime) MwndLayerReps() (waku, face, filter, moji int32) {
	return r.mwndRender.wakuLayerRep, r.mwndRender.faceLayerRep,
		r.mwndRender.filterLayerRep, r.mwndRender.mojiLayerRep
}

// MwndMojiLayerReps exposes the shadow/fuchi/glyph layer increments used when
// a text sprite is split into its three passes (Rust object_backend_sprite_
// layer_offset). Defaults are 3/4/5.
func (r *Runtime) MwndMojiLayerReps() (shadow, fuchi, moji int32) {
	return r.mwndRender.shadowLayerRep, r.mwndRender.fuchiLayerRep,
		r.mwndRender.mojiLayerRep
}

// MwndDefaultOrder returns the configured MWND.ORDER default.
func (r *Runtime) MwndDefaultOrder() int32 { return clampToI32(r.mwndRender.order) }

// refreshStageFxCache 把舞台自有 EFFECT/QUAKE 状态转成逐帧参数缓存。
func (r *Runtime) refreshStageFxCache() {
	for st := range r.stageEffects {
		r.stageFxCache[st] = r.stageEffectParams(st)
		r.stageQuakeCache[st] = r.stageQuakeParams(st)
	}
}

func (r *Runtime) project() {
	if r.projected == r.revision && r.projectedFx == r.fxRev {
		return
	}
	r.projected = r.revision
	r.projectedFx = r.fxRev
	r.refreshStageFxCache()
	r.ops = r.collect(r.ops, front)
	r.adoptTextOrdinals(&r.renderTree)
	if r.wipe.active {
		r.previous = r.collect(r.previous, next)
		clear(r.under)
		clear(r.over)
		clear(r.frontTarget)
		clear(r.oldTarget)
		r.under, r.over = r.under[:0], r.over[:0]
		r.frontTarget, r.oldTarget = r.frontTarget[:0], r.oldTarget[:0]
		for _, item := range r.ops {
			switch r.wipe.partition(item) {
			case wipeUnder:
				r.under = append(r.under, item)
			case wipeTarget:
				r.frontTarget = append(r.frontTarget, item)
			case wipeOver:
				r.over = append(r.over, item)
			}
		}
		for _, item := range r.previous {
			if r.wipe.partition(item) == wipeTarget {
				r.oldTarget = append(r.oldTarget, item)
			}
		}
	} else {
		// These scratch slices can otherwise retain pictures from the last
		// wipe even after the VM has freed every slot holding them.
		clear(r.previous)
		clear(r.under)
		clear(r.over)
		clear(r.frontTarget)
		clear(r.oldTarget)
		r.previous = r.previous[:0]
		r.under, r.over = r.under[:0], r.over[:0]
		r.frontTarget, r.oldTarget = r.frontTarget[:0], r.oldTarget[:0]
	}
}

// renderProjection 是一次投影的全部 sprite 列表与当前 WIPE 状态。单舞台与
// 主+EXCALL 联合投影共用它构建清单/位图。
type renderProjection struct {
	ops         []sprite
	under       []sprite
	over        []sprite
	frontTarget []sprite
	oldTarget   []sprite
	wipe        wipeState
	wiping      bool
}

func (r *Runtime) currentProjection() renderProjection {
	r.project()
	return renderProjection{
		ops: r.ops, under: r.under, over: r.over,
		frontTarget: r.frontTarget, oldTarget: r.oldTarget,
		wipe: r.wipe, wiping: r.wipe.active,
	}
}

// projectJoint 把主舞台与 EXCALL 舞台合成一棵全局 sorter 树：
//   - EXCALL 只要 ALLOC 过（excall != nil）就进树，与调用 flag 无关；
//   - EXCALL.ORDER 只加在顶层 OBJECT 的 sorter 上（MWND/BTNSEL 不加，
//     子对象继承父 sorter），再与主舞台对象一起按 (order, layer) 稳定排序；
//   - WIPE 若属于 EXCALL 形态，其 order 边界按 EXCALL.ORDER 平移后切分。
func (r *Runtime) projectJoint(excall *Runtime, excallOrder int32) renderProjection {
	excRev, excFx := uint64(0), uint64(0)
	if excall != nil {
		excRev, excFx = excall.revision, excall.fxRev
	}
	orderKey := uint64(int64(excallOrder))
	if r.jointValid && r.jointRev == r.revision && r.jointFx == r.fxRev &&
		r.jointExcallRev == excRev && r.jointExcallFx == excFx && r.jointOrder == orderKey {
		p := r.jointProj
		// Wipe time changes independently of geometry. Read the current
		// progress even when the sorted sprite projection can be reused.
		if p.wiping {
			if excall != nil && excall.wipe.active {
				p.wipe = excall.wipe.shiftedOrders(excallOrder)
			} else {
				p.wipe = r.wipe
			}
		}
		return p
	}
	r.refreshStageFxCache()
	if excall != nil {
		excall.refreshStageFxCache()
	}

	// 先收集顶层节点，flatten 时对顶层与各层 children 做稳定 (order,layer)
	// 排序（子树保持连续），最后拍平。
	r.collectStageNodes(&r.renderTree, front, 0, buttonHitContext{})
	if excall != nil {
		excall.collectStageNodes(&r.renderTree, front, excallOrder, buttonHitContext{})
	}
	r.jointFlat = r.renderTree.flatten(r.jointFlat)
	r.adoptTextOrdinals(&r.renderTree)
	ops := r.jointFlat

	p := renderProjection{ops: ops}
	var wsrc *Runtime
	excallWipe := false
	if excall != nil && excall.wipe.active {
		wsrc, excallWipe = excall, true
	} else if r.wipe.active {
		wsrc = r
	}
	if wsrc != nil {
		w := wsrc.wipe
		if excallWipe {
			w = w.shiftedOrders(excallOrder)
		}
		p.wipe, p.wiping = w, true
		r.collectStageNodes(&r.renderTree, next, 0, buttonHitContext{})
		if excall != nil {
			excall.collectStageNodes(&r.renderTree, next, excallOrder, buttonHitContext{})
		}
		r.jointPrev = r.renderTree.flatten(r.jointPrev)
		prev := r.jointPrev
		p.under, p.over = p.under[:0], p.over[:0]
		p.frontTarget, p.oldTarget = p.frontTarget[:0], p.oldTarget[:0]
		for _, item := range ops {
			switch w.partition(item) {
			case wipeUnder:
				p.under = append(p.under, item)
			case wipeTarget:
				p.frontTarget = append(p.frontTarget, item)
			case wipeOver:
				p.over = append(p.over, item)
			}
		}
		for _, item := range prev {
			if w.partition(item) == wipeTarget {
				p.oldTarget = append(p.oldTarget, item)
			}
		}
	} else {
		clear(p.under)
		clear(p.over)
		clear(p.frontTarget)
		clear(p.oldTarget)
		p.under, p.over = p.under[:0], p.over[:0]
		p.frontTarget, p.oldTarget = p.frontTarget[:0], p.oldTarget[:0]
	}

	r.jointProj = p
	r.jointRev, r.jointFx = r.revision, r.fxRev
	r.jointExcallRev, r.jointExcallFx = excRev, excFx
	r.jointOrder = orderKey
	r.jointValid = true
	return p
}

// InvalidateExcallComposition drops references to objects from a freed stage.
// The next allocation can have the same revision as that previous stage.
func (r *Runtime) InvalidateExcallComposition() {
	r.revision++
	r.jointValid, r.jointListValid = false, false
	r.jointProj = renderProjection{}
	r.jointFlat, r.jointPrev = nil, nil
	r.jointList = core.DrawList{}
}

// listSig 把多个修订量混成一个签名。不能用 a^b：两者相等会抵消成 0，
// 两个不同状态会撞同一签名（EXCALL 与主舞台 rev 常相同）。
func listSig(values ...uint64) uint64 {
	var h uint64 = 0x9E3779B97F4A7C15
	for _, v := range values {
		h = h*0x9E3779B97F4A7C15 + v
	}
	return h
}

func (r *Runtime) jointListGeometry(excall *Runtime, excallOrder int32) uint64 {
	excRev, excFx := uint64(0), uint64(0)
	if excall != nil {
		excRev, excFx = excall.revision, excall.fxRev
	}
	return listSig(r.revision, r.fxRev, excRev, excFx, uint64(uint32(excallOrder)), r.cursor.revision)
}

// updatePassWipeFade 在清单几何不变、仅透明度/进度变化时原地更新 WIPE 过渡
// 的 Fade/Alpha（屏幕 pass 是 Passes[2]，第二个 op 是前屏组）。
func updatePassWipeFade(list *core.DrawList, w wipeState) {
	if !w.active || list.Unsupported != "" || len(list.Passes) <= 2 || len(list.Passes[2].Ops) <= 1 {
		return
	}
	op := &list.Passes[2].Ops[1]
	if w.mask != nil || wipeShaderFamily(w.Type) {
		op.Fade = float64(w.progress)
	} else {
		op.Alpha = w.fade()
	}
}

func (s *sprite) hasEffects() bool {
	return s.mono != 0 || s.reverse != 0 || s.bright != 0 || s.dark != 0 ||
		s.colorRate != 0 || s.colorAdd != [3]int32{}
}

func (s *sprite) drawOp(screen image.Rectangle, caps core.DrawListCapabilities) (core.DrawOp, bool) {
	// Axis-aligned masked sprites had their mask baked into the picture
	// in collectObject (bake.go) and arrive with maskPic==nil. A residual
	// maskPic means a rotated/skewed masked sprite whose screen-space
	// mask cannot be baked picture-locally: fall back to the bitmap blit
	// (which samples uv_aux per screen pixel) instead of drawing wrong.
	// blend==2 (subtract) likewise stays bitmap-only: the Dart painter's
	// BlendMode mapping has no correct subtract, while multiply/screen
	// (3/4) emit normally below. An unresolved opaque write (opaque set means
	// the alpha bake could not run, e.g. rotated mask) needs the bitmap
	// compositor's direct-write path.
	if s.maskPic != nil || s.hasEffects() || (s.blend == 2 && caps&core.DrawListSiglusBlend == 0) || s.opaque {
		return core.DrawOp{}, false
	}
	full := image.Rect(0, 0, s.pic.Width, s.pic.Height)
	requiresAffine := s.ay != 0 || s.bx != 0 || s.src != full
	if requiresAffine && caps&core.DrawListAffineLayers == 0 {
		return core.DrawOp{}, false
	}
	const limit = 1 << 30
	if requiresAffine {
		for _, v := range [...]float64{s.ax, s.ay, s.bx, s.by, s.tx, s.ty} {
			if math.IsNaN(v) || math.Abs(v) >= limit {
				return core.DrawOp{}, false
			}
		}
		op := core.DrawOp{
			Kind: core.OpKindLayer, Tex: s.pic.id,
			W: int32(s.pic.Width), H: int32(s.pic.Height),
			Alpha: float32(s.alpha) / 255, Blend: uint8(s.blend),
			Affine: &[6]float64{s.ax, s.ay, s.bx, s.by, s.tx, s.ty},
		}
		if s.src != full {
			op.Source = &[4]int32{int32(s.src.Min.X), int32(s.src.Min.Y), int32(s.src.Max.X), int32(s.src.Max.Y)}
		}
		op.Clip = s.screenClip(screen)
		return op, true
	}
	x1, x2 := s.tx, s.tx+s.ax*float64(s.pic.Width)
	y1, y2 := s.ty, s.ty+s.by*float64(s.pic.Height)
	if min(x1, x2, y1, y2) < -limit || max(x1, x2, y1, y2) > limit {
		return core.DrawOp{}, false
	}
	// Solid rects (kind=1) may skip the 1x1 texture entirely when the
	// host advertises solid rects. Only the un-baked original solid
	// picture qualifies (tone/fx/mask bakes derive a new picture whose
	// pixels differ from rectColor); color is read from that pixel in
	// BGRA so bake-free rects stay exact.
	if caps&core.DrawListSolidRects != 0 && s.obj != nil && s.obj.kind == 1 &&
		s.pic == s.obj.picture && len(s.pic.Pixels) >= 4 {
		px := s.pic.Pixels
		op := core.DrawOp{
			Kind: core.OpKindSolid,
			X:    int32(math.Round(min(x1, x2))), Y: int32(math.Round(min(y1, y2))),
			W: int32(math.Round(x2 - x1)), H: int32(math.Round(y2 - y1)),
			Alpha: float32(s.alpha) / 255, Blend: uint8(s.blend),
			Color: uint32(px[3])<<24 | uint32(px[2])<<16 | uint32(px[1])<<8 | uint32(px[0]),
		}
		op.Clip = s.screenClip(screen)
		return op, true
	}
	// Flutter's draw list places the positive rectangle first and flips
	// around its center when the signed dimensions are negative.
	op := core.DrawOp{
		Kind: core.OpKindLayer, Tex: s.pic.id,
		X: int32(math.Round(min(x1, x2))), Y: int32(math.Round(min(y1, y2))),
		W: int32(math.Round(x2 - x1)), H: int32(math.Round(y2 - y1)),
		Alpha: float32(s.alpha) / 255, Blend: uint8(s.blend),
	}
	op.Clip = s.screenClip(screen)
	return op, true
}

func (s *sprite) screenClip(screen image.Rectangle) *[4]int32 {
	if s.dstClip == screen {
		return nil
	}
	clip := s.dstClip
	return &[4]int32{int32(clip.Min.X), int32(clip.Min.Y), int32(clip.Max.X), int32(clip.Max.Y)}
}

func (r *Runtime) DrawList() core.DrawList {
	return r.DrawListWithCapabilities(0)
}

func (r *Runtime) DrawListWithCapabilities(caps core.DrawListCapabilities) core.DrawList {
	p := r.currentProjection()
	caps &= core.DrawListAffineLayers | core.DrawListSiglusMask | core.DrawListSolidRects | core.DrawListSiglusBlend
	geom := listSig(r.revision, r.fxRev, r.cursor.revision)
	sig := listSig(geom, r.wipeFrames, uint64(caps))
	if r.listCaps == caps && r.listGeometry == geom {
		if r.list.Sig != sig {
			// An opacity tick does not change textures or the stage sort.
			r.list.Sig, r.list.ListID = sig, sig
			updatePassWipeFade(&r.list, p.wipe)
		}
		r.lastWasList = r.list.Unsupported == ""
		return r.list
	}
	dl := r.buildDrawList(p, sig, caps)
	r.jointListValid = false
	r.list, r.listGeometry, r.listCaps = dl, geom, caps
	r.lastWasList = dl.Unsupported == ""
	return dl
}

// DrawListJoint 把主舞台与 EXCALL 独立舞台按全局 sorter 合成一份清单。
// EXCALL 只要 ALLOC 过（excall != nil）就参与合成，与调用 flag 无关。
func (r *Runtime) DrawListJoint(excall *Runtime, excallOrder int32, caps core.DrawListCapabilities) core.DrawList {
	p := r.projectJoint(excall, excallOrder)
	caps &= core.DrawListAffineLayers | core.DrawListSiglusMask | core.DrawListSolidRects | core.DrawListSiglusBlend
	geom := r.jointListGeometry(excall, excallOrder)
	sig := listSig(geom, r.wipeFrames, excallWipeFrames(excall), uint64(caps))
	if r.jointListValid && r.jointListCaps == caps && r.jointListGeom == geom {
		if r.jointList.Sig != sig {
			r.jointList.Sig, r.jointList.ListID = sig, sig
			updatePassWipeFade(&r.jointList, p.wipe)
		}
		r.lastWasList = r.jointList.Unsupported == ""
		return r.jointList
	}
	dl := r.buildDrawList(p, sig, caps)
	r.listGeometry = 0
	r.jointList, r.jointListValid, r.jointListCaps, r.jointListGeom = dl, true, caps, geom
	r.lastWasList = dl.Unsupported == ""
	return dl
}

// buildDrawList 从投影构建清单（单舞台与联合投影共用）。
func (r *Runtime) buildDrawList(p renderProjection, sig uint64, caps core.DrawListCapabilities) core.DrawList {
	dl := core.DrawList{
		Version: 1, ListID: sig, Sig: sig,
		Width: int32(r.bounds.Dx()), Height: int32(r.bounds.Dy()),
		Clear: 0xff000000,
	}
	clear(r.textures)
	w := p.wipe
	if !p.wiping {
		pass, ok := r.makePass(&dl, p.ops, caps)
		if ok {
			dl.Passes = []core.DrawPass{pass}
		} else {
			dl.Unsupported = "siglus object effects or transform"
		}
	} else if w.mask != nil && caps&core.DrawListSiglusMask == 0 {
		dl.Unsupported = "siglus mask wipe"
	} else if wipeShaderFamily(w.Type) && caps&core.DrawListSiglusMask == 0 {
		// Shader wipe families need the host transition shader (FxMode);
		// hosts without it take the bitmap path, which implements the
		// same families on the CPU (wipeshader.go).
		dl.Unsupported = "siglus shader wipe"
	} else {
		under, underOK := r.makePass(&dl, p.under, caps)
		over, overOK := r.makePass(&dl, p.over, caps)
		frontPass, frontOK := r.makePass(&dl, p.frontTarget, caps)
		oldPass, oldOK := r.makePass(&dl, p.oldTarget, caps)
		if !underOK || !overOK || !frontOK || !oldOK {
			dl.Unsupported = "siglus wipe object effects or transform"
		} else {
			// Compose complete opaque stages with shared lower orders.
			// Upper orders are drawn once after blending the two stages.
			oldPass.Target, oldPass.TexID = core.PassOffscreen, math.MaxUint32
			frontPass.Target, frontPass.TexID = core.PassOffscreen, math.MaxUint32-1
			underLen := len(under.Ops)
			oldPass.Ops = append(slices.Clone(under.Ops), oldPass.Ops...)
			// under comes from the FRONT flatten, oldTarget from the NEXT-only
			// projection: their Seq values are unrelated domains. The pass
			// draws under first, so move old-target Seq into an upper band
			// instead of comparing them directly. Old snapshot text runs are
			// terminal (MaxInt32-1) and stay above both.
			const wipeOldSeqBase = math.MaxInt32 / 2
			for i := underLen; i < len(oldPass.Ops); i++ {
				if oldPass.Ops[i].Seq != 0 {
					oldPass.Ops[i].Seq += wipeOldSeqBase
				}
			}
			frontPass.Ops = append(under.Ops, frontPass.Ops...)
			fade := w.fade()
			screen := []core.DrawOp{
				{Kind: core.OpKindGroup, Tex: oldPass.TexID, W: dl.Width, H: dl.Height, Alpha: 1},
				{Kind: core.OpKindGroup, Tex: frontPass.TexID, W: dl.Width, H: dl.Height, Alpha: fade},
			}
			if mask := w.mask; mask != nil {
				r.addTexture(&dl, mask)
				op := &screen[1]
				op.Kind, op.MaskTex, op.MaskTransform = core.OpKindTransition, mask.id, 8
				op.Alpha, op.Fade = 1, float64(w.progress)
				op.TA = int32(w.maskFade() * 256)
			} else if wipeShaderFamily(w.Type) {
				// FxMode shader families (wipe.wgsl affected_color):
				// Tex carries the FRONT (current) offscreen pass and
				// MaskTex carries the NEXT (old) offscreen pass as the
				// shader's second texture; FxParams are the wipe options
				// (option(i) indexing), Fade is the progress. Page-turn
				// 300/301 encode the same way (geometry is rebuilt in
				// the Dart shader from progress + options).
				op := &screen[1]
				op.Kind, op.MaskTex = core.OpKindTransition, oldPass.TexID
				op.Alpha, op.Fade = 1, float64(w.progress)
				op.FxMode = uint32(w.Type)
				op.FxParams = w.fxParams()
			}
			over.Ops = append(screen, over.Ops...)
			dl.Passes = []core.DrawPass{oldPass, frontPass, over}
		}
	}
	r.appendSystemOverlay(&dl, caps)
	r.appendCursorOp(&dl)
	return dl
}

func (r *Runtime) makePass(dl *core.DrawList, sprites []sprite, caps core.DrawListCapabilities) (core.DrawPass, bool) {
	pass := core.DrawPass{
		W: uint32(dl.Width), H: uint32(dl.Height), Clear: dl.Clear,
		Ops: make([]core.DrawOp, 0, len(sprites)),
	}
	for i := range sprites {
		s := &sprites[i]
		op, texture, ok := r.projectDrawSprite(*s, caps)
		if !ok {
			return pass, false
		}
		if texture == nil {
			continue
		}
		// Carry the draw sorter and DFS sequence so the host can merge text
		// runs into the same stable order as this sprite list.
		op.Order, op.Layer, op.Seq = s.order, s.layer, s.seq
		pass.Ops = append(pass.Ops, op)
		r.addTexture(dl, texture)
	}
	return pass, true
}

func (r *Runtime) addTexture(dl *core.DrawList, p *picture) {
	if _, present := r.textures[p.id]; !present {
		r.textures[p.id] = p
		dl.Textures = append(dl.Textures, core.TexDesc{
			ID: p.id, Kind: core.TexAsset, W: uint32(p.Width), H: uint32(p.Height), Rev: max(1, p.rev),
		})
	}
}

func (r *Runtime) BakeTextureInto(id uint32, dst []byte) (core.BakedTexInfo, int) {
	p := r.textures[id]
	if p == nil || len(dst) < len(p.Pixels) {
		return core.BakedTexInfo{}, 0
	}
	for i := 0; i < len(p.Pixels); i += 4 {
		src := p.Pixels[i : i+4]
		target := dst[i : i+4]
		a := uint32(src[3])
		if a == 255 {
			copy(target, src)
		} else {
			target[0] = byte(uint32(src[0]) * a / 255)
			target[1] = byte(uint32(src[1]) * a / 255)
			target[2] = byte(uint32(src[2]) * a / 255)
			target[3] = src[3]
		}
	}
	return core.BakedTexInfo{W: p.Width, H: p.Height, Rev: max(1, p.rev)}, len(p.Pixels)
}

// Compose writes opaque BGRA into the caller's frame buffer. It runs for
// unsupported draw-list transforms and for older presentation clients.
func (r *Runtime) Compose(dst []byte) bool {
	sig := listSig(r.revision, r.wipeFrames, r.fxRev, r.cursor.revision)
	if (!r.lastWasList && r.bitmapRevision == sig) || !r.RenderSnapshot(dst) {
		return false
	}
	r.paintSystemOverlay(dst)
	r.paintCursor(dst)
	r.lastWasList = false
	r.bitmapRevision = sig
	return true
}

// ComposeJoint 用主+EXCALL 联合投影写位图（CPU 合成路径，含完整 WIPE）。
func (r *Runtime) ComposeJoint(excall *Runtime, excallOrder int32, dst []byte) bool {
	sig := listSig(r.jointListGeometry(excall, excallOrder), r.wipeFrames, excallWipeFrames(excall))
	if (!r.lastWasList && r.bitmapRevision == sig) || !r.RenderSnapshotJoint(excall, excallOrder, dst) {
		return false
	}
	r.paintSystemOverlay(dst)
	r.paintCursor(dst)
	r.lastWasList = false
	r.bitmapRevision = sig
	return true
}

func excallWipeFrames(excall *Runtime) uint64 {
	if excall == nil {
		return 0
	}
	return excall.wipeFrames
}

// RenderSnapshot samples the stage for a save thumbnail without consuming the
// player's bitmap revision. The player may still need to present this frame.
func (r *Runtime) RenderSnapshot(dst []byte) bool {
	return r.composeProjection(r.currentProjection(), dst)
}

// RenderSnapshotJoint 用主+EXCALL 联合投影采样（EXCALL WIPE 也完整合成）。
func (r *Runtime) RenderSnapshotJoint(excall *Runtime, excallOrder int32, dst []byte) bool {
	return r.composeProjection(r.projectJoint(excall, excallOrder), dst)
}

func (r *Runtime) composeProjection(p renderProjection, dst []byte) bool {
	size := r.bounds.Dx() * r.bounds.Dy() * 4
	if len(dst) < size {
		return false
	}
	dst = dst[:size]
	wp := p.wipe
	if !p.wiping {
		r.paint(dst, p.ops)
		return true
	}
	r.paint(dst, p.under)
	if wp.Type == 300 || wp.Type == 301 {
		front, old := r.wipeBuffers(size)
		copy(front, dst)
		copy(old, dst)
		r.paintOver(front, p.frontTarget)
		r.paintOver(old, p.oldTarget)
		if len(r.wipeDepth) < size/4 {
			r.wipeDepth = make([]float32, size/4)
		}
		wp.pageWipeComposite(dst, front, old, r.wipeDepth, r.bounds.Dx(), r.bounds.Dy())
		r.paintOver(dst, p.over)
		return true
	}
	fade := wp.fade()
	if fade > 0 {
		r.paintOver(dst, p.frontTarget)
	}
	if fade == 0 {
		r.paintOver(dst, p.oldTarget)
	} else if fade < 1 {
		if cap(r.scratch) < size {
			r.scratch = make([]byte, size)
		}
		old := r.scratch[:size]
		r.paint(old, p.under)
		r.paintOver(old, p.oldTarget)
		w, h := r.bounds.Dx(), r.bounds.Dy()
		if wipeShaderFamily(wp.Type) {
			front, _ := r.wipeBuffers(size)
			// Transforms may read any pixel of FRONT; freeze that source
			// before the shader overwrites the destination.
			copy(front, dst)
			wp.wipeShaderComposite(dst, front, old, w, h)
		} else if mask := wp.mask; mask != nil {
			// Coverage depends only on the mask byte at a fixed progress.
			var coverage [256]int32
			for i := range coverage {
				coverage[i] = wp.coverage(byte(i))
			}
			for y := range h {
				my := (2*y + 1) * mask.Height / (2 * h)
				for x := range w {
					mx := (2*x + 1) * mask.Width / (2 * w)
					a := coverage[mask.Pixels[(my*mask.Width+mx)*4+2]]
					i := (y*w + x) * 4
					for c := 0; c < 3; c++ {
						dst[i+c] = byte(mixByte(int32(old[i+c]), int32(dst[i+c]), a))
					}
				}
			}
		} else {
			a := int32(math.Round(float64(fade) * 255))
			for i := 0; i < size; i++ {
				dst[i] = byte((int32(dst[i])*a + int32(old[i])*(255-a) + 127) / 255)
			}
		}
	}
	r.paintOver(dst, p.over)
	return true
}

func (r *Runtime) wipeBuffers(size int) (front, old []byte) {
	if cap(r.wipeFront) < size {
		r.wipeFront = make([]byte, size)
	}
	if cap(r.scratch) < size {
		r.scratch = make([]byte, size)
	}
	return r.wipeFront[:size], r.scratch[:size]
}

func (r *Runtime) paint(dst []byte, sprites []sprite) {
	clear(dst)
	for i := 3; i < len(dst); i += 4 {
		dst[i] = 255
	}
	r.paintOver(dst, sprites)
}

func (r *Runtime) paintOver(dst []byte, sprites []sprite) {
	for i := range sprites {
		sprites[i].blit(dst, r.bounds.Dx())
	}
}

func (s *sprite) pixelBounds() (int, int, int, int) {
	left, top := float64(s.src.Min.X), float64(s.src.Min.Y)
	right, bottom := float64(s.src.Max.X), float64(s.src.Max.Y)
	x0, x1 := min(s.ax*left, s.ax*right)+min(s.bx*top, s.bx*bottom), max(s.ax*left, s.ax*right)+max(s.bx*top, s.bx*bottom)
	y0, y1 := min(s.ay*left, s.ay*right)+min(s.by*top, s.by*bottom), max(s.ay*left, s.ay*right)+max(s.by*top, s.by*bottom)
	xMin := int(max(float64(s.dstClip.Min.X), min(float64(s.dstClip.Max.X), math.Floor(x0+s.tx))))
	xMax := int(min(float64(s.dstClip.Max.X), max(float64(s.dstClip.Min.X), math.Ceil(x1+s.tx))))
	yMin := int(max(float64(s.dstClip.Min.Y), min(float64(s.dstClip.Max.Y), math.Floor(y0+s.ty))))
	yMax := int(min(float64(s.dstClip.Max.Y), max(float64(s.dstClip.Min.Y), math.Ceil(y1+s.ty))))
	return xMin, yMin, xMax, yMax
}

func (s *sprite) blit(dst []byte, width int) {
	det := s.ax*s.by - s.ay*s.bx
	if det == 0 {
		return
	}
	xMin, yMin, xMax, yMax := s.pixelBounds()
	left, top := float64(s.src.Min.X), float64(s.src.Min.Y)
	right, bottom := float64(s.src.Max.X), float64(s.src.Max.Y)
	effects := s.hasEffects()
	if xMin >= xMax || yMin >= yMax {
		return
	}
	if !effects && s.maskPic == nil && !s.opaque && s.blend == 0 &&
		s.ax == 1 && s.by == 1 && s.ay == 0 && s.bx == 0 &&
		s.tx == math.Trunc(s.tx) && s.ty == math.Trunc(s.ty) {
		s.blitTranslated(dst, width, image.Rect(xMin, yMin, xMax, yMax))
		return
	}
	dx, dy := s.by/det, -s.ay/det
	ex, ey := -s.bx/det, s.ax/det

	for y := yMin; y < yMax; y++ {
		screenX := float64(xMin) + 0.5 - s.tx
		screenY := float64(y) + 0.5 - s.ty
		sx, sy := dx*screenX+ex*screenY, dy*screenX+ey*screenY
		for x := xMin; x < xMax; x++ {
			if sx >= left && sx < right && sy >= top && sy < bottom {
				at := (int(sy)*s.pic.Width + int(sx)) * 4
				offset := (y*width + x) * 4
				src := s.pic.Pixels[at : at+4]
				if s.maskPic != nil {
					// uv_aux = (fragPos - maskOff + maskCenter)/maskSize，
					// CLAMP 到边缘；四通道相乘（Rust color *= sample_mask）。
					mx := int(math.Floor(float64(x) + 0.5 - float64(s.maskOffX) + float64(s.maskPic.CenterX)))
					my := int(math.Floor(float64(y) + 0.5 - float64(s.maskOffY) + float64(s.maskPic.CenterY)))
					mx = min(max(mx, 0), s.maskPic.Width-1)
					my = min(max(my, 0), s.maskPic.Height-1)
					mp := s.maskPic.Pixels[(my*s.maskPic.Width+mx)*4 : (my*s.maskPic.Width+mx)*4+4]
					var masked [4]byte
					for c := 0; c < 4; c++ {
						masked[c] = byte(uint32(src[c]) * uint32(mp[c]) / 255)
					}
					s.blendAt(dst[offset:offset+4], masked[:], effects)
				} else {
					s.blendAt(dst[offset:offset+4], src, effects)
				}
			}
			sx, sy = sx+dx, sy+dy
		}
	}
}

// Backdrops and unscaled character cuts are common even on frames forced
// onto the CPU by a single masked or subtractive sprite. Walk those rows
// directly and preserve blendAt's integer alpha and rounding.
func (s *sprite) blitTranslated(dst []byte, width int, clip image.Rectangle) {
	if s.alpha == 0 {
		return
	}
	srcX, srcY := clip.Min.X-int(s.tx), clip.Min.Y-int(s.ty)
	rowBytes := clip.Dx()*4
	for y := 0; y < clip.Dy(); y++ {
		srcStart := ((srcY+y)*s.pic.Width+srcX)*4
		dstStart := ((clip.Min.Y+y)*width+clip.Min.X)*4
		in := s.pic.Pixels[srcStart:srcStart+rowBytes]
		out := dst[dstStart:dstStart+rowBytes]
		for i := 0; i < rowBytes; i += 4 {
			a := int32(in[i+3])*s.alpha/255
			switch a {
			case 0:
			case 255:
				copy(out[i:i+4], in[i:i+4])
			default:
				out[i] = byte(mixByte(int32(out[i]), int32(in[i]), a))
				out[i+1] = byte(mixByte(int32(out[i+1]), int32(in[i+1]), a))
				out[i+2] = byte(mixByte(int32(out[i+2]), int32(in[i+2]), a))
			}
		}
	}
}

func (s *sprite) blendAt(dst, src []byte, effects bool) {
	a := int32(src[3]) * s.alpha / 255
	// OBJECT.ALPHA_TEST: discard fragments whose final alpha is 0
	// (sprite.wgsl tests color.a < 1/255 in float space; in the byte-domain
	// compositor that is exactly alpha 0).
	if s.alphaTest && a == 0 {
		return
	}
	if s.opaque {
		// OBJECT.ALPHA_BLEND=0: BlendState::NONE overwrites the target RGB
		// and ignores the object blend mode.
		s.writeOpaque(dst, src, effects)
		return
	}
	if a == 0 {
		return
	}
	if a == 255 && s.blend == 0 && !effects {
		copy(dst, src)
		return
	}
	// Shader luminance is taken on the original RGB before modifying the
	// channels. Use fixed point here so the fallback need not allocate colors.
	var luminance int32
	if effects {
		luminance = (int32(src[2])*2989 + int32(src[1])*5886 + int32(src[0])*1145) / 10000
	}
	for c := 0; c < 3; c++ {
		channel, under := s.effectChannel(src, c, luminance, effects), int32(dst[c])
		switch s.blend {
		case 1:
			dst[c] = byte(min(255, under+channel*a/255))
		case 2:
			dst[c] = byte(max(0, under-channel*a/255))
		case 3:
			dst[c] = byte(mixByte(under, under*channel/255, a))
		case 4:
			dst[c] = byte(mixByte(under, 255-(255-under)*(255-channel)/255, a))
		default:
			dst[c] = byte(mixByte(under, channel, a))
		}
	}
}

func clampByte(n int32) int32 {
	return min(255, max(0, n))
}

func mixByte(from, to, rate int32) int32 {
	return (from*(255-rate) + to*rate + 127) / 255
}
