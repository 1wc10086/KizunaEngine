package runtime

import (
	"os"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/asset/resource"
	"kizuna/enginego/brand/systemnnn/script"
)

const (
	// ScriptResultCount is the number of result slots in ScriptProgress.
	ScriptResultCount = 1024
	// ScriptAchievementCount is the number of achievement slots following them.
	ScriptAchievementCount = 1024

	maxDefaultFileBytes = 4 * 1024 * 1024
	// errorName is the CP932 "エラー面" placeholder used when no name is known.
	errorName = "\x83\x47\x83\x89\x81\x5b\x96\xbc"
)

// SystemFileVersion selects the original CCommonSystemFile filename family:
// Classic is varType0, Extended is varType1 without __SYSTEMNNN_VER2__ and
// Version2 is varType1 with that build flag.
type SystemFileVersion int

const (
	SystemFileAutomatic SystemFileVersion = iota
	SystemFileClassic
	SystemFileExtended
	SystemFileVersion2
)

// SystemEdition selects the full or trial/network filename prefix.
type SystemEdition int

const (
	SystemEditionAutomatic SystemEdition = iota
	SystemEditionFull
	SystemEditionTrialOrNetwork
)

// DefaultsOptions lets a caller with a known original build select an exact
// system-default filename instead of probing unambiguously.
type DefaultsOptions struct {
	Version SystemFileVersion
	Edition SystemEdition
}

// RuntimeDefaultsOptions is the source name for DefaultsOptions.
type RuntimeDefaultsOptions = DefaultsOptions

// DefaultsLog receives the combined fallback diagnostic.
type DefaultsLog func(message string)

// SystemVariables is the original 1000-word system variable table.
type SystemVariables [1000]script.Value

// ScriptProgress holds 1024 result slots followed by 1024 achievement slots.
type ScriptProgress [ScriptResultCount + ScriptAchievementCount]script.Value

// RuntimeParameterRouting describes how shared parameter identities map onto
// the installation's audio controls.
type RuntimeParameterRouting struct {
	MovieVolumeNotUse      script.Value
	SoundVoiceVolumeNotUse script.Value
	TotalVolumeUse         bool
	SeparateScriptSE       bool
	UseXAudio2             bool
}

// NewRuntimeParameterRouting returns the source's in-class initializers.
func NewRuntimeParameterRouting() RuntimeParameterRouting {
	return RuntimeParameterRouting{SoundVoiceVolumeNotUse: 1, SeparateScriptSE: true}
}

// InitialRuntimeParameters is everything the system-default archives and
// configuration files contribute to a session before persisted overrides.
type InitialRuntimeParameters struct {
	Parameters RuntimeParameters
	Routing    RuntimeParameterRouting
	Source     string

	LoadedOriginalDefaults bool
	HasSystemFlag2         bool
	LegacyVolumeDefaults   bool
	Diagnostic             string

	// Source fields with dedicated methods, rather than fabricated parameter IDs.
	SystemVoiceSelection   script.Value
	MessageWindow          script.Value
	MessageCursor          script.Value
	MouseCursor            script.Value
	NoSkipFrame            bool
	MessageCursorParameter script.Word
	MouseCursorParameter   script.Word

	SystemVariables  SystemVariables
	ScriptProgress   ScriptProgress
	OptionalProgress *OptionalProgress
	RuntimeText      TextState

	InitialNames             [2]string
	GameDefaultNames         [2]string
	SeedEmptyNames           [2]bool
	ResetNameOnTitle         bool
	LocalReplacementDefaults ReplacementTable
	VoiceOff                 [32]script.Word
}

// NewInitialRuntimeParameters returns a zeroed result with a usable optional
// progress pointer and CreateInitData parameter defaults.
func NewInitialRuntimeParameters() InitialRuntimeParameters {
	return InitialRuntimeParameters{
		Parameters:       NewRuntimeParameters(),
		Routing:          NewRuntimeParameterRouting(),
		OptionalProgress: &OptionalProgress{},
	}
}

// LoadInitialParameters loads installation defaults only, before private
// persisted overrides. Automatic selection requires an unambiguous
// installation .org candidate; missing, ambiguous, corrupt or unknown layouts
// keep CreateInitData values and report that fallback in Diagnostic.
func LoadInitialParameters(root string, log DefaultsLog, options DefaultsOptions) InitialRuntimeParameters {
	result := NewInitialRuntimeParameters()
	result.InitialNames = [2]string{errorName, errorName}
	result.GameDefaultNames = [2]string{errorName, errorName}
	note := func(message string) {
		if result.Diagnostic != "" {
			result.Diagnostic += "; "
		}
		result.Diagnostic += message
	}

	game := ""
	sourceVersion := SystemFileAutomatic
	if text, err := Read(root, "init", "game.xtx", nil); err != nil {
		note("Game parameter routing uses source defaults: " + err.Error())
	} else {
		game = text
		result.Routing.MovieVolumeNotUse = configNumber(game, "movieVolumeNotUse", 0)
		result.Routing.SoundVoiceVolumeNotUse = configNumber(game, "soundVoiceVolumeNotUse", 1)
		result.Routing.TotalVolumeUse = configNumber(game, "totalVolumeUseFlag", 0) != 0
		radioBinding := func(name string) script.Word {
			index := configNumber(game, name, 0)
			if index >= 1 && index <= ExtendedParameterCount {
				return ParamExpMode + script.Word(index-1)
			}
			return 0
		}
		result.MessageCursorParameter = radioBinding("expModeButtonIsMessageCursor")
		result.MouseCursorParameter = radioBinding("expModeButtonIsMouse")
		result.ResetNameOnTitle = configNumber(game, "resetNameByStartTitle", 0) != 0
		initKeys := [2]string{"seiinitdata", "meiinitdata"}
		clearKeys := [2]string{"seiClearFlag", "meiClearFlag"}
		defaultKeys := [2]string{"defaultnamesei", "defaultnamemei"}
		for i := range initKeys {
			if value, ok := configName(game, initKeys[i]); ok {
				result.InitialNames[i] = BoundText(value, RuntimeNameBytes)
				result.SeedEmptyNames[i] = configNumber(game, clearKeys[i], 0) == 0
			}
			if value, ok := configName(game, defaultKeys[i]); ok {
				result.GameDefaultNames[i] = BoundText(value, RuntimeNameBytes)
			}
		}
	}

	if err := loadLocalReplacements(root, game, &result.LocalReplacementDefaults); err != nil {
		note("Local text defaults use source placeholders: " + err.Error())
	}

	type candidate struct {
		path    string
		version SystemFileVersion
	}
	var candidates []candidate
	directory := resource.FindDirectory(root, "sav", nil)
	for _, version := range []SystemFileVersion{SystemFileVersion2, SystemFileExtended, SystemFileClassic} {
		if options.Version != SystemFileAutomatic && options.Version != version {
			continue
		}
		suffix := ""
		switch version {
		case SystemFileVersion2:
			suffix = "3"
		case SystemFileExtended:
			suffix = "2"
		}
		for _, edition := range []SystemEdition{SystemEditionFull, SystemEditionTrialOrNetwork} {
			if options.Edition != SystemEditionAutomatic && options.Edition != edition {
				continue
			}
			prefix := "sysfile"
			if edition == SystemEditionTrialOrNetwork {
				prefix = "tsysfile"
			}
			name := prefix + suffix + ".org"
			if path := resource.FindFile(directory, name, nil); path != "" {
				candidates = append(candidates, candidate{path, version})
			}
		}
	}
	switch len(candidates) {
	case 0:
		note("No installation system-default .org archive; using CreateInitData defaults")
	case 1:
		result.Source = candidates[0].path
		if bytes, err := readDefaultFile(result.Source); err != nil {
			note("System defaults use CreateInitData fallback: " + err.Error())
		} else if err := decodeSystemArchive(bytes, &result); err != nil {
			note("System defaults use CreateInitData fallback: " + err.Error())
		} else {
			result.LoadedOriginalDefaults = true
			sourceVersion = candidates[0].version
		}
	default:
		note("Ambiguous system-default archive version/edition; using CreateInitData defaults")
	}

	if config, err := Read(root, "init", "config.xtx", nil); err != nil {
		note("Sound routing uses separate controls: " + err.Error())
	} else {
		volumeCount := configNumber(config, "volumeNumber", 0)
		_, hasSoundBar := configName(config, "soundbarfilename")
		_, hasSoundPrintX := configName(config, "soundvolumeprintx")
		legacyControls := volumeCount > 0 && volumeCount <= 8 && hasSoundBar && hasSoundPrintX
		oldArchive := sourceVersion == SystemFileClassic || sourceVersion == SystemFileExtended
		_, hasScriptSeBar := configName(config, "scriptsebarfilename")
		split := result.HasSystemFlag2 || sourceVersion == SystemFileVersion2 ||
			configNumber(game, "scriptseVolumeUseFlag", 0) != 0 ||
			configNumber(config, "scriptseVolumeExistFlag", 0) != 0 || hasScriptSeBar
		// Pre-Ver2 PlayScriptSe shares SOUND switch and gain. A missing archive
		// alone cannot identify an installation's audio layout.
		result.Routing.SeparateScriptSE = split || !(oldArchive || legacyControls)
		// Classic CCommonConfig starts each declared slider enabled before
		// reading its ExistFlag. Recognize the same authored layout without .org.
		result.LegacyVolumeDefaults = oldArchive || (!split && legacyControls)
	}

	seedEmptyNames(&result, &result.RuntimeText)

	if path, err := Find(root, "sav", "result.org", nil); err != nil {
		note("Result defaults use zero: " + err.Error())
	} else if path != "" {
		if bytes, err := readDefaultFile(path); err != nil {
			note("Result defaults use zero: " + err.Error())
		} else if len(bytes) != ScriptResultCount*4 {
			note("Result defaults use zero: unrecognized result.org size")
		} else {
			for i := 0; i < ScriptResultCount; i++ {
				result.ScriptProgress[i] = signedWordLE(bytes, i*4)
			}
		}
	}

	if log != nil && result.Diagnostic != "" {
		log(result.Diagnostic)
	}
	return result
}

func seedEmptyNames(initial *InitialRuntimeParameters, text *TextState) {
	if text.Surname == "" && initial.SeedEmptyNames[0] {
		text.Surname = initial.InitialNames[0]
	}
	if text.GivenName == "" && initial.SeedEmptyNames[1] {
		text.GivenName = initial.InitialNames[1]
	}
}

func loadLocalReplacements(root, game string, defaults *ReplacementTable) error {
	oneByte := configNumber(game, "codeByte", 2) == 1
	for i := 0; i < RuntimeReplacementCount; i++ {
		value := "\x92\x75\x82\xab\x8a\xb7\x82\xa6\x95\xb6\x8e\x9a\x97\xf1"
		base := byte(0x4f)
		if oneByte {
			value = "replace"
			base = '0'
		}
		if !oneByte {
			value += "\x82"
		}
		value += string(base + byte(i/10))
		if !oneByte {
			value += "\x82"
		}
		value += string(base + byte(i%10))
		defaults[i] = value
	}
	if configNumber(game, "useDefaultOkikae", 0) == 0 {
		return nil
	}
	data, err := Read(root, "nya", "okikae.xtx", nil)
	if err != nil {
		return err
	}
	cursor := 0
	for {
		key, ok := NameToken(data, &cursor)
		if !ok {
			break
		}
		value, ok := NameToken(data, &cursor)
		if !ok {
			break
		}
		if key == "" {
			continue
		}
		// The supplied CGameCallBack overlays every system slot from
		// SYSTEMFILE after COkikaeData reads this list, including empty slots.
		if key[0] == 'S' || key[0] == 's' {
			continue
		}
		if index, ok := sizeToken(key); ok && index < RuntimeReplacementCount {
			defaults[index] = BoundText(value, RuntimeReplacementBytes)
		}
	}
	return nil
}

// sizeToken is std::from_chars for size_t: unsigned decimal, full token.
func sizeToken(text string) (int, bool) {
	if text == "" {
		return 0, false
	}
	value := uint64(0)
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		if value > (^uint64(0)-uint64(c-'0'))/10 {
			return 0, false
		}
		value = value*10 + uint64(c-'0')
		if value > uint64(^uint(0)>>1) {
			return 0, false
		}
	}
	return int(value), true
}

func configNumber(text, wanted string, fallback script.Value) script.Value {
	for _, line := range strings.Split(text, "\n") {
		rest := strings.TrimLeft(line, " \t\r\n\v\f")
		if rest == "" {
			continue
		}
		at := 0
		for at < len(rest) && !isSpace(rest[at]) {
			at++
		}
		key := rest[:at]
		if value, ok := intPrefix(rest[at:]); ok && AsciiLower(key) == AsciiLower(wanted) {
			return value
		}
	}
	return fallback
}

// intPrefix mirrors `std::istream >> int32`: whitespace, optional sign, digits.
// Overflow makes the extraction fail (C++ sets failbit), so ok is false.
func intPrefix(text string) (script.Value, bool) {
	at := 0
	for at < len(text) && isSpace(text[at]) {
		at++
	}
	negative := false
	if at < len(text) && (text[at] == '+' || text[at] == '-') {
		negative = text[at] == '-'
		at++
	}
	start := at
	var value int64
	for ; at < len(text) && text[at] >= '0' && text[at] <= '9'; at++ {
		value = value*10 + int64(text[at]-'0')
		if value > 1<<31 {
			return 0, false
		}
	}
	if at == start {
		return 0, false
	}
	if negative {
		value = -value
	}
	if value < -1<<31 || value > 1<<31-1 {
		return 0, false
	}
	return script.Value(value), true
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f'
}

func configName(text, wanted string) (string, bool) {
	cursor := 0
	for {
		key, ok := NameToken(text, &cursor)
		if !ok {
			return "", false
		}
		value, ok := NameToken(text, &cursor)
		if !ok {
			return "", false
		}
		if AsciiLower(key) == wanted {
			return value, true
		}
	}
}

func wordLE(bytes []byte, offset int) script.Word {
	return script.Word(bytes[offset]) | script.Word(bytes[offset+1])<<8 |
		script.Word(bytes[offset+2])<<16 | script.Word(bytes[offset+3])<<24
}

func signedWordLE(bytes []byte, offset int) script.Value {
	return script.Value(int32(uint32(wordLE(bytes, offset))))
}

func textField(bytes []byte, offset, width, limit int) string {
	if offset < 0 || offset+width > len(bytes) {
		return ""
	}
	return BoundText(string(bytes[offset:offset+width]), limit)
}

func readDefaultFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > maxDefaultFileBytes {
		return nil, &ConfigError{Op: "read", Path: path, Detail: "System default archive exceeds 4 MiB"}
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if int64(len(bytes)) != info.Size() {
		return nil, &ConfigError{Op: "read", Path: path, Detail: "System default archive changed while reading"}
	}
	return bytes, nil
}

// hasSignature compares the 15-byte signature at offset+16; the record header
// itself is not part of the signature.
func hasSignature(bytes []byte, offset int, expected string) bool {
	if offset+16+len(expected) > len(bytes) {
		return false
	}
	for i := 0; i < len(expected); i++ {
		if bytes[offset+16+i] != expected[i] {
			return false
		}
	}
	return true
}

// decodeSystemArchive reads the known little-endian, 32-bit-int SYSTEMDATA
// layout. Larger/different layouts are rejected rather than read through
// struct casts. Unknown record payloads are skipped after bounds/code checks.
// The result is committed only after every declared record is checked.
func decodeSystemArchive(bytes []byte, initial *InitialRuntimeParameters) error {
	if len(bytes) < 64 || wordLE(bytes, 0) != 64 || wordLE(bytes, 4) != 0 ||
		!hasSignature(bytes, 0, "FILE INFO      ") {
		return archiveError("Unrecognized system default archive header")
	}
	count := int(wordLE(bytes, 32))
	codes := [16]script.Word{0, 1, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}
	if count < 2 || count > len(codes) {
		return archiveError("Unsupported system default archive record count")
	}
	candidate := *initial
	candidate.OptionalProgress = initial.OptionalProgress.Clone()
	offset := 64
	for index := 1; index < count; index++ {
		if len(bytes)-offset < 32 {
			return archiveError("Truncated system default archive record")
		}
		length := int(wordLE(bytes, offset))
		code := wordLE(bytes, offset+4)
		if length < 32 || length%4 != 0 || length > len(bytes)-offset || code != codes[index] {
			return archiveError("Invalid system default archive record extent/order")
		}
		switch code {
		case 1:
			if length != 2048 || !hasSignature(bytes, offset, "SYSTEM DATA    ") {
				return archiveError("Unsupported SYSTEMDATA layout")
			}
			fields := [18][2]script.Word{
				{ParamScreenMode, 21}, {ParamMessageSpeed, 34}, {ParamSkipMode, 35},
				{ParamAutoMode, 41}, {ParamMusicVolume, 44}, {ParamVoiceVolume, 45},
				{ParamSoundVolume, 46}, {ParamMovieVolume, 47}, {ParamMusicSwitch, 48},
				{ParamVoiceSwitch, 49}, {ParamSoundSwitch, 50}, {ParamMovieSwitch, 51},
				{ParamSoundVoiceVolume, 53}, {ParamSoundVoiceSwitch, 54}, {ParamAutoSpeedSlider, 55},
				{ParamWindowPercent, 483}, {ParamTotalVolume, 492}, {ParamTotalSwitch, 493},
			}
			for _, field := range fields {
				candidate.Parameters.Set(field[0], signedWordLE(bytes, offset+int(field[1])*4))
			}
			for group := 0; group < 12; group++ {
				packed := wordLE(bytes, offset+(356+group)*4)
				for slot := 0; slot < 6; slot++ {
					candidate.Parameters.Set(ParamCharaVoiceVolume+script.Word(group*6+slot),
						script.Value((packed>>uint(slot*5))&31))
				}
			}
			for i := 0; i < len(candidate.VoiceOff); i++ {
				candidate.VoiceOff[i] = wordLE(bytes, offset+(384+i)*4)
			}
			for i := script.Word(0); i < ExtendedParameterCount; i++ {
				candidate.Parameters.Set(ParamExpMode+i, signedWordLE(bytes, offset+(448+int(i))*4))
				candidate.Parameters.Set(ParamExpCheck+i, signedWordLE(bytes, offset+(464+int(i))*4))
			}
			candidate.MessageWindow = signedWordLE(bytes, offset+480*4)
			candidate.MessageCursor = signedWordLE(bytes, offset+481*4)
			candidate.NoSkipFrame = signedWordLE(bytes, offset+38*4) != 0
			candidate.MouseCursor = signedWordLE(bytes, offset+482*4)
			candidate.Routing.UseXAudio2 = wordLE(bytes, offset+495*4)&2 != 0
			candidate.RuntimeText.Surname = textField(bytes, offset+56*4, 16, RuntimeNameBytes)
			candidate.RuntimeText.GivenName = textField(bytes, offset+60*4, 16, RuntimeNameBytes)
		case 6:
			if (length != 544 && length != 4128) || !hasSignature(bytes, offset, "SYSTEMVAR      ") {
				return archiveError("Unsupported SYSTEMVAR layout")
			}
			variableCount := 100
			if length == 4128 {
				variableCount = len(candidate.SystemVariables)
			}
			for i := 0; i < variableCount; i++ {
				candidate.SystemVariables[i] = signedWordLE(bytes, offset+32+i*4)
			}
		case 10:
			if length == 32+VoiceRoleCount*4 && hasSignature(bytes, offset, "VOICEFLAG      ") {
				for i := 1; i < VoiceRoleCount; i++ {
					if wordLE(bytes, offset+32+i*4) != 0 {
						candidate.OptionalProgress.VoiceRoleWords[i/32] |= script.Word(1) << uint(i%32)
					}
				}
			}
		case 13:
			if length == 6432 && hasSignature(bytes, offset, "OKIKAE         ") {
				system := &candidate.RuntimeText.SystemReplacements
				for i := 0; i < len(system); i++ {
					system[i] = textField(bytes, offset+32+64*i, 64, RuntimeReplacementBytes)
				}
			}
		case 14:
			if length == 4128 && hasSignature(bytes, offset, "ACHIEVEMENT    ") {
				for i := 0; i < ScriptAchievementCount; i++ {
					candidate.ScriptProgress[ScriptResultCount+i] = signedWordLE(bytes, offset+32+i*4)
				}
			}
		case 15:
			if length == 32+TermCount*4 && hasSignature(bytes, offset, "TERM           ") {
				for i := 0; i < TermCount; i++ {
					candidate.OptionalProgress.Terms[i] = wordLE(bytes, offset+32+i*4)
				}
			}
		case 16:
			if length == 32+VoiceWordCount*4 && hasSignature(bytes, offset, "CHARAVOICEFLAG ") {
				for i := 0; i < VoiceWordCount; i++ {
					candidate.OptionalProgress.VoiceWords[i] = wordLE(bytes, offset+32+i*4)
				}
			}
		case 17:
			if length != 1056 || !hasSignature(bytes, offset, "SYSTEMFLAG2    ") {
				return archiveError("Unsupported SYSTEMFLAG2 layout")
			}
			candidate.HasSystemFlag2 = true
			fields := [7][2]script.Word{
				{ParamContinueVoiceSwitch, 9}, {ParamAutoContinueSwitch, 10},
				{ParamChangeReadMessageColorSwitch, 11}, {ParamScriptSeVolume, 12},
				{ParamScriptSeSwitch, 13}, {ParamChangeSelectMessageColorSwitch, 15},
				{ParamAutoSkipSwitch, 16},
			}
			for _, field := range fields {
				candidate.Parameters.Set(field[0], signedWordLE(bytes, offset+int(field[1])*4))
			}
			candidate.SystemVoiceSelection = signedWordLE(bytes, offset+14*4)
		}
		offset += length
	}
	*initial = candidate
	return nil
}

type archiveError string

func (e archiveError) Error() string { return string(e) }

// FormatValue is a small helper used by diagnostics.
func FormatValue(value script.Value) string { return strconv.FormatInt(int64(value), 10) }
