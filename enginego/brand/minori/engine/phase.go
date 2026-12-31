package engine

import (
	"kizuna/enginego/brand/minori/gallery"
	"kizuna/enginego/brand/minori/ui"
)

// PhaseKind 是 Minori 运行时当前所在的大界面。
//
// 与参考实现的递归 Phase 枚举不同，Go 版把各个菜单对象放在 Phase 的指针字段里，
// 设置页要返回上一层时用 Prev 指针。这样值类型之间没有递归大小问题，也方便
// session 只读当前界面。
type PhaseKind uint8

const (
	PhaseTitle PhaseKind = iota
	PhaseGame
	PhaseSaveLoad
	PhaseMemories
	PhaseCgGallery
	PhaseMusicMenu
	PhaseFlashbackMenu
	PhaseConfig
)

// String 返回日志用的稳定名字。
func (p PhaseKind) String() string {
	switch p {
	case PhaseTitle:
		return "Title"
	case PhaseGame:
		return "Game"
	case PhaseSaveLoad:
		return "SaveLoad"
	case PhaseMemories:
		return "Memories"
	case PhaseCgGallery:
		return "CgGallery"
	case PhaseMusicMenu:
		return "MusicMenu"
	case PhaseFlashbackMenu:
		return "FlashbackMenu"
	case PhaseConfig:
		return "Config"
	default:
		return "Unknown"
	}
}

// Phase 是运行时界面状态。
type Phase struct {
	Kind PhaseKind
	// Title 的键盘选中项与悬停项；-1 表示没有。
	TitleSelection int
	TitleHover     int
	// 各界面对象按 Kind 取用。
	SaveLoad  *ui.SaveLoadMenu
	Config    *ui.ConfigState
	CG        *gallery.CgGallery
	Music     *gallery.MusicMenu
	Flashback *gallery.FlashbackMenu
	// Prev 是设置页关闭后返回的界面（参考实现的 Phase::Config(_, prev)）。
	Prev *Phase
}

// TitlePhase 返回初始标题状态。
func TitlePhase() Phase {
	return Phase{Kind: PhaseTitle, TitleSelection: 0, TitleHover: -1}
}

// QuickStatus 是屏上快捷操作需要的只读状态。
type QuickStatus struct {
	Available    bool
	Backlog      bool
	Auto         bool
	Skip         bool
	PanelHidden  bool
	CanSave      bool
	CanBacklog   bool
	Choosing     bool
	Chinese      bool
	QuickSlotSet bool
}
