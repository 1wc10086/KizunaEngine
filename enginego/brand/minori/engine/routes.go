package engine

import (
	"strings"

	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/ui"
)

// DeriveRoutes 从 `topmenu/SelectRoute*` 素材与原程序的脚本/矩形表推导
// 路线选择页，返回按原程序路线顺序排列的各条路线。
//
// 对应参考实现 Engine::derive_routes。参考实现把结果缓存在 Engine 上；
// 这里只在进入新游戏时调用一次，所以每次重新推导，不占 Runtime 字段。
// 缺任一图片、或者推导不出一致的竖条数/对应关系时返回 nil：
// 宁可不显示路线选择，也绝不猜一个错误的路线。
func (r *Runtime) DeriveRoutes() []ui.Route {
	if r == nil || r.Vfs == nil {
		return nil
	}
	over := r.Vfs.Image("topmenu/SelectRouteOver.png")
	base := r.Vfs.Image("topmenu/SelectRoute.png")
	// 两张图缺一不可：竖条靠悬停图与底图的像素差异定位。
	if over == nil || base == nil {
		return nil
	}
	scripts := r.Vfs.ScriptNames()
	exes := r.Vfs.GameExecutables()
	isRecall := gallery.IsFlashbackScript

	// 脚本：先看 exe 里的路线脚本表，没有再按命名规律（数量以画面上推出的竖条数为准）。
	var route *ui.RouteScripts
	var bars []ui.Rect
	for _, exe := range exes {
		found, ok := ui.RouteTables(ui.ScriptTables(exe, scripts), isRecall)
		if !ok {
			continue
		}
		// exe 给出了路线数就必须推出同样多的竖条；推不出说明素材与表不符，
		// 不再换下一个 exe，也不降级去猜。
		if bars = ui.RouteBars(over, base, len(found.Starts)); bars == nil {
			return nil
		}
		route = found
		break
	}
	if route == nil {
		for n := 2; n <= 12; n++ {
			found, ok := ui.RoutesByName(scripts, n)
			if !ok {
				continue
			}
			if bars = ui.RouteBars(over, base, n); bars == nil {
				continue
			}
			route = found
			break
		}
		if route == nil {
			return nil
		}
	}

	// 竖条与路线的对应：exe 的矩形表，其次作品兜底顺序，最后才按画面从左到右。
	n := len(bars)
	var order []int
	found := false
	for _, exe := range exes {
		if o, ok := ui.FindRectTable(exe, bars, n); ok {
			order, found = o, true
			break
		}
	}
	if !found {
		var screen []string
		if r.Profile.FallbackUI != nil {
			screen = r.Profile.FallbackUI.RouteScreenOrder
		}
		order = routeOrderFromFallback(route.Starts, screen)
	}
	if !validRouteOrder(order, n) {
		order = identityRouteOrder(n)
	}
	return assignRoutes(bars, order, route.Starts, route.Skips)
}

// routeOrderFromFallback 按作品兜底顺序把每个路线脚本映射到竖条下标。
//
// 任何一个脚本不在兜底表里都返回 nil：只对上一部分会得到错误的对应关系，
// 不如整体放弃（对应参考实现里 collect::<Option<Vec<_>>>）。大小写不敏感。
func routeOrderFromFallback(starts, screen []string) []int {
	order := make([]int, len(starts))
	for k, start := range starts {
		order[k] = -1
		for i, name := range screen {
			if strings.EqualFold(name, start) {
				order[k] = i
				break
			}
		}
		if order[k] < 0 {
			return nil
		}
	}
	return order
}

// validRouteOrder 报告 order 是否恰好能覆盖 n 根竖条。
//
// 与参考实现一致：只检查长度与下标上界，不检查重复。
func validRouteOrder(order []int, n int) bool {
	if len(order) != n {
		return false
	}
	for _, i := range order {
		if i < 0 || i >= n {
			return false
		}
	}
	return true
}

// identityRouteOrder 是画面从左到右的顺序。
func identityRouteOrder(n int) []int {
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	return order
}

// assignRoutes 按 order 把竖条分给各路线。
//
// starts、skips、order 长度不一致或下标越界时返回 nil；正常的 ui 推导
// 保证三者一致，这里只是不让损坏的数据造成越界。
func assignRoutes(bars []ui.Rect, order []int, starts, skips []string) []ui.Route {
	if len(order) < len(starts) || len(skips) < len(starts) {
		return nil
	}
	routes := make([]ui.Route, 0, len(starts))
	for k, script := range starts {
		hit := order[k]
		if hit < 0 || hit >= len(bars) {
			return nil
		}
		routes = append(routes, ui.Route{Hit: bars[hit], Script: script, SkipScript: skips[k]})
	}
	return routes
}
