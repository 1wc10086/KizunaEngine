// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"kizuna/enginego/brand/siglus/vm"
	"kizuna/enginego/core"
)

type object struct {
	file    string
	album   *album
	picture *picture
	kind    int32

	disp, layer, order, pattern          int32
	x, y, z, xRep, yRep, zRep            int32
	centerX, centerY, centerZ            int32
	centerRepX, centerRepY, centerRepZ   int32
	scaleX, scaleY, scaleZ               int32
	rotateX, rotateY, rotateZ            int32
	transparency, transparencyRep, blend int32
	clip, sourceClip                     [5]int32
	mono, reverse, bright, dark          int32
	colorRate                            int32
	color, colorAdd                      [3]int32
	wipeCopy, wipeErase                  int32
	world                                int32
	clickDisable                         int32
	// toneNo 是 TONECURVE_NO 属性（-1=不着色，与 Rust 默认一致）。可由脚本
	// 直接写属性，也可由 CREATE 文件名的 ?N 后缀带入，见 tonecurve.go。
	toneNo int32
	// 以下为 Rust globals 的对应标量（旧实现全部缺席，写读都丢）：
	// maskNo=-1 继承父级遮罩、任意其它值阻断继承（见 mask.go）；
	// fogUse/lightNo 供 3D/雾路径，2D 只存值；fVal 是 OBJECT.F 标量。
	maskNo     int32
	fogUse     int32
	culling    int32
	alphaTest  int32
	alphaBlend int32
	lightNo    int32
	fVal       int32
	hints      []int32

	// CHILD 子对象（Rust ObjectState.runtime.child_objects）。
	children     []*object
	childStrict  bool
	childSort    int32
	storedPos    [3]int32
	storedAxes   uint8
	extraRepeats [4][]int32 // X/Y/Z/TR repeat-list slots after the scalar alias

	// kind=1 矩形 / kind=3 字符串 / kind=5 数字 / kind=4 天气 的类型专属状态。
	text        string
	numberValue int64
	rect        [4]int32 // L,T,R,B
	rectColor   int32    // 打包 AARRGGBB 位模式
	// strParam follows Rust ObjectStringParam field order:
	// [0]mojiSize [1]spaceX [2]spaceY [3]mojiCnt [4]mojiColor(idx)
	// [5]shadowColor(idx) [6]fuchiColor(idx) [7]shadowMode
	// The command's optional arguments pass shadowMode before fuchiColor.
	strParam          [8]int32
	numParam          [6]int32 // keta/dispZero/dispSign/tumeruSign/spaceMod/space
	weather           weatherWork
	patternAlbumTried bool
	thumbNo           int32
	ganFile           string
	gan               ganState
	emote             *emoteObject
	movie             *movieObjectState
	mesh              *meshObjectState

	// 按钮状态（SET_BUTTON 等，见 button.go）。
	btnEnabled   bool
	btnNo        int32
	groupNo      int32
	actionNo     int32
	btnSeNo      int32
	decidedScn   string
	decidedCmd   string
	decidedZ     int32
	btnCut       int32
	btnState     int32
	btnPushKeep  bool
	btnAlphaTest int32
	btnHit       bool
	// btnPushed 是按下态：PressButton 置位、ReleaseButton 消费后清除；
	// GET_BUTTON_REAL_STATE 的 PUSH 即由它（或分组 pushedNo）得出。
	btnPushed bool
	// sysType/sysTypeOpt/btnMode 是 MWND 模板系统按钮的类型（WAKU.BTN.TYPE，
	// 见 waku.go）；普通 SET_BUTTON 按钮恒 0。decidedScn 非空时优先走用户
	// 命令回调（Rust push_object_button_decided_action 的优先级）。
	sysType, sysTypeOpt, btnMode int32
	// 模板按钮的 FRAME_ACTION 回调名（WAKU.BTN.FRAME_ACTION）：由 session 的
	// frame-action tick 按对象链触发（objectFrameAction 字段，见 frameaction 接入）。
	frameActScn, frameActCmd string
	// mwndBtnIdx 是 MWND 模板按钮在 buttonList 中的下标（-1=非模板按钮），
	// SYSCOM.SET_MWND_BTN_DISABLE 按它禁用命中（见 stage.mwndBtnOff）。
	mwndBtnIdx int32
}

func initialObject() object {
	o := object{
		scaleX: 1000, scaleY: 1000, scaleZ: 1000,
		transparency: 255, transparencyRep: 255,
		// Rust ObjectBaseState::default: alpha_test=1, alpha_blend=1.
		alphaTest: 1, alphaBlend: 1,
		world: -1, toneNo: -1, maskNo: -1, lightNo: -1, mwndBtnIdx: -1,
	}
	resetButton(&o)
	return o
}

func (o *object) objectSortAxis(axis int) int32 {
	if o.storedAxes&(1<<axis) != 0 {
		return o.storedPos[axis]
	}
	return [3]int32{o.x, o.y, o.z}[axis]
}

func (o *object) setObjectSortAxis(op int32, storedValue *int32) bool {
	axis := -1
	switch op {
	case vm.ELM_OBJECT_X:
		axis = 0
	case vm.ELM_OBJECT_Y:
		axis = 1
	case vm.ELM_OBJECT_Z:
		axis = 2
	}
	if axis < 0 {
		return false
	}
	bit := uint8(1 << axis)
	if storedValue == nil {
		changed := o.storedAxes&bit != 0
		o.storedAxes &^= bit
		return changed
	}
	changed := o.storedAxes&bit == 0 || o.storedPos[axis] != *storedValue
	o.storedAxes |= bit
	o.storedPos[axis] = *storedValue
	return changed
}

// resetKeepChildren is used by the embedded window setup and typed paths
// that retain the existing child tree.
func resetKeepChildren(o *object) {
	children, strict := o.children, o.childStrict
	*o = initialObject()
	o.children, o.childStrict = children, strict
}

// ensureRootObject 按既有根对象语义解析槽位：strict 越界或配置禁用时返回
// 默认值（handled=true），其余情况按需增长并初始化槽位对象。
func (r *Runtime) ensureRootObject(list *objectList, index int32, retForm int64) (*object, vm.Value, bool) {
	if index < 0 || index >= maxObjects || (list.strict && int(index) >= len(list.objects)) || !r.enabled(int(index)) {
		return nil, objectDefault(retForm), true
	}
	r.grow(list, int(index)+1)
	o := list.objects[index]
	if o == nil {
		initial := initialObject()
		o = &initial
		list.objects[index] = o
	}
	return o, vm.Value{}, false
}

func (r *Runtime) dispatchObject(list *objectList, stage, index, op int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	o, def, done := r.ensureRootObject(list, index, retForm)
	if done {
		return def, true
	}
	v, handled, clear := r.dispatchObjectValue(o, stage, index, op, nil, nil, overload, retForm, args)
	if clear {
		list.objects[index] = nil
	}
	return v, handled
}

// dispatchObjectValue 是根对象 / CHILD / MWND·BTNSELITEM 内嵌对象共用的
// 单对象分派。tail 是 op 之后的链尾（嵌套 CHILD 时才非空），chain 是完整
// 元素链（仅用于合成引用返回值）。第三个返回值表示调用方应清空槽位
// （INIT/FREE）；返回值对象本身由调用方负责回写/清空。
func (r *Runtime) dispatchObjectValue(o *object, stageIdx, objIdx, op int32, tail, chain []int32, overload, retForm int64, args []vm.Value) (vm.Value, bool, bool) {
	if ObjectRepeatAxis(op) >= 0 && len(tail) > 0 && tail[0] == vm.ElmArray {
		return vm.Value{}, false, false // session resolves the repeat-event slot
	}
	if field := o.property(op); field != nil {
		if len(args) == 1 && (overload == 1 || retForm == int64(vm.FM_VOID)) {
			n := intArg(args, 0)
			sortChanged := o.setObjectSortAxis(op, nil)
			// Rust stage.rs: writing OBJECT.ALPHA_TEST also mirrors the value
			// into obj.button.alpha_test (the button hit-test flag), even when
			// the stored value is unchanged.
			if op == vm.ELM_OBJECT_ALPHA_TEST {
				o.btnAlphaTest = n
			}
			if *field != n {
				*field = n
				if op == vm.ELM_OBJECT_PATNO {
					r.changePattern(o)
				}
				r.revision++
			} else if sortChanged {
				r.revision++
			}
			return vm.IntValue(0), true, false
		}
		return vm.IntValue(int64(*field)), true, false
	}

	if op == vm.ELM_OBJECT_CHILD {
		return r.dispatchObjectChild(o, stageIdx, objIdx, tail, chain, overload, retForm, args)
	}
	if v, handled := r.dispatchObjectButton(o, stageIdx, op, overload, args); handled {
		return v, true, false
	}
	if v, handled, clear := r.dispatchObjectKind(o, stageIdx, objIdx, op, overload, retForm, args); handled {
		return v, true, clear
	}

	clearObject := false
	switch op {
	case vm.ELM_OBJECT_CREATE, vm.ELM_OBJECT_CHANGE_FILE:
		file, ok := stringArg(args, 0)
		if ok && op == vm.ELM_OBJECT_CREATE {
			r.createPicture(o, file, overload, args)
		} else if ok && o.kind == 2 {
			r.bindPicture(o, file)
			r.markPictureSeen(o.file)
		} else if ok && o.kind == 12 {
			// CHANGE_FILE 对 E-mote：原版 restruct_type 的 kind 12 分支会
			// 重建玩家并分配新渲染目标（不重播时间线）。这里清槽位、丢旧
			// picture，再按新描述符重载；加载失败时对象不可见但不崩。
			o.file = file
			o.picture = nil
			if e := o.emote; e != nil {
				clear(e.timelines[:])
				clear(e.timelineOptions[:])
				// 重载失败时不得继续渲染旧模型（原版 restruct 后 packet 缺失
				// 即不可见），所以先摘掉旧玩家与 spare。
				e.player, e.spare = nil, nil
			}
			r.loadEmote(o)
		} else if ok && (o.kind == 8 || o.kind == 11) {
			// Rust change_file 先 free_type 清后端、file_path 只存参数串，
			// restruct_type 再按既存 thumb_save_no 重载缩略图（参数文件名
			// 不是缩略图编号，不换图号）。未命中时对象留空图但类型/编号不变。
			o.file = file
			o.album, o.picture = nil, nil
			r.bindThumb(o)
		} else if ok && (o.kind == 3 || o.kind == 5) {
			o.file = file
		}
	case vm.ELM_OBJECT_INIT:
		clearObject = true
	case vm.ELM_OBJECT_FREE:
		// FREE runs init_type, preserving the object's position and subtree.
		// INIT below the same slot is the operation that releases children.
		o.kind, o.file, o.album, o.picture = 0, "", nil, nil
		o.emote, o.mesh, o.movie = nil, nil, nil
		o.ganFile, o.gan = "", ganState{}
		o.patternAlbumTried = false
		o.strParam = [8]int32{}
		o.text = ""
		o.numParam = [6]int32{}
		o.numberValue = 0
		o.rect, o.rectColor = [4]int32{}, 0
		o.thumbNo = -1
		o.weather = weatherWork{}
	case vm.ELM_OBJECT_INIT_PARAM:
		// init_param_like preserves the typed payload and children, but
		// clears GAN along with the object's ordinary render parameters.
		reset := initialObject()
		reset.kind, reset.file, reset.album, reset.picture = o.kind, o.file, o.album, o.picture
		reset.children, reset.childStrict = o.children, o.childStrict
		reset.text, reset.strParam = o.text, o.strParam
		reset.rect, reset.rectColor = o.rect, o.rectColor
		reset.numberValue, reset.numParam = o.numberValue, o.numParam
		reset.weather, reset.patternAlbumTried = o.weather, o.patternAlbumTried
		reset.thumbNo, reset.emote, reset.mesh, reset.movie = o.thumbNo, o.emote, o.mesh, o.movie
		*o = reset
		if o.album != nil {
			r.changePattern(o)
		}
	case vm.ELM_OBJECT_SET_POS:
		o.x, o.y = intArg(args, 0), intArg(args, 1)
		o.storedAxes &^= 3
		if len(args) >= 3 {
			o.z = intArg(args, 2)
			o.storedAxes &^= 4
		}
	case vm.ELM_OBJECT_SET_SCALE:
		o.scaleX, o.scaleY = intArg(args, 0), intArg(args, 1)
		if len(args) >= 3 {
			o.scaleZ = intArg(args, 2)
		}
	case vm.ELM_OBJECT_SET_ROTATE:
		o.rotateX, o.rotateY, o.rotateZ = intArg(args, 0), intArg(args, 1), intArg(args, 2)
	case vm.ELM_OBJECT_SET_CENTER, vm.ELM_OBJECT_SET_CENTER_REP:
		if op == vm.ELM_OBJECT_SET_CENTER {
			o.centerX, o.centerY, o.centerZ = intArg(args, 0), intArg(args, 1), intArg(args, 2)
		} else {
			o.centerRepX, o.centerRepY, o.centerRepZ = intArg(args, 0), intArg(args, 1), intArg(args, 2)
		}
	case vm.ELM_OBJECT_SET_CLIP, vm.ELM_OBJECT_SET_SRC_CLIP:
		clip := [5]int32{intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3), intArg(args, 4)}
		if op == vm.ELM_OBJECT_SET_CLIP {
			o.clip = clip
		} else {
			o.sourceClip = clip
		}
	case vm.ELM_OBJECT_GET_SIZE_X, vm.ELM_OBJECT_GET_SIZE_Y, vm.ELM_OBJECT_GET_SIZE_Z:
		pat := int32(0)
		if overload == 1 {
			pat = max(0, intArg(args, 0))
		}
		if o.kind == 4 || o.kind == 5 {
			r.ensurePatternAlbum(o)
		}
		w, h := o.pictureSize(pat)
		n := 0
		switch op {
		case vm.ELM_OBJECT_GET_SIZE_X:
			n = w
		case vm.ELM_OBJECT_GET_SIZE_Y:
			n = h
		}
		return vm.IntValue(int64(n)), true, false
	case vm.ELM_OBJECT_GET_TYPE:
		return vm.IntValue(int64(o.kind)), true, false
	case vm.ELM_OBJECT_GET_FILE_NAME:
		return vm.StrValue(o.file), true, false
	case vm.ELM_OBJECT_GET_PAT_CNT:
		if o.kind == 4 || o.kind == 5 {
			r.ensurePatternAlbum(o)
		}
		count := 0
		if o.album != nil {
			count = len(o.album.frames)
		}
		return vm.IntValue(int64(count)), true, false
	case vm.ELM_OBJECT_GET_PIXEL_COLOR_A, vm.ELM_OBJECT_GET_PIXEL_COLOR_B,
		vm.ELM_OBJECT_GET_PIXEL_COLOR_G, vm.ELM_OBJECT_GET_PIXEL_COLOR_R:
		return vm.IntValue(int64(o.pixel(op, intArg(args, 0), intArg(args, 1)))), true, false
	default:
		return vm.Value{}, false, false
	}
	r.revision++
	return vm.IntValue(0), true, clearObject
}

func objectDefault(retForm int64) vm.Value {
	if retForm == int64(vm.FM_STR) {
		return vm.StrValue("")
	}
	return vm.IntValue(0)
}

func (r *Runtime) createPicture(o *object, descriptor string, overload int64, args []vm.Value) {
	// CREATE performs a recursive reinit. Keeping stale children here
	// leaves the previous picture's expression and effect layers visible.
	*o = initialObject()
	if descriptor == "" {
		return
	}
	name, tone := splitToneSuffix(descriptor)
	if tone > 0 {
		o.toneNo = tone
	}
	o.kind = 2
	if overload >= 1 || len(args) >= 2 {
		o.disp = intArg(args, 1)
	}
	if overload >= 2 || len(args) >= 4 {
		o.x, o.y = intArg(args, 2), intArg(args, 3)
	}
	if overload >= 3 || len(args) >= 5 {
		o.pattern = intArg(args, 4)
	}
	r.bindPicture(o, name)
	r.markPictureSeen(o.file)
}

func (r *Runtime) bindPicture(o *object, name string) {
	a, p, err := r.store.load(name, o.pattern)
	if err != nil {
		o.file, o.album, o.picture = "", nil, nil
		core.Logf("siglus: OBJECT picture %q PATNO=%d: %v", name, o.pattern, err)
		return
	}
	o.file, o.album, o.picture = name, a, p
}

// rectSize 返回矩形宽高（Rust 创建时 clamp 到 1..32767）。
func (o *object) rectSize() (int, int) {
	dx := int64(o.rect[2]) - int64(o.rect[0])
	dy := int64(o.rect[3]) - int64(o.rect[1])
	w := int(max(1, min(32767, max(dx, -dx))))
	h := int(max(1, min(32767, max(dy, -dy))))
	return w, h
}

func abs32(n int32) int32 {
	if n < 0 {
		return -n
	}
	return n
}

func (o *object) pictureSize(pattern int32) (int, int) {
	if o.kind == 1 {
		return o.rectSize()
	}
	if o.album == nil {
		if o.picture != nil {
			return o.picture.OriginalWidth, o.picture.OriginalHeight
		}
		return 0, 0
	}
	if pattern < 0 || int(pattern) >= len(o.album.frames) {
		return 0, 0
	}
	if g00 := o.album.g00; g00 != nil {
		cut := g00.Cuts[pattern]
		return int(cut.Width), int(cut.Height)
	}
	if pic := o.album.frames[pattern]; pic != nil {
		return pic.OriginalWidth, pic.OriginalHeight
	}
	return 0, 0
}

func (r *Runtime) changePattern(o *object) {
	if o.album == nil || o.kind == 4 || o.kind == 5 {
		return
	}
	pic, err := r.store.frame(o.album, o.pattern)
	if err != nil {
		core.Logf("siglus: OBJECT.PATNO %s: %v", o.file, err)
		return
	}
	o.picture = pic
}

func (o *object) pixel(op, x, y int32) byte {
	p := o.picture
	if p == nil || x < 0 || y < 0 || int(x) >= p.Width || int(y) >= p.Height {
		return 0
	}
	i := (int(y)*p.Width + int(x)) * 4
	switch op {
	case vm.ELM_OBJECT_GET_PIXEL_COLOR_R:
		return p.Pixels[i+2]
	case vm.ELM_OBJECT_GET_PIXEL_COLOR_G:
		return p.Pixels[i+1]
	case vm.ELM_OBJECT_GET_PIXEL_COLOR_A:
		return p.Pixels[i+3]
	default:
		return p.Pixels[i]
	}
}

func (o *object) property(op int32) *int32 {
	switch op {
	case vm.ELM_OBJECT_DISP:
		return &o.disp
	case vm.ELM_OBJECT_PATNO:
		return &o.pattern
	case vm.ELM_OBJECT_LAYER:
		return &o.layer
	case vm.ELM_OBJECT_ORDER:
		return &o.order
	case vm.ELM_OBJECT_X:
		return &o.x
	case vm.ELM_OBJECT_Y:
		return &o.y
	case vm.ELM_OBJECT_Z:
		return &o.z
	case vm.ELM_OBJECT_X_REP:
		return &o.xRep
	case vm.ELM_OBJECT_Y_REP:
		return &o.yRep
	case vm.ELM_OBJECT_Z_REP:
		return &o.zRep
	case vm.ELM_OBJECT_CENTER_X:
		return &o.centerX
	case vm.ELM_OBJECT_CENTER_Y:
		return &o.centerY
	case vm.ELM_OBJECT_CENTER_Z:
		return &o.centerZ
	case vm.ELM_OBJECT_CENTER_REP_X:
		return &o.centerRepX
	case vm.ELM_OBJECT_CENTER_REP_Y:
		return &o.centerRepY
	case vm.ELM_OBJECT_CENTER_REP_Z:
		return &o.centerRepZ
	case vm.ELM_OBJECT_SCALE_X:
		return &o.scaleX
	case vm.ELM_OBJECT_SCALE_Y:
		return &o.scaleY
	case vm.ELM_OBJECT_SCALE_Z:
		return &o.scaleZ
	case vm.ELM_OBJECT_ROTATE_X:
		return &o.rotateX
	case vm.ELM_OBJECT_ROTATE_Y:
		return &o.rotateY
	case vm.ELM_OBJECT_ROTATE_Z:
		return &o.rotateZ
	case vm.ELM_OBJECT_TR:
		return &o.transparency
	case vm.ELM_OBJECT_TR_REP:
		return &o.transparencyRep
	case vm.ELM_OBJECT_CLIP_USE:
		return &o.clip[0]
	case vm.ELM_OBJECT_CLIP_LEFT:
		return &o.clip[1]
	case vm.ELM_OBJECT_CLIP_TOP:
		return &o.clip[2]
	case vm.ELM_OBJECT_CLIP_RIGHT:
		return &o.clip[3]
	case vm.ELM_OBJECT_CLIP_BOTTOM:
		return &o.clip[4]
	case vm.ELM_OBJECT_SRC_CLIP_USE:
		return &o.sourceClip[0]
	case vm.ELM_OBJECT_SRC_CLIP_LEFT:
		return &o.sourceClip[1]
	case vm.ELM_OBJECT_SRC_CLIP_TOP:
		return &o.sourceClip[2]
	case vm.ELM_OBJECT_SRC_CLIP_RIGHT:
		return &o.sourceClip[3]
	case vm.ELM_OBJECT_SRC_CLIP_BOTTOM:
		return &o.sourceClip[4]
	case vm.ELM_OBJECT_BLEND:
		return &o.blend
	case vm.ELM_OBJECT_MONO:
		return &o.mono
	case vm.ELM_OBJECT_REVERSE:
		return &o.reverse
	case vm.ELM_OBJECT_BRIGHT:
		return &o.bright
	case vm.ELM_OBJECT_DARK:
		return &o.dark
	case vm.ELM_OBJECT_COLOR_RATE:
		return &o.colorRate
	case vm.ELM_OBJECT_COLOR_R, vm.ELM_OBJECT_COLOR_G, vm.ELM_OBJECT_COLOR_B:
		return &o.color[op-vm.ELM_OBJECT_COLOR_R]
	case vm.ELM_OBJECT_COLOR_ADD_R, vm.ELM_OBJECT_COLOR_ADD_G, vm.ELM_OBJECT_COLOR_ADD_B:
		return &o.colorAdd[op-vm.ELM_OBJECT_COLOR_ADD_R]
	case vm.ELM_OBJECT_WIPE_COPY:
		return &o.wipeCopy
	case vm.ELM_OBJECT_WIPE_ERASE:
		return &o.wipeErase
	case vm.ELM_OBJECT_WORLD:
		return &o.world
	case vm.ELM_OBJECT_CLICK_DISABLE:
		return &o.clickDisable
	case vm.ELM_OBJECT_TONECURVE_NO:
		return &o.toneNo
	case vm.ELM_OBJECT_MASK_NO:
		return &o.maskNo
	case vm.ELM_OBJECT_FOG_USE:
		return &o.fogUse
	case vm.ELM_OBJECT_CULLING:
		return &o.culling
	case vm.ELM_OBJECT_ALPHA_TEST:
		return &o.alphaTest
	case vm.ELM_OBJECT_ALPHA_BLEND:
		return &o.alphaBlend
	case vm.ELM_OBJECT_LIGHT_NO:
		return &o.lightNo
	case vm.ELM_OBJECT_F:
		return &o.fVal
	}
	return nil
}
