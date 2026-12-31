package vm

import (
	"sort"

	"kizuna/enginego/brand/reallive/format"
)

// Block memory operations (module 1:11).

func offsetTarget(target IntTarget, by int32) IntTarget {
	if target.Store {
		return target
	}
	reference := target.Mem
	reference.Index += by
	return IntTarget{Mem: reference}
}

func sumTargets(m *Machine, first, last IntTarget) (int32, error) {
	span, err := IntSpan(first, last)
	if err != nil {
		return 0, err
	}
	total := int32(0)
	for _, target := range span {
		value, err := m.GetTarget(target)
		if err != nil {
			return 0, err
		}
		total += value
	}
	return total, nil
}

// sortedOrder is the indices of keys in sorted order (stable).
func sortedOrder(keys []int32, descending bool) []int {
	order := make([]int, len(keys))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		if descending {
			return keys[order[a]] > keys[order[b]]
		}
		return keys[order[a]] < keys[order[b]]
	})
	return order
}

func readInts(m *Machine, first IntTarget, count int) ([]int32, error) {
	targets := IntRange(first, count)
	out := make([]int32, 0, len(targets))
	for _, target := range targets {
		value, err := m.GetTarget(target)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, nil
}

func writeInts(m *Machine, first IntTarget, values []int32) error {
	targets := IntRange(first, len(values))
	for i, target := range targets {
		if err := m.SetTarget(target, values[i]); err != nil {
			return err
		}
	}
	return nil
}

func offsetStr(target StrTarget, offset int) StrTarget {
	target.Index += int32(offset)
	return target
}

// dispatchMem executes module 1:11 block memory commands.
func dispatchMem(m *Machine, command *format.Command) (Next, error) {
	op := command.Op
	switch op.Opcode {
	// setarray(origin, values+)
	case 0:
		origin, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		values, err := m.IntParamsFrom(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		targets := IntRange(origin, len(values))
		for i, target := range targets {
			if err := m.SetTarget(target, values[i]); err != nil {
				return NextAdvance, err
			}
		}
		return NextAdvance, nil
	// setrng(first, last[, value])
	case 1:
		first, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		last, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.IntParamOr(command, 2, 0)
		if err != nil {
			return NextAdvance, err
		}
		targets, err := IntSpan(first, last)
		if err != nil {
			return NextAdvance, err
		}
		for _, target := range targets {
			if err := m.SetTarget(target, value); err != nil {
				return NextAdvance, err
			}
		}
		return NextAdvance, nil
	// cpyrng(source, dest, count)
	case 2:
		source, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		dest, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		count, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		values, err := readInts(m, source, int(max(count, 0)))
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, writeInts(m, dest, values)
	// setarray_stepped(origin, step, values+)
	case 3:
		origin, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		step, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		values, err := m.IntParamsFrom(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		for i, value := range values {
			if err := m.SetTarget(offsetTarget(origin, step*int32(i)), value); err != nil {
				return NextAdvance, err
			}
		}
		return NextAdvance, nil
	// setrng_stepped(origin, step, count[, value])
	case 4:
		origin, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		step, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		count, err := m.IntParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		value, err := m.IntParamOr(command, 3, 0)
		if err != nil {
			return NextAdvance, err
		}
		for i := int32(0); i < max(count, 0); i++ {
			if err := m.SetTarget(offsetTarget(origin, step*i), value); err != nil {
				return NextAdvance, err
			}
		}
		return NextAdvance, nil
	// cpyvars(dest, offset, sources+)
	case 6:
		dest, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		shift, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		var values []int32
		for index := 2; index < len(command.Params); index++ {
			source, err := m.IntTargetParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			value, err := m.GetTarget(offsetTarget(source, shift))
			if err != nil {
				return NextAdvance, err
			}
			values = append(values, value)
		}
		return NextAdvance, writeInts(m, dest, values)
	// sum(first, last)
	case 100:
		first, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		last, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		total, err := sumTargets(m, first, last)
		m.Store = total
		return NextAdvance, err
	// sums((first, last)+)
	case 101:
		total := int32(0)
		for index := 0; index < len(command.Params); index++ {
			pair, err := m.ComplexParam(command, index)
			if err != nil {
				return NextAdvance, err
			}
			if len(pair) < 2 {
				continue
			}
			first, err := m.IntTarget(&pair[0])
			if err != nil {
				return NextAdvance, err
			}
			last, err := m.IntTarget(&pair[1])
			if err != nil {
				return NextAdvance, err
			}
			value, err := sumTargets(m, first, last)
			if err != nil {
				return NextAdvance, err
			}
			total += value
		}
		m.Store = total
		return NextAdvance, nil
	// FLAGSORT_LARGE / FLAGSORT_SMALL(count, keys, values...): sorts the
	// keys (descending / ascending) and reorders the values with them.
	case 200, 201:
		count, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		keysAt, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		count = max(count, 0)
		keys, err := readInts(m, keysAt, int(count))
		if err != nil {
			return NextAdvance, err
		}
		order := sortedOrder(keys, op.Opcode == 200)
		sortedKeys := make([]int32, len(order))
		for i, index := range order {
			sortedKeys[i] = keys[index]
		}
		if err := writeInts(m, keysAt, sortedKeys); err != nil {
			return NextAdvance, err
		}
		stringsValues := op.Overload == 1 || op.Overload == 3
		if !stringsValues && op.Overload == 0 && len(command.Params) > 2 {
			stringsValues = command.Params[2].Value.IsString()
		}
		source, dest := 2, 2
		if op.Overload >= 2 {
			source, dest = 2, 3
		}
		if stringsValues {
			from, err := m.StrTargetParam(command, source)
			if err != nil {
				return NextAdvance, err
			}
			to, err := m.StrTargetParam(command, dest)
			if err != nil {
				return NextAdvance, err
			}
			values := make([]string, int(count))
			for i := range values {
				value, err := m.ReadString(offsetStr(from, i))
				if err != nil {
					return NextAdvance, err
				}
				values[i] = value
			}
			for slot, index := range order {
				if err := m.WriteString(offsetStr(to, slot), values[index]); err != nil {
					return NextAdvance, err
				}
			}
		} else {
			from, err := m.IntTargetParam(command, source)
			if err != nil {
				return NextAdvance, err
			}
			to, err := m.IntTargetParam(command, dest)
			if err != nil {
				return NextAdvance, err
			}
			values, err := readInts(m, from, int(count))
			if err != nil {
				return NextAdvance, err
			}
			reordered := make([]int32, len(order))
			for i, index := range order {
				reordered[i] = values[index]
			}
			if err := writeInts(m, to, reordered); err != nil {
				return NextAdvance, err
			}
		}
		return NextAdvance, nil
	// FLAGINDEXSORT_LARGE / _SMALL(count, keys[, dest[, first index]]):
	// the key indices in sorted order.
	case 210, 211:
		count, err := m.IntParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		keysAt, err := m.IntTargetParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		count = max(count, 0)
		keys, err := readInts(m, keysAt, int(count))
		if err != nil {
			return NextAdvance, err
		}
		order := sortedOrder(keys, op.Opcode == 210)
		top, err := m.IntParamOr(command, 3, 0)
		if err != nil {
			return NextAdvance, err
		}
		dest := keysAt
		if len(command.Params) > 2 {
			if dest, err = m.IntTargetParam(command, 2); err != nil {
				return NextAdvance, err
			}
		}
		indices := make([]int32, len(order))
		for i, index := range order {
			indices[i] = int32(index) + top
		}
		return NextAdvance, writeInts(m, dest, indices)
	// FLAGCOPY_INDEX(source, source offset, dest, dest offset, count)
	case 5:
		source, err := m.IntTargetParam(command, 0)
		if err != nil {
			return NextAdvance, err
		}
		sourceShift, err := m.IntParam(command, 1)
		if err != nil {
			return NextAdvance, err
		}
		dest, err := m.IntTargetParam(command, 2)
		if err != nil {
			return NextAdvance, err
		}
		destShift, err := m.IntParam(command, 3)
		if err != nil {
			return NextAdvance, err
		}
		count, err := m.IntParamOr(command, 4, 1)
		if err != nil {
			return NextAdvance, err
		}
		values, err := readInts(m, offsetTarget(source, sourceShift), int(max(count, 0)))
		if err != nil {
			return NextAdvance, err
		}
		return NextAdvance, writeInts(m, offsetTarget(dest, destShift), values)
	case 300, 301, 302, 303, 304, 305, 306, 307:
		return databaseCommand(m, command)
	default:
		return m.Unimplemented(command)
	}
}
