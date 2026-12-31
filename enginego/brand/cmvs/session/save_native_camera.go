// 原版相机快照 v1/v2/v3：保存时按模式冻结目标或补间起点，读取时恢复浮点词表。
package session

import (
	"encoding/binary"
	"fmt"
	"math"
)

func nativeWords(words ...uint32) []byte {
	out := make([]byte, 0, len(words)*4)
	for _, word := range words {
		out = binary.LittleEndian.AppendUint32(out, word)
	}
	return out
}

func nativeCameraRecord(c cameraState, version uint16) []byte {
	w := c.words
	out := binary.LittleEndian.AppendUint16(nil, version)
	switch version {
	case 1:
		if w[21] != 0 {
			copy(w[1:4], w[23:26])
		}
		return append(out, nativeWords(w[:15]...)...)
	case 2:
		camStopMove(&c, true)
		out = append(out, nativeWords(w[37:39]...)...)
		return append(out, nativeWords(c.words[:17]...)...)
	}
	out = append(out, nativeWords(w[37:40]...)...)
	switch w[39] {
	case 0:
		camStopMove(&c, true)
		out = append(out, nativeWords(c.words[:15]...)...)
	case 1:
		var motion [16]uint32
		if w[21] != 0 {
			copy(motion[:], w[21:37])
			motion[0], motion[15] = 1, 0
			copy(w[1:4], w[30:33])
			for i := 0; i < 3; i++ {
				if w[22]&(uint32(1)<<uint(31-i)) != 0 {
					w[12+i] = w[33+i]
				}
			}
		}
		out = append(out, nativeWords(w[:15]...)...)
		out = append(out, nativeWords(motion[:]...)...)
	}
	return append(out, nativeWords(w[15:19]...)...)
}

func restoreNativeCamera(record []byte) (cameraState, error) {
	c := camDefaultCamera()
	if len(record) < 2 || len(record)%4 != 2 {
		return c, fmt.Errorf("cmvs: invalid native camera record")
	}
	words := make([]uint32, (len(record)-2)/4)
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(record[2+i*4:])
	}
	switch binary.LittleEndian.Uint16(record) {
	case 1:
		if len(words) != 15 {
			return c, fmt.Errorf("cmvs: invalid camera v1 size")
		}
		copy(c.words[:15], words)
		c.words[16] = math.Float32bits(307)
	case 2:
		if len(words) != 19 {
			return c, fmt.Errorf("cmvs: invalid camera v2 size")
		}
		copy(c.words[37:39], words[:2])
		copy(c.words[:17], words[2:])
	case 3:
		if len(words) < 3 {
			return c, fmt.Errorf("cmvs: truncated camera v3")
		}
		copy(c.words[37:40], words[:3])
		body := 0
		switch words[2] {
		case 0:
			body = 15
		case 1:
			body = 31
		}
		if len(words) != body+7 {
			return c, fmt.Errorf("cmvs: invalid camera v3 size")
		}
		if body != 0 {
			copy(c.words[:15], words[3:18])
			if body == 31 {
				copy(c.words[21:37], words[18:34])
			}
		}
		copy(c.words[15:19], words[3+body:])
	default:
		return c, fmt.Errorf("cmvs: unsupported camera record version")
	}
	for i := range c.floats {
		c.floats[i] = math.Float32frombits(c.words[i])
	}
	return c, nil
}

func nativeViewRecord(view camDeviceView, legacy bool) []byte {
	out := []byte{2, 0}
	if legacy {
		out[0] = 1
	} else {
		out = append(out, nativeWords(view.SnapshotMode)...)
	}
	return append(out, nativeWords(view.Words[:]...)...)
}

func restoreNativeView(record []byte) (camDeviceView, error) {
	view := camNewDeviceView(0)
	if len(record) < 2 {
		return view, fmt.Errorf("cmvs: truncated native view")
	}
	offset := 2
	switch binary.LittleEndian.Uint16(record) {
	case 1:
	case 2:
		if len(record) < 6 {
			return view, fmt.Errorf("cmvs: truncated native view mode")
		}
		view.SnapshotMode = binary.LittleEndian.Uint32(record[2:])
		offset = 6
	default:
		return view, fmt.Errorf("cmvs: unsupported view version")
	}
	if len(record) != offset+28 {
		return view, fmt.Errorf("cmvs: invalid native view size")
	}
	for i := range view.Words {
		view.Words[i] = binary.LittleEndian.Uint32(record[offset+i*4:])
	}
	return view, nil
}
