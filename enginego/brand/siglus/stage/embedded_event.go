// SPDX-License-Identifier: MPL-2.0

package stage

import "kizuna/enginego/brand/siglus/vm"

func (r *Runtime) embeddedEventObject(loc FrameActionLocator) *object {
	var list []*object
	switch loc.Kind {
	case 1:
		window := r.mwndAt(loc.Stage, loc.Idx)
		if window == nil {
			return nil
		}
		switch loc.Selector {
		case vm.ELM_MWND_BUTTON:
			list = window.buttonList
		case vm.ELM_MWND_FACE:
			list = window.faceList
		case vm.ELM_MWND_OBJECT:
			list = window.objectList
		}
	case 2:
		if loc.Stage < 0 || loc.Stage >= stageCount || loc.Idx < 0 || int(loc.Idx) >= len(r.btnsels[loc.Stage]) {
			return nil
		}
		if item := r.btnsels[loc.Stage][loc.Idx]; item != nil {
			list = item.objects
		}
	}
	if loc.ObjIdx < 0 || int(loc.ObjIdx) >= len(list) {
		return nil
	}
	o := list[loc.ObjIdx]
	for _, index := range loc.ChildPath {
		if o == nil || index < 0 || int(index) >= len(o.children) {
			return nil
		}
		o = o.children[index]
	}
	return o
}

func (r *Runtime) EmbeddedEventValue(loc FrameActionLocator, op, slot int32) (int64, bool) {
	o := r.embeddedEventObject(loc)
	if o == nil {
		return 0, false
	}
	if ObjectRepeatAxis(op) >= 0 {
		return objectRepeatValue(o, op, slot)
	}
	if field := o.property(op); field != nil {
		return int64(*field), true
	}
	return 0, false
}

// Embedded events use the same property and sort coordinates as ordinary
// objects. A timer never recreates a button after its window was cleared.
func (r *Runtime) SetEmbeddedEventValue(loc FrameActionLocator, op, slot, value int32, stored *int32) {
	o := r.embeddedEventObject(loc)
	if ObjectRepeatAxis(op) >= 0 && slot > 0 {
		r.setObjectRepeatOffset(o, op, slot, int64(value))
		return
	}
	r.setObjectScalar(o, op, int64(value), stored)
}

func (r *Runtime) FinishEmbeddedEvent(loc FrameActionLocator, op, value int32) {
	r.finishObjectEvent(r.embeddedEventObject(loc), op, value)
}

func (r *Runtime) ResizeEmbeddedEventValues(loc FrameActionLocator, op int32, count int) {
	r.resizeObjectRepeatValues(r.embeddedEventObject(loc), op, count)
}
