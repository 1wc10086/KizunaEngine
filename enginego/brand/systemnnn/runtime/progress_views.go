package runtime

import (
	"math"
	"strconv"

	"kizuna/enginego/brand/systemnnn/script"
)

// AchievementEntry is one row of the achievement view.
type AchievementEntry struct {
	ID        script.Value
	Percent   script.Value
	Completed bool
}

type achievementDefinition struct {
	Type   script.Value
	Params [16]script.Value
	Count  int
}

// AchievementCatalog reads init/printachievement.xtx and evaluates badge
// completion against the shared Context's latched script progress.
type AchievementCatalog struct {
	definitions []achievementDefinition
}

// NewAchievementCatalog loads achievement definitions; a missing file yields
// an unconfigured catalog.
func NewAchievementCatalog(root string, encode FilenameEncoder) (*AchievementCatalog, error) {
	config, err := Read(root, "init", "printachievement.xtx", encode)
	if err != nil {
		return nil, err
	}
	setup := NewNameListSetup(config)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	count := clampValue(setup.Integer("achievementNumber", 0), 0, ScriptAchievementCount)
	catalog := &AchievementCatalog{definitions: make([]achievementDefinition, int(count))}
	for i := range catalog.definitions {
		item := &catalog.definitions[i]
		slot := strconv.Itoa(i + 1)
		kind, _ := setup.Field("achievementType" + slot)
		kind = AsciiLower(kind)
		switch {
		case kind == "ending":
			item.Type = 1
		case kind == "endingrange":
			item.Type = 2
		case kind != "" && kind[0] >= '0' && kind[0] <= '9':
			item.Type = NameNumber(kind)
		}
		parameters := clampValue(setup.Integer("achievementParamNumber"+slot, 0), 0, script.Value(len(item.Params)))
		item.Count = int(parameters)
		for j := 0; j < item.Count; j++ {
			item.Params[j] = setup.Integer("achievement"+slot+"Param"+strconv.Itoa(j+1), 0)
		}
	}
	return catalog, nil
}

// Configured reports whether any achievement is defined.
func (c *AchievementCatalog) Configured() bool { return len(c.definitions) != 0 }

// Size returns the definition count.
func (c *AchievementCatalog) Size() int { return len(c.definitions) }

// Entries evaluates every badge. Call at initialization and on entering the
// view; the Context latches completed badges like CCommonPrintAchievement.
func (c *AchievementCatalog) Entries(runtime *Context) []AchievementEntry {
	progress := runtime.ScriptProgress()
	rows := make([]AchievementEntry, 0, len(c.definitions))
	for id := range c.definitions {
		value := runtime.LatchAchievementCompletion(id, achievementPercent(c.definitions[id], &progress))
		rows = append(rows, AchievementEntry{ID: script.Value(id), Percent: value, Completed: value >= 100})
	}
	return rows
}

func achievementPercent(item achievementDefinition, progress *ScriptProgress) script.Value {
	value := func(id script.Value) script.Value {
		if id < 0 || int(id) >= ScriptAchievementCount {
			return 0
		}
		return progress[ScriptResultCount+int(id)]
	}
	var sum, divisor int64
	if item.Type == 1 && item.Count > 0 {
		divisor = int64(item.Count)
		for i := 0; i < item.Count; i++ {
			sum += int64(value(item.Params[i]))
		}
	} else if item.Type == 2 && item.Count >= 2 {
		first, last := item.Params[0], item.Params[1]
		divisor = int64(last) - int64(first) + 1
		// GetAchievement returns zero outside the SYS array. Keep those zeroes
		// in the divisor without looping over unbounded input.
		end := last
		if end > ScriptAchievementCount-1 {
			end = ScriptAchievementCount - 1
		}
		start := first
		if start < 0 {
			start = 0
		}
		for i := start; i <= end; i++ {
			sum += int64(value(i))
		}
	}
	if divisor <= 0 {
		return 0
	}
	mean := sum / divisor
	if mean == 0 && sum > 0 {
		return 1
	}
	return script.Value(mean)
}

// ResultEntry is one visible result row.
type ResultEntry struct {
	ID            script.Value
	State         script.Value
	Visible       bool
	Hoverable     bool
	Label, Voice  string
	Lines         []string
	ScrollingText string
}

// ResultVisit is the per-view result cursor and scroll state.
type ResultVisit struct {
	States         []script.Value
	Page           script.Value
	PendingAck     script.Value
	Hovered        script.Value
	VoiceRemaining script.Value
	ScrollTicks    script.Value
	ScrollLimit    script.Value
}

// ResultCatalog reads init/printresult.xtx and nya/resultDesc.xtx.
type ResultCatalog struct {
	nextMode        RuntimeMode
	resultCount     script.Value
	columns, rows   script.Value
	dialog, voice   bool
	voiceWait       script.Value
	scrollWait      script.Value
	scrollSpeed     script.Value
	messageFont     script.Value
	descriptionType script.Value
	messageBlocks   script.Value
	plateTag        string
	dialogTag       string
	description     []string
}

// NewResultCatalog loads the result view configuration. It is unconfigured
// when the files or flag are absent.
func NewResultCatalog(root string, encode FilenameEncoder) (*ResultCatalog, error) {
	catalog := &ResultCatalog{
		nextMode:        ModeOmake,
		columns:         5,
		rows:            2,
		dialog:          true,
		voiceWait:       25,
		scrollWait:      150,
		scrollSpeed:     3,
		messageFont:     22,
		descriptionType: 1,
		messageBlocks:   4,
	}
	setupPath, err := Find(root, "init", "printresult.xtx", encode)
	if err != nil {
		return nil, err
	}
	if setupPath == "" {
		return catalog, nil
	}
	gameText, err := Read(root, "init", "game.xtx", encode)
	if err != nil {
		return nil, err
	}
	gameSetup := NewNameListSetup(gameText)
	if err := gameSetup.Err(); err != nil {
		return nil, err
	}
	if gameSetup.Integer("resultFlag", 0) == 0 {
		return catalog, nil
	}
	config, err := ReadText(setupPath)
	if err != nil {
		return nil, err
	}
	setup := NewNameListSetup(config)
	if err := setup.Err(); err != nil {
		return nil, err
	}
	count := setup.Integer("resultsMax", 20)
	columns := setup.Integer("resultsNumberX", 5)
	rows := setup.Integer("resultsNumberY", 2)
	if count <= 0 || columns <= 0 || rows <= 0 {
		return catalog, nil
	}
	if count > ScriptResultCount-1 {
		count = ScriptResultCount - 1
	}
	if columns > ScriptResultCount {
		columns = ScriptResultCount
	}
	if rows > ScriptResultCount {
		rows = ScriptResultCount
	}
	catalog.resultCount = count
	catalog.columns = columns
	catalog.rows = rows
	nextMode, _ := setup.Field("nextMode")
	catalog.nextMode = resultModeNumber(nextMode)
	catalog.dialog = setup.Integer("dialogFlag", 1) != 0
	catalog.voice = setup.Integer("voiceFlag", 0) != 0
	catalog.voiceWait = maxValue(0, setup.Integer("voiceStartWait", 25))
	catalog.scrollWait = maxValue(0, setup.Integer("scrollStartWait", 150))
	catalog.scrollSpeed = maxValue(1, setup.Integer("scrollSpeed", 3))
	catalog.messageFont = maxValue(1, setup.Integer("messageFontSize", 22))
	catalog.descriptionType = setup.Integer("descPrintType", 1)
	catalog.messageBlocks = clampValue(setup.Integer("messageBlockMax", 4), 0, 6)
	catalog.plateTag, _ = setup.Field("filenameResultsTag")
	if catalog.plateTag == "" {
		catalog.plateTag = "ta_sys_common_resultPlate"
	}
	catalog.dialogTag, _ = setup.Field("filenameDialogTag")
	if catalog.dialogTag == "" {
		catalog.dialogTag = "ta_sys_common_result_getdialog"
	}

	name, _ := setup.Field("resultDescName")
	if name == "" {
		name = "nya\\resultDesc.xtx"
	}
	path := FindNameList(root, name, encode)
	data, err := ReadText(path)
	if err != nil {
		return nil, err
	}
	cursor := 0
	limit := (int(catalog.resultCount) + 1) * resultFieldsPerRow
	for len(catalog.description) < limit {
		field, ok, err := BoundedNameToken(data, &cursor)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		catalog.description = append(catalog.description, field)
	}
	return catalog, nil
}

const resultFieldsPerRow = 8

// Configured reports whether the result view is enabled.
func (c *ResultCatalog) Configured() bool { return c.resultCount > 0 }

// ResultCount returns the number of result rows.
func (c *ResultCatalog) ResultCount() script.Value { return c.resultCount }

// Columns returns the grid column count.
func (c *ResultCatalog) Columns() script.Value { return c.columns }

// Rows returns the grid row count.
func (c *ResultCatalog) Rows() script.Value { return c.rows }

// PerPage returns columns*rows.
func (c *ResultCatalog) PerPage() script.Value { return c.columns * c.rows }

// PageCount returns the number of result pages.
func (c *ResultCatalog) PageCount() script.Value {
	return (c.resultCount + c.PerPage() - 1) / c.PerPage()
}

// NextMode returns the mode after leaving the result view.
func (c *ResultCatalog) NextMode() RuntimeMode { return c.nextMode }

// DialogEnabled reports the acknowledgment dialog.
func (c *ResultCatalog) DialogEnabled() bool { return c.dialog }

// VoiceEnabled reports result voice playback.
func (c *ResultCatalog) VoiceEnabled() bool { return c.voice }

// VoiceWait returns the hover-to-voice delay.
func (c *ResultCatalog) VoiceWait() script.Value { return c.voiceWait }

// DescriptionType returns descPrintType.
func (c *ResultCatalog) DescriptionType() script.Value { return c.descriptionType }

// ScrollStartWait returns the scroll start delay.
func (c *ResultCatalog) ScrollStartWait() script.Value { return c.scrollWait }

// ScrollSpeed returns the scroll speed.
func (c *ResultCatalog) ScrollSpeed() script.Value { return c.scrollSpeed }

// PlateName returns the page plate resource.
func (c *ResultCatalog) PlateName(page script.Value) string {
	if page < 0 || page >= c.PageCount() || c.plateTag == "" {
		return ""
	}
	return c.plateTag + strconv.FormatInt(int64(page)+1, 10)
}

// DialogName returns the acknowledgment dialog asset for a result id.
func (c *ResultCatalog) DialogName(id script.Value) string {
	if !c.dialog || id < 0 || id >= c.resultCount || c.dialogTag == "" {
		return ""
	}
	prefix := ""
	if id < 9 {
		prefix = "0"
	}
	return c.dialogTag + prefix + strconv.FormatInt(int64(id)+1, 10)
}

// Begin starts a visit from the Context's script progress.
func (c *ResultCatalog) Begin(runtime *Context) ResultVisit {
	progress := runtime.ScriptProgress()
	visit := ResultVisit{}
	visit.States = make([]script.Value, c.resultCount)
	copy(visit.States, progress[1:1+int(c.resultCount)])
	c.findPending(&visit)
	return visit
}

// Entry resolves one result row, or false when hidden.
func (c *ResultCatalog) Entry(id script.Value, visit ResultVisit) (ResultEntry, bool) {
	if !c.knownSlot(visit, id) || visit.States[id] <= 0 {
		return ResultEntry{}, false
	}
	result := ResultEntry{ID: id, State: visit.States[id]}
	result.Visible = result.State >= 1
	if c.dialog {
		result.Visible = result.State >= 2
	}
	result.Hoverable = visit.PendingAck == -1
	result.Label = c.field(id+1, 0)
	result.Voice = c.voiceName(id)
	for i := script.Value(0); i < c.messageBlocks; i++ {
		// In the source the fixed-row variant reads the preceding row.
		result.Lines = append(result.Lines, c.message(id, int(i)))
		result.ScrollingText += c.message(id+1, int(i))
	}
	return result, true
}

// Entries returns every visible result row.
func (c *ResultCatalog) Entries(visit ResultVisit) []ResultEntry {
	var rows []ResultEntry
	for i := script.Value(0); i < c.resultCount; i++ {
		if item, ok := c.Entry(i, visit); ok {
			rows = append(rows, item)
		}
	}
	return rows
}

// Acknowledge consumes the pending dialog result. It returns false when the
// id is not the pending one or the Context rejects the transition.
func (c *ResultCatalog) Acknowledge(visit *ResultVisit, id script.Value, runtime *Context) bool {
	if !c.dialog || id != visit.PendingAck || !c.knownSlot(*visit, id) {
		return false
	}
	state := &visit.States[id]
	if *state != 1 || !runtime.AcknowledgeResult(id+1) {
		return false
	}
	*state = 2
	c.findPending(visit)
	return true
}

// SetPage changes the visible page when no acknowledgment is pending.
func (c *ResultCatalog) SetPage(visit *ResultVisit, page script.Value) bool {
	if visit.PendingAck != -1 || page < 0 || page >= c.PageCount() || page == visit.Page {
		return false
	}
	visit.Page = page
	c.Hover(visit, -1)
	return true
}

// Hover selects a row and resets its voice/scroll clocks.
func (c *ResultCatalog) Hover(visit *ResultVisit, id script.Value) bool {
	if visit.PendingAck != -1 || !c.knownSlot(*visit, id) || id/c.PerPage() != visit.Page ||
		visit.States[id] <= 0 {
		id = -1
	}
	if id == visit.Hovered {
		return false
	}
	visit.Hovered = id
	visit.VoiceRemaining = c.voiceWait
	visit.ScrollTicks = 0
	if id >= 0 {
		visit.ScrollLimit = c.scrollLimit(id)
	} else {
		visit.ScrollLimit = 0
	}
	return true
}

// TickHover advances the hover clocks and returns a voice name when the voice
// delay expires. Call only on frames where the same slot is still hovered.
func (c *ResultCatalog) TickHover(visit *ResultVisit) string {
	if visit.PendingAck != -1 || !c.knownSlot(*visit, visit.Hovered) {
		return ""
	}
	if visit.ScrollTicks < visit.ScrollLimit {
		visit.ScrollTicks++
	}
	if visit.VoiceRemaining > 0 {
		visit.VoiceRemaining--
		if visit.VoiceRemaining == 0 && c.voice {
			return c.voiceName(visit.Hovered)
		}
	}
	return ""
}

func resultModeNumber(raw string) RuntimeMode {
	// CCommonSystemModeList's names and numeric fallback.
	if raw == "" {
		return ModeOmake
	}
	folded := AsciiLower(raw)
	for index := 1; index < len(SystemModeNames); index++ {
		if SystemModeNames[index] == folded {
			return RuntimeMode(index)
		}
	}
	number := NameNumber(raw)
	if number > 0 && number < 100 {
		return RuntimeMode(number)
	}
	return ModeOmake
}

func (c *ResultCatalog) knownSlot(visit ResultVisit, id script.Value) bool {
	return id >= 0 && id < c.resultCount && int(id) < len(visit.States)
}

func (c *ResultCatalog) findPending(visit *ResultVisit) {
	visit.PendingAck = -1
	if !c.dialog {
		return
	}
	for i := script.Value(0); i < c.resultCount; i++ {
		if c.knownSlot(*visit, i) && visit.States[i] == 1 {
			visit.PendingAck = i
			visit.Page = i / c.PerPage()
			return
		}
	}
}

func (c *ResultCatalog) field(row, column script.Value) string {
	index := int(row)*resultFieldsPerRow + int(column)
	if index < 0 || index >= len(c.description) {
		return ""
	}
	return c.description[index]
}

func (c *ResultCatalog) message(row script.Value, block int) string {
	text := c.field(row, script.Value(2+block))
	if text != "" && text[0] == '@' {
		return ""
	}
	return text
}

func (c *ResultCatalog) voiceName(id script.Value) string {
	voice := c.field(id+1, 1)
	if voice != "" && voice[0] == '!' {
		return ""
	}
	return voice
}

func (c *ResultCatalog) scrollLimit(id script.Value) script.Value {
	length := 0
	for i := 0; i < int(c.messageBlocks); i++ {
		length += len(c.message(id+1, i))
	}
	over := int64(length/2) - 30
	if over < 0 {
		over = 0
	}
	frames := int64(c.scrollWait) + over*int64(c.messageFont)/int64(c.scrollSpeed)
	if frames > math.MaxInt32 {
		frames = math.MaxInt32
	}
	return script.Value(frames)
}
