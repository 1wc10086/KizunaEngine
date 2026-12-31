// 原生快照特效记录的重建顺序与 Rust 的场景装载器一致。
package session

import (
	"bytes"
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/cmvs/format"
)

func (s *Session) nativeSaveEffects(scene *sceneState, effects [4][]byte) error {
	if record := effects[0]; len(record) != 0 {
		if len(record) != 56 {
			return fmt.Errorf("cmvs: invalid native quake length")
		}
		word := func(i int) uint32 { return binary.LittleEndian.Uint32(record[16+4*i:]) }
		mode, phase := word(0), uint32(0)
		if mode&0xf00 == 0x100 {
			phase = word(7) & 1
		}
		if word(4) != phase || word(5) > 1 || (mode&0xf00 != 0x200 && word(2) == 0) {
			return fmt.Errorf("cmvs: invalid native quake state")
		}
		scene.Quake = &quakeState{Mode: mode, Amplitude: int32(word(1)), Period: word(2), Count: word(3),
			Paused: word(5) != 0, Elapsed: word(6), Steps: word(7), Offset: [2]int32{int32(word(8)), int32(word(9))}}
	}
	if record := effects[1]; len(record) != 0 {
		if len(record) != 40 {
			return fmt.Errorf("cmvs: invalid native fade length")
		}
		w := func(i int) uint32 { return binary.LittleEndian.Uint32(record[4*i:]) }
		if w(0) != w(5) || w(1) != w(6) || w(2) != w(8) || w(3) != w(7) ||
			w(4) > 1 || w(5) > 1 || (w(4) == 0 && w(8) == 0) {
			return fmt.Errorf("cmvs: invalid native fade state")
		}
		fade := &fadeState{Direction: w(5), Color: w(6), Order: int32(w(7)), Duration: w(8), Elapsed: w(9)}
		if w(4) != 0 {
			fade.finish()
		} else {
			fade.setOpacity()
		}
		scene.Fade = fade
	}
	if record := effects[2]; len(record) != 0 {
		if len(record) < 17 {
			return fmt.Errorf("cmvs: truncated native mask")
		}
		slot := binary.LittleEndian.Uint32(record)
		duration := binary.LittleEndian.Uint32(record[4:])
		width := binary.LittleEndian.Uint32(record[8:])
		put := binary.LittleEndian.Uint32(record[12:])
		end := bytes.IndexByte(record[16:], 0)
		if slot > 255 || scene.Objects[uint8(slot)] == nil || end < 0 || end >= 64 || len(record) != 17+end+0x428 {
			return fmt.Errorf("cmvs: invalid native mask record")
		}
		image, found, err := s.loadImage(record[16 : 16+end])
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("cmvs: native mask source image is missing")
		}
		scene.Mask = &maskState{Put: put != 0, Slot: uint8(slot), Ramp: duration - width,
			Width: width, Mask: image, Name: append([]byte(nil), record[16:16+end]...), active: true, remaining: duration}
	}
	if record := effects[3]; len(record) != 0 {
		if len(record) != 56 {
			return fmt.Errorf("cmvs: invalid native strip wipe length")
		}
		w := func(i int) uint32 { return binary.LittleEndian.Uint32(record[4*i:]) }
		if w(0) != w(6) || w(1) != w(7) || w(2) != w(8) || w(3) != w(12) || w(4) != w(9) {
			return fmt.Errorf("cmvs: native strip wipe header disagrees with object")
		}
		switch w(0) {
		case 0, 2:
			screen := [2]uint32{uint32(s.screenW), uint32(s.screenH)}
			strip := &stripState{Mode: w(0), Color: w(1), Size: w(2), Duration: w(3), Layer: w(4), Screen: screen}
			strip.Elapsed = strip.Duration
			stripFinish(strip)
			scene.Strip = strip
		case 10, 12:
			// 原版装载器释放已完成的揭开条纹。
		default:
			return fmt.Errorf("cmvs: invalid native strip wipe mode")
		}
	}
	return nil
}

func (s *Session) nativeSaveCallbacks(data []byte) ([64]*callbackRec, bool, error) {
	var callbacks [64]*callbackRec
	if len(data) != 1796 {
		return callbacks, false, fmt.Errorf("cmvs: invalid native callback record size")
	}
	for i := range callbacks {
		event := data[4+i*28 : 4+(i+1)*28]
		w := func(n int) uint32 { return binary.LittleEndian.Uint32(event[4*n:]) }
		if w(0) != 0 || w(1) > 3 {
			return callbacks, false, fmt.Errorf("cmvs: saved callback %d has an invalid dispatch state", i)
		}
		if current := s.callbacks[i]; current != nil && current.scriptSlot != 0 {
			callbacks[i] = current
		} else if w(1) == 0 && w(2) != ^uint32(0) {
			callbacks[i] = &callbackRec{target: w(2), params: [3]uint32{w(5), w(4), w(3)}, tick: uint64(w(6)), enabled: true}
		}
	}
	return callbacks, binary.LittleEndian.Uint32(data) != 0, nil
}

// 原版恢复按钮组时重新创建空组，后续脚本再填充列表节点。
func (s *Session) nativeSaveButtons(saved *format.EngineSnapshot, layout format.SnapshotLayout) (*buttonState, error) {
	buttons := newButtonState()
	for key, body := range saved.RawObjects {
		if key.Tag != 0x8c0 && key.Tag != 0x8c8 {
			continue
		}
		if len(body) < 4 || body[1] != 0 {
			return nil, fmt.Errorf("cmvs: invalid native button binding")
		}
		object := int(body[0])
		version := binary.LittleEndian.Uint16(body[2:])
		switch version {
		case 1:
			if layout.TextVersion() != 1 || key.Tag != 0x8c0 || len(body) < 12 {
				return nil, fmt.Errorf("cmvs: invalid v1 button record")
			}
			count := binary.LittleEndian.Uint32(body[8:])
			if count > 4096 || uint64(len(body)) != 12+104*uint64(count) {
				return nil, fmt.Errorf("cmvs: invalid v1 button record size")
			}
		case 2:
			if len(body) < 12 {
				return nil, fmt.Errorf("cmvs: truncated v2 button record")
			}
		default:
			return nil, fmt.Errorf("cmvs: unsupported button version %d", version)
		}
		if key.Tag == 0x8c0 {
			if int(key.Index) >= len(buttons.Groups) {
				return nil, fmt.Errorf("cmvs: invalid button group slot")
			}
			buttons.Groups[key.Index] = &buttonGroup{Object: object, Current: -1, PressTarget: -1}
		} else {
			if int(key.Index) >= len(buttons.Lists) {
				return nil, fmt.Errorf("cmvs: invalid list group slot")
			}
			buttons.Lists[key.Index] = &listGroup{Object: object, Current: -1, PressTarget: -1, Active: true,
				HitArea: [4]int32{0, 0, int32(s.screenW), int32(s.screenH)}}
		}
	}
	return buttons, nil
}
