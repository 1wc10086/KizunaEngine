package vfs

import "fmt"

// GameProfile 是与具体作品无关的启动元数据。
//
// 已知配置只是回退数据，不是准入名单：任何新作品都能靠 general 推导启动。
type GameProfile struct {
	ID          string
	EntryScript string
	Canvas      [2]uint32
	EdenUI      bool
	// FallbackUI 只在推导不出子目录界面顺序时使用；没有时为 nil。
	FallbackUI *WorkFallback
}

// WorkFallback 是按作品记录的子目录界面顺序。
//
// 只有游戏目录里没有 exe、读不到原程序的脚本表与布局表时才需要它：
// 画面排列顺序与路线字母、回想脚本名并不一致，无法从素材推导。
type WorkFallback struct {
	ID string
	// RouteScreenOrder 是路线选择页从左到右竖条各自开始的脚本。
	RouteScreenOrder []string
	// RecallColumnOrder 是回想版面按列（从左到右、列内从上到下）对应的脚本。
	RecallColumnOrder []string
}

// GenesisFallback 是 Trinoline Genesis 的顺序。
//
// 来源：genesis.exe 的路线矩形表（.rdata 0x51b1a0）与回想脚本表（.data 0x547010）。
var GenesisFallback = WorkFallback{
	ID:                "genesis",
	RouteScreenOrder:  []string{"FDB00.sc", "FDD01.sc", "FDC00.sc", "FDE01.sc", "FDA00.sc", "FDF01.sc"},
	RecallColumnOrder: []string{"memB.sc", "memD.sc", "memC.sc", "memE1.sc", "memE2.sc", "memA.sc", "memF1.sc", "memF2.sc"},
}

// workFallbacks 对应 Rust 的 WORK_FALLBACKS。
var workFallbacks = []*WorkFallback{&GenesisFallback}

// profileFallback 是已知配置的入口与画布回退。
type profileFallback struct {
	id     string
	entry  string
	canvas [2]uint32
	edenUI bool
}

// profileFallbacks 对应 Rust 的 FALLBACKS，顺序即优先级。
var profileFallbacks = []profileFallback{
	{id: "eden", entry: "a001.sc", canvas: [2]uint32{1024, 640}, edenUI: true},
	{id: "perseus", entry: "test.sc", canvas: [2]uint32{1280, 720}},
}

// defaultCanvas 是推导不出画布时的回退。
var defaultCanvas = [2]uint32{1024, 640}

// InferProfile 从 PAZ 前缀、请求的 profile 名与脚本表推导启动配置。
//
// requested 为空或 "auto" 时使用由 PAZ 前缀推出的自动 ID；
// 否则使用调用方指定的 ID（设置页的兼容选项）。
func InferProfile(prefix, requested string, scripts []string) (GameProfile, error) {
	var automatic string
	switch asciiLower(prefix) {
	case "":
		automatic = "paz-v0"
	case "eden_main", "eden_plusmosaic":
		automatic = "eden"
	default:
		automatic = asciiLower(prefix)
	}
	id := automatic
	if requested != "" && requested != "auto" {
		id = requested
	}
	var fallback *profileFallback
	for i := range profileFallbacks {
		if profileFallbacks[i].id == id {
			fallback = &profileFallbacks[i]
			break
		}
	}
	find := func(name string) (string, bool) {
		for _, script := range scripts {
			if asciiLower(script) == asciiLower(name) {
				return script, true
			}
		}
		return "", false
	}
	var entry string
	var ok bool
	if fallback != nil {
		entry, ok = find(fallback.entry)
	} else {
		for _, name := range []string{"test.sc", "start.sc", "main.sc", "a001.sc"} {
			if entry, ok = find(name); ok {
				break
			}
		}
		if !ok && len(scripts) == 1 {
			entry, ok = scripts[0], true
		}
	}
	if !ok {
		return GameProfile{}, fmt.Errorf(
			"Minori profile %q (PAZ %q): cannot infer startup script from %d entries; an entry configuration is required",
			id, prefix, len(scripts))
	}
	profile := GameProfile{ID: id, EntryScript: entry, Canvas: defaultCanvas}
	if fallback != nil {
		profile.Canvas = fallback.canvas
		profile.EdenUI = fallback.edenUI
	}
	for _, work := range workFallbacks {
		if work.ID == id {
			profile.FallbackUI = work
			break
		}
	}
	return profile, nil
}
