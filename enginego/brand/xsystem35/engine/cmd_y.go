// Y 系列命令：cmdy.c 的忠实移植。
//
// 对应上游 src/cmdy.c：
//   - Y1 初始化消息区域，或只把文字显示位置移回左上角；
//   - Y2 清空系统变量 D01〜D20；
//   - Y3 / Y1003 读取输入并做键等待，其中包含 Rance4 地图导航的 hack；
//   - Y4 生成 1..n 的随机数写入系统变量 0；
//   - Y1900 设置 patch_ec 并初始化 CD-DA BGM。
//
// 跨文件状态（上游是全局或 static）：
//   - y3waitFlags 对应全局 Y3waitFlags（初值 KEYWAIT_CANCELABLE），
//     hacks.go 通过 setY3WaitFlags 修改；
//   - y3Rance4Count 对应 rance4_Y3_IM_hack 的 static count；
//   - y3Mt/y3Mti 对应 mt19937-1.c 的 static 状态，供 Y4 的 genrand() 使用。
//
// 与上游的差别：
//   - sys_wait_vsync() 映射为一帧的 e.sleep(16)（与 scheduler 的让出节奏一致）；
//   - cancel_yield() 是 scheduler.h 的 inline，直接清调度请求；
//   - TRACE 是调试构建日志，省略。
package engine

import (
	"time"

	"kizuna/enginego/brand/xsystem35/ald"
)

// y3waitFlags 对应 cmdy.c 的全局 Y3waitFlags。
var y3waitFlags = keywaitCancelable

// setY3WaitFlags 供 hacks.go 修改 Y3waitFlags（对应上游直接赋值）。
func setY3WaitFlags(v int) { y3waitFlags = v }

// y3Rance4Count 对应 rance4_Y3_IM_hack 的 static count。
var y3Rance4Count int

// ---- MT19937（mt19937-1.c 的实数版）----

// MT19937 参数与上游 mt19937-1.c 完全一致。
const (
	y3MtN         = 624
	y3MtM         = 397
	y3MtMatrixA   = 0x9908b0df
	y3MtUpperMask = 0x80000000
	y3MtLowerMask = 0x7fffffff
)

var (
	y3Mt  [y3MtN]uint32
	y3Mti = y3MtN + 1 // N+1 表示尚未初始化
)

// y3Sgenrand 对应 sgenrand：用 Knuth 乘法同余序列初始化状态。
func y3Sgenrand(seed uint32) {
	y3Mt[0] = seed
	for y3Mti = 1; y3Mti < y3MtN; y3Mti++ {
		// uint32 乘法在 Go 里按定义回绕，与 C 的 unsigned long 截断一致。
		y3Mt[y3Mti] = 69069 * y3Mt[y3Mti-1]
	}
}

// y3Genrand 对应 genrand：返回 [0,1) 区间的实数。
func y3Genrand() float64 {
	const (
		temperingMaskB = 0x9d2c5680
		temperingMaskC = 0xefc60000
	)
	mag01 := [2]uint32{0, y3MtMatrixA}

	if y3Mti >= y3MtN {
		if y3Mti == y3MtN+1 {
			// 上游 main() 启动时调用 sgenrand(getpid())；这里没有进程号，
			// 用时间戳代替，保证每次运行的随机序列不同。
			y3Sgenrand(uint32(time.Now().UnixNano()))
		}
		kk := 0
		for ; kk < y3MtN-y3MtM; kk++ {
			y := (y3Mt[kk] & y3MtUpperMask) | (y3Mt[kk+1] & y3MtLowerMask)
			y3Mt[kk] = y3Mt[kk+y3MtM] ^ (y >> 1) ^ mag01[y&1]
		}
		for ; kk < y3MtN-1; kk++ {
			y := (y3Mt[kk] & y3MtUpperMask) | (y3Mt[kk+1] & y3MtLowerMask)
			y3Mt[kk] = y3Mt[kk+(y3MtM-y3MtN)] ^ (y >> 1) ^ mag01[y&1]
		}
		y := (y3Mt[y3MtN-1] & y3MtUpperMask) | (y3Mt[0] & y3MtLowerMask)
		y3Mt[y3MtN-1] = y3Mt[y3MtM-1] ^ (y >> 1) ^ mag01[y&1]
		y3Mti = 0
	}

	y := y3Mt[y3Mti]
	y3Mti++
	// Tempering：与上游的移位和掩码一一对应。
	y ^= y >> 11
	y ^= (y << 7) & temperingMaskB
	y ^= (y << 15) & temperingMaskC
	y ^= y >> 18
	return float64(y) * 2.3283064370807974e-10
}

// rance4Y3IMHack 对应 cmdy.c 的 rance4_Y3_IM_hack。
//
// Rance4 的地图 UI 是“Y 3,1: IM MX,MY:”的忙循环：只有 COUNT 到 16 的瞬间
// 按键才算一次移动。上游的输入命令每帧限流一次，导致必须按住按钮最多
// 512ms。这个 hack 在“有按钮按下”时直接处理紧随其后的 IM 命令，并取消
// 调度器的强制让出，让 COUNT 快速累加。
func (e *Engine) rance4Y3IMHack() {
	buttonPressed := e.getInputInfo()
	if buttonPressed == 0 {
		e.sleep(16) // 相当于 sys_wait_vsync
		y3Rance4Count = 0
	}
	e.commandIM()
	// C 的短路求值：只有按下时才 ++count；count&15 非零才取消让出。
	if buttonPressed != 0 {
		y3Rance4Count++
		if y3Rance4Count&15 != 0 {
			e.sched.yieldRequested = false // cancel_yield()
		}
	}
}

// commandY 对应 cmdy.c 的 commandY。
func (e *Engine) commandY() {
	p1 := e.getCaliValue()
	p2 := e.getCaliValue()

	switch p1 {
	case 1:
		if p2 == 0 {
			// 消息区域初始化，并把文字位置设到左上角。
			e.msgNextPage(true)
		} else if p2 == 1 {
			// 只把文字显示位置设到左上角，不清窗口。
			e.msgNextPage(false)
		}
	case 2:
		// 初始化系统变量 D01〜D20。
		for i := 0; i < 20; i++ {
			e.SysVar[i+1] = 0
		}
	case 3, 1003: // 1003 是 Rance4 ver2.05 的同一命令
		// 先看下一个命令是不是 IM：是的话交给 hack 立即处理。
		origPC := e.slGetIndex()
		if p2 == 1 && e.slGetc() == 'I' && e.slGetc() == 'M' {
			e.rance4Y3IMHack()
			return
		}
		e.slJmpNear(origPC)

		switch p2 {
		case 10000:
			y3waitFlags = keywaitNoncancelable
		case 10001:
			y3waitFlags = keywaitCancelable
		case 0:
			e.SysVar[0] = VMVar(e.getInputInfo())
		default:
			if p1 == 1003 {
				e.keyReleaseWait(sys35KeyRET, false)
			} else if gameID == gameRance4V2 && p2 == 1 {
				// Rance4 v2 的 UI 循环也检查键盘：有键按下就立即返回。
				if e.getInputInfo() != 0 {
					break
				}
			}
			e.SysVar[0] = VMVar(e.keyWait(16*p2, y3waitFlags|keywaitSkippable))
		}
	case 4:
		// 1〜n 的随机数写进系统变量 0。
		if p2 == 0 || p2 == 1 {
			e.SysVar[0] = VMVar(p2)
		} else {
			e.SysVar[0] = VMVar(int(y3Genrand()*float64(p2)) + 1)
		}
	case 1900:
		// patch_ec 覆盖：cmd_e.go 的 effectivePatchEC 是惰性默认值，
		// 这里同时标记已初始化，避免默认值把 Y1900 的设置盖回去。
		patchEC = p2 == 1
		patchECInited = true
		if e.Music != nil {
			e.cmdSCDStop()
			e.cdUsesArchive = true
			e.Music.BGMSource(ald.DRIFileWAVE, 999)
		}
	default:
		e.logWarning("Y undefined command %d", p1)
	}
}
