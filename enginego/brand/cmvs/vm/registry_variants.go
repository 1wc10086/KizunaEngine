// 对应 Rust vm/dispatch/registry/variants.rs：按 profile 显式绑定的变体命令表。
// 变体语义永远不回退到基础语义（VariantTables 的顺序由 registry.go 按 Rust 宏的
// 定义顺序排列，entries_any_table 的遍历顺序依赖它）。
package vm

var KeyedArchivesTable = []CommandEntry{
	{0x0268, "register keyed script archive", CapBootstrap},
	{0x0269, "register keyed image archive", CapBootstrap},
	{0x026a, "register keyed sound archive", CapBootstrap},
	{0x026b, "register keyed music archive", CapBootstrap},
	{0x026c, "register keyed voice archive", CapBootstrap},
	{0x026d, "register keyed movie archive", CapBootstrap},
	{0x026e, "register keyed scene movie archive", CapBootstrap},
}

var MgvPlayerTable = []CommandEntry{
	{0x00c4, "open MGV player", CapMoviePlayer},
	{0x00c5, "stop MGV player", CapMoviePlayer},
	{0x00c6, "MGV player frame", CapMoviePlayer},
}

var DisplayCountTable = []CommandEntry{
	{0x03c7, "available display count", CapPlatform},
}

var FullscreenMonitorTable = []CommandEntry{
	{0x03c5, "fullscreen monitor selection mode", CapPlatform},
	{0x03c6, "select fullscreen monitor", CapPlatform},
}

var FontCellsTable = []CommandEntry{
	{0x010b, "font-cell direct text", CapText},
	{0x011d, "pixel text measurement", CapText},
	{0x0152, "font-cell append window", CapText},
	{0x0154, "font-cell direct window", CapText},
	{0x0157, "font-cell append window", CapText},
	{0x0159, "font-cell poll window", CapText},
	{0x0388, "auxiliary font face", CapText},
	{0x038b, "font-cell auxiliary text", CapText},
	{0x03ac, "font-cell mode", CapText},
	{0x03b8, "auxiliary line-break rules", CapText},
	{0x03b9, "auxiliary byte measurement", CapText},
	{0x03bb, "auxiliary pixel measurement", CapText},
}

var RainTable = []CommandEntry{
	{0x02a4, "create rain streak effect", CapParticleImages},
}

var ParticlesTable = []CommandEntry{
	{0x02a5, "create particle effect", CapParticleImages},
}

var ParticlesX87Table = []CommandEntry{
	{0x02a5, "create x87 particle effect", CapParticleImages},
}

var MovieControlTable = []CommandEntry{
	{0x031d, "scene movie stop frame", CapMovieState},
	{0x030d, "scene movie playback mode", CapMovieState},
	{0x030f, "scene movie segment and frame", CapMovieState},
}

var MovieSeekTable = []CommandEntry{
	{0x031c, "apply queued movie segment", CapMovieScene},
	{0x031b, "seek scene movie frame", CapMovieScene},
}

var FallingBillboardsTable = []CommandEntry{
	{0x02a2, "create falling billboard effect", CapParticleImages},
}

var FallingBillboardsX87Table = []CommandEntry{
	{0x02a2, "create x87 falling billboard effect", CapParticleImages},
}

var FragmentsTable = []CommandEntry{
	{0x02a8, "create image fragment effect", CapSceneRandom},
	{0x02ae, "query image fragment completion", CapScene},
}

var CollisionParticlesTable = []CommandEntry{
	{0x02a6, "create collision particle effect", CapParticleImages},
	{0x0330, "create collision mesh", CapScene},
	{0x0331, "release collision mesh", CapScene},
	{0x0332, "append collision vertex", CapScene},
}

var FadingParticlesTable = []CommandEntry{
	{0x02a7, "create fading particle effect", CapParticleImages},
}

var ListSelectTable = []CommandEntry{
	{0x037a, "select list button", CapButtonInput},
}

var ObjectQueueTable = []CommandEntry{
	{0x0025, "detach child queue", CapScene},
}

var TextAlphaTable = []CommandEntry{
	{0x02f9, "text alpha revision", CapSettings},
}

var PolarPointTable = []CommandEntry{
	{0x00d8, "integer polar point", CapMath},
	{0x00d9, "hundredth-degree polar point", CapMath},
}

var AudioPreloadTable = []CommandEntry{
	{0x0248, "preload audio", CapAudio},
	{0x0249, "release preloaded audio", CapAudio},
	{0x024a, "play preloaded audio", CapAudio},
	{0x024b, "stop preloaded audio", CapAudio},
	{0x024f, "preloaded audio volume", CapAudio},
}

var ScreenCoordinatesTable = []CommandEntry{
	{0x004e, "screen coordinate mode", CapScene},
}

var SeRestartTable = []CommandEntry{
	{0x00b4, "restart SE channel", CapAudio},
}

var SeGainTable = []CommandEntry{
	{0x00b8, "SE gain multiplier", CapAudio},
}

var MixerGainTable = []CommandEntry{
	{0x00a5, "device mixer gain", CapAudio},
}

var ActivationPassTable = []CommandEntry{
	{0x02c0, "activation check (reported as passed)", CapMath},
	{0x02c1, "activation check (reported as passed)", CapMath},
}

var LegacyEffectsTable = []CommandEntry{
	{0x02a3, "create legacy falling flakes", CapParticleImages},
	{0x02a1, "create legacy rain streak effect", CapParticleImages},
	{0x0294, "create magic effect", CapSceneImages},
	{0x0293, "create curtain effect", CapSceneImages},
	{0x0295, "create sprite effect", CapSceneImages},
	{0x0296, "create floating planes effect", CapSceneImages},
	{0x0297, "create vortex effect", CapSceneImages},
	{0x0290, "create snow field effect", CapSceneImages},
	{0x0292, "create circle effect", CapSceneImages},
	{0x0291, "create walk effect", CapScene},
	{0x02a0, "release effect object", CapScene},
	{0x02ae, "query effect object", CapScene},
	{0x02af, "set effect object parameter", CapScene},
}

var CameraMoveRollTable = []CommandEntry{
	{0x007d, "move camera XYZ with roll", CapCamera},
}

var CameraMoveXTable = []CommandEntry{
	{0x006e, "move camera X", CapCamera},
}

var DrawQueryTable = []CommandEntry{
	{0x004f, "object draw query", CapScene},
}

var SequenceWindowImageTable = []CommandEntry{
	{0x028b, "append window image replacement", CapSequence},
}

var WindowDrawScaleTable = []CommandEntry{
	{0x018b, "window draw scale", CapWindows},
}

var WindowChildImageTable = []CommandEntry{
	{0x0176, "window child image", CapWindowImages},
}

var ViewMotionTable = []CommandEntry{
	{0x0270, "stop view motion", CapCamera},
	{0x0271, "wait view motion", CapCameraWait},
	{0x0272, "view moving", CapCamera},
	{0x0273, "move view position", CapCamera},
	{0x0274, "move view angles", CapCamera},
}

var WindowScaleMotionTable = []CommandEntry{
	{0x01c0, "create window scale motion", CapWindows},
	{0x01c1, "set key window scale motion", CapWindows},
	{0x01c2, "start window scale motion", CapWindows},
}

var WindowPositionMotionTable = []CommandEntry{
	{0x01d4, "create window position motion", CapWindows},
	{0x01d5, "set key window position motion", CapWindows},
	{0x01d6, "start window position motion", CapWindows},
}

var WindowOpacityTrackTable = []CommandEntry{
	{0x01ca, "create window opacity track", CapWindows},
	{0x01cb, "set key window opacity track", CapWindows},
	{0x01cc, "start window opacity track", CapWindows},
}

var LogicalTextTable = []CommandEntry{
	{0x011c, "create text object with logical size", CapTextState},
}

var ImageTablesTable = []CommandEntry{
	{0x0017, "register stand image archive", CapBootstrap},
	{0x0018, "register auxiliary image archive", CapBootstrap},
	{0x0032, "stand scene image", CapSceneImages},
}

var WindowFullMoveTable = []CommandEntry{
	{0x02ec, "window full move", CapPlatform},
}

var BackgroundAudioTable = []CommandEntry{
	{0x02ed, "background audio output", CapAudio},
}

var InputPressTable = []CommandEntry{
	{0x019c, "input down edge", CapInput},
	{0x019e, "input down edge", CapInput},
	{0x01a0, "input down edge", CapInput},
	{0x01a2, "input down edge", CapInput},
	{0x01a4, "input down edge", CapInput},
	{0x01a6, "input down edge", CapInput},
	{0x01a8, "input down edge", CapInput},
	{0x01aa, "input down edge", CapInput},
	{0x01ac, "input down edge", CapInput},
	{0x01ae, "input down edge", CapInput},
	{0x01b0, "input down edge", CapInput},
	{0x01b2, "input down edge", CapInput},
	{0x01b4, "input down edge", CapInput},
	{0x01b6, "input down edge", CapInput},
	{0x01b8, "input down edge", CapInput},
	{0x01ba, "input down edge", CapInput},
	{0x01bc, "input down edge", CapInput},
	{0x02f0, "input down edge", CapInput},
	{0x02f1, "input down edge", CapInput},
	{0x02f2, "input down edge", CapInput},
	{0x02f3, "input down edge", CapInput},
	{0x02f4, "input down edge", CapInput},
	{0x02f5, "input down edge", CapInput},
}

var TextDialogTable = []CommandEntry{
	{0x02bc, "save comment", CapRuntime},
	{0x013c, "text input dialog", CapTextDialog},
}
