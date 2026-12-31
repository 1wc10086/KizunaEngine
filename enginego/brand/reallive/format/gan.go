package format

// GAN 动画文件：一组帧，每帧选择 g00 的一个 pattern。
//
// 布局（全部 i32，小端）：
//
//	10000 10000 10100 name_len name\0 20000 set_count
//	每个 set： 30000 frame_count
//	每个帧：   tag value ... 999999
//	          30100 pattern, 30101 x, 30102 y, 30103 time(ms), 30104 alpha, 30105 other
//
// 移植自 siglus_rs 的 crates/reallive/src/gan.rs。

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// GanFrame is one animation keyframe.
type GanFrame struct {
	Pattern int32
	X       int32
	Y       int32
	Time    int32 // duration in ms
	Alpha   int32
	Other   int32
}

// DefaultGanFrame is the value every frame starts from: no pattern, full alpha.
func DefaultGanFrame() GanFrame {
	return GanFrame{Pattern: -1, Alpha: 255}
}

// Gan is a parsed GAN file.
type Gan struct {
	ImageName string
	Sets      [][]GanFrame
}

type ganCursor struct {
	data []byte
	pos  int
}

func (c *ganCursor) i32() (int32, error) {
	if c.pos < 0 || c.pos+4 > len(c.data) {
		return 0, errors.New("reallive: truncated GAN file")
	}
	v := int32(binary.LittleEndian.Uint32(c.data[c.pos:]))
	c.pos += 4
	return v, nil
}

// DecodeGAN parses a GAN animation file.
func DecodeGAN(data []byte) (Gan, error) {
	c := &ganCursor{data: data}
	a, err := c.i32()
	if err != nil {
		return Gan{}, err
	}
	b, err := c.i32()
	if err != nil {
		return Gan{}, err
	}
	m, err := c.i32()
	if err != nil {
		return Gan{}, err
	}
	if a != 10000 || b != 10000 || m != 10100 {
		return Gan{}, errors.New("reallive: not a GAN file")
	}
	nameLenI, err := c.i32()
	if err != nil {
		return Gan{}, err
	}
	nameLen := int(nameLenI)
	if nameLen < 0 {
		nameLen = 0
	}
	var nameBytes []byte
	if c.pos <= len(data) && nameLen <= len(data)-c.pos {
		nameBytes = data[c.pos : c.pos+nameLen]
	}
	if end := bytes.IndexByte(nameBytes, 0); end >= 0 {
		nameBytes = nameBytes[:end]
	}
	imageName := Sjis.Decode(nameBytes)
	c.pos += nameLen
	if v, err := c.i32(); err != nil {
		return Gan{}, err
	} else if v != 20000 {
		return Gan{}, errors.New("reallive: GAN data section missing")
	}
	setCountI, err := c.i32()
	if err != nil {
		return Gan{}, err
	}
	setCount := int(setCountI)
	if setCount < 0 {
		setCount = 0
	}
	sets := make([][]GanFrame, 0, setCount)
	for i := 0; i < setCount; i++ {
		if v, err := c.i32(); err != nil {
			return Gan{}, err
		} else if v != 30000 {
			return Gan{}, errors.New("reallive: GAN set marker missing")
		}
		framesI, err := c.i32()
		if err != nil {
			return Gan{}, err
		}
		frames := int(framesI)
		if frames < 0 {
			frames = 0
		}
		set := make([]GanFrame, 0, frames)
		for f := 0; f < frames; f++ {
			frame := DefaultGanFrame()
			for {
				tag, err := c.i32()
				if err != nil {
					return Gan{}, err
				}
				if tag == 999999 {
					break
				}
				value, err := c.i32()
				if err != nil {
					return Gan{}, err
				}
				switch tag {
				case 30100:
					frame.Pattern = value
				case 30101:
					frame.X = value
				case 30102:
					frame.Y = value
				case 30103:
					frame.Time = value
				case 30104:
					frame.Alpha = value
				case 30105:
					frame.Other = value
				}
			}
			set = append(set, frame)
		}
		sets = append(sets, set)
	}
	return Gan{ImageName: imageName, Sets: sets}, nil
}
