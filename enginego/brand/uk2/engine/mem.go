// 分段内存模型。
//
// UK2.EXE 几乎把所有引擎状态放在数据段里，并大量传递远指针（MES 操作数
// 解码器甚至直接返回指向 DS 的裸远指针）。因此移植版保留一个真实的
// 64 KiB 数据段字节数组（由作品自己的 UK2.EXE 初始化），并把每次
// farmalloc/farrealloc 建模成独立段。远指针是 seg<<16|off，与原版一样
// 先存偏移字、再存段字。
package engine

import (
	"fmt"
)

// FarPtr 是 16:16 远指针。
type FarPtr uint32

// dsSeg 是原版数据段（seg dseg）。
const dsSeg uint16 = 0x1361

// dsImageOffset 是数据段在装入后的可执行映像里的线性地址。
const dsImageOffset = 0x13610

// heapSegBase 是模拟堆段的起始段值。
const heapSegBase uint16 = 0x4000

func far(seg, off uint16) FarPtr { return FarPtr(uint32(seg)<<16 | uint32(off)) }
func segOf(ptr FarPtr) uint16    { return uint16(ptr >> 16) }
func offOf(ptr FarPtr) uint16    { return uint16(ptr) }

// dsPtr 指向数据段内的偏移。
func dsPtr(off uint16) FarPtr { return far(dsSeg, off) }

// ptrAdd 只对偏移做加法（段不变），与原版的远指针运算一致。
func ptrAdd(ptr FarPtr, delta int32) FarPtr {
	return far(segOf(ptr), uint16(int32(offOf(ptr))+delta))
}

// Mem 是数据段 + 模拟堆。
type Mem struct {
	DS       [0x10000]byte
	heap     [][]byte
	freeSlot []int
}

// NewMemFromExe 从 UK2.EXE 的 MZ 映像构建 DS。
// 只复制数据段已初始化的部分，其余是清零的 BSS。
func NewMemFromExe(exe []byte) (*Mem, error) {
	if len(exe) < 0x1c || exe[0] != 'M' || exe[1] != 'Z' {
		return nil, fmt.Errorf("uk2: UK2.EXE is not an MZ executable")
	}
	headerParagraphs := int(uint16(exe[8]) | uint16(exe[9])<<8)
	if headerParagraphs*16 > len(exe) {
		return nil, fmt.Errorf("uk2: UK2.EXE header exceeds file")
	}
	image := exe[headerParagraphs*16:]
	if len(image) <= dsImageOffset {
		return nil, fmt.Errorf("uk2: UK2.EXE image has no data segment")
	}
	data := image[dsImageOffset:]
	// 这段签名是参考实现用来拒绝非目标版本的锚点。
	signature := []byte("uk2.exe SOSAR SYSTEM")
	if len(data) < 0x57e+len(signature) || string(data[0x57e:0x57e+len(signature)]) != string(signature) {
		return nil, fmt.Errorf("uk2: unsupported UK2.EXE build (data segment signature mismatch)")
	}
	mem := &Mem{}
	copy(mem.DS[:], data[:min(len(data), 0x10000)])
	return mem, nil
}

// NewBlankMem 是不带原版 EXE 的测试/工具用内存。
func NewBlankMem() *Mem { return &Mem{} }

func (m *Mem) block(seg uint16) []byte {
	if seg < heapSegBase {
		return nil
	}
	index := int(seg - heapSegBase)
	if index >= len(m.heap) {
		return nil
	}
	return m.heap[index]
}

// Rb 读一个字节；越界读返回 0，与 PC 内存未初始化区域的行为一致。
func (m *Mem) Rb(ptr FarPtr) byte {
	seg, off := segOf(ptr), int(offOf(ptr))
	if seg == dsSeg {
		return m.DS[off]
	}
	block := m.block(seg)
	if off >= len(block) {
		return 0
	}
	return block[off]
}

// Wb 写一个字节；越界写丢弃。
func (m *Mem) Wb(ptr FarPtr, value byte) {
	seg, off := segOf(ptr), int(offOf(ptr))
	if seg == dsSeg {
		m.DS[off] = value
		return
	}
	block := m.block(seg)
	if off < len(block) {
		block[off] = value
	}
}

// Rw 读一个小端字。
func (m *Mem) Rw(ptr FarPtr) uint16 {
	return uint16(m.Rb(ptr)) | uint16(m.Rb(ptrAdd(ptr, 1)))<<8
}

// Ww 写一个小端字。
func (m *Mem) Ww(ptr FarPtr, value uint16) {
	m.Wb(ptr, byte(value))
	m.Wb(ptrAdd(ptr, 1), byte(value>>8))
}

// Rsw 读一个有符号字。
func (m *Mem) Rsw(ptr FarPtr) int16 { return int16(m.Rw(ptr)) }

// Rd 读一个远指针（偏移字在前、段字在后）。
func (m *Mem) Rd(ptr FarPtr) FarPtr { return far(m.Rw(ptrAdd(ptr, 2)), m.Rw(ptr)) }

// Wd 写一个远指针。
func (m *Mem) Wd(ptr FarPtr, value FarPtr) {
	m.Ww(ptr, offOf(value))
	m.Ww(ptrAdd(ptr, 2), segOf(value))
}

// B 读数据段字节。
func (m *Mem) B(off uint16) byte { return m.DS[off] }

// SetB 写数据段字节。
func (m *Mem) SetB(off uint16, value byte) { m.DS[off] = value }

// W 读数据段字（偏移按 16 位回绕，和原版一样）。
func (m *Mem) W(off uint16) uint16 {
	return uint16(m.DS[off]) | uint16(m.DS[off+1])<<8
}

// Sw 读数据段有符号字。
func (m *Mem) Sw(off uint16) int16 { return int16(m.W(off)) }

// SetW 写数据段字。
func (m *Mem) SetW(off uint16, value uint16) {
	m.DS[off] = byte(value)
	m.DS[off+1] = byte(value >> 8)
}

// D 读数据段里的远指针。
func (m *Mem) D(off uint16) FarPtr { return m.Rd(dsPtr(off)) }

// SetD 写数据段里的远指针。
func (m *Mem) SetD(off uint16, value FarPtr) { m.Wd(dsPtr(off), value) }

// Alloc 分配一个堆块并返回它的远指针（段即块号）。
func (m *Mem) Alloc(size int) FarPtr {
	if size < 1 {
		size = 1
	}
	block := make([]byte, size)
	var index int
	if n := len(m.freeSlot); n > 0 {
		index = m.freeSlot[n-1]
		m.freeSlot = m.freeSlot[:n-1]
		m.heap[index] = block
	} else {
		m.heap = append(m.heap, block)
		index = len(m.heap) - 1
	}
	if index >= 0xB000 {
		panic("uk2: heap segment space exhausted")
	}
	return far(heapSegBase+uint16(index), 0)
}

// Realloc 是 farrealloc 语义：空指针等于分配，内容保留。
func (m *Mem) Realloc(ptr FarPtr, size int) FarPtr {
	if ptr == 0 || offOf(ptr) != 0 || m.block(segOf(ptr)) == nil {
		return m.Alloc(size)
	}
	if size < 1 {
		size = 1
	}
	index := int(segOf(ptr) - heapSegBase)
	block := m.heap[index]
	m.heap[index] = append(block[:len(block):len(block)], make([]byte, max(0, size-len(block)))...)
	return ptr
}

// Free 释放一个堆块。
func (m *Mem) Free(ptr FarPtr) {
	seg := segOf(ptr)
	if ptr == 0 || seg == dsSeg || offOf(ptr) != 0 || seg < heapSegBase {
		return
	}
	index := int(seg - heapSegBase)
	if index < len(m.heap) && m.heap[index] != nil {
		m.heap[index] = nil
		m.freeSlot = append(m.freeSlot, index)
	}
}

// BlockLen 是从指针到块尾的可用字节数。
func (m *Mem) BlockLen(ptr FarPtr) int {
	if segOf(ptr) == dsSeg {
		return 0x10000 - int(offOf(ptr))
	}
	block := m.block(segOf(ptr))
	if block == nil {
		return 0
	}
	return len(block) - int(offOf(ptr))
}

// Slice 返回从指针开始的整块视图（用于跨段的大缓冲，如 VRAM 快照）。
func (m *Mem) Slice(ptr FarPtr) []byte {
	off := int(offOf(ptr))
	if segOf(ptr) == dsSeg {
		return m.DS[off:]
	}
	block := m.block(segOf(ptr))
	if block == nil || off > len(block) {
		return nil
	}
	return block[off:]
}

// Strlen 是远指针字符串长度。
func (m *Mem) Strlen(ptr FarPtr) int {
	if ptr == 0 {
		return 0
	}
	n := 0
	for n < 0x10000 && m.Rb(ptrAdd(ptr, int32(n))) != 0 {
		n++
	}
	return n
}

// Cstr 读取以 NUL 结尾的字符串。
func (m *Mem) Cstr(ptr FarPtr) []byte { return m.ReadBytes(ptr, m.Strlen(ptr)) }

// ReadBytes 读取一段字节。
func (m *Mem) ReadBytes(ptr FarPtr, length int) []byte {
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		out[i] = m.Rb(ptrAdd(ptr, int32(i)))
	}
	return out
}

// WriteBytes 写入一段字节。
func (m *Mem) WriteBytes(ptr FarPtr, bytes []byte) {
	for i, b := range bytes {
		m.Wb(ptrAdd(ptr, int32(i)), b)
	}
}

// StrcpyBytes 是 strcpy(dst, bytes)，包含结尾 NUL。
func (m *Mem) StrcpyBytes(dst FarPtr, bytes []byte) {
	m.WriteBytes(dst, bytes)
	m.Wb(ptrAdd(dst, int32(len(bytes))), 0)
}

// Strcpy 复制远指针字符串。
func (m *Mem) Strcpy(dst, src FarPtr) { m.StrcpyBytes(dst, m.Cstr(src)) }

// Memcpy 复制内存区间。
func (m *Mem) Memcpy(dst, src FarPtr, length int) {
	m.WriteBytes(dst, m.ReadBytes(src, length))
}

// Memset 填充。
func (m *Mem) Memset(dst FarPtr, value byte, length int) {
	for i := 0; i < length; i++ {
		m.Wb(ptrAdd(dst, int32(i)), value)
	}
}

// Memswap 是 sub_20D33：逐字节交换两块内存。
func (m *Mem) Memswap(a, b FarPtr, length int) {
	for i := 0; i < length; i++ {
		pa, pb := ptrAdd(a, int32(i)), ptrAdd(b, int32(i))
		va, vb := m.Rb(pa), m.Rb(pb)
		m.Wb(pa, vb)
		m.Wb(pb, va)
	}
}

// AllocBytes 分配并用给定内容初始化。
func (m *Mem) AllocBytes(bytes []byte) FarPtr {
	ptr := m.Alloc(len(bytes))
	m.WriteBytes(ptr, bytes)
	return ptr
}

// AllocCstr 分配一个以 NUL 结尾的字符串。
func (m *Mem) AllocCstr(bytes []byte) FarPtr {
	ptr := m.Alloc(len(bytes) + 1)
	m.StrcpyBytes(ptr, bytes)
	return ptr
}
