package format

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

const (
	NativeSaveHeaderSize = 0x224
	NativeSaveMaxSize = 2 * 1024 * 1024
)

type NativeSaveHeader struct {
	Lock int32
	ResumePC uint32
	Title string
	Width, Height int
	PixelBytes int
}

func ParseNativeSaveHeader(data []byte, nls Nls) (NativeSaveHeader, bool) {
	if len(data) < NativeSaveHeaderSize {
		return NativeSaveHeader{}, false
	}
	w, h, size := word(data, 0x214), word(data, 0x218), word(data, 0x21c)
	pc := word(data, 0x20c)
	if pc <= 0 || w < 0 || h < 0 || size < 0 || size > NativeSaveMaxSize ||
		(size != 0 && (w > size/4 || h > size/4 || int64(w)*int64(h)*4 != int64(size))) {
		return NativeSaveHeader{}, false
	}
	return NativeSaveHeader{
		Lock: word(data, 0), ResumePC: uint32(pc), Title: nativeString(data[8:0x208], nls),
		Width: int(w), Height: int(h), PixelBytes: int(size),
	}, true
}

type NativeSprite struct {
	Resource int32
	Name string
	Info [19]int32
	Wrapper [23]int32
}

type NativeButton struct {
	Group, Index int32
	Sprite NativeSprite
	Control [4]int32
}

type NativeSpriteSlot struct {
	Slot int32
	Sprite NativeSprite
}

type NativeSound struct {
	Slot int32
	Group int32
	Resource int32
	Name string
}

type NativeHistory struct {
	Name, Body, Voice string
}

type NativeSave struct {
	Header NativeSaveHeader
	User, Stack, Arguments, Returns []int32
	ArgumentBase int32
	Strings []string
	StringCursor int
	Sprites []NativeSpriteSlot
	Buttons []NativeButton
	ButtonGroups map[int32][2]int32
	Sounds []NativeSound
	History []NativeHistory
	Window *[9]int32
	WindowAlpha int32
}

// ParseKoikakeSave reads the audited 32-bit Koikake stream, including its
// conditional record sections. Callers must first match the native build.
// Native addresses are skipped as opaque words and never followed.
func ParseKoikakeSave(data []byte, nls Nls) (NativeSave, error) {
	h, ok := ParseNativeSaveHeader(data, nls)
	if !ok || len(data) > NativeSaveMaxSize || NativeSaveHeaderSize+h.PixelBytes > len(data) {
		return NativeSave{}, fmt.Errorf("softpal: invalid native save header")
	}
	r := nativeReader{data: data, pos: NativeSaveHeaderSize+h.PixelBytes, nls: nls}
	result := NativeSave{Header: h, ButtonGroups: make(map[int32][2]int32)}
	result.User = r.words(0x400)
	r.take(0x8004)
	result.StringCursor = int(r.i32())
	if result.StringCursor < 0 || result.StringCursor >= 8 {
		r.invalid = true
	}
	for range 8 {
		result.Strings = append(result.Strings, nativeString(r.take(255), nls))
	}
	r.take(8)
	result.Stack = r.countedWords(64)
	result.ArgumentBase = r.i32()
	result.Arguments = r.countedWords(512)
	r.take(40)
	for group := int32(0); group < 4 && !r.invalid; group++ {
		if r.i32() == 0 {
			continue
		}
		result.ButtonGroups[group] = [2]int32{r.i32(), r.i32()}
		r.take(16)
		for i := int32(0); i < 128 && !r.invalid; i++ {
			resource := r.i32()
			if resource == 0 {
				continue
			}
			b := NativeButton{Group: group, Index: i}
			copy(b.Control[:], r.words(4))
			b.Sprite = r.sprite(resource)
			r.spriteName(&b.Sprite)
			result.Buttons = append(result.Buttons, b)
		}
	}
	r.take(44)
	flags := uint32(r.i32())
	if flags &^ 0x1d != 0 {
		r.invalid = true
	}
	for _, flag := range [...]uint32{1, 4, 8, 16} {
		if flags & flag != 0 {
			r.take(16)
		}
	}
	terminated := false
	for i := 0; i < 8 && !r.invalid; i++ {
		state := r.i32()
		if state == -1 {
			terminated = true
			break
		}
		if state == 1 {
			r.i32()
			if r.i32() == 0 {
				r.take(12)
			}
		}
	}
	if !terminated {
		r.invalid = true
	}
	r.take(128)
	for i := int32(0); i < 64 && !r.invalid; i++ {
		if resource := r.i32(); resource != 0 {
			sprite := r.sprite(resource)
			r.take(132 + 12 + 16 + 4 + 256)
			r.spriteName(&sprite)
			result.Sprites = append(result.Sprites, NativeSpriteSlot{Slot:i, Sprite:sprite})
		}
	}
	for i := int32(0); i < 2; i++ {
		b := r.take(92)
		if resource := word(b, 4); resource != 0 && word(b, 8)&0x20000000 == 0 {
			sound := NativeSound{Slot: i, Group: 1, Resource: resource}
			if resource&0x10000000 != 0 {
				sound.Name = nativeString(b[32:64], nls)
			}
			result.Sounds = append(result.Sounds, sound)
		}
	}
	r.take(116 + 16*64 + 384)
	for i := int32(0); i < 8; i++ {
		b := r.take(76)
		if resource := word(b, 4); resource != 0 && word(b, 8)&1 != 0 {
			result.Sounds = append(result.Sounds, NativeSound{Slot:i, Group:4, Resource:resource})
		}
	}
	historyCount := r.i32()
	if historyCount < 0 || historyCount > 128 {
		r.invalid = true
	}
	for i := int32(0); i < 128 && !r.invalid; i++ {
		rec := r.take(542)
		if rec != nil && i < historyCount {
			result.History = append(result.History, NativeHistory{
				Name: nativeString(rec[:255], nls), Body: nativeString(rec[255:510], nls),
				Voice: nativeString(rec[510:], nls),
			})
		}
	}
	if r.i32() != 0 {
		mode := r.i32()
		r.i32()
		result.Window = new([9]int32)
		copy(result.Window[:], r.words(9))
		r.take(0x824 + 92*2)
		if mode == 1 {
			r.take(92)
		}
		result.WindowAlpha = 255
		if resource := r.i32(); resource != 0 {
			sprite := r.sprite(resource)
			result.WindowAlpha = int32(uint32(sprite.Info[1]) >> 24)
		}
		for range 3 {
			if resource := r.i32(); resource != 0 {
				r.sprite(resource)
				r.i32()
			}
		}
	}
	r.take(36)
	for range 8 {
		if r.i32() != 0 {
			r.take(0x1229c)
		}
	}
	count := r.i32()
	if count < 0 || count > 0x10000 {
		r.invalid = true
	} else {
		result.Returns = r.words(int(count))
	}
	if r.invalid || r.pos != len(data) {
		return NativeSave{}, fmt.Errorf("softpal: invalid Koikake save record at 0x%x", r.pos)
	}
	return result, nil
}

type nativeReader struct {
	data []byte
	pos int
	nls Nls
	invalid bool
}

func (r *nativeReader) take(n int) []byte {
	if r.invalid || n > len(r.data)-r.pos {
		r.invalid = true
		return nil
	}
	b := r.data[r.pos:r.pos+n]
	r.pos += n
	return b
}

func word(data []byte, at int) int32 {
	if len(data) < at+4 {
		return 0
	}
	return int32(binary.LittleEndian.Uint32(data[at:]))
}

func (r *nativeReader) i32() int32 { return word(r.take(4), 0) }

func (r *nativeReader) words(count int) []int32 {
	b := r.take(count*4)
	if b == nil {
		return nil
	}
	out := make([]int32, count)
	for i := range out {
		out[i] = word(b, i*4)
	}
	return out
}

func (r *nativeReader) countedWords(capacity int) []int32 {
	count := r.i32()
	words := r.words(capacity)
	if count < 0 || int(count) > len(words) {
		r.invalid = true
		return nil
	}
	return words[:count]
}

func (r *nativeReader) sprite(resource int32) NativeSprite {
	s := NativeSprite{Resource:resource}
	copy(s.Info[:], r.words(len(s.Info)))
	copy(s.Wrapper[:], r.words(len(s.Wrapper)))
	for _, i := range [...]int{2, 3, 4, 14, 15, 16, 17} {
		f := float64(math.Float32frombits(uint32(s.Info[i])))
		if math.IsNaN(f) || math.IsInf(f, 0) {
			r.invalid = true
		}
	}
	return s
}

func (r *nativeReader) spriteName(s *NativeSprite) {
	if s.Resource&0x10000000 != 0 {
		s.Name = nativeString(r.take(32), r.nls)
	}
}

func nativeString(b []byte, nls Nls) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	s, _ := nls.Decode(b)
	return s
}
