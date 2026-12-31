package session

import (
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"kizuna/enginego/brand/shiinario/mediaops"
	"kizuna/enginego/brand/shiinario/runtime"
	"kizuna/enginego/core"
)

const savedMediaFolder = ".kizuna-media"

type slotMedia struct {
	VM runtime.MediaSnapshot
	Script mediaops.Snapshot
	Audio map[int]savedAudioTrack
	Movies []savedMovie
	MovieVolumes map[int]int
}

type savedAudioTrack struct {
	Name []byte // The script's byte string is CP932 and can be invalid UTF-8.
	CacheKey string
	Role runtime.AudioRole
	Channel, Group, PositionMS uint32
	Gain float64
	Playing, Loop, Paused bool
}

type savedMovie struct {
	Handle int
	PositionMS, Loops uint32
	Surface, Paused, Loop bool
}

func (s *Session) captureMedia(audio []core.AudioPosition, movies []core.PlaybackMoviePosition) (*slotMedia, error) {
	for _, movie := range movies {
		s.updateMovieProgress(movie.Serial, movie.PositionMS, movie.Loops)
	}
	positions := make(map[uint32]core.AudioPosition, len(audio))
	for _, item := range audio {
		positions[item.Channel] = item
	}
	out := &slotMedia{
		VM: s.machine.SnapshotMedia(), Script: s.mediaOps.Snapshot(),
		Audio: make(map[int]savedAudioTrack, len(s.audioTracks)),
		MovieVolumes: maps.Clone(s.movieVolumes),
	}
	now := s.Milliseconds()
	for handle, track := range s.audioTracks {
		event := track.event
		position := track.position(now)
		if sample, ok := positions[event.Channel]; ok && sample.Serial == event.Serial && event.Serial != 0 {
			position = sample.PositionMS
		}
		key := ""
		if s.media != nil && filepath.Dir(track.path) == s.media.dir ||
			isMemoryMedia(track.name) && filepath.Dir(track.path) == filepath.Join(s.setup.SaveFolder, savedMediaFolder) {
			key = filepath.Base(track.path)
			if !validSavedMediaKey(key) {
				key = ""
			}
		}
		// SCN may free the source block immediately after opening a buffer.
		// Store that decoder input beside the save, independent of app cache.
		if key != "" && isMemoryMedia(track.name) {
			if err := s.keepMemoryMedia(track.path, key); err != nil {
				return nil, err
			}
		}
		out.Audio[handle] = savedAudioTrack{
			Name: []byte(track.name), CacheKey: key, Role: track.role,
			Channel: event.Channel, Group: event.Group, PositionMS: position,
			Gain: event.Volume, Playing: track.playing && out.VM.Audio[handle].Playing,
			Loop: event.Loop, Paused: event.Paused,
		}
	}
	capture := func(cycle *movieCycle, surface bool) {
		if !cycle.open {
			return
		}
		position := cycle.start
		if cycle.progressKnown {
			position = cycle.position
		}
		out.Movies = append(out.Movies, savedMovie{
			Handle: cycle.handle, PositionMS: position, Loops: cycle.loops,
			Surface: surface, Paused: cycle.paused, Loop: cycle.loop,
		})
	}
	capture(&s.movie, false)
	for _, handle := range slices.Sorted(maps.Keys(s.surfaceMovies)) {
		capture(s.surfaceMovies[handle], true)
	}
	return out, nil
}

func isMemoryMedia(name string) bool {
	return strings.HasPrefix(name, "memory/se-") || strings.HasPrefix(name, "memory/music-")
}

func validSavedMediaKey(key string) bool {
	ext := filepath.Ext(key)
	if len(key)-len(ext) != 32 || !safeMediaExtension(ext) {
		return false
	}
	_, err := hex.DecodeString(key[:32])
	return err == nil
}

func (s *Session) keepMemoryMedia(source, key string) error {
	file, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("shiinario: save memory audio: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	name := filepath.Join(savedMediaFolder, key)
	if path, ok := s.savePath(name); ok {
		if prev, err := os.Stat(path); err == nil && prev.Size() == info.Size() {
			return nil
		}
	}
	return s.writeSaveFile(name, func(dst *os.File) error {
		_, err := io.Copy(dst, file)
		return err
	})
}

func (s *Session) savedAudioPath(name, key string) string {
	if validSavedMediaKey(key) {
		if isMemoryMedia(name) {
			if path, ok := s.savePath(filepath.Join(savedMediaFolder, key)); ok {
				if _, err := os.Stat(path); err == nil {
					return path
				}
			}
		}
		if s.media != nil {
			path := filepath.Join(s.media.dir, key)
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
	}
	if asset, ok := s.machine.ReadScriptFile(name); ok {
		return s.audioFile(name, asset)
	}
	return ""
}

func (s *Session) restoreMedia(saved *slotMedia) {
	// Every load replaces the mixer timeline, including legacy saves with no
	// media section. Serial numbers never rewind to a previous decoder.
	s.audio = s.audio[:0]
	s.appendAudio(core.AudioEvent{Kind: kzAudioStopAll})
	clear(s.audioTracks)
	clear(s.audioChannelHandle)
	clear(s.moviePaths)
	clear(s.movieVolumes)
	clear(s.surfaceMovies)
	s.movie = movieCycle{handle: -1}
	if saved == nil {
		s.machine.RestoreMedia(nil)
		s.mediaOps.Restore(nil)
		return
	}
	s.machine.RestoreMedia(&saved.VM)
	s.mediaOps.Restore(&saved.Script)
	maps.Copy(s.movieVolumes, saved.MovieVolumes)
	for _, handle := range slices.Sorted(maps.Keys(saved.Audio)) {
		item := saved.Audio[handle]
		name := string(item.Name)
		track := &audioTrack{
			name: name, role: item.Role, playing: item.Playing, anchor: s.Milliseconds(),
			event: core.AudioEvent{
				Kind: audioRoleKind(item.Role), Channel: item.Channel, Group: item.Group,
				StartMS: item.PositionMS, Volume: item.Gain, Loop: item.Loop, Paused: item.Paused,
			},
		}
		s.audioTracks[handle] = track
		// Stopped file-backed buffers can be materialized lazily when played.
		if item.Playing || isMemoryMedia(name) {
			track.path = s.savedAudioPath(name, item.CacheKey)
		}
		if !item.Playing {
			continue
		}
		if track.path == "" || track.event.Kind == ^uint32(0) {
			track.playing = false
			s.machine.NotifyAudioCompleted(handle)
			continue
		}
		track.event.Path, track.event.Serial = track.path, nextAudioSerial()
		s.audioChannelHandle[item.Channel] = handle
		s.appendAudio(track.event)
	}
	for _, item := range saved.Movies {
		name := string(saved.VM.Movies[item.Handle].Name)
		path := s.moviePath(name, nil)
		if path == "" {
			s.machine.NotifyMovieDone(item.Handle)
			continue
		}
		s.moviePaths[item.Handle] = path
		cycle := &s.movie
		if item.Surface {
			if s.surfaceMovies == nil {
				s.surfaceMovies = make(map[int]*movieCycle)
			}
			cycle = &movieCycle{}
			s.surfaceMovies[item.Handle] = cycle
		}
		s.movieSequence++
		cycle.begin(s.movieSequence, item.Handle, path, int(item.PositionMS), item.Loop, item.Paused)
		cycle.position, cycle.loops, cycle.loopsBase, cycle.progressKnown = item.PositionMS, item.Loops, item.Loops, true
	}
}
