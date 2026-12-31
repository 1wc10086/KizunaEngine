package vm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

const referenceSaveMagic = "SENARSAV"

type referenceReader struct {
	data []byte
	err error
}

func (r *referenceReader) bytes(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.data) {
		r.err = fmt.Errorf("truncated SENARSAV field")
		return nil
	}
	value := r.data[:n]
	r.data = r.data[n:]
	return value
}

func (r *referenceReader) word() uint32 {
	if b := r.bytes(4); len(b) == 4 {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *referenceReader) int() int32 { return int32(r.word()) }

func (r *referenceReader) long() int64 {
	if b := r.bytes(8); len(b) == 8 {
		return int64(binary.LittleEndian.Uint64(b))
	}
	return 0
}

func (r *referenceReader) float() float32 {
	x := math.Float32frombits(r.word())
	if x != x || math.IsInf(float64(x), 0) {
		r.err = fmt.Errorf("invalid SENARSAV float")
		return 0
	}
	return x
}

func (r *referenceReader) byte() byte {
	if b := r.bytes(1); len(b) == 1 {
		return b[0]
	}
	return 0
}

func (r *referenceReader) count(limit int) int {
	n := r.word()
	if uint64(n) > uint64(limit) {
		r.err = fmt.Errorf("SENARSAV count %d exceeds %d", n, limit)
		return 0
	}
	return int(n)
}

func (r *referenceReader) blob(limit int) []byte { return r.bytes(r.count(limit)) }
func (r *referenceReader) text(limit int) string { return string(r.blob(limit)) }

func (r *referenceReader) words(limit int) []int32 {
	n := r.count(limit)
	b := r.bytes(n*4)
	if len(b) == 0 {
		return nil
	}
	out := make([]int32, n)
	for i := range out {
		out[i] = int32(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}

func (r *referenceReader) pcs() []uint32 {
	words := r.words(defaultStackLimit)
	out := make([]uint32, len(words))
	for i, word := range words {
		out[i] = uint32(word)
	}
	return out
}

func (r *referenceReader) rect() [4]int32 {
	return [4]int32{r.int(), r.int(), r.int(), r.int()}
}

func (r *referenceReader) surface(width, height int32, data []byte) []byte {
	if width <= 0 || height <= 0 || uint64(width)*uint64(height)*4 != uint64(len(data)) {
		r.err = fmt.Errorf("invalid SENARSAV surface dimensions")
	}
	return data
}

// IsReferenceSave identifies the Rust player's independent portable format.
// Header-wrapped saves put the same stream immediately after the thumbnail.
func IsReferenceSave(data []byte) bool {
	_, ok := referencePayload(data)
	return ok
}

func referencePayload(data []byte) ([]byte, bool) {
	if bytes.HasPrefix(data, []byte(referenceSaveMagic)) {
		return data, true
	}
	if len(data) < 0x224 {
		return nil, false
	}
	w, h := int32(binary.LittleEndian.Uint32(data[0x214:])), int32(binary.LittleEndian.Uint32(data[0x218:]))
	size := int32(binary.LittleEndian.Uint32(data[0x21c:]))
	if w < 0 || h < 0 || size < 0 || size > 8<<20 || int64(size) > int64(len(data)-0x224) ||
		(size != 0 && uint64(w)*uint64(h)*4 != uint64(size)) {
		return nil, false
	}
	payload := data[0x224+int(size):]
	return payload, bytes.HasPrefix(payload, []byte(referenceSaveMagic))
}

// ImportReferenceSave restores the portable Rust-player stream in a fresh VM.
// Decode before publishing any state so a truncated slot leaves gameplay intact.
func ImportReferenceSave(data []byte, a *Assets) (*Machine, Thumbnail, error) {
	payload, ok := referencePayload(data)
	if !ok {
		return nil, Thumbnail{}, fmt.Errorf("missing SENARSAV stream")
	}
	r := referenceReader{data: payload[len(referenceSaveMagic):]}
	v := r.word()
	if v < 1 || v > 17 {
		return nil, Thumbnail{}, fmt.Errorf("unsupported SENARSAV version %d", v)
	}
	m := Boot(a.Script.EntryPC())
	m.Extended, m.Registered = a.Extended, a.Registered
	m.ConfigureFonts(a)
	m.PC, m.CallStack = r.word(), r.pcs()
	copy(m.UserMem, r.words(defaultMemSize))
	copy(m.SystemMem, r.words(defaultMemSize))
	copy(m.TempMem, r.words(defaultMemSize))
	m.MemDatWords = r.words(defaultMemSize)
	history := make([][9]int32, r.count(10000))
	for i := range history {
		for j := range history[i] {
			history[i][j] = r.int()
		}
	}
	m.Text.Args = r.rect()
	m.Text.Base, m.Text.Mode = r.int(), r.int()
	m.Text.Visible = r.byte() != 0
	var thumbnail Thumbnail
	var sources []*Sprite
	if v >= 2 {
		m.ArgumentBase = r.int()
		copy(m.Vars, r.words(defaultVarCount))
		m.Stack, m.ArgumentStack = r.words(defaultStackLimit), r.words(defaultStackLimit)
		m.Text.Initialized = r.byte() != 0
		for i := range m.Text.InitArgs {
			m.Text.InitArgs[i] = r.int()
		}
		m.Text.Color, m.Text.EffectColor, m.Text.ShowWaitMark = r.word(), r.word(), r.byte() != 0
		m.Save.TitleText = r.text(256)
		thumbnail.Width, thumbnail.Height = r.int(), r.int()
		thumbnail.RGBA = r.blob(8<<20)
		if len(thumbnail.RGBA) != 0 {
			r.surface(thumbnail.Width, thumbnail.Height, thumbnail.RGBA)
		}
		sources = m.readReferenceSprites(&r, v)
		m.readReferenceButtons(&r, v)
		if v >= 3 && r.byte() != 0 {
			m.CurrentWait = Wait{Kind: WaitClick}
		}
	}
	if v >= 5 {
		for range r.count(64) {
			slot, name, loop := r.int(), r.text(256), r.byte() != 0
			start, end := r.long(), r.long()
			if slot >= 0 && slot < 2 && name != "" {
				m.setAudioSlot(audioGroupBGM, slot, &AudioSlot{Asset: name, Loop: loop, Volume: 100, LoopSamples: [2]int64{start, end}})
			}
		}
	}
	m.Text.Alpha = 255
	if v >= 7 {
		m.Text.Alpha = r.int()
	}
	frozen := make([][3]string, len(history))
	hasText := make([]bool, len(history))
	if v >= 8 {
		n := r.count(10000)
		if n != len(history) {
			r.err = fmt.Errorf("SENARSAV history count mismatch")
		}
		for i := range min(n, len(history)) {
			hasText[i] = r.byte() != 0
			if hasText[i] {
				for j := range frozen[i] {
					frozen[i][j] = r.text(16384)
				}
			}
		}
	}
	if v >= 9 {
		n := r.count(128)
		if n != len(sources) {
			r.err = fmt.Errorf("SENARSAV filter count mismatch")
		}
		for _, sp := range sources {
			slot := r.int() // Slot is also used to refresh the outgoing copy.
			option := r.word()
			original := r.blob(64<<20)
			sp.FilterOption = option
			if option != 0 && len(original) != 0 {
				sp.FilterBackup = r.surface(sp.Width, sp.Height, original)
			}
			if old, ok := m.Sprites.transitionSources[slot]; ok && old.Generation == sp.Generation {
				m.Sprites.transitionSources[slot] = *sp
			}
		}
	}
	if v >= 10 {
		m.readReferenceTips(&r)
		for range r.count(8) {
			slot, name, flags, stop := r.int(), r.text(256), r.byte(), r.int()
			if slot < 0 || slot >= 8 || flags&^3 != 0 || stop < -1 {
				r.err = fmt.Errorf("invalid SENARSAV BGV lane")
				break
			}
			m.setAudioSlot(audioGroupBGV, slot, &AudioSlot{Asset: name, Volume: 100,
				Loop: flags&1 != 0, Paused: flags&2 != 0, StopPending: stop >= 0, StopAtMS: uint32(max(0, stop))})
		}
	}
	if v >= 11 {
		m.readReferenceActions(&r, v)
	}
	if v >= 13 {
		m.readReferenceChildren(&r)
	}
	var icons [][2]int32
	if v >= 15 {
		icons = m.readReferenceUI(&r)
		if r.word() != 0 {
			m.Strings.cursor = int(r.word())
			m.Strings.slots = make([]string, r.count(65536))
			for i := range m.Strings.slots {
				m.Strings.slots[i] = r.text(1<<20)
			}
		}
	}
	if v >= 16 && r.word() != 0 {
		m.readReferenceCheckpoint(&r)
	}
	if v >= 17 {
		m.Text.ButtonGroup = r.int()
	}
	if r.err != nil {
		return nil, Thumbnail{}, r.err
	}
	if len(r.data) != 0 {
		return nil, Thumbnail{}, fmt.Errorf("unexpected SENARSAV suffix (%d bytes)", len(r.data))
	}
	for _, address := range append(append([]uint32{m.PC}, m.CallStack...), m.Thread.CallStack...) {
		if uint64(address)+4 > uint64(a.Script.Len()) || address < 12 {
			return nil, Thumbnail{}, fmt.Errorf("SENARSAV address 0x%x is outside Script.src", address)
		}
	}
	for i, raw := range history {
		record := HistoryRecord{TextArgs: [4]int32{raw[0], raw[1], raw[2], raw[3]}, PC: uint32(raw[4]), Voice: raw[3]}
		if hasText[i] {
			record.Name, record.VoiceAsset, record.Body = frozen[i][0], frozen[i][1], frozen[i][2]
		} else {
			record.Name, record.Body = m.textResolveDialog(raw[2], a), m.textResolveDialog(raw[1], a)
		}
		if icon := i - (len(history)-len(icons)); icon >= 0 && icon < len(icons) {
			record.FaceIcon, record.Checkpoint = icons[icon][0] != 0, icons[icon][1]
		}
		m.History.Push(record)
	}
	m.Text.LastTextValue, m.Text.Voice = m.Text.Args[1], m.Text.Args[3]
	m.Text.Name, m.Text.Body = m.textResolveDialog(m.Text.Args[2], a), m.textResolveDialog(m.Text.Args[1], a)
	m.textLayout()
	m.Status.PC = m.PC
	if m.CurrentWait.Kind != WaitNone {
		m.Status.Kind = m.CurrentWait.IsClickWaitStatus()
	}
	for key, track := range m.Audio.Slots {
		if int32(key>>32) == audioGroupBGV && track.StopPending {
			track.StopAtMS += m.TimeMS
		}
	}
	m.Save.Armed = true
	return m, thumbnail, nil
}
