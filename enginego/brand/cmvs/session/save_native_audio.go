// 保存原始资源名和脚本参数。恢复时重新物化文件，避免把 Android 缓存路径写进原生存档。
package session

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/cmvs/format"
	"kizuna/enginego/core"
)

type nativeSE struct {
	name       []byte
	volume     int32
	loop, flag bool
	serial     uint32
}

func (s *Session) captureNativeSE(ch uint32, name []byte, volume int32, loop bool, flag bool) {
	if ch >= uint32(len(s.nativeSE)) {
		return
	}
	s.nativeSE[ch] = nativeSE{name: append([]byte(nil), name...), volume: volume, loop: loop, flag: flag, serial: s.audioSerial}
}

func (s *Session) nativeCMVSAudioRecord() []byte {
	record := make([]byte, 6*52)
	for i, c := range s.nativeSE[:6] {
		if len(c.name) == 0 {
			continue
		}
		body := record[i*52 : (i+1)*52]
		copy(body[:31], c.name)
		copy(body[32:], nativeWords(nativeBool(c.loop), uint32(c.volume), 256, 0, nativeBool(c.flag)))
	}
	return record
}

func decodeNativeCMVSAudio(record []byte) ([48]nativeSE, error) {
	var channels [48]nativeSE
	if len(record) != 6*52 {
		return channels, fmt.Errorf("cmvs: invalid SE channel record size")
	}
	for i := 0; i < 6; i++ {
		body := record[i*52 : (i+1)*52]
		end := bytes.IndexByte(body[:32], 0)
		if end < 0 {
			return channels, fmt.Errorf("cmvs: unterminated saved SE name")
		}
		if end == 0 {
			continue
		}
		w := func(at int) uint32 { return binary.LittleEndian.Uint32(body[at:]) }
		if w(40) != 256 || w(44) != 0 {
			return channels, fmt.Errorf("cmvs: unsupported saved SE gain or pan")
		}
		channels[i] = nativeSE{name: body[:end], loop: w(32) != 0, volume: int32(w(36)), flag: w(48) != 0}
	}
	return channels, nil
}

func decodeCVNSAudio(data []byte) ([2][]byte, [48]nativeSE, error) {
	var names [2][]byte
	var channels [48]nativeSE
	r := format.NewReader(data)
	name := func() ([]byte, error) {
		n, err := r.U32()
		if err != nil {
			return nil, err
		}
		if n >= 64 {
			return nil, fmt.Errorf("cmvs: saved CVNS audio name exceeds 63 bytes")
		}
		return r.Take(int(n))
	}
	for i := range names {
		v, err := name()
		if err != nil {
			return names, channels, err
		}
		names[i] = v
	}
	if _, err := r.U32(); err != nil {
		return names, channels, err
	}
	for i := 0; i < 52; i++ {
		state, err := r.Take(1)
		if err != nil {
			return names, channels, err
		}
		if state[0] == 1 {
			file, err := name()
			if err != nil {
				return names, channels, err
			}
			raw, err := r.Take(6)
			if err != nil {
				return names, channels, err
			}
			if i < 48 {
				channels[i] = nativeSE{name: file, loop: raw[0] != 0, volume: int32(binary.LittleEndian.Uint32(raw[1:])), flag: raw[5] != 0}
			}
		} else if state[0] != 0 {
			return names, channels, fmt.Errorf("cmvs: invalid saved CVNS SE presence flag")
		}
		if i < 48 {
			if _, err := r.Take(8); err != nil {
				return names, channels, err
			}
		}
	}
	if tail := len(data) - r.At; tail != 0 && tail != 16 {
		return names, channels, fmt.Errorf("cmvs: invalid saved CVNS audio tail")
	}
	return names, channels, nil
}

func (s *Session) prepareNativeAudio(names [2][]byte, channels [48]nativeSE) ([]core.AudioEvent, error) {
	events := []core.AudioEvent{{Kind: auStopAll}}
	if len(names[0]) > 0 && s.settings.bgmOn {
		gain := s.effectiveGain256(s.settings.bgm, 0)
		if s.family == format.SaveFamilyCVNS {
			gain = s.cvnsGainPercent(volPctMul(s.settings.cvnsVol[0], s.settings.cvnsVol[1]), 0)
		}
		path, _, found, err := s.startAudio(strMusic, names[0], core.AudioEvent{}, true)
		if err != nil {
			return nil, err
		}
		if found {
			events = append(events, core.AudioEvent{Kind: auBGM, Path: path, Loop: true, Volume: gain})
		}
	}
	for i, ch := range channels {
		if len(ch.name) == 0 || !ch.loop || !ch.flag {
			continue
		}
		gain := s.effectiveGain256(s.settings.se, ch.volume)
		if s.family == format.SaveFamilyCVNS {
			gain = s.cvnsGainPercent(volPctMul(s.settings.cvnsVol[0], s.settings.cvnsVol[2]), ch.volume)
		}
		path, _, found, err := s.startAudio(strSE, ch.name, core.AudioEvent{}, true)
		if err != nil {
			return nil, err
		}
		if found {
			events = append(events, core.AudioEvent{Kind: auSE, Path: path, Loop: true, Volume: gain, Channel: uint32(i)})
		}
	}
	return events, nil
}

func (s *Session) installNativeAudio(names [2][]byte, channels [48]nativeSE, events []core.AudioEvent) {
	s.bgmNames = names
	s.bgmName = decodeText(names[0])
	s.nativeSE = channels
	s.sePlaying = [48]bool{}
	for _, event := range events {
		if event.Kind == auBGM || event.Kind == auSE {
			s.audioSerial++
			event.Serial = s.audioSerial
		}
		if event.Kind == auSE {
			s.nativeSE[event.Channel].serial = event.Serial
			s.sePlaying[event.Channel] = true
			s.seStartedAt[event.Channel] = s.clockMS
		}
		s.pushAudio(event)
	}
}
