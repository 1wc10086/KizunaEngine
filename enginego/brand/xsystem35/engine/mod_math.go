// Math 模块：modules/Math/Math.c 的忠实移植。
//
// 对应上游文件：modules/Math/Math.c（通用数学/乱数 DLL，用于
// 《OnlyYou -リ・クスル》等）。
//
// 实现范围：RandMTInit、RandMTGet、RandMTMakeNumTable、RandMTGetNumTable。
// 乱数本体来自 src/mt19937-1.c，已在 mod_randmt.go 里实现（randMTGenrand），
// 两个 DLL 在上游共用同一个全局生成器，这里也共用同一份包级状态。
//
// 与上游的差别：上游 Math.RandMTInit 只读 seed 不播种（TRACE 里打印）。
// 为了满足“同一 seed 产生同一序列”且不留空实现，这里调用 randMTSgenrand；
// 未调用 Init 时 genrand 仍使用 mt19937-1.c 的默认种子 4357。
package engine

// mathNumTblMax 对应 Math.c 的 static int numtblmax。
var mathNumTblMax int

// mathRandMTInit 对应 RandMTInit：读 seed 并初始化共享的 MT 状态。
func (e *Engine) mathRandMTInit() {
	seed := e.getCaliValue()
	randMTSgenrand(uint32(seed))
}

// mathRandMTGet 对应 RandMTGet：产生 1..num 的乱数写入变量。
// num 为 0/1 时直接写 num，否则 (int)(genrand()*num)+1（genrand 可为 1.0，
// 结果可能是 num+1，最后按 uint16 截断）。
func (e *Engine) mathRandMTGet() {
	num := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	if num == 0 || num == 1 {
		*v = VMVar(num)
	} else {
		*v = VMVar(int(randMTGenrand()*float64(num)) + 1)
	}
}

// mathRandMTMakeNumTable 对应 RandMTMakeNumTable：设置乱数表的最大值。
func (e *Engine) mathRandMTMakeNumTable() {
	mathNumTblMax = e.getCaliValue()
}

// mathRandMTGetNumTable 对应 RandMTGetNumTable：从乱数表取 1..numtblmax。
// 上游没有对 numtblmax == 0 做特殊处理，这里也保留原样。
func (e *Engine) mathRandMTGetNumTable() {
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	*v = VMVar(int(randMTGenrand()*float64(mathNumTblMax)) + 1)
}

// resetMathModule 对应模块 Reset：清零 static numtblmax。
func resetMathModule(*Engine) {
	mathNumTblMax = 0
}

func init() {
	registerModule(Module{
		Name: "Math",
		Funcs: []ModuleFunc{
			{Name: "RandMTGet", Entry: (*Engine).mathRandMTGet},
			{Name: "RandMTGetNumTable", Entry: (*Engine).mathRandMTGetNumTable},
			{Name: "RandMTInit", Entry: (*Engine).mathRandMTInit},
			{Name: "RandMTMakeNumTable", Entry: (*Engine).mathRandMTMakeNumTable},
		},
		Reset: resetMathModule,
	})
}
