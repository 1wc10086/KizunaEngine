package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// .scr 容器（[SCR-Ver5.x]）的 tag。ママトモ 185 个脚本都是
// header → codeSize → code → [SAVE] → [LAYER] → tail 的顺序；
// ver5/5.1 的旧脚本可能完全没有这两个表，所以解析时必须容忍缺失。
const (
	scriptSaveTag  = "[SAVE]"
	scriptLayerTag = "[LAYER]"
)

// Instruction 是一条字节码指令。
//
// Body 直接引用 Script.Code 的子切片，不复制：VM 是热循环，每条指令
// 再复制一次 body 会在长脚本上产生可观的分配压力。
type Instruction struct {
	Op     uint16
	Len    uint16 // 含 4 字节头
	Body   []byte
	Offset int
}

// Script 是解析后的 .scr 容器。
type Script struct {
	Header       string
	CompactLayers bool // v2 参数表所配的 Ver4/Ver5 图层没有辅助资源号
	Code         []byte
	SaveOffsets  []uint32
	LayerOffsets []uint32
	Tail         []byte

	// 表是否存在不能只看切片是否为 nil：count 为 0 时切片是空但非 nil，
	// 回封时必须把 "[SAVE] 0" 原样写回去。旧脚本两者都为 false。
	hasSave  bool
	hasLayer bool
	bareLayer bool
}

// ParseScript 解析一整块 .scr 数据。
//
// 所有长度都按剩余字节数检查，任何截断都返回 error 而不是 panic；
// 返回的 Code/Tail 是 data 的子切片，调用方在脚本生命周期内不要再改 data。
func ParseScript(data []byte) (*Script, error) {
	if len(data) < 2 || data[0] != '[' {
		return nil, errors.New("script: 缺少 '[' 头")
	}
	end := bytes.IndexByte(data, ']')
	if end < 0 {
		return nil, errors.New("script: header 没有 ']' 终止符")
	}
	header := string(data[:end+1])
	p := end + 1
	if p+4 > len(data) {
		return nil, errors.New("script: 缺少 codeSize")
	}
	codeSize := binary.LittleEndian.Uint32(data[p:])
	p += 4
	if uint64(codeSize) > uint64(len(data)-p) {
		return nil, fmt.Errorf("script: codeSize=%d 超出剩余 %d 字节", codeSize, len(data)-p)
	}
	s := &Script{Header: header, Code: data[p : p+int(codeSize)]}
	p += int(codeSize)

	if len(data)-p >= len(scriptSaveTag) && string(data[p:p+len(scriptSaveTag)]) == scriptSaveTag {
		s.hasSave = true
		p += len(scriptSaveTag)
		if p+4 > len(data) {
			return nil, errors.New("script: [SAVE] 缺少 count")
		}
		count := binary.LittleEndian.Uint32(data[p:])
		p += 4
		// count*4 用 uint64 比较，避免 count 接近 2^32 时乘法溢出。
		if uint64(count) > uint64(len(data)-p)/4 {
			return nil, fmt.Errorf("script: [SAVE] count=%d 超出剩余 %d 字节", count, len(data)-p)
		}
		s.SaveOffsets = make([]uint32, count)
		for i := range s.SaveOffsets {
			s.SaveOffsets[i] = binary.LittleEndian.Uint32(data[p:])
			p += 4
		}
	}
	// Ver4 在代码后直接存放层偏移表，偏移从图层数据的第一字节起算。
	tagged := len(data)-p >= len(scriptLayerTag) && string(data[p:p+len(scriptLayerTag)]) == scriptLayerTag
	if tagged || header == "[SCR-Ver4]" && len(data)-p >= 4 && !s.hasSave {
		s.hasLayer = true
		s.bareLayer = !tagged
		if tagged {
			p += len(scriptLayerTag)
		}
		if p+4 > len(data) {
			return nil, errors.New("script: [LAYER] 缺少 count")
		}
		count := binary.LittleEndian.Uint32(data[p:])
		p += 4
		if uint64(count) > uint64(len(data)-p)/4 {
			return nil, fmt.Errorf("script: [LAYER] count=%d 超出剩余 %d 字节", count, len(data)-p)
		}
		s.LayerOffsets = make([]uint32, count)
		for i := range s.LayerOffsets {
			s.LayerOffsets[i] = binary.LittleEndian.Uint32(data[p:])
			p += 4
		}
	}
	s.Tail = data[p:]
	return s, nil
}

// CodeBase 是 Code 在 .scr 文件内的起始偏移（header + codeSize 字段）。
//
// 原版 VM 的 PC 是「整个文件缓冲区」的偏移而不是 code 内偏移：ママトモ 全部
// 185 个脚本里，opcode 11/14/15/18 的跳转目标以及 [SAVE] 表的每一项，减去
// CodeBase 之后都恰好落在指令边界上（没有一个例外）；不减则超过一半落在
// 指令中间。跨文件入口等少数值含义仍不确定，见 vm 包。
func (s *Script) CodeBase() int {
	if s == nil {
		return 0
	}
	return len(s.Header) + 4
}

// CodeOffset 把文件内偏移（跳转目标、[SAVE] 表项）换算成 Code 下标。
// 越界时 ok=false。
func (s *Script) CodeOffset(fileOffset uint32) (int, bool) {
	if s == nil || uint64(fileOffset) < uint64(s.CodeBase()) {
		return 0, false
	}
	off := int(fileOffset) - s.CodeBase()
	if off > len(s.Code) {
		return 0, false
	}
	return off, true
}

// Instructions 按 u16 opcode + u16 instrLen 遍历 Code。
//
// 遇到非法长度（<4 或越过 Code 末尾）就停止并返回已解析的前缀：
// 签名没有 error，VM 侧会在执行到坏指令时报 Fault，解析层不替它决定。
func (s *Script) Instructions() []Instruction {
	if s == nil || len(s.Code) < 4 {
		return nil
	}
	code := s.Code
	// 平均指令约 8~10 字节，按 8 预分配通常一次就够。
	out := make([]Instruction, 0, len(code)/8)
	for off := 0; off+4 <= len(code); {
		op := binary.LittleEndian.Uint16(code[off:])
		ln := binary.LittleEndian.Uint16(code[off+2:])
		if ln < 4 || off+int(ln) > len(code) {
			break
		}
		out = append(out, Instruction{
			Op:     op,
			Len:    ln,
			Body:   code[off+4 : off+int(ln)],
			Offset: off,
		})
		off += int(ln)
	}
	return out
}

// Assemble 把 Script 回封成 .scr 字节流。
//
// codeSize 按 len(Code) 重算；[SAVE]/[LAYER] 只要原脚本里出现过（或调用方
// 显式给了非 nil 切片）就写回，count 也重算，因此改过表的脚本也能正确回封。
func (s *Script) Assemble() ([]byte, error) {
	if s == nil {
		return nil, errors.New("script: nil")
	}
	if len(s.Header) < 2 || s.Header[0] != '[' || s.Header[len(s.Header)-1] != ']' {
		return nil, fmt.Errorf("script: header %q 不是 [...] 形式", s.Header)
	}
	if uint64(len(s.Code)) > math.MaxUint32 {
		return nil, errors.New("script: code 过大")
	}
	withSave := s.hasSave || s.SaveOffsets != nil
	withLayer := s.hasLayer || s.LayerOffsets != nil
	if uint64(len(s.SaveOffsets)) > math.MaxUint32 || uint64(len(s.LayerOffsets)) > math.MaxUint32 {
		return nil, errors.New("script: 表项过多")
	}

	size := len(s.Header) + 4 + len(s.Code) + len(s.Tail)
	if withSave {
		size += len(scriptSaveTag) + 4 + 4*len(s.SaveOffsets)
	}
	if withLayer {
		size += len(scriptLayerTag) + 4 + 4*len(s.LayerOffsets)
	}
	buf := make([]byte, 0, size)
	buf = append(buf, s.Header...)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(s.Code)))
	buf = append(buf, s.Code...)
	if withSave {
		buf = append(buf, scriptSaveTag...)
		buf = binary.LittleEndian.AppendUint32(buf, uint32(len(s.SaveOffsets)))
		for _, off := range s.SaveOffsets {
			buf = binary.LittleEndian.AppendUint32(buf, off)
		}
	}
	if withLayer {
		if !s.bareLayer {
			buf = append(buf, scriptLayerTag...)
		}
		buf = binary.LittleEndian.AppendUint32(buf, uint32(len(s.LayerOffsets)))
		for _, off := range s.LayerOffsets {
			buf = binary.LittleEndian.AppendUint32(buf, off)
		}
	}
	buf = append(buf, s.Tail...)
	return buf, nil
}
