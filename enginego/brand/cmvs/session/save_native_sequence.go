// 0x6e0 序列快照采用固定 16 个 96 字节动作记录；读取后当前等待重新计时。
package session

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

func nativeBool(v bool) uint32 {
	if v {
		return 1
	}
	return 0
}

func (q *sequenceState) nativeRecord() []byte {
	out := make([]byte, 2+20+16*96)
	out[0] = 1
	if q == nil {
		return out
	}
	copy(out[2:], nativeWords(nativeBool(q.playing), uint32(len(q.entries)), uint32(q.index), 0, 0))
	for i, e := range q.entries {
		if i >= 16 {
			break
		}
		raw := out[22+i*96 : 22+(i+1)*96]
		put := func(at int, v uint32) { binary.LittleEndian.PutUint32(raw[at:], v) }
		put(76, e.duration)
		switch e.kind {
		case 0:
			put(0, 1)
		case 1:
			put(0, 4)
			put(4, e.vals[0])
			copy(raw[80:], nativeWords(e.vals[1:4]...))
		case 2, 5:
			if e.kind == 2 {
				put(0, 3)
			} else {
				put(0, 5)
			}
			put(8, e.slot)
			copy(raw[12:76], e.name)
		case 3, 4:
			put(0, 3)
			put(4, uint32(e.kind-2))
			put(8, e.slot)
			copy(raw[80:], nativeWords(e.vals...))
		}
	}
	return out
}

func restoreNativeSequence(record []byte) (*sequenceState, error) {
	q := newSequenceState()
	if len(record) == 0 {
		return q, nil
	}
	if len(record) != 2+20+16*96 || record[0] != 1 || record[1] != 0 {
		return nil, fmt.Errorf("cmvs: invalid sequence record")
	}
	count := binary.LittleEndian.Uint32(record[6:])
	index := binary.LittleEndian.Uint32(record[10:])
	if count > 16 || index > count {
		return nil, fmt.Errorf("cmvs: invalid sequence index")
	}
	q.playing = binary.LittleEndian.Uint32(record[2:]) != 0
	q.index = int(index)
	for i := uint32(0); i < count; i++ {
		raw := record[22+i*96 : 22+(i+1)*96]
		get := func(at int) uint32 { return binary.LittleEndian.Uint32(raw[at:]) }
		e := seqEntry{duration: get(76), slot: get(8)}
		switch get(0) {
		case 1:
		case 4:
			e.kind = 1
			e.vals = []uint32{get(4), get(80), get(84), get(88)}
		case 3, 5:
			if get(0) == 3 && (get(4) == 1 || get(4) == 2) {
				e.kind = int(get(4)) + 2
				e.vals = []uint32{get(80), get(84), get(88), get(92)}
			} else if get(4) == 0 {
				e.kind = 2
				if get(0) == 5 {
					e.kind = 5
				}
				end := bytes.IndexByte(raw[12:76], 0)
				if end < 0 {
					return nil, fmt.Errorf("cmvs: invalid sequence image name")
				}
				e.name = append([]byte(nil), raw[12:12+end]...)
			} else {
				return nil, fmt.Errorf("cmvs: unknown sequence subtype")
			}
		default:
			return nil, fmt.Errorf("cmvs: unknown sequence record type")
		}
		q.entries = append(q.entries, e)
	}
	return q, nil
}
