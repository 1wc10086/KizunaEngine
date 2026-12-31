package runtime

import (
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/brand/systemnnn/script"
)

// PlayerBehavior ports the message reveal and Auto timing rules from
// commonprintmessage.cpp. Rendering belongs to the caller; speed selection
// shares the same RuntimeParameters as the rest of the session.
type PlayerBehavior struct {
	parameters                *RuntimeParameters
	textRates                 [5]uint32
	autoRates                 [5]uint32
	voiceWait                 [5]int32
	silentWait                [5]int32
	autoVoiceWait             [5]int32
	autoSilentWait            [5]int32
	useAutoWait               bool
	useAutoSliderForText      bool
	hasVoice                  bool
	scriptSpeed               int
	textRemainder             uint64
	visible                   uint32
	textLength                uint32
	lengthKnown               bool
	autoFrameEligible         bool
	autoRemainingMs           int64
	autoMessageLastWait       int32
	autoMessageVoiceLastWait  int32
	autoMessageWaitVoice      bool
	autoMessageElapsed        int64
	autoMessageVoiceRemaining int64
}

// NewPlayerBehavior reads init/printmessage.xtx and init/config.xtx.
func NewPlayerBehavior(parameters *RuntimeParameters, root string, legacyVolumeDefaults bool) (*PlayerBehavior, error) {
	behavior := &PlayerBehavior{
		parameters:                parameters,
		textRates:                 [5]uint32{20, 40, 60, 120, 10000},
		autoRemainingMs:           1,
		autoMessageLastWait:       2000,
		autoMessageVoiceLastWait:  500,
		autoMessageVoiceRemaining: 1,
	}
	print, err := Read(root, "init", "printmessage.xtx", nil)
	if err != nil {
		return nil, err
	}
	config, err := Read(root, "init", "config.xtx", nil)
	if err != nil {
		return nil, err
	}
	voiceWait := playerNumber(print, "voiceLastWait", 500)
	silentWait := playerNumber(print, "noVoiceLastWait", 2000)
	behavior.autoMessageLastWait = playerNumber(print, "autoMessageLastWait", 2000)
	behavior.autoMessageWaitVoice = playerNumber(print, "autoMessageWaitVoiceFlag", 0) != 0
	behavior.autoMessageVoiceLastWait = playerNumber(print, "autoMessageVoiceLastWait", voiceWait)
	customSpeed := playerNumber(print, "customMessageSpeed", 0) != 0
	for i := 0; i < 5; i++ {
		suffix := strconv.Itoa(i + 1)
		behavior.voiceWait[i] = playerNumber(print, "voiceLastWait"+suffix, voiceWait)
		behavior.silentWait[i] = playerNumber(print, "noVoiceLastWait"+suffix, silentWait)
		if customSpeed {
			rate, err := playerRate(print, "messageSpeed"+suffix, behavior.textRates[i])
			if err != nil {
				return nil, err
			}
			behavior.textRates[i] = rate
		}
	}
	behavior.autoRates = behavior.textRates
	behavior.autoVoiceWait = behavior.voiceWait
	behavior.autoSilentWait = behavior.silentWait
	customAutoWait := playerNumber(print, "useAutoModeWait", 0) != 0
	// Classic uses the Auto slider with the ordinary voiced/unvoiced waits.
	// The later custom Auto wait table is configured separately.
	behavior.useAutoWait = legacyVolumeDefaults || customAutoWait
	customAutoSpeed := playerNumber(print, "customAutoMessageSpeed", 0) != 0
	for i := 0; i < 5; i++ {
		suffix := strconv.Itoa(i + 1)
		if customAutoSpeed {
			rate, err := playerRate(print, "autoMessageSpeed"+suffix, behavior.autoRates[i])
			if err != nil {
				return nil, err
			}
			behavior.autoRates[i] = rate
		}
		if customAutoWait {
			behavior.autoVoiceWait[i] = playerNumber(print, "voiceLastWaitAuto"+suffix, behavior.voiceWait[i])
			behavior.autoSilentWait[i] = playerNumber(print, "noVoiceLastWaitAuto"+suffix, behavior.silentWait[i])
		}
	}
	// Classic always selects reveal speed from MESSAGESPEED. For newer builds
	// CCommonConfig::CheckVolumeExist also checks the slider count.
	behavior.useAutoSliderForText = !legacyVolumeDefaults &&
		playerNumber(config, "volumeNumber", 6) > 7 &&
		playerNumber(config, "autoSpeedVolumeExistFlag", 0) != 0
	return behavior, nil
}

// RebindParameters points the behaviour at another parameter store.
func (b *PlayerBehavior) RebindParameters(parameters *RuntimeParameters) { b.parameters = parameters }

// BeginLine starts a message line. hasVoice is the source's sticky
// message-have-voice flag, not IsPlaying; voiceLengthMs is the full clip
// duration. scriptSpeed is the message-effect override: 0 uses settings and
// 1..5 selects a source speed row. append keeps the current reveal counters.
func (b *PlayerBehavior) BeginLine(hasVoice bool, voiceLengthMs uint32, scriptSpeed int, append bool) {
	if scriptSpeed < 0 {
		scriptSpeed = 0
	} else if scriptSpeed > 5 {
		scriptSpeed = 5
	}
	b.hasVoice = hasVoice
	b.scriptSpeed = scriptSpeed
	if !append {
		b.textRemainder = 0
		b.visible = 0
		b.textLength = 0
	}
	b.lengthKnown = false
	b.autoFrameEligible = false
	selected := b.index(ParamMessageSpeed)
	if scriptSpeed != 0 {
		selected = scriptSpeed - 1
	} else if b.useAutoWait {
		selected = int(b.AutoSpeedIndex())
	}
	waits := &b.silentWait
	if hasVoice {
		waits = &b.voiceWait
	}
	if b.useAutoWait {
		if hasVoice {
			waits = &b.autoVoiceWait
		} else {
			waits = &b.autoSilentWait
		}
	}
	b.autoRemainingMs = int64(waits[selected])
	if hasVoice {
		b.autoRemainingMs += int64(voiceLengthMs)
	}
	b.autoMessageElapsed = 0
	if hasVoice {
		b.autoMessageVoiceRemaining = int64(voiceLengthMs) + int64(b.autoMessageVoiceLastWait)
	} else {
		b.autoMessageVoiceRemaining = 1
	}
}

// TextCharacters returns the number of characters to reveal for an elapsed
// interval. It includes the source's CPS*elapsed carry and fast-speed batching.
func (b *PlayerBehavior) TextCharacters(elapsedMs uint32) uint32 {
	// CalcuPrintMode tests print-end before CalcuPrinting: the frame which
	// reveals the last character returns before CheckAuto can spend time.
	b.autoFrameEligible = b.TextComplete()
	if b.autoFrameEligible {
		return 0
	}
	work := uint64(b.CharactersPerSecond())*uint64(elapsedMs) + b.textRemainder
	b.textRemainder = work % 1000
	delta := work / 1000
	if delta > math.MaxUint32 {
		delta = math.MaxUint32
	}
	if b.lengthKnown {
		remaining := b.textLength - b.visible
		if uint32(delta) < remaining {
			b.visible += uint32(delta)
		} else {
			b.visible += remaining
		}
	}
	return uint32(delta)
}

// SetTextLength latches the decoded/layout character count and optionally the
// already visible count.
func (b *PlayerBehavior) SetTextLength(length uint32, visible *uint32) {
	b.textLength = length
	value := b.visible
	if visible != nil {
		value = *visible
	}
	if value > length {
		value = length
	}
	b.visible = value
	b.lengthKnown = true
	b.autoFrameEligible = b.TextComplete()
}

// VisibleText returns the revealed character count.
func (b *PlayerBehavior) VisibleText() uint32 { return b.visible }

// TextFraction returns the sub-character carry (0..999).
func (b *PlayerBehavior) TextFraction() uint {
	return uint(b.textRemainder)
}

// TextLength returns the latched character count.
func (b *PlayerBehavior) TextLength() uint32 { return b.textLength }

// TextComplete reports whether the whole line is revealed.
func (b *PlayerBehavior) TextComplete() bool {
	return b.lengthKnown && b.visible == b.textLength
}

// RequestAdvance reveals the rest of the line, or reports that it is already
// complete and the caller may advance.
func (b *PlayerBehavior) RequestAdvance() bool {
	if !b.lengthKnown {
		return false
	}
	if !b.TextComplete() {
		b.visible = b.textLength
		b.textRemainder = 0
		b.autoFrameEligible = false
		return false
	}
	return true
}

// CharactersPerSecond returns the active reveal rate.
func (b *PlayerBehavior) CharactersPerSecond() uint32 {
	// Message-effect overrides use the auto table even with Auto off
	// (CalcuFrameMoji1410-1420), unlike the ordinary setting branch.
	if b.scriptSpeed != 0 {
		return b.autoRates[b.scriptSpeed-1]
	}
	automatic := b.parameters.Get(ParamAutoMode) != 0
	selected := b.index(ParamMessageSpeed)
	if automatic && b.useAutoSliderForText {
		selected = int(b.AutoSpeedIndex())
	}
	if automatic {
		return b.autoRates[selected]
	}
	return b.textRates[selected]
}

// AutoSpeedIndex returns the Auto slider index, falling back to message speed
// for out-of-range values (CreateInitData can leave 50 before a five-step
// slider is used).
func (b *PlayerBehavior) AutoSpeedIndex() script.Value {
	speed := b.parameters.Get(ParamAutoSpeedSlider)
	if speed < 0 || speed >= script.Value(len(b.autoRates)) {
		return script.Value(b.index(ParamMessageSpeed))
	}
	return speed
}

// SettingsTextRate returns a configured reveal rate row.
func (b *PlayerBehavior) SettingsTextRate(index int, automatic bool) uint32 {
	index = clampInt(index, 0, 4)
	if automatic {
		return b.autoRates[index]
	}
	return b.textRates[index]
}

// TextDelayMs is a scheduling hint for the current rate, or -1 at rate zero.
func (b *PlayerBehavior) TextDelayMs() int {
	speed := b.CharactersPerSecond()
	if speed == 0 {
		return -1
	}
	return int((1000 + uint64(speed) - 1) / uint64(speed))
}

// AutoReady advances the Auto clock. Call every frame once the text is
// complete, even with Auto off. scriptAutoMessage selects the separate
// script-driven Auto wait table.
func (b *PlayerBehavior) AutoReady(elapsedMs uint32, textComplete bool, scriptAutoMessage bool) bool {
	if scriptAutoMessage {
		b.autoMessageVoiceRemaining -= int64(elapsedMs)
	}
	if b.lengthKnown {
		if !b.TextComplete() {
			return false
		}
		if !b.autoFrameEligible {
			b.autoFrameEligible = true
			return false
		}
	} else if !textComplete {
		return false
	}
	if scriptAutoMessage {
		ready := b.autoMessageElapsed >= int64(b.autoMessageLastWait) &&
			(!b.autoMessageWaitVoice || b.autoMessageVoiceRemaining <= 0)
		b.autoMessageElapsed += int64(elapsedMs)
		return ready
	}
	if b.parameters.Get(ParamAutoMode) == 0 {
		b.autoRemainingMs = 1
		return false
	}
	b.autoRemainingMs -= int64(elapsedMs)
	if b.autoRemainingMs < -1 {
		b.autoRemainingMs = -1
	}
	return b.autoRemainingMs <= 0
}

// AutoRemainingMs returns the remaining Auto wait (-1 when expired).
func (b *PlayerBehavior) AutoRemainingMs() int64 { return b.autoRemainingMs }

// ContinueVoice reports CONTINUEVOICESWITCH.
func (b *PlayerBehavior) ContinueVoice() bool {
	return b.parameters.Get(ParamContinueVoiceSwitch) != 0
}

// AutoContinue reports AUTOCONTINUESWITCH.
func (b *PlayerBehavior) AutoContinue() bool {
	return b.parameters.Get(ParamAutoContinueSwitch) != 0
}

// AutoSkip reports AUTOSKIPSWITCH.
func (b *PlayerBehavior) AutoSkip() bool {
	return b.parameters.Get(ParamAutoSkipSwitch) != 0
}

// SkipReadOnly reports normal skip mode (only read text is skipped).
func (b *PlayerBehavior) SkipReadOnly() bool {
	return b.parameters.Get(ParamSkipMode) == SkipModeNormal
}

func (b *PlayerBehavior) index(parameter script.Word) int {
	return clampInt(int(b.parameters.Get(parameter)), 0, 4)
}

func playerNumber(text, wanted string, fallback int32) int32 {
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
			return int32(value)
		}
	}
	return fallback
}

func playerRate(text, key string, fallback uint32) (uint32, error) {
	value := playerNumber(text, key, int32(fallback))
	if value < 0 {
		return 0, optionalError("Negative message speed: " + key)
	}
	return uint32(value), nil
}
