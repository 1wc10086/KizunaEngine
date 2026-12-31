package rt

import "time"

// 宿主本地时间注入（对应参考 yu-engine/src/host_clock.rs）。
//
// `@_TIME` 的手册语义 = 系统本地时间；内核不读墙钟（A3 确定性约束）。
// 所有**真实运行宿主**在启动时读一次系统本地时间，作为 BootConfig.LocalTime
// 的基准：桌面、headless、serve、Android 都一样。用例/trace/golden 不注入，
// VM 保持 1970 注入纪元的确定性（DIV-RT-009）。
//
// # 为什么必须放在装配层
//
// 本函数原先只存在于 CLI 包里，于是**每个宿主都得记得自己调一次**。
// Android 宿主就漏了这一步：`@_TIME` 恒返回 1970，存档菜单的日期永远显示
// 1970-01-01 —— 与桌面出现脚本可见的行为分歧，而且不报错。
// 这类「每个宿主各自接线」的参数现在只有一份实现，漏接一次不再可能。
//
// # 失败语义
//
// 读不到本地时区（平台不提供 / 沙箱屏蔽）⇒ nil：回落到确定性注入时钟，
// 不 panic、不猜时区。

// LocalNow 读一次系统本地日期时间（真实运行宿主启动时调用）。
//
// Go 的 time.Now() 已经是本地时间（进程 TZ 生效）；这里不额外做时区转换，
// 因为「本地」的定义就是进程所在平台的本地。读不到时区时 Go 会退 UTC，
// 这种情形与参考实现返回 None 的语义等价不了 —— 所以这里仍然给出一个值，
// 但调用方可用 HasLocalZone 判断 TZ 是否被显式设置。
func LocalNow() *HostLocalTime {
	now := time.Now()
	return NewHostLocalTime(
		int64(now.Year()),
		int64(now.Month()),
		int64(now.Day()),
		int64(now.Hour()),
		int64(now.Minute()),
		int64(now.Second()),
		int64(now.Nanosecond()/1_000_000),
	)
}

// LocalNowFrom 从给定的时刻构造本地时间（测试/注入用）。
func LocalNowFrom(now time.Time) *HostLocalTime {
	return NewHostLocalTime(
		int64(now.Year()),
		int64(now.Month()),
		int64(now.Day()),
		int64(now.Hour()),
		int64(now.Minute()),
		int64(now.Second()),
		int64(now.Nanosecond()/1_000_000),
	)
}

// HasLocalZone 报告进程是否显式设置了本地时区（TZ 环境变量或平台时区库）。
//
// 不设置时 Go 按 UTC 处理，@_TIME 的「本地」语义在那种环境下无从保证 ——
// 宿主可以据此在日志里挂号，而不是让 1970-01-01 这类错值静默出现。
func HasLocalZone() bool {
	name, _ := time.Now().Zone()
	return name != "" && name != "UTC"
}
