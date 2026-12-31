package vm

import (
	"encoding/binary"
	"fmt"
	"math"
	"unicode/utf8"
)

const referenceExportVersion = 17
const referenceExportLimit = 256 << 20

type referenceWriter struct {
	data []byte
	err error
}

func (w *referenceWriter) raw(b []byte) {
	if w.err != nil {
		return
	}
	if len(b) > referenceExportLimit-len(w.data) {
		w.err = fmt.Errorf("SENARSAV exceeds %d bytes", referenceExportLimit)
		return
	}
	w.data = append(w.data, b...)
}

func (w *referenceWriter) word(v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	w.raw(b[:])
}

func (w *referenceWriter) ints(values ...int32) {
	for _, v := range values {
		w.word(uint32(v))
	}
}

func (w *referenceWriter) long(v int64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(v))
	w.raw(b[:])
}

func (w *referenceWriter) floats(values ...float32) {
	for _, v := range values {
		w.word(math.Float32bits(v))
	}
}

func (w *referenceWriter) byteFlag(enabled bool) { w.raw([]byte{referenceFlag(enabled)}) }
func (w *referenceWriter) flag(enabled bool) { w.word(uint32(referenceFlag(enabled))) }

func referenceFlag(enabled bool) byte {
	if enabled {
		return 1
	}
	return 0
}

func (w *referenceWriter) blob(data []byte) {
	w.word(uint32(len(data)))
	w.raw(data)
}

func (w *referenceWriter) text(s string, limit int) {
	// The reference reader validates UTF-8. A fixed byte limit must never
	// leave half a Japanese character at the end of a slot title.
	if len(s) > limit {
		n := limit
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	w.blob([]byte(s))
}

func (w *referenceWriter) vectorWords(values []int32, limit int) {
	values = values[:min(limit, len(values))]
	w.word(uint32(len(values)))
	w.ints(values...)
}

func (w *referenceWriter) vectorPCs(values []uint32, limit int) {
	values = values[:min(limit, len(values))]
	w.word(uint32(len(values)))
	for _, v := range values {
		w.word(v)
	}
}

// ExportReferenceSave serializes the Rust player's standalone version-17
// payload. The host supplies image pixels because the VM only owns PAL
// positions and script state. The result belongs in save/sena_rs.
func (m *Machine) ExportReferenceSave(title string, thumb Thumbnail,
	pixels func(Sprite) (Thumbnail, bool)) ([]byte, error) {
	w := referenceWriter{data: make([]byte, 0, 1<<20)}
	w.raw([]byte(referenceSaveMagic))
	w.word(referenceExportVersion)
	w.word(m.PC)
	w.vectorPCs(m.CallStack, defaultStackLimit)
	for _, bank := range [][]int32{m.UserMem, m.SystemMem, m.TempMem, m.MemDatWords} {
		w.vectorWords(bank, defaultMemSize)
	}
	history := m.History.records[max(0, len(m.History.records)-10000):]
	w.word(uint32(len(history)))
	for _, record := range history {
		w.ints(record.TextArgs[:]...)
		w.word(record.PC)
		w.ints(0, 0, 0, 0)
	}
	t := &m.Text
	w.ints(t.Args[:]...)
	w.ints(t.Base, t.Mode)
	w.byteFlag(t.Visible)
	w.ints(m.ArgumentBase)
	w.vectorWords(m.Vars, defaultVarCount)
	w.vectorWords(m.Stack, defaultStackLimit)
	w.vectorWords(m.ArgumentStack, defaultStackLimit)
	w.byteFlag(t.Initialized)
	w.ints(t.InitArgs[:]...)
	w.word(t.Color)
	w.word(t.EffectColor)
	w.byteFlag(t.ShowWaitMark)
	w.text(title, 256)
	if !referenceImageValid(thumb, 8<<20) {
		thumb = Thumbnail{}
	}
	w.ints(thumb.Width, thumb.Height)
	w.blob(thumb.RGBA)
	sprites := m.writeReferenceSprites(&w, pixels)
	buttons := m.writeReferenceButtons(&w, pixels)
	w.byteFlag(m.CurrentWait.Kind == WaitClick)
	m.writeReferenceBGM(&w)
	w.ints(t.Alpha)
	w.word(uint32(len(history)))
	for _, record := range history {
		w.byteFlag(true)
		w.text(record.Name, 16384)
		w.text(record.VoiceAsset, 16384)
		w.text(record.Body, 16384)
	}
	w.word(uint32(len(sprites)))
	for _, record := range sprites {
		w.ints(record.slot)
		backup := record.backup
		hasBackup := len(backup) != 0 && len(backup) == len(record.image.RGBA)
		w.word(record.filter)
		if !hasBackup {
			backup = nil
		}
		w.blob(backup)
	}
	m.writeReferenceTips(&w)
	m.writeReferenceBGV(&w)
	m.writeReferenceActions(&w, sprites, buttons)
	m.writeReferenceChildren(&w)
	m.writeReferenceUI(&w, buttons, history)
	w.flag(true)
	w.word(uint32(max(0, m.Strings.cursor)))
	count := min(65536, len(m.Strings.slots))
	w.word(uint32(count))
	for _, str := range m.Strings.slots[:count] {
		w.text(str, 1<<20)
	}
	m.writeReferenceCheckpoint(&w)
	w.ints(t.ButtonGroup)
	if w.err != nil {
		return nil, w.err
	}
	return w.data, nil
}

func (m *Machine) referenceAudio(group int32, count int) []int32 {
	slots := make([]int32, 0, count)
	for slot := range int32(count) {
		if track := m.audioSlot(group, slot); track != nil && track.Asset != "" {
			slots = append(slots, slot)
		}
	}
	return slots
}

func (m *Machine) writeReferenceBGM(w *referenceWriter) {
	slots := m.referenceAudio(audioGroupBGM, 2)
	w.word(uint32(len(slots)))
	for _, slot := range slots {
		track := m.audioSlot(audioGroupBGM, slot)
		w.ints(slot)
		w.text(track.Asset, 256)
		w.byteFlag(track.Loop)
		start, end := track.LoopSamples[0], track.LoopSamples[1]
		if end <= start {
			start, end = -1, -1
		}
		w.long(start)
		w.long(end)
	}
}

func (m *Machine) writeReferenceBGV(w *referenceWriter) {
	slots := m.referenceAudio(audioGroupBGV, 8)
	w.word(uint32(len(slots)))
	for _, slot := range slots {
		track := m.audioSlot(audioGroupBGV, slot)
		w.ints(slot)
		w.text(track.Asset, 256)
		w.raw([]byte{referenceFlag(track.Loop) | referenceFlag(track.Paused)<<1})
		stop := int32(-1)
		if track.StopPending {
			stop = max(0, int32(track.StopAtMS-m.TimeMS))
		}
		w.ints(stop)
	}
}

func (m *Machine) writeReferenceTips(w *referenceWriter) {
	t := &m.Tips
	w.raw([]byte("TIP1"))
	w.word(uint32(t.Count))
	w.word(t.Callbacks[0])
	w.word(t.Callbacks[1])
	w.word(uint32(t.Mode))
	w.byteFlag(t.Active)
	w.byteFlag(t.CustomColors)
	w.byteFlag(t.Paused)
	w.ints(t.Colors[:]...)
	w.word(uint32(len(t.Records)))
	for _, record := range t.Records {
		w.ints(record.Params[:]...)
		w.byteFlag(record.Wrapped)
		for _, str := range record.Strings {
			w.text(str, 8192)
		}
	}
}
