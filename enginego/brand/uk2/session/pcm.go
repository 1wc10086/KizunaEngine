package session

import (
	"encoding/binary"
	"fmt"
	"sync/atomic"

	"kizuna/enginego/brand/uk2/opna"
	"kizuna/enginego/brand/uk2/pmd"
)

const (
	pcmSampleRate = 44100
	pcmFrameBytes = 4 // stereo signed PCM16
	pcmPathPrefix = "kizuna-pcm://"
)

var pcmGeneration atomic.Uint64

func nextPCMPath() string {
	return fmt.Sprintf("%s%d", pcmPathPrefix, pcmGeneration.Add(1))
}

// pcmPlayer is the reference MusicPlayer's resampler. The platform pulls a
// bounded number of frames at a time, so loop commands and fades remain in
// the PMD driver and no temporary PCM file or whole-song buffer is required.
type pcmPlayer struct {
	driver            *pmd.Player
	phase             float64
	previous, current [2]float32
}

func newPCMPlayer(score []byte) *pcmPlayer {
	driver := pmd.New()
	driver.Start(score)
	return &pcmPlayer{driver: driver}
}

func (p *pcmPlayer) read(dst []byte) int {
	frames := min(len(dst)/pcmFrameBytes, pcmSampleRate/4)
	for frame := 0; frame < frames; frame++ {
		p.phase += opna.Rate / pcmSampleRate
		for p.phase >= 1 {
			p.phase--
			p.previous = p.current
			p.current[0], p.current[1] = p.driver.Sample()
		}
		t := float32(p.phase)
		for channel := 0; channel < 2; channel++ {
			sample := p.previous[channel] + (p.current[channel]-p.previous[channel])*t
			value := int16(min(max(sample, -1), 1) * 32767)
			binary.LittleEndian.PutUint16(dst[frame*pcmFrameBytes+channel*2:], uint16(value))
		}
	}
	return frames * pcmFrameBytes
}
