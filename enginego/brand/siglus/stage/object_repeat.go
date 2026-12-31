// SPDX-License-Identifier: MPL-2.0

package stage

import (
	"math"

	"kizuna/enginego/brand/siglus/vm"
)

const ObjectRepeatSlotLimit = 1024

// ObjectRepeatAxis maps the four native repeat lists. Slot 0 aliases the
// existing scalar property; additional slots combine only for presentation.
func ObjectRepeatAxis(op int32) int {
	switch op {
	case vm.ELM_OBJECT_X_REP:
		return 0
	case vm.ELM_OBJECT_Y_REP:
		return 1
	case vm.ELM_OBJECT_Z_REP:
		return 2
	case vm.ELM_OBJECT_TR_REP:
		return 3
	}
	return -1
}

func repeatDefault(axis int) int32 {
	if axis == 3 {
		return 255
	}
	return 0
}

func (o *object) repeatOffset(axis int, base int32) int64 {
	total := int64(base)
	for _, value := range o.extraRepeats[axis] {
		total += int64(value)
	}
	return total
}

func (o *object) repeatAlpha() int32 {
	alpha := clampByte(o.transparencyRep)
	for _, value := range o.extraRepeats[3] {
		alpha = alpha * clampByte(value) / 255
	}
	return alpha
}

func (r *Runtime) ObjectRepeatValue(st, obj int32, path []int32, op, slot int32) (int64, bool) {
	return objectRepeatValue(r.childObjectAt(st, obj, path, false), op, slot)
}

func objectRepeatValue(o *object, op, slot int32) (int64, bool) {
	axis := ObjectRepeatAxis(op)
	if axis < 0 || slot < 0 || slot >= ObjectRepeatSlotLimit {
		return 0, false
	}
	if o != nil {
		if slot == 0 {
			return int64(*o.property(op)), true
		}
		if int(slot) <= len(o.extraRepeats[axis]) {
			return int64(o.extraRepeats[axis][slot-1]), true
		}
	}
	return int64(repeatDefault(axis)), true
}

func (r *Runtime) SetObjectRepeatValue(st, obj int32, path []int32, op, slot int32, value int64) {
	axis := ObjectRepeatAxis(op)
	if axis < 0 || slot < 0 || slot >= ObjectRepeatSlotLimit {
		return
	}
	if slot == 0 {
		r.SetObjectChildProp(st, obj, path, op, value)
		return
	}
	r.setObjectRepeatOffset(r.childObjectAt(st, obj, path, false), op, slot, value)
}

func (r *Runtime) setObjectRepeatOffset(o *object, op, slot int32, value int64) {
	axis := ObjectRepeatAxis(op)
	if o == nil || axis < 0 || slot <= 0 || slot >= ObjectRepeatSlotLimit {
		return
	}
	values := &o.extraRepeats[axis]
	for len(*values) < int(slot) {
		*values = append(*values, repeatDefault(axis))
	}
	n := int32(min(math.MaxInt32, max(math.MinInt32, value)))
	if (*values)[slot-1] != n {
		(*values)[slot-1] = n
		r.revision++
	}
}

func (r *Runtime) ResizeObjectRepeatValues(st, obj int32, path []int32, op int32, count int) {
	r.resizeObjectRepeatValues(r.childObjectAt(st, obj, path, false), op, count)
}

func (r *Runtime) resizeObjectRepeatValues(o *object, op int32, count int) {
	axis := ObjectRepeatAxis(op)
	if o == nil || axis < 0 {
		return
	}
	count = min(ObjectRepeatSlotLimit, max(0, count))
	if count == 0 {
		*o.property(op) = repeatDefault(axis)
	}
	extras := o.extraRepeats[axis]
	o.extraRepeats[axis] = extras[:min(len(extras), max(0, count-1))]
	r.revision++
}
