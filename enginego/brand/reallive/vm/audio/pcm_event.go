package audio

import "math/rand"

// PcmEventMode selects how a PcmEvent walks its entries.
type PcmEventMode int

const (
	// PcmEventLoop plays the entries in order, repeating forever.
	PcmEventLoop PcmEventMode = iota
	// PcmEventRandom picks an entry by weight each time.
	PcmEventRandom
	// PcmEventOneShot plays the entries in order once.
	PcmEventOneShot
)

// PcmEventEntry is one effect in a PCMEVENT list.
type PcmEventEntry struct {
	Name    string
	Weight  int32 // PcmEventRandom only: relative chance
	WaitMin int32
	WaitMax int32
}

// RandomFunc mirrors the engine's random(min, max), inclusive.
type RandomFunc func(min, max int32) int32

// ClipFunc supplies the timing of a decoded sound by name. The host owns
// decoding; a zero Clip means the sound ends immediately.
type ClipFunc func(name string) Clip

// PcmEvent is one PCMEVENT_* list: effects played one after another with
// random pauses between them.
type PcmEvent struct {
	Mode    PcmEventMode
	Entries []PcmEventEntry

	next       int
	channel    int
	hasChannel bool
	due        uint64
	hasDue     bool
	finished   bool
}

// NewPcmEvent builds an event. An empty list is already finished.
func NewPcmEvent(mode PcmEventMode, entries []PcmEventEntry) *PcmEvent {
	return &PcmEvent{
		Mode:     mode,
		Entries:  append([]PcmEventEntry(nil), entries...),
		channel:  -1,
		hasDue:   true,
		finished: len(entries) == 0,
	}
}

// Finished reports whether the event has nothing left to play.
func (e *PcmEvent) Finished() bool { return e.finished }

// Stop ends the event; with stopSound the effect playing now is stopped too.
func (e *PcmEvent) Stop(now uint64, snd *Sound, stopSound bool) {
	if stopSound && e.hasChannel {
		snd.WavStop(e.channel, 0, now)
		e.hasChannel = false
		e.channel = -1
	}
	e.finished = true
}

func (e *PcmEvent) pick(random RandomFunc) int {
	count := len(e.Entries)
	if count == 0 {
		return -1
	}
	switch e.Mode {
	case PcmEventLoop:
		index := e.next % count
		e.next = index + 1
		return index
	case PcmEventOneShot:
		index := e.next
		e.next++
		if index < count {
			return index
		}
		return -1
	default: // PcmEventRandom
		total := int32(0)
		for _, entry := range e.Entries {
			if entry.Weight > 0 {
				total += entry.Weight
			}
		}
		if total <= 0 {
			return int(random(0, int32(count)-1))
		}
		roll := random(0, total-1)
		for i, entry := range e.Entries {
			if entry.Weight > 0 {
				roll -= entry.Weight
			}
			if roll < 0 {
				return i
			}
		}
		return -1
	}
}

// Update is the per-frame step: wait for the current effect to end, pause,
// then emit the next start event. Sounds are never played here.
func (e *PcmEvent) Update(now uint64, snd *Sound, random RandomFunc, clips ClipFunc) {
	if e.finished || snd == nil {
		return
	}
	if random == nil {
		random = defaultRandom
	}
	count := len(e.Entries)

	if e.hasChannel {
		if snd.WavPlaying(e.channel, now) {
			return
		}
		// The effect ended: pause before the next one.
		e.hasChannel = false
		e.channel = -1
		index := 0
		if count > 0 && e.next > 0 {
			index = (e.next - 1) % count
		}
		var entry PcmEventEntry
		if count > 0 {
			entry = e.Entries[index]
		}
		low := entry.WaitMin
		if low < 0 {
			low = 0
		}
		high := entry.WaitMax
		if high < low {
			high = low
		}
		pause := random(low, high)
		if pause < 0 {
			pause = 0
		}
		e.due = now + uint64(pause)
		e.hasDue = true
		if e.Mode == PcmEventOneShot && e.next >= count {
			e.finished = true
		}
		return
	}

	if e.hasDue && now < e.due {
		return
	}
	index := e.pick(random)
	if index < 0 {
		e.finished = true
		return
	}
	if e.Mode == PcmEventRandom {
		// next names the entry just played, for its pause.
		e.next = index + 1
	}
	name := e.Entries[index].Name
	clip := Clip{Path: name}
	if clips != nil {
		clip = clips(name)
		if clip.Path == "" {
			clip.Path = name
		}
	}
	channel, ok := snd.WavPlay(now, name, -1, false, 0, clip)
	if ok {
		e.channel = channel
		e.hasChannel = true
		e.hasDue = false
		return
	}
	// A missing file must not stop the other effects.
	wait := e.Entries[index].WaitMax
	if wait < 0 {
		wait = 0
	}
	e.due = now + uint64(wait)
	e.hasDue = true
}

// UpdateAll runs every event once and drops finished ones.
func UpdateAll(events map[int32]*PcmEvent, now uint64, snd *Sound, random RandomFunc, clips ClipFunc) {
	for id, event := range events {
		event.Update(now, snd, random, clips)
		if event.Finished() {
			delete(events, id)
		}
	}
}

func defaultRandom(min, max int32) int32 {
	if max <= min {
		return min
	}
	return min + int32(rand.Intn(int(int64(max)-int64(min)+1)))
}
