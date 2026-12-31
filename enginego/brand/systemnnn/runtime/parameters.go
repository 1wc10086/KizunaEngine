package runtime

import "kizuna/enginego/brand/systemnnn/script"

// Parameter identities from nnnLib/commonSystemParamName.h. A declared
// identity does not imply that a callback implements it.
const (
	ParamBgmMode                        script.Word = 0
	ParamSkipMode                       script.Word = 2
	ParamScreenMode                     script.Word = 4
	ParamAutoMode                       script.Word = 6
	ParamUserDefineMode                 script.Word = 50
	ParamMusicVolume                    script.Word = 100
	ParamSoundVolume                    script.Word = 101
	ParamVoiceVolume                    script.Word = 102
	ParamMovieVolume                    script.Word = 103
	ParamSoundVoiceVolume               script.Word = 104
	ParamMessageSpeed                   script.Word = 105
	ParamWindowPercent                  script.Word = 106
	ParamAutoSpeedSlider                script.Word = 107
	ParamTotalVolume                    script.Word = 108
	ParamScriptSeVolume                 script.Word = 109
	ParamUserDefineVolume               script.Word = 150
	ParamMusicSwitch                    script.Word = 200
	ParamSoundSwitch                    script.Word = 201
	ParamVoiceSwitch                    script.Word = 202
	ParamMovieSwitch                    script.Word = 203
	ParamSoundVoiceSwitch               script.Word = 204
	ParamTotalSwitch                    script.Word = 208
	ParamScriptSeSwitch                 script.Word = 209
	ParamAutoContinueSwitch             script.Word = 210
	ParamAutoSkipSwitch                 script.Word = 211
	ParamChangeReadMessageColorSwitch   script.Word = 212
	ParamChangeSelectMessageColorSwitch script.Word = 213
	ParamContinueVoiceSwitch            script.Word = 214
	ParamUserDefineSwitch               script.Word = 250
	ParamExpMode                        script.Word = 300
	ParamExpCheck                       script.Word = 400
	ParamCharaVoiceVolume               script.Word = 500
)

const (
	// ExtendedParameterCount is the number of EXP mode/check slots.
	ExtendedParameterCount = 16
	// CharacterVolumeCount is 12 slider groups of 6 packed 5-bit slots.
	CharacterVolumeCount = 12 * 6

	// parameterValueCount is the size of the source values_ array:
	// NNNPARAM_CHARAVOICEVOLUME + runtime_character_volume_count.
	parameterValueCount = int(ParamCharaVoiceVolume) + CharacterVolumeCount
)

// Skip mode values (NNNSKIPMODE_*).
const (
	SkipModeNormal script.Value = 0
	SkipModeAll    script.Value = 1
)

// Screen mode values (NNNSCREENMODE_*).
const (
	ScreenModeNormal script.Value = 0
	ScreenModeFull   script.Value = 1
)

// Auto mode values (NNNAUTOMODE_*).
const (
	AutoModeOff script.Value = 0
	AutoModeOn  script.Value = 1
)

// RuntimeParameterDescriptor describes the storage and UI range of one
// parameter. UI ranges are descriptive; Set stores the full signed 32-bit
// value for ordinary fields, exactly like the source callback.
type RuntimeParameterDescriptor struct {
	ID                  script.Word
	SourceDefault       script.Value
	StorageMinimum      script.Value
	StorageMaximum      script.Value
	UIMinimum           script.Value
	UIMaximum           script.Value
	UIMaximumFromConfig bool
}

// RuntimeParameters is a value store only: it performs no audio, rendering,
// persistence or platform side effects. Defaults are exactly
// CCommonSystemFile::CreateInitData; a shipped sav/sysfile*.org or user save
// can override them. The zero value is an all-zero store; use
// NewRuntimeParameters for the source defaults.
type RuntimeParameters struct {
	values [parameterValueCount]script.Value
}

// NewRuntimeParameters returns a store reset to CreateInitData defaults.
func NewRuntimeParameters() RuntimeParameters {
	var parameters RuntimeParameters
	parameters.Reset()
	return parameters
}

// Contains reports whether id has a storage slot in this store.
func (p *RuntimeParameters) Contains(id script.Word) bool {
	switch {
	case id == ParamSkipMode || id == ParamScreenMode || id == ParamAutoMode:
		return true
	case id >= ParamMusicVolume && id <= ParamScriptSeVolume:
		return true
	case id >= ParamMusicSwitch && id <= ParamSoundVoiceSwitch:
		return true
	case id >= ParamTotalSwitch && id <= ParamContinueVoiceSwitch:
		return true
	case id >= ParamExpMode && id-ParamExpMode < ExtendedParameterCount:
		return true
	case id >= ParamExpCheck && id-ParamExpCheck < ExtendedParameterCount:
		return true
	case id >= ParamCharaVoiceVolume && id-ParamCharaVoiceVolume < CharacterVolumeCount:
		return true
	}
	return false
}

// Get returns the stored value, or 0 for an unknown id.
func (p *RuntimeParameters) Get(id script.Word) script.Value {
	if !p.Contains(id) {
		return 0
	}
	return p.values[id]
}

// GetOK returns the stored value and whether the id is known.
func (p *RuntimeParameters) GetOK(id script.Word) (script.Value, bool) {
	if !p.Contains(id) {
		return 0, false
	}
	return p.values[id], true
}

// Set stores a value. Character adjustment slots reproduce the source's
// signed five-bit packing; all other fields retain the signed 32-bit value.
func (p *RuntimeParameters) Set(id script.Word, value script.Value) bool {
	if !p.Contains(id) {
		return false
	}
	if id >= ParamCharaVoiceVolume {
		bits := script.Word(value) & 31
		if bits < 16 {
			value = script.Value(bits)
		} else {
			value = script.Value(bits) - 32
		}
	}
	p.values[id] = value
	return true
}

// Reset restores CCommonSystemFile::CreateInitData. In particular the auto
// speed slider starts at 50 and the zeroed SYSTEMFLAG2 script-SE switch is 0.
func (p *RuntimeParameters) Reset() {
	for i := range p.values {
		p.values[i] = 0
	}
	for id := ParamMusicVolume; id <= ParamSoundVoiceVolume; id++ {
		p.values[id] = 90
	}
	p.values[ParamTotalVolume] = 90
	p.values[ParamMessageSpeed] = 2
	p.values[ParamAutoSpeedSlider] = 50
	for id := ParamMusicSwitch; id <= ParamSoundVoiceSwitch; id++ {
		p.values[id] = 1
	}
	p.values[ParamTotalSwitch] = 1
}

// Equal compares every stored slot, like the source operator==.
func (p *RuntimeParameters) Equal(other *RuntimeParameters) bool {
	return p.values == other.values
}

// RawValues returns a copy of the complete storage array (test/debug use).
func (p *RuntimeParameters) RawValues() [parameterValueCount]script.Value {
	return p.values
}

// Describe fills a descriptor for a known id. It returns false for unknown
// ids and leaves out untouched.
func Describe(id script.Word, out *RuntimeParameterDescriptor) bool {
	var storage RuntimeParameters
	if !storage.Contains(id) {
		return false
	}
	info := RuntimeParameterDescriptor{
		ID:             id,
		StorageMinimum: script.Value(-1 << 31),
		StorageMaximum: script.Value(1<<31 - 1),
		UIMinimum:      0,
		UIMaximum:      1,
	}
	switch {
	case id >= ParamCharaVoiceVolume:
		info.StorageMinimum = -16
		info.StorageMaximum = 15
		info.UIMinimum = -15
		info.UIMaximum = 15
		info.UIMaximumFromConfig = true
	case id >= ParamMusicVolume && id <= ParamScriptSeVolume:
		info.UIMaximum = 100
		if id <= ParamSoundVoiceVolume || id == ParamTotalVolume {
			info.SourceDefault = 90
		}
		if id == ParamMessageSpeed || id == ParamAutoSpeedSlider {
			if id == ParamMessageSpeed {
				info.SourceDefault = 2
			} else {
				info.SourceDefault = 50
			}
			info.UIMaximum = 4 // commonConfig's default *VolumeDevide
			info.UIMaximumFromConfig = true
		}
	case id >= ParamExpMode && id-ParamExpMode < ExtendedParameterCount:
		info.UIMaximumFromConfig = true
	case (id >= ParamMusicSwitch && id <= ParamSoundVoiceSwitch) || id == ParamTotalSwitch:
		info.SourceDefault = 1
	}
	*out = info
	return true
}
