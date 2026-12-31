package gamesys

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"strings"

	"golang.org/x/text/encoding/japanese"
)

const (
	saveWarning = "セーブデータを改造すると誤動作の原因になります"
	maxSaveSize = 16 << 20
	recordSize = 0x38
)

var errNativeData = errors.New("kaguya: malformed GAME_SYS save data")

// The serializer writes fields individually, without the padding or vtable
// pointers seen in the Windows structs. Keep the read/write order together.
type nativeStream struct {
	data []byte
	pos int
	writing bool
	err error
}

func (b *nativeStream) raw(p []byte) {
	if b.err != nil {
		return
	}
	if b.writing {
		b.data = append(b.data, p...)
	} else if len(p) > len(b.data)-b.pos {
		b.err = io.ErrUnexpectedEOF
		return
	} else {
		copy(p, b.data[b.pos:])
	}
	b.pos += len(p)
}

func (b *nativeStream) number(v *int32) {
	if b.err != nil {
		return
	}
	if b.writing {
		b.data = binary.LittleEndian.AppendUint32(b.data, uint32(*v))
	} else if len(b.data)-b.pos < 4 {
		b.err = io.ErrUnexpectedEOF
		return
	} else {
		*v = int32(binary.LittleEndian.Uint32(b.data[b.pos:]))
	}
	b.pos += 4
}

func (b *nativeStream) words(values []int32) {
	for i := range values {
		b.number(&values[i])
	}
}

func (b *nativeStream) count(size, limit, stride int) int {
	n := int32(size)
	b.number(&n)
	if b.err != nil {
		return 0
	}
	if n < 0 || int(n) > limit || !b.writing && int(n) > (len(b.data)-b.pos)/stride {
		b.err = errNativeData
		return 0
	}
	return int(n)
}

func (b *nativeStream) str(v *string) {
	if b.err != nil {
		return
	}
	if b.writing {
		p, err := japanese.ShiftJIS.NewEncoder().String(*v)
		if err != nil || len(p) > 4096 || strings.IndexByte(p, 0) >= 0 {
			b.err = errors.New("kaguya: invalid CP932 save field")
			return
		}
		b.data = append(b.data, p...)
		b.data = append(b.data, 0)
		b.pos = len(b.data)
		return
	}
	p := b.data[b.pos:min(len(b.data), b.pos+4097)]
	end := bytes.IndexByte(p, 0)
	if end < 0 {
		b.err = errNativeData
		return
	}
	decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(p[:end])
	if err != nil || bytes.Contains(decoded, []byte("\ufffd")) {
		b.err = errNativeData
		return
	}
	*v = string(decoded)
	b.pos += end+1
}

func (b *nativeStream) finish() error {
	if b.err != nil {
		return b.err
	}
	if b.pos != len(b.data) || b.pos > maxSaveSize {
		return errNativeData
	}
	return nil
}

type scriptFlag struct {
	value int32
	name string
}

func (b *nativeStream) scripts(flags *[]scriptFlag) {
	n := b.count(len(*flags), 16384, 5)
	if !b.writing {
		*flags = make([]scriptFlag, n)
	}
	for i := range n {
		f := &(*flags)[i]
		b.number(&f.value)
		b.str(&f.name)
	}
}

type saveLayer struct {
	header [3]int32
	name, image string
	// Preserve filter, blur, floating point coordinates and temporary
	// transforms as raw words. Converting every word to float loses bits.
	fields [22]int32
	children []saveLayer
}

func (b *nativeStream) layers(layers *[]saveLayer, depth int) {
	if depth > 8 {
		b.err = errNativeData
		return
	}
	n := b.count(len(*layers), 256, 106)
	if !b.writing {
		*layers = make([]saveLayer, n)
	}
	for i := range n {
		l := &(*layers)[i]
		b.words(l.header[:])
		b.str(&l.name)
		b.str(&l.image)
		b.words(l.fields[:])
		b.layers(&l.children, depth+1)
	}
}

type nativeSave struct {
	legacy legacySnapshot
	product string
	slot int32
	date [6]byte
	title, comment string
	status [7]int32
	script string
	layers []saveLayer
	mask string
	graph [2]int32
	music string
	musicMode int32
	loops [4]string
	scenarios []scriptFlag
	names []string
	locals [2000]int32
	reset [2]int32
	stack []scriptCall
	tail [5]int32
	log []byte
}

func (b *nativeStream) snapshot(v *nativeSave) {
	b.str(&v.product)
	b.number(&v.slot)
	b.raw(v.date[:])
	b.str(&v.title)
	b.str(&v.comment)
	b.words(v.status[:])
	b.str(&v.script)
	b.layers(&v.layers, 0)
	b.str(&v.mask)
	b.words(v.graph[:])
	b.str(&v.music)
	b.number(&v.musicMode)
	for i := range v.loops {
		b.str(&v.loops[i])
	}
	b.scripts(&v.scenarios)
	n := b.count(len(v.names), len(v.locals), 1)
	if !b.writing {
		v.names = make([]string, n)
	}
	for i := range n {
		b.str(&v.names[i])
	}
	b.words(v.locals[:])
	b.words(v.reset[:])
	n = b.count(len(v.stack), 1024, 5)
	if !b.writing {
		v.stack = make([]scriptCall, n)
	}
	for i := range n {
		frame := &v.stack[i]
		name := strings.TrimSuffix(frame.script, ".scr")
		b.str(&name)
		if !b.writing {
			frame.script = name+".scr"
		}
		b.number(&frame.offset)
	}
	b.words(v.tail[:])
	n = b.count(len(v.log)/recordSize, maxSaveSize/recordSize, recordSize)
	if !b.writing {
		v.log = make([]byte, n*recordSize)
	}
	if len(v.log) != n*recordSize {
		b.err = errNativeData
	}
	b.raw(v.log)
}

func xorBytes(data []byte, key byte) {
	for i := range data {
		data[i] ^= key
	}
}

func fileEnvelope(data []byte) []byte {
	key := byte(rand.Uint32())
	out := append([]byte{key}, data...)
	xorBytes(out[1:], key)
	return out
}

func (v *nativeSave) encode(ordinary bool) ([]byte, error) {
	b := nativeStream{writing: true}
	warning := saveWarning
	b.str(&warning)
	key := int32(rand.Uint32N(255))
	b.number(&key)
	start := b.pos
	if isLegacyBoard(v.product) {
		b.legacySnapshot(v)
		ordinary = false
	} else {
		b.snapshot(v)
	}
	if err := b.finish(); err != nil {
		return nil, err
	}
	xorBytes(b.data[start:], byte(key))
	if ordinary {
		return fileEnvelope(b.data), nil
	}
	return b.data, nil
}

// Decode an owned buffer. Some distributions call SaveData directly even
// for numbered slots, so identify the envelope by its native warning.
func decodeSave(data []byte) (*nativeSave, error) {
	return decodeEditionSave(data, "")
}

func decodeEditionSave(data []byte, product string) (*nativeSave, error) {
	if len(data) < 51 || len(data) > maxSaveSize {
		return nil, errNativeData
	}
	warning, _ := japanese.ShiftJIS.NewEncoder().String(saveWarning)
	if !bytes.HasPrefix(data, []byte(warning+"\x00")) {
		key := data[0]
		data = data[1:]
		xorBytes(data, key)
	}
	b := nativeStream{data: data}
	var text string
	var key int32
	b.str(&text)
	b.number(&key)
	if b.err != nil || text != saveWarning || key < 0 || key > 255 {
		return nil, errNativeData
	}
	xorBytes(data[b.pos:], byte(key))
	var v nativeSave
	if isLegacyBoard(product) {
		v.product = product
		b.legacySnapshot(&v)
	} else {
		b.snapshot(&v)
	}
	if err := b.finish(); err != nil {
		return nil, err
	}
	return &v, nil
}
