package game

// 本文件移植 PC 原生存档的只读/纯工具部分：
//   - pc_save_date_variables / resolve_game_date / inspect_pc_save_game_date
//   - game_weekday
//   - pc_save_layout / pc_save_configuration
//   - pc_positions / pc_rectangle / internal_pc_mode
//
// 真正把存档应用到会话（load_pc_save）与从会话生成存档（make_pc_save）
// 分别在 pc_save_restore.go / pc_save_export.go。

import (
	"path/filepath"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/render"
	nnnruntime "kizuna/enginego/brand/systemnnn/runtime"
	"kizuna/enginego/brand/systemnnn/save"
	"kizuna/enginego/brand/systemnnn/script"
)

// PCSaveLayoutInfo 对应参考 GameSession::PcSaveLayout。
//
// Source 沿用参考的 Android 调试元数据取值：0 游戏文件、2 EXE 分析结果。
type PCSaveLayoutInfo struct {
	RenderLayers       uint32
	LayerLimit         uint32
	LayerRecords       uint32
	MessageWidth       int
	LoadedMessageWidth int
	Source             int
}

// PCSaveLayout 返回当前会话的 PC 存档布局。
func (s *Session) PCSaveLayout() PCSaveLayoutInfo {
	layout := PCSaveLayoutInfo{
		RenderLayers:       s.renderLayerCount,
		LayerLimit:         s.layerLimit,
		LoadedMessageWidth: s.loadedSaveMessageWidth,
	}
	if s.saveLayout != nil {
		layout.LayerRecords = uint32(s.saveLayout.Layers())
		layout.MessageWidth = s.saveLayout.MessageWidth()
		if s.saveLayout.Executable.LayerRecords != nil {
			layout.Source = 2
		}
		return layout
	}
	layout.LayerRecords = save.PCLayerCount
	layout.MessageWidth = save.PCExpandedMessageWidth
	return layout
}

// PCSaveConfiguration 读取（或重新生成）存档布局配置。
// regenerate 为真时总是先分析 EXE；分析失败时返回 nil, nil，与参考一致。
func PCSaveConfiguration(root string, regenerate bool) (*save.PCSaveLayoutConfiguration, error) {
	return save.PCSaveConfiguration(root, regenerate, save.DefaultFileSaveLayout)
}

// PCSaveDateVariables 找出年份/日期变量下标；未绑定为 -1。
//
// 与参考一样先找 spt/var2.fxf（再到 init），扩展变量表存在且 varType 非零
// （或没有经典 var.fxf）时使用它，否则退回 var.fxf。
func PCSaveDateVariables(root string) [2]int {
	init, _ := nnnruntime.Read(root, "init", "game.xtx", nil)
	findVar := func(name string) string {
		path, _ := nnnruntime.Find(root, "spt", name, nil)
		if path == "" {
			path, _ = nnnruntime.Find(root, "init", name, nil)
		}
		return path
	}
	varfile := findVar("var2.fxf")
	classicVarfile := findVar("var.fxf")
	extended := varfile != "" && (configInt(init, "varType", 1) != 0 || classicVarfile == "")
	if !extended {
		varfile = classicVarfile
	}
	names := fieldsOf(fileText(varfile))
	useYear := configInt(init, "notUseYearVar", 0) == 0
	yearVar, dateVar := -1, -1
	for i := 0; i < len(names) && i < VariableCount; i++ {
		if names[i] == "" {
			continue
		}
		folded := resource.FoldCP932(names[i])
		if useYear && yearVar < 0 && folded == "year" {
			yearVar = i
		} else if dateVar < 0 && folded == "date" {
			dateVar = i
		}
	}
	return [2]int{yearVar, dateVar}
}

// GameWeekday 返回 0=周日的星期；与 weekday_ymd 相同。
func GameWeekday(year, month, day int) int {
	return weekdayYMD(int64(year), int64(month), int64(day))
}

// ResolveGameDate 从变量表推导游戏内日期，语义同参考 resolve_game_date：
// 年份变量缺失时按 2000，日期变量缺失时按 0；下标越界返回无效结果。
func ResolveGameDate(vars []script.Value, yearVar, dateVar int) save.PCGameDate {
	return save.ResolveGameDate(vars, yearVar, dateVar)
}

// InspectPCSaveGameDate 从存档变量段推导游戏内日期。
//
// 参考对损坏文件抛异常；这里返回零值 PCGameDate（Valid=false）表示无法解析，
// 调用方可用 save.InspectPCSave 取得具体错误。
func InspectPCSaveGameDate(data []byte, yearVar, dateVar int) save.PCGameDate {
	preview, err := save.InspectPCSave(data, 0)
	if err != nil {
		return save.PCGameDate{}
	}
	return ResolveGameDate(preview.Vars, yearVar, dateVar)
}

// pcRectangle 把 PC 的 RECT 转成渲染矩形。
// SystemNNN 把宽高存在 right/bottom 里，且对负数有严格范围检查。
func pcRectangle(rect save.PCRect) (render.Rect, error) {
	const limit = 1000000
	if rect.Left < -limit || rect.Left > limit || rect.Top < -limit || rect.Top > limit ||
		rect.Right < 0 || rect.Right > limit || rect.Bottom < 0 || rect.Bottom > limit {
		return render.Rect{}, errPCInvalid("invalid PC layer rectangle")
	}
	return render.Rect{X: rect.Left, Y: rect.Top, Width: rect.Right, Height: rect.Bottom}, nil
}

// pcPositions 把 GAMESTATUS 的 VM 槽位展开成可移植位置。
// 槽位 0 永远是控制脚本；后续槽位通过 project.xtx 的项目表解析路径。
func (s *Session) pcPositions(status *save.PCStatus) ([script.ScriptModeCount]script.PcScriptSlot, error) {
	var positions [script.ScriptModeCount]script.PcScriptSlot
	positions[0].Path = "spt/sys.spt"
	for i := 0; i <= status.RunMode; i++ {
		position := &positions[i]
		slot := &status.VM[i]
		if i != 0 {
			index := slot.ScriptNumber
			if index < 0 || index >= len(s.projectScripts) {
				return positions, errPCInvalid("PC save script is outside the project table")
			}
			position.Path = "spt/" + s.projectScripts[index] + ".spt"
		}
		position.PC = script.WordIndex(slot.PC)
		position.Stack = make([]script.Word, 0, slot.StackPointer)
		for j := 0; j < slot.StackPointer; j++ {
			position.Stack = append(position.Stack, script.Word(slot.CallStack[j]))
		}
		position.ScriptCall = script.Word(slot.CallStack[253])
		position.CommandCall = script.Word(slot.CallStack[254])
	}
	return positions, nil
}

// pcExtensionOrder 是 load/save 扩展块的公共排序入口。
func (s *Session) pcExtensionOrder(automaticOkikae bool) ([]PcExtension, error) {
	order := s.pcExtensions.Order(automaticOkikae)
	if len(order) > save.PCMaxExtensions {
		return nil, errPCInvalid("too many PC extensions")
	}
	return order, nil
}

// pcRegistersOkikae 取布局里"是否注册 OKIKAE"的配置值。
func (s *Session) pcRegistersOkikae() bool {
	if s.saveLayout != nil {
		return s.saveLayout.RegistersOkikae()
	}
	return save.DefaultFileSaveLayout().RegistersOkikae
}

// pcThumbnailWithoutMessage 报告当前等待状态是否使用"无消息窗口"缩略图。
func (s *Session) pcThumbnailWithoutMessage() bool {
	return (s.frame.Wait == WaitDialogue && s.pcDialogueThumbnailWithoutMessage) ||
		(s.frame.Wait == WaitChoice && s.pcChoiceThumbnailWithoutMessage)
}

// errPCInvalid 生成与 save 包一致的错误前缀。
func errPCInvalid(reason string) error {
	return &pcSaveError{reason: reason}
}

type pcSaveError struct{ reason string }

func (e *pcSaveError) Error() string { return "PC save: " + e.reason }

// pcCleanRoot 用于比较两个会话是否属于同一游戏目录。
func pcCleanRoot(root string) string {
	if root == "" {
		return ""
	}
	return filepath.Clean(root)
}
