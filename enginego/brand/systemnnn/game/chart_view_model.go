package game

// 本文件移植 chart_view_model.{hpp,cpp} 的数据层。
//
// 参考实现的 ChartView 是给 Android 绘制层用的像素布局（节点矩形、道路
// 线段、背景贴图…）。本移植的宿主菜单只消费 ScriptModal 的数据字段，
// 因此这里只保留命中/样式/可访问性判定，并把结果填进
// Rows/Text/Page/Group/Selection；不生成任何像素几何。

import (
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/script"
)

// ChartInteraction 是图表菜单的实时游标状态（对应参考 ChartInteraction）。
type ChartInteraction struct {
	Visit    nnnruntime.ChartVisit
	Hit      nnnruntime.ChartHit
	PointerY script.Value
	Pending  script.Value
	Staged   script.Value
}

// newChartInteraction 返回"没有悬停"的初始状态。
func newChartInteraction() ChartInteraction {
	return ChartInteraction{
		Hit:      nnnruntime.ChartHit{Candidate: -1, Description: -1},
		PointerY: -1,
		Pending:  -1,
		Staged:   -1,
	}
}

// ChartViewModel 缓存图集尺寸，避免每次开图都解码同一张纹理。
type ChartViewModel struct {
	dimensions map[string]nnnruntime.ChartPoint
}

// Ready 报告首张节点图集是否至少有一个槽位大小。
func (m *ChartViewModel) Ready(graph *nnnruntime.Graph, assets *Assets) bool {
	if graph == nil || assets == nil {
		return false
	}
	setup := graph.Setup()
	size := m.dimensionsOf(graph.FirstAtlas(), assets)
	return size.X >= setup.SlotWidth && size.Y >= setup.SlotHeight
}

// newChartPage 报告某页是否还没被标记为"看过"（new_mark_var 对应位为 0）。
func newChartPage(setup nnnruntime.ChartSetup, page script.Value, read nnnruntime.ChartReadVariable) bool {
	if setup.NewMarkVar == "" || page < 0 || page >= 32 || read == nil {
		return false
	}
	old, ok := read(setup.NewMarkVar)
	return ok && (script.Word(old)&(script.Word(1)<<uint(page))) == 0
}

// Fill 把当前图表状态写进菜单请求的数据字段。
//
// 返回 false 表示访问页/当前节点已经失效（图表关闭，而不是画一张空图）。
func (m *ChartViewModel) Fill(request *ScriptModal, graph *nnnruntime.Graph, state ChartInteraction,
	progress nnnruntime.ChartProgress, run nnnruntime.ChartRunState,
	read nnnruntime.ChartReadVariable, assets *Assets) bool {
	if request == nil || graph == nil {
		return false
	}
	visit := state.Visit
	page := graph.Page(visit.Page)
	current := graph.Node(visit.Current)
	if page == nil || current == nil {
		return false
	}
	request.Page = int(visit.Page)
	request.Pages = len(graph.Pages())
	request.Group = int(state.Hit.Candidate)
	request.Selection = int(visit.Current)
	request.Rows = request.Rows[:0]
	first := nnnruntime.ChartPoint{}
	if assets != nil {
		first = m.dimensionsOf(graph.FirstAtlas(), assets)
	}
	for _, id := range page.Slots {
		node := graph.Node(id)
		if node == nil {
			continue
		}
		style := graph.NodeStyle(visit, id, state.Hit.Candidate, progress, run, read)
		access := graph.Access(progress, run, visit.Current, id, read)
		seen := byte(0)
		if index := int(id); index >= 0 && index < len(progress.Seen) {
			seen = progress.Seen[index]
		}
		flags := 0
		if access != nnnruntime.ChartAccessLocked {
			flags |= ModalRowEnabled
		} else if seen != 0 {
			flags |= ModalRowLocked
		}
		if seen == 0 {
			flags |= ModalRowNew
		}
		if style == nnnruntime.ChartNodeStyleDisabled {
			flags |= ModalRowLocked
		}
		if id == state.Hit.Candidate {
			flags |= ModalRowSelected
		}
		row := ScriptModalRow{ID: int(id), Flags: flags}
		if lines := graph.Description(visit.Page, id, progress); len(lines) != 0 {
			row.Label = lines[0]
		}
		if slice, ok := graph.Atlas(id, first.X, first.Y); ok {
			row.Asset = slice.Asset
		}
		request.Rows = append(request.Rows, row)
	}
	request.Text = request.Text[:0]
	request.Text = append(request.Text, graph.Description(visit.Page, state.Hit.Description, progress)...)
	return true
}

// dimensionsOf 带缓存地取图片画布尺寸；缺失/损坏的图集按 0 处理。
func (m *ChartViewModel) dimensionsOf(asset string, assets *Assets) nnnruntime.ChartPoint {
	if asset == "" {
		return nnnruntime.ChartPoint{}
	}
	if m.dimensions != nil {
		if found, ok := m.dimensions[asset]; ok {
			return found
		}
	}
	var size nnnruntime.ChartPoint
	if texture, err := assets.Image(asset, false); err == nil && texture != nil {
		size = nnnruntime.ChartPoint{X: script.Value(texture.CanvasWidth), Y: script.Value(texture.CanvasHeight)}
	}
	if m.dimensions == nil {
		m.dimensions = make(map[string]nnnruntime.ChartPoint)
	}
	m.dimensions[asset] = size
	return size
}
