// Package mes 解析 UK2 的 MES 剧本容器。
//
// 文件头固定 23 字节：
//
//	"<< UK2 TEXT Ver1.00 >>\0"
//
// 0x17 之后是字节码。解释器在 engine/interp 里；本包只负责容器与
// 有界的字节读取，保证任何越界读都会变成错误而不是 panic。
package mes

import (
	"fmt"
)

// Magic 是 MES 文件头。
var Magic = []byte("<< UK2 TEXT Ver1.00 >>\x00")

// CodeOffset 是字节码起点，等于文件头长度。
const CodeOffset = 0x17

// Program 是一个已校验的 MES。
type Program struct {
	bytes []byte
}

// FromBytes 校验文件头并接管字节。
func FromBytes(bytes []byte) (*Program, error) {
	if len(bytes) < CodeOffset {
		return nil, fmt.Errorf("uk2: MES is smaller than the 0x17-byte header")
	}
	for i := 0; i < CodeOffset; i++ {
		if bytes[i] != Magic[i] {
			return nil, fmt.Errorf("uk2: expected << UK2 TEXT Ver1.00 >> MES header")
		}
	}
	return &Program{bytes: bytes}, nil
}

// Bytes 返回整个文件（含头）。
func (p *Program) Bytes() []byte { return p.bytes }

// Code 返回字节码部分。
func (p *Program) Code() []byte { return p.bytes[CodeOffset:] }

// Len 是文件总长。
func (p *Program) Len() int { return len(p.bytes) }

// Reader 从某个偏移开始的带界读取器。
type Reader struct {
	bytes []byte
	at    int
}

// ReaderAt 创建一个读取器；偏移越界立即报错。
func (p *Program) ReaderAt(at int) (*Reader, error) {
	if at > len(p.bytes) {
		return nil, fmt.Errorf("uk2: MES offset %#x exceeds file length %#x", at, len(p.bytes))
	}
	return &Reader{bytes: p.bytes, at: at}, nil
}

// Position 是当前偏移。
func (r *Reader) Position() int { return r.at }

// Byte 读一个字节。
func (r *Reader) Byte() (byte, error) {
	if r.at >= len(r.bytes) {
		return 0, fmt.Errorf("uk2: MES ends at offset %#x", r.at)
	}
	b := r.bytes[r.at]
	r.at++
	return b, nil
}

// U16 读一个小端字。
func (r *Reader) U16() (uint16, error) {
	lo, err := r.Byte()
	if err != nil {
		return 0, err
	}
	hi, err := r.Byte()
	if err != nil {
		return 0, err
	}
	return uint16(lo) | uint16(hi)<<8, nil
}
