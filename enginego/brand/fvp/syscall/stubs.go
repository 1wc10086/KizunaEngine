// 兜底桩名单：完整抄录自 Rust subsystem/components/syscalls/generated.rs 的
// SYSCALL_SPECS（149 条，由 syscalls_extracted.csv 自动生成，argc 一并记录于注释来源）。
// 原版做法（world.rs）：先注册显式 handler，未覆盖的 spec 名一律挂 UnimplementedNamed
// 桩（记一条 warn 日志后返回 Nil），已注册者保持优先。
// 本包照此：handlers 表优先；命中 StubNames 但无 handler → Nil + 仅首次日志；
// 名单外未知 → Nil + 仅首次日志（不 bail，脚本继续跑——与 Rust 非 host-session 行为一致）。
package syscall

// StubNames 是 generated.rs SYSCALL_SPECS 的完整名单（149），逐条抄录，顺序同原文件。
var StubNames = []string{
	"AudioLoad", "AudioPlay", "AudioSilentOn", "AudioState", "AudioStop", "AudioType", "AudioVol",
	"BREAKPOINT", "ColorSet", "ControlMask", "ControlPulse", "CursorChange", "CursorMove", "CursorShow",
	"Debmess", "Dissolve", "DissolveWait", "ExitDialog", "ExitMode", "FlagGet", "FlagSet", "FloatToInt",
	"GaijiLoad", "GraphLoad", "GraphRGB", "HistoryGet", "HistorySet", "InputFlash", "InputGetCursIn",
	"InputGetCursX", "InputGetCursY", "InputGetDown", "InputGetEvent", "InputGetRepeat", "InputGetState",
	"InputGetUp", "InputGetWheel", "InputSetClick", "IntToText", "LipAnim", "LipSync", "Load",
	"MenuMessSkip", "MotionAlpha", "MotionAlphaStop", "MotionAlphaTest", "MotionAnim", "MotionAnimStop",
	"MotionAnimTest", "MotionMove", "MotionMoveR", "MotionMoveRStop", "MotionMoveRTest", "MotionMoveS2",
	"MotionMoveS2Stop", "MotionMoveS2Test", "MotionMoveStop", "MotionMoveTest", "MotionMoveZ",
	"MotionMoveZStop", "MotionMoveZTest", "MotionPause", "Movie", "MovieState", "MovieStop", "PartsAssign",
	"PartsLoad", "PartsMotion", "PartsMotionPause", "PartsMotionStop", "PartsMotionTest", "PartsRGB",
	"PartsSelect", "PrimExitGroup", "PrimGroupIn", "PrimGroupMove", "PrimGroupOut", "PrimHit",
	"PrimSetAlpha", "PrimSetBlend", "PrimSetDraw", "PrimSetNull", "PrimSetOP", "PrimSetRS", "PrimSetRS2",
	"PrimSetSnow", "PrimSetSprt", "PrimSetText", "PrimSetTile", "PrimSetUV", "PrimSetWH", "PrimSetXY",
	"PrimSetZ", "Rand", "SaveCreate", "SaveData", "SaveThumbSize", "SaveWrite", "Snow", "SnowStart",
	"SnowStop", "SoundLoad", "SoundMasterVol", "SoundPlay", "SoundSilentOn", "SoundStop", "SoundType",
	"SoundTypeVol", "SoundVol", "SysAtSkipName", "SysProjFolder", "TextBuff", "TextClear", "TextColor",
	"TextFont", "TextFontCount", "TextFontGet", "TextFontName", "TextFontSet", "TextFormat", "TextFunction",
	"TextOutSize", "TextPause", "TextPos", "TextPrint", "TextRepaint", "TextShadowDist", "TextSize",
	"TextSkip", "TextSpace", "TextSpeed", "TextSuspendChr", "TextTest", "ThreadExit", "ThreadNext",
	"ThreadRaise", "ThreadSleep", "ThreadStart", "ThreadWait", "TimerGet", "TimerSet", "TimerSuspend",
	"TitleMenu", "V3DMotion", "V3DMotionPause", "V3DMotionStop", "V3DMotionTest", "V3DSet", "WindowMode",
}

var stubSet = func() map[string]bool {
	m := make(map[string]bool, len(StubNames))
	for _, n := range StubNames {
		m[n] = true
	}
	return m
}()

// IsStubName 名单内但无真实 handler 时为真（测试与覆盖统计用）。
func IsStubName(name string) bool {
	if _, ok := handlers[name]; ok {
		return false
	}
	return stubSet[name]
}

// HandlerCount 已注册真实 handler 数（不含别名去重前）。
func HandlerCount() int { return len(handlers) }
