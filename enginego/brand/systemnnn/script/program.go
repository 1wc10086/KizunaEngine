package script

// SPT record identities and well-known codes. These are the exact upstream
// values; several are "magic ASCII" words in disguise.
const (
	legacyHeaderWords     Word = 20
	adjustmentHeaderWords Word = 32

	identifyData           Word = 0x66660001
	identifyControl        Word = 0x66660002
	identifyCommand        Word = 0x66660003
	identifyFunction       Word = 0x66660004
	identifyCalcu          Word = 0x66660005
	identifySystemCommand  Word = 0x66660006
	identifySystemFunction Word = 0x66660007

	dataHeader Word = 0x55550001
	dataTable  Word = 0x55550002

	controlNop        Word = 0x55560001
	controlIf         Word = 0x55560002
	controlElsif      Word = 0x55560003
	controlElse       Word = 0x55560004
	controlEnd        Word = 0x55560005
	controlNext       Word = 0x55560006
	controlReturn     Word = 0x55560007
	controlCase       Word = 0x55560008
	controlSub        Word = 0x55560009
	controlScript     Word = 0x5556000a
	controlExit       Word = 0x5556000b
	controlEndFilm    Word = 0x5556000c
	controlEndKoma    Word = 0x5556000e
	controlWhile      Word = 0x55560011
	controlEndIf      Word = 0x55560013
	controlScriptJump Word = 0x55560015
	controlSubScript  Word = 0x55560016
	controlGoto       Word = 0x55560020
	controlOpen       Word = 0xa000007b
	controlClose      Word = 0xa000007d

	maxBlockDepth = 64

	commandPrint   Word = 0x22220001
	commandLPrint  Word = 0x22220002
	commandAppend  Word = 0x22220003
	commandDraw    Word = 0x22220004
	commandOverrap Word = 0x22220005
	commandSelect  Word = 0x22220006

	functionMusic            Word = 0x33330007
	functionVoice            Word = 0x33330008
	functionPrepareOverrap   Word = 0x33330011
	functionClearAllEffect   Word = 0x33330012
	functionSetEffect        Word = 0x33330013
	functionClearEffectLayer Word = 0x33330014
	functionLoadDWQ          Word = 0x33330015
	functionSetEffectRect    Word = 0x33330016
	functionNoMessageWindow  Word = 0x33330017
	functionStartMessage     Word = 0x3333001b
	functionStartKoma        Word = 0x3333001c
	functionPreloadDWQ       Word = 0x3333001f
	functionDebug            Word = 0x33330042
	functionFilmName         Word = 0x33330050
	functionStoryName        Word = 0x33330051
	functionFilmTypeTime     Word = 0x33330052
	functionVolumeOnlyVoice  Word = 0x33330069

	tableLabel Word = 0x44440003

	userCommandReturn Word = 0x11110001

	tokenVar          Word = 0x80000000
	tokenNumber       Word = 0x90000000
	tokenNumber32     Word = 0x91000000
	tokenExpression   Word = 0xa0000000
	tokenAssign       Word = 0xa000003d
	tokenEqual        Word = 0xa300003d
	tokenAdd          Word = 0xa000002b
	tokenSubtract     Word = 0xa000002d
	tokenMultiply     Word = 0xa000002a
	tokenLess         Word = 0xa400003c
	tokenGreater      Word = 0xa400003e
	tokenLessEqual    Word = 0xa500003c
	tokenGreaterEqual Word = 0xa500003e
	tokenNotEqual     Word = 0xa5000021
)

// Record is one validated SPT record. CommandCallSlot is the adjustment-table
// id of a USER COMMAND record, or NoWord.
type Record struct {
	PC              WordIndex
	Length          Word
	Identify        Word
	Code            Word
	CommandCallSlot Word
}

// TextTable is the message or string table. Offsets index Bytes; Values is
// precomputed at load so runtime lookups do not allocate.
type TextTable struct {
	Bytes   []byte
	Offsets []int
	Values  []string
}

// Get returns the NUL-terminated text at a table index.
func (t *TextTable) Get(index Word) (string, bool) {
	if uint64(index) >= uint64(len(t.Offsets)) {
		return "", false
	}
	return t.Values[index], true
}

// program is the immutable validated script image shared by VMs on a
// snapshot restore. All fields are filled before the VM publishes it.
type program struct {
	words       []Word
	fingerprint uint64
	records     []Record
	// record_index is the record ordinal at each record start, NoWord elsewhere.
	recordIndex []WordIndex
	messages    TextTable
	strings     TextTable
	constants   []Value
	labels      []WordIndex
	// filmKomaOffsets splits komaTargets per film; komaTargets are record PCs.
	filmKomaOffsets []WordIndex
	komaTargets     []WordIndex
	// adjustments: SUB, SELECT, COMMAND, SCRIPT id tables.
	adjustments [4][]Word
	// loopBack makes a WHILE body fallthrough repeat unless a back GOTO exists.
	loopBack []WordIndex

	hasFunctionRegistry  bool
	functionRegistrySize int
	stopF5ID             Word
	scriptControlProfile ScriptControlProfile
}

func hasStringArgument(code Word) bool {
	return code == functionStoryName || code == functionFilmName ||
		code == functionLoadDWQ || code == functionPreloadDWQ
}
