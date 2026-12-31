package runtime

import "kizuna/enginego/brand/systemnnn/script"

// MusicState is the logical BGM state. OutputPresent tracks controller object
// presence independently of logical track/playing state.
type MusicState struct {
	MusicSwitch   script.Value
	CurrentMusic  script.Value
	LastMusic     script.Value
	TargetVolume  script.Value
	VolumeData    script.Value
	ActiveSlot    script.Word
	OutputPresent [2]bool
}

// NewMusicState returns the source defaults (switch on, no track, volume 50).
func NewMusicState() MusicState {
	return MusicState{MusicSwitch: 1, CurrentMusic: -1, LastMusic: -1, VolumeData: 50}
}

// AudioSkipFlags is the subset of script skip flags the audio stop logic
// observes.
type AudioSkipFlags struct {
	SkipNextCommand   bool
	SkipEffectCommand bool
}

// MusicStopOutput is the host stop boundary. The controller ignores its bool
// return, mirroring the source's ignored StopBGM result.
type MusicStopOutput func(activeSlot script.Word, fade bool, fadeTime script.Value) bool

// MusicStopController is the stop-only BGM host logic. No playback, volume
// mutation API or audio backend lives here.
type MusicStopController struct {
	state MusicState
	busy  bool
}

// NewMusicStopController returns a controller with default state.
func NewMusicStopController() *MusicStopController {
	return &MusicStopController{state: NewMusicState()}
}

// State returns a copy of the current state.
func (c *MusicStopController) State() MusicState { return c.state }

// SetState validates and installs state. ActiveSlot must be 0 or 1.
func (c *MusicStopController) SetState(state MusicState) error {
	if c.busy {
		return musicError("Music stop operation already active")
	}
	if state.ActiveSlot >= script.Word(len(state.OutputPresent)) {
		return musicError("Music active slot must be0 or1")
	}
	c.state = state
	return nil
}

// StopNow performs the StopBGM boundary: active object, no fade, zero fade
// time. It preserves the source write order (target volume, host call, track
// ids).
func (c *MusicStopController) StopNow(flags AudioSkipFlags, output MusicStopOutput) error {
	if c.busy {
		return musicError("Music stop operation already active")
	}
	c.busy = true
	defer func() { c.busy = false }()
	if flags.SkipNextCommand && flags.SkipEffectCommand {
		return nil
	}
	if c.state.MusicSwitch == 0 {
		c.state.CurrentMusic = -1
		c.state.LastMusic = -1
		return nil
	}
	active := c.state.ActiveSlot
	if active >= script.Word(len(c.state.OutputPresent)) {
		return musicError("Music active slot must be0 or1")
	}
	present := c.state.OutputPresent[active]
	if present && output == nil {
		return musicError("Present music output requires an explicit stop adapter")
	}
	c.state.TargetVolume = 0
	if present {
		// CMusicControl::StopMusic ignores the original BOOL result,
		// including false for a backend without a worker.
		output(active, false, 0)
	}
	c.state.CurrentMusic = -1
	c.state.LastMusic = -1
	return nil
}

type musicError string

func (e musicError) Error() string { return string(e) }
