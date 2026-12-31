package vm

// AudioCommandKind is the host-facing audio verb. The VM never decodes or
// mixes audio; it only tracks slot state and emits commands the Flutter host
// executes with its own player.
type AudioCommandKind uint8

const (
	AudioPlay AudioCommandKind = iota
	AudioStop
	AudioSetVolume
	AudioFade
	AudioPause
	AudioResume
	AudioPan
	AudioMove
)

// AudioCommand is one queued audio verb.
type AudioCommand struct {
	LoopSamples [2]int64
	Kind    AudioCommandKind
	Group   int32 // 0 master, 1 BGM, 2 SE, 3 voice, 4 BGV
	Slot    int32
	Asset   string
	Loop    bool
	Volume  int32
	FadeMS  int32
	Pan     int32
	Channel uint32
	OtherSlot int32
	HasLane bool
	Lane, Frequency int32
	Range PCMRange
}

// AudioSlot is the tracked state of one playing channel.
type AudioSlot struct {
	LoopSamples [2]int64
	Asset  string
	Volume int32
	Loop   bool
	Paused bool
	Preloaded bool
	StopPending bool
	StopAtMS uint32
	VoicePan *VoicePan
	Lane, Frequency int32
	SEPrefixApplied bool
	Pan int32
	Range PCMRange
}

// PCMRange contains byte offsets in PAL's decoded source buffer.
type PCMRange struct {
	Enabled bool
	Initial, LoopStart, LoopEnd int32
}

// AudioSystem owns volume groups, slots and the outbound command queue.
type AudioSystem struct {
	Master Volume
	BGM    Volume
	BGMAutoVolume Volume
	BGMAutoSet bool
	VoiceRegistryUsed, VoiceRegistryEnabled bool
	VoiceInfo [33]VoiceInfo
	VoiceInfoPresent [33]bool
	VoiceUnitsVolume map[int32]int32
	VoiceUnitsEnabled map[int32]bool
	VoicePans [16]VoicePan
	VoicePanEnabled bool
	VoicePanLimit int32
	RegisteredSE RegisteredSE
	SE     Volume
	Voice  Volume
	BGV    Volume
	// Slots is keyed by group:slot.
	Slots map[int64]*AudioSlot
	// Commands holds this frame's verbs; the session drains it.
	Commands []AudioCommand
}

func newAudioSystem() AudioSystem {
	levels := Volume{Percent: 100}
	return AudioSystem{
		Master: levels, BGM: levels, BGMAutoVolume: levels, SE: levels, Voice: levels, BGV: levels,
		Slots: make(map[int64]*AudioSlot),
	}
}

// Emit queues one command for the host.
func (a *AudioSystem) Emit(cmd AudioCommand) { a.Commands = append(a.Commands, cmd) }

// Drain returns and clears the queued commands.
func (a *AudioSystem) Drain() []AudioCommand {
	out := a.Commands
	a.Commands = nil
	return out
}

// Complete clears a VM lane only if it still refers to the named source.
func (a *AudioSystem) Complete(group, slot int32, name string) {
	key := audioSlotKey(group, slot)
	if active := a.Slots[key]; active != nil && active.Asset == name && !active.StopPending {
		if active.Preloaded {
			active.Paused, active.Loop = true, false
		} else {
			delete(a.Slots, key)
		}
	}
}

// dispatchAudioExt handles categories 4, 5 and 13. Implemented in audio_ext.go.
func (m *Machine) dispatchAudioExt(category, index uint16, a *Assets) (Outcome, bool) {
	return m.audioExt(category, index, a)
}

// PAL retains a fading BGV lane until its stop deadline, including through
// a save/load. Unsigned subtraction handles the PAL clock's wraparound.
func (m *Machine) tickBGVStops() {
	for slot := int32(0); slot < 8; slot++ {
		if state := m.audioSlot(audioGroupBGV, slot); state != nil && state.StopPending &&
			int32(m.TimeMS-state.StopAtMS) >= 0 {
			m.stopAudio(audioGroupBGV, slot, 0)
		}
	}
}
