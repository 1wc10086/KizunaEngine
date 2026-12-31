package rt

import (
	"strings"

	"kizuna/enginego/brand/yuris/diag"
)

// callParameters mirrors the three numbered groups in a script call. For
// example PINT1 and PSTR1 can be present at the same time; only PFLG is shared.
// Store the coerced values directly so assigning an argument doesn't allocate
// one Value object per slot. String slices stay nil for omitted arguments.
type callParameters struct {
	ints   [16]int64
	floats [16]float64
	strs   [16][]byte
	set    uint16
}

func (p *callParameters) put(index int, name string, value Value) {
	switch {
	case strings.HasPrefix(name, "PFLT"), strings.HasPrefix(name, "RFLT"):
		p.floats[index], _ = value.AsFloat()
	case strings.HasPrefix(name, "PSTR"), strings.HasPrefix(name, "RSTR"):
		if value.Kind == ValueStr {
			p.strs[index] = value.Str
		} else {
			p.strs[index] = []byte(value.EventRepr())
		}
	default:
		p.ints[index], _ = value.integerOperand().AsInt()
	}
	p.set |= 1 << index
}

func (p *callParameters) get(name string, index int) Value {
	if p == nil {
		switch name[2:] {
		case "FLT":
			return FloatValue(0)
		case "STR":
			return StrValue(nil)
		default:
			return IntValue(0)
		}
	}
	switch name[2:] {
	case "FLT":
		return FloatValue(p.floats[index])
	case "STR":
		return StrValue(append([]byte(nil), p.strs[index]...))
	case "FLG", "INTFLG", "FLTFLG", "STRFLG":
		return boolInt(p.set&(1<<index) != 0)
	default:
		return IntValue(p.ints[index])
	}
}

func (v *Vm) readCallParameter(st *ExecState, name string, indices []int64) (Value, bool, diag.Diag) {
	n, d := paramIndex(indices)
	if d.Code != "" {
		return Value{}, true, d
	}
	var params *callParameters
	if st != nil && len(st.Frames) != 0 {
		frame := st.Frames[len(st.Frames)-1]
		params = &frame.args
		if name[1] == 'R' {
			params = &frame.returns
		}
	}
	return params.get(name, n), true, diag.Diag{}
}

// The commercial scenario macros pass an array slot in a PINT window that
// explicitly references a string array or uses the legacy array namespaces.
// Normal numeric array expressions still pass their value.
func (v *Vm) callArgument(st *ExecState, window *CmdWindow, name string) (Value, diag.Diag) {
	if v.isCommercial5xx() && strings.HasPrefix(name, "PINT") && looksLikeArrayRef(window) {
		lv, d := v.evalLvalueWindow(st, window)
		if d.Code != "" {
			return Value{}, d
		}
		slot := v.store.Slot(v.canonicalVar(lv.Var))
		if len(lv.Indices) != 0 && (lv.Var.Space.IsLegacy() || slot != nil && slot.Ty == ElemStr) {
			return IntValue(int64(lv.Var.ID)), diag.Diag{}
		}
		// We already evaluated the indices; do not do that twice (they can
		// depend on script state or a random value).
		return v.Read(lv.Var, lv.Indices)
	}
	return v.evalWindow(st, window)
}

func looksLikeArrayRef(window *CmdWindow) bool {
	ins := window.Instrs
	if len(ins) < 2 || ins[0].Op != 0x56 && ins[0].Op != 0x76 || ins[len(ins)-1].Op != 0x29 {
		return false
	}
	// Additional references or an early array close make this a general
	// expression, not a single indexed target.
	for _, i := range ins[1 : len(ins)-1] {
		if i.Op == 0x56 || i.Op == 0x76 || i.Op == 0x29 {
			return false
		}
	}
	return true
}
