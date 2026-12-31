// RandMT 模块：modules/RandMT/RandMT.c 与 src/mt19937-1.c 的忠实移植。
//
// 对应上游文件：
//   - modules/RandMT/RandMT.c：DLL 入口 Get / GetNoOverlap / Init；
//   - src/mt19937-1.c：MT19937 的实数版 sgenrand/genrand；
//   - src/randMT.h：两个函数的接口。
//
// 位级一致性：上游 mt 是 unsigned long（64 位平台为 64 位），但 sgenrand
// 每步都 & 0xffffffff，genrand 的掩码、移位和异或也都只在低 32 位上有定义，
// 因此用 uint32 运算与上游逐位一致。genrand 返回
// (double)y * 2.3283064370807974e-10，即 y / 4294967295.0（不是 2^32），
// 所以 y == 0xffffffff 时恰好返回 1.0，调用方 (int)(g*num)+1 可能得到
// num+1；这是上游行为，必须保留。
//
// 与上游的差别：上游 RandMT.Init / Math.RandMTInit 只读 seed 不播种
// （TRACE_UNIMPLEMENTED）。为了满足“同一 seed 产生同一序列”且不留空实现，
// 这里让 Init 调用 randMTSgenrand；未调用 Init 时 genrand 仍走
// mt19937-1.c 的默认种子 4357。
//
// 跨文件说明：本文件提供包级 randMTSgenrand/randMTGenrand 供 Math 模块
// （mod_math.go）共用。cmd_z.go、cmd_y.go 各自已有独立的历史 MT 状态，
// 不在本文件范围内合并。
package engine

// MT19937 参数（mt19937-1.c）。
const (
	randMTN         = 624
	randMTM         = 397
	randMTMatrixA   = 0x9908b0df // constant vector a
	randMTUpperMask = 0x80000000 // most significant w-r bits
	randMTLowerMask = 0x7fffffff // least significant r bits

	// 实数返回值的换算系数：1 / (2^32 - 1)。
	randMTRealScale = 2.3283064370807974e-10
)

// randMTMag01 对应 genrand 内的 static mag01：mag01[x] = x * MATRIX_A。
var randMTMag01 = [2]uint32{0, randMTMatrixA}

var (
	// randMTState 对应 mt19937-1.c 的 static unsigned long mt[N]。
	randMTState [randMTN]uint32
	// randMTIndex 对应 mti；N+1 表示尚未播种。
	randMTIndex = randMTN + 1
)

// randMTSgenrand 对应 sgenrand：用 Knuth 线性同余序列初始化状态。
//
// 上游注释要求 seed 非 0，但代码并不检查；这里同样不检查。
// 循环结束时 mti == N，下一次 genrand 会直接生成一整块状态。
func randMTSgenrand(seed uint32) {
	randMTState[0] = seed
	for randMTIndex = 1; randMTIndex < randMTN; randMTIndex++ {
		// uint32 乘法按 2^32 回绕，等价于上游的 & 0xffffffff。
		randMTState[randMTIndex] = 69069 * randMTState[randMTIndex-1]
	}
}

// randMTGenrand 对应 genrand：返回 [0,1] 上的伪随机实数。
func randMTGenrand() float64 {
	if randMTIndex >= randMTN {
		if randMTIndex == randMTN+1 {
			// 上游默认种子：调用方没有 sgenrand 时用它。
			randMTSgenrand(4357)
		}

		kk := 0
		for ; kk < randMTN-randMTM; kk++ {
			y := (randMTState[kk] & randMTUpperMask) | (randMTState[kk+1] & randMTLowerMask)
			randMTState[kk] = randMTState[kk+randMTM] ^ (y >> 1) ^ randMTMag01[y&1]
		}
		for ; kk < randMTN-1; kk++ {
			y := (randMTState[kk] & randMTUpperMask) | (randMTState[kk+1] & randMTLowerMask)
			randMTState[kk] = randMTState[kk+(randMTM-randMTN)] ^ (y >> 1) ^ randMTMag01[y&1]
		}
		y := (randMTState[randMTN-1] & randMTUpperMask) | (randMTState[0] & randMTLowerMask)
		randMTState[randMTN-1] = randMTState[randMTM-1] ^ (y >> 1) ^ randMTMag01[y&1]

		randMTIndex = 0
	}

	y := randMTState[randMTIndex]
	randMTIndex++
	// Tempering（mt19937-1.c 的 TEMPERING_* 宏）。
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18

	return float64(y) * randMTRealScale
}

// randMTInit 对应 RandMT.Init：读 seed 并初始化共享的 MT 状态。
func (e *Engine) randMTInit() {
	seed := e.getCaliValue()
	randMTSgenrand(uint32(seed))
}

// randMTGet 对应 Get：产生 1..num 的乱数写入变量。
//
// num 为 0 或 1 时直接写 num；否则 (int)(genrand()*num)+1。genrand 可能
// 恰好为 1.0，此时结果是 num+1，随后按 uint16 截断，与上游一致。
func (e *Engine) randMTGet() {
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

// randMTGetNoOverlap 对应 GetNoOverlap：产生 min..min+n-1（理论上）的乱数。
// 与上游一样不做 n==0 的特殊处理，genrand 为 1.0 时也会越界一格。
func (e *Engine) randMTGetNoOverlap() {
	min := e.getCaliValue()
	n := e.getCaliValue()
	v := e.getCaliVariable()
	if v == nil {
		return
	}
	*v = VMVar(int(randMTGenrand()*float64(n)) + min)
}

// resetRandMTModule 对应模块 Reset：回到“未播种”状态。
// 下一次取数会使用 mt19937-1.c 的默认种子 4357；需要固定序列时由脚本
// 调用 Init 重新播种。
func resetRandMTModule(*Engine) {
	randMTState = [randMTN]uint32{}
	randMTIndex = randMTN + 1
}

func init() {
	registerModule(Module{
		Name: "RandMT",
		Funcs: []ModuleFunc{
			{Name: "Get", Entry: (*Engine).randMTGet},
			{Name: "GetNoOverlap", Entry: (*Engine).randMTGetNoOverlap},
			{Name: "Init", Entry: (*Engine).randMTInit},
		},
		Reset: resetRandMTModule,
	})
}
