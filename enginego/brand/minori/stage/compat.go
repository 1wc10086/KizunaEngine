package stage

import (
	"math"
	"sync"
)

// DefaultTPS 是 VM 调度器的默认频率（100 Hz），与 Rust 参考里的
// eden_vm::Scheduler::DEFAULT_TPS 一致：所有毫秒计时都以它为基准。
const DefaultTPS = 100

const (
	maxI32 = int32(1<<31 - 1)
	minI32 = -maxI32 - 1
	maxI64 = int64(1<<63 - 1)
	minI64 = -maxI64 - 1
)

// satAddI64 对应 Rust i64 的 saturating_add。
func satAddI64(a, b int64) int64 {
	if b > 0 && a > maxI64-b {
		return maxI64
	}
	if b < 0 && a < minI64-b {
		return minI64
	}
	return a + b
}

// satAddI32 对应 Rust i32 的 saturating_add。
func satAddI32(a, b int32) int32 {
	v := int64(a) + int64(b)
	if v > int64(maxI32) {
		return maxI32
	}
	if v < int64(minI32) {
		return minI32
	}
	return int32(v)
}

// satSubI32 对应 Rust i32 的 saturating_sub。
func satSubI32(a, b int32) int32 {
	return satAddI32(a, -b)
}

// satNegI32 对应 Rust i32 的 saturating_neg。
func satNegI32(v int32) int32 {
	if v == minI32 {
		return maxI32
	}
	return -v
}

// satAddU32 对应 Rust u32 的 saturating_add。
func satAddU32(a, b uint32) uint32 {
	c := a + b
	if c < a {
		return ^uint32(0)
	}
	return c
}

// satAddU16 对应 Rust u16 的 saturating_add。
func satAddU16(a, b uint16) uint16 {
	c := a + b
	if c < a {
		return ^uint16(0)
	}
	return c
}

// satAbsI64 对应 Rust i64 的 saturating_abs。
func satAbsI64(v int64) int64 {
	if v == minI64 {
		return maxI64
	}
	if v < 0 {
		return -v
	}
	return v
}

// unsignedAbs64 对应 Rust i64 的 unsigned_abs（i64::MIN 得到 1<<63）。
func unsignedAbs64(v int64) uint64 {
	if v < 0 {
		return uint64(-(v + 1)) + 1
	}
	return uint64(v)
}

// unsignedAbs32 对应 Rust i32 的 unsigned_abs。
func unsignedAbs32(v int32) uint32 {
	if v < 0 {
		return uint32(-(int64(v))) // i32::MIN 先升到 int64 再取负
	}
	return uint32(v)
}

// f64ToI32 复刻 Rust 的 `as i32`：截断，NaN 为 0，越界饱和。
func f64ToI32(v float64) int32 {
	if math.IsNaN(v) {
		return 0
	}
	if v >= float64(maxI32) {
		return maxI32
	}
	if v <= float64(minI32) {
		return minI32
	}
	return int32(v)
}

// f64ToI64 复刻 Rust 的 `as i64`。
func f64ToI64(v float64) int64 {
	if math.IsNaN(v) {
		return 0
	}
	if v >= float64(maxI64) {
		return maxI64
	}
	if v <= float64(minI64) {
		return minI64
	}
	return int64(v)
}

// remEuclid64 对应 Rust i64 的 rem_euclid（结果非负）。
func remEuclid64(a, m int64) int64 {
	r := a % m
	if r < 0 {
		r += m
	}
	return r
}

// fract32 对应 Rust f32 的 fract：x - trunc(x)。
func fract32(v float32) float32 {
	return v - float32(math.Trunc(float64(v)))
}

// truncF32 对应 Rust f32 的 trunc。
func truncF32(v float32) float32 {
	return float32(math.Trunc(float64(v)))
}

// clampF32 把 v 夹到 [lo, hi]。
func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// roundF32 对应 Rust f32 的 round（四舍五入，远离零）。
func roundF32(v float32) float32 {
	return float32(math.Round(float64(v)))
}

// asciiLower 对应 Rust 的 to_ascii_lowercase：只折叠 ASCII 字母。
func asciiLower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// equalFoldASCII 对应 Rust 的 eq_ignore_ascii_case。
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// lcg 是原程序的两处线性同余随机数发生器：
// x = x*214013 + 2531011，取 (x>>16)&0x7fff。
//
// Rust 参考用 thread_local 保存状态；Go 宿主是单线程渲染，
// 这里用互斥锁保护同一份全局序列，保持“所有效果共享一条随机序列”的语义。
type lcg struct {
	mu    sync.Mutex
	state uint32
}

func (r *lcg) next() uint32 {
	r.mu.Lock()
	x := r.state*214013 + 2531011
	r.state = x
	r.mu.Unlock()
	return (x >> 16) & 0x7fff
}

var (
	// sceneRand 对应 scene.rs 的 rand_u32（初值 1）。
	sceneRand = &lcg{state: 1}
	// stageRand 对应 stage_fx.rs 的 rand（初值 0x2545f491）。
	stageRand = &lcg{state: 0x2545_f491}
)
