package runtime

import (
	"sort"
	"sync"

	"kizuna/enginego/brand/systemnnn/script"
)

// Context limits from the source.
const (
	MaxReadMessages   = 262144
	MaxGalleryUnlocks = 180224
)

// GalleryKind is the high nibble of a gallery unlock key.
type GalleryKind script.Word

const (
	GalleryCg     GalleryKind = 1
	GalleryFilm   GalleryKind = 2
	GalleryMusic  GalleryKind = 3
	GalleryMovie  GalleryKind = 4
	GalleryChoice GalleryKind = 5
)

// PreviewStoryState is the last committed story state. A preview seeds its own
// private VM from this and can never mutate the source.
type PreviewStoryState struct {
	Vars         [32768]script.Value
	Replacements []string
	Surname      string
	GivenName    string
}

// SystemVariableWrite is one compare-and-exchange entry.
type SystemVariableWrite struct {
	Index    int
	Expected script.Value
	Value    script.Value
}

// ParameterWrite is one id/value update.
type ParameterWrite struct {
	ID    script.Word
	Value script.Value
}

// PreviewState is the immutable input set a prepared menu frame needs.
type PreviewState struct {
	Parameters       RuntimeParameters
	GalleryRevision  uint64
	Variables        SystemVariables
	Progress         ScriptProgress
	Mode             script.Value
	ReturnMode       script.Value
	Skip             bool
	SystemVoice      script.Value
	Window           script.Value
	MessageCursor    script.Value
	MouseCursor      script.Value
	VoiceOff         [32]script.Word
	Text             TextState
	OptionalProgress *OptionalProgress
	Story            *PreviewStoryState
	ChartProgress    *ChartProgress
	ChartSelection   *ChartSelectionSeed
}

// Equal compares preview inputs. Optional progress compares by content when
// the pointers differ, like the source operator==.
func (p *PreviewState) Equal(other *PreviewState) bool {
	if p.GalleryRevision != other.GalleryRevision || p.Variables != other.Variables ||
		p.Progress != other.Progress || p.Mode != other.Mode || p.ReturnMode != other.ReturnMode ||
		p.Skip != other.Skip || p.SystemVoice != other.SystemVoice || p.Window != other.Window ||
		p.MessageCursor != other.MessageCursor || p.MouseCursor != other.MouseCursor ||
		p.VoiceOff != other.VoiceOff || !p.Text.Equal(&other.Text) ||
		p.Story != other.Story || p.ChartProgress != other.ChartProgress ||
		p.ChartSelection != other.ChartSelection || !p.Parameters.Equal(&other.Parameters) {
		return false
	}
	if p.OptionalProgress == other.OptionalProgress {
		return true
	}
	return p.OptionalProgress != nil && other.OptionalProgress != nil &&
		p.OptionalProgress.Equal(other.OptionalProgress)
}

// Context is the single shared runtime state store: parameters, system
// variables, script progress, read messages, gallery unlocks, optional
// progress, preview inputs and the current/return mode. All access is guarded
// by a mutex; Fork returns an isolated deep copy with the documented
// immutable-shared sub-objects.
type Context struct {
	root                  string
	mutex                 sync.Mutex
	initial               InitialRuntimeParameters
	revision              uint64
	mode                  script.Value
	returnMode            script.Value
	read                  map[script.Word]struct{}
	gallery               map[script.Word]struct{}
	galleryRevision       uint64
	achievementCompletion [ScriptAchievementCount]script.Value
	skipActive            bool
	previewStory          *PreviewStoryState
	chartProgress         *ChartProgress
	chartSelection        *ChartSelectionSeed
	// optionalShared tracks that the optional-progress pointer may be
	// observed elsewhere; the next write clones it (shared_ptr copy-on-write).
	optionalShared bool
}

// NewContext loads installation defaults for root.
func NewContext(root string, options DefaultsOptions) *Context {
	return &Context{
		root:       root,
		initial:    LoadInitialParameters(root, nil, options),
		revision:   1,
		mode:       script.Value(ModeNothing),
		returnMode: script.Value(ModeNothing),
		read:       make(map[script.Word]struct{}),
		gallery:    make(map[script.Word]struct{}),
	}
}

// Root returns the game installation root.
func (c *Context) Root() string { return c.root }

// Fork deep-copies the state. The source notes that loading/replaying a
// candidate must not change the live session on failure; the VM, renderer and
// audio are deliberately not copied. Immutable story/chart objects are shared
// like the source shared_ptr fields; optional progress is cloned so a later
// write can never leak between contexts.
func (c *Context) Fork() *Context {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	initial := c.initial
	initial.OptionalProgress = c.initial.OptionalProgress.Clone()
	return &Context{
		root:                  c.root,
		initial:               initial,
		revision:              c.revision,
		mode:                  c.mode,
		returnMode:            c.returnMode,
		read:                  cloneWordSet(c.read),
		gallery:               cloneWordSet(c.gallery),
		galleryRevision:       c.galleryRevision,
		achievementCompletion: c.achievementCompletion,
		skipActive:            c.skipActive,
		previewStory:          c.previewStory,
		chartProgress:         c.chartProgress,
		chartSelection:        c.chartSelection,
	}
}

func cloneWordSet(source map[script.Word]struct{}) map[script.Word]struct{} {
	result := make(map[script.Word]struct{}, len(source))
	for key := range source {
		result[key] = struct{}{}
	}
	return result
}

// PreviewState returns a consistent snapshot for a prepared menu frame.
// Handing the optional progress out marks it shared so the next mutation
// copies instead of changing this snapshot.
func (c *Context) PreviewState() PreviewState {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.optionalShared = true
	return PreviewState{
		Parameters:       c.initial.Parameters,
		GalleryRevision:  c.galleryRevision,
		Variables:        c.initial.SystemVariables,
		Progress:         c.initial.ScriptProgress,
		Mode:             c.mode,
		ReturnMode:       c.returnMode,
		Skip:             c.skipActive,
		SystemVoice:      c.initial.SystemVoiceSelection,
		Window:           c.initial.MessageWindow,
		MessageCursor:    c.initial.MessageCursor,
		MouseCursor:      c.initial.MouseCursor,
		VoiceOff:         c.initial.VoiceOff,
		Text:             c.initial.RuntimeText,
		OptionalProgress: c.initial.OptionalProgress,
		Story:            c.previewStory,
		ChartProgress:    c.chartProgress,
		ChartSelection:   c.chartSelection,
	}
}

// PreviewStory returns the shared preview story input.
func (c *Context) PreviewStory() *PreviewStoryState {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.previewStory
}

// SetPreviewStory installs a preview story input.
func (c *Context) SetPreviewStory(state *PreviewStoryState) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.previewStory = state
}

// ChartProgress returns the shared chart progress, if any.
func (c *Context) ChartProgress() *ChartProgress {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.chartProgress
}

// SetChartProgress validates the storage extent and installs a copy. It
// returns false for an invalid extent.
func (c *Context) SetChartProgress(progress ChartProgress, layout ChartStorageLayout) bool {
	nodes := len(progress.Traversed)
	if !ValidProgressExtent(nodes, len(progress.Seen), layout) {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.chartProgress != nil && stringSlicesEqual(c.chartProgress.Seen, progress.Seen) &&
		stringSlicesEqual(c.chartProgress.Traversed, progress.Traversed) {
		return true
	}
	copy := progress
	c.chartProgress = &copy
	return true
}

// ChartSelection returns the shared chart selection seed, if any.
func (c *Context) ChartSelection() *ChartSelectionSeed {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.chartSelection
}

// SetChartSelection validates and installs a selection seed. The source has
// no return value; invalid extents are ignored.
func (c *Context) SetChartSelection(slots int, selection []script.Word, layout ChartStorageLayout) {
	if !ValidSelectionExtent(slots, len(selection), layout) {
		return
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.chartSelection != nil && c.chartSelection.Slots == slots &&
		wordSlicesEqual(c.chartSelection.Enabled, selection) {
		return
	}
	enabled := append([]script.Word(nil), selection...)
	c.chartSelection = &ChartSelectionSeed{Slots: slots, Enabled: enabled}
}

// GetSystemParameter returns a routed parameter value, or 0 for unknown ids.
func (c *Context) GetSystemParameter(id script.Word) script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.getUnlocked(id)
}

// GetSystemParameterOK returns a routed parameter value and whether id is known.
func (c *Context) GetSystemParameterOK(id script.Word) (script.Value, bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	var parameters RuntimeParameters
	if !parameters.Contains(id) {
		return 0, false
	}
	return c.getUnlocked(id), true
}

// SetSystemParameter routes and stores a value. Unknown ids are rejected.
func (c *Context) SetSystemParameter(id script.Word, value script.Value) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	var parameters RuntimeParameters
	if !parameters.Contains(id) {
		return false
	}
	c.setUnlocked(id, value)
	c.revision++
	return true
}

// UpdateSystemParameters applies a batch. Unknown ids reject the whole batch;
// recognized but configuration-disabled writes are successful no-ops.
func (c *Context) UpdateSystemParameters(values []ParameterWrite) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	var parameters RuntimeParameters
	for _, entry := range values {
		if !parameters.Contains(entry.ID) {
			return false
		}
	}
	for _, entry := range values {
		c.setUnlocked(entry.ID, entry.Value)
	}
	if len(values) != 0 {
		c.revision++
	}
	return true
}

// SnapshotParameters returns the raw stored parameters.
func (c *Context) SnapshotParameters() RuntimeParameters {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.Parameters
}

// SnapshotEffectiveParameters returns a transient view for output adapters:
// routed movie/sound-voice fields are resolved and a disabled total-volume
// control reads as 100/on. Persistence uses SnapshotParameters instead.
func (c *Context) SnapshotEffectiveParameters() RuntimeParameters {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	result := c.initial.Parameters
	for _, id := range []script.Word{ParamMovieVolume, ParamSoundVoiceVolume, ParamMovieSwitch, ParamSoundVoiceSwitch} {
		result.Set(id, c.getUnlocked(id))
	}
	if !c.initial.Routing.TotalVolumeUse {
		result.Set(ParamTotalVolume, 100)
		result.Set(ParamTotalSwitch, 1)
	}
	return result
}

// ParameterRevision increases whenever parameter state changes.
func (c *Context) ParameterRevision() uint64 {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.revision
}

// SystemVariable returns one system variable, or 0 outside the table (the
// source std::array::at would throw).
func (c *Context) SystemVariable(index int) script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if index < 0 || index >= len(c.initial.SystemVariables) {
		return 0
	}
	return c.initial.SystemVariables[index]
}

// SetSystemVariable stores one system variable. Out-of-range indices are
// rejected.
func (c *Context) SetSystemVariable(index int, value script.Value) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if index < 0 || index >= len(c.initial.SystemVariables) {
		return false
	}
	c.initial.SystemVariables[index] = value
	return true
}

// CompareExchangeSystemVariables applies all writes only if every expected
// value still matches.
func (c *Context) CompareExchangeSystemVariables(writes []SystemVariableWrite) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	variables := &c.initial.SystemVariables
	for _, write := range writes {
		if write.Index < 0 || write.Index >= len(variables) || variables[write.Index] != write.Expected {
			return false
		}
	}
	for _, write := range writes {
		variables[write.Index] = write.Value
	}
	return true
}

// SystemVariables returns a copy of the whole table.
func (c *Context) SystemVariables() SystemVariables {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.SystemVariables
}

// SetSystemVariables replaces the whole table.
func (c *Context) SetSystemVariables(values SystemVariables) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.SystemVariables = values
}

// ScriptProgress returns a copy of result+achievement progress.
func (c *Context) ScriptProgress() ScriptProgress {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.ScriptProgress
}

// SetScriptProgress replaces result+achievement progress.
func (c *Context) SetScriptProgress(values ScriptProgress) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.ScriptProgress = values
}

// ResultValue returns one result slot, or 0 outside the result range.
func (c *Context) ResultValue(index script.Value) script.Value {
	if index < 0 || index >= ScriptResultCount {
		return 0
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.ScriptProgress[index]
}

// SetResultIfClear writes a result only when its current value is zero.
func (c *Context) SetResultIfClear(index, value script.Value) bool {
	if index < 0 || index >= ScriptResultCount {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	result := &c.initial.ScriptProgress[index]
	if *result != 0 {
		return false
	}
	*result = value
	return true
}

// AcknowledgeResult moves an unacknowledged result (1) to acknowledged (2).
func (c *Context) AcknowledgeResult(index script.Value) bool {
	if index < 1 || index >= ScriptResultCount {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	result := &c.initial.ScriptProgress[index]
	if *result != 1 {
		return false
	}
	*result = 2
	return true
}

// SetAchievement writes one achievement slot; -1 clears all achievements.
func (c *Context) SetAchievement(index, value script.Value) {
	if index < -1 || index >= ScriptAchievementCount {
		return
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if index == -1 {
		for i := ScriptResultCount; i < len(c.initial.ScriptProgress); i++ {
			c.initial.ScriptProgress[i] = 0
		}
		return
	}
	c.initial.ScriptProgress[ScriptResultCount+int(index)] = value
}

// LatchAchievementCompletion keeps a completed badge for this run even if the
// underlying global flag is later reset by a script.
func (c *Context) LatchAchievementCompletion(index int, percent script.Value) script.Value {
	if index < 0 || index >= len(c.achievementCompletion) {
		return percent
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	completion := &c.achievementCompletion[index]
	if *completion >= 100 {
		return *completion
	}
	if percent >= 100 {
		*completion = percent
	}
	return percent
}

// OptionalProgressView returns the shared optional progress. Callers must
// treat it as immutable; mutations go through the Context setters.
func (c *Context) OptionalProgressView() *OptionalProgress {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.optionalShared = true
	return c.initial.OptionalProgress
}

// OptionalProgress returns a copy of the optional progress.
func (c *Context) OptionalProgress() OptionalProgress {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return *c.initial.OptionalProgress
}

// RestoreOptionalProgress replaces optional progress when it differs.
func (c *Context) RestoreOptionalProgress(progress *OptionalProgress) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if !c.initial.OptionalProgress.Equal(progress) {
		c.initial.OptionalProgress = progress.Clone()
		c.optionalShared = false
	}
}

// TermUnlocked reports a TERM unlocked flag.
func (c *Context) TermUnlocked(index script.Value) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.OptionalProgress.TermUnlocked(index)
}

// TermRead reports a TERM read flag.
func (c *Context) TermRead(index script.Value) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.OptionalProgress.TermRead(index)
}

// VoicePlayed reports a played VOICEFLAG bit.
func (c *Context) VoicePlayed(index script.Value) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.OptionalProgress.VoicePlayed(index)
}

// VoiceRoleHeard reports a heard CHARAVOICEFLAG bit.
func (c *Context) VoiceRoleHeard(character script.Value) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.OptionalProgress.VoiceRoleHeard(character)
}

// SetTermUnlocked sets or clears the TERM unlocked bit. It returns whether
// the stored bit changed.
func (c *Context) SetTermUnlocked(index script.Value, enabled bool) bool {
	return c.setOptionalBit(index, enabled, func(p *OptionalProgress) (script.Word, *script.Word) {
		id := int64(index)
		if id < 0 || id >= TermCount {
			return 0, nil
		}
		return TermUnlocked, &p.Terms[id]
	})
}

// SetTermRead sets or clears the TERM read bit.
func (c *Context) SetTermRead(index script.Value, enabled bool) bool {
	return c.setOptionalBit(index, enabled, func(p *OptionalProgress) (script.Word, *script.Word) {
		id := int64(index)
		if id < 0 || id >= TermCount {
			return 0, nil
		}
		return TermRead, &p.Terms[id]
	})
}

// SetVoicePlayed sets or clears a played VOICEFLAG bit.
func (c *Context) SetVoicePlayed(index script.Value, enabled bool) bool {
	return c.setOptionalBit(index, enabled, func(p *OptionalProgress) (script.Word, *script.Word) {
		id := int64(index)
		if id < 0 || id >= VoiceFlagCount {
			return 0, nil
		}
		return script.Word(1) << uint(id%32), &p.VoiceWords[id/32]
	})
}

// MarkVoiceRoleHeard sets a CHARAVOICEFLAG bit. Character zero is rejected.
func (c *Context) MarkVoiceRoleHeard(character script.Value) bool {
	return c.setOptionalBit(character, true, func(p *OptionalProgress) (script.Word, *script.Word) {
		id := int64(character)
		if id <= 0 || id >= VoiceRoleCount {
			return 0, nil
		}
		return script.Word(1) << uint(id%32), &p.VoiceRoleWords[id/32]
	})
}

func (c *Context) setOptionalBit(index script.Value, enabled bool,
	locate func(*OptionalProgress) (bit script.Word, slot *script.Word)) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	bit, slot := locate(c.initial.OptionalProgress)
	if slot == nil {
		return false
	}
	current := *slot
	next := current | bit
	if !enabled {
		next = current &^ bit
	}
	if current == next {
		return false
	}
	progress := c.ownOptionalProgress()
	_, slot = locate(progress)
	*slot = next
	return true
}

func (c *Context) ownOptionalProgress() *OptionalProgress {
	if c.optionalShared || c.initial.OptionalProgress == nil {
		c.initial.OptionalProgress = c.initial.OptionalProgress.Clone()
		c.optionalShared = false
	}
	return c.initial.OptionalProgress
}

// SystemReplacement returns one system replacement slot.
func (c *Context) SystemReplacement(index int) string {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if index < 0 || index >= RuntimeReplacementCount {
		return ""
	}
	return c.initial.RuntimeText.SystemReplacements[index]
}

// SetSystemReplacement validates and stores one system replacement.
func (c *Context) SetSystemReplacement(index int, text string) bool {
	if index < 0 || index >= RuntimeReplacementCount || !ValidText(text, RuntimeReplacementBytes) {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.RuntimeText.SystemReplacements[index] = text
	return true
}

// SetSystemName updates surname and/or given name after validating both.
func (c *Context) SetSystemName(surname, givenName *string) bool {
	if (surname != nil && !ValidText(*surname, RuntimeNameBytes)) ||
		(givenName != nil && !ValidText(*givenName, RuntimeNameBytes)) {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if surname != nil {
		c.initial.RuntimeText.Surname = *surname
	}
	if givenName != nil {
		c.initial.RuntimeText.GivenName = *givenName
	}
	return true
}

// RuntimeText returns a copy of the name/replacement state.
func (c *Context) RuntimeText() TextState {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.RuntimeText
}

// RestoreRuntimeText validates and replaces the name/replacement state. A
// startup restore applies the original *InitData rules to blank names; a
// snapshot baseline can request an exact restore instead.
func (c *Context) RestoreRuntimeText(text TextState, startup bool) bool {
	if !ValidText(text.Surname, RuntimeNameBytes) || !ValidText(text.GivenName, RuntimeNameBytes) {
		return false
	}
	for _, value := range text.SystemReplacements {
		if !ValidText(value, RuntimeReplacementBytes) {
			return false
		}
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if startup {
		seedEmptyNames(&c.initial, &text)
	}
	c.initial.RuntimeText = text
	return true
}

// InitialNames returns the configured sei/mei initial names.
func (c *Context) InitialNames() [2]string { return c.initial.InitialNames }

// GameDefaultNames returns the configured default sei/mei names.
func (c *Context) GameDefaultNames() [2]string { return c.initial.GameDefaultNames }

// ResetNameOnTitle reports resetNameByStartTitle.
func (c *Context) ResetNameOnTitle() bool { return c.initial.ResetNameOnTitle }

// LocalReplacementDefaults returns a copy of the local replacement table.
func (c *Context) LocalReplacementDefaults() ReplacementTable {
	return c.initial.LocalReplacementDefaults
}

// WithParameters runs fn under the context lock on the live parameter store
// and advances the revision if anything changed. Do not call another Context
// method from fn; a retained pointer must only be used through another
// WithParameters call.
func (c *Context) WithParameters(fn func(*RuntimeParameters)) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	before := c.initial.Parameters
	fn(&c.initial.Parameters)
	if !before.Equal(&c.initial.Parameters) {
		c.revision++
	}
}

// WithParametersRead runs fn under the lock on the live store without
// revision tracking. fn must not mutate or retain the pointer.
func (c *Context) WithParametersRead(fn func(*RuntimeParameters)) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	fn(&c.initial.Parameters)
}

// Routing returns the installation's audio routing.
func (c *Context) Routing() RuntimeParameterRouting {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.Routing
}

// TotalVolumeOff reports whether the total-volume control is enabled and off.
func (c *Context) TotalVolumeOff() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.Routing.TotalVolumeUse && c.initial.Parameters.Get(ParamTotalSwitch) == 0
}

// DefaultsSource returns the .org archive used for installation defaults.
func (c *Context) DefaultsSource() string {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.Source
}

// LoadedOriginalDefaults reports whether a .org archive decoded cleanly.
func (c *Context) LoadedOriginalDefaults() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.LoadedOriginalDefaults
}

// LegacyVolumeDefaults reports the pre-Ver2 shared audio layout.
func (c *Context) LegacyVolumeDefaults() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.LegacyVolumeDefaults
}

// DefaultsDiagnostic returns the loader fallback notes.
func (c *Context) DefaultsDiagnostic() string {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.Diagnostic
}

// SystemVoiceSelection returns the system voice theme index.
func (c *Context) SystemVoiceSelection() script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.SystemVoiceSelection
}

// SetSystemVoiceSelection stores the system voice theme index.
func (c *Context) SetSystemVoiceSelection(value script.Value) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.SystemVoiceSelection = value
	c.revision++
}

// MessageWindow returns the message-window style value.
func (c *Context) MessageWindow() script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.MessageWindow
}

// SetMessageWindow stores the message-window style value.
func (c *Context) SetMessageWindow(value script.Value) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.MessageWindow = value
	c.revision++
}

// CursorVariants returns {messageCursor, mouseCursor}.
func (c *Context) CursorVariants() [2]script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return [2]script.Value{c.initial.MessageCursor, c.initial.MouseCursor}
}

// NoSkipFrame reports the PC no-skip-frame option.
func (c *Context) NoSkipFrame() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.NoSkipFrame
}

// SetPCDisplayOptions stores PC-only display options.
func (c *Context) SetPCDisplayOptions(noSkipFrame bool, mouseCursor script.Value) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.NoSkipFrame = noSkipFrame
	c.initial.MouseCursor = mouseCursor
	c.revision++
}

// VoiceOff returns the 32-word voice-off group table.
func (c *Context) VoiceOff() [32]script.Word {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.initial.VoiceOff
}

// SetVoiceOff replaces the voice-off group table.
func (c *Context) SetVoiceOff(value [32]script.Word) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.initial.VoiceOff = value
	c.revision++
}

// Mode returns the current mode value.
func (c *Context) Mode() script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.mode
}

// SetModeValue stores a raw mode value.
func (c *Context) SetModeValue(value script.Value) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.mode = value
}

// SetMode stores a known mode.
func (c *Context) SetMode(value RuntimeMode) { c.SetModeValue(script.Value(value)) }

// ReturnMode returns the mode to restore when the current menu exits.
func (c *Context) ReturnMode() script.Value {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.returnMode
}

// SetReturnModeValue stores a raw return mode.
func (c *Context) SetReturnModeValue(value script.Value) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.returnMode = value
}

// SetReturnMode stores a known return mode.
func (c *Context) SetReturnMode(value RuntimeMode) { c.SetReturnModeValue(script.Value(value)) }

// MarkRead records a read message identity. The script project number is in
// the high 16 bits and the message serial in the low 16; serial ffff is the
// source's untracked/already-read line. It returns false only when the read
// set is full.
func (c *Context) MarkRead(identity script.Word) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if identity&0xffff == 0xffff {
		return true
	}
	if _, ok := c.read[identity]; ok {
		return true
	}
	if len(c.read) >= MaxReadMessages {
		return false
	}
	c.read[identity] = struct{}{}
	return true
}

// IsRead reports a read identity.
func (c *Context) IsRead(identity script.Word) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.isReadUnlocked(identity)
}

// SnapshotRead returns the read set in ascending order.
func (c *Context) SnapshotRead() []script.Word {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	result := make([]script.Word, 0, len(c.read))
	for identity := range c.read {
		result = append(result, identity)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

// RestoreRead replaces the read set, dropping untracked ffff identities.
func (c *Context) RestoreRead(identities []script.Word) bool {
	if len(identities) > MaxReadMessages {
		return false
	}
	candidate := make(map[script.Word]struct{}, len(identities))
	for _, identity := range identities {
		if identity&0xffff != 0xffff {
			candidate[identity] = struct{}{}
		}
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.read = candidate
	return true
}

// UnlockGallery records one album unlock. The group is a zero-based CG album
// or SPT project index; music uses group zero. It returns false for an
// invalid key, a duplicate, or a full set.
func (c *Context) UnlockGallery(kind GalleryKind, group, index script.Word) bool {
	if group > 0xfff || index > 0xffff {
		return false
	}
	key := script.Word(kind)<<28 | group<<16 | index
	if !validGalleryKey(key) {
		return false
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if len(c.gallery) >= MaxGalleryUnlocks {
		return false
	}
	if _, exists := c.gallery[key]; exists {
		return false
	}
	c.gallery[key] = struct{}{}
	c.galleryRevision++
	return true
}

// GalleryRevision increases on every gallery change.
func (c *Context) GalleryRevision() uint64 {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.galleryRevision
}

// SnapshotGallery returns unlock keys in ascending order.
func (c *Context) SnapshotGallery() []script.Word {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	result := make([]script.Word, 0, len(c.gallery))
	for key := range c.gallery {
		result = append(result, key)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

// SelectedChoices returns the 32-bit choice mask for one serial.
func (c *Context) SelectedChoices(serial script.Value) script.Word {
	if serial < 0 || serial >= 1024 {
		return 0
	}
	first := script.Word(GalleryChoice)<<28 | script.Word(serial)<<16
	c.mutex.Lock()
	defer c.mutex.Unlock()
	var mask script.Word
	for offset := script.Word(0); offset < 32; offset++ {
		if _, ok := c.gallery[first+offset]; ok {
			mask |= script.Word(1) << uint(offset)
		}
	}
	return mask
}

// MergeGallery adds keys after validating all of them.
func (c *Context) MergeGallery(keys []script.Word) bool {
	if len(keys) > MaxGalleryUnlocks {
		return false
	}
	for _, key := range keys {
		if !validGalleryKey(key) {
			return false
		}
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	candidate := cloneWordSet(c.gallery)
	for _, key := range keys {
		candidate[key] = struct{}{}
	}
	if len(candidate) > MaxGalleryUnlocks {
		return false
	}
	if len(candidate) != len(c.gallery) {
		c.gallery = candidate
		c.galleryRevision++
	}
	return true
}

// ReplaceGallery installs a replay baseline on a disposable candidate.
func (c *Context) ReplaceGallery(keys []script.Word) bool {
	if len(keys) > MaxGalleryUnlocks {
		return false
	}
	for _, key := range keys {
		if !validGalleryKey(key) {
			return false
		}
	}
	candidate := make(map[script.Word]struct{}, len(keys))
	for _, key := range keys {
		candidate[key] = struct{}{}
	}
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if !wordSetEqual(c.gallery, candidate) {
		c.gallery = candidate
		c.galleryRevision++
	}
	return true
}

// SkipActive reports the skip toggle.
func (c *Context) SkipActive() bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	return c.skipActive
}

// SetSkipActive stores the skip toggle.
func (c *Context) SetSkipActive(enabled bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	c.skipActive = enabled
}

// CheckDialogueSkip enforces normal skip mode before exposing a new dialogue
// line, without marking that line read.
func (c *Context) CheckDialogueSkip(identity script.Word) bool {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.skipActive && c.initial.Parameters.Get(ParamSkipMode) == SkipModeNormal && !c.isReadUnlocked(identity) {
		c.skipActive = false
	}
	return c.skipActive
}

// CompleteChoice is called on choice confirmation: it turns Auto off when
// AutoContinueSwitch is set and always clears skip when AutoSkipSwitch is set.
func (c *Context) CompleteChoice() {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	if c.initial.Parameters.Get(ParamAutoContinueSwitch) != 0 && c.initial.Parameters.Get(ParamAutoMode) != 0 {
		c.initial.Parameters.Set(ParamAutoMode, 0)
		c.revision++
	}
	if c.initial.Parameters.Get(ParamAutoSkipSwitch) != 0 {
		c.skipActive = false
	}
}

func (c *Context) isReadUnlocked(identity script.Word) bool {
	if identity&0xffff == 0xffff {
		return true
	}
	_, ok := c.read[identity]
	return ok
}

// getUnlocked applies the source GetSystemParam routing.
func (c *Context) getUnlocked(id script.Word) script.Value {
	route := c.initial.Routing
	switch {
	case id == ParamMovieVolume || id == ParamMovieSwitch:
		volume := id == ParamMovieVolume
		switch route.MovieVolumeNotUse {
		case 1:
			if volume {
				id = ParamMusicVolume
			} else {
				id = ParamMusicSwitch
			}
		case 2:
			if volume {
				id = ParamSoundVolume
			} else {
				id = ParamSoundSwitch
			}
		case 3:
			if volume {
				id = ParamVoiceVolume
			} else {
				id = ParamVoiceSwitch
			}
		}
	case id == ParamSoundVoiceVolume && route.SoundVoiceVolumeNotUse != 0:
		if route.SoundVoiceVolumeNotUse == 1 {
			id = ParamVoiceVolume
		} else {
			id = ParamSoundVolume
		}
	case id == ParamSoundVoiceSwitch && route.SoundVoiceVolumeNotUse != 0:
		id = ParamVoiceSwitch
	}
	return c.initial.Parameters.Get(id)
}

// setUnlocked applies the source SetSystemParam routing. Disabled controls
// accept the write as a successful no-op.
func (c *Context) setUnlocked(id script.Word, value script.Value) {
	if (id == ParamMovieVolume || id == ParamMovieSwitch) && c.initial.Routing.MovieVolumeNotUse != 0 {
		return
	}
	if (id == ParamSoundVoiceVolume || id == ParamSoundVoiceSwitch) && c.initial.Routing.SoundVoiceVolumeNotUse != 0 {
		return
	}
	if (id == ParamTotalVolume || id == ParamTotalSwitch) && !c.initial.Routing.TotalVolumeUse {
		return
	}
	c.initial.Parameters.Set(id, value)
	if id == c.initial.MessageCursorParameter {
		c.initial.MessageCursor = value
	}
	if id == c.initial.MouseCursorParameter {
		c.initial.MouseCursor = value
	}
}

func validGalleryKey(key script.Word) bool {
	kind := GalleryKind(key >> 28)
	return kind == GalleryCg || kind == GalleryFilm ||
		(kind == GalleryMusic && key&0x0fffffff < 256) ||
		(kind == GalleryMovie && key&0x0fffffff < 4096) ||
		(kind == GalleryChoice && (key>>16)&0xfff < 1024 && key&0xffff < 32)
}

func wordSetEqual(a, b map[script.Word]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if _, ok := b[key]; !ok {
			return false
		}
	}
	return true
}

func stringSlicesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func wordSlicesEqual(a, b []script.Word) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
