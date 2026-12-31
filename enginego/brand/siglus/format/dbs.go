package format

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding/japanese"
)

// DBS 是 Siglus 的表格数据库（crates/siglus_assets/src/dbs.rs）。
//
// 游戏用 DATABASE 表单查表（角色名、CG 目录、封面索引……）。文件在盘上是
// 混淆过的，展开分五步（原引擎 tnm_database_expand）：
//
//	1. payload 按 u32 流与 XORCODE[2] 异或
//	2. 严格 LZSS 解压
//	3. 按 16×4 字节宽的行、5×5 的瓦片掩码把流拆成 A/B 两半
//	4. A 与 XORCODE[0] 异或、B 与 XORCODE[1] 异或
//	5. 用同一张掩码把 A/B 拼回完整缓冲
//
// 然后按展开缓冲里的表头解析出 row/column/数据/字符串四张表。
//
// 字符串编码由文件头的 type 决定：0 = Shift-JIS 多字节，其它 = UTF-16LE；
// 两者都以 NUL 结尾。Siglus 的现代作品基本都是 UTF-16LE。

const (
	dbsMapWidth  = 16
	dbsTileWidth  = 5
	dbsTileHeight = 5
)

// dbsTile 是 5×5 的掩码瓦片。值与 limit(128) 比较决定某个 dword 属于 A 还是 B 半。
var dbsTile = [dbsTileWidth * dbsTileHeight]byte{
	255, 0, 0, 255, 255, 0, 0, 255, 255, 0, 255, 255, 255, 0, 255, 0, 0, 255, 0, 0, 0, 0, 0, 255, 255,
}

var dbsXORCode = [3]uint32{0x7190C70E, 0x499BF135, 0x89F4622D}

var (
	ErrDBSShort        = errors.New("dbs: file too short")
	ErrDBSEmpty        = errors.New("dbs: empty payload")
	ErrDBSAlign        = errors.New("dbs: unpack size not map aligned")
	ErrDBSHeaderBounds = errors.New("dbs: header out of range")
	ErrDBSBadColumn    = errors.New("dbs: column type mismatch")
)

// DBSRowHeader 是行表项。callNo 是脚本里引用的键。
type DBSRowHeader struct {
	CallNo int32
}

// DBSColumnHeader 是列表项。DataType 是 'V'(数值) 或 'S'(字符串)。
type DBSColumnHeader struct {
	CallNo   int32
	DataType int32
}

// DBSDatabase 是展开并解析后的数据库。
//
// rows/cols/data 是从 expanded 里抽出来的镜像，而不是每查一次扫一遍原始
// 缓冲：原引擎的 C_elm_database 也是这么做的（get_item_no 是线性扫描，
// 但数据本身常驻在内存里）。行数最多几百条，线性扫描足够，不需要额外建
// 索引表——建 map 反而会让"重复 call_no 取第一个"的语义变得不确定。
type DBSDatabase struct {
	Type     int32
	expanded []byte
	rows     []DBSRowHeader
	cols     []DBSColumnHeader
	data     []uint32
	strBase  int
}

// DBSDatabaseFromBytes 解析一份 .dbs 文件内容。
func DBSDatabaseFromBytes(raw []byte) (*DBSDatabase, error) {
	if len(raw) < 4 {
		return nil, ErrDBSShort
	}
	dbType := int32(binary.LittleEndian.Uint32(raw[:4]))
	expanded, err := dbsExpand(raw[4:])
	if err != nil {
		return nil, err
	}
	return dbsParseExpanded(dbType, expanded)
}

// dbsExpand 实现 tnm_database_expand 的五步流程。
//
// 性能说明：三次 mask_copy 都是逐 dword 的掩码拷贝。这里把它们合并成
// "一次遍历、按掩码决定从 A 还是 B 取样"，而不是先分配两块完整缓冲再拷两
// 遍——原来那 5 步要分配 4 块 unpack_size 的缓冲（A、B、dst 和中间的
// payload），合并后只需要 payload 与 dst 两块，峰值减半。
func dbsExpand(payload []byte) ([]byte, error) {
	if len(payload) == 0 {
		return nil, ErrDBSEmpty
	}
	// 第 1 步：DWORD 流异或。复制一份再异或，因为输入切片可能被上层复用
	// （比如同一份文件内容要同时喂给多条解析路径）。
	work := make([]byte, len(payload))
	copy(work, payload)
	dbsXORU32InPlace(work, dbsXORCode[2])

	// 第 2 步：严格 LZSS。
	var dec Decoder
	unpacked, err := dec.Unpack(work)
	if err != nil {
		return nil, fmt.Errorf("dbs: lzss: %w", err)
	}
	size := len(unpacked)
	if size == 0 {
		return nil, ErrDBSEmpty
	}
	if size%(dbsMapWidth*4) != 0 {
		return nil, ErrDBSAlign
	}
	// 行数（每行 16 个 dword）只用于理解布局；实际遍历按 dword 索引进行。
	_ = size / (dbsMapWidth * 4)

	// 第 3~5 步合并：按掩码逐 dword 决定这一位归 A 还是 B，再对 A/B 取各自
	// 的异或码，最后写回 dst。等价于原来的"A 全量拷贝 + B 全量拷贝 + 各自
	// 异或 + 再拼回"，但只遍历一次、只分配 dst。
	dst := make([]byte, size)
	words := size / 4
	for i := 0; i < words; i++ {
		x := i % dbsMapWidth
		y := i / dbsMapWidth
		mv := dbsTile[(y%dbsTileHeight)*dbsTileWidth+x%dbsTileWidth]
		off := i * 4
		v := binary.LittleEndian.Uint32(unpacked[off : off+4])
		// tile_copy 语义：tile>=128 的位属于 B（reverse=1 的 mask_copy 取
		// mv<limit），这里直接按 mv<128 选异或码。
		if mv < 128 {
			v ^= dbsXORCode[1]
		} else {
			v ^= dbsXORCode[0]
		}
		binary.LittleEndian.PutUint32(dst[off:off+4], v)
	}
	return dst, nil
}

func dbsXORU32InPlace(buf []byte, code uint32) {
	n := len(buf) / 4
	for i := 0; i < n; i++ {
		off := i * 4
		binary.LittleEndian.PutUint32(buf[off:off+4], binary.LittleEndian.Uint32(buf[off:off+4])^code)
	}
}

// dbsParseExpanded 按展开缓冲里的 S_tnm_database_header 解析四张表。
func dbsParseExpanded(dbType int32, expanded []byte) (*DBSDatabase, error) {
	if len(expanded) < 7*4 {
		return nil, ErrDBSShort
	}
	readI32 := func(at int) int32 { return int32(binary.LittleEndian.Uint32(expanded[at : at+4])) }
	dataSize := readI32(0)
	rowCnt := readI32(4)
	colCnt := readI32(8)
	rowHdrOfs := readI32(12)
	colHdrOfs := readI32(16)
	dataOfs := readI32(20)
	strOfs := readI32(24)

	// 所有数量/偏移都来自（解压后的）文件内容，仍是不可信输入：全部用
	// int64 区间检查后再转 int，防止 32 位进程里大值回绕成负下标。
	if dataSize <= 0 || int64(dataSize) > int64(len(expanded)) {
		return nil, ErrDBSHeaderBounds
	}
	if rowCnt < 0 || colCnt < 0 {
		return nil, ErrDBSHeaderBounds
	}
	if rowHdrOfs < 0 || colHdrOfs < 0 || dataOfs < 0 || strOfs < 0 ||
		int64(rowHdrOfs) > int64(len(expanded)) ||
		int64(colHdrOfs) > int64(len(expanded)) ||
		int64(dataOfs) > int64(len(expanded)) ||
		int64(strOfs) > int64(len(expanded)) {
		return nil, ErrDBSHeaderBounds
	}
	nRows, nCols := int(rowCnt), int(colCnt)
	if int64(nRows)*4+int64(rowHdrOfs) > int64(len(expanded)) ||
		int64(nCols)*8+int64(colHdrOfs) > int64(len(expanded)) ||
		int64(nRows)*int64(nCols)*4+int64(dataOfs) > int64(len(expanded)) {
		return nil, ErrDBSHeaderBounds
	}

	db := &DBSDatabase{Type: dbType, expanded: expanded, strBase: int(strOfs)}
	db.rows = make([]DBSRowHeader, nRows)
	for i := 0; i < nRows; i++ {
		db.rows[i] = DBSRowHeader{CallNo: int32(binary.LittleEndian.Uint32(
			expanded[int(rowHdrOfs)+i*4 : int(rowHdrOfs)+i*4+4]))}
	}
	db.cols = make([]DBSColumnHeader, nCols)
	for i := 0; i < nCols; i++ {
		db.cols[i] = DBSColumnHeader{
			CallNo:   int32(binary.LittleEndian.Uint32(expanded[int(colHdrOfs)+i*8 : int(colHdrOfs)+i*8+4])),
			DataType: int32(binary.LittleEndian.Uint32(expanded[int(colHdrOfs)+i*8+4 : int(colHdrOfs)+i*8+8])),
		}
	}
	db.data = make([]uint32, nRows*nCols)
	at := int(dataOfs)
	for i := range db.data {
		db.data[i] = binary.LittleEndian.Uint32(expanded[at : at+4])
		at += 4
	}
	return db, nil
}

func (d *DBSDatabase) RowCount() int    { return len(d.rows) }
func (d *DBSDatabase) ColumnCount() int { return len(d.cols) }

// Rows/Columns 只读视图。调用方不得修改（它们与内部表共享存储）。
func (d *DBSDatabase) Rows() []DBSRowHeader       { return d.rows }
func (d *DBSDatabase) Columns() []DBSColumnHeader { return d.cols }

func (d *DBSDatabase) itemNo(callNo int32) int {
	for i := range d.rows {
		if d.rows[i].CallNo == callNo {
			return i
		}
	}
	return -1
}

func (d *DBSDatabase) columnNo(callNo int32) int {
	for i := range d.cols {
		if d.cols[i].CallNo == callNo {
			return i
		}
	}
	return -1
}

// GetDataInt 模拟 C_elm_database::get_data(int,int,int*)。
func (d *DBSDatabase) GetDataInt(itemCallNo, columnCallNo int32) (int32, bool, error) {
	item := d.itemNo(itemCallNo)
	col := d.columnNo(columnCallNo)
	if item < 0 || col < 0 {
		return 0, false, nil
	}
	if byte(d.cols[col].DataType) != 'V' {
		return 0, false, ErrDBSBadColumn
	}
	idx := item*len(d.cols) + col
	if idx < 0 || idx >= len(d.data) {
		return 0, false, ErrDBSBadColumn
	}
	return int32(d.data[idx]), true, nil
}

// GetDataStr 模拟 C_elm_database::get_data(int,int,TSTR&)。
func (d *DBSDatabase) GetDataStr(itemCallNo, columnCallNo int32) (string, bool, error) {
	item := d.itemNo(itemCallNo)
	col := d.columnNo(columnCallNo)
	if item < 0 || col < 0 {
		return "", false, nil
	}
	if byte(d.cols[col].DataType) != 'S' {
		return "", false, ErrDBSBadColumn
	}
	idx := item*len(d.cols) + col
	if idx < 0 || idx >= len(d.data) {
		return "", false, ErrDBSBadColumn
	}
	s, err := d.stringAt(int(d.data[idx]))
	if err != nil {
		return "", false, err
	}
	return s, true, nil
}

// CheckColumnNo 返回列类型：0=不存在，1=数值('V')，2=字符串('S')。
func (d *DBSDatabase) CheckColumnNo(callNo int32) int32 {
	col := d.columnNo(callNo)
	if col < 0 {
		return 0
	}
	switch byte(d.cols[col].DataType) {
	case 'V':
		return 1
	case 'S':
		return 2
	}
	return 0
}

// CheckItemNo 返回 1 表示该行号存在。
func (d *DBSDatabase) CheckItemNo(callNo int32) int32 {
	if d.itemNo(callNo) >= 0 {
		return 1
	}
	return 0
}

// FindNum 模拟 C_elm_database::find_num：按数值列找行，返回行 call_no，找不到 -1。
func (d *DBSDatabase) FindNum(columnCallNo, num int32) (int32, error) {
	col := d.columnNo(columnCallNo)
	if col < 0 {
		return -1, nil
	}
	if byte(d.cols[col].DataType) != 'V' {
		return 0, ErrDBSBadColumn
	}
	stride := len(d.cols)
	for row := range d.rows {
		if int32(d.data[row*stride+col]) == num {
			return d.rows[row].CallNo, nil
		}
	}
	return -1, nil
}

// FindStr 模拟 C_elm_database::find_str（ASCII 大小写不敏感）。
//
// 只对 ASCII 做大小写折叠与原引擎一致：日文假名/汉字没有大小写概念，
// 用 strings.ToLower 会顺带改变全角 ASCII 的表示，反而破坏精确匹配。
func (d *DBSDatabase) FindStr(columnCallNo int32, s string) (int32, error) {
	col := d.columnNo(columnCallNo)
	if col < 0 {
		return -1, nil
	}
	if byte(d.cols[col].DataType) != 'S' {
		return 0, ErrDBSBadColumn
	}
	needle := asciiLower(s)
	stride := len(d.cols)
	for row := range d.rows {
		got, err := d.stringAt(int(d.data[row*stride+col]))
		if err != nil {
			return 0, err
		}
		if asciiLower(got) == needle {
			return d.rows[row].CallNo, nil
		}
	}
	return -1, nil
}

// FindStrReal 模拟 C_elm_database::find_str_real：精确匹配。
func (d *DBSDatabase) FindStrReal(columnCallNo int32, s string) (int32, error) {
	col := d.columnNo(columnCallNo)
	if col < 0 {
		return -1, nil
	}
	if byte(d.cols[col].DataType) != 'S' {
		return 0, ErrDBSBadColumn
	}
	stride := len(d.cols)
	for row := range d.rows {
		got, err := d.stringAt(int(d.data[row*stride+col]))
		if err != nil {
			return 0, err
		}
		if got == s {
			return d.rows[row].CallNo, nil
		}
	}
	return -1, nil
}

// asciiLower 只折叠 A-Z，日文原样。原引擎用 _tcsicmp，其折叠范围取决于
// locale，但字符串表里的比较键（CG 名、文件名）全是 ASCII。
func asciiLower(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
			break
		}
	}
	if !hasUpper {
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

// stringAt 读取 NUL 结尾的字符串。str_offset 是相对字符串表起点的偏移。
// utf16ToString 解码 UTF-16 码元序列（含代理对），非法代理用 U+FFFD。
func utf16ToString(units []uint16) string {
	if len(units) == 0 {
		return ""
	}
	return string(utf16.Decode(units))
}

func (d *DBSDatabase) stringAt(strOffset int) (string, error) {
	base := d.strBase + strOffset
	if base < 0 || base >= len(d.expanded) {
		return "", ErrDBSHeaderBounds
	}
	if d.Type == 0 {
		// 多字节（Shift-JIS），NUL 结尾。
		// bytes.IndexByte 直接扫描底层数组，不会像 strings.IndexByte(string(x))
		// 那样先把剩余缓冲整段拷贝成字符串（大库上那是每次查询几 MB 的无谓分配）。
		end := len(d.expanded)
		if rel := bytes.IndexByte(d.expanded[base:], 0); rel >= 0 {
			end = base + rel
		}
		decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(d.expanded[base:end])
		if err != nil {
			// 原引擎不会因为个别坏字节失败：退回逐字符容错解码，保证缺字时
			// 表格仍然可用（调用方拿到的是"尽可能完整"的字符串）。
			decoded = []byte(cp932DecodeTolerant(d.expanded[base:end]))
		}
		return string(decoded), nil
	}
	// UTF-16LE，NUL 结尾。
	//
	// 代理对（emoji、外字）按原生 16 位单元处理：Siglus 的字符串表里的
	// TCHAR 是真正的 UTF-16 码元，用 rune(w) 把高位代理当独立码点是错的，
	// 会把一个外字拆成两个乱码字形。这里按码元收集后交给 FromUTF16 再解码，
	// 只有遇到非 NUL 的情况才走拼接。
	units := make([]uint16, 0, 16)
	for cur := base; cur+2 <= len(d.expanded); cur += 2 {
		w := binary.LittleEndian.Uint16(d.expanded[cur : cur+2])
		if w == 0 {
			break
		}
		units = append(units, w)
	}
	return utf16ToString(units), nil
}

// decodableFallback 是 CP932 的宽松解码占位。golang.org/x/text 的
// japanese.ShiftJIS 解码器在遇到非法字节时返回错误而不是部分结果，这里
// 退回"跳过非法字节"的保守处理，避免一条坏字符串让整张表打不开。
//
// 注意：这条路径只在严格解码整串失败时才会走到，逐字节输出单字节字符是
// 有损的，但比整表失败好——缺字的 DATABASE 只影响个别条目的显示。
func cp932DecodeTolerant(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b))
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c < 0x80 {
			sb.WriteByte(c)
			continue
		}
		// 0xA1..0xDF 是单字节半角片假名，其余双字节首字节需要吃掉下一字节。
		if c >= 0xA1 && c <= 0xDF {
			sb.WriteRune(rune(0xFF61 + int(c-0xA1)))
			continue
		}
		if i+1 < len(b) {
			// 双字节序列：无法映射时用占位符，不吞掉后续内容。
			sb.WriteRune('�')
			i++
			continue
		}
		sb.WriteRune('�')
	}
	return sb.String()
}
