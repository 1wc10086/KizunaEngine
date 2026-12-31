package format

import (
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// NativeSlots reports the LINK editions with the same SCR [SAVE] table.
// The read-history section count remains specific to the UI generation.
func (p *Params) NativeSlots() bool {
	if p == nil {
		return false
	}
	switch p.Version {
	case "[SCR-PARAMS]v04", "[SCR-PARAMS]v05", "[SCR-PARAMS]v05.1",
		"[SCR-PARAMS]v05.2", "[SCR-PARAMS]v05.3", "[SCR-PARAMS]v05.4",
		"[SCR-PARAMS]v05.5", "[SCR-PARAMS]v05.6", "[SCR-PARAMS]v05.7", "[SCR-PARAMS]v05.8":
		return true
	}
	return false
}

// Some fan editions replace message.dat in place. The version and flags
// still describe the Japanese container, so sample dialogue once per table.
// The reader is copied and voice references remain UTF-16 in both editions.
func messageDecoder(r kaguyaReader, encrypted bool, key byte) func([]byte) string {
	for range 2 {
		for range r.count(2) {
			r.take(int(r.u16()))
			if r.err != nil {
				return decodeCP932
			}
		}
	}
	var sample []byte
	for range min(96, r.count(4)) {
		block := r.take(int(r.i32()))
		if len(block) < 5 || len(block) > 1<<20 {
			break
		}
		if encrypted {
			block = xorCopy(block, key)
		}
		row := kaguyaReader{data: block}
		sample = append(sample, row.take(int(row.i32()))...)
		if len(sample) >= 8192 {
			break
		}
	}
	return sampleDecoder(sample)
}

func sampleDecoder(sample []byte) func([]byte) string {
	kana, narrow := 0, 0
	for _, c := range decodeCP932(sample) {
		if c >= 0x3041 && c <= 0x30ff {
			kana++
		}
		if c >= 0xff61 && c <= 0xff9f {
			narrow++
		}
	}
	if narrow > 20 && narrow > 3*kana && narrow*6 > len(sample) {
		chinese := decodeGBK(sample)
		if strings.Count(chinese, "�")*40 < narrow && strings.Count(chinese, "的")+strings.Count(chinese, "了")+strings.Count(chinese, "，") >= 3 {
			return decodeGBK
		}
	}
	return decodeCP932
}

func decodeGBK(b []byte) string {
	var text strings.Builder
	start := 0
	// A trail byte can itself be F0. Only inspect complete glyph boundaries.
	for pos := 0; pos+1 < len(b); {
		if b[pos] == 0xf0 && (b[pos+1] == 0x40 || b[pos+1] == 0x41) {
			part, _ := simplifiedchinese.GBK.NewDecoder().Bytes(b[start:pos])
			text.Write(part)
			text.WriteRune(0xe000 + rune(b[pos+1]-0x40))
			start = pos+2
		}
		if b[pos] >= 0x81 && b[pos] <= 0xfe {
			pos++
		}
		pos++
	}
	part, _ := simplifiedchinese.GBK.NewDecoder().Bytes(b[start:])
	if start == 0 {
		return string(part)
	}
	text.Write(part)
	return text.String()
}
