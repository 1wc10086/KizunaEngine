// 游戏特定补丁：hacks.c 的移植。
//
// System3.x 的一些作品依赖原版的时序/键等待细节，或者在已知 bug 上做工作区。
// 这里保留上游的“按作品 ID / 标题启用”机制，默认全部关闭。
package engine

// GameID 对应 hacks.h 的 enum gameId。
type GameID int

const (
	gameUnknown GameID = iota
	gameTT2
	gameRance2
	gameRance3
	gameRance3Eng
	gameRance4Eng
	gameRance4V2
	gameAgake
	gamePersiom
)

// gameID 是当前作品类型（scheduler 用它决定让出节奏）。
var gameID = gameUnknown

// gameTitleHacks 是上游按标题字符串匹配的常量。标题是 CP932 原文。
const (
	gtToshin2   = "闘神都市Ⅱ　ｆｏｒ　Ｗｉｎ９５　"
	gtRance4    = "Ｒａｎｃｅ４　－教団の遺産－　Ｆｏｒ　Ｗｉｎ９５　"
	gtRance4V2  = "RanceⅣ　－教団の遺産－　for Windows　"
	gtRance2    = "ＲＡＮＣＥ２"
	gtRance3    = "Ｒａｎｃｅ３"
	gtRance3Eng = "Rance3"
	gtRance4Eng = "Rance4 -Legacy of the Sect- For Win95 "
	gtAgake     = "俺の下であがけ"
	gtPersiom   = "ＰＥＲＳＩＯＭ"
)

// enableHackByGameID 对应 enable_hack_by_gameid。未知 ID 在上游是致命错误；
// 这里记录警告并保持 unknown，避免因为配置写错就让整部游戏起不来。
func (e *Engine) enableHackByGameID(id string) {
	switch id {
	case "toushin2":
		gameID = gameTT2
	case "rance2":
		gameID = gameRance2
	case "rance3":
		gameID = gameRance3
	case "rance3_eng":
		gameID = gameRance3Eng
	case "rance4_eng":
		gameID = gameRance4Eng
	case "rance4_v2":
		gameID = gameRance4V2
	case "agake":
		gameID = gameAgake
	case "persiom":
		gameID = gamePersiom
	default:
		e.logWarning("Unknown game id %q", id)
	}
}

// enableHackByTitle 对应 enable_hack_by_title。title 必须是 UTF-8。
func (e *Engine) enableHackByTitle(title string) {
	if title == gtRance4 {
		// cmd_y.go 的 Y3waitFlags 是包级变量；用 setter 避免这里直接依赖顺序。
		setY3WaitFlags(keywaitNoncancelable)
	}
	if gameID != gameUnknown {
		return
	}
	switch title {
	case gtToshin2:
		gameID = gameTT2
	case gtRance4V2:
		gameID = gameRance4V2
	case gtRance2:
		gameID = gameRance2
	case gtRance3:
		gameID = gameRance3
	case gtRance3Eng:
		gameID = gameRance3Eng
	case gtRance4Eng:
		gameID = gameRance4Eng
	case gtAgake:
		gameID = gameAgake
	case gtPersiom:
		gameID = gamePersiom
	}
}
