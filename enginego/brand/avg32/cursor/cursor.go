// Package cursor 解析 AVG32 的鼠标光标 CUR16M（对应 Rust
// crates/avg32/src/cursor.rs）。
//
// 布局："CUR16M\0\0"、光标数、负载大小、16 字节填充，然后是热点 (x, y)
// 和一帧帧 32x32 的动画：3072 字节 BGR 颜色加 128 字节 AND 掩码（1 表示
// 透明，最高位在前）。
package cursor

import (
	"encoding/binary"
	"errors"
)

// Size 是光标位图的边长。
const Size = 32

const frameBytes = Size*Size*3 + Size*Size/8

var (
	errNotCursor = errors.New("avg32: not a CUR16M cursor")
	errNoFrames  = errors.New("avg32: cursor has no frames")
)

// Frame 是一帧光标（对应 Rust CursorFrame）。
type Frame struct {
	// RGB 是每像素的颜色。
	RGB [][3]byte
	// Opaque 是每像素是否不透明。
	Opaque []bool
}

// Cursor 是一个光标（对应 Rust Cursor）。
type Cursor struct {
	HotX   int32
	HotY   int32
	Frames []Frame
}

// Parse 解析 CUR16M。
func Parse(bytes []byte) (*Cursor, error) {
	if len(bytes) < 0x28 || string(bytes[:6]) != "CUR16M" {
		return nil, errNotCursor
	}
	intAt := func(at int) int32 {
		return int32(binary.LittleEndian.Uint32(bytes[at : at+4]))
	}
	hotX, hotY := intAt(0x20), intAt(0x24)
	frames := make([]Frame, 0)
	for at := 0x28; at+frameBytes <= len(bytes); at += frameBytes {
		frame := bytes[at : at+frameBytes]
		colour := frame[:Size*Size*3]
		mask := frame[Size*Size*3:]
		rgb := make([][3]byte, 0, Size*Size)
		for i := 0; i+3 <= len(colour); i += 3 {
			// 文件里是 BGR 顺序。
			rgb = append(rgb, [3]byte{colour[i+2], colour[i+1], colour[i]})
		}
		opaque := make([]bool, 0, Size*Size)
		for index := 0; index < Size*Size; index++ {
			// 掩码位为 1 是透明。纯红也是透明：AIR 的羽毛光标在图案上叠了
			// 一条红色 "X" 参考线，原版从不显示它，所以纯红被当作色键。
			visible := mask[index/8]&(0x80>>(index%8)) == 0 && rgb[index] != [3]byte{255, 0, 0}
			opaque = append(opaque, visible)
		}
		frames = append(frames, Frame{RGB: rgb, Opaque: opaque})
	}
	if len(frames) == 0 {
		return nil, errNoFrames
	}
	return &Cursor{
		HotX:   clamp(hotX, 0, Size-1),
		HotY:   clamp(hotY, 0, Size-1),
		Frames: frames,
	}, nil
}

// Draw 把动画帧 frame 的热点画在 (x, y)，写入 640x480 的 RGBA 缓冲。
func (c *Cursor) Draw(rgba []byte, x, y int32, frame int) {
	count := len(c.Frames)
	// Rust 的 frame 是 usize，不会为负；Go 的 int 可能为负，先归一化再取模，
	// 避免负下标 panic。
	index := frame % count
	if index < 0 {
		index += count
	}
	current := &c.Frames[index]
	for row := 0; row < Size; row++ {
		for column := 0; column < Size; column++ {
			pixel := row*Size + column
			if !current.Opaque[pixel] {
				continue
			}
			// 用 int32 运算与 Rust 一致（极端坐标时按 32 位回绕），再转 int 索引。
			px := x - c.HotX + int32(column)
			py := y - c.HotY + int32(row)
			if px < 0 || px >= 640 || py < 0 || py >= 480 {
				continue
			}
			at := (int(py)*640 + int(px)) * 4
			copy(rgba[at:at+3], current.RGB[pixel][:])
		}
	}
}

func clamp(value, low, high int32) int32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
