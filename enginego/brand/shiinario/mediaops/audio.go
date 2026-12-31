package mediaops

import (
	"fmt"

	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/brand/shiinario/vm"
)

// registerSound installs ScnVm.Sound.cpp's buffer opcodes (06A5-06B1).
func (o *State) registerSound() {
	o.add(0x06A5, o.releaseAllSounds)
	o.add(0x06A6, o.openSoundFile)
	o.add(0x06B1, o.openSoundMemory)
	o.add(0x06A7, o.playSound)
	o.add(0x06A8, o.stopSound)
	o.add(0x06A9, o.setSoundVolume)
	o.add(0x06AC, o.getSoundVolume)
	o.add(0x06AF, o.getSoundStatus)
	o.add(0x06B0, o.releaseSound)
}

// releaseAllSounds is 06A5: release every table buffer. Like ScnVm.Sound,
// buffers referenced only by a bare >0xFFFF handle are not in the table.
func (o *State) releaseAllSounds(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	for slot := 0; slot < soundSlots; slot++ {
		if o.sounds[slot] != 0 {
			o.releaseSoundSlot(slot)
		}
	}
	return runtime.StatusOK, nil
}

// openSoundFile is 06A6 n, file: load a buffer into table slot n.
func (o *State) openSoundFile(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	slotValue, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	slot := int(slotValue)
	if slot < 0 || slot >= soundSlots {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: sound slot %d outside [0,%d)", slot, soundSlots)
	}
	fileValue, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	name, err := m.ReadString(uint32(fileValue))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	data, ok := m.ReadScriptFile(name)
	if !ok {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot read sound %q", name)
	}
	return o.installSound(slot, name, data)
}

// openSoundMemory is 06B1 n, address: load a buffer from an Ogg stream or the
// block the engine last loaded.
func (o *State) openSoundMemory(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	slotValue, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	slot := int(slotValue)
	if slot < 0 || slot >= soundSlots {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: sound slot %d outside [0,%d)", slot, soundSlots)
	}
	addressValue, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	address := uint32(addressValue)
	data, err := m.ReadBytes(address, o.memorySoundLength(address))
	if err != nil {
		return runtime.StatusScriptError, err
	}
	return o.installSound(slot, "", data)
}

// installSound implements MakeSoundOrSilence: an unknown/empty file clears the
// slot without a script error, while a slot outside the table is an error.
func (o *State) installSound(slot int, name string, data []byte) (runtime.Status, error) {
	o.releaseSoundSlot(slot)
	if !isSoundWave(data) {
		return runtime.StatusOK, nil
	}
	handle := o.nextSound
	o.nextSound++
	synthesized := name == ""
	if synthesized {
		name = memoryAssetName("se", handle, data)
	}
	o.sounds[slot] = handle
	o.soundName[handle] = name
	o.soundLoop[handle] = false
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioOpen,
		Role:    runtime.AudioRoleSE,
		Group:   groupSE,
		Name:    name,
		Data:    data,
		Channel: slot,
		Handle:  handle,
	})
	return runtime.StatusOK, nil
}

// soundBuffer is SoundBuffer: a table slot's handle, or the value itself when
// it is above 0xFFFF. The unsigned comparison deliberately treats negative
// values as bare handles, exactly as the executable does.
func (o *State) soundBuffer(value int32) (handle int, slot int, ok bool) {
	if uint32(value) > 0xFFFF {
		handle := int(value)
		if handle <= 0 {
			return 0, -1, false
		}
		if o.m.AudioRoleOf(handle) != runtime.AudioRoleSE && o.soundName[handle] == "" {
			return 0, -1, false
		}
		return handle, -1, true
	}
	if value < 0 || int(value) >= soundSlots {
		return 0, -1, false
	}
	handle = o.sounds[int(value)]
	if handle == 0 {
		return 0, int(value), false
	}
	return handle, int(value), true
}

func soundChannel(slot, handle int) int {
	if slot >= 0 {
		return slot
	}
	return handle
}

// playSound is 06A7 n, flags: play from the start; flag bit 0 loops.
func (o *State) playSound(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	value, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	flags, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, slot, ok := o.soundBuffer(value)
	if !ok {
		return runtime.StatusOK, nil
	}
	loop := flags&1 != 0
	o.soundLoop[handle] = loop
	// ScnSound::Play closes the old voice before starting the new one; sending
	// the stop first also forces the host mixer to restart a one-shot instead of
	// treating the identical file/channel as a volume update.
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioStop,
		Role:    runtime.AudioRoleSE,
		Group:   groupSE,
		Name:    o.soundName[handle],
		Channel: soundChannel(slot, handle),
		Handle:  handle,
		Volume:  o.soundVolume[handle],
	})
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioPlay,
		Role:    runtime.AudioRoleSE,
		Group:   groupSE,
		Name:    o.soundName[handle],
		Channel: soundChannel(slot, handle),
		Handle:  handle,
		Volume:  o.soundVolume[handle],
		Loop:    loop,
	})
	return runtime.StatusOK, nil
}

// stopSound is 06A8 n.
func (o *State) stopSound(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	value, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, slot, ok := o.soundBuffer(value)
	if !ok {
		return runtime.StatusOK, nil
	}
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioStop,
		Role:    runtime.AudioRoleSE,
		Group:   groupSE,
		Name:    o.soundName[handle],
		Channel: soundChannel(slot, handle),
		Handle:  handle,
		Volume:  o.soundVolume[handle],
	})
	return runtime.StatusOK, nil
}

// setSoundVolume is 06A9 n, volume in hundredths of a decibel.
func (o *State) setSoundVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	value, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	volume, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, slot, ok := o.soundBuffer(value)
	if !ok {
		return runtime.StatusOK, nil
	}
	o.soundVolume[handle] = int(volume)
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioSetVolume,
		Role:    runtime.AudioRoleSE,
		Group:   groupSE,
		Name:    o.soundName[handle],
		Channel: soundChannel(slot, handle),
		Handle:  handle,
		Volume:  int(volume),
		Loop:    o.soundLoop[handle],
	})
	return runtime.StatusOK, nil
}

// getSoundVolume is 06AC n, v: v is the stored 1/100 dB volume (0 before 06A9
// sets it), or -1 when there is no buffer.
func (o *State) getSoundVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	value, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, _, ok := o.soundBuffer(value)
	var result int32
	if !ok {
		result = -1
	} else if volume, set := o.soundVolume[handle]; set {
		result = int32(volume)
	}
	if err := storeArg(m, task, instruction, 1, result); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// getSoundStatus is 06AF n, v: v is DSBSTATUS, or -1 without a buffer. A host
// completion edge is consumed here so one-shot sounds report stopped exactly
// once, matching the DocNote on Machine.TakeAudioCompleted.
func (o *State) getSoundStatus(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	value, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	handle, _, ok := o.soundBuffer(value)
	var result int32
	switch {
	case !ok:
		result = -1
	case o.m.TakeAudioCompleted(handle):
		result = 0
	case o.m.AudioPlaying(handle):
		result = 1
		if o.soundLoop[handle] {
			result |= 4
		}
	}
	if err := storeArg(m, task, instruction, 1, result); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// releaseSound is 06B0 n: release a table buffer or a bare handle.
func (o *State) releaseSound(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	value, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if uint32(value) > 0xFFFF {
		handle := int(value)
		if handle > 0 {
			o.releaseSoundHandle(handle, -1)
			for slot := 0; slot < soundSlots; slot++ {
				if o.sounds[slot] == handle {
					o.sounds[slot] = 0
				}
			}
		}
		return runtime.StatusOK, nil
	}
	if value < 0 || int(value) >= soundSlots {
		return runtime.StatusOK, nil
	}
	slot := int(value)
	if o.sounds[slot] != 0 {
		o.releaseSoundSlot(slot)
	}
	return runtime.StatusOK, nil
}

func (o *State) releaseSoundSlot(slot int) {
	handle := o.sounds[slot]
	if handle == 0 {
		return
	}
	o.sounds[slot] = 0
	o.releaseSoundHandle(handle, slot)
}

func (o *State) releaseSoundHandle(handle, slot int) {
	name := o.soundName[handle]
	volume := o.soundVolume[handle]
	loop := o.soundLoop[handle]
	delete(o.soundName, handle)
	delete(o.soundVolume, handle)
	delete(o.soundLoop, handle)
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioRelease,
		Role:    runtime.AudioRoleSE,
		Group:   groupSE,
		Name:    name,
		Channel: soundChannel(slot, handle),
		Handle:  handle,
		Volume:  volume,
		Loop:    loop,
	})
}

// musicStream is the script-visible part of ScnVm's MusicStream record.
type musicStream struct {
	handle     int
	channel    int
	name       string
	volume     int
	looping    bool
	sampleRate int
	lengthMs   int
	compressed bool

	status    int
	played    bool
	playedAt  uint32
	pausedAt  uint32
	pausedFor uint32

	startMs   int
	loopMs    int
	loopCount int

	// FadeTo state for 06EC/06DD/06DE, stepped before each frame by the
	// frame hook (stepMusicFades), mirroring ScnVm::StepMusicFades.
	fadeStepMs int
	fadeDelta  int
	fadeTarget int
	fadeStop   bool
	fadeOld    bool
	fadeDue    uint32
}

// registerMusic installs ScnVm.Music.cpp's stream opcodes (06D6-06F0) and the
// two status helpers 06E0/06EB.
func (o *State) registerMusic() {
	o.add(0x06D6, o.openMusic)
	o.add(0x06D8, o.closeMusic)
	o.add(0x06D9, o.playMusic)
	o.add(0x06DA, o.stopMusic)
	o.add(0x06DB, o.pauseMusic)
	o.add(0x06DC, o.resumeMusic)
	o.add(0x06DD, o.fadeMusicIn)
	o.add(0x06DE, o.fadeMusicOut)
	o.add(0x06DF, o.setMusicVolume)
	o.add(0x06E0, o.setMusicVolumeDirect)
	o.add(0x06E3, o.getMusicVolume)
	o.add(0x06E6, o.getMusicSampleRate)
	o.add(0x06E8, o.getMusicStatus)
	o.add(0x06EB, o.getMusicPosition)
	o.add(0x06EC, o.fadeMusic)
	o.add(0x06EF, o.setMusicLoop)
	o.add(0x06F0, o.getMusicLength)
}

// openMusic is 06D6 source, flags, v: open a stream; flag bit 0 means source
// is memory, otherwise a virtual file name. v receives the handle.
func (o *State) openMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	source, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	flags, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	var name string
	var data []byte
	if flags&1 != 0 {
		address := uint32(source)
		data, err = m.ReadBytes(address, o.loadedSize(address))
	} else {
		name, err = m.ReadString(uint32(source))
		if err == nil {
			var ok bool
			data, ok = m.ReadScriptFile(name)
			if !ok {
				return runtime.StatusScriptError, fmt.Errorf("mediaops: cannot read music %q", name)
			}
		}
	}
	if err != nil {
		return runtime.StatusScriptError, err
	}
	if !isMusicFile(data) {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: music source is not a known stream")
	}
	handle := o.nextMusic
	o.nextMusic++
	slot := o.freeMusicSlot()
	if slot >= 0 {
		o.musicTable[slot] = handle
	}
	channel := musicChannelBase + slot
	if slot < 0 {
		channel = musicChannelBase + musicSlots + (handle - firstMusic)
	}
	stream := &musicStream{
		handle:     handle,
		channel:    channel,
		name:       name,
		volume:     100,
		sampleRate: musicSampleRate(data),
		lengthMs:   musicLengthMs(data),
		compressed: u32(data, 0) == 0x5367674F || (u32(data, 0)&0xFFFFFF) == 0x56474F,
		loopMs:     -1,
	}
	o.music[handle] = stream
	if name == "" {
		stream.name = memoryAssetName("music", handle, data)
	}
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioOpen,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Data:    data,
		Channel: channel,
		Handle:  handle,
		Volume:  100,
	})
	if err := storeArg(m, task, instruction, 2, int32(handle)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

func (o *State) freeMusicSlot() int {
	for slot := 0; slot < musicSlots; slot++ {
		if o.musicTable[slot] == 0 {
			return slot
		}
	}
	return -1
}

// closeMusic is 06D8 s: close and release the stream.
func (o *State) closeMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil {
		return runtime.StatusOK, nil
	}
	for slot := 0; slot < musicSlots; slot++ {
		if o.musicTable[slot] == int(handle) {
			o.musicTable[slot] = 0
		}
	}
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioRelease,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  stream.volume,
		Loop:    stream.looping,
	})
	delete(o.music, int(handle))
	return runtime.StatusOK, nil
}

// playMusic is 06D9 s, flags: play from the start, flag bit 1 loops.
func (o *State) playMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	flags, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil {
		return runtime.StatusOK, nil
	}
	stream.looping = flags&2 != 0
	stream.status = 1
	stream.played = true
	stream.playedAt = o.now()
	stream.pausedFor = 0
	// 06D9 stops the platform stream before playing it again, so a play of the
	// same asset restarts instead of being mistaken for a volume update.
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioStop,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  stream.volume,
	})
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:          runtime.AudioPlay,
		Role:          runtime.AudioRoleBGM,
		Group:         groupBGM,
		Name:          stream.name,
		Channel:       stream.channel,
		Handle:        stream.handle,
		Volume:        stream.volume,
		Loop:          stream.looping,
		StartOffsetMs: stream.startMs,
	})
	return runtime.StatusOK, nil
}

// stopMusic is 06DA s.
func (o *State) stopMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil {
		return runtime.StatusOK, nil
	}
	stream.status = 0
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioStop,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  stream.volume,
	})
	return runtime.StatusOK, nil
}

// pauseMusic is 06DB s: only a playing, not already paused, stream is paused.
func (o *State) pauseMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil || stream.status&5 != 1 {
		return runtime.StatusOK, nil
	}
	stream.status |= 4
	stream.pausedAt = o.now()
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioPause,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  stream.volume,
		Loop:    stream.looping,
	})
	return runtime.StatusOK, nil
}

// resumeMusic is 06DC s.
func (o *State) resumeMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil || stream.status&4 == 0 {
		return runtime.StatusOK, nil
	}
	stream.status &^= 4
	now := o.now()
	stream.pausedFor += now - stream.pausedAt
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioResume,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  stream.volume,
		Loop:    stream.looping,
	})
	return runtime.StatusOK, nil
}

// setMusicVolume is 06DF s, volume on the script's 0..100 scale.
func (o *State) setMusicVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	volume, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil {
		return runtime.StatusOK, nil
	}
	stream.volume = int(volume)
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioSetVolume,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  int(volume),
		Loop:    stream.looping,
	})
	return runtime.StatusOK, nil
}

// setMusicVolumeDirect is 06E0 s, v: hundredths of a decibel straight to the
// platform (not 06DF's 0..100 table).
func (o *State) setMusicVolumeDirect(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	volume, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil {
		return runtime.StatusOK, nil
	}
	o.m.EmitAudio(runtime.AudioCommand{
		Kind:    runtime.AudioSetVolume,
		Role:    runtime.AudioRoleBGM,
		Group:   groupBGM,
		Name:    stream.name,
		Channel: stream.channel,
		Handle:  stream.handle,
		Volume:  int(volume),
		Decibels: true,
		Loop:    stream.looping,
	})
	return runtime.StatusOK, nil
}

// getMusicVolume is 06E3 s, v: -1 when there is no stream.
func (o *State) getMusicVolume(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	result := int32(-1)
	if stream != nil {
		result = int32(stream.volume)
	}
	if err := storeArg(m, task, instruction, 1, result); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// getMusicSampleRate is 06E6 s, v.
func (o *State) getMusicSampleRate(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	result := int32(0)
	if stream != nil {
		result = int32(stream.sampleRate)
	}
	if err := storeArg(m, task, instruction, 1, result); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// getMusicStatus is 06E8 s, v: 1 playing, 4 paused, 0 otherwise. A host that
// reports the stream ended clears the playing state, exactly as the C++ handler
// does with IScnMusic::IsPlaying.
func (o *State) getMusicStatus(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	var result int32
	if stream != nil {
		if stream.status&5 == 1 && o.m.AudioRoleOf(stream.handle) == runtime.AudioRoleBGM &&
			!o.m.AudioPlaying(stream.handle) {
			stream.status = 0
		}
		result = int32(stream.status)
	}
	if err := storeArg(m, task, instruction, 1, result); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// getMusicPosition is 06EB s, v: elapsed ms on the scripts' clock, pauses left
// out, or -1 without a stream.
func (o *State) getMusicPosition(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	result := int32(-1)
	if stream != nil {
		result = 0
		if stream.played {
			end := o.now()
			if stream.status&4 != 0 {
				end = stream.pausedAt
			}
			result = int32(end - stream.playedAt - stream.pausedFor)
		}
	}
	if err := storeArg(m, task, instruction, 1, result); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}

// fadeMusic is 06EC s, ms, delta, target: a timed volume ramp, stepped by
// the frame hook (see applyFade).
func (o *State) fadeMusic(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	ms, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	delta, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	target, err := arg(m, task, instruction, 3)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	o.applyFade(stream, ms, delta, target)
	return runtime.StatusOK, nil
}

// fadeMusicIn is 06DD s, ms, d: 06EC with the target 100.
func (o *State) fadeMusicIn(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	ms, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	delta, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if m.OldEngine() {
		o.applyOldFade(stream, ms, delta)
	} else {
		o.applyFade(stream, ms, delta, 100)
	}
	return runtime.StatusOK, nil
}

// fadeMusicOut is 06DE s, ms, d: 06EC with -d and the target 0.
func (o *State) fadeMusicOut(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	ms, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	delta, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if m.OldEngine() {
		o.applyOldFade(stream, ms, -delta)
	} else {
		o.applyFade(stream, ms, -delta, 0)
	}
	return runtime.StatusOK, nil
}

// applyFade is ScnVm::FadeTo: it records a ramp (volume stepping by delta
// every max(ms/5,1)*5 ms until the target) instead of jumping to it. The
// frame hook steps the ramp and emits each frame's gain as an ordinary
// AudioSetVolume, so the session forwards successive absolute volumes on the
// existing volume event — no wire field for a ramp is needed.
//
// Dart's core fadeOut event (kind 8, Frames) only ramps a BGM voice to
// zero-and-stop, so it cannot express fade-ins or mid-volume targets; and
// core.AudioEvent carries no duration for a generalized fade. Stepping here
// covers every 06EC case and keeps 06E3's gradual volume script-visible.
// Like the native, an in-progress fade is not cancelled by play/stop/set-
// volume: it keeps stepping from the current volume until a new FadeTo
// replaces it or the stream is closed.
func (o *State) applyFade(stream *musicStream, ms, delta, target int32) {
	if stream == nil || stream.status&1 == 0 {
		return
	}
	volume := int(target & 0x7fffffff)
	if volume > 100 {
		volume = 100
	}
	if stream.volume == volume {
		return
	}
	step := int(uint32(ms) / 5)
	if step < 1 {
		step = 1
	}
	step *= 5
	stream.fadeStepMs = step
	stream.fadeOld = false
	stream.fadeDelta = int(delta)
	if stream.fadeDelta == 0 {
		stream.fadeDelta = -1
	}
	stream.fadeTarget = volume
	stream.fadeStop = target >= 0
	stream.fadeDue = o.now() + uint32(step)
}

// applyOldFade is the v2.33 timer: it runs one extra five-millisecond
// tick per step and stops only after passing the end of the volume range.
func (o *State) applyOldFade(stream *musicStream, ms, delta int32) {
	if stream == nil {
		return
	}
	stream.fadeStepMs = 0
	if stream.status&1 == 0 {
		return
	}
	stream.fadeStepMs = (max(int(uint32(ms)/5), 1)+1)*5
	stream.fadeDelta = int(delta)
	if stream.fadeDelta == 0 {
		stream.fadeDelta = -1
	}
	stream.fadeOld = true
	stream.fadeDue = o.now()+uint32(stream.fadeStepMs)
}

// stepMusicFades is ScnVm::StepMusicFades, run from the machine frame hook:
// every ramp step due by now advances the stream volume (capped at 1000
// steps per call, as the native), reaching the target stops a downward fade
// when bit 31 of the target was clear, and one coalesced volume command per
// stream per hook carries the frame's gain to the host.
func (o *State) stepMusicFades(m *runtime.Machine) {
	now := o.now()
	for _, stream := range o.music {
		if stream.fadeStepMs <= 0 {
			continue
		}
		before := stream.volume
		stopped := false
		for steps := 0; stream.fadeStepMs > 0 && now-stream.fadeDue < 0x80000000 && steps < 1000; steps++ {
			stream.fadeDue += uint32(stream.fadeStepMs)
			if stream.fadeOld && stream.status&4 != 0 {
				continue
			}
			stream.volume += stream.fadeDelta
			if stream.fadeOld {
				if stream.volume > 100 {
					stream.volume = 100
					stream.fadeStepMs = 0
				} else if stream.volume < 0 {
					stream.fadeStepMs = 0
					stopped = true
				}
				continue
			}
			reached := stream.volume >= stream.fadeTarget
			if stream.fadeDelta < 0 {
				reached = stream.volume <= stream.fadeTarget
			}
			if reached {
				stream.volume = stream.fadeTarget
				stream.fadeStepMs = 0
				if stream.fadeDelta < 0 && stream.fadeStop {
					stopped = true
				}
			}
		}
		if stopped {
			stream.status = 0
		}
		if stream.volume == before && !stopped {
			continue
		}
		o.m.EmitAudio(runtime.AudioCommand{
			Kind:    runtime.AudioSetVolume,
			Role:    runtime.AudioRoleBGM,
			Group:   groupBGM,
			Name:    stream.name,
			Channel: stream.channel,
			Handle:  stream.handle,
			Volume:  stream.volume,
			Loop:    stream.looping,
		})
		if stopped {
			o.m.EmitAudio(runtime.AudioCommand{
				Kind:    runtime.AudioStop,
				Role:    runtime.AudioRoleBGM,
				Group:   groupBGM,
				Name:    stream.name,
				Channel: stream.channel,
				Handle:  stream.handle,
			})
		}
	}
}

// setMusicLoop is 06EF s, start ms, loop ms, loop count (-1 leaves a field):
// compressed streams only.
func (o *State) setMusicLoop(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	start, err := arg(m, task, instruction, 1)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	loop, err := arg(m, task, instruction, 2)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	count, err := arg(m, task, instruction, 3)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil || !stream.compressed {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: music handle %d is not a compressed stream", handle)
	}
	if start != -1 {
		stream.startMs = int(start)
	}
	if loop != -1 {
		stream.loopMs = int(loop)
	}
	if count != -1 {
		stream.loopCount = int(count)
	}
	return runtime.StatusOK, nil
}

// getMusicLength is 06F0 s, v: the whole stream in ms, compressed only.
func (o *State) getMusicLength(m *runtime.Machine, task *vm.Task, instruction *vm.Instruction) (runtime.Status, error) {
	handle, err := arg(m, task, instruction, 0)
	if err != nil {
		return runtime.StatusScriptError, err
	}
	stream := o.music[int(handle)]
	if stream == nil || !stream.compressed {
		return runtime.StatusScriptError, fmt.Errorf("mediaops: music handle %d is not a compressed stream", handle)
	}
	if err := storeArg(m, task, instruction, 1, int32(stream.lengthMs)); err != nil {
		return runtime.StatusScriptError, err
	}
	return runtime.StatusOK, nil
}
