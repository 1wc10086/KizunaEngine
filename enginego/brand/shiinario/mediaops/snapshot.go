package mediaops

import (
	"maps"

	"kizuna/enginego/brand/shiinario/render"
)

type Snapshot struct {
	Clock                uint32
	NextSound, NextMusic int
	Sounds               [soundSlots]int
	SoundNames           map[int][]byte
	SoundVolumes         map[int]int
	SoundLoops           map[int]bool
	MusicTable           [musicSlots]int
	Music                map[int]musicSnapshot
	Movies               map[int]movieSnapshot
}

type musicSnapshot struct {
	Name                      []byte
	Channel, Volume, Status    int
	SampleRate, LengthMS       int
	Looping, Played, Compressed bool
	PlayedAt, PausedAt, PausedFor uint32
	StartMS, LoopMS, LoopCount int
	FadeStepMS, FadeDelta, FadeTarget int
	FadeStop, FadeOld bool
	FadeDue uint32
}

type movieSnapshot struct {
	Name                         []byte
	Open, Loop, Target           bool
	LoopCount, Volume            int
	Start, PausedAt              uint32
	Surface, X, Y, Width, Height int
	DirectSurface                int
	WindowRect                   render.Rect
}

func (o *State) Snapshot() Snapshot {
	s := Snapshot{
		Clock: o.now(), NextSound: o.nextSound, NextMusic: o.nextMusic, Sounds: o.sounds,
		SoundNames: make(map[int][]byte, len(o.soundName)),
		SoundVolumes: maps.Clone(o.soundVolume), SoundLoops: maps.Clone(o.soundLoop),
		MusicTable: o.musicTable, Music: make(map[int]musicSnapshot, len(o.music)),
		Movies: make(map[int]movieSnapshot, len(o.movies)),
	}
	for handle, name := range o.soundName {
		s.SoundNames[handle] = []byte(name)
	}
	for handle, m := range o.music {
		s.Music[handle] = musicSnapshot{
			Name: []byte(m.name), Channel: m.channel, Volume: m.volume, Status: m.status,
			SampleRate: m.sampleRate, LengthMS: m.lengthMs, Compressed: m.compressed,
			Looping: m.looping, Played: m.played, PlayedAt: m.playedAt, PausedAt: m.pausedAt,
			PausedFor: m.pausedFor, StartMS: m.startMs, LoopMS: m.loopMs, LoopCount: m.loopCount,
			FadeStepMS: m.fadeStepMs, FadeDelta: m.fadeDelta, FadeTarget: m.fadeTarget,
			FadeStop: m.fadeStop, FadeOld: m.fadeOld, FadeDue: m.fadeDue,
		}
	}
	for handle, m := range o.movies {
		s.Movies[handle] = movieSnapshot{
			Name: []byte(m.name), Open: m.open, Loop: m.loop, Target: m.target,
			LoopCount: m.loopCount, Volume: m.volume, Start: m.start, PausedAt: m.pausedAt,
			Surface: m.surface, X: m.x, Y: m.y, Width: m.width, Height: m.height,
			DirectSurface: m.directSurface, WindowRect: m.windowRect,
		}
	}
	return s
}

func (o *State) Restore(s *Snapshot) {
	if s == nil {
		s = &Snapshot{}
	}
	o.nextSound, o.nextMusic = max(firstSound, s.NextSound), max(firstMusic, s.NextMusic)
	o.sounds, o.musicTable = s.Sounds, s.MusicTable
	clear(o.soundName)
	clear(o.soundVolume)
	clear(o.soundLoop)
	clear(o.music)
	clear(o.movies)
	clear(o.moviePolls)
	for handle, name := range s.SoundNames {
		o.soundName[handle] = string(name)
	}
	maps.Copy(o.soundVolume, s.SoundVolumes)
	maps.Copy(o.soundLoop, s.SoundLoops)
	// Preserve elapsed time and remaining fade delays across process clocks.
	delta := o.now() - s.Clock
	for handle, m := range s.Music {
		o.music[handle] = &musicStream{
			handle: handle, name: string(m.Name), channel: m.Channel, volume: m.Volume, status: m.Status,
			sampleRate: m.SampleRate, lengthMs: m.LengthMS, compressed: m.Compressed,
			looping: m.Looping, played: m.Played, playedAt: m.PlayedAt + delta, pausedAt: m.PausedAt + delta,
			pausedFor: m.PausedFor, startMs: m.StartMS, loopMs: m.LoopMS, loopCount: m.LoopCount,
			fadeStepMs: m.FadeStepMS, fadeDelta: m.FadeDelta, fadeTarget: m.FadeTarget,
			fadeStop: m.FadeStop, fadeOld: m.FadeOld, fadeDue: m.FadeDue + delta,
		}
	}
	for handle, m := range s.Movies {
		o.movies[handle] = &movieState{
			name: string(m.Name), open: m.Open, loop: m.Loop, target: m.Target,
			loopCount: m.LoopCount, volume: m.Volume, start: m.Start + delta, pausedAt: m.PausedAt + delta,
			surface: m.Surface, x: m.X, y: m.Y, width: m.Width, height: m.Height,
			directSurface: m.DirectSurface, windowRect: m.WindowRect,
		}
	}
}
