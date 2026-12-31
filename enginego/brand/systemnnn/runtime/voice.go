package runtime

import (
	"math"

	"kizuna/enginego/brand/systemnnn/script"
)

const (
	// VoiceChannelCount is the original four-channel voice controller.
	VoiceChannelCount = 4
	// MaxVoiceFadeUnits is the largest safe 100 ms fade unit count.
	MaxVoiceFadeUnits = math.MaxInt32 / 100
	// MaxVoiceNameBytes is the original 63-byte voice name limit.
	MaxVoiceNameBytes = 63
	// MaxVoiceCharacterNames is the voice profile token limit.
	MaxVoiceCharacterNames = 4096
	// MaxVoiceMappingGroups is the voice mapping group limit.
	MaxVoiceMappingGroups = 256
	// MaxVoiceMappingItems is the voice mapping item limit.
	MaxVoiceMappingItems = 65536
)

// VoiceChannelState is one channel's work words and fade metadata.
type VoiceChannelState struct {
	Work             [16]script.Value
	FadeCountMs      script.Value
	FadeTimeMs       script.Value
	FadeFromVolume   script.Value
	FadeTargetVolume script.Value
	ObjectPresent    bool
	BufferPresent    bool
	DataPresent      bool
}

// NewVoiceChannelState returns a channel with a present controller object,
// like the source default member initializer.
func NewVoiceChannelState() VoiceChannelState {
	return VoiceChannelState{ObjectPresent: true}
}

// VoiceState is the four-channel voice state plus NEXTFADE units (100 ms
// each).
type VoiceState struct {
	Channels      [VoiceChannelCount]VoiceChannelState
	NextFadeUnits script.Value
}

// NewVoiceState returns four present channels.
func NewVoiceState() VoiceState {
	var state VoiceState
	for i := range state.Channels {
		state.Channels[i].ObjectPresent = true
	}
	return state
}

// VoiceStopHostState is host-owned stop bookkeeping. PreReceivedName is nil
// for NULL pre-data, distinct from a present empty name.
type VoiceStopHostState struct {
	PreReceivedName     *string
	NoWaitSameCharacter [VoiceChannelCount]script.Value
	Pooled              [VoiceChannelCount]bool
}

// VoiceStopPolicy is the script/config policy subset used when stopping.
type VoiceStopPolicy struct {
	AutoMessage              script.Value
	EffectVoiceDontStop      bool
	EnableLoopVoiceOffInSkip bool
	EnableLoopVoiceOnInSkip  bool
	SkipToScriptVoiceStop    bool
	NoVoiceIsDefaultWait     bool
}

// ValidateVoiceState checks the fade domain shared by the controller.
func ValidateVoiceState(state *VoiceState) error {
	if state.NextFadeUnits < 0 || state.NextFadeUnits > MaxVoiceFadeUnits {
		return voiceError("Voice next fade is outside the nonnegative safe100ms domain")
	}
	for i := range state.Channels {
		channel := &state.Channels[i]
		if channel.FadeCountMs < 0 || channel.FadeTimeMs < 0 ||
			channel.FadeFromVolume < 0 || channel.FadeFromVolume > 100 ||
			channel.FadeTargetVolume < 0 || channel.FadeTargetVolume > 100 {
			return voiceError("Invalid voice fade state")
		}
	}
	return nil
}

// VoiceController owns the voice work/fade metadata. Fade interpolation and
// output adapters are not ported.
type VoiceController struct {
	state    VoiceState
	stopHost VoiceStopHostState
}

// NewVoiceController returns a controller with four present channels.
func NewVoiceController() *VoiceController {
	return &VoiceController{state: NewVoiceState()}
}

// State returns a copy of the voice state.
func (c *VoiceController) State() VoiceState { return c.state }

// SetState validates and installs voice state.
func (c *VoiceController) SetState(state VoiceState) error {
	if err := ValidateVoiceState(&state); err != nil {
		return err
	}
	c.state = state
	return nil
}

// SetWork stores one work word.
func (c *VoiceController) SetWork(channel, index script.Word, value script.Value) error {
	if channel >= script.Word(len(c.state.Channels)) || index >= script.Word(len(c.state.Channels[0].Work)) {
		return voiceError("Voice work index is outside the four-channel16-word domain")
	}
	c.state.Channels[channel].Work[index] = value
	return nil
}

// SetNextFade stores the next fade length in 100 ms units.
func (c *VoiceController) SetNextFade(fadeUnits script.Value) error {
	if fadeUnits < 0 || fadeUnits > MaxVoiceFadeUnits {
		return voiceError("Voice next fade is outside the nonnegative safe100ms domain")
	}
	c.state.NextFadeUnits = fadeUnits
	return nil
}

// StopHostState returns the stop bookkeeping.
func (c *VoiceController) StopHostState() VoiceStopHostState { return c.stopHost }

// SetStopHostState validates and installs stop bookkeeping.
func (c *VoiceController) SetStopHostState(state VoiceStopHostState) error {
	if state.PreReceivedName != nil && (len(*state.PreReceivedName) > MaxVoiceNameBytes ||
		indexByte(*state.PreReceivedName, 0) >= 0) {
		return voiceError("Invalid pre-received voice name")
	}
	c.stopHost = state
	return nil
}

// PrepareVoiceStop2 clears the pre-received name for the VOICE(-1,2) event.
func (c *VoiceController) PrepareVoiceStop2() {
	c.stopHost.PreReceivedName = nil
}

// MapVoiceVolume converts a source 0..100 voice volume to the explicit
// alternative scales (DirectSound centibels/gain, XAudio2 gain).
func MapVoiceVolume(sourceVolume script.Value) (VoiceVolumeMapping, error) {
	if sourceVolume < 0 || sourceVolume > 100 {
		return VoiceVolumeMapping{}, voiceError("Voice source volume must be in0..100")
	}
	centibels := sourceVolume*100 - 10000
	return VoiceVolumeMapping{
		DirectSoundCentibels: centibels,
		XAudio2Gain:          float32(sourceVolume) * 0.01,
		DirectSoundGain:      math.Pow(10, float64(centibels)/2000.0),
	}, nil
}

// VoiceVolumeMapping is the explicit alternative volume scales.
type VoiceVolumeMapping struct {
	DirectSoundCentibels script.Value
	XAudio2Gain          float32
	DirectSoundGain      float64
}

func indexByte(text string, value byte) int {
	for i := 0; i < len(text); i++ {
		if text[i] == value {
			return i
		}
	}
	return -1
}

type voiceError string

func (e voiceError) Error() string { return string(e) }
