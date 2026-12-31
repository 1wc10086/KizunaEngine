package format

// ThumbTable 是缩略图查找表（crates/siglus_assets/src/thumb_table.rs）。
//
// 布局：[i32 header_size][i32 version][i32 data_cnt][LZSS 流]，解压后重复
// data_cnt 次：UTF-16LE 的 pct（原图名）与 thumb（缩略图名），各自 NUL 结尾。
//
// 两个字符串都按引擎的 str_to_lower 折叠后入表，因此查询必须先折叠输入。
// 折叠用 Unicode 简单小写（与 Rust 版一致）：文件名本身是 ASCII，折叠范围
// 不影响结果；日文标题名没有大小写，折叠是无操作。

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
)

var (
	ErrThumbShort      = errors.New("thumb_table: unexpected EOF in header")
	ErrThumbBadCount   = errors.New("thumb_table: invalid data_cnt")
	ErrThumbUnterminated = errors.New("thumb_table: unterminated TCHAR string")
)

type ThumbTable struct {
	HeaderSize int32
	Version    int32
	Map        map[string]string
}

// ThumbTableFromBytes 解析 thumb_table_file.dat。
func ThumbTableFromBytes(raw []byte) (*ThumbTable, error) {
	if len(raw) < 12 {
		return nil, ErrThumbShort
	}
	headerSize := int32(binary.LittleEndian.Uint32(raw[0:4]))
	version := int32(binary.LittleEndian.Uint32(raw[4:8]))
	dataCnt := int32(binary.LittleEndian.Uint32(raw[8:12]))
	// data_cnt 来自不可信文件：先封顶再解压/建图，避免损坏头触发巨额分配。
	if dataCnt < 0 || dataCnt > 1_000_000 {
		return nil, ErrThumbBadCount
	}
	var dec Decoder
	plain, err := dec.Unpack(raw[12:])
	if err != nil {
		return nil, err
	}
	tbl := &ThumbTable{
		HeaderSize: headerSize,
		Version:    version,
		Map:        make(map[string]string, int(dataCnt)),
	}
	off := 0
	for i := int32(0); i < dataCnt; i++ {
		pct, next, err := thumbReadTCHAR(plain, off)
		if err != nil {
			return nil, err
		}
		off = next
		thumb, next, err := thumbReadTCHAR(plain, off)
		if err != nil {
			return nil, err
		}
		off = next
		tbl.Map[thumbLower(pct)] = thumbLower(thumb)
	}
	return tbl, nil
}

func thumbReadTCHAR(buf []byte, off int) (string, int, error) {
	units := make([]uint16, 0, 16)
	for {
		if off+2 > len(buf) {
			return "", off, ErrThumbUnterminated
		}
		w := uint16(buf[off]) | uint16(buf[off+1])<<8
		off += 2
		if w == 0 {
			break
		}
		units = append(units, w)
	}
	return string(utf16.Decode(units)), off, nil
}

// thumbLower 是引擎 str_to_lower 的等价实现（Unicode 简单小写）。
//
// 对全 ASCII 的键做快路径：绝大多数调用是文件名，逐字符 ToLower 会产生
// 一次分配 + 一次全量映射。
func thumbLower(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			needs = true
			break
		}
		if s[i] >= 0x80 {
			// 非 ASCII 交给通用路径（日文/全角字母）。
			return strings.ToLower(s)
		}
	}
	if !needs {
		return s
	}
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// Get 按原图名查缩略图名。
func (t *ThumbTable) Get(pct string) (string, bool) {
	if t == nil {
		return "", false
	}
	v, ok := t.Map[thumbLower(pct)]
	return v, ok
}

// GetByFileStem 去掉最后一个扩展名后再查（calc_thumb_file_name 的行为）。
func (t *ThumbTable) GetByFileStem(name string) (string, bool) {
	stem := name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		stem = name[:i]
	}
	return t.Get(stem)
}
