// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"fmt"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/vm"
)

// 对象类型扩展（Rust ObjectState.object_type）：
//   0=无 1=矩形 2=图片(既有 CREATE) 3=字符串 4=天气 5=数字
//   6=网格 7=广告牌 8=存档缩略图 9=影片 10=捕获 11=捕获缩略图 12=Emote
// 矩形/字符串/数字完整建模 props；天气/影片/Emote/网格等只记录类型与
// 文件/位置参数（无渲染后端，见报告 stub 说明）。

func i64Arg(args []vm.Value, pos int) int64 {
	if pos < len(args) {
		if v, ok := args[pos].AsI64(); ok {
			return v
		}
	}
	return 0
}

// solidPicture 创建 1x1 纯色图片（矩形对象以仿射拉伸渲染，见 render.go）。
// 像素按既有 BGRA 顺序存。
func (r *Runtime) solidPicture(argb int32) *picture {
	u := uint32(argb)
	// BGRA 顺序：byte0=B,1=G,2=R,3=A（与 fromImage 的 R/B 交换后一致）。
	pixels := []byte{byte(u & 0xFF), byte((u >> 8) & 0xFF), byte((u >> 16) & 0xFF), byte((u >> 24) & 0xFF)}
	return r.store.newPicture(format.G00Frame{
		Width: 1, Height: 1, OriginalWidth: 1, OriginalHeight: 1,
		Pixels: pixels,
	})
}

func (r *Runtime) createRect(o *object, args []vm.Value) {
	if len(args) < 8 {
		return
	}
	*o = initialObject()
	o.kind = 1
	o.rect = [4]int32{intArg(args, 0), intArg(args, 1), intArg(args, 2), intArg(args, 3)}
	rr := clampByte(intArg(args, 4))
	gg := clampByte(intArg(args, 5))
	bb := clampByte(intArg(args, 6))
	aa := clampByte(intArg(args, 7))
	o.rectColor = int32(uint32(aa)<<24 | uint32(rr)<<16 | uint32(gg)<<8 | uint32(bb))
	if len(args) >= 9 {
		o.disp = intArg(args, 8)
	}
	if len(args) >= 11 {
		o.x, o.y = intArg(args, 9), intArg(args, 10)
	}
	o.picture = r.solidPicture(o.rectColor)
}

// createTypedCreate 处理 4/6/7/8/9/10/11/12 类创建的参数子集：
// (file[, disp, x, y])，存档缩略图类为 (no[, disp, x, y])，捕获为 (disp[, x, y])。
func (r *Runtime) createTypedCreate(o *object, kind int32, args []vm.Value) {
	resetKeepChildren(o)
	o.kind = kind
	o.numberValue = 0
	o.text = ""
	switch kind {
	case 8, 11: // SAVE_THUMB / CAPTURE_THUMB：首参为编号
		o.thumbNo = intArg(args, 0)
		if len(args) >= 2 {
			o.disp = intArg(args, 1)
		}
		// Rust parse_thumb_object_create_params 把 disp 归一为 0/1。
		if o.disp != 0 {
			o.disp = 1
		}
		if len(args) >= 4 {
			o.x, o.y = intArg(args, 2), intArg(args, 3)
		}
	case 10: // CAPTURE：首参起为 disp,x,y（CREATE_FROM_CAPTURE_FILE 走 file 分支）
		if file, ok := stringArg(args, 0); ok && o.file == "" {
			o.file = file
		}
		if len(args) >= 1 {
			o.disp = intArg(args, 0)
		}
		if len(args) >= 3 {
			o.x, o.y = intArg(args, 1), intArg(args, 2)
		}
	default:
		if file, ok := stringArg(args, 0); ok {
			o.file = file
		}
		if len(args) >= 2 {
			o.disp = intArg(args, 1)
		}
		if len(args) >= 4 {
			o.x, o.y = intArg(args, 2), intArg(args, 3)
		}
	}
}

// dispatchObjectKind 处理类型专属创建与字符串、数字、GAN、影片与 Emote 表单。
// 变异时负责 revision++（调用方不再重复累加）。
func (r *Runtime) dispatchObjectKind(o *object, stageIdx, objIdx, op int32, overload, retForm int64, args []vm.Value) (vm.Value, bool, bool) {
	handled := func() (vm.Value, bool, bool) {
		r.revision++
		return vm.IntValue(0), true, false
	}
	switch op {
	case vm.ELM_OBJECT_CREATE_RECT:
		r.createRect(o, args)
		return handled()
	case vm.ELM_OBJECT_CREATE_STRING:
		text, ok := stringArg(args, 0)
		if !ok {
			return vm.IntValue(0), true, false
		}
		*o = initialObject()
		o.kind = 3
		o.text = text
		cfg := r.mwndRender
		o.strParam = [8]int32{12, 0, 0, 0, cfg.mojiColor, cfg.shadowColor, cfg.fuchiColor, -1}
		if len(args) >= 2 {
			o.disp = intArg(args, 1)
		}
		if len(args) >= 4 {
			o.x, o.y = intArg(args, 2), intArg(args, 3)
		}
		return handled()
	case vm.ELM_OBJECT_CREATE_NUMBER:
		if _, ok := stringArg(args, 0); !ok {
			return vm.IntValue(0), true, false
		}
		r.createTypedCreate(o, 5, args)
		return handled()
	case vm.ELM_OBJECT_CREATE_WEATHER:
		if _, ok := stringArg(args, 0); !ok {
			return vm.IntValue(0), true, false
		}
		r.createTypedCreate(o, 4, args)
		if o.disp != 0 {
			o.disp = 1
		}
		return handled()
	case vm.ELM_OBJECT_CREATE_MESH:
		r.createMeshObject(o, args, overload)
		return handled()
	case vm.ELM_OBJECT_CREATE_BILLBOARD:
		r.createBillboard(o, args, overload)
		return handled()
	case vm.ELM_OBJECT_CREATE_SAVE_THUMB:
		r.createTypedCreate(o, 8, args)
		r.bindThumb(o)
		return handled()
	case vm.ELM_OBJECT_CREATE_CAPTURE_THUMB:
		r.createTypedCreate(o, 11, args)
		r.bindThumb(o)
		return handled()
	case vm.ELM_OBJECT_CREATE_CAPTURE:
		r.createTypedCreate(o, 10, args)
		// 绑 CAPTURE_FOR_OBJECT 的当前捕获图（无图时对象无 picture 不可见，
		// 与 Rust 无捕获时 CREATE_CAPTURE 的空对象一致）。
		if r.captureForObjectPic != nil {
			o.picture, o.album = r.captureForObjectPic, nil
		}
		return handled()
	case vm.ELM_OBJECT_CREATE_FROM_CAPTURE_FILE:
		resetKeepChildren(o)
		o.kind = 10
		if file, ok := stringArg(args, 0); ok {
			o.file = file
			r.bindCaptureFile(o, file)
		}
		return handled()
	case vm.ELM_OBJECT_CREATE_MOVIE, vm.ELM_OBJECT_CREATE_MOVIE_LOOP,
		vm.ELM_OBJECT_CREATE_MOVIE_WAIT, vm.ELM_OBJECT_CREATE_MOVIE_WAIT_KEY:
		v, ok := r.createMovieObject(o, stageIdx, objIdx, op, overload, retForm, args)
		return v, ok, false
	case vm.ELM_OBJECT_CREATE_EMOTE:
		r.createEmote(o, args)
		return handled()
	case vm.ELM_OBJECT_CREATE_COPY_FROM:
		if elm, ok := firstElementArg(args); ok {
			if src := r.resolveObjectElement(elm); src != nil {
				if cloned := cloneObjectTree(src); cloned != nil {
					*o = *cloned
				}
				if o.emote != nil {
					o.emote = o.emote.clone()
					o.picture = nil
				}
				if o.mesh != nil {
					// 网格状态深拷贝（asset 只读共享）：烘焙图与 tick 时钟不与
					// 源对象共享，复制后重新光栅。
					m := *o.mesh
					m.spare = nil
					m.hasRaster = false
					m.lastKey = ""
					m.clock = 0
					o.mesh = &m
					o.picture = nil
				}
				return handled()
			}
		}
		return vm.IntValue(0), true, false
	case vm.ELM_OBJECT_EXIST_TYPE:
		return vm.IntValue(boolToInt(o.kind != 0)), true, false
	case vm.ELM_OBJECT_GET_ELEMENT_NAME:
		return vm.StrValue(fmt.Sprintf("stage[%d].object[%d]", stageIdx, objIdx)), true, false
	case vm.ELM_OBJECT_SET_STRING:
		if s, ok := stringArg(args, 0); ok {
			o.text = s
		}
		return handled()
	case vm.ELM_OBJECT_GET_STRING:
		return vm.StrValue(o.text), true, false
	case vm.ELM_OBJECT_SET_STRING_PARAM:
		// Rust obj_set_string_param：参数顺序是 size,spaceX,spaceY,cnt,
		// mojiColor,shadowColor,shadowMode,fuchiColor；fuchi 只在 al_id=1
		// 时读取（旧实现按位置直拷，导致结构里 fuchi/shadowMode 槽位互换）。
		// 颜色类字段每次从默认值起算再按参数覆盖（C++ 从 Gp_ini->mwnd 起）。
		for i := 0; i < 4 && i < len(args); i++ {
			if n, ok := args[i].AsI64(); ok {
				o.strParam[i] = int32(n)
			}
		}
		cfg := r.mwndRender
		moji, shadow, fuchi, shadowMode := cfg.mojiColor, cfg.shadowColor, cfg.fuchiColor, int32(-1)
		if overload == 0 || overload == 1 {
			if len(args) > 4 {
				if n, ok := args[4].AsI64(); ok {
					moji = int32(n)
				}
			}
			if len(args) > 5 {
				if n, ok := args[5].AsI64(); ok {
					shadow = int32(n)
				}
			}
			if len(args) > 6 {
				if n, ok := args[6].AsI64(); ok {
					shadowMode = int32(n)
				}
			}
		}
		if overload == 1 && len(args) > 7 {
			if n, ok := args[7].AsI64(); ok {
				fuchi = int32(n)
			}
		}
		o.strParam[4] = moji
		o.strParam[5] = shadow
		o.strParam[6] = fuchi
		o.strParam[7] = shadowMode
		return handled()
	case vm.ELM_OBJECT_SET_NUMBER:
		if len(args) != 0 {
			if value, ok := args[0].AsI64(); ok {
				o.numberValue = value
			}
		}
		return handled()
	case vm.ELM_OBJECT_GET_NUMBER:
		return vm.IntValue(o.numberValue), true, false
	case vm.ELM_OBJECT_SET_NUMBER_PARAM:
		for i := 0; i < len(o.numParam) && i < len(args); i++ {
			if n, ok := args[i].AsI64(); ok {
				o.numParam[i] = int32(n)
			}
		}
		return handled()
	case vm.ELM_OBJECT_SET_WEATHER_PARAM_TYPE_A:
		if o.kind == 4 {
			r.setWeather(o, 1, args)
		}
		return handled()
	case vm.ELM_OBJECT_SET_WEATHER_PARAM_TYPE_B:
		if o.kind == 4 {
			r.setWeather(o, 2, args)
		}
		return handled()
	case vm.ELM_OBJECT_SET_CHILD_SORT_TYPE_DEFAULT:
		o.childSort = 0
		return handled()
	case vm.ELM_OBJECT_SET_CHILD_SORT_TYPE_TEST:
		o.childSort = 1
		return handled()
	case vm.ELM_OBJECT_LOAD_GAN:
		if name, ok := stringArg(args, 0); ok {
			r.loadGAN(o, name)
		}
		return handled()
	case vm.ELM_OBJECT_START_GAN:
		set := int32(0)
		loop, real := true, false
		if overload == 0 || overload == 1 {
			set = intArg(args, 0)
			if len(args) > 1 {
				loop = intArg(args, 1) != 0
			}
			real = overload == 1 && intArg(args, 2) != 0
		}
		o.gan.start(set, loop, real, &r.ganClock)
		return handled()
	case vm.ELM_OBJECT_ADD_HINTS:
		for _, a := range args {
			if n, ok := a.AsI64(); ok {
				o.hints = append(o.hints, int32(n))
			}
		}
		return handled()
	case vm.ELM_OBJECT_CLEAR_HINTS:
		o.hints = o.hints[:0]
		return handled()
	case vm.ELM_OBJECT_PAUSE_MOVIE, vm.ELM_OBJECT_RESUME_MOVIE, vm.ELM_OBJECT_SEEK_MOVIE,
		vm.ELM_OBJECT_END_MOVIE_LOOP, vm.ELM_OBJECT_SET_MOVIE_AUTO_FREE,
		vm.ELM_OBJECT_WAIT_MOVIE, vm.ELM_OBJECT_WAIT_MOVIE_KEY,
		vm.ELM_OBJECT_GET_MOVIE_SEEK_TIME, vm.ELM_OBJECT_CHECK_MOVIE:
		v, ok := r.movieOp(o, stageIdx, objIdx, op, retForm, args)
		return v, ok, false
	default:
		value, ok := r.emoteCommand(o, op, overload, retForm, args)
		return value, ok, false
	}
}

// childObjectAt 沿 CHILD 路径取（或按需新建）子对象。
// 路径为空时返回根对象本身。create 时槽位用 ensureChildObject 语义
// （新槽 disp=1，与 CHILD 访问时 Rust 的行为一致）。
func (r *Runtime) childObjectAt(stageIdx, objIdx int32, path []int32, create bool) *object {
	if stageIdx < 0 || int(stageIdx) >= stageCount || objIdx < 0 || int(objIdx) >= maxObjects {
		return nil
	}
	list := &r.lists[stageIdx]
	if int(objIdx) >= len(list.objects) {
		return nil
	}
	o := list.objects[objIdx]
	if o == nil {
		return nil
	}
	for _, ci := range path {
		if ci < 0 || int(ci) >= maxChildren {
			return nil
		}
		if int(ci) >= len(o.children) || o.children[ci] == nil {
			if !create {
				return nil
			}
			growChildren(o, int(ci)+1)
			o.children[ci] = ensureChildObject(o, int(ci))
		}
		o = o.children[ci]
	}
	return o
}

// ObjectChildProp 读取 CHILD 路径对象标量属性。path 为空等价 ObjectProp。
func (r *Runtime) ObjectChildProp(stageIdx, objIdx int32, path []int32, op int32) (int64, bool) {
	o := r.childObjectAt(stageIdx, objIdx, path, false)
	if o == nil {
		return 0, false
	}
	field := o.property(op)
	if field == nil {
		return 0, false
	}
	return int64(*field), true
}

// SetObjectChildProp 写入 CHILD 路径对象标量属性（按需新建子槽）。
// strict 根对象越界时与 SetObjectProp 一致拒绝。
func (r *Runtime) SetObjectChildProp(stageIdx, objIdx int32, path []int32, op int32, value int64) bool {
	return r.setObjectChildProp(stageIdx, objIdx, path, op, value, nil)
}

// SetObjectChildEventProp keeps the authored IntEvent value separate from
// its animated value: the native axis sort reads the former.
func (r *Runtime) SetObjectChildEventProp(stageIdx, objIdx int32, path []int32, op, value, stored int32) bool {
	return r.setObjectChildProp(stageIdx, objIdx, path, op, int64(value), &stored)
}

// FinishObjectEvent commits the terminal value to a live object, without
// creating a slot when the script has already removed that object.
func (r *Runtime) FinishObjectEvent(stageIdx, objIdx int32, path []int32, op, value int32) {
	r.finishObjectEvent(r.childObjectAt(stageIdx, objIdx, path, false), op, value)
}

func (r *Runtime) finishObjectEvent(o *object, op, value int32) {
	if o == nil {
		return
	}
	field := o.property(op)
	if field == nil {
		return
	}
	position := op == vm.ELM_OBJECT_X || op == vm.ELM_OBJECT_Y || op == vm.ELM_OBJECT_Z
	sortChanged := o.setObjectSortAxis(op, nil)
	if position && !sortChanged {
		return // a direct SET_POS or scalar write replaced the animation
	}
	if *field == value && !sortChanged {
		return
	}
	*field = value
	if op == vm.ELM_OBJECT_PATNO {
		r.changePattern(o)
	}
	r.revision++
}

func (r *Runtime) setObjectChildProp(stageIdx, objIdx int32, path []int32, op int32, value int64, stored *int32) bool {
	if stageIdx < 0 || int(stageIdx) >= stageCount || objIdx < 0 || int(objIdx) >= maxObjects {
		return false
	}
	list := &r.lists[stageIdx]
	if list.strict && int(objIdx) >= len(list.objects) {
		return false
	}
	if !r.enabled(int(objIdx)) {
		return false
	}
	r.grow(list, int(objIdx)+1)
	if list.objects[objIdx] == nil {
		initial := initialObject()
		list.objects[objIdx] = &initial
	}
	return r.setObjectScalar(r.childObjectAt(stageIdx, objIdx, path, true), op, value, stored)
}

func (r *Runtime) setObjectScalar(o *object, op int32, value int64, stored *int32) bool {
	if o == nil {
		return false
	}
	field := o.property(op)
	if field == nil {
		return false
	}
	n := int32(value)
	sortChanged := o.setObjectSortAxis(op, stored)
	if *field != n {
		*field = n
		if op == vm.ELM_OBJECT_PATNO {
			r.changePattern(o)
		}
		r.revision++
	} else if sortChanged {
		r.revision++
	}
	return true
}

// ObjectProp 读取根对象标量属性（经 property() 表；op 为 ELM_OBJECT_* 码）。
// stageIdx 映射：0=back,1=front,2=next。槽位为空或 op 非标量时返回 false。
func (r *Runtime) ObjectProp(stageIdx, objIdx int32, op int32) (int64, bool) {
	if stageIdx < 0 || int(stageIdx) >= stageCount || objIdx < 0 || int(objIdx) >= maxObjects {
		return 0, false
	}
	list := &r.lists[stageIdx]
	if int(objIdx) >= len(list.objects) {
		return 0, false
	}
	o := list.objects[objIdx]
	if o == nil {
		return 0, false
	}
	field := o.property(op)
	if field == nil {
		return 0, false
	}
	return int64(*field), true
}

// SetObjectProp 写入根对象标量属性（按需创建槽位；strict 越界/配置禁用/op
// 非标量时返回 false）。PATNO 变更会同步切换图片帧。
func (r *Runtime) SetObjectProp(stageIdx, objIdx int32, op int32, value int64) bool {
	if stageIdx < 0 || int(stageIdx) >= stageCount || objIdx < 0 || int(objIdx) >= maxObjects {
		return false
	}
	list := &r.lists[stageIdx]
	if list.strict && int(objIdx) >= len(list.objects) {
		return false
	}
	if !r.enabled(int(objIdx)) {
		return false
	}
	r.grow(list, int(objIdx)+1)
	o := list.objects[objIdx]
	if o == nil {
		initial := initialObject()
		o = &initial
		list.objects[objIdx] = o
	}
	field := o.property(op)
	if field == nil {
		return false
	}
	n := int32(value)
	sortChanged := o.setObjectSortAxis(op, nil)
	if *field != n {
		*field = n
		if op == vm.ELM_OBJECT_PATNO {
			r.changePattern(o)
		}
		r.revision++
	} else if sortChanged {
		r.revision++
	}
	return true
}
