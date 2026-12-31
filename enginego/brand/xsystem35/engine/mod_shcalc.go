// ShCalc 模块：64 位整数运算扩展（modules/ShCalc/ShCalc.c 的忠实移植）。
//
// 脚本先用 SetIntNumBase 设定“基数”，再把 16/32 位数值乘基数累加到 64 位
// accumulator，做加减乘除后用 GetIntNum16/32 取回。上游用 vmvar_t* 的指针
// 算术访问 var[0]/var[1]；Go 没有指针算术，这里用 VarRef 记录位置，再经
// vResolveRef 解析相邻格，读取的剧本字节流与 C 完全一致。
//
// 与其它文件的边界：参数读取在 cali.go，变量解析在 variable.go，
// 伪随机数复用 cmd_z.go 的 MT19937（上游同样链接 randMT.c）。
//
// 上游本身就是 TRACE_UNIMPLEMENTED 的函数（SubIntNum16、MulIntNum32、
// DivIntNum32、CmpIntNum16、GetLengthNum32）只按原顺序消费参数。
package engine

// ShCalc 的 static 状态（上游 numbase/accumulator）。
var (
	shCalcNumBase     int
	shCalcAccumulator int64
)

// shCalcMul64 对应 mul64：int64 乘法。Go 的有符号溢出按二进制补码回绕，
// 与 C 的实现定义行为一致。
func shCalcMul64(a1, a2 int64) int64 { return a1 * a2 }

// shCalcDiv64 对应 div64：任一操作数为 0 时返回 0；否则向零截断
// （Go 与 C99 的整数除法都向零截断）。
func shCalcDiv64(a1, a2 int64) int64 {
	if a1 == 0 || a2 == 0 {
		return 0
	}
	return a1 / a2
}

// shCalcPos 是 getCaliVariable 的 Go 表示：变量位置 + 是否有效
// （Valid 对应上游返回的指针是否为 NULL）。
type shCalcPos struct {
	Ref   VarRef
	Valid bool
}

// shCalcReadPos 读取一个 getCaliVariable 形式的参数并保留变量位置。
// getCaliArray 消耗的字节与 getCaliVariable 完全相同（变量表达式 + OP_END）。
func (e *Engine) shCalcReadPos() shCalcPos {
	var ref VarRef
	ok := e.getCaliArray(&ref)
	return shCalcPos{Ref: ref, Valid: ok}
}

// shCalcPosAt 解析位置偏移 delta 格后的变量，对应 C 的 var[delta]。
// 无效位置或越界返回 nil（上游此时是空指针/越界指针访问）。
func (e *Engine) shCalcPosAt(p shCalcPos, delta int) *VMVar {
	if !p.Valid {
		return nil
	}
	ref := p.Ref
	ref.Index += delta
	return e.vResolveRef(&ref)
}

// shCalcPair 返回相邻两格的指针（对应 var[0], var[1]）。
func (e *Engine) shCalcPair() (lo, hi *VMVar) {
	p := e.shCalcReadPos()
	return e.shCalcPosAt(p, 0), e.shCalcPosAt(p, 1)
}

// shCalcGet32 对应 get32：低 16 位 + 高 16 位 * 0x10000。
// 缺失的一格按 0 处理（上游会读到越界内存）。
func shCalcGet32(lo, hi *VMVar) int64 {
	var l, h VMVar
	if lo != nil {
		l = *lo
	}
	if hi != nil {
		h = *hi
	}
	return int64(l) + shCalcMul64(int64(h), 0x10000)
}

// shCalcNil 对应上游对空变量指针的解引用：C 里会崩溃，这里告警并跳过。
func (e *Engine) shCalcNil(name string) {
	e.logWarning("ShCalc.%s: variable is NULL", name)
}

// shCalcSetIntNumBase 对应 SetIntNumBase (0)：设定 64 位运算的基数。
func (e *Engine) shCalcSetIntNumBase() {
	shCalcNumBase = e.getCaliValue()
}

// shCalcSetIntNum16 对应 SetIntNum16 (1)：accumulator = var * base。
func (e *Engine) shCalcSetIntNum16() {
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("SetIntNum16")
		return
	}
	shCalcAccumulator = shCalcMul64(int64(*v), int64(shCalcNumBase))
}

// shCalcSetIntNum32 对应 SetIntNum32 (2)：accumulator = 32 位值 * base。
func (e *Engine) shCalcSetIntNum32() {
	lo, hi := e.shCalcPair()
	shCalcAccumulator = shCalcMul64(shCalcGet32(lo, hi), int64(shCalcNumBase))
}

// shCalcGetIntNum16 对应 GetIntNum16 (3)：取回 accumulator/base，
// 超过 65535 饱和到 65535，再按 vmvar_t 截断写回。
func (e *Engine) shCalcGetIntNum16() {
	v := e.getCaliVariable()
	i := shCalcDiv64(shCalcAccumulator, int64(shCalcNumBase))
	if i > 65535 {
		i = 65535
	}
	if v == nil {
		e.shCalcNil("GetIntNum16")
		return
	}
	*v = VMVar(i)
}

// shCalcGetIntNum32 对应 GetIntNum32 (4)：把结果拆成低/高两个 16 位字。
func (e *Engine) shCalcGetIntNum32() {
	lo, hi := e.shCalcPair()
	i := shCalcDiv64(shCalcAccumulator, int64(shCalcNumBase))
	if lo != nil {
		*lo = VMVar(i & 0xffff)
	}
	// 算术右移：负数保持符号，写回时按 uint16 截断（与 C 一致）。
	i >>= 16
	if hi != nil {
		if i > 0xffff {
			*hi = 0xffff
		} else {
			*hi = VMVar(i)
		}
	}
}

// shCalcAddIntNum16 对应 AddIntNum16 (5)：accumulator += var * base。
func (e *Engine) shCalcAddIntNum16() {
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("AddIntNum16")
		return
	}
	shCalcAccumulator += shCalcMul64(int64(*v), int64(shCalcNumBase))
}

// shCalcAddIntNum32 对应 AddIntNum32 (6)：accumulator += 32 位值 * base。
func (e *Engine) shCalcAddIntNum32() {
	lo, hi := e.shCalcPair()
	shCalcAccumulator += shCalcMul64(shCalcGet32(lo, hi), int64(shCalcNumBase))
}

// shCalcSubIntNum16 对应 SubIntNum16 (7)：上游只读取参数，没有实现运算
// （TRACE_UNIMPLEMENTED）。参数必须消费，否则剧本游标会错位。
func (e *Engine) shCalcSubIntNum16() {
	_ = e.getCaliValue()
}

// shCalcSubIntNum32 对应 SubIntNum32 (8)：accumulator -= 32 位值 * base。
func (e *Engine) shCalcSubIntNum32() {
	lo, hi := e.shCalcPair()
	shCalcAccumulator -= shCalcMul64(shCalcGet32(lo, hi), int64(shCalcNumBase))
}

// shCalcMulIntNum16 对应 MulIntNum16 (9)：accumulator *= var * base。
func (e *Engine) shCalcMulIntNum16() {
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("MulIntNum16")
		return
	}
	shCalcAccumulator *= shCalcMul64(int64(*v), int64(shCalcNumBase))
}

// shCalcMulIntNum32 对应 MulIntNum32 (10)：上游只读取参数，未实现。
func (e *Engine) shCalcMulIntNum32() {
	_ = e.getCaliValue()
}

// shCalcDivIntNum16 对应 DivIntNum16 (11)：accumulator /= var * base。
func (e *Engine) shCalcDivIntNum16() {
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("DivIntNum16")
		return
	}
	i := shCalcMul64(int64(*v), int64(shCalcNumBase))
	shCalcAccumulator = shCalcDiv64(shCalcAccumulator, i)
}

// shCalcDivIntNum32 对应 DivIntNum32 (12)：上游只读取参数，未实现。
func (e *Engine) shCalcDivIntNum32() {
	_ = e.getCaliValue()
}

// shCalcCmpIntNum16 对应 CmpIntNum16 (13)：上游只读取三个参数，未实现。
func (e *Engine) shCalcCmpIntNum16() {
	_ = e.getCaliValue()
	_ = e.getCaliValue()
	_ = e.getCaliValue()
}

// shCalcCmpIntNum32 对应 CmpIntNum32 (14)：把 32 位操作数与 accumulator
// 按 op 比较，结果（0/1）写进 result 变量。
func (e *Engine) shCalcCmpIntNum32() {
	pair := e.shCalcReadPos()
	op := e.getCaliValue()
	res := e.shCalcReadPos()

	lo, hi := e.shCalcPosAt(pair, 0), e.shCalcPosAt(pair, 1)
	val := shCalcMul64(shCalcGet32(lo, hi), int64(shCalcNumBase))

	ok := true
	var value VMVar
	switch op {
	case 1:
		value = boolVar(val == shCalcAccumulator)
	case 2:
		value = boolVar(val > shCalcAccumulator)
	case 3:
		value = boolVar(val < shCalcAccumulator)
	case 4:
		value = boolVar(val >= shCalcAccumulator)
	case 5:
		value = boolVar(val <= shCalcAccumulator)
	default:
		// 上游对未知运算符只告警，不写 result。
		ok = false
		e.logWarning("ShCalc.CmpIntNum32: unknown operator %d", op)
	}
	if ok {
		if p := e.shCalcPosAt(res, 0); p != nil {
			*p = value
		} else {
			e.shCalcNil("CmpIntNum32")
		}
	}
}

// shCalcGetLengthNum16 对应 GetLengthNum16 (15)：返回十进制位数（1..5）。
func (e *Engine) shCalcGetLengthNum16() {
	v := e.getCaliVariable()
	res := e.getCaliVariable()
	if v == nil || res == nil {
		e.shCalcNil("GetLengthNum16")
		return
	}
	switch {
	case *v >= 10000:
		*res = 5
	case *v >= 1000:
		*res = 4
	case *v >= 100:
		*res = 3
	case *v >= 10:
		*res = 2
	default:
		*res = 1
	}
}

// shCalcGetLengthNum32 对应 GetLengthNum32 (16)：上游只读取两个参数，未实现。
func (e *Engine) shCalcGetLengthNum32() {
	_ = e.getCaliValue()
	_ = e.getCaliValue()
}

// shCalcNumToRate 对应 NumToRate (17)：p1 * (p3/p2)，flag=1 时向上取整。
func (e *Engine) shCalcNumToRate() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	flag := e.getCaliValue()
	res := e.getCaliVariable()

	i := 0
	if p2 != 0 {
		i = (p1 * p3) / p2
		if flag != 0 && (i*p2) != (p1*p3) {
			i++
		}
	} else {
		// 上游整数除零是崩溃；Go 会 panic，这里告警并写 0。
		e.logWarning("ShCalc.NumToRate: division by zero")
	}
	if res == nil {
		e.shCalcNil("NumToRate")
		return
	}
	*res = VMVar(i)
}

// shCalcNumToRateNum 对应 NumToRateNum (18)：p1 * (p2/p3)，flag=1 时向上取整。
func (e *Engine) shCalcNumToRateNum() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()
	p3 := e.getCaliValue()
	flag := e.getCaliValue()
	res := e.getCaliVariable()

	i := 0
	if p3 != 0 {
		i = (p1 * p2) / p3
		if flag != 0 && (i*p3) != (p1*p2) {
			i++
		}
	} else {
		e.logWarning("ShCalc.NumToRateNum: division by zero")
	}
	if res == nil {
		e.shCalcNil("NumToRateNum")
		return
	}
	*res = VMVar(i)
}

// shCalcSetRandomSeed 对应 SetRandomSeed：sgenrand(seed)。
// cmd_z.go 的 MT19937 与上游 randMT.c 是同一实现，共用状态。
func (e *Engine) shCalcSetRandomSeed() {
	seed := e.getCaliValue()
	cmdZSeedRand(uint32(seed))
}

// shCalcGetRandomNumA 对应 GetRandomNumA：产生 1..num 的随机数。
func (e *Engine) shCalcGetRandomNumA() {
	num := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("GetRandomNumA")
		return
	}
	if num == 0 || num == 1 {
		*v = VMVar(num)
	} else {
		// 上游 (int)(genrand() * num) + 1；genrand() < 1 保证结果 <= num。
		*v = VMVar(int(cmdZGenrand()*float64(num)) + 1)
	}
}

// shCalcNumToBit 对应 NumToBit：2^(beki-1)；beki >= 17 时写 0。
func (e *Engine) shCalcNumToBit() {
	beki := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("NumToBit")
		return
	}
	if beki < 17 {
		j := 1
		for i := 1; i < beki; i++ {
			j <<= 1
		}
		*v = VMVar(j)
	} else {
		*v = 0
	}
}

// shCalcBitToNum 对应 BitToNum：把单比特值换成位号（1->1, 2->2, 4->3...），
// 不是 2 的幂时写 0。
func (e *Engine) shCalcBitToNum() {
	val := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		e.shCalcNil("BitToNum")
		return
	}
	if val == 0 {
		*v = 0
		return
	}
	*v = 1
	for val != 1 {
		if val%2 != 0 {
			*v = 0
			break
		}
		val /= 2
		(*v)++
	}
}

// shCalcModuleReset 清空模块 static 状态（引擎重启时由 s39ainReset 调用）。
func (e *Engine) shCalcModuleReset() {
	shCalcNumBase = 0
	shCalcAccumulator = 0
}

func init() {
	registerModule(Module{
		Name: "ShCalc",
		Funcs: []ModuleFunc{
			{Name: "AddIntNum16", Entry: (*Engine).shCalcAddIntNum16},
			{Name: "AddIntNum32", Entry: (*Engine).shCalcAddIntNum32},
			{Name: "BitToNum", Entry: (*Engine).shCalcBitToNum},
			{Name: "CmpIntNum16", Entry: (*Engine).shCalcCmpIntNum16},
			{Name: "CmpIntNum32", Entry: (*Engine).shCalcCmpIntNum32},
			{Name: "DivIntNum16", Entry: (*Engine).shCalcDivIntNum16},
			{Name: "DivIntNum32", Entry: (*Engine).shCalcDivIntNum32},
			{Name: "GetIntNum16", Entry: (*Engine).shCalcGetIntNum16},
			{Name: "GetIntNum32", Entry: (*Engine).shCalcGetIntNum32},
			{Name: "GetLengthNum16", Entry: (*Engine).shCalcGetLengthNum16},
			{Name: "GetLengthNum32", Entry: (*Engine).shCalcGetLengthNum32},
			{Name: "GetRandomNumA", Entry: (*Engine).shCalcGetRandomNumA},
			{Name: "MulIntNum16", Entry: (*Engine).shCalcMulIntNum16},
			{Name: "MulIntNum32", Entry: (*Engine).shCalcMulIntNum32},
			{Name: "NumToBit", Entry: (*Engine).shCalcNumToBit},
			{Name: "NumToRate", Entry: (*Engine).shCalcNumToRate},
			{Name: "NumToRateNum", Entry: (*Engine).shCalcNumToRateNum},
			{Name: "SetIntNum16", Entry: (*Engine).shCalcSetIntNum16},
			{Name: "SetIntNum32", Entry: (*Engine).shCalcSetIntNum32},
			{Name: "SetIntNumBase", Entry: (*Engine).shCalcSetIntNumBase},
			{Name: "SetRandomSeed", Entry: (*Engine).shCalcSetRandomSeed},
			{Name: "SubIntNum16", Entry: (*Engine).shCalcSubIntNum16},
			{Name: "SubIntNum32", Entry: (*Engine).shCalcSubIntNum32},
		},
		Reset: (*Engine).shCalcModuleReset,
	})
}
