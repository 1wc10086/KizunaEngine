// ShArray 模块：modules/ShArray/ShArray.c 的忠实移植。
//
// 对应上游文件：modules/ShArray/ShArray.c（配列演算 DLL，用于
// 《かえるにょ国にょアリス》《大悪司》等）。
//
// 实现范围：函数表里的全部入口。数组参数在上游是 vmvar_t*，函数内部靠
// 指针自增连续访问；Go 不能对任意指针做算术，所以 shArrayVar 把同一个
// 变量页从该地址到页尾包成切片，下标访问与上游的 *(p+i) 一一对应，同时
// 保留 vRefIndexed/vResolveRef 的边界检查（越界返回 nil，循环变成 no-op）。
//
// 上游有一部分函数体只是 TRACE_UNIMPLEMENTED（读参数但不运算）：这里按
// 原顺序消费完全相同的参数个数，保证剧本游标不错位，但不臆造运算语义。
// ChangeSecretArray 的 static key 表是模块唯一的持久状态，Reset 时恢复成
// 上游的静态初值（不是全 0，否则解码结果会变）。
package engine

// shArraySecretKey 对应 ChangeSecretArray 里的 static uint16_t key[4]。
var shArraySecretKey = [4]VMVar{0x7A7A, 0xADAD, 0xBCBC, 0xCECE}

// shArraySecretKeyInit 是上游静态初始化器；Reset 用它恢复“全新进程”的状态。
var shArraySecretKeyInit = [4]VMVar{0x7A7A, 0xADAD, 0xBCBC, 0xCECE}

// shArrayVar 读取一个 getCaliVariable 参数，返回从该地址到变量页尾的切片。
//
// 上游 getCaliVariable() 返回 vmvar_t*，模块随后对它做 p++；Go 里没有指针
// 算术，用页内切片表达同一件事。切片长度按 vSliceSize 截到页尾，避免越界
// 访问到别的分配区（上游越界是未定义行为，不应复现）。
func (e *Engine) shArrayVar() []VMVar {
	var ref VarRef
	v := e.getVar(e.slGetc(), &ref)
	if e.slGetc() != opEnd {
		e.fatal("Invalid variable expression")
	}
	if v == nil || e.vResolveRef(&ref) == nil {
		return nil
	}
	n := e.vSliceSize(&ref)
	if remain := len(e.VarPage[ref.Page].Value) - ref.Index; n > remain {
		n = remain
	}
	if n <= 0 {
		return nil
	}
	return e.VarPage[ref.Page].Value[ref.Index : ref.Index+n]
}

// shArrayGetAtArray 对应 GetAtArray：从数组取出 cnt 个值按 type 归约。
//
// type：1=加 2=乘 3=AND 4=OR 5=XOR；未知类型不运算。全部是 int 中间量，
// 最后才把超过 65535 的结果饱和到 65535（上游只在最后钳一次）。
func (e *Engine) shArrayGetAtArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	typ := e.getCaliValue()
	result := e.shArrayVar()

	if len(ary) == 0 {
		return
	}
	j := int(ary[0])
	for i := 1; i < cnt && i < len(ary); i++ {
		switch typ {
		case 1:
			j += int(ary[i])
		case 2:
			j *= int(ary[i])
		case 3:
			j &= int(ary[i])
		case 4:
			j |= int(ary[i])
		case 5:
			j ^= int(ary[i])
		}
	}
	if j > 65535 {
		j = 65535
	}
	if len(result) > 0 {
		result[0] = VMVar(j)
	}
}

// shArrayAddAtArray 对应 AddAtArray：数组 1 += 数组 2，超过 65535 饱和。
func (e *Engine) shArrayAddAtArray() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()

	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		r := int(a1[i]) + int(a2[i])
		if r > 65535 {
			a1[i] = 65535
		} else {
			a1[i] = VMVar(r)
		}
	}
}

// shArraySubAtArray 对应 SubAtArray：数组 1 -= 数组 2，负值写 0。
func (e *Engine) shArraySubAtArray() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()

	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		r := int(a1[i]) - int(a2[i])
		if r < 0 {
			a1[i] = 0
		} else {
			a1[i] = VMVar(r)
		}
	}
}

// shArrayMulAtArray 对应 MulAtArray：数组 1 *= 数组 2，超过 65535 饱和。
func (e *Engine) shArrayMulAtArray() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()

	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		r := int(a1[i]) * int(a2[i])
		if r > 65535 {
			a1[i] = 65535
		} else {
			a1[i] = VMVar(r)
		}
	}
}

// shArrayDivAtArray 对应 DivAtArray：数组 1 /= 数组 2，除数为 0 时写 0。
func (e *Engine) shArrayDivAtArray() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()

	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		if a2[i] == 0 {
			a1[i] = 0
			continue
		}
		r := int(a1[i]) / int(a2[i])
		if r > 65535 {
			a1[i] = 65535
		} else {
			a1[i] = VMVar(r)
		}
	}
}

// shArrayMinAtArray 对应 MinAtArray：a1[i] < a2[i] 时把 a1[i] 抬到 a2[i]。
// 注意上游注释写“下限”，实现就是这个比较方向，照抄不改。
func (e *Engine) shArrayMinAtArray() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()

	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		if a1[i] < a2[i] {
			a1[i] = a2[i]
		}
	}
}

// shArrayMaxAtArray 对应 MaxAtArray：a1[i] > a2[i] 时把 a1[i] 压到 a2[i]。
func (e *Engine) shArrayMaxAtArray() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()

	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		if a1[i] > a2[i] {
			a1[i] = a2[i]
		}
	}
}

// shArrayAndNumArray 对应 AndNumArray：数组每一项与 val 做 AND。
func (e *Engine) shArrayAndNumArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()

	for i := 0; i < cnt && i < len(ary); i++ {
		ary[i] = VMVar(int(ary[i]) & val)
	}
}

// shArrayOrNumArray 对应 OrNumArray：数组每一项与 val 做 OR。
func (e *Engine) shArrayOrNumArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()

	for i := 0; i < cnt && i < len(ary); i++ {
		ary[i] = VMVar(int(ary[i]) | val)
	}
}

// shArrayXorNumArray 对应 XorNumArray：数组每一项与 val 做 XOR。
func (e *Engine) shArrayXorNumArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()

	for i := 0; i < cnt && i < len(ary); i++ {
		ary[i] = VMVar(int(ary[i]) ^ val)
	}
}

// shArraySetEquArray 对应 SetEquArray：结果数组写“是否等于 val”。
func (e *Engine) shArraySetEquArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) == val {
			result[i] = 1
		} else {
			result[i] = 0
		}
	}
}

// shArraySetNotArray 对应 SetNotArray：结果数组写“是否不等于 val”。
func (e *Engine) shArraySetNotArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) != val {
			result[i] = 1
		} else {
			result[i] = 0
		}
	}
}

// shArraySetLowArray 对应 SetLowArray：结果数组写“是否小于 val”。
func (e *Engine) shArraySetLowArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) < val {
			result[i] = 1
		} else {
			result[i] = 0
		}
	}
}

// shArraySetHighArray 对应 SetHighArray：结果数组写“是否大于 val”。
func (e *Engine) shArraySetHighArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) > val {
			result[i] = 1
		} else {
			result[i] = 0
		}
	}
}

// shArraySetRangeArray 对应 SetRangeArray：结果写“min < 值 < max”。
func (e *Engine) shArraySetRangeArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		v := int(ary[i])
		if v > min && v < max {
			result[i] = 1
		} else {
			result[i] = 0
		}
	}
}

// shArraySetAndEquArray 对应 SetAndEquArray：(值 & mask) == val 时写 1。
// 参数顺序是 vAry, mask, cnt, val, vResults，与常见“数组、个数”顺序不同，
// 必须照上游读。
func (e *Engine) shArraySetAndEquArray() {
	ary := e.shArrayVar()
	mask := e.getCaliValue()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i])&mask == val {
			result[i] = 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayAndEquArray 对应 AndEquArray：结果 &= (值 == val)。
func (e *Engine) shArrayAndEquArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) == val {
			result[i] &= 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayAndNotArray 对应 AndNotArray：结果 &= (值 != val)。
func (e *Engine) shArrayAndNotArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) != val {
			result[i] &= 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayAndLowArray 对应 AndLowArray：结果 &= (值 < min)。
func (e *Engine) shArrayAndLowArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) < min {
			result[i] &= 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayAndHighArray 对应 AndHighArray：结果 &= (值 > max)。
func (e *Engine) shArrayAndHighArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	max := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) > max {
			result[i] &= 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayAndRangeArray 对应 AndRangeArray：结果 &= (min < 值 < max)。
func (e *Engine) shArrayAndRangeArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		v := int(ary[i])
		if v > min && v < max {
			result[i] &= 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayAndAndEquArray 对应 AndAndEquArray：结果 &= ((值 & mask) == val)。
func (e *Engine) shArrayAndAndEquArray() {
	ary := e.shArrayVar()
	mask := e.getCaliValue()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i])&mask == val {
			result[i] &= 1
		} else {
			result[i] = 0
		}
	}
}

// shArrayOrEquArray 对应 OrEquArray：上游未实现（TRACE_UNIMPLEMENTED）。
// 只消费 4 个参数，保持剧本游标位置。
func (e *Engine) shArrayOrEquArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayOrNotArray 对应 OrNotArray：结果 |= (值 != val)。
func (e *Engine) shArrayOrNotArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	for i := 0; i < cnt && i < len(ary) && i < len(result); i++ {
		if int(ary[i]) != val {
			result[i] |= 1
		}
	}
}

// shArrayOrLowArray 对应 OrLowArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayOrLowArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayOrHighArray 对应 OrHighArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayOrHighArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayOrRangeArray 对应 OrRangeArray：上游未实现，只消费 5 个参数。
func (e *Engine) shArrayOrRangeArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayOrAndEquArray 对应 OrAndEquArray：上游未实现，只消费 5 个参数。
func (e *Engine) shArrayOrAndEquArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayEnumEquArray 对应 EnumEquArray：统计等于 val 的元素个数。
func (e *Engine) shArrayEnumEquArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) == val && len(result) > 0 {
			result[0]++ // uint16 自增，溢出按上游回绕
		}
	}
}

// shArrayEnumEquArray2 对应 EnumEquArray2：上游未实现，只消费 6 个参数。
func (e *Engine) shArrayEnumEquArray2() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayEnumEquNotArray2 对应 EnumEquNotArray2：
// 统计 (a1[i] == val1) && (a2[i] != val2) 的个数。
func (e *Engine) shArrayEnumEquNotArray2() {
	a1 := e.shArrayVar()
	a2 := e.shArrayVar()
	cnt := e.getCaliValue()
	val1 := e.getCaliValue()
	val2 := e.getCaliValue()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(a1) && i < len(a2); i++ {
		if int(a1[i]) == val1 && int(a2[i]) != val2 && len(result) > 0 {
			result[0]++
		}
	}
}

// shArrayEnumNotArray 对应 EnumNotArray：统计不等于 val 的元素个数。
func (e *Engine) shArrayEnumNotArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) != val && len(result) > 0 {
			result[0]++
		}
	}
}

// shArrayEnumNotArray2 对应 EnumNotArray2：上游未实现，只消费 6 个参数。
func (e *Engine) shArrayEnumNotArray2() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayEnumLowArray 对应 EnumLowArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayEnumLowArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayEnumHighArray 对应 EnumHighArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayEnumHighArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayEnumRangeArray 对应 EnumRangeArray：统计 min < 值 < max 的元素个数。
func (e *Engine) shArrayEnumRangeArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		v := int(ary[i])
		if v > min && v < max && len(result) > 0 {
			result[0]++
		}
	}
}

// shArrayGrepEquArray 对应 GrepEquArray：找到第一个等于 val 的下标。
func (e *Engine) shArrayGrepEquArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	match := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) == val {
			if len(match) > 0 {
				match[0] = VMVar(i)
			}
			if len(result) > 0 {
				result[0] = 1
			}
			return
		}
	}
}

// shArrayGrepNotArray 对应 GrepNotArray：找到第一个不等于 val 的下标。
func (e *Engine) shArrayGrepNotArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	val := e.getCaliValue()
	match := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) != val {
			if len(match) > 0 {
				match[0] = VMVar(i)
			}
			if len(result) > 0 {
				result[0] = 1
			}
			return
		}
	}
}

// shArrayGrepEquArray2 对应 GrepEquArray2：上游未实现，只消费 7 个参数。
func (e *Engine) shArrayGrepEquArray2() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayGrepNotArray2 对应 GrepNotArray2：上游未实现，只消费 7 个参数。
func (e *Engine) shArrayGrepNotArray2() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayGrepEquNotArray2 对应 GrepEquNotArray2：上游未实现，只消费 7 个参数。
func (e *Engine) shArrayGrepEquNotArray2() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayGrepLowArray 对应 GrepLowArray：找到第一个小于 min 的下标。
func (e *Engine) shArrayGrepLowArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	match := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) < min {
			if len(match) > 0 {
				match[0] = VMVar(i)
			}
			if len(result) > 0 {
				result[0] = 1
			}
			return
		}
	}
}

// shArrayGrepHighArray 对应 GrepHighArray：找到第一个大于 max 的下标。
func (e *Engine) shArrayGrepHighArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	max := e.getCaliValue()
	match := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) > max {
			if len(match) > 0 {
				match[0] = VMVar(i)
			}
			if len(result) > 0 {
				result[0] = 1
			}
			return
		}
	}
}

// shArrayGrepRangeArray 对应 GrepRangeArray：找到第一个 min < 值 < max 的下标。
func (e *Engine) shArrayGrepRangeArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	match := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary); i++ {
		v := int(ary[i])
		if v > min && v < max {
			if len(match) > 0 {
				match[0] = VMVar(i)
			}
			if len(result) > 0 {
				result[0] = 1
			}
			return
		}
	}
}

// shArrayGrepLowOrderArray 对应 GrepLowOrderArray：
// 先找“等于 min 且 v1[i]==0”的位置并标记 v1；否则在 (min,max) 且 v1[i]==0
// 的候选里找最小值。
func (e *Engine) shArrayGrepLowOrderArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	v1 := e.shArrayVar()
	lastMatch := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary) && i < len(v1); i++ {
		if int(ary[i]) == min && v1[i] == 0 {
			if len(result) > 0 {
				result[0] = 1
			}
			if len(lastMatch) > 0 {
				lastMatch[0] = VMVar(i)
			}
			v1[i] = 1
			return
		}
	}

	j := 65536
	k := 0
	for i := 0; i < cnt && i < len(ary) && i < len(v1); i++ {
		v := int(ary[i])
		if v > min && v < max && v1[i] == 0 && v < j {
			j = v
			k = i
		}
	}
	if j < 65536 {
		if len(result) > 0 {
			result[0] = 1
		}
		if len(lastMatch) > 0 {
			lastMatch[0] = VMVar(k)
		}
		if k < len(v1) {
			v1[k] = 1
		}
	}
}

// shArrayGrepHighOrderArray 对应 GrepHighOrderArray：
// 先找“等于 max 且 v1[i]==0”的位置；否则在 [min,max) 且 v1[i]==0 的候选里
// 找最大值（注意下界是 >= min，与 LowOrder 的 > min 不同）。
func (e *Engine) shArrayGrepHighOrderArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	v1 := e.shArrayVar()
	lastMatch := e.shArrayVar()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	for i := 0; i < cnt && i < len(ary) && i < len(v1); i++ {
		if int(ary[i]) == max && v1[i] == 0 {
			if len(result) > 0 {
				result[0] = 1
			}
			if len(lastMatch) > 0 {
				lastMatch[0] = VMVar(i)
			}
			v1[i] = 1
			return
		}
	}

	j := -1
	k := 0
	for i := 0; i < cnt && i < len(ary) && i < len(v1); i++ {
		v := int(ary[i])
		if v >= min && v < max && v1[i] == 0 && v > j {
			j = v
			k = i
		}
	}
	if j >= 0 {
		if len(result) > 0 {
			result[0] = 1
		}
		if len(lastMatch) > 0 {
			lastMatch[0] = VMVar(k)
		}
		if k < len(v1) {
			v1[k] = 1
		}
	}
}

// shArrayChangeEquArray 对应 ChangeEquArray：值等于 src 的改成 dst。
func (e *Engine) shArrayChangeEquArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	src := e.getCaliValue()
	dst := e.getCaliValue()

	for i := 0; i < cnt && i < len(ary); i++ {
		if int(ary[i]) == src {
			ary[i] = VMVar(dst)
		}
	}
}

// shArrayChangeNotArray 对应 ChangeNotArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayChangeNotArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayChangeLowArray 对应 ChangeLowArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayChangeLowArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayChangeHighArray 对应 ChangeHighArray：上游未实现，只消费 4 个参数。
func (e *Engine) shArrayChangeHighArray() {
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
	e.getCaliValue()
}

// shArrayChangeRangeArray 对应 ChangeRangeArray：min < 值 < max 的改成 val。
func (e *Engine) shArrayChangeRangeArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	min := e.getCaliValue()
	max := e.getCaliValue()
	val := e.getCaliValue()

	for i := 0; i < cnt && i < len(ary); i++ {
		v := int(ary[i])
		if v > min && v < max {
			ary[i] = VMVar(val)
		}
	}
}

// shArrayCopyArrayToRect 对应 CopyArrayToRect：把二维源数组的
// dh 行 x dw 列复制到目标数组。上游读了 sh 却没有使用，这里同样丢弃。
func (e *Engine) shArrayCopyArrayToRect() {
	src := e.shArrayVar()
	sw := e.getCaliValue()
	e.getCaliValue() // sh：上游读取后未使用
	sx := e.getCaliValue()
	sy := e.getCaliValue()
	dst := e.shArrayVar()
	dw := e.getCaliValue()
	dh := e.getCaliValue()

	srcOff := sy*sw + sx
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			si := srcOff + y*sw + x
			di := y*dw + x
			if si >= 0 && si < len(src) && di >= 0 && di < len(dst) {
				dst[di] = src[si]
			}
		}
	}
}

// shArrayCopyRectToArray 对应 CopyRectToArray：把源数组的 sh 行 x sw 列
// 复制到目标数组 (dx,dy) 处。上游读了 dh 却没有使用，这里同样丢弃。
func (e *Engine) shArrayCopyRectToArray() {
	src := e.shArrayVar()
	sw := e.getCaliValue()
	sh := e.getCaliValue()
	dst := e.shArrayVar()
	dw := e.getCaliValue()
	e.getCaliValue() // dh：上游读取后未使用
	dx := e.getCaliValue()
	dy := e.getCaliValue()

	dstOff := dy*dw + dx
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			si := y*sw + x
			di := dstOff + y*dw + x
			if si >= 0 && si < len(src) && di >= 0 && di < len(dst) {
				dst[di] = src[si]
			}
		}
	}
}

// shArrayChangeSecretArray 对应 ChangeSecretArray：按 type 读写 static key 表
// 或对数组做可逆编码。所有中间量都是 uint16（C 的 uint16_t），移位/取反后
// 赋回 ax 时截断，Go 里用 VMVar 显式表达同样的截断。
func (e *Engine) shArrayChangeSecretArray() {
	ary := e.shArrayVar()
	cnt := e.getCaliValue()
	typ := e.getCaliValue()
	result := e.shArrayVar()

	if len(result) > 0 {
		result[0] = 0
	}
	switch typ {
	case 0:
		// 取出第 cnt-1 个 key。
		if cnt > 0 && cnt < 5 && len(ary) > 0 {
			ary[0] = shArraySecretKey[cnt-1]
			if len(result) > 0 {
				result[0] = 1
			}
		}
	case 1:
		// 把数组首元素写进第 cnt-1 个 key。
		if cnt > 0 && cnt < 5 && len(ary) > 0 {
			shArraySecretKey[cnt-1] = ary[0]
			if len(result) > 0 {
				result[0] = 1
			}
		}
	case 2:
		// 编码其一：先用旧值异或，再更新 ax。
		j := 0
		ax := shArraySecretKey[3] ^ 0x5a5a
		for i := 0; i < cnt && i < len(ary); i++ {
			ary[i] ^= ax
			ax = shArraySecretKey[i&3] ^ ary[i]
			j ^= int(ax)
			if i&2 != 0 {
				ax = ^ax ^ VMVar(i*3)
			}
			if i&4 != 0 {
				ax = (ax >> 4) | (ax << 12)
			}
		}
		if len(result) > 0 {
			result[0] = VMVar(j)
		}
	case 3:
		// 编码其二：与 case 2 相同，但 ax 用异或前的旧值更新。
		j := 0
		ax := shArraySecretKey[3] ^ 0x5a5a
		for i := 0; i < cnt && i < len(ary); i++ {
			k := ary[i]
			ary[i] ^= ax
			ax = shArraySecretKey[i&3] ^ k
			j ^= int(ax)
			if i&2 != 0 {
				ax = ^ax ^ VMVar(i*3)
			}
			if i&4 != 0 {
				ax = (ax >> 4) | (ax << 12)
			}
		}
		if len(result) > 0 {
			result[0] = VMVar(j)
		}
	}
}

// resetShArrayModule 对应模块 Reset：恢复 static key 的静态初值。
// 其它变量都是每条命令的局部量，没有需要清零的状态。
func resetShArrayModule(*Engine) {
	shArraySecretKey = shArraySecretKeyInit
}

func init() {
	registerModule(Module{
		Name: "ShArray",
		Funcs: []ModuleFunc{
			{Name: "AddAtArray", Entry: (*Engine).shArrayAddAtArray},
			{Name: "AndAndEquArray", Entry: (*Engine).shArrayAndAndEquArray},
			{Name: "AndEquArray", Entry: (*Engine).shArrayAndEquArray},
			{Name: "AndHighArray", Entry: (*Engine).shArrayAndHighArray},
			{Name: "AndLowArray", Entry: (*Engine).shArrayAndLowArray},
			{Name: "AndNotArray", Entry: (*Engine).shArrayAndNotArray},
			{Name: "AndNumArray", Entry: (*Engine).shArrayAndNumArray},
			{Name: "AndRangeArray", Entry: (*Engine).shArrayAndRangeArray},
			{Name: "ChangeEquArray", Entry: (*Engine).shArrayChangeEquArray},
			{Name: "ChangeHighArray", Entry: (*Engine).shArrayChangeHighArray},
			{Name: "ChangeLowArray", Entry: (*Engine).shArrayChangeLowArray},
			{Name: "ChangeNotArray", Entry: (*Engine).shArrayChangeNotArray},
			{Name: "ChangeRangeArray", Entry: (*Engine).shArrayChangeRangeArray},
			{Name: "ChangeSecretArray", Entry: (*Engine).shArrayChangeSecretArray},
			{Name: "CopyArrayToRect", Entry: (*Engine).shArrayCopyArrayToRect},
			{Name: "CopyRectToArray", Entry: (*Engine).shArrayCopyRectToArray},
			{Name: "DivAtArray", Entry: (*Engine).shArrayDivAtArray},
			{Name: "EnumEquArray", Entry: (*Engine).shArrayEnumEquArray},
			{Name: "EnumEquArray2", Entry: (*Engine).shArrayEnumEquArray2},
			{Name: "EnumEquNotArray2", Entry: (*Engine).shArrayEnumEquNotArray2},
			{Name: "EnumHighArray", Entry: (*Engine).shArrayEnumHighArray},
			{Name: "EnumLowArray", Entry: (*Engine).shArrayEnumLowArray},
			{Name: "EnumNotArray", Entry: (*Engine).shArrayEnumNotArray},
			{Name: "EnumNotArray2", Entry: (*Engine).shArrayEnumNotArray2},
			{Name: "EnumRangeArray", Entry: (*Engine).shArrayEnumRangeArray},
			{Name: "GetAtArray", Entry: (*Engine).shArrayGetAtArray},
			{Name: "GrepEquArray", Entry: (*Engine).shArrayGrepEquArray},
			{Name: "GrepEquArray2", Entry: (*Engine).shArrayGrepEquArray2},
			{Name: "GrepEquNotArray2", Entry: (*Engine).shArrayGrepEquNotArray2},
			{Name: "GrepHighArray", Entry: (*Engine).shArrayGrepHighArray},
			{Name: "GrepHighOrderArray", Entry: (*Engine).shArrayGrepHighOrderArray},
			{Name: "GrepLowArray", Entry: (*Engine).shArrayGrepLowArray},
			{Name: "GrepLowOrderArray", Entry: (*Engine).shArrayGrepLowOrderArray},
			{Name: "GrepNotArray", Entry: (*Engine).shArrayGrepNotArray},
			{Name: "GrepNotArray2", Entry: (*Engine).shArrayGrepNotArray2},
			{Name: "GrepRangeArray", Entry: (*Engine).shArrayGrepRangeArray},
			{Name: "MaxAtArray", Entry: (*Engine).shArrayMaxAtArray},
			{Name: "MinAtArray", Entry: (*Engine).shArrayMinAtArray},
			{Name: "MulAtArray", Entry: (*Engine).shArrayMulAtArray},
			{Name: "OrAndEquArray", Entry: (*Engine).shArrayOrAndEquArray},
			{Name: "OrEquArray", Entry: (*Engine).shArrayOrEquArray},
			{Name: "OrHighArray", Entry: (*Engine).shArrayOrHighArray},
			{Name: "OrLowArray", Entry: (*Engine).shArrayOrLowArray},
			{Name: "OrNotArray", Entry: (*Engine).shArrayOrNotArray},
			{Name: "OrNumArray", Entry: (*Engine).shArrayOrNumArray},
			{Name: "OrRangeArray", Entry: (*Engine).shArrayOrRangeArray},
			{Name: "SetAndEquArray", Entry: (*Engine).shArraySetAndEquArray},
			{Name: "SetEquArray", Entry: (*Engine).shArraySetEquArray},
			{Name: "SetHighArray", Entry: (*Engine).shArraySetHighArray},
			{Name: "SetLowArray", Entry: (*Engine).shArraySetLowArray},
			{Name: "SetNotArray", Entry: (*Engine).shArraySetNotArray},
			{Name: "SetRangeArray", Entry: (*Engine).shArraySetRangeArray},
			{Name: "SubAtArray", Entry: (*Engine).shArraySubAtArray},
			{Name: "XorNumArray", Entry: (*Engine).shArrayXorNumArray},
		},
		Reset: resetShArrayModule,
	})
}
