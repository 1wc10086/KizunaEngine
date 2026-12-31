package game

import rt "kizuna/enginego/brand/systemnnn/runtime"

type ChartSceneNode struct {
	Center       rt.ChartPoint
	Screen       rt.ChartPoint
	Slice        rt.ChartAtlasSlice
	Style        rt.ChartNodeStyle
	Access       rt.ChartAccess
	Routes, Seen int
	Current      bool
}

type ChartSceneRoad struct {
	From, To rt.ChartPoint
	Style    rt.ChartEdgeStyle
}

type ChartSceneTab struct {
	Visible, Enabled, New, Current bool
}

// ChartScene is the display projection of the same graph used for hit testing
// and branch commits. The presenter never reconstructs reachability from art.
type ChartScene struct {
	Setup                                 rt.ChartSetup
	Page                                  rt.ChartPage
	Visit                                 rt.ChartVisit
	Nodes                                 []ChartSceneNode
	Roads                                 []ChartSceneRoad
	Tabs                                  []ChartSceneTab
	ScrollMin, ScrollMax, BackY, PointerY int
	PagePercent, TotalPercent             int
	Pending                               int
}

func (s *Session) ChartScene() (ChartScene, bool) {
	graph, visit := s.chartGraph, s.chartVisit
	if graph == nil || visit == nil || s.chartRun == nil {
		return ChartScene{}, false
	}
	page := graph.Page(visit.Visit.Page)
	progress, ok := s.chartProgress()
	if !ok || page == nil {
		return ChartScene{}, false
	}
	run, read := *s.chartRun, s.chartVariables(nil)
	setup := graph.Setup()
	out := ChartScene{Setup: setup, Page: *page, Visit: visit.Visit, Pending: int(visit.Pending),
		ScrollMin: int(graph.ScrollMin(page.ID)), ScrollMax: int(graph.ScrollLimit(page.ID)),
		BackY: int(graph.BackgroundY(page.ID, visit.Visit.ScrollY)), PointerY: int(visit.PointerY),
		PagePercent: int(graph.Percent(progress, page.ID+1)), TotalPercent: int(graph.Percent(progress, 0))}
	first := s.chartViewModel.dimensionsOf(graph.FirstAtlas(), s.assets)
	for _, id := range page.Slots {
		node := graph.Node(id)
		if node == nil {
			continue
		}
		slice, _ := graph.Atlas(id, first.X, first.Y)
		seen := 0
		if id >= 0 && int(id) < len(progress.Seen) {
			seen = int(progress.Seen[id])
		}
		out.Nodes = append(out.Nodes, ChartSceneNode{Center: node.Center, Screen: graph.ScreenPoint(node.Center, visit.Visit.ScrollY),
			Slice: slice, Style: graph.NodeStyle(visit.Visit, id, visit.Hit.Candidate, progress, run, read),
			Access: graph.Access(progress, run, visit.Visit.Current, id, read), Current: id == visit.Visit.Current,
			Routes: int(node.Routes), Seen: seen})
		for i, dest := range node.Next {
			next := graph.Node(dest)
			if style, ok := graph.EdgeStyle(visit.Visit, rt.ChartRoad{From: id, Edge: i}, visit.Hit.Candidate, progress, run, read); ok && next != nil {
				out.Roads = append(out.Roads, ChartSceneRoad{From: graph.ScreenPoint(node.Center, visit.Visit.ScrollY),
					To: graph.ScreenPoint(next.Center, visit.Visit.ScrollY), Style: style})
			}
		}
	}
	current := graph.Node(visit.Visit.Current)
	for _, tab := range graph.Pages() {
		out.Tabs = append(out.Tabs, ChartSceneTab{Visible: graph.PageOpen(tab.ID, read),
			Enabled: graph.PageAvailable(tab.ID, progress, run, visit.Visit.Current, read),
			New:     newChartPage(setup, tab.ID, read), Current: current != nil && current.Page == tab.ID})
	}
	return out, true
}
