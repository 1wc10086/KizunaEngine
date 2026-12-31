// SPDX-License-Identifier: MPL-2.0

package stage

import "kizuna/enginego/brand/siglus/vm"

// 子对象 / 内嵌对象列表的链式分派。
//
// 链形（与 Rust stage.rs parse_target + dispatch_object_op 一致）：
//   OBJECT[n].CHILD[m].<op>         tail=[ARRAY,m,op,...]，op 后可再跟 CHILD 链
//   OBJECT[n].CHILD.GET_SIZE/RESIZE tail=[OBJECTLIST_GET_SIZE|RESIZE]（3/4）
//   OBJECT[n].CHILD[m]              引用，或 al_id=1 时的赋值拷贝
// MWND.BUTTON/FACE/OBJECT 与 BTNSELITEM.OBJECT 的内嵌列表使用同一套尾形：
//   .<selector>[m].<op> / .<selector>.GET_SIZE|RESIZE / .<selector>[m] 引用

const maxChildren = 4096

func growChildren(o *object, n int) {
	if missing := n - len(o.children); missing > 0 {
		o.children = append(o.children, make([]*object, missing)...)
	}
}

func resizeChildren(o *object, count int32) {
	o.childStrict = true
	n := int(min(maxChildren, max(0, count)))
	growChildren(o, n)
	clear(o.children[n:])
	o.children = o.children[:n]
}

// ensureChildObject 创建子槽位对象。Rust 在 CHILD 访问时把新子对象 DISP 置 1
// （仅当未显式设置时）；Go 无显式设置跟踪，故只对刚创建的槽位置 1。
func ensureChildObject(o *object, idx int) *object {
	if o.children[idx] == nil {
		child := initialObject()
		child.disp = 1
		o.children[idx] = &child
	}
	return o.children[idx]
}

func firstElementArg(args []vm.Value) ([]int32, bool) {
	if len(args) == 0 {
		return nil, false
	}
	return args[0].AsElement()
}

// dispatchObjectChild 处理 op==ELM_OBJECT_CHILD 时的链尾分派。
func (r *Runtime) dispatchObjectChild(o *object, stageIdx, objIdx int32, tail, chain []int32, overload, retForm int64, args []vm.Value) (vm.Value, bool, bool) {
	if len(tail) == 1 {
		switch tail[0] {
		case vm.ELM_OBJECTLIST_GET_SIZE:
			return vm.IntValue(int64(len(o.children))), true, false
		case vm.ELM_OBJECTLIST_RESIZE:
			resizeChildren(o, intArg(args, 0))
			r.revision++
			return vm.IntValue(0), true, false
		}
		return vm.Value{}, false, false
	}
	if len(tail) < 2 || tail[0] != vm.ElmArray {
		return vm.Value{}, false, false
	}
	idx := tail[1]
	if idx < 0 || idx >= maxChildren || (o.childStrict && int(idx) >= len(o.children)) {
		return objectDefault(retForm), true, false
	}
	if len(tail) == 2 {
		// CHILD[m] 引用（或 al_id=1 赋值拷贝）。
		growChildren(o, int(idx)+1)
		ensureChildObject(o, int(idx))
		if overload == 1 {
			if elm, ok := firstElementArg(args); ok {
				if src := r.resolveObjectElement(elm); src != nil {
					o.children[idx] = src
					r.revision++
				}
			}
			return vm.IntValue(0), true, false
		}
		return reference(chain), true, false
	}
	growChildren(o, int(idx)+1)
	child := ensureChildObject(o, int(idx))
	v, handled, clear := r.dispatchObjectValue(child, stageIdx, idx, tail[2], tail[3:], chain, overload, retForm, args)
	if clear {
		o.children[idx] = nil
	}
	return v, handled, false
}

// dispatchEmbedded 处理 MWND/BTNSELITEM 内嵌对象列表的链尾：
// 空尾、[GET_SIZE|RESIZE]、[ARRAY,m] 引用、[ARRAY,m,op,...] 项操作。
func (r *Runtime) dispatchEmbedded(list *[]*object, strict *bool, stageIdx int32, tail, chain []int32, overload, retForm int64, args []vm.Value) (vm.Value, bool) {
	if len(tail) == 0 {
		return vm.IntValue(0), true
	}
	if len(tail) == 1 {
		switch tail[0] {
		case vm.ELM_OBJECTLIST_GET_SIZE:
			return vm.IntValue(int64(len(*list))), true
		case vm.ELM_OBJECTLIST_RESIZE:
			resizeEmbedded(list, strict, intArg(args, 0))
			r.revision++
			return vm.IntValue(0), true
		}
		return vm.Value{}, false
	}
	if tail[0] != vm.ElmArray {
		return vm.Value{}, false
	}
	idx := tail[1]
	if idx < 0 || idx >= maxObjects || (*strict && int(idx) >= len(*list)) {
		return objectDefault(retForm), true
	}
	growEmbedded(list, int(idx)+1)
	if len(tail) == 2 {
		if overload == 1 {
			if elm, ok := firstElementArg(args); ok {
				if src := r.resolveObjectElement(elm); src != nil {
					(*list)[idx] = src
					r.revision++
				}
			}
			return vm.IntValue(0), true
		}
		return reference(chain), true
	}
	if (*list)[idx] == nil {
		item := initialObject()
		(*list)[idx] = &item
	}
	v, handled, clear := r.dispatchObjectValue((*list)[idx], stageIdx, idx, tail[2], tail[3:], chain, overload, retForm, args)
	if clear {
		(*list)[idx] = nil
	}
	return v, handled
}

func growEmbedded(list *[]*object, n int) {
	if missing := n - len(*list); missing > 0 {
		*list = append(*list, make([]*object, missing)...)
	}
}

func resizeEmbedded(list *[]*object, strict *bool, count int32) {
	*strict = true
	n := int(min(maxObjects, max(0, count)))
	growEmbedded(list, n)
	clear((*list)[n:])
	*list = (*list)[:n]
}

// cloneObjectTree 深拷贝对象树（图片/album 共享，子对象递归拷贝）。
func cloneObjectTree(o *object) *object {
	if o == nil {
		return nil
	}
	cp := *o
	if o.children != nil {
		cp.children = make([]*object, len(o.children))
		for i, ch := range o.children {
			cp.children[i] = cloneObjectTree(ch)
		}
	}
	cp.weather.particles = append([]weatherParticle(nil), o.weather.particles...)
	for i, values := range o.extraRepeats {
		cp.extraRepeats[i] = append([]int32(nil), values...)
	}
	return &cp
}

// resolveObjectElement 把元素链解析为克隆的对象（CREATE_COPY_FROM /
// CHILD 赋值来源）。仅支持根 OBJECT 链与 CHILD 嵌套链；MWND/BTNSELITEM
// 内嵌来源刻意不支持（返回 nil），与当前子集范围一致。
func (r *Runtime) resolveObjectElement(elm []int32) *object {
	t, ok := r.target(elm)
	if !ok || t.stage < 0 || t.stage >= stageCount {
		return nil
	}
	tail := t.tail
	if len(tail) < 3 || tail[0] != vm.ELM_STAGE_OBJECT || tail[1] != vm.ElmArray {
		return nil
	}
	list := &r.lists[t.stage]
	idx := tail[2]
	if idx < 0 || int(idx) >= len(list.objects) || list.objects[idx] == nil {
		return nil
	}
	o := list.objects[idx]
	pos := 3
	for pos+1 < len(tail) && tail[pos] == vm.ELM_OBJECT_CHILD && tail[pos+1] == vm.ElmArray {
		if pos+2 >= len(tail) {
			return nil
		}
		childIdx := tail[pos+2]
		if childIdx < 0 || int(childIdx) >= len(o.children) || o.children[childIdx] == nil {
			return nil
		}
		o = o.children[childIdx]
		pos += 3
	}
	// 链尾为空或只剩单个 op 码（Rust object_op_tail_to_clone 语义）时克隆当前对象。
	if pos == len(tail) || pos == len(tail)-1 {
		return cloneObjectTree(o)
	}
	return nil
}
