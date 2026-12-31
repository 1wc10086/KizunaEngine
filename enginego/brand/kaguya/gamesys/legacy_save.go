package gamesys

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"

	"kizuna/enginego/core"
)

// WFL1 的普通档与快速档共用同一个警告头。文件里没有产品号、
// 档位号和标题，作品匹配依靠 value.tbl 的名字及编号逐一验证。
type legacySnapshot struct {
	state [8]int32
	dateTail [2]byte
	actorTail [3][5]int32
	soundTail [2]byte
	visualTail [496]byte
	reserved [2]int32
}

func legacyLog(log []byte) []byte {
	out := make([]byte, len(log)/recordSize*32)
	for p := 0; p < len(out); p += 32 {
		copy(out[p:p+32], log[:32])
		log = log[recordSize:]
	}
	return out
}

func (b *nativeStream) legacySnapshot(v *nativeSave) {
	meta := &v.legacy
	b.raw(v.date[:])
	b.raw(meta.dateTail[:])
	b.words(meta.state[:])
	b.str(&v.script)
	var bg, fg string
	var actors [3]saveLayer
	for _, l := range v.layers {
		switch l.name {
		case "adv_back":
			bg = l.image
		case "adv_event":
			fg = l.image
		case "adv_sp1","adv_sp2","adv_sp3":
			actors[int(l.name[6]-'1')] = l
		}
	}
	b.str(&bg)
	b.str(&fg)
	b.str(&v.mask)
	b.str(&v.music)
	b.number(&v.musicMode)
	for i := range v.loops {
		b.str(&v.loops[i])
	}
	b.raw(meta.soundTail[:])
	if !b.writing {
		v.layers = append(v.layers, layerRecord(0, "adv_back", bg, 0, 0, 10, 0))
	}
	for i, l := range actors {
		face := ""
		if len(l.children) > 0 {
			face = l.children[0].image
		}
		b.str(&l.image)
		b.str(&face)
		var fields [4]int32
		fields[0] = int32(math.Float32frombits(uint32(l.fields[7])))
		fields[1] = int32(math.Float32frombits(uint32(l.fields[8])))
		fields[2], fields[3] = l.fields[11], l.fields[1]
		b.words(fields[:])
		if v.product != "old-train" && v.product != "old-kiriya" {
			b.words(meta.actorTail[i][:])
		}
		if !b.writing {
			layer := layerRecord(2, "adv_sp"+strconv.Itoa(i+1), l.image, int(fields[0]), int(fields[1]), int(fields[2]), uint32(fields[3]))
			if face != "" {
				layer.children = []saveLayer{{image: face}}
			}
			v.layers = append(v.layers, layer)
		}
	}
	if !b.writing && fg != "" {
		v.layers = append(v.layers, layerRecord(1, "adv_event", fg, 0, 0, 300, 0))
	}
	// 特效槽中包含与剧情无关的保留字段，原档载入后原样写回。
	b.raw(meta.visualTail[:])
	b.scripts(&v.scenarios)
	n := b.count(len(v.names), len(v.locals), 5)
	if !b.writing {
		v.names = make([]string, n)
	}
	for i := range n {
		b.str(&v.names[i])
		id := int32(i)
		b.number(&id)
		if id != int32(i) {
			b.err = errNativeData
			return
		}
	}
	b.words(v.locals[:])
	n = b.count(len(v.stack), 1024, 5)
	if !b.writing {
		v.stack = make([]scriptCall, n)
	}
	for i := range n {
		f := &v.stack[i]
		name := strings.TrimSuffix(f.script, ".scr")
		b.str(&name)
		if !b.writing {
			f.script = name+".scr"
		}
		b.number(&f.offset)
	}
	b.words(meta.reserved[:])
	n = b.count(len(v.log)/recordSize, maxSaveSize/recordSize, 32)
	if b.writing {
		b.raw(legacyLog(v.log))
	} else {
		v.log = make([]byte, n*recordSize)
		for i := range n {
			b.raw(v.log[i*recordSize:i*recordSize+32])
		}
		v.status[0] = meta.state[0]
		if meta.state[4] != 0 {
			v.status[0] = meta.state[2]
		}
	}
}

func (s *Session) setLegacyCheckpoint(v *nativeSave) {
	if s.slotMeta != nil {
		v.legacy = s.slotMeta.legacy
	} else {
		for at := len(v.legacy.visualTail)-12; at >= 0 && at > len(v.legacy.visualTail)-12-9*39; at -= 39 {
			binary.LittleEndian.PutUint32(v.legacy.visualTail[at:], 300)
		}
	}
	state := &v.legacy.state
	state[0], state[2], state[4] = int32(s.pc-scriptHeader), v.status[0], 1
	if s.step == core.StepAwaitChoice {
		// 原档的 current 指向 0B，previous 指向选项前的最后一条台词。
		state[0] = int32(s.pc-scriptHeader-4)
		if s.lastLinePC >= scriptHeader && s.lastLinePC < s.resumePC && s.code[s.lastLinePC] == 0x13 {
			state[2] = int32(s.lastLinePC-scriptHeader)
		}
	}
	if s.choosingRoute {
		state[0], state[2], state[4] = v.status[0], 0, 0
	}
}

func (s *Session) recordLegacyChoice(offset int32) {
	var row [recordSize]byte
	binary.LittleEndian.PutUint32(row[:], 1)
	binary.LittleEndian.PutUint32(row[4:], ^uint32(0))
	binary.LittleEndian.PutUint32(row[8:], uint32(offset))
	binary.LittleEndian.PutUint32(row[12:], 1)
	s.messageLog = append(s.messageLog, row[:]...)
	s.logDirty = true
}
