// 0x8e8 保存场景影片的播放段和帧号。读档时先打开影片，再替换存档对象的空白表面。
package session

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/cmvs/format"
)

func (m *nativeMovie) saveRecord(slot int, layout format.SnapshotLayout) ([]byte, error) {
	if len(m.name) >= 64 {
		return nil, fmt.Errorf("cmvs: scene movie name exceeds 63 bytes")
	}
	out := make([]byte, 74)
	out[0] = 4
	copy(out[2:], nativeWords(uint32(slot), uint32(m.object)))
	copy(out[10:74], m.name)
	out = append(out, nativeWords(uint32(m.current), uint32(m.pending), nativeBool(m.active), nativeBool(m.paused))...)
	for _, r := range m.ranges {
		out = append(out, nativeWords(nativeBool(r.loop), r.start, r.end)...)
	}
	out = append(out, nativeWords(m.frame, m.mode, 2, 0)...)
	if layout == format.SnapshotTextV1SceneV1 {
		out[0] = 2
		out = out[:286]
	}
	return out, nil
}

func (s *Session) restoreNativeSceneMovies(saved *format.EngineSnapshot, scene *sceneState, layout format.SnapshotLayout) ([3]*nativeMovie, error) {
	var movies [3]*nativeMovie
	var used [256]bool
	for i := range movies {
		data := saved.RawObjects[format.RawObjectKey{Tag: 0x8e8, Index: uint16(i)}]
		if data == nil {
			continue
		}
		if layout == format.SnapshotTextV1SceneV1 && len(data) == 286 && binary.LittleEndian.Uint16(data) == 2 {
			data = append(append([]byte(nil), data...), nativeWords(0, 2, 0)...)
			data[0] = 4
		}
		if len(data) != 298 || binary.LittleEndian.Uint16(data) != 4 {
			return movies, fmt.Errorf("cmvs: invalid scene movie record")
		}
		word := func(at int) uint32 { return binary.LittleEndian.Uint32(data[at:]) }
		slot, objectSlot := word(2), word(6)
		mode, load, stop := word(286), word(290), word(294)
		allowClock := layout == format.SnapshotTextV1SceneV2 || layout == format.SnapshotTextV2WindowV2
		if slot != uint32(i) || objectSlot > 255 || mode != 0 && !(mode == 15 && allowClock) || (load != 2 && load != 3) || stop != 0 {
			return movies, fmt.Errorf("cmvs: invalid scene movie binding or mode")
		}
		current, pending := word(74), word(78)
		if current >= 16 || (pending != ^uint32(0) && pending >= 16) || word(82) > 1 || word(86) > 1 {
			return movies, fmt.Errorf("cmvs: invalid scene movie playback state")
		}
		object := scene.Objects[uint8(objectSlot)]
		original := saved.Objects[uint8(objectSlot)]
		if used[objectSlot] || object == nil || original == nil || original.Image == nil || original.Image.Surface == nil {
			return movies, fmt.Errorf("cmvs: scene movie requires a unique surface object")
		}
		end := bytes.IndexByte(data[10:74], 0)
		if end <= 0 {
			return movies, fmt.Errorf("cmvs: invalid native scene movie name")
		}
		name := data[10 : 10+end]
		path, found, err := s.readMovieFile(name)
		if err != nil {
			return movies, err
		}
		if !found {
			return movies, fmt.Errorf("cmvs: saved scene movie %q missing", name)
		}
		frame := word(282)
		if mode == 15 {
			frame = 0
		}
		m, err := openNativeMovie(path, frame)
		if err != nil {
			return movies, err
		}
		if m == nil {
			return movies, fmt.Errorf("cmvs: unsupported saved scene movie %q", name)
		}
		m.name = append([]byte(nil), name...)
		m.mode = mode
		m.object = uint8(objectSlot)
		m.current = int(current)
		m.pending = int(int32(pending))
		m.active = word(82) != 0
		m.paused = word(86) != 0
		for j := range m.ranges {
			at := 90 + 12*j
			m.ranges[j] = movieRange{loop: word(at) != 0, start: word(at + 4), end: word(at + 8)}
		}
		object.Image, object.MoviePath = m.pixels, path
		if object.Draw == nil {
			object.Draw = newDrawState()
			object.Draw.setSourceSize(uint32(m.pixels.W), uint32(m.pixels.H))
		}
		movies[i] = m
		used[objectSlot] = true
	}
	return movies, nil
}
