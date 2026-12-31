package engine

import (
	"math"
	"os"

	"github.com/jfreymuth/oggvorbis"
)

// beginVoicePlayback derives mouth animation levels from the original, unscaled
// PCM, using the same 4096-sample window as the reference mixer. Only the
// envelope is retained for playback; the Flutter host remains the audio output.
func (r *Runtime) beginVoicePlayback(path string) {
	r.clearVoicePlayback()
		r.voicePath = path
	r.voicePlaying = true
	r.voiceEnvelope, r.voiceBlockTicks = vorbisEnvelope(path)
}

func vorbisEnvelope(path string) ([]uint32, float64) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0
	}
	defer file.Close()
	reader, err := oggvorbis.NewReader(file)
	if err != nil || reader.Channels() <= 0 || reader.Channels() > 8 || reader.SampleRate() <= 0 {
		return nil, 0
	}
	const block = 4096
	buffer := make([]float32, block*reader.Channels())
	levels := make([]uint32, 0, 64)
	for len(levels) < 8192 {
		offset := 0
		for offset < len(buffer) {
			n, readErr := reader.Read(buffer[offset:])
			offset += n
			if readErr != nil || n == 0 {
				break
			}
		}
		if offset == 0 {
			break
		}
		var sum float64
		for _, sample := range buffer[:offset] {
			sum += math.Abs(float64(sample))
		}
		levels = append(levels, uint32(min(sum/float64(offset)*32768, 32768)))
		if offset < len(buffer) {
			break
		}
	}
	return levels, float64(block*TicksPerSecond)/float64(reader.SampleRate())
}

func (r *Runtime) clearVoicePlayback() {
	r.voicePlaying = false
	r.voicePath = ""
	r.voiceTicks = 0
	r.voiceEnvelope = nil
	r.voiceBlockTicks = 0
}

func (r *Runtime) voiceSample() (uint64, uint32) {
	if !r.voicePlaying || r.voiceBlockTicks <= 0 {
		return r.voiceTicks/9+1, 0
	}
	index := int(float64(r.voiceTicks)/r.voiceBlockTicks)
	if index >= len(r.voiceEnvelope) {
		// A decoder may finish without a host callback. The source duration is
		// a sufficient fallback for a voice-gated VM wait.
		r.clearVoicePlayback()
		return 0, 0
	}
	return uint64(index)+1, r.voiceEnvelope[index]
}

func (r *Runtime) NotifyAudioInstanceCompleted(file string, voice bool, channel, serial uint32) {
	if voice {
		if r.voicePlaying && (serial == 0 || serial == r.voiceSerial) && (file == "" || file == r.voicePath) {
			r.clearVoicePlayback()
		}
		return
	}
	if r.Phase.Music != nil && channel == musicChannel && (serial == 0 || serial == r.musicSerial) && file == r.musicPath {
		r.musicPath = ""
		m := r.Phase.Music
		if m.Playing {
			if track,ok := m.Advance(); ok {
				r.playMenuTrack(track)
			}
		}
	}
}
