// CMV 影片由 Go 会话定时并合成。音轨交给通用音频宿主，独立于 BGM 和语音通道。
package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/core"
)

const nativeMovieChannel = 0x100

type nativeMovie struct {
	path        string
	name        []byte
	mode        uint32
	reader      format.CmvFrameReader
	frame       uint32
	pixels      *format.Image
	elapsed     uint64
	audioSerial uint32
	audioDone   bool
	playbackMS  uint32
	object      uint8
	modal       bool
	active      bool
	paused      bool
	current     int
	pending     int
	ranges      [16]movieRange
}

type movieRange struct {
	start, end uint32
	loop       bool
}

func openNativeMovie(path string, initial uint32) (*nativeMovie, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var signature [4]byte
	if _, err := io.ReadFull(f, signature[:]); err != nil {
		return nil, err
	}
	switch string(signature[:]) {
	case "CMV3", "CMV4", "CMV6", "CMV8", "CMV9", "MGV1":
	default:
		return nil, nil
	}
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	info, err := format.ReadMovieIndex(f, uint64(stat.Size()))
	if err != nil {
		return nil, err
	}
	decoder := format.CmvFrameReader{Info: info}
	pixels, err := decoder.Decode(f, initial)
	if err != nil {
		return nil, err
	}
	movie := &nativeMovie{path: path, reader: decoder, frame: initial, pixels: pixels, pending: -1}
	movie.ranges[0] = movieRange{start: initial, end: info.MaxSequence - 1}
	return movie, nil
}

func (m *nativeMovie) decode(frame uint32) error {
	f, err := os.Open(m.path)
	if err != nil {
		return err
	}
	defer f.Close()
	image, err := m.reader.Decode(f, frame)
	if err != nil {
		return err
	}
	m.frame, m.pixels = frame, image
	return nil
}

func (s *Session) startNativeMovieAudio(movie *nativeMovie) error {
	info := movie.reader.Info
	if info.Kind == "MGV1" {
		if info.AudioSize == 0 {
			return fmt.Errorf("cmvs: MGV movie has no Ogg soundtrack")
		}
		f, err := os.Open(movie.path)
		if err != nil {
			return err
		}
		defer f.Close()
		path, err := s.saveMovieSection(f, "mgv-audio.ogg", info.AudioOffset, info.AudioSize)
		if err != nil {
			return err
		}
		s.audioSerial++
		movie.audioSerial = s.audioSerial
		s.pushAudio(core.AudioEvent{Kind: auSE, Path: path, Channel: nativeMovieChannel, Volume: s.effectiveGain256(s.settings.movie, 0), Serial: movie.audioSerial})
		return nil
	}
	if movie.modal && info.AudioFlag == 0 {
		return nil
	}
	entry, found := info.AudioEntry()
	if !found {
		return fmt.Errorf("cmvs: CMV full-screen movie has no Ogg soundtrack")
	}
	if entry.StoredSize > 64<<20 {
		return fmt.Errorf("cmvs: movie soundtrack exceeds 64 MiB")
	}
	f, err := os.Open(movie.path)
	if err != nil {
		return err
	}
	defer f.Close()
	path := filepath.Join(s.mediaDir, fmt.Sprintf("cmv-sound-%d.ogg", s.movieSerial+1))
	audio, err := io.ReadAll(io.NewSectionReader(f, int64(entry.FileOffset(info)), int64(entry.StoredSize)))
	if err != nil {
		return err
	}
	if len(audio) != int(entry.StoredSize) {
		return io.ErrUnexpectedEOF
	}
	if err := writeFileBytes(path, audio); err != nil {
		return err
	}
	s.pushAudio(core.AudioEvent{Kind: auSE, Path: path, Channel: nativeMovieChannel,
		Volume: s.effectiveGain256(s.settings.movie, 0)})
	return nil
}

func (s *Session) stopNativeMovie() {
	if s.nativeMovie != nil {
		s.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: nativeMovieChannel})
		s.nativeMovie = nil
		s.beatDirty()
	}
}

func (s *Session) advanceNativeMovies(delta uint32) error {
	if movie := s.nativeMovie; movie != nil {
		info := movie.reader.Info
		if info.Kind == "MGV1" {
			if movie.audioDone {
				s.stopNativeMovie()
			} else {
				movie.playbackMS += min(delta, ^uint32(0)-movie.playbackMS)
				var target uint32
				if info.Rate < 100 {
					target = movie.playbackMS * info.Rate / 1000 / info.RateTime
				} else {
					target = uint32(float64(info.Rate) / 1000 / float64(info.RateTime) * float64(movie.playbackMS))
				}
				if target >= info.Frames {
					f, err := os.Open(movie.path)
					if err != nil {
						return err
					}
					err = movie.reader.Finish(f)
					f.Close()
					if err != nil {
						return err
					}
					s.stopNativeMovie()
				} else if target > movie.frame {
					if err := movie.decode(target); err != nil {
						return err
					}
					s.beatDirty()
				}
			}
		} else {
			target := movie.steps(delta) + uint64(movie.frame)
			if target >= uint64(info.MaxSequence) || s.pressedAct[actionRight] || s.pressedAct[actionSkipKey] {
				s.stopNativeMovie()
			} else if target != uint64(movie.frame) {
				if err := movie.decode(uint32(target)); err != nil {
					return err
				}
				s.beatDirty()
			}
		}

	}
	for _, movie := range s.nativeScenes {
		if movie == nil || movie.paused || !movie.active {
			continue
		}
		target := movie.frame
		steps := movie.steps(delta)
		if steps > 65536 {
			return fmt.Errorf("cmvs: scene movie frame steps exceed limit")
		}
		for i := uint64(0); i < steps; i++ {
			segment := movie.ranges[movie.current]
			if target < segment.end {
				target++
			} else if movie.pending >= 0 {
				movie.current, movie.pending = movie.pending, -1
				start := movie.ranges[movie.current].start
				if start == ^uint32(0) || start == target {
					target++
				} else {
					target = start
				}
			} else if segment.loop {
				target = segment.start
			} else {
				movie.active, movie.paused = false, true
				break
			}
		}
		if target == movie.frame {
			continue
		}
		if err := s.setNativeSceneFrame(movie, target); err != nil {
			return err
		}
	}
	return nil
}

func (m *nativeMovie) steps(delta uint32) uint64 {
	info := m.reader.Info
	scale := uint64(info.RateTime) * 1000
	m.elapsed += uint64(delta) * uint64(info.Rate)
	steps := m.elapsed / scale
	m.elapsed %= scale
	return steps
}

func (s *Session) setNativeSceneFrame(movie *nativeMovie, frame uint32) error {
	object := s.scene.Objects[movie.object]
	if object == nil || object.MoviePath != movie.path {
		return fmt.Errorf("cmvs: scene movie object was destroyed or replaced")
	}
	if err := movie.decode(frame); err != nil {
		return err
	}
	object.Image = movie.pixels
	s.beatDirty()
	return nil
}

func (s *Session) cmdNativeSceneMovie(c *callCtx) (bool, error) {
	count := 1
	switch c.cmd {
	case 0x308, 0x309:
		count = 5
	case 0x30e:
		count = 6
	}
	args, err := c.args(count)
	if err != nil {
		return false, err
	}
	slot := args[0]
	if slot >= uint32(len(s.nativeScenes)) {
		return false, fmt.Errorf("cmvs: movie slot outside 0..2")
	}
	movie := s.nativeScenes[slot]
	switch c.cmd {
	case 0x308, 0x30e:
		if args[1] > 255 {
			return false, fmt.Errorf("cmvs: scene movie object outside 0..255")
		}
		name, err := c.m.ResolveString(args[2])
		if err != nil {
			return false, err
		}
		path, found, err := s.readMovieFile(name)
		if err != nil {
			return false, err
		}
		if !found {
			return false, fmt.Errorf("cmvs: scene movie %q is missing", decodeText(name))
		}
		next, err := openNativeMovie(path, args[4])
		if err != nil {
			return false, err
		}
		if next == nil {
			return false, fmt.Errorf("cmvs: scene movie %q is outside the supported CMV family", decodeText(name))
		}
		next.object = uint8(args[1])
		next.name = append([]byte(nil), name...)
		for i, other := range s.nativeScenes {
			if other != nil && other.object == next.object && uint32(i) != slot {
				return false, fmt.Errorf("cmvs: scene object is bound to another movie slot")
			}
		}
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		object := newSceneObject()
		object.Image, object.MoviePath = next.pixels, path
		object.Draw = newDrawState()
		object.Draw.Words[4], object.Draw.Words[5] = uint32(next.pixels.W), uint32(next.pixels.H)
		s.scene.Objects[next.object], s.nativeScenes[slot] = object, next
		s.beatDirty()
		return false, nil
	case 0x309:
		if movie != nil && args[1] >= uint32(len(movie.ranges)) {
			return false, fmt.Errorf("cmvs: movie segment outside 0..15")
		}
		if _, err := c.finish(count); err != nil {
			return false, err
		}
		if movie != nil {
			end := args[3]
			if end == ^uint32(0) {
				end = movie.reader.Info.MaxSequence - 1
			}
			key := int(args[1])
			movie.ranges[key] = movieRange{start: args[2], end: end, loop: args[4] != 0}
			if movie.active {
				movie.pending = key
			} else {
				movie.current, movie.pending = key, -1
				movie.active, movie.paused, movie.elapsed = true, false, 0
			}
		}
		return false, nil
	}
	if _, err := c.finish(count); err != nil {
		return false, err
	}
	switch c.cmd {
	case 0x30a:
		s.nativeScenes[slot] = nil
	case 0x30b:
		if movie != nil {
			movie.paused, movie.elapsed = false, 0
		}
	case 0x30c:
		if movie != nil {
			movie.paused = true
		}
	case 0x31a:
		c.set0b(movie != nil && movie.active)
	case 0x31e:
		if movie == nil {
			c.set0(0)
		} else {
			c.set0(movie.frame)
		}
	}
	return false, nil
}

// MGV1 的视频载荷是标准 Ogg Theora。宿主可直接解码该视频流，原封装的音轨独立播放。
func (s *Session) prepareHostMovie(path string) (string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return "", false, err
	}
	if string(magic[:]) != "MGV1" {
		return path, false, nil
	}
	stat, err := f.Stat()
	if err != nil {
		return "", false, err
	}
	movie, err := format.ReadMovieIndex(f, uint64(stat.Size()))
	if err != nil {
		return "", false, err
	}
	name := fmt.Sprintf("mgv-%d", s.movieSerial+1)
	videoPath, err := s.saveMovieSection(f, name+".ogv", movie.VideoOffset, movie.VideoSize)
	if err != nil {
		return "", false, err
	}
	if movie.AudioSize == 0 {
		return videoPath, false, nil
	}
	audioPath, err := s.saveMovieSection(f, name+".ogg", movie.AudioOffset, movie.AudioSize)
	if err != nil {
		return "", false, err
	}
	s.pushAudio(core.AudioEvent{Kind: auSE, Path: audioPath, Channel: nativeMovieChannel,
		Volume: s.effectiveGain256(s.settings.movie, 0)})
	return videoPath, true, nil
}

func (s *Session) saveMovieSection(f *os.File, name string, offset uint64, size uint32) (string, error) {
	out, err := os.CreateTemp(s.mediaDir, "movie-*"+filepath.Ext(name))
	if err != nil {
		return "", err
	}
	path := out.Name()
	if _, err := io.CopyN(out, io.NewSectionReader(f, int64(offset), int64(size)), int64(size)); err != nil {
		out.Close()
		os.Remove(path)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

func (s *Session) stopHostMovie() {
	if s.pendingMovie != nil && s.pendingMovie.splitAudio {
		s.pushAudio(core.AudioEvent{Kind: auStopSE, Channel: nativeMovieChannel})
	}
	s.pendingMovie = nil
}
