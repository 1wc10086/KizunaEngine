package runtime

import "kizuna/enginego/brand/systemnnn/script"

// RuntimeMode mirrors nnn::RuntimeMode, the shared session screen mode from
// the original commonMode.h. Values are the original numeric identities and
// are intentionally sparse: 19, 21, 28 and 37 have no enum member.
type RuntimeMode script.Value

const (
	ModeNothing              RuntimeMode = 1
	ModeLogo                 RuntimeMode = 2
	ModeOpening              RuntimeMode = 3
	ModeTitle                RuntimeMode = 4
	ModeLoad                 RuntimeMode = 5
	ModeSave                 RuntimeMode = 6
	ModeBacklog              RuntimeMode = 7
	ModeListenBgm            RuntimeMode = 8
	ModeSelectMessage        RuntimeMode = 9
	ModePrintMessage         RuntimeMode = 10
	ModeDraw                 RuntimeMode = 11
	ModeConfig               RuntimeMode = 12
	ModeSystemMenu           RuntimeMode = 13
	ModePrintOverlap         RuntimeMode = 14
	ModeOmake                RuntimeMode = 15
	ModeSelectCgCharacter    RuntimeMode = 16
	ModeSelectCg             RuntimeMode = 17
	ModeSelectScene          RuntimeMode = 18
	ModeSelectSceneCharacter RuntimeMode = 20
	ModeCdError              RuntimeMode = 21
	ModeSelectPlace          RuntimeMode = 22
	ModePrintCg              RuntimeMode = 23
	ModeSelectZukan          RuntimeMode = 24
	ModeSelectMovieCharacter RuntimeMode = 25
	ModeSelectMovie          RuntimeMode = 26
	ModePrintMovie           RuntimeMode = 27
	ModeNameInput            RuntimeMode = 29
	ModePrintCalendar        RuntimeMode = 30
	ModeSelectHeroin         RuntimeMode = 31
	ModeCodecError           RuntimeMode = 32
	ModeMyPrintResult        RuntimeMode = 33
	ModeSelectChart          RuntimeMode = 34
	ModeSelectPlace2         RuntimeMode = 35
	ModeSelectHint           RuntimeMode = 36
	ModePrintStatus          RuntimeMode = 38
	ModePrintHint            RuntimeMode = 39
	ModeMinigame             RuntimeMode = 40
	ModeSelectObject         RuntimeMode = 41
	ModePrintAchievement     RuntimeMode = 42
	ModePrintTerm            RuntimeMode = 43
	ModeListenVoice          RuntimeMode = 44
	ModeCardSystem           RuntimeMode = 45
	ModeKanjiInput           RuntimeMode = 46
	ModePrintItem            RuntimeMode = 47
	ModeShop                 RuntimeMode = 48
	ModePrintParty           RuntimeMode = 49
)

// SystemModeNames is the original CCommonSystemModeList name table indexed by
// mode value. Entry 0 is a sentinel; several indices are deliberately empty
// because the source enum skips them.
var SystemModeNames = [50]string{
	"", "nothing", "logo", "opening", "title",
	"load", "save", "backlog", "listenbgm", "selectmessage",
	"printmessage", "draw", "config", "systemmenu", "printoverrap",
	"omake", "selectcgchara", "selectcg", "selectscene", "",
	"selectscenechara", "", "selectplace", "printcg", "selectzukan",
	"selectmoviechara", "selectmovie", "printmovie", "", "nameinput",
	"printcalendar", "selectheroin", "codecerror", "printresult", "selectchart",
	"selectplace2", "selecthint", "", "printstatus", "printhint",
	"minigame", "selectobject", "printachievement", "printterm", "listenvoice",
	"cardsystem", "kanjiinput", "printitem", "shop", "printparty",
}

// SystemModeName returns the table entry for a mode, or "" outside the table
// (the source indexes the array directly and would be undefined there).
func SystemModeName(mode RuntimeMode) string {
	index := int(mode)
	if index < 0 || index >= len(SystemModeNames) {
		return ""
	}
	return SystemModeNames[index]
}
