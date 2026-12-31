package engine

import (
	"strconv"

	"kizuna/enginego/brand/minori/ui"
	"kizuna/enginego/core"
)

// TitleMenu 是标题菜单的固定顺序；Key 与 Flutter TitleLayer 的 TitleKeys 对应。
//
// Mosaic 在原版是灰色的体验版入口，保留占位但不启用，避免热区下标与素材
// 上的六个按钮错位。
var TitleMenu = []struct {
	Key   string
	Label string
}{
	{"start", "New Game"},
	{"load", "Load Game"},
	{"config", "System"},
	{"museum", "Memories"},
	{"mosaic", "Mosaic"},
	{"quit", "Exit"},
}

// TitleHit 是 1024x640 标准标题的按钮矩形。
var TitleHit = [6][4]float32{
	{850, 100, 1024, 128},
	{850, 128, 1024, 157},
	{850, 157, 1024, 186},
	{850, 186, 1024, 214},
	{850, 214, 1024, 243},
	{850, 243, 1024, 271},
}

// TitleHitHD 是 1280x720 标题的按钮矩形。
var TitleHitHD = [6][4]float32{
	{1040, 22, 1268, 72},
	{1040, 72, 1268, 122},
	{1040, 122, 1268, 170},
	{1040, 170, 1268, 218},
	{0, 0, 0, 0},
	{1040, 218, 1268, 270},
}

// TitleHitSubdir 是 `topmenu/` 竖排菜单的按钮矩形（1280x720）。
var TitleHitSubdir = [6][4]float32{
	{300, 238, 354, 720},
	{406, 238, 479, 720},
	{532, 238, 649, 720},
	{701, 238, 855, 720},
	{0, 0, 0, 0},
	{909, 238, 980, 720},
}

// TitleAssets 是标题画面选中的底图、悬停图和热区。
type TitleAssets struct {
	Base string
	Over string
	Hits [6][4]float32
}

// TitleBgIndex 按通关/看过 OP 选择标题底图阶段。
func TitleBgIndex(hasProgress, hasOpSeen bool) int {
	if hasProgress {
		return 2
	}
	if hasOpSeen {
		return 1
	}
	return 0
}

// ResolveTitleAssets 按素材是否存在推导标题画面。
//
// exists 由调用方提供（VFS 的图片探测）；函数本身不知道封包格式，便于测试。
// 候选顺序与原程序一致：已通关时优先高阶段图，未通关时优先初始图，
// 但都保留后面的候选，缺图时不会黑屏。
func ResolveTitleAssets(exists func(string) bool, family ui.UiFamily, hasProgress, hasOpSeen, memoriesUnlocked bool) TitleAssets {
	index := TitleBgIndex(hasProgress, hasOpSeen)
	candidates := []int{index, 1, 2, 3, 0}
	if hasProgress {
		candidates = []int{index, 3, 2, 1, 0}
	}
	for _, n := range candidates {
		flat := "topmenu" + strconv.Itoa(n) + ".png"
		if !exists(flat) {
			continue
		}
		over := "topmenu" + strconv.Itoa(n) + "over.png"
		if !exists(over) {
			over = ""
		}
		return TitleAssets{Base: flat, Over: over, Hits: defaultTitleHits(family)}
	}
	if family == ui.UiFamilyClassic {
		if assets, ok := classicTitleAssets(exists, hasProgress, memoriesUnlocked); ok {
			return assets
		}
	}
	baseCandidates := []string{"topmenu/TopMenu.png", "topmenu/TopMenuA.png"}
	if memoriesUnlocked {
		baseCandidates = []string{"topmenu/TopMenuA.png", "topmenu/topMenuMemories.png", "topmenu/topMenu.png"}
	}
	for _, base := range baseCandidates {
		if !exists(base) {
			continue
		}
		over := ""
		for _, candidate := range []string{"topmenu/TopMenuA0.png", "topmenu/TopMenuOver.png"} {
			if exists(candidate) {
				over = candidate
				break
			}
		}
		return TitleAssets{Base: base, Over: over, Hits: TitleHitSubdir}
	}
	return TitleAssets{Hits: defaultTitleHits(family)}
}

func defaultTitleHits(family ui.UiFamily) [6][4]float32 {
	if family == ui.UiFamilyClassic {
		return ui.TitleHitClassic
	}
	if family == ui.UiFamilyHd {
		return TitleHitHD
	}
	return TitleHit
}

// ClassicTitleAssets 处理 800x600 的 title1..5 阶段图。
func classicTitleAssets(exists func(string) bool, hasProgress, memoriesUnlocked bool) (TitleAssets, bool) {
	var base, over string
	memories := false
	switch {
	case hasProgress && exists("title5.png"):
		base, over, memories = "title5.png", "title5Over.png", true
	case exists("title1.png"):
		base, over = "title1.png", "title1Over.png"
	case memoriesUnlocked && exists("topmenu2.png"):
		base, over, memories = "topmenu2.png", "topmenu2Over.png", true
	case exists("topmenu.png"):
		base, over = "topmenu.png", "topmenuOver.png"
	default:
		return TitleAssets{}, false
	}
	hits := ui.TitleHitClassic
	if !memories {
		hits[3] = [4]float32{}
	}
	if !exists(over) {
		over = ""
	}
	return TitleAssets{Base: base, Over: over, Hits: hits}, true
}

// TitleMenuItems 把标题热区转成宿主协议项。
func TitleMenuItems(assets TitleAssets, memoriesUnlocked bool) []core.TitleMenuItem {
	items := make([]core.TitleMenuItem, 0, len(TitleMenu))
	for i, item := range TitleMenu {
		hit := assets.Hits[i]
		enabled := hit[2] > hit[0] && hit[3] > hit[1]
		if item.Key == "museum" && !memoriesUnlocked {
			enabled = false
		}
		if item.Key == "mosaic" {
			enabled = false
		}
		items = append(items, core.TitleMenuItem{
			Key: item.Key, Label: item.Label,
			X: int32(hit[0]), Y: int32(hit[1]),
			Width: uint32(hit[2] - hit[0]), Height: uint32(hit[3] - hit[1]),
			Enabled: enabled,
		})
	}
	return items
}

// MemoriesMenu 是鉴赏主页的固定顺序，Key 与运行时动作对应。
var MemoriesMenu = []struct {
	Key   string
	Label string
}{
	{"snaps", "CG"},
	{"movie", "Movie"},
	{"music", "Music"},
	{"scene", "Scene"},
	{"return", "Return"},
}

// MemoriesHit 是标准 1024x640 鉴赏主页的热区。
var MemoriesHit = [5][4]float32{
	{640, 84, 1024, 162},
	{640, 162, 1024, 242},
	{640, 242, 1024, 322},
	{640, 322, 1024, 400},
	{804, 562, 988, 628},
}

// MemoriesHitHD 是 1280x720 的热区。注意原版把 Music/Scene 的顺序画成
// 与数组不同的上下位置，这里保留原始矩形，不按名字重排。
var MemoriesHitHD = [5][4]float32{
	{175, 108, 410, 158}, // Snaps
	{175, 298, 410, 348}, // Movie
	{175, 234, 410, 286}, // Music
	{175, 172, 410, 222}, // Scene / Flashbacks
	{408, 356, 508, 418}, // Return
}

// MemoriesHitSubdir 是 `memories/baseUI.png` 的 1280x720 版面。
var MemoriesHitSubdir = [5][4]float32{
	{36, 175, 304, 275},   // Snaps
	{970, 175, 1230, 275}, // Movie
	{664, 175, 918, 275},  // Music
	{356, 175, 610, 275},  // Scene
	{550, 560, 730, 660},  // Return
}

// MemoriesAssets 是鉴赏主页选中的素材。
type MemoriesAssets struct {
	Base    string
	UILayer string
	Over    string
	Subdir  bool
	Hits    [5][4]float32
}

// ResolveMemoriesAssets 推导鉴赏主页素材；exists 由 VFS 图片探测提供。
func ResolveMemoriesAssets(exists func(string) bool, family ui.UiFamily, edenUI, hasFlashbacks bool) MemoriesAssets {
	if exists("memories.png") {
		over := ""
		if edenUI && exists("memoriesOver.png") {
			over = "memoriesOver.png"
		}
		return MemoriesAssets{Base: "memories.png", Over: over, Hits: memoriesHits(family)}
	}
	if exists("memories/base.png") && exists("memories/baseUI.png") {
		over := ""
		if exists("memories/baseUIOver.png") {
			over = "memories/baseUIOver.png"
		}
		return MemoriesAssets{
			Base: "memories/base.png", UILayer: "memories/baseUI.png",
			Over: over, Subdir: true, Hits: MemoriesHitSubdir,
		}
	}
	return MemoriesAssets{Hits: memoriesHits(family)}
}

func memoriesHits(family ui.UiFamily) [5][4]float32 {
	if family == ui.UiFamilyHd {
		return MemoriesHitHD
	}
	return MemoriesHit
}

// MemoriesMenuItems 把鉴赏热区转成宿主协议项；没有回想脚本时 Scene 项禁用。
func MemoriesMenuItems(assets MemoriesAssets, hasFlashbacks bool) []core.TitleMenuItem {
	out := make([]core.TitleMenuItem, 0, len(MemoriesMenu))
	for i, item := range MemoriesMenu {
		hit := assets.Hits[i]
		enabled := hit[2] > hit[0] && hit[3] > hit[1]
		if item.Key == "scene" && !hasFlashbacks {
			enabled = false
		}
		out = append(out, core.TitleMenuItem{
			Key: item.Key, Label: item.Label,
			X: int32(hit[0]), Y: int32(hit[1]),
			Width: uint32(hit[2] - hit[0]), Height: uint32(hit[3] - hit[1]),
			Enabled: enabled,
		})
	}
	return out
}

// TitleHitAt 返回命中的菜单下标；热区为空或点在外部时返回 -1。
func TitleHitAt(assets TitleAssets, x, y float32) int {
	for i, r := range assets.Hits {
		if r[2] <= r[0] || r[3] <= r[1] {
			continue
		}
		if x >= r[0] && x < r[2] && y >= r[1] && y < r[3] {
			return i
		}
	}
	return -1
}
