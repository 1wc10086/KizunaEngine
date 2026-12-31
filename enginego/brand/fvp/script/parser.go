// Package script 是 FVP HCB 脚本 VM 的 Go 移植，语义与参考项目 rfvp 的
// crates/rfvp/src/script 一一对应（opcode 数值、栈帧布局、Variant 运算、
// 线程状态机均照 Rust 原文；已知反名与怪癖处有显式注释）。
package script

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"kizuna/enginego/core/textcodec"
)

// NLS 是 HCB 字符串的区域编码，对应 Rust parser.rs 的 Nls 枚举（数值一致）。
type NLS int

const (
	// NlsShiftJIS 对应 Shift-JIS / CP932。
	NlsShiftJIS NLS = iota
	// NlsGBK 对应 GBK。
	NlsGBK
	// NlsUTF8 对应 UTF-8。
	NlsUTF8
)

// ParseNLS 解析编码名（大小写不敏感），接受集合与 Rust FromStr 一致：
// sjis/shiftjis/shift_jis/shift-jis、gbk/gb2312/gb18030、utf8/utf-8。
func ParseNLS(s string) (NLS, error) {
	switch strings.ToLower(s) {
	case "sjis", "shiftjis", "shift_jis", "shift-jis":
		return NlsShiftJIS, nil
	case "gbk", "gb2312", "gb18030":
		return NlsGBK, nil
	case "utf8", "utf-8":
		return NlsUTF8, nil
	}
	return NlsShiftJIS, fmt.Errorf("script: unknown NLS %q, valid values: sjis, gbk, utf8", s)
}

// Encoding 返回供 core/textcodec 使用的编码名："cp932" / "gbk" / "utf8"。
// 未知值按 Rust 枚举的零值回退到 cp932。
func (n NLS) Encoding() string {
	switch n {
	case NlsGBK:
		return "gbk"
	case NlsUTF8:
		return "utf8"
	default:
		return "cp932"
	}
}

// SyscallDesc 是一个 HCB syscall 描述项：参数个数与名字。
type SyscallDesc struct {
	Args uint8
	Name string
}

// Parser 是已解析的 HCB 镜像。Buffer 即脚本字节（持有调用方切片，不拷贝）。
type Parser struct {
	Buffer             []byte
	NLS                NLS
	SysDescOffset      uint32
	EntryPoint         uint32
	NonVolatileCount   uint16
	VolatileCount      uint16
	CustomSyscallCount uint16
	GameMode           uint8
	GameModeReserved   uint8
	Title              string
	SyscallCount       uint16
	Syscalls           map[uint16]SyscallDesc
}

// Parse 按 Rust parser.rs parser() 的常规（非 old_school）路径解析 HCB 头：
// u32 sys_desc_offset@0，其后在该偏移读 entry/nonvolatile/volatile/game_mode/
// reserved/title/syscall 表/custom_syscall_count。所有读取带 bounds 检查，
// 错误包含偏移。
func Parse(data []byte, nls NLS) (*Parser, error) {
	p := &Parser{Buffer: data, NLS: nls, Syscalls: make(map[uint16]SyscallDesc)}

	sysDescOffset, err := p.readU32(0)
	if err != nil {
		return nil, fmt.Errorf("script: sys_desc_offset: %w", err)
	}
	p.SysDescOffset = sysDescOffset
	off := int(sysDescOffset)

	entry, err := p.readU32(off)
	if err != nil {
		return nil, fmt.Errorf("script: entry_point at offset %d: %w", off, err)
	}
	p.EntryPoint = entry
	off += 4

	nonVolatile, err := p.readU16(off)
	if err != nil {
		return nil, fmt.Errorf("script: non_volatile_count at offset %d: %w", off, err)
	}
	p.NonVolatileCount = nonVolatile
	off += 2

	volatile, err := p.readU16(off)
	if err != nil {
		return nil, fmt.Errorf("script: volatile_count at offset %d: %w", off, err)
	}
	p.VolatileCount = volatile
	off += 2

	gameMode, err := p.readU8(off)
	if err != nil {
		return nil, fmt.Errorf("script: game_mode at offset %d: %w", off, err)
	}
	p.GameMode = gameMode
	off++

	reserved, err := p.readU8(off)
	if err != nil {
		return nil, fmt.Errorf("script: game_mode_reserved at offset %d: %w", off, err)
	}
	p.GameModeReserved = reserved
	off++

	titleLen, err := p.readU8(off)
	if err != nil {
		return nil, fmt.Errorf("script: title_len at offset %d: %w", off, err)
	}
	off++
	// 与 Rust 一致：title_len 是要跳过的字节数（通常含 NUL），解码在首个 NUL 处截断。
	title, err := p.ReadCString(off, int(titleLen))
	if err != nil {
		return nil, fmt.Errorf("script: title at offset %d: %w", off, err)
	}
	p.Title = title
	off += int(titleLen)

	syscallCount, err := p.readU16(off)
	if err != nil {
		return nil, fmt.Errorf("script: syscall_count at offset %d: %w", off, err)
	}
	p.SyscallCount = syscallCount
	off += 2

	for i := 0; i < int(p.SyscallCount); i++ {
		args, err := p.readU8(off)
		if err != nil {
			return nil, fmt.Errorf("script: syscall %d args at offset %d: %w", i, off, err)
		}
		off++
		nameLen, err := p.readU8(off)
		if err != nil {
			return nil, fmt.Errorf("script: syscall %d name_len at offset %d: %w", i, off, err)
		}
		off++
		name, err := p.ReadCString(off, int(nameLen))
		if err != nil {
			return nil, fmt.Errorf("script: syscall %d name at offset %d: %w", i, off, err)
		}
		off += int(nameLen)
		p.Syscalls[uint16(i)] = SyscallDesc{Args: args, Name: name}
	}

	custom, err := p.readU16(off)
	if err != nil {
		return nil, fmt.Errorf("script: custom_syscall_count at offset %d: %w", off, err)
	}
	p.CustomSyscallCount = custom
	return p, nil
}

// Syscall 按 id 查 syscall 描述；不存在时返回零值与 false。
func (p *Parser) Syscall(id uint16) (SyscallDesc, bool) {
	if p == nil {
		return SyscallDesc{}, false
	}
	desc, ok := p.Syscalls[id]
	return desc, ok
}

// ScreenSize 按 Rust get_screen_size 的 game_mode 表（0..15）返回窗口尺寸，
// 未知 mode 回退 640x480（与 Rust 默认一致）。
func (p *Parser) ScreenSize() (int, int) {
	if p == nil {
		return 640, 480
	}
	switch p.GameMode {
	case 0:
		return 640, 480
	case 1:
		return 800, 600
	case 2:
		return 1024, 768
	case 3:
		return 1280, 960
	case 4:
		return 1600, 1200
	case 5:
		return 640, 480
	case 6:
		return 1024, 576
	case 7:
		return 1024, 640
	case 8:
		return 1280, 720
	case 9:
		return 1280, 800
	case 10:
		return 1440, 810
	case 11:
		return 1440, 900
	case 12:
		return 1680, 945
	case 13:
		return 1680, 1050
	case 14:
		return 1920, 1080
	case 15:
		return 1920, 1200
	default:
		return 640, 480
	}
}

// IsCodeArea 判断 addr 是否落在代码区：[4, SysDescOffset)，代码区首 4 字节是头指针。
func (p *Parser) IsCodeArea(addr uint32) bool {
	if p == nil {
		return false
	}
	return addr >= 4 && addr < p.SysDescOffset
}

// ReadCString 从 Buffer[off:off+length] 读字节、在首个 NUL 处截断，并按 NLS 解码。
// 忠实保留 Rust 非 old_school 路径的检查怪癖：off+length >= len(Buffer) 即报错，
// 也就是恰好读到文件末尾的字符串也被拒（Rust 的 >= 而非 >）。
func (p *Parser) ReadCString(off, length int) (string, error) {
	if p == nil || off < 0 || length < 0 || off+length >= len(p.Buffer) {
		return "", fmt.Errorf("script: read_cstring offset out of bounds: offset %d length %d buffer %d", off, length, len(p.Buffer))
	}
	end := off + length
	stop := end
	for i := off; i < end; i++ {
		if p.Buffer[i] == 0 {
			stop = i
			break
		}
	}
	raw := p.Buffer[off:stop]
	return textcodec.DecodeText(raw, textcodec.CanonicalName(p.NLS.Encoding())), nil
}

func (p *Parser) readU8(offset int) (uint8, error) {
	if p == nil || offset < 0 || offset >= len(p.Buffer) {
		return 0, fmt.Errorf("script: offset out of bounds: offset %d buffer %d", offset, len(p.Buffer))
	}
	return p.Buffer[offset], nil
}

func (p *Parser) readU16(offset int) (uint16, error) {
	if p == nil || offset < 0 || offset+2 > len(p.Buffer) {
		return 0, fmt.Errorf("script: offset out of bounds: offset %d buffer %d", offset, len(p.Buffer))
	}
	return binary.LittleEndian.Uint16(p.Buffer[offset : offset+2]), nil
}

func (p *Parser) readU32(offset int) (uint32, error) {
	if p == nil || offset < 0 || offset+4 > len(p.Buffer) {
		return 0, fmt.Errorf("script: offset out of bounds: offset %d buffer %d", offset, len(p.Buffer))
	}
	return binary.LittleEndian.Uint32(p.Buffer[offset : offset+4]), nil
}

func (p *Parser) readI8(offset int) (int8, error) {
	v, err := p.readU8(offset)
	return int8(v), err
}

func (p *Parser) readI16(offset int) (int16, error) {
	v, err := p.readU16(offset)
	return int16(v), err
}

func (p *Parser) readI32(offset int) (int32, error) {
	v, err := p.readU32(offset)
	return int32(v), err
}

func (p *Parser) readF32(offset int) (float32, error) {
	bits, err := p.readU32(offset)
	if err != nil {
		return 0, err
	}
	return math.Float32frombits(bits), nil
}
