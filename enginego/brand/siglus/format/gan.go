// SPDX-License-Identifier: MPL-2.0

package format

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	"golang.org/x/text/encoding/japanese"
)

// GAN sets contain sprite pattern offsets and cumulative times in milliseconds.
type GAN struct {
	Picture string
	Sets    []GANSet
}

type GANSet struct {
	Frames   []GANFrame
	Duration int64
}

type GANFrame struct {
	Pattern, X, Y, Z int32
	Alpha            uint8
	EndMS            int64
}

func ParseGAN(raw []byte) (*GAN, error) {
	r := ganReader{raw: raw}
	if r.word() != 10000 || r.word() != 10000 {
		return nil, fmt.Errorf("gan: unsupported header")
	}
	out := &GAN{}
	for {
		switch tag := r.word(); tag {
		case 10100:
			n := int(r.word())
			if n < 0 || n > len(r.raw) {
				return nil, fmt.Errorf("gan: invalid picture name length")
			}
			name := bytes.TrimRight(r.raw[:n], "\x00")
			r.raw = r.raw[n:]
			if decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(name); err == nil {
				out.Picture = string(decoded)
			} else {
				out.Picture = strings.ToValidUTF8(string(name), "\uFFFD")
			}
		case 20000:
			count := int(r.word())
			if count < 0 || count > len(r.raw)/8 {
				return nil, fmt.Errorf("gan: invalid set count %d", count)
			}
			out.Sets = make([]GANSet, count)
			for i := range out.Sets {
				set, err := r.set()
				if err != nil {
					return nil, fmt.Errorf("gan: set %d: %w", i, err)
				}
				out.Sets[i] = set
			}
			return out, nil
		default:
			return nil, fmt.Errorf("gan: unexpected section %d", tag)
		}
	}
}

type ganReader struct {
	raw []byte
}

func (r *ganReader) word() int32 {
	if len(r.raw) < 4 {
		return -1
	}
	n := int32(binary.LittleEndian.Uint32(r.raw))
	r.raw = r.raw[4:]
	return n
}

func (r *ganReader) set() (GANSet, error) {
	if r.word() != 30000 {
		return GANSet{}, fmt.Errorf("missing pattern count")
	}
	count := int(r.word())
	if count < 0 || count > len(r.raw)/4 {
		return GANSet{}, fmt.Errorf("invalid pattern count %d", count)
	}
	set := GANSet{Frames: make([]GANFrame, count)}
	for i := range set.Frames {
		f := &set.Frames[i]
		f.Alpha = 255
		var delay int32
		for {
			tag := r.word()
			if tag == 999999 {
				break
			}
			if len(r.raw) < 4 {
				return GANSet{}, fmt.Errorf("truncated pattern %d", i)
			}
			value := r.word()
			switch tag {
			case 30100:
				f.Pattern = value
			case 30101:
				f.X = value
			case 30102:
				f.Y = value
			case 30103:
				delay = value
			case 30104:
				f.Alpha = uint8(min(255, max(0, value)))
			case 30105:
				f.Z = value
			default:
				return GANSet{}, fmt.Errorf("unexpected pattern tag %d", tag)
			}
		}
		set.Duration += int64(delay)
		f.EndMS = set.Duration
	}
	return set, nil
}
